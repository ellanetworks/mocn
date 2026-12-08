package ipsec

import (
	"bytes"
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ellanetworks/mocn/internal/db"
	"github.com/strongswan/govici/vici"
)

type State string

const (
	StateUp          State = "up"
	StateConnecting  State = "connecting"
	StateDown        State = "down"
	StateUnavailable State = "unavailable"
)

type Reason string

const (
	ReasonNoAnswer           Reason = "no_answer"
	ReasonResolveFailed      Reason = "resolve_failed"
	ReasonAuthFailed         Reason = "auth_failed"
	ReasonCertificateInvalid Reason = "certificate_invalid"
	ReasonProposalRejected   Reason = "proposal_rejected"
	ReasonConfigInvalid      Reason = "config_invalid"
	ReasonCertificateMissing Reason = "certificate_missing"
	ReasonOther              Reason = "other"
)

var (
	ErrUnavailable = errors.New("charon is not reachable")
	ErrNoTunnel    = errors.New("the operator has no IPsec tunnel")
	ErrBusy        = errors.New("the IPsec manager is busy")
)

const (
	passInterval   = 30 * time.Second
	busyInterval   = 5 * time.Second
	attemptTimeout = 30 * time.Second
	callTimeout    = 10 * time.Second
	resetTimeout   = 5 * time.Second
	minDialBackoff = time.Second
	maxDialBackoff = 30 * time.Second
	minRetry       = 5 * time.Second
	maxRetry       = 2 * time.Minute
	logLevelInfo   = "0"
	terminateWait  = "2000"
	notReported    = slog.Level(-1 << 10)
)

var subscribedEvents = []string{"ike-updown", "child-updown", "log"}

type PeerCertificate struct {
	Subject  string
	NotAfter time.Time
}

type Status struct {
	State           State
	SeGWAddress     string
	Since           time.Time
	Reason          Reason
	Error           string
	PeerCertificate *PeerCertificate
}

type Config struct {
	Socket    string
	Operators func(ctx context.Context) ([]db.Operator, error)
	Now       func() time.Time
	Logger    *slog.Logger

	dial        func(ctx context.Context) (client, error)
	dialAttempt func(ctx context.Context) (client, error)
	links       links
	resolve     func(ctx context.Context, host string) ([]netip.Addr, error)
}

type Manager struct {
	cfg     Config
	trigger chan struct{}
	resets  chan resetRequest
	results chan attemptResult

	tunnels map[int64]*tunnelState
	gen     int
	life    context.Context

	linkMu sync.Mutex

	mu        sync.RWMutex
	connected bool
	since     time.Time
	published map[int64]Status
	names     map[int64]string
	expiries  map[int64]expiry
	attempts  map[attemptKey]float64
}

type expiry struct {
	peer time.Time
	ca   time.Time
}

type attemptKey struct {
	operator string
	result   string
}

type tunnelState struct {
	spec            tunnel
	desired         string
	applied         string
	appliedLeaf     []byte
	conn            string
	shared          string
	keyID           string
	addrs           []netip.Addr
	next            int
	addr            netip.Addr
	attempting      bool
	attemptSeq      int
	connectingSince time.Time
	retryAt         time.Time
	failures        int
	lastError       string
	reauthedFor     time.Time
	peerFor         string
	loggedProblem   string
	status          Status
}

type attemptResult struct {
	gen      int
	seq      int
	id       int64
	full     bool
	err      string
	finished time.Time
}

type resetRequest struct {
	id   int64
	done chan error
}

func New(cfg Config) *Manager {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}

	if cfg.dial == nil {
		cfg.dial = dialSocket(cfg.Socket, true)
	}

	if cfg.dialAttempt == nil {
		cfg.dialAttempt = dialSocket(cfg.Socket, false)
	}

	if cfg.links == nil {
		cfg.links = netlinkLinks{}
	}

	if cfg.resolve == nil {
		cfg.resolve = func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		}
	}

	return &Manager{
		cfg: cfg, trigger: make(chan struct{}, 1), resets: make(chan resetRequest),
		results: make(chan attemptResult, 64), tunnels: map[int64]*tunnelState{},
		published: map[int64]Status{}, names: map[int64]string{}, expiries: map[int64]expiry{},
		attempts: map[attemptKey]float64{}, since: cfg.Now(), life: context.Background(),
	}
}

func (m *Manager) Reconcile(ctx context.Context) error {
	err := m.fence(ctx)

	select {
	case m.trigger <- struct{}{}:
	default:
	}

	return err
}

