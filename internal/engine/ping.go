package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type PingStats struct{ Count, Missing, P50, P95 int }

var point = regexp.MustCompile(`(电信|移动|联通)[^\s|]+[ \t]+([0-9]+)[ \t]*(?:\||$)`)

func pingStats(body string) map[string]PingStats {
	out := map[string]PingStats{}
	samples := map[string][]int{}
	for _, line := range strings.Split(body, "\n") {
		for _, m := range point.FindAllStringSubmatch(strings.TrimSpace(line), -1) {
			k := m[1]
			n, _ := strconv.Atoi(m[2])
			s := out[k]
			if n >= 9999 {
				s.Missing++
			} else {
				samples[k] = append(samples[k], n)
				s.Count++
			}
			out[k] = s
		}
	}
	for k, a := range samples {
		slices.Sort(a)
		s := out[k]
		s.P50 = a[(len(a)-1)/2]
		s.P95 = a[(len(a)*95-1)/100]
		out[k] = s
	}
	return out
}

func readPing(id string) map[string]PingStats {
	b, err := os.ReadFile(filepath.Join(id, "ping", "report.json"))
	var report struct{ Text string }
	if err != nil || json.Unmarshal(b, &report) != nil {
		return nil
	}
	return pingStats(report.Text)
}
