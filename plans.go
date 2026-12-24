package main

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Keep attribution independent of subsequent edits, expiry and deletion.
type PlanRef struct {
	ID, Name string
	Items    []string
}

// Only the most recent schedule change can be undone. Never rewind run
// history, upload preferences or another editor's later changes.
type planUndo struct {
	token, zone, id string
	before          []Plan
}

var undo *planUndo

func commitPlan(w http.ResponseWriter, next State, p Plan) {
	previous := &planUndo{token: rand.Text(), zone: state.Settings.TimeZone, id: p.ID, before: state.Plans}
	if savePreferences(w, next) {
		undo = previous
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(struct {
			Plan
			Undo string
		}{p, undo.token})
	}
}

func undoPlan(w http.ResponseWriter, r *http.Request) {
	var req struct{ Undo string }
	if !decodePlan(w, r, &req) {
		return
	}
	if undo == nil || req.Undo != undo.token {
		http.Error(w, "plan_changed", 409)
		return
	}
	next := state
	next.Settings.TimeZone = undo.zone
	next.Plans = slices.Clone(undo.before)
	for i := range next.Plans {
		if next.Plans[i].ID == undo.id {
			next.Plans[i].Revision += 2 // reject drafts from both sides of this change
		}
	}
	if savePreferences(w, next) {
		undo = nil
	}
}

func validPlanName(name string) bool {
	return name != "" && name == strings.TrimSpace(name) &&
		utf8.RuneCountInString(name) <= 40 && strings.IndexFunc(name, unicode.IsControl) == -1
}

func (s *State) loadPlans(legacy *Plan) error {
	if s.Plans == nil {
		if legacy == nil || !legacy.valid() {
			return fmt.Errorf("missing or invalid plan")
		}
		p := *legacy
		s.Plans = []Plan{}
		// An untouched installation stored an empty window or the former
		// peak-hours preset even if the user had never created a schedule.
		untouched := !p.Enabled && !p.Configured && !p.Unlimited && p.DurationMinutes == 0 &&
			slices.Equal(p.Items, []string{"ping", "tcp", "backtrace"}) && p.Interval == 30 &&
			((p.Start == "" && p.End == "") || (p.Start == "18:00" && p.End == "23:59"))
		if untouched {
			return nil
		}
		if !p.Enabled && p.Start == "" && p.End == "" {
			// Very old states could store only a module selection.
			p.Start, p.End, p.DurationMinutes = "18:00", "00:00", 360
			if p.Interval == 0 {
				p.Interval = 30
			}
		}
		p.ID, p.Name, p.Revision, p.Configured = "legacy", "原定时计划", 1, true
		s.Plans = append(s.Plans, p)
	}
	seen := make(map[string]bool, len(s.Plans))
	for _, p := range s.Plans {
		if p.ID == "" || seen[p.ID] || p.Revision == 0 || !validPlanName(p.Name) || !p.valid() || !p.validWindow() {
			return fmt.Errorf("invalid schedule")
		}
		seen[p.ID] = true
		if p.Enabled && p.continuous() {
			if _, err := time.Parse(time.DateOnly, p.StartDate); err != nil {
				return err
			}
		}
	}
	return nil
}

func decodePlan(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if dec.Decode(dst) != nil || dec.Decode(new(any)) != io.EOF {
		http.Error(w, "invalid_plan", http.StatusBadRequest)
		return false
	}
	return true
}

// Called under mu. A revision applies to one schedule only, so independent
// editors can safely change different plans without replacing the list.
func handlePlan(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Plan
		TimeZone *string
	}
	var change struct {
		ID       string
		Revision uint64
		Enabled  *bool
	}
	path := r.URL.Path
	if path == "/plans/toggle" || path == "/plans/delete" {
		if !decodePlan(w, r, &change) {
			return
		}
		if change.ID == "" || (path == "/plans/toggle") != (change.Enabled != nil) {
			http.Error(w, "invalid_plan", 400)
			return
		}
		input.ID, input.Revision = change.ID, change.Revision
	} else if !decodePlan(w, r, &input) {
		return
	}

	next := state
	next.Plans = slices.Clone(state.Plans)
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
	var previous Plan
	index := -1
	if p.ID != "" {
		index = slices.IndexFunc(next.Plans, func(old Plan) bool { return old.ID == p.ID })
		if index < 0 || p.Revision != next.Plans[index].Revision {
			http.Error(w, "plan_changed", 409)
			return
		}
		previous = next.Plans[index]
		if path == "/plans/delete" {
			next.Plans = slices.Delete(next.Plans, index, index+1)
			commitPlan(w, next, previous)
			return
		}
		if path == "/plans/toggle" {
			p = previous
			p.Enabled = *change.Enabled
		}
	} else if p.Revision != 0 {
		http.Error(w, "invalid_plan", 400)
		return
	}
	p.Name = strings.TrimSpace(p.Name)
	if !validPlanName(p.Name) || !p.valid() || !p.validWindow() {
		http.Error(w, "invalid_plan", 400)
		return
	}
	if input.TimeZone != nil {
		next.Settings.TimeZone = *input.TimeZone
	}
	zone, err := loadZone(next.Settings.TimeZone)
	if err != nil {
		http.Error(w, "invalid_time_zone", 400)
		return
	}
	p.anchor(previous, time.Now().In(zone))
	p.Configured = true
	p.Revision++
	if index < 0 {
		p.ID = rand.Text()
		next.Plans = append(next.Plans, p)
	} else {
		next.Plans[index] = p
	}
	commitPlan(w, next, p)
}

// The caller holds mu. Each tick samples all schedules together and hands
// the executor at most one batch, in first-appearance order.
func collectDue(plans []Plan, at time.Time, zone *time.Location) (items []string, refs []PlanRef, changed bool) {
	for i := range plans {
		p := &plans[i]
		due, expired := p.timing(at, zone)
		if expired {
			p.Enabled, p.StartDate = false, ""
			p.Revision++
			changed = true
		}
		if !due {
			continue
		}
		refs = append(refs, PlanRef{ID: p.ID, Name: p.Name, Items: slices.Clone(p.Items)})
		for _, key := range p.Items {
			if !slices.Contains(items, key) {
				items = append(items, key)
			}
		}
	}
	return
}

func scheduleTick(at time.Time, zone *time.Location, last *int64) {
	items, refs, changed := collectDue(state.Plans, at, zone)
	if changed {
		undo = nil
		persist()
	}
	minute := at.Unix() / 60
	if len(refs) == 0 || *last == minute {
		return
	}
	// A busy minute is consumed too. Never start a second run if the
	// first one finishes before the next tick or the service restarts.
	*last = minute
	if len(state.Runs) > 0 && state.Runs[0].Start.Unix()/60 == minute {
		return
	}
	if err := launch(items, "定时", refs...); err != nil {
		log.Printf("schedule (%d plans): %v", len(refs), err)
	}
}
