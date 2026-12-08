package keymanager

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/ellanetworks/mocn/internal/db"
	"github.com/ellanetworks/mocn/internal/encryption"
)

const highWaterFile = "encryption.term"

var ErrKeysRolledBack = errors.New("the encryption keys were rolled back")

type highWater struct {
	KeyringID  []byte `json:"keyring_id"`
	ActiveTerm uint32 `json:"active_term"`
}

func (m *Manager) highWaterPath() string {
	return filepath.Join(m.cfg.Dir, highWaterFile)
}

func (m *Manager) checkHighWater(st db.EncryptionKeys) error {
	raw, err := os.ReadFile(m.highWaterPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}

	if err != nil {
		return err
	}

	var hw highWater
	if err := json.Unmarshal(raw, &hw); err != nil {
		return fmt.Errorf("read %s: %w", m.highWaterPath(), err)
	}

	if bytes.Equal(hw.KeyringID, st.KeyringID) && st.ActiveTerm < hw.ActiveTerm {
		return fmt.Errorf("%w: the active term is %d, and this node has seen %d", ErrKeysRolledBack, st.ActiveTerm,
			hw.ActiveTerm)
	}

	return nil
}

func (m *Manager) raiseHighWater(st db.EncryptionKeys) error {
	raw, err := os.ReadFile(m.highWaterPath())
	if err == nil {
		var hw highWater
		if json.Unmarshal(raw, &hw) == nil && bytes.Equal(hw.KeyringID, st.KeyringID) && hw.ActiveTerm >= st.ActiveTerm {
			return nil
		}
	}

	data, err := json.Marshal(highWater{KeyringID: st.KeyringID, ActiveTerm: st.ActiveTerm})
	if err != nil {
		return err
	}

	return writeFile(m.highWaterPath(), data)
}

func writeFile(path string, data []byte) error {
	tmp := path + ".tmp"

	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600) // #nosec G304
	if err != nil {
		return err
	}

	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}

	if err := errors.Join(f.Sync(), f.Close()); err != nil {
		return err
	}

	if err := os.Rename(tmp, path); err != nil {
		return err
	}

	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}

	return errors.Join(dir.Sync(), dir.Close())
}

func (m *Manager) unlockedWith() string {
	if !m.keys.Unlocked() {
		return ""
	}

	return m.Status().Fingerprint
}

func (m *Manager) Rotate(ctx context.Context) (Status, error) {
	m.changeMu.Lock()
	defer m.changeMu.Unlock()

	change, err := m.prepareRotation(ctx)
	if err != nil {
		return Status{}, err
	}

	if err := m.db.ChangeKeys(ctx, change); err != nil {
		return Status{}, err
	}

	_ = m.unlock(ctx)

	m.tidy()

	s := m.Status()
	s.ActiveTerm = change.Term

	return s, nil
}

func (m *Manager) prepareRotation(ctx context.Context) (db.KeyChange, error) {
	m.unlockMu.Lock()
	defer m.unlockMu.Unlock()

	if err := m.unlockLocked(ctx); err != nil && !m.keys.Unlocked() {
		return db.KeyChange{}, fmt.Errorf("%w: %w", ErrLocked, err)
	}

	st, err := m.db.EncryptionKeys(ctx)
	if err != nil {
		return db.KeyChange{}, err
	}

	switch {
	case !st.Initialized():
		return db.KeyChange{}, ErrNotInitialized
	case len(st.Wraps) != 1:
		return db.KeyChange{}, db.ErrKeyChange
	case digestOf(st) != m.installed:
		return db.KeyChange{}, db.ErrKeysChanged
	}

	ck, err := m.currentKey(st)
	if err != nil {
		return db.KeyChange{}, err
	}

	defer ck.Zeroize()

	return m.prepareChange(ctx, st, ck, false)
}

func (m *Manager) prepareChange(ctx context.Context, st db.EncryptionKeys, ck encryption.ClusterKey,
	retire bool,
) (db.KeyChange, error) {
	sealed, next, upgrade, err := m.keys.Rotate(ck)
	if err != nil {
		return db.KeyChange{}, err
	}

	defer next.Zeroize()

	return m.db.PrepareKeyChange(ctx, st, retire, sealed, next, upgrade)
}

