package lan

import (
	"net/netip"
	"strings"
	"testing"

	"hop/internal/model"
)

func TestParseFirewallSnapshotStringOrArrayInterfaces(t *testing.T) {
	raw := []byte("\xef\xbb\xbf" + `{
		"currentProfileTypes": 4,
		"profiles": [{"id":4,"name":"Public","enabled":true,"blockAllInbound":false,"defaultInboundAction":0}],
		"connections": [],
		"rules": [
			{"name":"single","enabled":true,"direction":1,"action":1,"profiles":4,"protocol":6,"localPorts":"17890","interfaces":"Local Area Connection* 10"},
			{"name":"multi","enabled":true,"direction":1,"action":0,"profiles":4,"protocol":256,"localPorts":"*","interfaces":["Ethernet","Wi-Fi"]},
			{"name":"none","enabled":true,"direction":1,"action":0,"profiles":4,"protocol":256,"localPorts":"*","interfaces":null}
		]
	}`)
	snap, err := parseFirewallSnapshot(raw)
	if err != nil {
		t.Fatalf("parseFirewallSnapshot: %v", err)
	}
	if len(snap.Rules) != 3 {
		t.Fatalf("len(Rules) = %d, want 3", len(snap.Rules))
	}
	if len(snap.Rules[0].Interfaces) != 1 || snap.Rules[0].Interfaces[0] != "Local Area Connection* 10" {
		t.Errorf("single interfaces = %v", snap.Rules[0].Interfaces)
	}
	if len(snap.Rules[1].Interfaces) != 2 || snap.Rules[1].Interfaces[1] != "Wi-Fi" {
		t.Errorf("multi interfaces = %v", snap.Rules[1].Interfaces)
	}
	if snap.Rules[2].Interfaces != nil {
		t.Errorf("null interfaces = %v, want nil", snap.Rules[2].Interfaces)
	}
}

