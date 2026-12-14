package main

import (
	"net/http"
	"os"
)

func newRouter() *http.ServeMux {
	mux := http.NewServeMux()
	registerAnalytics(mux)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
	mux.HandleFunc("GET /api/machines/docker", requireAuth(handleDocker))
	mux.HandleFunc("POST /api/machines/docker", requireAuth(handleDocker))
	mux.HandleFunc("POST /api/machines/docker/poll", pollDocker)

	registerWebRoutes(mux)
	mux.HandleFunc("/api/auth/login", handlePasswordLogin)
	registrationEnabled := os.Getenv("NANOVERCEL_ALLOW_REGISTRATION") == "true"
	if registrationEnabled {
		mux.HandleFunc("/api/auth/register", handleRegister)
	}
	if os.Getenv("NANOVERCEL_ALLOW_GOOGLE") == "true" {
		mux.HandleFunc("/api/auth/google", handleGoogleOAuthStart)
		mux.HandleFunc("/api/auth/google/callback", handleGoogleOAuthCallback)
	}
	mux.HandleFunc("/api/tenants/members", requireAuth(handleTenantMembers))
	mux.HandleFunc("/api/machines", requireAuth(handleMachines))
	mux.HandleFunc("GET /api/machines/services", requireAuth(handleMachineServices))
	mux.HandleFunc("/api/machines/settings", handleMachineSettings)
	mux.HandleFunc("/api/machines/heartbeat", handleMachineHeartbeat)
	mux.HandleFunc("POST /api/machines/terminal", handleAgentTerminal)
	mux.HandleFunc("/api/machines/config", handleMachineConfig)
	mux.HandleFunc("/api/machines/jobs/claim", handleMachineJobClaim)
	mux.HandleFunc("/api/machines/jobs/inspect", handleWorkerInspection)
	mux.HandleFunc("/api/projects/inspect", requireAuth(handleRepositoryPreview))
	mux.HandleFunc("/api/machines/jobs/report", handleMachineJobReport)
	mux.HandleFunc("/api/admin/users", requireSuperAdmin(handleAdminUsers))
	mux.HandleFunc("/api/account/marketing", requireAuth(handleMarketing))
	mux.HandleFunc("/api/admin/matrix", requireSuperAdmin(handleAdminMatrix))
	mux.HandleFunc("/api/admin/secrets", requireSuperAdmin(handleAdminSecretCatalog))
	mux.HandleFunc("/api/admin/secrets/unlock", requireSuperAdmin(handleAdminSecretsUnlock))
	mux.HandleFunc("/api/admin/secrets/integration", requireSuperAdmin(handleAdminIntegrationSecret))
	mux.HandleFunc("/api/admin/secrets/machine/rotate", requireSuperAdmin(handleAdminMachineSecretRotate))
	mux.HandleFunc("/api/admin/demo-account", requireSuperAdmin(handleAdminDemoAccount))
	mux.HandleFunc("/api/demo/overview", requireDemoAuth(handleDemoOverview))
	mux.HandleFunc("/api/demo/projects", requireDemoAuth(handleDemoProjects))
	mux.HandleFunc("/api/demo/chat", requireDemoAuth(handleDemoChat))

	mux.HandleFunc("/api/auth/logout", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(405)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "nv_session", Value: "", Path: "/", MaxAge: -1})
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("/api/auth/github", handleGitHubOAuthStart)
	mux.HandleFunc("/api/auth/github/callback", handleGitHubOAuthCallback)

	mux.HandleFunc("/api/auth/me", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		claims, authed := getRequestClaims(r)
		var wsName string
		if authed {
			mu.RLock()
			for _, t := range appState.Tenants {
				if t.ID == claims.TenantID {
					wsName = t.Name
					break
				}
			}
			mu.RUnlock()
		}
		response := map[string]any{
			"authenticated":       authed,
			"githubEnabled":       githubLoginEnabled(),
			"registrationEnabled": registrationEnabled,
			"user":                claims,
			"workspaceName":       wsName,
		}
		if authed && isControlPlaneAdmin(claims) {
			response["publicIp"] = publicIP
		}
		writeJSON(w, 200, response)
	})

	mux.HandleFunc("/api/monitoring/beszel/overview", requireSuperAdmin(handleBeszelOverview))
	mux.HandleFunc("/api/monitoring/beszel/history", requireSuperAdmin(handleBeszelHistory))
	mux.HandleFunc("/api/monitoring/alerts", requireSuperAdmin(handleMonitoringAlerts))
	mux.HandleFunc("/api/metrics", requireAuth(handleMetrics))

	mux.HandleFunc("/api/projects", requireAuth(handleProjects))

	mux.HandleFunc("/api/projects/primary", requireSuperAdmin(handlePrimaryProject))

	mux.HandleFunc("/api/projects/env", requireAuth(handleProjectEnv))
	mux.HandleFunc("/api/projects/repair-routing", requireAuth(handleRoutingRepair))
	mux.HandleFunc("/api/projects/secrets/reveal", requireAuth(revealProjectSecret))
	mux.HandleFunc("/api/projects/secrets/rotate", requireAuth(handleProjectSecretRotation))

	mux.HandleFunc("/api/projects/action", requireAuth(handleProjectAction))

	mux.HandleFunc("/api/deployments/log", requireAuth(handleDeploymentLog))

	mux.HandleFunc("/api/deployments/stream", requireAuth(handleDeploymentStream))

	mux.HandleFunc("/api/projects/logs", requireAuth(handleProjectLogs))

	// Real-time SSE Log Stream
	mux.HandleFunc("/api/projects/logs/stream", requireAuth(handleProjectLogStream))

	mux.HandleFunc("/api/backups/create", requireSuperAdmin(handleBackupCreate))
	mux.HandleFunc("/api/backups/projects", handleProjectBackups)
	mux.HandleFunc("/api/machines/backups/report", handleProjectBackupReport)

	mux.HandleFunc("/api/backups/download", requireSuperAdmin(handleBackupDownload))

	mux.HandleFunc("/api/tunnel", requireSuperAdmin(handleTunnel))

	mux.HandleFunc("/api/domains/check", requireSuperAdmin(handleDomainCheck))
	mux.HandleFunc("/api/domains/connect", requireAuth(handleDomainConnect))
	mux.HandleFunc("/api/domains/main", requireAuth(handleMainDomain))
	mux.HandleFunc("/api/domains/auto-dns", requireSuperAdmin(handleAutoDNS))
	mux.HandleFunc("/api/ai/config", requireSuperAdmin(handleAIConfig))
	mux.HandleFunc("/api/ai/models", requireSuperAdmin(handleAIModels))
	mux.HandleFunc("/api/ai/chat", requireAuth(handleAIChat))
	mux.HandleFunc("/api/ai/autofix", requireSuperAdmin(handleAIAutoFix))
	mux.HandleFunc("/api/github/config", requireAuth(handleGitHubConfig))
	mux.HandleFunc("/api/github/repos", requireAuth(handleGitHubRepos))
	mux.HandleFunc("/api/security", requireSuperAdmin(handleSecurityConfig))
	mux.HandleFunc("/api/security/block", requireSuperAdmin(handleSecurityBlock))
	mux.HandleFunc("/api/security/cloudflare", requireSuperAdmin(handleSecurityCloudflare))
	mux.HandleFunc("/api/terminal/exec", requireAuth(handleTerminalExec))
	mux.HandleFunc("/api/terminal/ws", requireAuth(handleTerminalWS))

	mux.HandleFunc("/api/system/cleanup", requireSuperAdmin(handleSystemCleanup))

	mux.HandleFunc("/api/webhook/control-plane", handleControlPlaneWebhook)

	mux.HandleFunc("/api/webhook/", handleProjectWebhook)

	return mux
}
