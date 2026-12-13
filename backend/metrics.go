package main

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

type projectHealthSnapshot struct {
	state     string
	httpCode  int
	latencyMs int64
	updatedAt time.Time
}

var (
	historyMu sync.RWMutex
	history   []MetricSample

	statsCacheMu     sync.Mutex
	cachedDisk       []DiskEntry
	cachedDiskAt     time.Time
	cachedPostgres   map[string]any
	cachedPostgresAt time.Time
	cachedTunnel     TunnelStatus
	cachedTunnelAt   time.Time
	cachedSvc        = map[string]struct {
		active bool
		at     time.Time
	}{}
	cachedHealth = map[string]projectHealthSnapshot{}
)

func invalidateHostCaches() {
	statsCacheMu.Lock()
	defer statsCacheMu.Unlock()
	cachedDiskAt = time.Time{}
	cachedPostgresAt = time.Time{}
	cachedTunnelAt = time.Time{}
	cachedSvc = map[string]struct {
		active bool
		at     time.Time
	}{}
	cachedHealth = map[string]projectHealthSnapshot{}
}

var cpuSample struct {
	sync.Mutex
	total, idle uint64
	last        *float64
}

func sampleCPU(total, idle uint64) *float64 {
	cpuSample.Lock()
	defer cpuSample.Unlock()
	if total <= cpuSample.total {
		return cpuSample.last
	}
	if cpuSample.total > 0 && idle >= cpuSample.idle {
		pct := max(0.0, 100*(1-float64(idle-cpuSample.idle)/float64(total-cpuSample.total)))
		cpuSample.last = &pct
	}
	cpuSample.total, cpuSample.idle = total, idle
	return cpuSample.last
}

func getSystemMetrics() SystemMetrics {
	host, _ := os.Hostname()
	m := SystemMetrics{
		Hostname:  host,
		Timestamp: time.Now().UTC().Format(time.RFC3339),
	}

	if data, err := os.ReadFile("/proc/uptime"); err == nil {
		fields := strings.Fields(string(data))
		if len(fields) > 0 {
			secs, _ := strconv.ParseFloat(fields[0], 64)
			d := time.Duration(secs) * time.Second
			m.Uptime = fmt.Sprintf("%dd %dh %dm", int(d.Hours())/24, int(d.Hours())%24, int(d.Minutes())%60)
		}
	}

	if data, err := os.ReadFile("/proc/loadavg"); err == nil {
		fields := strings.Fields(string(data))
		if len(fields) >= 3 {
			m.LoadAvg = strings.Join(fields[:3], " ")
			m.Load1m, _ = strconv.ParseFloat(fields[0], 64)
		}
	}

	if f, err := os.Open("/proc/meminfo"); err == nil {
		defer f.Close()
		vals := map[string]int64{}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			parts := strings.Fields(sc.Text())
			if len(parts) >= 2 {
				k := strings.TrimSuffix(parts[0], ":")
				v, _ := strconv.ParseInt(parts[1], 10, 64)
				vals[k] = v / 1024
			}
		}
		m.MemTotalMB = vals["MemTotal"]
		avail := vals["MemAvailable"]
		if avail == 0 {
			avail = vals["MemFree"]
		}
		m.MemUsedMB = m.MemTotalMB - avail
		if m.MemTotalMB > 0 {
			m.MemPercent = float64(m.MemUsedMB) * 100 / float64(m.MemTotalMB)
		}
		m.SwapTotalMB = vals["SwapTotal"]
		m.SwapUsedMB = vals["SwapTotal"] - vals["SwapFree"]
	}

	if out, err := exec.Command("df", "-h", "/").Output(); err == nil {
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		if len(lines) >= 2 {
			fields := strings.Fields(lines[1])
			if len(fields) >= 5 {
				m.DiskTotal = fields[1]
				m.DiskUsed = fields[2]
				m.DiskAvail = fields[3]
				m.DiskPercent = fields[4]
				m.DiskPctNum, _ = strconv.ParseFloat(strings.TrimSuffix(fields[4], "%"), 64)
			}
		}
	}

	platformMetrics(&m)
	m.PostgresUp = isSystemdActiveCached("postgresql", 12*time.Second)
	m.CaddyUp = isSystemdActiveCached("caddy", 12*time.Second)
	return m
}

