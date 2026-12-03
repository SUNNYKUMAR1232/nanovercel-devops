package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func setAdminSecretsTestState(t *testing.T, state State, file string) {
	t.Helper()
	mu.Lock()
	previousState, previousFile := appState, stateFile
	appState, stateFile = state, file
	mu.Unlock()

	previousGitHubFile, previousGroqFile := githubTokenFile, groqKeyFile
	previousCloudflareFile, previousDNSFile := cfTokenFile, dnsAutoTokenFile
	githubTokenFile = filepath.Join(t.TempDir(), "github_token")
	groqKeyFile = filepath.Join(t.TempDir(), "groq_key")
	cfTokenFile = filepath.Join(t.TempDir(), "cloudflare_token")
	dnsAutoTokenFile = filepath.Join(t.TempDir(), "dns_token")
	t.Cleanup(func() {
		mu.Lock()
		appState, stateFile = previousState, previousFile
		mu.Unlock()
		githubTokenFile, groqKeyFile = previousGitHubFile, previousGroqFile
		cfTokenFile, dnsAutoTokenFile = previousCloudflareFile, previousDNSFile
	})
}

func adminSecretRequest(method, path, tenantID string) *http.Request {
	request := httptest.NewRequest(method, path, nil)
	if tenantID != "" {
		request.AddCookie(&http.Cookie{
			Name:  "nv_session",
			Value: signTenantSession(SessionClaims{UserID: "test-user", Email: "test@example.com", TenantID: tenantID, Role: "owner"}),
		})
	}
	return request
}

func TestAdminSecretCatalogMasksStoredValuesAndRequiresSuperAdmin(t *testing.T) {
	setAdminSecretsTestState(t, State{
		Tenants: []Tenant{{ID: "tenant-1", Name: "Workspace One"}},
		Projects: []Project{{
			ID: "project-1", Name: "Project One", TenantID: "tenant-1",
			EnvVars: map[string]string{"DATABASE_URL": "project-secret-value"},
		}},
		Machines: []Machine{{
			ID: "machine-1", Name: "Machine One", TenantID: "tenant-1",
			AgentToken: "machine-secret-value", Status: "pending",
		}},
	}, filepath.Join(t.TempDir(), "state.json"))
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GROQ_API_KEY", "")
	if err := os.WriteFile(groqKeyFile, []byte("integration-secret-value"), 0o600); err != nil {
		t.Fatal(err)
	}

	handler := requireSuperAdmin(handleAdminSecretCatalog)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, adminSecretRequest(http.MethodGet, "/api/admin/secrets", "default"))
	if recorder.Code != http.StatusOK {
		t.Fatalf("admin catalog status = %d, want %d", recorder.Code, http.StatusOK)
	}
	body := recorder.Body.String()
	for _, secret := range []string{"project-secret-value", "machine-secret-value", "integration-secret-value"} {
		if strings.Contains(body, secret) {
			t.Fatalf("catalog leaked stored value %q: %s", secret, body)
		}
	}
	if !strings.Contains(body, "DATABASE_URL") || !strings.Contains(body, `"configured":true`) {
		t.Fatalf("catalog omitted secret metadata: %s", body)
	}

	tenantRecorder := httptest.NewRecorder()
	handler.ServeHTTP(tenantRecorder, adminSecretRequest(http.MethodGet, "/api/admin/secrets", "tenant-1"))
	if tenantRecorder.Code != http.StatusForbidden {
		t.Fatalf("tenant catalog status = %d, want %d", tenantRecorder.Code, http.StatusForbidden)
	}

	unauthenticatedRecorder := httptest.NewRecorder()
	handler.ServeHTTP(unauthenticatedRecorder, adminSecretRequest(http.MethodGet, "/api/admin/secrets", ""))
	if unauthenticatedRecorder.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated catalog status = %d, want %d", unauthenticatedRecorder.Code, http.StatusUnauthorized)
	}
}

