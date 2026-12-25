package server

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"goecs-web/internal/schedule"
)

type planResult struct {
	schedule.Plan
	Undo string
}

func TestCalendarPlanAPI(t *testing.T) {
	s := historyFixture(t)
	p := schedule.Plan{Name: "Dates", Repeat: "dates", Start: "08:00", Items: []string{"ping"}, Enabled: true}
	first := time.Now().UTC().AddDate(0, 0, 3)
	for i := range 366 {
		p.Dates = append(p.Dates, first.AddDate(0, 0, i).Format(time.DateOnly))
	}
	saved := s.planPost(t, "/plans", p, 200)
	if !slices.Equal(saved.Dates, p.Dates) || saved.StartDate != "" {
		t.Fatal("dates not preserved")
	}
	s.assertHistorySaved(t)
	legacy := saved.Plan
	legacy.Repeat, legacy.Dates, legacy.Interval, legacy.End = "", nil, 30, "09:00"
	s.planPost(t, "/plans", legacy, 409)
	toggle := map[string]any{"ID": saved.ID, "Revision": saved.Revision, "Enabled": false}
	off := s.planPost(t, "/plans/toggle", toggle, 200)
	s.planPost(t, "/plans/undo", map[string]string{"Undo": off.Undo}, 200)
	if !s.state.Plans[1].Enabled || !slices.Equal(s.state.Plans[1].Dates, p.Dates) {
		t.Fatal("undo lost dates")
	}
	p.Repeat, p.Dates = "once", []string{"2001-01-01"}
	s.planPost(t, "/plans", p, 400)
	p.Dates = []string{saved.Dates[0]}
	s.planPost(t, "/plans", p, 200)
	s.assertHistorySaved(t)
}

func (s *server) planPost(t *testing.T, path string, payload any, want int) planResult {
	t.Helper()
	b, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", path, strings.NewReader(string(b)))
	r.Header.Set("X-Goecs", "1")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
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
	s := historyFixture(t)
	first := s.state.Plans[0]
	p := schedule.Plan{Name: "  跨夜路由  ", Items: []string{"backtrace", "nt3"}, Start: "22:00", End: "02:00", DurationMinutes: 240, Interval: 60, Enabled: true}
	added := s.planPost(t, "/plans", p, 200)
	if added.ID == "" || added.Revision != 1 || added.Name != "跨夜路由" || added.Undo == "" || len(s.state.Plans) != 2 {
		t.Fatal(added)
	}
	s.planPost(t, "/plan", p, 409)
	s.planPost(t, "/plans/toggle", map[string]any{"ID": added.ID, "Revision": 1}, 400)
	toggle := map[string]any{"ID": added.ID, "Revision": 1, "Enabled": false}
	off := s.planPost(t, "/plans/toggle", toggle, 200)
	if off.Enabled || off.Revision != 2 || !reflect.DeepEqual(s.state.Plans[0], first) {
		t.Fatal(s.state.Plans)
	}
	s.planPost(t, "/plans/toggle", toggle, 409)
	s.planPost(t, "/plans", added.Plan, 409)
	s.planPost(t, "/plans/undo", map[string]string{"Undo": added.Undo}, 409)
	off.Name = "诊断"
	changed := s.planPost(t, "/plans", off.Plan, 200)
	if changed.ID != off.ID || changed.Name != "诊断" {
		t.Fatal(changed)
	}
	req := map[string]any{"ID": changed.ID, "Revision": changed.Revision}
	deleted := s.planPost(t, "/plans/delete", req, 200)
	if len(s.state.Plans) != 1 || len(s.state.Runs) != 3 {
		t.Fatal(s.state)
	}
	s.assertHistorySaved(t)
	s.planPost(t, "/plans", changed.Plan, 409)
	s.planPost(t, "/plans/undo", map[string]string{"Undo": deleted.Undo}, 200)
	if len(s.state.Plans) != 2 || s.state.Plans[1].ID != added.ID || s.state.Plans[1].Enabled {
		t.Fatal(s.state.Plans)
	}
	s.planPost(t, "/plans/delete", req, 409)
	s.assertHistorySaved(t)
}

