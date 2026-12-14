package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestRouterAccess(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("dashboard"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NANOVERCEL_WEB_DIR", dir)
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
