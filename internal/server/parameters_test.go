package server

import (
	"encoding/json"
	"maps"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"goecs-web/internal/engine"
	"goecs-web/internal/schedule"
)

func TestParameterAPISnapshots(t *testing.T) {
	s := newTestServer(t)
	if err := s.restore(); err != nil {
		t.Fatal(err)
	}
	s.planPost(t, "/settings", map[string]any{"Language": "zh", "Upload": false, "Defaults": engine.Options{
		"nt3": {"nt3-location": "SH"}, "speed": {"spnum": "4"},
	}}, 200)
	p := schedule.Plan{Name: "A", Items: []string{"nt3"}, Start: "18:00", End: "22:00", Interval: 30,
		Params: engine.Options{"nt3": {"nt3-type": "both"}}}
	first := s.planPost(t, "/plans", p, 200)
	want := engine.Params{"nt3-location": "SH", "nt3-type": "both"}
	if !maps.Equal(first.Params["nt3"], want) || len(first.Params) != 1 {
		t.Fatal(first.Params)
	}
	s.planPost(t, "/settings", map[string]any{"Language": "en", "Upload": false, "Defaults": engine.Options{
		"nt3": {"nt3-location": "BJ"}, "speed": {"spnum": "5"},
	}}, 200)
	// A client editing only the schedule window may omit all parameter fields.
	changed := first.Plan
	changed.Interval = 45
	changed.Params = nil
	changed.Items = []string{"nt3", "speed"}
	second := s.planPost(t, "/plans", changed, 200)
	if !maps.Equal(second.Params["nt3"], want) || second.Params["speed"]["spnum"] != "5" {
		t.Fatal(second.Params)
	}
	changed = second.Plan
	changed.Params = engine.Options{"nt3": {"nt3-location": "CD"}}
	third := s.planPost(t, "/plans", changed, 200)
	s.planPost(t, "/plans/undo", map[string]string{"Undo": third.Undo}, 200)
	if !maps.Equal(s.state.Plans[0].Params["nt3"], want) {
		t.Fatal("undo lost per-plan parameters")
	}
	s.planPost(t, "/run", map[string]any{"Items": []string{"nt3", "speed"}, "Params": engine.Options{"speed": {"spnum": "8"}}}, 200)
	s.workers.Wait()
	s.planPost(t, "/run", map[string]any{"Items": []string{"speed"}}, 200)
	s.workers.Wait()
	s.planPost(t, "/settings", map[string]any{"Language": "zh", "Upload": false}, 200)
	if err := s.restore(); err != nil {
		t.Fatal(err)
	}
	r := s.state.Runs[1]
	if r.Steps[0].Params["nt3-location"] != "BJ" || r.Steps[1].Params["spnum"] != "8" || r.Settings.Language != "en" ||
		s.state.Runs[0].Steps[0].Params["spnum"] != "5" || s.state.Defaults["speed"]["spnum"] != "5" || !maps.Equal(s.state.Plans[0].Params["nt3"], want) {
		t.Fatal(s.state.Defaults, r, s.state.Plans)
	}
	s.assertHistorySaved(t)
}

func TestRejectParameterWrites(t *testing.T) {
	s := historyFixture(t)
	before, _ := json.Marshal(s.state)
	bad := engine.Options{"ping": {"upload": "true"}}
	s.planPost(t, "/settings", map[string]any{"Language": "zh", "Upload": true, "Defaults": bad}, 400)
	p := s.state.Plans[0]
	p.Params = bad
	s.planPost(t, "/plans", p, 400)
	s.planPost(t, "/run", map[string]any{"Items": []string{"ping"}, "Params": bad}, 400)
	s.planPost(t, "/run", map[string]any{"Items": []string{"ping"}, "Params": engine.Options{"speed": {"spnum": "3"}}}, 400)
	s.planPost(t, "/run", map[string]any{"Items": []string{"speed"}, "Params": map[string]any{"speed": map[string]int{"spnum": 2}}}, 400)
	if err := os.Mkdir("state.tmp", 0700); err != nil {
		t.Fatal(err)
	}
	s.planPost(t, "/settings", map[string]any{"Language": "zh", "Upload": false, "Defaults": engine.Options{"speed": {"spnum": "6"}}}, 500)
	after, _ := json.Marshal(s.state)
	if string(before) != string(after) {
		t.Fatal("rejected request changed state")
	}
	s.assertHistorySaved(t)
}

