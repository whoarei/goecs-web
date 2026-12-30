package librespeed

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"goecs-web/internal/password"
)

func fixture(t *testing.T) *window {
	t.Helper()
	s := New(t.Context(), t.TempDir())
	s.disabled = ""
	w := &window{Service: s, id: rand.Text(), secret: rand.Text(), Options: Options{Clients: 2, LimitMiB: 16},
		expires: time.Now().Add(time.Minute), http: &http.Server{}, backend: &backend{dir: t.TempDir()},
		done: make(chan struct{}), sessions: map[string]*session{}, starts: map[netip.Addr][]time.Time{}}
	s.window = w
	t.Cleanup(s.Close)
	return w
}

const testIP = "192.0.2.5:1234"

func request(t *testing.T, w *window, code int, path, ip, token string, cookie *http.Cookie, body string) *httptest.ResponseRecorder {
	t.Helper()
	method := "GET"
	if path == "start" || path == "finish" || path == "cancel" || path == "upload" {
		method = "POST"
	}
	r := httptest.NewRequest(method, "/test/"+path, strings.NewReader(body))
	r.RemoteAddr = ip
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("X-Real-IP", "1.0.1.12")
	r.Header.Set("X-Forwarded-For", "203.0.113.100")
	if cookie != nil {
		r.AddCookie(cookie)
	}
	out := httptest.NewRecorder()
	w.ServeHTTP(out, r)
	if out.Code != code {
		t.Fatalf("%s: got %d, want %d", path, out.Code, code)
	}
	return out
}

func openSession(t *testing.T, w *window, addr string) *http.Cookie {
	t.Helper()
	out := request(t, w, 200, "start", addr, w.secret, nil, "")
	c := out.Result().Cookies()[0]
	if c.Path != "/test/" || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode {
		t.Fatal("unsafe session cookie")
	}
	return c
}

func TestGate(t *testing.T) {
	w := fixture(t)
	request(t, w, 404, "start", testIP, "wrong", nil, "")
	for _, path := range []string{"download", "upload", "ping", "finish", "stats", "backend/garbage", "../state", "speedtest.js"} {
		request(t, w, 404, path, testIP, w.secret, nil, "")
	}
	cookie := openSession(t, w, testIP)
	if w.sessions[cookie.Value].ip.String() != "192.0.2.5" {
		t.Fatal("trusted injected address")
	}
	request(t, w, 409, "start", testIP, w.secret, nil, "")
	request(t, w, 403, "download", "192.0.2.6:42", "", cookie, "")
	openSession(t, w, "192.0.2.6:1234")
	request(t, w, 409, "start", "192.0.2.7:1234", w.secret, nil, "")
	request(t, w, 204, "cancel", testIP, "", cookie, "")
	request(t, w, 403, "finish", testIP, "", cookie, "{}")
	for i := 0; i < 5; i++ {
		c := openSession(t, w, testIP)
		request(t, w, 204, "cancel", testIP, "", c, "")
	}
	request(t, w, 429, "start", testIP, w.secret, nil, "")
	w.expire(time.Now().Add(30 * time.Second))
	if len(w.sessions) != 1 {
		t.Fatal("unrelated client affected")
	}
	if w.change("close", "stale", Options{}) != "changed" {
		t.Fatal("stale close")
	}
	w.change("extend", w.id, Options{Minutes: 15})
	w.expire(time.Now().Add(11 * time.Minute))
	if len(w.starts) > 0 || w.window == nil {
		t.Fatal("rate history or extension")
	}
	w.expire(time.Now().Add(17 * time.Minute))
	if w.window != nil || w.stopped != "expired" {
		t.Fatal("still open")
	}
	request(t, w, 410, "start", testIP, w.secret, nil, "")
}

