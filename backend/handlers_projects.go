package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"reflect"
	"runtime"
	"strings"
	"time"
)

func handleProjects(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		var request struct {
			Project
			AutoAppOrigin bool `json:"autoAppOrigin"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			writeJSON(w, 400, map[string]string{"error": "Invalid JSON"})
			return
		}
		p := request.Project
		p.Name = strings.TrimSpace(p.Name)
		p.RepoURL = strings.TrimSpace(p.RepoURL)
		if p.RepoURL == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Repository URL is required"})
			return
		}
		p.Branch = strings.TrimSpace(p.Branch)
		p.Stack = strings.TrimSpace(p.Stack)
		p.MachineID = strings.TrimSpace(p.MachineID)
		if p.MachineID == "" && (os.Getenv("NANOVERCEL_REMOTE_ONLY") == "true" || containerStack(p.Stack)) {
			writeJSON(w, 400, map[string]string{"error": "Select a connected machine for this project"})
			return
		}
		if err := normalizeDeployment(&p); err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		p.ActiveMachineID = ""
		p.RootDir = strings.TrimSpace(p.RootDir)
		p.PublishDir = strings.TrimSpace(p.PublishDir)
		p.ApiBackendID = strings.TrimSpace(p.ApiBackendID)
		p.Host = sanitizeDomain(p.Host)
		p.HealthPath = strings.TrimSpace(p.HealthPath)
		if p.Host != "" && !isValidDomain(p.Host) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid project domain"})
			return
		}
		if p.Name == "" {
			writeJSON(w, 400, map[string]string{"error": "Project name is required"})
			return
		}
		p.ID = newProjectID()
		role, err := normalizeRole(p.Role, p.Stack)
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		p.Role = role
		if p.Branch == "" {
			p.Branch = "main"
		}
		if p.AppDir == "" {
			p.AppDir = "/home/ubuntu/apps/" + p.ID
		}
		if p.PublishDir == "" {
			p.PublishDir = defaultPublishDirForStack(p.Stack)
		}
		if _, err := resolveWorkDir(p); err != nil {
			writeJSON(w, 400, map[string]string{"error": "Invalid rootDir: " + err.Error()})
			return
		}
		if p.PublishDir != "" || isStaticStack(p.Stack) {
			if _, err := resolveServeDir(p); err != nil {
				writeJSON(w, 400, map[string]string{"error": "Invalid publishDir: " + err.Error()})
				return
			}
		}
		if p.ApiBackendID == p.ID {
			writeJSON(w, 400, map[string]string{"error": "apiBackendId cannot reference itself"})
			return
		}
		if p.ServiceName == "" {
			p.ServiceName = "nv-" + p.ID
		}
		if p.WebhookKey == "" {
			p.WebhookKey = randomHex(12)
		}
		if p.EnvVars == nil {
			p.EnvVars = map[string]string{}
		}
		if err := generateMissingSecrets(&p); err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		validatedEnvVars, err := applyProjectEnvironmentChanges(nil, p.EnvVars, nil, false)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		p.EnvVars = validatedEnvVars
		claims, _ := getRequestClaims(r)
		if p.AutoWebhook != nil && *p.AutoWebhook {
			_, token := githubConnection(claims)
			if _, _, ok := parseGitHubOwnerRepo(p.RepoURL); !ok || token == "" {
				writeJSON(w, 400, map[string]string{"error": "Connect GitHub and choose a GitHub repository, or disable automatic webhook setup."})
				return
			}
		}
		mu.Lock()
		if p.Port == 0 && (!isStaticStack(p.Stack) || strings.TrimSpace(p.MachineID) != "") {
			p.Port = nextAvailableProjectPort(appState.Projects, "")
			if p.Port == 0 {
				mu.Unlock()
				writeJSON(w, http.StatusInsufficientStorage, map[string]string{"error": "No available project ports"})
				return
			}
		}
		if err := validateProjectPort(p.Stack, p.Port); err != nil {
			mu.Unlock()
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		if p.BuildCmd == "" && p.StartCmd == "" {
			p.BuildCmd, p.StartCmd = stackDefaults(p.Stack, p.Port)
		}
		if !validGitBranchName(p.Branch) {
			mu.Unlock()
			writeJSON(w, 400, map[string]string{"error": "Invalid Git branch"})
			return
		}
		for _, existing := range appState.Projects {
			if existing.DeletedAt != "" && existing.ID != p.ID {
				continue
			}
			if existing.ID == p.ID {
				mu.Unlock()
				writeJSON(w, http.StatusConflict, map[string]string{"error": "Project ID collision. Retry creation."})
				return
			}
			if projectUsesPort(p) && projectUsesPort(existing) && existing.Port == p.Port {
				mu.Unlock()
				writeJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("Port %d is already in use by %s", p.Port, existing.ID)})
				return
			}
		}
		if claims.TenantID != "" {
			p.TenantID = claims.TenantID
		} else {
			p.TenantID = "default"
		}
		p.OwnerUserID = claims.UserID
		p.SubdomainLabel = allocateProjectLabel(p, appState.Projects)
		if request.AutoAppOrigin && p.Stack == "compose" {
			root, ssl := getTenantMainDomainLocked(p.TenantID)
			if !setComposeOrigin(&p, root, ssl) {
				mu.Unlock()
				writeJSON(w, 400, map[string]string{"error": "Choose a project domain or provide APP_ORIGIN."})
				return
			}
		}
		if p.AutoSubdomain != nil && *p.AutoSubdomain {
			root, _ := getTenantMainDomainLocked(p.TenantID)
			if p.Host != "" || !isValidDomain(root) || !isValidDomain(p.SubdomainLabel+"."+root) {
				mu.Unlock()
				writeJSON(w, 400, map[string]string{"error": "Automatic subdomains require a valid workspace domain and no custom domain."})
				return
			}
		}
		if p.MachineID == "" && (!isControlPlaneAdmin(claims) || p.TenantID != "default") {
			mu.Unlock()
			writeJSON(w, 400, map[string]string{"error": "Select a deployment machine in this workspace"})
			return
		}
		if p.MachineID != "" {
			machineFound := false
			for _, machine := range appState.Machines {
				if machine.ID == p.MachineID && machine.TenantID == p.TenantID {
					machineFound = true
					break
				}
			}
			if projectUsesPort(p) {
				for _, existing := range appState.Projects {
					if existing.DeletedAt != "" {
						continue
					}
					if projectUsesPort(existing) && existing.Port == p.Port {
						mu.Unlock()
						writeJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("Port %d is already in use by %s", p.Port, existing.ID)})
						return
					}
				}
			}
			if !machineFound {
				mu.Unlock()
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Deployment machine not found for this workspace"})
				return
			}
		}
		appState.Projects = append(appState.Projects, p)
		projs := append([]Project(nil), appState.Projects...)
		hasMain := sanitizeDomain(appState.MainDomain) != ""
		if err := saveStateLocked(); err != nil {
			mu.Unlock()
			writeJSON(w, 500, map[string]string{"error": "Failed to save state: " + err.Error()})
			return
		}
		mu.Unlock()
		if hasMain {
			_ = syncCaddyfile(projs)
		}
		go autoProvisionProjectDNS(p.ID)
		if p.AutoWebhook == nil {
			go autoRegisterProjectWebhook(p)
		}
		var deployment *DeploymentRecord
		if autoDeployEnabled(p) {
			rec, err := startAsyncDeploy(p.ID, "project-created", "")
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Project created but deployment could not be queued: " + err.Error()})
				return
			}
			deployment = &rec
		}
		var warning string
		if p.AutoWebhook != nil && *p.AutoWebhook && ensureGitHubWebhook(p) != nil {
			warning = "Project created, but webhook setup failed. Check GitHub repository webhook permissions."
		}
		writeJSON(w, http.StatusCreated, map[string]any{
			"warning":    warning,
			"project":    redactProjectForClaims(p, claims),
			"deployment": deployment,
		})

	case http.MethodPatch:
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		var body struct {
			ProjectID            string             `json:"projectId"`
			Name                 *string            `json:"name"`
			RepoURL              *string            `json:"repoUrl"`
			Branch               *string            `json:"branch"`
			Port                 *int               `json:"port"`
			Stack                *string            `json:"stack"`
			ComposeFile          *string            `json:"composeFile"`
			ComposePublicService *string            `json:"composePublicService"`
			MigrationServices    *[]string          `json:"migrationServices"`
			Role                 *string            `json:"role"`
			RootDir              *string            `json:"rootDir"`
			PublishDir           *string            `json:"publishDir"`
			ApiBackendID         *string            `json:"apiBackendId"`
			BuildCmd             *string            `json:"buildCmd"`
			StartCmd             *string            `json:"startCmd"`
			HealthPath           *string            `json:"healthPath"`
			Host                 *string            `json:"host"`
			ClearHost            bool               `json:"clearHost"`
			AutoHeal             *bool              `json:"autoHeal"`
			AutoDeploy           *bool              `json:"autoDeploy"`
			MachineID            *string            `json:"machineId"`
			EnvVars              *map[string]string `json:"envVars"`
			DeleteEnvVars        []string           `json:"deleteEnvVars"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, 400, map[string]string{"error": "Invalid JSON"})
			return
		}
		claims, claimsOK := getRequestClaims(r)
		if !claimsOK {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
			return
		}
		mu.Lock()
		idx := -1
		for i := range appState.Projects {
			if appState.Projects[i].ID == body.ProjectID {
				idx = i
				break
			}
		}
		if idx == -1 {
			mu.Unlock()
			writeJSON(w, 404, map[string]string{"error": "Project not found"})
			return
		}
		candidate := appState.Projects[idx]
		original := candidate
		if !tenantOwnsProject(claims, candidate) {
			mu.Unlock()
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "Project not found"})
			return
		}
		if body.Stack != nil {
			if v := strings.TrimSpace(*body.Stack); v != "" {
				candidate.Stack = v
			}
		}
		if body.Port != nil {
			if err := validateProjectPort(candidate.Stack, *body.Port); err != nil {
				mu.Unlock()
				writeJSON(w, 400, map[string]string{"error": err.Error()})
				return
			}
			if *body.Port != candidate.Port && *body.Port > 0 {
				for i := range appState.Projects {
					if i != idx && projectUsesPort(appState.Projects[i]) && appState.Projects[i].Port == *body.Port {
						conflictID := appState.Projects[i].ID
						mu.Unlock()
						writeJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("Port %d is already in use by %s", *body.Port, conflictID)})
						return
					}
				}
			}
			candidate.Port = *body.Port
		}
		if candidate.Port == 0 && (!isStaticStack(candidate.Stack) || candidate.MachineID != "") {
			candidate.Port = nextAvailableProjectPort(appState.Projects, candidate.ID)
			if candidate.Port == 0 {
				mu.Unlock()
				writeJSON(w, http.StatusInsufficientStorage, map[string]string{"error": "No available project ports"})
				return
			}
		}
		if err := validateProjectPort(candidate.Stack, candidate.Port); err != nil {
			mu.Unlock()
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		if projectUsesPort(candidate) {
			for i := range appState.Projects {
				if i != idx && projectUsesPort(appState.Projects[i]) && appState.Projects[i].Port == candidate.Port {
					conflictID := appState.Projects[i].ID
					mu.Unlock()
					writeJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("Port %d is already in use by %s", candidate.Port, conflictID)})
					return
				}
			}
		}
		if body.Role != nil {
			role, err := normalizeRole(*body.Role, candidate.Stack)
			if err != nil {
				mu.Unlock()
				writeJSON(w, 400, map[string]string{"error": err.Error()})
				return
			}
			candidate.Role = role
		} else if candidate.Role == "" {
			candidate.Role = defaultRoleForStack(candidate.Stack)
		}
		if body.RootDir != nil {
			candidate.RootDir = strings.TrimSpace(*body.RootDir)
		}
		if body.PublishDir != nil {
			candidate.PublishDir = strings.TrimSpace(*body.PublishDir)
		}
		if candidate.PublishDir == "" && isStaticStack(candidate.Stack) {
			candidate.PublishDir = defaultPublishDirForStack(candidate.Stack)
		}
		if body.ApiBackendID != nil {
			trimmed := strings.TrimSpace(*body.ApiBackendID)
			if trimmed == candidate.ID {
				mu.Unlock()
				writeJSON(w, 400, map[string]string{"error": "apiBackendId cannot reference itself"})
				return
			}
			candidate.ApiBackendID = trimmed
		}
		if _, err := resolveWorkDir(candidate); err != nil {
			mu.Unlock()
			writeJSON(w, 400, map[string]string{"error": "Invalid rootDir: " + err.Error()})
			return
		}
		if candidate.PublishDir != "" || isStaticStack(candidate.Stack) {
			if _, err := resolveServeDir(candidate); err != nil {
				mu.Unlock()
				writeJSON(w, 400, map[string]string{"error": "Invalid publishDir: " + err.Error()})
				return
			}
		}
		if body.Name != nil {
			if v := strings.TrimSpace(*body.Name); v != "" {
				candidate.Name = v
			}
		}
		if body.RepoURL != nil {
			if original.OwnerUserID != "" && original.OwnerUserID != claims.UserID && strings.TrimSpace(*body.RepoURL) != original.RepoURL {
				mu.Unlock()
				writeJSON(w, 403, map[string]string{"error": "Only the project owner can change its repository"})
				return
			}
			candidate.RepoURL = strings.TrimSpace(*body.RepoURL)
			if candidate.RepoURL == "" {
				mu.Unlock()
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Repository URL is required"})
				return
			}
		}
		if body.Branch != nil {
			branch := strings.TrimSpace(*body.Branch)
			if branch == "" {
				branch = "main"
			}
			if !validGitBranchName(branch) {
				mu.Unlock()
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid Git branch"})
				return
			}
			candidate.Branch = branch
		}
		if body.BuildCmd != nil {
			candidate.BuildCmd = strings.TrimSpace(*body.BuildCmd)
		}
		if body.StartCmd != nil {
			candidate.StartCmd = strings.TrimSpace(*body.StartCmd)
		}
		if body.HealthPath != nil {
			candidate.HealthPath = strings.TrimSpace(*body.HealthPath)
		}
		if original.Stack != candidate.Stack || original.Port != candidate.Port {
			oldBuild, oldStart := stackDefaults(original.Stack, original.Port)
			newBuild, newStart := stackDefaults(candidate.Stack, candidate.Port)
			buildUnchanged := body.BuildCmd == nil || strings.TrimSpace(*body.BuildCmd) == original.BuildCmd
			if (original.Stack != candidate.Stack && candidate.BuildCmd == "") || buildUnchanged && (original.BuildCmd == "" || original.BuildCmd == oldBuild) {
				candidate.BuildCmd = newBuild
			}
			startUnchanged := body.StartCmd == nil || strings.TrimSpace(*body.StartCmd) == original.StartCmd
			if (original.Stack != candidate.Stack && candidate.StartCmd == "") || startUnchanged && (original.StartCmd == "" || original.StartCmd == oldStart) {
				candidate.StartCmd = newStart
			}
		}
		if body.ComposeFile != nil {
			candidate.ComposeFile = *body.ComposeFile
		}
		if body.ComposePublicService != nil {
			candidate.ComposePublicService = *body.ComposePublicService
		}
		if body.MigrationServices != nil {
			candidate.MigrationServices = *body.MigrationServices
		}
		if err := normalizeDeployment(&candidate); err != nil {
			mu.Unlock()
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		if body.ClearHost || r.URL.Query().Get("clearHost") == "1" {
			candidate.Host = ""
		} else if body.Host != nil && strings.TrimSpace(*body.Host) != "" {
			candidate.Host = sanitizeDomain(*body.Host)
			if !isValidDomain(candidate.Host) {
				mu.Unlock()
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid project domain"})
				return
			}
		}
		if body.AutoHeal != nil {
			candidate.AutoHeal = *body.AutoHeal
		}
		if body.AutoDeploy != nil {
			candidate.AutoDeploy = body.AutoDeploy
		}
		if body.MachineID != nil {
			candidate.MachineID = strings.TrimSpace(*body.MachineID)
		}
		if candidate.MachineID == "" && (os.Getenv("NANOVERCEL_REMOTE_ONLY") == "true" || containerStack(candidate.Stack)) {
			mu.Unlock()
			writeJSON(w, 400, map[string]string{"error": "Select a connected deployment machine"})
			return
		}
		if candidate.MachineID != original.MachineID || candidate.Stack != original.Stack {
			if candidate.MachineID == "" && (!isControlPlaneAdmin(claims) || candidate.TenantID != "default") {
				mu.Unlock()
				writeJSON(w, 403, map[string]string{"error": "Select a deployment machine in this workspace"})
				return
			}
			for _, dep := range appState.Deployments {
				if dep.ProjectID == candidate.ID && (dep.Status == "running" || dep.Status == "building") {
					mu.Unlock()
					writeJSON(w, 409, map[string]string{"error": "Wait for the running deployment before changing machines or runtimes"})
					return
				}
			}
		}
		if candidate.MachineID != "" {
			machineFound := false
			for _, machine := range appState.Machines {
				if machine.ID == candidate.MachineID && machine.TenantID == candidate.TenantID {
					machineFound = true
					break
				}
			}
			if !machineFound {
				mu.Unlock()
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Deployment machine not found for this workspace"})
				return
			}
			if isStaticStack(candidate.Stack) && candidate.Port == 0 {
				candidate.Port = nextAvailableProjectPort(appState.Projects, candidate.ID)
				if candidate.Port == 0 {
					mu.Unlock()
					writeJSON(w, http.StatusInsufficientStorage, map[string]string{"error": "No available project ports"})
					return
				}
			}
		}
		envChanged := body.EnvVars != nil || len(body.DeleteEnvVars) > 0
		if envChanged {
			updates := map[string]string{}
			if body.EnvVars != nil {
				updates = *body.EnvVars
			}
			envVars, err := applyProjectEnvironmentChanges(candidate.EnvVars, updates, body.DeleteEnvVars, true)
			if err != nil {
				mu.Unlock()
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			candidate.EnvVars = envVars
		}
		deployChanged := original.RepoURL != candidate.RepoURL ||
			composeChanged(original, candidate) ||
			original.Branch != candidate.Branch ||
			original.Port != candidate.Port ||
			original.Stack != candidate.Stack ||
			original.RootDir != candidate.RootDir ||
			original.PublishDir != candidate.PublishDir ||
			original.ApiBackendID != candidate.ApiBackendID ||
			original.BuildCmd != candidate.BuildCmd ||
			original.StartCmd != candidate.StartCmd ||
			original.HealthPath != candidate.HealthPath ||
			original.MachineID != candidate.MachineID ||
			autoDeployEnabled(original) != autoDeployEnabled(candidate)
		// Compare the rest of the settings separately: the form sends unchanged
		// fields alongside its environment edits.
		withoutEnvChanges := candidate
		withoutEnvChanges.EnvVars = original.EnvVars
		envOnly := envChanged && reflect.DeepEqual(original, withoutEnvChanges)
		cancelled := make(map[int]DeploymentRecord)
		if original.MachineID != candidate.MachineID {
			for i := range appState.Deployments {
				dep := &appState.Deployments[i]
				if dep.ProjectID == candidate.ID && dep.Status == "queued" && dep.MachineID != candidate.MachineID {
					cancelled[i] = *dep
					dep.Status, dep.Stage = "cancelled", "cancelled"
					dep.FinishedAt = time.Now().UTC().Format(time.RFC3339)
					dep.Log += "Deployment cancelled because the target machine changed.\n"
				}
			}
		}
		appState.Projects[idx] = candidate
		updatedProj := appState.Projects[idx]
		projs := append([]Project(nil), appState.Projects...)
		if err := saveStateLocked(); err != nil {
			appState.Projects[idx] = original
			for i, previous := range cancelled {
				appState.Deployments[i] = previous
			}
			mu.Unlock()
			writeJSON(w, 500, map[string]string{"error": "Failed to save state: " + err.Error()})
			return
		}
		mu.Unlock()

		if envOnly {
			writeJSON(w, http.StatusOK, map[string]any{
				"ok": true, "project": redactProjectForClaims(updatedProj, claims),
				"manualDeployRequired": true,
			})
			return
		}

		for _, previous := range cancelled {
			if stream := getDepStream(previous.ID); stream != nil {
				stream.publish("Deployment cancelled because the target machine changed.")
				stream.finish("cancelled")
			}
		}
		if updatedProj.MachineID == "" {
			if err := syncSystemdUnit(updatedProj); err != nil {
				writeJSON(w, 500, map[string]string{"error": "Failed to sync systemd unit: " + err.Error()})
				return
			}
		}
		if runtime.GOOS == "linux" || updatedProj.MachineID == "" {
			if err := syncCaddyfile(projs); err != nil {
				writeJSON(w, 500, map[string]string{"error": "Failed to sync Caddyfile: " + err.Error()})
				return
			}
		}
		if original.RepoURL != updatedProj.RepoURL {
			go autoRegisterProjectWebhook(updatedProj)
		}
		if original.Host != updatedProj.Host || original.MachineID != updatedProj.MachineID {
			go autoProvisionProjectDNS(updatedProj.ID)
		}
		projectResponse := redactProjectForClaims(updatedProj, claims)
		response := map[string]any{"ok": true, "project": projectResponse}
		if deployChanged && autoDeployEnabled(updatedProj) {
			rec, err := startAsyncDeploy(updatedProj.ID, "settings-updated", "")
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Settings saved but deployment could not be queued: " + err.Error()})
				return
			}
			response["deployment"] = rec
			writeJSON(w, http.StatusAccepted, response)
			return
		}
		writeJSON(w, http.StatusOK, response)

	case http.MethodDelete:
		id := r.URL.Query().Get("projectId")
		claims, _ := getRequestClaims(r)
		// Legacy deletion runs local systemd and filesystem cleanup.
		if !isControlPlaneAdmin(claims) {
			writeJSON(w, 403, map[string]string{"error": "Use project trash and machine cleanup"})
			return
		}
		if err := deleteProject(id); err != nil {
			writeJSON(w, 404, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})

	default:
		http.Error(w, "Method not allowed", 405)
	}
}
