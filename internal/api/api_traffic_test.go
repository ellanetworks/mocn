package api_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/ellanetworks/mocn/internal/api"
	"github.com/ellanetworks/mocn/internal/db"
)

func seedTraffic(t *testing.T, a *testAPI) int64 {
	t.Helper()

	if code, _, msg := a.do(t, http.MethodPost, "/api/v1/operators", operatorA); code != http.StatusCreated {
		t.Fatalf("create operator = %d %q", code, msg)
	}

	op, err := a.store.GetOperator(t.Context(), "Operator A")
	if err != nil {
		t.Fatal(err)
	}

	hour := testNow.Add(-2 * time.Hour)

	if err := a.store.WriteTraffic(t.Context(), db.TrafficWrite{
		Volumes: map[db.TrafficKey]db.TrafficVolume{
			{Bucket: hour, OperatorID: op.ID, PLMN: "00101", Radio: "eNB:1"}: {
				UplinkBytes: 100, DownlinkBytes: 1000, UplinkPackets: 1, DownlinkPackets: 10, ForwardedDownlinkBytes: 7,
				ForwardedDownlinkPackets: 1,
			},
			{Bucket: hour.Add(time.Hour), OperatorID: op.ID, PLMN: "001002", Radio: "gNB:1"}: {UplinkBytes: 200},
			{Bucket: hour, OperatorID: 999, PLMN: "99970", Radio: "eNB:1"}:                   {UplinkBytes: 5},
		},
		Operators: map[int64]string{op.ID: "Operator A", 999: "gone"},
	}); err != nil {
		t.Fatal(err)
	}

	return op.ID
}

func TestTrafficTotalsByOperator(t *testing.T) {
	t.Parallel()

	a := newTestAPI(t)
	id := seedTraffic(t, a)

	code, raw, msg := a.do(t, http.MethodGet, "/api/v1/traffic", "")
	if code != http.StatusOK {
		t.Fatalf("get = %d %q", code, msg)
	}

	got := decode[api.TrafficResponse](t, raw)

	if !got.End.Equal(testNow.Add(time.Hour)) || !got.Start.Equal(got.End.Add(-7*24*time.Hour)) || got.Step != "" {
		t.Fatalf("range = %+v", got)
	}

	if len(got.Rows) != 2 {
		t.Fatalf("rows = %+v", got.Rows)
	}

	live, deleted := got.Rows[0], got.Rows[1]
	if live.Time != nil || *live.Operator != (api.TrafficOperator{ID: id, Name: "Operator A"}) || live.UplinkBytes != 300 ||
		live.DownlinkBytes != 1000 || live.ForwardedDownlinkBytes != 7 || live.ForwardedDownlinkPackets != 1 {
		t.Fatalf("live row = %+v", live)
	}

	if *deleted.Operator != (api.TrafficOperator{ID: 999, Deleted: true}) || deleted.UplinkBytes != 5 {
		t.Fatalf("row of an operator without a stored name = %+v", deleted)
	}
}

func TestTrafficSeriesAndFilters(t *testing.T) {
	t.Parallel()

	a := newTestAPI(t)
	seedTraffic(t, a)

	code, raw, msg := a.do(t, http.MethodGet,
		"/api/v1/traffic?step=hour&group_by=plmn&operator=Operator%20A&start=2026-09-29T07:30:00Z", "")
	if code != http.StatusOK {
		t.Fatalf("get = %d %q", code, msg)
	}

	got := decode[api.TrafficResponse](t, raw)
	if !got.Start.Equal(testNow.Add(-3*time.Hour)) || got.Step != "hour" || len(got.Rows) != 2 {
		t.Fatalf("response = %+v", got)
	}

	if r := got.Rows[1]; r.Time == nil || !r.Time.Equal(testNow.Add(-time.Hour)) || *r.PLMN != (api.PLMN{MCC: "001", MNC: "002"}) ||
		r.Operator.Name != "Operator A" || r.UplinkBytes != 200 {
		t.Fatalf("row = %+v", r)
	}

	code, raw, msg = a.do(t, http.MethodGet, "/api/v1/traffic?group_by=radio&plmn=00101&plmn=99970", "")
	if code != http.StatusOK {
		t.Fatalf("get = %d %q", code, msg)
	}

	got = decode[api.TrafficResponse](t, raw)
	if len(got.Rows) != 1 || got.Rows[0].Radio.Ref != "eNB:1" || got.Rows[0].Radio.Name != nil || got.Rows[0].UplinkBytes != 105 || got.Rows[0].Operator != nil {
		t.Fatalf("rows = %+v", got.Rows)
	}

	code, raw, msg = a.do(t, http.MethodGet, "/api/v1/traffic?group_by=none&operator_id=999&step=day", "")
	if code != http.StatusOK {
		t.Fatalf("get = %d %q", code, msg)
	}

	got = decode[api.TrafficResponse](t, raw)
	if len(got.Rows) != 1 || !got.Rows[0].Time.Equal(testNow.Truncate(24*time.Hour)) || got.Rows[0].UplinkBytes != 5 {
		t.Fatalf("rows = %+v", got.Rows)
	}
}

