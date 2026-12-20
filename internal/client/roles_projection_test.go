package client

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestProjectionSessionRoleEphemeralAndLastTurnHarnessLifecycle(t *testing.T) {
	ps := newProjectionStore()
	t0 := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC)

	// 1. Session created on Codex with Role + Ephemeral.
	ev1, _ := protocol.NewEventEnvelope(1, 1, "sess-1", "", t0, protocol.EventSessionCreated, protocol.Session{
		ID:        "sess-1",
		ProjectID: "proj-1",
		Title:     "Primary",
		Harness:   protocol.HarnessCodex,
		Role:      protocol.BuiltinRoleDefault,
		Status:    protocol.SessionIdle,
	})
	ps.applyEvent("host-local", *ev1)

	// 2. Turn 1 starts on Codex (explicit p.Harness) -> LastTurnHarness becomes codex.
	ev2, _ := protocol.NewEventEnvelope(2, 2, "sess-1", "turn-1", t0.Add(time.Second), protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  "turn-1",
		Prompt:  "Build feature",
		Harness: protocol.HarnessCodex,
	})
	ps.applyEvent("host-local", *ev2)
	if got := ps.sessions["sess-1"].LastTurnHarness; got != protocol.HarnessCodex {
		t.Fatalf("after TurnStarted: LastTurnHarness = %q, want %q", got, protocol.HarnessCodex)
	}

	// 3. Turn 1 completes (empty p.Harness falls back to turn/session harness) -> stays codex.
	ev3, _ := protocol.NewEventEnvelope(3, 3, "sess-1", "turn-1", t0.Add(2*time.Second), protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "turn-1",
		StopReason: "end_turn",
	})
	ps.applyEvent("host-local", *ev3)
	if got := ps.sessions["sess-1"].LastTurnHarness; got != protocol.HarnessCodex {
		t.Fatalf("after TurnCompleted: LastTurnHarness = %q, want %q", got, protocol.HarnessCodex)
	}

	// 4. User switches harness to Antigravity via EventSessionUpdated (incoming LastTurnHarness empty).
	// LastTurnHarness MUST remain codex and Role MUST be preserved!
	ev4, _ := protocol.NewEventEnvelope(4, 4, "sess-1", "", t0.Add(3*time.Second), protocol.EventSessionUpdated, protocol.Session{
		ID:        "sess-1",
		ProjectID: "proj-1",
		Harness:   protocol.HarnessAntigravity,
		Model:     "gemini-2.5-pro",
		Status:    protocol.SessionIdle,
	})
	ps.applyEvent("host-local", *ev4)
	s4 := ps.sessions["sess-1"]
	if s4.Harness != protocol.HarnessAntigravity {
		t.Fatalf("after harness switch: Harness = %q, want %q", s4.Harness, protocol.HarnessAntigravity)
	}
	if s4.LastTurnHarness != protocol.HarnessCodex {
		t.Fatalf("after harness switch: LastTurnHarness = %q, want %q preserved", s4.LastTurnHarness, protocol.HarnessCodex)
	}
	if s4.Role != protocol.BuiltinRoleDefault {
		t.Fatalf("after harness switch: Role = %q, want %q preserved", s4.Role, protocol.BuiltinRoleDefault)
	}

	// 5. Turn 2 starts on Antigravity (empty p.Harness falls back to s.Harness = agy) -> updates LastTurnHarness to agy.
	ev5, _ := protocol.NewEventEnvelope(5, 5, "sess-1", "turn-2", t0.Add(4*time.Second), protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID: "turn-2",
		Prompt: "Continue on agy",
	})
	ps.applyEvent("host-local", *ev5)
	if got := ps.sessions["sess-1"].LastTurnHarness; got != protocol.HarnessAntigravity {
		t.Fatalf("after Turn 2 start: LastTurnHarness = %q, want %q", got, protocol.HarnessAntigravity)
	}

	// 6. Turn 2 completes with explicit OMP harness override -> updates LastTurnHarness to omp.
	ev6, _ := protocol.NewEventEnvelope(6, 6, "sess-1", "turn-2", t0.Add(5*time.Second), protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "turn-2",
		StopReason: "end_turn",
		Harness:    protocol.HarnessOMP,
	})
	ps.applyEvent("host-local", *ev6)
	if got := ps.sessions["sess-1"].LastTurnHarness; got != protocol.HarnessOMP {
		t.Fatalf("after Turn 2 completed with explicit harness: LastTurnHarness = %q, want %q", got, protocol.HarnessOMP)
	}

	// 7. Ephemeral session preserves Role & Ephemeral across partial EventSessionUpdated
	// and authoritative ListSessions upsert.
	evEphemCreate, _ := protocol.NewEventEnvelope(10, 1, "sess-ephem", "", t0, protocol.EventSessionCreated, protocol.Session{
		ID:              "sess-ephem",
		ProjectID:       "proj-1",
		ParentSessionID: "sess-1",
		Role:            protocol.BuiltinRoleReview,
		Ephemeral:       true,
		Harness:         protocol.HarnessCodex,
		LastTurnHarness: protocol.HarnessCodex,
		Status:          protocol.SessionRunning,
	})
	ps.applyEvent("host-local", *evEphemCreate)
	evEphemUpdate, _ := protocol.NewEventEnvelope(11, 2, "sess-ephem", "", t0.Add(time.Second), protocol.EventSessionUpdated, protocol.Session{
		ID:        "sess-ephem",
		ProjectID: "proj-1",
		Status:    protocol.SessionStopped,
	})
	ps.applyEvent("host-local", *evEphemUpdate)
	se := ps.sessions["sess-ephem"]
	if !se.Ephemeral || se.Role != protocol.BuiltinRoleReview || se.LastTurnHarness != protocol.HarnessCodex {
		t.Fatalf("ephemeral session lost fields on EventSessionUpdated: %+v", se)
	}

	// 8. Historical replay of an older turn must NOT clobber newer authoritative LastTurnHarness.
	ps.upsertAuthoritativeSession(protocol.Session{
		ID:              "sess-hist",
		ProjectID:       "proj-1",
		Harness:         protocol.HarnessAntigravity,
		LastTurnHarness: protocol.HarnessAntigravity,
		LastSeq:         50,
		Status:          protocol.SessionIdle,
	}, false)
	oldTurnEv, _ := protocol.NewEventEnvelope(5, 1, "sess-hist", "turn-old", t0, protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  "turn-old",
		Prompt:  "Old Codex turn",
		Harness: protocol.HarnessCodex,
	})
	ps.applySessionHistoryEvents("host-local", "sess-hist", []protocol.EventEnvelope{*oldTurnEv})
	if got := ps.sessions["sess-hist"].LastTurnHarness; got != protocol.HarnessAntigravity {
		t.Fatalf("historical backfill clobbered LastTurnHarness: got %q, want %q", got, protocol.HarnessAntigravity)
	}

	// 9. SessionDisplayHarnesses always places the main session's harness first (index 0),
	// followed by other distinct harnesses from prior turns, worklog subagents, and child sessions.
	subWL, _ := protocol.NewEventEnvelope(12, 5, "sess-1", "turn-2", t0.Add(2*time.Second), protocol.EventWorkLogEntry, protocol.WorkLogPayload{
		EntryID: "wl-sub-droid",
		Kind:    "subagent",
		Title:   "Task helper",
		Subagent: &protocol.SubagentRunMeta{
			Role:    protocol.BuiltinRoleTask,
			Harness: "factory", // alias for droid
		},
	})
	ps.applyEvent("host-local", *subWL)
	display := SessionDisplayHarnesses(ps.sessions["sess-1"], protocol.HarnessKind("antigravity"))
	wantDisplay := []protocol.HarnessKind{
		protocol.HarnessOMP,         // main session's latest turn harness MUST be first
		protocol.HarnessCodex,       // Turn 1 harness
		protocol.HarnessAntigravity, // Turn 2 start harness (deduped with "antigravity" alias)
		protocol.HarnessDroid,       // subagent harness ("factory" normalized to "droid")
	}
	if len(display) != len(wantDisplay) {
		t.Fatalf("SessionDisplayHarnesses = %v, want %v", display, wantDisplay)
	}
	for i, w := range wantDisplay {
		if display[i] != w {
			t.Fatalf("SessionDisplayHarnesses[%d] = %q, want %q (all=%v)", i, display[i], w, display)
		}
	}
}

