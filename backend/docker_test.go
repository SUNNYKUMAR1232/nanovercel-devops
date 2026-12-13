package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDockerAuditFlow(t *testing.T) {
	old, file, reports, outputs := appState, stateFile, dockerReports, dockerOutputs
	defer func() { appState, stateFile, dockerReports, dockerOutputs = old, file, reports, outputs }()
	dockerReports = map[string]dockerReport{}
	dockerOutputs = map[string]dockerOutput{}
	stateFile = filepath.Join(t.TempDir(), "state.json")
	appState = State{Machines: []Machine{{ID: "a", TenantID: "one", AgentToken: "first", LastSeen: time.Now().UTC().Format(time.RFC3339)}, {ID: "b", AgentToken: "second"}}}
	target := strings.Repeat("a", 64)
	poll := func(token, id string, protected bool) string {
		report := dockerReport{Available: true, Containers: []dockerContainer{{ID: target, Name: "site", Protected: protected}}}
		payload, _ := json.Marshal(map[string]any{"token": token, "report": report, "id": id, "status": "done", "output": "sample log"})
		w := httptest.NewRecorder()
		pollDocker(w, httptest.NewRequest("POST", "/", strings.NewReader(string(payload))))
		if w.Code != 200 {
			t.Fatal(w.Code)
		}
		return w.Body.String()
	}
	send := func(tenant, role, action string, want int) {
		r := httptest.NewRequest("POST", "/?id=a", strings.NewReader(`{"action":"`+action+`","target":"`+target+`"}`))
		r.Header.Set("Content-Type", "application/json")
		r.AddCookie(&http.Cookie{Name: "nv_session", Value: signTenantSession(SessionClaims{TenantID: tenant, Role: role, UserID: "user"})})
		w := httptest.NewRecorder()
		handleDocker(w, r)
		if w.Code != want {
			t.Fatalf("%s got %d want %d", action, w.Code, want)
		}
	}
	poll("first", "", true)
	send("two", "owner", "start", 404)
	send("one", "member", "start", 403)
	send("one", "owner", "remove", 403)
	poll("first", "", false)
	send("one", "owner", "invalid", 400)
	send("one", "owner", "start", 202)
	containerID := target
	target = appState.DockerHistory["a"][0].ID
	send("one", "owner", "delete-job", 409)
	send("two", "owner", "cancel-job", 404)
	send("one", "owner", "cancel-job", 204)
	cancelledID := target
	target = containerID
	if strings.Contains(poll("first", "", false), cancelledID) {
		t.Fatal("cancelled job dispatched")
	}
	target = cancelledID
	send("one", "owner", "delete-job", 204)
	target = containerID
	send("one", "owner", "logs", 202)
	send("one", "owner", "logs", 409)
	id := appState.DockerHistory["a"][0].ID
	if strings.Contains(poll("second", "", false), id) || !strings.Contains(poll("first", "", false), id) || strings.Contains(poll("first", "", false), id) {
		t.Fatal("incorrect job delivery")
	}
	poll("second", id, false)
	if appState.DockerHistory["a"][0].Status != "running" {
		t.Fatal("foreign completion")
	}
	poll("first", id, false)
	for _, query := range []string{"", "&logRequest=other", "&logRequest=" + id} {
		r := httptest.NewRequest("GET", "/?id=a"+query, nil)
		r.AddCookie(&http.Cookie{Name: "nv_session", Value: signTenantSession(SessionClaims{TenantID: "one", Role: "owner", UserID: "user"})})
		w := httptest.NewRecorder()
		handleDocker(w, r)
		if w.Code != 200 || strings.Contains(w.Body.String(), "sample log") != (query == "&logRequest="+id) {
			t.Fatalf("unexpected log visibility for %q", query)
		}
	}
	raw, err := os.ReadFile(stateFile)
	var disk State
	if err != nil || json.Unmarshal(raw, &disk) != nil || disk.DockerHistory["a"][0].Status != "done" || strings.Contains(string(raw), "sample log") {
		t.Fatal("audit persistence")
	}
	send("one", "owner", "restart", 202)
	if dockerHistory("a", time.Now().Add(3*time.Minute))[0].Status != "expired" {
		t.Fatal("stale action")
	}
}

func TestDockerTargets(t *testing.T) {
	if _, code := dockerTarget("cleanup", "unused", dockerReport{}); code == 200 {
		t.Fatal("cleanup accepted for an older agent")
	}
	report := dockerReport{Stacks: []string{"site"}, Cleanup: true}
	for _, tc := range []struct {
		action, target string
		status         int
	}{
		{"cleanup", "unused", 200}, {"cleanup", "volumes", 400},
		{"stack-up", "site", 200}, {"stack-up", "other", 400}, {"pull", "example/site:v1", 200},
		{"remove-volume", "-a", 400}, {"create-network", "network", 200}, {"start", "name", 400},
	} {
		if _, status := dockerTarget(tc.action, tc.target, report); status != tc.status {
			t.Errorf("%s %s: %d", tc.action, tc.target, status)
		}
	}
}
