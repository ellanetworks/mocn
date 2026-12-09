package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/ellanetworks/mocn/internal/db"
)

const (
	maxTrafficSettingsBody = 1 << 10
	maxTrafficFilters      = 64
	defaultTrafficRange    = 7 * 24 * time.Hour
	maxHourlyTrafficRange  = 31 * 24 * time.Hour
	maxTrafficRange        = (maxRetentionDays + 1) * 24 * time.Hour
	trafficStepHour        = "hour"
	trafficStepDay         = "day"
)

type trafficStore interface {
	QueryTraffic(ctx context.Context, q db.TrafficQuery) ([]db.TrafficRow, error)
	TrafficOperators(ctx context.Context) ([]db.TrafficOperator, error)
	ClearTraffic(ctx context.Context) error
	PruneTraffic(ctx context.Context, before time.Time) error
	GetTrafficSettings(ctx context.Context) (db.TrafficSettings, error)
	UpdateTrafficSettings(ctx context.Context, s db.TrafficSettings) error
}

type TrafficOperator struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Deleted bool   `json:"deleted"`
}

type TrafficRadio struct {
	Ref  string  `json:"ref"`
	Name *string `json:"name"`
}

type TrafficRow struct {
	Time                     *time.Time       `json:"time,omitempty"`
	Operator                 *TrafficOperator `json:"operator,omitempty"`
	PLMN                     *PLMN            `json:"plmn,omitempty"`
	Radio                    *TrafficRadio    `json:"radio,omitempty"`
	UplinkBytes              int64            `json:"uplink_bytes"`
	DownlinkBytes            int64            `json:"downlink_bytes"`
	UplinkPackets            int64            `json:"uplink_packets"`
	DownlinkPackets          int64            `json:"downlink_packets"`
	ForwardedUplinkBytes     int64            `json:"forwarded_uplink_bytes"`
	ForwardedDownlinkBytes   int64            `json:"forwarded_downlink_bytes"`
	ForwardedUplinkPackets   int64            `json:"forwarded_uplink_packets"`
	ForwardedDownlinkPackets int64            `json:"forwarded_downlink_packets"`
}

type TrafficResponse struct {
	Start time.Time    `json:"start"`
	End   time.Time    `json:"end"`
	Step  string       `json:"step,omitempty"`
	Rows  []TrafficRow `json:"rows"`
}

type TrafficSettings struct {
	RetentionDays int `json:"retention_days"`
}

func getTraffic(cfg Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q, step, err := trafficQuery(r, cfg)
		if bad, ok := errors.AsType[*badFilter](err); ok {
			writeError(r.Context(), w, http.StatusBadRequest, bad.Error(), nil, cfg.Logger)
			return
		}

		if err != nil {
			writeError(r.Context(), w, http.StatusInternalServerError, "Failed to get the traffic history", err, cfg.Logger)
			return
		}

		resp, err := trafficResponse(r.Context(), cfg, q, step)
		if err != nil {
			writeError(r.Context(), w, http.StatusInternalServerError, "Failed to get the traffic history", err, cfg.Logger)
			return
		}

		writeResponse(r.Context(), w, resp, http.StatusOK, cfg.Logger)
	})
}

