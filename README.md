# tm2-conformance

Test vectors and a checker for how gno.land clients build and sign transactions, plus an on-chain registry for the vector sets and for client results.

A gno.land wallet does not sign the bytes it broadcasts. It signs a JSON document it builds itself: chain ID, account number, sequence, fee, memo and messages, keys sorted, escaped the way Go escapes. The node rebuilds that document from the transaction and checks the signature against it. If a client's document differs by one byte, the node refuses the transaction as unauthorized. Since gno v1.8.0 the node also refuses any transaction bytes that are not the canonical amino encoding. Every client (Go, JavaScript, wallets) has to get both exactly right, and until now there was no shared test set to check them against.

This repository is that test set:

- **46 vectors** in 9 groups (sends, calls, package deploys, `MsgRun`, memos, fees, account numbers, multi-message and multi-signer transactions, session keys). Each gives a transaction and the bytes the node expects: the payload each signer signs (both renderings the node accepts), the signature, the canonical transaction bytes and the hash.
- **A checker** that judges a client's output the way a v1.8.0 node does: decode, UTF-8, `ValidateBasic`, canonical encoding, signature over either payload rendering, and "is this the transaction the vector describes".
- **Adapters** for the Go client (`gnoclient`) and the JavaScript clients (`@gnolang/gno-js-client` with `@gnolang/tm2-js-client`, 4.0.0 and 3.1.0), through both their low-level signing call and their high-level wallet methods.
- **A Gno package**, `signdoc`, that renders the sign payload on chain, and is tested with `gno test` against the same vectors.
- **A Gno realm**, `conformance`, deployed on the gno.land testnet, that registers vector sets by sha256 and records client results by who submitted them.

