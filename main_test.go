package main

import (
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestPlan(t *testing.T) {
	p := Plan{Items: []string{"ping", "tcp"}, Start: "18:00", End: "23:59", Interval: 30, Enabled: true}
	zone, err := loadZone(defaultTimeZone)
	if err != nil {
		t.Fatal(err)
	}
	if !p.valid() {
		t.Fatal(p)
	}
	for _, c := range []struct {
		when string
		ok   bool
	}{{"09:30", false}, {"10:00", true}, {"10:05", false}, {"15:30", true}, {"15:59", false}} {
		d, _ := time.Parse("2006-01-02 15:04", "2026-12-20 "+c.when)
		if p.due(d, zone) != c.ok {
			t.Fatal(c.when)
		}
	}
	p.Interval = 0
	if p.valid() {
		t.Fatal("zero interval")
	}
}

func TestOvernightPlan(t *testing.T) {
	zone, err := loadZone(defaultTimeZone)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		start, end string
		interval   int
		want       []string
	}{
		{"23:50", "01:10", 20, []string{"23:50", "00:10", "00:30", "00:50"}},
		{"23:30", "01:00", 30, []string{"23:30", "00:00", "00:30"}},
		{"23:00", "00:00", 30, []string{"23:00", "23:30"}},
		{"22:55", "00:01", 90, []string{"22:55"}},
		{"18:00", "02:00", 30, []string{"18:00", "18:30", "19:00", "19:30", "20:00", "20:30", "21:00", "21:30", "22:00", "22:30", "23:00", "23:30", "00:00", "00:30", "01:00", "01:30"}},
	} {
		p := Plan{Items: []string{"ping"}, Start: tc.start, End: tc.end, Interval: tc.interval, Enabled: true}
		if !p.valid() {
			t.Fatal(p)
		}
		// Cover the full day across both midnight and a year boundary.
		noon := time.Date(2026, 12, 31, 12, 0, 0, 0, zone).UTC()
		var got []string
		for i := 0; i < 1440; i++ {
			at := noon.Add(time.Duration(i) * time.Minute)
			if p.due(at, zone) {
				got = append(got, at.In(zone).Format("15:04"))
			}
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%+v got %v, want %v", p, got, tc.want)
		}
	}
}

func TestOvernightPlanAPI(t *testing.T) {
	cleanupFixture(t)
	post := func(end string, code int) {
		body := `{"Items":["ping"],"Start":"23:50","End":"` + end + `","Interval":20,"Enabled":true,"TimeZone":"Asia/Shanghai"}`
		r := httptest.NewRequest("POST", "/plan", strings.NewReader(body))
		r.Header.Set("X-Goecs", "1")
		w := httptest.NewRecorder()
		handler(w, r)
		if w.Code != code {
			t.Fatalf("end %s: %d %s", end, w.Code, w.Body)
		}
	}
	post("01:10", 200)
	post("23:50", 400)
	post("24:00", 400)
	if state.Plans[0].End != "01:10" {
		t.Fatal(state.Plans[0])
	}
	assertHistorySaved(t)
}

