package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var rate = regexp.MustCompile("(?i)(?:成功率|success(?: rate)?)[:：] *([0-9.]+%)")

// Only known DNS categories go into the index. Raw diagnostics stay in the report.
type Failure struct {
	At  time.Time `json:",omitzero"`
	DNS string    `json:",omitempty"`
}

type testReport struct {
	Text       string
	FinishedAt string `json:"finished_at"`
	DNS        struct{ Active, Reason string }
	Sections   []reportSection
}

type reportSection struct {
	Name, Status, Reason string
	Enabled              bool
}

func (report testReport) section(key string) (reportSection, bool) {
	for _, s := range report.Sections {
		if s.Enabled && s.Name != "" && (s.Name == key || s.Name == aliases[key]) {
			return s, true
		}
	}
	return reportSection{}, false
}

func (report testReport) failure() *Failure {
	f := &Failure{}
	f.At, _ = time.Parse(time.RFC3339Nano, report.FinishedAt)
	if report.DNS.Active == "unavailable" {
		f.DNS = "dns_unavailable"
		if report.DNS.Reason == "encrypted DNS endpoint unreachable" {
			f.DNS = "dns_unreachable"
		}
	}
	return f
}

// GoECS v0.2.44 emits this status/reason pair for failed connectivity checks.
func PrecheckFailed(key, status, reason string) bool {
	switch key {
	case "ping", "tcp", "backtrace", "nt3", "speed", "security", "ut", "email", "web", "tgdc":
		return status == "unavailable" && strings.EqualFold(strings.TrimSpace(reason), "network unavailable")
	}
	return false
}

func (report testReport) retryable(key, status, reason string) bool {
	if !PrecheckFailed(key, status, reason) {
		return false
	}
	switch key {
	case "speed":
		// Even a zero-rate transfer row means the bandwidth stage already started.
		return !strings.Contains(report.Text, "Mbps")
	case "tcp":
		return !rate.MatchString(report.Text)
	case "ping":
		return len(pingStats(report.Text)) == 0
	}
	return true
}

// ReadFailure enriches legacy preflight failures from local files only.
func ReadFailure(id, key string, variant int) *Failure {
	if _, err := strconv.ParseUint(id, 10, 64); err != nil || !ValidModule(key) {
		return nil
	}
	file, err := os.OpenInRoot(".", filepath.Join(id, StepDir(key, variant), "report.json"))
	if err != nil {
		return nil
	}
	defer file.Close()
	var report testReport
	if json.NewDecoder(file).Decode(&report) != nil {
		return nil
	}
	if s, ok := report.section(key); ok && PrecheckFailed(key, s.Status, s.Reason) {
		return report.failure()
	}
	return nil
}
