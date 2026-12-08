package keymanager

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/ellanetworks/mocn/internal/db"
	"github.com/ellanetworks/mocn/internal/encryption"
)

const (
	TypeFile   = encryption.TypeFile
	TypePKCS11 = encryption.TypePKCS11

	DefaultKeyFile   = "encryption.key"
	unlockMinBackoff = 5 * time.Second
	unlockMaxBackoff = time.Minute
)

var (
	ErrLocked         = encryption.ErrLocked
	ErrNotInitialized = db.ErrNotInitialized
	ErrUnrestorable   = errors.New("this node cannot restore the backup")

	errNoKeyFile = errors.New("no encryption key file")
)

type KeySource struct {
	Type   string
	Path   string
	PKCS11 *encryption.PKCS11Config
}

func (s KeySource) load() (encryption.ClusterKey, error) {
	if s.Type == TypePKCS11 {
		if s.PKCS11 == nil {
			return nil, errors.New("the pkcs11 key has no configuration")
		}

		return encryption.LoadPKCS11Key(*s.PKCS11)
	}

	return encryption.LoadFileKey(s.Path)
}

func (s KeySource) String() string {
	if s.Type == TypePKCS11 && s.PKCS11 != nil {
		return "the pkcs11 key " + s.PKCS11.KeyLabel
	}

	return s.Path
}

type Config struct {
	Key      KeySource
	Previous *KeySource
	Dir      string
	Logger   *slog.Logger
	Now      func() time.Time
}

type Status struct {
	Initialized bool
	Locked      bool
	Fingerprint string
	ActiveTerm  uint32
	Detail      string
}

type Manager struct {
	db      *db.DB
	cfg     Config
	keys    encryption.Keys
	metrics metrics

	wake    chan struct{}
	changed chan struct{}
	tidying chan struct{}

	unlockMu  sync.Mutex
	installed [sha256.Size]byte
	changeMu  sync.Mutex

	mu         sync.Mutex
	status     Status
	configured bool
	rejected   error
	onChange   func(locked bool)
}

func New(d *db.DB, cfg Config) *Manager {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}

	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.DiscardHandler)
	}

	m := &Manager{
		db: d, cfg: cfg, metrics: newMetrics(), wake: make(chan struct{}, 1), changed: make(chan struct{}, 1),
		tidying: make(chan struct{}, 1),
	}

	d.SetKeys(&m.keys)

	return m
}

func (m *Manager) OnChange(fn func(locked bool)) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.onChange = fn
}

func (m *Manager) Keys() *encryption.Keys {
	return &m.keys
}

func (m *Manager) Changed() <-chan struct{} {
	return m.changed
}

func (m *Manager) Start(ctx context.Context) {
	_ = m.unlock(ctx)
}

func (m *Manager) Run(ctx context.Context) {
	var wg sync.WaitGroup

	wg.Go(func() { m.run(ctx) })
	wg.Go(func() { m.maintain(ctx) })
	wg.Go(func() { m.probe(ctx) })

	wg.Wait()
}

func (m *Manager) poke() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

func (m *Manager) Poke() {
	m.poke()
}

func (m *Manager) run(ctx context.Context) {
	var backoff time.Duration

	for {
		var retry <-chan time.Time

		err := m.unlock(ctx)
		if err == nil {
			err = m.changeKey(ctx)
			if err != nil && ctx.Err() == nil {
				m.cfg.Logger.WarnContext(ctx, "failed to change the encryption key", slog.Any("error", err))
			}
		}

		switch {
		case m.rejectedErr() != nil:
		case err != nil && ctx.Err() == nil:
			backoff = min(max(2*backoff, unlockMinBackoff), unlockMaxBackoff)
			retry = time.After(backoff)
		default:
			backoff = 0

			m.tidy()
		}

		select {
		case <-ctx.Done():
			m.keys.Lock()
			return
		case <-m.wake:
		case <-retry:
		}
	}
}

func (m *Manager) unlock(ctx context.Context) error {
	m.unlockMu.Lock()
	defer m.unlockMu.Unlock()

	return m.unlockLocked(ctx)
}

