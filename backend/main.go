package main

import (
	"bufio"
	"compress/gzip"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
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

func controlPlaneDeploymentLogPath(deploymentID string) (string, bool) {
	if !controlPlaneDeployIDRe.MatchString(deploymentID) {
		return "", false
	}
	logDir := envOr("NANOVERCEL_DEPLOY_LOG_DIR", filepath.Join(filepath.Dir(stateFile), "deployment-logs"))
	return filepath.Join(logDir, "control-plane-"+deploymentID+".log"), true
}

func openControlPlaneDeploymentLog(deploymentID string) (*os.File, error) {
	path, ok := controlPlaneDeploymentLogPath(deploymentID)
	if !ok {
		return nil, fmt.Errorf("invalid control-plane deployment ID")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create deployment log directory: %w", err)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open deployment log: %w", err)
	}
	return file, nil
}

func visibleDeployment(claims SessionClaims, id string) *DeploymentRecord {
	mu.RLock()
	defer mu.RUnlock()
	for _, dep := range appState.Deployments {
		if dep.ID != id {
			continue
		}
		if dep.ProjectID == "__control_plane__" {
			if canManagePanelHistory(claims) {
				return &dep
			}
			return nil
		}
		for _, project := range appState.Projects {
			if project.ID == dep.ProjectID && tenantOwnsProject(claims, project) {
				return &dep
			}
		}
		return nil
	}
	return nil
}

func deploymentRecordLog(record DeploymentRecord) (string, error) {
	if record.ProjectID != "__control_plane__" {
		return record.Log, nil
	}
	path, ok := controlPlaneDeploymentLogPath(record.ID)
	if !ok {
		return record.Log, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return record.Log, nil
		}
		return "", err
	}
	fileLog := strings.TrimLeft(string(data), "\n")
	storedLog := strings.TrimRight(record.Log, "\n")
	if storedLog == "" {
		return fileLog, nil
	}
	if fileLog == "" {
		return storedLog, nil
	}
	return storedLog + "\n" + fileLog, nil
}

func resolveWebDir() (string, error) {
	dir := strings.TrimSpace(os.Getenv("NANOVERCEL_WEB_DIR"))
	if dir == "" {
		executable, err := os.Executable()
		if err != nil {
			return "", fmt.Errorf("resolve executable path: %w", err)
		}
		dir = filepath.Join(filepath.Dir(executable), "frontend", "dist")
	}

	absDir, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("resolve frontend directory: %w", err)
	}
	return absDir, nil
}

func loadState() {
	mu.Lock()
	defer mu.Unlock()
	data, err := os.ReadFile(stateFile)
	if err != nil && !os.IsNotExist(err) {
		log.Fatal("Cannot read control plane state")
	}
	if vaultErr := initializeVault(stateFile, data); vaultErr != nil {
		log.Fatal("Cannot initialize secret vault: ", vaultErr)
	}
	if err != nil {
		if err := os.MkdirAll(filepath.Dir(stateFile), 0o700); err != nil {
			log.Fatal("Cannot create state directory")
		}
		appState = State{Projects: []Project{}, Deployments: []DeploymentRecord{}, Incidents: []IncidentRecord{}, Security: defaultSecurityConfig(), DNSAuto: defaultDNSAutoConfig()}
		if err := saveStateLocked(); err != nil {
			log.Fatal("Cannot create initial state")
		}
		return
	}
	if err := json.Unmarshal(data, &appState); err != nil {
		log.Fatal("Cannot decode state. Check state integrity and restore the original vault key")
	}
	if appState.Incidents == nil {
		appState.Incidents = []IncidentRecord{}
	}
	if appState.Security.RequestsPerMin == 0 {
		appState.Security = defaultSecurityConfig()
	} else {
		normalizeSecurityConfig(&appState.Security)
	}
	if appState.DNSAuto.Provider == "" {
		appState.DNSAuto = defaultDNSAutoConfig()
	} else {
		normalizeDNSAutoConfig(&appState.DNSAuto)
	}
	if appState.GroqAI.Model == "" {
		appState.GroqAI = defaultGroqAIConfig()
	} else {
		normalizeGroqAIConfig(&appState.GroqAI)
	}
	normalizeGitHubConfig(&appState.GitHub)
	ensureDefaultTenantLocked()
	changed := false
	for _, project := range appState.Projects {
		if len(project.EnvVars) > 0 && len(project.EncryptedEnvVars) == 0 {
			changed = true
			break
		}
	}
	for i := range appState.Projects {
		if strings.TrimSpace(appState.Projects[i].Role) == "" {
			appState.Projects[i].Role = defaultRoleForStack(appState.Projects[i].Stack)
			changed = true
		}
		if appState.Projects[i].PublishDir == "" && isStaticStack(appState.Projects[i].Stack) {
			appState.Projects[i].PublishDir = defaultPublishDirForStack(appState.Projects[i].Stack)
			changed = true
		}
	}
	for i := range appState.Deployments {
		switch appState.Deployments[i].Status {
		case "ready":
			if appState.Deployments[i].Stage == "" {
				appState.Deployments[i].Stage = "done"
				changed = true
			}
		case "failed":
			if appState.Deployments[i].Stage == "" {
				appState.Deployments[i].Stage = "failed"
				changed = true
			}
		case "building":
			appState.Deployments[i].Status = "failed"
			appState.Deployments[i].Stage = "failed"
			if appState.Deployments[i].FinishedAt == "" {
				appState.Deployments[i].FinishedAt = time.Now().UTC().Format(time.RFC3339)
			}
			changed = true
		}
	}
	if changed {
		if err := saveStateLocked(); err != nil {
			log.Fatal("Cannot persist upgraded state")
		}
	}
}

func saveStateLocked() error {
	data, err := json.MarshalIndent(appState, "", "  ")
	if err != nil {
		return err
	}
	tmp := stateFile + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, stateFile); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func signSession(user string) string {
	exp := time.Now().Add(7 * 24 * time.Hour).Unix()
	payload := fmt.Sprintf("%s:%d", user, exp)
	mac := hmac.New(sha256.New, []byte(sessionSecret))
	mac.Write([]byte(payload))
	return payload + ":" + hex.EncodeToString(mac.Sum(nil))
}

func verifySession(cookieVal string) bool {
	parts := strings.Split(cookieVal, ":")
	if len(parts) != 3 {
		return false
	}
	payload := parts[0] + ":" + parts[1]
	exp, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return false
	}
	mac := hmac.New(sha256.New, []byte(sessionSecret))
	mac.Write([]byte(payload))
	expected := hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(parts[2]), []byte(expected))
}

func requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := getRequestClaims(r); !ok {
			writeJSON(w, 401, map[string]string{"error": "Sign in required"})
			return
		}
		next(w, r)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func defaultRoleForStack(stack string) string {
	switch stack {
	case "frontend-static", "static":
		return "frontend"
	case "python", "go":
		return "backend"
	default:
		return "fullstack"
	}
}

func normalizeRole(role, stack string) (string, error) {
	r := strings.ToLower(strings.TrimSpace(role))
	if r == "" {
		return defaultRoleForStack(stack), nil
	}
	switch r {
	case "fullstack", "frontend", "backend":
		return r, nil
	default:
		return "", fmt.Errorf("role must be fullstack, frontend, or backend")
	}
}

func defaultPublishDirForStack(stack string) string {
	switch stack {
	case "frontend-static":
		return "dist"
	case "static":
		return "."
	default:
		return ""
	}
}

func validateProjectPort(stack string, port int) error {
	if isStaticStack(stack) {
		if port != 0 && (port < 1024 || port > 65535) {
			return fmt.Errorf("Port must be 0 or between 1024 and 65535 for static projects")
		}
		return nil
	}
	if port < 1024 || port > 65535 {
		return fmt.Errorf("Port must be between 1024 and 65535")
	}
	return nil
}

func npmInstallCommand() string {
	return "if [ -f package-lock.json ]; then npm ci --include=dev --no-audit --no-fund; else npm install --include=dev --no-audit --no-fund; fi"
}

func normalizeDefaultNpmBuildCommand(buildCmd string) string {
	const defaultInstall = "npm install --no-audit --no-fund"
	buildCmd = strings.TrimSpace(buildCmd)
	if buildCmd != defaultInstall && !strings.HasPrefix(buildCmd, defaultInstall+" &&") {
		return buildCmd
	}
	return npmInstallCommand() + strings.TrimPrefix(buildCmd, defaultInstall)
}

