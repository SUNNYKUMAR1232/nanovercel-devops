package main

import (
	"testing"
	"time"
)

func TestNextBackupTimeDailyUsesNextUTCWindow(t *testing.T) {
	now := time.Date(2026, time.January, 10, 1, 30, 0, 0, time.UTC)
	got := nextBackupTime(now, backupFrequencyDaily, 2)
	want := time.Date(2026, time.January, 10, 2, 0, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("next daily backup = %s, want %s", got, want)
	}
}

func TestNextBackupTimeMonthlyAlwaysMovesForward(t *testing.T) {
	now := time.Date(2026, time.January, 10, 3, 0, 0, 0, time.UTC)
	got := nextBackupTime(now, backupFrequencyMonthly, 2)
	want := time.Date(2026, time.February, 10, 2, 0, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("next monthly backup = %s, want %s", got, want)
	}
}

func TestBackupProjectVisibilityIsOwnerScoped(t *testing.T) {
	admin := SessionClaims{UserID: "admin", TenantID: "default", Role: "owner"}
	user := SessionClaims{UserID: "user-1", TenantID: "tenant-1"}
	other := SessionClaims{UserID: "user-2", TenantID: "tenant-2"}
	legacy := SessionClaims{TenantID: "default"}
	controlPlane := Project{ID: "__control_plane__", TenantID: "default"}
	owned := Project{ID: "app", TenantID: "tenant-1", OwnerUserID: "user-1"}
	adminOwned := Project{ID: "admin-app", TenantID: "default", OwnerUserID: "admin"}
	if !backupProjectVisibleToClaims(admin, controlPlane) || backupProjectVisibleToClaims(user, controlPlane) || backupProjectVisibleToClaims(legacy, controlPlane) {
		t.Fatal("control-plane backup visibility is not restricted to the administrator")
	}
	if !backupProjectVisibleToClaims(user, owned) || backupProjectVisibleToClaims(other, owned) || backupProjectVisibleToClaims(admin, owned) {
		t.Fatal("project backup visibility is not owner-scoped")
	}
	if !backupProjectVisibleToClaims(admin, adminOwned) {
		t.Fatal("admin-owned project should be visible to admin backups")
	}
}