// TS 33.210 clause 5.2.1
func (m *Manager) fence(ctx context.Context) error {
	ops, err := m.cfg.Operators(ctx)
	if err != nil {
		return fmt.Errorf("read the operators for IPsec: %w", err)
	}

	var errs []error

	for _, o := range ops {
		l, ok := linkOf(o)
		if !ok {
			continue
		}

		if err := m.ensureLink(l); err != nil {
			errs = append(errs, fmt.Errorf("set up interface %s of operator %s: %w", l.Name, o.Name, err))
		}
	}

	return errors.Join(errs...)
}

func (m *Manager) ensureLink(l link) error {
	m.linkMu.Lock()
	defer m.linkMu.Unlock()

	return m.cfg.links.Ensure(l)
}

func (m *Manager) Status(operatorID int64) (Status, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if !m.connected {
		_, known := m.names[operatorID]
		return Status{State: StateUnavailable, Since: m.since, Error: ErrUnavailable.Error()}, known
	}

	s, ok := m.published[operatorID]

	return s, ok
}

func (m *Manager) Connected() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()

	return m.connected
}

func (m *Manager) Reset(ctx context.Context, operatorID int64) error {
	if !m.Connected() {
		return ErrUnavailable
	}

	req := resetRequest{id: operatorID, done: make(chan error, 1)}

	ctx, cancel := context.WithTimeout(ctx, resetTimeout)
	defer cancel()

	select {
	case m.resets <- req:
	case <-ctx.Done():
		return ErrBusy
	}

	select {
	case err := <-req.done:
		return err
	case <-ctx.Done():
		return ErrBusy
	}
}

func (m *Manager) Run(ctx context.Context) {
	backoff := minDialBackoff
	reported := notReported

	for ctx.Err() == nil {
		c, err := m.cfg.dial(ctx)
		if err != nil {
			level := slog.LevelInfo
			if m.offline(ctx) {
				level = slog.LevelWarn
			}

			if level > reported {
				m.cfg.Logger.Log(ctx, level, "charon is not reachable, IPsec tunnels are unavailable",
					slog.String("socket", m.cfg.Socket), slog.Any("error", err))

				reported = level
			}

			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}

			backoff = min(backoff*2, maxDialBackoff)

			continue
		}

		backoff, reported = minDialBackoff, notReported

		m.serve(ctx, c)

		_ = c.Close()

		m.setConnected(false)

		if ctx.Err() == nil {
			m.cfg.Logger.WarnContext(ctx, "lost the connection to charon", slog.String("socket", m.cfg.Socket))
		}
	}
}

func (m *Manager) setConnected(connected bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.connected != connected {
		m.since = m.cfg.Now()
	}

	m.connected = connected
}

func (m *Manager) serve(ctx context.Context, c client) {
	m.gen++
	m.life = ctx

	for _, st := range m.tunnels {
		st.conn, st.shared, st.keyID, st.attempting, st.applied = "", "", "", false, ""
	}

	m.setConnected(true)
	m.cfg.Logger.InfoContext(ctx, "connected to charon", slog.String("socket", m.cfg.Socket))

	m.pass(ctx, c)

	timer := time.NewTimer(m.nextPass())
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-c.Events():
			if !ok {
				return
			}

			if !m.event(ctx, ev) {
				continue
			}
		case <-m.trigger:
		case r := <-m.results:
			if r.gen != m.gen {
				continue
			}

			m.result(ctx, r)
		case req := <-m.resets:
			req.done <- m.reset(ctx, c, req.id)
		case <-timer.C:
		}

		m.pass(ctx, c)
		timer.Reset(m.nextPass())
	}
}

func (m *Manager) nextPass() time.Duration {
	now := m.cfg.Now()
	next := passInterval

	for _, st := range m.tunnels {
		switch {
		case st.status.State == StateConnecting:
			return busyInterval
		case !st.retryAt.IsZero() && st.retryAt.After(now):
			next = min(next, max(st.retryAt.Sub(now), time.Second))
		}
	}

	return next
}

func (m *Manager) reset(ctx context.Context, c client, id int64) error {
	st, ok := m.tunnels[id]
	if !ok {
		return ErrNoTunnel
	}

	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	st.retryAt, st.failures, st.lastError = time.Time{}, 0, ""

	if st.attempting && st.status.State != StateUp {
		return nil
	}

	if err := terminate(ctx, c, connName(id)); err != nil {
		return err
	}

	st.addrs, st.next = nil, 0
	st.attempting, st.applied, st.connectingSince = false, "", time.Time{}
	st.attemptSeq++
	st.set(m.cfg.Now(), StateConnecting, netip.Addr{}, "", "")
	m.publish(m.namesSnapshot())

	return nil
}

func (m *Manager) namesSnapshot() map[int64]string {
	m.mu.RLock()
	defer m.mu.RUnlock()

	return m.names
}

