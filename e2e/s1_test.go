//go:build e2e

package e2e

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	adminEmail = "admin@ellanetworks.com"
	adminPass  = "e2e-password-123"
)

type lab struct {
	operator string
	plmn     plmn
	enbID    int
	gnbID    int
	mme      string
	amf      string
	core     string
	coreLog  coreLog
	dn       string
	dnHost   string
	enb      string
	radio    string
	srsue    string
	imsi     string
	ueNet    string
	pagedUE  bool
	ipsec    map[string]any
}

var labs = []lab{
	{
		operator: "ella-core", plmn: plmn{MCC: "001", MNC: "01"}, enbID: 1, gnbID: 1, mme: "10.90.4.14", amf: "10.90.4.14",
		core: "ella-core", coreLog: ellaCoreLog, dn: "10.90.3.3", dnHost: "router", enb: "srsenb",
		radio: "eNB:001-01:MacroeNB-0019b", srsue: "srsue", imsi: "001010000000001", ueNet: "10.45.",
	},
	{
		operator: "open5gs-b", plmn: plmn{MCC: "001", MNC: "02"}, enbID: 2, gnbID: 2, mme: "10.90.0.11", amf: "10.90.0.13",
		core: "open5gs-b", coreLog: open5gsMMELog("open5gs-b"), dn: "10.46.0.1", dnHost: "open5gs-b", enb: "srsenb-b",
		radio: "eNB:001-02:MacroeNB-0019c", srsue: "srsue-b", imsi: "001020000000002", ueNet: "10.46.", pagedUE: true,
		ipsec: map[string]any{
			"segw": map[string]string{"address": "10.90.5.40", "id": "segw.e2e.example"}, "auth": "certificate",
			"inner_addresses": []string{"192.0.2.30"}, "operator_networks": []string{"10.90.0.11", "10.90.0.13"},
		},
	},
}

type coreLog struct {
	args           []string
	accepted       []string
	attached       []string
	idle           []string
	serviceRequest []string
	detached       []string
}

const ellaSUPI = `"supi":"imsi-{imsi}"`

var ellaCoreLog = coreLog{
	args:           []string{"logs", "--no-color", "ella-core"},
	accepted:       []string{`"msg":"Radio setup complete"`, `"ran_addr":"10.90.4.30`, `"rat":"4g"`},
	attached:       []string{`"msg":"UE registration accepted"`, ellaSUPI},
	idle:           []string{`"msg":"UE idle"`, ellaSUPI, `"rat":"4g"`},
	serviceRequest: []string{`"msg":"Service Request accepted"`, ellaSUPI},
	detached:       []string{`"msg":"Detach Request"`, ellaSUPI},
}

func open5gsMMELog(core string) coreLog {
	return coreLog{
		args:           []string{"exec", "-T", core, "cat", "/var/log/open5gs/mme.log"},
		accepted:       []string{"eNB-S1 accepted[192.0.2.30]"},
		attached:       []string{"[{imsi}] Attach complete"},
		idle:           []string{"Number of eNB-UEs is now 0"},
		serviceRequest: []string{"[{imsi}] Service request"},
		detached:       []string{"Detach request"},
	}
}

type labPKI struct {
	ca, chain, key string
}

func readLabPKI(t *testing.T) labPKI {
	t.Helper()

	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join(".pki", name))
		if err != nil {
			t.Fatalf("read the lab PKI: %v", err)
		}

		return string(data)
	}

	ca := read("ca.pem")

	return labPKI{ca: ca, chain: read("mocn.pem") + ca, key: read("mocn.key")}
}

type client struct {
	base  string
	token string
	http  *http.Client
}

func newClient(env, fallback string) *client {
	base := os.Getenv(env)
	if base == "" {
		base = fallback
	}

	return &client{base: base, http: &http.Client{Timeout: 10 * time.Second}}
}

func (c *client) do(ctx context.Context, method, path string, body any, out any) (int, error) {
	var r io.Reader

	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}

		r = bytes.NewReader(b)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.base+path, r)
	if err != nil {
		return 0, err
	}

	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, err
	}

	if resp.StatusCode >= 300 {
		return resp.StatusCode, fmt.Errorf("%s %s: %d: %s", method, path, resp.StatusCode, raw)
	}

	if out == nil {
		return resp.StatusCode, nil
	}

	if s, ok := out.(*string); ok {
		*s = string(raw)
		return resp.StatusCode, nil
	}

	var envelope struct {
		Result json.RawMessage `json:"result"`
	}

	if err := json.Unmarshal(raw, &envelope); err != nil {
		return resp.StatusCode, err
	}

	return resp.StatusCode, json.Unmarshal(envelope.Result, out)
}

