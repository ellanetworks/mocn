package server

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/ellanetworks/mocn/internal/api"
	"github.com/ellanetworks/mocn/internal/config"
	"github.com/ellanetworks/mocn/internal/db"
	"github.com/ellanetworks/mocn/internal/encryption"
	"github.com/ellanetworks/mocn/internal/encryption/keymanager"
	"github.com/ellanetworks/mocn/internal/oidc"
)

const (
	backupFormat     = 1
	backupDatabase   = "mocn.db"
	backupManifest   = "manifest.json"
	backupChecksums  = "SHA256SUMS"
	maxBackupEntries = 3
	maxBackupMeta    = 1 << 20
	maxBackupDB      = 4 << 30
)

func keyManagerConfig(e config.Encryption, dbPath string, logger *slog.Logger) keymanager.Config {
	cfg := keymanager.Config{Key: keySource(e.Key), Dir: filepath.Dir(dbPath), Logger: logger}

	if cfg.Key.Type == "" {
		cfg.Key.Type = keymanager.TypeFile
	}

	if cfg.Key.Type == keymanager.TypeFile && cfg.Key.Path == "" {
		cfg.Key.Path = filepath.Join(filepath.Dir(dbPath), keymanager.DefaultKeyFile)
	}

	if e.PreviousKey != nil {
		p := keySource(*e.PreviousKey)
		cfg.Previous = &p
	}

	return cfg
}

func keySource(k config.EncryptionKey) keymanager.KeySource {
	s := keymanager.KeySource{Type: k.Type, Path: k.File.Path}

	if p := k.PKCS11; p != nil {
		s.PKCS11 = &encryption.PKCS11Config{
			Library: p.Library, TokenLabel: p.TokenLabel, Slot: p.Slot, PINFile: p.PINFile, KeyLabel: p.KeyLabel,
			Mechanism: p.Mechanism,
		}
	}

	return s
}

type secretsHolder struct {
	current atomic.Pointer[db.Secrets]
}

func (h *secretsHolder) load(ctx context.Context, d *db.DB) error {
	s, err := d.Secrets(ctx)
	if err != nil {
		h.current.Store(&db.Secrets{})
		return err
	}

	h.current.Store(&s)

	return nil
}

func (h *secretsHolder) jwt() []byte {
	if s := h.current.Load(); s != nil {
		return s.JWT
	}

	return nil
}

func (h *secretsHolder) cookieKey() []byte {
	if s := h.current.Load(); s != nil {
		return s.OIDCCookieKey
	}

	return nil
}

type encryptionService struct {
	db      *db.DB
	keys    *keymanager.Manager
	scratch string
	now     func() time.Time
	logger  *slog.Logger
	changed func(ctx context.Context)
}

func (s *encryptionService) Locked() bool {
	return s.keys.Status().Locked
}

func (s *encryptionService) RotateKeys(ctx context.Context) (uint32, error) {
	st, err := s.keys.Rotate(ctx)
	return st.ActiveTerm, err
}

type manifest struct {
	Format    int       `json:"format"`
	Schema    int       `json:"schema"`
	CreatedAt time.Time `json:"created_at"`
}

func (s *encryptionService) Backup(ctx context.Context, w io.Writer) error {
	if !s.keys.Keys().Unlocked() {
		return encryption.ErrLocked
	}

	path, schema, err := s.db.CopyTo(ctx, s.scratch)
	if err != nil {
		return err
	}

	defer func() { _ = os.Remove(path) }()

	if err := db.StripSecrets(ctx, path); err != nil {
		return fmt.Errorf("leave the secrets out: %w", err)
	}

	m, err := json.MarshalIndent(manifest{Format: backupFormat, Schema: schema, CreatedAt: s.now().UTC()}, "", "  ")
	if err != nil {
		return err
	}

	sum, size, err := fileDigest(path)
	if err != nil {
		return err
	}

	manifestSum := sha256.Sum256(m)
	checksums := fmt.Sprintf("%s  %s\n%s  %s\n", sum, backupDatabase, hex.EncodeToString(manifestSum[:]), backupManifest)

	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)

	for _, e := range []struct {
		name string
		body []byte
	}{{backupManifest, m}, {backupChecksums, []byte(checksums)}} {
		if err := tw.WriteHeader(&tar.Header{Name: e.name, Mode: 0o600, Size: int64(len(e.body))}); err != nil {
			return err
		}

		if _, err := tw.Write(e.body); err != nil {
			return err
		}
	}

	if err := tw.WriteHeader(&tar.Header{Name: backupDatabase, Mode: 0o600, Size: size}); err != nil {
		return err
	}

	f, err := os.Open(path) // #nosec G304
	if err != nil {
		return err
	}

	defer func() { _ = f.Close() }()

	if _, err := io.Copy(tw, f); err != nil {
		return err
	}

	return errors.Join(tw.Close(), gz.Close())
}

func fileDigest(path string) (string, int64, error) {
	f, err := os.Open(path) // #nosec G304
	if err != nil {
		return "", 0, err
	}

	defer func() { _ = f.Close() }()

	h := sha256.New()

	size, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}

	return hex.EncodeToString(h.Sum(nil)), size, nil
}

