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
	"regexp"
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

	nonIDCharsRe = regexp.MustCompile(`[^a-z0-9-]+`)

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
	changed := false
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
		_ = saveStateLocked()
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
			if host != "" && !strings.HasSuffix(host, ".trycloudflare.com") {
				if strings.HasPrefix(host, "http://") || strings.HasPrefix(host, "https://") {
					pubUrl = host
				} else if strings.HasSuffix(host, ".sslip.io") {
					pubUrl = "http://" + host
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
			p.Name = strings.TrimSpace(p.Name)
			p.RepoURL = strings.TrimSpace(p.RepoURL)
			p.Branch = strings.TrimSpace(p.Branch)
			p.Stack = strings.TrimSpace(p.Stack)
			p.Host = strings.TrimSpace(p.Host)
			p.HealthPath = strings.TrimSpace(p.HealthPath)
			if p.ID == "" {
				p.ID = sanitizeProjectID(p.Name)
			} else {
				p.ID = sanitizeProjectID(p.ID)
			}
			if p.ID == "" {
				writeJSON(w, 400, map[string]string{"error": "Invalid project ID (must contain alphanumeric or hyphen)"})
				return
			}
			if p.Port < 1024 || p.Port > 65535 {
				writeJSON(w, 400, map[string]string{"error": "Port must be between 1024 and 65535"})
				return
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
			for _, existing := range appState.Projects {
				if existing.ID == p.ID {
					mu.Unlock()
					writeJSON(w, http.StatusConflict, map[string]string{"error": "Project ID already exists"})
					return
				}
				if existing.Port == p.Port {
					mu.Unlock()
					writeJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("Port %d is already in use by %s", p.Port, existing.ID)})
					return
				}
			}
			appState.Projects = append(appState.Projects, p)
			if err := saveStateLocked(); err != nil {
				mu.Unlock()
				writeJSON(w, 500, map[string]string{"error": "Failed to save state: " + err.Error()})
				return
			}
			mu.Unlock()
			writeJSON(w, 201, map[string]any{"project": p})

		case http.MethodPatch:
			var body struct {
				ProjectID  string  `json:"projectId"`
				Name       *string `json:"name"`
				RepoURL    *string `json:"repoUrl"`
				Branch     *string `json:"branch"`
				Port       *int    `json:"port"`
				Stack      *string `json:"stack"`
				BuildCmd   *string `json:"buildCmd"`
				StartCmd   *string `json:"startCmd"`
				HealthPath *string `json:"healthPath"`
				Host       *string `json:"host"`
				ClearHost  bool    `json:"clearHost"`
				AutoHeal   *bool   `json:"autoHeal"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				writeJSON(w, 400, map[string]string{"error": "Invalid JSON"})
				return
			}
			if body.Port != nil && (*body.Port < 1024 || *body.Port > 65535) {
				writeJSON(w, 400, map[string]string{"error": "Port must be between 1024 and 65535"})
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
			if body.Port != nil && *body.Port != appState.Projects[idx].Port {
				for i := range appState.Projects {
					if i != idx && appState.Projects[i].Port == *body.Port {
						conflictID := appState.Projects[i].ID
						mu.Unlock()
						writeJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("Port %d is already in use by %s", *body.Port, conflictID)})
						return
					}
				}
				appState.Projects[idx].Port = *body.Port
			}
			if body.Name != nil {
				if v := strings.TrimSpace(*body.Name); v != "" {
					appState.Projects[idx].Name = v
				}
			}
			if body.RepoURL != nil {
				appState.Projects[idx].RepoURL = strings.TrimSpace(*body.RepoURL)
			}
			if body.Branch != nil {
				if v := strings.TrimSpace(*body.Branch); v != "" {
					appState.Projects[idx].Branch = v
				}
			}
			if body.Stack != nil {
				if v := strings.TrimSpace(*body.Stack); v != "" {
					appState.Projects[idx].Stack = v
				}
			}
			if body.BuildCmd != nil {
				appState.Projects[idx].BuildCmd = strings.TrimSpace(*body.BuildCmd)
			}
			if body.StartCmd != nil {
				appState.Projects[idx].StartCmd = strings.TrimSpace(*body.StartCmd)
			}
			if body.HealthPath != nil {
				appState.Projects[idx].HealthPath = strings.TrimSpace(*body.HealthPath)
			}
			if body.ClearHost || r.URL.Query().Get("clearHost") == "1" {
				appState.Projects[idx].Host = ""
			} else if body.Host != nil && strings.TrimSpace(*body.Host) != "" {
				appState.Projects[idx].Host = strings.TrimSpace(*body.Host)
			}
			if body.AutoHeal != nil {
				appState.Projects[idx].AutoHeal = *body.AutoHeal
			}
			updatedProj := appState.Projects[idx]
			projs := append([]Project(nil), appState.Projects...)
			if err := saveStateLocked(); err != nil {
				mu.Unlock()
				writeJSON(w, 500, map[string]string{"error": "Failed to save state: " + err.Error()})
				return
			}
			mu.Unlock()

			if err := syncSystemdUnit(updatedProj); err != nil {
				writeJSON(w, 500, map[string]string{"error": "Failed to sync systemd unit: " + err.Error()})
				return
			}
			if err := syncCaddyfile(projs); err != nil {
				writeJSON(w, 500, map[string]string{"error": "Failed to sync Caddyfile: " + err.Error()})
				return
			}
			writeJSON(w, 200, map[string]any{"ok": true, "project": updatedProj})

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
		if body.EnvVars == nil {
			body.EnvVars = map[string]string{}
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
		unitPath := fmt.Sprintf("/etc/systemd/system/%s.service", target.ServiceName)
		if _, err := os.Stat(unitPath); err == nil {
			if out, err := exec.Command("systemctl", "restart", target.ServiceName).CombinedOutput(); err != nil {
				writeJSON(w, 500, map[string]string{"error": fmt.Sprintf("Failed to restart service: %v (%s)", err, strings.TrimSpace(string(out)))})
				return
			}
		}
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
			rec, err := startAsyncDeploy(proj.ID, "manual", "")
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
			out, err := exec.Command("systemctl", body.Action, proj.ServiceName).CombinedOutput()
			writeJSON(w, 200, map[string]any{"ok": err == nil, "output": string(out)})
		case "db-seed":
			seedCmd := fmt.Sprintf("cd %q && set -a && ([ -f .env ] && . ./.env || true) && set +a && npx --yes prisma@6.3.1 db push && npx --yes tsx@4.19.2 prisma/seed.ts", proj.AppDir)
			curUser, _ := exec.Command("id", "-un").Output()
			ownerOut, ownerErr := exec.Command("stat", "-c", "%U", proj.AppDir).Output()
			var c *exec.Cmd
			if ownerErr == nil && strings.TrimSpace(string(ownerOut)) == "ubuntu" && strings.TrimSpace(string(curUser)) != "ubuntu" {
				c = exec.Command("sudo", "-u", "ubuntu", "/bin/bash", "-lc", seedCmd)
			} else {
				c = exec.Command("/bin/bash", "-lc", seedCmd)
			}
			c.Dir = proj.AppDir
			out, err := c.CombinedOutput()
			writeJSON(w, 200, map[string]any{"ok": err == nil, "output": string(out)})
		default:
			writeJSON(w, 400, map[string]string{"error": "Unknown action"})
		}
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

		stream := getDepStream(depID)
		if stream == nil {
			mu.RLock()
			var rec *DeploymentRecord
			for i := range appState.Deployments {
				if appState.Deployments[i].ID == depID {
					cp := appState.Deployments[i]
					rec = &cp
					break
				}
			}
			mu.RUnlock()
			if rec == nil {
				http.Error(w, "Deployment not found", 404)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("Connection", "keep-alive")
			w.Header().Set("X-Accel-Buffering", "no")
			trimmed := strings.TrimRight(strings.ReplaceAll(rec.Log, "\r\n", "\n"), "\n")
			if trimmed != "" {
				for _, line := range strings.Split(trimmed, "\n") {
					fmt.Fprintf(w, "data: %s\n\n", strings.TrimRight(line, "\r"))
				}
			}
			if rec.Status != "building" {
				fmt.Fprintf(w, "event: done\ndata: %s\n\n", rec.Status)
			}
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
					fmt.Fprintf(w, "event: done\ndata: %s\n\n", stream.finalStatus())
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
		rec, err := startAsyncDeploy(matched.ID, "github-webhook", "")
		if err != nil {
			writeJSON(w, 404, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]any{"status": "queued", "deployment": rec})
	})

	log.Printf("NanoVercel DevOps Engine listening on %s", listenAddr)
	log.Fatal(http.ListenAndServe(listenAddr, mux))
}
