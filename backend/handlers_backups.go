package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
)

func handleBackupCreate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", 405)
		return
	}
	var body struct {
		Database string `json:"database"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	b, err := createPostgresBackup(body.Database)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	invalidateHostCaches()
	writeJSON(w, 201, map[string]any{"backup": b, "backups": listBackups()})
}

func handleBackupDownload(w http.ResponseWriter, r *http.Request) {
	name := filepath.Base(r.URL.Query().Get("name"))
	if name == "" || !strings.HasSuffix(name, ".sql.gz") {
		http.Error(w, "Invalid backup name", 400)
		return
	}
	full := filepath.Join(backupDir, name)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	http.ServeFile(w, r, full)
}
