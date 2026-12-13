package client

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

func mustEnvelope(
	t testing.TB,
	seq uint64,
	sid, turnID string,
	ts time.Time,
	typ protocol.EventType,
	payload any,
) protocol.EventEnvelope {
	t.Helper()
	ev, err := protocol.NewEventEnvelope(seq, seq, sid, turnID, ts, typ, payload)
	if err != nil {
		t.Fatalf("NewEventEnvelope(%s): %v", typ, err)
	}
	return *ev
}

func seedLongSessionPool(t testing.TB, numSessions, toolsPerSession, msgsPerSession int) (*Pool, uint64) {
	t.Helper()
	pool := NewPool(PoolOptions{DisableAutoReconnect: true})
	t0 := time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)

	if err := pool.AddHost(protocol.HostInfo{
		ID:            "host-local",
		Name:          "workstation",
		Mode:          protocol.TransportLocal,
		Address:       "ws://127.0.0.1:4190",
		ZeroTelemetry: true,
	}, "tok"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.AddHost(protocol.HostInfo{
		ID:            "host-ssh",
		Name:          "devbox",
		Mode:          protocol.TransportSSH,
		Address:       "ssh://devbox",
		ZeroTelemetry: true,
	}, "tok2"); err != nil {
		t.Fatalf("AddHost(ssh): %v", err)
	}

	var seq uint64
	apply := func(hostID, sid, turnID string, typ protocol.EventType, payload any) {
		seq++
		ev := mustEnvelope(t, seq, sid, turnID, t0.Add(time.Duration(seq)*time.Millisecond), typ, payload)
		pool.proj.applyEvent(hostID, ev)
	}

	pool.mu.Lock()
	pool.proj.projects["proj-a"] = protocol.Project{
		ID:            "proj-a",
		HostID:        "host-local",
		Name:          "skein",
		RootPath:      "/repo/skein",
		DefaultBranch: "main",
	}
	pool.proj.projectHosts["proj-a"] = "host-local"
	pool.proj.projects["proj-b"] = protocol.Project{
		ID:            "proj-b",
		HostID:        "host-ssh",
		Name:          "api-srv",
		RootPath:      "/repo/api-srv",
		DefaultBranch: "main",
	}
	pool.proj.projectHosts["proj-b"] = "host-ssh"

	pool.proj.worktrees["proj-a"] = []protocol.WorktreeInfo{
		{ID: "wt-main", ProjectID: "proj-a", Name: "main", Path: "/repo/skein", Branch: "main", IsMain: true},
		{ID: "wt-feat", ProjectID: "proj-a", Name: "feat-perf", Path: "/repo/skein-wt", Branch: "feat/perf", IsMain: false},
	}
	pool.proj.worktrees["proj-b"] = []protocol.WorktreeInfo{
		{ID: "wt-api", ProjectID: "proj-b", Name: "main", Path: "/repo/api-srv", Branch: "main", IsMain: true},
	}

	files := make([]string, 1500)
	for i := range files {
		files[i] = fmt.Sprintf("internal/pkg%d/file_%04d.go", i%20, i)
	}
	pool.proj.SetWorktreeFiles("wt-main", files)
	pool.proj.SetWorktreeFiles("project:proj-a", []string{"README.md", files[0], "AGENTS.md"})

	patch := strings.Repeat("+func perfSample() int { return 42 }\n", 1500) // ~54 KiB
	diffFiles := []protocol.DiffFileStat{
		{Path: "internal/client/projection.go", Status: "modified", Additions: 120, Deletions: 30},
		{Path: "internal/client/pool.go", Status: "modified", Additions: 210, Deletions: 12},
	}

	for s := 0; s < numSessions; s++ {
		sid := fmt.Sprintf("sess-%02d", s)
		hostID := "host-local"
		projID := "proj-a"
		wtID := "wt-main"
		harness := protocol.HarnessCodex
		if s%3 == 1 {
			wtID = "wt-feat"
			harness = protocol.HarnessAntigravity
		} else if s%3 == 2 {
			hostID = "host-ssh"
			projID = "proj-b"
			wtID = "wt-api"
			harness = protocol.HarnessOMP
		}

		apply(hostID, sid, "", protocol.EventSessionCreated, protocol.Session{
			ID:         sid,
			ProjectID:  projID,
			WorktreeID: wtID,
			HostID:     hostID,
			Title:      fmt.Sprintf("Long Session %02d", s),
			Harness:    harness,
			Status:     protocol.SessionIdle,
			CreatedAt:  t0.Add(time.Duration(s) * time.Minute),
			UpdatedAt:  t0.Add(time.Duration(s) * time.Minute),
		})

		pool.proj.SetSessionCommands(sid, []protocol.SlashCommand{
			{Name: "plan", Description: "Create plan", Source: "builtin"},
			{Name: fmt.Sprintf("cmd-%02d", s), Description: "Session command", Source: "agent"},
		})

		for m := 0; m < msgsPerSession; m++ {
			tid := fmt.Sprintf("turn-%d", m)
			apply(hostID, sid, tid, protocol.EventTurnStarted, protocol.TurnStartedPayload{
				TurnID:  tid,
				Harness: harness,
				Prompt:  fmt.Sprintf("Step %d prompt for %s", m, sid),
			})
			if m == 0 {
				for tc := 0; tc < toolsPerSession; tc++ {
					tcID := fmt.Sprintf("tc-%02d-%03d", s, tc)
					kind := "read"
					name := "read_file"
					input := fmt.Sprintf(`{"path":"internal/file_%d.go"}`, tc)
					if tc%4 == 0 {
						kind = "command"
						name = "run_command"
						input = fmt.Sprintf(`{"command":"go test ./pkg_%d"}`, tc)
					} else if tc%4 == 1 {
						kind = "edit"
						name = "edit_file"
						input = fmt.Sprintf(`{"path":"internal/edited_%d.go"}`, tc)
					}
					apply(hostID, sid, tid, protocol.EventToolCallStarted, protocol.ToolCallPayload{
						ToolCallID: tcID,
						Name:       name,
						Kind:       kind,
						Input:      json.RawMessage(input),
						Locations:  []protocol.FileLocation{{Path: fmt.Sprintf("internal/edited_%d.go", tc), StartLine: 10}},
						Status:     "running",
					})
					apply(hostID, sid, tid, protocol.EventToolCallUpdated, protocol.ToolCallUpdatePayload{
						ToolCallID:  tcID,
						Status:      "done",
						OutputDelta: fmt.Sprintf("output for %s", tcID),
						Additions:   3,
						Deletions:   1,
					})
				}
			}
			apply(hostID, sid, tid, protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
				MessageID: fmt.Sprintf("msg-%d", m),
				Role:      protocol.RoleAssistant,
				Content:   fmt.Sprintf("Completed answer %d for %s with details.", m, sid),
			})
			apply(hostID, sid, tid, protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
				TurnID:     tid,
				StopReason: "end_turn",
				DurationMs: 1200,
			})
		}

		apply(hostID, sid, "", protocol.EventDiffUpdated, protocol.DiffUpdatedPayload{
			WorktreeID:     wtID,
			Patch:          patch,
			Files:          diffFiles,
			TotalAdditions: 330,
			TotalDeletions: 42,
		})
	}
	pool.mu.Unlock()
	return pool, seq
}

