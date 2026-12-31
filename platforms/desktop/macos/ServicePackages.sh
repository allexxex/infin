#!/bin/sh
# Build local Installer packages. No installation or system changes at build time.
set -eu
umask 022
[ "$#" -eq 3 ] && [ "$(id -u)" != 0 ] || exit 1
app=$1
work=$2
version=$3
label=local.infin.menu.tun.local
payload="$work/local-payload"
install="$work/install-scripts"
remove="$work/remove-scripts"
resources="$app/Resources"
mkdir -p "$payload/Library/PrivilegedHelperTools" "$payload/Library/LaunchDaemons" "$install" "$remove"
program="$payload/Library/PrivilegedHelperTools/$label"
plist="$payload/Library/LaunchDaemons/$label.plist"
cp "$app/Helpers/infin-tun" "$program"
chmod 755 "$program"
codesign --verify --strict "$program"
cat > "$plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key><string>$label</string>
<key>ProgramArguments</key><array><string>/Library/PrivilegedHelperTools/$label</string></array>
<key>AssociatedBundleIdentifiers</key><array><string>local.infin.menu</string></array>
<key>Sockets</key><dict><key>Control</key><dict>
<key>SockType</key><string>stream</string>
<key>SockPathName</key><string>/private/var/run/$label.sock</string>
<key>SockPathMode</key><integer>438</integer>
</dict></dict>
</dict></plist>
PLIST
plutil -lint "$plist"
# The fixed, root-owned files belong only to this package. Never replace a
# symlink or another program at the reserved paths, even for a repair.
cat > "$install/preinstall" <<'PRE'
#!/bin/sh
set -eu
[ "$3" = "/" ] || exit 1
label=local.infin.menu.tun.local
plist="/Library/LaunchDaemons/$label.plist"
tool="/Library/PrivilegedHelperTools/$label"
[ ! -L "$plist" ] && [ ! -L "$tool" ] || exit 1
if [ -e "$plist" ] || [ -e "$tool" ]; then
    /usr/sbin/pkgutil --pkg-info "$label" >/dev/null || exit 1
    [ ! -e "$plist" ] || [ "$(/usr/bin/plutil -extract Label raw -o - "$plist")" = "$label" ] || exit 1
fi
PRE
cat > "$install/postinstall" <<'POST'
#!/bin/sh
set -eu
[ "$3" = "/" ] || exit 1
label=local.infin.menu.tun.local
plist="/Library/LaunchDaemons/$label.plist"
tool="/Library/PrivilegedHelperTools/$label"
[ -f "$plist" ] && [ ! -L "$plist" ] && [ -f "$tool" ] && [ ! -L "$tool" ] || exit 1
/usr/bin/codesign --verify --strict "$tool"
/usr/sbin/chown root:wheel "$tool" "$plist"
/bin/chmod 755 "$tool"
/bin/chmod 644 "$plist"
if /bin/launchctl print "system/$label" >/dev/null 2>&1; then
    /bin/launchctl bootout "system/$label"
fi
/bin/launchctl bootstrap system "$plist"
/bin/launchctl print "system/$label" >/dev/null
POST
cat > "$remove/postinstall" <<'REMOVE'
#!/bin/sh
set -eu
[ "$3" = "/" ] || exit 1
label=local.infin.menu.tun.local
plist="/Library/LaunchDaemons/$label.plist"
tool="/Library/PrivilegedHelperTools/$label"
[ ! -L "$plist" ] && [ ! -L "$tool" ] || exit 1
if [ -f "$plist" ]; then
    [ "$(/usr/bin/plutil -extract Label raw -o - "$plist")" = "$label" ] || exit 1
    [ "$(/usr/bin/plutil -extract ProgramArguments.0 raw -o - "$plist")" = "$tool" ] || exit 1
else
    /usr/sbin/pkgutil --pkg-info "$label" >/dev/null || exit 1
fi
if /bin/launchctl print "system/$label" >/dev/null 2>&1; then
    /bin/launchctl bootout "system/$label"
fi
/bin/rm -f /Library/LaunchDaemons/local.infin.menu.tun.local.plist /Library/PrivilegedHelperTools/local.infin.menu.tun.local
/usr/sbin/pkgutil --forget "$label" >/dev/null 2>&1 || :
REMOVE
chmod 755 "$install/preinstall" "$install/postinstall" "$remove/postinstall"
for f in "$install/preinstall" "$install/postinstall" "$remove/postinstall"; do /bin/sh -n "$f"; done
/usr/bin/pkgbuild --identifier "$label" --version "$version.0" --root "$payload" \
    --install-location / --ownership recommended --scripts "$install" "$resources/Install-TUN.pkg"
/usr/bin/pkgbuild --identifier "$label.remove" --version "$version.0" --nopayload \
    --scripts "$remove" "$resources/Remove-TUN.pkg"
