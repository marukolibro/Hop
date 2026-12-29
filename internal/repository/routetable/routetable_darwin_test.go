//go:build darwin

package routetable

import (
	"math"
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

// parseFullNetstatForTest expands all macOS netstat -rn -f inet shorthand
// destinations (such as "64/3", "100.64/10", "169.254", and bare host IPs)
// so parity with the kernel RIB reader is checked across every interface.
func parseFullNetstatForTest(out string) Table {
	var table Table
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 || fields[0] == "Destination" || fields[0] == "Routing" || fields[0] == "Internet:" {
			continue
		}
		dest := expandDarwinNetstatDest(fields[0], strings.Contains(fields[2], "H"))
		if dest == "" {
			continue
		}
		iface := fields[3]
		table = append(table, Route{
			Destination:     dest,
			Interface:       iface,
			Tunnel:          strings.HasPrefix(iface, "utun"),
			InterfaceScoped: strings.Contains(fields[2], "I"),
		})
	}
	return table
}

func expandDarwinNetstatDest(raw string, isHost bool) string {
	if raw == "default" {
		return "0.0.0.0/0"
	}
	if strings.HasPrefix(raw, "link#") {
		return ""
	}
	addr, bits, hasSlash := strings.Cut(raw, "/")
	parts := strings.Split(addr, ".")
	if len(parts) == 0 || len(parts) > 4 {
		return ""
	}
	octets := [4]string{"0", "0", "0", "0"}
	for i, p := range parts {
		if _, err := strconv.Atoi(p); err != nil {
			return ""
		}
		octets[i] = p
	}
	fullIP := strings.Join(octets[:], ".")
	if hasSlash {
		return fullIP + "/" + bits
	}
	if isHost || len(parts) == 4 {
		return fullIP + "/32"
	}
	return fullIP + "/" + strconv.Itoa(len(parts)*8)
}

func TestIPv4DarwinMatchesNetstat(t *testing.T) {
	got, err := IPv4(t.Context())
	if err != nil {
		t.Fatalf("IPv4: %v", err)
	}
	out, err := exec.CommandContext(t.Context(), "netstat", "-rn", "-f", "inet").Output()
	if err != nil {
		t.Fatalf("netstat: %v", err)
	}
	want := parseFullNetstatForTest(string(out))

	ifaces := make(map[string]struct{})
	for _, r := range got {
		ifaces[r.Interface] = struct{}{}
	}
	for _, r := range want {
		ifaces[r.Interface] = struct{}{}
	}
	if len(ifaces) == 0 {
		t.Fatal("expected at least one interface in routing table")
	}
	for iface := range ifaces {
		gc := DefaultCoverage(got, iface)
		wc := DefaultCoverage(want, iface)
		if math.Abs(gc-wc) > 1e-9 {
			t.Errorf("interface %s coverage mismatch: sysctl=%v netstat=%v", iface, gc, wc)
		}
	}
}

func BenchmarkIPv4Darwin(b *testing.B) {
	ctx := b.Context()
	for b.Loop() {
		table, err := IPv4(ctx)
		if err != nil {
			b.Fatalf("IPv4: %v", err)
		}
		if len(table) == 0 {
			b.Fatal("IPv4 returned empty table")
		}
	}
}
