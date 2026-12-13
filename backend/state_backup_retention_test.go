package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStateBackupRetentionAtStartup(t *testing.T) {
	original := backupDir
	backupDir = t.TempDir()
	t.Cleanup(func() { backupDir = original })
	if err := pruneStateBackups(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i <= stateBackupRetention; i++ {
		file := filepath.Join(backupDir, fmt.Sprintf("nanovercel-state-%02d.json.gz", i))
		if err := os.WriteFile(file, nil, 0600); err != nil {
			t.Fatal(err)
		}
		stamp := time.Unix(1700000000+int64(i)*60, 0)
		if err := os.Chtimes(file, stamp, stamp); err != nil {
			t.Fatal(err)
		}
		if err := pruneStateBackups(); err != nil {
			t.Fatal(err)
		}
		files, err := os.ReadDir(backupDir)
		if err != nil || len(files) != min(i+1, stateBackupRetention) {
			t.Fatalf("after %d backups got %d files, err=%v", i+1, len(files), err)
		}
	}
	if _, err := os.Stat(filepath.Join(backupDir, "nanovercel-state-00.json.gz")); !os.IsNotExist(err) {
		t.Fatal("expected oldest backup to be pruned")
	}
}
