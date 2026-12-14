package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

//go:embed analytics.js
var analyticsScript []byte

type visit struct {
	At                                      int64
	Visitor, Path, Browser, Referrer, Event string
}

var visitFilename = regexp.MustCompile("^[a-f0-9]{64}[.]jsonl$")
var visitID = regexp.MustCompile("^[a-f0-9]{32}$")
var eventName = regexp.MustCompile("^[a-zA-Z0-9_.-]{1,48}$")
var analyticsLock sync.Mutex
var analyticsCleaned string

func analyticsScope(r *http.Request, collecting bool) string {
	id := r.URL.Query().Get("project")
	if id == "" {
		return ""
	}
	claims, ok := getRequestClaims(r)
	if id == "__control_plane__" {
		if !ok || !isControlPlaneAdmin(claims) {
			return ""
		}
		// Retain existing visits in the workspace's original dashboard namespace.
		return "dashboard:" + claims.TenantID
	}
	mu.RLock()
	defer mu.RUnlock()
	for _, p := range appState.Projects {
		if p.ID != id || p.DeletedAt != "" {
			continue
		}
		if collecting {
			root, ssl := getTenantMainDomainLocked(p.TenantID)
			host, _ := effectiveProjectHost(p, root, ssl)
			if host == "" || !strings.EqualFold(host, (&url.URL{Host: r.Host}).Hostname()) {
				return ""
			}
		} else if !ok || !tenantOwnsProject(claims, p) {
			return ""
		}
		return "project:" + p.TenantID + ":" + p.ID
	}
	return ""
}

func visitBrowser(ua string) string {
	for _, b := range [][2]string{{"Edg/", "Edge"}, {"OPR/", "Opera"}, {"Firefox/", "Firefox"}, {"FxiOS/", "Firefox"}, {"Chrome/", "Chrome"}, {"CriOS/", "Chrome"}, {"Safari/", "Safari"}} {
		if strings.Contains(ua, b[0]) {
			return b[1]
		}
	}
	return "Other"
}

func visitFile(scope string, day time.Time) string {
	return filepath.Join(stateFile+".analytics", day.Format(time.DateOnly), fmt.Sprintf("%x.jsonl", sha256.Sum256([]byte(scope))))
}

