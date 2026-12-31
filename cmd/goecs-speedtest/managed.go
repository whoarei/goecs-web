package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"goecs-web/internal/speedtestproto"
)

func enroll(ctx context.Context, u *url.URL, code string) (*profile, error) {
	client, err := newTester(u, "", false)
	if err != nil {
		return nil, err
	}
	defer client.client.CloseIdleConnections()
	var e speedtestproto.Enrollment
	if err = client.control(ctx, "enroll", code, &e); err != nil {
		return nil, fmt.Errorf("登记失败：%w", err)
	}
	return installProfile(u, e)
}

// Do not rely on monotonic time across system suspend. These are local
// timers only. Early wakeups never contact the test server.
func waitUntil(ctx context.Context, until time.Time) error {
	until = until.Round(0)
	for {
		left := time.Until(until)
		if left <= 0 {
			return ctx.Err()
		}
		if err := sleep(ctx, min(left, 5*time.Second)); err != nil {
			return err
		}
	}
}

func retryDelay(n int) time.Duration {
	steps := [...]time.Duration{3, 5, 10, 30, 60}
	return steps[min(n, len(steps)-1)] * time.Second
}

func (p *profile) tester(verbose bool) (*tester, error) {
	u, err := p.base()
	if err != nil {
		return nil, err
	}
	source := p.network()
	if source != "" && net.ParseIP(source) == nil {
		source, err = interfaceIP(source)
		if err != nil {
			return nil, fmt.Errorf("%w：%s", networkUnavailable, err)
		}
	}
	return newTester(u, source, verbose)
}

func (p *profile) phase(s string) error {
	p.Phase = s
	p.log(s)
	return p.save()
}

func (p *profile) finished() bool {
	return p.State == "done" || p.State == "partial" || p.State == "stopped"
}

// Only retry operations that cannot consume another attempt. A lost
// admission response is retried with its original claim, not a new claim.
func (p *profile) retry(ctx context.Context, verbose bool, op string, fn func(*tester) error) error {
	for n := 0; ; n++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		t, err := p.tester(verbose)
		if err == nil {
			t.log = p.log
			err = fn(t)
			t.client.CloseIdleConnections()
		}
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !errors.Is(err, transportFailure) && !errors.Is(err, networkUnavailable) && !errors.Is(err, busy) && !errors.Is(err, limited) {
			return fmt.Errorf("%s失败：%w", op, err)
		}
		delay := retryDelay(n)
		if end := p.localTime(p.ExpiresAt); !end.IsZero() {
			if !end.After(time.Now()) {
				return errors.New("已到上次确认的开放截止时间，无法连接。如已延长，请再次运行")
			}
			delay = min(delay, time.Until(end))
		}
		msg := fmt.Sprintf("%s失败：%s。%s 后重试（第 %d 次）", op, err, delay.Round(time.Second), n+1)
		if verbose {
			fmt.Fprintln(os.Stderr, msg)
		}
		if err = p.phase(msg); err != nil {
			return err
		}
		if err = waitUntil(ctx, time.Now().Add(delay)); err != nil {
			return err
		}
	}
}

func (p *profile) sync(ctx context.Context, t *tester, key string) error {
	var s speedtestproto.Progress
	if err := t.control(ctx, "progress", key, &s); err != nil {
		return err
	}
	if s.ID != p.ID || s.Now.IsZero() || s.Started < p.Started || s.Started > p.Plan.Count ||
		s.Completed < p.Completed || s.Completed > s.Started || s.Bytes < 0 {
		return errors.New("服务端进度与本地计划不一致")
	}
	p.Progress = s
	p.Updated = time.Now()
	return nil
}

func (p *profile) next() time.Time {
	next := p.localTime(p.NextAt)
	// If an extension was granted since the last sync, learn it at the old
	// boundary. Otherwise do not wait beyond the window.
	if end := p.localTime(p.ExpiresAt); !end.IsZero() && end.Before(next) {
		return end
	}
	return next
}

const resultMarker = "[结果] "

