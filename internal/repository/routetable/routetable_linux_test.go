//go:build linux

package routetable

import "testing"

func TestParseProcNetRoute(t *testing.T) {
	table := ParseProcNetRoute(`Iface	Destination	Gateway	Flags	RefCnt	Use	Metric	Mask	MTU	Window	IRTT
eth0	00000000	0101A8C0	0003	0	0	100	00000000	0	0	0
eth0	0001A8C0	00000000	0001	0	0	100	00FFFFFF	0	0	0
utun199	00000000	00000000	0001	0	0	0	00000000	0	0	0
`)
	if len(table) != 3 {
		t.Fatalf("parsed %d routes, want 3: %+v", len(table), table)
	}
	if table[0].Destination != "0.0.0.0/0" || table[0].Interface != "eth0" || table[0].Tunnel {
		t.Errorf("default route = %+v", table[0])
	}
	if table[1].Destination != "192.168.1.0/24" {
		t.Errorf("lan route = %+v", table[1])
	}
	if !table[2].Tunnel || table[2].Interface != "utun199" {
		t.Errorf("tun route = %+v", table[2])
	}
}
