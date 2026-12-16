//go:build linux && infin_guest_loss

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"golang.org/x/sys/unix"
	"net"
	"os"
	"strings"
	"testing"
	"time"
)

// Restrict artificial loss to a single test receiver on the isolated guest.
func dropGuestOnly(c net.Conn, drop bool) error {
	raw, err := c.(*net.TCPConn).SyscallConn()
	if err != nil {
		return err
	}
	var opErr error
	err = raw.Control(func(fd uintptr) {
		if drop {
			instruction := unix.SockFilter{Code: unix.BPF_RET | unix.BPF_K, K: 0}
			filter := unix.SockFprog{Len: 1, Filter: &instruction}
			opErr = unix.SetsockoptSockFprog(int(fd), unix.SOL_SOCKET, unix.SO_ATTACH_FILTER, &filter)
		} else {
			opErr = unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_DETACH_FILTER, 0)
		}
	})
	if err != nil {
		return err
	}
	return opErr
}

func TestSmartLossGuest(t *testing.T) {
	for _, drop := range []bool{false, true} {
		t.Run(fmt.Sprintf("drop=%v", drop), func(t *testing.T) { runSmartLoss(t, drop) })
	}
}
func runSmartLoss(t *testing.T, drop bool) {
	path := os.Getenv("INFIN_TEST_CORE")
	if path != "/bin/sing-box" {
		t.Skip("requires private guest")
	}
	al, err := net.Listen("tcp4", "192.0.2.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer al.Close()
	b := fixture(t, "B", false)
	l, err := localListener(0)
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	payload := bytes.Repeat([]byte("Q"), 8192)
	done := make(chan error, 1)
	go func() {
		rounds := 1
		if !drop {
			rounds = 2
		}
		for i := 0; i < rounds; i++ {
			done <- func() error {
				c, err := al.Accept()
				if err != nil {
					return err
				}
				defer c.Close()
				c.SetDeadline(time.Now().Add(7 * time.Second))
				h, err := recv(c, 2)
				if err != nil {
					return err
				}
				if _, err := recv(c, int(h[1])); err != nil {
					return err
				}
				c.Write([]byte{5, 0})
				if _, err := recv(c, 3); err != nil {
					return err
				}
				if _, _, err := readDest(c); err != nil {
					return err
				}
				c.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0})
				if _, err := recv(c, 1); err != nil {
					return err
				}
				if drop {
					if err := dropGuestOnly(c, true); err != nil {
						return err
					}
				}
				c.Write([]byte{'A'}) // the first byte is fast; drop only subsequent client data
				if drop {
					time.Sleep(150 * time.Millisecond)
					if err := dropGuestOnly(c, false); err != nil {
						return err
					}
				}
				received, err := recv(c, len(payload))
				if err != nil {
					return err
				}
				if !bytes.Equal(received, payload) {
					return fmt.Errorf("payload changed")
				}
				_, err = c.Write([]byte{'Y'})
				return err
			}()
		}
	}()
	core := findCore(path)
	defer core.stop(true)
	data := fmt.Sprintf(`{"config":{"inbounds":[{"type":"mixed","tag":"test","listen":"127.0.0.1","listen_port":%d}],"outbounds":[{"type":"selector","tag":"group","outbounds":["A","B"]},{"type":"socks","tag":"A","network":"tcp","server":"192.0.2.1","server_port":%d,"version":"5"},{"type":"socks","tag":"B","network":"tcp","server":"127.0.0.1","server_port":%d,"version":"5"}],"route":{"final":"group"}},"plans":[{"tag":"group","type":"smart","outbounds":["A","B"],"tolerance":30}]}`, port, al.Addr().(*net.TCPAddr).Port, b)
	var input configRequest
	d := json.NewDecoder(strings.NewReader(data))
	d.UseNumber()
	if err := d.Decode(&input); err != nil {
		t.Fatal(err)
	}
	if err := core.apply(context.Background(), input, true); err != nil {
		t.Fatal(err)
	}
	e := core.current().pool.engines[0]
	call := func(want byte) {
		t.Helper()
		c, err := net.DialTimeout("tcp4", fmt.Sprintf("127.0.0.1:%d", port), time.Second*2)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(8 * time.Second))
		c.Write([]byte{5, 1, 0})
		recv(c, 2)
		dst, _ := encodeDest("test.example:443")
		c.Write(append([]byte{5, 1, 0}, dst...))
		h, err := recv(c, 3)
		if err != nil || h[1] != 0 {
			t.Fatal("CONNECT", h, err, e.snapshot())
		}
		if _, _, err := readDest(c); err != nil {
			t.Fatal(err)
		}
		c.Write([]byte("X"))
		buf, err := recv(c, 1)
		if err != nil || buf[0] != want {
			select {
			case why := <-done:
				t.Log("receiver", why)
			default:
			}
			t.Fatal("route", buf, string(want), err, e.snapshot())
		}
		if want == 'A' {
			start := time.Now()
			c.Write(payload)
			r, err := recv(c, 1)
			if err != nil || r[0] != 'Y' {
				t.Fatal("TCP failed to recover", err)
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			fmt.Println("smart recovered 8192 B intact after", time.Since(start))
		}
	}
	call('A')
	for end := time.Now().Add(time.Second * 2); time.Now().Before(end); {
		if e.snapshot()["members"].([]result)[0]["tcp"].(result)["lossRatio"] != nil {
			break
		}
		time.Sleep(time.Millisecond * 10)
	}
	snap := e.snapshot()
	a := snap["members"].([]result)[0]["tcp"].(result)
	bstat := snap["members"].([]result)[1]["tcp"].(result)
	ratio, measured := a["lossRatio"].(float64)
	if !drop {
		if !measured || ratio != 0 || a["failed"] != 0 || a["score"].(float64) >= bstat["score"].(float64) {
			t.Fatal("control", snap)
		}
		call('A')
		fmt.Println("smart PASS control A -> A, no artificial drop", e.snapshot())
		return
	}
	if ratio <= 0 || a["good"] != 1 || a["failed"] != 0 || a["ms"].(int) >= 300 || a["score"].(float64) <= bstat["score"].(float64) {
		t.Fatal("invalid loss or node scoring", snap)
	}
	fmt.Println("smart first response A, score before next connection:", snap)
	call('B')
	fmt.Println("smart PASS observed A -> B after upstream TCP retransmission", e.snapshot())
}
