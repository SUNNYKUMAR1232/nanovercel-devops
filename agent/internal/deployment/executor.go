package deployment

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"nanovercel-agent/internal/health"
)

// DeploySpec describes an immutable image deployment.
type DeploySpec struct {
	ContainerName string
	Image         string
	PreviousImage string
	PortMapping   string
	HealthURL     string
}

// Execute pulls the target image, replaces the container, and verifies health.
// If health verification fails and PreviousImage is set, it rolls back.
func Execute(ctx context.Context, spec DeploySpec) (string, error) {
	if strings.TrimSpace(spec.ContainerName) == "" || strings.TrimSpace(spec.Image) == "" {
		return "", fmt.Errorf("containerName and image are required")
	}

	if out, err := runDocker(ctx, "pull", spec.Image); err != nil {
		return out, fmt.Errorf("docker pull failed: %w", err)
	}

	_, _ = runDocker(ctx, "rm", "-f", spec.ContainerName)

	args := []string{"run", "-d", "--name", spec.ContainerName, "--restart", "unless-stopped"}
	if spec.PortMapping != "" {
		args = append(args, "-p", spec.PortMapping)
	}
	args = append(args, spec.Image)

	out, err := runDocker(ctx, args...)
	if err != nil {
		return out, fmt.Errorf("docker run failed: %w", err)
	}

	if err := health.CheckHTTP(ctx, spec.HealthURL, 5, 2*time.Second); err != nil {
		if spec.PreviousImage != "" {
			_, _ = runDocker(ctx, "rm", "-f", spec.ContainerName)
			rbArgs := []string{"run", "-d", "--name", spec.ContainerName, "--restart", "unless-stopped"}
			if spec.PortMapping != "" {
				rbArgs = append(rbArgs, "-p", spec.PortMapping)
			}
			rbArgs = append(rbArgs, spec.PreviousImage)
			_, _ = runDocker(ctx, rbArgs...)
			return out, fmt.Errorf("health check failed (rolled back to %s): %w", spec.PreviousImage, err)
		}
		return out, fmt.Errorf("health check failed: %w", err)
	}

	return fmt.Sprintf("deployed %s (%s)", spec.ContainerName, spec.Image), nil
}

func runDocker(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "docker", args...)
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}
