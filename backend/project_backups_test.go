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
