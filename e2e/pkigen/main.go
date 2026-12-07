package main

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"time"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: pkigen DIR CRL_URL")
		os.Exit(2)
	}

	if err := run(os.Args[1], os.Args[2]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(dir, crlURL string) error {
	if _, err := os.Stat(filepath.Join(dir, "ca.pem")); err == nil { // #nosec G703
		return nil
	}

	if err := os.MkdirAll(dir, 0o755); err != nil { // #nosec G301 G703
		return err
	}

	now := time.Now().Add(-time.Hour)
	notAfter := now.AddDate(1, 0, 0)

	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}

	caTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "E2E Operator CA", Organization: []string{"E2E"}},
		NotBefore: now, NotAfter: notAfter, IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
	}

	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, caKey.Public(), caKey)
	if err != nil {
		return err
	}

	ca, err := x509.ParseCertificate(caDER)
	if err != nil {
		return err
	}

	crl, err := x509.CreateRevocationList(rand.Reader, &x509.RevocationList{
		Number: big.NewInt(1), ThisUpdate: now, NextUpdate: notAfter,
	}, ca, caKey)
	if err != nil {
		return err
	}

	files := map[string][]byte{"ca.pem": pemBlock("CERTIFICATE", caDER), "ca.crl": crl}

	for _, leaf := range []struct {
		name, dns string
		cdp       []string
	}{
		{"segw", "segw.e2e.example", []string{crlURL}},
		{"mocn", "mocn.e2e.example", []string{crlURL}},
	} {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return err
		}

		der, err := issue(ca, caKey, key.Public(), leaf.dns, leaf.cdp, now, notAfter)
		if err != nil {
			return err
		}

		pkcs8, err := x509.MarshalPKCS8PrivateKey(key)
		if err != nil {
			return err
		}

		files[leaf.name+".pem"] = pemBlock("CERTIFICATE", der)
		files[leaf.name+".key"] = pemBlock("PRIVATE KEY", pkcs8)
	}

	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil { // #nosec G306 G703
			return err
		}
	}

	return nil
}

func issue(ca *x509.Certificate, caKey crypto.Signer, pub crypto.PublicKey, dns string, cdp []string,
	notBefore, notAfter time.Time,
) ([]byte, error) {
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		return nil, err
	}

	return x509.CreateCertificate(rand.Reader, &x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: dns, Organization: []string{"E2E"}},
		DNSNames: []string{dns}, NotBefore: notBefore, NotAfter: notAfter,
		KeyUsage:              x509.KeyUsageDigitalSignature,
		UnknownExtKeyUsage:    []asn1.ObjectIdentifier{{1, 3, 6, 1, 5, 5, 7, 3, 17}},
		CRLDistributionPoints: cdp,
	}, ca, pub, caKey)
}

func pemBlock(kind string, der []byte) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: der})
}
