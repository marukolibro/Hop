package service

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"sync"

	"hop/internal/model"
)

// RuleInspector reads the core's active rules and remote providers, and
// refreshes providers on demand.
type RuleInspector interface {
	Rules(ctx context.Context) ([]model.ActiveRule, error)
	ProxyProviders(ctx context.Context) ([]model.ProviderSummary, error)
	RuleProviders(ctx context.Context) ([]model.ProviderSummary, error)
	UpdateProxyProvider(ctx context.Context, name string) error
	UpdateRuleProvider(ctx context.Context, name string) error
}

// RuleInspectService exposes the core's active rule table and remote providers.
type RuleInspectService struct {
	inspector RuleInspector
}

// NewRuleInspectService returns a service backed by inspector.
func NewRuleInspectService(inspector RuleInspector) *RuleInspectService {
	return &RuleInspectService{inspector: inspector}
}

// ListRules returns all active rules in the core's evaluation order.
func (s *RuleInspectService) ListRules(ctx context.Context) ([]model.ActiveRule, error) {
	return s.inspector.Rules(ctx)
}

// ListProviders returns all remote/file proxy and rule providers currently
// loaded by the core.
func (s *RuleInspectService) ListProviders(ctx context.Context) ([]model.ProviderSummary, error) {
	proxies, err := s.inspector.ProxyProviders(ctx)
	if err != nil {
		return nil, err
	}
	rules, err := s.inspector.RuleProviders(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]model.ProviderSummary, 0, len(proxies)+len(rules))
	out = append(out, proxies...)
	out = append(out, rules...)
	return out, nil
}

// UpdateProvider refreshes one named proxy or rule provider.
func (s *RuleInspectService) UpdateProvider(ctx context.Context, kind string, name string) error {
	switch kind {
	case model.ProviderKindProxy:
		return s.inspector.UpdateProxyProvider(ctx, name)
	case model.ProviderKindRule:
		return s.inspector.UpdateRuleProvider(ctx, name)
	default:
		return fmt.Errorf("unknown provider kind %q", kind)
	}
}

const providerUpdateWorkers = 6

// UpdateAllProviders refreshes every listed provider concurrently (up to
// providerUpdateWorkers at a time) and returns all errors joined.
func (s *RuleInspectService) UpdateAllProviders(ctx context.Context, providers []model.ProviderSummary) error {
	if len(providers) == 0 {
		return nil
	}
	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		errs  []error
		slots = make(chan struct{}, min(providerUpdateWorkers, len(providers)))
	)
	for _, p := range providers {
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			wg.Wait()
			return ctx.Err()
		}
		wg.Add(1)
		prov := p
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			if err := s.UpdateProvider(ctx, prov.Kind, prov.Name); err != nil {
				mu.Lock()
				errs = append(errs, fmt.Errorf("%s %q: %w", prov.Kind, prov.Name, err))
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return errors.Join(errs...)
}

// ruleKind classifies an active routing rule without allocating normalized
// strings.
type ruleKind uint8

const (
	ruleKindOther ruleKind = iota
	ruleKindDomain
	ruleKindDomainSuffix
	ruleKindDomainKeyword
	ruleKindDomainRegex
	ruleKindIPCIDR
	ruleKindMatch
	ruleKindDynamic
)

func canonicalRuleType(raw string) ruleKind {
	switch raw {
	case "DOMAIN", "Domain", "domain":
		return ruleKindDomain
	case "DOMAIN-SUFFIX", "DomainSuffix", "DOMAINSUFFIX", "domain-suffix":
		return ruleKindDomainSuffix
	case "DOMAIN-KEYWORD", "DomainKeyword", "DOMAINKEYWORD", "domain-keyword":
		return ruleKindDomainKeyword
	case "DOMAIN-REGEX", "DomainRegex", "DOMAINREGEX", "domain-regex":
		return ruleKindDomainRegex
	case "IP-CIDR", "IPCIDR", "IP-CIDR6", "IPCIDR6", "ip-cidr", "ip-cidr6":
		return ruleKindIPCIDR
	case "MATCH", "Match", "match":
		return ruleKindMatch
	case "GEOSITE", "GeoSite", "GEOIP", "GeoIP", "RULE-SET", "RuleSet", "RULESET",
		"SUB-RULE", "SubRule", "SUBRULE", "AND", "OR", "NOT":
		return ruleKindDynamic
	}
	var buf [32]byte
	n := 0
	for i := range len(raw) {
		b := raw[i]
		if b == '-' {
			continue
		}
		if n >= len(buf) {
			return ruleKindOther
		}
		if b >= 'a' && b <= 'z' {
			b -= 'a' - 'A'
		}
		buf[n] = b
		n++
	}
	switch string(buf[:n]) {
	case "DOMAIN":
		return ruleKindDomain
	case "DOMAINSUFFIX":
		return ruleKindDomainSuffix
	case "DOMAINKEYWORD":
		return ruleKindDomainKeyword
	case "DOMAINREGEX":
		return ruleKindDomainRegex
	case "IPCIDR", "IPCIDR6":
		return ruleKindIPCIDR
	case "MATCH":
		return ruleKindMatch
	case "GEOSITE", "GEOIP", "RULESET", "SUBRULE", "AND", "OR", "NOT":
		return ruleKindDynamic
	default:
		return ruleKindOther
	}
}

