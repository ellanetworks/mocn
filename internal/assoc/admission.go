package assoc

import (
	"context"
	"fmt"
	"log/slog"
	"net/netip"
	"slices"
	"time"

	"github.com/ellanetworks/mocn/internal/db"
	"github.com/ellanetworks/mocn/internal/tracing"
)

type Admission string

const (
	AdmissionAllowed           Admission = "allowed"
	AdmissionAnyRadio          Admission = "any_radio"
	AdmissionNotListed         Admission = "not_listed"
	AdmissionAddressNotAllowed Admission = "address_not_allowed"
	AdmissionPLMNNotAllowed    Admission = "plmn_not_allowed"
	AdmissionTACNotAllowed     Admission = "tac_not_allowed"
)

var Admissions = []Admission{
	AdmissionAllowed, AdmissionAnyRadio, AdmissionNotListed, AdmissionAddressNotAllowed, AdmissionPLMNNotAllowed, AdmissionTACNotAllowed,
}

const SetupNotAllowed = "not_allowed"

type NotAllowedError struct {
	Admission Admission
	Reason    string
}

func (e *NotAllowedError) Error() string {
	return e.Reason
}

type UpdateFailure struct {
	Cause  string
	Reason string
	At     time.Time
}

type allowlist struct {
	enforced bool
	radios   map[string]db.AllowedRadio
	any      *db.AllowedRadio
}

func newAllowlist(radios []db.AllowedRadio) allowlist {
	a := allowlist{enforced: true, radios: make(map[string]db.AllowedRadio, len(radios))}

	for _, r := range radios {
		if r.AnyRadio {
			a.any = &r
			continue
		}

		a.radios[r.Ref()] = r
	}

	return a
}

func (a allowlist) admits(admission Admission) bool {
	return !a.enforced || admission == AdmissionAllowed || admission == AdmissionAnyRadio
}

// TS 36.300 clause 4.6.2
// TS 38.300 clause 4.10.2.3
func (a allowlist) admit(setup Setup, addrs []string) (Admission, string) {
	ref := setup.Ref()
	admission, reason := AdmissionNotListed, ref+" is not on the radio allowlist"

	if r, ok := a.radios[ref]; ok {
		if admission, reason = matches(r, setup, addrs, ref); admission == "" {
			return AdmissionAllowed, ""
		}
	}

	if a.any != nil {
		anyAdmission, anyReason := matches(*a.any, setup, addrs, ref)
		if anyAdmission == "" {
			return AdmissionAnyRadio, ""
		}

		if admission == AdmissionNotListed {
			admission, reason = anyAdmission, anyReason
		}
	}

	return admission, reason
}

func matches(r db.AllowedRadio, setup Setup, addrs []string, ref string) (Admission, string) {
	if len(r.Addresses) > 0 {
		if len(addrs) == 0 {
			return AdmissionAddressNotAllowed, "no address of the radio is known for " + ref
		}

		for _, s := range addrs {
			addr, err := netip.ParseAddr(s)
			if err != nil || !slices.ContainsFunc(r.Addresses, func(p netip.Prefix) bool { return p.Contains(addr.Unmap()) }) {
				return AdmissionAddressNotAllowed, fmt.Sprintf("address %s is not allowed for %s", s, ref)
			}
		}
	}

	for _, tai := range setup.TAIs() {
		if len(r.PLMNs) > 0 && !slices.Contains(r.PLMNs, tai.PLMN) {
			return AdmissionPLMNNotAllowed, fmt.Sprintf("PLMN %s is not allowed for %s", tai.PLMN, ref)
		}

		if len(r.TACs) > 0 && !slices.Contains(r.TACs, tai.TAC) {
			return AdmissionTACNotAllowed, fmt.Sprintf("TAC %06x is not allowed for %s", tai.TAC, ref)
		}
	}

	return "", ""
}

func (g *Gateway[S, R, I, C]) admitLocked(n *Radio[S, R], setup S) error {
	if !g.allowlist.enforced {
		return nil
	}

	admission, reason := g.allowlist.admit(setup, n.addrs)
	n.Admission = admission

	if !g.allowlist.admits(admission) {
		return &NotAllowedError{Admission: admission, Reason: reason}
	}

	return nil
}

func (g *Gateway[S, R, I, C]) enforceAllowlistLocked() []*Radio[S, R] {
	var evicted []*Radio[S, R]

	for _, n := range g.radios {
		switch {
		case n.Setup != nil:
			if err := g.admitLocked(n, *n.Setup); err != nil {
				g.removeLocked(n)
				evicted = append(evicted, n)
			}
		case n.Failure != nil && n.Failure.Request != nil && g.allowlist.enforced:
			n.Admission, _ = g.allowlist.admit(*n.Failure.Request, n.addrs)
		}
	}

	return evicted
}

func (g *Gateway[S, R, I, C]) evict(ctx context.Context, radios []*Radio[S, R]) {
	for _, n := range radios {
		_ = n.conn.Abort()

		n.Logger(g.log).WarnContext(ctx, "radio disconnected: it no longer passes the radio allowlist",
			slog.String("admission", string(n.Admission)))
		g.proto.RadioLost(tracing.DetachedRoot(ctx), n)
	}
}

func (g *Gateway[S, R, I, C]) UpdateRejected(n *Radio[S, R], cause, reason string) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if n.Setup != nil {
		n.UpdateFailure = &UpdateFailure{Cause: cause, Reason: reason, At: g.cfg.Now()}
	}
}
