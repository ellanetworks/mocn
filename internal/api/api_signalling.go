package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	ngapdecoder "github.com/ellanetworks/core/decoder/ngap"
	s1apdecoder "github.com/ellanetworks/core/decoder/s1ap"
	"github.com/ellanetworks/mocn/internal/db"
	"github.com/ellanetworks/mocn/internal/signalling"
)

const (
	maxSignallingSettingsBody = 1 << 10
	maxFilterLength           = 128
	minRetentionDays          = 1
	maxRetentionDays          = 365
	minMaxSizeGB              = 1
	maxMaxSizeGB              = 1000
)

type signallingMessages interface {
	Settings(ctx context.Context) (db.SignallingMessageSettings, error)
	UpdateSettings(ctx context.Context, s db.SignallingMessageSettings) error
	StoredBytes(ctx context.Context) (int64, error)
	List(ctx context.Context, f signalling.Filter, page, perPage int) ([]signalling.Group, int, bool, error)
	Get(ctx context.Context, id int64) (signalling.Group, error)
	Clear(ctx context.Context) error
}

type SignallingMessageLeg struct {
	ID            int64     `json:"id"`
	Timestamp     time.Time `json:"timestamp"`
	Protocol      string    `json:"protocol"`
	MessageType   string    `json:"message_type"`
	Side          string    `json:"side"`
	Direction     string    `json:"direction"`
	LocalAddress  string    `json:"local_address"`
	RemoteAddress string    `json:"remote_address"`
	Radio         *string   `json:"radio"`
	RadioName     *string   `json:"radio_name"`
	Operator      *string   `json:"operator"`
	Raw           []byte    `json:"raw,omitempty"`
	Decoded       any       `json:"decoded,omitempty"`
}

type SignallingMessage struct {
	ID            int64                  `json:"id"`
	Timestamp     time.Time              `json:"timestamp"`
	Protocol      string                 `json:"protocol"`
	MessageType   string                 `json:"message_type"`
	Side          string                 `json:"side"`
	Direction     string                 `json:"direction"`
	LocalAddress  string                 `json:"local_address"`
	RemoteAddress string                 `json:"remote_address"`
	Radio         *string                `json:"radio"`
	RadioName     *string                `json:"radio_name"`
	Operator      *string                `json:"operator"`
	Raw           []byte                 `json:"raw,omitempty"`
	Decoded       any                    `json:"decoded,omitempty"`
	Legs          []SignallingMessageLeg `json:"legs"`
}

type ListSignallingMessagesResponse struct {
	Items      []SignallingMessage `json:"items"`
	Page       int                 `json:"page"`
	PerPage    int                 `json:"per_page"`
	TotalCount int                 `json:"total_count"`
	Capped     bool                `json:"total_count_capped"`
}

type SignallingMessageSettings struct {
	Enabled       bool  `json:"enabled"`
	RetentionDays int   `json:"retention_days"`
	MaxSizeGB     int   `json:"max_size_gb"`
	StoredBytes   int64 `json:"stored_bytes"`
}

type UpdateSignallingMessageSettingsParams struct {
	Enabled       bool `json:"enabled"`
	RetentionDays int  `json:"retention_days"`
	MaxSizeGB     int  `json:"max_size_gb"`
}

type signallingNames struct {
	operators map[int64]string
	radios    map[string]string
}

func listSignallingMessages(cfg Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page, perPage, ok := pagination(w, r, cfg)
		if !ok {
			return
		}

		filter, err := signallingFilter(r, cfg)
		if bad, ok := errors.AsType[*badFilter](err); ok {
			writeError(r.Context(), w, http.StatusBadRequest, bad.Error(), nil, cfg.Logger)
			return
		}

		if err != nil {
			writeError(r.Context(), w, http.StatusInternalServerError, "Failed to list the signalling messages", err,
				cfg.Logger)

			return
		}

		groups, total, capped, err := cfg.SignallingMessages.List(r.Context(), filter, page, perPage)
		if err != nil {
			writeError(r.Context(), w, http.StatusInternalServerError, "Failed to list the signalling messages", err,
				cfg.Logger)

			return
		}

		names, err := lookupSignallingNames(r.Context(), cfg)
		if err != nil {
			writeError(r.Context(), w, http.StatusInternalServerError, "Failed to list the signalling messages", err,
				cfg.Logger)

			return
		}

		items := make([]SignallingMessage, 0, len(groups))
		for _, g := range groups {
			items = append(items, names.message(g, false))
		}

		writeResponse(r.Context(), w, ListSignallingMessagesResponse{
			Items: items, Page: page, PerPage: perPage, TotalCount: total, Capped: capped,
		}, http.StatusOK, cfg.Logger)
	})
}

