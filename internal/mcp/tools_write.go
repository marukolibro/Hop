package mcp

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"hop/internal/model"
	"hop/internal/service"
)

var writeToolNames = []string{
	"select_proxy",
	"reset_proxy_group",
	"pick_fastest_node",
	"set_mode",
	"upsert_custom_rules",
	"delete_custom_rules",
	"set_custom_rule_enabled",
	"reorder_custom_rules",
	"update_fakeip_exceptions",
	"update_proxy_bypass",
	"set_proxy_port",
	"use_subscription",
	"update_subscription_meta",
	"refresh_subscriptions",
	"update_providers",
	"close_connections",
	"flush_dns_cache",
	"update_settings",
}

func writeAnnotations(title string, idempotent bool, destructive bool) *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{
		Title:           title,
		ReadOnlyHint:    false,
		IdempotentHint:  idempotent,
		DestructiveHint: new(destructive),
		OpenWorldHint:   new(false),
	}
}

func (s *Server) registerWriteTools() {
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "select_proxy",
		Title:       "Select Proxy Node",
		Description: "Switch a Selector/URLTest/Fallback policy group to the specified node or child group and close leftover connections.",
		Annotations: writeAnnotations("Select Proxy Node", true, false),
	}, s.toolSelectProxy)

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "reset_proxy_group",
		Title:       "Reset Proxy Group",
		Description: "Clear a manual pin on a URLTest or Fallback group so it resumes automatic selection.",
		Annotations: writeAnnotations("Reset Proxy Group", true, false),
	}, s.toolResetProxyGroup)

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "pick_fastest_node",
		Title:       "Pick Fastest Node",
		Description: "Filter candidate nodes by region/query/exclude, optionally retest delays, return top 5 fastest nodes, and optionally switch the policy group in a single call.",
		Annotations: &mcp.ToolAnnotations{
			Title:           "Pick Fastest Node",
			ReadOnlyHint:    false,
			IdempotentHint:  false,
			DestructiveHint: new(false),
			OpenWorldHint:   new(true),
		},
	}, s.toolPickFastestNode)

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "set_mode",
		Title:       "Set Outbound Mode",
		Description: "Switch Hop's outbound mode to rule, global, or direct and persist it.",
		Annotations: writeAnnotations("Set Outbound Mode", true, false),
	}, s.toolSetMode)

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "upsert_custom_rules",
		Title:       "Upsert Custom Rules",
		Description: "Batch add or update custom rules matched by (type, value). Types: DOMAIN-SUFFIX, DOMAIN, DOMAIN-KEYWORD, IP-CIDR, PROCESS-NAME. Targets: DIRECT, PROXY, REJECT, or any group name.",
		Annotations: writeAnnotations("Upsert Custom Rules", true, false),
	}, s.toolUpsertCustomRules)

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "delete_custom_rules",
		Title:       "Delete Custom Rules",
		Description: "Delete custom rules by (type, value) targets and/or 0-based indexes, then reload.",
		Annotations: writeAnnotations("Delete Custom Rules", true, true),
	}, s.toolDeleteCustomRules)

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "set_custom_rule_enabled",
		Title:       "Enable or Disable Custom Rule",
		Description: "Enable or disable a single custom rule selected by 0-based index or by (type, value).",
		Annotations: writeAnnotations("Enable or Disable Custom Rule", true, false),
	}, s.toolSetCustomRuleEnabled)

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "reorder_custom_rules",
		Title:       "Reorder Custom Rules",
		Description: "Move a custom rule from fromIndex to toIndex (both 0-based) to change priority order.",
		Annotations: writeAnnotations("Reorder Custom Rules", true, false),
	}, s.toolReorderCustomRules)

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "update_fakeip_exceptions",
		Title:       "Update Fake-IP Exceptions",
		Description: "Add, remove, or replace domain exceptions excluded from Fake-IP under TUN (supports example.com, *.example.com, +.example.com).",
		Annotations: writeAnnotations("Update Fake-IP Exceptions", true, false),
	}, s.toolUpdateFakeIPExceptions)

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "update_proxy_bypass",
		Title:       "Update Proxy Bypass List",
		Description: "Add, remove, or replace extra system proxy bypass entries. Applies immediately if Hop currently holds the system proxy.",
		Annotations: writeAnnotations("Update Proxy Bypass List", true, false),
	}, s.toolUpdateProxyBypass)

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "set_proxy_port",
		Title:       "Set Proxy Port",
		Description: "Change Hop's local mixed HTTP/SOCKS proxy port (1024-65535, avoiding reserved ports). System proxy follows automatically when owned by Hop.",
		Annotations: writeAnnotations("Set Proxy Port", true, false),
	}, s.toolSetProxyPort)

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "use_subscription",
		Title:       "Switch Subscription",
		Description: "Switch the active stored subscription offline by ID.",
		Annotations: writeAnnotations("Switch Subscription", true, false),
	}, s.toolUseSubscription)

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "update_subscription_meta",
		Title:       "Update Subscription Metadata",
		Description: "Rename a subscription and/or switch its rule source between provider and hop without exposing credentials.",
		Annotations: writeAnnotations("Update Subscription Metadata", true, false),
	}, s.toolUpdateSubscriptionMeta)

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "refresh_subscriptions",
		Title:       "Refresh Subscriptions",
		Description: "Refresh one remote subscription by ID, or all remote subscriptions when id is omitted.",
		Annotations: &mcp.ToolAnnotations{
			Title:           "Refresh Subscriptions",
			ReadOnlyHint:    false,
			IdempotentHint:  true,
			DestructiveHint: new(false),
			OpenWorldHint:   new(true),
		},
	}, s.toolRefreshSubscriptions)

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "update_providers",
		Title:       "Update Providers",
		Description: "Refresh one named proxy/rule provider, or all loaded providers when name is omitted.",
		Annotations: &mcp.ToolAnnotations{
			Title:           "Update Providers",
			ReadOnlyHint:    false,
			IdempotentHint:  true,
			DestructiveHint: new(false),
			OpenWorldHint:   new(true),
		},
	}, s.toolUpdateProviders)

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "close_connections",
		Title:       "Close Connections",
		Description: "Close active connections by explicit IDs, filter (host/process/route), or all=true.",
		Annotations: writeAnnotations("Close Connections", true, true),
	}, s.toolCloseConnections)

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "flush_dns_cache",
		Title:       "Flush DNS Cache",
		Description: "Clear the running core's in-memory DNS cache.",
		Annotations: writeAnnotations("Flush DNS Cache", true, false),
	}, s.toolFlushDNSCache)

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "update_settings",
		Title:       "Update Hop Preferences",
		Description: "Update safe user preferences: appearance, theme, language, delayTimeoutSeconds, delayTestUrl, subscriptionUpdateHours, menuBarSpeed, and windowClarity.",
		Annotations: writeAnnotations("Update Hop Preferences", true, false),
	}, s.toolUpdateSettings)
}

