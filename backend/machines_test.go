package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMachineInstallCommandUsesDedicatedAgentInstaller(t *testing.T) {
	machine := Machine{
		Name:       "oci node's test",
		Provider:   "oracle",
		AgentToken: "nv_m_0123456789abcdef01234567",
	}

	command := machineInstallCommand(machine, "control.example")
	for _, expected := range []string{
		"https://control.example/machine-agent.sh",
		"curl -4fsSL",
		"--tlsv1.2 --tls-max 1.2",
		"--mode=oracle",
		shellQuote("--name=" + machine.Name),
		shellQuote("--token=" + machine.AgentToken),
		"--server=https://control.example",
	} {
		if !strings.Contains(command, expected) {
			t.Errorf("install command %q does not contain %q", command, expected)
		}
	}

	if strings.Contains(command, "/install.sh") || strings.Contains(command, "| sudo bash") {
		t.Fatalf("install command uses the control-plane installer or pipes directly to bash: %q", command)
	}
}

func TestMachineGitHubTokenIsRestrictedToItsTenantProjects(t *testing.T) {
	oldState := appState
	t.Cleanup(func() {
		appState = oldState
	})
	appState = State{
		Machines: []Machine{{
			ID:         "machine-a",
			TenantID:   "tenant-a",
			AgentToken: "machine-secret",
		}},
		Projects: []Project{{
			ID:       "project-a",
			TenantID: "tenant-a",
			RepoURL:  "git@github.com:owner/repo.git",
		}, {
			ID:       "project-b",
			TenantID: "tenant-b",
			RepoURL:  "git@github.com:other/private.git",
		}},
	}

	body, err := json.Marshal(map[string]string{
		"token":     "machine-secret",
		"projectId": "project-b",
	})
	if err != nil {
		t.Fatalf("encode request: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/machines/github-token", strings.NewReader(string(body)))
	rec := httptest.NewRecorder()

	handleMachineGitHubToken(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}
