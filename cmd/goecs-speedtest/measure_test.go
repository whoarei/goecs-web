package main

import (
	"testing"
	"time"

	"goecs-web/internal/speedtestproto"
)

// Golden values from the stock speedtest-go v1.1.6 worker with fake XHR
// progress events and its 200ms clock. The first 1ms RTT must be ignored.
func TestWorkerParity(t *testing.T) {
	ping, jitter := pingStats([]int64{1, 114, 125, 114, 128, 149, 0, 126})
	if ping != 114 || jitter != 20.57 {
		t.Fatalf("ping/jitter %v/%v", ping, jitter)
	}
	p := speedtestproto.Settings(8, 8)
	if !p.Valid() || p.StreamsDown != 3 || p.StreamsUp != 2 || p.StaggerMS != 300 || p.Pings != 8 || p.UploadMiB != 2 || p.DownloadMiB != 8 || p.Factor != 1 || !p.Auto || p.PerformanceAPI {
		t.Fatal("worker profile changed")
	}
	for _, tt := range []struct {
		grace float64
		end   int
		rate  float64
	}{{p.DownWarmup, 5600, 28.40}, {p.UpWarmup, 6200, 25.91}} {
		start := time.Unix(0, 0)
		tracker := meter{start: start}
		var total int64
		for i := 1; i < 80; i++ {
			if i%4 == 0 {
				total += 1360000
			} else {
				total += 450000
			}
			rate, done := tracker.sample(start.Add(time.Duration(i*200)*time.Millisecond), total, tt.grace, 8, p)
			if done != (i*200 == tt.end) {
				t.Fatalf("grace %g completion at %d", tt.grace, i*200)
			}
			if done {
				if rate != tt.rate {
					t.Errorf("want %v Mbps, got %v", tt.rate, rate)
				}
				break
			}
		}
	}
}

func TestServerCannotSupplyArbitraryTransferSizes(t *testing.T) {
	p := speedtestproto.Settings(3, 15)
	if !p.Valid() {
		t.Fatal("bounds rejected")
	}
	p.UploadMiB = 1024
	if p.Valid() {
		t.Fatal("oversized payload accepted")
	}
}
