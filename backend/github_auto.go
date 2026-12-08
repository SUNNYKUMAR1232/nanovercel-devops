package main

import (
	"bytes"
	"context"
	"crypto"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const githubAppStateCookie = "nv_github_app_state"

var (
	githubAppPrivateKeyFile      = envOr("GITHUB_APP_PRIVATE_KEY_FILE", filepath.Join(filepath.Dir(stateFile), "github_app_private_key.pem"))
	githubAPIBaseURL             = "https://api.github.com"
	githubInstallationTokenCache struct {
		sync.Mutex
		tokens map[int64]githubInstallationTokenCacheEntry
	}
)

type githubInstallationTokenCacheEntry struct {
	token     string
	expiresAt time.Time
}

func githubAppCredentials() (int64, string, *rsa.PrivateKey, error) {
	appID, err := strconv.ParseInt(strings.TrimSpace(os.Getenv("GITHUB_APP_ID")), 10, 64)
	if err != nil || appID <= 0 {
		return 0, "", nil, fmt.Errorf("GITHUB_APP_ID must be a positive integer")
	}
	slug := strings.TrimSpace(os.Getenv("GITHUB_APP_SLUG"))
	if slug == "" || strings.ContainsAny(slug, "/?#") {
		return 0, "", nil, fmt.Errorf("GITHUB_APP_SLUG is missing or invalid")
	}
	keyPEM := strings.ReplaceAll(os.Getenv("GITHUB_APP_PRIVATE_KEY"), `\n`, "\n")
	if strings.TrimSpace(keyPEM) == "" {
		raw, err := os.ReadFile(githubAppPrivateKeyFile)
		if err != nil {
			return 0, "", nil, fmt.Errorf("GitHub App private key is unavailable")
		}
		keyPEM = string(raw)
	}
	key, err := parseGitHubAppPrivateKey([]byte(keyPEM))
	if err != nil {
		return 0, "", nil, err
	}
	return appID, slug, key, nil
}

func parseGitHubAppPrivateKey(raw []byte) (*rsa.PrivateKey, error) {
	block, rest := pem.Decode(raw)
	if block == nil || len(bytes.TrimSpace(rest)) != 0 {
		return nil, fmt.Errorf("GitHub App private key is not valid PEM")
	}
	var key *rsa.PrivateKey
	if block.Type == "RSA PRIVATE KEY" {
		parsed, err := x509.ParsePKCS1PrivateKey(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("GitHub App private key is invalid")
		}
		key = parsed
	} else {
		parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("GitHub App private key is invalid")
		}
		var ok bool
		key, ok = parsed.(*rsa.PrivateKey)
		if !ok {
			return nil, fmt.Errorf("GitHub App private key must use RSA")
		}
	}
	if err := key.Validate(); err != nil {
		return nil, fmt.Errorf("GitHub App private key is invalid")
	}
	return key, nil
}

func githubAppConfigured() bool {
	_, _, _, err := githubAppCredentials()
	return err == nil
}

func githubAppJWT() (string, error) {
	appID, _, key, err := githubAppCredentials()
	if err != nil {
		return "", err
	}
	now := time.Now().UTC()
	header, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT"})
	claims, _ := json.Marshal(map[string]int64{
		"iat": now.Add(-time.Minute).Unix(),
		"exp": now.Add(8 * time.Minute).Unix(),
		"iss": appID,
	})
	unsigned := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(claims)
	digest := sha256.Sum256([]byte(unsigned))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		return "", fmt.Errorf("could not sign GitHub App request")
	}
	return unsigned + "." + base64.RawURLEncoding.EncodeToString(signature), nil
}

func setGitHubAppStateCookie(w http.ResponseWriter, r *http.Request, state string, maxAge int) {
	secure := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     githubAppStateCookie,
		Value:    state,
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   maxAge,
	})
}

func redirectGitHubAppResult(w http.ResponseWriter, r *http.Request, result string) {
	http.Redirect(w, r, "/?github="+url.QueryEscape(result)+"#/settings", http.StatusFound)
}

func defaultGitHubConfig() GitHubConfig {
	return GitHubConfig{AutoWebhook: true}
}