func (m *Manager) offline(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	ops, err := m.cfg.Operators(ctx)
	if err != nil {
		return false
	}

	names := map[int64]string{}

	for _, o := range ops {
		if o.IPsec != nil {
			names[o.ID] = o.Name
		}
	}

	m.mu.Lock()
	m.names = names
	m.mu.Unlock()

	return len(names) > 0
}

type saInfo struct {
	ikeID       string
	established bool
	connecting  bool
	remote      netip.Addr
	remoteID    string
	children    map[string]bool
}

func (m *Manager) pass(ctx context.Context, c client) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	ops, err := m.cfg.Operators(ctx)
	if err != nil {
		m.cfg.Logger.ErrorContext(ctx, "failed to read the operators for IPsec", slog.Any("error", err))
		return
	}

	desired := map[int64]tunnel{}
	problems := map[int64]error{}
	names := map[int64]string{}

	for _, o := range ops {
		if o.IPsec == nil {
			continue
		}

		names[o.ID] = o.Name

		t, err := tunnelOf(o)
		if err != nil {
			problems[o.ID] = err
			continue
		}

		desired[o.ID] = t
	}

	for id := range m.tunnels {
		if _, ok := names[id]; !ok {
			delete(m.tunnels, id)
		}
	}

	if err := m.cleanup(ctx, c, desired, names); err != nil {
		m.cfg.Logger.ErrorContext(ctx, "failed to remove IPsec tunnels of deleted operators", slog.Any("error", err))
	}

	sas, err := listSAs(ctx, c)
	if err != nil {
		m.cfg.Logger.ErrorContext(ctx, "failed to list the IPsec tunnels", slog.Any("error", err))
		return
	}

	for id, problem := range problems {
		st := m.state(id)
		before := st.status

		reason := ReasonConfigInvalid
		if errors.Is(problem, errCertificateMissing) {
			reason = ReasonCertificateMissing
		}

		st.set(m.cfg.Now(), StateDown, netip.Addr{}, reason, problem.Error())
		m.report(ctx, names[id], st, before)
	}

	for id := range desired {
		m.state(id)
	}

	m.keys(ctx, c, desired)

	for id, t := range desired {
		st := m.state(id)
		before := st.status

		if err := m.tunnel(ctx, c, st, t, sas[connName(id)]); err != nil {
			st.set(m.cfg.Now(), StateDown, st.addr, ReasonConfigInvalid, err.Error())
		}

		m.report(ctx, t.Operator, st, before)
	}

	m.publish(names)
}

func (m *Manager) state(id int64) *tunnelState {
	st, ok := m.tunnels[id]
	if !ok {
		st = &tunnelState{status: Status{State: StateConnecting, Since: m.cfg.Now()}}
		m.tunnels[id] = st
	}

	return st
}

func (st *tunnelState) set(now time.Time, state State, addr netip.Addr, reason Reason, errText string) {
	if st.status.State != state {
		st.status.Since = now
	}

	if state != StateUp {
		st.status.PeerCertificate = nil
	}

	if errText == "" {
		reason = ""
	}

	st.status.State, st.status.Reason, st.status.Error = state, reason, errText
	st.status.SeGWAddress = ""

	if addr.IsValid() {
		st.status.SeGWAddress = addr.String()
	}
}

func (st *tunnelState) keepError(now time.Time, state State, addr netip.Addr) {
	st.set(now, state, addr, classify(st.lastError), st.lastError)
}

func (m *Manager) publish(names map[int64]string) {
	out := make(map[int64]Status, len(m.tunnels))
	expiries := make(map[int64]expiry, len(m.tunnels))

	for id, st := range m.tunnels {
		out[id] = st.status

		e := expiry{ca: st.spec.CAExpiry}
		if st.status.PeerCertificate != nil {
			e.peer = st.status.PeerCertificate.NotAfter
		}

		expiries[id] = e
	}

	current := map[string]bool{}
	for _, name := range names {
		current[name] = true
	}

	m.mu.Lock()
	m.published, m.names, m.expiries = out, names, expiries

	for k := range m.attempts {
		if !current[k.operator] {
			delete(m.attempts, k)
		}
	}
	m.mu.Unlock()
}