type simpleStatusOutput struct {
	OK      bool   `json:"ok"`
	Message string `json:"message"`
}

type selectProxyInput struct {
	Group string `json:"group" jsonschema:"Policy group name"`
	Proxy string `json:"proxy" jsonschema:"Target node or nested group name"`
}

func (s *Server) toolSelectProxy(ctx context.Context, _ *mcp.CallToolRequest, in selectProxyInput) (*mcp.CallToolResult, simpleStatusOutput, error) {
	if err := s.requireConfigure(); err != nil {
		return nil, simpleStatusOutput{}, err
	}
	start := time.Now()
	prevSelected, prevFixed, prevType := s.snapshotGroupSelection(ctx, in.Group)
	if err := s.deps.Proxies.Select(ctx, in.Group, in.Proxy); err != nil {
		return nil, simpleStatusOutput{}, err
	}
	var undoFn func(context.Context) error
	if prevSelected != "" && prevSelected != in.Proxy {
		groupName := in.Group
		isAuto := prevType == model.GroupURLTest || prevType == model.GroupFallback
		if isAuto && prevFixed == "" {
			undoFn = func(uctx context.Context) error {
				return s.deps.Proxies.Reset(uctx, groupName)
			}
		} else {
			undoFn = func(uctx context.Context) error {
				return s.deps.Proxies.Select(uctx, groupName, prevSelected)
			}
		}
	}
	msg := fmt.Sprintf("Switched %s to %s", in.Group, in.Proxy)
	s.recordAudit(model.MCPChangeProxies, "select_proxy", model.MCPChangeSelectProxy, model.MCPChangeFields{Group: in.Group, Proxy: in.Proxy}, time.Since(start), undoFn)
	return nil, simpleStatusOutput{OK: true, Message: msg}, nil
}

func (s *Server) snapshotGroupSelection(ctx context.Context, group string) (selected string, fixed string, typ string) {
	if s.deps.Proxies == nil {
		return "", "", ""
	}
	view, err := s.deps.Proxies.View(ctx, s.currentEpoch())
	if err != nil {
		return "", "", ""
	}
	for _, g := range view.Groups {
		if g.Name == group {
			return g.Selected, g.Fixed, g.Type
		}
	}
	return "", "", ""
}

type resetProxyGroupInput struct {
	Group string `json:"group" jsonschema:"URLTest or Fallback group name"`
}

func (s *Server) toolResetProxyGroup(ctx context.Context, _ *mcp.CallToolRequest, in resetProxyGroupInput) (*mcp.CallToolResult, simpleStatusOutput, error) {
	if err := s.requireConfigure(); err != nil {
		return nil, simpleStatusOutput{}, err
	}
	start := time.Now()
	prevSelected, prevFixed, _ := s.snapshotGroupSelection(ctx, in.Group)
	if err := s.deps.Proxies.Reset(ctx, in.Group); err != nil {
		return nil, simpleStatusOutput{}, err
	}
	var undoFn func(context.Context) error
	if prevFixed != "" || prevSelected != "" {
		groupName := in.Group
		target := cmp.Or(prevFixed, prevSelected)
		undoFn = func(uctx context.Context) error {
			return s.deps.Proxies.Select(uctx, groupName, target)
		}
	}
	msg := fmt.Sprintf("Reset %s to automatic selection", in.Group)
	s.recordAudit(model.MCPChangeProxies, "reset_proxy_group", model.MCPChangeResetProxyGroup, model.MCPChangeFields{Group: in.Group}, time.Since(start), undoFn)
	return nil, simpleStatusOutput{OK: true, Message: msg}, nil
}

type pickFastestNodeInput struct {
	Group   string `json:"group,omitempty" jsonschema:"Policy group name (defaults to main selectable group)"`
	Region  string `json:"region,omitempty" jsonschema:"Optional region name or flag filter"`
	Query   string `json:"query,omitempty" jsonschema:"Optional substring filter on node name"`
	Exclude string `json:"exclude,omitempty" jsonschema:"Optional comma-separated keywords/regions to exclude"`
	Retest  bool   `json:"retest,omitzero" jsonschema:"When true, measure delays before ranking"`
	Apply   bool   `json:"apply,omitzero" jsonschema:"When true, switch the group to the fastest matching node"`
}

type pickFastestNodeOutput struct {
	Group      string             `json:"group"`
	Applied    bool               `json:"applied"`
	Selected   string             `json:"selected,omitempty"`
	Previous   string             `json:"previous,omitempty"`
	Candidates []delaySummaryItem `json:"candidates,omitempty"`
}

