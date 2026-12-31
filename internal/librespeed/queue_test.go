package librespeed

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"goecs-web/internal/speedtestproto"
)

func queuedWindow(t *testing.T) *window {
	w := fixture(t)
	w.Clients = 1
	w.AutoQueue = true
	w.LimitMiB = 500
	w.cfg.origin = "https://speed.example.test:22222"
	w.Plan = speedtestproto.Plan{Count: 2, IntervalSeconds: 20, DownloadSeconds: 4, UploadSeconds: 4}
	w.expires = time.Now().Add(10 * time.Minute)
	return w
}
func control(t *testing.T, w *window, ip, op, auth string, code int) (speedtestproto.Reply, *http.Cookie) {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, "/test/"+op, nil)
	r.RemoteAddr = ip
	r.Header.Set("Authorization", "Bearer "+auth)
	r.Header.Set("X-Goecs-Test", "web")
	res := httptest.NewRecorder()
	w.ServeHTTP(res, r)
	if res.Code != code {
		t.Fatalf("%s got %d want %d", op, res.Code, code)
	}
	var result speedtestproto.Reply
	if code == 202 || code == 200 {
		if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
	}
	cookies := res.Result().Cookies()
	if code == 200 {
		if len(cookies) != 1 || result.Profile == nil || !result.Profile.Valid() {
			t.Fatal("missing session/profile")
		}
		return result, cookies[0]
	}
	if len(cookies) != 0 {
		t.Fatal("premature session")
	}
	return result, nil
}
func register(t *testing.T, w *window) *agent {
	t.Helper()
	a := &agent{device: device{ID: rand.Text(), State: "downloaded", Name: "test", Platform: "linux"}, code: rand.Text()}
	w.agents = append(w.agents, a)
	old := a.code
	r := httptest.NewRequest("POST", "/test/enroll", nil)
	r.Header.Set("Authorization", "Bearer "+old)
	out := httptest.NewRecorder()
	w.ServeHTTP(out, r)
	var e speedtestproto.Enrollment
	if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &e) != nil || len(e.Key) < 20 || a.key != e.Key || old == a.key || e.ID != a.ID || e.Plan.Count != 2 {
		t.Fatal("plan exchange failed")
	}
	control(t, w, testIP, "enroll", old, 404)
	control(t, w, testIP, "start", e.Key, 404)
	return a
}
func TestQueueFIFOAndCancellation(t *testing.T) {
	w := queuedWindow(t)
	ip2, ip3 := "192.0.2.6:1234", "192.0.2.7:1234"
	_, running := control(t, w, testIP, "start", w.secret, 200)
	a, _ := control(t, w, ip2, "start", w.secret, 202)
	b, _ := control(t, w, ip3, "start", w.secret, 202)
	if a.Position != 1 || b.Position != 2 || a.Ticket == b.Ticket || len(w.sessions) != 1 || len(w.starts) != 1 {
		t.Fatal("unexpected queue")
	}
	control(t, w, testIP, "next", a.Ticket, 410)
	request(t, w, 204, "cancel", testIP, "", running, "")
	control(t, w, ip2, "next", a.Ticket, 202)
	w.readyAt = time.Time{}
	control(t, w, ip3, "next", b.Ticket, 202)
	control(t, w, testIP, "start", w.secret, 202)
	_, live := control(t, w, ip2, "next", a.Ticket, 200)
	control(t, w, ip2, "next", a.Ticket, 410)
	control(t, w, ip3, "leave", b.Ticket, 204)
	if len(w.queue) != 1 {
		t.Fatal("queue cancellation")
	}
	w.expire(time.Now().Add(queueTTL + time.Second))
	if len(w.queue) != 0 || w.sessions[live.Value] == nil {
		t.Fatal("abandoned waiter")
	}
}
func TestQueueWaitsForHostAndSurvivesSameNAT(t *testing.T) {
	w := queuedWindow(t)
	release := w.Reserve(context.Background())
	a, _ := control(t, w, testIP, "start", w.secret, 202)
	if len(w.sessions) != 0 || len(w.starts) != 0 {
		t.Fatal("queue used a slot")
	}
	release()
	control(t, w, testIP, "next", a.Ticket, 200)
	w.Clients = 2
	control(t, w, testIP, "start", w.secret, 202)
	if len(w.sessions) != 1 {
		t.Fatal("multiple sessions at same address")
	}
}
func TestManagedAdmissionAndQuotas(t *testing.T) {
	w := queuedWindow(t)
	future := time.Now().Add(time.Minute)
	w.Plan.StartAt = &future
	a := register(t, w)
	key := a.key
	state, _ := control(t, w, testIP, "next", key, 202)
	if state.State != "waiting" || a.Started != 0 {
		t.Fatal("early start")
	}
	past := time.Now().Add(-time.Second)
	a.NextAt = &past
	first, c := control(t, w, testIP, "next", key, 200)
	if first.Attempt != 1 || a.Started != 1 {
		t.Fatal("not granted")
	}
	control(t, w, testIP, "next", key, 409)
	v := w.sessions[c.Value]
	v.pings = 8
	v.start = time.Now().Add(-9 * time.Second)
	v.received = 3 * mib
	v.sent = 10 * mib
	request(t, w, 204, "finish", testIP, "", c, `{"Download":40,"Upload":8,"Ping":10,"Jitter":2}`)
	control(t, w, testIP, "next", key, 202)
	if a.Completed != 1 || a.State != "waiting" {
		t.Fatal("overlap or status")
	}
	if _, p := w.manage("rename", a.ID, "Home", "", false); p != "" {
		t.Fatal(p)
	}
	st := w.snapshot("")
	if len(st.Samples) != 1 || st.Samples[0].ClientName != "Home" || st.Samples[0].Platform != "linux" || st.Samples[0].Algorithm != speedtestproto.Algorithm {
		t.Fatal("sample metadata")
	}
	b, _ := os.ReadFile(w.history.file)
	data, _ := json.Marshal(st)
	for _, v := range [][]byte{b, data} {
		if bytes.Contains(v, []byte(key)) || bytes.Contains(v, []byte(c.Value)) || bytes.Contains(v, []byte("192.0.2.5")) {
			t.Fatal("private material leaked")
		}
	}
	a.NextAt = &past
	w.readyAt = time.Time{}
	last, c := control(t, w, testIP, "next", key, 200)
	if last.Attempt != 2 {
		t.Fatal("missing second slot")
	}
	request(t, w, 204, "cancel", testIP, "", c, "")
	control(t, w, testIP, "next", key, 410)
	if a.State != "partial" || a.Started != 2 || a.Completed != 1 {
		t.Fatal("cancelled round reused")
	}
}
func TestRevokeQueuedAndRunning(t *testing.T) {
	w := queuedWindow(t)
	a, b := register(t, w), register(t, w)
	key1, key2 := a.key, b.key
	_, active := control(t, w, testIP, "next", key1, 200)
	second, _ := control(t, w, testIP, "next", key2, 202)
	if second.State != "queued" || b.Started != 0 {
		t.Fatal("queue counted as a run")
	}
	if _, p := w.manage("revoke", b.ID, "", "", false); p != "" {
		t.Fatal(p)
	}
	control(t, w, testIP, "next", key2, 410)
	if len(w.queue) > 0 || len(w.sessions) != 1 {
		t.Fatal("unexpected collateral stop")
	}
	v := w.sessions[active.Value]
	w.manage("revoke", a.ID, "", "", false)
	if v.ctx.Err() == nil || len(w.sessions) != 0 || a.State != "stopped" {
		t.Fatal("revoke did not interrupt")
	}
	request(t, w, 403, "download", testIP, "", active, "")
	control(t, w, testIP, "next", key1, 410)
}
func TestValidatePlan(t *testing.T) {
	w := queuedWindow(t)
	now := time.Now()
	for _, modify := range []func(*Options){
		func(o *Options) { o.Plan.DownloadSeconds = 1 },
		func(o *Options) { o.Plan.Count = 0 },
		func(o *Options) { o.Plan.UploadSeconds = 100 },
		func(o *Options) { o.Plan.IntervalSeconds = 2 },
		func(o *Options) { o.Plan.Network = "bad\nroute" },
		func(o *Options) { o.Plan.Count = 8 },
		func(o *Options) { o.Plan.IntervalSeconds = 60; o.Minutes = 1 },
		func(o *Options) { future := now.Add(48 * time.Hour); o.Plan.StartAt = &future },
	} {
		o := w.Options
		modify(&o)
		if preparePlan(&o, now) == "" {
			t.Fatal("invalid plan accepted")
		}
	}
	if err := preparePlan(&w.Options, now); err != "" {
		t.Fatal(err)
	}
}

