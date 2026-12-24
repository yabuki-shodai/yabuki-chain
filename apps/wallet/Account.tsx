import Link from "next/link";
import ui from "@/app/ui.module.css";
import styles from "./wallet.module.css";
import { useEffect, useRef, useState, type FormEvent } from "react";
import { ArrowDownLeft, ArrowUpRight, Copy, Send } from "lucide-react";
import { formatYBK, rpc, RpcError, type ChainInfo, type History } from "@/lib/rpc";
import { addressPattern, amountUnits, fee, maxSupply, signTransfer, type Wallet } from "./crypto";

const short = (value: string) => value.slice(0, 10) + "…" + value.slice(-8);

async function snapshot(address: string, signal: AbortSignal) {
  const [chain, balance, nonce] = await Promise.all([
    rpc<ChainInfo>("getChainInfo", {}, signal),
    rpc<number>("getBalance", { address }, signal),
    rpc<number>("getNonce", { address }, signal),
  ]);
  if (chain.min_fee !== fee || chain.total_supply !== maxSupply ||
    !/^[a-z0-9][a-z0-9-]{0,63}$/.test(chain.chain_id) || !/^[a-f0-9]{64}$/.test(chain.genesis_hash) ||
    !Number.isSafeInteger(balance) || balance < 0 || balance > maxSupply ||
    !Number.isSafeInteger(nonce) || nonce < 0) {
    throw new Error("接続先の仕様が一致しません");
  }
  return { chain: chain.chain_id, genesis: chain.genesis_hash, balance, nonce };
}

type Snapshot = Awaited<ReturnType<typeof snapshot>>;

function Transfer({ wallet, account }: { wallet: Wallet; account?: Snapshot }) {
  const [to, setTo] = useState("");
  const [amount, setAmount] = useState("");
  const [review, setReview] = useState<(Snapshot & { to: string; units: number })>();
  const [sending, setSending] = useState(false);
  const [error, setError] = useState("");
  const [sent, setSent] = useState("");
  const active = useRef<AbortController | null>(null);

  useEffect(() => () => active.current?.abort(), []);

  function confirm(e: FormEvent) {
    e.preventDefault();
    if (!account) return;
    setError("");
    setSent("");
    if (!addressPattern.test(to.trim())) return setError("送金先アドレスの形式が不正です。");
    try {
      const units = amountUnits(amount);
      if (account.balance - fee < units) return setError("手数料を含めると残高が不足しています。");
      setReview({ ...account, to: to.trim(), units });
    } catch {
      setError("送金額は0より大きい数値で、小数点以下8桁まで入力してください。");
    }
  }

  async function send() {
    if (!review || active.current) return;
    active.current = new AbortController();
    const { signal } = active.current;
    setSending(true);
    try {
      const fresh = await snapshot(wallet.address, signal);
      if (fresh.chain !== review.chain || fresh.genesis !== review.genesis ||
          fresh.nonce !== review.nonce || fresh.balance !== review.balance) {
        setError("ネットワークまたは残高が変わりました。送金内容を再確認してください。");
        return;
      }
      if (signal.aborted) return;
      const transaction = await signTransfer(wallet, review.chain, review.to, review.units, review.nonce);
      if (signal.aborted) return;
      const hash = await rpc<string>("sendTransaction", { transaction }, signal);
      if (hash !== transaction.hash) throw new Error("取引 ID が一致しません");
      setSent(hash);
      setTo("");
      setAmount("");
    } catch (e) {
      setError(e instanceof RpcError && e.code === -32010 ? "送金が拒否されました。残高と未確定の取引を確認してください。" :
        "送金結果を確認できません。再送する前に取引履歴を確認してください。");
    } finally {
      active.current = null;
      setReview(undefined);
      setSending(false);
    }
  }

  return <section className={`${ui.panel} ${styles.pane} ${styles.transferForm}`}>
    <h2><Send size={19} />{review ? "送金内容の確認" : "送金"}</h2>
    {review ? <div className={styles.review}>
      <p>送金先アドレス<strong className={ui.code}>{review.to}</strong></p>
      <p>チェーン ID<strong className={ui.code}>{review.chain}</strong></p>
      <p>送金額<strong>{formatYBK(review.units)} YBK</strong></p>
      <p>手数料<strong>{formatYBK(fee)} YBK</strong></p>
      <p>合計<strong>{formatYBK(review.units + fee)} YBK</strong></p>
      <button className={ui.button} disabled={sending} onClick={send}>{sending ? "送信中…" : "署名して送金"}</button>
      <button className={styles.textButton} disabled={sending} onClick={() => setReview(undefined)}>入力に戻る</button>
    </div> : <form onSubmit={confirm}>
      <label>送金先アドレス<input placeholder="ybk…" autoComplete="off" spellCheck={false} required value={to} onChange={e => setTo(e.target.value)} /></label>
      <label>送金額（YBK）<input inputMode="decimal" placeholder="0.00000000" required value={amount} onChange={e => setAmount(e.target.value)} /></label>
      <small className={ui.meta}>手数料 {formatYBK(fee)} YBK</small>
      <button className={ui.button} disabled={!account}>送金内容を確認</button>
    </form>}
    {error && <p role="alert">{error}</p>}
    {sent && <p className={styles.sent} role="status">送信しました。確定後に取引履歴へ反映されます。<br/>{sent}</p>}
  </section>;
}

