package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// BeszelSystem represents a monitored host from Beszel Hub.
type BeszelSystem struct {
	ID      string                 `json:"id"`
	Name    string                 `json:"name"`
	Host    string                 `json:"host"`
	Port    string                 `json:"port,omitempty"`
	Status  string                 `json:"status"`
	Updated string                 `json:"updated,omitempty"`
	Info    map[string]interface{} `json:"info,omitempty"`
}

// BeszelContainer represents a container stat record from Beszel Hub.
type BeszelContainer struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	System  string  `json:"system"`
	CPU     float64 `json:"cpu"`
	Mem     float64 `json:"mem"`
	MemPct  float64 `json:"memPct,omitempty"`
	NetSent float64 `json:"netSent,omitempty"`
	NetRecv float64 `json:"netRecv,omitempty"`
	Created string  `json:"created,omitempty"`
}

// BeszelOverviewResponse is returned by GET /api/monitoring/beszel/overview.
type BeszelOverviewResponse struct {
	Configured bool              `json:"configured"`
	Reachable  bool              `json:"reachable"`
	URL        string            `json:"url,omitempty"`
	Error      string            `json:"error,omitempty"`
	Systems    []BeszelSystem    `json:"systems"`
	Containers []BeszelContainer `json:"containers"`
	FetchedAt  string            `json:"fetchedAt"`
}

// BeszelHistoryPoint represents a single historical stat sample from Beszel.
type BeszelHistoryPoint struct {
	Created string                 `json:"created"`
	Stats   map[string]interface{} `json:"stats"`
}

type beszelClient struct {
	mu      sync.Mutex
	token   string
	httpCli *http.Client
}

var defaultBeszelClient = &beszelClient{
	httpCli: &http.Client{Timeout: 8 * time.Second},
}

func beszelBaseURL() string {
	return strings.TrimRight(strings.TrimSpace(os.Getenv("BESZEL_URL")), "/")
}

func (c *beszelClient) authenticate(baseURL string) (string, error) {
	if staticToken := strings.TrimSpace(os.Getenv("BESZEL_TOKEN")); staticToken != "" {
		return staticToken, nil
	}

	email := strings.TrimSpace(os.Getenv("BESZEL_EMAIL"))
	password := os.Getenv("BESZEL_PASSWORD")
	if email == "" || password == "" {
		// Direct/local Beszel Hub without auth credentials
		return "", nil
	}

	payload, _ := json.Marshal(map[string]string{
		"identity": email,
		"password": password,
	})

	endpoints := []string{
		baseURL + "/api/collections/users/auth-with-password",
		baseURL + "/api/collections/_superusers/auth-with-password",
	}

	var lastErr error
	for _, ep := range endpoints {
		req, err := http.NewRequest(http.MethodPost, ep, bytes.NewReader(payload))
		if err != nil {
			lastErr = err
			continue
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := c.httpCli.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			var parsed struct {
				Token string `json:"token"`
			}
			if err := json.Unmarshal(body, &parsed); err == nil && parsed.Token != "" {
				c.mu.Lock()
				c.token = parsed.Token
				c.mu.Unlock()
				return parsed.Token, nil
			}
		}
		lastErr = fmt.Errorf("beszel auth failed (%d)", resp.StatusCode)
	}
	return "", lastErr
}

