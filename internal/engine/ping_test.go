package engine

import "testing"

func TestPing(t *testing.T) {
	a := pingStats("电信武汉 40 | 电信上海 9999 | 电信广东 12 |\n联通北京 9999 | 移动北京 0 |")
	if a["电信"] != (PingStats{2, 1, 12, 40}) || a["联通"].Missing != 1 || a["移动"].Count != 1 {
		t.Fatal(a)
	}
}
