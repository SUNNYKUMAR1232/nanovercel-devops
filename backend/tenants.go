package main

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/mail"
	"net/url"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

type SessionClaims struct {
	UserID   string `json:"userId"`
	Email    string `json:"email"`
	TenantID string `json:"tenantId"`
	Role     string `json:"role"`
}

func hashPassword(password, salt string) string {
	if strings.HasPrefix(salt, "pbkdf2-sha256-v1:") {
		key, err := pbkdf2.Key(sha256.New, password, []byte(salt), 600000, 32)
		if err != nil {
			panic(err)
		}
		return hex.EncodeToString(key)
	}
	// Existing accounts use the original salt format.
	h := sha256.Sum256([]byte(salt + ":" + password))
	return hex.EncodeToString(h[:])
}

func signTenantSession(c SessionClaims) string {
	exp := time.Now().Add(7 * 24 * time.Hour).Unix()
	payload := fmt.Sprintf("%s|%s|%s|%s|%d", c.UserID, c.Email, c.TenantID, c.Role, exp)
	mac := hmac.New(sha256.New, []byte(sessionSecret))
	mac.Write([]byte(payload))
	return payload + "|" + hex.EncodeToString(mac.Sum(nil))
}

func parseSessionClaims(cookieVal string) (SessionClaims, bool) {
	parts := strings.Split(cookieVal, "|")
	if len(parts) == 3 {
		// Backward-compatible legacy 3-part token: user|exp|sig
		if !verifySession(cookieVal) {
			return SessionClaims{}, false
		}
		return SessionClaims{UserID: parts[0], Email: parts[0], TenantID: "default", Role: "owner"}, true
	}
	if len(parts) != 6 {
		return SessionClaims{}, false
	}
	payload := strings.Join(parts[:5], "|")
	mac := hmac.New(sha256.New, []byte(sessionSecret))
	mac.Write([]byte(payload))
	expected := hex.EncodeToString(mac.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(parts[5]), []byte(expected)) != 1 {
		return SessionClaims{}, false
	}
	var exp int64
	_, _ = fmt.Sscan(parts[4], &exp)
	if time.Now().Unix() > exp {
		return SessionClaims{}, false
	}
	return SessionClaims{
		UserID:   parts[0],
		Email:    parts[1],
		TenantID: parts[2],
		Role:     parts[3],
	}, true
}

func getRequestClaims(r *http.Request) (SessionClaims, bool) {
	c, err := r.Cookie("nv_session")
	if err != nil {
		return SessionClaims{}, false
	}
	if claims, ok := parseSessionClaims(c.Value); ok {
		return claims, true
	}
	return SessionClaims{}, false
}

func isControlPlaneAdmin(claims SessionClaims) bool {
	return claims.UserID == "admin" && claims.TenantID == "default" && claims.Role == "owner"
}

func tenantOwnsProject(claims SessionClaims, p Project) bool {
	if isControlPlaneAdmin(claims) {
		return true
	}
	return claims.TenantID != "" && claims.TenantID != "default" && p.ID != "__control_plane__" && p.TenantID == claims.TenantID
}

func getTenantMainDomainLocked(tenantID string) (string, bool) {
	if tenantID == "" || tenantID == "default" {
		return sanitizeDomain(appState.MainDomain), appState.MainDomainSSL
	}
	for _, t := range appState.Tenants {
		if t.ID == tenantID {
			return sanitizeDomain(t.MainDomain), t.MainDomainSSL
		}
	}
	return "", false
}

func setTenantMainDomainLocked(tenantID, domain string, ssl bool) {
	if tenantID == "" || tenantID == "default" {
		appState.MainDomain = domain
		appState.MainDomainSSL = ssl
		return
	}
	for i := range appState.Tenants {
		if appState.Tenants[i].ID == tenantID {
			appState.Tenants[i].MainDomain = domain
			appState.Tenants[i].MainDomainSSL = ssl
			return
		}
	}
}

func ensureDefaultTenantLocked() {
	hasDefault := false
	for _, t := range appState.Tenants {
		if t.ID == "default" {
			hasDefault = true
			break
		}
	}
	if !hasDefault {
		appState.Tenants = append(appState.Tenants, Tenant{
			ID:        "default",
			Name:      "Primary Workspace",
			CreatedAt: time.Now().UTC().Format(time.RFC3339),
		})
	}
	for i := range appState.Projects {
		if appState.Projects[i].TenantID == "" {
			appState.Projects[i].TenantID = "default"
		}
	}
}

func setSessionCookie(w http.ResponseWriter, r *http.Request, claims SessionClaims) {
	isHTTPS := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     "nv_session",
		Value:    signTenantSession(claims),
		Path:     "/",
		HttpOnly: true,
		Secure:   isHTTPS,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   7 * 24 * 3600,
	})
}

func handleRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Email          string `json:"email"`
		Password       string `json:"password"`
		MarketingOptIn bool   `json:"marketingOptIn"`
		WorkspaceName  string `json:"workspaceName"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return
	}
	email := strings.ToLower(strings.TrimSpace(body.Email))
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email || len(email) > 254 || strings.ContainsAny(email, "|,;\\\" ") || strings.EqualFold(email, adminUsername) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Valid email is required"})
		return
	}
	if email == demoAccountEmail {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "This email is reserved for the demo account"})
		return
	}
	if utf8.RuneCountInString(body.Password) < 12 || len(body.Password) > 512 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Use at least 12 characters and at most 512 bytes"})
		return
	}
	wsName := strings.TrimSpace(body.WorkspaceName)
	if utf8.RuneCountInString(wsName) > 80 {
		writeJSON(w, 400, map[string]string{"error": "Workspace name must be 80 characters or fewer"})
		return
	}
	if wsName == "" {
		wsName = strings.Split(email, "@")[0] + "'s Workspace"
	}

	salt := "pbkdf2-sha256-v1:" + randomHex(16)
	passwordHash := hashPassword(body.Password, salt)
	mu.Lock()
	for _, u := range appState.Users {
		if u.Email == email {
			mu.Unlock()
			writeJSON(w, http.StatusConflict, map[string]string{"error": "An account with this email already exists"})
			return
		}
	}
	tenantID := "t_" + randomHex(6)
	userID := "u_" + randomHex(6)

	now := time.Now().UTC().Format(time.RFC3339)

	appState.Tenants = append(appState.Tenants, Tenant{ID: tenantID, Name: wsName, CreatedAt: now})
	optInAt := ""
	if body.MarketingOptIn {
		optInAt = now
	}
	appState.Users = append(appState.Users, TenantUser{
		MarketingOptInAt: optInAt, LastLoginAt: now, LastLoginMethod: "Password", LoginCount: 1,
		ID:           userID,
		Email:        email,
		PasswordHash: passwordHash,
		Salt:         salt,
		TenantID:     tenantID,
		Role:         "owner",
		CreatedAt:    now,
	})
	if err := saveStateLocked(); err != nil {
		appState.Users = appState.Users[:len(appState.Users)-1]
		appState.Tenants = appState.Tenants[:len(appState.Tenants)-1]
		mu.Unlock()
		writeJSON(w, 500, map[string]string{"error": "Could not save your account. Try again."})
		return
	}
	mu.Unlock()

	claims := SessionClaims{UserID: userID, Email: email, TenantID: tenantID, Role: "owner"}
	setSessionCookie(w, r, claims)
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "user": claims, "workspace": wsName})
}

func handleTenantMembers(w http.ResponseWriter, r *http.Request) {
	claims, ok := getRequestClaims(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
		return
	}
	switch r.Method {
	case http.MethodGet:
		mu.RLock()
		members := make([]map[string]string, 0)
		for _, u := range appState.Users {
			if u.TenantID == claims.TenantID {
				members = append(members, map[string]string{
					"id":        u.ID,
					"email":     u.Email,
					"role":      u.Role,
					"createdAt": u.CreatedAt,
				})
			}
		}
		var wsName string
		for _, t := range appState.Tenants {
			if t.ID == claims.TenantID {
				wsName = t.Name
				break
			}
		}
		mu.RUnlock()
		writeJSON(w, http.StatusOK, map[string]any{"tenantId": claims.TenantID, "workspaceName": wsName, "members": members})

	case http.MethodPost:
		var body struct {
			Email    string `json:"email"`
			Password string `json:"password"`
			Role     string `json:"role"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
			return
		}
		email := strings.ToLower(strings.TrimSpace(body.Email))
		if email == "" || len(body.Password) < 6 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Valid email and password (6+ chars) required"})
			return
		}
		role := "member"
		if body.Role == "owner" {
			role = "owner"
		}
		mu.Lock()
		for _, u := range appState.Users {
			if u.Email == email {
				mu.Unlock()
				writeJSON(w, http.StatusConflict, map[string]string{"error": "User already exists"})
				return
			}
		}
		salt := randomHex(8)
		u := TenantUser{
			ID:           "u_" + randomHex(6),
			Email:        email,
			PasswordHash: hashPassword(body.Password, salt),
			Salt:         salt,
			TenantID:     claims.TenantID,
			Role:         role,
			CreatedAt:    time.Now().UTC().Format(time.RFC3339),
		}
		appState.Users = append(appState.Users, u)
		_ = saveStateLocked()
		mu.Unlock()
		writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "email": u.Email, "role": u.Role})

	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func machineInstallCommand(m Machine, host string) string {
	// Use the dashboard request host for both URLs, independent of project DNS.
	host = strings.ToLower(host)
	u, err := url.Parse("https://" + host)
	if err != nil || u.Host != host || u.User != nil || !isValidDomain(u.Hostname()) ||
		net.ParseIP(u.Hostname()) != nil || strings.HasSuffix(host, ":") {
		return ""
	}
	base := "https://" + host
	mode := "cloud"
	if m.Provider == "local" {
		mode = "local"
	} else if m.Provider == "oracle" {
		mode = "oracle"
	}
	scriptURL := shellQuote(base + "/machine-agent.sh")
	args := []string{
		"--mode=" + mode,
		"--name=" + m.Name,
		"--token=" + m.AgentToken,
		"--server=" + base,
	}
	quotedArgs := make([]string, len(args))
	for i, arg := range args {
		quotedArgs[i] = shellQuote(arg)
	}
	// Older curl releases lack --retry-all-errors. Retry the download only.
	return fmt.Sprintf(`(tmp=$(mktemp) || exit 1; trap 'rm -f "$tmp"' EXIT; for n in 1 2 3 4 5; do if curl -4fsSL --proto '=https' --tlsv1.2 --connect-timeout 8 --max-time 30 %s -o "$tmp"; then break; fi; [ "$n" -lt 5 ] || exit 1; sleep 2; done; sudo bash "$tmp" %s)`, scriptURL, strings.Join(quotedArgs, " "))
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

func handleMachines(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	claims, ok := getRequestClaims(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
		return
	}
	switch r.Method {
	case http.MethodGet:
		mu.RLock()
		list := make([]map[string]any, 0)
		for _, m := range appState.Machines {
			if isControlPlaneAdmin(claims) || m.TenantID == claims.TenantID {
				status := "offline"
				if m.LastSeen == "" {
					status = "pending"
				}
				if isMachineOnline(m, time.Now().UTC()) {
					status = "connected"
				}
				item := map[string]any{
					"id": m.ID, "tenantId": m.TenantID, "name": m.Name, "provider": m.Provider,
					"publicIp": m.PublicIP, "ipOverride": m.IPOverride, "terminalConfigured": terminalAvailable(m.ID),
					"status": status, "lastSeen": m.LastSeen, "createdAt": m.CreatedAt, "cpuPercent": m.CPUPercent,
					"uptime": m.Uptime, "load1m": m.Load1m, "memUsedMB": m.MemUsedMB, "memTotalMB": m.MemTotalMB,
					"memPercent": m.MemPercent, "diskUsed": m.DiskUsed, "diskTotal": m.DiskTotal, "diskPctNum": m.DiskPctNum,
				}
				if r.URL.Query().Get("installFor") == m.ID && m.TenantID == claims.TenantID {
					item["installCmd"] = machineInstallCommand(m, r.Host)
				}
				list = append(list, item)
			}
		}
		mu.RUnlock()
		writeJSON(w, http.StatusOK, map[string]any{"machines": list, "workspaceId": claims.TenantID, "includeHost": isControlPlaneAdmin(claims), "hostDeployable": runtime.GOOS == "linux" && envOr("NANOVERCEL_REMOTE_ONLY", "false") != "true" && isControlPlaneAdmin(claims)})

	case http.MethodPost:
		var body struct {
			Name     string `json:"name"`
			Provider string `json:"provider"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
			return
		}
		prov := strings.ToLower(strings.TrimSpace(body.Provider))
		if prov != "local" && prov != "aws" && prov != "oracle" && prov != "vps" {
			prov = "aws"
		}
		name := strings.TrimSpace(body.Name)
		if name == "" {
			name = prov + "-node"
		}
		agentToken, err := generateMachineAgentToken()
		if err != nil {
			log.Printf("could not generate machine agent token: %v", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not generate machine token"})
			return
		}
		m := Machine{
			ID:         "m_" + randomHex(5),
			TenantID:   claims.TenantID,
			Name:       name,
			Provider:   prov,
			AgentToken: agentToken,
			Status:     "pending",
			CreatedAt:  time.Now().UTC().Format(time.RFC3339),
		}
		mu.Lock()
		appState.Machines = append(appState.Machines, m)
		if err := saveStateLocked(); err != nil {
			appState.Machines = appState.Machines[:len(appState.Machines)-1]
			mu.Unlock()
			writeJSON(w, 500, map[string]string{"error": "Could not save machine"})
			return
		}
		mu.Unlock()
		writeJSON(w, http.StatusCreated, map[string]any{
			"ok": true,
			"machine": map[string]any{
				"id":        m.ID,
				"tenantId":  m.TenantID,
				"name":      m.Name,
				"provider":  m.Provider,
				"status":    m.Status,
				"createdAt": m.CreatedAt,
			},
			"installCmd": machineInstallCommand(m, r.Host),
		})

	case http.MethodDelete:
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		mu.Lock()
		machineIndex := -1
		for i := range appState.Machines {
			if appState.Machines[i].ID == id && (isControlPlaneAdmin(claims) || appState.Machines[i].TenantID == claims.TenantID) {
				machineIndex = i
				break
			}
		}
		if machineIndex >= 0 {
			machine := appState.Machines[machineIndex]
			cleanup := 0
			now := time.Now().UTC().Format(time.RFC3339)
			for i := range appState.Projects {
				project := &appState.Projects[i]
				if project.TenantID != machine.TenantID || projectPlacementMachineID(*project) != machine.ID {
					continue
				}
				project.DeletedAt = now
				cleanup++
				queueProjectRemovalLocked(project.ID, machine.ID)
			}
			if cleanup == 0 {
				filtered := append([]Machine(nil), appState.Machines[:machineIndex]...)
				filtered = append(filtered, appState.Machines[machineIndex+1:]...)
				appState.Machines = filtered
			} else {
				appState.Machines[machineIndex].Status = "removing"
			}
			_ = saveStateLocked()
		}
		mu.Unlock()
		if machineIndex < 0 {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "Machine not found"})
			return
		}
		if machineIndex >= 0 {
			mu.RLock()
			removing := false
			for _, m := range appState.Machines {
				if m.ID == id && m.Status == "removing" {
					removing = true
					break
				}
			}
			mu.RUnlock()
			if removing {
				writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "status": "removing"})
				return
			}
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})

	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func handleMachineSettings(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPatch {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	claims, ok := getRequestClaims(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
		return
	}
	var body struct {
		ID         string  `json:"id"`
		Name       *string `json:"name"`
		IPOverride *string `json:"ipOverride"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return
	}
	mu.Lock()
	idx := -1
	for i := range appState.Machines {
		if appState.Machines[i].ID == strings.TrimSpace(body.ID) &&
			(isControlPlaneAdmin(claims) || appState.Machines[i].TenantID == claims.TenantID) {
			idx = i
			break
		}
	}
	if idx < 0 {
		mu.Unlock()
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Machine not found"})
		return
	}
	machine := &appState.Machines[idx]
	oldIP := machine.PublicIP
	if body.Name != nil {
		name := strings.TrimSpace(*body.Name)
		if name == "" || len(name) > 80 {
			mu.Unlock()
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Machine name must be 1 to 80 characters"})
			return
		}
		machine.Name = name
	}
	if body.IPOverride != nil {
		ipOverride := strings.TrimSpace(*body.IPOverride)
		if ipOverride != "" && !validMachinePublicIP(ipOverride) {
			mu.Unlock()
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Enter a valid public IP address or leave it blank"})
			return
		}
		machine.IPOverride = ipOverride
		if ipOverride != "" {
			machine.PublicIP = ipOverride
		} else if machine.DetectedIP != "" {
			machine.PublicIP = machine.DetectedIP
		}
	}
	if err := saveStateLocked(); err != nil {
		mu.Unlock()
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to save machine settings"})
		return
	}
	updated := *machine
	mu.Unlock()
	if oldIP != updated.PublicIP {
		go syncMachineProjectDNS(updated.ID)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true,
		"machine": map[string]any{
			"id":         updated.ID,
			"name":       updated.Name,
			"publicIp":   updated.PublicIP,
			"ipOverride": updated.IPOverride,
			"status":     updated.Status,
			"lastSeen":   updated.LastSeen,
		},
	})
}

func isMachineOnline(machine Machine, now time.Time) bool {
	lastSeen, err := time.Parse(time.RFC3339, machine.LastSeen)
	return err == nil && now.Sub(lastSeen) >= 0 && now.Sub(lastSeen) <= 2*time.Minute
}

func handleMachineHeartbeat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		ServiceStatuses map[string]string       `json:"serviceStatuses"`
		ProjectChecks   map[string]projectCheck `json:"projectChecks"`
		CPUPercent      *float64                `json:"cpuPercent,omitempty"`
		Uptime          string                  `json:"uptime,omitempty"`
		Token           string                  `json:"token"`
		PublicIP        string                  `json:"publicIp"`
		JobID           string                  `json:"jobId"`
		JobIDs          []string                `json:"jobIds"`
		Load1m          float64                 `json:"load1m"`
		MemUsedMB       int64                   `json:"memUsedMB"`
		MemTotalMB      int64                   `json:"memTotalMB"`
		MemPercent      float64                 `json:"memPercent"`
		DiskUsed        string                  `json:"diskUsed"`
		DiskTotal       string                  `json:"diskTotal"`
		DiskPctNum      float64                 `json:"diskPctNum"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Token) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Token required"})
		return
	}
	if !validServiceReport(body.ServiceStatuses) || len(body.ProjectChecks) > 8192 {
		w.WriteHeader(400)
		return
	}
	publicIP := strings.TrimSpace(body.PublicIP)
	if publicIP != "" && !validMachinePublicIP(publicIP) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "A valid public machine IP is required"})
		return
	}
	mu.Lock()
	for i := range appState.Machines {
		if subtle.ConstantTimeCompare([]byte(appState.Machines[i].AgentToken), []byte(strings.TrimSpace(body.Token))) == 1 {
			now := time.Now().UTC()
			oldIP := appState.Machines[i].PublicIP
			if body.CPUPercent != nil && *body.CPUPercent >= 0 && *body.CPUPercent <= 100 {
				appState.Machines[i].CPUPercent = body.CPUPercent
			}
			if len(body.Uptime) <= 40 && body.Uptime != "" {
				appState.Machines[i].Uptime = body.Uptime
			}
			if body.MemTotalMB > 0 {
				appState.Machines[i].Load1m = body.Load1m
				appState.Machines[i].MemUsedMB = body.MemUsedMB
				appState.Machines[i].MemTotalMB = body.MemTotalMB
				appState.Machines[i].MemPercent = body.MemPercent
			}
			if body.DiskTotal != "" {
				appState.Machines[i].DiskUsed = body.DiskUsed
				appState.Machines[i].DiskTotal = body.DiskTotal
				appState.Machines[i].DiskPctNum = body.DiskPctNum
			}
			if len(body.JobIDs) > 0 {
				// A job may finish while the agent is collecting host metrics.
				// Renew the remaining leases even when one is already complete.
				for j := range appState.Deployments {
					dep := &appState.Deployments[j]
					if dep.MachineID == appState.Machines[i].ID && dep.Status == "running" && slices.Contains(body.JobIDs, dep.ID) {
						dep.ClaimedAt = now.Format(time.RFC3339)
					}
				}
			} else if body.JobID != "" {
				foundJob := false
				for j := range appState.Deployments {
					dep := &appState.Deployments[j]
					if dep.ID == body.JobID && dep.MachineID == appState.Machines[i].ID && dep.Status == "running" {
						dep.ClaimedAt = now.Format(time.RFC3339)
						foundJob = true
						break
					}
				}
				if !foundJob {
					mu.Unlock()
					writeJSON(w, http.StatusConflict, map[string]string{"error": "Active deployment lease not found"})
					return
				}
			}
			if body.ServiceStatuses != nil {
				appState.Machines[i].ServiceStatuses = body.ServiceStatuses
				appState.Machines[i].ServicesUpdated = now.Format(time.RFC3339)
			}
			if appState.Machines[i].Status != "removing" {
				appState.Machines[i].Status = "connected"
			}
			if publicIP != "" {
				appState.Machines[i].DetectedIP = publicIP
			}
			if appState.Machines[i].IPOverride != "" {
				appState.Machines[i].PublicIP = appState.Machines[i].IPOverride
			} else if publicIP != "" {
				appState.Machines[i].PublicIP = publicIP
			}
			// Reattach queued work after an agent is reinstalled and receives a
			// new machine record.  A public IP uniquely identifies the host in a
			// tenant; only offline records are eligible, so two live machines are
			// never silently merged.
			if appState.Machines[i].PublicIP != "" {
				for oldIndex := range appState.Machines {
					old := &appState.Machines[oldIndex]
					if oldIndex == i || old.TenantID != appState.Machines[i].TenantID || old.PublicIP != appState.Machines[i].PublicIP || old.Status == "connected" {
						continue
					}
					for j := range appState.Projects {
						if appState.Projects[j].TenantID == old.TenantID && appState.Projects[j].MachineID == old.ID {
							appState.Projects[j].MachineID = appState.Machines[i].ID
						}
					}
					for j := range appState.Deployments {
						if appState.Deployments[j].MachineID == old.ID && appState.Deployments[j].Status == "queued" {
							appState.Deployments[j].MachineID = appState.Machines[i].ID
						}
					}
				}
			}
			appState.Machines[i].LastSeen = now.Format(time.RFC3339)
			_ = saveStateLocked()
			machineID := appState.Machines[i].ID
			effectiveIP := appState.Machines[i].PublicIP
			checks := make(map[string]projectCheck)
			results := make(map[string]projectCheck)
			for _, p := range appState.Projects {
				// Check the failed target without publishing a second route.
				repairTarget := needsRoutingRepair(p) && p.MachineID == machineID
				if p.TenantID != appState.Machines[i].TenantID || (projectPlacementMachineID(p) != machineID && !repairTarget) || p.DeletedAt != "" || p.Port < 1024 || p.Port > 65535 {
					continue
				}
				checks[p.ID] = projectCheck{Port: p.Port, Path: projectCheckPath(p)}
				if result, ok := body.ProjectChecks[p.ID]; ok && result.matches(p) {
					result.received = now
					results[p.ID] = result
				} else if old, ok := appState.Machines[i].ProjectChecks[p.ID]; ok && old.matches(p) && now.Sub(old.received) <= 90*time.Second {
					results[p.ID] = old
				}
			}
			appState.Machines[i].ProjectChecks = results
			mu.Unlock()
			if oldIP != effectiveIP {
				go syncMachineProjectDNS(machineID)
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "machineId": machineID, "projectChecks": checks})
			return
		}
	}
	mu.Unlock()
	writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Invalid machine token"})
}

func validMachinePublicIP(value string) bool {
	ip := net.ParseIP(strings.TrimSpace(value))
	return ip != nil && ip.IsGlobalUnicast() && !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() && !ip.IsUnspecified() && !ip.IsMulticast()
}

func authenticateMachineToken(token string) (Machine, bool) {
	token = strings.TrimSpace(token)
	if token == "" {
		return Machine{}, false
	}
	mu.RLock()
	defer mu.RUnlock()
	for _, machine := range appState.Machines {
		if subtle.ConstantTimeCompare([]byte(machine.AgentToken), []byte(token)) == 1 {
			return machine, true
		}
	}
	return Machine{}, false
}

func handleMachineJobClaim(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Token        string   `json:"token"`
		BusyProjects []string `json:"busyProjects"`
		JobControls  bool     `json:"jobControls"`
		ComposeJobs  bool     `json:"composeJobs"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return
	}

	mu.Lock()
	defer mu.Unlock()
	machineIndex := -1
	for i := range appState.Machines {
		if subtle.ConstantTimeCompare([]byte(appState.Machines[i].AgentToken), []byte(strings.TrimSpace(body.Token))) == 1 && strings.TrimSpace(body.Token) != "" {
			machineIndex = i
			break
		}
	}
	if machineIndex < 0 {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Invalid machine token"})
		return
	}

	now := time.Now().UTC()
	busy := make(map[string]bool)
	for _, id := range body.BusyProjects {
		busy[id] = true
	}
	for i := range appState.Deployments {
		dep := &appState.Deployments[i]
		if dep.MachineID != appState.Machines[machineIndex].ID {
			continue
		}
		if dep.Status == "running" {
			claimedAt, err := time.Parse(time.RFC3339, dep.ClaimedAt)
			// Machine agents poll, so a lost agent or network interruption must
			// not leave a deployment lease blocking every later deploy forever.
			// A healthy deployment refreshes ClaimedAt on every progress report.
			if err != nil || now.Sub(claimedAt) > 10*time.Minute {
				dep.Status = "queued"
				dep.Stage = "queued"
				dep.ClaimedAt = ""
				dep.Log += "Deployment lease recovered automatically after the machine stopped reporting.\n"
				delete(busy, dep.ProjectID)
				continue
			}
			if busy[dep.ProjectID] || (err == nil && now.Sub(claimedAt) <= 3*time.Minute) {
				busy[dep.ProjectID] = true
				continue
			}
			dep.Status = "queued"
			dep.Stage = "queued"
			dep.ClaimedAt = ""
		}
	}
	for i := range appState.BackupJobs {
		backup := &appState.BackupJobs[i]
		if backup.MachineID != appState.Machines[machineIndex].ID || backup.Status != "running" {
			continue
		}
		started, err := time.Parse(time.RFC3339, backup.StartedAt)
		if err != nil || now.Sub(started) > 30*time.Minute {
			backup.Status = "queued"
			backup.StartedAt = ""
		}
	}
	// Backups use the same authenticated machine poll, but have their own
	// queue so they never appear as deployments in project history.
	for i := len(appState.BackupJobs) - 1; i >= 0; i-- {
		backup := &appState.BackupJobs[i]
		if backup.MachineID != appState.Machines[machineIndex].ID || backup.Status != "queued" || busy[backup.ProjectID] {
			continue
		}
		var project *Project
		for j := range appState.Projects {
			if appState.Projects[j].ID == backup.ProjectID && appState.Projects[j].TenantID == appState.Machines[machineIndex].TenantID && appState.Projects[j].DeletedAt == "" && projectPlacementMachineID(appState.Projects[j]) == backup.MachineID {
				cp := appState.Projects[j]
				project = &cp
				break
			}
		}
		if project == nil {
			backup.Status = "failed"
			backup.Error = "Project is unavailable to this machine."
			backup.FinishedAt = now.Format(time.RFC3339)
			continue
		}
		backup.Status = "running"
		backup.StartedAt = now.Format(time.RFC3339)
		project.AppDir = "/var/lib/nanovercel/apps/" + project.ID
		project.TenantID = ""
		project.EnvVars = nil
		if err := saveStateLocked(); err != nil {
			backup.Status = "queued"
			backup.StartedAt = ""
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to save backup lease"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"job":      map[string]any{"deploymentId": backup.ID, "backupId": backup.ID, "action": "backup", "retention": backup.Retention, "project": *project},
			"parallel": true,
		})
		return
	}
	// Records are newest first. Claim the oldest eligible project first.
	for i := len(appState.Deployments) - 1; i >= 0; i-- {
		dep := &appState.Deployments[i]
		if dep.MachineID != appState.Machines[machineIndex].ID || dep.Status != "queued" || busy[dep.ProjectID] {
			continue
		}
		var project *Project
		for j := range appState.Projects {
			if appState.Projects[j].ID == dep.ProjectID && appState.Projects[j].TenantID == appState.Machines[machineIndex].TenantID {
				cp := appState.Projects[j]
				project = &cp
				break
			}
		}
		available := project != nil && project.MachineID == dep.MachineID && project.DeletedAt == ""
		if dep.MachineAction != "" && dep.MachineAction != "remove" {
			available = body.JobControls && project != nil && project.DeletedAt == "" && projectPlacementMachineID(*project) == dep.MachineID
			if !body.JobControls {
				dep.Log += "Update the NanoVercel machine agent to enable service controls.\n"
			}
		}
		if dep.CancelRequested {
			dep.Status = "cancelled"
			dep.FinishedAt = now.Format(time.RFC3339)
			continue
		}
		if dep.MachineAction == "remove" {
			available = project != nil && project.DeletedAt != "" && projectPlacementMachineID(*project) == dep.MachineID
			for _, other := range appState.Projects {
				if other.ID == dep.ProjectID && other.DeletedAt == "" {
					available = false
				}
			}
		}
		if !available {
			dep.Status = "failed"
			dep.Stage = "failed"
			dep.FinishedAt = now.Format(time.RFC3339)
			dep.Log += "ERROR: Project is unavailable to this machine.\n"
			continue
		}
		var modeError string
		if project.Stack == "compose" && !body.ComposeJobs {
			modeError = "Update the machine agent via Resources → Agent setup before deploying Compose."
		} else if project.Stack == "compose" && dep.MachineAction == "remove" {
			var ready bool
			ready, modeError = prepareComposeRemoval(dep, now)
			if !ready && modeError == "" {
				continue
			}
		} else if dep.MachineAction == "" {
			if err := normalizeDeployment(project); err != nil {
				modeError = err.Error()
			}
		}
		if modeError != "" {
			dep.Status, dep.Stage, dep.FinishedAt = "failed", "failed", now.Format(time.RFC3339)
			dep.Log += "ERROR: " + modeError + "\n"
			if dep.MachineAction == "" {
				for j := range appState.Projects {
					p := &appState.Projects[j]
					if p.ID == dep.ProjectID && p.TenantID == project.TenantID {
						p.LastStatus, p.LastDeploy = dep.Status, dep.FinishedAt
						p.ActiveMachineID = dep.PreviousMachineID
						break
					}
				}
			}
			continue
		}
		dep.Status = "running"
		dep.CanCancel = body.JobControls && dep.MachineAction == ""
		dep.detection = nil
		dep.Stage = "git"
		dep.ClaimedAt = now.Format(time.RFC3339)
		project.AppDir = "/var/lib/nanovercel/apps/" + project.ID
		project.WebhookKey = ""
		project.TenantID = ""
		if dep.MachineAction != "" {
			project.EnvVars = nil
		}
		if err := saveStateLocked(); err != nil {
			dep.Status, dep.Stage, dep.ClaimedAt = "queued", "queued", ""
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to save job lease"})
			return
		}
		if dep.MachineAction == "remove" {
			ensureRemovalStream(*dep)
		}
		job := MachineDeploymentJob{
			InspectRepository: dep.MachineAction == "" && automaticBuild(*project),
			DeploymentID:      dep.ID, Action: dep.MachineAction,
			TargetCommit: dep.Commit,
			Project:      *project,
		}
		writeJSON(w, http.StatusOK, map[string]any{"job": job, "parallel": true})
		return
	}
	_ = saveStateLocked()
	writeJSON(w, http.StatusOK, map[string]any{"job": nil})
}

func handleMachineConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	var body struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return
	}
	machine, ok := authenticateMachineToken(body.Token)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Invalid machine token"})
		return
	}
	mu.RLock()
	mainDomain, mainSSL := getTenantMainDomainLocked(machine.TenantID)
	config := MachineRuntimeConfig{
		MainDomain:    mainDomain,
		MainDomainSSL: mainSSL,
		Projects:      make([]Project, 0),
	}
	for _, project := range appState.Projects {
		targetMachineID := projectPlacementMachineID(project)
		if project.DeletedAt != "" || targetMachineID != machine.ID || project.TenantID != machine.TenantID {
			continue
		}
		// Older agents synthesize a subdomain for every route without a host.
		if !autoSubdomainEnabled(project) {
			if host, _ := effectiveProjectHost(project, mainDomain, mainSSL); host == "" {
				continue
			}
		}
		project.MachineID = targetMachineID
		if project.SubdomainLabel != "" {
			project.Host, project.DomainSSL = effectiveProjectHost(project, mainDomain, mainSSL)
		}
		for _, dep := range appState.Deployments {
			if dep.ProjectID == project.ID && dep.MachineID == machine.ID && dep.Status == "running" && dep.Stage == "systemd" {
				dep.detection.commit(&project)
			}
		}
		project.AppDir = "/var/lib/nanovercel/apps/" + project.ID
		project.EnvVars = nil
		project.WebhookKey = ""
		project.TenantID = ""
		config.Projects = append(config.Projects, project)
	}
	mu.RUnlock()
	writeJSON(w, http.StatusOK, config)
}

