package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTrafficWindow(t *testing.T) {
	old := stateFile
	defer func() { stateFile = old }()
	stateFile = filepath.Join(t.TempDir(), "state.json")
	now := time.Date(2026, 1, 5, 12, 0, 0, 0, time.UTC)
	for _, offset := range []int64{-8 * 86400, -86400, -2000, -1800, 0} {
		if err := storeVisit("a", visit{At: now.Unix() + offset, Visitor: "one", Path: "/test", Browser: "Chrome"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := storeVisit("a", visit{At: now.Unix(), Visitor: "one", Event: "submit"}); err != nil {
		t.Fatal(err)
	}
	got, err := readTraffic("a", now)
	if err != nil || got.Visitors != 1 || got.Daily[5] != 1 || got.Daily[6] != 3 || got.Pageviews != 4 || got.Sessions != 3 || got.Bounces != 2 || got.Seconds != 200 || got.Events["submit"] != 1 || got.Today[11] != 2 || got.Yesterday[12] != 1 || got.Heat[0][6] != 1 {
		t.Fatalf("wrong report %+v %v", got, err)
	}
	other, err := readTraffic("b", now)
	if err != nil || other.Pageviews != 0 {
		t.Fatal("scope isolation failed")
	}
}

func TestAnalyticsRoutes(t *testing.T) {
	old, projects := stateFile, appState.Projects
	defer func() { stateFile = old; appState.Projects = projects }()
	stateFile = filepath.Join(t.TempDir(), "state.json")
	appState.Projects = []Project{{ID: "site", Host: "site.example.com", TenantID: "one"}}
	mux := http.NewServeMux()
	registerAnalytics(mux)
	request := func(method, host, path, tenant string) int {
		r := httptest.NewRequest(method, "https://"+host+"/api/analytics"+path, strings.NewReader(`{"visitor":"`+randomHex(16)+`","path":"/pricing?private=1#part","referrer":"https://example.org/path"}`))
		if tenant == "default" {
			r.AddCookie(&http.Cookie{Name: "nv_session", Value: signTenantSession(SessionClaims{UserID: "admin", TenantID: "default", Role: "owner"})})
		} else if tenant != "" {
			r.AddCookie(&http.Cookie{Name: "nv_session", Value: signTenantSession(SessionClaims{TenantID: tenant, UserID: "test"})})
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w.Code
	}
	if request("GET", "localhost", "", "") != 401 || request("POST", "localhost", "/event", "") != 403 {
		t.Fatal("missing authentication")
	}
	if request("GET", "localhost", "", "one") != 404 || request("POST", "localhost", "/event", "one") != 403 {
		t.Fatal("an explicit project is required")
	}
	const control = "?project=__control_plane__"
	if request("POST", "localhost", "/event"+control, "") != 403 || request("GET", "localhost", control, "") != 401 {
		t.Fatal("anonymous control plane access")
	}
	if request("POST", "localhost", "/event"+control, "one") != 403 || request("GET", "localhost", control, "one") != 404 {
		t.Fatal("workspace accessed control plane traffic")
	}
	if request("POST", "localhost", "/event"+control, "default") != 204 || request("GET", "localhost", control, "default") != 200 {
		t.Fatal("control plane tracking")
	}
	for scope, want := range map[string]int{"dashboard:default": 1, "dashboard:one": 0, "dashboard:two": 0, "project:one:site": 0} {
		result, err := readTraffic(scope, time.Now())
		if err != nil || result.Pageviews != want {
			t.Fatalf("unexpected count for %s", scope)
		}
	}
	if request("POST", "other.example.com", "/event?project=site", "") != 403 {
		t.Fatal("accepted unrelated host")
	}
	if request("POST", "site.example.com", "/event?project=site", "") != 204 {
		t.Fatal("project collection failed")
	}
	if request("GET", "localhost", "?project=site", "two") != 404 || request("GET", "localhost", "?project=site", "one") != 200 {
		t.Fatal("project access")
	}
	got, err := readTraffic("project:one:site", time.Now())
	if err != nil || got.Pages["/pricing"] != 1 || got.Referrers["example.org"] != 1 {
		t.Fatal("path or referrer not sanitized")
	}
}

func TestOverviewTrafficIsolation(t *testing.T) {
	old, projects := stateFile, appState.Projects
	defer func() { stateFile = old; appState.Projects = projects }()
	stateFile = filepath.Join(t.TempDir(), "state.json")
	appState.Projects = []Project{{ID: "mine", TenantID: "one"}, {ID: "foreign", TenantID: "two"}, {ID: "deleted", TenantID: "one", DeletedAt: "removed"}}
	for _, scope := range []string{"dashboard:one", "project:one:mine", "project:two:foreign"} {
		if err := storeVisit(scope, visit{At: time.Now().Unix(), Visitor: "v", Path: "/private"}); err != nil {
			t.Fatal(err)
		}
	}
	r := httptest.NewRequest("GET", "/api/analytics/overview", nil)
	r.AddCookie(&http.Cookie{Name: "nv_session", Value: signTenantSession(SessionClaims{TenantID: "one", UserID: "test"})})
	w := httptest.NewRecorder()
	overviewTraffic(w, r)
	var result struct{ Projects map[string]projectTraffic }
	if json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result.Projects) != 1 || result.Projects["mine"].Pageviews != 1 || strings.Contains(w.Body.String(), "/private") {
		t.Fatal("overview must only include totals from accessible projects")
	}
}

func TestLivePresence(t *testing.T) {
	prev := stateFile
	defer func() { stateFile = prev }()
	stateFile = filepath.Join(t.TempDir(), "state.json")
	scope := "dashboard:default"
	previous := presence.scopes[scope]
	delete(presence.scopes, scope)
	defer func() { presence.scopes[scope] = previous }()
	id := randomHex(16)
	for _, visitor := range []string{id, id, randomHex(16)} {
		r := httptest.NewRequest("POST", "/api/analytics/event?project=__control_plane__", strings.NewReader(`{"visitor":"`+visitor+`","path":"/","heartbeat":true}`))
		r.AddCookie(&http.Cookie{Name: "nv_session", Value: signTenantSession(SessionClaims{TenantID: "default", UserID: "admin", Role: "owner"})})
		w := httptest.NewRecorder()
		collectVisit(w, r)
		if w.Code != 204 {
			t.Fatal(w.Code)
		}
	}
	now := time.Now()
	got, err := readTraffic(scope, now)
	if err != nil || got.Live != 2 || got.Pageviews != 0 || got.Sessions != 0 || len(got.Events) != 0 {
		t.Fatal(got, err)
	}
	if liveVisitors(scope+"-other", "", now.Unix()) != 0 || liveVisitors(scope, "", now.Unix()+60) != 0 {
		t.Fatal("scope or expiry failed")
	}
}
