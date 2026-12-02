package main

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
)

const tunnelServiceName = "cloudflared-tunnel"

var (
	tunnelConfigFile = envOr("NANOVERCEL_TUNNEL_FILE", "/var/lib/nanovercel/tunnel.json")
	tryCloudflareRe  = regexp.MustCompile(`https://[a-zA-Z0-9-]+\.trycloudflare\.com`)
)

type TunnelStatus struct {
	Installed  bool   `json:"installed"`
	Active     bool   `json:"active"`
	Mode       string `json:"mode"` // quick | named | stopped
	PublicURL  string `json:"publicUrl"`
	CustomHost string `json:"customHost"`
	HasToken   bool   `json:"hasToken"`
}

func getTunnelStatus() TunnelStatus {
	_, binErr := exec.LookPath("cloudflared")
	st := TunnelStatus{
		Installed: binErr == nil,
		Active:    isSystemdActive(tunnelServiceName),
		Mode:      "quick",
	}

	unitBytes, err := os.ReadFile(fmt.Sprintf("/etc/systemd/system/%s.service", tunnelServiceName))
	if err == nil {
		unitStr := string(unitBytes)
		if strings.Contains(unitStr, "run --token ") {
			st.Mode = "named"
			st.HasToken = true
		}
	}

	if st.Mode == "quick" {
		out, _ := exec.Command("journalctl", "-u", tunnelServiceName, "-n", "120", "--no-pager").Output()
		matches := tryCloudflareRe.FindAllString(string(out), -1)
		if len(matches) > 0 {
			st.PublicURL = matches[len(matches)-1]
		}
	}
	if data, err := os.ReadFile(tunnelConfigFile); err == nil {
		val := strings.TrimSpace(string(data))
		if val != "" {
			st.CustomHost = val
			if st.Mode == "named" {
				st.PublicURL = val
			}
		}
	}
	if !st.Active {
		st.Mode = "stopped"
	}
	return st
}

func configureTunnel(mode, token, customUrl string) (TunnelStatus, error) {
	if _, err := exec.LookPath("cloudflared"); err != nil {
		return getTunnelStatus(), fmt.Errorf("cloudflared is not installed on EC2")
	}

	var execStart string
	switch strings.TrimSpace(mode) {
	case "stop":
		_ = exec.Command("systemctl", "disable", "--now", tunnelServiceName).Run()
		return getTunnelStatus(), nil
	case "named":
		cleanToken := strings.TrimSpace(token)
		if cleanToken == "" {
			return getTunnelStatus(), fmt.Errorf("Cloudflare Tunnel token is required for named mode")
		}
		execStart = fmt.Sprintf("/usr/bin/cloudflared tunnel --no-autoupdate run --token %s", cleanToken)
		if strings.TrimSpace(customUrl) != "" {
			_ = os.WriteFile(tunnelConfigFile, []byte(strings.TrimSpace(customUrl)), 0o600)
		}
	default:
		execStart = "/usr/bin/cloudflared tunnel --no-autoupdate --url http://127.0.0.1:80"
	}

	unit := fmt.Sprintf(`[Unit]
Description=NanoVercel Cloudflare Tunnel
After=network-online.target caddy.service
Wants=network-online.target

[Service]
Type=simple
ExecStart=%s
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
`, execStart)

	unitPath := fmt.Sprintf("/etc/systemd/system/%s.service", tunnelServiceName)
	if err := os.WriteFile(unitPath, []byte(unit), 0o600); err != nil {
		return getTunnelStatus(), err
	}
	if out, err := exec.Command("systemctl", "daemon-reload").CombinedOutput(); err != nil {
		return getTunnelStatus(), fmt.Errorf("daemon-reload: %w (%s)", err, string(out))
	}
	if out, err := exec.Command("systemctl", "enable", "--now", tunnelServiceName).CombinedOutput(); err != nil {
		return getTunnelStatus(), fmt.Errorf("enable tunnel: %w (%s)", err, string(out))
	}
	if out, err := exec.Command("systemctl", "restart", tunnelServiceName).CombinedOutput(); err != nil {
		return getTunnelStatus(), fmt.Errorf("restart tunnel: %w (%s)", err, string(out))
	}
	return getTunnelStatus(), nil
}
