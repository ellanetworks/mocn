package traffic

import (
	"context"
	"errors"
	"maps"
	"testing"
	"time"

	"github.com/ellanetworks/mocn/internal/db"
	"github.com/ellanetworks/mocn/internal/gtpu"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

var (
	hour     = time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	errWrite = errors.New("write failed")
)

type fakeStore struct {
	writeErr error
	writes   []db.TrafficWrite
	pruned   []time.Time
}

func (f *fakeStore) WriteTraffic(_ context.Context, w db.TrafficWrite) error {
	if f.writeErr != nil {
		return f.writeErr
	}

	copied := w
	copied.Volumes = maps.Clone(w.Volumes)
	f.writes = append(f.writes, copied)

	return nil
}

func (f *fakeStore) GetTrafficSettings(context.Context) (db.TrafficSettings, error) {
	return db.TrafficSettings{RetentionDays: 90}, nil
}

func (f *fakeStore) PruneTraffic(_ context.Context, before time.Time) error {
	f.pruned = append(f.pruned, before)
	return nil
}

func (f *fakeStore) ListOperators(context.Context) ([]db.Operator, error) {
	return []db.Operator{{ID: 7, Name: "op"}, {ID: 8, Name: "other"}}, nil
}

type harness struct {
	l     *Ledger
	store *fakeStore
	now   time.Time
	usage map[gtpu.UsageKey]gtpu.Counters
}

func newHarness(t *testing.T, store *fakeStore) *harness {
	t.Helper()

	h := &harness{store: store, now: hour.Add(30 * time.Minute)}
	h.l = New(Config{
		Store: store, Now: func() time.Time { return h.now }, MaxKeys: 2,
		Usage: func() map[gtpu.UsageKey]gtpu.Counters {
			u := h.usage
			h.usage = nil

			return u
		},
	})

	return h
}

func uplink(radio string) gtpu.UsageKey {
	return gtpu.UsageKey{Operator: 7, PLMN: "00101", Radio: radio, Direction: "uplink"}
}

func TestFlushWritesTheDrainedTraffic(t *testing.T) {
	h := newHarness(t, &fakeStore{})

	forwarded := uplink("eNB:1")
	forwarded.Forwarding = true
	downlink := uplink("eNB:1")
	downlink.Direction = "downlink"

	h.usage = map[gtpu.UsageKey]gtpu.Counters{
		uplink("eNB:1"): {Packets: 1, Bytes: 100}, downlink: {Packets: 2, Bytes: 200}, forwarded: {Packets: 3, Bytes: 300},
	}

	if !h.l.flush(t.Context()) {
		t.Fatal("flush failed")
	}

	if len(h.store.writes) != 1 {
		t.Fatalf("%d writes, want 1", len(h.store.writes))
	}

	w := h.store.writes[0]
	want := db.TrafficVolume{
		UplinkBytes: 100, UplinkPackets: 1, DownlinkBytes: 200, DownlinkPackets: 2, ForwardedUplinkBytes: 300,
		ForwardedUplinkPackets: 3,
	}

	if got := w.Volumes[db.TrafficKey{Bucket: hour, OperatorID: 7, PLMN: "00101", Radio: "eNB:1"}]; got != want || len(w.Volumes) != 1 {
		t.Fatalf("volumes = %+v, want %+v", w.Volumes, want)
	}

	if w.Operators[7] != "op" || len(w.Operators) != 1 {
		t.Fatalf("operator names = %v", w.Operators)
	}
}

func TestAFailedWriteIsRetried(t *testing.T) {
	h := newHarness(t, &fakeStore{writeErr: errWrite})

	h.usage = map[gtpu.UsageKey]gtpu.Counters{uplink("eNB:1"): {Packets: 1, Bytes: 100}}
	if h.l.flush(t.Context()) {
		t.Fatal("flush succeeded")
	}

	h.store.writeErr = nil
	h.now = h.now.Add(time.Hour)
	h.usage = map[gtpu.UsageKey]gtpu.Counters{uplink("eNB:1"): {Packets: 2, Bytes: 200}}

	if !h.l.flush(t.Context()) {
		t.Fatal("flush failed")
	}

	w := h.store.writes[0]
	first := db.TrafficKey{Bucket: hour, OperatorID: 7, PLMN: "00101", Radio: "eNB:1"}
	second := first
	second.Bucket = hour.Add(time.Hour)

	if w.Volumes[first].UplinkBytes != 100 || w.Volumes[second].UplinkBytes != 200 {
		t.Fatalf("write = %+v", w)
	}
}

func TestATimedOutWriteIsNotRetried(t *testing.T) {
	h := newHarness(t, &fakeStore{writeErr: context.DeadlineExceeded})

	h.usage = map[gtpu.UsageKey]gtpu.Counters{uplink("eNB:1"): {Packets: 1, Bytes: 100}}
	h.l.flush(t.Context())

	h.store.writeErr = nil
	h.l.flush(t.Context())

	if w := h.store.writes[0]; len(w.Volumes) != 0 {
		t.Fatalf("write = %+v, want nothing retried", w)
	}

	if got := testutil.ToFloat64(h.l.dropped.WithLabelValues(dropTimeout)); got != 100 {
		t.Fatalf("dropped bytes = %v, want 100", got)
	}
}

func TestAFullLedgerDropsNewKeys(t *testing.T) {
	h := newHarness(t, &fakeStore{writeErr: errWrite})

	h.usage = map[gtpu.UsageKey]gtpu.Counters{uplink("eNB:1"): {Bytes: 1}, uplink("eNB:2"): {Bytes: 2}}
	h.l.flush(t.Context())

	h.usage = map[gtpu.UsageKey]gtpu.Counters{uplink("eNB:1"): {Bytes: 4}, uplink("eNB:3"): {Bytes: 8}}
	h.l.flush(t.Context())

	h.store.writeErr = nil
	h.l.flush(t.Context())

	w := h.store.writes[0]
	if len(w.Volumes) != 2 {
		t.Fatalf("write = %+v", w)
	}

	if got := w.Volumes[db.TrafficKey{Bucket: hour, OperatorID: 7, PLMN: "00101", Radio: "eNB:1"}].UplinkBytes; got != 5 {
		t.Fatalf("eNB:1 bytes = %d, want 5", got)
	}

	if got := testutil.ToFloat64(h.l.dropped.WithLabelValues(dropLedgerFull)); got != 8 {
		t.Fatalf("dropped bytes = %v, want 8", got)
	}
}

func TestRunWritesOnStopAndPrunes(t *testing.T) {
	store := &fakeStore{}
	h := newHarness(t, store)

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})

	go func() {
		defer close(done)

		h.l.Run(ctx)
	}()

	cancel()
	<-done

	if len(store.writes) != 1 {
		t.Fatalf("writes = %+v, want one final write", store.writes)
	}

	if len(store.pruned) != 1 || !store.pruned[0].Equal(hour.Add(-90*24*time.Hour)) {
		t.Fatalf("pruned = %v", store.pruned)
	}
}