type rolesMockServer struct {
	mu           sync.Mutex
	token        string
	roles        []protocol.ResolvedModelRole
	sessions     []protocol.Session
	replayEvents map[string][]protocol.EventEnvelope
	replayedSIDs []string
	listErr      *protocol.RPCError
	listCalls    int
	lastRefresh  bool
	lastSetRoles map[string]protocol.ModelRoleConfig
	connMu       sync.Mutex
	activeConn   *websocket.Conn
}

func (m *rolesMockServer) start(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		m.connMu.Lock()
		m.activeConn = c
		m.connMu.Unlock()
		defer func() {
			m.connMu.Lock()
			if m.activeConn == c {
				m.activeConn = nil
			}
			m.connMu.Unlock()
			_ = c.Close(websocket.StatusNormalClosure, "")
		}()

		ctx := r.Context()
		for {
			_, data, err := c.Read(ctx)
			if err != nil {
				return
			}
			var req protocol.Request
			if err := json.Unmarshal(data, &req); err != nil || req.ID == nil {
				continue
			}
			var resp *protocol.Response
			switch req.Method {
			case protocol.MethodAuthHandshake:
				resp, _ = protocol.NewResponse(*req.ID, protocol.AuthHandshakeResponse{
					HostID:        "host-roles",
					HostName:      "roles-box",
					DaemonVersion: "0.3.0",
					SchemaVersion: protocol.SchemaVersion,
					CurrentSeq:    0,
					ZeroTelemetry: true,
				})
			case protocol.MethodEventsSubscribe:
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})
			case protocol.MethodProjectList:
				resp, _ = protocol.NewResponse(*req.ID, []protocol.Project{})
			case protocol.MethodSessionList:
				m.mu.Lock()
				sessionsCopy := append([]protocol.Session(nil), m.sessions...)
				m.mu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, sessionsCopy)
			case protocol.MethodEventsReplay:
				var p protocol.ReplayEventsParams
				_ = json.Unmarshal(req.Params, &p)
				m.mu.Lock()
				m.replayedSIDs = append(m.replayedSIDs, p.SessionID)
				var matched []protocol.EventEnvelope
				for _, ev := range m.replayEvents[p.SessionID] {
					if ev.Seq > p.AfterSeq {
						matched = append(matched, ev)
					}
				}
				m.mu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, protocol.ReplayEventsResult{
					Events:  matched,
					HasMore: false,
				})
			case protocol.MethodDaemonPing:
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"current_seq": uint64(0)})
			case protocol.MethodApprovalList:
				resp, _ = protocol.NewResponse(*req.ID, []protocol.ApprovalRequest{})
			case protocol.MethodRolesList:
				var p protocol.RolesListParams
				_ = json.Unmarshal(req.Params, &p)
				m.mu.Lock()
				m.listCalls++
				m.lastRefresh = p.Refresh
				listErr := m.listErr
				rolesCopy := cloneResolvedModelRoles(m.roles)
				m.mu.Unlock()
				if listErr != nil {
					resp = protocol.NewErrorResponse(*req.ID, listErr)
				} else {
					resp, _ = protocol.NewResponse(*req.ID, protocol.RolesListResult{Roles: rolesCopy})
				}
			case protocol.MethodRolesSet:
				var p protocol.RolesSetParams
				_ = json.Unmarshal(req.Params, &p)
				m.mu.Lock()
				m.lastSetRoles = p.Roles
				updated := make([]protocol.ResolvedModelRole, 0, len(p.Roles))
				for name, cfg := range p.Roles {
					updated = append(updated, protocol.ResolvedModelRole{
						Name:            name,
						Builtin:         protocol.IsBuiltinRole(name),
						Configured:      cfg.HasTarget(),
						Target:          cfg.PrimaryTarget(),
						Fallback:        cfg.Fallback,
						EffectiveTarget: cfg.PrimaryTarget(),
						Available:       cfg.HasTarget(),
						AccessMode:      cfg.EffectiveAccessMode(name),
						When:            cfg.When,
						Ephemeral:       cfg.EffectiveEphemeral(name),
					})
				}
				m.roles = updated
				rolesCopy := cloneResolvedModelRoles(m.roles)
				m.mu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, protocol.RolesSetResult{Roles: rolesCopy})
			default:
				resp = protocol.NewErrorResponse(*req.ID, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, req.Method, nil))
			}
			out, _ := json.Marshal(resp)
			_ = c.Write(ctx, websocket.MessageText, out)
		}
	}))
	t.Cleanup(srv.Close)
	return "ws" + strings.TrimPrefix(srv.URL, "http")
}

