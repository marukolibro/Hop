package mcp

import (
	"context"
	"encoding/json/v2"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"hop/internal/model"
	"hop/internal/service"
)

type fakeDeps struct {
	mu      sync.Mutex
	mode    string
	rules   []model.CustomRule
	fakeIP  []string
	bypass  []string
	port    int
	cfg     model.Settings
	active  string
	subs    []model.SubscriptionSummary
	conns   model.Connections
	events  []model.MCPChangeEvent
	flushed int
}

func newFakeDeps() *fakeDeps {
	return &fakeDeps{
		mode: model.ModeRule,
		port: 17890,
		cfg:  service.DefaultSettings(),
		rules: []model.CustomRule{
			{Type: model.CustomRuleDomainSuffix, Value: "corp.internal", Target: model.CustomRuleDirect},
		},
		active: "sub-1",
		subs: []model.SubscriptionSummary{
			{ID: "sub-1", Name: "Primary", Source: model.SourceRemote, Host: "provider.example", Rules: model.RulesHop},
		},
		conns: model.Connections{
			Active: []model.Connection{
				{ID: "c1", Host: "api.openai.com", Port: "443", Network: "tcp", Process: "curl", Chain: []string{"AI", "SG-01"}, Upload: 100, Download: 200, Start: time.Now()},
			},
			UploadTotal:   100,
			DownloadTotal: 200,
		},
	}
}

func (f *fakeDeps) View(context.Context, int) (model.ProxyView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return model.ProxyView{
		Mode: f.mode,
		Groups: []model.GroupView{
			{
				Name: "Proxy", Label: "Proxy", Type: model.GroupSelector, Kind: model.GroupKindMain,
				Selected: "SG-01", Selectable: true,
				Exit: model.NodeView{Name: "SG-01", Delay: model.Delay{Measured: true, Millis: 42}},
				Regions: []model.RegionView{
					{Name: "Singapore", Flag: "🇸🇬", Nodes: []model.NodeView{
						{Name: "SG-01", Title: "01", Delay: model.Delay{Measured: true, Millis: 42}},
						{Name: "SG-02", Title: "02", Delay: model.Delay{Measured: true, Millis: 0}},
					}},
				},
			},
		},
		Route: []model.RouteHop{{Name: "Proxy"}, {Name: "SG-01"}},
	}, nil
}

func (f *fakeDeps) Select(context.Context, string, string) error { return nil }
func (f *fakeDeps) Reset(context.Context, string) error          { return nil }
func (f *fakeDeps) FlushDNSCache(context.Context) error {
	f.mu.Lock()
	f.flushed++
	f.mu.Unlock()
	return nil
}
func (f *fakeDeps) TestDelay(context.Context, string, string, time.Duration) error { return nil }
func (f *fakeDeps) TestNode(context.Context, string, string, time.Duration) (int, error) {
	return 38, nil
}
func (f *fakeDeps) TestAutoGroups(context.Context, string, time.Duration) error { return nil }

func (f *fakeDeps) Current(context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.mode, nil
}
func (f *fakeDeps) Set(_ context.Context, mode string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mode = mode
	return nil
}

func (f *fakeDeps) List(context.Context) (model.SubscriptionsView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return model.SubscriptionsView{Items: f.subs, ActiveID: f.active}, nil
}
func (f *fakeDeps) Use(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.active = id
	return nil
}
func (f *fakeDeps) UpdateMeta(_ context.Context, id string, name *string, rules *model.RuleSource) (model.SubscriptionSummary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.subs {
		if f.subs[i].ID == id {
			if name != nil {
				f.subs[i].Name = *name
			}
			if rules != nil {
				f.subs[i].Rules = *rules
			}
			return f.subs[i], nil
		}
	}
	return model.SubscriptionSummary{}, errors.New("not found")
}
func (f *fakeDeps) Update(context.Context, string) error { return nil }
func (f *fakeDeps) UpdateAll(context.Context) error      { return nil }

type fakeRulesAdapter struct{ d *fakeDeps }

