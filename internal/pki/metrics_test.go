package pki_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/ellanetworks/mocn/internal/pki"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

func TestExpiryCollector(t *testing.T) {
	t.Parallel()

	ca := newCA(t)
	leaf := issue(t, segTemplate(), newKey(t), &ca)

	c := pki.ExpiryCollector{Chains: func(context.Context) (map[string]string, error) {
		return map[string]string{"Operator A": pemChain(leaf.cert, ca.cert), "Operator B": ""}, nil
	}}

	want := fmt.Sprintf(`# HELP ellamocn_ipsec_certificate_expiry_timestamp_seconds Earliest expiry in the chain of the certificate Ella MOCN authenticates with to each operator's SeGW, in seconds since the Unix epoch. Absent while no certificate is installed.
# TYPE ellamocn_ipsec_certificate_expiry_timestamp_seconds gauge
ellamocn_ipsec_certificate_expiry_timestamp_seconds{operator="Operator A"} %d
`, leaf.cert.NotAfter.Unix())

	if err := testutil.CollectAndCompare(c, strings.NewReader(want)); err != nil {
		t.Fatal(err)
	}

	failing := pki.ExpiryCollector{Chains: func(context.Context) (map[string]string, error) {
		return nil, errors.New("database closed")
	}}

	if _, err := testutil.CollectAndLint(failing); err == nil {
		t.Fatal("a failing collection reports no error")
	}
}