func stackDefaults(stack string, port int) (string, string) {
	if containerStack(stack) {
		return "", ""
	}
	npmInstall := npmInstallCommand()
	switch stack {
	case "frontend-static":
		return npmInstall + " && npm run build && rm -rf node_modules",
			""
	case "nextjs-standalone":
		return npmInstall + " && npx prisma generate && npx prisma db push && npm run build && cp -r .next/static .next/standalone/.next/static && (test -d public && cp -r public .next/standalone/public || true) && rm -rf node_modules .next/cache",
			fmt.Sprintf("HOSTNAME=127.0.0.1 PORT=%d node .next/standalone/server.js", port)
	case "python":
		return "python3 -m venv .venv && .venv/bin/pip install -r requirements.txt",
			fmt.Sprintf(".venv/bin/uvicorn main:app --host 127.0.0.1 --port %d", port)
	case "go":
		return "go build -ldflags='-s -w' -o app .",
			"./app"
	case "static":
		return "", ""
	case "node":
		return npmInstall + " && npm run build && npm prune --omit=dev",
			"npm run start"
	default:
		return npmInstall + " && npm run build && npm prune --omit=dev",
			"npm run start"
	}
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

	mux := http.NewServeMux()
	registerAnalytics(mux)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
	mux.HandleFunc("GET /api/machines/docker", requireAuth(handleDocker))
	mux.HandleFunc("POST /api/machines/docker", requireAuth(handleDocker))
	mux.HandleFunc("POST /api/machines/docker/poll", pollDocker)

	webDir, err := resolveWebDir()
	if err != nil {
		log.Fatalf("resolve frontend assets: %v", err)
	}
	indexPath := filepath.Join(webDir, "index.html")
	indexInfo, err := os.Stat(indexPath)
	if err != nil {
		log.Fatalf("frontend index missing at %q: %v", indexPath, err)
	}
	if indexInfo.IsDir() {
		log.Fatalf("frontend index path is a directory: %q", indexPath)
	}
	distServer := http.FileServer(http.Dir(webDir))

	mux.Handle("/assets/", frontendAssets(http.Dir(webDir)))

	mux.HandleFunc("/favicon.svg", func(w http.ResponseWriter, r *http.Request) {
		distServer.ServeHTTP(w, r)
	})

	mux.HandleFunc("/install.sh", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
		_, _ = w.Write(installScript)
	})

	mux.HandleFunc("/machine-agent.sh", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = io.WriteString(w, strings.ReplaceAll(string(machineAgentInstallScript), "\r\n", "\n"))
	})

	mux.HandleFunc("/machine-agent-worker.py", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "text/x-python; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(machineAgentWorkerScript)
	})

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		b, err := os.ReadFile(indexPath)
		if err != nil {
			log.Printf("read frontend index %q: %v", indexPath, err)
			http.Error(w, "UI missing", 500)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache, must-revalidate")
		_, _ = w.Write(b)
	})

	mux.HandleFunc("/api/auth/login", handlePasswordLogin)
	registrationEnabled := os.Getenv("NANOVERCEL_ALLOW_REGISTRATION") == "true"
	if registrationEnabled {
		mux.HandleFunc("/api/auth/register", handleRegister)
	}
	if os.Getenv("NANOVERCEL_ALLOW_GOOGLE") == "true" {
		mux.HandleFunc("/api/auth/google", handleGoogleOAuthStart)
		mux.HandleFunc("/api/auth/google/callback", handleGoogleOAuthCallback)
	}
	mux.HandleFunc("/api/tenants/members", requireAuth(handleTenantMembers))
	mux.HandleFunc("/api/machines", requireAuth(handleMachines))
	mux.HandleFunc("GET /api/machines/services", requireAuth(handleMachineServices))
	mux.HandleFunc("/api/machines/settings", handleMachineSettings)
	mux.HandleFunc("/api/machines/heartbeat", handleMachineHeartbeat)
	mux.HandleFunc("POST /api/machines/terminal", handleAgentTerminal)
	mux.HandleFunc("/api/machines/config", handleMachineConfig)
	mux.HandleFunc("/api/machines/jobs/claim", handleMachineJobClaim)
	mux.HandleFunc("/api/machines/jobs/inspect", handleWorkerInspection)
	mux.HandleFunc("/api/projects/inspect", requireAuth(handleRepositoryPreview))
	mux.HandleFunc("/api/machines/jobs/report", handleMachineJobReport)
	mux.HandleFunc("/api/admin/users", requireSuperAdmin(handleAdminUsers))
	mux.HandleFunc("/api/account/marketing", requireAuth(handleMarketing))
	mux.HandleFunc("/api/admin/matrix", requireAuth(handleAdminMatrix))
	mux.HandleFunc("/api/admin/secrets", requireSuperAdmin(handleAdminSecretCatalog))
	mux.HandleFunc("/api/admin/secrets/unlock", requireSuperAdmin(handleAdminSecretsUnlock))
	mux.HandleFunc("/api/admin/secrets/integration", requireSuperAdmin(handleAdminIntegrationSecret))
	mux.HandleFunc("/api/admin/secrets/machine/rotate", requireSuperAdmin(handleAdminMachineSecretRotate))
	mux.HandleFunc("/api/admin/demo-account", requireSuperAdmin(handleAdminDemoAccount))
	mux.HandleFunc("/api/demo/overview", requireDemoAuth(handleDemoOverview))
	mux.HandleFunc("/api/demo/projects", requireDemoAuth(handleDemoProjects))
	mux.HandleFunc("/api/demo/chat", requireDemoAuth(handleDemoChat))

	mux.HandleFunc("/api/auth/logout", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(405)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "nv_session", Value: "", Path: "/", MaxAge: -1})
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("/api/auth/github", handleGitHubOAuthStart)
	mux.HandleFunc("/api/auth/github/callback", handleGitHubOAuthCallback)

	mux.HandleFunc("/api/auth/me", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		claims, authed := getRequestClaims(r)
		var wsName string
		if authed {
			mu.RLock()
			for _, t := range appState.Tenants {
				if t.ID == claims.TenantID {
					wsName = t.Name
					break
				}
			}
			mu.RUnlock()
		}
		response := map[string]any{
			"authenticated":       authed,
			"githubEnabled":       githubLoginEnabled(),
			"registrationEnabled": registrationEnabled,
			"user":                claims,
			"workspaceName":       wsName,
		}
		if authed && claims.Role != "demo" {
			response["publicIp"] = publicIP
		}
		writeJSON(w, 200, response)
	})

	mux.HandleFunc("/api/monitoring/beszel/overview", requireAuth(handleBeszelOverview))
	mux.HandleFunc("/api/monitoring/beszel/history", requireAuth(handleBeszelHistory))
	mux.HandleFunc("/api/monitoring/alerts", requireAuth(handleMonitoringAlerts))
	mux.HandleFunc("/api/metrics", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		claims, _ := getRequestClaims(r)
		m := getSystemMetrics()
		tunnel := getCachedTunnelStatus()
		mu.RLock()
		projsSnapshot := make([]Project, 0, len(appState.Projects))
		for _, p := range appState.Projects {
			if tenantOwnsProject(claims, p) {
				projsSnapshot = append(projsSnapshot, p)
			}
		}
		rawDeps := visibleHistory(claims, projsSnapshot, appState.Deployments)
		repairs := make(map[string]*routingRepair)
		for _, p := range projsSnapshot {
			if claims.Role == "owner" && p.TenantID == claims.TenantID && needsRoutingRepair(p) {
				repairs[p.ID] = routingRepairLocked(p, time.Now().UTC())
			}
		}
		incs := append([]IncidentRecord(nil), appState.Incidents...)
		mainDomain, mainDomainSSL := getTenantMainDomainLocked(claims.TenantID)
		dnsAutoSnap := appState.DNSAuto
		groqSnap := appState.GroqAI
		ghSnap := GitHubConfig{TokenSet: len(appState.GitHubLinks[githubKey(claims)].Encrypted) > 0}
		mu.RUnlock()

		healthSnaps := checkAllProjectsHealth(projsSnapshot)

		type ProjectStatus struct {
			RoutingRepair *routingRepair `json:"routingRepair,omitempty"`
			Project
			ServiceState  string `json:"serviceState"`
			HTTPCode      int    `json:"httpCode"`
			LatencyMs     int64  `json:"latencyMs"`
			PublicURL     string `json:"publicUrl"`
			PathURL       string `json:"pathUrl"`
			EffectiveHost string `json:"effectiveHost"`
			IsPrimary     bool   `json:"isPrimary"`
		}
		list := make([]ProjectStatus, 0, len(projsSnapshot))
		baseTunnel := strings.TrimRight(tunnel.PublicURL, "/")
		for idx, p := range projsSnapshot {
			h := healthSnaps[idx]
			isPrimary := idx == 0
			pathUrl := ""
			if isValidDomain(mainDomain) {
				scheme := "http"
				if mainDomainSSL {
					scheme = "https"
				}
				pathUrl = fmt.Sprintf("%s://%s/app/%s/", scheme, mainDomain, p.ID)
			} else if baseTunnel != "" {
				pathUrl = fmt.Sprintf("%s/app/%s/", baseTunnel, p.ID)
			}
			pubUrl := pathUrl
			host, useSSL := effectiveProjectHost(p, mainDomain, mainDomainSSL)
			if isValidDomain(host) {
				pubUrl = projectOrigin(p, host, useSSL)
			} else if isPrimary && baseTunnel != "" {
				pubUrl = baseTunnel + "/"
			} else if pubUrl == "" {
				pubUrl = fmt.Sprintf("http://%s/app/%s/", publicIP, p.ID)
			}
			if projectPlacementMachineID(p) != "" {
				if !isValidDomain(host) {
					mu.RLock()
					machineIP := ""
					for _, machine := range appState.Machines {
						if machine.ID == projectPlacementMachineID(p) && machine.TenantID == p.TenantID {
							machineIP = machine.PublicIP
							break
						}
					}
					mu.RUnlock()
					if validMachinePublicIP(machineIP) && p.Port > 0 {
						pubUrl = fmt.Sprintf("http://%s", net.JoinHostPort(machineIP, strconv.Itoa(p.Port)))
					} else {
						pubUrl = ""
					}
				}
				pathUrl = pubUrl
			}
			p = redactProjectForClaims(p, claims)
			list = append(list, ProjectStatus{
				RoutingRepair: repairs[p.ID],
				Project:       p,
				ServiceState:  h.state,
				HTTPCode:      h.httpCode,
				LatencyMs:     h.latencyMs,
				PublicURL:     pubUrl,
				PathURL:       pathUrl,
				EffectiveHost: host,
				IsPrimary:     isPrimary,
			})
		}

		// Strip bulky build logs from /api/metrics; clients fetch full log on demand via /api/deployments/log
		depsSummary := make([]DeploymentRecord, len(rawDeps))
		for i, d := range rawDeps {
			d.Log = ""
			depsSummary[i] = d
		}
		rootCheck, wildCheck := getCachedMainDomainDNS(mainDomain)

		writeJSON(w, 200, map[string]any{
			"metrics":            m,
			"history":            getHistory(),
			"projects":           list,
			"deployments":        depsSummary,
			"incidents":          incs,
			"postgres":           getCachedPostgresOverview(),
			"diskBreakdown":      getCachedDiskBreakdown(),
			"tunnel":             tunnel,
			"mainDomain":         mainDomain,
			"mainDomainSsl":      mainDomainSSL,
			"mainDomainRoot":     rootCheck,
			"mainDomainWildcard": wildCheck,
			"security":           getSecuritySnapshot(),
			"dnsAuto":            dnsAutoSnap,
			"groqAi":             groqSnap,
			"github":             ghSnap,
		})
	}))

	mux.HandleFunc("/api/projects", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
			var request struct {
				Project
				AutoAppOrigin bool `json:"autoAppOrigin"`
			}
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				writeJSON(w, 400, map[string]string{"error": "Invalid JSON"})
				return
			}
			p := request.Project
			p.Name = strings.TrimSpace(p.Name)
			p.RepoURL = strings.TrimSpace(p.RepoURL)
			if p.RepoURL == "" {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Repository URL is required"})
				return
			}
			p.Branch = strings.TrimSpace(p.Branch)
			p.Stack = strings.TrimSpace(p.Stack)
			p.MachineID = strings.TrimSpace(p.MachineID)
			if p.MachineID == "" && (os.Getenv("NANOVERCEL_REMOTE_ONLY") == "true" || containerStack(p.Stack)) {
				writeJSON(w, 400, map[string]string{"error": "Select a connected machine for this project"})
				return
			}
			if err := normalizeDeployment(&p); err != nil {
				writeJSON(w, 400, map[string]string{"error": err.Error()})
				return
			}
			p.ActiveMachineID = ""
			p.RootDir = strings.TrimSpace(p.RootDir)
			p.PublishDir = strings.TrimSpace(p.PublishDir)
			p.ApiBackendID = strings.TrimSpace(p.ApiBackendID)
			p.Host = sanitizeDomain(p.Host)
			p.HealthPath = strings.TrimSpace(p.HealthPath)
			if p.Host != "" && !isValidDomain(p.Host) {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid project domain"})
				return
			}
			if p.Name == "" {
				writeJSON(w, 400, map[string]string{"error": "Project name is required"})
				return
			}
			p.ID = newProjectID()
			role, err := normalizeRole(p.Role, p.Stack)
			if err != nil {
				writeJSON(w, 400, map[string]string{"error": err.Error()})
				return
			}
			p.Role = role
			if p.Branch == "" {
				p.Branch = "main"
			}
			if p.AppDir == "" {
				p.AppDir = "/home/ubuntu/apps/" + p.ID
			}
			if p.PublishDir == "" {
				p.PublishDir = defaultPublishDirForStack(p.Stack)
			}
			if _, err := resolveWorkDir(p); err != nil {
				writeJSON(w, 400, map[string]string{"error": "Invalid rootDir: " + err.Error()})
				return
			}
			if p.PublishDir != "" || isStaticStack(p.Stack) {
				if _, err := resolveServeDir(p); err != nil {
					writeJSON(w, 400, map[string]string{"error": "Invalid publishDir: " + err.Error()})
					return
				}
			}
			if p.ApiBackendID == p.ID {
				writeJSON(w, 400, map[string]string{"error": "apiBackendId cannot reference itself"})
				return
			}
			if p.ServiceName == "" {
				p.ServiceName = "nv-" + p.ID
			}
			if p.WebhookKey == "" {
				p.WebhookKey = randomHex(12)
			}
			if p.EnvVars == nil {
				p.EnvVars = map[string]string{}
			}
			if err := generateMissingSecrets(&p); err != nil {
				writeJSON(w, 400, map[string]string{"error": err.Error()})
				return
			}
			validatedEnvVars, err := applyProjectEnvironmentChanges(nil, p.EnvVars, nil, false)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			p.EnvVars = validatedEnvVars
			claims, _ := getRequestClaims(r)
			if p.AutoWebhook != nil && *p.AutoWebhook {
				_, token := githubConnection(claims)
				if _, _, ok := parseGitHubOwnerRepo(p.RepoURL); !ok || token == "" {
					writeJSON(w, 400, map[string]string{"error": "Connect GitHub and choose a GitHub repository, or disable automatic webhook setup."})
					return
				}
			}
			mu.Lock()
			if p.Port == 0 && (!isStaticStack(p.Stack) || strings.TrimSpace(p.MachineID) != "") {
				p.Port = nextAvailableProjectPort(appState.Projects, "")
				if p.Port == 0 {
					mu.Unlock()
					writeJSON(w, http.StatusInsufficientStorage, map[string]string{"error": "No available project ports"})
					return
				}
			}
			if err := validateProjectPort(p.Stack, p.Port); err != nil {
				mu.Unlock()
				writeJSON(w, 400, map[string]string{"error": err.Error()})
				return
			}
			if p.BuildCmd == "" && p.StartCmd == "" {
				p.BuildCmd, p.StartCmd = stackDefaults(p.Stack, p.Port)
			}
			if !validGitBranchName(p.Branch) {
				mu.Unlock()
				writeJSON(w, 400, map[string]string{"error": "Invalid Git branch"})
				return
			}
			for _, existing := range appState.Projects {
				if existing.DeletedAt != "" && existing.ID != p.ID {
					continue
				}
				if existing.ID == p.ID {
					mu.Unlock()
					writeJSON(w, http.StatusConflict, map[string]string{"error": "Project ID collision. Retry creation."})
					return
				}
				if projectUsesPort(p) && projectUsesPort(existing) && existing.Port == p.Port {
					mu.Unlock()
					writeJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("Port %d is already in use by %s", p.Port, existing.ID)})
					return
				}
			}
			if claims.TenantID != "" {
				p.TenantID = claims.TenantID
			} else {
				p.TenantID = "default"
			}
			p.OwnerUserID = claims.UserID
			p.SubdomainLabel = allocateProjectLabel(p, appState.Projects)
			if request.AutoAppOrigin && p.Stack == "compose" {
				root, ssl := getTenantMainDomainLocked(p.TenantID)
				if !setComposeOrigin(&p, root, ssl) {
					mu.Unlock()
					writeJSON(w, 400, map[string]string{"error": "Choose a project domain or provide APP_ORIGIN."})
					return
				}
			}
			if p.AutoSubdomain != nil && *p.AutoSubdomain {
				root, _ := getTenantMainDomainLocked(p.TenantID)
				if p.Host != "" || !isValidDomain(root) || !isValidDomain(p.SubdomainLabel+"."+root) {
					mu.Unlock()
					writeJSON(w, 400, map[string]string{"error": "Automatic subdomains require a valid workspace domain and no custom domain."})
					return
				}
			}
			if p.MachineID == "" && p.TenantID != "default" {
				mu.Unlock()
				writeJSON(w, 400, map[string]string{"error": "Select a deployment machine in this workspace"})
				return
			}
			if p.MachineID != "" {
				machineFound := false
				for _, machine := range appState.Machines {
					if machine.ID == p.MachineID && machine.TenantID == p.TenantID {
						machineFound = true
						break
					}
				}
				if projectUsesPort(p) {
					for _, existing := range appState.Projects {
						if existing.DeletedAt != "" {
							continue
						}
						if projectUsesPort(existing) && existing.Port == p.Port {
							mu.Unlock()
							writeJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("Port %d is already in use by %s", p.Port, existing.ID)})
							return
						}
					}
				}
				if !machineFound {
					mu.Unlock()
					writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Deployment machine not found for this workspace"})
					return
				}
			}
			appState.Projects = append(appState.Projects, p)
			projs := append([]Project(nil), appState.Projects...)
			hasMain := sanitizeDomain(appState.MainDomain) != ""
			if err := saveStateLocked(); err != nil {
				mu.Unlock()
				writeJSON(w, 500, map[string]string{"error": "Failed to save state: " + err.Error()})
				return
			}
			mu.Unlock()
			if hasMain {
				_ = syncCaddyfile(projs)
			}
			go autoProvisionProjectDNS(p.ID)
			if p.AutoWebhook == nil {
				go autoRegisterProjectWebhook(p)
			}
			var deployment *DeploymentRecord
			if autoDeployEnabled(p) {
				rec, err := startAsyncDeploy(p.ID, "project-created", "")
				if err != nil {
					writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Project created but deployment could not be queued: " + err.Error()})
					return
				}
				deployment = &rec
			}
			var warning string
			if p.AutoWebhook != nil && *p.AutoWebhook && ensureGitHubWebhook(p) != nil {
				warning = "Project created, but webhook setup failed. Check GitHub repository webhook permissions."
			}
			writeJSON(w, http.StatusCreated, map[string]any{
				"warning":    warning,
				"project":    redactProjectForClaims(p, claims),
				"deployment": deployment,
			})

		case http.MethodPatch:
			r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
			var body struct {
				ProjectID            string             `json:"projectId"`
				Name                 *string            `json:"name"`
				RepoURL              *string            `json:"repoUrl"`
				Branch               *string            `json:"branch"`
				Port                 *int               `json:"port"`
				Stack                *string            `json:"stack"`
				ComposeFile          *string            `json:"composeFile"`
				ComposePublicService *string            `json:"composePublicService"`
				MigrationServices    *[]string          `json:"migrationServices"`
				Role                 *string            `json:"role"`
				RootDir              *string            `json:"rootDir"`
				PublishDir           *string            `json:"publishDir"`
				ApiBackendID         *string            `json:"apiBackendId"`
				BuildCmd             *string            `json:"buildCmd"`
				StartCmd             *string            `json:"startCmd"`
				HealthPath           *string            `json:"healthPath"`
				Host                 *string            `json:"host"`
				ClearHost            bool               `json:"clearHost"`
				AutoHeal             *bool              `json:"autoHeal"`
				AutoDeploy           *bool              `json:"autoDeploy"`
				MachineID            *string            `json:"machineId"`
				EnvVars              *map[string]string `json:"envVars"`
				DeleteEnvVars        []string           `json:"deleteEnvVars"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				writeJSON(w, 400, map[string]string{"error": "Invalid JSON"})
				return
			}
			claims, claimsOK := getRequestClaims(r)
			if !claimsOK {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
				return
			}
			mu.Lock()
			idx := -1
			for i := range appState.Projects {
				if appState.Projects[i].ID == body.ProjectID {
					idx = i
					break
				}
			}
			if idx == -1 {
				mu.Unlock()
				writeJSON(w, 404, map[string]string{"error": "Project not found"})
				return
			}
			candidate := appState.Projects[idx]
			original := candidate
			if !tenantOwnsProject(claims, candidate) {
				mu.Unlock()
				writeJSON(w, http.StatusNotFound, map[string]string{"error": "Project not found"})
				return
			}
			if body.Stack != nil {
				if v := strings.TrimSpace(*body.Stack); v != "" {
					candidate.Stack = v
				}
			}
			if body.Port != nil {
				if err := validateProjectPort(candidate.Stack, *body.Port); err != nil {
					mu.Unlock()
					writeJSON(w, 400, map[string]string{"error": err.Error()})
					return
				}
				if *body.Port != candidate.Port && *body.Port > 0 {
					for i := range appState.Projects {
						if i != idx && projectUsesPort(appState.Projects[i]) && appState.Projects[i].Port == *body.Port {
							conflictID := appState.Projects[i].ID
							mu.Unlock()
							writeJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("Port %d is already in use by %s", *body.Port, conflictID)})
							return
						}
					}
				}
				candidate.Port = *body.Port
			}
			if candidate.Port == 0 && (!isStaticStack(candidate.Stack) || candidate.MachineID != "") {
				candidate.Port = nextAvailableProjectPort(appState.Projects, candidate.ID)
				if candidate.Port == 0 {
					mu.Unlock()
					writeJSON(w, http.StatusInsufficientStorage, map[string]string{"error": "No available project ports"})
					return
				}
			}
			if err := validateProjectPort(candidate.Stack, candidate.Port); err != nil {
				mu.Unlock()
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			if projectUsesPort(candidate) {
				for i := range appState.Projects {
					if i != idx && projectUsesPort(appState.Projects[i]) && appState.Projects[i].Port == candidate.Port {
						conflictID := appState.Projects[i].ID
						mu.Unlock()
						writeJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("Port %d is already in use by %s", candidate.Port, conflictID)})
						return
					}
				}
			}
			if body.Role != nil {
				role, err := normalizeRole(*body.Role, candidate.Stack)
				if err != nil {
					mu.Unlock()
					writeJSON(w, 400, map[string]string{"error": err.Error()})
					return
				}
				candidate.Role = role
			} else if candidate.Role == "" {
				candidate.Role = defaultRoleForStack(candidate.Stack)
			}
			if body.RootDir != nil {
				candidate.RootDir = strings.TrimSpace(*body.RootDir)
			}
			if body.PublishDir != nil {
				candidate.PublishDir = strings.TrimSpace(*body.PublishDir)
			}
			if candidate.PublishDir == "" && isStaticStack(candidate.Stack) {
				candidate.PublishDir = defaultPublishDirForStack(candidate.Stack)
			}
			if body.ApiBackendID != nil {
				trimmed := strings.TrimSpace(*body.ApiBackendID)
				if trimmed == candidate.ID {
					mu.Unlock()
					writeJSON(w, 400, map[string]string{"error": "apiBackendId cannot reference itself"})
					return
				}
				candidate.ApiBackendID = trimmed
			}
			if _, err := resolveWorkDir(candidate); err != nil {
				mu.Unlock()
				writeJSON(w, 400, map[string]string{"error": "Invalid rootDir: " + err.Error()})
				return
			}
			if candidate.PublishDir != "" || isStaticStack(candidate.Stack) {
				if _, err := resolveServeDir(candidate); err != nil {
					mu.Unlock()
					writeJSON(w, 400, map[string]string{"error": "Invalid publishDir: " + err.Error()})
					return
				}
			}
			if body.Name != nil {
				if v := strings.TrimSpace(*body.Name); v != "" {
					candidate.Name = v
				}
			}
			if body.RepoURL != nil {
				if original.OwnerUserID != "" && original.OwnerUserID != claims.UserID && strings.TrimSpace(*body.RepoURL) != original.RepoURL {
					mu.Unlock()
					writeJSON(w, 403, map[string]string{"error": "Only the project owner can change its repository"})
					return
				}
				candidate.RepoURL = strings.TrimSpace(*body.RepoURL)
				if candidate.RepoURL == "" {
					mu.Unlock()
					writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Repository URL is required"})
					return
				}
			}
			if body.Branch != nil {
				branch := strings.TrimSpace(*body.Branch)
				if branch == "" {
					branch = "main"
				}
				if !validGitBranchName(branch) {
					mu.Unlock()
					writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid Git branch"})
					return
				}
				candidate.Branch = branch
			}
			if body.BuildCmd != nil {
				candidate.BuildCmd = strings.TrimSpace(*body.BuildCmd)
			}
			if body.StartCmd != nil {
				candidate.StartCmd = strings.TrimSpace(*body.StartCmd)
			}
			if body.HealthPath != nil {
				candidate.HealthPath = strings.TrimSpace(*body.HealthPath)
			}
			if original.Stack != candidate.Stack || original.Port != candidate.Port {
				oldBuild, oldStart := stackDefaults(original.Stack, original.Port)
				newBuild, newStart := stackDefaults(candidate.Stack, candidate.Port)
				buildUnchanged := body.BuildCmd == nil || strings.TrimSpace(*body.BuildCmd) == original.BuildCmd
				if (original.Stack != candidate.Stack && candidate.BuildCmd == "") || buildUnchanged && (original.BuildCmd == "" || original.BuildCmd == oldBuild) {
					candidate.BuildCmd = newBuild
				}
				startUnchanged := body.StartCmd == nil || strings.TrimSpace(*body.StartCmd) == original.StartCmd
				if (original.Stack != candidate.Stack && candidate.StartCmd == "") || startUnchanged && (original.StartCmd == "" || original.StartCmd == oldStart) {
					candidate.StartCmd = newStart
				}
			}
			if body.ComposeFile != nil {
				candidate.ComposeFile = *body.ComposeFile
			}
			if body.ComposePublicService != nil {
				candidate.ComposePublicService = *body.ComposePublicService
			}
			if body.MigrationServices != nil {
				candidate.MigrationServices = *body.MigrationServices
			}
			if err := normalizeDeployment(&candidate); err != nil {
				mu.Unlock()
				writeJSON(w, 400, map[string]string{"error": err.Error()})
				return
			}
			if body.ClearHost || r.URL.Query().Get("clearHost") == "1" {
				candidate.Host = ""
			} else if body.Host != nil && strings.TrimSpace(*body.Host) != "" {
				candidate.Host = sanitizeDomain(*body.Host)
				if !isValidDomain(candidate.Host) {
					mu.Unlock()
					writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid project domain"})
					return
				}
			}
			if body.AutoHeal != nil {
				candidate.AutoHeal = *body.AutoHeal
			}
			if body.AutoDeploy != nil {
				candidate.AutoDeploy = body.AutoDeploy
			}
			if body.MachineID != nil {
				candidate.MachineID = strings.TrimSpace(*body.MachineID)
			}
			if candidate.MachineID == "" && (os.Getenv("NANOVERCEL_REMOTE_ONLY") == "true" || containerStack(candidate.Stack)) {
				mu.Unlock()
				writeJSON(w, 400, map[string]string{"error": "Select a connected deployment machine"})
				return
			}
			if candidate.MachineID != original.MachineID || candidate.Stack != original.Stack {
				if candidate.MachineID == "" && candidate.TenantID != "default" {
					mu.Unlock()
					writeJSON(w, 403, map[string]string{"error": "Select a deployment machine in this workspace"})
					return
				}
				for _, dep := range appState.Deployments {
					if dep.ProjectID == candidate.ID && (dep.Status == "running" || dep.Status == "building") {
						mu.Unlock()
						writeJSON(w, 409, map[string]string{"error": "Wait for the running deployment before changing machines or runtimes"})
						return
					}
				}
			}
			if candidate.MachineID != "" {
				machineFound := false
				for _, machine := range appState.Machines {
					if machine.ID == candidate.MachineID && machine.TenantID == candidate.TenantID {
						machineFound = true
						break
					}
				}
				if !machineFound {
					mu.Unlock()
					writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Deployment machine not found for this workspace"})
					return
				}
				if isStaticStack(candidate.Stack) && candidate.Port == 0 {
					candidate.Port = nextAvailableProjectPort(appState.Projects, candidate.ID)
					if candidate.Port == 0 {
						mu.Unlock()
						writeJSON(w, http.StatusInsufficientStorage, map[string]string{"error": "No available project ports"})
						return
					}
				}
			}
			envChanged := body.EnvVars != nil || len(body.DeleteEnvVars) > 0
			if envChanged {
				updates := map[string]string{}
				if body.EnvVars != nil {
					updates = *body.EnvVars
				}
				envVars, err := applyProjectEnvironmentChanges(candidate.EnvVars, updates, body.DeleteEnvVars, true)
				if err != nil {
					mu.Unlock()
					writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
					return
				}
				candidate.EnvVars = envVars
			}
			deployChanged := original.RepoURL != candidate.RepoURL ||
				composeChanged(original, candidate) ||
				original.Branch != candidate.Branch ||
				original.Port != candidate.Port ||
				original.Stack != candidate.Stack ||
				original.RootDir != candidate.RootDir ||
				original.PublishDir != candidate.PublishDir ||
				original.ApiBackendID != candidate.ApiBackendID ||
				original.BuildCmd != candidate.BuildCmd ||
				original.StartCmd != candidate.StartCmd ||
				original.HealthPath != candidate.HealthPath ||
				original.MachineID != candidate.MachineID ||
				envChanged ||
				autoDeployEnabled(original) != autoDeployEnabled(candidate)
			cancelled := make(map[int]DeploymentRecord)
			if original.MachineID != candidate.MachineID {
				for i := range appState.Deployments {
					dep := &appState.Deployments[i]
					if dep.ProjectID == candidate.ID && dep.Status == "queued" && dep.MachineID != candidate.MachineID {
						cancelled[i] = *dep
						dep.Status, dep.Stage = "cancelled", "cancelled"
						dep.FinishedAt = time.Now().UTC().Format(time.RFC3339)
						dep.Log += "Deployment cancelled because the target machine changed.\n"
					}
				}
			}
			appState.Projects[idx] = candidate
			updatedProj := appState.Projects[idx]
			projs := append([]Project(nil), appState.Projects...)
			if err := saveStateLocked(); err != nil {
				appState.Projects[idx] = original
				for i, previous := range cancelled {
					appState.Deployments[i] = previous
				}
				mu.Unlock()
				writeJSON(w, 500, map[string]string{"error": "Failed to save state: " + err.Error()})
				return
			}
			mu.Unlock()

			for _, previous := range cancelled {
				if stream := getDepStream(previous.ID); stream != nil {
					stream.publish("Deployment cancelled because the target machine changed.")
					stream.finish("cancelled")
				}
			}
			if updatedProj.MachineID == "" {
				if err := syncSystemdUnit(updatedProj); err != nil {
					writeJSON(w, 500, map[string]string{"error": "Failed to sync systemd unit: " + err.Error()})
					return
				}
			}
			if runtime.GOOS == "linux" || updatedProj.MachineID == "" {
				if err := syncCaddyfile(projs); err != nil {
					writeJSON(w, 500, map[string]string{"error": "Failed to sync Caddyfile: " + err.Error()})
					return
				}
			}
			if original.RepoURL != updatedProj.RepoURL {
				go autoRegisterProjectWebhook(updatedProj)
			}
			if original.Host != updatedProj.Host || original.MachineID != updatedProj.MachineID {
				go autoProvisionProjectDNS(updatedProj.ID)
			}
			if envChanged && updatedProj.MachineID == "" {
				if err := writeEnvFile(updatedProj); err != nil {
					writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to write .env: " + err.Error()})
					return
				}
			}
			projectResponse := redactProjectForClaims(updatedProj, claims)
			response := map[string]any{"ok": true, "project": projectResponse}
			if deployChanged && autoDeployEnabled(updatedProj) {
				rec, err := startAsyncDeploy(updatedProj.ID, "settings-updated", "")
				if err != nil {
					writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Settings saved but deployment could not be queued: " + err.Error()})
					return
				}
				response["deployment"] = rec
				writeJSON(w, http.StatusAccepted, response)
				return
			}
			writeJSON(w, http.StatusOK, response)

		case http.MethodDelete:
			id := r.URL.Query().Get("projectId")
			if err := deleteProject(id); err != nil {
				writeJSON(w, 404, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, 200, map[string]bool{"ok": true})

		default:
			http.Error(w, "Method not allowed", 405)
		}
	}))

	mux.HandleFunc("/api/projects/primary", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", 405)
			return
		}
		var body struct {
			ProjectID string `json:"projectId"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, 400, map[string]string{"error": "Invalid JSON"})
			return
		}
		mu.Lock()
		idx := -1
		for i, p := range appState.Projects {
			if p.ID == body.ProjectID {
				idx = i
				break
			}
		}
		if idx > 0 {
			chosen := appState.Projects[idx]
			rest := append(appState.Projects[:idx], appState.Projects[idx+1:]...)
			appState.Projects = append([]Project{chosen}, rest...)
			_ = saveStateLocked()
		}
		projs := append([]Project(nil), appState.Projects...)
		mu.Unlock()
		if idx == -1 {
			writeJSON(w, 404, map[string]string{"error": "Project not found"})
			return
		}
		_ = syncCaddyfile(projs)
		writeJSON(w, 200, map[string]bool{"ok": true})
	}))

	mux.HandleFunc("/api/projects/env", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			http.Error(w, "Method not allowed", 405)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		var body struct {
			ProjectID     string            `json:"projectId"`
			EnvVars       map[string]string `json:"envVars"`
			DeleteEnvVars []string          `json:"deleteEnvVars"`
			Merge         bool              `json:"merge"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, 400, map[string]string{"error": "Invalid JSON"})
			return
		}
		claims, ok := getRequestClaims(r)
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
			return
		}
		mu.Lock()
		var target *Project
		for i := range appState.Projects {
			if appState.Projects[i].ID == body.ProjectID {
				if !tenantOwnsProject(claims, appState.Projects[i]) {
					mu.Unlock()
					writeJSON(w, http.StatusNotFound, map[string]string{"error": "Project not found"})
					return
				}
				envVars, err := applyProjectEnvironmentChanges(appState.Projects[i].EnvVars, body.EnvVars, body.DeleteEnvVars, body.Merge)
				if err != nil {
					mu.Unlock()
					writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
					return
				}
				appState.Projects[i].EnvVars = envVars
				cp := appState.Projects[i]
				target = &cp
				break
			}
		}
		if target == nil {
			mu.Unlock()
			writeJSON(w, 404, map[string]string{"error": "Project not found"})
			return
		}
		if err := saveStateLocked(); err != nil {
			mu.Unlock()
			writeJSON(w, 500, map[string]string{"error": "Failed to save state: " + err.Error()})
			return
		}
		mu.Unlock()

		if err := writeEnvFile(*target); err != nil {
			writeJSON(w, 500, map[string]string{"error": "Failed to write .env: " + err.Error()})
			return
		}
		if autoDeployEnabled(*target) {
			rec, err := startAsyncDeploy(target.ID, "environment-updated", "")
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Environment saved but deployment could not be queued: " + err.Error()})
				return
			}
			writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "deployment": rec})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "manualDeployRequired": true})
	}))
	mux.HandleFunc("/api/projects/repair-routing", requireAuth(handleRoutingRepair))
	mux.HandleFunc("/api/projects/secrets/reveal", requireAuth(revealProjectSecret))
	mux.HandleFunc("/api/projects/secrets/rotate", requireAuth(handleProjectSecretRotation))

	mux.HandleFunc("/api/projects/action", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", 405)
			return
		}
		var body struct {
			ProjectID    string `json:"projectId"`
			Action       string `json:"action"` // deploy | rollback | restart | stop | start | db-seed
			DeploymentID string `json:"deploymentId"`
			Commit       string `json:"commit"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, 400, map[string]string{"error": "Invalid JSON"})
			return
		}
		claims, ok := getRequestClaims(r)
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
			return
		}
		if body.ProjectID == "__control_plane__" {
			if body.Action != "delete-job" || !canManagePanelHistory(claims) {
				writeJSON(w, 403, map[string]string{"error": "Control plane action unavailable"})
				return
			}
			controlDeployment(w, Project{ID: body.ProjectID}, body.DeploymentID, body.Action)
			return
		}
		mu.RLock()
		var proj *Project
		for i := range appState.Projects {
			if appState.Projects[i].ID == body.ProjectID {
				cp := appState.Projects[i]
				proj = &cp
				break
			}
		}
		mu.RUnlock()
		if proj == nil {
			writeJSON(w, 404, map[string]string{"error": "Project not found"})
			return
		}
		if !tenantOwnsProject(claims, *proj) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "Project not found"})
			return
		}
		switch body.Action {
		case "cancel", "retry", "delete-job", "start", "stop", "restart":
			if claims.Role != "owner" && containerStack(proj.Stack) {
				writeJSON(w, 403, map[string]string{"error": "Docker controls require workspace owner access"})
				return
			}
		}
		switch body.Action {
		case "cancel", "retry", "delete-job":
			controlDeployment(w, *proj, body.DeploymentID, body.Action)
		case "deploy", "optimized-redeploy":
			trigger := "manual"
			if body.Action == "optimized-redeploy" {
				trigger = "optimized-redeploy"
			}
			rec, err := startAsyncDeploy(proj.ID, trigger, "")
			if err != nil {
				writeJSON(w, 404, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusAccepted, map[string]any{"deployment": rec})
		case "rollback":
			if strings.TrimSpace(body.Commit) == "" {
				writeJSON(w, 400, map[string]string{"error": "Target commit is required"})
				return
			}
			rec, err := startAsyncDeploy(proj.ID, "rollback", strings.TrimSpace(body.Commit))
			if err != nil {
				writeJSON(w, 404, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusAccepted, map[string]any{"deployment": rec})
		case "restart", "start", "stop":
			if proj.DeletedAt != "" || proj.ID == "__control_plane__" {
				writeJSON(w, 409, map[string]string{"error": "Project unavailable"})
				return
			}
			if projectPlacementMachineID(*proj) != "" {
				queueRuntimeAction(w, *proj, body.Action)
				return
			}
			if isStaticStack(proj.Stack) {
				if body.Action == "restart" || body.Action == "start" {
					mu.RLock()
					projs := append([]Project(nil), appState.Projects...)
					mu.RUnlock()
					if err := syncCaddyfile(projs); err != nil {
						writeJSON(w, 500, map[string]any{"ok": false, "output": err.Error()})
						return
					}
					writeJSON(w, 200, map[string]any{"ok": true, "output": "Static SPA served by Caddy (reloaded)"})
					return
				}
				writeJSON(w, 200, map[string]any{"ok": true, "output": "Static SPA has no systemd process to stop"})
				return
			}
			if proj.ServiceName != "nv-"+proj.ID {
				writeJSON(w, 409, map[string]string{"error": "Unmanaged service"})
				return
			}
			out, err := exec.Command("systemctl", body.Action, proj.ServiceName).CombinedOutput()
			if err != nil {
				writeJSON(w, 500, map[string]string{"error": string(out)})
				return
			}
			mu.Lock()
			for i, p := range appState.Projects {
				if p.ID == proj.ID && p.TenantID == proj.TenantID {
					appState.Projects[i].LastStatus = runtimeStatus(body.Action)
				}
			}
			err = saveStateLocked()
			mu.Unlock()
			writeJSON(w, 200, map[string]any{"ok": err == nil, "output": string(out)})
		case "delete":
			if !isStaticStack(proj.Stack) && proj.ServiceName != "" {
				_ = exec.Command("systemctl", "stop", proj.ServiceName).Run()
			}
			mu.Lock()
			for i := range appState.Projects {
				if appState.Projects[i].ID == proj.ID {
					appState.Projects[i].DeletedAt = time.Now().UTC().Format(time.RFC3339)
					break
				}
			}
			projs := append([]Project(nil), appState.Projects...)
			_ = saveStateLocked()
			mu.Unlock()
			_ = syncCaddyfile(projs)
			writeJSON(w, 200, map[string]any{"ok": true, "status": "trashed"})
		case "restore":
			mu.Lock()
			for _, d := range appState.Deployments {
				if d.ProjectID == proj.ID && d.MachineAction == "remove" && (d.Status == "queued" || d.Status == "running") {
					mu.Unlock()
					writeJSON(w, 409, map[string]string{"error": "Cleanup is in progress"})
					return
				}
			}
			for i := range appState.Projects {
				if appState.Projects[i].ID == proj.ID {
					appState.Projects[i].DeletedAt = ""
					break
				}
			}
			projs := append([]Project(nil), appState.Projects...)
			_ = saveStateLocked()
			mu.Unlock()
			_ = syncCaddyfile(projs)
			writeJSON(w, 200, map[string]any{"ok": true, "status": "restored"})
		case "purge":
			if proj.DeletedAt == "" {
				writeJSON(w, http.StatusConflict, map[string]string{"error": "Move the project to Trash before permanently deleting it"})
				return
			}
			if target := projectPlacementMachineID(*proj); target != "" && target != "__host__" {
				mu.Lock()
				defer mu.Unlock()
				for _, m := range appState.Machines {
					if m.ID == target && m.TenantID == proj.TenantID {
						before := appState.Deployments
						queueProjectRemovalLocked(proj.ID, target)
						if err := saveStateLocked(); err != nil {
							appState.Deployments = before
							writeJSON(w, 500, map[string]string{"error": "Could not save cleanup job"})
							return
						}
						writeJSON(w, 202, map[string]any{"ok": true, "status": "cleanup_queued"})
						return
					}
				}
				writeJSON(w, 409, map[string]string{"error": "Assigned machine is no longer registered. Remote cleanup cannot be verified."})
				return
			}
			if !isStaticStack(proj.Stack) && proj.ServiceName != "" {
				_ = exec.Command("systemctl", "stop", proj.ServiceName).Run()
				_ = exec.Command("systemctl", "disable", proj.ServiceName).Run()
				_ = os.Remove("/etc/systemd/system/" + proj.ServiceName + ".service")
				_ = exec.Command("systemctl", "daemon-reload").Run()
			}
			if proj.AppDir != "" && proj.AppDir != "/" {
				_ = os.RemoveAll(proj.AppDir)
			}
			mu.Lock()
			filtered := make([]Project, 0, len(appState.Projects))
			for _, p := range appState.Projects {
				if p.ID != proj.ID {
					filtered = append(filtered, p)
				}
			}
			appState.Projects = filtered
			projs := append([]Project(nil), appState.Projects...)
			_ = saveStateLocked()
			mu.Unlock()
			_ = syncCaddyfile(projs)
			writeJSON(w, 200, map[string]any{"ok": true, "status": "purged"})
		case "db-seed":
			workDir, err := resolveWorkDir(*proj)
			if err != nil {
				writeJSON(w, 400, map[string]string{"error": err.Error()})
				return
			}
			seedCmd := fmt.Sprintf("cd %q && set -a && { if [ -f .env.sh ]; then . ./.env.sh; elif [ -f .env ]; then . ./.env; fi; } && set +a && npx --yes prisma@6.3.1 db push && npx --yes tsx@4.19.2 prisma/seed.ts", workDir)
			curUser, _ := exec.Command("id", "-un").Output()
			ownerOut, ownerErr := exec.Command("stat", "-c", "%U", workDir).Output()
			var c *exec.Cmd
			if ownerErr == nil && strings.TrimSpace(string(ownerOut)) == "ubuntu" && strings.TrimSpace(string(curUser)) != "ubuntu" {
				c = exec.Command("sudo", "-u", "ubuntu", "/bin/bash", "-lc", seedCmd)
			} else {
				c = exec.Command("/bin/bash", "-lc", seedCmd)
			}
			c.Dir = workDir
			out, err := c.CombinedOutput()
			writeJSON(w, 200, map[string]any{"ok": err == nil, "output": string(out)})
		default:
			writeJSON(w, 400, map[string]string{"error": "Unknown action"})
		}
	}))

	mux.HandleFunc("/api/deployments/log", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		depID := strings.TrimSpace(r.URL.Query().Get("id"))
		if depID == "" {
			writeJSON(w, 400, map[string]string{"error": "Missing deployment id"})
			return
		}
		claims, _ := getRequestClaims(r)
		found := visibleDeployment(claims, depID)
		w.Header().Set("Cache-Control", "no-store")
		if found == nil {
			writeJSON(w, 404, map[string]string{"error": "Deployment not found"})
			return
		}
		if r.URL.Query().Get("metadata") == "1" {
			found.Log = ""
		} else {
			deploymentLog, err := deploymentRecordLog(*found)
			if err != nil {
				log.Printf("read deployment log %s: %v", depID, err)
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to read deployment log"})
				return
			}
			found.Log = deploymentLog
		}
		writeJSON(w, 200, map[string]any{"deployment": found})
	}))

	mux.HandleFunc("/api/deployments/stream", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "Method not allowed", 405)
			return
		}
		depID := strings.TrimSpace(r.URL.Query().Get("id"))
		if depID == "" {
			http.Error(w, "Missing deployment id", 400)
			return
		}
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "Streaming unsupported", 500)
			return
		}

		claims, _ := getRequestClaims(r)
		rec := visibleDeployment(claims, depID)
		if rec == nil {
			http.Error(w, "Deployment not found", 404)
			return
		}
		stream := getDepStream(depID)
		if stream == nil {
			// An active job may outlive its in-memory stream after a restart.
			// Trigger the dashboard's snapshot polling instead of emitting done.
			switch rec.Status {
			case "running", "queued", "building":
				http.Error(w, "Live stream unavailable", http.StatusServiceUnavailable)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("Connection", "keep-alive")
			w.Header().Set("X-Accel-Buffering", "no")
			trimmed := strings.TrimRight(normalizeLogLines(rec.Log), "\n")
			if trimmed != "" {
				for _, line := range strings.Split(trimmed, "\n") {
					fmt.Fprintf(w, "data: %s\n\n", strings.TrimRight(line, "\r"))
				}
			}
			fmt.Fprintf(w, "event: done\ndata: %s\n\n", rec.Status)
			flusher.Flush()
			return
		}

		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.Header().Set("X-Accel-Buffering", "no")

		lines, ch, done, status := stream.subscribe()
		defer stream.unsubscribe(ch)

		for _, line := range lines {
			fmt.Fprintf(w, "data: %s\n\n", line)
		}
		flusher.Flush()

		if done {
			fmt.Fprintf(w, "event: done\ndata: %s\n\n", status)
			flusher.Flush()
			return
		}

		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()

		for {
			select {
			case <-r.Context().Done():
				return
			case <-ticker.C:
				fmt.Fprint(w, ": ping\n\n")
				flusher.Flush()
			case line, ok := <-ch:
				if !ok {
					if status := stream.finalStatus(); status != "" {
						fmt.Fprintf(w, "event: done\ndata: %s\n\n", status)
					}
					flusher.Flush()
					return
				}
				fmt.Fprintf(w, "data: %s\n\n", line)
				flusher.Flush()
			}
		}
	}))

	mux.HandleFunc("/api/projects/logs", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		projectID := r.URL.Query().Get("projectId")
		if projectID == "" {
			projectID = r.URL.Query().Get("id")
		}
		var svc string
		if projectID == "__control_plane__" {
			svc = "nanovercel"
		} else {
			mu.RLock()
			for _, p := range appState.Projects {
				if p.ID == projectID {
					svc = p.ServiceName
					break
				}
			}
			mu.RUnlock()
		}
		if svc == "" {
			writeJSON(w, 404, map[string]string{"error": "Project not found"})
			return
		}
		out, _ := exec.Command("journalctl", "-u", svc, "-n", "120", "--no-pager").CombinedOutput()
		writeJSON(w, 200, map[string]string{"logs": string(out)})
	}))

	// Real-time SSE Log Stream
	mux.HandleFunc("/api/projects/logs/stream", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		projectID := r.URL.Query().Get("projectId")
		mu.RLock()
		var svc string
		for _, p := range appState.Projects {
			if p.ID == projectID {
				svc = p.ServiceName
				break
			}
		}
		mu.RUnlock()
		if svc == "" {
			http.Error(w, "Not found", 404)
			return
		}

		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.Header().Set("X-Accel-Buffering", "no")
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "Streaming unsupported", 500)
			return
		}

		cmd := exec.CommandContext(r.Context(), "journalctl", "-u", svc, "-n", "50", "-f", "--no-pager")
		stdout, err := cmd.StdoutPipe()
		if err != nil || cmd.Start() != nil {
			http.Error(w, "Failed to stream logs", 500)
			return
		}
		defer func() { _ = cmd.Wait() }()

		lines := make(chan string, 128)
		go func() {
			defer close(lines)
			sc := bufio.NewScanner(stdout)
			sc.Buffer(make([]byte, 64*1024), 1024*1024)
			for sc.Scan() {
				select {
				case lines <- sc.Text():
				case <-r.Context().Done():
					return
				}
			}
		}()

		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()

		for {
			select {
			case <-r.Context().Done():
				return
			case <-ticker.C:
				fmt.Fprint(w, ": ping\n\n")
				flusher.Flush()
			case line, ok := <-lines:
				if !ok {
					return
				}
				fmt.Fprintf(w, "data: %s\n\n", line)
				flusher.Flush()
			}
		}
	}))

	mux.HandleFunc("/api/backups/create", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", 405)
			return
		}
		var body struct {
			Database string `json:"database"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		b, err := createPostgresBackup(body.Database)
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return
		}
		invalidateHostCaches()
		writeJSON(w, 201, map[string]any{"backup": b, "backups": listBackups()})
	}))
	mux.HandleFunc("/api/backups/projects", handleProjectBackups)
	mux.HandleFunc("/api/machines/backups/report", handleProjectBackupReport)

	mux.HandleFunc("/api/backups/download", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		name := filepath.Base(r.URL.Query().Get("name"))
		if name == "" || !strings.HasSuffix(name, ".sql.gz") {
			http.Error(w, "Invalid backup name", 400)
			return
		}
		full := filepath.Join(backupDir, name)
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
		http.ServeFile(w, r, full)
	}))

	mux.HandleFunc("/api/tunnel", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			writeJSON(w, 200, map[string]any{"tunnel": getTunnelStatus()})
			return
		}
		if r.Method == http.MethodPost {
			var body struct {
				Mode      string `json:"mode"`
				Token     string `json:"token"`
				CustomUrl string `json:"customUrl"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				writeJSON(w, 400, map[string]string{"error": "Invalid JSON"})
				return
			}
			st, err := configureTunnel(body.Mode, body.Token, body.CustomUrl)
			if err != nil {
				writeJSON(w, 500, map[string]any{"error": err.Error(), "tunnel": st})
				return
			}
			invalidateHostCaches()
			writeJSON(w, 200, map[string]any{"ok": true, "tunnel": st})
			return
		}
		http.Error(w, "Method not allowed", 405)
	}))

	mux.HandleFunc("/api/domains/check", requireAuth(handleDomainCheck))
	mux.HandleFunc("/api/domains/connect", requireAuth(handleDomainConnect))
	mux.HandleFunc("/api/domains/main", requireAuth(handleMainDomain))
	mux.HandleFunc("/api/domains/auto-dns", requireAuth(handleAutoDNS))
	mux.HandleFunc("/api/ai/config", requireAuth(handleAIConfig))
	mux.HandleFunc("/api/ai/models", requireAuth(handleAIModels))
	mux.HandleFunc("/api/ai/chat", requireAuth(handleAIChat))
	mux.HandleFunc("/api/ai/autofix", requireAuth(handleAIAutoFix))
	mux.HandleFunc("/api/github/config", requireAuth(handleGitHubConfig))
	mux.HandleFunc("/api/github/repos", requireAuth(handleGitHubRepos))
	mux.HandleFunc("/api/security", requireAuth(handleSecurityConfig))
	mux.HandleFunc("/api/security/block", requireAuth(handleSecurityBlock))
	mux.HandleFunc("/api/security/cloudflare", requireAuth(handleSecurityCloudflare))
	mux.HandleFunc("/api/terminal/exec", requireAuth(handleTerminalExec))
	mux.HandleFunc("/api/terminal/ws", requireAuth(handleTerminalWS))

	mux.HandleFunc("/api/system/cleanup", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", 405)
			return
		}
		out := cleanupStorage()
		invalidateHostCaches()
		writeJSON(w, 200, map[string]any{
			"ok":            true,
			"output":        out,
			"metrics":       getSystemMetrics(),
			"diskBreakdown": getCachedDiskBreakdown(),
		})
	}))

	mux.HandleFunc("/api/webhook/control-plane", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var payload struct {
			Ref        string `json:"ref"`
			After      string `json:"after"`
			HeadCommit struct {
				Message string `json:"message"`
			} `json:"head_commit"`
		}
		_ = json.NewDecoder(r.Body).Decode(&payload)
		if payload.Ref != "" && payload.Ref != "refs/heads/main" {
			writeJSON(w, http.StatusOK, map[string]string{"status": "ignored", "ref": payload.Ref})
			return
		}
		shortCommit := strings.TrimSpace(payload.After)
		if len(shortCommit) > 7 {
			shortCommit = shortCommit[:7]
		}
		rec := DeploymentRecord{
			ID:         randomHex(8),
			ProjectID:  "__control_plane__",
			Trigger:    "github-webhook",
			Status:     "ready",
			Stage:      "done",
			Commit:     shortCommit,
			Summary:    strings.Split(strings.TrimSpace(payload.HeadCommit.Message), "\n")[0],
			Log:        "GitHub webhook accepted; starting control-plane self-update.\n",
			StartedAt:  time.Now().UTC().Format(time.RFC3339),
			FinishedAt: time.Now().UTC().Format(time.RFC3339),
		}
		deploymentLog, logErr := openControlPlaneDeploymentLog(rec.ID)
		if logErr != nil {
			log.Printf("open control-plane deployment log %s: %v", rec.ID, logErr)
			rec.Log += "WARNING: build output could not be persisted: " + logErr.Error() + "\n"
		}
		mu.Lock()
		oldDeployments := append([]DeploymentRecord(nil), appState.Deployments...)
		appState.Deployments = append([]DeploymentRecord{rec}, appState.Deployments...)
		if len(appState.Deployments) > 50 {
			appState.Deployments = trimDeploymentHistory(appState.Deployments, 50)
		}
		if err := saveStateLocked(); err != nil {
			appState.Deployments = oldDeployments
			mu.Unlock()
			if deploymentLog != nil {
				if closeErr := deploymentLog.Close(); closeErr != nil {
					log.Printf("close control-plane deployment log %s: %v", rec.ID, closeErr)
				}
			}
			log.Printf("save control-plane deployment history %s: %v", rec.ID, err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to save deployment history"})
			return
		}
		mu.Unlock()
		go func(deploymentID string, outputFile *os.File) {
			if outputFile != nil {
				defer func() {
					if err := outputFile.Close(); err != nil {
						log.Printf("close control-plane deployment log %s: %v", deploymentID, err)
					}
				}()
			}
			repoDir := envOr("NANOVERCEL_REPO_DIR", "/opt/nanovercel")
			cmd := exec.Command("bash", filepath.Join(repoDir, "self-update.sh"))
			if outputFile != nil {
				cmd.Stdout = outputFile
				cmd.Stderr = outputFile
			} else {
				cmd.Stdout = os.Stdout
				cmd.Stderr = os.Stderr
			}
			if err := cmd.Run(); err != nil {
				if outputFile != nil {
					if _, writeErr := fmt.Fprintf(outputFile, "ERROR: control-plane self-update failed: %v\n", err); writeErr != nil {
						log.Printf("write control-plane deployment log %s: %v", deploymentID, writeErr)
					}
				}
				log.Printf("control-plane self-update %s failed: %v", deploymentID, err)
			}
		}(rec.ID, deploymentLog)
		writeJSON(w, http.StatusAccepted, map[string]string{"status": "updating"})
	})

	mux.HandleFunc("/api/webhook/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", 405)
			return
		}
		id := strings.TrimPrefix(r.URL.Path, "/api/webhook/")
		key := r.URL.Query().Get("key")
		mu.RLock()
		var matched *Project
		for _, p := range appState.Projects {
			if p.ID == id && subtle.ConstantTimeCompare([]byte(p.WebhookKey), []byte(key)) == 1 {
				cp := p
				matched = &cp
				break
			}
		}
		mu.RUnlock()
		if matched == nil {
			writeJSON(w, 401, map[string]string{"error": "Invalid webhook"})
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		rawBody, err := io.ReadAll(r.Body)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid webhook payload"})
			return
		}
		var gh struct {
			Ref     string `json:"ref"`
			After   string `json:"after"`
			Deleted bool   `json:"deleted"`
			Pusher  struct {
				Name string `json:"name"`
			} `json:"pusher"`
		}
		if err := json.Unmarshal(rawBody, &gh); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid webhook JSON"})
			return
		}
		if !autoDeployEnabled(*matched) {
			writeJSON(w, http.StatusOK, map[string]any{"status": "ignored", "reason": "automatic deployment is disabled"})
			return
		}
		targetBranch := strings.TrimSpace(matched.Branch)
		if targetBranch == "" {
			targetBranch = "main"
		}
		if gh.Deleted || gh.Ref == "" {
			writeJSON(w, http.StatusOK, map[string]any{"status": "ignored", "reason": "push does not contain a deployable branch update"})
			return
		}
		if gh.Ref != "refs/heads/"+targetBranch {
			writeJSON(w, http.StatusOK, map[string]any{
				"status": "ignored",
				"reason": fmt.Sprintf("ref %s does not match branch %s", gh.Ref, targetBranch),
			})
			return
		}
		if !validGitCommit(gh.After) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid push commit"})
			return
		}
		trigger := "github-webhook"
		if gh.Pusher.Name != "" {
			trigger = "github:" + gh.Pusher.Name
		}
		rec, err := startAsyncDeploy(matched.ID, trigger, gh.After)
		if err != nil {
			writeJSON(w, 404, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]any{"status": "queued", "deployment": rec})
	})

	log.Printf("NanoVercel DevOps Engine listening on %s", listenAddr)
	log.Fatal(http.ListenAndServe(listenAddr, withSecurityMiddleware(withGzip(withDemoAccess(mux)))))
}

