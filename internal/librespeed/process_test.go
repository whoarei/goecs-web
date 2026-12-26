package librespeed

import (
	"io"
	"os"
	"strings"
	"testing"
)

func TestOfficialBackend(t *testing.T) {
	bin := os.Getenv("TEST_LIBRESPEED")
	if bin == "" {
		t.Skip("set TEST_LIBRESPEED to the official Linux binary")
	}
	b, err := startBackend(t.Context(), bin)
	if err != nil {
		t.Fatal(err)
	}
	defer b.stop()
	for _, tc := range []struct {
		method, path, body string
		size               int64
	}{
		{"GET", "garbage?ckSize=1", "", 1 << 20},
		{"POST", "empty", strings.Repeat("x", 1<<20), 0},
	} {
		res, err := b.request(t.Context(), tc.method, tc.path, strings.NewReader(tc.body), int64(len(tc.body)))
		if err != nil {
			t.Fatal(err)
		}
		n, err := io.Copy(io.Discard, res.Body)
		res.Body.Close()
		if err != nil || n != tc.size {
			t.Fatal(n, err)
		}
	}
}
