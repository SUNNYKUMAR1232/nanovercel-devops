package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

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