func TestAdminProjectSecretUpdateAndDelete(t *testing.T) {
	workDir := t.TempDir()
	setAdminSecretsTestState(t, State{Projects: []Project{{
		ID: "project-1", Name: "Project One", AppDir: workDir, ServiceName: "nv-secret-test",
		EnvVars: map[string]string{"OLD_SECRET": "old-value"},
	}}}, filepath.Join(t.TempDir(), "state.json"))

	value := "literal'$(touch /tmp/not-run)\n$HOME"
	status, err := mutateProjectEnvironment("project-1", "NEW_SECRET", &value)
	if err != nil || status != http.StatusOK {
		t.Fatalf("replace project secret = (%d, %v), want success", status, err)
	}
	envBytes, err := os.ReadFile(filepath.Join(workDir, ".env"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(envBytes), "project-secret-value") || !strings.Contains(string(envBytes), "$HOME") {
		t.Fatalf("unexpected systemd environment file: %q", envBytes)
	}
	shellBytes, err := os.ReadFile(filepath.Join(workDir, ".env.sh"))
	if err != nil {
		t.Fatal(err)
	}
	wantShell := "NEW_SECRET='literal'\\''$(touch /tmp/not-run)\n$HOME'\n"
	if !strings.Contains(string(shellBytes), wantShell) {
		t.Fatalf("shell environment file did not quote the secret safely: %q", shellBytes)
	}

	status, err = mutateProjectEnvironment("project-1", "NEW_SECRET", nil)
	if err != nil || status != http.StatusOK {
		t.Fatalf("delete project secret = (%d, %v), want success", status, err)
	}
	status, err = mutateProjectEnvironment("project-1", "OLD_SECRET", nil)
	if err != nil || status != http.StatusOK {
		t.Fatalf("delete final project secret = (%d, %v), want success", status, err)
	}
	if _, err := os.Stat(filepath.Join(workDir, ".env")); !os.IsNotExist(err) {
		t.Fatalf("expected project .env to be removed, stat error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(workDir, ".env.sh")); !os.IsNotExist(err) {
		t.Fatalf("expected project .env.sh to be removed, stat error = %v", err)
	}
}

func TestAdminIntegrationSecretReplaceDeleteAndEnvironmentOverride(t *testing.T) {
	setAdminSecretsTestState(t, State{}, filepath.Join(t.TempDir(), "state.json"))
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GROQ_API_KEY", "")

	configured, status, err := changeIntegrationSecret("groq", " new-groq-secret ", false)
	if err != nil || status != http.StatusOK || !configured {
		t.Fatalf("save integration secret = (%v, %d, %v), want configured", configured, status, err)
	}
	stored, err := os.ReadFile(groqKeyFile)
	if err != nil || string(stored) != "new-groq-secret" {
		t.Fatalf("stored integration value = (%q, %v)", stored, err)
	}
	configured, status, err = changeIntegrationSecret("groq", "replacement-groq-secret", false)
	if err != nil || status != http.StatusOK || !configured {
		t.Fatalf("replace integration secret = (%v, %d, %v), want configured", configured, status, err)
	}
	stored, err = os.ReadFile(groqKeyFile)
	if err != nil || string(stored) != "replacement-groq-secret" {
		t.Fatalf("replaced integration value = (%q, %v)", stored, err)
	}
	info, err := os.Stat(groqKeyFile)
	if err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
		t.Fatalf("integration secret permissions = (%v, %v), want 0600", info, err)
	}
	mu.RLock()
	keySet := appState.GroqAI.KeySet
	mu.RUnlock()
	if !keySet {
		t.Fatal("Groq secret status was not persisted")
	}

	configured, status, err = changeIntegrationSecret("groq", "", true)
	if err != nil || status != http.StatusOK || configured {
		t.Fatalf("delete integration secret = (%v, %d, %v), want unconfigured", configured, status, err)
	}
	if _, err := os.Stat(groqKeyFile); !os.IsNotExist(err) {
		t.Fatalf("expected integration secret file to be removed, stat error = %v", err)
	}

	t.Setenv("GITHUB_TOKEN", "host-managed-token")
	configured, status, err = changeIntegrationSecret("github", "replacement", false)
	if err == nil || status != http.StatusConflict || !configured {
		t.Fatalf("environment-managed secret update = (%v, %d, %v), want conflict", configured, status, err)
	}
	if _, err := os.Stat(githubTokenFile); !os.IsNotExist(err) {
		t.Fatalf("environment-managed update created a token file: %v", err)
	}
}

func TestAdminMachineTokenRotationReturnsOnlyNewToken(t *testing.T) {
	setAdminSecretsTestState(t, State{Machines: []Machine{{
		ID: "machine-1", Name: "Machine One", TenantID: "tenant-1",
		AgentToken: "old-machine-secret", Status: "connected", LastSeen: "2026-01-01T00:00:00Z",
	}}}, filepath.Join(t.TempDir(), "state.json"))

	request := httptest.NewRequest(http.MethodPost, "/api/admin/secrets/machine/rotate", strings.NewReader(`{"machineId":"machine-1"}`))
	request.AddCookie(&http.Cookie{
		Name:  "nv_session",
		Value: signTenantSession(SessionClaims{UserID: "admin", TenantID: "default", Role: "owner"}),
	})
	recorder := httptest.NewRecorder()
	requireSuperAdmin(handleAdminMachineSecretRotate).ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("rotation status = %d, want %d: %s", recorder.Code, http.StatusOK, recorder.Body.String())
	}
	if recorder.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("rotation response cache policy = %q, want no-store", recorder.Header().Get("Cache-Control"))
	}
	if strings.Contains(recorder.Body.String(), "old-machine-secret") || strings.Contains(recorder.Body.String(), "installCmd") {
		t.Fatalf("rotation response exposed old token or an install command: %s", recorder.Body.String())
	}
	var response struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(response.Token, "nv_m_") || len(response.Token) != len("nv_m_")+48 || response.Token == "old-machine-secret" {
		t.Fatalf("unexpected newly generated token: %q", response.Token)
	}
	mu.RLock()
	machine := appState.Machines[0]
	mu.RUnlock()
	if machine.AgentToken != response.Token || machine.Status != "pending" || machine.LastSeen != "" {
		t.Fatalf("machine was not reset after token rotation: %+v", machine)
	}
}

