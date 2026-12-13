package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRoutingRepair(t *testing.T) {
	old, file := appState, stateFile
	defer func() { appState, stateFile = old, file }()
	stateFile = t.TempDir() + "/state.json"
	now := time.Now().UTC()
	p := Project{ID: "app", TenantID: "t", Stack: "compose", MachineID: "new", ActiveMachineID: "old", Host: "app.example.org", Port: 8180, LastStatus: "failed"}
	appState = State{Projects: []Project{p}, Machines: []Machine{{ID: "old", TenantID: "t", AgentToken: "old"}, {ID: "new", TenantID: "t", AgentToken: "new"}}, Deployments: []DeploymentRecord{{ID: "dep", ProjectID: "app", Status: "failed", MachineID: "new", PreviousMachineID: "old", FinishedAt: now.Add(-time.Minute).Format(time.RFC3339)}}}
	post := func(handler http.HandlerFunc, data string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		handler(w, httptest.NewRequest("POST", "/", strings.NewReader(data)))
		if w.Code != 200 {
			t.Fatal(w.Code)
		}
		return w
	}
	config := func(machine string) bool {
		w := post(handleMachineConfig, `{"token":"`+machine+`"}`)
		var cfg MachineRuntimeConfig
		if json.Unmarshal(w.Body.Bytes(), &cfg) != nil {
			t.Fatal("invalid config")
		}
		return len(cfg.Projects) == 1 && cfg.Projects[0].ID == "app"
	}
	if config("new") || !config("old") {
		t.Fatal("premature route")
	}
	if !strings.Contains(post(handleMachineHeartbeat, `{"token":"new"}`).Body.String(), `"app"`) {
		t.Fatal("no target probe")
	}
	if plan := routingRepairLocked(p, time.Now()); plan == nil || plan.Blocked == "" {
		t.Fatal("unverified target allowed")
	}
	post(handleMachineHeartbeat, `{"token":"new","projectChecks":{"app":{"port":8180,"path":"/","code":200}}}`)
	plan := routingRepairLocked(p, time.Now())
	if plan == nil || plan.Blocked != "" {
		t.Fatal("healthy target rejected")
	}
	claims := SessionClaims{TenantID: "t", Role: "owner", UserID: "u"}
	request := func(tenant, role string, plan routingRepair) int {
		data, _ := json.Marshal(plan)
		req := httptest.NewRequest("POST", "/", bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: "nv_session", Value: signTenantSession(SessionClaims{TenantID: tenant, Role: role, UserID: "u"})})
		w := httptest.NewRecorder()
		requireAuth(handleRoutingRepair)(w, req)
		return w.Code
	}
	if request("other", "owner", *plan) != 404 || request("t", "member", *plan) != 403 {
		t.Fatal("permissions")
	}
	stale := *plan
	stale.To = "third"
	if request("t", "owner", stale) != 409 {
		t.Fatal("stale confirmation accepted")
	}
	appState.Deployments[0].Status = "running"
	if request("t", "owner", *plan) != 409 {
		t.Fatal("active job allowed")
	}
	appState.Deployments[0].Status = "failed"
	if routingRepairLocked(p, time.Now().Add(91*time.Second)).Blocked == "" {
		t.Fatal("stale health accepted")
	}
	path := stateFile
	stateFile = t.TempDir() + "/missing/state.json"
	if request("t", "owner", *plan) != 500 || appState.Projects[0].ActiveMachineID != "old" || appState.Deployments[0].Log != "" {
		t.Fatal("failed write not rolled back")
	}
	stateFile = path
	if code, _ := repairRoutingLocked(claims, *plan); code != 200 || !config("new") || config("old") {
		t.Fatal("route did not move", code)
	}
	if len(appState.Deployments) != 1 || appState.Deployments[0].Status != "failed" || !strings.Contains(appState.Deployments[0].Log, "Routing switched") || request("t", "owner", *plan) != 409 {
		t.Fatal("history or replay")
	}
}
