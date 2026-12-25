#!/bin/sh
set -eu
umask 077
base=/tmp/infin-qa
cd "$base"
exec 3>&1
exec >"$base/guest-private.log" 2>&1
step=guard
section=guard
report() { printf '\nQA %s\n' "$*" >&3; }
phase() { section=$1; step=$1; report "BEGIN $section"; }
checkpoint() { report "CHECK $step"; }
passed() { report "CHECK $section"; }
finish() {
  code=$?
  if [ "$code" -ne 0 ]; then
    report "FAIL $step"
    if [ "$step" = dns-original ] || [ "$step" = dns-switch ] || [ "$step" = dns-alt-gateway ]; then
      tail -n 2 "$base/guest-private.log" | while IFS= read -r msg; do
        case "$msg" in 'fixture: DNS type '*) report "INFO $msg" ;; esac
      done
    fi
    case "$step" in
      reservation*|guard|package|rollback-*)
        tail -n 4 "$base/guest-private.log" | while IFS= read -r msg; do
          case "$msg" in
             *'uci'*|*'DHCP'*|*'reload'*|*'dnsmasq'*|*'lease'*|*'pending'*|*'IPv4'*|*'Invalid'*|*'not found'*) report "INFO $msg" ;;
          esac
        done ;;
    esac
    case "$step" in
       first-wire|second-wire|blocked-port|paused-wire|independent-peer|resumed-wire|resume-original|confirm-trust|individual-permissions)
          if /usr/bin/infin-router gateway status > "$base/failure.json"; then
             for field in active enabled networkMatches 'peers[0].paused' 'peers[1].paused' 'peers[0].activity.session' 'peers[1].activity.session'; do
                value=$(jsonfilter -i "$base/failure.json" -e "@.$field" 2>/dev/null || true)
                case "$value" in
                 true|false|idle|established|handshaking|pending)
                   report "INFO gateway status $value" ;;
                esac
             done
          fi ;;
    esac
    if [ -s "$base/fabric.log" ]; then
      while IFS= read -r row; do
        case "$row" in
          'fixture: '*) report "INFO $row" ;;
        esac
      done <"$base/fabric.log"
    fi
  fi
  exit "$code"
}
trap finish EXIT
[ "$(cat /sys/class/dmi/id/product_name)" = OpenWrtQA ]
[ "$(cat /tmp/infin-qa/fixture-id)" = infin.handoff=isolated-v1 ]
grep -q "DISTRIB_RELEASE='24.10.5'" /etc/openwrt_release
i=0
until [ -e /sys/class/net/eth7/address ] && /etc/init.d/dnsmasq running && [ "$(ifstatus lan | jsonfilter -e '@["ipv4-address"][0].address')" = 192.168.1.1 ]; do
  i=$((i+1)); [ "$i" -lt 80 ]; sleep 1
done
for i in 0 1 2 3 4 5 6 7; do
 [ "$(cat /sys/class/net/eth$i/address)" = "52:54:00:ab:96:0$i" ]
done
[ ! -e /etc/config/infin ] && [ ! -e /usr/bin/infin-router ] || exit 1
cp "$base/fixture-id" /infin-handoff-fixture
export GOMAXPROCS=2 GOMEMLIMIT=128MiB
export INFIN_TEST_CORE=/bin/sing-box INFIN_TEST_EXTENDED=/bin/sing-box
export INFIN_TEST_DUALNET=isolated-qemu INFIN_TEST_VETH=openwrt-v1
export PATH=/usr/sbin:/usr/bin:/sbin:/bin
passed
reject() { if "$@"; then report "INFO unexpected success"; exit 1; fi; }
same() { [ "$(sha256sum "$1" | cut -d" " -f1)" = "$(sha256sum "$2" | cut -d" " -f1)" ] || { report 'INFO changed file'; exit 1; }; }
ir() { /usr/bin/infin-router "$@"; }
cli() { ir gateway "$@"; }
fixture() { "$base/fixture" "$@"; }
phase package
for i in network dhcp firewall; do
 cp -p "/etc/config/$i" "$base/$i.before"
done
ln -s "$base/sing-box" /usr/bin/sing-box
if [ ! -e /bin/sing-box ]; then ln -s "$base/sing-box" /bin/sing-box; fi

