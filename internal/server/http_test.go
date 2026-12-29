package server

import (
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"goecs-web/internal/schedule"
)

func TestAPI(t *testing.T) {
	s := newTestServer(t)
	t.Setenv("WEB_USERNAME", "")
	t.Setenv("WEB_PASSWORD", "test")
	cookie := loginCookie(t, s)
	for _, tc := range []struct {
		path, body string
		code       int
	}{
		{"/run", `{"Items":["-upload=true"]}`, 400},
		{"/run", `{"Items":["ping","ping"]}`, 400},
		{"/file?id=1&key=..&file=state.json", "", 404},
		{"/state", "", 200},
		{"/librespeed", "", 200},
		{"/librespeed", `{"Action":"bad","Command":"unexpected"}`, 400},
		{"/cleanup", `{"IDs":[],"Mode":"runs","Confirm":true}`, 400},
	} {
		r := httptest.NewRequest("POST", tc.path, strings.NewReader(tc.body))
		if tc.path == "/librespeed" && tc.body == "" {
			r.Method = "GET"
		}
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != 401 {
			t.Fatal(w.Code)
		}
		r.AddCookie(cookie)
		w = httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatal(w.Code)
		}
		r.Header.Set("X-Goecs", "1")
		w = httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != tc.code {
			t.Fatal(tc.path, w.Code)
		}
	}
}

func TestSettings(t *testing.T) {
	s := newTestServer(t)
	var err error
	s.state, err = loadState([]byte(`{"Plan":{"Items":["ping"]},"Runs":[{"ID":"7"}]}`))
	zh := Settings{Language: "zh", TimeZone: schedule.DefaultTimeZone}
	if err != nil || s.state.Settings != zh || s.state.Runs[0].Settings != (Settings{Language: "zh"}) {
		t.Fatal(err, s.state)
	}
	post := func(body string, want int) {
		r := httptest.NewRequest("POST", "/settings", strings.NewReader(body))
		r.Header.Set("X-Goecs", "1")
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatal(w.Code, body)
		}
	}
	post(`{"Language":"fr","Upload":true}`, 400)
	post(`{"Language":"en"}`, 400)
	post(`{"Language":"en","Upload":true,"TimeZone":"Local"}`, 400)
	post(`{"Language":"en","Upload":true,"TimeZone":"Asia/Unknown"}`, 400)
	post(`{"Language":"en","Upload":true,"TimeZone":""}`, 400)
	if s.state.Settings != zh {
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
	if s.state.Settings != zh {
		t.Fatal("rollback failed")
	}
}

func TestEmbeddedAssetsAndNavigation(t *testing.T) {
	s := newTestServer(t)
	var page string
	t.Setenv("WEB_USERNAME", "tester")
	t.Setenv("WEB_PASSWORD", "fixture")
	cookie := loginCookie(t, s)
	for _, path := range []string{"/", "/i18next.min.js", "/i18n.js", "/app.css", "/app.js", "/forms.js", "/parameters.js", "/parameters.css", "/cleanup.js", "/dashboard.js", "/schedules.js", "/calendar.js", "/schedules.css", "/history.js", "/history.css", "/history-data.js", "/bandwidth.js", "/analysis.js", "/analysis.css", "/librespeed.js", "/librespeed.css"} {
		req := httptest.NewRequest("GET", path, nil)
		resp := httptest.NewRecorder()
		s.ServeHTTP(resp, req)
		if path == "/" {
			if resp.Code != 200 || !strings.Contains(resp.Body.String(), `action="/login"`) || strings.Contains(resp.Body.String(), "/app.js") {
				t.Fatal("expected only the login page")
			}
		} else if resp.Code != 401 {
			t.Fatal("asset bypassed authentication", path)
		}
		req.AddCookie(cookie)
		resp = httptest.NewRecorder()
		s.ServeHTTP(resp, req)
		if resp.Code != 200 || resp.Body.Len() == 0 {
			t.Fatal("missing asset", path)
		}
		if path == "/" {
			page = resp.Body.String()
		} else if !strings.Contains(page, "\""+path+"\"") {
			t.Fatal("unreferenced asset", path)
		}
		tp := resp.Header().Get("Content-Type")
		if strings.HasSuffix(path, ".js") && !strings.Contains(tp, "javascript") || strings.HasSuffix(path, ".css") && !strings.Contains(tp, "text/css") {
			t.Fatal("wrong MIME type", path, tp)
		}
	}
	if strings.Count(page, `data-page="history"`) != 1 || strings.Contains(page, "historyList") || strings.Contains(page, "最近测评") {
		t.Fatal("history must have a single sidebar entry")
	}
	if strings.Count(page, `data-page="analysis"`) != 1 {
		t.Fatal("analysis must have a single sidebar entry")
	}
	if strings.Count(page, `data-page="about"`) != 1 {
		t.Fatal("about must have a single sidebar entry")
	}
	for _, repo := range []string{"oneclickvirt/ecs", "whoarei/goecs-web"} {
		if !strings.Contains(page, `href="https://github.com/`+repo+`"`) {
			t.Error("missing GitHub link", repo)
		}
	}
}

func TestLocaleAssets(t *testing.T) {
	s := newTestServer(t)
	t.Setenv("WEB_USERNAME", "tester")
	t.Setenv("WEB_PASSWORD", "fixture")
	cookie := loginCookie(t, s)
	for _, lang := range []string{"zh-CN", "zh-TW", "en", "ja", "ko", "unknown"} {
		req := httptest.NewRequest("GET", "/locales/"+lang+".json", nil)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		if w.Code != 401 {
			t.Fatalf("%s bypassed authentication", lang)
		}
		req.AddCookie(cookie)
		w = httptest.NewRecorder()
		s.ServeHTTP(w, req)
		if lang == "unknown" {
			if w.Code != 404 {
				t.Fatal(w.Code)
			}
			continue
		}
		if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
			t.Fatal(lang, w.Code, w.Header())
		}
	}
}

func TestLocalizedRequestErrors(t *testing.T) {
	s := newTestServer(t)
	if err := s.restore(); err != nil {
		t.Fatal(err)
	}
	s.stop = func() {}
	for _, tc := range []struct {
		path, input, message string
		status               int
	}{
		{"/run", `{"Items":["cpu"]}`, "run_in_progress", 409},
		{"/run", `{"Items":["unknown"]}`, "invalid_run", 400},
		{"/settings", `{"Language":"ja","Upload":false}`, "invalid_settings", 400},
	} {
		req := httptest.NewRequest("POST", tc.path, strings.NewReader(tc.input))
		req.Header.Set("X-Goecs", "1")
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		if w.Code != tc.status || strings.TrimSpace(w.Body.String()) != tc.message {
			t.Errorf("%s got %d %s", tc.path, w.Code, w.Body)
		}
	}
}
