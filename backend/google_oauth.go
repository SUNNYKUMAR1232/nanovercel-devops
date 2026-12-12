package main

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const googleOAuthStateCookie = "nv_google_oauth_state"

func googleOAuthRedirectURI(r *http.Request) string {
	scheme := "https"
	if r.TLS == nil && !strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "http"
	}
	return fmt.Sprintf("%s://%s/api/auth/google/callback", scheme, r.Host)
}

func setGoogleOAuthStateCookie(w http.ResponseWriter, r *http.Request, state string, maxAge int) {
	secure := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     googleOAuthStateCookie,
		Value:    state,
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   maxAge,
	})
}

func handleGoogleOAuthStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	clientID := strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_ID"))
	clientSecret := strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_SECRET"))
	if clientID == "" || clientSecret == "" {
		http.Error(w, "Google sign-in is not configured (set GOOGLE_CLIENT_ID and GOOGLE_CLIENT_SECRET)", http.StatusServiceUnavailable)
		return
	}

	state := randomHex(24)
	setGoogleOAuthStateCookie(w, r, state, 600)
	query := url.Values{
		"client_id":     {clientID},
		"redirect_uri":  {googleOAuthRedirectURI(r)},
		"response_type": {"code"},
		"scope":         {"openid email profile"},
		"state":         {state},
		"prompt":        {"select_account"},
	}
	http.Redirect(w, r, "https://accounts.google.com/o/oauth2/v2/auth?"+query.Encode(), http.StatusFound)
}

func handleGoogleOAuthCallback(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	cookie, cookieErr := r.Cookie(googleOAuthStateCookie)
	state := r.URL.Query().Get("state")
	setGoogleOAuthStateCookie(w, r, "", -1)
	if cookieErr != nil || state == "" || subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(state)) != 1 {
		http.Error(w, "Invalid Google sign-in state; please try again", http.StatusBadRequest)
		return
	}
	if r.URL.Query().Get("error") != "" {
		http.Error(w, "Google sign-in was cancelled or denied", http.StatusBadRequest)
		return
	}

	code := strings.TrimSpace(r.URL.Query().Get("code"))
	clientID := strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_ID"))
	clientSecret := strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_SECRET"))
	if code == "" || clientID == "" || clientSecret == "" {
		http.Error(w, "Google sign-in code or server credentials are missing", http.StatusBadRequest)
		return
	}

	form := url.Values{
		"client_id":     {clientID},
		"client_secret": {clientSecret},
		"code":          {code},
		"grant_type":    {"authorization_code"},
		"redirect_uri":  {googleOAuthRedirectURI(r)},
	}
	tokenReq, err := http.NewRequestWithContext(r.Context(), http.MethodPost, "https://oauth2.googleapis.com/token", strings.NewReader(form.Encode()))
	if err != nil {
		http.Error(w, "Could not create Google token request", http.StatusInternalServerError)
		return
	}
	tokenReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	client := &http.Client{Timeout: 12 * time.Second}
	tokenResp, err := client.Do(tokenReq)
	if err != nil {
		http.Error(w, "Google token exchange failed", http.StatusBadGateway)
		return
	}
	defer tokenResp.Body.Close()
	if tokenResp.StatusCode != http.StatusOK {
		http.Error(w, "Google token exchange was rejected", http.StatusBadGateway)
		return
	}
	var token struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(io.LimitReader(tokenResp.Body, 1<<16)).Decode(&token); err != nil || token.AccessToken == "" {
		http.Error(w, "Google returned an invalid token response", http.StatusBadGateway)
		return
	}

	userReq, err := http.NewRequestWithContext(r.Context(), http.MethodGet, "https://openidconnect.googleapis.com/v1/userinfo", nil)
	if err != nil {
		http.Error(w, "Could not create Google profile request", http.StatusInternalServerError)
		return
	}
	userReq.Header.Set("Authorization", "Bearer "+token.AccessToken)
	userResp, err := client.Do(userReq)
	if err != nil {
		http.Error(w, "Google profile lookup failed", http.StatusBadGateway)
		return
	}
	defer userResp.Body.Close()
	if userResp.StatusCode != http.StatusOK {
		http.Error(w, "Google profile lookup was rejected", http.StatusBadGateway)
		return
	}
	var profile struct {
		Subject       string `json:"sub"`
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
		Name          string `json:"name"`
	}
	if err := json.NewDecoder(io.LimitReader(userResp.Body, 1<<16)).Decode(&profile); err != nil {
		http.Error(w, "Google returned an invalid profile", http.StatusBadGateway)
		return
	}
	email := strings.ToLower(strings.TrimSpace(profile.Email))
	if !profile.EmailVerified || profile.Subject == "" || !strings.Contains(email, "@") {
		http.Error(w, "Google must provide a verified email address", http.StatusUnauthorized)
		return
	}

	claims, status, err := googleAccountClaims(email, profile.Subject, profile.Name)
	if err != nil {
		http.Error(w, err.Error(), status)
		return
	}
	recordLogin(claims, "Google")
	setSessionCookie(w, r, claims)
	http.Redirect(w, r, "/", http.StatusFound)
}

func googleAccountClaims(email, subject, name string) (SessionClaims, int, error) {
	mu.Lock()
	defer mu.Unlock()

	for _, user := range appState.Users {
		if user.GoogleSub == subject {
			return SessionClaims{UserID: user.ID, Email: user.Email, TenantID: user.TenantID, Role: user.Role}, http.StatusOK, nil
		}
	}
	for i := range appState.Users {
		user := &appState.Users[i]
		if !strings.EqualFold(user.Email, email) {
			continue
		}
		if user.GoogleSub != "" && user.GoogleSub != subject {
			return SessionClaims{}, http.StatusConflict, fmt.Errorf("This email is already linked to another Google account")
		}
		previousSubject := user.GoogleSub
		user.GoogleSub = subject
		if err := saveStateLocked(); err != nil {
			user.GoogleSub = previousSubject
			return SessionClaims{}, http.StatusInternalServerError, fmt.Errorf("Could not link Google account: %w", err)
		}
		return SessionClaims{UserID: user.ID, Email: user.Email, TenantID: user.TenantID, Role: user.Role}, http.StatusOK, nil
	}

	tenantID := "t_" + randomHex(6)
	userID := "u_" + randomHex(6)
	workspaceName := strings.TrimSpace(name)
	if workspaceName == "" {
		workspaceName = strings.Split(email, "@")[0] + "'s Workspace"
	}
	if len(workspaceName) > 80 {
		workspaceName = workspaceName[:80]
	}
	createdAt := time.Now().UTC().Format(time.RFC3339)
	appState.Tenants = append(appState.Tenants, Tenant{ID: tenantID, Name: workspaceName, CreatedAt: createdAt})
	appState.Users = append(appState.Users, TenantUser{
		ID:        userID,
		Email:     email,
		GoogleSub: subject,
		TenantID:  tenantID,
		Role:      "owner",
		CreatedAt: createdAt,
	})
	if err := saveStateLocked(); err != nil {
		appState.Tenants = appState.Tenants[:len(appState.Tenants)-1]
		appState.Users = appState.Users[:len(appState.Users)-1]
		return SessionClaims{}, http.StatusInternalServerError, fmt.Errorf("Could not create Google workspace: %w", err)
	}
	return SessionClaims{UserID: userID, Email: email, TenantID: tenantID, Role: "owner"}, http.StatusCreated, nil
}
