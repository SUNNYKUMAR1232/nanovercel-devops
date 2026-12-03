package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var environmentKeyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

type adminSecretProject struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	TenantID      string   `json:"tenantId"`
	WorkspaceName string   `json:"workspaceName"`
	Keys          []string `json:"keys"`
}

type adminSecretIntegration struct {
	ID                string `json:"id"`
	Label             string `json:"label"`
	Configured        bool   `json:"configured"`
	ManagedExternally bool   `json:"managedExternally"`
}

type adminSecretMachine struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	TenantID      string `json:"tenantId"`
	WorkspaceName string `json:"workspaceName"`
	Provider      string `json:"provider"`
	Status        string `json:"status"`
	TokenSet      bool   `json:"tokenSet"`
}

type adminIntegrationSecretDefinition struct {
	ID      string
	Label   string
	Path    string
	EnvName string
}

func requireSuperAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		claims, ok := getRequestClaims(r)
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
			return
		}
		if claims.TenantID != "default" {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "Admin access required"})
			return
		}
		next(w, r)
	}
}

func redactProjectForClaims(project Project, claims SessionClaims) Project {
	if claims.TenantID == "default" {
		project.EnvVars = nil
	}
	return project
}

func decodeAdminSecretJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return false
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return false
	}
	return true
}

func adminIntegrationSecretDefinitions() []adminIntegrationSecretDefinition {
	return []adminIntegrationSecretDefinition{
		{ID: "github", Label: "GitHub API token", Path: githubTokenFile, EnvName: "GITHUB_TOKEN"},
		{ID: "groq", Label: "Groq API key", Path: groqKeyFile, EnvName: "GROQ_API_KEY"},
		{ID: "cloudflare", Label: "Cloudflare API token", Path: cfTokenFile},
		{ID: "dns", Label: "DNS provider API token", Path: dnsAutoTokenFile},
	}
}

func integrationSecretDefinition(id string) (adminIntegrationSecretDefinition, bool) {
	for _, definition := range adminIntegrationSecretDefinitions() {
		if definition.ID == id {
			return definition, true
		}
	}
	return adminIntegrationSecretDefinition{}, false
}

func integrationSecretStatus(definition adminIntegrationSecretDefinition) (bool, bool, error) {
	if definition.EnvName != "" && strings.TrimSpace(os.Getenv(definition.EnvName)) != "" {
		return true, true, nil
	}
	_, err := os.Stat(definition.Path)
	if err == nil {
		return true, false, nil
	}
	if os.IsNotExist(err) {
		return false, false, nil
	}
	return false, false, err
}

