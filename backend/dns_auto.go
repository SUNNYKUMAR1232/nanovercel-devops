package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

var dnsAutoTokenFile = envOr("NANOVERCEL_DNS_TOKEN_FILE", "/var/lib/nanovercel/dns_api_token")

func defaultDNSAutoConfig() DNSAutoConfig {
	return DNSAutoConfig{
		Provider:       "dnsexit",
		CreateWildcard: true,
		AutoSyncApps:   true,
	}
}

func normalizeDNSAutoConfig(cfg *DNSAutoConfig) {
	p := strings.ToLower(strings.TrimSpace(cfg.Provider))
	if p != "cloudflare" {
		p = "dnsexit"
	}
	cfg.Provider = p
	cfg.ZoneOrDomain = strings.TrimSpace(cfg.ZoneOrDomain)
	if _, err := os.Stat(dnsAutoTokenFile); err == nil {
		cfg.TokenSet = true
	}
}

func readDNSAutoToken() string {
	b, err := os.ReadFile(dnsAutoTokenFile)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func dnsexitUpsertA(apiKey, domain, name, ip string) error {
	payload := map[string]any{
		"apikey": apiKey,
		"domain": domain,
		"add": map[string]any{
			"type":      "A",
			"name":      name,
			"content":   ip,
			"ttl":       60,
			"overwrite": true,
		},
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 12 * time.Second}
	resp, err := client.Post("https://api.dnsexit.com/dns/", "application/json", bytes.NewReader(b))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	var res struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		if resp.StatusCode >= 300 {
			return fmt.Errorf("DNSExit HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
		}
		return nil
	}
	if res.Code != 0 {
		return fmt.Errorf("DNSExit error (%d): %s", res.Code, res.Message)
	}
	return nil
}

func dnsexitDeleteA(apiKey, domain, name string) error {
	payload := map[string]any{
		"apikey": apiKey,
		"domain": domain,
		"delete": map[string]any{
			"type": "A",
			"name": name,
		},
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 12 * time.Second}
	resp, err := client.Post("https://api.dnsexit.com/dns/", "application/json", bytes.NewReader(b))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return nil
}

func cfDNSUpsertA(token, zoneID, fqdn, ip string, proxied bool) error {
	listURL := fmt.Sprintf("https://api.cloudflare.com/client/v4/zones/%s/dns_records?type=A&name=%s", zoneID, fqdn)
	code, parsed, err := cfAPIRequest(http.MethodGet, listURL, token, nil)
	if err != nil {
		return err
	}
	if code >= 300 {
		return fmt.Errorf("Cloudflare DNS lookup failed (HTTP %d)", code)
	}
	recordID := ""
	if arr, ok := parsed["result"].([]any); ok && len(arr) > 0 {
		if first, ok := arr[0].(map[string]any); ok {
			if id, ok := first["id"].(string); ok {
				recordID = id
			}
		}
	}
	body := map[string]any{
		"type":    "A",
		"name":    fqdn,
		"content": ip,
		"ttl":     60,
		"proxied": proxied,
	}
	if recordID != "" {
		putURL := fmt.Sprintf("https://api.cloudflare.com/client/v4/zones/%s/dns_records/%s", zoneID, recordID)
		c, _, err := cfAPIRequest(http.MethodPut, putURL, token, body)
		if err != nil {
			return err
		}
		if c >= 300 {
			return fmt.Errorf("Cloudflare DNS update failed (HTTP %d)", c)
		}
		return nil
	}
	postURL := fmt.Sprintf("https://api.cloudflare.com/client/v4/zones/%s/dns_records", zoneID)
	c, _, err := cfAPIRequest(http.MethodPost, postURL, token, body)
	if err != nil {
		return err
	}
	if c >= 300 {
		return fmt.Errorf("Cloudflare DNS create failed (HTTP %d)", c)
	}
	return nil
}

func cfDNSDeleteA(token, zoneID, fqdn string) error {
	listURL := fmt.Sprintf("https://api.cloudflare.com/client/v4/zones/%s/dns_records?type=A&name=%s", zoneID, fqdn)
	code, parsed, err := cfAPIRequest(http.MethodGet, listURL, token, nil)
	if err != nil || code >= 300 {
		return err
	}
	if arr, ok := parsed["result"].([]any); ok {
		for _, item := range arr {
			if rec, ok := item.(map[string]any); ok {
				if id, ok := rec["id"].(string); ok && id != "" {
					delURL := fmt.Sprintf("https://api.cloudflare.com/client/v4/zones/%s/dns_records/%s", zoneID, id)
					_, _, _ = cfAPIRequest(http.MethodDelete, delURL, token, nil)
				}
			}
		}
	}
	return nil
}

func upsertAutoSubdomain(subLabel, rootDomain string, cfg DNSAutoConfig, token string) error {
	return upsertAutoSubdomainToIP(subLabel, rootDomain, cfg, token, publicIP)
}

func upsertAutoSubdomainToIP(subLabel, rootDomain string, cfg DNSAutoConfig, token, targetIP string) error {
	if !validMachinePublicIP(targetIP) {
		return fmt.Errorf("a valid public IP is required for DNS provisioning")
	}
	if cfg.Provider == "cloudflare" {
		zoneID := cfg.ZoneOrDomain
		if zoneID == "" {
			mu.RLock()
			zoneID = appState.Security.CFZoneID
			mu.RUnlock()
		}
		if zoneID == "" {
			return fmt.Errorf("Cloudflare Zone ID is required")
		}
		fqdn := rootDomain
		if subLabel != "" && subLabel != "@" {
			fqdn = subLabel + "." + rootDomain
		}
		return cfDNSUpsertA(token, zoneID, fqdn, targetIP, cfg.Proxied)
	}
	zoneDomain := rootDomain
	if cfg.ZoneOrDomain != "" && strings.Contains(cfg.ZoneOrDomain, ".") {
		zoneDomain = sanitizeDomain(cfg.ZoneOrDomain)
	}
	return dnsexitUpsertA(token, zoneDomain, subLabel, targetIP)
}

func projectDeploymentIP(project Project) string {
	machineID := projectPlacementMachineID(project)
	if machineID == "" {
		return publicIP
	}
	mu.RLock()
	defer mu.RUnlock()
	for _, machine := range appState.Machines {
		if machine.ID == machineID && machine.TenantID == project.TenantID {
			return machine.PublicIP
		}
	}
	return ""
}

func upsertManagedProjectDomain(domain, rootDomain, targetIP string, cfg DNSAutoConfig, token string) error {
	cleanDomain := sanitizeDomain(domain)
	if !isValidDomain(cleanDomain) || !validMachinePublicIP(targetIP) {
		return fmt.Errorf("valid domain and public IP are required")
	}
	if cfg.Provider == "cloudflare" {
		zoneID := cfg.ZoneOrDomain
		if zoneID == "" {
			mu.RLock()
			zoneID = appState.Security.CFZoneID
			mu.RUnlock()
		}
		if zoneID == "" {
			return fmt.Errorf("Cloudflare Zone ID is required")
		}
		return cfDNSUpsertA(token, zoneID, cleanDomain, targetIP, cfg.Proxied)
	}
	zone := sanitizeDomain(cfg.ZoneOrDomain)
	if !isValidDomain(zone) {
		zone = sanitizeDomain(rootDomain)
	}
	name := "@"
	if cleanDomain != zone {
		suffix := "." + zone
		if !strings.HasSuffix(cleanDomain, suffix) {
			return fmt.Errorf("domain %s is outside the configured DNS zone %s", cleanDomain, zone)
		}
		name = strings.TrimSuffix(cleanDomain, suffix)
	}
	return dnsexitUpsertA(token, zone, name, targetIP)
}

// Only create automatic records in the zone managed by this DNS provider.
func managedAutoSubdomain(p Project, root string) bool {
	if !autoSubdomainEnabled(p) || p.DeletedAt != "" || p.ID == "" {
		return false
	}
	mu.RLock()
	domain, _ := getTenantMainDomainLocked(p.TenantID)
	mu.RUnlock()
	return domain == root && isValidDomain(root)
}

func syncAllAutoDNS() (int, error) {
	mu.RLock()
	cfg := appState.DNSAuto
	md := sanitizeDomain(appState.MainDomain)
	projs := append([]Project(nil), appState.Projects...)
	mu.RUnlock()

	if !cfg.Enabled {
		return 0, nil
	}
	token := readDNSAutoToken()
	if token == "" {
		return 0, fmt.Errorf("DNS provider API key/token not configured")
	}
	if !isValidDomain(md) {
		return 0, fmt.Errorf("Main Root Domain must be set first")
	}

	synced := 0
	var errs []string
	if cfg.CreateWildcard {
		if err := upsertAutoSubdomain("*", md, cfg, token); err != nil {
			errs = append(errs, "*: "+err.Error())
		} else {
			synced++
		}
	}
	if cfg.AutoSyncApps {
		for _, p := range projs {
			if p.ID == "" || p.DeletedAt != "" {
				continue
			}
			targetIP := projectDeploymentIP(p)
			if managedAutoSubdomain(p, md) {
				if err := upsertAutoSubdomainToIP(p.dnsLabel(), md, cfg, token, targetIP); err != nil {
					errs = append(errs, p.ID+": "+err.Error())
				} else {
					synced++
				}
			}
			if explicit := sanitizeDomain(p.Host); isValidDomain(explicit) && explicit != md {
				if err := upsertManagedProjectDomain(explicit, md, targetIP, cfg, token); err != nil {
					errs = append(errs, explicit+": "+err.Error())
				} else {
					synced++
				}
			}
		}
	}

	status := fmt.Sprintf("synced %d records -> %s", synced, publicIP)
	if len(errs) > 0 {
		status = "partial/error: " + strings.Join(errs, "; ")
	}
	mu.Lock()
	appState.DNSAuto.LastSyncAt = time.Now().UTC().Format(time.RFC3339)
	appState.DNSAuto.LastSyncStatus = status
	_ = saveStateLocked()
	mu.Unlock()
	invalidateMainDomainCache()

	if len(errs) > 0 {
		return synced, fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	return synced, nil
}

func autoProvisionProjectDNS(projectID string) {
	mu.RLock()
	cfg := appState.DNSAuto
	md := sanitizeDomain(appState.MainDomain)
	var project *Project
	for i := range appState.Projects {
		if appState.Projects[i].ID == projectID {
			cp := appState.Projects[i]
			project = &cp
			break
		}
	}
	mu.RUnlock()
	if !cfg.Enabled || !cfg.AutoSyncApps || !isValidDomain(md) || projectID == "" || project == nil || project.DeletedAt != "" {
		return
	}
	token := readDNSAutoToken()
	if token == "" {
		return
	}
	targetIP := projectDeploymentIP(*project)
	var err error
	domain := project.dnsLabel() + "." + md
	if managedAutoSubdomain(*project, md) {
		err = upsertAutoSubdomainToIP(project.dnsLabel(), md, cfg, token, targetIP)
	} else {
		domain = sanitizeDomain(project.Host)
		if !isValidDomain(domain) || domain == md {
			return
		}
	}
	if err == nil {
		if explicit := sanitizeDomain(project.Host); isValidDomain(explicit) && explicit != md {
			err = upsertManagedProjectDomain(explicit, md, targetIP, cfg, token)
		}
	}
	mu.Lock()
	appState.DNSAuto.LastSyncAt = time.Now().UTC().Format(time.RFC3339)
	if err != nil {
		appState.DNSAuto.LastSyncStatus = "error (" + projectID + "): " + err.Error()
	} else {
		appState.DNSAuto.LastSyncStatus = fmt.Sprintf("auto-created %s -> %s", domain, targetIP)
	}
	_ = saveStateLocked()
	mu.Unlock()
	invalidateMainDomainCache()
}

func syncMachineProjectDNS(machineID string) {
	mu.RLock()
	projectIDs := make([]string, 0)
	for _, project := range appState.Projects {
		if projectPlacementMachineID(project) == machineID {
			projectIDs = append(projectIDs, project.ID)
		}
	}
	mu.RUnlock()
	for _, projectID := range projectIDs {
		autoProvisionProjectDNS(projectID)
	}
}

func autoDeleteProjectDNS(projectID string) {
	mu.RLock()
	cfg := appState.DNSAuto
	md := sanitizeDomain(appState.MainDomain)
	cfZone := appState.Security.CFZoneID
	mu.RUnlock()
	if !cfg.Enabled || !cfg.AutoSyncApps || !isValidDomain(md) || projectID == "" {
		return
	}
	token := readDNSAutoToken()
	if token == "" {
		return
	}
	if cfg.Provider == "cloudflare" {
		z := cfg.ZoneOrDomain
		if z == "" {
			z = cfZone
		}
		if z != "" {
			_ = cfDNSDeleteA(token, z, projectID+"."+md)
		}
		return
	}
	zoneDomain := md
	if cfg.ZoneOrDomain != "" && strings.Contains(cfg.ZoneOrDomain, ".") {
		zoneDomain = sanitizeDomain(cfg.ZoneOrDomain)
	}
	_ = dnsexitDeleteA(token, zoneDomain, projectID)
}

func handleAutoDNS(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		mu.RLock()
		cfg := appState.DNSAuto
		mu.RUnlock()
		normalizeDNSAutoConfig(&cfg)
		writeJSON(w, http.StatusOK, map[string]any{"dnsAuto": cfg})

	case http.MethodPost:
		var body struct {
			Enabled        *bool   `json:"enabled"`
			Provider       *string `json:"provider"`
			ApiToken       string  `json:"apiToken"`
			ZoneOrDomain   *string `json:"zoneOrDomain"`
			CreateWildcard *bool   `json:"createWildcard"`
			AutoSyncApps   *bool   `json:"autoSyncApps"`
			Proxied        *bool   `json:"proxied"`
			SyncNow        bool    `json:"syncNow"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
			return
		}

		if tok := strings.TrimSpace(body.ApiToken); tok != "" {
			if err := os.WriteFile(dnsAutoTokenFile, []byte(tok), 0o600); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to store DNS API token: " + err.Error()})
				return
			}
		}

		mu.Lock()
		cfg := appState.DNSAuto
		if body.Enabled != nil {
			cfg.Enabled = *body.Enabled
		}
		if body.Provider != nil {
			cfg.Provider = *body.Provider
		}
		if body.ZoneOrDomain != nil {
			cfg.ZoneOrDomain = *body.ZoneOrDomain
		}
		if body.CreateWildcard != nil {
			cfg.CreateWildcard = *body.CreateWildcard
		}
		if body.AutoSyncApps != nil {
			cfg.AutoSyncApps = *body.AutoSyncApps
		}
		if body.Proxied != nil {
			cfg.Proxied = *body.Proxied
		}
		normalizeDNSAutoConfig(&cfg)
		appState.DNSAuto = cfg
		if err := saveStateLocked(); err != nil {
			mu.Unlock()
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		mu.Unlock()

		synced := 0
		var syncErr string
		if body.SyncNow && cfg.Enabled {
			n, err := syncAllAutoDNS()
			synced = n
			if err != nil {
				syncErr = err.Error()
			}
		}

		mu.RLock()
		latest := appState.DNSAuto
		mu.RUnlock()
		if syncErr != "" {
			writeJSON(w, http.StatusBadGateway, map[string]any{
				"error":   syncErr,
				"synced":  synced,
				"dnsAuto": latest,
			})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"synced":  synced,
			"dnsAuto": latest,
		})

	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}
