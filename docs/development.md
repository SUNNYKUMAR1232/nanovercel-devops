[NanoVercel](../README.md) / [Documentation](README.md)

# Develop locally

Start with the [local build](quickstart.md) so the Go server can find the dashboard assets. Keep the local state and password variables set in your backend shell.

## Run with hot reload

In Bash, from the repository root, start Go on the port used by the [Vite proxy](../frontend/vite.config.ts). A temporary executable produced by `go run` needs an explicit web directory.

```bash
export NANOVERCEL_WEB_DIR="$PWD/frontend/dist"
export NANOVERCEL_ADDR=127.0.0.1:8080
cd backend
go run .
```

In a second terminal, run the following from the repository root and open the URL Vite prints.

```bash
cd frontend
npm run dev
```

## Run checks

Run each command group from the repository root. The Gemini package has its own dependency lockfile.

```bash
(cd frontend && npm test && npm run build)
(cd backend && go test ./...)
(cd backend/gemini && npm ci && npm test)
```

## Build for distribution

The setup scripts use `npm run build:compact` and a stripped Go binary. Compact builds can store JavaScript and CSS assets only as gzip files. The [Go asset handler](../backend/frontend_assets.go) serves the original URLs. Keep the matching server and frontend together. For a regular static build or Vite preview, use `npm run build`.

For a Linux amd64 server binary, run the following in Bash. Package the dashboard assets separately.

```bash
cd backend
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o ../nanovercel-linux .
```