func normalizeGitHubConfig(cfg *GitHubConfig) {
	cfg.TokenSet = githubAppConfigured() && cfg.InstallationID > 0
}

func getGitHubRequestClaims(r *http.Request) (SessionClaims, bool) {
	cookie, err := r.Cookie("nv_session")
	if err != nil {
		return SessionClaims{}, false
	}
	claims, ok := parseSessionClaims(cookie.Value)
	if !ok || claims.UserID == "" || claims.Role == "demo" {
		return SessionClaims{}, false
	}
	if (claims.UserID == "admin" || claims.UserID == "superadmin") && claims.TenantID == "default" {
		return claims, true
	}
	mu.RLock()
	defer mu.RUnlock()
	for _, user := range appState.Users {
		if user.ID == claims.UserID && user.TenantID == claims.TenantID {
			return claims, true
		}
	}
	return SessionClaims{}, false
}

func githubInstallationIDForClaimsLocked(claims SessionClaims) int64 {
	if (claims.UserID == "admin" || claims.UserID == "superadmin") && claims.TenantID == "default" {
		return appState.GitHub.InstallationID
	}
	for _, user := range appState.Users {
		if user.ID == claims.UserID && user.TenantID == claims.TenantID {
			return user.GitHubInstallationID
		}
	}
	return 0
}

func githubInstallationIDForClaims(claims SessionClaims) int64 {
	mu.RLock()
	defer mu.RUnlock()
	return githubInstallationIDForClaimsLocked(claims)
}

func githubInstallationIDForProjectLocked(project Project) int64 {
	if project.OwnerUserID == "" {
		return appState.GitHub.InstallationID
	}
	if project.OwnerUserID == "admin" || project.OwnerUserID == "superadmin" {
		return appState.GitHub.InstallationID
	}
	for _, user := range appState.Users {
		if user.ID == project.OwnerUserID && user.TenantID == project.TenantID {
			return user.GitHubInstallationID
		}
	}
	return 0
}

func githubInstallationIDForProject(project Project) int64 {
	mu.RLock()
	defer mu.RUnlock()
	return githubInstallationIDForProjectLocked(project)
}

func githubAppInstallState(claims SessionClaims) (string, error) {
	var nonce [32]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return "", fmt.Errorf("could not create GitHub installation state")
	}
	payload := strings.Join([]string{
		hex.EncodeToString(nonce[:]),
		claims.UserID,
		claims.TenantID,
		claims.Role,
		strconv.FormatInt(time.Now().Add(10*time.Minute).Unix(), 10),
	}, "|")
	mac := hmac.New(sha256.New, []byte(sessionSecret))
	_, _ = mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString([]byte(payload + "|" + hex.EncodeToString(mac.Sum(nil)))), nil
}

func parseGitHubAppInstallState(state string) (SessionClaims, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(state)
	if err != nil {
		return SessionClaims{}, false
	}
	parts := strings.Split(string(raw), "|")
	if len(parts) != 6 {
		return SessionClaims{}, false
	}
	payload := strings.Join(parts[:5], "|")
	mac := hmac.New(sha256.New, []byte(sessionSecret))
	_, _ = mac.Write([]byte(payload))
	expected := hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(parts[5]), []byte(expected)) {
		return SessionClaims{}, false
	}
	expiresAt, err := strconv.ParseInt(parts[4], 10, 64)
	if err != nil || time.Now().Unix() > expiresAt {
		return SessionClaims{}, false
	}
	if parts[1] == "" || parts[2] == "" || parts[3] == "" {
		return SessionClaims{}, false
	}
	return SessionClaims{UserID: parts[1], TenantID: parts[2], Role: parts[3]}, true
}

