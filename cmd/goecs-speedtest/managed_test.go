package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"goecs-web/internal/speedtestproto"
)

func localTestPlan(t *testing.T, origin string) (*profile, string) {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("XDG_DATA_HOME", tmp)
	t.Setenv("LOCALAPPDATA", tmp)
	u, err := url.Parse(origin + "/test/")
	if err != nil {
		t.Fatal(err)
	}
	key := rand.Text()
	p, err := installProfile(u, speedtestproto.Enrollment{
		Progress: speedtestproto.Progress{ID: rand.Text(), Name: "test", State: "waiting", Now: time.Now()},
		Key:      key, Plan: speedtestproto.Plan{Count: 100, IntervalSeconds: 900, DownloadSeconds: 8, UploadSeconds: 8},
	})
	if err != nil {
		t.Fatal(err)
	}
	return p, key
}

func TestInstallationIsPrivateAndExclusive(t *testing.T) {
	p, key := localTestPlan(t, "https://speed.example.test")
	reopened, err := findProfile(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	got, err := reopened.key()
	if err != nil || got != key {
		t.Fatal("failed to reopen credential")
	}
	for _, name := range []string{p.dir, p.accessPath(), filepath.Join(p.dir, "plan.json"), p.executable()} {
		fi, err := os.Stat(name)
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS != "windows" && fi.Mode().Perm()&0077 != 0 {
			t.Fatal("group or world access")
		}
	}
	raw, _ := os.ReadFile(filepath.Join(p.dir, "plan.json"))
	if bytes.Contains(raw, []byte(key)) {
		t.Fatal("credential in metadata")
	}
	raw, _ = os.ReadFile(p.accessPath())
	if runtime.GOOS == "windows" && bytes.Contains(raw, []byte(key)) {
		t.Fatal("unencrypted credential")
	}
	reopened.Origin = "https://other.example"
	if _, err = reopened.key(); err == nil {
		t.Fatal("credential followed changed origin")
	}
	lock, err := p.lock()
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if _, err = reopened.lock(); !errors.Is(err, errRunning) {
		t.Fatal("duplicate runner")
	}
	if err = p.setNetwork(""); !errors.Is(err, errRunning) {
		t.Fatal("racing network edit")
	}
	if err = p.pause(); err != nil || !p.paused() {
		t.Fatal("pause was not persisted")
	}
}

func TestReconnectScheduleAndTerminalErrors(t *testing.T) {
	p, _ := localTestPlan(t, "https://speed.example.test")
	synctest.Test(t, func(t *testing.T) {
		times := []int{0, 3, 8, 18, 48, 108, 168}
		i := 0
		start := time.Now()
		err := p.retry(t.Context(), false, "test", func(*tester) error {
			if i >= len(times) || time.Since(start) != time.Duration(times[i])*time.Second {
				t.Fatal("bad retry time", time.Since(start))
			}
			i++
			if i < len(times) {
				return transportFailure
			}
			return nil
		})
		if err != nil || i != len(times) {
			t.Fatal(err)
		}
		for _, terminal := range []error{invalidInvite, errors.New("certificate")} {
			calls := 0
			err = p.retry(t.Context(), false, "test", func(*tester) error { calls++; return terminal })
			if calls != 1 || !errors.Is(err, terminal) {
				t.Fatal("retried terminal error")
			}
		}
		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(time.Second, cancel)
		if err = p.retry(ctx, false, "test", func(*tester) error { return limited }); !errors.Is(err, context.Canceled) {
			t.Fatal("pause ignored")
		}
		p.Now, p.Updated = time.Now(), time.Now()
		end := time.Now().Add(7 * time.Second)
		p.ExpiresAt = &end
		err = p.retry(t.Context(), false, "test", func(*tester) error { return networkUnavailable })
		if err == nil || time.Now() != end {
			t.Fatal("did not stop retrying at expiration")
		}
	})
}

func TestResumeUsesServerPositionAndDoesNotReplayTransfer(t *testing.T) {
	var requests, granted, pings atomic.Int32
	var p *profile
	var key string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/test/progress":
			if r.Header.Get("Authorization") != "Bearer "+key {
				t.Error("bad credential")
			}
			n := requests.Add(1)
			if n > 2 {
				w.WriteHeader(410)
				return
			}
			json.NewEncoder(w).Encode(speedtestproto.Progress{ID: p.ID, Name: "resumed", State: "waiting", Started: 8 + int(granted.Load()), Completed: 8, Now: time.Now()})
		case "/test/next":
			if granted.Add(1) != 1 || r.Header.Get("X-Goecs-Claim") == "" {
				t.Error("duplicate or untracked admission")
			}
			http.SetCookie(w, &http.Cookie{Name: "ls_session", Value: rand.Text(), Path: "/test/"})
			settings := speedtestproto.Settings(8, 8)
			json.NewEncoder(w).Encode(speedtestproto.Reply{State: "running", Attempt: 9, Algorithm: speedtestproto.Algorithm, Profile: &settings})
		case "/test/ping":
			pings.Add(1)
			w.WriteHeader(503)
		case "/test/cancel":
			w.WriteHeader(204)
		default:
			t.Error("unexpected request")
			w.WriteHeader(410)
		}
	}))
	defer srv.Close()
	p, key = localTestPlan(t, srv.URL)
	if err := p.resume(t.Context(), true, true, false); err != nil {
		t.Fatal(err)
	}
	if p.Started != 9 || p.Completed != 8 || granted.Load() != 1 || pings.Load() != 1 {
		t.Fatal("incorrect attempt accounting")
	}
	if _, err := p.key(); err != nil {
		t.Fatal("pause revoked credential")
	}
	if err := p.resume(t.Context(), false, true, false); !errors.Is(err, invalidInvite) {
		t.Fatal("revocation ignored", err)
	}
	if _, err := os.Stat(p.accessPath()); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("credential not removed")
	}
	if !p.finished() {
		t.Fatal("termination not saved")
	}
}

