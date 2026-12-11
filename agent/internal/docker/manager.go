package docker

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
)

// Manager provides restricted, approved Docker lifecycle operations.
type Manager struct{}

// NewManager creates a new Docker Manager.
func NewManager() *Manager {
	return &Manager{}
}

func (m *Manager) runSimple(ctx context.Context, action, name string) error {
	if strings.TrimSpace(name) == "" {
		return fmt.Errorf("container name is required")
	}
	cmd := exec.CommandContext(ctx, "docker", action, name)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("docker %s %s failed: %v (%s)", action, name, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// StartContainer starts an approved container by name.
func (m *Manager) StartContainer(ctx context.Context, name string) error {
	return m.runSimple(ctx, "start", name)
}

// StopContainer stops an approved container by name.
func (m *Manager) StopContainer(ctx context.Context, name string) error {
	return m.runSimple(ctx, "stop", name)
}

// RestartContainer restarts an approved container by name.
func (m *Manager) RestartContainer(ctx context.Context, name string) error {
	return m.runSimple(ctx, "restart", name)
}

// Logs returns bounded recent logs for an approved container.
func (m *Manager) Logs(ctx context.Context, name string, tail int) (string, error) {
	if strings.TrimSpace(name) == "" {
		return "", fmt.Errorf("container name is required")
	}
	if tail <= 0 || tail > 500 {
		tail = 100
	}
	cmd := exec.CommandContext(ctx, "docker", "logs", "--tail", fmt.Sprintf("%d", tail), name)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("docker logs %s failed: %v", name, err)
	}
	return string(out), nil
}
