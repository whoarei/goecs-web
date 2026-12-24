package main

import (
	"context"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	_ "time/tzdata" // Minimal containers may not have system zoneinfo.
)

//go:embed index.html
var page []byte

//go:embed schedules.js schedules.css history.js history.css
var assets embed.FS

var modules = strings.Fields("basic cpu memory disk ping tcp backtrace nt3 speed security ut email web tgdc")
var aliases = map[string]string{"basic": "basics", "ut": "media", "nt3": "routes"}

type Plan struct {
	ID, Name        string
	AutoName        bool `json:",omitempty"`
	Revision        uint64
	Items           []string
	Start, End      string
	DurationMinutes int64  `json:",omitempty"`
	Unlimited       bool   `json:",omitempty"`
	StartDate       string `json:",omitempty"`
	Interval        int
	Enabled         bool
	Configured      bool `json:",omitempty"`
}
type Step struct {
	Key, Status, Reason string
	Seconds             int
}
type Run struct {
	Settings           Settings
	Triggers           []PlanRef `json:",omitempty"`
	FilesCleared       bool      `json:",omitempty"`
	ID, Status, Source string
	Start              time.Time
	Steps              []Step
	Success            string
	Ping               map[string]Stats
	Speed              *SpeedStats `json:",omitempty"`
}
type State struct {
	Settings Settings
	Plans    []Plan
	Runs     []*Run
}

type Settings struct {
	Language string
	Upload   bool
	TimeZone string `json:",omitempty"`
}

const defaultTimeZone = "Asia/Shanghai"

func loadZone(name string) (*time.Location, error) {
	// Do not accept "" (implicit UTC), Local (host-dependent), or paths.
	if name != "UTC" && (!strings.Contains(name, "/") || strings.HasPrefix(name, "/") || strings.Contains(name, "..") || len(name) > 100) {
		return nil, fmt.Errorf("invalid time zone")
	}
	return time.LoadLocation(name)
}

func loadState(b []byte) (State, error) {
	var stored struct {
		State
		Plan *Plan // pre-multiple-schedule format, never written back
	}
	if err := json.Unmarshal(b, &stored); err != nil {
		return State{}, err
	}
	next := stored.State
	// Earlier versions always used Chinese with report upload disabled.
	if next.Settings.Language == "" && !next.Settings.Upload {
		next.Settings.Language = "zh"
	}
	if next.Settings.TimeZone == "" {
		next.Settings.TimeZone = defaultTimeZone
	}
	if next.Settings.Language != "zh" && next.Settings.Language != "en" {
		return State{}, fmt.Errorf("invalid settings")
	}
	if _, err := loadZone(next.Settings.TimeZone); err != nil {
		return State{}, err
	}
	if err := next.loadPlans(stored.Plan); err != nil {
		return State{}, err
	}
	for _, r := range next.Runs {
		if r == nil {
			return State{}, fmt.Errorf("invalid run")
		}
		if r.Settings.Language == "" {
			r.Settings = Settings{Language: "zh"}
		}
	}
	return next, nil
}

var state State
var mu sync.Mutex
var stop context.CancelFunc
var root context.Context
var engine string
var workers sync.WaitGroup
var clock = regexp.MustCompile("^([01][0-9]|2[0-3]):[0-5][0-9]$")

func (p Plan) valid() bool {
	seen := map[string]bool{}
	for _, k := range p.Items {
		if seen[k] || !slices.Contains(modules, k) {
			return false
		}
		seen[k] = true
	}
	return len(seen) > 0 && ((!p.Enabled && p.DurationMinutes == 0 && !p.Unlimited) || p.validWindow())
}

const dayMinutes = 24 * 60

func (p Plan) continuous() bool {
	return p.Unlimited || p.DurationMinutes >= dayMinutes
}

