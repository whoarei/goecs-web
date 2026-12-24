package schedule

import (
	"fmt"
	"regexp"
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

func (p Plan) validWindow() bool {
	if !clock.MatchString(p.Start) || p.Interval < 5 || p.Interval > 240 || p.DurationMinutes < 0 {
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

// Use calendar minutes in the selected zone, just like the daily schedule.
// Only daily windows wrap at 24 hours; longer runs never reset at midnight.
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
		duration = int64((clockMinute(p.End) - start + dayMinutes) % dayMinutes)
		elapsed = (elapsed + dayMinutes) % dayMinutes
		if elapsed >= duration {
			return false, false
		}
	}
	return elapsed >= 0 && elapsed%int64(p.Interval) == 0, false
}
