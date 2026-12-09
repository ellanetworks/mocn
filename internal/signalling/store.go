package signalling

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

var (
	ErrNotFound    = errors.New("not found")
	ErrUnavailable = errors.New("signalling messages are unavailable")
)

const (
	Radio = "radio"
	Core  = "core"

	Received = "received"
	Sent     = "sent"

	Uplink   = "uplink"
	Downlink = "downlink"
)

type Message struct {
	ID            int64
	ParentID      int64
	Timestamp     time.Time
	Protocol      string
	Side          string
	Direction     string
	MessageType   string
	LocalAddress  string
	RemoteAddress string
	RadioRef      string
	OperatorID    int64
	Raw           []byte
}

type Group struct {
	Message
	Legs []Message
}

type Filter struct {
	Start       time.Time
	End         time.Time
	Protocol    string
	Side        string
	Direction   string
	Flow        string
	MessageType string
	RadioRef    string
	OperatorID  int64
}

const schema = `CREATE TABLE signalling_messages (
	id INTEGER PRIMARY KEY,
	parent_id INTEGER,
	timestamp INTEGER NOT NULL,
	protocol TEXT NOT NULL CHECK (protocol IN ('S1AP', 'NGAP')),
	side TEXT NOT NULL CHECK (side IN ('radio', 'core')),
	direction TEXT NOT NULL CHECK (direction IN ('received', 'sent')),
	message_type TEXT NOT NULL,
	local_address TEXT NOT NULL,
	remote_address TEXT NOT NULL,
	radio_ref TEXT,
	operator_id INTEGER,
	raw BLOB NOT NULL
);
CREATE INDEX signalling_messages_timestamp ON signalling_messages (timestamp, id);
CREATE INDEX signalling_messages_parent ON signalling_messages (parent_id) WHERE parent_id IS NOT NULL;
CREATE INDEX signalling_messages_radio ON signalling_messages (radio_ref, timestamp) WHERE radio_ref IS NOT NULL;
CREATE INDEX signalling_messages_operator ON signalling_messages (operator_id, timestamp) WHERE operator_id IS NOT NULL;`

const columns = `id, parent_id, timestamp, protocol, side, direction, message_type, local_address, remote_address,
	radio_ref, operator_id`

const pruneBatch = 10000

type Store struct {
	path    string
	mu      sync.RWMutex
	writer  *sql.DB
	readers *sql.DB
	insert  *sql.Stmt
}

func Open(ctx context.Context, path string) (*Store, error) {
	s := &Store{path: path}

	if err := s.open(ctx); err != nil {
		if rerr := s.remove(); rerr != nil {
			return nil, errors.Join(err, rerr)
		}

		if err := s.open(ctx); err != nil {
			return nil, err
		}
	}

	return s, nil
}

func dsn(path string) string {
	return "file:" + (&url.URL{Path: path}).EscapedPath() + "?_journal_mode=WAL&_synchronous=NORMAL&_busy_timeout=5000"
}

func (s *Store) open(ctx context.Context) error {
	f, err := os.OpenFile(s.path, os.O_RDWR|os.O_CREATE, 0o600) // #nosec G304
	if err != nil {
		return fmt.Errorf("open signalling messages: %w", err)
	}

	if err := f.Close(); err != nil {
		return fmt.Errorf("open signalling messages: %w", err)
	}

	writer, err := sql.Open("sqlite3", dsn(s.path)+"&_txlock=immediate")
	if err != nil {
		return fmt.Errorf("open signalling messages: %w", err)
	}

	writer.SetMaxOpenConns(1)
	writer.SetMaxIdleConns(1)

	if err := migrate(ctx, writer); err != nil {
		_ = writer.Close()
		return fmt.Errorf("open signalling messages: %w", err)
	}

	insert, err := writer.PrepareContext(ctx, fullInsert)
	if err != nil {
		_ = writer.Close()
		return fmt.Errorf("open signalling messages: %w", err)
	}

	readers, err := sql.Open("sqlite3", dsn(s.path)+"&_query_only=1")
	if err != nil {
		_ = writer.Close()
		return fmt.Errorf("open signalling messages: %w", err)
	}

	readers.SetMaxOpenConns(4)

	if err := readers.PingContext(ctx); err != nil {
		_ = writer.Close()
		_ = readers.Close()

		return fmt.Errorf("open signalling messages: %w", err)
	}

	s.writer, s.readers, s.insert = writer, readers, insert

	return nil
}

