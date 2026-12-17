#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"
for source in Bridge/*.go Bridge/*.go.in Bridge/*.cjs Bridge/*.bin Bridge/Tools/go.mod Bridge/Tools/go.sum build-engine.sh; do
  if [[ ! -f Frameworks/Tunnel.xcframework/Info.plist || "$source" -nt Frameworks/Tunnel.xcframework/Info.plist ]]; then
    bash build-engine.sh
    break
  fi
done
for spec in App/Info.plist Tunnel/Info.plist Shared/Network.entitlements; do plutil -lint "$spec"; done
xcodegen generate --spec project.yml
if [[ "${1:-}_" == 'generate_' ]]; then exit 0; fi
for scheme in Infin InfinTV; do
  case "$scheme" in
    Infin) platform=iOS ;;
    InfinTV) platform=tvOS ;;
  esac
  xcodebuild -project Infin.xcodeproj -scheme "$scheme" -configuration Debug \
    -destination "generic/platform=$platform" -derivedDataPath "$PWD/.build/DerivedData" \
    CODE_SIGNING_ALLOWED=NO CODE_SIGNING_REQUIRED=NO build
done

