package s1_test

import (
	"context"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/ellanetworks/core/s1ap"
	"github.com/ellanetworks/mocn/internal/assoc"
	"github.com/ellanetworks/mocn/internal/db"
	"github.com/ellanetworks/mocn/internal/s1"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

type allowlistSource struct {
	mu   sync.Mutex
	list db.RadioAllowlist
}

func (a *allowlistSource) get(context.Context) (db.RadioAllowlist, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	return a.list, nil
}

func (a *allowlistSource) set(list db.RadioAllowlist) {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.list = list
}

func allowedMacroENB(id uint32, tacs ...uint32) db.AllowedRadio {
	return db.AllowedRadio{
		GlobalENBID: &db.GlobalENBID{PLMN: plmnA, Type: db.ENBIDMacro, ID: id}, PLMNs: []db.PLMN{plmnA}, TACs: tacs,
	}
}

func radioByName(h *harness, name string) (s1.RANNode, bool) {
	for _, n := range h.gw.RANNodes() {
		if n.Name == name {
			return n, true
		}
	}

	return s1.RANNode{}, false
}

func expectNotAllowed(t *testing.T, enb *peer) {
	t.Helper()

	fail := expect(t, enb, "unsuccessful", s1ap.ProcS1Setup, s1ap.ParseS1SetupFailure)
	if fail.Cause.String() != s1ap.CauseMiscUnspecified.Cause().String() || fail.TimeToWait == nil || *fail.TimeToWait != s1ap.TimeToWaitV10s {
		t.Fatalf("S1 Setup Failure = %+v", fail)
	}
}

func TestRadioAllowlistAtS1Setup(t *testing.T) {
	t.Parallel()

	skipWithoutSCTP(t)

	source := &allowlistSource{list: db.RadioAllowlist{
		Admission: db.RadioAdmissionAllowlist, Radios: []db.AllowedRadio{allowedMacroENB(1, 1)},
	}}

	mmeListener := listenMME(t, "127.0.0.134")
	h := startGatewayWith(t, s1.Config{CorePort: mmeListener.Port(), Allowlist: source.get}, operatorA("127.0.0.134"))
	enb, mme := upAndRunning(t, h, mmeListener)

	if n, _ := radioByName(h, "enb1"); n.Admission != assoc.AdmissionAllowed {
		t.Fatalf("allowed radio = %+v", n)
	}

	unlisted := h.connectENB(t)
	unlisted.Send(t, setupRequest(t, 2, "unlisted", s1ap.PagingDRXv128, ta(t, 1, "00101")))
	expectNotAllowed(t, unlisted)

	if n, _ := radioByName(h, "unlisted"); n.State != s1.RANNodeSetupFailed || n.Admission != assoc.AdmissionNotListed ||
		n.SetupFailure == nil || n.SetupFailure.Reason != "eNB:001-01:MacroeNB-00002 is not on the radio allowlist" {
		t.Fatalf("unlisted radio = %+v", n)
	}

	wrongTAC := h.connectENB(t)
	wrongTAC.Send(t, setupRequest(t, 1, "wrong-tac", s1ap.PagingDRXv128, ta(t, 2, "00101")))
	expectNotAllowed(t, wrongTAC)

	if n, _ := radioByName(h, "wrong-tac"); n.Admission != assoc.AdmissionTACNotAllowed {
		t.Fatalf("radio with a TAC not allowed = %+v", n)
	}

	if got := testutil.ToFloat64(h.metrics.Setups.WithLabelValues("s1", "radio", "not_allowed")); got != 2 {
		t.Fatalf("not_allowed setups = %v, want 2", got)
	}

	enb.Send(t, &s1ap.ENBConfigurationUpdate{SupportedTAs: s1ap.SupportedTAs{ta(t, 2, "00101")}})

	fail := expect(t, enb, "unsuccessful", s1ap.ProcENBConfigurationUpdate, s1ap.ParseENBConfigurationUpdateFailure)
	if fail.Cause.String() != s1ap.CauseMiscUnspecified.Cause().String() {
		t.Fatalf("eNB Configuration Update Failure = %+v", fail)
	}

	mme.Quiet(t, 200*time.Millisecond)

	if n, _ := radioByName(h, "enb1"); n.State != s1.RANNodeUp || n.SupportedTAs[0].TAC != 1 ||
		n.ConfigurationUpdateFailure == nil || n.ConfigurationUpdateFailure.Reason != "TAC 000002 is not allowed for eNB:001-01:MacroeNB-00001" {
		t.Fatalf("radio after a refused update = %+v", n)
	}

	source.set(db.RadioAllowlist{Admission: db.RadioAdmissionAllowlist})

	if err := h.gw.Reconcile(t.Context()); err != nil {
		t.Fatal(err)
	}

	enb.Closed(t)
}

func TestRadioAllowlistAddresses(t *testing.T) {
	t.Parallel()

	skipWithoutSCTP(t)

	entry := allowedMacroENB(1, 1)
	entry.Addresses = []netip.Prefix{netip.MustParsePrefix("127.0.0.137/32")}

	source := &allowlistSource{list: db.RadioAllowlist{Admission: db.RadioAdmissionAllowlist, Radios: []db.AllowedRadio{entry}}}

	mmeListener := listenMME(t, "127.0.0.135")
	h := startGatewayWith(t, s1.Config{CorePort: mmeListener.Port(), Allowlist: source.get}, operatorA("127.0.0.135"))

	mme := mmeListener.Accept(t)
	enb := h.connectENBFrom(t, "127.0.0.137")
	enb.Send(t, setupRequest(t, 1, "enb1", s1ap.PagingDRXv128, ta(t, 1, "00101")))
	setUpMME(t, mme, s1ap.SupportedTAs{ta(t, 1, "00101")}, s1ap.PagingDRXv128, &s1ap.S1SetupResponse{
		ServedGUMMEIs: served(t, 1, 1), RelativeMMECapacity: s1ap.Ptr(uint8(1)),
	})
	expect(t, enb, "successful", s1ap.ProcS1Setup, s1ap.ParseS1SetupResponse)

	impostor := h.connectENBFrom(t, "127.0.0.138")
	impostor.Send(t, setupRequest(t, 1, "impostor", s1ap.PagingDRXv128, ta(t, 1, "00101")))
	expectNotAllowed(t, impostor)

	if n, ok := radioByName(h, "enb1"); !ok || n.State != s1.RANNodeUp {
		t.Fatalf("the allowed radio lost its Global eNB ID to an impostor: %+v", n)
	}
}

func TestOpenAdmissionAcceptsAndReportsUnlistedRadios(t *testing.T) {
	t.Parallel()

	skipWithoutSCTP(t)

	source := &allowlistSource{list: db.RadioAllowlist{Admission: db.RadioAdmissionOpen}}

	mmeListener := listenMME(t, "127.0.0.136")
	h := startGatewayWith(t, s1.Config{CorePort: mmeListener.Port(), Allowlist: source.get}, operatorA("127.0.0.136"))
	enb, _ := upAndRunning(t, h, mmeListener)

	if n, _ := radioByName(h, "enb1"); n.State != s1.RANNodeUp || n.Admission != assoc.AdmissionNotListed {
		t.Fatalf("unlisted radio in open mode = %+v", n)
	}

	source.set(db.RadioAllowlist{Admission: db.RadioAdmissionOpen, Radios: []db.AllowedRadio{allowedMacroENB(1, 1)}})

	if err := h.gw.Reconcile(t.Context()); err != nil {
		t.Fatal(err)
	}

	if n, _ := radioByName(h, "enb1"); n.Admission != assoc.AdmissionAllowed {
		t.Fatalf("radio after it was listed = %+v", n)
	}

	source.set(db.RadioAllowlist{Admission: db.RadioAdmissionAllowlist})

	if err := h.gw.Reconcile(t.Context()); err != nil {
		t.Fatal(err)
	}

	enb.Closed(t)
}
