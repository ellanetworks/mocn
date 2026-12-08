//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	emergencyURN       = "urn:service:sos"
	emergencySlice     = "emergency"
	emergencySD        = "102030"
	imsProfile         = "imsprofile"
	psapTrunk          = "ella-ims"
	psapAddress        = "10.90.0.51"
	imsAddress         = "10.90.0.50"
	pcscfAddress       = "10.90.3.5"
	coreDiameter       = "10.90.0.14"
	testerAddress      = "10.90.1.40"
	mocnN2Address      = "10.90.1.30:38412"
	testerKey          = "640f441067cd56f1474cbcacd7a0588f"
	testerOPc          = "cb698a2341629c3241ae01de9d89de4f"
	testerSQN          = "000000000022"
	rrcCauseEmergency  = "emergency"
	rrcCauseSignalling = "mo-Signalling"
)

type emergencyLab struct {
	name      string
	node      string
	scenario  string
	protocol  string
	causeIE   string
	iface     string
	radio     string
	coreRadio string
	imsi      string
	msisdn    string
}

var emergencyLabs = []emergencyLab{
	{
		name: "5G", node: "gnb1", scenario: "ims/5g_emergency_call", protocol: "NGAP", causeIE: "RRCEstablishmentCause", iface: "ng",
		radio: "gNB:001-01:000008@24", coreRadio: "gNB:001-01:000001@22", imsi: "001018400000030", msisdn: "+15558400030",
	},
	{
		name: "4G", node: "enb1", scenario: "ims/4g_emergency_call", protocol: "S1AP", causeIE: "RRC-Establishment-Cause", iface: "s1",
		radio: "eNB:001-01:MacroeNB-00008", coreRadio: "eNB:001-01:MacroeNB-00001", imsi: "001017400000040", msisdn: "+15557400040",
	},
}

type radioEvent struct {
	ID          int    `json:"id"`
	Protocol    string `json:"protocol"`
	MessageType string `json:"message_type"`
	Direction   string `json:"direction"`
	RadioRef    string `json:"radio_ref"`
}

type psapCall struct {
	ID         int64  `json:"id"`
	Trunk      string `json:"trunk"`
	Service    string `json:"service"`
	Number     string `json:"number"`
	State      string `json:"state"`
	AnsweredBy string `json:"answered_by"`
}

func TestEmergencyCall(t *testing.T) {
	ctx := t.Context()
	c := setUp(ctx, t)
	core := setUpEllaCore(ctx, t)

	if _, err := compose(ctx, "build", "core-tester"); err != nil {
		t.Fatal(err)
	}

	startServices(ctx, t, "ims", "ims-routes", "psap", "core-tester")

	setUpEmergencyCore(ctx, t, core)
	setUpIMS(ctx, t, core)

	psap := setUpPSAP(ctx, t)

	for _, l := range emergencyLabs {
		t.Run(l.name, func(t *testing.T) {
			emergencyCall(t.Context(), t, c, core, psap, l)
		})
	}
}

func adminLogin(ctx context.Context, t *testing.T, c *client, what string) {
	t.Helper()

	eventually(ctx, t, what+" API", 120*time.Second, func() error {
		var login struct {
			Token string `json:"token"`
		}

		creds := map[string]string{"email": adminEmail, "password": adminPass}

		status, err := c.do(ctx, http.MethodPost, "/api/v1/init", creds, &login)
		if status == http.StatusForbidden {
			_, err = c.do(ctx, http.MethodPost, "/api/v1/auth/login", creds, &login)
		}

		if err != nil {
			return err
		}

		if login.Token == "" {
			return errors.New("no token")
		}

		c.token = login.Token

		return nil
	})
}

func ensure(ctx context.Context, t *testing.T, c *client, get, post string, body any) {
	t.Helper()

	status, err := c.do(ctx, http.MethodGet, get, nil, nil)
	if err == nil {
		return
	}

	if status != http.StatusNotFound {
		t.Fatal(err)
	}

	if _, err := c.do(ctx, http.MethodPost, post, body, nil); err != nil {
		t.Fatal(err)
	}
}

