package librespeed

import (
	"context"
	"embed"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

//go:embed public/*
var clientAssets embed.FS

func (w *window) ServeHTTP(out http.ResponseWriter, r *http.Request) {
	h := out.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; worker-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		http.NotFound(out, r)
		return
	}
	ip := peer.Addr().Unmap()
	// A configured proxy must overwrite X-Real-IP with one address.
	if w.cfg.proxy.IsValid() {
		if ip != w.cfg.proxy {
			http.NotFound(out, r)
			return
		}
		real, err := netip.ParseAddr(r.Header.Get("X-Real-IP"))
		if err != nil || real.Zone() != "" {
			http.NotFound(out, r)
			return
		}
		ip = real.Unmap()
	}
	route := r.Method + " " + r.URL.Path
	if r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/test/client/") {
		w.downloadClient(out, r, strings.TrimPrefix(r.URL.Path, "/test/client/"))
		return
	}
	switch route {
	case "GET /test/":
		http.ServeFileFS(out, r, clientAssets, "public/index.html")
		return
	case "GET /test/client.js", "GET /test/client.css":
		http.ServeFileFS(out, r, clientAssets, "public/"+r.URL.Path[len("/test/"):])
		return
	case "POST /test/enroll":
		w.enroll(out, r)
		return
	case "POST /test/progress":
		w.readProgress(out, r, ip)
		return
	case "POST /test/leave":
		w.leave(out, r, ip)
		return
	case "POST /test/start", "POST /test/next":
		w.start(out, r, ip)
		return
	}
	c, err := r.Cookie("ls_session")
	if err != nil {
		http.NotFound(out, r)
		return
	}
	w.mu.Lock()
	w.expire(time.Now())
	v := w.sessions[c.Value]
	if w.window == w && v == nil && route == "POST /test/finish" {
		for _, a := range w.agents {
			ack := a.receipt
			if ack != nil && ack.ip == ip && matches(ack.session, c.Value) && matches(ack.claim, r.Header.Get("X-Goecs-Claim")) {
				w.mu.Unlock()
				var m Metrics
				if !decode(out, r, &m) {
					return
				}
				if m != ack.metrics {
					http.Error(out, "conflict", 409)
					return
				}
				out.WriteHeader(http.StatusNoContent)
				return
			}
		}
	}
	if w.window != w || v == nil || v.ip != ip {
		w.mu.Unlock()
		http.Error(out, "expired", 403)
		return
	}
	switch route {
	case "GET /test/speedtest.js", "GET /test/speedtest_worker.js":
		w.mu.Unlock()
		h.Set("Content-Type", "text/javascript; charset=utf-8")
		out.Write(w.backend.scripts[r.URL.Path[len("/test/"):]])
	case "POST /test/cancel":
		w.release(c.Value, false, time.Now())
		w.mu.Unlock()
		out.WriteHeader(204)
	case "POST /test/finish":
		w.mu.Unlock()
		w.finish(out, r, v, c.Value)
	case "GET /test/download", "GET /test/ping", "POST /test/upload":
		if v.connections >= 10 {
			w.mu.Unlock()
			http.Error(out, "busy", 429)
			return
		}
		until := w.transferDeadline(v, r.URL.Path, time.Now())
		if !until.IsZero() && !time.Now().Before(until) {
			w.mu.Unlock()
			http.Error(out, "phase_ended", 410)
			return
		}
		v.connections++
		w.mu.Unlock()
		defer func() { w.mu.Lock(); v.connections--; w.mu.Unlock() }()
		w.stream(out, r, v, until)
	default:
		w.mu.Unlock()
		http.NotFound(out, r)
	}
}

