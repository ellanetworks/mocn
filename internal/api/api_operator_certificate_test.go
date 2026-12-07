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

func createCertificateOperator(t *testing.T, a *testAPI, ca testCA, name string) {
	t.Helper()

	if code, _, msg := a.do(t, http.MethodPost, "/api/v1/operators", ipsecOperator(t, name, "01", "10.45.0.1", map[string]any{
		"segw": map[string]string{"address": "203.0.113.1", "id": "segw.operator-a.example"}, "auth": "certificate",
		"operator_ca": pki.EncodeChain([]*x509.Certificate{ca.cert}), "local_id": "mocn.neutralhost.example",
		"inner_addresses": []string{"192.0.2.10"}, "operator_networks": []string{"10.45.0.0/16"},
	})); code != http.StatusCreated {
		t.Fatalf("create %s = %d %q", name, code, msg)
	}
}

const certURL = "/api/v1/operators/A/ipsec/certificate"

const csrURL = "/api/v1/operators/A/ipsec/csr"

func TestImportIPsecCertificate(t *testing.T) {
	t.Parallel()

	a := newTestAPI(t)
	ca := newTestCA(t)
	createCertificateOperator(t, a, ca, "A")

	if code, _, msg := a.do(t, http.MethodGet, certURL, ""); code != http.StatusNotFound || msg != "No certificate" {
		t.Fatalf("get before install = %d %q", code, msg)
	}

	key := newECKey(t)
	leaf := ca.issue(t, key.Public(), "mocn.neutralhost.example")
	chain := pki.EncodeChain([]*x509.Certificate{leaf, ca.cert})

	code, result, msg := a.do(t, http.MethodPut, certURL,
		jsonBody(t, map[string]any{"certificate_chain": chain, "private_key": keyPEM(t, key)}))
	if code != http.StatusOK {
		t.Fatalf("import = %d %q", code, msg)
	}

	notAfter := leaf.NotAfter.UTC()
	want := api.IPsecCertificate{
		Origin: "imported", Subject: "CN=mocn.neutralhost.example", SANs: []string{"mocn.neutralhost.example"},
		NotAfter: notAfter, Warnings: []string{}, Chain: chain,
	}

	if got := decode[api.IPsecCertificate](t, result); !reflect.DeepEqual(got, want) {
		t.Fatalf("imported = %+v, want %+v", got, want)
	}

	if strings.Contains(string(result), "PRIVATE KEY") {
		t.Fatal("the response holds the private key")
	}

	code, result, _ = a.do(t, http.MethodGet, certURL, "")
	if got := decode[api.IPsecCertificate](t, result); code != http.StatusOK || !reflect.DeepEqual(got, want) {
		t.Fatalf("get = %d %+v", code, got)
	}

	if got := a.auditEvents(t, "install_operator_ipsec_certificate"); len(got) != 1 ||
		!strings.HasPrefix(got[0], testAdmin+": Operator A IPsec certificate imported: CN=mocn.neutralhost.example, expires ") ||
		strings.Contains(got[0], "PRIVATE") {
		t.Fatalf("audit = %q", got)
	}

	other := pki.EncodeChain([]*x509.Certificate{ca.issue(t, newECKey(t).Public(), "mocn.neutralhost.example")})
	if code, _, msg := a.do(t, http.MethodPut, certURL, jsonBody(t, map[string]any{"certificate_chain": other})); code != http.StatusBadRequest ||
		msg != "The certificate does not match the pending CSR or the installed certificate" {
		t.Fatalf("mismatch = %d %q", code, msg)
	}

	wrongName := newECKey(t)
	if code, _, msg := a.do(t, http.MethodPut, certURL, jsonBody(t, map[string]any{
		"certificate_chain": pki.EncodeChain([]*x509.Certificate{ca.issue(t, wrongName.Public(), "other.example")}),
		"private_key":       keyPEM(t, wrongName),
	})); code != http.StatusBadRequest ||
		msg != "ipsec.local_id: the certificate carries no mocn.neutralhost.example in its subject alternative names or subject" {
		t.Fatalf("local_id = %d %q", code, msg)
	}

	if code, _, msg := a.do(t, http.MethodDelete, "/api/v1/operators/A", ""); code != http.StatusOK {
		t.Fatalf("delete operator = %d %q", code, msg)
	}

	if code, _, msg := a.do(t, http.MethodGet, certURL, ""); code != http.StatusNotFound || msg != "Operator not found" {
		t.Fatalf("get after delete = %d %q", code, msg)
	}
}

