package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var cfTokenFile = envOr("NANOVERCEL_CF_TOKEN_FILE", "/var/lib/nanovercel/cf_api_token")

var cloudflareCIDRs = []string{
	"173.245.48.0/20", "103.21.244.0/22", "103.22.200.0/22", "103.31.4.0/22",
	"141.101.64.0/18", "108.162.192.0/18", "190.93.240.0/20", "188.114.96.0/20",
	"197.234.240.0/22", "198.41.128.0/17", "162.158.0.0/15", "104.16.0.0/13",
	"104.24.0.0/14", "172.64.0.0/13", "131.0.72.0/22",
	"2400:cb00::/32", "2606:4700::/32", "2803:f800::/32", "2405:b500::/32",
	"2405:8100::/32", "2a06:98c0::/29", "2c0f:f248::/32",
}

type SecurityEvent struct {
	Time   string `json:"time"`
	IP     string `json:"ip"`
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

type ipBucket struct {
	tokens   float64
	lastSeen time.Time
}

type loginTracker struct {
	failures    int
	lockedUntil time.Time
	lastAttempt time.Time
}

var secEngine = struct {
	mu           sync.Mutex
	buckets      map[string]*ipBucket
	loginFails   map[string]*loginTracker
	events       []SecurityEvent
	totalAllowed uint64
	totalBlocked uint64
	lastCleanup  time.Time
}{
	buckets:     make(map[string]*ipBucket),
	loginFails:  make(map[string]*loginTracker),
	events:      make([]SecurityEvent, 0, 40),
	lastCleanup: time.Now(),
}

func defaultSecurityConfig() SecurityConfig {
	return SecurityConfig{
		RateLimitEnabled: true,
		RequestsPerMin:   120,
		BurstSize:        30,
		LoginMaxAttempts: 8,
		LoginLockoutSec:  300,
		SecurityHeaders:  true,
		TrustCloudflare:  true,
		BlockedIPs:       []string{},
		CFSecurityLevel:  "medium",
	}
}

func normalizeSecurityConfig(cfg *SecurityConfig) {
	if cfg.RequestsPerMin <= 0 {
		cfg.RequestsPerMin = 120
	}
	if cfg.RequestsPerMin > 10000 {
		cfg.RequestsPerMin = 10000
	}
	if cfg.BurstSize <= 0 {
		cfg.BurstSize = 30
	}
	if cfg.BurstSize > 2000 {
		cfg.BurstSize = 2000
	}
	if cfg.LoginMaxAttempts <= 0 {
		cfg.LoginMaxAttempts = 8
	}
	if cfg.LoginLockoutSec <= 0 {
		cfg.LoginLockoutSec = 300
	}
	if cfg.CFSecurityLevel == "" {
		cfg.CFSecurityLevel = "medium"
	}
	if cfg.BlockedIPs == nil {
		cfg.BlockedIPs = []string{}
	}
	clean := make([]string, 0, len(cfg.BlockedIPs))
	seen := map[string]bool{}
	for _, raw := range cfg.BlockedIPs {
		s := strings.TrimSpace(raw)
		if s == "" || seen[s] {
			continue
		}
		if net.ParseIP(s) != nil {
			clean = append(clean, s)
			seen[s] = true
			continue
		}
		if _, _, err := net.ParseCIDR(s); err == nil {
			clean = append(clean, s)
			seen[s] = true
		}
	}
	cfg.BlockedIPs = clean
	if _, err := os.Stat(cfTokenFile); err == nil {
		cfg.CFAPITokenSet = true
	}
}

func extractClientIP(r *http.Request, trustCF bool) string {
	if trustCF {
		if cf := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); cf != "" {
			if ip := net.ParseIP(cf); ip != nil {
				return ip.String()
			}
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		if ip := net.ParseIP(xri); ip != nil {
			return ip.String()
		}
	}
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		first := strings.TrimSpace(strings.Split(xff, ",")[0])
		if ip := net.ParseIP(first); ip != nil {
			return ip.String()
		}
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil {
		if ip := net.ParseIP(host); ip != nil {
			return ip.String()
		}
	}
	return strings.TrimSpace(r.RemoteAddr)
}

func isIPBlocked(ipStr string, blocked []string) bool {
	if len(blocked) == 0 || ipStr == "" {
		return false
	}
	parsed := net.ParseIP(ipStr)
	for _, entry := range blocked {
		if entry == ipStr {
			return true
		}
		if parsed != nil && strings.Contains(entry, "/") {
			if _, cidr, err := net.ParseCIDR(entry); err == nil && cidr.Contains(parsed) {
				return true
			}
		}
	}
	return false
}

func recordSecurityEvent(ip, path, reason string) {
	atomic.AddUint64(&secEngine.totalBlocked, 1)
	secEngine.mu.Lock()
	defer secEngine.mu.Unlock()
	ev := SecurityEvent{
		Time:   time.Now().UTC().Format(time.RFC3339),
		IP:     ip,
		Path:   path,
		Reason: reason,
	}
	secEngine.events = append([]SecurityEvent{ev}, secEngine.events...)
	if len(secEngine.events) > 40 {
		secEngine.events = secEngine.events[:40]
	}
}

const metricsRateLimitMultiplier = 5

func rateLimitScope(ip, method, path string, cfg SecurityConfig) (string, SecurityConfig) {
	if ip == "" || method != http.MethodGet || path != "/api/metrics" {
		return ip, cfg
	}

	// Dashboard polling gets an independent budget so shared-IP tabs don't starve API actions.
	if cfg.RequestsPerMin > 10000/metricsRateLimitMultiplier {
		cfg.RequestsPerMin = 10000
	} else {
		cfg.RequestsPerMin *= metricsRateLimitMultiplier
	}
	if cfg.BurstSize > 2000/metricsRateLimitMultiplier {
		cfg.BurstSize = 2000
	} else {
		cfg.BurstSize *= metricsRateLimitMultiplier
	}
	return ip + "\x00metrics", cfg
}

func allowRateLimit(ip string, cfg SecurityConfig) (allowed bool, remaining int, retryAfter int) {
	if !cfg.RateLimitEnabled || ip == "" {
		return true, cfg.BurstSize, 0
	}
	now := time.Now()
	ratePerSec := float64(cfg.RequestsPerMin) / 60.0
	burst := float64(cfg.BurstSize)

	secEngine.mu.Lock()
	defer secEngine.mu.Unlock()

	if now.Sub(secEngine.lastCleanup) > 5*time.Minute {
		for k, b := range secEngine.buckets {
			if now.Sub(b.lastSeen) > 10*time.Minute {
				delete(secEngine.buckets, k)
			}
		}
		for k, lt := range secEngine.loginFails {
			if now.After(lt.lockedUntil) && now.Sub(lt.lastAttempt) > 30*time.Minute {
				delete(secEngine.loginFails, k)
			}
		}
		secEngine.lastCleanup = now
	}

	b, ok := secEngine.buckets[ip]
	if !ok {
		b = &ipBucket{tokens: burst, lastSeen: now}
		secEngine.buckets[ip] = b
	} else {
		elapsed := now.Sub(b.lastSeen).Seconds()
		b.tokens += elapsed * ratePerSec
		if b.tokens > burst {
			b.tokens = burst
		}
		b.lastSeen = now
	}

	if b.tokens < 1.0 {
		need := (1.0 - b.tokens) / ratePerSec
		ra := int(need) + 1
		if ra < 1 {
			ra = 1
		}
		return false, 0, ra
	}
	b.tokens -= 1.0
	return true, int(b.tokens), 0
}

func checkLoginAllowed(ip string, cfg SecurityConfig) (bool, int) {
	if ip == "" {
		return true, 0
	}
	now := time.Now()
	secEngine.mu.Lock()
	defer secEngine.mu.Unlock()
	lt, ok := secEngine.loginFails[ip]
	if !ok {
		return true, 0
	}
	if now.Before(lt.lockedUntil) {
		sec := int(lt.lockedUntil.Sub(now).Seconds()) + 1
		return false, sec
	}
	return true, 0
}

func recordLoginFailure(ip string, cfg SecurityConfig) int {
	if ip == "" {
		return 0
	}
	now := time.Now()
	secEngine.mu.Lock()
	defer secEngine.mu.Unlock()
	lt, ok := secEngine.loginFails[ip]
	if !ok {
		lt = &loginTracker{}
		secEngine.loginFails[ip] = lt
	}
	if now.Sub(lt.lastAttempt) > time.Duration(cfg.LoginLockoutSec)*time.Second {
		lt.failures = 0
	}
	lt.failures++
	lt.lastAttempt = now
	if lt.failures >= cfg.LoginMaxAttempts {
		lt.lockedUntil = now.Add(time.Duration(cfg.LoginLockoutSec) * time.Second)
	}
	return lt.failures
}

func clearLoginFailures(ip string) {
	if ip == "" {
		return
	}
	secEngine.mu.Lock()
	delete(secEngine.loginFails, ip)
	secEngine.mu.Unlock()
}

func withSecurityMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.RLock()
		cfg := appState.Security
		mu.RUnlock()

		if cfg.SecurityHeaders {
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("X-Frame-Options", "SAMEORIGIN")
			w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
			w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
			w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
			w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
			w.Header().Set("Content-Security-Policy", "frame-ancestors 'self'; base-uri 'self'; object-src 'none'")
		}

		ip := extractClientIP(r, cfg.TrustCloudflare)
		if isIPBlocked(ip, cfg.BlockedIPs) {
			recordSecurityEvent(ip, r.URL.Path, "ip_blocklist")
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "Access denied by NanoVercel IP blocklist"})
			return
		}

		// CSRF Origin guard for state-changing cookie-authenticated browser requests.
		if (r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodPatch || r.Method == http.MethodDelete) &&
			!strings.HasPrefix(r.URL.Path, "/api/webhook/") {
			if orig := strings.TrimSpace(r.Header.Get("Origin")); orig != "" {
				origHost := strings.TrimPrefix(strings.TrimPrefix(strings.ToLower(orig), "https://"), "http://")
				if idx := strings.IndexAny(origHost, "/"); idx != -1 {
					origHost = origHost[:idx]
				}
				if origHost != "" && !strings.EqualFold(origHost, r.Host) {
					recordSecurityEvent(ip, r.URL.Path, "csrf_origin_mismatch")
					writeJSON(w, http.StatusForbidden, map[string]string{"error": "Cross-origin request blocked"})
					return
				}
			}
			r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
		}

		// Rate limit API and webhook paths; never throttle static UI assets or SSE log streams.
		isAPI := strings.HasPrefix(r.URL.Path, "/api/") && !strings.Contains(r.URL.Path, "/stream")
		if isAPI && cfg.RateLimitEnabled {
			bucketKey, limitCfg := rateLimitScope(ip, r.Method, r.URL.Path, cfg)
			allowed, remaining, retryAfter := allowRateLimit(bucketKey, limitCfg)
			w.Header().Set("X-RateLimit-Limit", fmt.Sprintf("%d", limitCfg.RequestsPerMin))
			w.Header().Set("X-RateLimit-Remaining", fmt.Sprintf("%d", remaining))
			if !allowed {
				w.Header().Set("Retry-After", fmt.Sprintf("%d", retryAfter))
				recordSecurityEvent(ip, r.URL.Path, "rate_limit_exceeded")
				writeJSON(w, http.StatusTooManyRequests, map[string]any{
					"error":      fmt.Sprintf("Rate limit exceeded. Retry in %ds.", retryAfter),
					"retryAfter": retryAfter,
				})
				return
			}
		}

		atomic.AddUint64(&secEngine.totalAllowed, 1)
		next.ServeHTTP(w, r)
	})
}

