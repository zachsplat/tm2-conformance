#!/usr/bin/env bash
# tm2-conformance runner.
#
#   ./run.sh gen     rebuild vectors/v1 and the Gno vector test from cases/
#   ./run.sh check   run every client adapter and judge it (writes reports/)
#   ./run.sh gno     gno test the Gno package and realm
#   ./run.sh test    go test, then gno
#   ./run.sh all     gen, test, check
#
# Needs Go 1.25+, Node 20+ and, for the gno step, the gno binary on PATH or
# in $GNO. check exits 1 when a client diverges on a vector that known.json
# does not document.
set -euo pipefail
cd "$(dirname "$0")"

GNO=${GNO:-gno}
V=vectors/v1

# label | mode | command that prints results JSONL
clients=(
  "gnoclient v1.8.0|builders|go run ./adapters/gnoclient $V"
  "@gnolang/gno-js-client 4.0.0|sign|node adapters/js/run.mjs adapters/js/clients/v4 sign $V/vectors.jsonl $V/keys.json"
  "@gnolang/gno-js-client 4.0.0|wallet|node adapters/js/run.mjs adapters/js/clients/v4 wallet $V/vectors.jsonl $V/keys.json"
  "@gnolang/gno-js-client 3.1.0|sign|node adapters/js/run.mjs adapters/js/clients/v3 sign $V/vectors.jsonl $V/keys.json"
  "@gnolang/gno-js-client 3.1.0|wallet|node adapters/js/run.mjs adapters/js/clients/v3 wallet $V/vectors.jsonl $V/keys.json"
)

slug() { echo "$1-$2" | tr -c 'a-zA-Z0-9.\n-' '-' | sed 's/^-*//'; }

gen() { go run ./cmd/gen -cases cases -out "$V"; }

js_deps() {
  for d in adapters/js/clients/*/; do
    [ -d "$d/node_modules" ] || (cd "$d" && npm ci --no-audit --no-fund --silent)
  done
}

check() {
  js_deps
  mkdir -p reports
  go build -o reports/.check ./cmd/check
  local failed=0
  : > reports/SUMMARY.txt
  for c in "${clients[@]}"; do
    IFS='|' read -r label mode cmd <<<"$c"
    local s; s=$(slug "$label" "$mode")
    $cmd > "reports/$s.results.jsonl"
    echo "== $label ($mode)"
    if ! reports/.check -vectors "$V" -client "$label ($mode)" -known known.json \
        -json "reports/$s.report.json" "reports/$s.results.jsonl" | tee "reports/$s.check.txt"; then
      failed=1
    fi
    printf '%s  results sha256 %s\n' "$(tail -1 "reports/$s.check.txt")" \
      "$(sha256sum "reports/$s.results.jsonl" | cut -c1-64)" >> reports/SUMMARY.txt
  done
  rm -f reports/.check
  echo; cat reports/SUMMARY.txt
  return $failed
}

gnotest() { (cd gno && "$GNO" test ./...); }

case "${1:-all}" in
  gen) gen ;;
  check) check ;;
  gno) gnotest ;;
  test) go test ./... && gnotest ;;
  all) gen && go test ./... && gnotest && check ;;
  *) sed -n '2,13p' "$0"; exit 2 ;;
esac
