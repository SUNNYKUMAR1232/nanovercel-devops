//go:build !windows

package main

import (
	"context"
	"os/exec"
	"strings"
)

func platformServices(ctx context.Context) (map[string]string, error) {
	services := map[string]string{}
	for _, action := range []string{"list-unit-files", "list-units"} {
		out, err := exec.CommandContext(ctx, "systemctl", action, "--type=service", "--all", "--no-legend", "--no-pager", "--plain", "--full").Output()
		if err != nil {
			return nil, err
		}
		for _, line := range strings.Split(string(out), "\n") {
			cols := strings.Fields(line)
			if len(cols) < 2 || !strings.HasSuffix(cols[0], ".service") {
				continue
			}
			if action == "list-unit-files" {
				services[cols[0]] = "not loaded"
			} else if len(cols) >= 4 {
				state := cols[3]
				if cols[2] == "failed" {
					state = "failed"
				}
				services[cols[0]] = state
			}
		}
	}
	return services, nil
}
