package ipsec

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"log/slog"
	"math/big"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ellanetworks/mocn/internal/db"
	"github.com/ellanetworks/mocn/internal/encryption"
	"github.com/ellanetworks/mocn/internal/pki"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/strongswan/govici/vici"
)

var start = time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)

type harness struct {
	m     *Manager
	f     *fakeCharon
	links *fakeLinks
	clock *clock
	ops   []db.Operator
	main  client
	logs  lockedBuffer
}

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()

	return l.b.String()
}

func newHarness(t *testing.T, ops ...db.Operator) *harness {
	t.Helper()

	h := &harness{f: newFakeCharon(), links: &fakeLinks{}, clock: &clock{now: start}, ops: ops}

	h.m = New(Config{
		Socket:      "/run/charon/charon.vici",
		Operators:   func(context.Context) ([]db.Operator, error) { return h.ops, nil },
		Now:         h.clock.Now,
		Logger:      slog.New(slog.NewTextHandler(&h.logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
		dial:        h.f.client(true),
		dialAttempt: h.f.client(false),
		links:       h.links,
		resolve: resolver(map[string][]string{
			"segw.operator-a.example": {"203.0.113.1", "203.0.113.2"},
		}),
	})

	h.m.gen = 1
	h.main, _ = h.f.client(true)(t.Context())
	h.m.setConnected(true)

	return h
}

func (h *harness) pass(t *testing.T) {
	t.Helper()
	h.m.pass(t.Context(), h.main)
}

func (h *harness) settle(t *testing.T) {
	t.Helper()

	select {
	case r := <-h.m.results:
		h.m.result(t.Context(), r)
	case <-time.After(5 * time.Second):
		t.Fatal("no attempt result")
	}

	h.pass(t)
}

func (h *harness) status(t *testing.T, id int64) Status {
	t.Helper()

	s, ok := h.m.Status(id)
	if !ok {
		t.Fatalf("no status for operator %d", id)
	}

	return s
}

func pskOperator(id int64, name, segw string, networks ...string) db.Operator {
	o := db.Operator{ID: id, Name: name, IPsec: &db.IPsec{
		SeGWAddress: segw, Auth: db.IPsecPSK, PSK: "0123456789abcdef",
	}}

	o.IPsec.InnerIPv4 = netip.MustParseAddr("192.0.2.10")

	for _, n := range networks {
		o.IPsec.OperatorNetworks = append(o.IPsec.OperatorNetworks, netip.MustParsePrefix(n))
	}

	return o
}

func TestTunnelUp(t *testing.T) {
	t.Parallel()

	o := pskOperator(7, "Operator A", "203.0.113.1", "10.45.0.0/16", "10.46.0.0/16")
	o.IPsec.InnerIPv6 = netip.MustParseAddr("2001:db8:10::a")
	o.IPsec.OperatorNetworks = append(o.IPsec.OperatorNetworks, netip.MustParsePrefix("2001:db8:45::/48"))
	h := newHarness(t, o)

	h.pass(t)

	if s := h.status(t, 7); s.State != StateConnecting || s.SeGWAddress != "203.0.113.1" {
		t.Fatalf("after the first pass = %+v", s)
	}

	conn := h.f.conns["mocn-7"]
	if conn == nil {
		t.Fatal("no connection loaded")
	}

	if got := conn.Get("remote_addrs"); !reflect.DeepEqual(got, []string{"203.0.113.1"}) {
		t.Fatalf("remote_addrs = %v", got)
	}

	if got := conn.Get("if_id_out"); got != "1297088519" {
		t.Fatalf("if_id_out = %v", got)
	}

	children := conn.Get("children").(*vici.Message)
	if got := children.Keys(); !reflect.DeepEqual(got, []string{"mocn-7-0", "mocn-7-1", "mocn-7-2"}) {
		t.Fatalf("children = %v", got)
	}

	child := children.Get("mocn-7-2").(*vici.Message)
	if child.Get("local_ts").([]string)[0] != "2001:db8:10::a/128" || child.Get("remote_ts").([]string)[0] != "2001:db8:45::/48" ||
		child.Get("replay_window") != "1024" || child.Get("copy_dscp") != "out" {
		t.Fatalf("child = %v", child)
	}

	remote := conn.Get("remote").(*vici.Message)
	if remote.Get("auth") != "psk" || remote.Get("id") != "203.0.113.1" {
		t.Fatalf("remote = %v", remote)
	}

	if s := h.f.shared["mocn-7"]; s == nil || s.Get("data") != "0123456789abcdef" ||
		!reflect.DeepEqual(s.Get("owners"), []string{"203.0.113.1"}) {
		t.Fatalf("shared = %v", s)
	}

	want := link{
		Name: "mocnx7", IfID: 0x4D500007, Addrs: []netip.Addr{netip.MustParseAddr("192.0.2.10"), netip.MustParseAddr("2001:db8:10::a")},
		Via: netip.MustParseAddr("203.0.113.1"),
		Routes: []route{
			{Dst: netip.MustParsePrefix("10.45.0.0/16"), Src: netip.MustParseAddr("192.0.2.10")},
			{Dst: netip.MustParsePrefix("10.46.0.0/16"), Src: netip.MustParseAddr("192.0.2.10")},
			{Dst: netip.MustParsePrefix("2001:db8:45::/48"), Src: netip.MustParseAddr("2001:db8:10::a")},
		},
	}
	if got := h.links.links["mocnx7"]; !reflect.DeepEqual(got, want) {
		t.Fatalf("link = %+v, want %+v", got, want)
	}

	h.settle(t)

	if s := h.status(t, 7); s.State != StateUp || s.SeGWAddress != "203.0.113.1" || s.Error != "" || !s.Since.Equal(start) {
		t.Fatalf("after the attempt = %+v", s)
	}

	if got := len(h.f.sas["mocn-7"].children); got != 3 {
		t.Fatalf("children up = %d", got)
	}

	if got := h.links.links["mocnx7"].Via; got != netip.MustParseAddr("203.0.113.1") {
		t.Fatalf("via = %s", got)
	}

	h.f.takeCalls()
	h.pass(t)

	for _, c := range h.f.takeCalls() {
		if strings.HasPrefix(c, "load-") || strings.HasPrefix(c, "initiate") {
			t.Fatalf("a pass with nothing to do called %s", c)
		}
	}
}

func TestEachResolvedAddressIsTried(t *testing.T) {
	t.Parallel()

	h := newHarness(t, pskOperator(1, "A", "segw.operator-a.example", "10.45.0.0/16"))
	h.f.succeeds = func(remote string) (bool, []string) {
		if remote == "203.0.113.1" {
			return false, []string{
				"sending packet: from 192.0.2.1[500] to 203.0.113.1[500]",
				"giving up after 1 retransmits", "establishing IKE_SA failed, peer not responding",
			}
		}

		return true, nil
	}

	h.pass(t)
	h.settle(t)

	if s := h.status(t, 1); s.State != StateConnecting || s.SeGWAddress != "203.0.113.2" ||
		s.Error != "no answer from the SeGW" {
		t.Fatalf("after the first address = %+v", s)
	}

	if !strings.Contains(h.logs.String(), `msg="IPsec connection attempt failed" operator=A segw_address=203.0.113.1`) {
		t.Fatalf("logs = %s", h.logs.String())
	}

	h.settle(t)

	if s := h.status(t, 1); s.State != StateUp || s.SeGWAddress != "203.0.113.2" || s.Error != "" {
		t.Fatalf("after the second address = %+v", s)
	}

	if remote := h.f.conns["mocn-1"].Get("remote").(*vici.Message); remote.Get("id") != "segw.operator-a.example" {
		t.Fatalf("remote id = %v", remote.Get("id"))
	}
}

func TestEveryAddressFails(t *testing.T) {
	t.Parallel()

	h := newHarness(t, pskOperator(1, "A", "segw.operator-a.example", "10.45.0.0/16"))
	h.f.succeeds = func(string) (bool, []string) {
		return false, []string{"received AUTHENTICATION_FAILED notify error"}
	}

	h.pass(t)
	h.settle(t)
	h.settle(t)

	s := h.status(t, 1)
	if s.State != StateDown || s.Error != "received AUTHENTICATION_FAILED notify error" {
		t.Fatalf("after every address = %+v", s)
	}

	h.f.takeCalls()
	h.clock.advance(4 * time.Second)
	h.pass(t)

	if calls := h.f.takeCalls(); slices.ContainsFunc(calls, func(c string) bool { return strings.HasPrefix(c, "load-conn") }) {
		t.Fatalf("retried before the backoff: %q", calls)
	}

	h.f.succeeds = func(string) (bool, []string) { return true, nil }
	h.clock.advance(2 * time.Second)
	h.pass(t)
	h.settle(t)

	if s := h.status(t, 1); s.State != StateUp || s.SeGWAddress != "203.0.113.1" {
		t.Fatalf("after the backoff = %+v", s)
	}
}

func TestUnresolvableSeGW(t *testing.T) {
	t.Parallel()

	h := newHarness(t, pskOperator(1, "A", "missing.example", "10.45.0.0/16"))
	h.pass(t)

	if s := h.status(t, 1); s.State != StateDown || s.Error != "could not resolve missing.example: no such host" {
		t.Fatalf("status = %+v", s)
	}
}

func TestTunnelDownReconnects(t *testing.T) {
	t.Parallel()

	h := newHarness(t, pskOperator(1, "A", "segw.operator-a.example", "10.45.0.0/16"))
	h.f.succeeds = func(remote string) (bool, []string) { return remote == "203.0.113.2", nil }

	h.pass(t)
	h.settle(t)
	h.settle(t)

	if s := h.status(t, 1); s.State != StateUp {
		t.Fatalf("status = %+v", s)
	}

	delete(h.f.sas, "mocn-1")
	h.f.succeeds = func(string) (bool, []string) { return true, nil }
	h.pass(t)

	if s := h.status(t, 1); s.State != StateConnecting || s.SeGWAddress != "203.0.113.1" {
		t.Fatalf("after the tunnel dropped = %+v", s)
	}

	h.settle(t)

	if s := h.status(t, 1); s.State != StateUp || s.SeGWAddress != "203.0.113.1" {
		t.Fatalf("after reconnecting = %+v", s)
	}
}

func TestAdditionalKeyExchange(t *testing.T) {
	t.Parallel()

	h := newHarness(t, pskOperator(1, "A", "203.0.113.1", "10.45.0.0/16"))
	h.pass(t)
	h.settle(t)

	if got := h.f.conns["mocn-1"].Get("proposals"); !reflect.DeepEqual(got, ikeProposals) {
		t.Fatalf("proposals = %v", got)
	}

	h.ops[0].IPsec.AdditionalKE = db.MLKEM768
	h.pass(t)

	if _, ok := h.f.sas["mocn-1"]; ok {
		t.Fatal("the tunnel was kept after its additional key exchange changed")
	}

	h.pass(t)
	h.settle(t)

	want := []string{
		"aes128gcm16-prfsha256-ecp256-ke1_mlkem768",
		"aes256gcm16-prfsha384-ecp384-ke1_mlkem768",
		"aes256gcm16-prfsha384-x25519-ke1_mlkem768",
		"aes128-sha256-prfsha256-modp2048-ke1_mlkem768",
	}
	if got := h.f.conns["mocn-1"].Get("proposals"); !reflect.DeepEqual(got, want) {
		t.Fatalf("proposals = %v", got)
	}

	child := h.f.conns["mocn-1"].Get("children").(*vici.Message).Get("mocn-1-0").(*vici.Message)
	if got := child.Get("esp_proposals").([]string)[0]; got != "aes128gcm16-ecp256-esn-noesn-ke1_mlkem768-ke1_none" {
		t.Fatalf("esp_proposals[0] = %v", got)
	}

	if s := h.status(t, 1); s.State != StateUp {
		t.Fatalf("status = %+v", s)
	}

	h.ops[0].IPsec.AdditionalKE = "frodokem"
	h.pass(t)

	if s := h.status(t, 1); s.State != StateDown || s.Reason != ReasonConfigInvalid {
		t.Fatalf("status with an unsupported key exchange = %+v", s)
	}
}

func TestSettingsChangeReconnects(t *testing.T) {
	t.Parallel()

	h := newHarness(t, pskOperator(1, "A", "203.0.113.1", "10.45.0.0/16"))
	h.pass(t)
	h.settle(t)

	h.ops[0].IPsec.OperatorNetworks = append(h.ops[0].IPsec.OperatorNetworks, netip.MustParsePrefix("10.46.0.0/16"))
	h.pass(t)

	if _, ok := h.f.sas["mocn-1"]; ok {
		t.Fatal("the tunnel was kept after its settings changed")
	}

	h.pass(t)
	h.settle(t)

	if s := h.status(t, 1); s.State != StateUp || len(h.f.sas["mocn-1"].children) != 2 {
		t.Fatalf("status = %+v", s)
	}
}

func TestRemovedOperatorIsCleanedUp(t *testing.T) {
	t.Parallel()

	h := newHarness(t, pskOperator(1, "A", "203.0.113.1", "10.45.0.0/16"))
	h.pass(t)
	h.settle(t)

	h.f.conns["other"] = vici.NewMessage()
	h.ops = nil
	h.pass(t)

	if _, ok := h.f.conns["mocn-1"]; ok {
		t.Fatal("the connection is still loaded")
	}

	if _, ok := h.f.conns["other"]; !ok {
		t.Fatal("a connection Ella MOCN does not own was unloaded")
	}

	if len(h.f.sas) != 0 || len(h.f.shared) != 0 || len(h.links.links) != 0 {
		t.Fatalf("left behind: sas %v, shared %v, links %v", h.f.sas, h.f.shared, h.links.links)
	}

	if _, ok := h.m.Status(1); ok {
		t.Fatal("status of a deleted operator")
	}
}

func TestReset(t *testing.T) {
	t.Parallel()

	h := newHarness(t, pskOperator(1, "A", "203.0.113.1", "10.45.0.0/16"))
	h.pass(t)
	h.settle(t)

	if err := h.m.reset(t.Context(), h.main, 1); err != nil {
		t.Fatal(err)
	}

	if _, ok := h.f.sas["mocn-1"]; ok {
		t.Fatal("reset left the tunnel up")
	}

	h.pass(t)
	h.settle(t)

	if s := h.status(t, 1); s.State != StateUp {
		t.Fatalf("after reset = %+v", s)
	}

	if err := h.m.reset(t.Context(), h.main, 2); !errors.Is(err, ErrNoTunnel) {
		t.Fatalf("reset of an operator without IPsec = %v", err)
	}
}

func TestNetworkError(t *testing.T) {
	t.Parallel()

	h := newHarness(t, pskOperator(1, "A", "203.0.113.1", "10.45.0.0/16"))
	h.links.err = errors.New("operation not permitted")
	h.pass(t)

	if s := h.status(t, 1); s.State != StateDown || s.Error != "set up interface mocnx1: operation not permitted" {
		t.Fatalf("status = %+v", s)
	}

	if len(h.f.conns) != 0 {
		t.Fatal("connection loaded without its interface")
	}
}

func TestSeGWInsideOperatorNetworks(t *testing.T) {
	t.Parallel()

	h := newHarness(t, pskOperator(1, "A", "segw.operator-a.example", "203.0.113.0/24"))
	h.pass(t)

	if s := h.status(t, 1); s.State != StateDown ||
		s.Error != "segw.operator-a.example has no address outside the operator networks" {
		t.Fatalf("status = %+v", s)
	}
}

type testPKI struct {
	ca, leaf, peer *x509.Certificate
	key, caKey     *ecdsa.PrivateKey
}

func newTestPKI(t *testing.T) testPKI {
	t.Helper()

	caKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)

	caTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Operator CA"}, NotBefore: start.Add(-time.Hour),
		NotAfter: start.AddDate(5, 0, 0), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}

	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, caKey.Public(), caKey)
	if err != nil {
		t.Fatal(err)
	}

	ca, _ := x509.ParseCertificate(caDER)

	leafDER, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "mocn"}, DNSNames: []string{"mocn.neutralhost.example"},
		NotBefore: start.Add(-time.Hour), NotAfter: start.AddDate(1, 0, 0),
	}, ca, key.Public(), caKey)
	if err != nil {
		t.Fatal(err)
	}

	leaf, _ := x509.ParseCertificate(leafDER)

	peerKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)

	peerDER, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{
		SerialNumber: big.NewInt(4), Subject: pkix.Name{CommonName: "segw.operator-a.example"},
		DNSNames: []string{"segw.operator-a.example"}, NotBefore: start.Add(-time.Hour), NotAfter: start.AddDate(0, 6, 0),
		CRLDistributionPoints: []string{"http://crl.operator-a.example/ca.crl"},
	}, ca, peerKey.Public(), caKey)
	if err != nil {
		t.Fatal(err)
	}

	peer, _ := x509.ParseCertificate(peerDER)

	return testPKI{ca: ca, leaf: leaf, peer: peer, key: key, caKey: caKey}
}

