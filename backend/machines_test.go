package main

import (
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

func TestMachineInstallRequiresConfiguredDomain(t *testing.T) {
	for _, host := range []string{"", "localhost", "127.0.0.1:9090", "bad.example/path", "bad.example@other.example"} {
		if machineInstallCommand(Machine{}, host) != "" {
			t.Fatal("unexpected fallback installer")
		}
	}
}

func TestAgentUsesDashboardOriginForDownloadAndHeartbeat(t *testing.T) {
	t.Setenv("NANOVERCEL_PUBLIC_URL", "https://different.example")
	for _, host := range []string{"dashboard.example.org", "other.example.org:8443"} {
		cmd := machineInstallCommand(Machine{Name: "projects-server", Provider: "oracle"}, host)
		if !strings.Contains(cmd, "'https://"+host+"/machine-agent.sh'") ||
			!strings.Contains(cmd, "'--server=https://"+host+"'") ||
			strings.ContainsAny(cmd, "\r\n") {
			t.Fatal("expected a single-line command using the dashboard for both URLs")
		}
	}
}
