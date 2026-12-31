// Command goecs-speedtest accepts a browser invitation or enrolls in a
// server-controlled plan using a short-lived, single-use code on stdin.
package main

import (
	"bufio"
	"context"
	"crypto/x509"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptrace"
	"net/url"
	"os"
	"os/signal"
	"regexp"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"goecs-web/internal/speedtestproto"

	"golang.org/x/term"
)

type metrics = speedtestproto.Metrics

//go:embed GO-LICENSE.txt
var goLicense string

type region = speedtestproto.Region
type report struct {
	At      time.Time
	Attempt int
	Error   string `json:",omitempty"`
	Server  string
	Region  region
	metrics
	Saved bool
}
type tester struct {
	base    *url.URL
	client  *http.Client
	verbose bool
	claim   string // stable only for the current managed round
	log     func(string)
}

var inviteKey = regexp.MustCompile(`^[a-zA-Z0-9_-]{16,128}$`)
var invalidInvite = errors.New("邀请无效或已过期，请重新复制链接")
var transportFailure = errors.New("连接失败或中断，请检查测速服务是否已开启、流量额度和网络路径")

var busy = errors.New("服务器正忙或同一出口已有测速")
var limited = errors.New("测速频率已达上限")
var networkUnavailable = errors.New("所选网络不可用")

func isLoopback(host string) bool {
	return net.ParseIP(host).IsLoopback() || host == "localhost"
}

func readInvite() (string, error) {
	fd := int(os.Stdin.Fd())
	if term.IsTerminal(fd) {
		fmt.Fprint(os.Stderr, "粘贴完整测速邀请链接（输入隐藏），然后回车：")
		b, err := term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
		return strings.TrimSpace(string(b)), err
	}
	s, err := bufio.NewReader(io.LimitReader(os.Stdin, 4097)).ReadString('\n')
	if err == io.EOF {
		err = nil
	}
	return strings.TrimSpace(strings.TrimPrefix(s, "\uFEFF")), err
}

func parseInvite(raw string) (*url.URL, string, error) {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 4096 || u.Hostname() == "" || u.User != nil || u.EscapedPath() != "/test/" || u.RawQuery != "" || u.ForceQuery || !inviteKey.MatchString(u.Fragment) {
		return nil, "", errors.New("需要管理页「复制测速链接」得到的完整链接，含 # 后的邀请内容")
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && isLoopback(u.Hostname())) {
		return nil, "", errors.New("只接受 HTTPS 邀请链接（本机回环调试除外）")
	}
	token := u.Fragment
	u.Fragment, u.RawFragment = "", ""
	return u, token, nil
}

