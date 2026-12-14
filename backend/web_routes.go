package main

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

func resolveWebDir() (string, error) {
	dir := strings.TrimSpace(os.Getenv("NANOVERCEL_WEB_DIR"))
	if dir == "" {
		executable, err := os.Executable()
		if err != nil {
			return "", fmt.Errorf("resolve executable path: %w", err)
		}
		dir = filepath.Join(filepath.Dir(executable), "frontend", "dist")
	}

	absDir, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("resolve frontend directory: %w", err)
	}
	return absDir, nil
}

func registerWebRoutes(mux *http.ServeMux) {
	webDir, err := resolveWebDir()
	if err != nil {
		log.Fatalf("resolve frontend assets: %v", err)
	}
	indexPath := filepath.Join(webDir, "index.html")
	indexInfo, err := os.Stat(indexPath)
	if err != nil {
		log.Fatalf("frontend index missing at %q: %v", indexPath, err)
	}
	if indexInfo.IsDir() {
		log.Fatalf("frontend index path is a directory: %q", indexPath)
	}
	distServer := http.FileServer(http.Dir(webDir))

	mux.Handle("/assets/", frontendAssets(http.Dir(webDir)))

	mux.HandleFunc("/favicon.svg", func(w http.ResponseWriter, r *http.Request) {
		distServer.ServeHTTP(w, r)
	})

	mux.HandleFunc("/install.sh", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
		_, _ = w.Write(installScript)
	})

	mux.HandleFunc("/machine-agent.sh", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = io.WriteString(w, strings.ReplaceAll(string(machineAgentInstallScript), "\r\n", "\n"))
	})

	mux.HandleFunc("/machine-agent-worker.py", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "text/x-python; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(machineAgentWorkerScript)
	})

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		b, err := os.ReadFile(indexPath)
		if err != nil {
			log.Printf("read frontend index %q: %v", indexPath, err)
			http.Error(w, "UI missing", 500)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache, must-revalidate")
		_, _ = w.Write(b)
	})

}
