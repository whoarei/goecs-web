package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
)

type options struct {
	action, id string
	reset      bool
}

func localFlags() *options {
	o := new(options)
	for _, spec := range [][2]string{
		{"resume", "继续已登记的计划"}, {"once", "只执行当前已到期的一轮"}, {"status", "查看本地进度"}, {"pause", "暂停本机任务，保留接入授权"},
		{"menu", "打开客户端菜单"}, {"history", "查看本地测速记录"}, {"check", "检查所选网络、HTTPS 和授权，不测速"},
		{"list", "列出本机计划"}, {"interfaces", "列出可用网卡"}, {"background", "本次在后台运行"}, {"worker", "由后台启动器调用"},
		{"supervise", "监护本次后台任务"},
		{"autostart", "启用当前用户登录时恢复"}, {"disable-autostart", "取消登录时恢复"},
	} {
		flag.BoolFunc(spec[0], spec[1], func(value string) error {
			if o.action != "" || value != "true" {
				return errors.New("请只选择一个客户端操作")
			}
			o.action = spec[0]
			return nil
		})
	}
	flag.StringVar(&o.id, "profile", "", "指定本机计划 ID")
	flag.BoolVar(&o.reset, "default-network", false, "恢复默认网络")
	return o
}

func installedID() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	root, err := profileRoot()
	dir := filepath.Dir(exe)
	if err != nil || filepath.Dir(dir) != root || !inviteKey.MatchString(filepath.Base(dir)) {
		return ""
	}
	return filepath.Base(dir)
}

func (o *options) requested() bool {
	if len(os.Args) == 1 && installedID() != "" {
		o.action = "menu"
	}
	return o.action != "" || o.id != "" || o.reset
}

func profiles() ([]*profile, error) {
	root, err := profileRoot()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(root)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	var all []*profile
	for _, d := range entries {
		if d.IsDir() && inviteKey.MatchString(d.Name()) {
			p, err := loadProfile(filepath.Join(root, d.Name()))
			if err == nil {
				all = append(all, p)
			}
		}
	}
	return all, nil
}

func findProfile(id string) (*profile, error) {
	if id == "" {
		id = installedID()
	}
	if id != "" {
		if !inviteKey.MatchString(id) {
			return nil, errors.New("无效的计划 ID")
		}
		root, err := profileRoot()
		if err != nil {
			return nil, err
		}
		return loadProfile(filepath.Join(root, id))
	}
	all, err := profiles()
	if err != nil {
		return nil, err
	}
	if len(all) != 1 {
		return nil, errors.New("请先接入，或用 --list 查看计划并用 --profile 指定 ID")
	}
	return all[0], nil
}

