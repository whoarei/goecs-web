package main

import (
	"encoding/json"
	"math"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type SpeedPoint struct {
	Download, Upload float64 // Mbps
}

type SpeedStats struct {
	SpeedPoint
	Nodes map[string]SpeedPoint
}

// GoECS v0.2.44 emits the upload column first in both languages. Require
// both columns and the latency column to avoid matching the peak summary.
var speedRow = regexp.MustCompile(`^(.+?)\s+([0-9]+(?:\.[0-9]+)?)\s+Mbps\s+([0-9]+(?:\.[0-9]+)?)\s+Mbps\s+(?:[0-9]+(?:\.[0-9]+)?\s+ms|N/A)(?:\s|$)`)

func median(values []float64) float64 {
	slices.Sort(values)
	n := len(values)
	if n%2 == 1 {
		return values[n/2]
	}
	return math.Round((values[n/2-1]+values[n/2])*50) / 100
}

func speedStats(text string) *SpeedStats {
	nodes := make(map[string]SpeedPoint)
	for line := range strings.SplitSeq(text, "\n") {
		row := speedRow.FindStringSubmatch(strings.TrimSpace(line))
		if row == nil {
			continue
		}
		up, err1 := strconv.ParseFloat(row[2], 64)
		down, err2 := strconv.ParseFloat(row[3], 64)
		if err1 != nil || err2 != nil || (up == 0 && down == 0) {
			continue
		}
		nodes[row[1]] = SpeedPoint{Upload: up, Download: down}
	}
	if len(nodes) == 0 {
		return nil
	}
	var up, down []float64
	for _, node := range nodes {
		up = append(up, node.Upload)
		down = append(down, node.Download)
	}
	return &SpeedStats{SpeedPoint: SpeedPoint{Upload: median(up), Download: median(down)}, Nodes: nodes}
}

func readSpeed(id string) *SpeedStats {
	if _, err := strconv.ParseUint(id, 10, 64); err != nil {
		return nil
	}
	file, err := os.OpenInRoot(".", id+"/speed/report.json")
	if err != nil {
		return nil
	}
	defer file.Close()
	var report struct{ Text string }
	if json.NewDecoder(file).Decode(&report) != nil {
		return nil
	}
	return speedStats(report.Text)
}

// Existing summaries survive file cleanup. Never try to reconstruct an
// absent report, or start the engine to fill a gap in a historical series.
func backfillSpeed(r *Run) {
	if r.Speed != nil || r.FilesCleared {
		return
	}
	for _, step := range r.Steps {
		if step.Key == "speed" {
			r.Speed = readSpeed(r.ID)
			return
		}
	}
}
