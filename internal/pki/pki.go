package pki

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	pemCertificate = "CERTIFICATE"
	pemCSR         = "CERTIFICATE REQUEST"
	maxChainLength = 8
	minRSABits     = 2048
	minRSAExponent = 65537
	minECBits      = 256
	longRSABits    = 3072
)

var (
	ErrInvalid = errors.New("invalid")

	oidKeyUsage       = asn1.ObjectIdentifier{2, 5, 29, 15}
	oidSubjectAltName = asn1.ObjectIdentifier{2, 5, 29, 17}
	rsaCutoff         = time.Date(2031, time.January, 1, 0, 0, 0, 0, time.UTC)
)

type Info struct {
	Subject  string
	SANs     []string
	NotAfter *time.Time
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

func ParseChain(text string) ([]*x509.Certificate, error) {
	var chain []*x509.Certificate

	rest := []byte(text)

	for {
		var block *pem.Block

		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}

		if block.Type != pemCertificate {
			return nil, invalid("the certificate chain holds a %s block, want only CERTIFICATE blocks", block.Type)
		}

		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, invalid("certificate %d of the chain: %v", len(chain)+1, err)
		}

		chain = append(chain, cert)
	}

	switch {
	case len(bytes.TrimSpace(rest)) != 0:
		return nil, invalid("the certificate chain holds text that is not PEM")
	case len(chain) == 0:
		return nil, invalid("the certificate chain holds no certificate")
	case len(chain) > maxChainLength:
		return nil, invalid("the certificate chain holds %d certificates, at most %d", len(chain), maxChainLength)
	}

	return chain, nil
}

func EncodeChain(chain []*x509.Certificate) string {
	var b strings.Builder

	for _, c := range chain {
		_ = pem.Encode(&b, &pem.Block{Type: pemCertificate, Bytes: c.Raw})
	}

	return b.String()
}

func ParsePrivateKey(text string) (crypto.Signer, []byte, error) {
	block, rest := pem.Decode([]byte(text))
	if block == nil || len(bytes.TrimSpace(rest)) != 0 {
		return nil, nil, invalid("the private key must be a single PEM block")
	}

	var (
		key any
		err error
	)

	switch block.Type {
	case "PRIVATE KEY":
		key, err = x509.ParsePKCS8PrivateKey(block.Bytes)
	case "RSA PRIVATE KEY":
		key, err = x509.ParsePKCS1PrivateKey(block.Bytes)
	case "EC PRIVATE KEY":
		key, err = x509.ParseECPrivateKey(block.Bytes)
	case "ENCRYPTED PRIVATE KEY":
		return nil, nil, invalid("the private key is encrypted: import it without a passphrase")
	default:
		return nil, nil, invalid("the private key is a %s block, want PRIVATE KEY, RSA PRIVATE KEY or EC PRIVATE KEY", block.Type)
	}

	if err != nil {
		return nil, nil, invalid("the private key: %v", err)
	}

	signer, ok := key.(crypto.Signer)
	if !ok {
		return nil, nil, invalid("the private key type %T is not supported", key)
	}

	if err := checkPublicKey("the private key", signer.Public()); err != nil {
		return nil, nil, err
	}

	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, invalid("the private key: %v", err)
	}

	return signer, der, nil
}

func PublicKey(pkcs8 []byte) (crypto.PublicKey, error) {
	key, err := x509.ParsePKCS8PrivateKey(pkcs8)
	if err != nil {
		return nil, err
	}

	signer, ok := key.(crypto.Signer)
	if !ok {
		return nil, fmt.Errorf("the private key type %T is not supported", key)
	}

	return signer.Public(), nil
}

