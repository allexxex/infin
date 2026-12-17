#!/bin/sh
# Run only the newly built helpers, with an empty home and a random
# loopback port. No real accounts, profiles, preferences or outbound probes.
set +x
set -eu
umask 077
[ "$#" = 3 ] || exit 2
console=$1
core=$2
scratch=$3
fail() { printf '%s\n' "$*" >&2; exit 1; }
[ -x "$console" ] && [ -x "$core" ] || fail '缺少可执行的控制台或增强内核。'
mkdir -m 700 "$scratch" || fail '请在空白的临时目录中检查。'
mkdir -m 700 "$scratch/user" "$scratch/tmp" "$scratch/config"
HOME="$scratch/user"
TMPDIR="$scratch/tmp"
XDG_CONFIG_HOME="$scratch/config"
export HOME TMPDIR XDG_CONFIG_HOME
unset HTTP_PROXY HTTPS_PROXY ALL_PROXY http_proxy https_proxy all_proxy
cd "$scratch"
"$core" version | awk '
  $0 == "sing-box version 1.14.9" { version=1 }
  $0 == "infin telemetry v1" { enhanced=1 }
  END { exit !(version && enhanced) }
' || fail '增强内核版本或标记不符合预期。'
cat > runtime.json <<'PROFILE'
{
  "format":"infin-runtime-v1",
  "probe":false,
  "config":{
    "log":{"disabled":true},
    "inbounds":[{"type":"mixed","tag":"loop","listen":"127.0.0.1","listen_port":18723}],
    "outbounds":[
      {"type":"selector","tag":"PROXY","outbounds":["Media","Work","North","South"],"default":"Work"},
      {"type":"selector","tag":"Media","outbounds":["North","South"],"default":"North"},
      {"type":"selector","tag":"Work","outbounds":["North","South"],"default":"South"},
      {"type":"socks","tag":"North","server":"127.0.0.1","server_port":19751,"version":"5"},
      {"type":"socks","tag":"South","server":"127.0.0.1","server_port":19752,"version":"5"}
    ],
    "route":{"final":"PROXY","rules":[{"ip_cidr":["192.0.2.11/32"],"action":"route","outbound":"Media"}]}
  },
  "plans":[
    {"type":"smart","tag":"Media","outbounds":["North","South"]},
    {"type":"smart","tag":"Work","outbounds":["North","South"]}
  ]
}
PROFILE
"$console" --core "$core" --profile "$scratch/runtime.json" --check-profile >/dev/null ||
    fail '控制台未能校验双 Smart 组的本机方案。'
# Consume the private pipe directly. Never put its token in arguments or logs.
{
    printf 'window\nexit\n' | "$console" --core "$core" --desktop --port 0 &&
        printf 'infin-check-done\n'
} | awk '
  $0 == "infin-ready" { ready++ }
  $0 == "infin-check-done" { clean++ }
  /^infin-window http:\/\/127\.0\.0\.1:[0-9]+\/\?desktop=1#token=[a-f0-9]+$/ {
    if (split($0, fields, "#token=") == 2 && length(fields[2]) == 64) window++
  }
  END { exit !(ready==1 && clean==1 && window==1) }
' || fail '控制台启动、窗口握手或退出失败。'
printf '%s\n' '本机增强内核、双 Smart 组校验及控制台启动与退出检查通过。'
