package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/ellanetworks/mocn/internal/db"
	"github.com/ellanetworks/mocn/internal/encryption"
	"github.com/ellanetworks/mocn/internal/gtpu"
	"github.com/ellanetworks/mocn/internal/ipsec"
)

type operatorStore interface {
	CreateOperator(ctx context.Context, o db.Operator) (int64, error)
	UpdateOperator(ctx context.Context, o db.Operator) error
	DeleteOperator(ctx context.Context, id int64) error
	GetOperator(ctx context.Context, name string) (db.Operator, error)
	ListOperators(ctx context.Context) ([]db.Operator, error)
}

type Operator struct {
	Name                 string               `json:"name"`
	PWSOperator          bool                 `json:"pws_operator"`
	PLMNs                []PLMN               `json:"plmns"`
	GlobalENBID          *GlobalENBID         `json:"global_enb_id,omitempty"`
	GlobalGNBID          *GlobalGNBID         `json:"global_gnb_id,omitempty"`
	MMEs                 []MME                `json:"mmes"`
	AMFs                 []AMF                `json:"amfs"`
	UserPlane            *UserPlane           `json:"user_plane,omitempty"`
	IPsec                *IPsec               `json:"ipsec,omitempty"`
	UEConnections        *int                 `json:"ue_connections,omitempty"`
	UEConnectionsByRadio []RadioUEConnections `json:"ue_connections_by_radio,omitzero"`
}

type UserPlane struct {
	Aggregation *bool            `json:"aggregation,omitempty"`
	Status      *UserPlaneStatus `json:"status,omitempty"`
}

type UserPlaneStatus struct {
	State     gtpu.State  `json:"state"`
	Reason    gtpu.Reason `json:"reason,omitempty"`
	Interface string      `json:"interface,omitempty"`
	Addresses []string    `json:"addresses"`
	Since     time.Time   `json:"since"`
}

type MME struct {
	TNLAddresses []string   `json:"tnl_addresses"`
	Status       *MMEStatus `json:"status,omitempty"`
}

type AMF struct {
	TNLAddresses []string   `json:"tnl_addresses"`
	Status       *AMFStatus `json:"status,omitempty"`
}

type ListOperatorsResponse struct {
	Items []Operator `json:"items"`
}

func listOperators(cfg Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ops, err := cfg.Operators.ListOperators(r.Context())
		if err != nil {
			writeError(r.Context(), w, http.StatusInternalServerError, "Failed to list operators", err, cfg.Logger)
			return
		}

		ues := ueConnections(cfg)

		resp := ListOperatorsResponse{Items: make([]Operator, 0, len(ops))}
		for _, o := range ops {
			resp.Items = append(resp.Items, withStatus(cfg, o, operatorResponse(cfg, o), ues))
		}

		writeResponse(r.Context(), w, resp, http.StatusOK, cfg.Logger)
	})
}

func getOperator(cfg Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		o, ok := lookupOperator(w, r, cfg)
		if !ok {
			return
		}

		writeResponse(r.Context(), w, operatorDetail(cfg, o), http.StatusOK, cfg.Logger)
	})
}

func createOperator(a *auth) http.Handler {
	cfg := a.cfg

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		o, ok := operatorParams(w, r, cfg)
		if !ok {
			return
		}

		p, _ := principalFrom(r.Context())
		if o.PWSOperator && !allowed(p.Role, permUpdatePWS) {
			forbidPWSChange(w, r, cfg)
			return
		}

		if err := keepPSK(&o, nil); err != nil {
			writeError(r.Context(), w, http.StatusBadRequest, err.Error(), nil, cfg.Logger)
			return
		}

		id, err := cfg.Operators.CreateOperator(r.Context(), o)
		if err != nil {
			writeOperatorError(w, r, cfg, err, "Failed to create operator")
			return
		}

		o.ID = id

		details := "Operator " + o.Name + " created"
		details += ipsecAuditDetails(nil, o.IPsec, false)

		a.audit(r, "create_operator", p.Email, details)
		writeResponse(r.Context(), w, operatorDetail(cfg, o), http.StatusCreated, cfg.Logger)
	})
}

