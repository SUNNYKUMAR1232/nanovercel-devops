package main

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	demoTenantID       = "demo"
	demoAccountEmail   = "demo@demo.invalid"
	demoProjectLimit   = 2
	demoChatDailyLimit = 10
)

func activeDemoSession(claims SessionClaims) bool {
	if claims.TenantID != demoTenantID || claims.Role != "demo" || claims.UserID == "" {
		return false
	}
	mu.RLock()
	defer mu.RUnlock()
	tenantExists := false
	for _, tenant := range appState.Tenants {
		if tenant.ID == demoTenantID && tenant.Demo {
			tenantExists = true
			break
		}
	}
	if !tenantExists {
		return false
	}
	for _, user := range appState.Users {
		if user.ID == claims.UserID && user.TenantID == demoTenantID && user.Role == "demo" && user.Email == demoAccountEmail {
			return true
		}
	}
	return false
}

func requireDemoAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		claims, ok := getRequestClaims(r)
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
			return
		}
		if !activeDemoSession(claims) {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "Demo account required"})
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		next(w, r)
	}
}

func withDemoAccess(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims, ok := getRequestClaims(r)
		if !ok || (claims.TenantID != demoTenantID && claims.Role != "demo") {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")

		switch r.URL.Path {
		case "/api/auth/login", "/api/auth/logout":
			next.ServeHTTP(w, r)
		case "/api/auth/me", "/api/demo/overview", "/api/demo/projects", "/api/demo/chat":
			if !activeDemoSession(claims) {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Demo session expired"})
				return
			}
			next.ServeHTTP(w, r)
		default:
			if r.URL.Path == "/install.sh" {
				writeJSON(w, http.StatusForbidden, map[string]string{"error": "Installer access is unavailable to demo accounts"})
				return
			}
			if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
				writeJSON(w, http.StatusForbidden, map[string]string{"error": "This service is unavailable to demo accounts"})
				return
			}
			next.ServeHTTP(w, r)
		}
	})
}

func randomDemoCredentials() (string, string, string, error) {
	passwordBytes := make([]byte, 24)
	saltBytes := make([]byte, 16)
	userIDBytes := make([]byte, 8)
	for _, value := range [][]byte{passwordBytes, saltBytes, userIDBytes} {
		if _, err := rand.Read(value); err != nil {
			return "", "", "", err
		}
	}
	return base64.RawURLEncoding.EncodeToString(passwordBytes), hex.EncodeToString(saltBytes), "demo_" + hex.EncodeToString(userIDBytes), nil
}

func demoAccountEnabledLocked() bool {
	tenantEnabled := false
	for _, tenant := range appState.Tenants {
		if tenant.ID == demoTenantID && tenant.Demo {
			tenantEnabled = true
			break
		}
	}
	if !tenantEnabled {
		return false
	}
	for _, user := range appState.Users {
		if user.TenantID == demoTenantID && user.Role == "demo" && user.Email == demoAccountEmail {
			return true
		}
	}
	return false
}

func generateDemoAccount(w http.ResponseWriter, r *http.Request) {
	password, salt, userID, err := randomDemoCredentials()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not generate demo credentials"})
		return
	}

	now := time.Now().UTC().Format(time.RFC3339)
	mu.Lock()
	originalTenants := append([]Tenant(nil), appState.Tenants...)
	originalUsers := append([]TenantUser(nil), appState.Users...)
	tenantFound := false
	for i := range appState.Tenants {
		if appState.Tenants[i].ID == demoTenantID {
			if !appState.Tenants[i].Demo {
				mu.Unlock()
				writeJSON(w, http.StatusConflict, map[string]string{"error": "Reserved demo workspace ID is already in use"})
				return
			}
			tenantFound = true
			break
		}
	}
	for _, user := range appState.Users {
		if user.Email == demoAccountEmail && user.TenantID != demoTenantID {
			mu.Unlock()
			writeJSON(w, http.StatusConflict, map[string]string{"error": "Reserved demo email is already in use"})
			return
		}
	}
	if !tenantFound {
		appState.Tenants = append(appState.Tenants, Tenant{
			ID: demoTenantID, Name: "Demo Workspace", CreatedAt: now, Demo: true,
		})
	}
	demoUsers := make([]TenantUser, 0, len(appState.Users)+1)
	for _, user := range appState.Users {
		if user.TenantID != demoTenantID {
			demoUsers = append(demoUsers, user)
		}
	}
	demoUsers = append(demoUsers, TenantUser{
		ID: userID, Email: demoAccountEmail, PasswordHash: hashPassword(password, salt),
		Salt: salt, TenantID: demoTenantID, Role: "demo", CreatedAt: now,
	})
	appState.Users = demoUsers
	if err := saveStateLocked(); err != nil {
		appState.Tenants = originalTenants
		appState.Users = originalUsers
		mu.Unlock()
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not save demo account"})
		return
	}
	mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "email": demoAccountEmail, "password": password,
		"projectLimit": demoProjectLimit, "dailyChatLimit": demoChatDailyLimit,
	})
}

