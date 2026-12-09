package gtpu

import (
	"errors"
	"maps"
	"testing"
)

var errClosed = errors.New("closed")

func uplinkKey(plmn, radio string) UsageKey {
	return UsageKey{Operator: 7, PLMN: plmn, Radio: radio, Direction: "uplink"}
}

func wantUsage(t *testing.T, got, want map[UsageKey]Counters) {
	t.Helper()

	if !maps.Equal(got, want) {
		t.Fatalf("usage = %v, want %v", got, want)
	}
}

func TestDrainUsageReturnsTrafficSinceTheLastDrain(t *testing.T) {
	h := newHarness(t)
	tun := h.uplink(t)

	wantUsage(t, h.p.DrainUsage(), map[UsageKey]Counters{})

	h.dp.pathStats[tun.path] = Counters{Packets: 3, Bytes: 300}
	h.p.slowRelayed(tun.TEID, radio, true, 50)

	wantUsage(t, h.p.DrainUsage(), map[UsageKey]Counters{uplinkKey(testPLMN, "eNB:1"): {Packets: 4, Bytes: 350}})
	wantUsage(t, h.p.DrainUsage(), map[UsageKey]Counters{})

	h.dp.pathStats[tun.path] = Counters{Packets: 5, Bytes: 500}

	wantUsage(t, h.p.DrainUsage(), map[UsageKey]Counters{uplinkKey(testPLMN, "eNB:1"): {Packets: 2, Bytes: 200}})
}

func TestDrainUsageKeepsTheTrafficOfFreedPaths(t *testing.T) {
	h := newHarness(t)
	tun := h.uplink(t)

	h.dp.pathStats[tun.path] = Counters{Packets: 2, Bytes: 20}
	h.p.DrainUsage()

	h.dp.pathStats[tun.path] = Counters{Packets: 5, Bytes: 50}
	h.p.ForgetRadio("eNB:1")
	h.p.Close(tun.TEID)

	if len(h.p.paths) != 0 {
		t.Fatalf("paths = %v, want the radio's path freed", h.p.paths)
	}

	wantUsage(t, h.p.DrainUsage(), map[UsageKey]Counters{uplinkKey(testPLMN, "eNB:1"): {Packets: 3, Bytes: 30}})

	back, err := h.p.Open(h.path(t, 7), Core, TLA(sgw), 2)
	if err != nil || back.path != tun.path {
		t.Fatalf("open = %+v, %v, want the freed path %d", back, err, tun.path)
	}

	h.dp.pathStats[back.path] = Counters{Packets: 1, Bytes: 10}

	wantUsage(t, h.p.DrainUsage(), map[UsageKey]Counters{uplinkKey(testPLMN, "eNB:1"): {Packets: 1, Bytes: 10}})
}

func TestDrainUsageKeepsTheTrafficOfRecycledPaths(t *testing.T) {
	h := newHarness(t)
	tun := h.uplink(t)

	h.dp.pathStats[tun.path] = Counters{Packets: 4, Bytes: 40}
	h.p.Close(tun.TEID)

	h.p.nextPath = maxPaths
	h.clock.t = h.clock.t.Add(defaultQuarantine)

	other, _ := h.p.Path(7, testPLMN, "eNB:2")

	next, err := h.p.Open(other, Core, TLA(sgw), 1)
	if err != nil || next.path != tun.path {
		t.Fatalf("open = %+v, %v, want the recycled path %d", next, err, tun.path)
	}

	h.dp.pathStats[next.path] = Counters{Packets: 1, Bytes: 10}

	wantUsage(t, h.p.DrainUsage(), map[UsageKey]Counters{
		uplinkKey(testPLMN, "eNB:1"): {Packets: 4, Bytes: 40},
		uplinkKey(testPLMN, "eNB:2"): {Packets: 1, Bytes: 10},
	})
}

func TestDrainUsageKeepsTheTrafficOfARemovedOperator(t *testing.T) {
	h := newHarness(t)
	tun := h.uplink(t)

	h.dp.pathStats[tun.path] = Counters{Packets: 6, Bytes: 60}

	if err := h.p.SetOperators(nil); err != nil {
		t.Fatal(err)
	}

	wantUsage(t, h.p.DrainUsage(), map[UsageKey]Counters{uplinkKey(testPLMN, "eNB:1"): {Packets: 6, Bytes: 60}})
	wantUsage(t, h.p.DrainUsage(), map[UsageKey]Counters{})
}

