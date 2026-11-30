package api_test

import (
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/ellanetworks/mocn/internal/api"
	"github.com/ellanetworks/mocn/internal/db"
)

const allowedENB = `{"global_enb_id": {"plmn": {"mcc": "001", "mnc": "01"}, "enb_id_type": "home", "enb_id": 268435455},
	"addresses": ["10.0.1.0/24", "::ffff:10.0.2.7", "2001:db8::/48"], "plmns": [{"mcc": "001", "mnc": "01"}],
	"tacs": ["00ffff", "000001"]}`

const allowedENBRef = "eNB:001-01:HomeeNB-fffffff"

var allowlistENBPath = "/api/v1/radio-allowlist/" + url.PathEscape(allowedENBRef)

func TestRadioAllowlist(t *testing.T) {
	t.Parallel()

	a := newTestAPI(t)

	code, result, msg := a.do(t, http.MethodPost, "/api/v1/radio-allowlist", allowedENB)
	if code != http.StatusCreated {
		t.Fatalf("create = %d %q", code, msg)
	}

	want := api.AllowedRadio{
		Ref: allowedENBRef, Type: "eNB", AnyRadio: false,
		GlobalENBID: &api.GlobalENBID{PLMN: api.PLMN{MCC: "001", MNC: "01"}, Type: db.ENBIDHome, ID: 268435455},
		Addresses:   []string{"10.0.1.0/24", "10.0.2.7", "2001:db8::/48"},
		PLMNs:       []api.PLMN{{MCC: "001", MNC: "01"}}, TACs: []string{"00ffff", "000001"},
	}

	if got := decode[api.AllowedRadio](t, result); !reflect.DeepEqual(got, want) {
		t.Fatalf("created = %+v, want %+v", got, want)
	}

	if code, _, msg := a.do(t, http.MethodPost, "/api/v1/radio-allowlist", allowedENB); code != http.StatusConflict ||
		msg != "Radio "+allowedENBRef+" is already on the allowlist" {
		t.Fatalf("duplicate = %d %q", code, msg)
	}

	gnb := `{"global_gnb_id": {"plmn": {"mcc": "001", "mnc": "01"}, "gnb_id": 1, "bit_length": 22},
		"plmns": [{"mcc": "001", "mnc": "01"}], "tacs": ["ffffff"]}`
	if code, _, msg := a.do(t, http.MethodPost, "/api/v1/radio-allowlist", gnb); code != http.StatusCreated {
		t.Fatalf("create gNB = %d %q", code, msg)
	}

	code, result, _ = a.do(t, http.MethodGet, "/api/v1/radio-allowlist?per_page=1&page=2", "")
	if list := decode[api.ListAllowedRadiosResponse](t, result); code != http.StatusOK || list.TotalCount != 3 ||
		len(list.Items) != 1 || list.Items[0].Ref != "eNB:001-01:HomeeNB-fffffff" || list.Items[0].Addresses == nil {
		t.Fatalf("list = %d %s", code, result)
	}

	code, result, msg = a.do(t, http.MethodPut, allowlistENBPath,
		`{"plmns": [{"mcc": "001", "mnc": "02"}], "tacs": ["000002"]}`)
	if got := decode[api.AllowedRadio](t, result); code != http.StatusOK || len(got.Addresses) != 0 ||
		got.GlobalENBID == nil || !reflect.DeepEqual(got.TACs, []string{"000002"}) {
		t.Fatalf("update = %d %q %s", code, msg, result)
	}

	code, result, _ = a.do(t, http.MethodGet, allowlistENBPath, "")
	if got := decode[api.AllowedRadio](t, result); code != http.StatusOK || got.PLMNs[0].MNC != "02" {
		t.Fatalf("get = %d %s", code, result)
	}

	if code, _, msg := a.do(t, http.MethodPut, allowlistENBPath,
		`{"global_enb_id": {"plmn": {"mcc": "001", "mnc": "01"}, "enb_id_type": "macro", "enb_id": 1}, "plmns": [{"mcc": "001", "mnc": "02"}], "tacs": ["000002"]}`); code != http.StatusBadRequest {
		t.Fatalf("update with an identity = %d %q", code, msg)
	}

	if code, _, _ := a.do(t, http.MethodDelete, allowlistENBPath, ""); code != http.StatusOK {
		t.Fatalf("delete = %d", code)
	}

	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		if code, _, msg := a.do(t, method, allowlistENBPath, ""); code != http.StatusNotFound ||
			msg != "Radio not on the allowlist" {
			t.Fatalf("%s after delete = %d %q", method, code, msg)
		}
	}

	if code, _, _ := a.do(t, http.MethodPut, allowlistENBPath, `{"plmns": [{"mcc": "001", "mnc": "02"}], "tacs": ["000002"]}`); code != http.StatusNotFound {
		t.Fatalf("update unknown = %d", code)
	}

	for _, action := range []string{"create_allowed_radio", "update_allowed_radio", "delete_allowed_radio"} {
		if !strings.Contains(a.logs.String(), `"action":"`+action+`"`) {
			t.Errorf("no %s audit event", action)
		}
	}
}

