package main

import (
	"testing"
	"time"
)

func TestAgentHealthFallback(t *testing.T) {
	t.Setenv("NANOVERCEL_HEALTH_IPS", "")
	now := time.Now().UTC()
	p := Project{ID: "demo", Port: 3002, HealthPath: "ready"}
	m := Machine{ID: "worker", LastSeen: now.Format(time.RFC3339), ServicesUpdated: now.Format(time.RFC3339)}
	for _, tc := range []struct {
		service string
		code    int
		want    string
	}{
		{"running", 200, "active"}, {"running", 302, "active"}, {"running", 503, "degraded"},
		{"running", 0, "unreachable"}, {"dead", 200, "inactive"}, {"failed", 200, "failed"},
		{"not loaded", 0, "unreachable"},
	} {
		m.ServiceStatuses = map[string]string{"nv-demo.service": tc.service}
		m.ProjectChecks = map[string]projectCheck{"demo": {Port: 3002, Path: "/ready", Code: tc.code, received: now}}
		if state, _, _ := remoteProjectHealth(p, m, "", now); state != tc.want {
			t.Errorf("%+v got %s", tc, state)
		}
	}
	m.ProjectChecks["demo"] = projectCheck{Port: 3002, Path: "/ready", Code: 200, received: now}
	if state, code, _ := remoteProjectHealth(p, m, "app.example.org", now); state != "local-only" || code != 200 {
		t.Fatal("local check incorrectly confirmed domain", state, code)
	}
	for _, changed := range []Project{{ID: "demo", Port: 3003, HealthPath: "ready"}, {ID: "demo", Port: 3002, HealthPath: "other"}} {
		if state, _, _ := remoteProjectHealth(changed, m, "", now); state != "unreachable" {
			t.Fatal(state)
		}
	}
	if state, _, _ := remoteProjectHealth(p, m, "", now.Add(95*time.Second)); state != "unreachable" {
		t.Fatal(state)
	}
	if state, _, _ := remoteProjectHealth(p, m, "", now.Add(3*time.Minute)); state != "machine-offline" {
		t.Fatal(state)
	}
}

func TestMachineHealthIP(t *testing.T) {
	t.Setenv("NANOVERCEL_HEALTH_IPS", "one=10.0.0.5, two = 172.31.45.2, bad=127.0.0.1, invalid=oops")
	for _, tc := range []struct{ id, public, want string }{
		{"one", "", "10.0.0.5"},
		{"two", "203.0.113.4", "172.31.45.2"},
		{"bad", "203.0.113.4", ""},
		{"invalid", "203.0.113.4", ""},
		{"other", "203.0.113.4", "203.0.113.4"},
		{"other", "10.0.0.5", ""},
	} {
		if got, _ := machineHealthIP(tc.id, tc.public); got != tc.want {
			t.Errorf("%s got %q, want %q", tc.id, got, tc.want)
		}
	}
}

func TestPrivateHealthRequiresTenantMatch(t *testing.T) {
	old := appState
	defer func() { appState = old }()
	appState = State{Machines: []Machine{{ID: "one", TenantID: "owner"}}}
	t.Setenv("NANOVERCEL_HEALTH_IPS", "one=10.0.0.5")
	status, _, _ := checkServiceHealth(Project{MachineID: "one", TenantID: "other", Port: 3004})
	if status != "machine-offline" {
		t.Fatal(status)
	}
}
