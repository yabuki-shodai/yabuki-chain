// 検証用の既存 Compose プロジェクトでのみ、ローカルの実送金を2件行う。
import assert from "node:assert/strict";
import { execFileSync, spawn } from "node:child_process";
import { randomBytes } from "node:crypto";
import { once } from "node:events";
import { readFile } from "node:fs/promises";
import { createRequire } from "node:module";
import { createServer } from "node:net";
import { isAbsolute, join, resolve } from "node:path";
import { setTimeout as delay } from "node:timers/promises";

const repo = resolve(import.meta.dirname, "../..");
const apps = process.env.YABUKI_APPS_DIR ?? join(repo, "apps");
const project = process.env.COMPOSE_PROJECT_NAME ?? "";
const rpcURL = "http://127.0.0.1:8545/rpc";
const key = "/data/admin/admin.key";
const password = randomBytes(24).toString("hex");
const wrong = randomBytes(24).toString("hex");
const secrets = [password, wrong];
const leaked = [];
const errors = [];
let submitted;
let expected;
let stage = "検証環境の確認";

function docker(...args) {
  return execFileSync("docker", args, {
    cwd: repo, encoding: "utf8", timeout: 30_000, stdio: ["ignore", "pipe", "pipe"],
  }).trim();
}

function compose(...args) {
  return docker("compose", "-f", join(repo, "compose.yaml"), "-p", project, ...args);
}

function client(...args) {
  const action = stage;
  stage = action + "（client の取得禁止設定）";
  const config = JSON.parse(compose("--profile", "tools", "config", "--format", "json"));
  const image = project + ":local";
  assert.equal(config.services.client.image, image);
  assert.equal(config.services.client.pull_policy, "never");
  stage = action + "（node1 とローカルイメージの照合）";
  const running = compose("ps", "-q", "node1");
  assert.match(running, /^[0-9a-f]{12,64}$/);
  const localID = docker("image", "inspect", "--format", "{{.Id}}", image);
  assert.match(localID, /^sha256:[0-9a-f]{64}$/);
  assert.equal(docker("container", "inspect", "--format", "{{.Image}}", running), localID);
  stage = action;
  return compose("run", "--rm", "--no-deps", "-T", "client", ...args);
}

async function rpc(method, params = {}, endpoint = rpcURL) {
  const response = await fetch(endpoint, {
    method: "POST", redirect: "error", signal: AbortSignal.timeout(5000),
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ jsonrpc: "2.0", method, params, id: 1 }),
  });
  assert.equal(response.status, 200);
  const message = await response.json();
  assert.ok(message.id === 1 && message.jsonrpc === "2.0" && !message.error, method);
  return message.result;
}

async function checkTarget() {
  stage = "プロジェクト名と RPC ポートの制限";
  assert.match(project, /^ybk-verify-[a-f0-9]{8}$/);
  assert.equal(process.env.YABUKI_RPC_PORT ?? "8545", "8545");
  stage = "ローカル Docker の確認";
  const endpoint = process.env.DOCKER_HOST || docker("context", "inspect",
    "--format", "{{.Endpoints.docker.Host}}");
  assert.ok(endpoint.startsWith("unix:///"), "ローカル Docker のみ利用可能です");
  stage = "node1 の起動と公開ポートの確認";
  assert.equal(compose("port", "node1", "8545"), "127.0.0.1:8545");
  stage = "検証チェーンの照合";
  const info = await rpc("getChainInfo");
  assert.match(info.chain_id, /^local-[0-9a-f]{32}$/);
  assert.match(info.admin_address, /^ybk[0-9a-f]{64}$/);
  stage = "接続ピア・未確定件数・手数料の確認";
  assert.equal(info.peer_count, 2);
  assert.equal(info.pending_count, 0);
  assert.equal(info.min_fee, 10_000);
  stage = "管理鍵のアドレス照合";
  assert.equal(client("wallet", "address", key), info.admin_address);
  return info;
}

async function until(test, timeout = 60_000) {
  const end = Date.now() + timeout;
  while (Date.now() < end) {
    if (await test()) return;
    await delay(400);
  }
  throw new Error("待機時間を超過しました");
}

