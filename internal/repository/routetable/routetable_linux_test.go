//go:build linux

package routetable

import "testing"

func TestParseProcNetRoute(t *testing.T) {
	t.Parallel()
	const sample = `Iface	Destination	Gateway 	Flags	RefCnt	Use	Metric	Mask		MTU	Window	IRTT
enp0s3	00000000	01001EAC	0003	0	0	0	00000000	0	0	0
docker0	000011AC	00000000	0001	0	0	0	0000FFFF	0	0	0
tun0	00000000	00000000	0001	0	0	0	00000000	0	0	0
`
	table := ParseProcNetRoute(sample)
	if len(table) != 3 {
		t.Fatalf("parsed %d routes, want 3: %v", len(table), table)
	}
	if table[0].Destination != "0.0.0.0/0" || table[0].Interface != "enp0s3" || table[0].Tunnel {
		t.Fatalf("default route = %+v", table[0])
	}
	if table[1].Destination != "172.17.0.0/16" || table[1].Interface != "docker0" {
		t.Fatalf("docker route = %+v", table[1])
	}
	if table[2].Interface != "tun0" || !table[2].Tunnel {
		t.Fatalf("tun route = %+v", table[2])
	}
}
