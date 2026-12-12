package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestOpenRouterStream(t *testing.T) {
	data := ": heartbeat\n" +
		"data: {\"choices\":[{\"delta\":{\"content\":\"Hi\",\"reasoning\":\"private\"}}]}\n\n" +
		"data: {\"choices\":[],\"usage\":{\"completion_tokens_details\":{\"reasoning_tokens\":17}}}\n\n"
	var out strings.Builder
	enc := json.NewEncoder(&out)
	if err := relayRouter(strings.NewReader(data+"data: [DONE]\n"), enc.Encode); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "\"reasoningTokens\":17") || !strings.Contains(out.String(), "Hi") || strings.Contains(out.String(), "private") {
		t.Fatal(out.String())
	}
	for _, bad := range []string{data, data + "data: {\"error\":{\"message\":\"failure\"}}\n", "data: [DONE]\n"} {
		if relayRouter(strings.NewReader(bad), enc.Encode) == nil {
			t.Fatal("Expected provider error")
		}
	}
}

func TestRouterContext(t *testing.T) {
	setDemoTestState(t, State{
		Machines: []Machine{{ID: "first", Name: "Staging", TenantID: "a", AgentToken: "excluded"}, {ID: "second", TenantID: "b"}},
		Projects: []Project{{ID: "site", TenantID: "a", MachineID: "first", EnvVars: map[string]string{"KEY": "excluded"}}, {ID: "excluded", TenantID: "a", MachineID: "second"}},
	})
	c := SessionClaims{TenantID: "a", UserID: "owner"}
	if text, ok := machineContext(c, "first"); !ok || !strings.Contains(text, "site") || strings.Contains(text, "excluded") {
		t.Fatal(text)
	}
	for _, id := range []string{"second", "__host__", "unknown"} {
		if _, ok := machineContext(c, id); ok {
			t.Fatal(id)
		}
	}
	t.Setenv("OPENROUTER_API_KEY", "test-key")
	cfg := GroqAIConfig{Provider: "openrouter"}
	normalizeGroqAIConfig(&cfg)
	if !cfg.KeySet || cfg.Model != routerModel || cfg.Provider != "openrouter" {
		t.Fatal(cfg)
	}
}