func getSecuritySnapshot() map[string]any {
	mu.RLock()
	cfg := appState.Security
	mu.RUnlock()

	now := time.Now()
	secEngine.mu.Lock()
	events := append([]SecurityEvent(nil), secEngine.events...)
	activeBuckets := len(secEngine.buckets)
	lockedCount := 0
	lockedIPs := make([]string, 0)
	for ip, lt := range secEngine.loginFails {
		if now.Before(lt.lockedUntil) {
			lockedCount++
			lockedIPs = append(lockedIPs, ip)
		}
	}
	secEngine.mu.Unlock()

	return map[string]any{
		"config":        cfg,
		"totalAllowed":  atomic.LoadUint64(&secEngine.totalAllowed),
		"totalBlocked":  atomic.LoadUint64(&secEngine.totalBlocked),
		"activeBuckets": activeBuckets,
		"lockedCount":   lockedCount,
		"lockedIps":     lockedIPs,
		"recentEvents":  events,
	}
}

func handleSecurityConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, getSecuritySnapshot())

	case http.MethodPost:
		var body struct {
			RateLimitEnabled  *bool    `json:"rateLimitEnabled"`
			RequestsPerMin    *int     `json:"requestsPerMin"`
			BurstSize         *int     `json:"burstSize"`
			LoginMaxAttempts  *int     `json:"loginMaxAttempts"`
			LoginLockoutSec   *int     `json:"loginLockoutSec"`
			SecurityHeaders   *bool    `json:"securityHeaders"`
			TrustCloudflare   *bool    `json:"trustCloudflare"`
			RequireCloudflare *bool    `json:"requireCloudflare"`
			BlockedIPs        []string `json:"blockedIps"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
			return
		}

		mu.Lock()
		cfg := appState.Security
		if body.RateLimitEnabled != nil {
			cfg.RateLimitEnabled = *body.RateLimitEnabled
		}
		if body.RequestsPerMin != nil {
			cfg.RequestsPerMin = *body.RequestsPerMin
		}
		if body.BurstSize != nil {
			cfg.BurstSize = *body.BurstSize
		}
		if body.LoginMaxAttempts != nil {
			cfg.LoginMaxAttempts = *body.LoginMaxAttempts
		}
		if body.LoginLockoutSec != nil {
			cfg.LoginLockoutSec = *body.LoginLockoutSec
		}
		if body.SecurityHeaders != nil {
			cfg.SecurityHeaders = *body.SecurityHeaders
		}
		if body.TrustCloudflare != nil {
			cfg.TrustCloudflare = *body.TrustCloudflare
		}
		if body.RequireCloudflare != nil {
			cfg.RequireCloudflare = *body.RequireCloudflare
		}
		if body.BlockedIPs != nil {
			cfg.BlockedIPs = body.BlockedIPs
		}
		normalizeSecurityConfig(&cfg)
		appState.Security = cfg
		projs := append([]Project(nil), appState.Projects...)
		if err := saveStateLocked(); err != nil {
			mu.Unlock()
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to save security config: " + err.Error()})
			return
		}
		mu.Unlock()

		if err := syncCaddyfile(projs); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Caddy reload failed: " + err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "security": getSecuritySnapshot()})

	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func handleSecurityBlock(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Action string `json:"action"` // block | unblock | clear_lockouts
		IP     string `json:"ip"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return
	}

	if body.Action == "clear_lockouts" {
		secEngine.mu.Lock()
		secEngine.loginFails = make(map[string]*loginTracker)
		secEngine.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "security": getSecuritySnapshot()})
		return
	}

	ip := strings.TrimSpace(body.IP)
	if net.ParseIP(ip) == nil {
		if _, _, err := net.ParseCIDR(ip); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid IPv4/IPv6 address or CIDR"})
			return
		}
	}

	mu.Lock()
	cfg := appState.Security
	switch body.Action {
	case "block":
		cfg.BlockedIPs = append(cfg.BlockedIPs, ip)
	case "unblock":
		filtered := make([]string, 0, len(cfg.BlockedIPs))
		for _, item := range cfg.BlockedIPs {
			if item != ip {
				filtered = append(filtered, item)
			}
		}
		cfg.BlockedIPs = filtered
	default:
		mu.Unlock()
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid action"})
		return
	}
	normalizeSecurityConfig(&cfg)
	appState.Security = cfg
	projs := append([]Project(nil), appState.Projects...)
	if err := saveStateLocked(); err != nil {
		mu.Unlock()
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	mu.Unlock()

	if err := syncCaddyfile(projs); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Caddy reload failed: " + err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "security": getSecuritySnapshot()})
}

