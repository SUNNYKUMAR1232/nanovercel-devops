package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

var domainLabelRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?$`)

type DomainCheckResult struct {
	Domain       string   `json:"domain"`
	Valid        bool     `json:"valid"`
	Ec2IP        string   `json:"ec2Ip"`
	ResolvedIPs  []string `json:"resolvedIps"`
	CNAME        string   `json:"cname"`
	Nameservers  []string `json:"nameservers"`
	PointsToEC2  bool     `json:"pointsToEc2"`
	IsCloudflare bool     `json:"isCloudflare"`
	Status       string   `json:"status"` // ready_direct | ready_cloudflare | missing_dns | mismatch | invalid
	Message      string   `json:"message"`
}

func sanitizeDomain(raw string) string {
	d := strings.TrimSpace(strings.ToLower(raw))
	d = strings.TrimPrefix(d, "https://")
	d = strings.TrimPrefix(d, "http://")
	if idx := strings.IndexAny(d, "/?# "); idx != -1 {
		d = d[:idx]
	}
	if idx := strings.Index(d, ":"); idx != -1 {
		d = d[:idx]
	}
	d = strings.Trim(d, ".")
	return d
}

func isValidDomain(d string) bool {
	if d == "" || len(d) > 253 || !strings.Contains(d, ".") {
		return false
	}
	return domainLabelRe.MatchString(d)
}

func checkDomainDNS(rawDomain string) DomainCheckResult {
	domain := sanitizeDomain(rawDomain)
	res := DomainCheckResult{
		Domain:      domain,
		Ec2IP:       publicIP,
		ResolvedIPs: []string{},
		Nameservers: []string{},
	}
	if !isValidDomain(domain) {
		res.Status = "invalid"
		res.Message = "Enter a valid bare hostname like yupy.run.place or app.yupy.run.place (no spaces or paths)."
		return res
	}
	res.Valid = true

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	resolver := &net.Resolver{}

	if cname, err := resolver.LookupCNAME(ctx, domain); err == nil {
		cleanCname := strings.TrimSuffix(cname, ".")
		if cleanCname != "" && cleanCname != domain {
			res.CNAME = cleanCname
			if strings.HasSuffix(cleanCname, ".cfargotunnel.com") || strings.Contains(cleanCname, "cloudflare") {
				res.IsCloudflare = true
			}
		}
	}

	if ips, err := resolver.LookupHost(ctx, domain); err == nil {
		for _, ip := range ips {
			res.ResolvedIPs = append(res.ResolvedIPs, ip)
			if ip == publicIP {
				res.PointsToEC2 = true
			}
		}
	}

	parts := strings.Split(domain, ".")
	nsDomain := domain
	if len(parts) > 2 {
		nsDomain = strings.Join(parts[len(parts)-2:], ".")
	}
	if nss, err := resolver.LookupNS(ctx, nsDomain); err == nil {
		for _, ns := range nss {
			host := strings.TrimSuffix(ns.Host, ".")
			res.Nameservers = append(res.Nameservers, host)
			if strings.Contains(strings.ToLower(host), "cloudflare") {
				res.IsCloudflare = true
			}
		}
	}

	if res.PointsToEC2 {
		res.Status = "ready_direct"
		res.Message = fmt.Sprintf("DNS resolves to your EC2 IP (%s). Enable Auto-HTTPS (Direct SSL) and open TCP 80 & 443 in AWS Security Group.", publicIP)
	} else if res.IsCloudflare {
		res.Status = "ready_cloudflare"
		res.Message = "Cloudflare DNS/Tunnel detected. Connect via Cloudflare Tunnel Token for zero-open-port HTTPS."
	} else if len(res.ResolvedIPs) == 0 {
		res.Status = "missing_dns"
		res.Message = fmt.Sprintf("No A record found yet. At your DNS provider (e.g. DNSExit), add: Type A | Name @ | Value %s", publicIP)
	} else {
		res.Status = "mismatch"
		res.Message = fmt.Sprintf("Resolves to %s instead of EC2 %s. Update the A record to %s or route via Cloudflare Tunnel.", strings.Join(res.ResolvedIPs, ", "), publicIP, publicIP)
	}
	return res
}

func handleDomainCheck(w http.ResponseWriter, r *http.Request) {
	domain := r.URL.Query().Get("domain")
	writeJSON(w, http.StatusOK, checkDomainDNS(domain))
}

func handleDomainConnect(w http.ResponseWriter, r *http.Request) {
	claims, _ := getRequestClaims(r)
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		ProjectID string `json:"projectId"`
		Domain    string `json:"domain"`
		Mode      string `json:"mode"` // direct-ssl | cloudflare | clear
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return
	}

	clean := sanitizeDomain(body.Domain)
	mode := strings.TrimSpace(body.Mode)
	if mode != "clear" && clean != "" && !isValidDomain(clean) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid domain format. Use e.g. yupy.run.place"})
		return
	}

	mu.Lock()
	idx := -1
	for i, p := range appState.Projects {
		if p.ID == body.ProjectID && tenantOwnsProject(claims, p) {
			idx = i
			break
		}
	}
	if idx == -1 {
		mu.Unlock()
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Project not found"})
		return
	}

	if mode != "clear" && clean != "" && clean == sanitizeDomain(appState.MainDomain) {
		mu.Unlock()
		writeJSON(w, http.StatusConflict, map[string]string{"error": clean + " is already set as your Main Root Domain for NanoVercel. Leave Domain blank to use " + appState.Projects[idx].ID + "." + clean + " automatically."})
		return
	}

	if mode == "clear" || clean == "" {
		appState.Projects[idx].Host = ""
		appState.Projects[idx].DomainSSL = false
	} else {
		appState.Projects[idx].Host = clean
		appState.Projects[idx].DomainSSL = (mode == "direct-ssl")
	}
	updated := appState.Projects[idx]
	projs := append([]Project(nil), appState.Projects...)
	if err := saveStateLocked(); err != nil {
		mu.Unlock()
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to save state: " + err.Error()})
		return
	}
	mu.Unlock()

	if err := syncCaddyfile(projs); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Caddy reload failed: " + err.Error()})
		return
	}
	invalidateHostCaches()
	go autoProvisionProjectDNS(updated.ID)

	var dnsRes *DomainCheckResult
	if isControlPlaneAdmin(claims) && clean != "" && mode != "clear" {
		r := checkDomainDNS(clean)
		dnsRes = &r
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"project":     redactProjectForClaims(updated, claims),
		"domainCheck": dnsRes,
	})
}

type MainDomainCache struct {
	mu         sync.RWMutex
	domain     string
	rootCheck  *DomainCheckResult
	wildCheck  *DomainCheckResult
	expiresAt  time.Time
	refreshing bool
}

var mainDomainCache MainDomainCache

func invalidateMainDomainCache() {
	mainDomainCache.mu.Lock()
	mainDomainCache.expiresAt = time.Time{}
	mainDomainCache.domain = ""
	mainDomainCache.rootCheck = nil
	mainDomainCache.wildCheck = nil
	mainDomainCache.mu.Unlock()
}

func autoSubdomainEnabled(p Project) bool {
	return p.AutoSubdomain == nil || *p.AutoSubdomain
}

func newProjectID() string { return "prj-" + randomHex(12) }

func (p Project) dnsLabel() string {
	if p.SubdomainLabel != "" {
		return p.SubdomainLabel
	}
	return p.ID // Existing projects keep their original URLs.
}

// Reserve labels under the creation lock, including projects that can be restored.
func allocateProjectLabel(p Project, projects []Project) string {
	base := sanitizeProjectID(p.Name)
	if base == "" {
		base = p.ID
	}
	base = strings.TrimRight(base[:min(len(base), 63)], "-")
	used := make(map[string]bool)
	for _, other := range projects {
		used[other.dnsLabel()] = true
		if host := sanitizeDomain(other.Host); host != "" {
			label, _, _ := strings.Cut(host, ".")
			used[label] = true
		}
	}
	label := base
	for used[label] {
		label = strings.TrimRight(base[:min(len(base), 54)], "-") + "-" + randomHex(4)
	}
	return label
}

func projectOrigin(p Project, host string, useSSL bool) string {
	if useSSL || (!strings.HasSuffix(host, ".sslip.io") && (projectPlacementMachineID(p) != "" || sanitizeDomain(p.Host) != "")) {
		return "https://" + host
	}
	return "http://" + host
}

func setComposeOrigin(p *Project, root string, ssl bool) bool {
	if strings.TrimSpace(p.EnvVars["APP_ORIGIN"]) != "" {
		return true
	}
	host, tls := effectiveProjectHost(*p, root, ssl)
	if !isValidDomain(host) {
		return false
	}
	if p.EnvVars == nil {
		p.EnvVars = make(map[string]string)
	}
	p.EnvVars["APP_ORIGIN"] = projectOrigin(*p, host, tls)
	return true
}

// effectiveProjectHost returns the public hostname and TLS flag for p.
func effectiveProjectHost(p Project, mainDomain string, mainDomainSSL bool) (string, bool) {
	explicit := sanitizeDomain(p.Host)
	md := sanitizeDomain(mainDomain)
	if isValidDomain(explicit) && !strings.HasSuffix(explicit, ".trycloudflare.com") {
		if explicit != md {
			return explicit, p.DomainSSL
		}
	}
	if autoSubdomainEnabled(p) && isValidDomain(md) && p.ID != "" {
		sub := sanitizeDomain(p.dnsLabel() + "." + md)
		if isValidDomain(sub) {
			return sub, mainDomainSSL
		}
	}
	return "", false
}

func checkWildcardDNS(mainDomain string) DomainCheckResult {
	md := sanitizeDomain(mainDomain)
	if !isValidDomain(md) {
		return DomainCheckResult{
			Domain:  md,
			Ec2IP:   publicIP,
			Status:  "invalid",
			Message: "Set a valid main domain first (e.g. yupy.run.place).",
		}
	}
	probe := "nvcheck." + md
	res := checkDomainDNS(probe)
	res.Domain = "*." + md
	if res.PointsToEC2 {
		res.Status = "ready_direct"
		res.Message = fmt.Sprintf("Wildcard DNS (*.%s) resolves to EC2 (%s). Subdomains like <project>.%s are live!", md, publicIP, md)
	} else if res.IsCloudflare {
		res.Status = "ready_cloudflare"
		res.Message = fmt.Sprintf("Wildcard DNS (*.%s) is proxied via Cloudflare.", md)
	} else if len(res.ResolvedIPs) == 0 {
		res.Status = "missing_dns"
		res.Message = fmt.Sprintf("Wildcard DNS (*.%s) missing. At your DNS provider (DNSExit), add: Type A | Host * | Value %s", md, publicIP)
	} else {
		res.Status = "mismatch"
		res.Message = fmt.Sprintf("Wildcard (*.%s) resolves to %s instead of EC2 %s.", md, strings.Join(res.ResolvedIPs, ", "), publicIP)
	}
	return res
}

func refreshMainDomainDNSSync(mainDomain string) (DomainCheckResult, DomainCheckResult) {
	md := sanitizeDomain(mainDomain)
	rootRes := checkDomainDNS(md)
	wildRes := checkWildcardDNS(md)
	mainDomainCache.mu.Lock()
	mainDomainCache.domain = md
	mainDomainCache.rootCheck = &rootRes
	mainDomainCache.wildCheck = &wildRes
	mainDomainCache.expiresAt = time.Now().Add(60 * time.Second)
	mainDomainCache.refreshing = false
	mainDomainCache.mu.Unlock()
	return rootRes, wildRes
}

func getCachedMainDomainDNS(mainDomain string) (*DomainCheckResult, *DomainCheckResult) {
	md := sanitizeDomain(mainDomain)
	if md == "" {
		return nil, nil
	}
	now := time.Now()
	mainDomainCache.mu.RLock()
	same := mainDomainCache.domain == md
	fresh := same && now.Before(mainDomainCache.expiresAt)
	rootCopy := mainDomainCache.rootCheck
	wildCopy := mainDomainCache.wildCheck
	refreshing := mainDomainCache.refreshing
	mainDomainCache.mu.RUnlock()

	if fresh {
		return rootCopy, wildCopy
	}
	if !refreshing {
		mainDomainCache.mu.Lock()
		if !mainDomainCache.refreshing && (mainDomainCache.domain != md || !time.Now().Before(mainDomainCache.expiresAt)) {
			mainDomainCache.refreshing = true
			go refreshMainDomainDNSSync(md)
		}
		mainDomainCache.mu.Unlock()
	}
	if same {
		return rootCopy, wildCopy
	}
	return nil, nil
}

func handleMainDomain(w http.ResponseWriter, r *http.Request) {
	claims, _ := getRequestClaims(r)
	if (claims.TenantID == "" || claims.TenantID == "default") && !isControlPlaneAdmin(claims) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Administrator access required"})
		return
	}
	switch r.Method {
	case http.MethodGet:
		mu.RLock()
		md, ssl := getTenantMainDomainLocked(claims.TenantID)
		mu.RUnlock()

		if !isControlPlaneAdmin(claims) {
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "mainDomain": md, "mainDomainSsl": ssl})
			return
		}
		var rootRes, wildRes *DomainCheckResult
		if md != "" {
			if r.URL.Query().Get("refresh") == "1" {
				rc, wc := refreshMainDomainDNSSync(md)
				rootRes, wildRes = &rc, &wc
			} else {
				rootRes, wildRes = getCachedMainDomainDNS(md)
				if rootRes == nil || wildRes == nil {
					rc, wc := refreshMainDomainDNSSync(md)
					rootRes, wildRes = &rc, &wc
				}
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"mainDomain":    md,
			"mainDomainSsl": ssl,
			"ec2Ip":         publicIP,
			"rootCheck":     rootRes,
			"wildcardCheck": wildRes,
		})

	case http.MethodPost:
		var body struct {
			Domain string `json:"domain"`
			SSL    bool   `json:"ssl"`
			Clear  bool   `json:"clear"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
			return
		}

		clean := sanitizeDomain(body.Domain)
		if !body.Clear && clean != "" && !isValidDomain(clean) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid root domain format. Use e.g. yupy.run.place"})
			return
		}

		mu.Lock()
		if body.Clear || clean == "" {
			setTenantMainDomainLocked(claims.TenantID, "", false)
			clean = ""
		} else {
			setTenantMainDomainLocked(claims.TenantID, clean, body.SSL)
			// Prevent duplicate Caddy site blocks if a project previously held the root domain.
			for i := range appState.Projects {
				if tenantOwnsProject(claims, appState.Projects[i]) && sanitizeDomain(appState.Projects[i].Host) == clean {
					appState.Projects[i].Host = ""
					appState.Projects[i].DomainSSL = false
				}
			}
		}
		md, ssl := getTenantMainDomainLocked(claims.TenantID)
		projs := append([]Project(nil), appState.Projects...)
		if err := saveStateLocked(); err != nil {
			mu.Unlock()
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to save state: " + err.Error()})
			return
		}
		mu.Unlock()

		invalidateMainDomainCache()
		if err := syncCaddyfile(projs); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Caddy reload failed: " + err.Error()})
			return
		}
		invalidateHostCaches()

		if !isControlPlaneAdmin(claims) {
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "mainDomain": md, "mainDomainSsl": ssl})
			return
		}
		var rootRes, wildRes *DomainCheckResult
		if md != "" {
			if appState.DNSAuto.Enabled {
				_, _ = syncAllAutoDNS()
			}
			rc, wc := refreshMainDomainDNSSync(md)
			rootRes, wildRes = &rc, &wc
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":            true,
			"mainDomain":    md,
			"mainDomainSsl": ssl,
			"ec2Ip":         publicIP,
			"rootCheck":     rootRes,
			"wildcardCheck": wildRes,
		})

	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}
