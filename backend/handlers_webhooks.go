package main

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func handleControlPlaneWebhook(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var payload struct {
		Ref        string `json:"ref"`
		After      string `json:"after"`
		HeadCommit struct {
			Message string `json:"message"`
		} `json:"head_commit"`
	}
	_ = json.NewDecoder(r.Body).Decode(&payload)
	if payload.Ref != "" && payload.Ref != "refs/heads/main" {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ignored", "ref": payload.Ref})
		return
	}
	shortCommit := strings.TrimSpace(payload.After)
	if len(shortCommit) > 7 {
		shortCommit = shortCommit[:7]
	}
	rec := DeploymentRecord{
		ID:         randomHex(8),
		ProjectID:  "__control_plane__",
		Trigger:    "github-webhook",
		Status:     "ready",
		Stage:      "done",
		Commit:     shortCommit,
		Summary:    strings.Split(strings.TrimSpace(payload.HeadCommit.Message), "\n")[0],
		Log:        "GitHub webhook accepted; starting control-plane self-update.\n",
		StartedAt:  time.Now().UTC().Format(time.RFC3339),
		FinishedAt: time.Now().UTC().Format(time.RFC3339),
	}
	deploymentLog, logErr := openControlPlaneDeploymentLog(rec.ID)
	if logErr != nil {
		log.Printf("open control-plane deployment log %s: %v", rec.ID, logErr)
		rec.Log += "WARNING: build output could not be persisted: " + logErr.Error() + "\n"
	}
	mu.Lock()
	oldDeployments := append([]DeploymentRecord(nil), appState.Deployments...)
	appState.Deployments = append([]DeploymentRecord{rec}, appState.Deployments...)
	if len(appState.Deployments) > 50 {
		appState.Deployments = trimDeploymentHistory(appState.Deployments, 50)
	}
	if err := saveStateLocked(); err != nil {
		appState.Deployments = oldDeployments
		mu.Unlock()
		if deploymentLog != nil {
			if closeErr := deploymentLog.Close(); closeErr != nil {
				log.Printf("close control-plane deployment log %s: %v", rec.ID, closeErr)
			}
		}
		log.Printf("save control-plane deployment history %s: %v", rec.ID, err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to save deployment history"})
		return
	}
	mu.Unlock()
	go func(deploymentID string, outputFile *os.File) {
		if outputFile != nil {
			defer func() {
				if err := outputFile.Close(); err != nil {
					log.Printf("close control-plane deployment log %s: %v", deploymentID, err)
				}
			}()
		}
		repoDir := envOr("NANOVERCEL_REPO_DIR", "/opt/nanovercel")
		cmd := exec.Command("bash", filepath.Join(repoDir, "self-update.sh"))
		if outputFile != nil {
			cmd.Stdout = outputFile
			cmd.Stderr = outputFile
		} else {
			cmd.Stdout = os.Stdout
			cmd.Stderr = os.Stderr
		}
		if err := cmd.Run(); err != nil {
			if outputFile != nil {
				if _, writeErr := fmt.Fprintf(outputFile, "ERROR: control-plane self-update failed: %v\n", err); writeErr != nil {
					log.Printf("write control-plane deployment log %s: %v", deploymentID, writeErr)
				}
			}
			log.Printf("control-plane self-update %s failed: %v", deploymentID, err)
		}
	}(rec.ID, deploymentLog)
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "updating"})
}

func handleProjectWebhook(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", 405)
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/api/webhook/")
	key := r.URL.Query().Get("key")
	mu.RLock()
	var matched *Project
	for _, p := range appState.Projects {
		if p.ID == id && subtle.ConstantTimeCompare([]byte(p.WebhookKey), []byte(key)) == 1 {
			cp := p
			matched = &cp
			break
		}
	}
	mu.RUnlock()
	if matched == nil {
		writeJSON(w, 401, map[string]string{"error": "Invalid webhook"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	rawBody, err := io.ReadAll(r.Body)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid webhook payload"})
		return
	}
	var gh struct {
		Ref     string `json:"ref"`
		After   string `json:"after"`
		Deleted bool   `json:"deleted"`
		Pusher  struct {
			Name string `json:"name"`
		} `json:"pusher"`
	}
	if err := json.Unmarshal(rawBody, &gh); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid webhook JSON"})
		return
	}
	if !autoDeployEnabled(*matched) {
		writeJSON(w, http.StatusOK, map[string]any{"status": "ignored", "reason": "automatic deployment is disabled"})
		return
	}
	targetBranch := strings.TrimSpace(matched.Branch)
	if targetBranch == "" {
		targetBranch = "main"
	}
	if gh.Deleted || gh.Ref == "" {
		writeJSON(w, http.StatusOK, map[string]any{"status": "ignored", "reason": "push does not contain a deployable branch update"})
		return
	}
	if gh.Ref != "refs/heads/"+targetBranch {
		writeJSON(w, http.StatusOK, map[string]any{
			"status": "ignored",
			"reason": fmt.Sprintf("ref %s does not match branch %s", gh.Ref, targetBranch),
		})
		return
	}
	if !validGitCommit(gh.After) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid push commit"})
		return
	}
	trigger := "github-webhook"
	if gh.Pusher.Name != "" {
		trigger = "github:" + gh.Pusher.Name
	}
	rec, err := startAsyncDeploy(matched.ID, trigger, gh.After)
	if err != nil {
		writeJSON(w, 404, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"status": "queued", "deployment": rec})
}
