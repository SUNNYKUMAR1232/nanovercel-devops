#!/usr/bin/env bash
set -euo pipefail

if [[ "$(id -u)" -ne 0 ]]; then
  echo "Run this installer as root or with sudo." >&2
  exit 1
fi

MODE=""
NAME=""
TOKEN=""
SERVER=""

for arg in "$@"; do
  case "$arg" in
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

if ! getent group nanovercel-agent >/dev/null 2>&1; then
  groupadd --system nanovercel-agent
fi

if ! getent passwd nanovercel-agent >/dev/null 2>&1; then
  useradd --system --gid nanovercel-agent --no-create-home --shell /usr/sbin/nologin nanovercel-agent
fi

install -d -o root -g root -m 700 /etc/nanovercel
config_tmp="$(mktemp /etc/nanovercel/machine-agent.XXXXXX)"
printf 'NANOVERCEL_AGENT_TOKEN=%s\nNANOVERCEL_AGENT_SERVER=%s\n' "$TOKEN" "$SERVER" > "$config_tmp"
chown root:root "$config_tmp"
chmod 600 "$config_tmp"
mv -f "$config_tmp" /etc/nanovercel/machine-agent.env

cat > /usr/local/bin/nanovercel-machine-agent <<'AGENT'
#!/usr/bin/env bash
set -u

while true; do
  public_ip="$(curl -4fsS --connect-timeout 3 --max-time 5 https://api.ipify.org 2>/dev/null || true)"
  if [[ ! "$public_ip" =~ ^[0-9]{1,3}(\.[0-9]{1,3}){3}$ ]]; then
    public_ip=""
  fi

  if [[ -n "$public_ip" ]]; then
    payload="$(printf '{"token":"%s","publicIp":"%s"}' "$NANOVERCEL_AGENT_TOKEN" "$public_ip")"
  else
    payload="$(printf '{"token":"%s"}' "$NANOVERCEL_AGENT_TOKEN")"
  fi

  if ! printf '%s' "$payload" | curl -4fsS --tlsv1.2 --tls-max 1.2 --connect-timeout 5 --max-time 10 \
    -H 'Content-Type: application/json' \
    --data-binary @- \
    "${NANOVERCEL_AGENT_SERVER}/api/machines/heartbeat" >/dev/null; then
    echo "Machine heartbeat failed; retrying in 60 seconds." >&2
  fi
  sleep 60
done
AGENT
chown root:root /usr/local/bin/nanovercel-machine-agent
chmod 755 /usr/local/bin/nanovercel-machine-agent

cat > /etc/systemd/system/nanovercel-machine-agent.service <<'UNIT'
[Unit]
Description=NanoVercel Machine Heartbeat Agent
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=nanovercel-agent
Group=nanovercel-agent
EnvironmentFile=/etc/nanovercel/machine-agent.env
ExecStart=/usr/local/bin/nanovercel-machine-agent
Restart=always
RestartSec=10
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true

[Install]
WantedBy=multi-user.target
UNIT
chown root:root /etc/systemd/system/nanovercel-machine-agent.service
chmod 644 /etc/systemd/system/nanovercel-machine-agent.service

systemctl daemon-reload
systemctl enable nanovercel-machine-agent.service
systemctl restart nanovercel-machine-agent.service

echo "NanoVercel machine agent installed for ${NAME} (${MODE})."
echo "It reports online status only; it does not run deployments."
