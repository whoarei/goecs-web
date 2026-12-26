// Package librespeed manages a separate, unmodified speedtest-go process.
package librespeed

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Give the Linux backend one socket using its systemd socket-activation API.
// This avoids picking a free port, exposing its telemetry routes, or passing
// any of the dashboard environment to the child.
type backend struct {
	client  *http.Client
	scripts map[string][]byte
	dir     string
	cmd     *exec.Cmd
	exited  chan struct{}
}

func startBackend(ctx context.Context, binary string) (*backend, error) {
	dir, err := os.MkdirTemp("", "goecs-ls-")
	if err != nil {
		return nil, err
	}
	b := &backend{dir: dir, exited: make(chan struct{}), scripts: make(map[string][]byte)}
	ready := false
	defer func() {
		if !ready {
			b.stop()
		}
	}()
	path := filepath.Join(dir, "backend.sock")
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, err
	}
	l.SetUnlinkOnClose(false)
	defer l.Close()
	fd, err := l.File()
	if err != nil {
		return nil, err
	}
	defer fd.Close()
	const config = `bind_address=""
listen_port=""
proxyprotocol_port=0
database_type="none"
redact_ip_addresses=true
enable_tls=false
`
	if err := os.WriteFile(filepath.Join(dir, "settings.toml"), []byte(config), 0600); err != nil {
		return nil, err
	}
	// LISTEN_PID must match the backend's own PID. exec preserves the shell PID.
	cmd := exec.Command("/bin/sh", "-c", `export LISTEN_PID=$$; exec "$1" -c settings.toml`, "goecs", binary)
	cmd.Dir = dir
	cmd.Env = []string{"LISTEN_FDS=1", "HOME=" + dir, "PATH=/usr/bin:/bin"}
	cmd.ExtraFiles = []*os.File{fd}
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	b.cmd = cmd
	go func() { cmd.Wait(); close(b.exited) }()
	// Release the parent's descriptors now so startup fails promptly if the
	// child exits without accepting requests.
	l.Close()
	fd.Close()
	b.client = &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "unix", path)
			},
			DisableCompression: true, MaxIdleConnsPerHost: 12, ResponseHeaderTimeout: 20 * time.Second,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	probe, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for _, name := range []string{"speedtest.js", "speedtest_worker.js", "empty"} {
		res, err := b.request(probe, http.MethodGet, name, nil, 0)
		if err != nil {
			return nil, err
		}
		src, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
		res.Body.Close()
		if err != nil {
			return nil, err
		}
		if name != "empty" {
			if len(src) == 0 || len(src) >= 1<<20 || !strings.Contains(string(src), "LibreSpeed") {
				return nil, errors.New("incompatible LibreSpeed assets")
			}
			b.scripts[name] = src
		}
	}
	ready = true
	return b, nil
}

// Only fixed paths and a streamed body are sent upstream. Do not forward
// incoming credentials, query strings, IP headers or upstream CORS headers.
func (b *backend) request(ctx context.Context, method, path string, body io.Reader, length int64) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, "http://localhost/"+path, body)
	if err != nil {
		return nil, err
	}
	req.ContentLength = length
	res, err := b.client.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("backend HTTP %d", res.StatusCode)
	}
	return res, nil
}

func (b *backend) stop() {
	if b.client != nil {
		b.client.CloseIdleConnections()
	}
	if b.cmd != nil {
		b.cmd.Process.Kill()
		<-b.exited
	}
	os.RemoveAll(b.dir)
}
