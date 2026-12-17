// SPDX-License-Identifier: GPL-3.0-or-later
// One WireGuard gateway per relay. No public listeners without explicit -public.
package main

import (
	"context"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"infin.local/console/internal/meshwire"
)

// Keep a stable, independent identity per instance. Never take a secret on
// the command line. Restrictive permissions are required on Unix.
func credentials(path string) (*meshwire.Credentials, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	var seed [64]byte
	defer clear(seed[:])
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err == nil {
		rand.Read(seed[:])
		_, err = f.Write(seed[:])
		if err == nil {
			err = f.Sync()
		}
		closeErr := f.Close()
		if err != nil {
			return nil, err
		}
		if closeErr != nil {
			return nil, closeErr
		}
	} else if errors.Is(err, os.ErrExist) {
		meta, err := os.Lstat(path)
		if err != nil {
			return nil, err
		}
		if !meta.Mode().IsRegular() || meta.Size() != 64 || (runtime.GOOS != "windows" && meta.Mode().Perm()&0077 != 0) {
			return nil, errors.New("invalid or unprotected relay identity file")
		}
		f, err = os.Open(path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil || !os.SameFile(meta, info) {
			return nil, errors.New("identity file changed")
		}
		if _, err := io.ReadFull(f, seed[:]); err != nil {
			return nil, err
		}
	} else {
		return nil, err
	}
	return meshwire.NewCredentials(seed[:])
}

func execute(ctx context.Context, args []string, out, stderr io.Writer) error {
	flags := flag.NewFlagSet("infin-relay", flag.ContinueOnError)
	flags.SetOutput(stderr)
	pub := flags.String("public", "", "advertise a public IPv4:port and accept TCP + UDP on that port; default loopback only")
	file := flags.String("identity", "", "protected identity file, default user config directory")
	silent := flags.Bool("quiet", false, "do not print the private invitation (recommended for background service logs)")
	show := flags.Bool("code", false, "show private invitation and exit without opening sockets")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() > 0 || (*silent && *show) {
		return errors.New("invalid options")
	}
	addr := netip.MustParseAddrPort("127.0.0.1:51821")
	bind := addr
	if *pub != "" {
		v, err := netip.ParseAddrPort(*pub)
		if err != nil || v.Port() < 1024 || !v.Addr().Is4() || !v.Addr().IsGlobalUnicast() || v.Addr().IsPrivate() {
			return errors.New("-public requires a public IPv4:port (port >= 1024)")
		}
		addr = v
		bind = netip.AddrPortFrom(netip.IPv4Unspecified(), addr.Port())
	}
	if *file == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return err
		}
		*file = filepath.Join(base, "infin-relay", "identity.bin")
	}
	c, err := credentials(*file)
	if err != nil {
		return err
	}
	code, err := c.Invitation(addr)
	if err != nil {
		return err
	}
	if *show {
		_, err = fmt.Fprintln(out, code)
		return err
	}
	tcp, err := net.ListenTCP("tcp4", net.TCPAddrFromAddrPort(bind))
	if err != nil {
		return err
	}
	defer tcp.Close()
	udp, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(bind))
	if err != nil {
		return err
	}
	defer udp.Close()
	fmt.Fprintf(stderr, "infin relay · %v (TCP and UDP). Ctrl+C to stop.\n", addr)
	if *pub == "" {
		fmt.Fprintln(stderr, "Loopback test only. To accept external connections, specify -public <IPv4>:<port>.")
	}
	if !*silent && interactive(out) {
		fmt.Fprintln(stderr, "Private invitation for your infin gateway only. Never share it with clients.")
		fmt.Fprintln(out, code)
	} else if !*silent {
		fmt.Fprintln(stderr, "Invitation hidden on redirected output. Use -code in a private terminal.")
	}
	err = meshwire.Serve(ctx, c, tcp, udp)
	if errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}

func interactive(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := execute(ctx, os.Args[1:], os.Stdout, os.Stderr); err != nil && !errors.Is(err, flag.ErrHelp) {
		if !strings.HasPrefix(err.Error(), "flag provided") {
			fmt.Fprintln(os.Stderr, "infin relay:", err)
		}
		os.Exit(1)
	}
}
