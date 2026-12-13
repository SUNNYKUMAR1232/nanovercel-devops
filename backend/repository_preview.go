package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"
)

var githubSegment = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)

func githubInspection(ctx context.Context, repo, branch, token string, selection ...string) (inspection, error) {
	owner, name, ok := parseGitHubOwnerRepo(repo)
	if !ok || !githubSegment.MatchString(owner) || !githubSegment.MatchString(name) || !validGitBranchName(branch) {
		return inspection{}, errors.New("Enter a GitHub repository and valid branch.")
	}
	base := strings.TrimRight(githubAPIBaseURL, "/") + "/repos/" + owner + "/" + name + "/git/"
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	get := func(endpoint, accept string, max int64) ([]byte, error) {
		req, err := http.NewRequestWithContext(ctx, "GET", base+endpoint, nil)
		if err != nil {
			return nil, err
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		req.Header.Set("Accept", accept)
		res, err := client.Do(req)
		if err != nil {
			return nil, errors.New("GitHub did not respond. Retry the repository check.")
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			return nil, fmt.Errorf("GitHub returned HTTP %d. Check the repository, branch and access, then retry.", res.StatusCode)
		}
		data, err := io.ReadAll(io.LimitReader(res.Body, max+1))
		if err != nil || int64(len(data)) > max {
			return nil, errors.New("Repository exceeds preview limits. Set the root manually for checkout validation.")
		}
		return data, nil
	}
	data, err := get("trees/"+url.PathEscape(branch)+"?recursive=1", "application/vnd.github+json", 8<<20)
	if err != nil {
		return inspection{}, err
	}
	var tree struct {
		Truncated bool
		Tree      []struct{ Path, Type, SHA, Mode string }
	}
	if json.Unmarshal(data, &tree) != nil || tree.Truncated {
		return inspection{}, errors.New("GitHub returned an incomplete file list. Set the root manually.")
	}
	blobs := map[string]string{}
	var names []string
	for _, file := range tree.Tree {
		if file.Type == "blob" && strings.HasPrefix(file.Mode, "100") && manifestPath(file.Path) && validGitCommit(file.SHA) {
			blobs[file.Path] = file.SHA
			names = append(names, file.Path)
		}
	}
	count := 0
	files, err := collectRepository(names, func(name string) ([]byte, error) {
		count++
		if count > 24 {
			return nil, errors.New("too many manifests")
		}
		return get("blobs/"+blobs[name], "application/vnd.github.raw+json", 1<<20)
	})
	if err != nil {
		return inspection{}, err
	}
	result := inspectRepository(files)
	for _, file := range result.Containers {
		if !isComposeFileName(path.Base(file)) {
			continue
		}
		if len(selection) > 0 && selection[0] != "" {
			if file == selection[0] {
				result.ComposeFile = file
				break
			}
			continue
		}
		if result.ComposeFile == "" {
			result.ComposeFile = file
		}
		if regexp.MustCompile(`(?i)^(docker-)?compose\.(release|prod|production)\.ya?ml$`).MatchString(file) {
			result.ComposeFile = file
			break
		}
	}
	if name := result.ComposeFile; name != "" {
		data, fetchErr := get("blobs/"+blobs[name], "application/vnd.github.raw+json", 1<<20)
		if fetchErr == nil {
			plan := AnalyzeCompose(data)
			result.Compose = &plan
			check := EvaluateComposePreflight(plan, nil)
			result.Preflight = &check
		}
	}
	return result, nil
}

func handleRepositoryPreview(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.WriteHeader(405)
		return
	}
	var req struct{ RepoURL, Branch, ComposeFile string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req) != nil {
		w.WriteHeader(400)
		return
	}
	claims, ok := getRequestClaims(r)
	if !ok {
		w.WriteHeader(401)
		return
	}
	_, token := githubConnection(claims)
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	result, err := githubInspection(ctx, strings.TrimSpace(req.RepoURL), strings.TrimSpace(req.Branch), token, req.ComposeFile)
	if err != nil {
		writeJSON(w, 422, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, 200, result)
}
