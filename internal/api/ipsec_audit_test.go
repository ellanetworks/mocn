package api

import (
	"net/netip"
	"testing"

	"github.com/ellanetworks/mocn/internal/db"
)

func TestIPsecAuditDetails(t *testing.T) {
	t.Parallel()

	old := &db.IPsec{
		SeGWAddress: "192.0.2.1", Auth: db.IPsecPSK, PSK: "0123456789abcdef", InnerIPv4: netip.MustParseAddr("10.0.0.1"),
		OperatorNetworks: []netip.Prefix{netip.MustParsePrefix("10.45.0.0/16")},
	}
	cur := &db.IPsec{
		SeGWAddress: "192.0.2.2", SeGWID: "segw.example", Auth: db.IPsecCertificate, Certificate: "neutral-host",
		OperatorCA: "pem", InnerIPv4: netip.MustParseAddr("10.0.0.1"),
		OperatorNetworks: []netip.Prefix{netip.MustParsePrefix("10.46.0.0/16")},
	}

	for name, tc := range map[string]struct {
		old, cur *db.IPsec
		psk      bool
		want     string
	}{
		"none":      {nil, nil, false, ""},
		"on":        {nil, old, false, ", IPsec to 192.0.2.1 turned on, auth psk"},
		"off":       {old, nil, false, ", IPsec turned off"},
		"unchanged": {old, old, false, ""},
		"psk":       {old, old, true, ", IPsec changed: PSK"},
		"many": {old, cur, false, ", IPsec changed: SeGW address to 192.0.2.2, SeGW ID, auth to certificate, " +
			"certificate to neutral-host, operator CA, operator networks"},
	} {
		if got := ipsecAuditDetails(tc.old, tc.cur, tc.psk); got != tc.want {
			t.Errorf("%s = %q, want %q", name, got, tc.want)
		}
	}
}