// TS 33.310 clause 6.1.1
// TS 33.310 clause 6.1.3
func Check(chain []*x509.Certificate, key crypto.PublicKey, now time.Time) error {
	leaf := chain[0]

	pub, ok := key.(interface{ Equal(crypto.PublicKey) bool })
	if !ok || !pub.Equal(leaf.PublicKey) {
		return invalid("the certificate does not match the private key")
	}

	for i, c := range chain {
		what := fmt.Sprintf("certificate %d of the chain (%s)", i+1, c.Subject)

		switch {
		case now.Before(c.NotBefore):
			return invalid("%s is not valid before %s", what, c.NotBefore.UTC().Format(time.RFC3339))
		case now.After(c.NotAfter):
			return invalid("%s expired on %s", what, c.NotAfter.UTC().Format(time.RFC3339))
		}

		if weakSignature(c.SignatureAlgorithm) {
			return invalid("%s is signed with %s: MD2, MD5 and SHA-1 are not allowed", what, c.SignatureAlgorithm)
		}

		if err := checkPublicKey(what, c.PublicKey); err != nil {
			return err
		}

		if c.Version != 3 {
			return invalid("%s is a version %d certificate: version 3 is needed", what, c.Version)
		}

		if i+1 < len(chain) {
			if err := c.CheckSignatureFrom(chain[i+1]); err != nil {
				return invalid("%s is not signed by certificate %d: list the chain from the certificate to its CA", what, i+2)
			}

			if securityBits(chain[i+1].PublicKey) < securityBits(c.PublicKey) {
				return invalid("%s is signed by a weaker key than its own", what)
			}
		}
	}

	return checkProfile(leaf)
}

// TS 33.310 clause 6.1.3
func checkProfile(leaf *x509.Certificate) error {
	if !criticalKeyUsage(leaf) || leaf.KeyUsage&(x509.KeyUsageDigitalSignature|x509.KeyUsageContentCommitment) == 0 {
		return invalid("the certificate's key usage must be critical and allow digitalSignature or nonRepudiation")
	}

	if !hasExtension(leaf, oidSubjectAltName) {
		return invalid("the certificate has no subjectAltName")
	}

	if len(leaf.CRLDistributionPoints) == 0 {
		return invalid("the certificate has no CRL distribution point")
	}

	return nil
}

// TS 33.310 clause 6.1.1
// TS 33.310 clause 6.1.4
func CheckTrust(cas []*x509.Certificate, now time.Time) error {
	for i, c := range cas {
		what := fmt.Sprintf("certificate %d (%s)", i+1, c.Subject)

		switch {
		case now.After(c.NotAfter):
			return invalid("%s expired on %s", what, c.NotAfter.UTC().Format(time.RFC3339))
		case c.Version != 3:
			return invalid("%s is a version %d certificate: version 3 is needed", what, c.Version)
		case weakSignature(c.SignatureAlgorithm):
			return invalid("%s is signed with %s: MD2, MD5 and SHA-1 are not allowed", what, c.SignatureAlgorithm)
		}

		if err := checkPublicKey(what, c.PublicKey); err != nil {
			return err
		}

		if SelfSigned(c) && !c.IsCA {
			continue
		}

		if !c.BasicConstraintsValid || !c.IsCA || c.KeyUsage&x509.KeyUsageCertSign == 0 {
			return invalid("%s is not a CA certificate with keyCertSign, nor a self-signed SeGW certificate", what)
		}
	}

	return nil
}

func SelfSigned(c *x509.Certificate) bool {
	return bytes.Equal(c.RawIssuer, c.RawSubject) &&
		c.CheckSignature(c.SignatureAlgorithm, c.RawTBSCertificate, c.Signature) == nil
}

func securityBits(key crypto.PublicKey) int {
	switch k := key.(type) {
	case *rsa.PublicKey:
		switch n := k.N.BitLen(); {
		case n >= 15360:
			return 256
		case n >= 7680:
			return 192
		case n >= 3072:
			return 128
		default:
			return 112
		}
	case *ecdsa.PublicKey:
		return k.Curve.Params().BitSize / 2
	case ed25519.PublicKey:
		return 128
	default:
		return 0
	}
}

func weakSignature(alg x509.SignatureAlgorithm) bool {
	switch alg {
	case x509.MD2WithRSA, x509.MD5WithRSA, x509.SHA1WithRSA, x509.DSAWithSHA1, x509.ECDSAWithSHA1:
		return true
	default:
		return false
	}
}

// TS 33.310 clause 6.1.1
func checkPublicKey(what string, key crypto.PublicKey) error {
	switch k := key.(type) {
	case *rsa.PublicKey:
		if k.N.BitLen() < minRSABits {
			return invalid("%s has a %d-bit RSA key, at least %d bits are needed", what, k.N.BitLen(), minRSABits)
		}

		if k.E < minRSAExponent {
			return invalid("%s has an RSA public exponent of %d, at least %d is needed", what, k.E, minRSAExponent)
		}
	case *ecdsa.PublicKey:
		if bits := k.Curve.Params().BitSize; bits < minECBits {
			return invalid("%s has a %d-bit elliptic curve key, at least %d bits are needed", what, bits, minECBits)
		}
	case ed25519.PublicKey:
	default:
		return invalid("%s has a %T key: RSA, ECDSA or Ed25519 is needed", what, key)
	}

	return nil
}

