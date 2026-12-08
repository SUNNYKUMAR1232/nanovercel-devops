package main

import (
	"context"
	"crypto"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func configureGitHubAppTest(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate test app key: %v", err)
	}
	oldKeyPath := githubAppPrivateKeyFile
	githubAppPrivateKeyFile = filepath.Join(t.TempDir(), "app-private-key.pem")
	t.Cleanup(func() {
		githubAppPrivateKeyFile = oldKeyPath
	})
	if err := os.WriteFile(githubAppPrivateKeyFile, pem.EncodeToMemory(&pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: x509.MarshalPKCS1PrivateKey(key),
	}), 0o600); err != nil {
		t.Fatalf("write test app key: %v", err)
	}
	t.Setenv("GITHUB_APP_ID", "42")
	t.Setenv("GITHUB_APP_SLUG", "nanovercel")
	t.Setenv("GITHUB_APP_PRIVATE_KEY", "")
	return key
}

func resetGitHubInstallationTokenCache() {
	githubInstallationTokenCache.Lock()
	githubInstallationTokenCache.tokens = nil
	githubInstallationTokenCache.Unlock()
}

func addGitHubTestSession(t *testing.T, req *http.Request, claims SessionClaims) {
	t.Helper()
	req.AddCookie(&http.Cookie{Name: "nv_session", Value: signTenantSession(claims)})
}

func TestGitHubAppJWTIsSignedAndContainsRequiredClaims(t *testing.T) {
	key := configureGitHubAppTest(t)
	token, err := githubAppJWT()
	if err != nil {
		t.Fatalf("create app JWT: %v", err)
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("JWT has %d parts, want 3", len(parts))
	}
	headerJSON, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		t.Fatalf("decode JWT header: %v", err)
	}
	var header map[string]string
	if err := json.Unmarshal(headerJSON, &header); err != nil {
		t.Fatalf("decode JWT header JSON: %v", err)
	}
	if header["alg"] != "RS256" {
		t.Fatalf("JWT algorithm = %q, want RS256", header["alg"])
	}
	claimsJSON, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatalf("decode JWT claims: %v", err)
	}
	var claims map[string]int64
	if err := json.Unmarshal(claimsJSON, &claims); err != nil {
		t.Fatalf("decode JWT claims JSON: %v", err)
	}
	if claims["iss"] != 42 || claims["exp"] <= claims["iat"] || claims["exp"]-claims["iat"] > 10*60 {
		t.Fatalf("JWT claims are invalid: %#v", claims)
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		t.Fatalf("decode JWT signature: %v", err)
	}
	if err := rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, digest[:], signature); err != nil {
		t.Fatalf("verify JWT signature: %v", err)
	}
}

func TestHandleGitHubAppInstallStartCreatesStatefulInstallRedirect(t *testing.T) {
	configureGitHubAppTest(t)
	oldState := appState
	defer func() { appState = oldState }()
	claims := SessionClaims{UserID: "user-a", TenantID: "tenant-a", Role: "owner"}
	appState = State{Users: []TenantUser{{ID: claims.UserID, TenantID: claims.TenantID, Role: claims.Role}}}
	req := httptest.NewRequest(http.MethodGet, "https://nanovercel.example/api/auth/github", nil)
	addGitHubTestSession(t, req, claims)
	rec := httptest.NewRecorder()

	handleGitHubAppInstallStart(rec, req)

	if rec.Code != http.StatusFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusFound)
	}
	location, err := req.URL.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatalf("parse install URL: %v", err)
	}
	if location.Host != "github.com" || location.Path != "/apps/nanovercel/installations/new" {
		t.Fatalf("install URL = %q", location)
	}
	state := location.Query().Get("state")
	stateClaims, ok := parseGitHubAppInstallState(state)
	if !ok || stateClaims.UserID != claims.UserID || stateClaims.TenantID != claims.TenantID {
		t.Fatalf("state is not bound to the initiating user: %#v, %v", stateClaims, ok)
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("cookies = %d, want 1", len(cookies))
	}
	cookie := cookies[0]
	if cookie.Name != githubAppStateCookie || cookie.Value != state || !cookie.HttpOnly ||
		!cookie.Secure || cookie.SameSite != http.SameSiteLaxMode || cookie.MaxAge != 600 {
		t.Fatalf("GitHub App state cookie is invalid: %#v", cookie)
	}
}

