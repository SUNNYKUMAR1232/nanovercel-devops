package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type geminiTransport struct{ t *testing.T }

func (g geminiTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Header.Get("Authorization") != "Bearer test" {
		g.t.Fatal("missing service token")
	}
	return &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": {"60"}}, Body: io.NopCloser(strings.NewReader(`{"error":"quota"}`))}, nil
}
func TestGeminiQuota(t *testing.T) {
	t.Setenv("NANOVERCEL_GEMINI_TOKEN", "test")
	old := http.DefaultTransport
	defer func() { http.DefaultTransport = old }()
	http.DefaultTransport = geminiTransport{t}
	w := httptest.NewRecorder()
	chatGemini(w, httptest.NewRequest("POST", "/", nil), "question", "summary", nil)
	if w.Code != 429 || w.Header().Get("Retry-After") != "60" || !strings.Contains(w.Body.String(), "quota") {
		t.Fatal(w)
	}
}
