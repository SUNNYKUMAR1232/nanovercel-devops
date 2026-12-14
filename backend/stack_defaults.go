package main

import (
	"fmt"
	"strings"
)

func defaultRoleForStack(stack string) string {
	switch stack {
	case "frontend-static", "static":
		return "frontend"
	case "python", "go":
		return "backend"
	default:
		return "fullstack"
	}
}

func normalizeRole(role, stack string) (string, error) {
	r := strings.ToLower(strings.TrimSpace(role))
	if r == "" {
		return defaultRoleForStack(stack), nil
	}
	switch r {
	case "fullstack", "frontend", "backend":
		return r, nil
	default:
		return "", fmt.Errorf("role must be fullstack, frontend, or backend")
	}
}

func defaultPublishDirForStack(stack string) string {
	switch stack {
	case "frontend-static":
		return "dist"
	case "static":
		return "."
	default:
		return ""
	}
}

func validateProjectPort(stack string, port int) error {
	if isStaticStack(stack) {
		if port != 0 && (port < 1024 || port > 65535) {
			return fmt.Errorf("Port must be 0 or between 1024 and 65535 for static projects")
		}
		return nil
	}
	if port < 1024 || port > 65535 {
		return fmt.Errorf("Port must be between 1024 and 65535")
	}
	return nil
}

func npmInstallCommand() string {
	return "if [ -f package-lock.json ]; then npm ci --include=dev --no-audit --no-fund; else npm install --include=dev --no-audit --no-fund; fi"
}

func normalizeDefaultNpmBuildCommand(buildCmd string) string {
	const defaultInstall = "npm install --no-audit --no-fund"
	buildCmd = strings.TrimSpace(buildCmd)
	if buildCmd != defaultInstall && !strings.HasPrefix(buildCmd, defaultInstall+" &&") {
		return buildCmd
	}
	return npmInstallCommand() + strings.TrimPrefix(buildCmd, defaultInstall)
}

func stackDefaults(stack string, port int) (string, string) {
	if containerStack(stack) {
		return "", ""
	}
	npmInstall := npmInstallCommand()
	switch stack {
	case "frontend-static":
		return npmInstall + " && npm run build && rm -rf node_modules",
			""
	case "nextjs-standalone":
		return npmInstall + " && npx prisma generate && npx prisma db push && npm run build && cp -r .next/static .next/standalone/.next/static && (test -d public && cp -r public .next/standalone/public || true) && rm -rf node_modules .next/cache",
			fmt.Sprintf("HOSTNAME=127.0.0.1 PORT=%d node .next/standalone/server.js", port)
	case "python":
		return "python3 -m venv .venv && .venv/bin/pip install -r requirements.txt",
			fmt.Sprintf(".venv/bin/uvicorn main:app --host 127.0.0.1 --port %d", port)
	case "go":
		return "go build -ldflags='-s -w' -o app .",
			"./app"
	case "static":
		return "", ""
	case "node":
		return npmInstall + " && npm run build && npm prune --omit=dev",
			"npm run start"
	default:
		return npmInstall + " && npm run build && npm prune --omit=dev",
			"npm run start"
	}
}
