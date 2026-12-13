package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

type depStream struct {
	mu          sync.Mutex
	lines       []string
	replayBytes int
	subs        map[chan string]struct{}
	done        bool
	status      string
}

var (
	depStreamsMu sync.RWMutex
	depStreams   = map[string]*depStream{}

	projectLocksMu sync.Mutex
	projectLocks   = map[string]*sync.Mutex{}

	caddyMu sync.Mutex
)

var (
	startPortFlagPattern = regexp.MustCompile(`(^|\s)(--port|-p)(=|\s+)([0-9]+)(\s|[;&|]|$)`)
	startPortEnvPattern  = regexp.MustCompile(`(^|\s)PORT=([0-9]+)(\s|$)`)
)

func newDepStream() *depStream {
	return &depStream{
		subs: make(map[chan string]struct{}),
	}
}

const maxReplayBytes = 256 << 10

func normalizeLogLines(text string) string {
	return strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
}

func (s *depStream) publish(text string) {
	clean := normalizeLogLines(text)
	clean = strings.TrimRight(clean, "\n")
	parts := strings.Split(clean, "\n")

	s.mu.Lock()
	defer s.mu.Unlock()
	for _, line := range parts {
		line = strings.TrimRight(line, "\r")
		if len(line) >= maxReplayBytes {
			line = line[len(line)-maxReplayBytes+1:]
		}
		s.lines = append(s.lines, line)
		s.replayBytes += len(line) + 1
		for s.replayBytes > maxReplayBytes || len(s.lines) > 4096 {
			s.replayBytes -= len(s.lines[0]) + 1
			s.lines[0] = ""
			s.lines = s.lines[1:]
		}
		for ch := range s.subs {
			select {
			case ch <- line:
			default:
				// Signal a slow subscriber to recover from the persisted log.
				delete(s.subs, ch)
				close(ch)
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

// isStaticStack reports whether a project stack is served directly by Caddy without a runtime process.
func isStaticStack(stack string) bool {
	return stack == "frontend-static" || stack == "static"
}

func projectUsesPort(project Project) bool {
	return project.Port > 0 && (!isStaticStack(project.Stack) || project.MachineID != "")
}

func projectPlacementMachineID(project Project) string {
	if strings.TrimSpace(project.ActiveMachineID) != "" {
		return strings.TrimSpace(project.ActiveMachineID)
	}
	return strings.TrimSpace(project.MachineID)
}

func autoDeployEnabled(p Project) bool {
	return p.AutoDeploy == nil || *p.AutoDeploy
}

func nextAvailableProjectPort(projects []Project, excludeProjectID string) int {
	used := make(map[int]struct{}, len(projects))
	for _, project := range projects {
		if project.ID != excludeProjectID && projectUsesPort(project) {
			used[project.Port] = struct{}{}
		}
	}
	for port := 3002; port <= 65535; port++ {
		if _, exists := used[port]; !exists {
			return port
		}
	}
	return 0
}

// safeJoinSubdir resolves a relative subdirectory under baseDir while rejecting path traversal.
func safeJoinSubdir(baseDir, sub string) (string, error) {
	base := filepath.Clean(strings.TrimSpace(baseDir))
	if base == "" || base == "." {
		return "", fmt.Errorf("base directory is empty")
	}
	rel := strings.TrimSpace(sub)
	if rel == "" || rel == "." {
		return base, nil
	}
	if strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, "\\") {
		return "", fmt.Errorf("directory path %q must be relative", sub)
	}
	normalized := strings.ReplaceAll(rel, "\\", "/")
	for _, seg := range strings.Split(normalized, "/") {
		if seg == ".." {
			return "", fmt.Errorf("directory path %q cannot contain '..'", sub)
		}
	}
	cleanRel := filepath.Clean(filepath.FromSlash(normalized))
	if filepath.IsAbs(cleanRel) || cleanRel == ".." || strings.HasPrefix(cleanRel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("directory path %q escapes base directory", sub)
	}
	joined := filepath.Join(base, cleanRel)
	relCheck, err := filepath.Rel(base, joined)
	if err != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("directory path %q escapes base directory", sub)
	}
	return joined, nil
}

// resolveWorkDir returns the sanitized monorepo working directory inside p.AppDir.
func resolveWorkDir(p Project) (string, error) {
	return safeJoinSubdir(p.AppDir, p.RootDir)
}

const staticPublishRoot = "/var/www/nanovercel"

// resolveServeDir returns the sanitized static publish directory.
// Prefers the published /var/www/nanovercel/<id> directory when present so Caddy
// never hits 403 permissions on 0750 home directories.
func resolveServeDir(p Project) (string, error) {
	pubDir := filepath.Join(staticPublishRoot, p.ID)
	if info, err := os.Stat(pubDir); err == nil && info.IsDir() {
		return pubDir, nil
	}
	workDir, err := resolveWorkDir(p)
	if err != nil {
		return "", err
	}
	pub := strings.TrimSpace(p.PublishDir)
	if pub == "" {
		if p.Stack == "frontend-static" {
			pub = "dist"
		} else {
			pub = "."
		}
	}
	return safeJoinSubdir(workDir, pub)
}

func publishStaticAssets(p Project) (string, error) {
	workDir, err := resolveWorkDir(p)
	if err != nil {
		return "", err
	}
	pub := strings.TrimSpace(p.PublishDir)
	if pub == "" {
		if p.Stack == "frontend-static" {
			pub = "dist"
		} else {
			pub = "."
		}
	}
	srcDir, err := safeJoinSubdir(workDir, pub)
	if err != nil {
		return "", err
	}
	info, statErr := os.Stat(srcDir)
	if statErr != nil || !info.IsDir() {
		return "", fmt.Errorf("static publishDir %q does not exist after build", srcDir)
	}
	destDir := filepath.Join(staticPublishRoot, p.ID)
	tmpDir := destDir + ".tmp"
	_ = os.RemoveAll(tmpDir)
	if err := os.MkdirAll(staticPublishRoot, 0o755); err != nil {
		return "", err
	}
	cmd := fmt.Sprintf("cp -r %q %q && rm -f %q/.env %q/.env.sh && chmod -R a+rX %q && rm -rf %q && mv %q %q",
		srcDir, tmpDir, tmpDir, tmpDir, tmpDir, destDir, tmpDir, destDir)
	if out, err := exec.Command("/bin/bash", "-lc", cmd).CombinedOutput(); err != nil {
		return "", fmt.Errorf("publish static assets: %w (%s)", err, string(out))
	}
	return destDir, nil
}

func findBackendPort(projects []Project, backendID string) (int, bool) {
	id := strings.TrimSpace(backendID)
	if id == "" {
		return 0, false
	}
	for _, p := range projects {
		if p.ID == id && !isStaticStack(p.Stack) && p.Port > 0 {
			return p.Port, true
		}
	}
	return 0, false
}

func projectUpstream(p Project, machines map[string]Machine) (string, bool) {
	machineID := projectPlacementMachineID(p)
	if machineID == "" {
		return fmt.Sprintf("127.0.0.1:%d", p.Port), true
	}
	machine, ok := machines[machineID]
	if !ok || !validMachinePublicIP(machine.PublicIP) || p.Port < 1 {
		return "", false
	}
	return net.JoinHostPort(strings.TrimSpace(machine.PublicIP), fmt.Sprintf("%d", p.Port)), true
}

func writeCaddyLeaf(sb *strings.Builder, indent string, p Project) error {
	return writeCaddyLeafWithMachines(sb, indent, p, nil)
}

func writeCaddyLeafWithMachines(sb *strings.Builder, indent string, p Project, machines map[string]Machine) error {
	if p.MachineID != "" {
		upstream, ok := projectUpstream(p, machines)
		if !ok {
			sb.WriteString(indent + "respond \"Deployment machine is offline\" 503\n")
			return nil
		}
		sb.WriteString(fmt.Sprintf("%sreverse_proxy %s\n", indent, upstream))
		return nil
	}
	if isStaticStack(p.Stack) {
		serveDir, err := resolveServeDir(p)
		if err != nil {
			return err
		}
		sb.WriteString(fmt.Sprintf("%sroot * %q\n", indent, serveDir))
		sb.WriteString(fmt.Sprintf("%stry_files {path} /index.html\n", indent))
		sb.WriteString(fmt.Sprintf("%sfile_server {\n", indent))
		sb.WriteString(fmt.Sprintf("%s\thide .env .env.sh\n", indent))
		sb.WriteString(fmt.Sprintf("%s}\n", indent))
		return nil
	}
	upstream, _ := projectUpstream(p, machines)
	sb.WriteString(fmt.Sprintf("%sreverse_proxy %s\n", indent, upstream))
	return nil
}

func writeCaddyTarget(sb *strings.Builder, indent string, p Project, projects []Project, machines map[string]Machine, includeAPIProxy bool) error {
	if includeAPIProxy {
		if backend, ok := findBackendProject(projects, p.ApiBackendID); ok {
			upstream, available := projectUpstream(backend, machines)
			if !available {
				sb.WriteString(fmt.Sprintf("%srespond \"API backend machine is offline\" 503\n", indent))
				return nil
			}
			sb.WriteString(fmt.Sprintf("%shandle /api/* {\n", indent))
			sb.WriteString(fmt.Sprintf("%s\treverse_proxy %s\n", indent, upstream))
			sb.WriteString(fmt.Sprintf("%s}\n", indent))
			sb.WriteString(fmt.Sprintf("%shandle {\n", indent))
			if err := writeCaddyLeafWithMachines(sb, indent+"\t", p, machines); err != nil {
				return err
			}
			sb.WriteString(fmt.Sprintf("%s}\n", indent))
			return nil
		}
	}
	return writeCaddyLeafWithMachines(sb, indent, p, machines)
}

func findBackendProject(projects []Project, backendID string) (Project, bool) {
	for _, p := range projects {
		if p.ID == strings.TrimSpace(backendID) && !isStaticStack(p.Stack) && p.Port > 0 {
			return p, true
		}
	}
	return Project{}, false
}

func writeEnvFile(p Project) error {
	workDir, err := resolveWorkDir(p)
	if err != nil {
		return err
	}
	mainEnv := filepath.Join(workDir, ".env")
	shellEnv := filepath.Join(workDir, ".env.sh")
	standaloneDir := filepath.Join(workDir, ".next", "standalone")
	standaloneEnv := filepath.Join(standaloneDir, ".env")

	envBytes, shellBytes, err := serializeProjectEnvVars(p.EnvVars)
	if err != nil {
		return err
	}

	if info, err := os.Stat(workDir); os.IsNotExist(err) {
		// Avoid creating workDir before initial git clone.
		return nil
	} else if err != nil {
		return err
	} else if !info.IsDir() {
		return fmt.Errorf("project working directory %q is not a directory", workDir)
	}

	if err := os.WriteFile(mainEnv, envBytes, 0o640); err != nil {
		return err
	}
	_ = exec.Command("chown", "ubuntu:ubuntu", mainEnv).Run()
	if err := os.WriteFile(shellEnv, shellBytes, 0o640); err != nil {
		return err
	}
	_ = exec.Command("chown", "ubuntu:ubuntu", shellEnv).Run()
	if _, err := os.Stat(standaloneDir); err == nil {
		if err := os.WriteFile(standaloneEnv, envBytes, 0o640); err != nil {
			return err
		}
		_ = exec.Command("chown", "ubuntu:ubuntu", standaloneEnv).Run()
	}
	return nil
}

func serializeProjectEnvVars(env map[string]string) ([]byte, []byte, error) {
	values := make(map[string]string, len(env))
	for key, value := range env {
		cleanKey := strings.TrimSpace(key)
		if cleanKey == "" {
			continue
		}
		if !validEnvironmentVariableKey(cleanKey) {
			return nil, nil, fmt.Errorf("invalid environment variable key %q", cleanKey)
		}
		if _, exists := values[cleanKey]; exists {
			return nil, nil, fmt.Errorf("duplicate environment variable key %q", cleanKey)
		}
		values[cleanKey] = value
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	var envFile strings.Builder
	var shellFile strings.Builder
	for _, key := range keys {
		value := values[key]
		if strings.ContainsRune(value, 0) {
			return nil, nil, fmt.Errorf("environment variable %q contains a NUL byte", key)
		}
		envValue := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`).Replace(value)
		envFile.WriteString(key)
		envFile.WriteString("=\"")
		envFile.WriteString(envValue)
		envFile.WriteString("\"\n")

		shellValue := strings.ReplaceAll(value, "'", "'\\''")
		shellFile.WriteString(key)
		shellFile.WriteString("='")
		shellFile.WriteString(shellValue)
		shellFile.WriteString("'\n")
	}
	return []byte(envFile.String()), []byte(shellFile.String()), nil
}

func applyProjectEnvironmentChanges(current, updates map[string]string, deleteKeys []string, merge bool) (map[string]string, error) {
	values := make(map[string]string, len(current)+len(updates))
	seenUpdates := make(map[string]struct{}, len(updates))
	if merge {
		for key, value := range current {
			values[key] = value
		}
	}
	for _, key := range deleteKeys {
		cleanKey := strings.TrimSpace(key)
		if !validEnvironmentVariableKey(cleanKey) {
			return nil, fmt.Errorf("invalid environment variable key %q", key)
		}
		delete(values, cleanKey)
	}
	for key, value := range updates {
		cleanKey := strings.TrimSpace(key)
		if !validEnvironmentVariableKey(cleanKey) {
			return nil, fmt.Errorf("invalid environment variable key %q", key)
		}
		if _, exists := seenUpdates[cleanKey]; exists {
			return nil, fmt.Errorf("duplicate environment variable key %q", cleanKey)
		}
		seenUpdates[cleanKey] = struct{}{}
		if strings.ContainsRune(value, 0) {
			return nil, fmt.Errorf("environment variable %q contains a NUL byte", cleanKey)
		}
		values[cleanKey] = value
	}
	if _, _, err := serializeProjectEnvVars(values); err != nil {
		return nil, err
	}
	return values, nil
}

func validGitBranchName(branch string) bool {
	branch = strings.TrimSpace(branch)
	if branch == "" {
		return false
	}
	return exec.Command("git", "check-ref-format", "--branch", branch).Run() == nil
}

func validGitCommit(commit string) bool {
	if len(commit) < 7 || len(commit) > 40 {
		return false
	}
	for _, char := range commit {
		if !((char >= '0' && char <= '9') || (char >= 'a' && char <= 'f') || (char >= 'A' && char <= 'F')) {
			return false
		}
	}
	return true
}

func syncSystemdUnit(p Project) error {
	unitPath := fmt.Sprintf("/etc/systemd/system/%s.service", p.ServiceName)
	if isStaticStack(p.Stack) {
		// Disable and remove any prior unit if switched from dynamic to static.
		if _, err := os.Stat(unitPath); err == nil {
			_ = exec.Command("systemctl", "disable", "--now", p.ServiceName).Run()
			_ = os.Remove(unitPath)
			_ = exec.Command("systemctl", "daemon-reload").Run()
		}
		return nil
	}

	workDir, err := resolveWorkDir(p)
	if err != nil {
		return err
	}

	unit := renderSystemdUnit(p, workDir)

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

func renderSystemdUnit(p Project, workDir string) string {
	return fmt.Sprintf(`[Unit]
Description=NanoVercel App: %s
After=network.target postgresql.service

[Service]
Type=simple
User=ubuntu
WorkingDirectory=%s
EnvironmentFile=-%s/.env
Environment=PORT=%d
Environment=NODE_ENV=production
ExecStart=/bin/bash -lc 'export PORT=%d NODE_ENV=production; exec %s'
Restart=always
RestartSec=3

[Install]
WantedBy=multi-user.target
`, p.Name, workDir, workDir, p.Port, p.Port, p.StartCmd)
}

func writeCaddySecurityGuards(sb *strings.Builder, indent string, sec SecurityConfig, isTLS bool) {
	if sec.SecurityHeaders {
		sb.WriteString(indent + "import nv_sec_headers\n")
		if isTLS {
			sb.WriteString(indent + "header Strict-Transport-Security \"max-age=31536000; includeSubDomains\"\n")
		}
	}
	if len(sec.BlockedIPs) > 0 {
		sb.WriteString(indent + "@nv_blocked remote_ip " + strings.Join(sec.BlockedIPs, " ") + "\n")
		sb.WriteString(indent + "respond @nv_blocked \"Forbidden\" 403\n")
	}
	if sec.RequireCloudflare {
		sb.WriteString(indent + "@nv_not_cf not remote_ip " + strings.Join(cloudflareCIDRs, " ") + " 127.0.0.1/32 ::1/128\n")
		sb.WriteString(indent + "respond @nv_not_cf \"Cloudflare Edge Required\" 403\n")
	}
}

func syncCaddyfile(projects []Project) error {
	caddyMu.Lock()
	defer caddyMu.Unlock()

	mu.RLock()
	mainDomain := sanitizeDomain(appState.MainDomain)
	mainDomainSSL := appState.MainDomainSSL
	projectHosts := make(map[string]string, len(projects))
	projectTLS := make(map[string]bool, len(projects))
	for _, p := range projects {
		root, ssl := getTenantMainDomainLocked(p.TenantID)
		projectHosts[p.ID], projectTLS[p.ID] = effectiveProjectHost(p, root, ssl)
	}
	sec := appState.Security
	machines := make(map[string]Machine, len(appState.Machines))
	for _, machine := range appState.Machines {
		machines[machine.ID] = machine
	}
	mu.RUnlock()

	var sb strings.Builder
	sb.WriteString("# Managed automatically by NanoVercel DevOps Engine\n")
	if sec.SecurityHeaders {
		sb.WriteString("(nv_sec_headers) {\n")
		sb.WriteString("\theader {\n")
		sb.WriteString("\t\tX-Content-Type-Options \"nosniff\"\n")
		sb.WriteString("\t\tX-Frame-Options \"SAMEORIGIN\"\n")
		sb.WriteString("\t\tReferrer-Policy \"strict-origin-when-cross-origin\"\n")
		sb.WriteString("\t\tPermissions-Policy \"camera=(), microphone=(), geolocation=()\"\n")
		sb.WriteString("\t\tCross-Origin-Opener-Policy \"same-origin\"\n")
		sb.WriteString("\t\tContent-Security-Policy \"frame-ancestors 'self'\"\n")
		sb.WriteString("\t\t-Server\n")
		sb.WriteString("\t}\n")
		sb.WriteString("}\n\n")
	}
	sb.WriteString(":80 {\n")
	writeCaddySecurityGuards(&sb, "\t", sec, false)
	sb.WriteString("\tredir /_deploy /_deploy/ 308\n")
	sb.WriteString("\thandle_path /_deploy/* {\n")
	sb.WriteString("\t\treverse_proxy 127.0.0.1:9090\n")
	sb.WriteString("\t}\n")

	for _, p := range projects {
		sb.WriteString(fmt.Sprintf("\tredir /app/%s /app/%s/ 308\n", p.ID, p.ID))
		sb.WriteString(fmt.Sprintf("\thandle_path /app/%s/* {\n", p.ID))
		if err := writeCaddyTarget(&sb, "\t\t", p, projects, machines, true); err != nil {
			return err
		}
		sb.WriteString("\t}\n")
	}

	seenHTTP := map[string]bool{}
	for _, p := range projects {
		host := projectHosts[p.ID]
		if isValidDomain(host) && !strings.HasSuffix(host, ".trycloudflare.com") && host != mainDomain && !seenHTTP[host] {
			seenHTTP[host] = true
			matcher := "h_" + strings.ReplaceAll(p.ID, "-", "_")
			sb.WriteString(fmt.Sprintf("\t@%s host %s\n", matcher, host))
			sb.WriteString(fmt.Sprintf("\thandle @%s {\n", matcher))
			sb.WriteString(fmt.Sprintf("\t\tredir /app/%s /app/%s/ 308\n", p.ID, p.ID))
			sb.WriteString(fmt.Sprintf("\t\thandle_path /app/%s/* {\n", p.ID))
			if err := writeCaddyTarget(&sb, "\t\t\t", p, projects, machines, true); err != nil {
				return err
			}
			sb.WriteString("\t\t}\n")
			sb.WriteString("\t\thandle {\n")
			if err := writeCaddyTarget(&sb, "\t\t\t", p, projects, machines, true); err != nil {
				return err
			}
			sb.WriteString("\t\t}\n")
			sb.WriteString("\t}\n")
		}
	}

	if isValidDomain(mainDomain) && !strings.HasSuffix(mainDomain, ".trycloudflare.com") {
		sb.WriteString(fmt.Sprintf("\t@nv_main host %s\n", mainDomain))
		sb.WriteString("\thandle @nv_main {\n")
		sb.WriteString("\t\treverse_proxy 127.0.0.1:9090\n")
		sb.WriteString("\t}\n")
	}

	if len(projects) > 0 {
		if backend, ok := findBackendProject(projects, projects[0].ApiBackendID); ok {
			sb.WriteString("\thandle /api/* {\n")
			if upstream, available := projectUpstream(backend, machines); available {
				sb.WriteString(fmt.Sprintf("\t\treverse_proxy %s\n", upstream))
			} else {
				sb.WriteString("\t\trespond \"API backend machine is offline\" 503\n")
			}
			sb.WriteString("\t}\n")
		}
		sb.WriteString("\thandle {\n")
		if err := writeCaddyTarget(&sb, "\t\t", projects[0], projects, machines, false); err != nil {
			return err
		}
		sb.WriteString("\t}\n")
	} else {
		sb.WriteString("\thandle {\n")
		sb.WriteString("\t\treverse_proxy 127.0.0.1:9090\n")
		sb.WriteString("\t}\n")
	}
	sb.WriteString("}\n")

	seenTLS := map[string]bool{}
	if mainDomainSSL && isValidDomain(mainDomain) && !strings.HasSuffix(mainDomain, ".trycloudflare.com") && !strings.HasSuffix(mainDomain, ".sslip.io") {
		seenTLS[mainDomain] = true
		sb.WriteString(fmt.Sprintf("\n%s {\n", mainDomain))
		writeCaddySecurityGuards(&sb, "\t", sec, true)
		sb.WriteString("\tredir /_deploy /_deploy/ 308\n")
		sb.WriteString("\thandle_path /_deploy/* {\n\t\treverse_proxy 127.0.0.1:9090\n\t}\n")
		for _, sub := range projects {
			sb.WriteString(fmt.Sprintf("\tredir /app/%s /app/%s/ 308\n", sub.ID, sub.ID))
			sb.WriteString(fmt.Sprintf("\thandle_path /app/%s/* {\n", sub.ID))
			if err := writeCaddyTarget(&sb, "\t\t", sub, projects, machines, true); err != nil {
				return err
			}
			sb.WriteString("\t}\n")
		}
		sb.WriteString("\thandle {\n")
		sb.WriteString("\t\treverse_proxy 127.0.0.1:9090\n")
		sb.WriteString("\t}\n}\n")
	}

	// Dedicated Caddy Auto-HTTPS (Let's Encrypt) blocks for direct domains and <project>.<mainDomain> subdomains
	for _, p := range projects {
		host, useSSL := projectHosts[p.ID], projectTLS[p.ID]
		if useSSL && isValidDomain(host) && !seenTLS[host] && !strings.HasSuffix(host, ".trycloudflare.com") && !strings.HasSuffix(host, ".sslip.io") {
			seenTLS[host] = true
			sb.WriteString(fmt.Sprintf("\n%s {\n", host))
			writeCaddySecurityGuards(&sb, "\t", sec, true)
			sb.WriteString("\tredir /_deploy /_deploy/ 308\n")
			sb.WriteString("\thandle_path /_deploy/* {\n\t\treverse_proxy 127.0.0.1:9090\n\t}\n")
			sb.WriteString(fmt.Sprintf("\tredir /app/%s /app/%s/ 308\n", p.ID, p.ID))
			sb.WriteString(fmt.Sprintf("\thandle_path /app/%s/* {\n", p.ID))
			if err := writeCaddyTarget(&sb, "\t\t", p, projects, machines, true); err != nil {
				return err
			}
			sb.WriteString("\t}\n")
			sb.WriteString("\thandle {\n")
			if err := writeCaddyTarget(&sb, "\t\t", p, projects, machines, true); err != nil {
				return err
			}
			sb.WriteString("\t}\n}\n")
		}
	}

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
			if workDir, err := resolveWorkDir(p); err == nil && workDir != filepath.Clean(p.AppDir) {
				cmds = append(cmds,
					fmt.Sprintf("rm -rf %q/.next/cache %q/node_modules/.cache", workDir, workDir),
				)
			}
		}
	}
	mu.RUnlock()
	out, _ := exec.Command("/bin/bash", "-lc", strings.Join(cmds, " ; ")+" ; df -h /").CombinedOutput()
	return strings.TrimSpace(string(out))
}

func runPostDeployHealthcheck(p Project, appendLog func(string)) error {
	isStatic := isStaticStack(p.Stack)
	var targetURL string
	if isStatic {
		targetURL = fmt.Sprintf("http://127.0.0.1/app/%s/", p.ID)
	} else {
		healthPath := strings.TrimSpace(p.HealthPath)
		if healthPath == "" {
			healthPath = "/"
		} else if !strings.HasPrefix(healthPath, "/") {
			healthPath = "/" + healthPath
		}
		targetURL = fmt.Sprintf("http://127.0.0.1:%d%s", p.Port, healthPath)
	}

	appendLog(fmt.Sprintf("=== Post-Deploy Healthcheck Gate (%s) ===", targetURL))
	client := &http.Client{Timeout: 8 * time.Second}
	started := time.Now()
	deadline := started.Add(time.Minute)
	responding := false
	delay := 500 * time.Millisecond
	lastErr := "no response"

	for time.Now().Before(deadline) {
		start := time.Now()
		client.Timeout = deadline.Sub(start)
		if client.Timeout <= 0 {
			break
		}
		client.Timeout = min(client.Timeout, 8*time.Second)
		resp, err := client.Get(targetURL)
		latencyMs := time.Since(start).Milliseconds()
		if err == nil {
			code := resp.StatusCode
			_ = resp.Body.Close()
			healthy := code >= 200 && code < 400
			if !isStatic && strings.TrimSpace(p.HealthPath) == "" && code >= 400 && code < 500 {
				healthy = true
			}
			if healthy {
				appendLog(fmt.Sprintf("Healthcheck PASS: HTTP %d (%dms)", code, latencyMs))
				return nil
			}
			lastErr = fmt.Sprintf("HTTP %d", code)
			if !responding {
				responding = true
				delay = 500 * time.Millisecond
				grace := 20 * time.Second
				if code == 502 || code == 503 || code == 504 {
					grace = time.Minute
				}
				deadline = started.Add(min(2*time.Minute, time.Since(started)+grace))
				appendLog(fmt.Sprintf("Service responded with %s. Retrying for up to %s.", lastErr, grace))
			}
		} else {
			lastErr = err.Error()
		}

		if time.Now().After(deadline) {
			break
		}
		time.Sleep(min(delay, time.Until(deadline)))
		delay = min(4*time.Second, delay*2)
	}

	if strings.Contains(strings.ToLower(lastErr), "connection refused") {
		appendLog(fmt.Sprintf(
			"Port diagnostic: the application is not listening on assigned port %d. Ensure its start command honors PORT and does not hardcode a different port.",
			p.Port,
		))
	}
	return fmt.Errorf("healthcheck failed after %.1fs (%s). Check service logs and dependencies", time.Since(started).Seconds(), lastErr)
}

func trimDeploymentHistory(records []DeploymentRecord, limit int) []DeploymentRecord {
	if len(records) <= limit {
		return records
	}
	kept := records[:limit:limit]
	for _, d := range records[limit:] {
		switch d.Status {
		case "running", "queued", "building":
			kept = append(kept, d)
		}
	}
	return kept
}

func startAsyncDeploy(projectID, trigger, targetCommit string) (DeploymentRecord, error) {
	return startAsyncDeployToMachine(projectID, trigger, targetCommit, "")
}

func startAsyncDeployToMachine(projectID, trigger, targetCommit, requestedMachineID string) (DeploymentRecord, error) {
	mu.Lock()
	var project *Project
	projectIndex := -1
	for i, p := range appState.Projects {
		if p.ID == projectID && p.DeletedAt == "" {
			cp := p
			project = &cp
			projectIndex = i
			break
		}
	}
	if project == nil {
		mu.Unlock()
		return DeploymentRecord{}, fmt.Errorf("project not found")
	}

	machineID := strings.TrimSpace(requestedMachineID)
	if machineID == "" {
		machineID = strings.TrimSpace(project.MachineID)
	}
	if machineID != "" {
		foundMachine := false
		for _, machine := range appState.Machines {
			if machine.ID == machineID && machine.TenantID == project.TenantID {
				foundMachine = true
				break
			}
		}
		if !foundMachine {
			mu.Unlock()
			return DeploymentRecord{}, fmt.Errorf("deployment machine not found for this workspace")
		}
	}
	if machineID == "" && (os.Getenv("NANOVERCEL_REMOTE_ONLY") == "true" || containerStack(project.Stack)) {
		mu.Unlock()
		return DeploymentRecord{}, fmt.Errorf("select a connected machine for this deployment")
	}
	// A deploy button, webhook retry, or browser reconnect can submit the same
	// request more than once. Keep one queued job per project so agents never
	// build a stale backlog and the newest request is the one that runs.
	for i := range appState.Deployments {
		existing := &appState.Deployments[i]
		if existing.ProjectID != projectID || existing.MachineID != machineID || existing.MachineAction != "" {
			continue
		}
		switch existing.Status {
		case "queued":
			existing.Status, existing.Stage = "cancelled", "cancelled"
			existing.FinishedAt = time.Now().UTC().Format(time.RFC3339)
			existing.Log += "Deployment superseded by a newer request.\n"
		case "running", "building":
			// An active build is already the latest work; avoid creating a second
			// container unless a webhook supplied a different commit.
			if strings.TrimSpace(targetCommit) == "" || strings.TrimSpace(targetCommit) == existing.Commit {
				copy := *existing
				mu.Unlock()
				return copy, nil
			}
		}
	}
	previousMachineID := projectPlacementMachineID(*project)
	oldDeployments := append([]DeploymentRecord(nil), appState.Deployments...)
	appState.Projects[projectIndex].ActiveMachineID = machineID
	project.ActiveMachineID = machineID

	initialStatus, initialStage := "building", "git"
	if machineID != "" {
		initialStatus, initialStage = "queued", "queued"
	}
	rec := DeploymentRecord{
		ID:                "dep_" + randomHex(6),
		ProjectID:         projectID,
		Status:            initialStatus,
		Stage:             initialStage,
		StartedAt:         time.Now().UTC().Format(time.RFC3339),
		Commit:            strings.TrimSpace(targetCommit),
		Trigger:           trigger,
		MachineID:         machineID,
		PreviousMachineID: previousMachineID,
	}
	if machineID != "" {
		rec.Log = "Deployment queued for machine " + machineID + ". Waiting for the machine agent.\n"
	}

	appState.Deployments = append([]DeploymentRecord{rec}, appState.Deployments...)
	if len(appState.Deployments) > 15 {
		appState.Deployments = trimDeploymentHistory(appState.Deployments, 15)
	}
	keepIDs := make(map[string]struct{}, len(appState.Deployments))
	for _, d := range appState.Deployments {
		keepIDs[d.ID] = struct{}{}
	}
	if err := saveStateLocked(); err != nil {
		appState.Deployments = oldDeployments
		appState.Projects[projectIndex].ActiveMachineID = previousMachineID
		mu.Unlock()
		return DeploymentRecord{}, fmt.Errorf("could not save deployment: %w", err)
	}
	mu.Unlock()

	stream := newDepStream()
	depStreamsMu.Lock()
	depStreams[rec.ID] = stream
	pruneOldStreamsLocked(keepIDs)
	depStreamsMu.Unlock()

	if machineID == "" {
		go runDeploy(rec.ID, projectID, trigger, strings.TrimSpace(targetCommit), stream)
	} else {
		stream.publish("Deployment queued for machine " + machineID + ". Waiting for the machine agent.")
	}
	go autoProvisionProjectDNS(projectID)
	return rec, nil
}

func normalizeFrameworkStartPort(script string, port int) (string, bool) {
	lowerScript := strings.ToLower(script)
	supported := false
	for _, marker := range []string{"next start", "next dev", "vite", "astro ", "nuxt ", "react-scripts start", "remix-serve"} {
		if strings.Contains(lowerScript, marker) {
			supported = true
			break
		}
	}

	portValue := fmt.Sprint(port)
	normalized := startPortEnvPattern.ReplaceAllString(script, "${1}PORT="+portValue+"${3}")
	if supported {
		normalized = startPortFlagPattern.ReplaceAllString(normalized, "${1}${2}${3}"+portValue+"${5}")
	}
	return normalized, supported
}

func adaptNodePackageStartPort(proj Project, workDir string, appendLog func(string)) {
	startCommand := strings.TrimSpace(proj.StartCmd)
	isPackageStart := false
	for _, command := range []string{"npm run start", "npm start", "pnpm start", "yarn start", "bun run start"} {
		if startCommand == command || strings.HasPrefix(startCommand, command+" ") {
			isPackageStart = true
			break
		}
	}
	if !isPackageStart {
		return
	}

	packagePath := filepath.Join(workDir, "package.json")
	rawPackage, err := os.ReadFile(packagePath)
	if err != nil {
		return
	}
	var manifest map[string]json.RawMessage
	if err := json.Unmarshal(rawPackage, &manifest); err != nil {
		appendLog("WARN: could not inspect package.json to adapt the application port")
		return
	}
	var scripts map[string]json.RawMessage
	if err := json.Unmarshal(manifest["scripts"], &scripts); err != nil {
		return
	}
	var startScript string
	if err := json.Unmarshal(scripts["start"], &startScript); err != nil || strings.TrimSpace(startScript) == "" {
		return
	}

	normalized, supported := normalizeFrameworkStartPort(startScript, proj.Port)
	if !supported && startPortFlagPattern.MatchString(startScript) {
		appendLog(fmt.Sprintf(
			"WARN: package start script specifies a fixed port; NanoVercel assigned port %d. Configure the app to honor PORT or use a supported framework start command.",
			proj.Port,
		))
	}
	if normalized == startScript {
		return
	}
	scripts["start"], err = json.Marshal(normalized)
	if err != nil {
		appendLog("WARN: could not encode the adjusted package start script")
		return
	}
	manifest["scripts"], err = json.Marshal(scripts)
	if err != nil {
		appendLog("WARN: could not encode package scripts")
		return
	}
	updatedPackage, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		appendLog("WARN: could not encode package.json with the assigned port")
		return
	}
	if err := os.WriteFile(packagePath, updatedPackage, 0o644); err != nil {
		appendLog("WARN: could not write the adjusted package start script")
		return
	}
	appendLog(fmt.Sprintf("Adjusted package start script to assigned port %d", proj.Port))
}

func runDeploy(depID, projectID, trigger, targetCommit string, stream *depStream) {
	pl := getProjectLock(projectID)
	pl.Lock()
	defer pl.Unlock()

	var logMu sync.Mutex
	var logBuf strings.Builder
	lastStage := "git"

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

	var detection *runtimeDetection
	updateRecord := func(stage, status, commit, finishedAt string, save bool) {
		logMu.Lock()
		fullLog := logBuf.String()
		logMu.Unlock()

		mu.Lock()
		syncDNS := false
		var previousMachineID string
		var targetMachineID string
		for i := range appState.Deployments {
			if appState.Deployments[i].ID == depID {
				previousMachineID = appState.Deployments[i].PreviousMachineID
				targetMachineID = appState.Deployments[i].MachineID
				if stage != "" {
					appState.Deployments[i].Stage = stage
					if stage != "failed" && stage != "done" {
						lastStage = stage
					}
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
					if status == "failed" && projectPlacementMachineID(appState.Projects[i]) == targetMachineID {
						appState.Projects[i].ActiveMachineID = previousMachineID
						syncDNS = true
					}
					appState.Projects[i].LastStatus = status
					if status == "ready" {
						detection.commit(&appState.Projects[i])
					}
					appState.Projects[i].LastDeploy = finishedAt
					break
				}
			}
		}
		if save {
			_ = saveStateLocked()
		}
		mu.Unlock()
		if syncDNS {
			go autoProvisionProjectDNS(projectID)
		}
	}

	runCommand := func(dir, display string, c *exec.Cmd) error {
		appendLog("$ " + display)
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
	runStep := func(dir, cmd string) error {
		return runCommand(dir, cmd, exec.Command("/bin/bash", "-lc", cmd))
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
	if !validGitBranchName(proj.Branch) {
		status = "failed"
		appendLog("ERROR: invalid deployment branch")
	} else if _, err := os.Stat(filepath.Join(proj.AppDir, ".git")); os.IsNotExist(err) {
		_ = os.MkdirAll(filepath.Dir(proj.AppDir), 0o755)
		clone := exec.Command("git", "clone", "--branch", proj.Branch, "--", proj.RepoURL, proj.AppDir)
		authorizeGit(clone, *proj)
		if err := runCommand("", fmt.Sprintf("git clone --branch %q <repository> %q", proj.Branch, proj.AppDir), clone); err != nil {
			status = "failed"
			appendLog("ERROR: git clone failed: " + err.Error())
		}
	} else {
		remoteURL, remoteErr := exec.Command("git", "-C", proj.AppDir, "remote", "get-url", "origin").Output()
		if remoteErr != nil {
			addRemote := exec.Command("git", "-C", proj.AppDir, "remote", "add", "origin", proj.RepoURL)
			if err := runCommand("", "git remote add origin <repository>", addRemote); err != nil {
				status = "failed"
				appendLog("ERROR: git remote setup failed: " + err.Error())
			}
		} else if strings.TrimSpace(string(remoteURL)) != proj.RepoURL {
			setRemote := exec.Command("git", "-C", proj.AppDir, "remote", "set-url", "origin", proj.RepoURL)
			if err := runCommand("", "git remote set-url origin <repository>", setRemote); err != nil {
				status = "failed"
				appendLog("ERROR: git remote update failed: " + err.Error())
			}
		}
		if status != "failed" {
			fetch := exec.Command("git", "-C", proj.AppDir, "fetch", "origin", proj.Branch)
			authorizeGit(fetch, *proj)
			if err := runCommand("", fmt.Sprintf("git fetch origin %q", proj.Branch), fetch); err != nil {
				status = "failed"
				appendLog("ERROR: git pull failed: " + err.Error())
			} else {
				checkout := exec.Command("git", "-C", proj.AppDir, "checkout", "--force", "-B", proj.Branch, "origin/"+proj.Branch)
				if err := runCommand("", fmt.Sprintf("git checkout --force -B %q origin/%q", proj.Branch, proj.Branch), checkout); err != nil {
					status = "failed"
					appendLog("ERROR: git checkout failed: " + err.Error())
				}
			}
		}
	}

	if status != "failed" && targetCommit != "" {
		if !validGitCommit(targetCommit) {
			status = "failed"
			appendLog("ERROR: invalid target commit")
		} else if err := runCommand("", "git checkout --force --detach <commit>", exec.Command("git", "-C", proj.AppDir, "checkout", "--force", "--detach", targetCommit)); err != nil {
			status = "failed"
			appendLog("ERROR: rollback checkout failed: " + err.Error())
		}
	}

	if status != "failed" {
		if out, err := exec.Command("git", "-C", proj.AppDir, "rev-parse", "--short", "HEAD").Output(); err == nil {
			commit = strings.TrimSpace(string(out))
		}
	}

	if status != "failed" {
		before := projectSignature(*proj)
		if err := inspectCheckout(proj, appendLog); err != nil {
			status = "failed"
			appendLog("ERROR: " + err.Error())
		} else if automaticBuild(*proj) {
			detection = &runtimeDetection{before, appChoice{Root: proj.RootDir, Stack: proj.Stack, Build: proj.BuildCmd, Start: proj.StartCmd, Publish: proj.PublishDir}}
		}
	}
	var workDir string
	if status != "failed" {
		var err error
		workDir, err = resolveWorkDir(*proj)
		if err != nil {
			status = "failed"
			appendLog("ERROR: invalid rootDir: " + err.Error())
		} else if info, statErr := os.Stat(workDir); statErr != nil || !info.IsDir() {
			status = "failed"
			appendLog(fmt.Sprintf("ERROR: working directory %q does not exist in repository", workDir))
		} else {
			if !isStaticStack(proj.Stack) {
				adaptNodePackageStartPort(*proj, workDir, appendLog)
			}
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
			buildCmd := normalizeDefaultNpmBuildCommand(proj.BuildCmd)
			if err := runStep(workDir, buildCmd); err != nil {
				status = "failed"
				appendLog("ERROR: build failed: " + err.Error())
			}
		}
	}

	// Stage 4: systemd
	mu.Lock()
	for i := range appState.Deployments {
		d := &appState.Deployments[i]
		if d.ID == depID {
			if d.CancelRequested {
				d.CancelRequested = false
				mu.Unlock()
				appendLog("Deployment cancelled before launch.")
				updateRecord("cancelled", "cancelled", commit, time.Now().UTC().Format(time.RFC3339), true)
				stream.finish("cancelled")
				return
			}
			d.Stage = "systemd"
			break
		}
	}
	mu.Unlock()
	if status != "failed" {
		updateRecord("systemd", "", commit, "", true)
		if err := writeEnvFile(*proj); err != nil {
			appendLog("WARN: post-build .env sync issue: " + err.Error())
		}
		_ = exec.Command("chown", "-R", "ubuntu:ubuntu", proj.AppDir).Run()
		if isStaticStack(proj.Stack) {
			appendLog("Static SPA mode â€” zero-RAM Caddy file_server (no systemd process)")
			if err := syncSystemdUnit(*proj); err != nil {
				appendLog("WARN: systemd cleanup issue: " + err.Error())
			}
			destDir, err := publishStaticAssets(*proj)
			if err != nil {
				status = "failed"
				appendLog("ERROR: " + err.Error())
			} else {
				appendLog("Published static assets to " + destDir)
			}
		} else if err := syncSystemdUnit(*proj); err != nil {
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
		for i := range projs {
			if projs[i].ID == proj.ID {
				projs[i] = *proj
			}
		}
		if err := syncCaddyfile(projs); err != nil {
			status = "failed"
			appendLog("ERROR: caddy sync failed: " + err.Error())
		} else if err := runPostDeployHealthcheck(*proj, appendLog); err != nil {
			status = "failed"
			appendLog("ERROR: " + err.Error())
		}
		appendLog("=== Cleaning build & system caches ===")
		appendLog(cleanupStorage())
		if status != "failed" {
			status = "ready"
			appendLog("=== Deploy succeeded! ===")
		}
	}

	fin := time.Now().UTC().Format(time.RFC3339)
	finalStage := "done"
	if status == "failed" {
		finalStage = lastStage
	}
	updateRecord(finalStage, status, commit, fin, true)
	invalidateHostCaches()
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
	_ = os.RemoveAll(filepath.Join(staticPublishRoot, removed.ID))
	if autoSubdomainEnabled(*removed) {
		go autoDeleteProjectDNS(removed.dnsLabel())
	}
	_ = syncCaddyfile(remaining)
	return nil
}

// queueProjectRemovalLocked creates one idempotent cleanup job for a trashed
// project. The caller must hold mu. The machine agent removes containers
// and project files before the control plane purges metadata.
func queueProjectRemovalLocked(projectID, machineID string) bool {
	if strings.TrimSpace(machineID) == "" || machineID == "__host__" {
		return false
	}
	for _, dep := range appState.Deployments {
		if dep.ProjectID == projectID && dep.MachineID == machineID && dep.MachineAction == "remove" && dep.Status != "failed" && dep.Status != "ready" && dep.Status != "cancelled" {
			return true
		}
	}
	now := time.Now().UTC().Format(time.RFC3339)
	appState.Deployments = append([]DeploymentRecord{{
		ID: "dep_" + randomHex(6), ProjectID: projectID, Status: "queued", Stage: "queued",
		StartedAt: now, Trigger: "project-purge", MachineID: machineID, MachineAction: "remove",
		Log: "Permanent deletion requested. Waiting for machine cleanup.\n",
	}}, appState.Deployments...)
	return true
}

// Preserve subscribers on lease recovery and replay persisted output after restarts.
func ensureRemovalStream(dep DeploymentRecord) {
	depStreamsMu.Lock()
	defer depStreamsMu.Unlock()
	if depStreams[dep.ID] != nil {
		return
	}
	stream := newDepStream()
	stream.publish(dep.Log)
	depStreams[dep.ID] = stream
	pruneOldStreamsLocked(nil)
}
