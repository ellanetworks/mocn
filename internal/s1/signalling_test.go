package s1_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/ellanetworks/core/s1ap"
	"github.com/ellanetworks/mocn/internal/s1"
	"github.com/ellanetworks/mocn/internal/signalling"
)

func startRecorder(t *testing.T) (*signalling.Recorder, *signalling.Store, func()) {
	t.Helper()

	store, err := signalling.Open(t.Context(), filepath.Join(t.TempDir(), "signalling_messages.db"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = store.Close() })

	rec, err := signalling.NewRecorder(t.Context(), signalling.Config{
		Store: store, MessageTypes: map[string]func([]byte) string{signalling.S1AP: s1.MessageType},
	})
	if err != nil {
		t.Fatal(err)
	}

	rec.Configure(true, signalling.Retention{Days: 7, MaxSizeGB: 10})

	ctx, cancel := context.WithCancel(context.WithoutCancel(t.Context()))
	done := make(chan struct{})

	go func() {
		defer close(done)

		rec.Run(ctx)
	}()

	stop := func() {
		cancel()
		<-done
	}

	t.Cleanup(stop)

	return rec, store, stop
}

func recorded(t *testing.T, store *signalling.Store, f signalling.Filter) []signalling.Group {
	t.Helper()

	groups, _, _, err := store.List(t.Context(), f, 1, 100)
	if err != nil {
		t.Fatal(err)
	}

	return groups
}

func TestSignallingMessagesFollowTheRelay(t *testing.T) {
	t.Parallel()

	skipWithoutSCTP(t)

	rec, store, stop := startRecorder(t)
	x := startTwoOperatorsWith(t, s1.Config{Recorder: rec}, operatorA("127.0.0.139"), operatorB("127.0.0.140"))

	init := initialUE(t, 1)
	init.TAI = s1ap.TAI{PLMNIdentity: plmnID(t, "002", "002"), TAC: 1}
	x.enbAB.Send(t, init)
	expectRaw(t, x.mmeB, "initiating", s1ap.ProcInitialUEMessage)

	x.mmeA.Send(t, paging(t, tai(t, "00101", 1)))
	expectRaw(t, x.enbA, "initiating", s1ap.ProcPaging)
	expectRaw(t, x.enbAB, "initiating", s1ap.ProcPaging)

	stop()

	initial := recorded(t, store, signalling.Filter{MessageType: "InitialUEMessage"})
	if len(initial) != 1 || len(initial[0].Legs) != 1 {
		t.Fatalf("Initial UE Message recorded as %+v, want one message with one leg", initial)
	}

	in, out := initial[0].Message, initial[0].Legs[0]
	if in.Protocol != signalling.S1AP || in.Side != signalling.Radio || in.Direction != signalling.Received ||
		in.RadioRef == "" || in.LocalAddress == "" || in.RemoteAddress == "" {
		t.Fatalf("received from the radio = %+v", in)
	}

	if out.Side != signalling.Core || out.Direction != signalling.Sent || out.OperatorID != 2 ||
		out.MessageType != "InitialUEMessage" {
		t.Fatalf("sent to the MME = %+v", out)
	}

	pages := recorded(t, store, signalling.Filter{MessageType: "Paging"})
	if len(pages) != 1 || len(pages[0].Legs) != 2 {
		t.Fatalf("Paging recorded as %+v, want one message with two legs", pages)
	}

	if p := pages[0].Message; p.Side != signalling.Core || p.Direction != signalling.Received || p.OperatorID != 1 {
		t.Fatalf("received from the MME = %+v", p)
	}

	radios := map[string]bool{}

	for _, l := range pages[0].Legs {
		if l.Side != signalling.Radio || l.Direction != signalling.Sent || l.OperatorID != 1 || l.RadioRef == "" {
			t.Fatalf("sent to a radio = %+v", l)
		}

		radios[l.RadioRef] = true
	}

	if len(radios) != 2 {
		t.Fatalf("Paging sent to radios %v, want two", radios)
	}

	byOperator := recorded(t, store, signalling.Filter{OperatorID: 2, MessageType: "InitialUEMessage"})
	if len(byOperator) != 1 {
		t.Fatalf("filter by the operator of the leg = %d messages, want 1", len(byOperator))
	}

	setups := recorded(t, store, signalling.Filter{MessageType: "S1SetupRequest", Side: signalling.Radio})
	if len(setups) != 3 || len(setups[0].Legs) == 0 || setups[0].Legs[0].MessageType != "S1SetupResponse" {
		t.Fatalf("S1 Setup Requests recorded as %+v, want 3 answered by an S1 Setup Response", setups)
	}
}

func TestMessageTypeReadsTheHeader(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		msg  interface{ Marshal() ([]byte, error) }
		want string
	}{
		{setupRequest(t, 1, "enb", s1ap.PagingDRXv128, ta(t, 1, "00101")), "S1SetupRequest"},
		{&s1ap.ResetAcknowledge{}, "ResetAcknowledge"},
		{&s1ap.S1SetupFailure{Cause: s1ap.Ptr(s1ap.CauseMiscOMIntervention.Cause())}, "S1SetupFailure"},
		{paging(t, tai(t, "00101", 1)), "Paging"},
	} {
		b, err := tc.msg.Marshal()
		if err != nil {
			t.Fatal(err)
		}

		if got := s1.MessageType(b); got != tc.want {
			t.Errorf("MessageType = %q, want %q", got, tc.want)
		}
	}

	for _, b := range [][]byte{nil, {0x00}, {0x80, 0x11}, {0x00, 0xff}} {
		if got := s1.MessageType(b); got != "UnknownMessage" {
			t.Errorf("MessageType(%x) = %q, want UnknownMessage", b, got)
		}
	}
}