func TestPlanSaveFailureAndValidation(t *testing.T) {
	s := historyFixture(t)
	before := s.state.Plans[0]
	for _, name := range []string{"", "  ", strings.Repeat("计", 41), "abc\nDEF"} {
		p := before
		p.Name = name
		s.planPost(t, "/plans", p, 400)
	}
	bad := before
	bad.Enabled = false
	bad.Interval = 0
	s.planPost(t, "/plans", bad, 400)
	bad = before
	bad.Items = []string{"ping", "ping"}
	s.planPost(t, "/plans", bad, 400)
	if err := os.Mkdir("state.tmp", 0700); err != nil {
		t.Fatal(err)
	}
	p := before
	p.Name = "Updated"
	s.planPost(t, "/plans", struct {
		schedule.Plan
		TimeZone string
	}{p, "UTC"}, 500)
	s.planPost(t, "/plans/delete", map[string]any{"ID": before.ID, "Revision": before.Revision}, 500)
	if !reflect.DeepEqual(before, s.state.Plans[0]) || s.state.Settings.TimeZone != schedule.DefaultTimeZone {
		t.Fatal(s.state)
	}
	s.assertHistorySaved(t)
}

func TestPlanNameMode(t *testing.T) {
	s := historyFixture(t)
	p := s.state.Plans[0]
	if p.AutoName {
		t.Fatal("existing names should remain manual")
	}
	p.Name, p.AutoName = "18:00–23:59 · 三网 Ping", true
	saved := s.planPost(t, "/plans", p, 200)
	if !saved.AutoName || saved.Name != p.Name {
		t.Fatal(saved)
	}
	s.assertHistorySaved(t)
	off := s.planPost(t, "/plans/toggle", map[string]any{"ID": saved.ID, "Revision": saved.Revision, "Enabled": false}, 200)
	if !off.AutoName || off.Name != p.Name {
		t.Fatal(off)
	}
	off.Name, off.AutoName = "夜间采样", false
	custom := s.planPost(t, "/plans", off.Plan, 200)
	if custom.AutoName || custom.Name != "夜间采样" {
		t.Fatal(custom)
	}
	s.assertHistorySaved(t)
	s.planPost(t, "/plans/undo", map[string]string{"Undo": custom.Undo}, 200)
	if !s.state.Plans[0].AutoName || s.state.Plans[0].Name != p.Name {
		t.Fatal(s.state.Plans[0])
	}
	s.assertHistorySaved(t)
}

func TestPlanAnchorsAreIndependent(t *testing.T) {
	s := historyFixture(t)
	a := s.planPost(t, "/plans", schedule.Plan{Name: "A", Start: "20:00", Interval: 45, Unlimited: true, Enabled: true, Items: []string{"ping"}}, 200)
	b := s.planPost(t, "/plans", schedule.Plan{Name: "B", Start: "20:00", Interval: 60, Unlimited: true, Enabled: true, Items: []string{"tcp"}}, 200)
	s.state.Plans[1].StartDate = "2025-01-01"
	a.Name = "Renamed"
	a.StartDate = "1990-01-01" // a client cannot set the server's clock anchor
	after := s.planPost(t, "/plans", a.Plan, 200)
	if after.StartDate != "2025-01-01" || !reflect.DeepEqual(b.Plan, s.state.Plans[2]) {
		t.Fatal(after, s.state.Plans)
	}
	disabled := s.planPost(t, "/plans/toggle", map[string]any{"ID": a.ID, "Revision": after.Revision, "Enabled": false}, 200)
	if disabled.StartDate != "" {
		t.Fatal(disabled)
	}
	resumed := s.planPost(t, "/plans/toggle", map[string]any{"ID": a.ID, "Revision": disabled.Revision, "Enabled": true}, 200)
	if resumed.StartDate == "" || resumed.StartDate == "2025-01-01" || !reflect.DeepEqual(b.Plan, s.state.Plans[2]) {
		t.Fatal(resumed, s.state.Plans)
	}
	for _, p := range slices.Clone(s.state.Plans) {
		s.planPost(t, "/plans/delete", map[string]any{"ID": p.ID, "Revision": p.Revision}, 200)
	}
	if s.state.Plans == nil || len(s.state.Plans) != 0 {
		t.Fatal(s.state.Plans)
	}
	s.assertHistorySaved(t)
}

