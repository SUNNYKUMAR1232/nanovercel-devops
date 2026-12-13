package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// A repair can only adopt the configured machine after a failed deployment.
// A different active machine may be serving a deliberate rollback.
func needsRoutingRepair(p Project) bool {
	return p.Stack == "compose" && p.DeletedAt == "" && p.LastStatus == "failed" && p.MachineID != "" && p.ActiveMachineID != "" && p.ActiveMachineID != p.MachineID && p.Port >= 1024 && p.Port <= 65535
}

type routingRepair struct {
	ProjectID    string `json:"projectId"`
	From         string `json:"from"`
	To           string `json:"to"`
	Host         string `json:"host"`
	Port         int    `json:"port"`
	DeploymentID string `json:"deploymentId"`
	Blocked      string `json:"blocked,omitempty"`
}

// Called under mu for both preview and confirmation.
func routingRepairLocked(p Project, now time.Time) *routingRepair {
	if !needsRoutingRepair(p) {
		return nil
	}
	root, tls := getTenantMainDomainLocked(p.TenantID)
	host, _ := effectiveProjectHost(p, root, tls)
	if !isValidDomain(host) {
		return nil
	}
	plan := &routingRepair{ProjectID: p.ID, From: p.ActiveMachineID, To: p.MachineID, Host: host, Port: p.Port}
	var latest *DeploymentRecord
	for i := range appState.Deployments {
		d := &appState.Deployments[i]
		if d.ProjectID != p.ID {
			continue
		}
		if d.Status == "queued" || d.Status == "running" || d.Status == "building" {
			return nil
		}
		if latest == nil && d.MachineAction == "" {
			latest = d
		}
	}
	if latest == nil || latest.MachineID != p.MachineID || latest.Status != "failed" || latest.PreviousMachineID != p.ActiveMachineID {
		return nil
	}
	plan.DeploymentID = latest.ID
	plan.Blocked = "Target machine is offline or unavailable."
	for _, m := range appState.Machines {
		if m.ID != p.MachineID || m.TenantID != p.TenantID || m.Status == "removing" || !isMachineOnline(m, now) {
			continue
		}
		plan.Blocked = "Waiting for a successful health check on the target machine."
		c, ok := m.ProjectChecks[p.ID]
		finished, err := time.Parse(time.RFC3339, latest.FinishedAt)
		if ok && err == nil && !c.received.Before(finished) && !c.received.After(now) && now.Sub(c.received) <= 90*time.Second && c.matches(p) && c.Code >= 200 && c.Code < 400 {
			plan.Blocked = ""
		}
		break
	}
	return plan
}

func handleRoutingRepair(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "POST required"})
		return
	}
	claims, ok := getRequestClaims(r)
	if !ok || claims.Role != "owner" || claims.TenantID == "" {
		writeJSON(w, 403, map[string]string{"error": "Workspace owner access required"})
		return
	}
	var request routingRepair
	data := http.MaxBytesReader(w, r.Body, 4096)
	defer data.Close()
	body, err := io.ReadAll(data)
	if r.Header.Get("Content-Type") != "application/json" || err != nil || json.Unmarshal(body, &request) != nil || request.ProjectID == "" || len(request.ProjectID) > 63 || sanitizeProjectID(request.ProjectID) != request.ProjectID {
		writeJSON(w, 400, map[string]string{"error": "Invalid routing request"})
		return
	}
	mu.Lock()
	code, message := repairRoutingLocked(claims, request)
	mu.Unlock()
	if code != 200 {
		writeJSON(w, code, map[string]string{"error": message})
		return
	}
	go autoProvisionProjectDNS(request.ProjectID)
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func repairRoutingLocked(claims SessionClaims, request routingRepair) (int, string) {
	for i := range appState.Projects {
		p := &appState.Projects[i]
		if p.ID != request.ProjectID || p.DeletedAt != "" || !tenantOwnsProject(claims, *p) || p.TenantID != claims.TenantID {
			continue
		}
		plan := routingRepairLocked(*p, time.Now().UTC())
		if plan == nil || *plan != request || plan.Blocked != "" {
			return 409, "Routing or machine health changed. Refresh Projects and check the target."
		}
		for j := range appState.Deployments {
			d := &appState.Deployments[j]
			if d.ID != plan.DeploymentID || d.ProjectID != p.ID {
				continue
			}
			previousLog := d.Log
			p.ActiveMachineID = plan.To
			d.Log += fmt.Sprintf("\n%s Routing switched from %s to %s by workspace owner. No deployment ran.\n", time.Now().UTC().Format(time.RFC3339), plan.From, plan.To)
			if len(d.Log) > maxReplayBytes {
				d.Log = d.Log[len(d.Log)-maxReplayBytes:]
			}
			if saveStateLocked() != nil {
				p.ActiveMachineID = plan.From
				d.Log = previousLog
				return 500, "Could not save routing. No switch was made."
			}
			return 200, ""
		}
	}
	return 404, "Project not found"
}
