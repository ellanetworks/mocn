package db

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

const (
	TrafficGroupOperator = "operator"
	TrafficGroupPLMN     = "plmn"
	TrafficGroupRadio    = "radio"
	TrafficGroupNone     = "none"
)

type TrafficVolume struct {
	UplinkBytes              int64
	DownlinkBytes            int64
	UplinkPackets            int64
	DownlinkPackets          int64
	ForwardedUplinkBytes     int64
	ForwardedDownlinkBytes   int64
	ForwardedUplinkPackets   int64
	ForwardedDownlinkPackets int64
}

func (v TrafficVolume) Add(o TrafficVolume) TrafficVolume {
	return TrafficVolume{
		UplinkBytes:              v.UplinkBytes + o.UplinkBytes,
		DownlinkBytes:            v.DownlinkBytes + o.DownlinkBytes,
		UplinkPackets:            v.UplinkPackets + o.UplinkPackets,
		DownlinkPackets:          v.DownlinkPackets + o.DownlinkPackets,
		ForwardedUplinkBytes:     v.ForwardedUplinkBytes + o.ForwardedUplinkBytes,
		ForwardedDownlinkBytes:   v.ForwardedDownlinkBytes + o.ForwardedDownlinkBytes,
		ForwardedUplinkPackets:   v.ForwardedUplinkPackets + o.ForwardedUplinkPackets,
		ForwardedDownlinkPackets: v.ForwardedDownlinkPackets + o.ForwardedDownlinkPackets,
	}
}

func (v TrafficVolume) Bytes() int64 {
	return v.UplinkBytes + v.DownlinkBytes + v.ForwardedUplinkBytes + v.ForwardedDownlinkBytes
}

type TrafficKey struct {
	Bucket     time.Time
	OperatorID int64
	PLMN       string
	Radio      string
}

type TrafficWrite struct {
	Volumes   map[TrafficKey]TrafficVolume
	Operators map[int64]string
}

type TrafficQuery struct {
	Start       time.Time
	End         time.Time
	Step        time.Duration
	GroupBy     string
	OperatorIDs []int64
	PLMNs       []string
	Radios      []string
}

type TrafficRow struct {
	Time       time.Time
	OperatorID int64
	PLMN       string
	Radio      string
	TrafficVolume
}

type TrafficOperator struct {
	ID      int64
	Name    string
	Deleted bool
}

type TrafficSettings struct {
	RetentionDays int
}

func (d *DB) GetTrafficSettings(ctx context.Context) (s TrafficSettings, err error) {
	ctx, done := d.observe(ctx, "GetTrafficSettings", poolRead)
	defer done(&err)

	if err := d.reader().QueryRowContext(ctx, `SELECT retention_days FROM traffic_settings WHERE id = 1`).
		Scan(&s.RetentionDays); err != nil {
		return TrafficSettings{}, fmt.Errorf("get traffic settings: %w", err)
	}

	return s, nil
}

func (d *DB) UpdateTrafficSettings(ctx context.Context, s TrafficSettings) (err error) {
	ctx, done := d.observe(ctx, "UpdateTrafficSettings", poolWrite)
	defer done(&err)

	return d.exec(ctx, "update traffic settings", func(tx querier) error {
		res, err := tx.ExecContext(ctx, `UPDATE traffic_settings SET retention_days = ? WHERE id = 1`, s.RetentionDays)
		if err != nil {
			return err
		}

		return checkAffected(res)
	})
}