func setUpEmergencyCore(ctx context.Context, t *testing.T, core *client) {
	t.Helper()

	ensure(ctx, t, core, "/api/v1/profiles/"+imsProfile, "/api/v1/profiles",
		map[string]string{"name": imsProfile, "ue_ambr_uplink": "100 Mbps", "ue_ambr_downlink": "100 Mbps"})
	ensure(ctx, t, core, "/api/v1/slices/"+emergencySlice, "/api/v1/slices",
		map[string]any{"name": emergencySlice, "sst": 1, "sd": emergencySD})

	for _, dn := range []map[string]any{
		{"name": "ims", "ipv4_pool": "10.60.0.0/16", "dns": "8.8.8.8", "mtu": 1500},
		{"name": "sos", "ipv4_pool": "10.63.0.0/24", "dns": "8.8.8.8", "mtu": 1500, "emergency": true},
	} {
		ensure(ctx, t, core, fmt.Sprintf("/api/v1/networking/data-networks/%s", dn["name"]), "/api/v1/networking/data-networks", dn)
	}

	for _, dn := range []string{"internet", "ims", "sos"} {
		ensure(ctx, t, core, "/api/v1/slices/"+emergencySlice+"/data-networks/"+dn, "/api/v1/slices/"+emergencySlice+"/data-networks",
			map[string]any{"data_network": dn, "nat": false})
	}

	for _, p := range []map[string]any{
		{"name": "imspolicy", "data_network_name": "ims", "var5qi": 5},
		{"name": "imsinternetpolicy", "data_network_name": "internet", "var5qi": 9},
	} {
		p["profile_name"] = imsProfile
		p["slice_name"] = emergencySlice
		p["session_ambr_uplink"] = "100 Mbps"
		p["session_ambr_downlink"] = "100 Mbps"
		p["arp"] = 15
		ensure(ctx, t, core, fmt.Sprintf("/api/v1/policies/%s", p["name"]), "/api/v1/policies", p)
	}

	for _, l := range emergencyLabs {
		ensure(ctx, t, core, "/api/v1/subscribers/"+l.imsi, "/api/v1/subscribers", map[string]string{
			"imsi": l.imsi, "key": testerKey, "opc": testerOPc, "sequenceNumber": testerSQN, "profile_name": imsProfile, "msisdn": l.msisdn,
		})
	}

	var settings map[string]any
	if _, err := core.do(ctx, http.MethodGet, "/api/v1/integrations/ims", nil, &settings); err != nil {
		t.Fatal(err)
	}

	settings["pcscfAddresses"] = []string{pcscfAddress}
	if _, err := core.do(ctx, http.MethodPut, "/api/v1/integrations/ims", settings, nil); err != nil {
		t.Fatalf("set the P-CSCF address of Ella Core: %v", err)
	}
}

type diameterStatus struct {
	Nodes []struct {
		OriginHost string `json:"originHost"`
		Local      bool   `json:"local"`
	} `json:"nodes"`
	Peers []struct {
		Direction string `json:"direction"`
		State     string `json:"state"`
		Role      string `json:"role"`
	} `json:"peers"`
}