func TestRadioAllowlistValidation(t *testing.T) {
	t.Parallel()

	a := newTestAPI(t)

	const (
		enb   = `"global_enb_id": {"plmn": {"mcc": "001", "mnc": "01"}, "enb_id_type": "macro", "enb_id": 1}`
		gnb   = `"global_gnb_id": {"plmn": {"mcc": "001", "mnc": "01"}, "gnb_id": 1, "bit_length": 22}`
		plmns = `"plmns": [{"mcc": "001", "mnc": "01"}]`
		tacs  = `"tacs": ["000001"]`
	)

	for name, tc := range map[string]struct{ body, msg string }{
		"no identity":     {`{` + plmns + `, ` + tacs + `}`, "set exactly one of any_radio, global_enb_id and global_gnb_id"},
		"two identities":  {`{` + enb + `, ` + gnb + `, ` + plmns + `, ` + tacs + `}`, "set exactly one of any_radio, global_enb_id and global_gnb_id"},
		"any with an ID":  {`{"any_radio": true, ` + enb + `}`, "set exactly one of any_radio, global_enb_id and global_gnb_id"},
		"mapped prefix":   {`{` + enb + `, "addresses": ["::ffff:0.0.0.0/90"]}`, `addresses: "::ffff:0.0.0.0/90" is not an IP address or prefix`},
		"eNB type":        {`{"global_enb_id": {"plmn": {"mcc": "001", "mnc": "01"}, "enb_id_type": "pico", "enb_id": 1}, ` + plmns + `, ` + tacs + `}`, "global_enb_id.enb_id_type must be macro, home, short_macro or long_macro"},
		"eNB ID":          {`{"global_enb_id": {"plmn": {"mcc": "001", "mnc": "01"}, "enb_id_type": "macro", "enb_id": 1048576}, ` + plmns + `, ` + tacs + `}`, "global_enb_id.enb_id must be between 0 and 1048575 for a macro eNB ID"},
		"gNB bit length":  {`{"global_gnb_id": {"plmn": {"mcc": "001", "mnc": "01"}, "gnb_id": 1, "bit_length": 21}, ` + plmns + `, ` + tacs + `}`, "global_gnb_id.bit_length must be between 22 and 32"},
		"bad PLMN":        {`{` + enb + `, "plmns": [{"mcc": "01", "mnc": "01"}], ` + tacs + `}`, "plmns: mcc must be 3 digits"},
		"twice PLMN":      {`{` + enb + `, "plmns": [{"mcc": "001", "mnc": "01"}, {"mcc": "001", "mnc": "01"}], ` + tacs + `}`, "plmns: PLMN 001-01 is listed twice"},
		"short TAC":       {`{` + enb + `, ` + plmns + `, "tacs": ["0001"]}`, `tacs: "0001" must be 6 hexadecimal digits`},
		"eNB TAC":         {`{` + enb + `, ` + plmns + `, "tacs": ["010000"]}`, "tacs: 010000 does not fit the 16-bit TAC of this radio"},
		"twice TAC":       {`{` + gnb + `, ` + plmns + `, "tacs": ["000001", "000001"]}`, "tacs: TAC 000001 is listed twice"},
		"hostname":        {`{` + enb + `, ` + plmns + `, ` + tacs + `, "addresses": ["enb.example.com"]}`, `addresses: "enb.example.com" is not an IP address or prefix`},
		"zone":            {`{` + enb + `, ` + plmns + `, ` + tacs + `, "addresses": ["fe80::1%eth0"]}`, `addresses: "fe80::1%eth0" is not an IP address or prefix`},
		"host bits":       {`{` + enb + `, ` + plmns + `, ` + tacs + `, "addresses": ["10.0.1.5/24"]}`, "addresses: 10.0.1.5/24 has host bits set; use 10.0.1.0/24"},
		"overlap":         {`{` + enb + `, ` + plmns + `, ` + tacs + `, "addresses": ["10.0.0.0/8", "10.0.1.5"]}`, "addresses: 10.0.1.5 overlaps 10.0.0.0/8"},
		"unknown field":   {`{` + enb + `, ` + plmns + `, ` + tacs + `, "label": "x"}`, "Invalid request data"},
		"too many TACs":   {`{` + gnb + `, ` + plmns + `, "tacs": [` + strings.Repeat(`"000001",`, 256) + `"000002"]}`, "tacs: at most 256"},
		"too many PLMNs":  {`{` + gnb + `, "plmns": [` + strings.Repeat(`{"mcc": "001", "mnc": "01"},`, 12) + `{"mcc": "001", "mnc": "01"}], ` + tacs + `}`, "plmns: at most 12"},
		"too many prefix": {`{` + gnb + `, ` + plmns + `, ` + tacs + `, "addresses": [` + strings.Repeat(`"10.0.0.1",`, 16) + `"10.0.0.2"]}`, "addresses: at most 16"},
	} {
		if code, _, msg := a.do(t, http.MethodPost, "/api/v1/radio-allowlist", tc.body); code != http.StatusBadRequest || msg != tc.msg {
			t.Errorf("%s: %d %q, want 400 %q", name, code, msg, tc.msg)
		}
	}
}

