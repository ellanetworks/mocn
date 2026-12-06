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
		return map[string]string{"neutral-host": pemChain(leaf.cert, ca.cert), "pending": ""}, nil
	}}

	want := fmt.Sprintf(`# HELP ellamocn_ipsec_certificate_expiry_timestamp_seconds Earliest expiry in the chain of each certificate on the Certificates page, in seconds since the Unix epoch. Absent while a CSR is pending.
# TYPE ellamocn_ipsec_certificate_expiry_timestamp_seconds gauge
ellamocn_ipsec_certificate_expiry_timestamp_seconds{certificate="neutral-host"} %d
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
