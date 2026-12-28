package mcp

import (
	"context"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func (s *Server) registerPrompts() {
	s.mcpServer.AddPrompt(&mcp.Prompt{
		Name:        "diagnose-route",
		Title:       "Diagnose Route",
		Description: "Step-by-step workflow to diagnose why a site or app uses the wrong route or fails to connect.",
		Arguments: []*mcp.PromptArgument{
			{Name: "target", Description: "Domain, URL, IP, or app name to diagnose", Required: false},
		},
	}, func(_ context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		target := strings.TrimSpace(req.Params.Arguments["target"])
		if target == "" {
			target = "the target domain or app"
		}
		return &mcp.GetPromptResult{
			Description: "Diagnose and fix routing for " + target,
			Messages: []*mcp.PromptMessage{{
				Role: "user",
				Content: &mcp.TextContent{
					Text: "Diagnose routing for " + target + " in Hop:\n" +
						"1. Call `diagnose_route` with the domain/URL/IP and `list_connections` filtered by host/process.\n" +
						"2. Check `list_custom_rules` and `get_recent_logs` (level=warning) if connections fail.\n" +
						"3. Explain the exact rule and proxy chain currently hit, including any skipped dynamic rules.\n" +
						"4. Propose the minimal fix (`upsert_custom_rules`, `update_fakeip_exceptions`, or `update_proxy_bypass`), apply it if appropriate, and re-verify with `diagnose_route`.",
				},
			}},
		}, nil
	})

	s.mcpServer.AddPrompt(&mcp.Prompt{
		Name:        "configure-rules",
		Title:       "Configure Custom Rules",
		Description: "Translate routing preferences into minimal, ordered Hop custom rules.",
		Arguments: []*mcp.PromptArgument{
			{Name: "goal", Description: "Plain-language routing goal", Required: false},
		},
	}, func(_ context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		goal := strings.TrimSpace(req.Params.Arguments["goal"])
		if goal == "" {
			goal = "my requested routing rules"
		}
		return &mcp.GetPromptResult{
			Description: "Configure Hop custom rules",
			Messages: []*mcp.PromptMessage{{
				Role: "user",
				Content: &mcp.TextContent{
					Text: "Configure Hop custom rules for: " + goal + "\n" +
						"1. Call `list_proxy_groups` to see valid target group names and `list_custom_rules` to avoid duplicates or conflicts.\n" +
						"2. Use `upsert_custom_rules` with the narrowest effective rule type (DOMAIN-SUFFIX, DOMAIN, DOMAIN-KEYWORD, IP-CIDR, or PROCESS-NAME).\n" +
						"3. Verify each affected domain/IP with `diagnose_route` and summarize the final ordered changes.",
				},
			}},
		}, nil
	})

	s.mcpServer.AddPrompt(&mcp.Prompt{
		Name:        "optimize-nodes",
		Title:       "Optimize Nodes",
		Description: "Measure latency, optionally check service unlock, and switch a policy group to the best node.",
		Arguments: []*mcp.PromptArgument{
			{Name: "group", Description: "Policy group name to optimize", Required: false},
			{Name: "region", Description: "Preferred region filter", Required: false},
		},
	}, func(_ context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		group := strings.TrimSpace(req.Params.Arguments["group"])
		region := strings.TrimSpace(req.Params.Arguments["region"])
		scope := "the main selectable group"
		if group != "" {
			scope = "group " + group
		}
		if region != "" {
			scope += " (preferring region: " + region + ")"
		}
		return &mcp.GetPromptResult{
			Description: "Optimize proxy node selection",
			Messages: []*mcp.PromptMessage{{
				Role: "user",
				Content: &mcp.TextContent{
					Text: "Optimize node selection for " + scope + ":\n" +
						"1. Call `list_proxy_groups` to confirm the group name and current selection.\n" +
						"2. Call `test_delay` on the group, then `list_group_nodes` with `onlyReachable=true` and `sortByDelay=true`.\n" +
						"3. If needed, call `check_unlock` to verify streaming/AI service availability.\n" +
						"4. Switch to the best candidate with `select_proxy` (or report why the current node is already optimal).",
				},
			}},
		}, nil
	})
}
