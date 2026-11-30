package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/netip"

	"github.com/mattn/go-sqlite3"
)

const AnyRadioRef = "any"

// TS 36.300 clause 4.6.2
// TS 38.300 clause 4.10.2.3
type AllowedRadio struct {
	ID          int64
	AnyRadio    bool
	GlobalENBID *GlobalENBID
	GlobalGNBID *GlobalGNBID
	Addresses   []netip.Prefix
	PLMNs       []PLMN
	TACs        []uint32
}

func (r AllowedRadio) Ref() string {
	switch {
	case r.AnyRadio:
		return AnyRadioRef
	case r.GlobalENBID != nil:
		return r.GlobalENBID.Ref()
	case r.GlobalGNBID != nil:
		return r.GlobalGNBID.Ref()
	default:
		return ""
	}
}

var errNoIdentity = errors.New("an allowed radio is any radio, or has exactly one Global eNB ID or Global gNB ID")

func (d *DB) CreateAllowedRadio(ctx context.Context, r AllowedRadio) (id int64, err error) {
	ctx, done := d.observe(ctx, "CreateAllowedRadio", poolWrite)
	defer done(&err)

	return write(ctx, d, "create allowed radio", func(tx querier) (int64, error) {
		row, err := identityRow(r)
		if err != nil {
			return 0, err
		}

		res, err := tx.ExecContext(ctx, `INSERT INTO radio_allowlist (ref, mcc, mnc, enb_id_type, node_id, bit_length)
			VALUES (?, ?, ?, ?, ?, ?)`, row...)
		if err != nil {
			if isConstraint(err, sqlite3.ErrConstraintUnique) {
				return 0, fmt.Errorf("%w: radio %s", ErrDuplicate, r.Ref())
			}

			return 0, err
		}

		id, err := res.LastInsertId()
		if err != nil {
			return 0, err
		}

		return id, insertAllowedRadioParts(ctx, tx, id, r)
	})
}

func (d *DB) UpdateAllowedRadio(ctx context.Context, r AllowedRadio) (err error) {
	ctx, done := d.observe(ctx, "UpdateAllowedRadio", poolWrite)
	defer done(&err)

	return d.exec(ctx, "update allowed radio", func(tx querier) error {
		var id int64
		if err := tx.QueryRowContext(ctx, `SELECT id FROM radio_allowlist WHERE ref = ?`, r.Ref()).Scan(&id); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}

			return err
		}

		for _, q := range []string{
			`DELETE FROM radio_allowlist_addresses WHERE radio_id = ?`,
			`DELETE FROM radio_allowlist_plmns WHERE radio_id = ?`,
			`DELETE FROM radio_allowlist_tacs WHERE radio_id = ?`,
		} {
			if _, err := tx.ExecContext(ctx, q, id); err != nil {
				return err
			}
		}

		return insertAllowedRadioParts(ctx, tx, id, r)
	})
}