func (o *options) execute(ctx context.Context, join, jsonMode bool, iface, source string) int {
	bad := flag.NArg() != 0 || iface != "" && source != "" || source != "" && net.ParseIP(source) == nil
	flag.Visit(func(f *flag.Flag) {
		if slices.Contains([]string{"start", "every", "count", "seconds"}, f.Name) {
			bad = true
		}
	})
	network := iface
	if source != "" {
		network = source
	}
	change := network != "" || o.reset
	if bad || o.reset && network != "" || change && !slices.Contains([]string{"resume", "once", "background"}, o.action) ||
		(join && (o.id != "" || change || o.action != "" && o.action != "background")) {
		fmt.Fprintln(os.Stderr, "接入和续测使用服务端计划。切换线路请单独使用 --resume --interface 或 --source。")
		return 2
	}
	err := o.dispatch(ctx, join, jsonMode, network)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			fmt.Fprintln(os.Stderr, "已停止本地执行。重新运行 --resume 可继续未完成的计划。")
			return 130
		}
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func (o *options) dispatch(ctx context.Context, join, jsonMode bool, network string) error {
	switch o.action {
	case "interfaces":
		return showInterfaces()
	case "list":
		all, err := profiles()
		if err != nil {
			return err
		}
		if len(all) == 0 {
			fmt.Println("尚无本机计划")
		}
		for _, p := range all {
			fmt.Printf("%s  %s  %s  已保存 %d/%d  %s\n", p.ID, p.Origin, display(p.Name), p.Completed, p.Plan.Count, p.Phase)
		}
		return nil
	}
	var p *profile
	var err error
	if join {
		line, err := readInvite()
		if err != nil {
			return errors.New("未能读取接入码")
		}
		u, code, err := parseInvite(line)
		if err != nil {
			return err
		}
		p, err = enroll(ctx, u, code)
		if err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "接入成功，计划共 %d 轮。已保存客户端，请保管好此目录。\n%s\n重新运行此程序可打开菜单。\n", p.Plan.Count, p.executable())
		if !jsonMode && p.ExpiresAt != nil && p.NextAt != nil {
			span := (p.Plan.Count-1)*p.Plan.IntervalSeconds + p.Plan.DownloadSeconds + p.Plan.UploadSeconds + 6
			if p.NextAt.Add(time.Duration(span) * time.Second).After(*p.ExpiresAt) {
				fmt.Fprintln(os.Stderr, "剩余开放时间不足以完成全部轮次，到期后将停止测速。")
			}
		}
		if o.action == "" {
			o.action = "resume"
		}
	} else {
		p, err = findProfile(o.id)
		if err != nil {
			return err
		}
	}
	if o.reset || network != "" {
		if err = p.setNetwork(network); err != nil {
			return err
		}
	}
	switch o.action {
	case "resume", "once", "worker":
		if p.finished() {
			p.status()
			return nil
		}
		err := p.resume(ctx, o.action == "once", jsonMode, o.action == "worker")
		if errors.Is(err, errRunning) {
			p.status()
			return nil
		}
		return err
	case "pause":
		return p.pause()
	case "status":
		p.status()
		return nil
	case "history":
		return p.history()
	case "check":
		return p.diagnose(ctx)
	case "background":
		return p.background()
	case "supervise":
		return p.supervise(ctx)
	case "autostart", "disable-autostart":
		if err := p.autostart(o.action == "autostart"); err != nil {
			return err
		}
		fmt.Println("登录启动设置已更新。当前运行的任务不受影响。")
		return nil
	default:
		return p.menu(ctx)
	}
}

func display(s string) string {
	return strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, s)
}

func reportLine(r report) string {
	if r.Error != "" {
		return fmt.Sprintf("第 %d 轮  %s", r.Attempt, r.Error)
	}
	return fmt.Sprintf("第 %d 轮  下载 %.2f Mbps  上传 %.2f Mbps  延迟 %.2f ms  抖动 %.2f ms", r.Attempt, r.Download, r.Upload, r.Ping, r.Jitter)
}

func (p *profile) status() {
	network := display(p.network())
	if network == "" {
		network = "系统默认"
	}
	mode := "未运行"
	if f, err := p.lock(); err == nil {
		f.Close()
	} else if errors.Is(err, errRunning) {
		mode = "运行中"
	}
	if p.finished() {
		mode = "已结束"
	}
	fmt.Printf("\nGoECS Speedtest · %s   %s\n%s   %s\n", display(p.Name), mode, p.Origin, network)
	missed := p.Started - p.Completed
	if p.State == "running" && missed > 0 {
		missed--
	}
	fmt.Printf("已启动 %d/%d  已保存 %d  未保存 %d  流量 %.2f MiB\n", p.Started, p.Plan.Count, p.Completed, missed, float64(p.Bytes)/(1<<20))
	if p.Plan.Count > 1 {
		fmt.Println("测速间隔", time.Duration(p.Plan.IntervalSeconds)*time.Second)
	}
	if p.ExpiresAt != nil && !p.finished() {
		fmt.Println("上次确认的截止时间", p.localTime(p.ExpiresAt).Local().Format("2006-01-02 15:04:05"))
	}
	fmt.Println("最近状态", display(p.Phase))
	if p.NextAt != nil && !p.finished() {
		fmt.Println("下次可测速", p.localTime(p.NextAt).Local().Format("2006-01-02 15:04:05"))
	}
	if v := p.Last; v != nil {
		fmt.Println("最近保存", v.At.Local().Format("01-02 15:04:05"), display(v.Province+" "+v.City+" "+v.ISP))
		fmt.Println(reportLine(report{Attempt: v.Attempt, metrics: v.Metrics}))
	}
}

