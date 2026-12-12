package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"
)

// One outstanding command per agent. Nothing is persisted or replayed.
type agentCommand struct {
	ID      string             `json:"id"`
	Command string             `json:"command"`
	Result  chan terminalChunk `json:"-"`
}
type agentTerminal struct {
	seen     time.Time
	requests chan *agentCommand
	active   *agentCommand
}

var terminalMu sync.Mutex
var terminals = map[string]*agentTerminal{}

func terminalAvailable(id string) bool {
	if terminalAlias(id) != "" {
		return true
	}
	terminalMu.Lock()
	defer terminalMu.Unlock()
	t := terminals[id]
	return t != nil && (t.active != nil || time.Since(t.seen) < 35*time.Second)
}

func handleAgentTerminal(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Token, ID string
		Chunk     terminalChunk
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10)).Decode(&b) != nil {
		w.WriteHeader(400)
		return
	}
	m, ok := authenticateMachineToken(b.Token)
	if !ok {
		w.WriteHeader(401)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	terminalMu.Lock()
	t := terminals[m.ID]
	if b.ID != "" {
		if t == nil || t.active == nil || t.active.ID != b.ID || (b.Chunk.Type != "out" && b.Chunk.Type != "exit") {
			terminalMu.Unlock()
			w.WriteHeader(409)
			return
		}
		ch := t.active.Result
		terminalMu.Unlock()
		select {
		case ch <- b.Chunk:
			writeJSON(w, 200, true)
		case <-time.After(5 * time.Second):
			w.WriteHeader(408)
		case <-r.Context().Done():
		}
		return
	}
	if t == nil {
		t = &agentTerminal{requests: make(chan *agentCommand)}
		terminals[m.ID] = t
	}
	t.seen = time.Now()
	terminalMu.Unlock()
	select {
	case job := <-t.requests:
		if current, ok := authenticateMachineToken(b.Token); !ok || current.ID != m.ID {
			w.WriteHeader(401)
			return
		}
		writeJSON(w, 200, job)
	case <-time.After(12 * time.Second):
		writeJSON(w, 200, struct{}{})
	case <-r.Context().Done():
	}
}

func runAgentTerminal(ctx context.Context, id, command, cwd string, changeDir bool, send func(terminalChunk)) {
	fail := func(msg string) {
		send(terminalChunk{Type: "err", Text: msg + "\n"})
		send(terminalChunk{Type: "exit", Code: 1})
	}
	job := &agentCommand{ID: randomHex(16), Command: command, Result: make(chan terminalChunk, 4)}
	terminalMu.Lock()
	t := terminals[id]
	if t == nil || t.active != nil {
		terminalMu.Unlock()
		fail("Agent terminal unavailable or busy")
		return
	}
	t.active = job
	terminalMu.Unlock()
	defer func() { terminalMu.Lock(); t.active = nil; terminalMu.Unlock() }()
	select {
	case t.requests <- job:
	case <-ctx.Done():
		return
	case <-time.After(15 * time.Second):
		fail("Agent did not connect")
		return
	}
	var path string
	for {
		select {
		case <-ctx.Done():
			fail("Agent command timed out")
			return
		case chunk := <-job.Result:
			if chunk.Type == "exit" {
				if changeDir && chunk.Code == 0 {
					cwd = strings.TrimSpace(path)
				}
				send(terminalChunk{Type: "cwd", Cwd: cwd})
				send(chunk)
				return
			}
			if changeDir && strings.HasPrefix(chunk.Text, "/") && len(chunk.Text) < 4096 {
				path = chunk.Text
			} else {
				send(chunk)
			}
		}
	}
}
