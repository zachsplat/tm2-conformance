// Runs the vectors through the Gno JavaScript clients and writes one result
// line per vector, in the format cmd/check reads (see docs/PROTOCOL.md).
//
//   node adapters/js/run.mjs <clients dir> <mode> <vectors.jsonl> <keys.json>
//
// <clients dir> is adapters/js/clients/v4 or v3: a directory with its own
// node_modules holding one version of @gnolang/gno-js-client and
// @gnolang/tm2-js-client.
//
// Modes:
//   sign    builds the Tx from the clients' protobuf types and signs it with
//           Wallet.signTransaction(tx, decodeTxMessages, {accountNumber, sequence}).
//           Covers every vector.
//   wallet  goes through the high-level GnoWallet methods an app calls
//           (transferFunds, callMethod, deployPackage, executePackage). Covers
//           vectors with one message, one signer and an empty memo, since
//           those methods take no memo.
//
// No network is used: the wallet is connected to a stand-in provider that
// answers with the vector's chain ID and account state, and keeps the bytes
// the wallet would have broadcast.

import { readFileSync } from "node:fs";
import { join, resolve } from "node:path";
import { pathToFileURL } from "node:url";

const [clientsDir, mode, vectorsPath, keysPath] = process.argv.slice(2);
if (!clientsDir || !["sign", "wallet"].includes(mode) || !vectorsPath || !keysPath) {
  console.error("usage: run.mjs <clients dir> sign|wallet <vectors.jsonl> <keys.json>");
  process.exit(2);
}

const load = (pkg) => import(pathToFileURL(join(resolve(clientsDir), "node_modules", pkg, "dist", "index.mjs")).href);
const gno = await load("@gnolang/gno-js-client");
const tm2 = await load("@gnolang/tm2-js-client");

const keys = JSON.parse(readFileSync(keysPath, "utf8"));
const vectors = readFileSync(vectorsPath, "utf8").split("\n").filter(Boolean).map((l) => JSON.parse(l));

// A stand-in for a node. The wallet asks it for the chain ID and the account,
// and hands it the encoded tx to broadcast.
class StandInProvider {
  constructor(chainID, accounts) {
    this.chainID = chainID;
    this.accounts = accounts; // address -> { account_number, sequence }
    this.broadcast = [];
  }
  async getStatus() {
    return { node_info: { network: this.chainID } };
  }
  async getAccount(address) {
    const a = this.accounts[address];
    if (!a) throw new Error(`stand-in provider: no account ${address}`);
    return { BaseAccount: { address, account_number: a.account_number, sequence: a.sequence, coins: "", public_key: null } };
  }
  async getAccountNumber(address) {
    return this.getAccount(address).then((a) => a.BaseAccount.account_number);
  }
  async getAccountSequence(address) {
    return this.getAccount(address).then((a) => a.BaseAccount.sequence);
  }
  async sendTransaction(encodedTx) {
    this.broadcast.push(encodedTx);
    return { hash: "", height: "0" };
  }
  async estimateGas() {
    return 0;
  }
}

// Wraps the wallet's signer so the payload it signs is recorded.
function recordSignBytes(wallet, sink) {
  const signer = wallet.getSigner();
  const original = signer.signData.bind(signer);
  signer.signData = async (data) => {
    sink.push(Buffer.from(data).toString("base64"));
    return original(data);
  };
}

// An amino interface value in the vectors ({"@type", "value"}) as the
// protobuf Any the JS types take. For a registered string type, amino's
// binary form is the string as field 1.
function aminoAnyToProto(v) {
  if (v == null) return undefined;
  const s = Buffer.from(String(v.value), "utf8");
  const len = [];
  let n = s.length;
  do {
    let b = n & 0x7f;
    n >>>= 7;
    if (n) b |= 0x80;
    len.push(b);
  } while (n);
  return { type_url: v["@type"], value: Uint8Array.from([0x0a, ...len, ...s]) };
}

function memPackage(p) {
  return gno.MemPackage.fromPartial({
    name: p.name,
    path: p.path,
    files: (p.files || []).map((f) => ({ name: f.name, body: f.body })),
    type: aminoAnyToProto(p.type),
    info: aminoAnyToProto(p.info),
  });
}

// An amino public key ({"@type", "value"} or a multisig) as a protobuf Any.
function pubKeyToAny(k) {
  if (k["@type"] === "/tm.PubKeyMultisig") {
    return { type_url: k["@type"], value: tm2.PubKeyMultisig.encode({
      k: BigInt(k.threshold), pub_keys: k.pubkeys.map(pubKeyToAny),
    }).finish() };
  }
  // ed25519 and secp256k1 keys share the shape: the raw key as field 1.
  return { type_url: k["@type"], value: tm2.PubKeySecp256k1.encode({ key: Buffer.from(k.value, "base64") }).finish() };
}

