# Findings

Run of 2026-12-01 against vector set `tm2-tx-v1` (46 vectors, reference github.com/gnolang/gno v1.8.0). Current numbers are in `reports/SUMMARY.txt`.

| client | API | pass | diverge | skip |
|---|---|---|---|---|
| gnoclient (Go) v1.8.0 | `New*Tx` builders, `SignerFromKeybase.Sign` | 44 | 0 | 2 |
| @gnolang/gno-js-client 4.0.0 + tm2-js-client 4.0.0 | `Wallet.signTransaction` | 44 | 2 | 0 |
| same | `GnoWallet` methods (`callMethod`, `deployPackage`, ...) | 34 | 2 | 10 |
| @gnolang/gno-js-client 3.1.0 + tm2-js-client 3.3.0 | `Wallet.signTransaction` | 36 | 10 | 0 |
| same | `GnoWallet` methods | 27 | 9 | 10 |

The skips are vectors the API cannot express: gnoclient builds one message type per tx; the `GnoWallet` methods take no memo, one message per tx, and coin amounts as JS numbers (so nothing above 2^53).

## 1. gno-js-client signs `MemPackage.type` in protobuf JSON; the node verifies amino JSON (open in 4.0.0)

Vectors: `addpkg/type-mpuserall`, `run/type-mpuserprod`.

`MemPackage` has a `type` field. `gnokey maketx addpkg` sets it to `MPUserAll` and `gnokey maketx run` to `MPUserProd`, so it is present in ordinary deploy and run transactions. In amino it is an interface value, and the node renders it in the sign document as:

```json
"type":{"@type":"/gno.MemPackageType","value":"MPUserAll"}
```

gno-js-client's `MemPackage` type accepts it (`type?: Any`) and encodes it correctly in the tx bytes: the node decodes the tx, and the bytes are canonical. But `decodeTxMessages` builds the sign document with `MsgAddPackage.toJSON` / `MsgRun.toJSON`, which render the field as a protobuf `Any`:

```json
"type":{"type_url":"/gno.MemPackageType","value":"CglNUFVzZXJBbGw="}
```

The signed bytes differ from what the node verifies, so the node refuses the tx with `signature verification failed`. `deployPackage`, `executePackage` and `signTransaction` are all affected whenever `type` is set; the `info` field goes through the same path (the node refuses a non-nil `info` anyway).

Reproduced on a local gno v1.8.0 node with `demo/live-run.mjs` (the same MsgRun through `executePackage`, without and with the type):

```
1. executePackage, package type unset:
  accepted: tx ... output "signed and run"

2. executePackage, package type MPUserProd (what gnokey run sets):
  refused: UnauthorizedError: signature verification failed; verify correct account, sequence, and chain-id
```

On the Onyx testnet only allowlisted addresses may send MsgRun (`gnokey query params/vm:p:run_submitters`), so there the first transaction is also refused, with "not authorized to send MsgRun". That check runs after signature verification: the first transaction passes the signature check and the second does not.

Workaround for callers: leave `type` unset. A fix in the client would render `type` and `info` as amino JSON (`{"@type": type_url, "value": <decoded value>}`) in `decodeTxMessages`, as it already does for session public keys.

Status: reported upstream as https://github.com/gnolang/gno-js-client/issues/288, with a fix proposed in https://github.com/gnolang/gno-js-client/pull/289 (with the fix, both vectors pass in sign and wallet modes).

## Fixed in 4.0.0 (found in 3.1.0)

These diverge on gno-js-client 3.1.0 / tm2-js-client 3.3.0 and pass on 4.0.0, released 2026-11-30. They show what the set catches; anyone still on 3.x is affected.

- U+2028 and U+2029 in a string (arguments, memo, package source) were signed raw; Go escapes them as `\u2028` and `\u2029`. Vectors `call/line-separators`, `memo/u2028`, `addpkg/source-escapes`.
- `MsgRun.max_send` was not in the 3.x protobuf types, so the field was dropped from the tx. Vector `run/max-send`.
- `MsgCreateSession` signed empty `spend_limit` and zero `spend_period` instead of leaving them out (the Go struct marks them `omitempty`), and signed ed25519 and multisig session keys as protobuf `Any`. Vectors `session/create-*`.

## What the clients agree on

All three clients produce identical payloads, signatures and canonical bytes for: amounts and account numbers above 2^53 (through the low-level API), the `<`, `>` and `&` escapes, control characters (including the `\b` and `\f` short forms Go 1.22 introduced), astral-plane characters, `args` absent versus one empty argument, multi-coin `send` and `max_deposit`, realm-path denoms with `/` and `:`, `gas_wanted` at 2^60 - 1, two signers with separate account numbers, and the three session messages.

---

## Issue as filed: gnolang/gno-js-client#288

**Title:** Sign document renders `MemPackage.type` as a protobuf Any, so the node refuses the signature

**Body:**

`deployPackage`, `executePackage` and `signTransaction` produce a signature the node refuses when the `MemPackage` has `type` set, which is how `gnokey maketx addpkg` (`MPUserAll`) and `gnokey maketx run` (`MPUserProd`) build their messages.

The tx bytes are fine: the node decodes them and they pass the canonical-encoding check. The sign document is not. `decodeTxMessages` renders the field with `MsgAddPackage.toJSON` / `MsgRun.toJSON`:

```json
"type":{"type_url":"/gno.MemPackageType","value":"CglNUFVzZXJBbGw="}
```

while the node builds the sign document with amino JSON:

```json
"type":{"@type":"/gno.MemPackageType","value":"MPUserAll"}
```

Reproduction with 4.0.0 (`@gnolang/gno-js-client` 4.0.0, `@gnolang/tm2-js-client` 4.0.0), against a gno v1.8.0 node:

```js
const pkg = {
  name: "main", path: "",
  files: [{ name: "main.gno", body: 'package main\n\nfunc main() { println("hi") }\n' }],
  type: { type_url: "/gno.MemPackageType", value: Uint8Array.from([0x0a, 10, ...Buffer.from("MPUserProd")]) },
};
await wallet.executePackage(pkg, TransactionEndpoint.BROADCAST_TX_COMMIT, undefined, undefined,
  { gas_wanted: 5000000n, gas_fee: "5000000ugnot" });
// UnauthorizedError: signature verification failed; verify correct account, sequence, and chain-id
```

The same call without `type` is accepted. A runnable version and the expected payload bytes are in https://github.com/zachsplat/tm2-conformance (vectors `addpkg/type-mpuserall` and `run/type-mpuserprod`, script `demo/live-run.mjs`).

Suggested fix: in `decodeTxMessages`, render `package.type` (and `package.info`) as `{"@type": type_url, "value": <amino-decoded value>}`, the way `pubKeyAnyToAminoJson` already does for session keys. For `/gno.MemPackageType` the value is the string in field 1.
