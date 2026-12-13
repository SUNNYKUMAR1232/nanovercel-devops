package main

type PreflightCheck struct {
	Name    string `json:"name"`
	Status  string `json:"status"` // passed | warning | blocked
	Message string `json:"message"`
}

type DeploymentPreflight struct {
	Ready  bool             `json:"ready"`
	Checks []PreflightCheck `json:"checks"`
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
	return out
}
