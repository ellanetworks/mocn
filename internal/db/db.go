package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"syscall"
	"time"

	"github.com/ellanetworks/mocn/internal/encryption"
	"github.com/mattn/go-sqlite3"
	"go.opentelemetry.io/otel/trace"
)

var (
	ErrNotFound          = errors.New("not found")
	ErrDuplicate         = errors.New("duplicate")
	ErrLastPasswordAdmin = errors.New("the last admin with a password")
	ErrTooManyUsers      = errors.New("too many users")
	ErrNoPassword        = errors.New("the user has no password")
	ErrForeignPLMN       = errors.New("the PLMN is not one of the operator's")
	ErrTooManyPLMNs      = errors.New("too many PLMNs")
	ErrInvalid           = errors.New("invalid")
	ErrConstraintCheck   = errors.New("check constraint violated")
	ErrOverlap           = errors.New("overlap")
)

type DB struct {
	writer      *sql.DB
	readers     *sql.DB
	checkpoints *checkpointer
	path        string
	metrics     metrics
	tracer      trace.Tracer
	keys        *encryption.Keys
	now         func() time.Time
}

const (
	readConns    = 8
	walSizeLimit = 32 << 20
)

var migrations = []string{
	`CREATE TABLE users (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		email TEXT NOT NULL UNIQUE COLLATE NOCASE,
		role_id INTEGER NOT NULL CHECK (role_id IN (1, 2, 3)),
		role_pinned INTEGER NOT NULL DEFAULT 0 CHECK (role_pinned IN (0, 1)),
		password_hash TEXT CHECK (password_hash != '')
	);
	CREATE TABLE user_identities (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		user_id INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
		issuer TEXT NOT NULL CHECK (issuer != ''),
		subject TEXT NOT NULL CHECK (length(CAST(subject AS BLOB)) BETWEEN 1 AND 255),
		email TEXT NOT NULL,
		created_at INTEGER NOT NULL,
		last_login_at INTEGER NOT NULL,
		UNIQUE (issuer, subject),
		UNIQUE (user_id, issuer)
	);
	CREATE TABLE sessions (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		user_id INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
		token_hash BLOB NOT NULL UNIQUE,
		method TEXT NOT NULL CHECK (method IN ('password', 'oidc')),
		identity_id INTEGER REFERENCES user_identities (id) ON DELETE CASCADE,
		created_at INTEGER NOT NULL,
		expires_at INTEGER NOT NULL,
		CHECK ((method = 'oidc') = (identity_id IS NOT NULL))
	);
	CREATE INDEX sessions_user_id ON sessions (user_id, created_at);
	CREATE INDEX sessions_expires_at ON sessions (expires_at);
	CREATE INDEX sessions_identity_id ON sessions (identity_id);
	CREATE TABLE api_tokens (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		token_id TEXT NOT NULL UNIQUE,
		name TEXT NOT NULL,
		token_hash BLOB NOT NULL,
		user_id INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
		created_at INTEGER NOT NULL,
		expires_at INTEGER,
		last_used_at INTEGER,
		UNIQUE (user_id, name)
	);
	CREATE TABLE jwt_secret (
		id INTEGER PRIMARY KEY CHECK (id = 1),
		secret BLOB NOT NULL CHECK (length(secret) >= 32)
	);
	CREATE TABLE operators (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL UNIQUE CHECK (name != ''),
		pws_operator INTEGER NOT NULL DEFAULT 0 CHECK (pws_operator IN (0, 1)),
		user_plane_aggregation INTEGER NOT NULL DEFAULT 1 CHECK (user_plane_aggregation IN (0, 1))
	);
	CREATE UNIQUE INDEX operators_pws_operator ON operators (pws_operator) WHERE pws_operator = 1;
	CREATE TABLE operator_plmns (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		operator_id INTEGER NOT NULL REFERENCES operators (id) ON DELETE CASCADE,
		mcc TEXT NOT NULL CHECK (length(mcc) = 3 AND mcc NOT GLOB '*[^0-9]*'),
		mnc TEXT NOT NULL CHECK (length(mnc) IN (2, 3) AND mnc NOT GLOB '*[^0-9]*'),
		UNIQUE (mcc, mnc),
		UNIQUE (id, operator_id)
	);
	CREATE INDEX operator_plmns_operator_id ON operator_plmns (operator_id);
	CREATE TABLE global_enb_ids (
		operator_id INTEGER PRIMARY KEY REFERENCES operators (id) ON DELETE CASCADE,
		operator_plmn_id INTEGER NOT NULL,
		enb_id_type TEXT NOT NULL CHECK (enb_id_type IN ('macro', 'short_macro', 'long_macro')),
		enb_id INTEGER NOT NULL CHECK (enb_id >= 0 AND enb_id < CASE enb_id_type
			WHEN 'macro' THEN 1 << 20 WHEN 'short_macro' THEN 1 << 18 ELSE 1 << 21 END),
		FOREIGN KEY (operator_plmn_id, operator_id) REFERENCES operator_plmns (id, operator_id) ON DELETE CASCADE
	);
	CREATE INDEX global_enb_ids_operator_plmn_id ON global_enb_ids (operator_plmn_id, operator_id);
	CREATE TABLE global_gnb_ids (
		operator_id INTEGER PRIMARY KEY REFERENCES operators (id) ON DELETE CASCADE,
		operator_plmn_id INTEGER NOT NULL,
		gnb_id INTEGER NOT NULL,
		bit_length INTEGER NOT NULL CHECK (bit_length BETWEEN 22 AND 32),
		CHECK (gnb_id >= 0 AND gnb_id < 1 << bit_length),
		FOREIGN KEY (operator_plmn_id, operator_id) REFERENCES operator_plmns (id, operator_id) ON DELETE CASCADE
	);
	CREATE INDEX global_gnb_ids_operator_plmn_id ON global_gnb_ids (operator_plmn_id, operator_id);
	CREATE TABLE mmes (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		operator_id INTEGER NOT NULL REFERENCES operators (id) ON DELETE CASCADE,
		UNIQUE (id, operator_id)
	);
	CREATE INDEX mmes_operator_id ON mmes (operator_id);
	CREATE TABLE mme_tnl_addresses (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		mme_id INTEGER NOT NULL,
		operator_id INTEGER NOT NULL,
		address TEXT NOT NULL CHECK (address != ''),
		FOREIGN KEY (mme_id, operator_id) REFERENCES mmes (id, operator_id) ON DELETE CASCADE,
		UNIQUE (operator_id, address)
	);
	CREATE INDEX mme_tnl_addresses_mme_id ON mme_tnl_addresses (mme_id, operator_id);
	CREATE TABLE amfs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		operator_id INTEGER NOT NULL REFERENCES operators (id) ON DELETE CASCADE,
		UNIQUE (id, operator_id)
	);
	CREATE INDEX amfs_operator_id ON amfs (operator_id);
	CREATE TABLE amf_tnl_addresses (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		amf_id INTEGER NOT NULL,
		operator_id INTEGER NOT NULL,
		address TEXT NOT NULL CHECK (address != ''),
		FOREIGN KEY (amf_id, operator_id) REFERENCES amfs (id, operator_id) ON DELETE CASCADE,
		UNIQUE (operator_id, address)
	);
	CREATE INDEX amf_tnl_addresses_amf_id ON amf_tnl_addresses (amf_id, operator_id);`,
	`CREATE TABLE oidc (
		id INTEGER PRIMARY KEY CHECK (id = 1),
		enabled INTEGER NOT NULL CHECK (enabled IN (0, 1)),
		external_url TEXT NOT NULL,
		issuer TEXT NOT NULL,
		client_id TEXT NOT NULL,
		client_secret TEXT NOT NULL,
		display_name TEXT NOT NULL,
		scopes TEXT NOT NULL,
		session_lifetime INTEGER NOT NULL CHECK (session_lifetime > 0),
		trust_unverified_email INTEGER NOT NULL CHECK (trust_unverified_email IN (0, 1)),
		ca_certificate TEXT NOT NULL,
		groups_claim TEXT NOT NULL,
		CHECK (enabled = 0 OR external_url != '' AND issuer != '' AND client_id != '' AND display_name != ''
			AND scopes != '')
	);
	INSERT INTO oidc VALUES (1, 0, '', '', '', '', '', 'openid email profile', 86400000000000, 0, '', '');
	CREATE TABLE oidc_group_roles (
		position INTEGER PRIMARY KEY CHECK (position > 0),
		group_name TEXT NOT NULL UNIQUE CHECK (group_name != ''),
		role_id INTEGER NOT NULL CHECK (role_id IN (1, 2, 3))
	);
	CREATE TABLE oidc_cookie_key (
		id INTEGER PRIMARY KEY CHECK (id = 1),
		key BLOB NOT NULL CHECK (length(key) >= 32)
	);
	CREATE TABLE oidc_used_states (
		state_hash BLOB PRIMARY KEY CHECK (length(state_hash) = 32),
		expires_at INTEGER NOT NULL
	) WITHOUT ROWID;
	CREATE INDEX oidc_used_states_expires_at ON oidc_used_states (expires_at);
	ALTER TABLE users DROP COLUMN role_pinned;`,
	`CREATE TABLE radio_allowlist (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		ref TEXT NOT NULL UNIQUE CHECK (ref != ''),
		mcc TEXT CHECK (length(mcc) = 3 AND mcc NOT GLOB '*[^0-9]*'),
		mnc TEXT CHECK (length(mnc) IN (2, 3) AND mnc NOT GLOB '*[^0-9]*'),
		enb_id_type TEXT CHECK (enb_id_type IN ('macro', 'home', 'short_macro', 'long_macro')),
		node_id INTEGER CHECK (node_id >= 0),
		bit_length INTEGER CHECK (bit_length BETWEEN 22 AND 32),
		CHECK (CASE WHEN ref = 'any'
			THEN mcc IS NULL AND mnc IS NULL AND enb_id_type IS NULL AND node_id IS NULL AND bit_length IS NULL
			ELSE mcc IS NOT NULL AND mnc IS NOT NULL AND node_id IS NOT NULL AND (enb_id_type IS NULL) != (bit_length IS NULL)
			END),
		CHECK (enb_id_type IS NULL OR node_id < CASE enb_id_type
			WHEN 'macro' THEN 1 << 20 WHEN 'home' THEN 1 << 28 WHEN 'short_macro' THEN 1 << 18 ELSE 1 << 21 END),
		CHECK (bit_length IS NULL OR node_id < 1 << bit_length)
	);
	INSERT INTO radio_allowlist (ref) VALUES ('any');
	CREATE TABLE radio_allowlist_addresses (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		radio_id INTEGER NOT NULL REFERENCES radio_allowlist (id) ON DELETE CASCADE,
		prefix TEXT NOT NULL CHECK (prefix != ''),
		UNIQUE (radio_id, prefix)
	);
	CREATE TABLE radio_allowlist_plmns (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		radio_id INTEGER NOT NULL REFERENCES radio_allowlist (id) ON DELETE CASCADE,
		mcc TEXT NOT NULL CHECK (length(mcc) = 3 AND mcc NOT GLOB '*[^0-9]*'),
		mnc TEXT NOT NULL CHECK (length(mnc) IN (2, 3) AND mnc NOT GLOB '*[^0-9]*'),
		UNIQUE (radio_id, mcc, mnc)
	);
	CREATE TABLE radio_allowlist_tacs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		radio_id INTEGER NOT NULL REFERENCES radio_allowlist (id) ON DELETE CASCADE,
		tac INTEGER NOT NULL CHECK (tac >= 0 AND tac < 1 << 24),
		UNIQUE (radio_id, tac)
	);`,
	`CREATE TABLE operator_ipsec (
		operator_id INTEGER PRIMARY KEY REFERENCES operators (id) ON DELETE CASCADE,
		segw_address TEXT NOT NULL CHECK (segw_address != ''),
		segw_id TEXT CHECK (segw_id != ''),
		local_id TEXT CHECK (local_id != ''),
		auth TEXT NOT NULL CHECK (auth IN ('certificate', 'psk')),
		operator_ca TEXT CHECK (operator_ca != ''),
		psk TEXT CHECK (length(psk) >= 16),
		inner_ipv4 TEXT UNIQUE CHECK (inner_ipv4 != ''),
		inner_ipv6 TEXT UNIQUE CHECK (inner_ipv6 != ''),
		CHECK (inner_ipv4 IS NOT NULL OR inner_ipv6 IS NOT NULL),
		CHECK (CASE auth
			WHEN 'certificate' THEN operator_ca IS NOT NULL AND segw_id IS NOT NULL AND psk IS NULL
			ELSE operator_ca IS NULL AND psk IS NOT NULL
			END)
	);
	CREATE TABLE operator_ipsec_networks (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		operator_id INTEGER NOT NULL REFERENCES operator_ipsec (operator_id) ON DELETE CASCADE,
		prefix TEXT NOT NULL CHECK (prefix != ''),
		UNIQUE (operator_id, prefix)
	);
	CREATE TABLE operator_ipsec_certificates (
		operator_id INTEGER PRIMARY KEY REFERENCES operators (id) ON DELETE CASCADE,
		origin TEXT CHECK (origin IN ('imported', 'generated')),
		private_key BLOB CHECK (length(private_key) > 0),
		chain TEXT CHECK (chain != ''),
		csr_private_key BLOB CHECK (length(csr_private_key) > 0),
		csr TEXT CHECK (csr != ''),
		CHECK ((origin IS NULL) = (chain IS NULL) AND (private_key IS NULL) = (chain IS NULL)),
		CHECK ((csr_private_key IS NULL) = (csr IS NULL)),
		CHECK (chain IS NOT NULL OR csr IS NOT NULL)
	);`,
	`CREATE TABLE encryption_root_wraps (
		fingerprint TEXT PRIMARY KEY CHECK (fingerprint != ''),
		key_type TEXT NOT NULL CHECK (key_type != ''),
		mechanism TEXT NOT NULL CHECK (mechanism != ''),
		wrapped_root BLOB NOT NULL CHECK (length(wrapped_root) > 0)
	) WITHOUT ROWID;
	CREATE TABLE encryption_keyring (
		id INTEGER PRIMARY KEY CHECK (id = 1),
		keyring_id BLOB NOT NULL CHECK (length(keyring_id) = 16),
		active_term INTEGER NOT NULL CHECK (active_term BETWEEN 1 AND 4294967295),
		sealed BLOB NOT NULL CHECK (length(sealed) > 0)
	);
	CREATE TABLE encryption_terms (
		term INTEGER PRIMARY KEY CHECK (term BETWEEN 1 AND 4294967295),
		upgrade BLOB CHECK (upgrade IS NULL OR length(upgrade) > 0),
		created_at INTEGER NOT NULL
	);`,
	`CREATE TABLE signalling_message_settings (
		id INTEGER PRIMARY KEY CHECK (id = 1),
		enabled INTEGER NOT NULL CHECK (enabled IN (0, 1)),
		retention_days INTEGER NOT NULL CHECK (retention_days BETWEEN 1 AND 365),
		max_size_gb INTEGER NOT NULL CHECK (max_size_gb BETWEEN 1 AND 1000)
	);
	INSERT INTO signalling_message_settings (id, enabled, retention_days, max_size_gb) VALUES (1, 1, 7, 40);`,
	`CREATE TABLE traffic (
		bucket INTEGER NOT NULL,
		operator_id INTEGER NOT NULL,
		plmn TEXT NOT NULL CHECK (length(plmn) IN (5, 6)),
		radio TEXT NOT NULL CHECK (radio != ''),
		uplink_bytes INTEGER NOT NULL DEFAULT 0 CHECK (uplink_bytes >= 0),
		downlink_bytes INTEGER NOT NULL DEFAULT 0 CHECK (downlink_bytes >= 0),
		uplink_packets INTEGER NOT NULL DEFAULT 0 CHECK (uplink_packets >= 0),
		downlink_packets INTEGER NOT NULL DEFAULT 0 CHECK (downlink_packets >= 0),
		forwarded_uplink_bytes INTEGER NOT NULL DEFAULT 0 CHECK (forwarded_uplink_bytes >= 0),
		forwarded_downlink_bytes INTEGER NOT NULL DEFAULT 0 CHECK (forwarded_downlink_bytes >= 0),
		forwarded_uplink_packets INTEGER NOT NULL DEFAULT 0 CHECK (forwarded_uplink_packets >= 0),
		forwarded_downlink_packets INTEGER NOT NULL DEFAULT 0 CHECK (forwarded_downlink_packets >= 0),
		PRIMARY KEY (bucket, operator_id, plmn, radio)
	) WITHOUT ROWID;
	CREATE INDEX traffic_operator ON traffic (operator_id, bucket);
	CREATE INDEX traffic_radio ON traffic (radio, bucket);
	CREATE TABLE traffic_operators (
		operator_id INTEGER PRIMARY KEY,
		name TEXT NOT NULL CHECK (name != ''),
		deleted_at INTEGER
	);
	CREATE TABLE traffic_settings (
		id INTEGER PRIMARY KEY CHECK (id = 1),
		retention_days INTEGER NOT NULL CHECK (retention_days BETWEEN 1 AND 365)
	);
	INSERT INTO traffic_settings (id, retention_days) VALUES (1, 90);`,
	`ALTER TABLE operator_ipsec ADD COLUMN additional_key_exchange TEXT
		CHECK (additional_key_exchange IN ('ml-kem-768', 'ml-kem-1024'));`,
}