func TestPoolSnapshotDeltaCorrectnessAndIncrementalSkipping(t *testing.T) {
	pool, seq := seedLongSessionPool(t, 4, 8, 2)
	t0 := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)

	fullSnap := pool.Snapshot()
	deltaFirst, revs := pool.SnapshotDelta(nil)
	if !reflect.DeepEqual(fullSnap, deltaFirst) {
		t.Fatalf("SnapshotDelta(nil) must match Snapshot() identically")
	}
	if len(revs) != 4 {
		t.Fatalf("expected 4 session revs, got %d (%v)", len(revs), revs)
	}
	for sid, rev := range revs {
		if rev == 0 {
			t.Fatalf("expected session %q rev >= 1, got 0", sid)
		}
	}

	// Second SnapshotDelta with current revs should skip cloning all unchanged timelines & session diffs.
	deltaIdle, revsIdle := pool.SnapshotDelta(revs)
	if len(deltaIdle.Timelines) != 0 {
		t.Fatalf("expected 0 cloned timelines when nothing changed, got %d", len(deltaIdle.Timelines))
	}
	if len(deltaIdle.Diffs) != 0 {
		t.Fatalf("expected 0 cloned diffs when nothing changed, got %d", len(deltaIdle.Diffs))
	}
	if !reflect.DeepEqual(revs, revsIdle) {
		t.Fatalf("expected identical revs when nothing changed: %v vs %v", revs, revsIdle)
	}

	applyEv := func(sid, turnID string, typ protocol.EventType, payload any) {
		seq++
		ev := mustEnvelope(t, seq, sid, turnID, t0.Add(time.Duration(seq)*time.Millisecond), typ, payload)
		pool.mu.Lock()
		pool.proj.applyEvent("host-local", ev)
		pool.mu.Unlock()
	}

	// 1. Mutate message on sess-00 -> ONLY sess-00 timeline is included.
	applyEv("sess-00", "turn-live", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "msg-live",
		Role:      protocol.RoleAssistant,
		Delta:     "streaming chunk",
	})
	snap1, revs1 := pool.SnapshotDelta(revsIdle)
	if len(snap1.Timelines) != 1 || snap1.Timelines["sess-00"] == nil {
		t.Fatalf("expected only sess-00 timeline in delta, got keys=%v", mapKeys(snap1.Timelines))
	}
	if revs1["sess-00"] <= revsIdle["sess-00"] || revs1["sess-01"] != revsIdle["sess-01"] {
		t.Fatalf("unexpected rev transition: prev=%v next=%v", revsIdle, revs1)
	}

	// 2. Mutate tool call on sess-01 -> ONLY sess-01 timeline is included and ActivitySummary reflects it.
	applyEv("sess-01", "turn-0", protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "tc-new",
		Name:       "run_command",
		Kind:       "command",
		Input:      json.RawMessage(`{"command":"go test ./..."}`),
		Status:     "running",
	})
	snap2, revs2 := pool.SnapshotDelta(revs1)
	if len(snap2.Timelines) != 1 || snap2.Timelines["sess-01"] == nil {
		t.Fatalf("expected only sess-01 timeline in delta, got keys=%v", mapKeys(snap2.Timelines))
	}
	if snap2.Timelines["sess-01"].ActivitySummary == nil || snap2.Timelines["sess-01"].ActivitySummary.ActiveCommandCount != 1 {
		t.Fatalf("expected active command count = 1, got %+v", snap2.Timelines["sess-01"].ActivitySummary)
	}

	// 3. Mutate unread flag on sess-02 -> ONLY sess-02 is included.
	applyEv("sess-02", "", protocol.EventSessionUpdated, protocol.Session{
		ID:        "sess-02",
		ProjectID: "proj-b",
		Unread:    true,
	})
	snap3, revs3 := pool.SnapshotDelta(revs2)
	if len(snap3.Timelines) != 1 || snap3.Timelines["sess-02"] == nil {
		t.Fatalf("expected only sess-02 timeline in delta after unread mutation, got keys=%v", mapKeys(snap3.Timelines))
	}
	if !snap3.Sessions["sess-02"].Unread {
		t.Fatalf("expected sess-02 Unread=true in delta snapshot")
	}

	// 4. Mutate approval on sess-03 -> ONLY sess-03 is included.
	applyEv("sess-03", "turn-0", protocol.EventApprovalRequested, protocol.ApprovalRequest{
		ApprovalID: "appr-1",
		SessionID:  "sess-03",
		Kind:       protocol.ApprovalCommand,
		Command:    "rm -rf /tmp/test",
		CreatedAt:  t0.Add(time.Minute),
	})
	snap4, revs4 := pool.SnapshotDelta(revs3)
	if len(snap4.Timelines) != 1 || snap4.Timelines["sess-03"] == nil {
		t.Fatalf("expected only sess-03 timeline in delta after approval, got keys=%v", mapKeys(snap4.Timelines))
	}

	// 5. Worktree-scoped EventDiffUpdated (empty session ID) bumps ALL sessions sharing that worktree.
	// sess-00 and sess-03 both share wt-main.
	applyEv("", "", protocol.EventDiffUpdated, protocol.DiffUpdatedPayload{
		WorktreeID:     "wt-main",
		Patch:          "+updated\n",
		Files:          []protocol.DiffFileStat{{Path: "x.go", Additions: 1}},
		TotalAdditions: 1,
	})
	snap5, revs5 := pool.SnapshotDelta(revs4)
	if snap5.Timelines["sess-00"] == nil || snap5.Timelines["sess-03"] == nil {
		t.Fatalf("expected sess-00 and sess-03 bumped by wt-main diff update, got %v", mapKeys(snap5.Timelines))
	}
	if snap5.Timelines["sess-01"] != nil || snap5.Timelines["sess-02"] != nil {
		t.Fatalf("unexpected unrelated sessions in wt-main diff delta: %v", mapKeys(snap5.Timelines))
	}
	if _, ok := snap5.Diffs["wt-main"]; !ok {
		t.Fatalf("expected wt-main diff present in delta snapshot")
	}
	_ = revs5
}

