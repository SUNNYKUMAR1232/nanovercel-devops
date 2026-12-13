package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"sort"
)

// EncryptSecret encrypts one value with AES-GCM. The key must be a 32-byte
// application key kept outside project state; aad binds ciphertext to its owner.
func EncryptSecret(key []byte, value, aad string) (string, error) {
	if len(key) != 32 {
		return "", errors.New("secret key must be 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(value), []byte(aad))
	return base64.RawStdEncoding.EncodeToString(sealed), nil
}

func DecryptSecret(key []byte, encoded, aad string) (string, error) {
	if len(key) != 32 {
		return "", errors.New("secret key must be 32 bytes")
	}
	raw, err := base64.RawStdEncoding.DecodeString(encoded)
	if err != nil {
		return "", errors.New("invalid encrypted secret")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", errors.New("invalid encrypted secret")
	}
	value, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], []byte(aad))
	if err != nil {
		return "", errors.New("secret authentication failed")
	}
	return string(value), nil
}

func EncryptSecretMap(key []byte, values map[string]string, owner string) (map[string]string, error) {
	result := make(map[string]string, len(values))
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		encrypted, err := EncryptSecret(key, values[name], owner+":"+name)
		if err != nil {
			return nil, err
		}
		result[name] = encrypted
	}
	return result, nil
}

func DecryptSecretMap(key []byte, values map[string]string, owner string) (map[string]string, error) {
	result := make(map[string]string, len(values))
	for name, encrypted := range values {
		value, err := DecryptSecret(key, encrypted, owner+":"+name)
		if err != nil {
			return nil, err
		}
		result[name] = value
	}
	return result, nil
}
