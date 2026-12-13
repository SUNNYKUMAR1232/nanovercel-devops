package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Only manifest names and known features cross the worker boundary. Never
// accept a command or a script body from a repository inspection response.
type repositoryFiles map[string][]string

type appChoice struct {
	Root         string   `json:"rootDir"`
	Framework    string   `json:"framework"`
	Stack        string   `json:"stack"`
	Build        string   `json:"buildCmd"`
	Start        string   `json:"startCmd"`
	Publish      string   `json:"publishDir,omitempty"`
	Issue        string   `json:"issue,omitempty"`
	Dependencies []string `json:"dependencies,omitempty"`
}
type inspection struct {
	ComposeFile string               `json:"composeFile,omitempty"`
	Apps        []appChoice          `json:"apps"`
	Containers  []string             `json:"containers"`
	Compose     *ComposePlan         `json:"compose,omitempty"`
	Preflight   *DeploymentPreflight `json:"preflight,omitempty"`
}

var rootPattern = regexp.MustCompile(`^[a-zA-Z0-9._@+ /-]+$`)
var markers = []string{"package.json", "package-lock.json", "pnpm-lock.yaml", "yarn.lock", "bun.lock", "bun.lockb", "requirements.txt", "pyproject.toml", "main.py", "app.py", "manage.py", "go.mod", "main.go", "server.js", "index.js", "index.html", "Dockerfile", "compose.yml", "compose.yaml", "docker-compose.yml", "docker-compose.yaml"}

func isComposeFileName(name string) bool {
	return regexp.MustCompile(`^(?:docker-)?compose(?:\.[a-z0-9_-]+)?\.ya?ml$`).MatchString(strings.ToLower(name))
}

func manifestPath(name string) bool {
	if len(name) > 512 || !rootPattern.MatchString(name) || !filepath.IsLocal(name) || path.Clean(name) != name {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if slices.Contains([]string{".git", "node_modules", "vendor", ".venv", "venv", ".next", "dist", "build", "coverage", "__pycache__"}, part) {
			return false
		}
	}
	base := path.Base(name)
	return slices.Contains(markers, base) || strings.HasPrefix(base, "Dockerfile.") || isComposeFileName(base)
}

func collectRepository(files []string, read func(string) ([]byte, error)) (repositoryFiles, error) {
	result := repositoryFiles{}
	for _, name := range files {
		if !manifestPath(name) {
			continue
		}
		dir := path.Dir(name)
		file := path.Base(name)
		result[dir] = append(result[dir], file)
		if !slices.Contains([]string{"package.json", "requirements.txt", "pyproject.toml"}, file) {
			continue
		}
		data, err := read(name)
		if err != nil {
			return nil, fmt.Errorf("cannot inspect %s. Check branch, access and manifest size", name)
		}
		if file == "package.json" {
			var pkg struct {
				Scripts                       map[string]string
				Dependencies, DevDependencies map[string]any
				Workspaces                    any
			}
			if json.Unmarshal(data, &pkg) != nil {
				result[dir] = append(result[dir], "invalid-json")
				continue
			}
			for _, script := range []string{"build", "start"} {
				if strings.TrimSpace(pkg.Scripts[script]) != "" {
					result[dir] = append(result[dir], "script:"+script)
				}
			}
			if pkg.Workspaces != nil {
				result[dir] = append(result[dir], "workspaces")
			}
			if start := strings.TrimSpace(pkg.Scripts["start"]); start == "next start" || strings.HasPrefix(start, "next start ") {
				result[dir] = append(result[dir], "next-start")
			}
			for _, dep := range []string{"next", "vite", "react-scripts", "express", "nuxt", "astro", "@nestjs/core", "fastify", "react", "vue"} {
				if pkg.Dependencies[dep] != nil || pkg.DevDependencies[dep] != nil {
					result[dir] = append(result[dir], "dep:"+dep)
				}
			}
		} else {
			for _, dep := range []string{"fastapi", "uvicorn", "flask", "django", "gunicorn"} {
				if strings.Contains(strings.ToLower(string(data)), dep) {
					result[dir] = append(result[dir], "dep:"+dep)
				}
			}
		}
	}
	return result, nil
}

