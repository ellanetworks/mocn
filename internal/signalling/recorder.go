package signalling

import (
	"context"
	"log/slog"
	"net"
	"sync/atomic"
	"time"

	"github.com/ellanetworks/core/sctp"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

const (
	S1AP = "S1AP"
	NGAP = "NGAP"
)

const (
	queueSize      = 8192
	batchSize      = 500
	flushInterval  = 250 * time.Millisecond
	pruneInterval  = time.Minute
	bytesPerGB     = 1 << 30
	maxCachedConns = 4096
)

type RadioRef interface {
	Ref() string
}

type Leg struct {
	Side       string
	Conn       *sctp.SCTPConn
	Radio      RadioRef
	OperatorID int64
}

type Retention struct {
	Days      int
	MaxSizeGB int
}

type pending struct {
	id, parent int64
	at         time.Time
	protocol   string
	direction  string
	leg        Leg
	raw        []byte
}

type parentKey struct{}

type Recorder struct {
	enabled   atomic.Bool
	retention atomic.Pointer[Retention]
	next      atomic.Int64
	queue     chan pending
	store     *Store
	types     map[string]func([]byte) string
	now       func() time.Time
	log       *slog.Logger
	addrs     map[*sctp.SCTPConn][2]string
	recorded  *prometheus.CounterVec
	dropped   prometheus.Counter
}

type Config struct {
	Store        *Store
	MessageTypes map[string]func([]byte) string
	Now          func() time.Time
	Logger       *slog.Logger
}

func NewRecorder(ctx context.Context, cfg Config) (*Recorder, error) {
	last, err := cfg.Store.MaxID(ctx)
	if err != nil {
		return nil, err
	}

	if cfg.Now == nil {
		cfg.Now = time.Now
	}

	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.DiscardHandler)
	}

	r := &Recorder{
		queue: make(chan pending, queueSize),
		addrs: map[*sctp.SCTPConn][2]string{},
		store: cfg.Store,
		types: cfg.MessageTypes,
		now:   cfg.Now,
		log:   cfg.Logger,
		recorded: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "ellamocn_signalling_messages_recorded_total",
			Help: "S1AP and NGAP messages recorded, by protocol, side and direction.",
		}, []string{"protocol", "side", "direction"}),
		dropped: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "ellamocn_signalling_messages_dropped_total",
			Help: "S1AP and NGAP messages not recorded because the recorder was falling behind.",
		}),
	}

	r.next.Store(last)
	r.retention.Store(&Retention{})

	return r, nil
}

func (r *Recorder) Collectors() []prometheus.Collector {
	return []prometheus.Collector{r.recorded, r.dropped}
}

func (r *Recorder) Dropped() float64 {
	m := &dto.Metric{}
	if err := r.dropped.Write(m); err != nil {
		return 0
	}

	return m.GetCounter().GetValue()
}

func (r *Recorder) Configure(enabled bool, retention Retention) {
	if r == nil {
		return
	}

	r.retention.Store(&retention)
	r.enabled.Store(enabled)
}

func (r *Recorder) Enabled() bool {
	return r != nil && r.enabled.Load()
}

func (r *Recorder) Received(ctx context.Context, protocol string, leg Leg, msg []byte) context.Context {
	if r == nil || !r.enabled.Load() {
		return ctx
	}

	id := r.enqueue(0, protocol, Received, leg, msg)
	if id == 0 {
		return ctx
	}

	return context.WithValue(ctx, parentKey{}, id)
}

func (r *Recorder) Sent(ctx context.Context, protocol string, leg Leg, msg []byte) {
	if r == nil || !r.enabled.Load() {
		return
	}

	parent, _ := ctx.Value(parentKey{}).(int64)
	r.enqueue(parent, protocol, Sent, leg, msg)
}

func (r *Recorder) enqueue(parent int64, protocol, direction string, leg Leg, msg []byte) int64 {
	id := r.next.Add(1)

	select {
	case r.queue <- pending{
		id: id, parent: parent, at: r.now(), protocol: protocol, direction: direction, leg: leg,
		raw: append([]byte(nil), msg...),
	}:
		return id
	default:
		r.dropped.Inc()
		return 0
	}
}

func (r *Recorder) Run(ctx context.Context) {
	flush := time.NewTicker(flushInterval)
	defer flush.Stop()

	prune := time.NewTicker(pruneInterval)
	defer prune.Stop()

	r.prune(ctx)

	batch := make([]Message, 0, batchSize)

	write := func() {
		if len(batch) == 0 {
			return
		}

		if err := r.store.Insert(context.WithoutCancel(ctx), batch); err != nil {
			r.log.WarnContext(ctx, "failed to record signalling messages", slog.Int("messages", len(batch)),
				slog.Any("error", err))
		}

		batch = batch[:0]
	}

	for {
		select {
		case <-ctx.Done():
			for {
				select {
				case p := <-r.queue:
					batch = append(batch, r.message(p))
					if len(batch) == batchSize {
						write()
					}
				default:
					write()
					return
				}
			}
		case p := <-r.queue:
			batch = append(batch, r.message(p))
			if len(batch) == batchSize {
				write()
			}
		case <-flush.C:
			write()
		case <-prune.C:
			r.prune(ctx)
		}
	}
}

func (r *Recorder) prune(ctx context.Context) {
	if err := r.store.Reopen(ctx); err != nil {
		r.log.WarnContext(ctx, "failed to open the signalling messages", slog.Any("error", err))
		return
	}

	ret := r.retention.Load()
	if ret.Days == 0 || ret.MaxSizeGB == 0 {
		return
	}

	if err := r.store.Prune(ctx, r.now().AddDate(0, 0, -ret.Days), int64(ret.MaxSizeGB)*bytesPerGB); err != nil {
		r.log.WarnContext(ctx, "failed to prune signalling messages", slog.Any("error", err))
	}
}

func (r *Recorder) message(p pending) Message {
	m := Message{
		ID: p.id, ParentID: p.parent, Timestamp: p.at, Protocol: p.protocol, Side: p.leg.Side, Direction: p.direction,
		OperatorID: p.leg.OperatorID, Raw: p.raw, MessageType: "UnknownMessage",
	}

	if name := r.types[p.protocol]; name != nil {
		m.MessageType = name(p.raw)
	}

	if p.leg.Radio != nil {
		m.RadioRef = p.leg.Radio.Ref()
	}

	if p.leg.Conn != nil {
		a, ok := r.addrs[p.leg.Conn]
		if !ok {
			if len(r.addrs) >= maxCachedConns {
				clear(r.addrs)
			}

			a = [2]string{addr(p.leg.Conn.LocalAddr()), addr(p.leg.Conn.RemoteAddr())}
			r.addrs[p.leg.Conn] = a
		}

		m.LocalAddress, m.RemoteAddress = a[0], a[1]
	}

	r.recorded.WithLabelValues(p.protocol, p.leg.Side, p.direction).Inc()

	return m
}

func addr(a net.Addr) string {
	if a == nil {
		return ""
	}

	return a.String()
}