func Open(ctx context.Context, path string, opts ...Option) (*DB, error) {
	if err := restrict(path); err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}

	d := &DB{path: path, metrics: newMetrics(), tracer: noopTracer(), now: time.Now}

	for _, o := range opts {
		o(d)
	}

	if err := d.openConns(ctx); err != nil {
		return nil, err
	}

	return d, nil
}

const dsnParams = "_foreign_keys=on&_journal_mode=WAL&_busy_timeout=5000&_stmt_cache_size=64"

func dsn(path string) string {
	return "file:" + (&url.URL{Path: path}).EscapedPath()
}

func (d *DB) openConns(ctx context.Context) error {
	writer, err := sql.Open("sqlite3", dsn(d.path)+"?"+dsnParams+"&_txlock=immediate")
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}

	writer.SetMaxOpenConns(1)
	writer.SetMaxIdleConns(1)

	for _, pragma := range []string{
		"PRAGMA wal_autocheckpoint = 0", "PRAGMA temp_store = MEMORY", fmt.Sprintf("PRAGMA journal_size_limit = %d", walSizeLimit),
	} {
		if _, err := writer.ExecContext(ctx, pragma); err != nil {
			_ = writer.Close()
			return fmt.Errorf("open database: %w", err)
		}
	}

	d.writer = writer

	if err := d.migrate(ctx); err != nil {
		_ = writer.Close()
		return err
	}

	if err := checkForeignKeys(ctx, writer); err != nil {
		_ = writer.Close()
		return err
	}

	reader, err := sql.Open("sqlite3", dsn(d.path)+"?"+dsnParams+"&_query_only=1")
	if err != nil {
		_ = writer.Close()
		return fmt.Errorf("open database: %w", err)
	}

	reader.SetMaxOpenConns(readConns)
	reader.SetMaxIdleConns(readConns)

	if err := reader.PingContext(ctx); err != nil {
		_ = writer.Close()
		_ = reader.Close()

		return fmt.Errorf("open database: %w", err)
	}

	checkpoints, err := startCheckpointer(ctx, d.path, writer)
	if err != nil {
		_ = writer.Close()
		_ = reader.Close()

		return fmt.Errorf("open database: %w", err)
	}

	d.checkpoints = checkpoints
	d.readers = reader

	return nil
}