func (m *Manager) cleanup(ctx context.Context, c client, desired map[int64]tunnel, configured map[int64]string) error {
	var errs []error

	conns, err := c.Call(ctx, "get-conns", nil)
	if err != nil {
		return err
	}

	for _, name := range stringList(conns.Get("conns")) {
		id, ok := operatorIDOf(name)
		if _, wanted := desired[id]; !ok || wanted {
			continue
		}

		if err := terminate(ctx, c, name); err != nil {
			errs = append(errs, err)
		}

		if err := call(ctx, c, "unload-conn", "name", name); err != nil {
			errs = append(errs, err)
		}

		if st := m.tunnels[id]; st != nil {
			st.conn, st.applied, st.attempting = "", "", false
			st.attemptSeq++
		}
	}

	shared, err := c.Call(ctx, "get-shared", nil)
	if err != nil {
		return errors.Join(append(errs, err)...)
	}

	for _, sid := range stringList(shared.Get("keys")) {
		id, ok := operatorIDOf(sid)
		if t, wanted := desired[id]; !ok || (wanted && t.Auth == db.IPsecPSK) {
			continue
		}

		if err := call(ctx, c, "unload-shared", "id", sid); err != nil {
			errs = append(errs, err)
		}

		if st := m.tunnels[id]; st != nil {
			st.shared = ""
		}
	}

	keep := map[string]bool{}
	for id := range configured {
		keep[linkName(id)] = true
	}

	m.linkMu.Lock()
	err = m.cfg.links.Prune(keep)
	m.linkMu.Unlock()

	if err != nil {
		errs = append(errs, err)
	}

	return errors.Join(errs...)
}

func (m *Manager) keys(ctx context.Context, c client, desired map[int64]tunnel) {
	resp, err := c.Call(ctx, "get-keys", nil)
	if err != nil {
		m.cfg.Logger.ErrorContext(ctx, "failed to list the IPsec private keys", slog.Any("error", err))
		return
	}

	have := map[string]string{}
	for _, k := range stringList(resp.Get("keys")) {
		have[normalizeKeyID(k)] = k
	}

	want := map[string]bool{}

	for id, t := range desired {
		if t.Auth != db.IPsecCertificate {
			continue
		}

		st := m.tunnels[id]
		if _, ok := have[t.KeyID]; ok {
			st.keyID, want[t.KeyID] = t.KeyID, true
			continue
		}

		loaded, err := c.Call(ctx, "load-key", msg("type", "any", "data", keyPEM(t.Key)))
		if err == nil {
			err = loaded.Err()
		}

		if err != nil {
			m.cfg.Logger.ErrorContext(ctx, "failed to load the IPsec private key", slog.String("operator", t.Operator),
				slog.Any("error", err))

			continue
		}

		st.keyID = normalizeKeyID(fmt.Sprint(loaded.Get("id")))
		want[st.keyID] = true
	}

	for k, raw := range have {
		if want[k] {
			continue
		}

		if err := call(ctx, c, "unload-key", "id", raw); err != nil {
			m.cfg.Logger.ErrorContext(ctx, "failed to unload an IPsec private key", slog.Any("error", err))
		}

		for _, st := range m.tunnels {
			if st.keyID == k {
				st.keyID = ""
			}
		}
	}
}

func (m *Manager) tunnel(ctx context.Context, c client, st *tunnelState, t tunnel, sa *saInfo) error {
	now := m.cfg.Now()
	want := t.fingerprint()

	st.spec = t

	if st.desired != want {
		st.desired = want
		st.addrs, st.next, st.retryAt, st.failures, st.lastError = nil, 0, time.Time{}, 0, ""
	}

	if sa != nil && sa.remote.IsValid() {
		st.addr = sa.remote
	}

	if sa == nil {
		st.connectingSince = time.Time{}
		if !st.attempting {
			st.applied = ""
		}

		return m.connect(ctx, c, st, t)
	}

	if err := m.prepare(ctx, c, st, t); err != nil {
		return err
	}

	if !sa.established {
		if !sa.connecting || st.attempting {
			st.connectingSince = time.Time{}
			st.keepError(now, StateConnecting, st.addr)

			return nil
		}

		if st.connectingSince.IsZero() {
			st.connectingSince = now
		}

		if now.Sub(st.connectingSince) > attemptTimeout {
			if err := terminate(ctx, c, connName(t.OperatorID)); err != nil {
				return err
			}

			st.connectingSince = time.Time{}
		}

		st.keepError(now, StateConnecting, st.addr)

		return nil
	}

	st.connectingSince = time.Time{}

	return m.established(ctx, c, st, t, sa)
}

func (m *Manager) prepare(ctx context.Context, c client, st *tunnelState, t tunnel) error {
	if err := m.ensureLink(t.link(st.addr)); err != nil {
		return fmt.Errorf("set up interface %s: %w", linkName(t.OperatorID), err)
	}

	if t.Auth == db.IPsecPSK && st.shared != t.PSK+"\x00"+t.SeGWID+"\x00"+t.LocalID {
		owners, err := pskOwners(t)
		if err != nil {
			return err
		}

		if err := call(ctx, c, "load-shared", "id", sharedID(t.OperatorID), "type", "IKE", "data", t.PSK,
			"owners", owners); err != nil {
			return fmt.Errorf("load the PSK: %w", err)
		}

		st.shared = t.PSK + "\x00" + t.SeGWID + "\x00" + t.LocalID
	}

	return nil
}

