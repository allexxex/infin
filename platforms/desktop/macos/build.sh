#!/bin/sh
# Build the staged universal app with Apple's local tools. No system install.
set -eu
umask 077
cd -P "$(dirname "$0")"
die() { printf '%s\n' "$*" >&2; exit 1; }
usage() { printf '%s\n' 'sh build.sh [--check | --launch | --rollback | --help]'; }
action=build
case "$#" in 0) ;; 1) action=$1 ;; *) usage; exit 2 ;; esac
case "$action" in
  build|--check|--launch|--rollback) ;;
  --help) usage; exit 0 ;;
  *) usage; exit 2 ;;
esac
[ "$(uname -s)" = Darwin ] || die '请在 macOS 13 或更新版本上运行。'
PATH=/usr/bin:/bin:/usr/sbin:/sbin
export PATH
major=$(sw_vers -productVersion | cut -d. -f1)
[ "$major" -ge 13 ] || die '需要 macOS 13 或更新版本。'
for cmd in xcrun codesign plutil shasum lsof; do
    command -v "$cmd" >/dev/null 2>&1 || die "缺少 $cmd，请检查 Apple 命令行开发工具。"
done
active="$PWD/infin.app"
previous="$PWD/infin.previous.app"
bundle=local.infin.menu
work=
lock=
cleanup() {
    case "$work" in "$PWD"/.infin-build.????????) rm -rf -- "$work" ;; esac
    if [ "$lock" = "$PWD/.infin-build-lock" ]; then rmdir "$lock" 2>/dev/null || true; fi
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
if [ "$action" != --check ]; then
    mkdir -m 700 "$PWD/.infin-build-lock" ||
        die '此目录中已有构建或回退操作。请等待完成，异常中断后可解压到新目录重试。'
    lock="$PWD/.infin-build-lock"
fi
present() { [ -e "$1" ] || [ -L "$1" ]; }
check_existing() {
    [ -d "$1" ] && [ ! -L "$1" ] || die "不可替换该路径 $1"
    [ "$(plutil -extract CFBundleIdentifier raw -o - "$1/Contents/Info.plist")" = "$bundle" ] ||
        die '已有目录不属于 infin，已停止操作。'
    codesign --verify --deep --strict "$1" || die '现有 app 未通过本机签名验证，请另用空目录构建。'
    for exe in MacOS/infin Helpers/infin-console Helpers/sing-box; do
        if [ -f "$1/Contents/$exe" ] && lsof -t "$1/Contents/$exe" >/dev/null 2>&1; then
            die 'infin 或其本机服务仍在运行。请在菜单栏选择「停止并退出」后重试。'
        fi
    done
}

# No prior copy is deleted, even when an interrupted move needs manual repair.
if [ "$action" = --rollback ]; then
    check_existing "$previous"
    if ! present "$active"; then
        mv "$previous" "$active"
        printf '%s\n' '已从上一版恢复本机应用。'
        exit 0
    fi
    check_existing "$active"
    swap="$PWD/infin.swap-$$.app"
    if present "$swap"; then die '回退暂存路径已存在，请检查目录。'; fi
    mv "$active" "$swap"
    if ! mv "$previous" "$active"; then
        mv "$swap" "$active"
        die '回退失败，已保留当前版本。'
    fi
    mv "$swap" "$previous" || die "回退已完成，原版本保留在 $swap"
    printf '%s\n' '已交换当前和上一个本机应用。用户配置保持不变。'
    exit 0
fi

for tool in swiftc lipo; do
    xcrun --find "$tool" >/dev/null || die "未找到 $tool，请检查 Apple 命令行开发工具。"
done
sdk=$(xcrun --sdk macosx --show-sdk-path)
[ -d "$sdk" ] || die '缺少 Apple macOS SDK。'
[ -f SHA256SUMS.txt ] && [ ! -L SHA256SUMS.txt ] || die '缺少文件清单，请使用完整的 macOS 本机构建套件。'
verify_input() {
    [ -f "$1" ] && [ ! -L "$1" ] || die "缺失或不接受符号链接 $1"
    digest=$(shasum -a 256 "$1" | awk '{print $1}')
    [ -n "$digest" ] && grep -Fqx "$digest  $1" SHA256SUMS.txt || die "文件校验失败 $1"
}
for file in build.sh Build.command CheckHost.sh Menu.swift DesktopSupport.swift DesktopSupportTests.swift infin.icns VERSION LICENSE-sing-box.txt; do
    verify_input "$file"
