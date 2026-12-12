package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestDashboardAuthentication(t *testing.T) {
	oldUser, oldPass, cfg := adminUsername, adminPassword, appState.Security
	defer func() { adminUsername, adminPassword, appState.Security = oldUser, oldPass, cfg }()
	adminUsername, adminPassword, appState.Security = "operator", randomHex(24), defaultSecurityConfig()
	protected := requireAuth(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	for _, value := range []string{"", "invalid"} {
		r := httptest.NewRequest("GET", "/", nil)
		if value != "" {
			r.AddCookie(&http.Cookie{Name: "nv_session", Value: value})
		}
		w := httptest.NewRecorder()
		protected(w, r)
		if w.Code != 401 {
			t.Fatal("anonymous access allowed")
		}
	}
	for _, name := range []string{"", "admin", "operator"} {
		r := httptest.NewRequest("POST", "/", strings.NewReader(`{"username":"`+name+`","password":"`+adminPassword+`"}`))
		w := httptest.NewRecorder()
		handlePasswordLogin(w, r)
		if name != "operator" {
			if w.Code != 401 {
				t.Fatalf("unexpected login status %d", w.Code)
			}
			continue
		}
		if w.Code != 200 {
			t.Fatal(w.Code)
		}
		r = httptest.NewRequest("GET", "/", nil)
		r.AddCookie(w.Result().Cookies()[0])
		w = httptest.NewRecorder()
		protected(w, r)
		if w.Code != 204 {
			t.Fatal("valid session rejected")
		}
	}
}

type loginTransport func(*http.Request) (*http.Response, error)

func (f loginTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestGitHubLogin(t *testing.T) {
	oldState, oldFile := appState, stateFile
	defer func() { appState, stateFile = oldState, oldFile }()
	stateFile = t.TempDir() + "/state.json"
	appState = State{}
	t.Setenv("NANOVERCEL_ALLOW_REGISTRATION", "false")
	t.Setenv("GITHUB_CLIENT_ID", randomHex(12))
	t.Setenv("GITHUB_CLIENT_SECRET", randomHex(24))
	t.Setenv("NANOVERCEL_GITHUB_USER_ID", "42")
	original := githubLoginClient
	defer func() { githubLoginClient = original }()
	calls := 0
	githubLoginClient = &http.Client{Transport: loginTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		body := `{"id":42,"login":"demo"}`
		if r.Method == "POST" {
			if r.FormValue("code_verifier") == "" {
				t.Fatal("missing PKCE verifier")
			}
			body = `{"scope":"repo","access_token":"` + randomHex(32) + `"}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	for _, tc := range []struct {
		stateOK bool
		id      string
		want    bool
	}{{false, "42", false}, {true, "43", false}, {true, "42", true}} {
		t.Setenv("NANOVERCEL_GITHUB_USER_ID", tc.id)
		w := httptest.NewRecorder()
		handleGitHubOAuthStart(w, httptest.NewRequest("GET", "/", nil))
		u, err := url.Parse(w.Header().Get("Location"))
		if err != nil || u.Query().Get("scope") != "repo" || u.Query().Get("code_challenge") == "" {
			t.Fatal("unexpected OAuth request")
		}
		state := u.Query().Get("state")
		if !tc.stateOK {
			state = "bad"
		}
		r := httptest.NewRequest("GET", "/?code=test&state="+state, nil)
		r.AddCookie(w.Result().Cookies()[0])
		w = httptest.NewRecorder()
		handleGitHubOAuthCallback(w, r)
		if !tc.stateOK && calls != 0 {
			t.Fatal("invalid state exchanged")
		}
		got := false
		for _, cookie := range w.Result().Cookies() {
			if cookie.Name == "nv_session" {
				claims, ok := parseSessionClaims(cookie.Value)
				got = ok && claims.UserID == "admin"
			}
		}
		if got != tc.want {
			t.Fatalf("unexpected session for case %+v", tc)
		}
	}
}

func TestGithubWorkspaceIsolation(t *testing.T) {
	oldState, oldFile := appState, stateFile
	defer func() { appState, stateFile = oldState, oldFile }()
	stateFile = t.TempDir() + "/state.json"
	appState = State{}
	t.Setenv("NANOVERCEL_ALLOW_REGISTRATION", "true")
	t.Setenv("NANOVERCEL_GITHUB_USER_ID", "")
	a, err := githubAccount(101, "alice", "first", nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := githubAccount(102, "bob", "second", nil)
	if err != nil || a.TenantID == b.TenantID {
		t.Fatal("expected separate workspaces", err)
	}
	if _, err := githubAccount(101, "alice", "overwrite", &b); err == nil {
		t.Fatal("duplicate account link accepted")
	}
	t.Setenv("NANOVERCEL_ALLOW_REGISTRATION", "false")
	again, err := githubAccount(101, "renamed", "new", nil)
	if err != nil || githubKey(a) != githubKey(again) {
		t.Fatal("returning user lost workspace", err)
	}
	for _, tc := range []struct{ user, tenant, want string }{{a.UserID, a.TenantID, "new"}, {b.UserID, b.TenantID, "second"}, {a.UserID, b.TenantID, ""}} {
		if _, got := projectGithub(Project{OwnerUserID: tc.user, TenantID: tc.tenant}); got != tc.want {
			t.Fatal("incorrect project credential")
		}
	}
}