func TestLegacyParameters(t *testing.T) {
	const legacy = `{"Defaults":{"speed":{"spnum":"8"}},"Plans":[{"ID":"a","Name":"A","Revision":1,"Start":"18:00","End":"22:00","Interval":30,"Items":["speed"]}],"Runs":[{"ID":"3","Steps":[{"Key":"speed"}]}]}`
	s, err := loadState([]byte(legacy))
	if err != nil || s.Plans[0].Params["speed"]["spnum"] != "2" || s.Runs[0].Steps[0].Params != nil {
		t.Fatal(s, err)
	}
	if _, err := loadState([]byte(strings.Replace(legacy, `"8"`, `"0"`, 1))); err == nil {
		t.Fatal("invalid saved defaults")
	}
}

func TestScheduledVariantsAndReports(t *testing.T) {
	s := newTestServer(t)
	if err := s.restore(); err != nil {
		t.Fatal(err)
	}
	// Distinct payloads make accidental re-use of a report directory visible.
	const script = `#!/bin/sh
set -eu
echo "$@"
case "$*" in
  *-speed=true*) name=speed; text='Node 10 Mbps 20 Mbps 3 ms';;
  *-ping=true*) name=ping; text='电信武汉 30 |';;
  *) name=routes; text="$*";;
esac
case "$*" in *-spnum=7*) text='Node 40 Mbps 70 Mbps 3 ms';; esac
printf '{"text":"%s","sections":[{"name":"%s","status":"ok","enabled":true}]}' "$text" "$name" >report.json
`
	s.enginePath = filepath.Join(t.TempDir(), "goecs")
	if err := os.WriteFile(s.enginePath, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	p := schedule.Plan{Name: "First", Items: []string{"nt3", "ping", "speed"}, Start: "18:00", End: "20:00", Interval: 30, Enabled: true,
		Params: engine.Options{"ping": {"ping-scope": "international"}}}
	s.planPost(t, "/plans", p, 200)
	p.Name = "Second"
	p.Params = engine.Options{"nt3": {"nt3-location": "SH"}, "speed": {"spnum": "7"}}
	s.planPost(t, "/plans", p, 200)
	p.Name = "Third"
	p.Items = []string{"nt3", "speed"}
	p.Params = engine.Options{"nt3": {"nt3-location": "SH", "nt3-type": "ipv4"}, "speed": {"dimensions": "mobile,telecom", "metrics": "min,mean"}}
	s.planPost(t, "/plans", p, 200)
	at := time.Date(2026, 12, 24, 18, 0, 0, 0, time.UTC)
	var last int64
	s.scheduleTick(at, time.UTC, &last)
	s.workers.Wait()
	if err := s.restore(); err != nil {
		t.Fatal(err)
	}
	r := s.state.Runs[0]
	if r.Status != "ok" || len(r.Steps) != 6 || len(r.Triggers) != 3 || !slices.Equal(r.Triggers[2].Steps, []int{3, 2}) ||
		r.Triggers[2].SpeedParams["dimensions"] != "telecom,mobile" || r.Triggers[2].SpeedParams["metrics"] != "mean,min" ||
		r.Triggers[0].SpeedParams["metrics"] != "median" || r.Triggers[1].SpeedParams["spnum"] != "7" ||
		!slices.Equal(r.Triggers[1].Steps, []int{3, 4, 5}) || r.Steps[3].Variant != 2 ||
		r.Steps[1].Ping != nil || r.Ping["电信"].P50 != 30 || r.Steps[4].Ping["电信"].P50 != 30 ||
		r.Speed == nil || r.Speed.Download != 20 || r.Steps[5].Speed == nil || r.Steps[5].Speed.Download != 70 {
		t.Fatalf("%+v", r)
	}
	for _, file := range []string{"output.log", "report.json"} {
		for query, want := range map[string]string{"": "-nt3-location=GZ", "&variant=2": "-nt3-location=SH", "&variant=../speed": "", "&variant=1": "", "&variant=3": ""} {
			req := httptest.NewRequest("GET", "/file?id="+r.ID+"&key=nt3&file="+file+query, nil)
			req.Header.Set("X-Goecs", "1")
			w := httptest.NewRecorder()
			s.ServeHTTP(w, req)
			if want == "" && w.Code != 404 || want != "" && (w.Code != 200 || !strings.Contains(w.Body.String(), want)) {
				t.Fatal(file, query, w.Code, w.Body)
			}
		}
	}
	s.cleanupPost(t, `{"Mode":"files","IDs":["`+r.ID+`"],"Confirm":true}`, 200)
	if !s.state.Runs[0].FilesCleared || s.state.Runs[0].Steps[3].Params["nt3-location"] != "SH" {
		t.Fatal("lost snapshot after cleanup")
	}
	s.assertHistorySaved(t)
}