func migrate(ctx context.Context, conn *sql.DB) error {
	var version int
	if err := conn.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}

	if version == 1 {
		var ok string
		if err := conn.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&ok); err != nil {
			return err
		}

		if ok != "ok" {
			return fmt.Errorf("integrity check: %s", ok)
		}

		return nil
	}

	if version != 0 {
		return fmt.Errorf("schema version %d is not supported", version)
	}

	for _, stmt := range []string{"PRAGMA auto_vacuum = INCREMENTAL", "VACUUM", schema, "PRAGMA user_version = 1"} {
		if _, err := conn.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}

	return nil
}

func (s *Store) remove() error {
	var errs []error

	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.Remove(s.path + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}

	return errors.Join(errs...)
}

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.closeLocked()
}

func (s *Store) closeLocked() error {
	if s.writer == nil {
		return nil
	}

	err := errors.Join(s.insert.Close(), s.writer.Close(), s.readers.Close())
	s.writer, s.readers, s.insert = nil, nil, nil

	return err
}

func (s *Store) Reopen(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.writer != nil {
		return nil
	}

	return s.open(ctx)
}

func (s *Store) Clear(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.closeLocked(); err != nil {
		return fmt.Errorf("clear signalling messages: %w", err)
	}

	if err := s.remove(); err != nil {
		return fmt.Errorf("clear signalling messages: %w", err)
	}

	return s.open(ctx)
}

func (s *Store) MaxID(ctx context.Context) (int64, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.writer == nil {
		return 0, ErrUnavailable
	}

	var id sql.NullInt64
	if err := s.readers.QueryRowContext(ctx, "SELECT MAX(id) FROM signalling_messages").Scan(&id); err != nil {
		return 0, fmt.Errorf("read the last signalling message: %w", err)
	}

	return id.Int64, nil
}

const (
	insertColumns = 12
	insertRows    = 100
)

func insertSQL(rows int) string {
	return `INSERT INTO signalling_messages (id, parent_id, timestamp, protocol, side, direction, message_type,
		local_address, remote_address, radio_ref, operator_id, raw) VALUES ` +
		strings.Repeat("(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?), ", rows-1) + "(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)"
}

var fullInsert = insertSQL(insertRows)

func (s *Store) Insert(ctx context.Context, msgs []Message) error {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.writer == nil {
		return ErrUnavailable
	}

	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("insert signalling messages: %w", err)
	}

	defer func() { _ = tx.Rollback() }()

	args := make([]any, 0, insertColumns*min(len(msgs), insertRows))

	for chunk := range slices.Chunk(msgs, insertRows) {
		args = args[:0]

		for _, m := range chunk {
			args = append(args, m.ID, nullInt(m.ParentID), m.Timestamp.UnixMilli(), m.Protocol, m.Side, m.Direction,
				m.MessageType, m.LocalAddress, m.RemoteAddress, nullString(m.RadioRef), nullInt(m.OperatorID), m.Raw)
		}

		if len(chunk) == insertRows {
			_, err = tx.StmtContext(ctx, s.insert).ExecContext(ctx, args...)
		} else {
			_, err = tx.ExecContext(ctx, insertSQL(len(chunk)), args...)
		}

		if err != nil {
			return fmt.Errorf("insert signalling messages: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("insert signalling messages: %w", err)
	}

	return nil
}

const MaxCount = 10000

func (s *Store) List(ctx context.Context, f Filter, page, perPage int) ([]Group, int, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.writer == nil {
		return nil, 0, false, ErrUnavailable
	}

	where, args := f.where()

	var total int
	if err := s.readers.QueryRowContext(ctx, `SELECT COUNT(*) FROM (SELECT 1 FROM signalling_messages m WHERE `+
		where+` LIMIT ?)`, append(args, MaxCount+1)...).Scan(&total); err != nil {
		return nil, 0, false, fmt.Errorf("count signalling messages: %w", err)
	}

	capped := total > MaxCount
	total = min(total, MaxCount)

	query := `SELECT ` + columns + ` FROM signalling_messages m WHERE ` + where + ` ORDER BY m.id DESC LIMIT ? OFFSET ?` // #nosec G202

	rows, err := s.readers.QueryContext(ctx, query, append(args, perPage, (page-1)*perPage)...)
	if err != nil {
		return nil, 0, false, fmt.Errorf("list signalling messages: %w", err)
	}

	defer func() { _ = rows.Close() }()

	groups := []Group{}

	for rows.Next() {
		var g Group
		if err := scan(rows, &g.Message, nil); err != nil {
			return nil, 0, false, fmt.Errorf("list signalling messages: %w", err)
		}

		groups = append(groups, g)
	}

	if err := rows.Err(); err != nil {
		return nil, 0, false, fmt.Errorf("list signalling messages: %w", err)
	}

	if len(groups) > 0 {
		if err := s.attachLegs(ctx, groups, false); err != nil {
			return nil, 0, false, err
		}
	}

	return groups, total, capped, nil
}

func (s *Store) Get(ctx context.Context, id int64) (Group, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.writer == nil {
		return Group{}, ErrUnavailable
	}

	var g Group

	row := s.readers.QueryRowContext(ctx, `SELECT `+columns+`, raw FROM signalling_messages
		WHERE id = (SELECT COALESCE(parent_id, id) FROM signalling_messages WHERE id = ?)`, id)
	if err := scan(row, &g.Message, nil, &g.Raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Group{}, ErrNotFound
		}

		return Group{}, fmt.Errorf("get signalling message: %w", err)
	}

	groups := []Group{g}
	if err := s.attachLegs(ctx, groups, true); err != nil {
		return Group{}, err
	}

	return groups[0], nil
}

