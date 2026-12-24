package server

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
)

func (s *server) cleanupPost(t *testing.T, body string, want int) cleanupPreview {
	t.Helper()
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/cleanup", strings.NewReader(body))
	r.Header.Set("X-Goecs", "1")
	s.ServeHTTP(w, r)
	if w.Code != want {
		t.Fatalf("%s: got %d %s", body, w.Code, w.Body)
	}
	var p cleanupPreview
	if want == 200 {
		if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func TestCleanupFilesThenRuns(t *testing.T) {
	s := historyFixture(t)
	before := s.state
	if got := s.cleanupPost(t, `{"IDs":["20","10"],"Mode":"files"}`, 200); got != (cleanupPreview{2, 6, 24}) {
		t.Fatal(got)
	}
	if _, err := os.Stat("20/ping/report.json"); err != nil {
		t.Fatal(err)
	}
	s.assertHistorySaved(t)
	s.cleanupPost(t, `{"IDs":["20"],"Mode":"files","Confirm":true}`, 200)
	if _, err := os.Stat("20"); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	r := s.state.Runs[1]
	if !r.FilesCleared || r.Success != "98%" || r.Ping["电信"].P50 != 40 {
		t.Fatal(r)
	}
	s.assertHistorySaved(t)
	s.cleanupPost(t, `{"IDs":["20"],"Mode":"files","Confirm":true}`, 409)
	if got := s.cleanupPost(t, `{"IDs":["10","20"],"Mode":"runs"}`, 200); got != (cleanupPreview{2, 3, 12}) {
		t.Fatal(got)
	}
	// Simulate a newly completed run after the preview.
	s.state.Runs[0].Status = "ok"
	s.cleanupPost(t, `{"IDs":["10","20"],"Mode":"runs","Confirm":true}`, 200)
	if len(s.state.Runs) != 1 || s.state.Runs[0] != before.Runs[0] || !reflect.DeepEqual(s.state.Plans, before.Plans) || s.state.Settings != before.Settings {
		t.Fatal(s.state)
	}
	if _, err := os.Stat("10"); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if _, err := os.Stat("30/ping/goecs.txt"); err != nil {
		t.Fatal(err)
	}
	s.assertHistorySaved(t)
	s.cleanupPost(t, `{"IDs":["30"],"Mode":"runs","Confirm":true}`, 200)
	if len(s.state.Runs) != 0 {
		t.Fatal("expected empty history")
	}
	s.assertHistorySaved(t)
}

func TestCleanupRejectsInvalidSelections(t *testing.T) {
	s := historyFixture(t)
	for _, ids := range []string{`[]`, `["20","20"]`, `["../20"]`, `["state.json"]`, `["-1"]`, `["020"]`, `[""]`, `[20]`} {
		s.cleanupPost(t, `{"IDs":`+ids+`,"Mode":"runs","Confirm":true}`, 400)
	}
	s.cleanupPost(t, `{"IDs":["20"],"Mode":"all","Confirm":true}`, 400)
	s.cleanupPost(t, `{"IDs":["20"],"Mode":"runs","Confirm":true}{}`, 400)
	s.cleanupPost(t, `{"IDs":["20","30"],"Mode":"runs","Confirm":true}`, 409)
	s.cleanupPost(t, `{"IDs":["20","99"],"Mode":"files","Confirm":true}`, 409)
	if err := os.Mkdir("state.tmp", 0700); err != nil {
		t.Fatal(err)
	}
	s.cleanupPost(t, `{"IDs":["20"],"Mode":"runs","Confirm":true}`, 500)
	for _, id := range []string{"10", "20", "30"} {
		if _, err := os.Stat(id + "/ping/output.log"); err != nil {
			t.Fatal(err)
		}
	}
	s.assertHistorySaved(t)
}

func TestCleanupDirectoryBoundary(t *testing.T) {
	s := historyFixture(t)
	if err := os.Rename("10", "other"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("other", "10"); err != nil {
		t.Fatal(err)
	}
	s.cleanupPost(t, `{"IDs":["20","10"],"Mode":"runs","Confirm":true}`, 409)
	if err := os.Symlink("../other", "20/link"); err != nil {
		t.Fatal(err)
	}
	if got := s.cleanupPost(t, `{"IDs":["20"],"Mode":"files"}`, 200); got.Files != 3 {
		t.Fatal(got)
	}
	s.cleanupPost(t, `{"IDs":["20"],"Mode":"files","Confirm":true}`, 200)
	if _, err := os.Stat("other/ping/report.json"); err != nil {
		t.Fatal(err)
	}
	s.assertHistorySaved(t)
}
