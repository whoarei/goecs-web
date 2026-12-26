package librespeed

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

type Metrics struct{ Download, Upload, Ping, Jitter float64 }
type Sample struct {
	At time.Time
	Region
	Metrics
	Received, Sent int64 // bytes at the server, excluding HTTP headers
	IPv6           bool
}

const maxHistory = 5000

type history struct {
	file    string
	samples []Sample
}

func readHistory(dir string) (history, error) {
	h := history{file: filepath.Join(dir, "librespeed.json")}
	data, err := os.ReadFile(h.file)
	if errors.Is(err, os.ErrNotExist) {
		return h, nil
	}
	if err != nil {
		return h, err
	}
	if err = json.Unmarshal(data, &h.samples); err != nil {
		return h, err
	}
	return h, nil
}

// Serialize complete samples only. Never persist addresses, access links,
// incomplete client submissions or open/closed state.
func (h *history) append(s Sample) error {
	next := make([]Sample, min(maxHistory, len(h.samples)+1))
	next[0] = s
	copy(next[1:], h.samples)
	b, err := json.Marshal(next)
	if err != nil {
		return err
	}
	tmp := h.file + ".tmp"
	if err := os.WriteFile(tmp, b, 0600); err != nil {
		return err
	}
	if err := os.Rename(tmp, h.file); err != nil {
		return err
	}
	h.samples = next
	return nil
}
