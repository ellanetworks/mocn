package api

import (
	"crypto/x509"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ellanetworks/mocn/internal/db"
	"github.com/ellanetworks/mocn/internal/ipsec"
	"github.com/ellanetworks/mocn/internal/pki"
)

const (
	minPSKLength         = 16
	maxPSKLength         = 256
	maxIKEIdentityLength = 255
	maxOperatorNetworks  = 16
	maxIPsecInnerAddrs   = 2
)

var (
	errPSKRequired = errors.New("ipsec.psk is required with auth psk")
	errLocalID     = errors.New("ipsec.local_id")
)

type IPsec struct {
	SeGW             SeGW              `json:"segw"`
	LocalID          string            `json:"local_id,omitempty"`
	Auth             string            `json:"auth"`
	OperatorCA       string            `json:"operator_ca,omitempty"`
	PSK              string            `json:"psk,omitempty"`
	PSKSet           bool              `json:"psk_set"`
	InnerAddresses   []string          `json:"inner_addresses"`
	OperatorNetworks []string          `json:"operator_networks"`
	AdditionalKE     string            `json:"additional_key_exchange,omitempty"`
	Certificate      *IPsecCertificate `json:"certificate,omitempty"`
	CSR              *IPsecCSR         `json:"csr,omitempty"`
	Status           *IPsecStatus      `json:"status,omitempty"`
}

type IPsecStatus struct {
	State           ipsec.State           `json:"state"`
	SeGWAddress     string                `json:"segw_address,omitempty"`
	Since           time.Time             `json:"since"`
	Reason          ipsec.Reason          `json:"reason,omitempty"`
	Error           string                `json:"error,omitempty"`
	PeerCertificate *IPsecPeerCertificate `json:"peer_certificate,omitempty"`
}

type IPsecPeerCertificate struct {
	Subject  string    `json:"subject"`
	NotAfter time.Time `json:"not_after"`
}

func ipsecStatusResponse(s ipsec.Status) *IPsecStatus {
	out := &IPsecStatus{State: s.State, SeGWAddress: s.SeGWAddress, Since: s.Since.UTC(), Reason: s.Reason, Error: s.Error}

	if p := s.PeerCertificate; p != nil {
		out.PeerCertificate = &IPsecPeerCertificate{Subject: p.Subject, NotAfter: p.NotAfter.UTC()}
	}

	return out
}

type SeGW struct {
	Address string `json:"address"`
	ID      string `json:"id,omitempty"`
}

func ipsecOf(p IPsec, o db.Operator) (*db.IPsec, error) {
	out := &db.IPsec{Auth: db.IPsecAuth(p.Auth)}

	var err error

	if out.SeGWAddress, err = segwAddressOf(p.SeGW.Address); err != nil {
		return nil, err
	}

	if out.SeGWID, err = ikeIdentityOf(p.SeGW.ID, "ipsec.segw.id"); err != nil {
		return nil, err
	}

	if out.LocalID, err = ikeIdentityOf(p.LocalID, "ipsec.local_id"); err != nil {
		return nil, err
	}

	if err := ipsecAuthOf(p, out); err != nil {
		return nil, err
	}

	switch ke := db.KeyExchange(p.AdditionalKE); ke {
	case "", db.MLKEM768, db.MLKEM1024:
		out.AdditionalKE = ke
	default:
		return nil, errors.New("ipsec.additional_key_exchange must be ml-kem-768 or ml-kem-1024")
	}

	if err := innerAddressesOf(p.InnerAddresses, out); err != nil {
		return nil, err
	}

	if out.OperatorNetworks, err = operatorNetworksOf(p.OperatorNetworks, out); err != nil {
		return nil, err
	}

	if a, err := netip.ParseAddr(out.SeGWAddress); err == nil && inAny(a, out.OperatorNetworks) {
		return nil, fmt.Errorf("ipsec.segw.address: %s is in ipsec.operator_networks, so IKE would be sent into the "+
			"tunnel", a)
	}

	for _, nodes := range []struct {
		field string
		nodes []db.CoreNode
	}{{"mmes", o.MMEs}, {"amfs", o.AMFs}} {
		for _, n := range nodes.nodes {
			for _, s := range n.TNLAddresses {
				if a := netip.MustParseAddr(s); !inAny(a, out.OperatorNetworks) {
					return nil, fmt.Errorf("%s: %s is not in ipsec.operator_networks", nodes.field, a)
				}
			}
		}
	}

	return out, nil
}

