#!/usr/bin/env bash
# The terminal part of the demo, as recorded in demo/demo.cast:
#   asciinema rec -c demo/demo.sh demo/demo.cast
# Set RPC and MNEMONIC to also run the live reproduction of finding 1.
set -euo pipefail
cd "$(dirname "$0")/.."
say() { printf '\n\033[1m$ %s\033[0m\n' "$*"; sleep 1; }

say "head -c 600 vectors/v1/vectors.jsonl   # one vector: a tx and the bytes the node expects"
head -c 600 vectors/v1/vectors.jsonl; echo " ..."
sleep 2

say "./run.sh check   # every client, judged the way a gno v1.8.0 node judges a tx"
./run.sh check 2>/dev/null | grep -v '^  skip' | cut -c1-230 || true
sleep 2

say "(cd gno && gno test ./...)   # the Gno signdoc package against the same vectors, and the registry realm"
(cd gno && ${GNO:-gno} test ./... 2>&1 | grep -v GAS)
sleep 2

if [ -n "${RPC:-}" ] && [ -n "${MNEMONIC:-}" ]; then
  say "node demo/live-run.mjs \$RPC \$MNEMONIC   # finding 1 against a live node"
  node demo/live-run.mjs "$RPC" "$MNEMONIC"
fi
