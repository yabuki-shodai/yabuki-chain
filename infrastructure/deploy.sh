#!/usr/bin/env bash
# 初回配備専用。実行前にホスト鍵と DNS を検証しておく。
set -euo pipefail
umask 077
cd "$(dirname "$0")/.."
: "${YABUKI_DATA_DIR:?専用ディレクトリの絶対パスが必要です}"
: "${SSH_KEY:?SSH 秘密鍵の絶対パスが必要です}"
: "${RPC_HOST:?公開 RPC の DNS 名が必要です}"
[[ $YABUKI_DATA_DIR == /* && $SSH_KEY == /* && -f $SSH_KEY ]]
[[ $RPC_HOST =~ ^([a-z0-9][a-z0-9-]*\.)+[a-z]{2,63}$ ]]
[[ -f "$YABUKI_DATA_DIR/public/genesis.json" && -x bin/yabuki ]]
bin/yabuki init

# Terraform 出力の IPv6 だけを SSH コマンドに渡す。
addresses=$(terraform -chdir=infrastructure/terraform output -json node_ipv6 | python3 -c '
import ipaddress, json, sys
ips = [ipaddress.IPv6Address(x) for x in json.load(sys.stdin)]
if len(ips) != 3 or len(set(ips)) != 3 or any(not x.is_global or x.scope_id for x in ips):
    sys.exit("IPv6 を3件指定してください")
print(*ips)')
read -ra nodes <<< "$addresses"
printf -v peers '/ip6/%s/tcp/4001,' "${nodes[@]}"
ssh_args=(-6 -i "$SSH_KEY" -o IdentitiesOnly=yes -o StrictHostKeyChecking=yes -o BatchMode=yes)

# 一台でも配備済みなら転送を開始しない。実際の作成時も mkdir で排他する。
for ip in "${nodes[@]}"; do
  ssh "${ssh_args[@]}" "ubuntu@$ip" 'sudo -n test ! -e /var/lib/yabuki && sudo -n test ! -e /usr/local/bin/yabuki'
done
for i in 1 2 3; do
  ip=${nodes[i-1]}
  ssh "${ssh_args[@]}" "ubuntu@$ip" "sudo -n bash -s -- $i ${peers%,} $RPC_HOST" < infrastructure/prepare.sh
  tar -cf - bin/yabuki -C "$YABUKI_DATA_DIR" public/genesis.json public/peers.json \
    "node$i/validator.key" "node$i/identity.key" |
    ssh "${ssh_args[@]}" "ubuntu@$ip" 'sudo -n tar --no-same-owner --keep-old-files -C /var/lib/yabuki -xf -'
  ssh "${ssh_args[@]}" "ubuntu@$ip" "
    set -eu
    cd /var/lib/yabuki
    sudo -n mv -n bin/yabuki /usr/local/bin/yabuki
    sudo -n chmod 0755 /usr/local/bin/yabuki
    sudo -n chmod 0755 public
    sudo -n chmod 0644 public/genesis.json public/peers.json
    sudo -n chmod 0700 node$i
    sudo -n chmod 0600 node$i/validator.key node$i/identity.key
    sudo -n chown yabuki:yabuki node$i node$i/validator.key node$i/identity.key
    sudo -n systemctl enable --now yabuki"
done
