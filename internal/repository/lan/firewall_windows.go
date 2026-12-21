//go:build windows

package lan

import (
	"context"
	"fmt"
	"os/exec"
	"syscall"
	"time"

	"golang.org/x/sys/windows"

	"hop/internal/model"
)

const firewallInspectTimeout = 8 * time.Second

// FirewallInspector inspects Windows Defender Firewall rules for shared LAN
// proxy endpoints using HNetCfg.FwPolicy2, which works without elevation for
// local rules.
type FirewallInspector struct{}

const firewallInspectScript = `[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
$fw = New-Object -ComObject HNetCfg.FwPolicy2
$profiles = @(foreach ($id in @(1, 2, 4)) {
    $name = switch ($id) { 1 { 'Domain' } 2 { 'Private' } 4 { 'Public' } }
    [pscustomobject]@{
        id                   = $id
        name                 = $name
        enabled              = [bool]$fw.FirewallEnabled($id)
        blockAllInbound      = [bool]$fw.BlockAllInboundTraffic($id)
        defaultInboundAction = [int]$fw.DefaultInboundAction($id)
    }
})
$connections = @()
try {
    $connections = @(Get-NetConnectionProfile -ErrorAction Stop | ForEach-Object {
        [pscustomobject]@{
            interfaceIndex = [int]$_.InterfaceIndex
            interfaceAlias = [string]$_.InterfaceAlias
            category       = [string]$_.NetworkCategory
        }
    })
} catch {
    $connections = @()
}
$rules = @(foreach ($r in $fw.Rules) {
    if (-not $r.Enabled) { continue }
    if ([int]$r.Direction -ne 1) { continue }
    $proto = [int]$r.Protocol
    if ($proto -ne 6 -and $proto -ne 256) { continue }
    $app = ''
    if ($r.ApplicationName) {
        $app = [Environment]::ExpandEnvironmentVariables([string]$r.ApplicationName)
    }
    $ifaces = @()
    if ($null -ne $r.Interfaces) {
        $ifaces = @($r.Interfaces | ForEach-Object { [string]$_ })
    }
    [pscustomobject]@{
        name            = [string]$r.Name
        enabled         = [bool]$r.Enabled
        direction       = [int]$r.Direction
        action          = [int]$r.Action
        profiles        = [int]$r.Profiles
        applicationName = $app
        protocol        = $proto
        localPorts      = [string]$r.LocalPorts
        localAddresses  = [string]$r.LocalAddresses
        remoteAddresses = [string]$r.RemoteAddresses
        interfaces      = $ifaces
        interfaceTypes  = [string]$r.InterfaceTypes
    }
})
[pscustomobject]@{
    currentProfileTypes = [int]$fw.CurrentProfileTypes
    profiles            = $profiles
    connections         = $connections
    rules               = $rules
} | ConvertTo-Json -Depth 4 -Compress`

// Inspect reads the local Windows Firewall state and evaluates conflicts for
// endpoints on the given TCP port and core executable path.
func (FirewallInspector) Inspect(ctx context.Context, endpoints []model.LANEndpoint, port int, program string) ([]model.LANFirewallConflict, error) {
	if len(endpoints) == 0 || port <= 0 {
		return nil, nil
	}
	inspectCtx, cancel := context.WithTimeout(ctx, firewallInspectTimeout)
	defer cancel()
	cmd := exec.CommandContext(inspectCtx, "powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", firewallInspectScript)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NO_WINDOW,
	}
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("inspect Windows Firewall: %w", err)
	}
	snap, err := parseFirewallSnapshot(out)
	if err != nil {
		return nil, err
	}
	return evaluateFirewallConflicts(snap, endpoints, port, program), nil
}
