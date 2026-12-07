//go:build linux

package main

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"

	"github.com/creack/pty"
	"github.com/gorilla/websocket"
)

var termWSUpgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool { return true },
}

func handleTerminalWS(w http.ResponseWriter, r *http.Request) {
	ws, err := termWSUpgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("[TERMINAL WS] upgrade error: %v", err)
		return
	}
	defer ws.Close()

	shell := "/bin/bash"
	if _, err := os.Stat("/usr/bin/zsh"); err == nil {
		shell = "/usr/bin/zsh"
	} else if _, err := os.Stat("/bin/zsh"); err == nil {
		shell = "/bin/zsh"
	}

	cmd := exec.Command(shell, "-l")
	cmd.Dir = "/home/ubuntu"
	cmd.Env = append(os.Environ(), "TERM=xterm-256color", "HOME=/home/ubuntu", "USER=ubuntu")

	ptmx, err := pty.Start(cmd)
	if err != nil {
		_ = ws.WriteMessage(websocket.TextMessage, []byte("\r\n\x1b[31mPTY start error: "+err.Error()+"\x1b[0m\r\n"))
		return
	}
	defer func() {
		_ = ptmx.Close()
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	}()

	// PTY stdout -> WebSocket
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := ptmx.Read(buf)
			if n > 0 {
				if wErr := ws.WriteMessage(websocket.TextMessage, buf[:n]); wErr != nil {
					return
				}
			}
			if err != nil {
				if err != io.EOF {
					log.Printf("[TERMINAL WS] pty read error: %v", err)
				}
				_ = ws.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""))
				return
			}
		}
	}()

	// WebSocket -> PTY stdin / resize
	for {
		_, msg, err := ws.ReadMessage()
		if err != nil {
			return
		}
		var ev struct {
			Type string `json:"type"`
			Data string `json:"data"`
			Cols uint16 `json:"cols"`
			Rows uint16 `json:"rows"`
		}
		if err := json.Unmarshal(msg, &ev); err != nil {
			continue
		}
		switch ev.Type {
		case "input":
			_, _ = ptmx.Write([]byte(ev.Data))
		case "resize":
			if ev.Cols > 0 && ev.Rows > 0 {
				_ = pty.Setsize(ptmx, &pty.Winsize{Cols: ev.Cols, Rows: ev.Rows})
			}
		}
	}
}