func (d *DB) WriteTraffic(ctx context.Context, w TrafficWrite) (err error) {
	ctx, done := d.observe(ctx, "WriteTraffic", poolWrite)
	defer done(&err)

	return d.exec(ctx, "write traffic", func(tx querier) error {
		for k, v := range w.Volumes {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO traffic (bucket, operator_id, plmn, radio, uplink_bytes, downlink_bytes, uplink_packets,
					downlink_packets, forwarded_uplink_bytes, forwarded_downlink_bytes, forwarded_uplink_packets,
					forwarded_downlink_packets)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT (bucket, operator_id, plmn, radio) DO UPDATE SET
					uplink_bytes = uplink_bytes + excluded.uplink_bytes,
					downlink_bytes = downlink_bytes + excluded.downlink_bytes,
					uplink_packets = uplink_packets + excluded.uplink_packets,
					downlink_packets = downlink_packets + excluded.downlink_packets,
					forwarded_uplink_bytes = forwarded_uplink_bytes + excluded.forwarded_uplink_bytes,
					forwarded_downlink_bytes = forwarded_downlink_bytes + excluded.forwarded_downlink_bytes,
					forwarded_uplink_packets = forwarded_uplink_packets + excluded.forwarded_uplink_packets,
					forwarded_downlink_packets = forwarded_downlink_packets + excluded.forwarded_downlink_packets`,
				k.Bucket.Unix(), k.OperatorID, k.PLMN, k.Radio, v.UplinkBytes, v.DownlinkBytes, v.UplinkPackets,
				v.DownlinkPackets, v.ForwardedUplinkBytes, v.ForwardedDownlinkBytes, v.ForwardedUplinkPackets,
				v.ForwardedDownlinkPackets); err != nil {
				return err
			}
		}

		for id, name := range w.Operators {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO traffic_operators (operator_id, name) VALUES (?, ?)
				ON CONFLICT (operator_id) DO UPDATE SET name = excluded.name`, id, name); err != nil {
				return err
			}
		}

		return nil
	})
}

func (d *DB) ClearTraffic(ctx context.Context) (err error) {
	ctx, done := d.observe(ctx, "ClearTraffic", poolWrite)
	defer done(&err)

	return d.exec(ctx, "clear traffic", func(tx querier) error {
		for _, q := range []string{
			`DELETE FROM traffic`,
			`DELETE FROM traffic_operators WHERE deleted_at IS NOT NULL`,
		} {
			if _, err := tx.ExecContext(ctx, q); err != nil {
				return err
			}
		}

		return nil
	})
}

