package server

import (
	"log"
	"time"

	"goecs-web/internal/schedule"
)

func (s *server) schedule() {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	var last int64
	var zone *time.Location
	for {
		select {
		case <-s.ctx.Done():
			return
		case t := <-tick.C:
			s.mu.Lock()
			if zone == nil || zone.String() != s.state.Settings.TimeZone {
				var err error
				zone, err = schedule.LoadZone(s.state.Settings.TimeZone)
				if err != nil {
					s.mu.Unlock()
					log.Printf("schedule: %v", err)
					continue
				}
			}
			s.scheduleTick(t, zone, &last)
			s.mu.Unlock()
		}
	}
}

// The caller holds mu.
func (s *server) scheduleTick(at time.Time, zone *time.Location, last *int64) {
	items, refs, changed := schedule.CollectDue(s.state.Plans, at, zone)
	if changed {
		s.undo = nil
		s.persist()
	}
	minute := at.Unix() / 60
	if len(refs) == 0 || *last == minute {
		return
	}
	// A busy minute is consumed too. Never start a second run if the
	// first one finishes before the next tick or the service restarts.
	*last = minute
	if len(s.state.Runs) > 0 && s.state.Runs[0].Start.Unix()/60 == minute {
		return
	}
	if err := s.launch(items, "定时", refs...); err != nil {
		log.Printf("schedule (%d plans): %v", len(refs), err)
	}
}
