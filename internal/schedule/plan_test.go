package schedule

import (
	"slices"
	"testing"
	"time"
)

func TestMergedSchedulesAndExpiry(t *testing.T) {
	plans := []Plan{
		{ID: "peak", Name: "晚高峰", Items: []string{"ping", "tcp", "backtrace"}, Start: "18:00", End: "00:00", Interval: 30, Enabled: true},
		{ID: "night", Name: "跨夜路由", Items: []string{"backtrace", "nt3"}, Start: "22:00", End: "02:00", Interval: 60, Enabled: true},
		{ID: "off", Items: []string{"cpu"}, Start: "22:00", End: "23:00", Interval: 30},
		{ID: "over", Start: "22:00", End: "22:00", StartDate: "2026-12-23", DurationMinutes: dayMinutes, Interval: 30, Enabled: true, Revision: 7},
	}
	at := time.Date(2026, 12, 24, 22, 0, 0, 0, time.UTC)
	items, refs, changed := CollectDue(plans, at, time.UTC)
	var keys []string
	for _, item := range items {
		keys = append(keys, item.Key)
	}
	if !changed || plans[3].Enabled || plans[3].StartDate != "" || plans[3].Revision != 8 || !slices.Equal(keys, []string{"ping", "tcp", "backtrace", "nt3"}) || len(refs) != 2 {
		t.Fatal(plans, items, refs)
	}
	plans[0].Name = "Changed"
	plans[0].Items[0] = "basic"
	if refs[0].Name != "晚高峰" || refs[0].Items[0] != "ping" || refs[1].ID != "night" {
		t.Fatal(refs)
	}
	_, refs, changed = CollectDue(plans, at.Add(30*time.Minute), time.UTC)
	if changed || len(refs) != 1 || refs[0].ID != "peak" {
		t.Fatal(refs)
	}
	_, refs, _ = CollectDue(plans, at.Add(2*time.Hour), time.UTC)
	if len(refs) != 1 || refs[0].ID != "night" {
		t.Fatal(refs)
	}
}