func isSystemdActive(service string) bool {
	out, err := exec.Command("systemctl", "is-active", service).Output()
	return err == nil && strings.TrimSpace(string(out)) == "active"
}

func isSystemdActiveCached(service string, ttl time.Duration) bool {
	statsCacheMu.Lock()
	entry, ok := cachedSvc[service]
	if ok && time.Since(entry.at) < ttl {
		statsCacheMu.Unlock()
		return entry.active
	}
	statsCacheMu.Unlock()

	active := isSystemdActive(service)
	statsCacheMu.Lock()
	cachedSvc[service] = struct {
		active bool
		at     time.Time
	}{active: active, at: time.Now()}
	statsCacheMu.Unlock()
	return active
}

func checkServiceHealthCached(p Project) (string, int, int64) {
	key := strings.Join([]string{p.TenantID, p.ID, projectPlacementMachineID(p), strconv.Itoa(p.Port), p.Host, p.HealthPath}, "\x00")
	statsCacheMu.Lock()
	snap, ok := cachedHealth[key]
	if ok && time.Since(snap.updatedAt) < 10*time.Second {
		statsCacheMu.Unlock()
		return snap.state, snap.httpCode, snap.latencyMs
	}
	statsCacheMu.Unlock()

	st, code, lat := checkServiceHealth(p)
	statsCacheMu.Lock()
	cachedHealth[key] = projectHealthSnapshot{state: st, httpCode: code, latencyMs: lat, updatedAt: time.Now()}
	statsCacheMu.Unlock()
	return st, code, lat
}

func checkAllProjectsHealth(projects []Project) []projectHealthSnapshot {
	results := make([]projectHealthSnapshot, len(projects))
	var wg sync.WaitGroup
	for i, p := range projects {
		wg.Add(1)
		go func(idx int, proj Project) {
			defer wg.Done()
			st, code, lat := checkServiceHealthCached(proj)
			results[idx] = projectHealthSnapshot{state: st, httpCode: code, latencyMs: lat}
		}(i, p)
	}
	wg.Wait()
	return results
}

// Only operators can opt a machine into private routing. Never use private
// addresses supplied by a remote agent or fall back to public on bad config.
func machineHealthIP(id, publicIP string) (string, bool) {
	for entry := range strings.SplitSeq(os.Getenv("NANOVERCEL_HEALTH_IPS"), ",") {
		key, value, _ := strings.Cut(entry, "=")
		if strings.TrimSpace(key) == id {
			ip := net.ParseIP(strings.TrimSpace(value))
			if ip == nil || !ip.IsPrivate() {
				return "", true
			}
			return ip.String(), true
		}
	}
	if !validMachinePublicIP(publicIP) {
		return "", false
	}
	return strings.TrimSpace(publicIP), false
}

type projectCheck struct {
	Port     int    `json:"port"`
	Path     string `json:"path"`
	Code     int    `json:"code,omitempty"`
	Latency  int64  `json:"latencyMs,omitempty"`
	received time.Time
}

func projectCheckPath(p Project) string {
	return "/" + strings.TrimLeft(strings.TrimSpace(p.HealthPath), "/")
}

func (c projectCheck) matches(p Project) bool {
	return c.Port == p.Port && c.Path == projectCheckPath(p) && (c.Code == 0 || c.Code >= 200 && c.Code <= 599) && c.Latency >= 0 && c.Latency <= 60000
}

func remoteStatus(service string, code int) string {
	switch {
	case service == "dead" || service == "inactive" || service == "stopped":
		return "inactive"
	case service == "failed":
		return "failed"
	case code >= 200 && code < 400:
		return "active"
	case code >= 400:
		return "degraded"
	default:
		return "unreachable"
	}
}

