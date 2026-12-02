package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"
)

var groqKeyFile = envOr("NANOVERCEL_GROQ_KEY_FILE", "/var/lib/nanovercel/groq_api_key")

func defaultGroqAIConfig() GroqAIConfig {
	return GroqAIConfig{Model: "llama-3.3-70b-versatile"}
}

func normalizeGroqAIConfig(cfg *GroqAIConfig) {
	if strings.TrimSpace(cfg.Model) == "" {
		cfg.Model = "llama-3.3-70b-versatile"
	}
	cfg.KeySet = readGroqAPIKey() != ""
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
	Action    string `json:"action"`    // restart_project | deploy_project | toggle_autoheal | sync_caddy | cleanup_storage | sync_autodns | clear_lockouts
	ProjectID string `json:"projectId"` // optional
	Label     string `json:"label"`     // button text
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
			ApiKey string `json:"apiKey"`
			Model  string `json:"model"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
			return
		}
		if k := strings.TrimSpace(body.ApiKey); k != "" {
			if err := os.WriteFile(groqKeyFile, []byte(k), 0o600); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to save Groq API key: " + err.Error()})
				return
			}
		}
		mu.Lock()
		if m := strings.TrimSpace(body.Model); m != "" {
			appState.GroqAI.Model = m
		}
		normalizeGroqAIConfig(&appState.GroqAI)
		cfg := appState.GroqAI
		_ = saveStateLocked()
		mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "groqAi": cfg})

	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func handleAIChat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Prompt string `json:"prompt"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Prompt) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Prompt is required"})
		return
	}

	apiKey := readGroqAPIKey()
	if apiKey == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Groq API key not configured. Paste your gsk_... key above first."})
		return
	}

	mu.RLock()
	model := appState.GroqAI.Model
	mu.RUnlock()
	if model == "" {
		model = "llama-3.3-70b-versatile"
	}

	sysPrompt := `You are NanoVercel AI, an expert DevOps & SRE assistant embedded inside the NanoVercel control plane.
Use the live server telemetry below to answer the user's question, help connect new projects (Next.js, Node, Python/FastAPI, Static), debug failed builds, and suggest safe automated fixes.
Always respond in valid JSON with this exact schema:
{
  "answer": "Concise, actionable markdown/plain-text answer.",
  "actions": [
    {"action": "restart_project|deploy_project|sync_caddy|cleanup_storage|sync_autodns|clear_lockouts", "projectId": "optional-project-id", "label": "Short button label"}
  ]
}
Only include actions that are genuinely helpful for the user's request.`

	ctxSummary := buildNanoVercelContextSummary()
	reqPayload := map[string]any{
		"model":       model,
		"temperature": 0.2,
		"response_format": map[string]string{
			"type": "json_object",
		},
		"messages": []map[string]string{
			{"role": "system", "content": sysPrompt},
			{"role": "user", "content": "LIVE SERVER STATE:\n" + ctxSummary + "\nUSER QUESTION:\n" + body.Prompt},
		},
	}

	b, _ := json.Marshal(reqPayload)
	req, _ := http.NewRequest(http.MethodPost, "https://api.groq.com/openai/v1/chat/completions", bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 25 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "Groq API request failed: " + err.Error()})
		return
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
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

	content := strings.TrimSpace(groqResp.Choices[0].Message.Content)
	var parsed struct {
		Answer  string     `json:"answer"`
		Actions []AIAction `json:"actions"`
	}
	if err := json.Unmarshal([]byte(content), &parsed); err != nil {
		parsed.Answer = content
		parsed.Actions = []AIAction{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"answer":  parsed.Answer,
		"actions": parsed.Actions,
		"model":   model,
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
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Queued deploy " + rec.ID + " for " + body.ProjectID})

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

	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Unknown autofix action: " + body.Action})
	}
}