func TestPoolScopedReadAPIsMatchFullSnapshot(t *testing.T) {
	pool, seq := seedLongSessionPool(t, 6, 6, 2)
	t0 := time.Date(2026, 12, 13, 11, 0, 0, 0, time.UTC)

	applyEv := func(hostID, sid, turnID string, typ protocol.EventType, payload any) {
		seq++
		ev := mustEnvelope(t, seq, sid, turnID, t0.Add(time.Duration(seq)*time.Millisecond), typ, payload)
		pool.mu.Lock()
		pool.proj.applyEvent(hostID, ev)
		pool.mu.Unlock()
	}

	// Make sess-00 explicitly running with an active tool & plan.
	applyEv("host-local", "sess-00", "turn-run", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  "turn-run",
		Harness: protocol.HarnessCodex,
		Prompt:  "run benchmarks",
	})
	applyEv("host-local", "sess-00", "turn-run", protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "tc-live-cmd",
		Name:       "run_command",
		Kind:       "command",
		Input:      json.RawMessage(`{"command":"go test -bench=."}`),
		Status:     "running",
	})
	applyEv("host-local", "sess-00", "", protocol.EventPlanUpdated, protocol.PlanUpdatedPayload{
		Steps: []protocol.PlanStep{
			{ID: "p1", Title: "Cache activity", Status: "done"},
			{ID: "p2", Title: "Add scoped reads", Status: "in_progress"},
		},
	})

	// Make sess-01 waiting for approval (command) + peer messages with reply chain.
	applyEv("host-local", "sess-01", "turn-0", protocol.EventApprovalRequested, protocol.ApprovalRequest{
		ApprovalID: "appr-cmd-1",
		SessionID:  "sess-01",
		Kind:       protocol.ApprovalCommand,
		Command:    "git push --force",
		CreatedAt:  t0.Add(2 * time.Minute),
	})
	applyEv("host-local", "sess-01", "", protocol.EventPeerMessage, protocol.PeerMessage{
		ID:            "pm-1",
		ProjectID:     "proj-a",
		FromSessionID: "sess-00",
		FromHarness:   protocol.HarnessCodex,
		FromBranch:    "main",
		ToSessionID:   "sess-01",
		Kind:          protocol.PeerMsgInfo,
		Body:          "Parent message body",
		DeliveredSeq:  seq + 1,
		CreatedAt:     t0.Add(3 * time.Minute),
	})
	applyEv("host-local", "sess-01", "", protocol.EventPeerMessage, protocol.PeerMessage{
		ID:            "pm-2",
		ProjectID:     "proj-a",
		FromSessionID: "sess-01",
		FromHarness:   protocol.HarnessAntigravity,
		FromBranch:    "feat/perf",
		ToSessionID:   "sess-00",
		ReplyToID:     "pm-1",
		Kind:          protocol.PeerMsgQuestion,
		Body:          "Reply message body",
		DeliveredSeq:  seq + 2,
		CreatedAt:     t0.Add(4 * time.Minute),
	})

	// Make sess-02 have a SessionError with LastError.
	applyEv("host-ssh", "sess-02", "turn-0", protocol.EventSessionError, protocol.SessionErrorPayload{
		Error:       protocol.RPCError{ErrorCode: protocol.ErrHarnessUnavailable, Message: "driver crashed"},
		Recoverable: false,
	})

	// Make sess-03 idle status yet actively streaming a message (effectively running!).
	applyEv("host-local", "sess-03", "turn-stream", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "msg-stream-only",
		Role:      protocol.RoleAssistant,
		Delta:     "partial output...",
	})
	pool.mu.Lock()
	s3 := pool.proj.sessions["sess-03"]
	s3.Status = protocol.SessionIdle
	pool.proj.sessions["sess-03"] = s3
	// Also add an unlinked default main-checkout session (WorktreeID == "") in proj-a
	// plus an orphan approval without a session record, peer presences & overlaps.
	pool.proj.upsertAuthoritativeSession(protocol.Session{
		ID:        "sess-main-empty-wt",
		ProjectID: "proj-a",
		HostID:    "host-local",
		Title:     "Main checkout implicit",
		Harness:   protocol.HarnessCodex,
		Status:    protocol.SessionRunning,
		CreatedAt: t0.Add(5 * time.Minute),
		UpdatedAt: t0.Add(5 * time.Minute),
	}, true)
	pool.proj.approvals["sess-orphan"] = []protocol.ApprovalRequest{
		{
			ApprovalID: "appr-orphan",
			SessionID:  "sess-orphan",
			Kind:       protocol.ApprovalQuestion,
			Title:      "Choose branch?",
			Questions:  []protocol.QuestionPrompt{{Header: "Branch", Question: "Which branch?"}},
			CreatedAt:  t0.Add(1 * time.Minute),
		},
	}
	pool.proj.setPeerPresences("proj-a", []protocol.PeerPresence{
		{SessionID: "sess-00", ProjectID: "proj-a", Branch: "main", ActiveTool: "go test"},
		{SessionID: "sess-01", ProjectID: "proj-a", Branch: "feat/perf"},
	})
	pool.proj.setPeerOverlaps("proj-a", []protocol.FileOverlap{
		{ProjectID: "proj-a", FilePath: "internal/client/pool.go", SessionIDs: []string{"sess-00", "sess-01"}},
	})
	pool.mu.Unlock()

	snap := pool.Snapshot()

	// 1. WorktreeFilesVersion & WorktreeFilesForKeys
	v0 := pool.WorktreeFilesVersion()
	if v0 == 0 {
		t.Fatal("expected non-zero WorktreeFilesVersion after seeding")
	}
	gotFiles := pool.WorktreeFilesForKeys("wt-main", "project:proj-a")
	wantSet := make(map[string]bool)
	for _, f := range snap.WorktreeFiles["wt-main"] {
		wantSet[f] = true
	}
	for _, f := range snap.WorktreeFiles["project:proj-a"] {
		wantSet[f] = true
	}
	if len(gotFiles) != len(wantSet) {
		t.Fatalf("WorktreeFilesForKeys len = %d, want %d", len(gotFiles), len(wantSet))
	}
	pool.mu.Lock()
	pool.proj.SetWorktreeFiles("wt-main", []string{"a.go", "b.go"})
	pool.mu.Unlock()
	if v1 := pool.WorktreeFilesVersion(); v1 <= v0 {
		t.Fatalf("expected WorktreeFilesVersion to advance: %d -> %d", v0, v1)
	}

	// 2. SessionCommands
	if got, want := pool.SessionCommands("sess-00"), snap.SessionCommands["sess-00"]; !reflect.DeepEqual(got, want) {
		t.Fatalf("SessionCommands mismatch:\ngot:  %+v\nwant: %+v", got, want)
	}
	if got := pool.SessionCommands("missing"); got != nil {
		t.Fatalf("expected nil commands for missing session, got %+v", got)
	}

	// 3. ProjectSessions
	projASess := pool.ProjectSessions("proj-a")
	wantProjA := make([]protocol.Session, 0)
	for _, s := range snap.Sessions {
		if s.ProjectID == "proj-a" {
			wantProjA = append(wantProjA, s)
		}
	}
	sortSessionsByUpdatedDesc(wantProjA)
	if !reflect.DeepEqual(projASess, wantProjA) {
		t.Fatalf("ProjectSessions(proj-a) mismatch:\ngot:  %+v\nwant: %+v", projASess, wantProjA)
	}

	// 4. WorktreeSessionCounts & ProjectWorktreeSessionCounts
	// wt-main is IsMain in proj-a: sess-00 (running), sess-03 (idle+streaming -> running), sess-main-empty-wt (empty WT -> running)
	wtTotal, wtRunning := pool.WorktreeSessionCounts("wt-main")
	if wtTotal != 3 || wtRunning != 3 {
		t.Fatalf("WorktreeSessionCounts(wt-main) = (%d, %d), want (3, 3)", wtTotal, wtRunning)
	}
	featTotal, featRunning := pool.WorktreeSessionCounts("wt-feat")
	// sess-01 (waiting_approval) and sess-04 (idle)
	if featTotal != 2 || featRunning != 0 {
		t.Fatalf("WorktreeSessionCounts(wt-feat) = (%d, %d), want (2, 0)", featTotal, featRunning)
	}
	pTotal, pRunning, hasSess := pool.ProjectWorktreeSessionCounts("proj-a", "")
	if !hasSess || pTotal != 3 || pRunning != 3 {
		t.Fatalf("ProjectWorktreeSessionCounts(proj-a, '') = (%d, %d, %v), want (3, 3, true)", pTotal, pRunning, hasSess)
	}

	// 5. AllApprovals
	if got, want := pool.AllApprovals(), snap.AllApprovals(); !reflect.DeepEqual(got, want) {
		t.Fatalf("AllApprovals mismatch:\ngot:  %+v\nwant: %+v", got, want)
	}

	// 6. SessionActivitySummary
	for sid := range snap.Sessions {
		got := pool.SessionActivitySummary(sid)
		want := ActivitySummary{}
		if tl := snap.Timelines[sid]; tl != nil && tl.ActivitySummary != nil {
			want = *tl.ActivitySummary
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("SessionActivitySummary(%q) mismatch:\ngot:  %+v\nwant: %+v", sid, got, want)
		}
	}

	// 7. BuildInterleavedTimeline
	for _, sid := range []string{"sess-00", "sess-01", "sess-02", "sess-03", "missing"} {
		got := pool.BuildInterleavedTimeline(sid)
		tl := snap.Timelines[sid]
		sess, hasSess := snap.Sessions[sid]
		var diffPtr *protocol.DiffUpdatedPayload
		if d, ok := snap.Diffs[sid]; ok {
			diffPtr = &d
		} else if hasSess && strings.TrimSpace(sess.WorktreeID) != "" {
			if d, ok := snap.DiffForWorktree(sess.WorktreeID); ok {
				diffPtr = &d
			}
		}
		want := BuildInterleavedTimeline(tl, sess.Harness, diffPtr, hasSess && sess.Status == protocol.SessionRunning)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("BuildInterleavedTimeline(%q) mismatch:\ngot:  %+v\nwant: %+v", sid, got, want)
		}
	}

	// 8. GroupedSessions across all 6 modes x 2 sort orders x queries
	for _, mode := range AllSidebarGroupModes() {
		for _, order := range AllSidebarSortOrders() {
			for _, query := range []string{"", "skein", "devbox", "codex", "01"} {
				got := pool.GroupedSessions(mode, order, query)
				want := GroupSessions(snap, mode, order, query)
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("GroupedSessions(%s, %s, %q) mismatch:\ngot:  %+v\nwant: %+v", mode, order, query, got, want)
				}
			}
		}
	}

	// 9. ComputeLiveActivityState
	if got, want := pool.ComputeLiveActivityState(), ComputeLiveActivityState(snap); !reflect.DeepEqual(got, want) {
		t.Fatalf("ComputeLiveActivityState mismatch:\ngot:  %+v\nwant: %+v", got, want)
	}

	// 10. BuildAttentionBuckets
	if got, want := pool.BuildAttentionBuckets(), BuildAttentionBuckets(snap); !reflect.DeepEqual(got, want) {
		t.Fatalf("BuildAttentionBuckets mismatch:\ngot:  %+v\nwant: %+v", got, want)
	}
}

