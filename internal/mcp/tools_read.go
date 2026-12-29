package mcp

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"hop/internal/model"
	"hop/internal/service"
)

type emptyInput struct{}

func readOnlyAnnotations(title string) *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{
		Title:           title,
		ReadOnlyHint:    true,
		IdempotentHint:  true,
		DestructiveHint: new(false),
		OpenWorldHint:   new(false),
	}
}

func (s *Server) registerReadTools() {
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "get_overview",
		Title:       "Get Hop Overview",
		Description: "Return a concise snapshot of Hop's version, core status, outbound mode, active subscription summary (redacted), proxy port, system proxy/TUN status, main exit route, custom rule count, geodata timestamp, and memory usage.",
		Annotations: readOnlyAnnotations("Get Hop Overview"),
	}, s.toolGetOverview)

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "list_proxy_groups",
		Title:       "List Proxy Groups",
		Description: "List all policy groups with type, selected option, manual pin status, region breakdown counts, and current resolved exit node.",
		Annotations: readOnlyAnnotations("List Proxy Groups"),
	}, s.toolListProxyGroups)

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "list_group_nodes",
		Title:       "List Group Nodes",
		Description: "List nodes inside a policy group with optional region filter, substring search, reachable-only filter, latency sort, and limit.",
		Annotations: readOnlyAnnotations("List Group Nodes"),
	}, s.toolListGroupNodes)

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "test_delay",
		Title:       "Test Proxy Delay",
		Description: "Measure proxy latency for a single node, all nodes in a group, or all auto-selection groups when both fields are omitted.",
		Annotations: &mcp.ToolAnnotations{
			Title:           "Test Proxy Delay",
			ReadOnlyHint:    true,
			IdempotentHint:  false,
			DestructiveHint: new(false),
			OpenWorldHint:   new(true),
		},
	}, s.toolTestDelay)

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "check_unlock",
		Title:       "Check Service Unlock",
		Description: "Check availability, region, latency, and active route for the 12 built-in services (Google, GitHub, YouTube, ChatGPT, Claude, Gemini, Netflix, Disney, Prime, Spotify, TikTok, Discord).",
		Annotations: &mcp.ToolAnnotations{
			Title:           "Check Service Unlock",
			ReadOnlyHint:    true,
			IdempotentHint:  false,
			DestructiveHint: new(false),
			OpenWorldHint:   new(true),
		},
	}, s.toolCheckUnlock)

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "diagnose_route",
		Title:       "Diagnose Route",
		Description: "Evaluate a domain, URL, or IP address against active rules (using a cached rule index) and resolve the winning policy chain, exit node, and any matching live connections.",
		Annotations: readOnlyAnnotations("Diagnose Route"),
	}, s.toolDiagnoseRoute)

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "preview_custom_rules",
		Title:       "Preview Custom Rules",
		Description: "Dry-run proposed custom rule additions or edits against test domains/URLs/IPs without modifying disk or reloading the core, returning before/after routing diffs and warnings.",
		Annotations: readOnlyAnnotations("Preview Custom Rules"),
	}, s.toolPreviewCustomRules)

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "list_active_rules",
		Title:       "List Active Rules",
		Description: "Search and paginate the core's live routing rule table with hit counts.",
		Annotations: readOnlyAnnotations("List Active Rules"),
	}, s.toolListActiveRules)

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "list_custom_rules",
		Title:       "List Custom Rules",
		Description: "Return all user custom rules in match order with 0-based indexes and enabled state.",
		Annotations: readOnlyAnnotations("List Custom Rules"),
	}, s.toolListCustomRules)

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "list_providers",
		Title:       "List Providers",
		Description: "List loaded external proxy-providers and rule-providers with entry counts and update timestamps.",
		Annotations: readOnlyAnnotations("List Providers"),
	}, s.toolListProviders)

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "list_subscriptions",
		Title:       "List Subscriptions",
		Description: "List stored subscriptions using redacted summaries only (no URLs or raw config content).",
		Annotations: readOnlyAnnotations("List Subscriptions"),
	}, s.toolListSubscriptions)

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "list_connections",
		Title:       "List Connections",
		Description: "List active connections with optional host, process, route (proxy/direct), or rule filters, sorting, and limit.",
		Annotations: readOnlyAnnotations("List Connections"),
	}, s.toolListConnections)

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "get_traffic_stats",
		Title:       "Get Traffic Stats",
		Description: "Return today's and this month's traffic totals, the 30-day chart data, per-subscription monthly totals, and in-memory session app/node rankings.",
		Annotations: readOnlyAnnotations("Get Traffic Stats"),
	}, s.toolGetTrafficStats)

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "get_recent_logs",
		Title:       "Get Recent Logs",
		Description: "Return recent buffered core log entries filtered by minimum level and optional substring query.",
		Annotations: readOnlyAnnotations("Get Recent Logs"),
	}, s.toolGetRecentLogs)

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "get_config",
		Title:       "Get Hop Config",
		Description: "Return proxy port, terminal proxy command, Fake-IP exceptions, system proxy bypass list, redacted LAN status (no credentials), and safe preference settings.",
		Annotations: readOnlyAnnotations("Get Hop Config"),
	}, s.toolGetConfig)
}

// --- Output types ---

type overviewCore struct {
	Version string `json:"version"`
	Origin  string `json:"origin"`
}

type overviewSystemProxy struct {
	Owner string `json:"owner"`
	Other string `json:"other,omitempty"`
}

type overviewTun struct {
	On              bool   `json:"on"`
	HelperInstalled bool   `json:"helperInstalled"`
	HelperOutdated  bool   `json:"helperOutdated,omitzero"`
	Taken           bool   `json:"taken,omitzero"`
	TakenBy         string `json:"takenBy,omitempty"`
}

type overviewMemory struct {
	AppBytes  uint64 `json:"appBytes"`
	CoreBytes uint64 `json:"coreBytes"`
	Known     bool   `json:"known"`
}

type subscriptionSummaryDTO struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Source    string    `json:"source"`
	Host      string    `json:"host,omitempty"`
	UpdatedAt time.Time `json:"updatedAt,omitzero"`
	Rules     string    `json:"rules"`
	LastError string    `json:"lastError,omitempty"`
	HasUsage  bool      `json:"hasUsage,omitzero"`
	Upload    int64     `json:"upload,omitzero"`
	Download  int64     `json:"download,omitzero"`
	Total     int64     `json:"total,omitzero"`
	Expire    time.Time `json:"expire,omitzero"`
}

