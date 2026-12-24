import { Suspense } from "react";
import Explorer from "@/explorer/Explorer";
import ui from "@/app/ui.module.css";

export default function Home() {
  return <Suspense fallback={<p className={ui.notice}>読み込み中…</p>}><Explorer /></Suspense>;
}