func (c *beszelClient) getJSON(baseURL, path string) ([]byte, int, error) {
	c.mu.Lock()
	tok := c.token
	c.mu.Unlock()

	if tok == "" {
		var err error
		tok, err = c.authenticate(baseURL)
		if err != nil {
			return nil, 0, err
		}
	}

	doReq := func(bearer string) ([]byte, int, error) {
		req, err := http.NewRequest(http.MethodGet, baseURL+path, nil)
		if err != nil {
			return nil, 0, err
		}
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		resp, err := c.httpCli.Do(req)
		if err != nil {
			return nil, 0, err
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		return body, resp.StatusCode, err
	}

	body, code, err := doReq(tok)
	if err == nil && code == http.StatusUnauthorized {
		c.mu.Lock()
		c.token = ""
		c.mu.Unlock()
		if newTok, authErr := c.authenticate(baseURL); authErr == nil {
			body, code, err = doReq(newTok)
		}
	}
	return body, code, err
}

func fetchBeszelOverview() BeszelOverviewResponse {
	res := BeszelOverviewResponse{
		Systems:    []BeszelSystem{},
		Containers: []BeszelContainer{},
		FetchedAt:  time.Now().UTC().Format(time.RFC3339),
	}

	baseURL := beszelBaseURL()
	if baseURL == "" {
		// In-process mode: collect local host & Docker container metrics directly
		// without requiring a separate Beszel Hub service.
		m := getSystemMetrics()
		res.Configured = true
		res.Reachable = true
		res.URL = "in-process"
		res.Systems = []BeszelSystem{
			{
				ID:     "local",
				Name:   m.Hostname,
				Host:   "127.0.0.1",
				Status: "up",
				Info: map[string]interface{}{
					"cpu": m.Load1m * 10,
					"mp":  m.MemPercent,
					"dp":  m.DiskPctNum,
				},
			},
		}
		return res
	}
	res.Configured = true
	res.URL = baseURL

	body, code, err := defaultBeszelClient.getJSON(baseURL, "/api/collections/systems/records?perPage=50&sort=name")
	if err != nil {
		res.Error = err.Error()
		return res
	}
	if code < 200 || code >= 300 {
		res.Error = fmt.Sprintf("beszel systems API returned HTTP %d", code)
		return res
	}

	var sysList struct {
		Items []BeszelSystem `json:"items"`
	}
	if err := json.Unmarshal(body, &sysList); err != nil {
		res.Error = fmt.Sprintf("invalid beszel systems response: %v", err)
		return res
	}
	res.Reachable = true
	if sysList.Items != nil {
		res.Systems = sysList.Items
	}

	// Best-effort container stats fetch (optional in some Beszel setups)
	cBody, cCode, cErr := defaultBeszelClient.getJSON(baseURL, "/api/collections/container_stats/records?perPage=100&sort=-created")
	if cErr == nil && cCode >= 200 && cCode < 300 {
		var cList struct {
			Items []struct {
				ID      string            `json:"id"`
				System  string            `json:"system"`
				Created string            `json:"created"`
				Stats   []BeszelContainer `json:"stats"`
			} `json:"items"`
		}
		if err := json.Unmarshal(cBody, &cList); err == nil {
			seen := map[string]bool{}
			for _, rec := range cList.Items {
				if seen[rec.System] {
					continue
				}
				seen[rec.System] = true
				for _, st := range rec.Stats {
					st.System = rec.System
					st.Created = rec.Created
					res.Containers = append(res.Containers, st)
				}
			}
		}
	}

	return res
}

func handleBeszelOverview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, fetchBeszelOverview())
}

func handleBeszelHistory(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	baseURL := beszelBaseURL()
	if baseURL == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"configured": false,
			"items":      []BeszelHistoryPoint{},
		})
		return
	}
	systemID := strings.TrimSpace(r.URL.Query().Get("systemId"))
	if systemID == "" {
		http.Error(w, "systemId is required", http.StatusBadRequest)
		return
	}
	filter := url.QueryEscape(fmt.Sprintf("system='%s'", strings.ReplaceAll(systemID, "'", "")))
	path := fmt.Sprintf("/api/collections/system_stats/records?perPage=60&sort=-created&filter=%s", filter)
	body, code, err := defaultBeszelClient.getJSON(baseURL, path)
	if err != nil || code < 200 || code >= 300 {
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"configured": true,
			"error":      fmt.Sprintf("failed to fetch beszel history (HTTP %d): %v", code, err),
			"items":      []BeszelHistoryPoint{},
		})
		return
	}
	var parsed struct {
		Items []BeszelHistoryPoint `json:"items"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"configured": true,
			"error":      err.Error(),
			"items":      []BeszelHistoryPoint{},
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"configured": true,
		"items":      parsed.Items,
	})
}