type overviewOutput struct {
	AppVersion         string                  `json:"appVersion"`
	IsDev              bool                    `json:"isDev,omitzero"`
	Core               overviewCore            `json:"core"`
	Mode               string                  `json:"mode"`
	ProxyHost          string                  `json:"proxyHost"`
	ProxyPort          int                     `json:"proxyPort"`
	ProxyAddress       string                  `json:"proxyAddress"`
	ActiveSubscription *subscriptionSummaryDTO `json:"activeSubscription,omitempty"`
	SystemProxy        overviewSystemProxy     `json:"systemProxy"`
	Tun                overviewTun             `json:"tun"`
	MainRoute          []string                `json:"mainRoute,omitempty"`
	GroupCount         int                     `json:"groupCount"`
	CustomRulesCount   int                     `json:"customRulesCount"`
	GeodataUpdatedAt   time.Time               `json:"geodataUpdatedAt,omitzero"`
	Memory             overviewMemory          `json:"memory"`
}

func (s *Server) buildOverview(ctx context.Context) (overviewOutput, error) {
	port := 0
	if s.deps.Port != nil {
		port = s.deps.Port.Current()
	}
	out := overviewOutput{
		AppVersion:   s.deps.AppVersion,
		IsDev:        s.deps.IsDev,
		ProxyHost:    s.deps.ProxyHost,
		ProxyPort:    port,
		ProxyAddress: net.JoinHostPort(s.deps.ProxyHost, strconv.Itoa(port)),
	}
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		viewErr error
		subsErr error
	)
	if s.deps.Core != nil {
		wg.Go(func() {
			if info, err := s.deps.Core.Info(ctx); err == nil {
				mu.Lock()
				out.Core = overviewCore{Version: info.Version, Origin: string(info.Origin)}
				mu.Unlock()
			}
		})
	}
	if s.deps.Proxies != nil {
		epoch := s.currentEpoch()
		wg.Go(func() {
			view, err := s.deps.Proxies.View(ctx, epoch)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				viewErr = err
				return
			}
			out.Mode = view.Mode
			out.GroupCount = len(view.Groups)
			for _, hop := range view.Route {
				out.MainRoute = append(out.MainRoute, hop.Name)
			}
		})
	}
	if s.deps.Subscriptions != nil {
		wg.Go(func() {
			subs, err := s.deps.Subscriptions.List(ctx)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				subsErr = err
				return
			}
			for _, item := range subs.Items {
				if item.ID == subs.ActiveID {
					dto := toSubscriptionDTO(item)
					out.ActiveSubscription = &dto
					break
				}
			}
		})
	}
	if s.deps.SystemProxy != nil {
		wg.Go(func() {
			if sp, err := s.deps.SystemProxy.Status(ctx); err == nil {
				mu.Lock()
				out.SystemProxy = overviewSystemProxy{Owner: string(sp.Owner), Other: sp.Other}
				mu.Unlock()
			}
		})
	}
	if s.deps.Tun != nil {
		wg.Go(func() {
			if tun, err := s.deps.Tun.Status(ctx); err == nil {
				mu.Lock()
				out.Tun = overviewTun{
					On:              tun.On,
					HelperInstalled: tun.HelperInstalled,
					HelperOutdated:  tun.HelperOutdated,
					Taken:           tun.Taken,
					TakenBy:         tun.TakenBy,
				}
				mu.Unlock()
			}
		})
	}
	if s.deps.Rules != nil {
		wg.Go(func() {
			if rules, err := s.deps.Rules.List(); err == nil {
				mu.Lock()
				out.CustomRulesCount = len(rules)
				mu.Unlock()
			}
		})
	}
	if s.deps.Geodata != nil {
		wg.Go(func() {
			if geo, err := s.deps.Geodata.Status(); err == nil {
				mu.Lock()
				out.GeodataUpdatedAt = geo.UpdatedAt
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if viewErr != nil {
		return overviewOutput{}, viewErr
	}
	if subsErr != nil {
		return overviewOutput{}, subsErr
	}
	if s.deps.Monitor != nil {
		if mem, ok := s.deps.Monitor.LatestMemory(); ok {
			out.Memory = overviewMemory{AppBytes: mem.App, CoreBytes: mem.Core, Known: true}
		}
	}
	return out, nil
}

func (s *Server) toolGetOverview(ctx context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, overviewOutput, error) {
	out, err := s.buildOverview(ctx)
	return nil, out, err
}

type regionCountDTO struct {
	Region string `json:"region"`
	Flag   string `json:"flag,omitempty"`
	Count  int    `json:"count"`
}

type proxyGroupDTO struct {
	Name         string           `json:"name"`
	Label        string           `json:"label"`
	Type         string           `json:"type"`
	Kind         string           `json:"kind"`
	Service      string           `json:"service,omitempty"`
	Selected     string           `json:"selected"`
	Fixed        string           `json:"fixed,omitempty"`
	Selectable   bool             `json:"selectable"`
	ExitNode     string           `json:"exitNode,omitempty"`
	ExitDelayMs  int              `json:"exitDelayMs,omitzero"`
	NodeCount    int              `json:"nodeCount"`
	Regions      []regionCountDTO `json:"regions,omitempty"`
	OtherOptions []string         `json:"otherOptions,omitempty"`
}

type proxyGroupsOutput struct {
	Mode   string          `json:"mode"`
	Groups []proxyGroupDTO `json:"groups"`
}

func (s *Server) buildProxyGroups(ctx context.Context) (proxyGroupsOutput, error) {
	view, err := s.deps.Proxies.View(ctx, s.currentEpoch())
	if err != nil {
		return proxyGroupsOutput{}, err
	}
	groups := make([]proxyGroupDTO, 0, len(view.Groups))
	for _, g := range view.Groups {
		nodeCount := len(g.Others)
		regions := make([]regionCountDTO, 0, len(g.Regions))
		for _, r := range g.Regions {
			nodeCount += len(r.Nodes)
			regions = append(regions, regionCountDTO{Region: r.Name, Flag: r.Flag, Count: len(r.Nodes)})
		}
		others := make([]string, 0, len(g.Others))
		for _, o := range g.Others {
			others = append(others, o.Name)
		}
		exitDelay := 0
		if g.Exit.Delay.Measured {
			exitDelay = g.Exit.Delay.Millis
		}
		groups = append(groups, proxyGroupDTO{
			Name:         g.Name,
			Label:        g.Label,
			Type:         g.Type,
			Kind:         g.Kind,
			Service:      g.Service,
			Selected:     g.Selected,
			Fixed:        g.Fixed,
			Selectable:   g.Selectable,
			ExitNode:     g.Exit.Name,
			ExitDelayMs:  exitDelay,
			NodeCount:    nodeCount,
			Regions:      regions,
			OtherOptions: others,
		})
	}
	return proxyGroupsOutput{Mode: view.Mode, Groups: groups}, nil
}

func (s *Server) toolListProxyGroups(ctx context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, proxyGroupsOutput, error) {
	out, err := s.buildProxyGroups(ctx)
	return nil, out, err
}

type listGroupNodesInput struct {
	Group         string `json:"group" jsonschema:"Policy group name to inspect"`
	Region        string `json:"region,omitempty" jsonschema:"Optional region name filter (case-insensitive substring)"`
	Query         string `json:"query,omitempty" jsonschema:"Optional node name search filter"`
	OnlyReachable bool   `json:"onlyReachable,omitzero" jsonschema:"When true, omit nodes whose last measured delay is 0"`
	SortByDelay   bool   `json:"sortByDelay,omitzero" jsonschema:"When true, sort reachable nodes by lowest latency first"`
	Limit         int    `json:"limit,omitzero" jsonschema:"Maximum nodes to return (default 50, max 200)"`
}

type nodeDTO struct {
	Name       string   `json:"name"`
	Title      string   `json:"title,omitempty"`
	Region     string   `json:"region,omitempty"`
	Flag       string   `json:"flag,omitempty"`
	Tags       []string `json:"tags,omitempty"`
	Multiplier string   `json:"multiplier,omitempty"`
	Protocol   string   `json:"protocol,omitempty"`
	UDP        bool     `json:"udp,omitzero"`
	Via        string   `json:"via,omitempty"`
	Measured   bool     `json:"measured"`
	DelayMs    int      `json:"delayMs,omitzero"`
}

type listGroupNodesOutput struct {
	Group         string    `json:"group"`
	Selected      string    `json:"selected"`
	Fixed         string    `json:"fixed,omitempty"`
	TotalMatching int       `json:"totalMatching"`
	Truncated     bool      `json:"truncated,omitzero"`
	Nodes         []nodeDTO `json:"nodes"`
}

func (s *Server) toolListGroupNodes(ctx context.Context, _ *mcp.CallToolRequest, in listGroupNodesInput) (*mcp.CallToolResult, listGroupNodesOutput, error) {
	view, err := s.deps.Proxies.View(ctx, s.currentEpoch())
	if err != nil {
		return nil, listGroupNodesOutput{}, err
	}
	idx := slices.IndexFunc(view.Groups, func(g model.GroupView) bool { return g.Name == in.Group })
	if idx < 0 {
		return nil, listGroupNodesOutput{}, errors.New("proxy group not found: " + in.Group)
	}
	g := view.Groups[idx]
	regionNeedle := strings.ToLower(strings.TrimSpace(in.Region))
	queryNeedle := strings.ToLower(strings.TrimSpace(in.Query))

	var matched []nodeDTO
	addIfMatch := func(n model.NodeView, regionFallback string, flagFallback string) {
		if n.PlanNote {
			return
		}
		region := cmp.Or(n.Region, regionFallback)
		flag := cmp.Or(n.Flag, flagFallback)
		if regionNeedle != "" && !strings.Contains(strings.ToLower(region), regionNeedle) && !strings.Contains(strings.ToLower(n.Name), regionNeedle) {
			return
		}
		if queryNeedle != "" && !strings.Contains(strings.ToLower(n.Name), queryNeedle) && !strings.Contains(strings.ToLower(n.Title), queryNeedle) {
			return
		}
		if in.OnlyReachable && (!n.Delay.Measured || n.Delay.Millis <= 0) {
			return
		}
		matched = append(matched, nodeDTO{
			Name:       n.Name,
			Title:      n.Title,
			Region:     region,
			Flag:       flag,
			Tags:       n.Tags,
			Multiplier: n.Multiplier,
			Protocol:   n.Protocol,
			UDP:        n.UDP,
			Via:        n.Via,
			Measured:   n.Delay.Measured,
			DelayMs:    n.Delay.Millis,
		})
	}
	for _, r := range g.Regions {
		for _, n := range r.Nodes {
			addIfMatch(n, r.Name, r.Flag)
		}
	}
	if regionNeedle == "" {
		for _, n := range g.Others {
			addIfMatch(n, "", "")
		}
	}
	if in.SortByDelay {
		slices.SortStableFunc(matched, func(a, b nodeDTO) int {
			aOK := a.Measured && a.DelayMs > 0
			bOK := b.Measured && b.DelayMs > 0
			if aOK != bOK {
				if aOK {
					return -1
				}
				return 1
			}
			if aOK {
				return cmp.Compare(a.DelayMs, b.DelayMs)
			}
			return cmp.Compare(a.Name, b.Name)
		})
	}
	limit := clampLimit(in.Limit)
	total := len(matched)
	truncated := total > limit
	if truncated {
		matched = matched[:limit]
	}
	return nil, listGroupNodesOutput{
		Group:         g.Name,
		Selected:      g.Selected,
		Fixed:         g.Fixed,
		TotalMatching: total,
		Truncated:     truncated,
		Nodes:         matched,
	}, nil
}

type testDelayInput struct {
	Node  string `json:"node,omitempty" jsonschema:"Single proxy node name to test"`
	Group string `json:"group,omitempty" jsonschema:"Policy group name to test (omit both node and group to test all auto-selection groups)"`
}

type delaySummaryItem struct {
	Name    string `json:"name"`
	DelayMs int    `json:"delayMs"`
}

type testDelayOutput struct {
	Scope     string             `json:"scope"`
	Target    string             `json:"target,omitempty"`
	Tested    int                `json:"tested"`
	Reachable int                `json:"reachable"`
	Failed    int                `json:"failed"`
	Results   []delaySummaryItem `json:"results,omitempty"`
}

func (s *Server) toolTestDelay(ctx context.Context, _ *mcp.CallToolRequest, in testDelayInput) (*mcp.CallToolResult, testDelayOutput, error) {
	settings, err := s.deps.Settings.Load()
	if err != nil {
		return nil, testDelayOutput{}, err
	}
	timeout := service.DelayTimeout(settings)
	testURL := service.DelayTestURL(settings)

	if node := strings.TrimSpace(in.Node); node != "" {
		delay, err := s.deps.Proxies.TestNode(ctx, node, testURL, timeout)
		if err != nil {
			return nil, testDelayOutput{}, err
		}
		s.notify(model.MCPChangeProxies, "test_delay", "", model.MCPChangeFields{})
		reachable, failed := 0, 1
		if delay > 0 {
			reachable, failed = 1, 0
		}
		return nil, testDelayOutput{
			Scope:     "node",
			Target:    node,
			Tested:    1,
			Reachable: reachable,
			Failed:    failed,
			Results:   []delaySummaryItem{{Name: node, DelayMs: delay}},
		}, nil
	}

	scope := "auto_groups"
	target := strings.TrimSpace(in.Group)
	if target != "" {
		scope = "group"
		if err := s.deps.Proxies.TestDelay(ctx, target, testURL, timeout); err != nil {
			return nil, testDelayOutput{}, err
		}
	} else {
		if err := s.deps.Proxies.TestAutoGroups(ctx, testURL, timeout); err != nil {
			return nil, testDelayOutput{}, err
		}
	}
	s.notify(model.MCPChangeProxies, "test_delay", "", model.MCPChangeFields{})
	view, err := s.deps.Proxies.View(ctx, s.currentEpoch())
	if err != nil {
		return nil, testDelayOutput{}, err
	}
	var items []delaySummaryItem
	reachable, failed := 0, 0
	if target != "" {
		reachable, failed, items = summarizeGroupLeafDelays(view, target)
	} else {
		hasAuto := false
		for _, g := range view.Groups {
			if g.Kind != model.GroupKindAuto {
				continue
			}
			hasAuto = true
			if g.Exit.Delay.Measured && g.Exit.Delay.Millis > 0 {
				reachable++
			} else {
				failed++
			}
			items = append(items, delaySummaryItem{Name: g.Name + " -> " + g.Exit.Name, DelayMs: g.Exit.Delay.Millis})
		}
		if !hasAuto && len(view.Groups) > 0 {
			reachable, failed, items = summarizeGroupLeafDelays(view, view.Groups[0].Name)
		}
	}
	slices.SortFunc(items, func(a, b delaySummaryItem) int {
		return cmp.Compare(a.DelayMs, b.DelayMs)
	})
	if len(items) > 15 {
		items = items[:15]
	}
	return nil, testDelayOutput{
		Scope:     scope,
		Target:    target,
		Tested:    reachable + failed,
		Reachable: reachable,
		Failed:    failed,
		Results:   items,
	}, nil
}

// summarizeGroupLeafDelays walks a group's direct nodes and nested child groups
// in view (deduplicated, cycle-safe) and summarizes measured leaf delays.
func summarizeGroupLeafDelays(view model.ProxyView, start string) (reachable int, failed int, items []delaySummaryItem) {
	byName := make(map[string]model.GroupView, len(view.Groups))
	for _, g := range view.Groups {
		byName[g.Name] = g
	}
	seenGroups := make(map[string]bool)
	seenNodes := make(map[string]bool)
	recordNode := func(n model.NodeView) {
		if n.PlanNote || n.Name == "" || n.Name == model.CustomRuleDirect || n.Name == model.CustomRuleReject {
			return
		}
		if seenNodes[n.Name] || !n.Delay.Measured {
			return
		}
		seenNodes[n.Name] = true
		if n.Delay.Millis > 0 {
			reachable++
			items = append(items, delaySummaryItem{Name: n.Name, DelayMs: n.Delay.Millis})
		} else {
			failed++
		}
	}
	var walk func(name string)
	walk = func(name string) {
		if seenGroups[name] {
			return
		}
		g, ok := byName[name]
		if !ok {
			return
		}
		seenGroups[name] = true
		for _, r := range g.Regions {
			for _, n := range r.Nodes {
				recordNode(n)
			}
		}
		for _, other := range g.Others {
			if _, isGroup := byName[other.Name]; isGroup {
				walk(other.Name)
				continue
			}
			recordNode(other)
		}
	}
	walk(start)
	return reachable, failed, items
}

type unlockResultDTO struct {
	Service   string   `json:"service"`
	State     string   `json:"state"`
	Region    string   `json:"region,omitempty"`
	LatencyMs int64    `json:"latencyMs,omitzero"`
	Route     []string `json:"route,omitempty"`
}

type checkUnlockOutput struct {
	Results []unlockResultDTO `json:"results"`
}

func (s *Server) toolCheckUnlock(ctx context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, checkUnlockOutput, error) {
	var results []unlockResultDTO
	err := s.deps.Unlock.CheckServices(ctx, func(r model.UnlockResult) {
		state := "unknown"
		switch r.State {
		case model.UnlockAvailable:
			state = "available"
		case model.UnlockPartial:
			state = "partial"
		case model.UnlockBlocked:
			state = "blocked"
		}
		results = append(results, unlockResultDTO{
			Service:   string(r.Service),
			State:     state,
			Region:    r.Region,
			LatencyMs: r.Latency.Milliseconds(),
			Route:     r.Route,
		})
	})
	if err != nil {
		return nil, checkUnlockOutput{}, err
	}
	return nil, checkUnlockOutput{Results: results}, nil
}

type diagnoseRouteInput struct {
	Query string `json:"query" jsonschema:"Domain, URL, or IP address to evaluate"`
}

type activeRuleDTO struct {
	Index    int    `json:"index"`
	Type     string `json:"type"`
	Payload  string `json:"payload"`
	Proxy    string `json:"proxy"`
	Size     int    `json:"size,omitzero"`
	Disabled bool   `json:"disabled,omitzero"`
	HitCount uint64 `json:"hitCount,omitzero"`
}

type liveRouteMatch struct {
	Host    string   `json:"host"`
	Process string   `json:"process,omitempty"`
	Rule    string   `json:"rule"`
	Chain   []string `json:"chain,omitempty"`
}

type diagnoseRouteOutput struct {
	Query          string           `json:"query"`
	Matched        bool             `json:"matched"`
	Rule           *activeRuleDTO   `json:"rule,omitempty"`
	Chain          []string         `json:"chain,omitempty"`
	Exit           string           `json:"exit,omitempty"`
	SkippedDynamic int              `json:"skippedDynamic,omitzero"`
	Note           string           `json:"note,omitempty"`
	LiveMatches    []liveRouteMatch `json:"liveMatches,omitempty"`
}

func (s *Server) toolDiagnoseRoute(ctx context.Context, _ *mcp.CallToolRequest, in diagnoseRouteInput) (*mcp.CallToolResult, diagnoseRouteOutput, error) {
	if strings.TrimSpace(in.Query) == "" {
		return nil, diagnoseRouteOutput{}, errors.New("query is required")
	}
	_, idx, err := s.cachedRulesAndIndex(ctx)
	if err != nil {
		return nil, diagnoseRouteOutput{}, err
	}
	view, err := s.deps.Proxies.View(ctx, s.currentEpoch())
	if err != nil {
		return nil, diagnoseRouteOutput{}, err
	}
	diag := idx.Diagnose(in.Query, view.Groups)
	out := diagnoseRouteOutput{
		Query:          diag.Query,
		Matched:        diag.Matched,
		Chain:          diag.Chain,
		Exit:           diag.Exit,
		SkippedDynamic: diag.SkippedDynamic,
	}
	if diag.Matched {
		dto := toActiveRuleDTO(diag.Rule)
		out.Rule = &dto
	}
	if diag.SkippedDynamic > 0 {
		out.Note = "One or more GeoSite/GeoIP/RuleSet/logical rules sit ahead of this match and cannot be evaluated offline."
	}
	if s.deps.Monitor != nil {
		out.LiveMatches = s.findLiveRouteMatches(ctx, diag.Query)
	}
	return nil, out, nil
}

func (s *Server) findLiveRouteMatches(ctx context.Context, query string) []liveRouteMatch {
	needle := strings.ToLower(strings.TrimSpace(query))
	if needle == "" {
		return nil
	}
	conns, err := s.deps.Monitor.Connections(ctx)
	if err != nil {
		return nil
	}
	var matches []liveRouteMatch
	seen := make(map[string]struct{})
	for _, c := range conns.Active {
		host := strings.ToLower(c.Host)
		if host != needle && !strings.Contains(host, needle) && !strings.Contains(needle, host) {
			continue
		}
		key := c.Host + "\x00" + c.Rule + "\x00" + strings.Join(c.Chain, ">")
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		matches = append(matches, liveRouteMatch{
			Host:    c.Host,
			Process: c.Process,
			Rule:    c.Rule,
			Chain:   c.Chain,
		})
		if len(matches) >= 3 {
			break
		}
	}
	return matches
}

type previewCustomRulesInput struct {
	Rules    []customRuleInput `json:"rules" jsonschema:"Proposed custom rules to simulate without saving"`
	InsertAt *int              `json:"insertAt,omitempty" jsonschema:"Optional 0-based insertion index for new rules"`
	Queries  []string          `json:"queries" jsonschema:"Test domains, URLs, or IPs to compare before and after (1-20)"`
}

type previewRuleOutcome struct {
	Matched bool     `json:"matched"`
	Rule    string   `json:"rule,omitempty"`
	Exit    string   `json:"exit,omitempty"`
	Chain   []string `json:"chain,omitempty"`
}

type previewQueryDiff struct {
	Query   string             `json:"query"`
	Before  previewRuleOutcome `json:"before"`
	After   previewRuleOutcome `json:"after"`
	Changed bool               `json:"changed"`
}

type previewCustomRulesOutput struct {
	Added    int                `json:"added"`
	Updated  int                `json:"updated"`
	Queries  []previewQueryDiff `json:"queries"`
	Warnings []string           `json:"warnings,omitempty"`
}

func (s *Server) toolPreviewCustomRules(ctx context.Context, _ *mcp.CallToolRequest, in previewCustomRulesInput) (*mcp.CallToolResult, previewCustomRulesOutput, error) {
	if len(in.Rules) == 0 {
		return nil, previewCustomRulesOutput{}, errors.New("at least one rule is required")
	}
	if len(in.Queries) == 0 {
		return nil, previewCustomRulesOutput{}, errors.New("at least one query is required")
	}
	if len(in.Queries) > 20 {
		return nil, previewCustomRulesOutput{}, errors.New("at most 20 queries are supported per preview")
	}
	incoming := make([]model.CustomRule, 0, len(in.Rules))
	for _, r := range in.Rules {
		incoming = append(incoming, model.CustomRule{
			Type:     r.Type,
			Value:    r.Value,
			Target:   r.Target,
			Disabled: r.Disabled,
		})
	}
	existing, err := s.deps.Rules.List()
	if err != nil {
		return nil, previewCustomRulesOutput{}, err
	}
	simulated, added, updated, err := service.SimulateCustomRulesUpsert(existing, incoming, in.InsertAt)
	if err != nil {
		return nil, previewCustomRulesOutput{}, err
	}
	activeRules, beforeIdx, err := s.cachedRulesAndIndex(ctx)
	if err != nil {
		return nil, previewCustomRulesOutput{}, err
	}
	view, err := s.deps.Proxies.View(ctx, s.currentEpoch())
	if err != nil {
		return nil, previewCustomRulesOutput{}, err
	}
	mainGroup := ""
	for _, g := range view.Groups {
		if g.Kind == model.GroupKindMain {
			mainGroup = g.Name
			break
		}
	}
	if mainGroup == "" && len(view.Groups) > 0 {
		mainGroup = view.Groups[0].Name
	}
	// Insert enabled simulated rules right after leading private GeoSite/GeoIP
	// rules to mirror Hop's runtime rule ordering.
	prefix := 0
	for prefix < len(activeRules) && prefix < 2 {
		t := strings.ToUpper(strings.ReplaceAll(activeRules[prefix].Type, "-", ""))
		p := strings.ToLower(activeRules[prefix].Payload)
		if (t == "GEOSITE" || t == "GEOIP") && p == "private" {
			prefix++
			continue
		}
		break
	}
	afterRules := make([]model.ActiveRule, 0, len(activeRules)+len(simulated))
	afterRules = append(afterRules, activeRules[:prefix]...)
	for _, r := range simulated {
		if r.Disabled {
			continue
		}
		target := r.Target
		if strings.EqualFold(target, model.CustomRuleProxy) && mainGroup != "" {
			target = mainGroup
		}
		afterRules = append(afterRules, model.ActiveRule{
			Index:   len(afterRules),
			Type:    r.Type,
			Payload: r.Value,
			Proxy:   target,
		})
	}
	afterRules = append(afterRules, activeRules[prefix:]...)
	afterIdx := service.NewRuleIndex(afterRules)

	diffs := make([]previewQueryDiff, 0, len(in.Queries))
	for _, rawQ := range in.Queries {
		q := strings.TrimSpace(rawQ)
		if q == "" {
			continue
		}
		bo := toPreviewOutcome(beforeIdx.Diagnose(q, view.Groups))
		ao := toPreviewOutcome(afterIdx.Diagnose(q, view.Groups))
		diffs = append(diffs, previewQueryDiff{
			Query:   q,
			Before:  bo,
			After:   ao,
			Changed: bo.Matched != ao.Matched || bo.Exit != ao.Exit || bo.Rule != ao.Rule,
		})
	}
	return nil, previewCustomRulesOutput{
		Added:    added,
		Updated:  updated,
		Queries:  diffs,
		Warnings: customRuleTargetWarningsFromView(view, incoming),
	}, nil
}

func toPreviewOutcome(diag model.RuleDiagnostic) previewRuleOutcome {
	out := previewRuleOutcome{
		Matched: diag.Matched,
		Exit:    diag.Exit,
		Chain:   diag.Chain,
	}
	if diag.Matched {
		if diag.Rule.Payload != "" {
			out.Rule = fmt.Sprintf("%s,%s,%s", diag.Rule.Type, diag.Rule.Payload, diag.Rule.Proxy)
		} else {
			out.Rule = fmt.Sprintf("%s,%s", diag.Rule.Type, diag.Rule.Proxy)
		}
	}
	return out
}

type listActiveRulesInput struct {
	Query  string `json:"query,omitempty" jsonschema:"Substring filter across type, payload, and proxy"`
	Type   string `json:"type,omitempty" jsonschema:"Exact rule type filter (case-insensitive)"`
	Target string `json:"target,omitempty" jsonschema:"Exact target/proxy filter (case-insensitive)"`
	Offset int    `json:"offset,omitzero" jsonschema:"Starting offset for pagination"`
	Limit  int    `json:"limit,omitzero" jsonschema:"Maximum rules to return (default 50, max 200)"`
}

type listActiveRulesOutput struct {
	TotalMatching int             `json:"totalMatching"`
	Offset        int             `json:"offset"`
	Truncated     bool            `json:"truncated,omitzero"`
	Rules         []activeRuleDTO `json:"rules"`
}

func (s *Server) toolListActiveRules(ctx context.Context, _ *mcp.CallToolRequest, in listActiveRulesInput) (*mcp.CallToolResult, listActiveRulesOutput, error) {
	rules, err := s.deps.RuleInspect.ListRules(ctx)
	if err != nil {
		return nil, listActiveRulesOutput{}, err
	}
	queryNeedle := strings.ToLower(strings.TrimSpace(in.Query))
	typeFilter := strings.ToLower(strings.TrimSpace(in.Type))
	targetFilter := strings.ToLower(strings.TrimSpace(in.Target))
	var matched []activeRuleDTO
	for _, r := range rules {
		if typeFilter != "" && !strings.EqualFold(r.Type, typeFilter) {
			continue
		}
		if targetFilter != "" && !strings.EqualFold(r.Proxy, targetFilter) {
			continue
		}
		if queryNeedle != "" {
			hay := strings.ToLower(r.Type + " " + r.Payload + " " + r.Proxy)
			if !strings.Contains(hay, queryNeedle) {
				continue
			}
		}
		matched = append(matched, toActiveRuleDTO(r))
	}
	total := len(matched)
	offset := max(0, in.Offset)
	if offset > total {
		offset = total
	}
	limit := clampLimit(in.Limit)
	end := min(offset+limit, total)
	return nil, listActiveRulesOutput{
		TotalMatching: total,
		Offset:        offset,
		Truncated:     end < total,
		Rules:         matched[offset:end],
	}, nil
}

type customRuleDTO struct {
	Index    int    `json:"index"`
	Type     string `json:"type"`
	Value    string `json:"value"`
	Target   string `json:"target"`
	Disabled bool   `json:"disabled,omitzero"`
}

type listCustomRulesOutput struct {
	Rules []customRuleDTO `json:"rules"`
}

func (s *Server) toolListCustomRules(_ context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, listCustomRulesOutput, error) {
	rules, err := s.deps.Rules.List()
	if err != nil {
		return nil, listCustomRulesOutput{}, err
	}
	return nil, listCustomRulesOutput{Rules: toCustomRuleDTOs(rules)}, nil
}

type providerDTO struct {
	Kind        string    `json:"kind"`
	Name        string    `json:"name"`
	VehicleType string    `json:"vehicleType"`
	Behavior    string    `json:"behavior,omitempty"`
	Count       int       `json:"count"`
	UpdatedAt   time.Time `json:"updatedAt,omitzero"`
}

type listProvidersOutput struct {
	Providers []providerDTO `json:"providers"`
}

func (s *Server) toolListProviders(ctx context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, listProvidersOutput, error) {
	items, err := s.deps.RuleInspect.ListProviders(ctx)
	if err != nil {
		return nil, listProvidersOutput{}, err
	}
	out := make([]providerDTO, 0, len(items))
	for _, p := range items {
		out = append(out, providerDTO{
			Kind:        p.Kind,
			Name:        p.Name,
			VehicleType: p.VehicleType,
			Behavior:    p.Behavior,
			Count:       p.Count,
			UpdatedAt:   p.UpdatedAt,
		})
	}
	return nil, listProvidersOutput{Providers: out}, nil
}

type listSubscriptionsOutput struct {
	ActiveID string                   `json:"activeId"`
	Items    []subscriptionSummaryDTO `json:"items"`
}

func (s *Server) toolListSubscriptions(ctx context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, listSubscriptionsOutput, error) {
	view, err := s.deps.Subscriptions.List(ctx)
	if err != nil {
		return nil, listSubscriptionsOutput{}, err
	}
	items := make([]subscriptionSummaryDTO, 0, len(view.Items))
	for _, item := range view.Items {
		items = append(items, toSubscriptionDTO(item))
	}
	return nil, listSubscriptionsOutput{ActiveID: view.ActiveID, Items: items}, nil
}

type listConnectionsInput struct {
	Host    string `json:"host,omitempty" jsonschema:"Substring filter on destination host or IP"`
	Process string `json:"process,omitempty" jsonschema:"Substring filter on local process name"`
	Route   string `json:"route,omitempty" jsonschema:"Filter by route: proxy or direct"`
	Rule    string `json:"rule,omitempty" jsonschema:"Substring filter on matched rule"`
	Sort    string `json:"sort,omitempty" jsonschema:"Sort order: newest (default), traffic, or host"`
	Limit   int    `json:"limit,omitzero" jsonschema:"Maximum connections to return (default 50, max 200)"`
}

type connectionDTO struct {
	ID       string    `json:"id"`
	Host     string    `json:"host"`
	Port     string    `json:"port"`
	Network  string    `json:"network"`
	Process  string    `json:"process,omitempty"`
	Rule     string    `json:"rule,omitempty"`
	Chain    []string  `json:"chain,omitempty"`
	Upload   int64     `json:"upload"`
	Download int64     `json:"download"`
	Start    time.Time `json:"start,omitzero"`
}

type listConnectionsOutput struct {
	TotalMatching int             `json:"totalMatching"`
	UploadTotal   int64           `json:"uploadTotal"`
	DownloadTotal int64           `json:"downloadTotal"`
	Truncated     bool            `json:"truncated,omitzero"`
	Connections   []connectionDTO `json:"connections"`
}

func (s *Server) toolListConnections(ctx context.Context, _ *mcp.CallToolRequest, in listConnectionsInput) (*mcp.CallToolResult, listConnectionsOutput, error) {
	conns, err := s.deps.Monitor.Connections(ctx)
	if err != nil {
		return nil, listConnectionsOutput{}, err
	}
	filtered := filterConnections(conns.Active, in.Host, in.Process, in.Route, in.Rule)
	switch strings.ToLower(strings.TrimSpace(in.Sort)) {
	case "traffic":
		slices.SortFunc(filtered, func(a, b model.Connection) int {
			return cmp.Compare(b.Upload+b.Download, a.Upload+a.Download)
		})
	case "host":
		slices.SortFunc(filtered, func(a, b model.Connection) int {
			return cmp.Compare(strings.ToLower(a.Host), strings.ToLower(b.Host))
		})
	default:
		slices.SortFunc(filtered, func(a, b model.Connection) int {
			return b.Start.Compare(a.Start)
		})
	}
	limit := clampLimit(in.Limit)
	total := len(filtered)
	truncated := total > limit
	if truncated {
		filtered = filtered[:limit]
	}
	items := make([]connectionDTO, 0, len(filtered))
	for _, c := range filtered {
		items = append(items, connectionDTO{
			ID:       c.ID,
			Host:     c.Host,
			Port:     c.Port,
			Network:  c.Network,
			Process:  c.Process,
			Rule:     c.Rule,
			Chain:    c.Chain,
			Upload:   c.Upload,
			Download: c.Download,
			Start:    c.Start,
		})
	}
	return nil, listConnectionsOutput{
		TotalMatching: total,
		UploadTotal:   conns.UploadTotal,
		DownloadTotal: conns.DownloadTotal,
		Truncated:     truncated,
		Connections:   items,
	}, nil
}

type trafficSplitDTO struct {
	ProxyUp    int64 `json:"proxyUp"`
	ProxyDown  int64 `json:"proxyDown"`
	DirectUp   int64 `json:"directUp"`
	DirectDown int64 `json:"directDown"`
}

type trafficDayDTO struct {
	Date  string          `json:"date"`
	Split trafficSplitDTO `json:"split"`
}

type trafficSourceDTO struct {
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Split trafficSplitDTO `json:"split"`
}

type trafficEntryDTO struct {
	Name   string          `json:"name"`
	Direct bool            `json:"direct,omitzero"`
	Split  trafficSplitDTO `json:"split"`
}

type trafficStatsOutput struct {
	Today        trafficSplitDTO    `json:"today"`
	Month        trafficSplitDTO    `json:"month"`
	Days         []trafficDayDTO    `json:"days"`
	Sources      []trafficSourceDTO `json:"sources"`
	SessionApps  []trafficEntryDTO  `json:"sessionApps,omitempty"`
	SessionNodes []trafficEntryDTO  `json:"sessionNodes,omitempty"`
}

func (s *Server) toolGetTrafficStats(_ context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, trafficStatsOutput, error) {
	view := s.deps.Traffic.Summary(time.Now())
	days := make([]trafficDayDTO, 0, len(view.Days))
	for _, d := range view.Days {
		days = append(days, trafficDayDTO{Date: d.Date, Split: toTrafficSplitDTO(d.Split)})
	}
	sources := make([]trafficSourceDTO, 0, len(view.Sources))
	for _, src := range view.Sources {
		sources = append(sources, trafficSourceDTO{ID: src.ID, Name: src.Name, Split: toTrafficSplitDTO(src.Split)})
	}
	apps := make([]trafficEntryDTO, 0, len(view.SessionApps))
	for _, a := range view.SessionApps {
		apps = append(apps, trafficEntryDTO{Name: a.Name, Direct: a.Direct, Split: toTrafficSplitDTO(a.Split)})
	}
	nodes := make([]trafficEntryDTO, 0, len(view.SessionNodes))
	for _, n := range view.SessionNodes {
		nodes = append(nodes, trafficEntryDTO{Name: n.Name, Direct: n.Direct, Split: toTrafficSplitDTO(n.Split)})
	}
	return nil, trafficStatsOutput{
		Today:        toTrafficSplitDTO(view.Today),
		Month:        toTrafficSplitDTO(view.Month),
		Days:         days,
		Sources:      sources,
		SessionApps:  apps,
		SessionNodes: nodes,
	}, nil
}

type getRecentLogsInput struct {
	Level string `json:"level,omitempty" jsonschema:"Minimum log level: debug, info (default), warning, or error"`
	Query string `json:"query,omitempty" jsonschema:"Optional case-insensitive substring filter"`
	Limit int    `json:"limit,omitzero" jsonschema:"Maximum entries to return (default 50, max 200)"`
}

type logEntryDTO struct {
	Time    time.Time `json:"time"`
	Level   string    `json:"level"`
	Message string    `json:"message"`
}

type getRecentLogsOutput struct {
	Entries []logEntryDTO `json:"entries"`
}

func (s *Server) toolGetRecentLogs(_ context.Context, _ *mcp.CallToolRequest, in getRecentLogsInput) (*mcp.CallToolResult, getRecentLogsOutput, error) {
	entries := s.deps.Monitor.RecentLogs(in.Level, in.Query, clampLimit(in.Limit))
	out := make([]logEntryDTO, 0, len(entries))
	for _, e := range entries {
		out = append(out, logEntryDTO{Time: e.Time, Level: e.Level, Message: e.Message})
	}
	return nil, getRecentLogsOutput{Entries: out}, nil
}

type safeSettingsDTO struct {
	Appearance              string `json:"appearance"`
	Theme                   string `json:"theme"`
	Language                string `json:"language"`
	DelayTimeoutSeconds     int    `json:"delayTimeoutSeconds"`
	DelayTestURL            string `json:"delayTestUrl"`
	SubscriptionUpdateHours int    `json:"subscriptionUpdateHours"`
	MenuBarSpeed            bool   `json:"menuBarSpeed"`
	WindowClarity           int    `json:"windowClarity"`
}

type redactedLANStatusDTO struct {
	Enabled           bool                        `json:"enabled"`
	RequireAccount    bool                        `json:"requireAccount"`
	Addresses         []string                    `json:"addresses,omitempty"`
	FirewallConflicts []model.LANFirewallConflict `json:"firewallConflicts,omitempty"`
}

type configOutput struct {
	ProxyPort            int                  `json:"proxyPort"`
	SkippedPort          int                  `json:"skippedPort,omitzero"`
	TerminalProxyCommand string               `json:"terminalProxyCommand"`
	FakeIPExceptions     []string             `json:"fakeIpExceptions"`
	ProxyBypass          []string             `json:"proxyBypass"`
	DefaultProxyBypass   []string             `json:"defaultProxyBypass"`
	LAN                  redactedLANStatusDTO `json:"lan"`
	Settings             safeSettingsDTO      `json:"settings"`
}

func (s *Server) buildConfig(ctx context.Context) (configOutput, error) {
	settings, err := s.deps.Settings.Load()
	if err != nil {
		return configOutput{}, err
	}
	port := 0
	skipped := 0
	if s.deps.Port != nil {
		port = s.deps.Port.Current()
		skipped = s.deps.Port.Skipped()
	}
	addr := net.JoinHostPort(s.deps.ProxyHost, strconv.Itoa(port))
	var lanDTO redactedLANStatusDTO
	if s.deps.LAN != nil {
		if st, err := s.deps.LAN.Status(ctx); err == nil {
			lanDTO = redactedLANStatusDTO{
				Enabled:           st.Enabled,
				RequireAccount:    st.Account != (model.LANCredential{}),
				Addresses:         st.Addresses,
				FirewallConflicts: st.FirewallConflicts,
			}
		}
	}
	var fakeIP []string
	if s.deps.FakeIP != nil {
		fakeIP = s.deps.FakeIP.List()
	}
	var bypass []string
	if s.deps.SystemProxy != nil {
		bypass = s.deps.SystemProxy.BypassList()
	}
	return configOutput{
		ProxyPort:            port,
		SkippedPort:          skipped,
		TerminalProxyCommand: service.TerminalProxyCommand(s.deps.GOOS, addr),
		FakeIPExceptions:     fakeIP,
		ProxyBypass:          bypass,
		DefaultProxyBypass:   service.DefaultProxyBypass,
		LAN:                  lanDTO,
		Settings: safeSettingsDTO{
			Appearance:              string(settings.Appearance),
			Theme:                   string(settings.Theme),
			Language:                string(settings.Language),
			DelayTimeoutSeconds:     settings.DelayTimeoutSeconds,
			DelayTestURL:            service.DelayTestURL(settings),
			SubscriptionUpdateHours: settings.SubscriptionUpdateHours,
			MenuBarSpeed:            settings.MenuBarSpeed,
			WindowClarity:           settings.WindowClarity,
		},
	}, nil
}

func (s *Server) toolGetConfig(ctx context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, configOutput, error) {
	out, err := s.buildConfig(ctx)
	return nil, out, err
}

// --- Mapping helpers ---

func toSubscriptionDTO(s model.SubscriptionSummary) subscriptionSummaryDTO {
	return subscriptionSummaryDTO{
		ID:        s.ID,
		Name:      s.Name,
		Source:    string(s.Source),
		Host:      s.Host,
		UpdatedAt: s.UpdatedAt,
		Rules:     string(s.Rules),
		LastError: s.LastError,
		HasUsage:  s.HasUsage,
		Upload:    s.Usage.Upload,
		Download:  s.Usage.Download,
		Total:     s.Usage.Total,
		Expire:    s.Usage.Expire,
	}
}

func toActiveRuleDTO(r model.ActiveRule) activeRuleDTO {
	return activeRuleDTO{
		Index:    r.Index,
		Type:     r.Type,
		Payload:  r.Payload,
		Proxy:    r.Proxy,
		Size:     r.Size,
		Disabled: r.Disabled,
		HitCount: r.HitCount,
	}
}

func toCustomRuleDTOs(rules []model.CustomRule) []customRuleDTO {
	out := make([]customRuleDTO, 0, len(rules))
	for i, r := range rules {
		out = append(out, customRuleDTO{
			Index:    i,
			Type:     r.Type,
			Value:    r.Value,
			Target:   r.Target,
			Disabled: r.Disabled,
		})
	}
	return out
}

func toTrafficSplitDTO(s model.TrafficSplit) trafficSplitDTO {
	return trafficSplitDTO{
		ProxyUp:    s.ProxyUp,
		ProxyDown:  s.ProxyDown,
		DirectUp:   s.DirectUp,
		DirectDown: s.DirectDown,
	}
}

func filterConnections(conns []model.Connection, host string, process string, route string, rule string) []model.Connection {
	hostNeedle := strings.ToLower(strings.TrimSpace(host))
	procNeedle := strings.ToLower(strings.TrimSpace(process))
	ruleNeedle := strings.ToLower(strings.TrimSpace(rule))
	routeFilter := strings.ToLower(strings.TrimSpace(route))
	var out []model.Connection
	for _, c := range conns {
		if hostNeedle != "" && !strings.Contains(strings.ToLower(c.Host), hostNeedle) {
			continue
		}
		if procNeedle != "" && !strings.Contains(strings.ToLower(c.Process), procNeedle) {
			continue
		}
		if ruleNeedle != "" && !strings.Contains(strings.ToLower(c.Rule), ruleNeedle) {
			continue
		}
		if routeFilter == "direct" && !isDirectConnection(c) {
			continue
		}
		if routeFilter == "proxy" && isDirectConnection(c) {
			continue
		}
		out = append(out, c)
	}
	return out
}

func isDirectConnection(c model.Connection) bool {
	return len(c.Chain) > 0 && strings.EqualFold(c.Chain[0], model.CustomRuleDirect)
}