func pskOwners(t tunnel) ([]string, error) {
	var owners []string

	for _, id := range []string{t.SeGWID, t.LocalID} {
		if id == "" {
			continue
		}

		owner, err := ikeID(id)
		if err != nil {
			return nil, err
		}

		owners = append(owners, owner)
	}

	return owners, nil
}

func (m *Manager) connect(ctx context.Context, c client, st *tunnelState, t tunnel) error {
	now := m.cfg.Now()

	if st.attempting {
		st.keepError(now, StateConnecting, st.addr)
		return nil
	}

	if st.status.State == StateUp {
		st.addrs, st.next = nil, 0
	}

	if now.Before(st.retryAt) {
		st.keepError(now, StateDown, st.addr)
		return nil
	}

	addr, err := m.nextAddr(ctx, st, t)
	if err != nil || !addr.IsValid() {
		if err != nil {
			st.lastError = err.Error()
		}

		st.keepError(now, StateDown, st.addr)

		return nil
	}

	st.addr = addr

	if err := m.prepare(ctx, c, st, t); err != nil {
		return err
	}

	if err := m.loadConn(ctx, c, st, t, addr); err != nil {
		return err
	}

	children := make([]string, 0, len(t.Networks))
	for i := range t.Networks {
		children = append(children, childName(t.OperatorID, i))
	}

	st.applied, st.appliedLeaf = t.fingerprint(), t.Leaf
	m.startAttempt(ctx, st, t, children, true)
	st.keepError(now, StateConnecting, addr)

	return nil
}

func (m *Manager) established(ctx context.Context, c client, st *tunnelState, t tunnel, sa *saInfo) error {
	now := m.cfg.Now()
	name := connName(t.OperatorID)

	if st.applied == "" {
		st.applied, st.appliedLeaf = st.desired, t.Leaf
	}

	if st.applied != st.desired {
		m.cfg.Logger.InfoContext(ctx, "IPsec settings changed, reconnecting", slog.String("operator", t.Operator))

		if err := terminate(ctx, c, name); err != nil {
			return err
		}

		st.applied, st.conn, st.attempting = "", "", false
		st.attemptSeq++
		st.set(now, StateConnecting, sa.remote, "", "")

		return nil
	}

	if err := m.loadConn(ctx, c, st, t, sa.remote); err != nil {
		return err
	}

	if !bytes.Equal(st.appliedLeaf, t.Leaf) {
		m.cfg.Logger.InfoContext(ctx, "IPsec certificate changed, reauthenticating", slog.String("operator", t.Operator))

		if err := call(ctx, c, "rekey", "ike", name, "reauth", "yes"); err != nil {
			return fmt.Errorf("reauthenticate: %w", err)
		}

		st.appliedLeaf = t.Leaf
	}

	var missing []string

	for i := range t.Networks {
		if child := childName(t.OperatorID, i); !sa.children[child] {
			missing = append(missing, child)
		}
	}

	if len(missing) > 0 {
		if !st.attempting && !now.Before(st.retryAt) {
			m.startAttempt(ctx, st, t, missing, false)
		}

		st.keepError(now, StateConnecting, sa.remote)

		return nil
	}

	peer := st.status.PeerCertificate
	if st.peerFor != sa.ikeID {
		peer = nil
	}

	if t.Auth == db.IPsecCertificate && peer == nil {
		cert := peerCertificate(ctx, c, sa.remoteID)
		if cert != nil && len(t.Pinned) == 0 && len(cert.CRLDistributionPoints) == 0 {
			return m.refuse(ctx, c, st, t, sa.remote, ReasonCertificateInvalid,
				"the SeGW certificate has no CRL distribution point")
		}

		if cert != nil {
			peer = &PeerCertificate{Subject: cert.Subject.String(), NotAfter: cert.NotAfter.UTC()}
		}
	}

	if deadline := firstExpiry(t.LeafExpiry, peer); !deadline.IsZero() && !now.Before(deadline) &&
		!st.reauthedFor.Equal(deadline) {
		m.cfg.Logger.InfoContext(ctx, "IPsec certificate expired, reauthenticating", slog.String("operator", t.Operator))

		st.reauthedFor = deadline

		if err := call(ctx, c, "rekey", "ike", name, "reauth", "yes"); err != nil {
			return fmt.Errorf("reauthenticate: %w", err)
		}
	}

	st.failures, st.retryAt, st.lastError = 0, time.Time{}, ""
	st.set(now, StateUp, sa.remote, "", "")
	st.status.PeerCertificate, st.peerFor = peer, sa.ikeID

	return nil
}