func (m *rolesMockServer) pushRolesUpdated(t *testing.T, roles []protocol.ResolvedModelRole) {
	t.Helper()
	m.connMu.Lock()
	c := m.activeConn
	m.connMu.Unlock()
	if c == nil {
		t.Fatal("no active websocket connection on mock server")
	}
	notif, err := protocol.NewNotification(protocol.NotifyRolesUpdated, protocol.RolesUpdatedPayload{Roles: roles})
	if err != nil {
		t.Fatalf("NewNotification: %v", err)
	}
	raw, _ := json.Marshal(notif)
	if err := c.Write(context.Background(), websocket.MessageText, raw); err != nil {
		t.Fatalf("push NotifyRolesUpdated: %v", err)
	}
}

func TestPoolRolesHydrationListSetAndLiveNotification(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	initialRoles := []protocol.ResolvedModelRole{
		{
			Name:       protocol.BuiltinRoleDefault,
			Builtin:    true,
			Configured: true,
			Target: protocol.ModelRoleTarget{
				Harness: protocol.HarnessCodex,
				Model:   "gpt-5.3-codex",
				Effort:  "high",
			},
			EffectiveTarget: protocol.ModelRoleTarget{
				Harness: protocol.HarnessCodex,
				Model:   "gpt-5.3-codex",
				Effort:  "high",
			},
			Fallback: []protocol.ModelRoleTarget{
				{Harness: protocol.HarnessOMP, Model: "claude-sonnet-4-6"},
			},
			Available: true,
			Ephemeral: false,
		},
		{
			Name:       protocol.BuiltinRoleReview,
			Builtin:    true,
			Configured: true,
			Target: protocol.ModelRoleTarget{
				Harness: protocol.HarnessOMP,
				Model:   "claude-sonnet-4-6",
			},
			EffectiveTarget: protocol.ModelRoleTarget{
				Harness: protocol.HarnessOMP,
				Model:   "claude-sonnet-4-6",
			},
			Available:  true,
			AccessMode: protocol.AccessPlan,
			Ephemeral:  true,
		},
	}

	mock := &rolesMockServer{token: "tok-roles", roles: initialRoles}
	wsURL := mock.start(t)

	pool := NewPool(PoolOptions{DisableAutoReconnect: true})
	defer pool.Close()

	var subHits atomic.Int32
	unsub := pool.Subscribe(func() {
		subHits.Add(1)
	})
	defer unsub()

	const hostID = "host-roles"
	if err := pool.AddHost(protocol.HostInfo{
		ID:      hostID,
		Name:    "roles-box",
		Mode:    protocol.TransportLocal,
		Address: wsURL,
	}, "tok-roles"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, hostID); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	// 1. HydrateHostWorkspace populates HostState.Roles automatically.
	if err := pool.HydrateHostWorkspace(ctx, hostID); err != nil {
		t.Fatalf("HydrateHostWorkspace: %v", err)
	}
	hs, ok := pool.Snapshot().HostByID(hostID)
	if !ok || len(hs.Roles) != 2 {
		t.Fatalf("expected 2 hydrated roles in HostState, got ok=%v roles=%+v", ok, hs.Roles)
	}
	if hs.Roles[0].Name != "default" || hs.Roles[0].Target.Model != "gpt-5.3-codex" || len(hs.Roles[0].Fallback) != 1 {
		t.Fatalf("unexpected hydrated role[0]: %+v", hs.Roles[0])
	}

	// Deep-copy isolation check on HostState.Roles + Fallback slice.
	hs.Roles[0].Fallback[0].Model = "TAMPERED"
	hs2, _ := pool.Snapshot().HostByID(hostID)
	if hs2.Roles[0].Fallback[0].Model == "TAMPERED" {
		t.Fatal("Snapshot aliased HostState.Roles.Fallback")
	}

	// 2. Older daemon returning MethodNotFound on roles.list degrades gracefully during HydrateHostWorkspace.
	mock.mu.Lock()
	mock.listErr = protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, protocol.MethodRolesList, nil)
	mock.mu.Unlock()
	if err := pool.HydrateHostWorkspace(ctx, hostID); err != nil {
		t.Fatalf("HydrateHostWorkspace must tolerate MethodNotFound on roles.list, got: %v", err)
	}
	// Direct ListRoles surfaces MethodNotFound cleanly.
	if _, err := pool.ListRoles(ctx, hostID, false); err == nil || !isMethodNotFound(err) {
		t.Fatalf("expected MethodNotFound from direct ListRoles, got: %v", err)
	}
	mock.mu.Lock()
	mock.listErr = nil
	mock.mu.Unlock()

	// 3. Explicit ListRoles(refresh=true) forwards refresh flag and updates HostState.Roles.
	listed, err := pool.ListRoles(ctx, hostID, true)
	if err != nil {
		t.Fatalf("ListRoles(refresh=true): %v", err)
	}
	mock.mu.Lock()
	gotRefresh := mock.lastRefresh
	mock.mu.Unlock()
	if !gotRefresh || len(listed) != 2 {
		t.Fatalf("expected refresh=true and 2 roles, got refresh=%v len=%d", gotRefresh, len(listed))
	}

	// 4. SetRoles updates server and local HostState.Roles.
	ephemTrue := true
	updatedRoles, err := pool.SetRoles(ctx, hostID, map[string]protocol.ModelRoleConfig{
		protocol.BuiltinRoleTask: {
			Harness:   protocol.HarnessAntigravity,
			Model:     "gemini-2.5-flash",
			Effort:    "low",
			Ephemeral: &ephemTrue,
		},
	})
	if err != nil {
		t.Fatalf("SetRoles: %v", err)
	}
	if len(updatedRoles) != 1 || updatedRoles[0].Name != protocol.BuiltinRoleTask || updatedRoles[0].Target.Model != "gemini-2.5-flash" {
		t.Fatalf("unexpected SetRoles result: %+v", updatedRoles)
	}
	hsAfterSet, _ := pool.Snapshot().HostByID(hostID)
	if len(hsAfterSet.Roles) != 1 || hsAfterSet.Roles[0].Name != protocol.BuiltinRoleTask {
		t.Fatalf("HostState.Roles not updated after SetRoles: %+v", hsAfterSet.Roles)
	}

	// 5. NotifyRolesUpdated live push updates HostState.Roles and notifies subscribers.
	beforeHits := subHits.Load()
	pushedRoles := []protocol.ResolvedModelRole{
		{
			Name:            "architect",
			Builtin:         false,
			Configured:      true,
			Target:          protocol.ModelRoleTarget{Harness: protocol.HarnessCodex, Model: "o3", Effort: "xhigh"},
			EffectiveTarget: protocol.ModelRoleTarget{Harness: protocol.HarnessCodex, Model: "o3", Effort: "xhigh"},
			Available:       true,
			Ephemeral:       true,
		},
	}
	mock.pushRolesUpdated(t, pushedRoles)

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		cur, _ := pool.Snapshot().HostByID(hostID)
		if len(cur.Roles) == 1 && cur.Roles[0].Name == "architect" && subHits.Load() > beforeHits {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	hsPushed, _ := pool.Snapshot().HostByID(hostID)
	if len(hsPushed.Roles) != 1 || hsPushed.Roles[0].Name != "architect" || hsPushed.Roles[0].Target.Model != "o3" {
		t.Fatalf("NotifyRolesUpdated did not project into HostState.Roles: %+v", hsPushed.Roles)
	}

	// 6. Unknown/disconnected host returns RPCError.
	if _, err := pool.ListRoles(ctx, "host-missing", false); err == nil {
		t.Fatal("expected error for unknown host")
	} else {
		var rpcErr *protocol.RPCError
		if !errors.As(err, &rpcErr) || rpcErr.Code != protocol.CodeNotFound {
			t.Fatalf("expected CodeNotFound, got %v", err)
		}
	}
}

