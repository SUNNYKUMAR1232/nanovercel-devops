package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

func TestHandleGitHubOAuthStartSetsStateAndRedirects(t *testing.T) {
	t.Setenv("GITHUB_CLIENT_ID", "client-id")
	t.Setenv("GITHUB_CLIENT_SECRET", "client-secret")
	t.Setenv("GITHUB_OAUTH_REDIRECT_URL", "https://nanovercel.example/api/auth/github/callback")

	req := httptest.NewRequest(http.MethodGet, "https://nanovercel.example/api/auth/github", nil)
	rec := httptest.NewRecorder()
	handleGitHubOAuthStart(rec, req)

	if rec.Code != http.StatusFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusFound)
	}
	location, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatalf("parse redirect location: %v", err)
	}
	if location.Host != "github.com" || location.Path != "/login/oauth/authorize" {
		t.Fatalf("redirect location = %q, want GitHub authorization URL", location)
	}
	query := location.Query()
	if query.Get("client_id") != "client-id" {
		t.Fatalf("client_id = %q, want client-id", query.Get("client_id"))
	}
	if query.Get("redirect_uri") != "https://nanovercel.example/api/auth/github/callback" {
		t.Fatalf("redirect_uri = %q", query.Get("redirect_uri"))
	}
	if query.Get("scope") != "repo,admin:repo_hook" {
		t.Fatalf("scope = %q", query.Get("scope"))
	}
	if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(query.Get("state")) {
		t.Fatalf("state is missing or malformed: %q", query.Get("state"))
	}

	cookies := rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("cookies = %d, want 1", len(cookies))
	}
	cookie := cookies[0]
	if cookie.Name != githubOAuthStateCookie || cookie.Value != query.Get("state") {
		t.Fatalf("state cookie = %#v, does not match redirect state", cookie)
	}
	if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteLaxMode || cookie.MaxAge != 600 {
		t.Fatalf("state cookie security attributes are incorrect: %#v", cookie)
	}
}

func TestHandleGitHubOAuthCallbackRejectsInvalidState(t *testing.T) {
	for _, tc := range []struct {
		name        string
		cookieState string
		queryState  string
	}{
		{name: "missing cookie", queryState: "state"},
		{name: "mismatched state", cookieState: "cookie-state", queryState: "query-state"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/auth/github/callback?state="+tc.queryState+"&code=unused", nil)
			if tc.cookieState != "" {
				req.AddCookie(&http.Cookie{Name: githubOAuthStateCookie, Value: tc.cookieState})
			}
			rec := httptest.NewRecorder()

			handleGitHubOAuthCallback(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
			}
			if rec.Header().Get("Location") != "" {
				t.Fatalf("unexpected redirect to %q", rec.Header().Get("Location"))
			}
		})
	}
}

func TestHandleGitHubOAuthCallbackHandlesDenial(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/auth/github/callback?error=access_denied&state=state", nil)
	req.AddCookie(&http.Cookie{Name: githubOAuthStateCookie, Value: "state"})
	rec := httptest.NewRecorder()

	handleGitHubOAuthCallback(rec, req)

	if rec.Code != http.StatusFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusFound)
	}
	if got := rec.Header().Get("Location"); got != "/?github=denied#/settings" {
		t.Fatalf("redirect location = %q", got)
	}
}

func TestReadGitHubTokenPrefersOAuthCredential(t *testing.T) {
	previousOAuthPath := githubOAuthTokenFile
	previousTokenPath := githubTokenFile
	t.Cleanup(func() {
		githubOAuthTokenFile = previousOAuthPath
		githubTokenFile = previousTokenPath
	})

	githubOAuthTokenFile = filepath.Join(t.TempDir(), "github_oauth_token")
	githubTokenFile = filepath.Join(t.TempDir(), "github_token")
	t.Setenv("GITHUB_TOKEN", "environment-token")

	if err := os.WriteFile(githubTokenFile, []byte("legacy-token"), 0o600); err != nil {
		t.Fatalf("write legacy credential: %v", err)
	}
	if got := readGitHubToken(); got != "environment-token" {
		t.Fatalf("token without OAuth credential = %q, want environment token", got)
	}

	if err := os.WriteFile(githubOAuthTokenFile, []byte("oauth-token"), 0o600); err != nil {
		t.Fatalf("write OAuth credential: %v", err)
	}
	if got := readGitHubToken(); got != "oauth-token" {
		t.Fatalf("token with OAuth credential = %q, want OAuth token", got)
	}

	if err := os.Remove(githubOAuthTokenFile); err != nil {
		t.Fatalf("remove OAuth credential: %v", err)
	}
	t.Setenv("GITHUB_TOKEN", "")
	if got := readGitHubToken(); got != "legacy-token" {
		t.Fatalf("token without environment or OAuth credential = %q, want legacy token", got)
	}
}
