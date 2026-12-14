package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMachineServiceVisibility(t *testing.T) {
	old := appState.Machines
	defer func() { appState.Machines = old }()
	appState.Machines = []Machine{{ID: "node", TenantID: "one", ServiceStatuses: map[string]string{"web.service": "running"}}}
	for _, tc := range []struct {
		tenant, id string
		code       int
	}{
		{"", "node", 401}, {"two", "node", 404}, {"one", "node", 200}, {"default", "node", 404}, {"default", "__host__", 403}, {"one", "__host__", 403},
	} {
		r := httptest.NewRequest("GET", "/api/machines/services?id="+tc.id, nil)
		if tc.tenant != "" {
			r.AddCookie(&http.Cookie{Name: "nv_session", Value: signTenantSession(SessionClaims{UserID: "test", TenantID: tc.tenant})})
		}
		w := httptest.NewRecorder()
		handleMachineServices(w, r)
		if w.Code != tc.code || strings.Contains(w.Body.String(), "web.service") != (tc.code == 200) {
			t.Fatalf("invalid service visibility for %v", tc)
		}
	}
}
