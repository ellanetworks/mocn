package db

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/ellanetworks/mocn/internal/encryption"
)

var resealable = []encryption.Location{jwtSecretAt, cookieKeyAt, clientSecretAt}

type ResealedValue struct {
	Table  string `json:"table"`
	Column string `json:"column"`
	Old    []byte `json:"old"`
	New    []byte `json:"new"`
}

type KeyChange struct {
	KeyringSum []byte              `json:"keyring_sum"`
	Term       uint32              `json:"term"`
	Retire     bool                `json:"retire"`
	Wrap       encryption.RootWrap `json:"wrap"`
	Keyring    []byte              `json:"keyring"`
	Upgrade    []byte              `json:"upgrade"`
	Secrets    []ResealedValue     `json:"secrets"`
}

func termBytes(term uint32) []byte {
	return binary.BigEndian.AppendUint32(nil, term)
}

func (d *DB) ChangeKeys(ctx context.Context, c KeyChange) (err error) {
	ctx, done := d.observe(ctx, "ChangeKeys", poolWrite)
	defer done(&err)

	return d.apply(ctx, "change the encryption keys", func(a *applyCtx) error { return applyChangeKeys(a, c) })
}

func applyChangeKeys(a *applyCtx, p KeyChange) error {
	if err := validWrap(p.Wrap); err != nil {
		return err
	}

	switch {
	case len(p.Keyring) == 0:
		return fmt.Errorf("%w: a key change without a keyring", ErrInvalid)
	case p.Retire && p.Upgrade != nil:
		return fmt.Errorf("%w: retiring a key leaves no upgrade entry", ErrInvalid)
	case !p.Retire && len(p.Upgrade) == 0:
		return fmt.Errorf("%w: a rotation without an upgrade entry", ErrInvalid)
	}

	st, err := readEncryptionKeys(a.ctx, a.tx)
	if err != nil {
		return err
	}

	switch {
	case !st.Initialized():
		return fmt.Errorf("%w: no keys", ErrInvalid)
	case !bytes.Equal(KeyringSum(st.Keyring), p.KeyringSum) || st.ActiveTerm+1 != p.Term:
		return ErrKeysChanged
	case !p.Retire && len(st.Wraps) != 1:
		return ErrKeyChange
	case !p.Retire && !sameWrapKey(st.Wraps[0], p.Wrap):
		return fmt.Errorf("%w: the key is %s", ErrKeysChanged, st.Wraps[0].Fingerprint)
	case p.Retire && (len(st.Wraps) < 2 || !slices.ContainsFunc(st.Wraps, func(w encryption.RootWrap) bool {
		return sameWrapKey(w, p.Wrap)
	})):
		return ErrKeysChanged
	}

	if err := reseal(a, p.Term, p.Secrets); err != nil {
		return err
	}

	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`DELETE FROM encryption_root_wraps`, nil},
		{
			`INSERT INTO encryption_root_wraps (fingerprint, key_type, mechanism, wrapped_root) VALUES (?, ?, ?, ?)`,
			[]any{p.Wrap.Fingerprint, p.Wrap.Type, p.Wrap.Mechanism, p.Wrap.Wrapped},
		},
		{`UPDATE encryption_keyring SET sealed = ?, active_term = ? WHERE id = 1`, []any{p.Keyring, p.Term}},
		{`INSERT INTO encryption_terms (term, upgrade, created_at) VALUES (?, ?, ?)`, []any{p.Term, p.Upgrade, a.now}},
	} {
		if _, err := a.tx.ExecContext(a.ctx, q.sql, q.args...); err != nil {
			return err
		}
	}

	return nil
}

func reseal(a *applyCtx, term uint32, values []ResealedValue) error {
	for _, v := range values {
		at := slices.IndexFunc(resealable, func(l encryption.Location) bool {
			return l.Table == v.Table && l.Column == v.Column
		})
		if at < 0 {
			return fmt.Errorf("%w: %s.%s is not a secret", ErrInvalid, v.Table, v.Column)
		}

		var next any = v.New

		switch got, err := encryption.Term(v.New); {
		case v.New == nil && resealable[at] != clientSecretAt:
			return fmt.Errorf("%w: the %s cannot be cleared", ErrInvalid, v.Table)
		case v.New == nil:
			next = ""
		case err != nil || got != term:
			return fmt.Errorf("%w: the %s is not encrypted under term %d", ErrInvalid, v.Table, term)
		}

		res, err := a.tx.ExecContext(a.ctx, `UPDATE `+v.Table+` SET `+v.Column+` = ? WHERE id = 1 AND `+v.Column+` = ?`,
			next, v.Old)
		if err != nil {
			return err
		}

		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return fmt.Errorf("%w: the %s changed", ErrKeysChanged, v.Table)
		}
	}

	return nil
}

