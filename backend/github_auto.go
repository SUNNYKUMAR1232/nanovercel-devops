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
	_, tok := projectGithub(p)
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
	listURL := fmt.Sprintf("%s/repos/%s/%s/hooks", githubAPIBaseURL, owner, repo)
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

func projectWebhookEnabled(p Project, accountDefault bool) bool {
	if p.AutoWebhook != nil {
		return *p.AutoWebhook
	}
	return accountDefault
}

func autoRegisterProjectWebhook(p Project) {
	link, tok := projectGithub(p)
	if !projectWebhookEnabled(p, link.AutoWebhook) || tok == "" {
		return
	}
	_ = ensureGitHubWebhook(p)
}

func handleGitHubConfig(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	c, ok := getRequestClaims(r)
	if !ok {
		w.WriteHeader(401)
		return
	}
	switch r.Method {
	case "GET":
	case "POST", "DELETE":
		var body struct {
			Token       string
			AutoWebhook *bool
		}
		if r.Method == "POST" {
			if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&body) != nil {
				w.WriteHeader(400)
				return
			}
			body.Token = strings.TrimSpace(body.Token)
			if body.Token != "" {
				if status, err := validateGitHubToken(r.Context(), body.Token); err != nil {
					writeJSON(w, status, map[string]string{"error": err.Error()})
					return
				}
			}
		}
		mu.Lock()
		link := appState.GitHubLinks[githubKey(c)]
		var err error
		if r.Method == "DELETE" {
			// Keep the immutable login ID for OAuth-only accounts so they can return.
			if !strings.HasPrefix(c.Email, "github:") || strings.Contains(c.Email, "@") {
				link = githubLink{}
			}
			link.AutoWebhook = false
			link.RepositoryID = 0
			link.RepositoryOnly = false
			link.Login = ""
			err = saveGithubLinkLocked(c, link, "")
		} else if body.Token != "" {
			if body.AutoWebhook != nil {
				link.AutoWebhook = *body.AutoWebhook
			}
			link.Login = ""
			link.RepositoryID = 0
			link.RepositoryOnly = true
			err = saveGithubLinkLocked(c, link, body.Token)
		} else if body.AutoWebhook != nil && len(link.Encrypted) > 0 {
			old := link
			link.AutoWebhook = *body.AutoWebhook
			appState.GitHubLinks[githubKey(c)] = link
			err = saveStateLocked()
			if err != nil {
				appState.GitHubLinks[githubKey(c)] = old
			}
		} else {
			mu.Unlock()
			writeJSON(w, 400, map[string]string{"error": "Connect GitHub first"})
			return
		}
		mu.Unlock()
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "Could not save GitHub connection"})
			return
		}
	default:
		w.WriteHeader(405)
		return
	}
	link, tok := githubConnection(c)
	profileLogin := link.Login
	if link.RepositoryOnly && link.RepositoryID != link.Subject {
		profileLogin = ""
	}
	writeJSON(w, 200, map[string]any{"github": GitHubConfig{TokenSet: tok != "", AutoWebhook: link.AutoWebhook}, "oauthEnabled": githubLoginEnabled(), "login": link.Login, "profileLogin": profileLogin, "ok": true})
}

func handleGitHubRepos(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != "GET" {
		w.WriteHeader(405)
		return
	}
	c, ok := getRequestClaims(r)
	if !ok {
		w.WriteHeader(401)
		return
	}
	_, tok := githubConnection(c)
	if tok == "" {
		writeJSON(w, 400, map[string]string{"error": "Connect GitHub in Settings or enter a public repository URL."})
		return
	}
	type repository struct {
		Name          string `json:"name"`
		FullName      string `json:"full_name"`
		CloneURL      string `json:"clone_url"`
		DefaultBranch string `json:"default_branch"`
		Private       bool   `json:"private"`
		Language      string `json:"language"`
		UpdatedAt     string `json:"updated_at"`
	}
	repos := []repository{}
	client := http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for page := 1; ; page++ {
		url := fmt.Sprintf("%s/user/repos?sort=updated&per_page=100&affiliation=owner,collaborator,organization_member&page=%d", strings.TrimRight(githubAPIBaseURL, "/"), page)
		req, err := http.NewRequestWithContext(r.Context(), "GET", url, nil)
		if err != nil {
			w.WriteHeader(500)
			return
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Accept", "application/vnd.github+json")
		res, err := client.Do(req)
		if err != nil {
			writeJSON(w, 502, map[string]string{"error": "GitHub is unavailable. Retry shortly."})
			return
		}
		var batch []repository
		decodeErr := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&batch)
		res.Body.Close()
		if res.StatusCode == 401 {
			writeJSON(w, 401, map[string]string{"error": "GitHub authorization expired. Reconnect your account."})
			return
		}
		if res.StatusCode != 200 || decodeErr != nil {
			writeJSON(w, 502, map[string]string{"error": "Could not load repositories. Check GitHub permissions or retry later."})
			return
		}
		repos = append(repos, batch...)
		if !strings.Contains(res.Header.Get("Link"), "rel=\"next\"") {
			break
		}
	}
	writeJSON(w, 200, map[string]any{"repos": repos})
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
				cmd := exec.Command("git", "ls-remote", "--", p.RepoURL, "refs/heads/"+branch)
				authorizeGit(cmd, p)
				out, err := cmd.Output()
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
