//go:build !infin_router

package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type dnsCheck struct {
	Kind            string
	Name            string
	Type            string
	SubscriptionDoH bool
}

var dnsLabel = regexp.MustCompile("^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$")

func plainDNSName(name string) bool {
	if name == "" || len(name) > 253 {
		return false
	}
	if _, err := netip.ParseAddr(name); err == nil {
		return false
	}
	for _, label := range strings.Split(name, ".") {
		if !dnsLabel.MatchString(label) {
			return false
		}
	}
	return true
}

type dnsObservation struct {
	Resolver          string
	Answers           []netip.Addr
	Status            int
	Virtual, Restored bool
}

func (t *target) observeDNS(ctx context.Context, name, kind string) (dnsObservation, error) {
	payload, _ := json.Marshal(map[string]string{"name": name, "type": kind})
	b, e := t.call(ctx, http.MethodPost, "/infin/dns", payload)
	var info dnsObservation
	if e != nil || json.Unmarshal(b, &info) != nil {
		return dnsObservation{}, errors.New("当前内核 DNS 查询失败，请核对解析方式和网络")
	}
	return info, nil
}

func diagnosticLookup(ctx context.Context, req dnsCheck, d subscriptionResolver, c *console) (result, error) {
	if req.Kind == "leak" {
		return diagnosticDNSLeak(ctx, req, d, c)
	}
	name := strings.ToLower(strings.TrimSuffix(req.Name, "."))
	if !plainDNSName(name) {
		return nil, errors.New("请仅输入域名，不包含完整链接、端口或凭据")
	}
	start := time.Now()
	changes := watchNetwork()
	defer changes.close()
	sample := observeNetwork()
	out := result{"ok": true, "kind": req.Kind, "network": sample.Key}
	switch req.Kind {
	case "subscription":
		if !validSubscription(&url.URL{Scheme: "https", Host: name}) {
			return nil, errUnsafe
		}
		ips, e := d.system(ctx, "ip", name)
		if e != nil || len(ips) == 0 {
			return nil, errors.New("系统解析订阅域名失败")
		}
		out["resolver"] = "system"
		clean, e := resolveSubscription(ctx, name, ips, req.SubscriptionDoH || subscriptionDoH, func(ctx context.Context, h string) ([]netip.Addr, error) {
			out["resolver"] = "cloudflare"
			out["virtual"] = true
			return d.doh(ctx, h)
		})
		if errors.Is(e, errFakeDNS) {
			out["virtual"] = true
			out["blocked"] = true
		} else if e != nil {
			return nil, e
		} else {
			if len(clean) > 16 {
				clean = clean[:16]
			}
			out["answers"] = clean
		}
	case "business":
		if req.SubscriptionDoH || req.Type != "A" && req.Type != "AAAA" {
			return nil, errors.New("请选择业务 DNS 记录类型")
		}
		p := c.current()
		if p == nil {
			return nil, errors.New("业务解析需要正在运行的内核")
		}
		var info dnsObservation
		if c.enhanced {
			var err error
			info, err = p.observeDNS(ctx, name, req.Type)
			if err != nil {
				return nil, err
			}
		} else {
			b, e := p.call(ctx, http.MethodGet, "/dns/query?name="+url.QueryEscape(name)+"&type="+req.Type, nil)
			var reply struct {
				Status int
				Answer []struct {
					Data string
					Type int
				}
			}
			if e != nil || json.Unmarshal(b, &reply) != nil {
				return nil, errors.New("当前内核未返回有效 DNS 响应")
			}
			info.Status = reply.Status
			info.Resolver = "internal"
			for _, a := range reply.Answer {
				if a.Type != 1 && a.Type != 28 {
					continue
				}
				if ip, e := netip.ParseAddr(a.Data); e == nil && len(info.Answers) < 16 {
					info.Answers = append(info.Answers, ip)
				}
			}
		}
		if c.current() != p {
			return nil, errCoreChanged
		}
		out["resolver"] = info.Resolver
		out["virtual"] = info.Virtual
		out["restored"] = info.Restored
		out["status"] = info.Status
		out["answers"] = info.Answers
	default:
		return nil, errors.New("请选择诊断范围")
	}
	if current := observeNetwork().Key; sample.Key != current || changes.changed() {
		return nil, errors.New("当前网络已变化，请重新诊断")
	}
	out["ms"] = time.Since(start).Milliseconds()
	return out, nil
}
func dnsCheckResolver(kind string) subscriptionResolver {
	if kind == "leak" {
		// Probe the system's DNS answers without a subscription fallback.
		return subscriptionResolver{system: lookupLeakRecords}
	}
	return defaultSubscriptionResolver()
}

func (s *server) serveDNSCheck(w http.ResponseWriter, r *http.Request) {
	var req dnsCheck
	if !decode(w, r, &req) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	response, err := diagnosticLookup(ctx, req, dnsCheckResolver(req.Kind), s.core)
	if err != nil {
		fail(w, 422, err.Error())
		return
	}
	reply(w, 200, response)
}
