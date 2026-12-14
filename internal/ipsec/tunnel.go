package ipsec

import (
	"crypto/sha1" // #nosec G505
	"crypto/sha256"
	"crypto/x509"
	"encoding/asn1"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/ellanetworks/mocn/internal/db"
	"github.com/ellanetworks/mocn/internal/pki"
	"github.com/strongswan/govici/vici"
)

// TS 33.310 clause 6.2.1b
const authPubkey = "ike:pubkey-sha256-sha384-identity"

// TS 33.310 clause 6.1.1
// TS 33.310 clause 6.2.1b
const remoteAuthPubkey = "ecdsa-256-sha256-sha384-rsa-2048-sha256-sha384-rsa/pss-sha256"

const (
	ifIDBase      = 0x4D500000
	maxOperatorID = 1<<20 - 1
	linkPrefix    = "mocnx"
	connPrefix    = "mocn-"
	replayWindow  = "1024"
	dpdDelay      = "10s"
	ikeLifetime   = "4h"
	childLifetime = "1h"
)

// TS 33.210 clause 5.4.2
var ikeProposals = []string{
	"aes128gcm16-prfsha256-ecp256",
	"aes256gcm16-prfsha384-ecp384",
	"aes256gcm16-prfsha384-x25519",
	"aes128-sha256-prfsha256-modp2048",
}

// RFC 9370 section 2.2.1
var additionalKEs = map[db.KeyExchange]string{
	db.MLKEM768:  "ke1_mlkem768",
	db.MLKEM1024: "ke1_mlkem1024",
}

// TS 33.210 clause 5.3.3
// TS 33.210 clause 5.3.4
var espProposals = []string{
	"aes128gcm16-ecp256-esn-noesn",
	"aes256gcm16-ecp384-esn-noesn",
	"aes128-sha256-modp2048-esn-noesn",
	"aes128gmac-ecp256-esn-noesn",
	"aes128-sha1-modp2048-esn-noesn",
}

type tunnel struct {
	OperatorID   int64
	Operator     string
	SeGW         string
	SeGWID       string
	LocalID      string
	Auth         db.IPsecAuth
	Leaf         []byte
	Key          []byte
	KeyID        string
	CAs          [][]byte
	Pinned       [][]byte
	PSK          string
	Inner        []netip.Addr
	Networks     []netip.Prefix
	LeafExpiry   time.Time
	CAExpiry     time.Time
	AdditionalKE db.KeyExchange
}

func connName(id int64) string { return connPrefix + strconv.FormatInt(id, 10) }

func childName(id int64, i int) string { return fmt.Sprintf("%s%d-%d", connPrefix, id, i) }

func linkName(id int64) string { return linkPrefix + strconv.FormatInt(id, 10) }

func sharedID(id int64) string { return connName(id) }

func ifID(id int64) uint32 { return ifIDBase + uint32(id) } //nolint:gosec

func operatorIDOf(conn string) (int64, bool) {
	rest, ok := strings.CutPrefix(conn, connPrefix)
	if !ok {
		return 0, false
	}

	id, err := strconv.ParseInt(rest, 10, 64)

	return id, err == nil
}

func innerOf(p *db.IPsec) []netip.Addr {
	var inner []netip.Addr

	for _, a := range []netip.Addr{p.InnerIPv4, p.InnerIPv6} {
		if a.IsValid() {
			inner = append(inner, a)
		}
	}

	return inner
}

func linkOf(o db.Operator) (link, bool) {
	if o.IPsec == nil || o.ID <= 0 || o.ID > maxOperatorID {
		return link{}, false
	}

	t := tunnel{OperatorID: o.ID, Inner: innerOf(o.IPsec), Networks: o.IPsec.OperatorNetworks}

	return t.link(netip.Addr{}), true
}

