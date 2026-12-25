package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
)

// Resolve on the running core, with its configured resolver and host overrides.
// Neither a failed lookup nor a denied family can fall back to a hostname
// CONNECT, which would delegate the family choice to the remote proxy.
type exitLookup func(context.Context, string, int) ([]netip.Addr, error)

func (t *target) lookupExit(ctx context.Context, host string, i int) ([]netip.Addr, error) {
	if t == nil || t.address == "" || t.secret == "" {
		return nil, errNoExit
	}
	payload, err := json.Marshal(map[string]string{"name": host, "type": [2]string{"A", "AAAA"}[i]})
	if err != nil {
		return nil, errNoExit
	}
	raw, err := t.call(ctx, http.MethodPost, "/infin/exit-lookup", payload)
	if err != nil || len(raw) > 1024 {
		return nil, errNoExit
	}
	var addresses []netip.Addr
	if json.Unmarshal(raw, &addresses) != nil || len(addresses) > 8 {
		return nil, errNoExit
	}
	return addresses, nil
}

// One destination per incoming SOCKS request. A race between several
// paths shares a lookup per family, never an approval for another path.
type exitDestination struct {
	want   exitFamilies
	port   uint16
	ip     netip.Addr
	name   string
	lookup exitLookup
	once   [2]sync.Once
	ips    [2][]netip.Addr
}

func makeExitDestination(host string, wire []byte, lookup exitLookup) *exitDestination {
	if len(wire) < 3 {
		return nil
	}
	d := &exitDestination{port: binary.BigEndian.Uint16(wire[len(wire)-2:]), want: exitFamilyFor(host), lookup: lookup}
	if d.port == 0 {
		return nil
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if ip.Zone() != "" {
			return nil
		}
		d.ip = ip.Unmap()
		return d
	}
	d.name = strings.TrimSuffix(host, ".")
	if wire[0] != 3 || explainSite(d.name) == "" || lookup == nil {
		return nil
	}
	return d
}
func (d *exitDestination) addresses(ctx context.Context, i int) []netip.Addr {
	if d.ip.IsValid() {
		if d.ip.Is4() != (i == 0) {
			return nil
		}
		return []netip.Addr{d.ip}
	}
	d.once[i].Do(func() {
		q, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		addrs, err := d.lookup(q, d.name, i)
		if err != nil || q.Err() != nil {
			return
		}
		for _, ip := range addrs {
			if !ip.IsValid() || ip.Is4In6() || ip.Is4() != (i == 0) || !publicIP(ip) {
				continue
			}
			d.ips[i] = append(d.ips[i], ip)
			if len(d.ips[i]) >= 4 {
				break
			}
		}
	})
	return d.ips[i]
}
func (d *exitDestination) dial(ctx context.Context, p *pool, g *exitGuard, node string, proof exitProof) (net.Conn, exitProof, error) {
	// A literal is immutable. For domains prefer A, trying AAAA only if
	// independently eligible and no application bytes have been sent.
	for i := range 2 {
		single := proof.one(i)
		if single.families&d.want == 0 || !g.valid(node, single) {
			continue
		}
		for index, ip := range d.addresses(ctx, i) {
			// Reserve time for the other approved family even if A has many records.
			if i == 0 && proof.families == exitBoth && index >= 2 {
				break
			}
			if ctx.Err() != nil || !g.valid(node, single) {
				break
			}
			atyp := byte(1)
			if ip.Is6() {
				atyp = 4
			}
			dst := append([]byte{atyp}, ip.AsSlice()...)
			dst = binary.BigEndian.AppendUint16(dst, d.port)
			// A bounded setup leaves time for other approved addresses.
			limit := 5 * time.Second
			if proof.families == exitBoth {
				limit = 2500 * time.Millisecond
			}
			attempt, cancel := context.WithTimeout(ctx, limit)
			conn, _, err := p.dialSingle(attempt, node, 1, dst)
			cancel()
			if err == nil && conn != nil && ctx.Err() == nil && g.valid(node, single) {
				return conn, single, nil
			}
			if conn != nil {
				conn.Close()
			}
		}
	}
	return nil, exitProof{}, errNoExit
}
