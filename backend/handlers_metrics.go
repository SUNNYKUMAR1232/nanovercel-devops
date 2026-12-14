package main

import (
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func handleMetrics(w http.ResponseWriter, r *http.Request) {
	claims, _ := getRequestClaims(r)
	m := getSystemMetrics()
	tunnel := getCachedTunnelStatus()
	mu.RLock()
	projsSnapshot := make([]Project, 0, len(appState.Projects))
	for _, p := range appState.Projects {
		if tenantOwnsProject(claims, p) {
			projsSnapshot = append(projsSnapshot, p)
		}
	}
	rawDeps := visibleHistory(claims, projsSnapshot, appState.Deployments)
	repairs := make(map[string]*routingRepair)
	for _, p := range projsSnapshot {
		if claims.Role == "owner" && p.TenantID == claims.TenantID && needsRoutingRepair(p) {
			repairs[p.ID] = routingRepairLocked(p, time.Now().UTC())
		}
	}
	incs := append([]IncidentRecord(nil), appState.Incidents...)
	mainDomain, mainDomainSSL := getTenantMainDomainLocked(claims.TenantID)
	dnsAutoSnap := appState.DNSAuto
	groqSnap := appState.GroqAI
	ghSnap := GitHubConfig{TokenSet: len(appState.GitHubLinks[githubKey(claims)].Encrypted) > 0}
	mu.RUnlock()

	healthSnaps := checkAllProjectsHealth(projsSnapshot)

	type ProjectStatus struct {
		RoutingRepair *routingRepair `json:"routingRepair,omitempty"`
		Project
		ServiceState  string `json:"serviceState"`
		HTTPCode      int    `json:"httpCode"`
		LatencyMs     int64  `json:"latencyMs"`
		PublicURL     string `json:"publicUrl"`
		PathURL       string `json:"pathUrl"`
		EffectiveHost string `json:"effectiveHost"`
		IsPrimary     bool   `json:"isPrimary"`
	}
	list := make([]ProjectStatus, 0, len(projsSnapshot))
	baseTunnel := strings.TrimRight(tunnel.PublicURL, "/")
	for idx, p := range projsSnapshot {
		h := healthSnaps[idx]
		isPrimary := idx == 0
		pathUrl := ""
		if isValidDomain(mainDomain) {
			scheme := "http"
			if mainDomainSSL {
				scheme = "https"
			}
			pathUrl = fmt.Sprintf("%s://%s/app/%s/", scheme, mainDomain, p.ID)
		} else if baseTunnel != "" {
			pathUrl = fmt.Sprintf("%s/app/%s/", baseTunnel, p.ID)
		}
		pubUrl := pathUrl
		host, useSSL := effectiveProjectHost(p, mainDomain, mainDomainSSL)
		if isValidDomain(host) {
			pubUrl = projectOrigin(p, host, useSSL)
		} else if isPrimary && baseTunnel != "" {
			pubUrl = baseTunnel + "/"
		} else if pubUrl == "" {
			pubUrl = fmt.Sprintf("http://%s/app/%s/", publicIP, p.ID)
		}
		if projectPlacementMachineID(p) != "" {
			if !isValidDomain(host) {
				mu.RLock()
				machineIP := ""
				for _, machine := range appState.Machines {
					if machine.ID == projectPlacementMachineID(p) && machine.TenantID == p.TenantID {
						machineIP = machine.PublicIP
						break
					}
				}
				mu.RUnlock()
				if validMachinePublicIP(machineIP) && p.Port > 0 {
					pubUrl = fmt.Sprintf("http://%s", net.JoinHostPort(machineIP, strconv.Itoa(p.Port)))
				} else {
					pubUrl = ""
				}
			}
			pathUrl = pubUrl
		}
		p = redactProjectForClaims(p, claims)
		list = append(list, ProjectStatus{
			RoutingRepair: repairs[p.ID],
			Project:       p,
			ServiceState:  h.state,
			HTTPCode:      h.httpCode,
			LatencyMs:     h.latencyMs,
			PublicURL:     pubUrl,
			PathURL:       pathUrl,
			EffectiveHost: host,
			IsPrimary:     isPrimary,
		})
	}

	// Strip bulky build logs from /api/metrics; clients fetch full log on demand via /api/deployments/log
	depsSummary := make([]DeploymentRecord, len(rawDeps))
	for i, d := range rawDeps {
		d.Log = ""
		depsSummary[i] = d
	}
	rootCheck, wildCheck := getCachedMainDomainDNS(mainDomain)

	writeJSON(w, 200, map[string]any{
		"metrics":            m,
		"history":            getHistory(),
		"projects":           list,
		"deployments":        depsSummary,
		"incidents":          incs,
		"postgres":           getCachedPostgresOverview(),
		"diskBreakdown":      getCachedDiskBreakdown(),
		"tunnel":             tunnel,
		"mainDomain":         mainDomain,
		"mainDomainSsl":      mainDomainSSL,
		"mainDomainRoot":     rootCheck,
		"mainDomainWildcard": wildCheck,
		"security":           getSecuritySnapshot(),
		"dnsAuto":            dnsAutoSnap,
		"groqAi":             groqSnap,
		"github":             ghSnap,
	})
}
