package main

import (
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestPlan(t *testing.T) {
	p := Plan{[]string{"ping", "tcp"}, "18:00", "23:59", 30, true}
	if !p.valid() {
		t.Fatal(p)
	}
	for _, c := range []struct {
		when string
		ok   bool
	}{{"09:30", false}, {"10:00", true}, {"10:05", false}, {"15:30", true}, {"15:59", false}} {
		d, _ := time.Parse("15:04", c.when)
		if p.due(d) != c.ok {
			t.Fatal(c.when)
		}
	}
	p.Interval = 0
	if p.valid() {
		t.Fatal("zero interval")
	}
}
func TestFlags(t *testing.T) {
	for _, key := range modules {
		f := flags(key)
		if !slices.Contains(f, "-upload=false") {
			t.Fatal("upload")
		}
		for _, k := range modules {
			if slices.Contains(f, "-"+k+"=true") != (k == key) {
				t.Fatal(k)
			}
		}
	}
}
func TestPing(t *testing.T) {
	a := pingStats("电信武汉 40 | 电信上海 9999 | 电信广东 12 |\n联通北京 9999 | 移动北京 0 |")
	if a["电信"] != (Stats{2, 1, 12, 40}) || a["联通"].Missing != 1 || a["移动"].Count != 1 {
		t.Fatal(a)
	}
}
func TestAPI(t *testing.T) {
	t.Setenv("WEB_PASSWORD", "test")
	for _, tc := range []struct {
		path, body string
		code       int
	}{
		{"/run", `{"Items":["-upload=true"]}`, 400},
		{"/run", `{"Items":["ping","ping"]}`, 400},
		{"/file?id=1&key=..&file=state.json", "", 404},
		{"/state", "", 200},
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
