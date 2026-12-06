package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ellanetworks/mocn/internal/db"
	"github.com/ellanetworks/mocn/internal/pki"
)

const (
	maxCertificateBody       = 64 << 10
	maxCertificateNameLength = 64
	maxCertificateSANs       = 16
)

type certificateStore interface {
	ListCertificates(ctx context.Context) ([]db.Certificate, error)
	GetCertificate(ctx context.Context, name string) (db.Certificate, error)
	CreateCertificate(ctx context.Context, c db.Certificate) (int64, error)
	UpdateCertificateChain(ctx context.Context, name, chain string) error
	DeleteCertificate(ctx context.Context, name string) error
}

type Certificate struct {
	Name       string     `json:"name"`
	Origin     string     `json:"origin"`
	Subject    string     `json:"subject"`
	SANs       []string   `json:"sans"`
	NotAfter   *time.Time `json:"not_after"`
	CSRPending bool       `json:"csr_pending"`
	Warnings   []string   `json:"warnings"`
	Operators  []string   `json:"operators"`
	Chain      string     `json:"chain,omitempty"`
	CSR        string     `json:"csr,omitempty"`
}

type ListCertificatesResponse struct {
	Items      []Certificate `json:"items"`
	Page       int           `json:"page"`
	PerPage    int           `json:"per_page"`
	TotalCount int           `json:"total_count"`
}

type CreateCertificateParams struct {
	Name             string   `json:"name"`
	CertificateChain string   `json:"certificate_chain,omitempty"`
	PrivateKey       string   `json:"private_key,omitempty"`
	Subject          string   `json:"subject,omitempty"`
	SANs             []string `json:"sans,omitempty"`
}

type UpdateCertificateChainParams struct {
	CertificateChain string `json:"certificate_chain"`
}

func listCertificates(cfg Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page, perPage, ok := pagination(w, r, cfg)
		if !ok {
			return
		}

		list, err := cfg.Certificates.ListCertificates(r.Context())
		if err != nil {
			writeError(r.Context(), w, http.StatusInternalServerError, "Failed to list the certificates", err, cfg.Logger)
			return
		}

		all := make([]Certificate, 0, len(list))

		for _, c := range list {
			resp, err := certificateResponse(c, false)
			if err != nil {
				writeError(r.Context(), w, http.StatusInternalServerError, "Failed to list the certificates", err, cfg.Logger)
				return
			}

			all = append(all, resp)
		}

		resp := ListCertificatesResponse{Items: pageOf(all, page, perPage), Page: page, PerPage: perPage, TotalCount: len(all)}
		writeResponse(r.Context(), w, resp, http.StatusOK, cfg.Logger)
	})
}

func getCertificate(cfg Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := cfg.Certificates.GetCertificate(r.Context(), r.PathValue("name"))
		if err != nil {
			writeCertificateError(w, r, cfg, err, "Failed to get the certificate")
			return
		}

		writeCertificate(w, r, cfg, c, http.StatusOK)
	})
}

func createCertificate(a *auth) http.Handler {
	cfg := a.cfg

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var params CreateCertificateParams
		if !decodeLimited(w, r, &params, cfg, maxCertificateBody) {
			return
		}

		c, err := certificateOf(params, cfg.Now())
		if err != nil {
			writeCertificateError(w, r, cfg, err, "Failed to create the certificate")
			return
		}

		if c.ID, err = cfg.Certificates.CreateCertificate(r.Context(), c); err != nil {
			writeCertificateError(w, r, cfg, err, "Failed to create the certificate")
			return
		}

		resp, err := certificateResponse(c, true)
		if err != nil {
			writeError(r.Context(), w, http.StatusInternalServerError, "Failed to create the certificate", err, cfg.Logger)
			return
		}

		details := fmt.Sprintf("Certificate %s generated, with a CSR for %s", c.Name, resp.Subject)
		if resp.NotAfter != nil {
			details = fmt.Sprintf("Certificate %s imported: %s, expires %s", c.Name, resp.Subject, resp.NotAfter.Format(time.RFC3339))
		}

		p, _ := principalFrom(r.Context())
		a.audit(r, "create_certificate", p.Email, details)
		writeResponse(r.Context(), w, resp, http.StatusCreated, cfg.Logger)
	})
}

func updateCertificateChain(a *auth) http.Handler {
	cfg := a.cfg

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var params UpdateCertificateChainParams
		if !decodeLimited(w, r, &params, cfg, maxCertificateBody) {
			return
		}

		c, err := cfg.Certificates.GetCertificate(r.Context(), r.PathValue("name"))
		if err != nil {
			writeCertificateError(w, r, cfg, err, "Failed to get the certificate")
			return
		}

		if c.Chain, err = checkedChain(params.CertificateChain, c.PrivateKey, cfg.Now()); err != nil {
			writeCertificateError(w, r, cfg, err, "Failed to update the certificate chain")
			return
		}

		if err := cfg.Certificates.UpdateCertificateChain(r.Context(), c.Name, c.Chain); err != nil {
			writeCertificateError(w, r, cfg, err, "Failed to update the certificate chain")
			return
		}

		resp, err := certificateResponse(c, true)
		if err != nil {
			writeError(r.Context(), w, http.StatusInternalServerError, "Failed to update the certificate chain", err, cfg.Logger)
			return
		}

		p, _ := principalFrom(r.Context())
		a.audit(r, "update_certificate_chain", p.Email, fmt.Sprintf("Certificate %s chain uploaded: %s, expires %s",
			c.Name, resp.Subject, resp.NotAfter.Format(time.RFC3339)))
		writeResponse(r.Context(), w, resp, http.StatusOK, cfg.Logger)
	})
}