func (s *Server) toolPickFastestNode(ctx context.Context, _ *mcp.CallToolRequest, in pickFastestNodeInput) (*mcp.CallToolResult, pickFastestNodeOutput, error) {
	if err := s.requireConfigure(); err != nil {
		return nil, pickFastestNodeOutput{}, err
	}
	start := time.Now()
	view, err := s.deps.Proxies.View(ctx, s.currentEpoch())
	if err != nil {
		return nil, pickFastestNodeOutput{}, err
	}
	groupName := strings.TrimSpace(in.Group)
	groupIdx := -1
	if groupName != "" {
		groupIdx = slices.IndexFunc(view.Groups, func(g model.GroupView) bool { return g.Name == groupName })
		if groupIdx < 0 {
			return nil, pickFastestNodeOutput{}, fmt.Errorf("proxy group not found: %s", groupName)
		}
	} else {
		groupIdx = slices.IndexFunc(view.Groups, func(g model.GroupView) bool { return g.Kind == model.GroupKindMain && g.Selectable })
		if groupIdx < 0 {
			groupIdx = slices.IndexFunc(view.Groups, func(g model.GroupView) bool { return g.Selectable })
		}
		if groupIdx < 0 {
			return nil, pickFastestNodeOutput{}, errors.New("no selectable proxy group found")
		}
		groupName = view.Groups[groupIdx].Name
	}
	if in.Retest {
		settings, err := s.deps.Settings.Load()
		if err != nil {
			return nil, pickFastestNodeOutput{}, err
		}
		if err := s.deps.Proxies.TestDelay(ctx, groupName, service.DelayTestURL(settings), service.DelayTimeout(settings)); err != nil {
			return nil, pickFastestNodeOutput{}, err
		}
		view, err = s.deps.Proxies.View(ctx, s.currentEpoch())
		if err != nil {
			return nil, pickFastestNodeOutput{}, err
		}
		groupIdx = slices.IndexFunc(view.Groups, func(g model.GroupView) bool { return g.Name == groupName })
		if groupIdx < 0 {
			return nil, pickFastestNodeOutput{}, fmt.Errorf("proxy group not found after retest: %s", groupName)
		}
	}
	g := view.Groups[groupIdx]
	regionNeedle := strings.ToLower(strings.TrimSpace(in.Region))
	queryNeedle := strings.ToLower(strings.TrimSpace(in.Query))
	var excludes []string
	for _, part := range strings.Split(in.Exclude, ",") {
		if kw := strings.ToLower(strings.TrimSpace(part)); kw != "" {
			excludes = append(excludes, kw)
		}
	}
	var candidates []delaySummaryItem
	seen := make(map[string]struct{})
	for _, reg := range g.Regions {
		for _, n := range reg.Nodes {
			if n.PlanNote || !n.Delay.Measured || n.Delay.Millis <= 0 {
				continue
			}
			if _, dup := seen[n.Name]; dup {
				continue
			}
			region := cmp.Or(n.Region, reg.Name)
			lowerName := strings.ToLower(n.Name)
			lowerRegion := strings.ToLower(region)
			if regionNeedle != "" && !strings.Contains(lowerRegion, regionNeedle) && !strings.Contains(lowerName, regionNeedle) && n.Flag != in.Region {
				continue
			}
			if queryNeedle != "" && !strings.Contains(lowerName, queryNeedle) && !strings.Contains(strings.ToLower(n.Title), queryNeedle) {
				continue
			}
			excluded := false
			for _, ex := range excludes {
				if strings.Contains(lowerName, ex) || strings.Contains(lowerRegion, ex) {
					excluded = true
					break
				}
			}
			if excluded {
				continue
			}
			seen[n.Name] = struct{}{}
			candidates = append(candidates, delaySummaryItem{Name: n.Name, DelayMs: n.Delay.Millis})
		}
	}
	slices.SortFunc(candidates, func(a, b delaySummaryItem) int {
		if c := cmp.Compare(a.DelayMs, b.DelayMs); c != 0 {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	})
	if len(candidates) > 5 {
		candidates = candidates[:5]
	}
	out := pickFastestNodeOutput{
		Group:      groupName,
		Previous:   g.Selected,
		Candidates: candidates,
	}
	if len(candidates) == 0 {
		if in.Retest {
			s.notify(model.MCPChangeProxies, "pick_fastest_node", "", model.MCPChangeFields{})
		}
		return nil, out, nil
	}
	if !in.Apply {
		if in.Retest {
			s.notify(model.MCPChangeProxies, "pick_fastest_node", "", model.MCPChangeFields{})
		}
		return nil, out, nil
	}
	if !g.Selectable {
		return nil, out, fmt.Errorf("group %q is not selectable", groupName)
	}
	best := candidates[0].Name
	if err := s.deps.Proxies.Select(ctx, groupName, best); err != nil {
		return nil, out, err
	}
	out.Applied = true
	out.Selected = best
	var undoFn func(context.Context) error
	if g.Selected != "" && g.Selected != best {
		prevSel := g.Selected
		isAuto := g.Type == model.GroupURLTest || g.Type == model.GroupFallback
		if isAuto && g.Fixed == "" {
			undoFn = func(uctx context.Context) error {
				return s.deps.Proxies.Reset(uctx, groupName)
			}
		} else {
			undoFn = func(uctx context.Context) error {
				return s.deps.Proxies.Select(uctx, groupName, prevSel)
			}
		}
	}
	s.recordAudit(model.MCPChangeProxies, "pick_fastest_node", model.MCPChangePickFastestNode, model.MCPChangeFields{Group: groupName, Proxy: best}, time.Since(start), undoFn)
	return nil, out, nil
}

type setModeInput struct {
	Mode string `json:"mode" jsonschema:"Outbound mode: rule, global, or direct"`
}

func (s *Server) toolSetMode(ctx context.Context, _ *mcp.CallToolRequest, in setModeInput) (*mcp.CallToolResult, simpleStatusOutput, error) {
	if err := s.requireConfigure(); err != nil {
		return nil, simpleStatusOutput{}, err
	}
	start := time.Now()
	prevMode, _ := s.deps.Modes.Current(ctx)
	mode := strings.ToLower(strings.TrimSpace(in.Mode))
	if err := s.deps.Modes.Set(ctx, mode); err != nil {
		return nil, simpleStatusOutput{}, err
	}
	s.InvalidateCache()
	var undoFn func(context.Context) error
	if prevMode != "" && prevMode != mode {
		undoFn = func(uctx context.Context) error {
			return s.deps.Modes.Set(uctx, prevMode)
		}
	}
	msg := "Set outbound mode to " + mode
	s.recordAudit(model.MCPChangeMode, "set_mode", model.MCPChangeSetMode, model.MCPChangeFields{Mode: mode}, time.Since(start), undoFn)
	return nil, simpleStatusOutput{OK: true, Message: msg}, nil
}

type customRuleInput struct {
	Type     string `json:"type" jsonschema:"Rule type: DOMAIN-SUFFIX, DOMAIN, DOMAIN-KEYWORD, IP-CIDR, or PROCESS-NAME"`
	Value    string `json:"value" jsonschema:"Match value"`
	Target   string `json:"target" jsonschema:"Target: DIRECT, PROXY, REJECT, or policy group name"`
	Disabled bool   `json:"disabled,omitzero" jsonschema:"When true, store rule disabled"`
}

type upsertCustomRulesInput struct {
	Rules    []customRuleInput `json:"rules" jsonschema:"Rules to add or update in place"`
	InsertAt *int              `json:"insertAt,omitempty" jsonschema:"Optional 0-based index for newly added rules (defaults to append)"`
}

type upsertCustomRulesOutput struct {
	Added    int             `json:"added"`
	Updated  int             `json:"updated"`
	Rules    []customRuleDTO `json:"rules"`
	Warnings []string        `json:"warnings,omitempty"`
}

func (s *Server) toolUpsertCustomRules(ctx context.Context, _ *mcp.CallToolRequest, in upsertCustomRulesInput) (*mcp.CallToolResult, upsertCustomRulesOutput, error) {
	if err := s.requireConfigure(); err != nil {
		return nil, upsertCustomRulesOutput{}, err
	}
	start := time.Now()
	prevRules, _ := s.deps.Rules.List()
	incoming := make([]model.CustomRule, 0, len(in.Rules))
	for _, r := range in.Rules {
		incoming = append(incoming, model.CustomRule{
			Type:     r.Type,
			Value:    r.Value,
			Target:   r.Target,
			Disabled: r.Disabled,
		})
	}
	rules, added, updated, err := s.deps.Rules.Upsert(ctx, incoming, in.InsertAt)
	if err != nil {
		return nil, upsertCustomRulesOutput{}, err
	}
	if added > 0 || updated > 0 {
		s.InvalidateCache()
		snapshot := slices.Clone(prevRules)
		undoFn := func(uctx context.Context) error {
			return s.deps.Rules.Save(uctx, snapshot)
		}
		s.recordAudit(model.MCPChangeCustomRules, "upsert_custom_rules", model.MCPChangeUpsertCustomRules, model.MCPChangeFields{Added: added, Updated: updated}, time.Since(start), undoFn)
	}
	warnings := s.customRuleTargetWarnings(ctx, incoming)
	return nil, upsertCustomRulesOutput{
		Added:    added,
		Updated:  updated,
		Rules:    toCustomRuleDTOs(rules),
		Warnings: warnings,
	}, nil
}

func (s *Server) customRuleTargetWarnings(ctx context.Context, incoming []model.CustomRule) []string {
	if s.deps.Proxies == nil {
		return nil
	}
	view, err := s.deps.Proxies.View(ctx, s.currentEpoch())
	if err != nil || len(view.Groups) == 0 {
		return nil
	}
	return customRuleTargetWarningsFromView(view, incoming)
}

func customRuleTargetWarningsFromView(view model.ProxyView, incoming []model.CustomRule) []string {
	if len(view.Groups) == 0 {
		return nil
	}
	activeGroups := make(map[string]struct{}, len(view.Groups))
	for _, g := range view.Groups {
		activeGroups[g.Name] = struct{}{}
	}
	seen := make(map[string]struct{})
	var warnings []string
	for _, r := range incoming {
		target := strings.TrimSpace(r.Target)
		if target == "" ||
			strings.EqualFold(target, model.CustomRuleDirect) ||
			strings.EqualFold(target, model.CustomRuleProxy) ||
			strings.EqualFold(target, model.CustomRuleReject) {
			continue
		}
		if _, ok := activeGroups[target]; ok {
			continue
		}
		if _, dup := seen[target]; dup {
			continue
		}
		seen[target] = struct{}{}
		warnings = append(warnings, fmt.Sprintf("target group %q is not in the active subscription; traffic will fall back to the main proxy group", target))
	}
	return warnings
}

type deleteRuleTargetInput struct {
	Type  string `json:"type" jsonschema:"Rule type"`
	Value string `json:"value" jsonschema:"Rule match value"`
}

type deleteCustomRulesInput struct {
	Targets []deleteRuleTargetInput `json:"targets,omitempty" jsonschema:"Rules matched by (type, value) to delete"`
	Indexes []int                   `json:"indexes,omitempty" jsonschema:"0-based rule indexes to delete"`
}

type deleteCustomRulesOutput struct {
	Deleted int             `json:"deleted"`
	Rules   []customRuleDTO `json:"rules"`
}

func (s *Server) toolDeleteCustomRules(ctx context.Context, _ *mcp.CallToolRequest, in deleteCustomRulesInput) (*mcp.CallToolResult, deleteCustomRulesOutput, error) {
	if err := s.requireConfigure(); err != nil {
		return nil, deleteCustomRulesOutput{}, err
	}
	start := time.Now()
	prevRules, _ := s.deps.Rules.List()
	targets := make([]model.CustomRule, 0, len(in.Targets))
	for _, t := range in.Targets {
		targets = append(targets, model.CustomRule{Type: t.Type, Value: t.Value})
	}
	rules, deleted, err := s.deps.Rules.Delete(ctx, targets, in.Indexes)
	if err != nil {
		return nil, deleteCustomRulesOutput{}, err
	}
	if deleted > 0 {
		s.InvalidateCache()
		snapshot := slices.Clone(prevRules)
		undoFn := func(uctx context.Context) error {
			return s.deps.Rules.Save(uctx, snapshot)
		}
		s.recordAudit(model.MCPChangeCustomRules, "delete_custom_rules", model.MCPChangeDeleteCustomRules, model.MCPChangeFields{Count: deleted}, time.Since(start), undoFn)
	}
	return nil, deleteCustomRulesOutput{Deleted: deleted, Rules: toCustomRuleDTOs(rules)}, nil
}

type setCustomRuleEnabledInput struct {
	Type    string `json:"type,omitempty" jsonschema:"Rule type (when selecting by type+value)"`
	Value   string `json:"value,omitempty" jsonschema:"Rule value (when selecting by type+value)"`
	Index   *int   `json:"index,omitempty" jsonschema:"0-based rule index (alternative to type+value)"`
	Enabled bool   `json:"enabled" jsonschema:"True to enable, false to disable"`
}

func (s *Server) toolSetCustomRuleEnabled(ctx context.Context, _ *mcp.CallToolRequest, in setCustomRuleEnabledInput) (*mcp.CallToolResult, listCustomRulesOutput, error) {
	if err := s.requireConfigure(); err != nil {
		return nil, listCustomRulesOutput{}, err
	}
	start := time.Now()
	prevRules, _ := s.deps.Rules.List()
	rules, err := s.deps.Rules.SetEnabled(ctx, in.Type, in.Value, in.Index, in.Enabled)
	if err != nil {
		return nil, listCustomRulesOutput{}, err
	}
	s.InvalidateCache()
	snapshot := slices.Clone(prevRules)
	undoFn := func(uctx context.Context) error {
		return s.deps.Rules.Save(uctx, snapshot)
	}
	s.recordAudit(model.MCPChangeCustomRules, "set_custom_rule_enabled", model.MCPChangeSetCustomRuleEnabled, model.MCPChangeFields{}, time.Since(start), undoFn)
	return nil, listCustomRulesOutput{Rules: toCustomRuleDTOs(rules)}, nil
}

type reorderCustomRulesInput struct {
	FromIndex int `json:"fromIndex" jsonschema:"Current 0-based index"`
	ToIndex   int `json:"toIndex" jsonschema:"Destination 0-based index"`
}

func (s *Server) toolReorderCustomRules(ctx context.Context, _ *mcp.CallToolRequest, in reorderCustomRulesInput) (*mcp.CallToolResult, listCustomRulesOutput, error) {
	if err := s.requireConfigure(); err != nil {
		return nil, listCustomRulesOutput{}, err
	}
	start := time.Now()
	prevRules, _ := s.deps.Rules.List()
	rules, err := s.deps.Rules.Move(ctx, in.FromIndex, in.ToIndex)
	if err != nil {
		return nil, listCustomRulesOutput{}, err
	}
	s.InvalidateCache()
	snapshot := slices.Clone(prevRules)
	undoFn := func(uctx context.Context) error {
		return s.deps.Rules.Save(uctx, snapshot)
	}
	s.recordAudit(model.MCPChangeCustomRules, "reorder_custom_rules", model.MCPChangeReorderCustomRules, model.MCPChangeFields{}, time.Since(start), undoFn)
	return nil, listCustomRulesOutput{Rules: toCustomRuleDTOs(rules)}, nil
}

type stringListUpdateInput struct {
	Add     []string  `json:"add,omitempty" jsonschema:"Entries to append"`
	Remove  []string  `json:"remove,omitempty" jsonschema:"Entries to remove"`
	Replace *[]string `json:"replace,omitempty" jsonschema:"Replace the entire list (cannot combine with add or remove)"`
}

type stringListOutput struct {
	Entries []string `json:"entries"`
}

func (s *Server) toolUpdateFakeIPExceptions(ctx context.Context, _ *mcp.CallToolRequest, in stringListUpdateInput) (*mcp.CallToolResult, stringListOutput, error) {
	if err := s.requireConfigure(); err != nil {
		return nil, stringListOutput{}, err
	}
	start := time.Now()
	prev := slices.Clone(s.deps.FakeIP.List())
	updated, err := s.deps.FakeIP.Update(ctx, in.Add, in.Remove, in.Replace)
	if err != nil {
		return nil, stringListOutput{}, err
	}
	s.InvalidateCache()
	undoFn := func(uctx context.Context) error {
		_, err := s.deps.FakeIP.Update(uctx, nil, nil, &prev)
		return err
	}
	s.recordAudit(model.MCPChangeFakeIP, "update_fakeip_exceptions", model.MCPChangeUpdateFakeIP, model.MCPChangeFields{}, time.Since(start), undoFn)
	return nil, stringListOutput{Entries: updated}, nil
}

func (s *Server) toolUpdateProxyBypass(ctx context.Context, _ *mcp.CallToolRequest, in stringListUpdateInput) (*mcp.CallToolResult, stringListOutput, error) {
	if err := s.requireConfigure(); err != nil {
		return nil, stringListOutput{}, err
	}
	start := time.Now()
	prev := slices.Clone(s.deps.SystemProxy.BypassList())
	updated, err := s.deps.SystemProxy.UpdateBypass(ctx, in.Add, in.Remove, in.Replace)
	if err != nil {
		return nil, stringListOutput{}, err
	}
	undoFn := func(uctx context.Context) error {
		_, err := s.deps.SystemProxy.UpdateBypass(uctx, nil, nil, &prev)
		return err
	}
	s.recordAudit(model.MCPChangeProxyBypass, "update_proxy_bypass", model.MCPChangeUpdateProxyBypass, model.MCPChangeFields{}, time.Since(start), undoFn)
	return nil, stringListOutput{Entries: updated}, nil
}

type setProxyPortInput struct {
	Port int `json:"port" jsonschema:"New mixed proxy port (1024-65535)"`
}

func (s *Server) toolSetProxyPort(ctx context.Context, _ *mcp.CallToolRequest, in setProxyPortInput) (*mcp.CallToolResult, simpleStatusOutput, error) {
	if err := s.requireConfigure(); err != nil {
		return nil, simpleStatusOutput{}, err
	}
	start := time.Now()
	prevPort := s.deps.Port.Current()
	if err := s.deps.Port.Change(ctx, in.Port); err != nil {
		return nil, simpleStatusOutput{}, err
	}
	s.InvalidateCache()
	var undoFn func(context.Context) error
	if prevPort > 0 && prevPort != in.Port {
		undoFn = func(uctx context.Context) error {
			return s.deps.Port.Change(uctx, prevPort)
		}
	}
	msg := fmt.Sprintf("Moved proxy port to %d", in.Port)
	s.recordAudit(model.MCPChangePort, "set_proxy_port", model.MCPChangeSetProxyPort, model.MCPChangeFields{Port: in.Port}, time.Since(start), undoFn)
	return nil, simpleStatusOutput{OK: true, Message: msg}, nil
}

type useSubscriptionInput struct {
	ID string `json:"id" jsonschema:"Subscription ID to activate"`
}

func (s *Server) toolUseSubscription(ctx context.Context, _ *mcp.CallToolRequest, in useSubscriptionInput) (*mcp.CallToolResult, simpleStatusOutput, error) {
	if err := s.requireConfigure(); err != nil {
		return nil, simpleStatusOutput{}, err
	}
	start := time.Now()
	prevActive := ""
	if subs, err := s.deps.Subscriptions.List(ctx); err == nil {
		prevActive = subs.ActiveID
	}
	targetID := strings.TrimSpace(in.ID)
	if err := s.deps.Subscriptions.Use(ctx, targetID); err != nil {
		return nil, simpleStatusOutput{}, err
	}
	s.InvalidateCache()
	var undoFn func(context.Context) error
	if prevActive != "" && prevActive != targetID {
		undoFn = func(uctx context.Context) error {
			return s.deps.Subscriptions.Use(uctx, prevActive)
		}
	}
	msg := "Switched active subscription"
	s.recordAudit(model.MCPChangeSubscriptions, "use_subscription", model.MCPChangeUseSubscription, model.MCPChangeFields{}, time.Since(start), undoFn)
	return nil, simpleStatusOutput{OK: true, Message: msg}, nil
}

type updateSubscriptionMetaInput struct {
	ID    string  `json:"id" jsonschema:"Subscription ID"`
	Name  *string `json:"name,omitempty" jsonschema:"New display name"`
	Rules *string `json:"rules,omitempty" jsonschema:"New rule source: provider or hop"`
}

func (s *Server) toolUpdateSubscriptionMeta(ctx context.Context, _ *mcp.CallToolRequest, in updateSubscriptionMetaInput) (*mcp.CallToolResult, subscriptionSummaryDTO, error) {
	if err := s.requireConfigure(); err != nil {
		return nil, subscriptionSummaryDTO{}, err
	}
	start := time.Now()
	var rulesPtr *model.RuleSource
	if in.Rules != nil {
		rs := model.RuleSource(strings.ToLower(strings.TrimSpace(*in.Rules)))
		rulesPtr = &rs
	}
	summary, err := s.deps.Subscriptions.UpdateMeta(ctx, strings.TrimSpace(in.ID), in.Name, rulesPtr)
	if err != nil {
		return nil, subscriptionSummaryDTO{}, err
	}
	s.InvalidateCache()
	s.recordAudit(model.MCPChangeSubscriptions, "update_subscription_meta", model.MCPChangeUpdateSubscription, model.MCPChangeFields{Name: summary.Name}, time.Since(start), nil)
	return nil, toSubscriptionDTO(summary), nil
}

type refreshSubscriptionsInput struct {
	ID string `json:"id,omitempty" jsonschema:"Optional subscription ID (omit to refresh all remote subscriptions)"`
}

func (s *Server) toolRefreshSubscriptions(ctx context.Context, _ *mcp.CallToolRequest, in refreshSubscriptionsInput) (*mcp.CallToolResult, simpleStatusOutput, error) {
	if err := s.requireConfigure(); err != nil {
		return nil, simpleStatusOutput{}, err
	}
	start := time.Now()
	id := strings.TrimSpace(in.ID)
	var err error
	msg := "Refreshed all remote subscriptions"
	if id != "" {
		err = s.deps.Subscriptions.Update(ctx, id)
		msg = "Refreshed subscription"
	} else {
		err = s.deps.Subscriptions.UpdateAll(ctx)
	}
	if err != nil {
		return nil, simpleStatusOutput{}, err
	}
	s.InvalidateCache()
	s.recordAudit(model.MCPChangeSubscriptions, "refresh_subscriptions", model.MCPChangeRefreshSubscriptions, model.MCPChangeFields{All: id == ""}, time.Since(start), nil)
	return nil, simpleStatusOutput{OK: true, Message: msg}, nil
}

type updateProvidersInput struct {
	Kind string `json:"kind,omitempty" jsonschema:"Provider kind when refreshing one: proxy or rule"`
	Name string `json:"name,omitempty" jsonschema:"Provider name (omit to refresh all loaded providers)"`
}

func (s *Server) toolUpdateProviders(ctx context.Context, _ *mcp.CallToolRequest, in updateProvidersInput) (*mcp.CallToolResult, simpleStatusOutput, error) {
	if err := s.requireConfigure(); err != nil {
		return nil, simpleStatusOutput{}, err
	}
	start := time.Now()
	kind := strings.ToLower(strings.TrimSpace(in.Kind))
	if kind != "" && kind != model.ProviderKindProxy && kind != model.ProviderKindRule {
		return nil, simpleStatusOutput{}, fmt.Errorf("unknown provider kind %q (want %q or %q)", kind, model.ProviderKindProxy, model.ProviderKindRule)
	}
	name := strings.TrimSpace(in.Name)
	if name != "" {
		if kind == "" {
			providers, err := s.deps.RuleInspect.ListProviders(ctx)
			if err != nil {
				return nil, simpleStatusOutput{}, err
			}
			var matches []model.ProviderSummary
			for _, p := range providers {
				if p.Name == name {
					matches = append(matches, p)
				}
			}
			switch len(matches) {
			case 0:
				return nil, simpleStatusOutput{}, fmt.Errorf("provider %q not found", name)
			case 1:
				kind = matches[0].Kind
			default:
				return nil, simpleStatusOutput{}, fmt.Errorf("provider %q exists for multiple kinds; specify kind (%q or %q)", name, model.ProviderKindProxy, model.ProviderKindRule)
			}
		}
		if err := s.deps.RuleInspect.UpdateProvider(ctx, kind, name); err != nil {
			return nil, simpleStatusOutput{}, err
		}
		s.InvalidateCache()
		msg := fmt.Sprintf("Updated %s provider %s", kind, name)
		s.recordAudit(model.MCPChangeProviders, "update_providers", model.MCPChangeUpdateProviders, model.MCPChangeFields{Kind: kind, Name: name}, time.Since(start), nil)
		return nil, simpleStatusOutput{OK: true, Message: msg}, nil
	}
	providers, err := s.deps.RuleInspect.ListProviders(ctx)
	if err != nil {
		return nil, simpleStatusOutput{}, err
	}
	filtered := providers
	if kind != "" {
		filtered = make([]model.ProviderSummary, 0, len(providers))
		for _, p := range providers {
			if strings.EqualFold(p.Kind, kind) {
				filtered = append(filtered, p)
			}
		}
	}
	if err := s.deps.RuleInspect.UpdateAllProviders(ctx, filtered); err != nil {
		return nil, simpleStatusOutput{}, err
	}
	s.InvalidateCache()
	msg := fmt.Sprintf("Updated %d provider(s)", len(filtered))
	s.recordAudit(model.MCPChangeProviders, "update_providers", model.MCPChangeUpdateProviders, model.MCPChangeFields{Count: len(filtered)}, time.Since(start), nil)
	return nil, simpleStatusOutput{OK: true, Message: msg}, nil
}

type closeConnectionsInput struct {
	IDs     []string `json:"ids,omitempty" jsonschema:"Explicit connection IDs to close"`
	Host    string   `json:"host,omitempty" jsonschema:"Close connections matching host substring"`
	Process string   `json:"process,omitempty" jsonschema:"Close connections matching process substring"`
	Route   string   `json:"route,omitempty" jsonschema:"Close connections matching route: proxy or direct"`
	All     bool     `json:"all,omitzero" jsonschema:"When true, close all active connections"`
}

type closeConnectionsOutput struct {
	Closed int `json:"closed"`
}

func (s *Server) toolCloseConnections(ctx context.Context, _ *mcp.CallToolRequest, in closeConnectionsInput) (*mcp.CallToolResult, closeConnectionsOutput, error) {
	if err := s.requireConfigure(); err != nil {
		return nil, closeConnectionsOutput{}, err
	}
	if in.All {
		conns, err := s.deps.Monitor.Connections(ctx)
		if err != nil {
			return nil, closeConnectionsOutput{}, err
		}
		if err := s.deps.Monitor.CloseAllConnections(ctx); err != nil {
			return nil, closeConnectionsOutput{}, err
		}
		return nil, closeConnectionsOutput{Closed: len(conns.Active)}, nil
	}
	if len(in.IDs) == 0 && strings.TrimSpace(in.Host) == "" && strings.TrimSpace(in.Process) == "" && strings.TrimSpace(in.Route) == "" {
		return nil, closeConnectionsOutput{}, errors.New("specify ids, host, process, route, or all=true")
	}
	ids := slicesUnique(in.IDs)
	if len(ids) == 0 {
		conns, err := s.deps.Monitor.Connections(ctx)
		if err != nil {
			return nil, closeConnectionsOutput{}, err
		}
		for _, c := range filterConnections(conns.Active, in.Host, in.Process, in.Route, "") {
			ids = append(ids, c.ID)
		}
	}
	if len(ids) == 0 {
		return nil, closeConnectionsOutput{Closed: 0}, nil
	}
	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		errs  []error
		slots = make(chan struct{}, min(16, len(ids)))
		okCnt int
	)
	for _, id := range ids {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			err := s.deps.Monitor.CloseConnection(ctx, id)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = append(errs, err)
			} else {
				okCnt++
			}
		})
	}
	wg.Wait()
	if len(errs) > 0 {
		return nil, closeConnectionsOutput{Closed: okCnt}, errors.Join(errs...)
	}
	return nil, closeConnectionsOutput{Closed: okCnt}, nil
}

