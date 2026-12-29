package service

import (
	"slices"
	"testing"

	"hop/internal/model"
)

func TestDiagnoseRule(t *testing.T) {
	rules := []model.ActiveRule{
		{Index: 0, Type: "Domain", Payload: "exact.example.com", Proxy: "DIRECT"},
		{Index: 1, Type: "DomainSuffix", Payload: "openai.com", Proxy: "AI"},
		{Index: 2, Type: "IPCIDR", Payload: "192.168.0.0/16", Proxy: "DIRECT"},
		{Index: 3, Type: "GeoSite", Payload: "cn", Proxy: "DIRECT"},
		{Index: 4, Type: "Match", Payload: "", Proxy: "节点选择"},
	}
	groups := []model.GroupView{
		{Name: "AI", Selected: "🇺🇸 美国"},
		{Name: "🇺🇸 美国", Selected: "🇺🇸 US 01"},
		{Name: "节点选择", Selected: "🇭🇰 HK 01"},
	}

	t.Run("strips url scheme path and port", func(t *testing.T) {
		got := DiagnoseRule("https://api.openai.com:443/v1/chat", rules, groups)
		if !got.Matched || got.Rule.Index != 1 {
			t.Fatalf("matched = %v index = %d, want index 1", got.Matched, got.Rule.Index)
		}
		if want := []string{"AI", "🇺🇸 美国", "🇺🇸 US 01"}; !slices.Equal(got.Chain, want) {
			t.Fatalf("chain = %v, want %v", got.Chain, want)
		}
		if got.SkippedDynamic != 0 {
			t.Fatalf("skippedDynamic = %d, want 0", got.SkippedDynamic)
		}
	})

	t.Run("matches ip cidr", func(t *testing.T) {
		got := DiagnoseRule("192.168.1.50:8080", rules, groups)
		if !got.Matched || got.Rule.Index != 2 || got.Exit != "DIRECT" {
			t.Fatalf("got = %+v, want index 2 DIRECT", got)
		}
	})

	t.Run("notes skipped dynamic rules before match", func(t *testing.T) {
		got := DiagnoseRule("unknown.example.org", rules, groups)
		if !got.Matched || got.Rule.Index != 4 || got.Exit != "🇭🇰 HK 01" {
			t.Fatalf("got = %+v, want Match -> HK 01", got)
		}
		if got.SkippedDynamic != 1 {
			t.Fatalf("skippedDynamic = %d, want 1", got.SkippedDynamic)
		}
	})
}

func TestRuleIndexMatchesDiagnoseRule(t *testing.T) {
	rules := []model.ActiveRule{
		{Index: 0, Type: "DOMAIN", Payload: "disabled.example.com", Proxy: "REJECT", Disabled: true},
		{Index: 1, Type: "GeoSite", Payload: "ads", Proxy: "REJECT"},
		{Index: 2, Type: "DOMAIN-SUFFIX", Payload: "openai.com", Proxy: "AI"},
		{Index: 3, Type: "Domain", Payload: "api.openai.com", Proxy: "DIRECT"},
		{Index: 4, Type: "DomainKeyword", Payload: "stream", Proxy: "流媒体"},
		{Index: 5, Type: "DOMAIN-REGEX", Payload: `^VIP-[0-9]+\.test$`, Proxy: "节点选择"},
		{Index: 6, Type: "IP-CIDR", Payload: "10.0.0.0/8", Proxy: "DIRECT"},
		{Index: 7, Type: "RuleSet", Payload: "custom", Proxy: "AI"},
		{Index: 8, Type: "DOMAIN-SUFFIX", Payload: "example.org", Proxy: "节点选择"},
		{Index: 9, Type: "Match", Payload: "", Proxy: "节点选择"},
	}
	groups := []model.GroupView{
		{Name: "AI", Selected: "🇺🇸 US 01"},
		{Name: "流媒体", Selected: "🇸🇬 SG 01"},
		{Name: "节点选择", Selected: "🇭🇰 HK 01"},
	}
	idx := NewRuleIndex(rules)
	queries := []string{
		"",
		"disabled.example.com",
		"https://api.openai.com:443/v1",
		"chat.openai.com",
		"mystream.local",
		"VIP-42.test",
		"vip-42.test",
		"10.12.34.56:8080",
		"sub.example.org",
		"unmatched.invalid",
	}
	for _, q := range queries {
		want := DiagnoseRule(q, rules, groups)
		got := idx.Diagnose(q, groups)
		if got.Matched != want.Matched || got.Query != want.Query || got.Rule.Index != want.Rule.Index ||
			got.Exit != want.Exit || got.SkippedDynamic != want.SkippedDynamic || !slices.Equal(got.Chain, want.Chain) {
			t.Errorf("query %q: RuleIndex=%+v, DiagnoseRule=%+v", q, got, want)
		}
	}

	// Verify no-match case preserves SkippedDynamic count.
	noMatchRules := rules[:len(rules)-1]
	noMatchIdx := NewRuleIndex(noMatchRules)
	want := DiagnoseRule("unmatched.invalid", noMatchRules, groups)
	got := noMatchIdx.Diagnose("unmatched.invalid", groups)
	if got.Matched || want.Matched || got.SkippedDynamic != want.SkippedDynamic {
		t.Errorf("no-match: RuleIndex=%+v, DiagnoseRule=%+v", got, want)
	}
}
