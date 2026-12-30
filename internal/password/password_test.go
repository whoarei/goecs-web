package password

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestArgon2id(t *testing.T) {
	plain := []byte("  Unicøde 密码 +$#%  ")
	a, err := Hash(plain)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Hash(plain)
	if err != nil || a == b || !Valid(a) || !Verify(a, plain) || !Verify(b, plain) || Verify(a, bytes.TrimSpace(plain)) {
		t.Fatal("salt, encoding or verification error")
	}
	for _, value := range []string{"", string(plain), a + "$", a[:len(a)-1], a + "\n",
		strings.Replace(a, "v=19", "v=16", 1), strings.Replace(a, "m=65536", "m=999999999", 1),
		strings.Replace(a, "p=4", "p=0", 1), prefix + "!" + a[len(prefix)+1:]} {
		if Valid(value) || Verify(value, plain) {
			t.Fatal("malformed verifier accepted")
		}
	}
	for _, value := range []string{"", "too short", strings.Repeat("a", 1025), string(plain) + "\nextra"} {
		if _, err := Hash([]byte(value)); err == nil {
			t.Fatal("invalid input accepted")
		}
	}
}

func TestConfigure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings")
	const other = "# keep\nWEB_PORT=1234\n"
	const old = "fixture-with-$# and spaces"
	write := func(value string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(other+value+"\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	read := func() string {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	write("WEB_PASSWORD='" + old + "'")
	if err := configure(path, false); err != nil {
		t.Fatal(err)
	}
	after := read()
	hash := strings.TrimSuffix(strings.TrimPrefix(after, other+"WEB_PASSWORD_HASH='"), "'\n")
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 || strings.Contains(after, old) || !Verify(hash, []byte(old)) {
		t.Fatal("credential migration failed")
	}
	if err := configure(path, false); err != nil || read() != after {
		t.Fatal("reinstall changed the hash")
	}
	for _, bad := range []string{"WEB_PASSWORD=short", "WEB_PASSWORD=$(unsafe)", "WEB_PASSWORD_HASH=invalid", "WEB_PASSWORD='first\nsecond'",
		"WEB_PASSWORD=verylongtestvalue\nWEB_PASSWORD_HASH=" + hash, "WEB_PASSWORD_HASH=" + hash + "\nWEB_PASSWORD_HASH=" + hash} {
		write(bad)
		before := read()
		if err := configure(path, false); err == nil || before != read() {
			t.Fatal("unsafe or partial migration")
		}
	}
}

func TestInitializeAndReset(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(path, []byte("WEB_PASSWORD_HASH=\n"), 0600); err != nil {
		t.Fatal(err)
	}
	original := os.Stdin
	defer func() { os.Stdin = original }()
	for _, cmd := range []string{"configure-password", "reset-password"} {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		os.Stdin = r
		plain := cmd + " with trailing space "
		_, _ = w.WriteString(plain + "\r\n")
		w.Close()
		err = Command([]string{cmd, path})
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		hash := strings.TrimSuffix(strings.TrimPrefix(string(data), "WEB_PASSWORD_HASH='"), "'\n")
		if err != nil || !Verify(hash, []byte(plain)) {
			t.Fatal("non-interactive credential setup failed")
		}
	}
}
