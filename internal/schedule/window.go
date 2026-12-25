package schedule

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // Minimal containers may not have system zoneinfo.
)

const DefaultTimeZone = "Asia/Shanghai"

func LoadZone(name string) (*time.Location, error) {
	// Do not accept "" (implicit UTC), Local (host-dependent), or paths.
	if name != "UTC" && (!strings.Contains(name, "/") || strings.HasPrefix(name, "/") || strings.Contains(name, "..") || len(name) > 100) {
		return nil, fmt.Errorf("invalid time zone")
	}
	return time.LoadLocation(name)
}

var clock = regexp.MustCompile("^([01][0-9]|2[0-3]):[0-5][0-9]$")

const dayMinutes = 24 * 60

func (p Plan) Continuous() bool {
	return p.Unlimited || p.DurationMinutes >= dayMinutes
}

// Only explicitly configured plans can omit the interval.
func (p Plan) single() bool {
	return p.Repeat != "" && p.Interval == 0
}

func (p Plan) validRepeat() bool {
	switch p.Repeat {
	case "": // pre-calendar daily or continuous plan
		return len(p.Dates) == 0
	case "continuous":
		return len(p.Dates) == 0 && p.Continuous()
	case "daily":
		return len(p.Dates) == 0 && !p.Continuous()
	case "once":
		if !p.single() || len(p.Dates) != 1 {
			return false
		}
	case "dates":
		if len(p.Dates) < 2 || p.Continuous() {
			return false
		}
	default:
		return false
	}
	for i, d := range p.Dates {
		if _, err := time.Parse(time.DateOnly, d); err != nil || i > 0 && d <= p.Dates[i-1] {
			return false
		}
	}
	return true
}

func (p Plan) validWindow() bool {
	if !clock.MatchString(p.Start) {
		return false
	}
	if p.single() {
		return !p.Unlimited && p.DurationMinutes == 0 && p.End == ""
	}
	if p.Interval < 5 || p.Interval > 240 || p.DurationMinutes < 0 {
		return false
	}
	if p.Unlimited {
		return p.DurationMinutes == 0 && p.End == ""
	}
	if !clock.MatchString(p.End) {
		return false
	}
	// Older daily plans only stored the two clock times.
	if p.DurationMinutes == 0 {
		return p.Start != p.End
	}
	return (clockMinute(p.Start)+int(p.DurationMinutes%dayMinutes))%dayMinutes == clockMinute(p.End)
}

func clockMinute(value string) int {
	t, _ := time.Parse("15:04", value) // validWindow checks the HH:mm format.
	return t.Hour()*60 + t.Minute()
}

// A long window starts at the next occurrence of Start. Preserve the anchor
// across restarts and edits so that saving a plan does not restart its clock.
func (p *Plan) Anchor(previous Plan, local time.Time) {
	p.StartDate = ""
	if !p.Enabled || !p.Continuous() {
		return
	}
	if previous.Enabled && previous.Continuous() && previous.Start == p.Start && previous.StartDate != "" {
		p.StartDate = previous.StartDate
		return
	}
	if local.Format("15:04") > p.Start {
		local = local.AddDate(0, 0, 1)
	}
	p.StartDate = local.Format(time.DateOnly)
}

// Use civil dates, including on 23- and 25-hour days. After midnight
// the tail of a window still belongs to the previous start date.
func startDay(local time.Time, elapsed int64) string {
	if elapsed < 0 {
		return time.Date(local.Year(), local.Month(), local.Day()-1, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
	}
	return local.Format(time.DateOnly)
}

// Edits may retain earlier dates in an existing sequence. Newly selected
// dates must not start in the past, even when saving a disabled copy.
func (p Plan) DatesAvailable(previous Plan, local time.Time) bool {
	if len(p.Dates) == 0 {
		return true
	}
	const layout = "2006-01-02 15:04"
	now := local.Format(layout)
	for _, day := range p.Dates {
		wall := day + " " + p.Start
		if wall < now {
			if _, kept := slices.BinarySearch(previous.Dates, day); !kept || day+" "+previous.Start >= now {
				return false
			}
		} else if p.single() {
			// ParseInLocation normalizes a nonexistent clock time in a DST gap.
			instant, err := time.ParseInLocation(layout, wall, local.Location())
			if err != nil || instant.Format(layout) != wall {
				return false
			}
		}
	}
	if !p.Enabled {
		return true
	}
	due, expired := p.timing(local, local.Location())
	return due || !expired
}

// During a clock rollback a single measurement belongs to the first
// occurrence only. Interval windows retain their original DST semantics.
func repeatedMinute(local time.Time) bool {
	start, _ := local.ZoneBounds()
	if start.IsZero() {
		return false
	}
	_, before := start.Add(-time.Second).Zone()
	_, after := local.Zone()
	return before > after && local.Sub(start) < time.Duration(before-after)*time.Second
}

// A dated interval window may have more slots after the clocks go back.
// Wait for its final end boundary, not the first appearance of that clock.
func rollbackReopens(local time.Time, minutesPastEnd int64) bool {
	_, next := local.ZoneBounds()
	if next.IsZero() {
		return false
	}
	_, before := local.Zone()
	_, after := next.Zone()
	untilChange := next.Sub(local.Truncate(time.Minute))
	return before > after && untilChange+time.Duration(minutesPastEnd)*time.Minute < time.Duration(before-after)*time.Second
}

// The last single trigger can be both due and expired. CollectDue consumes
// it on this tick, even if the worker is busy or the server then restarts.
func (p Plan) timing(t time.Time, zone *time.Location) (due, expired bool) {
	if !p.Enabled || !p.validWindow() {
		return false, false
	}
	local := t.In(zone)
	start := clockMinute(p.Start)
	elapsed := int64(local.Hour()*60 + local.Minute() - start)
	duration := p.DurationMinutes
	if p.Continuous() {
		first, err := time.Parse(time.DateOnly, p.StartDate)
		if err != nil {
			return false, false
		}
		today := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
		elapsed += (today.Unix() - first.Unix()) / 60
		if !p.Unlimited && elapsed >= duration {
			return false, true
		}
	} else {
		last := false
		if len(p.Dates) > 0 {
			key := startDay(local, elapsed)
			i, selected := slices.BinarySearch(p.Dates, key)
			if !selected {
				return false, i == len(p.Dates)
			}
			last = i == len(p.Dates)-1
		}
		if p.single() {
			return elapsed == 0 && !repeatedMinute(local), last
		}
		duration = int64((clockMinute(p.End) - start + dayMinutes) % dayMinutes)
		elapsed = (elapsed + dayMinutes) % dayMinutes
		if elapsed >= duration {
			return false, last && !rollbackReopens(local, elapsed-duration)
		}
	}
	return elapsed >= 0 && elapsed%int64(p.Interval) == 0, false
}
