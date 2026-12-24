//go:build unix

package engine

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const failedPrecheck = `{"finished_at":"2026-12-24T12:19:15.171Z","dns":{"active":"unavailable","reason":"encrypted DNS endpoint unreachable"},"sections":[{"name":"speed","enabled":true,"status":"unavailable","reason":"network unavailable"}]}`

func mockPrecheck(t *testing.T, script string) Runner {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "goecs")
	source := "#!/bin/sh\nset -eu\necho launched\n" + script + "\nprintf '%s' '" + failedPrecheck + "' > report.json\n"
	if err := os.WriteFile(bin, []byte(source), 0700); err != nil {
		t.Fatal(err)
	}
	return Runner{Binary: bin, Language: "zh"}
}

func TestPrecheckAttempts(t *testing.T) {
	for _, tc := range []struct {
		name, script, want string
		events             []int
	}{
		{"exhausted", "", "unavailable", []int{-1, 1, -2, 2}},
		{"no stale report", "if test -f precheck-1.json; then exit 0; fi", "error", []int{-1, 1}},
		{"recovered", `if test -f precheck-1.json; then
printf '%s' '{"text":"Node 5 Mbps 7 Mbps 1 ms","sections":[{"name":"speed","enabled":true,"status":"ok"}]}' >report.json
exit 0
fi`, "ok", []int{-1, 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := mockPrecheck(t, tc.script)
			dir := filepath.Join(t.TempDir(), "speed")
			var events []int
			r.OnRetry = func(n int, waiting bool) {
				if waiting {
					n = -n
				}
				events = append(events, n)
			}
			got := r.run(t.Context(), dir, "speed", time.Millisecond)
			if got.Status != tc.want || !slices.Equal(events, tc.events) {
				t.Fatal(got, events)
			}
			log, err := os.ReadFile(filepath.Join(dir, "output.log"))
			if err != nil || strings.Count(string(log), "launched") != 1+len(events)/2 || strings.Count(string(log), "[goecs-web]") != len(events)/2 {
				t.Fatal(err, string(log))
			}
			if got.Status == "error" && got.Reason != "invalid_report" {
				t.Fatal(got)
			}
			if got.Status == "unavailable" && (got.Failure == nil || got.Failure.DNS != "dns_unreachable" || got.Failure.At.Second() != 15) {
				t.Fatal(got)
			}
			if got.Status == "ok" && got.Failure != nil {
				t.Fatal(got)
			}
		})
	}
}

func TestStopDuringPrecheckWait(t *testing.T) {
	r := mockPrecheck(t, "")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r.OnRetry = func(n int, waiting bool) {
		if n != 1 || !waiting {
			t.Fatal("retried after cancel")
		}
		cancel()
	}
	dir := filepath.Join(t.TempDir(), "speed")
	if got := r.run(ctx, dir, "speed", retryDelay); got.Status != "canceled" {
		t.Fatal(got)
	}
	if _, err := os.Stat(filepath.Join(dir, "precheck-1.json")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestOnlyExplicitPrechecksRetry(t *testing.T) {
	report := testReport{Sections: []reportSection{{Enabled: true}, {Name: "speed"}, {Name: "routes", Enabled: true}}}
	if _, ok := report.section("speed"); ok {
		t.Fatal("accepted unnamed or disabled section")
	}
	if _, ok := report.section("nt3"); !ok {
		t.Fatal("missing route alias")
	}
	if retryDelay != 10*time.Second || maxRetries != 2 {
		t.Fatal("retry policy changed")
	}
	for _, key := range modules {
		network := !slices.Contains([]string{"basic", "cpu", "disk", "memory"}, key)
		if (testReport{}).retryable(key, "unavailable", "network unavailable") != network {
			t.Fatal(key)
		}
	}
	for _, c := range []struct{ key, status, reason, body string }{
		{"speed", "unavailable", "no servers", ""},
		{"tcp", "error", "network unavailable", ""},
		{"ping", "timeout", "network unavailable", ""},
		{"speed", "unavailable", "network unavailable", "Node 0 Mbps 0 Mbps 1 ms"},
		{"speed", "partial", "network unavailable", "Node 3 Mbps 5 Mbps 1 ms"},
		{"ping", "unavailable", "network unavailable", "电信武汉 28 |"},
		{"tcp", "unavailable", "network unavailable", "成功率: 90%"},
	} {
		if (testReport{Text: c.body}).retryable(c.key, c.status, c.reason) {
			t.Fatal(c)
		}
	}
}
