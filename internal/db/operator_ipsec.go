package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/netip"
	"strings"
)

type IPsecAuth string

const (
	IPsecCertificate IPsecAuth = "certificate"
	IPsecPSK         IPsecAuth = "psk"
)

type IPsec struct {
	SeGWAddress      string
	SeGWID           string
	LocalID          string
	Auth             IPsecAuth
	Certificate      string
	OperatorCA       string
	PSK              string
	InnerIPv4        netip.Addr
	InnerIPv6        netip.Addr
	OperatorNetworks []netip.Prefix
}

func insertIPsec(ctx context.Context, tx querier, operatorID int64, p *IPsec) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM operator_ipsec WHERE operator_id = ?`, operatorID); err != nil {
		return err
	}

	if p == nil {
		return nil
	}

	var certificateID sql.NullInt64

	if p.Auth == IPsecCertificate {
		var hasChain bool

		err := tx.QueryRowContext(ctx, `SELECT id, chain IS NOT NULL FROM certificates WHERE name = ?`, p.Certificate).
			Scan(&certificateID, &hasChain)

		switch {
		case errors.Is(err, sql.ErrNoRows):
			return fmt.Errorf("%w: %s", ErrNoCertificate, p.Certificate)
		case err != nil:
			return err
		case !hasChain:
			return fmt.Errorf("%w: %s", ErrCSRPending, p.Certificate)
		}
	}

	if _, err := tx.ExecContext(ctx, `INSERT INTO operator_ipsec (operator_id, segw_address, segw_id, local_id, auth,
		certificate_id, operator_ca, psk, inner_ipv4, inner_ipv6) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		operatorID, p.SeGWAddress, nullableString(p.SeGWID), nullableString(p.LocalID), p.Auth, certificateID,
		nullableString(p.OperatorCA), nullableString(p.PSK), nullableAddr(p.InnerIPv4), nullableAddr(p.InnerIPv6)); err != nil {
		if strings.Contains(err.Error(), "inner_ipv") {
			return operatorError(err, "IPsec inner address "+innerAddresses(p))
		}

		return err
	}

	for _, n := range p.OperatorNetworks {
		if _, err := tx.ExecContext(ctx, `INSERT INTO operator_ipsec_networks (operator_id, prefix) VALUES (?, ?)`,
			operatorID, n.String()); err != nil {
			return operatorError(err, "IPsec operator network "+n.String())
		}
	}

	return checkIPsecOverlaps(ctx, tx, operatorID)
}

func innerAddresses(p *IPsec) string {
	var out []string

	for _, a := range []netip.Addr{p.InnerIPv4, p.InnerIPv6} {
		if a.IsValid() {
			out = append(out, a.String())
		}
	}

	return strings.Join(out, " or ")
}

func nullableAddr(a netip.Addr) any {
	if !a.IsValid() {
		return nil
	}

	return a.String()
}

type ipsecRange struct {
	operator string
	prefix   netip.Prefix
	kind     string
}

const (
	rangeNetwork = "network"
	rangeInner   = "inner"
	rangeSeGW    = "segw"
)

