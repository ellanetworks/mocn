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
		TACs:        []uint32{2, 1},
	}
}

func allowedGNB() AllowedRadio {
	return AllowedRadio{
		GlobalGNBID: &GlobalGNBID{PLMN: PLMN{MCC: "001", MNC: "01"}, ID: 42, Length: 22},
		PLMNs:       []PLMN{{MCC: "001", MNC: "01"}},
		TACs:        []uint32{0xffffff},
	}
}

func TestRadioAllowlistStartsWithAnyRadio(t *testing.T) {
	d := openTestDB(t)

	list, err := d.ListAllowedRadios(t.Context())
	if err != nil || len(list) != 1 || !list[0].AnyRadio || list[0].Ref() != AnyRadioRef || list[0].Addresses != nil ||
		list[0].PLMNs != nil || list[0].TACs != nil {
		t.Fatalf("allowlist = %+v, %v, want only the Any radio entry", list, err)
	}

	if _, err := d.CreateAllowedRadio(t.Context(), AllowedRadio{AnyRadio: true}); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("second Any radio entry: %v", err)
	}

	narrowed := AllowedRadio{AnyRadio: true, PLMNs: []PLMN{{MCC: "001", MNC: "01"}}}
	if err := d.UpdateAllowedRadio(t.Context(), narrowed); err != nil {
		t.Fatal(err)
	}

	if err := d.DeleteAllowedRadio(t.Context(), AnyRadioRef); err != nil {
		t.Fatal(err)
	}

	if list, err := d.ListAllowedRadios(t.Context()); err != nil || len(list) != 0 {
		t.Fatalf("allowlist after delete = %+v, %v", list, err)
	}
}

func TestAllowedRadios(t *testing.T) {
	d := openTestDB(t)
	ctx := t.Context()

	for _, r := range []AllowedRadio{allowedGNB(), allowedENB()} {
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

	list, err := d.ListAllowedRadios(ctx)
	if err != nil || len(list) != 3 || !list[0].AnyRadio {
		t.Fatalf("allowlist = %+v, %v", list, err)
	}

	if r := list[1]; r.Ref() != updated.Ref() || r.Addresses != nil || !reflect.DeepEqual(r.TACs, []uint32{7}) {
		t.Fatalf("updated radio = %+v", r)
	}

	unknown := AllowedRadio{GlobalGNBID: &GlobalGNBID{PLMN: PLMN{MCC: "001", MNC: "01"}, ID: 1, Length: 22}}
	if err := d.UpdateAllowedRadio(ctx, unknown); !errors.Is(err, ErrNotFound) {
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

	for name, r := range map[string]AllowedRadio{
		"no identity":          {},
		"any radio with an ID": {AnyRadio: true, GlobalGNBID: allowedGNB().GlobalGNBID},
		"both eNB and gNB IDs": {GlobalENBID: allowedENB().GlobalENBID, GlobalGNBID: allowedGNB().GlobalGNBID},
	} {
		if _, err := d.CreateAllowedRadio(t.Context(), r); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v, want invalid", name, err)
		}
	}

	dup := allowedGNB()
	dup.TACs = []uint32{1, 1}

	if _, err := d.CreateAllowedRadio(t.Context(), dup); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("duplicate TAC: %v", err)
	}
}