func TestNoPollDuringWait(t *testing.T) {
	var calls atomic.Int32
	synced := make(chan struct{}, 1)
	var id string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/test/progress" || calls.Add(1) > 1 {
			t.Error("unexpected grant, heartbeat or release")
			w.WriteHeader(410)
			return
		}
		now := time.Now()
		next := now.Add(time.Hour)
		json.NewEncoder(w).Encode(speedtestproto.Progress{ID: id, State: "waiting", NextAt: &next, Now: now})
		synced <- struct{}{}
	}))
	defer srv.Close()
	p, _ := localTestPlan(t, srv.URL)
	id = p.ID
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- p.resume(ctx, false, true, false) }()
	select {
	case <-synced:
	case <-time.After(3 * time.Second):
		t.Fatal("sync missing")
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatal("unexpected polling")
	}
	if _, err := p.key(); err != nil {
		t.Fatal(err)
	}
}

type testTransport func(*http.Request) (*http.Response, error)

func (fn testTransport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func TestWaitingReplySleepsForWholeInterval(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		u, _ := url.Parse("https://speed.example.test/test/")
		probe, err := newTester(u, "", false)
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		calls := 0
		probe.client.Transport = testTransport(func(req *http.Request) (*http.Response, error) {
			calls++
			if calls == 1 {
				return &http.Response{StatusCode: 202, Body: io.NopCloser(strings.NewReader(`{"State":"waiting","WaitMS":900000}`))}, nil
			}
			if time.Since(start) != 15*time.Minute {
				t.Fatal("polled before the next round")
			}
			return &http.Response{StatusCode: 410, Body: http.NoBody}, nil
		})
		if _, err = probe.acquire(t.Context(), rand.Text(), false, 0); !errors.Is(err, invalidInvite) || calls != 2 {
			t.Fatal("unexpected polling", err, calls)
		}
	})
}

func TestLocalClockAndNetworkSelection(t *testing.T) {
	p, _ := localTestPlan(t, "https://speed.example.test")
	p.Now = p.Updated.Add(2 * time.Hour)
	next := p.Now.Add(15 * time.Minute)
	end := p.Now.Add(3 * time.Minute)
	p.NextAt, p.ExpiresAt = &next, &end
	if p.next().Sub(p.Updated) != 3*time.Minute {
		t.Fatal("ignored earlier expiry")
	}
	end = p.Now.Add(time.Hour)
	if p.next().Sub(p.Updated) != 15*time.Minute {
		t.Fatal("incorrect clock conversion")
	}
	p.Network = "127.0.0.1"
	p.Plan.Network = "nonexistent-adapter-for-goecs-test"
	if _, err := p.tester(false); !errors.Is(err, networkUnavailable) {
		t.Fatal("fell back to an unintended network")
	}
	if err := p.setNetwork("127.0.0.1"); err == nil {
		t.Fatal("overrode server-selected network")
	}
}

func TestDiagnosticsAndLogRetention(t *testing.T) {
	p, key := localTestPlan(t, "https://speed.example.test")
	for _, failure := range []error{&net.DNSError{}, io.ErrUnexpectedEOF, context.DeadlineExceeded} {
		err := netFailure(&url.Error{Op: "POST", URL: "https://example.org/#" + key, Err: failure})
		if !errors.Is(err, transportFailure) || strings.Contains(err.Error(), key) {
			t.Fatal("unsafe diagnostic")
		}
		p.log(err.Error())
	}
	past := filepath.Join(p.dir, "2020-01-01.log")
	if err := os.WriteFile(past, nil, 0600); err != nil {
		t.Fatal(err)
	}
	p.pruneLogs(time.Now())
	if _, err := os.Stat(past); !os.IsNotExist(err) {
		t.Fatal("expired log retained")
	}
	if _, err := p.key(); err != nil {
		t.Fatal("unexpected cleanup")
	}
}