func TestPlanDuration(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		name            string
		count, interval int
		wait            time.Duration
		hours           int
	}{
		{"single", 1, 900, 0, 1},
		{"hundred tests", 100, 900, 0, 26},
		{"exactly 30 minutes spare", 2, 1778, 0, 1},
		{"one second short", 2, 1779, 0, 2},
		{"scheduled start", 2, 1778, time.Millisecond, 2},
		{"just started", 2, 1779, -time.Second, 2},
		{"longest plan", 1000, 86400, 24 * time.Hour, 24001},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := speedtestproto.Plan{Count: tc.count, IntervalSeconds: tc.interval, DownloadSeconds: 8, UploadSeconds: 8}
			if tc.wait != 0 {
				start := now.Add(tc.wait)
				p.StartAt = &start
			}
			opt := Options{AutoDuration: true, Plan: p}
			if problem := preparePlan(&opt, now); problem != "" || opt.Minutes != tc.hours*60 {
				t.Fatalf("got %d minutes, %q, want %d hours", opt.Minutes, problem, tc.hours)
			}
		})
	}
}

func TestManualPlanDuration(t *testing.T) {
	now := time.Now()
	opt := Options{Plan: speedtestproto.Plan{Count: 100, IntervalSeconds: 900, DownloadSeconds: 8, UploadSeconds: 8}}
	if problem := preparePlan(&opt, now); problem != "" || opt.Minutes != 0 {
		t.Fatal("unlimited window changed")
	}
	opt.Minutes = 1440
	if problem := preparePlan(&opt, now); problem != "shortWindow" {
		t.Fatalf("expected shortWindow, got %q", problem)
	}
	opt.Plan.Count = 96
	if problem := preparePlan(&opt, now); problem != "" || opt.Minutes != 1440 {
		t.Fatal("manual window should not add setup time")
	}
}