async function startApp() {
  assert.ok(isAbsolute(apps), "YABUKI_APPS_DIR は絶対パスで指定してください");
  const manifest = JSON.parse(await readFile(join(apps, ".next/routes-manifest.json"), "utf8"));
  const routes = Object.values(manifest.rewrites).flat();
  assert.ok(routes.length === 1 && routes[0].source === "/rpc" && routes[0].destination === rpcURL,
    "ビルド済みの RPC 転送先が異なります");
  const socket = createServer().listen(0, "127.0.0.1");
  await once(socket, "listening");
  const port = socket.address().port;
  socket.close();
  await once(socket, "close");
  const origin = "http://127.0.0.1:" + port;
  const child = spawn(process.execPath, [join(apps, "node_modules/next/dist/bin/next"),
    "start", "--hostname", "127.0.0.1", "--port", String(port)], {
    cwd: apps, stdio: "ignore", env: {
      ...process.env, NODE_ENV: "production", NEXT_TELEMETRY_DISABLED: "1", YABUKI_RPC_URL: rpcURL,
    },
  });
  return { child, origin };
}

// パスワードとバックアップ値の漏えい、未知の送信フィールド、外部接続を遮断する。
async function newPage(browser, origin) {
  const ctx = await browser.newContext({ serviceWorkers: "block", locale: "ja-JP" });
  await ctx.routeWebSocket("**/*", socket => {
    leaked.push("WebSocket");
    return socket.close();
  });
  await ctx.route("**/*", async route => {
    const req = route.request();
    const url = new URL(req.url());
    const body = req.postData() ?? "";
    const data = [req.url(), JSON.stringify(req.headers()), body].join(" ");
    try {
      assert.equal(url.origin, origin);
      assert.ok(!secrets.some(secret => data.includes(secret)));
      assert.ok(!/private[_-]?key|password|ciphertext|seed|mnemonic/i.test(body));
      if (req.method() !== "GET") {
        assert.equal(req.method(), "POST");
        assert.equal(url.pathname, "/rpc");
        const call = JSON.parse(body);
        assert.deepEqual(Object.keys(call).sort(), ["id", "jsonrpc", "method", "params"]);
        if (call.method === "sendTransaction") {
          assert.deepEqual(Object.keys(call.params), ["transaction"]);
          const tx = call.params.transaction;
          assert.deepEqual(Object.keys(tx).sort(), [
            "amount", "chain_id", "fee", "from", "hash", "nonce", "public_key", "signature", "to", "version",
          ]);
          assert.match(tx.signature, /^[0-9a-f]{128}$/);
          assert.match(tx.public_key, /^[0-9a-f]{64}$/);
          assert.ok(!submitted);
          assert.ok(expected && Object.entries(expected).every(([k,v]) => tx[k] === v));
          submitted = tx;
        } else {
          assert.match(call.method, /^get(ChainInfo|BlockHeight|BlockByHeight|BlockByHash|Transaction|Transactions|Balance|Nonce|Peers|Validators)$/);
          assert.ok(Object.keys(call.params).every(k => ["address","offset","limit","height","hash"].includes(k)));
        }
      }
    } catch {
      leaked.push("未許可の通信");
      return route.abort();
    }
    return route.continue();
  });
  const page = await ctx.newPage();
  page.setDefaultTimeout(15_000);
  page.on("pageerror", () => errors.push("JavaScript エラー"));
  await page.goto(origin + "/wallet");
  return page;
}

const button = (page, name) => page.getByRole("button", { name, exact: true });
const fill = (page, name, value) => page.getByLabel(name, { exact: true }).fill(value);
const address = page => page.getByTestId("wallet-address");
const balance = page => page.getByTestId("wallet-balance");

async function mobile(page) {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.evaluate(() => document.fonts.ready.then(() => true));
  assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth),
    "モバイル幅で横方向にはみ出しています");
}

