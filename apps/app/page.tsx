import { Suspense } from "react";
import Explorer from "@/explorer/Explorer";

export default function Home() {
  return <Suspense fallback={<p className="notice">読み込み中…</p>}><Explorer /></Suspense>;
}