// TS 33.310 clause 6.1.1
// TS 33.310 clause 6.1.3
func Warnings(leaf *x509.Certificate) []string {
	warnings := []string{}

	if len(leaf.DNSNames) == 0 && len(leaf.IPAddresses) == 0 {
		warnings = append(warnings, "The certificate has no DNS name or IP address in its subjectAltName.")
	}

	if !ikeUsable(leaf) {
		warnings = append(warnings, "The certificate's extended key usage allows neither ipsecIKE nor any purpose.")
	}

	if k, ok := leaf.PublicKey.(*rsa.PublicKey); ok && k.N.BitLen() < longRSABits && !leaf.NotAfter.Before(rsaCutoff) &&
		!pssSignature(leaf.SignatureAlgorithm) {
		warnings = append(warnings, fmt.Sprintf(
			"The certificate has a %d-bit RSA key with PKCS#1 v1.5 padding and expires after 2030: 3072 bits or more are recommended.",
			k.N.BitLen()))
	}

	return warnings
}

// RFC 4945 section 5.1.3.12
func ikeUsable(c *x509.Certificate) bool {
	if len(c.ExtKeyUsage) == 0 && len(c.UnknownExtKeyUsage) == 0 {
		return true
	}

	return slices.Contains(c.ExtKeyUsage, x509.ExtKeyUsageAny) ||
		slices.ContainsFunc(c.UnknownExtKeyUsage, oidIPsecIKE.Equal)
}

func hasExtension(c *x509.Certificate, id asn1.ObjectIdentifier) bool {
	return slices.ContainsFunc(c.Extensions, func(ext pkix.Extension) bool { return ext.Id.Equal(id) })
}

func criticalKeyUsage(c *x509.Certificate) bool {
	for _, ext := range c.Extensions {
		if ext.Id.Equal(oidKeyUsage) {
			return ext.Critical
		}
	}

	return false
}

func pssSignature(alg x509.SignatureAlgorithm) bool {
	return alg == x509.SHA256WithRSAPSS || alg == x509.SHA384WithRSAPSS || alg == x509.SHA512WithRSAPSS
}

func ChainInfo(chain []*x509.Certificate) Info {
	leaf := chain[0]
	notAfter := leaf.NotAfter.UTC()

	return Info{Subject: leaf.Subject.String(), SANs: sans(leaf.DNSNames, leaf.IPAddresses), NotAfter: &notAfter}
}

func CSRInfo(text string) (Info, error) {
	csr, err := ParseCSR(text)
	if err != nil {
		return Info{}, err
	}

	return Info{Subject: csr.Subject.String(), SANs: sans(csr.DNSNames, csr.IPAddresses)}, nil
}

func ParseCSR(text string) (*x509.CertificateRequest, error) {
	block, _ := pem.Decode([]byte(text))
	if block == nil || block.Type != pemCSR {
		return nil, invalid("not a PEM certificate request")
	}

	return x509.ParseCertificateRequest(block.Bytes)
}

func sans(dns []string, ips []net.IP) []string {
	out := make([]string, 0, len(dns)+len(ips))
	out = append(out, dns...)

	for _, ip := range ips {
		if a, ok := netip.AddrFromSlice(ip); ok {
			out = append(out, a.Unmap().String())
		}
	}

	return out
}

// TS 33.310 clause 6.1.1
// TS 33.310 clause 6.1.3
func Generate(subject string, names []string) ([]byte, string, error) {
	if err := checkProfileSubject(subject); err != nil {
		return nil, "", err
	}

	rawSubject, err := SubjectDER(subject)
	if err != nil {
		return nil, "", err
	}

	dns, ips, err := parseSANs(names)
	if err != nil {
		return nil, "", err
	}

	keyUsage, err := asn1.Marshal(asn1.BitString{Bytes: []byte{0x80}, BitLength: 1})
	if err != nil {
		return nil, "", err
	}

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, "", err
	}

	csr, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{
		RawSubject:         rawSubject,
		DNSNames:           dns,
		IPAddresses:        ips,
		SignatureAlgorithm: x509.ECDSAWithSHA256,
		ExtraExtensions:    []pkix.Extension{{Id: oidKeyUsage, Critical: true, Value: keyUsage}},
	}, key)
	if err != nil {
		return nil, "", err
	}

	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, "", err
	}

	return der, string(pem.EncodeToMemory(&pem.Block{Type: pemCSR, Bytes: csr})), nil
}

