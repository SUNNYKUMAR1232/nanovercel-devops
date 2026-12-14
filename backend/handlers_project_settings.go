package main

import (
	"encoding/json"
	"net/http"
)

func handlePrimaryProject(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", 405)
		return
	}
	var body struct {
		ProjectID string `json:"projectId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]string{"error": "Invalid JSON"})
		return
	}
	mu.Lock()
	idx := -1
	for i, p := range appState.Projects {
		if p.ID == body.ProjectID {
			idx = i
			break
		}
	}
	if idx > 0 {
		chosen := appState.Projects[idx]
		rest := append(appState.Projects[:idx], appState.Projects[idx+1:]...)
		appState.Projects = append([]Project{chosen}, rest...)
		_ = saveStateLocked()
	}
	projs := append([]Project(nil), appState.Projects...)
	mu.Unlock()
	if idx == -1 {
		writeJSON(w, 404, map[string]string{"error": "Project not found"})
		return
	}
	_ = syncCaddyfile(projs)
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func handleProjectEnv(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		http.Error(w, "Method not allowed", 405)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	var body struct {
		ProjectID     string            `json:"projectId"`
		EnvVars       map[string]string `json:"envVars"`
		DeleteEnvVars []string          `json:"deleteEnvVars"`
		Merge         bool              `json:"merge"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]string{"error": "Invalid JSON"})
		return
	}
	claims, ok := getRequestClaims(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
		return
	}
	mu.Lock()
	var target *Project
	for i := range appState.Projects {
		if appState.Projects[i].ID == body.ProjectID {
			if !tenantOwnsProject(claims, appState.Projects[i]) {
				mu.Unlock()
				writeJSON(w, http.StatusNotFound, map[string]string{"error": "Project not found"})
				return
			}
			envVars, err := applyProjectEnvironmentChanges(appState.Projects[i].EnvVars, body.EnvVars, body.DeleteEnvVars, body.Merge)
			if err != nil {
				mu.Unlock()
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			appState.Projects[i].EnvVars = envVars
			cp := appState.Projects[i]
			target = &cp
			break
		}
	}
	if target == nil {
		mu.Unlock()
		writeJSON(w, 404, map[string]string{"error": "Project not found"})
		return
	}
	if err := saveStateLocked(); err != nil {
		mu.Unlock()
		writeJSON(w, 500, map[string]string{"error": "Failed to save state: " + err.Error()})
		return
	}
	mu.Unlock()

	if err := writeEnvFile(*target); err != nil {
		writeJSON(w, 500, map[string]string{"error": "Failed to write .env: " + err.Error()})
		return
	}
	if autoDeployEnabled(*target) {
		rec, err := startAsyncDeploy(target.ID, "environment-updated", "")
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Environment saved but deployment could not be queued: " + err.Error()})
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "deployment": rec})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "manualDeployRequired": true})
}
