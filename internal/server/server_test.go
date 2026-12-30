package server

import (
	"os"
	"reflect"
	"testing"

	"goecs-web/internal/engine"
	"goecs-web/internal/librespeed"
	"goecs-web/internal/schedule"
)

func newTestServer(t *testing.T) *server {
	t.Helper()
	t.Chdir(t.TempDir())
	t.Setenv("WEB_PASSWORD_HASH", "")
	// Tests never invoke the real benchmark engine.
	s := &server{ctx: t.Context(), enginePath: "/bin/false", speedtest: librespeed.New(t.Context(), ".")}
	t.Cleanup(s.speedtest.Close)
	t.Cleanup(s.workers.Wait)
	return s
}

func historyFixture(t *testing.T) *server {
	t.Helper()
	s := newTestServer(t)
	s.state = State{
		Settings: Settings{Language: "en", TimeZone: schedule.DefaultTimeZone},
		Plans:    []schedule.Plan{{ID: "original", Name: "Evening", Revision: 1, Items: []string{"ping"}, Enabled: true, Start: "18:00", End: "23:59", Interval: 30}},
		Runs: []*Run{
			{ID: "30", Status: "running"},
			{ID: "20", Status: "ok", Success: "98%", Ping: map[string]engine.PingStats{"电信": {Count: 2, P50: 40}}},
			{ID: "10", Status: "interrupted"},
		},
	}
	for _, r := range s.state.Runs {
		r.Settings = s.state.Settings
		if err := os.MkdirAll(r.ID+"/ping", 0700); err != nil {
			t.Fatal(err)
		}
		for _, f := range []string{"report.json", "output.log", "goecs.txt"} {
			if err := os.WriteFile(r.ID+"/ping/"+f, []byte("abcd"), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	var err error
	s.state.Defaults, err = engine.Options(nil).ResolveDefaults(nil)
	if err != nil {
		t.Fatal(err)
	}
	s.state.Plans[0].Params = engine.Options{"ping": s.state.Defaults["ping"]}
	if err := save(s.state); err != nil {
		t.Fatal(err)
	}
	return s
}

func (s *server) assertHistorySaved(t *testing.T) {
	t.Helper()
	b, err := os.ReadFile("state.json")
	if err != nil {
		t.Fatal(err)
	}
	got, err := loadState(b)
	if err != nil || !reflect.DeepEqual(got, s.state) {
		t.Fatalf("state mismatch: %v %v", err, got)
	}
}
