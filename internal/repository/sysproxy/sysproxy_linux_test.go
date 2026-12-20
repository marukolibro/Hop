//go:build linux

package sysproxy

import "testing"

func TestUnquoteGSettings(t *testing.T) {
	if got := unquoteGSettings("'manual'"); got != "manual" {
		t.Fatalf("unquoteGSettings = %q, want manual", got)
	}
	if got := unquoteGSettings("none"); got != "none" {
		t.Fatalf("unquoteGSettings = %q, want none", got)
	}
}

func TestParseKDEProxy(t *testing.T) {
	got := parseKDEProxy("http://127.0.0.1 17890")
	if !got.Enabled || got.Host != "127.0.0.1" || got.Port != 17890 {
		t.Fatalf("parseKDEProxy = %+v", got)
	}
	got = parseKDEProxy("socks://127.0.0.1:17890")
	if !got.Enabled || got.Host != "127.0.0.1" || got.Port != 17890 {
		t.Fatalf("parseKDEProxy socks = %+v", got)
	}
}

func TestGnomeIgnoreHosts(t *testing.T) {
	got := gnomeIgnoreHosts([]string{"localhost", "127.0.0.1"})
	if got != "['localhost', '127.0.0.1']" {
		t.Fatalf("gnomeIgnoreHosts = %q", got)
	}
}