func firstExpiry(leaf time.Time, peer *PeerCertificate) time.Time {
	if peer == nil || !leaf.IsZero() && leaf.Before(peer.NotAfter) {
		return leaf
	}

	return peer.NotAfter
}

func (m *Manager) refuse(ctx context.Context, c client, st *tunnelState, t tunnel, addr netip.Addr, reason Reason,
	text string,
) error {
	if err := terminate(ctx, c, connName(t.OperatorID)); err != nil {
		return err
	}

	m.count(t.Operator, string(reason))

	st.applied, st.lastError, st.loggedProblem = "", text, text
	st.failures++
	st.retryAt = m.cfg.Now().Add(min(minRetry<<min(st.failures-1, 10), maxRetry))
	st.set(m.cfg.Now(), StateDown, addr, reason, text)

	m.cfg.Logger.WarnContext(ctx, "IPsec connection attempt failed", slog.String("operator", t.Operator),
		slog.String("segw_address", addr.String()), slog.String("reason", string(reason)), slog.String("error", text))

	return nil
}

func (m *Manager) nextAddr(ctx context.Context, st *tunnelState, t tunnel) (netip.Addr, error) {
	if st.next >= len(st.addrs) && len(st.addrs) > 0 {
		st.failures++
		st.retryAt = m.cfg.Now().Add(min(minRetry<<min(st.failures-1, 10), maxRetry))
		st.addrs, st.next = nil, 0

		return netip.Addr{}, nil
	}

	if st.addrs == nil {
		addrs, err := m.addresses(ctx, t)
		if err != nil {
			st.failures++
			st.retryAt = m.cfg.Now().Add(min(minRetry<<min(st.failures-1, 10), maxRetry))
			m.count(t.Operator, string(classify(err.Error())))

			return netip.Addr{}, err
		}

		st.addrs, st.next = addrs, 0
	}

	return st.addrs[st.next], nil
}

func (m *Manager) addresses(ctx context.Context, t tunnel) ([]netip.Addr, error) {
	var addrs []netip.Addr

	if a, err := netip.ParseAddr(t.SeGW); err == nil {
		addrs = []netip.Addr{a}
	} else {
		resolved, err := m.cfg.resolve(ctx, t.SeGW)
		if err != nil {
			return nil, fmt.Errorf("%s %s: %w", resolveFailed, t.SeGW, err)
		}

		for _, a := range resolved {
			addrs = append(addrs, a.Unmap())
		}
	}

	usable := addrs[:0]

	for _, a := range addrs {
		if !slices.ContainsFunc(t.Networks, func(n netip.Prefix) bool { return n.Contains(a) }) {
			usable = append(usable, a)
		}
	}

	if len(usable) == 0 {
		return nil, fmt.Errorf("%s has no address outside the operator networks", t.SeGW)
	}

	return usable, nil
}

func (m *Manager) loadConn(ctx context.Context, c client, st *tunnelState, t tunnel, addr netip.Addr) error {
	key := t.fingerprint() + "|" + addr.String() + "|" + string(t.Leaf)
	if st.conn == key {
		return nil
	}

	conn, err := t.conn(addr)
	if err != nil {
		return err
	}

	resp, err := c.Call(ctx, "load-conn", conn)
	if err != nil {
		return fmt.Errorf("load the connection: %w", err)
	}

	if err := resp.Err(); err != nil {
		return fmt.Errorf("load the connection: %w", err)
	}

	st.conn = key

	return nil
}

func (m *Manager) startAttempt(ctx context.Context, st *tunnelState, t tunnel, children []string, full bool) {
	st.attempting = true
	st.attemptSeq++
	gen, seq, id, conn, life := m.gen, st.attemptSeq, t.OperatorID, connName(t.OperatorID), m.life

	go func() {
		r := attemptResult{gen: gen, seq: seq, id: id, full: full}
		r.err = m.attempt(context.WithoutCancel(ctx), conn, children, full)
		r.finished = m.cfg.Now()

		select {
		case m.results <- r:
		case <-life.Done():
		}
	}()
}

func (m *Manager) attempt(ctx context.Context, conn string, children []string, full bool) string {
	ctx, cancel := context.WithTimeout(ctx, attemptTimeout+callTimeout)
	defer cancel()

	c, err := m.cfg.dialAttempt(ctx)
	if err != nil {
		return ErrUnavailable.Error()
	}

	defer func() { _ = c.Close() }()

	for _, child := range children {
		logs, err := c.Stream(ctx, "initiate", "control-log", msg("child", child, "ike", conn,
			"timeout", strconv.Itoa(int(attemptTimeout.Milliseconds())), "loglevel", "1"))
		if err == nil {
			continue
		}

		if full {
			_ = call(ctx, c, "terminate", "ike", conn, "force", "yes", "timeout", terminateWait)
		}

		return failureReason(logs, err)
	}

	return ""
}

