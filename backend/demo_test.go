package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func setDemoTestState(t *testing.T, state State) {
	t.Helper()
	mu.Lock()
	previousState, previousFile := appState, stateFile
	appState = state
	stateFile = filepath.Join(t.TempDir(), "state.json")
	mu.Unlock()
	t.Cleanup(func() {
		mu.Lock()
		appState, stateFile = previousState, previousFile
		mu.Unlock()
	})
}

func demoTestRequest(method, path string, body string) *http.Request {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.AddCookie(&http.Cookie{
		Name: "nv_session",
		Value: signTenantSession(SessionClaims{
			UserID: "demo-user", Email: demoAccountEmail, TenantID: demoTenantID, Role: "demo",
		}),
	})
	return request
}

func TestDemoMiddlewareBlocksLiveControlPlaneRoutes(t *testing.T) {
	setDemoTestState(t, State{
		Tenants: []Tenant{{ID: demoTenantID, Name: "Demo Workspace", Demo: true}},
		Users:   []TenantUser{{ID: "demo-user", Email: demoAccountEmail, TenantID: demoTenantID, Role: "demo"}},
	})
	handler := withDemoAccess(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	}))

	for _, path := range []string{
		"/api/terminal/exec", "/api/projects/action", "/api/machines",
		"/api/ai/chat", "/api/admin/secrets",
	} {
		blocked := httptest.NewRecorder()
		handler.ServeHTTP(blocked, demoTestRequest(http.MethodPost, path, `{}`))
		if blocked.Code != http.StatusForbidden {
			t.Fatalf("demo access to %s status = %d, want %d", path, blocked.Code, http.StatusForbidden)
		}
	}

	allowed := httptest.NewRecorder()
	handler.ServeHTTP(allowed, demoTestRequest(http.MethodGet, "/api/demo/overview", ""))
	if allowed.Code != http.StatusOK {
		t.Fatalf("demo overview status = %d, want %d", allowed.Code, http.StatusOK)
	}

	staticPage := httptest.NewRecorder()
	handler.ServeHTTP(staticPage, demoTestRequest(http.MethodGet, "/", ""))
	if staticPage.Code != http.StatusOK {
		t.Fatalf("demo static page status = %d, want %d", staticPage.Code, http.StatusOK)
	}
}

