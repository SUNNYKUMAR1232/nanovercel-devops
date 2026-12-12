package main

import "testing"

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
