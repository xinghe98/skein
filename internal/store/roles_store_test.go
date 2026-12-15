package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

func TestSessionRoleEphemeralAndLastTurnHarnessPersistence(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	proj := protocol.Project{
		ID:        "proj_roles",
		HostID:    "local",
		Name:      "skein",
		RootPath:  "/tmp/skein",
		CreatedAt: time.Now().UTC(),
		UpdatedAt: time.Now().UTC(),
	}
	if err := st.UpsertProject(ctx, proj); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}

	sess := protocol.Session{
		ID:         "sess_main",
		ProjectID:  proj.ID,
		HostID:     "local",
		Title:      "Main session",
		Harness:    protocol.HarnessCodex,
		Model:      "gpt-5.3-codex",
		AccessMode: protocol.AccessFullAuto,
		Status:     protocol.SessionIdle,
	}
	if err := st.CreateSession(ctx, sess); err != nil {
		t.Fatalf("CreateSession main: %v", err)
	}

	// Brand new session has empty LastTurnHarness.
	got, err := st.GetSession(ctx, sess.ID)
	if err != nil {
		t.Fatalf("GetSession: %v", err)
	}
	if got.LastTurnHarness != "" {
		t.Fatalf("expected empty LastTurnHarness before first turn, got %q", got.LastTurnHarness)
	}

	// Starting & completing a turn stamps LastTurnHarness = codex.
	if _, err := st.AppendEvent(ctx, sess.ID, "turn_1", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  "turn_1",
		Prompt:  "hello",
		Harness: protocol.HarnessCodex,
	}); err != nil {
		t.Fatalf("AppendEvent turn.started: %v", err)
	}
	if _, err := st.AppendEvent(ctx, sess.ID, "turn_1", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "turn_1",
		StopReason: "end_turn",
		Harness:    protocol.HarnessCodex,
	}); err != nil {
		t.Fatalf("AppendEvent turn.completed: %v", err)
	}

	// Switching session harness in-place (SetHarness -> UpdateSession) MUST NOT overwrite LastTurnHarness!
	got, err = st.GetSession(ctx, sess.ID)
	if err != nil {
		t.Fatalf("GetSession after turn: %v", err)
	}
	if got.LastTurnHarness != protocol.HarnessCodex {
		t.Fatalf("expected LastTurnHarness=codex, got %q", got.LastTurnHarness)
	}
	got.Harness = protocol.HarnessAntigravity
	got.LastTurnHarness = "" // simulate caller passing empty LastTurnHarness
	if err := st.UpdateSession(ctx, got); err != nil {
		t.Fatalf("UpdateSession switch harness: %v", err)
	}

	afterSwitch, err := st.GetSession(ctx, sess.ID)
	if err != nil {
		t.Fatalf("GetSession after switch: %v", err)
	}
	if afterSwitch.Harness != protocol.HarnessAntigravity {
		t.Fatalf("expected Harness=agy, got %q", afterSwitch.Harness)
	}
	if afterSwitch.LastTurnHarness != protocol.HarnessCodex {
		t.Fatalf("expected LastTurnHarness to stay codex until a turn runs on agy, got %q", afterSwitch.LastTurnHarness)
	}

	// Digest also exposes LastTurnHarness, Role, and Ephemeral.
	dig, err := st.GetSessionDigest(ctx, sess.ID)
	if err != nil {
		t.Fatalf("GetSessionDigest: %v", err)
	}
	if dig.LastTurnHarness != protocol.HarnessCodex {
		t.Fatalf("digest LastTurnHarness = %q, want codex", dig.LastTurnHarness)
	}

	// Starting next turn on agy updates LastTurnHarness -> agy.
	if _, err := st.AppendEvent(ctx, sess.ID, "turn_2", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  "turn_2",
		Prompt:  "next",
		Harness: protocol.HarnessAntigravity,
	}); err != nil {
		t.Fatalf("AppendEvent turn_2: %v", err)
	}
	afterTurn2, err := st.GetSession(ctx, sess.ID)
	if err != nil {
		t.Fatalf("GetSession after turn_2: %v", err)
	}
	if afterTurn2.LastTurnHarness != protocol.HarnessAntigravity {
		t.Fatalf("expected LastTurnHarness=agy after turn_2, got %q", afterTurn2.LastTurnHarness)
	}

	// Ephemeral child session persists Role & Ephemeral accurately.
	child := protocol.Session{
		ID:              "sess_child_task",
		ProjectID:       proj.ID,
		HostID:          "local",
		ParentSessionID: sess.ID,
		Role:            protocol.BuiltinRoleTask,
		Ephemeral:       true,
		Title:           "Cheap worker",
		Harness:         protocol.HarnessOMP,
		Model:           "deepseek/deepseek-chat",
		AccessMode:      protocol.AccessFullAuto,
		Status:          protocol.SessionRunning,
	}
	if err := st.CreateSession(ctx, child); err != nil {
		t.Fatalf("CreateSession child: %v", err)
	}
	gotChild, err := st.GetSession(ctx, child.ID)
	if err != nil {
		t.Fatalf("GetSession child: %v", err)
	}
	if gotChild.Role != protocol.BuiltinRoleTask || !gotChild.Ephemeral {
		t.Fatalf("expected Role=task Ephemeral=true, got Role=%q Ephemeral=%v", gotChild.Role, gotChild.Ephemeral)
	}
	childDig, err := st.GetSessionDigest(ctx, child.ID)
	if err != nil {
		t.Fatalf("GetSessionDigest child: %v", err)
	}
	if childDig.Role != protocol.BuiltinRoleTask || !childDig.Ephemeral {
		t.Fatalf("expected digest Role=task Ephemeral=true, got %+v", childDig)
	}

	// Parent session records all used harnesses across its turns (codex, agy) and spawned child (omp),
	// plus any cross-harness subagent worklog entries (droid).
	if _, err := st.AppendEvent(ctx, sess.ID, "turn_2", protocol.EventWorkLogEntry, protocol.WorkLogPayload{
		EntryID: "wl-subagent-droid",
		Kind:    "subagent",
		Title:   "Task worker",
		Status:  "running",
		Subagent: &protocol.SubagentRunMeta{
			Role:    protocol.BuiltinRoleTask,
			Harness: protocol.HarnessDroid,
		},
	}); err != nil {
		t.Fatalf("AppendEvent subagent worklog: %v", err)
	}
	parentAfterSub, err := st.GetSession(ctx, sess.ID)
	if err != nil {
		t.Fatalf("GetSession parent after subagent: %v", err)
	}
	wantUsed := []protocol.HarnessKind{
		protocol.HarnessCodex,
		protocol.HarnessAntigravity,
		protocol.HarnessOMP,
		protocol.HarnessDroid,
	}
	if len(parentAfterSub.UsedHarnesses) != len(wantUsed) {
		t.Fatalf("parent UsedHarnesses = %v, want %v", parentAfterSub.UsedHarnesses, wantUsed)
	}
	for i, w := range wantUsed {
		if parentAfterSub.UsedHarnesses[i] != w {
			t.Fatalf("parent UsedHarnesses[%d] = %q, want %q (all=%v)", i, parentAfterSub.UsedHarnesses[i], w, parentAfterSub.UsedHarnesses)
		}
	}
	parentDig, err := st.GetSessionDigest(ctx, sess.ID)
	if err != nil {
		t.Fatalf("GetSessionDigest parent: %v", err)
	}
	if len(parentDig.UsedHarnesses) != len(wantUsed) {
		t.Fatalf("parent digest UsedHarnesses = %v, want %v", parentDig.UsedHarnesses, wantUsed)
	}
}

