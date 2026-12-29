package service

import (
	"fmt"
	"strings"
	"testing"

	"hop/internal/model"
)

func benchRules10k() []model.ActiveRule {
	rules := make([]model.ActiveRule, 0, 10000)
	for i := range 9999 {
		switch i % 6 {
		case 0:
			rules = append(rules, model.ActiveRule{Index: i, Type: "Domain", Payload: fmt.Sprintf("host-%d.example.com", i), Proxy: "DIRECT"})
		case 1:
			rules = append(rules, model.ActiveRule{Index: i, Type: "DomainSuffix", Payload: fmt.Sprintf("svc-%d.example.org", i), Proxy: "节点选择"})
		case 2:
			rules = append(rules, model.ActiveRule{Index: i, Type: "DomainKeyword", Payload: fmt.Sprintf("keyword%d", i), Proxy: "AI"})
		case 3:
			rules = append(rules, model.ActiveRule{Index: i, Type: "DomainRegex", Payload: fmt.Sprintf(`^api-%d\.[a-z]+\.test$`, i), Proxy: "流媒体"})
		case 4:
			a := (i / 256) % 256
			b := i % 256
			rules = append(rules, model.ActiveRule{Index: i, Type: "IPCIDR", Payload: fmt.Sprintf("10.%d.%d.0/24", a, b), Proxy: "DIRECT"})
		case 5:
			rules = append(rules, model.ActiveRule{Index: i, Type: "GeoSite", Payload: fmt.Sprintf("cat-%d", i), Proxy: "谷歌"})
		}
	}
	rules = append(rules, model.ActiveRule{Index: 9999, Type: "Match", Payload: "", Proxy: "节点选择"})
	return rules
}

func benchGroupsForDiag() []model.GroupView {
	return []model.GroupView{
		{Name: "节点选择", Selected: "自动选择"},
		{Name: "自动选择", Selected: "🇭🇰 香港 01"},
		{Name: "AI", Selected: "🇺🇸 美国 01"},
		{Name: "流媒体", Selected: "🇸🇬 新加坡 01"},
		{Name: "谷歌", Selected: "🇯🇵 日本 01"},
	}
}

func BenchmarkDiagnoseRule10k(b *testing.B) {
	rules := benchRules10k()
	groups := benchGroupsForDiag()
	queries := []string{
		"https://host-9000.example.com/v1",
		"sub.svc-9001.example.org",
		"10.35.12.9",
		"unmatched.example.net",
	}
	i := 0
	for b.Loop() {
		q := queries[i%len(queries)]
		i++
		res := DiagnoseRule(q, rules, groups)
		if !res.Matched {
			b.Fatalf("expected match for %q", q)
		}
	}
}

func BenchmarkRuleIndexDiagnose10k(b *testing.B) {
	rules := benchRules10k()
	groups := benchGroupsForDiag()
	idx := NewRuleIndex(rules)
	queries := []string{
		"https://host-9000.example.com/v1",
		"sub.svc-9001.example.org",
		"10.35.12.9",
		"unmatched.example.net",
	}
	i := 0
	for b.Loop() {
		q := queries[i%len(queries)]
		i++
		res := idx.Diagnose(q, groups)
		if !res.Matched {
			b.Fatalf("expected match for %q", q)
		}
	}
}

func benchSnapshot200() model.Snapshot {
	flags := []string{"🇭🇰", "🇯🇵", "🇸🇬", "🇺🇸", "🇹🇼", "🇬🇧", "🇩🇪", "🇰🇷"}
	regions := []string{"香港", "日本", "新加坡", "美国", "台湾", "英国", "德国", "韩国"}
	names := make([]string, 0, 200)
	delays := make(map[string]int, 200)
	facts := make(map[string]model.ProxyFacts, 200)
	for i := range 200 {
		var name string
		switch i % 5 {
		case 0:
			idx := i % len(flags)
			name = fmt.Sprintf("%s %s高速%02d | IPLC | 1.5x", flags[idx], regions[idx], i+1)
		case 1:
			name = fmt.Sprintf("HK-%02d | IEPL | 0.5x", i+1)
		case 2:
			name = fmt.Sprintf("日本东京%02d | BGP", i+1)
		case 3:
			name = fmt.Sprintf("US Los Angeles %02d", i+1)
		case 4:
			name = fmt.Sprintf("剩余流量：120 GB %d", i)
		}
		names = append(names, name)
		delays[name] = 20 + (i*17)%300
		facts[name] = model.ProxyFacts{Protocol: "Shadowsocks", UDP: true}
	}
	groups := make([]model.ProxyGroup, 0, 15)
	groups = append(groups,
		model.ProxyGroup{Name: "节点选择", Type: model.GroupSelector, Selected: "自动选择", Options: append([]string{"自动选择", "DIRECT"}, names...)},
		model.ProxyGroup{Name: "自动选择", Type: model.GroupURLTest, Selected: names[0], Options: names},
	)
	for i := range 13 {
		gName := fmt.Sprintf("策略组-%02d", i+1)
		gType := model.GroupSelector
		opts := []string{"节点选择", "自动选择", "DIRECT", "REJECT"}
		if i < 6 {
			opts = append(opts, names[i*15:(i+1)*15]...)
		}
		if i%3 == 0 {
			gType = model.GroupURLTest
		}
		groups = append(groups, model.ProxyGroup{Name: gName, Type: gType, Selected: opts[0], Options: opts})
	}
	return model.Snapshot{
		Groups: groups,
		Global: model.ProxyGroup{Name: "GLOBAL", Type: model.GroupSelector, Selected: "节点选择", Options: append([]string{"节点选择"}, names...)},
		Delays: delays,
		Facts:  facts,
	}
}

