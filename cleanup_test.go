package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
)

func cleanupFixture(t *testing.T) {
	t.Helper()
	t.Chdir(t.TempDir())
	t.Setenv("WEB_PASSWORD", "")
	before := state
	oldUndo := undo
	undo = nil
	t.Cleanup(func() { state, undo = before, oldUndo })
	state = State{
		Settings: Settings{Language: "en", TimeZone: defaultTimeZone},
		Plans:    []Plan{{ID: "original", Name: "Evening", Revision: 1, Items: []string{"ping"}, Enabled: true, Start: "18:00", End: "23:59", Interval: 30}},
		Runs: []*Run{
			{ID: "30", Status: "running"},
			{ID: "20", Status: "ok", Success: "98%", Ping: map[string]Stats{"电信": {Count: 2, P50: 40}}},
			{ID: "10", Status: "interrupted"},
		},
	}
	for _, r := range state.Runs {
		r.Settings = state.Settings
		if err := os.MkdirAll(r.ID+"/ping", 0700); err != nil {
			t.Fatal(err)
		}
		for _, f := range []string{"report.json", "output.log", "goecs.txt"} {
			if err := os.WriteFile(r.ID+"/ping/"+f, []byte("abcd"), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := save(); err != nil {
		t.Fatal(err)
	}
}

func cleanupPost(t *testing.T, body string, want int) cleanupPreview {
	t.Helper()
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/cleanup", strings.NewReader(body))
	r.Header.Set("X-Goecs", "1")
	handler(w, r)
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
func assertHistorySaved(t *testing.T) {
	t.Helper()
	b, err := os.ReadFile("state.json")
	if err != nil {
		t.Fatal(err)
	}
	got, err := loadState(b)
	if err != nil || !reflect.DeepEqual(got, state) {
		t.Fatalf("state mismatch: %v %v", err, got)
	}
}
func TestCleanupFilesThenRuns(t *testing.T) {
	cleanupFixture(t)
	before := state
	if got := cleanupPost(t, `{"IDs":["20","10"],"Mode":"files"}`, 200); got != (cleanupPreview{2, 6, 24}) {
		t.Fatal(got)
	}
	if _, err := os.Stat("20/ping/report.json"); err != nil {
		t.Fatal(err)
	}
	assertHistorySaved(t)
	cleanupPost(t, `{"IDs":["20"],"Mode":"files","Confirm":true}`, 200)
	if _, err := os.Stat("20"); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	r := state.Runs[1]
	if !r.FilesCleared || r.Success != "98%" || r.Ping["电信"].P50 != 40 {
		t.Fatal(r)
	}
	assertHistorySaved(t)
	cleanupPost(t, `{"IDs":["20"],"Mode":"files","Confirm":true}`, 409)
	if got := cleanupPost(t, `{"IDs":["10","20"],"Mode":"runs"}`, 200); got != (cleanupPreview{2, 3, 12}) {
		t.Fatal(got)
	}
	// Simulate a newly completed run after the preview.
	state.Runs[0].Status = "ok"
	cleanupPost(t, `{"IDs":["10","20"],"Mode":"runs","Confirm":true}`, 200)
	if len(state.Runs) != 1 || state.Runs[0] != before.Runs[0] || !reflect.DeepEqual(state.Plans, before.Plans) || state.Settings != before.Settings {
		t.Fatal(state)
	}
	if _, err := os.Stat("10"); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if _, err := os.Stat("30/ping/goecs.txt"); err != nil {
		t.Fatal(err)
	}
	assertHistorySaved(t)
	cleanupPost(t, `{"IDs":["30"],"Mode":"runs","Confirm":true}`, 200)
	if len(state.Runs) != 0 {
		t.Fatal("expected empty history")
	}
	assertHistorySaved(t)
}

func TestCleanupRejectsInvalidSelections(t *testing.T) {
	cleanupFixture(t)
	for _, ids := range []string{`[]`, `["20","20"]`, `["../20"]`, `["state.json"]`, `["-1"]`, `["020"]`, `[""]`, `[20]`} {
		cleanupPost(t, `{"IDs":`+ids+`,"Mode":"runs","Confirm":true}`, 400)
	}
	cleanupPost(t, `{"IDs":["20"],"Mode":"all","Confirm":true}`, 400)
	cleanupPost(t, `{"IDs":["20"],"Mode":"runs","Confirm":true}{}`, 400)
	cleanupPost(t, `{"IDs":["20","30"],"Mode":"runs","Confirm":true}`, 409)
	cleanupPost(t, `{"IDs":["20","99"],"Mode":"files","Confirm":true}`, 409)
	if err := os.Mkdir("state.tmp", 0700); err != nil {
		t.Fatal(err)
	}
	cleanupPost(t, `{"IDs":["20"],"Mode":"runs","Confirm":true}`, 500)
	for _, id := range []string{"10", "20", "30"} {
		if _, err := os.Stat(id + "/ping/output.log"); err != nil {
			t.Fatal(err)
		}
	}
	assertHistorySaved(t)
}

func TestCleanupDirectoryBoundary(t *testing.T) {
	cleanupFixture(t)
	if err := os.Rename("10", "other"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("other", "10"); err != nil {
		t.Fatal(err)
	}
	cleanupPost(t, `{"IDs":["20","10"],"Mode":"runs","Confirm":true}`, 409)
	if err := os.Symlink("../other", "20/link"); err != nil {
		t.Fatal(err)
	}
	if got := cleanupPost(t, `{"IDs":["20"],"Mode":"files"}`, 200); got.Files != 3 {
		t.Fatal(got)
	}
	cleanupPost(t, `{"IDs":["20"],"Mode":"files","Confirm":true}`, 200)
	if _, err := os.Stat("other/ping/report.json"); err != nil {
		t.Fatal(err)
	}
	assertHistorySaved(t)
}