func (p *profile) history() error {
	files, err := os.ReadDir(p.dir)
	if err != nil {
		return err
	}
	found := false
	for _, e := range files {
		if _, err = time.Parse("2006-01-02.log", e.Name()); err != nil || !e.Type().IsRegular() {
			continue
		}
		file, err := os.Open(filepath.Join(p.dir, e.Name()))
		if err != nil {
			return err
		}
		scan := bufio.NewScanner(file)
		for scan.Scan() {
			if strings.Contains(scan.Text(), resultMarker) {
				fmt.Println(e.Name()[:10], scan.Text())
				found = true
			}
		}
		file.Close()
		if scan.Err() != nil {
			return scan.Err()
		}
	}
	if !found {
		fmt.Println("暂无本地测速记录")
	}
	fmt.Println("详细日志目录", p.dir)
	return nil
}

func (p *profile) pause() error {
	if p.finished() {
		return nil
	}
	if err := writePrivate(filepath.Join(p.dir, "pause"), nil); err != nil {
		return err
	}
	fmt.Println("已请求暂停。可用 --resume 恢复。")
	return nil
}

func (p *profile) setNetwork(value string) error {
	if p.Plan.Network != "" {
		return errors.New("管理员已指定线路，请在管理端更改计划")
	}
	if value != "" && net.ParseIP(value) == nil {
		if _, err := interfaceIP(value); err != nil {
			return err
		}
	}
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
	p.Network = value
	return p.save()
}

func showInterfaces() error {
	ifaces, err := net.Interfaces()
	if err != nil {
		return err
	}
	for _, i := range ifaces {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		list, _ := i.Addrs()
		for _, a := range list {
			ip, _, _ := net.ParseCIDR(a.String())
			if ip.To4() != nil && !ip.IsLinkLocalUnicast() {
				fmt.Printf("%s  %s  %s\n", i.Name, interfaceKind(i), ip)
			}
		}
	}
	return nil
}

func (p *profile) diagnose(ctx context.Context) error {
	key, err := p.key()
	if err != nil {
		return err
	}
	t, err := p.tester(false)
	if err != nil {
		return err
	}
	defer t.client.CloseIdleConnections()
	start := time.Now()
	if err = p.sync(ctx, t, key); err != nil {
		return err
	}
	fmt.Printf("连接成功，已核对设备授权，耗时 %d ms。未申请测速。\n", time.Since(start).Milliseconds())
	r := p.Exit
	if place := strings.TrimSpace(display(strings.Join([]string{r.Country, r.Province, r.City, r.ISP}, " "))); place != "" {
		fmt.Println("本次出口估算", place)
	}
	p.status()
	return nil
}

func (p *profile) menu(ctx context.Context) error {
	input := bufio.NewScanner(os.Stdin)
	for {
		current, err := loadProfile(p.dir)
		if err != nil {
			return err
		}
		p = current
		p.status()
		fmt.Println("\n[1] 继续测速    [2] 仅测当前轮    [3] 暂停测速    [4] 查看历史")
		fmt.Println("[5] 网络诊断    [6] 切换网卡      [7] 后台运行    [0] 退出菜单")
		fmt.Print("请选择 > ")
		if !input.Scan() {
			return input.Err()
		}
		switch strings.TrimSpace(input.Text()) {
		case "0":
			return nil
		case "1", "2":
			err = p.resume(ctx, strings.TrimSpace(input.Text()) == "2", false, false)
			if ctx.Err() != nil {
				return ctx.Err()
			}
		case "3":
			err = p.pause()
		case "4":
			err = p.history()
		case "5":
			err = p.diagnose(ctx)
		case "6":
			if err = showInterfaces(); err == nil {
				fmt.Print("输入网卡名或 IP，留空使用系统默认 > ")
				if !input.Scan() {
					return input.Err()
				}
				err = p.setNetwork(strings.TrimSpace(input.Text()))
			}
		case "7":
			err = p.background()
		default:
			fmt.Println("请选择 0–7")
		}
		if err != nil {
			fmt.Println(err)
		}
	}
}
