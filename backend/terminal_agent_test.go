package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAgentTerminalIsolation(t *testing.T) {
	old := appState.Machines
	defer func() { appState.Machines = old; delete(terminals, "agent-a") }()
	t.Setenv("NANOVERCEL_TERMINAL_SSH", "")
	appState.Machines = []Machine{{ID: "agent-a", TenantID: "a", AgentToken: "alpha", LastSeen: time.Now().UTC().Format(time.RFC3339)}, {ID: "agent-b", TenantID: "b", AgentToken: "beta"}}
	terminals["agent-a"] = &agentTerminal{seen: time.Now(), requests: make(chan *agentCommand)}
	for tenant, want := range map[string]int{"a": 200, "b": 404} {
		if _, got, _ := terminalTarget(SessionClaims{TenantID: tenant, Role: "owner"}, "agent-a"); got != want {
			t.Fatal(got)
		}
	}
	post := func(body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		handleAgentTerminal(w, httptest.NewRequest("POST", "/api/machines/terminal", strings.NewReader(body)))
		return w
	}
	if post(`{"token":"wrong"}`).Code != 401 {
		t.Fatal("invalid token accepted")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	chunks := make(chan terminalChunk, 4)
	done := make(chan struct{})
	go func() {
		defer close(done)
		runAgentTerminal(ctx, "agent-a", "pwd", "~", false, func(c terminalChunk) { chunks <- c })
	}()
	defer func() { cancel(); <-done }()
	var job agentCommand
	if json.Unmarshal(post(`{"token":"alpha"}`).Body.Bytes(), &job) != nil || job.Command != "pwd" || job.ID == "" {
		t.Fatal("missing command")
	}
	result := `","id":"` + job.ID + `","chunk":{"type":"exit","code":2}}`
	if post(`{"token":"beta`+result).Code != 409 {
		t.Fatal("foreign result accepted")
	}
	if post(`{"token":"alpha`+result).Code != 200 {
		t.Fatal("result rejected")
	}
	<-done
	if len(chunks) != 2 || (<-chunks).Type != "cwd" || (<-chunks).Code != 2 {
		t.Fatal("unexpected response")
	}
}
