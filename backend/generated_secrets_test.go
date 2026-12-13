package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGeneratedSecrets(t *testing.T) {
	old := appState
	defer func() { appState = old }()
	t.Setenv("NANOVERCEL_SECRET_KEY", strings.Repeat("k", 32))
	p := Project{ID: "test", TenantID: "a", GeneratedSecrets: []string{"JWT_SECRET", "DB_PASSWORD"}, EnvVars: map[string]string{"DB_PASSWORD": "provided"}}
	if err := generateMissingSecrets(&p); err != nil || len(p.EnvVars["JWT_SECRET"]) != 64 || p.EnvVars["DB_PASSWORD"] != "provided" || len(p.GeneratedSecrets) != 1 {
		t.Fatal("generation failed", err)
	}
	appState.Projects = []Project{p}
	data, err := appState.MarshalJSON()
	if err != nil || strings.Contains(string(data), p.EnvVars["JWT_SECRET"]) || appState.Projects[0].EnvVars["JWT_SECRET"] != p.EnvVars["JWT_SECRET"] {
		t.Fatal("state serialization must encrypt the copy and preserve live secrets", err)
	}
	for _, tc := range []struct {
		tenant, role, name string
		code               int
	}{
		{"a", "owner", "JWT_SECRET", 200}, {"b", "owner", "JWT_SECRET", 404}, {"a", "member", "JWT_SECRET", 403}, {"a", "owner", "DB_PASSWORD", 404},
	} {
		r := httptest.NewRequest("POST", "/", strings.NewReader(`{"projectId":"test","name":"`+tc.name+`"}`))
		r.Header.Set("Content-Type", "application/json")
		r.AddCookie(&http.Cookie{Name: "nv_session", Value: signTenantSession(SessionClaims{TenantID: tc.tenant, Role: tc.role})})
		w := httptest.NewRecorder()
		revealGeneratedSecret(w, r)
		if w.Code != tc.code || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), p.EnvVars["JWT_SECRET"]) != (tc.code == 200) {
			t.Fatal(tc, w.Code)
		}
	}
	p.keepGeneratedSecrets(map[string]string{"JWT_SECRET": "replacement"})
	if len(p.GeneratedSecrets) > 0 {
		t.Fatal("replacement still revealable")
	}
}