func TestEvaluateFirewallConflicts(t *testing.T) {
	const corePath = `C:\Program Files\Hop\helper\bin\mihomo.exe`
	hotspotEP := model.LANEndpoint{
		InterfaceIndex: 18,
		InterfaceName:  "本地连接* 10",
		Addr:           netip.MustParseAddr("192.168.137.1"),
		Subnet:         netip.MustParsePrefix("192.168.137.0/24"),
	}
	wifiEP := model.LANEndpoint{
		InterfaceIndex: 7,
		InterfaceName:  "WLAN",
		Addr:           netip.MustParseAddr("192.168.1.5"),
		Subnet:         netip.MustParsePrefix("192.168.1.0/24"),
	}
	baseProfiles := []firewallProfile{
		{ID: fwProfileDomain, Name: "Domain", Enabled: false, DefaultInboundAction: fwActionBlock},
		{ID: fwProfilePrivate, Name: "Private", Enabled: true, DefaultInboundAction: fwActionBlock},
		{ID: fwProfilePublic, Name: "Public", Enabled: true, DefaultInboundAction: fwActionBlock},
	}

	t.Run("issue30_public_block_rule_on_mihomo", func(t *testing.T) {
		snap := firewallSnapshot{
			CurrentProfileTypes: fwProfilePrivate | fwProfilePublic,
			Profiles:            baseProfiles,
			Connections: []connectionProfile{
				{InterfaceIndex: 7, InterfaceAlias: "WLAN", Category: "Private"},
				{InterfaceIndex: 18, InterfaceAlias: "本地连接* 10", Category: "Public"},
			},
			Rules: []firewallRule{
				{
					Name:            "mihomo",
					Enabled:         true,
					Direction:       fwDirectionInbound,
					Action:          fwActionBlock,
					Profiles:        fwProfilePublic,
					ApplicationName: `c:/program files/hop/helper/bin/mihomo.exe`,
					Protocol:        fwProtocolTCP,
					LocalPorts:      "*",
					LocalAddresses:  "*",
					RemoteAddresses: "*",
				},
				{
					Name:            "Hop LAN Private",
					Enabled:         true,
					Direction:       fwDirectionInbound,
					Action:          fwActionAllow,
					Profiles:        fwProfilePrivate,
					ApplicationName: corePath,
					Protocol:        fwProtocolTCP,
					LocalPorts:      "17890",
					RemoteAddresses: "192.168.1.0/255.255.255.0",
				},
			},
		}
		conflicts := evaluateFirewallConflicts(snap, []model.LANEndpoint{wifiEP, hotspotEP}, 17890, corePath)
		if len(conflicts) != 1 {
			t.Fatalf("conflicts = %+v, want exactly 1 for hotspot", conflicts)
		}
		c := conflicts[0]
		if c.Address != "192.168.137.1:17890" || c.Reason != model.LANFirewallBlockedByRule || c.Profile != "Public" {
			t.Fatalf("conflict = %+v", c)
		}
		if len(c.BlockingRules) != 1 || c.BlockingRules[0] != "mihomo" {
			t.Errorf("BlockingRules = %v, want [mihomo]", c.BlockingRules)
		}
		for _, want := range []string{
			"Disable-NetFirewallRule",
			"New-NetFirewallRule",
			"-Profile Public",
			"-InterfaceAlias '本地连接* 10'",
			"-LocalAddress '192.168.137.1'",
			"-RemoteAddress '192.168.137.0/24'",
			"-LocalPort 17890",
		} {
			if !strings.Contains(c.AllowCommand, want) {
				t.Errorf("AllowCommand missing %q:\n%s", want, c.AllowCommand)
			}
		}
	})

	t.Run("scoped_allow_clears_default_block", func(t *testing.T) {
		snap := firewallSnapshot{
			CurrentProfileTypes: fwProfilePublic,
			Profiles:            baseProfiles,
			Connections: []connectionProfile{
				{InterfaceIndex: 18, InterfaceAlias: "本地连接* 10", Category: "Public"},
			},
			Rules: []firewallRule{
				{
					Name:            "Hop LAN Hotspot",
					Enabled:         true,
					Direction:       fwDirectionInbound,
					Action:          fwActionAllow,
					Profiles:        fwProfilePublic,
					ApplicationName: corePath,
					Protocol:        fwProtocolTCP,
					LocalPorts:      "17880-17900",
					LocalAddresses:  "192.168.137.1",
					RemoteAddresses: "192.168.137.0-192.168.137.255",
					Interfaces:      stringList{"本地连接* 10"},
					InterfaceTypes:  "Wireless",
				},
			},
		}
		if got := evaluateFirewallConflicts(snap, []model.LANEndpoint{hotspotEP}, 17890, corePath); len(got) != 0 {
			t.Errorf("got %+v, want no conflicts", got)
		}
	})

	t.Run("default_block_without_allow_rule_and_missing_connection_profile", func(t *testing.T) {
		snap := firewallSnapshot{
			CurrentProfileTypes: fwProfilePrivate | fwProfilePublic,
			Profiles:            baseProfiles,
			Connections:         nil,
			Rules:               nil,
		}
		conflicts := evaluateFirewallConflicts(snap, []model.LANEndpoint{hotspotEP}, 17890, corePath)
		if len(conflicts) != 1 || conflicts[0].Reason != model.LANFirewallDefaultBlock || conflicts[0].Profile != "Public" {
			t.Fatalf("conflicts = %+v, want 1 default_block on Public", conflicts)
		}
		if strings.Contains(conflicts[0].AllowCommand, "Disable-NetFirewallRule") {
			t.Errorf("default_block command should not disable rules:\n%s", conflicts[0].AllowCommand)
		}
	})

	t.Run("block_all_inbound_has_no_command", func(t *testing.T) {
		snap := firewallSnapshot{
			CurrentProfileTypes: fwProfilePublic,
			Profiles: []firewallProfile{
				{ID: fwProfilePublic, Name: "Public", Enabled: true, BlockAllInbound: true, DefaultInboundAction: fwActionBlock},
			},
			Connections: []connectionProfile{
				{InterfaceIndex: 18, InterfaceAlias: "本地连接* 10", Category: "Public"},
			},
		}
		conflicts := evaluateFirewallConflicts(snap, []model.LANEndpoint{hotspotEP}, 17890, corePath)
		if len(conflicts) != 1 || conflicts[0].Reason != model.LANFirewallBlockAllInbound || conflicts[0].AllowCommand != "" {
			t.Fatalf("conflicts = %+v, want block_all_inbound with empty AllowCommand", conflicts)
		}
	})

	t.Run("disabled_profile_has_no_conflict", func(t *testing.T) {
		snap := firewallSnapshot{
			CurrentProfileTypes: fwProfilePublic,
			Profiles: []firewallProfile{
				{ID: fwProfilePublic, Name: "Public", Enabled: false, DefaultInboundAction: fwActionBlock},
			},
		}
		if got := evaluateFirewallConflicts(snap, []model.LANEndpoint{hotspotEP}, 17890, corePath); len(got) != 0 {
			t.Errorf("got %+v, want no conflicts", got)
		}
	})

	t.Run("remote_localsubnet_allow_clears_conflict", func(t *testing.T) {
		snap := firewallSnapshot{
			CurrentProfileTypes: fwProfilePublic,
			Profiles:            baseProfiles,
			Connections: []connectionProfile{
				{InterfaceIndex: 18, InterfaceAlias: "本地连接* 10", Category: "Public"},
			},
			Rules: []firewallRule{
				{
					Name:            "Allow LocalSubnet",
					Enabled:         true,
					Direction:       fwDirectionInbound,
					Action:          fwActionAllow,
					Profiles:        fwProfilePublic,
					ApplicationName: corePath,
					Protocol:        fwProtocolTCP,
					LocalPorts:      "17890",
					RemoteAddresses: "LocalSubnet",
				},
			},
		}
		if got := evaluateFirewallConflicts(snap, []model.LANEndpoint{hotspotEP}, 17890, corePath); len(got) != 0 {
			t.Errorf("got %+v, want no conflicts", got)
		}
	})

	t.Run("command_escapes_apostrophes", func(t *testing.T) {
		cmd := buildScopedAllowCommand(model.LANFirewallConflict{
			Address:   "192.168.137.1:17890",
			Interface: "Bob's Hotspot",
			Subnet:    "192.168.137.0/24",
			Profile:   "Public",
			Port:      17890,
			Program:   `C:\Users\O'Brien\mihomo.exe`,
		}, true)
		if !strings.Contains(cmd, `'Bob''s Hotspot'`) {
			t.Errorf("interface apostrophe not escaped: %s", cmd)
		}
		if !strings.Contains(cmd, `'C:\Users\O''Brien\mihomo.exe'`) {
			t.Errorf("program apostrophe not escaped: %s", cmd)
		}
	})
}