func (p Plan) validWindow() bool {
	if !clock.MatchString(p.Start) || p.Interval < 5 || p.Interval > 240 || p.DurationMinutes < 0 {
		return false
	}
	if p.Unlimited {
		return p.DurationMinutes == 0 && p.End == ""
	}
	if !clock.MatchString(p.End) {
		return false
	}
	// Older daily plans only stored the two clock times.
	if p.DurationMinutes == 0 {
		return p.Start != p.End
	}
	return (clockMinute(p.Start)+int(p.DurationMinutes%dayMinutes))%dayMinutes == clockMinute(p.End)
}

func clockMinute(value string) int {
	t, _ := time.Parse("15:04", value) // validWindow checks the HH:mm format.
	return t.Hour()*60 + t.Minute()
}

// A long window starts at the next occurrence of Start. Preserve the anchor
// across restarts and edits so that saving a plan does not restart its clock.
func (p *Plan) anchor(previous Plan, local time.Time) {
	p.StartDate = ""
	if !p.Enabled || !p.continuous() {
		return
	}
	if previous.Enabled && previous.continuous() && previous.Start == p.Start && previous.StartDate != "" {
		p.StartDate = previous.StartDate
		return
	}
	if local.Format("15:04") > p.Start {
		local = local.AddDate(0, 0, 1)
	}
	p.StartDate = local.Format(time.DateOnly)
}

// Use calendar minutes in the selected zone, just like the daily schedule.
// Only daily windows wrap at 24 hours; longer runs never reset at midnight.
func (p Plan) timing(t time.Time, zone *time.Location) (due, expired bool) {
	if !p.Enabled || !p.validWindow() {
		return false, false
	}
	local := t.In(zone)
	start := clockMinute(p.Start)
	elapsed := int64(local.Hour()*60 + local.Minute() - start)
	duration := p.DurationMinutes
	if p.continuous() {
		first, err := time.Parse(time.DateOnly, p.StartDate)
		if err != nil {
			return false, false
		}
		today := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
		elapsed += (today.Unix() - first.Unix()) / 60
		if !p.Unlimited && elapsed >= duration {
			return false, true
		}
	} else {
		duration = int64((clockMinute(p.End) - start + dayMinutes) % dayMinutes)
		elapsed = (elapsed + dayMinutes) % dayMinutes
		if elapsed >= duration {
			return false, false
		}
	}
	return elapsed >= 0 && elapsed%int64(p.Interval) == 0, false
}

