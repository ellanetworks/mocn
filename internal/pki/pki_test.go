package pki_test

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ellanetworks/mocn/internal/pki"
)

var now = time.Date(2026, 9, 29, 10, 0, 0, 0, time.UTC)

type issued struct {
	cert *x509.Certificate
	key  crypto.Signer
}

func newKey(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()

	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	return k
}

func issue(t *testing.T, tmpl *x509.Certificate, key crypto.Signer, parent *issued) issued {
	t.Helper()

	if tmpl.SerialNumber == nil {
		tmpl.SerialNumber = big.NewInt(1)
	}

	if tmpl.NotBefore.IsZero() {
		tmpl.NotBefore = now.Add(-time.Hour)
	}

	if tmpl.NotAfter.IsZero() {
		tmpl.NotAfter = now.AddDate(1, 0, 0)
	}

	signerCert, signerKey := tmpl, key
	if parent != nil {
		signerCert, signerKey = parent.cert, parent.key
	}

	der, err := x509.CreateCertificate(rand.Reader, tmpl, signerCert, key.Public(), signerKey)
	if err != nil {
		t.Fatal(err)
	}

	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}

	return issued{cert: cert, key: key}
}

func newCA(t *testing.T) issued {
	t.Helper()

	return issue(t, &x509.Certificate{
		Subject: pkix.Name{CommonName: "Operator SEG CA", Organization: []string{"Operator"}}, IsCA: true,
		BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
	}, newKey(t), nil)
}

func segTemplate() *x509.Certificate {
	return &x509.Certificate{
		SerialNumber:          big.NewInt(2),
		Subject:               pkix.Name{CommonName: "mocn.neutralhost.example", Organization: []string{"Neutral Host"}},
		DNSNames:              []string{"mocn.neutralhost.example"},
		IPAddresses:           []net.IP{net.ParseIP("192.0.2.10")},
		KeyUsage:              x509.KeyUsageDigitalSignature,
		CRLDistributionPoints: []string{"http://crl.operator.example/seg.crl"},
	}
}

func pemChain(certs ...*x509.Certificate) string {
	return pki.EncodeChain(certs)
}

func pemKey(t *testing.T, key any) string {
	t.Helper()

	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}

	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
}

func TestParseChain(t *testing.T) {
	t.Parallel()

	ca := newCA(t)
	leaf := issue(t, segTemplate(), newKey(t), &ca)

	chain, err := pki.ParseChain("\n" + pemChain(leaf.cert, ca.cert) + "\n")
	if err != nil || len(chain) != 2 || !chain[0].Equal(leaf.cert) {
		t.Fatalf("ParseChain = %d certificates, %v", len(chain), err)
	}

	for name, text := range map[string]string{
		"empty":      "",
		"not PEM":    "hello",
		"trailing":   pemChain(leaf.cert) + "garbage",
		"a key":      pemKey(t, leaf.key),
		"bad DER":    string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte{1, 2, 3}})),
		"too long":   strings.Repeat(pemChain(ca.cert), 9),
		"no newline": strings.TrimSpace(pemChain(leaf.cert)) + "x",
	} {
		if _, err := pki.ParseChain(text); !errors.Is(err, pki.ErrInvalid) {
			t.Errorf("ParseChain(%s) = %v, want ErrInvalid", name, err)
		}
	}
}