func updateOperator(a *auth) http.Handler {
	cfg := a.cfg

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		o, ok := operatorParams(w, r, cfg)
		if !ok {
			return
		}

		old, ok := lookupOperator(w, r, cfg)
		if !ok {
			return
		}

		o.ID = old.ID

		p, _ := principalFrom(r.Context())
		if o.PWSOperator != old.PWSOperator && !allowed(p.Role, permUpdatePWS) {
			forbidPWSChange(w, r, cfg)
			return
		}

		pskSent := o.IPsec != nil && o.IPsec.PSK != ""

		if err := keepPSK(&o, &old); errors.Is(err, errPSKRequired) {
			writeError(r.Context(), w, http.StatusBadRequest, err.Error(), nil, cfg.Logger)
			return
		} else if err != nil {
			writeError(r.Context(), w, http.StatusInternalServerError, "Failed to read the operator's pre-shared key", err,
				cfg.Logger)

			return
		}

		o.Certificate = old.Certificate

		if err := checkLocalID(o.IPsec, o.Certificate); err != nil {
			writeError(r.Context(), w, http.StatusBadRequest, err.Error(), nil, cfg.Logger)
			return
		}

		if err := cfg.Operators.UpdateOperator(r.Context(), o); err != nil {
			writeOperatorError(w, r, cfg, err, "Failed to update operator")
			return
		}

		details := "Operator " + old.Name + " updated"
		if o.Name != old.Name {
			details = fmt.Sprintf("Operator %s updated and renamed %s", old.Name, o.Name)
		}

		if o.PWSOperator != old.PWSOperator {
			details += fmt.Sprintf(", pws_operator changed to %t", o.PWSOperator)
		}

		details += ipsecAuditDetails(old.IPsec, o.IPsec, pskSent)

		a.audit(r, "update_operator", p.Email, details)
		writeResponse(r.Context(), w, operatorDetail(cfg, o), http.StatusOK, cfg.Logger)
	})
}

func deleteOperator(a *auth) http.Handler {
	cfg := a.cfg

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		o, ok := lookupOperator(w, r, cfg)
		if !ok {
			return
		}

		if err := cfg.Operators.DeleteOperator(r.Context(), o.ID); err != nil {
			writeOperatorError(w, r, cfg, err, "Failed to delete operator")
			return
		}

		p, _ := principalFrom(r.Context())
		a.audit(r, "delete_operator", p.Email, "Operator "+o.Name+" deleted")
		writeResponse(r.Context(), w, successResponse{Message: "Operator deleted successfully"}, http.StatusOK, cfg.Logger)
	})
}

func lookupOperatorSecrets(w http.ResponseWriter, r *http.Request, cfg Config) (db.Operator, bool) {
	o, ok := lookupOperator(w, r, cfg)
	if ok && errors.Is(o.SecretsErr, encryption.ErrLocked) {
		writeError(r.Context(), w, http.StatusInternalServerError, "Failed to read the operator's keys", o.SecretsErr,
			cfg.Logger)

		return db.Operator{}, false
	}

	return o, ok
}