export default function Account({ wallet }: { wallet: Wallet }) {
  const { address } = wallet;
  const [data, setData] = useState<{ account: Snapshot; history: History }>();
  const [failed, setFailed] = useState(false);
  const [copy, setCopy] = useState("");

  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    let timer: ReturnType<typeof setTimeout>;
    async function refresh() {
      try {
        const [account, history] = await Promise.all([
          snapshot(address, signal),
          rpc<History>("getTransactions", { address, limit: 10 }, signal),
        ]);
        if (signal.aborted) return;
        setData({ account, history });
        setFailed(false);
      } catch {
        if (!signal.aborted) setFailed(true);
      }
      if (!signal.aborted) timer = setTimeout(refresh, 5000);
    }
    refresh();
    return () => { clearTimeout(timer); controller.abort(); };
  }, [address]);

  const account = failed ? undefined : data?.account;
  return <>
    {failed && <p role="alert">残高を取得できません。接続先とネットワーク設定を確認してください。自動で再試行します。</p>}
    <div className={styles.grid}>
      <section className={`${styles.balance} ${styles.pane}`}>
        <h1>利用可能な残高</h1>
        <div><strong data-testid="wallet-balance">{account ? formatYBK(account.balance) : "—"}</strong> YBK</div>
        <small className={ui.meta}>Nonce　{account?.nonce ?? "—"}</small>
        <small className={`${ui.meta} ${ui.code}`}>{account?.chain}</small>
        <div className={styles.receive}>
          <h2>受取アドレス</h2>
          <Link className={ui.code} data-testid="wallet-address" href={"/?view=address&id=" + address}>{address}</Link>
          <button onClick={async () => {
            try {
              await navigator.clipboard.writeText(address);
              setCopy("コピーしました");
            } catch {
              setCopy("手動でコピーしてください");
            }
            setTimeout(() => setCopy(""), 2200);
          }}><Copy size={16} />{copy || "アドレスをコピー"}</button>
        </div>
      </section>
      <Transfer wallet={wallet} account={account} />
    </div>
    <section className={`${ui.panel} ${styles.pane} ${styles.history}`}>
      <div><h2>取引履歴</h2><Link href={"/?view=address&id=" + address}>すべて見る</Link></div>
      {account && data ? data.history.items?.length ? data.history.items.map(({ transaction: tx, timestamp }) => {
        const outgoing = tx.from === address;
        return <div key={tx.hash} className={styles.historyRow}>
          {outgoing ? <ArrowUpRight /> : <ArrowDownLeft />}
          <span>{outgoing ? "送金" : "受取"}<small className={ui.meta}>{new Date(timestamp * 1000).toLocaleString("ja-JP")}</small></span>
          <Link className={ui.code} href={"/?view=transaction&id=" + tx.hash}>{short(tx.hash)}</Link>
          <strong>{formatYBK(tx.amount)} YBK</strong>
        </div>;
      }) : <p className={ui.empty}>確定済みの取引はありません</p> :
        <p className={ui.empty}>{failed ? "取引履歴を取得できません" : "読み込み中…"}</p>}
    </section>
  </>;
}