// Keep the configured domain for TLS verification and Host routing, but dial
// only the assigned machine. Do not follow redirects to arbitrary destinations.
func probeMachine(ip, host string, p Project) (int, int64) {
	port := strconv.Itoa(p.Port)
	target := "http://" + net.JoinHostPort(ip, port)
	if isValidDomain(host) && !strings.HasSuffix(host, ".sslip.io") {
		port = "443"
		target = "https://" + host
	}
	tr := &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(ip, port))
	}}
	client := http.Client{Timeout: 3 * time.Second, Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	start := time.Now()
	resp, err := client.Get(target + projectCheckPath(p))
	if err != nil {
		return 0, time.Since(start).Milliseconds()
	}
	defer resp.Body.Close()
	return resp.StatusCode, time.Since(start).Milliseconds()
}

func remoteProjectHealth(p Project, m Machine, host string, now time.Time) (string, int, int64) {
	service := ""
	if updated, err := time.Parse(time.RFC3339, m.ServicesUpdated); err == nil && now.Sub(updated) <= 90*time.Second {
		service = m.ServiceStatuses["nv-"+p.ID+".service"]
	}
	if state := remoteStatus(service, 0); state != "unreachable" {
		return state, 0, 0
	}
	local, ok := m.ProjectChecks[p.ID]
	fresh := ok && local.matches(p) && now.Sub(local.received) <= 90*time.Second
	ip, _ := machineHealthIP(m.ID, m.PublicIP)
	if ip != "" && p.Port > 0 && (isValidDomain(host) || !fresh) {
		code, latency := probeMachine(ip, host, p)
		if code != 0 {
			return remoteStatus(service, code), code, latency
		}
	}
	if fresh {
		state := remoteStatus(service, local.Code)
		// Loopback success does not establish that the configured domain works.
		if state == "active" && isValidDomain(host) {
			state = "local-only"
		}
		return state, local.Code, local.Latency
	}
	if !isMachineOnline(m, now) {
		return "machine-offline", 0, 0
	}
	return "unreachable", 0, 0
}

func checkServiceHealth(p Project) (string, int, int64) {
	client := &http.Client{Timeout: 3 * time.Second}
	if machineID := projectPlacementMachineID(p); machineID != "" {
		mu.RLock()
		for _, m := range appState.Machines {
			if m.ID == machineID && m.TenantID == p.TenantID {
				domain, ssl := getTenantMainDomainLocked(p.TenantID)
				host, _ := effectiveProjectHost(p, domain, ssl)
				mu.RUnlock()
				return remoteProjectHealth(p, m, host, time.Now())
			}
		}
		mu.RUnlock()
		return "machine-offline", 0, 0
	}
	if isStaticStack(p.Stack) {
		serveDir, err := resolveServeDir(p)
		if err != nil {
			return "invalid-dir", 0, 0
		}
		if info, err := os.Stat(serveDir); err != nil || !info.IsDir() {
			return "missing", 0, 0
		}
		httpCode := 0
		var latencyMs int64
		start := time.Now()
		resp, err := client.Get(fmt.Sprintf("http://127.0.0.1/app/%s/", p.ID))
		if err == nil {
			latencyMs = time.Since(start).Milliseconds()
			httpCode = resp.StatusCode
			_ = resp.Body.Close()
		}
		return "static", httpCode, latencyMs
	}

	statusOut, err := exec.Command("systemctl", "is-active", p.ServiceName).Output()
	state := strings.TrimSpace(string(statusOut))
	if err != nil && state == "" {
		state = "unknown"
	}
	httpCode := 0
	var latencyMs int64
	healthPath := strings.TrimSpace(p.HealthPath)
	if healthPath == "" {
		healthPath = "/"
	} else if !strings.HasPrefix(healthPath, "/") {
		healthPath = "/" + healthPath
	}
	start := time.Now()
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d%s", p.Port, healthPath))
	if err == nil {
		latencyMs = time.Since(start).Milliseconds()
		httpCode = resp.StatusCode
		_ = resp.Body.Close()
	}
	if state == "active" || state == "unknown" {
		state = remoteStatus(state, httpCode)
	}
	return state, httpCode, latencyMs
}