func TestAttentionRankAndLiveActivityEphemeralFilteringAndLastTurnHarness(t *testing.T) {
	now := time.Date(2026, 12, 14, 14, 0, 0, 0, time.UTC)
	project := protocol.Project{
		ID:       "proj-1",
		HostID:   "host-local",
		Name:     "Skein",
		RootPath: "/repo/skein",
	}
	approvalReq := protocol.ApprovalRequest{
		ApprovalID: "appr-ephem-1",
		SessionID:  "sess-ephem-approval",
		Kind:       protocol.ApprovalCommand,
		Title:      "Run git status",
		Command:    "git status",
		CreatedAt:  now,
	}

	sessionSlice := []protocol.Session{
		{
			ID:              "sess-regular-running",
			HostID:          "host-local",
			ProjectID:       "proj-1",
			Title:           "Primary Running",
			Harness:         protocol.HarnessAntigravity,
			LastTurnHarness: protocol.HarnessCodex,
			Status:          protocol.SessionRunning,
			UpdatedAt:       now,
		},
		{
			ID:        "sess-regular-idle",
			HostID:    "host-local",
			ProjectID: "proj-1",
			Title:     "Primary Idle",
			Harness:   protocol.HarnessOMP,
			Status:    protocol.SessionIdle,
			UpdatedAt: now.Add(-time.Minute),
		},
		{
			ID:        "sess-ephem-running",
			HostID:    "host-local",
			ProjectID: "proj-1",
			Title:     "Ephemeral Worker Running",
			Harness:   protocol.HarnessCodex,
			Status:    protocol.SessionRunning,
			Ephemeral: true,
			UpdatedAt: now.Add(-2 * time.Minute),
		},
		{
			ID:        "sess-ephem-done",
			HostID:    "host-local",
			ProjectID: "proj-1",
			Title:     "Ephemeral Worker Done",
			Harness:   protocol.HarnessCodex,
			Status:    protocol.SessionIdle,
			Ephemeral: true,
			UpdatedAt: now.Add(-3 * time.Minute),
		},
		{
			ID:        "sess-ephem-error",
			HostID:    "host-local",
			ProjectID: "proj-1",
			Title:     "Ephemeral Worker Failed",
			Harness:   protocol.HarnessCodex,
			Status:    protocol.SessionError,
			Ephemeral: true,
			UpdatedAt: now.Add(-4 * time.Minute),
		},
		{
			ID:              "sess-ephem-approval",
			HostID:          "host-local",
			ProjectID:       "proj-1",
			Title:           "Ephemeral Approval",
			Harness:         protocol.HarnessAntigravity,
			LastTurnHarness: protocol.HarnessDroid,
			Status:          protocol.SessionWaitingApproval,
			Ephemeral:       true,
			UpdatedAt:       now.Add(-5 * time.Minute),
		},
		{
			ID:              "sess-ephem-unread-approval",
			HostID:          "host-local",
			ProjectID:       "proj-1",
			Title:           "Ephemeral Unread Approval",
			Harness:         protocol.HarnessCodex,
			Status:          protocol.SessionRunning,
			UnreadApprovals: 1,
			Ephemeral:       true,
			UpdatedAt:       now.Add(-6 * time.Minute),
		},
	}
	sessionsMap := make(map[string]protocol.Session, len(sessionSlice))
	for _, s := range sessionSlice {
		sessionsMap[s.ID] = s
	}

	snap := StateSnapshot{
		Hosts:    []HostState{{Host: protocol.HostInfo{ID: "host-local", Name: "local"}}},
		Projects: []protocol.Project{project},
		Sessions: sessionsMap,
		Approvals: map[string][]protocol.ApprovalRequest{
			"sess-ephem-approval": {approvalReq},
		},
	}

	// 1. BuildAttentionBuckets skips running/done/error ephemeral sessions, keeps approval-waiting ones
	// sorted ascending by EffectiveSessionWaitingSince (sess-ephem-unread-approval at now-6m before
	// sess-ephem-approval whose approvalReq.CreatedAt is now), and sets AttentionEntry.Harness = EffectiveLastTurnHarness(sess).
	buckets := BuildAttentionBuckets(snap)
	if len(buckets.NeedsYou) != 2 {
		t.Fatalf("NeedsYou len = %d, want 2 (only approval-waiting ephemeral sessions): %+v", len(buckets.NeedsYou), buckets.NeedsYou)
	}
	if buckets.NeedsYou[0].SessionID != "sess-ephem-unread-approval" {
		t.Fatalf("NeedsYou[0].SessionID = %q, want sess-ephem-unread-approval", buckets.NeedsYou[0].SessionID)
	}
	if buckets.NeedsYou[1].SessionID != "sess-ephem-approval" || buckets.NeedsYou[1].Harness != protocol.HarnessDroid {
		t.Fatalf("NeedsYou[1] = (%q, harness=%q), want (%q, harness=%q)",
			buckets.NeedsYou[1].SessionID, buckets.NeedsYou[1].Harness, "sess-ephem-approval", protocol.HarnessDroid)
	}
	if len(buckets.Working) != 1 || buckets.Working[0].SessionID != "sess-regular-running" {
		t.Fatalf("Working = %+v, want only sess-regular-running", buckets.Working)
	}
	if buckets.Working[0].Harness != protocol.HarnessCodex {
		t.Fatalf("Working[0].Harness = %q, want EffectiveLastTurnHarness %q", buckets.Working[0].Harness, protocol.HarnessCodex)
	}
	if len(buckets.Ready) != 1 || buckets.Ready[0].SessionID != "sess-regular-idle" {
		t.Fatalf("Ready = %+v, want only sess-regular-idle", buckets.Ready)
	}
	if buckets.Ready[0].Harness != protocol.HarnessOMP {
		t.Fatalf("Ready[0].Harness = %q, want fallback %q", buckets.Ready[0].Harness, protocol.HarnessOMP)
	}
	if len(buckets.Settled) != 0 {
		t.Fatalf("Settled len = %d, want 0", len(buckets.Settled))
	}

	// 2. RankProjectSessions excludes ALL ephemeral sessions (including approval-waiting ones).
	ranked := RankProjectSessions(sessionSlice, nil, nil, "proj-1", "", "", 20)
	if len(ranked) != 2 {
		t.Fatalf("RankProjectSessions len = %d, want 2 non-ephemeral sessions: %+v", len(ranked), ranked)
	}
	for _, cand := range ranked {
		if strings.HasPrefix(cand.SessionID, "sess-ephem-") {
			t.Fatalf("RankProjectSessions leaked ephemeral session %q", cand.SessionID)
		}
	}

	// 3a. ComputeLiveActivityState ignores running/done/error ephemeral sessions.
	ephemOnlySnap := StateSnapshot{
		Hosts:    snap.Hosts,
		Projects: snap.Projects,
		Sessions: map[string]protocol.Session{
			"sess-ephem-running": {
				ID:        "sess-ephem-running",
				HostID:    "host-local",
				ProjectID: "proj-1",
				Title:     "Ephemeral Worker Running",
				Harness:   protocol.HarnessCodex,
				Status:    protocol.SessionRunning,
				Ephemeral: true,
				UpdatedAt: now,
			},
			"sess-ephem-done": {
				ID:        "sess-ephem-done",
				HostID:    "host-local",
				ProjectID: "proj-1",
				Title:     "Ephemeral Worker Done",
				Harness:   protocol.HarnessCodex,
				Status:    protocol.SessionIdle,
				Ephemeral: true,
				UpdatedAt: now.Add(-time.Minute),
			},
			"sess-ephem-error": {
				ID:        "sess-ephem-error",
				HostID:    "host-local",
				ProjectID: "proj-1",
				Title:     "Ephemeral Worker Failed",
				Harness:   protocol.HarnessCodex,
				Status:    protocol.SessionError,
				Ephemeral: true,
				UpdatedAt: now.Add(-2 * time.Minute),
			},
		},
	}
	liveEphemOnly := ComputeLiveActivityState(ephemOnlySnap)
	if liveEphemOnly.Active || liveEphemOnly.Status != LiveStatusIdle || liveEphemOnly.RunningSessionCount != 0 || liveEphemOnly.FailedCount != 0 || len(liveEphemOnly.Rows) != 0 {
		t.Fatalf("ComputeLiveActivityState leaked non-approval ephemeral sessions: %+v", liveEphemOnly)
	}

	// 3b. ComputeLiveActivityState preserves approval-waiting ephemeral session with full metadata (not orphan).
	ephemApprovalSnap := StateSnapshot{
		Hosts:    snap.Hosts,
		Projects: snap.Projects,
		Sessions: map[string]protocol.Session{
			"sess-ephem-approval": {
				ID:        "sess-ephem-approval",
				HostID:    "host-local",
				ProjectID: "proj-1",
				Title:     "Ephemeral Approval",
				Harness:   protocol.HarnessDroid,
				Status:    protocol.SessionWaitingApproval,
				Ephemeral: true,
				UpdatedAt: now,
			},
		},
		Approvals: map[string][]protocol.ApprovalRequest{
			"sess-ephem-approval": {approvalReq},
		},
	}
	liveApproval := ComputeLiveActivityState(ephemApprovalSnap)
	if !liveApproval.Active || liveApproval.Status != LiveStatusWaitingApproval || liveApproval.PendingApprovalCount != 1 {
		t.Fatalf("expected active waiting_approval for ephemeral approval session, got %+v", liveApproval)
	}
	if liveApproval.SessionID != "sess-ephem-approval" || liveApproval.ProjectName != "Skein" || liveApproval.Title != "Ephemeral Approval" {
		t.Fatalf("ephemeral approval misclassified as orphan or missing metadata: %+v", liveApproval)
	}
	if len(liveApproval.Rows) != 1 || liveApproval.Rows[0].ProjectName != "Skein" {
		t.Fatalf("expected 1 non-orphan LiveActivityRow with ProjectName=Skein, got %+v", liveApproval.Rows)
	}

	// 3c. ComputeLiveActivityState marks sessionPresent before checking Muted/Ephemeral so muted
	// ephemeral sessions with pending approvals are NOT misclassified as orphan approvals.
	mutedEphemSnap := StateSnapshot{
		Hosts:    snap.Hosts,
		Projects: snap.Projects,
		Sessions: map[string]protocol.Session{
			"sess-ephem-muted": {
				ID:        "sess-ephem-muted",
				HostID:    "host-local",
				ProjectID: "proj-1",
				Title:     "Muted Ephemeral",
				Harness:   protocol.HarnessCodex,
				Status:    protocol.SessionWaitingApproval,
				Ephemeral: true,
				Muted:     true,
				UpdatedAt: now,
			},
		},
		Approvals: map[string][]protocol.ApprovalRequest{
			"sess-ephem-muted": {
				{
					ApprovalID: "appr-muted-1",
					SessionID:  "sess-ephem-muted",
					Kind:       protocol.ApprovalCommand,
					Title:      "Run ls",
					Command:    "ls",
					CreatedAt:  now,
				},
			},
		},
	}
	liveMuted := ComputeLiveActivityState(mutedEphemSnap)
	if liveMuted.Active || liveMuted.PendingApprovalCount != 0 || len(liveMuted.Rows) != 0 {
		t.Fatalf("muted ephemeral approval misclassified as orphan: %+v", liveMuted)
	}
}

