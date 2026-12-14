package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	backupFrequencyDaily   = "daily"
	backupFrequencyWeekly  = "weekly"
	backupFrequencyMonthly = "monthly"
)

func validBackupFrequency(value string) bool {
	return value == backupFrequencyDaily || value == backupFrequencyWeekly || value == backupFrequencyMonthly
}

func controlPlaneBackupProject() Project {
	return Project{
		ID: "__control_plane__", TenantID: "default", OwnerUserID: "admin",
		Name: "NanoVercel Control Plane", Stack: "go", Branch: "main",
		AppDir: filepath.Dir(stateFile), Port: 9090,
	}
}

// Backup visibility is intentionally stricter than the legacy default-tenant
// project visibility rule. A backup can contain source files and .env values,
// so it must stay with the project owner instead of being shared workspace-wide.
func backupProjectVisibleToClaims(claims SessionClaims, project Project) bool {
	if project.ID == "__control_plane__" {
		return isControlPlaneAdmin(claims)
	}
	if claims.TenantID == "" || (project.TenantID != "" && project.TenantID != claims.TenantID) {
		return false
	}
	if project.OwnerUserID != "" {
		return project.OwnerUserID == claims.UserID
	}
	// Legacy projects without an owner remain visible only to the primary
	// administrator; newly created projects always have OwnerUserID set.
	return isControlPlaneAdmin(claims)
}

func nextBackupTime(now time.Time, frequency string, hour int) time.Time {
	if hour < 0 || hour > 23 {
		hour = 2
	}
	if frequency == backupFrequencyMonthly {
		candidate := time.Date(now.Year(), now.Month(), now.Day(), hour, 0, 0, 0, time.UTC)
		if !candidate.After(now) {
			candidate = candidate.AddDate(0, 1, 0)
		}
		// AddDate can roll a 29th-31st into the following month. Clamp to
		// the last day of the intended month instead.
		monthEnd := time.Date(candidate.Year(), candidate.Month()+1, 0, hour, 0, 0, 0, time.UTC)
		day := now.Day()
		if day > monthEnd.Day() {
			day = monthEnd.Day()
		}
		return time.Date(candidate.Year(), candidate.Month(), day, hour, 0, 0, 0, time.UTC)
	}
	base := time.Date(now.Year(), now.Month(), now.Day(), hour, 0, 0, 0, time.UTC)
	if !base.After(now) {
		base = base.AddDate(0, 0, 1)
	}
	switch frequency {
	case backupFrequencyWeekly:
		for base.Weekday() != now.Weekday() {
			base = base.AddDate(0, 0, 1)
		}
	}
	return base
}

func followingBackupTime(previous time.Time, frequency string) time.Time {
	switch frequency {
	case backupFrequencyWeekly:
		return previous.AddDate(0, 0, 7)
	case backupFrequencyMonthly:
		nextMonth := previous.AddDate(0, 1, 0)
		if nextMonth.Day() != previous.Day() {
			return time.Date(nextMonth.Year(), nextMonth.Month()+1, 0, previous.Hour(), 0, 0, 0, time.UTC)
		}
		return nextMonth
	default:
		return previous.AddDate(0, 0, 1)
	}
}

func tenantBackupProjectLocked(claims SessionClaims, projectID string) (Project, bool) {
	if projectID == "__control_plane__" {
		project := controlPlaneBackupProject()
		return project, backupProjectVisibleToClaims(claims, project)
	}
	for _, project := range appState.Projects {
		if project.ID == projectID && backupProjectVisibleToClaims(claims, project) && project.DeletedAt == "" {
			return project, true
		}
	}
	return Project{}, false
}

