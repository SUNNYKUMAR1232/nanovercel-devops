package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

func initializeVault(statePath string, state []byte) error {
	if strings.TrimSpace(os.Getenv("NANOVERCEL_SECRET_KEY")) != "" {
		_, err := secretVaultKey()
		return err
	}
	path := statePath + ".vault-key"
	info, err := os.Lstat(path)
	if err == nil {
		if !info.Mode().IsRegular() || info.Size() != sha256.Size || (runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0) {
			return errors.New("invalid vault key file or permissions (expected mode 0600)")
		}
		key, err := os.ReadFile(path)
		if err != nil || len(key) != sha256.Size {
			return errors.New("cannot read vault key")
		}
		localVaultKey = key
		return nil
	}
	if !os.IsNotExist(err) {
		return err
	}
	// A new key would make an encrypted backup impossible to open.
	if state != nil {
		var saved struct {
			Projects []struct{ EncryptedEnvVars map[string]string }
		}
		if json.Unmarshal(state, &saved) != nil {
			return errors.New("invalid state file")
		}
		for _, p := range saved.Projects {
			if len(p.EncryptedEnvVars) > 0 {
				return errors.New("restore the original vault key file or NANOVERCEL_SECRET_KEY before startup")
			}
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	key := make([]byte, sha256.Size)
	if _, err := rand.Read(key); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if _, err = f.Write(key); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		return errors.New("cannot persist vault key")
	}
	localVaultKey = key
	return nil
}
