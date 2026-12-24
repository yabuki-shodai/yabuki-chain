# YabukiChain

YabukiChain は、Go で開発する Proof of Authority（PoA）方式のレイヤー1ブロックチェーンです。3台のバリデータで稼働する、軽量かつ低コストなテストネットを目指します。

[開発ロードマップ](docs/specification.md) のフェーズ1〜4を実装し、フェーズ5の配備用コードとフェーズ6の試験を追加しました。ローカルの3ノードで送受金からブロック確定、検索、復旧まで確認できます。今回のフェーズ5は Terraform 構成、配備手順、ローカル検証までです。AWS への適用や課金を伴う操作は行いません。

## Docker で3ノードを起動する

Linux または WSL で Go 1.22 以上と Docker Compose v2 を用意し、リポジトリのルートで実行します。初回は依存モジュールの取得に時間がかかります。Dockerfile はホストでビルドした Linux 用バイナリだけを取り込むため、コードを変更した場合も最初の行から実行してください。

```sh
CGO_ENABLED=0 GOOS=linux go build -o bin/yabuki ./cmd/yabuki
docker compose up --build -d
docker compose ps -a
docker compose logs -f node1 node2 node3
```

- 初期化用の `init` が終了コード0で終了し、3台が稼働します。各ノードは Compose 内の DNS で相手を見つけ、登録された通信鍵の Peer ID を確認します。node1 の RPC だけをホストの `127.0.0.1:8545` に公開します。ポートは `YABUKI_RPC_PORT` で変更できます。
- 新しい環境で `YABUKI_DEMO=1 docker compose up --build -d` を実行すると node3 が管理者から最初のバリデータ宛ての署名済み送金（1 YBK）を配信します。管理者の Nonce が0のときだけ使用します。初期化時に作成した同じ取引は確定後に再送しません。
- 各ノードの「ブロック確定」ログで、同じ `height` の `hash` と `transactions` が一致することを確認します。デモ送金を含む高さは `transactions=1` です。通常は約5秒ごとに空ブロックも生成します。

### 停止と復旧を確認する

ログの追跡を Ctrl+C で終了し、次のコマンドを順に実行します。

```sh
docker compose stop node3
docker compose logs --tail=5 node1 node2
sleep 11
docker compose logs --tail=5 node1 node2
docker compose start node3
docker compose logs -f node1 node2 node3
```

停止前に承認済みのブロックが反映された後は、残り2台だけでは新たに確定できません。停止中に生成間隔を2回分ほど待って高さを比較し、復帰後に3台が同じ履歴に追従することを確認します。

検証を終えるときは `docker compose down` で停止します。次回も同じプロジェクト名と名前付きボリュームを使ってください。管理者鍵は初期化用の専用ボリュームに、各ノードの署名鍵・通信鍵と DB はそれぞれの専用ボリュームに保存します。秘密鍵を複製して別の DB で動かすことや、古い DB に戻すことは二重署名につながるため避けてください。

## CLI で送受金する

以下の例では curl と Python 3 を使います。リポジトリのルートで実行します。管理鍵は初期化用ボリュームに残し、一時的な client コンテナで読み取り専用で使います。ウォレットの保存には、Linux のホームディレクトリなど所有者限定のファイル権限が有効な場所を使います。

```sh
RPC=http://127.0.0.1:8545/rpc
INFO=$(curl -fsS -H 'Content-Type: application/json' \
  --data '{"jsonrpc":"2.0","method":"getChainInfo","params":{},"id":1}' "$RPC")
echo "$INFO"
CHAIN=$(echo "$INFO" | python3 -c 'import json,sys; print(json.load(sys.stdin)["result"]["chain_id"])')
ADMIN=$(echo "$INFO" | python3 -c 'import json,sys; print(json.load(sys.stdin)["result"]["admin_address"])')
KEY="$HOME/yabuki-test.key"
bin/yabuki wallet create "$KEY"
TO=$(bin/yabuki wallet address "$KEY")
docker compose run --rm --no-deps client send http://node1:8545/rpc "$CHAIN" /data/admin/admin.key "$TO" 1.25
```

次の照会で入金を確認します。残高は最小単位の整数なので、1.25 YBK は `125000000` です。送金コマンドの金額は YBK 単位で、小数点以下8桁まで指定できます。

```sh
bin/yabuki balance "$RPC" "$TO"
bin/yabuki block "$RPC" 1
# 入金確定後に管理者へ 0.25 YBK を返す
bin/yabuki send "$RPC" "$CHAIN" "$KEY" "$ADMIN" 0.25
```

送金コマンドはノードが受理した取引 ID を表示します。確定後の残高は手数料0.0001 YBKを引いた `99990000` です。未確定の場合は履歴と Nonce を確認し、同じ取引を重ねて送信しないでください。既存の鍵は上書きできません。再利用する場合は作成コマンドを省略します。CLI の鍵は暗号化していないため、共有フォルダやリポジトリに保存しないでください。

## YabukiScan と YabukiWallet

Node.js 24 と npm を用意し、3ノードを起動したまま別の端末で実行します。

```sh
cd apps
npm ci
npm run build
npm start -- --hostname 127.0.0.1
```

