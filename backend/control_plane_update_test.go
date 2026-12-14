package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBundleInstallRejectsSourceUpdate(t *testing.T) {
	old, file := appState, stateFile
	t.Cleanup(func() { appState, stateFile = old, file })
	appState = State{}
	stateFile = t.TempDir() + "/state.json"
	t.Setenv("NANOVERCEL_REPO_DIR", t.TempDir())
	w := httptest.NewRecorder()
	handleControlPlaneWebhook(w, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"ref":"refs/heads/main"}`)))
	if w.Code != http.StatusConflict || len(appState.Deployments) != 1 || appState.Deployments[0].Status != "failed" {
		t.Fatalf("missing updater must reject the request and record failure; status=%d", w.Code)
	}
}

func TestControlPlaneUpdaterFailureIsNotReady(t *testing.T) {
	old, file := appState, stateFile
	t.Cleanup(func() { appState, stateFile = old, file })
	stateFile = t.TempDir() + "/state.json"
	appState = State{Deployments: []DeploymentRecord{{ID: "update", ProjectID: "__control_plane__", Status: "running"}}}
	finishControlPlaneUpdate("update", errors.New("exit status 127"))
	d := appState.Deployments[0]
	if d.Status != "failed" || d.Stage != "failed" || d.FinishedAt == "" {
		t.Fatal("updater failure was not recorded as terminal")
	}
}
