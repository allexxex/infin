#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p .build
testdir=$(mktemp -d "$PWD/.build/strategy.XXXXXXXX")
trap 'rm -rf "$testdir"' EXIT
for file in Bridge/*.go; do
  if [[ "$file" != Bridge/bridge*.go ]]; then cp "$file" "$testdir/"; fi
done
cp Bridge/asn.bin Bridge/country.bin Tests/*_test.go "$testdir/"
cd "$testdir"
cat >go.mod <<'MOD'
module infin.local/tunneltest

go 1.26.0

require (
    golang.org/x/net v0.58.0
    golang.org/x/sys v0.49.0
)
MOD
cat >go.sum <<'SUM'
golang.org/x/net v0.58.0 h1:ynWG7rqYi4ccpTEuPZ2QGWHktVEM9DMCj9yzDE0Q7To=
golang.org/x/net v0.58.0/go.mod h1:YwCddHnFlT7eLQqVprV19OnhLGtc5xOKgE0RyqgfWAU=
golang.org/x/sys v0.49.0 h1:XbzkgYJHdqh/8m2Uu0W/dQv8nktxx4BFHp1M0gROTXA=
golang.org/x/sys v0.49.0/go.mod h1:hNLxWAXmnKAxqDtdwIYC4bM9oQPEecfsnNMuSxOs3og=
SUM
GOWORK=off go test -mod=readonly -count=1 -v .

