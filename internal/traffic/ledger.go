package traffic

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/ellanetworks/mocn/internal/db"
	"github.com/ellanetworks/mocn/internal/gtpu"
	"github.com/prometheus/client_golang/prometheus"
)

const (
	defaultInterval = time.Minute
	defaultMaxKeys  = 100000
	defaultTimeout  = 10 * time.Second
	boundaryLead    = time.Second
	retentionPeriod = 24 * time.Hour
	dropLedgerFull  = "ledger_full"
	dropTimeout     = "timeout"
	dropShutdown    = "shutdown"
	dropInvalidKey  = "invalid_key"
	directionUplink = "uplink"
)

type Store interface {
	WriteTraffic(ctx context.Context, w db.TrafficWrite) error
	GetTrafficSettings(ctx context.Context) (db.TrafficSettings, error)
	PruneTraffic(ctx context.Context, before time.Time) error
	ListOperators(ctx context.Context) ([]db.Operator, error)
}

type Config struct {
	Store    Store
	Usage    func() map[gtpu.UsageKey]gtpu.Counters
	Now      func() time.Time
	Interval time.Duration
	Timeout  time.Duration
	MaxKeys  int
	Logger   *slog.Logger
}

type Ledger struct {
	cfg     Config
	volumes map[db.TrafficKey]db.TrafficVolume
	pruned  time.Time
	dropped *prometheus.CounterVec
}

func New(cfg Config) *Ledger {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}

	if cfg.Interval <= 0 {
		cfg.Interval = defaultInterval
	}

	if cfg.Timeout <= 0 {
		cfg.Timeout = defaultTimeout
	}

	if cfg.MaxKeys <= 0 {
		cfg.MaxKeys = defaultMaxKeys
	}

	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.DiscardHandler)
	}

	l := &Ledger{
		cfg: cfg, volumes: map[db.TrafficKey]db.TrafficVolume{},
		dropped: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "ellamocn_traffic_history_dropped_bytes_total",
			Help: "Octets of user-plane traffic left out of the traffic history, by reason.",
		}, []string{"reason"}),
	}

	for _, r := range []string{dropLedgerFull, dropTimeout, dropShutdown, dropInvalidKey} {
		l.dropped.WithLabelValues(r)
	}

	return l
}

func (l *Ledger) Collectors() []prometheus.Collector {
	return []prometheus.Collector{l.dropped}
}

func (l *Ledger) Run(ctx context.Context) {
	l.prune(ctx)

	timer := time.NewTimer(l.wait(l.cfg.Now()))
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			l.close(context.WithoutCancel(ctx))
			return
		case <-timer.C:
			l.flush(ctx)
			l.prune(ctx)
			timer.Reset(l.wait(l.cfg.Now()))
		}
	}
}

func (l *Ledger) wait(now time.Time) time.Duration {
	d := l.cfg.Interval

	if boundary := now.UTC().Truncate(time.Hour).Add(time.Hour).Add(-boundaryLead).Sub(now); boundary > 0 && boundary < d {
		d = boundary
	}

	return d
}

func (l *Ledger) collect(now time.Time) {
	bucket := now.UTC().Truncate(time.Hour)

	for k, c := range l.cfg.Usage() {
		key := db.TrafficKey{Bucket: bucket, OperatorID: k.Operator, PLMN: k.PLMN, Radio: k.Radio}
		if len(key.PLMN) != 5 && len(key.PLMN) != 6 || key.Radio == "" {
			l.dropped.WithLabelValues(dropInvalidKey).Add(float64(c.Bytes))
			l.cfg.Logger.Warn("dropped user-plane traffic without a valid PLMN or radio", slog.Int64("operator", k.Operator),
				slog.String("plmn", k.PLMN), slog.String("radio", k.Radio), slog.Uint64("bytes", c.Bytes))

			continue
		}

		v := volumeOf(k, c)

		if _, ok := l.volumes[key]; !ok && len(l.volumes) >= l.cfg.MaxKeys {
			l.dropped.WithLabelValues(dropLedgerFull).Add(float64(v.Bytes()))

			continue
		}

		l.volumes[key] = l.volumes[key].Add(v)
	}
}

func volumeOf(k gtpu.UsageKey, c gtpu.Counters) db.TrafficVolume {
	packets, bytes := clamp(c.Packets), clamp(c.Bytes)

	switch {
	case k.Forwarding && k.Direction == directionUplink:
		return db.TrafficVolume{ForwardedUplinkBytes: bytes, ForwardedUplinkPackets: packets}
	case k.Forwarding:
		return db.TrafficVolume{ForwardedDownlinkBytes: bytes, ForwardedDownlinkPackets: packets}
	case k.Direction == directionUplink:
		return db.TrafficVolume{UplinkBytes: bytes, UplinkPackets: packets}
	default:
		return db.TrafficVolume{DownlinkBytes: bytes, DownlinkPackets: packets}
	}
}

func clamp(v uint64) int64 {
	if v > 1<<63-1 {
		return 1<<63 - 1
	}

	return int64(v)
}

func (l *Ledger) flush(ctx context.Context) bool {
	l.collect(l.cfg.Now())

	ctx, cancel := context.WithTimeout(ctx, l.cfg.Timeout)
	defer cancel()

	w := db.TrafficWrite{Volumes: l.volumes, Operators: map[int64]string{}}

	live := map[int64]bool{}

	for k := range l.volumes {
		live[k.OperatorID] = true
	}

	if ops, err := l.cfg.Store.ListOperators(ctx); err == nil {
		for _, o := range ops {
			if live[o.ID] {
				w.Operators[o.ID] = o.Name
			}
		}
	} else {
		l.cfg.Logger.WarnContext(ctx, "failed to read the operator names for the traffic history", slog.Any("error", err))
	}

	err := l.cfg.Store.WriteTraffic(ctx, w)
	if err == nil {
		l.volumes = map[db.TrafficKey]db.TrafficVolume{}

		return true
	}

	l.cfg.Logger.WarnContext(ctx, "failed to write the traffic history", slog.Any("error", err))

	if errors.Is(err, context.DeadlineExceeded) {
		l.abandon(dropTimeout)
	}

	return false
}

func (l *Ledger) abandon(reason string) {
	var bytes int64

	for _, v := range l.volumes {
		bytes += v.Bytes()
	}

	l.dropped.WithLabelValues(reason).Add(float64(bytes))
	l.volumes = map[db.TrafficKey]db.TrafficVolume{}
}

func (l *Ledger) close(ctx context.Context) {
	if !l.flush(ctx) {
		l.abandon(dropShutdown)
	}
}

func (l *Ledger) prune(ctx context.Context) {
	now := l.cfg.Now().UTC()
	if !l.pruned.IsZero() && now.Sub(l.pruned) < retentionPeriod {
		return
	}

	ctx, cancel := context.WithTimeout(ctx, l.cfg.Timeout)
	defer cancel()

	s, err := l.cfg.Store.GetTrafficSettings(ctx)
	if err != nil {
		l.cfg.Logger.WarnContext(ctx, "failed to read the traffic history settings", slog.Any("error", err))
		return
	}

	before := now.Truncate(time.Hour).Add(-time.Duration(s.RetentionDays) * 24 * time.Hour)
	if err := l.cfg.Store.PruneTraffic(ctx, before); err != nil {
		l.cfg.Logger.WarnContext(ctx, "failed to delete old traffic history", slog.Any("error", err))
		return
	}

	l.pruned = now
}