func eventually(ctx context.Context, t *testing.T, what string, timeout time.Duration, check func() error) {
	t.Helper()

	deadline := time.Now().Add(timeout)

	for {
		err := check()
		if err == nil {
			t.Logf("ready: %s", what)
			return
		}

		if time.Now().After(deadline) {
			t.Fatalf("timed out after %s waiting for %s: %v", timeout, what, err)
		}

		select {
		case <-ctx.Done():
			t.Fatalf("stopped waiting for %s: %v (last error: %v)", what, ctx.Err(), err)
		case <-time.After(500 * time.Millisecond):
		}
	}
}

type plmn struct {
	MCC string `json:"mcc"`
	MNC string `json:"mnc"`
}

type globalENBID struct {
	PLMN      plmn   `json:"plmn"`
	ENBIDType string `json:"enb_id_type"`
	ENBID     int    `json:"enb_id"`
}

type mmeStatus struct {
	State             string `json:"state"`
	PrimaryTNLAddress string `json:"primary_tnl_address"`
	MMEName           string `json:"mme_name"`
}

type coreNode struct {
	TNLAddresses []string   `json:"tnl_addresses"`
	Status       *mmeStatus `json:"status,omitempty"`
}

type globalGNBID struct {
	PLMN      plmn `json:"plmn"`
	GNBID     int  `json:"gnb_id"`
	BitLength int  `json:"bit_length"`
}

type operator struct {
	Name        string       `json:"name"`
	PLMNs       []plmn       `json:"plmns"`
	GlobalENBID *globalENBID `json:"global_enb_id"`
	GlobalGNBID *globalGNBID `json:"global_gnb_id"`
	MMEs        []coreNode   `json:"mmes"`
	AMFs        []coreNode   `json:"amfs"`
	IPsec       *ipsec       `json:"ipsec,omitempty"`
}

type ipsec struct {
	Status *struct {
		State string `json:"state"`
		Error string `json:"error"`
	} `json:"status"`
}

type ueConnection struct {
	Interface string `json:"interface"`
	Radio     struct {
		Ref         string `json:"ref"`
		ENBUES1APID int    `json:"enb_ue_s1ap_id"`
		MMEUES1APID int    `json:"mme_ue_s1ap_id"`
		RANUENGAPID int    `json:"ran_ue_ngap_id"`
		AMFUENGAPID int    `json:"amf_ue_ngap_id"`
	} `json:"radio"`
	MME struct {
		TNLAddresses []string `json:"tnl_addresses"`
		ENBUES1APID  int      `json:"enb_ue_s1ap_id"`
		MMEUES1APID  *int     `json:"mme_ue_s1ap_id"`
	} `json:"mme"`
	AMF *struct {
		TNLAddresses []string `json:"tnl_addresses"`
		RANUENGAPID  int      `json:"ran_ue_ngap_id"`
		AMFUENGAPID  *int     `json:"amf_ue_ngap_id"`
	} `json:"amf"`
	Operator string `json:"operator"`
	PLMN     plmn   `json:"plmn"`
	TAI      *struct {
		TAC string `json:"tac"`
	} `json:"tai"`
	NRCGI *struct {
		CellID int `json:"cell_id"`
	} `json:"nr_cgi"`
}

type radio struct {
	Ref           string       `json:"ref"`
	Type          string       `json:"type"`
	GlobalENBID   *globalENBID `json:"global_enb_id"`
	Name          string       `json:"name"`
	State         string       `json:"state"`
	TNLAddresses  []string     `json:"tnl_addresses"`
	UEConnections int          `json:"ue_connections"`
}

func metric(text, name string, labels map[string]string) (float64, bool) {
	sc := bufio.NewScanner(strings.NewReader(text))
	for sc.Scan() {
		line := sc.Text()
		if v, ok := strings.CutPrefix(line, name+" "); ok {
			if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil && len(labels) == 0 {
				return f, true
			}

			continue
		}

		if !strings.HasPrefix(line, name+"{") {
			continue
		}

		end := strings.LastIndex(line, "}")
		if end < 0 {
			continue
		}

		matched := true

		for k, v := range labels {
			if !strings.Contains(line[:end], fmt.Sprintf("%s=%q", k, v)) {
				matched = false
				break
			}
		}

		if !matched {
			continue
		}

		f, err := strconv.ParseFloat(strings.TrimSpace(line[end+1:]), 64)
		if err != nil {
			continue
		}

		return f, true
	}

	return 0, false
}

