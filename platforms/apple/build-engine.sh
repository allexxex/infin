#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"
ROOT="$PWD"
test "$(uname -s)" = Darwin || { echo '需要 macOS 和 Xcode' >&2; exit 2; }
xcrun --sdk iphoneos --show-sdk-path >/dev/null
selection=${1:-all}
case "$selection" in
  ios) targets=ios/arm64 ;;
  devices) targets=ios/arm64,tvos/arm64; xcrun --sdk appletvos --show-sdk-path >/dev/null ;;
  all) targets=ios,tvos; xcrun --sdk appletvos --show-sdk-path >/dev/null ;;
  *) echo '用法：bash build-engine.sh [ios|devices|all]' >&2; exit 2 ;;
esac
mkdir -p "$ROOT/.build/bin" "$ROOT/Frameworks"
export GOBIN="$ROOT/.build/bin"
export PATH="$GOBIN:$PATH"
export GOWORK=off
export GOTOOLCHAIN=local
if [[ "${GOPROXY:-}" != off ]]; then
  export GOPROXY="https://proxy.golang.org,direct"
  export GOSUMDB=sum.golang.org
fi
version=1.14.9
release="$ROOT/.build/sing-box-$version.tar.gz"
if [[ ! -f "$release" ]]; then
  if [[ "$GOPROXY" == off ]]; then
    echo "离线构建缺少 $release，请先准备已核验的上游源码压缩包。" >&2
    exit 2
  fi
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
cp "$ROOT"/Bridge/*.go "$ROOT"/Bridge/asn.bin "$ROOT"/Bridge/country.bin experimental/tunnel/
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
# A versioned go install outside a module may still query deprecations on
# an offline machine. Build both tools from our checksummed module graph.
(
  cd "$ROOT/Bridge/Tools"
  go install -mod=readonly -trimpath github.com/sagernet/gomobile/cmd/gobind
  if [[ "$selection" == ios || "$selection" == devices ]]; then
    # v0.1.13 probes every SDK before reading -target. Limit the probe in
    # a disposable copy of the pinned tool, keeping the Go cache immutable.
    tool=$(go list -mod=readonly -m -f '{{.Dir}}' github.com/sagernet/gomobile)
    node "$ROOT/Bridge/ios-tool.cjs" "$tool" "$work/gomobile" "$selection"
    cp go.mod "$work/tools.mod"
    cp go.sum "$work/tools.sum"
    go mod edit -modfile="$work/tools.mod" -replace="github.com/sagernet/gomobile=$work/gomobile"
    go build -mod=readonly -modfile="$work/tools.mod" -trimpath -o "$GOBIN/gomobile" github.com/sagernet/gomobile/cmd/gomobile
  else
    go install -mod=readonly -trimpath github.com/sagernet/gomobile/cmd/gomobile
  fi
  go mod verify
)
tags='with_gvisor,with_quic,with_wireguard,with_utls,with_clash_api,badlinkname,tfogo_checklinkname0,with_low_memory,grpcnotrace'
gomobile bind -o "$work/Tunnel.xcframework" -target "$targets" \
  -iosversion=17.0 -tvosversion=17.0 -tags "$tags" -trimpath -buildvcs=false \
  -ldflags "-s -w -checklinkname=0 -X github.com/sagernet/sing-box/constant.Version=$version" \
  ./experimental/tunnel
go mod verify
test -f "$work/Tunnel.xcframework/Info.plist"
ditto "$work/Tunnel.xcframework" "$ROOT/Frameworks/Tunnel.xcframework"
printf '%s\n' "$selection" > "$ROOT/.build/framework-platform"
echo "Frameworks/Tunnel.xcframework 已生成 ($targets)"

