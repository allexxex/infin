// SPDX-License-Identifier: GPL-3.0-or-later
// Package meshwire carries complete WireGuard datagrams between one relay
// and one local WireGuard endpoint. The relay never knows the WireGuard keys.
package meshwire

import (
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"io"
	"math/big"
	"net"
	"net/netip"
	"strings"
	"time"
)

const (
	protocol    = "infin-mesh/1"
	AuthTimeout = 6 * time.Second
)

var (
	ErrCode     = errors.New("invalid relay invitation")
	ErrIdentity = errors.New("relay identity mismatch")
	ErrDenied   = errors.New("relay authentication failed")
)

type Invitation struct {
	Address netip.AddrPort
	pin     [32]byte
	auth    [32]byte
}

func validAddress(a netip.AddrPort) bool {
	ip := a.Addr()
	return ip.Is4() && a.Port() >= 1024 && (ip.IsLoopback() || ip.IsGlobalUnicast() && !ip.IsPrivate())
}

func Parse(code string) (Invitation, error) {
	if len(code) > 160 {
		return Invitation{}, ErrCode
	}
	fields := strings.Split(strings.TrimSpace(code), ":")
	if len(fields) != 5 || fields[0] != "infin1" {
		return Invitation{}, ErrCode
	}
	addr, err := netip.ParseAddrPort(fields[1] + ":" + fields[2])
	if err != nil || !validAddress(addr) || addr.String() != fields[1]+":"+fields[2] {
		return Invitation{}, ErrCode
	}
	out := Invitation{Address: addr}
	for i, field := range []*[32]byte{&out.pin, &out.auth} {
		decoded, err := base64.RawURLEncoding.Strict().DecodeString(fields[i+3])
		if err != nil || len(decoded) != 32 || len(fields[i+3]) != 43 {
			return Invitation{}, ErrCode
		}
		copy(field[:], decoded)
	}
	return out, nil
}

// Credentials stores independent transport identity and gateway authentication
// keys. Only the public pin and the authentication token are in the invitation.
type Credentials struct {
	config *tls.Config
	pin    [32]byte
	auth   [32]byte
}

func NewCredentials(seed []byte) (*Credentials, error) {
	if len(seed) != 64 {
		return nil, ErrCode
	}
	private := ed25519.NewKeyFromSeed(seed[:32])
	pub := private.Public().(ed25519.PublicKey)
	now := time.Now()
	cert := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: now.Add(-5 * time.Minute), NotAfter: now.AddDate(1, 0, 0), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	raw, err := x509.CreateCertificate(rand.Reader, cert, cert, pub, private)
	if err != nil {
		return nil, err
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS13, NextProtos: []string{protocol}, SessionTicketsDisabled: true,
		Certificates: []tls.Certificate{{Certificate: [][]byte{raw}, PrivateKey: private}}}
	return &Credentials{config: cfg, pin: sha256.Sum256(pub), auth: [32]byte(seed[32:])}, nil
}
func (c *Credentials) Invitation(addr netip.AddrPort) (string, error) {
	if !validAddress(addr) {
		return "", ErrCode
	}
	enc := base64.RawURLEncoding.EncodeToString
	return "infin1:" + addr.String() + ":" + enc(c.pin[:]) + ":" + enc(c.auth[:]), nil
}

func proof(s *tls.Conn, key [32]byte) ([]byte, error) {
	state := s.ConnectionState()
	if state.NegotiatedProtocol != protocol {
		return nil, ErrDenied
	}
	// A captured proof is useless on any other TLS connection.
	binding, err := state.ExportKeyingMaterial("EXPORTER-infin-mesh-login-v1", nil, 32)
	if err != nil {
		return nil, err
	}
	mac := hmac.New(sha256.New, key[:])
	mac.Write(binding)
	return mac.Sum(nil), nil
}

func (inv Invitation) connect(ctx context.Context) (*tls.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, AuthTimeout)
	defer cancel()
	cfg := &tls.Config{
		MinVersion: tls.VersionTLS13, NextProtos: []string{protocol},
		// This single-purpose link has no public CA or DNS name. Authenticate
		// the exact Ed25519 key from the invitation before sending a proof.
		InsecureSkipVerify: true,
		VerifyConnection: func(s tls.ConnectionState) error {
			if len(s.PeerCertificates) != 1 {
				return ErrIdentity
			}
			cert := s.PeerCertificates[0]
			pub, ok := cert.PublicKey.(ed25519.PublicKey)
			if !ok || sha256.Sum256(pub) != inv.pin || time.Now().Before(cert.NotBefore) || time.Now().After(cert.NotAfter) {
				return ErrIdentity
			}
			return nil
		},
	}
	d := tls.Dialer{Config: cfg}
	raw, err := d.DialContext(ctx, "tcp4", inv.Address.String())
	if err != nil {
		return nil, err
	}
	s := raw.(*tls.Conn)
	undo := context.AfterFunc(ctx, func() { s.NetConn().Close() })
	defer undo()
	deadline, _ := ctx.Deadline()
	s.SetDeadline(deadline)
	data, err := proof(s, inv.auth)
	if err == nil {
		_, err = s.Write(data)
	}
	var ack [1]byte
	if err == nil {
		_, err = io.ReadFull(s, ack[:])
	}
	if err != nil || ack[0] != 1 {
		s.NetConn().Close()
		if err != nil {
			return nil, err
		}
		return nil, ErrDenied
	}
	s.SetDeadline(time.Time{})
	return s, nil
}

func (c *Credentials) authenticate(ctx context.Context, raw net.Conn) (*tls.Conn, error) {
	raw.SetDeadline(time.Now().Add(AuthTimeout))
	s := tls.Server(raw, c.config)
	if err := s.HandshakeContext(ctx); err != nil {
		return nil, err
	}
	want, err := proof(s, c.auth)
	if err != nil {
		return nil, err
	}
	var got [32]byte
	if _, err = io.ReadFull(s, got[:]); err != nil {
		return nil, err
	}
	if !hmac.Equal(want, got[:]) {
		s.Write([]byte{0})
		return nil, ErrDenied
	}
	s.SetDeadline(time.Time{})
	return s, nil
}