func TestDemoOverviewContainsOnlySyntheticMachineAndProjects(t *testing.T) {
	setDemoTestState(t, State{
		Tenants:  []Tenant{{ID: demoTenantID, Name: "Demo Workspace", Demo: true}},
		Users:    []TenantUser{{ID: "demo-user", Email: demoAccountEmail, TenantID: demoTenantID, Role: "demo"}},
		Projects: []Project{{ID: "real-project", Name: "Private Production Project", TenantID: "default"}},
	})
	recorder := httptest.NewRecorder()
	requireDemoAuth(handleDemoOverview).ServeHTTP(recorder, demoTestRequest(http.MethodGet, "/api/demo/overview", ""))
	if recorder.Code != http.StatusOK {
		t.Fatalf("demo overview status = %d: %s", recorder.Code, recorder.Body.String())
	}
	if recorder.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("demo overview cache policy = %q, want no-store", recorder.Header().Get("Cache-Control"))
	}
	if strings.Contains(recorder.Body.String(), "real-project") || strings.Contains(recorder.Body.String(), "Private Production Project") {
		t.Fatalf("demo overview exposed live project data: %s", recorder.Body.String())
	}
	var response struct {
		Projects []DemoProject `json:"projects"`
		Machine  struct {
			Status string `json:"status"`
		} `json:"machine"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Projects == nil || len(response.Projects) != 0 || response.Machine.Status != "simulated" {
		t.Fatalf("unexpected demo-only resources: %+v", response)
	}
}

func TestDemoProjectsAreCappedAndSeparateFromLiveProjects(t *testing.T) {
	setDemoTestState(t, State{
		Tenants: []Tenant{{ID: demoTenantID, Name: "Demo Workspace", Demo: true}},
		Users:   []TenantUser{{ID: "demo-user", Email: demoAccountEmail, TenantID: demoTenantID, Role: "demo"}},
		Projects: []Project{{
			ID: "live-project", TenantID: "default", Name: "Live Project",
		}},
	})
	handler := requireDemoAuth(handleDemoProjects)
	for i := 1; i <= demoProjectLimit; i++ {
		recorder := httptest.NewRecorder()
		body := `{"name":"Sample ` + string(rune('0'+i)) + `","stack":"node"}`
		handler.ServeHTTP(recorder, demoTestRequest(http.MethodPost, "/api/demo/projects", body))
		if recorder.Code != http.StatusCreated {
			t.Fatalf("create demo project %d status = %d: %s", i, recorder.Code, recorder.Body.String())
		}
	}
	limitRecorder := httptest.NewRecorder()
	handler.ServeHTTP(limitRecorder, demoTestRequest(http.MethodPost, "/api/demo/projects", `{"name":"Third","stack":"node"}`))
	if limitRecorder.Code != http.StatusConflict {
		t.Fatalf("third demo project status = %d, want %d", limitRecorder.Code, http.StatusConflict)
	}

	mu.RLock()
	defer mu.RUnlock()
	if len(appState.DemoProjects) != demoProjectLimit {
		t.Fatalf("demo project count = %d, want %d", len(appState.DemoProjects), demoProjectLimit)
	}
	if len(appState.Projects) != 1 || appState.Projects[0].ID != "live-project" {
		t.Fatalf("demo project creation changed live projects: %+v", appState.Projects)
	}
}

func TestDemoChatQuotaIsSharedAndPersistent(t *testing.T) {
	setDemoTestState(t, State{})
	for i := 0; i < demoChatDailyLimit; i++ {
		used, status, err := reserveDemoChatMessage()
		if err != nil || status != http.StatusOK || used != i+1 {
			t.Fatalf("reserve message %d = (%d, %d, %v)", i+1, used, status, err)
		}
	}
	used, status, err := reserveDemoChatMessage()
	if err == nil || status != http.StatusTooManyRequests || used != demoChatDailyLimit {
		t.Fatalf("message after limit = (%d, %d, %v), want shared 429 limit", used, status, err)
	}
	mu.RLock()
	defer mu.RUnlock()
	if appState.DemoChatCount != demoChatDailyLimit {
		t.Fatalf("persisted demo chat count = %d, want %d", appState.DemoChatCount, demoChatDailyLimit)
	}
}

func TestAdminDemoAccountCredentialsAreShownOnceAndRotationRevokesOldSession(t *testing.T) {
	setDemoTestState(t, State{})
	handler := requireSuperAdmin(handleAdminDemoAccount)
	adminRequest := func() *http.Request {
		request := httptest.NewRequest(http.MethodPost, "/api/admin/demo-account", strings.NewReader(`{}`))
		request.AddCookie(&http.Cookie{
			Name:  "nv_session",
			Value: signTenantSession(SessionClaims{UserID: "admin", TenantID: "default", Role: "owner"}),
		})
		return request
	}
	createRecorder := httptest.NewRecorder()
	handler.ServeHTTP(createRecorder, adminRequest())
	if createRecorder.Code != http.StatusOK {
		t.Fatalf("create demo account status = %d: %s", createRecorder.Code, createRecorder.Body.String())
	}
	if createRecorder.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("demo credentials cache policy = %q, want no-store", createRecorder.Header().Get("Cache-Control"))
	}
	var credentials struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := json.Unmarshal(createRecorder.Body.Bytes(), &credentials); err != nil {
		t.Fatal(err)
	}
	if credentials.Email != demoAccountEmail || credentials.Password == "" {
		t.Fatalf("unexpected demo credentials response: %+v", credentials)
	}
	mu.RLock()
	oldUser := appState.Users[0]
	mu.RUnlock()
	if oldUser.PasswordHash == credentials.Password || oldUser.Salt == "" || hashPassword(credentials.Password, oldUser.Salt) != oldUser.PasswordHash {
		t.Fatal("demo password was not stored as a hash")
	}
	oldClaims := SessionClaims{UserID: oldUser.ID, Email: oldUser.Email, TenantID: oldUser.TenantID, Role: oldUser.Role}
	if !activeDemoSession(oldClaims) {
		t.Fatal("new demo session is not active")
	}

	rotateRecorder := httptest.NewRecorder()
	handler.ServeHTTP(rotateRecorder, adminRequest())
	if rotateRecorder.Code != http.StatusOK {
		t.Fatalf("rotate demo account status = %d: %s", rotateRecorder.Code, rotateRecorder.Body.String())
	}
	if activeDemoSession(oldClaims) {
		t.Fatal("rotating the password did not revoke the previous demo session")
	}
}
