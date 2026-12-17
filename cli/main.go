// infin controls a separately installed sing-box on headless Linux.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const version = "0.2.4"
const unit = "infin.service"
const usage = `∞  infin  ·  Linux 终端版

用法  infin <命令> [选项]

  status     查看本机核心、同一可执行文件的进程、配置和服务
  check      调用 sing-box 检查指定的配置文件
  run        前台运行，按 Ctrl+C 停止
  start      启动已有的 infin.service
  stop       停止已有的 infin.service
  restart    重启已有的 infin.service
  version    查看 infin 版本
  help       查看帮助

  --core PATH       sing-box 路径，默认从 PATH 查找
  --config FILE     配置文件，默认 /etc/sing-box/config.json
  --user            查询或控制当前用户的 systemd 服务
  --json            输出 JSON，适用于 status、check 和 version

示例  infin check --config ./config.json
      infin status --json
      infin run --core ./sing-box --config ./config.json

路径也可用 INFIN_CORE 和 INFIN_CONFIG 指定，命令行参数优先。
服务操作仅使用 infin.service 自身的启动参数。

Smart 动态策略请用同包的 infin-console 载入工作台导出的运行方案。
先校验，再运行。默认不启用系统代理或 TUN，无需桌面环境。
  ./infin-console --core ./sing-box --profile ./infin-runtime.json --check-profile
  ./infin-console --core ./sing-box --profile ./infin-runtime.json
`

type report struct {
	Version     string `json:"version"`
	Core        string `json:"core"`
	CoreVersion string `json:"core_version,omitempty"`
	Config      string `json:"config"`
	Readable    bool   `json:"config_readable"`
	PIDs        []int  `json:"core_pids"`
	Unit        string `json:"unit"`
	Scope       string `json:"scope"`
	State       string `json:"state"`
}

func main() { os.Exit(cli(os.Args[1:], os.Stdout, os.Stderr)) }

func env(key, fallback string) string {
	if s := os.Getenv(key); s != "" {
		return s
	}
	return fallback
}

func absoluteExecutable(name string) string {
	p, err := exec.LookPath(name)
	if err != nil {
		return ""
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return ""
	}
	return abs
}

func readable(name string) bool {
	s, err := os.Stat(name)
	if err != nil || !s.Mode().IsRegular() {
		return false
	}
	f, err := os.Open(name)
	if err != nil {
		return false
	}
	f.Close()
	return true
}

// Never inspect cmdlines or other processes' environments.
func pids(path string, proc string) []int {
	result := []int{}
	fi, err := os.Stat(path)
	if err != nil {
		return result
	}
	dirs, err := os.ReadDir(proc)
	if err != nil {
		return result
	}
	for _, d := range dirs {
		pid, err := strconv.Atoi(d.Name())
		if err != nil || !d.IsDir() || pid <= 0 {
			continue
		}
		ei, err := os.Stat(filepath.Join(proc, d.Name(), "exe"))
		if err == nil && os.SameFile(fi, ei) {
			result = append(result, pid)
		}
	}
	return result
}

func command(limit time.Duration, path string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.WaitDelay = time.Second
	var out bytes.Buffer
	if args[0] != "check" {
		cmd.Stdout = &out
	}
	// sing-box diagnostics may contain secrets from the config.
	cmd.Stderr = io.Discard
	err := cmd.Run()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	return strings.TrimSpace(out.String()), err
}

func systemctlArgs(action string, user bool) []string {
	args := []string{"--no-ask-password", "--no-pager"}
	if user {
		args = append(args, "--user")
	}
	return append(args, action, unit)
}

func unitStatus(user bool) string {
	raw, _ := command(3*time.Second, "systemctl", systemctlArgs("is-active", user)...)
	switch raw {
	case "active", "inactive", "activating", "deactivating", "reloading", "failed", "unknown", "maintenance", "refreshing":
		return raw
	}
	return "unavailable"
}

var validVersion = regexp.MustCompile("^[a-zA-Z0-9_+.~-]{1,100}$")

