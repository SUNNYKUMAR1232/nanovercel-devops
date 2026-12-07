//go:build !linux

package main

import "net/http"

func handleTerminalWS(w http.ResponseWriter, r *http.Request) {
	http.Error(w, "PTY WebSocket terminal is only supported on Linux hosts", http.StatusNotImplemented)
}
