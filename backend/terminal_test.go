package main

import (
	"testing"
	"time"
)

func TestTerminalMachineRouting(t *testing.T) {
	old := appState.Machines
	defer func() { appState.Machines = old }()
	appState.Machines = []Machine{{ID: "node", TenantID: "one", LastSeen: time.Now().UTC().Format(time.RFC3339)}, {ID: "offline", TenantID: "one"}}
	owner := SessionClaims{UserID: "owner", Role: "owner", TenantID: "one"}
	admin := SessionClaims{UserID: "admin", TenantID: "default", Role: "owner"}
	t.Setenv("NANOVERCEL_TERMINAL_SSH", "{\"node\":\"production\"}")
	for _, tc := range []struct {
		user   SessionClaims
		id     string
		status int
		alias  string
	}{
		{admin, "__host__", 200, ""}, {owner, "__host__", 403, ""}, {owner, "node", 200, "production"}, {owner, "offline", 409, ""}, {admin, "", 400, ""}, {admin, "unknown", 404, ""}, {SessionClaims{TenantID: "two", Role: "owner"}, "node", 404, ""},
	} {
		if alias, status, _ := terminalTarget(tc.user, tc.id); status != tc.status || alias != tc.alias {
			t.Fatalf("unexpected target %q %d for %v", alias, status, tc)
		}
	}
	t.Setenv("NANOVERCEL_TERMINAL_SSH", "")
	if _, status, _ := terminalTarget(owner, "node"); status != 409 {
		t.Fatal("unconfigured machine accepted")
	}
}
