package main

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func loadState() {
	mu.Lock()
	defer mu.Unlock()
	data, err := os.ReadFile(stateFile)
	if err != nil && !os.IsNotExist(err) {
		log.Fatal("Cannot read control plane state")
	}
	if vaultErr := initializeVault(stateFile, data); vaultErr != nil {
		log.Fatal("Cannot initialize secret vault: ", vaultErr)
	}
	if err != nil {
		if err := os.MkdirAll(filepath.Dir(stateFile), 0o700); err != nil {
			log.Fatal("Cannot create state directory")
		}
		appState = State{Projects: []Project{}, Deployments: []DeploymentRecord{}, Incidents: []IncidentRecord{}, Security: defaultSecurityConfig(), DNSAuto: defaultDNSAutoConfig()}
		if err := saveStateLocked(); err != nil {
			log.Fatal("Cannot create initial state")
		}
		return
	}
	if err := json.Unmarshal(data, &appState); err != nil {
		log.Fatal("Cannot decode state. Check state integrity and restore the original vault key")
	}
	if appState.Incidents == nil {
		appState.Incidents = []IncidentRecord{}
	}
	if appState.Security.RequestsPerMin == 0 {
		appState.Security = defaultSecurityConfig()
	} else {
		normalizeSecurityConfig(&appState.Security)
	}
	if appState.DNSAuto.Provider == "" {
		appState.DNSAuto = defaultDNSAutoConfig()
	} else {
		normalizeDNSAutoConfig(&appState.DNSAuto)
	}
	if appState.GroqAI.Model == "" {
		appState.GroqAI = defaultGroqAIConfig()
	} else {
		normalizeGroqAIConfig(&appState.GroqAI)
	}
	normalizeGitHubConfig(&appState.GitHub)
	ensureDefaultTenantLocked()
	changed := false
	for _, project := range appState.Projects {
		if len(project.EnvVars) > 0 && len(project.EncryptedEnvVars) == 0 {
			changed = true
			break
		}
	}
	for i := range appState.Projects {
		if strings.TrimSpace(appState.Projects[i].Role) == "" {
			appState.Projects[i].Role = defaultRoleForStack(appState.Projects[i].Stack)
			changed = true
		}
		if appState.Projects[i].PublishDir == "" && isStaticStack(appState.Projects[i].Stack) {
			appState.Projects[i].PublishDir = defaultPublishDirForStack(appState.Projects[i].Stack)
			changed = true
		}
	}
	for i := range appState.Deployments {
		switch appState.Deployments[i].Status {
		case "ready":
			if appState.Deployments[i].Stage == "" {
				appState.Deployments[i].Stage = "done"
				changed = true
			}
		case "failed":
			if appState.Deployments[i].Stage == "" {
				appState.Deployments[i].Stage = "failed"
				changed = true
			}
		case "building":
			appState.Deployments[i].Status = "failed"
			appState.Deployments[i].Stage = "failed"
			if appState.Deployments[i].FinishedAt == "" {
				appState.Deployments[i].FinishedAt = time.Now().UTC().Format(time.RFC3339)
			}
			changed = true
		}
	}
	if changed {
		if err := saveStateLocked(); err != nil {
			log.Fatal("Cannot persist upgraded state")
		}
	}
}

func saveStateLocked() error {
	data, err := json.MarshalIndent(appState, "", "  ")
	if err != nil {
		return err
	}
	tmp := stateFile + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, stateFile); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
