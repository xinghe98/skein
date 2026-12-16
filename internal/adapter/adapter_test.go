package adapter_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestAntigravityACPArgsCompliance(t *testing.T) {
	canonical := adapter.AntigravityACPArgs()
	if err := adapter.ValidateAntigravityArgs(canonical); err != nil {
		t.Fatalf("canonical AntigravityACPArgs failed validation: %v", err)
	}

	forbiddenCases := [][]string{
		{"-p", "fix bug"},
		{"--print", "fix bug"},
		{"acp", "--stdio", "--disable-telemetry", "-p"},
		{"acp", "--stdio", "--disable-telemetry", "--print=json"},
		{"-p=hello"},
	}
	for _, args := range forbiddenCases {
		err := adapter.ValidateAntigravityArgs(args)
		if err == nil {
			t.Fatalf("expected error for forbidden args %v, got nil", args)
		}
		var rpcErr *protocol.RPCError
		if !errors.As(err, &rpcErr) {
			t.Fatalf("expected *protocol.RPCError for %v, got %T", args, err)
		}
		if rpcErr.ErrorCode != protocol.ErrAntigravityPrintBlocked {
			t.Fatalf("expected error code %q for %v, got %q", protocol.ErrAntigravityPrintBlocked, args, rpcErr.ErrorCode)
		}
	}

	missingTelemetryCases := [][]string{
		{},
		{"run"},
		{"acp", "--stdio"},
	}
	for _, args := range missingTelemetryCases {
		if err := adapter.ValidateAntigravityArgs(args); err == nil {
			t.Fatalf("expected validation failure for incomplete args %v", args)
		}
	}
}

func TestCatalogErrorAllowsStale(t *testing.T) {
	if !(&adapter.CatalogError{Code: adapter.CatalogFailTimeout}).AllowsStale() {
		t.Fatal("timeout error must allow stale cache retention")
	}
	if !(&adapter.CatalogError{Code: adapter.CatalogFailFailed}).AllowsStale() {
		t.Fatal("transient failed error must allow stale cache retention")
	}
	if (&adapter.CatalogError{Code: adapter.CatalogFailAuthRequired}).AllowsStale() {
		t.Fatal("auth_required must invalidate stale cache")
	}
	if (&adapter.CatalogError{Code: adapter.CatalogFailMissingExecutable}).AllowsStale() {
		t.Fatal("missing_executable must invalidate stale cache")
	}
}

func TestAntigravityUsageArgsComplianceAndQuotaErrorAllowsStale(t *testing.T) {
	canonical := adapter.AntigravityUsageArgs()
	if err := adapter.ValidateAntigravityUsageArgs(canonical); err != nil {
		t.Fatalf("canonical AntigravityUsageArgs failed validation: %v", err)
	}

	forbiddenCases := [][]string{
		{"-p", "/usage", "--output-format", "json"},
		{"--print", "/usage"},
		{"--prompt", "/usage"},
		{"usage", "--json", "-p"},
		{"-p=/usage"},
	}
	for _, args := range forbiddenCases {
		err := adapter.ValidateAntigravityUsageArgs(args)
		if err == nil {
			t.Fatalf("expected error for forbidden usage args %v, got nil", args)
		}
		var rpcErr *protocol.RPCError
		if !errors.As(err, &rpcErr) || rpcErr.ErrorCode != protocol.ErrAntigravityPrintBlocked {
			t.Fatalf("expected ErrAntigravityPrintBlocked for %v, got %v", args, err)
		}
	}

	invalidCases := [][]string{
		{},
		{"usage"},
		{"usage", "--json", "--extra"},
		{"acp", "--stdio", "--disable-telemetry"},
	}
	for _, args := range invalidCases {
		if err := adapter.ValidateAntigravityUsageArgs(args); err == nil {
			t.Fatalf("expected validation error for non-canonical usage args %v", args)
		}
	}

	if !(&adapter.QuotaError{Code: adapter.QuotaFailTimeout}).AllowsStale() {
		t.Fatal("quota timeout must allow stale retention")
	}
	if !(&adapter.QuotaError{Code: adapter.QuotaFailTransient}).AllowsStale() {
		t.Fatal("quota transient failure must allow stale retention")
	}
	if !(&adapter.QuotaError{Code: adapter.QuotaFailFailed}).AllowsStale() {
		t.Fatal("quota generic failure must allow stale retention")
	}
	if (&adapter.QuotaError{Code: adapter.QuotaFailAuthRequired}).AllowsStale() {
		t.Fatal("quota auth_required must invalidate stale cache")
	}
	if (&adapter.QuotaError{Code: adapter.QuotaFailMissingExecutable}).AllowsStale() {
		t.Fatal("quota missing_executable must invalidate stale cache")
	}
	if (&adapter.QuotaError{Code: adapter.QuotaFailUnsupported}).AllowsStale() {
		t.Fatal("quota unsupported must invalidate stale cache")
	}
}