func tunnelOf(o db.Operator) (tunnel, error) {
	p := o.IPsec

	if o.ID <= 0 || o.ID > maxOperatorID {
		return tunnel{}, fmt.Errorf("operator ID %d is out of the range IPsec supports", o.ID)
	}

	t := tunnel{
		OperatorID: o.ID, Operator: o.Name, SeGW: p.SeGWAddress, SeGWID: p.SeGWID, LocalID: p.LocalID, Auth: p.Auth,
		PSK: p.PSK, Networks: p.OperatorNetworks, AdditionalKE: p.AdditionalKE,
	}

	if _, ok := additionalKEs[t.AdditionalKE]; t.AdditionalKE != "" && !ok {
		return tunnel{}, fmt.Errorf("additional key exchange %q is not supported", t.AdditionalKE)
	}

	t.Inner = innerOf(p)

	if p.Auth != db.IPsecCertificate {
		if t.PSK == "" && o.SecretsErr != nil {
			return tunnel{}, o.SecretsErr
		}

		if t.SeGWID == "" {
			t.SeGWID = t.SeGW
		}

		return t, nil
	}

	c := o.Certificate
	if c == nil || c.Chain == "" {
		return tunnel{}, errCertificateMissing
	}

	chain, err := pki.ParseChain(c.Chain)
	if err != nil {
		return tunnel{}, fmt.Errorf("certificate: %w", err)
	}

	cas, err := pki.ParseChain(p.OperatorCA)
	if err != nil {
		return tunnel{}, fmt.Errorf("operator CA: %w", err)
	}

	if len(c.PrivateKey) == 0 && o.SecretsErr != nil {
		return tunnel{}, o.SecretsErr
	}

	t.Leaf, t.Key = chain[0].Raw, c.PrivateKey
	t.LeafExpiry = earliestExpiry(chain)
	t.CAExpiry = earliestExpiry(cas)

	for _, ca := range cas {
		if pki.CarriesID(ca, t.SeGWID) && pki.SelfSigned(ca) {
			t.Pinned = append(t.Pinned, ca.Raw)
		} else {
			t.CAs = append(t.CAs, ca.Raw)
		}
	}

	if t.KeyID, err = keyID(chain[0]); err != nil {
		return tunnel{}, fmt.Errorf("certificate: %w", err)
	}

	if t.LocalID == "" {
		t.LocalID = defaultLocalID(chain[0])
	}

	return t, nil
}

var errCertificateMissing = errors.New("no certificate is installed")

func earliestExpiry(certs []*x509.Certificate) time.Time {
	var first time.Time

	for _, c := range certs {
		if first.IsZero() || c.NotAfter.Before(first) {
			first = c.NotAfter
		}
	}

	return first
}

func ikeID(id string) (string, error) {
	if !strings.Contains(id, "=") || strings.HasPrefix(id, "asn1dn:#") {
		return id, nil
	}

	der, err := pki.SubjectDER(id)
	if err != nil {
		return "", err
	}

	return "asn1dn:#" + hex.EncodeToString(der), nil
}

func defaultLocalID(leaf *x509.Certificate) string {
	switch {
	case len(leaf.DNSNames) > 0:
		return leaf.DNSNames[0]
	case len(leaf.IPAddresses) > 0:
		return leaf.IPAddresses[0].String()
	default:
		return "asn1dn:#" + hex.EncodeToString(leaf.RawSubject)
	}
}

func keyID(cert *x509.Certificate) (string, error) {
	var spki struct {
		Algorithm asn1.RawValue
		PublicKey asn1.BitString
	}

	if _, err := asn1.Unmarshal(cert.RawSubjectPublicKeyInfo, &spki); err != nil {
		return "", err
	}

	sum := sha1.Sum(spki.PublicKey.Bytes) // #nosec G401

	return hex.EncodeToString(sum[:]), nil
}

func (t tunnel) fingerprint() string {
	h := sha256.New()

	_, _ = fmt.Fprintf(h, "%d|%s|%s|%s|%s|%s|%x|%x|%s|%v|%v|%s|", t.OperatorID, t.SeGW, t.SeGWID, t.LocalID, t.Auth,
		t.KeyID, t.CAs, t.Pinned, t.PSK, t.Inner, t.Networks, t.AdditionalKE)

	return hex.EncodeToString(h.Sum(nil))
}

func (t tunnel) ikeProposals() []string {
	ke, ok := additionalKEs[t.AdditionalKE]
	if !ok {
		return ikeProposals
	}

	return withSuffix(ikeProposals, "-"+ke)
}

