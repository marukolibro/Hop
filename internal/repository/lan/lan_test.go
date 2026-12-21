package lan

import (
	"net/netip"
	"testing"
)

func TestPrivateIPv4(t *testing.T) {
	addr := func(s string) netip.Addr { return netip.MustParseAddr(s) }
	got := PrivateIPv4([]Interface{
		{Name: "en0", Usable: true, Addresses: []netip.Addr{addr("192.168.1.5"), addr("fe80::1"), addr("8.8.8.8")}},
		{Name: "en1", Usable: false, Addresses: []netip.Addr{addr("10.0.0.2")}},
		{Name: "utun199", Usable: true, Addresses: []netip.Addr{addr("10.9.0.1")}},
		{Name: "bridge100", Usable: true, Addresses: []netip.Addr{addr("192.168.64.1")}},
		{Name: "Ethernet", Usable: true, Addresses: []netip.Addr{addr("172.20.1.9"), addr("169.254.3.3")}},
	})
	want := []netip.Addr{addr("192.168.1.5"), addr("172.20.1.9")}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("PrivateIPv4 = %v, want %v", got, want)
	}
}

func TestPrivateIPv4Endpoints(t *testing.T) {
	addr := func(s string) netip.Addr { return netip.MustParseAddr(s) }
	prefix := func(s string) netip.Prefix { return netip.MustParsePrefix(s) }
	got := PrivateIPv4Endpoints([]Interface{
		{
			Index:     12,
			Name:      "本地连接* 10",
			Usable:    true,
			Addresses: []netip.Addr{addr("192.168.137.1"), addr("fe80::1")},
			Prefixes:  []netip.Prefix{prefix("192.168.137.1/24")},
		},
		{
			Index:     15,
			Name:      "Ethernet",
			Usable:    true,
			Addresses: []netip.Addr{addr("192.168.1.5")},
		},
		{
			Index:     20,
			Name:      "utun99",
			Usable:    true,
			Addresses: []netip.Addr{addr("10.0.0.1")},
			Prefixes:  []netip.Prefix{prefix("10.0.0.1/24")},
		},
	})
	if len(got) != 2 {
		t.Fatalf("len(PrivateIPv4Endpoints) = %d, want 2 (%+v)", len(got), got)
	}
	if got[0].InterfaceIndex != 12 || got[0].InterfaceName != "本地连接* 10" || got[0].Addr != addr("192.168.137.1") || got[0].Subnet != prefix("192.168.137.0/24") {
		t.Errorf("got[0] = %+v", got[0])
	}
	if got[1].InterfaceIndex != 15 || got[1].InterfaceName != "Ethernet" || got[1].Addr != addr("192.168.1.5") || got[1].Subnet != prefix("192.168.1.5/32") {
		t.Errorf("got[1] = %+v", got[1])
	}
}
