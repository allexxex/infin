package tunnel

import (
	"bufio"
	"fmt"
	"net"
	"net/http"
	"sync/atomic"
	"testing"
	"time"
)

// Each front accepts a SOCKS connection to the synthetic exit. The first
// front stalls and loses its connection during the exit HTTP handshake.
// Only the other front can serve the TLS fixture. No public DNS or TUN.
func TestEmbeddedWeakChain(t *testing.T) {
	f := newMeasureFixture(t)
	var failed atomic.Int32
	var passed atomic.Int32
	front := func(id int32) int {
		l, err := localListener(0)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
		go func() {
			for {
				conn, err := l.Accept()
				if err != nil {
					return
				}
				go func(c net.Conn) {
					defer c.Close()
					c.SetDeadline(time.Now().Add(8 * time.Second))
					h, err := recv(c, 2)
					if err != nil || h[0] != 5 {
						return
					}
					if _, err = recv(c, int(h[1])); err != nil {
						return
					}
					c.Write([]byte{5, 0})
					if h, err = recv(c, 3); err != nil || h[1] != 1 {
						return
					}
					if _, host, err := readDest(c); err != nil || host != "127.0.0.1" {
						return
					}
					c.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0})
					req, err := http.ReadRequest(bufio.NewReader(c))
					if err != nil || req.Method != "CONNECT" || req.Host != "speed.cloudflare.com:443" {
						return
					}
					req.Body.Close()
					if failed.CompareAndSwap(0, id) || failed.Load() == id {
						time.Sleep(300 * time.Millisecond)
						return
					}
					passed.Store(id)
					fmt.Fprint(c, "HTTP/1.1 200 Connection established\r\n\r\n")
					f.serveHTTPS(c)
				}(conn)
			}
		}()
		return l.Addr().(*net.TCPAddr).Port
	}
	m, settings := fileProfile([]int{front(1), front(2)})
	outs := arr(m["outbounds"])
	exit := map[string]any{"type": "http", "tag": "edge-2", "server": "127.0.0.1", "server_port": 1, "detour": "group-0"}
	m["outbounds"] = []any{outs[0], outs[1], exit, outs[2], outs[3], outs[4], outs[5]}
	settings["names"] = []string{"A", "B", "Exit"}
	asMap(outs[3])["outbounds"] = []string{"edge-2"}
	asMap(outs[3])["default"] = "edge-2"
	asMap(arr(settings["plans"])[1])["outbounds"] = []string{"edge-2"}
	raw := jsonText(m)
	config, relay, err := prepare(raw, "rules", jsonText(settings))
	if err != nil || relay == nil {
		t.Fatal("chain preparation", err)
	}
	t.Cleanup(relay.cancel)
	instance := startLoopbackBox(t, config)
	active := bindMeasures(fixtureSession, raw, instance.Outbound(), relay)
	if active == nil || !active.edges[2].tcpOnly {
		t.Fatal("active chain did not retain the HTTP exit")
	}
	t.Cleanup(active.close)
	active.networkChanged(true)
	reply := active.handle(fixtureCommand+"1:0:2:download:1:2", f.roots)
	if measureResult(t, reply)["status"] != "ok" || failed.Load() == 0 || passed.Load() == 0 || passed.Load() == failed.Load() {
		t.Fatalf("weak chain failed: first %d next %d reply %s", failed.Load(), passed.Load(), reply)
	}
	if f.down.Load() != 1<<20 {
		t.Fatal("incomplete or duplicate transfer on fallback")
	}
	e := relay.engines[1]
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.metric("tcp", "edge-2").Speed <= 0 {
		t.Fatal("chain download did not inform its Smart group")
	}
}
