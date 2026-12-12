package api_test

import (
	"context"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ellanetworks/mocn/internal/api"
	"github.com/ellanetworks/mocn/internal/db"
	"github.com/ellanetworks/mocn/internal/ipsec"
	"github.com/ellanetworks/mocn/internal/pki"
)

func ipsecOperator(t *testing.T, name, mnc, mme string, ipsec map[string]any) string {
	t.Helper()

	plmn := map[string]string{"mcc": "001", "mnc": mnc}

	return jsonBody(t, map[string]any{
		"name": name, "plmns": []any{plmn},
		"global_enb_id": map[string]any{"plmn": plmn, "enb_id_type": "macro", "enb_id": 1},
		"mmes":          []any{map[string]any{"tnl_addresses": []string{mme}}},
		"ipsec":         ipsec,
	})
}

func pskIPsec(inner string, networks ...string) map[string]any {
	return map[string]any{
		"segw": map[string]string{"address": "203.0.113.1"}, "auth": "psk", "psk": "0123456789abcdef",
		"inner_addresses": []string{inner}, "operator_networks": networks,
	}
}

func segwAt(address string, p map[string]any) map[string]any {
	p["segw"] = map[string]string{"address": address}

	return p
}

func installTestCertificate(t *testing.T, a *testAPI, ca testCA, operator string) *x509.Certificate {
	t.Helper()

	key := newECKey(t)
	leaf := ca.issue(t, key.Public(), "mocn.neutralhost.example")
	chain := pki.EncodeChain([]*x509.Certificate{leaf, ca.cert})

	if code, _, msg := a.do(t, http.MethodPut, "/api/v1/operators/"+url.PathEscape(operator)+"/ipsec/certificate",
		jsonBody(t, map[string]any{"certificate_chain": chain, "private_key": keyPEM(t, key)})); code != http.StatusOK {
		t.Fatalf("install for %s = %d %q", operator, code, msg)
	}

	return leaf
}

func TestOperatorIPsecCertificate(t *testing.T) {
	t.Parallel()

	a := newTestAPI(t)
	ca := newTestCA(t)
	operatorCA := pki.EncodeChain([]*x509.Certificate{ca.cert})

	ipsecA := func(localID string) map[string]any {
		return map[string]any{
			"segw":     map[string]string{"address": " SeGW.Operator-A.example ", "id": "segw.operator-a.example"},
			"local_id": localID, "auth": "certificate", "operator_ca": operatorCA,
			"inner_addresses":   []string{"2001:db8:10::a", "::ffff:192.0.2.10"},
			"operator_networks": []string{"10.45.0.0/16", "2001:db8:45::/48"},
		}
	}

	code, result, msg := a.do(t, http.MethodPost, "/api/v1/operators",
		ipsecOperator(t, "Operator A", "01", "10.45.0.1", ipsecA("MOCN.neutralhost.example")))
	if code != http.StatusCreated {
		t.Fatalf("create = %d %q", code, msg)
	}

	want := &api.IPsec{
		SeGW:    api.SeGW{Address: "segw.operator-a.example", ID: "segw.operator-a.example"},
		LocalID: "mocn.neutralhost.example", Auth: "certificate", OperatorCA: operatorCA,
		InnerAddresses: []string{"192.0.2.10", "2001:db8:10::a"}, OperatorNetworks: []string{"10.45.0.0/16", "2001:db8:45::/48"},
	}

	if got := decode[api.Operator](t, result).IPsec; !reflect.DeepEqual(got, want) {
		t.Fatalf("created = %+v, want %+v", got, want)
	}

	leaf := installTestCertificate(t, a, ca, "Operator A")
	notAfter := leaf.NotAfter.UTC()
	want.Certificate = &api.IPsecCertificate{
		Origin: "imported", Subject: "CN=mocn.neutralhost.example", SANs: []string{"mocn.neutralhost.example"},
		NotAfter: notAfter, Warnings: []string{},
	}

	code, result, _ = a.do(t, http.MethodGet, "/api/v1/operators/Operator%20A", "")
	if got := decode[api.Operator](t, result).IPsec; code != http.StatusOK || !reflect.DeepEqual(got, want) {
		t.Fatalf("GET = %d %+v", code, got)
	}

	with := ipsecA("CN=mocn")
	with["certificate"] = map[string]any{"subject": "ignored"}

	if code, _, msg := a.do(t, http.MethodPut, "/api/v1/operators/Operator%20A",
		ipsecOperator(t, "Operator A", "01", "10.45.0.1", with)); code != http.StatusBadRequest ||
		msg != "ipsec.local_id: the certificate carries no CN=mocn in its subject alternative names or subject" {
		t.Fatalf("local_id mismatch = %d %q", code, msg)
	}

	if got := a.auditEvents(t, "create_operator"); len(got) != 1 ||
		got[0] != testAdmin+": Operator Operator A created, IPsec to segw.operator-a.example turned on, auth certificate" {
		t.Fatalf("audit = %q", got)
	}

	if code, _, msg := a.do(t, http.MethodPut, "/api/v1/operators/Operator%20A",
		ipsecOperator(t, "Operator A", "01", "10.45.0.1", nil)); code != http.StatusOK {
		t.Fatalf("turn off = %d %q", code, msg)
	}

	if got := a.auditEvents(t, "update_operator"); len(got) != 1 ||
		got[0] != testAdmin+": Operator Operator A updated, IPsec turned off" {
		t.Fatalf("audit = %q", got)
	}

	if code, _, _ := a.do(t, http.MethodGet, "/api/v1/operators/Operator%20A/ipsec/certificate", ""); code != http.StatusOK {
		t.Fatalf("the certificate did not survive turning IPsec off: %d", code)
	}
}

