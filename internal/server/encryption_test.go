package server

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"net/netip"
	"path/filepath"
	"testing"
	"time"

	"github.com/ellanetworks/mocn/internal/api"
	"github.com/ellanetworks/mocn/internal/db"
	"github.com/ellanetworks/mocn/internal/encryption/keymanager"
)

type testNode struct {
	db      *db.DB
	keys    *keymanager.Manager
	svc     *encryptionService
	keyPath string
	path    string
	changes int
}

func newTestNode(t *testing.T, previous *keymanager.KeySource) *testNode {
	t.Helper()

	dir := t.TempDir()

	d, err := db.Open(t.Context(), filepath.Join(dir, "mocn.db"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = d.Close() })

	keyPath := filepath.Join(dir, keymanager.DefaultKeyFile)

	keys := keymanager.New(d, keymanager.Config{
		Key: keymanager.KeySource{Type: keymanager.TypeFile, Path: keyPath}, Previous: previous, Dir: dir,
	})
	keys.Start(t.Context())

	if st := keys.Status(); st.Locked {
		t.Fatalf("status = %+v", st)
	}

	n := &testNode{db: d, keys: keys, keyPath: keyPath, path: filepath.Join(dir, "mocn.db")}
	n.svc = &encryptionService{
		db: d, keys: keys, scratch: filepath.Join(dir, "scratch"), now: time.Now,
		logger: slog.New(slog.DiscardHandler), changed: func(context.Context) { n.changes++ },
	}

	return n
}

func (n *testNode) createOperator(t *testing.T, name string, mnc string, psk string) {
	t.Helper()

	if _, err := n.db.CreateOperator(t.Context(), db.Operator{
		Name:  name,
		PLMNs: []db.PLMN{{MCC: "999", MNC: mnc}},
		MMEs:  []db.CoreNode{{TNLAddresses: []string{"10.0." + mnc + ".1"}}},
		IPsec: &db.IPsec{
			SeGWAddress: "segw." + mnc, Auth: db.IPsecPSK, PSK: psk, LocalID: "local." + mnc,
			InnerIPv4: netip.MustParseAddr("192.0.2." + mnc),
		},
	}); err != nil {
		t.Fatal(err)
	}
}

