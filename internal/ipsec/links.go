package ipsec

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strings"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"
)

const (
	routeProtocol = 77
	defaultMTU    = 1400
	outerOverhead = 120
	minMTU        = 1280
)

type route struct {
	Dst netip.Prefix
	Src netip.Addr
}

type link struct {
	Name   string
	IfID   uint32
	Via    netip.Addr
	Addrs  []netip.Addr
	Routes []route
}

type links interface {
	Ensure(l link) error
	Prune(keep map[string]bool) error
}

type netlinkLinks struct{}

func (netlinkLinks) Ensure(want link) error {
	l, err := netlink.LinkByName(want.Name)

	var notFound netlink.LinkNotFoundError

	switch {
	case errors.As(err, &notFound):
		l = nil
	case err != nil:
		return fmt.Errorf("find %s: %w", want.Name, err)
	}

	if x, ok := l.(*netlink.Xfrmi); l != nil && (!ok || x.Ifid != want.IfID) {
		if err := netlink.LinkDel(l); err != nil {
			return fmt.Errorf("replace %s: %w", want.Name, err)
		}

		l = nil
	}

	mtu := outerMTU(want.Via)

	if l != nil && !want.Via.IsValid() {
		mtu = l.Attrs().MTU
	}

	if l == nil {
		if err := netlink.LinkAdd(&netlink.Xfrmi{LinkAttrs: netlink.LinkAttrs{Name: want.Name, MTU: mtu}, Ifid: want.IfID}); err != nil {
			if errors.Is(err, unix.EEXIST) {
				return fmt.Errorf("create %s: another xfrm interface already has if_id %#x", want.Name, want.IfID)
			}

			return fmt.Errorf("create %s: %w", want.Name, err)
		}

		if l, err = netlink.LinkByName(want.Name); err != nil {
			return fmt.Errorf("find %s: %w", want.Name, err)
		}
	}

	if l.Attrs().MTU != mtu {
		if err := netlink.LinkSetMTU(l, mtu); err != nil {
			return fmt.Errorf("set the MTU of %s: %w", want.Name, err)
		}
	}

	if err := netlink.LinkSetUp(l); err != nil {
		return fmt.Errorf("bring %s up: %w", want.Name, err)
	}

	if err := ensureAddrs(l, want.Addrs); err != nil {
		return fmt.Errorf("set the addresses of %s: %w", want.Name, err)
	}

	if err := ensureRoutes(l, want.Routes); err != nil {
		return fmt.Errorf("set the routes of %s: %w", want.Name, err)
	}

	return nil
}

func outerMTU(via netip.Addr) int {
	if !via.IsValid() {
		return defaultMTU
	}

	routes, err := netlink.RouteGet(net.IP(via.AsSlice()))
	if err != nil || len(routes) == 0 {
		return defaultMTU
	}

	l, err := netlink.LinkByIndex(routes[0].LinkIndex)
	if err != nil {
		return defaultMTU
	}

	return max(l.Attrs().MTU-outerOverhead, minMTU)
}

func ensureAddrs(l netlink.Link, want []netip.Addr) error {
	have, err := netlink.AddrList(l, netlink.FAMILY_ALL)
	if err != nil {
		return err
	}

	wanted := map[netip.Addr]bool{}
	for _, a := range want {
		wanted[a] = true
	}

	for _, h := range have {
		a, ok := netip.AddrFromSlice(h.IP)
		if !ok {
			continue
		}

		a = a.Unmap()
		if a.IsLinkLocalUnicast() {
			continue
		}

		if wanted[a] {
			delete(wanted, a)
			continue
		}

		if err := netlink.AddrDel(l, &h); err != nil {
			return err
		}
	}

	for _, a := range want {
		if !wanted[a] {
			continue
		}

		addr := &netlink.Addr{IPNet: &net.IPNet{IP: a.AsSlice(), Mask: net.CIDRMask(a.BitLen(), a.BitLen())}}
		if a.Is6() {
			addr.Flags = unix.IFA_F_NODAD
		}

		if err := netlink.AddrReplace(l, addr); err != nil {
			return err
		}
	}

	return nil
}

func ensureRoutes(l netlink.Link, want []route) error {
	have, err := netlink.RouteListFiltered(netlink.FAMILY_ALL, &netlink.Route{LinkIndex: l.Attrs().Index},
		netlink.RT_FILTER_OIF)
	if err != nil {
		return err
	}

	wanted := map[string]bool{}
	for _, r := range want {
		wanted[r.Dst.String()] = true
	}

	for _, h := range have {
		if h.Protocol != routeProtocol || h.Dst == nil {
			continue
		}

		if !wanted[h.Dst.String()] {
			if err := netlink.RouteDel(&h); err != nil {
				return err
			}
		}
	}

	for _, r := range want {
		if err := checkOwned(r.Dst); err != nil {
			return err
		}

		if err := netlink.RouteReplace(&netlink.Route{
			LinkIndex: l.Attrs().Index,
			Dst:       &net.IPNet{IP: r.Dst.Addr().AsSlice(), Mask: net.CIDRMask(r.Dst.Bits(), r.Dst.Addr().BitLen())},
			Src:       r.Src.AsSlice(),
			Protocol:  routeProtocol,
			Scope:     netlink.SCOPE_UNIVERSE,
		}); err != nil {
			return fmt.Errorf("%s: %w", r.Dst, err)
		}
	}

	return nil
}

func checkOwned(dst netip.Prefix) error {
	family := netlink.FAMILY_V4
	if dst.Addr().Is6() {
		family = netlink.FAMILY_V6
	}

	routes, err := netlink.RouteListFiltered(family, &netlink.Route{
		Dst:   &net.IPNet{IP: dst.Addr().AsSlice(), Mask: net.CIDRMask(dst.Bits(), dst.Addr().BitLen())},
		Table: unix.RT_TABLE_MAIN,
	}, netlink.RT_FILTER_DST|netlink.RT_FILTER_TABLE)
	if err != nil {
		return err
	}

	for _, r := range routes {
		if r.Protocol != routeProtocol {
			return fmt.Errorf("the host already has a route to %s that Ella MOCN does not manage", dst)
		}
	}

	return nil
}

func (netlinkLinks) Prune(keep map[string]bool) error {
	all, err := netlink.LinkList()
	if err != nil {
		return err
	}

	var errs []error

	for _, l := range all {
		name := l.Attrs().Name
		if !strings.HasPrefix(name, linkPrefix) || keep[name] {
			continue
		}

		if err := netlink.LinkDel(l); err != nil {
			errs = append(errs, fmt.Errorf("delete %s: %w", name, err))
		}
	}

	return errors.Join(errs...)
}
