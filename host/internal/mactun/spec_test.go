package mactun

import (
	"encoding/json"
	"strings"
	"testing"
)

func input(ipv6 bool) map[string]any {
	a := []any{"172.19.0.1/30"}
	if ipv6 {
		a = append(a, "fdfe:dcba:9876::1/126")
	}
	return map[string]any{"type": "tun", "auto_route": true, "mtu": json.Number("1500"), "address": a, "dns_mode": "disabled", "strict_route": false, "stack": "system", "tag": "infin-tun-web"}
}
func TestDesktop(t *testing.T) {
	for _, v := range []bool{false, true} {
		s, err := Desktop([]any{map[string]any{"type": "mixed"}, input(v)})
		if err != nil || s.IPv6 != v || s.MTU != 1500 {
			t.Fatal(s, err)
		}
		again, err := Parse("1500", s.Family())
		if err != nil || s != again {
			t.Fatal("spec did not round trip")
		}
	}
	for k, v := range map[string]any{"strict_route": true, "auto_route": false, "mtu": "1500; exit", "route_address": []any{"0.0.0.0/0"}, "address": []any{"10.0.0.1/16"}, "interface_name": "en0", "file_descriptor": 3} {
		row := input(false)
		row[k] = v
		if _, err := Desktop([]any{row}); err == nil {
			t.Fatal(k)
		}
	}
	if _, err := Desktop([]any{input(false), input(true)}); err == nil {
		t.Fatal("two adapters")
	}
	for _, value := range []string{"", "1279", "9001", "-1", "unknown", "01500"} {
		if _, err := Parse(value, "4"); err == nil {
			t.Fatal(value)
		}
	}
	if _, err := Parse("1500", "6"); err == nil {
		t.Fatal("unknown address family")
	}
}

func TestServiceWire(t *testing.T) {
	for _, mtu := range []int{1280, 1500, 9000} {
		for _, flag := range []byte{0, 1} {
			payload := (Spec{MTU: mtu, IPv6: flag == 1}).Request()
			active := (Spec{MTU: mtu, IPv6: flag == 1}).ServiceRequest(true)
			if active[5] != flag|2 {
				t.Fatal("DNS option was not encoded")
			}
			active[5] &^= 2
			if active != payload {
				t.Fatal("DNS option affected adapter parameters")
			}
			if string(payload[:5]) != "INF\x01\x00" || payload[5] != flag || int(payload[6])*256+int(payload[7]) != mtu {
				t.Fatal("service wire format changed")
			}
		}
	}
}

func TestOnlyFreshInterfaceRoutes(t *testing.T) {
	for _, name := range []string{"en0", "lo0", "utun", "utun-1", "utun0/1", "utun1\n", "utun1; echo", "utun00"} {
		if (Spec{1500, true}).Configure(name, func(string, ...string) bool { t.Fatal("ran for invalid name"); return true }) != "adapter" {
			t.Fatal(name)
		}
	}
	for _, v := range []bool{false, true} {
		want := 9
		if v {
			want = 18
		}
		for stop := 0; stop <= want; stop++ {
			count := 0
			run := func(path string, args ...string) bool {
				count++
				switch path {
				case "/sbin/ifconfig":
					if args[0] != "utun17" {
						t.Fatal(args)
					}
				case "/sbin/route":
					line := strings.Join(args, " ")
					if !strings.HasPrefix(line, "-n add ") || !strings.HasSuffix(line, "-ifp utun17") || strings.Contains(line, "delete") || strings.Contains(line, "change") || len(args) != 7 {
						t.Fatal(line)
					}
					if args[2] == "-net" && args[4] != IPv4Peer || args[2] == "-inet6" && args[4] != IPv6Peer {
						t.Fatal(line)
					}
				default:
					t.Fatal(path)
				}
				return count != stop
			}
			status := (Spec{1500, v}).Configure("utun17", run)
			if stop == 0 && (count != want || status != "ready") || stop > 0 && (count != stop || status == "ready") {
				t.Fatal(v, stop, status, count)
			}
		}
	}
}