type compiledSlowDomainRule struct {
	pos     int
	keyword string // non-empty for DomainKeyword
	suffix  string // non-empty only for unusual leading-dot DomainSuffix
	re      *regexp.Regexp
}

type compiledIPRule struct {
	pos    int
	prefix netip.Prefix
}

// RuleIndex pre-indexes an active rule slice once so repeated Diagnose calls
// avoid scanning thousands of rules or recompiling regex/CIDR patterns.
type RuleIndex struct {
	rules        []model.ActiveRule
	dynBefore    []int
	totalDynamic int
	domainFirst  map[string]int
	suffixFirst  map[string]int
	slowDomain   []compiledSlowDomainRule
	ipRules      []compiledIPRule
	firstMatch   int
}

// NewRuleIndex builds an immutable diagnostic index over rules.
func NewRuleIndex(rules []model.ActiveRule) *RuleIndex {
	idx := &RuleIndex{
		rules:       rules,
		dynBefore:   make([]int, len(rules)),
		domainFirst: make(map[string]int),
		suffixFirst: make(map[string]int),
		firstMatch:  -1,
	}
	dyn := 0
	for i, rule := range rules {
		idx.dynBefore[i] = dyn
		if rule.Disabled {
			continue
		}
		switch canonicalRuleType(rule.Type) {
		case ruleKindDomain:
			p := strings.ToLower(rule.Payload)
			if _, exists := idx.domainFirst[p]; !exists {
				idx.domainFirst[p] = i
			}
		case ruleKindDomainSuffix:
			p := strings.ToLower(rule.Payload)
			if strings.HasPrefix(p, ".") {
				idx.slowDomain = append(idx.slowDomain, compiledSlowDomainRule{pos: i, suffix: p})
				continue
			}
			if _, exists := idx.suffixFirst[p]; !exists {
				idx.suffixFirst[p] = i
			}
		case ruleKindDomainKeyword:
			if rule.Payload != "" {
				idx.slowDomain = append(idx.slowDomain, compiledSlowDomainRule{pos: i, keyword: strings.ToLower(rule.Payload)})
			}
		case ruleKindDomainRegex:
			if rule.Payload != "" {
				if re, err := regexp.Compile(rule.Payload); err == nil {
					idx.slowDomain = append(idx.slowDomain, compiledSlowDomainRule{pos: i, re: re})
				}
			}
		case ruleKindIPCIDR:
			if prefix, err := netip.ParsePrefix(rule.Payload); err == nil {
				idx.ipRules = append(idx.ipRules, compiledIPRule{pos: i, prefix: prefix})
			}
		case ruleKindMatch:
			if idx.firstMatch < 0 {
				idx.firstMatch = i
			}
		case ruleKindDynamic:
			dyn++
		}
	}
	idx.totalDynamic = dyn
	return idx
}

// Diagnose evaluates query using the pre-built index and resolves the winning
// rule's target chain through groups.
func (idx *RuleIndex) Diagnose(query string, groups []model.GroupView) model.RuleDiagnostic {
	host, addr, isIP := normalizeRuleQuery(query)
	if host == "" {
		return model.RuleDiagnostic{}
	}
	bestPos := len(idx.rules)
	if isIP {
		for _, r := range idx.ipRules {
			if r.pos >= bestPos {
				break
			}
			if r.prefix.Contains(addr) {
				bestPos = r.pos
				break
			}
		}
	} else {
		lowerHost := strings.ToLower(host)
		if pos, ok := idx.domainFirst[lowerHost]; ok && pos < bestPos {
			bestPos = pos
		}
		for s := lowerHost; ; {
			if pos, ok := idx.suffixFirst[s]; ok && pos < bestPos {
				bestPos = pos
			}
			dot := strings.IndexByte(s, '.')
			if dot < 0 {
				break
			}
			s = s[dot+1:]
		}
		for _, r := range idx.slowDomain {
			if r.pos >= bestPos {
				break
			}
			switch {
			case r.re != nil:
				if r.re.MatchString(host) {
					bestPos = r.pos
				}
			case r.keyword != "":
				if strings.Contains(lowerHost, r.keyword) {
					bestPos = r.pos
				}
			case r.suffix != "":
				if lowerHost == r.suffix || strings.HasSuffix(lowerHost, "."+r.suffix) {
					bestPos = r.pos
				}
			}
			if r.pos == bestPos {
				break
			}
		}
	}
	if idx.firstMatch >= 0 && idx.firstMatch < bestPos {
		bestPos = idx.firstMatch
	}
	if bestPos < len(idx.rules) {
		return finishDiagnostic(host, idx.rules[bestPos], groups, idx.dynBefore[bestPos])
	}
	return model.RuleDiagnostic{Query: host, SkippedDynamic: idx.totalDynamic}
}

