package gui

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/apps/desktop/locales"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestQuotaExhaustedErrorLocalizationBilingual(t *testing.T) {
	en := locales.In("en-US")
	zh := locales.In("zh-CN")

	cases := []struct {
		name   string
		rpcErr *protocol.RPCError
		wantEn string
		wantZh string
	}{
		{
			name: "canonical_err_quota_exhausted",
			rpcErr: protocol.NewRPCError(
				protocol.CodeRateLimited,
				protocol.ErrQuotaExhausted,
				"ACP prompt failed: Internal error: Agent turn ended: model_usage_exhausted",
				nil,
			),
			wantEn: en.ErrQuotaExhausted(),
			wantZh: zh.ErrQuotaExhausted(),
		},
		{
			name: "legacy_err_internal_model_usage_exhausted",
			rpcErr: protocol.NewRPCError(
				protocol.CodeInternalError,
				protocol.ErrInternal,
				"ACP prompt failed: Internal error: Agent turn ended: model_usage_exhausted",
				nil,
			),
			wantEn: en.ErrQuotaExhausted(),
			wantZh: zh.ErrQuotaExhausted(),
		},
		{
			name: "legacy_err_internal_quota_exceeded",
			rpcErr: protocol.NewRPCError(
				protocol.CodeInternalError,
				protocol.ErrInternal,
				"Upstream API returned 429: You exceeded your current quota",
				nil,
			),
			wantEn: en.ErrQuotaExhausted(),
			wantZh: zh.ErrQuotaExhausted(),
		},
		{
			name: "ordinary_internal_error_untouched",
			rpcErr: protocol.NewRPCError(
				protocol.CodeInternalError,
				protocol.ErrInternal,
				"unexpected disk I/O failure",
				nil,
			),
			wantEn: "unexpected disk I/O failure",
			wantZh: "unexpected disk I/O failure",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := localizeRPCErrorWith(en, tc.rpcErr); got != tc.wantEn {
				t.Fatalf("en-US localizeRPCErrorWith = %q, want %q", got, tc.wantEn)
			}
			if got := localizeRPCErrorWith(zh, tc.rpcErr); got != tc.wantZh {
				t.Fatalf("zh-CN localizeRPCErrorWith = %q, want %q", got, tc.wantZh)
			}
		})
	}
}

