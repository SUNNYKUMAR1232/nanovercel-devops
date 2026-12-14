package main

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"net/http"
	"os/exec"
	"strings"
	"time"
)

func handleDeploymentLog(w http.ResponseWriter, r *http.Request) {
	depID := strings.TrimSpace(r.URL.Query().Get("id"))
	if depID == "" {
		writeJSON(w, 400, map[string]string{"error": "Missing deployment id"})
		return
	}
	claims, _ := getRequestClaims(r)
	found := visibleDeployment(claims, depID)
	w.Header().Set("Cache-Control", "no-store")
	if found == nil {
		writeJSON(w, 404, map[string]string{"error": "Deployment not found"})
		return
	}
	if r.URL.Query().Get("metadata") == "1" {
		found.Log = ""
	} else {
		deploymentLog, err := deploymentRecordLog(*found)
		if err != nil {
			log.Printf("read deployment log %s: %v", depID, err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to read deployment log"})
			return
		}
		found.Log = deploymentLog
	}
	writeJSON(w, 200, map[string]any{"deployment": found})
}

func handleDeploymentStream(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", 405)
		return
	}
	depID := strings.TrimSpace(r.URL.Query().Get("id"))
	if depID == "" {
		http.Error(w, "Missing deployment id", 400)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming unsupported", 500)
		return
	}

	claims, _ := getRequestClaims(r)
	rec := visibleDeployment(claims, depID)
	if rec == nil {
		http.Error(w, "Deployment not found", 404)
		return
	}
	stream := getDepStream(depID)
	if stream == nil {
		// An active job may outlive its in-memory stream after a restart.
		// Trigger the dashboard's snapshot polling instead of emitting done.
		switch rec.Status {
		case "running", "queued", "building":
			http.Error(w, "Live stream unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.Header().Set("X-Accel-Buffering", "no")
		trimmed := strings.TrimRight(normalizeLogLines(rec.Log), "\n")
		if trimmed != "" {
			for _, line := range strings.Split(trimmed, "\n") {
				fmt.Fprintf(w, "data: %s\n\n", strings.TrimRight(line, "\r"))
			}
		}
		fmt.Fprintf(w, "event: done\ndata: %s\n\n", rec.Status)
		flusher.Flush()
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	lines, ch, done, status := stream.subscribe()
	defer stream.unsubscribe(ch)

	for _, line := range lines {
		fmt.Fprintf(w, "data: %s\n\n", line)
	}
	flusher.Flush()

	if done {
		fmt.Fprintf(w, "event: done\ndata: %s\n\n", status)
		flusher.Flush()
		return
	}

	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		case line, ok := <-ch:
			if !ok {
				if status := stream.finalStatus(); status != "" {
					fmt.Fprintf(w, "event: done\ndata: %s\n\n", status)
				}
				flusher.Flush()
				return
			}
			fmt.Fprintf(w, "data: %s\n\n", line)
			flusher.Flush()
		}
	}
}

func visibleLogService(r *http.Request) string {
	claims, ok := getRequestClaims(r)
	if !ok || !isControlPlaneAdmin(claims) {
		return ""
	}
	projectID := r.URL.Query().Get("projectId")
	if projectID == "" {
		projectID = r.URL.Query().Get("id")
	}
	if projectID == "__control_plane__" {
		return "nanovercel"
	}
	mu.RLock()
	defer mu.RUnlock()
	for _, p := range appState.Projects {
		// This endpoint reads the control-plane journal, never a remote worker.
		if p.ID == projectID && projectPlacementMachineID(p) == "" && p.ServiceName != "nanovercel" {
			return p.ServiceName
		}
	}
	return ""
}

func handleProjectLogs(w http.ResponseWriter, r *http.Request) {
	svc := visibleLogService(r)
	if svc == "" {
		writeJSON(w, 404, map[string]string{"error": "Project not found"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, "journalctl", "-u", svc, "-n", "120", "--no-pager").CombinedOutput()
	writeJSON(w, 200, map[string]string{"logs": string(out)})
}

func handleProjectLogStream(w http.ResponseWriter, r *http.Request) {
	svc := visibleLogService(r)
	if svc == "" {
		http.Error(w, "Not found", 404)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming unsupported", 500)
		return
	}

	cmd := exec.CommandContext(r.Context(), "journalctl", "-u", svc, "-n", "50", "-f", "--no-pager")
	stdout, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		http.Error(w, "Failed to stream logs", 500)
		return
	}
	defer func() { _ = cmd.Wait() }()

	lines := make(chan string, 128)
	go func() {
		defer close(lines)
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			select {
			case lines <- sc.Text():
			case <-r.Context().Done():
				return
			}
		}
	}()

	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		case line, ok := <-lines:
			if !ok {
				return
			}
			fmt.Fprintf(w, "data: %s\n\n", line)
			flusher.Flush()
		}
	}
}