// RFC 9370 section 2.2.4
func (t tunnel) espProposals() []string {
	ke, ok := additionalKEs[t.AdditionalKE]
	if !ok {
		return espProposals
	}

	return withSuffix(espProposals, "-"+ke+"-ke1_none")
}

func withSuffix(proposals []string, suffix string) []string {
	out := make([]string, 0, len(proposals))
	for _, p := range proposals {
		out = append(out, p+suffix)
	}

	return out
}

func (t tunnel) inner(network netip.Prefix) (netip.Addr, bool) {
	for _, a := range t.Inner {
		if a.Is4() == network.Addr().Is4() {
			return a, true
		}
	}

	return netip.Addr{}, false
}

func (t tunnel) conn(remote netip.Addr) (*vici.Message, error) {
	ifid := strconv.FormatUint(uint64(ifID(t.OperatorID)), 10)

	local, remoteAuth := vici.NewMessage(), vici.NewMessage()

	set := func(m *vici.Message, kv ...any) error {
		for i := 0; i+1 < len(kv); i += 2 {
			if err := m.Set(kv[i].(string), kv[i+1]); err != nil {
				return err
			}
		}

		return nil
	}

	switch t.Auth {
	case db.IPsecCertificate:
		trust, key := t.CAs, "cacerts"
		if len(t.Pinned) > 0 {
			trust, key = t.Pinned, "certs"
		}

		certs := make([]string, 0, len(trust))
		for _, c := range trust {
			certs = append(certs, string(c))
		}

		localID, err := ikeID(t.LocalID)
		if err != nil {
			return nil, err
		}

		remoteID, err := ikeID(t.SeGWID)
		if err != nil {
			return nil, err
		}

		if err := errors.Join(
			set(local, "auth", authPubkey, "certs", []string{string(t.Leaf)}, "id", localID),
			set(remoteAuth, "auth", remoteAuthPubkey, "id", remoteID, key, certs, "revocation", "strict"),
		); err != nil {
			return nil, err
		}
	default:
		if err := set(local, "auth", "psk"); err != nil {
			return nil, err
		}

		if t.LocalID != "" {
			localID, err := ikeID(t.LocalID)
			if err != nil {
				return nil, err
			}

			if err := set(local, "id", localID); err != nil {
				return nil, err
			}
		}

		remoteID, err := ikeID(t.SeGWID)
		if err != nil {
			return nil, err
		}

		if err := set(remoteAuth, "auth", "psk", "id", remoteID); err != nil {
			return nil, err
		}
	}

	children := vici.NewMessage()

	for i, n := range t.Networks {
		src, ok := t.inner(n)
		if !ok {
			return nil, fmt.Errorf("network %s has no inner address of its IP version", n)
		}

		child := vici.NewMessage()
		if err := set(child,
			"mode", "tunnel",
			"local_ts", []string{netip.PrefixFrom(src, src.BitLen()).String()},
			"remote_ts", []string{n.String()},
			"esp_proposals", t.espProposals(),
			"rekey_time", childLifetime,
			"start_action", "none",
			"dpd_action", "clear",
			"close_action", "none",
			"replay_window", replayWindow,
			"copy_dscp", "out",
			"if_id_in", ifid,
			"if_id_out", ifid,
		); err != nil {
			return nil, err
		}

		if err := children.Set(childName(t.OperatorID, i), child); err != nil {
			return nil, err
		}
	}

	conn := vici.NewMessage()
	if err := set(conn,
		"version", "2",
		"remote_addrs", []string{remote.String()},
		"proposals", t.ikeProposals(),
		"rekey_time", "0",
		"reauth_time", ikeLifetime,
		"dpd_delay", dpdDelay,
		"fragmentation", "yes",
		"send_certreq", "yes",
		"send_cert", "always",
		"keyingtries", "1",
		"mobike", "no",
		"if_id_in", ifid,
		"if_id_out", ifid,
		"local", local,
		"remote", remoteAuth,
		"children", children,
	); err != nil {
		return nil, err
	}

	msg := vici.NewMessage()
	if err := msg.Set(connName(t.OperatorID), conn); err != nil {
		return nil, err
	}

	return msg, nil
}

func keyPEM(pkcs8 []byte) string {
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8}))
}
