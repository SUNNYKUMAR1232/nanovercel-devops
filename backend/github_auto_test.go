package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGitHubConfigValidatesAndPersistsToken(t *testing.T) {
	previousTokenFile := githubTokenFile
	previousAPIBaseURL := githubAPIBaseURL
	previousStateFile := stateFile
	previousState := appState
	previousEnvToken, hadEnvToken := os.LookupEnv("GITHUB_TOKEN")
	_ = os.Unsetenv("GITHUB_TOKEN")
	t.Cleanup(func() {
		githubTokenFile = previousTokenFile
		githubAPIBaseURL = previousAPIBaseURL
		stateFile = previousStateFile
		appState = previousState
		if hadEnvToken {
			_ = os.Setenv("GITHUB_TOKEN", previousEnvToken)
		} else {
			_ = os.Unsetenv("GITHUB_TOKEN")
		}
	})

	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/user":
			if r.Header.Get("Authorization") != "Bearer valid-test-token" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"login": "test-user"})
		case "/user/repos":
			if r.Header.Get("Authorization") != "Bearer valid-test-token" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`[{"name":"demo","full_name":"test-user/demo","clone_url":"https://github.com/test-user/demo.git","default_branch":"main"}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer api.Close()

	tempDir := t.TempDir()
	githubTokenFile = filepath.Join(tempDir, "github_token")
	stateFile = filepath.Join(tempDir, "state.json")
	githubAPIBaseURL = api.URL
	appState = State{GitHub: defaultGitHubConfig()}

	invalidResponse := httptest.NewRecorder()
	invalidRequest := httptest.NewRequest(http.MethodPost, "/api/github/config", strings.NewReader(`{"token":"invalid-test-token"}`))
	handleGitHubConfig(invalidResponse, invalidRequest)
	if invalidResponse.Code != http.StatusUnauthorized {
		t.Fatalf("invalid token status = %d, want %d", invalidResponse.Code, http.StatusUnauthorized)
	}
	if _, err := os.Stat(githubTokenFile); !os.IsNotExist(err) {
		t.Fatalf("invalid token was persisted: stat error = %v", err)
	}

	validResponse := httptest.NewRecorder()
	validRequest := httptest.NewRequest(http.MethodPost, "/api/github/config", strings.NewReader(`{"token":"valid-test-token"}`))
	handleGitHubConfig(validResponse, validRequest)
	if validResponse.Code != http.StatusOK {
		t.Fatalf("valid token status = %d, want %d: %s", validResponse.Code, http.StatusOK, validResponse.Body.String())
	}
	savedToken, err := os.ReadFile(githubTokenFile)
	if err != nil {
		t.Fatalf("read saved token: %v", err)
	}
	if string(savedToken) != "valid-test-token" {
		t.Fatalf("saved token = %q, want validated token", string(savedToken))
	}

	configResponse := httptest.NewRecorder()
	handleGitHubConfig(configResponse, httptest.NewRequest(http.MethodGet, "/api/github/config", nil))
	var config struct {
		GitHub GitHubConfig `json:"github"`
	}
	if err := json.Unmarshal(configResponse.Body.Bytes(), &config); err != nil {
		t.Fatalf("decode config response: %v", err)
	}
	if !config.GitHub.TokenSet {
		t.Fatal("GitHub config did not report the saved token as connected")
	}

	reposResponse := httptest.NewRecorder()
	handleGitHubRepos(reposResponse, httptest.NewRequest(http.MethodGet, "/api/github/repos", nil))
	if reposResponse.Code != http.StatusOK {
		t.Fatalf("repository status = %d, want %d: %s", reposResponse.Code, http.StatusOK, reposResponse.Body.String())
	}
	var repos struct {
		Repos []struct {
			FullName string `json:"full_name"`
		} `json:"repos"`
	}
	if err := json.Unmarshal(reposResponse.Body.Bytes(), &repos); err != nil {
		t.Fatalf("decode repository response: %v", err)
	}
	if len(repos.Repos) != 1 || repos.Repos[0].FullName != "test-user/demo" {
		t.Fatalf("repositories = %#v, want the test repository", repos.Repos)
	}
}