func TestGenerateIPsecCertificate(t *testing.T) {
	t.Parallel()

	a := newTestAPI(t)
	ca := newTestCA(t)
	createCertificateOperator(t, a, ca, "A")

	if code, _, msg := a.do(t, http.MethodPut, certURL, jsonBody(t, map[string]any{
		"certificate_chain": pki.EncodeChain([]*x509.Certificate{ca.issue(t, newECKey(t).Public(), "mocn.neutralhost.example")}),
	})); code != http.StatusBadRequest || msg != "Give private_key, or generate a CSR first" {
		t.Fatalf("no key = %d %q", code, msg)
	}

	if code, _, msg := a.do(t, http.MethodGet, csrURL, ""); code != http.StatusNotFound || msg != "No pending CSR" {
		t.Fatalf("get csr = %d %q", code, msg)
	}

	code, result, msg := a.do(t, http.MethodPost, csrURL,
		`{"subject": "CN=mocn.neutralhost.example,O=Neutral Host", "sans": ["mocn.neutralhost.example", "192.0.2.10"]}`)
	if code != http.StatusCreated {
		t.Fatalf("generate = %d %q", code, msg)
	}

	pending := decode[api.IPsecCSR](t, result)
	if pending.Subject != "CN=mocn.neutralhost.example,O=Neutral Host" ||
		!reflect.DeepEqual(pending.SANs, []string{"mocn.neutralhost.example", "192.0.2.10"}) || pending.CSR == "" {
		t.Fatalf("generated = %+v", pending)
	}

	code, result, _ = a.do(t, http.MethodGet, csrURL, "")
	if got := decode[api.IPsecCSR](t, result); code != http.StatusOK || !reflect.DeepEqual(got, pending) {
		t.Fatalf("get csr = %d %+v", code, got)
	}

	_, result, _ = a.do(t, http.MethodGet, "/api/v1/operators/A", "")
	if got := decode[api.Operator](t, result).IPsec; got.Certificate != nil || got.CSR == nil ||
		got.CSR.Subject != pending.Subject || got.CSR.CSR != "" {
		t.Fatalf("operator = %+v", got)
	}

	csr, err := pki.ParseCSR(pending.CSR)
	if err != nil {
		t.Fatal(err)
	}

	signed := pki.EncodeChain([]*x509.Certificate{ca.issue(t, csr.PublicKey, "mocn.neutralhost.example"), ca.cert})

	code, result, msg = a.do(t, http.MethodPut, certURL, jsonBody(t, map[string]string{"certificate_chain": signed}))
	if got := decode[api.IPsecCertificate](t, result); code != http.StatusOK || got.Origin != "generated" || got.Chain != signed {
		t.Fatalf("promote = %d %q %+v", code, msg, got)
	}

	if code, _, _ := a.do(t, http.MethodGet, csrURL, ""); code != http.StatusNotFound {
		t.Fatalf("the CSR survived its promotion: %d", code)
	}

	reissued := pki.EncodeChain([]*x509.Certificate{ca.issue(t, csr.PublicKey, "mocn.neutralhost.example", "mocn2.example"), ca.cert})

	code, result, msg = a.do(t, http.MethodPut, certURL, jsonBody(t, map[string]string{"certificate_chain": reissued}))
	if got := decode[api.IPsecCertificate](t, result); code != http.StatusOK || got.Origin != "generated" || got.Chain != reissued {
		t.Fatalf("reissue = %d %q %+v", code, msg, got)
	}

	if got := a.auditEvents(t, "install_operator_ipsec_certificate"); len(got) != 2 ||
		!strings.HasPrefix(got[0], testAdmin+": Operator A IPsec certificate signed: ") {
		t.Fatalf("audit = %q", got)
	}

	if code, _, _ := a.do(t, http.MethodPost, csrURL, `{"subject": "CN=mocn.neutralhost.example,O=Neutral Host", "sans": ["mocn.neutralhost.example"]}`); code != http.StatusCreated {
		t.Fatalf("renewal CSR = %d", code)
	}

	_, result, _ = a.do(t, http.MethodGet, "/api/v1/operators/A", "")
	if got := decode[api.Operator](t, result).IPsec; got.Certificate == nil || got.CSR == nil {
		t.Fatalf("both slots = %+v", got)
	}

	if code, result, _ := a.do(t, http.MethodDelete, csrURL, ""); code != http.StatusOK || !strings.Contains(string(result), "CSR deleted") {
		t.Fatalf("delete csr = %d %s", code, result)
	}

	if code, _, msg := a.do(t, http.MethodDelete, csrURL, ""); code != http.StatusNotFound || msg != "No pending CSR" {
		t.Fatalf("delete again = %d %q", code, msg)
	}

	if code, _, _ := a.do(t, http.MethodGet, certURL, ""); code != http.StatusOK {
		t.Fatalf("deleting the CSR removed the certificate: %d", code)
	}

	if got := a.auditEvents(t, "create_operator_ipsec_csr"); len(got) != 2 || got[0] != testAdmin+": Operator A IPsec CSR generated for CN=mocn.neutralhost.example,O=Neutral Host" {
		t.Fatalf("csr audit = %q", got)
	}

	if got := a.auditEvents(t, "delete_operator_ipsec_csr"); len(got) != 1 || got[0] != testAdmin+": Operator A IPsec CSR deleted" {
		t.Fatalf("delete audit = %q", got)
	}
}

