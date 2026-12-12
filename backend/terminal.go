package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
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

var sshAlias = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._-]*$")

func terminalAlias(id string) string {
	var targets map[string]string
	if json.Unmarshal([]byte(os.Getenv("NANOVERCEL_TERMINAL_SSH")), &targets) != nil || !sshAlias.MatchString(targets[id]) {
		return ""
	}
	return targets[id]
}

func terminalTarget(c SessionClaims, id string) (string, int, string) {
	if id == "" {
		return "", 400, "Select a machine"
	}
	if id == "__host__" {
		if c.TenantID != "default" || c.UserID != "admin" {
			return "", 403, "Administrator access required"
		}
		return "", 200, ""
	}
	mu.RLock()
	defer mu.RUnlock()
	for _, m := range appState.Machines {
		if m.ID != id || !(c.TenantID == "default" && c.UserID == "admin" || c.TenantID == m.TenantID && c.Role == "owner") {
			continue
		}
		if !isMachineOnline(m, time.Now()) {
			return "", 409, "Machine is offline"
		}
		alias := terminalAlias(id)
		if alias == "" && !terminalAvailable(id) {
			return "", 409, "Terminal unavailable. Update the machine agent from Resources."
		}
		return alias, 200, ""
	}
	return "", 404, "Machine unavailable"
}

func terminalHome() string {
	home, err := os.UserHomeDir()
	if err != nil {
		home, _ = os.Getwd()
	}
	return home
}

func handleTerminalExec(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	claims, ok := getRequestClaims(r)
	if !ok {
		w.WriteHeader(401)
		return
	}
	if typ, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); typ != "application/json" || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		w.WriteHeader(403)
		return
	}
	var body struct {
		MachineID string `json:"machineId"`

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
	alias, status, message := terminalTarget(claims, body.MachineID)
	if status != 200 {
		writeJSON(w, status, map[string]string{"error": message})
		return
	}
	log.Printf("[TERMINAL AUDIT] user=%q machine=%q", claims.UserID, body.MachineID)
	cwd := body.Cwd
	if body.MachineID == "__host__" && (cwd == "" || cwd == "~") {
		cwd = terminalHome()
	}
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
	changeDir := (cmdStr == "cd" || strings.HasPrefix(cmdStr, "cd ")) && !strings.ContainsAny(cmdStr, ";&|\n")
	if changeDir && body.MachineID == "__host__" {
		target := strings.Trim(strings.TrimSpace(strings.TrimPrefix(cmdStr, "cd")), "'\"")
		if target == "" || target == "~" {
			target = terminalHome()
		} else if strings.HasPrefix(target, "~/") {
			target = filepath.Join(terminalHome(), target[2:])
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

	ctx, cancel := context.WithTimeout(r.Context(), 180*time.Second)
	defer cancel()

	var cmd *exec.Cmd
	if body.MachineID != "__host__" {
		prefix := ""
		if cwd != "" && cwd != "~" {
			prefix = "cd " + shellQuote(cwd) + " || exit 1; "
		}
		if changeDir {
			target := strings.Trim(strings.TrimSpace(strings.TrimPrefix(cmdStr, "cd")), "'\"")
			switch {
			case target == "" || target == "~":
				cmdStr = "cd && pwd"
			case strings.HasPrefix(target, "~/"):
				cmdStr = "cd \"$HOME\"/" + shellQuote(target[2:]) + " && pwd"
			default:
				cmdStr = "cd " + shellQuote(target) + " && pwd"
			}
		}
		if alias == "" {
			runAgentTerminal(ctx, body.MachineID, prefix+cmdStr, cwd, changeDir, sendChunk)
			return
		}
		cmd = exec.CommandContext(ctx, "ssh", "-T", "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes", "-o", "ConnectTimeout=10", alias, prefix+cmdStr)
		if changeDir {
			out, err := cmd.Output()
			if err != nil || !strings.HasPrefix(string(out), "/") {
				sendChunk(terminalChunk{Type: "err", Text: "Could not change remote directory. Check SSH access and path."})
				sendChunk(terminalChunk{Type: "exit", Code: 1})
				return
			}
			sendChunk(terminalChunk{Type: "cwd", Cwd: strings.TrimSpace(string(out))})
			sendChunk(terminalChunk{Type: "exit"})
			return
		}
	} else {
		if runtime.GOOS == "windows" {
			cmd = exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", cmdStr)
		} else {
			cmd = exec.CommandContext(ctx, "/bin/bash", "-lc", cmdStr)
		}
		cmd.Dir = cwd
		cmd.Env = append(os.Environ(), "TERM=xterm-256color")
	}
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