func parseSANs(names []string) ([]string, []net.IP, error) {
	if len(names) == 0 {
		return nil, nil, invalid("sans needs at least one DNS name or IP address")
	}

	var (
		dns  []string
		ips  []net.IP
		seen = map[string]bool{}
	)

	for _, n := range names {
		if addr, err := netip.ParseAddr(n); err == nil {
			if addr.Zone() != "" {
				return nil, nil, invalid("the IP address %q has a zone", n)
			}

			n = addr.String()
			if !seen[n] {
				ips = append(ips, net.IP(addr.AsSlice()))
			}
		} else {
			n = strings.ToLower(strings.TrimSuffix(n, "."))
			if !ValidDNSName(n) {
				return nil, nil, invalid("%q is neither an IP address nor a DNS name", n)
			}

			if !seen[n] {
				dns = append(dns, n)
			}
		}

		seen[n] = true
	}

	return dns, ips, nil
}

func ValidDNSName(name string) bool {
	if name == "" || len(name) > 253 {
		return false
	}

	for label := range strings.SplitSeq(name, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}

		if strings.ContainsFunc(label, func(c rune) bool { return (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' }) {
			return false
		}
	}

	return true
}

var subjectAttributes = map[string]asn1.ObjectIdentifier{
	"CN": {2, 5, 4, 3},
	"C":  {2, 5, 4, 6},
	"L":  {2, 5, 4, 7},
	"ST": {2, 5, 4, 8},
	"O":  {2, 5, 4, 10},
	"OU": {2, 5, 4, 11},
	"DC": {0, 9, 2342, 19200300, 100, 1, 25},
}

var (
	oidCountry         = asn1.ObjectIdentifier{2, 5, 4, 6}
	oidDomainComponent = asn1.ObjectIdentifier{0, 9, 2342, 19200300, 100, 1, 25}
	oidIPsecIKE        = asn1.ObjectIdentifier{1, 3, 6, 1, 5, 5, 7, 3, 17}
)

func ParseSubject(s string) (pkix.Name, error) {
	atvs, err := parseRDNs(s)
	if err != nil {
		return pkix.Name{}, err
	}

	seq := make(pkix.RDNSequence, 0, len(atvs))
	for _, atv := range atvs {
		seq = append(seq, pkix.RelativeDistinguishedNameSET{atv})
	}

	var name pkix.Name

	name.FillFromRDNSequence(&seq)
	name.ExtraNames = name.Names

	return name, nil
}

// TS 33.310 clause 6.1.1
func SubjectDER(s string) ([]byte, error) {
	atvs, err := parseRDNs(s)
	if err != nil {
		return nil, err
	}

	type rawATV struct {
		Type  asn1.ObjectIdentifier
		Value asn1.RawValue
	}

	type rawRDNSET []rawATV

	seq := make([]rawRDNSET, 0, len(atvs))

	for _, atv := range atvs {
		tag := asn1.TagUTF8String

		switch {
		case atv.Type.Equal(oidCountry):
			tag = asn1.TagPrintableString
		case atv.Type.Equal(oidDomainComponent):
			tag = asn1.TagIA5String
		}

		value, _ := atv.Value.(string)
		seq = append(seq, rawRDNSET{{Type: atv.Type, Value: asn1.RawValue{Tag: tag, Bytes: []byte(value)}}})
	}

	return asn1.Marshal(seq)
}

func SameSubject(s string, raw []byte) bool {
	atvs, err := parseRDNs(s)
	if err != nil {
		return false
	}

	var seq pkix.RDNSequence
	if rest, err := asn1.Unmarshal(raw, &seq); err != nil || len(rest) != 0 || len(seq) != len(atvs) {
		return false
	}

	for i, rdn := range seq {
		if len(rdn) != 1 || !rdn[0].Type.Equal(atvs[i].Type) || fmt.Sprint(rdn[0].Value) != atvs[i].Value {
			return false
		}
	}

	return true
}

// RFC 4514 section 3
func parseRDNs(s string) ([]pkix.AttributeTypeAndValue, error) {
	rdns, err := splitUnescaped(strings.TrimSpace(s), ',')
	if err != nil {
		return nil, err
	}

	if len(rdns) == 1 && rdns[0] == "" {
		return nil, invalid("subject is required, for example CN=mocn.example.com,O=Example")
	}

	atvs := make([]pkix.AttributeTypeAndValue, 0, len(rdns))

	for i := len(rdns) - 1; i >= 0; i-- {
		if parts, err := splitUnescaped(rdns[i], '+'); err != nil || len(parts) > 1 {
			return nil, invalid("subject: %q has several attributes in one RDN, which is not supported", strings.TrimSpace(rdns[i]))
		}

		typ, value, ok := strings.Cut(rdns[i], "=")
		if !ok {
			return nil, invalid("subject: %q is not TYPE=value", strings.TrimSpace(rdns[i]))
		}

		typ = strings.ToUpper(strings.TrimSpace(typ))

		oid, ok := subjectAttributes[typ]
		if !ok {
			return nil, invalid("subject: attribute %q is not one of CN, O, OU, C, ST, L and DC", strings.TrimSpace(typ))
		}

		v, err := unescape(strings.TrimSpace(value))
		if err != nil {
			return nil, err
		}

		switch {
		case v == "":
			return nil, invalid("subject: %s is empty", typ)
		case typ == "C" && !validCountry(v):
			return nil, invalid("subject: C must be a two-letter country code, not %q", v)
		case typ == "DC" && !ValidDNSLabel(v):
			return nil, invalid("subject: DC must be a domain name label, not %q", v)
		}

		atvs = append(atvs, pkix.AttributeTypeAndValue{Type: oid, Value: v})
	}

	return atvs, nil
}

func validCountry(c string) bool {
	return len(c) == 2 && c[0] >= 'A' && c[0] <= 'Z' && c[1] >= 'A' && c[1] <= 'Z'
}

func splitUnescaped(s string, sep byte) ([]string, error) {
	var (
		parts []string
		start int
	)

	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
			if i == len(s) {
				return nil, invalid("subject ends with a backslash")
			}
		case sep:
			parts = append(parts, s[start:i])
			start = i + 1
		}
	}

	return append(parts, s[start:]), nil
}

