package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Links are indexed by the authenticated workspace and user, never by email.
type githubLink struct {
	Subject int64
	// RepositoryID is independent of the dashboard sign-in Subject.
	RepositoryID   int64 `json:",omitempty"`
	RepositoryOnly bool  `json:",omitempty"`
	Login          string
	Encrypted      []byte
	AutoWebhook    bool
}

func githubKey(c SessionClaims) string { return c.TenantID + "/" + c.UserID }

func githubCipher(create bool) (cipher.AEAD, error) {
	file := stateFile + ".github.key"
	key, err := os.ReadFile(file)
	if os.IsNotExist(err) && create {
		key = make([]byte, 32)
		if _, err = rand.Read(key); err != nil {
			return nil, err
		}
		f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return nil, err
		}
		_, err = f.Write(key)
		closeErr := f.Close()
		if err != nil {
			return nil, err
		}
		if closeErr != nil {
			return nil, closeErr
		}
	} else if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func githubConnection(c SessionClaims) (githubLink, string) {
	key := githubKey(c)
	mu.RLock()
	link := appState.GitHubLinks[key]
	mu.RUnlock()
	if len(link.Encrypted) == 0 {
		return link, ""
	}
	aead, err := githubCipher(false)
	if err != nil {
		return link, ""
	}
	token, err := aead.Open(nil, nil, link.Encrypted, []byte(key))
	if err != nil {
		return link, ""
	}
	return link, string(token)
}

// Called under mu. Persist identity and credential together or restore both.
func saveGithubLinkLocked(c SessionClaims, link githubLink, token string) error {
	key := githubKey(c)
	if token != "" {
		aead, err := githubCipher(true)
		if err != nil {
			return err
		}
		link.Encrypted = aead.Seal(nil, nil, []byte(token), []byte(key))
	} else {
		link.Encrypted = nil
	}
	if appState.GitHubLinks == nil {
		appState.GitHubLinks = map[string]githubLink{}
	}
	previous, exists := appState.GitHubLinks[key]
	if link.Subject == 0 && token == "" {
		delete(appState.GitHubLinks, key)
	} else {
		appState.GitHubLinks[key] = link
	}
	if err := saveStateLocked(); err != nil {
		if exists {
			appState.GitHubLinks[key] = previous
		} else {
			delete(appState.GitHubLinks, key)
		}
		return err
	}
	return nil
}

var errGitHubAccountUnavailable = errors.New("GitHub account unavailable")

func githubAccount(id int64, login, token string, linkTo *SessionClaims) (SessionClaims, error) {
	denied := errGitHubAccountUnavailable
	if id <= 0 || login == "" || token == "" {
		return SessionClaims{}, denied
	}
	mu.Lock()
	defer mu.Unlock()
	// The callback already verified the initiating session and fresh GitHub
	// authorization. Repository access must never select a dashboard identity.
	if linkTo != nil {
		if linkTo.UserID == "" || linkTo.TenantID == "" {
			return SessionClaims{}, denied
		}
		link := appState.GitHubLinks[githubKey(*linkTo)]
		link.RepositoryID = id
		link.RepositoryOnly = true
		link.Login = login
		if err := saveGithubLinkLocked(*linkTo, link, token); err != nil {
			return SessionClaims{}, err
		}
		return *linkTo, nil
	}
	var c SessionClaims
	pinned := strconv.FormatInt(id, 10) == os.Getenv("NANOVERCEL_GITHUB_USER_ID")
	if pinned {
		c = SessionClaims{UserID: "admin", Email: "admin", TenantID: "default", Role: "owner"}
	}
	for key, link := range appState.GitHubLinks {
		if link.Subject != id {
			continue
		}
		if pinned && key != githubKey(c) {
			return SessionClaims{}, denied
		}
		if key == "default/admin" && !pinned {
			return SessionClaims{}, denied
		}
		if !pinned {
			for _, u := range appState.Users {
				candidate := SessionClaims{UserID: u.ID, TenantID: u.TenantID, Email: u.Email, Role: u.Role}
				if githubKey(candidate) == key {
					c = candidate
					break
				}
			}
			if c.UserID == "" {
				return SessionClaims{}, denied
			}
		}
	}
	oldUsers, oldTenants := appState.Users, appState.Tenants
	if c.UserID == "" {
		if os.Getenv("NANOVERCEL_ALLOW_REGISTRATION") != "true" {
			return SessionClaims{}, denied
		}
		now := time.Now().UTC().Format(time.RFC3339)
		c = SessionClaims{UserID: "u_" + randomHex(12), TenantID: "t_" + randomHex(12), Email: fmt.Sprintf("github:%d", id), Role: "owner"}
		appState.Tenants = append(appState.Tenants, Tenant{ID: c.TenantID, Name: login + "'s Workspace", CreatedAt: now})
		appState.Users = append(appState.Users, TenantUser{ID: c.UserID, Email: c.Email, TenantID: c.TenantID, Role: c.Role, GitHubLogin: login, CreatedAt: now})
	}
	previous := appState.GitHubLinks[githubKey(c)]
	if previous.Subject != 0 && previous.Subject != id {
		return SessionClaims{}, denied
	}
	if previous.RepositoryOnly && previous.RepositoryID != id {
		return c, nil
	}
	link := githubLink{Subject: id, Login: login, AutoWebhook: previous.AutoWebhook}
	if err := saveGithubLinkLocked(c, link, token); err != nil {
		appState.Users, appState.Tenants = oldUsers, oldTenants
		return SessionClaims{}, err
	}
	return c, nil
}

func projectGithub(p Project) (githubLink, string) {
	if p.OwnerUserID == "" || p.TenantID == "" {
		return githubLink{}, ""
	}
	return githubConnection(SessionClaims{UserID: p.OwnerUserID, TenantID: p.TenantID})
}

var githubHTTPS = regexp.MustCompile("^https://github[.]com/[A-Za-z0-9-]+/[A-Za-z0-9_.-]+$")

// Supply authorization only to this Git subprocess and this repository URL.
// Nothing is written into origin, argv, the project environment or build logs.
func authorizeGit(cmd *exec.Cmd, p Project) {
	if !githubHTTPS.MatchString(p.RepoURL) || strings.HasSuffix(p.RepoURL, "/.") || strings.HasSuffix(p.RepoURL, "/..") {
		return
	}
	_, token := projectGithub(p)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_COUNT=2", "GIT_CONFIG_KEY_0=credential.helper", "GIT_CONFIG_VALUE_0=", "GIT_CONFIG_KEY_1=http.followRedirects", "GIT_CONFIG_VALUE_1=false")
	if token == "" {
		return
	}
	auth := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + token))
	cmd.Env = append(cmd.Env, "GIT_CONFIG_COUNT=3", "GIT_CONFIG_KEY_2=http."+p.RepoURL+".extraHeader", "GIT_CONFIG_VALUE_2=Authorization: Basic "+auth)
}
