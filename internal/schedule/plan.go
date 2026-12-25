package schedule

import (
	"maps"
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
	Params          engine.Options `json:",omitempty"`
	Repeat          string         `json:",omitempty"`
	Dates           []string       `json:",omitempty"` // sorted local start dates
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
	ID, Name    string
	Items       []string
	Steps       []int         `json:",omitempty"` // zero-based indexes parallel to Items
	SpeedParams engine.Params `json:",omitempty"` // per-plan summary even when a transfer is shared
}

func (p Plan) Tests() []engine.Test {
	tests := make([]engine.Test, 0, len(p.Items))
	for _, key := range p.Items {
		tests = append(tests, engine.Test{Key: key, Params: maps.Clone(p.Params[key])})
	}
	return tests
}

// Valid permits manual runs and legacy drafts without a time window.
func (p Plan) Valid() bool {
	optional := !p.Enabled && p.Repeat == "" && p.DurationMinutes == 0 && !p.Unlimited
	return p.validItems() && p.validRepeat() && (optional || p.validWindow())
}

// ValidSchedule also requires a name and a complete window, even when disabled.
func (p Plan) ValidSchedule() bool {
	return p.Name != "" && p.Name == strings.TrimSpace(p.Name) &&
		utf8.RuneCountInString(p.Name) <= 40 && strings.IndexFunc(p.Name, unicode.IsControl) == -1 &&
		p.validItems() && p.validRepeat() && p.validWindow()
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
func CollectDue(plans []Plan, at time.Time, zone *time.Location) (items []engine.Test, refs []Ref, changed bool) {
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
		ref := Ref{ID: p.ID, Name: p.Name, Items: slices.Clone(p.Items)}
		for _, test := range p.Tests() {
			if test.Key == "speed" {
				ref.SpeedParams = maps.Clone(test.Params)
			}
			index := slices.IndexFunc(items, test.SameMeasurement)
			if index < 0 {
				index = len(items)
				items = append(items, test)
			}
			ref.Steps = append(ref.Steps, index)
		}
		refs = append(refs, ref)
	}
	return
}