func TestPoolActivitySummaryCacheHitAndInvalidation(t *testing.T) {
	pool := NewPool(PoolOptions{DisableAutoReconnect: true})
	t0 := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	const sid = "sess-cache"
	var seq uint64
	applyEv := func(typ protocol.EventType, payload any) {
		seq++
		ev := mustEnvelope(t, seq, sid, "turn-1", t0.Add(time.Duration(seq)*time.Millisecond), typ, payload)
		pool.mu.Lock()
		pool.proj.applyEvent("host-local", ev)
		pool.mu.Unlock()
	}

	applyEv(protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "tc-1",
		Name:       "run_command",
		Kind:       "command",
		Input:      json.RawMessage(`{"command":"go test ./..."}`),
		Status:     "running",
	})

	sum1 := pool.SessionActivitySummary(sid)
	if sum1.CommandCount != 1 || sum1.ActiveCommandCount != 1 || len(sum1.Items) != 1 {
		t.Fatalf("unexpected initial summary: %+v", sum1)
	}

	// Mutating returned summary must NOT pollute the internal cache.
	sum1.Items[0].Title = "MUTATED"
	sum1Again := pool.SessionActivitySummary(sid)
	if sum1Again.Items[0].Title == "MUTATED" {
		t.Fatalf("cache was mutated through returned ActivitySummary")
	}

	// Cache entry must exist at current activityRev.
	pool.mu.RLock()
	rev1 := pool.proj.activityRev[sid]
	pool.proj.activityCacheMu.Lock()
	cachedEntry, ok := pool.proj.activityCache[sid]
	pool.proj.activityCacheMu.Unlock()
	pool.mu.RUnlock()
	if !ok || cachedEntry.rev != rev1 {
		t.Fatalf("expected cache populated at rev %d, got ok=%v rev=%d", rev1, ok, cachedEntry.rev)
	}

	// EventToolCallUpdated must immediately invalidate and recompute.
	applyEv(protocol.EventToolCallUpdated, protocol.ToolCallUpdatePayload{
		ToolCallID:  "tc-1",
		Status:      "done",
		OutputDelta: "PASS",
	})
	sum2 := pool.SessionActivitySummary(sid)
	if sum2.ActiveCommandCount != 0 || sum2.Items[0].Status != "done" || sum2.Items[0].Output != "PASS" {
		t.Fatalf("summary did not invalidate on EventToolCallUpdated: %+v", sum2)
	}

	// EventWorkLogEntry must immediately invalidate and merge/add.
	applyEv(protocol.EventWorkLogEntry, protocol.WorkLogPayload{
		EntryID:   "wl-edit-1",
		Kind:      "edit",
		Title:     "Edit pool.go",
		FilePaths: []string{"internal/client/pool.go"},
		Status:    "done",
	})
	sum3 := pool.SessionActivitySummary(sid)
	if sum3.EditedFileCount != 1 || sum3.TotalCount != 2 {
		t.Fatalf("summary did not invalidate on EventWorkLogEntry: %+v", sum3)
	}
}

