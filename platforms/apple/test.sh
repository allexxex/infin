#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"
mkdir -p .build
node Tests/offline.cjs
bash Tests/test-bridge.sh
xcrun swiftc -swift-version 5 -framework JavaScriptCore Shared/Profile.swift App/Decoder.swift Tests/PolicyTests.swift -o .build/policy-tests
.build/policy-tests
if [[ -n "${SING_BOX_TEST:-}" ]]; then
  for input in .build/runtime-*.json; do "$SING_BOX_TEST" check -c "$input"; done
fi

