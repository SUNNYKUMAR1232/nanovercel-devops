package main

import (
	"errors"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
)

func containerStack(stack string) bool {
	return stack == "docker" || stack == "docker-image" || stack == "compose"
}

var registryReference = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.:/@-]{0,254}$`)
var composeServiceName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)

func composeChanged(a, b Project) bool {
	return a.ComposeFile != b.ComposeFile || a.ComposePublicService != b.ComposePublicService || !slices.Equal(a.MigrationServices, b.MigrationServices)
}

// Also normalize the job copy for legacy projects saved with npm defaults.
func normalizeDeployment(p *Project) error {
	if p.Stack != "compose" {
		p.ComposeFile, p.ComposePublicService, p.MigrationServices = "", "", nil
	}
	if !containerStack(p.Stack) {
		return nil
	}
	p.BuildCmd, p.PublishDir, p.DetectedCommands = "", "", ""
	if p.Stack == "docker-image" {
		p.StartCmd = strings.TrimSpace(p.StartCmd)
		if !registryReference.MatchString(p.StartCmd) {
			return errors.New("enter a valid registry image reference")
		}
	} else {
		p.StartCmd = ""
	}
	if p.Stack != "docker" {
		p.RootDir = ""
	}
	if p.Stack != "compose" {
		return nil
	}
	if p.ComposeFile == "" {
		p.ComposeFile = "compose.yaml"
	}
	if len(p.ComposeFile) > 512 || !fs.ValidPath(p.ComposeFile) || strings.ContainsAny(p.ComposeFile, "\\:\x00\r\n") || !isComposeFileName(path.Base(p.ComposeFile)) {
		return errors.New("select a repository-relative Compose file")
	}
	if p.ComposePublicService != "" && !composeServiceName.MatchString(p.ComposePublicService) {
		return errors.New("invalid Compose public service")
	}
	if len(p.MigrationServices) > 16 {
		return errors.New("too many Compose migrations")
	}
	seen := map[string]bool{}
	for _, name := range p.MigrationServices {
		if !composeServiceName.MatchString(name) || seen[name] {
			return errors.New("invalid or duplicate Compose migration service")
		}
		seen[name] = true
	}
	return nil
}
