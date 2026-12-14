package main

import (
	"regexp"
	"strings"
	"time"
)

const purgeStack = "purge-stack"

var managedStack = regexp.MustCompile("^nv-prj-[a-f0-9]{24}$")

// All helpers run under mu. A missing project never authorizes automatic removal.
func orphanStacks(rep dockerReport) []string {
	blocked := make(map[string]bool)
	for _, p := range appState.Projects {
		blocked["nv-"+p.ID] = true
	}
	for _, c := range rep.Containers {
		if c.Protected || !dockerID.MatchString(c.ID) {
			blocked[c.Stack] = true
		}
	}
	var names []string
	for _, c := range rep.Containers {
		if !blocked[c.Stack] && managedStack.MatchString(c.Stack) {
			names = append(names, c.Stack)
			blocked[c.Stack] = true
		}
	}
	return names
}

func stackTarget(rep dockerReport, stack string) (dockerContainer, bool) {
	var next dockerContainer
	if !managedStack.MatchString(stack) || !rep.Available || rep.Containers == nil {
		return next, false
	}
	for _, c := range rep.Containers {
		if c.Stack != stack {
			continue
		}
		if c.Protected || !dockerID.MatchString(c.ID) {
			return dockerContainer{}, false
		}
		if next.ID == "" {
			next = c
		}
	}
	return next, true
}

// Wait for the Docker poller before handing file and proxy cleanup to the job worker.
func prepareComposeRemoval(dep *DeploymentRecord, now time.Time) (bool, string) {
	id := dep.MachineID
	rows := dockerHistory(id, now)
	if len(rows) > 0 && dockerPending(rows[0]) {
		return false, ""
	}
	stack := "nv-" + dep.ProjectID
	rep := dockerReports[id]
	started, err := time.Parse(time.RFC3339, dep.StartedAt)
	if !rep.Available || rep.Updated.Before(started) || now.Sub(rep.Updated) > 45*time.Second {
		if err == nil && now.Sub(started) < 2*time.Minute {
			return false, ""
		}
		return false, "Docker inventory unavailable. Check the machine and retry permanent deletion."
	}
	c, ok := stackTarget(rep, stack)
	if !ok {
		return false, "Cannot verify Compose inventory. Check protected resources and project ID."
	}
	if c.ID == "" {
		return true, ""
	}
	for _, row := range rows {
		if row.DeploymentID == dep.ID {
			return false, "Containers remain. Check Docker action history and retry permanent deletion."
		}
	}
	a := dockerAction{ID: randomHex(16), DeploymentID: dep.ID, Actor: "project-purge", Action: purgeStack, Name: stack, Target: stack, Status: "queued", Created: now, Updated: now}
	rows = append([]dockerAction{a}, rows...)
	dep.Stage = "systemd"
	dep.Log += "Waiting for Docker to stop and remove Compose containers before machine cleanup.\n"
	if !saveDocker(id, rows[:min(100, len(rows))]) {
		return false, "Could not save Docker cleanup."
	}
	return false, ""
}

func authorizedStackCleanup(m Machine, a dockerAction) bool {
	projectID := strings.TrimPrefix(a.Target, "nv-")
	automatic := a.DeploymentID != ""
	found := false
	for _, p := range appState.Projects {
		if p.ID != projectID {
			continue
		}
		if !automatic || p.DeletedAt == "" || p.Stack != "compose" || p.TenantID != m.TenantID || projectPlacementMachineID(p) != m.ID {
			return false
		}
		found = true
	}
	if !automatic {
		return !found
	}
	if found {
		for _, d := range appState.Deployments {
			if d.ID == a.DeploymentID && d.MachineID == m.ID && d.ProjectID == projectID && d.MachineAction == "remove" && d.Status == "queued" && !d.CancelRequested {
				return true
			}
		}
	}
	return false
}

// Persist one parent action. Each worker command has a unique acknowledgement ID.
// A fresh inventory, not the command's exit status, determines the next step.
func advanceStackCleanup(m Machine, a *dockerAction, rep dockerReport, resultID, status string, now time.Time) *dockerAction {
	if a.StepID != "" && (resultID != a.StepID || (status != "done" && status != "failed")) {
		return nil
	}
	if !rep.Available {
		// The worker sends each result once. Wait for its next usable inventory.
		a.StepID = ""
		return nil
	}
	a.Updated = now
	c, ok := stackTarget(rep, a.Target)
	if !ok || !authorizedStackCleanup(m, *a) || now.Sub(a.Created) > 15*time.Minute {
		a.Status = "failed"
		return nil
	}
	if c.ID == "" {
		a.Status = "done"
		return nil
	}
	op := "stop"
	if strings.HasPrefix(c.Status, "Exited") || c.Status == "Created" || c.Status == "Dead" {
		op = "remove"
	}
	step := op + ":" + c.ID
	if step != a.Step {
		a.Step = step
		a.Attempts = 0
	}
	// Bound retries even when a worker alternates inventory order.
	if a.Attempts >= 3 || a.Commands >= 256 {
		a.Status = "failed"
		return nil
	}
	a.Commands++
	a.Attempts++
	a.StepID = randomHex(16)
	a.Status = "running"
	if a.Claimed == nil {
		a.Claimed = &now
	}
	return &dockerAction{ID: a.StepID, Action: op, Target: c.ID}
}