func TestCertificateTunnel(t *testing.T) {
	t.Parallel()

	p := newTestPKI(t)
	pkcs8, _ := x509.MarshalPKCS8PrivateKey(p.key)

	o := pskOperator(3, "A", "203.0.113.1", "10.45.0.0/16")
	o.IPsec.Auth, o.IPsec.PSK = db.IPsecCertificate, ""
	o.IPsec.SeGWID, o.IPsec.OperatorCA = "segw.operator-a.example", pki.EncodeChain([]*x509.Certificate{p.ca})

	h := newHarness(t, o)
	h.ops[0].Certificate = &db.OperatorCertificate{Origin: db.CertificateImported, PrivateKey: pkcs8, Chain: pki.EncodeChain([]*x509.Certificate{p.leaf, p.ca})}

	id, err := keyID(p.leaf)
	if err != nil {
		t.Fatal(err)
	}

	var colons []string
	for i := 0; i < len(id); i += 2 {
		colons = append(colons, strings.ToUpper(id[i:i+2]))
	}

	h.f.keyID = strings.Join(colons, ":")
	h.f.keys["stale"] = true
	h.f.peerCerts = [][]byte{p.peer.Raw}

	h.pass(t)

	if !h.f.keys[h.f.keyID] || h.f.keys["stale"] {
		t.Fatalf("keys = %v", h.f.keys)
	}

	conn := h.f.conns["mocn-3"]
	local, remote := conn.Get("local").(*vici.Message), conn.Get("remote").(*vici.Message)

	if local.Get("auth") != authPubkey || local.Get("id") != "mocn.neutralhost.example" ||
		!reflect.DeepEqual(local.Get("certs"), []string{string(p.leaf.Raw)}) {
		t.Fatalf("local = %v", local)
	}

	if remote.Get("auth") != remoteAuthPubkey || remote.Get("id") != "segw.operator-a.example" ||
		remote.Get("revocation") != "strict" || !reflect.DeepEqual(remote.Get("cacerts"), []string{string(p.ca.Raw)}) {
		t.Fatalf("remote = %v", remote)
	}

	h.settle(t)

	s := h.status(t, 3)
	if s.State != StateUp || s.PeerCertificate == nil || s.PeerCertificate.Subject != "CN=segw.operator-a.example" ||
		!s.PeerCertificate.NotAfter.Equal(p.peer.NotAfter) {
		t.Fatalf("status = %+v", s)
	}

	h.f.takeCalls()
	h.pass(t)

	if calls := h.f.takeCalls(); slices.Contains(calls, "load-key type=any") {
		t.Fatalf("the key was loaded again: %q", calls)
	}

	renewedDER, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{
		SerialNumber: big.NewInt(3), Subject: pkix.Name{CommonName: "mocn"}, DNSNames: []string{"mocn.neutralhost.example"},
		NotBefore: start, NotAfter: start.AddDate(2, 0, 0),
	}, p.ca, p.key.Public(), p.caKey)
	if err != nil {
		t.Fatal(err)
	}

	renewed, _ := x509.ParseCertificate(renewedDER)
	h.ops[0].Certificate = &db.OperatorCertificate{Origin: db.CertificateImported, PrivateKey: pkcs8, Chain: pki.EncodeChain([]*x509.Certificate{renewed, p.ca})}
	h.pass(t)

	if calls := h.f.takeCalls(); !slices.Contains(calls, "rekey ike=mocn-3 reauth=yes") {
		t.Fatalf("calls after rotation = %q", calls)
	}
}

