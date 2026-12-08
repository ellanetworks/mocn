package ng_test

import (
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/ellanetworks/core/ngap"
)

var unrelayable = netip.MustParseAddr("2001:db8::1")

func sessionToSetup(t *testing.T, id ngap.PDUSessionID, a netip.Addr, teid ngap.GTPTEID) ngap.PDUSessionResourceSetupItemSUReq {
	t.Helper()

	return ngap.PDUSessionResourceSetupItemSUReq{
		PDUSessionID: id, SNSSAI: ngap.SNSSAI{SST: 1}, Transfer: setupRequestTransfer(t, tunnel(a, teid)),
	}
}

func refusedSessions[T any](t *testing.T, items []T, field func(*T) (ngap.PDUSessionID, ngap.TransferContainer)) []ngap.PDUSessionID {
	t.Helper()

	var ids []ngap.PDUSessionID

	for i := range items {
		id, tc := field(&items[i])

		tr, err := ngap.ParsePDUSessionResourceSetupUnsuccessfulTransfer(tc)
		if err != nil {
			t.Fatal(err)
		}

		if !tr.Cause.Equal(ngap.CauseTransportResourceUnavailable.Cause()) && !tr.Cause.Equal(ngap.CauseRadioNetworkUnspecified.Cause()) {
			t.Fatalf("PDU session %d failed with cause %v", id, tr.Cause)
		}

		ids = append(ids, id)
	}

	return ids
}

func failedSURes(it *ngap.PDUSessionResourceFailedToSetupItemSURes) (ngap.PDUSessionID, ngap.TransferContainer) {
	return it.PDUSessionID, it.Transfer
}

func failedCxtRes(it *ngap.PDUSessionResourceFailedToSetupItemCxtRes) (ngap.PDUSessionID, ngap.TransferContainer) {
	return it.PDUSessionID, it.Transfer
}

func failedCxtFail(it *ngap.PDUSessionResourceFailedToSetupItemCxtFail) (ngap.PDUSessionID, ngap.TransferContainer) {
	return it.PDUSessionID, it.Transfer
}

func unsuccessful(t *testing.T, cause ngap.Cause) ngap.TransferContainer {
	t.Helper()

	b, err := (&ngap.PDUSessionResourceSetupUnsuccessfulTransfer{Cause: cause}).Marshal()
	if err != nil {
		t.Fatal(err)
	}

	return b
}

func expectSessionsRefusedByTheGateway(t *testing.T, amf *peer, ue attached, want ...ngap.PDUSessionID) {
	t.Helper()

	res := expect(t, amf, "successful", ngap.ProcPDUSessionResourceSetup, ngap.ParsePDUSessionResourceSetupResponse)
	if res.AMFUENGAPID == nil || *res.AMFUENGAPID != ue.amfID || res.RANUENGAPID == nil || *res.RANUENGAPID != ue.amfRANID ||
		len(res.PDUSessionResourceSetup) != 0 || !slices.Equal(refusedSessions(t, res.PDUSessionResourceFailed, failedSURes), want) {
		t.Fatalf("PDU SESSION RESOURCE SETUP RESPONSE to the AMF = %+v", res)
	}
}

