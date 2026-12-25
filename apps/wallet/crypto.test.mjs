import { test } from "node:test";
import assert from "node:assert/strict";
import { createHash, createPublicKey, verify } from "node:crypto";
import { amountUnits, createBackup, digest, fee, signTransfer, unlock } from "./crypto.ts";

test("送金額は最小単位で厳密に変換する", () => {
  assert.equal(amountUnits("0.00000001"), 1);
  assert.equal(amountUnits("20999999.99999999"), 2099999999999999);
  for (const invalid of ["", " ", "+1", "-1", "1e2", "0", "01", "1.", "1.000000001", "21000001"]) {
    assert.throws(() => amountUnits(invalid));
  }
});

test("暗号化バックアップの復元と改変の拒否、Go 互換の署名", async () => {
  const pass = crypto.randomUUID();
  const backup = await createBackup(pass);
  const envelope = JSON.parse(backup);
  assert.deepEqual(Object.keys(envelope).sort(), ["ciphertext", "iv", "salt", "version"]);
  assert(!backup.includes(pass));
  await assert.rejects(unlock(backup, crypto.randomUUID()));
  envelope.ciphertext = (envelope.ciphertext[0] === "a" ? "b" : "a") + envelope.ciphertext.slice(1);
  await assert.rejects(unlock(JSON.stringify(envelope), pass));

  const wallet = await unlock(backup, pass);
  assert.equal(wallet.privateKey.extractable, false);
  assert.equal(wallet.address, "ybk" + createHash("sha256").update(Buffer.from(wallet.publicKey, "hex")).digest("hex"));
  const tx = await signTransfer(wallet, "local", wallet.address, 1, 0);
  assert.equal(tx.fee, 10000);
  const payload = await digest("tx-sign", 1, "local", wallet.address, wallet.address, wallet.publicKey, 1, fee, 0);
  const key = createPublicKey({ format: "jwk", key: {
    kty: "OKP", crv: "Ed25519", x: Buffer.from(wallet.publicKey, "hex").toString("base64url"),
  } });
  assert(verify(null, Buffer.from(payload), key, Buffer.from(tx.signature, "hex")));
  assert.equal(Buffer.from(await digest("tx", "あ", "")).toString("hex"), "ebe7d86bbbf1869dd033767f7765d76658435ff8da912ab04c26068528388bbc");
  await assert.rejects(signTransfer(wallet, "", wallet.address, 1, 0));
  await assert.rejects(signTransfer(wallet, "local", "invalid", 1, 0));
});
