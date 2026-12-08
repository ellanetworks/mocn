package keymanager

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

const (
	reencryptBatch     = 200
	tidyInterval       = 10 * time.Minute
	upgradeGrace       = 2 * time.Minute
	forgetInterval     = time.Minute
	probeInterval      = time.Minute
	probeRetryInterval = 10 * time.Second
)

func (m *Manager) tidy() {
	select {
	case m.tidying <- struct{}{}:
	default:
	}
}

func (m *Manager) maintain(ctx context.Context) {
	ticker := time.NewTicker(tidyInterval)
	defer ticker.Stop()

	forget := time.NewTicker(forgetInterval)
	defer forget.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-forget.C:
			if err := m.db.ForgetUpgrades(ctx, m.cfg.Now().Add(-upgradeGrace)); err != nil && ctx.Err() == nil {
				m.cfg.Logger.WarnContext(ctx, "failed to forget the data key upgrade entries", slog.Any("error", err))
			}

			continue
		case <-ticker.C:
		case <-m.tidying:
		}

		if !m.keys.Unlocked() {
			continue
		}

		if err := m.Tidy(ctx); err != nil && ctx.Err() == nil {
			m.cfg.Logger.WarnContext(ctx, "failed to move stored secrets to the active data key", slog.Any("error", err))
		}
	}
}

func (m *Manager) Tidy(ctx context.Context) error {
	for {
		stale, undecryptable, err := m.db.ReencryptStale(ctx, reencryptBatch)
		if err != nil {
			return err
		}

		if undecryptable > 0 {
			m.cfg.Logger.ErrorContext(ctx, "stored secrets cannot be decrypted, and stay under an older data key",
				slog.Int("secrets", undecryptable))
		}

		if stale == undecryptable {
			break
		}
	}

	return m.pruneTerms(ctx)
}

func (m *Manager) pruneTerms(ctx context.Context) error {
	m.changeMu.Lock()
	defer m.changeMu.Unlock()

	m.unlockMu.Lock()

	st, err := m.db.EncryptionKeys(ctx)
	if err != nil || len(st.Wraps) != 1 || digestOf(st) != m.installed {
		m.unlockMu.Unlock()
		return err
	}

	unused, err := m.db.UnusedTerms(ctx, st)
	if err != nil || len(unused) == 0 {
		m.unlockMu.Unlock()
		return err
	}

	ck, err := m.currentKey(st)
	if err != nil {
		m.unlockMu.Unlock()
		return err
	}

	sealed, err := m.keys.Prune(ck, unused)
	ck.Zeroize()
	m.unlockMu.Unlock()

	if err != nil {
		return err
	}

	if err := m.db.PruneTerms(ctx, st, sealed, unused); err != nil {
		return err
	}

	m.audit(ctx, "remove_data_keys", fmt.Sprintf("Data keys of terms %v removed: no stored secret uses them", unused))

	return m.unlock(ctx)
}

func (m *Manager) probe(ctx context.Context) {
	interval := probeInterval
	available := true

	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}

		if !m.Status().Initialized {
			continue
		}

		err := m.probeKey()

		m.metrics.setKeyAvailable(err == nil)

		switch {
		case err != nil && available:
			m.cfg.Logger.WarnContext(ctx, "the encryption key is unavailable: this node keeps its loaded keys",
				slog.Any("error", err))
		case err == nil && !available:
			m.cfg.Logger.InfoContext(ctx, "the encryption key is available again")
			m.poke()
		}

		available = err == nil
		interval = probeInterval

		if !available {
			interval = probeRetryInterval
		}
	}
}

func (m *Manager) probeKey() error {
	if err := m.rejectedErr(); err != nil {
		return err
	}

	k, err := m.cfg.Key.load()
	if err != nil {
		m.rejectPIN(err)
		return err
	}

	fingerprint := k.Fingerprint()
	k.Zeroize()

	if unlocked := m.unlockedWith(); m.isConfigured() && unlocked != "" && unlocked != fingerprint {
		return fmt.Errorf("the key at %s is %s, but this node runs on %s: it locks at its next restart unless "+
			"%s is the previous key", m.cfg.Key, fingerprint, unlocked, unlocked)
	}

	return nil
}

type metrics struct {
	locked       prometheus.Gauge
	keyAvailable prometheus.Gauge
}

func newMetrics() metrics {
	m := metrics{
		locked: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "ellamocn_encryption_node_locked",
			Help: "1 when this node cannot unlock its encryption keys.",
		}),
		keyAvailable: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "ellamocn_encryption_key_available",
			Help: "1 when this node can use its configured encryption key. Checked every minute.",
		}),
	}

	m.keyAvailable.Set(1)

	return m
}

func (m metrics) setLocked(locked bool) {
	m.locked.Set(boolValue(locked))
}

func (m metrics) setKeyAvailable(available bool) {
	m.keyAvailable.Set(boolValue(available))
}

func boolValue(b bool) float64 {
	if b {
		return 1
	}

	return 0
}

func (m *Manager) Collectors() []prometheus.Collector {
	return []prometheus.Collector{m.metrics.locked, m.metrics.keyAvailable}
}
