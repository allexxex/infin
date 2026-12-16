// Create a sorted table of ASN change points from IPtoASN's PDDL data.
// Run in host: go run ./cmd/asn /path/to/ip2asn-combined.tsv.gz asn.bin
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
}

func (t *table) boundary(addr netip.Addr, id uint32) {
	if t.last == id {
		return
	}
	t.last = id
	t.data.Write(addr.AsSlice())
	t.data.Write(binary.BigEndian.AppendUint32(nil, id))
	t.entries++
}
func main() {
	if len(os.Args) != 3 {
		panic("input.tsv.gz output.bin")
	}
	f, err := os.Open(os.Args[1])
	if err != nil {
		panic(err)
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		panic(err)
	}
	defer z.Close()
	v4, v6 := new(table), new(table)
	scanner := bufio.NewScanner(z)
	for scanner.Scan() {
		parts := strings.SplitN(scanner.Text(), "\t", 4)
		if len(parts) != 4 {
			panic("invalid TSV")
		}
		a, b := netip.MustParseAddr(parts[0]), netip.MustParseAddr(parts[1])
		id, err := strconv.ParseUint(parts[2], 10, 32)
		if err != nil {
			panic(err)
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
	data := []byte("ASN1")
	for _, t := range []*table{v4, v6} {
		if next := t.prev.Next(); next.IsValid() {
			t.boundary(next, 0)
		}
		if t.entries < 10000 {
			panic("incomplete ASN data")
		}
		data = binary.BigEndian.AppendUint32(data, t.entries)
	}
	data = append(data, v4.data.Bytes()...)
	data = append(data, v6.data.Bytes()...)
	if err := os.WriteFile(os.Args[2], data, 0644); err != nil {
		panic(err)
	}
	fmt.Printf("%d IPv4 and %d IPv6 boundaries, %d bytes\n", v4.entries, v6.entries, len(data))
}
