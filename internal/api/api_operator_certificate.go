package api

import (
	"context"
	"crypto"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/ellanetworks/mocn/internal/db"
	"github.com/ellanetworks/mocn/internal/pki"
)

const (
	maxCertificateBody = 64 << 10
	maxCertificateSANs = 16
)

var (
	errNoCertificate = errors.New("no certificate")
	errNoCSR         = errors.New("no pending CSR")
)

type certificateStore interface {
	SaveIPsecCertificate(ctx context.Context, operatorID int64, c db.OperatorCertificate) error
}

type IPsecCertificate struct {
	Origin   string    `json:"origin"`
	Subject  string    `json:"subject"`
	SANs     []string  `json:"sans"`
	NotAfter time.Time `json:"not_after"`
	Warnings []string  `json:"warnings"`
	Chain    string    `json:"chain,omitempty"`
}

type IPsecCSR struct {
	Subject string   `json:"subject"`
	SANs    []string `json:"sans"`
	CSR     string   `json:"csr,omitempty"`
}

type InstallCertificateParams struct {
	CertificateChain string `json:"certificate_chain"`
	PrivateKey       string `json:"private_key,omitempty"`
}

type CreateCSRParams struct {
	Subject string   `json:"subject"`
	SANs    []string `json:"sans"`
}

func getIPsecCertificate(cfg Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		o, ok := lookupOperator(w, r, cfg)
		if !ok {
			return
		}

		if o.Certificate == nil || o.Certificate.Chain == "" {
			writeCertificateError(w, r, cfg, errNoCertificate, "")
			return
		}

		writeIPsecCertificate(w, r, cfg, *o.Certificate, http.StatusOK)
	})
}

func installIPsecCertificate(a *auth) http.Handler {
	cfg := a.cfg

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var params InstallCertificateParams
		if !decodeLimited(w, r, &params, cfg, maxCertificateBody) {
			return
		}

		o, ok := lookupOperatorSecrets(w, r, cfg)
		if !ok {
			return
		}

		cur := db.OperatorCertificate{}
		if o.Certificate != nil {
			cur = *o.Certificate
		}

		next, signed, err := installed(cur, params, cfg.Now())
		if err == nil {
			err = checkLocalID(o.IPsec, &next)
		}

		if err != nil {
			writeCertificateError(w, r, cfg, err, "Failed to install the certificate")
			return
		}

		if err := cfg.Certificates.SaveIPsecCertificate(r.Context(), o.ID, next); err != nil {
			writeCertificateError(w, r, cfg, err, "Failed to install the certificate")
			return
		}

		resp, err := ipsecCertificateResponse(next, true)
		if err != nil {
			writeError(r.Context(), w, http.StatusInternalServerError, "Failed to install the certificate", err, cfg.Logger)
			return
		}

		how := "imported"
		if signed {
			how = "signed"
		}

		p, _ := principalFrom(r.Context())
		a.audit(r, "install_operator_ipsec_certificate", p.Email, fmt.Sprintf("Operator %s IPsec certificate %s: %s, expires %s",
			o.Name, how, resp.Subject, resp.NotAfter.Format(time.RFC3339)))
		writeResponse(r.Context(), w, resp, http.StatusOK, cfg.Logger)
	})
}

func installed(cur db.OperatorCertificate, params InstallCertificateParams, now time.Time) (db.OperatorCertificate,
	bool, error,
) {
	chain, err := pki.ParseChain(params.CertificateChain)
	if err != nil {
		return cur, false, err
	}

	next, signed := cur, false

	switch {
	case params.PrivateKey != "":
		_, key, err := pki.ParsePrivateKey(params.PrivateKey)
		if err != nil {
			return cur, false, err
		}

		next.Origin, next.PrivateKey = db.CertificateImported, key
	case matches(chain[0], cur.CSRPrivateKey):
		next.Origin, next.PrivateKey, next.CSRPrivateKey, next.CSR = db.CertificateGenerated, cur.CSRPrivateKey, nil, ""
		signed = true
	case matches(chain[0], cur.PrivateKey):
		signed = next.Origin == db.CertificateGenerated
	case cur.CSRPrivateKey == nil && cur.PrivateKey == nil:
		return cur, false, fmt.Errorf("%w: give private_key, or generate a CSR first", pki.ErrInvalid)
	default:
		return cur, false, fmt.Errorf("%w: the certificate does not match the pending CSR or the installed certificate",
			pki.ErrInvalid)
	}

	pub, err := pki.PublicKey(next.PrivateKey)
	if err != nil {
		return cur, false, err
	}

	if err := pki.Check(chain, pub, now); err != nil {
		return cur, false, err
	}

	next.Chain = pki.EncodeChain(chain)

	return next, signed, nil
}

func matches(leaf *x509.Certificate, pkcs8 []byte) bool {
	if len(pkcs8) == 0 {
		return false
	}

	pub, err := pki.PublicKey(pkcs8)
	if err != nil {
		return false
	}

	k, ok := pub.(interface{ Equal(crypto.PublicKey) bool })

	return ok && k.Equal(leaf.PublicKey)
}