func TestReplayLongSession2000DeltasAnd100PeerMessages(t *testing.T) {
	t0 := time.Date(2026, 12, 13, 13, 0, 0, 0, time.UTC)
	const sid = "sess-long-replay"

	var expectedMsg strings.Builder
	var expectedThought strings.Builder
	events := make([]protocol.EventEnvelope, 0, 2650)
	var seq uint64
	addEv := func(turnID string, typ protocol.EventType, payload any) {
		seq++
		events = append(events, mustEnvelope(t, seq, sid, turnID, t0.Add(time.Duration(seq)*time.Millisecond), typ, payload))
	}

	addEv("", protocol.EventSessionCreated, protocol.Session{
		ID:        sid,
		ProjectID: "proj-a",
		HostID:    "host-local",
		Harness:   protocol.HarnessCodex,
		Status:    protocol.SessionIdle,
		CreatedAt: t0,
		UpdatedAt: t0,
	})
	addEv("turn-1", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  "turn-1",
		Harness: protocol.HarnessCodex,
		Prompt:  "Generate long response",
	})
	for i := 0; i < 500; i++ {
		chunk := fmt.Sprintf("thought-%04d ", i)
		expectedThought.WriteString(chunk)
		addEv("turn-1", protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
			ThoughtID: "th-1",
			Delta:     chunk,
			Completed: i == 499,
		})
	}
	for i := 0; i < 2000; i++ {
		chunk := fmt.Sprintf("delta-%04d ", i)
		expectedMsg.WriteString(chunk)
		addEv("turn-1", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "msg-shared",
			Role:      protocol.RoleAssistant,
			Delta:     chunk,
		})
	}
	// Complete with empty payload content so buffered deltas must be preserved!
	addEv("turn-1", protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "msg-shared",
		Role:      protocol.RoleAssistant,
		Content:   "",
	})
	addEv("turn-1", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "turn-1",
		StopReason: "end_turn",
		DurationMs: 3000,
	})

	// Second turn reusing raw MessageID "msg-shared" tests reverse-scan turn scoping!
	addEv("turn-2", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  "turn-2",
		Harness: protocol.HarnessCodex,
		Prompt:  "Second turn",
	})
	addEv("turn-2", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "msg-shared",
		Role:      protocol.RoleAssistant,
		Delta:     "turn2-part1 ",
	})
	addEv("turn-2", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "msg-shared",
		Role:      protocol.RoleAssistant,
		Delta:     "turn2-part2",
	})
	addEv("turn-2", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "turn-2",
		StopReason: "end_turn",
	})

	// 100 chained peer messages where pm[i] replies to pm[i-1].
	for i := 0; i < 100; i++ {
		replyTo := ""
		if i > 0 {
			replyTo = fmt.Sprintf("peer-%03d", i-1)
		}
		addEv("", protocol.EventPeerMessage, protocol.PeerMessage{
			ID:            fmt.Sprintf("peer-%03d", i),
			ProjectID:     "proj-a",
			FromSessionID: fmt.Sprintf("peer-sess-%d", i%2),
			FromHarness:   protocol.HarnessOMP,
			FromBranch:    "feat/peer",
			ToSessionID:   sid,
			ReplyToID:     replyTo,
			Kind:          protocol.PeerMsgInfo,
			Body:          fmt.Sprintf("Peer note #%03d", i),
			DeliveredSeq:  seq + 1,
			CreatedAt:     t0.Add(time.Duration(10000+i) * time.Millisecond),
		})
	}

	// Verify BOTH batch history replay and live single-event streaming produce identical results.
	poolBatch := NewPool(PoolOptions{DisableAutoReconnect: true})
	poolBatch.mu.Lock()
	if !poolBatch.proj.applySessionHistoryEvents("host-local", sid, events) {
		t.Fatal("expected applySessionHistoryEvents to report changed=true")
	}
	poolBatch.mu.Unlock()

	poolLive := NewPool(PoolOptions{DisableAutoReconnect: true})
	poolLive.mu.Lock()
	for _, ev := range events {
		poolLive.proj.applyEvent("host-local", ev)
	}
	poolLive.mu.Unlock()

	for name, p := range map[string]*Pool{"batch": poolBatch, "live": poolLive} {
		snap := p.Snapshot()
		tl := snap.Timelines[sid]
		if tl == nil {
			t.Fatalf("%s: missing timeline", name)
		}
		if len(tl.Messages) != 4 {
			t.Fatalf("%s: expected 4 messages (2 user + 2 assistant), got %d", name, len(tl.Messages))
		}
		if tl.Messages[1].Content != expectedMsg.String() {
			t.Fatalf("%s: turn-1 content mismatch (len=%d want=%d)", name, len(tl.Messages[1].Content), expectedMsg.Len())
		}
		if tl.Messages[3].Content != "turn2-part1 turn2-part2" || tl.Messages[3].ID != "turn-2:msg-shared" {
			t.Fatalf("%s: turn-2 scoped message mismatch: id=%q content=%q", name, tl.Messages[3].ID, tl.Messages[3].Content)
		}
		if len(tl.Thoughts) != 1 || tl.Thoughts[0].Content != expectedThought.String() || !tl.Thoughts[0].Completed {
			t.Fatalf("%s: thought mismatch (len=%d completed=%v)", name, len(tl.Thoughts[0].Content), tl.Thoughts[0].Completed)
		}
		if len(tl.PeerMessages) != 100 {
			t.Fatalf("%s: expected 100 peer messages, got %d", name, len(tl.PeerMessages))
		}

		// Verify indexed peer reply context matches linear scan for all 100 messages.
		byID := IndexPeerMessagesByID(tl.PeerMessages)
		for _, pm := range tl.PeerMessages {
			gotCtx, gotOK := ResolvePeerReplyContextWithIndex(pm, byID, nil, nil)
			wantCtx, wantOK := ResolvePeerReplyContext(pm, tl.PeerMessages, nil, nil)
			if gotOK != wantOK || gotCtx != wantCtx {
				t.Fatalf("%s: reply context mismatch for %s: got=(%v,%+v) want=(%v,%+v)", name, pm.ID, gotOK, gotCtx, wantOK, wantCtx)
			}
		}

		// Verify BuildInterleavedTimeline populates all 99 reply previews in O(P).
		items := p.BuildInterleavedTimeline(sid)
		replyCount := 0
		for _, it := range items {
			if it.Kind == TimelineKindPeer && it.PeerReplyPreview != "" {
				replyCount++
			}
		}
		if replyCount != 99 {
			t.Fatalf("%s: expected 99 peer reply previews, got %d", name, replyCount)
		}
	}
}

