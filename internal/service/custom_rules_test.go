package service

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"

	"hop/internal/model"
)

type memRuleStore struct {
	mu    sync.Mutex
	rules []model.CustomRule
}

func (m *memRuleStore) LoadCustomRules() ([]model.CustomRule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.rules), nil
}

func (m *memRuleStore) SaveCustomRules(rules []model.CustomRule) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rules = slices.Clone(rules)
	return nil
}

type noopReloader struct{}

func (noopReloader) ReloadRuntime(context.Context) error { return nil }

func TestCustomRulesAtomicMutations(t *testing.T) {
	store := &memRuleStore{rules: []model.CustomRule{
		{Type: model.CustomRuleDomainSuffix, Value: "example.com", Target: model.CustomRuleDirect},
	}}
	svc := NewCustomRulesService(store, noopReloader{}, nil)

	// Upsert updates existing and inserts new at front.
	insertAt := 0
	rules, added, updated, err := svc.Upsert(t.Context(), []model.CustomRule{
		{Type: model.CustomRuleDomainSuffix, Value: "EXAMPLE.COM", Target: model.CustomRuleProxy},
		{Type: model.CustomRuleDomain, Value: "api.openai.com", Target: "AI"},
	}, &insertAt)
	if err != nil || added != 1 || updated != 1 || len(rules) != 2 {
		t.Fatalf("Upsert got len=%d added=%d updated=%d err=%v", len(rules), added, updated, err)
	}
	if rules[0].Value != "api.openai.com" || rules[1].Target != model.CustomRuleProxy {
		t.Fatalf("unexpected rule order after Upsert: %+v", rules)
	}

	// SetEnabled toggles off.
	rules, err = svc.SetEnabled(t.Context(), model.CustomRuleDomain, "api.openai.com", nil, false)
	if err != nil || !rules[0].Disabled {
		t.Fatalf("SetEnabled failed: rules=%+v err=%v", rules, err)
	}

	// Move swaps order.
	rules, err = svc.Move(t.Context(), 1, 0)
	if err != nil || !strings.EqualFold(rules[0].Value, "example.com") {
		t.Fatalf("Move failed: rules=%+v err=%v", rules, err)
	}

	// Delete by target.
	rules, deleted, err := svc.Delete(t.Context(), []model.CustomRule{{Type: model.CustomRuleDomain, Value: "api.openai.com"}}, nil)
	if err != nil || deleted != 1 || len(rules) != 1 {
		t.Fatalf("Delete failed: rules=%+v deleted=%d err=%v", rules, deleted, err)
	}

	// Concurrent upserts must never lose writes.
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			domain := "svc" + string(rune('a'+i)) + ".example.org"
			if _, _, _, err := svc.Upsert(t.Context(), []model.CustomRule{
				{Type: model.CustomRuleDomain, Value: domain, Target: model.CustomRuleDirect},
			}, nil); err != nil {
				t.Errorf("concurrent Upsert %s failed: %v", domain, err)
			}
		})
	}
	wg.Wait()
	final, err := svc.List()
	if err != nil || len(final) != 9 {
		t.Fatalf("after concurrent upserts len=%d err=%v, want 9", len(final), err)
	}
}

func TestCustomRulesJSONAndMerge(t *testing.T) {
	initial := []model.CustomRule{
		{Type: model.CustomRuleDomainSuffix, Value: "claude.ai", Target: "AI"},
		{Type: model.CustomRuleIPCIDR, Value: "192.0.2.0/24", Target: model.CustomRuleDirect, Disabled: true},
	}

	raw, err := ExportCustomRulesJSON(initial)
	if err != nil {
		t.Fatalf("ExportCustomRulesJSON: %v", err)
	}
	parsed, err := ParseCustomRulesJSON(raw)
	if err != nil {
		t.Fatalf("ParseCustomRulesJSON: %v", err)
	}
	if !slices.Equal(parsed, initial) {
		t.Fatalf("round-trip = %+v, want %+v", parsed, initial)
	}

	// Bare JSON array is also accepted.
	bare := []byte(`[{"type":"domain","value":"api.github.com","target":"proxy"}]`)
	fromBare, err := ParseCustomRulesJSON(bare)
	if err != nil || len(fromBare) != 1 || fromBare[0].Target != model.CustomRuleProxy {
		t.Fatalf("bare array parse = %+v err=%v", fromBare, err)
	}

	// Merge updates matching rule in place and appends new rules.
	imported := []model.CustomRule{
		{Type: model.CustomRuleDomainSuffix, Value: "claude.ai", Target: "US"},
		{Type: model.CustomRuleProcessName, Value: "Telegram", Target: model.CustomRuleProxy},
	}
	merged, added, updated := MergeCustomRules(initial, imported)
	if added != 1 || updated != 1 || len(merged) != 3 {
		t.Fatalf("merge got len=%d added=%d updated=%d, want 3, 1, 1", len(merged), added, updated)
	}
	if merged[0].Target != "US" || merged[2].Value != "Telegram" {
		t.Fatalf("merged = %+v", merged)
	}
}