func createIPsecCSR(a *auth) http.Handler {
	cfg := a.cfg

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var params CreateCSRParams
		if !decodeLimited(w, r, &params, cfg, maxCertificateBody) {
			return
		}

		o, ok := lookupOperatorSecrets(w, r, cfg)
		if !ok {
			return
		}

		if len(params.SANs) > maxCertificateSANs {
			writeCertificateError(w, r, cfg, fmt.Errorf("%w: sans must have at most %d entries", pki.ErrInvalid,
				maxCertificateSANs), "")

			return
		}

		key, csr, err := pki.Generate(params.Subject, params.SANs)
		if err != nil {
			writeCertificateError(w, r, cfg, err, "Failed to generate the CSR")
			return
		}

		next := db.OperatorCertificate{}
		if o.Certificate != nil {
			next = *o.Certificate
		}

		next.CSRPrivateKey, next.CSR = key, csr

		if err := cfg.Certificates.SaveIPsecCertificate(r.Context(), o.ID, next); err != nil {
			writeCertificateError(w, r, cfg, err, "Failed to generate the CSR")
			return
		}

		resp, err := ipsecCSRResponse(csr, true)
		if err != nil {
			writeError(r.Context(), w, http.StatusInternalServerError, "Failed to generate the CSR", err, cfg.Logger)
			return
		}

		p, _ := principalFrom(r.Context())
		a.audit(r, "create_operator_ipsec_csr", p.Email, fmt.Sprintf("Operator %s IPsec CSR generated for %s", o.Name,
			resp.Subject))
		writeResponse(r.Context(), w, resp, http.StatusCreated, cfg.Logger)
	})
}

func getIPsecCSR(cfg Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		o, ok := lookupOperator(w, r, cfg)
		if !ok {
			return
		}

		if o.Certificate == nil || o.Certificate.CSR == "" {
			writeCertificateError(w, r, cfg, errNoCSR, "")
			return
		}

		resp, err := ipsecCSRResponse(o.Certificate.CSR, true)
		if err != nil {
			writeError(r.Context(), w, http.StatusInternalServerError, "Failed to read the CSR", err, cfg.Logger)
			return
		}

		writeResponse(r.Context(), w, resp, http.StatusOK, cfg.Logger)
	})
}

func deleteIPsecCSR(a *auth) http.Handler {
	cfg := a.cfg

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		o, ok := lookupOperatorSecrets(w, r, cfg)
		if !ok {
			return
		}

		if o.Certificate == nil || o.Certificate.CSR == "" {
			writeCertificateError(w, r, cfg, errNoCSR, "")
			return
		}

		next := *o.Certificate
		next.CSRPrivateKey, next.CSR = nil, ""

		if err := cfg.Certificates.SaveIPsecCertificate(r.Context(), o.ID, next); err != nil {
			writeCertificateError(w, r, cfg, err, "Failed to delete the CSR")
			return
		}

		p, _ := principalFrom(r.Context())
		a.audit(r, "delete_operator_ipsec_csr", p.Email, "Operator "+o.Name+" IPsec CSR deleted")
		writeResponse(r.Context(), w, successResponse{Message: "CSR deleted"}, http.StatusOK, cfg.Logger)
	})
}

func ipsecCertificateResponse(c db.OperatorCertificate, details bool) (IPsecCertificate, error) {
	chain, err := pki.ParseChain(c.Chain)
	if err != nil {
		return IPsecCertificate{}, err
	}

	info := pki.ChainInfo(chain)
	resp := IPsecCertificate{
		Origin: string(c.Origin), Subject: info.Subject, SANs: info.SANs, NotAfter: *info.NotAfter,
		Warnings: pki.Warnings(chain[0]),
	}

	if details {
		resp.Chain = c.Chain
	}

	return resp, nil
}

func ipsecCSRResponse(csr string, details bool) (IPsecCSR, error) {
	info, err := pki.CSRInfo(csr)
	if err != nil {
		return IPsecCSR{}, err
	}

	resp := IPsecCSR{Subject: info.Subject, SANs: info.SANs}
	if details {
		resp.CSR = csr
	}

	return resp, nil
}

func writeIPsecCertificate(w http.ResponseWriter, r *http.Request, cfg Config, c db.OperatorCertificate, status int) {
	resp, err := ipsecCertificateResponse(c, true)
	if err != nil {
		writeError(r.Context(), w, http.StatusInternalServerError, "Failed to read the certificate", err, cfg.Logger)
		return
	}

	writeResponse(r.Context(), w, resp, status, cfg.Logger)
}

func writeCertificateError(w http.ResponseWriter, r *http.Request, cfg Config, err error, message string) {
	switch {
	case errors.Is(err, errNoCertificate):
		writeError(r.Context(), w, http.StatusNotFound, "No certificate", nil, cfg.Logger)
	case errors.Is(err, errNoCSR):
		writeError(r.Context(), w, http.StatusNotFound, "No pending CSR", nil, cfg.Logger)
	case errors.Is(err, errLocalID):
		writeError(r.Context(), w, http.StatusBadRequest, err.Error(), nil, cfg.Logger)
	case errors.Is(err, pki.ErrInvalid):
		writeError(r.Context(), w, http.StatusBadRequest, capitalize(strings.TrimPrefix(err.Error(), pki.ErrInvalid.Error()+": ")),
			nil, cfg.Logger)
	case errors.Is(err, db.ErrNotFound):
		writeError(r.Context(), w, http.StatusNotFound, "Operator not found", nil, cfg.Logger)
	case errors.Is(err, db.ErrConstraintCheck):
		writeError(r.Context(), w, http.StatusBadRequest, "Invalid certificate", err, cfg.Logger)
	default:
		writeError(r.Context(), w, http.StatusInternalServerError, message, err, cfg.Logger)
	}
}

func capitalize(s string) string {
	if s == "" {
		return s
	}

	return strings.ToUpper(s[:1]) + s[1:]
}
