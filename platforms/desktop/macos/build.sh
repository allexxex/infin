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

for tool in swiftc clang lipo; do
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
for file in build.sh Build.command CheckHost.sh Menu.swift DesktopSupport.swift DesktopSupportTests.swift TunService.c ServicePackages.sh infin.icns VERSION LICENSE LICENSE-sing-box.txt; do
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

# Some Command Line Tools upgrades leave two declarations of SwiftBridging.
# Keep the current bridging.modulemap and mask only the redundant legacy map
# for this compiler invocation, including SDK .swiftinterface compilations.
overlay=
clt_swift=/Library/Developer/CommandLineTools/usr/include/swift
prepare_swift_overlay() {
    case "$(xcrun --find swiftc)" in
        /Library/Developer/CommandLineTools/*) ;;
        *) return 0 ;;
    esac
    legacy="$clt_swift/module.modulemap"
    current="$clt_swift/bridging.modulemap"
    [ -f "$legacy" ] && [ -f "$current" ] || return 0
    declaration='^[[:space:]]*module[[:space:]]+SwiftBridging[[:space:]]*[{]'
    grep -Eq "$declaration" "$current" && grep -Eq "$declaration" "$legacy" || return 0
    # Never hide a map that also declares other modules.
    if grep -E '^[[:space:]]*((explicit|framework|extern)[[:space:]]+)*module[[:space:]]+' "$legacy" | grep -Evq "$declaration"; then
        return 0
    fi
    overlay="$work/bridging.yaml"
    : > "$work/empty.modulemap"
    cat > "$overlay" <<VFS
{
  "version": 0,
  "overlay-relative": true,
  "roots": [{"type": "file", "name": "$legacy", "external-contents": "empty.modulemap"}]
}
VFS
    printf '%s\n' '检测到重复的 SwiftBridging 声明，仅在本次构建中忽略旧声明。'
}
compile_swift() {
    if [ -n "$overlay" ]; then
        set -- -vfsoverlay "$overlay" -Xcc -ivfsoverlay -Xcc "$overlay" "$@"
    fi
    xcrun swiftc -sdk "$sdk" -parse-as-library -swift-version 5 -module-cache-path "$work/cache" "$@"
}
prepare_swift_overlay
compile() {
    target=$1
    shift
    compile_swift -target "$target-apple-macosx13.0" DesktopSupport.swift Menu.swift \
        -framework AppKit -framework WebKit -framework ServiceManagement "$@"
}
compile_swift -target "$native-apple-macosx13.0" DesktopSupport.swift DesktopSupportTests.swift -o "$work/support-tests"
"$work/support-tests"
owner=$(id -u)
[ "$owner" != 0 ] || die '请用普通用户构建，不能以 root 身份绑定服务。'
distribution=0
if [ "${INFIN_DISTRIBUTION:-0}" = 1 ]; then distribution=1; fi
cdhash() {
    hash=$(codesign --display --arch "$1" --verbose=4 "$2" 2>&1 | awk -F= '/^CDHash=/{print $2;exit}')
    printf '%s\n' "$hash" | grep -Eq '^[a-f0-9A-F]{40}$' || die '无法读取控制台代码签名。'
    printf '%s' "$hash"
}
build_tun_service() {
    console_path=$1
    service_path=$2
    if [ "$action" = --check ]; then
        arm=$(cdhash "$native" "$console_path")
        intel=$arm
    else
        arm=$(cdhash arm64 "$console_path")
        intel=$(cdhash x86_64 "$console_path")
    fi
    xcrun --sdk macosx clang -isysroot "$sdk" -arch arm64 -arch x86_64 -mmacosx-version-min=13.0 \
        -std=gnu11 -fblocks -O2 -Wall -DINFIN_OWNER="$owner" -DINFIN_DISTRIBUTION="$distribution" \
        "-DINFIN_ARM_HASH=\"$arm\"" "-DINFIN_X86_HASH=\"$intel\"" \
        TunService.c -framework CoreFoundation -framework Security -framework SystemConfiguration -o "$service_path"
    codesign --force -s - --options runtime --timestamp=none "$service_path"
    codesign --verify --strict "$service_path"
    "$service_path" --self-test "$console_path" || die 'TUN 服务未通过本机签名握手测试。未安装服务或更改网络。'
    printf '%s\n' 'TUN 服务本机身份检查通过。未注册服务，未创建网卡。'
}
if [ "$action" = --check ]; then
    for arch in arm64 x86_64; do compile "$arch" -typecheck; done
    for binary in infin-console sing-box; do
        cp "payload/$native/$binary" "$work/$binary"
        chmod 755 "$work/$binary"
        codesign --force -s - --options runtime --timestamp=none "$work/$binary"
        codesign --verify --strict "$work/$binary"
    done
    build_tun_service "$work/infin-console" "$work/infin-tun"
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
cp LICENSE LICENSE-sing-box.txt "$app/Resources/notices/"
for file in $notices; do cp "notices/$file" "$app/Resources/notices/"; done
cat > "$app/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>CFBundleIdentifier</key><string>$bundle</string>
<key>CFBundleName</key><string>infin</string>
<key>CFBundleURLTypes</key><array><dict>
<key>CFBundleURLName</key><string>$bundle.import</string>
<key>CFBundleTypeRole</key><string>Viewer</string>
<key>CFBundleURLSchemes</key><array><string>infin</string></array>
</dict></array>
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
    codesign --force -s - --options runtime --timestamp=none "$app/Helpers/$binary"
    codesign --verify --strict "$app/Helpers/$binary"
done
build_tun_service "$app/Helpers/infin-console" "$app/Helpers/infin-tun"
mkdir -p "$app/Library/LaunchDaemons"
daemon="$app/Library/LaunchDaemons/$bundle.tun.plist"
cat > "$daemon" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key><string>$bundle.tun</string>
<key>BundleProgram</key><string>Contents/Helpers/infin-tun</string>
<key>AssociatedBundleIdentifiers</key><array><string>$bundle</string></array>
<key>Sockets</key><dict><key>Control</key><dict>
<key>SockType</key><string>stream</string>
<key>SockPathName</key><string>/private/var/run/local.infin.menu.tun.sock</string>
<key>SockPathMode</key><integer>438</integer>
</dict></dict>
</dict></plist>
PLIST
chmod 644 "$daemon"
plutil -lint "$daemon"
sh ./ServicePackages.sh "$app" "$work" "$version"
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
