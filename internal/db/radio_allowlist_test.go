package db

import (
	"errors"
	"net/netip"
	"reflect"
	"testing"
)

func allowedENB() AllowedRadio {
	return AllowedRadio{
		GlobalENBID: &GlobalENBID{PLMN: PLMN{MCC: "001", MNC: "01"}, Type: ENBIDHome, ID: 1 << 27},
		Addresses:   []netip.Prefix{netip.MustParsePrefix("10.0.1.0/24"), netip.MustParsePrefix("2001:db8::7/128")},
		PLMNs:       []PLMN{{MCC: "001", MNC: "01"}, {MCC: "001", MNC: "002"}},
		TACs:        []uint32{1, 2},
	}
}

func allowedGNB() AllowedRadio {
	return AllowedRadio{
		GlobalGNBID: &GlobalGNBID{PLMN: PLMN{MCC: "001", MNC: "01"}, ID: 42, Length: 22},
		PLMNs:       []PLMN{{MCC: "001", MNC: "01"}},
		TACs:        []uint32{0xffffff},
	}
}

func TestRadioAdmissionDefaultsToOpen(t *testing.T) {
	d := openTestDB(t)

	mode, err := d.GetRadioAdmission(t.Context())
	if err != nil || mode != RadioAdmissionOpen {
		t.Fatalf("admission = %q, %v, want open", mode, err)
	}

	if err := d.SetRadioAdmission(t.Context(), RadioAdmissionAllowlist); err != nil {
		t.Fatal(err)
	}

	list, err := d.GetRadioAllowlist(t.Context())
	if err != nil || list.Admission != RadioAdmissionAllowlist || len(list.Radios) != 0 {
		t.Fatalf("allowlist = %+v, %v", list, err)
	}

	if err := d.SetRadioAdmission(t.Context(), "closed"); !errors.Is(err, ErrConstraintCheck) {
		t.Fatalf("invalid mode: %v", err)
	}
}

func TestAllowedRadios(t *testing.T) {
	d := openTestDB(t)
	ctx := t.Context()

	for _, r := range []AllowedRadio{allowedENB(), allowedGNB()} {
		if _, err := d.CreateAllowedRadio(ctx, r); err != nil {
			t.Fatalf("create %s: %v", r.Ref(), err)
		}
	}

	if _, err := d.CreateAllowedRadio(ctx, allowedGNB()); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("duplicate radio: %v", err)
	}

	got, err := d.GetAllowedRadio(ctx, allowedENB().Ref())
	if err != nil {
		t.Fatal(err)
	}

	want := allowedENB()
	want.ID = got.ID

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("radio = %+v, want %+v", got, want)
	}

	updated := allowedENB()
	updated.Addresses, updated.TACs = nil, []uint32{7}

	if err := d.UpdateAllowedRadio(ctx, updated); err != nil {
		t.Fatal(err)
	}

	list, err := d.GetRadioAllowlist(ctx)
	if err != nil || len(list.Radios) != 2 {
		t.Fatalf("allowlist = %+v, %v", list, err)
	}

	if r := list.Radios[0]; r.Ref() != updated.Ref() || r.Addresses != nil || !reflect.DeepEqual(r.TACs, []uint32{7}) {
		t.Fatalf("updated radio = %+v", r)
	}

	if err := d.UpdateAllowedRadio(ctx, AllowedRadio{GlobalGNBID: &GlobalGNBID{PLMN: PLMN{MCC: "001", MNC: "01"}, ID: 1, Length: 22}}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("update unknown radio: %v", err)
	}

	if err := d.DeleteAllowedRadio(ctx, updated.Ref()); err != nil {
		t.Fatal(err)
	}

	if err := d.DeleteAllowedRadio(ctx, updated.Ref()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete twice: %v", err)
	}

	var parts int
	if err := d.writer.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM radio_allowlist_plmns) +
		(SELECT count(*) FROM radio_allowlist_tacs) + (SELECT count(*) FROM radio_allowlist_addresses)`).Scan(&parts); err != nil || parts != 2 {
		t.Fatalf("rows left after delete = %d, %v, want the gNB's 2", parts, err)
	}
}

func TestAllowedRadioChecks(t *testing.T) {
	d := openTestDB(t)

	for name, r := range map[string]AllowedRadio{
		"macro eNB ID":   {GlobalENBID: &GlobalENBID{PLMN: PLMN{MCC: "001", MNC: "01"}, Type: ENBIDMacro, ID: 1 << 20}},
		"home eNB ID":    {GlobalENBID: &GlobalENBID{PLMN: PLMN{MCC: "001", MNC: "01"}, Type: ENBIDHome, ID: 1 << 28}},
		"gNB ID":         {GlobalGNBID: &GlobalGNBID{PLMN: PLMN{MCC: "001", MNC: "01"}, ID: 1 << 22, Length: 22}},
		"gNB bit length": {GlobalGNBID: &GlobalGNBID{PLMN: PLMN{MCC: "001", MNC: "01"}, ID: 1, Length: 21}},
		"TAC":            {GlobalGNBID: &GlobalGNBID{PLMN: PLMN{MCC: "001", MNC: "01"}, ID: 1, Length: 22}, TACs: []uint32{1 << 24}},
		"MNC":            {GlobalGNBID: &GlobalGNBID{PLMN: PLMN{MCC: "001", MNC: "1"}, ID: 1, Length: 22}},
	} {
		if _, err := d.CreateAllowedRadio(t.Context(), r); !errors.Is(err, ErrConstraintCheck) {
			t.Errorf("%s: %v, want a check violation", name, err)
		}
	}

	if _, err := d.CreateAllowedRadio(t.Context(), AllowedRadio{}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("no identity: %v", err)
	}

	dup := allowedGNB()
	dup.TACs = []uint32{1, 1}

	if _, err := d.CreateAllowedRadio(t.Context(), dup); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("duplicate TAC: %v", err)
	}
}
