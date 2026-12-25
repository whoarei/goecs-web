package server

import (
	"os"
	"reflect"
	"testing"
	"time"

	"goecs-web/internal/schedule"
)

func TestScheduleTickOnceEvenWhenBusy(t *testing.T) {
	s := historyFixture(t)
	s.state.Runs = nil
	s.state.Plans = append(s.state.Plans, schedule.Plan{ID: "second", Name: "Overlap", Revision: 1, Items: []string{"ping", "tcp"}, Start: "18:00", End: "22:00", Interval: 30, Enabled: true})
	if err := s.state.loadPlans(nil); err != nil {
		t.Fatal(err)
	}

	at := time.Date(2026, 12, 24, 18, 0, 0, 0, time.UTC)
	s.state.Settings.TimeZone = "UTC"
	var last int64
	s.stop = func() {}
	s.scheduleTick(at, time.UTC, &last)
	s.stop = nil
	s.scheduleTick(at.Add(5*time.Second), time.UTC, &last)
	if len(s.state.Runs) != 0 {
		t.Fatal("caught up after a busy tick")
	}
	at = at.Add(30 * time.Minute)
	s.state.Runs = []*Run{{ID: "1", Start: at, Source: "手动", Status: "ok", Settings: s.state.Settings}}
	s.scheduleTick(at, time.UTC, &last)
	if len(s.state.Runs) != 1 {
		t.Fatal("manual run was duplicated")
	}
	at = at.Add(30 * time.Minute)
	s.scheduleTick(at, time.UTC, &last)
	s.workers.Wait()
	s.scheduleTick(at.Add(10*time.Second), time.UTC, &last)
	s.workers.Wait()
	if len(s.state.Runs) != 2 || len(s.state.Runs[0].Triggers) != 2 || len(s.state.Runs[0].Steps) != 2 {
		t.Fatal(s.state.Runs)
	}
	b, err := os.ReadFile("state.json")
	if err != nil {
		t.Fatal(err)
	}
	got, err := loadState(b)
	if err != nil || len(got.Runs) != 2 || !got.Runs[0].Start.Equal(s.state.Runs[0].Start) ||
		!reflect.DeepEqual(got.Runs[0].Triggers, s.state.Runs[0].Triggers) {
		t.Fatal("merged run not persisted", err)
	}
}

func TestFinalTriggerSurvivesRestart(t *testing.T) {
	for _, busy := range []bool{false, true} {
		s := historyFixture(t)
		s.state.Runs = nil
		s.state.Plans = []schedule.Plan{{
			ID: "one", Name: "One", Revision: 1, Repeat: "once", Dates: []string{"2027-01-01"},
			Start: "08:30", Enabled: true, Items: []string{"ping"},
		}}
		s.state.Settings.TimeZone = "UTC"
		wantRuns := 1
		if busy {
			s.stop = func() {}
			wantRuns = 0
		}
		at := time.Date(2027, 1, 1, 8, 30, 0, 0, time.UTC)
		var last int64
		s.scheduleTick(at, time.UTC, &last)
		s.workers.Wait()
		restarted := &server{ctx: s.ctx}
		if err := restarted.restore(); err != nil {
			t.Fatal(err)
		}
		last = 0
		restarted.scheduleTick(at.Add(5*time.Second), time.UTC, &last)
		restarted.workers.Wait()
		p := restarted.state.Plans[0]
		if p.Enabled || p.Revision != 2 || len(restarted.state.Runs) != wantRuns {
			t.Fatal("final trigger not consumed", busy, p, restarted.state.Runs)
		}
	}
}