func (a fakeRulesAdapter) List() ([]model.CustomRule, error) {
	a.d.mu.Lock()
	defer a.d.mu.Unlock()
	out := make([]model.CustomRule, len(a.d.rules))
	copy(out, a.d.rules)
	return out, nil
}
func (a fakeRulesAdapter) Save(_ context.Context, rules []model.CustomRule) error {
	a.d.mu.Lock()
	defer a.d.mu.Unlock()
	out := make([]model.CustomRule, len(rules))
	copy(out, rules)
	a.d.rules = out
	return nil
}
func (a fakeRulesAdapter) Upsert(_ context.Context, incoming []model.CustomRule, _ *int) ([]model.CustomRule, int, int, error) {
	a.d.mu.Lock()
	defer a.d.mu.Unlock()
	a.d.rules = append(a.d.rules, incoming...)
	return a.d.rules, len(incoming), 0, nil
}
func (a fakeRulesAdapter) Delete(_ context.Context, _ []model.CustomRule, indexes []int) ([]model.CustomRule, int, error) {
	a.d.mu.Lock()
	defer a.d.mu.Unlock()
	if len(indexes) > 0 && indexes[0] >= 0 && indexes[0] < len(a.d.rules) {
		a.d.rules = append(a.d.rules[:indexes[0]], a.d.rules[indexes[0]+1:]...)
		return a.d.rules, 1, nil
	}
	return a.d.rules, 0, nil
}
func (a fakeRulesAdapter) SetEnabled(_ context.Context, _ string, _ string, index *int, enabled bool) ([]model.CustomRule, error) {
	a.d.mu.Lock()
	defer a.d.mu.Unlock()
	if index != nil && *index >= 0 && *index < len(a.d.rules) {
		a.d.rules[*index].Disabled = !enabled
	}
	return a.d.rules, nil
}
func (a fakeRulesAdapter) Move(context.Context, int, int) ([]model.CustomRule, error) {
	return a.List()
}

type fakeInspectAdapter struct{}

func (fakeInspectAdapter) ListRules(context.Context) ([]model.ActiveRule, error) {
	return []model.ActiveRule{
		{Index: 0, Type: "DomainSuffix", Payload: "openai.com", Proxy: "Proxy", HitCount: 12},
		{Index: 1, Type: "Match", Payload: "", Proxy: "DIRECT", HitCount: 3},
	}, nil
}
func (fakeInspectAdapter) ListProviders(context.Context) ([]model.ProviderSummary, error) {
	return []model.ProviderSummary{{Kind: model.ProviderKindRule, Name: "cn", VehicleType: "HTTP", Count: 100}}, nil
}
func (fakeInspectAdapter) UpdateProvider(context.Context, string, string) error { return nil }
func (fakeInspectAdapter) UpdateAllProviders(context.Context, []model.ProviderSummary) error {
	return nil
}

type fakeMonitorAdapter struct{ d *fakeDeps }

func (m fakeMonitorAdapter) Connections(context.Context) (model.Connections, error) {
	m.d.mu.Lock()
	defer m.d.mu.Unlock()
	return m.d.conns, nil
}
func (m fakeMonitorAdapter) CloseConnection(context.Context, string) error { return nil }
func (m fakeMonitorAdapter) CloseAllConnections(context.Context) error     { return nil }
func (m fakeMonitorAdapter) RecentLogs(string, string, int) []model.LogEntry {
	return []model.LogEntry{{Level: model.LogWarning, Message: "sample warning", Time: time.Now()}}
}
func (m fakeMonitorAdapter) LatestMemory() (model.Memory, bool) {
	return model.Memory{App: 1024, Core: 2048}, true
}

type fakeTrafficAdapter struct{}

func (fakeTrafficAdapter) Summary(time.Time) model.TrafficView {
	return model.TrafficView{Today: model.TrafficSplit{ProxyDown: 512}}
}

type fakeCoreAdapter struct{}

func (fakeCoreAdapter) Info(context.Context) (model.CoreInfo, error) {
	return model.CoreInfo{Version: "v1.19.33", Origin: model.CoreBundled}, nil
}