func inspectRepository(files repositoryFiles) inspection {
	result := inspection{Apps: []appChoice{}, Containers: []string{}}
	for dir, list := range files {
		if dir != "." && !manifestPath(dir+"/package.json") {
			continue
		}
		has := func(s string) bool { return slices.Contains(list, s) }
		c := appChoice{Root: dir}
		for _, name := range list {
			if strings.HasPrefix(name, "Dockerfile") || isComposeFileName(name) {
				result.Containers = append(result.Containers, path.Join(dir, name))
			}
			if strings.HasPrefix(name, "dep:") {
				c.Dependencies = append(c.Dependencies, strings.TrimPrefix(name, "dep:"))
			}
		}
		switch {
		case has("package.json"):
			c.Framework, c.Stack = "Node.js", "node"
			c.Build = npmInstallCommand()
			if has("script:build") {
				c.Build += " && npm run build"
			}
			if has("script:start") {
				c.Start = "npm run start"
			} else if has("server.js") {
				c.Start = "node server.js"
			} else if has("index.js") {
				c.Start = "node index.js"
			}
			switch {
			case has("dep:next"):
				c.Framework = "Next.js"
				if !has("script:build") {
					c.Build += " && ./node_modules/.bin/next build"
				}
				if !has("script:start") || has("next-start") {
					c.Start = "./node_modules/.bin/next start -p \"$PORT\""
				}
			case has("dep:vite") && c.Start == "":
				c.Framework, c.Stack, c.Publish = "Vite", "frontend-static", "dist"
			case has("dep:react-scripts"):
				c.Framework, c.Stack, c.Publish, c.Start = "Create React App", "frontend-static", "build", ""
			case has("dep:express"):
				c.Framework = "Express"
			case has("dep:fastify"):
				c.Framework = "Fastify"
			case has("dep:@nestjs/core"):
				c.Framework = "NestJS"
			case has("dep:nuxt"):
				c.Framework = "Nuxt"
			case has("workspaces"):
				c.Framework = "npm workspaces"
			}
			if c.Stack == "frontend-static" && !has("script:build") {
				c.Issue = "Add a build script or provide a custom build command."
			}
			if c.Stack == "node" && c.Start == "" {
				c.Issue = "No start script or server entry point. Select an application folder or set a custom start command."
			}
			if c.Stack == "node" && has("script:build") {
				c.Build += " && npm prune --omit=dev"
			}
			if !has("package-lock.json") && (has("pnpm-lock.yaml") || has("yarn.lock") || has("bun.lock") || has("bun.lockb")) {
				c.Issue = "Non-npm lockfile detected. Configure the matching package manager and custom build and start commands."
			}
			if has("invalid-json") {
				c.Issue = "Fix invalid JSON in " + path.Join(dir, "package.json") + "."
			}
		case has("requirements.txt") || has("pyproject.toml"):
			c.Framework, c.Stack = "Python", "python"
			c.Build = "python3 -m venv .venv && .venv/bin/pip install "
			if has("requirements.txt") {
				c.Build += "-r requirements.txt"
			} else {
				c.Build += "."
			}
			module := ""
			if has("main.py") {
				module = "main"
			} else if slices.Contains(files[path.Join(dir, "app")], "main.py") {
				module = "app.main"
			} else if has("app.py") {
				module = "app"
			}
			switch {
			case has("dep:fastapi") || has("dep:uvicorn"):
				c.Framework = "FastAPI / ASGI"
				if module != "" {
					c.Start = ".venv/bin/uvicorn " + module + ":app --host 127.0.0.1 --port \"$PORT\""
				}
				if !has("dep:uvicorn") {
					c.Issue = "Add uvicorn to Python dependencies or provide a custom startup command."
				}
			case has("manage.py"):
				c.Framework = "Django"
			case has("dep:flask"):
				c.Framework = "Flask"
				if module != "" && has("dep:gunicorn") {
					c.Start = ".venv/bin/gunicorn --bind 0.0.0.0:\"$PORT\" " + module + ":app"
				}
			}
			if c.Start == "" {
				c.Issue = "Set the Python start command for your application module and assigned $PORT."
			}
		case has("go.mod"):
			c.Framework, c.Stack = "Go", "go"
			c.Build, c.Start = stackDefaults("go", 0)
			if !has("main.go") {
				c.Issue = "Set a custom Go build command pointing to the executable package."
			}
		case has("index.html"):
			c.Framework, c.Stack, c.Publish = "Static HTML", "static", "."
		default:
			continue
		}
		result.Apps = append(result.Apps, c)
	}
	slices.SortFunc(result.Apps, func(a, b appChoice) int { return strings.Compare(a.Root, b.Root) })
	slices.Sort(result.Containers)
	return result
}

func chooseApp(p Project, r inspection) (appChoice, error) {
	var viable []appChoice
	var options []string
	for _, c := range r.Apps {
		options = append(options, c.Root+" ("+c.Framework+")")
		if p.RootDir != "" && path.Clean(strings.ReplaceAll(p.RootDir, "\\", "/")) != c.Root {
			continue
		}
		if p.Stack != "" && p.Stack != "node" && p.Stack != "nextjs-standalone" && p.Stack != c.Stack {
			continue
		}
		if p.Stack == "nextjs-standalone" && c.Framework != "Next.js" {
			continue
		}
		if p.Stack == "node" && c.Stack != "node" {
			continue
		}
		if c.Issue == "" {
			if c.Root == "." {
				return c, nil
			}
			viable = append(viable, c)
		} else if p.RootDir != "" || len(r.Apps) == 1 {
			return appChoice{}, fmt.Errorf("%s (%s): %s", c.Root, c.Framework, c.Issue)
		}
	}
	if len(viable) == 1 {
		return viable[0], nil
	}
	if len(options) > 0 {
		return appChoice{}, fmt.Errorf("set Repository root directory and matching runtime in Project settings. Available apps: %s. Deploy each service separately", strings.Join(options, ", "))
	}
	if len(r.Containers) > 0 {
		return appChoice{}, fmt.Errorf("container configuration found (%s). Configure a custom container build and startup or select a source app. Docker is not run automatically", strings.Join(r.Containers, ", "))
	}
	return appChoice{}, fmt.Errorf("no supported app found. Check the branch, add a package.json, Python manifest, go.mod or index.html, or configure custom commands")
}