func TestOrphanedToolCallsDoNotTrapRunningOrBlockControls(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "zh-CN"})
	defer app.Close()

	now := time.Date(2026, 12, 18, 4, 0, 0, 0, time.UTC)

	quotaErr := &protocol.SessionErrorPayload{
		Recoverable: true,
		Error: *protocol.NewRPCError(
			protocol.CodeRateLimited,
			protocol.ErrQuotaExhausted,
			"ACP prompt failed: Internal error: Agent turn ended: model_usage_exhausted",
			nil,
		),
	}

	// 1. Orphaned running ask_question on SessionError (tool-only turn card).
	t.Run("session_error_tool_only_orphaned_ask_question", func(t *testing.T) {
		sess := protocol.Session{
			ID:      "sess-err-orphan",
			Harness: protocol.HarnessAntigravity,
			Model:   "gemini-4-neon",
			Status:  protocol.SessionError,
		}
		tl := &client.SessionTimeline{
			SessionID: sess.ID,
			Messages: []client.TimelineMessage{
				{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser, Content: "Review codebase", Timestamp: now},
			},
			ToolCalls: []client.ToolCallState{
				{
					ToolCallID: "tc-ask",
					Seq:        2,
					TurnID:     "t1",
					Name:       "ask_question",
					Kind:       "other",
					Status:     "running",
					Timestamp:  now.Add(time.Second),
				},
			},
			LastError: quotaErr,
		}
		msgs := app.buildTimelineFromSnapshot(sess, tl, protocol.DiffUpdatedPayload{})
		if len(msgs) != 2 {
			t.Fatalf("expected 2 timeline messages, got %d", len(msgs))
		}
		if !msgs[1].Done {
			t.Fatalf("orphaned tool-only card on SessionError must have Done=true, got Done=false")
		}

		th := app.activeThread()
		th.Status = protocol.SessionError
		th.LastError = quotaErr
		th.PendingApproval = nil
		th.Messages = msgs

		if app.isThreadRunning(th) {
			t.Fatal("SessionError thread with orphaned ask_question must NOT report isThreadRunning=true")
		}
		if reason := app.threadControlBlockedReason(th); reason != "" {
			t.Fatalf("SessionError thread must NOT block model/harness controls, got %q", reason)
		}
		live := app.resolveTimelineLiveStatus(th)
		if live.Active || live.Phase == client.TimelineLivePhaseRunningTool {
			t.Fatalf("SessionError with orphaned tool must NOT show active live status, got %+v", live)
		}

		app.closeModelPicker()
		app.openModelPicker()
		if !app.IsModelPickerOpen() {
			t.Fatal("openModelPicker() should succeed on SessionError thread with orphaned tool")
		}
		app.closeModelPicker()
	})

	// 2. Orphaned running ask_question attached to a completed assistant message on SessionIdle
	//    (e.g., legacy daemon that didn't close tools on turn error/cancel).
	t.Run("session_idle_attached_orphaned_tool_and_unkeyed_tool", func(t *testing.T) {
		sess := protocol.Session{
			ID:      "sess-idle-orphan",
			Harness: protocol.HarnessAntigravity,
			Model:   "gemini-4-neon",
			Status:  protocol.SessionIdle,
		}
		tl := &client.SessionTimeline{
			SessionID: sess.ID,
			Messages: []client.TimelineMessage{
				{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser, Content: "Inspect", Timestamp: now},
				{ID: "a1", Seq: 2, TurnID: "t1", Role: protocol.RoleAssistant, Content: "Partial reply", Streaming: false, Timestamp: now.Add(time.Second)},
			},
			ToolCalls: []client.ToolCallState{
				{
					ToolCallID: "tc-ask-attached",
					Seq:        3,
					TurnID:     "t1",
					Name:       "ask_question",
					Kind:       "other",
					Status:     "running",
					Timestamp:  now.Add(2 * time.Second),
				},
				{
					ToolCallID: "tc-ask-unkeyed",
					Seq:        4,
					TurnID:     "",
					Name:       "ask_question",
					Kind:       "other",
					Status:     "running",
					Timestamp:  now.Add(3 * time.Second),
				},
			},
		}
		msgs := app.buildTimelineFromSnapshot(sess, tl, protocol.DiffUpdatedPayload{})
		for _, m := range msgs {
			if m.Role == protocol.RoleAssistant && !m.Done {
				t.Fatalf("assistant msg %q on SessionIdle must have Done=true despite orphaned running tool", m.MsgKey)
			}
		}

		th := &threadItem{
			ID:       sess.ID,
			Status:   protocol.SessionIdle,
			Messages: msgs,
		}
		if app.isThreadRunning(th) {
			t.Fatal("SessionIdle with orphaned running tool must NOT report isThreadRunning=true")
		}
		if reason := app.threadControlBlockedReason(th); reason != "" {
			t.Fatalf("SessionIdle with orphaned tool must NOT block controls, got %q", reason)
		}
		live := app.resolveTimelineLiveStatus(th)
		if live.Active || live.Phase == client.TimelineLivePhaseRunningTool {
			t.Fatalf("SessionIdle with orphaned tool must NOT show RunningTool live status, got %+v", live)
		}
	})

	// 3. Quota error with stale non-Done message while non-running never traps isThreadRunningItem.
	t.Run("quota_error_overrides_stale_unfinished_message_when_not_running", func(t *testing.T) {
		th := &threadItem{
			ID:        "sess-stale-quota",
			Status:    protocol.SessionIdle,
			LastError: quotaErr,
			Messages: []*timelineMessage{
				{ID: 1, Role: protocol.RoleAssistant, Content: "stale", Done: false},
			},
		}
		if isThreadRunningItem(th) {
			t.Fatal("non-running thread with quota exhaustion LastError must never report running")
		}
	})

	// 4. Positive control: genuinely running session with active tool DOES keep Done=false & RunningTool.
	t.Run("session_running_active_tool_stays_running", func(t *testing.T) {
		sess := protocol.Session{
			ID:      "sess-active-tool",
			Harness: protocol.HarnessCodex,
			Model:   "gpt-5.3-codex",
			Status:  protocol.SessionRunning,
		}
		tl := &client.SessionTimeline{
			SessionID: sess.ID,
			Messages: []client.TimelineMessage{
				{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser, Content: "Run tool", Timestamp: now},
				{ID: "a1", Seq: 2, TurnID: "t1", Role: protocol.RoleAssistant, Content: "", Streaming: false, Timestamp: now.Add(time.Second)},
			},
			ToolCalls: []client.ToolCallState{
				{
					ToolCallID: "tc-live",
					Seq:        3,
					TurnID:     "t1",
					Name:       "mcp_build_artifact",
					Kind:       "mcp",
					Status:     "running",
					Timestamp:  now.Add(2 * time.Second),
				},
			},
		}
		msgs := app.buildTimelineFromSnapshot(sess, tl, protocol.DiffUpdatedPayload{})
		if len(msgs) != 2 || msgs[1].Done {
			t.Fatalf("running session with active tool should keep assistant msg Done=false, got %+v", msgs)
		}
		th := &threadItem{
			ID:       sess.ID,
			Status:   protocol.SessionRunning,
			Messages: msgs,
		}
		if !app.isThreadRunning(th) {
			t.Fatal("genuinely running session should report isThreadRunning=true")
		}
		live := app.resolveTimelineLiveStatus(th)
		if !live.Active || live.Phase != client.TimelineLivePhaseRunningTool {
			t.Fatalf("expected active RunningTool live status, got %+v", live)
		}
	})
}

