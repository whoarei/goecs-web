package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestScheduleMigration(t *testing.T) {
	for _, tc := range []struct {
		body string
		want int
	}{
		{`{"Plans":[]}`, 0},
		{`{"Plan":{"Items":["ping","tcp","backtrace"],"Interval":30}}`, 0},
		{`{"Plan":{"Items":["ping","tcp","backtrace"],"Interval":30,"Start":"18:00","End":"23:59"}}`, 0},
		{`{"Plan":{"Items":["ping","tcp","backtrace"],"Interval":30,"Start":"18:00","End":"23:59","Configured":true}}`, 1},
		{`{"Plan":{"Items":["tcp"],"Start":"17:21","End":"09:21","DurationMinutes":3840,"Interval":30,"Configured":true}}`, 1},
		{`{"Plan":{"Items":["ping"],"Interval":30,"Start":"18:00","Unlimited":true,"Enabled":true,"StartDate":"2026-12-24"}}`, 1},
		{`{"Plans":[],"Plan":{"Items":["ping"]}}`, 0},
	} {
		s, err := loadState([]byte(tc.body))
		if err != nil || s.Plans == nil || len(s.Plans) != tc.want {
			t.Fatalf("migrate %s: %v %+v", tc.body, err, s)
		}
		b, _ := json.Marshal(s)
		again, err := loadState(b)
		if err != nil || !reflect.DeepEqual(s, again) || strings.Contains(string(b), `"Plan":`) {
			t.Fatalf("round trip: %v %s", err, b)
		}
		if tc.want == 1 {
			var old struct{ Plan Plan }
			json.Unmarshal([]byte(tc.body), &old)
			old.Plan.ID, old.Plan.Name, old.Plan.Revision, old.Plan.Configured = "legacy", "原定时计划", 1, true
			if !reflect.DeepEqual(old.Plan, s.Plans[0]) {
				t.Fatal(s.Plans)
			}
		}
	}
	for _, bad := range []string{
		`{}`, `{"Plans":[{}]}`,
		`{"Plan":{"Items":["ping"],"Enabled":true,"Start":"13:00","Unlimited":true,"Interval":30}}`,
		`{"Plans":[{"ID":"a","Name":"P","Revision":1,"Items":["ping"],"Start":"10:00","End":"11:00","Interval":30},{"ID":"a","Name":"Q","Revision":1,"Items":["tcp"],"Start":"10:00","End":"11:00","Interval":30}]}`,
	} {
		if _, err := loadState([]byte(bad)); err == nil {
			t.Fatalf("accepted invalid state: %s", bad)
		}
	}
}

type planResult struct {
	Plan
	Undo string
}

func planPost(t *testing.T, path string, payload any, want int) planResult {
	t.Helper()
	b, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", path, strings.NewReader(string(b)))
	r.Header.Set("X-Goecs", "1")
	w := httptest.NewRecorder()
	handler(w, r)
	if w.Code != want {
		t.Fatalf("%s %d: %s", path, w.Code, w.Body)
	}
	var result planResult
	if want == 200 && w.Body.Len() != 0 {
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
	}
	return result
}

func TestScheduleChanges(t *testing.T) {
	cleanupFixture(t)
	first := state.Plans[0]
	p := Plan{Name: "  跨夜路由  ", Items: []string{"backtrace", "nt3"}, Start: "22:00", End: "02:00", DurationMinutes: 240, Interval: 60, Enabled: true}
	added := planPost(t, "/plans", p, 200)
	if added.ID == "" || added.Revision != 1 || added.Name != "跨夜路由" || added.Undo == "" || len(state.Plans) != 2 {
		t.Fatal(added)
	}
	planPost(t, "/plan", p, 409)
	planPost(t, "/plans/toggle", map[string]any{"ID": added.ID, "Revision": 1}, 400)
	toggle := map[string]any{"ID": added.ID, "Revision": 1, "Enabled": false}
	off := planPost(t, "/plans/toggle", toggle, 200)
	if off.Enabled || off.Revision != 2 || !reflect.DeepEqual(state.Plans[0], first) {
		t.Fatal(state.Plans)
	}
	planPost(t, "/plans/toggle", toggle, 409)
	planPost(t, "/plans", added.Plan, 409)
	planPost(t, "/plans/undo", map[string]string{"Undo": added.Undo}, 409)
	off.Name = "诊断"
	changed := planPost(t, "/plans", off.Plan, 200)
	if changed.ID != off.ID || changed.Name != "诊断" {
		t.Fatal(changed)
	}
	req := map[string]any{"ID": changed.ID, "Revision": changed.Revision}
	deleted := planPost(t, "/plans/delete", req, 200)
	if len(state.Plans) != 1 || len(state.Runs) != 3 {
		t.Fatal(state)
	}
	assertHistorySaved(t)
	planPost(t, "/plans", changed.Plan, 409)
	planPost(t, "/plans/undo", map[string]string{"Undo": deleted.Undo}, 200)
	if len(state.Plans) != 2 || state.Plans[1].ID != added.ID || state.Plans[1].Enabled {
		t.Fatal(state.Plans)
	}
	planPost(t, "/plans/delete", req, 409)
	assertHistorySaved(t)
}

