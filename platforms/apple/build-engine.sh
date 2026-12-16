#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"
ROOT="$PWD"
test "$(uname -s)" = Darwin || { echo '需要 macOS 和 Xcode' >&2; exit 2; }
xcrun --sdk iphoneos --show-sdk-path >/dev/null
xcrun --sdk appletvos --show-sdk-path >/dev/null
mkdir -p "$ROOT/.build/bin" "$ROOT/Frameworks"
export GOBIN="$ROOT/.build/bin"
export PATH="$GOBIN:$PATH"
export GOWORK=off
export GOTOOLCHAIN=local
export GOPROXY="https://proxy.golang.org,direct"
export GOSUMDB=sum.golang.org
version=1.14.9
release="$ROOT/.build/sing-box-$version.tar.gz"
if [[ ! -f "$release" ]]; then
  curl --fail --location --proto '=https' --proto-redir '=https' --retry 2 \
    "https://codeload.github.com/SagerNet/sing-box/tar.gz/refs/tags/v$version" -o "$release.part"
  mv "$release.part" "$release"
fi
echo "0ab5b568826632ee4e38354b269bf30d6737ac20639c48da03d4bc8c191beef3  $release" | shasum -a 256 -c -
work=$(mktemp -d "$ROOT/.build/source.XXXXXXXX")
trap 'rm -rf "$work"' EXIT
tar -xzf "$release" -C "$work"
cd "$work/sing-box-$version"
mkdir experimental/tunnel
for file in bridge strategy smart relay udp; do cp "$ROOT/Bridge/$file.go" experimental/tunnel/; done
go install github.com/sagernet/gomobile/cmd/gomobile@v0.1.13
go install github.com/sagernet/gomobile/cmd/gobind@v0.1.13
tags='with_gvisor,with_quic,with_utls,with_clash_api,badlinkname,tfogo_checklinkname0,with_low_memory,grpcnotrace'
gomobile bind -o "$work/Tunnel.xcframework" -target ios,tvos \
  -iosversion=17.0 -tvosversion=17.0 -tags "$tags" -trimpath -buildvcs=false \
  -ldflags "-s -w -checklinkname=0 -X github.com/sagernet/sing-box/constant.Version=$version" \
  ./experimental/tunnel
go mod verify
test -f "$work/Tunnel.xcframework/Info.plist"
ditto "$work/Tunnel.xcframework" "$ROOT/Frameworks/Tunnel.xcframework"
echo 'Frameworks/Tunnel.xcframework 已生成（iPhone、iPad、Apple TV 真机）'

