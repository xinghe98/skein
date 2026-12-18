package protocol

import "testing"

func TestHarnessRegistryBuiltinAndPluggable(t *testing.T) {
	// Verify all 5 built-in structured harnesses exist in stable canonical order.
	got := CanonicalStructuredHarnesses()
	want := []HarnessKind{HarnessCodex, HarnessOMP, HarnessOpenCode, HarnessAntigravity, HarnessDroid}
	if len(got) != len(want) {
		t.Fatalf("CanonicalStructuredHarnesses len = %d, want %d (%v)", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("CanonicalStructuredHarnesses[%d] = %q, want %q", i, got[i], want[i])
		}
	}

	// Built-in aliases & flags.
	if NormalizeHarnessKind("antigravity") != HarnessAntigravity {
		t.Fatalf("NormalizeHarnessKind(antigravity) != agy")
	}
	if NormalizeHarnessKind("factory") != HarnessDroid {
		t.Fatalf("NormalizeHarnessKind(factory) != droid")
	}
	if !HarnessInputTokensIncludesCached(HarnessCodex) || HarnessInputTokensIncludesCached(HarnessOMP) {
		t.Fatalf("unexpected InputTokensIncludesCached semantics")
	}
	if !HarnessFoldsUnsupportedQuotas(HarnessOpenCode) || !HarnessFoldsUnsupportedQuotas(HarnessDroid) || HarnessFoldsUnsupportedQuotas(HarnessOMP) {
		t.Fatalf("unexpected FoldUnsupportedQuotas semantics")
	}
	if !HarnessSearchMatches(HarnessOMP, "oh-my-pi") || !HarnessSearchMatches(HarnessAntigravity, "antigravity") {
		t.Fatalf("unexpected HarnessSearchMatches semantics")
	}

	// Dynamically plug in a 6th harness without modifying any switch statements.
	const customKind HarnessKind = "claude"
	RegisterHarnessDescriptor(HarnessDescriptor{
		Kind:             customKind,
		DisplayName:      "Claude Code",
		ShortLabel:       "Claude",
		DefaultModelHint: "claude acp",
		Brand:            BrandAnthropic,
		Aliases:          []string{"claude-code"},
		SearchAliases:    []string{"anthropic"},
		Order:            60,
		QuotaOrder:       60,
		Structured:       true,
	})
	defer UnregisterHarnessDescriptor(customKind)

	if !customKind.Valid() {
		t.Fatalf("expected dynamically registered harness %q to be Valid()", customKind)
	}
	if !IsStructuredHarness(customKind) {
		t.Fatalf("expected dynamically registered harness %q to be structured", customKind)
	}
	if NormalizeHarnessKind("claude-code") != customKind {
		t.Fatalf("expected alias claude-code -> %q", customKind)
	}
	if ResolveHarnessBrand(customKind) != BrandAnthropic {
		t.Fatalf("expected brand %q, got %q", BrandAnthropic, ResolveHarnessBrand(customKind))
	}
	if !HarnessSearchMatches(customKind, "anthropic") {
		t.Fatalf("expected search alias match for anthropic")
	}
	if HarnessDisplayName(customKind) != "Claude Code" || HarnessShortLabel(customKind) != "Claude" {
		t.Fatalf("unexpected display/short labels for custom harness")
	}
	found := false
	for _, k := range CanonicalStructuredHarnesses() {
		if k == customKind {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected %q in CanonicalStructuredHarnesses()", customKind)
	}
}