type gzipResponseWriter struct {
	http.ResponseWriter
	gw *gzip.Writer
}

func (g *gzipResponseWriter) Write(p []byte) (int, error) {
	return g.gw.Write(p)
}

func (g *gzipResponseWriter) Flush() {
	_ = g.gw.Flush()
	if f, ok := g.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func withGzip(next http.Handler) http.Handler {
	return gzipHTTP(next, true)
}

func gzipHTTP(next http.Handler, skipAssets bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if (skipAssets && strings.HasPrefix(r.URL.Path, "/assets/")) ||
			r.Method == http.MethodHead || r.Header.Get("Range") != "" ||
			!acceptsGzip(r) ||
			strings.Contains(r.URL.Path, "/stream") ||
			r.URL.Path == "/api/terminal/exec" ||
			r.URL.Path == "/api/ai/chat" ||
			r.URL.Path == "/api/terminal/ws" ||
			strings.EqualFold(r.Header.Get("Upgrade"), "websocket") ||
			r.URL.Path == "/api/backups/download" {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Add("Vary", "Accept-Encoding")
		gz, err := gzip.NewWriterLevel(w, gzip.BestSpeed)
		if err != nil {
			next.ServeHTTP(w, r)
			return
		}
		defer gz.Close()
		next.ServeHTTP(&gzipResponseWriter{ResponseWriter: w, gw: gz}, r)
	})
}

func handlePasswordLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", 405)
		return
	}
	mu.RLock()
	secCfg := appState.Security
	mu.RUnlock()
	ip := extractClientIP(r, secCfg.TrustCloudflare)
	if ok, retrySec := checkLoginAllowed(ip, secCfg); !ok {
		w.Header().Set("Retry-After", fmt.Sprintf("%d", retrySec))
		recordSecurityEvent(ip, "/api/auth/login", "login_lockout")
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": fmt.Sprintf("Too many failed logins. Locked for %ds.", retrySec)})
		return
	}
	var body struct {
		Username string `json:"username"`
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]string{"error": "Invalid JSON"})
		return
	}
	name := strings.TrimSpace(body.Username)
	if name == "" {
		name = strings.TrimSpace(body.Email)
	}
	email := strings.ToLower(name)
	var matchedClaims *SessionClaims
	if name != "" && name != adminUsername {
		mu.RLock()
		for _, u := range appState.Users {
			if u.Email == email {
				expected := hashPassword(body.Password, u.Salt)
				if subtle.ConstantTimeCompare([]byte(expected), []byte(u.PasswordHash)) == 1 {
					matchedClaims = &SessionClaims{UserID: u.ID, Email: u.Email, TenantID: u.TenantID, Role: u.Role}
				}
				break
			}
		}
		mu.RUnlock()
	} else if name == adminUsername && adminPassword != "" && subtle.ConstantTimeCompare([]byte(body.Password), []byte(adminPassword)) == 1 {
		matchedClaims = &SessionClaims{UserID: "admin", Email: "admin", TenantID: "default", Role: "owner"}
	}
	if matchedClaims == nil {
		fails := recordLoginFailure(ip, secCfg)
		recordSecurityEvent(ip, "/api/auth/login", "failed_login")
		if fails >= secCfg.LoginMaxAttempts {
			writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": fmt.Sprintf("Too many failed logins. Locked for %ds.", secCfg.LoginLockoutSec)})
			return
		}
		writeJSON(w, 401, map[string]string{"error": fmt.Sprintf("Invalid credentials (%d/%d attempts)", fails, secCfg.LoginMaxAttempts)})
		return
	}
	clearLoginFailures(ip)
	recordLogin(*matchedClaims, "Password")
	setSessionCookie(w, r, *matchedClaims)
	writeJSON(w, 200, map[string]any{"ok": true, "user": matchedClaims})
}
