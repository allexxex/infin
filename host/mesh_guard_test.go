//go:build !infin_router

// SPDX-License-Identifier: GPL-3.0-or-later
package main

import (
	"crypto/rand"
	"encoding/json"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"infin.local/console/internal/meshwire"
)

func TestMeshGrantValidation(t *testing.T) {
	key, _ := protocolKey(t)
	_, peer := protocolKey(t)
	service := pairedDevice{Public: peer, IP: "10.247.84.2", Label: "test", Mode: "service", Target: "192.168.22.66:443", Transport: "tcp"}
	cfg := gatewayConfig{Bind: "192.168.22.15/24", Key: key, Network: "10.247.84.0/24", Port: 51820, Peers: []pairedDevice{service}}
	req := meshRequest{Revision: cfg.revision(), IDs: []string{service.id()}, Confirm: true}
	selected, err := selectedMesh(cfg, req, nil)
	if err != nil {
		t.Fatal(err)
	}
	if selected.Key == key || meshKey(key) != selected.Key || !validWireKey(selected.Key) {
		t.Fatal("bad key derivation")
	}
	plan, err := gatewayPlan(selected, nil)
	if err != nil {
		t.Fatal(err)
	}
	endpoint := arr(plan["endpoints"])[0].(result)
	if endpoint["udp_mapping"] != "address_and_port_dependent" || endpoint["udp_filtering"] != "address_and_port_dependent" {
		t.Fatal("UDP flow policy")
	}
	rule := arr(plan["route"].(result)["rules"])[0].(result)
	if !slices.Equal(rule["ip_cidr"].([]string), []string{"192.168.22.66/32"}) || !slices.Equal(rule["port"].([]int), []int{443}) || !slices.Equal(rule["network"].([]string), []string{"tcp"}) {
		t.Fatal("private service scope changed")
	}
	for _, mutate := range []func(*meshRequest){
		func(r *meshRequest) { r.IDs = nil }, func(r *meshRequest) { r.IDs = []string{"X"} },
		func(r *meshRequest) { r.IDs = append(r.IDs, r.IDs[0]) }, func(r *meshRequest) { r.Confirm = false },
		func(r *meshRequest) { r.Revision = "" }, func(r *meshRequest) { r.Revision = "outdated" },
	} {
		bad := req
		mutate(&bad)
		if _, e := selectedMesh(cfg, bad, nil); e == nil {
			t.Fatal("incomplete or stale authority")
		}
	}
	for _, mutate := range []func(*pairedDevice){
		func(d *pairedDevice) { d.Paused = true },
		func(d *pairedDevice) { d.Expires = time.Now().Add(-time.Minute).UnixMilli() },
		func(d *pairedDevice) { d.Target = "192.168.22.15:443" },
		func(d *pairedDevice) { d.Target = "127.0.0.1:443" },
		func(d *pairedDevice) { d.Target = "192.168.23.66:443" },
	} {
		d := service
		mutate(&d)
		cfg.Peers = []pairedDevice{d}
		req.Revision = cfg.revision()
		if _, err := selectedMesh(cfg, req, nil); err == nil {
			t.Fatal("unexpected authorization")
		}
	}
}

func TestMeshAPI(t *testing.T) {
	f := leaseFixture(t)
	s := newServer("127.0.0.1:39475", f.c)
	// Reuse protected pairings in a fresh controller, never copy a mutex.
	s.gateway.discover = f.g.discover
	s.gateway.network = f.g.network
	s.gateway.path = f.g.path
	t.Cleanup(s.gateway.stop)
	t.Cleanup(s.mesh.stop)
	gateway, err := s.gateway.handle(f.start, f.c)
	if err != nil {
		t.Fatal(err)
	}
	realCode, port, _ := newMeshRelayTest(t, 0, nil)
	var seed [64]byte
	rand.Read(seed[:])
	other, err := meshwire.NewCredentials(seed[:])
	if err != nil {
		t.Fatal(err)
	}
	mismatch, err := other.Invitation(netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(port)))
	if err != nil {
		t.Fatal(err)
	}
	req := meshRequest{Action: "start", Confirm: true, Code: mismatch, IDs: []string{f.one.id()}, Revision: gateway["revision"].(string), ExpectedPID: f.start.ExpectedPID}
	call := func(status int) map[string]any {
		b, _ := json.Marshal(req)
		res := s.expect(t, status, "POST", "/api/mesh", string(b))
		visible, _ := json.Marshal(res)
		if strings.Contains(string(visible), "infin1:") || strings.Contains(string(visible), f.g.config.Key) {
			t.Fatal("secret echoed")
		}
		return res
	}
	req.ExpectedPID++
	call(422)
	req.ExpectedPID--
	call(200)
	meshWait(t, func() bool { return !s.mesh.running() })
	meshWait(t, func() bool { return strings.Contains(s.mesh.snapshot()["state"].(string), "不匹配") })
	req.Code = realCode
	call(200)
	meshWait(t, func() bool { return s.mesh.snapshot()["connected"] == true })
	call(422)
	status := s.expect(t, 200, "GET", "/api/mesh", "")
	if len(arr(status["peers"])) != 1 || asMap(arr(status["peers"])[0])["ip"] != f.one.IP || status["localPublicKey"] != gatewayPublic(f.g.config.Key) {
		t.Fatal("bad client template")
	}
	req = meshRequest{Action: "stop"}
	call(200)
	if s.mesh.running() {
		t.Fatal("did not stop")
	}
	s.gateway.mu.Lock()
	active := s.gateway.live != nil && s.gateway.live.helper != nil
	s.gateway.mu.Unlock()
	if !active {
		t.Fatal("remote stopped LAN gateway")
	}
}
func TestMeshExpired(t *testing.T) {
	f := leaseFixture(t)
	f.g.config.Peers[0].Expires = time.Now().Add(3500 * time.Millisecond).UnixMilli()
	f.run(t, f.start)
	m := &meshController{}
	code, _, _ := newMeshRelayTest(t, 0, nil)
	startMesh(t, f, m, code, f.one.id())
	meshWait(t, func() bool { return !m.running() })
	if f.status(t)["active"] != true {
		t.Fatal("expiry of one remote peer stopped independent LAN grant")
	}
}
