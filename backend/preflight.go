package main

import "fmt"

type PreflightCheck struct {
	Name    string `json:"name"`
	Status  string `json:"status"` // passed | warning | blocked
	Message string `json:"message"`
}

type DeploymentPreflight struct {
	Ready  bool             `json:"ready"`
	Checks []PreflightCheck `json:"checks"`
}

// EvaluateMachineResources applies conservative startup thresholds without
// pretending to know the stack's exact build footprint.
func EvaluateMachineResources(memTotalMB, diskAvailableMB int64) []PreflightCheck {
	checks := []PreflightCheck{}
	if memTotalMB <= 0 {
		checks = append(checks, PreflightCheck{"memory", "warning", "Machine memory could not be measured."})
	} else if memTotalMB < 1024 {
		checks = append(checks, PreflightCheck{"memory", "warning", "Less than 1 GB RAM: prefer prebuilt images and avoid local builds."})
	} else {
		checks = append(checks, PreflightCheck{"memory", "passed", "Machine has at least 1 GB RAM."})
	}
	if diskAvailableMB <= 0 {
		checks = append(checks, PreflightCheck{"disk", "warning", "Available disk space could not be measured."})
	} else if diskAvailableMB < 2048 {
		checks = append(checks, PreflightCheck{"disk", "warning", "Less than 2 GB free disk space is available."})
	} else {
		checks = append(checks, PreflightCheck{"disk", "passed", "Machine has at least 2 GB free disk space."})
	}
	return checks
}

// EvaluateComposePreflight converts a safe ComposePlan into reviewable checks.
// It deliberately does not inspect or return secret values.
func EvaluateComposePreflight(plan ComposePlan, values map[string]string) DeploymentPreflight {
	out := DeploymentPreflight{Ready: true, Checks: []PreflightCheck{}}
	if len(plan.Services) == 0 {
		out.Ready = false
		out.Checks = append(out.Checks, PreflightCheck{"compose-services", "blocked", "No Compose services were detected."})
	} else {
		out.Checks = append(out.Checks, PreflightCheck{"compose-services", "passed", "Compose services detected."})
	}
	publicServices := 0
	for _, service := range plan.Services {
		if service.Public {
			publicServices++
		}
	}
	if publicServices == 0 {
		out.Checks = append(out.Checks, PreflightCheck{"public-endpoint", "warning", "No public Compose service or published port was detected."})
	} else {
		out.Checks = append(out.Checks, PreflightCheck{"public-endpoint", "passed", fmt.Sprintf("%d public Compose service(s) detected.", publicServices)})
	}
	for _, v := range plan.Variables {
		if v.Requirement == ":?" && values[v.Name] == "" {
			out.Ready = false
			out.Checks = append(out.Checks, PreflightCheck{"env:" + v.Name, "blocked", "Required environment variable is missing."})
			continue
		}
		if values[v.Name] == "" && !v.HasDefault {
			out.Checks = append(out.Checks, PreflightCheck{"env:" + v.Name, "warning", "Environment variable has no configured value or default."})
		} else {
			out.Checks = append(out.Checks, PreflightCheck{"env:" + v.Name, "passed", "Environment variable is configured or has a default."})
		}
	}
	for _, warning := range plan.Warnings {
		out.Checks = append(out.Checks, PreflightCheck{"security", "warning", warning})
	}
	for _, service := range plan.Services {
		if service.Type == "postgresql" || service.Type == "mysql" || service.Type == "mongodb" {
			status, message := "warning", "Stateful service has no declared persistent volume."
			if service.Persistent {
				status, message = "passed", "Stateful service has a declared volume."
			}
			out.Checks = append(out.Checks, PreflightCheck{"volume:" + service.Name, status, message})
		}
	}
	if cycle := composeDependencyCycle(plan.Services); cycle != "" {
		out.Ready = false
		out.Checks = append(out.Checks, PreflightCheck{"dependencies", "blocked", fmt.Sprintf("Dependency cycle detected: %s", cycle)})
	}
	return out
}

func composeDependencyCycle(services []ComposeService) string {
	graph := map[string][]string{}
	for _, service := range services {
		graph[service.Name] = service.DependsOn
	}
	state := map[string]int{}
	stack := []string{}
	var visit func(string) string
	visit = func(name string) string {
		if state[name] == 1 {
			return name
		}
		if state[name] == 2 {
			return ""
		}
		state[name] = 1
		stack = append(stack, name)
		for _, dep := range graph[name] {
			if cycle := visit(dep); cycle != "" {
				return cycle
			}
		}
		stack = stack[:len(stack)-1]
		state[name] = 2
		return ""
	}
	for _, service := range services {
		if cycle := visit(service.Name); cycle != "" {
			return cycle
		}
	}
	return ""
}