func TestCertificateProblem(t *testing.T) {
	t.Parallel()

	o := pskOperator(3, "A", "203.0.113.1", "10.45.0.0/16")
	o.IPsec.Auth, o.IPsec.PSK = db.IPsecCertificate, ""
	h := newHarness(t, o)
	h.pass(t)

	if s := h.status(t, 3); s.State != StateDown || s.Reason != ReasonCertificateMissing ||
		s.Error != "no certificate is installed" {
		t.Fatalf("status = %+v", s)
	}

	if len(h.f.conns) != 0 {
		t.Fatalf("conns = %v", h.f.conns)
	}
}

func TestFenceWithoutTunnel(t *testing.T) {
	t.Parallel()

	o := pskOperator(3, "A", "203.0.113.1", "10.45.0.0/16")
	o.IPsec.Auth, o.IPsec.PSK = db.IPsecCertificate, ""
	h := newHarness(t, o)
	h.m.setConnected(false)

	if err := h.m.Reconcile(t.Context()); err != nil {
		t.Fatal(err)
	}

	want := link{
		Name: "mocnx3", IfID: 0x4D500003, Addrs: []netip.Addr{netip.MustParseAddr("192.0.2.10")},
		Routes: []route{{Dst: netip.MustParsePrefix("10.45.0.0/16"), Src: netip.MustParseAddr("192.0.2.10")}},
	}
	if got := h.links.links["mocnx3"]; !reflect.DeepEqual(got, want) {
		t.Fatalf("link = %+v, want %+v", got, want)
	}

	h.m.setConnected(true)
	h.pass(t)

	if _, ok := h.links.links["mocnx3"]; !ok {
		t.Fatal("the pass removed the interface of an operator without a certificate")
	}

	h.ops = nil
	h.pass(t)

	if _, ok := h.links.links["mocnx3"]; ok {
		t.Fatal("the interface of a deleted operator is kept")
	}
}

