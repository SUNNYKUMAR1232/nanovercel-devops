package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

var githubLoginClient = &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func githubLoginEnabled() bool {
	return os.Getenv("GITHUB_CLIENT_ID") != "" && os.Getenv("GITHUB_CLIENT_SECRET") != ""
}

// Bind linking to the same signed-in browser session that initiated it.
func oauthBinding(r *http.Request, intent, verifier, issued string) string {
	mac := hmac.New(sha256.New, []byte(sessionSecret))
	mac.Write([]byte(intent + ":" + verifier + ":" + issued))
	if intent != "login" {
		cookie, err := r.Cookie("nv_session")
		if err != nil {
			return ""
		}
		mac.Write([]byte(cookie.Value))
	}
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func githubCallbackURL() string {
	return strings.TrimSuffix(envOr("NANOVERCEL_PUBLIC_URL", "http://localhost:9090"), "/") + "/api/auth/github/callback"
}

func oauthCookie(age int) *http.Cookie {
	return &http.Cookie{Name: "nv_oauth", Path: "/api/auth/github", HttpOnly: true, Secure: strings.HasPrefix(githubCallbackURL(), "https://"), SameSite: http.SameSiteLaxMode, MaxAge: age}
}

func handleGitHubOAuthStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		w.WriteHeader(405)
		return
	}
	if !githubLoginEnabled() {
		http.Error(w, "GitHub sign-in is unavailable", 503)
		return
	}
	intent := "login"
	if r.URL.Query().Get("link") == "1" {
		if _, ok := getRequestClaims(r); !ok {
			w.WriteHeader(401)
			return
		}
		intent = "settings"
		if r.URL.Query().Get("return") == "deploy" {
			intent = "deploy"
		}
	}
	verifier := randomHex(32)
	issued := strconv.FormatInt(time.Now().Unix(), 10)
	state := oauthBinding(r, intent, verifier, issued)
	digest := sha256.Sum256([]byte(verifier))
	cookie := oauthCookie(600)
	cookie.Value = intent + "." + issued + "." + verifier
	http.SetCookie(w, cookie)
	q := url.Values{"scope": {"repo"}, "client_id": {os.Getenv("GITHUB_CLIENT_ID")}, "redirect_uri": {githubCallbackURL()}, "state": {state}, "code_challenge": {base64.RawURLEncoding.EncodeToString(digest[:])}, "code_challenge_method": {"S256"}}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, "https://github.com/login/oauth/authorize?"+q.Encode(), 302)
}

func handleGitHubOAuthCallback(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		w.WriteHeader(405)
		return
	}
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	http.SetCookie(w, oauthCookie(-1))
	c, intent, reason := githubIdentity(r)
	if reason != "" {
		// Log only a fixed stage code, never the request or provider response.
		log.Printf("GitHub authorization failed (%s)", reason)
		http.Redirect(w, r, "/?login=failed&reason="+url.QueryEscape(reason), 303)
		return
	}
	dest := "/"
	if intent == "login" {
		recordLogin(c, "GitHub")
		setSessionCookie(w, r, c)
	} else if intent == "deploy" {
		dest = "/?deploy=1#/projects"
	} else {
		dest = "/?github=connected#/settings"
	}
	http.Redirect(w, r, dest, 303)
}

func githubIdentity(r *http.Request) (SessionClaims, string, string) {
	var empty SessionClaims
	cookie, err := r.Cookie("nv_oauth")
	if !githubLoginEnabled() {
		return empty, "", "configuration"
	}
	if err != nil {
		return empty, "", "cookie"
	}
	parts := strings.Split(cookie.Value, ".")
	if len(parts) != 3 {
		return empty, "", "expired"
	}
	intent, issued, verifier := parts[0], parts[1], parts[2]
	stamp, err := strconv.ParseInt(issued, 10, 64)
	age := time.Now().Unix() - stamp
	q := r.URL.Query()
	state := oauthBinding(r, intent, verifier, issued)
	if err != nil || age < 0 || age > 600 || len(verifier) != 64 || state == "" || !hmac.Equal([]byte(q.Get("state")), []byte(state)) {
		return empty, "", "expired"
	}
	if q.Get("error") == "access_denied" {
		return empty, "", "cancelled"
	}
	if q.Get("code") == "" {
		return empty, "", "exchange"
	}
	var target *SessionClaims
	if intent != "login" {
		claims, ok := getRequestClaims(r)
		if !ok {
			return empty, "", "expired"
		}
		target = &claims
	}
	form := url.Values{"client_id": {os.Getenv("GITHUB_CLIENT_ID")}, "client_secret": {os.Getenv("GITHUB_CLIENT_SECRET")}, "code": {q.Get("code")}, "code_verifier": {verifier}, "redirect_uri": {githubCallbackURL()}}
	req, err := http.NewRequestWithContext(r.Context(), "POST", "https://github.com/login/oauth/access_token", strings.NewReader(form.Encode()))
	if err != nil {
		return empty, "", "configuration"
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var token struct {
		Error       string
		Scope       string
		AccessToken string `json:"access_token"`
	}
	if !githubLoginJSON(req, &token) {
		return empty, "", "exchange"
	}
	switch token.Error {
	case "incorrect_client_credentials", "redirect_uri_mismatch":
		return empty, "", "configuration"
	case "bad_verification_code":
		return empty, "", "expired"
	}
	if token.AccessToken == "" {
		return empty, "", "exchange"
	}
	if !hasRepoScope(token.Scope) {
		return empty, "", "scope"
	}
	req, err = http.NewRequestWithContext(r.Context(), "GET", githubAPIBaseURL+"/user", nil)
	if err != nil {
		return empty, "", "configuration"
	}
	req.Header.Set("Authorization", "Bearer "+token.AccessToken)
	var user struct {
		ID    int64
		Login string
	}
	if !githubLoginJSON(req, &user) {
		return empty, "", "profile"
	}
	c, err := githubAccount(user.ID, user.Login, token.AccessToken, target)
	if err == errGitHubAccountUnavailable {
		return empty, "", "account"
	}
	if err != nil {
		return empty, "", "storage"
	}
	return c, intent, ""
}

func hasRepoScope(value string) bool {
	for _, scope := range strings.Fields(strings.ReplaceAll(value, ",", " ")) {
		if scope == "repo" {
			return true
		}
	}
	return false
}

func githubLoginJSON(req *http.Request, out any) bool {
	req.Header.Set("Accept", "application/json")
	res, err := githubLoginClient.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	return res.StatusCode == 200 && json.NewDecoder(io.LimitReader(res.Body, 65536)).Decode(out) == nil
}
