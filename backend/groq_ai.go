package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

var groqKeyFile = envOr("NANOVERCEL_GROQ_KEY_FILE", filepath.Join(filepath.Dir(stateFile), "groq_api_key"))

func defaultGroqAIConfig() GroqAIConfig {
	return GroqAIConfig{Provider: "groq", Model: "llama-3.3-70b-versatile"}
}

func normalizeGroqAIConfig(cfg *GroqAIConfig) {
	p := strings.ToLower(strings.TrimSpace(cfg.Provider))
	if p == "gemini" {
		cfg.Provider = p
		cfg.Model = geminiModel()
		cfg.KeySet = geminiToken() != ""
		return
	}
	if p != "openrouter" && p != "openai" && p != "anthropic" && p != "groq" && p != "apinex" {
		p = "opencode"
	}
	cfg.Provider = p
	if strings.TrimSpace(cfg.Model) == "" || cfg.Model == "mixtral-8x7b-32768" {
		switch p {
		case "openrouter":
			cfg.Model = routerModel
		case "openai":
			cfg.Model = "gpt-4o"
		case "anthropic":
			cfg.Model = "claude-sonnet-4-5"
		case "groq":
			cfg.Model = "llama-3.3-70b-versatile"
		case "apinex":
			cfg.Model = "free/glm-5.3-flash"
		default:
			cfg.Model = "deepseek-v4.1-flash-free"
		}
	}
	cfg.KeySet = providerKey(p) != ""
}

func readGroqAPIKey() string {
	if env := strings.TrimSpace(os.Getenv("GROQ_API_KEY")); env != "" {
		return env
	}
	b, err := os.ReadFile(groqKeyFile)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

type AIAction struct {
	Action    string            `json:"action"`
	ProjectID string            `json:"projectId"`
	RepoURL   string            `json:"repoUrl,omitempty"`
	Name      string            `json:"name,omitempty"`
	Stack     string            `json:"stack,omitempty"`
	Port      int               `json:"port,omitempty"`
	EnvVars   map[string]string `json:"envVars,omitempty"`
	Label     string            `json:"label"`
}

func buildNanoVercelContextSummary() string {
	m := getSystemMetrics()
	mu.RLock()
	projs := append([]Project(nil), appState.Projects...)
	deps := append([]DeploymentRecord(nil), appState.Deployments...)
	incs := append([]IncidentRecord(nil), appState.Incidents...)
	md := appState.MainDomain
	mdSSL := appState.MainDomainSSL
	dnsAuto := appState.DNSAuto
	sec := appState.Security
	mu.RUnlock()

	healthSnaps := checkAllProjectsHealth(projs)
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("EC2 Host: %s (%s) | RAM: %d/%d MiB (%.0f%%) | Disk: %.0f%% | MainDomain: %s (SSL=%v) | AutoDNS: %v (%s)\n",
		m.Hostname, publicIP, m.MemUsedMB, m.MemTotalMB, m.MemPercent, m.DiskPctNum, md, mdSSL, dnsAuto.Enabled, dnsAuto.Provider))
	sb.WriteString(fmt.Sprintf("Security: RateLimit=%v (%d/min burst %d), Headers=%v, BlockedIPs=%d\n",
		sec.RateLimitEnabled, sec.RequestsPerMin, sec.BurstSize, sec.SecurityHeaders, len(sec.BlockedIPs)))

	sb.WriteString("Projects:\n")
	for i, p := range projs {
		h := healthSnaps[i]
		sb.WriteString(fmt.Sprintf("- %s (stack=%s, role=%s, port=%d, state=%s, http=%d, apiBackend=%s, host=%s)\n",
			p.ID, p.Stack, p.Role, p.Port, h.state, h.httpCode, p.ApiBackendID, p.Host))
	}
	if len(deps) > 0 {
		sb.WriteString("Recent Deployments:\n")
		limit := len(deps)
		if limit > 5 {
			limit = 5
		}
		for _, d := range deps[:limit] {
			tail := d.Log
			if len(tail) > 500 {
				tail = tail[len(tail)-500:]
			}
			sb.WriteString(fmt.Sprintf("- %s [%s] status=%s stage=%s\n", d.ProjectID, d.ID, d.Status, d.Stage))
			if d.Status == "failed" && tail != "" {
				sb.WriteString("  Log tail: " + strings.ReplaceAll(tail, "\n", " | ") + "\n")
			}
		}
	}
	if len(incs) > 0 {
		sb.WriteString("Recent Incidents:\n")
		limit := len(incs)
		if limit > 5 {
			limit = 5
		}
		for _, inc := range incs[:limit] {
			sb.WriteString(fmt.Sprintf("- %s: %s\n", inc.ProjectID, inc.Message))
		}
	}
	return sb.String()
}

func handleAIConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		mu.RLock()
		cfg := appState.GroqAI
		mu.RUnlock()
		normalizeGroqAIConfig(&cfg)
		writeJSON(w, http.StatusOK, map[string]any{"groqAi": cfg})

	case http.MethodPost:
		var body struct {
			Provider string `json:"provider"`
			ApiKey   string `json:"apiKey"`
			Model    string `json:"model"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
			return
		}
		body.Provider = strings.ToLower(strings.TrimSpace(body.Provider))
		mu.Lock()
		defer mu.Unlock()
		previous := appState.GroqAI
		if body.Provider == "" {
			body.Provider = previous.Provider
		}
		if body.Provider == "gemini" && (geminiToken() == "" || body.ApiKey != "") {
			writeJSON(w, 400, map[string]string{"error": "Set GEMINI_API_KEY on the Gemini service and configure matching NANOVERCEL_GEMINI_TOKEN values on both services. Do not submit a Gemini key in this form."})
			return
		}
		if body.Provider == "openrouter" && strings.TrimSpace(body.ApiKey) == "" && providerKey("openrouter") == "" {
			writeJSON(w, 400, map[string]string{"error": "Enter your OpenRouter API key or set OPENROUTER_API_KEY on the server."})
			return
		}
		if k := strings.TrimSpace(body.ApiKey); k != "" {
			path := groqKeyFile
			if body.Provider == "openrouter" {
				if strings.TrimSpace(os.Getenv("OPENROUTER_API_KEY")) != "" {
					writeJSON(w, 400, map[string]string{"error": "OPENROUTER_API_KEY is managed by the server."})
					return
				}
				path = routerKeyFile()
			}
			if err := writeAdminSecretFile(path, k); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to save AI API key: " + err.Error()})
				return
			}
		}
		if body.Provider != previous.Provider {
			appState.GroqAI.Model = ""
		}
		if p := strings.TrimSpace(body.Provider); p != "" {
			appState.GroqAI.Provider = p
		}
		if m := strings.TrimSpace(body.Model); m != "" {
			appState.GroqAI.Model = m
		}
		normalizeGroqAIConfig(&appState.GroqAI)
		cfg := appState.GroqAI
		if err := saveStateLocked(); err != nil {
			appState.GroqAI = previous
			writeJSON(w, 500, map[string]string{"error": "Could not save provider settings"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "groqAi": cfg})

	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

var validAIActions = map[string]bool{
	"restart_project":           true,
	"deploy_project":            true,
	"create_and_deploy_project": true,
	"set_env_and_deploy":        true,
	"fix_git_safe_dir":          true,
	"sync_caddy":                true,
	"cleanup_storage":           true,
	"sync_autodns":              true,
	"clear_lockouts":            true,
}

func sanitizeAIActions(actions []AIAction) []AIAction {
	if len(actions) == 0 {
		return []AIAction{}
	}
	out := make([]AIAction, 0, len(actions))
	for _, a := range actions {
		act := strings.TrimSpace(a.Action)
		if !validAIActions[act] {
			continue
		}
		a.Action = act
		if strings.TrimSpace(a.Label) == "" {
			a.Label = strings.ReplaceAll(act, "_", " ")
		}
		out = append(out, a)
	}
	return out
}

func extractChatJSON(content string) (string, []AIAction) {
	trimmed := strings.TrimSpace(content)
	if strings.HasPrefix(trimmed, "```") {
		if idx := strings.Index(trimmed, "\n"); idx != -1 {
			trimmed = trimmed[idx+1:]
		}
		if end := strings.LastIndex(trimmed, "```"); end != -1 {
			trimmed = trimmed[:end]
		}
		trimmed = strings.TrimSpace(trimmed)
	}
	var parsed struct {
		Answer  string     `json:"answer"`
		Actions []AIAction `json:"actions"`
	}
	if err := json.Unmarshal([]byte(trimmed), &parsed); err != nil {
		return content, []AIAction{}
	}
	return parsed.Answer, sanitizeAIActions(parsed.Actions)
}