# An optional pinned 0.2.0-1 IPK exercises opkg's own conffile migration.
# It operates on a synthetic standard profile, before any managed leases,
# connection authorizations or new settings have been created.
migration_check() {
  opkg status infin-router | grep -q "^Version: $1$"
  same "$base/local-uci" /etc/config/infin
  same "$base/profile.json" /etc/infin-router/config.json
  same "$base/dhcp.before" /etc/config/dhcp
  same "$base/network.before" /etc/config/network
  same "$base/firewall.before" /etc/config/firewall
  [ "$(uci get infin.main.port)" = 2079 ]
  [ -z "$(uci changes infin)" ]
  ir check
}
if [ -f "$base/previous.ipk" ]; then
  step=previous-install
  opkg install "$base/previous.ipk"
  opkg status infin-router | grep -q '^Version: 0\.2\.0-1$'
  cp -p /etc/config/infin "$base/stock-uci"
  cp -p /usr/bin/infin-router "$base/old-wrapper"
  uci set infin.main.port=2079
  uci commit infin
  cp -p /etc/config/infin "$base/local-uci"
  ir import "$base/profile.json"
  migration_check '0\.2\.0-1'
  checkpoint
fi
step=upgrade-install
opkg install "$base/router.ipk"
opkg status infin-router | grep -q '^Version: 0\.3\.18-1$'
if [ -f "$base/previous.ipk" ]; then
  migration_check '0\.3\.18-1'
  cp -p /usr/bin/infin-router "$base/new-wrapper"
  grep -q 'smart|gateway' /usr/bin/infin-router
  checkpoint
  step=upgrade-rollback
  opkg --force-downgrade install "$base/previous.ipk"
  migration_check '0\.2\.0-1'
  same "$base/old-wrapper" /usr/bin/infin-router
  checkpoint
  step=upgrade-reinstall
  opkg install "$base/router.ipk"
  migration_check '0\.3\.18-1'
  same "$base/new-wrapper" /usr/bin/infin-router
  cp -p "$base/stock-uci" /etc/config/infin
  [ "$(uci get infin.main.port)" = 2080 ]
  checkpoint
fi
cp -p /etc/config/infin "$base/infin.before"
test -x /usr/bin/infin-router
! grep -q 'gateway' /usr/share/rpcd/acl.d/luci-app-infin.json || exit 1
passed

phase imports
ir import "$base/profile.json"
ir check
reject ir import "$base/runtime.json"
same "$base/profile.json" /etc/infin-router/config.json
ln -s "$base/router" /usr/bin/infin-router-core
step=exit-region-import
ir import "$base/exit-region.json"
ir check
reject ir import "$base/bad-region.json"
same "$base/exit-region.json" /etc/infin-router/config.json
checkpoint
step=smart-probe-import
ir import "$base/chain.json"
ir check
for bad in bad-chain bad-detour bad-timeout bad-url bad-node bad-policy; do
 reject ir import "$base/$bad.json"
 same "$base/chain.json" /etc/infin-router/config.json
done
checkpoint
step=imports
ir import "$base/runtime.json"
ir check
for bad in bad-group bad-subnet bad-probe bad-launch; do
 reject ir import "$base/$bad.json"
 same "$base/runtime.json" /etc/infin-router/config.json
done
cp "$base/bad-probe.json" /etc/infin-router/pending.json
reject ir upload
[ ! -e /etc/infin-router/pending.json ]
same "$base/runtime.json" /etc/infin-router/config.json
passed