func TestHandleGitHubAppInstallCallbackRejectsInvalidState(t *testing.T) {
	claims := SessionClaims{UserID: "user-a", TenantID: "tenant-a", Role: "owner"}
	oldState := appState
	appState = State{Users: []TenantUser{{ID: claims.UserID, TenantID: claims.TenantID, Role: claims.Role}}}
	defer func() { appState = oldState }()
	for _, tc := range []struct {
		name        string
		cookieState string
		queryState  string
	}{
		{name: "missing cookie", queryState: "state"},
		{name: "mismatched state", cookieState: "cookie-state", queryState: "query-state"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/auth/github/callback?installation_id=123&state="+tc.queryState, nil)
			addGitHubTestSession(t, req, claims)
			if tc.cookieState != "" {
				req.AddCookie(&http.Cookie{Name: githubAppStateCookie, Value: tc.cookieState})
			}
			rec := httptest.NewRecorder()

			handleGitHubAppInstallCallback(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
			}
		})
	}
}

func TestGitHubAppInstallStateCannotBeUsedByAnotherUser(t *testing.T) {
	first := SessionClaims{UserID: "user-a", TenantID: "tenant-a", Role: "owner"}
	second := SessionClaims{UserID: "user-b", TenantID: "tenant-b", Role: "owner"}
	oldState := appState
	appState = State{Users: []TenantUser{
		{ID: first.UserID, TenantID: first.TenantID, Role: first.Role},
		{ID: second.UserID, TenantID: second.TenantID, Role: second.Role},
	}}
	defer func() { appState = oldState }()

	state, err := githubAppInstallState(first)
	if err != nil {
		t.Fatalf("create install state: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/auth/github/callback?installation_id=123&state="+url.QueryEscape(state), nil)
	addGitHubTestSession(t, req, second)
	req.AddCookie(&http.Cookie{Name: githubAppStateCookie, Value: state})
	rec := httptest.NewRecorder()

	handleGitHubAppInstallCallback(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
	if appState.Users[0].GitHubInstallationID != 0 || appState.Users[1].GitHubInstallationID != 0 {
		t.Fatalf("installation was stored despite a different user session: %#v", appState.Users)
	}
}

func TestHandleGitHubAppInstallCallbackVerifiesAndStoresInstallation(t *testing.T) {
	configureGitHubAppTest(t)
	oldBaseURL, oldStateFile, oldState := githubAPIBaseURL, stateFile, appState
	defer func() {
		githubAPIBaseURL = oldBaseURL
		stateFile = oldStateFile
		appState = oldState
		resetGitHubInstallationTokenCache()
	}()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/app/installations/123" || !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":123,"app_id":42}`))
	}))
	defer api.Close()
	githubAPIBaseURL = api.URL
	stateFile = filepath.Join(t.TempDir(), "state.json")
	claims := SessionClaims{UserID: "user-a", TenantID: "tenant-a", Role: "owner"}
	appState = State{GitHub: defaultGitHubConfig(), Users: []TenantUser{{ID: claims.UserID, TenantID: claims.TenantID, Role: claims.Role}}}
	resetGitHubInstallationTokenCache()

	state, err := githubAppInstallState(claims)
	if err != nil {
		t.Fatalf("create install state: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/auth/github/callback?installation_id=123&setup_action=install&state="+url.QueryEscape(state), nil)
	addGitHubTestSession(t, req, claims)
	req.AddCookie(&http.Cookie{Name: githubAppStateCookie, Value: state})
	rec := httptest.NewRecorder()

	handleGitHubAppInstallCallback(rec, req)

	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/?github=connected#/settings" {
		t.Fatalf("callback response = %d, %q", rec.Code, rec.Header().Get("Location"))
	}
	if appState.Users[0].GitHubInstallationID != 123 || appState.GitHub.InstallationID != 0 {
		t.Fatalf("GitHub installation was not stored for the initiating user: %#v", appState)
	}
}

func TestGitHubConfigReportsInstallationPerUser(t *testing.T) {
	configureGitHubAppTest(t)
	oldState := appState
	defer func() { appState = oldState }()
	first := SessionClaims{UserID: "user-a", TenantID: "tenant-a", Role: "owner"}
	second := SessionClaims{UserID: "user-b", TenantID: "tenant-b", Role: "owner"}
	appState = State{Users: []TenantUser{
		{ID: first.UserID, TenantID: first.TenantID, Role: first.Role, GitHubInstallationID: 123},
		{ID: second.UserID, TenantID: second.TenantID, Role: second.Role},
	}}
	unauthenticated := httptest.NewRecorder()
	handleGitHubConfig(unauthenticated, httptest.NewRequest(http.MethodGet, "/api/github/config", nil))
	if unauthenticated.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want %d", unauthenticated.Code, http.StatusUnauthorized)
	}

	for _, tc := range []struct {
		name          string
		claims        SessionClaims
		wantInstallID int64
		wantTokenSet  bool
	}{
		{name: "connected user", claims: first, wantInstallID: 123, wantTokenSet: true},
		{name: "unconnected user", claims: second, wantInstallID: 0, wantTokenSet: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/github/config", nil)
			addGitHubTestSession(t, req, tc.claims)
			rec := httptest.NewRecorder()
			handleGitHubConfig(rec, req)

			var response struct {
				GitHub struct {
					InstallationID int64 `json:"installationId"`
					TokenSet       bool  `json:"tokenSet"`
				} `json:"github"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
				t.Fatalf("decode config response: %v", err)
			}
			if rec.Code != http.StatusOK || response.GitHub.InstallationID != tc.wantInstallID ||
				response.GitHub.TokenSet != tc.wantTokenSet {
				t.Fatalf("response = %d %#v, want installation %d / tokenSet %t", rec.Code, response, tc.wantInstallID, tc.wantTokenSet)
			}
		})
	}
}

