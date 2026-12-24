import Link from "next/link";
import { useState, type ReactNode } from "react";
import { ArrowLeft, ArrowRight, ArrowRightLeft, Box, Check, Copy, Layers3, Timer, Zap, Coins } from "lucide-react";
import { formatYBK, type Block, type ChainInfo, type History, type Transaction } from "@/lib/rpc";
import type { ScanData } from "./data";
import ui from "@/app/ui.module.css";
import styles from "./Results.module.css";

const short = (s: string) => s.slice(0, 9) + "…" + s.slice(-7);
const date = (s: number) => new Date(s * 1000).toLocaleString("ja-JP", { hour12: false });
const height = (n: number) => "#" + n.toLocaleString("ja-JP");
const path = (view: string, id: number | string = "") => "/?view=" + view + "&id=" + encodeURIComponent(id);

function Address({ id }: { id: string }) {
  return <Link className={ui.code} title={id} href={path("address", id)}>{short(id)}</Link>;
}

function CopyValue({ text }: { text: string }) {
  const [status, setStatus] = useState("");
  return (
    <span className={ui.code}>{text}
      <button className={styles.copy} aria-label="コピー" onClick={async () => {
        try {
          await navigator.clipboard.writeText(text);
          setStatus("コピーしました");
        } catch {
          setStatus("手動でコピーしてください");
        }
        setTimeout(() => setStatus(""), 2200);
      }}>{status ? <Check size={15} /> : <Copy size={15} />}</button>
      <span role="status">{status}</span>
    </span>
  );
}

function Details({ rows }: { rows: [string, ReactNode][] }) {
  return <dl className={`${ui.panel} ${styles.details}`}>
    {rows.map(([label,value]) => <div key={label}><dt>{label}</dt><dd>{value}</dd></div>)}
  </dl>;
}

function Chart({ blocks }: { blocks: Block[] }) {
  const times = blocks.slice(1).map((b, i) => blocks[i].timestamp - b.timestamp).reverse();
  const max = Math.max(...times, 1);
  return (
    <div className={styles.chart}>
      <small className={ui.meta}>直近の生成間隔</small>
      {times.length ? <div className={styles.bars}>
        {times.map((seconds, i) => {
          const label = height(blocks[times.length - 1 - i].height) + " · " + seconds + " 秒";
          return <Link key={label} title={label} aria-label={label} href={path("block", blocks[times.length - 1 - i].height)}
            style={{ height: (seconds / max * 100) + "%" }} />;
        })}
      </div> : <strong>計測中</strong>}
    </div>
  );
}

function Stats({ info, blocks }: { info: ChainInfo; blocks: Block[] }) {
  return (
    <section className={`${ui.panel} ${styles.stats}`} aria-label="ネットワーク統計">
      <div><small className={ui.meta}><Layers3 />最新ブロック</small><strong><Link href={path("block", info.height)}>{height(info.height)}</Link></strong></div>
      <div><small className={ui.meta}><Zap />TPS</small><strong>{info.tps.toLocaleString("ja-JP", { maximumFractionDigits: 4 })}</strong></div>
      <div><small className={ui.meta}><Timer />平均ブロック間隔</small><strong>{info.height ? info.block_interval.toFixed(2) : "—"} <em>秒</em></strong></div>
      <div><small className={ui.meta}><Coins />総発行枚数</small><strong>{formatYBK(info.total_supply)} <em>YBK</em></strong></div>
      <Chart blocks={blocks} />
    </section>
  );
}

function Panel({ title, all, children }: { title: string; all?: string; children: ReactNode }) {
  return <section className={`${ui.panel} ${styles.list}`}>
    <div className={styles.listHead}><h2>{title}</h2>
      {all && <Link href={path(all)}>すべて見る <ArrowRight size={16} /></Link>}
    </div>
    {children}
  </section>;
}

function Blocks({ blocks, validators }: { blocks: Block[]; validators: string[] }) {
  return blocks.length ? blocks.map(b => (
    <div className={styles.record} key={b.hash}>
      <span className={styles.glyph}><Box /></span>
      <div><Link href={path("block", b.height)}>{height(b.height)}</Link><small className={ui.meta}>{date(b.timestamp)}</small></div>
      <div className={styles.proposer}>{b.height ? "バリデータ " + (validators.indexOf(b.validator) + 1) : "Genesis"}
        <small className={`${ui.meta} ${ui.code}`}>{short(b.hash)}</small></div>
      <span className={styles.count}>{b.transactions?.length ?? 0} 件</span>
    </div>
  )) : <p className={`${ui.empty} ${styles.empty}`}>このページにブロックはありません</p>;
}

function Transfers({ items }: { items: { transaction: Transaction; height?: number; timestamp?: number }[] }) {
  return items.length ? items.map(({ transaction: tx, height: at, timestamp }) => (
    <div className={`${styles.record} ${styles.transfer}`} key={tx.hash}>
      <span className={styles.glyph}><ArrowRightLeft /></span>
      <div>
        <Link className={ui.code} href={path("transaction", tx.hash)}>{short(tx.hash)}</Link>
        <small className={ui.meta}><Address id={tx.from} /> <ArrowRight size={12} /> <Address id={tx.to} /></small>
      </div>
      <div className={styles.amount}>
        <strong>{formatYBK(tx.amount)} <em>YBK</em></strong>
        {at !== undefined && <small className={ui.meta}><Link href={path("block", at)} title={timestamp ? date(timestamp) : undefined}>{height(at)}</Link></small>}
      </div>
    </div>
  )) : <div className={`${ui.empty} ${styles.empty}`}><ArrowRightLeft />確定したトランザクションはありません</div>;
}

