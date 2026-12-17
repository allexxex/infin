//go:build !infin_router

package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

type labModule struct {
	Label   string `json:"label"`
	Enabled bool   `json:"enabled"`
	Content string `json:"content"`
}
type labSpec struct {
	Origin  string            `json:"origin"`
	Modules []labModule       `json:"modules"`
	Scripts map[string]string `json:"scripts"`
	Listen  bool              `json:"listen"`
}
type labPlan struct {
	origin  string
	rules   []labRule
	scripts []labHook
	panels  []labPanel
	sources []string
}
type labRule struct {
	origin                 string
	category, kind, action string
	re, replace            *regexp.Regexp
	key, value             string
	body                   []byte
	status                 int
	headers                http.Header
}
type labHook struct {
	name, kind, code, path, argument, event string
	regex                                   *regexp.Regexp
	body                                    bool
	schedule                                []string
}
type labPanel struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Content string `json:"content"`
	Style   string `json:"style"`
	Script  string `json:"script,omitempty"`
	Period  int    `json:"period,omitempty"`
}

var errModule = errors.New("模块语法或参数不受支持")
var labFilename = regexp.MustCompile(`^[A-Za-z0-9][a-zA-Z0-9_.-]{0,62}\.js$`)

func regexLab(s string) (*regexp.Regexp, error) {
	if s == "" || len(s) > 1024 {
		return nil, errModule
	}
	r, e := regexp.Compile(s)
	if e != nil {
		return nil, errModule
	}
	return r, nil
}
func headerLab(name string) bool {
	k := http.CanonicalHeaderKey(name)
	if len(k) > 64 || k == "" {
		return false
	}
	for _, ch := range k {
		if !(ch == '-' || ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9') {
			return false
		}
	}
	switch k {
	case "Accept", "Accept-Language", "Content-Type", "Content-Language", "Cache-Control", "Dnt", "User-Agent", "Date", "Pragma", "Expires", "Etag", "Last-Modified", "Vary":
		return true
	}
	return strings.HasPrefix(k, "X-Lab-") || strings.HasPrefix(k, "X-Debug-")
}
func labWords(line string, comma bool) ([]string, error) {
	var words []string
	var b strings.Builder
	var quote byte
	start := false
	for i := 0; i < len(line); i++ {
		v := line[i]
		if quote != 0 {
			if v == quote {
				quote = 0
				continue
			}
			if v == '\\' && i+1 < len(line) && (line[i+1] == quote || line[i+1] == '\\') {
				i++
				v = line[i]
			}
		} else if v == '\'' || v == '"' {
			start = true
			quote = v
			continue
		} else if comma && v == ',' || !comma && (v == ' ' || v == '\t') {
			if start {
				words = append(words, strings.TrimSpace(b.String()))
				b.Reset()
				start = false
			}
			continue
		}
		b.WriteByte(v)
		start = true
	}
	if quote != 0 {
		return nil, errModule
	}
	if start {
		words = append(words, strings.TrimSpace(b.String()))
	}
	if len(words) > 40 {
		return nil, errModule
	}
	return words, nil
}
func labOptions(words []string, keys string) (map[string]string, error) {
	opts := map[string]string{}
	for _, field := range words {
		k, v, ok := strings.Cut(field, "=")
		k = strings.TrimSpace(k)
		if _, found := opts[k]; found || !ok || k == "" || strings.Contains(k, " ") || !strings.Contains(" "+keys+" ", " "+k+" ") {
			return nil, errModule
		}
		opts[k] = strings.TrimSpace(v)
	}
	return opts, nil
}
func (p *labPlan) parseRewrite(cat, line, location string) error {
	args, e := labWords(line, false)
	if e != nil || len(args) < 2 {
		return errModule
	}
	r := labRule{origin: location, category: cat}
	switch cat {
	case "url rewrite":
		if len(args) != 3 {
			return errModule
		}
		r.re, e = regexLab(args[0])
		r.value = args[1]
		r.action = args[2]
		switch r.action {
		case "header", "302", "307", "reject", "reject-200", "reject-blank":
		default:
			return errModule
		}
	case "header rewrite", "body rewrite":
		if len(args) < 4 || args[0] != "http-request" && args[0] != "http-response" {
			return errModule
		}
		r.kind = args[0]
		r.re, e = regexLab(args[1])
		r.action = args[2]
		if cat == "header rewrite" {
			r.key = http.CanonicalHeaderKey(args[3])
			if !headerLab(r.key) && !(r.action == "header-del" && (r.key == "Cookie" || r.key == "Authorization" || r.key == "Set-Cookie")) {
				return errors.New("不允许改写凭据、转发信息或传输控制字段")
			}
			switch r.action {
			case "header-del":
				if len(args) != 4 {
					return errModule
				}
			case "header-add", "header-replace", "header-set":
				if len(args) != 5 {
					return errModule
				}
				r.value = args[4]
			case "header-replace-regex":
				if len(args) != 6 {
					return errModule
				}
				var err error
				r.replace, err = regexLab(args[4])
				if err != nil {
					return err
				}
				r.value = args[5]
			default:
				return errModule
			}
		} else {
			switch r.action {
			case "regex", "replace", "replace-regex":
				if len(args) != 5 {
					return errModule
				}
				if r.action == "replace" {
					args[3] = regexp.QuoteMeta(args[3])
				}
				var err error
				r.replace, err = regexLab(args[3])
				if err != nil {
					return err
				}
				r.value = args[4]
			default:
				return errModule
			}
		}
	case "map local":
		r.re, e = regexLab(args[0])
		opts, err := labOptions(args[1:], "data-type data status-code header")
		if err != nil {
			return err
		}
		r.status = 200
		if code := opts["status-code"]; code != "" {
			r.status, err = strconv.Atoi(code)
			if err != nil || r.status < 200 || r.status > 599 {
				return errModule
			}
		}
		r.headers = make(http.Header)
		for _, kv := range strings.Split(opts["header"], "|") {
			if kv == "" {
				continue
			}
			k, v, found := strings.Cut(kv, ":")
			if !found || !headerLab(k) {
				return errModule
			}
			r.headers.Add(k, strings.TrimSpace(v))
		}
		switch opts["data-type"] {
		case "text":
			r.body = []byte(opts["data"])
		case "base64":
			r.body, err = base64.StdEncoding.DecodeString(opts["data"])
			if err != nil {
				return errModule
			}
		case "tiny-gif":
			r.body, _ = base64.StdEncoding.DecodeString("R0lGODlhAQABAIAAAAAAAP///ywAAAAAAQABAAACAUwAOw==")
			r.headers.Set("Content-Type", "image/gif")
		default:
			return errors.New("只支持内联文本、Base64 和 tiny-gif，未读取本地或远程文件")
		}
		if r.headers.Get("Content-Type") == "" {
			r.headers.Set("Content-Type", "text/plain; charset=utf-8")
		}
	default:
		return errModule
	}
	if e != nil || len(r.value) > 2048 {
		return errModule
	}
	p.rules = append(p.rules, r)
	return nil
}

