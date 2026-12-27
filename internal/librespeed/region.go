package librespeed

import (
	"bytes"
	"encoding/binary"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"goecs-web/internal/speedtestproto"
)

type Region = speedtestproto.Region

// Read only the matching prefix from ip2region XDB v3. Keep the two
// databases off the Go heap. All offsets come from the pinned local file.
func lookup(dir string, ip netip.Addr) Region {
	if !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return Region{}
	}
	version, name := uint16(6), "ip2region_v6.xdb"
	if ip.Is4() {
		version, name = 4, "ip2region_v4.xdb"
	}
	file, err := os.Open(filepath.Join(dir, name))
	if err != nil {
		return Region{}
	}
	defer file.Close()
	var buf [40]byte
	le := binary.LittleEndian
	if _, err = file.ReadAt(buf[:20], 0); err != nil || le.Uint16(buf[:]) != 3 || le.Uint16(buf[2:]) != 1 || le.Uint16(buf[16:]) != version || le.Uint16(buf[18:]) != 4 {
		return Region{}
	}
	key := ip.AsSlice()
	off := 256 + 8*int64(binary.BigEndian.Uint16(key))
	if _, err = file.ReadAt(buf[:8], off); err != nil {
		return Region{}
	}
	start, end := int64(le.Uint32(buf[:])), int64(le.Uint32(buf[4:]))
	if start < 256+65536*8 || start > end {
		return Region{}
	}
	n := len(key)
	step := int64(n*2 + 6)
	for lo, hi := int64(0), (end-start)/step; lo <= hi; {
		mid := (lo + hi) / 2
		if _, err = file.ReadAt(buf[:step], start+mid*step); err != nil {
			return Region{}
		}
		// IPv4 range bounds are little endian, IPv6 uses network byte order.
		if ip.Is4() {
			slices.Reverse(buf[:4])
			slices.Reverse(buf[4:8])
		}
		if bytes.Compare(key, buf[:n]) < 0 {
			hi = mid - 1
			continue
		}
		if bytes.Compare(key, buf[n:2*n]) > 0 {
			lo = mid + 1
			continue
		}
		length := le.Uint16(buf[2*n:])
		if length == 0 || length > 1024 {
			return Region{}
		}
		data := make([]byte, length)
		if _, err = file.ReadAt(data, int64(le.Uint32(buf[2*n+2:]))); err != nil || !utf8.Valid(data) {
			return Region{}
		}
		parts := strings.Split(string(data), "|")
		if len(parts) < 4 {
			return Region{}
		}
		for i, s := range parts {
			if s == "0" || s == "Reserved" {
				parts[i] = ""
			}
		}
		return Region{Country: parts[0], Province: parts[1], City: parts[2], ISP: parts[3]}
	}
	return Region{}
}
