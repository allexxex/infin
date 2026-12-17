// Create a sorted table of ASN change points from IPtoASN's PDDL data.
// Run in host: go run ./cmd/asn /path/to/ip2asn-combined.tsv.gz asn.bin
// For country codes: go run ./cmd/asn ip2country-v4.tsv.gz ip2country-v6.tsv.gz country.bin
package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"fmt"
	"net/netip"
	"os"
	"strconv"
	"strings"
)

type table struct {
	data    bytes.Buffer
	prev    netip.Addr
	last    uint32
	entries uint32
	region  bool
}

func (t *table) boundary(addr netip.Addr, id uint32) {
	if t.last == id {
		return
	}
	t.last = id
	t.data.Write(addr.AsSlice())
	if t.region {
		t.data.Write(binary.BigEndian.AppendUint16(nil, uint16(id)))
	} else {
		t.data.Write(binary.BigEndian.AppendUint32(nil, id))
	}
	t.entries++
}
func loadTSV(filename string, v4, v6 *table, version int) {
	f, err := os.Open(filename)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		panic(err)
	}
	defer z.Close()
	scanner := bufio.NewScanner(z)
	for scanner.Scan() {
		parts := strings.SplitN(scanner.Text(), "\t", 4)
		if (version == 0 && len(parts) != 4) || (version != 0 && len(parts) != 3) {
			panic("invalid TSV")
		}
		a, b := netip.MustParseAddr(parts[0]), netip.MustParseAddr(parts[1])
		var id uint32
		if version == 0 {
			u, err := strconv.ParseUint(parts[2], 10, 32)
			if err != nil {
				panic(err)
			}
			id = uint32(u)
		} else {
			if version == 4 && !a.Is4() || version == 6 && !a.Is6() {
				panic("incorrect address family")
			}
			cc := parts[2]
			if cc != "None" && cc != "Unknown" {
				if len(cc) != 2 || cc[0] < 'A' || cc[0] > 'Z' || cc[1] < 'A' || cc[1] > 'Z' {
					panic("invalid country code")
				}
				id = uint32(cc[0])<<8 | uint32(cc[1])
			}
		}
		t := v4
		if a.Is6() {
			t = v6
		}
		if a.Compare(b) > 0 || a.BitLen() != b.BitLen() || a.Compare(t.prev) <= 0 {
			panic("invalid order at " + a.String())
		}
		if t.prev.IsValid() && t.prev.Next() != a {
			t.boundary(t.prev.Next(), 0)
		}
		t.boundary(a, uint32(id))
		t.prev = b
	}
	if scanner.Err() != nil {
		panic(scanner.Err())
	}
}
func main() {
	if len(os.Args) != 3 && len(os.Args) != 4 {
		panic("input.tsv.gz output.bin, or v4.tsv.gz v6.tsv.gz output.bin")
	}
	v4, v6 := new(table), new(table)
	data := []byte("ASN1")
	if len(os.Args) == 3 {
		loadTSV(os.Args[1], v4, v6, 0)
	} else {
		data = []byte("CC01")
		v4.region = true
		v6.region = true
		loadTSV(os.Args[1], v4, v6, 4)
		loadTSV(os.Args[2], v4, v6, 6)
	}
	for _, t := range []*table{v4, v6} {
		if next := t.prev.Next(); next.IsValid() {
			t.boundary(next, 0)
		}
		if t.entries < 10000 {
			panic("incomplete address data")
		}
		data = binary.BigEndian.AppendUint32(data, t.entries)
	}
	data = append(data, v4.data.Bytes()...)
	data = append(data, v6.data.Bytes()...)
	if err := os.WriteFile(os.Args[len(os.Args)-1], data, 0644); err != nil {
		panic(err)
	}
	fmt.Printf("%d IPv4 and %d IPv6 boundaries, %d bytes\n", v4.entries, v6.entries, len(data))
}
