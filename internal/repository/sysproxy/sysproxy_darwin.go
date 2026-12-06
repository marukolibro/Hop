//go:build darwin

package sysproxy

import (
	"bufio"
	"context"
	"fmt"
	"os/exec"
	"slices"
	"strconv"
	"strings"

	"hop/internal/model"
	"hop/internal/repository/netservice"
)

// Current reads the proxy macOS applies now, that of the primary network
// service, as `scutil --proxy` reports it.
func (c *Controller) Current(ctx context.Context) (model.SystemProxyState, error) {
	out, err := exec.CommandContext(ctx, "/usr/sbin/scutil", "--proxy").Output()
	if err != nil {
		return model.SystemProxyState{}, fmt.Errorf("read the system proxy (scutil --proxy): %w", err)
	}
	return parseScutil(string(out)), nil
}

// parseScutil reads the proxy dictionary `scutil --proxy` prints, lines of
// "Key : Value".
func parseScutil(out string) model.SystemProxyState {
	values := map[string]string{}
	scanner := bufio.NewScanner(strings.NewReader(out))
	for scanner.Scan() {
		key, value, ok := strings.Cut(scanner.Text(), " : ")
		if ok {
			values[strings.TrimSpace(key)] = strings.TrimSpace(value)
		}
	}
	endpoint := func(prefix string) model.ProxyEndpoint {
		// A proxy without a port reads as port 0, which is no one's.
		port, _ := strconv.Atoi(values[prefix+"Port"])
		return model.ProxyEndpoint{Enabled: values[prefix+"Enable"] == "1", Host: values[prefix+"Proxy"], Port: port}
	}
	return model.SystemProxyState{
		HTTP:       endpoint("HTTP"),
		HTTPS:      endpoint("HTTPS"),
		SOCKS:      endpoint("SOCKS"),
		AutoConfig: values["ProxyAutoConfigEnable"] == "1",
	}
}

// Set points the web, secure web and SOCKS proxies of every active network
// service at host:port, and configures bypass domains so local and LAN traffic
// skips the proxy. Any protocol or bypass list already matching in
// preferences.plist is skipped to avoid redundant networksetup commits.
func (c *Controller) Set(ctx context.Context, host string, port int, bypass []string) error {
	services, err := netservice.ActiveServices(ctx)
	if err != nil {
		return err
	}
	p := strconv.Itoa(port)
	want := model.ProxyEndpoint{Enabled: true, Host: host, Port: port}
	for _, svc := range services {
		var commands [][]string
		if svc.HTTP != want {
			commands = append(commands, []string{"-setwebproxy", svc.Name, host, p})
		}
		if svc.HTTPS != want {
			commands = append(commands, []string{"-setsecurewebproxy", svc.Name, host, p})
		}
		if svc.SOCKS != want {
			commands = append(commands, []string{"-setsocksfirewallproxy", svc.Name, host, p})
		}
		if len(bypass) > 0 && !slices.Equal(svc.Bypass, bypass) {
			bypassArgs := append([]string{"-setproxybypassdomains", svc.Name}, bypass...)
			commands = append(commands, bypassArgs)
		}
		for _, args := range commands {
			if err := netservice.Run(ctx, args); err != nil {
				return err
			}
		}
	}
	return nil
}

// Clear turns off the web, secure web and SOCKS proxies of every enabled
// network service that currently has any of them enabled. Reading
// preferences.plist first avoids calling networksetup on services whose
// proxies are already off.
func (c *Controller) Clear(ctx context.Context) error {
	services, err := netservice.AllServices(ctx)
	if err != nil {
		return err
	}
	for _, svc := range services {
		var commands [][]string
		if svc.HTTP.Enabled {
			commands = append(commands, []string{"-setwebproxystate", svc.Name, "off"})
		}
		if svc.HTTPS.Enabled {
			commands = append(commands, []string{"-setsecurewebproxystate", svc.Name, "off"})
		}
		if svc.SOCKS.Enabled {
			commands = append(commands, []string{"-setsocksfirewallproxystate", svc.Name, "off"})
		}
		for _, args := range commands {
			if err := netservice.Run(ctx, args); err != nil {
				return err
			}
		}
	}
	return nil
}