func recordSample(m SystemMetrics) {
	historyMu.Lock()
	defer historyMu.Unlock()
	history = append(history, MetricSample{
		Time:       time.Now().UTC().Format("15:04:05"),
		MemPercent: m.MemPercent,
		Load1m:     m.Load1m,
	})
	if len(history) > 60 {
		history = history[len(history)-60:]
	}
}

func getHistory() []MetricSample {
	historyMu.RLock()
	defer historyMu.RUnlock()
	return append([]MetricSample(nil), history...)
}

func getCachedDiskBreakdown() []DiskEntry {
	statsCacheMu.Lock()
	if len(cachedDisk) > 0 && time.Since(cachedDiskAt) < 60*time.Second {
		out := append([]DiskEntry(nil), cachedDisk...)
		statsCacheMu.Unlock()
		return out
	}
	statsCacheMu.Unlock()

	fresh := getDiskBreakdown()
	statsCacheMu.Lock()
	cachedDisk = append([]DiskEntry(nil), fresh...)
	cachedDiskAt = time.Now()
	statsCacheMu.Unlock()
	return fresh
}

func getCachedPostgresOverview() map[string]any {
	statsCacheMu.Lock()
	if cachedPostgres != nil && time.Since(cachedPostgresAt) < 60*time.Second {
		out := cachedPostgres
		statsCacheMu.Unlock()
		return out
	}
	statsCacheMu.Unlock()

	fresh := getPostgresOverview()
	statsCacheMu.Lock()
	cachedPostgres = fresh
	cachedPostgresAt = time.Now()
	statsCacheMu.Unlock()
	return fresh
}

func getCachedTunnelStatus() TunnelStatus {
	statsCacheMu.Lock()
	if time.Since(cachedTunnelAt) < 30*time.Second {
		out := cachedTunnel
		statsCacheMu.Unlock()
		return out
	}
	statsCacheMu.Unlock()

	fresh := getTunnelStatus()
	statsCacheMu.Lock()
	cachedTunnel = fresh
	cachedTunnelAt = time.Now()
	statsCacheMu.Unlock()
	return fresh
}

func getDiskBreakdown() []DiskEntry {
	cmd := `du -sh /home/ubuntu/apps/* /var/lib/postgresql /var/lib/nanovercel/backups /var/log/journal 2>/dev/null | sort -hr | head -n 10`
	out, _ := exec.Command("/bin/bash", "-lc", cmd).Output()
	var entries []DiskEntry
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 {
			entries = append(entries, DiskEntry{Size: fields[0], Path: fields[1]})
		}
	}
	return entries
}

// startWatchdog samples telemetry every 15s, auto-heals crashed services with AutoHeal=true,
// and runs scheduled storage cleanup once per day.
func startWatchdog() {
	go func() {
		lastCleanup := time.Now()
		for {
			m := getSystemMetrics()
			recordSample(m)

			mu.RLock()
			projs := append([]Project(nil), appState.Projects...)
			mu.RUnlock()

			for _, p := range projs {
				if projectPlacementMachineID(p) != "" || !p.AutoHeal || p.LastStatus != "ready" || isStaticStack(p.Stack) {
					continue
				}
				st, code, _ := checkServiceHealth(p)
				if (st != "active" && st != "degraded") || code == 0 || code >= 500 {
					_ = exec.Command("systemctl", "restart", p.ServiceName).Run()
					mu.Lock()
					appState.Incidents = append([]IncidentRecord{{
						Timestamp: time.Now().UTC().Format(time.RFC3339),
						ProjectID: p.ID,
						Message:   fmt.Sprintf("Unhealthy check (systemd=%s, http=%d)", st, code),
						Action:    "Auto-restarted service",
					}}, appState.Incidents...)
					if len(appState.Incidents) > 25 {
						appState.Incidents = appState.Incidents[:25]
					}
					_ = saveStateLocked()
					mu.Unlock()
				}
			}

			if time.Since(lastCleanup) > 24*time.Hour {
				_ = cleanupStorage()
				lastCleanup = time.Now()
			}

			time.Sleep(15 * time.Second)
		}
	}()
}
