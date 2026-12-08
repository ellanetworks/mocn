package keymanager_test

import (
	"bytes"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ellanetworks/mocn/internal/db"
	"github.com/ellanetworks/mocn/internal/encryption"
	"github.com/ellanetworks/mocn/internal/encryption/keymanager"
	"github.com/ellanetworks/mocn/internal/encryption/softhsmtest"
)

func TestMain(m *testing.M) {
	code := m.Run()

	softhsmtest.Remove()
	os.Exit(code)
}

type node struct {
	dir  string
	db   *db.DB
	keys *keymanager.Manager
}

func fileKey(path string) keymanager.KeySource {
	return keymanager.KeySource{Type: keymanager.TypeFile, Path: path}
}

func open(t *testing.T, dir string, key keymanager.KeySource, previous *keymanager.KeySource) *node {
	t.Helper()

	d, err := db.Open(t.Context(), filepath.Join(dir, "mocn.db"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = d.Close() })

	m := keymanager.New(d, keymanager.Config{Key: key, Previous: previous, Dir: dir})
	m.Start(t.Context())

	return &node{dir: dir, db: d, keys: m}
}

func reopen(t *testing.T, n *node, key keymanager.KeySource, previous *keymanager.KeySource) *node {
	t.Helper()

	if err := n.db.Close(); err != nil {
		t.Fatal(err)
	}

	return open(t, n.dir, key, previous)
}

