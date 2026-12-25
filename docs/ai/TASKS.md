# タスク台帳

Manager が状態の変化ごとに更新する。対象パスはリポジトリのルートを基準とする。

| タスクID | タスク名 | 作業内容 | 優先度 | 依存タスク | 担当エージェント | 対象ファイル | 完了条件 | テスト方法 | ステータス | コミットハッシュ |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| AI-001 | 開発体制と管理文書の整備 | 既存資料を調査し、役割・手順・再開地点を記録する | 高 | なし | Manager（文書・検証・Git）、worker（独立調査） | docs/ai/{REQUIREMENTS,DESIGN,TASKS,DECISIONS,PROGRESS}.md | 調査結果を照合し、日本語の5文書をレビューしてローカルにコミットする | 文書数、リンク、台帳の列、差分、機密情報、履歴を確認 | DONE | d40aa1057cdc044963298abba3f3b30bb69b5195 |
| AI-002 | Go基盤と暗号処理 | モジュール、鍵、アドレス、正規化ハッシュと署名 | 高 | AI-001 | worker | go.mod、.gitignore、internal/crypto | 安定したハッシュと鍵・署名検証 | 固定値、異常長、改変テスト | DONE | 8614b29cef0aa4dcac8b8f1b7e32b07310232241 |
| AI-003 | Genesis 設定 | 設定の厳格な読込と公開サンプル | 高 | AI-002 | genesis | internal/config、configs/genesis.json | 必須項目、形式、順序、重複を検証 | 正常・不正 JSON、順序テスト | DONE | 36554755fb51ced0384ed72b42ead3074fb4f146 |
| AI-004 | 署名付き送金 | 作成・署名、静的検証 | 高 | AI-002 | transfers | internal/transaction | 送信元とチェーン、金額、署名を検証 | 改変、異なるチェーン、数値境界 | DONE | 2e60f3d3d85b60b03a9ff832876e293e5708c111 |
| AI-005 | アカウント状態 | 発行、状態ルート、残高と連番の更新 | 高 | AI-004 | transfers | internal/account | 手数料を含む状態遷移と失敗時の原子性 | 残高、連番、同一アドレス、順序テスト | DONE | d20e076d4f117a477b6a4164a6761357e7e68022 |
| AI-006 | ブロック構造 | 取引ルート、ヘッダ、署名と検証 | 高 | AI-004 | worker | internal/block | 順序、親、署名の検証と改変検出 | 空・奇数件、改変、不正な親 | DONE | 1c043bd66761ee6ecabdba413098cf270701905d |
| AI-007 | Genesis とチェーン検証 | 初期状態生成、通常ブロック作成と再実行 | 高 | AI-003、AI-005、AI-006 | genesis | internal/blockchain | 設定と状態に基づき決定的に生成・検証 | 仕様書第2章の再現性、残高、状態改変 | DONE | 4627fbe546a59fc1931960ee1d31682a87c81612 |
| AI-008 | bbolt 永続化 | 初期化、原子的な追加と検索、再オープン | 高 | AI-007、AI-011 | transfers | internal/storage、go.mod、go.sum | 異なる起点を拒否し履歴と残高を復元 | DB 再起動、失敗時のロールバック | DONE | e6177e1326fcab671265e858a83707c5f402f4a3 |
| AI-009 | 結合検証 | 独立 DB での送金と再起動の再現 | 高 | AI-008 | genesis | tests/integration | 独立した実行で同じ履歴と状態 | 複数ブロック・再送・再起動 | DONE | 5aeb52cc61fbd62344169118e51b86b63a260674 |
| AI-010 | 利用手順と最終確認 | 仕様と実装の対応、検証手順を記録 | 中 | AI-009 | Manager | README.md、docs/ai/*.md | 全体の検証と記録が完了 | Go 全体検証、リンクと履歴の照合 | DONE | be26cbb8f03321977a2cb0a5550bac4c37918f6b |
| AI-011 | 保存済みブロックの照合を共通化 | 承認と提案順の検証をチェーン層に集約 | 高 | AI-007 | genesis | internal/blockchain | 再起動と追加時に同じ署名・登録規則を使える | 署名、登録外、承認不足、順序違いを単体検証 | DONE | f24351f316f1689e5732d267e28b4a61488409ba |
| AI-012 | Mempool | 署名・残高・連番の検証と再構築 | 高 | AI-008 | worker | internal/mempool | 容量超過と競合を拒否 | 正常・過負荷・再送 | DONE | d071a9ea4d8dca9ae3aad5b115f486689b95f334 |
| AI-013 | P2P | 登録ピアの検出、通信、再接続 | 高 | AI-008 | genesis | internal/network go.mod go.sum | 実通信と未登録の拒否 | ループバックと不正入力 | DONE | b43e2988850f563d90014a8edfbf97350ad1c5d5 |
| AI-014 | PoA | 署名前の永続記録と承認収集 | 高 | AI-011、AI-008 | transfers | internal/block internal/blockchain internal/storage internal/consensus/poa | 再起動後も別提案を署名しない | 競合・停止復旧 | DONE | 6cd46c14862833f66a50c6e4052118f3c0d50de4 |
| AI-015 | ノード統合 | 取引配信、提案、承認、確定、同期 | 高 | AI-012、AI-014 | transfers | internal/node | 順番と全員承認を守り追従する | 正常・異常系テスト | DONE | 2f95081b0ec115a6ed221dbec1951399b89ba467 |
| AI-016 | 3ノード構成 | ローカル初期化と起動、Docker構成 | 高 | AI-013、AI-015、AI-019 | transfers | cmd/yabuki Dockerfile compose.yaml .dockerignore | 独立した鍵とDBで動作 | Compose 起動・ログ確認 | DONE | 1fc49998222517b4eb0d2023845a5d4c870184fa |
| AI-017 | ネットワーク結合検証 | 3ノードの送金と復旧 | 高 | AI-013、AI-015 | genesis | tests/integration | 確定、停止、再開、同期を再現 | 実通信・競合検出 | DONE | 649a325cac43337d70b503bc192d889e1f4c194b |
| AI-018 | 設計・利用手順 | 動作確認と引き継ぎ | 高 | AI-016、AI-017 | Manager | README.md docs/ai/REQUIREMENTS.md docs/ai/DECISIONS.md docs/ai/DESIGN.md docs/ai/TASKS.md docs/ai/PROGRESS.md | 全要件と履歴を照合 | 全体検証・リンク確認 | DONE | abd76bbc3a288655d3590760f66796f8729a16f1 |
| AI-019 | ローカル設定 | 鍵・Genesis生成と再利用 | 高 | AI-003、AI-004 | worker | internal/localnet .gitignore | 鍵を分離し既存データを保護 | 初期化・再実行・破損検査 | DONE | 2bb0c5f21019ef7fbf6fc552814682b475775f5c |
| AI-020 | JSON-RPC | 仕様10メソッドと履歴、統計 | 高 | AI-015 | transfers | internal/rpc internal/storage | 引数、上限、エラーと検索を検証 | Go 単体・競合 | DONE | d852941f210ee20d7e95b08b85539378361373c9 |
| AI-021 | 送金クライアント | ローカル鍵、署名と問い合わせ | 高 | AI-004 | worker | internal/wallet | 鍵が流出せず署名可能 | 模擬RPC・異常系 | DONE | 5af500a5f5e4302e22a8521e91d3915ba5e507c8 |
| AI-022 | YabukiScan | Next.jsと共有RPCクライアント、検索・詳細・統計 | 高 | AI-015 | genesis | apps .gitignore | 仕様第7章の検索と表示 | 型・Lint・ビルド | DONE | 60dbb7208a4a75a89febbea16a7093dbf7f89f47 |
| AI-023 | 実行コマンド | RPC起動、ウォレットCLIとIPv6通信 | 高 | AI-020、AI-021 | transfers | cmd/yabuki compose.yaml internal/network internal/localnet | 管理鍵と生成先で送金できる | CLI・Compose・IPv6 | DONE | 201da57ab96f17411b23177da25e74b1d39b5f6f |
| AI-024 | YabukiWallet | 鍵管理、署名、送受金、履歴、復元 | 高 | AI-022 | genesis | apps/wallet apps/app/wallet apps/explorer/Explorer.tsx apps/app/globals.css apps/package.json | クライアントで完結する | ブラウザ試験 | DONE | b9b9ba8e4e8276acaaa146230516ed2fa529d408 |
| AI-025 | AWS 配備構成 | Terraformとノード配備、HTTPS、監視 | 高 | AI-019 | worker | infrastructure | 課金なしで配備物を検査 | fmt、validate、模擬テスト | DONE | 3f803548d1b46c446dff0ea20aaff6e9eea96468 |
| AI-026 | 品質検証 | 競合、異常系、負荷とファジング | 高 | AI-020 | worker | tests/quality internal/node | 再現可能な検証と性能値 | race、fuzz、計測 | DONE | 18662aee872cf5e55cc2fef62a5ce58a2887ebd5 |
| AI-027 | E2E | 3ノードとブラウザ、送金を検証 | 高 | AI-023、AI-024の画面仕様確定 | transfers | tests/e2e | 送金が履歴と画面に反映 | Playwright・Compose | DONE | 1731c0778f84947c31ffb3a520f0924e8af330f2 |
| AI-028 | 運用と引き継ぎ | 手順、検証結果と残課題 | 高 | AI-025〜027 | Manager | README.md docs/ai/REQUIREMENTS.md docs/ai/DESIGN.md docs/ai/TASKS.md docs/ai/DECISIONS.md docs/ai/PROGRESS.md | 差分と履歴を照合 | 全体検証 | DONE | 39cf0c25bf2d7cbce67acca3ce7e132b79f3d738 |
| AI-030 | CSS の適用範囲を整理 | 共通部品と各画面のスタイルを CSS Modules に分離 | 高 | AI-022、AI-024 | genesis、transfers | apps/app、apps/explorer、apps/wallet | 全体指定を基礎設定に限定し表示・操作を維持 | 型・Lint・ビルド・単体試験・画面比較 | DONE | 4d004c8fbbd0bbdee23105fb7d46d20ec4c1d58e |

## 対象範囲の変更

ユーザーの指定により、フェーズ5は AI-025 の Terraform 構成、配備手順、ローカル検証で完了した。実環境への配備と稼働確認に割り当てた AI-029 は未実施のまま今回の集計から除外し、欠番とする。

## 状態と記録方法

- TODO（未着手）→ IN_PROGRESS（作業中）→ IN_REVIEW（レビュー中）→ DONE（コミット済み）。
- 差し戻しは NEEDS_FIX（修正待ち）とし、修正開始時に IN_PROGRESS に戻す。
- 解消できない障害は BLOCKED（作業停止中）とし、原因と再開条件を [PROGRESS.md](PROGRESS.md) に記録する。独立した作業は継続する。
- 完了時に実際のコミットハッシュを記入する。進捗記録のみのコミットは追記対象外とする。
