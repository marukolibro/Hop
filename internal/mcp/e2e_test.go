package mcp

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"hop/internal/model"
	"hop/internal/service"
)

type bearerRoundTripper struct {
	base  http.RoundTripper
	token string
}

func (rt bearerRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.Header.Set("Authorization", "Bearer "+rt.token)
	base := rt.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(clone)
}

type e2eProxies struct {
	mu       sync.Mutex
	selected string
	viewHits atomic.Int64
	epochs   []int
	mode     func() string
}

func (p *e2eProxies) View(_ context.Context, epoch int) (model.ProxyView, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.viewHits.Add(1)
	p.epochs = append(p.epochs, epoch)
	return model.ProxyView{
		Mode: p.mode(),
		Groups: []model.GroupView{
			{
				Name: "Proxy", Label: "Proxy", Type: model.GroupSelector, Kind: model.GroupKindMain,
				Selected: p.selected, Selectable: true,
				Exit: model.NodeView{Name: p.selected, Delay: model.Delay{Measured: true, Millis: 95}},
				Regions: []model.RegionView{
					{Name: "Hong Kong", Flag: "🇭🇰", Nodes: []model.NodeView{
						{Name: "HK-01", Title: "01", Region: "Hong Kong", Flag: "🇭🇰", Delay: model.Delay{Measured: true, Millis: 18}},
					}},
					{Name: "Singapore", Flag: "🇸🇬", Nodes: []model.NodeView{
						{Name: "SG-01", Title: "01", Region: "Singapore", Flag: "🇸🇬", Delay: model.Delay{Measured: true, Millis: 42}},
						{Name: "SG-02", Title: "02", Region: "Singapore", Flag: "🇸🇬", Delay: model.Delay{Measured: true, Millis: 95}},
					}},
				},
			},
		},
		Route: []model.RouteHop{{Name: "Proxy"}, {Name: p.selected}},
	}, nil
}

func (p *e2eProxies) Select(_ context.Context, _ string, proxy string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.selected = proxy
	return nil
}

func (p *e2eProxies) Reset(context.Context, string) error                            { return nil }
func (p *e2eProxies) FlushDNSCache(context.Context) error                            { return nil }
func (p *e2eProxies) TestDelay(context.Context, string, string, time.Duration) error { return nil }
func (p *e2eProxies) TestNode(context.Context, string, string, time.Duration) (int, error) {
	return 40, nil
}
func (p *e2eProxies) TestAutoGroups(context.Context, string, time.Duration) error { return nil }

func connectStreamableClient(t *testing.T, endpoint string, token string) *mcp.ClientSession {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "hop-e2e-test", Version: "1.0.0"}, nil)
	transport := &mcp.StreamableClientTransport{
		Endpoint: endpoint,
		HTTPClient: &http.Client{
			Transport: bearerRoundTripper{token: token},
		},
		MaxRetries:           -1,
		DisableStandaloneSSE: true,
	}
	sess, err := client.Connect(t.Context(), transport, nil)
	if err != nil {
		t.Fatalf("client.Connect: %v", err)
	}
	t.Cleanup(func() { _ = sess.Close() })
	return sess
}

func decodeToolResult[T any](t *testing.T, res *mcp.CallToolResult) T {
	t.Helper()
	if res == nil || res.IsError {
		t.Fatalf("tool call returned error: %+v", res)
	}
	var out T
	if res.StructuredContent != nil {
		raw, err := json.Marshal(res.StructuredContent)
		if err != nil {
			t.Fatalf("marshal structured content: %v", err)
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("unmarshal structured content (%s): %v", raw, err)
		}
		return out
	}
	if len(res.Content) == 0 {
		t.Fatal("tool result has no content")
	}
	tc, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("unexpected content type %T", res.Content[0])
	}
	if err := json.Unmarshal([]byte(tc.Text), &out); err != nil {
		t.Fatalf("unmarshal text content (%s): %v", tc.Text, err)
	}
	return out
}

