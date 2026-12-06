package db

import (
	"errors"
	"net/netip"
	"reflect"
	"testing"
)

func TestOperatorIPsecCertificateInUse(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	d := openTestDB(t)

	if _, err := d.CreateCertificate(ctx, Certificate{
		Name: "c", Origin: CertificateImported, PrivateKey: []byte{1},
		Chain: "chain",
	}); err != nil {
		t.Fatal(err)
	}

	o := operatorB()
	o.IPsec = &IPsec{
		SeGWAddress: "segw.example", SeGWID: "segw.example", Auth: IPsecCertificate, Certificate: "c",
		OperatorCA: "ca", InnerIPv4: netip.MustParseAddr("192.0.2.10"),
		OperatorNetworks: []netip.Prefix{netip.MustParsePrefix("10.0.2.0/24")},
	}
	o = createTestOperator(t, d, o)

	got, err := d.GetOperator(ctx, o.Name)
	if err != nil || !reflect.DeepEqual(got.IPsec, o.IPsec) {
		t.Fatalf("GetOperator = %+v, %v", got.IPsec, err)
	}

	if c, err := d.GetCertificate(ctx, "c"); err != nil || !reflect.DeepEqual(c.Operators, []string{"Operator B"}) {
		t.Fatalf("GetCertificate = %q, %v", c.Operators, err)
	}

	if err := d.DeleteCertificate(ctx, "c"); !errors.Is(err, ErrInUse) {
		t.Fatalf("DeleteCertificate in use = %v", err)
	}

	if err := d.exec(ctx, "test", func(tx querier) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM certificates`)

		return err
	}); err == nil || errors.Is(err, ErrInUse) {
		t.Fatalf("the foreign key let the certificate go: %v", err)
	}

	if err := d.DeleteOperator(ctx, o.ID); err != nil {
		t.Fatal(err)
	}

	var n int
	if err := d.reader().QueryRowContext(ctx, `SELECT count(*) FROM operator_ipsec_networks`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("networks left = %d, %v", n, err)
	}

	if err := d.DeleteCertificate(ctx, "c"); err != nil {
		t.Fatalf("DeleteCertificate unused = %v", err)
	}
}