func handleAdminSecretCatalog(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	mu.RLock()
	projects := append([]Project(nil), appState.Projects...)
	machines := append([]Machine(nil), appState.Machines...)
	tenants := append([]Tenant(nil), appState.Tenants...)
	mu.RUnlock()

	workspaceNames := map[string]string{"default": "Primary Workspace"}
	for _, tenant := range tenants {
		workspaceNames[tenant.ID] = tenant.Name
	}
	workspaceName := func(tenantID string) string {
		if tenantID == "" {
			tenantID = "default"
		}
		if name := workspaceNames[tenantID]; name != "" {
			return name
		}
		return tenantID
	}

	projectRows := make([]adminSecretProject, 0, len(projects))
	for _, project := range projects {
		tenantID := project.TenantID
		if tenantID == "" {
			tenantID = "default"
		}
		keys := make([]string, 0, len(project.EnvVars))
		for key := range project.EnvVars {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		projectRows = append(projectRows, adminSecretProject{
			ID:            project.ID,
			Name:          project.Name,
			TenantID:      tenantID,
			WorkspaceName: workspaceName(tenantID),
			Keys:          keys,
		})
	}
	sort.Slice(projectRows, func(i, j int) bool {
		if projectRows[i].WorkspaceName == projectRows[j].WorkspaceName {
			return projectRows[i].Name < projectRows[j].Name
		}
		return projectRows[i].WorkspaceName < projectRows[j].WorkspaceName
	})

	machineRows := make([]adminSecretMachine, 0, len(machines))
	for _, machine := range machines {
		machineRows = append(machineRows, adminSecretMachine{
			ID:            machine.ID,
			Name:          machine.Name,
			TenantID:      machine.TenantID,
			WorkspaceName: workspaceName(machine.TenantID),
			Provider:      machine.Provider,
			Status:        machine.Status,
			TokenSet:      machine.AgentToken != "",
		})
	}
	sort.Slice(machineRows, func(i, j int) bool {
		if machineRows[i].WorkspaceName == machineRows[j].WorkspaceName {
			return machineRows[i].Name < machineRows[j].Name
		}
		return machineRows[i].WorkspaceName < machineRows[j].WorkspaceName
	})

	integrations := make([]adminSecretIntegration, 0, len(adminIntegrationSecretDefinitions()))
	for _, definition := range adminIntegrationSecretDefinitions() {
		configured, managedExternally, err := integrationSecretStatus(definition)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not inspect integration secret status"})
			return
		}
		integrations = append(integrations, adminSecretIntegration{
			ID:                definition.ID,
			Label:             definition.Label,
			Configured:        configured,
			ManagedExternally: managedExternally,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"projects":     projectRows,
		"integrations": integrations,
		"machines":     machineRows,
	})
}

func validEnvironmentVariableKey(key string) bool {
	return environmentKeyPattern.MatchString(key)
}

func cloneEnvironmentVariables(source map[string]string) map[string]string {
	if source == nil {
		return map[string]string{}
	}
	cloned := make(map[string]string, len(source))
	for key, value := range source {
		cloned[key] = value
	}
	return cloned
}

func mutateProjectEnvironment(projectID, key string, value *string) (int, error) {
	if projectID == "" || !validEnvironmentVariableKey(key) {
		return http.StatusBadRequest, errors.New("Project and valid environment variable key are required")
	}

	mu.Lock()
	projectIndex := -1
	for i := range appState.Projects {
		if appState.Projects[i].ID == projectID {
			projectIndex = i
			break
		}
	}
	if projectIndex == -1 {
		mu.Unlock()
		return http.StatusNotFound, errors.New("Project not found")
	}

	original := appState.Projects[projectIndex]
	original.EnvVars = cloneEnvironmentVariables(original.EnvVars)
	updated := original
	updated.EnvVars = cloneEnvironmentVariables(original.EnvVars)
	if value == nil {
		if _, exists := updated.EnvVars[key]; !exists {
			mu.Unlock()
			return http.StatusNotFound, errors.New("Secret not found")
		}
		delete(updated.EnvVars, key)
	} else {
		updated.EnvVars[key] = *value
	}
	appState.Projects[projectIndex] = updated
	if err := saveStateLocked(); err != nil {
		appState.Projects[projectIndex] = original
		mu.Unlock()
		return http.StatusInternalServerError, fmt.Errorf("Could not save project secret: %w", err)
	}
	if err := writeEnvFile(updated); err != nil {
		appState.Projects[projectIndex] = original
		stateErr := saveStateLocked()
		envErr := writeEnvFile(original)
		mu.Unlock()
		if stateErr != nil {
			log.Printf("admin secret rollback could not restore state for project %s: %v", projectID, stateErr)
		}
		if envErr != nil {
			log.Printf("admin secret rollback could not restore env file for project %s: %v", projectID, envErr)
		}
		return http.StatusInternalServerError, fmt.Errorf("Could not write project environment file: %w", err)
	}
	mu.Unlock()

	unitPath := filepath.Join("/etc/systemd/system", updated.ServiceName+".service")
	if _, err := os.Stat(unitPath); err == nil {
		if err := exec.Command("systemctl", "restart", updated.ServiceName).Run(); err != nil {
			return http.StatusInternalServerError, fmt.Errorf("Project secret was saved, but its service could not be restarted: %w", err)
		}
	} else if !os.IsNotExist(err) {
		return http.StatusInternalServerError, fmt.Errorf("Project secret was saved, but its service status could not be checked: %w", err)
	}
	return http.StatusOK, nil
}

func handleAdminProjectSecret(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ProjectID string `json:"projectId"`
		Key       string `json:"key"`
		Value     string `json:"value"`
	}
	if r.Method != http.MethodPut && r.Method != http.MethodDelete {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !decodeAdminSecretJSON(w, r, &body) {
		return
	}
	body.ProjectID = strings.TrimSpace(body.ProjectID)
	body.Key = strings.TrimSpace(body.Key)

	var value *string
	if r.Method == http.MethodPut {
		if body.Value == "" || len(body.Value) > 32<<10 || strings.ContainsRune(body.Value, 0) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Secret value must be non-empty, under 32 KiB, and contain no NUL bytes"})
			return
		}
		value = &body.Value
	}
	status, err := mutateProjectEnvironment(body.ProjectID, body.Key, value)
	if err != nil {
		writeJSON(w, status, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func readSecretFileSnapshot(path string) ([]byte, bool, error) {
	value, err := os.ReadFile(path)
	if err == nil {
		return value, true, nil
	}
	if os.IsNotExist(err) {
		return nil, false, nil
	}
	return nil, false, err
}

func writeAdminSecretFile(path, value string) error {
	directory := filepath.Dir(path)
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return err
	}
	file, err := os.CreateTemp(directory, ".nanovercel-secret-*")
	if err != nil {
		return err
	}
	tempPath := file.Name()
	defer os.Remove(tempPath)
	if err := file.Chmod(0o600); err != nil {
		file.Close()
		return err
	}
	if _, err := io.WriteString(file, value); err != nil {
		file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(tempPath, path)
}

func restoreSecretFileSnapshot(path string, value []byte, existed bool) error {
	if existed {
		return writeAdminSecretFile(path, string(value))
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func setIntegrationSecretConfiguredLocked(id string, configured bool) {
	switch id {
	case "github":
		appState.GitHub.TokenSet = configured
	case "groq":
		appState.GroqAI.KeySet = configured
	case "cloudflare":
		appState.Security.CFAPITokenSet = configured
	case "dns":
		appState.DNSAuto.TokenSet = configured
	}
}

func changeIntegrationSecret(id, value string, remove bool) (bool, int, error) {
	definition, ok := integrationSecretDefinition(id)
	if !ok {
		return false, http.StatusBadRequest, errors.New("Unknown integration secret")
	}
	if definition.EnvName != "" && strings.TrimSpace(os.Getenv(definition.EnvName)) != "" {
		return true, http.StatusConflict, errors.New("This secret is managed by the host environment and cannot be changed here")
	}
	if !remove {
		value = strings.TrimSpace(value)
		if value == "" || len(value) > 32<<10 || strings.ContainsRune(value, 0) {
			return false, http.StatusBadRequest, errors.New("Secret value must be non-empty, under 32 KiB, and contain no NUL bytes")
		}
	}

	oldValue, existed, err := readSecretFileSnapshot(definition.Path)
	if err != nil {
		return false, http.StatusInternalServerError, errors.New("Could not read the existing integration secret")
	}
	if remove {
		if err := os.Remove(definition.Path); err != nil && !os.IsNotExist(err) {
			return false, http.StatusInternalServerError, errors.New("Could not remove integration secret")
		}
	} else if err := writeAdminSecretFile(definition.Path, value); err != nil {
		return false, http.StatusInternalServerError, errors.New("Could not store integration secret")
	}

	mu.Lock()
	oldConfigured := false
	switch id {
	case "github":
		oldConfigured = appState.GitHub.TokenSet
	case "groq":
		oldConfigured = appState.GroqAI.KeySet
	case "cloudflare":
		oldConfigured = appState.Security.CFAPITokenSet
	case "dns":
		oldConfigured = appState.DNSAuto.TokenSet
	}
	setIntegrationSecretConfiguredLocked(id, !remove)
	if err := saveStateLocked(); err != nil {
		setIntegrationSecretConfiguredLocked(id, oldConfigured)
		mu.Unlock()
		if restoreErr := restoreSecretFileSnapshot(definition.Path, oldValue, existed); restoreErr != nil {
			log.Printf("admin secret rollback could not restore %s secret file: %v", id, restoreErr)
		}
		return false, http.StatusInternalServerError, fmt.Errorf("Could not save integration secret status: %w", err)
	}
	mu.Unlock()
	return !remove, http.StatusOK, nil
}

func handleAdminIntegrationSecret(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPut:
		var body struct {
			ID    string `json:"id"`
			Value string `json:"value"`
		}
		if !decodeAdminSecretJSON(w, r, &body) {
			return
		}
		configured, status, err := changeIntegrationSecret(strings.TrimSpace(body.ID), body.Value, false)
		if err != nil {
			writeJSON(w, status, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true, "configured": configured})

	case http.MethodDelete:
		configured, status, err := changeIntegrationSecret(strings.TrimSpace(r.URL.Query().Get("id")), "", true)
		if err != nil {
			writeJSON(w, status, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true, "configured": configured})

	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func handleAdminMachineSecretRotate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		MachineID string `json:"machineId"`
	}
	if !decodeAdminSecretJSON(w, r, &body) {
		return
	}
	body.MachineID = strings.TrimSpace(body.MachineID)
	if body.MachineID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Machine ID is required"})
		return
	}
	token, err := generateMachineAgentToken()
	if err != nil {
		log.Printf("admin secret manager could not generate a machine token: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not generate machine token"})
		return
	}

	mu.Lock()
	machineIndex := -1
	for i := range appState.Machines {
		if appState.Machines[i].ID == body.MachineID {
			machineIndex = i
			break
		}
	}
	if machineIndex == -1 {
		mu.Unlock()
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Machine not found"})
		return
	}
	original := appState.Machines[machineIndex]
	appState.Machines[machineIndex].AgentToken = token
	appState.Machines[machineIndex].Status = "pending"
	appState.Machines[machineIndex].LastSeen = ""
	rotated := appState.Machines[machineIndex]
	if err := saveStateLocked(); err != nil {
		appState.Machines[machineIndex] = original
		mu.Unlock()
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not save rotated machine token"})
		return
	}
	mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"machine": rotated.Name,
		"token":   rotated.AgentToken,
	})
}

func generateMachineAgentToken() (string, error) {
	randomBytes := make([]byte, 24)
	if _, err := rand.Read(randomBytes); err != nil {
		return "", err
	}
	return "nv_m_" + hex.EncodeToString(randomBytes), nil
}
