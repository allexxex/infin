//go:build !infin_router

// SPDX-License-Identifier: GPL-3.0-or-later
package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

// Only pre-issued leaf certificates and the public root survive startup.
// There is no key import, key export, OS trust-store integration or on-demand
// signing service. Each leaf is valid for exactly one explicitly approved DNS name.
type httpsDebugIdentity struct {
	certificates map[string]tls.Certificate
	pins         map[string]string
	publicPEM    string
	fingerprint  string
}

var errHTTPSDebugDomain = errors.New("仅支持 1–8 个完整公网域名，不含端口、网址、IP 或通配符")

func httpsDebugDomain(input string) (string, bool) {
	// Wire format is ASCII. Accept explicit A-labels for international hosts.
	for _, b := range input {
		if b > 127 {
			return "", false
		}
	}
	host := strings.ToLower(input)
	if len(host) > 253 || !validSubscription(&url.URL{Scheme: "https", Host: host}) {
		return "", false
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return "", false
	}
	parts := strings.Split(host, ".")
	for _, part := range parts {
		if part == "" || len(part) > 63 || part[0] == '-' || part[len(part)-1] == '-' {
			return "", false
		}
		for _, c := range part {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return "", false
			}
		}
	}
	// Exclude numeric / legacy IPv4 spellings. ICANN TLDs use ASCII letters
	// or an explicit xn-- A-label.
	tld := parts[len(parts)-1]
	if len(tld) < 2 || (!strings.HasPrefix(tld, "xn--") && strings.Trim(tld, "abcdefghijklmnopqrstuvwxyz") != "") {
		return "", false
	}
	return host, true
}

func newHTTPSDebugIdentity(targets []string, expires time.Time) (*httpsDebugIdentity, error) {
	start := time.Now().Add(-time.Minute)
	generate := func() (*ecdsa.PrivateKey, error) { return ecdsa.GenerateKey(elliptic.P256(), rand.Reader) }
	key, err := generate()
	if err != nil {
		return nil, err
	}
	issuer := &x509.Certificate{
		Subject:   pkix.Name{CommonName: "infin temporary local debugging " + randomToken()[:12]},
		NotBefore: start, NotAfter: expires, IsCA: true, BasicConstraintsValid: true, MaxPathLenZero: true,
		KeyUsage: x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		PermittedDNSDomainsCritical: true, PermittedDNSDomains: targets,
	}
	raw, err := x509.CreateCertificate(rand.Reader, issuer, issuer, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}
	root, err := x509.ParseCertificate(raw)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(raw)
	id := &httpsDebugIdentity{
		certificates: make(map[string]tls.Certificate, len(targets)),
		pins:         make(map[string]string, len(targets)),
		publicPEM:    string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: raw})),
		fingerprint:  strings.ToUpper(hex.EncodeToString(digest[:])),
	}
	for _, host := range targets {
		leafKey, err := generate()
		if err != nil {
			return nil, err
		}
		leaf := &x509.Certificate{
			DNSNames: []string{host}, NotBefore: start, NotAfter: expires,
			BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature,
			ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		}
		cert, err := x509.CreateCertificate(rand.Reader, leaf, root, &leafKey.PublicKey, key)
		if err != nil {
			return nil, err
		}
		spki, err := x509.MarshalPKIXPublicKey(&leafKey.PublicKey)
		if err != nil {
			return nil, err
		}
		hash := sha256.Sum256(spki)
		id.pins[host] = "sha256//" + base64.StdEncoding.EncodeToString(hash[:])
		id.certificates[host] = tls.Certificate{Certificate: [][]byte{cert}, PrivateKey: leafKey}
	}
	return id, nil
}

func (id *httpsDebugIdentity) config(host string) *tls.Config {
	return &tls.Config{
		MinVersion:             tls.VersionTLS12,
		SessionTicketsDisabled: true,
		NextProtos:             []string{"http/1.1"},
		GetCertificate: func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
			cert, ok := id.certificates[host]
			if !ok || !strings.EqualFold(hello.ServerName, host) {
				return nil, errHTTPSDebugDomain
			}
			return &cert, nil
		},
	}
}