func backupScheduleResponseLocked(claims SessionClaims) map[string]any {
	schedules := make([]BackupSchedule, 0)
	jobs := make([]BackupJob, 0)
	projects := make([]Project, 0)
	backupProjects := append([]Project(nil), appState.Projects...)
	if backupProjectVisibleToClaims(claims, controlPlaneBackupProject()) {
		backupProjects = append([]Project{controlPlaneBackupProject()}, backupProjects...)
	}
	for _, project := range backupProjects {
		if backupProjectVisibleToClaims(claims, project) {
			project.EnvVars = nil
			project.WebhookKey = ""
			projects = append(projects, project)
		}
	}
	for _, schedule := range appState.BackupSchedules {
		for _, project := range backupProjects {
			if project.ID == schedule.ProjectID && backupProjectVisibleToClaims(claims, project) {
				schedules = append(schedules, schedule)
				break
			}
		}
	}
	for _, job := range appState.BackupJobs {
		for _, project := range backupProjects {
			if project.ID == job.ProjectID && backupProjectVisibleToClaims(claims, project) {
				jobs = append(jobs, job)
				break
			}
		}
	}
	sort.Slice(jobs, func(i, j int) bool { return jobs[i].QueuedAt > jobs[j].QueuedAt })
	return map[string]any{"projects": projects, "schedules": schedules, "jobs": jobs}
}

func enqueueProjectBackupLocked(project Project, scheduleID string, retention int) (BackupJob, bool) {
	return enqueueProjectBackupForMachineLocked(project, scheduleID, retention, projectPlacementMachineID(project))
}

func enqueueProjectBackupForMachineLocked(project Project, scheduleID string, retention int, machineID string) (BackupJob, bool) {
	if retention < 1 || retention > 100 {
		retention = 14
	}
	for _, job := range appState.BackupJobs {
		if job.ProjectID == project.ID && job.MachineID == machineID && (job.Status == "queued" || job.Status == "running") {
			return job, false
		}
	}
	now := time.Now().UTC().Format(time.RFC3339)
	job := BackupJob{
		ID: randomHex(12), ScheduleID: scheduleID, ProjectID: project.ID,
		MachineID: machineID, Status: "queued", QueuedAt: now, Retention: retention,
	}
	appState.BackupJobs = append(appState.BackupJobs, job)
	for len(appState.BackupJobs) > 500 {
		removed := false
		for i, old := range appState.BackupJobs {
			if old.Status == "ready" || old.Status == "failed" {
				appState.BackupJobs = append(appState.BackupJobs[:i], appState.BackupJobs[i+1:]...)
				removed = true
				break
			}
		}
		if !removed {
			break
		}
	}
	return job, true
}

func runDueProjectBackups() {
	now := time.Now().UTC()
	var localJobs []BackupJob
	var localProjects []Project
	mu.Lock()
	changed := false
	backupProjects := append([]Project(nil), appState.Projects...)
	backupProjects = append([]Project{controlPlaneBackupProject()}, backupProjects...)
	for i := range appState.BackupSchedules {
		schedule := &appState.BackupSchedules[i]
		if !schedule.Enabled || schedule.NextRun == "" {
			continue
		}
		next, err := time.Parse(time.RFC3339, schedule.NextRun)
		if err != nil || next.After(now) {
			continue
		}
		for _, project := range backupProjects {
			projectMachineID := projectPlacementMachineID(project)
			matchesMachine := projectMachineID == schedule.MachineID || (schedule.MachineID == "__host__" && projectMachineID == "")
			if project.ID == schedule.ProjectID && matchesMachine && project.DeletedAt == "" {
				job, created := enqueueProjectBackupForMachineLocked(project, schedule.ID, schedule.Retention, schedule.MachineID)
				if created && schedule.MachineID == "__host__" {
					localJobs = append(localJobs, job)
					localProjects = append(localProjects, project)
				}
				break
			}
		}
		schedule.LastRun = now.Format(time.RFC3339)
		schedule.NextRun = followingBackupTime(next, schedule.Frequency).Format(time.RFC3339)
		changed = true
	}
	if changed {
		_ = saveStateLocked()
	}
	mu.Unlock()
	for i := range localJobs {
		go executeLocalProjectBackup(localJobs[i], localProjects[i])
	}
}