func TestTrafficRejectsBadQueries(t *testing.T) {
	t.Parallel()

	a := newTestAPI(t)

	for _, q := range []string{
		"start=yesterday",
		"start=2026-09-29T10:00:00Z&end=2026-09-29T10:30:00Z",
		"step=week",
		"step=hour&start=2026-08-01T00:00:00Z",
		"start=2025-01-01T00:00:00Z",
		"group_by=slice",
		"operator=nobody",
		"operator_id=0",
		"plmn=001",
		"plmn=0010a",
	} {
		if code, _, _ := a.do(t, http.MethodGet, "/api/v1/traffic?"+q, ""); code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", q, code)
		}
	}
}

func TestTrafficSettingsAndClear(t *testing.T) {
	t.Parallel()

	a := newTestAPI(t)
	seedTraffic(t, a)

	code, raw, msg := a.do(t, http.MethodGet, "/api/v1/traffic/settings", "")
	if code != http.StatusOK || decode[api.TrafficSettings](t, raw).RetentionDays != 90 {
		t.Fatalf("get settings = %d %s %q", code, raw, msg)
	}

	for _, body := range []string{`{"retention_days": 0}`, `{"retention_days": 366}`, `{"retention_days": 7, "x": 1}`} {
		if code, _, _ := a.do(t, http.MethodPut, "/api/v1/traffic/settings", body); code != http.StatusBadRequest {
			t.Errorf("put %s = %d, want 400", body, code)
		}
	}

	old := testNow.Add(-3 * 24 * time.Hour)
	if err := a.store.WriteTraffic(t.Context(), db.TrafficWrite{
		Volumes: map[db.TrafficKey]db.TrafficVolume{{Bucket: old, OperatorID: 1, PLMN: "00101", Radio: "eNB:1"}: {UplinkBytes: 1}},
	}); err != nil {
		t.Fatal(err)
	}

	if code, _, msg := a.do(t, http.MethodPut, "/api/v1/traffic/settings", `{"retention_days": 1}`); code != http.StatusOK {
		t.Fatalf("put settings = %d %q", code, msg)
	}

	if events := a.auditEvents(t, "update_traffic_settings"); len(events) != 1 {
		t.Fatalf("audit events = %v", events)
	}

	_, raw, _ = a.do(t, http.MethodGet, "/api/v1/traffic?group_by=none&start=2026-09-20T00:00:00Z", "")
	if got := decode[api.TrafficResponse](t, raw); len(got.Rows) != 1 || got.Rows[0].UplinkBytes != 305 {
		t.Fatalf("rows after shortening the retention = %+v", got.Rows)
	}

	if code, _, msg := a.do(t, http.MethodDelete, "/api/v1/traffic", ""); code != http.StatusOK {
		t.Fatalf("clear = %d %q", code, msg)
	}

	if events := a.auditEvents(t, "clear_traffic"); len(events) != 1 {
		t.Fatalf("audit events = %v", events)
	}

	_, raw, _ = a.do(t, http.MethodGet, "/api/v1/traffic?start=2026-09-28T00:00:00Z", "")
	if got := decode[api.TrafficResponse](t, raw); len(got.Rows) != 0 {
		t.Fatalf("after clearing = %+v", got)
	}
}
