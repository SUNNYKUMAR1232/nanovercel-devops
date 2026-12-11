#!/usr/bin/env bash
set -euo pipefail

# Install nanovercel-agent as a systemd service on Linux.
# Usage:
#   NANOVERCEL_URL=https://yupy.run.place \
#   NANOVERCEL_MACHINE_ID=aws-edge \
#   NANOVERCEL_AGENT_TOKEN=... \
#   ./scripts/install-agent.sh

NANOVERCEL_URL="${NANOVERCEL_URL:?NANOVERCEL_URL is required}"
NANOVERCEL_MACHINE_ID="${NANOVERCEL_MACHINE_ID:?NANOVERCEL_MACHINE_ID is required}"
NANOVERCEL_AGENT_TOKEN="${NANOVERCEL_AGENT_TOKEN:?NANOVERCEL_AGENT_TOKEN is required}"

BIN_PATH="/usr/local/bin/nanovercel-agent"
ENV_FILE="/etc/nanovercel-agent.env"
SERVICE_FILE="/etc/systemd/system/nanovercel-agent.service"

echo "Building nanovercel-agent..."
(cd "$(dirname "$0")/../agent" && go build -o "$BIN_PATH" ./cmd/agent)
chmod 755 "$BIN_PATH"

cat > "$ENV_FILE" <<EOF
NANOVERCEL_URL=${NANOVERCEL_URL}
NANOVERCEL_MACHINE_ID=${NANOVERCEL_MACHINE_ID}
NANOVERCEL_AGENT_TOKEN=${NANOVERCEL_AGENT_TOKEN}
EOF
chmod 600 "$ENV_FILE"

cat > "$SERVICE_FILE" <<EOF
[Unit]
Description=NanoVercel Go Machine Agent
After=network-online.target docker.service
Wants=network-online.target

[Service]
Type=simple
EnvironmentFile=${ENV_FILE}
ExecStart=${BIN_PATH}
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
systemctl enable --now nanovercel-agent
systemctl status nanovercel-agent --no-pager
