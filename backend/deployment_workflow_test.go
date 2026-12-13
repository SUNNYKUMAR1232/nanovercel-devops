package main

import "testing"

func TestAutoDeployEnabledDefaultsToTrue(t *testing.T) {
	if !autoDeployEnabled(Project{}) {
		t.Fatal("autoDeploy should be enabled for projects without an explicit setting")
	}
	disabled := false
	if autoDeployEnabled(Project{AutoDeploy: &disabled}) {
		t.Fatal("autoDeploy should honor an explicit false setting")
	}
	enabled := true
	if !autoDeployEnabled(Project{AutoDeploy: &enabled}) {
		t.Fatal("autoDeploy should honor an explicit true setting")
	}
}

func TestAutomaticBuildDoesNotInspectComposeProjects(t *testing.T) {
	if automaticBuild(Project{Stack: "compose"}) {
		t.Fatal("Compose projects must use the Compose worker path instead of native app inspection")
	}
	compose := Project{Stack: "compose", BuildCmd: "npm run build", StartCmd: "npm run start"}
	compose.DetectedCommands = commandSignature(compose)
	if automaticBuild(compose) {
		t.Fatal("Compose projects must skip inspection even when detected commands are cached")
	}
	if !automaticBuild(Project{Stack: "node"}) {
		t.Fatal("native Node projects should retain automatic build detection")
	}
}

func TestNextAvailableProjectPort(t *testing.T) {
	projects := []Project{
		{ID: "app-one", Port: 3002},
		{ID: "static", Stack: "frontend-static", Port: 3003},
		{ID: "app-two", Port: 3004},
	}
	if got := nextAvailableProjectPort(projects, ""); got != 3003 {
		t.Fatalf("next port = %d, want 3003", got)
	}
	if got := nextAvailableProjectPort(projects, "app-one"); got != 3002 {
		t.Fatalf("port excluding current project = %d, want 3002", got)
	}
}

func TestApplyProjectEnvironmentChangesMergesAndDeletes(t *testing.T) {
	got, err := applyProjectEnvironmentChanges(
		map[string]string{"KEEP_ME": "old", "REMOVE_ME": "value"},
		map[string]string{"KEEP_ME": "updated", "ADD_ME": "new"},
		[]string{"REMOVE_ME"},
		true,
	)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"KEEP_ME": "updated", "ADD_ME": "new"}
	if len(got) != len(want) {
		t.Fatalf("merged environment = %#v, want %#v", got, want)
	}
	for key, value := range want {
		if got[key] != value {
			t.Fatalf("environment variable %s = %q, want %q", key, got[key], value)
		}
	}
}

func TestApplyProjectEnvironmentChangesRejectsNormalizedDuplicates(t *testing.T) {
	_, err := applyProjectEnvironmentChanges(nil, map[string]string{
		"API_KEY":   "first",
		" API_KEY ": "second",
	}, nil, true)
	if err == nil {
		t.Fatal("expected duplicate normalized environment keys to be rejected")
	}
}

func TestValidGitBranchName(t *testing.T) {
	if !validGitBranchName("feature/deploy-settings") {
		t.Fatal("expected a valid Git branch name to pass")
	}
	if validGitBranchName("feature/../invalid") {
		t.Fatal("expected an invalid Git branch name to fail")
	}
}
