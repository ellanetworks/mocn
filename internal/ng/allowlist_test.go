package ng_test

import (
	"context"
	"testing"

	"github.com/ellanetworks/core/ngap"
	"github.com/ellanetworks/mocn/internal/assoc"
	"github.com/ellanetworks/mocn/internal/db"
	"github.com/ellanetworks/mocn/internal/ng"
)

func TestRadioAllowlistAtNGSetup(t *testing.T) {
	t.Parallel()

	skipWithoutSCTP(t)

	allowlist := func(context.Context) ([]db.AllowedRadio, error) {
		return []db.AllowedRadio{{AnyRadio: true, PLMNs: []db.PLMN{{MCC: "999", MNC: "99"}}}}, nil
	}

	amfs := listenAMF(t, "127.0.1.131")
	h := startGatewayWith(t, ng.Config{CorePort: amfs.Port(), Allowlist: allowlist}, operatorA("127.0.1.131"))

	gnb := h.connectGNB(t)
	gnb.Send(t, setupRequest(t, 1, "gnb1", ngap.PagingDRXv128, ta(t, 1, "00101")))

	fail := expect(t, gnb, "unsuccessful", ngap.ProcNGSetup, ngap.ParseNGSetupFailure)
	if fail.Cause.String() != ngap.CauseMiscUnspecified.Cause().String() || fail.TimeToWait == nil ||
		*fail.TimeToWait != ngap.TimeToWaitV10s {
		t.Fatalf("NG Setup Failure = %+v", fail)
	}

	nodes := h.gw.RANNodes()
	if len(nodes) != 1 || nodes[0].State != ng.RANNodeSetupFailed || nodes[0].Admission != assoc.AdmissionPLMNNotAllowed {
		t.Fatalf("radio = %+v", nodes)
	}
}
