package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type depStream struct {
	mu     sync.Mutex
	lines  []string
	subs   map[chan string]struct{}
	done   bool
	status string
}

var (
	depStreamsMu sync.RWMutex
	depStreams   = map[string]*depStream{}

	projectLocksMu sync.Mutex
	projectLocks   = map[string]*sync.Mutex{}

	caddyMu sync.Mutex
)

func newDepStream() *depStream {
	return &depStream{
		subs: make(map[chan string]struct{}),
	}
}

func (s *depStream) publish(text string) {
	clean := strings.ReplaceAll(text, "\r\n", "\n")
	clean = strings.TrimRight(clean, "\n")
	parts := strings.Split(clean, "\n")

	s.mu.Lock()
	defer s.mu.Unlock()
	for _, line := range parts {
		line = strings.TrimRight(line, "\r")
		s.lines = append(s.lines, line)
		for ch := range s.subs {
			select {
			case ch <- line:
			default:
			}
		}
	}
}

func (s *depStream) subscribe() ([]string, chan string, bool, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	replay := append([]string(nil), s.lines...)
	if s.done {
		return replay, nil, true, s.status
	}
	ch := make(chan string, 512)
	s.subs[ch] = struct{}{}
	return replay, ch, false, ""
}

func (s *depStream) unsubscribe(ch chan string) {
	if ch == nil {
		return
	}
	s.mu.Lock()
	if _, ok := s.subs[ch]; ok {
		delete(s.subs, ch)
		close(ch)
	}
	s.mu.Unlock()
}

func (s *depStream) finish(status string) {
	s.mu.Lock()
	s.done = true
	s.status = status
	for ch := range s.subs {
		delete(s.subs, ch)
		close(ch)
	}
	s.mu.Unlock()
}

func (s *depStream) finalStatus() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

func getDepStream(depID string) *depStream {
	depStreamsMu.RLock()
	defer depStreamsMu.RUnlock()
	return depStreams[depID]
}

func getProjectLock(projectID string) *sync.Mutex {
	projectLocksMu.Lock()
	defer projectLocksMu.Unlock()
	if m, ok := projectLocks[projectID]; ok {
		return m
	}
	m := &sync.Mutex{}
	projectLocks[projectID] = m
	return m
}

func pruneOldStreamsLocked(keepIDs map[string]struct{}) {
	if len(depStreams) <= 30 {
		return
	}
	for id, st := range depStreams {
		if _, keep := keepIDs[id]; keep {
			continue
		}
		st.mu.Lock()
		isDone := st.done
		st.mu.Unlock()
		if isDone {
			delete(depStreams, id)
		}
	}
}

