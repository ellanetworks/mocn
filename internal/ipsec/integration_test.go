//go:build integration

package ipsec

import (
	"cmp"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"errors"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/ellanetworks/core/sctp"
	"github.com/ellanetworks/mocn/internal/db"
	"github.com/ellanetworks/mocn/internal/pki"
	"github.com/strongswan/govici/vici"
	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netns"
)

const (
	charonPath  = "/usr/lib/ipsec/charon"
	ellaSocket  = "/run/charon/charon.vici"
	segwDir     = "/tmp/segw"
	segwSocket  = segwDir + "/charon.vici"
	segwNetns   = "segw"
	segwAddr    = "198.51.100.2"
	deadAddr    = "198.51.100.3"
	segwName    = "segw.operator-a.example"
	ellaName    = "mocn.neutralhost.example"
	innerIPv4   = "192.0.2.10"
	innerIPv6   = "2001:db8:10::a"
	coreIPv4    = "10.45.0.1"
	coreIPv6    = "2001:db8:45::1"
	upTimeout   = 90 * time.Second
	coreSCTPort = 36412
)

const segwConf = `charon {
	load = random drbg nonce kdf openssl ml pem pkcs1 pkcs8 x509 revocation constraints pubkey curl ldap kernel-netlink socket-default vici
	plugins {
		vici {
			socket = unix://` + segwSocket + `
		}
	}
	filelog {
		stderr {
			default = 1
			ike_name = yes
			flush_line = yes
		}
	}
}
`

type testCA struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
}

type integration struct {
	t        *testing.T
	ca       testCA
	ellaKey  *ecdsa.PrivateKey
	crlURL   string
	ella     *exec.Cmd
	ellaLog  *os.File
	segw     client
	segwKeys []string
	segwESP  string
	segwIKE  string
	m        *Manager
	mu       sync.Mutex
	op       db.Operator
	cert     db.OperatorCertificate
	serial   int64
	logLines *lockedBuffer
}