func TestDrainUsageSeparatesPLMNs(t *testing.T) {
	h := newHarness(t)

	home, err := h.p.Open(h.path(t, 7), Core, TLA(sgw), 1)
	if err != nil {
		t.Fatal(err)
	}

	shared, _ := h.p.Path(7, "00102", "eNB:1")

	partner, err := h.p.Open(shared, Core, TLA(sgw), 2)
	if err != nil {
		t.Fatal(err)
	}

	if home.path == partner.path {
		t.Fatalf("both PLMNs share path %d", home.path)
	}

	h.dp.pathStats[home.path] = Counters{Packets: 1, Bytes: 10}
	h.dp.pathStats[partner.path] = Counters{Packets: 2, Bytes: 20}

	wantUsage(t, h.p.DrainUsage(), map[UsageKey]Counters{
		uplinkKey(testPLMN, "eNB:1"): {Packets: 1, Bytes: 10},
		uplinkKey("00102", "eNB:1"):  {Packets: 2, Bytes: 20},
	})

	wantSample(t, h.p, "ellamocn_user_plane_packets_total",
		map[string]string{"operator": "op", "radio": "eNB:1", "direction": "uplink"}, 3)
}

func TestForwardedTrafficIsCountedApart(t *testing.T) {
	h := newHarness(t)

	var s Session

	if _, err := h.p.Bind(&s, Binding{Path: h.path(t, 7), Bearer: 5, Slot: Slot{Kind: KindUL}}, Core, TLA(sgw), 1); err != nil {
		t.Fatal(err)
	}

	if _, err := h.p.Bind(&s, Binding{Path: h.path(t, 7), Bearer: 5, Slot: Slot{Kind: KindForwardDL}}, Core, TLA(sgw), 2); err != nil {
		t.Fatal(err)
	}

	bearer, _ := h.p.Get(s.Refs()[0].TEID)
	forwarding, _ := h.p.Get(s.Refs()[1].TEID)

	if bearer.path == forwarding.path {
		t.Fatalf("bearer and forwarding tunnels share path %d", bearer.path)
	}

	h.dp.pathStats[bearer.path] = Counters{Packets: 10, Bytes: 1000}
	h.dp.pathStats[forwarding.path] = Counters{Packets: 2, Bytes: 200}

	forwarded := uplinkKey(testPLMN, "eNB:1")
	forwarded.Forwarding = true

	wantUsage(t, h.p.DrainUsage(), map[UsageKey]Counters{
		uplinkKey(testPLMN, "eNB:1"): {Packets: 10, Bytes: 1000},
		forwarded:                    {Packets: 2, Bytes: 200},
	})

	wantSample(t, h.p, "ellamocn_user_plane_bytes_total",
		map[string]string{"operator": "op", "radio": "eNB:1", "direction": "uplink"}, 1000)
}

func TestAdoptedTunnelsDrainUnderTheNewRadioAndPLMN(t *testing.T) {
	h := newHarness(t)

	var source, target Session

	if _, err := h.p.Bind(&source, Binding{Path: h.path(t, 7), Bearer: 5, Slot: Slot{Kind: KindUL}}, Core, TLA(sgw), 1); err != nil {
		t.Fatal(err)
	}

	ul := source.Refs()[0].TEID
	old, _ := h.p.Get(ul)
	h.dp.pathStats[old.path] = Counters{Packets: 2, Bytes: 20}

	to, _ := h.p.Path(7, "00102", "eNB:2")
	h.p.Adopt(&source, &target, to, func(Ref) bool { return true })

	moved, _ := h.p.Get(ul)
	if moved.PLMN != "00102" || moved.Radio != "eNB:2" {
		t.Fatalf("adopted tunnel = %+v, want PLMN 00102 on eNB:2", moved)
	}

	h.dp.pathStats[moved.path] = Counters{Packets: 3, Bytes: 30}

	wantUsage(t, h.p.DrainUsage(), map[UsageKey]Counters{
		uplinkKey(testPLMN, "eNB:1"): {Packets: 2, Bytes: 20},
		uplinkKey("00102", "eNB:2"):  {Packets: 3, Bytes: 30},
	})
}