func TestIPsecCertificateErrors(t *testing.T) {
	t.Parallel()

	a := newTestAPI(t)
	ca := newTestCA(t)
	createCertificateOperator(t, a, ca, "A")
	key := newECKey(t)
	chain := pki.EncodeChain([]*x509.Certificate{ca.issue(t, key.Public(), "mocn.neutralhost.example")})

	for name, tc := range map[string]struct {
		method, url string
		body        map[string]any
		code        int
		want        string
	}{
		"unknown operator": {http.MethodPut, "/api/v1/operators/B/ipsec/certificate", map[string]any{"certificate_chain": chain}, http.StatusNotFound, "Operator not found"},
		"no chain":         {http.MethodPut, certURL, map[string]any{"private_key": keyPEM(t, key)}, http.StatusBadRequest, "The certificate chain holds no certificate"},
		"bad key":          {http.MethodPut, certURL, map[string]any{"certificate_chain": chain, "private_key": "x"}, http.StatusBadRequest, "The private key must be a single PEM block"},
		"key mismatch":     {http.MethodPut, certURL, map[string]any{"certificate_chain": chain, "private_key": keyPEM(t, newECKey(t))}, http.StatusBadRequest, "The certificate does not match the private key"},
		"no sans":          {http.MethodPost, csrURL, map[string]any{"subject": "CN=a,O=b"}, http.StatusBadRequest, "Sans needs at least one DNS name or IP address"},
		"no O":             {http.MethodPost, csrURL, map[string]any{"subject": "CN=a", "sans": []string{"a.example"}}, http.StatusBadRequest, "Subject needs CN, and O or DC"},
		"too many sans":    {http.MethodPost, csrURL, map[string]any{"subject": "CN=a,O=b", "sans": strings.Split(strings.Repeat("a.example,", 17)[:169], ",")}, http.StatusBadRequest, "Sans must have at most 16 entries"},
	} {
		if code, _, msg := a.do(t, tc.method, tc.url, jsonBody(t, tc.body)); code != tc.code || msg != tc.want {
			t.Errorf("%s = %d %q, want %d %q", name, code, msg, tc.code, tc.want)
		}
	}
}
