//go:build !infin_router

package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"testing"
	"time"
)

// Only synthetic client bytes go to two loopback SOCKS responders. They
// report the chosen exit without ever resolving or forwarding the target.
func TestVisibleHTTPRules(t *testing.T) {
	type M = map[string]any
	c, doc := traceCore(t, false)
	const response = "HTTP/1.1 200 OK\r\nContent-Length: 1\r\nConnection: close\r\n\r\n"
	portA, a := nameTestPeer(t, response+"A")
	portB, b := nameTestPeer(t, response+"B")
	p := c.current()
	apply := func(rules []any) {
		t.Helper()
		d := doc("Smart A")
		for _, v := range arr(d.Config["outbounds"]) {
			m := asMap(v)
			switch m["tag"] {
			case "A":
				m["server_port"] = float64(portA)
			case "B":
				m["server_port"] = float64(portB)
			}
		}
		d.Config["route"] = M{"final": "Smart B", "rules": append([]any{M{"action": "sniff"}}, rules...)}
		if err := c.applyIfCurrent(t.Context(), d, true, p.cmd.Process.Pid, nil); err != nil {
			t.Fatal(err)
		}
		p = c.current()
	}
	agent := M{"infin_http_agent": "Demo? Client*", "action": "route", "outbound": "Smart A"}
	address := M{"infin_http_url": `^http://edge[.]test(:443)?/media/[0-9]+[?]`, "action": "route", "outbound": "Smart A"}
	extended := M{"infin_http_url": `^http://inside[.]test/changed`, "infin_http_alternate": true, "action": "route", "outbound": "Smart A"}
	forbid := M{"infin_http_url": `^https://`, "action": "route", "outbound": "Smart A"}
	synthetic := M{"infin_http_agent": "Go-http-client*", "action": "route", "outbound": "Smart A"}
	apply([]any{address, agent, extended, forbid, synthetic})
	const privateAgent = "DemoZ Client Private-Marker"
	const samplePath = "/media/23?session=hidden-value"
	dial := func() net.Conn {
		conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", p.port), 4*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		conn.SetDeadline(time.Now().Add(5 * time.Second))
		return conn
	}
	hit := func(want string) {
		t.Helper()
		var got, dest string
		select {
		case dest = <-a:
			got = "A"
		case dest = <-b:
			got = "B"
		case <-time.After(6 * time.Second):
			t.Fatal("no dispatch")
		}
		if got != want || dest != "edge.test" {
			t.Fatalf("got %s at %q, expected %s", got, dest, want)
		}
	}
	request := func(kind, path, ua, want string) {
		t.Helper()
		conn := dial()
		defer conn.Close()
		header := ""
		if ua != "" {
			header = "User-Agent: " + ua + "\r\n"
		}
		switch kind {
		case "proxy":
			io.WriteString(conn, "GET http://edge.test"+path+" HTTP/1.1\r\nHost: edge.test\r\n"+header+"Connection: close\r\n\r\n")
			r, err := http.ReadResponse(bufio.NewReader(conn), nil)
			if err != nil {
				t.Fatal("proxy", err)
			}
			raw, _ := io.ReadAll(r.Body)
			r.Body.Close()
			if r.StatusCode != 200 || string(raw) != want {
				t.Fatalf("proxy status %d label %q", r.StatusCode, raw)
			}
		case "connect":
			io.WriteString(conn, "CONNECT edge.test:443 HTTP/1.1\r\nHost: edge.test:443\r\n"+header+"\r\n")
			r, err := http.ReadResponse(bufio.NewReader(conn), &http.Request{Method: "CONNECT"})
			if err != nil || r.StatusCode != 200 {
				t.Fatal("CONNECT", err)
			}
			conn.Write(localClientHello(t, "inside.test"))
		case "socks":
			conn.Write([]byte{5, 1, 0})
			recv(conn, 2)
			dst, _ := encodeDest("edge.test:443")
			payload := append(append([]byte{5, 1, 0}, dst...), []byte("GET "+path+" HTTP/1.1\r\nHost: inside.test\r\n"+header+"Connection: close\r\n\r\n")...)
			conn.Write(payload)
		}
		hit(want)
	}
	for _, kind := range []string{"proxy", "socks"} {
		request(kind, samplePath, "", "A")
		request(kind, "/other", privateAgent, "A")
		request(kind, "/other", "demoz Client Secret", "B")
		request(kind, "/other", "", "B")
	}
	request("socks", "/changed", "", "A")
	request("connect", "", privateAgent, "A")
	request("connect", "", "", "B")
	for _, closed := range []bool{false, true} {
		rows, err := p.connections(t.Context(), closed)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(rows)
		if closed && len(arr(rows["connections"])) == 0 {
			t.Fatal("missing history")
		}
		for _, needle := range []string{"Private-Marker", "hidden-value", "/media/", "Client Secret", "Demo? Client"} {
			if bytes.Contains(raw, []byte(needle)) {
				t.Fatal("HTTP input leaked into connection metadata")
			}
		}
	}
	original := p
	apply([]any{M{"domain": []string{"other.test"}, "action": "route", "outbound": "Smart A"}})
	if p != original {
		t.Fatal("HTTP removal restarted process")
	}
	request("proxy", samplePath, privateAgent, "B")
	apply([]any{M{"type": "logical", "mode": "and", "action": "route", "outbound": "Smart A", "rules": []any{M{"infin_http_agent": "Demo? Client*"}, M{"domain": []string{"edge.test"}}}}})
	if p != original {
		t.Fatal("HTTP activation restarted process")
	}
	request("proxy", "/other", privateAgent, "A")
	request("proxy", "/other", "", "B")
}