func labCron(expr string) ([]string, error) {
	parts := strings.Fields(expr)
	if len(parts) != 5 {
		return nil, errModule
	}
	mins := []int{0, 0, 1, 1, 0}
	maxs := []int{59, 23, 31, 12, 6}
	for i, v := range parts {
		if v == "*" {
			continue
		}
		interval := strings.HasPrefix(v, "*/")
		number, e := strconv.Atoi(strings.TrimPrefix(v, "*/"))
		if e != nil || number < mins[i] || number > maxs[i] || interval && number == 0 {
			return nil, errModule
		}
	}
	return parts, nil
}
func (p *labPlan) parseHook(cat, line string, spec labSpec) error {
	id, optsText, ok := strings.Cut(line, "=")
	id = strings.TrimSpace(id)
	if !ok || id == "" || len(id) > 96 || strings.ContainsAny(id, "\r\n\t\x00") {
		return errModule
	}
	args, err := labWords(optsText, true)
	if err != nil {
		return err
	}
	if cat == "panel" {
		opts, e := labOptions(args, "title content style script-name update-interval")
		if e != nil {
			return e
		}
		panel := labPanel{ID: id, Title: opts["title"], Content: strings.ReplaceAll(opts["content"], `\n`, "\n"), Style: opts["style"], Script: opts["script-name"]}
		switch panel.Style {
		case "", "good", "info", "alert", "error":
		default:
			return errModule
		}
		if panel.Script == "" && panel.Title == "" || len(panel.Title) > 200 || len(panel.Content) > 2048 {
			return errModule
		}
		if opts["update-interval"] != "" {
			panel.Period, e = strconv.Atoi(opts["update-interval"])
			if e != nil || panel.Period < 10 || panel.Period > 86400 {
				return errModule
			}
		}
		for _, prev := range p.panels {
			if prev.ID == panel.ID {
				return errors.New("面板名称重复")
			}
		}
		p.panels = append(p.panels, panel)
		return nil
	}
	opts, e := labOptions(args, "type pattern script-path requires-body argument event-name cronexp timeout")
	if e != nil {
		return e
	}
	h := labHook{name: id, kind: opts["type"], path: opts["script-path"], argument: opts["argument"], event: opts["event-name"]}
	if !labFilename.MatchString(h.path) || spec.Scripts[h.path] == "" {
		return errors.New("请手动载入同名本地 JS。不会读取网址或系统路径")
	}
	h.code = spec.Scripts[h.path]
	switch opts["requires-body"] {
	case "true", "1":
		h.body = true
	case "", "false", "0":
	default:
		return errModule
	}
	if opts["timeout"] != "" {
		n, e := strconv.Atoi(opts["timeout"])
		if e != nil || n < 1 || n > 120 {
			return errModule
		}
	}
	switch h.kind {
	case "http-request", "http-response":
		h.regex, e = regexLab(opts["pattern"])
		if e != nil {
			return e
		}
	case "generic", "panel":
	case "event":
		switch h.event {
		case "network-changed", "lab-started", "request-finished":
		default:
			return errModule
		}
	case "cron":
		h.schedule, e = labCron(opts["cronexp"])
		if e != nil {
			return e
		}
	default:
		return errors.New("脚本类型不受支持")
	}
	for _, prev := range p.scripts {
		if prev.name == h.name {
			return errors.New("脚本名称重复")
		}
	}
	p.scripts = append(p.scripts, h)
	return nil
}

