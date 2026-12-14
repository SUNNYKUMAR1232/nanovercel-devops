package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSaveProjectEnvironmentWithoutDeploy(t *testing.T) {
	old, file := appState, stateFile
	t.Cleanup(func() { appState, stateFile = old, file })
	stateFile = t.TempDir() + "/state.json"
	appState = State{Projects: []Project{{ID: "app", TenantID: "workspace", MachineID: "remote", EnvVars: map[string]string{"LABEL": "old"}}}}
	for _, test := range []struct {
		tenant string
		status int
	}{{"other", 404}, {"workspace", 200}} {
		req := httptest.NewRequest(http.MethodPut, "/api/projects/env", strings.NewReader(`{"projectId":"app","merge":true,"envVars":{"LABEL":"new"}}`))
		req.AddCookie(&http.Cookie{Name: "nv_session", Value: signTenantSession(SessionClaims{UserID: "user", TenantID: test.tenant})})
		w := httptest.NewRecorder()
		handleProjectEnv(w, req)
		if w.Code != test.status || len(appState.Deployments) != 0 {
			t.Fatalf("status %d, want %d; deployments %d", w.Code, test.status, len(appState.Deployments))
		}
	}
	if appState.Projects[0].EnvVars["LABEL"] != "new" {
		t.Fatal("environment change was not saved")
	}
}