func (s *encryptionService) Restore(ctx context.Context, r io.Reader) error {
	if err := os.MkdirAll(s.scratch, 0o700); err != nil {
		return err
	}

	dir, err := os.MkdirTemp(s.scratch, "restore-*")
	if err != nil {
		return err
	}

	defer func() { _ = os.RemoveAll(dir) }()

	m, path, err := extract(r, dir)
	if err != nil {
		return err
	}

	if err := db.CheckBackupSchema(ctx, path, m.Schema); err != nil {
		return fmt.Errorf("%w: %w", api.ErrInvalidBackup, err)
	}

	unlock := s.keys.LockChanges()
	defer unlock()

	if !s.keys.Keys().Unlocked() {
		return encryption.ErrLocked
	}

	backupKeys, err := db.BackupEncryptionKeys(ctx, path)
	if err != nil {
		return fmt.Errorf("%w: read its encryption state: %w", api.ErrInvalidBackup, err)
	}

	if !backupKeys.Initialized() {
		return fmt.Errorf("%w: it has no encryption keys", api.ErrInvalidBackup)
	}

	keyring, err := s.keys.BackupKeyring(backupKeys)
	if err != nil {
		return fmt.Errorf("%w: %w", api.ErrUnrestorableBackup, err)
	}

	defer keyring.Zeroize()

	if err := db.Upgrade(ctx, path); err != nil {
		return fmt.Errorf("%w: upgrade it: %w", api.ErrInvalidBackup, err)
	}

	if err := db.ReencryptBackup(ctx, path, keyring, s.keys.Keys()); err != nil {
		return fmt.Errorf("%w: re-encrypt it under this node's keys: %w", api.ErrUnrestorableBackup, err)
	}

	live, err := s.db.Sequences(ctx)
	if err != nil {
		return err
	}

	if err := db.RaiseSequences(ctx, path, live); err != nil {
		return fmt.Errorf("keep the IDs moving forward: %w", err)
	}

	if err := s.db.KeepLocalState(ctx, path); err != nil {
		return fmt.Errorf("keep this node's secrets and keys: %w", err)
	}

	if err := s.db.Install(ctx, path); err != nil {
		return err
	}

	s.changed(context.WithoutCancel(ctx))

	return nil
}

func extract(r io.Reader, dir string) (manifest, string, error) {
	invalid := func(err error) error {
		return fmt.Errorf("%w: %w", api.ErrInvalidBackup, err)
	}

	gz, err := gzip.NewReader(r)
	if err != nil {
		return manifest{}, "", invalid(err)
	}

	tr := tar.NewReader(gz)

	var (
		manifestRaw, sums []byte
		path, digest      string
	)

	for range maxBackupEntries {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}

		if err != nil {
			return manifest{}, "", invalid(err)
		}

		switch h.Name {
		case backupManifest:
			if manifestRaw != nil {
				return manifest{}, "", invalid(errors.New("two manifests"))
			}

			if manifestRaw, err = io.ReadAll(io.LimitReader(tr, maxBackupMeta)); err != nil {
				return manifest{}, "", invalid(err)
			}
		case backupChecksums:
			if sums != nil {
				return manifest{}, "", invalid(errors.New("two checksum files"))
			}

			if sums, err = io.ReadAll(io.LimitReader(tr, maxBackupMeta)); err != nil {
				return manifest{}, "", invalid(err)
			}
		case backupDatabase:
			if path != "" {
				return manifest{}, "", invalid(errors.New("two databases"))
			}

			path = filepath.Join(dir, backupDatabase)

			f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // #nosec G304
			if err != nil {
				return manifest{}, "", err
			}

			h := sha256.New()

			n, err := io.CopyN(io.MultiWriter(f, h), tr, maxBackupDB+1)
			if err != nil && !errors.Is(err, io.EOF) {
				_ = f.Close()
				return manifest{}, "", invalid(err)
			}

			if n > maxBackupDB {
				_ = f.Close()
				return manifest{}, "", invalid(fmt.Errorf("%s is larger than %d bytes", backupDatabase, int64(maxBackupDB)))
			}

			if err := f.Close(); err != nil {
				return manifest{}, "", err
			}

			digest = hex.EncodeToString(h.Sum(nil))
		default:
			return manifest{}, "", invalid(fmt.Errorf("unexpected file %q", h.Name))
		}
	}

	if manifestRaw == nil || sums == nil || path == "" {
		return manifest{}, "", invalid(fmt.Errorf("missing %s, %s or %s", backupManifest, backupChecksums, backupDatabase))
	}

	manifestSum := sha256.Sum256(manifestRaw)
	want := map[string]string{backupDatabase: digest, backupManifest: hex.EncodeToString(manifestSum[:])}

	for line := range strings.SplitSeq(strings.TrimSpace(string(sums)), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 || want[fields[1]] != fields[0] {
			return manifest{}, "", invalid(fmt.Errorf("checksum mismatch on %q", line))
		}

		delete(want, fields[1])
	}

	if len(want) != 0 {
		return manifest{}, "", invalid(errors.New("no checksum for every file"))
	}

	var m manifest
	if err := json.Unmarshal(manifestRaw, &m); err != nil {
		return manifest{}, "", invalid(err)
	}

	switch {
	case m.Format != backupFormat:
		return manifest{}, "", invalid(fmt.Errorf("format %d", m.Format))
	case m.Schema > db.SchemaVersion():
		return manifest{}, "", invalid(fmt.Errorf("schema %d is newer than this version's %d", m.Schema, db.SchemaVersion()))
	case m.Schema < db.EncryptionSchema():
		return manifest{}, "", invalid(fmt.Errorf("schema %d predates encryption at rest", m.Schema))
	}

	return m, path, nil
}

func reloadOIDC(ctx context.Context, d *db.DB, live *oidc.Live) error {
	o, err := d.GetOIDC(ctx)
	if err != nil {
		return err
	}

	live.Reload(o)

	return nil
}