func TestCloneAndMergeSlashCommands(t *testing.T) {
	if got := adapter.CloneSlashCommands(nil); got != nil {
		t.Fatalf("CloneSlashCommands(nil) = %v, want nil", got)
	}

	orig := []protocol.SlashCommand{
		{Name: "plan", Description: "Draft a plan", InputHint: "<goal>", Source: "agent"},
	}
	cloned := adapter.CloneSlashCommands(orig)
	cloned[0].Description = "mutated"
	if orig[0].Description != "Draft a plan" {
		t.Fatalf("CloneSlashCommands aliased original slice: %+v", orig)
	}

	merged := adapter.MergeSlashCommands(
		[]protocol.SlashCommand{
			{Name: "   "},
			{Name: "///"},
			{Name: "/Review", Description: "Agent native review", InputHint: "[ref]", Source: "agent"},
			{Name: "compact", Description: "", Source: "agent"},
		},
		[]protocol.SlashCommand{
			{Name: "review", Description: "Fallback skill review", InputHint: "<ignored>", Source: "skill"},
			{Name: "/COMPACT", Description: "Enriched summary description", InputHint: "[mode]", Source: "skill"},
			{Name: "/plan", Description: "Plan steps", Source: "skill"},
		},
	)

	if len(merged) != 3 {
		t.Fatalf("MergeSlashCommands len = %d, want 3: %+v", len(merged), merged)
	}
	// First occurrence preserved in order, leading '/' stripped, rich fields preserved.
	if merged[0].Name != "Review" || merged[0].Description != "Agent native review" || merged[0].InputHint != "[ref]" || merged[0].Source != "agent" {
		t.Fatalf("merged[0] mismatch: %+v", merged[0])
	}
	// Empty description/hint enriched from duplicate without changing first-seen name/source/order.
	if merged[1].Name != "compact" || merged[1].Description != "Enriched summary description" || merged[1].InputHint != "[mode]" || merged[1].Source != "agent" {
		t.Fatalf("merged[1] mismatch: %+v", merged[1])
	}
	if merged[2].Name != "plan" || merged[2].Description != "Plan steps" || merged[2].Source != "skill" {
		t.Fatalf("merged[2] mismatch: %+v", merged[2])
	}
}

func TestScanWorkspaceSkillsPriorityFrontmatterAndLimits(t *testing.T) {
	writeSkill := func(root, relDir, body string) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(relDir), "SKILL.md")
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", full, err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatalf("write %s: %v", full, err)
		}
	}

	cwd := t.TempDir()
	extraDir := filepath.Join(t.TempDir(), "global-skills")
	missingDir := filepath.Join(t.TempDir(), "does-not-exist")

	// 1. Priority override across .omp/skills > .agents/skills > .claude/skills > extraDir.
	writeSkill(cwd, ".omp/skills/shared", "---\r\nname: \"/shared-skill\"\r\ndescription: >-\r\n  Priority from OMP\r\n  multiline summary.\r\nmetadata:\r\n  name: nested-should-ignore\r\n  description: nested-desc\r\n---\r\n# Body\r\n")
	writeSkill(cwd, ".agents/skills/shared", "---\nname: shared-skill\ndescription: Lower priority from agents\n---\n")
	writeSkill(cwd, ".agents/skills/agents-only", "---\nname: 'agents-only'\ndescription: 'Single quoted with ''escaped'' quote'\n---\n")
	// Fallback to directory basename when SKILL.md has no frontmatter.
	writeSkill(cwd, ".claude/skills/fallback-dir-name", "# Plain Markdown Skill\nNo YAML frontmatter here.\n")
	// Directory without SKILL.md must be ignored silently.
	if err := os.MkdirAll(filepath.Join(cwd, ".claude", "skills", "empty-skill-dir"), 0o755); err != nil {
		t.Fatalf("mkdir empty-skill-dir: %v", err)
	}
	// Extra dir skill with long CJK description (>160 runes) and >16KB body.
	longDesc := strings.Repeat("中文描述测试", 40) // 240 runes
	hugeBody := strings.Repeat("A", 20*1024)
	writeSkill(extraDir, "global-long", fmt.Sprintf("\uFEFF---\nname: global-long\ndescription: %s\n---\n%s\n", longDesc, hugeBody))

	skills := adapter.ScanWorkspaceSkills(cwd, missingDir, extraDir)
	if len(skills) != 4 {
		t.Fatalf("ScanWorkspaceSkills len = %d, want 4: %+v", len(skills), skills)
	}

	if skills[0].Name != "shared-skill" || skills[0].Description != "Priority from OMP multiline summary." || skills[0].Source != "skill" {
		t.Fatalf("skills[0] mismatch: %+v", skills[0])
	}
	if skills[1].Name != "agents-only" || skills[1].Description != "Single quoted with 'escaped' quote" || skills[1].Source != "skill" {
		t.Fatalf("skills[1] mismatch: %+v", skills[1])
	}
	if skills[2].Name != "fallback-dir-name" || skills[2].Description != "" || skills[2].Source != "skill" {
		t.Fatalf("skills[2] mismatch: %+v", skills[2])
	}
	if skills[3].Name != "global-long" || skills[3].Source != "skill" {
		t.Fatalf("skills[3] mismatch: %+v", skills[3])
	}
	if gotRunes := utf8.RuneCountInString(skills[3].Description); gotRunes > 160 || gotRunes == 0 {
		t.Fatalf("skills[3].Description rune count = %d, want 1..160 (desc=%q)", gotRunes, skills[3].Description)
	}

	// Verify 200-skill hard cap.
	capDir := t.TempDir()
	for i := 0; i < 210; i++ {
		writeSkill(capDir, fmt.Sprintf("skill-%03d", i), fmt.Sprintf("---\nname: skill-%03d\ndescription: skill %d\n---\n", i, i))
	}
	capped := adapter.ScanWorkspaceSkills("", capDir)
	if len(capped) != 200 {
		t.Fatalf("ScanWorkspaceSkills cap len = %d, want 200", len(capped))
	}
}
