package server

import (
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"goecs-web/internal/schedule"
)

// Only the most recent schedule change can be undone. Never rewind run
// history, upload preferences or another editor's later changes.
type planUndo struct {
	token, zone, id string
	before          []schedule.Plan
}

func (s *server) commitPlan(w http.ResponseWriter, next State, p schedule.Plan) {
	previous := &planUndo{token: rand.Text(), zone: s.state.Settings.TimeZone, id: p.ID, before: s.state.Plans}
	if s.savePreferences(w, next) {
		s.undo = previous
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(struct {
			schedule.Plan
			Undo string
		}{p, s.undo.token})
	}
}

func (s *server) undoPlan(w http.ResponseWriter, r *http.Request) {
	var req struct{ Undo string }
	if !decodeInput(w, r, &req) {
		return
	}
	if s.undo == nil || req.Undo != s.undo.token {
		http.Error(w, "plan_changed", 409)
		return
	}
	next := s.state
	next.Settings.TimeZone = s.undo.zone
	next.Plans = slices.Clone(s.undo.before)
	for i := range next.Plans {
		if next.Plans[i].ID == s.undo.id {
			next.Plans[i].Revision += 2 // reject drafts from both sides of this change
		}
	}
	if s.savePreferences(w, next) {
		s.undo = nil
	}
}

func decodeInput(w http.ResponseWriter, r *http.Request, dst any) bool {
	limit := int64(4096)
	if r.URL.Path == "/plans" {
		limit = 64 << 10 // allow a full year of dates plus parameter snapshots
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	if dec.Decode(dst) != nil || dec.Decode(new(any)) != io.EOF {
		code := "invalid_plan"
		if r.URL.Path == "/settings" || r.URL.Path == "/run" {
			code = "invalid_params"
		}
		http.Error(w, code, http.StatusBadRequest)
		return false
	}
	return true
}

// Called under mu. A revision applies to one schedule only, so independent
// editors can safely change different plans without replacing the list.
func (s *server) handlePlan(w http.ResponseWriter, r *http.Request) {
	var input struct {
		schedule.Plan
		TimeZone *string
	}
	var change struct {
		ID       string
		Revision uint64
		Enabled  *bool
	}
	path := r.URL.Path
	if path == "/plans/toggle" || path == "/plans/delete" {
		if !decodeInput(w, r, &change) {
			return
		}
		if change.ID == "" || (path == "/plans/toggle") != (change.Enabled != nil) {
			http.Error(w, "invalid_plan", 400)
			return
		}
		input.ID, input.Revision = change.ID, change.Revision
	} else if !decodeInput(w, r, &input) {
		return
	}

	next := s.state
	next.Plans = slices.Clone(s.state.Plans)
	p := input.Plan
	if path == "/plan" {
		// An old client cannot identify which of several schedules to edit.
		if len(next.Plans) > 1 || p.ID != "" || p.Revision != 0 {
			http.Error(w, "plan_changed", 409)
			return
		}
		p.Name = "原定时计划"
		if len(next.Plans) == 1 {
			old := next.Plans[0]
			p.ID, p.Revision, p.Name = old.ID, old.Revision, old.Name
		}
	}
	var previous schedule.Plan
	index := -1
	if p.ID != "" {
		index = slices.IndexFunc(next.Plans, func(old schedule.Plan) bool { return old.ID == p.ID })
		if index < 0 || p.Revision != next.Plans[index].Revision {
			http.Error(w, "plan_changed", 409)
			return
		}
		previous = next.Plans[index]
		if path == "/plans/delete" {
			next.Plans = slices.Delete(next.Plans, index, index+1)
			s.commitPlan(w, next, previous)
			return
		}
		if path == "/plans/toggle" {
			p = previous
			p.Enabled = *change.Enabled
		} else if previous.Repeat != "" && p.Repeat == "" {
			// A stale editor must not replace selected dates with a daily plan.
			http.Error(w, "plan_changed", 409)
			return
		}
	} else if p.Revision != 0 {
		http.Error(w, "invalid_plan", 400)
		return
	}
	p.Name = strings.TrimSpace(p.Name)
	if !p.ValidSchedule() {
		http.Error(w, "invalid_plan", 400)
		return
	}
	params, err := p.Params.Snapshot(p.Items, previous.Params, next.Defaults)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	p.Params = params
	if input.TimeZone != nil {
		next.Settings.TimeZone = *input.TimeZone
	}
	zone, err := schedule.LoadZone(next.Settings.TimeZone)
	if err != nil {
		http.Error(w, "invalid_time_zone", 400)
		return
	}
	local := time.Now().In(zone)
	// A zone change can invalidate a future clock time. It must never
	// prevent the operator from switching an existing plan off.
	if (path != "/plans/toggle" || p.Enabled) && !p.DatesAvailable(previous, local) {
		http.Error(w, "dates_elapsed", 400)
		return
	}
	p.Anchor(previous, local)
	p.Configured = true
	p.Revision++
	if index < 0 {
		p.ID = rand.Text()
		next.Plans = append(next.Plans, p)
	} else {
		next.Plans[index] = p
	}
	s.commitPlan(w, next, p)
}