# A factory image may reconfigure dnsmasq while booting or after network
# namespaces return their virtual Ethernet adapters to the original guest.
# Validate both the actual daemon PID and procd's view across three polls.
wait_dnsmasq() {
  tries=0
  stable=0
  previous=''
  while [ "$stable" -lt 3 ]; do
    current=$(pidof dnsmasq || true)
    if [ -n "$current" ] && [ "$previous" = "$current" ] && /etc/init.d/dnsmasq running; then
      stable=$((stable+1))
    else
      stable=0
    fi
    previous=$current
    tries=$((tries+1)); [ "$tries" -lt 28 ]
    if [ "$stable" -lt 3 ]; then sleep 1; fi
  done
}
phase dnsmasq-ready
wait_dnsmasq
passed
phase reservations
uci batch <<'END'
set infin.alpha=device
set infin.alpha.enabled=1
set infin.alpha.mac=52:54:00:ab:96:06
set infin.alpha.address=192.168.1.201
set infin.alpha.lease=3600
set infin.alpha.target=A
set infin.beta=device
set infin.beta.enabled=1
set infin.beta.mac=52:54:00:ab:96:07
set infin.beta.address=192.168.1.202
set infin.beta.target=B
commit infin
END
step=reservation-plan
ir dhcp-plan >"$base/planned"
[ "$(grep -c 'config host' "$base/planned")" = 2 ]
same "$base/dhcp.before" /etc/config/dhcp
step=reservation-pending
uci set infin.beta.address=192.168.1.201
reject ir dhcp-apply
uci commit infin
step=reservation-duplicate
reject ir dhcp-plan
uci set infin.beta.address=192.168.1.202
uci commit infin
same "$base/dhcp.before" /etc/config/dhcp
step=reservation-install
ir dhcp-apply
step=reservation-repeat
reject ir dhcp-apply
cp -p /etc/config/dhcp "$base/managed"
printf '\n# isolated edit\n' >> /etc/config/dhcp
step=reservation-guard
reject ir dhcp-restore
grep -q 'isolated edit' /etc/config/dhcp
cp -p "$base/managed" /etc/config/dhcp
step=reservation-restore
ir dhcp-restore
same "$base/dhcp.before" /etc/config/dhcp
# Deliberately control only procd's status response on a private copy of
# the installed reservation script. Never edit the system service itself.
# Actual reloads still go through stock dnsmasq. A pending service must not
# duplicate a configuration write, while a persistent outage must roll back.
step=reservation-ready-fixture
sed 's|/etc/init.d/dnsmasq|/tmp/infin-qa/service-status|g' /usr/libexec/infin-leases.sh >"$base/leases-status.sh"
cat >"$base/service-status" <<'SERVICE'
#!/bin/sh
set -eu
cd /tmp/infin-qa
if [ "$1" = reload ] || [ "$1" = start ]; then
  /etc/init.d/dnsmasq "$1"
  echo reload >>status-reloads
  touch status-pending
  exit 0
fi
if [ "$1" = running ] && [ -f status-pending ]; then
  echo pending >>status-polls
  if [ -f status-edit ]; then
    printf '\n# isolated concurrent edit\n' >>/etc/config/dhcp
    rm -f status-edit
  fi
  if [ ! -e status-offline ]; then rm -f status-pending; fi
  exit 1
fi
exec /etc/init.d/dnsmasq "$@"
SERVICE
chmod 700 "$base/service-status"
step=reservation-pending-once
sh "$base/leases-status.sh" dhcp-apply
[ "$(wc -l < "$base/status-reloads")" -eq 1 ]
[ "$(wc -l < "$base/status-polls")" -eq 1 ]
same /etc/config/dhcp "$base/managed"
checkpoint
step=reservation-persistent-outage
touch "$base/status-offline"
reject sh "$base/leases-status.sh" dhcp-restore
[ "$(wc -l < "$base/status-reloads")" -eq 3 ]
[ "$(wc -l < "$base/status-polls")" -gt 2 ]
same /etc/config/dhcp "$base/managed"
same /etc/infin-router/dhcp.before "$base/dhcp.before"
[ -e /etc/infin-router/dhcp.applied ]
checkpoint
step=reservation-final-restore
ir dhcp-restore
same /etc/config/dhcp "$base/dhcp.before"
step=reservation-concurrent-edit
rm -f "$base/status-pending" "$base/status-offline"
touch "$base/status-edit"
reject sh "$base/leases-status.sh" dhcp-apply
grep -q 'isolated concurrent edit' /etc/config/dhcp
same /etc/infin-router/dhcp.before "$base/dhcp.before"
reject ir dhcp-restore
grep -q 'isolated concurrent edit' /etc/config/dhcp
cp -p "$base/managed" /etc/config/dhcp
ir dhcp-restore
same /etc/config/dhcp "$base/dhcp.before"
checkpoint

step=reservation-reapply
ir dhcp-apply
passed

phase isolated-clients
"$base/fixture" serve >"$base/fabric.log" 2>&1 &
fabric=$!
i=0
while [ ! -f "$base/ready" ]; do
  i=$((i+1)); [ "$i" -lt 36 ]; kill -0 "$fabric"; sleep 1
done
[ "$(cat "$base/eth6.lease")" = 192.168.1.201 ]
[ "$(cat "$base/eth7.lease")" = 192.168.1.202 ]
passed