func TestOperatorIPsecPSK(t *testing.T) {
	t.Parallel()

	a := newTestAPI(t)

	if code, _, msg := a.do(t, http.MethodPost, "/api/v1/operators",
		ipsecOperator(t, "A", "01", "10.45.0.1", map[string]any{
			"segw": map[string]string{"address": "203.0.113.1"}, "auth": "psk",
			"inner_addresses": []string{"192.0.2.10"}, "operator_networks": []string{"10.45.0.0/16"},
		})); code != http.StatusBadRequest || msg != "ipsec.psk is required with auth psk" {
		t.Fatalf("create without psk = %d %q", code, msg)
	}

	code, result, msg := a.do(t, http.MethodPost, "/api/v1/operators",
		ipsecOperator(t, "A", "01", "10.45.0.1", pskIPsec("192.0.2.10", "10.45.0.0/16")))
	if code != http.StatusCreated {
		t.Fatalf("create = %d %q", code, msg)
	}

	if strings.Contains(string(result), "0123456789abcdef") || !decode[api.Operator](t, result).IPsec.PSKSet {
		t.Fatalf("created = %s", result)
	}

	kept := pskIPsec("192.0.2.11", "10.45.0.0/16")
	delete(kept, "psk")

	if code, _, msg := a.do(t, http.MethodPut, "/api/v1/operators/A",
		ipsecOperator(t, "A", "01", "10.45.0.1", kept)); code != http.StatusOK {
		t.Fatalf("update without psk = %d %q", code, msg)
	}

	if o, err := a.store.GetOperator(t.Context(), "A"); err != nil || o.IPsec.PSK != "0123456789abcdef" ||
		o.IPsec.InnerIPv4.String() != "192.0.2.11" {
		t.Fatalf("stored = %+v, %v", o.IPsec, err)
	}

	changed := pskIPsec("192.0.2.11", "10.45.0.0/16")
	changed["psk"] = "fedcba9876543210"

	if code, _, msg := a.do(t, http.MethodPut, "/api/v1/operators/A",
		ipsecOperator(t, "A", "01", "10.45.0.1", changed)); code != http.StatusOK {
		t.Fatalf("update psk = %d %q", code, msg)
	}

	if got := a.auditEvents(t, "update_operator"); len(got) != 2 || got[1] != testAdmin+": Operator A updated, IPsec changed: PSK" ||
		strings.Contains(got[1], "fedcba") {
		t.Fatalf("audit = %q", got)
	}
}