var causes = []string{
	"revoked", "certificate status is not available", "constraint check failed", "signatures not acceptable",
	"does not confirm identity", "no trusted", "no issuer certificate", "notify error", "no acceptable proposal",
	"unacceptable", "no matching peer config", "expired",
}

const (
	noAnswer      = "no answer from the SeGW"
	resolveFailed = "could not resolve"
)

func failureReason(logs []*vici.Message, err error) string {
	for _, cause := range causes {
		for _, l := range logs {
			if text, _ := l.Get("msg").(string); strings.Contains(strings.ToLower(text), cause) {
				return strings.TrimSpace(text)
			}
		}
	}

	for _, l := range logs {
		if text, _ := l.Get("msg").(string); strings.Contains(text, "retransmit") {
			return noAnswer
		}
	}

	_, reason, _ := strings.Cut(err.Error(), "command failed: ")
	if reason == "" {
		reason = err.Error()
	}

	return reason
}

func classify(text string) Reason {
	lower := strings.ToLower(text)

	contains := func(subs ...string) bool {
		return slices.ContainsFunc(subs, func(sub string) bool { return strings.Contains(lower, sub) })
	}

	switch {
	case text == "":
		return ""
	case text == noAnswer:
		return ReasonNoAnswer
	case strings.HasPrefix(text, resolveFailed):
		return ReasonResolveFailed
	case contains("no_proposal_chosen", "no acceptable proposal", "ts_unacceptable", "single_pair_required"):
		return ReasonProposalRejected
	case contains("revoked", "certificate status", "constraint check", "signatures not acceptable", "no trusted",
		"no issuer certificate", "expired", "crl distribution point"):
		return ReasonCertificateInvalid
	case contains("authentication_failed", "does not confirm identity", "no matching peer config", "unacceptable"):
		return ReasonAuthFailed
	case contains("operator networks", "load the connection", "set up interface", "load the psk"):
		return ReasonConfigInvalid
	default:
		return ReasonOther
	}
}

func (m *Manager) count(operator, result string) {
	m.mu.Lock()
	m.attempts[attemptKey{operator: operator, result: result}]++
	m.mu.Unlock()
}

func (m *Manager) result(ctx context.Context, r attemptResult) {
	st, ok := m.tunnels[r.id]
	if !ok || r.seq != st.attemptSeq {
		return
	}

	st.attempting = false

	if r.err == "" {
		m.count(st.spec.Operator, "success")
		return
	}

	st.lastError = r.err
	reason := classify(r.err)
	m.count(st.spec.Operator, string(reason))

	m.cfg.Logger.WarnContext(ctx, "IPsec connection attempt failed", slog.String("operator", st.spec.Operator),
		slog.String("segw_address", st.addr.String()), slog.String("reason", string(reason)), slog.String("error", r.err))

	st.loggedProblem = r.err

	if r.full {
		st.applied = ""
		st.next++

		return
	}

	st.failures++
	st.retryAt = r.finished.Add(min(minRetry<<min(st.failures-1, 10), maxRetry))
}

func (m *Manager) operatorName(conn string) (string, bool) {
	id, ok := operatorIDOf(conn)
	if !ok {
		return "", false
	}

	if st, ok := m.tunnels[id]; ok {
		return st.spec.Operator, true
	}

	return "", false
}

func (m *Manager) event(ctx context.Context, ev vici.Event) bool {
	if ev.Message == nil {
		return false
	}

	switch ev.Name {
	case "log":
		m.charonLog(ctx, ev.Message)
		return false
	}

	return true
}

func (m *Manager) report(ctx context.Context, operator string, st *tunnelState, before Status) {
	after := st.status

	switch {
	case after.State == StateUp && before.State != StateUp:
		st.loggedProblem = ""

		m.cfg.Logger.InfoContext(ctx, "IPsec tunnel up", slog.String("operator", operator),
			slog.String("segw_address", after.SeGWAddress))
	case before.State == StateUp && after.State != StateUp:
		m.cfg.Logger.WarnContext(ctx, "IPsec tunnel down", slog.String("operator", operator),
			slog.String("segw_address", before.SeGWAddress), slog.String("reason", string(after.Reason)),
			slog.String("error", after.Error))
	}

	if after.State != StateUp && after.Error != "" && after.Error != st.loggedProblem {
		st.loggedProblem = after.Error
		m.cfg.Logger.WarnContext(ctx, "IPsec tunnel problem", slog.String("operator", operator),
			slog.String("reason", string(after.Reason)), slog.String("error", after.Error))
	}
}

