package main

import (
	"testing"
)

func TestRetrieveRelevantDocs(t *testing.T) {
	tests := []struct {
		query string
	}{
		{"how do I configure SSL and custom domain"},
		{"postgres database backup snapshot"},
		{"monorepo rootDir frontend backend cors"},
		{"how to deploy a react vite static spa"},
	}

	for _, tc := range tests {
		docs := RetrieveRelevantDocs(tc.query, 3)
		if len(docs) == 0 {
			t.Fatalf("expected non-empty docs for query %q", tc.query)
		}
		ctx, sources := formatRAGContext(docs)
		if ctx == "" || len(sources) == 0 {
			t.Fatalf("expected formatted RAG context for query %q", tc.query)
		}
	}
}

func TestNanoVercelGuides(t *testing.T) {
	for query, want := range map[string]string{
		"web analytics tracking script pageviews": "guide:analytics",
		"default terminal machine picker": "guide:terminal",
		"automation github webhooks subdomains": "guide:automation",
		"what is NanoVercel control plane": "guide:overview",
	} {
		found := false
		for _, doc := range RetrieveRelevantDocs(query, 3) {
			found = found || doc.ID == want
		}
		if !found {
			t.Errorf("missing %s for %q", want, query)
		}
	}
}

func TestSanitizeAIActions(t *testing.T) {
	in := []AIAction{
		{Action: "restart_project", ProjectID: "app1"},
		{Action: "fake_hallucinated_cmd", ProjectID: "app1"},
		{Action: "sync_caddy", Label: "Sync Caddy"},
	}
	out := sanitizeAIActions(in)
	if len(out) != 2 {
		t.Fatalf("expected 2 valid actions, got %d", len(out))
	}
	if out[0].Label != "restart project" {
		t.Errorf("expected default label 'restart project', got %q", out[0].Label)
	}
	if out[1].Label != "Sync Caddy" {
		t.Errorf("expected preserved label 'Sync Caddy', got %q", out[1].Label)
	}
}

func TestExtractChatJSON(t *testing.T) {
	fenced := "```json\n{\"answer\":\"Use sync_caddy\",\"actions\":[{\"action\":\"sync_caddy\",\"label\":\"Sync\"}]}\n```"
	ans, acts := extractChatJSON(fenced)
	if ans != "Use sync_caddy" {
		t.Errorf("unexpected answer: %q", ans)
	}
	if len(acts) != 1 || acts[0].Action != "sync_caddy" {
		t.Errorf("unexpected actions: %+v", acts)
	}
}