func TestAFailedFinalWriteIsCountedAsShutdownLoss(t *testing.T) {
	h := newHarness(t, &fakeStore{writeErr: errWrite})

	h.usage = map[gtpu.UsageKey]gtpu.Counters{uplink("eNB:1"): {Bytes: 100}}
	h.l.close(t.Context())

	if got := testutil.ToFloat64(h.l.dropped.WithLabelValues(dropShutdown)); got != 100 {
		t.Fatalf("dropped bytes = %v, want 100", got)
	}
}

func TestWaitStopsBeforeTheHourBoundary(t *testing.T) {
	h := newHarness(t, &fakeStore{})

	if got := h.l.wait(hour.Add(10 * time.Minute)); got != time.Minute {
		t.Fatalf("wait = %v, want a minute", got)
	}

	if got := h.l.wait(hour.Add(59*time.Minute + 30*time.Second)); got != 29*time.Second {
		t.Fatalf("wait = %v, want up to a second before the boundary", got)
	}
}

func TestMetricsArePreinitialised(t *testing.T) {
	h := newHarness(t, &fakeStore{})

	for _, c := range h.l.Collectors() {
		if problems, err := testutil.CollectAndLint(c); err != nil || len(problems) > 0 {
			t.Fatalf("lint = %v, %v", problems, err)
		}
	}

	if n := testutil.CollectAndCount(h.l.dropped); n != 4 {
		t.Fatalf("%d dropped series, want 4", n)
	}
}

func TestInvalidKeysAreCountedAsDropped(t *testing.T) {
	h := newHarness(t, &fakeStore{})

	h.usage = map[gtpu.UsageKey]gtpu.Counters{{Operator: 7, PLMN: "001", Radio: "eNB:1", Direction: "uplink"}: {Bytes: 9}}
	h.l.flush(t.Context())

	if got := testutil.ToFloat64(h.l.dropped.WithLabelValues(dropInvalidKey)); got != 9 {
		t.Fatalf("dropped bytes = %v, want 9", got)
	}
}