func TestFenceError(t *testing.T) {
	t.Parallel()

	h := newHarness(t, pskOperator(3, "A", "203.0.113.1", "10.45.0.0/16"))
	h.links.err = errors.New("operation not permitted")

	if err := h.m.Reconcile(t.Context()); err == nil || !strings.Contains(err.Error(), "mocnx3") {
		t.Fatalf("err = %v", err)
	}
}

func TestUnavailable(t *testing.T) {
	t.Parallel()

	h := newHarness(t, pskOperator(1, "A", "203.0.113.1", "10.45.0.0/16"))
	h.m.setConnected(false)

	if !h.m.offline(t.Context()) {
		t.Fatal("offline found no operator with IPsec")
	}

	if s, ok := h.m.Status(1); !ok || s.State != StateUnavailable {
		t.Fatalf("status = %+v", s)
	}

	if err := h.m.Reset(t.Context(), 1); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("reset = %v", err)
	}

	want := `
# HELP ellamocn_ipsec_charon_connected 1 while Ella MOCN is connected to charon's vici socket, 0 otherwise.
# TYPE ellamocn_ipsec_charon_connected gauge
ellamocn_ipsec_charon_connected 0
# HELP ellamocn_ipsec_tunnel_state 1 for the current state of the operator's IPsec tunnel, 0 for the other states.
# TYPE ellamocn_ipsec_tunnel_state gauge
ellamocn_ipsec_tunnel_state{operator="A",state="connecting"} 0
ellamocn_ipsec_tunnel_state{operator="A",state="down"} 0
ellamocn_ipsec_tunnel_state{operator="A",state="unavailable"} 1
ellamocn_ipsec_tunnel_state{operator="A",state="up"} 0
`
	if err := testutil.CollectAndCompare(h.m, strings.NewReader(want)); err != nil {
		t.Fatal(err)
	}
}