func TestOvernightPlanAPI(t *testing.T) {
	s := historyFixture(t)
	post := func(end string, code int) {
		body := `{"Items":["ping"],"Start":"23:50","End":"` + end + `","Interval":20,"Enabled":true,"TimeZone":"Asia/Shanghai"}`
		r := httptest.NewRequest("POST", "/plan", strings.NewReader(body))
		r.Header.Set("X-Goecs", "1")
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != code {
			t.Fatalf("end %s: %d %s", end, w.Code, w.Body)
		}
	}
	post("01:10", 200)
	post("23:50", 400)
	post("24:00", 400)
	if s.state.Plans[0].End != "01:10" {
		t.Fatal(s.state.Plans[0])
	}
	s.assertHistorySaved(t)
}

func TestLongPlanPersistence(t *testing.T) {
	s := historyFixture(t)
	post := func(body string, want int) {
		r := httptest.NewRequest("POST", "/plan", strings.NewReader(body))
		r.Header.Set("X-Goecs", "1")
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatal(w.Code, w.Body)
		}
	}
	const body = `{"Items":["ping"],"Start":"20:00","End":"02:30","Interval":15,"Enabled":true,"DurationMinutes":3270}`
	post(body, 200)
	if s.state.Plans[0].DurationMinutes != 3270 || s.state.Plans[0].StartDate == "" {
		t.Fatal(s.state.Plans[0])
	}
	s.assertHistorySaved(t)
	s.state.Plans[0].StartDate = "2025-01-01"
	post(body, 200)
	if s.state.Plans[0].StartDate != "2025-01-01" {
		t.Fatal("restarted an existing window")
	}
	post(`{"Items":["ping"],"Start":"20:00","End":"20:00","Interval":15,"Enabled":true,"DurationMinutes":-1}`, 400)
	post(`{"Items":["ping"],"Start":"20:00","Interval":15,"Enabled":true,"Unlimited":true}`, 200)
	if !s.state.Plans[0].Unlimited || !s.state.Plans[0].Enabled || s.state.Plans[0].End != "" {
		t.Fatal(s.state.Plans[0])
	}
	s.assertHistorySaved(t)
}

func TestDisabledWindowPersistsAfterSave(t *testing.T) {
	s := historyFixture(t)
	body := `{"Items":["ping","tcp","backtrace"],"Start":"18:00","End":"23:59","Interval":30,"Enabled":false}`
	r := httptest.NewRequest("POST", "/plan", strings.NewReader(body))
	r.Header.Set("X-Goecs", "1")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != 200 || !s.state.Plans[0].Configured || s.state.Plans[0].Enabled || s.state.Plans[0].Start != "18:00" || s.state.Plans[0].End != "23:59" {
		t.Fatal(w.Code, s.state.Plans[0])
	}
	s.assertHistorySaved(t)
}

func TestPlanUpdatesSharedZone(t *testing.T) {
	s := historyFixture(t)
	post := func(name string, want int) {
		r := httptest.NewRequest("POST", "/plan", strings.NewReader(`{"Items":["cpu"],"Start":"17:00","End":"21:00","Interval":15,"Enabled":true,"TimeZone":"`+name+`"}`))
		r.Header.Set("X-Goecs", "1")
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatal(w.Code, w.Body)
		}
	}
	post("../UTC", 400)
	if s.state.Plans[0].Start != "18:00" {
		t.Fatal("invalid request changed plan")
	}
	post("America/New_York", 200)
	if s.state.Settings.TimeZone != "America/New_York" || s.state.Plans[0].Start != "17:00" || s.state.Settings.Language != "en" || s.state.Runs[0].Settings.TimeZone != schedule.DefaultTimeZone {
		t.Fatal(s.state)
	}
	s.assertHistorySaved(t)
	if err := os.Mkdir("state.tmp", 0700); err != nil {
		t.Fatal(err)
	}
	post("UTC", 500)
	s.assertHistorySaved(t)
}