var ellaCoreSubscribers = []string{"001010000000001", "001010000000011"}

func setUpEllaCore(ctx context.Context, t *testing.T) *client {
	t.Helper()

	c := newClient("E2E_CORE_API", "http://127.0.0.1:5033")

	eventually(ctx, t, "Ella Core API", 120*time.Second, func() error {
		_, err := c.do(ctx, http.MethodGet, "/api/v1/status", nil, nil)
		return err
	})

	var login struct {
		Token string `json:"token"`
	}

	creds := map[string]string{"email": adminEmail, "password": adminPass}

	status, err := c.do(ctx, http.MethodPost, "/api/v1/init", creds, &login)
	if status == http.StatusForbidden {
		_, err = c.do(ctx, http.MethodPost, "/api/v1/auth/login", creds, &login)
	}

	if err != nil {
		t.Fatalf("authenticate to Ella Core: %v", err)
	}

	c.token = login.Token

	var apiToken struct {
		Token string `json:"token"`
	}

	name := map[string]string{"name": fmt.Sprintf("e2e-%d", time.Now().UnixNano())}
	if _, err := c.do(ctx, http.MethodPost, "/api/v1/users/me/api-tokens", name, &apiToken); err != nil {
		t.Fatalf("create an Ella Core API token: %v", err)
	}

	c.token = apiToken.Token

	if _, err := c.do(ctx, http.MethodPut, "/api/v1/slices/default/data-networks/internet", map[string]bool{"nat": false}, nil); err != nil {
		t.Fatalf("disable NAT on Ella Core: %v", err)
	}

	nasSecurity := map[string][]string{"ciphering": {"NULL", "AES", "SNOW3G"}, "integrity": {"AES", "SNOW3G"}}
	if _, err := c.do(ctx, http.MethodPut, "/api/v1/operator/nas-security", nasSecurity, nil); err != nil {
		t.Fatalf("set the Ella Core NAS security algorithms: %v", err)
	}

	for _, imsi := range ellaCoreSubscribers {
		status, err := c.do(ctx, http.MethodGet, "/api/v1/subscribers/"+imsi, nil, nil)
		if status != http.StatusNotFound {
			if err != nil {
				t.Fatalf("get Ella Core subscriber %s: %v", imsi, err)
			}

			continue
		}

		sub := map[string]string{
			"imsi":           imsi,
			"key":            "465b5ce8b199b49faa5f0a2ee238a6bc",
			"opc":            "cd63cb71954a9f4e48a5994e37a02baf",
			"sequenceNumber": "000000000001",
			"profile_name":   "default",
		}

		if _, err := c.do(ctx, http.MethodPost, "/api/v1/subscribers", sub, nil); err != nil {
			t.Fatalf("create Ella Core subscriber %s: %v", imsi, err)
		}
	}

	return c
}

func setUp(ctx context.Context, t *testing.T) *client {
	t.Helper()

	setUpEllaCore(ctx, t)

	c := newClient("E2E_API", "http://127.0.0.1:5032")

	eventually(ctx, t, "Ella MOCN API", 120*time.Second, func() error {
		_, err := c.do(ctx, http.MethodGet, "/api/v1/status", nil, nil)
		return err
	})

	var login struct {
		Token string `json:"token"`
	}

	creds := map[string]string{"email": adminEmail, "password": adminPass}

	status, err := c.do(ctx, http.MethodPost, "/api/v1/init", creds, &login)
	if status == http.StatusForbidden {
		_, err = c.do(ctx, http.MethodPost, "/api/v1/auth/login", creds, &login)
	}

	if err != nil {
		t.Fatalf("authenticate: %v", err)
	}

	c.token = login.Token

	pki := readLabPKI(t)

	for _, l := range labs {
		op := map[string]any{
			"name":          l.operator,
			"plmns":         []plmn{l.plmn},
			"global_enb_id": &globalENBID{PLMN: l.plmn, ENBIDType: "macro", ENBID: l.enbID},
			"global_gnb_id": &globalGNBID{PLMN: l.plmn, GNBID: l.gnbID, BitLength: 22},
			"mmes":          []coreNode{{TNLAddresses: []string{l.mme}}},
			"amfs":          []coreNode{{TNLAddresses: []string{l.amf}}},
		}

		if l.ipsec != nil {
			ipsec := maps.Clone(l.ipsec)
			ipsec["operator_ca"] = pki.ca
			op["ipsec"] = ipsec
		}

		status, err = c.do(ctx, http.MethodPost, "/api/v1/operators", op, nil)
		if status == http.StatusConflict {
			_, err = c.do(ctx, http.MethodPut, "/api/v1/operators/"+l.operator, op, nil)
		}

		if err != nil {
			t.Fatalf("configure operator %s: %v", l.operator, err)
		}

		if l.ipsec != nil {
			body := map[string]string{"certificate_chain": pki.chain, "private_key": pki.key}
			if _, err := c.do(ctx, http.MethodPut, "/api/v1/operators/"+l.operator+"/ipsec/certificate", body, nil); err != nil {
				t.Fatalf("install the lab certificate for %s: %v", l.operator, err)
			}
		}
	}

	return c
}