async function createWallet(browser, origin) {
  stage = "ウォレット作成";
  const page = await newPage(browser, origin);
  await fill(page, "パスワード", password);
  await fill(page, "パスワード（確認）", password);
  await button(page, "ウォレットを作成").click();
  const addr = (await address(page).innerText()).trim();
  assert.match(addr, /^ybk[0-9a-f]{64}$/);
  stage = "暗号化バックアップ";
  const download = page.waitForEvent("download");
  await button(page, "バックアップを保存").click();
  const chunks = [];
  for await (const chunk of await (await download).createReadStream()) chunks.push(chunk);
  const backup = Buffer.concat(chunks);
  const value = JSON.parse(backup.toString());
  assert.deepEqual(Object.keys(value).sort(), ["ciphertext","iv","salt","version"]);
  assert.ok(value.version === 1 && /^[a-f0-9]{160}$/.test(value.ciphertext));
  assert.ok(/^[a-f0-9]{24}$/.test(value.iv) && /^[a-f0-9]{32}$/.test(value.salt));
  secrets.push(value.iv, value.salt, value.ciphertext);
  stage = "ウォレットのロック";
  await button(page, "ロック").click();
  stage = "誤パスワードで解除を試行";
  await fill(page, "パスワード", wrong);
  await button(page, "ロック解除").click();
  stage = "解除フォームの復号失敗メッセージ待ち";
  await page.locator('form p[role="alert"]').filter({
    hasText: /^復号できません。パスワードとバックアップを確認してください。$/,
  }).waitFor();
  stage = "誤パスワードの消去と解除ボタンの再有効化待ち";
  await page.waitForFunction(() => {
    const form = document.querySelector('form p[role="alert"]')?.closest("form");
    return form?.querySelector('input[type="password"]')?.value === "" &&
      !!form.querySelector('button:not([disabled])');
  });
  assert.ok(!await button(page, "バックアップを保存").isVisible());
  stage = "正しいパスワードで解除";
  await fill(page, "パスワード", password);
  await button(page, "ロック解除").click();
  stage = "解除後のバックアップボタン表示待ち";
  await button(page, "バックアップを保存").waitFor();
  stage = "解除後のアドレス照合";
  assert.equal((await address(page).innerText()).trim(), addr);
  await page.context().close();
  stage = "別ブラウザコンテキストへの復元";
  const restored = await newPage(browser, origin);
  await button(restored, "バックアップから復元").click();
  stage = "復元ファイルとパスワードの指定";
  await restored.locator('input[type=file]').setInputFiles({ name: "backup.json", mimeType: "application/json", buffer: backup });
  await fill(restored, "パスワード", password);
  await button(restored, "復元する").click();
  stage = "復元後のアドレス照合";
  assert.equal((await address(restored).innerText()).trim(), addr);
  return { page: restored, addr };
}

async function transfers(page, addr, info, origin) {
  stage = "管理鍵と検証用チェーンの再照合";
  const before = await checkTarget();
  stage = "送金直前の Genesis と RPC 転送先の確認";
  const proxy = await rpc("getChainInfo", {}, origin + "/rpc");
  for (const current of [before, proxy]) {
    assert.equal(current.chain_id, info.chain_id);
    assert.equal(current.genesis_hash, info.genesis_hash);
    assert.equal(current.admin_address, info.admin_address);
  }
  const admin = info.admin_address;
  const funds = address => rpc("getBalance", {address});
  const nonce = address => rpc("getNonce", {address});
  assert.equal(await funds(addr), 0);
  assert.equal(await nonce(addr), 0);
  const prior = await funds(admin);
  const seq = await nonce(admin);
  assert.equal(leaked.length + errors.length, 0);
  stage = "CLI から 1.25 YBK 入金";
  const incoming = client("send", "http://node1:8545/rpc", info.chain_id, key, addr, "1.25");
  assert.match(incoming, /^[a-f0-9]{64}$/);
  await until(async () => (await funds(addr)) === 125_000_000);
  assert.equal(await nonce(admin), seq + 1);
  assert.equal(await funds(admin), prior - 125_000_000);
  stage = "入金後の残高表示と履歴リンク待ち";
  await until(async () => (await balance(page).innerText()) === "1.25");
  await page.locator('a[href*="' + incoming + '"]').waitFor();
  await mobile(page);
  stage = "ブラウザから管理者へ 0.25 YBK 送金";
  await fill(page, "送金先アドレス", admin);
  await fill(page, "送金額（YBK）", "0.25");
  await button(page, "送金内容を確認").click();
  stage = "送金確認の手数料と合計表示待ち";
  await page.getByText("0.0001 YBK", {exact:true}).waitFor();
  await page.getByText("0.2501 YBK", {exact:true}).waitFor();
  expected = {from:addr, to:admin, chain_id:info.chain_id, amount:25_000_000, fee:10_000, nonce:0};
  await button(page, "署名して送金").click();
  stage = "送信完了の表示待ち";
  await page.getByText(/送信しました/).waitFor();
  assert.ok(submitted);
  stage = "確定後の手数料・残高・Nonce・履歴照合";
  await until(async () => (await nonce(addr)) === 1);
  assert.equal(await funds(addr), 99_990_000);
  assert.equal(await funds(admin), prior - 99_990_000);
  assert.equal(await nonce(admin), seq + 1);
  stage = "送金後の残高表示と履歴リンク待ち";
  await until(async () => (await balance(page).innerText()) === "0.9999");
  await page.locator('a[href*="' + submitted.hash + '"]').waitFor();
  const {items, more} = await rpc("getTransactions", {address:addr});
  stage = "確定取引とブロックの照合";
  assert.equal(more, false);
  assert.equal(items.length, 2);
  assert.deepEqual(items[0].transaction, submitted);
  assert.equal(items[1].transaction.hash, incoming);
  assert.equal(items[1].transaction.nonce, seq);
  const block = await rpc("getBlockByHeight", {height:items[0].height});
  assert.equal(block.approvals.length, 3);
  assert.ok(block.transactions.some(tx => tx.hash === submitted.hash));
  return block;
}

