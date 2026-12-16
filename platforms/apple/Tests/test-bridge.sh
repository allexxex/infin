#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p .build
testdir=$(mktemp -d "$PWD/.build/strategy.XXXXXXXX")
trap 'rm -rf "$testdir"' EXIT
cp Bridge/{smart,strategy,relay,udp}.go Tests/strategy_test.go "$testdir/"
cd "$testdir"
cat >go.mod <<'MOD'
module infin.local/tunneltest

go 1.26.0

require golang.org/x/net v0.58.0
MOD
cat >go.sum <<'SUM'
golang.org/x/net v0.58.0 h1:ynWG7rqYi4ccpTEuPZ2QGWHktVEM9DMCj9yzDE0Q7To=
golang.org/x/net v0.58.0/go.mod h1:YwCddHnFlT7eLQqVprV19OnhLGtc5xOKgE0RyqgfWAU=
SUM
GOWORK=off go test -mod=readonly -count=1 -v .

