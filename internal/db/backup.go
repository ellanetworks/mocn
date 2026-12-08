package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"slices"

	"github.com/mattn/go-sqlite3"
)

const encryptionSchema = 5

var (
	ErrUnexpectedSchema = errors.New("unexpected schema")

	secretTables = []string{"jwt_secret", "oidc_cookie_key"}
	localTables  = append([]string{"encryption_root_wraps", "encryption_keyring", "encryption_terms"}, secretTables...)
)

func SchemaVersion() int {
	return len(migrations)
}

func EncryptionSchema() int {
	return encryptionSchema
}

func (d *DB) CopyTo(ctx context.Context, dir string) (_ string, schema int, err error) {
	ctx, done := d.observe(ctx, "CopyTo", poolRead)
	defer done(&err)

	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", 0, fmt.Errorf("copy database: %w", err)
	}

	f, err := os.CreateTemp(dir, "copy-*.db")
	if err != nil {
		return "", 0, fmt.Errorf("copy database: %w", err)
	}

	dest := f.Name()
	_ = f.Close()

	conn, err := d.reader().Conn(ctx)
	if err != nil {
		_ = os.Remove(dest)
		return "", 0, fmt.Errorf("copy database: %w", err)
	}

	defer func() { _ = conn.Close() }()

	if err := conn.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&schema); err != nil {
		_ = os.Remove(dest)
		return "", 0, fmt.Errorf("copy database: %w", err)
	}

	if err := copyPages(ctx, conn, dest); err != nil {
		_ = os.Remove(dest)
		return "", 0, fmt.Errorf("copy database: %w", err)
	}

	return dest, schema, nil
}

func copyPages(ctx context.Context, src *sql.Conn, dest string) error {
	destDB, err := sql.Open("sqlite3", dsn(dest))
	if err != nil {
		return err
	}

	defer func() { _ = destDB.Close() }()

	destConn, err := destDB.Conn(ctx)
	if err != nil {
		return err
	}

	defer func() { _ = destConn.Close() }()

	return backupInto(destConn, src)
}

func backupInto(dest, src *sql.Conn) error {
	return src.Raw(func(s any) error {
		srcRaw, ok := s.(*sqlite3.SQLiteConn)
		if !ok {
			return fmt.Errorf("unexpected driver connection %T", s)
		}

		return dest.Raw(func(d any) error {
			dstRaw, ok := d.(*sqlite3.SQLiteConn)
			if !ok {
				return fmt.Errorf("unexpected driver connection %T", d)
			}

			b, err := dstRaw.Backup("main", srcRaw, "main")
			if err != nil {
				return err
			}

			finished, err := b.Step(-1)
			if err != nil {
				_ = b.Finish()
				return err
			}

			if !finished {
				_ = b.Finish()
				return errors.New("backup did not copy every page")
			}

			return b.Finish()
		})
	})
}

func StripSecrets(ctx context.Context, path string) error {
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

	for _, t := range secretTables {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+t); err != nil { // #nosec G202
			return err
		}
	}

	if _, err := tx.ExecContext(ctx, `UPDATE encryption_terms SET upgrade = NULL`); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return err
	}

	if _, err := conn.ExecContext(ctx, `VACUUM`); err != nil {
		return err
	}

	return conn.Close()
}

func (d *DB) KeepLocalState(ctx context.Context, path string) (err error) {
	ctx, done := d.observe(ctx, "KeepLocalState", poolRead)
	defer done(&err)

	conn, err := sql.Open("sqlite3", dsn(path))
	if err != nil {
		return err
	}

	defer func() { _ = conn.Close() }()

	c, err := conn.Conn(ctx)
	if err != nil {
		return err
	}

	defer func() { _ = c.Close() }()

	if _, err := c.ExecContext(ctx, `ATTACH DATABASE ? AS live`, dsn(d.path)+"?mode=ro"); err != nil {
		return err
	}

	defer func() { _, _ = c.ExecContext(context.Background(), `DETACH DATABASE live`) }()

	tx, err := c.BeginTx(ctx, nil)
	if err != nil {
		return err
	}

	defer func() { _ = tx.Rollback() }()

	for _, t := range localTables {
		if _, err := tx.ExecContext(ctx, `DELETE FROM main.`+t); err != nil { // #nosec G202
			return err
		}

		if _, err := tx.ExecContext(ctx, `INSERT INTO main.`+t+` SELECT * FROM live.`+t); err != nil { // #nosec G202
			return err
		}
	}

	return tx.Commit()
}

func Sequences(ctx context.Context, path string) (map[string]int64, error) {
	conn, err := sql.Open("sqlite3", dsn(path)+"?mode=ro")
	if err != nil {
		return nil, err
	}

	defer func() { _ = conn.Close() }()

	return sequences(ctx, conn)
}