func TestS1Setup(t *testing.T) {
	ctx := t.Context()
	c := setUp(ctx, t)

	if _, err := compose(ctx, "up", "-d", "srsenb", "srsenb-b"); err != nil {
		t.Fatal(err)
	}

	eventually(ctx, t, "radios up", 120*time.Second, func() error {
		var nodes struct {
			Items []radio `json:"items"`
		}

		if _, err := c.do(ctx, http.MethodGet, "/api/v1/radios", nil, &nodes); err != nil {
			return err
		}

		var enbs []radio

		for _, n := range nodes.Items {
			if n.Type == "eNB" {
				enbs = append(enbs, n)
			}
		}

		if len(enbs) != len(labs) {
			return fmt.Errorf("want %d eNBs, got %+v", len(labs), nodes.Items)
		}

		for _, n := range enbs {
			if n.State != "up" {
				return fmt.Errorf("radio not up: %+v", n)
			}
		}

		return nil
	})

	for _, l := range labs {
		var one radio
		if _, err := c.do(ctx, http.MethodGet, "/api/v1/radios/"+l.radio, nil, &one); err != nil ||
			one.Ref != l.radio || one.State != "up" {
			t.Fatalf("GET radio by ref = %+v, %v", one, err)
		}

		if l.ipsec != nil {
			eventually(ctx, t, l.operator+" IPsec up", 60*time.Second, func() error {
				var got operator
				if _, err := c.do(ctx, http.MethodGet, "/api/v1/operators/"+l.operator, nil, &got); err != nil {
					return err
				}

				if got.IPsec == nil || got.IPsec.Status == nil || got.IPsec.Status.State != "up" {
					return fmt.Errorf("IPsec not up: %+v", got.IPsec)
				}

				return nil
			})
		}

		eventually(ctx, t, l.operator+" MME up", 120*time.Second, func() error {
			var got operator
			if _, err := c.do(ctx, http.MethodGet, "/api/v1/operators/"+l.operator, nil, &got); err != nil {
				return err
			}

			if len(got.MMEs) != 1 {
				return fmt.Errorf("want 1 MME, got %+v", got.MMEs)
			}

			s := got.MMEs[0].Status
			if s == nil {
				return errors.New("MME has no status")
			}

			if s.State != "up" {
				return fmt.Errorf("MME not up: %+v", *s)
			}

			return nil
		})

		eventually(ctx, t, l.core+" MME accepted Ella MOCN", 30*time.Second, l.coreLog.logged(ctx, 0, l.coreLog.accepted, l.imsi))
	}

	eventually(ctx, t, "S1 Setup metrics", 30*time.Second, func() error {
		var text string
		if _, err := c.do(ctx, http.MethodGet, "/api/v1/metrics", nil, &text); err != nil {
			return err
		}

		for side, want := range map[string]float64{"radio": float64(len(labs)), "core": float64(len(labs))} {
			labels := map[string]string{"interface": "s1", "side": side, "result": "success"}

			v, ok := metric(text, "ellamocn_setup_attempts_total", labels)
			if !ok {
				return fmt.Errorf("ellamocn_setup_attempts_total%v missing", labels)
			}

			if v < want {
				return fmt.Errorf("ellamocn_setup_attempts_total%v = %v", labels, v)
			}
		}

		radios := map[string]string{"interface": "s1", "state": "up"}
		if v, ok := metric(text, "ellamocn_radio_associations", radios); !ok || v != float64(len(labs)) {
			return fmt.Errorf("ellamocn_radio_associations%v = %v, %v", radios, v, ok)
		}

		for _, l := range labs {
			core := map[string]string{"interface": "s1", "operator": l.operator, "state": "up"}
			if v, ok := metric(text, "ellamocn_core_associations", core); !ok || v != 1 {
				return fmt.Errorf("ellamocn_core_associations%v = %v, %v", core, v, ok)
			}

			overloaded := map[string]string{"interface": "s1", "operator": l.operator}
			if v, ok := metric(text, "ellamocn_core_overloaded", overloaded); !ok || v != 0 {
				return fmt.Errorf("ellamocn_core_overloaded%v = %v, %v", overloaded, v, ok)
			}
		}

		return nil
	})
}

