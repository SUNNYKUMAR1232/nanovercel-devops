package main

import (
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"log"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
)

//go:embed install.sh
var installScript []byte

//go:embed machine-agent-install.sh
var machineAgentInstallScript []byte

//go:embed machine-agent-worker.py
var machineAgentWorkerScript []byte

var (
	stateFile     = envOr("NANOVERCEL_STATE", "/var/lib/nanovercel/state.json")
	caddyFile     = envOr("NANOVERCEL_CADDYFILE", "/etc/caddy/Caddyfile")
	adminUsername = envOr("NANOVERCEL_USERNAME", "admin")
	adminPassword = os.Getenv("NANOVERCEL_PASSWORD")
	sessionSecret = envOr("NANOVERCEL_SECRET", randomHex(24))
	listenAddr    = envOr("NANOVERCEL_ADDR", "127.0.0.1:9090")
	publicIP      = envOr("NANOVERCEL_PUBLIC_IP", "3.107.163.227")

	nonIDCharsRe           = regexp.MustCompile(`[^a-z0-9-]+`)
	controlPlaneDeployIDRe = regexp.MustCompile(`^[0-9a-f]{16}$`)

	mu       sync.RWMutex
	appState State
)

func sanitizeProjectID(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = nonIDCharsRe.ReplaceAllString(s, "-")
	return strings.Trim(s, "-")
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func main() {
	loadState()
	startStateBackupScheduler()
	startProjectBackupScheduler()
	if os.Getenv("GOCACHE") == "" {
		_ = os.Setenv("GOCACHE", "/tmp/go-build")
	}
	if os.Getenv("GOPATH") == "" {
		_ = os.Setenv("GOPATH", "/tmp/go")
	}
	if os.Getenv("HOME") == "" {
		_ = os.Setenv("HOME", "/root")
	}
	startWatchdog()
	startGitHubBranchPoller()

	mux := newRouter()
	log.Printf("NanoVercel DevOps Engine listening on %s", listenAddr)
	log.Fatal(http.ListenAndServe(listenAddr, withSecurityMiddleware(withGzip(withDemoAccess(mux)))))
}
