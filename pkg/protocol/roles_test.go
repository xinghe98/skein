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

func TestDelegatableRolesAndFormatRoleTargetSummary(t *testing.T) {
	roles := []ResolvedModelRole{
		{
			Name:            BuiltinRoleDefault,
			Builtin:         true,
			Configured:      true,
			Available:       true,
			EffectiveTarget: ModelRoleTarget{Harness: HarnessAntigravity, Model: "gemini-4-neon", Effort: "xhigh"},
		},
		{
			Name:            LegacyBuiltinRoleFast,
			Builtin:         true,
			Configured:      true,
			Available:       true,
			EffectiveTarget: ModelRoleTarget{Harness: HarnessDroid, Model: "deepseek-v4.1-flash-1017"},
		},
		{
			Name:            BuiltinRoleReview,
			Builtin:         true,
			Configured:      true,
			Available:       false,
			EffectiveTarget: ModelRoleTarget{Harness: HarnessCodex, Model: "gpt-5.3-codex", Effort: "medium"},
		},
		{
			Name:            "security_audit",
			Configured:      true,
			Available:       true,
			EffectiveTarget: ModelRoleTarget{Harness: HarnessCodex, Model: "gpt-5.3-codex", Effort: "high"},
		},
	}

	got := DelegatableRoles(roles)
	if len(got) != 2 {
		t.Fatalf("DelegatableRoles len = %d, want 2: %+v", len(got), got)
	}
	if got[0].Name != BuiltinRoleTask || got[1].Name != "security_audit" {
		t.Fatalf("unexpected delegatable roles: %+v", got)
	}
	if sum := FormatRoleTargetSummary(got[0].EffectiveTarget); sum != "droid/deepseek-v4.1-flash-1017" {
		t.Fatalf("FormatRoleTargetSummary(task) = %q", sum)
	}
	if sum := FormatRoleTargetSummary(got[1].EffectiveTarget); sum != "codex/gpt-5.3-codex · high" {
		t.Fatalf("FormatRoleTargetSummary(security_audit) = %q", sum)
	}
}

func TestParseDirectRoleDispatch(t *testing.T) {
	taskAtt := ContextAttachment{Kind: ContextAttachmentRole, Path: "task", Content: "droid/deepseek-v4.1-flash-1017"}
	reviewAtt := ContextAttachment{Kind: ContextAttachmentRole, Path: "review", Content: "codex/gpt-5.3-codex"}
	fileAtt := ContextAttachment{Kind: ContextAttachmentFile, Path: "internal/daemon/orchestrator.go"}

	cases := []struct {
		name        string
		prompt      string
		attachments []ContextAttachment
		wantOK      bool
		wantRole    string
		wantTask    string
	}{
		{
			name:        "simple leading @task",
			prompt:      "@task 去完成单测补充",
			attachments: []ContextAttachment{taskAtt},
			wantOK:      true,
			wantRole:    "task",
			wantTask:    "去完成单测补充",
		},
		{
			name:        "leading @fast alias with chinese colon",
			prompt:      "  @fast：检查下构建脚本",
			attachments: []ContextAttachment{taskAtt},
			wantOK:      true,
			wantRole:    "task",
			wantTask:    "检查下构建脚本",
		},
		{
			name:        "leading @task with file attachment only",
			prompt:      "@task",
			attachments: []ContextAttachment{taskAtt, fileAtt},
			wantOK:      true,
			wantRole:    "task",
			wantTask:    "",
		},
		{
			name:        "bare @task without task text or attachments rejected",
			prompt:      "@task",
			attachments: []ContextAttachment{taskAtt},
			wantOK:      false,
		},
		{
			name:        "embedded @task in prose stays parent orchestration",
			prompt:      "先理清方案，再交给 @task 写单测",
			attachments: []ContextAttachment{taskAtt},
			wantOK:      false,
		},
		{
			name:        "multi-role prompt stays parent orchestration",
			prompt:      "@task 写完后让 @review 审一下",
			attachments: []ContextAttachment{taskAtt, reviewAtt},
			wantOK:      false,
		},
		{
			name:        "path-like @task/foo.go rejected",
			prompt:      "@task/foo.go 改一下",
			attachments: []ContextAttachment{taskAtt},
			wantOK:      false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			role, task, ok := ParseDirectRoleDispatch(tc.prompt, tc.attachments)
			if ok != tc.wantOK || role != tc.wantRole || task != tc.wantTask {
				t.Fatalf("ParseDirectRoleDispatch(%q) = (%q, %q, %v), want (%q, %q, %v)",
					tc.prompt, role, task, ok, tc.wantRole, tc.wantTask, tc.wantOK)
			}
		})
	}
}
