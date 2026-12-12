package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

// ResourceAlert represents a threshold-based infrastructure alert.
type ResourceAlert struct {
	Level     string  `json:"level"` // "warning" or "critical"
	Resource  string  `json:"resource"`
	Value     float64 `json:"value"`
	Threshold float64 `json:"threshold"`
	Message   string  `json:"message"`
}

// EvaluateHostAlerts checks current host metrics against 85% (warning) and 95% (critical) thresholds.
func EvaluateHostAlerts(m SystemMetrics) []ResourceAlert {
	alerts := []ResourceAlert{}
	if m.MemPercent >= 95 {
		alerts = append(alerts, ResourceAlert{
			Level:     "critical",
			Resource:  "memory",
			Value:     m.MemPercent,
			Threshold: 95,
			Message:   fmt.Sprintf("RAM usage critical: %.1f%%", m.MemPercent),
		})
	} else if m.MemPercent >= 85 {
		alerts = append(alerts, ResourceAlert{
			Level:     "warning",
			Resource:  "memory",
			Value:     m.MemPercent,
			Threshold: 85,
			Message:   fmt.Sprintf("RAM usage high: %.1f%%", m.MemPercent),
		})
	}
	return alerts
}

// SendTelegramAlert sends an operational alert if TELEGRAM_BOT_TOKEN and TELEGRAM_CHAT_ID are set.
func SendTelegramAlert(title, body string) error {
	token := strings.TrimSpace(os.Getenv("TELEGRAM_BOT_TOKEN"))
	chatID := strings.TrimSpace(os.Getenv("TELEGRAM_CHAT_ID"))
	if token == "" || chatID == "" {
		return nil
	}
	payload, _ := json.Marshal(map[string]any{
		"chat_id": chatID,
		"text":    fmt.Sprintf("[NanoVercel] %s\n%s", title, body),
	})
	cli := &http.Client{Timeout: 8 * time.Second}
	resp, err := cli.Post("https://api.telegram.org/bot"+token+"/sendMessage", "application/json", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("telegram API returned HTTP %d", resp.StatusCode)
	}
	return nil
}

func handleMonitoringAlerts(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	m := getSystemMetrics()
	alerts := EvaluateHostAlerts(m)
	tgConfigured := strings.TrimSpace(os.Getenv("TELEGRAM_BOT_TOKEN")) != "" &&
		strings.TrimSpace(os.Getenv("TELEGRAM_CHAT_ID")) != ""
	writeJSON(w, http.StatusOK, map[string]any{
		"alerts":             alerts,
		"telegramConfigured": tgConfigured,
		"checkedAt":          time.Now().UTC().Format(time.RFC3339),
	})
}