func (p *profile) measureRound(ctx context.Context, t *tester, key, claim string, jsonMode bool) error {
	t.claim = claim
	grant, err := t.acquire(ctx, key, false, 0)
	if err != nil {
		return err
	}
	if grant.Attempt <= p.Started || grant.Attempt > p.Plan.Count || grant.Profile.Download != p.Plan.DownloadSeconds || grant.Profile.Upload != p.Plan.UploadSeconds {
		t.abandon("cancel", "")
		return errors.New("授权轮次或测量时长与计划不符")
	}
	p.Started, p.State, p.NextAt = grant.Attempt, "running", nil
	msg := fmt.Sprintf("第 %d/%d 轮测速", p.Started, p.Plan.Count)
	if err = p.phase(msg); err != nil {
		t.abandon("cancel", "")
		return err
	}
	if !jsonMode {
		fmt.Fprintln(os.Stderr, msg)
	}
	r, err := t.perform(ctx, grant)
	if err != nil {
		r.Error = err.Error()
	}
	printReport(r, jsonMode)
	p.log(resultMarker + reportLine(r))
	// Even a failed transfer was a real grant. Never re-run it. The following
	// sync will also recover a successfully saved result whose reply was lost.
	return nil
}

func (p *profile) run(ctx context.Context, key string, once, jsonMode bool) error {
	ran := false
	for {
		err := p.retry(ctx, !jsonMode, "同步进度", func(t *tester) error { return p.sync(ctx, t, key) })
		if err != nil {
			return err
		}
		if p.finished() {
			if p.Completed != p.Plan.Count {
				return fmt.Errorf("计划结束，已保存 %d/%d 轮", p.Completed, p.Plan.Count)
			}
			return nil
		}
		if once && ran {
			return nil
		}
		next := p.next()
		if next.After(time.Now()) {
			s := "等待下一轮，预计 " + next.Local().Format("2006-01-02 15:04:05")
			if !jsonMode {
				fmt.Fprintln(os.Stderr, s)
			}
			if err = p.phase(s); err != nil {
				return err
			}
			if once {
				return nil
			}
			if err = waitUntil(ctx, next); err != nil {
				return err
			}
			if end := p.localTime(p.ExpiresAt); !end.IsZero() && !end.After(time.Now()) {
				continue
			}
		}
		if p.State == "running" {
			// A previous process may have exited mid-transfer. Its session expires
			// independently. Reconcile before asking for another grant.
			if err = p.phase("等待上次已授权的测速结束"); err != nil {
				return err
			}
			if err = sleep(ctx, 5*time.Second); err != nil {
				return err
			}
			continue
		}
		claim := rand.Text()
		if err = p.retry(ctx, !jsonMode, "申请测速", func(t *tester) error {
			return p.measureRound(ctx, t, key, claim, jsonMode)
		}); err != nil {
			return err
		}
		ran = true
	}
}

// A pause only affects this installation. The device key is retained until
// a terminal server response or completion.
func (p *profile) resume(ctx context.Context, once, jsonMode, worker bool) error {
	lock, err := p.lock()
	if err != nil {
		return err
	}
	defer lock.Close()
	current, err := loadProfile(p.dir)
	if err != nil {
		return err
	}
	*p = *current
	if p.finished() || worker && p.paused() {
		return nil
	}
	if !worker {
		if err = os.Remove(filepath.Join(p.dir, "pause")); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	key, err := p.key()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if p.paused() {
					cancel()
					return
				}
			}
		}
	}()
	err = p.run(ctx, key, once, jsonMode)
	status := "已暂停，可继续测速"
	switch {
	case errors.Is(err, invalidInvite):
		p.State = "stopped"
		status = "授权已失效"
	case p.finished():
		status = fmt.Sprintf("计划结束，已保存 %d/%d 轮", p.Completed, p.Plan.Count)
	case ctx.Err() != nil:
		err = ctx.Err()
	case err != nil:
		status = err.Error()
	}
	if saveErr := p.phase(status); saveErr != nil {
		return saveErr
	}
	if p.finished() {
		if removeErr := os.Remove(p.accessPath()); removeErr != nil && !os.IsNotExist(removeErr) {
			return removeErr
		}
	}
	if !jsonMode && err == nil {
		fmt.Fprintln(os.Stderr, status)
	}
	return err
}
