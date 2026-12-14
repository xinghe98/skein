package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xinghe98/skein/pkg/protocol"
)

func TestRolesConfigParsingNormalizationAndLegacyReconciliation(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, ConfigFileName)
	raw := `
default_harness = "codex"
default_model = "gpt-5.3-codex"
default_effort = "high"

[roles.fast]
harness = "OMP"
model = "deepseek/deepseek-chat"
effort = "LOW"
when = "Simple repetitive edits and boilerplate"
ephemeral = true
fallback = [
  { harness = "agy", model = "gemini-3-flash", effort = "low" }
]

[roles.review]
harness = "codex"
model = "gpt-5.3-codex"
access_mode = "plan"
when = "Independent code review"
`
	if err := os.WriteFile(cfgPath, []byte(raw), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	mgr, diags, err := NewManager(dir)
	if err != nil || len(diags) > 0 {
		t.Fatalf("NewManager failed: err=%v diags=%+v", err, diags)
	}

	cfg := mgr.Current().Config
	protoRoles := cfg.ToProtocolRoles()

	def, ok := protoRoles[protocol.BuiltinRoleDefault]
	if !ok || def.Harness != protocol.HarnessCodex || def.Model != "gpt-5.3-codex" || def.Effort != "high" {
		t.Fatalf("expected legacy default_* synthesized into roles.default, got %+v (ok=%v)", def, ok)
	}

	fast, ok := protoRoles[protocol.BuiltinRoleFast]
	if !ok || fast.Harness != protocol.HarnessOMP || fast.Model != "deepseek/deepseek-chat" || fast.Effort != "low" {
		t.Fatalf("unexpected fast role: %+v", fast)
	}
	if !fast.EffectiveEphemeral(protocol.BuiltinRoleFast) || len(fast.Fallback) != 1 || fast.Fallback[0].Harness != protocol.HarnessAntigravity {
		t.Fatalf("unexpected fast role fallback/ephemeral: %+v", fast)
	}

	rev, ok := protoRoles[protocol.BuiltinRoleReview]
	if !ok || rev.EffectiveAccessMode(protocol.BuiltinRoleReview) != protocol.AccessPlan {
		t.Fatalf("unexpected review role: %+v", rev)
	}
}

func TestRolesConfigRejectsInvalidHarnessAndRoleName(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, ConfigFileName)
	raw := `
[roles.fast]
harness = "pty"
model = "bash"
`
	if err := os.WriteFile(cfgPath, []byte(raw), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	_, diags, err := NewManager(dir)
	if err == nil || len(diags) == 0 {
		t.Fatalf("expected validation error for pty harness in role, got err=%v diags=%+v", err, diags)
	}
	if !strings.Contains(diags[0].Message, "roles.fast.harness") {
		t.Fatalf("expected diagnostic mentioning roles.fast.harness, got %+v", diags[0])
	}
}