func deleteCertificate(a *auth) http.Handler {
	cfg := a.cfg

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")

		if err := cfg.Certificates.DeleteCertificate(r.Context(), name); err != nil {
			writeCertificateError(w, r, cfg, err, "Failed to delete the certificate")
			return
		}

		p, _ := principalFrom(r.Context())
		a.audit(r, "delete_certificate", p.Email, "Certificate "+name+" deleted")
		writeResponse(r.Context(), w, successResponse{Message: "Certificate deleted"}, http.StatusOK, cfg.Logger)
	})
}

func certificateOf(params CreateCertificateParams, now time.Time) (db.Certificate, error) {
	c := db.Certificate{Name: strings.TrimSpace(params.Name)}

	switch {
	case c.Name == "":
		return db.Certificate{}, fmt.Errorf("%w: name is required", pki.ErrInvalid)
	case utf8.RuneCountInString(c.Name) > maxCertificateNameLength:
		return db.Certificate{}, fmt.Errorf("%w: name must be at most %d characters", pki.ErrInvalid, maxCertificateNameLength)
	case len(params.SANs) > maxCertificateSANs:
		return db.Certificate{}, fmt.Errorf("%w: sans must have at most %d entries", pki.ErrInvalid, maxCertificateSANs)
	}

	imported := params.CertificateChain != "" || params.PrivateKey != ""
	generated := params.Subject != "" || len(params.SANs) > 0

	switch {
	case imported && generated:
		return db.Certificate{}, fmt.Errorf("%w: give certificate_chain and private_key to import, or subject and sans to generate, not both",
			pki.ErrInvalid)
	case imported:
		_, key, err := pki.ParsePrivateKey(params.PrivateKey)
		if err != nil {
			return db.Certificate{}, err
		}

		c.Origin, c.PrivateKey = db.CertificateImported, key
		c.Chain, err = checkedChain(params.CertificateChain, key, now)

		return c, err
	case generated:
		key, csr, err := pki.Generate(params.Subject, params.SANs)
		if err != nil {
			return db.Certificate{}, err
		}

		c.Origin, c.PrivateKey, c.CSR = db.CertificateGenerated, key, csr

		return c, nil
	default:
		return db.Certificate{}, fmt.Errorf("%w: give certificate_chain and private_key to import, or subject and sans to generate",
			pki.ErrInvalid)
	}
}

func checkedChain(text string, privateKey []byte, now time.Time) (string, error) {
	chain, err := pki.ParseChain(text)
	if err != nil {
		return "", err
	}

	pub, err := pki.PublicKey(privateKey)
	if err != nil {
		return "", err
	}

	if err := pki.Check(chain, pub, now); err != nil {
		return "", err
	}

	return pki.EncodeChain(chain), nil
}

func certificateResponse(c db.Certificate, details bool) (Certificate, error) {
	resp := Certificate{
		Name: c.Name, Origin: string(c.Origin), CSRPending: c.Chain == "", Warnings: []string{},
		Operators: append([]string{}, c.Operators...),
	}

	var info pki.Info

	if c.Chain != "" {
		chain, err := pki.ParseChain(c.Chain)
		if err != nil {
			return Certificate{}, fmt.Errorf("certificate %s: %w", c.Name, err)
		}

		info = pki.ChainInfo(chain)
		resp.Warnings = pki.Warnings(chain[0])
	} else {
		var err error
		if info, err = pki.CSRInfo(c.CSR); err != nil {
			return Certificate{}, fmt.Errorf("certificate %s: %w", c.Name, err)
		}
	}

	resp.Subject, resp.SANs, resp.NotAfter = info.Subject, info.SANs, info.NotAfter

	if details {
		resp.Chain, resp.CSR = c.Chain, c.CSR
	}

	return resp, nil
}

func writeCertificate(w http.ResponseWriter, r *http.Request, cfg Config, c db.Certificate, status int) {
	resp, err := certificateResponse(c, true)
	if err != nil {
		writeError(r.Context(), w, http.StatusInternalServerError, "Failed to read the certificate", err, cfg.Logger)
		return
	}

	writeResponse(r.Context(), w, resp, status, cfg.Logger)
}

func writeCertificateError(w http.ResponseWriter, r *http.Request, cfg Config, err error, message string) {
	switch {
	case errors.Is(err, pki.ErrInvalid):
		writeError(r.Context(), w, http.StatusBadRequest, capitalize(strings.TrimPrefix(err.Error(), pki.ErrInvalid.Error()+": ")),
			nil, cfg.Logger)
	case errors.Is(err, db.ErrNotFound):
		writeError(r.Context(), w, http.StatusNotFound, "Certificate not found", nil, cfg.Logger)
	case errors.Is(err, db.ErrDuplicate):
		writeError(r.Context(), w, http.StatusConflict, "A certificate with this name already exists", err, cfg.Logger)
	case errors.Is(err, db.ErrInUse):
		_, users, _ := strings.Cut(err.Error(), db.ErrInUse.Error()+": ")
		writeError(r.Context(), w, http.StatusConflict, "The certificate is used by operators "+users, nil, cfg.Logger)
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