func checkIPsecOverlaps(ctx context.Context, tx querier, operatorID int64) error {
	var mine, others []ipsecRange

	add := func(id int64, r ipsecRange) {
		if id == operatorID {
			mine = append(mine, r)
		} else {
			others = append(others, r)
		}
	}

	if err := each(ctx, tx, `SELECT n.operator_id, o.name, n.prefix FROM operator_ipsec_networks n
		JOIN operators o ON o.id = n.operator_id ORDER BY o.name, n.id`, func(s scanner) error {
		var (
			id         int64
			name, text string
		)

		if err := s.Scan(&id, &name, &text); err != nil {
			return err
		}

		p, err := netip.ParsePrefix(text)
		if err != nil {
			return err
		}

		add(id, ipsecRange{operator: name, prefix: p, kind: rangeNetwork})

		return nil
	}); err != nil {
		return err
	}

	if err := each(ctx, tx, `SELECT i.operator_id, o.name, i.inner_ipv4, i.inner_ipv6, i.segw_address FROM operator_ipsec i
		JOIN operators o ON o.id = i.operator_id ORDER BY o.name`, func(s scanner) error {
		var (
			id         int64
			name, segw string
			ipv4, ipv6 sql.NullString
		)

		if err := s.Scan(&id, &name, &ipv4, &ipv6, &segw); err != nil {
			return err
		}

		if a, err := netip.ParseAddr(segw); err == nil {
			add(id, ipsecRange{operator: name, prefix: netip.PrefixFrom(a, a.BitLen()), kind: rangeSeGW})
		}

		for _, text := range []sql.NullString{ipv4, ipv6} {
			if !text.Valid {
				continue
			}

			a, err := netip.ParseAddr(text.String)
			if err != nil {
				return err
			}

			add(id, ipsecRange{operator: name, prefix: netip.PrefixFrom(a, a.BitLen()), kind: rangeInner})
		}

		return nil
	}); err != nil {
		return err
	}

	for _, m := range mine {
		for _, o := range others {
			if (m.kind != rangeNetwork && o.kind != rangeNetwork) || !m.prefix.Overlaps(o.prefix) {
				continue
			}

			return fmt.Errorf("%w: %s overlaps %s of operator %s", ErrOverlap, m.describe(), o.describe(), o.operator)
		}
	}

	return nil
}

func (r ipsecRange) describe() string {
	switch r.kind {
	case rangeInner:
		return "IPsec inner address " + r.prefix.Addr().String()
	case rangeSeGW:
		return "IPsec SeGW address " + r.prefix.Addr().String()
	}

	return "IPsec operator network " + r.prefix.String()
}

func loadIPsec(ctx context.Context, q querier, byID map[int64]*Operator) error {
	if err := each(ctx, q, `SELECT i.operator_id, i.segw_address, i.segw_id, i.local_id, i.auth, c.name, i.operator_ca,
		i.psk, i.inner_ipv4, i.inner_ipv6 FROM operator_ipsec i LEFT JOIN certificates c ON c.id = i.certificate_id`,
		func(s scanner) error {
			var (
				id                                                   int64
				p                                                    IPsec
				segwID, localID, cert, ca, psk, innerIPv4, innerIPv6 sql.NullString
			)

			if err := s.Scan(&id, &p.SeGWAddress, &segwID, &localID, &p.Auth, &cert, &ca, &psk, &innerIPv4,
				&innerIPv6); err != nil {
				return err
			}

			p.SeGWID, p.LocalID, p.Certificate, p.OperatorCA, p.PSK = segwID.String, localID.String, cert.String,
				ca.String, psk.String

			var err error

			if p.InnerIPv4, err = parseNullAddr(innerIPv4); err != nil {
				return err
			}

			if p.InnerIPv6, err = parseNullAddr(innerIPv6); err != nil {
				return err
			}

			if o := byID[id]; o != nil {
				o.IPsec = &p
			}

			return nil
		}); err != nil {
		return err
	}

	return each(ctx, q, `SELECT operator_id, prefix FROM operator_ipsec_networks ORDER BY id`, func(s scanner) error {
		var (
			id   int64
			text string
		)

		if err := s.Scan(&id, &text); err != nil {
			return err
		}

		p, err := netip.ParsePrefix(text)
		if err != nil {
			return err
		}

		if o := byID[id]; o != nil && o.IPsec != nil {
			o.IPsec.OperatorNetworks = append(o.IPsec.OperatorNetworks, p)
		}

		return nil
	})
}

func parseNullAddr(s sql.NullString) (netip.Addr, error) {
	if !s.Valid {
		return netip.Addr{}, nil
	}

	return netip.ParseAddr(s.String)
}
