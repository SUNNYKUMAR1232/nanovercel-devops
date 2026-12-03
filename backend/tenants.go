package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type SessionClaims struct {
	UserID   string `json:"userId"`
	Email    string `json:"email"`
	TenantID string `json:"tenantId"`
	Role     string `json:"role"`
}

func hashPassword(password, salt string) string {
	h := sha256.Sum256([]byte(salt + ":" + password))
	return hex.EncodeToString(h[:])
}

func signTenantSession(c SessionClaims) string {
	exp := time.Now().Add(7 * 24 * time.Hour).Unix()
	payload := fmt.Sprintf("%s|%s|%s|%s|%d", c.UserID, c.Email, c.TenantID, c.Role, exp)
	mac := hmac.New(sha256.New, []byte(sessionSecret))
	mac.Write([]byte(payload))
	return payload + "|" + hex.EncodeToString(mac.Sum(nil))
}

func parseSessionClaims(cookieVal string) (SessionClaims, bool) {
	parts := strings.Split(cookieVal, "|")
	if len(parts) == 3 {
		// Backward-compatible legacy 3-part token: user|exp|sig
		if !verifySession(cookieVal) {
			return SessionClaims{}, false
		}
		return SessionClaims{UserID: parts[0], Email: parts[0], TenantID: "default", Role: "owner"}, true
	}
	if len(parts) != 6 {
		return SessionClaims{}, false
	}
	payload := strings.Join(parts[:5], "|")
	mac := hmac.New(sha256.New, []byte(sessionSecret))
	mac.Write([]byte(payload))
	expected := hex.EncodeToString(mac.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(parts[5]), []byte(expected)) != 1 {
		return SessionClaims{}, false
	}
	var exp int64
	_, _ = fmt.Sscan(parts[4], &exp)
	if time.Now().Unix() > exp {
		return SessionClaims{}, false
	}
	return SessionClaims{
		UserID:   parts[0],
		Email:    parts[1],
		TenantID: parts[2],
		Role:     parts[3],
	}, true
}

func getRequestClaims(r *http.Request) (SessionClaims, bool) {
	c, err := r.Cookie("nv_session")
	if err != nil {
		return SessionClaims{}, false
	}
	return parseSessionClaims(c.Value)
}

func tenantOwnsProject(claims SessionClaims, p Project) bool {
	if claims.TenantID == "" || claims.TenantID == "default" {
		return true
	}
	return p.TenantID == claims.TenantID
}

func ensureDefaultTenantLocked() {
	hasDefault := false
	for _, t := range appState.Tenants {
		if t.ID == "default" {
			hasDefault = true
			break
		}
	}
	if !hasDefault {
		appState.Tenants = append(appState.Tenants, Tenant{
			ID:        "default",
			Name:      "Primary Workspace",
			CreatedAt: time.Now().UTC().Format(time.RFC3339),
		})
	}
	for i := range appState.Projects {
		if appState.Projects[i].TenantID == "" {
			appState.Projects[i].TenantID = "default"
		}
	}
}

func setSessionCookie(w http.ResponseWriter, r *http.Request, claims SessionClaims) {
	isHTTPS := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     "nv_session",
		Value:    signTenantSession(claims),
		Path:     "/",
		HttpOnly: true,
		Secure:   isHTTPS,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   7 * 24 * 3600,
	})
}

func handleRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Email         string `json:"email"`
		Password      string `json:"password"`
		WorkspaceName string `json:"workspaceName"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return
	}
	email := strings.ToLower(strings.TrimSpace(body.Email))
	if email == "" || !strings.Contains(email, "@") {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Valid email is required"})
		return
	}
	if len(body.Password) < 6 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Password must be at least 6 characters"})
		return
	}
	wsName := strings.TrimSpace(body.WorkspaceName)
	if wsName == "" {
		wsName = strings.Split(email, "@")[0] + "'s Workspace"
	}

	mu.Lock()
	for _, u := range appState.Users {
		if u.Email == email {
			mu.Unlock()
			writeJSON(w, http.StatusConflict, map[string]string{"error": "An account with this email already exists"})
			return
		}
	}
	tenantID := "t_" + randomHex(6)
	userID := "u_" + randomHex(6)
	salt := randomHex(8)
	now := time.Now().UTC().Format(time.RFC3339)

	appState.Tenants = append(appState.Tenants, Tenant{ID: tenantID, Name: wsName, CreatedAt: now})
	appState.Users = append(appState.Users, TenantUser{
		ID:           userID,
		Email:        email,
		PasswordHash: hashPassword(body.Password, salt),
		Salt:         salt,
		TenantID:     tenantID,
		Role:         "owner",
		CreatedAt:    now,
	})
	if err := saveStateLocked(); err != nil {
		mu.Unlock()
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	mu.Unlock()

	claims := SessionClaims{UserID: userID, Email: email, TenantID: tenantID, Role: "owner"}
	setSessionCookie(w, r, claims)
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "user": claims, "workspace": wsName})
}

func handleTenantMembers(w http.ResponseWriter, r *http.Request) {
	claims, ok := getRequestClaims(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
		return
	}
	switch r.Method {
	case http.MethodGet:
		mu.RLock()
		members := make([]map[string]string, 0)
		for _, u := range appState.Users {
			if u.TenantID == claims.TenantID {
				members = append(members, map[string]string{
					"id":        u.ID,
					"email":     u.Email,
					"role":      u.Role,
					"createdAt": u.CreatedAt,
				})
			}
		}
		var wsName string
		for _, t := range appState.Tenants {
			if t.ID == claims.TenantID {
				wsName = t.Name
				break
			}
		}
		mu.RUnlock()
		writeJSON(w, http.StatusOK, map[string]any{"tenantId": claims.TenantID, "workspaceName": wsName, "members": members})

	case http.MethodPost:
		var body struct {
			Email    string `json:"email"`
			Password string `json:"password"`
			Role     string `json:"role"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
			return
		}
		email := strings.ToLower(strings.TrimSpace(body.Email))
		if email == "" || len(body.Password) < 6 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Valid email and password (6+ chars) required"})
			return
		}
		role := "member"
		if body.Role == "owner" {
			role = "owner"
		}
		mu.Lock()
		for _, u := range appState.Users {
			if u.Email == email {
				mu.Unlock()
				writeJSON(w, http.StatusConflict, map[string]string{"error": "User already exists"})
				return
			}
		}
		salt := randomHex(8)
		u := TenantUser{
			ID:           "u_" + randomHex(6),
			Email:        email,
			PasswordHash: hashPassword(body.Password, salt),
			Salt:         salt,
			TenantID:     claims.TenantID,
			Role:         role,
			CreatedAt:    time.Now().UTC().Format(time.RFC3339),
		}
		appState.Users = append(appState.Users, u)
		_ = saveStateLocked()
		mu.Unlock()
		writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "email": u.Email, "role": u.Role})

	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}
