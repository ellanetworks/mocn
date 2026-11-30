package api

import (
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"

	"github.com/ellanetworks/mocn/internal/db"
)

const (
	maxAllowedRadioBody      = 64 << 10
	maxAllowedRadioPLMNs     = 12
	maxAllowedRadioTACs      = 256
	maxAllowedRadioAddresses = 16
	enbTACBits               = 16
	gnbTACBits               = 24
)

type AllowedRadio struct {
	Ref         string       `json:"ref"`
	AnyRadio    bool         `json:"any_radio"`
	Type        string       `json:"type,omitempty"`
	GlobalENBID *GlobalENBID `json:"global_enb_id,omitempty"`
	GlobalGNBID *GlobalGNBID `json:"global_gnb_id,omitempty"`
	Addresses   []string     `json:"addresses"`
	PLMNs       []PLMN       `json:"plmns"`
	TACs        []string     `json:"tacs"`
}

type CreateAllowedRadioParams struct {
	AnyRadio    bool         `json:"any_radio"`
	GlobalENBID *GlobalENBID `json:"global_enb_id,omitempty"`
	GlobalGNBID *GlobalGNBID `json:"global_gnb_id,omitempty"`
	Addresses   []string     `json:"addresses"`
	PLMNs       []PLMN       `json:"plmns"`
	TACs        []string     `json:"tacs"`
}

type UpdateAllowedRadioParams struct {
	Addresses []string `json:"addresses"`
	PLMNs     []PLMN   `json:"plmns"`
	TACs      []string `json:"tacs"`
}

func allowedRadioOf(p CreateAllowedRadioParams) (db.AllowedRadio, error) {
	var r db.AllowedRadio

	switch {
	case p.AnyRadio && p.GlobalENBID == nil && p.GlobalGNBID == nil:
		r.AnyRadio = true
	case p.AnyRadio:
	case p.GlobalENBID != nil && p.GlobalGNBID == nil:
		e, err := radioGlobalENBIDOf(*p.GlobalENBID)
		if err != nil {
			return db.AllowedRadio{}, err
		}

		r.GlobalENBID = &e
	case p.GlobalGNBID != nil && p.GlobalENBID == nil:
		g, err := radioGlobalGNBIDOf(*p.GlobalGNBID)
		if err != nil {
			return db.AllowedRadio{}, err
		}

		r.GlobalGNBID = &g
	}

	if !r.AnyRadio && r.GlobalENBID == nil && r.GlobalGNBID == nil {
		return db.AllowedRadio{}, errors.New("set exactly one of any_radio, global_enb_id and global_gnb_id")
	}

	return withAllowances(r, UpdateAllowedRadioParams{Addresses: p.Addresses, PLMNs: p.PLMNs, TACs: p.TACs})
}

func withAllowances(r db.AllowedRadio, p UpdateAllowedRadioParams) (db.AllowedRadio, error) {
	var err error

	if r.Addresses, err = allowedAddressesOf(p.Addresses); err != nil {
		return db.AllowedRadio{}, err
	}

	if r.PLMNs, err = allowedPLMNsOf(p.PLMNs); err != nil {
		return db.AllowedRadio{}, err
	}

	bits := gnbTACBits
	if r.GlobalENBID != nil {
		bits = enbTACBits
	}

	if r.TACs, err = allowedTACsOf(p.TACs, bits); err != nil {
		return db.AllowedRadio{}, err
	}

	return r, nil
}

// TS 36.413 clause 9.2.1.37
func radioGlobalENBIDOf(e GlobalENBID) (db.GlobalENBID, error) {
	plmn, err := plmnOf(e.PLMN, "global_enb_id.plmn")
	if err != nil {
		return db.GlobalENBID{}, err
	}

	bits, ok := db.ENBIDBits[e.Type]
	if !ok {
		return db.GlobalENBID{}, errors.New("global_enb_id.enb_id_type must be macro, home, short_macro or long_macro")
	}

	if e.ID < 0 || e.ID >= 1<<bits {
		return db.GlobalENBID{}, fmt.Errorf("global_enb_id.enb_id must be between 0 and %d for a %s eNB ID", int64(1)<<bits-1,
			e.Type)
	}

	return db.GlobalENBID{PLMN: plmn, Type: e.Type, ID: uint32(e.ID)}, nil
}