type quotaRecoveryMockDaemon struct {
	mu                sync.Mutex
	hostID            string
	hostName          string
	projects          []protocol.Project
	worktrees         map[string][]protocol.WorktreeInfo
	sessions          []protocol.Session
	harnesses         []protocol.HarnessInfo
	legacySetModel    bool // if true, session.set_model returns {} without resetting SessionError
	seq               atomic.Uint64
	streams           []*ctxPipeStream
	setModelCalls     int
	setHarnessCalls   int
}

func (d *quotaRecoveryMockDaemon) Mode() protocol.TransportMode { return protocol.TransportLocal }

func (d *quotaRecoveryMockDaemon) Dial(_ context.Context, _ transport.EndpointConfig) (transport.Stream, error) {
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	cli := newCtxPipeStream(s2cR, c2sW)
	srv := newCtxPipeStream(c2sR, s2cW)
	d.mu.Lock()
	d.streams = append(d.streams, srv)
	d.mu.Unlock()
	go d.serve(srv)
	return cli, nil
}

func (d *quotaRecoveryMockDaemon) pushEvent(sessionID, turnID string, evType protocol.EventType, payload any) {
	seq := d.seq.Add(1)
	env, err := protocol.NewEventEnvelope(seq, seq, sessionID, turnID, time.Now().UTC(), evType, payload)
	if err != nil {
		return
	}
	frame, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"method":  protocol.NotifyEvent,
		"params":  env,
	})
	if err != nil {
		return
	}
	d.mu.Lock()
	streams := append([]*ctxPipeStream(nil), d.streams...)
	d.mu.Unlock()
	for _, st := range streams {
		_ = st.WriteFrame(context.Background(), frame)
	}
}