func compose(ctx context.Context, args ...string) (string, error) {
	var stderr bytes.Buffer

	cmd := exec.CommandContext(ctx, "docker", append([]string{"compose"}, args...)...)
	cmd.Stderr = &stderr

	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("docker compose %s: %w: %s%s", strings.Join(args, " "), err, out, stderr.Bytes())
	}

	return string(out), nil
}

func startServices(ctx context.Context, t *testing.T, services ...string) {
	t.Helper()

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()

		if _, err := compose(ctx, append([]string{"stop", "-t", "1"}, services...)...); err != nil {
			t.Error(err)
		}
	})

	if _, err := compose(ctx, append([]string{"up", "-d"}, services...)...); err != nil {
		t.Fatal(err)
	}
}

func logMark(ctx context.Context, t *testing.T, args ...string) int {
	t.Helper()

	out, err := compose(ctx, args...)
	if err != nil {
		t.Fatal(err)
	}

	return len(out)
}

func logContains(ctx context.Context, what string, args ...string) func() error {
	return logContainsAfter(ctx, what, 0, args...)
}

func logContainsAfter(ctx context.Context, what string, mark int, args ...string) func() error {
	return func() error {
		out, err := compose(ctx, args...)
		if err != nil {
			return err
		}

		if len(out) < mark {
			return fmt.Errorf("log shrank from %d to %d bytes", mark, len(out))
		}

		if !strings.Contains(out[mark:], what) {
			return fmt.Errorf("%q not logged yet", what)
		}

		return nil
	}
}

func relayedToCore(ctx context.Context, msg, ref, procedure string) func() error {
	return func() error {
		out, err := compose(ctx, "logs", "--no-color", "mocn")
		if err != nil {
			return err
		}

		for line := range strings.SplitSeq(out, "\n") {
			if strings.Contains(line, `"msg":"`+msg+`","radio":"`+ref+`"`) && strings.Contains(line, `"procedure":"`+procedure+`"`) {
				return nil
			}
		}

		return fmt.Errorf("%s from %s not relayed to the core yet", procedure, ref)
	}
}

func (cl coreLog) mark(ctx context.Context, t *testing.T) int {
	t.Helper()

	return logMark(ctx, t, cl.args...)
}

func (cl coreLog) logged(ctx context.Context, mark int, patterns []string, imsi string) func() error {
	return func() error {
		out, err := compose(ctx, cl.args...)
		if err != nil {
			return err
		}

		if len(out) < mark {
			return fmt.Errorf("log shrank from %d to %d bytes", mark, len(out))
		}

		want := make([]string, len(patterns))
		for i, p := range patterns {
			want[i] = strings.ReplaceAll(p, "{imsi}", imsi)
		}

	lines:
		for line := range strings.SplitSeq(out[mark:], "\n") {
			for _, w := range want {
				if !strings.Contains(line, w) {
					continue lines
				}
			}

			return nil
		}

		return fmt.Errorf("%q not logged yet", want)
	}
}

func ueConnections(ctx context.Context, c *client) ([]ueConnection, error) {
	var list struct {
		Items []ueConnection `json:"items"`
	}

	_, err := c.do(ctx, http.MethodGet, "/api/v1/ue-connections", nil, &list)

	return list.Items, err
}

func ping(ctx context.Context, l lab) error {
	return uePing(ctx, l.srsue, l.dn)
}

func uePing(ctx context.Context, ue, dn string) error {
	_, err := compose(ctx, "exec", "-T", ue, "sh", "-c",
		fmt.Sprintf("ip route replace %[1]s dev tun_srsue && ping -c 1 -w 15 -I tun_srsue %[1]s", dn))

	return err
}

