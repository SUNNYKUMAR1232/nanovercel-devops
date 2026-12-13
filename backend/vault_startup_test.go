package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestVaultFirstStartAndRestart(t *testing.T) {
	t.Setenv("NANOVERCEL_SECRET_KEY", "")
	old := localVaultKey
	t.Cleanup(func() { localVaultKey = old })
	localVaultKey = nil
	path := filepath.Join(t.TempDir(), "data", "state.json")
	if err := initializeVault(path, nil); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path + ".vault-key")
	if err != nil || info.Size() != 32 || (runtime.GOOS != "windows" && info.Mode().Perm() != 0600) {
		t.Fatal("invalid key file")
	}
	p := Project{ID: "demo", TenantID: "a", GeneratedSecrets: []string{"DB_PASSWORD"}}
	if err := generateMissingSecrets(&p); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(State{Projects: []Project{p}})
	if err != nil || bytes.Contains(raw, []byte(p.EnvVars["DB_PASSWORD"])) {
		t.Fatal("encryption failed")
	}
	localVaultKey = nil
	if err := initializeVault(path, raw); err != nil {
		t.Fatal(err)
	}
	var restored State
	if json.Unmarshal(raw, &restored) != nil || restored.Projects[0].EnvVars["DB_PASSWORD"] != p.EnvVars["DB_PASSWORD"] {
		t.Fatal("secret lost after restart")
	}
	if initializeVault(path+"-missing", raw) == nil {
		t.Fatal("replaced lost key")
	}
	restored.Projects[0].EnvVars = nil
	cleared, err := json.Marshal(restored)
	if err != nil || bytes.Contains(cleared, []byte("encryptedEnvVars")) {
		t.Fatal("deleted secret retained")
	}
	if err := os.WriteFile(path+".vault-key", nil, 0600); err != nil {
		t.Fatal(err)
	}
	if initializeVault(path, raw) == nil {
		t.Fatal("accepted truncated key")
	}
	t.Setenv("NANOVERCEL_SECRET_KEY", "short")
	if initializeVault(path, raw) == nil {
		t.Fatal("accepted short override")
	}
	override, err := GenerateSecret(32)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("NANOVERCEL_SECRET_KEY", override)
	if err := initializeVault(path, raw); err != nil {
		t.Fatal(err)
	}
	if json.Unmarshal(raw, &restored) == nil {
		t.Fatal("accepted wrong key")
	}
}

func TestVaultLegacyState(t *testing.T) {
	t.Setenv("NANOVERCEL_SECRET_KEY", "")
	old := localVaultKey
	t.Cleanup(func() { localVaultKey = old })
	localVaultKey = nil
	path := filepath.Join(t.TempDir(), "state.json")
	raw := []byte(`{"projects":[{"id":"demo","envVars":{"LABEL":"legacy-value"}}]}`)
	if err := initializeVault(path, raw); err != nil {
		t.Fatal(err)
	}
	var state State
	if err := json.Unmarshal(raw, &state); err != nil {
		t.Fatal(err)
	}
	saved, err := json.Marshal(state)
	if err != nil || bytes.Contains(saved, []byte("legacy-value")) || !bytes.Contains(saved, []byte("encryptedEnvVars")) {
		t.Fatal("legacy values were not encrypted")
	}
}