func (m *Manager) unlockLocked(ctx context.Context) error {
	if err := m.rejectedErr(); err != nil {
		return err
	}

	st, err := m.db.EncryptionKeys(ctx)
	if err != nil {
		m.setDetail(err)
		return err
	}

	if !st.Initialized() {
		return m.bootstrap(ctx)
	}

	digest := digestOf(st)
	if m.keys.Unlocked() && digest == m.installed {
		return nil
	}

	if err := m.checkHighWater(st); err != nil {
		m.lock(st, "", err)
		return err
	}

	advanced := m.advance(st)
	if advanced {
		if err := m.raiseHighWater(st); err != nil {
			return m.fail(st, m.Status().Fingerprint, fmt.Errorf("record the active term: %w", err))
		}

		m.installed = digest
		m.set(Status{Initialized: true, Fingerprint: m.Status().Fingerprint, ActiveTerm: st.ActiveTerm}, nil)
		m.signal()

		if m.isConfigured() {
			return nil
		}
	}

	err = m.unlockWithKey(ctx, st, digest)
	if err != nil && advanced {
		return nil
	}

	return err
}

func (m *Manager) bootstrap(ctx context.Context) error {
	ck, err := m.cfg.Key.load()
	if errors.Is(err, fs.ErrNotExist) && m.cfg.Key.Type != TypePKCS11 {
		ck, err = encryption.GenerateFileKey(m.cfg.Key.Path)
		if err == nil {
			m.cfg.Logger.InfoContext(ctx, "encryption key file created", slog.String("path", m.cfg.Key.Path),
				slog.String("key", ck.Fingerprint()))
		}
	}

	if err != nil {
		err = fmt.Errorf("the encryption key: %w", err)
		m.rejectPIN(err)
		m.lock(db.EncryptionKeys{}, "", err)

		return err
	}

	defer ck.Zeroize()

	sealed, keyring, err := encryption.Initialize(ck)
	if err != nil {
		m.lock(db.EncryptionKeys{}, ck.Fingerprint(), err)
		return err
	}

	m.keys.Install(keyring)

	if err := m.db.InitializeEncryption(ctx, sealed); err != nil {
		m.keys.Lock()
		m.lock(db.EncryptionKeys{}, ck.Fingerprint(), err)

		return err
	}

	m.installed = [sha256.Size]byte{}
	m.keys.Lock()

	if err := m.unlockLocked(ctx); err != nil {
		return err
	}

	m.audit(ctx, "initialize_encryption", "Encryption initialized with key "+ck.Fingerprint())

	return nil
}

func (m *Manager) advance(st db.EncryptionKeys) bool {
	if !m.keys.Unlocked() {
		return false
	}

	return m.keys.Advance(st.KeyringID, st.ActiveTerm, st.Terms, st.Upgrades) == nil
}

func (m *Manager) unlockWithKey(ctx context.Context, st db.EncryptionKeys, digest [sha256.Size]byte) error {
	ck, source, err := m.matchingKey(st)
	if err != nil {
		return m.fail(st, "", err)
	}

	fingerprint := ck.Fingerprint()

	keyring, err := encryption.Unlock(ck, st.Wraps, st.Keyring, st.KeyringID)
	ck.Zeroize()

	if err != nil {
		return m.fail(st, fingerprint, err)
	}

	if keyring.ActiveTerm() != st.ActiveTerm || !slices.Equal(keyring.Terms(), st.Terms) {
		keyring.Zeroize()

		return m.fail(st, fingerprint, fmt.Errorf("the keyring's terms %v (active %d) are not the database's %v (active %d)",
			keyring.Terms(), keyring.ActiveTerm(), st.Terms, st.ActiveTerm))
	}

	if err := m.raiseHighWater(st); err != nil {
		keyring.Zeroize()

		return m.fail(st, fingerprint, fmt.Errorf("record the active term: %w", err))
	}

	wasLocked := !m.keys.Unlocked()

	m.keys.Install(keyring)
	m.installed = digest
	m.setConfigured(source == 0)
	m.set(Status{Initialized: true, Fingerprint: fingerprint, ActiveTerm: st.ActiveTerm}, nil)
	m.signal()

	if wasLocked {
		m.cfg.Logger.InfoContext(ctx, "encryption keys unlocked", slog.String("key", fingerprint),
			slog.Uint64("term", uint64(st.ActiveTerm)))
		m.notify(false)
	}

	return nil
}

func (m *Manager) fail(st db.EncryptionKeys, fingerprint string, err error) error {
	m.rejectPIN(err)

	id, idErr := m.keys.KeyringID()
	if idErr == nil && bytes.Equal(id, st.KeyringID) {
		s := m.Status()
		if s.Detail != err.Error() {
			m.cfg.Logger.Warn("cannot reload the encryption keys: this node keeps its current keys",
				slog.Any("error", err))
		}

		s.Detail = err.Error()
		m.set(s, nil)

		return err
	}

	m.lock(st, fingerprint, err)

	return err
}