func TestClosingThePlaneSettlesTheLastTraffic(t *testing.T) {
	h := newHarness(t)
	tun := h.uplink(t)

	h.dp.pathStats[tun.path] = Counters{Packets: 1, Bytes: 10}
	h.p.DrainUsage()

	h.dp.pathStats[tun.path] = Counters{Packets: 4, Bytes: 40}
	h.p.close()
	h.p.dp = failingPaths{h.dp}

	wantUsage(t, h.p.DrainUsage(), map[UsageKey]Counters{uplinkKey(testPLMN, "eNB:1"): {Packets: 3, Bytes: 30}})
	wantUsage(t, h.p.DrainUsage(), map[UsageKey]Counters{})
}

type failingPaths struct {
	*fakeDatapath
}

func (failingPaths) paths(uint32) (map[uint32]Counters, error) { return nil, errClosed }

func (failingPaths) path(uint32) (Counters, error) { return Counters{}, errClosed }

func TestCountersDoNotDecreaseWhenAPathIsFreed(t *testing.T) {
	h := newHarness(t)

	var s Session

	if _, err := h.p.Bind(&s, Binding{Path: h.path(t, 7), Bearer: 5, Slot: Slot{Kind: KindForwardDL}}, Core, TLA(sgw), 1); err != nil {
		t.Fatal(err)
	}

	home, err := h.p.Open(h.path(t, 7), Core, TLA(sgw), 2)
	if err != nil {
		t.Fatal(err)
	}

	shared, _ := h.p.Path(7, "00102", "eNB:1")

	partner, err := h.p.Open(shared, Core, TLA(sgw), 3)
	if err != nil {
		t.Fatal(err)
	}

	forwarding, _ := h.p.Get(s.Refs()[0].TEID)
	h.dp.pathStats[forwarding.path] = Counters{Packets: 1, Bytes: 100}
	h.dp.pathStats[home.path] = Counters{Packets: 2, Bytes: 20}
	h.dp.pathStats[partner.path] = Counters{Packets: 3, Bytes: 30}

	h.p.Close(forwarding.TEID, home.TEID)
	h.p.ForgetRadio("eNB:1")

	if len(h.p.paths) != 1 {
		t.Fatalf("paths = %v, want only the live PLMN's path", h.p.paths)
	}

	radio := map[string]string{"operator": "op", "radio": "eNB:1", "direction": "uplink"}
	wantSample(t, h.p, "ellamocn_user_plane_bytes_total", radio, 50)

	h.p.Close(partner.TEID)

	wantAbsent(t, h.p, "ellamocn_user_plane_bytes_total", radio)

	if len(h.p.stats.folded) != 0 || len(h.p.stats.retired) != 0 {
		t.Fatalf("folded %v, retired %v, want nothing kept for a radio that left", h.p.stats.folded, h.p.stats.retired)
	}

	h.symmetric(t)
}

type failingPath struct {
	*fakeDatapath
}

func (failingPath) path(uint32) (Counters, error) { return Counters{}, errClosed }

func TestCountersDoNotDecreaseWhenAFreedPathCannotBeRead(t *testing.T) {
	h := newHarness(t)

	home, err := h.p.Open(h.path(t, 7), Core, TLA(sgw), 1)
	if err != nil {
		t.Fatal(err)
	}

	shared, _ := h.p.Path(7, "00102", "eNB:1")

	partner, err := h.p.Open(shared, Core, TLA(sgw), 2)
	if err != nil {
		t.Fatal(err)
	}

	h.dp.pathStats[home.path] = Counters{Packets: 2, Bytes: 20}
	h.dp.pathStats[partner.path] = Counters{Packets: 3, Bytes: 30}
	h.p.DrainUsage()

	h.p.dp = failingPath{h.dp}
	h.p.Close(home.TEID)
	h.p.ForgetRadio("eNB:1")

	if len(h.p.paths) != 1 {
		t.Fatalf("paths = %v, want only the live PLMN's path", h.p.paths)
	}

	radio := map[string]string{"operator": "op", "radio": "eNB:1", "direction": "uplink"}
	wantSample(t, h.p, "ellamocn_user_plane_bytes_total", radio, 50)
}