func TestOperatorIPsecAdditionalKeyExchange(t *testing.T) {
	t.Parallel()

	a := newTestAPI(t)

	if code, result, msg := a.do(t, http.MethodPost, "/api/v1/operators",
		ipsecOperator(t, "A", "01", "10.45.0.1", pskIPsec("192.0.2.10", "10.45.0.0/16"))); code != http.StatusCreated ||
		decode[api.Operator](t, result).IPsec.AdditionalKE != "" {
		t.Fatalf("create = %d %q %s", code, msg, result)
	}

	hybrid := pskIPsec("192.0.2.10", "10.45.0.0/16")
	hybrid["additional_key_exchange"] = "ml-kem-768"

	code, result, msg := a.do(t, http.MethodPut, "/api/v1/operators/A", ipsecOperator(t, "A", "01", "10.45.0.1", hybrid))
	if code != http.StatusOK || decode[api.Operator](t, result).IPsec.AdditionalKE != "ml-kem-768" {
		t.Fatalf("update = %d %q %s", code, msg, result)
	}

	if o, err := a.store.GetOperator(t.Context(), "A"); err != nil || o.IPsec.AdditionalKE != db.MLKEM768 {
		t.Fatalf("stored = %+v, %v", o.IPsec, err)
	}

	if code, _, msg := a.do(t, http.MethodPut, "/api/v1/operators/A",
		ipsecOperator(t, "A", "01", "10.45.0.1", pskIPsec("192.0.2.10", "10.45.0.0/16"))); code != http.StatusOK {
		t.Fatalf("update to none = %d %q", code, msg)
	}

	want := []string{
		testAdmin + ": Operator A updated, IPsec changed: additional key exchange to ml-kem-768, PSK",
		testAdmin + ": Operator A updated, IPsec changed: additional key exchange to none, PSK",
	}
	if got := a.auditEvents(t, "update_operator"); !reflect.DeepEqual(got, want) {
		t.Fatalf("audit = %q", got)
	}
}

