package main

import "testing"

func TestSecretVaultRoundTripAndAAD(t *testing.T) {
	key := []byte("01234567890123456789012345678901")
	ciphertext, err := EncryptSecret(key, "password-value", "tenant/project/DB_PASSWORD")
	if err != nil {
		t.Fatal(err)
	}
	plain, err := DecryptSecret(key, ciphertext, "tenant/project/DB_PASSWORD")
	if err != nil || plain != "password-value" {
		t.Fatalf("round trip failed: %q %v", plain, err)
	}
	if _, err := DecryptSecret(key, ciphertext, "other-owner"); err == nil {
		t.Fatal("expected AAD mismatch to fail")
	}
}

func TestSecretVaultMapRoundTrip(t *testing.T) {
	key := []byte("01234567890123456789012345678901")
	sealed, err := EncryptSecretMap(key, map[string]string{"DB_PASSWORD": "one", "JWT_SECRET": "two"}, "tenant/project")
	if err != nil {
		t.Fatal(err)
	}
	plain, err := DecryptSecretMap(key, sealed, "tenant/project")
	if err != nil || plain["DB_PASSWORD"] != "one" || plain["JWT_SECRET"] != "two" {
		t.Fatalf("map round trip failed: %+v %v", plain, err)
	}
}