func TestAggregatedSessionSetupFailsOnlyTheSessionThatCannotBeRelayed(t *testing.T) {
	t.Parallel()

	skipWithoutSCTP(t)

	h, plane, amfs := aggregatedGateway(t, "127.0.3.40")
	gnb, amf := upAndRunning(t, h, amfs)
	ue := attach(t, gnb, amf, 7, 1<<39+5)

	setUpSession(t, gnb, amf, plane, ue)

	amf.Send(t, &ngap.PDUSessionResourceSetupRequest{
		AMFUENGAPID: ue.amfID, RANUENGAPID: ue.amfRANID,
		PDUSessionResourceSetup: ngap.PDUSessionResourceSetupListSUReq{
			sessionToSetup(t, 2, upf, 0x110), sessionToSetup(t, 3, unrelayable, 0x111),
		},
	})

	req := expect(t, gnb, "initiating", ngap.ProcPDUSessionResourceSetup, ngap.ParsePDUSessionResourceSetupRequest)
	if len(req.PDUSessionResourceSetup) != 1 || req.PDUSessionResourceSetup[0].PDUSessionID != 2 {
		t.Fatalf("PDU SESSION RESOURCE SETUP REQUEST to the gNB = %+v, want only session 2", req.PDUSessionResourceSetup)
	}

	gnb.Send(t, &ngap.PDUSessionResourceSetupResponse{
		AMFUENGAPID: &ue.ranAMFID, RANUENGAPID: &ue.ranID,
		PDUSessionResourceSetup: ngap.PDUSessionResourceSetupListSURes{{
			PDUSessionID: 2, Transfer: setupResponseTransfer(t, tunnel(gnbUP, 0x210)),
		}},
	})

	res := expect(t, amf, "successful", ngap.ProcPDUSessionResourceSetup, ngap.ParsePDUSessionResourceSetupResponse)
	if len(res.PDUSessionResourceSetup) != 1 || res.PDUSessionResourceSetup[0].PDUSessionID != 2 ||
		!slices.Equal(refusedSessions(t, res.PDUSessionResourceFailed, failedSURes), []ngap.PDUSessionID{3}) {
		t.Fatalf("PDU SESSION RESOURCE SETUP RESPONSE to the AMF = %+v", res)
	}

	if plane.Tunnels() != 4 || len(h.gw.UEs()) != 1 {
		t.Fatalf("%d tunnels, %d UEs, want 4 and the UE kept", plane.Tunnels(), len(h.gw.UEs()))
	}
}

func TestAggregatedSessionSetupWithNoRelayableSessionAnsweredByTheGateway(t *testing.T) {
	t.Parallel()

	skipWithoutSCTP(t)

	h, plane, amfs := aggregatedGateway(t, "127.0.3.41")
	gnb, amf := upAndRunning(t, h, amfs)
	ue := attach(t, gnb, amf, 7, 1<<39+5)

	setUpSession(t, gnb, amf, plane, ue)

	amf.Send(t, &ngap.PDUSessionResourceSetupRequest{
		AMFUENGAPID: ue.amfID, RANUENGAPID: ue.amfRANID,
		PDUSessionResourceSetup: ngap.PDUSessionResourceSetupListSUReq{sessionToSetup(t, 2, unrelayable, 0x111)},
	})

	expectSessionsRefusedByTheGateway(t, amf, ue, 2)
	gnb.Quiet(t, 200*time.Millisecond)

	if plane.Tunnels() != 2 || len(h.gw.UEs()) != 1 {
		t.Fatalf("%d tunnels, %d UEs, want session 1 kept", plane.Tunnels(), len(h.gw.UEs()))
	}
}