func TestIPv6RateAndProxy(t *testing.T) {
	w := fixture(t)
	for i := 0; i < 6; i++ {
		addr := "[2001:db8::" + string(rune('1'+i)) + "]:23"
		c := openSession(t, w, addr)
		request(t, w, 204, "cancel", addr, "", c, "")
	}
	request(t, w, 429, "start", "[2001:db8::a]:23", w.secret, nil, "")
	w.cfg.proxy = netip.MustParseAddr("127.0.0.1")
	request(t, w, 404, "start", testIP, w.secret, nil, "")
	c := openSession(t, w, "127.0.0.1:33")
	if !c.Secure || w.sessions[c.Value].ip.String() != "1.0.1.12" {
		t.Fatal("bad trusted proxy handling")
	}
}

func TestValidationReplayAndHistory(t *testing.T) {
	w := fixture(t)
	c := openSession(t, w, testIP)
	const result = `{"Download":50,"Upload":12,"Ping":80,"Jitter":0.4}`
	request(t, w, 400, "finish", testIP, "", c, result+"{}")
	request(t, w, 400, "finish", testIP, "", c, `{"City":"Fake","Download":42}`)
	request(t, w, 422, "finish", testIP, "", c, result)
	if len(w.history.samples) != 0 {
		t.Fatal("accepted result without any traffic")
	}
	c = openSession(t, w, testIP)
	v := w.sessions[c.Value]
	v.sent = 10 * mib
	v.received = 2 * mib
	v.pings = 4
	v.start = time.Now().Add(-15 * time.Second)
	request(t, w, 204, "finish", testIP, "", c, result)
	request(t, w, 403, "finish", testIP, "", c, result)
	b, err := os.ReadFile(w.history.file)
	if err != nil || bytes.Contains(b, []byte("192.0.2.5")) || bytes.Contains(b, []byte(w.secret)) || bytes.Contains(b, []byte(c.Value)) {
		t.Fatal("missing history or private data leaked")
	}
	fresh := New(t.Context(), filepath.Dir(w.history.file))
	st := fresh.snapshot("")
	if st.Open || st.Link != "" || len(st.Samples) != 1 || st.Samples[0].Download != 50 || fresh.snapshot(st.Updated).Samples != nil {
		t.Fatal("persistence")
	}
}

func TestBudgetAcrossStreams(t *testing.T) {
	w := fixture(t)
	c := openSession(t, w, testIP)
	v := w.sessions[c.Value]
	w.used = w.LimitMiB*mib - 6
	io.Copy(io.Discard, w.meter(strings.NewReader("123"), v, &v.sent))
	io.Copy(io.Discard, w.meter(strings.NewReader("1234567890"), v, &v.received))
	if w.window != nil || w.lastBytes != w.LimitMiB*mib || w.stopped != "quota" || v.ctx.Err() == nil {
		t.Fatal("quota did not stop window")
	}
}

func TestBandwidthReservation(t *testing.T) {
	w := fixture(t)
	c := openSession(t, w, testIP)
	got := make(chan func(), 1)
	go func() { got <- w.Reserve(t.Context()) }()
	until := time.Now().Add(2 * time.Second)
	for {
		w.mu.Lock()
		busy := w.busy
		w.mu.Unlock()
		if busy {
			break
		}
		if time.Now().After(until) {
			t.Fatal("no reservation")
		}
		time.Sleep(time.Millisecond)
	}
	request(t, w, 409, "start", "192.0.2.7:1234", w.secret, nil, "")
	select {
	case <-got:
		t.Fatal("overlapping a client")
	default:
	}
	request(t, w, 204, "cancel", testIP, "", c, "")
	select {
	case release := <-got:
		release()
	case <-time.After(2 * time.Second):
		t.Fatal("still waiting")
	}
	openSession(t, w, testIP)
}

