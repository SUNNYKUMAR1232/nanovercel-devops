package main

import "testing"

func TestEvaluateComposePreflightBlocksRequiredSecret(t *testing.T) {
	plan := AnalyzeCompose([]byte("services:\n  db:\n    image: postgres\n    environment:\n      POSTGRES_PASSWORD: ${DB_PASSWORD:?required}"))
	result := EvaluateComposePreflight(plan, map[string]string{})
	if result.Ready {
		t.Fatal("expected missing required variable to block deployment")
	}
	if len(result.Checks) < 2 {
		t.Fatalf("checks=%+v", result.Checks)
	}
}

func TestEvaluateComposePreflightAcceptsConfiguredSecret(t *testing.T) {
	plan := AnalyzeCompose([]byte("services:\n  web:\n    image: nginx\n    environment:\n      TOKEN: ${TOKEN:?required}"))
	result := EvaluateComposePreflight(plan, map[string]string{"TOKEN": "configured"})
	if !result.Ready {
		t.Fatalf("expected ready result: %+v", result)
	}
}

func TestEvaluateComposePreflightChecksStatefulVolume(t *testing.T) {
	plan := AnalyzeCompose([]byte("services:\n  db:\n    image: postgres:16"))
	result := EvaluateComposePreflight(plan, nil)
	for _, check := range result.Checks {
		if check.Name == "volume:db" && check.Status != "warning" {
			t.Fatalf("expected volume warning: %+v", check)
		}
	}
}

func TestEvaluateComposePreflightBlocksDependencyCycle(t *testing.T) {
	plan := ComposePlan{Services: []ComposeService{{Name: "api", DependsOn: []string{"worker"}}, {Name: "worker", DependsOn: []string{"api"}}}}
	result := EvaluateComposePreflight(plan, nil)
	if result.Ready {
		t.Fatal("expected dependency cycle to block")
	}
}

func TestEvaluateMachineResources(t *testing.T) {
	checks := EvaluateMachineResources(512, 1024)
	if checks[0].Status != "warning" || checks[1].Status != "warning" {
		t.Fatalf("checks=%+v", checks)
	}
	checks = EvaluateMachineResources(4096, 8192)
	if checks[0].Status != "passed" || checks[1].Status != "passed" {
		t.Fatalf("checks=%+v", checks)
	}
}

func TestEvaluateComposePreflightReportsPublicEndpoint(t *testing.T) {
	plan := ComposePlan{Services: []ComposeService{{Name: "web", Public: true}}}
	result := EvaluateComposePreflight(plan, nil)
	for _, check := range result.Checks {
		if check.Name == "public-endpoint" && check.Status != "passed" {
			t.Fatalf("unexpected endpoint check: %+v", check)
		}
	}
}
