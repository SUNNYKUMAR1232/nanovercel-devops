package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"
)

func handleProjectAction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", 405)
		return
	}
	var body struct {
		ProjectID    string `json:"projectId"`
		Action       string `json:"action"` // deploy | rollback | restart | stop | start | db-seed
		DeploymentID string `json:"deploymentId"`
		Commit       string `json:"commit"`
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
	if body.ProjectID == "__control_plane__" {
		if body.Action != "delete-job" || !isControlPlaneAdmin(claims) {
			writeJSON(w, 403, map[string]string{"error": "Control plane action unavailable"})
			return
		}
		controlDeployment(w, Project{ID: body.ProjectID}, body.DeploymentID, body.Action)
		return
	}
	mu.RLock()
	var proj *Project
	for i := range appState.Projects {
		if appState.Projects[i].ID == body.ProjectID {
			cp := appState.Projects[i]
			proj = &cp
			break
		}
	}
	mu.RUnlock()
	if proj == nil {
		writeJSON(w, 404, map[string]string{"error": "Project not found"})
		return
	}
	if !tenantOwnsProject(claims, *proj) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Project not found"})
		return
	}
	if !isControlPlaneAdmin(claims) && (projectPlacementMachineID(*proj) == "" || projectPlacementMachineID(*proj) == "__host__" || body.Action == "db-seed") {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Local actions require administrator access"})
		return
	}
	switch body.Action {
	case "cancel", "retry", "delete-job", "start", "stop", "restart":
		if claims.Role != "owner" && containerStack(proj.Stack) {
			writeJSON(w, 403, map[string]string{"error": "Docker controls require workspace owner access"})
			return
		}
	}
	switch body.Action {
	case "cancel", "retry", "delete-job":
		controlDeployment(w, *proj, body.DeploymentID, body.Action)
	case "deploy", "optimized-redeploy":
		trigger := "manual"
		if body.Action == "optimized-redeploy" {
			trigger = "optimized-redeploy"
		}
		rec, err := startAsyncDeploy(proj.ID, trigger, "")
		if err != nil {
			writeJSON(w, 404, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]any{"deployment": rec})
	case "rollback":
		if strings.TrimSpace(body.Commit) == "" {
			writeJSON(w, 400, map[string]string{"error": "Target commit is required"})
			return
		}
		rec, err := startAsyncDeploy(proj.ID, "rollback", strings.TrimSpace(body.Commit))
		if err != nil {
			writeJSON(w, 404, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]any{"deployment": rec})
	case "restart", "start", "stop":
		if proj.DeletedAt != "" || proj.ID == "__control_plane__" {
			writeJSON(w, 409, map[string]string{"error": "Project unavailable"})
			return
		}
		if projectPlacementMachineID(*proj) != "" {
			queueRuntimeAction(w, *proj, body.Action)
			return
		}
		if isStaticStack(proj.Stack) {
			if body.Action == "restart" || body.Action == "start" {
				mu.RLock()
				projs := append([]Project(nil), appState.Projects...)
				mu.RUnlock()
				if err := syncCaddyfile(projs); err != nil {
					writeJSON(w, 500, map[string]any{"ok": false, "output": err.Error()})
					return
				}
				writeJSON(w, 200, map[string]any{"ok": true, "output": "Static SPA served by Caddy (reloaded)"})
				return
			}
			writeJSON(w, 200, map[string]any{"ok": true, "output": "Static SPA has no systemd process to stop"})
			return
		}
		if proj.ServiceName != "nv-"+proj.ID {
			writeJSON(w, 409, map[string]string{"error": "Unmanaged service"})
			return
		}
		out, err := exec.Command("systemctl", body.Action, proj.ServiceName).CombinedOutput()
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": string(out)})
			return
		}
		mu.Lock()
		for i, p := range appState.Projects {
			if p.ID == proj.ID && p.TenantID == proj.TenantID {
				appState.Projects[i].LastStatus = runtimeStatus(body.Action)
			}
		}
		err = saveStateLocked()
		mu.Unlock()
		writeJSON(w, 200, map[string]any{"ok": err == nil, "output": string(out)})
	case "delete":
		if projectPlacementMachineID(*proj) == "" && !isStaticStack(proj.Stack) && proj.ServiceName != "" {
			_ = exec.Command("systemctl", "stop", proj.ServiceName).Run()
		}
		mu.Lock()
		for i := range appState.Projects {
			if appState.Projects[i].ID == proj.ID {
				appState.Projects[i].DeletedAt = time.Now().UTC().Format(time.RFC3339)
				break
			}
		}
		projs := append([]Project(nil), appState.Projects...)
		_ = saveStateLocked()
		mu.Unlock()
		_ = syncCaddyfile(projs)
		writeJSON(w, 200, map[string]any{"ok": true, "status": "trashed"})
	case "restore":
		mu.Lock()
		for _, d := range appState.Deployments {
			if d.ProjectID == proj.ID && d.MachineAction == "remove" && (d.Status == "queued" || d.Status == "running") {
				mu.Unlock()
				writeJSON(w, 409, map[string]string{"error": "Cleanup is in progress"})
				return
			}
		}
		for i := range appState.Projects {
			if appState.Projects[i].ID == proj.ID {
				appState.Projects[i].DeletedAt = ""
				break
			}
		}
		projs := append([]Project(nil), appState.Projects...)
		_ = saveStateLocked()
		mu.Unlock()
		_ = syncCaddyfile(projs)
		writeJSON(w, 200, map[string]any{"ok": true, "status": "restored"})
	case "purge":
		if proj.DeletedAt == "" {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "Move the project to Trash before permanently deleting it"})
			return
		}
		if target := projectPlacementMachineID(*proj); target != "" && target != "__host__" {
			mu.Lock()
			defer mu.Unlock()
			for _, m := range appState.Machines {
				if m.ID == target && m.TenantID == proj.TenantID {
					before := appState.Deployments
					queueProjectRemovalLocked(proj.ID, target)
					if err := saveStateLocked(); err != nil {
						appState.Deployments = before
						writeJSON(w, 500, map[string]string{"error": "Could not save cleanup job"})
						return
					}
					writeJSON(w, 202, map[string]any{"ok": true, "status": "cleanup_queued"})
					return
				}
			}
			writeJSON(w, 409, map[string]string{"error": "Assigned machine is no longer registered. Remote cleanup cannot be verified."})
			return
		}
		if !isStaticStack(proj.Stack) && proj.ServiceName != "" {
			_ = exec.Command("systemctl", "stop", proj.ServiceName).Run()
			_ = exec.Command("systemctl", "disable", proj.ServiceName).Run()
			_ = os.Remove("/etc/systemd/system/" + proj.ServiceName + ".service")
			_ = exec.Command("systemctl", "daemon-reload").Run()
		}
		if proj.AppDir != "" && proj.AppDir != "/" {
			_ = os.RemoveAll(proj.AppDir)
		}
		mu.Lock()
		filtered := make([]Project, 0, len(appState.Projects))
		for _, p := range appState.Projects {
			if p.ID != proj.ID {
				filtered = append(filtered, p)
			}
		}
		appState.Projects = filtered
		projs := append([]Project(nil), appState.Projects...)
		_ = saveStateLocked()
		mu.Unlock()
		_ = syncCaddyfile(projs)
		writeJSON(w, 200, map[string]any{"ok": true, "status": "purged"})
	case "db-seed":
		workDir, err := resolveWorkDir(*proj)
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		seedCmd := fmt.Sprintf("cd %q && set -a && { if [ -f .env.sh ]; then . ./.env.sh; elif [ -f .env ]; then . ./.env; fi; } && set +a && npx --yes prisma@6.3.1 db push && npx --yes tsx@4.19.2 prisma/seed.ts", workDir)
		curUser, _ := exec.Command("id", "-un").Output()
		ownerOut, ownerErr := exec.Command("stat", "-c", "%U", workDir).Output()
		var c *exec.Cmd
		if ownerErr == nil && strings.TrimSpace(string(ownerOut)) == "ubuntu" && strings.TrimSpace(string(curUser)) != "ubuntu" {
			c = exec.Command("sudo", "-u", "ubuntu", "/bin/bash", "-lc", seedCmd)
		} else {
			c = exec.Command("/bin/bash", "-lc", seedCmd)
		}
		c.Dir = workDir
		out, err := c.CombinedOutput()
		writeJSON(w, 200, map[string]any{"ok": err == nil, "output": string(out)})
	default:
		writeJSON(w, 400, map[string]string{"error": "Unknown action"})
	}
}
