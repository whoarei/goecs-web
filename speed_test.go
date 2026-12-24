package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestSpeedStats(t *testing.T) {
	got := speedStats(`位置              上传速度   下载速度    延迟    丢包率
 Speedtest.net     0.00 Mbps   0.00 Mbps   1000.00 ms  100%
 电信Shanghai      101.30 Mbps  631.00 Mbps  10.50 ms    N/A
 Mobile Beijing    200.00 Mbps  240.00 Mbps  13.00 ms    1%
 | 网络峰值带宽 | > 631.00Mbps |
 invalid 5.00 Mbps N/A 10.00 ms`)
	if got == nil || got.Download != 435.50 || got.Upload != 150.65 || len(got.Nodes) != 2 {
		t.Fatalf("unexpected bandwidth summary: %+v", got)
	}
	if got.Nodes["Mobile Beijing"] != (SpeedPoint{Upload: 200, Download: 240}) {
		t.Fatal(got.Nodes)
	}
	odd := speedStats("Location Upload Speed Download Speed Latency PacketLoss\r\nA 0 Mbps 120 Mbps 20 ms\r\nB 12 Mbps 100 Mbps N/A\nC 11 Mbps 200 Mbps 5 ms")
	if odd == nil || odd.Download != 120 || odd.Upload != 11 || len(odd.Nodes) != 3 {
		t.Fatal(odd)
	}
	if speedStats("A 0.00 Mbps 0.00 Mbps 120 ms\n | Network | 32 Mbps | 3 Mbps |\nB -1.0 Mbps 10.00 Mbps 15 ms") != nil {
		t.Fatal("invalid rows produced measured values")
	}
}

func TestBackfillAndRetainSpeed(t *testing.T) {
	cleanupFixture(t)
	r := state.Runs[1]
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
	cleanupPost(t, `{"IDs":["20"],"Mode":"files","Confirm":true}`, 200)
	if _, err := os.Stat(report); !os.IsNotExist(err) {
		t.Fatal("cleanup left speed files")
	}
	backfillSpeed(state.Runs[1])
	if !reflect.DeepEqual(expected, state.Runs[1].Speed) {
		t.Fatal("historical speed summary lost")
	}
	assertHistorySaved(t)
}

func TestEmbeddedAssetsAndHistory(t *testing.T) {
	t.Setenv("WEB_USERNAME", "tester")
	t.Setenv("WEB_PASSWORD", "fixture")
	for _, path := range []string{"/", "/schedules.js", "/schedules.css", "/history.js", "/history.css"} {
		req := httptest.NewRequest("GET", path, nil)
		resp := httptest.NewRecorder()
		handler(resp, req)
		if resp.Code != 401 {
			t.Fatal("asset bypassed authentication", path)
		}
		req.SetBasicAuth("tester", "fixture")
		resp = httptest.NewRecorder()
		handler(resp, req)
		if resp.Code != 200 || resp.Body.Len() == 0 {
			t.Fatal("missing asset", path)
		}
		tp := resp.Header().Get("Content-Type")
		if strings.HasSuffix(path, ".js") && !strings.Contains(tp, "javascript") || strings.HasSuffix(path, ".css") && !strings.Contains(tp, "text/css") {
			t.Fatal("wrong MIME type", path, tp)
		}
	}
	s := string(page)
	if strings.Count(s, `data-page="history"`) != 1 || strings.Contains(s, "historyList") || strings.Contains(s, "最近测评") {
		t.Fatal("history must have a single sidebar entry")
	}
}
