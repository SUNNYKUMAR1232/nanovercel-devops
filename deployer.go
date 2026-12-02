package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func writeEnvFile(p Project) error {
	if len(p.EnvVars) == 0 {
		return nil
	}
	var sb strings.Builder
	for k, v := range p.EnvVars {
		cleanKey := strings.TrimSpace(k)
		if cleanKey == "" {
			continue
		}
		escaped := strings.ReplaceAll(v, `"`, `\"`)
		sb.WriteString(fmt.Sprintf("%s=\"%s\"\n", cleanKey, escaped))
	}
	envBytes := []byte(sb.String())
	mainEnv := filepath.Join(p.AppDir, ".env")
	if err := os.WriteFile(mainEnv, envBytes, 0o640); err != nil {
		return err
	}
	_ = exec.Command("chown", "ubuntu:ubuntu", mainEnv).Run()
	standaloneDir := filepath.Join(p.AppDir, ".next", "standalone")
	if _, err := os.Stat(standaloneDir); err == nil {
		standaloneEnv := filepath.Join(standaloneDir, ".env")
		_ = os.WriteFile(standaloneEnv, envBytes, 0o640)
		_ = exec.Command("chown", "ubuntu:ubuntu", standaloneEnv).Run()
	}
	return nil
}

func syncSystemdUnit(p Project) error {
	unit := fmt.Sprintf(`[Unit]
Description=NanoVercel App: %s
After=network.target postgresql.service

[Service]
Type=simple
User=ubuntu
WorkingDirectory=%s
Environment=PORT=%d
Environment=NODE_ENV=production
EnvironmentFile=-%s/.env
ExecStart=/bin/bash -lc '%s'
Restart=always
RestartSec=3

[Install]
WantedBy=multi-user.target
`, p.Name, p.AppDir, p.Port, p.AppDir, p.StartCmd)

	unitPath := fmt.Sprintf("/etc/systemd/system/%s.service", p.ServiceName)
	if err := os.WriteFile(unitPath, []byte(unit), 0o644); err != nil {
		return err
	}
	if out, err := exec.Command("systemctl", "daemon-reload").CombinedOutput(); err != nil {
		return fmt.Errorf("daemon-reload: %w (%s)", err, string(out))
	}
	if out, err := exec.Command("systemctl", "enable", p.ServiceName).CombinedOutput(); err != nil {
		return fmt.Errorf("enable: %w (%s)", err, string(out))
	}
	return nil
}

func syncCaddyfile(projects []Project) error {
	var sb strings.Builder
	sb.WriteString("# Managed automatically by NanoVercel DevOps Engine\n")
	sb.WriteString(":80 {\n")
	sb.WriteString("\tredir /_deploy /_deploy/ 308\n")
	sb.WriteString("\thandle_path /_deploy/* {\n")
	sb.WriteString("\t\treverse_proxy 127.0.0.1:9090\n")
	sb.WriteString("\t}\n")

	for _, p := range projects {
		sb.WriteString(fmt.Sprintf("\tredir /app/%s /app/%s/ 308\n", p.ID, p.ID))
		sb.WriteString(fmt.Sprintf("\thandle_path /app/%s/* {\n\t\treverse_proxy 127.0.0.1:%d\n\t}\n", p.ID, p.Port))
	}

	for _, p := range projects {
		host := strings.TrimSpace(p.Host)
		if host != "" && !strings.HasSuffix(host, ".trycloudflare.com") && !strings.HasSuffix(host, ".sslip.io") {
			matcher := "h_" + strings.ReplaceAll(p.ID, "-", "_")
			sb.WriteString(fmt.Sprintf("\t@%s host %s\n", matcher, host))
			sb.WriteString(fmt.Sprintf("\thandle @%s {\n\t\treverse_proxy 127.0.0.1:%d\n\t}\n", matcher, p.Port))
		}
	}

	sb.WriteString("\thandle {\n")
	if len(projects) > 0 {
		sb.WriteString(fmt.Sprintf("\t\treverse_proxy 127.0.0.1:%d\n", projects[0].Port))
	} else {
		sb.WriteString("\t\treverse_proxy 127.0.0.1:9090\n")
	}
	sb.WriteString("\t}\n")
	sb.WriteString("}\n")

	if err := os.WriteFile(caddyFile, []byte(sb.String()), 0o644); err != nil {
		return err
	}
	if out, err := exec.Command("systemctl", "reload", "caddy").CombinedOutput(); err != nil {
		return fmt.Errorf("caddy reload: %w (%s)", err, string(out))
	}
	return nil
}

func cleanupStorage() string {
	cmds := []string{
		"rm -rf /root/.npm /root/.cache /home/ubuntu/.npm /var/cache/apt/archives/*.deb /var/lib/apt/lists/* /tmp/*.sh /tmp/nanovercel*",
		"journalctl --vacuum-size=10M 2>&1 || true",
	}
	mu.RLock()
	for _, p := range appState.Projects {
		if strings.TrimSpace(p.AppDir) != "" {
			cmds = append(cmds,
				fmt.Sprintf("rm -rf %q/.next/cache %q/node_modules/.cache", p.AppDir, p.AppDir),
				fmt.Sprintf("git -C %q gc --prune=now --quiet 2>/dev/null || true", p.AppDir),
			)
		}
	}
	mu.RUnlock()
	out, _ := exec.Command("/bin/bash", "-lc", strings.Join(cmds, " ; ")+" ; df -h /").CombinedOutput()
	return strings.TrimSpace(string(out))
}

