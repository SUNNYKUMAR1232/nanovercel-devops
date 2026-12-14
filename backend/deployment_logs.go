package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func controlPlaneDeploymentLogPath(deploymentID string) (string, bool) {
	if !controlPlaneDeployIDRe.MatchString(deploymentID) {
		return "", false
	}
	logDir := envOr("NANOVERCEL_DEPLOY_LOG_DIR", filepath.Join(filepath.Dir(stateFile), "deployment-logs"))
	return filepath.Join(logDir, "control-plane-"+deploymentID+".log"), true
}

func openControlPlaneDeploymentLog(deploymentID string) (*os.File, error) {
	path, ok := controlPlaneDeploymentLogPath(deploymentID)
	if !ok {
		return nil, fmt.Errorf("invalid control-plane deployment ID")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create deployment log directory: %w", err)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open deployment log: %w", err)
	}
	return file, nil
}

func visibleDeployment(claims SessionClaims, id string) *DeploymentRecord {
	mu.RLock()
	defer mu.RUnlock()
	for _, dep := range appState.Deployments {
		if dep.ID != id {
			continue
		}
		if dep.ProjectID == "__control_plane__" {
			if canManagePanelHistory(claims) {
				return &dep
			}
			return nil
		}
		for _, project := range appState.Projects {
			if project.ID == dep.ProjectID && tenantOwnsProject(claims, project) {
				return &dep
			}
		}
		return nil
	}
	return nil
}

func deploymentRecordLog(record DeploymentRecord) (string, error) {
	if record.ProjectID != "__control_plane__" {
		return record.Log, nil
	}
	path, ok := controlPlaneDeploymentLogPath(record.ID)
	if !ok {
		return record.Log, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return record.Log, nil
		}
		return "", err
	}
	fileLog := strings.TrimLeft(string(data), "\n")
	storedLog := strings.TrimRight(record.Log, "\n")
	if storedLog == "" {
		return fileLog, nil
	}
	if fileLog == "" {
		return storedLog, nil
	}
	return storedLog + "\n" + fileLog, nil
}
