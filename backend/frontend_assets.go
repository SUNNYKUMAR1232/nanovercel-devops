package main

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"path"
	"strconv"
	"strings"
)

func acceptsGzip(r *http.Request) bool {
	wildcard := false
	for _, entry := range strings.Split(strings.Join(r.Header.Values("Accept-Encoding"), ","), ",") {
		coding, params, _ := strings.Cut(strings.TrimSpace(entry), ";")
		enabled := true
		if key, value, ok := strings.Cut(strings.TrimSpace(params), "="); ok && strings.EqualFold(strings.TrimSpace(key), "q") {
			q, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
			enabled = err == nil && q > 0 && q <= 1
		}
		switch strings.ToLower(strings.TrimSpace(coding)) {
		case "gzip":
			return enabled
		case "*":
			wildcard = enabled
		}
	}
	return wildcard
}

func frontendAssets(root http.FileSystem) http.Handler {
	plain := gzipHTTP(http.FileServer(root), false)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := r.URL.Path
		ext := path.Ext(name)
		if ext != ".js" && ext != ".css" {
			plain.ServeHTTP(w, r)
			return
		}
		packed, err := root.Open(name + ".gz")
		if err != nil {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			plain.ServeHTTP(w, r)
			return
		}
		defer packed.Close()
		info, err := packed.Stat()
		if err != nil || info.IsDir() {
			http.NotFound(w, r)
			return
		}
		w.Header().Add("Vary", "Accept-Encoding")
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		if ext == ".js" {
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		} else {
			w.Header().Set("Content-Type", "text/css; charset=utf-8")
		}
		if acceptsGzip(r) {
			w.Header().Set("Content-Encoding", "gzip")
			http.ServeContent(w, r, name, info.ModTime(), packed)
			return
		}
		// Serve the original bytes to identity-only clients, including HEAD and ranges.
		reader, err := gzip.NewReader(packed)
		if err == nil {
			defer reader.Close()
			var data []byte
			data, err = io.ReadAll(reader)
			if err == nil {
				http.ServeContent(w, r, name, info.ModTime(), bytes.NewReader(data))
				return
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "Cannot read UI asset", http.StatusInternalServerError)
	})
}