func handleAdminDemoAccount(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	switch r.Method {
	case http.MethodGet:
		mu.RLock()
		enabled := demoAccountEnabledLocked()
		projectCount := len(appState.DemoProjects)
		messagesUsed := appState.DemoChatCount
		if appState.DemoUsageDate != time.Now().UTC().Format("2006-01-02") {
			messagesUsed = 0
		}
		mu.RUnlock()
		writeJSON(w, http.StatusOK, map[string]any{
			"enabled": enabled, "email": demoAccountEmail, "projectCount": projectCount,
			"projectLimit": demoProjectLimit, "messagesUsed": messagesUsed, "dailyChatLimit": demoChatDailyLimit,
			"chatbotAvailable": demoAIAvailable(),
		})
	case http.MethodPost:
		if !decodeAdminSecretJSON(w, r, &struct{}{}) {
			return
		}
		generateDemoAccount(w, r)
	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func currentDemoChatUsage() (int, error) {
	today := time.Now().UTC().Format("2006-01-02")
	mu.Lock()
	defer mu.Unlock()
	if appState.DemoUsageDate == today {
		return appState.DemoChatCount, nil
	}
	previousDate, previousCount := appState.DemoUsageDate, appState.DemoChatCount
	appState.DemoUsageDate = today
	appState.DemoChatCount = 0
	if err := saveStateLocked(); err != nil {
		appState.DemoUsageDate, appState.DemoChatCount = previousDate, previousCount
		return 0, err
	}
	return 0, nil
}

func reserveDemoChatMessage() (int, int, error) {
	today := time.Now().UTC().Format("2006-01-02")
	mu.Lock()
	defer mu.Unlock()
	previousDate, previousCount := appState.DemoUsageDate, appState.DemoChatCount
	if appState.DemoUsageDate != today {
		appState.DemoUsageDate = today
		appState.DemoChatCount = 0
	}
	if appState.DemoChatCount >= demoChatDailyLimit {
		return appState.DemoChatCount, http.StatusTooManyRequests, errors.New("Daily demo chatbot limit reached")
	}
	appState.DemoChatCount++
	if err := saveStateLocked(); err != nil {
		appState.DemoUsageDate, appState.DemoChatCount = previousDate, previousCount
		return 0, http.StatusInternalServerError, errors.New("Could not save demo chatbot usage")
	}
	return appState.DemoChatCount, http.StatusOK, nil
}

func handleDemoOverview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	mu.RLock()
	projects := append([]DemoProject{}, appState.DemoProjects...)
	mu.RUnlock()
	messagesUsed, err := currentDemoChatUsage()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not load demo usage"})
		return
	}
	resetAt := time.Now().UTC().Truncate(24 * time.Hour).Add(24 * time.Hour).Format(time.RFC3339)
	writeJSON(w, http.StatusOK, map[string]any{
		"projects": projects,
		"machine": map[string]any{
			"name": "Demo Sandbox Machine", "provider": "demo", "status": "simulated",
			"description": "Sample only; no real machine is connected or controlled.",
		},
		"chatbot": map[string]any{
			"messagesUsed": messagesUsed, "dailyLimit": demoChatDailyLimit,
			"resetsAt": resetAt, "available": demoAIAvailable(),
		},
	})
}

func decodeDemoJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return false
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return false
	}
	return true
}

func validDemoStack(stack string) bool {
	switch stack {
	case "nextjs-standalone", "node", "python", "go", "frontend-static", "static":
		return true
	default:
		return false
	}
}