func TestRun(t *testing.T) {
	t.Parallel()

	h := newHarness(t, pskOperator(1, "A", "203.0.113.1", "10.45.0.0/16"))
	h.m.setConnected(false)
	h.m.gen = 0

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})

	go func() {
		defer close(done)

		h.m.Run(ctx)
	}()

	waitFor(t, func() bool { s, _ := h.m.Status(1); return s.State == StateUp })

	if err := h.m.Reset(t.Context(), 1); err != nil {
		t.Fatal(err)
	}

	waitFor(t, func() bool { s, _ := h.m.Status(1); return s.State == StateUp })

	h.f.mu.Lock()
	delete(h.f.sas, "mocn-1")
	h.f.mu.Unlock()

	h.f.events <- vici.Event{Name: "ike-updown", Message: reply("mocn-1", reply("remote-host", "203.0.113.1"))}

	h.f.events <- vici.Event{Name: "log", Message: reply("ikesa-name", "mocn-1", "level", "0", "group", "IKE",
		"msg", "deleting IKE_SA mocn-1[3] between 192.0.2.1...203.0.113.1")}

	waitFor(t, func() bool {
		h.f.mu.Lock()
		defer h.f.mu.Unlock()

		logs := h.logs.String()

		return strings.Contains(logs, "IPsec tunnel down") && h.f.sas["mocn-1"] != nil &&
			strings.Contains(logs, `msg="deleting IKE_SA mocn-1[3] between 192.0.2.1...203.0.113.1" component=charon group=IKE operator=A`)
	})

	cancel()
	<-done
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()

	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}

		time.Sleep(10 * time.Millisecond)
	}
}

