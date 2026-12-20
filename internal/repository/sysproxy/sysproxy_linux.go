//go:build linux

package sysproxy

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"

	"hop/internal/model"
)

// Current reads the desktop proxy Linux applies now: GNOME's when its
// schema is there, KDE's otherwise. There is no single Linux system proxy;
// these two cover the desktops Hop's users run.
func (c *Controller) Current(ctx context.Context) (model.SystemProxyState, error) {
	if gnomeAvailable(ctx) {
		return readGNOME(ctx)
	}
	if kdeAvailable() {
		return readKDE(ctx)
	}
	return model.SystemProxyState{}, nil
}

// Set points GNOME and KDE at host:port when each is present, with bypass
// so local and LAN traffic skips the proxy.
func (c *Controller) Set(ctx context.Context, host string, port int, bypass []string) error {
	wrote := false
	if gnomeAvailable(ctx) {
		if err := writeGNOME(ctx, host, port, bypass); err != nil {
			return err
		}
		wrote = true
	}
	if kdeAvailable() {
		if err := writeKDE(ctx, host, port, bypass); err != nil {
			return err
		}
		wrote = true
	}
	if !wrote {
		return fmt.Errorf("no Linux desktop proxy Hop can set (need GNOME gsettings or KDE kwriteconfig)")
	}
	return nil
}

// Clear turns GNOME and KDE proxies off when each is present.
func (c *Controller) Clear(ctx context.Context) error {
	if gnomeAvailable(ctx) {
		if err := gsettings(ctx, "set", "org.gnome.system.proxy", "mode", "none"); err != nil {
			return err
		}
	}
	if kdeAvailable() {
		if err := kdeWrite(ctx, "ProxyType", "0"); err != nil {
			return err
		}
		notifyKDE(ctx)
	}
	return nil
}

func gnomeAvailable(ctx context.Context) bool {
	_, err := gsettingsOutput(ctx, "get", "org.gnome.system.proxy", "mode")
	return err == nil
}

func kdeAvailable() bool {
	_, err := exec.LookPath(kdeWriteBin())
	return err == nil
}

func kdeWriteBin() string {
	if _, err := exec.LookPath("kwriteconfig6"); err == nil {
		return "kwriteconfig6"
	}
	return "kwriteconfig5"
}

func kdeReadBin() string {
	if _, err := exec.LookPath("kreadconfig6"); err == nil {
		return "kreadconfig6"
	}
	return "kreadconfig5"
}

func readGNOME(ctx context.Context) (model.SystemProxyState, error) {
	mode, err := gsettingsOutput(ctx, "get", "org.gnome.system.proxy", "mode")
	if err != nil {
		return model.SystemProxyState{}, err
	}
	mode = unquoteGSettings(mode)
	state := model.SystemProxyState{AutoConfig: mode == "auto"}
	if mode != "manual" {
		return state, nil
	}
	http, err := readGNOMEEndpoint(ctx, "org.gnome.system.proxy.http")
	if err != nil {
		return model.SystemProxyState{}, err
	}
	https, err := readGNOMEEndpoint(ctx, "org.gnome.system.proxy.https")
	if err != nil {
		return model.SystemProxyState{}, err
	}
	socks, err := readGNOMEEndpoint(ctx, "org.gnome.system.proxy.socks")
	if err != nil {
		return model.SystemProxyState{}, err
	}
	same, _ := gsettingsOutput(ctx, "get", "org.gnome.system.proxy", "use-same-proxy")
	if unquoteGSettings(same) == "true" || https.Host == "" {
		https = http
	}
	state.HTTP, state.HTTPS, state.SOCKS = http, https, socks
	return state, nil
}

func readGNOMEEndpoint(ctx context.Context, schema string) (model.ProxyEndpoint, error) {
	host, err := gsettingsOutput(ctx, "get", schema, "host")
	if err != nil {
		return model.ProxyEndpoint{}, err
	}
	portText, err := gsettingsOutput(ctx, "get", schema, "port")
	if err != nil {
		return model.ProxyEndpoint{}, err
	}
	port, _ := strconv.Atoi(strings.TrimSpace(portText))
	host = unquoteGSettings(host)
	return model.ProxyEndpoint{Enabled: host != "" && port > 0, Host: host, Port: port}, nil
}

