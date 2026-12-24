# 進捗と引き継ぎ

## AI-001 の調査

- 起点は main の 02d1e4b。直前の c5d7483 で README が追加された。開始時の作業ツリーに未コミット変更はなかった。
- Manager と Worker が [README](../../README.md) と [初期仕様書](../specification.md) を確認した。既存のコード、依存定義、DB、テスト、ビルド設定、AGENTS.md、独自のコーディング規約はない。
- Windows の PATH では Go と Docker が見つからず、WSL では両コマンドの存在を確認した。動作やバージョンは未検証。
- ユーザーの指定により、今回は開発管理のみを対象とした。[判断記録](DECISIONS.md) を参照。

## 現在の状況

docs/ai-development で5文書を作成し、レビュー中。次にリンクと台帳、コミット対象を検証する。