func TestOperatorIPsecValidation(t *testing.T) {
	t.Parallel()

	a := newTestAPI(t)
	ca := newTestCA(t)
	operatorCA := pki.EncodeChain([]*x509.Certificate{ca.cert})

	segwKey := newECKey(t)
	segwTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(9), Subject: pkix.Name{CommonName: "segw.example"}, DNSNames: []string{"segw.example"},
		NotBefore: testNow.Add(-time.Hour), NotAfter: testNow.AddDate(1, 0, 0), KeyUsage: x509.KeyUsageDigitalSignature,
	}
	segwSelf := sign(t, segwTmpl, segwTmpl, segwKey.Public(), segwKey)

	with := func(changes map[string]any) map[string]any {
		p := pskIPsec("192.0.2.10", "10.45.0.0/16")

		for k, v := range changes {
			if v == nil {
				delete(p, k)
			} else {
				p[k] = v
			}
		}

		return p
	}

	certAuth := func(id string, cas ...*x509.Certificate) map[string]any {
		return with(map[string]any{
			"auth": "certificate", "psk": nil, "operator_ca": pki.EncodeChain(cas),
			"segw": map[string]string{"address": "203.0.113.1", "id": id},
		})
	}

	for name, tc := range map[string]struct {
		ipsec map[string]any
		want  string
	}{
		"no address":        {with(map[string]any{"segw": map[string]string{}}), "ipsec.segw.address is required"},
		"bad address":       {with(map[string]any{"segw": map[string]string{"address": "segw_a"}}), `ipsec.segw.address must be an IP address or an FQDN, not "segw_a"`},
		"multicast address": {with(map[string]any{"segw": map[string]string{"address": "224.0.0.1"}}), "ipsec.segw.address: 224.0.0.1 is not a unicast address that is not unspecified, link-local or broadcast"},
		"default route":     {with(map[string]any{"operator_networks": []string{"0.0.0.0/0"}}), "ipsec.operator_networks: 0.0.0.0/0 would send all traffic into the tunnel"},
		"bad id":            {with(map[string]any{"local_id": "a b"}), `ipsec.local_id must be an FQDN, an IP address or a DN, not "a b"`},
		"bad dn":            {with(map[string]any{"local_id": "X=1"}), `ipsec.local_id: attribute "X" is not one of CN, O, OU, C, ST, L and DC`},
		"bad auth":          {with(map[string]any{"auth": "eap"}), "ipsec.auth must be certificate or psk"},
		"bad key exchange":  {with(map[string]any{"additional_key_exchange": "ml-kem-512"}), "ipsec.additional_key_exchange must be ml-kem-768 or ml-kem-1024"},
		"short psk":         {with(map[string]any{"psk": "short"}), "ipsec.psk must be 16 to 256 characters"},
		"psk with ca":       {with(map[string]any{"operator_ca": operatorCA}), "ipsec.operator_ca is only for auth certificate"},
		"cert with psk":     {with(map[string]any{"auth": "certificate"}), "ipsec.psk is only for auth psk"},
		"cert without id":   {with(map[string]any{"auth": "certificate", "psk": nil}), "ipsec.segw.id is required with auth certificate"},
		"no operator ca":    {with(map[string]any{"auth": "certificate", "psk": nil, "segw": map[string]string{"address": "203.0.113.1", "id": "segw.example"}}), "ipsec.operator_ca is required with auth certificate"},
		"bad operator ca":   {with(map[string]any{"auth": "certificate", "psk": nil, "operator_ca": "x", "segw": map[string]string{"address": "203.0.113.1", "id": "segw.example"}}), "ipsec.operator_ca: the certificate chain holds text that is not PEM"},
		"self-signed without the segw id": {
			certAuth("other.example", segwSelf),
			`ipsec.operator_ca: certificate 1 (CN=segw.example) is a self-signed SeGW certificate that does not carry ipsec.segw.id "other.example"`,
		},
		"self-signed with a ca": {
			certAuth("segw.example", segwSelf, ca.cert),
			"ipsec.operator_ca: a self-signed SeGW certificate cannot be combined with CA certificates",
		},
		"no inner":         {with(map[string]any{"inner_addresses": []string{}}), "ipsec.inner_addresses must hold one IPv4 address, one IPv6 address, or one of each"},
		"two ipv4 inner":   {with(map[string]any{"inner_addresses": []string{"192.0.2.10", "192.0.2.11"}}), "ipsec.inner_addresses must hold one IPv4 address, one IPv6 address, or one of each"},
		"bad inner":        {with(map[string]any{"inner_addresses": []string{"x"}}), `ipsec.inner_addresses: "x" is not an IP address`},
		"no networks":      {with(map[string]any{"operator_networks": []string{}}), "ipsec.operator_networks must hold 1 to 16 networks"},
		"host bits":        {with(map[string]any{"operator_networks": []string{"10.45.0.1/16"}}), "ipsec.operator_networks: 10.45.0.1/16 has host bits set; use 10.45.0.0/16"},
		"family":           {with(map[string]any{"operator_networks": []string{"10.45.0.0/16", "2001:db8::/32"}}), "ipsec.operator_networks: 2001:db8::/32 needs an inner address of the same IP version"},
		"overlap":          {with(map[string]any{"operator_networks": []string{"10.45.0.0/16", "10.45.1.0/24"}}), "ipsec.operator_networks: 10.45.1.0/24 overlaps 10.45.0.0/16"},
		"segw in networks": {with(map[string]any{"segw": map[string]string{"address": "10.45.9.9"}}), "ipsec.segw.address: 10.45.9.9 is in ipsec.operator_networks, so IKE would be sent into the tunnel"},
		"mme outside":      {with(map[string]any{"operator_networks": []string{"10.46.0.0/16"}}), "mmes: 10.45.0.1 is not in ipsec.operator_networks"},
	} {
		if code, _, msg := a.do(t, http.MethodPost, "/api/v1/operators",
			ipsecOperator(t, "A", "01", "10.45.0.1", tc.ipsec)); code != http.StatusBadRequest || msg != tc.want {
			t.Errorf("%s = %d %q, want %q", name, code, msg, tc.want)
		}
	}
}

