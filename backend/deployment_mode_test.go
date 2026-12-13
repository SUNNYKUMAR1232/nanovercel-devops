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

func TestComposeFirstDeploy(t *testing.T) {
	t.Setenv("NANOVERCEL_SECRET_KEY", strings.Repeat("k", 32))
	plan := AnalyzeCompose([]byte(`x-env: ${DB_PASSWORD:-fallback}
services:
  api:
    environment:
      DB: ${DB_PASSWORD:?required}
      JWT: ${JWT_SECRET?required}
      TOKEN: ${METRICS_TOKEN:?required}
      IMAGE: ${CADDY_IMAGE:-caddy}
      IP: ${EDGE_PROXY_IP:-127.0.0.1}
      OTHER: ${EXTERNAL_TOKEN:?required}
      LOCAL: $${LOCAL_SECRET:?escaped}
`))
	p := Project{}
	for _, v := range plan.Variables {
		if v.AutoGenerate {
			p.GeneratedSecrets = append(p.GeneratedSecrets, v.Name)
		}
	}
	if strings.Join(p.GeneratedSecrets, ",") != "DB_PASSWORD,JWT_SECRET,METRICS_TOKEN" {
		t.Fatal("unexpected generation plan", p.GeneratedSecrets)
	}
	if err := generateMissingSecrets(&p); err != nil {
		t.Fatal(err)
	}
	token := p.EnvVars["METRICS_TOKEN"]
	p.GeneratedSecrets = []string{"METRICS_TOKEN"}
	if err := generateMissingSecrets(&p); err != nil || len(token) != 64 || token != p.EnvVars["METRICS_TOKEN"] || token == p.EnvVars["DB_PASSWORD"] {
		t.Fatal("invalid token generation or reuse")
	}
	p.GeneratedSecrets = []string{"EXTERNAL_TOKEN"}
	if generateMissingSecrets(&p) == nil {
		t.Fatal("generated external credential")
	}
}

func TestComposeStageReports(t *testing.T) {
	old, file := appState, stateFile
	defer func() { appState, stateFile = old, file }()
	stateFile = t.TempDir() + "/state.json"
	appState = State{Machines: []Machine{{ID: "m", AgentToken: "a"}}, Deployments: []DeploymentRecord{{ID: "d", MachineID: "m", Status: "running"}}}
	report := func(token, stage string) int {
		w := httptest.NewRecorder()
		handleMachineJobReport(w, httptest.NewRequest("POST", "/", strings.NewReader(`{"token":"`+token+`","deploymentId":"d","stage":"`+stage+`","log":"progress"}`)))
		return w.Code
	}
	if report("wrong", "validate") != 401 || report("a", "unknown") != 400 {
		t.Fatal("invalid report accepted")
	}
	for _, stage := range []string{"validate", "migrate", "start", "verify"} {
		if code := report("a", stage); code != 200 || appState.Deployments[0].Stage != stage || !strings.Contains(appState.Deployments[0].Log, "progress") {
			t.Fatal(stage, code)
		}
	}
}
