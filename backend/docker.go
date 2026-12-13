package main

import (
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"os"
	"regexp"
	"slices"
	"time"
)

type dockerAction struct {
	DeploymentID string     `json:"deploymentId,omitempty"`
	StepID       string     `json:"stepId,omitempty"`
	Step         string     `json:"step,omitempty"`
	Attempts     int        `json:"attempts,omitempty"`
	Commands     int        `json:"commands,omitempty"`
	ID           string     `json:"id"`
	Actor        string     `json:"actor"`
	Action       string     `json:"action"`
	Target       string     `json:"target"`
	Name         string     `json:"name"`
	Status       string     `json:"status"`
	Claimed      *time.Time `json:"claimed,omitempty"`
	Created      time.Time  `json:"created"`
	Updated      time.Time  `json:"updated"`
}

type dockerContainer struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Image     string `json:"image"`
	Status    string `json:"status"`
	Protected bool   `json:"protected"`
	Usage     string `json:"usage"`
	Stack     string `json:"stack"`
}
type dockerReport struct {
	Cleanup    bool              `json:"cleanup"`
	Updated    time.Time         `json:"updated"`
	Available  bool              `json:"available"`
	Containers []dockerContainer `json:"containers"`
	Stacks     []string          `json:"stacks"`
	Images     []string          `json:"images"`
	Volumes    []string          `json:"volumes"`
	Networks   []string          `json:"networks"`
}

// Guarded by mu. Never persist application logs in the state file.
var dockerReports = map[string]dockerReport{}

type dockerOutput struct {
	IsLog   bool      `json:"-"`
	ID      string    `json:"id"`
	Text    string    `json:"text"`
	Expires time.Time `json:"-"`
}

var dockerOutputs = map[string]dockerOutput{}
var dockerID = regexp.MustCompile("^[0-9a-f]{64}$")

var dockerResource = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,95}$")
var dockerImage = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_.:/@-]{0,254}$")

func dockerTarget(action, target string, report dockerReport) (string, int) {
	switch action {
	case purgeStack:
		if slices.Contains(orphanStacks(report), target) {
			return target, 200
		}
		return "", 403
	case "cleanup":
		if target == "unused" && report.Cleanup {
			return "Docker storage", 200
		}
	case "start", "stop", "restart", "remove", "logs":
		if !dockerID.MatchString(target) {
			return "", 400
		}
		for _, c := range report.Containers {
			if c.ID == target {
				if c.Protected {
					return "", 403
				}
				return c.Name, 200
			}
		}
		return "", 404
	case "pull", "remove-image":
		if dockerImage.MatchString(target) {
			return target, 200
		}
	case "create-volume", "create-network", "remove-volume", "remove-network":
		if dockerResource.MatchString(target) {
			return target, 200
		}
	case "stack-up", "stack-stop", "stack-restart":
		if dockerResource.MatchString(target) && slices.Contains(report.Stacks, target) {
			return target, 200
		}
	}
	return "", 400
}

func dockerPending(a dockerAction) bool { return a.Status == "queued" || a.Status == "running" }

func dockerTimeout(a dockerAction) time.Duration {
	if a.Status == "running" && (a.Action == "pull" || a.Action == "stack-up" || a.Action == "cleanup") {
		return 17 * time.Minute
	}
	return 2 * time.Minute
}

func dockerHistory(id string, now time.Time) []dockerAction {
	rows := append([]dockerAction{}, appState.DockerHistory[id]...)
	for i, a := range rows {
		if dockerPending(a) && now.Sub(a.Updated) > dockerTimeout(a) {
			rows[i].Status = "expired"
			rows[i].Updated = a.Updated.Add(dockerTimeout(a))
		}
	}
	return rows
}

func saveDocker(id string, rows []dockerAction) bool {
	if appState.DockerHistory == nil {
		appState.DockerHistory = map[string][]dockerAction{}
	}
	prev := appState.DockerHistory[id]
	appState.DockerHistory[id] = rows
	if saveStateLocked() != nil {
		appState.DockerHistory[id] = prev
		return false
	}
	return true
}

