package server

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func loginRequest(s *server, username, password string, remember bool, prior *http.Cookie) *httptest.ResponseRecorder {
	form := url.Values{"username": {username}, "password": {password}}
	if remember {
		form.Set("remember", "1")
	}
	r := httptest.NewRequest("POST", "/login", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if prior != nil {
		r.AddCookie(prior)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

func loginCookie(t *testing.T, s *server) *http.Cookie {
	t.Helper()
	w := loginRequest(s, loginName(), os.Getenv("WEB_PASSWORD"), true, nil)
	cookies := w.Result().Cookies()
	if w.Code != 303 || w.Header().Get("Location") != "/" || len(cookies) != 1 {
		t.Fatalf("login failed: %d", w.Code)
	}
	return cookies[0]
}

func sessionRequest(s *server, method, path string, c *http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	r.Header.Set("X-Goecs", "1")
	if c != nil {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

func TestFormLogin(t *testing.T) {
	s := newTestServer(t)
	if strings.Contains(sessionRequest(s, "GET", "/", nil).Body.String(), `action="/logout"`) {
		t.Fatal("logout offered in local password-free mode")
	}
	t.Setenv("WEB_USERNAME", "operator")
	t.Setenv("WEB_PASSWORD", "fixture + %= & ")
	for _, path := range []string{"/", "/login"} {
		w := sessionRequest(s, "GET", path, nil)
		if w.Code != 200 || w.Header().Get("WWW-Authenticate") != "" || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("unexpected login headers")
		}
		for _, text := range []string{`method="post" action="/login"`, `autocomplete="username"`, `autocomplete="current-password"`, `value="1" checked`, "保持登录 30 天", "</html>"} {
			if !strings.Contains(w.Body.String(), text) {
				t.Fatal("login page missing", text)
			}
		}
	}
	w := loginRequest(s, loginName(), "wrong-secret", false, nil)
	if w.Code != 401 || w.Header().Get("WWW-Authenticate") != "" || w.Header().Get("Set-Cookie") != "" ||
		strings.Contains(w.Body.String(), "wrong-secret") || strings.Contains(w.Body.String(), `value="1" checked`) ||
		!strings.Contains(w.Body.String(), `role="alert"`) {
		t.Fatal("invalid credentials or remember setting mishandled")
	}
	for _, path := range []string{"/state", "/app.js", "/file?id=1&key=basic&file=report.json", "/librespeed", "/.goecs-sessions"} {
		req := httptest.NewRequest("GET", path, nil)
		req.SetBasicAuth(loginName(), os.Getenv("WEB_PASSWORD"))
		req.Header.Set("X-Goecs", "1")
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		if w.Code != 401 || w.Header().Get("WWW-Authenticate") != "" {
			t.Fatal("Basic authentication still active", path)
		}
	}
	c := loginCookie(t, s)
	if !c.HttpOnly || c.Path != "/" || c.Domain != "" || c.SameSite != http.SameSiteLaxMode || c.Secure ||
		c.MaxAge != 30*86400 || time.Until(c.Expires) < sessionTTL-5*time.Second || time.Until(c.Expires) > sessionTTL {
		t.Fatal("invalid persistent cookie")
	}
	page := sessionRequest(s, "GET", "/", c)
	if page.Code != 200 || !strings.Contains(page.Body.String(), `method="post" action="/logout"`) {
		t.Fatal("logout missing")
	}
	if code := sessionRequest(s, "GET", "/.goecs-sessions", c).Code; code != 404 && code != 405 {
		t.Fatal("session store exposed")
	}
}

func TestSessionRestartExpiryAndLogout(t *testing.T) {
	s := newTestServer(t)
	t.Setenv("WEB_PASSWORD", "private-fixture")
	first, second := loginCookie(t, s), loginCookie(t, s)
	stored, err := os.ReadFile(sessionFile)
	if err != nil || bytes.Contains(stored, []byte(first.Value)) || bytes.Contains(stored, []byte(os.Getenv("WEB_PASSWORD"))) {
		t.Fatal("invalid session persistence")
	}
	if info, err := os.Stat(sessionFile); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("session store must be private")
	}
	s = &server{}
	if err := s.sessions.load(); err != nil {
		t.Fatal(err)
	}
	check := func(c *http.Cookie, want int) {
		t.Helper()
		w := sessionRequest(s, "GET", "/state", c)
		if w.Code != want || w.Header().Get("Set-Cookie") != "" {
			t.Fatalf("state got %d, expected %d with no renewal", w.Code, want)
		}
	}
	check(first, 200)
	key := sessionKey(httptest.NewRequest("GET", "/", nil), first.Value)
	if !s.sessions.valid(key, first.Expires.Add(-time.Second)) || s.sessions.valid(key, first.Expires) {
		t.Fatal("deadline must be absolute and exclusive")
	}
	check(&http.Cookie{Name: first.Name, Value: first.Value + "x"}, 401)
	t.Setenv("WEB_PASSWORD", "new-fixture")
	check(first, 401)
	t.Setenv("WEB_PASSWORD", "private-fixture")
	if sessionRequest(s, "GET", "/logout", first).Code != 405 {
		t.Fatal("logout must require POST")
	}
	check(first, 200)
	w := sessionRequest(s, "POST", "/logout", first)
	cookies := w.Result().Cookies()
	if w.Code != 303 || len(cookies) != 1 || cookies[0].MaxAge >= 0 {
		t.Fatal("cookie not expired")
	}
	check(first, 401)
	check(second, 200)
	s = &server{}
	if err := s.sessions.load(); err != nil {
		t.Fatal(err)
	}
	check(first, 401)
	w = loginRequest(s, loginName(), os.Getenv("WEB_PASSWORD"), false, second)
	replacement := w.Result().Cookies()[0]
	if replacement.MaxAge != 0 || !replacement.Expires.IsZero() || replacement.Value == second.Value {
		t.Fatal("expected a rotated browser-session cookie")
	}
	check(second, 401)
	check(replacement, 200)
}

func TestSessionOriginAndTransport(t *testing.T) {
	s := newTestServer(t)
	t.Setenv("WEB_USERNAME", "operator")
	t.Setenv("WEB_PASSWORD", "test")
	h := http.NewCrossOriginProtection().Handler(s)
	for _, path := range []string{"/login", "/logout"} {
		r := httptest.NewRequest("POST", path, nil)
		r.Header.Set("Origin", "https://other.example")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 403 || len(w.Result().Cookies()) != 0 {
			t.Fatal("cross-origin request accepted", path)
		}
	}
	for _, target := range []string{"https://example.com/login", "/login"} {
		r := httptest.NewRequest("POST", target, strings.NewReader("username=operator&password=test&remember=1"))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Origin", "https://example.com")
		if r.TLS == nil {
			r.Header.Set("X-Forwarded-Proto", "https")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		cookies := w.Result().Cookies()
		if w.Code != 303 || len(cookies) != 1 || !cookies[0].Secure || cookies[0].Name != "__Host-goecs_session" {
			t.Fatal("HTTPS login did not set a host-only secure cookie")
		}
		if sessionRequest(s, "GET", "https://example.com/state", cookies[0]).Code != 200 ||
			sessionRequest(s, "GET", "https://other.example/state", cookies[0]).Code != 401 {
			t.Fatal("wrong host scope")
		}
	}
	for _, r := range []*http.Request{
		httptest.NewRequest("POST", "/login?username=operator&password=test", nil),
		httptest.NewRequest("POST", "/login", strings.NewReader("username=operator&password=test&pad="+strings.Repeat("a", 8192))),
	} {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if (w.Code != 400 && w.Code != 401) || len(w.Result().Cookies()) != 0 {
			t.Fatal("invalid login request accepted")
		}
	}
}

func TestFailedSessionUpdate(t *testing.T) {
	s := newTestServer(t)
	t.Setenv("WEB_PASSWORD", "fixture")
	c := loginCookie(t, s)
	if err := os.Mkdir(sessionFile+".tmp", 0700); err != nil {
		t.Fatal(err)
	}
	w := sessionRequest(s, "POST", "/logout", c)
	if w.Code != 500 || w.Header().Get("Set-Cookie") != "" || sessionRequest(s, "GET", "/state", c).Code != 200 {
		t.Fatal("failed write changed the active session or reported success")
	}
}
