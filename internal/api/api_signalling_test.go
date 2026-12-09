package api_test

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/ellanetworks/core/ngap"
	"github.com/ellanetworks/core/s1ap"
	"github.com/ellanetworks/mocn/internal/api"
	"github.com/ellanetworks/mocn/internal/db"
	"github.com/ellanetworks/mocn/internal/signalling"
)

func newSignallingAPI(t *testing.T) (*testAPI, *signalling.Store) {
	t.Helper()

	store, err := signalling.Open(t.Context(), filepath.Join(t.TempDir(), "signalling_messages.db"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = store.Close() })

	rec, err := signalling.NewRecorder(t.Context(), signalling.Config{Store: store})
	if err != nil {
		t.Fatal(err)
	}

	a := newTestAPI(t, func(cfg *api.Config) {
		cfg.SignallingMessages = signalling.NewService(cfg.Operators.(*db.DB), rec)
	})

	return a, store
}

func marshal(t *testing.T, m interface{ Marshal() ([]byte, error) }) []byte {
	t.Helper()

	b, err := m.Marshal()
	if err != nil {
		t.Fatal(err)
	}

	return b
}

func TestSignallingMessages(t *testing.T) {
	t.Parallel()

	a, store := newSignallingAPI(t)

	if code, _, msg := a.do(t, http.MethodPost, "/api/v1/operators", operatorA); code != http.StatusCreated {
		t.Fatalf("create operator = %d %q", code, msg)
	}

	op, err := a.store.GetOperator(t.Context(), "Operator A")
	if err != nil {
		t.Fatal(err)
	}

	at := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	s1 := marshal(t, &s1ap.ErrorIndication{Cause: s1ap.Ptr(s1ap.CauseMiscOMIntervention.Cause())})
	ng := marshal(t, &ngap.ErrorIndication{Cause: ngap.Ptr(ngap.CauseMiscOMIntervention.Cause())})

	if err := store.Insert(t.Context(), []signalling.Message{
		{
			ID: 1, Timestamp: at, Protocol: signalling.S1AP, Side: signalling.Radio, Direction: signalling.Received,
			MessageType: "ErrorIndication", LocalAddress: "10.0.0.1:36412", RemoteAddress: "10.0.0.2:36412",
			RadioRef: "eNB:001-01:MacroeNB-0019b", Raw: s1,
		},
		{
			ID: 2, ParentID: 1, Timestamp: at, Protocol: signalling.S1AP, Side: signalling.Core, Direction: signalling.Sent,
			MessageType: "ErrorIndication", LocalAddress: "10.0.1.1:40000", RemoteAddress: "10.0.1.2:36412",
			OperatorID: op.ID, Raw: s1,
		},
		{
			ID: 3, Timestamp: at.Add(time.Second), Protocol: signalling.NGAP, Side: signalling.Core,
			Direction: signalling.Received, MessageType: "ErrorIndication", OperatorID: op.ID, Raw: ng,
		},
	}); err != nil {
		t.Fatal(err)
	}

	code, result, msg := a.do(t, http.MethodGet, "/api/v1/signalling-messages", "")
	if code != http.StatusOK {
		t.Fatalf("list = %d %q", code, msg)
	}

	list := decode[api.ListSignallingMessagesResponse](t, result)
	if list.TotalCount != 2 || len(list.Items) != 2 || list.Items[0].ID != 3 || len(list.Items[1].Legs) != 1 {
		t.Fatalf("list = %s", result)
	}

	first := list.Items[1]
	if first.Radio == nil || *first.Radio != "eNB:001-01:MacroeNB-0019b" || first.Operator != nil ||
		first.Legs[0].Operator == nil || *first.Legs[0].Operator != "Operator A" || first.Raw != nil ||
		first.Decoded != nil || first.Legs[0].Raw != nil {
		t.Fatalf("listed message = %s", result)
	}

	code, result, _ = a.do(t, http.MethodGet, "/api/v1/signalling-messages?operator=Operator%20A&protocol=S1AP", "")
	if list := decode[api.ListSignallingMessagesResponse](t, result); code != http.StatusOK || list.TotalCount != 1 ||
		list.Items[0].ID != 1 {
		t.Fatalf("filtered list = %d %s", code, result)
	}

	for _, query := range []string{"operator=nobody", "protocol=X2AP", "side=ue", "direction=up", "flow=sideways", "start=yesterday"} {
		if code, _, msg := a.do(t, http.MethodGet, "/api/v1/signalling-messages?"+query, ""); code != http.StatusBadRequest {
			t.Errorf("list with %s = %d %q, want 400", query, code, msg)
		}
	}

	code, result, msg = a.do(t, http.MethodGet, "/api/v1/signalling-messages/2", "")
	if code != http.StatusOK {
		t.Fatalf("get = %d %q", code, msg)
	}

	var got struct {
		ID      int64           `json:"id"`
		Raw     []byte          `json:"raw"`
		Decoded json.RawMessage `json:"decoded"`
		Legs    []struct {
			Raw     []byte `json:"raw"`
			Decoded struct {
				PDUType string `json:"pdu_type"`
			} `json:"decoded"`
		} `json:"legs"`
	}

	if err := json.Unmarshal(result, &got); err != nil {
		t.Fatal(err)
	}

	if got.ID != 1 || string(got.Raw) != string(s1) || len(got.Decoded) == 0 || len(got.Legs) != 1 ||
		string(got.Legs[0].Raw) != string(s1) || got.Legs[0].Decoded.PDUType == "" {
		t.Fatalf("get = %s", result)
	}

	code, result, _ = a.do(t, http.MethodGet, "/api/v1/signalling-messages/3", "")
	if code != http.StatusOK || !json.Valid(result) {
		t.Fatalf("get NGAP = %d %s", code, result)
	}

	if code, _, _ := a.do(t, http.MethodGet, "/api/v1/signalling-messages/99", ""); code != http.StatusNotFound {
		t.Fatalf("get unknown = %d, want 404", code)
	}

	if code, _, _ := a.do(t, http.MethodGet, "/api/v1/signalling-messages/x", ""); code != http.StatusBadRequest {
		t.Fatalf("get x = %d, want 400", code)
	}

	if code, _, _ := a.do(t, http.MethodDelete, "/api/v1/signalling-messages", ""); code != http.StatusOK {
		t.Fatalf("clear = %d", code)
	}

	code, result, _ = a.do(t, http.MethodGet, "/api/v1/signalling-messages", "")
	if list := decode[api.ListSignallingMessagesResponse](t, result); code != http.StatusOK || list.TotalCount != 0 ||
		list.Items == nil {
		t.Fatalf("list after clearing = %d %s", code, result)
	}

	if events := a.auditEvents(t, "clear_signalling_messages"); len(events) != 1 {
		t.Fatalf("audit events = %v", events)
	}
}

