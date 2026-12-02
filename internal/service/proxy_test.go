package service

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"hop/internal/model"
)

// fakeController stands in for a running core: it answers one snapshot and
// records how each node was handed to the delay test.
type fakeController struct {
	snapshot model.Snapshot

	mu      sync.Mutex
	targets []model.ProxyTarget
}

func (f *fakeController) Snapshot(context.Context) (model.Snapshot, error) { return f.snapshot, nil }

func (f *fakeController) Mode(context.Context) (string, error) { return "", nil }

func (f *fakeController) CatchAll(context.Context) (string, error) { return "", nil }

func (f *fakeController) SelectProxy(context.Context, string, string) error { return nil }

func (f *fakeController) ResetProxy(context.Context, string) error { return nil }

func (f *fakeController) FlushDNSCache(context.Context) error { return nil }

func (f *fakeController) Connections(context.Context) (model.Connections, error) {
	return model.Connections{}, nil
}

func (f *fakeController) CloseConnection(context.Context, string) error { return nil }

func (f *fakeController) StreamTraffic(context.Context, func(model.Traffic)) error { return nil }

func (f *fakeController) TestProxyDelay(_ context.Context, target model.ProxyTarget, _ string, _ time.Duration) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.targets = append(f.targets, target)
	return 0, nil
}

// TestTestAutoGroupsKeepsProviderIdentity tests every node of an auto group
// with the provider that supplies it, and a node the core's own proxies carry
// without one, so the core tests each at the route it serves.
func TestTestAutoGroupsKeepsProviderIdentity(t *testing.T) {
	controller := &fakeController{snapshot: model.Snapshot{
		Groups: []model.ProxyGroup{
			{Name: "auto", Type: model.GroupURLTest, Selected: "plain", Options: []string{"plain", "only-provider", "nested"}},
			{Name: "nested", Type: model.GroupSelector, Selected: "grid", Options: []string{"grid"}},
		},
		ProviderNodes: map[string][]string{"only-provider": {"download"}, "grid": {"download", "inline"}},
	}}
	if err := NewProxyService(controller).TestAutoGroups(context.Background(), "", time.Second); err != nil {
		t.Fatalf("TestAutoGroups: %v", err)
	}
	want := []model.ProxyTarget{
		{Name: "plain"},
		{Name: "only-provider", Provider: "download"},
		{Name: "grid", Provider: "download"},
		{Name: "grid", Provider: "inline"},
	}
	// The nodes are tested concurrently, so the order is no part of the answer.
	got := controller.targets
	if len(got) != len(want) {
		t.Fatalf("targets = %+v, want %+v", got, want)
	}
	for _, target := range want {
		if !slices.Contains(got, target) {
			t.Errorf("targets %+v do not carry %+v", got, target)
		}
	}
}
