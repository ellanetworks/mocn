package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/netip"
	"strings"

	"github.com/ellanetworks/mocn/internal/encryption"
)

type IPsecAuth string

const (
	IPsecCertificate IPsecAuth = "certificate"
	IPsecPSK         IPsecAuth = "psk"
)

type KeyExchange string

const (
	MLKEM768  KeyExchange = "ml-kem-768"
	MLKEM1024 KeyExchange = "ml-kem-1024"
)

type IPsec struct {
	SeGWAddress      string
	SeGWID           string
	LocalID          string
	Auth             IPsecAuth
	OperatorCA       string
	PSK              string
	InnerIPv4        netip.Addr
	InnerIPv6        netip.Addr
	OperatorNetworks []netip.Prefix
	AdditionalKE     KeyExchange
}

func (p *IPsec) Path() string {
	if p == nil {
		return ""
	}

	parts := []string{p.InnerIPv4.String(), p.InnerIPv6.String()}
	for _, n := range p.OperatorNetworks {
		parts = append(parts, n.String())
	}

	return strings.Join(parts, ",")
}

func (d *DB) insertIPsec(ctx context.Context, tx querier, operatorID int64, p *IPsec) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM operator_ipsec WHERE operator_id = ?`, operatorID); err != nil {
		return err
	}

	if p == nil {
		return nil
	}

	var psk any

	if p.PSK != "" {
		sealed, err := d.sealSecret([]byte(p.PSK), pskSecret.at(operatorID))
		if err != nil {
			return err
		}

		psk = sealed
	}

	if _, err := tx.ExecContext(ctx, `INSERT INTO operator_ipsec (operator_id, segw_address, segw_id, local_id, auth,
		operator_ca, psk, inner_ipv4, inner_ipv6, additional_key_exchange) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		operatorID, p.SeGWAddress, nullableString(p.SeGWID), nullableString(p.LocalID), p.Auth,
		nullableString(p.OperatorCA), psk, nullableAddr(p.InnerIPv4), nullableAddr(p.InnerIPv6), nullableString(string(p.AdditionalKE))); err != nil {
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

	if err := checkIPsecOverlaps(ctx, tx, operatorID); err != nil || p.Auth != IPsecPSK {
		return err
	}

	return checkPSKIdentities(ctx, tx, operatorID)
}

func checkPSKIdentities(ctx context.Context, tx querier, operatorID int64) error {
	const identities = `SELECT operator_id, lower(COALESCE(segw_id, segw_address)) AS segw,
		lower(COALESCE(local_id, '')) AS local FROM operator_ipsec WHERE auth = 'psk'`

	var segwID string

	err := tx.QueryRowContext(ctx, `SELECT a.segw FROM (`+identities+`) a JOIN (`+identities+`) b
		ON a.segw = b.segw AND a.operator_id <> b.operator_id AND (a.local = b.local OR a.local = '' OR b.local = '')
		WHERE a.operator_id = ? LIMIT 1`, operatorID).Scan(&segwID)

	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil
	case err != nil:
		return err
	}

	return fmt.Errorf("%w: a pre-shared key for SeGW ID %s, so each needs its own ipsec.local_id", ErrDuplicate, segwID)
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

func (d *DB) loadIPsec(ctx context.Context, q querier, byID map[int64]*Operator) error {
	if err := each(ctx, q, `SELECT operator_id, segw_address, segw_id, local_id, auth, operator_ca, CAST(psk AS BLOB),
		inner_ipv4, inner_ipv6, additional_key_exchange FROM operator_ipsec`,
		func(s scanner) error {
			var (
				id                                        int64
				p                                         IPsec
				psk                                       []byte
				segwID, localID, ca, innerIPv4, innerIPv6 sql.NullString
				additionalKE                              sql.NullString
			)

			if err := s.Scan(&id, &p.SeGWAddress, &segwID, &localID, &p.Auth, &ca, &psk, &innerIPv4,
				&innerIPv6, &additionalKE); err != nil {
				return err
			}

			p.SeGWID, p.LocalID, p.OperatorCA = segwID.String, localID.String, ca.String
			p.AdditionalKE = KeyExchange(additionalKE.String)

			o := byID[id]

			if len(psk) > 0 {
				plaintext, err := d.openRowSecret(o, psk, pskSecret.at(id))
				if err != nil {
					return err
				}

				p.PSK = string(plaintext)
				clear(plaintext)
			}

			var err error

			if p.InnerIPv4, err = parseNullAddr(innerIPv4); err != nil {
				return err
			}

			if p.InnerIPv6, err = parseNullAddr(innerIPv6); err != nil {
				return err
			}

			if o != nil {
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

func (d *DB) openRowSecret(o *Operator, raw []byte, at encryption.Location) ([]byte, error) {
	if len(raw) == 0 {
		return nil, nil
	}

	plaintext, err := d.openSecret(raw, at)

	switch {
	case err == nil:
		return plaintext, nil
	case errors.Is(err, encryption.ErrLocked), d.leaveOut(err):
		if o != nil && o.SecretsErr == nil {
			o.SecretsErr = fmt.Errorf("the %s of operator %s: %w", at.Column, o.Name, err)
		}

		return nil, nil
	}

	return nil, fmt.Errorf("decrypt the %s.%s of operator %s: %w", at.Table, at.Column, at.Row, err)
}