func (d *DB) resealSecrets(ctx context.Context, next *encryption.Keyring) ([]ResealedValue, error) {
	var out []ResealedValue

	for _, at := range resealable {
		var value []byte

		err := d.reader().QueryRowContext(ctx, `SELECT `+at.Column+` FROM `+at.Table+` WHERE id = 1`).Scan(&value)
		if errors.Is(err, sql.ErrNoRows) || err == nil && len(value) == 0 {
			continue
		}

		if err != nil {
			return nil, err
		}

		plain, err := d.keys.Decrypt(value, at)

		switch {
		case err != nil && !d.leaveOut(err):
			return nil, fmt.Errorf("decrypt the %s: %w", at.Table, err)
		case err != nil && at == clientSecretAt:
			out = append(out, ResealedValue{Table: at.Table, Column: at.Column, Old: value})
			continue
		case err != nil:
			plain = randomSecret(secretLength)
		}

		sealed, err := next.Encrypt(plain, at)
		clear(plain)

		if err != nil {
			return nil, err
		}

		out = append(out, ResealedValue{Table: at.Table, Column: at.Column, Old: value, New: sealed})
	}

	return out, nil
}

func (d *DB) PrepareKeyChange(ctx context.Context, st EncryptionKeys, retire bool, sealed encryption.Sealed,
	next *encryption.Keyring, upgrade encryption.Upgrade,
) (_ KeyChange, err error) {
	ctx, done := d.observe(ctx, "PrepareKeyChange", poolRead)
	defer done(&err)

	if !d.unlocked() {
		return KeyChange{}, encryption.ErrLocked
	}

	secrets, err := d.resealSecrets(ctx, next)
	if err != nil {
		return KeyChange{}, err
	}

	c := KeyChange{
		KeyringSum: KeyringSum(st.Keyring), Term: upgrade.Term, Retire: retire, Wrap: sealed.Wrap,
		Keyring: sealed.Keyring, Upgrade: upgrade.Sealed, Secrets: secrets,
	}

	if retire {
		c.Upgrade = nil
	}

	return c, nil
}

func (d *DB) ForgetUpgrades(ctx context.Context, before time.Time) (err error) {
	ctx, done := d.observe(ctx, "ForgetUpgrades", poolWrite)
	defer done(&err)

	var pending int
	if err := d.reader().QueryRowContext(ctx, `SELECT count(*) FROM encryption_terms WHERE upgrade IS NOT NULL
		AND created_at < ?`, before.UnixNano()).Scan(&pending); err != nil || pending == 0 {
		return err
	}

	return d.apply(ctx, "forget the data key upgrades", func(a *applyCtx) error {
		_, err := a.tx.ExecContext(a.ctx, `UPDATE encryption_terms SET upgrade = NULL WHERE upgrade IS NOT NULL
			AND created_at < ?`, before.UnixNano())

		return err
	})
}

type ReencryptedValue struct {
	Table  string `json:"table"`
	Column string `json:"column"`
	ID     int64  `json:"id"`
	Old    []byte `json:"old"`
	New    []byte `json:"new"`
}

type reencrypt struct {
	Values []ReencryptedValue `json:"values"`
}

func applyReencrypt(a *applyCtx, p reencrypt) (int, error) {
	updated := 0

	for _, v := range p.Values {
		if !slices.Contains(rowSecrets, rowSecret{v.Table, v.Column}) {
			return 0, fmt.Errorf("%w: %s.%s holds no secret", ErrInvalid, v.Table, v.Column)
		}

		if v.New == nil {
			return 0, fmt.Errorf("%w: a re-encrypted value is empty", ErrInvalid)
		}

		if err := requireSealed(a.ctx, a.tx, v.New); err != nil {
			return 0, err
		}

		res, err := a.tx.ExecContext(a.ctx, `UPDATE `+v.Table+` SET `+v.Column+` = ? WHERE operator_id = ? AND `+
			v.Column+` = ?`, v.New, v.ID, v.Old)
		if err != nil {
			return 0, err
		}

		n, err := res.RowsAffected()
		if err != nil {
			return 0, err
		}

		updated += int(n)
	}

	return updated, nil
}

