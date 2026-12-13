package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDeploymentModeClaim(t *testing.T) {
	old, file := appState, stateFile
	defer func() { appState, stateFile = old, file }()
	stateFile = t.TempDir() + "/state.json"
	for _, tc := range []struct {
		stack                     string
		capable, inspect, blocked bool
	}{
		{"node", false, true, false}, {"docker", false, false, false}, {"docker-image", false, false, false}, {"compose", true, false, false}, {"compose", false, false, true},
	} {
		p := Project{ID: "app", MachineID: "m", TenantID: "t", Stack: tc.stack, ComposeFile: "compose.release.yaml"}
		if tc.stack == "docker-image" {
			p.StartCmd = "example.org/app:v1"
		}
		if tc.stack == "compose" {
			p.BuildCmd = "npm run build"
			p.StartCmd = "npm start"
		}
		p.DetectedCommands = commandSignature(p)
		appState = State{Machines: []Machine{{ID: "m", AgentToken: "a", TenantID: "t"}}, Projects: []Project{p}, Deployments: []DeploymentRecord{{ID: "dep", ProjectID: "app", MachineID: "m", Status: "queued"}}}
		claim := func(body string) *httptest.ResponseRecorder {
			w := httptest.NewRecorder()
			handleMachineJobClaim(w, httptest.NewRequest("POST", "/", strings.NewReader(body)))
			return w
		}
		if claim(`{"token":"wrong","composeJobs":true}`).Code == 200 {
			t.Fatal("accepted invalid machine")
		}
		body := `{"token":"a"}`
		if tc.capable {
			body = `{"token":"a","composeJobs":true}`
		}
		w := claim(body)
		var result struct{ Job *MachineDeploymentJob }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil {
			t.Fatal(tc.stack, w.Code)
		}
		if tc.blocked {
			if result.Job != nil || appState.Deployments[0].Status != "failed" || appState.Projects[0].LastStatus != "failed" {
				t.Fatal("legacy agent received Compose job")
			}
			continue
		}
		if result.Job == nil || result.Job.InspectRepository != tc.inspect || result.Job.Project.Stack != tc.stack {
			t.Fatal("incorrect dispatch", tc.stack)
		}
		job := result.Job.Project
		if tc.stack == "compose" && (job.ComposeFile != p.ComposeFile || job.BuildCmd != "" || job.StartCmd != "") {
			t.Fatal("invalid Compose payload")
		}
		if tc.stack == "docker-image" && job.StartCmd != p.StartCmd {
			t.Fatal("lost image")
		}
	}
}

func TestDeploymentModeValidation(t *testing.T) {
	for _, p := range []Project{{Stack: "compose", ComposeFile: "../compose.yaml"}, {Stack: "compose", MigrationServices: []string{"db", "db"}}, {Stack: "compose", ComposePublicService: "--bad"}, {Stack: "docker-image", StartCmd: "npm start"}} {
		if normalizeDeployment(&p) == nil {
			t.Fatal("invalid mode configuration accepted")
		}
	}
	if b, s := stackDefaults("compose", 3000); b != "" || s != "" {
		t.Fatal("unexpected Compose defaults")
	}
	p := Project{Stack: "docker", RootDir: "apps/api", ComposeFile: "compose.yaml", StartCmd: "npm start"}
	if normalizeDeployment(&p) != nil || p.RootDir != "apps/api" || p.ComposeFile != "" || p.StartCmd != "" {
		t.Fatal("invalid Dockerfile transition")
	}
}