type fakeSettingsAdapter struct{ d *fakeDeps }

func (a fakeSettingsAdapter) Load() (model.Settings, error) {
	a.d.mu.Lock()
	defer a.d.mu.Unlock()
	return a.d.cfg, nil
}
func (a fakeSettingsAdapter) Update(fn func(*model.Settings) error) (model.Settings, error) {
	a.d.mu.Lock()
	defer a.d.mu.Unlock()
	if err := fn(&a.d.cfg); err != nil {
		return model.Settings{}, err
	}
	return a.d.cfg, nil
}

type fakeGeodataAdapter struct{}

func (fakeGeodataAdapter) Status() (model.GeodataStatus, error) { return model.GeodataStatus{}, nil }

type fakeFakeIPAdapter struct{ d *fakeDeps }

func (a fakeFakeIPAdapter) List() []string { return a.d.fakeIP }
func (a fakeFakeIPAdapter) Update(_ context.Context, add []string, _ []string, replace *[]string) ([]string, error) {
	if replace != nil {
		a.d.fakeIP = *replace
	} else {
		a.d.fakeIP = append(a.d.fakeIP, add...)
	}
	return a.d.fakeIP, nil
}

type fakeSysProxyAdapter struct{ d *fakeDeps }

func (a fakeSysProxyAdapter) Status(context.Context) (model.SystemProxyStatus, error) {
	return model.SystemProxyStatus{Owner: model.ProxyOwnerHop}, nil
}
func (a fakeSysProxyAdapter) BypassList() []string { return a.d.bypass }
func (a fakeSysProxyAdapter) UpdateBypass(_ context.Context, add []string, _ []string, replace *[]string) ([]string, error) {
	if replace != nil {
		a.d.bypass = *replace
	} else {
		a.d.bypass = append(a.d.bypass, add...)
	}
	return a.d.bypass, nil
}

type fakeTunAdapter struct{}

func (fakeTunAdapter) Status(context.Context) (model.TunStatus, error) {
	return model.TunStatus{HelperInstalled: true, On: false}, nil
}

type fakeUnlockAdapter struct{}

func (fakeUnlockAdapter) CheckServices(_ context.Context, report func(model.UnlockResult)) error {
	report(model.UnlockResult{Service: model.UnlockChatGPT, State: model.UnlockAvailable, Region: "SG", Latency: 120 * time.Millisecond})
	return nil
}

type fakeLANAdapter struct{}

func (fakeLANAdapter) Status(context.Context) (model.LANStatus, error) {
	return model.LANStatus{
		Enabled:   true,
		Account:   model.LANCredential{Username: "hop", Password: "SUPER_SECRET_LAN_PASSWORD"},
		Addresses: []string{"192.168.1.5:17890"},
	}, nil
}

type fakePortAdapter struct{ d *fakeDeps }

func (a fakePortAdapter) Current() int { return a.d.port }
func (a fakePortAdapter) Skipped() int { return 0 }
func (a fakePortAdapter) Change(_ context.Context, p int) error {
	a.d.port = p
	return nil
}

type bearerTransport struct {
	token string
	base  http.RoundTripper
}

func (t bearerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	if t.token != "" {
		clone.Header.Set("Authorization", "Bearer "+t.token)
	}
	return t.base.RoundTrip(clone)
}

