package signalling

import (
	"context"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
)

type radio string

func (r radio) Ref() string { return string(r) }

func newRecorder(t *testing.T) *Recorder {
	t.Helper()

	r, err := NewRecorder(t.Context(), Config{
		Store:        openStore(t),
		MessageTypes: map[string]func([]byte) string{S1AP: func(b []byte) string { return "Type" + string(b) }},
		Now:          func() time.Time { return t0 },
	})
	if err != nil {
		t.Fatal(err)
	}

	r.Configure(true, Retention{Days: 7, MaxSizeGB: 10})

	return r
}

func run(t *testing.T, r *Recorder, record func(ctx context.Context)) []Group {
	t.Helper()

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})

	go func() {
		defer close(done)

		r.Run(ctx)
	}()

	record(t.Context())
	cancel()
	<-done

	groups, _, _, err := r.store.List(t.Context(), Filter{}, 1, 100)
	if err != nil {
		t.Fatal(err)
	}

	return groups
}

func TestSentMessagesLinkToTheReceivedOne(t *testing.T) {
	t.Parallel()

	r := newRecorder(t)

	groups := run(t, r, func(ctx context.Context) {
		in := r.Received(ctx, S1AP, Leg{Side: Radio, Radio: radio("enb-1")}, []byte("A"))
		r.Sent(in, S1AP, Leg{Side: Core, OperatorID: 7}, []byte("B"))
		r.Sent(ctx, S1AP, Leg{Side: Radio, Radio: radio("enb-2"), OperatorID: 7}, []byte("C"))
	})

	if want := [][]int64{{3}, {1, 2}}; !equalIDs(ids(groups), want) {
		t.Fatalf("groups = %v, want %v", ids(groups), want)
	}

	in, out := groups[1].Message, groups[1].Legs[0]
	if in.MessageType != "TypeA" || in.RadioRef != "enb-1" || in.Direction != Received || in.Side != Radio {
		t.Fatalf("received = %+v", in)
	}

	if out.MessageType != "TypeB" || out.OperatorID != 7 || out.Direction != Sent || out.Side != Core {
		t.Fatalf("sent = %+v", out)
	}

	if got := testutil.ToFloat64(r.recorded.WithLabelValues(S1AP, Radio, Sent)); got != 1 {
		t.Fatalf("recorded radio sent = %v, want 1", got)
	}
}

func TestRecordingCopiesTheMessage(t *testing.T) {
	t.Parallel()

	r := newRecorder(t)
	buf := []byte("A")

	groups := run(t, r, func(ctx context.Context) {
		r.Received(ctx, S1AP, Leg{Side: Radio}, buf)
		buf[0] = 'X'
	})

	g, err := r.store.Get(t.Context(), groups[0].ID)
	if err != nil {
		t.Fatal(err)
	}

	if string(g.Raw) != "A" {
		t.Fatalf("raw = %q, want the message as received", g.Raw)
	}
}

func TestDisabledRecordsNothing(t *testing.T) {
	t.Parallel()

	r := newRecorder(t)
	r.Configure(false, Retention{Days: 7, MaxSizeGB: 10})

	groups := run(t, r, func(ctx context.Context) {
		in := r.Received(ctx, S1AP, Leg{Side: Radio}, []byte("A"))
		r.Sent(in, S1AP, Leg{Side: Core}, []byte("B"))
	})

	if len(groups) != 0 {
		t.Fatalf("groups = %v, want none", ids(groups))
	}
}

func TestDisabledDoesNotAllocate(t *testing.T) {
	r := newRecorder(t)
	r.Configure(false, Retention{})

	var nilRecorder *Recorder

	ctx := t.Context()
	msg := []byte("A")

	allocs := testing.AllocsPerRun(100, func() {
		in := r.Received(ctx, S1AP, Leg{Side: Radio}, msg)
		r.Sent(in, S1AP, Leg{Side: Core}, msg)
		nilRecorder.Sent(nilRecorder.Received(ctx, S1AP, Leg{}, msg), S1AP, Leg{}, msg)
	})
	if allocs != 0 {
		t.Fatalf("allocs = %v, want 0", allocs)
	}
}

func TestAFullQueueDropsAndCounts(t *testing.T) {
	t.Parallel()

	r := newRecorder(t)

	for range queueSize {
		r.Received(t.Context(), S1AP, Leg{Side: Radio}, []byte("A"))
	}

	in := r.Received(t.Context(), S1AP, Leg{Side: Radio}, []byte("A"))
	r.Sent(in, S1AP, Leg{Side: Core}, []byte("B"))

	if got := testutil.ToFloat64(r.dropped); got != 2 {
		t.Fatalf("dropped = %v, want 2", got)
	}

	if in.Value(parentKey{}) != nil {
		t.Fatal("a dropped message is the parent of the messages sent because of it")
	}
}

func TestIDsContinueAfterARestart(t *testing.T) {
	t.Parallel()

	r := newRecorder(t)
	run(t, r, func(ctx context.Context) { r.Received(ctx, S1AP, Leg{Side: Radio}, []byte("A")) })

	again, err := NewRecorder(t.Context(), Config{Store: r.store})
	if err != nil {
		t.Fatal(err)
	}

	again.Configure(true, Retention{Days: 7, MaxSizeGB: 10})

	groups := run(t, again, func(ctx context.Context) { again.Received(ctx, S1AP, Leg{Side: Radio}, []byte("A")) })
	if want := [][]int64{{2}, {1}}; !equalIDs(ids(groups), want) {
		t.Fatalf("groups = %v, want %v", ids(groups), want)
	}
}

func BenchmarkRecord(b *testing.B) {
	for _, enabled := range []bool{false, true} {
		name := "disabled"
		if enabled {
			name = "enabled"
		}

		b.Run(name, func(b *testing.B) {
			s, err := Open(b.Context(), b.TempDir()+"/signalling_messages.db")
			if err != nil {
				b.Fatal(err)
			}

			defer func() { _ = s.Close() }()

			r, err := NewRecorder(b.Context(), Config{Store: s})
			if err != nil {
				b.Fatal(err)
			}

			r.Configure(enabled, Retention{Days: 7, MaxSizeGB: 10})

			ctx, cancel := context.WithCancel(b.Context())
			done := make(chan struct{})

			go func() {
				defer close(done)

				r.Run(ctx)
			}()

			msg := make([]byte, 120)

			b.ReportAllocs()

			for b.Loop() {
				in := r.Received(b.Context(), S1AP, Leg{Side: Radio}, msg)
				r.Sent(in, S1AP, Leg{Side: Core, OperatorID: 1}, msg)
			}

			b.StopTimer()
			cancel()
			<-done

			b.ReportMetric(testutil.ToFloat64(r.dropped)/float64(b.N), "dropped/op")
		})
	}
}
