#!/usr/bin/env bash
# One-Command NanoVercel DevOps Host Engine Installer (Ubuntu/Debian Free-Tier Ready)
# Usage:
#   curl -fsSL https://raw.githubusercontent.com/SUNNYKUMAR1232/nanovercel-devops/main/install.sh | sudo bash
set -euo pipefail

if [ "$(id -u)" -ne 0 ]; then
  echo "Please run as root or with sudo: curl -fsSL ... | sudo bash"
  exit 1
fi

export DEBIAN_FRONTEND=noninteractive
REPO_URL="${NANOVERCEL_REPO:-https://github.com/SUNNYKUMAR1232/nanovercel-devops.git}"
ADMIN_PW="${NANOVERCEL_PASSWORD:-$(openssl rand -hex 24)}"
APP_USER="${NANOVERCEL_USER:-ubuntu}"
if ! id "$APP_USER" >/dev/null 2>&1; then
  APP_USER="root"
fi

echo "=== [1/7] Ensuring 2GB swap buffer for 1GB free-tier RAM safety ==="
if [ "$(swapon --show | wc -l)" -eq 0 ] && [ ! -f /swapfile ]; then
  fallocate -l 2G /swapfile || dd if=/dev/zero of=/swapfile bs=1M count=2048
  chmod 600 /swapfile
  mkswap /swapfile
  swapon /swapfile
  echo '/swapfile none swap sw 0 0' >> /etc/fstab
fi

echo "=== [2/7] Installing Git, PostgreSQL, Caddy, and Go ==="
apt-get update -y
apt-get install -y curl ca-certificates gnupg git openssl postgresql postgresql-contrib caddy golang-go

if ! node -e 'const [major, minor] = process.versions.node.split(".").map(Number); process.exit(major > 22 || (major === 22 && minor >= 12) || (major === 20 && minor >= 19) ? 0 : 1)' >/dev/null 2>&1; then
  echo "=== [3/7] Installing Node.js 22 LTS ==="
  curl -fsSL https://deb.nodesource.com/setup_22.x | bash -
  apt-get install -y nodejs
fi

if ! command -v cloudflared >/dev/null 2>&1; then
  echo "=== [4/7] Installing Cloudflare Tunnel (cloudflared) ==="
  ARCH=$(dpkg --print-architecture)
  curl -fsSL "https://github.com/cloudflare/cloudflared/releases/latest/download/cloudflared-linux-${ARCH}.deb" -o /tmp/cloudflared.deb
  dpkg -i /tmp/cloudflared.deb
  rm -f /tmp/cloudflared.deb
fi

echo "=== [5/7] Building frontend assets and NanoVercel binary ==="
TMP_SRC="/tmp/nanovercel-src-$$"
git clone --depth 1 "$REPO_URL" "$TMP_SRC"
(cd "$TMP_SRC/frontend" && npm ci --no-audit --no-fund && npm run build:compact)
mkdir -p /var/lib/nanovercel/web
cp -a "$TMP_SRC/frontend/dist/." /var/lib/nanovercel/web/
(cd "$TMP_SRC/backend" && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /usr/local/bin/nanovercel .)
rm -rf "$TMP_SRC" /root/go /root/.cache/go-build

mkdir -p /home/"$APP_USER"/apps /var/lib/nanovercel /var/lib/nanovercel/backups /var/www/nanovercel
chown -R "$APP_USER:$APP_USER" /home/"$APP_USER"/apps || true
usermod -aG "$APP_USER" caddy 2>/dev/null || true

PUBLIC_IP=$(curl -fsSL --max-time 3 https://api.ipify.org 2>/dev/null || echo "127.0.0.1")

echo "=== [6/7] Configuring Caddy, systemd, and Cloudflare Tunnel ==="
systemctl enable --now postgresql
cat > /etc/caddy/Caddyfile <<'EOF'
:80 {
	redir /_deploy /_deploy/ 308
	handle_path /_deploy/* {
		reverse_proxy 127.0.0.1:9090
	}
	handle {
		reverse_proxy 127.0.0.1:9090
	}
}
EOF
systemctl enable --now caddy
systemctl reload caddy || systemctl restart caddy

cat > /etc/systemd/system/nanovercel.service <<EOF
[Unit]
Description=NanoVercel EC2 DevOps Host Engine
After=network.target postgresql.service

[Service]
Type=simple
Environment=NANOVERCEL_ADDR=127.0.0.1:9090
Environment=NANOVERCEL_PUBLIC_IP=${PUBLIC_IP}
Environment=NANOVERCEL_PASSWORD=${ADMIN_PW}
Environment=NANOVERCEL_WEB_DIR=/var/lib/nanovercel/web
ExecStart=/usr/local/bin/nanovercel
Restart=always
RestartSec=3

[Install]
WantedBy=multi-user.target
EOF

cat > /etc/systemd/system/cloudflared-tunnel.service <<'EOF'
[Unit]
Description=NanoVercel Cloudflare Tunnel
After=network-online.target caddy.service
Wants=network-online.target

[Service]
Type=simple
ExecStart=/usr/bin/cloudflared tunnel --no-autoupdate --url http://127.0.0.1:80
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
systemctl enable --now nanovercel cloudflared-tunnel

echo "=== [7/7] Waiting for Cloudflare HTTPS URL ==="
TUNNEL_URL=""
for _ in $(seq 1 20); do
  TUNNEL_URL=$(journalctl -u cloudflared-tunnel -n 80 --no-pager | grep -oE 'https://[a-zA-Z0-9-]+\.trycloudflare\.com' | tail -n 1 || true)
  [ -n "$TUNNEL_URL" ] && break
  sleep 1
done

echo ""
echo "============================================================"
echo " NanoVercel DevOps Host Engine Installed!"
echo "------------------------------------------------------------"
echo " Local / IP Dashboard : http://${PUBLIC_IP}/_deploy/"
if [ -n "$TUNNEL_URL" ]; then
  echo " Public HTTPS Tunnel  : ${TUNNEL_URL}/_deploy/"
fi
echo " Control Plane Pass   : ${ADMIN_PW}"
echo "============================================================"
