# Vector and result formats

## Vector set

`vectors/v1/` holds three files, all written by `go run ./cmd/gen` from `cases/`:

- `vectors.jsonl`: one vector per line, sorted by `id`.
- `keys.json`: the test keys with the address and public key each derives to.
- `MANIFEST.json`: vector counts, the sha256 of `vectors.jsonl` and of `keys.json`, and the sha256 of each group (the concatenated lines of that group, in file order). These are the values registered on chain.

A vector:

| field | meaning |
|---|---|
| `id` | `<group>/<name>`, unique |
| `note` | what the vector is for |
| `chain_id` | chain ID the signers sign for |
| `signers` | `[{key, account_number, sequence}]`, in the order the node expects signatures (the order signers first appear in the messages). `key` indexes `keys.json`. Numbers are decimal strings, since some exceed 2^53. |
| `fee` | `{gas_wanted, gas_fee}`: decimal string and one coin, as clients take them |
| `memo` | the memo |
| `msgs` | the messages in amino JSON, with `@type`, as the node renders them |
| `expect.sign_bytes` | base64, one per signer: the payload in the rendering nodes check first (fee as `{"amount":[...],"gas":"..."}`) |
| `expect.sign_bytes_legacy` | base64, one per signer: the older rendering (fee as `{"gas_fee":"...","gas_wanted":"..."}`), still accepted |
| `expect.signatures` | base64, one per signer: secp256k1 over sha256 of `sign_bytes`, RFC 6979 nonces, low S, 64 bytes r and s |
| `expect.tx_bytes` | base64, the canonical amino encoding of the signed tx |
| `expect.tx_hash` | upper-case hex sha256 of `tx_bytes`, the hash explorers show |

Every vector passes, at generation time, the checks below; a case that fails them is an error, not a vector.

Keys come from public test mnemonics on the path `m/44'/118'/<account>'/0/<index>`. They are for test vectors only.

## Adapter results

An adapter reads `vectors.jsonl` and `keys.json`, builds and signs each vector's tx through the client under test, and writes one JSON line per vector:

| field | meaning |
|---|---|
| `id` | the vector id |
| `sign_bytes` | base64, one per signer: the bytes the client handed to its signer |
| `tx_bytes` | base64: the bytes the client would broadcast |
| `refused` | set instead of the above when the client refuses to build or sign the tx (its error) |
| `skip` | set when the client's API cannot express the vector (why) |

Adapters must not reach the network. The JS adapter gives the wallet a stand-in provider that answers `getStatus` with the vector's chain ID and `getAccount` with its account number and sequence, and keeps what `sendTransaction` is given.

## Verdicts

`cmd/check` decodes `tx_bytes` and applies what a gno v1.8.0 node applies before it runs a tx, then compares with the reference:

1. The tx decodes as amino (`std.Tx`).
2. No string is invalid UTF-8 (`std.ValidateUTF8`).
3. `tx.ValidateBasic()` passes.
4. The bytes are the canonical encoding of what they decode to (`amino.CheckCanonical`). Nodes refuse any other encoding since v1.8.0, because a second encoding of the same tx would carry another hash.
5. Each signature's public key is the expected signer's, and the signature verifies over the sign document the node builds from the decoded tx, in either rendering (`std.VerifySignaturePayload`).
6. The decoded tx's sign document equals the vector's: same messages, fee and memo.
7. Each reported `sign_bytes` equals the reference's current or legacy payload.

| verdict | meaning |
|---|---|
| `pass` | all of the above hold |
| `diverge` | something failed: the node would refuse the tx, or it is a different tx, or the client signed different bytes |
| `refused` | the client would not build a tx the node accepts |
| `skip` | the adapter cannot express the vector through this client |

A pass whose `tx_bytes` differ from `expect.tx_bytes` gets a note: the node accepts it but the hash differs from the reference's. With RFC 6979 signatures that does not happen for a conforming client.

`known.json` lists divergences already documented in `docs/FINDINGS.md`; `check` exits 1 only for divergences not in it.
