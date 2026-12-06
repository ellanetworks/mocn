package api_test

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ellanetworks/mocn/internal/api"
	"github.com/ellanetworks/mocn/internal/pki"
)

type testCA struct {
	cert *x509.Certificate
	key  crypto.Signer
}

func newTestCA(t *testing.T) testCA {
	t.Helper()

	key := newECKey(t)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Operator SEG CA"},
		NotBefore: testNow.Add(-time.Hour), NotAfter: testNow.AddDate(5, 0, 0),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}

	return testCA{cert: sign(t, tmpl, tmpl, key.Public(), key), key: key}
}

func (ca testCA) issue(t *testing.T, pub crypto.PublicKey, dns ...string) *x509.Certificate {
	t.Helper()

	return sign(t, &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: dns[0]}, DNSNames: dns,
		NotBefore: testNow.Add(-time.Hour), NotAfter: testNow.AddDate(1, 0, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		CRLDistributionPoints: []string{"http://crl.operator.example/seg.crl"},
	}, ca.cert, pub, ca.key)
}

func sign(t *testing.T, tmpl, parent *x509.Certificate, pub crypto.PublicKey, key crypto.Signer) *x509.Certificate {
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

func newECKey(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()

	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	return k
}

func keyPEM(t *testing.T, key crypto.Signer) string {
	t.Helper()

	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}

	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
}

func jsonBody(t *testing.T, v any) string {
	t.Helper()

	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}

	return string(b)
}

func TestImportCertificate(t *testing.T) {
	t.Parallel()

	a := newTestAPI(t)
	ca := newTestCA(t)
	key := newECKey(t)
	leaf := ca.issue(t, key.Public(), "mocn.neutralhost.example")
	chain := pki.EncodeChain([]*x509.Certificate{leaf, ca.cert})

	body := jsonBody(t, map[string]any{"name": "neutral-host", "certificate_chain": chain, "private_key": keyPEM(t, key)})

	code, result, msg := a.do(t, http.MethodPost, "/api/v1/certificates", body)
	if code != http.StatusCreated {
		t.Fatalf("import = %d %q", code, msg)
	}

	notAfter := leaf.NotAfter.UTC()
	want := api.Certificate{
		Name: "neutral-host", Origin: "imported", Subject: "CN=mocn.neutralhost.example",
		SANs: []string{"mocn.neutralhost.example"}, NotAfter: &notAfter, Warnings: []string{}, Operators: []string{}, Chain: chain,
	}

	if got := decode[api.Certificate](t, result); !reflect.DeepEqual(got, want) {
		t.Fatalf("imported = %+v, want %+v", got, want)
	}

	if strings.Contains(string(result), "PRIVATE KEY") {
		t.Fatal("the response holds the private key")
	}

	if code, _, msg := a.do(t, http.MethodPost, "/api/v1/certificates", body); code != http.StatusConflict {
		t.Fatalf("duplicate = %d %q", code, msg)
	}

	code, result, _ = a.do(t, http.MethodGet, "/api/v1/certificates", "")
	list := decode[api.ListCertificatesResponse](t, result)

	want.Chain = ""
	if code != http.StatusOK || list.TotalCount != 1 || !reflect.DeepEqual(list.Items[0], want) {
		t.Fatalf("list = %d %s", code, result)
	}

	if got := a.auditEvents(t, "create_certificate"); len(got) != 1 ||
		!strings.HasPrefix(got[0], testAdmin+": Certificate neutral-host imported: CN=mocn.neutralhost.example, expires ") {
		t.Fatalf("audit = %q", got)
	}

	if code, _, _ := a.do(t, http.MethodDelete, "/api/v1/certificates/neutral-host", ""); code != http.StatusOK {
		t.Fatalf("delete = %d", code)
	}

	if code, _, msg := a.do(t, http.MethodGet, "/api/v1/certificates/neutral-host", ""); code != http.StatusNotFound ||
		msg != "Certificate not found" {
		t.Fatalf("get after delete = %d %q", code, msg)
	}
}

