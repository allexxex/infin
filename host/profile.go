//go:build !infin_router

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
)

func readProfile(file string, allowTun, system bool) (configRequest, error) {
	var input configRequest
	empty := configRequest{}
	errBad := errors.New("需要工作台导出的 infin 运行方案（最大 8 MiB）")
	f, err := os.Open(file)
	if err != nil {
		return empty, errors.New("运行方案不可读")
	}
	defer f.Close()
	body, err := io.ReadAll(io.LimitReader(f, 8<<20+1))
	if err != nil || len(body) > 8<<20 {
		return empty, errBad
	}
	d := json.NewDecoder(bytes.NewReader(body))
	d.UseNumber()
	d.DisallowUnknownFields()
	var doc struct {
		Format string
		Config map[string]any
		Plans  []GroupPlan
		Probe  bool
	}
	if d.Decode(&doc) != nil || d.Decode(new(any)) != io.EOF || doc.Format != "infin-runtime-v1" || doc.Config == nil {
		return empty, errBad
	}
	input.Config = doc.Config
	input.Plans = doc.Plans
	input.Probe = doc.Probe
	input.AllowTun = allowTun
	input.AllowSystemProxy = system
	return input, nil
}

// The private stdin pipe is held only by the tray process. EOF on a crash
// requests the same graceful shutdown as Ctrl+C. No URL tokens are passed in.
func desktopPipe(r io.Reader, w io.Writer, c *console, address string, stop context.CancelFunc) {
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		switch strings.TrimSpace(sc.Text()) {
		case "mac-tun-needs-install":
			c.macTunMode.Store(macTunNotInstalled)
		case "mac-tun-temporary":
			c.macTunMode.Store(macTunTemporary)
		case "mac-tun-pending":
			c.macTunMode.Store(macTunPending)
		case "mac-tun-service":
			c.macTunMode.Store(macTunRegistered)
		case "window":
			// Only the desktop process holds this private pipe. Never pass a
			// session URL through the command line, logs, or a browser launcher.
			if _, err := io.WriteString(w, "infin-window "+address+"\n"); err != nil {
				stop()
				return
			}
		case "stop":
			c.stop(false)
		case "exit":
			stop()
			return
		}
	}
	stop()
}
