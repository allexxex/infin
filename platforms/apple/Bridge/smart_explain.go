// Adapted from infin/host by sync.cjs. Keep private to the packet extension.
package tunnel

import (
	"errors"
	"net"
	"regexp"
	"strings"
	"time"
)

const maxExplainCandidates = 64

var explainLabel = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)

// Accept the host alone, as it would arrive at the SOCKS ingress. An IDN
// should already be in its ASCII form. Never parse a URL or resolve names.
func explainSite(host string) string {
	if host == "" || len(host) > 254 {
		return ""
	}
	if ip := net.ParseIP(host); ip != nil {
		return service(ip.String())
	}
	host = strings.TrimSuffix(host, ".")
	if len(host) > 253 {
		return ""
	}
	labels := strings.Split(host, ".")
	for _, label := range labels {
		if !explainLabel.MatchString(label) {
			return ""
		}
	}
	// Do not interpret malformed or abbreviated IPv4 as a DNS name.
	if strings.Trim(labels[len(labels)-1], "0123456789") == "" {
		return ""
	}
	return service(host)
}

// explain previews the initial order, before a first-use check or a dial.
// Only the chosen site's ranking is copied. No controls are expired, caches
// filled, checks started, decisions recorded, or exploration draws consumed.
func (e *engine) explain(network, host string) (result, error) {
	if e.plan.Type != "smart" || len(e.plan.Outbounds) == 0 {
		return nil, errors.New("请使用运行中的 Smart 策略组")
	}
	if network != "tcp" && network != "udp" {
		return nil, errors.New("协议须为 tcp 或 udp")
	}
	site := explainSite(host)
	if site == "" {
		return nil, errors.New("请输入纯域名或 IP 地址，不含协议、端口或路径，国际化域名请用 Punycode")
	}
	e.mu.Lock()
	now := time.Now()
	a := e.siteFor(network, site, now, false)
	as := e.networkFor(network, site, now, false)
	var out []string
	if e.exit != nil {
		out = e.exit.eligible(e.plan.Outbounds, network, exitFamilyFor(host), nil)
	} else {
		out = append(out, e.members(network)...)
	}
	ranking := e.smartRanks(network, site, now, a, as, out)
	explore := e.exploreIn[network] <= 0
	pin := e.pin
	if e.exit != nil {
		if len(e.exit.eligible([]string{pin}, "tcp", exitBoth, nil)) == 0 {
			pin = ""
		}
	}
	if !activeControl(e.pinEnd, now) {
		pin = ""
	}
	initial := e.initialStatus()
	e.mu.Unlock()

	// The plan and precomputed priority factors are immutable after setup.
	if len(out) == 0 {
		if e.exit != nil {
			return nil, errNoExit
		}
		return nil, errors.New("该 Smart 组的节点均不支持 UDP")
	}
	if _, ok := ranking.ranks[pin]; pin != "" && !ok {
		if e.exit != nil {
			return nil, errors.New("当前固定线路不支持该地址族，请恢复自动选择")
		}
		return nil, errors.New("当前固定的节点不支持 UDP，请恢复自动或改选支持 UDP 的节点")
	}
	selected, reason, end := ranking.choose(out, e.plan)
	uncertain := pin == "" && explore && end > 1
	switch {
	case pin != "":
		selected, reason = pin, "临时固定"
	case uncertain:
		reason = "可能尝试近优线路"
	case ranking.regular == 0:
		reason = "全部临时避开，按评分兜底"
	case ranking.ranks[selected].why == "该目标所有线路均无响应":
		reason = "该目标所有线路均无响应，保留建连回退"
	case ranking.ranks[selected].level > 0:
		reason = "暂无正常线路，按降级顺序兜底"
	case selected == ranking.member && reason == "首次择优":
		reason = "沿用站点线路"
	}
	promoteRoute(out, selected)
	n := min(len(out), maxExplainCandidates)
	rows := make([]result, 0, n)
	for _, name := range out[:n] {
		r := ranking.ranks[name]
		rows = append(rows, result{
			"name": name, "score": r.score, "known": r.known,
			"protocolKnown": r.protocolKnown, "tcpHint": r.tcpHint,
			"level": r.level, "reason": r.why, "siteMs": r.siteMs, "lossMs": r.lossMs, "quicMs": r.quicMs,
			"priority": e.priority[name], "eligible": pin == "" || pin == name,
		})
	}
	return result{
		"rescue": e.explainRescue(network, out, ranking.regular, pin, uncertain, end),
		"ok":     true, "group": e.plan.Tag, "site": site, "network": network,
		"chosen": selected, "reason": reason, "uncertain": uncertain,
		"candidates": rows, "total": len(out), "pinned": pin, "limited": ranking.limited,
		"evaluateBeforeUse": e.plan.EvaluateBeforeUse, "initialCheck": initial, "tolerance": e.plan.Tolerance,
	}, nil
}

// Mirror the start of chooseConnection and the UDP association loop.
// The first hedge timer is sampled after ordering, just as in a real dial.
// A second candidate alone does not imply permission to race it.
func (e *engine) explainRescue(network string, out []string, regular int, pin string, uncertain bool, end int) result {
	mode, next, alternatives := "single", "", 0
	var delay int64
	switch {
	case pin != "":
		mode = "pinned"
	case len(out) < 2:
	case uncertain:
		mode, alternatives = "explore", end-1
	case network == "udp":
		mode, next = "udp", out[1]
	case canHedgeNext(1, regular, len(out)):
		mode, next = "parallel", out[1]
		delay = e.hedgeDelay(out[0]).Round(time.Millisecond).Milliseconds()
	default:
		mode, next = "serial", out[1]
	}
	return result{"mode": mode, "next": next, "delayMs": delay, "alternatives": alternatives}
}
