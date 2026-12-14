package main

import (
	"testing"
	"time"
)

func TestGeminiUserQuota(t *testing.T) {
	quota := geminiUserQuota{requests: make(map[string][]time.Time)}
	now := time.Unix(100000, 0)
	user := SessionClaims{TenantID: "default", UserID: "user"}
	admin := SessionClaims{TenantID: "default", UserID: "admin"}
	for i := 0; i < 6; i++ {
		if got := quota.take(admin, now); got != 0 {
			t.Fatalf("administrator was limited: %v", got)
		}
		if got := quota.take(user, now); (i < 5 && got != 0) || (i == 5 && got != 24*time.Hour) {
			t.Fatalf("request %d: unexpected retry delay %v", i+1, got)
		}
	}
	if got := quota.take(SessionClaims{TenantID: "default", UserID: "another"}, now); got != 0 {
		t.Fatal("another user shared the limit")
	}
	if got := quota.take(user, now.Add(24*time.Hour)); got != 0 {
		t.Fatal("expired requests still count")
	}
}