func getSignallingMessage(cfg Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id < 1 {
			writeError(r.Context(), w, http.StatusBadRequest, "id must be a positive integer", nil, cfg.Logger)
			return
		}

		g, err := cfg.SignallingMessages.Get(r.Context(), id)
		if err != nil {
			if errors.Is(err, signalling.ErrNotFound) {
				writeError(r.Context(), w, http.StatusNotFound, "Signalling message not found", nil, cfg.Logger)
				return
			}

			writeError(r.Context(), w, http.StatusInternalServerError, "Failed to get the signalling message", err,
				cfg.Logger)

			return
		}

		names, err := lookupSignallingNames(r.Context(), cfg)
		if err != nil {
			writeError(r.Context(), w, http.StatusInternalServerError, "Failed to get the signalling message", err,
				cfg.Logger)

			return
		}

		writeResponse(r.Context(), w, names.message(g, true), http.StatusOK, cfg.Logger)
	})
}

func clearSignallingMessages(a *auth) http.Handler {
	cfg := a.cfg

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := cfg.SignallingMessages.Clear(r.Context()); err != nil {
			writeError(r.Context(), w, http.StatusInternalServerError, "Failed to clear the signalling messages", err,
				cfg.Logger)

			return
		}

		p, _ := principalFrom(r.Context())
		a.audit(r, "clear_signalling_messages", p.Email, "Signalling messages cleared")
		writeResponse(r.Context(), w, successResponse{Message: "Signalling messages cleared"}, http.StatusOK, cfg.Logger)
	})
}

func getSignallingMessageSettings(cfg Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s, err := cfg.SignallingMessages.Settings(r.Context())
		if err != nil {
			writeError(r.Context(), w, http.StatusInternalServerError, "Failed to get the signalling message settings", err,
				cfg.Logger)

			return
		}

		stored, err := cfg.SignallingMessages.StoredBytes(r.Context())
		if err != nil {
			writeError(r.Context(), w, http.StatusInternalServerError, "Failed to get the signalling message settings", err,
				cfg.Logger)

			return
		}

		writeResponse(r.Context(), w, SignallingMessageSettings{
			Enabled: s.Enabled, RetentionDays: s.RetentionDays, MaxSizeGB: s.MaxSizeGB, StoredBytes: stored,
		}, http.StatusOK, cfg.Logger)
	})
}

func updateSignallingMessageSettings(a *auth) http.Handler {
	cfg := a.cfg

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var params UpdateSignallingMessageSettingsParams
		if !decodeLimited(w, r, &params, cfg, maxSignallingSettingsBody) {
			return
		}

		if params.RetentionDays < minRetentionDays || params.RetentionDays > maxRetentionDays {
			writeError(r.Context(), w, http.StatusBadRequest,
				fmt.Sprintf("retention_days must be between %d and %d", minRetentionDays, maxRetentionDays), nil, cfg.Logger)

			return
		}

		if params.MaxSizeGB < minMaxSizeGB || params.MaxSizeGB > maxMaxSizeGB {
			writeError(r.Context(), w, http.StatusBadRequest,
				fmt.Sprintf("max_size_gb must be between %d and %d", minMaxSizeGB, maxMaxSizeGB), nil, cfg.Logger)

			return
		}

		old, err := cfg.SignallingMessages.Settings(r.Context())
		if err != nil {
			writeError(r.Context(), w, http.StatusInternalServerError, "Failed to update the signalling message settings",
				err, cfg.Logger)

			return
		}

		s := db.SignallingMessageSettings{
			Enabled: params.Enabled, RetentionDays: params.RetentionDays, MaxSizeGB: params.MaxSizeGB,
		}

		if err := cfg.SignallingMessages.UpdateSettings(r.Context(), s); err != nil {
			writeError(r.Context(), w, http.StatusInternalServerError, "Failed to update the signalling message settings",
				err, cfg.Logger)

			return
		}

		p, _ := principalFrom(r.Context())
		a.audit(r, "update_signalling_message_settings", p.Email,
			fmt.Sprintf("Signalling message settings updated from %s to %s", settingsSummary(old), settingsSummary(s)))

		stored, err := cfg.SignallingMessages.StoredBytes(r.Context())
		if err != nil {
			writeError(r.Context(), w, http.StatusInternalServerError, "Failed to get the signalling message settings", err,
				cfg.Logger)

			return
		}

		writeResponse(r.Context(), w, SignallingMessageSettings{
			Enabled: s.Enabled, RetentionDays: s.RetentionDays, MaxSizeGB: s.MaxSizeGB, StoredBytes: stored,
		}, http.StatusOK, cfg.Logger)
	})
}

func settingsSummary(s db.SignallingMessageSettings) string {
	return fmt.Sprintf("enabled=%t retention_days=%d max_size_gb=%d", s.Enabled, s.RetentionDays, s.MaxSizeGB)
}

type badFilter struct {
	message string
}

func (e *badFilter) Error() string { return e.message }

