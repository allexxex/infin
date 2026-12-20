#!/usr/bin/env bash
set -euo pipefail
work=$(mktemp -d "$RUNNER_TEMP/infin-macos.XXXXXXXX")
dist="$RUNNER_TEMP/infin-macos-dist"
mkdir "$dist"
export GOWORK=off CGO_ENABLED=0
node --test platforms/desktop/macos/desktop.test.cjs
go -C host test -mod=readonly -count=1 ./internal/mactun
go -C host test -mod=readonly -count=1 -run 'TestCombinedDesktopUpdate|TestAppRelease|TestMacTunServiceState|TestAdapterDescriptorScope' .
curl -fsSL --proto '=https' --proto-redir '=https' --retry 3 \
  'https://codeload.github.com/SagerNet/sing-box/tar.gz/refs/tags/v1.14.9' -o "$work/source.tar.gz"
(cd "$work"
 echo '0ab5b568826632ee4e38354b269bf30d6737ac20639c48da03d4bc8c191beef3  source.tar.gz' | shasum -a 256 -c -
 tar -xzf source.tar.gz)
prep=platforms/desktop/macos/prepare-kit.cjs
node "$prep" --source "$work/sing-box-1.14.9" --output "$work/out"
version=$(node -p 'require(process.argv[1]).version' "$work/out/build-info.json")
base="infin-$version-macos-local"
kit="$work/out/$base"
node "$prep" --verify "$kit"
cp "$kit.tar.gz" "$dist/"
export INFIN_DISTRIBUTION=1
sh "$kit/build.sh" --check
sh "$kit/build.sh"
zip="infin-$version-macos-universal.zip"
ditto -c -k --keepParent --norsrc "$kit/infin.app" "$dist/$zip"
ditto -x -k "$dist/$zip" "$work/verify"
app="$work/verify/infin.app"
codesign --verify --deep --strict "$app"
test "$(/usr/libexec/PlistBuddy -c 'Print :CFBundleShortVersionString' "$app/Contents/Info.plist")" = "$version"
for binary in MacOS/infin Helpers/infin-console Helpers/sing-box Helpers/infin-tun; do
  xcrun lipo "$app/Contents/$binary" -verify_arch arm64 x86_64
done
(cd "$dist" && shasum -a 256 "$zip" "$base.tar.gz" > mac-sha256.txt && cat mac-sha256.txt)
