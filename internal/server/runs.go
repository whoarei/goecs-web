package server

import (
	"context"
	"errors"
	"os"
	"strconv"
	"time"

	"goecs-web/internal/engine"
	"goecs-web/internal/schedule"
)

var errRunInProgress = errors.New("run_in_progress")

// The caller holds mu. Save the new run before handing it to the worker.
func (s *server) launch(items []engine.Test, source string, triggers ...schedule.Ref) error {
	if s.stop != nil || s.ctx.Err() != nil {
		return errRunInProgress
	}
	now := time.Now()
	r := &Run{
		ID:       strconv.FormatInt(now.UnixNano(), 10),
		Start:    now,
		Status:   "running",
		Source:   source,
		Settings: s.state.Settings,
		Triggers: triggers,
	}
	count := map[string]int{}
	for _, item := range items {
		count[item.Key]++
		step := Step{Key: item.Key, Params: item.Params, Status: "waiting"}
		if count[item.Key] > 1 {
			step.Variant = count[item.Key]
		}
		r.Steps = append(r.Steps, step)
	}
	if err := os.Mkdir(r.ID, 0700); err != nil {
		return err
	}
	s.state.Runs = append([]*Run{r}, s.state.Runs...)
	if err := save(s.state); err != nil {
		s.state.Runs = s.state.Runs[1:]
		return err
	}
	ctx, cancel := context.WithCancel(s.ctx)
	s.stop = cancel
	s.workers.Go(func() { s.execute(ctx, r) })
	return nil
}

func (s *server) execute(ctx context.Context, r *Run) {
	runner := engine.Runner{Binary: s.enginePath, Language: r.Settings.Language, Upload: r.Settings.Upload}
	status := "ok"
	domesticPing := false
	for i := range r.Steps {
		if ctx.Err() != nil {
			break
		}
		s.mu.Lock()
		st := &r.Steps[i]
		st.Status = "running"
		s.persist()
		s.mu.Unlock()
		start := time.Now()
		runner.Params = st.Params
		runner.OnRetry = func(number int, waiting bool) {
			s.mu.Lock()
			defer s.mu.Unlock()
			st.RetryPending = waiting
			if !waiting {
				st.Retries = number
			}
			s.persist()
		}
		var release func()
		if st.Key == "speed" && s.speedtest != nil {
			release = s.speedtest.Reserve(ctx)
		}
		result := runner.Measure(ctx, r.ID, st.Key, st.Variant)
		if release != nil {
			release()
		}

		s.mu.Lock()
		st.Seconds = int(time.Since(start).Seconds())
		st.Status = result.Status
		st.Reason = result.Reason
		st.Failure = result.Failure
		st.RetryPending = false
		st.Traffic = result.Traffic
		// Keep one stable trend point per run. International Ping never
		// contributes carrier readings. Extra variants keep their own values.
		if st.Variant > 1 {
			st.Speed, st.Ping, st.Success = result.Speed, result.Ping, result.Success
		}
		if st.Key == "speed" && st.Variant == 0 {
			r.Speed = result.Speed
		}
		if st.Key == "ping" && !domesticPing && st.Params["ping-scope"] != "international" {
			r.Ping = result.Ping
			domesticPing = true
		}
		if st.Key == "tcp" && st.Variant == 0 {
			r.Success = result.Success
		}
		if result.Status != "ok" {
			status = "partial"
		}
		s.persist()
		s.mu.Unlock()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil {
		status = "canceled"
		for i, step := range r.Steps {
			if step.Status == "waiting" {
				r.Steps[i].Status = "skipped"
			}
		}
	}
	r.Status = status
	s.stop()
	s.stop = nil
	s.persist()
}