done
[ -d notices ] && [ ! -L notices ] || die '缺少随附许可目录。'
notices='Go-LICENSE.txt Go-additional-LICENSES.txt GPLv3.txt js-yaml-LICENSE.txt jsQR-LICENSE.txt Lucide-LICENSE.txt Manrope-LICENSE.txt qrcode-LICENSE.txt x-net-LICENSE.txt x-sys-LICENSE.txt'
for file in $notices; do verify_input "notices/$file"; done
version=$(sed -n '1p' VERSION)
number=$(sed -n '2p' VERSION)
printf '%s\n' "$version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+$' || die '应用版本无效。'
printf '%s\n' "$number" | grep -Eq '^[1-9][0-9]*$' || die '构建号无效。'
[ ! -L payload ] || die '不接受软链接目录。'
for arch in arm64 x86_64; do
    [ ! -L "payload/$arch" ] || die '不接受软链接目录。'
    for binary in infin-console sing-box; do
        file="payload/$arch/$binary"
        verify_input "$file"
        raw_arch=$(xcrun lipo "$file" -archs) || die "无法读取架构 $file"
        [ "$(printf '%s\n' "$raw_arch" | awk 'NF==1 {print $1}')" = "$arch" ] || die "架构不符 $file"
    done
done
work=$(mktemp -d "$PWD/.infin-build.XXXXXXXX")
native=$(uname -m)
case "$native" in arm64|x86_64) ;; *) die '无法识别本机架构。' ;; esac
compile() {
    target=$1
    shift
    xcrun swiftc -sdk "$sdk" -parse-as-library -swift-version 5 -target "$target-apple-macosx13.0" \
        -module-cache-path "$work/cache" DesktopSupport.swift Menu.swift \
        -framework AppKit -framework WebKit -framework ServiceManagement "$@"
}
xcrun swiftc -sdk "$sdk" -parse-as-library -swift-version 5 -target "$native-apple-macosx13.0" \
    -module-cache-path "$work/cache" DesktopSupport.swift DesktopSupportTests.swift -o "$work/support-tests"
"$work/support-tests"
if [ "$action" = --check ]; then
    for arch in arm64 x86_64; do compile "$arch" -typecheck; done
    for binary in infin-console sing-box; do
        cp "payload/$native/$binary" "$work/$binary"
        chmod 755 "$work/$binary"
        codesign --force -s - --timestamp=none "$work/$binary"
        codesign --verify --strict "$work/$binary"
    done
    sh ./CheckHost.sh "$work/infin-console" "$work/sing-box" "$work/verify"
    printf '%s\n' "infin $version 双架构类型检查与 $native 本机服务检查通过。"
    exit 0
fi
app="$work/infin.app/Contents"
mkdir -p "$app/MacOS" "$app/Helpers" "$app/Resources/notices"
for arch in arm64 x86_64; do compile "$arch" -O -o "$work/infin-$arch"; done
universal() {
    xcrun lipo -create "$1" "$2" -output "$3"
    xcrun lipo "$3" -verify_arch arm64 x86_64
    chmod 755 "$3"
}
universal "$work/infin-arm64" "$work/infin-x86_64" "$app/MacOS/infin"
for binary in infin-console sing-box; do
    universal "payload/arm64/$binary" "payload/x86_64/$binary" "$app/Helpers/$binary"
done
cp infin.icns "$app/Resources/infin.icns"
cp LICENSE-sing-box.txt "$app/Resources/notices/"
for file in $notices; do cp "notices/$file" "$app/Resources/notices/"; done
cat > "$app/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>CFBundleIdentifier</key><string>$bundle</string>
<key>CFBundleName</key><string>infin</string>
<key>CFBundleDevelopmentRegion</key><string>zh-Hans</string>
<key>CFBundleExecutable</key><string>infin</string>
<key>CFBundleIconFile</key><string>infin.icns</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleVersion</key><string>$number</string>
<key>CFBundleShortVersionString</key><string>$version</string>
<key>LSMinimumSystemVersion</key><string>13.0</string>
<key>LSMultipleInstancesProhibited</key><true/>
<key>NSAppTransportSecurity</key><dict><key>NSExceptionDomains</key><dict><key>127.0.0.1</key><dict><key>NSExceptionAllowsInsecureHTTPLoads</key><true/></dict></dict></dict>
</dict></plist>
PLIST
plutil -lint "$app/Info.plist"
for binary in infin-console sing-box; do
    codesign --force -s - --timestamp=none "$app/Helpers/$binary"
    codesign --verify --strict "$app/Helpers/$binary"
done
codesign --force -s - --timestamp=none "$work/infin.app"
codesign --verify --deep --strict --verbose=1 "$work/infin.app"
sh ./CheckHost.sh "$app/Helpers/infin-console" "$app/Helpers/sing-box" "$work/verify"
if present "$active"; then
    check_existing "$active"
    if present "$previous"; then
        check_existing "$previous"
        older="$PWD/infin.saved-$(date -u +%Y%m%d-%H%M%S).app"
        if present "$older"; then die '备份路径冲突，请稍后重试。'; fi
        mv "$previous" "$older"
    fi
    mv "$active" "$previous"
    if ! mv "$work/infin.app" "$active"; then
        mv "$previous" "$active"
        die '替换失败，已保留原应用。'
    fi
else
    mv "$work/infin.app" "$active"
fi
printf '%s\n' "已生成 infin $version 的双架构应用 $active，使用本机临时签名，未经 Apple 公证。"
if [ "$action" = --launch ]; then open "$active"; fi
