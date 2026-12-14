package protocol

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRoleValidationAndDefaults(t *testing.T) {
	builtins := BuiltinRoleNames()
	if len(builtins) != 4 || builtins[0] != BuiltinRoleDefault || builtins[1] != BuiltinRoleTask || builtins[2] != BuiltinRoleReview || builtins[3] != BuiltinRolePlan {
		t.Fatalf("unexpected builtin roles: %v", builtins)
	}

	if CanonicalRoleName("fast") != BuiltinRoleTask || CanonicalRoleName("TASK") != BuiltinRoleTask {
		t.Fatalf("expected legacy fast alias to canonicalize to task")
	}
	if !IsBuiltinRole(BuiltinRoleTask) || !IsBuiltinRole("fast") {
		t.Fatalf("expected task and legacy fast alias to be recognized as built-in")
	}

	if DefaultRoleEphemeral(BuiltinRoleDefault) {
		t.Fatalf("default role must not be ephemeral by default")
	}
	if DefaultRoleEphemeral(BuiltinRolePlan) {
		t.Fatalf("plan role must not be ephemeral by default")
	}
	if !DefaultRoleEphemeral(BuiltinRoleTask) || !DefaultRoleEphemeral("fast") || !DefaultRoleEphemeral(BuiltinRoleReview) || !DefaultRoleEphemeral("custom_worker") {
		t.Fatalf("task, review, and custom roles should default to ephemeral")
	}
	if DefaultRoleAccessMode(BuiltinRoleReview) != AccessPlan || DefaultRoleAccessMode(BuiltinRolePlan) != AccessPlan {
		t.Fatalf("review and plan roles should default to AccessPlan")
	}
	if DefaultRoleAccessMode(BuiltinRoleTask) != "" {
		t.Fatalf("task role should inherit caller access mode by default")
	}

	if err := ValidateRoleName("task"); err != nil {
		t.Fatalf("expected valid role name: %v", err)
	}
	if err := ValidateRoleName("sub_worker-2"); err != nil {
		t.Fatalf("expected valid custom role name: %v", err)
	}
	for _, bad := range []string{"", "-bad", "_bad", "bad space", "bad/slash", strings.Repeat("a", MaxRoleNameLen+1)} {
		if err := ValidateRoleName(bad); err == nil {
			t.Fatalf("expected error for invalid role name %q", bad)
		}
	}

	// Builtin role can be empty (unconfigured slot).
	emptyBuiltin := ModelRoleConfig{}
	if err := emptyBuiltin.Validate(BuiltinRoleTask); err != nil {
		t.Fatalf("empty builtin role should validate: %v", err)
	}
	// Custom role must specify a structured harness.
	if err := emptyBuiltin.Validate("my-worker"); err == nil {
		t.Fatalf("empty custom role should fail validation")
	}
	// PTY harness is forbidden.
	ptyRole := ModelRoleConfig{Harness: HarnessPTY}
	if err := ptyRole.Validate(BuiltinRoleTask); err == nil {
		t.Fatalf("pty harness should fail role validation")
	}

	// Legacy "fast" map migration yields "task", and explicit "task" takes precedence.
	migrated := NormalizeRoleConfigMap(map[string]ModelRoleConfig{
		"fast": {Harness: HarnessOMP, Model: "deepseek-chat"},
	})
	if migrated[BuiltinRoleTask].Model != "deepseek-chat" || migrated["fast"].HasTarget() {
		t.Fatalf("expected legacy fast to migrate to task, got %+v", migrated)
	}
	precedence := NormalizeRoleConfigMap(map[string]ModelRoleConfig{
		"fast": {Harness: HarnessOMP, Model: "legacy-model"},
		"task": {Harness: HarnessDroid, Model: "new-task-model"},
	})
	if precedence[BuiltinRoleTask].Model != "new-task-model" || len(precedence) != 1 {
		t.Fatalf("expected explicit task to win over legacy fast, got %+v", precedence)
	}
}

func TestWorkLogSubagentRunMetaRoundTrip(t *testing.T) {
	wl := WorkLogPayload{
		EntryID: "peer_spawn_sess_child_1",
		Kind:    "subagent",
		Title:   "Format helper files",
		Status:  "done",
		Subagent: &SubagentRunMeta{
			ChildSessionID:  "sess_child_1",
			Role:            BuiltinRoleTask,
			Harness:         HarnessOMP,
			Model:           "deepseek/deepseek-chat",
			ReasoningEffort: "low",
			Ephemeral:       true,
			Prompt:          "Update doc comments",
			FinalReply:      "Updated 3 files.",
			DurationMs:      3200,
			ActiveStreamMs:  1200,
			TTFTMs:          450,
			TokensPerSec:    82.5,
			Usage: &TokenUsage{
				InputTokens:  1200,
				OutputTokens: 320,
				CachedTokens: 800,
				CostUSD:      0.0012,
				CostSource:   "estimated",
			},
		},
	}

	raw, err := json.Marshal(wl)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var decoded WorkLogPayload
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if decoded.Subagent == nil || decoded.Subagent.ChildSessionID != "sess_child_1" || decoded.Subagent.Harness != HarnessOMP {
		t.Fatalf("unexpected decoded subagent meta: %+v", decoded.Subagent)
	}
	if decoded.Subagent.Usage == nil || decoded.Subagent.Usage.CostUSD != 0.0012 || decoded.Subagent.TokensPerSec != 82.5 {
		t.Fatalf("unexpected decoded usage/speed: %+v", decoded.Subagent)
	}
}
