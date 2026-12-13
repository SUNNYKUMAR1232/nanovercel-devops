package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

func handleProjectSecretRotation(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	claims, ok := getRequestClaims(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	var body struct {
		ProjectID string   `json:"projectId"`
		Keys      []string `json:"keys"`
		Redeploy  bool     `json:"redeploy"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.ProjectID) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Project ID is required"})
		return
	}
	key, err := secretVaultKey()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Secret vault is not configured"})
		return
	}
	requested := map[string]bool{}
	for _, name := range body.Keys {
		name = strings.TrimSpace(name)
		if name == "" || !validEnvironmentVariableKey(name) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid environment variable name"})
			return
		}
		requested[name] = true
	}
	mu.Lock()
	index := -1
	for i := range appState.Projects {
		if appState.Projects[i].ID == body.ProjectID {
			index = i
			break
		}
	}
	if index < 0 || !tenantOwnsProject(claims, appState.Projects[index]) {
		mu.Unlock()
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Project not found"})
		return
	}
	project := &appState.Projects[index]
	rotated := []string{}
	for name := range project.EnvVars {
		if !IsSecretName(name) || (len(requested) > 0 && !requested[name]) {
			continue
		}
		value, genErr := GenerateSecret(32)
		if genErr != nil {
			mu.Unlock()
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not generate secret"})
			return
		}
		project.EnvVars[name] = value
		rotated = append(rotated, name)
	}
	if len(requested) > 0 && len(rotated) == 0 {
		mu.Unlock()
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "No requested secret variables were found"})
		return
	}
	encrypted, err := EncryptSecretMap(key, project.EnvVars, projectSecretOwner(*project))
	if err != nil {
		mu.Unlock()
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not encrypt project secrets"})
		return
	}
	project.EncryptedEnvVars = encrypted
	project.SecretUpdatedAt = time.Now().UTC().Format(time.RFC3339)
	if err := saveStateLocked(); err != nil {
		mu.Unlock()
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not save rotated secrets"})
		return
	}
	cp := *project
	mu.Unlock()
	response := map[string]any{"ok": true, "rotated": rotated, "secretUpdatedAt": cp.SecretUpdatedAt}
	if body.Redeploy && autoDeployEnabled(cp) {
		if deployment, deployErr := startAsyncDeploy(cp.ID, "secret-rotated", ""); deployErr == nil {
			response["deployment"] = deployment
		} else {
			response["redeployError"] = "Secrets rotated but redeploy could not be queued"
		}
	}
	writeJSON(w, http.StatusOK, response)
}
