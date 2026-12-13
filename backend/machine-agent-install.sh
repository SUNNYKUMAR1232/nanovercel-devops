#!/usr/bin/env bash
set -euo pipefail

if [[ "$(id -u)" -ne 0 ]]; then
  echo "Run this installer as root or with sudo." >&2
  exit 1
fi

INSTALL_DOCKER=false
MODE=""
NAME=""
TOKEN=""
SERVER=""

for arg in "$@"; do
  case "$arg" in
    --install-docker) INSTALL_DOCKER=true ;;
    --mode=*) MODE="${arg#*=}" ;;
    --name=*) NAME="${arg#*=}" ;;
    --token=*) TOKEN="${arg#*=}" ;;
    --server=*) SERVER="${arg#*=}" ;;
    *)
      echo "Unknown installer option: $arg" >&2
      exit 1
      ;;
  esac
done

case "$MODE" in
  local|cloud|oracle) ;;
  *)
    echo "Unsupported machine mode. Expected local, cloud, or oracle." >&2
    exit 1
    ;;
esac

if [[ -z "$NAME" || "${#NAME}" -gt 80 ]]; then
  echo "A machine name of 1 to 80 characters is required." >&2
  exit 1
fi

if [[ ! "$TOKEN" =~ ^nv_m_[[:xdigit:]]{24,48}$ ]]; then
  echo "Invalid machine token." >&2
  exit 1
fi

if [[ ! "$SERVER" =~ ^https://[A-Za-z0-9.-]+(:[0-9]{1,5})?$ ]]; then
  echo "A valid HTTPS control-plane URL is required." >&2
  exit 1
fi

if [[ "$(uname -s)" != "Linux" ]] || ! command -v systemctl >/dev/null 2>&1; then
  echo "This machine agent requires Linux with systemd." >&2
  exit 1
fi

if ! systemctl is-system-running >/dev/null 2>&1 && [[ "$(ps -p 1 -o comm= 2>/dev/null || true)" != "systemd" ]]; then
  echo "systemd must be running as PID 1 to install the machine agent." >&2
  exit 1
fi

if ! command -v curl >/dev/null 2>&1; then
  echo "curl is required. Install curl and rerun this installer." >&2
  exit 1
fi

if ! command -v python3 >/dev/null 2>&1; then
  apt-get update -qq
  apt-get install -y -qq python3
fi

# Finish the download before replacing any existing agent configuration.
worker_tmp="$(mktemp)"
trap 'rm -f "$worker_tmp"' EXIT
for n in 1 2 3 4 5; do
  if curl -4fsSL --proto '=https' --tlsv1.2 --connect-timeout 8 --max-time 30 "${SERVER}/machine-agent-worker.py" -o "$worker_tmp"; then
    break
  fi
  [ "$n" -lt 5 ] || exit 1
  sleep 2
done
python3 -c 'import sys; compile(open(sys.argv[1], "rb").read(), sys.argv[1], "exec")' "$worker_tmp"

if ! getent group nanovercel-agent >/dev/null 2>&1; then
  groupadd --system nanovercel-agent
fi

if ! getent passwd nanovercel-agent >/dev/null 2>&1; then
  useradd --system --gid nanovercel-agent --create-home --home-dir /home/nanovercel-agent --shell /usr/sbin/nologin nanovercel-agent
fi

# Repair accounts created by older installers without a home for npm's cache.
if [[ "$(getent passwd nanovercel-agent | cut -d: -f6)" == /home/nanovercel-agent && ! -e /home/nanovercel-agent ]]; then
  install -d -o nanovercel-agent -g nanovercel-agent -m 750 /home/nanovercel-agent
fi

# Project units need to traverse this directory to reach apps/<id>/start.sh.
# Keep the machine credentials root-only, including during an upgrade.
if [[ -f /etc/nanovercel/machine-agent.env ]]; then
  chmod 600 /etc/nanovercel/machine-agent.env
fi
install -d -o root -g nanovercel-agent -m 710 /etc/nanovercel
install -d -o nanovercel-agent -g nanovercel-agent -m 755 /var/lib/nanovercel/apps
config_tmp="$(mktemp /etc/nanovercel/machine-agent.XXXXXX)"
printf 'NANOVERCEL_AGENT_TOKEN=%s\nNANOVERCEL_AGENT_SERVER=%s\n' "$TOKEN" "$SERVER" > "$config_tmp"
chown root:root "$config_tmp"
chmod 600 "$config_tmp"
mv -f "$config_tmp" /etc/nanovercel/machine-agent.env

install -o root -g root -m 755 "$worker_tmp" /usr/local/bin/nanovercel-machine-agent.py

cat > /etc/systemd/system/nanovercel-machine-agent.service <<'UNIT'
[Unit]
Description=NanoVercel Machine Deployment Agent
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=root
EnvironmentFile=/etc/nanovercel/machine-agent.env
ExecStart=/usr/bin/python3 /usr/local/bin/nanovercel-machine-agent.py
Restart=always
RestartSec=10

[Install]
WantedBy=multi-user.target
UNIT
chown root:root /etc/systemd/system/nanovercel-machine-agent.service
chmod 644 /etc/systemd/system/nanovercel-machine-agent.service

if [[ "$INSTALL_DOCKER" == true ]]; then
  if ! command -v docker >/dev/null 2>&1; then
    apt-get update -qq
    apt-get install -y docker.io
  fi
  systemctl enable --now docker
  docker info >/dev/null
fi

if ! command -v caddy >/dev/null 2>&1; then
  if command -v apt-get >/dev/null 2>&1; then
    apt-get update -qq && apt-get install -y -qq debian-keyring debian-archive-keyring apt-transport-https curl >/dev/null 2>&1 || true
    curl -1sLf 'https://dl.cloudsmith.io/public/caddy/stable/gpg.key' | gpg --dearmor -o /usr/share/keyrings/caddy-stable-archive-keyring.gpg 2>/dev/null || true
    curl -1sLf 'https://dl.cloudsmith.io/public/caddy/stable/debian.deb.txt' | tee /etc/apt/sources.list.d/caddy-stable.list >/dev/null 2>&1 || true
    apt-get update -qq && apt-get install -y -qq caddy >/dev/null 2>&1 || true
  fi
fi
mkdir -p /etc/caddy
systemctl enable --now caddy >/dev/null 2>&1 || true

systemctl daemon-reload
systemctl enable nanovercel-machine-agent.service
systemctl restart nanovercel-machine-agent.service

if command -v ufw >/dev/null 2>&1 && ufw status 2>/dev/null | grep -q "Status: active"; then
  ufw allow 80/tcp
  ufw allow 443/tcp
fi

echo "NanoVercel deployment agent installed for ${NAME} (${MODE})."
echo "Allow inbound TCP ports 80 and 443 in this machine's cloud firewall/security group for direct domain hosting."
