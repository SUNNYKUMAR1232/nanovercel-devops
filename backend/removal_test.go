package main

import "testing"

func TestRemovalScope(t *testing.T) {
	old := appState
	defer func() { appState = old }()
	m := Machine{ID: "server", TenantID: "one", Status: "connected"}
	a := Project{ID: "a", MachineID: m.ID, TenantID: "one", DeletedAt: "today"}
	b := a
	b.ID = "b"
	appState = State{Machines: []Machine{m}, Projects: []Project{a, b}}
	queueProjectRemovalLocked(a.ID, m.ID)
	queueProjectRemovalLocked(a.ID, m.ID)
	if len(appState.Deployments) != 1 {
		t.Fatal("duplicate cleanup")
	}
	finishRemovalLocked(m, a.ID)
	if len(appState.Machines) != 1 || len(appState.Projects) != 1 || appState.Projects[0].ID != b.ID {
		t.Fatal("project purge affected sibling or machine")
	}
	finishRemovalLocked(m, b.ID)
	if len(appState.Machines) != 1 {
		t.Fatal("last project purge unregistered machine")
	}
	appState.Machines[0].Status = "removing"
	appState.Projects = []Project{a, b}
	finishRemovalLocked(m, a.ID)
	if len(appState.Machines) != 1 {
		t.Fatal("machine removed before all projects finished")
	}
	finishRemovalLocked(m, b.ID)
	if len(appState.Machines) != 0 {
		t.Fatal("machine still registered")
	}
}

func TestRemovalStreamRecovery(t *testing.T) {
	d := DeploymentRecord{ID: "test-purge", Log: "queued\n"}
	defer func() {
		depStreamsMu.Lock()
		delete(depStreams, d.ID)
		depStreamsMu.Unlock()
	}()
	ensureRemovalStream(d)
	s := getDepStream(d.ID)
	lines, ch, _, _ := s.subscribe()
	defer s.unsubscribe(ch)
	ensureRemovalStream(d)
	if len(lines) != 1 || lines[0] != "queued" || getDepStream(d.ID) != s {
		t.Fatal("lost purge history or subscription on lease recovery")
	}
	s.finish("ready")
	if _, ok := <-ch; ok || s.finalStatus() != "ready" {
		t.Fatal("missing purge completion")
	}
}