func (d *DB) reader() *sql.DB {
	return d.readers
}

func (d *DB) Ping(ctx context.Context) error {
	return d.reader().PingContext(ctx)
}

func (d *DB) Close() error {
	return errors.Join(d.checkpoints.stop(), d.writer.Close(), d.reader().Close())
}

func (d *DB) migrate(ctx context.Context) error {
	var version int
	if err := d.writer.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}

	if version > len(migrations) {
		return fmt.Errorf("schema version %d is newer than this binary supports (%d): use a newer binary, or a new database",
			version, len(migrations))
	}

	for i := version; i < len(migrations); i++ {
		if err := d.exec(ctx, fmt.Sprintf("migrate the database to %d", i+1), func(tx querier) error {
			if _, err := tx.ExecContext(ctx, migrations[i]); err != nil {
				return err
			}

			_, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", i+1))

			return err
		}); err != nil {
			return err
		}
	}

	return nil
}

type querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func write[R any](ctx context.Context, d *DB, what string, fn func(tx querier) (R, error)) (R, error) {
	var zero R

	tx, err := d.writer.BeginTx(ctx, nil)
	if err != nil {
		return zero, fmt.Errorf("%s: %w", what, err)
	}

	defer func() { _ = tx.Rollback() }()

	r, err := fn(tx)
	if err != nil {
		return zero, fmt.Errorf("%s: %w", what, constraintError(err))
	}

	if err := tx.Commit(); err != nil {
		return zero, fmt.Errorf("%s: %w", what, err)
	}

	return r, nil
}