func TestFailureReason(t *testing.T) {
	t.Parallel()

	logs := func(lines ...string) []*vici.Message {
		out := make([]*vici.Message, 0, len(lines))
		for _, l := range lines {
			out = append(out, reply("level", "1", "msg", l))
		}

		return out
	}

	failed := errors.New("command failed: establishing CHILD_SA 'mocn-1-0' failed")

	for name, tc := range map[string]struct {
		logs []*vici.Message
		want string
	}{
		"revoked": {
			logs(`checking certificate status of "CN=segw"`, "certificate was revoked on Dec 06 14:00:00 UTC 2026, reason: unspecified",
				"constraint check failed: peer not authenticated by CA", "no alternative config found"),
			"certificate was revoked on Dec 06 14:00:00 UTC 2026, reason: unspecified",
		},
		"notify":     {logs("received AUTHENTICATION_FAILED notify error"), "received AUTHENTICATION_FAILED notify error"},
		"no answer":  {logs("retransmit 3 of request with message ID 0"), "no answer from the SeGW"},
		"nothing":    {nil, "establishing CHILD_SA 'mocn-1-0' failed"},
		"constraint": {logs("constraint check failed: peer not authenticated by CA 'CN=Operator CA'", "no alternative config found"), "constraint check failed: peer not authenticated by CA 'CN=Operator CA'"},
	} {
		if got := failureReason(tc.logs, failed); got != tc.want {
			t.Errorf("%s = %q, want %q", name, got, tc.want)
		}
	}
}

func TestSelfSignedSeGWCertificateIsPinned(t *testing.T) {
	t.Parallel()

	p := newTestPKI(t)
	self := p.ca

	o := pskOperator(3, "A", "203.0.113.1", "10.45.0.0/16")
	o.IPsec.Auth, o.IPsec.PSK = db.IPsecCertificate, ""
	o.IPsec.SeGWID, o.IPsec.OperatorCA = "CN=Operator CA", pki.EncodeChain([]*x509.Certificate{self})

	pkcs8, _ := x509.MarshalPKCS8PrivateKey(p.key)

	o.Certificate = &db.OperatorCertificate{
		Origin: db.CertificateImported, PrivateKey: pkcs8,
		Chain: pki.EncodeChain([]*x509.Certificate{p.leaf}),
	}

	tn, err := tunnelOf(o)
	if err != nil {
		t.Fatal(err)
	}

	conn, err := tn.conn(netip.MustParseAddr("203.0.113.1"))
	if err != nil {
		t.Fatal(err)
	}

	remote := conn.Get("mocn-3").(*vici.Message).Get("remote").(*vici.Message)
	if !reflect.DeepEqual(remote.Get("certs"), []string{string(self.Raw)}) || remote.Get("cacerts") != nil {
		t.Fatalf("remote = %v", remote)
	}

	o.IPsec.SeGWID = "segw.operator-a.example"

	if tn, err = tunnelOf(o); err != nil || len(tn.Pinned) != 0 || len(tn.CAs) != 1 {
		t.Fatalf("a CA that does not carry the SeGW ID: %+v, %v", tn, err)
	}
}

func certificateHarness(t *testing.T) (*harness, testPKI) {
	t.Helper()

	p := newTestPKI(t)
	pkcs8, _ := x509.MarshalPKCS8PrivateKey(p.key)

	o := pskOperator(3, "A", "203.0.113.1", "10.45.0.0/16")
	o.IPsec.Auth, o.IPsec.PSK = db.IPsecCertificate, ""
	o.IPsec.SeGWID, o.IPsec.OperatorCA = "segw.operator-a.example", pki.EncodeChain([]*x509.Certificate{p.ca})

	h := newHarness(t, o)
	h.ops[0].Certificate = &db.OperatorCertificate{Origin: db.CertificateImported, PrivateKey: pkcs8, Chain: pki.EncodeChain([]*x509.Certificate{p.leaf, p.ca})}
	h.f.peerCerts = [][]byte{p.peer.Raw}

	return h, p
}

