package api_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/ellanetworks/mocn/internal/api"
	"github.com/ellanetworks/mocn/internal/db"
	"github.com/ellanetworks/mocn/internal/encryption"
)

type fakeEncryption struct {
	locked     bool
	rotateErr  error
	restoreErr error
	restored   []byte
	term       uint32
}

func (f *fakeEncryption) Locked() bool { return f.locked }

func (f *fakeEncryption) RotateKeys(context.Context) (uint32, error) {
	if f.rotateErr != nil {
		return 0, f.rotateErr
	}

	f.term++

	return f.term, nil
}

func (f *fakeEncryption) Backup(_ context.Context, w io.Writer) error {
	_, err := w.Write([]byte("archive"))
	return err
}

func (f *fakeEncryption) Restore(_ context.Context, r io.Reader) error {
	b, err := io.ReadAll(r)
	if err != nil {
		return err
	}

	f.restored = b

	return f.restoreErr
}

func withEncryption(f *fakeEncryption) func(*api.Config) {
	return func(cfg *api.Config) {
		cfg.Encryption = f
		cfg.EncryptionKey = encryption.TypeFile
	}
}

func TestRotateEncryptionKeys(t *testing.T) {
	t.Parallel()

	f := &fakeEncryption{term: 1}
	a := newTestAPI(t, withEncryption(f))

	if code, _, msg := a.do(t, http.MethodPost, "/api/v1/encryption/rotate", ""); code != http.StatusOK {
		t.Fatalf("rotate = %d %q", code, msg)
	}

	if events := a.auditEvents(t, "rotate_encryption_keys"); len(events) != 1 ||
		events[0] != testAdmin+": Encryption keys rotated to term 2" {
		t.Fatalf("audit events = %v", events)
	}

	if code, _, _ := a.doAs(t, a.userToken(t, "app@example.com"), http.MethodPost, "/api/v1/encryption/rotate",
		""); code != http.StatusForbidden {
		t.Fatalf("rotate with an API token = %d", code)
	}

	for _, tc := range []struct {
		err  error
		want int
	}{
		{db.ErrKeyChange, http.StatusConflict},
		{db.ErrKeysChanged, http.StatusConflict},
		{fmt.Errorf("rotate: %w", encryption.ErrLocked), http.StatusServiceUnavailable},
		{errors.New("boom"), http.StatusInternalServerError},
	} {
		f.rotateErr = tc.err
		if code, _, msg := a.do(t, http.MethodPost, "/api/v1/encryption/rotate", ""); code != tc.want {
			t.Errorf("rotate with %v = %d %q, want %d", tc.err, code, msg, tc.want)
		}
	}
}

func TestBackupAndRestoreEndpoints(t *testing.T) {
	t.Parallel()

	f := &fakeEncryption{}
	a := newTestAPI(t, withEncryption(f))
	token := a.createToken(t, a.token, "/api/v1/users/me/api-tokens", `{"name": "backups"}`)

	rec := serve(a.handler, request(http.MethodGet, "/api/v1/backup", "", token))
	if rec.Code != http.StatusOK || rec.Body.String() != "archive" ||
		rec.Header().Get("Content-Type") != "application/gzip" ||
		rec.Header().Get("Content-Disposition") != `attachment; filename="mocn-backup-20260929T100000Z.tar.gz"` {
		t.Fatalf("backup with an admin API token = %d %q %v", rec.Code, rec.Body, rec.Header())
	}

	req := request(http.MethodPost, "/api/v1/restore", "", token)
	req.Body = io.NopCloser(strings.NewReader("archive"))

	if rec := serve(a.handler, req); rec.Code != http.StatusForbidden {
		t.Fatalf("restore with an API token = %d", rec.Code)
	}

	for _, tc := range []struct {
		err  error
		want int
	}{
		{nil, http.StatusOK},
		{fmt.Errorf("%w: checksum mismatch", api.ErrInvalidBackup), http.StatusBadRequest},
		{fmt.Errorf("%w: no key", api.ErrUnrestorableBackup), http.StatusConflict},
		{encryption.ErrLocked, http.StatusServiceUnavailable},
	} {
		f.restoreErr = tc.err

		req := request(http.MethodPost, "/api/v1/restore", "", a.token)
		req.Body = io.NopCloser(bytes.NewReader([]byte("archive")))

		if rec := serve(a.handler, req); rec.Code != tc.want || string(f.restored) != "archive" {
			t.Errorf("restore with %v = %d %s, want %d", tc.err, rec.Code, rec.Body, tc.want)
		}
	}

	if events := a.auditEvents(t, "restore"); len(events) != 4 ||
		events[0] != testAdmin+": Database restored from a backup" {
		t.Fatalf("audit events = %v", events)
	}

	viewer := a.userToken(t, "viewer@example.com")
	if rec := serve(a.handler, request(http.MethodGet, "/api/v1/backup", "", viewer)); rec.Code != http.StatusForbidden {
		t.Fatalf("backup as a network manager = %d", rec.Code)
	}
}

func TestStatusReportsTheEncryptionKey(t *testing.T) {
	t.Parallel()

	f := &fakeEncryption{}
	a := newTestAPI(t, withEncryption(f))

	for _, locked := range []bool{false, true} {
		f.locked = locked

		code, result, _ := a.do(t, http.MethodGet, "/api/v1/status", "")
		if s := decode[api.Status](t, result); code != http.StatusOK || s.Encryption != encryption.TypeFile ||
			s.Locked != locked {
			t.Fatalf("status = %d %+v", code, s)
		}
	}
}

func TestLockedSecretsRefuseLogins(t *testing.T) {
	t.Parallel()

	var locked bool

	a := newTestAPI(t, func(cfg *api.Config) {
		secret := cfg.JWTSecret
		cfg.JWTSecret = func() []byte {
			if locked {
				return nil
			}

			return secret()
		}
	})

	locked = true

	if code, _, msg := a.do(t, http.MethodGet, "/api/v1/operators", ""); code != http.StatusServiceUnavailable {
		t.Fatalf("a request with a token while locked = %d %q", code, msg)
	}

	rec := serve(a.handler, request(http.MethodPost, "/api/v1/auth/login",
		`{"email": "`+testAdmin+`", "password": "`+testPassword+`"}`, ""))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("login while locked = %d %s", rec.Code, rec.Body)
	}

	locked = false

	if code, _, msg := a.do(t, http.MethodGet, "/api/v1/operators", ""); code != http.StatusOK {
		t.Fatalf("a request after unlocking = %d %q", code, msg)
	}
}
