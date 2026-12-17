//go:build linux && !android

package main

import (
	"bufio"
	"os"
	"strings"
)

// Reading the kernel's route list does not send any probe. Also cover the
// more-specific /1 pairs that many tunnel clients install over the default.
func init() {
	routeIdentity = func() []string {
		var paths []string
		for _, name := range []string{"/proc/net/route", "/proc/net/ipv6_route"} {
			f, e := os.Open(name)
			if e != nil {
				continue
			}
			scan := bufio.NewScanner(f)
			for scan.Scan() {
				fields := strings.Fields(scan.Text())
				if len(fields) < 10 {
					continue
				}
				if name == "/proc/net/route" {
					if fields[7] != "00000000" && fields[7] != "00000080" {
						continue
					}
					paths = append(paths, "v4:"+strings.Join([]string{fields[0], fields[1], fields[2], fields[3], fields[6], fields[7]}, "/"))
				} else if fields[1] == "00" || fields[1] == "01" {
					paths = append(paths, "v6:"+strings.Join([]string{fields[0], fields[1], fields[4], fields[5], fields[8], fields[9]}, "/"))
				}
			}
			f.Close()
		}
		return paths
	}
}
