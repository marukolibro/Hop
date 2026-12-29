package mihomo

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"hop/internal/model"
)

// fakeCore serves the controller routes a test names and records the paths
// asked of it. An unknown path answers with status, 404 unless set.
type fakeCore struct {
	routes map[string]string
	status int

	mu    sync.Mutex
	paths []string
}

func newTestClient(t *testing.T, core *fakeCore) (*Client, *fakeCore) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		core.mu.Lock()
		core.paths = append(core.paths, r.URL.Path+"?"+r.URL.RawQuery)
		core.mu.Unlock()
		body, ok := core.routes[r.URL.Path]
		if !ok {
			status := core.status
			if status == 0 {
				status = http.StatusNotFound
			}
			w.WriteHeader(status)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return NewClient(strings.TrimPrefix(server.URL, "http://"), "secret", "", server.Client(), time.Second), core
}

func (c *fakeCore) asked() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.paths)
}

// providerCore lists GLOBAL, an auto group, a plain proxy, a proxy a provider
// also supplies under the same name, and the nodes only the provider has.
func providerCore() *fakeCore {
	return &fakeCore{routes: map[string]string{
		"/proxies": `{"proxies":{
			"GLOBAL":{"type":"Selector","now":"auto","all":["auto","plain","shared"]},
			"auto":{"type":"URLTest","now":"plain","all":["plain","shared","only-provider"]},
			"plain":{"type":"Shadowsocks","history":[{"delay":42}],"udp":true},
			"shared":{"type":"Vmess","history":[{"delay":7}]}
		}}`,
		"/providers/proxies": `{"providers":{
			"inline":{"name":"inline","vehicleType":"Inline","proxies":[
				{"name":"inline-node","type":"Trojan","udp":true}
			]},
			"download":{"name":"download","vehicleType":"HTTP","proxies":[
				{"name":"only-provider","type":"Hysteria2","udp":true,"history":[{"delay":88}]},
				{"name":"shared","type":"Trojan","history":[{"delay":999}]}
			]}
		}}`,
	}}
}

// TestSnapshotMergesProviderNodes reads the nodes a provider supplies into the
// snapshot, without displacing the core's own proxy of that name or reordering
// what GLOBAL and the groups list.
func TestSnapshotMergesProviderNodes(t *testing.T) {
	client, _ := newTestClient(t, providerCore())
	snapshot, err := client.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	want := map[string][]string{"only-provider": {"download"}, "inline-node": {"inline"}}
	if len(snapshot.ProviderNodes) != len(want) {
		t.Fatalf("ProviderNodes = %v, want %v", snapshot.ProviderNodes, want)
	}
	for name, provider := range want {
		if got := snapshot.ProviderNodes[name]; !slices.Equal(got, provider) {
			t.Errorf("ProviderNodes[%s] = %q, want %q", name, got, provider)
		}
	}
	if got := snapshot.Delays["only-provider"]; got != 88 {
		t.Errorf("Delays[only-provider] = %d, want 88", got)
	}
	if got := snapshot.Delays["shared"]; got != 7 {
		t.Errorf("Delays[shared] = %d, want 7: the core's own proxy keeps its delay", got)
	}
	if got, want := snapshot.Facts["only-provider"], (model.ProxyFacts{Protocol: "Hysteria2", UDP: true}); got != want {
		t.Errorf("Facts[only-provider] = %+v, want %+v", got, want)
	}
	if len(snapshot.Groups) != 1 {
		t.Fatalf("Groups = %+v, want only auto", snapshot.Groups)
	}
	if got, want := snapshot.Groups[0].Options, []string{"plain", "shared", "only-provider"}; !slices.Equal(got, want) {
		t.Errorf("auto options = %v, want %v", got, want)
	}
	if got, want := snapshot.Global.Options, []string{"auto", "plain", "shared"}; !slices.Equal(got, want) {
		t.Errorf("global options = %v, want %v", got, want)
	}
}

