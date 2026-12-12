#!/usr/bin/env bash
set -euo pipefail

REPO_DIR="${NANOVERCEL_REPO_DIR:-/opt/nanovercel}"
REPO_URL="${NANOVERCEL_REPO_URL:-https://github.com/SUNNYKUMAR1232/nanovercel-devops.git}"
WEB_DIR="${NANOVERCEL_WEB_DIR:-/var/lib/nanovercel/web}"
BIN_PATH="${NANOVERCEL_BIN_PATH:-/usr/local/bin/nanovercel}"
TARGET_COMMIT="${1:-}"

if [ ! -d "$REPO_DIR/.git" ]; then
  mkdir -p "$(dirname "$REPO_DIR")"
  git clone "$REPO_URL" "$REPO_DIR"
fi

cd "$REPO_DIR"
git fetch origin main

if [ -n "$TARGET_COMMIT" ]; then
  git checkout "$TARGET_COMMIT"
else
  git checkout main
  git pull origin main
fi

cd "$REPO_DIR/frontend"
npm ci --include=dev --no-audit --no-fund
npm run build:compact

cd "$REPO_DIR/backend"
go build -trimpath -ldflags="-s -w" -o "$REPO_DIR/nanovercel" .

sudo cp "$REPO_DIR/nanovercel" "$BIN_PATH.tmp"
sudo mv -f "$BIN_PATH.tmp" "$BIN_PATH"
sudo rm -rf "$WEB_DIR"
sudo cp -r "$REPO_DIR/frontend/dist" "$WEB_DIR"
sudo systemctl restart nanovercel