// The server accounts for bytes across all requests (including abandoned
// tests), separately from the browser's measured goodput and progress.
func (w *window) meter(r io.Reader, v *session, counter *int64) io.Reader {
	return readerFunc(func(p []byte) (int, error) {
		n, err := r.Read(p)
		if n == 0 {
			return n, err
		}
		w.mu.Lock()
		defer w.mu.Unlock()
		if w.window != w || v.ctx.Err() != nil {
			return 0, context.Canceled
		}
		remaining := w.LimitMiB*mib - w.used
		n = int(min(int64(n), remaining))
		w.used += int64(n)
		*counter += int64(n)
		if int64(n) == remaining {
			w.shutdown("quota")
			return 0, context.Canceled
		}
		return n, err
	})
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

// Keep a single deadline per direction for enrolled clients. A second
// request, another stream or a client that ignores its profile cannot
// extend the grant. Allow the warm-up, timer tick and network drain.
func (w *window) transferDeadline(v *session, path string, now time.Time) time.Time {
	if v.owner == nil {
		return time.Time{}
	}
	switch path {
	case "/test/download":
		if v.downloadUntil.IsZero() {
			v.downloadUntil = now.Add(time.Duration(w.Plan.DownloadSeconds+3) * time.Second)
		}
		return v.downloadUntil
	case "/test/upload":
		if v.uploadUntil.IsZero() {
			v.uploadUntil = now.Add(time.Duration(w.Plan.UploadSeconds+3) * time.Second)
		}
		return v.uploadUntil
	}
	return time.Time{}
}

func (w *window) stream(out http.ResponseWriter, r *http.Request, v *session, until time.Time) {
	if !until.IsZero() {
		phase, end := context.WithDeadline(r.Context(), until)
		defer end()
		r = r.WithContext(phase)
	}
	ctx, cancel := context.WithCancel(r.Context())
	stop := context.AfterFunc(v.ctx, cancel)
	defer func() { stop(); cancel() }()
	path := "empty"
	var body io.Reader
	if r.Method == http.MethodPost {
		if r.ContentLength < 0 || r.ContentLength > 4*mib {
			http.Error(out, "size", 413)
			return
		}
		if r.ContentLength > 0 {
			body = w.meter(http.MaxBytesReader(out, r.Body, 4*mib), v, &v.received)
		}
	} else if r.URL.Path == "/test/download" {
		path = "garbage?ckSize=8"
	}
	res, err := w.backend.request(ctx, r.Method, path, body, max(r.ContentLength, 0))
	if err != nil {
		http.Error(out, "backend", 502)
		return
	}
	defer res.Body.Close()
	if path == "empty" {
		if r.Method == http.MethodGet {
			w.mu.Lock()
			v.pings++
			w.mu.Unlock()
		}
		out.WriteHeader(http.StatusOK)
		return
	}
	out.Header().Set("Content-Type", "application/octet-stream")
	io.Copy(out, w.meter(res.Body, v, &v.sent))
}

func (w *window) finish(out http.ResponseWriter, r *http.Request, v *session, id string) {
	var m Metrics
	if !decode(out, r, &m) {
		return
	}
	region := lookup(w.cfg.regions, v.ip)
	w.mu.Lock()
	defer w.mu.Unlock()
	now := time.Now()
	w.expire(now)
	if w.window != w || w.sessions[id] != v {
		http.Error(out, "expired", 410)
		return
	}
	saved := false
	defer func() { w.release(id, saved, now) }()
	// Speeds come from the browser. Require both directions and actual ping
	// traffic, reject implausible/partial results, accept at most once per run.
	if now.Sub(v.start) < 4*time.Second || v.pings < 3 || v.received == 0 || v.sent == 0 ||
		m.Download <= 0 || m.Upload <= 0 || m.Ping <= 0 || m.Ping > 60000 || m.Jitter < 0 || m.Jitter > 60000 ||
		m.Download > max(2, 8*float64(v.sent)/1e6) || m.Upload > max(2, 8*float64(v.received)/1e6) {
		http.Error(out, "invalid", 422)
		return
	}
	s := Sample{At: now.UTC(), Region: region, Metrics: m, Received: v.received, Sent: v.sent, IPv6: v.ip.Is6()}
	s.Platform, s.Algorithm = v.platform, v.algorithm
	if v.algorithm != "" {
		s.DownloadSeconds = w.Plan.DownloadSeconds
		s.UploadSeconds = w.Plan.UploadSeconds
	}
	if a := v.owner; a != nil {
		s.ClientID = a.ID
		s.ClientName = a.Name
		s.Attempt = a.Started
	}
	if err := w.history.append(s); err != nil {
		http.Error(out, "history_error", 500)
		return
	}
	if v.owner != nil {
		v.owner.Last = &s
		if v.claim != "" {
			v.owner.receipt = &receipt{session: id, claim: v.claim, ip: v.ip, until: now.Add(45 * time.Second), metrics: m}
		}
	}
	saved = true
	out.WriteHeader(http.StatusNoContent)
}
