#!/bin/sh
# Only used by a DHCP client in a disposable VM network namespace.
case "$1:$interface" in
  bound:eth6|renew:eth6|bound:eth7|renew:eth7)
    [ "$router" = 192.168.1.1 ] && [ "$subnet" = 255.255.255.0 ] || exit 1
    umask 077
    printf '%s\n' "$ip" > "/tmp/infin-qa/$interface.lease"
    ;;
esac
