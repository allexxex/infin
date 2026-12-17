package main

// The mirror only ever passes validated bytes to the kernel. The key binds
// the file to both format and URL. An opaque conditional ETag is never used
// to establish trust, and the complete URL is never persisted here.
import (
	"bufio"
	"bytes"
	"compress/zlib"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

const ruleLimit = 16 << 20
const ruleCacheLimit = 96 << 20
const ruleHeader = 65536

type ruleStore struct {
	mu        sync.Mutex
	dir, core string
	epoch     uint64
	book      map[string]ruleStatus
	locks     [16]sync.Mutex
	slots     chan struct{}
}
type ruleStatus struct {
	Host      string `json:"host"`
	Tag       string `json:"tag,omitempty"`
	Format    string `json:"format"`
	SHA256    string `json:"sha256,omitempty"`
	Size      int    `json:"size"`
	ChangedAt int64  `json:"changedAt,omitempty"`
	Success   int64  `json:"at,omitempty"`
	Checked   int64  `json:"checked,omitempty"`
	Reason    string `json:"reason,omitempty"`
	Fallback  bool   `json:"fallback,omitempty"`
	Stored    bool   `json:"stored,omitempty"`
}
type ruleSnapshot struct {
	Status ruleStatus `json:"status"`
	ETag   string     `json:"etag,omitempty"`
	Body   []byte     `json:"-"`
}
type resourceFile struct {
	path    string
	size    int64
	changed time.Time
}

func (rs *ruleStore) init(base string) {
	if filepath.IsAbs(base) {
		rs.dir = filepath.Join(base, "infin", "rule-cache")
	}
}
func (rs *ruleStore) files() ([]resourceFile, int64) {
	if rs.dir == "" {
		return nil, 0
	}
	files, _ := os.ReadDir(rs.dir)
	var out []resourceFile
	var n int64
	for _, f := range files {
		if len(f.Name()) != 68 || !strings.HasSuffix(f.Name(), ".irc") {
			continue
		}
		if _, err := hex.DecodeString(f.Name()[:64]); err != nil {
			continue
		}
		if v, err := f.Info(); err == nil && v.Mode().IsRegular() {
			n += v.Size()
			out = append(out, resourceFile{filepath.Join(rs.dir, f.Name()), v.Size(), v.ModTime()})
		}
	}
	slices.SortFunc(out, func(a, b resourceFile) int { return a.changed.Compare(b.changed) })
	return out, n
}
func (rs *ruleStore) snapshot(remove bool) result {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	files, size := rs.files()
	if remove {
		rs.epoch++
		rs.book = nil
		for _, f := range files {
			_ = os.Remove(f.path)
		}
		files, size = rs.files()
	}
	rows := make([]ruleStatus, 0, len(rs.book))
	for _, v := range rs.book {
		rows = append(rows, v)
	}
	slices.SortFunc(rows, func(a, b ruleStatus) int { return strings.Compare(a.Tag, b.Tag) })
	return result{"ok": true, "entries": rows, "bytes": size, "files": len(files), "limit": ruleCacheLimit}
}
func ruleDigest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
func (rs *ruleStore) read(id string) (old ruleSnapshot) {
	if rs.dir == "" {
		return
	}
	path := filepath.Join(rs.dir, id+".irc")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > ruleLimit+2*ruleHeader {
		return
	}
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	enc, err := io.ReadAll(io.LimitReader(f, ruleLimit+2*ruleHeader+1))
	if err != nil || len(enc) > ruleLimit+2*ruleHeader {
		return
	}
	data, err := protectRules(rs.dir, enc, false)
	if err != nil || len(data) < 69 || string(data[:64]) != id {
		return
	}
	n := int(binary.BigEndian.Uint32(data[64:68]))
	if n < 1 || n > ruleHeader || len(data) <= n+68 {
		return
	}
	var snap ruleSnapshot
	if json.Unmarshal(data[68:68+n], &snap) != nil {
		return
	}
	snap.Body = data[68+n:]
	if len(snap.Body) > ruleLimit || len(snap.Body) != snap.Status.Size || ruleDigest(snap.Body) != snap.Status.SHA256 {
		return
	}
	return snap
}
func (rs *ruleStore) store(id string, snap ruleSnapshot) bool {
	if rs.dir == "" || os.MkdirAll(rs.dir, 0700) != nil {
		return false
	}
	meta, err := json.Marshal(snap)
	if err != nil || len(meta) > ruleHeader {
		return false
	}
	data := make([]byte, 68, 68+len(meta)+len(snap.Body))
	copy(data, id)
	binary.BigEndian.PutUint32(data[64:], uint32(len(meta)))
	data = append(append(data, meta...), snap.Body...)
	protected, err := protectRules(rs.dir, data, true)
	clear(data)
	if err != nil {
		return false
	}
	f, err := os.CreateTemp(rs.dir, ".rule-*")
	if err != nil {
		return false
	}
	defer os.Remove(f.Name())
	_, err = f.Write(protected)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err != nil || closeErr != nil {
		return false
	}
	path := filepath.Join(rs.dir, id+".irc")
	if os.Rename(f.Name(), path) != nil {
		return false
	}
	files, total := rs.files()
	for _, old := range files {
		if total <= ruleCacheLimit {
			break
		}
		if old.path != path && os.Remove(old.path) == nil {
			total -= old.size
			k := strings.TrimSuffix(filepath.Base(old.path), ".irc")
			if v, ok := rs.book[k]; ok {
				v.Stored = false
				rs.book[k] = v
			}
		}
	}
	return true
}
func (rs *ruleStore) verify(ctx context.Context, format string, body []byte) bool {
	if len(body) == 0 || len(body) > ruleLimit || rs.core == "" {
		return false
	}
	// Refuse empty lists, unbounded decompression, broken checksums or malformed
	// input before asking the chosen runtime to parse all the rule expressions.
	switch format {
	case "source":
		var file struct {
			Rules []json.RawMessage `json:"rules"`
		}
		if json.Unmarshal(body, &file) != nil || len(file.Rules) == 0 || len(file.Rules) > 250000 {
			return false
		}
	case "binary":
		if len(body) < 6 || string(body[:3]) != "SRS" {
			return false
		}
		stream, err := zlib.NewReader(bytes.NewReader(body[4:]))
		if err != nil {
			return false
		}
		defer stream.Close()
		b := bufio.NewReader(stream)
		count, e := binary.ReadUvarint(b)
		if e != nil || count == 0 || count > 250000 {
			return false
		}
		if n, e := io.Copy(io.Discard, io.LimitReader(b, 64<<20+1)); e != nil || n > 64<<20 {
			return false
		}
	default:
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, rs.core, "rule-set", "match", "--format", format, "stdin", "infin-validation.invalid")
	cmd.Stdin = bytes.NewReader(body)
	cmd.Env = append(os.Environ(), "GOMEMLIMIT=96MiB")
	cmd.WaitDelay = time.Second
	return cmd.Run() == nil
}

var errRulesSource = errors.New("暂时无法取得有效规则集")

func (rs *ruleStore) refresh(ctx context.Context, client *http.Client, link, format, tag string) (ruleSnapshot, error) {
	id := ruleDigest([]byte(format + "\x00" + link))
	lock := &rs.locks[int(id[0])%len(rs.locks)]
	lock.Lock()
	defer lock.Unlock()
	rs.mu.Lock()
	if rs.slots == nil {
		rs.slots = make(chan struct{}, 3)
	}
	slots, epoch := rs.slots, rs.epoch
	rs.mu.Unlock()
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
	case <-ctx.Done():
		return ruleSnapshot{}, ctx.Err()
	}
	old := rs.read(id)
	if old.Body != nil && !rs.verify(ctx, format, old.Body) {
		old = ruleSnapshot{}
	}
	u, err := url.Parse(link)
	if err != nil || !validSubscription(u) {
		return ruleSnapshot{}, errRulesSource
	}
	next := old
	if strings.Contains(tag, "://") || len(tag) > 192 {
		tag = ""
	}
	next.Status.Host = u.Host
	next.Status.Format = format
	next.Status.Tag = tag
	next.Status.Checked = time.Now().UnixMilli()
	next.Status.Reason = ""
	next.Status.Fallback = false
	next.Status.Stored = old.Body != nil
	func() {
		budget := 14 * time.Second
		if old.Body != nil {
			budget = 3500 * time.Millisecond
		}
		requestCtx, cancel := context.WithTimeout(ctx, budget)
		defer cancel()
		req, e := http.NewRequestWithContext(requestCtx, "GET", link, nil)
		if e != nil {
			next.Status.Reason = "地址无效"
			return
		}
		if old.ETag != "" {
			req.Header.Set("If-None-Match", old.ETag)
		}
		res, e := client.Do(req)
		if e != nil {
			next.Status.Reason = "连接失败或超时"
			return
		}
		defer res.Body.Close()
		if res.StatusCode == 304 && old.Body != nil && old.ETag != "" {
			return
		}
		if res.StatusCode != 200 {
			next.Status.Reason = "来源未返回有效内容"
			return
		}
		if res.ContentLength > ruleLimit {
			next.Status.Reason = "文件太大"
			return
		}
		data, e := io.ReadAll(io.LimitReader(res.Body, ruleLimit+1))
		if e != nil || len(data) == 0 || len(data) > ruleLimit {
			next.Status.Reason = "下载不完整"
			return
		}
		digest := ruleDigest(data)
		if digest != old.Status.SHA256 {
			if !rs.verify(ctx, format, data) {
				next.Status.Reason = "内核校验未通过"
				return
			}
			next.Body = data
			next.Status.ChangedAt = time.Now().UnixMilli()
			next.Status.Size = len(data)
			next.Status.SHA256 = digest
		}
		next.ETag = res.Header.Get("ETag")
		if len(next.ETag) > 1024 || strings.ContainsAny(next.ETag, "\n\r\x00") {
			next.ETag = ""
		}
	}()
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if ctx.Err() != nil || rs.epoch != epoch {
		return ruleSnapshot{}, errRulesSource
	}
	if next.Status.Reason == "" {
		next.Status.Success = time.Now().UnixMilli()
		next.Status.Stored = rs.store(id, next)
	} else {
		next.Status.Fallback = old.Body != nil
	}
	if rs.book == nil || len(rs.book) > 384 {
		rs.book = make(map[string]ruleStatus)
	}
	rs.book[id] = next.Status
	if next.Body == nil {
		return ruleSnapshot{}, errRulesSource
	}
	return next, nil
}