func (d *quotaRecoveryMockDaemon) serve(st *ctxPipeStream) {
	defer st.Close()
	for {
		raw, err := st.ReadFrame(context.Background())
		if err != nil {
			return
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			continue
		}
		sendOK := func(res any) {
			resp, _ := json.Marshal(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result":  res,
			})
			_ = st.WriteFrame(context.Background(), resp)
		}

		d.mu.Lock()
		switch req.Method {
		case protocol.MethodAuthHandshake:
			sendOK(protocol.AuthHandshakeResponse{
				SchemaVersion: protocol.SchemaVersion,
				DaemonVersion: "0.1.0-quotatest",
				HostID:        d.hostID,
				HostName:      d.hostName,
				CurrentSeq:    d.seq.Load(),
				ZeroTelemetry: true,
				Harnesses:     append([]protocol.HarnessInfo(nil), d.harnesses...),
			})
		case protocol.MethodEventsReplay:
			sendOK(protocol.ReplayEventsResult{
				Events:     nil,
				CurrentSeq: d.seq.Load(),
				HasMore:    false,
				Compacted:  true,
			})
		case protocol.MethodEventsSubscribe:
			sendOK(map[string]any{"subscribed": true})
		case protocol.MethodProjectList:
			sendOK(append([]protocol.Project(nil), d.projects...))
		case protocol.MethodWorktreeList:
			var p struct {
				ProjectID string `json:"project_id"`
			}
			_ = json.Unmarshal(req.Params, &p)
			sendOK(append([]protocol.WorktreeInfo(nil), d.worktrees[p.ProjectID]...))
		case protocol.MethodSessionList:
			sendOK(append([]protocol.Session(nil), d.sessions...))
		case protocol.MethodSessionSetModel:
			d.setModelCalls++
			var p struct {
				SessionID       string `json:"session_id"`
				Model           string `json:"model"`
				ReasoningEffort string `json:"reasoning_effort"`
			}
			_ = json.Unmarshal(req.Params, &p)
			if d.legacySetModel {
				sendOK(map[string]any{"ok": true})
			} else {
				var updated protocol.Session
				for i := range d.sessions {
					if d.sessions[i].ID == p.SessionID {
						if p.Model != "" {
							d.sessions[i].Model = p.Model
						}
						if p.ReasoningEffort != "" {
							d.sessions[i].ReasoningEffort = p.ReasoningEffort
						}
						d.sessions[i].Status = protocol.SessionIdle
						updated = d.sessions[i]
						break
					}
				}
				sendOK(map[string]any{"session": updated})
			}
		case protocol.MethodSessionSetHarness:
			d.setHarnessCalls++
			var p protocol.SetSessionHarnessParams
			_ = json.Unmarshal(req.Params, &p)
			var updated protocol.Session
			for i := range d.sessions {
				if d.sessions[i].ID == p.SessionID {
					d.sessions[i].Harness = p.Harness
					if p.Model != "" {
						d.sessions[i].Model = p.Model
					}
					d.sessions[i].Status = protocol.SessionIdle
					updated = d.sessions[i]
					break
				}
			}
			sendOK(map[string]any{"session": updated})
		default:
			sendOK(map[string]any{})
		}
		d.mu.Unlock()
	}
}

func setupQuotaRecoveryPoolApp(t *testing.T, legacySetModel bool) (*App, *client.Pool, *quotaRecoveryMockDaemon) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)

	now := time.Now().UTC()
	daemon := &quotaRecoveryMockDaemon{
		hostID:         "host-quota",
		hostName:       "quotabox",
		legacySetModel: legacySetModel,
		projects: []protocol.Project{
			{ID: "proj-q", HostID: "host-quota", Name: "skein", RootPath: "/repo/skein", DefaultBranch: "main"},
		},
		worktrees: map[string][]protocol.WorktreeInfo{
			"proj-q": {
				{ID: "wt-main", ProjectID: "proj-q", Name: "main", Path: "/repo/skein", Branch: "main", IsMain: true},
			},
		},
		sessions: []protocol.Session{
			{
				ID:         "sess-q1",
				ProjectID:  "proj-q",
				HostID:     "host-quota",
				WorktreeID: "wt-main",
				Title:      "Quota recovery session",
				Harness:    protocol.HarnessAntigravity,
				Model:      "gemini-4-neon",
				Status:     protocol.SessionIdle,
				CreatedAt:  now,
				UpdatedAt:  now,
				Capabilities: protocol.Capabilities{
					SupportsModelSwitch: true,
					CanSteer:            true,
				},
			},
		},
		harnesses: []protocol.HarnessInfo{
			{
				Kind:        protocol.HarnessAntigravity,
				DisplayName: "Antigravity",
				Available:   true,
				Models: []protocol.ModelInfo{
					{ID: "gemini-4-neon", DisplayName: "Gemini 4 Neon", Default: true},
					{ID: "claude-sonnet-4-6", DisplayName: "Claude Sonnet 4.6"},
				},
			},
			{
				Kind:        protocol.HarnessCodex,
				DisplayName: "Codex",
				Available:   true,
				Models: []protocol.ModelInfo{
					{ID: "gpt-5.4", DisplayName: "GPT-5.4", Default: true},
				},
			},
		},
	}

	pool := client.NewPool(client.PoolOptions{LocalDialer: daemon, DisableAutoReconnect: true})
	t.Cleanup(func() { _ = pool.Close() })
	if err := pool.AddHost(protocol.HostInfo{
		ID:            daemon.hostID,
		Name:          daemon.hostName,
		Mode:          protocol.TransportLocal,
		Address:       "mock://quotabox",
		ZeroTelemetry: true,
	}, "tok"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, daemon.hostID); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	if err := pool.HydrateHostWorkspace(ctx, daemon.hostID); err != nil {
		t.Fatalf("HydrateHostWorkspace: %v", err)
	}

	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	t.Cleanup(app.Close)
	app.syncFromPool()
	return app, pool, daemon
}