func TestAggregatedSessionSetupResponseFailsOnlyTheSessionThatCannotBeRelayed(t *testing.T) {
	t.Parallel()

	skipWithoutSCTP(t)

	h, plane, amfs := aggregatedGateway(t, "127.0.3.42")
	gnb, amf := upAndRunning(t, h, amfs)
	ue := attach(t, gnb, amf, 7, 1<<39+5)

	setUpSession(t, gnb, amf, plane, ue)

	amf.Send(t, &ngap.PDUSessionResourceSetupRequest{
		AMFUENGAPID: ue.amfID, RANUENGAPID: ue.amfRANID,
		PDUSessionResourceSetup: ngap.PDUSessionResourceSetupListSUReq{
			sessionToSetup(t, 2, upf, 0x110), sessionToSetup(t, 3, upf, 0x111), sessionToSetup(t, 4, upf, 0x112),
		},
	})
	expectRaw(t, gnb, "initiating", ngap.ProcPDUSessionResourceSetup)

	gnb.Send(t, &ngap.PDUSessionResourceSetupResponse{
		AMFUENGAPID: &ue.ranAMFID, RANUENGAPID: &ue.ranID,
		PDUSessionResourceSetup: ngap.PDUSessionResourceSetupListSURes{
			{PDUSessionID: 2, Transfer: setupResponseTransfer(t, tunnel(gnbUP, 0x210))},
			{PDUSessionID: 3, Transfer: setupResponseTransfer(t, tunnel(unrelayable, 0x211))},
		},
		PDUSessionResourceFailed: ngap.PDUSessionResourceFailedToSetupListSURes{
			{PDUSessionID: 4, Transfer: unsuccessful(t, ngap.CauseRadioNetworkUnspecified.Cause())},
		},
	})

	res := expect(t, amf, "successful", ngap.ProcPDUSessionResourceSetup, ngap.ParsePDUSessionResourceSetupResponse)
	if len(res.PDUSessionResourceSetup) != 1 || res.PDUSessionResourceSetup[0].PDUSessionID != 2 ||
		!slices.Equal(refusedSessions(t, res.PDUSessionResourceFailed, failedSURes), []ngap.PDUSessionID{4, 3}) {
		t.Fatalf("PDU SESSION RESOURCE SETUP RESPONSE to the AMF = %+v", res)
	}

	if plane.Tunnels() != 4 || len(h.gw.UEs()) != 1 {
		t.Fatalf("%d tunnels, %d UEs, want 4 and the UE kept", plane.Tunnels(), len(h.gw.UEs()))
	}
}

func contextSetupWithSessions(t *testing.T, ue attached, items ...ngap.PDUSessionResourceSetupItemSUReq) *ngap.InitialContextSetupRequest {
	t.Helper()

	ics := contextSetup(t, ue)
	ics.UEAggregateMaximumBitRate = &ngap.UEAggregateMaximumBitRate{DL: 1000000000, UL: 500000000}

	for _, it := range items {
		ics.PDUSessionResourceSetup = append(ics.PDUSessionResourceSetup, ngap.PDUSessionResourceSetupItemCxtReq{
			PDUSessionID: it.PDUSessionID, SNSSAI: it.SNSSAI, Transfer: it.Transfer,
		})
	}

	return ics
}

func TestAggregatedInitialContextSetupFailsOnlyTheSessionThatCannotBeRelayed(t *testing.T) {
	t.Parallel()

	skipWithoutSCTP(t)

	h, plane, amfs := aggregatedGateway(t, "127.0.3.43")
	gnb, amf := upAndRunning(t, h, amfs)
	ue := attach(t, gnb, amf, 7, 1<<39+5)

	amf.Send(t, contextSetupWithSessions(t, ue, sessionToSetup(t, 1, upf, 0x100), sessionToSetup(t, 2, unrelayable, 0x101)))

	req := expect(t, gnb, "initiating", ngap.ProcInitialContextSetup, ngap.ParseInitialContextSetupRequest)
	if len(req.PDUSessionResourceSetup) != 1 || req.PDUSessionResourceSetup[0].PDUSessionID != 1 || req.NASPDU == nil {
		t.Fatalf("INITIAL CONTEXT SETUP REQUEST to the gNB = %+v, want only session 1 and the NAS-PDU", req)
	}

	gnb.Send(t, &ngap.InitialContextSetupResponse{
		AMFUENGAPID: &ue.ranAMFID, RANUENGAPID: &ue.ranID,
		PDUSessionResourceSetup: ngap.PDUSessionResourceSetupListCxtRes{{
			PDUSessionID: 1, Transfer: setupResponseTransfer(t, tunnel(gnbUP, 0x200)),
		}},
	})

	res := expect(t, amf, "successful", ngap.ProcInitialContextSetup, ngap.ParseInitialContextSetupResponse)
	if len(res.PDUSessionResourceSetup) != 1 || res.PDUSessionResourceSetup[0].PDUSessionID != 1 ||
		!slices.Equal(refusedSessions(t, res.PDUSessionResourceFailed, failedCxtRes), []ngap.PDUSessionID{2}) {
		t.Fatalf("INITIAL CONTEXT SETUP RESPONSE to the AMF = %+v", res)
	}

	if plane.Tunnels() != 2 || len(h.gw.UEs()) != 1 {
		t.Fatalf("%d tunnels, %d UEs, want 2 and the UE kept", plane.Tunnels(), len(h.gw.UEs()))
	}
}