func TestIntegration(t *testing.T) {
	if os.Getuid() != 0 {
		t.Skip("needs root")
	}

	if _, err := os.Stat(charonPath); err != nil {
		t.Skip("needs charon")
	}

	e := &integration{t: t, serial: 10, logLines: &lockedBuffer{}}
	e.network()
	e.pki()
	e.startSeGW()
	e.startElla()
	e.startManager()

	t.Run("up, dual-stack, SCTP through the tunnel", func(t *testing.T) {
		s := e.waitState(t, StateUp)
		if s.SeGWAddress != segwAddr || s.PeerCertificate == nil || s.PeerCertificate.Subject != "CN="+segwName {
			t.Fatalf("status = %+v", s)
		}

		l, err := netlink.LinkByName("mocnx1")
		if err != nil {
			t.Fatal(err)
		}

		if x, ok := l.(*netlink.Xfrmi); !ok || x.Ifid != ifID(1) || l.Attrs().MTU != 1380 {
			t.Fatalf("link = %+v", l)
		}

		e.sctp(t, coreIPv4, innerIPv4)
		e.sctp(t, coreIPv6, innerIPv6)
	})

	t.Run("reset", func(t *testing.T) {
		before := e.ikeID(t)

		if err := e.m.Reset(t.Context(), 1); err != nil {
			t.Fatal(err)
		}

		waitUntil(t, upTimeout, func() bool {
			s, _ := e.m.Status(1)
			return s.State == StateUp && e.ikeID(t) != before
		})

		e.sctp(t, coreIPv4, innerIPv4)
	})

	t.Run("certificate rotation", func(t *testing.T) {
		before := e.ikeID(t)
		renewed := e.issueElla()

		e.update(func() { e.cert.Chain = pki.EncodeChain([]*x509.Certificate{renewed, e.ca.cert}) })

		waitUntil(t, upTimeout, func() bool {
			s, _ := e.m.Status(1)
			return s.State == StateUp && e.ikeID(t) != before
		})
		e.sctp(t, coreIPv4, innerIPv4)
	})

	t.Run("an FQDN with a dead address first", func(t *testing.T) {
		e.update(func() { e.op.IPsec.SeGWAddress = segwName })

		waitUntil(t, 2*upTimeout, func() bool {
			s, _ := e.m.Status(1)
			return s.State == StateUp && strings.Contains(e.logLines.String(), "segw_address="+deadAddr)
		})

		e.update(func() { e.op.IPsec.SeGWAddress = segwAddr })
		e.waitState(t, StateUp)
	})

	for _, esp := range []string{"aes128gmac-ecp256", "aes128-sha1-modp2048"} {
		t.Run("a SeGW that accepts only "+esp, func(t *testing.T) {
			e.segwESP = esp
			defer func() { e.segwESP = "" }()

			e.segwUse(t, e.issueSeGW(e.crlURL, false))
			e.reset(t)

			e.waitState(t, StateUp)
			e.sctp(t, coreIPv4, innerIPv4)
		})
	}

	t.Run("an additional ML-KEM-768 key exchange", func(t *testing.T) {
		e.segwIKE, e.segwESP = "aes128gcm16-prfsha256-ecp256-ke1_mlkem768", "aes128gcm16-ecp256-ke1_mlkem768"
		defer func() { e.segwIKE, e.segwESP = "", "" }()

		before := e.ikeID(t)

		e.segwUse(t, e.issueSeGW(e.crlURL, false))
		e.update(func() { e.op.IPsec.AdditionalKE = db.MLKEM768 })

		waitUntil(t, upTimeout, func() bool {
			s, _ := e.m.Status(1)
			return s.State == StateUp && e.ikeID(t) != before
		})
		e.sctp(t, coreIPv4, innerIPv4)

		if got := e.ikeKE(t); got != "ECP_256/ML_KEM_768" {
			t.Fatalf("key exchanges = %q", got)
		}

		if err := call(t.Context(), e.segw, "rekey", "child", "net"); err != nil {
			t.Fatal(err)
		}

		waitUntil(t, upTimeout, func() bool { return e.childKE(t) == "ECP_256/ML_KEM_768" })
		e.sctp(t, coreIPv4, innerIPv4)
	})

	t.Run("an additional key exchange the SeGW does not support", func(t *testing.T) {
		e.segwUse(t, e.issueSeGW(e.crlURL, false))
		e.reset(t)

		waitUntil(t, upTimeout, func() bool {
			s, _ := e.m.Status(1)
			return s.State == StateDown && s.Reason == ReasonProposalRejected
		})

		e.update(func() { e.op.IPsec.AdditionalKE = "" })
		e.waitState(t, StateUp)
	})

	t.Run("a self-signed SeGW certificate trusted directly", func(t *testing.T) {
		key := newKey(t)

		pkcs8, err := x509.MarshalPKCS8PrivateKey(key)
		if err != nil {
			t.Fatal(err)
		}

		e.segwKeys = append(e.segwKeys, keyPEM(pkcs8))
		self := selfSigned(t, key)
		e.segwUse(t, self)
		e.update(func() { e.op.IPsec.OperatorCA = pki.EncodeChain([]*x509.Certificate{self}) })
		e.reset(t)

		e.waitState(t, StateUp)
		e.sctp(t, coreIPv4, innerIPv4)
	})

	for _, tc := range []struct {
		name  string
		cert  func() *x509.Certificate
		segID string
		want  string
	}{
		{"a revoked SeGW certificate", func() *x509.Certificate { return e.issueSeGW(e.crlURL, true) }, segwName, "revoked"},
		{"no CRL distribution point", func() *x509.Certificate { return e.issueSeGW("", false) }, segwName, "certificate status is not available"},
		{"an unreachable CRL", func() *x509.Certificate { return e.issueSeGW("http://127.0.0.1:1/ca.crl", false) }, segwName, "certificate status is not available"},
		{"a wrong SeGW ID", func() *x509.Certificate { return e.issueSeGW(e.crlURL, false) }, "other.example", "AUTHENTICATION_FAILED"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e.segwUse(t, tc.cert())

			if err := call(t.Context(), e.dialElla(t), "flush-certs", "type", "X509_CRL"); err != nil {
				t.Fatal(err)
			}

			e.update(func() {
				e.op.IPsec.OperatorCA = pki.EncodeChain([]*x509.Certificate{e.ca.cert})
				e.op.IPsec.SeGWID = tc.segID
			})
			e.reset(t)

			s := e.waitDown(t)
			if !strings.Contains(s.Error, tc.want) {
				t.Fatalf("error = %q, want it to mention %q", s.Error, tc.want)
			}
		})
	}

	t.Run("a SeGW identified by a multi-RDN DN", func(t *testing.T) {
		cert := e.issueSeGW(e.crlURL, false, pkix.Name{
			Country: []string{"FR"}, Organization: []string{"Operator A"},
			CommonName: segwName,
		})
		e.segwUse(t, cert)
		e.update(func() { e.op.IPsec.SeGWID = "CN=" + segwName + ", O=Operator A, C=FR" })
		e.reset(t)

		e.waitState(t, StateUp)
	})

	t.Run("charon restart", func(t *testing.T) {
		e.segwUse(t, e.issueSeGW(e.crlURL, false))
		e.update(func() { e.op.IPsec.SeGWID = segwName })
		e.reset(t)
		e.waitState(t, StateUp)

		e.stopElla()
		e.waitState(t, StateUnavailable)
		e.startElla()

		e.waitState(t, StateUp)
		e.sctp(t, coreIPv4, innerIPv4)
	})

	t.Run("operator removed", func(t *testing.T) {
		e.update(func() { e.op.IPsec = nil })

		waitUntil(t, upTimeout, func() bool {
			_, err := netlink.LinkByName("mocnx1")
			return err != nil
		})

		conns, err := e.dialElla(t).Call(t.Context(), "get-conns", nil)
		if err != nil || len(stringList(conns.Get("conns"))) != 0 {
			t.Fatalf("connections left = %v, %v", conns, err)
		}
	})
}