func waitPoolCondition(t *testing.T, app *App, timeout time.Duration, pred func() bool, desc string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		app.drainAllAsyncAndSync()
		if pred() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	app.drainAllAsyncAndSync()
	if !pred() {
		t.Fatalf("timed out waiting for %s", desc)
	}
}

func TestDismissSessionErrorPersistsAcrossResyncAndResurfacesOnNewError(t *testing.T) {
	app, _, daemon := setupQuotaRecoveryPoolApp(t, false)

	// 1. Push a quota exhausted error and wait for projection + desktop sync.
	daemon.pushEvent("sess-q1", "turn-1", protocol.EventSessionError, protocol.SessionErrorPayload{
		Recoverable: true,
		Error: *protocol.NewRPCError(
			protocol.CodeRateLimited,
			protocol.ErrQuotaExhausted,
			"ACP prompt failed: model_usage_exhausted",
			nil,
		),
	})
	waitPoolCondition(t, app, 3*time.Second, func() bool {
		th := app.threadByID("sess-q1")
		return th != nil && th.LastError != nil && th.LastError.Error.ErrorCode == protocol.ErrQuotaExhausted
	}, "initial quota error")

	// 2. Dismiss locally -> clears immediately.
	app.dismissSessionError("sess-q1")
	if th := app.threadByID("sess-q1"); th == nil || th.LastError != nil {
		t.Fatalf("expected LastError == nil immediately after dismissSessionError, got %+v", th)
	}

	// 3. Re-sync with the SAME error still present in pool snapshot (even after an unrelated
	//    session revision bump via EventSessionUpdated with SessionError) -> stays dismissed!
	daemon.pushEvent("sess-q1", "", protocol.EventSessionUpdated, protocol.Session{
		ID:        "sess-q1",
		ProjectID: "proj-q",
		HostID:    "host-quota",
		Title:     "Quota recovery session (updated)",
		Harness:   protocol.HarnessAntigravity,
		Model:     "gemini-4-neon",
		Status:    protocol.SessionError,
	})
	waitPoolCondition(t, app, 3*time.Second, func() bool {
		th := app.threadByID("sess-q1")
		return th != nil && th.Title == "Quota recovery session (updated)"
	}, "unrelated session update while dismissed")

	app.poolDirty.Store(true)
	app.syncFromPool()
	if th := app.threadByID("sess-q1"); th == nil || th.LastError != nil {
		t.Fatalf("dismissed error must remain suppressed across re-sync of same error key, got %+v", th.LastError)
	}

	// 4. A DIFFERENT error arrives -> must immediately re-surface!
	daemon.pushEvent("sess-q1", "turn-2", protocol.EventSessionError, protocol.SessionErrorPayload{
		Recoverable: false,
		Error: *protocol.NewRPCError(
			protocol.CodeInternalError,
			protocol.ErrInternal,
			"network reset by peer",
			nil,
		),
	})
	waitPoolCondition(t, app, 3*time.Second, func() bool {
		th := app.threadByID("sess-q1")
		return th != nil && th.LastError != nil && strings.Contains(th.LastError.Error.Message, "network reset")
	}, "new distinct error re-surfacing")

	// 5. Dismiss again, start a new turn (which clears tl.LastError in projection),
	//    then hit the exact same error again -> must re-surface because the cleared turn reset dismissal!
	app.dismissSessionError("sess-q1")
	if th := app.threadByID("sess-q1"); th.LastError != nil {
		t.Fatalf("expected second dismiss to clear LastError")
	}
	daemon.pushEvent("sess-q1", "turn-3", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  "turn-3",
		Harness: protocol.HarnessAntigravity,
		Prompt:  "Try again",
	})
	waitPoolCondition(t, app, 3*time.Second, func() bool {
		th := app.threadByID("sess-q1")
		return th != nil && th.Status == protocol.SessionRunning
	}, "turn-3 started clearing server LastError")

	daemon.pushEvent("sess-q1", "turn-3", protocol.EventSessionError, protocol.SessionErrorPayload{
		Recoverable: false,
		Error: *protocol.NewRPCError(
			protocol.CodeInternalError,
			protocol.ErrInternal,
			"network reset by peer",
			nil,
		),
	})
	waitPoolCondition(t, app, 3*time.Second, func() bool {
		th := app.threadByID("sess-q1")
		return th != nil && th.LastError != nil && strings.Contains(th.LastError.Error.Message, "network reset")
	}, "repeat error re-surfacing after clean turn")
}