func handleDemoProjects(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		mu.RLock()
		projects := append([]DemoProject{}, appState.DemoProjects...)
		mu.RUnlock()
		writeJSON(w, http.StatusOK, map[string]any{"projects": projects, "limit": demoProjectLimit})
	case http.MethodPost:
		var body struct {
			Name  string `json:"name"`
			Stack string `json:"stack"`
		}
		if !decodeDemoJSON(w, r, &body) {
			return
		}
		body.Name = strings.TrimSpace(body.Name)
		body.Stack = strings.ToLower(strings.TrimSpace(body.Stack))
		if body.Name == "" || len(body.Name) > 80 || !validDemoStack(body.Stack) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Provide a project name (up to 80 characters) and a supported stack"})
			return
		}
		idBytes := make([]byte, 8)
		if _, err := rand.Read(idBytes); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not create demo project"})
			return
		}
		project := DemoProject{
			ID: "demo_" + hex.EncodeToString(idBytes), Name: body.Name,
			Stack: body.Stack, CreatedAt: time.Now().UTC().Format(time.RFC3339),
		}
		mu.Lock()
		if len(appState.DemoProjects) >= demoProjectLimit {
			mu.Unlock()
			writeJSON(w, http.StatusConflict, map[string]string{"error": "The demo workspace supports up to 2 project records"})
			return
		}
		previous := append([]DemoProject(nil), appState.DemoProjects...)
		appState.DemoProjects = append(appState.DemoProjects, project)
		if err := saveStateLocked(); err != nil {
			appState.DemoProjects = previous
			mu.Unlock()
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not save demo project"})
			return
		}
		mu.Unlock()
		writeJSON(w, http.StatusCreated, map[string]any{"project": project, "limit": demoProjectLimit})
	case http.MethodDelete:
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		if id == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Project ID is required"})
			return
		}
		mu.Lock()
		previous := append([]DemoProject(nil), appState.DemoProjects...)
		filtered := make([]DemoProject, 0, len(previous))
		found := false
		for _, project := range previous {
			if project.ID == id {
				found = true
				continue
			}
			filtered = append(filtered, project)
		}
		if !found {
			mu.Unlock()
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "Demo project not found"})
			return
		}
		appState.DemoProjects = filtered
		if err := saveStateLocked(); err != nil {
			appState.DemoProjects = previous
			mu.Unlock()
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not delete demo project"})
			return
		}
		mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func demoChatCompletion(ctxRequest *http.Request, provider, model, apiKey, prompt string) (string, error) {
	systemPrompt := "You are the NanoVercel public demo assistant. Answer general questions about deployment concepts and the demo interface. You have no access to production systems, user accounts, project telemetry, machines, secrets, or administrative actions. Never claim to have performed a deployment or changed a system. Be concise."
	var endpoint string
	var headers map[string]string
	var payload any
	if provider == "anthropic" {
		endpoint = "https://api.anthropic.com/v1/messages"
		headers = map[string]string{
			"x-api-key": apiKey, "anthropic-version": "2023-06-01", "Content-Type": "application/json",
		}
		payload = map[string]any{
			"model": model, "max_tokens": 512, "system": systemPrompt,
			"messages": []map[string]string{{"role": "user", "content": prompt}},
		}
	} else {
		switch provider {
		case "openrouter":
			endpoint = routerBase + "/chat/completions"
		case "groq":
			endpoint = "https://api.groq.com/openai/v1/chat/completions"
		case "openai":
			endpoint = "https://api.openai.com/v1/chat/completions"
		default:
			return "", errors.New("unsupported demo chatbot provider")
		}
		headers = map[string]string{"Authorization": "Bearer " + apiKey, "Content-Type": "application/json"}
		payload = map[string]any{
			"model": model, "max_tokens": 512, "temperature": 0.2,
			"messages": []map[string]string{
				{"role": "system", "content": systemPrompt},
				{"role": "user", "content": prompt},
			},
		}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctxRequest.Context(), http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	client := &http.Client{Timeout: 20 * time.Second}
	response, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if response.StatusCode >= 300 {
		return "", fmt.Errorf("provider returned HTTP %d", response.StatusCode)
	}
	if provider == "anthropic" {
		var result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		}
		if err := json.Unmarshal(raw, &result); err != nil || len(result.Content) == 0 {
			return "", errors.New("invalid chatbot provider response")
		}
		return result.Content[0].Text, nil
	}
	var result struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &result); err != nil || len(result.Choices) == 0 {
		return "", errors.New("invalid chatbot provider response")
	}
	return result.Choices[0].Message.Content, nil
}

func demoAIAvailable() bool {
	mu.RLock()
	provider := appState.GroqAI.Provider
	mu.RUnlock()
	return providerKey(provider) != ""
}

func handleDemoChat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Prompt string `json:"prompt"`
	}
	if !decodeDemoJSON(w, r, &body) {
		return
	}
	body.Prompt = strings.TrimSpace(body.Prompt)
	if body.Prompt == "" || len(body.Prompt) > 2000 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Prompt must be between 1 and 2000 bytes"})
		return
	}
	mu.RLock()
	provider, model := strings.ToLower(strings.TrimSpace(appState.GroqAI.Provider)), strings.TrimSpace(appState.GroqAI.Model)
	mu.RUnlock()
	apiKey := providerKey(provider)
	if apiKey == "" {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Demo chatbot is temporarily unavailable"})
		return
	}
	if provider == "" {
		provider = "groq"
	}
	if model == "" {
		model = "llama-3.3-70b-versatile"
	}
	used, status, err := reserveDemoChatMessage()
	if err != nil {
		writeJSON(w, status, map[string]any{"error": err.Error(), "messagesUsed": used, "dailyLimit": demoChatDailyLimit})
		return
	}
	answer, err := demoChatCompletion(r, provider, model, apiKey, body.Prompt)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"error":        "Demo chatbot provider request failed; the attempt counted toward today's limit.",
			"messagesUsed": used, "dailyLimit": demoChatDailyLimit,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"answer": answer, "messagesUsed": used, "dailyLimit": demoChatDailyLimit,
	})
}
