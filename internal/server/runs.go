package server

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"time"

	"goecs-web/internal/engine"
	"goecs-web/internal/schedule"
)

// The caller holds mu. Save the new run before handing it to the worker.
func (s *server) launch(items []string, source string, triggers ...schedule.Ref) error {
	if s.stop != nil || s.ctx.Err() != nil {
		return fmt.Errorf("已有任务正在执行")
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
	for _, k := range items {
		r.Steps = append(r.Steps, Step{Key: k, Status: "waiting"})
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
		result := runner.Measure(ctx, r.ID, st.Key)

		s.mu.Lock()
		st.Seconds = int(time.Since(start).Seconds())
		st.Status = result.Status
		st.Reason = result.Reason
		if result.Speed != nil {
			r.Speed = result.Speed
		}
		if result.Ping != nil {
			r.Ping = result.Ping
		}
		if result.Success != "" {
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