func ueAddress(ctx context.Context, l lab) (string, error) {
	out, err := compose(ctx, "logs", "--no-color", l.srsue)
	if err != nil {
		return "", err
	}

	const marker = "Network attach successful. IP: "

	i := strings.LastIndex(out, marker)
	if i < 0 {
		return "", errors.New("srsue not attached")
	}

	return strings.Fields(out[i+len(marker):])[0], nil
}

func operatorUEs(ctx context.Context, c *client, l lab) ([]ueConnection, error) {
	items, err := ueConnections(ctx, c)

	var out []ueConnection

	for _, u := range items {
		if u.Operator == l.operator && u.Interface == "s1" {
			out = append(out, u)
		}
	}

	return out, err
}

func TestUEAttachServiceRequestDetach(t *testing.T) {
	ctx := t.Context()
	c := setUp(ctx, t)

	for _, l := range labs {
		t.Run(l.operator, func(t *testing.T) {
			ueLifecycle(t.Context(), t, c, l)
		})
	}
}

func TestRelayMetrics(t *testing.T) {
	ctx := t.Context()
	c := setUp(ctx, t)

	eventually(ctx, t, "relay metrics", 10*time.Second, func() error {
		var text string
		if _, err := c.do(ctx, http.MethodGet, "/api/v1/metrics", nil, &text); err != nil {
			return err
		}

		relayed := map[string]string{"interface": "s1", "result": "relayed"}
		if v, ok := metric(text, "ellamocn_initial_ue_messages_total", relayed); !ok || v < float64(2*len(labs)) {
			return fmt.Errorf("relayed INITIAL UE MESSAGEs = %v", v)
		}

		if v, ok := metric(text, "ellamocn_paging_messages_total", relayed); !ok || v < 1 {
			return fmt.Errorf("relayed PAGING messages = %v", v)
		}

		for _, l := range labs {
			ues := map[string]string{"interface": "s1", "operator": l.operator}
			if v, ok := metric(text, "ellamocn_ue_connections", ues); !ok || v != 0 {
				return fmt.Errorf("ellamocn_ue_connections%v = %v, %v", ues, v, ok)
			}
		}

		return nil
	})
}

func ueLifecycle(ctx context.Context, t *testing.T, c *client, l lab) {
	startServices(ctx, t, l.srsue)

	eventually(ctx, t, l.srsue+" attached with an IP", 180*time.Second,
		logContains(ctx, "Network attach successful. IP: "+l.ueNet, "logs", "--no-color", l.srsue))
	eventually(ctx, t, l.core+" MME attach complete", 30*time.Second, l.coreLog.logged(ctx, 0, l.coreLog.attached, l.imsi))
	eventually(ctx, t, l.enb+" Initial Context Setup complete", 30*time.Second,
		logContains(ctx, "Tx S1AP SDU, InitialContextSetupResponse", "logs", "--no-color", l.enb))
	eventually(ctx, t, "Ella MOCN relayed the Initial Context Setup outcome from "+l.radio, 10*time.Second,
		relayedToCore(ctx, "relayed S1AP message to MME", l.radio, "InitialContextSetup (9)"))
	eventually(ctx, t, l.operator+" user plane up", 30*time.Second, func() error { return ping(ctx, l) })
	eventually(ctx, t, l.operator+" user traffic through Ella MOCN", 10*time.Second, aggregated(ctx, c, l.operator, l.radio))

	traffic := trafficPath{operator: l.operator, plmn: l.plmn, radio: l.radio, ue: l.srsue, dn: l.dn}
	burst := traffic.send(ctx, t, c)

	connected := l.coreLog.mark(ctx, t)

	eventually(ctx, t, l.operator+" UE connection in /api/v1/ue-connections", 10*time.Second, func() error {
		items, err := operatorUEs(ctx, c, l)
		if err != nil {
			return err
		}

		if len(items) != 1 {
			return fmt.Errorf("want 1 UE connection, got %+v", items)
		}

		u := items[0]
		if u.PLMN != l.plmn || u.Radio.Ref != l.radio || len(u.MME.TNLAddresses) != 1 || u.MME.TNLAddresses[0] != l.mme ||
			u.MME.MMEUES1APID == nil || u.TAI == nil || u.TAI.TAC != "000001" {
			return fmt.Errorf("UE connection = %+v", u)
		}

		var r radio
		if _, err := c.do(ctx, http.MethodGet, "/api/v1/radios/"+l.radio, nil, &r); err != nil {
			return err
		}

		if r.UEConnections != 1 {
			return fmt.Errorf("radio ue_connections = %d, want 1", r.UEConnections)
		}

		return nil
	})

	eventually(ctx, t, l.operator+" UE context released on inactivity", 120*time.Second, func() error {
		items, err := operatorUEs(ctx, c, l)
		if err != nil {
			return err
		}

		if len(items) != 0 {
			return fmt.Errorf("%d UE connections left", len(items))
		}

		return l.coreLog.logged(ctx, connected, l.coreLog.idle, l.imsi)()
	})

	idle := l.coreLog.mark(ctx, t)

	if l.pagedUE {
		addr, err := ueAddress(ctx, l)
		if err != nil {
			t.Fatal(err)
		}

		if _, err := compose(ctx, "exec", "-T", l.dnHost, "ping", "-c", "1", "-w", "15", addr); err != nil {
			t.Fatalf("downlink ping to the idle UE: %v", err)
		}
	} else if err := ping(ctx, l); err != nil {
		t.Fatalf("ping after release: %v", err)
	}

	eventually(ctx, t, l.core+" MME service request", 30*time.Second, l.coreLog.logged(ctx, idle, l.coreLog.serviceRequest, l.imsi))

	if items, err := operatorUEs(ctx, c, l); err != nil || len(items) != 1 {
		t.Fatalf("UE connections after service request = %+v, %v", items, err)
	}

	attached := l.coreLog.mark(ctx, t)

	if _, err := compose(ctx, "exec", "-T", l.srsue, "pkill", "-INT", "srsue"); err != nil {
		t.Fatal(err)
	}

	eventually(ctx, t, l.core+" MME detach", 30*time.Second, l.coreLog.logged(ctx, attached, l.coreLog.detached, l.imsi))

	eventually(ctx, t, l.operator+" UE context released after detach", 30*time.Second, func() error {
		items, err := operatorUEs(ctx, c, l)
		if err != nil {
			return err
		}

		if len(items) != 0 {
			return fmt.Errorf("%d UE connections left", len(items))
		}

		return nil
	})

	traffic.verify(ctx, t, c, burst)
}