func executeLocalProjectBackup(job BackupJob, project Project) {
	appDir := filepath.Join("/var/lib/nanovercel/apps", project.ID)
	if project.ID == "__control_plane__" {
		appDir = filepath.Dir(stateFile)
	}
	root := filepath.Join(backupDir, "projects", project.ID)
	archive := filepath.Join(root, project.ID+"-"+time.Now().UTC().Format("20060102-150405")+".tar.gz")
	tmp := archive + ".tmp"
	status, name, size, failure := "ready", filepath.Base(archive), "", ""
	if err := os.MkdirAll(root, 0o700); err != nil {
		failure, status = err.Error(), "failed"
	} else if _, err := os.Stat(appDir); err != nil {
		failure, status = "project directory is not available on the control plane", "failed"
	} else {
		cmd := exec.Command("tar", "--create", "--gzip", "--file", tmp, "--exclude=.git", "--exclude=node_modules", "--exclude=.next/cache", "--exclude=dist", "--exclude=build", "--exclude=.venv", "--exclude=coverage", "--directory", appDir, ".")
		if err := cmd.Run(); err != nil {
			failure, status = err.Error(), "failed"
		} else if err := os.Chmod(tmp, 0o600); err != nil {
			failure, status = err.Error(), "failed"
		} else if err := os.Rename(tmp, archive); err != nil {
			failure, status = err.Error(), "failed"
		} else if info, err := os.Stat(archive); err == nil {
			if info.Size() < 1024*1024 {
				size = fmt.Sprintf("%.1f KB", float64(info.Size())/1024)
			} else {
				size = fmt.Sprintf("%.2f MB", float64(info.Size())/(1024*1024))
			}
			archives, _ := filepath.Glob(filepath.Join(root, "*.tar.gz"))
			sort.Slice(archives, func(i, j int) bool {
				a, _ := os.Stat(archives[i])
				b, _ := os.Stat(archives[j])
				return a.ModTime().After(b.ModTime())
			})
			for _, old := range archives[job.Retention:] {
				_ = os.Remove(old)
			}
		} else {
			failure, status = err.Error(), "failed"
		}
	}
	_ = os.Remove(tmp)
	mu.Lock()
	for i := range appState.BackupJobs {
		if appState.BackupJobs[i].ID == job.ID {
			appState.BackupJobs[i].Status = status
			appState.BackupJobs[i].Name = name
			appState.BackupJobs[i].Size = size
			appState.BackupJobs[i].Error = failure
			appState.BackupJobs[i].FinishedAt = time.Now().UTC().Format(time.RFC3339)
			break
		}
	}
	_ = saveStateLocked()
	mu.Unlock()
}

func startProjectBackupScheduler() {
	go func() {
		runDueProjectBackups()
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for range ticker.C {
			runDueProjectBackups()
		}
	}()
}

