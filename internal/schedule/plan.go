package schedule

import (
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"goecs-web/internal/engine"
)

type Plan struct {
	ID, Name        string
	AutoName        bool `json:",omitempty"`
	Revision        uint64
	Items           []string
	Start, End      string
	DurationMinutes int64  `json:",omitempty"`
	Unlimited       bool   `json:",omitempty"`
	StartDate       string `json:",omitempty"`
	Interval        int
	Enabled         bool
	Configured      bool `json:",omitempty"`
}

// Keep attribution independent of subsequent edits, expiry and deletion.
type Ref struct {
	ID, Name string
	Items    []string
}

// Valid permits manual runs and legacy drafts without a time window.
func (p Plan) Valid() bool {
	optional := !p.Enabled && p.DurationMinutes == 0 && !p.Unlimited
	return p.validItems() && (optional || p.validWindow())
}

// ValidSchedule also requires a name and a complete window, even when disabled.
func (p Plan) ValidSchedule() bool {
	return p.Name != "" && p.Name == strings.TrimSpace(p.Name) &&
		utf8.RuneCountInString(p.Name) <= 40 && strings.IndexFunc(p.Name, unicode.IsControl) == -1 &&
		p.validItems() && p.validWindow()
}

func (p Plan) validItems() bool {
	seen := map[string]bool{}
	for _, k := range p.Items {
		if seen[k] || !engine.ValidModule(k) {
			return false
		}
		seen[k] = true
	}
	return len(seen) > 0
}

// CollectDue disables expired plans and merges due modules in first-appearance order.
// Each reference is a snapshot independent of later plan edits.
func CollectDue(plans []Plan, at time.Time, zone *time.Location) (items []string, refs []Ref, changed bool) {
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
		refs = append(refs, Ref{ID: p.ID, Name: p.Name, Items: slices.Clone(p.Items)})
		for _, key := range p.Items {
			if !slices.Contains(items, key) {
				items = append(items, key)
			}
		}
	}
	return
}