func (d *DB) PruneTraffic(ctx context.Context, before time.Time) (err error) {
	ctx, done := d.observe(ctx, "PruneTraffic", poolWrite)
	defer done(&err)

	return d.exec(ctx, "prune traffic", func(tx querier) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM traffic WHERE bucket < ?`, before.Unix()); err != nil {
			return err
		}

		for _, q := range []string{
			`DELETE FROM traffic_operators WHERE deleted_at IS NOT NULL
				AND NOT EXISTS (SELECT 1 FROM traffic WHERE traffic.operator_id = traffic_operators.operator_id)`,
		} {
			if _, err := tx.ExecContext(ctx, q); err != nil {
				return err
			}
		}

		return nil
	})
}

func (d *DB) QueryTraffic(ctx context.Context, q TrafficQuery) (_ []TrafficRow, err error) {
	ctx, done := d.observe(ctx, "QueryTraffic", poolRead)
	defer done(&err)

	timeExpr := "0"
	if s := int64(q.Step / time.Second); s > 0 {
		timeExpr = fmt.Sprintf("bucket - bucket %% %d", s)
	}

	var groups []string

	switch q.GroupBy {
	case TrafficGroupOperator:
		groups = []string{"operator_id"}
	case TrafficGroupPLMN:
		groups = []string{"operator_id", "plmn"}
	case TrafficGroupRadio:
		groups = []string{"radio"}
	case TrafficGroupNone, "":
	default:
		return nil, fmt.Errorf("query traffic: unknown grouping %q", q.GroupBy)
	}

	selected := map[string]string{"operator_id": "0", "plmn": "''", "radio": "''"}
	for _, g := range groups {
		selected[g] = g
	}

	where := []string{"bucket >= ?", "bucket < ?"}
	args := []any{0, 0}

	where, args = in(where, args, "operator_id", q.OperatorIDs)
	where, args = in(where, args, "plmn", q.PLMNs)
	where, args = in(where, args, "radio", q.Radios)

	group := slices.Concat([]string{"t"}, groups)

	query := fmt.Sprintf(`SELECT %s AS t, %s, %s, %s, sum(uplink_bytes), sum(downlink_bytes), sum(uplink_packets),
		sum(downlink_packets), sum(forwarded_uplink_bytes), sum(forwarded_downlink_bytes),
		sum(forwarded_uplink_packets), sum(forwarded_downlink_packets)
		FROM traffic WHERE %s GROUP BY %s`,
		timeExpr, selected["operator_id"], selected["plmn"], selected["radio"], strings.Join(where, " AND "),
		strings.Join(group, ", "))

	sums := map[trafficGroup]*TrafficRow{}

	for low, end := q.Start.Unix(), q.End.Unix(); low < end; {
		high, err := trafficChunkEnd(ctx, d.reader(), low, end)
		if err != nil {
			return nil, fmt.Errorf("query traffic: %w", err)
		}

		args[0], args[1] = low, high

		if err := each(ctx, d.reader(), query, func(s scanner) error {
			var (
				r TrafficRow
				t int64
			)

			if err := s.Scan(&t, &r.OperatorID, &r.PLMN, &r.Radio, &r.UplinkBytes, &r.DownlinkBytes, &r.UplinkPackets,
				&r.DownlinkPackets, &r.ForwardedUplinkBytes, &r.ForwardedDownlinkBytes, &r.ForwardedUplinkPackets,
				&r.ForwardedDownlinkPackets); err != nil {
				return err
			}

			key := trafficGroup{time: t, operatorID: r.OperatorID, plmn: r.PLMN, radio: r.Radio}
			if sum, ok := sums[key]; ok {
				sum.TrafficVolume = sum.Add(r.TrafficVolume)
				return nil
			}

			if q.Step > 0 {
				r.Time = time.Unix(t, 0).UTC()
			}

			sums[key] = &r

			return nil
		}, args...); err != nil {
			return nil, fmt.Errorf("query traffic: %w", err)
		}

		low = high
	}

	keys := slices.SortedFunc(maps.Keys(sums), trafficGroup.compare)

	var out []TrafficRow

	for _, k := range keys {
		out = append(out, *sums[k])
	}

	return out, nil
}

var trafficScanRows = 50000

type trafficGroup struct {
	time       int64
	operatorID int64
	plmn       string
	radio      string
}

func (g trafficGroup) compare(o trafficGroup) int {
	return cmp.Or(cmp.Compare(g.time, o.time), cmp.Compare(g.operatorID, o.operatorID), strings.Compare(g.plmn, o.plmn),
		strings.Compare(g.radio, o.radio))
}

func trafficChunkEnd(ctx context.Context, q querier, low, end int64) (int64, error) {
	var bucket int64

	err := q.QueryRowContext(ctx, `SELECT bucket FROM traffic WHERE bucket >= ? AND bucket < ? ORDER BY bucket
		LIMIT 1 OFFSET ?`, low, end, trafficScanRows).Scan(&bucket)
	if errors.Is(err, sql.ErrNoRows) {
		return end, nil
	}

	if err != nil {
		return 0, err
	}

	return max(bucket, low+1), nil
}

func in[T any](where []string, args []any, column string, values []T) ([]string, []any) {
	if len(values) == 0 {
		return where, args
	}

	where = append(where, fmt.Sprintf("%s IN (%s)", column, strings.TrimSuffix(strings.Repeat("?, ", len(values)), ", ")))

	for _, v := range values {
		args = append(args, v)
	}

	return where, args
}

func (d *DB) TrafficOperators(ctx context.Context) (_ []TrafficOperator, err error) {
	ctx, done := d.observe(ctx, "TrafficOperators", poolRead)
	defer done(&err)

	var out []TrafficOperator

	if err := each(ctx, d.reader(),
		`SELECT o.id, o.name, 0 FROM operators o
		UNION ALL
		SELECT t.operator_id, t.name, 1 FROM traffic_operators t
			WHERE t.deleted_at IS NOT NULL AND NOT EXISTS (SELECT 1 FROM operators o WHERE o.id = t.operator_id)
		ORDER BY 1`,
		func(s scanner) error {
			var o TrafficOperator
			if err := s.Scan(&o.ID, &o.Name, &o.Deleted); err != nil {
				return err
			}

			out = append(out, o)

			return nil
		}); err != nil {
		return nil, fmt.Errorf("list traffic operators: %w", err)
	}

	return out, nil
}