func TestOperatorIPsecAcrossOperators(t *testing.T) {
	t.Parallel()

	a := newTestAPI(t)

	if code, _, msg := a.do(t, http.MethodPost, "/api/v1/operators",
		ipsecOperator(t, "A", "01", "10.45.0.1", pskIPsec("192.0.2.10", "10.45.0.0/16"))); code != http.StatusCreated {
		t.Fatalf("create A = %d %q", code, msg)
	}

	for name, tc := range map[string]struct {
		mme   string
		ipsec map[string]any
		code  int
		want  string
	}{
		"same inner":       {"10.46.0.1", pskIPsec("192.0.2.10", "10.46.0.0/16"), http.StatusConflict, "Another operator already has IPsec inner address 192.0.2.10"},
		"network overlap":  {"10.45.9.1", pskIPsec("192.0.2.11", "10.45.9.0/24"), http.StatusConflict, "IPsec operator network 10.45.9.0/24 overlaps IPsec operator network 10.45.0.0/16 of operator A"},
		"inner in network": {"10.46.0.1", pskIPsec("10.45.0.9", "10.46.0.0/16"), http.StatusConflict, "IPsec inner address 10.45.0.9 overlaps IPsec operator network 10.45.0.0/16 of operator A"},
		"network on inner": {"192.0.2.1", pskIPsec("192.0.3.1", "192.0.2.0/24"), http.StatusConflict, "IPsec operator network 192.0.2.0/24 overlaps IPsec inner address 192.0.2.10 of operator A"},
		"network on SeGW":  {"203.0.113.9", segwAt("198.51.100.9", pskIPsec("192.0.2.11", "203.0.113.0/24")), http.StatusConflict, "IPsec operator network 203.0.113.0/24 overlaps IPsec SeGW address 203.0.113.1 of operator A"},
		"SeGW in network":  {"10.46.0.1", segwAt("10.45.0.2", pskIPsec("192.0.2.11", "10.46.0.0/16")), http.StatusConflict, "IPsec SeGW address 10.45.0.2 overlaps IPsec operator network 10.45.0.0/16 of operator A"},
	} {
		if code, _, msg := a.do(t, http.MethodPost, "/api/v1/operators",
			ipsecOperator(t, "B", "02", tc.mme, tc.ipsec)); code != tc.code || msg != tc.want {
			t.Errorf("%s = %d %q, want %d %q", name, code, msg, tc.code, tc.want)
		}
	}

	if code, _, msg := a.do(t, http.MethodPost, "/api/v1/operators", ipsecOperator(t, "B", "02", "10.46.0.1",
		segwAt("198.51.100.9", pskIPsec("192.0.2.11", "10.46.0.0/16")))); code != http.StatusCreated {
		t.Fatalf("create B = %d %q", code, msg)
	}
}

type fakeTunnels struct {
	status ipsec.Status
	reset  error
	resets []int64
}

func (f *fakeTunnels) Status(int64) (ipsec.Status, bool) { return f.status, true }

func (f *fakeTunnels) Reset(_ context.Context, id int64) error {
	f.resets = append(f.resets, id)
	return f.reset
}