func run(t *testing.T, args ...string) {
	t.Helper()

	if out, err := exec.CommandContext(t.Context(), args[0], args[1:]...).CombinedOutput(); err != nil {
		t.Fatalf("%s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

func (e *integration) network() {
	t := e.t

	run(t, "sh", "-c", "echo 0 > /proc/sys/net/ipv6/conf/all/disable_ipv6")
	run(t, "ip", "netns", "add", segwNetns)
	t.Cleanup(func() { _ = exec.CommandContext(context.Background(), "ip", "netns", "del", segwNetns).Run() })

	run(t, "ip", "link", "add", "ella0", "type", "veth", "peer", "name", "segw0")
	t.Cleanup(func() { _ = exec.CommandContext(context.Background(), "ip", "link", "del", "ella0").Run() })

	run(t, "ip", "link", "set", "segw0", "netns", segwNetns)
	run(t, "ip", "addr", "add", "198.51.100.1/24", "dev", "ella0")
	run(t, "ip", "link", "set", "ella0", "up")

	for _, cmd := range [][]string{
		{"sh", "-c", "echo 0 > /proc/sys/net/ipv6/conf/all/disable_ipv6"},
		{"ip", "link", "set", "lo", "up"},
		{"ip", "addr", "add", segwAddr + "/24", "dev", "segw0"},
		{"ip", "link", "set", "segw0", "up"},
		{"ip", "link", "add", "core", "type", "dummy"},
		{"ip", "addr", "add", coreIPv4 + "/32", "dev", "core"},
		{"ip", "addr", "add", coreIPv6 + "/128", "dev", "core", "nodad"},
		{"ip", "link", "set", "core", "up"},
	} {
		run(t, append([]string{"ip", "netns", "exec", segwNetns}, cmd...)...)
	}
}

func newKey(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()

	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	return k
}

func create(t *testing.T, tmpl, parent *x509.Certificate, pub any, key crypto.Signer) *x509.Certificate {
	t.Helper()

	der, err := x509.CreateCertificate(rand.Reader, tmpl, parent, pub, key)
	if err != nil {
		t.Fatal(err)
	}

	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}

	return cert
}

func (e *integration) pki() {
	t := e.t
	now := time.Now()

	e.ca.key = newKey(t)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Operator CA"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.AddDate(5, 0, 0), IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
	}
	e.ca.cert = create(t, tmpl, tmpl, e.ca.key.Public(), e.ca.key)

	e.ellaKey = newKey(t)

	revoked := big.NewInt(1000)

	crl, err := x509.CreateRevocationList(rand.Reader, &x509.RevocationList{
		Number: big.NewInt(1), ThisUpdate: now.Add(-time.Hour), NextUpdate: now.Add(24 * time.Hour),
		RevokedCertificateEntries: []x509.RevocationListEntry{{SerialNumber: revoked, RevocationTime: now.Add(-time.Hour)}},
	}, e.ca.cert, e.ca.key)
	if err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/pkix-crl")
		_, _ = w.Write(crl)
	}))
	t.Cleanup(srv.Close)

	e.crlURL = srv.URL + "/ca.crl"

	pkcs8, err := x509.MarshalPKCS8PrivateKey(e.ellaKey)
	if err != nil {
		t.Fatal(err)
	}

	leaf := e.issueElla()
	e.cert = db.OperatorCertificate{
		Origin: db.CertificateImported, PrivateKey: pkcs8,
		Chain: pki.EncodeChain([]*x509.Certificate{leaf, e.ca.cert}),
	}
	e.op = db.Operator{ID: 1, Name: "Operator A", IPsec: &db.IPsec{
		SeGWAddress: segwAddr, SeGWID: segwName, Auth: db.IPsecCertificate,
		OperatorCA: pki.EncodeChain([]*x509.Certificate{e.ca.cert}),
		InnerIPv4:  netip.MustParseAddr(innerIPv4), InnerIPv6: netip.MustParseAddr(innerIPv6),
		OperatorNetworks: []netip.Prefix{netip.MustParsePrefix("10.45.0.0/16"), netip.MustParsePrefix("2001:db8:45::/48")},
	}}
}

