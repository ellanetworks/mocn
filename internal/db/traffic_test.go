package db

import (
	"errors"
	"slices"
	"testing"
	"time"
)

var trafficHour = time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)

func writeTestTraffic(t *testing.T, d *DB, w TrafficWrite) {
	t.Helper()

	if err := d.WriteTraffic(t.Context(), w); err != nil {
		t.Fatalf("WriteTraffic: %v", err)
	}
}

func queryTestTraffic(t *testing.T, d *DB, q TrafficQuery) []TrafficRow {
	t.Helper()

	if q.Start.IsZero() {
		q.Start, q.End = trafficHour.Add(-24*time.Hour), trafficHour.Add(24*time.Hour)
	}

	rows, err := d.QueryTraffic(t.Context(), q)
	if err != nil {
		t.Fatalf("QueryTraffic: %v", err)
	}

	return rows
}

func TestTrafficSettingsDefaultAndUpdate(t *testing.T) {
	d := openTestDB(t)

	s, err := d.GetTrafficSettings(t.Context())
	if err != nil || s.RetentionDays != 90 {
		t.Fatalf("settings = %+v, %v, want 90 days", s, err)
	}

	if err := d.UpdateTrafficSettings(t.Context(), TrafficSettings{RetentionDays: 400}); !errors.Is(err, ErrConstraintCheck) {
		t.Fatalf("update to 400 days = %v, want a constraint error", err)
	}

	if err := d.UpdateTrafficSettings(t.Context(), TrafficSettings{RetentionDays: 30}); err != nil {
		t.Fatal(err)
	}

	if s, _ := d.GetTrafficSettings(t.Context()); s.RetentionDays != 30 {
		t.Fatalf("settings = %+v, want 30 days", s)
	}
}

func TestWriteTrafficAddsUp(t *testing.T) {
	d := openTestDB(t)
	k := TrafficKey{Bucket: trafficHour, OperatorID: 1, PLMN: "00101", Radio: "eNB:1"}
	v := TrafficVolume{UplinkBytes: 10, DownlinkBytes: 20, UplinkPackets: 1, DownlinkPackets: 2, ForwardedUplinkBytes: 5}

	for range 2 {
		writeTestTraffic(t, d, TrafficWrite{
			Volumes: map[TrafficKey]TrafficVolume{k: v}, Operators: map[int64]string{1: "op"},
		})
	}

	rows := queryTestTraffic(t, d, TrafficQuery{GroupBy: TrafficGroupOperator})
	if len(rows) != 1 || rows[0].OperatorID != 1 || rows[0].TrafficVolume != v.Add(v) {
		t.Fatalf("rows = %+v, want twice %+v", rows, v)
	}
}

func TestWriteTrafficRejectsABadPLMN(t *testing.T) {
	d := openTestDB(t)

	err := d.WriteTraffic(t.Context(), TrafficWrite{
		Volumes: map[TrafficKey]TrafficVolume{{Bucket: trafficHour, OperatorID: 1, PLMN: "001", Radio: "eNB:1"}: {}},
	})
	if !errors.Is(err, ErrConstraintCheck) {
		t.Fatalf("write = %v, want a constraint error", err)
	}
}