func digestOf(st db.EncryptionKeys) [sha256.Size]byte {
	h := sha256.New()
	_ = binary.Write(h, binary.BigEndian, st.ActiveTerm)

	for _, b := range append([][]byte{st.Keyring}, wrapBytes(st)...) {
		_ = binary.Write(h, binary.BigEndian, uint32(len(b)))
		h.Write(b)
	}

	var out [sha256.Size]byte

	copy(out[:], h.Sum(nil))

	return out
}

func wrapBytes(st db.EncryptionKeys) [][]byte {
	out := make([][]byte, 0, 4*len(st.Wraps))
	for _, w := range st.Wraps {
		out = append(out, []byte(w.Fingerprint), []byte(w.Type), []byte(w.Mechanism), w.Wrapped)
	}

	return out
}

func (m *Manager) signal() {
	select {
	case m.changed <- struct{}{}:
	default:
	}
}

func (m *Manager) lock(st db.EncryptionKeys, fingerprint string, err error) {
	wasUnlocked := m.keys.Unlocked()

	if wasUnlocked {
		m.signal()
	}

	m.keys.Lock()
	m.installed = [sha256.Size]byte{}
	m.set(Status{
		Initialized: st.Initialized(), Locked: true, Fingerprint: fingerprint, ActiveTerm: st.ActiveTerm,
		Detail: err.Error(),
	}, err)

	if wasUnlocked {
		m.notify(true)
	}
}

func (m *Manager) notify(locked bool) {
	m.mu.Lock()
	fn := m.onChange
	m.mu.Unlock()

	if fn != nil {
		fn(locked)
	}
}

func (m *Manager) set(s Status, err error) {
	m.mu.Lock()
	previous := m.status
	m.status = s
	m.mu.Unlock()

	m.metrics.setLocked(s.Locked)

	if err != nil && (!previous.Locked || previous.Detail != s.Detail) {
		m.cfg.Logger.Error("encryption keys locked: this node cannot read or write secrets until it unlocks",
			slog.Any("error", err))
	}
}

func (m *Manager) setDetail(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.status.Detail = err.Error()
}

func (m *Manager) rejectPIN(err error) {
	if !errors.Is(err, encryption.ErrPINRejected) {
		return
	}

	m.mu.Lock()
	m.rejected = fmt.Errorf("%w: fix the PIN and restart Ella MOCN", err)
	m.mu.Unlock()
}

func (m *Manager) rejectedErr() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	return m.rejected
}

func (m *Manager) isConfigured() bool {
	m.mu.Lock()
	defer m.mu.Unlock()

	return m.configured
}

func (m *Manager) setConfigured(configured bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.configured = configured
}

func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()

	return m.status
}

func (m *Manager) sources() []KeySource {
	sources := []KeySource{m.cfg.Key}
	if m.cfg.Previous != nil {
		sources = append(sources, *m.cfg.Previous)
	}

	return sources
}

func (m *Manager) currentKey(st db.EncryptionKeys) (encryption.ClusterKey, error) {
	k, _, err := m.matchingKey(st)
	return k, err
}

func (m *Manager) matchingKey(st db.EncryptionKeys) (encryption.ClusterKey, int, error) {
	var (
		loaded []string
		errs   []error
	)

	for i, source := range m.sources() {
		k, err := source.load()
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}

		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", source, err))
			continue
		}

		if hasWrap(st, k) {
			return k, i, nil
		}

		loaded = append(loaded, k.Fingerprint())
		k.Zeroize()
	}

	switch {
	case len(errs) > 0:
		return nil, 0, errors.Join(errs...)
	case len(loaded) == 0:
		return nil, 0, fmt.Errorf("%w at %s", errNoKeyFile, m.cfg.Key)
	}

	return nil, 0, fmt.Errorf("%w: the key %v matches none of the database's keys %v", encryption.ErrNoMatchingWrap,
		loaded, fingerprints(st))
}

func hasWrap(st db.EncryptionKeys, ck encryption.ClusterKey) bool {
	return slices.ContainsFunc(st.Wraps, func(w encryption.RootWrap) bool {
		return w.Fingerprint == ck.Fingerprint() && w.Type == ck.Type() && w.Mechanism == ck.Mechanism()
	})
}

func fingerprints(st db.EncryptionKeys) []string {
	out := make([]string, 0, len(st.Wraps))
	for _, w := range st.Wraps {
		out = append(out, w.Fingerprint)
	}

	return out
}

func (m *Manager) audit(ctx context.Context, action, details string) {
	m.cfg.Logger.InfoContext(ctx, "audit event", slog.String("action", action), slog.String("actor", "system"),
		slog.String("details", details))
}