func TestConfig(t *testing.T) {
	t.Setenv("SPEEDTEST_PROXY", "")
	t.Setenv("SPEEDTEST_ADDR", "0.0.0.0:8989")
	t.Setenv("SPEEDTEST_URL", "https://example.net")
	t.Setenv("SPEEDTEST_TLS_CERT", "")
	t.Setenv("SPEEDTEST_TLS_KEY", "")
	t.Setenv("WEB_PASSWORD_HASH", "invalid")
	if _, e := settings(); e != "config" {
		t.Fatal("public service without a private dashboard")
	}
	encoded, err := password.Hash([]byte(rand.Text()))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("WEB_PASSWORD_HASH", encoded)
	if _, e := settings(); e != "config" {
		t.Fatal("missing TLS")
	}
	t.Setenv("SPEEDTEST_PROXY", "127.0.0.1")
	if _, e := settings(); e == "config" {
		t.Fatal("trusted proxy rejected")
	}
	t.Setenv("SPEEDTEST_URL", "javascript:alert(1)")
	if _, e := settings(); e != "config" {
		t.Fatal("bad URL")
	}
}

func TestOfflineDatabase(t *testing.T) {
	dir := os.Getenv("TEST_REGION_DIR")
	if dir == "" {
		t.Skip("set TEST_REGION_DIR to directory with both pinned XDB files")
	}
	for ip, want := range map[string]string{"1.0.1.12": "福州市", "2001:250:3c00::1": "深圳市", "127.0.0.1": "", "::1": ""} {
		r := lookup(dir, netip.MustParseAddr(ip))
		if r.City != want || (want != "" && r.ISP == "") {
			t.Errorf("%s: %+v", ip, r)
		}
	}
}

func TestOfficialWindow(t *testing.T) {
	bin := os.Getenv("TEST_LIBRESPEED")
	if bin == "" {
		t.Skip("requires official Linux binary")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s := New(ctx, t.TempDir())
	s.disabled = ""
	s.cfg = config{addr: "127.0.0.1:0", binary: bin}
	defer s.Close()
	admin := func(input any) status {
		body, _ := json.Marshal(input)
		r := httptest.NewRequest("POST", "/librespeed", bytes.NewReader(body))
		out := httptest.NewRecorder()
		s.ServeHTTP(out, r)
		var st status
		if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &st) != nil {
			t.Fatalf("admin HTTP %d", out.Code)
		}
		return st
	}
	for i, open := range []map[string]any{
		{"Action": "open", "Minutes": 1, "LimitMiB": 64, "Clients": 1},
		{"Action": "open", "AutoDuration": true, "LimitMiB": 64, "Clients": 1,
			"Plan": map[string]int{"Count": 100, "IntervalSeconds": 900, "DownloadSeconds": 8, "UploadSeconds": 8}},
	} {
		st := admin(open)
		if !st.Open || st.Link == "" || st.Remaining <= 0 {
			t.Fatal("missing link or expiration")
		}
		if i == 1 && st.Minutes != 26*60 {
			t.Fatalf("automatic window = %d minutes, want 26 hours", st.Minutes)
		}
		s.mu.Lock()
		w := s.window
		s.mu.Unlock()
		if i == 0 {
			admin(map[string]any{"Action": "close", "ID": st.ID})
		} else {
			w.backend.cmd.Process.Kill()
		}
		select {
		case <-w.done:
		case <-time.After(3 * time.Second):
			t.Fatal("window survived shutdown")
		}
		s.mu.Lock()
		if s.window != nil {
			t.Fatal("left open")
		}
		if _, err := net.DialTimeout("unix", filepath.Join(w.backend.dir, "backend.sock"), time.Second); err == nil {
			t.Fatal("orphaned engine")
		}
		s.mu.Unlock()
	}
}

func TestProxyLifetime(t *testing.T) {
	w := fixture(t)
	path := filepath.Join(t.TempDir(), "test.sock")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	w.cfg.gate = path
	peerDone := make(chan struct{})
	go func() {
		defer close(peerDone)
		conn, err := l.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		conn.Write([]byte("1"))
		io.Copy(io.Discard, conn)
	}()
	if err := w.connectGate(); err != nil {
		t.Fatal(err)
	}
	w.Close()
	select {
	case <-peerDone:
	case <-time.After(time.Second):
		t.Fatal("proxy connection survived close")
	}
}