func ipsecAuthOf(p IPsec, out *db.IPsec) error {
	switch out.Auth {
	case db.IPsecCertificate:
		switch {
		case p.PSK != "":
			return errors.New("ipsec.psk is only for auth psk")
		case out.SeGWID == "":
			return errors.New("ipsec.segw.id is required with auth certificate")
		case strings.TrimSpace(p.OperatorCA) == "":
			return errors.New("ipsec.operator_ca is required with auth certificate")
		}

		ca, err := pki.ParseChain(p.OperatorCA)
		if err == nil {
			err = pki.CheckTrust(ca, time.Now())
		}

		if err == nil {
			err = checkTrustAnchors(ca, out.SeGWID)
		}

		if err != nil {
			return fmt.Errorf("ipsec.operator_ca: %s", strings.TrimPrefix(err.Error(), pki.ErrInvalid.Error()+": "))
		}

		out.OperatorCA = pki.EncodeChain(ca)
	case db.IPsecPSK:
		switch n := utf8.RuneCountInString(p.PSK); {
		case p.OperatorCA != "":
			return errors.New("ipsec.operator_ca is only for auth certificate")
		case n > 0 && n < minPSKLength, n > maxPSKLength:
			return fmt.Errorf("ipsec.psk must be %d to %d characters", minPSKLength, maxPSKLength)
		}

		out.PSK = p.PSK
	default:
		return errors.New("ipsec.auth must be certificate or psk")
	}

	return nil
}

func checkTrustAnchors(cas []*x509.Certificate, segwID string) error {
	direct := 0

	for i, c := range cas {
		switch {
		case pki.SelfSigned(c) && pki.CarriesID(c, segwID):
			direct++
		case pki.SelfSigned(c) && !c.IsCA:
			return fmt.Errorf("certificate %d (%s) is a self-signed SeGW certificate that does not carry ipsec.segw.id %q",
				i+1, c.Subject, segwID)
		}
	}

	if direct > 0 && direct < len(cas) {
		return errors.New("a self-signed SeGW certificate cannot be combined with CA certificates")
	}

	return nil
}

func segwAddressOf(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", errors.New("ipsec.segw.address is required")
	}

	if a, err := netip.ParseAddr(s); err == nil {
		if a = a.Unmap(); a.Zone() != "" || !dialable(a) {
			return "", fmt.Errorf("ipsec.segw.address: %s is not a unicast address that is not unspecified, link-local "+
				"or broadcast", s)
		}

		return a.String(), nil
	}

	if name := strings.ToLower(s); pki.ValidDNSName(name) {
		return name, nil
	}

	return "", fmt.Errorf("ipsec.segw.address must be an IP address or an FQDN, not %q", s)
}

func ikeIdentityOf(s, field string) (string, error) {
	s = strings.TrimSpace(s)

	switch {
	case s == "":
		return "", nil
	case utf8.RuneCountInString(s) > maxIKEIdentityLength:
		return "", fmt.Errorf("%s must be at most %d characters", field, maxIKEIdentityLength)
	}

	if a, err := netip.ParseAddr(s); err == nil && a.Zone() == "" {
		return a.Unmap().String(), nil
	}

	if strings.Contains(s, "=") {
		if _, err := pki.ParseSubject(s); err != nil {
			msg := strings.TrimPrefix(strings.TrimPrefix(err.Error(), pki.ErrInvalid.Error()+": "), "subject: ")
			return "", fmt.Errorf("%s: %s", field, msg)
		}

		return s, nil
	}

	if name := strings.ToLower(s); pki.ValidDNSName(name) {
		return name, nil
	}

	return "", fmt.Errorf("%s must be an FQDN, an IP address or a DN, not %q", field, s)
}

func innerAddressesOf(in []string, out *db.IPsec) error {
	if len(in) == 0 || len(in) > maxIPsecInnerAddrs {
		return errors.New("ipsec.inner_addresses must hold one IPv4 address, one IPv6 address, or one of each")
	}

	for _, s := range in {
		a, err := netip.ParseAddr(strings.TrimSpace(s))
		if err != nil || a.Zone() != "" {
			return fmt.Errorf("ipsec.inner_addresses: %q is not an IP address", s)
		}

		a = a.Unmap()
		if !dialable(a) {
			return fmt.Errorf("ipsec.inner_addresses: %s is not a unicast address that is not unspecified, link-local "+
				"or broadcast", a)
		}

		slot := &out.InnerIPv6
		if a.Is4() {
			slot = &out.InnerIPv4
		}

		if slot.IsValid() {
			return errors.New("ipsec.inner_addresses must hold one IPv4 address, one IPv6 address, or one of each")
		}

		*slot = a
	}

	return nil
}

