# 東京リージョンでのテストネット配備

初回配備用の構成。AWS 利用、課金、外部公開、破棄はそれぞれ承認を得てから行う。ローカルの Docker で3ノードの確定、送金、再起動を確認してから進む。以下はリポジトリのルートから実行する。

## AWS に接続せずに検査する

Terraform 1.7 以上を使う。初回の init にはプロバイダーの取得が必要。テストは mock_provider でリソースを模擬する。

```bash
terraform -chdir=infrastructure/terraform fmt -check -recursive
terraform -chdir=infrastructure/terraform init -backend=false
terraform -chdir=infrastructure/terraform validate
terraform -chdir=infrastructure/terraform test
bash -n infrastructure/deploy.sh
bash -n infrastructure/prepare.sh
```

## 作成前の確認

専用の AWS アカウントと Linux の管理端末を推奨する。管理端末はグローバル IPv6 で接続でき、Go、Python 3、OpenSSH、GNU tar、AWS CLI が必要。AWS 認証には一時的な認証情報を使う。東京の Lightsail に登録済みの SSH 鍵名だけを Terraform に渡す。秘密鍵、トークン、アクセスキーを tfvars、user_data、state に書かない。state と plan はメールアドレスやネットワーク情報を含むため、権限を絞り暗号化した場所で管理する。

AWS の参照が許可されたら利用可能な AZ、Ubuntu のイメージ、IPv6 専用バンドルを確認する。目標は各2 vCPU、1 GB RAM、40 GB SSD の x86_64 インスタンス3台。料金と転送枠も確認する。

```bash
export AWS_DEFAULT_REGION=ap-northeast-1
aws sts get-caller-identity
aws lightsail get-regions --include-availability-zones --query "regions[?name=='ap-northeast-1'].availabilityZones"
aws lightsail get-blueprints --query "blueprints[?isActive && contains(blueprintId,'ubuntu')].[blueprintId,version]"
aws lightsail get-bundles --query 'bundles[?isActive].[bundleId,cpuCount,ramSizeInGb,diskSizeInGb,price,transferPerMonthInGb]'
aws lightsail get-key-pairs --query 'keyPairs[].name'
umask 077
cp -n infrastructure/terraform/terraform.tfvars.example infrastructure/terraform/terraform.tfvars
```

例の値をすべて確認して置き換える。管理 IPv6 は原則 /128、通知先は運用担当者のメール。予算はアカウント全体の月額実績が設定額の80%を超えたときに通知する。初期値15 USDは仕様上の試算で、通知には遅延があり、課金は自動停止しない。[AWS Budgets の説明](https://docs.aws.amazon.com/cost-management/latest/userguide/budgets-managing-costs.html)を参照。

## 承認後の構築

```bash
terraform -chdir=infrastructure/terraform init
terraform -chdir=infrastructure/terraform plan -out=create.tfplan
terraform -chdir=infrastructure/terraform show create.tfplan
# 対象アカウント、3台の構成、料金、通知先、公開範囲を確認し、課金の許可後だけ実行
terraform -chdir=infrastructure/terraform apply create.tfplan
terraform -chdir=infrastructure/terraform output node_ipv6
for i in 1 2 3; do
  aws lightsail get-instance-port-states --instance-name "yabuki-node$i"
done
```

[Lightsail のポート設定](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/lightsail_instance_public_ports)はインスタンス作成後に適用される。作成直後や失敗時に既定ルールが残る可能性がある。SSH 22 は管理 IPv6 のみ、TCP 4001 は他の2台の IPv6 /128 のみ、TCP 443 は node1 だけで全 IPv6 を許可する。外部に 80 と 8545 を開けない。設定が一致しない場合は配備を中止する。

自分で管理する公開ホスト名の AAAA レコードを node1 だけに向け、競合する A レコードを外す。TCP 443 の TLS-ALPN チャレンジと IPv6 経由の ACME 接続が必要。[Caddy の自動 HTTPS](https://caddyserver.com/docs/automatic-https)を参照。3台それぞれの SSH ホスト鍵は信頼できる別経路で指紋を照合してから管理端末の known_hosts に登録する。

## 鍵生成と初回配備

Linux amd64 環境で、既存ネットワークと共有しない専用ディレクトリを使う。管理鍵とバリデータ鍵のバックアップはオフラインで暗号化して保管する。各バリデータ鍵で同時に2台を稼働させない。

```bash
umask 077
export YABUKI_DATA_DIR="$HOME/yabuki-tokyo"
export SSH_KEY="$HOME/.ssh/lightsail-tokyo"
export RPC_HOST=rpc.example.com  # 実際に管理する DNS 名に変更
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o bin/yabuki ./cmd/yabuki
bin/yabuki init
# 鍵のバックアップと外部公開の許可を確認した後だけ実行
bash infrastructure/deploy.sh
```

deploy.sh は専用の新規 Ubuntu インスタンスを前提とする。SSH 経由で各ノードにバイナリ、genesis.json、peers.json と自分の validator.key、identity.key だけを転送する。管理鍵や demo.json は転送しない。既存の /var/lib/yabuki またはバイナリがある場合は停止する。途中で失敗したときは配備済みのホストを確認し、鍵や chain.db を消さずに未完了の処理を調査する。

prepare.sh は専用ユーザーと systemd ユニットを作り、node1 にのみ Ubuntu パッケージの Caddy を導入する。IPv6 でパッケージを取得できることが必要。既定の Caddyfile を置き換える。ホスト全体の journald を永続128 MB、揮発32 MB、保持7日までに制限する。

## 稼働確認と復旧

各ホストで次のコマンドを実行し、全台でブロック高とハッシュを照合する。node1 のみ RPC が 127.0.0.1:8545 で待ち受ける。

```bash
sudo systemctl status yabuki
sudo journalctl -u yabuki -n 50 --no-pager
sudo ss -lntp
# node1 のみ
sudo journalctl -u caddy -n 50 --no-pager
```

管理端末から TLS 証明書を検証したまま疎通を確認する。チェーン ID をローカルの genesis.json と照合する。

```bash
curl -6 --fail-with-body --max-time 10 -H 'Content-Type: application/json' \
  --data '{"jsonrpc":"2.0","id":1,"method":"getChainInfo","params":{}}' "https://$RPC_HOST/rpc"
```

保守時は1台ずつ対象ホストで `sudo systemctl restart yabuki` を実行し、再接続と確定再開を確認する。全員の承認が必要なため停止中は確定が止まる。復旧時は直近の署名状態と DB の整合を確認し、古い DB で再署名しない。IPv6 が変わった場合は Terraform の送信元制限、全ノードの YABUKI_PEER_ADDRS、DNS と known_hosts を再確認する。

## 終了時

インスタンスの停止だけで費用がなくなるとは限らない。破棄では DB、鍵、ログ、予算通知も失われる。事前に公開 DNS を取り下げ、全ノードを停止して必要なバックアップを確認する。破棄の明示的な承認を得てから `terraform -chdir=infrastructure/terraform plan -destroy -out=destroy.tfplan` で対象を確認し、承認された計画のみ `terraform -chdir=infrastructure/terraform apply destroy.tfplan` で実行する。管理端末の鍵や外部 DNS、別途作成したスナップショットなどは管理対象外のため、残存リソースと請求を確認する。
