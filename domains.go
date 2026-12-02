package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"strings"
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
		if p.ID == body.ProjectID {
			idx = i
			break
		}
	}
	if idx == -1 {
		mu.Unlock()
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Project not found"})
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

	var dnsRes *DomainCheckResult
	if clean != "" && mode != "clear" {
		r := checkDomainDNS(clean)
		dnsRes = &r
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"project":     updated,
		"domainCheck": dnsRes,
	})
}
