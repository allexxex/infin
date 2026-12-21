#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"
mkdir -p .build
if [[ -z "${SING_BOX_TEST:-}" ]]; then
  echo 'SING_BOX_TEST 未设置，跳过标准内核 1.14.9 检查及其回环路由测试。'
fi
if [[ -z "${SING_BOX_EXTENDED_TEST:-}" ]]; then
  echo 'SING_BOX_EXTENDED_TEST 未设置，跳过增强内核对网络策略组、模块、域名匹配和命中提醒的最终校验。'
fi
xcrun swiftc -swift-version 5 App/WebImportRequest.swift Tests/WebImportTests.swift -o .build/web-import-tests
.build/web-import-tests
xcrun swiftc -swift-version 5 App/TrafficSnapshot.swift Tests/TrafficTests.swift -o .build/traffic-tests
.build/traffic-tests
node Tests/offline.cjs --fixture .build/apple-file.json
xcrun swiftc -swift-version 5 -parse-as-library .build/NetworkPath.swift -o .build/path-tests
.build/path-tests
xcrun swiftc -swift-version 5 Shared/Profile.swift App/Measurements.swift Tests/FileLayoutTests.swift -o .build/layout-tests
.build/layout-tests .build
INFIN_APPLE_TEST_DIR="$PWD/.build" bash Tests/test-bridge.sh
if [[ -f .build/sing-box-1.14.9.tar.gz ]]; then
  bash Tests/test-box.sh .build/sing-box-1.14.9.tar.gz
else
  echo '未找到固定版本源码压缩包，跳过嵌入内核测速测试。'
fi
xcrun swiftc -swift-version 5 -framework JavaScriptCore Shared/Profile.swift App/Decoder.swift Tests/PolicyTests.swift -o .build/policy-tests
.build/policy-tests
if [[ -n "${SING_BOX_TEST:-}" ]]; then
  for input in .build/runtime-rules-{false,true}.json; do "$SING_BOX_TEST" check -c "$input"; done
fi