func cfAPIRequest(method, url, token string, payload any) (int, map[string]any, error) {
	var bodyReader io.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return 0, nil, err
		}
		bodyReader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, url, bodyReader)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 12 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var parsed map[string]any
	_ = json.Unmarshal(raw, &parsed)
	return resp.StatusCode, parsed, nil
}

func handleSecurityCloudflare(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		ZoneID        string `json:"zoneId"`
		APIToken      string `json:"apiToken"`
		SecurityLevel string `json:"securityLevel"`
		BotFightMode  bool   `json:"botFightMode"`
		WafRateLimit  int    `json:"wafRateLimit"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return
	}

	zoneID := strings.TrimSpace(body.ZoneID)
	token := strings.TrimSpace(body.APIToken)
	if token != "" {
		if err := os.WriteFile(cfTokenFile, []byte(token), 0o600); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to store Cloudflare token: " + err.Error()})
			return
		}
	} else if b, err := os.ReadFile(cfTokenFile); err == nil {
		token = strings.TrimSpace(string(b))
	}

	lvl := strings.TrimSpace(body.SecurityLevel)
	if lvl == "" {
		lvl = "medium"
	}

	mu.Lock()
	cfg := appState.Security
	if zoneID != "" {
		cfg.CFZoneID = zoneID
	}
	cfg.CFSecurityLevel = lvl
	cfg.CFBotFightMode = body.BotFightMode
	cfg.CFWafRateLimit = body.WafRateLimit
	cfg.CFAPITokenSet = token != ""
	normalizeSecurityConfig(&cfg)
	appState.Security = cfg
	_ = saveStateLocked()
	mu.Unlock()

	if cfg.CFZoneID == "" || token == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Cloudflare Zone ID and API Token are required to push edge rules"})
		return
	}

	base := fmt.Sprintf("https://api.cloudflare.com/client/v4/zones/%s", cfg.CFZoneID)
	results := make([]string, 0, 3)

	if code, _, err := cfAPIRequest(http.MethodPatch, base+"/settings/security_level", token, map[string]string{"value": lvl}); err != nil || code >= 300 {
		msg := fmt.Sprintf("Security Level failed (HTTP %d)", code)
		if err != nil {
			msg = err.Error()
		}
		mu.Lock()
		appState.Security.LastCFSyncAt = time.Now().UTC().Format(time.RFC3339)
		appState.Security.LastCFSyncStatus = "error: " + msg
		_ = saveStateLocked()
		mu.Unlock()
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": msg})
		return
	}
	results = append(results, "security_level="+lvl)

	if code, _, err := cfAPIRequest(http.MethodPut, base+"/bot_management", token, map[string]any{"fight_mode": cfg.CFBotFightMode}); err == nil && code < 300 {
		results = append(results, fmt.Sprintf("bot_fight=%v", cfg.CFBotFightMode))
	}

	if cfg.CFWafRateLimit > 0 {
		rulePayload := map[string]any{
			"rules": []map[string]any{
				{
					"action":      "block",
					"description": "NanoVercel Edge Rate Limit",
					"enabled":     true,
					"expression":  `(http.request.uri.path contains "/api/")`,
					"ratelimit": map[string]any{
						"characteristics":     []string{"cf.colo.id", "ip.src"},
						"period":              60,
						"requests_per_period": cfg.CFWafRateLimit,
						"mitigation_timeout":  60,
					},
				},
			},
		}
		if code, _, err := cfAPIRequest(http.MethodPut, base+"/rulesets/phases/http_ratelimit/entrypoint", token, rulePayload); err == nil && code < 300 {
			results = append(results, fmt.Sprintf("edge_ratelimit=%d/min", cfg.CFWafRateLimit))
		}
	}

	mu.Lock()
	appState.Security.LastCFSyncAt = time.Now().UTC().Format(time.RFC3339)
	appState.Security.LastCFSyncStatus = "synced: " + strings.Join(results, ", ")
	_ = saveStateLocked()
	mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"synced":   results,
		"security": getSecuritySnapshot(),
	})
}
