package server

import (
	"context"
	"encoding/json"
	"errors"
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
	if got := s.cleanupPost(t, `{"IDs":["20","10"],"Mode":"files"}`, 200); got.Count != 2 || got.Files != 6 || got.Bytes != 24 {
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
	preview := s.cleanupPost(t, `{"IDs":["10","20"],"Mode":"runs"}`, 200)
	if preview.Count != 2 || preview.Files != 3 || preview.Bytes != 12 {
		t.Fatal(preview)
	}
	if size := preview.ByID["20"]; size.FileBytes != 0 || size.SummaryBytes == 0 {
		t.Fatal(size)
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

func TestCleanupSizes(t *testing.T) {
	s := historyFixture(t)
	if err := os.WriteFile("10/ping/output.log", []byte("longer log"), 0600); err != nil {
		t.Fatal(err)
	}
	p := s.cleanupPost(t, `{"IDs":["10","20"],"Mode":"runs"}`, 200)
	if len(p.ByID) != 2 || p.Bytes != 30 || p.Files != 6 {
		t.Fatal(p)
	}
	for _, run := range s.state.Runs[1:] {
		b, err := json.Marshal(run)
		if err != nil {
			t.Fatal(err)
		}
		want := runSize{Files: 3, FileBytes: 12, SummaryBytes: int64(len(b))}
		if run.ID == "10" {
			want.FileBytes = 18
		}
		if p.ByID[run.ID] != want {
			t.Fatalf("run %s: got %+v, want %+v", run.ID, p.ByID[run.ID], want)
		}
	}
	s.assertHistorySaved(t)
	// A fresh preview must re-read files, including a missing directory
	// whose entry is still present in the index.
	if err := os.Rename("10", "moved"); err != nil {
		t.Fatal(err)
	}
	again := s.cleanupPost(t, `{"IDs":["10"],"Mode":"runs"}`, 200)
	if again.ByID["10"] != (runSize{SummaryBytes: p.ByID["10"].SummaryBytes}) {
		t.Fatal(again)
	}
	s.cleanupPost(t, `{"IDs":["30"],"Mode":"runs"}`, 409)
	s.cleanupPost(t, `{"IDs":["99"],"Mode":"runs"}`, 409)
	s.assertHistorySaved(t)
}

func TestCleanupPreviewCanceled(t *testing.T) {
	s := historyFixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.previewCleanup(ctx, cleanupRequest{IDs: []string{"20"}, Mode: "runs"}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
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
	s.cleanupPost(t, `{"IDs":["20","10"],"Mode":"runs"}`, 409)
	s.cleanupPost(t, `{"IDs":["20","10"],"Mode":"runs","Confirm":true}`, 409)
	if err := os.Symlink("../other", "20/link"); err != nil {
		t.Fatal(err)
	}
	if got := s.cleanupPost(t, `{"IDs":["20"],"Mode":"files"}`, 200); got.Files != 3 || got.ByID["20"].FileBytes != 12 {
		t.Fatal(got)
	}
	s.cleanupPost(t, `{"IDs":["20"],"Mode":"files","Confirm":true}`, 200)
	if _, err := os.Stat("other/ping/report.json"); err != nil {
		t.Fatal(err)
	}
	s.assertHistorySaved(t)
}
