#!/usr/bin/env bash
set -euo pipefail
export CGO_ENABLED=0 GOWORK=off GOTOOLCHAIN=local GOAMD64=v1 GOARM=7 GOARM64=v8.0
dist="$RUNNER_TEMP/infin-linux-dist"
mkdir "$dist"
node --test platforms/desktop/linux/desktop.test.cjs
python3 platforms/desktop/linux/test_desktop.py
go -C host test -mod=readonly -count=1 -run '^Test(Exit|Platform|UpdateUnpack|AppRelease|CombinedDesktopUpdate)' .
curl -fsSL --proto '=https' --proto-redir '=https' --retry 3 \
  'https://codeload.github.com/SagerNet/sing-box/tar.gz/refs/tags/v1.14.9' -o "$RUNNER_TEMP/source.tar.gz"
(cd "$RUNNER_TEMP"
 echo '0ab5b568826632ee4e38354b269bf30d6737ac20639c48da03d4bc8c191beef3  source.tar.gz' | sha256sum -c -
 tar -xzf source.tar.gz)
for arch in amd64 arm64 armv7; do
  dir="$PWD/bin/host-linux-$arch"
  mkdir -p "$dir"
  cpu="$arch"
  if [[ $arch == armv7 ]]; then cpu=arm; fi
  for target in infin-console infin-router-core; do
    flags=()
    if [[ $target == infin-router-core ]]; then flags=(-tags infin_router); fi
    GOARCH="$cpu" go -C host build -mod=readonly -trimpath -buildvcs=false "${flags[@]}" -ldflags '-s -w -buildid=' -o "$dir/$target" .
  done
  tar -czf "$dist/infin-console-linux-$arch.tar.gz" -C "$dir" infin-console -C "$PWD/host" README.md
done
node platforms/openwrt/build.cjs
(cd packages/openwrt && sha256sum -c --strict SHA256SUMS.txt)
cp packages/openwrt/*.ipk packages/openwrt/*.tar.gz "$dist/"
go -C host run -mod=readonly ./cmd/package desktop --platform linux --source "$RUNNER_TEMP/sing-box-1.14.9" --out "$RUNNER_TEMP/linux"
(cd "$RUNNER_TEMP/linux" && sha256sum -c --strict SHA256SUMS.txt)
cp "$RUNNER_TEMP/linux"/*.tar.gz "$dist/"
for arch in amd64 arm64 armv7; do
  app="infin-desktop-linux-$arch"
  tar -xzf "$dist/$app.tar.gz" -C "$RUNNER_TEMP"
  tar -czf "$dist/infin-core-1.14.9-linux-$arch.tar.gz" -C "$RUNNER_TEMP/$app" sing-box CORE.md sing-box-LICENSE.txt GPLv3.txt
done
"$RUNNER_TEMP/infin-desktop-linux-amd64/sing-box" version
(cd "$dist" && sha256sum *.ipk *.tar.gz > linux-sha256.txt && sha256sum -c --strict linux-sha256.txt)