// TS 38.413 clause 9.3.1.6
func radioGlobalGNBIDOf(g GlobalGNBID) (db.GlobalGNBID, error) {
	plmn, err := plmnOf(g.PLMN, "global_gnb_id.plmn")
	if err != nil {
		return db.GlobalGNBID{}, err
	}

	if g.BitLength < minGNBIDBitLength || g.BitLength > maxGNBIDBitLength {
		return db.GlobalGNBID{}, fmt.Errorf("global_gnb_id.bit_length must be between %d and %d", minGNBIDBitLength,
			maxGNBIDBitLength)
	}

	if g.ID < 0 || g.ID >= int64(1)<<g.BitLength {
		return db.GlobalGNBID{}, fmt.Errorf("global_gnb_id.gnb_id must be between 0 and %d for a %d-bit gNB ID",
			int64(1)<<g.BitLength-1, g.BitLength)
	}

	return db.GlobalGNBID{PLMN: plmn, ID: uint32(g.ID), Length: g.BitLength}, nil
}

func allowedAddressesOf(in []string) ([]netip.Prefix, error) {
	if len(in) > maxAllowedRadioAddresses {
		return nil, fmt.Errorf("addresses: at most %d", maxAllowedRadioAddresses)
	}

	var out []netip.Prefix

	for _, s := range in {
		p, err := prefixOf(s)
		if err != nil {
			return nil, fmt.Errorf("addresses: %q is not an IP address or prefix", s)
		}

		if p != p.Masked() {
			return nil, fmt.Errorf("addresses: %s has host bits set; use %s", p, p.Masked())
		}

		for _, q := range out {
			if q.Overlaps(p) {
				return nil, fmt.Errorf("addresses: %s overlaps %s", addressString(p), addressString(q))
			}
		}

		out = append(out, p)
	}

	return out, nil
}

func prefixOf(s string) (netip.Prefix, error) {
	if strings.Contains(s, "/") {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			return netip.Prefix{}, err
		}

		if p.Addr().Is4In6() {
			if p.Bits() < 96 {
				return netip.Prefix{}, errors.New("invalid prefix")
			}

			return netip.PrefixFrom(p.Addr().Unmap(), p.Bits()-96), nil
		}

		return p, nil
	}

	a, err := netip.ParseAddr(s)
	if err != nil || a.Zone() != "" {
		return netip.Prefix{}, errors.New("invalid address")
	}

	a = a.Unmap()

	return netip.PrefixFrom(a, a.BitLen()), nil
}

func addressString(p netip.Prefix) string {
	if p.IsSingleIP() {
		return p.Addr().String()
	}

	return p.String()
}

func allowedPLMNsOf(in []PLMN) ([]db.PLMN, error) {
	if len(in) > maxAllowedRadioPLMNs {
		return nil, fmt.Errorf("plmns: at most %d", maxAllowedRadioPLMNs)
	}

	var out []db.PLMN

	for _, p := range in {
		plmn, err := plmnOf(p, "plmns")
		if err != nil {
			return nil, err
		}

		for _, q := range out {
			if q == plmn {
				return nil, fmt.Errorf("plmns: PLMN %s is listed twice", plmn)
			}
		}

		out = append(out, plmn)
	}

	return out, nil
}

// TS 36.413 clause 9.2.3.7
// TS 38.413 clause 9.3.3.10
func allowedTACsOf(in []string, bits int) ([]uint32, error) {
	if len(in) > maxAllowedRadioTACs {
		return nil, fmt.Errorf("tacs: at most %d", maxAllowedRadioTACs)
	}

	var out []uint32

	seen := map[uint32]bool{}

	for _, s := range in {
		n, err := strconv.ParseUint(s, 16, 32)
		if len(s) != 6 || err != nil {
			return nil, fmt.Errorf("tacs: %q must be 6 hexadecimal digits", s)
		}

		if n >= 1<<bits {
			return nil, fmt.Errorf("tacs: %s does not fit the %d-bit TAC of this radio", s, bits)
		}

		tac := uint32(n)
		if seen[tac] {
			return nil, fmt.Errorf("tacs: TAC %s is listed twice", tacString(tac))
		}

		seen[tac] = true
		out = append(out, tac)
	}

	return out, nil
}

func allowedRadioResponse(r db.AllowedRadio) AllowedRadio {
	resp := AllowedRadio{
		Ref: r.Ref(), AnyRadio: r.AnyRadio, Addresses: make([]string, 0, len(r.Addresses)), PLMNs: plmnsOfDB(r.PLMNs),
		TACs: make([]string, 0, len(r.TACs)),
	}

	if e := r.GlobalENBID; e != nil {
		resp.Type, resp.GlobalENBID = ranNodeTypeENB, globalENBIDOfDB(*e)
	}

	if g := r.GlobalGNBID; g != nil {
		resp.Type, resp.GlobalGNBID = ranNodeTypeGNB, globalGNBIDOfDB(*g)
	}

	for _, p := range r.Addresses {
		resp.Addresses = append(resp.Addresses, addressString(p))
	}

	for _, tac := range r.TACs {
		resp.TACs = append(resp.TACs, tacString(tac))
	}

	return resp
}