// TestSnapshotAsksProvidersOnlyForTheirNodes leaves the providers' response,
// far larger than /proxies, alone when every node a group offers is in /proxies.
func TestSnapshotAsksProvidersOnlyForTheirNodes(t *testing.T) {
	client, core := newTestClient(t, &fakeCore{routes: map[string]string{
		"/proxies": `{"proxies":{
			"GLOBAL":{"type":"Selector","now":"auto","all":["auto","plain"]},
			"auto":{"type":"URLTest","now":"plain","all":["plain"]},
			"plain":{"type":"Shadowsocks","history":[{"delay":42}]}
		}}`,
	}})
	if _, err := client.Snapshot(context.Background()); err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if asked := core.asked(); len(asked) != 1 {
		t.Errorf("requests = %v, want /proxies alone", asked)
	}
}

// TestProxyDelayUsesProxyRoute tests a proxy the core's /proxies lists at its
// own delay route.
func TestProxyDelayUsesProxyRoute(t *testing.T) {
	client, core := newTestClient(t, &fakeCore{routes: map[string]string{"/proxies/plain/delay": `{"delay":123}`}})
	delay, err := client.TestProxyDelay(context.Background(), model.ProxyTarget{Name: "plain"}, "https://example.test/generate_204", time.Second)
	if err != nil {
		t.Fatalf("TestProxyDelay: %v", err)
	}
	if delay != 123 {
		t.Fatalf("delay = %d, want 123", delay)
	}
	if got := core.asked()[0]; !strings.Contains(got, "url=https%3A%2F%2Fexample.test%2Fgenerate_204") {
		t.Errorf("request %q carries no test url", got)
	}
}

// TestProxyDelayUsesProviderHealthcheck tests a provider node through its
// provider, which is the only route the core serves for it: /proxies answers
// 404 for a node it does not list.
func TestProxyDelayUsesProviderHealthcheck(t *testing.T) {
	client, core := newTestClient(t, &fakeCore{routes: map[string]string{
		"/providers/proxies/download/only-provider/healthcheck": `{"delay":55}`,
	}})
	target := model.ProxyTarget{Name: "only-provider", Provider: "download"}
	delay, err := client.TestProxyDelay(context.Background(), target, "", time.Second)
	if err != nil {
		t.Fatalf("TestProxyDelay: %v", err)
	}
	if delay != 55 {
		t.Fatalf("delay = %d, want 55", delay)
	}
	if asked := core.asked(); len(asked) != 1 || strings.HasPrefix(asked[0], "/proxies/") {
		t.Fatalf("requests = %v, want the provider healthcheck alone", asked)
	}
}

// TestProxyDelayReadsDownAsZero keeps 503 and 504 the core's answer for a proxy
// that did not answer, and every other status an error the caller reports.
func TestProxyDelayReadsDownAsZero(t *testing.T) {
	for _, tc := range []struct {
		status  int
		wantErr bool
	}{
		{status: http.StatusServiceUnavailable},
		{status: http.StatusGatewayTimeout},
		{status: http.StatusNotFound, wantErr: true},
	} {
		client, _ := newTestClient(t, &fakeCore{routes: map[string]string{}, status: tc.status})
		delay, err := client.TestProxyDelay(context.Background(), model.ProxyTarget{Name: "plain"}, "", time.Second)
		if tc.wantErr {
			if err == nil {
				t.Errorf("status %d returned no error", tc.status)
			}
			continue
		}
		if err != nil {
			t.Errorf("status %d returned %v, want no error", tc.status, err)
		}
		if delay != 0 {
			t.Errorf("status %d returned delay %d, want 0", tc.status, delay)
		}
	}
}

// TestWaitReadyWaitsForProxies ensures WaitReady keeps polling when /version
// answers before /proxies publishes the GLOBAL group.
func TestWaitReadyWaitsForProxies(t *testing.T) {
	var proxyCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/version":
			_, _ = w.Write([]byte(`{"version":"v1.19.33"}`))
		case "/proxies":
			if proxyCalls.Add(1) < 3 {
				_, _ = w.Write([]byte(`{"proxies":{}}`))
				return
			}
			_, _ = w.Write([]byte(`{"proxies":{"GLOBAL":{"type":"Selector","now":"DIRECT","all":["DIRECT"]}}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	client := NewClient(strings.TrimPrefix(server.URL, "http://"), "secret", "", server.Client(), time.Second)
	if err := WaitReady(t.Context(), client); err != nil {
		t.Fatalf("WaitReady: %v", err)
	}
	if got := proxyCalls.Load(); got < 3 {
		t.Fatalf("proxy readiness checks = %d, want at least 3", got)
	}
}
