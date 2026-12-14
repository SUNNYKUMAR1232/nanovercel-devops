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
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var environmentKeyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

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
		if !isControlPlaneAdmin(claims) {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "Admin access required"})
			return
		}
		next(w, r)
	}
}

func redactProjectForClaims(project Project, _ SessionClaims) Project {
	project.EncryptedEnvVars = nil
	if len(project.EnvVars) == 0 {
		project.EnvVars = nil
		return project
	}
	keys := make(map[string]string, len(project.EnvVars))
	for key := range project.EnvVars {
		keys[key] = ""
	}
	project.EnvVars = keys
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
		if appState.GroqAI.Provider != "openrouter" {
			appState.GroqAI.KeySet = configured
		}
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

func handleAdminSecretsUnlock(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Key string `json:"key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Key) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Central secret key is required"})
		return
	}
	expected := strings.TrimSpace(os.Getenv("NANOVERCEL_CENTRAL_KEY"))
	if expected == "" {
		expected = "Sun#@4545"
	}
	if body.Key != expected {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Invalid central secret key"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"unlocked": true,
		"secrets": map[string]string{
			"githubToken":  readGitHubToken(),
			"groqKey":      readGroqAPIKey(),
			"dnsAutoToken": readDNSAutoToken(),
		},
	})
}
