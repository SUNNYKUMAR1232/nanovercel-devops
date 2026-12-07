package main

import (
	"path/filepath"
	"testing"
)

func TestDeploymentRecordLogLoadsControlPlaneOutput(t *testing.T) {
	logDir := t.TempDir()
	t.Setenv("NANOVERCEL_DEPLOY_LOG_DIR", logDir)
	deploymentID := "0123456789abcdef"

	buildOutput := "[2026-12-08T00:00:00Z] Building frontend\nvite build complete\n"
	outputFile, err := openControlPlaneDeploymentLog(deploymentID)
	if err != nil {
		t.Fatalf("open deployment log: %v", err)
	}
	if _, err := outputFile.WriteString(buildOutput); err != nil {
		outputFile.Close()
		t.Fatalf("write deployment log: %v", err)
	}
	if err := outputFile.Close(); err != nil {
		t.Fatalf("close deployment log: %v", err)
	}

	got, err := deploymentRecordLog(DeploymentRecord{
		ID:        deploymentID,
		ProjectID: "__control_plane__",
		Log:       "Webhook accepted.\n",
	})
	if err != nil {
		t.Fatalf("read deployment log: %v", err)
	}
	want := "Webhook accepted.\n" + buildOutput
	if got != want {
		t.Fatalf("deployment log = %q, want %q", got, want)
	}
}

func TestDeploymentRecordLogFallsBackForLegacyAndNonControlPlaneRecords(t *testing.T) {
	t.Setenv("NANOVERCEL_DEPLOY_LOG_DIR", filepath.Join(t.TempDir(), "missing"))
	record := DeploymentRecord{
		ID:        "0123456789abcdef",
		ProjectID: "__control_plane__",
		Log:       "Webhook accepted.\n",
	}
	got, err := deploymentRecordLog(record)
	if err != nil {
		t.Fatalf("missing legacy log should fall back to stored text: %v", err)
	}
	if got != record.Log {
		t.Fatalf("legacy log = %q, want %q", got, record.Log)
	}

	record.ProjectID = "project-1"
	got, err = deploymentRecordLog(record)
	if err != nil {
		t.Fatalf("regular project log should not read the control-plane log file: %v", err)
	}
	if got != record.Log {
		t.Fatalf("regular project log = %q, want %q", got, record.Log)
	}
}

func TestControlPlaneDeploymentLogRejectsUnsafeIDs(t *testing.T) {
	if path, ok := controlPlaneDeploymentLogPath("../../state"); ok || path != "" {
		t.Fatalf("unsafe deployment ID produced log path %q", path)
	}
}
