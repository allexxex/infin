package tunnel

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// A device TUN or client can hand us a connection as soon as the first
// inbound is listening. Exercise the intermediate startup state using a
// real sing-box process with exactly the first inbound registered. This
// exposes accidental dependencies on later listeners without any sleep
// between client requests or any network requests to external services.
func TestAppleColdStartup(t *testing.T) {
	ports := []int{fixture(t, "A", true), fixture(t, "B", false)}
	raw, p, err := prepare(jsonText(sample("fallback", ports, false)), "fallback", "")
	if err != nil {
		t.Fatal(err)
	}
	defer p.cancel()
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatal(err)
	}
	entry := testDevice(t, m)
	all := arr(m["inbounds"])
	first := asMap(all[0])
	core := os.Getenv("SING_BOX_TEST")
	if core == "" {
		if first["tag"] != p.dispatchTag {
			t.Fatal("an application request can arrive before its private forwarding channel")
		}
		return
	}
	m["inbounds"] = all[:1]
	route := asMap(m["route"])
	route["rules"] = arr(route["rules"])[:3]
	delete(route, "default_domain_resolver")
	delete(m, "dns")
	cmd := exec.Command(core, "run", "-c", "stdin")
	cmd.Stdin = strings.NewReader(jsonText(m))
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	start := time.Now()
	addr := fmt.Sprintf("127.0.0.1:%v", first["listen_port"])
	var c net.Conn
	for time.Since(start) < 6*time.Second {
		c, err = net.DialTimeout("tcp4", addr, 100*time.Millisecond)
		if err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(10 * time.Second))
	if addr == entry {
		// Old order: the device accepts a request while its dispatcher is not
		// yet listening. The request cannot reach even the healthy backup.
		if _, err = c.Write([]byte{5, 1, 0}); err != nil {
			t.Fatal(err)
		}
		if reply, e := recv(c, 2); e != nil || !bytes.Equal(reply, []byte{5, 0}) {
			t.Fatal("greeting", e)
		}
		dst, _ := encodeDest("203.0.113.17:443")
		if _, err = c.Write(append([]byte{5, 1, 0}, dst...)); err != nil {
			t.Fatal(err)
		}
		header, e := recv(c, 3)
		t.Fatalf("device accepted before dispatcher. healthy backup unreachable at %s: response=%v err=%v", time.Since(start), header, e)
	}
	if first["tag"] != p.dispatchTag || addr != p.dispatch || first["listen"] != "127.0.0.1" {
		t.Fatal("private ingress not first")
	}
	if _, err = c.Write([]byte{5, 1, 0}); err != nil {
		t.Fatal(err)
	}
	if r, e := recv(c, 2); e != nil || !bytes.Equal(r, []byte{5, 255}) {
		t.Fatal("unprotected dispatcher")
	}
	t.Logf("authenticated private ingress ready at %s before device", time.Since(start))
}

// Replace only the device listener, leaving the real internal routing
// and authentication in place. Avoid picking a port reserved by the box.
func testDevice(t *testing.T, m map[string]any) string {
	t.Helper()
	l, err := planListener(m)
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	items := arr(m["inbounds"])
	for i, raw := range items {
		if asMap(raw)["tag"] == "device" && asMap(raw)["type"] == "tun" {
			items[i] = map[string]any{"type": "socks", "tag": "device", "listen": "127.0.0.1", "listen_port": port}
			return addr
		}
	}
	t.Fatal("missing device")
	return ""
}