func TestOperatorIPsecStatusAndReset(t *testing.T) {
	t.Parallel()

	since := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	tunnels := &fakeTunnels{status: ipsec.Status{
		State: ipsec.StateUp, SeGWAddress: "203.0.113.1", Since: since,
		PeerCertificate: &ipsec.PeerCertificate{Subject: "CN=segw", NotAfter: since.AddDate(1, 0, 0)},
	}}
	a := newTestAPI(t, func(c *api.Config) { c.IPsec = tunnels })

	if code, _, msg := a.do(t, http.MethodPost, "/api/v1/operators",
		ipsecOperator(t, "A", "01", "10.45.0.1", pskIPsec("192.0.2.10", "10.45.0.0/16"))); code != http.StatusCreated {
		t.Fatalf("create = %d %q", code, msg)
	}

	if code, _, msg := a.do(t, http.MethodPost, "/api/v1/operators",
		`{"name": "B", "plmns": [{"mcc": "001", "mnc": "02"}]}`); code != http.StatusCreated {
		t.Fatalf("create B = %d %q", code, msg)
	}

	code, result, _ := a.do(t, http.MethodGet, "/api/v1/operators/A", "")
	want := &api.IPsecStatus{
		State: ipsec.StateUp, SeGWAddress: "203.0.113.1", Since: since,
		PeerCertificate: &api.IPsecPeerCertificate{Subject: "CN=segw", NotAfter: since.AddDate(1, 0, 0)},
	}

	if got := decode[api.Operator](t, result).IPsec.Status; code != http.StatusOK || !reflect.DeepEqual(got, want) {
		t.Fatalf("status = %d %+v", code, got)
	}

	code, result, _ = a.do(t, http.MethodGet, "/api/v1/operators", "")
	if list := decode[api.ListOperatorsResponse](t, result); code != http.StatusOK || list.Items[0].IPsec.Status == nil ||
		list.Items[1].IPsec != nil {
		t.Fatalf("list = %s", result)
	}

	if code, _, msg := a.do(t, http.MethodPost, "/api/v1/operators/A/ipsec/reset", ""); code != http.StatusOK ||
		msg != "" || len(tunnels.resets) != 1 {
		t.Fatalf("reset = %d %q", code, msg)
	}

	if got := a.auditEvents(t, "reset_operator_ipsec"); len(got) != 1 || got[0] != testAdmin+": IPsec tunnel of operator A reset" {
		t.Fatalf("audit = %q", got)
	}

	if code, _, msg := a.do(t, http.MethodPost, "/api/v1/operators/B/ipsec/reset", ""); code != http.StatusConflict ||
		msg != "The operator does not use IPsec" {
		t.Fatalf("reset without IPsec = %d %q", code, msg)
	}

	tunnels.reset = ipsec.ErrUnavailable

	if code, _, msg := a.do(t, http.MethodPost, "/api/v1/operators/A/ipsec/reset", ""); code != http.StatusServiceUnavailable ||
		msg != "charon is not reachable" {
		t.Fatalf("reset unavailable = %d %q", code, msg)
	}

	if code, _, _ := a.do(t, http.MethodPost, "/api/v1/operators/C/ipsec/reset", ""); code != http.StatusNotFound {
		t.Fatalf("reset unknown = %d", code)
	}
}

func TestOperatorIPsecPSKIdentities(t *testing.T) {
	t.Parallel()

	a := newTestAPI(t)

	withLocalID := func(p map[string]any, id string) map[string]any {
		p["local_id"] = id
		return p
	}

	if code, _, msg := a.do(t, http.MethodPost, "/api/v1/operators",
		ipsecOperator(t, "A", "01", "10.45.0.1", pskIPsec("192.0.2.10", "10.45.0.0/16"))); code != http.StatusCreated {
		t.Fatalf("create A = %d %q", code, msg)
	}

	const clash = "Another operator already has a pre-shared key for SeGW ID 203.0.113.1, so each needs its own ipsec.local_id"

	for name, p := range map[string]map[string]any{
		"both default": pskIPsec("192.0.2.11", "10.46.0.0/16"),
		"one default":  withLocalID(pskIPsec("192.0.2.11", "10.46.0.0/16"), "b.neutralhost.example"),
	} {
		if code, _, msg := a.do(t, http.MethodPost, "/api/v1/operators",
			ipsecOperator(t, "B", "02", "10.46.0.1", p)); code != http.StatusConflict || msg != clash {
			t.Fatalf("%s: create B = %d %q", name, code, msg)
		}
	}

	if code, _, msg := a.do(t, http.MethodPut, "/api/v1/operators/A", ipsecOperator(t, "A", "01", "10.45.0.1",
		withLocalID(pskIPsec("192.0.2.10", "10.45.0.0/16"), "a.neutralhost.example"))); code != http.StatusOK {
		t.Fatalf("update A = %d %q", code, msg)
	}

	if code, _, msg := a.do(t, http.MethodPost, "/api/v1/operators", ipsecOperator(t, "B", "02", "10.46.0.1",
		withLocalID(pskIPsec("192.0.2.11", "10.46.0.0/16"), "A.neutralhost.example"))); code != http.StatusConflict ||
		msg != clash {
		t.Fatalf("same local ID: create B = %d %q", code, msg)
	}

	if code, _, msg := a.do(t, http.MethodPost, "/api/v1/operators", ipsecOperator(t, "B", "02", "10.46.0.1",
		withLocalID(pskIPsec("192.0.2.11", "10.46.0.0/16"), "b.neutralhost.example"))); code != http.StatusCreated {
		t.Fatalf("own local IDs: create B = %d %q", code, msg)
	}
}
