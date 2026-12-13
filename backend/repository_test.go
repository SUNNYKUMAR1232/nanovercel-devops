package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWorkerPlanLeaseAndPersistence(t *testing.T) {
	old := appState
	defer func() { appState = old }()
	p := Project{ID: "demo", TenantID: "owner", MachineID: "worker", Port: 3002}
	appState = State{Projects: []Project{p}, Machines: []Machine{{TenantID: "owner", ID: "worker", AgentToken: "test-token"}}, Deployments: []DeploymentRecord{{ID: "job", ProjectID: p.ID, MachineID: "worker", Status: "running"}}}
	request := func(id string) int {
		rec := httptest.NewRecorder()
		handleWorkerInspection(rec, httptest.NewRequest("POST", "/api/machines/jobs/inspect", strings.NewReader(`{"token":"test-token","deploymentId":"`+id+`","files":{"frontend":["package.json","script:build","dep:next","next-start"]}}`)))
		return rec.Code
	}
	if request("other") != 409 || request("job") != 200 {
		t.Fatal("invalid lease check")
	}
	d := appState.Deployments[0].detection
	if d == nil || appState.Projects[0].RootDir != "" {
		t.Fatal("selection must remain pending until success")
	}
	changed := p
	changed.StartCmd = "npm run custom"
	d.commit(&changed)
	if changed.RootDir != "" || automaticBuild(changed) {
		t.Fatal("custom settings lost")
	}
	d.commit(&p)
	if !automaticBuild(p) || p.RootDir != "frontend" || p.Stack != "node" {
		t.Fatal(p)
	}
}

func TestRepositoryMonorepo(t *testing.T) {
	tree := map[string]string{
		"backend/requirements.txt":   "fastapi\nuvicorn[standard]",
		"backend/app/main.py":        "",
		"frontend/package.json":      `{"scripts":{"start":"next start -p 3000","build":"next build"},"dependencies":{"next":"14.2.33"}}`,
		"frontend/package-lock.json": "",
		"Dockerfile":                 "", "backend/Dockerfile": "", "frontend/Dockerfile": "", "docker-compose.yml": "",
		"node_modules/ignored/package.json": "{}",
	}
	var names []string
	for name := range tree {
		names = append(names, name)
	}
	files, err := collectRepository(names, func(name string) ([]byte, error) { return []byte(tree[name]), nil })
	if err != nil {
		t.Fatal(err)
	}
	preview := inspectRepository(files)
	if len(preview.Apps) != 2 || len(preview.Containers) != 4 {
		t.Fatal(preview)
	}
	p := Project{Port: 3002}
	p.BuildCmd, p.StartCmd = stackDefaults("", p.Port)
	if _, _, err := planBuild(p, files); err == nil || !strings.Contains(err.Error(), "backend") || !strings.Contains(err.Error(), "frontend") {
		t.Fatal(err)
	}
	p.RootDir = "frontend"
	c, _, err := planBuild(p, files)
	if err != nil || c.Framework != "Next.js" || !strings.Contains(c.Start, "$PORT") || strings.Contains(c.Start, "3000") || !strings.Contains(c.Build, "npm ci") {
		t.Fatal(c, err)
	}
	p.RootDir = "backend"
	c, _, err = planBuild(p, files)
	if err != nil || !strings.Contains(c.Start, "app.main:app") || !strings.Contains(c.Build, "requirements.txt") {
		t.Fatal(c, err)
	}
}

func TestRepositoryValidation(t *testing.T) {
	cases := []struct {
		name               string
		files              repositoryFiles
		root, stack, issue string
	}{
		{"deep Vite", repositoryFiles{"clients/admin/ui": {"package.json", "dep:vite", "script:build"}}, "clients/admin/ui", "frontend-static", ""},
		{"static", repositoryFiles{"site": {"index.html"}}, "site", "static", ""},
		{"Go", repositoryFiles{"cmd/app": {"go.mod", "main.go"}}, "cmd/app", "go", ""},
		{"invalid", repositoryFiles{".": {"package.json", "invalid-json"}}, "", "", "invalid JSON"},
		{"no start", repositoryFiles{".": {"package.json", "script:build"}}, "", "", "start script"},
		{"containers", repositoryFiles{".": {"compose.release.yaml", "Dockerfile"}}, "", "", "compose.release.yaml"},
		{"missing", repositoryFiles{}, "", "", "no supported"},
		{"Python package", repositoryFiles{"api": {"pyproject.toml", "main.py", "dep:uvicorn"}}, "api", "python", ""},
		{"workspace", repositoryFiles{".": {"package.json", "workspaces", "script:start", "script:build"}, "apps/web": {"package.json", "dep:next"}}, ".", "node", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _, err := planBuild(Project{}, tc.files)
			if tc.issue != "" {
				if err == nil || !strings.Contains(err.Error(), tc.issue) {
					t.Fatal(c, err)
				}
				return
			}
			if err != nil || c.Root != tc.root || c.Stack != tc.stack {
				t.Fatal(c, err)
			}
		})
	}
	if automaticBuild(Project{BuildCmd: "npm run custom"}) {
		t.Fatal("custom command overwritten")
	}
	if _, _, err := planBuild(Project{RootDir: "wrong"}, repositoryFiles{"ui": {"package.json", "dep:next"}}); err == nil {
		t.Fatal("ignored explicit directory")
	}
}

func TestRepositoryBranchPreview(t *testing.T) {
	old := githubAPIBaseURL
	defer func() { githubAPIBaseURL = old }()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/org/app/git/trees/feature/app":
			json.NewEncoder(w).Encode(map[string]any{"tree": []any{map[string]string{"mode": "100644", "type": "blob", "path": "ui/package.json", "sha": "abc1234"}}})
		case "/repos/org/app/git/blobs/abc1234":
			w.Write([]byte(`{"dependencies":{"express":"5"},"scripts":{"start":"node app.js"}}`))
		default:
			t.Errorf("unexpected URL %s", r.URL)
			w.WriteHeader(404)
		}
	}))
	defer api.Close()
	githubAPIBaseURL = api.URL
	result, err := githubInspection(context.Background(), "https://github.com/org/app.git", "feature/app", "")
	if err != nil || len(result.Apps) != 1 || result.Apps[0].Framework != "Express" || strings.Contains(result.Apps[0].Build, "npm run build") {
		t.Fatal(result, err)
	}
}
