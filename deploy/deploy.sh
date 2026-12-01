#!/usr/bin/env bash
# Deploys the signdoc package and the conformance realm, registers the vector
# set and its groups, and submits the results in reports/.
#
#   deploy/deploy.sh [onyx|local] [step...]
#
# steps: fund-check addpkg register results (default: all four, in order)
#
# The key is a testnet-only key kept outside the repository: KEYDIR must name
# a directory (mode 700) holding keys/, the gnokey home, and password, its
# passphrase (mode 600). Nothing here prints the key or the passphrase.
set -euo pipefail
cd "$(dirname "$0")/.."

NET=${1:-onyx}; shift || true
STEPS=${*:-fund-check addpkg register results}
KEYDIR=${KEYDIR:?set KEYDIR to the directory holding keys/ and password}
KEY=${KEY:-tavern-onyx}
GNOKEY=${GNOKEY:-gnokey}
case "$NET" in
  onyx)  REMOTE=https://rpc.onyx.testnets.gno.land:443; CHAIN=onyx-1 ;;
  local) REMOTE=http://127.0.0.1:26657; CHAIN=dev ;;
  *) echo "unknown network $NET"; exit 2 ;;
esac

ADDR=g1vyc2jesk5sw3j746630mw4du9cz7g2c0mmzpdl
PKG=gno.land/p/$ADDR/signdoc
REALM=gno.land/r/$ADDR/conformance
SET=tm2-tx-v1
MAN=vectors/v1/MANIFEST.json

tx() { # gnokey maketx <args...>, passphrase on stdin, output without key material
  "$GNOKEY" maketx "$@" -gas-fee "${FEE:-2000000ugnot}" -gas-wanted "${GAS:-20000000}" \
    -broadcast -chainid "$CHAIN" -remote "$REMOTE" -home "$KEYDIR/keys" \
    -insecure-password-stdin "$KEY" < "$KEYDIR/password"
}
json() { python3 -c "import json,sys; d=json.load(open(sys.argv[1])); print(eval(sys.argv[2], {'d': d}))" "$@"; }

for step in $STEPS; do
  echo "== $step ($NET)"
  case "$step" in
    fund-check)
      "$GNOKEY" query "auth/accounts/$ADDR" -remote "$REMOTE" | grep -E '"coins"|"sequence"' || true ;;
    addpkg)
      FEE=2000000ugnot GAS=150000000 tx addpkg -pkgpath "$PKG" -pkgdir gno/p/signdoc
      FEE=2000000ugnot GAS=150000000 tx addpkg -pkgpath "$REALM" -pkgdir gno/r/conformance ;;
    register)
      tx call -pkgpath "$REALM" -func RegisterSet -args "$SET" -args "$(json $MAN "d['sha256']")" \
        -args "$(json $MAN "d['vectors']")" -args "$(json $MAN "d['reference']")" \
        -args "https://github.com/zachsplat/tm2-conformance/tree/main/vectors/v1"
      for g in $(json $MAN "' '.join(sorted(d['groups']))"); do
        tx call -pkgpath "$REALM" -func AddGroup -args "$SET" -args "$g" \
          -args "$(json $MAN "d['group_sha256']['$g']")" -args "$(json $MAN "d['groups']['$g']")"
      done ;;
    results)
      for r in reports/*.report.json; do
        res=${r%.report.json}.results.jsonl
        client=$(json "$r" "d['client'].rsplit(' (', 1)[0]")
        mode=$(json "$r" "d['client'].rsplit(' (', 1)[1].rstrip(')')")
        c() { json "$r" "d['counts'].get('$1', 0)"; }
        tx call -pkgpath "$REALM" -func SubmitResult -args "$SET" -args "$client" -args "$mode" \
          -args "$(c pass)" -args "$(c diverge)" -args "$(c refused)" -args "$(c skip)" \
          -args "$(sha256sum "$res" | cut -c1-64)"
      done ;;
    *) echo "unknown step $step"; exit 2 ;;
  esac
done
