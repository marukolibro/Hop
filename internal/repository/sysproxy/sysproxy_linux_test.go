//go:build linux

package sysproxy

import (
	"testing"

	"hop/internal/model"
)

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

func TestMergeProxyStatesKeepsKDEWhenGNOMEIsUnset(t *testing.T) {
	kde := model.SystemProxyState{
		HTTP: model.ProxyEndpoint{Enabled: true, Host: "127.0.0.1", Port: 7890},
	}
	got := mergeProxyStates(model.SystemProxyState{}, kde)
	if !got.HTTP.Enabled || got.HTTP.Port != 7890 {
		t.Fatalf("mergeProxyStates = %+v, want KDE's proxy", got)
	}
}

func TestMergeProxyStatesSurfacesAConflictingDesktop(t *testing.T) {
	gnome := model.SystemProxyState{
		HTTP: model.ProxyEndpoint{Enabled: true, Host: "127.0.0.1", Port: 17890},
	}
	kde := model.SystemProxyState{
		HTTP: model.ProxyEndpoint{Enabled: true, Host: "127.0.0.1", Port: 7890},
	}
	got := mergeProxyStates(gnome, kde)
	if got.HTTP.Port != 17890 {
		t.Fatalf("HTTP = %+v, want GNOME", got.HTTP)
	}
	if !got.HTTPS.Enabled || got.HTTPS.Port != 7890 {
		t.Fatalf("HTTPS = %+v, want the conflicting KDE proxy", got.HTTPS)
	}
}

func TestMergeProxyStatesDoesNotReportAManualConflictAsPAC(t *testing.T) {
	gnome := model.SystemProxyState{
		HTTP:  model.ProxyEndpoint{Enabled: true, Host: "127.0.0.1", Port: 17890},
		HTTPS: model.ProxyEndpoint{Enabled: true, Host: "127.0.0.1", Port: 17890},
		SOCKS: model.ProxyEndpoint{Enabled: true, Host: "127.0.0.1", Port: 17890},
	}
	kde := model.SystemProxyState{
		HTTP:  model.ProxyEndpoint{Enabled: true, Host: "127.0.0.1", Port: 7890},
		HTTPS: model.ProxyEndpoint{Enabled: true, Host: "127.0.0.1", Port: 7891},
		SOCKS: model.ProxyEndpoint{Enabled: true, Host: "127.0.0.1", Port: 7892},
	}
	got := mergeProxyStates(gnome, kde)
	if got.AutoConfig {
		t.Fatalf("mergeProxyStates = %+v, want a manual conflict rather than PAC", got)
	}
	if got.SOCKS.Port == 17890 && got.HTTP.Port == 17890 && got.HTTPS.Port == 17890 {
		t.Fatalf("mergeProxyStates = %+v, want the conflicting KDE proxy kept", got)
	}
}
