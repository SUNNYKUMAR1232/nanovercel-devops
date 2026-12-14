package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func signSession(user string) string {
	exp := time.Now().Add(7 * 24 * time.Hour).Unix()
	payload := fmt.Sprintf("%s:%d", user, exp)
	mac := hmac.New(sha256.New, []byte(sessionSecret))
	mac.Write([]byte(payload))
	return payload + ":" + hex.EncodeToString(mac.Sum(nil))
}

func verifySession(cookieVal string) bool {
	parts := strings.Split(cookieVal, ":")
	if len(parts) != 3 {
		return false
	}
	payload := parts[0] + ":" + parts[1]
	exp, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return false
	}
	mac := hmac.New(sha256.New, []byte(sessionSecret))
	mac.Write([]byte(payload))
	expected := hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(parts[2]), []byte(expected))
}

func requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := getRequestClaims(r); !ok {
			writeJSON(w, 401, map[string]string{"error": "Sign in required"})
			return
		}
		next(w, r)
	}
}

func handlePasswordLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", 405)
		return
	}
	mu.RLock()
	secCfg := appState.Security
	mu.RUnlock()
	ip := extractClientIP(r, secCfg.TrustCloudflare)
	if ok, retrySec := checkLoginAllowed(ip, secCfg); !ok {
		w.Header().Set("Retry-After", fmt.Sprintf("%d", retrySec))
		recordSecurityEvent(ip, "/api/auth/login", "login_lockout")
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": fmt.Sprintf("Too many failed logins. Locked for %ds.", retrySec)})
		return
	}
	var body struct {
		Username string `json:"username"`
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]string{"error": "Invalid JSON"})
		return
	}
	name := strings.TrimSpace(body.Username)
	if name == "" {
		name = strings.TrimSpace(body.Email)
	}
	email := strings.ToLower(name)
	var matchedClaims *SessionClaims
	if name != "" && name != adminUsername {
		mu.RLock()
		for _, u := range appState.Users {
			if u.Email == email {
				expected := hashPassword(body.Password, u.Salt)
				if subtle.ConstantTimeCompare([]byte(expected), []byte(u.PasswordHash)) == 1 {
					matchedClaims = &SessionClaims{UserID: u.ID, Email: u.Email, TenantID: u.TenantID, Role: u.Role}
				}
				break
			}
		}
		mu.RUnlock()
	} else if name == adminUsername && adminPassword != "" && subtle.ConstantTimeCompare([]byte(body.Password), []byte(adminPassword)) == 1 {
		matchedClaims = &SessionClaims{UserID: "admin", Email: "admin", TenantID: "default", Role: "owner"}
	}
	if matchedClaims == nil {
		fails := recordLoginFailure(ip, secCfg)
		recordSecurityEvent(ip, "/api/auth/login", "failed_login")
		if fails >= secCfg.LoginMaxAttempts {
			writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": fmt.Sprintf("Too many failed logins. Locked for %ds.", secCfg.LoginLockoutSec)})
			return
		}
		writeJSON(w, 401, map[string]string{"error": fmt.Sprintf("Invalid credentials (%d/%d attempts)", fails, secCfg.LoginMaxAttempts)})
		return
	}
	clearLoginFailures(ip)
	recordLogin(*matchedClaims, "Password")
	setSessionCookie(w, r, *matchedClaims)
	writeJSON(w, 200, map[string]any{"ok": true, "user": matchedClaims})
}
