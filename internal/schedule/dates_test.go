package schedule

import (
	"slices"
	"testing"
	"time"
)

func TestDateValidation(t *testing.T) {
	p := Plan{Name: "Ping", Repeat: "once", Start: "20:00", Dates: []string{"2028-02-29"}, Items: []string{"ping"}}
	if !p.ValidSchedule() {
		t.Fatal("leap day")
	}
	for _, change := range []func(*Plan){
		func(p *Plan) { p.Dates = nil },
		func(p *Plan) { p.Dates = []string{"2027-02-29"} },
		func(p *Plan) { p.Repeat = "daily" },
		func(p *Plan) { p.Repeat = "weekly" },
		func(p *Plan) { p.Repeat = "" },
		func(p *Plan) { p.Repeat = "dates" },
		func(p *Plan) { p.Interval, p.End = 5, "21:00" },
		func(p *Plan) { p.End = "21:00" },
		func(p *Plan) { p.DurationMinutes = 30 },
		func(p *Plan) { p.Unlimited = true },
		func(p *Plan) { p.Repeat, p.Dates = "dates", []string{"2028-02-29", "2028-02-29"} },
		func(p *Plan) { p.Repeat, p.Dates = "dates", []string{"2028-02-29", "2028-02-28"} },
		func(p *Plan) {
			p.Repeat, p.Dates = "dates", []string{"2028-02-29", "2028-03-01"}
			p.Interval, p.DurationMinutes, p.End = 30, dayMinutes, p.Start
		},
	} {
		bad := p
		change(&bad)
		if bad.ValidSchedule() {
			t.Errorf("accepted %+v", bad)
		}
	}
}

func TestCalendarTriggersAndExpiry(t *testing.T) {
	zone, _ := LoadZone(DefaultTimeZone)
	first := time.Date(2026, 12, 29, 23, 50, 0, 0, zone)
	p := Plan{ID: "sample", Name: "Sample", Items: []string{"ping"}, Enabled: true, Revision: 2,
		Repeat: "dates", Dates: []string{"2026-12-29", "2026-12-31"}, Start: "23:50", End: "01:00", DurationMinutes: 70, Interval: 20}
	if !p.ValidSchedule() {
		t.Fatal(p)
	}
	plans := []Plan{p}
	var hits []int
	for i := -dayMinutes; i <= 3*dayMinutes; i++ {
		at := first.Add(time.Duration(i) * time.Minute).UTC()
		_, refs, changed := CollectDue(plans, at, zone)
		if changed != (i == 2*dayMinutes+70) {
			t.Fatal("unexpected expiry", i)
		}
		if len(refs) > 0 {
			hits = append(hits, i)
		}
	}
	if !slices.Equal(hits, []int{0, 20, 40, 60, 2880, 2900, 2920, 2940}) || plans[0].Enabled || plans[0].Revision != 3 {
		t.Fatal(hits, plans)
	}
	if !p.DatesAvailable(p, first.Add(48*time.Hour+time.Minute)) || p.DatesAvailable(p, first.Add(52*time.Hour)) ||
		p.DatesAvailable(Plan{}, first.Add(time.Minute)) {
		t.Fatal("retained dates and elapsed windows")
	}
}

func TestSingleRounds(t *testing.T) {
	p := Plan{Name: "Test", Items: []string{"tcp"}, Repeat: "once", Dates: []string{"2026-11-01"}, Start: "01:30", Enabled: true}
	zone, _ := LoadZone("America/New_York")
	first := time.Date(2026, 11, 1, 5, 30, 0, 0, time.UTC)
	series := p
	series.Repeat, series.Dates = "dates", []string{"2026-11-01", "2026-11-03"}
	daily := p
	daily.Repeat, daily.Dates = "daily", nil
	plans := []Plan{p, series, daily}
	items, refs, changed := CollectDue(plans, first, zone)
	if !changed || len(items) != 1 || len(refs) != 3 || plans[0].Enabled || !plans[1].Enabled || !plans[2].Enabled {
		t.Fatal(plans, items, refs)
	}
	if _, refs, _ := CollectDue(plans, first.Add(time.Hour), zone); len(refs) != 0 {
		t.Fatal("duplicated single trigger on DST fold")
	}
	if _, refs, _ := CollectDue(plans, first.Add(25*time.Hour), zone); len(refs) != 1 {
		t.Fatal("unselected date")
	}
	if _, refs, changed := CollectDue(plans, first.Add(49*time.Hour), zone); !changed || len(refs) != 2 || plans[1].Enabled {
		t.Fatal("final selected day")
	}
	if due, expired := p.timing(first.Add(96*time.Hour), zone); due || !expired {
		t.Fatal("missed trigger after downtime")
	}
}

func TestCalendarDST(t *testing.T) {
	zone, _ := LoadZone("America/New_York")
	p := Plan{Repeat: "once", Dates: []string{"2026-03-08"}, Start: "02:30", Enabled: true}
	if p.DatesAvailable(Plan{}, time.Date(2026, 3, 1, 0, 0, 0, 0, zone)) {
		t.Fatal("accepted missing clock time")
	}
	p = Plan{Repeat: "dates", Dates: []string{"2026-10-28", "2026-11-01"}, Start: "01:30", End: "01:40", Interval: 10, Enabled: true}
	plans := []Plan{p}
	first := time.Date(2026, 11, 1, 5, 30, 0, 0, time.UTC)
	for m := range 71 {
		_, refs, changed := CollectDue(plans, first.Add(time.Duration(m)*time.Minute), zone)
		if (len(refs) == 1) != (m == 0 || m == 60) || changed != (m == 70) {
			t.Fatal("unexpected DST fold at", m, refs, changed)
		}
	}
}
