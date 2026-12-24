package engine

import (
	"os"
	"strconv"
	"strings"
)

// InterfaceTraffic covers the speed step's time window, including concurrent
// traffic in the same network namespace. It is not process-level accounting.
type InterfaceTraffic struct {
	RX, TX uint64
}

func readCounters() map[string]InterfaceTraffic {
	b, err := os.ReadFile("/proc/net/dev")
	if err != nil {
		return nil
	}
	return parseCounters(string(b))
}

func parseCounters(body string) map[string]InterfaceTraffic {
	result := make(map[string]InterfaceTraffic)
	for line := range strings.SplitSeq(body, "\n") {
		name, fields, ok := strings.Cut(line, ":")
		name = strings.TrimSpace(name)
		if !ok || name == "lo" {
			continue
		}
		f := strings.Fields(fields)
		if name == "" || len(f) < 16 {
			return nil
		}
		rx, e1 := strconv.ParseUint(f[0], 10, 64)
		tx, e2 := strconv.ParseUint(f[8], 10, 64)
		if e1 != nil || e2 != nil {
			return nil
		}
		result[name] = InterfaceTraffic{rx, tx}
	}
	return result
}

// Bridges, tunnels and physical interfaces can report the same packets. Omit
// ambiguous samples, topology changes and counter resets rather than summing.
func trafficDelta(before, after map[string]InterfaceTraffic) *InterfaceTraffic {
	if len(before) != len(after) {
		return nil
	}
	var sample *InterfaceTraffic
	for name, start := range before {
		end, ok := after[name]
		if !ok || end.RX < start.RX || end.TX < start.TX {
			return nil
		}
		if end != start {
			if sample != nil {
				return nil
			}
			sample = &InterfaceTraffic{end.RX - start.RX, end.TX - start.TX}
		}
	}
	return sample
}
