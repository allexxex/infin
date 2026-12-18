//go:build windows

package main

import (
	"encoding/binary"
	"errors"
	"io"
	"net/netip"
	"sync"
	"time"

	tun "github.com/sagernet/sing-tun"
	"github.com/sagernet/sing/common/control"
	"github.com/sagernet/sing/common/logger"
)

type deadlinePipe interface {
	io.ReadWriteCloser
	SetDeadline(time.Time) error
}
type adapter interface {
	io.ReadWriteCloser
	Start() error
}

func adapterOptions(request [8]byte) (tun.Options, error) {
	mtu := binary.BigEndian.Uint16(request[4:6])
	flags := request[6]
	if string(request[:4]) != "IFT1" || request[7] != 0 || flags & ^byte(3) != 0 || mtu < 1280 || mtu > 9000 {
		return tun.Options{}, errors.New("invalid TUN options")
	}
	opts := tun.Options{
		Name: "infin-tun", MTU: uint32(mtu), AutoRoute: true, DNSMode: tun.DNSModeDisabled,
		Inet4Address: []netip.Prefix{netip.MustParsePrefix("172.19.0.1/30")},
		Logger:       logger.NOP(),
	}
	if flags&1 != 0 {
		opts.Inet6Address = []netip.Prefix{netip.MustParsePrefix("fdfe:dcba:9876::1/126")}
	}
	if flags&2 != 0 {
		opts.DNSMode = tun.DNSModeHijack
	}
	return opts, nil
}

type monitoredAdapter struct {
	tun.WinTun
	network    tun.NetworkUpdateMonitor
	interfaces tun.DefaultInterfaceMonitor
}

func (a *monitoredAdapter) Close() error {
	err := a.WinTun.Close()
	a.interfaces.Close()
	a.network.Close()
	return err
}

func openAdapter(opts tun.Options) (adapter, error) {
	network, err := tun.NewNetworkUpdateMonitor(logger.NOP())
	if err != nil {
		return nil, err
	}
	if err = network.Start(); err != nil {
		network.Close()
		return nil, err
	}
	interfaces, err := tun.NewDefaultInterfaceMonitor(network, logger.NOP(), tun.DefaultInterfaceMonitorOptions{InterfaceFinder: control.NewDefaultInterfaceFinder()})
	if err != nil {
		network.Close()
		return nil, err
	}
	if err = interfaces.Start(); err != nil {
		interfaces.Close()
		network.Close()
		return nil, err
	}
	opts.InterfaceMonitor = interfaces
	dev, err := tun.New(opts)
	if err != nil {
		interfaces.Close()
		network.Close()
		return nil, err
	}
	return &monitoredAdapter{dev, network, interfaces}, nil
}

// The core starts its stack after the interface exists, but before enabling
// routes. A disconnected or incomplete handshake always releases the adapter.
func serveSession(pipe deadlinePipe, open func(tun.Options) (adapter, error)) {
	defer pipe.Close()
	if pipe.SetDeadline(time.Now().Add(15*time.Second)) != nil {
		return
	}
	var header [8]byte
	if _, err := io.ReadFull(pipe, header[:]); err != nil {
		return
	}
	options, err := adapterOptions(header)
	if err != nil {
		pipe.Write([]byte{1})
		return
	}
	dev, err := open(options)
	if err != nil {
		pipe.Write([]byte{2})
		return
	}
	closeAdapter := sync.OnceFunc(func() { _ = dev.Close() })
	defer closeAdapter()
	if _, err = pipe.Write([]byte{0}); err != nil {
		return
	}
	var ready [1]byte
	if _, err = io.ReadFull(pipe, ready[:]); err != nil || ready[0] != 'S' {
		return
	}
	if err = dev.Start(); err != nil {
		pipe.Write([]byte{3})
		return
	}
	if _, err = pipe.Write([]byte{0}); err != nil {
		return
	}
	if err = pipe.SetDeadline(time.Time{}); err != nil {
		return
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer pipe.Close()
		frame := make([]byte, 65537)
		for {
			n, err := dev.Read(frame[2:])
			if err != nil || n <= 0 {
				return
			}
			binary.BigEndian.PutUint16(frame[:2], uint16(n))
			if _, err = pipe.Write(frame[:n+2]); err != nil {
				return
			}
		}
	}()
	receive(pipe, dev, len(options.Inet6Address) > 0)
	// A read in either direction can be pending. Close both sides and wait
	// for the worker before admitting another session.
	pipe.Close()
	closeAdapter()
	<-done
}

func receive(r io.Reader, w io.Writer, ipv6 bool) {
	var length [2]byte
	buf := make([]byte, 65535)
	for {
		if _, err := io.ReadFull(r, length[:]); err != nil {
			return
		}
		n := int(binary.BigEndian.Uint16(length[:]))
		if n < 20 {
			return
		}
		pkt := buf[:n]
		if _, err := io.ReadFull(r, pkt); err != nil {
			return
		}
		switch pkt[0] >> 4 {
		case 4:
			h := int(pkt[0]&15) * 4
			if h < 20 || h > n || int(binary.BigEndian.Uint16(pkt[2:4])) != n {
				return
			}
		case 6:
			if !ipv6 || n < 40 || int(binary.BigEndian.Uint16(pkt[4:6]))+40 != n {
				return
			}
		default:
			return
		}
		if _, err := w.Write(pkt); err != nil {
			return
		}
	}
}
