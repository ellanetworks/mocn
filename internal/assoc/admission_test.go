package assoc

import (
	"net/netip"
	"testing"

	"github.com/ellanetworks/mocn/internal/db"
)

type fakeSetup struct {
	ref  string
	tais []TAI
}

func (s fakeSetup) Ref() string { return s.ref }

func (s fakeSetup) Broadcasts([]db.PLMN) bool { return true }

func (s fakeSetup) TAIs() []TAI { return s.tais }

func TestAllowlistAdmit(t *testing.T) {
	plmnA, plmnB := db.PLMN{MCC: "001", MNC: "01"}, db.PLMN{MCC: "001", MNC: "02"}
	enb := db.GlobalENBID{PLMN: plmnA, Type: db.ENBIDMacro, ID: 1}
	setup := fakeSetup{ref: enb.Ref(), tais: []TAI{{PLMN: plmnA, TAC: 1}}}
	own := db.AllowedRadio{
		GlobalENBID: &enb, Addresses: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/24")},
		PLMNs: []db.PLMN{plmnA}, TACs: []uint32{1},
	}
	anyRadio := db.AllowedRadio{AnyRadio: true}

	for name, tc := range map[string]struct {
		radios []db.AllowedRadio
		setup  fakeSetup
		addrs  []string
		want   Admission
	}{
		"own entry":                     {[]db.AllowedRadio{own}, setup, []string{"10.0.0.5"}, AdmissionAllowed},
		"own entry wins over Any radio": {[]db.AllowedRadio{anyRadio, own}, setup, []string{"10.0.0.5"}, AdmissionAllowed},
		"Any radio when own fails":      {[]db.AllowedRadio{anyRadio, own}, setup, []string{"10.9.0.5"}, AdmissionAnyRadio},
		"Any radio for unlisted":        {[]db.AllowedRadio{anyRadio}, setup, []string{"10.9.0.5"}, AdmissionAnyRadio},
		"empty allowlist":               {nil, setup, []string{"10.0.0.5"}, AdmissionNotListed},
		"address outside":               {[]db.AllowedRadio{own}, setup, []string{"10.9.0.5"}, AdmissionAddressNotAllowed},
		"one path outside":              {[]db.AllowedRadio{own}, setup, []string{"10.0.0.5", "10.9.0.5"}, AdmissionAddressNotAllowed},
		"IPv4-mapped address":           {[]db.AllowedRadio{own}, setup, []string{"::ffff:10.0.0.5"}, AdmissionAllowed},
		"no known address":              {[]db.AllowedRadio{own}, setup, nil, AdmissionAddressNotAllowed},
		"PLMN not allowed":              {[]db.AllowedRadio{own}, fakeSetup{ref: enb.Ref(), tais: []TAI{{PLMN: plmnB, TAC: 1}}}, []string{"10.0.0.5"}, AdmissionPLMNNotAllowed},
		"TAC not allowed":               {[]db.AllowedRadio{own}, fakeSetup{ref: enb.Ref(), tais: []TAI{{PLMN: plmnA, TAC: 2}}}, []string{"10.0.0.5"}, AdmissionTACNotAllowed},
		"own reason when Any fails too": {[]db.AllowedRadio{{AnyRadio: true, TACs: []uint32{9}}, own}, fakeSetup{ref: enb.Ref(), tais: []TAI{{PLMN: plmnA, TAC: 2}}}, []string{"10.0.0.5"}, AdmissionTACNotAllowed},
		"Any reason for unlisted radio": {[]db.AllowedRadio{{AnyRadio: true, PLMNs: []db.PLMN{plmnB}}}, setup, []string{"10.0.0.5"}, AdmissionPLMNNotAllowed},
	} {
		got, reason := newAllowlist(tc.radios).admit(tc.setup, tc.addrs)
		if got != tc.want {
			t.Errorf("%s: %s (%s), want %s", name, got, reason, tc.want)
		}

		if (got == AdmissionAllowed || got == AdmissionAnyRadio) != (reason == "") {
			t.Errorf("%s: reason %q for %s", name, reason, got)
		}
	}
}
