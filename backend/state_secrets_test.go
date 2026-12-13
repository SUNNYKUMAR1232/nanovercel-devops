package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestStatePersistsProjectSecretsEncrypted(t *testing.T) {
	old := os.Getenv("NANOVERCEL_SECRET_KEY")
	defer os.Setenv("NANOVERCEL_SECRET_KEY", old)
	os.Setenv("NANOVERCEL_SECRET_KEY", "01234567890123456789012345678901")
	state := State{Projects: []Project{{ID: "p1", TenantID: "t1", EnvVars: map[string]string{"DB_PASSWORD": "hidden"}}}}
	raw, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if strings.Contains(text, "hidden") || !strings.Contains(text, "encryptedEnvVars") {
		t.Fatalf("plaintext secret persisted: %s", text)
	}
	var restored State
	if err := json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	if restored.Projects[0].EnvVars["DB_PASSWORD"] != "hidden" {
		t.Fatalf("restore failed: %+v", restored.Projects[0].EnvVars)
	}
}