func lookupOperator(w http.ResponseWriter, r *http.Request, cfg Config) (db.Operator, bool) {
	o, err := cfg.Operators.GetOperator(r.Context(), r.PathValue("name"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(r.Context(), w, http.StatusNotFound, "Operator not found", nil, cfg.Logger)
		return db.Operator{}, false
	}

	if err != nil {
		writeError(r.Context(), w, http.StatusInternalServerError, "Failed to retrieve operator", err, cfg.Logger)
		return db.Operator{}, false
	}

	return o, true
}

func writeOperatorError(w http.ResponseWriter, r *http.Request, cfg Config, err error, message string) {
	switch {
	case errors.Is(err, db.ErrNotFound):
		writeError(r.Context(), w, http.StatusNotFound, "Operator not found", nil, cfg.Logger)
	case errors.Is(err, db.ErrDuplicate):
		_, what, _ := strings.Cut(err.Error(), db.ErrDuplicate.Error()+": ")

		msg := "Another operator already has " + what
		if what == "PWS operator" {
			msg = "Another operator is already the PWS operator"
		} else if strings.HasPrefix(what, "MME ") || strings.HasPrefix(what, "AMF ") {
			msg = "The operator lists " + what + " twice"
		}

		writeError(r.Context(), w, http.StatusConflict, msg, err, cfg.Logger)
	case errors.Is(err, db.ErrForeignPLMN):
		writeError(r.Context(), w, http.StatusBadRequest, "The Global eNB and gNB IDs must use one of the operator's PLMNs",
			err, cfg.Logger)
	case errors.Is(err, db.ErrTooManyPLMNs):
		_, msg, _ := strings.Cut(err.Error(), db.ErrTooManyPLMNs.Error()+": ")
		writeError(r.Context(), w, http.StatusBadRequest, msg, err, cfg.Logger)
	case errors.Is(err, db.ErrOverlap):
		_, msg, _ := strings.Cut(err.Error(), db.ErrOverlap.Error()+": ")
		writeError(r.Context(), w, http.StatusConflict, msg, err, cfg.Logger)
	case errors.Is(err, db.ErrConstraintCheck), errors.Is(err, db.ErrInvalid):
		writeError(r.Context(), w, http.StatusBadRequest, "Invalid operator", err, cfg.Logger)
	default:
		writeError(r.Context(), w, http.StatusInternalServerError, message, err, cfg.Logger)
	}
}

func operatorResponse(cfg Config, o db.Operator) Operator {
	aggregation := o.UserPlane.Aggregation && cfg.UserPlane
	resp := Operator{
		Name: o.Name, PWSOperator: o.PWSOperator, PLMNs: plmnsOfDB(o.PLMNs),
		MMEs: make([]MME, 0, len(o.MMEs)), AMFs: make([]AMF, 0, len(o.AMFs)),
		UserPlane: &UserPlane{Aggregation: &aggregation},
		IPsec:     ipsecResponse(o.IPsec, o.Certificate),
	}

	for _, m := range o.MMEs {
		resp.MMEs = append(resp.MMEs, MME{TNLAddresses: append([]string{}, m.TNLAddresses...)})
	}

	for _, m := range o.AMFs {
		resp.AMFs = append(resp.AMFs, AMF{TNLAddresses: append([]string{}, m.TNLAddresses...)})
	}

	if e := o.GlobalENBID; e != nil {
		resp.GlobalENBID = globalENBIDOfDB(*e)
	}

	if g := o.GlobalGNBID; g != nil {
		resp.GlobalGNBID = globalGNBIDOfDB(*g)
	}

	return resp
}

func operatorDetail(cfg Config, o db.Operator) Operator {
	ues := ueConnections(cfg)
	resp := withStatus(cfg, o, operatorResponse(cfg, o), ues)

	if cfg.S1 != nil || cfg.NG != nil {
		resp.UEConnectionsByRadio = ueConnectionsByRadio(o, radios(cfg, ues), ues)
	}

	return resp
}

func forbidPWSChange(w http.ResponseWriter, r *http.Request, cfg Config) {
	writeError(r.Context(), w, http.StatusForbidden, "Only an Admin can choose the PWS operator", nil, cfg.Logger)
}

func ipsecAuditDetails(old, cur *db.IPsec, pskSent bool) string {
	switch {
	case old == nil && cur == nil:
		return ""
	case old == nil:
		return ", IPsec to " + cur.SeGWAddress + " turned on, auth " + string(cur.Auth)
	case cur == nil:
		return ", IPsec turned off"
	}

	var changed []string

	for _, c := range []struct {
		name string
		diff bool
	}{
		{"SeGW address to " + cur.SeGWAddress, old.SeGWAddress != cur.SeGWAddress},
		{"SeGW ID", old.SeGWID != cur.SeGWID},
		{"local ID", old.LocalID != cur.LocalID},
		{"auth to " + string(cur.Auth), old.Auth != cur.Auth},
		{"operator CA", old.OperatorCA != cur.OperatorCA},
		{"inner addresses", old.InnerIPv4 != cur.InnerIPv4 || old.InnerIPv6 != cur.InnerIPv6},
		{"operator networks", !slices.Equal(old.OperatorNetworks, cur.OperatorNetworks)},
		{"additional key exchange to " + cmp.Or(string(cur.AdditionalKE), "none"), old.AdditionalKE != cur.AdditionalKE},
		{"PSK", pskSent},
	} {
		if c.diff {
			changed = append(changed, c.name)
		}
	}

	if len(changed) == 0 {
		return ""
	}

	return ", IPsec changed: " + strings.Join(changed, ", ")
}

func resetIPsec(a *auth) http.Handler {
	cfg := a.cfg

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		o, ok := lookupOperator(w, r, cfg)
		if !ok {
			return
		}

		if o.IPsec == nil {
			writeError(r.Context(), w, http.StatusConflict, "The operator does not use IPsec", nil, cfg.Logger)
			return
		}

		var err error
		if cfg.IPsec == nil {
			err = ipsec.ErrUnavailable
		} else {
			err = cfg.IPsec.Reset(r.Context(), o.ID)
		}

		switch {
		case errors.Is(err, ipsec.ErrUnavailable):
			writeError(r.Context(), w, http.StatusServiceUnavailable, "charon is not reachable", err, cfg.Logger)
			return
		case errors.Is(err, ipsec.ErrBusy):
			writeError(r.Context(), w, http.StatusServiceUnavailable, "IPsec is busy, try again", err, cfg.Logger)
			return
		case errors.Is(err, ipsec.ErrNoTunnel):
			writeError(r.Context(), w, http.StatusConflict, "The operator's IPsec tunnel is not set up yet", err, cfg.Logger)
			return
		case err != nil:
			writeError(r.Context(), w, http.StatusInternalServerError, "Failed to reset the IPsec tunnel", err, cfg.Logger)
			return
		}

		p, _ := principalFrom(r.Context())
		a.audit(r, "reset_operator_ipsec", p.Email, "IPsec tunnel of operator "+o.Name+" reset")
		writeResponse(r.Context(), w, successResponse{Message: "IPsec tunnel reset"}, http.StatusOK, cfg.Logger)
	})
}