func TestQueryTrafficGroupsAndFilters(t *testing.T) {
	d := openTestDB(t)
	next := trafficHour.Add(time.Hour)
	tomorrow := trafficHour.Add(24 * time.Hour)

	writeTestTraffic(t, d, TrafficWrite{Volumes: map[TrafficKey]TrafficVolume{
		{Bucket: trafficHour, OperatorID: 1, PLMN: "00101", Radio: "eNB:1"}: {UplinkBytes: 1},
		{Bucket: next, OperatorID: 1, PLMN: "00102", Radio: "eNB:2"}:        {UplinkBytes: 2},
		{Bucket: next, OperatorID: 2, PLMN: "99970", Radio: "eNB:1"}:        {UplinkBytes: 4},
		{Bucket: tomorrow, OperatorID: 2, PLMN: "99970", Radio: "eNB:2"}:    {UplinkBytes: 8},
	}})

	day := trafficHour.Truncate(24 * time.Hour)
	window := TrafficQuery{Start: day, End: day.Add(48 * time.Hour)}

	type got struct {
		time     time.Time
		operator int64
		plmn     string
		radio    string
		bytes    int64
	}

	summarise := func(rows []TrafficRow) []got {
		var out []got
		for _, r := range rows {
			out = append(out, got{r.Time, r.OperatorID, r.PLMN, r.Radio, r.UplinkBytes})
		}

		return out
	}

	for _, tc := range []struct {
		name string
		q    TrafficQuery
		want []got
	}{
		{"totals", TrafficQuery{GroupBy: TrafficGroupNone}, []got{{bytes: 15}}},
		{"operators", TrafficQuery{GroupBy: TrafficGroupOperator}, []got{{operator: 1, bytes: 3}, {operator: 2, bytes: 12}}},
		{"plmns", TrafficQuery{GroupBy: TrafficGroupPLMN}, []got{
			{operator: 1, plmn: "00101", bytes: 1}, {operator: 1, plmn: "00102", bytes: 2}, {operator: 2, plmn: "99970", bytes: 12},
		}},
		{"radios", TrafficQuery{GroupBy: TrafficGroupRadio}, []got{{radio: "eNB:1", bytes: 5}, {radio: "eNB:2", bytes: 10}}},
		{"hours", TrafficQuery{Step: time.Hour, GroupBy: TrafficGroupNone, Radios: []string{"eNB:1"}}, []got{
			{time: trafficHour, bytes: 1}, {time: next, bytes: 4},
		}},
		{"days", TrafficQuery{Step: 24 * time.Hour, GroupBy: TrafficGroupOperator, OperatorIDs: []int64{2}}, []got{
			{time: day, operator: 2, bytes: 4}, {time: day.Add(24 * time.Hour), operator: 2, bytes: 8},
		}},
		{"plmn filter", TrafficQuery{GroupBy: TrafficGroupNone, PLMNs: []string{"00102", "99970"}}, []got{{bytes: 14}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := tc.q
			q.Start, q.End = window.Start, window.End

			if rows := summarise(queryTestTraffic(t, d, q)); !slices.Equal(rows, tc.want) {
				t.Fatalf("rows = %+v, want %+v", rows, tc.want)
			}
		})
	}

	if rows := queryTestTraffic(t, d, TrafficQuery{Start: next, End: tomorrow, GroupBy: TrafficGroupNone}); len(rows) != 1 ||
		rows[0].UplinkBytes != 6 {
		t.Fatalf("rows from %v to %v = %+v, want 6 bytes, end excluded", next, tomorrow, rows)
	}
}

func TestTrafficPruning(t *testing.T) {
	d := openTestDB(t)
	old := trafficHour.Add(-48 * time.Hour)
	op := createTestOperator(t, d, operatorB())

	writeTestTraffic(t, d, TrafficWrite{
		Volumes: map[TrafficKey]TrafficVolume{
			{Bucket: old, OperatorID: op.ID, PLMN: "99970", Radio: "eNB:9"}:      {UplinkBytes: 1},
			{Bucket: trafficHour, OperatorID: 99, PLMN: "00101", Radio: "eNB:1"}: {UplinkBytes: 2},
		},
		Operators: map[int64]string{op.ID: op.Name, 99: "kept"},
	})

	if err := d.DeleteOperator(t.Context(), op.ID); err != nil {
		t.Fatal(err)
	}

	ops, err := d.TrafficOperators(t.Context())
	if err != nil || !slices.Contains(ops, TrafficOperator{ID: op.ID, Name: op.Name, Deleted: true}) {
		t.Fatalf("traffic operators = %+v, %v, want %q deleted", ops, err, op.Name)
	}

	if _, err := d.CreateOperator(t.Context(), operatorB()); err != nil {
		t.Fatalf("reuse the name of a deleted operator: %v", err)
	}

	if err := d.PruneTraffic(t.Context(), trafficHour.Add(-24*time.Hour)); err != nil {
		t.Fatal(err)
	}

	if rows := queryTestTraffic(t, d, TrafficQuery{Start: old, End: trafficHour.Add(time.Hour)}); len(rows) != 1 ||
		rows[0].UplinkBytes != 2 {
		t.Fatalf("rows after pruning = %+v", rows)
	}

	ops, _ = d.TrafficOperators(t.Context())
	for _, o := range ops {
		if o.ID == op.ID {
			t.Fatalf("deleted operator without traffic kept: %+v", ops)
		}
	}

	if err := d.ClearTraffic(t.Context()); err != nil {
		t.Fatal(err)
	}

	if rows := queryTestTraffic(t, d, TrafficQuery{}); len(rows) != 0 {
		t.Fatalf("rows after clearing = %+v", rows)
	}
}

func TestRenamingAnOperatorRenamesItsTraffic(t *testing.T) {
	d := openTestDB(t)
	op := createTestOperator(t, d, operatorB())
	writeTestTraffic(t, d, TrafficWrite{Operators: map[int64]string{op.ID: op.Name}})

	op.Name = "Renamed"
	if err := d.UpdateOperator(t.Context(), op); err != nil {
		t.Fatal(err)
	}

	if err := d.DeleteOperator(t.Context(), op.ID); err != nil {
		t.Fatal(err)
	}

	ops, _ := d.TrafficOperators(t.Context())
	if !slices.Contains(ops, TrafficOperator{ID: op.ID, Name: "Renamed", Deleted: true}) {
		t.Fatalf("traffic operators = %+v, want the new name", ops)
	}
}