function Pager({ base, page, more }: { base: string; page: number; more: boolean }) {
  if (!page && !more) return null;
  return <div className={styles.pager}>
    {page > 0 && <Link href={base + "&page=" + (page - 1)}>前のページ</Link>}
    {page + 1} ページ目
    {more && <Link href={base + "&page=" + (page + 1)}>次のページ</Link>}
  </div>;
}

function HistoryList({ records, page, address }: { records: History; page: number; address?: string }) {
  return <Panel title={address ? "送受信履歴" : "トランザクション一覧"}>
    <Transfers items={records.items ?? []} />
    <Pager base={address ? path("address", address) : path("transactions")} page={page} more={records.more} />
  </Panel>;
}

function BlockPage({ block: b }: { block: Block }) {
  const rows: [string, ReactNode][] = [
    ["ブロック高", height(b.height)], ["確定時刻", date(b.timestamp)],
    ["ブロックハッシュ", <CopyValue key="hash" text={b.hash} />],
    ["親ブロック", b.previous_hash ? <Link className={ui.code} key="prev" href={path("block", b.previous_hash)}>{b.previous_hash}</Link> : "なし"],
    ["提案者", b.validator || "Genesis"], ["取引ルート", b.transactions_root], ["状態ルート", b.state_root],
    ["バージョン", b.version], ["提案者署名", b.signature || "なし"],
  ];
  for (const approval of b.approvals ?? []) {
    rows.push(["承認 " + short(approval.validator), <span key={approval.validator}>{approval.validator}<br />{approval.signature}</span>]);
  }
  return <><h1>ブロック詳細</h1><Details rows={rows} />
    <Panel title={"トランザクション (" + (b.transactions?.length ?? 0) + ")"}><Transfers items={(b.transactions ?? []).map(transaction => ({ transaction }))} /></Panel></>;
}

export function Results({ data, page }: { data: ScanData; page: number }) {
  if (data.kind === "home") return <>
    <Stats info={data.info} blocks={data.blocks} />
    <div className={styles.pair}>
      <Panel title="最新ブロック" all="blocks"><Blocks blocks={data.blocks.slice(0,5)} validators={data.validators} /></Panel>
      <Panel title="最新トランザクション" all="transactions"><Transfers items={data.records.items ?? []} /></Panel>
    </div>
  </>;

  function detail() {
    switch (data.kind) {
      case "blocks": return <Panel title="ブロック一覧"><Blocks blocks={data.blocks} validators={data.validators} />
        <Pager base={path("blocks")} page={page} more={data.more} /></Panel>;
      case "transactions": return <HistoryList records={data.records} page={page} />;
      case "block": return <BlockPage block={data.block} />;
      case "address": return <>
        <h1>アドレス詳細</h1>
        <Details rows={[["アドレス", <CopyValue key="address" text={data.id} />], ["残高", formatYBK(data.balance) + " YBK"], ["Nonce", data.nonce]]} />
        <HistoryList records={data.records} page={page} address={data.id} />
      </>;
      case "transaction": {
        const tx = data.tx;
        return <><h1>トランザクション詳細</h1><Details rows={[
          ["取引ハッシュ", <CopyValue key="hash" text={tx.hash} />], ["送金額", formatYBK(tx.amount) + " YBK"],
          ["送信元", <Link key="from" href={path("address",tx.from)}>{tx.from}</Link>],
          ["受取先", <Link key="to" href={path("address",tx.to)}>{tx.to}</Link>],
          ["手数料", formatYBK(tx.fee) + " YBK"], ["Nonce", tx.nonce], ["チェーン ID", tx.chain_id],
          ["バージョン", tx.version], ["公開鍵", tx.public_key], ["署名", tx.signature],
        ]} /></>;
      }
      case "validators": {
        const info = data.info;
        return <><h1>バリデータとネットワーク</h1><Details rows={[
          ["チェーン ID", info.chain_id], ["最新ブロック", <Link key="tip" href={path("block",info.height)}>{height(info.height)}</Link>],
          ["接続ピア数", info.peer_count], ["未確定の取引", info.pending_count + " 件"],
          ["次の提案者", "バリデータ " + (info.height % data.validators.length + 1)],
          ["管理アドレス", <Address key="admin" id={info.admin_address} />],
        ]} />
        <h2>登録バリデータの公開鍵</h2><Details rows={data.validators.map((key, i) =>
          ["バリデータ " + (i + 1), <CopyValue key={key} text={key} />])} />
        <h2>接続中のピア</h2>{data.peers?.length ? <Details rows={data.peers.map((id,i) => ["ピア " + (i + 1),id])} /> :
          <p className={`${ui.panel} ${ui.empty}`}>接続中のピアはありません</p>}</>;
      }
    }
  }
  return <><Link className={ui.back} href="/"><ArrowLeft size={16} />概要に戻る</Link>{detail()}</>;
}
