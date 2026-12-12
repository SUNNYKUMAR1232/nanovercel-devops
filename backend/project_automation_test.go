package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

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
