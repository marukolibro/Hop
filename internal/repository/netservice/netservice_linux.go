//go:build linux

package netservice

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"hop/internal/repository/sysdns"
)

// Overridable in tests so a fake resolvectl can stand in.
var resolvectlCommand = "/usr/bin/resolvectl"

// List returns the systemd-resolved links, or "system" when resolved is not
// running.
func List(ctx context.Context) ([]string, error) {
	services, err := AllServices(ctx)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(services))
	for _, svc := range services {
		names = append(names, svc.Name)
	}
	return names, nil
}

// Run is unused on Linux: DNS changes go through sysdns.
func Run(context.Context, []string) error {
	return fmt.Errorf("changing network services through networksetup is macOS's")
}

// AllServices returns every resolved link Hop can point DNS at.
func AllServices(ctx context.Context) ([]ServiceState, error) {
	return linuxServices(ctx)
}

// ActiveServices returns the resolved links that are up.
func ActiveServices(ctx context.Context) ([]ServiceState, error) {
	return linuxServices(ctx)
}

func linuxServices(ctx context.Context) ([]ServiceState, error) {
	if !resolvedUsable(ctx) {
		servers, readErr := sysdns.Read(ctx, "system")
		if readErr != nil {
			return nil, readErr
		}
		return []ServiceState{{Name: "system", DNS: servers}}, nil
	}
	out, err := exec.CommandContext(ctx, resolvectlCommand, "dns").Output()
	if err != nil {
		// Resolved is answering, so a listing failure is not "resolved is
		// down". Falling back to "system" here would make restore treat the
		// real links as gone, skip them, and delete the DNS backup.
		return nil, fmt.Errorf("list resolved links (resolvectl dns): %w", err)
	}
	return parseResolvectlLinks(string(out)), nil
}

func resolvedUsable(ctx context.Context) bool {
	if _, err := os.Stat(resolvectlCommand); err != nil {
		return false
	}
	return exec.CommandContext(ctx, resolvectlCommand, "status").Run() == nil
}

func parseResolvectlLinks(out string) []ServiceState {
	var services []ServiceState
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "Global") {
			continue
		}
		_, rest, ok := strings.Cut(line, "(")
		if !ok {
			continue
		}
		name, servers, ok := strings.Cut(rest, ")")
		if !ok || name == "" || name == "lo" {
			continue
		}
		servers = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(servers), ":"))
		state := ServiceState{Name: name, DNS: []string{}}
		if servers != "" {
			state.DNS = strings.Fields(servers)
		}
		services = append(services, state)
	}
	if len(services) == 0 {
		return []ServiceState{{Name: "system", DNS: []string{}}}
	}
	return services
}
