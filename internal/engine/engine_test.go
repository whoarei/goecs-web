package engine

import (
	"slices"
	"testing"
)

func TestFlags(t *testing.T) {
	for _, key := range modules {
		f := Runner{Language: "zh"}.flags(key)
		if !slices.Contains(f, "-upload=false") {
			t.Fatal("upload")
		}
		en := Runner{Language: "en", Upload: true}.flags(key)
		china := key == "ping" || key == "backtrace" || key == "nt3"
		if !slices.Contains(f, "-lang=zh") || !slices.Contains(en, "-upload=true") || slices.Contains(en, "-lang=en") == china {
			t.Fatal(key, en)
		}
		for _, k := range modules {
			if slices.Contains(f, "-"+k+"=true") != (k == key) {
				t.Fatal(k)
			}
		}
	}
}