func TestBackgroundCommandIsOptIn(t *testing.T) {
	for _, platform := range []string{"linux", "windows"} {
		if !canBootstrap("https://speed.example.test", platform) {
			t.Skip("requires client bundles")
		}
		for _, bg := range []bool{false, true} {
			cmd := command("https://speed.example.test", platform, rand.Text(), bg)
			if strings.Contains(cmd, "@MODE@") || !strings.Contains(cmd, "--join") || strings.Contains(cmd, "--background") != bg || strings.Contains(cmd, "--autostart") {
				t.Fatal("unexpected launcher mode")
			}
		}
	}
}

func TestCommandOneUseAndIsolation(t *testing.T) {
	w := queuedWindow(t)
	for _, bad := range []string{"http://example.com", "https://example.org'bad", "https://a/$HOME", "https://example.test;id"} {
		if canBootstrap(bad, "linux") {
			t.Fatal("unsafe origin")
		}
	}
	if !canBootstrap(w.cfg.origin, "linux") {
		t.Skip("sh build-clients.sh enables binary tests")
	}
	cmd, problem := w.manage("issue", "", "example';$name", "linux", false)
	if problem != "" || cmd == "" || strings.ContainsAny(cmd, "\r\n") || strings.Contains(cmd, "$name") || strings.Contains(cmd, w.secret) {
		t.Fatal("bad template")
	}
	a := w.agents[0]
	code := a.code
	if !strings.Contains(cmd, programs()["linux-amd64"].hash) || strings.Contains(cmd, "@CODE@") || !strings.Contains(cmd, code) {
		t.Fatal("command pin")
	}
	control(t, w, testIP, "enroll", code, 404)
	request(t, w, 404, "client/linux-amd64", testIP, "", nil, "")
	request(t, w, 404, "client/windows-amd64", testIP, code, nil, "")
	dl := request(t, w, 200, "client/linux-amd64", testIP, code, nil, "")
	if int64(dl.Body.Len()) != w.used || w.used != programs()["linux-amd64"].size {
		t.Fatal("download budget")
	}
	request(t, w, 404, "client/linux-amd64", testIP, code, nil, "")
	st, _ := json.Marshal(w.snapshot(""))
	if bytes.Contains(st, []byte(code)) {
		t.Fatal("leaked one-use credential")
	}
	w.expires = time.Now().Add(time.Hour)
	w.expire(time.Now().Add(11 * time.Minute))
	control(t, w, testIP, "enroll", code, 404)
	if a.State != "expired" {
		t.Fatal("code failed to expire")
	}
}
func readProgress(t *testing.T, w *window, key string) speedtestproto.Progress {
	t.Helper()
	r := httptest.NewRequest("POST", "/test/progress", nil)
	r.Header.Set("Authorization", "Bearer "+key)
	out := httptest.NewRecorder()
	w.ServeHTTP(out, r)
	var p speedtestproto.Progress
	if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &p) != nil || bytes.Contains(out.Body.Bytes(), []byte(key)) {
		t.Fatalf("invalid progress response, HTTP %d", out.Code)
	}
	return p
}