wait_smart() {
 i=0
 until ir smart status 0 >"$base/smart.status"; do
   i=$((i+1)); [ "$i" -lt 20 ]; sleep 1
 done
}
phase smart
ir start
wait_smart
step=smart-probe-settings
[ "$(jsonfilter -i "$base/smart.status" -e '@.members[0].probeURL')" = 'https://cp.cloudflare.com/generate_204' ]
[ "$(jsonfilter -i "$base/smart.status" -e '@.members[0].probeTimeoutMS')" = 1250 ]
[ "$(jsonfilter -i "$base/smart.status" -e '@.members[1].probeURL')" = 'https://www.google.com/generate_204' ]
[ "$(jsonfilter -i "$base/smart.status" -e '@.members[1].probeTimeoutMS')" = 500 ]
checkpoint
step=smart-probe-target
[ ! -e "$base/probe-target" ]
ir smart test 0 0 >"$base/probe.status"
[ -n "$(jsonfilter -i "$base/probe.status" -e '@.notice')" ]
[ "$(cat "$base/probe-target")" = checked ]
checkpoint
step=smart
ir smart pin 0 0 900
fixture local A
fixture subnet B
step=smart-chain-A
fixture chain a
checkpoint
step=smart
ir smart pin 0 1 900
fixture local B
fixture subnet B
step=smart-chain-B
fixture chain b
checkpoint
step=smart
reject ir smart pin 0 999 900
ir smart reset 0
ir status
passed

phase dns-original
fixture dns 10
passed
phase account-status
cli status >"$base/gw.json"
grep -q '"enhanced":true' "$base/gw.json"
passed


phase pair
pair() {
  printf '{"bind":"192.168.1.1/24","port":48422,"label":"%s","mode":"node","node":"%s","minutes":60,"transport":"tcp","ports":[443]}\n' "$1" "$2" | cli pair "$3"
}
gwstat() { cli status >"$base/gw.json"; }
gwvalue() { jsonfilter -i "$base/gw.json" -e "@.$1"; }
wait_active() {
 i=0
 while :; do
   gwstat
   [ "$(gwvalue active)" = "$1" ] && return 0
   i=$((i+1)); [ "$i" -lt 12 ]; sleep 1
 done
}
pair alpha A "$base/device6.conf" >"$base/one.json"
step=pair-second
pair beta B "$base/device7.conf" >"$base/two.json"
step=pair-identifiers
one=$(jsonfilter -i "$base/one.json" -e '@.id')
two=$(jsonfilter -i "$base/two.json" -e '@.id')
[ "$one" != "$two" ] && [ "${#one}" = 32 ] && [ "${#two}" = 32 ] || exit 1
gwstat
! grep -q 'PrivateKey\|private_key\|profile' "$base/one.json" "$base/two.json" "$base/gw.json" || exit 1
cp -p "$base/device6.conf" "$base/first.saved"
step=pair-invalid
reject pair duplicate A "$base/device6.conf"
same "$base/device6.conf" "$base/first.saved"
reject pair missing GONE "$base/bad.conf"
[ ! -e "$base/bad.conf" ]
passed

phase saved-grants
gwstat
rev=$(gwvalue revision)
[ -n "$rev" ]
ir restart
wait_smart
gwstat
[ "$(gwvalue revision)" = "$rev" ]
[ "$(gwvalue active)" = false ]
[ "$(gwvalue enabledCount)" = 2 ]
passed

phase paired-node-selection
cli start resume
wait_active true
step=first-wire
fixture test 6 WAO
step=second-wire
fixture test 7 WBO
step=blocked-port
fixture test 6 W-X
fixture test 7 W-X
checkpoint
passed

phase individual-permissions
cli pause "$one"
step=paused-wire
fixture test 6 W-O
step=independent-peer
fixture test 7 WBO
reject cli renew "$one" 120
cli resume "$one"
step=resumed-wire
fixture test 6 WAO
passed

phase handoff-suspend
ir smart pin 0 1 900
fixture local B
fixture subnet B
fixture move 1
wait_active false
step=dns-switch
fixture dns 21
checkpoint
step=subnet-switch
fixture subnet A
fixture local B
checkpoint
[ "$(gwvalue networkMatches)" = false ]
[ "$(gwvalue enabled)" = true ]
fixture test 6 W-O
step=revoke-suspended
cli revoke "$two"
step=resume-original
fixture move 0
wait_active true
fixture dns 10
fixture subnet B
fixture test 6 WAO
fixture test 7 W-O
passed

phase new-network-trust
cli stop
cli renew "$one" 120
fixture move 4
step=dns-alt-gateway
fixture dns 20
checkpoint
step=subnet-alt-gateway
fixture subnet A
checkpoint
step=trust-required
reject cli start
gwstat
[ "$(gwvalue networkMatches)" = false ]
proof=$(gwvalue networkProof)
[ -n "$proof" ]
reject cli trust 00000000000000000000000000000000
step=confirm-trust
cli trust "$proof"
gwstat
[ "$(gwvalue networkMatches)" = true ]
[ "$(gwvalue active)" = false ]
cli start
wait_active true
fixture test 6 WAO
fixture test 7 W-O
cli stop
gwstat
revision=$(gwvalue revision)
[ -n "$revision" ]
step=forget-revision
cli forget "$revision"
fixture move 0
fixture dns 10
fixture subnet B
passed


