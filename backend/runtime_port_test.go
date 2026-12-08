package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNormalizeFrameworkStartPort(t *testing.T) {
	tests := []struct {
		name      string
		script    string
		want      string
		supported bool
	}{
		{
			name:      "Next short port flag",
			script:    "next start -p 3000",
			want:      "next start -p 3002",
			supported: true,
		},
		{
			name:      "Next equals port flag",
			script:    "npx next start --port=3000",
			want:      "npx next start --port=3002",
			supported: true,
		},
		{
			name:      "framework environment assignment",
			script:    "PORT=3000 next start",
			want:      "PORT=3002 next start",
			supported: true,
		},
		{
			name:      "Vite preview port",
			script:    "vite preview --port 4173",
			want:      "vite preview --port 3002",
			supported: true,
		},
		{
			name:   "unknown command is not rewritten",
			script: "node server.js --port 3000",
			want:   "node server.js --port 3000",
		},
		{
			name:      "framework without fixed port uses environment",
			script:    "next start",
			want:      "next start",
			supported: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, supported := normalizeFrameworkStartPort(test.script, 3002)
			if got != test.want {
				t.Fatalf("normalized script = %q, want %q", got, test.want)
			}
			if supported != test.supported {
				t.Fatalf("supported = %t, want %t", supported, test.supported)
			}
		})
	}
}

func TestAdaptNodePackageStartPort(t *testing.T) {
	workDir := t.TempDir()
	packagePath := filepath.Join(workDir, "package.json")
	initial := `{"name":"demo","scripts":{"start":"next start -p 3000"}}`
	if err := os.WriteFile(packagePath, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}
	var logs []string
	adaptNodePackageStartPort(Project{StartCmd: "npm run start", Port: 3002}, workDir, func(line string) {
		logs = append(logs, line)
	})

	updated, err := os.ReadFile(packagePath)
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Scripts map[string]string `json:"scripts"`
	}
	if err := json.Unmarshal(updated, &manifest); err != nil {
		t.Fatal(err)
	}
	if got := manifest.Scripts["start"]; got != "next start -p 3002" {
		t.Fatalf("start script = %q, want assigned port", got)
	}
	if len(logs) != 1 || !strings.Contains(logs[0], "3002") {
		t.Fatalf("adaptation logs = %#v, want assigned-port notice", logs)
	}
}

func TestUnsupportedPortScriptLogsActionableWarning(t *testing.T) {
	workDir := t.TempDir()
	packagePath := filepath.Join(workDir, "package.json")
	initial := `{"name":"demo","scripts":{"start":"node server.js --port 3000"}}`
	if err := os.WriteFile(packagePath, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}
	var logs []string
	adaptNodePackageStartPort(Project{StartCmd: "npm run start", Port: 3002}, workDir, func(line string) {
		logs = append(logs, line)
	})

	updated, err := os.ReadFile(packagePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(updated) != initial {
		t.Fatalf("unsupported start script was unexpectedly changed: %s", updated)
	}
	if len(logs) != 1 || !strings.Contains(logs[0], "honor PORT") {
		t.Fatalf("adaptation logs = %#v, want actionable warning", logs)
	}
}

func TestSystemdStartCommandOverridesProjectEnvironmentFile(t *testing.T) {
	unit := renderSystemdUnit(Project{
		Name:        "demo",
		Port:        3002,
		StartCmd:    "npm run start",
		ServiceName: "nv-demo",
	}, "/home/ubuntu/apps/demo")

	if !strings.Contains(unit, "ExecStart=/bin/bash -lc 'export PORT=3002 NODE_ENV=production; exec npm run start'") {
		t.Fatalf("systemd start command must set the assigned port after loading .env:\n%s", unit)
	}
}

func TestDefaultNpmBuildInstallIncludesDevDependencies(t *testing.T) {
	wantInstall := "if [ -f package-lock.json ]; then npm ci --include=dev --no-audit --no-fund; else npm install --include=dev --no-audit --no-fund; fi"
	build, _ := stackDefaults("node", 3002)
	if !strings.HasPrefix(build, wantInstall+" && ") {
		t.Fatalf("default build command = %q, want clean install with dev dependencies", build)
	}

	legacyBuild := "npm install --no-audit --no-fund && npm run build && npm prune --omit=dev"
	if got := normalizeDefaultNpmBuildCommand(legacyBuild); got != build {
		t.Fatalf("normalized legacy build = %q, want %q", got, build)
	}
	customBuild := "npm install --no-audit --no-fund --legacy-peer-deps && npm run build"
	if got := normalizeDefaultNpmBuildCommand(customBuild); got != customBuild {
		t.Fatalf("custom build command was changed: %q", got)
	}
}
