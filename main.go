package main

import (
	"bufio"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed web/index.html install.sh
var webFS embed.FS

var (
	stateFile     = envOr("NANOVERCEL_STATE", "/var/lib/nanovercel/state.json")
	caddyFile     = envOr("NANOVERCEL_CADDYFILE", "/etc/caddy/Caddyfile")
	adminPassword = envOr("NANOVERCEL_PASSWORD", "BuildemicsEC2@2026")
	sessionSecret = envOr("NANOVERCEL_SECRET", randomHex(24))
	listenAddr    = envOr("NANOVERCEL_ADDR", "127.0.0.1:9090")
	publicIP      = envOr("NANOVERCEL_PUBLIC_IP", "3.107.163.227")

	mu       sync.RWMutex
	deployMu sync.Mutex
	appState State
)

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

func loadState() {
	mu.Lock()
	defer mu.Unlock()
	_ = os.MkdirAll(filepath.Dir(stateFile), 0o755)
	data, err := os.ReadFile(stateFile)
	if err != nil {
		appState = State{Projects: []Project{}, Deployments: []DeploymentRecord{}, Incidents: []IncidentRecord{}}
		_ = saveStateLocked()
		return
	}
	if err := json.Unmarshal(data, &appState); err != nil {
		appState = State{Projects: []Project{}, Deployments: []DeploymentRecord{}, Incidents: []IncidentRecord{}}
	}
	if appState.Incidents == nil {
		appState.Incidents = []IncidentRecord{}
	}
}

func saveStateLocked() error {
	data, err := json.MarshalIndent(appState, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(stateFile, data, 0o600)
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
		c, err := r.Cookie("nv_session")
		if err != nil || !verifySession(c.Value) {
			http.Error(w, `{"error":"Unauthorized"}`, http.StatusUnauthorized)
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

func stackDefaults(stack string, port int) (string, string) {
	switch stack {
	case "nextjs-standalone":
		return "npm install --no-audit --no-fund && npx prisma generate && npx prisma db push && npm run build && cp -r .next/static .next/standalone/.next/static && (test -d public && cp -r public .next/standalone/public || true) && rm -rf node_modules .next/cache",
			fmt.Sprintf("HOSTNAME=127.0.0.1 PORT=%d node .next/standalone/server.js", port)
	case "python":
		return "python3 -m venv .venv && .venv/bin/pip install -r requirements.txt",
			fmt.Sprintf(".venv/bin/uvicorn main:app --host 127.0.0.1 --port %d", port)
	case "go":
		return "go build -ldflags='-s -w' -o app .",
			"./app"
	case "static":
		return "",
			fmt.Sprintf("python3 -m http.server %d --bind 127.0.0.1", port)
	default:
		return "npm install --no-audit --no-fund && npm run build && npm prune --omit=dev",
			"npm run start"
	}
}

func main() {
	loadState()
	startWatchdog()

	mux := http.NewServeMux()

	mux.HandleFunc("/install.sh", func(w http.ResponseWriter, r *http.Request) {
		b, err := webFS.ReadFile("install.sh")
		if err != nil {
			http.Error(w, "Installer missing", 404)
			return
		}
		w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
		_, _ = w.Write(b)
	})

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		b, err := webFS.ReadFile("web/index.html")
		if err != nil {
			http.Error(w, "UI missing", 500)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(b)
	})

	mux.HandleFunc("/api/auth/login", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", 405)
			return
		}
		var body struct {
			Password string `json:"password"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, 400, map[string]string{"error": "Invalid JSON"})
			return
		}
		if body.Password != adminPassword {
			writeJSON(w, 401, map[string]string{"error": "Invalid password"})
			return
		}
		http.SetCookie(w, &http.Cookie{
			Name:     "nv_session",
			Value:    signSession("admin"),
			Path:     "/",
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			MaxAge:   7 * 24 * 3600,
		})
		writeJSON(w, 200, map[string]bool{"ok": true})
	})

	mux.HandleFunc("/api/auth/logout", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "nv_session", Value: "", Path: "/", MaxAge: -1})
		writeJSON(w, 200, map[string]bool{"ok": true})
	})

	mux.HandleFunc("/api/auth/me", func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie("nv_session")
		authed := err == nil && verifySession(c.Value)
		writeJSON(w, 200, map[string]any{"authenticated": authed, "publicIp": publicIP})
	})

	mux.HandleFunc("/api/metrics", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		m := getSystemMetrics()
		tunnel := getTunnelStatus()
		mu.RLock()
		type ProjectStatus struct {
			Project
			ServiceState string `json:"serviceState"`
			HTTPCode     int    `json:"httpCode"`
			LatencyMs    int64  `json:"latencyMs"`
			PublicURL    string `json:"publicUrl"`
			PathURL      string `json:"pathUrl"`
			IsPrimary    bool   `json:"isPrimary"`
		}
		list := make([]ProjectStatus, 0, len(appState.Projects))
		baseTunnel := strings.TrimRight(tunnel.PublicURL, "/")
		for idx, p := range appState.Projects {
			st, code, lat := checkServiceHealth(p)
			isPrimary := idx == 0
			pathUrl := ""
			if baseTunnel != "" {
				pathUrl = fmt.Sprintf("%s/app/%s/", baseTunnel, p.ID)
			}
			pubUrl := pathUrl
			host := strings.TrimSpace(p.Host)
			if host != "" && !strings.HasSuffix(host, ".trycloudflare.com") && !strings.HasSuffix(host, ".sslip.io") {
				if strings.HasPrefix(host, "http://") || strings.HasPrefix(host, "https://") {
					pubUrl = host
				} else {
					pubUrl = "https://" + host
				}
			} else if isPrimary && baseTunnel != "" {
				pubUrl = baseTunnel + "/"
			} else if pubUrl == "" {
				pubUrl = fmt.Sprintf("http://%s/app/%s/", publicIP, p.ID)
			}
			list = append(list, ProjectStatus{
				Project:      p,
				ServiceState: st,
				HTTPCode:     code,
				LatencyMs:    lat,
				PublicURL:    pubUrl,
				PathURL:      pathUrl,
				IsPrimary:    isPrimary,
			})
		}
		deps := append([]DeploymentRecord(nil), appState.Deployments...)
		incs := append([]IncidentRecord(nil), appState.Incidents...)
		mu.RUnlock()

		writeJSON(w, 200, map[string]any{
			"metrics":       m,
			"history":       getHistory(),
			"projects":      list,
			"deployments":   deps,
			"incidents":     incs,
			"postgres":      getPostgresOverview(),
			"diskBreakdown": getDiskBreakdown(),
			"tunnel":        tunnel,
		})
	}))

	mux.HandleFunc("/api/projects", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			var p Project
			if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
				writeJSON(w, 400, map[string]string{"error": "Invalid JSON"})
				return
			}
			if p.ID == "" {
				p.ID = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(p.Name), " ", "-"))
			}
			if p.Branch == "" {
				p.Branch = "main"
			}
			if p.AppDir == "" {
				p.AppDir = "/home/ubuntu/apps/" + p.ID
			}
			if p.ServiceName == "" {
				p.ServiceName = "nv-" + p.ID
			}
			if p.BuildCmd == "" && p.StartCmd == "" {
				p.BuildCmd, p.StartCmd = stackDefaults(p.Stack, p.Port)
			}
			if p.WebhookKey == "" {
				p.WebhookKey = randomHex(12)
			}
			if p.EnvVars == nil {
				p.EnvVars = map[string]string{}
			}
			mu.Lock()
			appState.Projects = append(appState.Projects, p)
			_ = saveStateLocked()
			mu.Unlock()
			writeJSON(w, 201, map[string]any{"project": p})

		case http.MethodPatch:
			var body struct {
				ProjectID string `json:"projectId"`
				Host      string `json:"host"`
				AutoHeal  *bool  `json:"autoHeal"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				writeJSON(w, 400, map[string]string{"error": "Invalid JSON"})
				return
			}
			mu.Lock()
			var updated bool
			for i := range appState.Projects {
				if appState.Projects[i].ID == body.ProjectID {
					if body.Host != "" || r.URL.Query().Get("clearHost") == "1" {
						appState.Projects[i].Host = strings.TrimSpace(body.Host)
					}
					if body.AutoHeal != nil {
						appState.Projects[i].AutoHeal = *body.AutoHeal
					}
					updated = true
					break
				}
			}
			projs := append([]Project(nil), appState.Projects...)
			_ = saveStateLocked()
			mu.Unlock()
			if !updated {
				writeJSON(w, 404, map[string]string{"error": "Project not found"})
				return
			}
			_ = syncCaddyfile(projs)
			writeJSON(w, 200, map[string]bool{"ok": true})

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
		var body struct {
			ProjectID string            `json:"projectId"`
			EnvVars   map[string]string `json:"envVars"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, 400, map[string]string{"error": "Invalid JSON"})
			return
		}
		mu.Lock()
		var target *Project
		for i := range appState.Projects {
			if appState.Projects[i].ID == body.ProjectID {
				appState.Projects[i].EnvVars = body.EnvVars
				cp := appState.Projects[i]
				target = &cp
				break
			}
		}
		_ = saveStateLocked()
		mu.Unlock()
		if target == nil {
			writeJSON(w, 404, map[string]string{"error": "Project not found"})
			return
		}
		_ = writeEnvFile(*target)
		_ = exec.Command("systemctl", "restart", target.ServiceName).Run()
		writeJSON(w, 200, map[string]bool{"ok": true})
	}))

	mux.HandleFunc("/api/projects/action", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", 405)
			return
		}
		var body struct {
			ProjectID string `json:"projectId"`
			Action    string `json:"action"` // deploy | rollback | restart | stop | start | db-seed
			Commit    string `json:"commit"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, 400, map[string]string{"error": "Invalid JSON"})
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
		switch body.Action {
		case "deploy":
			rec := deployProject(proj.ID, "manual", "")
			writeJSON(w, 200, map[string]any{"deployment": rec})
		case "rollback":
			if strings.TrimSpace(body.Commit) == "" {
				writeJSON(w, 400, map[string]string{"error": "Target commit is required"})
				return
			}
			rec := deployProject(proj.ID, "rollback", strings.TrimSpace(body.Commit))
			writeJSON(w, 200, map[string]any{"deployment": rec})
		case "restart", "start", "stop":
			out, err := exec.Command("systemctl", body.Action, proj.ServiceName).CombinedOutput()
			writeJSON(w, 200, map[string]any{"ok": err == nil, "output": string(out)})
		case "db-seed":
			c := exec.Command("/bin/bash", "-lc", "npx --yes prisma@6.3.1 db push && npx --yes tsx@4.19.2 prisma/seed.ts")
			c.Dir = proj.AppDir
			out, err := c.CombinedOutput()
			writeJSON(w, 200, map[string]any{"ok": err == nil, "output": string(out)})
		default:
			writeJSON(w, 400, map[string]string{"error": "Unknown action"})
		}
	}))

	mux.HandleFunc("/api/projects/logs", requireAuth(func(w http.ResponseWriter, r *http.Request) {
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

		sc := bufio.NewScanner(stdout)
		for sc.Scan() {
			fmt.Fprintf(w, "data: %s\n\n", sc.Text())
			flusher.Flush()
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
		writeJSON(w, 201, map[string]any{"backup": b, "backups": listBackups()})
	}))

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
			writeJSON(w, 200, map[string]any{"ok": true, "tunnel": st})
			return
		}
		http.Error(w, "Method not allowed", 405)
	}))

	mux.HandleFunc("/api/system/cleanup", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", 405)
			return
		}
		out := cleanupStorage()
		writeJSON(w, 200, map[string]any{
			"ok":            true,
			"output":        out,
			"metrics":       getSystemMetrics(),
			"diskBreakdown": getDiskBreakdown(),
		})
	}))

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
			if p.ID == id && p.WebhookKey == key {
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
		_, _ = io.Copy(io.Discard, r.Body)
		go deployProject(matched.ID, "github-webhook", "")
		writeJSON(w, 202, map[string]string{"status": "queued"})
	})

	log.Printf("NanoVercel DevOps Engine listening on %s", listenAddr)
	log.Fatal(http.ListenAndServe(listenAddr, mux))
}