func (s *Store) attachLegs(ctx context.Context, groups []Group, raw bool) error {
	index := make(map[int64]int, len(groups))
	ids := make([]any, 0, len(groups))

	for i, g := range groups {
		index[g.ID] = i
		ids = append(ids, g.ID)
		groups[i].Legs = []Message{}
	}

	cols := columns
	if raw {
		cols += ", raw"
	}

	rows, err := s.readers.QueryContext(ctx, `SELECT `+cols+` FROM signalling_messages WHERE parent_id IN (`+ // #nosec G202
		strings.Repeat("?, ", len(ids)-1)+`?) ORDER BY id`, ids...)
	if err != nil {
		return fmt.Errorf("list signalling message legs: %w", err)
	}

	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var (
			m    Message
			dest []any
		)

		if raw {
			dest = append(dest, &m.Raw)
		}

		if err := scan(rows, &m, nil, dest...); err != nil {
			return fmt.Errorf("list signalling message legs: %w", err)
		}

		i := index[m.ParentID]
		groups[i].Legs = append(groups[i].Legs, m)
	}

	if err := rows.Err(); err != nil {
		return fmt.Errorf("list signalling message legs: %w", err)
	}

	return nil
}

func (f Filter) where() (string, []any) {
	clauses := []string{"m.parent_id IS NULL"}

	var args []any

	add := func(clause string, values ...any) {
		clauses = append(clauses, clause)
		args = append(args, values...)
	}

	if !f.Start.IsZero() {
		add("m.timestamp >= ?", f.Start.UnixMilli())
	}

	if !f.End.IsZero() {
		add("m.timestamp < ?", f.End.UnixMilli())
	}

	for _, c := range []struct{ column, value string }{
		{"protocol", f.Protocol}, {"side", f.Side}, {"direction", f.Direction}, {"message_type", f.MessageType},
	} {
		if c.value != "" {
			add("m."+c.column+" = ?", c.value)
		}
	}

	switch f.Flow {
	case Uplink:
		add("((m.side = ? AND m.direction = ?) OR (m.side = ? AND m.direction = ?))", Radio, Received, Core, Sent)
	case Downlink:
		add("((m.side = ? AND m.direction = ?) OR (m.side = ? AND m.direction = ?))", Core, Received, Radio, Sent)
	}

	if f.RadioRef != "" {
		add(`(m.radio_ref = ? OR EXISTS (SELECT 1 FROM signalling_messages c WHERE c.parent_id = m.id AND c.radio_ref = ?))`,
			f.RadioRef, f.RadioRef)
	}

	if f.OperatorID != 0 {
		add(`(m.operator_id = ? OR EXISTS (SELECT 1 FROM signalling_messages c WHERE c.parent_id = m.id AND c.operator_id = ?))`,
			f.OperatorID, f.OperatorID)
	}

	return strings.Join(clauses, " AND "), args
}

