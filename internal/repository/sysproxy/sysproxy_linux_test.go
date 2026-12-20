//go:build linux

package sysproxy

import (
	"testing"

	"hop/internal/model"
)

func TestParseGSettingsProxy(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		mode string
		http string
		port string
		want model.SystemProxyState
	}{
		{
			name: "none",
			mode: "'none'",
			http: "'127.0.0.1'",
			port: "7890",
			want: model.SystemProxyState{},
		},
		{
			name: "auto",
			mode: "'auto'",
			want: model.SystemProxyState{AutoConfig: true},
		},
		{
			name: "manual hop",
			mode: "'manual'",
			http: "'127.0.0.1'",
			port: "17890",
			want: model.SystemProxyState{
				HTTP:  model.ProxyEndpoint{Enabled: true, Host: "127.0.0.1", Port: 17890},
				HTTPS: model.ProxyEndpoint{Enabled: true, Host: "127.0.0.1", Port: 17890},
				SOCKS: model.ProxyEndpoint{Enabled: true, Host: "127.0.0.1", Port: 17890},
			},
		},
		{
			name: "manual empty host",
			mode: "'manual'",
			http: "''",
			port: "0",
			want: model.SystemProxyState{},
		},
		{
			name: "manual leftover host with port 0",
			mode: "'manual'",
			http: "'proxy.example'",
			port: "0",
			want: model.SystemProxyState{},
		},
		{
			name: "manual unparsable port",
			mode: "'manual'",
			http: "'proxy.example'",
			port: "nope",
			want: model.SystemProxyState{},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := parseGSettingsProxy(tc.mode, tc.http, tc.port, tc.http, tc.port, tc.http, tc.port)
			if got != tc.want {
				t.Fatalf("parseGSettingsProxy() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestGnomeProxyWritesClearsHTTPAuthentication(t *testing.T) {
	t.Parallel()
	writes := gnomeProxyWrites("127.0.0.1", 17890, []string{"localhost"})
	foundAuth := false
	foundMode := false
	for _, write := range writes {
		if write[0] == gnomeHTTPSchema && write[1] == "use-authentication" {
			foundAuth = true
			if write[2] != "false" {
				t.Fatalf("use-authentication = %q, want false", write[2])
			}
		}
		if write[0] == gnomeProxySchema && write[1] == "mode" {
			foundMode = true
			if write[2] != "manual" {
				t.Fatalf("mode = %q, want manual", write[2])
			}
		}
	}
	if !foundAuth {
		t.Fatal("Set must turn off leftover HTTP proxy authentication")
	}
	if !foundMode {
		t.Fatal("Set must switch GNOME proxy mode to manual")
	}
}

func TestFormatGSettingsList(t *testing.T) {
	t.Parallel()
	if got := formatGSettingsList(nil); got != "@as []" {
		t.Fatalf("empty list = %q", got)
	}
	got := formatGSettingsList([]string{"localhost", "127.0.0.0/8", "*.local"})
	want := "['localhost', '127.0.0.0/8', '*.local']"
	if got != want {
		t.Fatalf("formatGSettingsList() = %q, want %q", got, want)
	}
}
