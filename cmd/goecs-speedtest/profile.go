package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"goecs-web/internal/speedtestproto"
)

// A folder belongs to exactly one enrollment. The invitation, session cookie
// and round claim are never saved. The device credential lives in a separate
// owner-only file and is never part of status, log or history output.
type profile struct {
	speedtestproto.Progress
	Origin  string
	Plan    speedtestproto.Plan
	Network string // optional local choice when the plan uses the default route
	Updated time.Time
	Phase   string
	dir     string
	logDay  string
}

func profileRoot() (string, error) {
	base := os.Getenv("XDG_DATA_HOME")
	if runtime.GOOS == "windows" {
		base = os.Getenv("LOCALAPPDATA")
	} else if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, ".local", "share")
	}
	if !filepath.IsAbs(base) {
		return "", errors.New("找不到当前用户的应用数据目录")
	}
	return filepath.Join(base, "goecs-speedtest"), nil
}

func (p *profile) executable() string {
	name := "goecs-speedtest"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(p.dir, name)
}

func writePrivate(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".update-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func (p *profile) save() error {
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return writePrivate(filepath.Join(p.dir, "plan.json"), data)
}

func (p *profile) accessPath() string { return filepath.Join(p.dir, "access") }

func (p *profile) key() (string, error) {
	data, err := os.ReadFile(p.accessPath())
	if err != nil {
		return "", errors.New("此计划没有可用的接入凭据")
	}
	plain, err := unprotect(data)
	if err != nil {
		return "", errors.New("请使用原 Windows 账户恢复计划")
	}
	origin, key, ok := strings.Cut(string(plain), "\n")
	if !ok || origin != p.Origin || !inviteKey.MatchString(key) {
		return "", errors.New("计划与本地凭据不匹配")
	}
	return key, nil
}

func (p *profile) base() (*url.URL, error) {
	u, err := url.Parse(p.Origin)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Path != "" || u.Scheme+"://"+u.Host != p.Origin ||
		(u.Scheme != "https" && !(u.Scheme == "http" && isLoopback(u.Hostname()))) {
		return nil, errors.New("无效的测速服务器地址")
	}
	u.Path = "/test/"
	return u, nil
}

func validPlan(p speedtestproto.Plan) bool {
	return p.Count >= 1 && p.Count <= 1000 && p.IntervalSeconds >= 0 && p.IntervalSeconds <= 86400 &&
		(p.Count == 1 || p.IntervalSeconds >= p.DownloadSeconds+p.UploadSeconds+9) &&
		speedtestproto.Settings(p.DownloadSeconds, p.UploadSeconds).Valid()
}

func installProfile(u *url.URL, e speedtestproto.Enrollment) (*profile, error) {
	if !inviteKey.MatchString(e.Key) || !inviteKey.MatchString(e.ID) || !validPlan(e.Plan) || e.Now.IsZero() {
		return nil, errors.New("服务器未返回可恢复的测速计划")
	}
	root, err := profileRoot()
	if err != nil {
		return nil, err
	}
	p := &profile{Origin: u.Scheme + "://" + u.Host, Plan: e.Plan, Progress: e.Progress, Updated: time.Now(), Phase: "已登记", dir: filepath.Join(root, e.ID)}
	if _, err = p.base(); err != nil {
		return nil, err
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	// Never overwrite another installation, even if the server repeats an ID.
	if err = os.Mkdir(p.dir, 0700); err != nil {
		return nil, err
	}
	ready := false
	defer func() {
		if !ready {
			os.Remove(p.accessPath())
			os.Remove(p.executable())
			os.Remove(p.dir)
		}
	}()
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	src, err := os.Open(exe)
	if err != nil {
		return nil, err
	}
	defer src.Close()
	dst, err := os.OpenFile(p.executable(), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
	if err != nil {
		return nil, err
	}
	_, err = io.Copy(dst, src)
	if closeErr := dst.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return nil, err
	}
	protected, err := protect([]byte(p.Origin + "\n" + e.Key))
	if err != nil {
		return nil, err
	}
	if err = writePrivate(p.accessPath(), protected); err != nil {
		return nil, err
	}
	if err = p.save(); err != nil {
		return nil, err
	}
	ready = true
	return p, nil
}

func loadProfile(dir string) (*profile, error) {
	data, err := os.ReadFile(filepath.Join(dir, "plan.json"))
	if err != nil {
		return nil, err
	}
	p := &profile{dir: dir}
	if json.Unmarshal(data, p) != nil || !validPlan(p.Plan) || !inviteKey.MatchString(p.ID) || p.ID != filepath.Base(dir) {
		return nil, errors.New("本地计划损坏")
	}
	if _, err = p.base(); err != nil {
		return nil, err
	}
	return p, nil
}

func (p *profile) lock() (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(p.dir, "run.lock"), os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return nil, err
	}
	if err = tryLock(f); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func (p *profile) paused() bool {
	_, err := os.Stat(filepath.Join(p.dir, "pause"))
	return err == nil
}

func (p *profile) localTime(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return p.Updated.Add(t.Sub(p.Now)).Round(0)
}

func (p *profile) network() string {
	if p.Plan.Network != "" {
		return p.Plan.Network
	}
	return p.Network
}

// Only messages built by this client are accepted. No raw HTTP error,
// response body, invitation or command line is ever written here.
func (p *profile) log(message string) {
	now := time.Now()
	day := now.Format("2006-01-02")
	if p.logDay != day {
		p.pruneLogs(now)
		p.logDay = day
	}
	f, err := os.OpenFile(filepath.Join(p.dir, day+".log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err == nil {
		fmt.Fprintln(f, now.Format("15:04:05"), message)
		f.Close()
	}
}

func (p *profile) pruneLogs(now time.Time) {
	entries, _ := os.ReadDir(p.dir)
	for _, e := range entries {
		day, err := time.ParseInLocation("2006-01-02.log", e.Name(), now.Location())
		if err == nil && day.AddDate(0, 0, 30).Before(now) && e.Type().IsRegular() {
			os.Remove(filepath.Join(p.dir, e.Name()))
		}
	}
}

var errRunning = errors.New("该计划已在运行，请先暂停")

func (p *profile) background() error {
	if p.finished() {
		return errors.New("计划已经结束")
	}
	lock, err := p.lock()
	if err != nil {
		return err
	}
	if err = os.Remove(filepath.Join(p.dir, "pause")); err != nil && !os.IsNotExist(err) {
		lock.Close()
		return err
	}
	cmd := exec.Command(p.executable(), "--supervise")
	cmd.Dir = p.dir
	detach(cmd)
	lock.Close()
	if err = cmd.Start(); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "已在后台启动，进程 %d。使用 --status 查看进度，--pause 暂停。\n", cmd.Process.Pid)
	return cmd.Process.Release()
}

// Only an explicit background launch starts this session-scoped supervisor.
// A requested stop, normal CLI failure or a duplicate launch never restarts.
func (p *profile) supervise(ctx context.Context) error {
	for retries := 0; retries <= 3; retries++ {
		if p.paused() || ctx.Err() != nil {
			return nil
		}
		cmd := exec.CommandContext(ctx, p.executable(), "--worker")
		cmd.Dir = p.dir
		detach(cmd)
		err := cmd.Run()
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() == 1 || exit.ExitCode() == 130 || retries == 3 {
			return err
		}
		p.log(fmt.Sprintf("后台进程异常退出（%d），即将恢复（%d/3）", exit.ExitCode(), retries+1))
		if err := sleep(ctx, retryDelay(retries)); err != nil {
			return err
		}
	}
	return nil
}