func TestModelRolesStoreUpsertGetAndBackfill(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "state.db")
	st, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	if _, found, err := st.GetModelRoles(ctx, ""); err != nil || found {
		t.Fatalf("expected no initial stored roles, got found=%v err=%v", found, err)
	}

	epTrue := true
	roles := map[string]protocol.ModelRoleConfig{
		protocol.BuiltinRoleTask: {
			Harness:   protocol.HarnessOMP,
			Model:     "deepseek/deepseek-chat",
			Effort:    "low",
			When:      "Simple repetitive tasks",
			Ephemeral: &epTrue,
			Fallback: []protocol.ModelRoleTarget{
				{Harness: protocol.HarnessAntigravity, Model: "gemini-3-flash", Effort: "low"},
			},
		},
		"docs": {
			Harness:    protocol.HarnessOpenCode,
			Model:      "anthropic/claude-haiku-4-5",
			AccessMode: protocol.AccessAutoEdit,
			When:       "Documentation updates",
		},
	}
	if err := st.UpsertModelRoles(ctx, "", roles); err != nil {
		t.Fatalf("UpsertModelRoles: %v", err)
	}

	// Re-open DB to verify persistence across restarts.
	_ = st.Close()
	st, err = Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("re-Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	loaded, found, err := st.GetModelRoles(ctx, "")
	if err != nil || !found {
		t.Fatalf("GetModelRoles after reopen: found=%v err=%v", found, err)
	}
	if loaded[protocol.BuiltinRoleTask].Model != "deepseek/deepseek-chat" || len(loaded[protocol.BuiltinRoleTask].Fallback) != 1 {
		t.Fatalf("unexpected loaded task role: %+v", loaded[protocol.BuiltinRoleTask])
	}
	if loaded["docs"].Harness != protocol.HarnessOpenCode {
		t.Fatalf("unexpected loaded custom role: %+v", loaded["docs"])
	}

	// Legacy persisted "fast" key migrates transparently to "task" on GetModelRoles.
	if _, err := st.writeDB.ExecContext(ctx, `UPDATE model_roles_config SET roles_json = ? WHERE scope = ''`, `{"fast":{"harness":"droid","model":"deepseek-v4.1-flash-1017"}}`); err != nil {
		t.Fatalf("seed legacy fast row: %v", err)
	}
	migrated, found, err := st.GetModelRoles(ctx, "")
	if err != nil || !found {
		t.Fatalf("GetModelRoles legacy fast: found=%v err=%v", found, err)
	}
	if got := migrated[protocol.BuiltinRoleTask]; got.Harness != protocol.HarnessDroid || got.Model != "deepseek-v4.1-flash-1017" {
		t.Fatalf("expected legacy SQLite fast migrated to task, got %+v", migrated)
	}
	if _, stillFast := migrated["fast"]; stillFast {
		t.Fatalf("legacy fast key must not remain alongside task: %+v", migrated)
	}
}