func writeEnvFile(p Project) error {
	mainEnv := filepath.Join(p.AppDir, ".env")
	standaloneDir := filepath.Join(p.AppDir, ".next", "standalone")
	standaloneEnv := filepath.Join(standaloneDir, ".env")

	var sb strings.Builder
	count := 0
	for k, v := range p.EnvVars {
		cleanKey := strings.TrimSpace(k)
		if cleanKey == "" {
			continue
		}
		escaped := strings.ReplaceAll(v, `"`, `\"`)
		sb.WriteString(fmt.Sprintf("%s=\"%s\"\n", cleanKey, escaped))
		count++
	}

	if len(p.EnvVars) == 0 || count == 0 {
		if err := os.Remove(mainEnv); err != nil && !os.IsNotExist(err) {
			return err
		}
		if err := os.Remove(standaloneEnv); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}

	if _, err := os.Stat(p.AppDir); os.IsNotExist(err) {
		// Avoid creating AppDir before initial git clone.
		return nil
	}

	envBytes := []byte(sb.String())
	if err := os.WriteFile(mainEnv, envBytes, 0o640); err != nil {
		return err
	}
	_ = exec.Command("chown", "ubuntu:ubuntu", mainEnv).Run()
	if _, err := os.Stat(standaloneDir); err == nil {
		if err := os.WriteFile(standaloneEnv, envBytes, 0o640); err != nil {
			return err
		}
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
	caddyMu.Lock()
	defer caddyMu.Unlock()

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
		host = strings.TrimPrefix(host, "https://")
		host = strings.TrimPrefix(host, "http://")
		host = strings.TrimRight(host, "/")
		if host != "" && !strings.HasSuffix(host, ".trycloudflare.com") {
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

func startAsyncDeploy(projectID, trigger, targetCommit string) (DeploymentRecord, error) {
	mu.Lock()
	var found bool
	for _, p := range appState.Projects {
		if p.ID == projectID {
			found = true
			break
		}
	}
	if !found {
		mu.Unlock()
		return DeploymentRecord{}, fmt.Errorf("project not found")
	}

	rec := DeploymentRecord{
		ID:        "dep_" + randomHex(6),
		ProjectID: projectID,
		Status:    "building",
		Stage:     "git",
		StartedAt: time.Now().UTC().Format(time.RFC3339),
		Commit:    strings.TrimSpace(targetCommit),
		Trigger:   trigger,
	}

	appState.Deployments = append([]DeploymentRecord{rec}, appState.Deployments...)
	if len(appState.Deployments) > 15 {
		appState.Deployments = appState.Deployments[:15]
	}
	keepIDs := make(map[string]struct{}, len(appState.Deployments))
	for _, d := range appState.Deployments {
		keepIDs[d.ID] = struct{}{}
	}
	_ = saveStateLocked()
	mu.Unlock()

	stream := newDepStream()
	depStreamsMu.Lock()
	depStreams[rec.ID] = stream
	pruneOldStreamsLocked(keepIDs)
	depStreamsMu.Unlock()

	go runDeploy(rec.ID, projectID, trigger, strings.TrimSpace(targetCommit), stream)
	return rec, nil
}

func runDeploy(depID, projectID, trigger, targetCommit string, stream *depStream) {
	pl := getProjectLock(projectID)
	pl.Lock()
	defer pl.Unlock()

	var logMu sync.Mutex
	var logBuf strings.Builder

	appendLog := func(s string) {
		clean := strings.ReplaceAll(s, "\r\n", "\n")
		if !strings.HasSuffix(clean, "\n") {
			clean += "\n"
		}
		logMu.Lock()
		logBuf.WriteString(clean)
		fullLog := logBuf.String()
		stream.publish(clean)
		logMu.Unlock()

		mu.Lock()
		for i := range appState.Deployments {
			if appState.Deployments[i].ID == depID {
				appState.Deployments[i].Log = fullLog
				break
			}
		}
		mu.Unlock()
	}

	updateRecord := func(stage, status, commit, finishedAt string, save bool) {
		logMu.Lock()
		fullLog := logBuf.String()
		logMu.Unlock()

		mu.Lock()
		for i := range appState.Deployments {
			if appState.Deployments[i].ID == depID {
				if stage != "" {
					appState.Deployments[i].Stage = stage
				}
				if status != "" {
					appState.Deployments[i].Status = status
				}
				if commit != "" {
					appState.Deployments[i].Commit = commit
				}
				if finishedAt != "" {
					appState.Deployments[i].FinishedAt = finishedAt
				}
				appState.Deployments[i].Log = fullLog
				break
			}
		}
		if finishedAt != "" && status != "" {
			for i := range appState.Projects {
				if appState.Projects[i].ID == projectID {
					if commit != "" {
						appState.Projects[i].LastCommit = commit
					}
					appState.Projects[i].LastStatus = status
					appState.Projects[i].LastDeploy = finishedAt
					break
				}
			}
		}
		if save {
			_ = saveStateLocked()
		}
		mu.Unlock()
	}

	runStep := func(dir, cmd string) error {
		appendLog("$ " + cmd)
		c := exec.Command("/bin/bash", "-lc", cmd)
		if dir != "" {
			c.Dir = dir
		}
		stdout, err := c.StdoutPipe()
		if err != nil {
			return err
		}
		stderr, err := c.StderrPipe()
		if err != nil {
			return err
		}
		if err := c.Start(); err != nil {
			return err
		}

		var wg sync.WaitGroup
		readPipe := func(r io.Reader) {
			defer wg.Done()
			sc := bufio.NewScanner(r)
			sc.Buffer(make([]byte, 64*1024), 1024*1024)
			for sc.Scan() {
				appendLog(sc.Text())
			}
			if err := sc.Err(); err != nil {
				appendLog("WARN: log scanner: " + err.Error())
			}
		}
		wg.Add(2)
		go readPipe(stdout)
		go readPipe(stderr)
		wg.Wait()
		return c.Wait()
	}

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

	if proj == nil {
		appendLog("ERROR: Project not found")
		fin := time.Now().UTC().Format(time.RFC3339)
		updateRecord("failed", "failed", "", fin, true)
		stream.finish("failed")
		return
	}

	status := "building"
	commit := targetCommit
	appendLog(fmt.Sprintf("=== NanoVercel DevOps Deploy [%s] branch=%s trigger=%s ===", proj.Name, proj.Branch, trigger))

	// Stage 1: git
	updateRecord("git", "", "", "", true)
	if _, err := os.Stat(filepath.Join(proj.AppDir, ".git")); os.IsNotExist(err) {
		_ = os.MkdirAll(filepath.Dir(proj.AppDir), 0o755)
		if err := runStep("", fmt.Sprintf("git clone --branch %q %q %q", proj.Branch, proj.RepoURL, proj.AppDir)); err != nil {
			status = "failed"
			appendLog("ERROR: git clone failed: " + err.Error())
		}
	} else {
		if err := runStep(proj.AppDir, fmt.Sprintf("git fetch origin %q && git reset --hard origin/%q", proj.Branch, proj.Branch)); err != nil {
			status = "failed"
			appendLog("ERROR: git pull failed: " + err.Error())
		}
	}

	if status != "failed" && targetCommit != "" {
		if err := runStep(proj.AppDir, fmt.Sprintf("git checkout --force %q", targetCommit)); err != nil {
			status = "failed"
			appendLog("ERROR: rollback checkout failed: " + err.Error())
		}
	}

	if status != "failed" {
		if out, err := exec.Command("git", "-C", proj.AppDir, "rev-parse", "--short", "HEAD").Output(); err == nil {
			commit = strings.TrimSpace(string(out))
		}
	}

	// Stage 2: env
	if status != "failed" {
		updateRecord("env", "", commit, "", true)
		appendLog("=== Syncing environment file (.env) ===")
		if err := writeEnvFile(*proj); err != nil {
			status = "failed"
			appendLog("ERROR: writing .env failed: " + err.Error())
		}
	}

	// Stage 3: build
	if status != "failed" {
		updateRecord("build", "", commit, "", true)
		if strings.TrimSpace(proj.BuildCmd) != "" {
			if err := runStep(proj.AppDir, proj.BuildCmd); err != nil {
				status = "failed"
				appendLog("ERROR: build failed: " + err.Error())
			}
		}
	}

	// Stage 4: systemd
	if status != "failed" {
		updateRecord("systemd", "", commit, "", true)
		if err := writeEnvFile(*proj); err != nil {
			appendLog("WARN: post-build .env sync issue: " + err.Error())
		}
		_ = exec.Command("chown", "-R", "ubuntu:ubuntu", proj.AppDir).Run()
		if err := syncSystemdUnit(*proj); err != nil {
			status = "failed"
			appendLog("ERROR: systemd sync failed: " + err.Error())
		} else if err := runStep("", fmt.Sprintf("systemctl restart %s", proj.ServiceName)); err != nil {
			status = "failed"
			appendLog("ERROR: service restart failed: " + err.Error())
		}
	}

	// Stage 5: proxy
	if status != "failed" {
		updateRecord("proxy", "", commit, "", true)
		mu.RLock()
		projs := append([]Project(nil), appState.Projects...)
		mu.RUnlock()
		if err := syncCaddyfile(projs); err != nil {
			appendLog("WARN: caddy sync issue: " + err.Error())
		}
		appendLog("=== Cleaning build & system caches ===")
		appendLog(cleanupStorage())
		status = "ready"
		appendLog("=== Deploy succeeded! ===")
	}

	fin := time.Now().UTC().Format(time.RFC3339)
	finalStage := "done"
	if status == "failed" {
		finalStage = "failed"
	}
	updateRecord(finalStage, status, commit, fin, true)
	stream.finish(status)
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
