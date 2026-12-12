#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

echo "==> Checking prerequisites..."
command -v go >/dev/null 2>&1 || { echo "Error: Go is not installed. Please install Go 1.24+."; exit 1; }
command -v node >/dev/null 2>&1 || { echo "Error: Node.js is not installed. Please install Node.js 18+."; exit 1; }
command -v npm >/dev/null 2>&1 || { echo "Error: npm is not installed."; exit 1; }

echo "==> Building React + Ant Design frontend..."
cd "$ROOT_DIR/frontend"
if [ -f package-lock.json ]; then
  npm ci
else
  npm install
fi
npm run build:compact

echo "==> Building Go backend..."
cd "$ROOT_DIR/backend"
go mod tidy || true
go build -trimpath -ldflags="-s -w" -o "$ROOT_DIR/nanovercel" .

echo ""
echo "Setup complete!"
echo "Run NanoVercel: $ROOT_DIR/nanovercel"
