package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"math"
	"sync"
	"sync/atomic"
	"time"

	"goecs-web/internal/speedtestproto"
)

func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}
func round(v float64) float64 { return math.Round(v*100) / 100 }

// Mirror the LibreSpeed 1.1.6 worker's HTTP ping path. The first response
// warms the connection. Changes above the current jitter get more weight.
func pingStats(samples []int64) (float64, float64) {
	var best, last, jitter float64
	for i := 1; i < len(samples); i++ {
		ms := float64(samples[i])
		if ms < 1 {
			ms = max(last, 1)
		}
		if i == 1 || ms < best {
			best = ms
		}
		diff := math.Abs(ms - last)
		switch {
		case i == 2:
			jitter = diff
		case i > 2 && diff > jitter:
			jitter = .3*jitter + .7*diff
		case i > 2:
			jitter = .8*jitter + .2*diff
		}
		last = ms
	}
	return round(best), round(jitter)
}

func (t *tester) latency(ctx context.Context, m *metrics, count int) error {
	values := make([]int64, count)
	for i := range values {
		// The web worker uses integer milliseconds, with Resource Timing disabled.
		start := time.Now().UnixMilli()
		if err := t.call(ctx, "ping", "", nil, 0, io.Discard); err != nil {
			return err
		}
		values[i] = time.Now().UnixMilli() - start
	}
	m.Ping, m.Jitter = pingStats(values)
	return nil
}

type counter struct{ n atomic.Int64 }

func (c *counter) Write(p []byte) (int, error) { c.n.Add(int64(len(p))); return len(p), nil }

type meter struct {
	start  time.Time
	base   int64
	warmed bool
	bonus  float64
}

// Keep the worker's 200 ms clock, grace reset and bounded time_auto
// adjustment. Byte counters reflect the local HTTP transport, as in XHR.
func (m *meter) sample(now time.Time, total int64, warm float64, limit int, p speedtestproto.Profile) (float64, bool) {
	ms := float64(now.Sub(m.start).Milliseconds())
	if ms < 200 {
		return 0, false
	}
	if !m.warmed {
		if ms > 1000*warm {
			if total > 0 {
				m.start = now
				m.base = total
			}
			m.warmed = true
		}
		return 0, false
	}
	speed := float64(total-m.base) / (ms / 1000)
	if p.Auto {
		m.bonus += min(400, 5*speed/100000)
	}
	return round(speed * 8 * p.Factor / 1e6), ms+m.bonus > float64(1000*limit)
}

func (t *tester) measure(parent context.Context, op string, p speedtestproto.Profile) (float64, error) {
	streams, warm, limit := p.StreamsDown, p.DownWarmup, p.Download
	var payload []byte
	if op == "upload" {
		streams, warm, limit = p.StreamsUp, p.UpWarmup, p.Upload
		payload = make([]byte, p.UploadMiB<<20)
		rand.Read(payload)
	}
	ctx, cancel := context.WithCancel(parent)
	var transferred counter
	var group sync.WaitGroup
	failures := make(chan error, streams)
	timer := time.NewTicker(200 * time.Millisecond)
	defer timer.Stop()
	tracker := meter{start: time.Now()}
	for index := range streams {
		group.Go(func() {
			delay := index * p.StaggerMS
			if op == "download" {
				delay++
			}
			if delay > 0 && sleep(ctx, time.Duration(delay)*time.Millisecond) != nil {
				return
			}
			for ctx.Err() == nil {
				var body io.Reader
				var out io.Writer = &transferred
				if op == "upload" {
					body = io.TeeReader(bytes.NewReader(payload), &transferred)
					out = io.Discard
				}
				if err := t.call(ctx, op, "", body, int64(len(payload)), out); err != nil {
					if ctx.Err() == nil {
						failures <- err
					}
					return
				}
			}
		})
	}
	defer func() { cancel(); group.Wait() }()
	for {
		select {
		case err := <-failures:
			return 0, err
		case <-parent.Done():
			return 0, parent.Err()
		case <-timer.C:
			if rate, done := tracker.sample(time.Now(), transferred.n.Load(), warm, limit, p); done {
				if rate <= 0 {
					return 0, errors.New("没有有效速率，请检查网络和计划时长")
				}
				return rate, nil
			}
		}
	}
}
