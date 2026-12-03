package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"testing"
)

func setGoogleOAuthTestState(t *testing.T, state State, file string) {
	t.Helper()
	mu.Lock()
	previousState, previousFile := appState, stateFile
	appState, stateFile = state, file
	mu.Unlock()
	t.Cleanup(func() {
		mu.Lock()
		appState, stateFile = previousState, previousFile
		mu.Unlock()
	})
}

func TestGoogleAccountClaimsCreatesAndReusesWorkspace(t *testing.T) {
	stateFile := filepath.Join(t.TempDir(), "state.json")
	setGoogleOAuthTestState(t, State{}, stateFile)

	first, status, err := googleAccountClaims("new@example.com", "google-sub", "New User")
	if err != nil || status != http.StatusCreated {
		t.Fatalf("first sign-in = (%+v, %d, %v), want created", first, status, err)
	}
	second, status, err := googleAccountClaims("new@example.com", "google-sub", "New User")
	if err != nil || status != http.StatusOK {
		t.Fatalf("second sign-in = (%+v, %d, %v), want existing account", second, status, err)
	}
	if first.UserID != second.UserID || first.TenantID != second.TenantID {
		t.Fatalf("sign-ins created different accounts: first=%+v second=%+v", first, second)
	}

	mu.RLock()
	defer mu.RUnlock()
	if len(appState.Users) != 1 || len(appState.Tenants) != 1 {
		t.Fatalf("expected one user and workspace, got %d users and %d workspaces", len(appState.Users), len(appState.Tenants))
	}
	if appState.Users[0].GoogleSub != "google-sub" || appState.Users[0].Role != "owner" {
		t.Fatalf("unexpected Google account record: %+v", appState.Users[0])
	}
}

func TestGoogleAccountClaimsLinksExistingEmailAndRejectsAnotherSubject(t *testing.T) {
	setGoogleOAuthTestState(t, State{
		Tenants: []Tenant{{ID: "tenant-1", Name: "Existing"}},
		Users: []TenantUser{{
			ID: "user-1", Email: "person@example.com", PasswordHash: "existing-hash",
			Salt: "existing-salt", TenantID: "tenant-1", Role: "owner",
		}},
	}, filepath.Join(t.TempDir(), "state.json"))

	claims, status, err := googleAccountClaims("PERSON@example.com", "google-sub", "Person")
	if err != nil || status != http.StatusOK {
		t.Fatalf("link sign-in = (%+v, %d, %v), want linked account", claims, status, err)
	}
	if claims.UserID != "user-1" || claims.TenantID != "tenant-1" {
		t.Fatalf("Google sign-in did not reuse the existing workspace: %+v", claims)
	}

	_, status, err = googleAccountClaims("person@example.com", "different-sub", "Person")
	if err == nil || status != http.StatusConflict {
		t.Fatalf("different subject = (%d, %v), want conflict", status, err)
	}

	mu.RLock()
	defer mu.RUnlock()
	if len(appState.Users) != 1 || appState.Users[0].GoogleSub != "google-sub" || appState.Users[0].PasswordHash != "existing-hash" {
		t.Fatalf("existing account changed unexpectedly: %+v", appState.Users)
	}
}

func TestGoogleAccountClaimsRollsBackWhenStateCannotBeSaved(t *testing.T) {
	stateFile := filepath.Join(t.TempDir(), "missing", "state.json")
	setGoogleOAuthTestState(t, State{}, stateFile)

	_, status, err := googleAccountClaims("new@example.com", "google-sub", "New User")
	if err == nil || status != http.StatusInternalServerError {
		t.Fatalf("unsaved sign-in = (%d, %v), want internal server error", status, err)
	}
	mu.RLock()
	defer mu.RUnlock()
	if len(appState.Users) != 0 || len(appState.Tenants) != 0 {
		t.Fatalf("failed persistence left an in-memory account: %+v", appState)
	}
}

func TestGoogleOAuthStartRequiresConfiguredCredentials(t *testing.T) {
	t.Setenv("GOOGLE_CLIENT_ID", "")
	t.Setenv("GOOGLE_CLIENT_SECRET", "")
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "https://console.example.com/api/auth/google", nil)

	handleGoogleOAuthStart(recorder, request)

	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusServiceUnavailable)
	}
}

func TestGoogleOAuthStartSetsSecureStateCookie(t *testing.T) {
	t.Setenv("GOOGLE_CLIENT_ID", "client-id")
	t.Setenv("GOOGLE_CLIENT_SECRET", "client-secret")
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "https://console.example.com/api/auth/google", nil)
	request.Header.Set("X-Forwarded-Proto", "https")

	handleGoogleOAuthStart(recorder, request)

	if recorder.Code != http.StatusFound {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusFound)
	}
	location, err := url.Parse(recorder.Header().Get("Location"))
	if err != nil {
		t.Fatalf("parse redirect location: %v", err)
	}
	if location.Host != "accounts.google.com" || location.Query().Get("redirect_uri") != "https://console.example.com/api/auth/google/callback" {
		t.Fatalf("unexpected Google authorization redirect: %s", location)
	}
	cookies := recorder.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != googleOAuthStateCookie || !cookies[0].Secure || !cookies[0].HttpOnly {
		t.Fatalf("expected secure HTTP-only OAuth state cookie, got %+v", cookies)
	}
	if cookies[0].Value == "" || cookies[0].Value != location.Query().Get("state") {
		t.Fatal("state cookie and authorization state do not match")
	}
}

func TestGoogleOAuthCallbackRejectsMismatchedState(t *testing.T) {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "https://console.example.com/api/auth/google/callback?state=wrong&code=test", nil)
	request.AddCookie(&http.Cookie{Name: googleOAuthStateCookie, Value: "expected"})
	request.Header.Set("X-Forwarded-Proto", "https")

	handleGoogleOAuthCallback(recorder, request)

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusBadRequest)
	}
	cookies := recorder.Result().Cookies()
	if len(cookies) != 1 || cookies[0].MaxAge >= 0 {
		t.Fatalf("expected OAuth state cookie to be cleared, got %+v", cookies)
	}
}
