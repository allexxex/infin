//go:build infin_router

// Privileged entry point for the OpenWrt renderer only.
// No HTTP management endpoint or code download. Only explicitly enabled
// runtime profiles may probe via the private outbound dispatcher.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

type result map[string]any

func validTag(tag string) bool { return tag != "" && !strings.ContainsAny(tag, "/\\\r\n") }
func runRouter() error {
	if len(os.Args) > 1 && os.Args[1] == "gateway" {
		return runRouterGatewayClient(os.Args[2:])
	}
	if len(os.Args) > 1 && os.Args[1] == "smart" {
		return runSmartClient(os.Args[2:])
	}
	if len(os.Args) != 4 || !(os.Args[1] == "check" || os.Args[1] == "run") || os.Args[2] != "-c" {
		return errors.New("infin-router-core check|run -c FILE")
	}
	file := os.Args[3]
	info, err := os.Lstat(file)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 4<<20 {
		return errors.New("invalid renderer input")
	}
	src, err := os.Open(file)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(io.LimitReader(src, 4<<20+1))
	dec.UseNumber()
	var cfg map[string]any
	if dec.Decode(&cfg) != nil || dec.Decode(new(any)) != io.EOF {
		src.Close()
		return errors.New("invalid JSON")
	}
	src.Close()
	plans, err := json.Marshal(cfg["infin_plans"])
	if err != nil {
		return badPlan
	}
	var groups []GroupPlan
	if json.Unmarshal(plans, &groups) != nil || len(groups) == 0 {
		return badPlan
	}
	delete(cfg, "infin_plans")
	probe := false
	if value, present := cfg["infin_probe"]; present {
		var valid bool
		probe, valid = value.(bool)
		if !valid {
			return badPlan
		}
		delete(cfg, "infin_probe")
	}
	if cfg["experimental"] != nil || cfg["services"] != nil || cfg["endpoints"] != nil || restricted(cfg) {
		return errors.New("unsupported renderer input")
	}
	for _, in := range arr(cfg["inbounds"]) {
		raw := asMap(in)
		if raw["type"] != "mixed" || raw["set_system_proxy"] == true {
			return errors.New("unexpected inbound")
		}
	}
	if len(arr(asMap(cfg["route"])["rule_set"])) > 0 {
		return errors.New("remote sets not supported on router")
	}
	gatewayPort := routerLoopbackPort(cfg)
	pool := newPool()
	defer pool.cancel()
	// Only a restricted plan needs DNS lookups. Do not accept controller
	// settings from the imported file. The permission-0600 runtime file is
	// transient and holds the random loopback credentials for this run.
	var deferRelease func() error
	for _, plan := range groups {
		if !plan.restricted() {
			continue
		}
		listener, err := planListener(cfg)
		if err != nil {
			return err
		}
		defer listener.Close()
		t := &target{address: listener.Addr().String(), secret: "infin-v1-" + randomToken()}
		pool.lookupExit = t.lookupExit
		cfg["experimental"] = map[string]any{"clash_api": map[string]any{"external_controller": t.address, "secret": t.secret}}
		// Keep the port reserved until all private relay sockets are allocated.
		deferRelease = listener.Close
		break
	}
	if err := pool.configure(cfg, groups); err != nil {
		return err
	}
	dir := filepath.Dir(file)
	temp, err := os.CreateTemp(dir, ".runtime-*.json")
	if err != nil {
		return errors.New("cannot create runtime configuration")
	}
	defer os.Remove(temp.Name())
	if err = json.NewEncoder(temp).Encode(cfg); err != nil {
		temp.Close()
		return err
	}
	if err = temp.Close(); err != nil {
		return err
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	cmd := exec.Command("/usr/bin/sing-box", os.Args[1], "-D", dir, "-c", temp.Name(), "--disable-color")
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
	if os.Args[1] == "run" {
		for _, e := range pool.engines {
			if e.plan.Type == "smart" {
				closeIPC, err := pool.startRouterSocket()
				if err != nil {
					return err
				}
				defer closeIPC()
				break
			}
		}
	}
	if deferRelease != nil {
		_ = deferRelease()
	}
	if err = cmd.Start(); err != nil {
		return errors.New("cannot launch /usr/bin/sing-box")
	}
	if os.Args[1] == "run" {
		closeGate, err := startRouterGateway(cmd, pool, gatewayPort)
		if err != nil {
			cmd.Process.Kill()
			cmd.Wait()
			return err
		}
		defer closeGate()
		pool.monitorNetwork()
		if !probe {
			pool.periodicProbes(pool.ctx, -1)
		}
	}
	if probe && os.Args[1] == "run" {
		pool.startNativeProbes()
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			return errors.New("sing-box failed; check generated settings")
		}
		return nil
	case <-ctx.Done():
		signalChild(cmd)
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			cmd.Process.Kill()
			<-done
		}
		return nil
	}
}
func main() {
	if err := runRouter(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