func handleProjectBackups(w http.ResponseWriter, r *http.Request) {
	claims, ok := getRequestClaims(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Sign in required"})
		return
	}
	switch r.Method {
	case http.MethodGet:
		mu.RLock()
		response := backupScheduleResponseLocked(claims)
		mu.RUnlock()
		writeJSON(w, http.StatusOK, response)
	case http.MethodPost:
		r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
		var body struct {
			ProjectID string `json:"projectId"`
			MachineID string `json:"machineId"`
			Frequency string `json:"frequency"`
			Hour      int    `json:"hour"`
			Retention int    `json:"retention"`
			Enabled   *bool  `json:"enabled"`
			RunNow    bool   `json:"runNow"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
			return
		}
		body.ProjectID = strings.TrimSpace(body.ProjectID)
		body.MachineID = strings.TrimSpace(body.MachineID)
		body.Frequency = strings.ToLower(strings.TrimSpace(body.Frequency))
		if body.ProjectID == "" || !validBackupFrequency(body.Frequency) || body.Hour < 0 || body.Hour > 23 || body.Retention < 1 || body.Retention > 100 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Choose a project, machine, valid frequency, hour (0-23), and retention (1-100)."})
			return
		}
		mu.Lock()
		project, found := tenantBackupProjectLocked(claims, body.ProjectID)
		projectMachineID := projectPlacementMachineID(project)
		if !found {
			mu.Unlock()
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Project not found"})
			return
		} else if (projectMachineID == "" || body.MachineID == "__host__") && !isControlPlaneAdmin(claims) {
			mu.Unlock()
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "Select a workspace machine"})
			return
		} else if projectMachineID == "" && body.MachineID == "__host__" {
			// Keep the control-plane target explicit in schedules while the
			// project model uses an empty machine ID for local deployment.
		} else if projectMachineID != body.MachineID {
			mu.Unlock()
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "The selected machine is not the project's deployment machine."})
			return
		}
		enabled := true
		if body.Enabled != nil {
			enabled = *body.Enabled
		}
		now := time.Now().UTC()
		schedule := BackupSchedule{ID: "bs_" + randomHex(10), TenantID: claims.TenantID, ProjectID: body.ProjectID, MachineID: body.MachineID, Frequency: body.Frequency, Hour: body.Hour, Retention: body.Retention, Enabled: enabled, CreatedAt: now.Format(time.RFC3339)}
		schedule.NextRun = nextBackupTime(now, schedule.Frequency, schedule.Hour).Format(time.RFC3339)
		appState.BackupSchedules = append(appState.BackupSchedules, schedule)
		var job BackupJob
		if body.RunNow {
			job, _ = enqueueProjectBackupForMachineLocked(project, schedule.ID, schedule.Retention, body.MachineID)
		}
		err := saveStateLocked()
		response := backupScheduleResponseLocked(claims)
		mu.Unlock()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to save backup schedule"})
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"schedule": schedule, "job": job, "schedules": response["schedules"], "jobs": response["jobs"]})
	case http.MethodDelete:
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		if id == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Schedule ID is required"})
			return
		}
		mu.Lock()
		removed := false
		for i := range appState.BackupSchedules {
			schedule := appState.BackupSchedules[i]
			_, projectVisible := tenantBackupProjectLocked(claims, schedule.ProjectID)
			if schedule.ID == id && projectVisible {
				appState.BackupSchedules = append(appState.BackupSchedules[:i], appState.BackupSchedules[i+1:]...)
				removed = true
				break
			}
		}
		if removed {
			_ = saveStateLocked()
		}
		mu.Unlock()
		if !removed {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "Backup schedule not found"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func handleProjectBackupReport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	var body struct {
		Token    string `json:"token"`
		BackupID string `json:"backupId"`
		Status   string `json:"status"`
		Name     string `json:"name"`
		Size     string `json:"size"`
		Error    string `json:"error"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return
	}
	machine, ok := authenticateMachineToken(body.Token)
	if !ok || strings.TrimSpace(body.BackupID) == "" || (body.Status != "ready" && body.Status != "failed") {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid backup report"})
		return
	}
	mu.Lock()
	defer mu.Unlock()
	for i := range appState.BackupJobs {
		job := &appState.BackupJobs[i]
		if job.ID != body.BackupID || job.MachineID != machine.ID || job.Status != "running" {
			continue
		}
		job.Status = body.Status
		job.Name, job.Size, job.Error = strings.TrimSpace(body.Name), strings.TrimSpace(body.Size), strings.TrimSpace(body.Error)
		job.FinishedAt = time.Now().UTC().Format(time.RFC3339)
		if err := saveStateLocked(); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": fmt.Sprintf("save backup result: %v", err)})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "backup": *job})
		return
	}
	writeJSON(w, http.StatusNotFound, map[string]string{"error": "Backup job not found"})
}
