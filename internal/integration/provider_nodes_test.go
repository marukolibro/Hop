package integration

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"hop/internal/model"
	"hop/internal/repository/mihomo"
	"hop/internal/service"
)

// TestProviderNodesDelay tests the nodes a proxy provider supplies, which a
// real core serves only through the provider, beside nodes of the profile's own
// listed by enough groups that the core's list of providers passes the 4 MiB
// the client reads of any other response.
func TestProviderNodesDelay(t *testing.T) {
	h := newHarness(t, t.TempDir())
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	var own, groups strings.Builder
	var names []string
	for i := range 900 {
		name := fmt.Sprintf("🇯🇵日本高速%04d|CTCU|0.5x", i)
		names = append(names, fmt.Sprintf("%q", name))
		fmt.Fprintf(&own, "  - {name: %q, type: http, server: 127.0.0.1, port: 1}\n", name)
	}
	for i := range 15 {
		fmt.Fprintf(&groups, "  - {name: Own%d, type: select, proxies: [%s]}\n", i, strings.Join(names, ", "))
	}
	profile := "proxies:\n" + own.String() + `
proxy-providers:
  "供应/一":
    type: inline
    payload:
      - {name: "HK 01/直连", type: direct}
      - {name: "down", type: http, server: 127.0.0.1, port: 1}
      - {name: "shared", type: http, server: 127.0.0.1, port: 1}
  "供应/二":
    type: inline
    payload:
      - {name: "shared", type: direct}
proxy-groups:
  - {name: Supplied, type: select, use: ["供应/一"]}
  - {name: Second, type: select, use: ["供应/二"]}
` + groups.String() + "rules: [\"MATCH,Supplied\"]\n"
	config, err := service.RuntimeConfig([]byte(profile), model.RulesProvider, nil, service.RuntimeSettings{
		MixedPort: testMixedPort, ControllerAddr: testController, ControllerSecret: testSecret,
		BindAddress: "127.0.0.1", LogLevel: "warning", BootstrapGroupName: "Hop", Mode: model.ModeRule,
	})
	if err != nil {
		t.Fatalf("build config: %v", err)
	}
	runnerCtx, stop := context.WithCancel(ctx)
	runner := mihomo.NewRunner(runnerCtx, h.cfg, h.client)
	if err := runner.Start(config); err != nil {
		stop()
		t.Fatalf("start core: %v", err)
	}
	defer func() {
		stop()
		if err := runner.Stop(); err != nil {
			t.Errorf("stop core: %v", err)
		}
	}()
	// A delay under a millisecond reads as 0, which is a node that is down.
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(5 * time.Millisecond)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer site.Close()

	proxies := service.NewProxyService(h.client)
	if err := proxies.TestDelay(ctx, "Supplied", site.URL, 2*time.Second); err != nil {
		t.Fatalf("test the provider's nodes: %v", err)
	}
	if delay, err := proxies.TestNode(ctx, "HK 01/直连", site.URL, 2*time.Second); err != nil || delay == 0 {
		t.Errorf("test one provider node = %d, %v, want a delay", delay, err)
	}
	if delay, err := proxies.TestNode(ctx, "shared", site.URL, 2*time.Second); err != nil || delay == 0 {
		t.Errorf("test a name two providers share = %d, %v, want the delay of the one that answers", delay, err)
	}
	snapshot, err := h.client.Snapshot(ctx)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if got := snapshot.Delays["HK 01/直连"]; got == 0 {
		t.Error("the provider node that answers shows no delay")
	}
	if got := snapshot.Delays["shared"]; got == 0 {
		t.Error("the shared name shows down, though one provider's node answers")
	}
	if got, measured := snapshot.Delays["down"]; !measured || got != 0 {
		t.Errorf("the provider node that is down = %d (measured %v), want a measured 0", got, measured)
	}
}
