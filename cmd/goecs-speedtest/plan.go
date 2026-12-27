package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"time"

	"goecs-web/internal/speedtestproto"
)

// Only the managed poll and result confirmation are idempotent. Never
// repeat registration, latency probes, bulk traffic or rejected credentials.
func (t *tester) control(ctx context.Context, op, key string, dst any) error {
	var data []byte
	if op == "finish" {
		data, _ = json.Marshal(dst)
	}
	for retry := 0; ; retry++ {
		var b bytes.Buffer
		req, stop := context.WithTimeout(ctx, 10*time.Second)
		err := t.call(req, op, key, bytes.NewReader(data), int64(len(data)), &b)
		stop()
		if err == nil {
			if op != "finish" && json.Unmarshal(b.Bytes(), dst) != nil {
				return errors.New("服务器响应无效")
			}
			return nil
		}
		if t.claim == "" || (op != "next" && op != "finish") || retry >= 2 || !errors.Is(err, transportFailure) {
			return err
		}
		t.client.CloseIdleConnections()
		t.message("连接中断，正在重新确认本轮状态…")
		if err := sleep(ctx, time.Duration(retry+1)*time.Second); err != nil {
			return err
		}
	}
}

func (t *tester) abandon(op, key string) {
	ctx, stop := context.WithTimeout(context.Background(), 3*time.Second)
	defer stop()
	_ = t.call(ctx, op, key, nil, 0, io.Discard)
}

// Polling does not spend the 90-second transfer budget. Each successful
// grant sets a fresh cookie. A guest's queue ticket is not an invitation.
func (t *tester) acquire(ctx context.Context, key string, guest bool, legacySeconds int) (reply speedtestproto.Reply, err error) {
	op := "next"
	if guest {
		op = "start"
	}
	last := ""
	defer func() {
		if err != nil && guest && op == "next" {
			t.abandon("leave", key)
		}
	}()
	for {
		reply = speedtestproto.Reply{}
		if err = t.control(ctx, op, key, &reply); err != nil {
			return
		}
		switch reply.State {
		case "running", "":
			if len(t.client.Jar.Cookies(t.base)) == 0 {
				return reply, errors.New("缺少测速会话")
			}
			if reply.State == "" && op == "start" && guest {
				settings := speedtestproto.Settings(legacySeconds, legacySeconds)
				reply.Profile = &settings
			} else if reply.Profile == nil || !reply.Profile.Valid() || reply.Algorithm != speedtestproto.Algorithm {
				t.abandon("cancel", "")
				return reply, errors.New("测量参数版本不兼容，请重新复制命令")
			}
			return
		case "queued", "waiting", "limited":
			if guest {
				if !inviteKey.MatchString(reply.Ticket) {
					return reply, errors.New("无效的排队凭证")
				}
				key = reply.Ticket
			}
			op = "next"
			label := "等待服务器安排下一轮…"
			if reply.State == "queued" {
				label = fmt.Sprintf("正在排队，前方 %d 人。", max(0, reply.Position-1))
			}
			if reply.State == "limited" {
				label = "等待出口测速频率限制解除…"
			}
			if label != last {
				t.message(label)
				last = label
			}
			if err = sleep(ctx, time.Duration(max(100, min(reply.WaitMS, 10000)))*time.Millisecond); err != nil {
				return
			}
		default:
			return reply, errors.New("不支持的服务器计划状态")
		}
	}
}

func (t *tester) single(ctx context.Context, token string, seconds int) (report, error) {
	defer t.client.CloseIdleConnections()
	t.message("正在连接 " + t.base.Host + "…")
	grant, err := t.acquire(ctx, token, true, seconds)
	if err != nil {
		return report{Server: t.base.Host}, err
	}
	return t.perform(ctx, grant)
}

func runPlan(ctx context.Context, u *url.URL, code string, jsonMode bool) int {
	err := executePlan(ctx, u, code, jsonMode)
	if ctx.Err() != nil {
		fmt.Fprintln(os.Stderr, "已停止。")
		return 130
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func executePlan(ctx context.Context, u *url.URL, code string, jsonMode bool) error {
	first, err := newTester(u, "", !jsonMode)
	if err != nil {
		return err
	}
	defer first.client.CloseIdleConnections()
	first.message("GoECS · 正在登记临时测速客户端 " + u.Host)
	var e speedtestproto.Enrollment
	if err := first.control(ctx, "enroll", code, &e); err != nil {
		return err
	}
	if !inviteKey.MatchString(e.Key) || e.Plan.Count < 1 || e.Plan.Count > 1000 {
		return errors.New("服务器没有返回有效计划")
	}
	defer first.abandon("leave", e.Key)
	first.client.CloseIdleConnections()
	p := e.Plan
	first.message(fmt.Sprintf("共 %d 轮，间隔 %s，下载/上传上限 %d/%d 秒。按 Ctrl+C 停止。", p.Count, time.Duration(p.IntervalSeconds)*time.Second, p.DownloadSeconds, p.UploadSeconds))
	if p.StartAt != nil {
		first.message("计划开始 " + p.StartAt.Local().Format("2006-01-02 15:04:05 MST"))
	}
	addr := p.Network
	if addr != "" && net.ParseIP(addr) == nil {
		addr, err = interfaceIP(addr)
		if err != nil {
			return err
		}
	}
	t, err := newTester(u, addr, !jsonMode)
	if err != nil {
		return err
	}
	defer t.client.CloseIdleConnections()
	failures := 0
	for n := 1; n <= p.Count; n++ {
		t.claim = rand.Text()
		grant, err := t.acquire(ctx, e.Key, false, 0)
		if err != nil {
			return err
		}
		if grant.Attempt != n || grant.Profile.Download != p.DownloadSeconds || grant.Profile.Upload != p.UploadSeconds {
			return errors.New("授权轮次或测量时长与计划不符")
		}
		t.message(fmt.Sprintf("[%s] 第 %d/%d 轮", time.Now().Format("15:04:05"), n, p.Count))
		r, err := t.perform(ctx, grant)
		if err != nil {
			r.Error = err.Error()
			failures++
		}
		printReport(r, jsonMode)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, invalidInvite) {
			return err
		}
	}
	if failures > 0 {
		return fmt.Errorf("有 %d 轮未能保存", failures)
	}
	return nil
}

func (t *tester) perform(parent context.Context, g speedtestproto.Reply) (r report, err error) {
	ctx, cancel := context.WithTimeout(parent, 80*time.Second)
	defer cancel()
	r = report{At: time.Now(), Attempt: g.Attempt, Server: t.base.Host, Region: g.Region}
	defer func() {
		if !r.Saved {
			t.abandon("cancel", "")
		}
	}()
	params := *g.Profile
	t.message("正在测量延迟和抖动…")
	if err = t.latency(ctx, &r.metrics, params.Pings); err != nil {
		return
	}
	t.message(fmt.Sprintf("延迟 %.2f ms，抖动 %.2f ms。正在下载…", r.Ping, r.Jitter))
	if err = sleep(ctx, time.Second); err != nil {
		return
	}
	if r.Download, err = t.measure(ctx, "download", params); err != nil {
		return
	}
	t.message(fmt.Sprintf("下载 %.2f Mbps。正在上传…", r.Download))
	if err = sleep(ctx, time.Second); err != nil {
		return
	}
	if r.Upload, err = t.measure(ctx, "upload", params); err != nil {
		return
	}
	t.message(fmt.Sprintf("上传 %.2f Mbps。正在保存…", r.Upload))
	err = t.control(ctx, "finish", "", r.metrics)
	r.Saved = err == nil
	return
}