func TestParsePrivateKey(t *testing.T) {
	t.Parallel()

	ec := newKey(t)

	ecDER, err := x509.MarshalECPrivateKey(ec)
	if err != nil {
		t.Fatal(err)
	}

	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}

	for name, text := range map[string]string{
		"PKCS#8": pemKey(t, ec),
		"SEC 1":  string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: ecDER})),
		"PKCS#1": string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(rsaKey)})),
	} {
		signer, der, err := pki.ParsePrivateKey(text)
		if err != nil {
			t.Fatalf("ParsePrivateKey(%s) = %v", name, err)
		}

		pub, err := pki.PublicKey(der)
		if err != nil || !reflect.DeepEqual(pub, signer.Public()) {
			t.Fatalf("PublicKey(%s) = %v", name, err)
		}
	}

	weak, err := ecdsa.GenerateKey(elliptic.P224(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	p521, err := ecdsa.GenerateKey(elliptic.P521(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	_, ed, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	for name, text := range map[string]string{
		"P-224":     pemKey(t, weak),
		"P-521":     pemKey(t, p521),
		"Ed25519":   pemKey(t, ed),
		"encrypted": string(pem.EncodeToMemory(&pem.Block{Type: "ENCRYPTED PRIVATE KEY", Bytes: []byte{1}})),
		"two keys":  pemKey(t, ec) + pemKey(t, ec),
		"not a key": "key",
	} {
		if _, _, err := pki.ParsePrivateKey(text); !errors.Is(err, pki.ErrInvalid) {
			t.Errorf("ParsePrivateKey(%s) = %v, want ErrInvalid", name, err)
		}
	}
}

func TestCheck(t *testing.T) {
	t.Parallel()

	ca := newCA(t)
	other := newCA(t)
	key := newKey(t)
	leaf := issue(t, segTemplate(), key, &ca)

	if err := pki.Check([]*x509.Certificate{leaf.cert, ca.cert}, key.Public(), now); err != nil {
		t.Fatalf("Check = %v", err)
	}

	if err := pki.Check([]*x509.Certificate{leaf.cert}, key.Public(), now); err != nil {
		t.Fatalf("Check without the CA = %v", err)
	}

	expired := segTemplate()
	expired.NotBefore, expired.NotAfter = now.AddDate(-2, 0, 0), now.AddDate(0, 0, -1)

	future := segTemplate()
	future.NotBefore = now.Add(time.Hour)

	sha1 := segTemplate()
	sha1.SignatureAlgorithm = x509.ECDSAWithSHA1

	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}

	rsaCA := issue(t, &x509.Certificate{
		Subject: pkix.Name{CommonName: "RSA CA"}, IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageCertSign,
	}, rsaKey, nil)

	nonRepudiation := segTemplate()
	nonRepudiation.KeyUsage = x509.KeyUsageContentCommitment

	if err := pki.Check([]*x509.Certificate{issue(t, nonRepudiation, key, &ca).cert}, key.Public(), now); err != nil {
		t.Fatalf("Check with nonRepudiation = %v", err)
	}

	noKeyUsage := segTemplate()
	noKeyUsage.KeyUsage = 0

	encipherment := segTemplate()
	encipherment.KeyUsage = x509.KeyUsageKeyEncipherment

	noSAN := segTemplate()
	noSAN.DNSNames, noSAN.IPAddresses = nil, nil

	noCRL := segTemplate()
	noCRL.CRLDistributionPoints = nil

	sha512 := segTemplate()
	sha512.SignatureAlgorithm = x509.ECDSAWithSHA512

	p521, err := ecdsa.GenerateKey(elliptic.P521(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	edPub, edKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	for name, tc := range map[string]struct {
		chain []*x509.Certificate
		key   crypto.PublicKey
		want  string
	}{
		"another key":     {[]*x509.Certificate{leaf.cert}, newKey(t).Public(), "does not match the private key"},
		"expired":         {[]*x509.Certificate{issue(t, expired, key, &ca).cert}, key.Public(), "expired on"},
		"not yet valid":   {[]*x509.Certificate{issue(t, future, key, &ca).cert}, key.Public(), "is not valid before"},
		"SHA-1":           {[]*x509.Certificate{issue(t, sha1, key, &ca).cert}, key.Public(), "is signed with ECDSA-SHA1"},
		"wrong CA":        {[]*x509.Certificate{leaf.cert, other.cert}, key.Public(), "is not signed by certificate 2"},
		"reversed":        {[]*x509.Certificate{ca.cert, leaf.cert}, ca.key.Public(), "is not signed by certificate 2"},
		"RSA CA, SHA-1":   {[]*x509.Certificate{issue(t, &x509.Certificate{SignatureAlgorithm: x509.SHA1WithRSA}, key, &rsaCA).cert}, key.Public(), "is signed with SHA1-RSA"},
		"no key usage":    {[]*x509.Certificate{issue(t, noKeyUsage, key, &ca).cert}, key.Public(), "key usage must be critical"},
		"encipherment":    {[]*x509.Certificate{issue(t, encipherment, key, &ca).cert}, key.Public(), "key usage must be critical"},
		"no SAN":          {[]*x509.Certificate{issue(t, noSAN, key, &ca).cert}, key.Public(), "no subjectAltName"},
		"no CRL":          {[]*x509.Certificate{issue(t, noCRL, key, &ca).cert}, key.Public(), "no CRL distribution point"},
		"SHA-512":         {[]*x509.Certificate{issue(t, sha512, key, &ca).cert}, key.Public(), "is signed with ECDSA-SHA512"},
		"P-521":           {[]*x509.Certificate{issue(t, segTemplate(), p521, &ca).cert}, p521.Public(), "P-521 elliptic curve key"},
		"Ed25519":         {[]*x509.Certificate{issue(t, segTemplate(), edKey, &ca).cert}, edPub, "RSA or ECDSA is needed"},
		"RSA CA, expired": {[]*x509.Certificate{leaf.cert, issue(t, &x509.Certificate{NotAfter: now.Add(-time.Minute), NotBefore: now.AddDate(-1, 0, 0), IsCA: true, BasicConstraintsValid: true}, ca.key, nil).cert}, key.Public(), "certificate 2 of the chain"},
	} {
		err := pki.Check(tc.chain, tc.key, now)
		if !errors.Is(err, pki.ErrInvalid) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("Check(%s) = %v, want %q", name, err, tc.want)
		}
	}
}

func TestWarnings(t *testing.T) {
	t.Parallel()

	ca := newCA(t)

	if got := pki.Warnings(issue(t, segTemplate(), newKey(t), &ca).cert); len(got) != 0 {
		t.Fatalf("Warnings of a SEG certificate = %q", got)
	}

	bare := issue(t, &x509.Certificate{Subject: pkix.Name{CommonName: "bare"}}, newKey(t), &ca)
	if got := pki.Warnings(bare.cert); len(got) != 1 {
		t.Fatalf("Warnings of a bare certificate = %q, want 1", got)
	}

	nonRepudiation := segTemplate()
	nonRepudiation.KeyUsage = x509.KeyUsageContentCommitment

	if got := pki.Warnings(issue(t, nonRepudiation, newKey(t), &ca).cert); len(got) != 0 {
		t.Fatalf("Warnings with nonRepudiation = %q", got)
	}

	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		notAfter time.Time
		want     int
	}{
		{time.Date(2030, 12, 31, 0, 0, 0, 0, time.UTC), 0},
		{time.Date(2031, 1, 1, 0, 0, 0, 0, time.UTC), 1},
	} {
		tmpl := segTemplate()
		tmpl.NotAfter = tc.notAfter

		if got := pki.Warnings(issue(t, tmpl, rsaKey, &ca).cert); len(got) != tc.want {
			t.Errorf("Warnings of RSA-2048 until %s = %q, want %d", tc.notAfter, got, tc.want)
		}
	}
}

func TestGenerate(t *testing.T) {
	t.Parallel()

	key, text, err := pki.Generate("CN=mocn.neutralhost.example, O=Neutral Host\\, Inc., C=GB",
		[]string{"MOCN.neutralhost.example.", "192.0.2.10", "2001:db8::a", "192.0.2.10"})
	if err != nil {
		t.Fatal(err)
	}

	csr, err := pki.ParseCSR(text)
	if err != nil {
		t.Fatal(err)
	}

	if err := csr.CheckSignature(); err != nil {
		t.Fatal(err)
	}

	pub, err := pki.PublicKey(key)
	if err != nil || !reflect.DeepEqual(pub, csr.PublicKey) {
		t.Fatalf("the key does not match the CSR: %v", err)
	}

	if ec, ok := pub.(*ecdsa.PublicKey); !ok || ec.Curve != elliptic.P256() {
		t.Fatalf("key = %T, want ECDSA P-256", pub)
	}

	if got, want := csr.Subject.String(), "CN=mocn.neutralhost.example,O=Neutral Host\\, Inc.,C=GB"; got != want {
		t.Errorf("subject = %q, want %q", got, want)
	}

	info, err := pki.CSRInfo(text)
	if want := []string{"mocn.neutralhost.example", "192.0.2.10", "2001:db8::a"}; err != nil ||
		!reflect.DeepEqual(info.SANs, want) || info.NotAfter != nil {
		t.Errorf("CSRInfo = %+v %v, want SANs %q", info, err, want)
	}

	var keyUsage bool

	for _, ext := range csr.Extensions {
		if ext.Id.String() == "2.5.29.15" {
			keyUsage = ext.Critical
		}
	}

	if !keyUsage {
		t.Error("the CSR does not request a critical key usage")
	}

	for _, tc := range []struct {
		subject string
		sans    []string
	}{
		{"", []string{"a.example"}},
		{"CN=a", nil},
		{"CN=a", []string{"a.example"}},
		{"O=a", []string{"a.example"}},
		{"CN=a", []string{"not a name!"}},
		{"CN=a", []string{"fe80::1%eth0"}},
		{"CN", []string{"a.example"}},
		{"EMAIL=a", []string{"a.example"}},
		{"CN=a,C=Great Britain", []string{"a.example"}},
		{"CN=", []string{"a.example"}},
		{"CN=a\\", []string{"a.example"}},
	} {
		if _, _, err := pki.Generate(tc.subject, tc.sans); !errors.Is(err, pki.ErrInvalid) {
			t.Errorf("Generate(%q, %q) = %v, want ErrInvalid", tc.subject, tc.sans, err)
		}
	}
}

type atvSET []struct {
	Type  asn1.ObjectIdentifier
	Value asn1.RawValue
}

func TestSubjectEncoding(t *testing.T) {
	t.Parallel()

	der, err := pki.SubjectDER("CN=caf\\C3\\A9\\2C bar,O=Neutral Host,DC=example,C=GB")
	if err != nil {
		t.Fatal(err)
	}

	var seq pkix.RDNSequence
	if _, err := asn1.Unmarshal(der, &seq); err != nil {
		t.Fatal(err)
	}

	var raw []atvSET

	if _, err := asn1.Unmarshal(der, &raw); err != nil {
		t.Fatal(err)
	}

	tags := make([]int, 0, len(raw))
	for _, rdn := range raw {
		tags = append(tags, rdn[0].Value.Tag)
	}

	if want := []int{asn1.TagPrintableString, asn1.TagIA5String, asn1.TagUTF8String, asn1.TagUTF8String}; !reflect.DeepEqual(tags, want) {
		t.Errorf("tags = %v, want %v", tags, want)
	}

	if got := seq[3][0].Value; got != "café, bar" {
		t.Errorf("CN = %q", got)
	}

	if !pki.SameSubject("CN=café\\, bar, O=Neutral Host, DC=example, C=GB", der) || pki.SameSubject("CN=other,O=Neutral Host,DC=example,C=GB", der) {
		t.Error("SameSubject")
	}

	for _, bad := range []string{"CN=a+O=b", "DC=a.b", "CN=\\FF"} {
		if _, err := pki.SubjectDER(bad); !errors.Is(err, pki.ErrInvalid) {
			t.Errorf("SubjectDER(%q) = %v, want ErrInvalid", bad, err)
		}
	}
}

func TestCheckSignerStrength(t *testing.T) {
	t.Parallel()

	ca := newCA(t)

	strong, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	leaf := issue(t, segTemplate(), strong, &ca)

	err = pki.Check([]*x509.Certificate{leaf.cert, ca.cert}, strong.Public(), now)
	if !errors.Is(err, pki.ErrInvalid) || !strings.Contains(err.Error(), "weaker key") {
		t.Fatalf("Check = %v", err)
	}
}

func TestCheckTrust(t *testing.T) {
	t.Parallel()

	ca := newCA(t)
	key := newKey(t)
	leaf := issue(t, segTemplate(), key, &ca)
	self := issue(t, segTemplate(), key, nil)
	expired := issue(t, &x509.Certificate{
		Subject: pkix.Name{CommonName: "old CA"}, IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
		NotBefore: now.AddDate(-2, 0, 0), NotAfter: now.AddDate(0, 0, -1),
	}, newKey(t), nil)
	noCertSign := issue(t, &x509.Certificate{
		Subject: pkix.Name{CommonName: "CA"}, IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCRLSign,
	}, newKey(t), nil)

	if err := pki.CheckTrust([]*x509.Certificate{ca.cert, self.cert}, now); err != nil {
		t.Fatalf("CheckTrust = %v", err)
	}

	sha512CA := issue(t, &x509.Certificate{
		Subject: pkix.Name{CommonName: "CA"}, IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
		SignatureAlgorithm: x509.ECDSAWithSHA512,
	}, newKey(t), nil)

	_, edKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	edSelf := issue(t, segTemplate(), edKey, nil)

	for name, c := range map[string]*x509.Certificate{
		"issued leaf": leaf.cert, "expired": expired.cert, "no keyCertSign": noCertSign.cert, "SHA-512": sha512CA.cert,
		"Ed25519": edSelf.cert,
	} {
		if err := pki.CheckTrust([]*x509.Certificate{c}, now); !errors.Is(err, pki.ErrInvalid) {
			t.Errorf("CheckTrust(%s) = %v, want ErrInvalid", name, err)
		}
	}
}

func TestWarningsExtendedKeyUsage(t *testing.T) {
	t.Parallel()

	ca := newCA(t)

	server := segTemplate()
	server.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}

	ike := segTemplate()
	ike.UnknownExtKeyUsage = []asn1.ObjectIdentifier{{1, 3, 6, 1, 5, 5, 7, 3, 17}}

	if got := pki.Warnings(issue(t, server, newKey(t), &ca).cert); len(got) != 1 || !strings.Contains(got[0], "ipsecIKE") {
		t.Errorf("Warnings with serverAuth = %q", got)
	}

	if got := pki.Warnings(issue(t, ike, newKey(t), &ca).cert); len(got) != 0 {
		t.Errorf("Warnings with ipsecIKE = %q", got)
	}
}