func handleMachineJobReport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	var body struct {
		Token           string            `json:"token"`
		DeploymentID    string            `json:"deploymentId"`
		Stage           string            `json:"stage"`
		Status          string            `json:"status"`
		Commit          string            `json:"commit"`
		Log             string            `json:"log"`
		ImportedEnvVars map[string]string `json:"importedEnvVars"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return
	}
	machine, ok := authenticateMachineToken(body.Token)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Invalid machine token"})
		return
	}
	switch body.Stage {
	case "git", "env", "build", "validate", "migrate", "start", "verify", "systemd", "proxy", "done", "failed":
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid deployment stage"})
		return
	}
	if body.Status != "" && body.Status != "running" && body.Status != "ready" && body.Status != "failed" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid deployment status"})
		return
	}
	if len(body.Log) > 48<<10 {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "Deployment log update is too large"})
		return
	}

	now := time.Now().UTC().Format(time.RFC3339)
	var stream *depStream
	mu.Lock()
	syncDNS := false
	projectID := ""
	cancelled := false
	found := false
	for i := range appState.Deployments {
		dep := &appState.Deployments[i]
		if dep.ID != body.DeploymentID || dep.MachineID != machine.ID || dep.Status != "running" {
			continue
		}
		found = true
		projectID = dep.ProjectID
		if dep.CancelRequested && dep.CanCancel {
			cancelled = true
			body.Status = "cancelled"
			body.Log = "Deployment cancelled before launch.\n"
			dep.CancelRequested = false
			dep.FinishedAt = now
		}
		dep.ClaimedAt = now
		if body.Stage != "" {
			dep.Stage = body.Stage
		}
		if body.Commit != "" {
			dep.Commit = body.Commit
		}
		if body.Log != "" {
			logText := strings.ReplaceAll(body.Log, "\r\n", "\n")
			if !strings.HasSuffix(logText, "\n") {
				logText += "\n"
			}
			dep.Log += logText
			if len(dep.Log) > 256<<10 {
				dep.Log = dep.Log[len(dep.Log)-(256<<10):]
			}
		}
		if len(body.ImportedEnvVars) > 0 && body.Stage == "env" {
			for j := range appState.Projects {
				proj := &appState.Projects[j]
				if proj.ID != dep.ProjectID || len(proj.EnvVars) > 0 {
					continue
				}
				imported, err := applyProjectEnvironmentChanges(nil, body.ImportedEnvVars, nil, false)
				if err != nil {
					dep.Log += "WARN: repository .env was not imported: " + err.Error() + "\n"
					break
				}
				proj.EnvVars = imported
				dep.Log += fmt.Sprintf("Imported %d environment variables from the committed .env file. Edit them in Project Settings.\n", len(imported))
				break
			}
		}
		if body.Status != "" {
			dep.Status = body.Status
			if body.Status == "ready" || body.Status == "failed" {
				dep.FinishedAt = now
				dep.ClaimedAt = ""
				if body.Status == "ready" {
					dep.Stage = "done"
				}
				if dep.MachineAction == "remove" {
					stream = getDepStream(dep.ID)
					if body.Status == "ready" {
						finishRemovalLocked(machine, dep.ProjectID)
					}
					break
				}
				for j := range appState.Projects {
					proj := &appState.Projects[j]
					if proj.ID == dep.ProjectID {
						if dep.MachineAction != "" {
							if body.Status == "ready" {
								proj.LastStatus = runtimeStatus(dep.MachineAction)
							}
							break
						}
						if body.Status == "ready" {
							dep.detection.commit(proj)
						}
						dep.detection = nil
						if body.Status == "failed" && projectPlacementMachineID(*proj) == dep.MachineID {
							proj.ActiveMachineID = dep.PreviousMachineID
							syncDNS = true
						}
						proj.LastStatus = body.Status
						proj.LastDeploy = now
						if body.Commit != "" {
							proj.LastCommit = body.Commit
						}
						break
					}
				}
			}
		}
		stream = getDepStream(dep.ID)
		break
	}
	if !found {
		mu.Unlock()
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Active deployment not found"})
		return
	}
	if err := saveStateLocked(); err != nil {
		mu.Unlock()
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to save deployment progress"})
		return
	}
	mu.Unlock()

	if syncDNS {
		go autoProvisionProjectDNS(projectID)
	}
	if stream != nil {
		if body.Log != "" {
			stream.publish(body.Log)
		}
		if cancelled || body.Status == "ready" || body.Status == "failed" {
			stream.finish(body.Status)
		}
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true, "cancelled": cancelled})
}

// Only an explicit machine removal may unregister the agent.
func finishRemovalLocked(machine Machine, id string) {
	for i, p := range appState.Projects {
		if p.ID != id || p.TenantID != machine.TenantID || p.DeletedAt == "" || projectPlacementMachineID(p) != machine.ID {
			continue
		}
		appState.Projects = slices.Delete(appState.Projects, i, i+1)
		appState.Deployments = slices.DeleteFunc(appState.Deployments, func(d DeploymentRecord) bool {
			return d.ProjectID == id && d.MachineID == machine.ID
		})
		for _, other := range appState.Projects {
			if other.MachineID == machine.ID || projectPlacementMachineID(other) == machine.ID {
				return
			}
		}
		appState.Machines = slices.DeleteFunc(appState.Machines, func(m Machine) bool {
			return m.ID == machine.ID && m.TenantID == machine.TenantID && m.Status == "removing"
		})
		return
	}
}

func handleAdminMatrix(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	claims, ok := getRequestClaims(r)
	if !ok || !isControlPlaneAdmin(claims) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Admin access required"})
		return
	}

	mu.RLock()
	tenantsSnap := append([]Tenant(nil), appState.Tenants...)
	usersSnap := append([]TenantUser(nil), appState.Users...)
	projsSnap := append([]Project(nil), appState.Projects...)
	machsSnap := append([]Machine(nil), appState.Machines...)
	depsSnap := append([]DeploymentRecord(nil), appState.Deployments...)
	incsSnap := append([]IncidentRecord(nil), appState.Incidents...)
	mu.RUnlock()

	healthSnaps := checkAllProjectsHealth(projsSnap)

	tenantNames := map[string]string{"default": "Primary Workspace"}
	for _, t := range tenantsSnap {
		tenantNames[t.ID] = t.Name
	}

	projCountByTenant := map[string]int{}
	liveCountByTenant := map[string]int{}
	liveProjects := 0
	for i, p := range projsSnap {
		tid := p.TenantID
		if tid == "" {
			tid = "default"
		}
		projCountByTenant[tid]++
		if (healthSnaps[i].state == "active" || isStaticStack(p.Stack)) && healthSnaps[i].httpCode == 200 {
			liveCountByTenant[tid]++
			liveProjects++
		}
	}

	machCountByTenant := map[string]int{}
	connCountByTenant := map[string]int{}
	connectedMachines := 0
	providerCounts := map[string]int{"local": 0, "aws": 0, "oracle": 0, "vps": 0}
	for _, m := range machsSnap {
		tid := m.TenantID
		if tid == "" {
			tid = "default"
		}
		machCountByTenant[tid]++
		if m.Status == "connected" {
			connCountByTenant[tid]++
			connectedMachines++
		}
		if _, exists := providerCounts[m.Provider]; exists {
			providerCounts[m.Provider]++
		} else {
			providerCounts["vps"]++
		}
	}

	failedDeploys := 0
	for _, d := range depsSnap {
		if d.Status == "failed" {
			failedDeploys++
		}
	}

	ownerEmailByTenant := map[string]string{"default": "admin"}
	userRows := make([]map[string]any, 0, len(usersSnap)+1)
	userRows = append(userRows, map[string]any{
		"id":                "admin",
		"email":             "admin",
		"role":              "super-admin",
		"tenantId":          "default",
		"workspaceName":     tenantNames["default"],
		"projects":          projCountByTenant["default"],
		"liveProjects":      liveCountByTenant["default"],
		"machines":          machCountByTenant["default"],
		"connectedMachines": connCountByTenant["default"],
		"createdAt":         "",
	})
	for _, u := range usersSnap {
		if u.Role == "owner" {
			ownerEmailByTenant[u.TenantID] = u.Email
		}
		userRows = append(userRows, map[string]any{
			"id":                u.ID,
			"email":             u.Email,
			"role":              u.Role,
			"tenantId":          u.TenantID,
			"workspaceName":     tenantNames[u.TenantID],
			"projects":          projCountByTenant[u.TenantID],
			"liveProjects":      liveCountByTenant[u.TenantID],
			"machines":          machCountByTenant[u.TenantID],
			"connectedMachines": connCountByTenant[u.TenantID],
			"createdAt":         u.CreatedAt,
		})
	}

	machRows := make([]map[string]any, 0, len(machsSnap))
	for _, m := range machsSnap {
		tid := m.TenantID
		if tid == "" {
			tid = "default"
		}
		machRows = append(machRows, map[string]any{
			"id":            m.ID,
			"tenantId":      tid,
			"workspaceName": tenantNames[tid],
			"ownerEmail":    ownerEmailByTenant[tid],
			"name":          m.Name,
			"provider":      m.Provider,
			"publicIp":      m.PublicIP,
			"status":        m.Status,
			"lastSeen":      m.LastSeen,
			"createdAt":     m.CreatedAt,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"summary": map[string]any{
			"totalTenants":      len(tenantsSnap),
			"totalUsers":        len(userRows),
			"totalProjects":     len(projsSnap),
			"liveProjects":      liveProjects,
			"totalMachines":     len(machsSnap),
			"connectedMachines": connectedMachines,
			"totalDeployments":  len(depsSnap),
			"failedDeployments": failedDeploys,
			"incidentCount":     len(incsSnap),
			"providers":         providerCounts,
		},
		"users":     userRows,
		"machines":  machRows,
		"incidents": incsSnap,
	})
}
