package ng_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/ellanetworks/core/ngap"
	"github.com/ellanetworks/mocn/internal/ng"
	"github.com/ellanetworks/mocn/internal/signalling"
)

func TestSignallingMessagesFollowTheRelay(t *testing.T) {
	t.Parallel()

	skipWithoutSCTP(t)

	store, err := signalling.Open(t.Context(), filepath.Join(t.TempDir(), "signalling_messages.db"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = store.Close() })

	rec, err := signalling.NewRecorder(t.Context(), signalling.Config{
		Store: store, MessageTypes: map[string]func([]byte) string{signalling.NGAP: ng.MessageType},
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

	t.Cleanup(func() {
		cancel()
		<-done
	})

	amfs := listenAMF(t, "127.0.1.207")
	h := startGatewayWith(t, ng.Config{CorePort: amfs.Port(), Recorder: rec}, operatorA("127.0.1.207"))

	gnb := h.connectGNB(t)
	gnb.Send(t, setupRequest(t, 1, "gnb1", ngap.PagingDRXv128, ta(t, 1, "00101")))

	amf, _ := setupAMF(t, amfs, setupResponse(t, "amf1", 255, "00101", guami(t, "00101", 2, 1, 0)))
	expect(t, gnb, "successful", ngap.ProcNGSetup, ngap.ParseNGSetupResponse)

	amf.Send(t, &ngap.Paging{
		UEPagingIdentity: &ngap.UEPagingIdentity{FiveGSTMSI: &ngap.FiveGSTMSI{AMFSetID: 1, FiveGTMSI: 0xdeadbeef}},
		TAIListForPaging: ngap.TAIListForPaging{{TAI: ngap.TAI{PLMNIdentity: plmnID(t, "001", "01"), TAC: 1}}},
	})
	expectRaw(t, gnb, "initiating", ngap.ProcPaging)

	cancel()
	<-done

	groups, _, _, err := store.List(t.Context(), signalling.Filter{MessageType: "Paging"}, 1, 10)
	if err != nil {
		t.Fatal(err)
	}

	if len(groups) != 1 || len(groups[0].Legs) != 1 {
		t.Fatalf("Paging recorded as %+v, want one message with one leg", groups)
	}

	in, out := groups[0].Message, groups[0].Legs[0]
	if in.Protocol != signalling.NGAP || in.Side != signalling.Core || in.OperatorID != 1 {
		t.Fatalf("received from the AMF = %+v", in)
	}

	if out.Side != signalling.Radio || out.Direction != signalling.Sent || out.OperatorID != 1 || out.RadioRef == "" {
		t.Fatalf("sent to the radio = %+v", out)
	}
}

func TestMessageTypeReadsTheHeader(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		msg  interface{ Marshal() ([]byte, error) }
		want string
	}{
		{setupRequest(t, 1, "gnb", ngap.PagingDRXv128, ta(t, 1, "00101")), "NGSetupRequest"},
		{&ngap.NGResetAcknowledge{}, "NGResetAcknowledge"},
		{&ngap.NGSetupFailure{Cause: ngap.Ptr(ngap.CauseMiscOMIntervention.Cause())}, "NGSetupFailure"},
	} {
		b, err := tc.msg.Marshal()
		if err != nil {
			t.Fatal(err)
		}

		if got := ng.MessageType(b); got != tc.want {
			t.Errorf("MessageType = %q, want %q", got, tc.want)
		}
	}

	for _, b := range [][]byte{nil, {0x00}, {0x80, 0x15}, {0x00, 0xff}} {
		if got := ng.MessageType(b); got != "UnknownMessage" {
			t.Errorf("MessageType(%x) = %q, want UnknownMessage", b, got)
		}
	}
}
