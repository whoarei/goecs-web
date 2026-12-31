package librespeed

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"goecs-web/internal/password"
	"goecs-web/internal/speedtestproto"
)

const (
	mib        = 1 << 20
	sessionTTL = 90 * time.Second
)

type config struct {
	addr, origin, binary, regions, cert, key, gate string
	proxy                                          netip.Addr
}

func settings() (config, string) {
	c := config{
		addr:    os.Getenv("SPEEDTEST_ADDR"),
		origin:  strings.TrimSuffix(os.Getenv("SPEEDTEST_URL"), "/"),
		regions: os.Getenv("SPEEDTEST_REGION_DIR"),
		cert:    os.Getenv("SPEEDTEST_TLS_CERT"),
		key:     os.Getenv("SPEEDTEST_TLS_KEY"),
		gate:    os.Getenv("SPEEDTEST_GATE_SOCKET"),
	}
	if c.addr == "" {
		c.addr = "127.0.0.1:8989"
	}
	addr, err := netip.ParseAddrPort(c.addr)
	protected := password.Valid(os.Getenv("WEB_PASSWORD_HASH"))
	if err != nil || addr.Port() == 0 || !addr.Addr().IsLoopback() && !protected {
		return c, "config"
	}
	if p := os.Getenv("SPEEDTEST_PROXY"); p != "" {
		c.proxy, err = netip.ParseAddr(p)
		if err != nil || c.proxy.IsUnspecified() {
			return c, "config"
		}
		c.proxy = c.proxy.Unmap()
	}
	if c.gate != "" && (!filepath.IsAbs(c.gate) || !addr.Addr().IsLoopback() || !c.proxy.IsLoopback() || !protected) {
		return c, "config"
	}
	if c.origin == "" && addr.Addr().IsLoopback() {
		c.origin = "http://" + c.addr
	}
	u, err := url.Parse(c.origin)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") {
		return c, "config"
	}
	if (c.cert == "") != (c.key == "") || (u.Scheme == "https") != (c.cert != "" || c.proxy.IsValid()) {
		return c, "config"
	}
	c.binary, err = exec.LookPath("speedtest-backend")
	if err != nil {
		return c, "missing"
	}
	c.binary, err = filepath.Abs(c.binary)
	if err != nil {
		return c, "missing"
	}
	if c.regions == "" {
		c.regions = filepath.Dir(c.binary)
	}
	return c, ""
}

type Service struct {
	mu              sync.Mutex
	ctx             context.Context
	cfg             config
	disabled        string
	window          *window
	busy            bool
	history         history
	stopped         string
	lastBytes       int64
	historyRevision int
}

type Options struct {
	Minutes      int  // Without AutoDuration, 0 removes only the time limit.
	AutoDuration bool `json:",omitempty"`
	LimitMiB     int64
	Clients      int
	AutoQueue    bool
	Plan         speedtestproto.Plan
}

type window struct {
	*Service
	Options
	id, secret string
	expires    time.Time
	http       *http.Server
	backend    *backend
	gate       *net.UnixConn
	gateDone   chan struct{}
	sessions   map[string]*session
	starts     map[netip.Addr][]time.Time
	agents     []*agent
	queue      []*waiter
	readyAt    time.Time
	used       int64
	done       chan struct{}
}

type session struct {
	claim                      string
	downloadUntil, uploadUntil time.Time
	ip                         netip.Addr
	start                      time.Time
	cancel                     context.CancelFunc
	ctx                        context.Context
	sent, received             int64
	connections, pings         int
	owner                      *agent
	platform                   string
	algorithm                  string
}

func New(ctx context.Context, dir string) *Service {
	c, disabled := settings()
	h, err := readHistory(dir)
	if err != nil {
		disabled = "history_error"
		h = history{}
	}
	return &Service{ctx: ctx, cfg: c, disabled: disabled, history: h}
}

type status struct {
	Options
	Algorithm                           string
	Disabled, Stopped, Origin, ID, Link string
	Open, Busy                          bool
	Active                              int
	Remaining                           int64
	Used                                int64
	Updated                             string
	Samples                             []Sample `json:",omitempty"`
	Windows, Linux                      bool
	Devices                             []device    `json:",omitempty"`
	Queue                               []queueView `json:",omitempty"`
	Command                             string      `json:",omitempty"`
	Cooldown                            int
}

