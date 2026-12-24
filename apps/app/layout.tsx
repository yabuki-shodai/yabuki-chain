import type { Metadata } from "next";
import type { ReactNode } from "react";
import "./globals.css";

export const metadata: Metadata = {
  title: "YabukiScan | YabukiChain エクスプローラー",
  description: "YabukiChain のブロック、送金、アカウント、バリデータを検索",
};

export default function Layout({ children }: { children: ReactNode }) {
  return <html lang="ja"><body>{children}</body></html>;
}
