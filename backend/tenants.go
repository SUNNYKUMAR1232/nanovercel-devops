package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"
)

type SessionClaims struct {
	UserID   string `json:"userId"`
	Email    string `json:"email"`
	TenantID string `json:"tenantId"`
	Role     string `json:"role"`
}

func hashPassword(password, salt string) string {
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
	return parseSessionClaims(c.Value)
}

func tenantOwnsProject(claims SessionClaims, p Project) bool {
	if claims.TenantID == "" || claims.TenantID == "default" {
		return true
	}
	return p.TenantID == claims.TenantID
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
		Email         string `json:"email"`
		Password      string `json:"password"`
		WorkspaceName string `json:"workspaceName"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return
	}
	email := strings.ToLower(strings.TrimSpace(body.Email))
	if email == "" || !strings.Contains(email, "@") {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Valid email is required"})
		return
	}
	if email == demoAccountEmail {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "This email is reserved for the demo account"})
		return
	}
	if len(body.Password) < 6 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Password must be at least 6 characters"})
		return
	}
	wsName := strings.TrimSpace(body.WorkspaceName)
	if wsName == "" {
		wsName = strings.Split(email, "@")[0] + "'s Workspace"
	}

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
	salt := randomHex(8)
	now := time.Now().UTC().Format(time.RFC3339)

	appState.Tenants = append(appState.Tenants, Tenant{ID: tenantID, Name: wsName, CreatedAt: now})
	appState.Users = append(appState.Users, TenantUser{
		ID:           userID,
		Email:        email,
		PasswordHash: hashPassword(body.Password, salt),
		Salt:         salt,
		TenantID:     tenantID,
		Role:         "owner",
		CreatedAt:    now,
	})
	if err := saveStateLocked(); err != nil {
		mu.Unlock()
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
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
	base := "https://yupy.run.place"
	if strings.TrimSpace(host) != "" {
		domain := strings.TrimSpace(host)
		domain = strings.TrimPrefix(domain, "https://")
		base = "https://" + strings.TrimRight(domain, "/")
	}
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
	return fmt.Sprintf("tmp=$(mktemp) && trap 'rm -f \"$tmp\"' EXIT && curl -4fsSL --tlsv1.2 --tls-max 1.2 %s -o \"$tmp\" && sudo bash \"$tmp\" %s", scriptURL, strings.Join(quotedArgs, " "))
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

func handleMachines(w http.ResponseWriter, r *http.Request) {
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
			if claims.TenantID == "default" || m.TenantID == claims.TenantID {
				item := map[string]any{
					"id":        m.ID,
					"tenantId":  m.TenantID,
					"name":      m.Name,
					"provider":  m.Provider,
					"publicIp":  m.PublicIP,
					"status":    m.Status,
					"lastSeen":  m.LastSeen,
					"createdAt": m.CreatedAt,
				}
				if claims.TenantID != "default" {
					item["installCmd"] = machineInstallCommand(m, appState.MainDomain)
				}
				list = append(list, item)
			}
		}
		mu.RUnlock()
		writeJSON(w, http.StatusOK, map[string]any{"machines": list})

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
		md := appState.MainDomain
		_ = saveStateLocked()
		mu.Unlock()
		writeJSON(w, http.StatusCreated, map[string]any{
			"ok":         true,
			"machine":    m,
			"installCmd": machineInstallCommand(m, md),
		})

	case http.MethodDelete:
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		mu.Lock()
		filtered := make([]Machine, 0, len(appState.Machines))
		found := false
		for _, m := range appState.Machines {
			if m.ID == id && (claims.TenantID == "default" || m.TenantID == claims.TenantID) {
				found = true
				continue
			}
			filtered = append(filtered, m)
		}
		if found {
			appState.Machines = filtered
			_ = saveStateLocked()
		}
		mu.Unlock()
		if !found {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "Machine not found"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})

	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func handleMachineHeartbeat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Token    string `json:"token"`
		PublicIP string `json:"publicIp"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Token) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Token required"})
		return
	}
	mu.Lock()
	defer mu.Unlock()
	for i := range appState.Machines {
		if subtle.ConstantTimeCompare([]byte(appState.Machines[i].AgentToken), []byte(strings.TrimSpace(body.Token))) == 1 {
			appState.Machines[i].Status = "connected"
			if strings.TrimSpace(body.PublicIP) != "" {
				appState.Machines[i].PublicIP = strings.TrimSpace(body.PublicIP)
			}
			appState.Machines[i].LastSeen = time.Now().UTC().Format(time.RFC3339)
			_ = saveStateLocked()
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "machineId": appState.Machines[i].ID})
			return
		}
	}
	writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Invalid machine token"})
}

func handleAdminMatrix(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	claims, ok := getRequestClaims(r)
	if !ok || claims.TenantID != "default" {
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
