package main

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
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