func TestSwitchModelAndHarnessClearsQuotaErrorAndResetsToIdle(t *testing.T) {
	quotaErr := &protocol.SessionErrorPayload{
		Recoverable: true,
		Error: *protocol.NewRPCError(
			protocol.CodeRateLimited,
			protocol.ErrQuotaExhausted,
			"ACP prompt failed: model_usage_exhausted",
			nil,
		),
	}

	t.Run("offline_select_model_and_switch_harness", func(t *testing.T) {
		app := New(Options{Headless: true, InitialLocale: "en-US"})
		defer app.Close()

		th := app.activeThread()
		if th == nil {
			t.Fatal("expected active smoke thread")
		}
		th.Harness = protocol.HarnessAntigravity
		th.ModelLabel = "gemini-4-neon"
		th.Capabilities.SupportsModelSwitch = true
		th.Status = protocol.SessionError
		th.LastError = quotaErr

		if reason := app.threadControlBlockedReason(th); reason != "" {
			t.Fatalf("expected controls unblocked on SessionError, got %q", reason)
		}

		// Same-harness model switch clears LastError & resets Status -> SessionIdle immediately.
		app.selectActiveThreadModel(protocol.HarnessAntigravity, "claude-sonnet-4-6", "")
		if th.LastError != nil {
			t.Fatalf("expected selectActiveThreadModel to clear LastError, got %+v", th.LastError)
		}
		if th.Status != protocol.SessionIdle {
			t.Fatalf("expected selectActiveThreadModel to reset Status to idle, got %q", th.Status)
		}
		if th.ModelLabel != "claude-sonnet-4-6" {
			t.Fatalf("ModelLabel = %q, want claude-sonnet-4-6", th.ModelLabel)
		}

		// Re-arm quota error and switch harness -> clears LastError & resets Status -> SessionIdle immediately.
		th.Status = protocol.SessionError
		th.LastError = quotaErr
		app.switchActiveThreadHarnessWithModel(protocol.HarnessCodex, "gpt-5.4", "")
		if th.LastError != nil {
			t.Fatalf("expected switchActiveThreadHarnessWithModel to clear LastError, got %+v", th.LastError)
		}
		if th.Status != protocol.SessionIdle {
			t.Fatalf("expected switchActiveThreadHarnessWithModel to reset Status to idle, got %q", th.Status)
		}
		if th.Harness != protocol.HarnessCodex {
			t.Fatalf("Harness = %q, want codex", th.Harness)
		}
	})

	t.Run("live_pool_legacy_set_model_and_switch_harness_clear_immediately", func(t *testing.T) {
		app, _, daemon := setupQuotaRecoveryPoolApp(t, true)

		// Put session into SessionError(ErrQuotaExhausted) with an orphaned running tool call.
		daemon.pushEvent("sess-q1", "turn-1", protocol.EventTurnStarted, protocol.TurnStartedPayload{
			TurnID:  "turn-1",
			Harness: protocol.HarnessAntigravity,
			Prompt:  "Build feature",
		})
		daemon.pushEvent("sess-q1", "turn-1", protocol.EventToolCallStarted, protocol.ToolCallPayload{
			ToolCallID: "tc-ask-1",
			Name:       "ask_question",
			Kind:       "other",
			Status:     "running",
		})
		daemon.pushEvent("sess-q1", "turn-1", protocol.EventSessionError, *quotaErr)

		waitPoolCondition(t, app, 3*time.Second, func() bool {
			th := app.threadByID("sess-q1")
			return th != nil && th.Status == protocol.SessionError && th.LastError != nil
		}, "quota error state in live pool")

		th := app.activeThread()
		if th == nil || th.ID != "sess-q1" {
			t.Fatalf("expected active thread sess-q1, got %+v", th)
		}
		if app.isThreadRunning(th) {
			t.Fatal("quota-errored live thread must not report isThreadRunning=true")
		}
		if reason := app.threadControlBlockedReason(th); reason != "" {
			t.Fatalf("expected controls unblocked, got %q", reason)
		}

		// Switch model against a legacy daemon (returns {} without clearing tl.LastError)
		// -> desktop callback still clears LastError and resets Status to SessionIdle immediately!
		app.selectActiveThreadModel(protocol.HarnessAntigravity, "claude-sonnet-4-6", "")
		waitPoolCondition(t, app, 3*time.Second, func() bool {
			return !app.harnessSwitchInFlight && daemon.setModelCalls == 1
		}, "async SetSessionModelWithEffort completion")

		th = app.threadByID("sess-q1")
		if th.LastError != nil {
			t.Fatalf("expected LastError cleared after live model switch, got %+v", th.LastError)
		}
		if th.Status != protocol.SessionIdle {
			t.Fatalf("expected Status reset to idle after live model switch, got %q", th.Status)
		}

		// Re-arm a fresh quota error and switch harness to Codex -> clears cleanly.
		daemon.pushEvent("sess-q1", "turn-2", protocol.EventSessionError, protocol.SessionErrorPayload{
			Recoverable: true,
			Error: *protocol.NewRPCError(
				protocol.CodeRateLimited,
				protocol.ErrQuotaExhausted,
				"second model also hit model_usage_exhausted",
				nil,
			),
		})
		waitPoolCondition(t, app, 3*time.Second, func() bool {
			cur := app.threadByID("sess-q1")
			return cur != nil && cur.Status == protocol.SessionError && cur.LastError != nil
		}, "second quota error state")

		app.switchActiveThreadHarnessWithModel(protocol.HarnessCodex, "gpt-5.4", "")
		waitPoolCondition(t, app, 3*time.Second, func() bool {
			return !app.harnessSwitchInFlight && daemon.setHarnessCalls == 1
		}, "async SetSessionHarnessWithEffort completion")

		th = app.threadByID("sess-q1")
		if th.LastError != nil {
			t.Fatalf("expected LastError cleared after live harness switch, got %+v", th.LastError)
		}
		if th.Status != protocol.SessionIdle {
			t.Fatalf("expected Status reset to idle after live harness switch, got %q", th.Status)
		}
		if th.Harness != protocol.HarnessCodex {
			t.Fatalf("expected Harness == codex, got %q", th.Harness)
		}
	})
}