func parseLab(ctx context.Context, spec labSpec) (*labPlan, error) {
	if len(spec.Modules) > 12 || len(spec.Scripts) > 12 {
		return nil, errors.New("最多同时使用 12 个模块和 12 个脚本文件")
	}
	p := &labPlan{origin: spec.Origin}
	total := 0
	for index, file := range spec.Modules {
		if !file.Enabled {
			continue
		}
		total += len(file.Content)
		if total > 1<<20 || !utf8.ValidString(file.Content) || strings.ContainsRune(file.Content, 0) {
			return nil, errors.New("启用的模块内容须为 1 MiB 以内的 UTF-8")
		}
		section := ""
		for no, s := range strings.Split(strings.TrimPrefix(file.Content, "\uFEFF"), "\n") {
			s = strings.TrimSpace(s)
			if s == "" || s[0] == '#' || s[0] == ';' || strings.HasPrefix(s, "//") {
				continue
			}
			loc := fmt.Sprintf("模块 %d · 第 %d 行", index+1, no+1)
			if s[0] == '[' && s[len(s)-1] == ']' {
				section = strings.ToLower(strings.TrimSpace(s[1 : len(s)-1]))
				switch section {
				case "url rewrite", "header rewrite", "body rewrite", "map local", "script", "panel":
				default:
					return nil, fmt.Errorf("%s · 仅允许调试模块中的改写、脚本和面板段", loc)
				}
				continue
			}
			var e error
			if section == "script" || section == "panel" {
				e = p.parseHook(section, s, spec)
			} else {
				e = p.parseRewrite(section, s, loc)
			}
			if e != nil {
				return nil, fmt.Errorf("%s · %w", loc, e)
			}
			if len(p.rules) > 128 || len(p.scripts) > 16 || len(p.panels) > 12 {
				return nil, errors.New("单次会话最多 128 条改写、16 个脚本触发器和 12 个面板")
			}
		}
		p.sources = append(p.sources, fmt.Sprintf("模块 %d", index+1))
	}
	checked := map[string]bool{}
	for _, h := range p.scripts {
		if checked[h.path] {
			continue
		}
		if _, e := runLabScript(ctx, scriptInput{Code: h.code, TestOnly: true}); e != nil {
			return nil, e
		}
		checked[h.path] = true
	}
	for _, panel := range p.panels {
		if panel.Script == "" {
			continue
		}
		found := false
		for _, hook := range p.scripts {
			if hook.name == panel.Script && (hook.kind == "generic" || hook.kind == "panel") {
				found = true
				break
			}
		}
		if !found {
			return nil, errors.New("面板需要同名的 generic 或 panel 脚本")
		}
	}
	return p, nil
}

// Bound match count and expansion before allocating. For example a global
// zero-width expression must not turn small input into an unbounded output.
func labReplace(re *regexp.Regexp, input, value string, limit int) (string, error) {
	raw := []byte(input)
	hits := re.FindAllSubmatchIndex(raw, 1025)
	if len(hits) > 1024 {
		return "", errModule
	}
	var buffer bytes.Buffer
	start := 0
	for _, at := range hits {
		if len(value) > 2048 || len(value)+len(raw) > 2*labBodyMax {
			return "", errModule
		}
		if strings.Count(value, "$") > 16 {
			return "", errModule
		}
		part := re.Expand(nil, []byte(value), raw, at)
		if buffer.Len()+at[0]-start+len(part) > limit {
			return "", errModule
		}
		buffer.Write(raw[start:at[0]])
		buffer.Write(part)
		start = at[1]
	}
	if buffer.Len()+len(raw)-start > limit {
		return "", errModule
	}
	buffer.Write(raw[start:])
	return buffer.String(), nil
}