func TestPeerCertificateWithoutCDP(t *testing.T) {
	t.Parallel()

	h, p := certificateHarness(t)

	noCDP := *p.peer
	noCDP.CRLDistributionPoints = nil

	der, err := x509.CreateCertificate(rand.Reader, &noCDP, p.ca, p.peer.PublicKey, p.caKey)
	if err != nil {
		t.Fatal(err)
	}

	h.f.peerCerts = [][]byte{der}
	h.pass(t)
	h.settle(t)

	s := h.status(t, 3)
	if s.State != StateDown || s.Reason != ReasonCertificateInvalid || !strings.Contains(s.Error, "CRL distribution point") {
		t.Fatalf("status = %+v", s)
	}

	if len(h.f.sas) != 0 {
		t.Fatalf("SAs left = %v", h.f.sas)
	}
}

func TestReauthenticationAtExpiry(t *testing.T) {
	t.Parallel()

	h, p := certificateHarness(t)
	h.pass(t)
	h.settle(t)
	h.f.takeCalls()

	h.clock.advance(p.peer.NotAfter.Sub(start) + time.Second)
	h.pass(t)
	h.pass(t)

	calls := h.f.takeCalls()
	if n := len(slices.DeleteFunc(calls, func(c string) bool { return c != "rekey ike=mocn-3 reauth=yes" })); n != 1 {
		t.Fatalf("reauthentications = %d", n)
	}
}

func TestReauthenticationAfterPeerRenewal(t *testing.T) {
	t.Parallel()

	h, p := certificateHarness(t)
	h.pass(t)
	h.settle(t)

	h.clock.advance(p.peer.NotAfter.Sub(start) + time.Second)

	renewed := *p.peer
	renewed.NotBefore, renewed.NotAfter = h.clock.Now().Add(-time.Minute), start.AddDate(2, 0, 0)

	der, err := x509.CreateCertificate(rand.Reader, &renewed, p.ca, p.peer.PublicKey, p.caKey)
	if err != nil {
		t.Fatal(err)
	}

	h.f.peerCerts = [][]byte{p.peer.Raw, der}
	h.pass(t)
	h.pass(t)

	if s := h.status(t, 3); s.PeerCertificate == nil || !s.PeerCertificate.NotAfter.Equal(start.AddDate(2, 0, 0)) {
		t.Fatalf("peer certificate after renewal = %+v", s.PeerCertificate)
	}

	h.f.takeCalls()
	h.clock.advance(p.leaf.NotAfter.Sub(h.clock.Now()) + time.Second)
	h.pass(t)

	if calls := h.f.takeCalls(); !slices.Contains(calls, "rekey ike=mocn-3 reauth=yes") {
		t.Fatalf("no reauthentication at the local certificate's expiry: %q", calls)
	}
}

func TestChangeDuringAttempt(t *testing.T) {
	t.Parallel()

	h := newHarness(t, pskOperator(1, "A", "203.0.113.1", "10.45.0.0/16"))
	h.pass(t)

	h.ops[0].IPsec.SeGWAddress = "203.0.113.9"
	h.ops[0].IPsec.SeGWID = ""

	for range 3 {
		h.pass(t)

		select {
		case r := <-h.m.results:
			h.m.result(t.Context(), r)
		case <-time.After(time.Second):
		}
	}

	h.pass(t)

	if sa := h.f.sas["mocn-1"]; sa == nil || sa.remote != "203.0.113.9" {
		t.Fatalf("SA = %+v", sa)
	}

	if s := h.status(t, 1); s.State != StateUp || s.SeGWAddress != "203.0.113.9" {
		t.Fatalf("status = %+v", s)
	}
}

func TestCertificateRemovedTakesTunnelDown(t *testing.T) {
	t.Parallel()

	h, _ := certificateHarness(t)
	h.pass(t)
	h.settle(t)

	h.ops[0].Certificate = &db.OperatorCertificate{CSRPrivateKey: []byte{1}, CSR: "csr"}
	h.pass(t)

	if s := h.status(t, 3); s.State != StateDown || s.Reason != ReasonCertificateMissing {
		t.Fatalf("status = %+v", s)
	}
}

func TestAuthSwitchReloadsPSK(t *testing.T) {
	t.Parallel()

	h, _ := certificateHarness(t)
	o := h.ops[0]

	psk := o
	p := *o.IPsec
	p.Auth, p.PSK, p.OperatorCA = db.IPsecPSK, "0123456789abcdef", ""
	psk.IPsec = &p

	h.ops[0] = psk
	h.pass(t)
	h.settle(t)

	h.ops[0] = o
	h.pass(t)

	if _, ok := h.f.shared["mocn-3"]; ok {
		t.Fatal("the PSK was kept")
	}

	h.ops[0] = psk
	h.pass(t)

	if _, ok := h.f.shared["mocn-3"]; !ok {
		t.Fatal("the PSK was not loaded again")
	}
}