func (e *integration) issueElla() *x509.Certificate {
	e.serial++

	return create(e.t, &x509.Certificate{
		SerialNumber: big.NewInt(e.serial), Subject: pkix.Name{CommonName: ellaName}, DNSNames: []string{ellaName},
		NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().AddDate(1, 0, 0),
		KeyUsage: x509.KeyUsageDigitalSignature,
	}, e.ca.cert, e.ellaKey.Public(), e.ca.key)
}

func (e *integration) issueSeGW(cdp string, revoked bool, subject ...pkix.Name) *x509.Certificate {
	e.serial++

	serial := big.NewInt(e.serial)
	if revoked {
		serial = big.NewInt(1000)
	}

	tmpl := &x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: segwName}, DNSNames: []string{segwName},
		NotBefore: time.Now().Add(time.Duration(e.serial)*time.Second - time.Hour), NotAfter: time.Now().AddDate(1, 0, 0),
		KeyUsage: x509.KeyUsageDigitalSignature,
	}

	if cdp != "" {
		tmpl.CRLDistributionPoints = []string{cdp}
	}

	if len(subject) > 0 {
		tmpl.Subject, tmpl.DNSNames = subject[0], nil
	}

	key := newKey(e.t)

	pkcs8, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		e.t.Fatal(err)
	}

	e.segwKeys = append(e.segwKeys, keyPEM(pkcs8))

	return create(e.t, tmpl, e.ca.cert, key.Public(), e.ca.key)
}

func selfSigned(t *testing.T, key *ecdsa.PrivateKey) *x509.Certificate {
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(7), Subject: pkix.Name{CommonName: segwName}, DNSNames: []string{segwName},
		NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().AddDate(1, 0, 0),
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, BasicConstraintsValid: true, IsCA: true,
	}

	return create(t, tmpl, tmpl, key.Public(), key)
}

func waitSocket(t *testing.T, path string) client {
	t.Helper()

	var last error

	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		c, err := dialSocket(path, false)(t.Context())
		if err == nil {
			return c
		}

		last = err
	}

	t.Fatalf("charon at %s: %v", path, last)

	return nil
}

func (e *integration) startSeGW() {
	t := e.t

	if err := os.MkdirAll(segwDir, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(segwDir+"/strongswan.conf", []byte(segwConf), 0o644); err != nil {
		t.Fatal(err)
	}

	logFile, err := os.Create(segwDir + "/charon.log")
	if err != nil {
		t.Fatal(err)
	}

	cmd := exec.CommandContext(context.Background(), "ip", "netns", "exec", segwNetns, "unshare", "-m", "sh", "-c",
		"mount -t tmpfs none /run/charon && exec "+charonPath)

	cmd.Env = append(os.Environ(), "STRONGSWAN_CONF="+segwDir+"/strongswan.conf")
	cmd.Stdout, cmd.Stderr = logFile, logFile

	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		_ = cmd.Wait()

		if t.Failed() {
			out, _ := os.ReadFile(segwDir + "/charon.log")
			t.Logf("SeGW charon:\n%s", out)
		}
	})

	e.segw = waitSocket(t, segwSocket)
	t.Cleanup(func() { _ = e.segw.Close() })

	e.segwUse(t, e.issueSeGW(e.crlURL, false))
}