func filterError(format string, args ...any) error {
	return &badFilter{message: fmt.Sprintf(format, args...)}
}

func signallingFilter(r *http.Request, cfg Config) (signalling.Filter, error) {
	q := r.URL.Query()

	var f signalling.Filter

	for _, t := range []struct {
		name string
		dest *time.Time
	}{{"start", &f.Start}, {"end", &f.End}} {
		if v := q.Get(t.name); v != "" {
			at, err := time.Parse(time.RFC3339, v)
			if err != nil {
				return f, filterError("%s must be an RFC 3339 time", t.name)
			}

			*t.dest = at
		}
	}

	for _, e := range []struct {
		name    string
		dest    *string
		allowed []string
	}{
		{"protocol", &f.Protocol, []string{signalling.S1AP, signalling.NGAP}},
		{"side", &f.Side, []string{signalling.Radio, signalling.Core}},
		{"direction", &f.Direction, []string{signalling.Received, signalling.Sent}},
		{"flow", &f.Flow, []string{signalling.Uplink, signalling.Downlink}},
	} {
		v := q.Get(e.name)
		if v == "" {
			continue
		}

		if !slices.Contains(e.allowed, v) {
			return f, filterError("%s must be one of %s", e.name, strings.Join(e.allowed, ", "))
		}

		*e.dest = v
	}

	for _, e := range []struct {
		name string
		dest *string
	}{{"message_type", &f.MessageType}, {"radio", &f.RadioRef}} {
		v := q.Get(e.name)
		if len(v) > maxFilterLength {
			return f, filterError("%s must be at most %d characters", e.name, maxFilterLength)
		}

		*e.dest = v
	}

	if name := q.Get("operator"); name != "" {
		o, err := cfg.Operators.GetOperator(r.Context(), name)
		if err != nil {
			if errors.Is(err, db.ErrNotFound) {
				return f, filterError("operator %q not found", name)
			}

			return f, fmt.Errorf("look up operator %q: %w", name, err)
		}

		f.OperatorID = o.ID
	}

	return f, nil
}

func lookupSignallingNames(ctx context.Context, cfg Config) (signallingNames, error) {
	ops, err := cfg.Operators.ListOperators(ctx)
	if err != nil {
		return signallingNames{}, err
	}

	names := signallingNames{operators: make(map[int64]string, len(ops)), radios: map[string]string{}}
	for _, o := range ops {
		names.operators[o.ID] = o.Name
	}

	if cfg.S1 != nil {
		for _, n := range cfg.S1.RANNodes() {
			if n.GlobalENBID != nil && n.Name != "" {
				names.radios[n.GlobalENBID.Ref()] = n.Name
			}
		}
	}

	if cfg.NG != nil {
		for _, n := range cfg.NG.RANNodes() {
			if n.GlobalGNBID != nil && n.Name != "" {
				names.radios[n.GlobalGNBID.Ref()] = n.Name
			}
		}
	}

	return names, nil
}

func (n signallingNames) leg(m signalling.Message, detail bool) SignallingMessageLeg {
	l := SignallingMessageLeg{
		ID: m.ID, Timestamp: m.Timestamp, Protocol: m.Protocol, MessageType: m.MessageType, Side: m.Side,
		Direction: m.Direction, LocalAddress: m.LocalAddress, RemoteAddress: m.RemoteAddress,
	}

	if m.RadioRef != "" {
		l.Radio = &m.RadioRef

		if name, ok := n.radios[m.RadioRef]; ok {
			l.RadioName = &name
		}
	}

	if name, ok := n.operators[m.OperatorID]; ok && m.OperatorID != 0 {
		l.Operator = &name
	}

	if detail {
		l.Raw = m.Raw
		l.Decoded = decodeSignalling(m.Protocol, m.Raw)
	}

	return l
}

func (n signallingNames) message(g signalling.Group, detail bool) SignallingMessage {
	l := n.leg(g.Message, detail)
	out := SignallingMessage{
		ID: l.ID, Timestamp: l.Timestamp, Protocol: l.Protocol, MessageType: l.MessageType, Side: l.Side,
		Direction: l.Direction, LocalAddress: l.LocalAddress, RemoteAddress: l.RemoteAddress, Radio: l.Radio,
		RadioName: l.RadioName, Operator: l.Operator, Raw: l.Raw, Decoded: l.Decoded,
		Legs: make([]SignallingMessageLeg, 0, len(g.Legs)),
	}

	for _, m := range g.Legs {
		out.Legs = append(out.Legs, n.leg(m, detail))
	}

	return out
}

func decodeSignalling(protocol string, raw []byte) any {
	switch protocol {
	case signalling.S1AP:
		return s1apdecoder.DecodeS1APMessage(raw)
	case signalling.NGAP:
		return ngapdecoder.DecodeNGAPMessage(raw)
	default:
		return nil
	}
}