func TestPoolConcurrentStreamingAndScopedReadsRace(t *testing.T) {
	pool, seq := seedLongSessionPool(t, 4, 15, 3)
	t0 := time.Date(2026, 12, 13, 14, 0, 0, 0, time.UTC)

	stop := make(chan struct{})
	var wg sync.WaitGroup

	// Writer goroutine streaming deltas, thoughts, tool calls, worklogs, diffs, approvals.
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 400; i++ {
			sid := fmt.Sprintf("sess-%02d", i%4)
			seq++
			ts := t0.Add(time.Duration(seq) * time.Millisecond)
			var ev protocol.EventEnvelope
			switch i % 5 {
			case 0:
				ev = mustEnvelope(t, seq, sid, "turn-race", ts, protocol.EventMessageDelta, protocol.MessageDeltaPayload{
					MessageID: "msg-race",
					Role:      protocol.RoleAssistant,
					Delta:     fmt.Sprintf("chunk-%d ", i),
				})
			case 1:
				ev = mustEnvelope(t, seq, sid, "turn-race", ts, protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
					ThoughtID: "th-race",
					Delta:     fmt.Sprintf("think-%d ", i),
				})
			case 2:
				ev = mustEnvelope(t, seq, sid, "turn-race", ts, protocol.EventToolCallStarted, protocol.ToolCallPayload{
					ToolCallID: fmt.Sprintf("tc-race-%d", i),
					Name:       "read_file",
					Kind:       "read",
					Input:      json.RawMessage(`{"path":"a.go"}`),
					Status:     "running",
				})
			case 3:
				ev = mustEnvelope(t, seq, sid, "turn-race", ts, protocol.EventToolCallUpdated, protocol.ToolCallUpdatePayload{
					ToolCallID:  fmt.Sprintf("tc-race-%d", i-1),
					Status:      "done",
					OutputDelta: "ok",
				})
			case 4:
				ev = mustEnvelope(t, seq, sid, "turn-race", ts, protocol.EventWorkLogEntry, protocol.WorkLogPayload{
					EntryID: fmt.Sprintf("wl-race-%d", i),
					Kind:    "search",
					Title:   "grep",
					Status:  "done",
				})
			}
			pool.mu.Lock()
			pool.proj.applyEvent("host-local", ev)
			pool.mu.Unlock()
		}
		close(stop)
	}()

	// 4 concurrent reader goroutines hammering full + delta + scoped APIs.
	for r := 0; r < 4; r++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			var revs map[string]uint64
			for {
				select {
				case <-stop:
					return
				default:
				}
				switch id {
				case 0:
					snap := pool.Snapshot()
					for _, tl := range snap.Timelines {
						for _, m := range tl.Messages {
							_ = len(m.Content)
						}
					}
				case 1:
					snap, nextRevs := pool.SnapshotDelta(revs)
					revs = nextRevs
					for _, tl := range snap.Timelines {
						for _, m := range tl.Messages {
							_ = len(m.Content)
						}
					}
				case 2:
					_ = pool.SessionActivitySummary("sess-00")
					_ = pool.BuildInterleavedTimeline("sess-01")
					_ = pool.AllApprovals()
				case 3:
					_ = pool.GroupedSessions(SidebarGroupAttention, SidebarSortUpdated, "")
					_ = pool.ComputeLiveActivityState()
					_ = pool.BuildAttentionBuckets()
					_ = pool.WorktreeFilesForKeys("wt-main", "project:proj-a")
					_, _ = pool.WorktreeSessionCounts("wt-main")
				}
			}
		}(r)
	}
	wg.Wait()
}

