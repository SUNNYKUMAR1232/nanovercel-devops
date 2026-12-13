package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"os"
	"regexp"
	"strings"
)

// Initialized once before state loading. Keep the key out of child process environments.
var localVaultKey []byte

func secretVaultKey() ([]byte, error) {
	value := strings.TrimSpace(os.Getenv("NANOVERCEL_SECRET_KEY"))
	if value == "" && len(localVaultKey) == sha256.Size {
		return localVaultKey, nil
	}
	if len(value) < 32 {
		return nil, errors.New("NANOVERCEL_SECRET_KEY must contain at least 32 characters")
	}
	digest := sha256.Sum256([]byte(value))
	return digest[:], nil
}

var secretNameRE = regexp.MustCompile(`(?i)(password|secret|token|api[_-]?key|private[_-]?key)`)

// GenerateSecret returns a URL-safe cryptographic secret. It is intentionally
// ephemeral: callers must choose an approved encrypted persistence mechanism.
func GenerateSecret(bytes int) (string, error) {
	if bytes < 16 {
		bytes = 16
	}
	raw := make([]byte, bytes)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func IsSecretName(name string) bool { return secretNameRE.MatchString(strings.TrimSpace(name)) }

// RedactEnv prevents sensitive values from crossing logs or API responses.
func RedactEnv(values map[string]string) map[string]string {
	out := make(map[string]string, len(values))
	for key, value := range values {
		if IsSecretName(key) && value != "" {
			out[key] = "[redacted]"
		} else {
			out[key] = value
		}
	}
	return out
}
