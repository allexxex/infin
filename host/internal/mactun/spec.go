// Package mactun contains the narrowly scoped network settings shared by
// the desktop client and its one-shot macOS adapter helper.
package mactun

import (
	"errors"
	"fmt"
	"strconv"
)

type Spec struct {
	MTU  int
	IPv6 bool
}

// Fixed eight-byte protocol. No paths, commands, profile bytes or secrets.
func (s Spec) Request() [8]byte {
	return s.ServiceRequest(false)
}

func (s Spec) ServiceRequest(dns bool) [8]byte {
	b := [8]byte{'I', 'N', 'F', 1, 0, 0, byte(s.MTU >> 8), byte(s.MTU)}
	if s.IPv6 {
		b[5] = 1
	}
	if dns {
		b[5] |= 2
	}
	return b
}

func Parse(mtu, family string) (Spec, error) {
	n, err := strconv.Atoi(mtu)
	if err != nil || n < 1280 || n > 9000 || strconv.Itoa(n) != mtu || (family != "4" && family != "46") {
		return Spec{}, errors.New("Mac TUN 的 MTU 或地址族无效")
	}
	return Spec{n, family == "46"}, nil
}
func (s Spec) Family() string {
	if s.IPv6 {
		return "46"
	}
	return "4"
}

// Only the fixed addresses used by the desktop policy editor can cross
// the authorization boundary. Never pass a user-supplied command or path.
func Desktop(rows []any) (Spec, error) {
	var spec Spec
	for _, item := range rows {
		row, _ := item.(map[string]any)
		if row["type"] != "tun" {
			continue
		}
		addresses, _ := row["address"].([]any)
		if spec.MTU != 0 || len(addresses) < 1 || len(addresses) > 2 || addresses[0] != "172.19.0.1/30" || (len(addresses) == 2 && addresses[1] != "fdfe:dcba:9876::1/126") || row["auto_route"] != true {
			return Spec{}, errors.New("Mac TUN 仅支持一个使用默认地址和自动路由的虚拟网卡")
		}
		for k := range row {
			switch k {
			case "type", "tag", "address", "stack", "auto_route", "mtu", "dns_mode", "strict_route":
			default:
				return Spec{}, errors.New("Mac TUN 不支持自定义网卡和路由参数")
			}
		}
		if row["strict_route"] == true {
			return Spec{}, errors.New("Mac 试用版暂不支持严格路由，请在网络设置中关闭后再开启 TUN")
		}
		family := "4"
		if len(addresses) == 2 {
			family = "46"
		}
		var err error
		spec, err = Parse(fmt.Sprint(row["mtu"]), family)
		if err != nil {
			return Spec{}, err
		}
	}
	if spec.MTU == 0 {
		return Spec{}, errors.New("没有有效的 TUN 入站")
	}
	return spec, nil
}

func ValidName(name string) bool {
	if len(name) < 5 || len(name) > 14 || name[:4] != "utun" {
		return false
	}
	n, err := strconv.ParseUint(name[4:], 10, 32)
	return err == nil && strconv.FormatUint(n, 10) == name[4:]
}

// Bind only to the newly allocated utun. Do not delete, replace or flush
// routes owned by a VPN, and never change a system proxy or DNS service.
func (s Spec) Configure(name string, run func(string, ...string) bool) string {
	if !ValidName(name) || s.MTU < 1280 || s.MTU > 9000 {
		return "adapter"
	}
	if !run("/sbin/ifconfig", name, "inet", "172.19.0.1", "172.19.0.1", "netmask", "255.255.255.252", "mtu", strconv.Itoa(s.MTU), "up") {
		return "address"
	}
	if s.IPv6 && !run("/sbin/ifconfig", name, "inet6", "fdfe:dcba:9876::1", "prefixlen", "126", "alias") {
		return "ipv6"
	}
	for _, prefix := range RoutePrefixes(s.IPv6) {
		family, gateway, failure := "-net", IPv4Peer, "route"
		if prefix.Addr().Is6() {
			family, gateway, failure = "-inet6", IPv6Peer, "route6"
		}
		if !run("/sbin/route", "-n", "add", family, prefix.String(), gateway, "-ifp", name) {
			return failure
		}
	}
	return "ready"
}