func aggregated(ctx context.Context, c *client, operatorName, radioRef string) func() error {
	return func() error {
		text, err := metricsText(ctx, c)
		if err != nil {
			return err
		}

		for _, name := range []string{"ellamocn_user_plane_enabled", "ellamocn_user_plane_datapath_loaded"} {
			if v, ok := metric(text, name, nil); !ok || v != 1 {
				return fmt.Errorf("%s = %v, %v", name, v, ok)
			}
		}

		ready := map[string]string{"operator": operatorName, "state": "ready"}
		if v, ok := metric(text, "ellamocn_user_plane_state", ready); !ok || v != 1 {
			return fmt.Errorf("ellamocn_user_plane_state%v = %v, %v", ready, v, ok)
		}

		for _, side := range []string{"radio", "core"} {
			labels := map[string]string{"operator": operatorName, "side": side}
			if v, ok := metric(text, "ellamocn_user_plane_peer_up", labels); !ok || v != 1 {
				return fmt.Errorf("ellamocn_user_plane_peer_up%v = %v, %v", labels, v, ok)
			}
		}

		for _, dir := range []string{"uplink", "downlink"} {
			labels := map[string]string{"operator": operatorName, "radio": radioRef, "direction": dir}
			for _, name := range []string{"ellamocn_user_plane_packets_total", "ellamocn_user_plane_bytes_total"} {
				if v, ok := metric(text, name, labels); !ok || v < 1 {
					return fmt.Errorf("%s%v = %v, %v", name, labels, v, ok)
				}
			}

			op := map[string]string{"operator": operatorName, "direction": dir}
			if v, ok := metric(text, "ellamocn_user_plane_tunnel_setups_total", op); !ok || v < 1 {
				return fmt.Errorf("ellamocn_user_plane_tunnel_setups_total%v = %v, %v", op, v, ok)
			}

			if v, ok := metric(text, "ellamocn_user_plane_slow_path_relayed_total", op); !ok || v != 0 {
				return fmt.Errorf("ellamocn_user_plane_slow_path_relayed_total%v = %v, %v, want the fast path only", op, v, ok)
			}
		}

		return nil
	}
}

const (
	trafficPings      = 50
	trafficPingSize   = 1000
	trafficPacketSize = trafficPingSize + 28
)

type trafficPath struct {
	operator string
	plmn     plmn
	radio    string
	ue       string
	dn       string
}

