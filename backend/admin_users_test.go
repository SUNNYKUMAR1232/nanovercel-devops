package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUserDirectoryAndConsent(t *testing.T) {
	setDemoTestState(t, State{Users: []TenantUser{
		{ID: "one", TenantID: "a", Email: "test@example.org", PasswordHash: "private-hash"},
		{ID: "two", TenantID: "b", Email: "github:22", GitHubLogin: "two"},
		{ID: "demo", Role: "demo", TenantID: "demo"},
	}})
	user := SessionClaims{UserID: "one", TenantID: "a", Role: "owner", Email: "test@example.org"}
	admin := SessionClaims{UserID: "admin", TenantID: "default", Role: "owner", Email: "admin"}
	request := func(c SessionClaims, method, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/", strings.NewReader(body))
		if c.UserID != "" {
			r.AddCookie(&http.Cookie{Name: "nv_session", Value: signTenantSession(c)})
		}
		w := httptest.NewRecorder()
		if method == "GET" {
			requireSuperAdmin(handleAdminUsers)(w, r)
		} else {
			requireAuth(handleMarketing)(w, r)
		}
		return w
	}
	for _, c := range []SessionClaims{{}, user, {UserID: "member", TenantID: "default", Role: "member"}} {
		if w := request(c, "GET", ""); w.Code != 401 && w.Code != 403 {
			t.Fatal(w.Code)
		}
	}
	recordLogin(user, "Password")
	recordLogin(user, "GitHub")
	for _, enabled := range []bool{false, true, false} {
		body, _ := json.Marshal(map[string]any{"enabled": enabled, "userId": "two"})
		if w := request(user, "PUT", string(body)); w.Code != 200 {
			t.Fatal(w.Code)
		}
		w := request(admin, "GET", "")
		if w.Code != 200 || strings.Contains(w.Body.String(), "private-hash") || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("Unexpected directory response")
		}
		var data struct {
			Users []struct {
				Email, OptInAt, Method, LastLoginAt string
				Logins                              int
			}
		}
		if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil || len(data.Users) != 2 {
			t.Fatal("Unexpected user list")
		}
		u := data.Users[0]
		if (u.OptInAt != "") != enabled || u.Logins != 2 || u.Method != "GitHub" || u.LastLoginAt == "" || data.Users[1].Email != "" || data.Users[1].OptInAt != "" {
			t.Fatal("Incorrect user details")
		}
	}
}

func TestRegistrationMarketingChoice(t *testing.T) {
	setDemoTestState(t, State{})
	for _, suffix := range []string{"", `,"marketingOptIn":true`} {
		email := "first@example.org"
		if suffix != "" {
			email = "second@example.org"
		}
		r := httptest.NewRequest("POST", "/api/auth/register", strings.NewReader(`{"email":"`+email+`","password":"registration-test-only"`+suffix+`}`))
		w := httptest.NewRecorder()
		handleRegister(w, r)
		if w.Code != 201 {
			t.Fatalf("register: %d", w.Code)
		}
		u := appState.Users[len(appState.Users)-1]
		if (u.MarketingOptInAt != "") != (suffix != "") || u.LoginCount != 1 || u.LastLoginAt == "" {
			t.Fatal("Incorrect registration tracking")
		}
	}
}