func (d *DB) Sequences(ctx context.Context) (_ map[string]int64, err error) {
	ctx, done := d.observe(ctx, "Sequences", poolRead)
	defer done(&err)

	return sequences(ctx, d.reader())
}

func sequences(ctx context.Context, q querier) (map[string]int64, error) {
	out := map[string]int64{}

	err := each(ctx, q, `SELECT name, seq FROM sqlite_sequence ORDER BY name`, func(s scanner) error {
		var (
			name string
			seq  int64
		)

		if err := s.Scan(&name, &seq); err != nil {
			return err
		}

		out[name] = seq

		return nil
	})

	return out, err
}

func RaiseSequences(ctx context.Context, path string, floor map[string]int64) error {
	conn, err := sql.Open("sqlite3", dsn(path))
	if err != nil {
		return err
	}

	defer func() { _ = conn.Close() }()

	for name, seq := range floor {
		res, err := conn.ExecContext(ctx, `UPDATE sqlite_sequence SET seq = MAX(seq, ?) WHERE name = ?`, seq, name)
		if err != nil {
			return err
		}

		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			if _, err := conn.ExecContext(ctx, `INSERT INTO sqlite_sequence (name, seq) VALUES (?, ?)`, name, seq); err != nil {
				return err
			}
		}
	}

	return nil
}

func CheckBackupSchema(ctx context.Context, path string, schema int) error {
	if schema < encryptionSchema || schema > len(migrations) {
		return fmt.Errorf("%w: version %d", ErrUnexpectedSchema, schema)
	}

	backup, err := sql.Open("sqlite3", dsn(path)+"?mode=ro")
	if err != nil {
		return err
	}

	defer func() { _ = backup.Close() }()

	var version int
	if err := backup.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&version); err != nil {
		return err
	}

	if version != schema {
		return fmt.Errorf("%w: the database is at version %d, the manifest says %d", ErrUnexpectedSchema, version, schema)
	}

	var integrity string
	if err := backup.QueryRowContext(ctx, `PRAGMA integrity_check(1)`).Scan(&integrity); err != nil {
		return err
	}

	if integrity != "ok" {
		return fmt.Errorf("%w: integrity check: %s", ErrUnexpectedSchema, integrity)
	}

	if err := checkForeignKeys(ctx, backup); err != nil {
		return fmt.Errorf("%w: %w", ErrUnexpectedSchema, err)
	}

	expected, err := sql.Open("sqlite3", "file::memory:")
	if err != nil {
		return err
	}

	defer func() { _ = expected.Close() }()

	expected.SetMaxOpenConns(1)

	for i, m := range migrations[:schema] {
		if _, err := expected.ExecContext(ctx, m); err != nil {
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
	}

	want, err := schemaObjects(ctx, expected)
	if err != nil {
		return err
	}

	got, err := schemaObjects(ctx, backup)
	if err != nil {
		return err
	}

	if !slices.Equal(got, want) {
		return fmt.Errorf("%w: its tables, indexes, views or triggers differ from version %d", ErrUnexpectedSchema, schema)
	}

	return nil
}

type schemaObject struct {
	kind, name, table string
	sql               sql.NullString
}

func schemaObjects(ctx context.Context, q querier) ([]schemaObject, error) {
	var out []schemaObject

	err := each(ctx, q, `SELECT type, name, tbl_name, sql FROM sqlite_schema ORDER BY type, name`, func(s scanner) error {
		var o schemaObject
		if err := s.Scan(&o.kind, &o.name, &o.table, &o.sql); err != nil {
			return err
		}

		out = append(out, o)

		return nil
	})

	return out, err
}

func Upgrade(ctx context.Context, path string) error {
	d, err := Open(ctx, path)
	if err != nil {
		return err
	}

	return d.Close()
}

func (d *DB) Install(ctx context.Context, src string) (err error) {
	ctx, done := d.observe(ctx, "Install", poolWrite)
	defer done(&err)

	srcDB, err := sql.Open("sqlite3", dsn(src)+"?mode=ro")
	if err != nil {
		return fmt.Errorf("install database: %w", err)
	}

	defer func() { _ = srcDB.Close() }()

	srcConn, err := srcDB.Conn(ctx)
	if err != nil {
		return fmt.Errorf("install database: %w", err)
	}

	defer func() { _ = srcConn.Close() }()

	destConn, err := d.writer.Conn(ctx)
	if err != nil {
		return fmt.Errorf("install database: %w", err)
	}

	defer func() { _ = destConn.Close() }()

	if err := backupInto(destConn, srcConn); err != nil {
		return fmt.Errorf("install database: %w", err)
	}

	return checkForeignKeys(ctx, destConn)
}