func (s *Server) toolFlushDNSCache(ctx context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, simpleStatusOutput, error) {
	if err := s.requireConfigure(); err != nil {
		return nil, simpleStatusOutput{}, err
	}
	if err := s.deps.Proxies.FlushDNSCache(ctx); err != nil {
		return nil, simpleStatusOutput{}, err
	}
	return nil, simpleStatusOutput{OK: true, Message: "Flushed DNS cache"}, nil
}

type updateSettingsInput struct {
	Appearance              *string `json:"appearance,omitempty" jsonschema:"system, light, or dark"`
	Theme                   *string `json:"theme,omitempty" jsonschema:"ocean, dusk, forest, amber, rose, slate, paper, or hack"`
	Language                *string `json:"language,omitempty" jsonschema:"system (or empty string), zh-Hans, or en"`
	DelayTimeoutSeconds     *int    `json:"delayTimeoutSeconds,omitempty" jsonschema:"Delay probe timeout in seconds: 2, 3, or 5"`
	DelayTestURL            *string `json:"delayTestUrl,omitempty" jsonschema:"HTTP/HTTPS endpoint for delay probes"`
	SubscriptionUpdateHours *int    `json:"subscriptionUpdateHours,omitempty" jsonschema:"Auto-update interval in hours: 0, 6, 12, or 24"`
	MenuBarSpeed            *bool   `json:"menuBarSpeed,omitempty" jsonschema:"Show live speed beside the menu bar icon"`
	WindowClarity           *int    `json:"windowClarity,omitempty" jsonschema:"Window clarity percentage (20-85)"`
}