func githubInstallationToken(ctx context.Context, installationID int64) (string, error) {
	if installationID <= 0 {
		return "", fmt.Errorf("GitHub App is not installed")
	}
	githubInstallationTokenCache.Lock()
	defer githubInstallationTokenCache.Unlock()
	if githubInstallationTokenCache.tokens == nil {
		githubInstallationTokenCache.tokens = make(map[int64]githubInstallationTokenCacheEntry)
	}
	now := time.Now()
	for cachedID, cached := range githubInstallationTokenCache.tokens {
		if !now.Before(cached.expiresAt) {
			delete(githubInstallationTokenCache.tokens, cachedID)
		}
	}
	if cached, ok := githubInstallationTokenCache.tokens[installationID]; ok &&
		cached.token != "" && cached.expiresAt.Sub(now) > 5*time.Minute {
		return cached.token, nil
	}

	token, expiresAt, err := createGitHubInstallationToken(ctx, installationID, nil)
	if err != nil {
		return "", err
	}
	githubInstallationTokenCache.tokens[installationID] = githubInstallationTokenCacheEntry{token: token, expiresAt: expiresAt}
	return token, nil
}

func createGitHubInstallationToken(ctx context.Context, installationID int64, repositoryIDs []int64) (string, time.Time, error) {
	jwt, err := githubAppJWT()
	if err != nil {
		return "", time.Time{}, err
	}
	endpoint := strings.TrimRight(githubAPIBaseURL, "/") + fmt.Sprintf("/app/installations/%d/access_tokens", installationID)
	var requestBody io.Reader
	if len(repositoryIDs) > 0 {
		encoded, err := json.Marshal(map[string][]int64{"repository_ids": repositoryIDs})
		if err != nil {
			return "", time.Time{}, fmt.Errorf("could not encode GitHub installation-token request")
		}
		requestBody = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, requestBody)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("could not create GitHub installation-token request")
	}
	req.Header.Set("Authorization", "Bearer "+jwt)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if requestBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := (&http.Client{Timeout: 12 * time.Second}).Do(req)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("GitHub installation-token request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		return "", time.Time{}, fmt.Errorf("GitHub rejected the installation-token request (HTTP %d)", resp.StatusCode)
	}
	var result struct {
		Token     string `json:"token"`
		ExpiresAt string `json:"expires_at"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&result); err != nil {
		return "", time.Time{}, fmt.Errorf("GitHub returned an invalid installation-token response")
	}
	expiresAt, err := time.Parse(time.RFC3339, result.ExpiresAt)
	if err != nil || strings.TrimSpace(result.Token) == "" {
		return "", time.Time{}, fmt.Errorf("GitHub returned an incomplete installation-token response")
	}
	return result.Token, expiresAt, nil
}

func githubInstallationTokenForRepository(ctx context.Context, installationID int64, owner, repository string) (string, error) {
	if installationID <= 0 {
		return "", fmt.Errorf("GitHub App is not installed")
	}
	broadToken, err := githubInstallationToken(ctx, installationID)
	if err != nil {
		return "", err
	}
	endpoint := strings.TrimRight(githubAPIBaseURL, "/") +
		"/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repository)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", fmt.Errorf("could not create GitHub repository request")
	}
	req.Header.Set("Authorization", "Bearer "+broadToken)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	resp, err := (&http.Client{Timeout: 12 * time.Second}).Do(req)
	if err != nil {
		return "", fmt.Errorf("GitHub repository lookup failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GitHub repository is unavailable to this installation (HTTP %d)", resp.StatusCode)
	}
	var result struct {
		ID       int64  `json:"id"`
		FullName string `json:"full_name"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&result); err != nil ||
		result.ID <= 0 || !strings.EqualFold(result.FullName, owner+"/"+repository) {
		return "", fmt.Errorf("GitHub returned an invalid repository response")
	}
	token, _, err := createGitHubInstallationToken(ctx, installationID, []int64{result.ID})
	return token, err
}

func githubGitAuthEnvironment(project Project, inherited []string) ([]string, error) {
	_, _, isGitHubRepo := parseGitHubOwnerRepo(project.RepoURL)
	installationID := githubInstallationIDForProject(project)
	if !isGitHubRepo || !strings.HasPrefix(strings.TrimSpace(project.RepoURL), "https://github.com/") ||
		!githubAppConfigured() || installationID <= 0 {
		return inherited, nil
	}
	token, err := githubInstallationToken(context.Background(), installationID)
	if err != nil {
		return nil, err
	}
	authHeader := "AUTHORIZATION: basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:"+token))
	env := make([]string, 0, len(inherited)+3)
	for _, entry := range inherited {
		key, _, found := strings.Cut(entry, "=")
		if found && strings.HasPrefix(strings.ToUpper(key), "GIT_CONFIG_") {
			continue
		}
		env = append(env, entry)
	}
	env = append(env,
		"GIT_CONFIG_COUNT=1",
		"GIT_CONFIG_KEY_0=http.https://github.com/.extraheader",
		"GIT_CONFIG_VALUE_0="+authHeader,
	)
	return env, nil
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

