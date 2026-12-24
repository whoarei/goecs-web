package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"goecs-web/internal/schedule"
)

func TestRestore(t *testing.T) {
	s := newTestServer(t)
	if err := s.restore(); err != nil {
		t.Fatal(err)
	}
	if s.state.Plans == nil || len(s.state.Plans) != 0 ||
		s.state.Settings != (Settings{Language: "zh", TimeZone: schedule.DefaultTimeZone}) {
		t.Fatal("unexpected initial state", s.state)
	}

	const interrupted = `{"Plans":[],"Runs":[{"ID":"10","Status":"running","Steps":[
		{"Status":"ok"},{"Status":"running"},{"Status":"waiting"}]}]}`
	if err := os.WriteFile("state.json", []byte(interrupted), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.restore(); err != nil {
		t.Fatal(err)
	}
	run := s.state.Runs[0]
	if run.Status != "interrupted" || run.Steps[0].Status != "ok" ||
		run.Steps[1].Status != "interrupted" || run.Steps[2].Status != "interrupted" {
		t.Fatal("unexpected recovered run", run)
	}
	s.assertHistorySaved(t)

	const broken = `{"Plans":`
	if err := os.WriteFile("state.json", []byte(broken), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.restore(); err == nil {
		t.Fatal("accepted corrupt index")
	}
	if b, err := os.ReadFile("state.json"); err != nil || string(b) != broken {
		t.Fatal("corrupt index should be preserved", err)
	}
}

func TestLegacyPrecheckDetails(t *testing.T) {
	s := newTestServer(t)
	if err := os.MkdirAll("7/speed", 0700); err != nil {
		t.Fatal(err)
	}
	const report = `{"finished_at":"2026-12-24T12:19:15Z","dns":{"active":"unavailable","reason":"encrypted DNS endpoint unreachable"},"sections":[{"name":"speed","enabled":true,"status":"unavailable","reason":"network unavailable"}]}`
	if err := os.WriteFile("7/speed/report.json", []byte(report), 0600); err != nil {
		t.Fatal(err)
	}
	const legacy = `{"Plans":[],"Runs":[{"ID":"7","Status":"partial","Steps":[{"Key":"speed","Status":"unavailable","Reason":"network unavailable"}]},{"ID":"6","Status":"running","Steps":[{"Key":"tcp","Status":"running","RetryPending":true}]}]}`
	if err := os.WriteFile(stateFile, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.restore(); err != nil {
		t.Fatal(err)
	}
	step := s.state.Runs[0].Steps[0]
	if step.Failure == nil || step.Failure.DNS != "dns_unreachable" || step.Failure.At.Second() != 15 || step.Retries != 0 || s.state.Runs[0].Speed != nil {
		t.Fatal(step)
	}
	interrupted := s.state.Runs[1].Steps[0]
	if interrupted.RetryPending || interrupted.Status != "interrupted" {
		t.Fatal(interrupted)
	}
	s.cleanupPost(t, `{"Mode":"files","IDs":["7"],"Confirm":true}`, 200)
	if err := s.restore(); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(s.state.Runs[0].Steps[0], step) {
		t.Fatal("lost precheck details after cleanup")
	}
}

func TestScheduleMigration(t *testing.T) {
	for _, tc := range []struct {
		body string
		want int
	}{
		{`{"Plans":[]}`, 0},
		{`{"Plan":{"Items":["ping","tcp","backtrace"],"Interval":30}}`, 0},
		{`{"Plan":{"Items":["ping","tcp","backtrace"],"Interval":30,"Start":"18:00","End":"23:59"}}`, 0},
		{`{"Plan":{"Items":["ping","tcp","backtrace"],"Interval":30,"Start":"18:00","End":"23:59","Configured":true}}`, 1},
		{`{"Plan":{"Items":["tcp"],"Start":"17:21","End":"09:21","DurationMinutes":3840,"Interval":30,"Configured":true}}`, 1},
		{`{"Plan":{"Items":["ping"],"Interval":30,"Start":"18:00","Unlimited":true,"Enabled":true,"StartDate":"2026-12-24"}}`, 1},
		{`{"Plans":[],"Plan":{"Items":["ping"]}}`, 0},
	} {
		s, err := loadState([]byte(tc.body))
		if err != nil || s.Plans == nil || len(s.Plans) != tc.want {
			t.Fatalf("migrate %s: %v %+v", tc.body, err, s)
		}
		b, _ := json.Marshal(s)
		again, err := loadState(b)
		if err != nil || !reflect.DeepEqual(s, again) || strings.Contains(string(b), `"Plan":`) {
			t.Fatalf("round trip: %v %s", err, b)
		}
		if tc.want == 1 {
			var old struct{ Plan schedule.Plan }
			json.Unmarshal([]byte(tc.body), &old)
			old.Plan.ID, old.Plan.Name, old.Plan.Revision, old.Plan.Configured = "legacy", "原定时计划", 1, true
			old.Plan.Params, err = old.Plan.Params.Snapshot(old.Plan.Items, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(old.Plan, s.Plans[0]) {
				t.Fatal(s.Plans)
			}
		}
	}
	for _, bad := range []string{
		`{}`, `{"Plans":[{}]}`,
		`{"Plan":{"Items":["ping"],"Enabled":true,"Start":"13:00","Unlimited":true,"Interval":30}}`,
		`{"Plans":[{"ID":"a","Name":"P","Revision":1,"Items":["ping"],"Start":"10:00","End":"11:00","Interval":30},{"ID":"a","Name":"Q","Revision":1,"Items":["tcp"],"Start":"10:00","End":"11:00","Interval":30}]}`,
	} {
		if _, err := loadState([]byte(bad)); err == nil {
			t.Fatalf("accepted invalid state: %s", bad)
		}
	}
}

func TestBackfillAndRetainSpeed(t *testing.T) {
	s := historyFixture(t)
	r := s.state.Runs[1]
	r.Steps = []Step{{Key: "speed", Status: "ok"}}
	backfillSpeed(r)
	if r.Speed != nil {
		t.Fatal("filled missing report")
	}
	dir := filepath.Join(r.ID, "speed")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	report := filepath.Join(dir, "report.json")
	data, _ := json.Marshal(map[string]string{"text": "Server 120.50 Mbps 660.25 Mbps 98 ms N/A"})
	if err := os.WriteFile(report, data, 0600); err != nil {
		t.Fatal(err)
	}
	r.FilesCleared = true
	backfillSpeed(r)
	if r.Speed != nil {
		t.Fatal("ignored cleanup flag")
	}
	r.FilesCleared = false
	backfillSpeed(r)
	if r.Speed == nil || r.Speed.Download != 660.25 || r.Speed.Upload != 120.50 {
		t.Fatal(r.Speed)
	}
	expected := r.Speed
	s.cleanupPost(t, `{"IDs":["20"],"Mode":"files","Confirm":true}`, 200)
	if _, err := os.Stat(report); !os.IsNotExist(err) {
		t.Fatal("cleanup left speed files")
	}
	backfillSpeed(s.state.Runs[1])
	if !reflect.DeepEqual(expected, s.state.Runs[1].Speed) {
		t.Fatal("historical speed summary lost")
	}
	s.assertHistorySaved(t)
}
