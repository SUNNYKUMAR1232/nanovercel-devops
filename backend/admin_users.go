package main

import (
	"encoding/json"
	"log"
	"net/http"
	"net/mail"
	"time"
)

func canSubscribe(email string) bool {
	a, err := mail.ParseAddress(email)
	return err == nil && a.Address == email
}

// Login statistics are best-effort and never block a successful sign-in on a storage error.
func recordLogin(c SessionClaims, method string) {
	if c.Role == "demo" || c.UserID == "admin" {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	for i := range appState.Users {
		u := &appState.Users[i]
		if u.ID != c.UserID || u.TenantID != c.TenantID {
			continue
		}
		before := *u
		u.LastLoginAt = time.Now().UTC().Format(time.RFC3339)
		u.LastLoginMethod = method
		u.LoginCount++
		if err := saveStateLocked(); err != nil {
			*u = before
			log.Print("Could not save sign-in statistics")
		}
		return
	}
}

func handleAdminUsers(w http.ResponseWriter, r *http.Request) {
	c, ok := getRequestClaims(r)
	if !ok || c.UserID != "admin" || c.TenantID != "default" || c.Role != "owner" {
		http.Error(w, "Admin access required", 403)
		return
	}
	if r.Method != "GET" {
		w.WriteHeader(405)
		return
	}
	mu.RLock()
	names := map[string]string{"default": "Primary Workspace"}
	for _, t := range appState.Tenants {
		names[t.ID] = t.Name
	}
	rows := make([]map[string]any, 0, len(appState.Users))
	for _, u := range appState.Users {
		if u.Role == "demo" || u.ID == "admin" {
			continue
		}
		email, consent := "", ""
		if canSubscribe(u.Email) {
			email, consent = u.Email, u.MarketingOptInAt
		}
		rows = append(rows, map[string]any{"id": u.ID, "email": email, "github": u.GitHubLogin, "workspace": names[u.TenantID], "role": u.Role, "createdAt": u.CreatedAt, "lastLoginAt": u.LastLoginAt, "method": u.LastLoginMethod, "logins": u.LoginCount, "optInAt": consent})
	}
	mu.RUnlock()
	writeJSON(w, 200, map[string]any{"users": rows})
}

func handleMarketing(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	c, ok := getRequestClaims(r)
	if !ok || c.Role == "demo" {
		w.WriteHeader(403)
		return
	}
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	switch r.Method {
	case "PUT":
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&body) != nil || body.Enabled == nil {
			w.WriteHeader(400)
			return
		}
	case "GET":
	default:
		w.WriteHeader(405)
		return
	}
	mu.Lock()
	defer mu.Unlock()
	for i := range appState.Users {
		u := &appState.Users[i]
		if u.ID != c.UserID || u.TenantID != c.TenantID || !canSubscribe(u.Email) {
			continue
		}
		if body.Enabled != nil && *body.Enabled != (u.MarketingOptInAt != "") {
			old := u.MarketingOptInAt
			u.MarketingOptInAt = ""
			if *body.Enabled {
				u.MarketingOptInAt = time.Now().UTC().Format(time.RFC3339)
			}
			if err := saveStateLocked(); err != nil {
				u.MarketingOptInAt = old
				w.WriteHeader(500)
				return
			}
		}
		writeJSON(w, 200, map[string]bool{"enabled": u.MarketingOptInAt != ""})
		return
	}
	w.WriteHeader(404)
}