func mapKeys[K comparable, V any](m map[K]V) []K {
	out := make([]K, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// -----------------------------------------------------------------------------
// Benchmarks
// -----------------------------------------------------------------------------

func BenchmarkPoolSnapshotCachedActivity(b *testing.B) {
	pool, _ := seedLongSessionPool(b, 10, 100, 40)
	// Warm the lazy ActivitySummary cache once.
	_ = pool.Snapshot()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		snap := pool.Snapshot()
		if len(snap.Timelines) != 10 {
			b.Fatalf("unexpected timeline count: %d", len(snap.Timelines))
		}
	}
}

func BenchmarkPoolSnapshotDelta(b *testing.B) {
	pool, seq := seedLongSessionPool(b, 10, 100, 40)
	t0 := time.Date(2026, 12, 13, 15, 0, 0, 0, time.UTC)
	_, revs := pool.SnapshotDelta(nil)

	// Pre-build delta envelopes outside the timed section.
	deltas := make([]protocol.EventEnvelope, 64)
	for i := range deltas {
		seq++
		deltas[i] = mustEnvelope(b, seq, "sess-00", "turn-stream", t0.Add(time.Duration(seq)*time.Millisecond), protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "msg-bench",
			Role:      protocol.RoleAssistant,
			Delta:     "tok ",
		})
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ev := deltas[i%len(deltas)]
		ev.Seq = seq + uint64(i) + 1
		pool.mu.Lock()
		pool.proj.applyEvent("host-local", ev)
		pool.mu.Unlock()

		var snap StateSnapshot
		snap, revs = pool.SnapshotDelta(revs)
		if len(snap.Timelines) != 1 {
			b.Fatalf("expected 1 dirty timeline, got %d", len(snap.Timelines))
		}
	}
}

