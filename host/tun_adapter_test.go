//go:build !infin_router

package main

import (
	"context"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestMacTunServiceState(t *testing.T) {
	c := &console{}
	if c.macTunMode.Load() != macTunNotInstalled {
		t.Fatal("temporary authorization must require explicit selection")
	}
	for _, scenario := range []struct {
		cmd  string
		mode uint32
	}{
		{"mac-tun-pending", macTunPending},
		{"mac-tun-service", macTunRegistered},
		{"mac-tun-temporary invalid", macTunRegistered},
		{"mac-tun-needs-install", macTunNotInstalled},
		{"mac-tun-pending", macTunPending},
		{"mac-tun-temporary", macTunTemporary},
	} {
		desktopPipe(strings.NewReader(scenario.cmd+"\n"), io.Discard, c, "", func() {})
		if c.macTunMode.Load() != scenario.mode || c.current() != nil {
			t.Fatal("registration must not launch a core", scenario.cmd)
		}
	}
}

// Use a plain pipe, never a real TUN device or an elevated process.
func TestAdapterDescriptorScope(t *testing.T) {
	rd, wr, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer wr.Close()
	lease, peer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	plan := &target{tun: true, tunAdapter: rd, tunDNSLease: lease}
	defer func() {
		if _, err := lease.Stat(); err == nil {
			t.Fatal("DNS lease leaked after target disposal")
		}
	}()
	defer plan.dispose()
	check := plan.command(context.Background(), "unused", "check")
	if len(check.ExtraFiles) != 0 || slices.Contains(check.Env, "INFIN_MAC_UTUN=3") {
		t.Fatal("validation inherited device")
	}
	run := plan.command(context.Background(), "unused", "run")
	if len(run.ExtraFiles) != 1 || run.ExtraFiles[0] != rd || !slices.Contains(run.Env, "INFIN_MAC_UTUN=3") {
		t.Fatal("missing inherited adapter")
	}
	plan.dispose()
	if _, err = rd.Stat(); err == nil {
		t.Fatal("device still open")
	}
}
