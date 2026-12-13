package main

import (
	"encoding/json"
	"fmt"
)

// MarshalJSON encrypts project environment values in the persisted state while
// retaining the in-memory EnvVars map for the existing deployment pipeline.
func (s State) MarshalJSON() ([]byte, error) {
	type stateAlias State
	copyState := stateAlias(s)
	copyState.Projects = append([]Project(nil), s.Projects...)
	key, keyErr := secretVaultKey()
	for i := range copyState.Projects {
		project := &copyState.Projects[i]
		if keyErr == nil && len(project.EnvVars) > 0 {
			encrypted, err := EncryptSecretMap(key, project.EnvVars, projectSecretOwner(*project))
			if err != nil {
				return nil, fmt.Errorf("encrypt project secrets: %w", err)
			}
			project.EncryptedEnvVars = encrypted
			project.EnvVars = nil
		}
	}
	return json.Marshal(stateAlias(copyState))
}

func (s *State) UnmarshalJSON(data []byte) error {
	type stateAlias State
	var decoded stateAlias
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	key, keyErr := secretVaultKey()
	if keyErr == nil {
		for i := range decoded.Projects {
			project := &decoded.Projects[i]
			if len(project.EncryptedEnvVars) == 0 {
				continue
			}
			plain, err := DecryptSecretMap(key, project.EncryptedEnvVars, projectSecretOwner(*project))
			if err != nil {
				return fmt.Errorf("decrypt project secrets: %w", err)
			}
			project.EnvVars = plain
			// The live map is authoritative. Never re-save stale ciphertext after deletion.
			project.EncryptedEnvVars = nil
		}
	}
	*s = State(decoded)
	return nil
}

func projectSecretOwner(project Project) string { return project.TenantID + "/" + project.ID }