func setUpIMS(ctx context.Context, t *testing.T, core *client) {
	t.Helper()

	ims := newClient("E2E_IMS_API", "http://127.0.0.1:5034")
	adminLogin(ctx, t, ims, "Ella IMS")

	var status diameterStatus
	if _, err := core.do(ctx, http.MethodGet, "/api/v1/integrations/diameter", nil, &status); err != nil {
		t.Fatal(err)
	}

	host := ""

	for _, n := range status.Nodes {
		if n.Local {
			host = n.OriginHost
		}
	}

	if host == "" {
		t.Fatalf("Ella Core has no local Diameter identity: %+v", status)
	}

	var peers struct {
		Items []map[string]any `json:"items"`
	}

	if _, err := ims.do(ctx, http.MethodGet, "/api/v1/diameter/peers", nil, &peers); err != nil {
		t.Fatal(err)
	}

	if len(peers.Items) == 0 {
		peer := map[string]any{
			"host": host, "address": coreDiameter, "port": 3868, "transport": "sctp", "applications": []string{"cx", "rx"},
		}
		if _, err := ims.do(ctx, http.MethodPost, "/api/v1/diameter/peers", peer, nil); err != nil {
			t.Fatalf("add Ella Core as the HSS and PCRF of Ella IMS: %v", err)
		}
	}

	if _, err := ims.do(ctx, http.MethodPut, "/api/v1/policy", map[string]string{"interface": "rx"}, nil); err != nil {
		t.Fatalf("set Ella Core as the PCRF of Ella IMS: %v", err)
	}

	eventually(ctx, t, "Diameter link from Ella IMS to Ella Core", 120*time.Second, func() error {
		var s diameterStatus
		if _, err := core.do(ctx, http.MethodGet, "/api/v1/integrations/diameter", nil, &s); err != nil {
			return err
		}

		for _, p := range s.Peers {
			if p.Direction == "inbound" && p.State == "open" {
				return nil
			}
		}

		return fmt.Errorf("peers = %+v", s.Peers)
	})

	var trunks struct {
		Items []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"items"`
	}

	if _, err := ims.do(ctx, http.MethodGet, "/api/v1/sip-trunks", nil, &trunks); err != nil {
		t.Fatal(err)
	}

	trunk := ""

	for _, tr := range trunks.Items {
		if tr.Name == "psap" {
			trunk = tr.ID
		}
	}

	if trunk == "" {
		var created struct {
			ID string `json:"id"`
		}

		body := map[string]any{
			"name": "psap", "addresses": []map[string]any{{"host": psapAddress, "port": 5060, "transport": "tcp"}},
			"domain": "psap.example.org", "trusted": true, "emergency": true, "keepalive_interval": 0,
		}
		if _, err := ims.do(ctx, http.MethodPost, "/api/v1/sip-trunks", body, &created); err != nil {
			t.Fatalf("add Ella PSAP as a SIP trunk of Ella IMS: %v", err)
		}

		route := map[string]any{"name": "Default", "trunks": []string{created.ID}}
		if _, err := ims.do(ctx, http.MethodPost, "/api/v1/emergency-routes", route, nil); err != nil {
			t.Fatalf("add the emergency route of Ella IMS: %v", err)
		}
	}

	var emergency map[string]any
	if _, err := ims.do(ctx, http.MethodGet, "/api/v1/emergency", nil, &emergency); err != nil {
		t.Fatal(err)
	}

	emergency["enabled"] = true
	emergency["provider"] = map[string]any{"name": "Ella Networks", "contact": "tel:+15550100", "languages": []string{"en"}}

	if _, err := ims.do(ctx, http.MethodPut, "/api/v1/emergency", emergency, nil); err != nil {
		t.Fatalf("enable emergency calls in Ella IMS: %v", err)
	}
}

func setUpPSAP(ctx context.Context, t *testing.T) *client {
	t.Helper()

	psap := newClient("E2E_PSAP_API", "http://127.0.0.1:5035")
	adminLogin(ctx, t, psap, "Ella PSAP")

	var trunks struct {
		Items []struct {
			Name string `json:"name"`
		} `json:"items"`
	}

	if _, err := psap.do(ctx, http.MethodGet, "/api/v1/sip-trunks", nil, &trunks); err != nil {
		t.Fatal(err)
	}

	if !slices.ContainsFunc(trunks.Items, func(tr struct {
		Name string `json:"name"`
	},
	) bool {
		return tr.Name == psapTrunk
	}) {
		trunk := map[string]any{"name": psapTrunk, "enabled": true, "inbound_cidrs": []string{imsAddress + "/32"}}
		if _, err := psap.do(ctx, http.MethodPost, "/api/v1/sip-trunks", trunk, nil); err != nil {
			t.Fatalf("add Ella IMS as a SIP trunk of Ella PSAP: %v", err)
		}
	}

	return psap
}

func lastPSAPCall(ctx context.Context, t *testing.T, psap *client) int64 {
	t.Helper()

	var calls struct {
		Items []psapCall `json:"items"`
	}

	if _, err := psap.do(ctx, http.MethodGet, "/api/v1/calls?order=desc&limit=1", nil, &calls); err != nil {
		t.Fatal(err)
	}

	if len(calls.Items) == 0 {
		return 0
	}

	return calls.Items[0].ID
}

func radioEvents(ctx context.Context, core *client, query string) ([]radioEvent, error) {
	var list struct {
		Items []radioEvent `json:"items"`
	}

	_, err := core.do(ctx, http.MethodGet, "/api/v1/ran/events?per_page=100"+query, nil, &list)

	return list.Items, err
}

func lastRadioEvent(ctx context.Context, t *testing.T, core *client) int {
	t.Helper()

	events, err := radioEvents(ctx, core, "")
	if err != nil {
		t.Fatal(err)
	}

	if len(events) == 0 {
		return 0
	}

	return events[0].ID
}

func decodedRadioEvent(ctx context.Context, core *client, id int) (any, error) {
	var event struct {
		Decoded any `json:"decoded"`
	}

	_, err := core.do(ctx, http.MethodGet, fmt.Sprintf("/api/v1/ran/events/%d", id), nil, &event)

	return event.Decoded, err
}

func ieValues(v any, id string) []any {
	var out []any

	switch v := v.(type) {
	case map[string]any:
		if label, ok := v["id"].(map[string]any); ok && label["label"] == id {
			out = append(out, v["value"])
		}

		for _, e := range v {
			out = append(out, ieValues(e, id)...)
		}
	case []any:
		for _, e := range v {
			out = append(out, ieValues(e, id)...)
		}
	}

	return out
}

func enumLabel(v any) string {
	if m, ok := v.(map[string]any); ok {
		if s, ok := m["label"].(string); ok {
			return s
		}
	}

	return ""
}

func runTester(ctx context.Context, t *testing.T, args ...string) error {
	t.Helper()

	cmd := exec.CommandContext(ctx, "docker", append([]string{"compose", "exec", "-T", "core-tester", "core-tester", "run"}, args...)...)

	var out bytes.Buffer

	cmd.Stdout = &out
	cmd.Stderr = &out

	err := cmd.Run()

	t.Logf("core-tester run %s:\n%s", strings.Join(args, " "), out.String())

	return err
}

func emergencyCall(ctx context.Context, t *testing.T, c, core, psap *client, l emergencyLab) {
	events := lastRadioEvent(ctx, t, core)
	call := lastPSAPCall(ctx, t, psap)
	mocnLog := logMark(ctx, t, "logs", "--no-color", "mocn")

	text, err := metricsText(ctx, c)
	if err != nil {
		t.Fatal(err)
	}

	relayedLabels := map[string]string{"interface": l.iface, "result": "relayed"}
	relayed, _ := metric(text, "ellamocn_initial_ue_messages_total", relayedLabels)

	if err := runTester(ctx, t, l.scenario,
		"--ella-core-n2-address", mocnN2Address,
		"--gnb", fmt.Sprintf("%s,n2=%s,n3=%s", l.node, testerAddress, testerAddress),
		"--ip-version", "ipv4",
		"--verbose",
		"--from-idle",
		"--psap-api", fmt.Sprintf("http://%s:5040", psapAddress),
		"--psap-email", adminEmail,
		"--psap-password", adminPass,
		"--psap-trunk", psapTrunk,
	); err != nil {
		t.Fatalf("%s: %v", l.scenario, err)
	}

	var calls struct {
		Items []psapCall `json:"items"`
	}

	if _, err := psap.do(ctx, http.MethodGet, fmt.Sprintf("/api/v1/calls?after=%d", call), nil, &calls); err != nil {
		t.Fatal(err)
	}

	if len(calls.Items) != 1 {
		t.Fatalf("PSAP calls = %+v, want one", calls.Items)
	}

	got := calls.Items[0]
	if got.Trunk != psapTrunk || got.Service != emergencyURN || got.Number != l.msisdn || got.State != "ended" || got.AnsweredBy == "" {
		t.Fatalf("PSAP call = %+v, want an answered and ended %s call from %s on the %s trunk", got, emergencyURN, l.msisdn, psapTrunk)
	}

	initial, err := radioEvents(ctx, core, "&protocol="+l.protocol+"&message_type=InitialUEMessage")
	if err != nil {
		t.Fatal(err)
	}

	var causes []string

	for _, e := range slices.Backward(initial) {
		if e.ID <= events {
			continue
		}

		if e.RadioRef != l.coreRadio || e.Direction != "inbound" {
			t.Errorf("INITIAL UE MESSAGE at Ella Core = %+v, want from Ella MOCN as %s", e, l.coreRadio)
		}

		decoded, err := decodedRadioEvent(ctx, core, e.ID)
		if err != nil {
			t.Fatal(err)
		}

		for _, v := range ieValues(decoded, l.causeIE) {
			causes = append(causes, enumLabel(v))
		}
	}

	if len(causes) < 2 || causes[0] != rrcCauseSignalling || causes[1] != rrcCauseEmergency {
		t.Fatalf("RRC Establishment Causes of the INITIAL UE MESSAGEs at Ella Core = %q, want %q then %q", causes, rrcCauseSignalling, rrcCauseEmergency)
	}

	text, err = metricsText(ctx, c)
	if err != nil {
		t.Fatal(err)
	}

	if v, _ := metric(text, "ellamocn_initial_ue_messages_total", relayedLabels); v-relayed < float64(len(causes)) {
		t.Fatalf("ellamocn_initial_ue_messages_total%v rose by %v, want %d", relayedLabels, v-relayed, len(causes))
	}

	eventually(ctx, t, "Ella MOCN relayed the INITIAL UE MESSAGEs of "+l.radio, 10*time.Second,
		logContainsAfter(ctx, `"msg":"INITIAL UE MESSAGE relayed","radio":"`+l.radio+`"`, mocnLog, "logs", "--no-color", "mocn"))

	qos := emergencyQoS(ctx, t, core, l, events)

	if !slices.ContainsFunc(qos, func(q qosFlow) bool { return q.qi == 5 }) {
		t.Fatalf("QoS set up through Ella MOCN = %+v, want the emergency session at 5QI/QCI 5", qos)
	}

	if !slices.Contains(qos, qosFlow{qi: 1, arp: 1}) {
		t.Fatalf("QoS set up through Ella MOCN = %+v, want the emergency voice at 5QI/QCI 1 and ARP 1", qos)
	}
}

type qosFlow struct {
	qi  float64
	arp float64
}

func qosFlows(v any) []qosFlow {
	var out []qosFlow

	switch v := v.(type) {
	case map[string]any:
		if qi, ok := v["five_qi"].(float64); ok {
			if arp, ok := v["pri_arp"].(float64); ok {
				out = append(out, qosFlow{qi: qi, arp: arp})
			}
		}

		if qi, ok := v["qci"].(float64); ok {
			if arp, ok := v["arp"].(map[string]any); ok {
				if level, ok := arp["priority_level"].(float64); ok {
					out = append(out, qosFlow{qi: qi, arp: level})
				}
			}
		}

		for _, e := range v {
			out = append(out, qosFlows(e)...)
		}
	case []any:
		for _, e := range v {
			out = append(out, qosFlows(e)...)
		}
	}

	return out
}

func emergencyQoS(ctx context.Context, t *testing.T, core *client, l emergencyLab, after int) []qosFlow {
	t.Helper()

	var out []qosFlow

	for page := 1; ; page++ {
		events, err := radioEvents(ctx, core, fmt.Sprintf("&page=%d&protocol=%s&direction=outbound", page, l.protocol))
		if err != nil {
			t.Fatal(err)
		}

		for _, e := range events {
			if e.ID <= after || e.RadioRef != l.coreRadio {
				continue
			}

			decoded, err := decodedRadioEvent(ctx, core, e.ID)
			if err != nil {
				t.Fatal(err)
			}

			out = append(out, qosFlows(decoded)...)
		}

		if len(events) == 0 || events[len(events)-1].ID <= after {
			return out
		}
	}
}