func writeGNOME(ctx context.Context, host string, port int, bypass []string) error {
	p := strconv.Itoa(port)
	steps := [][]string{
		{"set", "org.gnome.system.proxy", "mode", "manual"},
		{"set", "org.gnome.system.proxy", "use-same-proxy", "true"},
		{"set", "org.gnome.system.proxy.http", "host", host},
		{"set", "org.gnome.system.proxy.http", "port", p},
		{"set", "org.gnome.system.proxy.https", "host", host},
		{"set", "org.gnome.system.proxy.https", "port", p},
		{"set", "org.gnome.system.proxy.socks", "host", host},
		{"set", "org.gnome.system.proxy.socks", "port", p},
		{"set", "org.gnome.system.proxy", "ignore-hosts", gnomeIgnoreHosts(bypass)},
	}
	for _, args := range steps {
		if err := gsettings(ctx, args...); err != nil {
			return err
		}
	}
	return nil
}

func gnomeIgnoreHosts(bypass []string) string {
	quoted := make([]string, 0, len(bypass))
	for _, entry := range bypass {
		quoted = append(quoted, "'"+strings.ReplaceAll(entry, "'", `\'`)+"'")
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

func readKDE(ctx context.Context) (model.SystemProxyState, error) {
	kind, err := kdeRead(ctx, "ProxyType")
	if err != nil {
		return model.SystemProxyState{}, err
	}
	state := model.SystemProxyState{AutoConfig: strings.TrimSpace(kind) == "2"}
	if strings.TrimSpace(kind) != "1" {
		return state, nil
	}
	http, err := kdeRead(ctx, "httpProxy")
	if err != nil {
		return model.SystemProxyState{}, err
	}
	https, err := kdeRead(ctx, "httpsProxy")
	if err != nil {
		return model.SystemProxyState{}, err
	}
	socks, err := kdeRead(ctx, "socksProxy")
	if err != nil {
		return model.SystemProxyState{}, err
	}
	state.HTTP = parseKDEProxy(http)
	state.HTTPS = parseKDEProxy(https)
	if state.HTTPS.Host == "" {
		state.HTTPS = state.HTTP
	}
	state.SOCKS = parseKDEProxy(socks)
	return state, nil
}

func parseKDEProxy(raw string) model.ProxyEndpoint {
	raw = strings.TrimSpace(raw)
	raw = strings.TrimPrefix(raw, "http://")
	raw = strings.TrimPrefix(raw, "socks://")
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return model.ProxyEndpoint{}
	}
	host := fields[0]
	port := 0
	if len(fields) > 1 {
		port, _ = strconv.Atoi(fields[1])
	} else if h, p, ok := strings.Cut(host, ":"); ok {
		host = h
		port, _ = strconv.Atoi(p)
	}
	return model.ProxyEndpoint{Enabled: host != "" && port > 0, Host: host, Port: port}
}

func writeKDE(ctx context.Context, host string, port int, bypass []string) error {
	value := fmt.Sprintf("http://%s %d", host, port)
	socks := fmt.Sprintf("socks://%s %d", host, port)
	if err := kdeWrite(ctx, "ProxyType", "1"); err != nil {
		return err
	}
	for _, key := range []string{"httpProxy", "httpsProxy", "ftpProxy"} {
		if err := kdeWrite(ctx, key, value); err != nil {
			return err
		}
	}
	if err := kdeWrite(ctx, "socksProxy", socks); err != nil {
		return err
	}
	if err := kdeWrite(ctx, "NoProxyFor", strings.Join(bypass, ",")); err != nil {
		return err
	}
	notifyKDE(ctx)
	return nil
}

func kdeWrite(ctx context.Context, key, value string) error {
	cmd := exec.CommandContext(ctx, kdeWriteBin(), "--file", "kioslaverc", "--group", "Proxy Settings", "--key", key, value)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("write KDE proxy %s: %w (output=%q)", key, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func kdeRead(ctx context.Context, key string) (string, error) {
	cmd := exec.CommandContext(ctx, kdeReadBin(), "--file", "kioslaverc", "--group", "Proxy Settings", "--key", key)
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("read KDE proxy %s: %w", key, err)
	}
	return strings.TrimSpace(string(out)), nil
}

func notifyKDE(ctx context.Context) {
	_ = exec.CommandContext(ctx, "dbus-send", "--type=signal", "/KIO/Scheduler", "org.kde.KIO.Scheduler.reparseSlaveConfiguration", "string:").Run()
}

func gsettings(ctx context.Context, args ...string) error {
	_, err := gsettingsOutput(ctx, args...)
	return err
}

func gsettingsOutput(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "gsettings", args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("gsettings %s: %w (output=%q)", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

func unquoteGSettings(value string) string {
	value = strings.TrimSpace(value)
	if len(value) >= 2 && value[0] == '\'' && value[len(value)-1] == '\'' {
		return value[1 : len(value)-1]
	}
	return value
}