func (p Plan) due(t time.Time, zone *time.Location) bool {
	due, _ := p.timing(t, zone)
	return due
}
func prepareState(next State) error {
	b, err := json.Marshal(next)
	if err != nil {
		return err
	}
	return os.WriteFile("state.tmp", b, 0600)
}
func save() error {
	if err := prepareState(state); err != nil {
		return err
	}
	return os.Rename("state.tmp", "state.json")
}
func persist() {
	if err := save(); err != nil {
		log.Printf("save: %v", err)
	}
}
func launch(items []string, source string, triggers ...PlanRef) error {
	if stop != nil || root.Err() != nil {
		return fmt.Errorf("已有任务正在执行")
	}
	now := time.Now()
	r := &Run{ID: strconv.FormatInt(now.UnixNano(), 10), Start: now, Status: "running", Source: source, Settings: state.Settings, Triggers: triggers}
	for _, k := range items {
		r.Steps = append(r.Steps, Step{Key: k, Status: "waiting"})
	}
	if err := os.Mkdir(r.ID, 0700); err != nil {
		return err
	}
	state.Runs = append([]*Run{r}, state.Runs...)
	if err := save(); err != nil {
		state.Runs = state.Runs[1:]
		return err
	}
	ctx, cancel := context.WithCancel(root)
	stop = cancel
	workers.Add(1)
	go execute(ctx, r)
	return nil
}
func execute(ctx context.Context, r *Run) {
	defer workers.Done()
	status := "ok"
	for i := range r.Steps {
		if ctx.Err() != nil {
			break
		}
		mu.Lock()
		st := &r.Steps[i]
		st.Status = "running"
		persist()
		mu.Unlock()
		start := time.Now()
		result, reason, success := measure(ctx, r.ID, st.Key, r.Settings)
		var speed *SpeedStats
		if st.Key == "speed" {
			speed = readSpeed(r.ID)
		}
		mu.Lock()
		if speed != nil {
			r.Speed = speed
		}
		if st.Key == "ping" {
			b, _ := os.ReadFile(filepath.Join(r.ID, "ping", "report.json"))
			var report struct{ Text string }
			if json.Unmarshal(b, &report) == nil {
				r.Ping = pingStats(report.Text)
			}
		}
		st.Seconds = int(time.Since(start).Seconds())
		st.Status = result
		st.Reason = reason
		if success != "" {
			r.Success = success
		}
		if result != "ok" {
			status = "partial"
		}
		persist()
		mu.Unlock()
	}
	mu.Lock()
	defer mu.Unlock()
	if ctx.Err() != nil {
		status = "canceled"
		for i, s := range r.Steps {
			if s.Status == "waiting" {
				r.Steps[i].Status = "skipped"
			}
		}
	}
	r.Status = status
	stop()
	stop = nil
	persist()
}
func flags(key string, s Settings) []string {
	lang := s.Language
	// English GoECS switches Ping to international nodes and disables China routes.
	if key == "ping" || key == "nt3" || key == "backtrace" {
		lang = "zh"
	}
	args := []string{"-menu=false", "-lang=" + lang, "-upload=" + strconv.FormatBool(s.Upload), "-json=report.json", "-analysis=true"}
	for _, k := range modules {
		args = append(args, fmt.Sprintf("-%s=%t", k, key == k))
	}
	return args
}

type Stats struct{ Count, Missing, P50, P95 int }

var point = regexp.MustCompile(`(电信|移动|联通)[^\s|]+[ \t]+([0-9]+)[ \t]*(?:\||$)`)

func pingStats(body string) map[string]Stats {
	out := map[string]Stats{}
	samples := map[string][]int{}
	for _, line := range strings.Split(body, "\n") {
		for _, m := range point.FindAllStringSubmatch(strings.TrimSpace(line), -1) {
			k := m[1]
			n, _ := strconv.Atoi(m[2])
			s := out[k]
			if n >= 9999 {
				s.Missing++
			} else {
				samples[k] = append(samples[k], n)
				s.Count++
			}
			out[k] = s
		}
	}
	for k, a := range samples {
		slices.Sort(a)
		s := out[k]
		s.P50 = a[(len(a)-1)/2]
		s.P95 = a[(len(a)*95-1)/100]
		out[k] = s
	}
	return out
}

var rate = regexp.MustCompile("(?i)(?:成功率|success(?: rate)?)[:：] *([0-9.]+%)")

func measure(parent context.Context, id, key string, s Settings) (string, string, string) {
	dir := filepath.Join(id, key)
	if err := os.Mkdir(dir, 0700); err != nil {
		return "error", err.Error(), ""
	}
	f, err := os.Create(filepath.Join(dir, "output.log"))
	if err != nil {
		return "error", err.Error(), ""
	}
	defer f.Close()
	ctx, cancel := context.WithTimeout(parent, 15*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, engine, flags(key, s)...)
	cmd.Dir = dir
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "WEB_PASSWORD=") && !strings.HasPrefix(v, "WEB_USERNAME=") && !strings.HasPrefix(v, "PWD=") {
			cmd.Env = append(cmd.Env, v)
		}
	}
	cmd.Stdout = f
	cmd.Stderr = f
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	err = cmd.Run()
	if parent.Err() != nil {
		return "canceled", "", ""
	}
	if ctx.Err() != nil {
		return "timeout", "超过 15 分钟", ""
	}
	if err != nil {
		return "error", err.Error(), ""
	}
	b, err := os.ReadFile(filepath.Join(dir, "report.json"))
	var report struct {
		Text     string
		Sections []struct {
			Name, Status, Reason string
			Enabled              bool
		}
	}
	if err != nil || json.Unmarshal(b, &report) != nil {
		return "error", "未生成有效 JSON 报告", ""
	}
	success := ""
	if m := rate.FindStringSubmatch(report.Text); key == "tcp" && len(m) > 1 {
		success = m[1]
	}
	for _, s := range report.Sections {
		if s.Enabled && (s.Name == key || s.Name == aliases[key]) {
			return s.Status, s.Reason, success
		}
	}
	return "error", "未找到对应测评结果", success
}

