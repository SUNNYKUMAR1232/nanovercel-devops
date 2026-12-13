package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRandomProjectIdentity(t *testing.T) {
	projects := []Project{{ID: "stagepass", DeletedAt: "yesterday"}}
	if host, _ := effectiveProjectHost(projects[0], "example.org", true); host != "stagepass.example.org" {
		t.Fatal("legacy URL changed", host)
	}
	seen := map[string]bool{}
	for _, machine := range []string{"aws", "oracle", "aws"} {
		p := Project{ID: newProjectID(), Name: "Stagepass", MachineID: machine}
		p.SubdomainLabel = allocateProjectLabel(p, projects)
		host, _ := effectiveProjectHost(p, "example.org", true)
		if !strings.HasPrefix(p.ID, "prj-") || len(p.ID) != 28 || seen[p.ID] ||
			!strings.HasPrefix(host, "stagepass-") || seen[host] || !isValidDomain(host) {
			t.Fatalf("unexpected project identity %q %q", p.ID, host)
		}
		seen[p.ID], seen[host] = true, true
		projects = append(projects, p)
	}
	if label := allocateProjectLabel(Project{Name: "My App"}, nil); label != "my-app" {
		t.Fatal(label)
	}
}

func TestProjectAutomationOptions(t *testing.T) {
	var p Project
	if err := json.Unmarshal([]byte(`{"id":"demo","autoDeploy":false,"autoWebhook":false,"autoSubdomain":false}`), &p); err != nil {
		t.Fatal(err)
	}
	if autoDeployEnabled(p) || projectWebhookEnabled(p, true) || autoSubdomainEnabled(p) {
		t.Fatal("explicit opt-outs must override defaults")
	}
	if host, _ := effectiveProjectHost(p, "example.org", true); host != "" {
		t.Fatal("opted-out project received a subdomain")
	}
	p.Host = "custom.example.org"
	if host, _ := effectiveProjectHost(p, "example.org", true); host != p.Host {
		t.Fatal("custom domain was ignored")
	}
	p = Project{ID: "legacy"}
	if !autoDeployEnabled(p) || !autoSubdomainEnabled(p) || !projectWebhookEnabled(p, true) || projectWebhookEnabled(p, false) {
		t.Fatal("missing options should retain account defaults")
	}
	on := true
	p.AutoWebhook = &on
	if !projectWebhookEnabled(p, false) {
		t.Fatal("explicit webhook opt-in ignored")
	}
}

func TestAutomationMachineRoutes(t *testing.T) {
	old := appState
	defer func() { appState = old }()
	off := false
	appState = State{
		MainDomain: "example.org",
		Machines:   []Machine{{ID: "m", TenantID: "default", AgentToken: "test"}},
		Projects: []Project{
			{ID: "disabled", TenantID: "default", MachineID: "m", AutoSubdomain: &off},
			{ID: "custom", TenantID: "default", MachineID: "m", AutoSubdomain: &off, Host: "custom.example.org"},
			{ID: "automatic", TenantID: "default", MachineID: "m"},
		},
	}
	for i, p := range appState.Projects {
		if managedAutoSubdomain(p, "example.org") != (i == 2) {
			t.Errorf("unexpected DNS policy for %s", p.ID)
		}
	}
	w := httptest.NewRecorder()
	handleMachineConfig(w, httptest.NewRequest("POST", "/", strings.NewReader(`{"token":"test"}`)))
	var cfg MachineRuntimeConfig
	if json.Unmarshal(w.Body.Bytes(), &cfg) != nil || len(cfg.Projects) != 2 ||
		cfg.Projects[0].ID != "custom" || cfg.Projects[1].ID != "automatic" {
		t.Fatal("unexpected Caddy routes sent to agent")
	}
}
