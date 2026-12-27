package main

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestInvite(t *testing.T) {
	key := rand.Text()
	page := "https://speed.example.org:22222/test/"
	u, k, err := parseInvite(page + "#" + key)
	if err != nil || k != key || u.String() != page {
		t.Fatal("invite fragment was not separated")
	}
	for _, bad := range []string{page, page + "#abc", "http://192.0.2.1/test/#" + key, "https://someone@speed.example.org/test/#" + key, page + "?key=" + key + "#" + key, "https://speed.example.org/#librespeed"} {
		if _, _, err := parseInvite(bad); err == nil {
			t.Fatal("accepted invalid invitation")
		}
	}
}

func TestHTTPSAndRevocation(t *testing.T) {
	key := rand.Text()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "" || r.URL.Fragment != "" || r.Header.Get("Authorization") != "Bearer "+key {
			t.Error("bad auth")
		}
		w.WriteHeader(404)
	}))
	defer srv.Close()
	u, k, _ := parseInvite(srv.URL + "/test/#" + key)
	test, err := newTester(u, "127.0.0.1", false)
	if err != nil {
		t.Fatal(err)
	}
	defer test.client.CloseIdleConnections()
	test.client.Transport.(*http.Transport).TLSClientConfig = srv.Client().Transport.(*http.Transport).TLSClientConfig
	err = test.call(t.Context(), "start", k, nil, 0, io.Discard)
	if !errors.Is(err, invalidInvite) || strings.Contains(err.Error(), key) {
		t.Fatal("did not reject expired invite safely")
	}
}

func TestFirstSlot(t *testing.T) {
	now := time.Date(2026, time.December, 31, 18, 59, 30, 0, time.Local)
	for s, want := range map[string]time.Duration{"": 0, "18:59": 0, "19:00": 30 * time.Second, "00:00": 5*time.Hour + 30*time.Second} {
		got, err := firstSlot(s, now)
		if err != nil || got.Sub(now) != want {
			t.Fatal(s, got, err)
		}
	}
	if _, err := firstSlot("24:01", now); err == nil {
		t.Fatal("bad clock allowed")
	}
}
func TestStopOnRevokedLinkAndInterrupt(t *testing.T) {
	calls := 0
	run := func(context.Context) (report, error) { calls++; return report{}, invalidInvite }
	if schedule(t.Context(), time.Now(), time.Hour, 3, true, run) != 1 || calls != 1 {
		t.Fatal("repeated revoked invite")
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if schedule(ctx, time.Now().Add(time.Hour), time.Hour, 3, true, run) != 130 || calls != 1 {
		t.Fatal("ignored cancellation")
	}
}

func TestTransientPollAndFinish(t *testing.T) {
	key, claim := rand.Text(), rand.Text()
	var next, finish atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Goecs-Claim") != claim {
			t.Error("missing stable request ID")
		}
		switch r.URL.Path {
		case "/test/next":
			switch next.Add(1) {
			case 1:
				w.WriteHeader(503)
				return
			case 3:
				w.WriteHeader(401)
				return
			}
			io.WriteString(w, `{"State":"waiting","WaitMS":5000}`)
		case "/test/finish":
			b, err := io.ReadAll(r.Body)
			if err != nil || !strings.Contains(string(b), `"Download":123`) {
				t.Error("lost result body on retry")
			}
			if finish.Add(1) == 1 {
				w.WriteHeader(502)
				return
			}
			w.WriteHeader(204)
		default:
			t.Error("unexpected operation")
			w.WriteHeader(401)
		}
	}))
	defer srv.Close()
	u, _, _ := parseInvite(srv.URL + "/test/#" + key)
	probe, err := newTester(u, "", false)
	if err != nil {
		t.Fatal(err)
	}
	defer probe.client.CloseIdleConnections()
	probe.claim = claim
	var r struct{ State string }
	if err := probe.control(t.Context(), "next", key, &r); err != nil || r.State != "waiting" {
		t.Fatal(err, r.State)
	}
	if err := probe.control(t.Context(), "finish", "", metrics{Download: 123}); err != nil {
		t.Fatal(err)
	}
	if err := probe.control(t.Context(), "next", key, &r); err == nil {
		t.Fatal("failed to reject invalid authorization")
	}
	if next.Load() != 3 || finish.Load() != 2 {
		t.Fatal("unexpected retry count")
	}
}
