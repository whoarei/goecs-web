package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"time"
)

func interfaceIP(name string) (string, error) {
	dev, err := net.InterfaceByName(name)
	if err != nil || dev.Flags&net.FlagUp == 0 {
		return "", errors.New("指定网卡不存在或未连接")
	}
	list, err := dev.Addrs()
	if err != nil {
		return "", errors.New("无法读取指定网卡地址")
	}
	var selected string
	for _, address := range list {
		ip, _, err := net.ParseCIDR(address.String())
		if err != nil || ip.To4() == nil || ip.IsUnspecified() || ip.IsLinkLocalUnicast() {
			continue
		}
		if selected != "" && selected != ip.String() {
			return "", errors.New("该网卡有多个 IPv4 地址，请改用 --source 指定一个")
		}
		selected = ip.String()
	}
	if selected == "" {
		return "", errors.New("指定网卡没有可用的 IPv4 地址")
	}
	return selected, nil
}

func firstSlot(s string, now time.Time) (time.Time, error) {
	if s == "" {
		return now, nil
	}
	clock, err := time.Parse("15:04", s)
	if err != nil || s != clock.Format("15:04") {
		return time.Time{}, errors.New("--start 格式为 HH:MM，例如 19:00")
	}
	next := time.Date(now.Year(), now.Month(), now.Day(), clock.Hour(), clock.Minute(), 0, 0, now.Location())
	if next.Add(time.Minute).After(now) && !next.After(now) {
		return now, nil
	}
	if next.Before(now) {
		next = next.AddDate(0, 0, 1)
	}
	return next, nil
}

func schedule(ctx context.Context, slot time.Time, every time.Duration, count int, jsonMode bool, run func(context.Context) (report, error)) int {
	failed := false
	for n := 1; n <= count; n++ {
		if ctx.Err() != nil {
			return 130
		}
		if wait := time.Until(slot); wait > 0 {
			if !jsonMode {
				fmt.Fprintf(os.Stderr, "第 %d/%d 轮将于 %s 开始，按 Ctrl+C 停止。\n", n, count, slot.Format("2006-01-02 15:04:05 MST"))
			}
			select {
			case <-ctx.Done():
				return 130
			case <-time.After(wait):
			}
		}
		if ctx.Err() != nil {
			return 130
		}
		now := time.Now()
		if !jsonMode {
			fmt.Fprintf(os.Stderr, "[%s] 第 %d/%d 轮\n", now.Format("15:04:05"), n, count)
		}
		r, err := run(ctx)
		if errors.Is(err, context.DeadlineExceeded) && !r.Saved {
			err = errors.New("测速超时")
		}
		r.At = now
		r.Attempt = n
		if err != nil {
			failed = true
			r.Error = err.Error()
		}
		if ctx.Err() != nil && !r.Saved {
			r.Error = "已取消"
		}
		printReport(r, jsonMode)
		if ctx.Err() != nil {
			return 130
		}
		if errors.Is(err, invalidInvite) {
			return 1
		}
		if n == count {
			break
		}
		slot = slot.Add(every)
		// Keep the requested cadence. Never pile up transfers after a sleep or slow run.
		if lag := time.Since(slot); lag > 0 {
			missed := min(count-n, int(lag/every)+1)
			if !jsonMode {
				fmt.Fprintf(os.Stderr, "跳过已错过的 %d 轮。\n", missed)
			}
			failed = true
			n += missed
			slot = slot.Add(time.Duration(missed) * every)
		}
	}
	if failed {
		return 1
	}
	return 0
}
