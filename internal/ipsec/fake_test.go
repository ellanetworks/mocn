package ipsec

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/strongswan/govici/vici"
)

type fakeSA struct {
	ikeID    int
	remote   string
	remoteID string
	state    string
	children map[string]bool
}

type fakeCharon struct {
	mu        sync.Mutex
	conns     map[string]*vici.Message
	sas       map[string]*fakeSA
	keys      map[string]bool
	shared    map[string]*vici.Message
	peerCerts [][]byte
	keyID     string
	calls     []string
	succeeds  func(remote string) (bool, []string)
	events    chan vici.Event
	closed    bool
}

func newFakeCharon() *fakeCharon {
	return &fakeCharon{
		conns: map[string]*vici.Message{}, sas: map[string]*fakeSA{}, keys: map[string]bool{},
		shared: map[string]*vici.Message{}, events: make(chan vici.Event, 16),
		succeeds: func(string) (bool, []string) { return true, nil },
	}
}

type fakeClient struct {
	f    *fakeCharon
	main bool
}

func (f *fakeCharon) client(main bool) func(context.Context) (client, error) {
	return func(context.Context) (client, error) { return &fakeClient{f: f, main: main}, nil }
}

func (c *fakeClient) Events() <-chan vici.Event { return c.f.events }

func (c *fakeClient) Close() error {
	c.f.mu.Lock()
	defer c.f.mu.Unlock()

	if c.main && !c.f.closed {
		c.f.closed = true
		close(c.f.events)
	}

	return nil
}

func reply(kv ...any) *vici.Message { return msg(kv...) }

func failed(text string) *vici.Message { return reply("success", "no", "errmsg", text) }

func (f *fakeCharon) record(cmd string, in *vici.Message) {
	var b strings.Builder

	b.WriteString(cmd)

	if in != nil {
		for _, k := range in.Keys() {
			if v, ok := in.Get(k).(string); ok && k != "data" {
				fmt.Fprintf(&b, " %s=%s", k, v)
			} else if k != "data" {
				fmt.Fprintf(&b, " %s", k)
			}
		}
	}

	f.calls = append(f.calls, b.String())
}

func (f *fakeCharon) takeCalls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	calls := f.calls
	f.calls = nil

	return calls
}

func (c *fakeClient) Call(_ context.Context, cmd string, in *vici.Message) (*vici.Message, error) {
	f := c.f

	f.mu.Lock()
	defer f.mu.Unlock()

	f.record(cmd, in)

	switch cmd {
	case "get-conns":
		names := make([]string, 0, len(f.conns))
		for n := range f.conns {
			names = append(names, n)
		}

		slices.Sort(names)

		return reply("conns", names), nil
	case "load-conn":
		for _, k := range in.Keys() {
			f.conns[k], _ = in.Get(k).(*vici.Message)
		}

		return reply("success", "yes"), nil
	case "unload-conn":
		delete(f.conns, in.Get("name").(string))
		return reply("success", "yes"), nil
	case "get-shared":
		ids := make([]string, 0, len(f.shared))
		for id := range f.shared {
			ids = append(ids, id)
		}

		return reply("keys", ids), nil
	case "load-shared":
		f.shared[in.Get("id").(string)] = in
		return reply("success", "yes"), nil
	case "unload-shared":
		delete(f.shared, in.Get("id").(string))
		return reply("success", "yes"), nil
	case "get-keys":
		ids := make([]string, 0, len(f.keys))
		for id := range f.keys {
			ids = append(ids, id)
		}

		return reply("keys", ids), nil
	case "load-key":
		f.keys[f.keyID] = true
		return reply("success", "yes", "id", f.keyID), nil
	case "unload-key":
		delete(f.keys, in.Get("id").(string))
		return reply("success", "yes"), nil
	case "terminate":
		ike := in.Get("ike").(string)
		if _, ok := f.sas[ike]; !ok {
			return failed("no matching SAs to terminate found"), nil
		}

		delete(f.sas, ike)

		return reply("success", "yes"), nil
	case "rekey":
		if sa, ok := f.sas[in.Get("ike").(string)]; ok && in.Get("reauth") == "yes" {
			sa.ikeID++
		}

		return reply("success", "yes"), nil
	}

	return nil, fmt.Errorf("unexpected command %s", cmd)
}

func (c *fakeClient) Stream(_ context.Context, cmd, _ string, in *vici.Message) ([]*vici.Message, error) {
	f := c.f

	f.mu.Lock()
	defer f.mu.Unlock()

	f.record(cmd, in)

	switch cmd {
	case "list-sas":
		var out []*vici.Message

		for name, sa := range f.sas {
			children := vici.NewMessage()
			for child := range sa.children {
				_ = children.Set(child+"-1", reply("name", child, "state", "INSTALLED"))
			}

			_ = children.Set("x", reply("name", "x", "state", "REKEYED"))

			state := sa.state
			if state == "" {
				state = "ESTABLISHED"
			}

			out = append(out, reply(name, reply("uniqueid", strconv.Itoa(sa.ikeID), "state", state, "remote-host", sa.remote,
				"remote-id", sa.remoteID, "child-sas", children)))
		}

		return out, nil
	case "list-certs":
		var out []*vici.Message
		for _, der := range f.peerCerts {
			out = append(out, reply("type", "X509", "data", string(der)))
		}

		return out, nil
	case "initiate":
		ike, child := in.Get("ike").(string), in.Get("child").(string)

		if sa, ok := f.sas[ike]; ok {
			sa.children[child] = true
			return nil, nil
		}

		conn := f.conns[ike]
		if conn == nil {
			return nil, errors.New("command failed: CHILD_SA config '" + child + "' not found")
		}

		remote := conn.Get("remote_addrs").([]string)[0]
		ok, logs := f.succeeds(remote)

		var out []*vici.Message
		for _, l := range logs {
			out = append(out, reply("level", "1", "msg", l))
		}

		if !ok {
			return out, fmt.Errorf("command failed: establishing CHILD_SA '%s' failed", child)
		}

		id, _ := conn.Get("remote").(*vici.Message).Get("id").(string)
		f.sas[ike] = &fakeSA{remote: remote, remoteID: id, children: map[string]bool{child: true}}

		return out, nil
	}

	return nil, fmt.Errorf("unexpected streamed command %s", cmd)
}

type fakeLinks struct {
	mu     sync.Mutex
	links  map[string]link
	pruned []map[string]bool
	err    error
}

func (l *fakeLinks) Ensure(want link) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.err != nil {
		return l.err
	}

	if l.links == nil {
		l.links = map[string]link{}
	}

	l.links[want.Name] = want

	return nil
}

func (l *fakeLinks) Prune(keep map[string]bool) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.pruned = append(l.pruned, keep)

	for name := range l.links {
		if !keep[name] {
			delete(l.links, name)
		}
	}

	return nil
}

type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.now
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.now = c.now.Add(d)
}

func resolver(m map[string][]string) func(context.Context, string) ([]netip.Addr, error) {
	return func(_ context.Context, host string) ([]netip.Addr, error) {
		addrs, ok := m[host]
		if !ok {
			return nil, errors.New("no such host")
		}

		out := make([]netip.Addr, 0, len(addrs))
		for _, a := range addrs {
			out = append(out, netip.MustParseAddr(a))
		}

		return out, nil
	}
}
