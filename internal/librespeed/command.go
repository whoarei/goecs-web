package librespeed

import (
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

//go:embed bundle/* bootstrap/*
var assets embed.FS

type program struct {
	file string
	size int64
	hash string
}

var programs = sync.OnceValue(func() map[string]program {
	p := map[string]program{}
	for _, arch := range []string{"linux-amd64", "linux-arm64", "windows-amd64", "windows-arm64"} {
		name := "bundle/goecs-speedtest-" + arch
		if strings.HasPrefix(arch, "windows-") {
			name += ".exe"
		}
		f, err := assets.Open(name)
		if err != nil {
			continue
		}
		h := sha256.New()
		n, err := io.Copy(h, f)
		f.Close()
		if err == nil && n > 0 {
			p[arch] = program{file: name, size: n, hash: hex.EncodeToString(h.Sum(nil))}
		}
	}
	return p
})

// Only literal origin characters are allowed in shell templates. Neither
// admin-supplied labels nor interface names enter a command. The one-use
// code is short lived, is never part of a URL on the wire and is exchanged
// over stdin. The per-plan credential never appears in the command.
var safeOrigin = regexp.MustCompile(`^https?://[a-zA-Z0-9.\-:\[\]]+$`)

func canBootstrap(origin, os string) bool {
	if !safeOrigin.MatchString(origin) || !(strings.HasPrefix(origin, "https://") || strings.HasPrefix(origin, "http://127.0.0.1:") || strings.HasPrefix(origin, "http://[::1]:") || strings.HasPrefix(origin, "http://localhost:")) {
		return false
	}
	if os != "linux" && os != "windows" {
		return false
	}
	p := programs()
	return p[os+"-amd64"].size > 0 && p[os+"-arm64"].size > 0
}

func command(origin, os, code string, background bool) string {
	if !canBootstrap(origin, os) {
		return ""
	}
	b, err := assets.ReadFile("bootstrap/" + os + ".txt")
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	for i, line := range lines {
		lines[i] = strings.TrimSpace(line)
	}
	mode := ""
	if background {
		mode = " --background"
	}
	return strings.NewReplacer("@MODE@", mode, "@ORIGIN@", origin, "@CODE@", code,
		"@AMD64@", programs()[os+"-amd64"].hash, "@ARM64@", programs()[os+"-arm64"].hash,
	).Replace(strings.Join(lines, " "))
}

func bearer(r *http.Request) string {
	s, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || len(s) > 128 {
		return ""
	}
	return s
}
func matches(a, b string) bool {
	return a != "" && b != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func (w *window) downloadClient(out http.ResponseWriter, r *http.Request, arch string) {
	p, ok := programs()[arch]
	if !ok {
		http.NotFound(out, r)
		return
	}
	f, err := assets.Open(p.file)
	if err != nil {
		http.NotFound(out, r)
		return
	}
	defer f.Close()
	w.mu.Lock()
	w.expire(time.Now())
	c := w.byCode(bearer(r))
	if w.window != w || c == nil || c.State != "issued" || !strings.HasPrefix(arch, c.Platform+"-") {
		w.mu.Unlock()
		http.NotFound(out, r)
		return
	}
	// Charge a single download even if the recipient abandons it.
	if p.size >= w.LimitMiB*mib-w.used {
		w.mu.Unlock()
		http.Error(out, "quota", 409)
		return
	}
	w.used += p.size
	c.State = "downloaded"
	w.mu.Unlock()
	out.Header().Set("Content-Type", "application/octet-stream")
	out.Header().Set("Content-Length", fmt.Sprint(p.size))
	io.Copy(out, f)
}