func TestMCPServerSecurityModesAndTools(t *testing.T) {
	fake := newFakeDeps()
	tokenState := service.NewMCPTokenState()
	tokenState.Set("secret-token-1")

	srv := NewServer(Deps{
		Proxies:       fake,
		Modes:         fake,
		Subscriptions: fake,
		Rules:         fakeRulesAdapter{fake},
		RuleInspect:   fakeInspectAdapter{},
		Monitor:       fakeMonitorAdapter{fake},
		Traffic:       fakeTrafficAdapter{},
		Core:          fakeCoreAdapter{},
		Settings:      fakeSettingsAdapter{fake},
		Geodata:       fakeGeodataAdapter{},
		FakeIP:        fakeFakeIPAdapter{fake},
		SystemProxy:   fakeSysProxyAdapter{fake},
		Tun:           fakeTunAdapter{},
		Unlock:        fakeUnlockAdapter{},
		LAN:           fakeLANAdapter{},
		Port:          fakePortAdapter{fake},
		AppVersion:    "0.6.14",
		ProxyHost:     "127.0.0.1",
		GOOS:          "darwin",
	}, tokenState.Verify, func(ev model.MCPChangeEvent) {
		fake.mu.Lock()
		fake.events = append(fake.events, ev)
		fake.mu.Unlock()
	})

	if err := srv.Start(t.Context(), "127.0.0.1:0", model.MCPModeReadOnly); err != nil {
		t.Fatalf("Start() error: %v", err)
	}
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Stop(stopCtx)
	})
	endpoint := "http://" + srv.BoundAddr() + mcpPath

	// 1. Missing token -> 401
	resp, err := http.Post(endpoint, "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("missing token status = %d, want 401", resp.StatusCode)
	}

	// 2. Bad Host -> 403
	req, _ := http.NewRequest(http.MethodPost, endpoint, strings.NewReader(`{}`))
	req.Host = "evil.example:80"
	req.Header.Set("Authorization", "Bearer secret-token-1")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("bad host status = %d, want 403", resp.StatusCode)
	}

	// 3. Cross-origin browser request -> 403
	req, _ = http.NewRequest(http.MethodPost, endpoint, strings.NewReader(`{}`))
	req.Header.Set("Origin", "https://evil.example")
	req.Header.Set("Authorization", "Bearer secret-token-1")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin status = %d, want 403", resp.StatusCode)
	}

	connectClient := func(token string) (*mcp.ClientSession, error) {
		client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0.0"}, nil)
		transport := &mcp.StreamableClientTransport{
			Endpoint: endpoint,
			HTTPClient: &http.Client{
				Transport: bearerTransport{token: token, base: http.DefaultTransport},
			},
		}
		return client.Connect(t.Context(), transport, nil)
	}

	// 4. Read-only mode exposes exactly 15 tools and no write tools.
	session, err := connectClient("secret-token-1")
	if err != nil {
		t.Fatalf("Connect() readonly failed: %v", err)
	}
	defer session.Close()
	toolsRes, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("ListTools() error: %v", err)
	}
	if len(toolsRes.Tools) != 15 {
		t.Fatalf("readonly tool count = %d, want 15", len(toolsRes.Tools))
	}
	for _, tool := range toolsRes.Tools {
		switch tool.Name {
		case "set_system_proxy", "set_tun", "propose_subscription", "set_mode":
			t.Fatalf("unexpected tool exposed in readonly mode: %q", tool.Name)
		}
	}

	// 5. get_config never leaks LAN password.
	cfgRes, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "get_config"})
	if err != nil || cfgRes.IsError {
		t.Fatalf("get_config failed: res=%+v err=%v", cfgRes, err)
	}
	rawCfg, _ := json.Marshal(cfgRes.StructuredContent)
	if strings.Contains(string(rawCfg), "SUPER_SECRET_LAN_PASSWORD") {
		t.Fatalf("get_config leaked LAN password: %s", rawCfg)
	}

	// 6. Resource read & Prompt get work.
	resRead, err := session.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: "hop://overview"})
	if err != nil || len(resRead.Contents) != 1 || !strings.Contains(resRead.Contents[0].Text, "0.6.14") {
		t.Fatalf("ReadResource(hop://overview) failed: %+v err=%v", resRead, err)
	}
	promptRes, err := session.GetPrompt(t.Context(), &mcp.GetPromptParams{
		Name:      "diagnose-route",
		Arguments: map[string]string{"target": "openai.com"},
	})
	if err != nil || len(promptRes.Messages) == 0 {
		t.Fatalf("GetPrompt failed: %+v err=%v", promptRes, err)
	}

	// 7. Switching to configure mode exposes all 33 tools (15 read + 18 write).
	srv.SetMode(model.MCPModeConfigure)
	toolsRes, err = session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("ListTools() configure error: %v", err)
	}
	if len(toolsRes.Tools) != 33 {
		t.Fatalf("configure tool count = %d, want 33", len(toolsRes.Tools))
	}
	for _, tool := range toolsRes.Tools {
		switch tool.Name {
		case "set_system_proxy", "set_tun", "propose_subscription":
			t.Fatalf("excluded high-impact tool was exposed: %q", tool.Name)
		}
	}

	// 8. Execute write tool and verify state mutation + change event emission.
	modeRes, err := session.CallTool(t.Context(), &mcp.CallToolParams{
		Name:      "set_mode",
		Arguments: map[string]any{"mode": "global"},
	})
	if err != nil || modeRes.IsError {
		t.Fatalf("set_mode failed: res=%+v err=%v", modeRes, err)
	}
	if fake.mode != model.ModeGlobal {
		t.Fatalf("mode = %q, want global", fake.mode)
	}
	if len(fake.events) == 0 || fake.events[0].Kind != model.MCPChangeMode {
		t.Fatalf("expected MCPChangeMode event, got %+v", fake.events)
	}
	if fake.events[0].Action != model.MCPChangeSetMode || fake.events[0].Fields.Mode != model.ModeGlobal {
		t.Fatalf("expected structured mode change event, got %+v", fake.events[0])
	}

	// 9. Token rotation + ResetSessions rejects old token immediately.
	tokenState.Set("secret-token-2")
	srv.ResetSessions()
	if _, err := connectClient("secret-token-1"); err == nil {
		t.Fatal("old token must fail after rotation")
	}
	s2, err := connectClient("secret-token-2")
	if err != nil {
		t.Fatalf("new token should connect after rotation: %v", err)
	}
	_ = s2.Close()
}