func unescape(s string) (string, error) {
	var b strings.Builder

	for i := 0; i < len(s); i++ {
		if s[i] != '\\' {
			b.WriteByte(s[i])
			continue
		}

		i++
		if i == len(s) {
			return "", invalid("subject ends with a backslash")
		}

		if i+1 < len(s) && isHex(s[i]) && isHex(s[i+1]) {
			v, _ := strconv.ParseUint(s[i:i+2], 16, 8)
			b.WriteByte(byte(v))

			i++

			continue
		}

		b.WriteByte(s[i])
	}

	if !utf8.ValidString(b.String()) {
		return "", invalid("subject: %q is not valid UTF-8", s)
	}

	return b.String(), nil
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func ValidDNSLabel(label string) bool {
	return ValidDNSName(label) && !strings.Contains(label, ".")
}

func CarriesID(cert *x509.Certificate, id string) bool {
	if a, err := netip.ParseAddr(id); err == nil {
		return slices.ContainsFunc(cert.IPAddresses, func(ip net.IP) bool {
			b, ok := netip.AddrFromSlice(ip)
			return ok && b.Unmap() == a.Unmap()
		})
	}

	if slices.ContainsFunc(cert.DNSNames, func(n string) bool { return strings.EqualFold(n, id) }) {
		return true
	}

	return SameSubject(id, cert.RawSubject)
}

// TS 33.310 clause 6.1.1
func checkProfileSubject(s string) error {
	atvs, err := parseRDNs(s)
	if err != nil {
		return err
	}

	has := func(oid asn1.ObjectIdentifier) bool {
		return slices.ContainsFunc(atvs, func(a pkix.AttributeTypeAndValue) bool { return a.Type.Equal(oid) })
	}

	if !has(subjectAttributes["CN"]) || !has(subjectAttributes["O"]) && !has(oidDomainComponent) {
		return fmt.Errorf("%w: subject needs CN, and O or DC", ErrInvalid)
	}

	return nil
}
