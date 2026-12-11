package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFetchBeszelOverviewUnconfigured(t *testing.T) {
	t.Setenv("BESZEL_URL", "")
	t.Setenv("BESZEL_TOKEN", "")
	t.Setenv("BESZEL_EMAIL", "")
	t.Setenv("BESZEL_PASSWORD", "")

	res := fetchBeszelOverview()
	if res.Configured {
		t.Fatalf("expected Configured=false when BESZEL_URL is empty")
	}
	if res.Reachable {
		t.Fatalf("expected Reachable=false when BESZEL_URL is empty")
	}
	if len(res.Systems) != 0 {
		t.Fatalf("expected 0 systems, got %d", len(res.Systems))
	}
}

func TestFetchBeszelOverviewConfigured(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/collections/systems/records":
			if r.Header.Get("Authorization") != "Bearer test-token" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{
					{
						"id":     "sys_1",
						"name":   "aws-edge",
						"host":   "3.107.163.227",
						"status": "up",
						"info": map[string]any{
							"cpu": 18.5,
							"mp":  42.0,
							"dp":  31.2,
						},
					},
				},
			})
		case "/api/collections/container_stats/records":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{
					{
						"id":      "cs_1",
						"system":  "sys_1",
						"created": "2026-12-11T00:00:00Z",
						"stats": []map[string]any{
							{
								"name": "rybbit-lite",
								"cpu":  2.4,
								"mem":  256.0,
							},
						},
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	t.Setenv("BESZEL_URL", srv.URL)
	t.Setenv("BESZEL_TOKEN", "test-token")

	res := fetchBeszelOverview()
	if !res.Configured || !res.Reachable {
		t.Fatalf("expected Configured=true and Reachable=true, got configured=%v reachable=%v err=%s", res.Configured, res.Reachable, res.Error)
	}
	if len(res.Systems) != 1 || res.Systems[0].Name != "aws-edge" {
		t.Fatalf("unexpected systems: %+v", res.Systems)
	}
	if len(res.Containers) != 1 || res.Containers[0].Name != "rybbit-lite" {
		t.Fatalf("unexpected containers: %+v", res.Containers)
	}
}
