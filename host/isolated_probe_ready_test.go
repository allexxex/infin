//go:build !infin_router

package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestProbeControllerPrivate(t *testing.T) {
	config := map[string]any{"outbounds": []any{probeFixtureNode("sample", 3001)}}
	p := newPool()
	defer p.cancel()
	if e := p.configure(config, nil); e != nil {
		t.Fatal(e)
	}
	previous := ""
	for range 2 {
		api, e := addProbeController(config)
		if e != nil {
			t.Fatal(e)
		}
		ip, port, e := net.SplitHostPort(api.address)
		options := asMap(asMap(config["experimental"])["clash_api"])
		if e != nil || ip != "127.0.0.1" || port == "" || port == "0" || api.address == p.dispatch || options["external_controller"] != api.address {
			t.Fatal("startup controller must use its own private port")
		}
		if len(api.secret) != 64 || api.secret == previous || api.secret == p.pass || strings.HasPrefix(api.secret, "infin-v1-") || options["secret"] != api.secret {
			t.Fatal("startup controller credential reuse or extra permissions")
		}
		if len(options) != 3 || options["access_control_allow_origin"] == nil {
			t.Fatal("unexpected startup controller options")
		}
		previous = api.secret
	}
}

func probeStatusFixture(t *testing.T, onRequest func(http.ResponseWriter, *http.Request)) *target {
	t.Helper()
	secret := randomToken()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.RequestURI != "/version" || r.Header.Get("Authorization") != "Bearer "+secret || r.ContentLength != 0 {
			t.Error("unexpected readiness request")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		onRequest(w, r)
	}))
	t.Cleanup(srv.Close)
	return &target{address: srv.Listener.Addr().String(), secret: secret}
}

// A socket accepting connections is insufficient. Start measurement only
// after a complete, authenticated reply from the expected core.
func TestProbeReadyHandshake(t *testing.T) {
	var hits atomic.Int32
	waiting := make(chan struct{})
	release := make(chan struct{})
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	api := probeStatusFixture(t, func(w http.ResponseWriter, r *http.Request) {
		switch hits.Add(1) {
		case 1:
			w.WriteHeader(http.StatusServiceUnavailable)
		case 2:
			close(waiting)
			select {
			case <-release:
				io.WriteString(w, `{"version":"sing-box 1.14.9","premium":true}`)
			case <-r.Context().Done():
			}
		default:
			t.Error("unexpected readiness retry after success")
		}
	})
	result := make(chan error, 1)
	go func() { result <- waitProbeReady(ctx, api, "1.14.9") }()
	select {
	case <-waiting:
	case <-result:
		t.Fatal("controller socket accepted as readiness")
	case <-ctx.Done():
		t.Fatal("version was never requested")
	}
	select {
	case <-result:
		t.Fatal("version response was not awaited")
	default:
	}
	close(release)
	if e := <-result; e != nil || hits.Load() != 2 {
		t.Fatal("matching controller rejected")
	}
	for _, body := range []string{"invalid", `{}`, `{"version":"sing-box 1.13.9"}`} {
		wrong := probeStatusFixture(t, func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, body) })
		if !errors.Is(waitProbeReady(ctx, wrong, "1.14.9"), errProbeStart) {
			t.Fatal("accepted an invalid or stale controller version")
		}
	}
}

func TestProbeReadyCancellation(t *testing.T) {
	for _, cause := range []error{context.Canceled, errProbeStart} {
		ctx, end := context.WithCancelCause(t.Context())
		api := probeStatusFixture(t, func(w http.ResponseWriter, r *http.Request) {
			end(cause)
			io.WriteString(w, `{"version":"sing-box 1.14.9"}`)
		})
		e := waitProbeReady(ctx, api, "1.14.9")
		end(context.Canceled)
		if !errors.Is(e, cause) {
			t.Fatal("child exit or cancellation escaped readiness guard")
		}
	}
}
