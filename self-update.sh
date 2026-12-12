#!/usr/bin/env bash
set -euo pipefail

REPO_DIR="${NANOVERCEL_REPO_DIR:-/opt/nanovercel}"
WEB_DIR="${NANOVERCEL_WEB_DIR:-/var/lib/nanovercel/web-5e50b88}"
BIN_PATH="${NANOVERCEL_BIN_PATH:-/usr/local/bin/nanovercel}"
TARGET_COMMIT="${1:-}"

cd "$REPO_DIR"
git fetch origin main

if [ -n "$TARGET_COMMIT" ]; then
  git checkout "$TARGET_COMMIT"
else
  git checkout main
  git pull origin main
fi

cd "$REPO_DIR/frontend"
npm run build:compact

cd "$REPO_DIR/backend"
go build -trimpath -ldflags="-s -w" -o "$REPO_DIR/nanovercel" .

sudo cp "$REPO_DIR/nanovercel" "$BIN_PATH.tmp"
sudo mv -f "$BIN_PATH.tmp" "$BIN_PATH"
sudo rm -rf "$WEB_DIR"
sudo cp -r "$REPO_DIR/frontend/dist" "$WEB_DIR"
sudo systemctl restart nanovercel