func TestGenerateCertificate(t *testing.T) {
	t.Parallel()

	a := newTestAPI(t)
	ca := newTestCA(t)

	code, result, msg := a.do(t, http.MethodPost, "/api/v1/certificates",
		`{"name": "neutral-host", "subject": "CN=mocn.neutralhost.example,O=Neutral Host", "sans": ["mocn.neutralhost.example", "192.0.2.10"]}`)
	if code != http.StatusCreated {
		t.Fatalf("generate = %d %q", code, msg)
	}

	pending := decode[api.Certificate](t, result)
	if pending.Origin != "generated" || !pending.CSRPending || pending.NotAfter != nil || pending.Chain != "" ||
		pending.Subject != "CN=mocn.neutralhost.example,O=Neutral Host" ||
		!reflect.DeepEqual(pending.SANs, []string{"mocn.neutralhost.example", "192.0.2.10"}) {
		t.Fatalf("generated = %+v", pending)
	}

	csr, err := pki.ParseCSR(pending.CSR)
	if err != nil {
		t.Fatal(err)
	}

	wrong := pki.EncodeChain([]*x509.Certificate{ca.issue(t, newECKey(t).Public(), "other.example")})
	if code, _, msg := a.do(t, http.MethodPut, "/api/v1/certificates/neutral-host/chain",
		jsonBody(t, map[string]string{"certificate_chain": wrong})); code != http.StatusBadRequest ||
		msg != "The certificate does not match the private key" {
		t.Fatalf("upload for another key = %d %q", code, msg)
	}

	signed := pki.EncodeChain([]*x509.Certificate{ca.issue(t, csr.PublicKey, "mocn.neutralhost.example"), ca.cert})

	code, result, msg = a.do(t, http.MethodPut, "/api/v1/certificates/neutral-host/chain",
		jsonBody(t, map[string]string{"certificate_chain": signed}))
	if code != http.StatusOK {
		t.Fatalf("upload = %d %q", code, msg)
	}

	if got := decode[api.Certificate](t, result); got.CSRPending || got.NotAfter == nil || got.Chain != signed ||
		got.CSR != pending.CSR || got.Origin != "generated" {
		t.Fatalf("uploaded = %+v", got)
	}

	if got := a.auditEvents(t, "update_certificate_chain"); len(got) != 1 {
		t.Fatalf("audit = %q", got)
	}

	if code, _, _ := a.do(t, http.MethodPut, "/api/v1/certificates/missing/chain",
		jsonBody(t, map[string]string{"certificate_chain": signed})); code != http.StatusNotFound {
		t.Fatalf("upload to a missing certificate = %d", code)
	}
}

func TestCreateCertificateErrors(t *testing.T) {
	t.Parallel()

	a := newTestAPI(t)
	ca := newTestCA(t)
	key := newECKey(t)
	chain := pki.EncodeChain([]*x509.Certificate{ca.issue(t, key.Public(), "mocn.neutralhost.example")})

	for name, tc := range map[string]struct {
		body map[string]any
		want string
	}{
		"no name":  {map[string]any{"subject": "CN=a", "sans": []string{"a.example"}}, "Name is required"},
		"long":     {map[string]any{"name": strings.Repeat("n", 65), "subject": "CN=a", "sans": []string{"a.example"}}, "Name must be at most 64 characters"},
		"nothing":  {map[string]any{"name": "n"}, "Give certificate_chain and private_key to import, or subject and sans to generate"},
		"both":     {map[string]any{"name": "n", "certificate_chain": chain, "private_key": keyPEM(t, key), "subject": "CN=a"}, "Give certificate_chain and private_key to import, or subject and sans to generate, not both"},
		"no key":   {map[string]any{"name": "n", "certificate_chain": chain}, "The private key must be a single PEM block"},
		"no chain": {map[string]any{"name": "n", "private_key": keyPEM(t, key)}, "The certificate chain holds no certificate"},
		"no sans":  {map[string]any{"name": "n", "subject": "CN=a,O=b"}, "Sans needs at least one DNS name or IP address"},
		"no O":     {map[string]any{"name": "n", "subject": "CN=a", "sans": []string{"a.example"}}, "Subject needs CN, and O or DC"},
		"mismatch": {map[string]any{"name": "n", "certificate_chain": chain, "private_key": keyPEM(t, newECKey(t))}, "The certificate does not match the private key"},
	} {
		if code, _, msg := a.do(t, http.MethodPost, "/api/v1/certificates", jsonBody(t, tc.body)); code != http.StatusBadRequest ||
			msg != tc.want {
			t.Errorf("%s = %d %q, want %q", name, code, msg, tc.want)
		}
	}
}
