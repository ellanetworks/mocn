package db

import (
	"errors"
	"net/netip"
	"reflect"
	"testing"
)

func TestOperatorCertificate(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	d := openTestDB(t)

	o := operatorB()
	o.IPsec = &IPsec{
		SeGWAddress: "segw.example", SeGWID: "segw.example", Auth: IPsecCertificate,
		OperatorCA: "ca", InnerIPv4: netip.MustParseAddr("192.0.2.10"),
		OperatorNetworks: []netip.Prefix{netip.MustParsePrefix("10.0.2.0/24")},
	}
	o = createTestOperator(t, d, o)

	if err := d.SaveIPsecCertificate(ctx, o.ID+1, OperatorCertificate{CSRPrivateKey: []byte{1}, CSR: "csr"}); !errors.Is(err,
		ErrNotFound) {
		t.Fatalf("SaveIPsecCertificate for no operator = %v", err)
	}

	pending := OperatorCertificate{CSRPrivateKey: []byte{1}, CSR: "csr"}
	if err := d.SaveIPsecCertificate(ctx, o.ID, pending); err != nil {
		t.Fatal(err)
	}

	installed := OperatorCertificate{Origin: CertificateGenerated, PrivateKey: []byte{1}, Chain: "chain"}
	if err := d.SaveIPsecCertificate(ctx, o.ID, installed); err != nil {
		t.Fatal(err)
	}

	got, err := d.GetOperator(ctx, o.Name)
	if err != nil || !reflect.DeepEqual(got.IPsec, o.IPsec) || !reflect.DeepEqual(got.Certificate, &installed) {
		t.Fatalf("GetOperator = %+v %+v, %v", got.IPsec, got.Certificate, err)
	}

	o.IPsec = nil
	if err := d.UpdateOperator(ctx, o); err != nil {
		t.Fatal(err)
	}

	if got, err := d.GetOperator(ctx, o.Name); err != nil || got.Certificate == nil {
		t.Fatalf("turning IPsec off dropped the certificate: %+v, %v", got.Certificate, err)
	}

	if err := d.SaveIPsecCertificate(ctx, o.ID, OperatorCertificate{Origin: CertificateImported, Chain: "chain"}); !errors.Is(err,
		ErrConstraintCheck) {
		t.Fatalf("a chain without a key = %v", err)
	}

	if err := d.DeleteOperator(ctx, o.ID); err != nil {
		t.Fatal(err)
	}

	for _, table := range []string{"operator_ipsec_networks", "operator_ipsec_certificates"} {
		var n int
		if err := d.reader().QueryRowContext(ctx, `SELECT count(*) FROM `+table).Scan(&n); err != nil || n != 0 {
			t.Fatalf("%s left = %d, %v", table, n, err)
		}
	}
}