function encodeMsg(m) {
  switch (m["@type"]) {
    case "/bank.MsgSend":
      return { type_url: m["@type"], value: gno.MsgSend.encode(gno.MsgSend.fromPartial({
        from_address: m.from_address, to_address: m.to_address, amount: m.amount,
      })).finish() };
    case "/vm.m_call":
      return { type_url: m["@type"], value: gno.MsgCall.encode(gno.MsgCall.fromPartial({
        caller: m.caller, send: m.send, max_deposit: m.max_deposit, pkg_path: m.pkg_path, func: m.func, args: m.args || [],
      })).finish() };
    case "/vm.m_addpkg":
      return { type_url: m["@type"], value: gno.MsgAddPackage.encode(gno.MsgAddPackage.fromPartial({
        creator: m.creator, package: memPackage(m.package), send: m.send, max_deposit: m.max_deposit,
      })).finish() };
    case "/vm.m_run":
      return { type_url: m["@type"], value: gno.MsgRun.encode(gno.MsgRun.fromPartial({
        caller: m.caller, send: m.send, max_deposit: m.max_deposit, package: memPackage(m.package), max_send: m.max_send || "",
      })).finish() };
    case "/auth.m_create_session":
      return { type_url: m["@type"], value: gno.MsgCreateSession.encode(gno.MsgCreateSession.fromPartial({
        creator: m.creator, session_key: pubKeyToAny(m.session_key), expires_at: BigInt(m.expires_at),
        allow_paths: m.allow_paths || [], spend_limit: m.spend_limit || "", spend_period: BigInt(m.spend_period || 0),
      })).finish() };
    case "/auth.m_revoke_session":
      return { type_url: m["@type"], value: gno.MsgRevokeSession.encode(gno.MsgRevokeSession.fromPartial({
        creator: m.creator, session_key: pubKeyToAny(m.session_key),
      })).finish() };
    case "/auth.m_revoke_all_sessions":
      return { type_url: m["@type"], value: gno.MsgRevokeAllSessions.encode(gno.MsgRevokeAllSessions.fromPartial({
        creator: m.creator,
      })).finish() };
    default:
      throw new Error(`adapter: no encoder for ${m["@type"]}`);
  }
}

// "5atom,1000ugnot" as the Map<string, number> the GnoWallet methods take.
// Returns null when an amount does not fit in a JS number exactly.
function coinsToFunds(coins) {
  const funds = new Map();
  if (!coins) return funds;
  for (const c of coins.split(",")) {
    const [, amount, denom] = c.match(/^(\d+)(.+)$/);
    if (BigInt(amount) > BigInt(Number.MAX_SAFE_INTEGER)) return null;
    funds.set(denom, Number(amount));
  }
  return funds;
}

const wallets = [];
for (const k of keys) {
  wallets.push(await gno.GnoWallet.fromMnemonic(k.mnemonic, { accountIndex: k.index }));
}

async function runSign(v) {
  const signBytes = [];
  let tx = {
    messages: v.msgs.map(encodeMsg),
    fee: { gas_wanted: BigInt(v.fee.gas_wanted), gas_fee: v.fee.gas_fee },
    signatures: [],
    memo: v.memo,
  };
  for (const s of v.signers) {
    const w = wallets[s.key];
    w.connect(new StandInProvider(v.chain_id, {}));
    recordSignBytes(w, signBytes);
    tx = await w.signTransaction(tx, gno.decodeTxMessages, { accountNumber: s.account_number, sequence: s.sequence });
  }
  const txBytes = Buffer.from(tm2.Tx.encode(tx).finish()).toString("base64");
  return { sign_bytes: signBytes, tx_bytes: txBytes };
}

async function runWallet(v) {
  if (v.msgs.length !== 1 || v.signers.length !== 1) return { skip: "the wallet methods build one message per tx" };
  if (v.memo !== "") return { skip: "the wallet methods take no memo" };
  const m = v.msgs[0];
  const s = v.signers[0];
  const w = wallets[s.key];
  const provider = new StandInProvider(v.chain_id, {
    [keys[s.key].address]: { account_number: s.account_number, sequence: s.sequence },
  });
  w.connect(provider);
  const signBytes = [];
  recordSignBytes(w, signBytes);
  const fee = { gas_wanted: BigInt(v.fee.gas_wanted), gas_fee: v.fee.gas_fee };
  const ep = tm2.TransactionEndpoint.BROADCAST_TX_SYNC;
  const funds = (c) => {
    const f = coinsToFunds(c);
    if (f === null) throw new SkipError("the wallet methods take amounts as JS numbers, and this amount is above 2^53");
    return f;
  };
  switch (m["@type"]) {
    case "/bank.MsgSend":
      await w.transferFunds(m.to_address, funds(m.amount), ep, fee);
      break;
    case "/vm.m_call":
      await w.callMethod(m.pkg_path, m.func, m.args || [], ep, funds(m.send), funds(m.max_deposit), fee);
      break;
    case "/vm.m_addpkg":
      await w.deployPackage(memPackage(m.package), ep, funds(m.send), funds(m.max_deposit), fee);
      break;
    case "/vm.m_run":
      await w.executePackage(memPackage(m.package), ep, funds(m.send), funds(m.max_deposit), fee, funds(m.max_send));
      break;
    case "/auth.m_create_session":
      if (!w.createSession) return { skip: "this version has no createSession" };
      await w.createSession(pubKeyToAny(m.session_key), BigInt(m.expires_at), m.spend_limit || "", m.allow_paths || [], ep, BigInt(m.spend_period || 0), fee);
      break;
    case "/auth.m_revoke_session":
      if (!w.revokeSession) return { skip: "this version has no revokeSession" };
      await w.revokeSession(pubKeyToAny(m.session_key), ep, fee);
      break;
    case "/auth.m_revoke_all_sessions":
      if (!w.revokeAllSessions) return { skip: "this version has no revokeAllSessions" };
      await w.revokeAllSessions(ep, fee);
      break;
    default:
      return { skip: `no wallet method for ${m["@type"]}` };
  }
  if (provider.broadcast.length !== 1) throw new Error("wallet did not broadcast exactly one tx");
  return { sign_bytes: signBytes, tx_bytes: provider.broadcast[0] };
}

class SkipError extends Error {}

for (const v of vectors) {
  let out;
  try {
    out = mode === "sign" ? await runSign(v) : await runWallet(v);
  } catch (e) {
    out = e instanceof SkipError ? { skip: e.message } : { refused: String(e && e.message ? e.message : e) };
  }
  process.stdout.write(JSON.stringify({ id: v.id, ...out }) + "\n");
}