func TestResetDuringAttempt(t *testing.T) {
	t.Parallel()

	h := newHarness(t, pskOperator(1, "A", "203.0.113.1", "10.45.0.0/16"))
	h.pass(t)
	h.f.takeCalls()

	if err := h.m.reset(t.Context(), h.main, 1); err != nil {
		t.Fatal(err)
	}

	if calls := h.f.takeCalls(); slices.ContainsFunc(calls, func(c string) bool { return strings.HasPrefix(c, "terminate") }) {
		t.Fatalf("reset terminated the attempt in flight: %q", calls)
	}

	h.settle(t)

	if s := h.status(t, 1); s.State != StateUp {
		t.Fatalf("after reset = %+v", s)
	}
}

func TestTransientSAStates(t *testing.T) {
	t.Parallel()

	h := newHarness(t, pskOperator(1, "A", "203.0.113.1", "10.45.0.0/16"))
	h.pass(t)
	h.settle(t)

	h.f.sas["mocn-1"].state = "REKEYING"
	h.clock.advance(time.Hour)
	h.f.takeCalls()
	h.pass(t)

	if calls := h.f.takeCalls(); slices.ContainsFunc(calls, func(c string) bool { return strings.HasPrefix(c, "terminate") }) {
		t.Fatalf("a rekeying SA was terminated: %q", calls)
	}

	if s := h.status(t, 1); s.State != StateUp {
		t.Fatalf("status = %+v", s)
	}

	h.f.sas["mocn-1"].state = "CONNECTING"
	h.pass(t)
	h.clock.advance(attemptTimeout + time.Second)
	h.pass(t)

	if h.f.sas["mocn-1"] != nil {
		t.Fatal("a stuck SA was kept")
	}
}

func TestAttemptMetrics(t *testing.T) {
	t.Parallel()

	h := newHarness(t, pskOperator(1, "A", "203.0.113.1", "10.45.0.0/16"))
	h.f.succeeds = func(string) (bool, []string) { return false, []string{"received AUTHENTICATION_FAILED notify error"} }
	h.pass(t)
	h.settle(t)

	h.f.succeeds = func(string) (bool, []string) { return true, nil }
	h.clock.advance(maxRetry)
	h.pass(t)
	h.settle(t)

	want := `
# HELP ellamocn_ipsec_connection_attempts_total IPsec connection attempts to the operator's SeGW, by result.
# TYPE ellamocn_ipsec_connection_attempts_total counter
ellamocn_ipsec_connection_attempts_total{operator="A",result="auth_failed"} 1
ellamocn_ipsec_connection_attempts_total{operator="A",result="success"} 1
`
	if err := testutil.CollectAndCompare(h.m, strings.NewReader(want), "ellamocn_ipsec_connection_attempts_total"); err != nil {
		t.Fatal(err)
	}
}

func TestPSKOwnersFollowLocalID(t *testing.T) {
	t.Parallel()

	o := pskOperator(1, "A", "203.0.113.1", "10.45.0.0/16")
	h := newHarness(t, o)
	h.pass(t)
	h.settle(t)

	if got := h.f.shared["mocn-1"].Get("owners"); !reflect.DeepEqual(got, []string{"203.0.113.1"}) {
		t.Fatalf("owners = %v", got)
	}

	p := *o.IPsec
	p.LocalID = "a.neutralhost.example"
	o.IPsec = &p
	h.ops[0] = o
	h.pass(t)

	if got := h.f.shared["mocn-1"].Get("owners"); !reflect.DeepEqual(got, []string{"203.0.113.1", "a.neutralhost.example"}) {
		t.Fatalf("owners = %v", got)
	}
}

func TestATunnelWithoutItsSecretFails(t *testing.T) {
	t.Parallel()

	o := pskOperator(3, "A", "203.0.113.1", "10.45.0.0/16")
	o.IPsec.PSK, o.SecretsErr = "", encryption.ErrLocked

	if _, err := tunnelOf(o); !errors.Is(err, encryption.ErrLocked) {
		t.Fatalf("tunnelOf without the PSK = %v", err)
	}

	p := newTestPKI(t)
	o.IPsec.Auth, o.IPsec.SeGWID = db.IPsecCertificate, "CN=Operator CA"
	o.IPsec.OperatorCA = pki.EncodeChain([]*x509.Certificate{p.ca})
	o.Certificate = &db.OperatorCertificate{
		Origin: db.CertificateImported, Chain: pki.EncodeChain([]*x509.Certificate{p.leaf}),
	}

	if _, err := tunnelOf(o); !errors.Is(err, encryption.ErrLocked) {
		t.Fatalf("tunnelOf without the private key = %v", err)
	}
}
