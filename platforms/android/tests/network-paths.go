// SPDX-License-Identifier: GPL-3.0-or-later
//go:build ignore

// Test only the two disposable loopback SOCKS peers and the guest's proxy.
// No external DNS resolution or forwarding ever takes place.
package main

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

func read(r io.Reader, n int) []byte {
	v := make([]byte, n)
	if _, err := io.ReadFull(r, v); err != nil {
		return nil
	}
	return v
}
func hello(c net.Conn) bool {
	h := read(c, 2)
	if len(h) != 2 || h[0] != 5 || !bytes.Contains(read(c, int(h[1])), []byte{0}) {
		return false
	}
	_, e := c.Write([]byte{5, 0})
	return e == nil
}
func serve(c net.Conn, name string) {
	defer c.Close()
	c.SetDeadline(time.Now().Add(24 * time.Second))
	if !hello(c) {
		return
	}
	h := read(c, 5)
	if len(h) != 5 || h[0] != 5 || h[1] != 1 || h[3] != 3 {
		return
	}
	host := string(read(c, int(h[4])))
	if !strings.HasSuffix(host, ".invalid") || !bytes.Equal(read(c, 2), []byte{70, 160}) {
		return
	}
	c.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 70, 160})
	want := "verify " + host
	if string(read(c, len(want))) == want {
		c.Write([]byte(name))
	}
}
func client(site, expected string) bool {
	c, err := net.DialTimeout("tcp4", "127.0.0.1:2080", 12*time.Second)
	if err != nil {
		fmt.Println("listener", err)
		return false
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(25 * time.Second))
	c.Write([]byte{5, 1, 0})
	if !bytes.Equal(read(c, 2), []byte{5, 0}) {
		fmt.Println("greeting")
		return false
	}
	c.Write(append(append([]byte{5, 1, 0, 3, byte(len(site))}, []byte(site)...), 70, 160))
	h := read(c, 4)
	if len(h) != 4 || h[0] != 5 || h[1] != 0 {
		fmt.Println(site, "refused", h)
		return false
	}
	n := 4
	if h[3] == 4 {
		n = 16
	} else if h[3] == 3 {
		s := read(c, 1)
		if len(s) < 1 {
			return false
		}
		n = int(s[0])
	} else if h[3] != 1 {
		return false
	}
	if read(c, n+2) == nil {
		return false
	}
	c.Write([]byte("verify " + site))
	got := string(read(c, 1))
	if got != expected {
		fmt.Println("FAIL", site, "want", expected, "got", got)
		return false
	}
	fmt.Println("OK", site, got)
	return true
}
func main() {
	out, err := exec.Command("/system/bin/getprop", "ro.product.brand").Output()
	if err != nil || strings.TrimSpace(string(out)) != "QEMU" || len(os.Args) != 2 || (os.Args[1] != "up" && os.Args[1] != "down") {
		fmt.Println("Usage in the isolated x86_64 Android QEMU guest: ./network-paths up|down")
		os.Exit(2)
	}
	carrier, err := os.ReadFile("/sys/class/net/eth0/carrier")
	up := os.Args[1] == "up"
	if err != nil || up != (strings.TrimSpace(string(carrier)) == "1") {
		fmt.Println("ABORT unexpected link state")
		os.Exit(2)
	}
	for i, label := range []string{"A", "B"} {
		ln, err := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(43851+i))
		if err != nil {
			panic(err)
		}
		defer ln.Close()
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				go serve(c, label)
			}
		}()
	}
	test := []string{"manual", "type", "iface", "net", "gate", "wifi", "private", "r-type", "r-iface", "r-anyiface", "r-net", "r-gw", "r-ip", "r-other", "r-tun", "r-vpn", "r-ssid", "r-home", "r-bssid"}
	wants := "AAAAAAAAAAAAAAAAAAA"
	if up {
		wants = "ABBBBAABBBBBBAAAAAA"
	}
	ok := 0
	for i, h := range test {
		if client(h+".invalid", wants[i:i+1]) {
			ok++
		}
	}
	fmt.Printf("Matched %d/%d selected policies\n", ok, len(test))
	if ok < len(test) {
		os.Exit(1)
	}
}
