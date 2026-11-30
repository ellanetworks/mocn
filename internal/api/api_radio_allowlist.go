package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/ellanetworks/mocn/internal/db"
)

type radioAllowlistStore interface {
	ListAllowedRadios(ctx context.Context) ([]db.AllowedRadio, error)
	GetAllowedRadio(ctx context.Context, ref string) (db.AllowedRadio, error)
	CreateAllowedRadio(ctx context.Context, r db.AllowedRadio) (int64, error)
	UpdateAllowedRadio(ctx context.Context, r db.AllowedRadio) error
	DeleteAllowedRadio(ctx context.Context, ref string) error
}

type ListAllowedRadiosResponse struct {
	Items      []AllowedRadio `json:"items"`
	Page       int            `json:"page"`
	PerPage    int            `json:"per_page"`
	TotalCount int            `json:"total_count"`
}

func listAllowedRadios(cfg Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page, perPage, ok := pagination(w, r, cfg)
		if !ok {
			return
		}

		list, err := cfg.RadioAllowlist.ListAllowedRadios(r.Context())
		if err != nil {
			writeError(r.Context(), w, http.StatusInternalServerError, "Failed to list the radio allowlist", err, cfg.Logger)
			return
		}

		all := make([]AllowedRadio, 0, len(list))
		for _, radio := range list {
			all = append(all, allowedRadioResponse(radio))
		}

		resp := ListAllowedRadiosResponse{Items: pageOf(all, page, perPage), Page: page, PerPage: perPage, TotalCount: len(all)}
		writeResponse(r.Context(), w, resp, http.StatusOK, cfg.Logger)
	})
}

func getAllowedRadio(cfg Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		radio, ok := lookupAllowedRadio(w, r, cfg)
		if ok {
			writeResponse(r.Context(), w, allowedRadioResponse(radio), http.StatusOK, cfg.Logger)
		}
	})
}

func createAllowedRadio(a *auth) http.Handler {
	cfg := a.cfg

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var params CreateAllowedRadioParams
		if !decodeLimited(w, r, &params, cfg, maxAllowedRadioBody) {
			return
		}

		radio, err := allowedRadioOf(params)
		if err != nil {
			writeError(r.Context(), w, http.StatusBadRequest, err.Error(), nil, cfg.Logger)
			return
		}

		if radio.ID, err = cfg.RadioAllowlist.CreateAllowedRadio(r.Context(), radio); err != nil {
			writeAllowlistError(w, r, cfg, err, "Failed to add the radio to the allowlist")
			return
		}

		p, _ := principalFrom(r.Context())
		a.audit(r, "create_allowed_radio", p.Email, "Radio "+radio.Ref()+" added to the allowlist: "+allowances(radio))
		writeResponse(r.Context(), w, allowedRadioResponse(radio), http.StatusCreated, cfg.Logger)
	})
}

func updateAllowedRadio(a *auth) http.Handler {
	cfg := a.cfg

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var params UpdateAllowedRadioParams
		if !decodeLimited(w, r, &params, cfg, maxAllowedRadioBody) {
			return
		}

		old, ok := lookupAllowedRadio(w, r, cfg)
		if !ok {
			return
		}

		radio, err := withAllowances(db.AllowedRadio{ID: old.ID, AnyRadio: old.AnyRadio, GlobalENBID: old.GlobalENBID, GlobalGNBID: old.GlobalGNBID},
			params)
		if err != nil {
			writeError(r.Context(), w, http.StatusBadRequest, err.Error(), nil, cfg.Logger)
			return
		}

		if err := cfg.RadioAllowlist.UpdateAllowedRadio(r.Context(), radio); err != nil {
			writeAllowlistError(w, r, cfg, err, "Failed to update the allowlist entry")
			return
		}

		p, _ := principalFrom(r.Context())
		a.audit(r, "update_allowed_radio", p.Email,
			fmt.Sprintf("Allowlist entry of radio %s updated from %s to %s", radio.Ref(), allowances(old), allowances(radio)))
		writeResponse(r.Context(), w, allowedRadioResponse(radio), http.StatusOK, cfg.Logger)
	})
}

func deleteAllowedRadio(a *auth) http.Handler {
	cfg := a.cfg

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ref := r.PathValue("ref")

		if err := cfg.RadioAllowlist.DeleteAllowedRadio(r.Context(), ref); err != nil {
			writeAllowlistError(w, r, cfg, err, "Failed to remove the radio from the allowlist")
			return
		}

		p, _ := principalFrom(r.Context())
		a.audit(r, "delete_allowed_radio", p.Email, "Radio "+ref+" removed from the allowlist")
		writeResponse(r.Context(), w, successResponse{Message: "Radio removed from the allowlist"}, http.StatusOK,
			cfg.Logger)
	})
}

func lookupAllowedRadio(w http.ResponseWriter, r *http.Request, cfg Config) (db.AllowedRadio, bool) {
	radio, err := cfg.RadioAllowlist.GetAllowedRadio(r.Context(), r.PathValue("ref"))
	if err != nil {
		writeAllowlistError(w, r, cfg, err, "Failed to get the allowlist entry")
		return db.AllowedRadio{}, false
	}

	return radio, true
}

func writeAllowlistError(w http.ResponseWriter, r *http.Request, cfg Config, err error, message string) {
	switch {
	case errors.Is(err, db.ErrNotFound):
		writeError(r.Context(), w, http.StatusNotFound, "Radio not on the allowlist", nil, cfg.Logger)
	case errors.Is(err, db.ErrDuplicate):
		_, what, _ := strings.Cut(err.Error(), db.ErrDuplicate.Error()+": ")

		msg := "The entry lists " + what + " twice"
		if strings.HasPrefix(what, "radio ") {
			msg = "Radio " + strings.TrimPrefix(what, "radio ") + " is already on the allowlist"
		}

		writeError(r.Context(), w, http.StatusConflict, msg, err, cfg.Logger)
	case errors.Is(err, db.ErrConstraintCheck), errors.Is(err, db.ErrInvalid):
		writeError(r.Context(), w, http.StatusBadRequest, "Invalid allowlist entry", err, cfg.Logger)
	default:
		writeError(r.Context(), w, http.StatusInternalServerError, message, err, cfg.Logger)
	}
}

func allowances(r db.AllowedRadio) string {
	resp := allowedRadioResponse(r)

	plmns := make([]string, 0, len(r.PLMNs))
	for _, p := range r.PLMNs {
		plmns = append(plmns, p.String())
	}

	return fmt.Sprintf("addresses %s, PLMNs %s, TACs %s", anyIfEmpty(resp.Addresses), anyIfEmpty(plmns),
		anyIfEmpty(resp.TACs))
}

func anyIfEmpty(list []string) string {
	if len(list) == 0 {
		return "any"
	}

	return strings.Join(list, ",")
}
