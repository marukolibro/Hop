package handler

import (
	"testing"

	"github.com/egoist/mygo/i18n"

	"hop/internal/model"
	"hop/locales"
)

func TestMCPCopyToastsAreLocalized(t *testing.T) {
	en := locales.In("en")
	if got := en.McpEndpointCopied(); got != "Copied endpoint" {
		t.Fatalf("English endpoint copy toast = %q", got)
	}
	if got := en.McpTokenCopied(); got != "Copied access token" {
		t.Fatalf("English token copy toast = %q", got)
	}
	zh := locales.In("zh-Hans")
	if got := zh.McpEndpointCopied(); got != "已复制连接地址" {
		t.Fatalf("Chinese endpoint copy toast = %q", got)
	}
	if got := zh.McpTokenCopied(); got != "已复制访问令牌" {
		t.Fatalf("Chinese token copy toast = %q", got)
	}
}

func TestMCPChangeToastsAreLocalized(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "en" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	cases := []struct {
		name   string
		event  model.MCPChangeEvent
		wantEN string
		wantZH string
	}{
		{
			name: "custom rules",
			event: model.MCPChangeEvent{
				Action: model.MCPChangeUpsertCustomRules,
				Fields: model.MCPChangeFields{Added: 2, Updated: 1},
			},
			wantEN: "Updated via MCP: custom rules (+2 / ~1)",
			wantZH: "已通过 MCP 更新：自定义规则（新增 2，更新 1）",
		},
		{
			name: "delete one custom rule",
			event: model.MCPChangeEvent{
				Action: model.MCPChangeDeleteCustomRules,
				Fields: model.MCPChangeFields{Count: 1},
			},
			wantEN: "Updated via MCP: deleted 1 custom rule",
			wantZH: "已通过 MCP 更新：删除 1 条自定义规则",
		},
		{
			name: "delete multiple custom rules",
			event: model.MCPChangeEvent{
				Action: model.MCPChangeDeleteCustomRules,
				Fields: model.MCPChangeFields{Count: 2},
			},
			wantEN: "Updated via MCP: deleted 2 custom rules",
			wantZH: "已通过 MCP 更新：删除 2 条自定义规则",
		},
		{
			name: "mode",
			event: model.MCPChangeEvent{
				Action: model.MCPChangeSetMode,
				Fields: model.MCPChangeFields{Mode: model.ModeGlobal},
			},
			wantEN: "Updated via MCP: outbound mode set to Global",
			wantZH: "已通过 MCP 更新：出站模式切换为全局",
		},
		{
			name:   "fake IP",
			event:  model.MCPChangeEvent{Action: model.MCPChangeUpdateFakeIP},
			wantEN: "Updated via MCP: Fake-IP exceptions",
			wantZH: "已通过 MCP 更新：Fake-IP 例外",
		},
		{
			name:   "preferences",
			event:  model.MCPChangeEvent{Action: model.MCPChangeUpdateSettings},
			wantEN: "Updated via MCP: Hop preferences",
			wantZH: "已通过 MCP 更新：Hop 偏好设置",
		},
		{
			name: "pick fastest node",
			event: model.MCPChangeEvent{
				Action: model.MCPChangePickFastestNode,
				Fields: model.MCPChangeFields{Group: "Proxy", Proxy: "SG-01"},
			},
			wantEN: "Updated via MCP: picked fastest node for Proxy: SG-01",
			wantZH: "已通过 MCP 更新：为 Proxy 选用最快节点 SG-01",
		},
		{
			name:   "undo",
			event:  model.MCPChangeEvent{Action: model.MCPChangeUndo},
			wantEN: "Updated via MCP: reverted previous change",
			wantZH: "已通过 MCP 更新：撤销上一次变更",
		},
		{
			name: "single proxy provider",
			event: model.MCPChangeEvent{
				Action: model.MCPChangeUpdateProviders,
				Fields: model.MCPChangeFields{Kind: model.ProviderKindProxy, Name: "airport"},
			},
			wantEN: "Updated via MCP: refreshed proxy provider airport",
			wantZH: "已通过 MCP 更新：刷新节点集 airport",
		},
		{
			name: "single rule provider",
			event: model.MCPChangeEvent{
				Action: model.MCPChangeUpdateProviders,
				Fields: model.MCPChangeFields{Kind: model.ProviderKindRule, Name: "cn"},
			},
			wantEN: "Updated via MCP: refreshed rule provider cn",
			wantZH: "已通过 MCP 更新：刷新规则集 cn",
		},
		{
			name: "single provider unknown kind",
			event: model.MCPChangeEvent{
				Action: model.MCPChangeUpdateProviders,
				Fields: model.MCPChangeFields{Kind: "custom", Name: "list-a"},
			},
			wantEN: "Updated via MCP: refreshed provider list-a",
			wantZH: "已通过 MCP 更新：刷新外部集合 list-a",
		},
		{
			name: "one bulk provider",
			event: model.MCPChangeEvent{
				Action: model.MCPChangeUpdateProviders,
				Fields: model.MCPChangeFields{Count: 1},
			},
			wantEN: "Updated via MCP: refreshed 1 provider",
			wantZH: "已通过 MCP 更新：刷新 1 个外部集合",
		},
		{
			name: "multiple bulk providers",
			event: model.MCPChangeEvent{
				Action: model.MCPChangeUpdateProviders,
				Fields: model.MCPChangeFields{Count: 3},
			},
			wantEN: "Updated via MCP: refreshed 3 providers",
			wantZH: "已通过 MCP 更新：刷新 3 个外部集合",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			i18n.SetLocaleFunc(func() string { return "en" })
			if got := locales.McpChangedToast(mcpChangeSummary(tc.event)); got != tc.wantEN {
				t.Fatalf("English toast = %q, want %q", got, tc.wantEN)
			}
			i18n.SetLocaleFunc(func() string { return "zh-Hans" })
			if got := locales.McpChangedToast(mcpChangeSummary(tc.event)); got != tc.wantZH {
				t.Fatalf("Chinese toast = %q, want %q", got, tc.wantZH)
			}
		})
	}
}
