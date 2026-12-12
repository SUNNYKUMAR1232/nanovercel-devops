package systemd

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
)

// Manager provides restricted systemd service status and lifecycle actions.
type Manager struct{}

// NewManager creates a new systemd Manager.
func NewManager() *Manager {
	return &Manager{}
}

// Status returns the active state of a systemd unit.
func (m *Manager) Status(ctx context.Context, unit string) (string, error) {
	if strings.TrimSpace(unit) == "" {
		return "", fmt.Errorf("unit name is required")
	}
	cmd := exec.CommandContext(ctx, "systemctl", "is-active", unit)
	out, err := cmd.CombinedOutput()
	state := strings.TrimSpace(string(out))
	if err != nil && state == "" {
		return "", fmt.Errorf("systemctl is-active %s failed: %v", unit, err)
	}
	return state, nil
}

// Restart restarts an approved systemd unit.
func (m *Manager) Restart(ctx context.Context, unit string) error {
	if strings.TrimSpace(unit) == "" {
		return fmt.Errorf("unit name is required")
	}
	cmd := exec.CommandContext(ctx, "systemctl", "restart", unit)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("systemctl restart %s failed: %v (%s)", unit, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Logs returns bounded recent journalctl logs for a systemd unit.
func (m *Manager) Logs(ctx context.Context, unit string, lines int) (string, error) {
	if strings.TrimSpace(unit) == "" {
		return "", fmt.Errorf("unit name is required")
	}
	if lines <= 0 || lines > 500 {
		lines = 100
	}
	cmd := exec.CommandContext(ctx, "journalctl", "-u", unit, "-n", fmt.Sprintf("%d", lines), "--no-pager")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("journalctl -u %s failed: %v", unit, err)
	}
	return string(out), nil
}