func (m *Manager) charonLog(ctx context.Context, e *vici.Message) {
	text, _ := e.Get("msg").(string)
	conn, _ := e.Get("ikesa-name").(string)
	group, _ := e.Get("group").(string)
	level, _ := e.Get("level").(string)

	attrs := []any{slog.String("component", "charon"), slog.String("group", group)}

	if operator, ok := m.operatorName(conn); ok {
		attrs = append(attrs, slog.String("operator", operator))
	}

	if level == logLevelInfo {
		m.cfg.Logger.InfoContext(ctx, text, attrs...)
		return
	}

	m.cfg.Logger.DebugContext(ctx, text, attrs...)
}

func (t tunnel) link(via netip.Addr) link {
	l := link{Name: linkName(t.OperatorID), IfID: ifID(t.OperatorID), Via: via, Addrs: t.Inner}

	for _, n := range t.Networks {
		if src, ok := t.inner(n); ok {
			l.Routes = append(l.Routes, route{Dst: n, Src: src})
		}
	}

	return l
}

func listSAs(ctx context.Context, c client) (map[string]*saInfo, error) {
	msgs, err := c.Stream(ctx, "list-sas", "list-sa", nil)
	if err != nil {
		return nil, err
	}

	out := map[string]*saInfo{}

	for _, ev := range msgs {
		for _, conn := range ev.Keys() {
			sa, ok := ev.Get(conn).(*vici.Message)
			if !ok {
				continue
			}

			info := out[conn]
			if info == nil {
				info = &saInfo{children: map[string]bool{}}
				out[conn] = info
			}

			switch state, _ := sa.Get("state").(string); state {
			case "ESTABLISHED", "REKEYING", "REKEYED":
			case "CONNECTING":
				info.connecting = true
				continue
			default:
				continue
			}

			remote, _ := sa.Get("remote-host").(string)
			if !info.established || sa.Get("state") == "ESTABLISHED" {
				info.remote, _ = netip.ParseAddr(remote)
				info.remoteID, _ = sa.Get("remote-id").(string)
				info.ikeID, _ = sa.Get("uniqueid").(string)
			}

			info.established = true

			children, ok := sa.Get("child-sas").(*vici.Message)
			if !ok {
				continue
			}

			for _, k := range children.Keys() {
				child, ok := children.Get(k).(*vici.Message)
				if !ok {
					continue
				}

				switch s, _ := child.Get("state").(string); s {
				case "INSTALLED", "REKEYING", "REKEYED", "INSTALLING", "UPDATING":
					name, _ := child.Get("name").(string)
					info.children[name] = true
				}
			}
		}
	}

	return out, nil
}

func peerCertificate(ctx context.Context, c client, remoteID string) *x509.Certificate {
	if remoteID == "" {
		return nil
	}

	msgs, err := c.Stream(ctx, "list-certs", "list-cert", msg("type", "X509", "flag", "NONE", "subject", remoteID))
	if err != nil {
		return nil
	}

	var best *x509.Certificate

	for _, e := range msgs {
		data, _ := e.Get("data").(string)

		cert, err := x509.ParseCertificate([]byte(data))
		if err != nil {
			continue
		}

		if best == nil || cert.NotBefore.After(best.NotBefore) {
			best = cert
		}
	}

	return best
}

func terminate(ctx context.Context, c client, conn string) error {
	err := call(ctx, c, "terminate", "ike", conn, "force", "yes", "timeout", terminateWait)
	if err != nil && strings.Contains(err.Error(), "no matching SAs") {
		return nil
	}

	return err
}

func call(ctx context.Context, c client, cmd string, kv ...any) error {
	resp, err := c.Call(ctx, cmd, msg(kv...))
	if err != nil {
		return fmt.Errorf("%s: %w", cmd, err)
	}

	if err := resp.Err(); err != nil {
		return fmt.Errorf("%s: %w", cmd, err)
	}

	return nil
}

func msg(kv ...any) *vici.Message {
	m := vici.NewMessage()

	for i := 0; i+1 < len(kv); i += 2 {
		if k, ok := kv[i].(string); ok {
			_ = m.Set(k, kv[i+1])
		}
	}

	return m
}

func stringList(v any) []string {
	switch l := v.(type) {
	case []string:
		return l
	case string:
		return []string{l}
	default:
		return nil
	}
}

func normalizeKeyID(s string) string {
	return strings.ToLower(strings.ReplaceAll(s, ":", ""))
}

func DefaultSocket() string {
	if os.Getenv("SNAP") != "" {
		return "/run/snap.ella-mocn/charon.vici"
	}

	return "/run/charon/charon.vici"
}
