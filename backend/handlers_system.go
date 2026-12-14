package main

import (
	"encoding/json"
	"net/http"
)

func handleTunnel(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		writeJSON(w, 200, map[string]any{"tunnel": getTunnelStatus()})
		return
	}
	if r.Method == http.MethodPost {
		var body struct {
			Mode      string `json:"mode"`
			Token     string `json:"token"`
			CustomUrl string `json:"customUrl"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, 400, map[string]string{"error": "Invalid JSON"})
			return
		}
		st, err := configureTunnel(body.Mode, body.Token, body.CustomUrl)
		if err != nil {
			writeJSON(w, 500, map[string]any{"error": err.Error(), "tunnel": st})
			return
		}
		invalidateHostCaches()
		writeJSON(w, 200, map[string]any{"ok": true, "tunnel": st})
		return
	}
	http.Error(w, "Method not allowed", 405)
}

func handleSystemCleanup(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", 405)
		return
	}
	out := cleanupStorage()
	invalidateHostCaches()
	writeJSON(w, 200, map[string]any{
		"ok":            true,
		"output":        out,
		"metrics":       getSystemMetrics(),
		"diskBreakdown": getCachedDiskBreakdown(),
	})
}
