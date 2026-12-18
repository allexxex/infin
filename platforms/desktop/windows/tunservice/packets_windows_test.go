//go:build windows

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"sync/atomic"
	"testing"
	"time"

	tun "github.com/sagernet/sing-tun"
	"golang.org/x/sys/windows"
)

var request = [8]byte{'I', 'F', 'T', '1', 5, 220, 3, 0}

type testAdapter struct {
	net.Conn
	started atomic.Bool
	closed  atomic.Int32
}

func (d *testAdapter) Start() error { d.started.Store(true); return nil }
func (d *testAdapter) Close() error { d.closed.Add(1); return d.Conn.Close() }

func TestAdapterOptions(t *testing.T) {
	o, err := adapterOptions(request)
	if err != nil || o.MTU != 1500 || o.Name != "infin-tun" || !o.AutoRoute || o.StrictRoute || o.DNSMode != "hijack" ||
		o.Inet4Address[0].String() != "172.19.0.1/30" || o.Inet6Address[0].String() != "fdfe:dcba:9876::1/126" {
		t.Fatal(err, o)
	}
	for _, bad := range [][2]byte{{0, 0}, {3, '2'}, {4, 4}, {4, 36}, {6, 4}, {7, 1}} {
		hdr := request
		hdr[bad[0]] = bad[1]
		if _, err := adapterOptions(hdr); err == nil {
			t.Fatal("accepted unsupported request", bad)
		}
	}
	hdr := request
	hdr[6] = 0
	o, err = adapterOptions(hdr)
	if err != nil || o.DNSMode != "disabled" || len(o.Inet6Address) != 0 {
		t.Fatal("unexpected routing options")
	}
}

func TestRefusesMalformedFrames(t *testing.T) {
	for _, b := range [][]byte{{0, 1, 4}, {0, 20, 0x45}, append([]byte{0, 20, 0x45}, make([]byte, 19)...), append([]byte{0, 40, 0x60}, make([]byte, 39)...)} {
		var out bytes.Buffer
		receive(bytes.NewReader(b), &out, false)
		if out.Len() != 0 {
			t.Fatal("invalid frame written")
		}
	}
}

func testPipe(t *testing.T) (string, string, windows.Handle) {
	t.Helper()
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	name := pipeName + "-test-" + rand.Text()
	owner := u.User.Sid.String()
	h, err := createPipe(name, owner)
	if err != nil {
		t.Fatal(err)
	}
	return name, owner, h
}

func TestCancellationReleasesListener(t *testing.T) {
	_, _, h := testPipe(t)
	defer windows.CloseHandle(h)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- connectPipe(ctx, h) }()
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, windows.ERROR_OPERATION_ABORTED) {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancel blocked")
	}
}

