package main

import "testing"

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
