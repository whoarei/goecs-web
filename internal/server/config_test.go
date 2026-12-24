package server

import (
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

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
	s := newTestServer(t)
	t.Setenv("WEB_USERNAME", "operator")
	t.Setenv("WEB_PASSWORD", strings.Repeat("x", 20))
	for _, name := range []string{"admin", "operator"} {
		r := httptest.NewRequest("GET", "/", nil)
		r.SetBasicAuth(name, os.Getenv("WEB_PASSWORD"))
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if (name == "admin" && w.Code != 401) || (name == "operator" && w.Code != 200) {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
	t.Setenv("WEB_USERNAME", "invalid:name")
	if _, err := listenAddress(); err == nil {
		t.Fatal("accepted colon in username")
	}
}