func requireSealed(ctx context.Context, q querier, v []byte) error {
	term, err := encryption.Term(v)
	if err != nil {
		return fmt.Errorf("%w: a value is not encrypted: %w", ErrInvalid, err)
	}

	var live int
	if err := q.QueryRowContext(ctx, `SELECT count(*) FROM encryption_terms WHERE term = ?`, term).
		Scan(&live); err != nil {
		return err
	}

	if live == 0 {
		return fmt.Errorf("%w: a value is encrypted under the data key term %d, which is no longer used",
			ErrKeysChanged, term)
	}

	return nil
}

func (d *DB) ReencryptStale(ctx context.Context, limit int) (stale, undecryptable int, err error) {
	ctx, done := d.observe(ctx, "ReencryptStale", poolWrite)
	defer done(&err)

	if !d.unlocked() {
		return 0, 0, encryption.ErrLocked
	}

	active, err := d.keys.ActiveTerm()
	if err != nil {
		return 0, 0, err
	}

	var batch reencrypt

	for _, s := range rowSecrets {
		if err := each(ctx, d.reader(), `SELECT operator_id, `+s.column+` FROM `+s.table+` WHERE `+s.column+
			` IS NOT NULL AND substr(`+s.column+`, 3, 4) != ? ORDER BY operator_id LIMIT ?`, func(sc scanner) error {
			v := ReencryptedValue{Table: s.table, Column: s.column}
			if err := sc.Scan(&v.ID, &v.Old); err != nil {
				return err
			}

			stale++

			plain, err := d.keys.Decrypt(v.Old, s.at(v.ID))
			if err != nil {
				undecryptable++
				return nil
			}

			v.New, err = d.keys.Encrypt(plain, s.at(v.ID))
			clear(plain)

			if err != nil {
				return err
			}

			batch.Values = append(batch.Values, v)

			return nil
		}, termBytes(active), limit); err != nil {
			return 0, 0, err
		}
	}

	if len(batch.Values) == 0 {
		return stale, undecryptable, nil
	}

	err = d.apply(ctx, "re-encrypt stale secrets", func(a *applyCtx) error {
		_, err := applyReencrypt(a, batch)
		return err
	})

	return stale, undecryptable, err
}

func termUsage(ctx context.Context, q querier, term uint32) (int, error) {
	var total int

	locations := make([][2]string, 0, len(resealable)+len(rowSecrets))
	for _, at := range resealable {
		locations = append(locations, [2]string{at.Table, at.Column})
	}

	for _, s := range rowSecrets {
		locations = append(locations, [2]string{s.table, s.column})
	}

	for _, l := range locations {
		var n int
		if err := q.QueryRowContext(ctx, `SELECT count(*) FROM `+l[0]+` WHERE typeof(`+l[1]+`) = 'blob' AND substr(`+
			l[1]+`, 3, 4) = ?`, termBytes(term)).Scan(&n); err != nil {
			return 0, err
		}

		total += n
	}

	return total, nil
}

func (d *DB) UnusedTerms(ctx context.Context, st EncryptionKeys) (_ []uint32, err error) {
	ctx, done := d.observe(ctx, "UnusedTerms", poolRead)
	defer done(&err)

	var unused []uint32

	for _, term := range st.Terms {
		if term == st.ActiveTerm {
			continue
		}

		n, err := termUsage(ctx, d.reader(), term)
		if err != nil {
			return nil, err
		}

		if n == 0 {
			unused = append(unused, term)
		}
	}

	return unused, nil
}

type pruneTerms struct {
	KeyringSum []byte              `json:"keyring_sum"`
	Wrap       encryption.RootWrap `json:"wrap"`
	Keyring    []byte              `json:"keyring"`
	Remove     []uint32            `json:"remove"`
}