// Only the authenticated dashboard can obtain a link. The token is a URL
// fragment so it never reaches an access log or a Referer header.
func (s *Service) snapshot(since string) status {
	st := status{Disabled: s.disabled, Origin: s.cfg.origin, Busy: s.busy, Stopped: s.stopped, Used: s.lastBytes}
	st.Algorithm = speedtestproto.Algorithm
	st.Linux = canBootstrap(s.cfg.origin, "linux")
	st.Windows = canBootstrap(s.cfg.origin, "windows")
	if w := s.window; w != nil {
		st.Open = true
		st.Options = w.Options
		st.ID = w.id
		st.Link = s.cfg.origin + "/test/#" + w.secret
		st.Active = len(w.sessions)
		st.Used = w.used
		w.describe(&st)
		if !w.expires.IsZero() {
			st.Remaining = max(0, int64(time.Until(w.expires).Seconds()+.999))
		}
	}
	if len(s.history.samples) > 0 {
		st.Updated = s.history.samples[0].At.Format(time.RFC3339Nano)
		if s.historyRevision > 0 {
			st.Updated += fmt.Sprintf("-%d", s.historyRevision)
		}
		if st.Updated != since {
			st.Samples = s.history.samples
		}
	}
	return st
}

func (s *Service) ServeHTTP(out http.ResponseWriter, r *http.Request) {
	var action struct {
		Action, ID               string
		DeviceID, Name, Platform string
		Background               bool
		Options
	}
	switch r.Method {
	case http.MethodGet:
	case http.MethodPost:
		if !decode(out, r, &action) {
			return
		}
	default:
		http.Error(out, "method", 405)
		return
	}
	s.mu.Lock()
	s.expire(time.Now())
	var problem, cmd string
	if r.Method == http.MethodPost {
		switch action.Action {
		case "issue", "rename", "revoke":
			if s.window == nil || action.ID != s.window.id {
				problem = "changed"
			} else {
				cmd, problem = s.window.manage(action.Action, action.DeviceID, action.Name, action.Platform, action.Background)
			}
		default:
			problem = s.change(action.Action, action.ID, action.Options)
		}
	}
	st := s.snapshot(r.URL.Query().Get("since"))
	st.Command = cmd
	s.mu.Unlock()
	if problem != "" {
		http.Error(out, problem, 409)
		return
	}
	out.Header().Set("Content-Type", "application/json")
	json.NewEncoder(out).Encode(st)
}

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
	d.DisallowUnknownFields()
	if d.Decode(dst) != nil || d.Decode(new(any)) != io.EOF {
		http.Error(w, "invalid", 400)
		return false
	}
	return true
}

func (s *Service) change(action, id string, opt Options) string {
	if s.disabled != "" {
		return s.disabled
	}
	if s.ctx.Err() != nil {
		return "closed"
	}
	if opt.Minutes < 0 || opt.Minutes > 1440 || opt.AutoDuration && (action != "open" || opt.Minutes != 0) {
		return "invalid"
	}
	switch action {
	case "open":
		if s.window != nil {
			return "changed"
		}
		if opt.Clients < 1 || opt.Clients > 4 || opt.LimitMiB < 16 || opt.LimitMiB > 1024*1024 {
			return "invalid"
		}
		if problem := preparePlan(&opt, time.Now()); problem != "" {
			return problem
		}
		return s.open(opt)
	case "close", "extend":
		w := s.window
		if w == nil || id != w.id {
			return "changed"
		}
		if action == "close" {
			s.shutdown("manual")
			return ""
		}
		if opt.Minutes == 0 || w.expires.IsZero() {
			return "invalid"
		}
		w.expires = w.expires.Add(time.Duration(opt.Minutes) * time.Minute)
		return ""
	default:
		return "invalid"
	}
}