func (e *integration) segwUse(t *testing.T, cert *x509.Certificate) {
	t.Helper()

	if err := call(t.Context(), e.segw, "clear-creds"); err != nil {
		t.Fatal(err)
	}

	for _, k := range e.segwKeys {
		if err := call(t.Context(), e.segw, "load-key", "type", "any", "data", k); err != nil {
			t.Fatal(err)
		}
	}

	id := segwName
	if len(cert.DNSNames) == 0 {
		id = "asn1dn:#" + hex.EncodeToString(cert.RawSubject)
	}

	conn := msg(
		"version", "2",
		"local_addrs", []string{segwAddr},
		"proposals", []string{cmp.Or(e.segwIKE, "aes128gcm16-prfsha256-ecp256")},
		"local", msg("auth", "pubkey", "certs", []string{string(cert.Raw)}, "id", id),
		"remote", msg("auth", "pubkey", "cacerts", []string{string(e.ca.cert.Raw)}, "id", ellaName),
		"children", msg("net", msg(
			"local_ts", []string{"10.45.0.0/16", "2001:db8:45::/48"},
			"remote_ts", []string{innerIPv4 + "/32", innerIPv6 + "/128"},
			"esp_proposals", []string{cmp.Or(e.segwESP, "aes128gcm16-ecp256")},
		)),
	)

	resp, err := e.segw.Call(t.Context(), "load-conn", msg("ella", conn))
	if err != nil {
		t.Fatal(err)
	}

	if err := resp.Err(); err != nil {
		t.Fatal(err)
	}

	_ = terminate(t.Context(), e.segw, "ella")
}

func (e *integration) startElla() {
	t := e.t

	logFile, err := os.OpenFile("/tmp/ella-charon.log", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}

	conf, err := WriteCharonConfig(ellaSocket)
	if err != nil {
		t.Fatal(err)
	}

	e.ella, e.ellaLog = exec.CommandContext(context.Background(), charonPath), logFile

	e.ella.Env = append(os.Environ(), "STRONGSWAN_CONF="+conf)
	e.ella.Stdout, e.ella.Stderr = logFile, logFile

	if err := e.ella.Start(); err != nil {
		t.Fatal(err)
	}

	_ = waitSocket(t, ellaSocket).Close()

	t.Cleanup(func() {
		e.stopElla()

		if t.Failed() {
			out, _ := os.ReadFile("/tmp/ella-charon.log")
			t.Logf("Ella charon:\n%s", out)
		}
	})
}

func (e *integration) stopElla() {
	if e.ella == nil {
		return
	}

	_ = e.ella.Process.Signal(syscall.SIGTERM)
	_ = e.ella.Wait()
	_ = e.ellaLog.Close()
	e.ella = nil
}

func (e *integration) dialElla(t *testing.T) client {
	t.Helper()

	c, err := dialSocket(ellaSocket, false)(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = c.Close() })

	return c
}

type testWriter struct {
	t     *testing.T
	lines *lockedBuffer
}

func (w testWriter) Write(p []byte) (int, error) {
	_, _ = w.lines.Write(p)
	w.t.Log(strings.TrimRight(string(p), "\n"))

	return len(p), nil
}

func (e *integration) startManager() {
	t := e.t

	e.m = New(Config{
		Socket: ellaSocket,
		Operators: func(context.Context) ([]db.Operator, error) {
			e.mu.Lock()
			defer e.mu.Unlock()

			op := e.op
			if op.IPsec != nil {
				p := *op.IPsec
				op.IPsec = &p
			}

			c := e.cert
			op.Certificate = &c

			return []db.Operator{op}, nil
		},
		Logger:  slog.New(slog.NewTextHandler(testWriter{t: t, lines: e.logLines}, &slog.HandlerOptions{Level: slog.LevelDebug})),
		resolve: resolver(map[string][]string{segwName: {deadAddr, segwAddr}}),
	})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})

	go func() {
		defer close(done)

		e.m.Run(ctx)
	}()

	t.Cleanup(func() {
		cancel()
		<-done
	})
}

func (e *integration) update(f func()) {
	e.mu.Lock()
	f()
	e.mu.Unlock()

	_ = e.m.Reconcile(context.Background())
}

func (e *integration) reset(t *testing.T) {
	t.Helper()

	waitUntil(t, upTimeout, func() bool {
		err := e.m.Reset(t.Context(), 1)
		return err == nil || !errors.Is(err, ErrUnavailable)
	})
}

func (e *integration) waitState(t *testing.T, want State) Status {
	t.Helper()

	return e.waitStateFor(t, want, upTimeout)
}