func operatorNetworksOf(in []string, p *db.IPsec) ([]netip.Prefix, error) {
	if len(in) == 0 || len(in) > maxOperatorNetworks {
		return nil, fmt.Errorf("ipsec.operator_networks must hold 1 to %d networks", maxOperatorNetworks)
	}

	out := make([]netip.Prefix, 0, len(in))

	for _, s := range in {
		n, err := prefixOf(strings.TrimSpace(s))
		if err != nil {
			return nil, fmt.Errorf("ipsec.operator_networks: %q is not an IP address or prefix", s)
		}

		if n != n.Masked() {
			return nil, fmt.Errorf("ipsec.operator_networks: %s has host bits set; use %s", n, n.Masked())
		}

		if n.Bits() == 0 {
			return nil, fmt.Errorf("ipsec.operator_networks: %s would send all traffic into the tunnel", n)
		}

		if (n.Addr().Is4() && !p.InnerIPv4.IsValid()) || (n.Addr().Is6() && !p.InnerIPv6.IsValid()) {
			return nil, fmt.Errorf("ipsec.operator_networks: %s needs an inner address of the same IP version", n)
		}

		for _, m := range out {
			if m.Overlaps(n) {
				return nil, fmt.Errorf("ipsec.operator_networks: %s overlaps %s", n, m)
			}
		}

		out = append(out, n)
	}

	return out, nil
}

func inAny(a netip.Addr, networks []netip.Prefix) bool {
	for _, n := range networks {
		if n.Contains(a) {
			return true
		}
	}

	return false
}

func ipsecResponse(p *db.IPsec, c *db.OperatorCertificate) *IPsec {
	if p == nil {
		return nil
	}

	resp := &IPsec{
		SeGW:    SeGW{Address: p.SeGWAddress, ID: p.SeGWID},
		LocalID: p.LocalID, Auth: string(p.Auth), OperatorCA: p.OperatorCA,
		PSKSet: p.PSK != "", InnerAddresses: []string{}, OperatorNetworks: make([]string, 0, len(p.OperatorNetworks)),
		AdditionalKE: string(p.AdditionalKE),
	}

	for _, a := range []netip.Addr{p.InnerIPv4, p.InnerIPv6} {
		if a.IsValid() {
			resp.InnerAddresses = append(resp.InnerAddresses, a.String())
		}
	}

	for _, n := range p.OperatorNetworks {
		resp.OperatorNetworks = append(resp.OperatorNetworks, n.String())
	}

	if c != nil && c.Chain != "" {
		if info, err := ipsecCertificateResponse(*c, false); err == nil {
			resp.Certificate = &info
		}
	}

	if c != nil && c.CSR != "" {
		if info, err := ipsecCSRResponse(c.CSR, false); err == nil {
			resp.CSR = &info
		}
	}

	return resp
}

func keepPSK(o, old *db.Operator) error {
	if o.IPsec == nil || o.IPsec.Auth != db.IPsecPSK || o.IPsec.PSK != "" {
		return nil
	}

	if old != nil && old.IPsec != nil && old.IPsec.PSK == "" && old.SecretsErr != nil {
		return old.SecretsErr
	}

	if old == nil || old.IPsec == nil || old.IPsec.PSK == "" {
		return errPSKRequired
	}

	o.IPsec.PSK = old.IPsec.PSK

	return nil
}

func checkLocalID(p *db.IPsec, c *db.OperatorCertificate) error {
	if p == nil || p.Auth != db.IPsecCertificate || p.LocalID == "" || c == nil || c.Chain == "" {
		return nil
	}

	chain, err := pki.ParseChain(c.Chain)
	if err != nil || pki.CarriesID(chain[0], p.LocalID) {
		return nil //nolint:nilerr
	}

	return fmt.Errorf("%w: the certificate carries no %s in its subject alternative names or subject", errLocalID,
		p.LocalID)
}
