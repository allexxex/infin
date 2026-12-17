#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
ROOT="$PWD"
version=1.14.9
archive=${1:-.build/sing-box-$version.tar.gz}
test -f "$archive" || { echo "请先提供 sing-box $version 源码压缩包" >&2; exit 2; }
echo "0ab5b568826632ee4e38354b269bf30d6737ac20639c48da03d4bc8c191beef3  $archive" | shasum -a 256 -c -
mkdir -p "$ROOT/.build"
work=$(mktemp -d "$ROOT/.build/probe.XXXXXXXX")
trap 'rm -rf "$work"' EXIT
tar -xzf "$archive" -C "$work"
out="$work/sing-box-$version/experimental/measuretest"
mkdir "$out" "$work/sing-box-$version/experimental/tunnel"
# Use the same in-process outbound as the app, without NEPacketTunnelProvider.
for file in Bridge/*.go; do
  if [[ "$file" != Bridge/bridge.go ]]; then cp "$file" "$out/"; fi
done
cp Bridge/asn.bin Bridge/country.bin Tests/*_test.go Tests/Box/*_test.go "$out/"
cd "$work/sing-box-$version"
node "$ROOT"/Bridge/address.cjs "$PWD"
node "$ROOT"/Bridge/quic.cjs "$PWD"
node "$ROOT"/Bridge/identity.cjs "$PWD"
node "$ROOT"/Bridge/notices.cjs "$PWD"
node "$ROOT"/Bridge/http-rules.cjs "$PWD"
node "$ROOT"/Bridge/links.cjs "$PWD"
node "$ROOT"/Bridge/subnet.cjs "$PWD"
node "$ROOT"/Bridge/android-local.cjs "$PWD"
node "$ROOT"/Bridge/wireguard.cjs "$PWD"
node "$ROOT"/Bridge/apple-network.cjs "$PWD"
tags='with_gvisor,with_quic,with_wireguard,with_utls,with_clash_api,badlinkname,tfogo_checklinkname0,with_low_memory,grpcnotrace'
GOWORK=off go test -mod=readonly -trimpath -count=1 -tags "$tags" -ldflags="-checklinkname=0" \
  -v -run 'TestEmbedded|TestMeasure' ./experimental/measuretest
