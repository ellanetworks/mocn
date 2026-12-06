package db

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/mattn/go-sqlite3"
)

type CertificateOrigin string

const (
	CertificateImported  CertificateOrigin = "imported"
	CertificateGenerated CertificateOrigin = "generated"
)

type Certificate struct {
	ID         int64
	Name       string
	Origin     CertificateOrigin
	PrivateKey []byte
	Chain      string
	CSR        string
	Operators  []string
}

func (d *DB) CreateCertificate(ctx context.Context, c Certificate) (id int64, err error) {
	ctx, done := d.observe(ctx, "CreateCertificate", poolWrite)
	defer done(&err)

	return write(ctx, d, "create certificate", func(tx querier) (int64, error) {
		res, err := tx.ExecContext(ctx, `INSERT INTO certificates (name, origin, private_key, chain, csr) VALUES (?, ?, ?, ?, ?)`,
			c.Name, c.Origin, c.PrivateKey, nullableString(c.Chain), nullableString(c.CSR))
		if err != nil {
			if isConstraint(err, sqlite3.ErrConstraintUnique) {
				return 0, fmt.Errorf("%w: certificate %s", ErrDuplicate, c.Name)
			}

			return 0, err
		}

		return res.LastInsertId()
	})
}

func (d *DB) UpdateCertificateChain(ctx context.Context, name, chain string) (err error) {
	ctx, done := d.observe(ctx, "UpdateCertificateChain", poolWrite)
	defer done(&err)

	return d.exec(ctx, "update certificate chain", func(tx querier) error {
		res, err := tx.ExecContext(ctx, `UPDATE certificates SET chain = ? WHERE name = ?`, chain, name)
		if err != nil {
			return err
		}

		return checkAffected(res)
	})
}

func (d *DB) DeleteCertificate(ctx context.Context, name string) (err error) {
	ctx, done := d.observe(ctx, "DeleteCertificate", poolWrite)
	defer done(&err)

	return d.exec(ctx, "delete certificate", func(tx querier) error {
		var users []string

		if err := each(ctx, tx, `SELECT o.name FROM operator_ipsec i JOIN operators o ON o.id = i.operator_id
			JOIN certificates c ON c.id = i.certificate_id WHERE c.name = ? ORDER BY o.name`, func(s scanner) error {
			var u string
			if err := s.Scan(&u); err != nil {
				return err
			}

			users = append(users, u)

			return nil
		}, name); err != nil {
			return err
		}

		if len(users) > 0 {
			return fmt.Errorf("%w: %s", ErrInUse, strings.Join(users, ", "))
		}

		res, err := tx.ExecContext(ctx, `DELETE FROM certificates WHERE name = ?`, name)
		if err != nil {
			return err
		}

		return checkAffected(res)
	})
}

func (d *DB) GetCertificate(ctx context.Context, name string) (_ Certificate, err error) {
	ctx, done := d.observe(ctx, "GetCertificate", poolRead)
	defer done(&err)

	list, err := d.readCertificates(ctx, `WHERE name = ?`, name)
	if err != nil {
		return Certificate{}, fmt.Errorf("get certificate: %w", err)
	}

	if len(list) == 0 {
		return Certificate{}, ErrNotFound
	}

	return list[0], nil
}

func (d *DB) ListCertificates(ctx context.Context) (_ []Certificate, err error) {
	ctx, done := d.observe(ctx, "ListCertificates", poolRead)
	defer done(&err)

	list, err := d.readCertificates(ctx, `ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("list certificates: %w", err)
	}

	return list, nil
}

func (d *DB) readCertificates(ctx context.Context, where string, args ...any) ([]Certificate, error) {
	sqlTx, err := d.reader().BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}

	defer func() { _ = sqlTx.Rollback() }()

	list := []Certificate{}
	byID := map[int64]int{}

	err = each(ctx, sqlTx, `SELECT id, name, origin, private_key, chain, csr FROM certificates `+where,
		func(s scanner) error {
			var (
				c          Certificate
				chain, csr sql.NullString
			)

			if err := s.Scan(&c.ID, &c.Name, &c.Origin, &c.PrivateKey, &chain, &csr); err != nil {
				return err
			}

			c.Chain, c.CSR, c.Operators = chain.String, csr.String, []string{}
			byID[c.ID] = len(list)
			list = append(list, c)

			return nil
		}, args...)
	if err != nil {
		return nil, err
	}

	err = each(ctx, sqlTx, `SELECT i.certificate_id, o.name FROM operator_ipsec i JOIN operators o ON o.id = i.operator_id
		WHERE i.certificate_id IS NOT NULL ORDER BY o.name`, func(s scanner) error {
		var (
			id   int64
			name string
		)

		if err := s.Scan(&id, &name); err != nil {
			return err
		}

		if i, ok := byID[id]; ok {
			list[i].Operators = append(list[i].Operators, name)
		}

		return nil
	})
	if err != nil {
		return nil, err
	}

	return list, nil
}
