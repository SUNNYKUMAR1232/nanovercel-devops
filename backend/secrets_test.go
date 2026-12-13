package main

import (
	"os"
	"testing"
)

func TestGenerateSecretIsRandomAndSufficient(t *testing.T) {
	a, err := GenerateSecret(32)
	if err != nil {
		t.Fatal(err)
	}
	b, err := GenerateSecret(32)
	if err != nil {
		t.Fatal(err)
	}
	if a == b || len(a) < 32 {
		t.Fatalf("unexpected secrets: %q %q", a, b)
	}
}

func TestRedactEnv(t *testing.T) {
	out := RedactEnv(map[string]string{"DB_PASSWORD": "hidden", "APP_ORIGIN": "https://example.test", "JWT_SECRET": "hidden2"})
	if out["DB_PASSWORD"] != "[redacted]" || out["JWT_SECRET"] != "[redacted]" {
		t.Fatalf("redaction failed: %+v", out)
	}
	if out["APP_ORIGIN"] != "https://example.test" {
		t.Fatalf("non-secret changed: %+v", out)
	}
}

func TestSecretVaultKeyRequiresConfiguration(t *testing.T) {
	old := os.Getenv("NANOVERCEL_SECRET_KEY")
	defer os.Setenv("NANOVERCEL_SECRET_KEY", old)
	os.Setenv("NANOVERCEL_SECRET_KEY", "short")
	if _, err := secretVaultKey(); err == nil {
		t.Fatal("expected weak key to be rejected")
	}
	os.Setenv("NANOVERCEL_SECRET_KEY", "01234567890123456789012345678901")
	key, err := secretVaultKey()
	if err != nil || len(key) != 32 {
		t.Fatalf("key derivation failed: %v", err)
	}
}