func TestContinuousSchedule(t *testing.T) {
	zone, err := loadZone("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	first := time.Date(2026, 12, 31, 23, 50, 0, 0, zone)
	p := Plan{Items: []string{"ping"}, Start: "23:50", End: "23:50", DurationMinutes: 48 * 60, Interval: 17, Enabled: true}
	p.anchor(Plan{}, first)
	if !p.valid() || p.StartDate != "2026-12-31" {
		t.Fatal(p)
	}
	for m := -1; m <= 3*dayMinutes; m++ {
		at := first.Add(time.Duration(m) * time.Minute).UTC()
		due, expired := p.timing(at, zone)
		if due != (m >= 0 && m < 2*dayMinutes && m%17 == 0) || expired != (m >= 2*dayMinutes) {
			t.Fatalf("minute %d due=%v expired=%v", m, due, expired)
		}
	}
	// The same end clock can represent a full day, several days or no end.
	p.DurationMinutes = dayMinutes
	if due, expired := p.timing(first.Add(24*time.Hour), zone); due || !expired {
		t.Fatal("24h end must be exclusive")
	}
	p.DurationMinutes = dayMinutes + 1
	if p.valid() {
		t.Fatal("accepted inconsistent end")
	}
	p.End = "23:51"
	if !p.valid() {
		t.Fatal("24 hours and 1 minute")
	}
	p.Unlimited = true
	p.End = ""
	p.DurationMinutes = 0
	if !p.valid() {
		t.Fatal("unlimited schedule")
	}
	if due, expired := p.timing(first.Add(17*365*24*time.Hour), zone); !due || expired {
		t.Fatal("stopped unlimited schedule")
	}
	p.anchor(Plan{}, first.Add(time.Minute))
	if p.StartDate != "2027-01-01" || p.due(first, zone) {
		t.Fatal("missed start must roll forward", p)
	}
}

func TestLongPlanPersistence(t *testing.T) {
	cleanupFixture(t)
	post := func(body string, want int) {
		r := httptest.NewRequest("POST", "/plan", strings.NewReader(body))
		r.Header.Set("X-Goecs", "1")
		w := httptest.NewRecorder()
		handler(w, r)
		if w.Code != want {
			t.Fatal(w.Code, w.Body)
		}
	}
	const body = `{"Items":["ping"],"Start":"20:00","End":"02:30","Interval":15,"Enabled":true,"DurationMinutes":3270}`
	post(body, 200)
	if state.Plans[0].DurationMinutes != 3270 || state.Plans[0].StartDate == "" {
		t.Fatal(state.Plans[0])
	}
	assertHistorySaved(t)
	state.Plans[0].StartDate = "2025-01-01"
	post(body, 200)
	if state.Plans[0].StartDate != "2025-01-01" {
		t.Fatal("restarted an existing window")
	}
	post(`{"Items":["ping"],"Start":"20:00","End":"20:00","Interval":15,"Enabled":true,"DurationMinutes":-1}`, 400)
	post(`{"Items":["ping"],"Start":"20:00","Interval":15,"Enabled":true,"Unlimited":true}`, 200)
	if !state.Plans[0].Unlimited || !state.Plans[0].Enabled || state.Plans[0].End != "" {
		t.Fatal(state.Plans[0])
	}
	assertHistorySaved(t)
}

func TestDisabledWindowPersistsAfterSave(t *testing.T) {
	cleanupFixture(t)
	body := `{"Items":["ping","tcp","backtrace"],"Start":"18:00","End":"23:59","Interval":30,"Enabled":false}`
	r := httptest.NewRequest("POST", "/plan", strings.NewReader(body))
	r.Header.Set("X-Goecs", "1")
	w := httptest.NewRecorder()
	handler(w, r)
	if w.Code != 200 || !state.Plans[0].Configured || state.Plans[0].Enabled || state.Plans[0].Start != "18:00" || state.Plans[0].End != "23:59" {
		t.Fatal(w.Code, state.Plans[0])
	}
	assertHistorySaved(t)
}

func TestZoneScheduling(t *testing.T) {
	for _, c := range []struct {
		zone, utc, start, end string
		due                   bool
	}{
		{"Asia/Shanghai", "2026-01-01T16:15Z", "00:15", "01:00", true},
		{"UTC", "2026-01-01T16:15Z", "00:15", "01:00", false},
		{"Asia/Kathmandu", "2026-01-01T18:15Z", "00:00", "01:00", true},
		{"America/New_York", "2026-01-01T23:00Z", "18:00", "18:30", true},
		{"America/New_York", "2026-07-01T23:00Z", "18:00", "18:30", false},
		{"America/New_York", "2026-07-01T22:00Z", "18:00", "18:30", true},
		// Spring skips 02:00, autumn has two distinct 01:30 instants.
		{"America/New_York", "2026-03-08T07:00Z", "02:00", "03:00", false},
		{"America/New_York", "2026-11-01T05:30Z", "01:30", "02:00", true},
		{"America/New_York", "2026-11-01T06:30Z", "01:30", "02:00", true},
		{"America/New_York", "2026-11-01T06:30Z", "23:30", "02:00", true},
		{"America/New_York", "2026-03-08T07:00Z", "23:30", "03:00", false},
	} {
		zone, err := loadZone(c.zone)
		if err != nil {
			t.Fatal(err)
		}
		now, err := time.Parse("2006-01-02T15:04Z", c.utc)
		if err != nil {
			t.Fatal(err)
		}
		p := Plan{Start: c.start, End: c.end, Interval: 30, Enabled: true}
		if p.due(now, zone) != c.due {
			t.Errorf("unexpected result: %+v", c)
		}
	}
}
func TestFlags(t *testing.T) {
	for _, key := range modules {
		f := flags(key, Settings{Language: "zh"})
		if !slices.Contains(f, "-upload=false") {
			t.Fatal("upload")
		}
		en := flags(key, Settings{Language: "en", Upload: true})
		china := key == "ping" || key == "backtrace" || key == "nt3"
		if !slices.Contains(f, "-lang=zh") || !slices.Contains(en, "-upload=true") || slices.Contains(en, "-lang=en") == china {
			t.Fatal(key, en)
		}
		for _, k := range modules {
			if slices.Contains(f, "-"+k+"=true") != (k == key) {
				t.Fatal(k)
			}
		}
	}
}
func TestSettings(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("WEB_PASSWORD", "")
	before := state
	defer func() { state = before }()
	var err error
	state, err = loadState([]byte(`{"Plan":{"Items":["ping"]},"Runs":[{"ID":"7"}]}`))
	zh := Settings{Language: "zh", TimeZone: defaultTimeZone}
	if err != nil || state.Settings != zh || state.Runs[0].Settings != (Settings{Language: "zh"}) {
		t.Fatal(err, state)
	}
	post := func(body string, want int) {
		r := httptest.NewRequest("POST", "/settings", strings.NewReader(body))
		r.Header.Set("X-Goecs", "1")
		w := httptest.NewRecorder()
		handler(w, r)
		if w.Code != want {
			t.Fatal(w.Code, body)
		}
	}
	post(`{"Language":"fr","Upload":true}`, 400)
	post(`{"Language":"en"}`, 400)
	post(`{"Language":"en","Upload":true,"TimeZone":"Local"}`, 400)
	post(`{"Language":"en","Upload":true,"TimeZone":"Asia/Unknown"}`, 400)
	post(`{"Language":"en","Upload":true,"TimeZone":""}`, 400)
	if state.Settings != zh {
		t.Fatal("invalid zone changed settings")
	}
	post(`{"Language":"zh","Upload":false,"TimeZone":"Europe/London"}`, 200)
	post(`{"Language":"en","Upload":true}`, 200)
	b, err := os.ReadFile("state.json")
	if err != nil {
		t.Fatal(err)
	}
	got, err := loadState(b)
	if err != nil || got.Settings != (Settings{Language: "en", Upload: true, TimeZone: "Europe/London"}) || got.Runs[0].Settings != (Settings{Language: "zh"}) || got.Plans[0].Items[0] != "ping" {
		t.Fatal(err, got)
	}
	post(`{"Language":"zh","Upload":false,"TimeZone":"Asia/Shanghai"}`, 200)
	if err = os.Mkdir("state.tmp", 0700); err != nil {
		t.Fatal(err)
	}
	post(`{"Language":"en","Upload":true,"TimeZone":"UTC"}`, 500)
	if state.Settings != zh {
		t.Fatal("rollback failed")
	}
}
func TestPlanUpdatesSharedZone(t *testing.T) {
	cleanupFixture(t)
	post := func(name string, want int) {
		r := httptest.NewRequest("POST", "/plan", strings.NewReader(`{"Items":["cpu"],"Start":"17:00","End":"21:00","Interval":15,"Enabled":true,"TimeZone":"`+name+`"}`))
		r.Header.Set("X-Goecs", "1")
		w := httptest.NewRecorder()
		handler(w, r)
		if w.Code != want {
			t.Fatal(w.Code, w.Body)
		}
	}
	post("../UTC", 400)
	if state.Plans[0].Start != "18:00" {
		t.Fatal("invalid request changed plan")
	}
	post("America/New_York", 200)
	if state.Settings.TimeZone != "America/New_York" || state.Plans[0].Start != "17:00" || state.Settings.Language != "en" || state.Runs[0].Settings.TimeZone != defaultTimeZone {
		t.Fatal(state)
	}
	assertHistorySaved(t)
	if err := os.Mkdir("state.tmp", 0700); err != nil {
		t.Fatal(err)
	}
	post("UTC", 500)
	assertHistorySaved(t)
}
func TestPing(t *testing.T) {
	a := pingStats("电信武汉 40 | 电信上海 9999 | 电信广东 12 |\n联通北京 9999 | 移动北京 0 |")
	if a["电信"] != (Stats{2, 1, 12, 40}) || a["联通"].Missing != 1 || a["移动"].Count != 1 {
		t.Fatal(a)
	}
}
func TestAPI(t *testing.T) {
	t.Setenv("WEB_USERNAME", "")
	t.Setenv("WEB_PASSWORD", "test")
	for _, tc := range []struct {
		path, body string
		code       int
	}{
		{"/run", `{"Items":["-upload=true"]}`, 400},
		{"/run", `{"Items":["ping","ping"]}`, 400},
		{"/file?id=1&key=..&file=state.json", "", 404},
		{"/state", "", 200},
		{"/cleanup", `{"IDs":[],"Mode":"runs","Confirm":true}`, 400},
	} {
		r := httptest.NewRequest("POST", tc.path, strings.NewReader(tc.body))
		w := httptest.NewRecorder()
		handler(w, r)
		if w.Code != 401 {
			t.Fatal(w.Code)
		}
		r.SetBasicAuth("admin", "test")
		w = httptest.NewRecorder()
		handler(w, r)
		if w.Code != 403 {
			t.Fatal(w.Code)
		}
		r.Header.Set("X-Goecs", "1")
		w = httptest.NewRecorder()
		handler(w, r)
		if w.Code != tc.code {
			t.Fatal(tc.path, w.Code)
		}
	}
}

func TestWebAddress(t *testing.T) {
	t.Setenv("WEB_USERNAME", "")
	t.Setenv("WEB_PASSWORD", strings.Repeat("x", 16))
	for _, tc := range []struct{ host, port, legacy, want string }{
		{"", "", "", "127.0.0.1:8787"},
		{"", "9876", "", "127.0.0.1:9876"},
		{"127.0.0.2", "", "", "127.0.0.2:8787"},
		{"::1", "9876", "", "[::1]:9876"},
		{"", "", "0.0.0.0:8787", "0.0.0.0:8787"},
		{"127.0.0.1", "9898", "0.0.0.0:8787", "127.0.0.1:9898"},
		{"http://localhost", "", "", ""},
		{"", "0", "", ""},
		{"", "65536", "", ""},
		{"", "bad", "", ""},
	} {
		t.Setenv("WEB_HOST", tc.host)
		t.Setenv("WEB_PORT", tc.port)
		t.Setenv("WEB_ADDR", tc.legacy)
		got, err := listenAddress()
		if got != tc.want || (err != nil) != (tc.want == "") {
			t.Errorf("%+v: %s %v", tc, got, err)
		}
	}
	t.Setenv("WEB_PORT", "8787")
	t.Setenv("WEB_HOST", "0.0.0.0")
	t.Setenv("WEB_PASSWORD", "short")
	if _, err := listenAddress(); err == nil {
		t.Fatal("accepted a short password on all interfaces")
	}
	t.Setenv("WEB_HOST", "127.0.0.1")
	t.Setenv("WEB_PASSWORD", "")
	if _, err := listenAddress(); err == nil {
		t.Fatal("accepted an empty configured password")
	}
}

func TestWebUsername(t *testing.T) {
	t.Setenv("WEB_USERNAME", "operator")
	t.Setenv("WEB_PASSWORD", strings.Repeat("x", 20))
	for _, name := range []string{"admin", "operator"} {
		r := httptest.NewRequest("GET", "/", nil)
		r.SetBasicAuth(name, os.Getenv("WEB_PASSWORD"))
		w := httptest.NewRecorder()
		handler(w, r)
		if (name == "admin" && w.Code != 401) || (name == "operator" && w.Code != 200) {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
	t.Setenv("WEB_USERNAME", "invalid:name")
	if _, err := listenAddress(); err == nil {
		t.Fatal("accepted colon in username")
	}
}
