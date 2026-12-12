package main

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"
)

type serviceReport struct {
	Services map[string]string `json:"services"`
	Updated  string            `json:"updated"`
	Offline  bool              `json:"offline"`
}

var hostInventory struct {
	sync.Mutex
	report  serviceReport
	expires time.Time
}

func hostServices(ctx context.Context) (serviceReport, error) {
	hostInventory.Lock()
	defer hostInventory.Unlock()
	if time.Now().Before(hostInventory.expires) {
		return hostInventory.report, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	services, err := platformServices(ctx)
	if err != nil {
		return serviceReport{}, err
	}
	// The standalone control plane may not be registered with the OS service manager.
	if _, ok := services["nanovercel.service"]; !ok {
		services["NanoVercel Control Plane"] = "running"
	}
	hostInventory.report = serviceReport{Services: services, Updated: time.Now().UTC().Format(time.RFC3339)}
	hostInventory.expires = time.Now().Add(10 * time.Second)
	return hostInventory.report, nil
}

func handleMachineServices(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	claims, ok := getRequestClaims(r)
	if !ok {
		w.WriteHeader(401)
		return
	}
	id := r.URL.Query().Get("id")
	if id == "__host__" {
		if claims.TenantID != "default" {
			w.WriteHeader(403)
			return
		}
		report, err := hostServices(r.Context())
		if err != nil {
			w.WriteHeader(503)
			return
		}
		writeJSON(w, 200, report)
		return
	}
	mu.RLock()
	for _, m := range appState.Machines {
		if m.ID == id && (claims.TenantID == "default" || claims.TenantID == m.TenantID) {
			report := serviceReport{Services: m.ServiceStatuses, Updated: m.ServicesUpdated, Offline: !isMachineOnline(m, time.Now())}
			mu.RUnlock()
			writeJSON(w, 200, report)
			return
		}
	}
	mu.RUnlock()
	w.WriteHeader(404)
}

func validServiceReport(services map[string]string) bool {
	if len(services) > 8192 {
		return false
	}
	for name, status := range services {
		if name == "" || len(name) > 255 || status == "" || len(status) > 48 || strings.ContainsAny(name+status, "\r\n\x00") {
			return false
		}
	}
	return true
}
