#!/bin/sh
# Only fixed commands are exposed to LuCI. No user URLs or file paths.
set -eu
umask 077
fail(){ echo "$1" >&2; exit 1; }
case "$1" in update-check|update-install) action=$1;; *) exit 2;; esac
command -v curl >/dev/null || fail '需要先用 opkg 安装 curl 和 ca-bundle。'
installed(){ opkg status infin-router | awk '/^Version: / {sub(/-.*/,"",$2);print $2;exit}'; }
version=$(installed)
[ -n "$version" ] || fail '未找到已安装的软件包版本。'
arch=none
bin=/usr/bin/infin-router-core
if [ -e "$bin" ]; then
    [ -f "$bin" ] && [ ! -L "$bin" ] || fail '策略程序由其他工具管理，请手动更新。'
    case "$(uname -m)" in x86_64) arch=amd64;; aarch64) arch=arm64;; armv7l) arch=armv7;; *) fail '没有适合当前架构的策略包。';; esac
fi
work=$(mktemp -d /tmp/infin-update.XXXXXX)
trap 'rm -rf "$work"' EXIT
cd "$work"
fetch(){
    curl -q -fsSL --proto '=https' --proto-redir '=https' --max-redirs 3 --connect-timeout 8 --max-time "$3" --max-filesize "$4" -o "$2" "$1" 2>/dev/null || fail '未能从 GitHub 下载，请检查网络和存储空间。'
}
fetch 'https://api.github.com/repos/allexxex/infin/releases?per_page=30' releases.json 25 4194304
ucode /usr/libexec/infin-release.uc releases.json "$version" "$arch" > plan || fail '无法确认更新包。'
if [ ! -s plan ]; then echo "已是最新可用版本 v$version"; exit 0; fi
read -r new tag pkg digest sums core corehash < plan
if [ "$action" = update-check ]; then echo "可更新到 v$new，当前 v$version"; exit 0; fi
base="https://github.com/allexxex/infin/releases/download/$tag"
fetch "$base/SHA256SUMS.txt" sums 25 262144
[ "$(sha256sum sums | cut -d ' ' -f1)" = "$sums" ] || fail '清单摘要不符。'
checked(){
    [ "$(awk -v name="$1" '$2==name {print $1}' sums)" = "$2" ] || fail '附件清单不匹配。'
    fetch "$base/$1" "$1" 180 "$3"
    [ "$(sha256sum "$1" | cut -d ' ' -f1)" = "$2" ] || fail '附件摘要不符。'
}
checked "$pkg" "$digest" 8388608
if [ "$arch" != none ]; then
    checked "$core" "$corehash" 67108864
    tar -xzOf "$core" infin-router-core > engine || fail '策略包解压失败。'
    [ -s engine ] || fail '策略程序为空。'
fi
mkdir /var/run/infin-update.lock 2>/dev/null || fail '另一次更新正在进行。'
trap 'rm -rf "$work"; rmdir /var/run/infin-update.lock' EXIT
[ "$(installed)" = "$version" ] || fail '已安装版本已更改，请重新检查。'
active=no
/etc/init.d/infin-router running >/dev/null 2>&1 && active=yes
if [ "$arch" != none ]; then
    tmp=$(mktemp /usr/bin/.infin-upgrade.XXXXXX)
    trap 'rm -f "$tmp"; rm -rf "$work"; rmdir /var/run/infin-update.lock' EXIT
    cp engine "$tmp" && chmod 755 "$tmp" || fail '闪存空间不足。'
fi
if ! opkg install "$work/$pkg" > install.log 2>&1; then
    if [ "$active" = yes ]; then /etc/init.d/infin-router start >/dev/null 2>&1 || true; fi
    fail 'opkg 安装失败，请检查软件包状态。'
fi
if [ "$arch" != none ]; then mv -f "$tmp" "$bin" || fail '策略程序替换失败，请手动核查。'; fi
if [ "$active" = yes ]; then /usr/bin/infin-router restart >/dev/null || fail '已安装，请核对服务状态。'; fi
echo "已更新到 v$new，请刷新管理页。"
