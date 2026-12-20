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

// IPv4 reads Linux's IPv4 routing table from /proc/net/route. Reading it
// needs no privilege, so the check runs before the user has approved anything.
func IPv4(ctx context.Context) (Table, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("read the routing table: %w", err)
	}
	raw, err := os.ReadFile("/proc/net/route")
	if err != nil {
		return nil, fmt.Errorf("read the routing table (/proc/net/route): %w", err)
	}
	return ParseProcNetRoute(string(raw)), nil
}

// ParseProcNetRoute reads the routes /proc/net/route prints. Addresses are
// little-endian hex. A tun, tap, wg or Hop-style utun interface is a tunnel.
func ParseProcNetRoute(out string) Table {
	var table Table
	for i, line := range strings.Split(out, "\n") {
		if i == 0 {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 8 {
			continue
		}
		dest, ok := ipv4FromProcHex(fields[1])
		if !ok {
			continue
		}
		mask, ok := ipv4FromProcHex(fields[7])
		if !ok {
			continue
		}
		prefix, err := dest.Prefix(maskBits(mask))
		if err != nil {
			continue
		}
		iface := fields[0]
		table = append(table, Route{
			Destination: prefix.String(),
			Interface:   iface,
			Tunnel:      linuxTunnel(iface),
		})
	}
	return table
}

func ipv4FromProcHex(text string) (netip.Addr, bool) {
	value, err := strconv.ParseUint(text, 16, 32)
	if err != nil {
		return netip.Addr{}, false
	}
	var raw [4]byte
	binary.LittleEndian.PutUint32(raw[:], uint32(value))
	return netip.AddrFrom4(raw), true
}

func maskBits(mask netip.Addr) int {
	bits := 0
	raw := mask.As4()
	for _, b := range raw {
		for i := 7; i >= 0; i-- {
			if b&(1<<i) == 0 {
				return bits
			}
			bits++
		}
	}
	return bits
}

func linuxTunnel(iface string) bool {
	lower := strings.ToLower(iface)
	for _, prefix := range []string{"tun", "tap", "wg", "utun", "meta", "mihomo", "clash", "sing", "tailscale"} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	if _, err := os.Stat("/sys/class/net/" + iface + "/tun_flags"); err == nil {
		return true
	}
	return false
}
