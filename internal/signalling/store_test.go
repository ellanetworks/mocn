package signalling

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func openStore(t *testing.T) *Store {
	t.Helper()

	s, err := Open(t.Context(), filepath.Join(t.TempDir(), "signalling_messages.db"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = s.Close() })

	return s
}

var t0 = time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)

func msg(id, parent int64, at time.Time, side, direction, typ, radio string, operator int64) Message {
	return Message{
		ID: id, ParentID: parent, Timestamp: at, Protocol: S1AP, Side: side, Direction: direction, MessageType: typ,
		LocalAddress: "10.0.0.1:36412", RemoteAddress: "10.0.0.2:36412", RadioRef: radio, OperatorID: operator,
		Raw: []byte{byte(id)},
	}
}

func seed(t *testing.T, s *Store) {
	t.Helper()

	if err := s.Insert(t.Context(), []Message{
		msg(1, 0, t0, Radio, Received, "InitialUEMessage", "enb-1", 0),
		msg(2, 1, t0.Add(time.Millisecond), Core, Sent, "InitialUEMessage", "", 7),
		msg(3, 0, t0.Add(time.Second), Core, Received, "Paging", "", 8),
		msg(4, 3, t0.Add(time.Second), Radio, Sent, "Paging", "enb-1", 8),
		msg(5, 3, t0.Add(time.Second), Radio, Sent, "Paging", "enb-2", 8),
		msg(6, 0, t0.Add(2*time.Second), Radio, Received, "UplinkNASTransport", "enb-3", 0),
	}); err != nil {
		t.Fatal(err)
	}
}

func ids(groups []Group) [][]int64 {
	out := make([][]int64, 0, len(groups))

	for _, g := range groups {
		row := []int64{g.ID}
		for _, l := range g.Legs {
			row = append(row, l.ID)
		}

		out = append(out, row)
	}

	return out
}

func equalIDs(a, b [][]int64) bool {
	return slices.EqualFunc(a, b, slices.Equal)
}

func TestListGroupsLegsUnderTheirMessage(t *testing.T) {
	t.Parallel()

	s := openStore(t)
	seed(t, s)

	groups, total, _, err := s.List(t.Context(), Filter{}, 1, 10)
	if err != nil {
		t.Fatal(err)
	}

	if want := [][]int64{{6}, {3, 4, 5}, {1, 2}}; total != 3 || !equalIDs(ids(groups), want) {
		t.Fatalf("list = %v (total %d), want %v (total 3)", ids(groups), total, want)
	}

	if groups[0].Raw != nil || groups[1].Legs[0].Raw != nil {
		t.Fatal("a list carries raw messages")
	}

	l := groups[2].Legs[0]
	if l.Side != Core || l.Direction != Sent || l.OperatorID != 7 || l.RadioRef != "" || !l.Timestamp.Equal(t0.Add(time.Millisecond)) {
		t.Fatalf("leg = %+v", l)
	}
}

func TestListFilters(t *testing.T) {
	t.Parallel()

	s := openStore(t)
	seed(t, s)

	for _, tc := range []struct {
		name   string
		filter Filter
		want   [][]int64
	}{
		{"radio of the message", Filter{RadioRef: "enb-3"}, [][]int64{{6}}},
		{"radio of a leg", Filter{RadioRef: "enb-2"}, [][]int64{{3, 4, 5}}},
		{"operator of a leg", Filter{OperatorID: 7}, [][]int64{{1, 2}}},
		{"operator of the message", Filter{OperatorID: 8}, [][]int64{{3, 4, 5}}},
		{"side", Filter{Side: Core}, [][]int64{{3, 4, 5}}},
		{"message type", Filter{MessageType: "InitialUEMessage"}, [][]int64{{1, 2}}},
		{"time", Filter{Start: t0.Add(time.Second), End: t0.Add(2 * time.Second)}, [][]int64{{3, 4, 5}}},
		{"protocol", Filter{Protocol: NGAP}, [][]int64{}},
	} {
		groups, total, _, err := s.List(t.Context(), tc.filter, 1, 10)
		if err != nil {
			t.Fatal(err)
		}

		if !equalIDs(ids(groups), tc.want) || total != len(tc.want) {
			t.Errorf("%s: list = %v (total %d), want %v", tc.name, ids(groups), total, tc.want)
		}
	}
}