func (s *Service) open(opt Options) string {
	var pair tls.Certificate
	var err error
	if s.cfg.cert != "" {
		pair, err = tls.LoadX509KeyPair(s.cfg.cert, s.cfg.key)
		origin, _ := url.Parse(s.cfg.origin)
		if err != nil || pair.Leaf == nil || pair.Leaf.VerifyHostname(origin.Hostname()) != nil || time.Now().Before(pair.Leaf.NotBefore) || !time.Now().Before(pair.Leaf.NotAfter) {
			return "certificate"
		}
	}
	b, err := startBackend(s.ctx, s.cfg.binary)
	if err != nil {
		log.Printf("LibreSpeed startup: %v", err)
		return "backend"
	}
	l, err := net.Listen("tcp", s.cfg.addr)
	if err != nil {
		b.stop()
		return "port"
	}
	w := &window{
		Service: s, Options: opt, id: rand.Text(), secret: rand.Text(),
		backend: b, done: make(chan struct{}),
		sessions: map[string]*session{}, starts: map[netip.Addr][]time.Time{},
	}
	if s.cfg.gate != "" {
		if err := w.connectGate(); err != nil {
			log.Print("LibreSpeed: HTTPS gate unavailable")
			l.Close()
			b.stop()
			return "port"
		}
	}
	if opt.Minutes > 0 {
		w.expires = time.Now().Add(time.Minute * time.Duration(opt.Minutes))
	}
	w.http = &http.Server{
		Handler:           http.NewCrossOriginProtection().Handler(w),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 40 * time.Second,
		WriteTimeout: 45 * time.Second, IdleTimeout: 15 * time.Second,
		MaxHeaderBytes: 8192, ErrorLog: log.New(io.Discard, "", 0),
	}
	s.window = w
	s.stopped = ""
	if s.cfg.cert != "" {
		w.http.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{pair}}
	}
	go func() {
		var err error
		if w.http.TLSConfig != nil {
			err = w.http.ServeTLS(l, "", "")
		} else {
			err = w.http.Serve(l)
		}
		if err != http.ErrServerClosed {
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.window == w {
				s.shutdown("port")
			}
		}
	}()
	go w.watch()
	return ""
}

// An optional socket-activated HTTPS proxy owns its own credentials and
// firewall rules. It writes one readiness byte and lives only until EOF.
func (w *window) connectGate() error {
	conn, err := net.DialTimeout("unix", w.cfg.gate, 2*time.Second)
	if err != nil {
		return err
	}
	conn.SetReadDeadline(time.Now().Add(8 * time.Second))
	var ready [1]byte
	if _, err := io.ReadFull(conn, ready[:]); err != nil || ready[0] != '1' {
		conn.Close()
		return io.ErrUnexpectedEOF
	}
	conn.SetReadDeadline(time.Time{})
	w.gate = conn.(*net.UnixConn)
	w.gateDone = make(chan struct{})
	go func() {
		io.Copy(io.Discard, conn)
		close(w.gateDone)
	}()
	return nil
}

func (w *window) watch() {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		var reason string
		select {
		case <-w.done:
			return
		case <-w.ctx.Done():
			reason = "closed"
		case <-w.backend.exited:
			reason = "backend"
		case <-w.gateDone:
			reason = "port"
		case <-tick.C:
		}
		w.mu.Lock()
		if w.window == w {
			if reason != "" {
				w.shutdown(reason)
			} else {
				w.expire(time.Now())
			}
		}
		w.mu.Unlock()
	}
}

// Caller holds mu. Expiry is also checked on admission, independent of
// ticker timing, so even a paused process cannot extend access.
func (s *Service) expire(now time.Time) {
	w := s.window
	if w == nil {
		return
	}
	if !w.expires.IsZero() && !now.Before(w.expires) {
		s.shutdown("expired")
		return
	}
	for id, v := range w.sessions {
		if v.ctx.Err() != nil {
			w.release(id, false, now)
		}
	}
	w.expireAgents(now)
	for ip, times := range w.starts {
		for len(times) > 0 && now.Sub(times[0]) >= 10*time.Minute {
			times = times[1:]
		}
		if len(times) == 0 {
			delete(w.starts, ip)
		} else {
			w.starts[ip] = times
		}
	}
}

func (s *Service) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.shutdown("closed")
}

func (s *Service) shutdown(reason string) {
	w := s.window
	if w == nil {
		return
	}
	s.window = nil
	s.lastBytes, s.stopped = w.used, reason
	close(w.done)
	for _, v := range w.sessions {
		v.cancel()
	}
	w.http.Close()
	if w.gate != nil {
		w.gate.CloseWrite()
		w.gate.SetReadDeadline(time.Now().Add(3 * time.Second))
		<-w.gateDone
		w.gate.Close()
	}
	w.backend.stop()
}

// The host benchmark takes priority. Reserve the bandwidth step before
// waiting for any existing clients, without holding the dashboard lock.
func (s *Service) Reserve(ctx context.Context) func() {
	s.mu.Lock()
	s.busy = true
	for s.window != nil && len(s.window.sessions) > 0 && ctx.Err() == nil {
		s.mu.Unlock()
		select {
		case <-ctx.Done():
		case <-time.After(250 * time.Millisecond):
		}
		s.mu.Lock()
	}
	s.mu.Unlock()
	return func() { s.mu.Lock(); s.busy = false; s.mu.Unlock() }
}