func TestMachineListDoesNotExposeTokensToSuperAdmin(t *testing.T) {
	setAdminSecretsTestState(t, State{Machines: []Machine{{
		ID: "machine-1", Name: "Machine One", TenantID: "tenant-1",
		AgentToken: "existing-machine-secret", Status: "pending",
	}}}, filepath.Join(t.TempDir(), "state.json"))

	recorder := httptest.NewRecorder()
	handleMachines(recorder, adminSecretRequest(http.MethodGet, "/api/machines", "default"))
	if recorder.Code != http.StatusOK {
		t.Fatalf("machine list status = %d, want %d", recorder.Code, http.StatusOK)
	}
	if strings.Contains(recorder.Body.String(), "existing-machine-secret") || strings.Contains(recorder.Body.String(), "installCmd") {
		t.Fatalf("super-admin machine list exposed a stored token: %s", recorder.Body.String())
	}
}

func TestTenantCannotChangeAnotherWorkspacesSecretsThroughAIActions(t *testing.T) {
	setAdminSecretsTestState(t, State{Projects: []Project{{
		ID: "project-1", TenantID: "tenant-1", EnvVars: map[string]string{"API_KEY": "original-value"},
	}}}, filepath.Join(t.TempDir(), "state.json"))

	request := httptest.NewRequest(http.MethodPost, "/api/ai/autofix", strings.NewReader(
		`{"action":"set_env_and_deploy","projectId":"project-1","envVars":{"API_KEY":"replacement-value"}}`,
	))
	request.AddCookie(&http.Cookie{
		Name:  "nv_session",
		Value: signTenantSession(SessionClaims{UserID: "tenant-2-user", TenantID: "tenant-2", Role: "owner"}),
	})
	recorder := httptest.NewRecorder()
	handleAIAutoFix(recorder, request)
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("cross-workspace secret update status = %d, want %d", recorder.Code, http.StatusNotFound)
	}
	mu.RLock()
	value := appState.Projects[0].EnvVars["API_KEY"]
	mu.RUnlock()
	if value != "original-value" {
		t.Fatalf("cross-workspace secret update changed value to %q", value)
	}
}

func TestProjectSecretsRedactOnlyForSuperAdmin(t *testing.T) {
	project := Project{EnvVars: map[string]string{"PRIVATE_KEY": "hidden"}}
	adminProject := redactProjectForClaims(project, SessionClaims{TenantID: "default"})
	if adminProject.EnvVars != nil {
		t.Fatalf("super-admin project response retained environment values: %+v", adminProject.EnvVars)
	}
	tenantProject := redactProjectForClaims(project, SessionClaims{TenantID: "tenant-1"})
	if tenantProject.EnvVars["PRIVATE_KEY"] != "hidden" {
		t.Fatal("tenant project response unexpectedly changed")
	}
}

func TestSerializeProjectEnvVarsUsesSafeShellQuoting(t *testing.T) {
	value := "literal'$(touch /tmp/not-run)\n$HOME"
	envFile, shellFile, err := serializeProjectEnvVars(map[string]string{"NEW_SECRET": value})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(envFile), `NEW_SECRET="literal'$(touch /tmp/not-run)\n$HOME"`+"\n") {
		t.Fatalf("systemd environment file did not preserve the value: %q", envFile)
	}
	if !strings.Contains(string(shellFile), "NEW_SECRET='literal'\\''$(touch /tmp/not-run)\n$HOME'\n") {
		t.Fatalf("shell environment file did not quote the value: %q", shellFile)
	}
	if _, _, err := serializeProjectEnvVars(map[string]string{"bad key": "value"}); err == nil {
		t.Fatal("expected invalid environment key to be rejected")
	}
	if _, _, err := serializeProjectEnvVars(map[string]string{"BAD": "value\x00"}); err == nil {
		t.Fatal("expected NUL-containing environment value to be rejected")
	}
}

func TestStaticCaddyHidesProjectEnvironmentFiles(t *testing.T) {
	var config strings.Builder
	project := Project{
		ID: "secret-manager-static-test", Stack: "static",
		AppDir: t.TempDir(), PublishDir: ".",
	}
	if err := writeCaddyLeaf(&config, "", project); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(config.String(), "hide .env .env.sh") {
		t.Fatalf("static site config does not hide environment files:\n%s", config.String())
	}
}
