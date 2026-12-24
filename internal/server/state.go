package server

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"slices"
	"time"

	"goecs-web/internal/engine"
	"goecs-web/internal/schedule"
)

const (
	stateFile = "state.json"
	stateTemp = "state.tmp"
)

type Step struct {
	Key, Status, Reason string
	Seconds             int
	Params              engine.Params            `json:",omitempty"`
	Variant             int                      `json:",omitempty"`
	Traffic             *engine.InterfaceTraffic `json:",omitempty"`
	Failure             *engine.Failure          `json:",omitempty"`
	Retries             int                      `json:",omitempty"`
	RetryPending        bool                     `json:",omitempty"`
	// Additional results when the same test ran with different parameters.
	Speed   *engine.SpeedStats          `json:",omitempty"`
	Ping    map[string]engine.PingStats `json:",omitempty"`
	Success string                      `json:",omitempty"`
}

type Run struct {
	Settings           Settings
	Triggers           []schedule.Ref `json:",omitempty"`
	FilesCleared       bool           `json:",omitempty"`
	ID, Status, Source string
	Start              time.Time
	Steps              []Step
	Success            string
	Ping               map[string]engine.PingStats
	Speed              *engine.SpeedStats `json:",omitempty"`
}

type State struct {
	Settings Settings
	Defaults engine.Options
	Plans    []schedule.Plan
	Runs     []*Run
}

type Settings struct {
	Language string
	Upload   bool
	TimeZone string `json:",omitempty"`
}

func (s *server) restore() error {
	b, err := os.ReadFile(stateFile)
	if os.IsNotExist(err) {
		defaults, err := engine.Options(nil).ResolveDefaults(nil)
		if err != nil {
			return err
		}
		s.state = State{
			Defaults: defaults,
			Plans:    []schedule.Plan{},
			Settings: Settings{Language: "zh", TimeZone: schedule.DefaultTimeZone},
		}
		return nil
	}
	if err != nil {
		return err
	}
	next, err := loadState(b)
	if err != nil {
		return fmt.Errorf("invalid state")
	}
	for _, r := range next.Runs {
		backfillSpeed(r)
		for i := range r.Steps {
			step := &r.Steps[i]
			step.RetryPending = false
			if !r.FilesCleared && step.Failure == nil && engine.PrecheckFailed(step.Key, step.Status, step.Reason) {
				step.Failure = engine.ReadFailure(r.ID, step.Key, step.Variant)
			}
		}
		if r.Status != "running" {
			continue
		}
		r.Status = "interrupted"
		for i, step := range r.Steps {
			if step.Status == "running" || step.Status == "waiting" {
				r.Steps[i].Status = "interrupted"
			}
		}
	}
	s.state = next
	s.persist()
	return nil
}

func loadState(b []byte) (State, error) {
	var stored struct {
		State
		Plan *schedule.Plan // pre-multiple-schedule format, never written back
	}
	if err := json.Unmarshal(b, &stored); err != nil {
		return State{}, err
	}
	next := stored.State
	// Earlier versions always used Chinese with report upload disabled.
	if next.Settings.Language == "" && !next.Settings.Upload {
		next.Settings.Language = "zh"
	}
	if next.Settings.TimeZone == "" {
		next.Settings.TimeZone = schedule.DefaultTimeZone
	}
	if next.Settings.Language != "zh" && next.Settings.Language != "en" {
		return State{}, fmt.Errorf("invalid settings")
	}
	if _, err := schedule.LoadZone(next.Settings.TimeZone); err != nil {
		return State{}, err
	}
	defaults, err := next.Defaults.ResolveDefaults(nil)
	if err != nil {
		return State{}, err
	}
	next.Defaults = defaults
	if err := next.loadPlans(stored.Plan); err != nil {
		return State{}, err
	}
	for _, r := range next.Runs {
		if r == nil {
			return State{}, fmt.Errorf("invalid run")
		}
		if r.Settings.Language == "" {
			r.Settings = Settings{Language: "zh"}
		}
	}
	return next, nil
}

func (s *State) loadPlans(legacy *schedule.Plan) error {
	if s.Plans == nil {
		if legacy == nil || !legacy.Valid() {
			return fmt.Errorf("missing or invalid plan")
		}
		p := *legacy
		s.Plans = []schedule.Plan{}
		// An untouched installation stored an empty window or the former
		// peak-hours preset even if the user had never created a schedule.
		untouched := !p.Enabled && !p.Configured && !p.Unlimited && p.DurationMinutes == 0 &&
			slices.Equal(p.Items, []string{"ping", "tcp", "backtrace"}) && p.Interval == 30 &&
			((p.Start == "" && p.End == "") || (p.Start == "18:00" && p.End == "23:59"))
		if untouched {
			return nil
		}
		if !p.Enabled && p.Start == "" && p.End == "" {
			// Very old states could store only a module selection.
			p.Start, p.End, p.DurationMinutes = "18:00", "00:00", 360
			if p.Interval == 0 {
				p.Interval = 30
			}
		}
		p.ID, p.Name, p.Revision, p.Configured = "legacy", "原定时计划", 1, true
		s.Plans = append(s.Plans, p)
	}
	seen := make(map[string]bool, len(s.Plans))
	for i, p := range s.Plans {
		if p.ID == "" || seen[p.ID] || p.Revision == 0 || !p.ValidSchedule() {
			return fmt.Errorf("invalid schedule")
		}
		seen[p.ID] = true
		// Legacy plans ran with the built-in parameters, regardless of any
		// global defaults configured after the upgrade.
		params, err := p.Params.Snapshot(p.Items, nil, nil)
		if err != nil {
			return err
		}
		s.Plans[i].Params = params
		if p.Enabled && p.Continuous() {
			if _, err := time.Parse(time.DateOnly, p.StartDate); err != nil {
				return err
			}
		}
	}
	return nil
}

// Existing summaries survive file cleanup. Never try to reconstruct an
// absent report, or start the engine to fill a gap in a historical series.
func backfillSpeed(r *Run) {
	if r.Speed != nil || r.FilesCleared {
		return
	}
	for _, step := range r.Steps {
		if step.Key == "speed" {
			r.Speed = engine.ReadSpeed(r.ID)
			return
		}
	}
}

func prepareState(next State) error {
	b, err := json.Marshal(next)
	if err != nil {
		return err
	}
	return os.WriteFile(stateTemp, b, 0600)
}

func save(next State) error {
	if err := prepareState(next); err != nil {
		return err
	}
	return os.Rename(stateTemp, stateFile)
}

func (s *server) persist() {
	if err := save(s.state); err != nil {
		log.Printf("save: %v", err)
	}
}