func TestPlanSaveFailureAndValidation(t *testing.T) {
	cleanupFixture(t)
	before := state.Plans[0]
	for _, name := range []string{"", "  ", strings.Repeat("计", 41), "abc\nDEF"} {
		p := before
		p.Name = name
		planPost(t, "/plans", p, 400)
	}
	bad := before
	bad.Enabled = false
	bad.Interval = 0
	planPost(t, "/plans", bad, 400)
	bad = before
	bad.Items = []string{"ping", "ping"}
	planPost(t, "/plans", bad, 400)
	if err := os.Mkdir("state.tmp", 0700); err != nil {
		t.Fatal(err)
	}
	p := before
	p.Name = "Updated"
	planPost(t, "/plans", struct {
		Plan
		TimeZone string
	}{p, "UTC"}, 500)
	planPost(t, "/plans/delete", map[string]any{"ID": before.ID, "Revision": before.Revision}, 500)
	if !reflect.DeepEqual(before, state.Plans[0]) || state.Settings.TimeZone != defaultTimeZone {
		t.Fatal(state)
	}
	assertHistorySaved(t)
}

func TestPlanNameMode(t *testing.T) {
	cleanupFixture(t)
	p := state.Plans[0]
	if p.AutoName {
		t.Fatal("existing names should remain manual")
	}
	p.Name, p.AutoName = "18:00–23:59 · 三网 Ping", true
	saved := planPost(t, "/plans", p, 200)
	if !saved.AutoName || saved.Name != p.Name {
		t.Fatal(saved)
	}
	assertHistorySaved(t)
	off := planPost(t, "/plans/toggle", map[string]any{"ID": saved.ID, "Revision": saved.Revision, "Enabled": false}, 200)
	if !off.AutoName || off.Name != p.Name {
		t.Fatal(off)
	}
	off.Name, off.AutoName = "夜间采样", false
	custom := planPost(t, "/plans", off.Plan, 200)
	if custom.AutoName || custom.Name != "夜间采样" {
		t.Fatal(custom)
	}
	assertHistorySaved(t)
	planPost(t, "/plans/undo", map[string]string{"Undo": custom.Undo}, 200)
	if !state.Plans[0].AutoName || state.Plans[0].Name != p.Name {
		t.Fatal(state.Plans[0])
	}
	assertHistorySaved(t)
}

func TestPlanAnchorsAreIndependent(t *testing.T) {
	cleanupFixture(t)
	a := planPost(t, "/plans", Plan{Name: "A", Start: "20:00", Interval: 45, Unlimited: true, Enabled: true, Items: []string{"ping"}}, 200)
	b := planPost(t, "/plans", Plan{Name: "B", Start: "20:00", Interval: 60, Unlimited: true, Enabled: true, Items: []string{"tcp"}}, 200)
	state.Plans[1].StartDate = "2025-01-01"
	a.Name = "Renamed"
	a.StartDate = "1990-01-01" // a client cannot set the server's clock anchor
	after := planPost(t, "/plans", a.Plan, 200)
	if after.StartDate != "2025-01-01" || !reflect.DeepEqual(b.Plan, state.Plans[2]) {
		t.Fatal(after, state.Plans)
	}
	disabled := planPost(t, "/plans/toggle", map[string]any{"ID": a.ID, "Revision": after.Revision, "Enabled": false}, 200)
	if disabled.StartDate != "" {
		t.Fatal(disabled)
	}
	resumed := planPost(t, "/plans/toggle", map[string]any{"ID": a.ID, "Revision": disabled.Revision, "Enabled": true}, 200)
	if resumed.StartDate == "" || resumed.StartDate == "2025-01-01" || !reflect.DeepEqual(b.Plan, state.Plans[2]) {
		t.Fatal(resumed, state.Plans)
	}
	for _, p := range slices.Clone(state.Plans) {
		planPost(t, "/plans/delete", map[string]any{"ID": p.ID, "Revision": p.Revision}, 200)
	}
	if state.Plans == nil || len(state.Plans) != 0 {
		t.Fatal(state.Plans)
	}
	assertHistorySaved(t)
}

