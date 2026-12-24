package server

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunSummaries(t *testing.T) {
	s := newTestServer(t)
	if err := s.restore(); err != nil {
		t.Fatal(err)
	}
	// Emit a report in each step's working directory without running GoECS.
	const script = `#!/bin/sh
set -eu
test -z "${WEB_USERNAME-}${WEB_PASSWORD-}"
cat >report.json <<'EOF'
{
  "text": "电信武汉 40 | 电信上海 9999 |\n成功率: 98%\nNode 90 Mbps 234 Mbps 20 ms",
  "sections": [
    {"name":"ping","status":"ok","enabled":true},
    {"name":"tcp","status":"ok","enabled":true},
    {"name":"speed","status":"ok","enabled":true}
  ]
}
EOF
`
	s.enginePath = filepath.Join(t.TempDir(), "goecs")
	if err := os.WriteFile(s.enginePath, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WEB_USERNAME", "tester")
	t.Setenv("WEB_PASSWORD", "fixture")
	req := httptest.NewRequest("POST", "/run", strings.NewReader(`{"Items":["ping","tcp","speed"]}`))
	req.SetBasicAuth("tester", "fixture")
	req.Header.Set("X-Goecs", "1")
	resp := httptest.NewRecorder()
	s.ServeHTTP(resp, req)
	if resp.Code != 200 {
		t.Fatal(resp.Code, resp.Body)
	}
	s.workers.Wait()

	// Check what a fresh server sees, including the serialized report fields.
	restarted := &server{}
	if err := restarted.restore(); err != nil {
		t.Fatal(err)
	}
	if len(restarted.state.Runs) != 1 {
		t.Fatal(restarted.state.Runs)
	}
	r := restarted.state.Runs[0]
	if r.Status != "ok" || r.Source != "手动" || len(r.Steps) != 3 ||
		r.Ping["电信"].P50 != 40 || r.Ping["电信"].Missing != 1 || r.Success != "98%" ||
		r.Speed == nil || r.Speed.Download != 234 || r.Speed.Upload != 90 {
		t.Fatalf("incorrect summary: %+v", r)
	}
}
