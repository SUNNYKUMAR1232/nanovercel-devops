package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

func platformServices(ctx context.Context) (map[string]string, error) {
	shell := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	const script = `$ErrorActionPreference="Stop"; [Console]::OutputEncoding=[System.Text.Encoding]::UTF8; $rows=@(Get-Service | ForEach-Object { [pscustomobject]@{Name=$_.Name; Status=$_.Status.ToString()} }); ConvertTo-Json -InputObject $rows -Compress`
	cmd := exec.CommandContext(ctx, shell, "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var rows []struct{ Name, Status string }
	if err := json.Unmarshal(out, &rows); err != nil {
		return nil, err
	}
	result := make(map[string]string, len(rows))
	for _, row := range rows {
		result[row.Name] = strings.ToLower(row.Status)
	}
	return result, nil
}
