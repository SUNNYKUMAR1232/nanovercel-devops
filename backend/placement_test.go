package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestParallelMachineClaims(t *testing.T) {
	old, file := appState, stateFile
	defer func() { appState, stateFile = old, file }()
	stateFile = t.TempDir() + "/state.json"
	appState = State{Machines: []Machine{{ID: "m", TenantID: "t", AgentToken: "a"}}}
	for _, id := range []string{"x", "y"} {
		appState.Projects = append(appState.Projects, Project{ID: id, TenantID: "t", MachineID: "m"})
	}
	for _, id := range []string{"y1", "x2", "x1"} {
		appState.Deployments = append(appState.Deployments, DeploymentRecord{ID: id, MachineID: "m", ProjectID: id[:1], Status: "queued"})
	}
	claim := func(want string) {
		t.Helper()
		w := httptest.NewRecorder()
		handleMachineJobClaim(w, httptest.NewRequest("POST", "/", strings.NewReader(`{"token":"a"}`)))
		var res struct{ Job MachineDeploymentJob }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &res) != nil || res.Job.DeploymentID != want {
			t.Fatalf("wanted %q, got %s", want, w.Body.String())
		}
	}
	claim("x1")
	claim("y1")
	claim("")
	stamp := time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)
	appState.Deployments[0].ClaimedAt = stamp
	appState.Deployments[2].ClaimedAt = stamp
	w := httptest.NewRecorder()
	handleMachineHeartbeat(w, httptest.NewRequest("POST", "/", strings.NewReader(`{"token":"a","jobIds":["x1","finished","y1"]}`)))
	if w.Code != 200 || appState.Deployments[0].ClaimedAt == stamp || appState.Deployments[2].ClaimedAt == stamp {
		t.Fatal("both active leases should renew")
	}
	if len(trimDeploymentHistory(appState.Deployments, 1)) != 3 {
		t.Fatal("active jobs lost")
	}
	appState.Deployments[2].Status = "ready"
	claim("x2")
}

func TestDeploymentLeaseMatchesMachine(t *testing.T) {
	old, file := appState, stateFile
	defer func() { appState, stateFile = old, file }()
	stateFile = t.TempDir() + "/state.json"
	appState = State{
		Machines:    []Machine{{ID: "first", TenantID: "workspace", AgentToken: "a"}, {ID: "second", TenantID: "workspace", AgentToken: "b"}},
		Projects:    []Project{{ID: "app", TenantID: "workspace", MachineID: "second"}},
		Deployments: []DeploymentRecord{{ID: "old", Status: "queued", MachineID: "first", ProjectID: "app"}, {ID: "current", Status: "queued", MachineID: "second", ProjectID: "app"}},
	}
	for _, tc := range []struct{ token, want string }{{"a", ""}, {"b", "current"}, {"b", ""}} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/api/machines/jobs/claim", strings.NewReader(`{"token":"`+tc.token+`"}`))
		handleMachineJobClaim(w, r)
		var response struct{ Job MachineDeploymentJob }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil || response.Job.DeploymentID != tc.want {
			t.Fatalf("unexpected deployment lease for %s", tc.token)
		}
	}
}
