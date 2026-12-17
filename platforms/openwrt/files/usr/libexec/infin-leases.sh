#!/bin/sh
# No new DHCP server, gateway or DNS option. Stage and restore the exact
# previous configuration only if nobody has edited it in the meantime.
set -eu
umask 077
cfg=/etc/infin-router
file=/etc/config/dhcp
save=$cfg/dhcp.before
mark=$cfg/dhcp.applied
fail() { printf '%s\n' "$1" >&2; exit 1; }
case "${1:-}" in dhcp-plan|dhcp-apply|dhcp-restore) ;; *) exit 1 ;; esac
[ -f "$file" ] && [ ! -L "$file" ] && [ -d "$cfg" ] && [ ! -L "$cfg" ] || fail 'Check OpenWrt DHCP paths'
[ ! -L "$save" ] && [ ! -L "$mark" ] || fail 'Invalid backup'
lock=/var/lock/infin-reservations
mkdir "$lock" || fail 'An update is already in progress'
trap 'rm -f "$lock/rows" "$lock/previous"; rmdir "$lock"' EXIT
trap 'exit 1' INT TERM
current() { sha256sum "$file" | cut -d" " -f1; }
# OpenWrt 24.10 generates dhcp-host entries in the configuration file
# tracked by procd. Submit the new service definition once. Calling
# reload here would also signal a process while it is being replaced.
submit_leases() {
    /etc/init.d/dnsmasq start
}
# A running instance can briefly be the one serving the previous file.
# Check the process turnover when BusyBox provides pidof. Only poll status.
dnsmasq_ready() {
    local attempt=0 previous="${1:-}" current_pid
    while :; do
        if /etc/init.d/dnsmasq running; then
            if ! command -v pidof >/dev/null 2>&1; then return 0; fi
            current_pid=$(pidof dnsmasq 2>/dev/null || true)
            if [ -n "$current_pid" ] && [ "$current_pid" != "$previous" ]; then return 0; fi
        fi
        [ "$attempt" -lt 7 ] || return 1
        attempt=$((attempt+1))
        sleep 1
    done
}
# Never overwrite a later edit during the asynchronous reload window.
unchanged() {
    [ -f "$file" ] && [ ! -L "$file" ] && [ "$(current)" = "$1" ] || fail 'DHCP changed during update. Existing changes and reservation backup kept.'
}
clean() {
    [ -z "$(uci changes dhcp)" ] && [ -z "$(uci changes infin)" ] || fail 'Save pending UCI edits first'
}
clean
cp -p "$file" "$lock/previous"
old=$(current)
if [ "$1" = dhcp-restore ]; then
    [ -f "$save" ] && [ -f "$mark" ] || fail 'No reservation snapshot'
    [ "$(cat "$mark")" = "$old" ] || fail 'DHCP was edited after apply; existing changes kept'
    cp -p "$save" "$lock/rows"
else
    [ ! -e "$save" ] && [ ! -e "$mark" ] || fail 'Restore previous reservations before changing this set'
    dnsmasq_ready || fail 'No running dnsmasq instance'
    status=$(ifstatus lan)
    addr=$(printf '%s' "$status"|jsonfilter -e '@["ipv4-address"][0].address')
    bits=$(printf '%s' "$status"|jsonfilter -e '@["ipv4-address"][0].mask')
    /usr/bin/ucode /usr/libexec/infin-leases.uc "$addr" "$bits" > "$lock/rows" || fail 'No changes made'
    if [ "$1" = dhcp-plan ]; then cat "$lock/rows"; exit 0; fi
fi
staging=$(mktemp /etc/config/.infin-dhcp.XXXXXX)
trap 'rm -f "$lock/rows" "$lock/previous" "$staging"; rmdir "$lock"' EXIT
if [ "$1" = dhcp-apply ]; then
    cat "$lock/previous" "$lock/rows" > "$staging"
else
    cp -p "$lock/rows" "$staging"
fi
clean
next=$(sha256sum "$staging" | cut -d" " -f1)
previous_pid=$(pidof dnsmasq 2>/dev/null || true)
unchanged "$old"
if [ "$1" = dhcp-apply ]; then
    cp -p "$lock/previous" "$save"
    echo "$next" > "$mark"
fi
mv -f "$staging" "$file"
if ! uci -q show dhcp >/dev/null || ! submit_leases || ! dnsmasq_ready "$previous_pid"; then
    unchanged "$next"
    cp -p "$lock/previous" "$staging"
    unchanged "$next"
    mv -f "$staging" "$file"
    submit_leases || true
    if [ "$1" = dhcp-apply ]; then rm -f "$save" "$mark"; fi
    fail 'Reload failed; restored original file'
fi
unchanged "$next"
if [ "$1" = dhcp-restore ]; then
    rm -f "$save" "$mark"
    echo 'DHCP reservations restored. Default gateway unchanged.'
else
    echo 'Static DHCP reservations applied. Renew leases on the selected devices.'
fi
