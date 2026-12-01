// Reproduces finding 1 against a live node: the same MsgRun, sent twice
// through @gnolang/gno-js-client 4.0.0's executePackage. Without a package
// type it runs. With the type gnokey sets (MPUserProd) the node refuses it as
// unauthorized, because the client signs the type in protobuf JSON while the
// node checks the signature against amino JSON.
//
//   node demo/live-run.mjs <rpc url> <file holding a funded test mnemonic>
//
// Each run costs two small fees. Use a testnet or local key only.

import { readFileSync } from "node:fs";
import { join, dirname } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const [rpc, mnemonicFile] = process.argv.slice(2);
if (!rpc || !mnemonicFile) {
  console.error("usage: live-run.mjs <rpc url> <mnemonic file>");
  process.exit(2);
}
const here = dirname(fileURLToPath(import.meta.url));
const mod = (p) => import(pathToFileURL(join(here, "../adapters/js/clients/v4/node_modules", p, "dist/index.mjs")).href);
const gno = await mod("@gnolang/gno-js-client");
const tm2 = await mod("@gnolang/tm2-js-client");

const wallet = await gno.GnoWallet.fromMnemonic(readFileSync(mnemonicFile, "utf8").trim());
wallet.connect(await gno.GnoJSONRPCProvider.create(rpc));
const address = await wallet.getAddress();
const status = await wallet.getProvider().getStatus();
console.log(`signer ${address} on ${status.node_info.network}`);

const body = 'package main\n\nfunc main() {\n\tprintln("signed and run")\n}\n';
const mpUserProd = Buffer.concat([Buffer.from([0x0a, 10]), Buffer.from("MPUserProd")]);
const fee = { gas_wanted: 5000000n, gas_fee: "5000000ugnot" };

async function attempt(label, withType) {
  const pkg = {
    name: "main",
    path: "",
    files: [{ name: "main.gno", body }],
    ...(withType && { type: { type_url: "/gno.MemPackageType", value: mpUserProd } }),
  };
  process.stdout.write(`\n${label}\n  `);
  try {
    const res = await wallet.executePackage(pkg, tm2.TransactionEndpoint.BROADCAST_TX_COMMIT, undefined, undefined, fee);
    const out = res.deliver_tx?.ResponseBase?.Data ? Buffer.from(res.deliver_tx.ResponseBase.Data, "base64").toString().trim() : "";
    console.log(`accepted: tx ${res.hash} at height ${res.height}, output "${out}"`);
  } catch (e) {
    const text = String(e.log || e.message || e);
    const lines = text.split("\n");
    const why = lines.find((l) => /signature verification/i.test(l)) || lines.find((l) => /unauthorized/i.test(l)) || lines[0];
    console.log(`refused: ${e.constructor?.name || "Error"}: ${why.replace(/^.*? - /, "").trim()}`);
  }
}

await attempt("1. executePackage, package type unset:", false);
await attempt("2. executePackage, package type MPUserProd (what gnokey run sets):", true);
