package store_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestReplayEventsSkipsArchivedHistoryOnHostReplayPreservesIncrementalAndSessionReplay(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "replay_arch.sqlite"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	now := time.Now().UTC()
	proj := protocol.Project{
		ID:            "proj-ra",
		HostID:        "host-local",
		Name:          "skein",
		RootPath:      "/repo/skein",
		DefaultBranch: "main",
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := st.UpsertProject(ctx, proj); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}

	activeSess := protocol.Session{
		ID:        "sess-active",
		ProjectID: proj.ID,
		HostID:    "host-local",
		Title:     "Active",
		Harness:   protocol.HarnessAntigravity,
		Status:    protocol.SessionIdle,
		CreatedAt: now,
		UpdatedAt: now,
	}
	archSess := protocol.Session{
		ID:        "sess-archived",
		ProjectID: proj.ID,
		HostID:    "host-local",
		Title:     "Archived",
		Harness:   protocol.HarnessAntigravity,
		Status:    protocol.SessionIdle,
		CreatedAt: now,
		UpdatedAt: now,
	}
	for _, s := range []protocol.Session{activeSess, archSess} {
		if err := st.CreateSession(ctx, s); err != nil {
			t.Fatalf("CreateSession(%s): %v", s.ID, err)
		}
	}

	if _, err := st.AppendEvent(ctx, activeSess.ID, "t-act", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "m-act",
		Role:      protocol.RoleAssistant,
		Delta:     "active message",
	}); err != nil {
		t.Fatalf("AppendEvent active: %v", err)
	}
	evArchTool, err := st.AppendEvent(ctx, archSess.ID, "t-arch", protocol.EventToolCallUpdated, protocol.ToolCallUpdatePayload{
		ToolCallID:  "tc-arch",
		Status:      "done",
		OutputDelta: "large archived tool output",
	})
	if err != nil {
		t.Fatalf("AppendEvent archived tool: %v", err)
	}
	if err := st.ArchiveSession(ctx, archSess.ID, true); err != nil {
		t.Fatalf("ArchiveSession: %v", err)
	}
	archUpdated := archSess
	archUpdated.Archived = true
	if _, err := st.AppendEvent(ctx, archSess.ID, "", protocol.EventSessionUpdated, archUpdated); err != nil {
		t.Fatalf("AppendEvent archived session.updated: %v", err)
	}

	// 1. Cold host-level replay (SessionID == "", AfterSeq == 0) must exclude archived session events.
	cold, err := st.ReplayEvents(ctx, protocol.ReplayEventsParams{AfterSeq: 0, Limit: 100})
	if err != nil {
		t.Fatalf("ReplayEvents(cold): %v", err)
	}
	for _, ev := range cold.Events {
		if ev.SessionID == archSess.ID {
			t.Fatalf("cold host replay must skip archived session events, got %+v", ev)
		}
	}
	if len(cold.Events) != 1 || cold.Events[0].SessionID != activeSess.ID {
		t.Fatalf("expected only active session event in cold replay, got %+v", cold.Events)
	}

	// 2. Incremental host-level replay (AfterSeq > 0) skips archived tool/history bloat but
	// still delivers session.updated so connected clients evict newly archived threads.
	inc, err := st.ReplayEvents(ctx, protocol.ReplayEventsParams{AfterSeq: 1, Limit: 100})
	if err != nil {
		t.Fatalf("ReplayEvents(incremental): %v", err)
	}
	var sawArchLifecycle bool
	for _, ev := range inc.Events {
		if ev.SessionID == archSess.ID {
			if ev.Type == protocol.EventToolCallUpdated {
				t.Fatalf("incremental host replay must skip archived tool.updated bloat, got %+v", ev)
			}
			if ev.Type == protocol.EventSessionUpdated {
				sawArchLifecycle = true
			}
		}
	}
	if !sawArchLifecycle {
		t.Fatalf("expected incremental host replay to preserve archived session.updated lifecycle event, got %+v", inc.Events)
	}

	// 3. Explicit per-session replay (SessionID == archSess.ID) still returns full archived history.
	perSess, err := st.ReplayEvents(ctx, protocol.ReplayEventsParams{SessionID: archSess.ID, AfterSeq: 0, Limit: 100})
	if err != nil {
		t.Fatalf("ReplayEvents(per-session): %v", err)
	}
	var sawTool bool
	for _, ev := range perSess.Events {
		if ev.Seq == evArchTool.Seq && ev.Type == protocol.EventToolCallUpdated {
			sawTool = true
		}
	}
	if !sawTool {
		t.Fatalf("expected explicit per-session replay of archived session to return full history, got %+v", perSess.Events)
	}
}
