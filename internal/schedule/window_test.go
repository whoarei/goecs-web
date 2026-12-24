package schedule

import (
	"slices"
	"testing"
	"time"
)

func (p Plan) due(t time.Time, zone *time.Location) bool {
	due, _ := p.timing(t, zone)
	return due
}

func TestPlan(t *testing.T) {
	p := Plan{Items: []string{"ping", "tcp"}, Start: "18:00", End: "23:59", Interval: 30, Enabled: true}
	zone, err := LoadZone(DefaultTimeZone)
	if err != nil {
		t.Fatal(err)
	}
	if !p.Valid() {
		t.Fatal(p)
	}
	for _, c := range []struct {
		when string
		ok   bool
	}{{"09:30", false}, {"10:00", true}, {"10:05", false}, {"15:30", true}, {"15:59", false}} {
		d, _ := time.Parse("2006-01-02 15:04", "2026-12-20 "+c.when)
		if p.due(d, zone) != c.ok {
			t.Fatal(c.when)
		}
	}
	p.Interval = 0
	if p.Valid() {
		t.Fatal("zero interval")
	}
}

func TestOvernightPlan(t *testing.T) {
	zone, err := LoadZone(DefaultTimeZone)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		start, end string
		interval   int
		want       []string
	}{
		{"23:50", "01:10", 20, []string{"23:50", "00:10", "00:30", "00:50"}},
		{"23:30", "01:00", 30, []string{"23:30", "00:00", "00:30"}},
		{"23:00", "00:00", 30, []string{"23:00", "23:30"}},
		{"22:55", "00:01", 90, []string{"22:55"}},
		{"18:00", "02:00", 30, []string{"18:00", "18:30", "19:00", "19:30", "20:00", "20:30", "21:00", "21:30", "22:00", "22:30", "23:00", "23:30", "00:00", "00:30", "01:00", "01:30"}},
	} {
		p := Plan{Items: []string{"ping"}, Start: tc.start, End: tc.end, Interval: tc.interval, Enabled: true}
		if !p.Valid() {
			t.Fatal(p)
		}
		// Cover the full day across both midnight and a year boundary.
		noon := time.Date(2026, 12, 31, 12, 0, 0, 0, zone).UTC()
		var got []string
		for i := 0; i < 1440; i++ {
			at := noon.Add(time.Duration(i) * time.Minute)
			if p.due(at, zone) {
				got = append(got, at.In(zone).Format("15:04"))
			}
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%+v got %v, want %v", p, got, tc.want)
		}
	}
}

func TestContinuousSchedule(t *testing.T) {
	zone, err := LoadZone("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	first := time.Date(2026, 12, 31, 23, 50, 0, 0, zone)
	p := Plan{Items: []string{"ping"}, Start: "23:50", End: "23:50", DurationMinutes: 48 * 60, Interval: 17, Enabled: true}
	p.Anchor(Plan{}, first)
	if !p.Valid() || p.StartDate != "2026-12-31" {
		t.Fatal(p)
	}
	for m := -1; m <= 3*dayMinutes; m++ {
		at := first.Add(time.Duration(m) * time.Minute).UTC()
		due, expired := p.timing(at, zone)
		if due != (m >= 0 && m < 2*dayMinutes && m%17 == 0) || expired != (m >= 2*dayMinutes) {
			t.Fatalf("minute %d due=%v expired=%v", m, due, expired)
		}
	}
	// The same end clock can represent a full day, several days or no end.
	p.DurationMinutes = dayMinutes
	if due, expired := p.timing(first.Add(24*time.Hour), zone); due || !expired {
		t.Fatal("24h end must be exclusive")
	}
	p.DurationMinutes = dayMinutes + 1
	if p.Valid() {
		t.Fatal("accepted inconsistent end")
	}
	p.End = "23:51"
	if !p.Valid() {
		t.Fatal("24 hours and 1 minute")
	}
	p.Unlimited = true
	p.End = ""
	p.DurationMinutes = 0
	if !p.Valid() {
		t.Fatal("unlimited schedule")
	}
	if due, expired := p.timing(first.Add(17*365*24*time.Hour), zone); !due || expired {
		t.Fatal("stopped unlimited schedule")
	}
	p.Anchor(Plan{}, first.Add(time.Minute))
	if p.StartDate != "2027-01-01" || p.due(first, zone) {
		t.Fatal("missed start must roll forward", p)
	}
}

func TestZoneScheduling(t *testing.T) {
	for _, c := range []struct {
		zone, utc, start, end string
		due                   bool
	}{
		{"Asia/Shanghai", "2026-01-01T16:15Z", "00:15", "01:00", true},
		{"UTC", "2026-01-01T16:15Z", "00:15", "01:00", false},
		{"Asia/Kathmandu", "2026-01-01T18:15Z", "00:00", "01:00", true},
		{"America/New_York", "2026-01-01T23:00Z", "18:00", "18:30", true},
		{"America/New_York", "2026-07-01T23:00Z", "18:00", "18:30", false},
		{"America/New_York", "2026-07-01T22:00Z", "18:00", "18:30", true},
		// Spring skips 02:00, autumn has two distinct 01:30 instants.
		{"America/New_York", "2026-03-08T07:00Z", "02:00", "03:00", false},
		{"America/New_York", "2026-11-01T05:30Z", "01:30", "02:00", true},
		{"America/New_York", "2026-11-01T06:30Z", "01:30", "02:00", true},
		{"America/New_York", "2026-11-01T06:30Z", "23:30", "02:00", true},
		{"America/New_York", "2026-03-08T07:00Z", "23:30", "03:00", false},
	} {
		zone, err := LoadZone(c.zone)
		if err != nil {
			t.Fatal(err)
		}
		now, err := time.Parse("2006-01-02T15:04Z", c.utc)
		if err != nil {
			t.Fatal(err)
		}
		p := Plan{Start: c.start, End: c.end, Interval: 30, Enabled: true}
		if p.due(now, zone) != c.due {
			t.Errorf("unexpected result: %+v", c)
		}
	}
}