// DiagnoseRule evaluates query (a domain, URL, or IP address) against rules in
// order and resolves the winning rule's target through groups. Rules that
// require the core's compiled databases (GeoSite, GeoIP, RuleSet) cannot be
// evaluated offline; if any sit ahead of the matched rule, SkippedDynamic is
// set so the UI can note that those rules may match at runtime.
func DiagnoseRule(query string, rules []model.ActiveRule, groups []model.GroupView) model.RuleDiagnostic {
	host, addr, isIP := normalizeRuleQuery(query)
	if host == "" {
		return model.RuleDiagnostic{}
	}
	lowerHost := strings.ToLower(host)
	skippedDynamic := 0
	for _, rule := range rules {
		if rule.Disabled {
			continue
		}
		switch canonicalRuleType(rule.Type) {
		case ruleKindDomain:
			if !isIP && strings.EqualFold(host, rule.Payload) {
				return finishDiagnostic(host, rule, groups, skippedDynamic)
			}
		case ruleKindDomainSuffix:
			p := strings.ToLower(rule.Payload)
			if !isIP && (lowerHost == p || strings.HasSuffix(lowerHost, "."+p)) {
				return finishDiagnostic(host, rule, groups, skippedDynamic)
			}
		case ruleKindDomainKeyword:
			if !isIP && rule.Payload != "" && strings.Contains(lowerHost, strings.ToLower(rule.Payload)) {
				return finishDiagnostic(host, rule, groups, skippedDynamic)
			}
		case ruleKindDomainRegex:
			if !isIP && rule.Payload != "" {
				if re, err := regexp.Compile(rule.Payload); err == nil && re.MatchString(host) {
					return finishDiagnostic(host, rule, groups, skippedDynamic)
				}
			}
		case ruleKindIPCIDR:
			if isIP {
				if prefix, err := netip.ParsePrefix(rule.Payload); err == nil && prefix.Contains(addr) {
					return finishDiagnostic(host, rule, groups, skippedDynamic)
				}
			}
		case ruleKindMatch:
			return finishDiagnostic(host, rule, groups, skippedDynamic)
		case ruleKindDynamic:
			skippedDynamic++
		}
	}
	return model.RuleDiagnostic{Query: host, SkippedDynamic: skippedDynamic}
}

func finishDiagnostic(query string, rule model.ActiveRule, groups []model.GroupView, skippedDynamic int) model.RuleDiagnostic {
	chain, exit := resolveTargetChain(rule.Proxy, groups)
	return model.RuleDiagnostic{
		Query:          query,
		Matched:        true,
		Rule:           rule,
		Chain:          chain,
		Exit:           exit,
		SkippedDynamic: skippedDynamic,
	}
}

// resolveTargetChain follows group selections from target down to the final
// outbound proxy or built-in action (DIRECT/REJECT).
func resolveTargetChain(target string, groups []model.GroupView) ([]string, string) {
	byName := make(map[string]model.GroupView, len(groups))
	for _, g := range groups {
		byName[g.Name] = g
	}
	var chain []string
	seen := make(map[string]bool)
	cur := target
	for cur != "" && !seen[cur] {
		seen[cur] = true
		chain = append(chain, cur)
		g, ok := byName[cur]
		if !ok || g.Selected == "" {
			break
		}
		cur = g.Selected
	}
	exit := ""
	if len(chain) > 0 {
		exit = chain[len(chain)-1]
	}
	return chain, exit
}

// normalizeRuleQuery extracts a clean hostname or IP address from a raw user
// input that may include a scheme, path, or port.
func normalizeRuleQuery(raw string) (host string, addr netip.Addr, isIP bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", netip.Addr{}, false
	}
	if strings.Contains(s, "://") {
		if u, err := url.Parse(s); err == nil && u.Hostname() != "" {
			s = u.Hostname()
		}
	} else {
		if idx := strings.IndexByte(s, '/'); idx >= 0 {
			s = s[:idx]
		}
		if h, _, err := net.SplitHostPort(s); err == nil && h != "" {
			s = h
		}
	}
	s = strings.TrimSuffix(strings.Trim(s, "[]"), ".")
	if s == "" {
		return "", netip.Addr{}, false
	}
	if parsed, err := netip.ParseAddr(s); err == nil {
		return parsed.String(), parsed, true
	}
	return s, netip.Addr{}, false
}
