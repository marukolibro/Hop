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
			wantEN: "Updated via MCP: Updated custom rules (+2 / ~1)",
			wantZH: "已通过 MCP 更新：已更新自定义规则（新增 2，更新 1）",
		},
		{
			name: "mode",
			event: model.MCPChangeEvent{
				Action: model.MCPChangeSetMode,
				Fields: model.MCPChangeFields{Mode: model.ModeGlobal},
			},
			wantEN: "Updated via MCP: Set outbound mode to Global",
			wantZH: "已通过 MCP 更新：已设置出站模式：全局",
		},
		{
			name:   "fake IP",
			event:  model.MCPChangeEvent{Action: model.MCPChangeUpdateFakeIP},
			wantEN: "Updated via MCP: Updated Fake-IP exceptions",
			wantZH: "已通过 MCP 更新：已更新 Fake-IP 例外",
		},
		{
			name:   "preferences",
			event:  model.MCPChangeEvent{Action: model.MCPChangeUpdateSettings},
			wantEN: "Updated via MCP: Updated Hop preferences",
			wantZH: "已通过 MCP 更新：已更新 Hop 偏好",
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
