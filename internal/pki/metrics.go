package pki

import (
	"context"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

const collectTimeout = 5 * time.Second

var expiryDesc = prometheus.NewDesc(
	"ellamocn_ipsec_certificate_expiry_timestamp_seconds",
	"Earliest expiry in the chain of the certificate Ella MOCN authenticates with to each operator's SeGW, in seconds "+
		"since the Unix epoch. Absent while no certificate is installed.",
	[]string{"operator"}, nil,
)

type ExpiryCollector struct {
	Chains func(ctx context.Context) (map[string]string, error)
}

func (c ExpiryCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- expiryDesc
}

func (c ExpiryCollector) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), collectTimeout)
	defer cancel()

	chains, err := c.Chains(ctx)
	if err != nil {
		ch <- prometheus.NewInvalidMetric(expiryDesc, err)
		return
	}

	for name, text := range chains {
		if text == "" {
			continue
		}

		chain, err := ParseChain(text)
		if err != nil {
			ch <- prometheus.NewInvalidMetric(expiryDesc, err)
			continue
		}

		first := chain[0].NotAfter
		for _, c := range chain[1:] {
			if c.NotAfter.Before(first) {
				first = c.NotAfter
			}
		}

		ch <- prometheus.MustNewConstMetric(expiryDesc, prometheus.GaugeValue, float64(first.Unix()), name)
	}
}
