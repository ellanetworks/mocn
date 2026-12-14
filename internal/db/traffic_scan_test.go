package db

import (
	"fmt"
	"reflect"
	"testing"
	"time"
)

func withTrafficScanRows(t *testing.T, n int) {
	t.Helper()

	previous := trafficScanRows
	trafficScanRows = n

	t.Cleanup(func() { trafficScanRows = previous })
}

func oneTrafficQuery(t *testing.T, d *DB, q TrafficQuery, columns, group string, filter string, args ...any) []TrafficRow {
	t.Helper()

	step := int64(q.Step / time.Second)

	at := "0"
	if step > 0 {
		at = fmt.Sprintf("bucket - bucket %% %d", step)
	}

	var out []TrafficRow

	if err := each(t.Context(), d.reader(), fmt.Sprintf(`SELECT %s AS t, %s, sum(uplink_bytes),
		sum(downlink_bytes), sum(uplink_packets), sum(downlink_packets), sum(forwarded_uplink_bytes),
		sum(forwarded_downlink_bytes), sum(forwarded_uplink_packets), sum(forwarded_downlink_packets)
		FROM traffic WHERE bucket >= ? AND bucket < ? %s GROUP BY t%s ORDER BY t%s`, at, columns, filter,
		group, group), func(s scanner) error {
		var (
			r  TrafficRow
			at int64
		)

		if err := s.Scan(&at, &r.OperatorID, &r.PLMN, &r.Radio, &r.UplinkBytes, &r.DownlinkBytes, &r.UplinkPackets,
			&r.DownlinkPackets, &r.ForwardedUplinkBytes, &r.ForwardedDownlinkBytes, &r.ForwardedUplinkPackets,
			&r.ForwardedDownlinkPackets); err != nil {
			return err
		}

		if step > 0 {
			r.Time = time.Unix(at, 0).UTC()
		}

		out = append(out, r)

		return nil
	}, append([]any{q.Start.Unix(), q.End.Unix()}, args...)...); err != nil {
		t.Fatalf("query: %v", err)
	}

	return out
}

func TestTrafficScansMatchOneQuery(t *testing.T) {
	d := openTestDB(t)

	for h := range 30 {
		w := TrafficWrite{Volumes: map[TrafficKey]TrafficVolume{}}

		for k := range 1 + h%7 {
			key := TrafficKey{
				Bucket:     trafficHour.Add(time.Duration(h) * time.Hour),
				OperatorID: int64(1 + k%3),
				PLMN:       []string{"00101", "001010", "99970"}[k%3],
				Radio:      fmt.Sprintf("eNB:%d", (k*h)%5),
			}
			w.Volumes[key] = TrafficVolume{
				UplinkBytes: int64(h*10 + k), DownlinkBytes: int64(k), UplinkPackets: 1, DownlinkPackets: 2,
				ForwardedUplinkBytes: int64(h), ForwardedDownlinkBytes: 3, ForwardedUplinkPackets: 4, ForwardedDownlinkPackets: 5,
			}
		}

		writeTestTraffic(t, d, w)
	}

	start, end := trafficHour.Add(-2*time.Hour), trafficHour.Add(31*time.Hour)

	for _, tc := range []struct {
		name    string
		q       TrafficQuery
		columns string
		group   string
		filter  string
		args    []any
	}{
		{"totals", TrafficQuery{GroupBy: TrafficGroupNone}, "0, '', ''", "", "", nil},
		{"hours", TrafficQuery{Step: time.Hour, GroupBy: TrafficGroupNone}, "0, '', ''", "", "", nil},
		{
			"days by operator",
			TrafficQuery{Step: 24 * time.Hour, GroupBy: TrafficGroupOperator},
			"operator_id, '', ''",
			", operator_id", "", nil,
		},
		{
			"five hours by plmn",
			TrafficQuery{Step: 5 * time.Hour, GroupBy: TrafficGroupPLMN},
			"operator_id, plmn, ''",
			", operator_id, plmn", "", nil,
		},
		{"radios", TrafficQuery{GroupBy: TrafficGroupRadio}, "0, '', radio", ", radio", "", nil},
		{
			"hours of one operator",
			TrafficQuery{Step: time.Hour, GroupBy: TrafficGroupRadio, OperatorIDs: []int64{2}},
			"0, '', radio", ", radio", "AND operator_id IN (?)",
			[]any{int64(2)},
		},
		{
			"days of two radios",
			TrafficQuery{Step: 24 * time.Hour, GroupBy: TrafficGroupNone, Radios: []string{"eNB:1", "eNB:3"}},
			"0, '', ''", "", "AND radio IN (?, ?)",
			[]any{"eNB:1", "eNB:3"},
		},
		{
			"one plmn",
			TrafficQuery{GroupBy: TrafficGroupPLMN, PLMNs: []string{"001010"}},
			"operator_id, plmn, ''",
			", operator_id, plmn", "AND plmn IN (?)",
			[]any{"001010"},
		},
	} {
		q := tc.q
		q.Start, q.End = start, end

		want := oneTrafficQuery(t, d, q, tc.columns, tc.group, tc.filter, tc.args...)
		if len(want) == 0 {
			t.Fatalf("%s: no rows", tc.name)
		}

		for _, rows := range []int{1, 2, 3, 7, 50000} {
			t.Run(fmt.Sprintf("%s/%d", tc.name, rows), func(t *testing.T) {
				withTrafficScanRows(t, rows)

				if got := queryTestTraffic(t, d, q); !reflect.DeepEqual(got, want) {
					t.Fatalf("rows = %+v, want %+v", got, want)
				}
			})
		}
	}
}