type trafficRow struct {
	Operator *struct {
		Name    string `json:"name"`
		Deleted bool   `json:"deleted"`
	} `json:"operator"`
	PLMN            *plmn `json:"plmn"`
	UplinkBytes     int64 `json:"uplink_bytes"`
	DownlinkBytes   int64 `json:"downlink_bytes"`
	UplinkPackets   int64 `json:"uplink_packets"`
	DownlinkPackets int64 `json:"downlink_packets"`
}

type trafficBurst struct {
	baseline trafficRow
	received int64
}

func (p trafficPath) history(ctx context.Context, c *client) ([]trafficRow, error) {
	var got struct {
		Rows []trafficRow `json:"rows"`
	}

	q := url.Values{"group_by": {"plmn"}, "operator": {p.operator}, "radio": {p.radio}}
	_, err := c.do(ctx, http.MethodGet, "/api/v1/traffic?"+q.Encode(), nil, &got)

	return got.Rows, err
}

func (p trafficPath) send(ctx context.Context, t *testing.T, c *client) trafficBurst {
	t.Helper()

	rows, err := p.history(ctx, c)
	if err != nil {
		t.Fatal(err)
	}

	var b trafficBurst

	for _, r := range rows {
		b.baseline.UplinkBytes += r.UplinkBytes
		b.baseline.DownlinkBytes += r.DownlinkBytes
		b.baseline.UplinkPackets += r.UplinkPackets
		b.baseline.DownlinkPackets += r.DownlinkPackets
	}

	out, err := compose(ctx, "exec", "-T", p.ue, "sh", "-c",
		fmt.Sprintf("ip route replace %[1]s dev tun_srsue && ping -q -c %[2]d -i 0.2 -s %[3]d -I tun_srsue %[1]s",
			p.dn, trafficPings, trafficPingSize))
	if err != nil {
		t.Fatalf("%s traffic burst: %v", p.operator, err)
	}

	for line := range strings.SplitSeq(out, "\n") {
		var sent int64
		if n, _ := fmt.Sscanf(line, "%d packets transmitted, %d received", &sent, &b.received); n == 2 {
			break
		}
	}

	if b.received == 0 {
		t.Fatalf("%s traffic burst got no replies: %s", p.operator, out)
	}

	return b
}

func (p trafficPath) recorded(ctx context.Context, c *client, b trafficBurst) func() error {
	return func() error {
		rows, err := p.history(ctx, c)
		if err != nil {
			return err
		}

		if len(rows) != 1 {
			return fmt.Errorf("want 1 traffic row, got %+v", rows)
		}

		r := rows[0]
		if r.Operator == nil || r.Operator.Name != p.operator || r.Operator.Deleted || r.PLMN == nil || *r.PLMN != p.plmn {
			return fmt.Errorf("traffic row = %+v", r)
		}

		for _, d := range []struct {
			dir            string
			bytes, packets int64
		}{
			{"uplink", r.UplinkBytes - b.baseline.UplinkBytes, r.UplinkPackets - b.baseline.UplinkPackets},
			{"downlink", r.DownlinkBytes - b.baseline.DownlinkBytes, r.DownlinkPackets - b.baseline.DownlinkPackets},
		} {
			if d.bytes < b.received*trafficPacketSize || d.packets < b.received {
				return fmt.Errorf("%s grew by %d bytes, %d packets, want at least %d replies of %d bytes",
					d.dir, d.bytes, d.packets, b.received, trafficPacketSize)
			}

			if d.bytes > 10*trafficPings*trafficPacketSize || d.packets > 10*trafficPings {
				return fmt.Errorf("%s grew by %d bytes, %d packets, more than 10 times the %d pings of %d bytes sent",
					d.dir, d.bytes, d.packets, trafficPings, trafficPacketSize)
			}
		}

		return nil
	}
}

func (p trafficPath) verify(ctx context.Context, t *testing.T, c *client, b trafficBurst) {
	t.Helper()

	eventually(ctx, t, p.operator+" traffic in /api/v1/traffic", 150*time.Second, p.recorded(ctx, c, b))

	if _, err := c.do(ctx, http.MethodDelete, "/api/v1/traffic", nil, nil); err != nil {
		t.Fatal(err)
	}

	rows, err := p.history(ctx, c)
	if err != nil {
		t.Fatal(err)
	}

	for _, r := range rows {
		if r.UplinkBytes >= b.received*trafficPacketSize || r.DownlinkBytes >= b.received*trafficPacketSize {
			t.Fatalf("traffic history after DELETE = %+v", rows)
		}
	}
}
