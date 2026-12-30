package server

import "testing"

func TestWebAddress(t *testing.T) {
	t.Setenv("WEB_USERNAME", "")
	usePassword(t)
	for _, tc := range []struct{ host, port, legacy, want string }{
		{"", "", "", "127.0.0.1:8787"},
		{"", "9876", "", "127.0.0.1:9876"},
		{"127.0.0.2", "", "", "127.0.0.2:8787"},
		{"::1", "9876", "", "[::1]:9876"},
		{"", "", "0.0.0.0:8787", "0.0.0.0:8787"},
		{"127.0.0.1", "9898", "0.0.0.0:8787", "127.0.0.1:9898"},
		{"http://localhost", "", "", ""},
		{"", "0", "", ""},
		{"", "65536", "", ""},
		{"", "bad", "", ""},
	} {
		t.Setenv("WEB_HOST", tc.host)
		t.Setenv("WEB_PORT", tc.port)
		t.Setenv("WEB_ADDR", tc.legacy)
		got, err := listenAddress()
		if got != tc.want || (err != nil) != (tc.want == "") {
			t.Errorf("%+v: %s %v", tc, got, err)
		}
	}
	t.Setenv("WEB_PORT", "8787")
	t.Setenv("WEB_HOST", "0.0.0.0")
	t.Setenv("WEB_PASSWORD_HASH", fixturePassword)
	if _, err := listenAddress(); err == nil {
		t.Fatal("accepted a raw password on all interfaces")
	}
	t.Setenv("WEB_HOST", "127.0.0.1")
	t.Setenv("WEB_PASSWORD_HASH", "")
	if _, err := listenAddress(); err == nil {
		t.Fatal("accepted an empty configured password")
	}
	usePassword(t)
	t.Setenv("WEB_PASSWORD", fixturePassword)
	if _, err := listenAddress(); err == nil {
		t.Fatal("legacy password still accepted")
	}
}

func TestWebUsername(t *testing.T) {
	s := newTestServer(t)
	t.Setenv("WEB_USERNAME", "operator")
	usePassword(t)
	for _, name := range []string{"admin", "operator"} {
		w := loginRequest(s, name, fixturePassword, true, nil)
		if (name == "admin" && w.Code != 401) || (name == "operator" && w.Code != 303) {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
	t.Setenv("WEB_USERNAME", "invalid:name")
	if _, err := listenAddress(); err == nil {
		t.Fatal("accepted colon in username")
	}
}