func TestMCPUpdateSettingsReturnsEffectiveDelayTestURL(t *testing.T) {
	fake := newFakeDeps()
	srv := NewServer(Deps{Settings: fakeSettingsAdapter{fake}}, nil, nil)
	srv.SetMode(model.MCPModeConfigure)
	blank := "  \t"
	_, out, err := srv.toolUpdateSettings(t.Context(), nil, updateSettingsInput{DelayTestURL: &blank})
	if err != nil {
		t.Fatalf("toolUpdateSettings() error: %v", err)
	}
	if out.DelayTestURL != service.DefaultDelayTestURL {
		t.Fatalf("delayTestUrl = %q, want %q", out.DelayTestURL, service.DefaultDelayTestURL)
	}
	custom := " https://example.test/generate_204 "
	_, out, err = srv.toolUpdateSettings(t.Context(), nil, updateSettingsInput{DelayTestURL: &custom})
	if err != nil {
		t.Fatalf("toolUpdateSettings() custom URL error: %v", err)
	}
	if out.DelayTestURL != "https://example.test/generate_204" {
		t.Fatalf("custom delayTestUrl = %q", out.DelayTestURL)
	}
}

func TestMCPInitializeUsesDevVersionWhenAppVersionIsBlank(t *testing.T) {
	token := "test-token"
	srv := NewServer(Deps{AppVersion: " \t"}, func(got string) bool { return got == token }, nil)
	if err := srv.Start(t.Context(), "127.0.0.1:0", model.MCPModeReadOnly); err != nil {
		t.Fatalf("Start() error: %v", err)
	}
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Stop(stopCtx)
	})
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0.0"}, nil)
	transport := &mcp.StreamableClientTransport{
		Endpoint:   "http://" + srv.BoundAddr() + mcpPath,
		HTTPClient: &http.Client{Transport: bearerTransport{token: token, base: http.DefaultTransport}},
	}
	session, err := client.Connect(t.Context(), transport, nil)
	if err != nil {
		t.Fatalf("Connect() error: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	result := session.InitializeResult()
	if result == nil {
		t.Fatal("initialize result is nil")
	}
	if result.ServerInfo == nil || result.ServerInfo.Version != "dev" {
		t.Fatalf("serverInfo = %+v, want version dev", result.ServerInfo)
	}
}

type nestedProxyDeps struct {
	view model.ProxyView
}

func (n nestedProxyDeps) View(context.Context, int) (model.ProxyView, error) { return n.view, nil }
func (nestedProxyDeps) Select(context.Context, string, string) error         { return nil }
func (nestedProxyDeps) Reset(context.Context, string) error                  { return nil }
func (nestedProxyDeps) FlushDNSCache(context.Context) error                  { return nil }
func (nestedProxyDeps) TestDelay(context.Context, string, string, time.Duration) error {
	return nil
}
func (nestedProxyDeps) TestNode(context.Context, string, string, time.Duration) (int, error) {
	return 35, nil
}
func (nestedProxyDeps) TestAutoGroups(context.Context, string, time.Duration) error { return nil }

func TestMCPTestDelayNestedGroupsFallbackAndNotify(t *testing.T) {
	fake := newFakeDeps()
	view := model.ProxyView{
		Mode: model.ModeRule,
		Groups: []model.GroupView{
			{
				Name:   "Proxy",
				Kind:   model.GroupKindMain,
				Others: []model.NodeView{{Name: "SG"}, {Name: "DIRECT"}},
			},
			{
				Name: "SG",
				Kind: model.GroupKindRegion,
				Regions: []model.RegionView{{
					Name: "Singapore",
					Nodes: []model.NodeView{
						{Name: "SG-01", Delay: model.Delay{Measured: true, Millis: 42}},
						{Name: "SG-02", Delay: model.Delay{Measured: true, Millis: 0}},
						{Name: "PlanInfo", PlanNote: true, Delay: model.Delay{Measured: true, Millis: 10}},
					},
				}},
			},
		},
	}
	var events []model.MCPChangeEvent
	srv := NewServer(Deps{
		Proxies:  nestedProxyDeps{view: view},
		Settings: fakeSettingsAdapter{fake},
	}, nil, func(ev model.MCPChangeEvent) {
		events = append(events, ev)
	})

	_, out, err := srv.toolTestDelay(t.Context(), nil, testDelayInput{Group: "Proxy"})
	if err != nil {
		t.Fatalf("toolTestDelay(group) error: %v", err)
	}
	if out.Tested != 2 || out.Reachable != 1 || out.Failed != 1 || len(out.Results) != 1 || out.Results[0].Name != "SG-01" {
		t.Fatalf("nested group delay output = %+v, want 2 tested (1 reachable SG-01, 1 failed)", out)
	}

	// No auto groups -> falls back to first group's leaf nodes.
	_, outAuto, err := srv.toolTestDelay(t.Context(), nil, testDelayInput{})
	if err != nil {
		t.Fatalf("toolTestDelay(auto fallback) error: %v", err)
	}
	if outAuto.Tested != 2 || outAuto.Reachable != 1 || outAuto.Failed != 1 {
		t.Fatalf("auto fallback delay output = %+v, want 2 tested (1 reachable, 1 failed)", outAuto)
	}

	if len(events) != 2 || events[0].Kind != model.MCPChangeProxies || events[0].Action != "" {
		t.Fatalf("expected silent MCPChangeProxies notifications, got %+v", events)
	}
}

type recordingInspectAdapter struct {
	providers  []model.ProviderSummary
	singleKind string
	singleName string
	bulk       []model.ProviderSummary
}

func (r *recordingInspectAdapter) ListRules(context.Context) ([]model.ActiveRule, error) {
	return nil, nil
}
func (r *recordingInspectAdapter) ListProviders(context.Context) ([]model.ProviderSummary, error) {
	return r.providers, nil
}
func (r *recordingInspectAdapter) UpdateProvider(_ context.Context, kind string, name string) error {
	r.singleKind = kind
	r.singleName = name
	return nil
}
func (r *recordingInspectAdapter) UpdateAllProviders(_ context.Context, providers []model.ProviderSummary) error {
	r.bulk = providers
	return nil
}

func TestMCPUpdateProvidersFilteringAndKindInference(t *testing.T) {
	rec := &recordingInspectAdapter{
		providers: []model.ProviderSummary{
			{Kind: model.ProviderKindRule, Name: "cn"},
			{Kind: model.ProviderKindProxy, Name: "airport"},
			{Kind: model.ProviderKindRule, Name: "shared"},
			{Kind: model.ProviderKindProxy, Name: "shared"},
		},
	}
	srv := NewServer(Deps{RuleInspect: rec}, nil, nil)
	srv.SetMode(model.MCPModeConfigure)

	// Invalid kind rejected.
	if _, _, err := srv.toolUpdateProviders(t.Context(), nil, updateProvidersInput{Kind: "other"}); err == nil {
		t.Fatal("expected error for invalid kind")
	}

	// Kind-only bulk update filters strictly to matching kind.
	if _, _, err := srv.toolUpdateProviders(t.Context(), nil, updateProvidersInput{Kind: "rule"}); err != nil {
		t.Fatalf("bulk rule update error: %v", err)
	}
	if len(rec.bulk) != 2 || rec.bulk[0].Name != "cn" || rec.bulk[1].Name != "shared" {
		t.Fatalf("bulk filtered = %+v, want cn and shared rule providers", rec.bulk)
	}

	// Name-only resolves unique provider kind automatically.
	if _, _, err := srv.toolUpdateProviders(t.Context(), nil, updateProvidersInput{Name: "airport"}); err != nil {
		t.Fatalf("unique name update error: %v", err)
	}
	if rec.singleKind != model.ProviderKindProxy || rec.singleName != "airport" {
		t.Fatalf("single update got (%q, %q), want (proxy, airport)", rec.singleKind, rec.singleName)
	}

	// Ambiguous name without kind returns explicit error.
	if _, _, err := srv.toolUpdateProviders(t.Context(), nil, updateProvidersInput{Name: "shared"}); err == nil {
		t.Fatal("expected ambiguity error for shared name without kind")
	}
}

func TestMCPUpsertCustomRulesWarnsOnUnknownTargetGroup(t *testing.T) {
	fake := newFakeDeps()
	srv := NewServer(Deps{
		Proxies: fake,
		Rules:   fakeRulesAdapter{fake},
	}, nil, nil)
	srv.SetMode(model.MCPModeConfigure)

	_, out, err := srv.toolUpsertCustomRules(t.Context(), nil, upsertCustomRulesInput{
		Rules: []customRuleInput{
			{Type: model.CustomRuleDomainSuffix, Value: "a.example", Target: "MissingGroup"},
			{Type: model.CustomRuleDomainSuffix, Value: "b.example", Target: "Proxy"},
			{Type: model.CustomRuleDomainSuffix, Value: "c.example", Target: model.CustomRuleDirect},
		},
	})
	if err != nil {
		t.Fatalf("toolUpsertCustomRules() error: %v", err)
	}
	if len(out.Warnings) != 1 || !strings.Contains(out.Warnings[0], "MissingGroup") {
		t.Fatalf("warnings = %+v, want single warning for MissingGroup", out.Warnings)
	}
}

func TestMCPUpdateSettingsNormalizesSystemLanguage(t *testing.T) {
	fake := newFakeDeps()
	fake.cfg.Language = model.LanguageChinese
	srv := NewServer(Deps{Settings: fakeSettingsAdapter{fake}}, nil, nil)
	srv.SetMode(model.MCPModeConfigure)
	sys := "System"
	_, out, err := srv.toolUpdateSettings(t.Context(), nil, updateSettingsInput{Language: &sys})
	if err != nil {
		t.Fatalf("toolUpdateSettings(system) error: %v", err)
	}
	if out.Language != string(model.LanguageSystem) || fake.cfg.Language != model.LanguageSystem {
		t.Fatalf("language = %q (stored %q), want empty string", out.Language, fake.cfg.Language)
	}
}
