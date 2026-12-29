//go:build darwin

package routetable

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"strings"

	"golang.org/x/net/route"
	"golang.org/x/sys/unix"
)

// Reader reads the table through IPv4; it is the shape the service layer
// depends on.
type Reader struct{}

// Read returns the Internet routing table.
func (Reader) Read(ctx context.Context) (Table, error) {
	return IPv4(ctx)
}

// IPv4 reads the Internet routing table directly from the macOS kernel routing
// information base via sysctl, avoiding spawning netstat.
func IPv4(ctx context.Context) (Table, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("read the routing table: %w", err)
	}
	ifNames, err := darwinInterfaceNames()
	if err != nil {
		return nil, fmt.Errorf("read the routing table interfaces: %w", err)
	}
	rtRIB, err := route.FetchRIB(unix.AF_INET, route.RIBType(unix.NET_RT_DUMP2), 0)
	if err != nil {
		return nil, fmt.Errorf("read the routing table (NET_RT_DUMP2): %w", err)
	}
	msgs, err := route.ParseRIB(route.RIBType(unix.NET_RT_DUMP2), rtRIB)
	if err != nil {
		return nil, fmt.Errorf("parse the routing table: %w", err)
	}
	table := make(Table, 0, len(msgs))
	for _, msg := range msgs {
		m, ok := msg.(*route.RouteMessage)
		if !ok || m.Flags&unix.RTF_UP == 0 || len(m.Addrs) <= unix.RTAX_DST {
			continue
		}
		dst, ok := m.Addrs[unix.RTAX_DST].(*route.Inet4Addr)
		if !ok {
			continue
		}
		iface := ifNames[m.Index]
		if iface == "" {
			continue
		}
		bits := routePrefixBits(m, dst.IP)
		if bits < 0 {
			continue
		}
		dest := netip.PrefixFrom(netip.AddrFrom4(dst.IP), bits).Masked().String()
		table = append(table, Route{
			Destination:     dest,
			Interface:       iface,
			Tunnel:          strings.HasPrefix(iface, "utun"),
			InterfaceScoped: m.Flags&unix.RTF_IFSCOPE != 0,
		})
	}
	return table, nil
}

func darwinInterfaceNames() (map[int]string, error) {
	ifRIB, err := route.FetchRIB(0, route.RIBTypeInterface, 0)
	if err != nil {
		return nil, err
	}
	msgs, err := route.ParseRIB(route.RIBTypeInterface, ifRIB)
	if err != nil {
		return nil, err
	}
	names := make(map[int]string, len(msgs))
	for _, msg := range msgs {
		if m, ok := msg.(*route.InterfaceMessage); ok && m.Name != "" {
			names[m.Index] = m.Name
		}
	}
	return names, nil
}

func routePrefixBits(m *route.RouteMessage, dst [4]byte) int {
	if m.Flags&unix.RTF_HOST != 0 {
		return 32
	}
	if len(m.Addrs) > unix.RTAX_NETMASK {
		if mask, ok := m.Addrs[unix.RTAX_NETMASK].(*route.Inet4Addr); ok {
			ones, total := net.IPMask(mask.IP[:]).Size()
			if total != 32 {
				return -1
			}
			return ones
		}
	}
	if dst == [4]byte{} {
		return 0
	}
	return 32
}