async function explore(page, origin, addr, block) {
  stage = "Explorer 統計";
  await page.setViewportSize({width:1366,height:820});
  await page.goto(origin + "/");
  await page.getByRole("region", {name:"ネットワーク統計"}).waitFor();
  async function search(value, title, full) {
    stage = "Explorer 検索 " + title;
    await page.getByRole("searchbox", {name:"チェーンを検索"}).fill(value);
    await button(page,"検索").click();
    await page.waitForURL(url => url.searchParams.get("id") === value);
    await page.getByRole("heading", {name:title,exact:true}).waitFor();
    await page.locator("dd").filter({hasText:full}).first().waitFor();
  }
  await search(addr, "アドレス詳細", addr);
  await page.getByText("0.9999 YBK",{exact:true}).waitFor();
  await page.locator('a[href*="' + submitted.hash + '"]').waitFor();
  await search(submitted.hash, "トランザクション詳細", submitted.hash);
  await page.getByText("0.0001 YBK", {exact:true}).waitFor();
  await mobile(page);
  await search(block.hash, "ブロック詳細", block.hash);
  await mobile(page);
  await search(String(block.height), "ブロック詳細", block.hash);
  await page.getByRole("link", {name:"バリデータ",exact:true}).click();
  await page.getByRole("heading", {name:"登録バリデータの公開鍵"}).waitFor();
  for (const pub of await rpc("getValidators")) {
    await page.locator("dd").filter({hasText:pub}).first().waitFor();
  }
  await mobile(page);
}

async function main() {
  const info = await checkTarget();
  stage = "Playwright の読み込み";
  const {chromium} = createRequire(join(apps,"package.json"))("playwright");
  stage = "Next.js 本番サーバーの起動";
  const {child,origin} = await startApp();
  try {
    await until(async () => {
      assert.equal(child.exitCode, null);
      try {
        const response = await fetch(origin + "/wallet", {redirect:"error", signal:AbortSignal.timeout(2000)});
        await response.body?.cancel();
        return response.ok;
      } catch { return false; }
    }, 20_000);
    const proxy = await rpc("getChainInfo", {}, origin + "/rpc");
    assert.equal(proxy.genesis_hash,info.genesis_hash);
    stage = "Chromium の起動";
    const browser = await chromium.launch({executablePath:process.env.YABUKI_CHROMIUM_EXECUTABLE});
    try {
      const {page,addr} = await createWallet(browser,origin);
      const block = await transfers(page,addr,info,origin);
      await explore(page,origin,addr,block);
      assert.equal(leaked.length + errors.length,0);
      console.log("ブラウザ E2E 成功。作成・復元・誤パスワード拒否・送受金・手数料・Nonce・履歴・検索・モバイル幅・送信内容を確認しました。");
      console.log("確定ブロック高",block.height,"取引 ID",submitted.hash);
    } finally {
      await browser.close();
    }
  } finally {
    if (child.exitCode===null && child.signalCode===null) {
      const stopped=once(child,"exit");
      child.kill("SIGTERM");
      await stopped;
    }
  }
}

main().catch(error => {
  // ブラウザや CLI のエラー全文には入力値を含む場合がある。
  const operation = error.message?.match(/^(?:locator|page|browser|browserContext)\.[a-zA-Z]+(?=:)/)?.[0] ?? "";
  const line = error.stack?.match(/browser\.mjs:\d+:\d+/)?.[0] ?? "";
  console.error("ブラウザ E2E 失敗", stage, error.name, operation, line,
    "未許可通信", leaked.length, "画面エラー", errors.length);
  process.exitCode = 1;
});