func automaticBuild(p Project) bool {
	if p.Stack == "compose" {
		return false
	}
	if p.DetectedCommands != "" && p.DetectedCommands == commandSignature(p) {
		return true
	}
	build, start := stackDefaults(p.Stack, p.Port)
	return p.Stack != "docker" && p.Stack != "docker-image" && p.Stack != "custom" && (p.BuildCmd == "" || normalizeDefaultNpmBuildCommand(p.BuildCmd) == build) && (p.StartCmd == "" || p.StartCmd == start)
}

func commandSignature(p Project) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join([]string{p.Stack, p.BuildCmd, p.StartCmd}, "\x00"))))
}

type runtimeDetection struct {
	before string
	choice appChoice
}

func projectSignature(p Project) string {
	return strings.Join([]string{p.RepoURL, p.Branch, p.RootDir, p.PublishDir, fmt.Sprint(p.Port), commandSignature(p)}, "\x00")
}

func (d *runtimeDetection) commit(p *Project) {
	if d != nil && d.choice.Stack != "" && d.before == projectSignature(*p) {
		applyChoice(p, d.choice)
	}
}

func planBuild(p Project, files repositoryFiles) (appChoice, string, error) {
	r := inspectRepository(files)
	note := fmt.Sprintf("Detected %d application(s).", len(r.Apps))
	if len(r.Containers) > 0 {
		note += " Container files: " + strings.Join(r.Containers, ", ")
	}
	if !automaticBuild(p) {
		return appChoice{}, note + " Using custom commands.", nil
	}
	c, err := chooseApp(p, r)
	if err != nil {
		return c, note, err
	}
	if p.Stack == "nextjs-standalone" {
		c.Stack = p.Stack
		c.Build, c.Start = stackDefaults(p.Stack, p.Port)
	}
	if p.PublishDir != "" && p.PublishDir != defaultPublishDirForStack(p.Stack) {
		c.Publish = p.PublishDir
	}
	return c, note + " Selected " + c.Framework + " in " + c.Root + ".", nil
}

func inspectCheckout(p *Project, log func(string)) error {
	if !automaticBuild(*p) {
		return nil
	}
	cmd := exec.Command("git", "-C", p.AppDir, "ls-tree", "-r", "--name-only", "-z", "HEAD")
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("could not list the checked-out revision: %w", err)
	}
	root, err := os.OpenRoot(p.AppDir)
	if err != nil {
		return err
	}
	defer root.Close()
	files, err := collectRepository(strings.Split(string(out), "\x00"), func(name string) ([]byte, error) {
		f, e := root.Open(name)
		if e != nil {
			return nil, e
		}
		defer f.Close()
		return io.ReadAll(io.LimitReader(f, 1<<20))
	})
	if err != nil {
		return err
	}
	c, note, err := planBuild(*p, files)
	log(note)
	if err != nil {
		return err
	}
	applyChoice(p, c)
	return nil
}

func applyChoice(p *Project, c appChoice) {
	p.RootDir, p.Stack, p.BuildCmd, p.StartCmd, p.PublishDir = c.Root, c.Stack, c.Build, c.Start, c.Publish
	p.DetectedCommands = commandSignature(*p)
}

func handleWorkerInspection(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Token, DeploymentID string
		Files               repositoryFiles
	}
	if r.Method != "POST" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(&body) != nil {
		w.WriteHeader(400)
		return
	}
	machine, ok := authenticateMachineToken(body.Token)
	if !ok {
		w.WriteHeader(401)
		return
	}
	mu.RLock()
	var project Project
	for _, d := range appState.Deployments {
		if d.ID == body.DeploymentID && d.MachineID == machine.ID && d.Status == "running" {
			for _, p := range appState.Projects {
				if p.ID == d.ProjectID && p.TenantID == machine.TenantID {
					project = p
					break
				}
			}
			break
		}
	}
	mu.RUnlock()
	if project.ID == "" {
		w.WriteHeader(409)
		return
	}
	c, note, err := planBuild(project, body.Files)
	if err != nil {
		writeJSON(w, 200, map[string]any{"note": note, "error": err.Error()})
		return
	}
	mu.Lock()
	for i := range appState.Deployments {
		d := &appState.Deployments[i]
		if d.ID == body.DeploymentID && d.MachineID == machine.ID && d.Status == "running" {
			d.detection = &runtimeDetection{projectSignature(project), c}
		}
	}
	mu.Unlock()
	writeJSON(w, 200, map[string]any{"note": note, "choice": c})
}