func deployProject(projectID, trigger, targetCommit string) DeploymentRecord {
	deployMu.Lock()
	defer deployMu.Unlock()

	mu.RLock()
	var proj *Project
	for i := range appState.Projects {
		if appState.Projects[i].ID == projectID {
			cp := appState.Projects[i]
			proj = &cp
			break
		}
	}
	mu.RUnlock()

	rec := DeploymentRecord{
		ID:        "dep_" + randomHex(6),
		ProjectID: projectID,
		Status:    "building",
		StartedAt: time.Now().UTC().Format(time.RFC3339),
		Trigger:   trigger,
	}
	if proj == nil {
		rec.Status = "failed"
		rec.Log = "Project not found"
		rec.FinishedAt = time.Now().UTC().Format(time.RFC3339)
		return rec
	}

	var logBuf strings.Builder
	appendLog := func(s string) {
		logBuf.WriteString(s)
		if !strings.HasSuffix(s, "\n") {
			logBuf.WriteString("\n")
		}
	}
	runStep := func(dir, cmd string) error {
		appendLog("$ " + cmd)
		c := exec.Command("/bin/bash", "-lc", cmd)
		if dir != "" {
			c.Dir = dir
		}
		out, err := c.CombinedOutput()
		if len(out) > 0 {
			appendLog(string(out))
		}
		return err
	}

	appendLog(fmt.Sprintf("=== NanoVercel DevOps Deploy [%s] branch=%s trigger=%s ===", proj.Name, proj.Branch, trigger))

	if _, err := os.Stat(filepath.Join(proj.AppDir, ".git")); os.IsNotExist(err) {
		_ = os.MkdirAll(filepath.Dir(proj.AppDir), 0o755)
		if err := runStep("", fmt.Sprintf("git clone --branch %q %q %q", proj.Branch, proj.RepoURL, proj.AppDir)); err != nil {
			rec.Status = "failed"
			appendLog("ERROR: git clone failed: " + err.Error())
		}
	} else {
		if err := runStep(proj.AppDir, fmt.Sprintf("git fetch origin %q && git reset --hard origin/%q", proj.Branch, proj.Branch)); err != nil {
			rec.Status = "failed"
			appendLog("ERROR: git pull failed: " + err.Error())
		}
	}

	if rec.Status != "failed" && strings.TrimSpace(targetCommit) != "" {
		if err := runStep(proj.AppDir, fmt.Sprintf("git checkout --force %q", targetCommit)); err != nil {
			rec.Status = "failed"
			appendLog("ERROR: rollback checkout failed: " + err.Error())
		}
	}

	if rec.Status != "failed" {
		if out, err := exec.Command("git", "-C", proj.AppDir, "rev-parse", "--short", "HEAD").Output(); err == nil {
			rec.Commit = strings.TrimSpace(string(out))
		}
		if err := writeEnvFile(*proj); err != nil {
			rec.Status = "failed"
			appendLog("ERROR: writing .env failed: " + err.Error())
		}
	}

	if rec.Status != "failed" && strings.TrimSpace(proj.BuildCmd) != "" {
		if err := runStep(proj.AppDir, proj.BuildCmd); err != nil {
			rec.Status = "failed"
			appendLog("ERROR: build failed: " + err.Error())
		}
	}

	if rec.Status != "failed" {
		_ = writeEnvFile(*proj)
		_ = exec.Command("chown", "-R", "ubuntu:ubuntu", proj.AppDir).Run()
		if err := syncSystemdUnit(*proj); err != nil {
			rec.Status = "failed"
			appendLog("ERROR: systemd sync failed: " + err.Error())
		} else if err := runStep("", fmt.Sprintf("systemctl restart %s", proj.ServiceName)); err != nil {
			rec.Status = "failed"
			appendLog("ERROR: service restart failed: " + err.Error())
		}
	}

	if rec.Status != "failed" {
		mu.RLock()
		projs := append([]Project(nil), appState.Projects...)
		mu.RUnlock()
		if err := syncCaddyfile(projs); err != nil {
			appendLog("WARN: caddy sync issue: " + err.Error())
		}
		appendLog("=== Cleaning build & system caches ===")
		appendLog(cleanupStorage())
		rec.Status = "ready"
		appendLog("=== Deploy succeeded! ===")
	}

	rec.FinishedAt = time.Now().UTC().Format(time.RFC3339)
	rec.Log = logBuf.String()

	mu.Lock()
	for i := range appState.Projects {
		if appState.Projects[i].ID == projectID {
			if rec.Commit != "" {
				appState.Projects[i].LastCommit = rec.Commit
			}
			appState.Projects[i].LastStatus = rec.Status
			appState.Projects[i].LastDeploy = rec.FinishedAt
		}
	}
	appState.Deployments = append([]DeploymentRecord{rec}, appState.Deployments...)
	if len(appState.Deployments) > 15 {
		appState.Deployments = appState.Deployments[:15]
	}
	_ = saveStateLocked()
	mu.Unlock()

	return rec
}

func deleteProject(projectID string) error {
	mu.Lock()
	var removed *Project
	remaining := make([]Project, 0, len(appState.Projects))
	for _, p := range appState.Projects {
		if p.ID == projectID {
			cp := p
			removed = &cp
			continue
		}
		remaining = append(remaining, p)
	}
	if removed == nil {
		mu.Unlock()
		return fmt.Errorf("project not found")
	}
	appState.Projects = remaining
	_ = saveStateLocked()
	mu.Unlock()

	_ = exec.Command("systemctl", "disable", "--now", removed.ServiceName).Run()
	_ = os.Remove(fmt.Sprintf("/etc/systemd/system/%s.service", removed.ServiceName))
	_ = exec.Command("systemctl", "daemon-reload").Run()
	if strings.HasPrefix(removed.AppDir, "/home/ubuntu/apps/") {
		_ = os.RemoveAll(removed.AppDir)
	}
	_ = syncCaddyfile(remaining)
	return nil
}
