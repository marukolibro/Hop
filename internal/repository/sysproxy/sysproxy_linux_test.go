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
