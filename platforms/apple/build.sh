#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"
selection=all
schemes=(Infin InfinTV)
case "${1:-all}" in
  ios) selection=ios; schemes=(Infin) ;;
  devices) selection=devices ;;
  generate|all) ;;
  *) echo '用法：bash build.sh [ios|devices|all|generate]' >&2; exit 2 ;;
esac
if [[ ! -f .build/framework-platform || "$(cat .build/framework-platform)" != "$selection" ]]; then
  bash build-engine.sh "$selection"
fi
for source in Bridge/*.go Bridge/*.go.in Bridge/*.cjs Bridge/*.bin Bridge/Tools/go.mod Bridge/Tools/go.sum build-engine.sh; do
  if [[ ! -f Frameworks/Tunnel.xcframework/Info.plist || "$source" -nt Frameworks/Tunnel.xcframework/Info.plist ]]; then
    bash build-engine.sh "$selection"
    break
  fi
done
for spec in App/Info.plist Tunnel/Info.plist Shared/Network.entitlements; do plutil -lint "$spec"; done
xcodegen generate --spec project.yml
if [[ "${1:-}_" == 'generate_' ]]; then exit 0; fi
for scheme in "${schemes[@]}"; do
  case "$scheme" in
    Infin) platform=iOS ;;
    InfinTV) platform=tvOS ;;
  esac
  xcodebuild -project Infin.xcodeproj -scheme "$scheme" -configuration "${INFIN_CONFIGURATION:-Debug}" \
    -destination "generic/platform=$platform" -derivedDataPath "$PWD/.build/DerivedData" \
    CODE_SIGNING_ALLOWED=NO CODE_SIGNING_REQUIRED=NO build
done