func cli(argv []string, stdout, stderr io.Writer) int {
	action := ""
	if len(argv) > 0 && !strings.HasPrefix(argv[0], "-") {
		action = argv[0]
		argv = argv[1:]
	}
	flags := flag.NewFlagSet("infin", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	core := flags.String("core", env("INFIN_CORE", "sing-box"), "")
	config := flags.String("config", env("INFIN_CONFIG", "/etc/sing-box/config.json"), "")
	user := flags.Bool("user", false, "")
	asJSON := flags.Bool("json", false, "")
	v := flags.Bool("version", false, "")
	invalid := func() int { fmt.Fprintln(stderr, "命令或选项无效，请运行 infin help。"); return 2 }
	err := flags.Parse(argv)
	if err == flag.ErrHelp {
		fmt.Fprint(stdout, usage)
		return 0
	}
	if err != nil {
		return invalid()
	}
	if action == "" && flags.NArg() == 1 {
		action = flags.Arg(0)
	} else if flags.NArg() != 0 {
		return invalid()
	}
	if *v {
		if action != "" {
			return invalid()
		}
		action = "version"
	}
	if action == "" || action == "help" {
		fmt.Fprint(stdout, usage)
		return 0
	}
	allowed := map[string]string{
		"status": "core config user json", "check": "core config json", "run": "core config",
		"start": "user", "stop": "user", "restart": "user", "version": "version json"}
	permitted, ok := allowed[action]
	if !ok {
		return invalid()
	}
	flags.Visit(func(f *flag.Flag) {
		if !strings.Contains(" "+permitted+" ", " "+f.Name+" ") {
			ok = false
		}
	})
	if !ok {
		return invalid()
	}
	printJSON := func(v any) int {
		if json.NewEncoder(stdout).Encode(v) != nil {
			return 1
		}
		return 0
	}
	switch action {
	case "version":
		if *asJSON {
			return printJSON(map[string]string{"version": version})
		}
		fmt.Fprintln(stdout, "infin CLI", version)
		return 0
	case "start", "stop", "restart":
		_, err := command(120*time.Second, "systemctl", systemctlArgs(action, *user)...)
		if err != nil {
			fmt.Fprintln(stderr, "操作未确认，请检查 infin.service、运行权限和 systemd 日志。")
			return 1
		}
		fmt.Fprintln(stdout, unit, action, "OK")
		return 0
	}
	if *config == "" || *core == "" {
		return invalid()
	}
	path := absoluteExecutable(*core)
	hasConfig := readable(*config)
	if action == "status" {
		r := report{Version: version, Core: path, Config: *config, Readable: hasConfig, PIDs: pids(path, "/proc"), Unit: unit, Scope: "system"}
		if *user {
			r.Scope = "user"
		}
		if path != "" {
			raw, err := command(3*time.Second, path, "version", "-n")
			if err == nil && validVersion.MatchString(raw) {
				r.CoreVersion = raw
			}
		}
		r.State = unitStatus(*user)
		if *asJSON {
			return printJSON(r)
		}
		if path == "" {
			r.Core = "未找到，请安装 sing-box 或指定 --core"
		}
		marker := "不可读"
		if hasConfig {
			marker = "可读，运行 infin check 可验证语法"
		}
		fmt.Fprintf(stdout, "infin CLI  %s\n\n  核心      %s  %s\n  配置      %s  (%s)\n  进程 PID  %v\n  服务      %s (%s)  %s\n", version, r.Core, r.CoreVersion, r.Config, marker, r.PIDs, r.Unit, r.Scope, r.State)
		return 0
	}
	failure := func(msg string) int {
		if *asJSON {
			printJSON(map[string]any{"ok": false, "error": msg})
		} else {
			fmt.Fprintln(stderr, msg)
		}
		return 1
	}
	if path == "" {
		return failure("找不到可执行的 sing-box，请指定 --core。")
	}
	if !hasConfig {
		return failure("配置文件不可读，请指定 --config。")
	}
	if action == "check" {
		_, err := command(30*time.Second, path, "check", "-c", *config)
		if err == context.DeadlineExceeded {
			return failure("配置检查超时。")
		}
		if err != nil {
			return failure("配置检查失败。请在可信终端使用 sing-box check -c 查看详情。")
		}
		if *asJSON {
			return printJSON(map[string]bool{"ok": true})
		}
		fmt.Fprintln(stdout, "配置检查通过")
		return 0
	}
	if err := replaceProcess(path, []string{"run", "-c", *config}); err != nil {
		return failure("无法运行 sing-box。")
	}
	return 0
}