func (s *Server) toolUpdateSettings(_ context.Context, _ *mcp.CallToolRequest, in updateSettingsInput) (*mcp.CallToolResult, safeSettingsDTO, error) {
	if err := s.requireConfigure(); err != nil {
		return nil, safeSettingsDTO{}, err
	}
	if in.Appearance == nil && in.Theme == nil && in.Language == nil &&
		in.DelayTimeoutSeconds == nil && in.DelayTestURL == nil &&
		in.SubscriptionUpdateHours == nil && in.MenuBarSpeed == nil && in.WindowClarity == nil {
		return nil, safeSettingsDTO{}, errors.New("specify at least one setting field to update")
	}
	start := time.Now()
	prevSettings, _ := s.deps.Settings.Load()
	next, err := s.deps.Settings.Update(func(cfg *model.Settings) error {
		if in.Appearance != nil {
			cfg.Appearance = model.Appearance(strings.TrimSpace(*in.Appearance))
		}
		if in.Theme != nil {
			cfg.Theme = model.ColorTheme(strings.TrimSpace(*in.Theme))
		}
		if in.Language != nil {
			lang := strings.TrimSpace(*in.Language)
			if strings.EqualFold(lang, "system") {
				lang = string(model.LanguageSystem)
			}
			cfg.Language = model.Language(lang)
		}
		if in.DelayTimeoutSeconds != nil {
			cfg.DelayTimeoutSeconds = *in.DelayTimeoutSeconds
		}
		if in.DelayTestURL != nil {
			cfg.DelayTestURL = strings.TrimSpace(*in.DelayTestURL)
		}
		if in.SubscriptionUpdateHours != nil {
			cfg.SubscriptionUpdateHours = *in.SubscriptionUpdateHours
		}
		if in.MenuBarSpeed != nil {
			cfg.MenuBarSpeed = *in.MenuBarSpeed
		}
		if in.WindowClarity != nil {
			cfg.WindowClarity = *in.WindowClarity
		}
		return nil
	})
	if err != nil {
		return nil, safeSettingsDTO{}, err
	}
	undoFn := func(context.Context) error {
		_, err := s.deps.Settings.Update(func(cfg *model.Settings) error {
			cfg.Appearance = prevSettings.Appearance
			cfg.Theme = prevSettings.Theme
			cfg.Language = prevSettings.Language
			cfg.DelayTimeoutSeconds = prevSettings.DelayTimeoutSeconds
			cfg.DelayTestURL = prevSettings.DelayTestURL
			cfg.SubscriptionUpdateHours = prevSettings.SubscriptionUpdateHours
			cfg.MenuBarSpeed = prevSettings.MenuBarSpeed
			cfg.WindowClarity = prevSettings.WindowClarity
			return nil
		})
		return err
	}
	s.recordAudit(model.MCPChangeSettings, "update_settings", model.MCPChangeUpdateSettings, model.MCPChangeFields{}, time.Since(start), undoFn)
	return nil, safeSettingsDTO{
		Appearance:              string(next.Appearance),
		Theme:                   string(next.Theme),
		Language:                string(next.Language),
		DelayTimeoutSeconds:     next.DelayTimeoutSeconds,
		DelayTestURL:            service.DelayTestURL(next),
		SubscriptionUpdateHours: next.SubscriptionUpdateHours,
		MenuBarSpeed:            next.MenuBarSpeed,
		WindowClarity:           next.WindowClarity,
	}, nil
}

func slicesUnique(items []string) []string {
	seen := make(map[string]struct{}, len(items))
	var out []string
	for _, raw := range items {
		v := strings.TrimSpace(raw)
		if v == "" {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}
