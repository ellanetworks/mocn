package ipsec

import "github.com/prometheus/client_golang/prometheus"

var (
	tunnelStateDesc = prometheus.NewDesc("ellamocn_ipsec_tunnel_state",
		"1 for the current state of the operator's IPsec tunnel, 0 for the other states.", []string{"operator", "state"}, nil)
	attemptsDesc = prometheus.NewDesc("ellamocn_ipsec_connection_attempts_total",
		"IPsec connection attempts to the operator's SeGW, by result.", []string{"operator", "result"}, nil)
	peerExpiryDesc = prometheus.NewDesc("ellamocn_ipsec_peer_certificate_expiry_timestamp_seconds",
		"Expiry of the certificate the operator's SeGW authenticated with, in seconds since the Unix epoch.",
		[]string{"operator"}, nil)
	caExpiryDesc = prometheus.NewDesc("ellamocn_ipsec_operator_ca_expiry_timestamp_seconds",
		"Earliest expiry of the certificates in the operator's ipsec.operator_ca, in seconds since the Unix epoch.",
		[]string{"operator"}, nil)
	charonConnectedDesc = prometheus.NewDesc("ellamocn_ipsec_charon_connected",
		"1 while Ella MOCN is connected to charon's vici socket, 0 otherwise.", nil, nil)
)

var states = []State{StateUp, StateConnecting, StateDown, StateUnavailable}

func (m *Manager) Describe(ch chan<- *prometheus.Desc) {
	for _, d := range []*prometheus.Desc{tunnelStateDesc, attemptsDesc, peerExpiryDesc, caExpiryDesc, charonConnectedDesc} {
		ch <- d
	}
}

func (m *Manager) Collect(ch chan<- prometheus.Metric) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	connected := 0.0
	if m.connected {
		connected = 1
	}

	ch <- prometheus.MustNewConstMetric(charonConnectedDesc, prometheus.GaugeValue, connected)

	for id, name := range m.names {
		current := StateUnavailable
		if s, ok := m.published[id]; m.connected && ok {
			current = s.State
		}

		for _, state := range states {
			v := 0.0
			if state == current {
				v = 1
			}

			ch <- prometheus.MustNewConstMetric(tunnelStateDesc, prometheus.GaugeValue, v, name, string(state))
		}

		e := m.expiries[id]
		if !e.peer.IsZero() && m.connected {
			ch <- prometheus.MustNewConstMetric(peerExpiryDesc, prometheus.GaugeValue, float64(e.peer.Unix()), name)
		}

		if !e.ca.IsZero() {
			ch <- prometheus.MustNewConstMetric(caExpiryDesc, prometheus.GaugeValue, float64(e.ca.Unix()), name)
		}
	}

	for k, v := range m.attempts {
		ch <- prometheus.MustNewConstMetric(attemptsDesc, prometheus.CounterValue, v, k.operator, k.result)
	}
}