func TestListFiltersByFlow(t *testing.T) {
	t.Parallel()

	s := openStore(t)
	seed(t, s)

	if err := s.Insert(t.Context(), []Message{
		msg(7, 0, t0.Add(3*time.Second), Core, Sent, "S1SetupRequest", "", 7),
		msg(8, 0, t0.Add(4*time.Second), Radio, Sent, "ENBConfigurationUpdate", "enb-1", 0),
	}); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		flow string
		want [][]int64
	}{
		{Uplink, [][]int64{{7}, {6}, {1, 2}}},
		{Downlink, [][]int64{{8}, {3, 4, 5}}},
	} {
		groups, total, _, err := s.List(t.Context(), Filter{Flow: tc.flow}, 1, 10)
		if err != nil {
			t.Fatal(err)
		}

		if !equalIDs(ids(groups), tc.want) || total != len(tc.want) {
			t.Errorf("%s: list = %v (total %d), want %v", tc.flow, ids(groups), total, tc.want)
		}
	}
}

func TestListPagesCountEveryMessage(t *testing.T) {
	t.Parallel()

	s := openStore(t)
	seed(t, s)

	groups, total, _, err := s.List(t.Context(), Filter{}, 2, 2)
	if err != nil {
		t.Fatal(err)
	}

	if want := [][]int64{{1, 2}}; total != 3 || !equalIDs(ids(groups), want) {
		t.Fatalf("page 2 = %v (total %d), want %v (total 3)", ids(groups), total, want)
	}

	groups, total, _, err = s.List(t.Context(), Filter{}, 3, 2)
	if err != nil {
		t.Fatal(err)
	}

	if len(groups) != 0 || total != 3 {
		t.Fatalf("page 3 = %v (total %d), want none (total 3)", ids(groups), total)
	}
}

func TestGetReturnsTheMessageOfALeg(t *testing.T) {
	t.Parallel()

	s := openStore(t)
	seed(t, s)

	for _, id := range []int64{3, 5} {
		g, err := s.Get(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}

		if !equalIDs(ids([]Group{g}), [][]int64{{3, 4, 5}}) || !bytes.Equal(g.Raw, []byte{3}) ||
			!bytes.Equal(g.Legs[1].Raw, []byte{5}) {
			t.Fatalf("get %d = %+v", id, g)
		}
	}

	if _, err := s.Get(t.Context(), 99); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get 99: err = %v, want ErrNotFound", err)
	}
}

func TestPruneByAgeDeletesWholeMessages(t *testing.T) {
	t.Parallel()

	s := openStore(t)
	seed(t, s)

	if err := s.Prune(t.Context(), t0.Add(time.Second), 1<<40); err != nil {
		t.Fatal(err)
	}

	groups, _, _, err := s.List(t.Context(), Filter{}, 1, 10)
	if err != nil {
		t.Fatal(err)
	}

	if want := [][]int64{{6}, {3, 4, 5}}; !equalIDs(ids(groups), want) {
		t.Fatalf("after pruning = %v, want %v", ids(groups), want)
	}
}

func TestPruneBySizeDeletesTheOldestFirst(t *testing.T) {
	t.Parallel()

	s := openStore(t)

	const n = 3 * pruneBatch

	batch := make([]Message, 0, n)
	for i := range int64(n) {
		m := msg(i+1, 0, t0.Add(time.Duration(i)*time.Millisecond), Radio, Received, "Paging", "enb-1", 0)
		m.Raw = bytes.Repeat([]byte{1}, 200)
		batch = append(batch, m)
	}

	if err := s.Insert(t.Context(), batch); err != nil {
		t.Fatal(err)
	}

	full, err := s.Size(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	limit := full / 2
	if err := s.Prune(t.Context(), t0, limit); err != nil {
		t.Fatal(err)
	}

	size, err := s.Size(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if size > limit {
		t.Fatalf("size = %d after pruning, want at most %d", size, limit)
	}

	groups, total, _, err := s.List(t.Context(), Filter{}, 1, 1)
	if err != nil {
		t.Fatal(err)
	}

	if total == 0 || total >= n || groups[0].ID != n {
		t.Fatalf("after pruning: total %d, newest %v, want the newest kept and the oldest deleted", total, ids(groups))
	}
}

func TestClearEmptiesTheFile(t *testing.T) {
	t.Parallel()

	s := openStore(t)
	seed(t, s)

	if err := s.Clear(t.Context()); err != nil {
		t.Fatal(err)
	}

	if _, total, _, err := s.List(t.Context(), Filter{}, 1, 10); err != nil || total != 0 {
		t.Fatalf("after clearing: total %d, err %v", total, err)
	}

	seed(t, s)

	if _, total, _, err := s.List(t.Context(), Filter{}, 1, 10); err != nil || total != 3 {
		t.Fatalf("after recording again: total %d, err %v", total, err)
	}
}

func TestOpenReplacesACorruptFile(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "signalling_messages.db")
	if err := os.WriteFile(path, bytes.Repeat([]byte("not a database"), 512), 0o600); err != nil {
		t.Fatal(err)
	}

	s, err := Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = s.Close() }()

	seed(t, s)

	if id, err := s.MaxID(t.Context()); err != nil || id != 6 {
		t.Fatalf("max id = %d, err %v", id, err)
	}
}

