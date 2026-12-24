package engine

import "testing"

func TestInterfaceTraffic(t *testing.T) {
	before := parseCounters("Inter-| Receive | Transmit\n lo: 9 0 0 0 0 0 0 0 9 0 0 0 0 0 0 0\n eth0: 10 0 0 0 0 0 0 0 20 0 0 0 0 0 0 0")
	after := parseCounters("eth0: 1010 0 0 0 0 0 0 0 242 0 0 0 0 0 0 0")
	if got := trafficDelta(before, after); got == nil || *got != (InterfaceTraffic{1000, 222}) {
		t.Fatal(got)
	}
	if trafficDelta(after, before) != nil || trafficDelta(before, nil) != nil || trafficDelta(before, before) != nil || parseCounters("eth0: invalid") != nil {
		t.Fatal("invalid counters")
	}
	before["tun0"] = InterfaceTraffic{}
	after["tun0"] = InterfaceTraffic{RX: 42}
	if trafficDelta(before, after) != nil {
		t.Fatal("ambiguous multi-interface measurement")
	}
}