func (d *DB) PruneTerms(ctx context.Context, st EncryptionKeys, sealed encryption.Sealed, remove []uint32) (err error) {
	ctx, done := d.observe(ctx, "PruneTerms", poolWrite)
	defer done(&err)

	p := pruneTerms{KeyringSum: KeyringSum(st.Keyring), Wrap: sealed.Wrap, Keyring: sealed.Keyring, Remove: remove}

	return d.apply(ctx, "remove unused data keys", func(a *applyCtx) error { return applyPruneTerms(a, p) })
}

func applyPruneTerms(a *applyCtx, p pruneTerms) error {
	if err := validWrap(p.Wrap); err != nil {
		return err
	}

	st, err := readEncryptionKeys(a.ctx, a.tx)
	if err != nil {
		return err
	}

	switch {
	case !st.Initialized() || !bytes.Equal(KeyringSum(st.Keyring), p.KeyringSum):
		return ErrKeysChanged
	case len(st.Wraps) != 1:
		return ErrKeyChange
	case !sameWrapKey(st.Wraps[0], p.Wrap) || len(p.Remove) == 0:
		return ErrKeysChanged
	}

	for _, term := range p.Remove {
		if term == st.ActiveTerm || !slices.Contains(st.Terms, term) {
			return fmt.Errorf("%w: the term %d cannot be removed", ErrKeysChanged, term)
		}

		n, err := termUsage(a.ctx, a.tx, term)
		if err != nil {
			return err
		}

		if n > 0 {
			return fmt.Errorf("%w: %d values still use the term %d", ErrKeysChanged, n, term)
		}

		if _, err := a.tx.ExecContext(a.ctx, `DELETE FROM encryption_terms WHERE term = ?`, term); err != nil {
			return err
		}
	}

	if _, err := a.tx.ExecContext(a.ctx, `UPDATE encryption_root_wraps SET wrapped_root = ? WHERE fingerprint = ?`,
		p.Wrap.Wrapped, p.Wrap.Fingerprint); err != nil {
		return err
	}

	_, err = a.tx.ExecContext(a.ctx, `UPDATE encryption_keyring SET sealed = ? WHERE id = 1`, p.Keyring)

	return err
}

func ReencryptBackup(ctx context.Context, path string, from *encryption.Keyring, to *encryption.Keys) error {
	conn, err := sql.Open("sqlite3", dsn(path)+"?_secure_delete=on")
	if err != nil {
		return err
	}

	defer func() { _ = conn.Close() }()

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}

	defer func() { _ = tx.Rollback() }()

	move := func(value []byte, at encryption.Location) ([]byte, error) {
		plain, err := from.Decrypt(value, at)
		if err != nil {
			return nil, err
		}

		defer clear(plain)

		return to.Encrypt(plain, at)
	}

	if err := reencryptRows(ctx, tx, `SELECT id, client_secret FROM oidc WHERE typeof(client_secret) = 'blob'`,
		`UPDATE oidc SET client_secret = ? WHERE id = ?`, func(int64) encryption.Location { return clientSecretAt },
		move); err != nil {
		return fmt.Errorf("re-encrypt the OIDC client secret: %w", err)
	}

	for _, s := range rowSecrets {
		if err := reencryptRows(ctx, tx, `SELECT operator_id, `+s.column+` FROM `+s.table+` WHERE `+s.column+
			` IS NOT NULL`, `UPDATE `+s.table+` SET `+s.column+` = ? WHERE operator_id = ?`, s.at, move); err != nil {
			return fmt.Errorf("re-encrypt the %s.%s: %w", s.table, s.column, err)
		}
	}

	return tx.Commit()
}

func reencryptRows(ctx context.Context, tx *sql.Tx, query, update string, at func(int64) encryption.Location,
	move func([]byte, encryption.Location) ([]byte, error),
) error {
	type moved struct {
		id    int64
		value []byte
	}

	var all []moved

	if err := each(ctx, tx, query, func(s scanner) error {
		var (
			id    int64
			value []byte
		)

		if err := s.Scan(&id, &value); err != nil {
			return err
		}

		sealed, err := move(value, at(id))
		if err != nil {
			return fmt.Errorf("row %s: %w", strconv.FormatInt(id, 10), err)
		}

		all = append(all, moved{id, sealed})

		return nil
	}); err != nil {
		return err
	}

	for _, m := range all {
		if _, err := tx.ExecContext(ctx, update, m.value, m.id); err != nil {
			return err
		}
	}

	return nil
}
