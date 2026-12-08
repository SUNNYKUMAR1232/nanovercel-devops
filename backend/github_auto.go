package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"
)

var githubTokenFile = envOr("NANOVERCEL_GITHUB_TOKEN_FILE", "/var/lib/nanovercel/github_token")
var githubAPIBaseURL = "https://api.github.com"

func defaultGitHubConfig() GitHubConfig {
	return GitHubConfig{AutoWebhook: true}
}

func normalizeGitHubConfig(cfg *GitHubConfig) {
	cfg.TokenSet = readGitHubToken() != ""
}

func readGitHubToken() string {
	if env := strings.TrimSpace(os.Getenv("GITHUB_TOKEN")); env != "" {
		return env
	}
	b, err := os.ReadFile(githubTokenFile)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func validateGitHubToken(ctx context.Context, token string) (int, error) {
	if strings.TrimSpace(token) == "" {
		return http.StatusBadRequest, fmt.Errorf("GitHub token is required")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(githubAPIBaseURL, "/")+"/user", nil)
	if err != nil {
		return http.StatusInternalServerError, fmt.Errorf("could not validate GitHub token")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")

	client := &http.Client{Timeout: 12 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return http.StatusBadGateway, fmt.Errorf("could not reach GitHub to validate token")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return http.StatusUnauthorized, fmt.Errorf("GitHub rejected the token")
	}
	if resp.StatusCode >= 300 {
		return http.StatusBadGateway, fmt.Errorf("GitHub token validation failed (HTTP %d)", resp.StatusCode)
	}
	return http.StatusOK, nil
}

func parseGitHubOwnerRepo(repoURL string) (string, string, bool) {
	u := strings.TrimSpace(repoURL)
	u = strings.TrimSuffix(u, ".git")
	if strings.HasPrefix(u, "https://github.com/") {
		parts := strings.Split(strings.TrimPrefix(u, "https://github.com/"), "/")
		if len(parts) >= 2 && parts[0] != "" && parts[1] != "" {
			return parts[0], parts[1], true
		}
	}
	if strings.HasPrefix(u, "git@github.com:") {
		parts := strings.Split(strings.TrimPrefix(u, "git@github.com:"), "/")
		if len(parts) >= 2 && parts[0] != "" && parts[1] != "" {
			return parts[0], parts[1], true
		}
	}
	return "", "", false
}

func projectWebhookURL(p Project, mainDomain string, mainSSL bool) string {
	md := sanitizeDomain(mainDomain)
	if isValidDomain(md) {
		scheme := "http"
		if mainSSL {
			scheme = "https"
		}
		return fmt.Sprintf("%s://%s/api/webhook/%s?key=%s", scheme, md, p.ID, p.WebhookKey)
	}
	return fmt.Sprintf("http://%s/api/webhook/%s?key=%s", publicIP, p.ID, p.WebhookKey)
}

func ensureGitHubWebhook(p Project) error {
	tok := readGitHubToken()
	if tok == "" {
		return fmt.Errorf("GitHub token not configured")
	}
	owner, repo, ok := parseGitHubOwnerRepo(p.RepoURL)
	if !ok {
		return fmt.Errorf("not a GitHub repository: %s", p.RepoURL)
	}
	mu.RLock()
	md := appState.MainDomain
	ssl := appState.MainDomainSSL
	mu.RUnlock()
	hookURL := projectWebhookURL(p, md, ssl)

	client := &http.Client{Timeout: 12 * time.Second}
	listURL := fmt.Sprintf("https://api.github.com/repos/%s/%s/hooks", owner, repo)
	req, _ := http.NewRequest(http.MethodGet, listURL, nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	if resp.StatusCode < 300 {
		var hooks []struct {
			Config struct {
				URL string `json:"url"`
			} `json:"config"`
		}
		if json.Unmarshal(raw, &hooks) == nil {
			for _, h := range hooks {
				if h.Config.URL == hookURL {
					return nil
				}
			}
		}
	}

	payload := map[string]any{
		"name":   "web",
		"active": true,
		"events": []string{"push"},
		"config": map[string]any{
			"url":          hookURL,
			"content_type": "json",
			"insecure_ssl": "0",
		},
	}
	b, _ := json.Marshal(payload)
	postReq, _ := http.NewRequest(http.MethodPost, listURL, bytes.NewReader(b))
	postReq.Header.Set("Authorization", "Bearer "+tok)
	postReq.Header.Set("Accept", "application/vnd.github+json")
	postReq.Header.Set("Content-Type", "application/json")
	postResp, err := client.Do(postReq)
	if err != nil {
		return err
	}
	defer postResp.Body.Close()
	if postResp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(io.LimitReader(postResp.Body, 1<<16))
		return fmt.Errorf("GitHub hook HTTP %d: %s", postResp.StatusCode, strings.TrimSpace(string(errBody)))
	}
	return nil
}

func autoRegisterProjectWebhook(p Project) {
	mu.RLock()
	auto := appState.GitHub.AutoWebhook
	mu.RUnlock()
	if !auto || readGitHubToken() == "" {
		return
	}
	_ = ensureGitHubWebhook(p)
}

func handleGitHubConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		mu.RLock()
		cfg := appState.GitHub
		mu.RUnlock()
		normalizeGitHubConfig(&cfg)
		writeJSON(w, http.StatusOK, map[string]any{"github": cfg})

	case http.MethodPost:
		var body struct {
			Token       string `json:"token"`
			AutoWebhook *bool  `json:"autoWebhook"`
			SyncAll     bool   `json:"syncAll"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
			return
		}
		if t := strings.TrimSpace(body.Token); t != "" {
			if status, err := validateGitHubToken(r.Context(), t); err != nil {
				writeJSON(w, status, map[string]string{"error": err.Error()})
				return
			}
			if err := os.WriteFile(githubTokenFile, []byte(t), 0o600); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
				return
			}
		}
		mu.Lock()
		if body.AutoWebhook != nil {
			appState.GitHub.AutoWebhook = *body.AutoWebhook
		}
		normalizeGitHubConfig(&appState.GitHub)
		cfg := appState.GitHub
		projs := append([]Project(nil), appState.Projects...)
		_ = saveStateLocked()
		mu.Unlock()

		synced := 0
		var errs []string
		if body.SyncAll && cfg.TokenSet {
			for _, p := range projs {
				if err := ensureGitHubWebhook(p); err != nil {
					errs = append(errs, p.ID+": "+err.Error())
				} else {
					synced++
				}
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"github": cfg,
			"synced": synced,
			"errors": errs,
		})

	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func handleGitHubOAuthStart(w http.ResponseWriter, r *http.Request) {
	cid := strings.TrimSpace(os.Getenv("GITHUB_CLIENT_ID"))
	if cid == "" {
		http.Error(w, "GitHub OAuth is not configured yet (set GITHUB_CLIENT_ID & GITHUB_CLIENT_SECRET on EC2)", http.StatusBadRequest)
		return
	}
	scheme := "https"
	if r.TLS == nil && !strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "http"
	}
	redirectURI := fmt.Sprintf("%s://%s/api/auth/github/callback", scheme, r.Host)
	authURL := fmt.Sprintf("https://github.com/login/oauth/authorize?client_id=%s&scope=repo,admin:repo_hook&redirect_uri=%s", cid, redirectURI)
	http.Redirect(w, r, authURL, http.StatusFound)
}

func handleGitHubOAuthCallback(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimSpace(r.URL.Query().Get("code"))
	cid := strings.TrimSpace(os.Getenv("GITHUB_CLIENT_ID"))
	csec := strings.TrimSpace(os.Getenv("GITHUB_CLIENT_SECRET"))
	if code == "" || cid == "" || csec == "" {
		http.Error(w, "Missing GitHub OAuth code or credentials", http.StatusBadRequest)
		return
	}

	payload, _ := json.Marshal(map[string]string{
		"client_id":     cid,
		"client_secret": csec,
		"code":          code,
	})
	req, _ := http.NewRequest(http.MethodPost, "https://github.com/login/oauth/access_token", bytes.NewReader(payload))
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 12 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		http.Error(w, "GitHub OAuth exchange failed: "+err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	var tokRes struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
	}
	_ = json.Unmarshal(raw, &tokRes)
	if tokRes.AccessToken == "" {
		http.Error(w, "GitHub OAuth failed: "+tokRes.Error, http.StatusUnauthorized)
		return
	}

	_ = os.WriteFile(githubTokenFile, []byte(tokRes.AccessToken), 0o600)
	mu.Lock()
	appState.GitHub.TokenSet = true
	appState.GitHub.AutoWebhook = true
	_ = saveStateLocked()
	mu.Unlock()

	setSessionCookie(w, r, SessionClaims{
		UserID:   "github",
		Email:    "github",
		TenantID: "default",
		Role:     "owner",
	})
	http.Redirect(w, r, "/", http.StatusFound)
}

func handleGitHubRepos(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	tok := readGitHubToken()
	if tok == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "GitHub not connected yet. Sign in with GitHub or add your token in Connect GitHub."})
		return
	}
	reposURL := strings.TrimRight(githubAPIBaseURL, "/") + "/user/repos?sort=updated&per_page=100&affiliation=owner,collaborator,organization_member"
	req, _ := http.NewRequest(http.MethodGet, reposURL, nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Accept", "application/vnd.github+json")
	client := &http.Client{Timeout: 12 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "GitHub API failed: " + err.Error()})
		return
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "GitHub rejected the saved token"})
		return
	}
	if resp.StatusCode >= 300 {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": fmt.Sprintf("GitHub API HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))})
		return
	}
	var ghRepos []struct {
		Name          string `json:"name"`
		FullName      string `json:"full_name"`
		CloneURL      string `json:"clone_url"`
		DefaultBranch string `json:"default_branch"`
		Private       bool   `json:"private"`
		Language      string `json:"language"`
		UpdatedAt     string `json:"updated_at"`
	}
	if err := json.Unmarshal(raw, &ghRepos); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "Invalid GitHub repos response"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"repos": ghRepos})
}

func startGitHubBranchPoller() {
	go func() {
		time.Sleep(15 * time.Second)
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		lastTriggered := map[string]string{}
		for range ticker.C {
			mu.RLock()
			projs := append([]Project(nil), appState.Projects...)
			building := map[string]bool{}
			recentAttempt := map[string]bool{}
			cutoff := time.Now().Add(-10 * time.Minute)
			for _, d := range appState.Deployments {
				if d.Status == "building" {
					building[d.ProjectID] = true
				}
				if d.Trigger == "auto-main-sync" {
					if t, err := time.Parse(time.RFC3339, d.StartedAt); err == nil && t.After(cutoff) {
						recentAttempt[d.ProjectID] = true
					}
				}
			}
			mu.RUnlock()
			for _, p := range projs {
				if strings.TrimSpace(p.RepoURL) == "" || strings.TrimSpace(p.LastCommit) == "" || !autoDeployEnabled(p) {
					continue
				}
				if p.LastStatus == "building" || building[p.ID] || recentAttempt[p.ID] {
					continue
				}
				branch := strings.TrimSpace(p.Branch)
				if branch == "" {
					branch = "main"
				}
				if !validGitBranchName(branch) {
					continue
				}
				out, err := exec.Command("git", "ls-remote", p.RepoURL, "refs/heads/"+branch).Output()
				if err != nil {
					continue
				}
				fields := strings.Fields(string(out))
				if len(fields) == 0 || len(fields[0]) < 7 {
					continue
				}
				remoteCommit := fields[0]
				if !validGitCommit(remoteCommit) {
					continue
				}
				remoteShort := remoteCommit[:7]
				if remoteShort != p.LastCommit && lastTriggered[p.ID] != remoteShort {
					lastTriggered[p.ID] = remoteShort
					_, _ = startAsyncDeploy(p.ID, "auto-main-sync", remoteCommit)
				}
			}
		}
	}()
}
