package main

import (
	"bufio"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	historyMu sync.RWMutex
	history   []MetricSample
)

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

	m.PostgresUp = isSystemdActive("postgresql")
	m.CaddyUp = isSystemdActive("caddy")
	return m
}

func isSystemdActive(service string) bool {
	out, err := exec.Command("systemctl", "is-active", service).Output()
	return err == nil && strings.TrimSpace(string(out)) == "active"
}

func checkServiceHealth(p Project) (string, int, int64) {
	client := &http.Client{Timeout: 3 * time.Second}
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
		state = "inactive"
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
				if !p.AutoHeal || p.LastStatus != "ready" || isStaticStack(p.Stack) {
					continue
				}
				st, code, _ := checkServiceHealth(p)
				if st != "active" || code == 0 || code >= 500 {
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
