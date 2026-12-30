//go:build unix

package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const (
	maxRetries = 2
	retryDelay = 10 * time.Second
)

// Result holds the section outcome and any available module-specific readings.
type Result struct {
	Status, Reason, Success string
	Ping                    map[string]PingStats
	Speed                   *SpeedStats
	Traffic                 *InterfaceTraffic
	Failure                 *Failure
}

func (r Runner) Measure(ctx context.Context, id, key string, variant int) Result {
	dir := StepDir(key, variant)
	var before map[string]InterfaceTraffic
	if key == "speed" {
		before = readCounters()
	}
	result := r.run(ctx, filepath.Join(id, dir), key, retryDelay)
	if result.Status != "ok" && result.Status != "canceled" {
		if result.Failure == nil {
			result.Failure = &Failure{}
		}
		if result.Failure.At.IsZero() {
			result.Failure.At = time.Now()
		}
	}
	// Even an interrupted process may have written a usable report.
	switch key {
	case "ping":
		if r.Params["ping-scope"] != "international" {
			result.Ping = readPing(filepath.Join(id, dir))
		}
	case "speed":
		result.Traffic = trafficDelta(before, readCounters())
		result.Speed = readSpeed(id, dir)
	}
	return result
}

func (r Runner) run(parent context.Context, dir, key string, delay time.Duration) Result {
	if err := os.Mkdir(dir, 0700); err != nil {
		return Result{Status: "error", Reason: err.Error()}
	}
	f, err := os.Create(filepath.Join(dir, "output.log"))
	if err != nil {
		return Result{Status: "error", Reason: err.Error()}
	}
	defer f.Close()

	// Waiting and all attempts consume the original step's time budget.
	ctx, cancel := context.WithTimeout(parent, 15*time.Minute)
	defer cancel()
	stopped := func() Result {
		if parent.Err() != nil {
			return Result{Status: "canceled"}
		}
		return Result{Status: "timeout", Reason: "step_timeout"}
	}
	for attempt := 0; ; attempt++ {
		if ctx.Err() != nil {
			return stopped()
		}
		result, retry := r.attempt(ctx, dir, key, f)
		if ctx.Err() != nil {
			return stopped()
		}
		if !retry || attempt == maxRetries {
			return result
		}
		next := attempt + 1
		fmt.Fprintf(f, "\n[goecs-web] %s network unavailable, retry %d/%d in %s\n", time.Now().UTC().Format(time.RFC3339), next, maxRetries, delay)
		if r.OnRetry != nil {
			r.OnRetry(next, true)
		}
		select {
		case <-ctx.Done():
			return stopped()
		case <-time.After(delay):
		}
		if ctx.Err() != nil {
			return stopped()
		}
		// A new process that exits without a report must not inherit stale JSON.
		previous := filepath.Join(dir, fmt.Sprintf("precheck-%d.json", next))
		if err := os.Rename(filepath.Join(dir, "report.json"), previous); err != nil {
			return Result{Status: "error", Reason: err.Error()}
		}
		if r.OnRetry != nil {
			r.OnRetry(next, false)
		}
	}
}

func (r Runner) attempt(ctx context.Context, dir, key string, f *os.File) (Result, bool) {
	cmd := exec.CommandContext(ctx, r.Binary, r.flags(key)...)
	cmd.Dir = dir
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "WEB_PASSWORD=") && !strings.HasPrefix(v, "WEB_PASSWORD_HASH=") && !strings.HasPrefix(v, "WEB_USERNAME=") && !strings.HasPrefix(v, "PWD=") {
			cmd.Env = append(cmd.Env, v)
		}
	}
	cmd.Stdout = f
	cmd.Stderr = f
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	if err := cmd.Run(); err != nil {
		return Result{Status: "error", Reason: err.Error()}, false
	}
	b, err := os.ReadFile(filepath.Join(dir, "report.json"))
	var report testReport
	if err != nil || json.Unmarshal(b, &report) != nil {
		return Result{Status: "error", Reason: "invalid_report"}, false
	}
	var success string
	if m := rate.FindStringSubmatch(report.Text); key == "tcp" && len(m) > 1 {
		success = m[1]
	}
	s, ok := report.section(key)
	if !ok {
		return Result{Status: "error", Reason: "missing_result", Success: success}, false
	}
	result := Result{Status: s.Status, Reason: s.Reason, Success: success}
	if s.Status != "ok" {
		result.Failure = report.failure()
	}
	return result, report.retryable(key, s.Status, s.Reason)
}