func secrets(t *testing.T, n *node) db.Secrets {
	t.Helper()

	s, err := n.db.Secrets(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	return s
}

func TestFirstStartCreatesTheKeyFile(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	keyPath := filepath.Join(dir, keymanager.DefaultKeyFile)
	n := open(t, dir, fileKey(keyPath), nil)

	st := n.keys.Status()
	if !st.Initialized || st.Locked || st.ActiveTerm != 1 || st.Fingerprint == "" {
		t.Fatalf("status = %+v", st)
	}

	info, err := os.Stat(keyPath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("key file %v, %v", info, err)
	}

	first := secrets(t, n)
	if len(first.JWT) != 32 || len(first.OIDCCookieKey) != 32 {
		t.Fatalf("secrets = %+v", first)
	}

	n = reopen(t, n, fileKey(keyPath), nil)

	if st := n.keys.Status(); st.Locked || st.Fingerprint != n.keys.Status().Fingerprint {
		t.Fatalf("status after a restart = %+v", st)
	}

	if again := secrets(t, n); !bytes.Equal(again.JWT, first.JWT) {
		t.Fatal("the JWT secret changed across a restart")
	}
}

func TestAWrongKeyLocksAndTheRightKeyUnlocks(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	keyPath := filepath.Join(dir, keymanager.DefaultKeyFile)
	n := open(t, dir, fileKey(keyPath), nil)
	want := secrets(t, n)

	saved, err := os.ReadFile(keyPath)
	if err != nil {
		t.Fatal(err)
	}

	if err := os.Remove(keyPath); err != nil {
		t.Fatal(err)
	}

	if _, err := encryption.GenerateFileKey(keyPath); err != nil {
		t.Fatal(err)
	}

	n = reopen(t, n, fileKey(keyPath), nil)

	st := n.keys.Status()
	if !st.Locked || !st.Initialized || st.Detail == "" {
		t.Fatalf("status with a wrong key = %+v", st)
	}

	if _, err := n.db.Secrets(t.Context()); !errors.Is(err, encryption.ErrLocked) {
		t.Fatalf("Secrets while locked = %v", err)
	}

	unlocked := make(chan bool, 1)

	n.keys.OnChange(func(locked bool) { unlocked <- !locked })

	if err := os.WriteFile(keyPath, saved, 0o600); err != nil {
		t.Fatal(err)
	}

	go n.keys.Run(t.Context())

	select {
	case ok := <-unlocked:
		if !ok {
			t.Fatal("locked again")
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the node did not unlock")
	}

	if got := secrets(t, n); !bytes.Equal(got.JWT, want.JWT) {
		t.Fatal("the JWT secret changed")
	}
}

func TestAMissingKeyFileLocksAnInitializedNode(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	keyPath := filepath.Join(dir, keymanager.DefaultKeyFile)
	n := open(t, dir, fileKey(keyPath), nil)

	if err := os.Remove(keyPath); err != nil {
		t.Fatal(err)
	}

	n = reopen(t, n, fileKey(keyPath), nil)

	if st := n.keys.Status(); !st.Locked {
		t.Fatalf("status = %+v", st)
	}

	if _, err := os.Stat(keyPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a new key file was created: %v", err)
	}
}

func TestRotateReencryptsAndPrunes(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	keyPath := filepath.Join(dir, keymanager.DefaultKeyFile)
	n := open(t, dir, fileKey(keyPath), nil)
	want := secrets(t, n)

	id := createPSKOperator(t, n.db)

	for term := uint32(2); term <= 3; term++ {
		st, err := n.keys.Rotate(t.Context())
		if err != nil || st.ActiveTerm != term {
			t.Fatalf("Rotate = %+v, %v", st, err)
		}
	}

	if err := n.keys.Tidy(t.Context()); err != nil {
		t.Fatal(err)
	}

	st, err := n.db.EncryptionKeys(t.Context())
	if err != nil || st.ActiveTerm != 3 || len(st.Terms) != 1 || st.Terms[0] != 3 {
		t.Fatalf("keys after tidying = %+v, %v", st, err)
	}

	if got := secrets(t, n); !bytes.Equal(got.JWT, want.JWT) || !bytes.Equal(got.OIDCCookieKey, want.OIDCCookieKey) {
		t.Fatal("the secrets changed")
	}

	if o := operator(t, n.db); o.ID != id || o.IPsec.PSK != "a-pre-shared-key-of-16+" || o.SecretsErr != nil {
		t.Fatalf("operator = %+v", o)
	}

	n = reopen(t, n, fileKey(keyPath), nil)

	if st := n.keys.Status(); st.Locked || st.ActiveTerm != 3 {
		t.Fatalf("status after a restart = %+v", st)
	}
}

func TestChangeTheKeyFile(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	keyPath := filepath.Join(dir, keymanager.DefaultKeyFile)
	previousPath := filepath.Join(dir, "encryption-previous.key")
	n := open(t, dir, fileKey(keyPath), nil)
	want := secrets(t, n)
	createPSKOperator(t, n.db)
	old := n.keys.Status().Fingerprint

	if err := os.Rename(keyPath, previousPath); err != nil {
		t.Fatal(err)
	}

	next, err := encryption.GenerateFileKey(keyPath)
	if err != nil {
		t.Fatal(err)
	}

	previous := fileKey(previousPath)
	n = reopen(t, n, fileKey(keyPath), &previous)

	changeKey(t, n, next.Fingerprint())

	if got := secrets(t, n); !bytes.Equal(got.JWT, want.JWT) {
		t.Fatal("the JWT secret changed")
	}

	if o := operator(t, n.db); o.IPsec.PSK != "a-pre-shared-key-of-16+" || o.SecretsErr != nil {
		t.Fatalf("operator = %+v", o)
	}

	if err := os.Remove(previousPath); err != nil {
		t.Fatal(err)
	}

	n = reopen(t, n, fileKey(keyPath), nil)

	if st := n.keys.Status(); st.Locked || st.Fingerprint != next.Fingerprint() || st.Fingerprint == old {
		t.Fatalf("status with the new key only = %+v", st)
	}
}

func changeKey(t *testing.T, n *node, target string) {
	t.Helper()

	go n.keys.Run(t.Context())

	deadline := time.Now().Add(30 * time.Second)

	for {
		st, err := n.db.EncryptionKeys(t.Context())
		if err != nil {
			t.Fatal(err)
		}

		if len(st.Wraps) == 1 && st.Wraps[0].Fingerprint == target && n.keys.Status().ActiveTerm == st.ActiveTerm {
			if err := n.keys.Tidy(t.Context()); err != nil {
				t.Fatal(err)
			}

			if st, err = n.db.EncryptionKeys(t.Context()); err != nil {
				t.Fatal(err)
			}

			if len(st.Terms) == 1 {
				return
			}
		}

		if time.Now().After(deadline) {
			t.Fatalf("the key did not change to %s: wraps %+v, status %+v", target, st.Wraps, n.keys.Status())
		}

		time.Sleep(20 * time.Millisecond)
	}
}

func TestARolledBackDatabaseLocks(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	keyPath := filepath.Join(dir, keymanager.DefaultKeyFile)
	n := open(t, dir, fileKey(keyPath), nil)

	saved := copyDB(t, n)

	if _, err := n.keys.Rotate(t.Context()); err != nil {
		t.Fatal(err)
	}

	if err := n.db.Close(); err != nil {
		t.Fatal(err)
	}

	restoreDB(t, n, saved)

	n = open(t, dir, fileKey(keyPath), nil)

	if st := n.keys.Status(); !st.Locked || !strings.Contains(st.Detail, keymanager.ErrKeysRolledBack.Error()) {
		t.Fatalf("status of a rolled back database = %+v", st)
	}
}

func copyDB(t *testing.T, n *node) string {
	t.Helper()

	path, _, err := n.db.CopyTo(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	return path
}

func restoreDB(t *testing.T, n *node, saved string) {
	t.Helper()

	target := filepath.Join(n.dir, "mocn.db")

	for _, suffix := range []string{"-wal", "-shm"} {
		_ = os.Remove(target + suffix)
	}

	raw, err := os.ReadFile(saved)
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(target, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestBackupKeyringNeedsAMatchingKey(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	keyPath := filepath.Join(dir, keymanager.DefaultKeyFile)
	n := open(t, dir, fileKey(keyPath), nil)

	st, err := n.db.EncryptionKeys(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	keyring, err := n.keys.BackupKeyring(st)
	if err != nil {
		t.Fatal(err)
	}

	keyring.Zeroize()

	other := open(t, t.TempDir(), fileKey(filepath.Join(t.TempDir(), "other.key")), nil)

	if _, err := other.keys.BackupKeyring(st); !errors.Is(err, keymanager.ErrUnrestorable) {
		t.Fatalf("BackupKeyring with another key = %v", err)
	}

	previous := fileKey(keyPath)
	withPrevious := open(t, t.TempDir(), fileKey(filepath.Join(t.TempDir(), "third.key")), &previous)

	keyring, err = withPrevious.keys.BackupKeyring(st)
	if err != nil {
		t.Fatalf("BackupKeyring with the key as previous_key: %v", err)
	}

	keyring.Zeroize()
}

func createPSKOperator(t *testing.T, d *db.DB) int64 {
	t.Helper()

	id, err := d.CreateOperator(t.Context(), db.Operator{
		Name:  "Operator A",
		PLMNs: []db.PLMN{{MCC: "999", MNC: "70"}},
		MMEs:  []db.CoreNode{{TNLAddresses: []string{"10.0.2.1"}}},
		IPsec: &db.IPsec{
			SeGWAddress: "segw.example", Auth: db.IPsecPSK, PSK: "a-pre-shared-key-of-16+", InnerIPv4: netip.MustParseAddr("192.0.2.10"),
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	return id
}

func operator(t *testing.T, d *db.DB) db.Operator {
	t.Helper()

	o, err := d.GetOperator(t.Context(), "Operator A")
	if err != nil {
		t.Fatal(err)
	}

	return o
}
