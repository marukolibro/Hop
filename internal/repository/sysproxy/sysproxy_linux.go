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

const (
	gnomeProxySchema = "org.gnome.system.proxy"
	gnomeHTTPSchema  = "org.gnome.system.proxy.http"
	gnomeHTTPSSchema = "org.gnome.system.proxy.https"
	gnomeSOCKSSchema = "org.gnome.system.proxy.socks"
)

// Current reads the GNOME system proxy. Linux has no single desktop proxy
// setting: GNOME stores it in GSettings, which this build reads and writes.
// Other desktops are left for a later slice.
func (c *Controller) Current(ctx context.Context) (model.SystemProxyState, error) {
	if err := gnomeProxyAvailable(ctx); err != nil {
		return model.SystemProxyState{}, err
	}
	mode, err := gsettingsGet(ctx, gnomeProxySchema, "mode")
	if err != nil {
		return model.SystemProxyState{}, err
	}
	httpHost, err := gsettingsGet(ctx, gnomeHTTPSchema, "host")
	if err != nil {
		return model.SystemProxyState{}, err
	}
	httpPort, err := gsettingsGet(ctx, gnomeHTTPSchema, "port")
	if err != nil {
		return model.SystemProxyState{}, err
	}
	httpsHost, err := gsettingsGet(ctx, gnomeHTTPSSchema, "host")
	if err != nil {
		return model.SystemProxyState{}, err
	}
	httpsPort, err := gsettingsGet(ctx, gnomeHTTPSSchema, "port")
	if err != nil {
		return model.SystemProxyState{}, err
	}
	socksHost, err := gsettingsGet(ctx, gnomeSOCKSSchema, "host")
	if err != nil {
		return model.SystemProxyState{}, err
	}
	socksPort, err := gsettingsGet(ctx, gnomeSOCKSSchema, "port")
	if err != nil {
		return model.SystemProxyState{}, err
	}
	return parseGSettingsProxy(mode, httpHost, httpPort, httpsHost, httpsPort, socksHost, socksPort), nil
}

// Set points GNOME's HTTP, HTTPS and SOCKS proxies at host:port and writes
// the bypass list to ignore-hosts.
func (c *Controller) Set(ctx context.Context, host string, port int, bypass []string) error {
	if err := gnomeProxyAvailable(ctx); err != nil {
		return err
	}
	settings := gnomeProxyWrites(host, port, bypass)
	for _, setting := range settings {
		if err := gsettingsSet(ctx, setting[0], setting[1], setting[2]); err != nil {
			return err
		}
	}
	return nil
}

// Clear turns GNOME's system proxy off. The ignore-hosts list is left as it
// is: the next Set writes Hop's list again.
func (c *Controller) Clear(ctx context.Context) error {
	if err := gnomeProxyAvailable(ctx); err != nil {
		return err
	}
	return gsettingsSet(ctx, gnomeProxySchema, "mode", "none")
}

func gnomeProxyAvailable(ctx context.Context) error {
	if _, err := exec.LookPath("gsettings"); err != nil {
		return fmt.Errorf("linux system proxy needs GNOME's gsettings: %w", err)
	}
	if _, err := gsettingsGet(ctx, gnomeProxySchema, "mode"); err != nil {
		return fmt.Errorf("linux system proxy currently supports GNOME GSettings only: %w", err)
	}
	return nil
}

func gsettingsGet(ctx context.Context, schema, key string) (string, error) {
	out, err := exec.CommandContext(ctx, "gsettings", "get", schema, key).Output()
	if err != nil {
		return "", fmt.Errorf("read GNOME proxy setting %s %s: %w", schema, key, err)
	}
	return strings.TrimSpace(string(out)), nil
}

func gsettingsSet(ctx context.Context, schema, key, value string) error {
	cmd := exec.CommandContext(ctx, "gsettings", "set", schema, key, value)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("write GNOME proxy setting %s %s: %w (%s)", schema, key, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func parseGSettingsProxy(mode, httpHost, httpPort, httpsHost, httpsPort, socksHost, socksPort string) model.SystemProxyState {
	mode = unquoteGSettings(mode)
	state := model.SystemProxyState{AutoConfig: mode == "auto"}
	if mode != "manual" {
		return state
	}
	state.HTTP = gnomeEndpoint(httpHost, httpPort)
	state.HTTPS = gnomeEndpoint(httpsHost, httpsPort)
	state.SOCKS = gnomeEndpoint(socksHost, socksPort)
	return state
}

// gnomeEndpoint reports a protocol as set only when GNOME would use it:
// a non-empty host and a non-zero port. The HTTP "enabled" key is unused.
func gnomeEndpoint(host, portText string) model.ProxyEndpoint {
	host = unquoteGSettings(host)
	port, err := strconv.Atoi(strings.TrimSpace(portText))
	if host == "" || err != nil || port <= 0 {
		return model.ProxyEndpoint{}
	}
	return model.ProxyEndpoint{Enabled: true, Host: host, Port: port}
}

// gnomeProxyWrites is the GSettings sequence Set applies. HTTP authentication
// is turned off so a previous proxy's credentials are not sent to Hop.
func gnomeProxyWrites(host string, port int, bypass []string) [][3]string {
	portText := strconv.Itoa(port)
	return [][3]string{
		{gnomeHTTPSchema, "host", host},
		{gnomeHTTPSchema, "port", portText},
		{gnomeHTTPSchema, "use-authentication", "false"},
		{gnomeHTTPSSchema, "host", host},
		{gnomeHTTPSSchema, "port", portText},
		{gnomeSOCKSSchema, "host", host},
		{gnomeSOCKSSchema, "port", portText},
		{gnomeProxySchema, "ignore-hosts", formatGSettingsList(bypass)},
		{gnomeProxySchema, "mode", "manual"},
	}
}

func unquoteGSettings(value string) string {
	value = strings.TrimSpace(value)
	if len(value) >= 2 && value[0] == '\'' && value[len(value)-1] == '\'' {
		return value[1 : len(value)-1]
	}
	return value
}

func formatGSettingsList(entries []string) string {
	if len(entries) == 0 {
		return "@as []"
	}
	quoted := make([]string, 0, len(entries))
	for _, entry := range entries {
		quoted = append(quoted, "'"+strings.ReplaceAll(entry, "'", `\'`)+"'")
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}
