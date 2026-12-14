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

[roles.task]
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

	taskRole, ok := protoRoles[protocol.BuiltinRoleTask]
	if !ok || taskRole.Harness != protocol.HarnessOMP || taskRole.Model != "deepseek/deepseek-chat" || taskRole.Effort != "low" {
		t.Fatalf("unexpected task role: %+v", taskRole)
	}
	if !taskRole.EffectiveEphemeral(protocol.BuiltinRoleTask) || len(taskRole.Fallback) != 1 || taskRole.Fallback[0].Harness != protocol.HarnessAntigravity {
		t.Fatalf("unexpected task role fallback/ephemeral: %+v", taskRole)
	}

	// Verify legacy [roles.fast] in existing config.toml migrates seamlessly to BuiltinRoleTask.
	legacyDir := t.TempDir()
	legacyRaw := `
[roles.fast]
harness = "droid"
model = "deepseek-v4.1-flash-1017"
`
	if err := os.WriteFile(filepath.Join(legacyDir, ConfigFileName), []byte(legacyRaw), 0o600); err != nil {
		t.Fatalf("write legacy config: %v", err)
	}
	legacyMgr, legacyDiags, legacyErr := NewManager(legacyDir)
	if legacyErr != nil || len(legacyDiags) > 0 {
		t.Fatalf("NewManager legacy fast failed: err=%v diags=%+v", legacyErr, legacyDiags)
	}
	legacyProto := legacyMgr.Current().Config.ToProtocolRoles()
	if got := legacyProto[protocol.BuiltinRoleTask]; got.Harness != protocol.HarnessDroid || got.Model != "deepseek-v4.1-flash-1017" {
		t.Fatalf("expected legacy [roles.fast] migrated to task, got %+v", legacyProto)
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
[roles.task]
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
	if !strings.Contains(diags[0].Message, "roles.task.harness") {
		t.Fatalf("expected diagnostic mentioning roles.task.harness, got %+v", diags[0])
	}
}
