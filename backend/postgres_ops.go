package main

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

var backupDir = envOr("NANOVERCEL_BACKUP_DIR", "/var/lib/nanovercel/backups")

const stateBackupRetention = 14

// createStateBackup snapshots the complete control-plane state independently
// from the live state file. It is intentionally atomic so a process or host
// interruption cannot leave a backup that looks valid but is truncated.
func createStateBackup() error {
	mu.RLock()
	data, err := json.MarshalIndent(appState, "", "  ")
	mu.RUnlock()
	if err != nil {
		return err
	}
	ensureBackupDir()
	ts := time.Now().UTC().Format("20060102-150405")
	name := fmt.Sprintf("nanovercel-state-%s.json.gz", ts)
	finalPath := filepath.Join(backupDir, name)
	tmp, err := os.CreateTemp(backupDir, ".nanovercel-state-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	zw := gzip.NewWriter(tmp)
	if _, err := zw.Write(data); err != nil {
		_ = zw.Close()
		_ = tmp.Close()
		return err
	}
	if err := zw.Close(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, finalPath); err != nil {
		return err
	}
	if err := pruneStateBackups(); err != nil {
		return err
	}
	return nil
}

func pruneStateBackups() error {
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		return err
	}
	type item struct {
		name string
		when time.Time
	}
	var files []item
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), "nanovercel-state-") || !strings.HasSuffix(entry.Name(), ".json.gz") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		files = append(files, item{name: entry.Name(), when: info.ModTime()})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].when.After(files[j].when) })
	if len(files) <= stateBackupRetention {
		return nil
	}
	for _, old := range files[stateBackupRetention:] {
		if err := os.Remove(filepath.Join(backupDir, old.name)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func startStateBackupScheduler() {
	go func() {
		if err := createStateBackup(); err != nil {
			log.Printf("state backup failed: %v", err)
		}
		ticker := time.NewTicker(24 * time.Hour)
		defer ticker.Stop()
		for range ticker.C {
			if err := createStateBackup(); err != nil {
				log.Printf("state backup failed: %v", err)
			}
		}
	}()
}

func ensureBackupDir() {
	_ = os.MkdirAll(backupDir, 0o700)
}

func listBackups() []BackupInfo {
	ensureBackupDir()
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		return []BackupInfo{}
	}
	var list []BackupInfo
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql.gz") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		sizeMB := float64(info.Size()) / (1024 * 1024)
		sizeStr := fmt.Sprintf("%.2f MB", sizeMB)
		if info.Size() < 1024*1024 {
			sizeStr = fmt.Sprintf("%.1f KB", float64(info.Size())/1024)
		}
		list = append(list, BackupInfo{
			Name:      e.Name(),
			Size:      sizeStr,
			CreatedAt: info.ModTime().UTC().Format(time.RFC3339),
		})
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].CreatedAt > list[j].CreatedAt
	})
	return list
}

func createPostgresBackup(dbName string) (BackupInfo, error) {
	ensureBackupDir()
	cleanDB := strings.TrimSpace(dbName)
	if cleanDB == "" {
		cleanDB = "buildemics_directory"
	}
	for _, r := range cleanDB {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_') {
			return BackupInfo{}, fmt.Errorf("invalid database name")
		}
	}
	ts := time.Now().UTC().Format("20060102-150405")
	fileName := fmt.Sprintf("%s-%s.sql.gz", cleanDB, ts)
	fullPath := filepath.Join(backupDir, fileName)

	cmd := fmt.Sprintf("sudo -u postgres pg_dump %q | gzip -9 > %q", cleanDB, fullPath)
	out, err := exec.Command("/bin/bash", "-lc", cmd).CombinedOutput()
	if err != nil {
		return BackupInfo{}, fmt.Errorf("pg_dump failed: %w (%s)", err, string(out))
	}

	// Retain latest 10 backups to protect EC2 free-tier storage
	all := listBackups()
	if len(all) > 10 {
		for _, old := range all[10:] {
			_ = os.Remove(filepath.Join(backupDir, old.Name))
		}
	}

	info, _ := os.Stat(fullPath)
	sz := "0 KB"
	if info != nil {
		sz = fmt.Sprintf("%.1f KB", float64(info.Size())/1024)
	}
	return BackupInfo{Name: fileName, Size: sz, CreatedAt: time.Now().UTC().Format(time.RFC3339)}, nil
}

func getPostgresOverview() map[string]any {
	out, err := exec.Command("/bin/bash", "-lc",
		`sudo -u postgres psql -t -A -c "SELECT datname || '|' || pg_size_pretty(pg_database_size(datname)) FROM pg_database WHERE datistemplate = false ORDER BY pg_database_size(datname) DESC;"`,
	).Output()
	type dbRow struct {
		Name string `json:"name"`
		Size string `json:"size"`
	}
	var dbs []dbRow
	if err == nil {
		for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			parts := strings.SplitN(line, "|", 2)
			if len(parts) == 2 {
				dbs = append(dbs, dbRow{Name: parts[0], Size: parts[1]})
			}
		}
	}
	return map[string]any{
		"databases": dbs,
		"backups":   listBackups(),
	}
}
