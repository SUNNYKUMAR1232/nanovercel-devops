package main

import (
	"net/http"
	"testing"
	"time"
)

func TestSecurityLockoutDefaultIsFiveMinutes(t *testing.T) {
	if got := defaultSecurityConfig().LoginLockoutSec; got != 300 {
		t.Fatalf("default login lockout = %d seconds, want 300", got)
	}

	cfg := SecurityConfig{}
	normalizeSecurityConfig(&cfg)
	if cfg.LoginLockoutSec != 300 {
		t.Fatalf("normalized login lockout = %d seconds, want 300", cfg.LoginLockoutSec)
	}
}

func resetRateLimitBuckets(t *testing.T) {
	t.Helper()
	secEngine.mu.Lock()
	secEngine.buckets = make(map[string]*ipBucket)
	secEngine.lastCleanup = time.Now()
	secEngine.mu.Unlock()
}

func TestRateLimitRejectionsDoNotCauseLongBan(t *testing.T) {
	resetRateLimitBuckets(t)
	cfg := SecurityConfig{RateLimitEnabled: true, RequestsPerMin: 1, BurstSize: 1}

	if allowed, _, _ := allowRateLimit("198.51.100.1", cfg); !allowed {
		t.Fatal("first request should be allowed")
	}
	for i := 0; i < 6; i++ {
		if allowed, _, _ := allowRateLimit("198.51.100.1", cfg); allowed {
			t.Fatal("request should be rate-limited")
		}
	}
	_, _, retryAfter := allowRateLimit("198.51.100.1", cfg)
	if retryAfter > 61 {
		t.Fatalf("retry-after = %d seconds; a rate-limit rejection must not create a long IP ban", retryAfter)
	}
}

func TestMetricsRateLimitHasIndependentScaledBucket(t *testing.T) {
	resetRateLimitBuckets(t)
	ip := "198.51.100.2"
	cfg := SecurityConfig{RateLimitEnabled: true, RequestsPerMin: 1, BurstSize: 1}
	apiKey, apiCfg := rateLimitScope(ip, http.MethodGet, "/api/projects", cfg)
	metricsKey, metricsCfg := rateLimitScope(ip, http.MethodGet, "/api/metrics", cfg)

	if apiKey != ip || apiCfg.RequestsPerMin != 1 || apiCfg.BurstSize != 1 {
		t.Fatalf("regular API rate limit changed: key=%q config=%+v", apiKey, apiCfg)
	}
	if metricsKey == apiKey || metricsCfg.RequestsPerMin != 5 || metricsCfg.BurstSize != 5 {
		t.Fatalf("metrics should have a separate 5x budget: key=%q config=%+v", metricsKey, metricsCfg)
	}
	if allowed, _, _ := allowRateLimit(apiKey, apiCfg); !allowed {
		t.Fatal("first regular API request should be allowed")
	}
	if allowed, _, _ := allowRateLimit(apiKey, apiCfg); allowed {
		t.Fatal("regular API bucket should be exhausted")
	}
	if allowed, remaining, _ := allowRateLimit(metricsKey, metricsCfg); !allowed || remaining != 4 {
		t.Fatalf("metrics bucket should remain independent: allowed=%v remaining=%d", allowed, remaining)
	}
}