func TestMCPStreamableHTTPEndToEnd(t *testing.T) {
	deps := newFakeDeps()
	deps.conns.Active = append(deps.conns.Active, model.Connection{
		ID: "live-1", Host: "api.openai.com", Port: "443", Network: "tcp",
		Process: "curl", Rule: "GeoSite(openai)", Chain: []string{"Proxy", "SG-01"},
	})
	proxies := &e2eProxies{
		selected: "SG-02",
		mode: func() string {
			deps.mu.Lock()
			defer deps.mu.Unlock()
			return deps.mode
		},
	}

	tokenState := service.NewMCPTokenState()
	tokenState.Set("tok-e2e-initial")
	srv := NewServer(Deps{
		Proxies:       proxies,
		Modes:         deps,
		Subscriptions: deps,
		Rules:         fakeRulesAdapter{d: deps},
		RuleInspect:   fakeInspectAdapter{},
		Monitor:       fakeMonitorAdapter{d: deps},
		Traffic:       fakeTrafficAdapter{},
		Core:          fakeCoreAdapter{},
		Settings:      fakeSettingsAdapter{d: deps},
		Geodata:       fakeGeodataAdapter{},
		FakeIP:        fakeFakeIPAdapter{d: deps},
		SystemProxy:   fakeSysProxyAdapter{d: deps},
		Tun:           fakeTunAdapter{},
		Unlock:        fakeUnlockAdapter{},
		LAN:           fakeLANAdapter{},
		Port:          fakePortAdapter{d: deps},
		AppVersion:    "test",
		ProxyHost:     "127.0.0.1",
		GOOS:          "darwin",
	}, tokenState.Verify, nil)

	readyCh := make(chan struct{})
	srv.SetCoreReady(func(ctx context.Context) error {
		select {
		case <-readyCh:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})

	if err := srv.Start(t.Context(), "127.0.0.1:0", model.MCPModeConfigure); err != nil {
		t.Fatalf("srv.Start: %v", err)
	}
	t.Cleanup(func() { _ = srv.Stop(context.Background()) })
	endpoint := "http://" + srv.BoundAddr() + mcpPath

	sess := connectStreamableClient(t, endpoint, "tok-e2e-initial")

	// Core readiness gate: unblock after 80ms and confirm tools/call waits cleanly.
	start := time.Now()
	time.AfterFunc(80*time.Millisecond, func() { close(readyCh) })
	overviewRes, err := sess.CallTool(t.Context(), &mcp.CallToolParams{Name: "get_overview"})
	if err != nil {
		t.Fatalf("get_overview failed: %v", err)
	}
	if elapsed := time.Since(start); elapsed < 60*time.Millisecond {
		t.Fatalf("get_overview returned before coreReady closed (%v)", elapsed)
	}
	ov := decodeToolResult[overviewOutput](t, overviewRes)
	if ov.Mode != model.ModeRule || ov.ProxyPort != 17890 {
		t.Fatalf("unexpected overview: %+v", ov)
	}

	// Read tools must keep the same view epoch (no cache thrashing).
	_, err = sess.CallTool(t.Context(), &mcp.CallToolParams{Name: "list_proxy_groups"})
	if err != nil {
		t.Fatalf("list_proxy_groups: %v", err)
	}
	proxies.mu.Lock()
	epochsBeforeWrite := append([]int(nil), proxies.epochs...)
	proxies.mu.Unlock()
	if len(epochsBeforeWrite) < 2 || epochsBeforeWrite[0] != epochsBeforeWrite[1] {
		t.Fatalf("read tools bumped epoch unexpectedly: %v", epochsBeforeWrite)
	}

	// diagnose_route returns both RuleIndex result and live connection matches.
	diagRes, err := sess.CallTool(t.Context(), &mcp.CallToolParams{
		Name:      "diagnose_route",
		Arguments: map[string]any{"query": "api.openai.com"},
	})
	if err != nil {
		t.Fatalf("diagnose_route: %v", err)
	}
	diag := decodeToolResult[diagnoseRouteOutput](t, diagRes)
	if !diag.Matched || len(diag.LiveMatches) == 0 || diag.LiveMatches[0].Host != "api.openai.com" {
		t.Fatalf("unexpected diagnose_route output: %+v", diag)
	}

	// preview_custom_rules simulates without mutating stored rules.
	rulesBefore, _ := (fakeRulesAdapter{d: deps}).List()
	prevRes, err := sess.CallTool(t.Context(), &mcp.CallToolParams{
		Name: "preview_custom_rules",
		Arguments: map[string]any{
			"rules":   []map[string]any{{"type": "DOMAIN-SUFFIX", "value": "example.org", "target": "DIRECT"}},
			"queries": []string{"sub.example.org", "api.openai.com"},
		},
	})
	if err != nil {
		t.Fatalf("preview_custom_rules: %v", err)
	}
	prev := decodeToolResult[previewCustomRulesOutput](t, prevRes)
	if prev.Added != 1 || len(prev.Queries) != 2 || !prev.Queries[0].Changed || prev.Queries[0].After.Exit != "DIRECT" {
		t.Fatalf("unexpected preview output: %+v", prev)
	}
	rulesAfterPreview, _ := (fakeRulesAdapter{d: deps}).List()
	if len(rulesAfterPreview) != len(rulesBefore) {
		t.Fatalf("preview mutated stored rules: before=%d after=%d", len(rulesBefore), len(rulesAfterPreview))
	}

	// pick_fastest_node dry-run + apply excluding Hong Kong selects SG-01 (42ms).
	pickDryRes, err := sess.CallTool(t.Context(), &mcp.CallToolParams{
		Name:      "pick_fastest_node",
		Arguments: map[string]any{"exclude": "HK,Hong Kong", "apply": false},
	})
	if err != nil {
		t.Fatalf("pick_fastest_node dry-run: %v", err)
	}
	pickDry := decodeToolResult[pickFastestNodeOutput](t, pickDryRes)
	if pickDry.Applied || len(pickDry.Candidates) != 2 || pickDry.Candidates[0].Name != "SG-01" {
		t.Fatalf("unexpected pick dry-run: %+v", pickDry)
	}
	pickApplyRes, err := sess.CallTool(t.Context(), &mcp.CallToolParams{
		Name:      "pick_fastest_node",
		Arguments: map[string]any{"exclude": "HK,Hong Kong", "apply": true},
	})
	if err != nil {
		t.Fatalf("pick_fastest_node apply: %v", err)
	}
	pickApply := decodeToolResult[pickFastestNodeOutput](t, pickApplyRes)
	if !pickApply.Applied || pickApply.Selected != "SG-01" || proxies.selected != "SG-01" {
		t.Fatalf("unexpected pick apply: %+v selected=%s", pickApply, proxies.selected)
	}

	// Undo pick_fastest_node restores SG-02.
	audit := srv.AuditLog()
	if len(audit) == 0 || !audit[0].Undoable || audit[0].Action != model.MCPChangePickFastestNode {
		t.Fatalf("unexpected audit log: %+v", audit)
	}
	undone, err := srv.Undo(t.Context(), audit[0].ID)
	if err != nil || !undone.Undone || proxies.selected != "SG-02" {
		t.Fatalf("Undo pick_fastest_node failed: err=%v undone=%+v selected=%s", err, undone, proxies.selected)
	}

	// upsert_custom_rules + undo restores exact previous rule list.
	_, err = sess.CallTool(t.Context(), &mcp.CallToolParams{
		Name: "upsert_custom_rules",
		Arguments: map[string]any{
			"rules": []map[string]any{{"type": "DOMAIN-SUFFIX", "value": "undo.example.com", "target": "DIRECT"}},
		},
	})
	if err != nil {
		t.Fatalf("upsert_custom_rules: %v", err)
	}
	audit = srv.AuditLog()
	if _, err := srv.Undo(t.Context(), audit[0].ID); err != nil {
		t.Fatalf("Undo upsert_custom_rules: %v", err)
	}
	rulesAfterUndo, _ := (fakeRulesAdapter{d: deps}).List()
	if len(rulesAfterUndo) != len(rulesBefore) {
		t.Fatalf("undo upsert rules len = %d, want %d", len(rulesAfterUndo), len(rulesBefore))
	}

	// set_mode + undo restores rule mode.
	_, err = sess.CallTool(t.Context(), &mcp.CallToolParams{
		Name:      "set_mode",
		Arguments: map[string]any{"mode": model.ModeGlobal},
	})
	if err != nil {
		t.Fatalf("set_mode: %v", err)
	}
	audit = srv.AuditLog()
	if _, err := srv.Undo(t.Context(), audit[0].ID); err != nil {
		t.Fatalf("Undo set_mode: %v", err)
	}
	if deps.mode != model.ModeRule {
		t.Fatalf("mode after undo = %q, want %q", deps.mode, model.ModeRule)
	}

	// Stats tracked all tool calls.
	calls, last := srv.Stats()
	if calls < 8 || last.IsZero() {
		t.Fatalf("unexpected stats: calls=%d last=%v", calls, last)
	}

	// Dynamic switch to read-only hides write tools.
	srv.SetMode(model.MCPModeReadOnly)
	toolsRes, err := sess.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	for _, tool := range toolsRes.Tools {
		if tool.Name == "pick_fastest_node" || tool.Name == "set_mode" {
			t.Fatalf("write tool %q must be hidden in readonly mode", tool.Name)
		}
	}

	// Token rotation invalidates old token with 401 and allows new token.
	tokenState.Set("tok-e2e-rotated")
	srv.ResetSessions()
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, endpoint, strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer tok-e2e-initial")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("old token HTTP check: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("old token status = %d, want 401", resp.StatusCode)
	}
	_ = connectStreamableClient(t, endpoint, "tok-e2e-rotated")
}