func (d *DB) DeleteAllowedRadio(ctx context.Context, ref string) (err error) {
	ctx, done := d.observe(ctx, "DeleteAllowedRadio", poolWrite)
	defer done(&err)

	return d.exec(ctx, "delete allowed radio", func(tx querier) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM radio_allowlist WHERE ref = ?`, ref)
		if err != nil {
			return err
		}

		return checkAffected(res)
	})
}

func (d *DB) GetAllowedRadio(ctx context.Context, ref string) (_ AllowedRadio, err error) {
	ctx, done := d.observe(ctx, "GetAllowedRadio", poolRead)
	defer done(&err)

	list, err := d.readAllowlist(ctx, `WHERE ref = ?`, ref)
	if err != nil {
		return AllowedRadio{}, fmt.Errorf("get allowed radio: %w", err)
	}

	if len(list) == 0 {
		return AllowedRadio{}, ErrNotFound
	}

	return list[0], nil
}

func (d *DB) ListAllowedRadios(ctx context.Context) (_ []AllowedRadio, err error) {
	ctx, done := d.observe(ctx, "ListAllowedRadios", poolRead)
	defer done(&err)

	list, err := d.readAllowlist(ctx, `ORDER BY ref != 'any', ref`)
	if err != nil {
		return nil, fmt.Errorf("list allowed radios: %w", err)
	}

	return list, nil
}

func identityRow(r AllowedRadio) ([]any, error) {
	switch {
	case r.AnyRadio && r.GlobalENBID == nil && r.GlobalGNBID == nil:
		return []any{AnyRadioRef, nil, nil, nil, nil, nil}, nil
	case r.AnyRadio:
		return nil, fmt.Errorf("%w: %w", ErrInvalid, errNoIdentity)
	case r.GlobalENBID != nil && r.GlobalGNBID == nil:
		e := r.GlobalENBID
		return []any{e.Ref(), e.PLMN.MCC, e.PLMN.MNC, e.Type, e.ID, nil}, nil
	case r.GlobalGNBID != nil && r.GlobalENBID == nil:
		g := r.GlobalGNBID
		return []any{g.Ref(), g.PLMN.MCC, g.PLMN.MNC, nil, g.ID, g.Length}, nil
	default:
		return nil, fmt.Errorf("%w: %w", ErrInvalid, errNoIdentity)
	}
}

func insertAllowedRadioParts(ctx context.Context, tx querier, id int64, r AllowedRadio) error {
	for _, p := range r.Addresses {
		if _, err := tx.ExecContext(ctx, `INSERT INTO radio_allowlist_addresses (radio_id, prefix) VALUES (?, ?)`, id,
			p.Masked().String()); err != nil {
			return duplicatePart(err, "address "+p.String())
		}
	}

	for _, p := range r.PLMNs {
		if _, err := tx.ExecContext(ctx, `INSERT INTO radio_allowlist_plmns (radio_id, mcc, mnc) VALUES (?, ?, ?)`, id,
			p.MCC, p.MNC); err != nil {
			return duplicatePart(err, "PLMN "+p.String())
		}
	}

	for _, tac := range r.TACs {
		if _, err := tx.ExecContext(ctx, `INSERT INTO radio_allowlist_tacs (radio_id, tac) VALUES (?, ?)`, id, tac); err != nil {
			return duplicatePart(err, fmt.Sprintf("TAC %06x", tac))
		}
	}

	return nil
}

func duplicatePart(err error, what string) error {
	if isConstraint(err, sqlite3.ErrConstraintUnique) {
		return fmt.Errorf("%w: %s", ErrDuplicate, what)
	}

	return err
}

func (d *DB) readAllowlist(ctx context.Context, where string, args ...any) ([]AllowedRadio, error) {
	tx, err := d.reader().BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}

	defer func() { _ = tx.Rollback() }()

	list := []AllowedRadio{}
	byID := map[int64]int{}

	if err := each(ctx, tx, `SELECT id, ref, mcc, mnc, enb_id_type, node_id, bit_length FROM radio_allowlist `+where,
		func(s scanner) error {
			var (
				r         AllowedRadio
				ref       string
				mcc, mnc  sql.NullString
				enbIDType sql.NullString
				nodeID    sql.NullInt64
				bitLength sql.NullInt64
			)

			if err := s.Scan(&r.ID, &ref, &mcc, &mnc, &enbIDType, &nodeID, &bitLength); err != nil {
				return err
			}

			plmn := PLMN{MCC: mcc.String, MNC: mnc.String}

			switch {
			case ref == AnyRadioRef:
				r.AnyRadio = true
			case enbIDType.Valid:
				r.GlobalENBID = &GlobalENBID{PLMN: plmn, Type: ENBIDType(enbIDType.String), ID: uint32(nodeID.Int64)}
			default:
				r.GlobalGNBID = &GlobalGNBID{PLMN: plmn, ID: uint32(nodeID.Int64), Length: int(bitLength.Int64)}
			}

			byID[r.ID] = len(list)
			list = append(list, r)

			return nil
		}, args...); err != nil {
		return nil, err
	}

	if len(list) == 0 {
		return list, nil
	}

	at := func(id int64) *AllowedRadio {
		if i, ok := byID[id]; ok {
			return &list[i]
		}

		return nil
	}

	if err := each(ctx, tx, `SELECT radio_id, prefix FROM radio_allowlist_addresses ORDER BY id`, func(s scanner) error {
		var (
			id     int64
			prefix string
		)

		if err := s.Scan(&id, &prefix); err != nil {
			return err
		}

		p, err := netip.ParsePrefix(prefix)
		if err != nil {
			return fmt.Errorf("allowed radio address %q: %w", prefix, err)
		}

		if r := at(id); r != nil {
			r.Addresses = append(r.Addresses, p)
		}

		return nil
	}); err != nil {
		return nil, err
	}

	if err := each(ctx, tx, `SELECT radio_id, mcc, mnc FROM radio_allowlist_plmns ORDER BY id`, func(s scanner) error {
		var (
			id int64
			p  PLMN
		)

		if err := s.Scan(&id, &p.MCC, &p.MNC); err != nil {
			return err
		}

		if r := at(id); r != nil {
			r.PLMNs = append(r.PLMNs, p)
		}

		return nil
	}); err != nil {
		return nil, err
	}

	if err := each(ctx, tx, `SELECT radio_id, tac FROM radio_allowlist_tacs ORDER BY tac`, func(s scanner) error {
		var (
			id  int64
			tac uint32
		)

		if err := s.Scan(&id, &tac); err != nil {
			return err
		}

		if r := at(id); r != nil {
			r.TACs = append(r.TACs, tac)
		}

		return nil
	}); err != nil {
		return nil, err
	}

	return list, nil
}
