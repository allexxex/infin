#!/bin/sh
set -eu
cd "$(dirname "$0")"
test "$(uname -s)" = Darwin || { echo '请在 macOS 上构建。' >&2; exit 1; }
for input in Menu.swift infin-console infin.icns; do
    test -f "$input" || { echo "缺少 $input，请解压完整的 macOS 安装包。" >&2; exit 1; }
done
archs=$(xcrun lipo -archs ./infin-console)
case "$archs" in
    arm64|x86_64|"arm64 x86_64"|"x86_64 arm64") ;;
    *) echo "不支持的控制台架构 $archs" >&2; exit 1 ;;
esac
work=$(mktemp -d "${TMPDIR:-/tmp}/infin-build.XXXXXXXX")
trap 'rm -rf "$work"' EXIT
app="$PWD/infin.app/Contents"
mkdir -p "$app/MacOS" "$app/Helpers" "$app/Resources"
cp ./infin-console "$app/Helpers/infin-console"
chmod +x "$app/Helpers/infin-console"
cp ./infin.icns "$app/Resources/infin.icns"
cat > "$app/Info.plist" <<'PLIST'
<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>CFBundleIdentifier</key><string>local.infin.menu</string>
<key>CFBundleName</key><string>infin</string>
<key>CFBundleExecutable</key><string>infin</string>
<key>CFBundleIconFile</key><string>infin.icns</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleVersion</key><string>1</string>
<key>CFBundleShortVersionString</key><string>0.1.0</string>
<key>LSMinimumSystemVersion</key><string>13.0</string>
<key>LSUIElement</key><true/>
</dict></plist>
PLIST
plutil -lint "$app/Info.plist"
for arch in $archs; do
    xcrun swiftc -parse-as-library -swift-version 5 -O -target "$arch-apple-macosx13.0" +        Menu.swift -framework AppKit -framework ServiceManagement -o "$work/infin-$arch"
done
case "$archs" in
    arm64|x86_64) cp "$work/infin-$archs" "$app/MacOS/infin" ;;
    *) xcrun lipo -create "$work/infin-x86_64" "$work/infin-arm64" -output "$app/MacOS/infin" ;;
esac
codesign --force -s - "$app/Helpers/infin-console"
codesign --force -s - "$PWD/infin.app"
codesign --verify --deep --strict --verbose=1 "$PWD/infin.app"
echo "已生成本机临时签名的 $PWD/infin.app，未经 Apple 公证。"