func TestMergedSchedulesAndExpiry(t *testing.T) {
	plans := []Plan{
		{ID: "peak", Name: "晚高峰", Items: []string{"ping", "tcp", "backtrace"}, Start: "18:00", End: "00:00", Interval: 30, Enabled: true},
		{ID: "night", Name: "跨夜路由", Items: []string{"backtrace", "nt3"}, Start: "22:00", End: "02:00", Interval: 60, Enabled: true},
		{ID: "off", Items: []string{"cpu"}, Start: "22:00", End: "23:00", Interval: 30},
		{ID: "over", Start: "22:00", End: "22:00", StartDate: "2026-12-23", DurationMinutes: dayMinutes, Interval: 30, Enabled: true, Revision: 7},
	}
	at := time.Date(2026, 12, 24, 22, 0, 0, 0, time.UTC)
	items, refs, changed := collectDue(plans, at, time.UTC)
	if !changed || plans[3].Enabled || plans[3].StartDate != "" || plans[3].Revision != 8 || !slices.Equal(items, []string{"ping", "tcp", "backtrace", "nt3"}) || len(refs) != 2 {
		t.Fatal(plans, items, refs)
	}
	plans[0].Name = "Changed"
	plans[0].Items[0] = "basic"
	if refs[0].Name != "晚高峰" || refs[0].Items[0] != "ping" || refs[1].ID != "night" {
		t.Fatal(refs)
	}
	_, refs, changed = collectDue(plans, at.Add(30*time.Minute), time.UTC)
	if changed || len(refs) != 1 || refs[0].ID != "peak" {
		t.Fatal(refs)
	}
	_, refs, _ = collectDue(plans, at.Add(2*time.Hour), time.UTC)
	if len(refs) != 1 || refs[0].ID != "night" {
		t.Fatal(refs)
	}
}

func TestScheduleTickOnceEvenWhenBusy(t *testing.T) {
	cleanupFixture(t)
	state.Runs = nil
	state.Plans = append(state.Plans, Plan{ID: "second", Name: "Overlap", Revision: 1, Items: []string{"ping", "tcp"}, Start: "18:00", End: "22:00", Interval: 30, Enabled: true})
	beforeRoot, beforeEngine, beforeStop := root, engine, stop
	t.Cleanup(func() { workers.Wait(); root, engine, stop = beforeRoot, beforeEngine, beforeStop })
	root = context.Background()
	engine = "/bin/false" // never run a benchmark in tests
	at := time.Date(2026, 12, 24, 18, 0, 0, 0, time.UTC)
	state.Settings.TimeZone = "UTC"
	var last int64
	stop = func() {}
	scheduleTick(at, time.UTC, &last)
	stop = nil
	scheduleTick(at.Add(5*time.Second), time.UTC, &last)
	if len(state.Runs) != 0 {
		t.Fatal("caught up after a busy tick")
	}
	at = at.Add(30 * time.Minute)
	state.Runs = []*Run{{ID: "1", Start: at, Source: "手动", Status: "ok", Settings: state.Settings}}
	scheduleTick(at, time.UTC, &last)
	if len(state.Runs) != 1 {
		t.Fatal("manual run was duplicated")
	}
	at = at.Add(30 * time.Minute)
	scheduleTick(at, time.UTC, &last)
	workers.Wait()
	scheduleTick(at.Add(10*time.Second), time.UTC, &last)
	workers.Wait()
	if len(state.Runs) != 2 || len(state.Runs[0].Triggers) != 2 || len(state.Runs[0].Steps) != 2 {
		t.Fatal(state.Runs)
	}
	b, err := os.ReadFile("state.json")
	if err != nil {
		t.Fatal(err)
	}
	got, err := loadState(b)
	if err != nil || len(got.Runs) != 2 || !got.Runs[0].Start.Equal(state.Runs[0].Start) ||
		!reflect.DeepEqual(got.Runs[0].Triggers, state.Runs[0].Triggers) {
		t.Fatal("merged run not persisted", err)
	}
}
