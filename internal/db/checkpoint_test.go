package db

import (
	"database/sql"
	"encoding/binary"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func fastCheckpoints(t *testing.T) {
	t.Helper()

	previous := checkpointInterval
	checkpointInterval = 20 * time.Millisecond

	t.Cleanup(func() { checkpointInterval = previous })
}

func walFrames(t *testing.T, d *DB) int {
	t.Helper()

	var busy, frames, done int
	if err := d.writer.QueryRowContext(t.Context(), "PRAGMA wal_checkpoint(PASSIVE)").Scan(&busy, &frames, &done); err != nil {
		t.Fatalf("wal_checkpoint: %v", err)
	}

	return frames
}

func writeRadios(t *testing.T, d *DB, prefix string, n int) {
	t.Helper()

	w := TrafficWrite{Volumes: map[TrafficKey]TrafficVolume{}}
	for i := range n {
		w.Volumes[TrafficKey{Bucket: trafficHour, OperatorID: 1, PLMN: "00101", Radio: fmt.Sprintf("%s-%d", prefix, i)}] = TrafficVolume{UplinkBytes: 1}
	}

	if err := d.WriteTraffic(t.Context(), w); err != nil {
		t.Errorf("WriteTraffic: %v", err)
	}
}

func TestRestartRewindsWALAfterReaders(t *testing.T) {
	ctx := t.Context()
	d := openTestDB(t)

	writeRadios(t, d, "first", 50)

	tx, err := d.reader().BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatalf("BeginTx: %v", err)
	}

	var n int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM traffic").Scan(&n); err != nil {
		t.Fatalf("read: %v", err)
	}

	writeRadios(t, d, "second", 50)

	before := walFrames(t, d)

	go func() {
		time.Sleep(walRestartWait / 4)

		_ = tx.Rollback()
	}()

	if err := restart(ctx, d.writer); err != nil {
		t.Fatalf("restart: %v", err)
	}

	writeRadios(t, d, "after", 1)

	if after := walFrames(t, d); after >= before {
		t.Fatalf("WAL frames after restart = %d, before %d", after, before)
	}

	var wait int
	if err := d.writer.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&wait); err != nil || wait != 5000 {
		t.Fatalf("busy_timeout after restart = %d, %v", wait, err)
	}
}

func walSequence(path string) (uint32, bool) {
	f, err := os.Open(path + "-wal")
	if err != nil {
		return 0, false
	}

	defer func() { _ = f.Close() }()

	var header [16]byte
	if _, err := f.ReadAt(header[:], 0); err != nil {
		return 0, false
	}

	return binary.BigEndian.Uint32(header[12:]), true
}

func TestWALRestartsUnderTrafficQueries(t *testing.T) {
	fastCheckpoints(t)

	d := openTestDB(t)
	hours := 2000

	if _, err := d.writer.ExecContext(t.Context(), `WITH RECURSIVE h(b) AS (SELECT ? UNION ALL SELECT b + 3600 FROM h WHERE b + 3600 < ?),
			r(n) AS (SELECT 0 UNION ALL SELECT n + 1 FROM r WHERE n < 999)
		INSERT INTO traffic (bucket, operator_id, plmn, radio, uplink_bytes, downlink_bytes)
		SELECT b, 1 + n % 2, '00101', 'load-' || n, n, b % 1000 FROM h, r`,
		trafficHour.Add(-time.Duration(hours)*time.Hour).Unix(), trafficHour.Unix()); err != nil {
		t.Fatalf("preload: %v", err)
	}

	if _, err := d.writer.ExecContext(t.Context(), "PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		t.Fatalf("wal_checkpoint: %v", err)
	}

	var (
		wg       sync.WaitGroup
		restarts atomic.Int64
		peak     atomic.Int64
		done     atomic.Bool
	)

	deadline := time.Now().Add(2 * time.Minute)
	running := func() bool { return !done.Load() && time.Now().Before(deadline) }

	for w := range 4 {
		wg.Go(func() {
			for i := 0; running(); i++ {
				writeRadios(t, d, fmt.Sprintf("write-%d-%d", w, i), 20)
			}
		})
	}

	for range 2 {
		wg.Go(func() {
			for running() {
				if _, err := d.QueryTraffic(t.Context(), TrafficQuery{
					Start: trafficHour.Add(-time.Duration(hours) * time.Hour), End: trafficHour.Add(time.Hour),
					Step: 24 * time.Hour, GroupBy: TrafficGroupOperator,
				}); err != nil {
					t.Errorf("QueryTraffic: %v", err)
				}
			}
		})
	}

	wg.Go(func() {
		defer done.Store(true)

		last, seen := walSequence(d.path)

		for running() {
			if seq, ok := walSequence(d.path); ok {
				if seen && seq != last {
					restarts.Add(1)
					return
				}

				last, seen = seq, true
			}

			if info, err := os.Stat(d.path + "-wal"); err == nil && info.Size() > peak.Load() {
				peak.Store(info.Size())
			}

			if peak.Load() > 4*walSizeLimit {
				return
			}

			time.Sleep(time.Millisecond)
		}
	})

	wg.Wait()

	t.Logf("WAL restarted %d times, peak %d bytes", restarts.Load(), peak.Load())

	if restarts.Load() == 0 {
		t.Fatal("the WAL never restarted under traffic queries")
	}
}
