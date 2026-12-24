//go:build unix

package engine

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

var rate = regexp.MustCompile("(?i)(?:成功率|success(?: rate)?)[:：] *([0-9.]+%)")

// Result holds the section outcome and any available module-specific readings.
type Result struct {
	Status, Reason, Success string
	Ping                    map[string]PingStats
	Speed                   *SpeedStats
	Traffic                 *InterfaceTraffic
}

func (r Runner) Measure(ctx context.Context, id, key string, variant int) Result {
	dir := StepDir(key, variant)
	var before map[string]InterfaceTraffic
	if key == "speed" {
		before = readCounters()
	}
	status, reason, success := r.run(ctx, filepath.Join(id, dir), key)
	result := Result{Status: status, Reason: reason, Success: success}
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

func (r Runner) run(parent context.Context, dir, key string) (status, reason, success string) {
	if err := os.Mkdir(dir, 0700); err != nil {
		return "error", err.Error(), ""
	}
	f, err := os.Create(filepath.Join(dir, "output.log"))
	if err != nil {
		return "error", err.Error(), ""
	}
	defer f.Close()
	ctx, cancel := context.WithTimeout(parent, 15*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, r.Binary, r.flags(key)...)
	cmd.Dir = dir
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "WEB_PASSWORD=") && !strings.HasPrefix(v, "WEB_USERNAME=") && !strings.HasPrefix(v, "PWD=") {
			cmd.Env = append(cmd.Env, v)
		}
	}
	cmd.Stdout = f
	cmd.Stderr = f
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	err = cmd.Run()
	if parent.Err() != nil {
		return "canceled", "", ""
	}
	if ctx.Err() != nil {
		return "timeout", "step_timeout", ""
	}
	if err != nil {
		return "error", err.Error(), ""
	}
	b, err := os.ReadFile(filepath.Join(dir, "report.json"))
	var report struct {
		Text     string
		Sections []struct {
			Name, Status, Reason string
			Enabled              bool
		}
	}
	if err != nil || json.Unmarshal(b, &report) != nil {
		return "error", "invalid_report", ""
	}
	if m := rate.FindStringSubmatch(report.Text); key == "tcp" && len(m) > 1 {
		success = m[1]
	}
	for _, s := range report.Sections {
		if s.Enabled && (s.Name == key || s.Name == aliases[key]) {
			return s.Status, s.Reason, success
		}
	}
	return "error", "missing_result", success
}
