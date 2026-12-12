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

func TestGitHubDeployReconnect(t *testing.T) {
	old, file, client := appState, stateFile, githubLoginClient
	defer func() { appState, stateFile, githubLoginClient = old, file, client }()
	stateFile = t.TempDir() + "/state.json"
	appState = State{}
	t.Setenv("GITHUB_CLIENT_ID", "test")
	t.Setenv("GITHUB_CLIENT_SECRET", "test")
	t.Setenv("NANOVERCEL_GITHUB_USER_ID", "42")
	admin, err := githubAccount(42, "demo", "test-old", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ response, dest string }{
		{`{"error":"bad_verification_code"}`, "/?login=failed&reason=expired"},
		{`{"error":"incorrect_client_credentials"}`, "/?login=failed&reason=configuration"},
		{`{"access_token":"test-new","scope":"read:user"}`, "/?login=failed&reason=scope"},
		{`{"access_token":"test-new","scope":"repo"}`, "/?deploy=1#/projects"},
	} {
		githubLoginClient = &http.Client{Transport: loginTransport(func(r *http.Request) (*http.Response, error) {
			body := tc.response
			if r.Method == "GET" {
				body = `{"id":42,"login":"demo"}`
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		})}
		session := &http.Cookie{Name: "nv_session", Value: signTenantSession(admin)}
		start := httptest.NewRequest("GET", "/api/auth/github?link=1&return=deploy", nil)
		start.AddCookie(session)
		w := httptest.NewRecorder()
		handleGitHubOAuthStart(w, start)
		redirect, err := w.Result().Location()
		if err != nil {
			t.Fatal(err)
		}
		callback := httptest.NewRequest("GET", "/api/auth/github/callback?code=test&state="+redirect.Query().Get("state"), nil)
		callback.AddCookie(session)
		callback.AddCookie(w.Result().Cookies()[0])
		w = httptest.NewRecorder()
		handleGitHubOAuthCallback(w, callback)
		if got := w.Header().Get("Location"); got != tc.dest {
			t.Fatalf("expected %s, got %s", tc.dest, got)
		}
	}
}

func TestRepositoryAccessSeparateFromAdminSignIn(t *testing.T) {
	old, file := appState, stateFile
	defer func() { appState, stateFile = old, file }()
	stateFile = t.TempDir() + "/state.json"
	appState = State{}
	t.Setenv("NANOVERCEL_ALLOW_REGISTRATION", "false")
	t.Setenv("NANOVERCEL_GITHUB_USER_ID", "42")
	admin, err := githubAccount(42, "owner", "original", nil)
	if err != nil {
		t.Fatal(err)
	}
	user := SessionClaims{TenantID: "primary", UserID: "member", Role: "member"}
	if got, err := githubAccount(42, "owner", "personal-grant", &user); err != nil || githubKey(got) != githubKey(user) || got.Role != user.Role {
		t.Fatal("connecting the pinned ID changed the workspace or role", err)
	}
	if appState.GitHubLinks[githubKey(user)].Subject != 0 {
		t.Fatal("repository link created a sign-in identity")
	}
	if _, err := githubAccount(99, "repositories", "admin-grant", &admin); err != nil {
		t.Fatal(err)
	}
	if _, err := githubAccount(99, "repositories", "other", nil); err == nil {
		t.Fatal("repository authorization granted dashboard sign-in")
	}
	if got, err := githubAccount(42, "owner", "login", nil); err != nil || githubKey(got) != githubKey(admin) {
		t.Fatal("administrator sign-in changed", err)
	}
	if _, tok := githubConnection(admin); tok != "admin-grant" {
		t.Fatal("admin sign-in replaced the selected repository account")
	}
	if _, tok := githubConnection(user); tok != "personal-grant" {
		t.Fatal("workspace connection changed")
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
	if _, err := githubAccount(101, "alice", "separate-grant", &b); err != nil {
		t.Fatal(err)
	}
	if appState.GitHubLinks[githubKey(b)].Subject != 102 {
		t.Fatal("repository connection changed the dashboard identity")
	}
	if _, token := githubConnection(a); token != "first" {
		t.Fatal("connecting in another workspace overwrote the original connection")
	}
	t.Setenv("NANOVERCEL_ALLOW_REGISTRATION", "false")
	again, err := githubAccount(101, "renamed", "new", nil)
	if err != nil || githubKey(a) != githubKey(again) {
		t.Fatal("returning user lost workspace", err)
	}
	for _, tc := range []struct{ user, tenant, want string }{{a.UserID, a.TenantID, "new"}, {b.UserID, b.TenantID, "separate-grant"}, {a.UserID, b.TenantID, ""}} {
		if _, got := projectGithub(Project{OwnerUserID: tc.user, TenantID: tc.tenant}); got != tc.want {
			t.Fatal("incorrect project credential")
		}
	}
}
