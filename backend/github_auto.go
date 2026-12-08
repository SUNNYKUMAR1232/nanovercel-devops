package main

import (
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const githubOAuthStateCookie = "nv_github_oauth_state"

var githubTokenFile = envOr("NANOVERCEL_GITHUB_TOKEN_FILE", "/var/lib/nanovercel/github_token")
var githubOAuthTokenFile = envOr("NANOVERCEL_GITHUB_OAUTH_TOKEN_FILE", filepath.Join(filepath.Dir(githubTokenFile), "github_oauth_token"))

func githubOAuthConfigured() bool {
	return strings.TrimSpace(os.Getenv("GITHUB_CLIENT_ID")) != "" &&
		strings.TrimSpace(os.Getenv("GITHUB_CLIENT_SECRET")) != ""
}

func githubOAuthRedirectURI(r *http.Request) string {
	if redirectURI := strings.TrimSpace(os.Getenv("GITHUB_OAUTH_REDIRECT_URL")); redirectURI != "" {
		return redirectURI
	}
	scheme := "https"
	if r.TLS == nil && !strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "http"
	}
	return fmt.Sprintf("%s://%s/api/auth/github/callback", scheme, r.Host)
}

func setGitHubOAuthStateCookie(w http.ResponseWriter, r *http.Request, state string, maxAge int) {
	secure := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     githubOAuthStateCookie,
		Value:    state,
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   maxAge,
	})
}

func redirectGitHubOAuthResult(w http.ResponseWriter, r *http.Request, result string) {
	http.Redirect(w, r, "/?github="+url.QueryEscape(result)+"#/settings", http.StatusFound)
}

func defaultGitHubConfig() GitHubConfig {
	return GitHubConfig{AutoWebhook: true}
}

func normalizeGitHubConfig(cfg *GitHubConfig) {
	cfg.TokenSet = readGitHubToken() != ""
}

func readGitHubToken() string {
	if token := readGitHubTokenFile(githubOAuthTokenFile); token != "" {
		return token
	}
	if env := strings.TrimSpace(os.Getenv("GITHUB_TOKEN")); env != "" {
		return env
	}
	return readGitHubTokenFile(githubTokenFile)
}

func readGitHubTokenFile(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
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
		writeJSON(w, http.StatusOK, map[string]any{
			"github":          cfg,
			"oauthConfigured": githubOAuthConfigured(),
		})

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
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	cid := strings.TrimSpace(os.Getenv("GITHUB_CLIENT_ID"))
	csec := strings.TrimSpace(os.Getenv("GITHUB_CLIENT_SECRET"))
	if cid == "" || csec == "" {
		http.Error(w, "GitHub OAuth is not configured yet (set GITHUB_CLIENT_ID and GITHUB_CLIENT_SECRET on the server)", http.StatusServiceUnavailable)
		return
	}
	var stateBytes [32]byte
	if _, err := rand.Read(stateBytes[:]); err != nil {
		http.Error(w, "Could not create GitHub authorization state", http.StatusInternalServerError)
		return
	}
	state := hex.EncodeToString(stateBytes[:])
	setGitHubOAuthStateCookie(w, r, state, 600)
	query := url.Values{
		"client_id":    {cid},
		"redirect_uri": {githubOAuthRedirectURI(r)},
		"scope":        {"repo,admin:repo_hook"},
		"state":        {state},
	}
	http.Redirect(w, r, "https://github.com/login/oauth/authorize?"+query.Encode(), http.StatusFound)
}

func handleGitHubOAuthCallback(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	stateCookie, cookieErr := r.Cookie(githubOAuthStateCookie)
	state := r.URL.Query().Get("state")
	setGitHubOAuthStateCookie(w, r, "", -1)
	if cookieErr != nil || state == "" || subtle.ConstantTimeCompare([]byte(stateCookie.Value), []byte(state)) != 1 {
		http.Error(w, "Invalid GitHub authorization state; please try again", http.StatusBadRequest)
		return
	}
	if r.URL.Query().Get("error") != "" {
		redirectGitHubOAuthResult(w, r, "denied")
		return
	}

	code := strings.TrimSpace(r.URL.Query().Get("code"))
	cid := strings.TrimSpace(os.Getenv("GITHUB_CLIENT_ID"))
	csec := strings.TrimSpace(os.Getenv("GITHUB_CLIENT_SECRET"))
	if code == "" || cid == "" || csec == "" {
		http.Error(w, "GitHub authorization code or server credentials are missing", http.StatusBadRequest)
		return
	}

	payload, _ := json.Marshal(map[string]string{
		"client_id":     cid,
		"client_secret": csec,
		"code":          code,
		"redirect_uri":  githubOAuthRedirectURI(r),
	})
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, "https://github.com/login/oauth/access_token", bytes.NewReader(payload))
	if err != nil {
		http.Error(w, "Could not create GitHub token request", http.StatusInternalServerError)
		return
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 12 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		http.Error(w, "GitHub OAuth exchange failed", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		http.Error(w, "GitHub rejected the OAuth token exchange", http.StatusBadGateway)
		return
	}
	var tokRes struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&tokRes); err != nil {
		http.Error(w, "GitHub returned an invalid token response", http.StatusBadGateway)
		return
	}
	if tokRes.AccessToken == "" {
		http.Error(w, "GitHub OAuth token response did not contain an access token", http.StatusUnauthorized)
		return
	}
	if err := os.MkdirAll(filepath.Dir(githubOAuthTokenFile), 0o700); err != nil {
		http.Error(w, "Could not create GitHub credential storage", http.StatusInternalServerError)
		return
	}
	if err := os.WriteFile(githubOAuthTokenFile, []byte(tokRes.AccessToken), 0o600); err != nil {
		http.Error(w, "Could not save GitHub authorization", http.StatusInternalServerError)
		return
	}
	if err := os.Chmod(githubOAuthTokenFile, 0o600); err != nil {
		http.Error(w, "Could not secure GitHub authorization storage", http.StatusInternalServerError)
		return
	}

	mu.Lock()
	oldConfig := appState.GitHub
	appState.GitHub.TokenSet = true
	appState.GitHub.AutoWebhook = true
	if err := saveStateLocked(); err != nil {
		appState.GitHub = oldConfig
		mu.Unlock()
		http.Error(w, "Could not save GitHub integration settings", http.StatusInternalServerError)
		return
	}
	mu.Unlock()
	redirectGitHubOAuthResult(w, r, "connected")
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
	req, _ := http.NewRequest(http.MethodGet, "https://api.github.com/user/repos?sort=updated&per_page=100&affiliation=owner,collaborator,organization_member", nil)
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