func TestGitHubInstallationIDsAreIsolatedByUser(t *testing.T) {
	oldState := appState
	defer func() { appState = oldState }()
	appState = State{
		GitHub: GitHubConfig{InstallationID: 999},
		Users: []TenantUser{
			{ID: "user-a", TenantID: "tenant-a", GitHubInstallationID: 123},
			{ID: "user-b", TenantID: "tenant-b", GitHubInstallationID: 456},
		},
	}

	if got := githubInstallationIDForClaims(SessionClaims{UserID: "user-a", TenantID: "tenant-a"}); got != 123 {
		t.Fatalf("user-a installation = %d, want 123", got)
	}
	if got := githubInstallationIDForClaims(SessionClaims{UserID: "user-b", TenantID: "tenant-b"}); got != 456 {
		t.Fatalf("user-b installation = %d, want 456", got)
	}
	if got := githubInstallationIDForProject(Project{TenantID: "tenant-a", OwnerUserID: "user-a"}); got != 123 {
		t.Fatalf("user-a project installation = %d, want 123", got)
	}
	if got := githubInstallationIDForProject(Project{TenantID: "default"}); got != 999 {
		t.Fatalf("legacy project installation = %d, want 999", got)
	}
}

func TestGitHubInstallationTokenIsCached(t *testing.T) {
	configureGitHubAppTest(t)
	oldBaseURL, oldState := githubAPIBaseURL, appState
	defer func() {
		githubAPIBaseURL = oldBaseURL
		appState = oldState
		resetGitHubInstallationTokenCache()
	}()
	var requests int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/app/installations/123/access_tokens" || r.Method != http.MethodPost {
			http.Error(w, "unexpected request", http.StatusNotFound)
			return
		}
		atomic.AddInt32(&requests, 1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprintf(w, `{"token":"temporary-install-token","expires_at":%q}`, time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
	}))
	defer api.Close()
	githubAPIBaseURL = api.URL
	appState = State{GitHub: GitHubConfig{InstallationID: 123}}
	resetGitHubInstallationTokenCache()

	for i := 0; i < 2; i++ {
		token, err := githubInstallationToken(context.Background(), 123)
		if err != nil {
			t.Fatalf("get installation token: %v", err)
		}
		if token != "temporary-install-token" {
			t.Fatalf("token = %q", token)
		}
	}
	if got := atomic.LoadInt32(&requests); got != 1 {
		t.Fatalf("token API requests = %d, want 1", got)
	}
}

