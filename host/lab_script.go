//go:build !infin_router

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"runtime/debug"
	"strings"
	"time"

	"github.com/dop251/goja"
	"github.com/dop251/goja/parser"
)

// Each evaluation lives in a fresh, resource-limited child. Only JSON passes
// the boundary. No Go objects, filesystem, networking, Node APIs, sourcemap
// loader, shell or application credentials are provided to the JS runtime.
const scriptSwitch = "--infin-local-script-worker-v1"
const scriptMax = 64 << 10
const labBodyMax = 512 << 10
const scriptOutputMax = 4 << 20

var errLabScript = errors.New("脚本未按时返回有效结果。请检查语法、$done、资源限制和输入。")
var labScriptSlots = make(chan struct{}, 2)

type scriptInput struct {
	Code     string
	TestOnly bool
	Values   map[string]any
	Store    map[string]string
}
type scriptResult struct {
	Done    json.RawMessage
	Store   map[string]string
	Notices []string
}

func init() {
	if len(os.Args) != 2 || os.Args[1] != scriptSwitch {
		return
	}
	os.Exit(scriptChild())
}
func scriptChild() (exit int) {
	defer func() {
		if recover() != nil {
			exit = 2
		}
	}()
	if !limitScript() {
		return 2
	}
	debug.SetMemoryLimit(48 << 20)
	debug.SetMaxStack(4 << 20)
	var in scriptInput
	if json.NewDecoder(io.LimitReader(os.Stdin, 16<<20)).Decode(&in) != nil || len(in.Code) > scriptMax {
		return 2
	}
	vm := goja.New()
	vm.SetParserOptions(parser.WithDisableSourceMaps)
	vm.SetMaxCallStackSize(96)
	timer := time.AfterFunc(350*time.Millisecond, func() { vm.Interrupt("budget") })
	defer timer.Stop()
	ast, err := parser.ParseFile(nil, "local.js", in.Code, 0, parser.WithDisableSourceMaps)
	if err != nil {
		return 2
	}
	program, err := goja.CompileAST(ast, false)
	if err != nil {
		return 2
	}
	if in.TestOnly {
		_, _ = os.Stdout.WriteString(`{"done":{}}`)
		return 0
	}
	data, err := json.Marshal(in.Values)
	if err != nil || vm.Set("infinVars", string(data)) != nil {
		return 2
	}
	saved, err := json.Marshal(in.Store)
	if err != nil || vm.Set("infinState", string(saved)) != nil {
		return 2
	}
	_, err = vm.RunString(`
 const __ctx = JSON.parse(infinVars);
 const $request = __ctx.request, $response = __ctx.response, $argument = __ctx.argument;
 const $script = __ctx.script, $environment = __ctx.environment, $event = __ctx.event;
 const __notices=[], __store=Object.assign(Object.create(null),JSON.parse(infinState)||{});
 const $persistentStore=Object.freeze({
   read(k){const name=String(k||$script.name);return __store[name]??null},
   write(v,k){const key=String(k||$script.name);const data=String(v);if(key.length>128||data.length>4096)return false;__store[key]=data;return true}
 });
 const $notification=Object.freeze({post(title){if(__notices.length<3)__notices.push(String(title).slice(0,80))}});
 const console=Object.freeze({log(){},warn(){},error(){}});
 let __done=false,__payload=null;
 function $done(value){
   if(__done)throw Error("duplicate result");
   __done=true;__payload=value??{};
 }
 `)
	if err != nil {
		return 2
	}
	if _, err = vm.RunProgram(program); err != nil {
		return 2
	}
	result, err := vm.RunString(`__done ? JSON.stringify({done:__payload,store:__store,notices:__notices}) : ""`)
	if err != nil {
		return 2
	}
	raw := result.String()
	if raw == "" || len(raw) > scriptOutputMax || !json.Valid([]byte(raw)) {
		return 2
	}
	if _, err = os.Stdout.WriteString(raw); err != nil {
		return 2
	}
	return 0
}

type limitedCapture struct{ bytes.Buffer }

func (b *limitedCapture) Write(data []byte) (int, error) {
	if b.Len()+len(data) > scriptOutputMax {
		return 0, errLabScript
	}
	return b.Buffer.Write(data)
}
func runLabScript(ctx context.Context, in scriptInput) (scriptResult, error) {
	var out scriptResult
	if len(in.Code) == 0 || len(in.Code) > scriptMax {
		return out, errLabScript
	}
	exe, err := os.Executable()
	if err != nil {
		return out, errLabScript
	}
	ctx, cancel := context.WithTimeout(ctx, 2200*time.Millisecond)
	defer cancel()
	select {
	case labScriptSlots <- struct{}{}:
		defer func() { <-labScriptSlots }()
	case <-ctx.Done():
		return out, errLabScript
	}
	raw, err := json.Marshal(in)
	if err != nil || len(raw) >= 16<<20 {
		return out, errLabScript
	}
	defer clear(raw)
	cmd := exec.CommandContext(ctx, exe, scriptSwitch)
	setupChild(cmd)
	quietLab(cmd)
	cmd.Stdin = bytes.NewReader(raw)
	cmd.Env = []string{"GOMAXPROCS=1", "GOMEMLIMIT=48MiB", "GOTRACEBACK=none", "GORACE=atexit_sleep_ms=0"}
	cmd.WaitDelay = 200 * time.Millisecond
	var buffer limitedCapture
	cmd.Stdout = &buffer
	if cmd.Run() != nil || json.Unmarshal(buffer.Bytes(), &out) != nil || len(out.Done) == 0 || len(out.Store) > 32 || len(out.Notices) > 3 {
		return scriptResult{}, errLabScript
	}
	for k, v := range out.Store {
		if len(k) > 128 || len(v) > 4096 || strings.ContainsAny(k, "\x00\r\n") {
			return scriptResult{}, errLabScript
		}
	}
	for _, v := range out.Notices {
		if len(v) > 320 {
			return scriptResult{}, errLabScript
		}
	}
	return out, nil
}