func BenchmarkPoolWorktreeFilesForKeys(b *testing.B) {
	pool, _ := seedLongSessionPool(b, 10, 100, 40)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		files := pool.WorktreeFilesForKeys("wt-main", "project:proj-a")
		if len(files) < 1500 {
			b.Fatalf("unexpected file count: %d", len(files))
		}
	}
}

func BenchmarkPoolScopedReads(b *testing.B) {
	pool, _ := seedLongSessionPool(b, 10, 100, 40)
	// Warm activity cache.
	_ = pool.SessionActivitySummary("sess-00")

	b.Run("SessionActivitySummary", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			sum := pool.SessionActivitySummary("sess-00")
			if sum.TotalCount != 100 {
				b.Fatalf("unexpected activity count: %d", sum.TotalCount)
			}
		}
	})
	b.Run("GroupedSessions", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			groups := pool.GroupedSessions(SidebarGroupAttention, SidebarSortUpdated, "")
			if len(groups) == 0 {
				b.Fatal("expected non-empty groups")
			}
		}
	})
	b.Run("ComputeLiveActivityState", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			_ = pool.ComputeLiveActivityState()
		}
	})
	b.Run("BuildAttentionBuckets", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			_ = pool.BuildAttentionBuckets()
		}
	})
	b.Run("AllApprovals", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			_ = pool.AllApprovals()
		}
	})
	b.Run("BuildInterleavedTimeline", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			items := pool.BuildInterleavedTimeline("sess-00")
			if len(items) == 0 {
				b.Fatal("expected timeline items")
			}
		}
	})
}

func BenchmarkReplayLongSession(b *testing.B) {
	t0 := time.Date(2026, 12, 13, 16, 0, 0, 0, time.UTC)
	const sid = "sess-replay-bench"

	events := make([]protocol.EventEnvelope, 0, 2305)
	var seq uint64
	addEv := func(turnID string, typ protocol.EventType, payload any) {
		seq++
		events = append(events, mustEnvelope(b, seq, sid, turnID, t0.Add(time.Duration(seq)*time.Millisecond), typ, payload))
	}
	addEv("", protocol.EventSessionCreated, protocol.Session{
		ID:        sid,
		ProjectID: "proj-a",
		HostID:    "host-local",
		Harness:   protocol.HarnessCodex,
		Status:    protocol.SessionIdle,
		CreatedAt: t0,
		UpdatedAt: t0,
	})
	addEv("turn-1", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  "turn-1",
		Harness: protocol.HarnessCodex,
		Prompt:  "Long streaming turn",
	})
	for i := 0; i < 2000; i++ {
		addEv("turn-1", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "msg-long",
			Role:      protocol.RoleAssistant,
			Delta:     "0123456789abcdef0123456789abcdef",
		})
	}
	for i := 0; i < 100; i++ {
		tcID := fmt.Sprintf("tc-%03d", i)
		addEv("turn-1", protocol.EventToolCallStarted, protocol.ToolCallPayload{
			ToolCallID: tcID,
			Name:       "read_file",
			Kind:       "read",
			Input:      json.RawMessage(`{"path":"internal/client/pool.go"}`),
			Status:     "running",
		})
		addEv("turn-1", protocol.EventToolCallUpdated, protocol.ToolCallUpdatePayload{
			ToolCallID:  tcID,
			Status:      "done",
			OutputDelta: "content",
		})
	}
	addEv("turn-1", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "turn-1",
		StopReason: "end_turn",
	})
	for i := 0; i < 100; i++ {
		replyTo := ""
		if i > 0 {
			replyTo = fmt.Sprintf("pm-%03d", i-1)
		}
		addEv("", protocol.EventPeerMessage, protocol.PeerMessage{
			ID:            fmt.Sprintf("pm-%03d", i),
			ProjectID:     "proj-a",
			FromSessionID: "peer-1",
			ToSessionID:   sid,
			ReplyToID:     replyTo,
			Kind:          protocol.PeerMsgInfo,
			Body:          fmt.Sprintf("Peer message %d", i),
			DeliveredSeq:  seq + 1,
			CreatedAt:     t0.Add(time.Duration(5000+i) * time.Millisecond),
		})
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		pool := NewPool(PoolOptions{DisableAutoReconnect: true})
		pool.mu.Lock()
		pool.proj.applySessionHistoryEvents("host-local", sid, events)
		pool.mu.Unlock()
		items := pool.BuildInterleavedTimeline(sid)
		if len(items) == 0 {
			b.Fatal("expected items")
		}
	}
}