func TestAnyRadioEntry(t *testing.T) {
	t.Parallel()

	a := newTestAPI(t)

	code, result, _ := a.do(t, http.MethodGet, "/api/v1/radio-allowlist/any", "")
	if got := decode[api.AllowedRadio](t, result); code != http.StatusOK || !got.AnyRadio || got.Type != "" ||
		len(got.PLMNs) != 0 || len(got.TACs) != 0 || len(got.Addresses) != 0 {
		t.Fatalf("default Any radio entry = %d %s", code, result)
	}

	code, result, msg := a.do(t, http.MethodPut, "/api/v1/radio-allowlist/any", `{"plmns": [{"mcc": "001", "mnc": "01"}]}`)
	if got := decode[api.AllowedRadio](t, result); code != http.StatusOK || !got.AnyRadio || len(got.PLMNs) != 1 {
		t.Fatalf("narrow Any radio = %d %q %s", code, msg, result)
	}

	if code, _, msg := a.do(t, http.MethodPost, "/api/v1/radio-allowlist", `{"any_radio": true}`); code != http.StatusConflict ||
		msg != "Radio any is already on the allowlist" {
		t.Fatalf("second Any radio = %d %q", code, msg)
	}

	a.createUser(t, "nm@example.com", db.RoleNetworkManager)
	networkManager, _ := a.login(t, "nm@example.com", testPassword)

	if code, _, _ := a.doAs(t, networkManager, http.MethodDelete, "/api/v1/radio-allowlist/any", ""); code != http.StatusOK {
		t.Fatalf("delete Any radio as network manager = %d", code)
	}

	code, result, _ = a.do(t, http.MethodPost, "/api/v1/radio-allowlist", `{"any_radio": true}`)
	if got := decode[api.AllowedRadio](t, result); code != http.StatusCreated || got.Ref != "any" || !got.AnyRadio {
		t.Fatalf("recreate Any radio = %d %s", code, result)
	}
}
