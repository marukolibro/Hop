//go:build linux

package routetable

import (
	"context"
	"encoding/binary"
	"fmt"
	"net/netip"
	"os"
	"strconv"
	"strings"
)

// Reader reads the table through IPv4; it is the shape the service layer
// depends on.
type Reader struct{}

// Read returns the Internet routing table.
func (Reader) Read(ctx context.Context) (Table, error) {
	return IPv4(ctx)
}

// IPv4 reads the kernel's IPv4 routing table. The read is unprivileged and
// does not change any route.
func IPv4(context.Context) (Table, error) {
	raw, err := os.ReadFile("/proc/net/route")
	if err != nil {
		return nil, fmt.Errorf("read the routing table (/proc/net/route): %w", err)
	}
	return ParseProcNetRoute(string(raw)), nil
}

// ParseProcNetRoute reads /proc/net/route. Addresses and masks are little-
// endian hex; destination 0 with mask 0 is the default route.
func ParseProcNetRoute(out string) Table {
	var table Table
	for i, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if i == 0 || len(fields) < 8 {
			continue
		}
		dest, ok := procRouteIPv4(fields[1])
		if !ok {
			continue
		}
		mask, ok := procRouteIPv4(fields[7])
		if !ok {
			continue
		}
		bits := maskBits(mask)
		prefix := netip.PrefixFrom(dest, bits).Masked()
		iface := fields[0]
		table = append(table, Route{
			Destination: prefix.String(),
			Interface:   iface,
			Tunnel:      linuxTunnel(iface),
		})
	}
	return table
}

func procRouteIPv4(hexAddr string) (netip.Addr, bool) {
	n, err := strconv.ParseUint(hexAddr, 16, 32)
	if err != nil {
		return netip.Addr{}, false
	}
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], uint32(n))
	return netip.AddrFrom4(b), true
}

func maskBits(mask netip.Addr) int {
	b := mask.As4()
	bits := 0
	for _, octet := range b {
		for i := 7; i >= 0; i-- {
			if octet&(1<<i) == 0 {
				return bits
			}
			bits++
		}
	}
	return bits
}

func linuxTunnel(iface string) bool {
	lower := strings.ToLower(iface)
	for _, prefix := range []string{"tun", "tap", "utun", "wg", "wintun", "mihomo", "meta"} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return TunnelAdapter(iface, "", 0)
}