func storeVisit(scope string, v visit) error {
	day := time.Unix(v.At, 0).UTC()
	file := visitFile(scope, day)
	dir := filepath.Dir(file)
	analyticsLock.Lock()
	defer analyticsLock.Unlock()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if analyticsCleaned != dir {
		root := filepath.Dir(dir)
		entries, err := os.ReadDir(root)
		if err != nil {
			return err
		}
		for _, e := range entries {
			d, err := time.Parse(time.DateOnly, e.Name())
			if err == nil && e.IsDir() && d.Before(day.Truncate(24*time.Hour).AddDate(0, 0, -6)) {
				expired := filepath.Join(root, e.Name())
				files, err := os.ReadDir(expired)
				if err != nil {
					return err
				}
				for _, file := range files {
					if file.Type().IsRegular() && visitFilename.MatchString(file.Name()) {
						if err := os.Remove(filepath.Join(expired, file.Name())); err != nil {
							return err
						}
					}
				}
				_ = os.Remove(expired) // Leave directories with unrelated files intact.
			}
		}
		analyticsCleaned = dir
	}
	f, err := os.OpenFile(file, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if info.Size() >= 4<<20 {
		return errors.New("daily limit reached")
	}
	return json.NewEncoder(f).Encode(v)
}

// Presence stays in memory and never contributes to the historical report.
var presence = struct {
	sync.Mutex
	scopes    map[string]map[string]int64
	nextSweep int64
}{scopes: make(map[string]map[string]int64)}

func liveVisitors(scope, visitor string, now int64) int {
	presence.Lock()
	defer presence.Unlock()
	prune := func(key string) {
		for id, last := range presence.scopes[key] {
			if last <= now-60 {
				delete(presence.scopes[key], id)
			}
		}
		if len(presence.scopes[key]) == 0 {
			delete(presence.scopes, key)
		}
	}
	if now >= presence.nextSweep {
		for key := range presence.scopes {
			prune(key)
		}
		presence.nextSweep = now + 60
	} else if visitor == "" {
		prune(scope)
	}
	if visitor != "" {
		if presence.scopes[scope] == nil {
			presence.scopes[scope] = make(map[string]int64)
		}
		presence.scopes[scope][visitor] = now
	}
	return len(presence.scopes[scope])
}

func collectVisit(w http.ResponseWriter, r *http.Request) {
	scope := analyticsScope(r, true)
	if scope == "" {
		w.WriteHeader(403)
		return
	}
	var input struct {
		Visitor, Path, Referrer, Event string
		Heartbeat, Hidden              bool
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&input) != nil || !visitID.MatchString(input.Visitor) || (input.Event != "" && !eventName.MatchString(input.Event)) {
		w.WriteHeader(400)
		return
	}
	path, _, _ := strings.Cut(input.Path, "?")
	path, _, _ = strings.Cut(path, "#")
	if !strings.HasPrefix(path, "/") || len(path) > 256 || strings.ContainsAny(path, "\r\n") {
		w.WriteHeader(400)
		return
	}
	ref := "Direct"
	if u, err := url.Parse(input.Referrer); err == nil && u.Hostname() != "" && len(u.Hostname()) <= 253 && (u.Scheme == "http" || u.Scheme == "https") {
		ref = strings.ToLower(u.Hostname())
	}
	v := visit{time.Now().Unix(), fmt.Sprintf("%x", sha256.Sum256([]byte(scope+":"+input.Visitor))), path, visitBrowser(r.UserAgent()), ref, input.Event}
	if !input.Hidden {
		liveVisitors(scope, v.Visitor, v.At)
	}
	if input.Heartbeat {
		w.WriteHeader(204)
		return
	}
	if err := storeVisit(scope, v); err != nil {
		w.WriteHeader(503)
		return
	}
	w.WriteHeader(204)
}

type traffic struct {
	Daily                                                 [7]int
	Live, Visitors, Sessions, Pageviews, Bounces, Seconds int
	Browsers, Pages, Referrers, Events                    map[string]int
	Today, Yesterday                                      [24]int
	Heat                                                  [7][12]int
	Limited                                               bool
}

func readTraffic(scope string, now time.Time) (traffic, error) {
	t := traffic{Live: liveVisitors(scope, "", now.Unix()), Browsers: map[string]int{}, Pages: map[string]int{}, Referrers: map[string]int{}, Events: map[string]int{}}
	type session struct {
		last   int64
		single bool
	}
	sessions := map[string]session{}
	today := now.UTC().Truncate(24 * time.Hour)
	for i := 6; i >= 0; i-- {
		file := visitFile(scope, today.AddDate(0, 0, -i))
		analyticsLock.Lock()
		data, err := os.ReadFile(file)
		analyticsLock.Unlock()
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return t, err
		}
		if len(data) >= 4<<20 {
			t.Limited = true
		}
		scanner := bufio.NewScanner(bytes.NewReader(data))
		for scanner.Scan() {
			var v visit
			if err := json.Unmarshal(scanner.Bytes(), &v); err != nil {
				return t, err
			}
			if v.Event != "" {
				t.Events[v.Event]++
				continue
			}
			at := time.Unix(v.At, 0).UTC()
			h := at.Hour()
			if i == 0 {
				t.Today[h]++
			} else if i == 1 {
				t.Yesterday[h]++
			}
			t.Heat[(int(at.Weekday())+6)%7][h/2]++
			t.Pages[v.Path]++
			t.Pageviews++
			t.Daily[6-i]++
			s, exists := sessions[v.Visitor]
			if !exists || v.At-s.last >= 1800 {
				t.Sessions++
				t.Browsers[v.Browser]++
				t.Referrers[v.Referrer]++
				t.Bounces++
				s.single = true
			} else {
				if s.single {
					t.Bounces--
					s.single = false
				}
				t.Seconds += max(0, int(v.At-s.last))
			}
			s.last = v.At
			sessions[v.Visitor] = s
		}
		if err := scanner.Err(); err != nil {
			return t, err
		}
	}
	t.Visitors = len(sessions)
	return t, nil
}

type projectTraffic struct {
	Daily                                                 [7]int
	Live, Visitors, Sessions, Pageviews, Bounces, Seconds int
	Limited                                               bool
}

// Return only the totals used on Overview, never the path or referrer maps.
func overviewTraffic(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	claims, ok := getRequestClaims(r)
	if !ok || claims.TenantID == "" {
		w.WriteHeader(401)
		return
	}
	scopes := make(map[string]string)
	if isControlPlaneAdmin(claims) {
		scopes["__control_plane__"] = "dashboard:" + claims.TenantID
	}
	mu.RLock()
	for _, p := range appState.Projects {
		if p.DeletedAt == "" && p.ID != "__control_plane__" && tenantOwnsProject(claims, p) {
			scopes[p.ID] = "project:" + p.TenantID + ":" + p.ID
		}
	}
	mu.RUnlock()
	now := time.Now().UTC()
	totals := make(map[string]*projectTraffic, len(scopes))
	for id, scope := range scopes {
		if r.Context().Err() != nil {
			return
		}
		t, err := readTraffic(scope, now)
		if err != nil {
			totals[id] = nil
			continue
		}
		totals[id] = &projectTraffic{Live: t.Live, Daily: t.Daily, Visitors: t.Visitors, Sessions: t.Sessions, Pageviews: t.Pageviews, Bounces: t.Bounces, Seconds: t.Seconds, Limited: t.Limited}
	}
	writeJSON(w, 200, map[string]any{"projects": totals, "utcDate": now.Format(time.DateOnly)})
}

func registerAnalytics(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/analytics/overview", requireAuth(overviewTraffic))
	mux.HandleFunc("GET /analytics.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript")
		_, _ = w.Write(analyticsScript)
	})
	mux.HandleFunc("POST /api/analytics/event", collectVisit)
	mux.HandleFunc("GET /api/analytics", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		scope := analyticsScope(r, false)
		if scope == "" {
			w.WriteHeader(404)
			return
		}
		result, err := readTraffic(scope, time.Now())
		if err != nil {
			w.WriteHeader(500)
			return
		}
		writeJSON(w, 200, result)
	}))
}