func ensureGitHubWebhook(project Project) error {
	if !githubAppConfigured() || githubInstallationIDForProject(project) <= 0 {
		return fmt.Errorf("install the NanoVercel GitHub App first")
	}
	if strings.TrimSpace(os.Getenv("GITHUB_APP_WEBHOOK_SECRET")) == "" {
		return fmt.Errorf("configure the GitHub App webhook URL, push event, and secret")
	}
	return nil
}

func autoRegisterProjectWebhook(p Project) {
	mu.RLock()
	auto := appState.GitHub.AutoWebhook
	mu.RUnlock()
	if !auto {
		return
	}
	if err := ensureGitHubWebhook(p); err != nil {
		log.Printf("GitHub App webhook is not ready for project %s: %v", p.ID, err)
	}
}

func handleGitHubConfig(w http.ResponseWriter, r *http.Request) {
	claims, ok := getGitHubRequestClaims(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Authentication required"})
		return
	}
	switch r.Method {
	case http.MethodGet:
		mu.RLock()
		cfg := appState.GitHub
		cfg.InstallationID = githubInstallationIDForClaimsLocked(claims)
		mu.RUnlock()
		normalizeGitHubConfig(&cfg)
		writeJSON(w, http.StatusOK, map[string]any{
			"github":        cfg,
			"appConfigured": githubAppConfigured(),
		})

	case http.MethodPost:
		var body struct {
			AutoWebhook *bool `json:"autoWebhook"`
			SyncAll     bool  `json:"syncAll"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
			return
		}
		if body.AutoWebhook != nil &&
			!((claims.UserID == "admin" || claims.UserID == "superadmin") && claims.TenantID == "default") {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "Platform admin access required"})
			return
		}
		mu.Lock()
		if body.AutoWebhook != nil {
			appState.GitHub.AutoWebhook = *body.AutoWebhook
		}
		normalizeGitHubConfig(&appState.GitHub)
		cfg := appState.GitHub
		cfg.InstallationID = githubInstallationIDForClaimsLocked(claims)
		cfg.TokenSet = githubAppConfigured() && cfg.InstallationID > 0
		var projs []Project
		for _, project := range appState.Projects {
			if tenantOwnsProject(claims, project) &&
				(project.OwnerUserID == claims.UserID || project.OwnerUserID == "" &&
					(claims.UserID == "admin" || claims.UserID == "superadmin")) {
				projs = append(projs, project)
			}
		}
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

func handleGitHubAppInstallStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	claims, ok := getGitHubRequestClaims(r)
	if !ok {
		http.Error(w, "Authentication required", http.StatusUnauthorized)
		return
	}
	_, slug, _, err := githubAppCredentials()
	if err != nil {
		http.Error(w, "GitHub App is not configured; set GITHUB_APP_ID, GITHUB_APP_SLUG, and its private key on the server", http.StatusServiceUnavailable)
		return
	}
	if !validGitHubAppSlug(slug) {
		http.Error(w, "GITHUB_APP_SLUG is invalid", http.StatusServiceUnavailable)
		return
	}
	state, err := githubAppInstallState(claims)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	setGitHubAppStateCookie(w, r, state, 600)
	installURL := url.URL{
		Scheme: "https",
		Host:   "github.com",
		Path:   "/apps/" + slug + "/installations/new",
	}
	query := installURL.Query()
	query.Set("state", state)
	installURL.RawQuery = query.Encode()
	http.Redirect(w, r, installURL.String(), http.StatusFound)
}

func validGitHubAppSlug(slug string) bool {
	if slug == "" {
		return false
	}
	for _, r := range slug {
		if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-') {
			return false
		}
	}
	return true
}

func validateGitHubAppInstallation(ctx context.Context, installationID int64) error {
	appID, _, _, err := githubAppCredentials()
	if err != nil {
		return err
	}
	jwt, err := githubAppJWT()
	if err != nil {
		return err
	}
	endpoint := strings.TrimRight(githubAPIBaseURL, "/") + fmt.Sprintf("/app/installations/%d", installationID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return fmt.Errorf("could not create GitHub installation validation request")
	}
	req.Header.Set("Authorization", "Bearer "+jwt)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	resp, err := (&http.Client{Timeout: 12 * time.Second}).Do(req)
	if err != nil {
		return fmt.Errorf("GitHub installation validation request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GitHub rejected the installation validation request (HTTP %d)", resp.StatusCode)
	}
	var installation struct {
		ID    int64 `json:"id"`
		AppID int64 `json:"app_id"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&installation); err != nil {
		return fmt.Errorf("GitHub returned an invalid installation response")
	}
	if installation.ID != installationID || installation.AppID != appID {
		return fmt.Errorf("installation does not belong to this GitHub App")
	}
	return nil
}

func handleGitHubAppInstallCallback(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	claims, claimsOK := getGitHubRequestClaims(r)
	if !claimsOK {
		http.Error(w, "Authentication required", http.StatusUnauthorized)
		return
	}
	stateCookie, cookieErr := r.Cookie(githubAppStateCookie)
	state := r.URL.Query().Get("state")
	setGitHubAppStateCookie(w, r, "", -1)
	stateClaims, stateOK := parseGitHubAppInstallState(state)
	if cookieErr != nil || state == "" || subtle.ConstantTimeCompare([]byte(stateCookie.Value), []byte(state)) != 1 ||
		!stateOK || claims.UserID != stateClaims.UserID || claims.TenantID != stateClaims.TenantID || claims.Role != stateClaims.Role {
		http.Error(w, "Invalid GitHub App installation state; please try again", http.StatusBadRequest)
		return
	}
	installationID, err := strconv.ParseInt(r.URL.Query().Get("installation_id"), 10, 64)
	if err != nil || installationID <= 0 {
		redirectGitHubAppResult(w, r, "denied")
		return
	}
	if err := validateGitHubAppInstallation(r.Context(), installationID); err != nil {
		http.Error(w, "GitHub App installation could not be verified", http.StatusBadGateway)
		return
	}

	mu.Lock()
	oldInstallationID := githubInstallationIDForClaimsLocked(claims)
	updated := false
	if (claims.UserID == "admin" || claims.UserID == "superadmin") && claims.TenantID == "default" {
		appState.GitHub.InstallationID = installationID
		normalizeGitHubConfig(&appState.GitHub)
		updated = true
	} else {
		for i := range appState.Users {
			if appState.Users[i].ID == claims.UserID && appState.Users[i].TenantID == claims.TenantID {
				appState.Users[i].GitHubInstallationID = installationID
				updated = true
				break
			}
		}
	}
	if !updated {
		mu.Unlock()
		http.Error(w, "NanoVercel user no longer exists", http.StatusUnauthorized)
		return
	}
	if err := saveStateLocked(); err != nil {
		if (claims.UserID == "admin" || claims.UserID == "superadmin") && claims.TenantID == "default" {
			appState.GitHub.InstallationID = oldInstallationID
			normalizeGitHubConfig(&appState.GitHub)
		} else {
			for i := range appState.Users {
				if appState.Users[i].ID == claims.UserID && appState.Users[i].TenantID == claims.TenantID {
					appState.Users[i].GitHubInstallationID = oldInstallationID
					break
				}
			}
		}
		mu.Unlock()
		http.Error(w, "Could not save GitHub integration settings", http.StatusInternalServerError)
		return
	}
	mu.Unlock()
	githubInstallationTokenCache.Lock()
	if githubInstallationTokenCache.tokens != nil {
		delete(githubInstallationTokenCache.tokens, oldInstallationID)
		delete(githubInstallationTokenCache.tokens, installationID)
	}
	githubInstallationTokenCache.Unlock()
	redirectGitHubAppResult(w, r, "connected")
}

func handleGitHubRepos(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	claims, ok := getGitHubRequestClaims(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Authentication required"})
		return
	}
	installationID := githubInstallationIDForClaims(claims)
	tok, err := githubInstallationToken(r.Context(), installationID)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Install the NanoVercel GitHub App to browse its repositories."})
		return
	}
	endpoint := strings.TrimRight(githubAPIBaseURL, "/") + "/installation/repositories?per_page=100"
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, endpoint, nil)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not create GitHub repository request"})
		return
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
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
	var response struct {
		Repositories []struct {
			Name          string `json:"name"`
			FullName      string `json:"full_name"`
			CloneURL      string `json:"clone_url"`
			DefaultBranch string `json:"default_branch"`
			Private       bool   `json:"private"`
			Language      string `json:"language"`
			UpdatedAt     string `json:"updated_at"`
		} `json:"repositories"`
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "Invalid GitHub repos response"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"repos": response.Repositories})
}

