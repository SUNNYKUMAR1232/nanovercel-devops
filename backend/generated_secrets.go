package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
)

func generateMissingSecrets(p *Project) error {
	requested := p.GeneratedSecrets
	p.GeneratedSecrets = nil
	if len(requested) > 64 {
		return errors.New("Too many generated secrets")
	}
	for _, name := range requested {
		upper := strings.ToUpper(name)
		if !validEnvironmentVariableKey(name) || !(upper == "PASSWORD" || upper == "SECRET" || strings.HasSuffix(upper, "_PASSWORD") || strings.HasSuffix(upper, "_SECRET")) {
			return errors.New("Invalid generated secret name")
		}
		if p.EnvVars[name] != "" {
			continue
		}
		if _, err := secretVaultKey(); err != nil {
			return err
		}
		var raw [32]byte
		if _, err := rand.Read(raw[:]); err != nil {
			return errors.New("Secret generation failed")
		}
		if p.EnvVars == nil {
			p.EnvVars = map[string]string{}
		}
		p.EnvVars[name] = hex.EncodeToString(raw[:])
		p.GeneratedSecrets = append(p.GeneratedSecrets, name)
	}
	return nil
}

func (p *Project) keepGeneratedSecrets(next map[string]string) {
	var kept []string
	for _, name := range p.GeneratedSecrets {
		if next[name] != "" && next[name] == p.EnvVars[name] {
			kept = append(kept, name)
		}
	}
	p.GeneratedSecrets = kept
}

func revealGeneratedSecret(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	claims, ok := getRequestClaims(r)
	if !ok || claims.Role != "owner" || claims.TenantID == "" {
		http.Error(w, "Owner access required", 403)
		return
	}
	if r.Method != "POST" {
		w.WriteHeader(405)
		return
	}
	var body struct{ ProjectID, Name string }
	if r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body) != nil || body.ProjectID == "" {
		w.WriteHeader(400)
		return
	}
	var value string
	mu.Lock()
	for _, p := range appState.Projects {
		if p.ID == body.ProjectID && p.DeletedAt == "" && claims.TenantID == p.TenantID && slices.Contains(p.GeneratedSecrets, body.Name) {
			value = p.EnvVars[body.Name]
			break
		}
	}
	mu.Unlock()
	if value == "" {
		w.WriteHeader(404)
		return
	}
	writeJSON(w, 200, map[string]string{"value": value})
}