func TestGitHubMachineTokenIsScopedToRepository(t *testing.T) {
	configureGitHubAppTest(t)
	oldBaseURL, oldState := githubAPIBaseURL, appState
	defer func() {
		githubAPIBaseURL = oldBaseURL
		appState = oldState
		resetGitHubInstallationTokenCache()
	}()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/owner/private" && r.Method == http.MethodGet {
			if r.Header.Get("Authorization") != "Bearer broad-installation-token" {
				http.Error(w, "unexpected repository lookup authorization", http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"id":456,"full_name":"owner/private"}`))
			return
		}
		if r.URL.Path != "/app/installations/123/access_tokens" || r.Method != http.MethodPost {
			http.Error(w, "unexpected request", http.StatusNotFound)
			return
		}
		if r.ContentLength > 0 {
			var body struct {
				RepositoryIDs []int64 `json:"repository_ids"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil ||
				len(body.RepositoryIDs) != 1 || body.RepositoryIDs[0] != 456 {
				http.Error(w, "token was not scoped to the requested repository", http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = fmt.Fprintf(w, `{"token":"scoped-installation-token","expires_at":%q}`, time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
			return
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprintf(w, `{"token":"broad-installation-token","expires_at":%q}`, time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
	}))
	defer api.Close()
	githubAPIBaseURL = api.URL
	appState = State{GitHub: GitHubConfig{InstallationID: 123}}
	resetGitHubInstallationTokenCache()

	token, err := githubInstallationTokenForRepository(context.Background(), 123, "owner", "private")
	if err != nil {
		t.Fatalf("get repository-scoped token: %v", err)
	}
	if token != "scoped-installation-token" {
		t.Fatalf("token = %q, want repository-scoped token", token)
	}
}

func TestGitHubGitAuthEnvironmentUsesInstallationTokenOnlyForGitHub(t *testing.T) {
	configureGitHubAppTest(t)
	oldBaseURL, oldState := githubAPIBaseURL, appState
	defer func() {
		githubAPIBaseURL = oldBaseURL
		appState = oldState
		resetGitHubInstallationTokenCache()
	}()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprintf(w, `{"token":"temporary-install-token","expires_at":%q}`, time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
	}))
	defer api.Close()
	githubAPIBaseURL = api.URL
	appState = State{GitHub: GitHubConfig{InstallationID: 123}}
	resetGitHubInstallationTokenCache()

	inherited := []string{"PATH=local", "GIT_CONFIG_COUNT=7", "GIT_CONFIG_KEY_0=old"}
	env, err := githubGitAuthEnvironment(Project{RepoURL: "https://github.com/acme/private.git"}, inherited)
	if err != nil {
		t.Fatalf("create GitHub git environment: %v", err)
	}
	values := make(map[string]string)
	for _, entry := range env {
		key, value, found := strings.Cut(entry, "=")
		if found {
			values[key] = value
		}
	}
	if values["GIT_CONFIG_COUNT"] != "1" || values["GIT_CONFIG_KEY_0"] != "http.https://github.com/.extraheader" {
		t.Fatalf("GitHub auth config is missing: %#v", values)
	}
	authHeader, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(values["GIT_CONFIG_VALUE_0"], "AUTHORIZATION: basic "))
	if err != nil || string(authHeader) != "x-access-token:temporary-install-token" {
		t.Fatalf("GitHub auth header does not contain the expected temporary credential: %q, %v", authHeader, err)
	}
	if strings.Contains(strings.Join(env, "\n"), "temporary-install-token") {
		t.Fatal("temporary token was exposed in plaintext in the child environment")
	}

	unrelatedEnv, err := githubGitAuthEnvironment(Project{RepoURL: "https://github.com.attacker.test/acme/repo.git"}, inherited)
	if err != nil {
		t.Fatalf("unrelated URL should not request GitHub credentials: %v", err)
	}
	if len(unrelatedEnv) != len(inherited) {
		t.Fatalf("unrelated URL environment changed: %#v", unrelatedEnv)
	}
}

func TestHandleGitHubReposListsInstallationRepositories(t *testing.T) {
	configureGitHubAppTest(t)
	oldBaseURL, oldState := githubAPIBaseURL, appState
	defer func() {
		githubAPIBaseURL = oldBaseURL
		appState = oldState
		resetGitHubInstallationTokenCache()
	}()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/app/installations/123/access_tokens":
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"token":"temporary-install-token","expires_at":"2099-01-01T00:00:00Z"}`))
		case "/installation/repositories":
			if r.Header.Get("Authorization") != "Bearer temporary-install-token" {
				http.Error(w, "missing installation credential", http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"repositories":[{"name":"private","full_name":"acme/private","clone_url":"https://github.com/acme/private.git","default_branch":"main","private":true}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer api.Close()
	githubAPIBaseURL = api.URL
	claims := SessionClaims{UserID: "user-a", TenantID: "tenant-a", Role: "owner"}
	appState = State{Users: []TenantUser{{ID: claims.UserID, TenantID: claims.TenantID, Role: claims.Role, GitHubInstallationID: 123}}}
	resetGitHubInstallationTokenCache()

	req := httptest.NewRequest(http.MethodGet, "/api/github/repos", nil)
	addGitHubTestSession(t, req, claims)
	rec := httptest.NewRecorder()
	handleGitHubRepos(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"full_name":"acme/private"`) {
		t.Fatalf("repository response missing installed repository: %s", rec.Body.String())
	}
}

func TestGitHubAppWebhookVerifiesSignature(t *testing.T) {
	t.Setenv("GITHUB_APP_WEBHOOK_SECRET", "test-webhook-secret")
	body := []byte(`{"zen":"test"}`)
	mac := hmac.New(sha256.New, []byte("test-webhook-secret"))
	_, _ = mac.Write(body)
	req := httptest.NewRequest(http.MethodPost, "/api/webhook/github-app", strings.NewReader(string(body)))
	req.Header.Set("X-GitHub-Event", "ping")
	req.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	rec := httptest.NewRecorder()

	handleGitHubAppWebhook(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("valid signature status = %d, want %d", rec.Code, http.StatusOK)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/webhook/github-app", strings.NewReader(string(body)))
	req.Header.Set("X-GitHub-Event", "ping")
	req.Header.Set("X-Hub-Signature-256", "sha256=deadbeef")
	rec = httptest.NewRecorder()
	handleGitHubAppWebhook(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("invalid signature status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
}
