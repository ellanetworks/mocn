package ipsec

import (
	"context"
	"net"

	"github.com/strongswan/govici/vici"
)

type client interface {
	Call(ctx context.Context, cmd string, in *vici.Message) (*vici.Message, error)
	Stream(ctx context.Context, cmd, event string, in *vici.Message) ([]*vici.Message, error)
	Events() <-chan vici.Event
	Close() error
}

type session struct {
	s      *vici.Session
	events chan vici.Event
}

const eventBuffer = 1024

func dialSocket(path string, subscribe bool) func(ctx context.Context) (client, error) {
	return func(ctx context.Context) (client, error) {
		s, err := vici.NewSession(vici.WithSocketPath(path), vici.WithDialContext(
			func(dctx context.Context, network, addr string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, network, addr)
			}))
		if err != nil {
			return nil, err
		}

		c := &session{s: s}

		if subscribe {
			c.events = make(chan vici.Event, eventBuffer)
			s.NotifyEvents(c.events)

			if err := s.Subscribe(subscribedEvents...); err != nil {
				_ = s.Close()
				return nil, err
			}
		}

		return c, nil
	}
}

func (c *session) Call(ctx context.Context, cmd string, in *vici.Message) (*vici.Message, error) {
	return c.s.Call(ctx, cmd, in)
}

func (c *session) Stream(ctx context.Context, cmd, event string, in *vici.Message) ([]*vici.Message, error) {
	var out []*vici.Message

	for m, err := range c.s.CallStreaming(ctx, cmd, event, in) {
		if err != nil {
			return out, err
		}

		out = append(out, m)
	}

	return out, nil
}

func (c *session) Events() <-chan vici.Event { return c.events }

func (c *session) Close() error { return c.s.Close() }