func handleAIChat(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		MachineID string        `json:"machineId"`
		Prompt    string        `json:"prompt"`
		History   []ChatMessage `json:"history,omitempty"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10)).Decode(&body); err != nil || strings.TrimSpace(body.Prompt) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Prompt is required"})
		return
	}

	mu.RLock()
	cfg := appState.GroqAI
	mu.RUnlock()
	normalizeGroqAIConfig(&cfg)
	provider, model := cfg.Provider, cfg.Model
	if !cfg.KeySet {
		writeJSON(w, 400, map[string]string{"error": "Set an API key for the selected AI provider."})
		return
	}
	claims, ok := getRequestClaims(r)
	if !ok {
		w.WriteHeader(401)
		return
	}
	summary, ok := machineContext(claims, body.MachineID)
	if !ok {
		writeJSON(w, 404, map[string]string{"error": "Selected machine is unavailable."})
		return
	}
	if len(body.History) > 6 {
		body.History = body.History[len(body.History)-6:]
	}
	ragContext, ragSources := formatRAGContext(RetrieveRelevantDocs(body.Prompt, 3))
	if provider == "gemini" {
		if retry := geminiUsers.take(claims, time.Now()); retry > 0 {
			w.Header().Set("Retry-After", fmt.Sprint(int64((retry+time.Second-1)/time.Second)))
			writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "Gemini limit reached: 5 requests per rolling 24 hours."})
			return
		}
		chatGemini(w, r, body.Prompt, summary+"\n"+ragContext, body.History)
		return
	}
	apiKey := providerKey(provider)
	if provider == "openrouter" {
		streamOpenRouter(w, r, apiKey, model, body.Prompt, summary+"\n"+ragContext, body.History)
		return
	}

	sysPrompt := `You are NanoVercel AI, an expert DevOps & SRE assistant embedded inside the NanoVercel control plane.
Use the live server telemetry below to answer the user's question, help connect new projects, debug failed builds, and provide 1-click automated actions.
IMPORTANT: Never invent fake CLI commands like "nano create-project". Use NanoVercel's built-in actions!
Always respond in valid JSON with this exact schema:
{
  "answer": "Concise, actionable answer.",
  "actions": [
    {"action": "restart_project|deploy_project|create_and_deploy_project|set_env_and_deploy|fix_git_safe_dir|sync_caddy|cleanup_storage|sync_autodns|clear_lockouts", "projectId": "optional-id", "repoUrl": "for create_and_deploy_project", "name": "optional-name", "stack": "nextjs|node|python|go|frontend-static", "envVars": {"KEY": "VALUE"}, "label": "Short button label"}
  ]
}
If the user asks to deploy a GitHub repo URL that is not yet in Projects, include a "create_and_deploy_project" action.`

	sysPrompt += markdownGuidance + " Apply Markdown only inside the JSON answer string. Escape newlines and quotes for JSON. Do not fence the JSON object."
	ctxSummary := summary
	if body.MachineID == "" && claims.UserID == "admin" && claims.TenantID == "default" {
		ctxSummary = buildNanoVercelContextSummary()
	}
	userContent := "LIVE SERVER STATE:\n" + ctxSummary
	if ragContext != "" {
		userContent += "\n" + ragContext
	}
	userContent += "\nUSER QUESTION:\n" + body.Prompt

	// Trim history to last 6 messages for token efficiency
	hist := body.History
	if len(hist) > 6 {
		hist = hist[len(hist)-6:]
	}

	endpoint := "https://api.groq.com/openai/v1/chat/completions"
	if provider == "openai" {
		endpoint = "https://api.openai.com/v1/chat/completions"
	} else if provider == "opencode" {
		endpoint = "https://opencode.ai/inference/openai/v1/chat/completions"
	} else if provider == "apinex" {
		endpoint = "https://api.apinex.bond/v1/chat/completions"
	}

	var raw []byte
	var statusCode int
	client := &http.Client{Timeout: 25 * time.Second}

	if provider == "anthropic" {
		antMsgs := make([]map[string]string, 0, len(hist)+1)
		for _, h := range hist {
			role := strings.ToLower(strings.TrimSpace(h.Role))
			if (role == "user" || role == "assistant") && strings.TrimSpace(h.Content) != "" {
				antMsgs = append(antMsgs, map[string]string{"role": role, "content": h.Content})
			}
		}
		antMsgs = append(antMsgs, map[string]string{"role": "user", "content": userContent})

		reqPayload := map[string]any{
			"model":      model,
			"max_tokens": 1024,
			"system":     sysPrompt,
			"messages":   antMsgs,
		}
		b, _ := json.Marshal(reqPayload)
		req, _ := http.NewRequest(http.MethodPost, "https://api.anthropic.com/v1/messages", bytes.NewReader(b))
		req.Header.Set("x-api-key", apiKey)
		req.Header.Set("anthropic-version", "2023-06-01")
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "Anthropic API request failed: " + err.Error()})
			return
		}
		defer resp.Body.Close()
		statusCode = resp.StatusCode
		raw, _ = io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if statusCode >= 300 {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": fmt.Sprintf("Anthropic API HTTP %d: %s", statusCode, strings.TrimSpace(string(raw)))})
			return
		}
		var antResp struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		}
		if err := json.Unmarshal(raw, &antResp); err != nil || len(antResp.Content) == 0 {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "Invalid Anthropic response"})
			return
		}
		answer, actions := extractChatJSON(antResp.Content[0].Text)
		writeJSON(w, http.StatusOK, map[string]any{
			"answer":     answer,
			"actions":    actions,
			"model":      provider + "/" + model,
			"ragSources": ragSources,
			"latencyMs":  time.Since(start).Milliseconds(),
		})
		return
	}

	msgs := make([]map[string]string, 0, len(hist)+2)
	msgs = append(msgs, map[string]string{"role": "system", "content": sysPrompt})
	for _, h := range hist {
		role := strings.ToLower(strings.TrimSpace(h.Role))
		if (role == "user" || role == "assistant") && strings.TrimSpace(h.Content) != "" {
			msgs = append(msgs, map[string]string{"role": role, "content": h.Content})
		}
	}
	msgs = append(msgs, map[string]string{"role": "user", "content": userContent})

	reqPayload := map[string]any{
		"model":       model,
		"temperature": 0.2,
		"response_format": map[string]string{
			"type": "json_object",
		},
		"messages": msgs,
	}

	b, _ := json.Marshal(reqPayload)
	req, _ := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "AI API request failed: " + err.Error()})
		return
	}
	defer resp.Body.Close()
	raw, _ = io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": fmt.Sprintf("Groq API HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))})
		return
	}

	var groqResp struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &groqResp); err != nil || len(groqResp.Choices) == 0 {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "Invalid Groq response"})
		return
	}

	answer, actions := extractChatJSON(groqResp.Choices[0].Message.Content)
	writeJSON(w, http.StatusOK, map[string]any{
		"answer":     answer,
		"actions":    actions,
		"model":      model,
		"ragSources": ragSources,
		"latencyMs":  time.Since(start).Milliseconds(),
	})
}

func handleAIAutoFix(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body AIAction
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return
	}

	switch body.Action {
	case "restart_project":
		mu.RLock()
		var svc string
		for _, p := range appState.Projects {
			if p.ID == body.ProjectID {
				svc = p.ServiceName
				break
			}
		}
		mu.RUnlock()
		if svc == "" {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "Project not found"})
			return
		}
		if out, err := exec.Command("systemctl", "restart", svc).CombinedOutput(); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": fmt.Sprintf("restart failed: %v (%s)", err, string(out))})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Restarted " + body.ProjectID})

	case "deploy_project":
		rec, err := startAsyncDeploy(body.ProjectID, "groq-autofix", "")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":           true,
			"deploymentId": rec.ID,
			"projectId":    body.ProjectID,
			"message":      "Queued deploy " + rec.ID + " for " + body.ProjectID,
		})

	case "sync_caddy":
		mu.RLock()
		projs := append([]Project(nil), appState.Projects...)
		mu.RUnlock()
		if err := syncCaddyfile(projs); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Caddyfile synced and reloaded"})

	case "cleanup_storage":
		out := cleanupStorage()
		invalidateHostCaches()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Cleaned caches", "output": out})

	case "sync_autodns":
		n, err := syncAllAutoDNS()
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": fmt.Sprintf("Synced %d DNS records", n)})

	case "clear_lockouts":
		secEngine.mu.Lock()
		secEngine.loginFails = make(map[string]*loginTracker)
		secEngine.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Cleared login lockouts"})

	case "set_env_and_deploy":
		claims, ok := getRequestClaims(r)
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
			return
		}
		for key, value := range body.EnvVars {
			if !validEnvironmentVariableKey(strings.TrimSpace(key)) || strings.ContainsRune(value, 0) {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid environment variable"})
				return
			}
		}
		mu.Lock()
		idx := -1
		for i, p := range appState.Projects {
			if p.ID == body.ProjectID {
				if !tenantOwnsProject(claims, p) {
					mu.Unlock()
					writeJSON(w, http.StatusNotFound, map[string]string{"error": "Project not found"})
					return
				}
				idx = i
				break
			}
		}
		if idx == -1 {
			mu.Unlock()
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "Project not found"})
			return
		}
		oldEnvVars := cloneEnvironmentVariables(appState.Projects[idx].EnvVars)
		if appState.Projects[idx].EnvVars == nil {
			appState.Projects[idx].EnvVars = map[string]string{}
		}
		for k, v := range body.EnvVars {
			appState.Projects[idx].EnvVars[k] = v
		}
		if err := saveStateLocked(); err != nil {
			appState.Projects[idx].EnvVars = oldEnvVars
			mu.Unlock()
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not save project environment"})
			return
		}
		mu.Unlock()
		rec, err := startAsyncDeploy(body.ProjectID, "ai-env-fix", "")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":           true,
			"deploymentId": rec.ID,
			"projectId":    body.ProjectID,
			"message":      fmt.Sprintf("Updated env vars on %s & started deploy %s", body.ProjectID, rec.ID),
		})

	case "fix_git_safe_dir":
		if out, err := exec.Command("git", "config", "--system", "--add", "safe.directory", "*").CombinedOutput(); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": fmt.Sprintf("git config failed: %v (%s)", err, string(out))})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Added system-wide git safe.directory *"})

	case "create_and_deploy_project":
		repo := strings.TrimSpace(body.RepoURL)
		if repo == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "repoUrl is required"})
			return
		}
		name := strings.TrimSpace(body.Name)
		if name == "" {
			parts := strings.Split(strings.TrimSuffix(repo, ".git"), "/")
			name = parts[len(parts)-1]
		}
		id := newProjectID()
		stack := strings.TrimSpace(body.Stack)
		if stack == "" {
			stack = "node"
		}
		port := body.Port
		claims, ok := getRequestClaims(r)
		if !ok || claims.TenantID != "default" || claims.UserID != "admin" {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "Local AI deployment requires the control plane administrator"})
			return
		}
		mu.Lock()
		for _, ex := range appState.Projects {
			if ex.ID == id {
				mu.Unlock()
				writeJSON(w, http.StatusConflict, map[string]string{"error": "Project ID collision. Retry creation."})
				return
			}
		}
		if port <= 0 && !isStaticStack(stack) {
			used := map[int]bool{}
			for _, ex := range appState.Projects {
				used[ex.Port] = true
			}
			port = 3002
			for used[port] {
				port++
			}
		}
		var buildCmd, startCmd string
		if strings.EqualFold(stack, "go") {
			stack = "custom"
			buildCmd = "if ! command -v go >/dev/null 2>&1; then apt-get update -qq && apt-get install -y -qq golang-go; fi && GOCACHE=/tmp/go-build GOPATH=/tmp/go HOME=/root go build -o app-bin ."
			startCmd = fmt.Sprintf("/usr/bin/env PORT=%d NANOVERCEL_ADDR=127.0.0.1:%d NANOVERCEL_STATE=/tmp/%s-state.json /home/ubuntu/apps/%s/app-bin", port, port, id, id)
		}
		p := Project{
			ID:          id,
			TenantID:    claims.TenantID,
			OwnerUserID: claims.UserID,
			Name:        name,
			RepoURL:     repo,
			Branch:      "main",
			Stack:       stack,
			Role:        defaultRoleForStack(stack),
			Port:        port,
			AppDir:      "/home/ubuntu/apps/" + id,
			ServiceName: "nv-" + id,
			BuildCmd:    buildCmd,
			StartCmd:    startCmd,
			WebhookKey:  randomHex(12),
			EnvVars:     map[string]string{},
			AutoHeal:    true,
		}
		p.SubdomainLabel = allocateProjectLabel(p, appState.Projects)
		appState.Projects = append(appState.Projects, p)
		projs := append([]Project(nil), appState.Projects...)
		hasMain := sanitizeDomain(appState.MainDomain) != ""
		_ = saveStateLocked()
		mu.Unlock()
		if hasMain {
			_ = syncCaddyfile(projs)
		}
		go autoProvisionProjectDNS(p.ID)
		go autoRegisterProjectWebhook(p)
		rec, err := startAsyncDeploy(p.ID, "ai-assistant", "")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":           true,
			"deploymentId": rec.ID,
			"projectId":    p.ID,
			"message":      fmt.Sprintf("Created %s (port %d) & started deploy %s", p.ID, p.Port, rec.ID),
		})

	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Unknown autofix action: " + body.Action})
	}
}

func handleAIModels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Provider string `json:"provider"`
		ApiKey   string `json:"apiKey"`
	}
	if r.Method == http.MethodPost {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	provider := strings.ToLower(strings.TrimSpace(body.Provider))
	if provider == "" {
		provider = strings.ToLower(strings.TrimSpace(r.URL.Query().Get("provider")))
	}
	if provider == "" {
		mu.RLock()
		provider = appState.GroqAI.Provider
		mu.RUnlock()
	}
	if provider == "" {
		provider = "groq"
	}

	if provider == "gemini" {
		writeJSON(w, 200, map[string][]string{"models": {geminiModel()}})
		return
	}
	defaultModels := map[string][]string{
		"openrouter": {routerModel},
		"groq":       {"openai/gpt-oss-120b", "openai/gpt-oss-20b", "qwen/qwen3.8-27b", "llama-3.3-70b-versatile"},
		"apinex":     {"free/glm-5.3-flash"},
		"opencode":   {"deepseek-v4.1-flash-free", "kimi-k3", "mimo-v2.6-flash-free", "claude-sonnet-4-5", "gpt-5"},
		"openai":     {"gpt-4o", "gpt-4o-mini", "o3-mini"},
		"anthropic":  {"claude-sonnet-4-5", "claude-opus-4-1", "claude-haiku-4-5"},
	}

	if provider == "anthropic" {
		writeJSON(w, http.StatusOK, map[string]any{
			"provider": provider,
			"live":     false,
			"models":   defaultModels["anthropic"],
		})
		return
	}

	apiKey := strings.TrimSpace(body.ApiKey)
	if apiKey == "" {
		mu.RLock()
		savedProvider := appState.GroqAI.Provider
		mu.RUnlock()
		if savedProvider == provider {
			apiKey = providerKey(provider)
		}
	}
	if apiKey == "" && provider != "openrouter" {
		writeJSON(w, http.StatusOK, map[string]any{
			"provider": provider,
			"live":     false,
			"models":   defaultModels[provider],
		})
		return
	}

	url := "https://api.groq.com/openai/v1/models"
	if provider == "openrouter" {
		url = routerBase + "/models"
	}
	if provider == "openai" {
		url = "https://api.openai.com/v1/models"
	} else if provider == "opencode" {
		url = "https://opencode.ai/inference/openai/v1/models"
	} else if provider == "apinex" {
		url = "https://api.apinex.bond/v1/models"
	}
	req, _ := http.NewRequestWithContext(r.Context(), http.MethodGet, url, nil)
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "Failed to fetch live models: " + err.Error()})
		return
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if resp.StatusCode >= 300 {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": fmt.Sprintf("Models API HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))})
		return
	}

	var parsed struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "Invalid models response"})
		return
	}

	models := make([]string, 0, len(parsed.Data))
	for _, item := range parsed.Data {
		id := strings.TrimSpace(item.ID)
		if id == "" {
			continue
		}
		low := strings.ToLower(id)
		if strings.Contains(low, "whisper") || strings.Contains(low, "tts") || strings.Contains(low, "guard") {
			continue
		}
		if provider == "openai" && !(strings.HasPrefix(low, "gpt-") || strings.HasPrefix(low, "o1") || strings.HasPrefix(low, "o3") || strings.HasPrefix(low, "o4")) {
			continue
		}
		models = append(models, id)
	}
	sort.Strings(models)
	if provider == "openrouter" {
		for i, id := range models {
			if id == routerModel {
				models = append(models[:i], models[i+1:]...)
				break
			}
		}
		models = append([]string{routerModel}, models...)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"provider": provider,
		"live":     true,
		"models":   models,
	})
}

func geminiToken() string { return strings.TrimSpace(os.Getenv("NANOVERCEL_GEMINI_TOKEN")) }
func geminiModel() string { return envOr("GEMINI_MODEL", "gemini-3.1-flash-lite") }

func chatGemini(w http.ResponseWriter, r *http.Request, prompt, summary string, history []ChatMessage) {
	var contents []map[string]any
	add := func(role, text string) {
		contents = append(contents, map[string]any{"role": role, "parts": []map[string]string{{"text": text}}})
	}
	for _, m := range history {
		if m.Content == "" {
			continue
		}
		switch m.Role {
		case "assistant":
			add("model", m.Content)
		case "user":
			add("user", m.Content)
		}
	}
	add("user", "Machine data:\n"+summary+"\nUser request:\n"+prompt)
	payload, _ := json.Marshal(map[string]any{"model": geminiModel(), "system": routerInstructions + markdownGuidance, "contents": contents})
	req, err := http.NewRequestWithContext(r.Context(), "POST", "http://127.0.0.1:8796/chat", bytes.NewReader(payload))
	if err != nil {
		w.WriteHeader(500)
		return
	}
	req.Header.Set("Authorization", "Bearer "+geminiToken())
	req.Header.Set("Content-Type", "application/json")
	res, err := (&http.Client{Timeout: 100 * time.Second}).Do(req)
	if err != nil {
		writeJSON(w, 502, map[string]string{"error": "Gemini service unavailable."})
		return
	}
	defer res.Body.Close()
	if retry := res.Header.Get("Retry-After"); retry != "" {
		w.Header().Set("Retry-After", retry)
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", res.Header.Get("Content-Type"))
	w.WriteHeader(res.StatusCode)
	_, _ = io.Copy(w, res.Body)
}