func handleGitHubAppWebhook(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	secret := strings.TrimSpace(os.Getenv("GITHUB_APP_WEBHOOK_SECRET"))
	if secret == "" {
		http.Error(w, "GitHub App webhook is not configured", http.StatusServiceUnavailable)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "Invalid GitHub webhook payload", http.StatusBadRequest)
		return
	}
	signature := strings.TrimPrefix(r.Header.Get("X-Hub-Signature-256"), "sha256=")
	provided, err := hex.DecodeString(signature)
	if err != nil {
		http.Error(w, "Invalid GitHub webhook signature", http.StatusUnauthorized)
		return
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	if !hmac.Equal(provided, mac.Sum(nil)) {
		http.Error(w, "Invalid GitHub webhook signature", http.StatusUnauthorized)
		return
	}
	event := r.Header.Get("X-GitHub-Event")
	if event == "ping" {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		return
	}
	if event != "push" {
		writeJSON(w, http.StatusAccepted, map[string]string{"status": "ignored"})
		return
	}
	var payload struct {
		Ref        string `json:"ref"`
		After      string `json:"after"`
		Deleted    bool   `json:"deleted"`
		Repository struct {
			FullName string `json:"full_name"`
		} `json:"repository"`
		Installation struct {
			ID int64 `json:"id"`
		} `json:"installation"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		http.Error(w, "Invalid GitHub push payload", http.StatusBadRequest)
		return
	}
	if payload.Installation.ID <= 0 {
		writeJSON(w, http.StatusAccepted, map[string]string{"status": "ignored"})
		return
	}
	owner, repo, ok := parseGitHubOwnerRepo("https://github.com/" + payload.Repository.FullName)
	if !ok {
		http.Error(w, "Invalid GitHub repository in push payload", http.StatusBadRequest)
		return
	}
	mu.RLock()
	var projects []Project
	for i := range appState.Projects {
		projectOwner, projectRepo, valid := parseGitHubOwnerRepo(appState.Projects[i].RepoURL)
		if valid && strings.EqualFold(projectOwner, owner) && strings.EqualFold(projectRepo, repo) &&
			githubInstallationIDForProjectLocked(appState.Projects[i]) == payload.Installation.ID {
			projects = append(projects, appState.Projects[i])
		}
	}
	mu.RUnlock()
	queued := 0
	for _, project := range projects {
		if !autoDeployEnabled(project) {
			continue
		}
		branch := strings.TrimSpace(project.Branch)
		if branch == "" {
			branch = "main"
		}
		if payload.Deleted || payload.Ref != "refs/heads/"+branch || !validGitCommit(payload.After) {
			continue
		}
		if _, err := startAsyncDeploy(project.ID, "github-app", payload.After); err == nil {
			queued++
		}
	}
	if queued == 0 {
		writeJSON(w, http.StatusAccepted, map[string]string{"status": "ignored"})
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "queued"})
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
				gitEnv, err := githubGitAuthEnvironment(p, os.Environ())
				if err != nil {
					continue
				}
				cmd := exec.Command("git", "ls-remote", p.RepoURL, "refs/heads/"+branch)
				cmd.Env = gitEnv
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
