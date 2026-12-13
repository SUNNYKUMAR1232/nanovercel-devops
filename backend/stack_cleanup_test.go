package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestComposeRemovalViaLegacyPoll(t *testing.T) {
	old, file, reports := appState, stateFile, dockerReports
	defer func() { appState, stateFile, dockerReports = old, file, reports }()
	stateFile = filepath.Join(t.TempDir(), "state.json")
	dockerReports = map[string]dockerReport{}
	m := Machine{ID: "machine", TenantID: "one", AgentToken: "fixture"}
	p := Project{ID: newProjectID(), Stack: "compose", TenantID: m.TenantID, MachineID: m.ID, DeletedAt: "today"}
	appState = State{Machines: []Machine{m}, Projects: []Project{p}}
	queueProjectRemovalLocked(p.ID, m.ID)
	id := appState.Deployments[0].ID
	defer func() { depStreamsMu.Lock(); delete(depStreams, id); depStreamsMu.Unlock() }()
	claim := func() bool {
		w := httptest.NewRecorder()
		handleMachineJobClaim(w, httptest.NewRequest("POST", "/", strings.NewReader(`{"token":"fixture","composeJobs":true}`)))
		var res struct{ Job *MachineDeploymentJob }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &res) != nil {
			t.Fatalf("claim %d", w.Code)
		}
		return res.Job != nil && res.Job.Action == "remove"
	}
	web := dockerContainer{Stack: "nv-" + p.ID, ID: strings.Repeat("a", 64), Status: "Up 1 hour"}
	sibling := dockerContainer{Stack: "nv-" + newProjectID(), ID: strings.Repeat("b", 64), Status: "Up"}
	poll := func(result string, containers ...dockerContainer) *dockerAction {
		payload, _ := json.Marshal(map[string]any{"token": m.AgentToken, "id": result, "status": "done", "report": dockerReport{Available: true, Containers: containers}})
		w := httptest.NewRecorder()
		pollDocker(w, httptest.NewRequest("POST", "/", bytes.NewReader(payload)))
		var res struct{ Job *dockerAction }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &res) != nil {
			t.Fatalf("poll %d", w.Code)
		}
		return res.Job
	}
	poll("", sibling, web)
	if claim() {
		t.Fatal("premature cleanup")
	}
	stop := poll("", sibling, web)
	if stop == nil || stop.Action != "stop" || stop.Target != web.ID {
		t.Fatal("expected scoped stop")
	}
	if poll("wrong", sibling) != nil || claim() {
		t.Fatal("unexpected acknowledgement advanced cleanup")
	}
	web.Status = "Exited (0) 2 seconds ago"
	remove := poll(stop.ID, sibling, web)
	if remove == nil || remove.Action != "remove" || remove.Target != web.ID || remove.ID == stop.ID {
		t.Fatal("expected scoped remove")
	}
	if poll(remove.ID, sibling) != nil || !claim() || appState.DockerHistory[m.ID][0].Status != "done" {
		t.Fatal("verified cleanup did not release job")
	}
}

func TestOrphanCleanupScopeAndRetry(t *testing.T) {
	old := appState
	defer func() { appState = old }()
	p := Project{ID: newProjectID(), TenantID: "one", DeletedAt: "today"}
	appState = State{Projects: []Project{p}}
	c := dockerContainer{Stack: "nv-" + p.ID, ID: strings.Repeat("c", 64), Status: "Created"}
	rep := dockerReport{Available: true, Containers: []dockerContainer{c}}
	if _, code := dockerTarget(purgeStack, c.Stack, rep); code != 403 {
		t.Fatal("trashed project treated as orphan")
	}
	c.Stack = "nv-" + newProjectID()
	rep.Containers[0] = c
	if _, code := dockerTarget(purgeStack, c.Stack, rep); code != 200 {
		t.Fatal("orphan unavailable")
	}
	now := time.Now()
	a := dockerAction{Target: c.Stack, Created: now, Action: purgeStack}
	for i := 0; i < 3; i++ {
		job := advanceStackCleanup(Machine{}, &a, rep, a.StepID, "failed", now)
		if job == nil || job.Action != "remove" {
			t.Fatal("expected bounded retry")
		}
	}
	if advanceStackCleanup(Machine{}, &a, rep, a.StepID, "failed", now) != nil || a.Status != "failed" {
		t.Fatal("unbounded retry")
	}
	c.Protected = true
	rep.Containers = append(rep.Containers, c)
	if _, code := dockerTarget(purgeStack, c.Stack, rep); code != 403 {
		t.Fatal("protected stack offered")
	}
	if _, ok := stackTarget(rep, c.Stack); ok {
		t.Fatal("partially protected stack accepted")
	}
	if _, ok := stackTarget(dockerReport{Available: true}, c.Stack); ok {
		t.Fatal("missing inventory treated as empty")
	}
}

func TestStackCleanupAuthorizationAndPersistence(t *testing.T) {
	old := appState
	defer func() { appState = old }()
	p := Project{ID: newProjectID(), TenantID: "one", MachineID: "m", Stack: "compose", DeletedAt: "today"}
	d := DeploymentRecord{ID: "purge", ProjectID: p.ID, MachineID: p.MachineID, MachineAction: "remove", Status: "queued"}
	appState = State{Projects: []Project{p}, Deployments: []DeploymentRecord{d}}
	m := Machine{ID: p.MachineID, TenantID: p.TenantID}
	a := dockerAction{ID: "parent", DeploymentID: d.ID, Action: purgeStack, Target: "nv-" + p.ID, StepID: "child", Attempts: 2, Commands: 3}
	if authorizedStackCleanup(Machine{ID: m.ID, TenantID: "other"}, a) || authorizedStackCleanup(Machine{ID: "other", TenantID: m.TenantID}, a) {
		t.Fatal("accepted wrong tenant or machine")
	}
	data, err := json.Marshal(a)
	var loaded dockerAction
	if err != nil || json.Unmarshal(data, &loaded) != nil || loaded != a || !authorizedStackCleanup(m, loaded) {
		t.Fatal("lost cleanup tracking after reload")
	}
	appState.Deployments[0].Status = "cancelled"
	if authorizedStackCleanup(m, a) {
		t.Fatal("continued cancelled purge")
	}
	appState.Projects = nil
	if authorizedStackCleanup(m, a) {
		t.Fatal("automatic purge became orphan removal")
	}
	var legacy dockerAction
	if json.Unmarshal([]byte(`{"action":"stop","status":"queued"}`), &legacy) != nil || legacy.DeploymentID != "" || !dockerPending(legacy) {
		t.Fatal("legacy action changed")
	}
}