func scan(row interface{ Scan(dest ...any) error }, m *Message, total *int, extra ...any) error {
	var (
		parent, operator sql.NullInt64
		radio            sql.NullString
		at               int64
	)

	dest := []any{
		&m.ID, &parent, &at, &m.Protocol, &m.Side, &m.Direction, &m.MessageType, &m.LocalAddress,
		&m.RemoteAddress, &radio, &operator,
	}
	if total != nil {
		dest = append(dest, total)
	}

	if err := row.Scan(append(dest, extra...)...); err != nil {
		return err
	}

	m.ParentID, m.OperatorID, m.RadioRef = parent.Int64, operator.Int64, radio.String
	m.Timestamp = time.UnixMilli(at).UTC()

	return nil
}

func (s *Store) Size(ctx context.Context) (int64, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.writer == nil {
		return 0, ErrUnavailable
	}

	return s.sizeLocked(ctx)
}

func (s *Store) sizeLocked(ctx context.Context) (int64, error) {
	var pages, size int64
	if err := s.writer.QueryRowContext(ctx, "PRAGMA page_count").Scan(&pages); err != nil {
		return 0, fmt.Errorf("read the size of the signalling messages: %w", err)
	}

	if err := s.writer.QueryRowContext(ctx, "PRAGMA page_size").Scan(&size); err != nil {
		return 0, fmt.Errorf("read the size of the signalling messages: %w", err)
	}

	return pages * size, nil
}

func (s *Store) Prune(ctx context.Context, before time.Time, maxBytes int64) error {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.writer == nil {
		return ErrUnavailable
	}

	var first sql.NullInt64
	if err := s.writer.QueryRowContext(ctx, `SELECT MIN(id) FROM signalling_messages WHERE timestamp >= ?`,
		before.UnixMilli()).Scan(&first); err != nil {
		return fmt.Errorf("prune signalling messages: %w", err)
	}

	limit := int64(math.MaxInt64)
	if first.Valid {
		limit = first.Int64
	}

	for {
		var cut sql.NullInt64
		if err := s.writer.QueryRowContext(ctx, `SELECT id FROM signalling_messages ORDER BY id LIMIT 1 OFFSET ?`,
			pruneBatch).Scan(&cut); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("prune signalling messages: %w", err)
		}

		if !cut.Valid || cut.Int64 >= limit {
			if err := s.deleteBefore(ctx, limit); err != nil {
				return err
			}

			break
		}

		if err := s.deleteBefore(ctx, cut.Int64); err != nil {
			return err
		}
	}

	for {
		if err := s.vacuum(ctx); err != nil {
			return err
		}

		size, err := s.sizeLocked(ctx)
		if err != nil {
			return err
		}

		if size <= maxBytes {
			return nil
		}

		var cut sql.NullInt64
		if err := s.writer.QueryRowContext(ctx, `SELECT id FROM signalling_messages ORDER BY id LIMIT 1 OFFSET ?`,
			pruneBatch).Scan(&cut); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("prune signalling messages: %w", err)
		}

		if !cut.Valid {
			if _, err := s.writer.ExecContext(ctx, "DELETE FROM signalling_messages"); err != nil {
				return fmt.Errorf("prune signalling messages: %w", err)
			}

			return s.vacuum(ctx)
		}

		if err := s.deleteBefore(ctx, cut.Int64); err != nil {
			return err
		}
	}
}

func (s *Store) deleteBefore(ctx context.Context, id int64) error {
	if _, err := s.writer.ExecContext(ctx, `DELETE FROM signalling_messages WHERE id < ?1 OR parent_id < ?1`,
		id); err != nil {
		return fmt.Errorf("prune signalling messages: %w", err)
	}

	return nil
}

func (s *Store) vacuum(ctx context.Context) error {
	rows, err := s.writer.QueryContext(ctx, "PRAGMA incremental_vacuum")
	if err != nil {
		return fmt.Errorf("prune signalling messages: %w", err)
	}

	for rows.Next() {
	}

	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("prune signalling messages: %w", err)
	}

	if _, err := s.writer.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		return fmt.Errorf("prune signalling messages: %w", err)
	}

	return nil
}

func nullInt(v int64) sql.NullInt64 {
	return sql.NullInt64{Int64: v, Valid: v != 0}
}

func nullString(v string) sql.NullString {
	return sql.NullString{String: v, Valid: v != ""}
}