func TestResumeWithoutHeartbeat(t *testing.T) {
	w := queuedWindow(t)
	w.expires = time.Now().Add(26 * time.Hour)
	a := register(t, w)
	key := a.key
	control(t, w, testIP, "progress", w.secret, 410)
	w.busy = true
	control(t, w, testIP, "next", key, 202)
	w.expire(time.Now().Add(queueTTL + time.Second))
	if a.State != "waiting" || len(w.queue) != 0 {
		t.Fatal("stale queue slot retained")
	}
	control(t, w, testIP, "next", key, 202)
	control(t, w, testIP, "leave", key, 204)
	if len(w.queue) != 0 || a.State != "waiting" {
		t.Fatal("pause failed to release queue slot")
	}
	w.busy = false
	_, c := control(t, w, testIP, "next", key, 200)
	v := w.sessions[c.Value]
	v.pings, v.sent, v.received = 8, 8*mib, 2*mib
	v.start = time.Now().Add(-10 * time.Second)
	request(t, w, 204, "finish", testIP, "", c, `{"Download":36,"Upload":4,"Ping":122,"Jitter":3.5}`)
	control(t, w, testIP, "leave", key, 204)
	w.expire(time.Now().Add(18 * time.Hour))
	p := readProgress(t, w, key)
	if p.ID != a.ID || p.Started != 1 || p.Completed != 1 || p.Bytes != 10*mib || p.Last == nil || p.Last.Download != 36 || p.NextAt == nil || !p.ExpiresAt.Equal(w.expires) {
		t.Fatal("progress not retained")
	}
	w.readyAt, a.NextAt = time.Time{}, nil
	ip := "192.0.2.15:3210"
	last, c := control(t, w, ip, "next", key, 200)
	if last.Attempt != 2 {
		t.Fatal("lost position")
	}
	request(t, w, 204, "cancel", ip, "", c, "")
	if p = readProgress(t, w, key); p.State != "partial" || p.Started != 2 || p.Completed != 1 {
		t.Fatal("terminal status not available")
	}
	control(t, w, ip, "next", key, 410)
	w.manage("revoke", a.ID, "", "", false)
	control(t, w, ip, "progress", key, 410)
}

func TestLateEnrollmentAndLocalWait(t *testing.T) {
	w := queuedWindow(t)
	w.expires = time.Now().Add(time.Minute)
	w.Plan.IntervalSeconds = 3600
	future := time.Now().Add(30 * time.Minute)
	w.Plan.StartAt = &future
	if canBootstrap(w.cfg.origin, "linux") {
		if _, problem := w.manage("issue", "", "", "linux", false); problem != "" {
			t.Fatal(problem)
		}
	}
	a := register(t, w)
	r, _ := control(t, w, testIP, "next", a.key, 202)
	if r.State != "waiting" || r.WaitMS < 1700000 || a.Started != 0 {
		t.Fatal("unexpected heartbeat or grant")
	}
	key := a.key
	w.expire(w.expires)
	control(t, w, testIP, "progress", key, 410)
}

