package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

func canGenerateSecret(name string) bool {
	upper := strings.ToUpper(name)
	return upper == "METRICS_TOKEN" || upper == "PASSWORD" || upper == "SECRET" ||
		strings.HasSuffix(upper, "_PASSWORD") || strings.HasSuffix(upper, "_SECRET")
}

func generateMissingSecrets(p *Project) error {
	requested := p.GeneratedSecrets
	p.GeneratedSecrets = nil
	if len(requested) > 64 {
		return errors.New("Too many generated secrets")
	}
	for _, name := range requested {
		if !validEnvironmentVariableKey(name) || !canGenerateSecret(name) {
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
	}
	return nil
}

func revealProjectSecret(w http.ResponseWriter, r *http.Request) {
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
	var found bool
	mu.Lock()
	for _, p := range appState.Projects {
		if p.ID == body.ProjectID && p.DeletedAt == "" && claims.TenantID == p.TenantID {
			value, found = p.EnvVars[body.Name]
			break
		}
	}
	mu.Unlock()
	if !found {
		w.WriteHeader(404)
		return
	}
	writeJSON(w, 200, map[string]string{"value": value})
}