func newTester(u *url.URL, source string, verbose bool) (*tester, error) {
	dialer := &net.Dialer{Timeout: 8 * time.Second, KeepAlive: 15 * time.Second}
	if source != "" {
		ip := net.ParseIP(source)
		if ip == nil {
			return nil, errors.New("--source 应填写本机网卡 IP 地址")
		}
		dialer.LocalAddr = &net.TCPAddr{IP: ip}
	}
	jar, _ := cookiejar.New(nil)
	tr := &http.Transport{
		DialContext: dialer.DialContext, ForceAttemptHTTP2: true, DisableCompression: true,
		TLSHandshakeTimeout: 8 * time.Second, ResponseHeaderTimeout: 10 * time.Second,
		MaxIdleConnsPerHost: 6, IdleConnTimeout: 20 * time.Second,
	}
	return &tester{base: u, verbose: verbose, client: &http.Client{Transport: tr, Jar: jar,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func (t *tester) message(s string) {
	if t.log != nil {
		t.log(s)
	}
	if t.verbose {
		fmt.Fprintln(os.Stderr, s)
	}
}

// Only control calls carry credentials. Transfer calls use the short-lived
// cookie. Redirects are never followed and there is no public telemetry.
func (t *tester) call(ctx context.Context, op, key string, body io.Reader, length int64, out io.Writer) error {
	method := http.MethodPost
	if op == "download" || op == "ping" {
		method = http.MethodGet
	}
	req, err := http.NewRequestWithContext(ctx, method, t.base.String()+op, body)
	if err != nil {
		return errors.New("链接无效")
	}
	req.Header.Set("User-Agent", "GoECS-Speedtest/2")
	req.Header.Set("Cache-Control", "no-store")
	if (op == "next" || op == "finish") && t.claim != "" {
		req.Header.Set("X-Goecs-Claim", t.claim)
	}
	if op == "start" {
		req.Header.Set("X-Goecs-Test", "cli")
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	if op == "upload" {
		req.Header.Set("Content-Type", "application/octet-stream")
	}
	if op == "finish" {
		req.Header.Set("Content-Type", "application/json")
	}
	if length > 0 {
		req.ContentLength = length
	}
	// A reset mid-handshake looks like a TCP read failure without a trace.
	// Only keep the stage, never connect addresses, headers or errors with URLs.
	var handshake atomic.Bool
	if op == "next" || op == "progress" || op == "enroll" || op == "finish" {
		trace := &httptrace.ClientTrace{
			TLSHandshakeStart: func() { handshake.Store(true) },
			GotConn:           func(httptrace.GotConnInfo) { handshake.Store(false) },
		}
		req = req.WithContext(httptrace.WithClientTrace(req.Context(), trace))
	}
	res, err := t.client.Do(req)
	if err != nil {
		cause := netFailure(err)
		if handshake.Load() && errors.Is(cause, transportFailure) {
			return fmt.Errorf("TLS 握手失败：%w", cause)
		}
		return cause
	}
	defer res.Body.Close()
	if (op == "finish" || op == "cancel" || op == "leave") && res.StatusCode == 204 {
		return nil
	}
	pending := res.StatusCode == 202 && (op == "start" || op == "next")
	if (!pending && res.StatusCode != http.StatusOK) || op == "finish" || op == "cancel" || op == "leave" {
		switch res.StatusCode {
		case 401, 403, 404, 410:
			if op == "start" || op == "next" || op == "enroll" || op == "progress" {
				return invalidInvite
			}
			return errors.New("邀请或会话无效，请确认服务仍开启、链接完整且出口 IP 未改变")
		case 409:
			return busy
		case 429:
			return limited
		case 422:
			return errors.New("传输或读数不完整，服务器未保存本次结果")
		case 408, 500, 502, 503, 504:
			return fmt.Errorf("HTTP %d，%w", res.StatusCode, transportFailure)
		default:
			return fmt.Errorf("服务器返回 HTTP %d，测速未确认", res.StatusCode)
		}
	}
	if op == "download" {
		if !strings.HasPrefix(res.Header.Get("Content-Type"), "application/octet-stream") {
			return errors.New("下载接口格式不匹配")
		}
		n, err := io.Copy(out, io.LimitReader(res.Body, 8<<20+1))
		if err != nil {
			return netFailure(err)
		}
		if n != 8<<20 {
			return fmt.Errorf("下载提前中断，%w", transportFailure)
		}
	} else {
		if _, err = io.Copy(out, io.LimitReader(res.Body, 8192)); err != nil {
			return netFailure(err)
		}
	}
	return nil
}

func netFailure(err error) error {
	var invalid x509.UnknownAuthorityError
	var mismatch x509.HostnameError
	var expired x509.CertificateInvalidError
	if errors.As(err, &invalid) || errors.As(err, &mismatch) || errors.As(err, &expired) {
		return errors.New("HTTPS 证书校验失败")
	}
	var dns *net.DNSError
	var network *net.OpError
	var timeout net.Error
	switch {
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.As(err, &dns):
		return fmt.Errorf("DNS 解析失败，%w", transportFailure)
	case strings.Contains(err.Error(), "TLS handshake timeout"):
		return fmt.Errorf("TLS 握手超时，%w", transportFailure)
	case errors.Is(err, syscall.ECONNREFUSED):
		return fmt.Errorf("TCP 连接被拒绝，%w", transportFailure)
	case errors.Is(err, syscall.ECONNRESET):
		return fmt.Errorf("TCP 连接被重置，%w", transportFailure)
	case errors.As(err, &network) && network.Op == "dial":
		return fmt.Errorf("TCP 建连失败，%w", transportFailure)
	case errors.As(err, &timeout) && timeout.Timeout():
		return fmt.Errorf("请求超时，%w", transportFailure)
	case errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF):
		return fmt.Errorf("对端提前关闭连接，%w", transportFailure)
	}
	return transportFailure
}

func printReport(r report, jsonMode bool) {
	if jsonMode {
		json.NewEncoder(os.Stdout).Encode(r)
		return
	}
	if r.Error != "" {
		fmt.Fprintln(os.Stderr, r.Error)
		return
	}
	var fields []string
	for _, v := range []string{r.Region.Country, r.Region.Province, r.Region.City, r.Region.ISP} {
		if v != "" && (len(fields) == 0 || fields[len(fields)-1] != v) {
			fields = append(fields, v)
		}
	}
	if len(fields) > 0 {
		fmt.Println("出口归属", strings.Join(fields, " · "))
	}
	fmt.Printf("下载 %.2f Mbps   上传 %.2f Mbps   延迟 %.2f ms   抖动 %.2f ms\n已保存至 %s 的测速记录。\n", r.Download, r.Upload, r.Ping, r.Jitter, r.Server)
}

func execute() int {
	licenses := flag.Bool("licenses", false, "显示 Go、x/term 和 x/sys 许可")
	local := localFlags()
	join := flag.Bool("join", false, "使用一次性接入码，计划由服务器下发")
	seconds := flag.Int("seconds", 8, "兼容旧服务器的测量秒数，当前版由服务器统一下发")
	source := flag.String("source", "", "指定本机出站网卡的 IP，默认走系统路由")
	iface := flag.String("interface", "", "指定本机网卡名，如 WLAN 或 eth0，按该网卡的 IPv4 发起")
	every := flag.Duration("every", 0, "两次开始时间的间隔，如 15m 或 1h，与 --count 配合")
	count := flag.Int("count", 1, "总轮数，含第一轮")
	start := flag.String("start", "", "首次开始时间，按客户端本地时间 HH:MM，默认立即开始")
	jsonMode := flag.Bool("json", false, "标准输出每轮打印一行 JSON")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "用法：goecs-speedtest [--interface WLAN] [--every 15m --count 4] [--start 19:00] [--json]\n运行后按提示粘贴完整测速邀请链接，也可通过标准输入提供一行。")
		fmt.Fprintln(os.Stderr, "已接入的设备可运行 goecs-speedtest --resume，或用 --menu 管理计划")
		flag.PrintDefaults()
	}
	for _, s := range os.Args[1:] {
		if strings.Contains(s, "#") || strings.Contains(s, "://") {
			fmt.Fprintln(os.Stderr, "请勿在命令行参数中提供邀请链接，请运行后粘贴。")
			return 2
		}
	}
	flag.Parse()
	if *licenses {
		fmt.Print(goLicense)
		return 0
	}
	signalCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *join || local.requested() {
		return local.execute(signalCtx, *join, *jsonMode, *iface, *source)
	}
	if flag.NArg() != 0 || *seconds < 3 || *seconds > 15 || *count < 1 || (*count > 1 && *every <= 0) || (*count == 1 && *every != 0) || (*iface != "" && *source != "") {
		flag.Usage()
		return 2
	}
	if *source != "" && net.ParseIP(*source) == nil {
		fmt.Fprintln(os.Stderr, "--source 应填写本机网卡 IP 地址")
		return 2
	}
	if *iface != "" {
		if _, err := interfaceIP(*iface); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
	}
	if _, err := firstSlot(*start, time.Now()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	line, err := readInvite()
	if err != nil {
		fmt.Fprintln(os.Stderr, "未能读取邀请链接。")
		return 2
	}
	u, token, err := parseInvite(line)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	first, _ := firstSlot(*start, time.Now())
	return schedule(signalCtx, first, *every, *count, *jsonMode, func(ctx context.Context) (report, error) {
		addr := *source
		if *iface != "" {
			var err error
			addr, err = interfaceIP(*iface)
			if err != nil {
				return report{Server: u.Host}, err
			}
		}
		// A fresh cookie jar, transport and session for every slot.
		t, err := newTester(u, addr, !*jsonMode)
		if err != nil {
			return report{Server: u.Host}, err
		}
		return t.single(ctx, token, *seconds)
	})
}
func main() { os.Exit(execute()) }