// Exercise a real local Windows pipe, but never open a real network adapter.
func TestSessionWithIsolatedPipe(t *testing.T) {
	name, owner, h := testPipe(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	end, peer := net.Pipe()
	defer peer.Close()
	peer.SetDeadline(time.Now().Add(4 * time.Second))
	dev := &testAdapter{Conn: end}
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := connectPipe(ctx, h); err != nil {
			windows.CloseHandle(h)
			t.Error(err)
			return
		}
		if !clientAllowed(h, owner) || clientAllowed(h, "S-1-0-0") {
			windows.CloseHandle(h)
			t.Error("wrong pipe identity")
			return
		}
		file, err := newInfinPipe(h, name)
		if err != nil {
			t.Error(err)
			return
		}
		serveSession(file, func(opts tun.Options) (adapter, error) { return dev, nil })
	}()
	n, _ := windows.UTF16PtrFromString(name)
	client, err := windows.CreateFile(n, 0x00100083, 0, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OVERLAPPED|windows.SECURITY_SQOS_PRESENT|windows.SECURITY_IDENTIFICATION, 0)
	if err != nil {
		t.Fatal(err)
	}
	file, err := newInfinPipe(client, name)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := file.SetDeadline(time.Now().Add(4 * time.Second)); err != nil {
		t.Fatal(err)
	}
	send := func(w io.Writer, b []byte) {
		t.Helper()
		if _, err := w.Write(b); err != nil {
			t.Fatal(err)
		}
	}
	expect := func(r io.Reader, expected []byte) {
		t.Helper()
		b := make([]byte, len(expected))
		if _, err := io.ReadFull(r, b); err != nil || !bytes.Equal(b, expected) {
			t.Fatalf("wrong frame: got %x, expected %x (%v)", b, expected, err)
		}
	}
	send(file, request[:])
	expect(file, []byte{0})
	if dev.started.Load() {
		t.Fatal("routes active before stack start")
	}
	send(file, []byte{'S'})
	expect(file, []byte{0})
	if !dev.started.Load() {
		t.Fatal("missing start")
	}
	for _, size := range []int{20, 40, 1500, 9000, 65535} {
		frame := make([]byte, size+2)
		pkt := frame[2:]
		binary.BigEndian.PutUint16(frame, uint16(size))
		if size == 40 {
			pkt[0] = 0x60
		} else {
			pkt[0] = 0x45
			binary.BigEndian.PutUint16(pkt[2:4], uint16(size))
		}
		send(file, frame)
		expect(peer, pkt)
		send(peer, pkt)
		expect(file, frame)
	}
	file.Close()
	select {
	case <-done:
		if dev.closed.Load() != 1 {
			t.Fatal("adapter close count", dev.closed.Load())
		}
	case <-ctx.Done():
		t.Fatal("adapter not released on disconnect")
	}
}

func TestDuplexWriteDeadlineAndClose(t *testing.T) {
	for _, stop := range []string{"local", "peer", "timeout"} {
		t.Run(stop, func(t *testing.T) {
			name, _, h := testPipe(t)
			n, _ := windows.UTF16PtrFromString(name)
			client, err := windows.CreateFile(n, 0x00100083, 0, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OVERLAPPED|windows.SECURITY_SQOS_PRESENT|windows.SECURITY_IDENTIFICATION, 0)
			if err != nil {
				windows.CloseHandle(h)
				t.Fatal(err)
			}
			server, err := newInfinPipe(h, name)
			if err != nil {
				windows.CloseHandle(client)
				t.Fatal(err)
			}
			defer server.Close()
			peer, err := newInfinPipe(client, name)
			if err != nil {
				t.Fatal(err)
			}
			defer peer.Close()
			if err := server.SetWriteDeadline(time.Now().Add(-time.Second)); err != nil {
				t.Fatal(err)
			}
			if _, err = server.Write([]byte{1}); !errors.Is(err, os.ErrDeadlineExceeded) {
				t.Fatal("expired frame sent", err)
			}
			server.SetWriteDeadline(time.Time{})
			if _, err = server.Write([]byte{2}); err != nil {
				t.Fatal(err)
			}
			var b [1]byte
			if _, err = io.ReadFull(peer, b[:]); err != nil || b[0] != 2 {
				t.Fatal("stale data on stream", b, err)
			}
			if stop == "timeout" {
				server.SetWriteDeadline(time.Now().Add(160 * time.Millisecond))
			}
			result := make(chan error, 1)
			go func() {
				block := make([]byte, 65535)
				for {
					if _, err := server.Write(block); err != nil {
						result <- err
						return
					}
				}
			}()
			select {
			case err := <-result:
				t.Fatal("did not block on full pipe", err)
			case <-time.After(40 * time.Millisecond):
			}
			switch stop {
			case "local":
				go server.Close()
			case "peer":
				go peer.Close()
			}
			select {
			case err := <-result:
				if stop == "timeout" && !errors.Is(err, os.ErrDeadlineExceeded) {
					t.Fatal("wrong timeout", err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("blocked writer did not stop")
			}
		})
	}
}