func BenchmarkBuildViewLarge(b *testing.B) {
	snap := benchSnapshot200()
	for b.Loop() {
		view := BuildView(snap, model.ModeRule, "节点选择")
		if len(view.Groups) == 0 {
			b.Fatal("empty view")
		}
	}
}

func BenchmarkParseNode(b *testing.B) {
	names := []string{
		"🇯🇵日本高速01|CTCU|0.5x",
		"HK-IPLC-01 | 1.5x",
		"US Los Angeles 03",
		"剩余流量：88.50 GB | 200 GB",
		"高速专线01",
	}
	delays := map[string]int{names[0]: 42, names[1]: 28, names[2]: 135}
	i := 0
	for b.Loop() {
		name := names[i%len(names)]
		i++
		_ = ParseNode(name, delays)
	}
}

func benchClashSubscription200() []byte {
	var sb strings.Builder
	sb.WriteString("mixed-port: 7890\n")
	sb.WriteString("dns:\n")
	sb.WriteString("  nameserver:\n")
	sb.WriteString("    - https://dns.alidns.com/dns-query\n")
	sb.WriteString("  proxy-server-nameserver:\n")
	sb.WriteString("    - https://doh.pub/dns-query\n")
	sb.WriteString("hosts:\n")
	for i := range 20 {
		fmt.Fprintf(&sb, "  node-%d.example.com: entry-%d.provider.example\n", i, i)
	}
	sb.WriteString("proxies:\n")
	var names []string
	for i := range 200 {
		name := fmt.Sprintf("HK-%03d", i+1)
		names = append(names, name)
		fmt.Fprintf(&sb, "  - { name: %q, type: ss, server: node-%d.example.com, port: 443, cipher: aes-128-gcm, password: dummy }\n", name, i)
	}
	sb.WriteString("proxy-groups:\n")
	sb.WriteString("  - name: 节点选择\n    type: select\n    proxies:\n      - 自动选择\n      - DIRECT\n")
	for _, n := range names {
		fmt.Fprintf(&sb, "      - %q\n", n)
	}
	sb.WriteString("  - name: 自动选择\n    type: url-test\n    url: https://www.gstatic.com/generate_204\n    interval: 300\n    proxies:\n")
	for _, n := range names {
		fmt.Fprintf(&sb, "      - %q\n", n)
	}
	sb.WriteString("rules:\n")
	for i := range 100 {
		fmt.Fprintf(&sb, "  - DOMAIN-SUFFIX,site-%d.example.com,节点选择\n", i)
	}
	sb.WriteString("  - MATCH,节点选择\n")
	return []byte(sb.String())
}

func BenchmarkRuntimeConfigLarge(b *testing.B) {
	sub := benchClashSubscription200()
	custom := []model.CustomRule{
		{Type: model.CustomRuleDomainSuffix, Value: "custom.example.com", Target: model.CustomRuleDirect},
	}
	settings := RuntimeSettings{
		MixedPort:          7890,
		ControllerAddr:     "127.0.0.1:19090",
		ControllerSecret:   "bench-secret",
		BindAddress:        "127.0.0.1",
		LogLevel:           "info",
		BootstrapGroupName: "Hop",
		Mode:               model.ModeRule,
		NodeDNSListen:      "127.0.0.1:17853",
	}
	b.Run("RulesProvider", func(b *testing.B) {
		for b.Loop() {
			out, err := RuntimeConfig(sub, model.RulesProvider, custom, settings)
			if err != nil || len(out) == 0 {
				b.Fatalf("RuntimeConfig: err=%v len=%d", err, len(out))
			}
		}
	})
	b.Run("RulesHop", func(b *testing.B) {
		for b.Loop() {
			out, err := RuntimeConfig(sub, model.RulesHop, custom, settings)
			if err != nil || len(out) == 0 {
				b.Fatalf("RuntimeConfig: err=%v len=%d", err, len(out))
			}
		}
	})
}