func handleDocker(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	claims, ok := getRequestClaims(r)
	if !ok || claims.Role != "owner" {
		w.WriteHeader(403)
		return
	}
	id := r.URL.Query().Get("id")
	var req struct{ Action, Target string }
	if r.Method == "POST" {
		if r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&req) != nil {
			w.WriteHeader(400)
			return
		}

	}
	mu.Lock()
	defer mu.Unlock()
	machines := appState.Machines
	if id == "__host__" && claims.TenantID == "default" {
		machines = []Machine{{ID: id, TenantID: "default"}}
	}
	for _, m := range machines {
		if id != m.ID || (claims.TenantID != "default" && claims.TenantID != m.TenantID) {
			continue
		}
		now := time.Now().UTC()
		rep := dockerReports[id]
		rows := dockerHistory(id, now)
		online := rep.Available && now.Sub(rep.Updated) < 45*time.Second && (id == "__host__" || isMachineOnline(m, now))
		if r.Method == "GET" {
			out := dockerOutputs[id]
			if now.After(out.Expires) {
				delete(dockerOutputs, id)
				out = dockerOutput{}
			}
			// Inventory polling must never include a container log snapshot.
			if out.IsLog && r.URL.Query().Get("logRequest") != out.ID {
				out = dockerOutput{}
			}
			writeJSON(w, 200, map[string]any{"orphans": orphanStacks(rep), "online": online, "report": rep, "history": rows, "output": out})
			return
		}
		if req.Action == "cancel-job" || req.Action == "delete-job" {
			for i, row := range rows {
				if row.ID != req.Target {
					continue
				}
				switch {
				case req.Action == "cancel-job" && row.Status == "queued":
					rows[i].Status, rows[i].Updated = "cancelled", now
				case req.Action == "delete-job" && !dockerPending(row):
					rows = append(rows[:i], rows[i+1:]...)
				default:
					w.WriteHeader(409)
					return
				}
				if !saveDocker(id, rows) {
					w.WriteHeader(500)
					return
				}
				if dockerOutputs[id].ID == row.ID {
					delete(dockerOutputs, id)
				}
				w.WriteHeader(204)
				return
			}
			w.WriteHeader(404)
			return
		}
		if !online || (len(rows) > 0 && dockerPending(rows[0])) {
			w.WriteHeader(409)
			return
		}
		name, code := dockerTarget(req.Action, req.Target, rep)
		if code != 200 {
			w.WriteHeader(code)
			return
		}
		a := dockerAction{ID: randomHex(16), Actor: claims.UserID, Action: req.Action, Target: req.Target, Name: name, Status: "queued", Created: now, Updated: now}
		rows = append([]dockerAction{a}, rows...)
		if !saveDocker(id, rows[:min(100, len(rows))]) {
			w.WriteHeader(500)
			return
		}
		writeJSON(w, 202, a)
		return
	}
	w.WriteHeader(404)
}

func pollDocker(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Token, ID, Status, Output string
		Report                    dockerReport
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(&body) != nil || len(body.Output) > 32768 {
		w.WriteHeader(400)
		return
	}
	m, ok := authenticateMachineToken(body.Token)
	if local := os.Getenv("NV_LOCAL_AGENT_TOKEN"); len(local) >= 32 && subtle.ConstantTimeCompare([]byte(body.Token), []byte(local)) == 1 {
		m, ok = Machine{ID: "__host__"}, true
	}
	if !ok {
		w.WriteHeader(401)
		return
	}
	mu.Lock()
	defer mu.Unlock()
	now := time.Now().UTC()
	body.Report.Updated = now
	dockerReports[m.ID] = body.Report
	rows := dockerHistory(m.ID, now)
	var job *dockerAction
	if len(rows) > 0 {
		if rows[0].Status == "expired" && appState.DockerHistory[m.ID][0].Status != "expired" && !saveDocker(m.ID, rows) {
			w.WriteHeader(500)
			return
		}
		a := &rows[0]
		if a.Action == purgeStack && dockerPending(*a) {
			before := *a
			job = advanceStackCleanup(m, a, body.Report, body.ID, body.Status, now)
			if before != *a && !saveDocker(m.ID, rows) {
				w.WriteHeader(500)
				return
			}
		} else if a.Status == "running" && body.ID == a.ID && (body.Status == "failed" || body.Status == "done") {
			a.Status = body.Status
			a.Updated = now
			if !saveDocker(m.ID, rows) {
				w.WriteHeader(500)
				return
			}
			dockerOutputs[m.ID] = dockerOutput{ID: a.ID, Text: body.Output, Expires: now.Add(5 * time.Minute), IsLog: a.Action == "logs"}
		} else if a.Status == "queued" && body.Report.Available {
			a.Status = "running"
			a.Claimed = &now
			a.Updated = now
			if !saveDocker(m.ID, rows) {
				w.WriteHeader(500)
				return
			}
			job = a
		}
	}
	writeJSON(w, 200, map[string]any{"job": job})
}