type keyChange struct {
	add    *encryption.RootWrap
	retire *db.KeyChange
	target string
	st     db.EncryptionKeys
}

func (m *Manager) changeKey(ctx context.Context) error {
	m.changeMu.Lock()
	defer m.changeMu.Unlock()

	for {
		c, err := m.planKeyChange(ctx)
		if err != nil || c == nil {
			return err
		}

		switch {
		case c.add != nil:
			if err := m.db.AddRootWrap(ctx, c.st, *c.add); err != nil {
				return fmt.Errorf("add the encryption key %s: %w", c.target, err)
			}

			m.audit(ctx, "add_encryption_key", "Encryption key "+c.target+" added")
		case c.retire != nil:
			if err := m.db.ChangeKeys(ctx, *c.retire); err != nil {
				return fmt.Errorf("retire the previous encryption key: %w", err)
			}

			m.audit(ctx, "retire_encryption_key", "This node uses the encryption key "+c.target+
				": the previous key is no longer used, and new data keys replace the old ones")
			m.tidy()
		}

		if err := m.unlock(ctx); err != nil {
			return err
		}
	}
}

func (m *Manager) planKeyChange(ctx context.Context) (*keyChange, error) {
	m.unlockMu.Lock()
	defer m.unlockMu.Unlock()

	if !m.keys.Unlocked() {
		return nil, nil
	}

	st, err := m.db.EncryptionKeys(ctx)
	if err != nil || !st.Initialized() {
		return nil, err
	}

	if m.isConfigured() && len(st.Wraps) == 1 {
		return nil, nil
	}

	target, err := m.cfg.Key.load()
	if err != nil {
		m.cfg.Logger.WarnContext(ctx, "cannot load the encryption key to change to it", slog.String("key",
			m.cfg.Key.String()), slog.Any("error", err))

		return nil, nil
	}

	defer target.Zeroize()

	c := &keyChange{st: st, target: target.Fingerprint()}

	if !hasWrap(st, target) {
		if len(st.Wraps) != 1 {
			m.cfg.Logger.WarnContext(ctx, "a change to another encryption key is in progress: finish it before "+
				"changing to "+c.target, slog.Any("keys", fingerprints(st)))

			return nil, nil
		}

		from, err := m.currentKey(st)
		if err != nil {
			return nil, err
		}

		defer from.Zeroize()

		w, err := encryption.Rewrap(target, st.Wraps, st.Keyring, st.KeyringID, from)
		if err != nil {
			return nil, err
		}

		c.add = &w

		return c, nil
	}

	if len(st.Wraps) == 1 || m.unlockedWith() != c.target {
		m.installed = [32]byte{}
		return nil, m.unlockLocked(ctx)
	}

	if digestOf(st) != m.installed {
		return nil, nil
	}

	change, err := m.prepareChange(ctx, st, target, true)
	if err != nil {
		return nil, err
	}

	c.retire = &change

	return c, nil
}

func (m *Manager) LockChanges() func() {
	m.changeMu.Lock()
	return m.changeMu.Unlock
}

func (m *Manager) BackupKeyring(backup db.EncryptionKeys) (*encryption.Keyring, error) {
	m.unlockMu.Lock()
	defer m.unlockMu.Unlock()

	var tried []string

	for _, source := range m.sources() {
		k, err := source.load()
		if err != nil {
			continue
		}

		tried = append(tried, k.Fingerprint())

		if !hasWrap(backup, k) {
			k.Zeroize()
			continue
		}

		keyring, err := encryption.Unlock(k, backup.Wraps, backup.Keyring, backup.KeyringID)
		k.Zeroize()

		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrUnrestorable, err)
		}

		if keyring.ActiveTerm() != backup.ActiveTerm {
			keyring.Zeroize()

			return nil, fmt.Errorf("%w: its keyring's active term %d is not its state's %d", ErrUnrestorable,
				keyring.ActiveTerm(), backup.ActiveTerm)
		}

		return keyring, nil
	}

	return nil, fmt.Errorf("%w: it is encrypted under the key %v, and this node has %v: configure that key as "+
		"encryption.previous_key", ErrUnrestorable, fingerprints(backup), tried)
}