func trafficQuery(r *http.Request, cfg Config) (db.TrafficQuery, string, error) {
	v := r.URL.Query()
	q := db.TrafficQuery{End: cfg.Now().UTC().Truncate(time.Hour).Add(time.Hour), GroupBy: db.TrafficGroupOperator}

	for _, t := range []struct {
		name string
		dest *time.Time
	}{{"start", &q.Start}, {"end", &q.End}} {
		if s := v.Get(t.name); s != "" {
			at, err := time.Parse(time.RFC3339, s)
			if err != nil {
				return q, "", filterError("%s must be an RFC 3339 time", t.name)
			}

			*t.dest = at.UTC().Truncate(time.Hour)
		}
	}

	if q.Start.IsZero() {
		q.Start = q.End.Add(-defaultTrafficRange)
	}

	if !q.End.After(q.Start) {
		return q, "", filterError("end must be at least an hour after start")
	}

	step := v.Get("step")

	switch step {
	case "":
	case trafficStepHour:
		q.Step = time.Hour
	case trafficStepDay:
		q.Step = 24 * time.Hour
	default:
		return q, "", filterError("step must be one of %s, %s", trafficStepHour, trafficStepDay)
	}

	if step == trafficStepHour && q.End.Sub(q.Start) > maxHourlyTrafficRange {
		return q, "", filterError("with step %s, the range must be at most 31 days", trafficStepHour)
	}

	if q.End.Sub(q.Start) > maxTrafficRange {
		return q, "", filterError("the range must be at most %d days", maxRetentionDays+1)
	}

	if g := v.Get("group_by"); g != "" {
		switch g {
		case db.TrafficGroupOperator, db.TrafficGroupPLMN, db.TrafficGroupRadio, db.TrafficGroupNone:
			q.GroupBy = g
		default:
			return q, "", filterError("group_by must be one of %s, %s, %s, %s", db.TrafficGroupOperator,
				db.TrafficGroupPLMN, db.TrafficGroupRadio, db.TrafficGroupNone)
		}
	}

	for _, name := range []string{"operator", "operator_id", "plmn", "radio"} {
		if n := len(v[name]); n > maxTrafficFilters {
			return q, "", filterError("%s can be given at most %d times", name, maxTrafficFilters)
		}
	}

	for _, name := range v["operator"] {
		o, err := cfg.Operators.GetOperator(r.Context(), name)
		if errors.Is(err, db.ErrNotFound) {
			return q, "", filterError("operator %q not found", name)
		}

		if err != nil {
			return q, "", fmt.Errorf("look up operator %q: %w", name, err)
		}

		q.OperatorIDs = append(q.OperatorIDs, o.ID)
	}

	for _, s := range v["operator_id"] {
		id, err := strconv.ParseInt(s, 10, 64)
		if err != nil || id <= 0 {
			return q, "", filterError("operator_id must be a positive integer")
		}

		q.OperatorIDs = append(q.OperatorIDs, id)
	}

	for _, s := range v["plmn"] {
		if !isDigits(s) || len(s) != 5 && len(s) != 6 {
			return q, "", filterError("plmn must be an MCC and MNC of 5 or 6 digits, such as 00101")
		}

		q.PLMNs = append(q.PLMNs, s)
	}

	for _, s := range v["radio"] {
		if s == "" || len(s) > maxFilterLength {
			return q, "", filterError("radio must be between 1 and %d characters", maxFilterLength)
		}

		q.Radios = append(q.Radios, s)
	}

	return q, step, nil
}

func isDigits(s string) bool {
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}

	return true
}

func trafficResponse(ctx context.Context, cfg Config, q db.TrafficQuery, step string) (TrafficResponse, error) {
	rows, err := cfg.Traffic.QueryTraffic(ctx, q)
	if err != nil {
		return TrafficResponse{}, err
	}

	resp := TrafficResponse{
		Start: q.Start, End: q.End, Step: step, Rows: make([]TrafficRow, 0, len(rows)),
	}

	operators, radios, err := trafficNames(ctx, cfg, q.GroupBy)
	if err != nil {
		return TrafficResponse{}, err
	}

	for _, row := range rows {
		out := TrafficRow{
			UplinkBytes: row.UplinkBytes, DownlinkBytes: row.DownlinkBytes, UplinkPackets: row.UplinkPackets,
			DownlinkPackets: row.DownlinkPackets, ForwardedUplinkBytes: row.ForwardedUplinkBytes,
			ForwardedDownlinkBytes: row.ForwardedDownlinkBytes, ForwardedUplinkPackets: row.ForwardedUplinkPackets,
			ForwardedDownlinkPackets: row.ForwardedDownlinkPackets,
		}

		if q.Step > 0 {
			at := row.Time
			out.Time = &at
		}

		switch q.GroupBy {
		case db.TrafficGroupOperator:
			out.Operator = trafficOperator(operators, row.OperatorID)
		case db.TrafficGroupPLMN:
			out.Operator = trafficOperator(operators, row.OperatorID)
			out.PLMN = &PLMN{MCC: row.PLMN[:3], MNC: row.PLMN[3:]}
		case db.TrafficGroupRadio:
			out.Radio = &TrafficRadio{Ref: row.Radio}
			if name, ok := radios[row.Radio]; ok {
				out.Radio.Name = &name
			}
		}

		resp.Rows = append(resp.Rows, out)
	}

	return resp, nil
}

