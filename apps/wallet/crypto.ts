import type { Transaction } from "../lib/rpc";

export type Wallet = {
  address: string;
  publicKey: string;
  privateKey: CryptoKey;
};

const encoder = new TextEncoder();
export const fee = 10_000;
export const maxSupply = 2_100_000_000_000_000;
export const addressPattern = /^ybk[a-f0-9]{64}$/;

function hex(bytes: ArrayBuffer) {
  return Array.from(new Uint8Array(bytes), b => b.toString(16).padStart(2, "0")).join("");
}

function bytes(value: unknown, size: number) {
  if (typeof value !== "string" || value.length !== size * 2 || !/^[0-9a-f]+$/.test(value)) {
    throw new Error("バックアップの形式が不正です");
  }
  return Uint8Array.from({ length: size }, (_, i) => parseInt(value.slice(i * 2, i * 2 + 2), 16));
}

async function encryptionKey(password: string, salt: Uint8Array<ArrayBuffer>) {
  if (password.trim().length < 12 || password.length > 256) {
    throw new Error("パスワードは12〜256文字で入力してください");
  }
  const material = await crypto.subtle.importKey("raw", encoder.encode(password), "PBKDF2", false, ["deriveKey"]);
  return crypto.subtle.deriveKey(
    { name: "PBKDF2", salt, iterations: 600_000, hash: "SHA-256" },
    material, { name: "AES-GCM", length: 256 }, false, ["encrypt", "decrypt"],
  );
}

// 平文は Go の ed25519.PrivateKey と同じシード32バイトと公開鍵32バイト。
export async function createBackup(password: string) {
  const salt = crypto.getRandomValues(new Uint8Array(16));
  const iv = crypto.getRandomValues(new Uint8Array(12));
  const key = await encryptionKey(password, salt);
  const pair = await crypto.subtle.generateKey({ name: "Ed25519" }, true, ["sign", "verify"]) as CryptoKeyPair;
  const { d } = await crypto.subtle.exportKey("jwk", pair.privateKey);
  if (!d) throw new Error("秘密鍵を取得できません");
  const raw = new Uint8Array(64);
  try {
    raw.set(Uint8Array.from(atob(d.replace(/-/g, "+").replace(/_/g, "/")), s => s.charCodeAt(0)));
    raw.set(new Uint8Array(await crypto.subtle.exportKey("raw", pair.publicKey)), 32);
    const ciphertext = await crypto.subtle.encrypt({ name: "AES-GCM", iv }, key, raw);
    return JSON.stringify({ version: 1, salt: hex(salt.buffer), iv: hex(iv.buffer), ciphertext: hex(ciphertext) });
  } finally {
    raw.fill(0);
  }
}

export async function unlock(backup: string, password: string): Promise<Wallet> {
  if (backup.length > 1024) throw new Error("バックアップのサイズが大きすぎます");
  const data = JSON.parse(backup);
  if (data?.version !== 1 || Object.keys(data).length !== 4) throw new Error("バックアップの形式が不正です");
  const iv = bytes(data.iv, 12);
  const ciphertext = bytes(data.ciphertext, 80);
  const key = await encryptionKey(password, bytes(data.salt, 16));
  const raw = new Uint8Array(await crypto.subtle.decrypt({ name: "AES-GCM", iv }, key, ciphertext));
  // RFC 8410 の Ed25519 PKCS#8 形式にシードを格納して署名専用鍵に変換する。
  const pkcs8 = new Uint8Array(48);
  try {
    pkcs8.set(bytes("302e020100300506032b657004220420", 16));
    pkcs8.set(raw.subarray(0, 32), 16);
    const privateKey = await crypto.subtle.importKey("pkcs8", pkcs8, "Ed25519", false, ["sign"]);
    const pub = raw.slice(32);
    const verifier = await crypto.subtle.importKey("raw", pub, "Ed25519", false, ["verify"]);
    const challenge = crypto.getRandomValues(new Uint8Array(32));
    const proof = await crypto.subtle.sign("Ed25519", privateKey, challenge);
    if (!await crypto.subtle.verify("Ed25519", verifier, proof, challenge)) throw new Error("鍵の不一致");
    const address = "ybk" + hex(await crypto.subtle.digest("SHA-256", pub));
    return { address, publicKey: hex(pub.buffer), privateKey };
  } finally {
    raw.fill(0);
    pkcs8.fill(0);
  }
}

export function amountUnits(input: string) {
  if (!/^(0|[1-9][0-9]{0,11})(\.[0-9]{1,8})?$/.test(input)) throw new Error("送金額は小数点以下8桁までで入力してください");
  const [whole, fraction = ""] = input.split(".");
  const value = Number(whole + fraction.padEnd(8, "0"));
  if (!Number.isSafeInteger(value) || value < 1 || value > maxSupply) throw new Error("送金額が範囲外です");
  return value;
}

// internal/crypto.Hash と同じ8バイトの長さ付き UTF-8 フィールド。
export function digest(...fields: (string | number)[]) {
  const chunks = fields.map(field => encoder.encode(String(field)));
  const message = new Uint8Array(chunks.reduce((size, field) => size + 8 + field.length, 0));
  const view = new DataView(message.buffer);
  let offset = 0;
  for (const chunk of chunks) {
    view.setBigUint64(offset, BigInt(chunk.length));
    message.set(chunk, offset + 8);
    offset += 8 + chunk.length;
  }
  return crypto.subtle.digest("SHA-256", message);
}

export async function signTransfer(wallet: Wallet, chain: string, to: string, amount: number, nonce: number): Promise<Transaction> {
  if (!/^[a-z0-9][a-z0-9-]{0,63}$/.test(chain) || !addressPattern.test(to) ||
      !Number.isSafeInteger(amount) || amount < 1 || amount > maxSupply - fee ||
      !Number.isSafeInteger(nonce) || nonce < 0) throw new Error("送金内容が不正です");
  const { address: from, publicKey: public_key } = wallet;
  const payload = await digest("tx-sign", 1, chain, from, to, public_key, amount, fee, nonce);
  const signature = hex(await crypto.subtle.sign("Ed25519", wallet.privateKey, payload));
  const hash = hex(await digest("tx", hex(payload), signature));
  return { version: 1, chain_id: chain, from, to, public_key, amount, fee, nonce, signature, hash };
}