func TestAggregatedInitialContextSetupWithNoRelayableSessionStillSetsUpTheUE(t *testing.T) {
	t.Parallel()

	skipWithoutSCTP(t)

	h, plane, amfs := aggregatedGateway(t, "127.0.3.44")
	gnb, amf := upAndRunning(t, h, amfs)
	ue := attach(t, gnb, amf, 7, 1<<39+5)

	amf.Send(t, contextSetupWithSessions(t, ue, sessionToSetup(t, 1, unrelayable, 0x100)))

	req := expect(t, gnb, "initiating", ngap.ProcInitialContextSetup, ngap.ParseInitialContextSetupRequest)
	if len(req.PDUSessionResourceSetup) != 0 || req.NASPDU == nil {
		t.Fatalf("INITIAL CONTEXT SETUP REQUEST to the gNB = %+v, want no session and the NAS-PDU", req)
	}

	gnb.Send(t, &ngap.InitialContextSetupResponse{AMFUENGAPID: &ue.ranAMFID, RANUENGAPID: &ue.ranID})

	res := expect(t, amf, "successful", ngap.ProcInitialContextSetup, ngap.ParseInitialContextSetupResponse)
	if len(res.PDUSessionResourceSetup) != 0 ||
		!slices.Equal(refusedSessions(t, res.PDUSessionResourceFailed, failedCxtRes), []ngap.PDUSessionID{1}) {
		t.Fatalf("INITIAL CONTEXT SETUP RESPONSE to the AMF = %+v", res)
	}

	if plane.Tunnels() != 0 || len(h.gw.UEs()) != 1 {
		t.Fatalf("%d tunnels, %d UEs, want none and the UE kept", plane.Tunnels(), len(h.gw.UEs()))
	}
}

func TestAggregatedInitialContextSetupFailureCarriesTheRefusedSessions(t *testing.T) {
	t.Parallel()

	skipWithoutSCTP(t)

	h, plane, amfs := aggregatedGateway(t, "127.0.3.45")
	gnb, amf := upAndRunning(t, h, amfs)
	ue := attach(t, gnb, amf, 7, 1<<39+5)

	amf.Send(t, contextSetupWithSessions(t, ue, sessionToSetup(t, 1, upf, 0x100), sessionToSetup(t, 2, unrelayable, 0x101)))
	expectRaw(t, gnb, "initiating", ngap.ProcInitialContextSetup)

	gnb.Send(t, &ngap.InitialContextSetupFailure{
		AMFUENGAPID: &ue.ranAMFID, RANUENGAPID: &ue.ranID,
		PDUSessionResourceFailed: ngap.PDUSessionResourceFailedToSetupListCxtFail{
			{PDUSessionID: 1, Transfer: unsuccessful(t, ngap.CauseRadioNetworkUnspecified.Cause())},
		},
		Cause: new(ngap.CauseRadioNetworkUnspecified.Cause()),
	})

	f := expect(t, amf, "unsuccessful", ngap.ProcInitialContextSetup, ngap.ParseInitialContextSetupFailure)
	if !slices.Equal(refusedSessions(t, f.PDUSessionResourceFailed, failedCxtFail), []ngap.PDUSessionID{1, 2}) {
		t.Fatalf("INITIAL CONTEXT SETUP FAILURE to the AMF = %+v", f)
	}

	if plane.Tunnels() != 0 {
		t.Fatalf("%d tunnels, want none", plane.Tunnels())
	}
}
