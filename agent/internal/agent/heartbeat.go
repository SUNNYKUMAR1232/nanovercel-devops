package agent

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"time"
)

// HeartbeatClient sends periodic outbound HTTPS heartbeats to the NanoVercel control plane.
type HeartbeatClient struct {
	controlPlane string
	machineID    string
	secret       string
	interval     time.Duration
	httpCli      *http.Client
}

// NewHeartbeatClient creates a new HeartbeatClient.
func NewHeartbeatClient(controlPlane, machineID, secret string, interval time.Duration) *HeartbeatClient {
	return &HeartbeatClient{
		controlPlane: strings.TrimRight(controlPlane, "/"),
		machineID:    machineID,
		secret:       secret,
		interval:     interval,
		httpCli:      &http.Client{Timeout: 10 * time.Second},
	}
}

// Run starts the heartbeat loop.
func (c *HeartbeatClient) Run() {
	c.sendOnce()
	ticker := time.NewTicker(c.interval)
	defer ticker.Stop()
	for range ticker.C {
		c.sendOnce()
	}
}

func (c *HeartbeatClient) sendOnce() {
	payload, _ := json.Marshal(map[string]any{
		"token":     c.secret,
		"machineId": c.machineID,
		"timestamp": time.Now().UTC().Format(time.RFC3339),
		"status":    "online",
	})
	req, err := http.NewRequest(http.MethodPost, c.controlPlane+"/api/machines/heartbeat", bytes.NewReader(payload))
	if err != nil {
		log.Printf("heartbeat request build error: %v", err)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.httpCli.Do(req)
	if err != nil {
		log.Printf("heartbeat error: %v", err)
		return
	}
	resp.Body.Close()
}