func TestPoolWorktreeCountsAndAutoBackfillSkipEphemeral(t *testing.T) {
	now := time.Date(2026, 12, 14, 14, 30, 0, 0, time.UTC)

	// Part A: WorktreeSessionCounts & ProjectWorktreeSessionCounts exclude ephemeral sessions.
	pCounts := NewPool(PoolOptions{})
	defer pCounts.Close()

	pCounts.mu.Lock()
	pCounts.proj.worktrees["proj-1"] = []protocol.WorktreeInfo{
		{ID: "wt-main", ProjectID: "proj-1", Name: "main", Branch: "main", IsMain: true},
		{ID: "wt-feat", ProjectID: "proj-1", Name: "feat", Branch: "feat/x", IsMain: false},
	}
	for _, s := range []protocol.Session{
		{ID: "sess-main-idle", HostID: "host-wt", ProjectID: "proj-1", WorktreeID: "", Status: protocol.SessionIdle, UpdatedAt: now},
		{ID: "sess-main-ephem", HostID: "host-wt", ProjectID: "proj-1", WorktreeID: "", Status: protocol.SessionIdle, Ephemeral: true, UpdatedAt: now},
		{ID: "sess-feat-run", HostID: "host-wt", ProjectID: "proj-1", WorktreeID: "wt-feat", Status: protocol.SessionRunning, UpdatedAt: now},
		{ID: "sess-feat-ephem-done", HostID: "host-wt", ProjectID: "proj-1", WorktreeID: "wt-feat", Status: protocol.SessionIdle, Ephemeral: true, UpdatedAt: now},
		{ID: "sess-feat-ephem-run", HostID: "host-wt", ProjectID: "proj-1", WorktreeID: "wt-feat", Status: protocol.SessionRunning, Ephemeral: true, UpdatedAt: now},
	} {
		pCounts.proj.upsertAuthoritativeSession(s, true)
	}
	pCounts.mu.Unlock()

	if total, running := pCounts.WorktreeSessionCounts("wt-feat"); total != 1 || running != 1 {
		t.Fatalf("WorktreeSessionCounts(wt-feat) = (%d, %d), want (1, 1)", total, running)
	}
	if total, running := pCounts.WorktreeSessionCounts("wt-main"); total != 1 || running != 0 {
		t.Fatalf("WorktreeSessionCounts(wt-main) = (%d, %d), want (1, 0)", total, running)
	}
	if total, running, has := pCounts.ProjectWorktreeSessionCounts("proj-1", "wt-feat"); total != 1 || running != 1 || !has {
		t.Fatalf("ProjectWorktreeSessionCounts(wt-feat) = (%d, %d, %v), want (1, 1, true)", total, running, has)
	}
	if total, running, has := pCounts.ProjectWorktreeSessionCounts("proj-1", "wt-main"); total != 1 || running != 0 || !has {
		t.Fatalf("ProjectWorktreeSessionCounts(wt-main) = (%d, %d, %v), want (1, 0, true)", total, running, has)
	}

	// Part B: HydrateHostWorkspace, HasIncompleteSessionTimelines, and ResumeConnections skip ephemeral timelines.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	const hostID = "host-roles"
	normEv5, _ := protocol.NewEventEnvelope(5, 5, "sess-normal", "turn-1", now, protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  "turn-1",
		Prompt:  "Initial prompt",
		Harness: protocol.HarnessCodex,
	})
	normEv10, _ := protocol.NewEventEnvelope(10, 10, "sess-normal", "turn-2", now.Add(time.Second), protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  "turn-2",
		Prompt:  "Resume prompt",
		Harness: protocol.HarnessCodex,
	})
	mock := &rolesMockServer{
		token: "tok-test",
		sessions: []protocol.Session{
			{
				ID:        "sess-normal",
				HostID:    hostID,
				ProjectID: "proj-1",
				Title:     "Normal Session",
				Harness:   protocol.HarnessCodex,
				Status:    protocol.SessionIdle,
				LastSeq:   5,
				UpdatedAt: now,
			},
			{
				ID:        "sess-ephem",
				HostID:    hostID,
				ProjectID: "proj-1",
				Title:     "Ephemeral Subagent",
				Harness:   protocol.HarnessCodex,
				Status:    protocol.SessionIdle,
				Ephemeral: true,
				LastSeq:   5,
				UpdatedAt: now,
			},
		},
		replayEvents: map[string][]protocol.EventEnvelope{
			"sess-normal": {*normEv5},
		},
	}
	wsURL := mock.start(t)

	pool := NewPool(PoolOptions{DisableAutoReconnect: true})
	defer pool.Close()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      hostID,
		Name:    "roles-box",
		Mode:    protocol.TransportLocal,
		Address: wsURL,
	}, "tok-test"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, hostID); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	if err := pool.HydrateHostWorkspace(ctx, hostID); err != nil {
		t.Fatalf("HydrateHostWorkspace: %v", err)
	}

	mock.mu.Lock()
	replayedAfterHydrate := append([]string(nil), mock.replayedSIDs...)
	mock.replayedSIDs = nil
	mock.mu.Unlock()

	sawNormal := false
	for _, sid := range replayedAfterHydrate {
		if sid == "sess-ephem" {
			t.Fatalf("HydrateHostWorkspace unexpectedly backfilled ephemeral session timeline: %v", replayedAfterHydrate)
		}
		if sid == "sess-normal" {
			sawNormal = true
		}
	}
	if !sawNormal {
		t.Fatalf("HydrateHostWorkspace did not backfill normal session timeline: %v", replayedAfterHydrate)
	}
	if pool.HasIncompleteSessionTimelines(hostID) {
		t.Fatal("HasIncompleteSessionTimelines returned true despite only ephemeral session remaining unbackfilled")
	}

	// Mark both normal and ephemeral timelines incomplete again, then trigger ResumeConnections.
	mock.mu.Lock()
	mock.replayEvents["sess-normal"] = []protocol.EventEnvelope{*normEv5, *normEv10}
	mock.mu.Unlock()
	pool.mu.Lock()
	pool.proj.sessionBackfilled["sess-normal"] = false
	sNorm := pool.proj.sessions["sess-normal"]
	sNorm.LastSeq = 10
	pool.proj.sessions["sess-normal"] = sNorm
	pool.proj.sessionBackfilled["sess-ephem"] = false
	sEphem := pool.proj.sessions["sess-ephem"]
	sEphem.LastSeq = 10
	pool.proj.sessions["sess-ephem"] = sEphem
	pool.mu.Unlock()

	pool.ResumeConnections(ctx)
	pool.probeWG.Wait()

	mock.mu.Lock()
	replayedAfterResume := append([]string(nil), mock.replayedSIDs...)
	mock.mu.Unlock()

	sawNormalResume := false
	for _, sid := range replayedAfterResume {
		if sid == "sess-ephem" {
			t.Fatalf("ResumeConnections unexpectedly backfilled ephemeral session timeline: %v", replayedAfterResume)
		}
		if sid == "sess-normal" {
			sawNormalResume = true
		}
	}
	if !sawNormalResume {
		t.Fatalf("ResumeConnections did not backfill incomplete normal session timeline: %v", replayedAfterResume)
	}
}