phase service-and-rules
mv "$base/device6.conf" "$base/old6.conf"
mv "$base/device7.conf" "$base/old7.conf"
printf '%s\n' '{"bind":"192.168.1.1/24","port":48422,"label":"internal","mode":"service","target":"192.168.1.202:8443","transport":"tcp","minutes":60}' | cli pair "$base/device6.conf"
printf '%s\n' '{"bind":"192.168.1.1/24","port":48422,"label":"rule-client","mode":"rules","transport":"tcp","minutes":60}' | cli pair "$base/device7.conf"
ir smart pin 0 1 900
cli start
wait_active true
step=service-permit
fixture test 6 SSX
checkpoint
step=service-other-port
fixture test 6 S-O
checkpoint
step=rule-switch
fixture test 7 WBO
ir smart pin 0 0 900
fixture test 7 WAO
cli stop
gwstat
cli forget "$(gwvalue revision)"
passed

phase lan-by-source
ir stop
tr -d '\n-' < /proc/sys/kernel/random/uuid > "$base/lan-auth"
uci set infin.main.lan=1
uci set infin.main.password="$(cat "$base/lan-auth")"
uci commit infin
ir start
wait_smart
fixture test 6 LAO
fixture test 7 LBO
step=lan-rules-denied
printf '%s\n' '{"bind":"192.168.1.1/24","port":48422,"label":"invalid","mode":"rules","minutes":60}' >"$base/rules.json"
reject cli pair "$base/unsafe.conf" <"$base/rules.json"
[ ! -e "$base/unsafe.conf" ]
step=lan-device-denied
uci set infin.beta.target=REJECT
uci commit infin
ir restart
wait_smart
fixture test 6 LAO
fixture test 7 L-O
checkpoint
passed
ir stop


phase isolated-suite
tests='TestVethPaths|TestVethDNSByGateway|TestVethShortRoundtrip|TestVethLiveProbe|TestVethSmartHandoff|TestVethGatewayStream|TestVethOfflineRecovery|TestVethWatcherRelease|TestGatewayLiveIsolation|TestGatewayDatagramPolicy|TestGatewayRevocationSurvivesHandoff|TestGatewayOneService|TestPairedGateway|TestSmartRegisteredServices|TestSmartServiceNames'
result=0
"$base/integration" -test.run "^($tests)$" -test.v -test.timeout=220s >"$base/tests.log" 2>&1 || result=$?
if [ "$result" != 0 ]; then
  sed -n 's/^ *network_veth_linux_test.go:\([0-9]*\):.*/QA INFO network test line \1/p' "$base/tests.log" | sort -u >&3
fi
sed -n 's/^--- \(PASS\|FAIL\): \(Test[A-Za-z0-9_]*\) (.*/--- \1: \2/p' "$base/tests.log" >&3
[ "$result" = 0 ]
if grep -q -e '--- FAIL:' -e '--- SKIP:' "$base/tests.log"; then exit 1; fi
[ "$(grep -c '^--- PASS:' "$base/tests.log")" = 15 ]
for test in $(printf '%s' "$tests" | tr '|' ' '); do
 grep -q "^--- PASS: $test " "$base/tests.log"
done
passed

phase prevent-premature-removal
reject opkg remove infin-router
test -x /usr/bin/infin-router
passed

phase rollback
step=rollback-fabric
touch "$base/stop"
wait "$fabric"
step=rollback-interfaces
wait_dnsmasq
step=rollback-dhcp
ir dhcp-restore
step=rollback-snapshots
same "$base/dhcp.before" /etc/config/dhcp
same "$base/network.before" /etc/config/network
same "$base/firewall.before" /etc/config/firewall
cp -p "$base/infin.before" /etc/config/infin
step=rollback-uci
[ -z "$(uci changes infin)" ]
[ -z "$(uci changes dhcp)" ]
step=rollback-dnsmasq
/etc/init.d/dnsmasq running
wait_dnsmasq
passed
phase clean-removal
opkg remove infin-router
[ ! -e /usr/bin/infin-router ]
same "$base/dhcp.before" /etc/config/dhcp
same "$base/network.before" /etc/config/network
same "$base/firewall.before" /etc/config/firewall
/etc/init.d/dnsmasq running
wait_dnsmasq
passed
report 'PASS OpenWrt'
