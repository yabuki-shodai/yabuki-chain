"use client";

import Link from "next/link";
import ui from "@/app/ui.module.css";
import styles from "./wallet.module.css";
import { useEffect, useRef, useState, type FormEvent } from "react";
import { ArrowLeft, Download, LockKeyhole, ShieldCheck, WalletCards } from "lucide-react";
import { createBackup, unlock, type Wallet } from "./crypto";
import Account from "./Account";

const storageKey = "yabuki.wallet.v1";
type Mode = "loading" | "create" | "restore" | "unlock" | "unavailable";

function Access({ mode, setMode, onOpen }: {
  mode: Mode;
  setMode: (value: Mode) => void;
  onOpen: (wallet: Wallet) => void;
}) {
  const password = useRef<HTMLInputElement>(null);
  const confirmation = useRef<HTMLInputElement>(null);
  const file = useRef<HTMLInputElement>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  async function submit(e: FormEvent) {
    e.preventDefault();
    const pass = password.current?.value;
    if (!pass || busy) return;
    if (pass.trim().length < 12) return setError("パスワードは12文字以上で入力してください。");
    if (mode === "create" && pass !== confirmation.current?.value) return setError("パスワードが一致しません。");
    setError("");
    setBusy(true);
    try {
      let encrypted: string;
      if (mode === "restore") {
        const selected = file.current?.files?.[0];
        if (!selected || selected.size > 1024) return setError("暗号化済みのバックアップを選択してください。");
        encrypted = await selected.text();
      } else if (mode === "create") {
        encrypted = await createBackup(pass);
      } else {
        encrypted = localStorage.getItem(storageKey) ?? "";
      }
      const wallet = await unlock(encrypted, pass);
      if (mode !== "unlock") {
        if (localStorage.getItem(storageKey) !== null) return setError("既存のウォレットがあります。ページを再読み込みしてください。");
        localStorage.setItem(storageKey, JSON.stringify(JSON.parse(encrypted)));
      }
      onOpen(wallet);
    } catch {
      setError(mode === "create" ? "作成できません。ブラウザの Ed25519 対応と保存設定を確認してください。" :
        "復号できません。パスワードとバックアップを確認してください。");
    } finally {
      if (password.current) password.current.value = "";
      if (confirmation.current) confirmation.current.value = "";
      setBusy(false);
    }
  }

  if (mode === "loading") return <div className={ui.notice} role="status">読み込み中…</div>;
  if (mode === "unavailable") return <p className={ui.notice} role="alert">HTTPS または localhost で、Web Crypto とローカル保存が利用できるブラウザを使用してください。</p>;
  const create = mode === "create";
  const restore = mode === "restore";
  const title = create ? "ウォレットを作成" : restore ? "バックアップから復元" : "ウォレットを開く";
  return <div className={`${ui.panel} ${styles.gate}`}>
    <div className={styles.gateIntro}>
      <WalletCards size={48} />
      <h1>YabukiWallet</h1>
      <p>テストネットで YBK を送受信できます。署名に使う秘密鍵は、このブラウザ内で暗号化して保存します。</p>
      <small className={ui.meta}><ShieldCheck size={18} />パスワードは再発行できません。</small>
    </div>
    <form onSubmit={submit} className={styles.access}>
      <h2>{title}</h2>
      {restore && <label>バックアップファイル<input ref={file} type="file" accept=".json" required /></label>}
      <label>パスワード<input ref={password} type="password" placeholder="12文字以上" minLength={12} maxLength={256}
        autoComplete={create ? "new-password" : "current-password"} required /></label>
      {create && <label>パスワード（確認）<input ref={confirmation} type="password" autoComplete="new-password" required /></label>}
      {error && <p role="alert">{error}</p>}
      <button className={ui.button} disabled={busy}>{busy ? "処理中…" : create ? title : restore ? "復元する" : "ロック解除"}</button>
      {(create || restore) && <button className={styles.textButton} type="button" disabled={busy}
        onClick={() => setMode(create ? "restore" : "create")}>{create ? "バックアップから復元" : "新規作成に戻る"}</button>}
    </form>
  </div>;
}

function download() {
  const data = localStorage.getItem(storageKey);
  if (!data) throw new Error("バックアップがありません");
  const url = URL.createObjectURL(new Blob([data], { type: "application/json" }));
  const a = document.createElement("a");
  a.download = "yabuki-wallet.json";
  a.href = url;
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export default function WalletPage() {
  const [mode, setMode] = useState<Mode>("loading");
  const [wallet, setWallet] = useState<Wallet>();
  const [error, setError] = useState("");

  useEffect(() => {
    function detect() {
      setWallet(undefined);
      try {
        if (!crypto.subtle) return setMode("unavailable");
        setMode(localStorage.getItem(storageKey) !== null ? "unlock" : "create");
      } catch {
        setMode("unavailable");
      }
    }
    const timer = setTimeout(detect, 0);
    window.addEventListener("storage", detect);
    return () => {
      clearTimeout(timer);
      window.removeEventListener("storage", detect);
    };
  }, []);

  useEffect(() => {
    if (!wallet) return;
    const lock = () => setWallet(undefined);
    let timer: ReturnType<typeof setTimeout>;
    const reset = () => {
      clearTimeout(timer);
      timer = setTimeout(lock, 5 * 60 * 1000);
    };
    reset();
    window.addEventListener("pointerdown", reset);
    window.addEventListener("keydown", reset);
    window.addEventListener("pagehide", lock);
    return () => {
      clearTimeout(timer);
      window.removeEventListener("pointerdown", reset);
      window.removeEventListener("keydown", reset);
      window.removeEventListener("pagehide", lock);
    };
  }, [wallet]);

  return <div className={styles.wallet}>
    <header className={ui.header}><div className={`${ui.wrap} ${styles.container} ${styles.bar}`}>
      <Link className={`${ui.brand} ${styles.brand}`} href="/wallet"><WalletCards color="#165cf3" size={30}/>Yabuki<span>Wallet</span></Link>
      <Link className={ui.back} href="/"><ArrowLeft size={16} />YabukiScan</Link>
    </div></header>
    <main className={`${ui.wrap} ${styles.container} ${styles.main}`}>
      {wallet ? <>
        <div className={styles.actions}>
          <span>テストネット · 5分間操作がないとロックします</span>
          <button onClick={() => { try { download(); } catch { setError("保存できません。ブラウザの設定を確認してください。"); } }}>
            <Download size={16} />バックアップを保存</button>
          <button onClick={() => setWallet(undefined)}><LockKeyhole size={16} />ロック</button>
        </div>
        {error && <p role="alert">{error}</p>}
        <Account wallet={wallet}/>
      </> : <Access key={mode} mode={mode} setMode={setMode} onOpen={w => { setMode("unlock"); setWallet(w); }} />}
    </main>
    <footer className={`${ui.footer} ${ui.wrap} ${styles.container}`}>テスト用 YBK に金銭的価値はありません。ブラウザのデータを削除する前に暗号化バックアップを保存してください。</footer>
  </div>;
}