- `http://127.0.0.1:3000/` でブロック高、ハッシュ、アドレスから検索できます。確定済みの取引やバリデータ、直近最大60ブロックの TPS と平均生成間隔も表示します。
- `http://127.0.0.1:3000/wallet` で12文字以上のパスワードを使ってウォレットを作成します。受取アドレスをコピーし、前節の `TO` に指定して管理者から送金できます。送金先と手数料、チェーン ID を確認してから署名してください。
- Web Crypto の Ed25519 に対応するブラウザで HTTPS またはループバックを使ってください。鍵はオリジンごとにブラウザ内で暗号化して保管します。先に「バックアップを保存」で暗号化 JSON を保存し、パスワードを別途保管してください。新しいブラウザで「バックアップから復元」を選択すると同じ鍵を利用できます。復元にはファイルとパスワードの両方が必要です。
- ブラウザの `/rpc` を Next.js がノードへ転送します。接続先を変える場合はビルド前に `YABUKI_RPC_URL` を設定します。ローカル以外は信頼できる HTTPS の接続先だけを使用してください。ノードへの引数とエラーは [JSON-RPC の設計](docs/ai/DESIGN.md) に記載しています。

## 配備と検証

[Lightsail の配備手順](infrastructure/README.md) では東京の3台を想定しています。Terraform のモック試験とローカルの IPv6 通信を検証しました。AWS の実リソース、公開 DNS、TLS 証明書と通知の実動作は未検証です。クラウドの作成には料金が発生します。

以下はリポジトリのルートから実行します。ブラウザ結合試験はテスト通貨を実際に移動するため、専用のプロジェクトで [E2E 手順](tests/e2e/README.md) に従ってください。

```sh
(cd apps && npm test && npm run typecheck && npm run lint && npm run build)
# ブラウザ結合試験の初回のみ
(cd apps && npx playwright install chromium)
go test -race -shuffle=on -count=3 ./cmd/... ./internal/... ./tests/...
go test ./tests/quality -run '^$' -fuzz '^FuzzRPC$' -fuzztime 10s -parallel 2
go test ./tests/quality -run '^$' -bench BenchmarkParallelBalance -benchmem -cpu 1,4 -benchtime 2s -count 3
docker stats --no-stream $(docker compose ps -q node1 node2 node3)
```

## Go のテストを実行する

Linux または WSL で実行してください。鍵ファイルの権限を検査するため、一時ディレクトリには Linux のファイルシステムを使用します。

```sh
go mod download
go build ./cmd/... ./internal/... ./tests/...
go vet ./cmd/... ./internal/... ./tests/...
go test -count=1 ./cmd/... ./internal/... ./tests/...
go test -v -count=1 ./tests/integration
```

結合テストは一時ディレクトリに独立した DB を作り、テスト用の鍵で署名した送金を検証します。再起動前後のブロック、取引、残高、Nonce を照合します。競合検出を追加する場合は、対応環境で C コンパイラを用意して `go test -race ./cmd/... ./internal/... ./tests/...` を実行してください。

### Genesis と鍵の取り扱い

[サンプル設定](configs/genesis.json) はフェーズ1の起点の再現用です。サンプルに対応する秘密鍵は保存していないため、この設定での送金や承認はできません。Compose では実行環境ごとに別の Genesis を生成します。秘密鍵は設定ファイルやリポジトリに含めないでください。

サンプルの Genesis ハッシュは `3454458cf94982b27c0ca9d0cac4cd1eebe469e145625fe26851757556c2558b` です。設定の検証方法やハッシュの計算規則は [設計文書](docs/ai/DESIGN.md) に記載しています。

## 基本仕様

| 項目 | 仕様 |
| --- | --- |
| ネイティブ通貨 | YABUKI Coin（YBK） |
| 最大供給量 | 21,000,000 YBK |
| 最小単位 | 0.00000001 YBK |
| 初期発行 | Genesis で全量を発行し、テストネット用管理アドレスに配布 |
| コンセンサス | PoA。3名のバリデータが順番に提案し、全員の承認で確定 |
| ブロック生成間隔 | 5秒（目標） |
| 残高管理 | アカウントベース |
| ハッシュ・署名 | SHA-256、Ed25519 |
| スマートコントラクト | 初期版では非対応 |

テストネット上の YBK に金銭的価値はありません。

## MVP

| 機能 | 内容 |
| --- | --- |
| ブロック管理 | ブロックの生成・検証・保存 |
| アカウント管理 | 鍵とアドレスの生成、残高と Nonce の管理 |
| トランザクション | YBK の送金、トランザクションの署名・検証 |
| 暗号処理 | ハッシュ計算、電子署名 |
| コンセンサス | PoA によるブロック生成・承認・確定 |
| Mempool | 未確定トランザクションの管理 |
| P2P 通信 | ノードの接続、ブロックの共有・同期 |
| データ保存 | ブロック、トランザクション、残高の永続化 |
| RPC | 残高照会、署名済みトランザクションの送信、ブロック情報の取得 |
| CLI | ノード起動、ウォレット生成、送金操作 |

## 開発方針

チェーン本体には Go、永続化には bbolt、P2P 通信には go-libp2p を使用しています。YabukiScan と YabukiWallet には Next.js と TypeScript を使用しています。通信と署名の規則は [設計文書](docs/ai/DESIGN.md) を参照してください。

## 今後の拡張候補
- **YabukiFaucet** — テスト用 YBK の配布
- **ネットワーク監視・管理画面** — ノードとネットワークの稼働状況の確認

ライセンスは MIT License を予定しています。
