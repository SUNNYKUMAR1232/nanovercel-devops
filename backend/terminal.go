package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type terminalChunk struct {
	Type string `json:"type"` // cwd | out | exit | err
	Text string `json:"text,omitempty"`
	Cwd  string `json:"cwd,omitempty"`
	Code int    `json:"code,omitempty"`
}

func resolveTerminalCwd(raw string) string {
	dir := strings.TrimSpace(raw)
	if dir == "" || dir == "~" {
		dir = "/home/ubuntu"
	} else if strings.HasPrefix(dir, "~/") {
		dir = filepath.Join("/home/ubuntu", dir[2:])
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "/home/ubuntu"
	}
	if info, err := os.Stat(abs); err != nil || !info.IsDir() {
		return "/home/ubuntu"
	}
	return abs
}

func handleTerminalExec(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var body struct {
		Command string `json:"command"`
		Cwd     string `json:"cwd"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return
	}

	cmdStr := strings.TrimSpace(body.Command)
	if cmdStr == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Command is required"})
		return
	}
	lowerCmd := strings.ToLower(cmdStr)
	for _, blocked := range []string{"rm -rf / ", "rm -rf /*", ":(){ :|:& };:", "mkfs.", "> /dev/sd", "> /dev/nvme"} {
		if strings.Contains(lowerCmd, blocked) || lowerCmd == "rm -rf /" {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "Destructive system command blocked by NanoVercel security guard"})
			return
		}
	}
	log.Printf("[TERMINAL AUDIT] remote=%s cwd=%s cmd=%q", r.RemoteAddr, body.Cwd, cmdStr)

	cwd := resolveTerminalCwd(body.Cwd)

	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")

	flusher, _ := w.(http.Flusher)
	var writeMu sync.Mutex
	sendChunk := func(ch terminalChunk) {
		b, _ := json.Marshal(ch)
		writeMu.Lock()
		_, _ = w.Write(append(b, '\n'))
		if flusher != nil {
			flusher.Flush()
		}
		writeMu.Unlock()
	}

	// Handle pure `cd` or `cd <dir>` directly so cwd persists seamlessly
	if cmdStr == "cd" || strings.HasPrefix(cmdStr, "cd ") {
		if !strings.ContainsAny(cmdStr, ";&|\n") {
			target := strings.TrimSpace(strings.TrimPrefix(cmdStr, "cd"))
			if target == "" || target == "~" {
				target = "/home/ubuntu"
			} else if strings.HasPrefix(target, "~/") {
				target = filepath.Join("/home/ubuntu", target[2:])
			} else if !filepath.IsAbs(target) {
				target = filepath.Join(cwd, target)
			}
			abs, err := filepath.Abs(target)
			if err != nil {
				sendChunk(terminalChunk{Type: "err", Text: fmt.Sprintf("cd: %v\n", err)})
				sendChunk(terminalChunk{Type: "exit", Code: 1})
				return
			}
			info, err := os.Stat(abs)
			if err != nil || !info.IsDir() {
				sendChunk(terminalChunk{Type: "err", Text: fmt.Sprintf("cd: %s: No such directory\n", abs)})
				sendChunk(terminalChunk{Type: "exit", Code: 1})
				return
			}
			sendChunk(terminalChunk{Type: "cwd", Cwd: abs})
			sendChunk(terminalChunk{Type: "exit", Code: 0})
			return
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), 180*time.Second)
	defer cancel()

	// Run inside user's ubuntu-friendly PATH with cwd; allow root or ubuntu tools seamlessly
	cmd := exec.CommandContext(ctx, "/bin/bash", "-lc", cmdStr)
	cmd.Dir = cwd
	cmd.Env = append(os.Environ(), "TERM=xterm-256color", "HOME=/home/ubuntu")

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		sendChunk(terminalChunk{Type: "err", Text: err.Error() + "\n"})
		sendChunk(terminalChunk{Type: "exit", Code: 1})
		return
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		sendChunk(terminalChunk{Type: "err", Text: err.Error() + "\n"})
		sendChunk(terminalChunk{Type: "exit", Code: 1})
		return
	}

	if err := cmd.Start(); err != nil {
		sendChunk(terminalChunk{Type: "err", Text: err.Error() + "\n"})
		sendChunk(terminalChunk{Type: "exit", Code: 1})
		return
	}

	var wg sync.WaitGroup
	streamPipe := func(rdr io.Reader) {
		defer wg.Done()
		sc := bufio.NewScanner(rdr)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			sendChunk(terminalChunk{Type: "out", Text: sc.Text() + "\n"})
		}
		if err := sc.Err(); err != nil && !errors.Is(err, io.EOF) {
			sendChunk(terminalChunk{Type: "err", Text: err.Error() + "\n"})
		}
	}

	wg.Add(2)
	go streamPipe(stdout)
	go streamPipe(stderr)
	wg.Wait()

	waitErr := cmd.Wait()
	exitCode := 0
	if waitErr != nil {
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = 1
			sendChunk(terminalChunk{Type: "err", Text: waitErr.Error() + "\n"})
		}
	}
	sendChunk(terminalChunk{Type: "cwd", Cwd: cwd})
	sendChunk(terminalChunk{Type: "exit", Code: exitCode})
}
