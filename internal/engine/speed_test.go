package engine

import "testing"

func TestSpeedStats(t *testing.T) {
	got := speedStats(`位置              上传速度   下载速度    延迟    丢包率
 Speedtest.net     0.00 Mbps   0.00 Mbps   1000.00 ms  100%
 电信Shanghai      101.30 Mbps  631.00 Mbps  10.50 ms    N/A
 Mobile Beijing    200.00 Mbps  240.00 Mbps  13.00 ms    1%
 | 网络峰值带宽 | > 631.00Mbps |
 invalid 5.00 Mbps N/A 10.00 ms`)
	if got == nil || got.Download != 435.50 || got.Upload != 150.65 || len(got.Nodes) != 2 {
		t.Fatalf("unexpected bandwidth summary: %+v", got)
	}
	if got.Nodes["Mobile Beijing"] != (SpeedPoint{Upload: 200, Download: 240}) {
		t.Fatal(got.Nodes)
	}
	odd := speedStats("Location Upload Speed Download Speed Latency PacketLoss\r\nA 0 Mbps 120 Mbps 20 ms\r\nB 12 Mbps 100 Mbps N/A\nC 11 Mbps 200 Mbps 5 ms")
	if odd == nil || odd.Download != 120 || odd.Upload != 11 || len(odd.Nodes) != 3 {
		t.Fatal(odd)
	}
	if speedStats("A 0.00 Mbps 0.00 Mbps 120 ms\n | Network | 32 Mbps | 3 Mbps |\nB -1.0 Mbps 10.00 Mbps 15 ms") != nil {
		t.Fatal("invalid rows produced measured values")
	}
}
