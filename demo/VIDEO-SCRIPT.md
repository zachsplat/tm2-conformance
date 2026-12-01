# Demo video script (about 3 minutes)

Screen: a terminal and a browser. Voice: Zach.

## 0:00 What it is (browser, README)

"Gno wallets don't sign the bytes they send. They build a JSON document, sort it, escape it the way Go does, and sign that. The node rebuilds the same document and checks the signature. One byte off, and the node says unauthorized. Since gno 1.8, the node also refuses any transaction that isn't encoded in exactly one canonical way. tm2-conformance is a shared test set for getting both right."

## 0:30 One vector (terminal, `demo/demo.cast` or live)

Show `head -c 600 vectors/v1/vectors.jsonl`.

"Each vector is a transaction plus what the node expects: the payload each signer signs, the signature, the canonical bytes and the hash. Forty-six of them: calls, deploys, memos with odd characters, big numbers, two signers, session keys."

## 0:55 Run the clients (terminal)

Run `./run.sh check`.

"The checker runs the Go client and two versions of the JavaScript client, through both their signing call and their wallet methods, and judges each transaction the way a node does. The Go client passes everything it can express. The old JavaScript release diverges on ten vectors; the new one fixed most of them, but two still fail."

## 1:30 The bug, live (terminal)

Run `node demo/live-run.mjs <rpc> <test mnemonic file>`.

"Here's one of them against a real node. Same MsgRun, sent twice through the JavaScript wallet. Without the package type it runs. With the type that gnokey itself sets, the node refuses it: signature verification failed. The client signs that field in protobuf JSON, the node checks amino JSON." Show the two renderings from `docs/FINDINGS.md`.

## 2:05 Gno side (browser, gnoweb)

Open `https://onyx.testnets.gno.land/r/g1vyc2jesk5sw3j746630mw4du9cz7g2c0mmzpdl/conformance`.

"The vector set is registered on the testnet by its hash, and each client result is recorded with who submitted it, so a result points at exact inputs. Anyone can submit one." Click the set, then `:payload`. "This page is rendered on chain by our signdoc package: the exact bytes a wallet signs to submit a result here. The same package is tested with gno test against the vectors."

## 2:40 Close

"Clone it, run one command, and add your client or wallet with a small adapter. Links in the description."

## Recording notes

- Run `./run.sh check` once before recording so `npm ci` does not show.
- For the live step use the testnet key's mnemonic file, never a real key, and do not show the file's contents.
- `demo/demo.cast` is a terminal recording of `demo/demo.sh` (play with `asciinema play demo/demo.cast`).
