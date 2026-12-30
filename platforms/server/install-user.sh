#!/bin/sh
set -eu
umask 077

die() { printf '%s\n' "$*" >&2; exit 1; }
[ "$#" -eq 0 ] || die '用法：./install-user.sh'
[ "$(id -u)" != 0 ] || die '请用运行 infin 的普通账号安装，无需 sudo。'
case ${HOME:-} in /*) ;; *) die '请检查当前账号的 HOME。' ;; esac
case "$0" in */*) CDPATH='' cd -P -- "${0%/*}/" || die '无法定位安装包。' ;; esac
for file in infin-server infin-console sing-box; do
    [ -f "$file" ] && [ -r "$file" ] || die "安装包中缺少可读的 $file。"
done

app=$HOME/.local/opt/infin-server
units=$HOME/.config/systemd/user
name=infin-server.service
unit=$units/$name
state=${INFIN_SERVER_DIR:-${XDG_STATE_HOME:-$HOME/.local/state}/infin-server}
port=${INFIN_PORT:-18652}
case "$state" in
    *'
'*) die '数据目录名不能含换行符。' ;;
    /*) ;;
    *) die '安装服务时请用绝对路径指定数据目录。' ;;
esac
case "$port" in *[!0-9]*|0*) die 'INFIN_PORT 应为 1 到 65535 的十进制端口号。' ;; esac
[ "$port" -le 65535 ] || die 'INFIN_PORT 超出范围。'

# Never shadow a unit from another search path, reuse a drop-in or replace an old installation.
for path in "$app" "$unit" "$unit.d" "$units/default.target.wants/$name"; do
    if [ -e "$path" ] || [ -L "$path" ]; then
        die "已有 $path，未覆盖。请先检查现有服务和备份。"
    fi
done
load=$(systemctl --user show -p LoadState "$name" 2>/dev/null || :)
case "$load" in
    LoadState=not-found) ;;
    '') die '无法连接用户 systemd。请使用普通账号登录，或直接运行 ./infin-server run。' ;;
    *) die '已存在同名用户服务，未安装或更改该服务。' ;;
esac

mkdir -p "$HOME/.local/opt" "$units"
mkdir "$app" || die '无法创建新的安装目录。'
# Only remove our own files, and only before publishing the unit.
tmp=''
cleanup() {
    if [ -n "$tmp" ]; then rm -f "$tmp"; fi
    rm -f "$app/infin-server" "$app/infin-console" "$app/sing-box" "$app/server.defaults"
    rmdir "$app" 2>/dev/null || :
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
cp infin-server infin-console sing-box "$app/"
chmod 700 "$app/infin-server" "$app/infin-console" "$app/sing-box"
printf '%s\n%s\n' "$port" "$state" > "$app/server.defaults"
tmp=$(mktemp "$units/.infin-server.XXXXXXXX")
cat > "$tmp" <<'UNIT'
[Unit]
Description=infin Server

[Service]
Type=simple
ExecStart=%h/.local/opt/infin-server/infin-server run
Restart=on-failure
RestartSec=5s
UMask=0077
KillMode=mixed
TimeoutStopSec=90s

[Install]
WantedBy=default.target
UNIT

# Publish atomically on the unit filesystem without replacing a prior entry.
ln -T "$tmp" "$unit" || die '无法创建服务文件，原有文件未改动。'
trap - EXIT HUP INT TERM
rm -f "$tmp"

systemctl --user daemon-reload || die '文件已安装，请检查用户 systemd 后重试 systemctl --user daemon-reload。'
systemctl --user enable --now "$name" || die '文件已安装，请用 systemctl --user status infin-server.service 查看启动错误。'
printf '%s\n' \
    "已安装到 $app，已请求启用并启动用户服务。" \
    "控制台仅监听服务器的 http://127.0.0.1:$port/，请通过 SSH 隧道访问。" \
    '请在私密终端运行 "$HOME/.local/opt/infin-server/infin-server" token 查看令牌。' \
    '查看状态可运行 systemctl --user status infin-server.service。' \
    '如需无人登录时开机运行，可自行执行 loginctl enable-linger "$(id -un)"。此选项会影响该账号的所有用户服务。'