func loginName() string {
	if name := os.Getenv("WEB_USERNAME"); name != "" {
		return name
	}
	return "admin"
}

func listenAddress() (string, error) {
	host, port := os.Getenv("WEB_HOST"), os.Getenv("WEB_PORT")
	configured := host != "" || port != "" || os.Getenv("WEB_USERNAME") != ""
	legacy := os.Getenv("WEB_ADDR")
	if host == "" && port == "" && legacy != "" {
		// Existing native configurations and the container's internal listener.
		var err error
		host, port, err = net.SplitHostPort(legacy)
		if err != nil {
			return "", fmt.Errorf("invalid WEB_ADDR")
		}
	} else {
		if host == "" {
			host = "127.0.0.1"
		}
		if port == "" {
			port = "8787"
		}
		if net.ParseIP(host) == nil {
			return "", fmt.Errorf("WEB_HOST must be an IP address")
		}
	}
	if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
		return "", fmt.Errorf("WEB_PORT must be between 1 and 65535")
	}
	if name := loginName(); strings.ContainsAny(name, ":\r\n") || strings.TrimSpace(name) == "" {
		return "", fmt.Errorf("invalid WEB_USERNAME")
	}
	password, set := os.LookupEnv("WEB_PASSWORD")
	if !net.ParseIP(host).IsLoopback() && len(password) < 16 {
		return "", fmt.Errorf("set WEB_PASSWORD (16+ bytes)")
	}
	if password == "" && (set || configured) {
		return "", fmt.Errorf("WEB_PASSWORD is required")
	}
	return net.JoinHostPort(host, port), nil
}

func handler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if token := os.Getenv("WEB_PASSWORD"); token != "" {
		u, p, _ := r.BasicAuth()
		if u != loginName() || subtle.ConstantTimeCompare([]byte(p), []byte(token)) != 1 {
			w.Header().Set("WWW-Authenticate", `Basic realm="GoECS"`)
			http.Error(w, "请登录", 401)
			return
		}
	}
	switch r.URL.Path {
	case "/":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(page)
		return
	case "/schedules.js", "/schedules.css", "/history.js", "/history.css":
		http.ServeFileFS(w, r, assets, strings.TrimPrefix(r.URL.Path, "/"))
		return
	}
	if r.Header.Get("X-Goecs") != "1" {
		http.Error(w, "forbidden", 403)
		return
	}
	if r.URL.Path == "/cleanup" {
		handleCleanup(w, r)
		return
	}
	if r.URL.Path == "/file" {
		q := r.URL.Query()
		id, k, file := q.Get("id"), q.Get("key"), q.Get("file")
		if _, err := strconv.ParseUint(id, 10, 64); err != nil || !slices.Contains(modules, k) || (file != "report.json" && file != "output.log") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		http.ServeFile(w, r, filepath.Join(id, k, file))
		return
	}
	mu.Lock()
	defer mu.Unlock()
	if r.URL.Path == "/state" {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(state)
		return
	}
	if r.Method != "POST" {
		http.Error(w, "POST required", 405)
		return
	}
	if r.URL.Path == "/stop" {
		if stop != nil && r.URL.Query().Get("id") == state.Runs[0].ID {
			stop()
		}
		return
	}
	if r.URL.Path == "/settings" {
		var input struct {
			Language string
			Upload   *bool
			TimeZone *string
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input) != nil || input.Upload == nil || (input.Language != "zh" && input.Language != "en") {
			http.Error(w, "Invalid language or upload option", 400)
			return
		}
		next := state
		next.Settings.Language, next.Settings.Upload = input.Language, *input.Upload
		if input.TimeZone != nil {
			next.Settings.TimeZone = *input.TimeZone
			if _, err := loadZone(next.Settings.TimeZone); err != nil {
				http.Error(w, "invalid_time_zone", 400)
				return
			}
		}
		savePreferences(w, next)
		return
	}
	switch r.URL.Path {
	case "/run":
		var p Plan
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil || !p.valid() {
			http.Error(w, "请检查项目、时间和间隔", 400)
			return
		}
		if err := launch(p.Items, "手动"); err != nil {
			http.Error(w, err.Error(), 409)
		}
	case "/plan", "/plans", "/plans/toggle", "/plans/delete":
		handlePlan(w, r)
	case "/plans/undo":
		undoPlan(w, r)
	default:
		http.NotFound(w, r)
	}
}

