package main

import (
	"regexp"
	"sort"
	"strings"
)

// ComposePlan is a safe, read-only summary used by the deployment review UI.
type ComposePlan struct {
	Services  []ComposeService  `json:"services"`
	Variables []ComposeVariable `json:"variables"`
	Warnings  []string          `json:"warnings"`
}
type ComposeService struct {
	Name       string   `json:"name"`
	Image      string   `json:"image,omitempty"`
	Type       string   `json:"type"`
	Public     bool     `json:"public"`
	Migration  bool     `json:"migration,omitempty"`
	Persistent bool     `json:"persistent,omitempty"`
	Ports      []string `json:"ports,omitempty"`
	DependsOn  []string `json:"dependsOn,omitempty"`
}
type ComposeVariable struct {
	Name        string `json:"name"`
	Default     string `json:"-"`
	Requirement string `json:"requirement"`
	HasDefault  bool   `json:"hasDefault"`
}

var composeVarRE = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)(?:(:-|:\?)([^}]*))?\}`)

// AnalyzeCompose performs conservative line-based inspection. It never executes Compose
// or trusts repository-provided commands, making it suitable for pre-deployment review.
func AnalyzeCompose(data []byte) ComposePlan {
	var plan ComposePlan
	seen := map[string]bool{}
	current := -1
	inside := false
	ports := false
	inDependsOn := false
	for _, raw := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if raw == line {
			inside = strings.HasPrefix(line, "services:")
			current = -1
			continue
		}
		if !inside {
			continue
		}
		if len(raw)-len(strings.TrimLeft(raw, " ")) == 2 && strings.HasSuffix(line, ":") && !strings.HasPrefix(line, "#") {
			name := strings.TrimSuffix(line, ":")
			if name != "version" && name != "networks" && name != "volumes" {
				plan.Services = append(plan.Services, ComposeService{Name: name, Type: serviceType(name, "")})
				current = len(plan.Services) - 1
				inDependsOn = false
			}
		}
		if current < 0 {
			continue
		}
		s := &plan.Services[current]
		if !strings.HasPrefix(line, "-") {
			ports = strings.HasPrefix(line, "ports:")
		}
		if strings.HasPrefix(line, "image:") {
			s.Image = strings.TrimSpace(strings.TrimPrefix(line, "image:"))
			s.Type = serviceType(s.Name, s.Image)
		}
		if strings.HasPrefix(line, "command:") || strings.HasPrefix(line, "entrypoint:") {
			if looksLikeMigration(line) {
				s.Migration = true
			}
		}
		if strings.Contains(strings.ToLower(s.Name), "migrate") || strings.Contains(strings.ToLower(s.Name), "migration") || strings.Contains(strings.ToLower(s.Name), "prisma") {
			s.Migration = true
		}
		if strings.HasPrefix(line, "ports:") {
			s.Public = true
			inDependsOn = false
			for _, port := range regexp.MustCompile(`['\"]([^'\"]+)['\"]`).FindAllStringSubmatch(line, -1) {
				s.Ports = append(s.Ports, port[1])
			}
		}
		if strings.HasPrefix(line, "volumes:") {
			s.Persistent = true
		}
		if strings.HasPrefix(line, "depends_on:") {
			inDependsOn = true
			continue
		}
		if inDependsOn && strings.HasPrefix(line, "-") {
			dependency := strings.Trim(strings.TrimSpace(strings.TrimPrefix(line, "-")), "'\"")
			if dependency != "" {
				s.DependsOn = append(s.DependsOn, dependency)
			}
			continue
		}
		if ports && strings.HasPrefix(line, "- ") && strings.Contains(line, ":") {
			s.Ports = append(s.Ports, strings.Trim(line[2:], " '\""))
		}
		if line != "" && !strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "condition:") {
			inDependsOn = false
		}
		for _, m := range composeVarRE.FindAllStringSubmatch(line, -1) {
			if !seen[m[1]] {
				v := ComposeVariable{Name: m[1], Requirement: m[2]}
				if m[2] == ":-" {
					v.Default = m[3]
					v.HasDefault = true
				}
				plan.Variables = append(plan.Variables, v)
				seen[m[1]] = true
			}
		}
		if strings.Contains(line, "privileged: true") || strings.Contains(line, "network_mode: host") || strings.Contains(line, "/var/run/docker.sock") {
			plan.Warnings = append(plan.Warnings, "Service "+s.Name+" requests elevated host access")
		}
	}
	sort.Slice(plan.Services, func(i, j int) bool { return plan.Services[i].Name < plan.Services[j].Name })
	for i := range plan.Services {
		sort.Strings(plan.Services[i].DependsOn)
	}
	sort.Slice(plan.Variables, func(i, j int) bool { return plan.Variables[i].Name < plan.Variables[j].Name })
	return plan
}
func looksLikeMigration(line string) bool {
	v := strings.ToLower(line)
	for _, marker := range []string{"prisma migrate", "alembic upgrade", "manage.py migrate", "knex migrate", "typeorm migration", "rails db:migrate", "flyway migrate"} {
		if strings.Contains(v, marker) {
			return true
		}
	}
	return false
}
func serviceType(name, image string) string {
	v := strings.ToLower(name + " " + image)
	for _, x := range []struct{ k, n string }{{"postgres", "postgresql"}, {"mysql", "mysql"}, {"mongo", "mongodb"}, {"redis", "redis"}, {"rabbitmq", "rabbitmq"}, {"kafka", "kafka"}, {"minio", "minio"}} {
		if strings.Contains(v, x.k) {
			return x.n
		}
	}
	if strings.Contains(v, "api") || strings.Contains(v, "backend") {
		return "backend"
	}
	if strings.Contains(v, "web") || strings.Contains(v, "frontend") {
		return "frontend"
	}
	return "application"
}