func TestSignallingMessageSettings(t *testing.T) {
	t.Parallel()

	a, _ := newSignallingAPI(t)

	code, result, _ := a.do(t, http.MethodGet, "/api/v1/signalling-messages/settings", "")
	if got := decode[api.SignallingMessageSettings](t, result); code != http.StatusOK || !got.Enabled ||
		got.RetentionDays != 7 || got.MaxSizeGB != 40 || got.StoredBytes == 0 {
		t.Fatalf("defaults = %d %s", code, result)
	}

	code, result, msg := a.do(t, http.MethodPut, "/api/v1/signalling-messages/settings",
		`{"enabled": false, "retention_days": 1, "max_size_gb": 50}`)
	if got := decode[api.SignallingMessageSettings](t, result); code != http.StatusOK || got.Enabled ||
		got.RetentionDays != 1 || got.MaxSizeGB != 50 {
		t.Fatalf("update = %d %q %s", code, msg, result)
	}

	if s, err := a.store.GetSignallingMessageSettings(t.Context()); err != nil || s.Enabled || s.MaxSizeGB != 50 {
		t.Fatalf("stored = %+v, %v", s, err)
	}

	if events := a.auditEvents(t, "update_signalling_message_settings"); len(events) != 1 ||
		events[0] != testAdmin+": Signalling message settings updated from enabled=true retention_days=7 max_size_gb=40 "+
			"to enabled=false retention_days=1 max_size_gb=50" {
		t.Fatalf("audit events = %v", events)
	}

	for _, body := range []string{
		`{"enabled": true, "retention_days": 0, "max_size_gb": 10}`,
		`{"enabled": true, "retention_days": 366, "max_size_gb": 10}`,
		`{"enabled": true, "retention_days": 7, "max_size_gb": 0}`,
		`{"enabled": true, "retention_days": 7, "max_size_gb": 1001}`,
		`{"enabled": true, "retention_days": 7, "max_size_gb": 10, "extra": 1}`,
	} {
		if code, _, msg := a.do(t, http.MethodPut, "/api/v1/signalling-messages/settings", body); code != http.StatusBadRequest {
			t.Errorf("update with %s = %d %q, want 400", body, code, msg)
		}
	}
}