func (e *integration) waitStateFor(t *testing.T, want State, timeout time.Duration) Status {
	t.Helper()

	var s Status

	waitUntil(t, timeout, func() bool {
		s, _ = e.m.Status(1)
		return s.State == want
	})

	return s
}

func (e *integration) waitDown(t *testing.T) Status {
	t.Helper()

	var s Status

	waitUntil(t, upTimeout, func() bool {
		s, _ = e.m.Status(1)
		return s.State == StateDown && s.Error != ""
	})

	return s
}

func waitUntil(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()

	deadline := time.Now().Add(timeout)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out after %s", timeout)
		}

		time.Sleep(200 * time.Millisecond)
	}
}

func (e *integration) ikeID(t *testing.T) string {
	t.Helper()

	msgs, err := e.dialElla(t).Stream(t.Context(), "list-sas", "list-sa", nil)
	if err != nil {
		t.Fatal(err)
	}

	for _, m := range msgs {
		if sa, ok := m.Get(connName(1)).(*vici.Message); ok {
			if state, _ := sa.Get("state").(string); state == "ESTABLISHED" {
				id, _ := sa.Get("uniqueid").(string)
				return id
			}
		}
	}

	return ""
}

func (e *integration) ikeKE(t *testing.T) string {
	t.Helper()

	msgs, err := e.dialElla(t).Stream(t.Context(), "list-sas", "list-sa", nil)
	if err != nil {
		t.Fatal(err)
	}

	for _, m := range msgs {
		if sa, ok := m.Get(connName(1)).(*vici.Message); ok {
			dh, _ := sa.Get("dh-group").(string)
			ake, _ := sa.Get("ake1").(string)

			return dh + "/" + ake
		}
	}

	return ""
}

func (e *integration) childKE(t *testing.T) string {
	t.Helper()

	var ke string

	msgs, err := e.dialElla(t).Stream(t.Context(), "list-sas", "list-sa", nil)
	if err != nil {
		t.Fatal(err)
	}

	for _, m := range msgs {
		sa, ok := m.Get(connName(1)).(*vici.Message)
		if !ok {
			continue
		}

		children, _ := sa.Get("child-sas").(*vici.Message)
		if children == nil {
			continue
		}

		for _, k := range children.Keys() {
			c, _ := children.Get(k).(*vici.Message)
			if c == nil {
				continue
			}

			if state, _ := c.Get("state").(string); state != "INSTALLED" {
				continue
			}

			dh, _ := c.Get("dh-group").(string)
			ake, _ := c.Get("ake1").(string)

			if ake == "" {
				return ""
			}

			ke = dh + "/" + ake
		}
	}

	return ke
}

func (e *integration) sctp(t *testing.T, core, inner string) {
	t.Helper()

	type result struct {
		ln  *sctp.Listener
		err error
	}

	ch := make(chan result, 1)

	go func() {
		runtime.LockOSThread()

		ns, err := netns.GetFromName(segwNetns)
		if err == nil {
			err = netns.Set(ns)
			_ = ns.Close()
		}

		if err != nil {
			ch <- result{err: err}
			return
		}

		var lc sctp.ListenConfig

		ln, err := lc.Listen(context.Background(), &sctp.SCTPAddr{
			IPAddrs: []net.IPAddr{{IP: net.ParseIP(core)}}, Port: coreSCTPort,
		})
		ch <- result{ln: ln, err: err}
	}()

	r := <-ch
	if r.err != nil {
		t.Fatal(r.err)
	}

	defer func() { _ = r.ln.Close() }()

	accepted := make(chan string, 1)

	go func() {
		conn, err := r.ln.Accept()
		if err != nil {
			accepted <- err.Error()
			return
		}

		defer func() { _ = conn.Close() }()

		accepted <- conn.RemoteAddr().String()
	}()

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	conn, err := sctp.Dial(ctx, "sctp", nil, &sctp.SCTPAddr{IPAddrs: []net.IPAddr{{IP: net.ParseIP(core)}}, Port: coreSCTPort},
		sctp.InitMsg{NumOstreams: 2, MaxInstreams: 2})
	if err != nil {
		t.Fatalf("SCTP to %s: %v", core, err)
	}

	defer func() { _ = conn.Close() }()

	select {
	case remote := <-accepted:
		if !strings.Contains(remote, inner) {
			t.Fatalf("the core saw the association from %s, want %s", remote, inner)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the core accepted no association")
	}
}
