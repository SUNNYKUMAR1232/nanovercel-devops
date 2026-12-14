package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCleanupAndPanelHistory(t *testing.T) {
	old, file := appState, stateFile
	defer func() { appState, stateFile = old, file }()
	stateFile = t.TempDir() + "/state.json"
	p := Project{ID: "app", MachineID: "vm", DeletedAt: "today"}
	panel := Project{ID: "__control_plane__"}
	appState = State{Projects: []Project{p}, Deployments: []DeploymentRecord{
		{ID: "a", ProjectID: p.ID, MachineID: "vm", MachineAction: "remove", Status: "queued"},
		{ID: "b", ProjectID: panel.ID, Status: "ready"},
	}}
	if len(visibleHistory(SessionClaims{TenantID: "other", UserID: "admin"}, []Project{p}, appState.Deployments)) != 1 ||
		len(visibleHistory(SessionClaims{TenantID: "default", UserID: "admin", Role: "owner"}, nil, appState.Deployments)) != 1 {
		t.Fatal("incorrect history visibility")
	}
	check := func(project Project, id, action string, want int) {
		w := httptest.NewRecorder()
		controlDeployment(w, project, id, action)
		if w.Code != want {
			t.Fatalf("%s: %d", action, w.Code)
		}
	}
	check(panel, "b", "retry", 404)
	check(panel, "b", "delete-job", 200)
	check(p, "a", "delete-job", 409)
	check(p, "a", "cancel", 200)
	queueProjectRemovalLocked(p.ID, p.MachineID)
	check(p, "a", "delete-job", 200)
	if len(appState.Deployments) != 1 || appState.Deployments[0].Status != "queued" || len(appState.Projects) != 1 {
		t.Fatal("cleanup retry or record deletion failed")
	}
}

func TestRemoteCancelBeforeActivation(t *testing.T) {
	old, file := appState, stateFile
	defer func() { appState, stateFile = old, file }()
	stateFile = t.TempDir() + "/state.json"
	p := Project{ID: "app", MachineID: "remote", TenantID: "one"}
	appState = State{Projects: []Project{p}, Machines: []Machine{{ID: "remote", TenantID: "one", AgentToken: "test"}},
		Deployments: []DeploymentRecord{{ID: "d", ProjectID: "app", MachineID: "remote", Status: "running", Stage: "build", CanCancel: true}}}
	controlDeployment(httptest.NewRecorder(), p, "d", "cancel")
	w := httptest.NewRecorder()
	handleMachineJobReport(w, httptest.NewRequest("POST", "/", strings.NewReader(`{"token":"test","deploymentId":"d","stage":"systemd"}`)))
	if !strings.Contains(w.Body.String(), `"cancelled":true`) || appState.Deployments[0].Status != "cancelled" {
		t.Fatal(w.Body.String())
	}
}

func TestJobLifecycle(t *testing.T) {
	old, file := appState, stateFile
	defer func() { appState, stateFile = old, file }()
	stateFile = t.TempDir() + "/state.json"
	p := Project{ID: "app", MachineID: "remote", TenantID: "one"}
	appState = State{Projects: []Project{p}, Machines: []Machine{{ID: "remote", TenantID: "one"}}}
	queueRuntimeAction(httptest.NewRecorder(), p, "stop")
	d := appState.Deployments[0]
	if d.MachineAction != "stop" || d.MachineID != "remote" {
		t.Fatal("wrong target")
	}
	check := func(project Project, action string, want int) {
		w := httptest.NewRecorder()
		controlDeployment(w, project, d.ID, action)
		if w.Code != want {
			t.Fatalf("%s: %d", action, w.Code)
		}
	}
	check(Project{ID: "other"}, "cancel", 404)
	check(p, "delete-job", 409)
	check(p, "cancel", 200)
	check(p, "retry", 202)
	check(p, "delete-job", 200)
	if len(appState.Deployments) != 1 || appState.Deployments[0].ID == d.ID || len(appState.Projects) != 1 {
		t.Fatal("wrong record deleted")
	}
}
