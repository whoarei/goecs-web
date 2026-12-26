package server

import (
	"crypto/subtle"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"goecs-web/internal/engine"
	"goecs-web/internal/schedule"
	"goecs-web/web"
)

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if token := os.Getenv("WEB_PASSWORD"); token != "" {
		u, p, _ := r.BasicAuth()
		if u != loginName() || subtle.ConstantTimeCompare([]byte(p), []byte(token)) != 1 {
			w.Header().Set("WWW-Authenticate", `Basic realm="GoECS"`)
			http.Error(w, "login_required", 401)
			return
		}
	}

	if web.ServeAsset(w, r) {
		return
	}

	if r.Header.Get("X-Goecs") != "1" {
		http.Error(w, "forbidden", 403)
		return
	}

	switch r.URL.Path {
	case "/librespeed":
		s.speedtest.ServeHTTP(w, r)
		return
	case "/cleanup":
		s.handleCleanup(w, r)
		return
	case "/file":
		serveRunFile(w, r)
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if r.URL.Path == "/state" {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(struct {
			State
			Fields map[string][]engine.Field
		}{s.state, engine.Fields})
		return
	}
	if r.Method != "POST" {
		http.Error(w, "post_required", 405)
		return
	}

	switch r.URL.Path {
	case "/stop":
		if s.stop != nil && r.URL.Query().Get("id") == s.state.Runs[0].ID {
			s.stop()
		}
	case "/settings":
		s.handleSettings(w, r)
	case "/run":
		s.handleRun(w, r)
	case "/plan", "/plans", "/plans/toggle", "/plans/delete":
		s.handlePlan(w, r)
	case "/plans/undo":
		s.undoPlan(w, r)
	default:
		http.NotFound(w, r)
	}
}

func serveRunFile(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	id, k, file := q.Get("id"), q.Get("key"), q.Get("file")
	if _, err := strconv.ParseUint(id, 10, 64); err != nil || !engine.ValidModule(k) || (file != "report.json" && file != "output.log") {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	variant := 0
	if q.Has("variant") {
		v, err := strconv.ParseUint(q.Get("variant"), 10, 31)
		if err != nil || v < 2 {
			http.NotFound(w, r)
			return
		}
		variant = int(v)
	}
	http.ServeFile(w, r, filepath.Join(id, engine.StepDir(k, variant), file))
}

func (s *server) handleRun(w http.ResponseWriter, r *http.Request) {
	var p schedule.Plan
	if !decodeInput(w, r, &p) {
		return
	}
	if !p.Valid() {
		http.Error(w, "invalid_run", 400)
		return
	}
	params, err := p.Params.Snapshot(p.Items, nil, s.state.Defaults)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	p.Params = params
	if err := s.launch(p.Tests(), "手动"); err != nil {
		if err == errRunInProgress {
			http.Error(w, err.Error(), 409)
			return
		}
		log.Printf("start run: %v", err)
		http.Error(w, "start_failed", 500)
	}
}

func (s *server) handleSettings(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Language string
		Upload   *bool
		TimeZone *string
		Defaults engine.Options
	}
	if !decodeInput(w, r, &input) {
		return
	}
	if input.Upload == nil || (input.Language != "zh" && input.Language != "en") {
		http.Error(w, "invalid_settings", 400)
		return
	}
	next := s.state
	defaults, err := input.Defaults.ResolveDefaults(next.Defaults)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	next.Defaults = defaults
	next.Settings.Language, next.Settings.Upload = input.Language, *input.Upload
	if input.TimeZone != nil {
		next.Settings.TimeZone = *input.TimeZone
		if _, err := schedule.LoadZone(next.Settings.TimeZone); err != nil {
			http.Error(w, "invalid_time_zone", 400)
			return
		}
	}
	s.savePreferences(w, next)
}

// The caller holds mu. Keep the old state (including active run pointers)
// intact until the replacement has reached disk.
func (s *server) savePreferences(w http.ResponseWriter, next State) bool {
	if err := save(next); err != nil {
		log.Printf("save preferences: %v", err)
		http.Error(w, "save_failed", 500)
		return false
	}
	if s.state.Settings.TimeZone != next.Settings.TimeZone {
		s.undo = nil
	}
	s.state = next
	return true
}
