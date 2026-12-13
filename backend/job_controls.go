package main

import (
	"net/http"
	"time"
)

func canManagePanelHistory(claims SessionClaims) bool {
	return claims.TenantID == "default" && claims.UserID == "admin"
}

// projects has already been scoped to the caller, including Trash.
func visibleHistory(claims SessionClaims, projects []Project, jobs []DeploymentRecord) []DeploymentRecord {
	allowed := make(map[string]bool)
	for _, p := range projects {
		allowed[p.ID] = true
	}
	allowed["__control_plane__"] = canManagePanelHistory(claims)
	out := make([]DeploymentRecord, 0, len(jobs))
	for _, job := range jobs {
		if allowed[job.ProjectID] {
			out = append(out, job)
		}
	}
	return out
}

func runtimeStatus(action string) string {
	if action == "stop" {
		return "stopped"
	}
	return "ready"
}

func queueRuntimeAction(w http.ResponseWriter, p Project, action string) {
	mu.Lock()
	defer mu.Unlock()
	target := projectPlacementMachineID(p)
	if isStaticStack(p.Stack) {
		writeJSON(w, 409, map[string]string{"error": "Static sites have no service process"})
		return
	}
	for _, d := range appState.Deployments {
		if d.ProjectID == p.ID && (d.Status == "running" || d.Status == "queued" || d.Status == "building") {
			writeJSON(w, 409, map[string]string{"error": "Wait for the active job to finish"})
			return
		}
	}
	for _, m := range appState.Machines {
		if m.ID == target && m.TenantID == p.TenantID && m.Status != "removing" {
			d := DeploymentRecord{ID: "dep_" + randomHex(6), ProjectID: p.ID, MachineID: target, MachineAction: action,
				Trigger: action, Status: "queued", Stage: "queued", StartedAt: time.Now().UTC().Format(time.RFC3339)}
			old := appState.Deployments
			appState.Deployments = append([]DeploymentRecord{d}, old...)
			if saveStateLocked() != nil {
				appState.Deployments = old
				writeJSON(w, 500, map[string]string{"error": "Could not queue service action"})
				return
			}
			writeJSON(w, 202, map[string]string{"status": "queued"})
			return
		}
	}
	writeJSON(w, 409, map[string]string{"error": "Assigned machine unavailable"})
}

func controlDeployment(w http.ResponseWriter, p Project, id, action string) {
	mu.Lock()
	for i, d := range appState.Deployments {
		if d.ID != id || id == "" || d.ProjectID != p.ID || (p.ID == "__control_plane__" && action != "delete-job") {
			continue
		}
		if d.MachineAction == "remove" && action == "cancel" {
			for _, row := range dockerHistory(d.MachineID, time.Now()) {
				if row.DeploymentID == d.ID && row.Status == "running" {
					mu.Unlock()
					writeJSON(w, 409, map[string]string{"error": "Docker cleanup has already started"})
					return
				}
			}
		}
		if d.MachineAction == "remove" && action != "delete-job" && !(action == "cancel" && d.Status == "queued") {
			mu.Unlock()
			writeJSON(w, 409, map[string]string{"error": "Only queued cleanup jobs can be cancelled"})
			return
		}
		done := d.Status == "ready" || d.Status == "failed" || d.Status == "cancelled" || d.Status == "success"
		old := appState.Deployments
		switch {
		case action == "retry" && p.DeletedAt == "" && (d.Status == "failed" || d.Status == "cancelled") && d.MachineID == projectPlacementMachineID(p):
			mu.Unlock()
			if d.MachineAction != "" {
				queueRuntimeAction(w, p, d.MachineAction)
				return
			}
			rec, err := startAsyncDeployToMachine(p.ID, "retry", d.Commit, d.MachineID)
			if err != nil {
				writeJSON(w, 409, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, 202, rec)
			return
		case action == "delete-job" && done:
			appState.Deployments = append(append([]DeploymentRecord(nil), old[:i]...), old[i+1:]...)
		case action == "cancel" && d.Status == "queued":
			appState.Deployments[i].Status = "cancelled"
			appState.Deployments[i].FinishedAt = time.Now().UTC().Format(time.RFC3339)
			appState.Deployments[i].Log += "Cancelled before launch.\n"
		case action == "cancel" && d.MachineAction == "" && (d.Status == "building" || (d.Status == "running" && d.CanCancel)) && (d.Stage == "git" || d.Stage == "env" || d.Stage == "build"):
			appState.Deployments[i].CancelRequested = true
		default:
			mu.Unlock()
			writeJSON(w, 409, map[string]string{"error": "Action unavailable for this job or machine"})
			return
		}
		if saveStateLocked() != nil {
			appState.Deployments = old
			old[i] = d
			mu.Unlock()
			writeJSON(w, 500, map[string]string{"error": "Cannot save job change"})
			return
		}
		mu.Unlock()
		if action == "delete-job" {
			depStreamsMu.Lock()
			delete(depStreams, id)
			depStreamsMu.Unlock()
		}
		if action == "cancel" && d.Status == "queued" {
			if s := getDepStream(id); s != nil {
				s.finish("cancelled")
			}
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
		return
	}
	mu.Unlock()
	writeJSON(w, 404, map[string]string{"error": "Job unavailable"})
}
