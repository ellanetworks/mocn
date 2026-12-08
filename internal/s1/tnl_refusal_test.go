package s1_test

import (
	"slices"
	"testing"
	"time"

	"github.com/ellanetworks/core/s1ap"
)

var unrelayable = tlaOf("2001:db8::1")

func erabQoS() s1ap.ERABLevelQoSParameters {
	return s1ap.ERABLevelQoSParameters{QCI: 9, ARP: s1ap.AllocationAndRetentionPriority{
		PriorityLevel: 2, PreemptionCapability: s1ap.PreemptionShallNotTrigger,
		PreemptionVulnerability: s1ap.PreemptionNotPreemptable,
	}}
}

func erabToSetup(id s1ap.ERABID, tla s1ap.TransportLayerAddress, teid s1ap.GTPTEID) s1ap.ERABToBeSetupItemBearerSUReq {
	return s1ap.ERABToBeSetupItemBearerSUReq{ERABID: id, QoS: erabQoS(), TransportLayerAddress: tla, GTPTEID: teid, NASPDU: nas}
}

func failedIDs(items []s1ap.ERABItem) []s1ap.ERABID {
	var ids []s1ap.ERABID

	for _, it := range items {
		if !it.Cause.Equal(s1ap.CauseTransportResourceUnavailable.Cause()) && !it.Cause.Equal(s1ap.CauseRadioNetworkUnspecified.Cause()) {
			return nil
		}

		ids = append(ids, it.ERABID)
	}

	return ids
}

func TestAggregatedERABSetupFailsOnlyTheERABThatCannotBeRelayed(t *testing.T) {
	t.Parallel()

	skipWithoutSCTP(t)

	h, plane, mmeListener := aggregatedGateway(t, "127.0.2.30")
	enb, mme := upAndRunning(t, h, mmeListener)
	ue := attach(t, enb, mme, 7, 1000)

	setUpBearer(t, enb, mme, plane, ue)

	mme.Send(t, &s1ap.ERABSetupRequest{
		MMEUES1APID: ue.mmeUEID, ENBUES1APID: ue.mmeENBID,
		ERABToBeSetup: []s1ap.ERABToBeSetupItemBearerSUReq{erabToSetup(6, sgw, 0x21), erabToSetup(7, unrelayable, 0x22)},
	})

	req := expect(t, enb, "initiating", s1ap.ProcERABSetup, s1ap.ParseERABSetupRequest)
	if len(req.ERABToBeSetup) != 1 || req.ERABToBeSetup[0].ERABID != 6 {
		t.Fatalf("E-RAB SETUP REQUEST to the eNB = %+v, want only E-RAB 6", req.ERABToBeSetup)
	}

	enb.Send(t, &s1ap.ERABSetupResponse{
		MMEUES1APID: new(ue.ranMMEID), ENBUES1APID: new(ue.enbUEID),
		ERABSetup: []s1ap.ERABSetupItemBearerSURes{{ERABID: 6, TransportLayerAddress: enbUP, GTPTEID: 0x78}},
	})

	res := expect(t, mme, "successful", s1ap.ProcERABSetup, s1ap.ParseERABSetupResponse)
	if len(res.ERABSetup) != 1 || res.ERABSetup[0].ERABID != 6 || !slices.Equal(failedIDs(res.ERABFailedToSetup), []s1ap.ERABID{7}) {
		t.Fatalf("E-RAB SETUP RESPONSE to the MME = %+v", res)
	}

	if plane.Tunnels() != 4 || len(h.gw.UEs()) != 1 {
		t.Fatalf("%d tunnels, %d UEs, want 4 and the UE kept", plane.Tunnels(), len(h.gw.UEs()))
	}
}

func TestAggregatedERABSetupWithNoRelayableERABAnsweredByTheGateway(t *testing.T) {
	t.Parallel()

	skipWithoutSCTP(t)

	h, plane, mmeListener := aggregatedGateway(t, "127.0.2.31")
	enb, mme := upAndRunning(t, h, mmeListener)
	ue := attach(t, enb, mme, 7, 1000)

	setUpBearer(t, enb, mme, plane, ue)

	mme.Send(t, &s1ap.ERABSetupRequest{
		MMEUES1APID: ue.mmeUEID, ENBUES1APID: ue.mmeENBID,
		ERABToBeSetup: []s1ap.ERABToBeSetupItemBearerSUReq{erabToSetup(6, unrelayable, 0x22)},
	})

	res := expect(t, mme, "successful", s1ap.ProcERABSetup, s1ap.ParseERABSetupResponse)
	if res.MMEUES1APID == nil || *res.MMEUES1APID != ue.mmeUEID || res.ENBUES1APID == nil || *res.ENBUES1APID != ue.mmeENBID ||
		len(res.ERABSetup) != 0 || !slices.Equal(failedIDs(res.ERABFailedToSetup), []s1ap.ERABID{6}) {
		t.Fatalf("E-RAB SETUP RESPONSE to the MME = %+v", res)
	}

	enb.Quiet(t, 200*time.Millisecond)

	if plane.Tunnels() != 2 || len(h.gw.UEs()) != 1 {
		t.Fatalf("%d tunnels, %d UEs, want E-RAB 5 kept", plane.Tunnels(), len(h.gw.UEs()))
	}
}

