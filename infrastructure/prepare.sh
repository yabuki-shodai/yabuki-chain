#!/usr/bin/env bash
# deploy.sh から各ノード上で一度だけ実行する。
set -euo pipefail
i=$1
peers=$2
host=$3
mkdir -m 0755 /var/lib/yabuki
useradd --system --user-group --home-dir /var/lib/yabuki --no-create-home --shell /usr/sbin/nologin yabuki
rpc=""
if [[ $i == 1 ]]; then
  rpc="Environment=YABUKI_RPC_LISTEN=127.0.0.1:8545"
  apt-get -o Acquire::ForceIPv6=true update
  DEBIAN_FRONTEND=noninteractive apt-get -o Acquire::ForceIPv6=true install -y caddy
  cat >/etc/caddy/Caddyfile <<EOF
{
    auto_https disable_redirects
}
$host {
    @rpc {
        path /rpc
        method POST
    }
    handle @rpc {
        reverse_proxy 127.0.0.1:8545
    }
    handle {
        respond 404
    }
}
EOF
  caddy validate --config /etc/caddy/Caddyfile
  systemctl enable caddy
  systemctl restart caddy
fi

mkdir -p /etc/systemd/journald.conf.d
cat >/etc/systemd/journald.conf.d/yabuki.conf <<'EOF'
[Journal]
SystemMaxUse=128M
RuntimeMaxUse=32M
MaxRetentionSec=7day
EOF
systemctl restart systemd-journald
cat >/etc/systemd/system/yabuki.service <<EOF
[Unit]
Description=YabukiChain node $i
After=network-online.target
Wants=network-online.target

[Service]
User=yabuki
Group=yabuki
UMask=0077
Environment=YABUKI_DATA_DIR=/var/lib/yabuki
Environment=YABUKI_P2P_LISTEN=/ip6/::/tcp/4001
Environment=YABUKI_PEER_ADDRS=$peers
$rpc
ExecStart=/usr/local/bin/yabuki node $i
Restart=on-failure
RestartSec=5
NoNewPrivileges=yes
PrivateTmp=yes
ProtectHome=yes
ProtectSystem=strict
ReadWritePaths=/var/lib/yabuki/node$i
LimitCORE=0

[Install]
WantedBy=multi-user.target
EOF
systemctl daemon-reload
