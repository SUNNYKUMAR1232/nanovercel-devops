package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func setupRouterAssets(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("dashboard"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NANOVERCEL_WEB_DIR", dir)
}

func TestRouterAccess(t *testing.T) {
	setupRouterAssets(t)
	for _, enabled := range []string{"false", "true"} {
		t.Setenv("NANOVERCEL_ALLOW_REGISTRATION", enabled)
		t.Setenv("NANOVERCEL_ALLOW_GOOGLE", enabled)
		mux := newRouter()
		for _, path := range []string{"/api/auth/register", "/api/auth/google", "/api/auth/google/callback"} {
			_, pattern := mux.Handler(httptest.NewRequest("GET", path, nil))
			if (pattern == path) != (enabled == "true") {
				t.Errorf("%s enabled=%s matched %q", path, enabled, pattern)
			}
		}
		for _, path := range []string{"/healthz", "/api/metrics", "/api/projects", "/api/projects/env", "/api/projects/primary", "/api/projects/action", "/api/projects/logs", "/api/projects/logs/stream", "/api/deployments/log", "/api/deployments/stream", "/api/backups/create", "/api/backups/download", "/api/tunnel", "/api/system/cleanup"} {
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
			want := 401
			if path == "/healthz" {
				want = 200
			}
			if rec.Code != want {
				t.Errorf("%s got %d, want %d", path, rec.Code, want)
			}
		}
	}
}

func TestControlPlaneIsolation(t *testing.T) {
	setupRouterAssets(t)
	mux := newRouter()
	old := appState
	defer func() { appState = old }()
	appState = State{
		MainDomain:  "panel.example.org",
		Machines:    []Machine{{ID: "mine", TenantID: "workspace"}, {ID: "other", TenantID: "default"}},
		Deployments: []DeploymentRecord{{ID: "panel", ProjectID: "__control_plane__"}},
		Incidents:   []IncidentRecord{{ProjectID: "__control_plane__"}, {ProjectID: "other"}},
	}
	request := func(claims SessionClaims, path string, want int) map[string]json.RawMessage {
		t.Helper()
		req := httptest.NewRequest("GET", "/api/"+path, nil)
		req.AddCookie(&http.Cookie{Name: "nv_session", Value: signTenantSession(claims)})
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s for %s/%s got %d want %d", path, claims.TenantID, claims.Role, w.Code, want)
		}
		var body map[string]json.RawMessage
		if want == 200 && json.Unmarshal(w.Body.Bytes(), &body) != nil {
			t.Fatalf("%s: expected JSON", path)
		}
		return body
	}
	owner := SessionClaims{UserID: "new", TenantID: "workspace", Role: "owner"}
	admin := SessionClaims{UserID: "admin", TenantID: "default", Role: "owner"}
	for _, user := range []SessionClaims{owner, {UserID: "admin", TenantID: "workspace", Role: "owner"}, {UserID: "other", TenantID: "default", Role: "owner"}, {UserID: "admin", TenantID: "default", Role: "member"}} {
		for _, path := range []string{"admin/matrix", "admin/secrets", "monitoring/beszel/overview", "monitoring/beszel/history", "monitoring/alerts", "projects/primary", "backups/create", "backups/download", "tunnel", "domains/check", "domains/auto-dns", "ai/config", "ai/models", "ai/autofix", "security", "security/block", "security/cloudflare", "system/cleanup", "machines/services?id=__host__"} {
			request(user, path, 403)
		}
		for _, path := range []string{"projects/logs?id=__control_plane__", "projects/logs/stream?projectId=__control_plane__", "deployments/log?id=panel", "deployments/stream?id=panel"} {
			request(user, path, 404)
		}
		if request(user, "auth/me", 200)["publicIp"] != nil {
			t.Fatal("host IP returned")
		}
		m := request(user, "metrics", 200)
		for _, k := range []string{"metrics", "history", "postgres", "diskBreakdown", "tunnel", "security", "dnsAuto", "mainDomainRoot", "mainDomainWildcard"} {
			if m[k] != nil {
				t.Errorf("host field %s returned", k)
			}
		}
		if string(m["projects"]) != "[]" || string(m["deployments"]) != "[]" || string(m["incidents"]) != "[]" || string(m["mainDomain"]) != "\"\"" {
			t.Fatal("unexpected workspace data")
		}
		fleet := request(user, "machines", 200)
		if string(fleet["includeHost"]) != "false" || string(fleet["hostDeployable"]) != "false" {
			t.Fatal("host enabled")
		}
	}
	appState.Projects = []Project{{ID: "app", TenantID: "workspace", MachineID: "mine", DeletedAt: "removed"}, {ID: "private", TenantID: "default"}}
	appState.Incidents = append(appState.Incidents, IncidentRecord{ProjectID: "app"})
	scoped := request(owner, "metrics", 200)
	var projects []Project
	var incidents []IncidentRecord
	if json.Unmarshal(scoped["projects"], &projects) != nil || len(projects) != 1 || projects[0].ID != "app" ||
		json.Unmarshal(scoped["incidents"], &incidents) != nil || len(incidents) != 1 || incidents[0].ProjectID != "app" {
		t.Fatal("workspace project or incident scope changed")
	}
	var machines []Machine
	if json.Unmarshal(request(owner, "machines", 200)["machines"], &machines) != nil || len(machines) != 1 || machines[0].ID != "mine" {
		t.Fatal("workspace machine missing")
	}
	if string(request(admin, "machines", 200)["includeHost"]) != "true" || request(admin, "auth/me", 200)["publicIp"] == nil {
		t.Fatal("admin lost access")
	}
	request(admin, "machines/services?id=mine", 200)
}