// The caller holds mu. Keep the old state (including active run pointers)
// intact until the replacement has reached disk.
func savePreferences(w http.ResponseWriter, next State) bool {
	err := prepareState(next)
	if err == nil {
		err = os.Rename("state.tmp", "state.json")
	}
	if err != nil {
		log.Printf("save preferences: %v", err)
		http.Error(w, "save_failed", 500)
		return false
	}
	if state.Settings.TimeZone != next.Settings.TimeZone {
		undo = nil
	}
	state = next
	return true
}

func schedule() {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	var last int64
	var zone *time.Location
	for {
		select {
		case <-root.Done():
			return
		case t := <-tick.C:
			mu.Lock()
			if zone == nil || zone.String() != state.Settings.TimeZone {
				var err error
				zone, err = loadZone(state.Settings.TimeZone)
				if err != nil {
					mu.Unlock()
					log.Printf("schedule: %v", err)
					continue
				}
			}
			scheduleTick(t, zone, &last)
			mu.Unlock()
		}
	}
}
func main() {
	syscall.Umask(0077)
	addr, err := listenAddress()
	if err != nil {
		log.Fatal(err)
	}
	path, err := exec.LookPath("goecs")
	if err != nil {
		log.Fatal(err)
	}
	engine, err = filepath.Abs(path)
	if err != nil {
		log.Fatal(err)
	}
	state.Plans = []Plan{}
	state.Settings = Settings{Language: "zh", TimeZone: defaultTimeZone}
	if b, e := os.ReadFile("state.json"); e == nil {
		state, err = loadState(b)
		if err != nil {
			log.Fatal("invalid state")
		}
		for _, r := range state.Runs {
			backfillSpeed(r)
			if r.Status == "running" {
				r.Status = "interrupted"
				for i, s := range r.Steps {
					if s.Status == "running" || s.Status == "waiting" {
						r.Steps[i].Status = "interrupted"
					}
				}
			}
		}
		persist()
	} else if !os.IsNotExist(e) {
		log.Fatal(e)
	}
	var cancel context.CancelFunc
	root, cancel = signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer cancel()
	srv := http.Server{Addr: addr, Handler: http.NewCrossOriginProtection().Handler(http.HandlerFunc(handler)), ReadHeaderTimeout: 5 * time.Second}
	go schedule()
	go func() { <-root.Done(); srv.Shutdown(context.Background()) }()
	log.Print(addr)
	if err := srv.ListenAndServe(); err != http.ErrServerClosed {
		log.Fatal(err)
	}
	mu.Lock()
	mu.Unlock()
	workers.Wait()
}