func TestSessionErrorCardQuotaActionsDismissAndWCAGContrast(t *testing.T) {
	// 1. Verify WCAG AA (>= 4.5:1) for SessionErrorCard text & controls across all 6 built-in themes.
	for _, spec := range BuiltinThemes() {
		cardBg := BlendOver(spec.Tokens.StatusFailed.Alpha(0.10), spec.UI.Background)
		if r := ContrastRatio(spec.Tokens.StatusFailed, cardBg); r < 4.5 {
			t.Errorf("theme %q SessionErrorCard title contrast %.2f:1 < 4.5:1", spec.Name, r)
		}
		if r := ContrastRatio(spec.UI.Text, cardBg); r < 4.5 {
			t.Errorf("theme %q SessionErrorCard body/dismiss contrast %.2f:1 < 4.5:1", spec.Name, r)
		}
		if r := ContrastRatio(spec.UI.AccentText, spec.UI.Accent); r < 4.5 {
			t.Errorf("theme %q SessionErrorCard switch-model pill contrast %.2f:1 < 4.5:1", spec.Name, r)
		}
	}

	// 2. Headless UI test: Quota error card shows Switch Model / Harness + Dismiss and both work cleanly.
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	th := app.activeThread()
	if th == nil {
		t.Fatal("expected active smoke thread")
	}
	th.PendingApproval = nil
	th.Status = protocol.SessionError
	th.LastError = &protocol.SessionErrorPayload{
		Recoverable: true,
		Error: *protocol.NewRPCError(
			protocol.CodeInternalError,
			protocol.ErrInternal,
			"ACP prompt failed: Internal error: Agent turn ended: model_usage_exhausted",
			nil,
		),
	}

	baseNow := time.Date(2026, 12, 18, 4, 30, 0, 0, time.UTC)
	tt := ui.NewTesterWith(app.View, 1380, 860, ui.TesterOptions{Now: baseNow})

	en := locales.In("en-US")
	if !tt.HasText(en.SessionErrorQuotaTitle()) {
		t.Fatalf("expected quota title %q; texts=%v", en.SessionErrorQuotaTitle(), tt.Texts())
	}
	if !tt.HasText(en.ErrQuotaExhausted()) {
		t.Fatalf("expected localized quota body %q; texts=%v", en.ErrQuotaExhausted(), tt.Texts())
	}
	if !tt.HasText(en.SessionErrorSwitchModelBtn()) {
		t.Fatalf("expected switch model button %q; texts=%v", en.SessionErrorSwitchModelBtn(), tt.Texts())
	}

	// Clicking "Switch Model / Harness" opens the unified Model Picker in 1 click!
	if err := tt.Click(en.SessionErrorSwitchModelBtn()); err != nil {
		t.Fatalf("click Switch Model / Harness: %v", err)
	}
	if !app.IsModelPickerOpen() {
		t.Fatal("clicking Switch Model / Harness inside quota error card must open ModelPicker")
	}
	app.closeModelPicker()
	tt.Frame()

	// Switch locale to zh-CN and verify localized quota card copy.
	app.localeOverride = "zh-CN"
	app.notifyAll()
	tt.Frame()
	zh := locales.In("zh-CN")
	if !tt.HasText(zh.SessionErrorQuotaTitle()) || !tt.HasText(zh.ErrQuotaExhausted()) || !tt.HasText(zh.SessionErrorSwitchModelBtn()) {
		t.Fatalf("expected zh-CN quota error card copy; texts=%v", tt.Texts())
	}

	// Click compact Dismiss button via its accessible label -> clears LastError and hides card!
	if err := tt.Click(zh.SessionErrorDismissBtn()); err != nil {
		t.Fatalf("click Dismiss button: %v", err)
	}
	if th.LastError != nil {
		t.Fatalf("expected Dismiss button to clear th.LastError, got %+v", th.LastError)
	}
	if tt.HasText(zh.SessionErrorQuotaTitle()) {
		t.Fatalf("expected error card to disappear after Dismiss; texts=%v", tt.Texts())
	}

	// 3. Non-quota error card shows generic title + Dismiss, and does NOT show Switch Model / Harness.
	app.localeOverride = "en-US"
	th.Status = protocol.SessionError
	th.LastError = &protocol.SessionErrorPayload{
		Recoverable: false,
		Error:       *protocol.NewRPCError(protocol.CodePolicyViolation, protocol.ErrAntigravityPrintBlocked, "blocked", nil),
	}
	app.notifyAll()
	tt.Frame()

	if !tt.HasText("✕ " + en.SessionErrorTitle()) {
		t.Fatalf("expected generic error title; texts=%v", tt.Texts())
	}
	if tt.HasText(en.SessionErrorSwitchModelBtn()) {
		t.Fatalf("non-quota error card must NOT render Switch Model / Harness button; texts=%v", tt.Texts())
	}
	if err := tt.Click(en.SessionErrorDismissBtn()); err != nil {
		t.Fatalf("click Dismiss on generic error card: %v", err)
	}
	if th.LastError != nil {
		t.Fatalf("expected generic error card Dismiss to clear LastError")
	}

	// 4. Reactive hygiene check.
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signal reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Errorf("owned-scope signal writes: %v", w)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Errorf("static effects: %v", se)
	}
	if sw := tt.StoreWrites(); len(sw) > 0 {
		t.Errorf("outside store writes: %v", sw)
	}
}
