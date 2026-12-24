"use client";

import { useEffect, useState } from "react";
import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { CircleAlert, LoaderCircle, Search } from "lucide-react";
import { RpcError } from "@/lib/rpc";
import { load, type ScanData } from "./data";
import { Results } from "./Results";
import { Illustration } from "./Illustration";

const sections = [["", "概要"], ["blocks", "ブロック"], ["transactions", "トランザクション"], ["validators", "バリデータ"]];

function SearchBox() {
  const router = useRouter();
  const [invalid, setInvalid] = useState(false);
  return (
    <form className="search-area" onSubmit={(event) => {
      event.preventDefault();
      const input = String(new FormData(event.currentTarget).get("query")).trim().toLowerCase().replace(/^#/, "");
      let view: string;
      if (/^ybk[a-f0-9]{64}$/.test(input)) view = "address";
      else if (/^[a-f0-9]{64}$/.test(input)) view = "lookup";
      else if (/^\d+$/.test(input) && Number.isSafeInteger(+input)) view = "block";
      else return setInvalid(true);
      setInvalid(false);
      router.push("/?view=" + view + "&id=" + input);
    }}>
      <div className="search">
        <Search size={21} aria-hidden />
        <input name="query" type="search" placeholder="アドレス、ハッシュ、ブロック高" aria-label="チェーンを検索" maxLength={80} required onChange={() => setInvalid(false)} />
        <button>検索</button>
      </div>
      {invalid && <span role="alert">アドレス、64桁のハッシュ、またはブロック高を入力してください。</span>}
    </form>
  );
}

function Screen({ view, id, page }: { view: string; id: string; page: number }) {
  const [data, setData] = useState<ScanData>();
  const [error, setError] = useState("");
  const [reload, setReload] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    let timer: ReturnType<typeof setTimeout>;
    async function refresh() {
      try {
        const result = await load(view, id, page, controller.signal);
        if (controller.signal.aborted) return;
        setData(result);
        setError("");
        if (result.kind !== "transaction" && result.kind !== "block") {
          timer = setTimeout(refresh, 10000);
        }
      } catch (err) {
        if (controller.signal.aborted) return;
        setError(err instanceof RpcError && err.code === -32004 ?
          "該当するデータがありません。入力内容を確認してください。" :
          "データを取得できません。RPC ノードへの接続を確認してください。");
      }
    }
    refresh();
    return () => {
      controller.abort();
      clearTimeout(timer);
    };
  }, [view, id, page, reload]);

  const home = !view;
  const active = data?.kind === "block" ? "blocks" : data?.kind === "transaction" ? "transactions" : view;
  return (
    <>
      <header>
        <div className="wrap bar">
          <Link href="/" className="brand">
            <svg width="34" height="34" viewBox="0 0 40 40" aria-hidden>
              <rect width="40" height="40" rx="11" fill="#165cf3" />
              <path fill="white" d="M6 8h8l9 13v10l-7 4V22Z" />
              <path fill="#89e5ff" d="M26 8h8L24 23l-4-6Z" />
            </svg>
            Yabuki<span>Scan</span>
          </Link>
          <nav>{sections.map(([slug, text]) => (
            <Link key={slug} aria-current={active === slug ? "page" : undefined} href={slug ? "/?view=" + slug : "/"}>
              {slug === "transactions" ? <><span className="wide-label">{text}</span><span className="compact-label">取引</span></> : text}
            </Link>
          ))}<Link href="/wallet">ウォレット</Link></nav>
          <span className="network"><i className={error ? "bad" : data ? "ok" : ""} />テストネット</span>
        </div>
      </header>
      <main>
        <section className={home ? "hero" : "sub-hero"}>
          <div className="wrap scene">
            {home && <><Illustration /><h1>YabukiChain エクスプローラー</h1></>}
            <SearchBox />
          </div>
        </section>
        <div className={"wrap content" + (home ? " dashboard" : "")}>
          {error ? <div className="panel notice" role="alert">
            <CircleAlert />{error}
            <button className="button" onClick={() => {setError(""); setData(undefined); setReload(reload + 1);}}>再試行</button>
          </div> : data ? <Results data={data} page={page} /> :
            <div className="panel notice" role="status"><LoaderCircle className="spin" />読み込み中…</div>}
        </div>
      </main>
      <footer className="wrap">YabukiChain テストネットで使用する YBK に金銭的価値はありません。</footer>
    </>
  );
}

export default function Explorer() {
  const params = useSearchParams();
  const page = Number(params.get("page"));
  return <Screen key={params.toString()} view={params.get("view") || ""} id={params.get("id") || ""}
    page={Number.isSafeInteger(page) && page > 0 && page <= 1e7 ? page : 0} />;
}