func (d *DB) exec(ctx context.Context, what string, fn func(tx querier) error) error {
	_, err := write(ctx, d, what, func(tx querier) (struct{}, error) { return struct{}{}, fn(tx) })

	return err
}

type checkError struct {
	err error
}

func (e *checkError) Error() string { return e.err.Error() }

func (e *checkError) Unwrap() []error { return []error{ErrConstraintCheck, e.err} }

func constraintError(err error) error {
	if isConstraint(err, sqlite3.ErrConstraintCheck) {
		return &checkError{err: err}
	}

	return err
}

func checkForeignKeys(ctx context.Context, q querier) error {
	rows, err := q.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return fmt.Errorf("check foreign keys: %w", err)
	}

	defer func() { _ = rows.Close() }()

	if rows.Next() {
		var (
			table  string
			rowid  sql.NullInt64
			parent string
			fkid   int
		)

		if err := rows.Scan(&table, &rowid, &parent, &fkid); err != nil {
			return fmt.Errorf("check foreign keys: %w", err)
		}

		return fmt.Errorf("database: a row of %s references no row of %s: the database was changed outside the MOCN", table, parent)
	}

	return rows.Err()
}

var euid = os.Geteuid

func restrict(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600) // #nosec G304
	if err != nil {
		return err
	}

	info, err := f.Stat()
	if err == nil && owns(info) {
		err = f.Chmod(0o600)
	}

	return errors.Join(err, f.Close())
}

func owns(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)

	return !ok || int(st.Uid) == euid()
}

type scanner interface {
	Scan(dest ...any) error
}

func each(ctx context.Context, q querier, query string, fn func(scanner) error, args ...any) error {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}

	defer func() { _ = rows.Close() }()

	for rows.Next() {
		if err := fn(rows); err != nil {
			return err
		}
	}

	return rows.Err()
}

func isConstraint(err error, code sqlite3.ErrNoExtended) bool {
	e, ok := errors.AsType[sqlite3.Error](err)

	return ok && e.ExtendedCode == code
}

func checkAffected(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}

	if n == 0 {
		return ErrNotFound
	}

	return nil
}

func nullableString(s string) sql.NullString {
	return sql.NullString{String: s, Valid: s != ""}
}
