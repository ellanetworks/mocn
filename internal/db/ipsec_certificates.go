package db

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/ellanetworks/mocn/internal/encryption"
)

type CertificateOrigin string

const (
	CertificateImported  CertificateOrigin = "imported"
	CertificateGenerated CertificateOrigin = "generated"
)

type OperatorCertificate struct {
	Origin        CertificateOrigin
	PrivateKey    []byte
	Chain         string
	CSRPrivateKey []byte
	CSR           string
}

func (c OperatorCertificate) empty() bool { return c.Chain == "" && c.CSR == "" }

func (d *DB) SaveIPsecCertificate(ctx context.Context, operatorID int64, c OperatorCertificate) (err error) {
	ctx, done := d.observe(ctx, "SaveIPsecCertificate", poolWrite)
	defer done(&err)

	privateKey, err := d.sealRowSecret(c.PrivateKey, privateKeySecret.at(operatorID))
	if err != nil {
		return fmt.Errorf("save IPsec certificate: %w", err)
	}

	csrKey, err := d.sealRowSecret(c.CSRPrivateKey, csrKeySecret.at(operatorID))
	if err != nil {
		return fmt.Errorf("save IPsec certificate: %w", err)
	}

	return d.exec(ctx, "save IPsec certificate", func(tx querier) error {
		var exists bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM operators WHERE id = ?)`, operatorID).
			Scan(&exists); err != nil {
			return err
		}

		if !exists {
			return ErrNotFound
		}

		if c.empty() {
			_, err := tx.ExecContext(ctx, `DELETE FROM operator_ipsec_certificates WHERE operator_id = ?`, operatorID)
			return err
		}

		var origin any
		if c.Chain != "" {
			origin = string(c.Origin)
		}

		_, err := tx.ExecContext(ctx, `INSERT INTO operator_ipsec_certificates
			(operator_id, origin, private_key, chain, csr_private_key, csr) VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT (operator_id) DO UPDATE SET origin = excluded.origin, private_key = excluded.private_key,
			chain = excluded.chain, csr_private_key = excluded.csr_private_key, csr = excluded.csr`,
			operatorID, origin, privateKey, nullableString(c.Chain), csrKey,
			nullableString(c.CSR))

		return err
	})
}

func (d *DB) loadIPsecCertificates(ctx context.Context, q querier, byID map[int64]*Operator) error {
	return each(ctx, q, `SELECT operator_id, origin, private_key, chain, csr_private_key, csr
		FROM operator_ipsec_certificates`, func(s scanner) error {
		var (
			id                 int64
			origin, chain, csr sql.NullString
			c                  OperatorCertificate
			privateKey, csrKey []byte
		)

		if err := s.Scan(&id, &origin, &privateKey, &chain, &csrKey, &csr); err != nil {
			return err
		}

		c.Origin, c.Chain, c.CSR = CertificateOrigin(origin.String), chain.String, csr.String

		o := byID[id]

		var err error

		if c.PrivateKey, err = d.openRowSecret(o, privateKey, privateKeySecret.at(id)); err != nil {
			return err
		}

		if c.CSRPrivateKey, err = d.openRowSecret(o, csrKey, csrKeySecret.at(id)); err != nil {
			return err
		}

		if o != nil {
			o.Certificate = &c
		}

		return nil
	})
}

func (d *DB) sealRowSecret(plaintext []byte, at encryption.Location) (any, error) {
	if len(plaintext) == 0 {
		return nil, nil
	}

	return d.sealSecret(plaintext, at)
}