func (n *testNode) psks(t *testing.T) map[string]string {
	t.Helper()

	ops, err := n.db.ListOperators(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	out := map[string]string{}

	for _, o := range ops {
		if o.SecretsErr != nil {
			t.Fatalf("operator %s: %v", o.Name, o.SecretsErr)
		}

		out[o.Name] = o.IPsec.PSK
	}

	return out
}

func (n *testNode) backup(t *testing.T) []byte {
	t.Helper()

	var buf bytes.Buffer
	if err := n.svc.Backup(t.Context(), &buf); err != nil {
		t.Fatal(err)
	}

	return buf.Bytes()
}

func TestBackupAndRestore(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	n := newTestNode(t, nil)
	n.createOperator(t, "Operator A", "10", "pre-shared-key-of-a")

	secrets, err := n.db.Secrets(ctx)
	if err != nil {
		t.Fatal(err)
	}

	archive := n.backup(t)

	for _, name := range []string{"mocn.db"} {
		raw := member(t, archive, name)
		if bytes.Contains(raw, []byte("pre-shared-key-of-a")) || bytes.Contains(raw, secrets.JWT) ||
			bytes.Contains(raw, secrets.OIDCCookieKey) {
			t.Fatal("the backup holds a secret in plain text")
		}
	}

	if err := n.db.DeleteOperator(ctx, 1); err != nil {
		t.Fatal(err)
	}

	n.createOperator(t, "Operator B", "20", "pre-shared-key-of-b")

	if _, err := n.keys.Rotate(ctx); err != nil {
		t.Fatal(err)
	}

	if err := n.svc.Restore(ctx, bytes.NewReader(archive)); err != nil {
		t.Fatal(err)
	}

	if got := n.psks(t); len(got) != 1 || got["Operator A"] != "pre-shared-key-of-a" {
		t.Fatalf("operators after the restore = %v", got)
	}

	if after, err := n.db.Secrets(ctx); err != nil || !bytes.Equal(after.JWT, secrets.JWT) {
		t.Fatalf("secrets after the restore = %+v, %v", after, err)
	}

	if n.changes != 1 {
		t.Fatalf("%d reconfigurations after the restore, want 1", n.changes)
	}

	n.createOperator(t, "Operator C", "30", "pre-shared-key-of-c")

	ops, err := n.db.ListOperators(ctx)
	if err != nil || len(ops) != 2 || ops[1].ID <= 2 {
		t.Fatalf("operators = %+v, %v, want IDs past the deleted ones", ops, err)
	}

	if err := n.keys.Tidy(ctx); err != nil {
		t.Fatal(err)
	}

	if st, err := n.db.EncryptionKeys(ctx); err != nil || len(st.Terms) != 1 {
		t.Fatalf("keys after the restore = %+v, %v", st, err)
	}

	other, err := sql.Open("sqlite3", "file:"+n.path+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = other.Close() }()

	var (
		mode  string
		names []string
	)

	if err := other.QueryRowContext(ctx, `PRAGMA journal_mode`).Scan(&mode); err != nil || mode != "wal" {
		t.Fatalf("journal mode after the restore = %q, %v", mode, err)
	}

	rows, err := other.QueryContext(ctx, `SELECT name FROM operators ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}

	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}

		names = append(names, name)
	}

	if err := errors.Join(rows.Err(), rows.Close()); err != nil || len(names) != 2 {
		t.Fatalf("operators seen by another connection = %v, %v", names, err)
	}
}

func TestRestoreOnAnotherNode(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	a := newTestNode(t, nil)
	a.createOperator(t, "Operator A", "10", "pre-shared-key-of-a")
	archive := a.backup(t)

	b := newTestNode(t, nil)

	if err := b.svc.Restore(ctx, bytes.NewReader(archive)); !errors.Is(err, api.ErrUnrestorableBackup) {
		t.Fatalf("restore without the backup's key = %v", err)
	}

	if got := b.psks(t); len(got) != 0 {
		t.Fatalf("operators after a refused restore = %v", got)
	}

	previous := keymanager.KeySource{Type: keymanager.TypeFile, Path: a.keyPath}
	c := newTestNode(t, &previous)

	if err := c.svc.Restore(ctx, bytes.NewReader(archive)); err != nil {
		t.Fatalf("restore with the backup's key as previous_key: %v", err)
	}

	if got := c.psks(t); got["Operator A"] != "pre-shared-key-of-a" {
		t.Fatalf("operators after the restore = %v", got)
	}
}

func TestRestoreRefusesInvalidArchives(t *testing.T) {
	t.Parallel()

	n := newTestNode(t, nil)
	n.createOperator(t, "Operator A", "10", "pre-shared-key-of-a")
	archive := n.backup(t)

	tampered := rewrite(t, archive, func(name string, body []byte) []byte {
		if name == "mocn.db" {
			body = bytes.Clone(body)
			body[len(body)-1] ^= 1
		}

		return body
	})

	for name, body := range map[string][]byte{
		"not gzip":    []byte("not a backup"),
		"tampered db": tampered,
		"no manifest": rewrite(t, archive, func(name string, body []byte) []byte {
			if name == "manifest.json" {
				return nil
			}

			return body
		}),
	} {
		if err := n.svc.Restore(t.Context(), bytes.NewReader(body)); !errors.Is(err, api.ErrInvalidBackup) {
			t.Errorf("%s: restore = %v", name, err)
		}
	}

	if got := n.psks(t); got["Operator A"] != "pre-shared-key-of-a" {
		t.Fatalf("operators after refused restores = %v", got)
	}
}

func member(t *testing.T, archive []byte, name string) []byte {
	t.Helper()

	var found []byte

	rewrite(t, archive, func(n string, body []byte) []byte {
		if n == name {
			found = body
		}

		return body
	})

	if found == nil {
		t.Fatalf("no %s in the backup", name)
	}

	return found
}

func rewrite(t *testing.T, archive []byte, fn func(name string, body []byte) []byte) []byte {
	t.Helper()

	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		t.Fatal(err)
	}

	tr := tar.NewReader(gz)

	var out bytes.Buffer

	gw := gzip.NewWriter(&out)
	tw := tar.NewWriter(gw)

	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}

		if err != nil {
			t.Fatal(err)
		}

		body, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}

		body = fn(h.Name, body)
		if body == nil {
			continue
		}

		if err := tw.WriteHeader(&tar.Header{Name: h.Name, Mode: 0o600, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}

		if _, err := tw.Write(body); err != nil {
			t.Fatal(err)
		}
	}

	if err := errors.Join(tw.Close(), gw.Close()); err != nil {
		t.Fatal(err)
	}

	return out.Bytes()
}
