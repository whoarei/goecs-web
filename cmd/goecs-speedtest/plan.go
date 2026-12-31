package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
				return fmt.Errorf("服务器响应无效：%w", transportFailure)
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
	queued := false
	defer func() {
		if err != nil && queued && (guest || ctx.Err() != nil) {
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
			queued = reply.State == "queued"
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
			limit := 10000
			if !guest && reply.State == "waiting" {
				limit = 86400000
			}
			if err = waitUntil(ctx, time.Now().Add(time.Duration(max(100, min(reply.WaitMS, limit)))*time.Millisecond)); err != nil {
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

func (t *tester) perform(parent context.Context, g speedtestproto.Reply) (r report, err error) {
	ctx, cancel := context.WithTimeout(parent, 80*time.Second)
	defer cancel()
	r = report{At: time.Now(), Attempt: g.Attempt, Server: t.base.Host, Region: g.Region}
	defer func() {
		if !r.Saved {
			t.abandon("cancel", "")
		}
	}()
	stage := "延迟测量"
	defer func() {
		if err != nil {
			err = fmt.Errorf("%s失败：%w", stage, err)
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
	stage = "下载"
	if r.Download, err = t.measure(ctx, "download", params); err != nil {
		return
	}
	t.message(fmt.Sprintf("下载 %.2f Mbps。正在上传…", r.Download))
	if err = sleep(ctx, time.Second); err != nil {
		return
	}
	stage = "上传"
	if r.Upload, err = t.measure(ctx, "upload", params); err != nil {
		return
	}
	t.message(fmt.Sprintf("上传 %.2f Mbps。正在保存…", r.Upload))
	stage = "保存结果"
	err = t.control(ctx, "finish", "", r.metrics)
	r.Saved = err == nil
	return
}