func trafficOperator(operators map[int64]db.TrafficOperator, id int64) *TrafficOperator {
	o, ok := operators[id]
	if !ok {
		return &TrafficOperator{ID: id, Deleted: true}
	}

	return &TrafficOperator{ID: o.ID, Name: o.Name, Deleted: o.Deleted}
}

func trafficNames(ctx context.Context, cfg Config, groupBy string) (map[int64]db.TrafficOperator, map[string]string,
	error,
) {
	operators := map[int64]db.TrafficOperator{}

	if groupBy == db.TrafficGroupOperator || groupBy == db.TrafficGroupPLMN {
		ops, err := cfg.Traffic.TrafficOperators(ctx)
		if err != nil {
			return nil, nil, err
		}

		for _, o := range ops {
			operators[o.ID] = o
		}
	}

	if groupBy != db.TrafficGroupRadio {
		return operators, nil, nil
	}

	radios := map[string]string{}

	if cfg.S1 != nil {
		for _, n := range cfg.S1.RANNodes() {
			if n.GlobalENBID != nil && n.Name != "" {
				radios[n.GlobalENBID.Ref()] = n.Name
			}
		}
	}

	if cfg.NG != nil {
		for _, n := range cfg.NG.RANNodes() {
			if n.GlobalGNBID != nil && n.Name != "" {
				radios[n.GlobalGNBID.Ref()] = n.Name
			}
		}
	}

	return operators, radios, nil
}

func clearTraffic(a *auth) http.Handler {
	cfg := a.cfg

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := cfg.Traffic.ClearTraffic(r.Context()); err != nil {
			writeError(r.Context(), w, http.StatusInternalServerError, "Failed to clear the traffic history", err, cfg.Logger)
			return
		}

		p, _ := principalFrom(r.Context())
		a.audit(r, "clear_traffic", p.Email, "Traffic history cleared")
		writeResponse(r.Context(), w, successResponse{Message: "Traffic history cleared"}, http.StatusOK, cfg.Logger)
	})
}

func getTrafficSettings(cfg Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s, err := cfg.Traffic.GetTrafficSettings(r.Context())
		if err != nil {
			writeError(r.Context(), w, http.StatusInternalServerError, "Failed to get the traffic history settings", err,
				cfg.Logger)

			return
		}

		writeResponse(r.Context(), w, TrafficSettings{RetentionDays: s.RetentionDays}, http.StatusOK, cfg.Logger)
	})
}

func updateTrafficSettings(a *auth) http.Handler {
	cfg := a.cfg

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var params TrafficSettings
		if !decodeLimited(w, r, &params, cfg, maxTrafficSettingsBody) {
			return
		}

		if params.RetentionDays < minRetentionDays || params.RetentionDays > maxRetentionDays {
			writeError(r.Context(), w, http.StatusBadRequest,
				fmt.Sprintf("retention_days must be between %d and %d", minRetentionDays, maxRetentionDays), nil, cfg.Logger)

			return
		}

		old, err := cfg.Traffic.GetTrafficSettings(r.Context())
		if err != nil {
			writeError(r.Context(), w, http.StatusInternalServerError, "Failed to update the traffic history settings", err,
				cfg.Logger)

			return
		}

		if err := cfg.Traffic.UpdateTrafficSettings(r.Context(), db.TrafficSettings{RetentionDays: params.RetentionDays}); err != nil {
			writeError(r.Context(), w, http.StatusInternalServerError, "Failed to update the traffic history settings", err,
				cfg.Logger)

			return
		}

		p, _ := principalFrom(r.Context())
		a.audit(r, "update_traffic_settings", p.Email,
			fmt.Sprintf("Traffic history retention updated from %d to %d days", old.RetentionDays, params.RetentionDays))

		before := cfg.Now().UTC().Truncate(time.Hour).Add(-time.Duration(params.RetentionDays) * 24 * time.Hour)
		if err := cfg.Traffic.PruneTraffic(r.Context(), before); err != nil {
			cfg.Logger.WarnContext(r.Context(), "failed to delete traffic history past the new retention",
				slog.Any("error", err))
		}

		writeResponse(r.Context(), w, params, http.StatusOK, cfg.Logger)
	})
}