func TestQueueAddressChangeRejoinsAtTail(t *testing.T) {
	w := queuedWindow(t)
	a, b := register(t, w), register(t, w)
	w.busy = true
	control(t, w, testIP, "next", a.key, 202)
	control(t, w, "192.0.2.7:1234", "next", b.key, 202)
	r, _ := control(t, w, "192.0.2.8:1234", "next", a.key, 202)
	if len(w.queue) != 2 || r.Position != 2 || w.queue[0].owner != b || w.queue[1].owner != a {
		t.Fatal("a changed source must not inherit the old position")
	}
}

func TestPhaseLimitAndNoQueue(t *testing.T) {
	w := queuedWindow(t)
	w.AutoQueue = false
	a := register(t, w)
	_, c := control(t, w, testIP, "next", a.key, 200)
	control(t, w, testIP, "start", w.secret, 409)
	if len(w.queue) > 0 {
		t.Fatal("queued while disabled")
	}
	v := w.sessions[c.Value]
	now := time.Now()
	end := w.transferDeadline(v, "/test/download", now)
	if end.Sub(now) != 7*time.Second || !w.transferDeadline(v, "/test/download", now.Add(3*time.Second)).Equal(end) {
		t.Fatal("new streams can extend the plan")
	}
	v.downloadUntil = now.Add(-time.Second)
	request(t, w, 410, "download", testIP, "", c, "")
	if !v.uploadUntil.IsZero() {
		t.Fatal("upload budget was used by download")
	}
}

func TestPendingQueueStopsAtWindowExpiry(t *testing.T) {
	w := queuedWindow(t)
	a := register(t, w)
	key := a.key
	w.busy = true
	control(t, w, testIP, "next", key, 202)
	w.expires = time.Now().Add(-time.Second)
	control(t, w, testIP, "next", key, 410)
	if w.Service.window != nil || w.stopped != "expired" {
		t.Fatal("left a queued window active")
	}
}

func TestLostAdmissionAndFinishResponses(t *testing.T) {
	w := queuedWindow(t)
	a := register(t, w)
	claim := rand.Text()
	const data = `{"Download":36,"Upload":4,"Ping":122,"Jitter":3.5}`
	send := func(op, nonce, body string, cookie *http.Cookie, code int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("POST", "/test/"+op, strings.NewReader(body))
		r.RemoteAddr = testIP
		r.Header.Set("X-Goecs-Claim", nonce)
		if op == "next" {
			r.Header.Set("Authorization", "Bearer "+a.key)
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		out := httptest.NewRecorder()
		w.ServeHTTP(out, r)
		if out.Code != code {
			t.Fatalf("%s: HTTP %d, expected %d", op, out.Code, code)
		}
		return out
	}
	first := send("next", claim, "", nil, 200).Result().Cookies()[0]
	retry := send("next", claim, "", nil, 200).Result().Cookies()[0]
	if first.Value != retry.Value || a.Started != 1 || len(w.sessions) != 1 {
		t.Fatal("double grant")
	}
	send("next", rand.Text(), "", nil, 409)
	live := w.sessions[first.Value]
	live.pings = 8
	live.sent = 8 * mib
	live.received = 2 * mib
	live.start = time.Now().Add(-10 * time.Second)
	send("next", claim, "", nil, 409)
	send("finish", claim, data, first, 204)
	send("finish", claim, data, first, 204)
	send("finish", rand.Text(), data, first, 403)
	send("finish", claim, "{}", first, 409)
	if len(w.history.samples) != 1 || a.Completed != 1 || len(w.sessions) != 0 {
		t.Fatal("duplicate sample")
	}
	w.expire(time.Now().Add(46 * time.Second))
	send("finish", claim, data, first, 403)
}