func BenchmarkInsert(b *testing.B) {
	s, err := Open(b.Context(), filepath.Join(b.TempDir(), "signalling_messages.db"))
	if err != nil {
		b.Fatal(err)
	}

	defer func() { _ = s.Close() }()

	batch := make([]Message, batchSize)
	next := int64(0)

	b.ReportAllocs()

	for b.Loop() {
		for i := range batch {
			next++
			batch[i] = msg(next, next/2, t0, Radio, Received, "UplinkNASTransport", "eNB:001-01:MacroeNB-0019b", 1)
			batch[i].Raw = bytes.Repeat([]byte{1}, 150)
		}

		if err := s.Insert(b.Context(), batch); err != nil {
			b.Fatal(err)
		}
	}

	b.ReportMetric(float64(b.N*batchSize)/b.Elapsed().Seconds(), "rows/s")
}

func TestPruneByAgeDeletesManyMessagesInBatches(t *testing.T) {
	t.Parallel()

	s := openStore(t)

	const old = 2*pruneBatch + pruneBatch/2

	batch := make([]Message, 0, old+2)
	for i := range int64(old) {
		batch = append(batch, msg(i+1, 0, t0, Radio, Received, "UplinkNASTransport", "enb-1", 0))
	}

	batch = append(batch,
		msg(old+1, 0, t0.Add(time.Hour), Radio, Received, "UplinkNASTransport", "enb-1", 0),
		msg(old+2, old+1, t0.Add(time.Hour), Core, Sent, "UplinkNASTransport", "", 7))

	if err := s.Insert(t.Context(), batch); err != nil {
		t.Fatal(err)
	}

	if err := s.Prune(t.Context(), t0.Add(time.Minute), 1<<40); err != nil {
		t.Fatal(err)
	}

	groups, total, _, err := s.List(t.Context(), Filter{}, 1, 10)
	if err != nil {
		t.Fatal(err)
	}

	if want := [][]int64{{old + 1, old + 2}}; !equalIDs(ids(groups), want) || total != 1 {
		t.Fatalf("after pruning = %v (total %d), want %v", ids(groups), total, want)
	}
}

func TestAFailedClearLeavesTheStoreUnavailableUntilReopened(t *testing.T) {
	t.Parallel()

	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}

	dir := t.TempDir()

	s, err := Open(t.Context(), filepath.Join(dir, "signalling_messages.db"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = s.Close() })
	seed(t, s)

	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	if err := s.Clear(t.Context()); err == nil {
		t.Fatal("clear succeeded in a read-only directory")
	}

	m := msg(9, 0, t0, Radio, Received, "Paging", "enb-1", 0)

	if err := s.Insert(t.Context(), []Message{m}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("insert = %v, want %v", err, ErrUnavailable)
	}

	if _, _, _, err := s.List(t.Context(), Filter{}, 1, 10); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("list = %v, want %v", err, ErrUnavailable)
	}

	if _, err := s.Get(t.Context(), 1); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("get = %v, want %v", err, ErrUnavailable)
	}

	if _, err := s.Size(t.Context()); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("size = %v, want %v", err, ErrUnavailable)
	}

	if err := s.Prune(t.Context(), t0, 1<<40); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("prune = %v, want %v", err, ErrUnavailable)
	}

	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}

	if err := s.Reopen(t.Context()); err != nil {
		t.Fatal(err)
	}

	if err := s.Insert(t.Context(), []Message{m}); err != nil {
		t.Fatalf("insert after reopening = %v", err)
	}
}

func TestListCapsTheCount(t *testing.T) {
	t.Parallel()

	s := openStore(t)

	batch := make([]Message, 0, MaxCount+1)
	for i := range int64(MaxCount) {
		batch = append(batch, msg(i+1, 0, t0, Radio, Received, "UplinkNASTransport", "enb-1", 0))
	}

	if err := s.Insert(t.Context(), batch); err != nil {
		t.Fatal(err)
	}

	if _, total, capped, err := s.List(t.Context(), Filter{}, 1, 10); err != nil || total != MaxCount || capped {
		t.Fatalf("count = %d (capped %v), %v, want %d", total, capped, err, MaxCount)
	}

	if err := s.Insert(t.Context(), []Message{
		msg(MaxCount+1, 0, t0, Radio, Received, "UplinkNASTransport", "enb-1", 0),
	}); err != nil {
		t.Fatal(err)
	}

	groups, total, capped, err := s.List(t.Context(), Filter{}, 1, 10)
	if err != nil || total != MaxCount || !capped {
		t.Fatalf("count = %d (capped %v), %v, want %d capped", total, capped, err, MaxCount)
	}

	if len(groups) != 10 || groups[0].ID != MaxCount+1 {
		t.Fatalf("first page starts at %d with %d messages", groups[0].ID, len(groups))
	}
}
