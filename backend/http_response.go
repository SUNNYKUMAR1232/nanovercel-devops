package main

import (
	"compress/gzip"
	"encoding/json"
	"net/http"
	"strings"
)

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

type gzipResponseWriter struct {
	http.ResponseWriter
	gw *gzip.Writer
}

func (g *gzipResponseWriter) Write(p []byte) (int, error) {
	return g.gw.Write(p)
}

func (g *gzipResponseWriter) Flush() {
	_ = g.gw.Flush()
	if f, ok := g.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func withGzip(next http.Handler) http.Handler {
	return gzipHTTP(next, true)
}

func gzipHTTP(next http.Handler, skipAssets bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if (skipAssets && strings.HasPrefix(r.URL.Path, "/assets/")) ||
			r.Method == http.MethodHead || r.Header.Get("Range") != "" ||
			!acceptsGzip(r) ||
			strings.Contains(r.URL.Path, "/stream") ||
			r.URL.Path == "/api/terminal/exec" ||
			r.URL.Path == "/api/ai/chat" ||
			r.URL.Path == "/api/terminal/ws" ||
			strings.EqualFold(r.Header.Get("Upgrade"), "websocket") ||
			r.URL.Path == "/api/backups/download" {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Add("Vary", "Accept-Encoding")
		gz, err := gzip.NewWriterLevel(w, gzip.BestSpeed)
		if err != nil {
			next.ServeHTTP(w, r)
			return
		}
		defer gz.Close()
		next.ServeHTTP(&gzipResponseWriter{ResponseWriter: w, gw: gz}, r)
	})
}