The first run found a bug in the current JavaScript client: see [Findings](#findings).

## Results

`./run.sh check`, 2026-12-01:

| client | API | pass | diverge | skip |
|---|---|---|---|---|
| gnoclient (Go) v1.8.0 | `New*Tx` + `SignerFromKeybase.Sign` | 44 | 0 | 2 |
| @gnolang/gno-js-client 4.0.0 | `Wallet.signTransaction` | 44 | 2 | 0 |
| @gnolang/gno-js-client 4.0.0 | `GnoWallet` methods | 34 | 2 | 10 |
| @gnolang/gno-js-client 3.1.0 | `Wallet.signTransaction` | 36 | 10 | 0 |
| @gnolang/gno-js-client 3.1.0 | `GnoWallet` methods | 27 | 9 | 10 |

A skip is a vector the API cannot express (for example, the wallet methods take no memo). Details per vector are in `reports/`.

## Findings

1. **Open in gno-js-client 4.0.0:** when a `MemPackage` has its `type` set (as `gnokey` sets it for every `addpkg` and `run`), the client signs the field as a protobuf `Any` while the node verifies amino JSON, so the node refuses the transaction. Reproduced on a live node with `demo/live-run.mjs`.
2. **Fixed in 4.0.0, present in 3.1.0:** U+2028/U+2029 not escaped in the payload, `MsgRun.max_send` dropped, session messages signed with extra fields and with keys in the wrong JSON form.

Write-ups, the reproduction and a drafted upstream issue: [docs/FINDINGS.md](docs/FINDINGS.md).

## On chain

Deployed on the gno.land testnet (Onyx, chain `onyx-1`) from `g1vyc2jesk5sw3j746630mw4du9cz7g2c0mmzpdl`:

- realm `gno.land/r/g1vyc2jesk5sw3j746630mw4du9cz7g2c0mmzpdl/conformance`: https://onyx.testnets.gno.land/r/g1vyc2jesk5sw3j746630mw4du9cz7g2c0mmzpdl/conformance
- package `gno.land/p/g1vyc2jesk5sw3j746630mw4du9cz7g2c0mmzpdl/signdoc`: https://onyx.testnets.gno.land/p/g1vyc2jesk5sw3j746630mw4du9cz7g2c0mmzpdl/signdoc

Status: deployed on 2026-12-01. The package was added at block 1557007, the realm at block 1557008, the vector set `tm2-tx-v1` was registered at block 1557045 with its 9 group hashes, and the 5 results in `reports/` were submitted at blocks 1557055 to 1557059.

The realm's home page lists the registered set (`tm2-tx-v1`, by the sha256 in `vectors/v1/MANIFEST.json`) and the results submitted for it. Its `:payload` page shows, rendered on chain by `signdoc`, the exact payload a wallet signs to submit a result.

Anyone can submit a result for a registered set:

```sh
gnokey maketx call -pkgpath gno.land/r/g1vyc2jesk5sw3j746630mw4du9cz7g2c0mmzpdl/conformance \
  -func SubmitResult -args tm2-tx-v1 -args "my-client 1.2.3" -args sign \
  -args 46 -args 0 -args 0 -args 0 -args <sha256 of your results file> \
  -gas-fee 1000000ugnot -gas-wanted 20000000 -broadcast \
  -chainid onyx-1 -remote https://rpc.onyx.testnets.gno.land:443 <your key>
```

The four counts (pass, diverge, refused, skip) must add up to the set's size. Results are stored per submitter, so readers can weigh them by who sent them and rerun the set to check. Other realms can call `IsRegistered(sha256)` to check a vector-set hash.

## Running it

Needs Go 1.25+, Node 20+ and, for the Gno tests, `gno` v1.8.0 (`go install github.com/gnolang/gno/gnovm/cmd/gno@v1.8.0`). No network, keys or accounts are needed except for `gno test`, which fetches `avl`, `ufmt` and `uassert` from the chain.

```sh
./run.sh all     # rebuild vectors from cases/, go test, gno test, run every client
./run.sh check   # just the clients
./run.sh gen     # rebuild vectors/v1 after editing cases/
```

CI runs the same on every push and weekly, and fails if the vectors no longer rebuild byte for byte or if a client diverges in a way `known.json` does not document.

## Layout

```
cases/                 hand-written inputs: one JSON file per group, plus keys.json
vectors/v1/            generated: vectors.jsonl, keys.json, MANIFEST.json
internal/ref/          the reference: builds vectors with gno v1.8.0's own tm2 packages, judges results
cmd/gen/               cases -> vectors (and the Gno test file for signdoc)
cmd/check/             judges an adapter's results, writes reports
adapters/gnoclient/    Go client adapter
adapters/js/           JS client adapter; clients/v4 and clients/v3 pin the npm versions
gno/p/signdoc/         Gno package: the sign payload, rendered in Gno
gno/r/conformance/     Gno realm: vector-set registry and results
deploy/deploy.sh       deploys the package and realm, registers the set, submits results
demo/                  live reproduction of finding 1, demo script and recording
docs/PROTOCOL.md       vector, result and verdict formats
docs/FINDINGS.md       what the clients got wrong, and the drafted upstream issue
known.json             documented divergences, so CI fails only on new ones
reports/               the latest run: results, per-vector reports, SUMMARY.txt
```

## Adding a client

Write a program that reads `vectors/v1/vectors.jsonl` and `keys.json`, builds and signs each transaction through your client, and prints one JSON line per vector with the bytes it signed and the bytes it would broadcast (format in [docs/PROTOCOL.md](docs/PROTOCOL.md)). Then:

```sh
go run ./cmd/check -client "my-client 1.2.3 (sign)" results.jsonl
```

Add a line to `clients` in `run.sh` to keep it in CI. Wallet authors can run the same check against their signing path.

## Adding vectors

Add a case to the matching file in `cases/` (messages in amino JSON; `$key0`, `$key1` stand for the test addresses, `$pub0`, `$pub1` for their public keys) and run `./run.sh gen`. The generator refuses a case the node itself would refuse. A changed set gets a new name and a new on-chain registration; registered hashes never change.

## License

Apache-2.0. Built on the gno.land Go packages (github.com/gnolang/gno) and the `@gnolang` npm packages, all Apache-2.0.
