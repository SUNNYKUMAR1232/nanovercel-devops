$ErrorActionPreference = "Stop"

$RootDir = Split-Path -Parent $MyInvocation.MyCommand.Path

Write-Host "==> Checking prerequisites..."
if (-not (Get-Command go -ErrorAction SilentlyContinue)) {
    Write-Error "Go is not installed. Please install Go 1.24+."
}
if (-not (Get-Command node -ErrorAction SilentlyContinue)) {
    Write-Error "Node.js is not installed. Please install Node.js 18+."
}

Write-Host "==> Building React + Ant Design frontend..."
Push-Location "$RootDir\frontend"
if (Test-Path "package-lock.json") {
    & npm.cmd ci
} else {
    & npm.cmd install
}
& npm.cmd run build:compact
if ($LASTEXITCODE -ne 0) { throw "Frontend build failed" }
Pop-Location

Write-Host "==> Building Go backend..."
Push-Location "$RootDir\backend"
& go build -trimpath -ldflags="-s -w" -o "$RootDir\nanovercel.exe" .
if ($LASTEXITCODE -ne 0) { throw "Backend build failed" }
Pop-Location

Write-Host ""
Write-Host "Setup complete!"
Write-Host "Run NanoVercel: $RootDir\nanovercel.exe"
