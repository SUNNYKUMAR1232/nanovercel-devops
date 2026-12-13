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