func TestAggregatedERABSetupResponseFailsOnlyTheERABThatCannotBeRelayed(t *testing.T) {
	t.Parallel()

	skipWithoutSCTP(t)

	h, plane, mmeListener := aggregatedGateway(t, "127.0.2.32")
	enb, mme := upAndRunning(t, h, mmeListener)
	ue := attach(t, enb, mme, 7, 1000)

	setUpBearer(t, enb, mme, plane, ue)

	mme.Send(t, &s1ap.ERABSetupRequest{
		MMEUES1APID: ue.mmeUEID, ENBUES1APID: ue.mmeENBID,
		ERABToBeSetup: []s1ap.ERABToBeSetupItemBearerSUReq{
			erabToSetup(6, sgw, 0x21), erabToSetup(7, sgw, 0x22), erabToSetup(8, sgw, 0x23),
		},
	})
	expectRaw(t, enb, "initiating", s1ap.ProcERABSetup)

	enb.Send(t, &s1ap.ERABSetupResponse{
		MMEUES1APID: new(ue.ranMMEID), ENBUES1APID: new(ue.enbUEID),
		ERABSetup: []s1ap.ERABSetupItemBearerSURes{
			{ERABID: 6, TransportLayerAddress: enbUP, GTPTEID: 0x78},
			{ERABID: 7, TransportLayerAddress: unrelayable, GTPTEID: 0x79},
		},
		ERABFailedToSetup: []s1ap.ERABItem{{ERABID: 8, Cause: s1ap.CauseRadioNetworkUnspecified.Cause()}},
	})

	res := expect(t, mme, "successful", s1ap.ProcERABSetup, s1ap.ParseERABSetupResponse)
	if len(res.ERABSetup) != 1 || res.ERABSetup[0].ERABID != 6 || !slices.Equal(failedIDs(res.ERABFailedToSetup), []s1ap.ERABID{8, 7}) {
		t.Fatalf("E-RAB SETUP RESPONSE to the MME = %+v", res)
	}

	if !res.ERABFailedToSetup[0].Cause.Equal(s1ap.CauseRadioNetworkUnspecified.Cause()) ||
		!res.ERABFailedToSetup[1].Cause.Equal(s1ap.CauseTransportResourceUnavailable.Cause()) {
		t.Fatalf("failed E-RABs = %+v", res.ERABFailedToSetup)
	}

	if plane.Tunnels() != 4 || len(h.gw.UEs()) != 1 {
		t.Fatalf("%d tunnels, %d UEs, want 4 and the UE kept", plane.Tunnels(), len(h.gw.UEs()))
	}
}

func TestAggregatedInitialContextSetupFailsOnlyTheERABThatCannotBeRelayed(t *testing.T) {
	t.Parallel()

	skipWithoutSCTP(t)

	h, plane, mmeListener := aggregatedGateway(t, "127.0.2.33")
	enb, mme := upAndRunning(t, h, mmeListener)
	ue := attach(t, enb, mme, 7, 1000)

	ics := contextSetup(ue, true)
	second := ics.ERABToBeSetup[0]
	second.ERABID, second.TransportLayerAddress = 6, unrelayable
	ics.ERABToBeSetup = append(ics.ERABToBeSetup, second)
	mme.Send(t, ics)

	req := expect(t, enb, "initiating", s1ap.ProcInitialContextSetup, s1ap.ParseInitialContextSetupRequest)
	if len(req.ERABToBeSetup) != 1 || req.ERABToBeSetup[0].ERABID != 5 {
		t.Fatalf("INITIAL CONTEXT SETUP REQUEST to the eNB = %+v, want only E-RAB 5", req.ERABToBeSetup)
	}

	enb.Send(t, &s1ap.InitialContextSetupResponse{
		MMEUES1APID: new(ue.ranMMEID), ENBUES1APID: new(ue.enbUEID),
		ERABSetup: []s1ap.ERABSetupItemCtxtSURes{{ERABID: 5, TransportLayerAddress: enbUP, GTPTEID: 0x77}},
	})

	res := expect(t, mme, "successful", s1ap.ProcInitialContextSetup, s1ap.ParseInitialContextSetupResponse)
	if len(res.ERABSetup) != 1 || res.ERABSetup[0].ERABID != 5 || !slices.Equal(failedIDs(res.ERABFailedToSetup), []s1ap.ERABID{6}) {
		t.Fatalf("INITIAL CONTEXT SETUP RESPONSE to the MME = %+v", res)
	}

	if plane.Tunnels() != 2 || len(h.gw.UEs()) != 1 {
		t.Fatalf("%d tunnels, %d UEs, want 2 and the UE kept", plane.Tunnels(), len(h.gw.UEs()))
	}
}
