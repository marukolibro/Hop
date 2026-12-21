package service

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"

	"hop/internal/model"
)

type fakeLANAddresses struct {
	endpoints []model.LANEndpoint
}

func (f *fakeLANAddresses) Endpoints() ([]model.LANEndpoint, error) {
	return append([]model.LANEndpoint(nil), f.endpoints...), nil
}

type fakeLANFirewall struct {
	calls     int
	conflicts []model.LANFirewallConflict
	err       error
}

func (f *fakeLANFirewall) Inspect(context.Context, []model.LANEndpoint, int, string) ([]model.LANFirewallConflict, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return f.conflicts, nil
}

func TestLANServiceFirewallCachingAndDegradation(t *testing.T) {
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	state := NewLANState()
	port := NewMixedPortState(17890)
	addrs := &fakeLANAddresses{
		endpoints: []model.LANEndpoint{
			{
				InterfaceIndex: 18,
				InterfaceName:  "Local Area Connection* 10",
				Addr:           netip.MustParseAddr("192.168.137.1"),
				Subnet:         netip.MustParsePrefix("192.168.137.0/24"),
			},
		},
	}
	fw := &fakeLANFirewall{
		conflicts: []model.LANFirewallConflict{
			{Address: "192.168.137.1:17890", Interface: "Local Area Connection* 10", Reason: model.LANFirewallBlockedByRule},
		},
	}
	svc := NewLANService(state, nil, addrs, fw, func() string { return `C:\Program Files\Hop\helper\bin\mihomo.exe` }, nil, port)
	svc.now = func() time.Time { return now }

	ctx := context.Background()

	// Disabled: skips firewall inspection.
	status, err := svc.Status(ctx)
	if err != nil {
		t.Fatalf("Status disabled: %v", err)
	}
	if fw.calls != 0 || len(status.FirewallConflicts) != 0 {
		t.Fatalf("disabled check: calls=%d conflicts=%+v", fw.calls, status.FirewallConflicts)
	}

	// Enabled: inspects once and caches within TTL.
	state.Set(LANSettings{Enabled: true})
	status, err = svc.Status(ctx)
	if err != nil {
		t.Fatalf("Status enabled: %v", err)
	}
	if fw.calls != 1 || len(status.FirewallConflicts) != 1 {
		t.Fatalf("first enabled check: calls=%d conflicts=%+v", fw.calls, status.FirewallConflicts)
	}

	now = now.Add(5 * time.Second)
	if _, err := svc.Status(ctx); err != nil {
		t.Fatalf("Status cached: %v", err)
	}
	if fw.calls != 1 {
		t.Fatalf("cached check: calls=%d, want 1", fw.calls)
	}

	// Recheck forces a fresh inspection immediately.
	if _, err := svc.Recheck(ctx); err != nil {
		t.Fatalf("Recheck: %v", err)
	}
	if fw.calls != 2 {
		t.Fatalf("recheck: calls=%d, want 2", fw.calls)
	}

	// Port change invalidates the cache key.
	port.Set(17899)
	if _, err := svc.Status(ctx); err != nil {
		t.Fatalf("Status after port change: %v", err)
	}
	if fw.calls != 3 {
		t.Fatalf("port change check: calls=%d, want 3", fw.calls)
	}

	// Inspector error degrades gracefully and respects TTL.
	fw.err = errors.New("powershell failed")
	now = now.Add(lanFirewallCacheTTL)
	status, err = svc.Status(ctx)
	if err != nil {
		t.Fatalf("Status on inspector error must succeed, got %v", err)
	}
	if len(status.FirewallConflicts) != 0 || fw.calls != 4 {
		t.Fatalf("error degradation: calls=%d conflicts=%+v", fw.calls, status.FirewallConflicts)
	}
	now = now.Add(2 * time.Second)
	if _, err := svc.Status(ctx); err != nil {
		t.Fatalf("Status after cached error: %v", err)
	}
	if fw.calls != 4 {
		t.Fatalf("error cache should suppress retry: calls=%d, want 4", fw.calls)
	}
}
