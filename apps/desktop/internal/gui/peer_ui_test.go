package gui_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/apps/desktop/internal/gui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/config"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

type peerMockDaemon struct {
	mu               sync.Mutex
	hostID           string
	projects         []protocol.Project
	worktrees        map[string][]protocol.WorktreeInfo
	sessions         []protocol.Session
	archivedSessions []protocol.Session
	timelines        map[string][]protocol.EventEnvelope
	presences        []protocol.PeerPresence
	overlaps         []protocol.FileOverlap
	peerMessages     []protocol.PeerMessage
	policy           protocol.PeerPolicy

	listPeersCalls    atomic.Int32
	listMessagesCalls atomic.Int32
	policyGetCalls    atomic.Int32
	policySetCalls    atomic.Int32
	lastPolicySet     protocol.PeerPolicySetParams
	failPolicySet     atomic.Bool

	streamMu  sync.Mutex
	activeSrv *pipeJSONStream
}

func newPeerMockDaemon(hostID string) *peerMockDaemon {
	now := time.Now().UTC().Truncate(time.Millisecond)
	return &peerMockDaemon{
		hostID: hostID,
		projects: []protocol.Project{
			{
				ID:            "proj-peer",
				HostID:        hostID,
				Name:          "skein-peer",
				RootPath:      "/workspace/skein-peer",
				DefaultBranch: "main",
				CreatedAt:     now.Add(-10 * time.Minute),
				UpdatedAt:     now,
			},
		},
		worktrees: map[string][]protocol.WorktreeInfo{
			"proj-peer": {
				{
					ID:        "wt-main",
					ProjectID: "proj-peer",
					Name:      "main",
					Path:      "/workspace/skein-peer",
					Branch:    "main",
					IsMain:    true,
				},
				{
					ID:         "wt-alpha",
					ProjectID:  "proj-peer",
					Name:       "wt-alpha",
					Path:       "/workspace/skein-peer/.wt/alpha",
					Branch:     "feat/alpha",
					BaseBranch: "main",
				},
				{
					ID:         "wt-beta",
					ProjectID:  "proj-peer",
					Name:       "wt-beta",
					Path:       "/workspace/skein-peer/.wt/beta",
					Branch:     "feat/beta",
					BaseBranch: "main",
				},
			},
		},
		sessions: []protocol.Session{
			{
				ID:         "sess-alpha",
				ProjectID:  "proj-peer",
				WorktreeID: "wt-alpha",
				HostID:     hostID,
				Title:      "Alpha Router Refactor",
				Harness:    protocol.HarnessCodex,
				Model:      "gpt-5.3-codex",
				AccessMode: protocol.AccessAsk,
				Status:     protocol.SessionIdle,
				CreatedAt:  now.Add(-3 * time.Minute),
				UpdatedAt:  now.Add(-1 * time.Minute),
			},
			{
				ID:         "sess-beta",
				ProjectID:  "proj-peer",
				WorktreeID: "wt-beta",
				HostID:     hostID,
				Title:      "Beta Handler Tests",
				Harness:    protocol.HarnessOMP,
				Model:      "anthropic/claude-opus-4-6",
				AccessMode: protocol.AccessAsk,
				Status:     protocol.SessionIdle,
				CreatedAt:  now.Add(-2 * time.Minute),
				UpdatedAt:  now.Add(-30 * time.Second),
			},
			{
				ID:         "sess-clean",
				ProjectID:  "proj-peer",
				WorktreeID: "wt-main",
				HostID:     hostID,
				Title:      "Clean Docs Thread",
				Harness:    protocol.HarnessOpenCode,
				Model:      "anthropic/claude-sonnet-4-5",
				AccessMode: protocol.AccessAsk,
				Status:     protocol.SessionIdle,
				CreatedAt:  now.Add(-4 * time.Minute),
				UpdatedAt:  now.Add(-2 * time.Minute),
			},
		},
		timelines: make(map[string][]protocol.EventEnvelope),
		presences: []protocol.PeerPresence{
			{
				SessionID:    "sess-alpha",
				ProjectID:    "proj-peer",
				Title:        "Alpha Router Refactor",
				Harness:      protocol.HarnessCodex,
				WorktreeID:   "wt-alpha",
				Branch:       "feat/alpha",
				Status:       protocol.SessionIdle,
				TouchedFiles: []string{"internal/daemon/router.go"},
				UpdatedAt:    now,
			},
			{
				SessionID:    "sess-beta",
				ProjectID:    "proj-peer",
				Title:        "Beta Handler Tests",
				Harness:      protocol.HarnessOMP,
				WorktreeID:   "wt-beta",
				Branch:       "feat/beta",
				Status:       protocol.SessionIdle,
				TouchedFiles: []string{"internal/daemon/router.go"},
				UpdatedAt:    now,
			},
		},
		overlaps: []protocol.FileOverlap{
			{
				ProjectID:     "proj-peer",
				FilePath:      "internal/daemon/router.go",
				SessionIDs:    []string{"sess-alpha", "sess-beta"},
				SessionTitles: []string{"Alpha Router Refactor", "Beta Handler Tests"},
				Branches:      []string{"feat/alpha", "feat/beta"},
				SameWorktree:  false,
				DetectedAt:    now,
			},
		},
		policy: protocol.DefaultPeerPolicy(),
	}
}

func (m *peerMockDaemon) Mode() protocol.TransportMode { return protocol.TransportLocal }

func (m *peerMockDaemon) Dial(_ context.Context, _ transport.EndpointConfig) (transport.Stream, error) {
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	cli := &pipeJSONStream{r: s2cR, w: c2sW}
	srv := &pipeJSONStream{r: c2sR, w: s2cW}
	go m.serve(srv)
	return cli, nil
}

func (m *peerMockDaemon) PushEvent(ev protocol.EventEnvelope) {
	m.streamMu.Lock()
	srv := m.activeSrv
	m.streamMu.Unlock()
	if srv == nil {
		return
	}
	notif, err := protocol.NewNotification(protocol.NotifyEvent, ev)
	if err != nil {
		return
	}
	raw, err := json.Marshal(notif)
	if err != nil {
		return
	}
	_ = srv.WriteFrame(context.Background(), raw)
}

func (m *peerMockDaemon) serve(s *pipeJSONStream) {
	defer s.Close()
	m.streamMu.Lock()
	m.activeSrv = s
	m.streamMu.Unlock()
	defer func() {
		m.streamMu.Lock()
		if m.activeSrv == s {
			m.activeSrv = nil
		}
		m.streamMu.Unlock()
	}()

	ctx := context.Background()
	for {
		frame, err := s.ReadFrame(ctx)
		if err != nil {
			return
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(frame, &req); err != nil {
			continue
		}
		writeOK := func(res any) {
			resp, _ := json.Marshal(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result":  res,
			})
			_ = s.WriteFrame(ctx, resp)
		}

		switch req.Method {
		case protocol.MethodAuthHandshake:
			m.mu.Lock()
			var maxSeq uint64
			for _, evs := range m.timelines {
				for _, ev := range evs {
					if ev.Seq > maxSeq {
						maxSeq = ev.Seq
					}
				}
			}
			m.mu.Unlock()
			writeOK(protocol.AuthHandshakeResponse{
				DaemonVersion: "0.1.0-test",
				SchemaVersion: protocol.SchemaVersion,
				HostID:        m.hostID,
				HostName:      "local",
				CurrentSeq:    maxSeq,
				ZeroTelemetry: true,
			})
		case protocol.MethodEventsReplay:
			m.mu.Lock()
			var replay []protocol.EventEnvelope
			var maxSeq uint64
			for _, evs := range m.timelines {
				for _, ev := range evs {
					replay = append(replay, ev)
					if ev.Seq > maxSeq {
						maxSeq = ev.Seq
					}
				}
			}
			m.mu.Unlock()
			writeOK(protocol.ReplayEventsResult{
				Events:     replay,
				CurrentSeq: maxSeq,
				HasMore:    false,
			})
		case protocol.MethodEventsSubscribe:
			writeOK(map[string]any{"subscribed": true})
		case protocol.MethodProjectList:
			m.mu.Lock()
			projs := append([]protocol.Project(nil), m.projects...)
			m.mu.Unlock()
			writeOK(map[string]any{"projects": projs})
		case protocol.MethodWorktreeList:
			var p struct {
				ProjectID string `json:"project_id"`
			}
			_ = json.Unmarshal(req.Params, &p)
			m.mu.Lock()
			wts := append([]protocol.WorktreeInfo(nil), m.worktrees[p.ProjectID]...)
			m.mu.Unlock()
			writeOK(map[string]any{"worktrees": wts})
		case protocol.MethodWorktreeDiff:
			writeOK(protocol.DiffUpdatedPayload{})
		case protocol.MethodWorktreeBranches:
			writeOK(map[string]any{"branches": []protocol.BranchRef{}})
		case protocol.MethodSessionList:
			var p struct {
				IncludeArchived bool `json:"include_archived"`
			}
			_ = json.Unmarshal(req.Params, &p)
			m.mu.Lock()
			list := append([]protocol.Session(nil), m.sessions...)
			if p.IncludeArchived && len(m.archivedSessions) > 0 {
				list = append(list, m.archivedSessions...)
			}
			m.mu.Unlock()
			writeOK(map[string]any{"sessions": list})
		case protocol.MethodApprovalList:
			writeOK(map[string]any{"approvals": []protocol.ApprovalRequest{}})
		case protocol.MethodPeerList:
			m.listPeersCalls.Add(1)
			m.mu.Lock()
			res := protocol.PeerListResult{
				ProjectID: "proj-peer",
				Peers:     append([]protocol.PeerPresence(nil), m.presences...),
				Overlaps:  append([]protocol.FileOverlap(nil), m.overlaps...),
				Policy:    m.policy,
			}
			m.mu.Unlock()
			writeOK(res)
		case protocol.MethodPeerMessages:
			m.listMessagesCalls.Add(1)
			m.mu.Lock()
			msgs := append([]protocol.PeerMessage(nil), m.peerMessages...)
			m.mu.Unlock()
			writeOK(protocol.PeerMessagesResult{Messages: msgs})
		case protocol.MethodPeerPolicyGet:
			m.policyGetCalls.Add(1)
			m.mu.Lock()
			pol := m.policy
			m.mu.Unlock()
			writeOK(protocol.PeerPolicyGetResult{
				Policy:    pol,
				Inherited: true,
			})
		case protocol.MethodPeerPolicySet:
			var p protocol.PeerPolicySetParams
			_ = json.Unmarshal(req.Params, &p)
			m.policySetCalls.Add(1)
			if m.failPolicySet.Load() {
				resp, _ := json.Marshal(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"error":   protocol.NewPeerScopeDeniedError("policy update rejected by mock daemon", nil),
				})
				_ = s.WriteFrame(ctx, resp)
				continue
			}
			m.mu.Lock()
			m.lastPolicySet = p
			if p.Policy != nil && p.Policy.Valid() {
				m.policy.Policy = *p.Policy
			}
			if p.Ambient != nil && p.Ambient.Valid() {
				m.policy.Ambient = *p.Ambient
			}
			if p.SteerOnConflict != nil {
				m.policy.SteerOnConflict = *p.SteerOnConflict
			}
			updated := m.policy
			m.mu.Unlock()
			writeOK(protocol.PeerPolicySetResult{
				ProjectID: p.ProjectID,
				Policy:    updated,
			})
		default:
			writeOK(map[string]any{"ok": true})
		}
	}
}

func connectPeerMockPool(t *testing.T, mock *peerMockDaemon) *client.Pool {
	t.Helper()
	pool := client.NewPool(client.PoolOptions{
		DisableAutoReconnect: true,
		LocalDialer:          mock,
	})
	if err := pool.AddHost(protocol.HostInfo{
		ID:            mock.hostID,
		Name:          "local",
		Mode:          protocol.TransportLocal,
		Address:       "mock://peer-local",
		ZeroTelemetry: true,
	}, "tok-peer-test"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := pool.ConnectHost(ctx, mock.hostID); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	return pool
}

func hydratePeerWorkspace(t *testing.T, pool *client.Pool, hostID string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := pool.ListProjects(ctx, hostID); err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	if _, err := pool.ListWorktrees(ctx, hostID, "proj-peer"); err != nil {
		t.Fatalf("ListWorktrees: %v", err)
	}
	if _, err := pool.ListSessions(ctx, hostID, "proj-peer", false); err != nil {
		t.Fatalf("ListSessions: %v", err)
	}
	pool.RefreshHostPeers(ctx, hostID)
	if _, err := pool.ListPeerMessages(ctx, hostID, protocol.PeerMessagesParams{ProjectID: "proj-peer", Limit: 100}); err != nil {
		t.Fatalf("ListPeerMessages: %v", err)
	}
}

func TestPeerAutoConnectRefreshHydratesPeers(t *testing.T) {
	homeDir := t.TempDir()
	healthSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer healthSrv.Close()

	listenAddr := strings.TrimPrefix(healthSrv.URL, "http://")
	if err := config.WriteDaemonEndpoint(homeDir, protocol.DaemonEndpointFile{
		PID:           os.Getpid(),
		ListenAddr:    listenAddr,
		WSURL:         "ws://" + listenAddr + "/ws",
		Token:         "tok-peer-autoconnect",
		DaemonVersion: "0.1.0-test",
		SchemaVersion: protocol.SchemaVersion,
		StartedAt:     time.Now().UTC(),
	}); err != nil {
		t.Fatalf("WriteDaemonEndpoint: %v", err)
	}

	mock := newPeerMockDaemon("host-local")
	mock.policy.Policy = protocol.PeerPolicyAskOnWake
	mock.peerMessages = []protocol.PeerMessage{
		{
			ID:            "pmsg-boot",
			ProjectID:     "proj-peer",
			FromSessionID: "sess-alpha",
			FromHarness:   protocol.HarnessCodex,
			FromBranch:    "feat/alpha",
			ToSessionID:   "sess-beta",
			Kind:          protocol.PeerMsgInfo,
			Body:          "Hydrated via refreshHostWorkspace",
			CreatedAt:     time.Now().UTC(),
		},
	}

	pool := client.NewPool(client.PoolOptions{
		DisableAutoReconnect: true,
		LocalDialer:          mock,
	})
	defer pool.Close()

	app := gui.New(gui.Options{
		Headless:         true,
		InitialLocale:    "en-US",
		Pool:             pool,
		HomeDir:          homeDir,
		AutoConnectLocal: true,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return mock.policyGetCalls.Load() >= 1 &&
			mock.listPeersCalls.Load() >= 1 &&
			mock.listMessagesCalls.Load() >= 1 &&
			app.PeerPolicyMode() == protocol.PeerPolicyAskOnWake &&
			!tt.HasText("Connecting to local daemon…")
	}, "refreshHostWorkspace to hydrate peer policy, presences, overlaps, and messages")

	if !tt.HasText("⚠\uFE0E 1") {
		t.Fatalf("expected hydrated overlap warning badge '⚠\\uFE0E 1'; texts=%v", tt.Texts())
	}
}

func TestPeerHydrationSidebarOverlapAndZeroNoise(t *testing.T) {
	mock := newPeerMockDaemon("host-local")
	pool := connectPeerMockPool(t, mock)
	defer pool.Close()
	hydratePeerWorkspace(t, pool, "host-local")

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)
	app.SyncFromPool()
	tt.Frame()

	// Verify overlap warning badge renders in Attention view for overlapping threads
	// and does NOT render for clean threads (Less Noise invariant).
	wantAlphaTip := "⚠\uFE0E 1 · 1 file overlap: internal/daemon/router.go (feat/beta)"
	wantBetaTip := "⚠\uFE0E 1 · 1 file overlap: internal/daemon/router.go (feat/alpha)"
	if !tt.HasText(wantAlphaTip) {
		t.Fatalf("expected Attention sidebar overlap badge/label %q; texts=%v", wantAlphaTip, tt.Texts())
	}
	if !tt.HasText(wantBetaTip) {
		t.Fatalf("expected Attention sidebar overlap badge/label %q; texts=%v", wantBetaTip, tt.Texts())
	}
	// Clean thread has 0 overlaps: only 2 badges exist (sess-alpha and sess-beta), never 3.
	// In MyGo 1.0, Tester.Texts() emits both the rendered text ("⚠︎ 1") and the accessible
	// Label ("⚠︎ 1 · ...") of each labeled ui.Text element; verify both appear exactly twice.
	overlapTextCount, overlapLabelCount := 0, 0
	for _, txt := range tt.Texts() {
		if txt == "⚠\uFE0E 1" {
			overlapTextCount++
		} else if strings.HasPrefix(txt, "⚠\uFE0E 1 · ") {
			overlapLabelCount++
		}
	}
	if overlapTextCount != 2 || overlapLabelCount != 2 {
		t.Fatalf("expected exactly 2 overlap badges (zero noise on clean thread), got text=%d label=%d", overlapTextCount, overlapLabelCount)
	}

	// Switch to Projects sidebar view and confirm badge parity + zero noise.
	if err := app.Vim().Registry().Execute(vim.ActionSidebarViewProjects, nil); err != nil {
		t.Fatalf("switch to Projects view: %v", err)
	}
	tt.Frame()
	if !tt.HasText(wantAlphaTip) {
		t.Fatalf("expected Projects sidebar overlap badge/label %q; texts=%v", wantAlphaTip, tt.Texts())
	}
	if !tt.HasText(wantBetaTip) {
		t.Fatalf("expected Projects sidebar overlap badge/label %q; texts=%v", wantBetaTip, tt.Texts())
	}
	overlapTextCount, overlapLabelCount = 0, 0
	for _, txt := range tt.Texts() {
		if txt == "⚠\uFE0E 1" {
			overlapTextCount++
		} else if strings.HasPrefix(txt, "⚠\uFE0E 1 · ") {
			overlapLabelCount++
		}
	}
	if overlapTextCount != 2 || overlapLabelCount != 2 {
		t.Fatalf("expected exactly 2 overlap badges in Projects view, got text=%d label=%d", overlapTextCount, overlapLabelCount)
	}

	// Switch to zh-CN and confirm localized tooltip text.
	if err := app.Vim().Registry().Execute(vim.ActionToggleLocale, nil); err != nil {
		t.Fatalf("toggle locale: %v", err)
	}
	tt.Frame()
	wantAlphaTipZH := "⚠\uFE0E 1 · 1 个文件碰撞：internal/daemon/router.go（feat/beta）"
	if !tt.HasText(wantAlphaTipZH) {
		t.Fatalf("expected localized zh-CN overlap badge/label %q; texts=%v", wantAlphaTipZH, tt.Texts())
	}
}

func TestPeerTimelineCardCollapsedByDefaultExpandAndJumpToThread(t *testing.T) {
	mock := newPeerMockDaemon("host-local")
	baseTS := time.Now().UTC().Add(-2 * time.Minute).Truncate(time.Millisecond)

	userPayload, _ := json.Marshal(protocol.TurnStartedPayload{
		TurnID: "turn-1",
		Prompt: "First user turn before peer message",
	})
	asstPayload, _ := json.Marshal(protocol.MessageCompletedPayload{
		MessageID: "asst-1",
		Role:      protocol.RoleAssistant,
		Content:   "Assistant response after peer question",
	})
	mock.timelines["sess-beta"] = []protocol.EventEnvelope{
		{
			Seq:       1,
			SessionID: "sess-beta",
			TurnID:    "turn-1",
			Type:      protocol.EventTurnStarted,
			Timestamp: baseTS,
			Payload:   userPayload,
		},
		{
			Seq:       2,
			SessionID: "sess-beta",
			TurnID:    "turn-1",
			Type:      protocol.EventMessageCompleted,
			Timestamp: baseTS.Add(4 * time.Second),
			Payload:   asstPayload,
		},
	}
	mock.peerMessages = []protocol.PeerMessage{
		{
			ID:            "pmsg-q1",
			ProjectID:     "proj-peer",
			FromSessionID: "sess-alpha",
			FromTitle:     "Alpha Router Refactor",
			FromHarness:   protocol.HarnessCodex,
			FromBranch:    "feat/alpha",
			ToSessionID:   "sess-beta",
			ToTitle:       "Beta Handler Tests",
			Kind:          protocol.PeerMsgQuestion,
			Body:          "Are you modifying router.go?\nSecond line detail only visible when expanded.",
			Artifacts:     []string{"internal/daemon/router.go", "pkg/protocol/entities.go"},
			DeliveredSeq:  2,
			CreatedAt:     baseTS.Add(2 * time.Second),
		},
	}

	pool := connectPeerMockPool(t, mock)
	defer pool.Close()
	hydratePeerWorkspace(t, pool, "host-local")

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)
	app.SyncFromPool()
	if !app.JumpToThread("host-local", "sess-beta") {
		t.Fatal("expected JumpToThread(sess-beta) to succeed")
	}
	tt.Frame()

	// 1. Verify chronological interleaving: First user turn -> Peer card -> Assistant response.
	texts := tt.Texts()
	joined := strings.Join(texts, "\n")
	idxFirst := strings.Index(joined, "First user turn before peer message")
	idxPeer := strings.Index(joined, "[codex · feat/alpha]")
	idxAfter := strings.Index(joined, "Assistant response after peer question")
	if idxFirst < 0 || idxPeer < 0 || idxAfter < 0 || !(idxFirst < idxPeer && idxPeer < idxAfter) {
		t.Fatalf("expected peer card interleaved chronologically between normal messages; idxFirst=%d idxPeer=%d idxAfter=%d",
			idxFirst, idxPeer, idxAfter)
	}

	// 2. Collapsed by default: direction badge, sender tag, kind badge, and joined
	//    multi-line preview are visible; artifacts & Jump button stay hidden.
	for _, want := range []string{
		"[codex · feat/alpha]",
		"question",
		"↘ Received",
		"Are you modifying router.go? Second line detail only visible when expanded.",
	} {
		if !tt.HasText(want) {
			t.Fatalf("expected collapsed PeerCard to show %q; texts=%v", want, texts)
		}
	}
	for _, hidden := range []string{"pkg/protocol/entities.go", "Jump to thread"} {
		if tt.HasText(hidden) {
			t.Fatalf("expected collapsed PeerCard to hide %q by default", hidden)
		}
	}

	// 3. Click PeerCard header to expand: full body, artifacts, and Jump to thread button appear.
	if err := tt.Click("Expand peer message from [codex · feat/alpha]"); err != nil {
		t.Fatalf("click PeerCard expand toggle: %v", err)
	}
	tt.Frame()
	for _, want := range []string{
		"Second line detail only visible when expanded.",
		"Artifacts",
		"pkg/protocol/entities.go",
		"Jump to thread ↗",
	} {
		if !tt.HasText(want) {
			t.Fatalf("expected expanded PeerCard to show %q; texts=%v", want, tt.Texts())
		}
	}

	// Verify zh-CN labels while expanded.
	if err := app.Vim().Registry().Execute(vim.ActionToggleLocale, nil); err != nil {
		t.Fatalf("toggle locale to zh-CN: %v", err)
	}
	tt.Frame()
	for _, wantZH := range []string{"提问", "相关产物", "跳转到对话 ↗"} {
		if !tt.HasText(wantZH) {
			t.Fatalf("expected zh-CN expanded PeerCard to show %q; texts=%v", wantZH, tt.Texts())
		}
	}

	// 4. Click Jump to thread button -> switches active thread to sender sess-alpha!
	if err := tt.Click("跳转到对话 ↗"); err != nil {
		t.Fatalf("click Jump to thread: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Alpha Router Refactor") || app.Vim().ActiveTarget() != "sess-alpha" {
		t.Fatalf("expected Jump to thread to switch active thread to sess-alpha, activeTarget=%q", app.Vim().ActiveTarget())
	}
}

func TestPeerSettingsPolicyAndDeltaToggleLiveAndPersisted(t *testing.T) {
	homeDir := t.TempDir()
	cfgMgr, _, err := config.NewManager(homeDir)
	if err != nil {
		t.Fatalf("config.NewManager: %v", err)
	}

	mock := newPeerMockDaemon("host-local")
	pool := connectPeerMockPool(t, mock)
	defer pool.Close()
	hydratePeerWorkspace(t, pool, "host-local")

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
		ConfigMgr:     cfgMgr,
		HomeDir:       homeDir,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 960)
	app.SyncFromPool()
	tt.Frame()

	// Open Settings (General page is default).
	if err := tt.Click("Settings"); err != nil {
		t.Fatalf("open Settings: %v", err)
	}
	tt.Frame()

	// Filter to peer settings so controls are always in viewport even on compact heights.
	if err := tt.Click("Filter settings…"); err != nil {
		t.Fatalf("focus settings filter: %v", err)
	}
	tt.Type("peer")
	tt.Frame()

	for _, want := range []string{
		"Collaboration Policy",
		"Off",
		"Completely isolated. Sibling sessions do not share file-overlap alerts, context updates, or peer messages.",
		"Ambient Read",
		"Read-only awareness. Sessions can read any sibling and see file overlaps among working sessions, without messaging or waking peers.",
		"Ask on Wake",
		"Ask before waking a working peer. Working sessions can request help from other working sessions with your approval; non-working sessions remain read-only.",
		"Auto",
		"Autonomous working-peer handshakes. Working sessions automatically notify, wake, and coordinate on shared files; non-working sessions remain read-only.",
		"Sibling Context Updates",
	} {
		if !tt.HasText(want) {
			t.Fatalf("expected Peer Collaboration settings row text %q; texts=%v", want, tt.Texts())
		}
	}
	if app.PeerPolicyMode() != protocol.PeerPolicyAutoCollaborate || app.PeerAmbientMode() != protocol.PeerAmbientDelta || !app.PeerSteerOnConflict() {
		t.Fatalf("unexpected default peer policy state: policy=%s ambient=%s steer=%v", app.PeerPolicyMode(), app.PeerAmbientMode(), app.PeerSteerOnConflict())
	}

	// 1. Switch collaboration policy to Ask on Wake -> updates live pool & persists config.toml.
	if err := tt.Click("Ask on Wake"); err != nil {
		t.Fatalf("click Ask on Wake: %v", err)
	}
	waitForCondition(t, tt, 2*time.Second, func() bool {
		return mock.policySetCalls.Load() >= 1
	}, "peer.policy.set RPC after clicking Ask on Wake")

	if app.PeerPolicyMode() != protocol.PeerPolicyAskOnWake {
		t.Fatalf("expected PeerPolicyAskOnWake, got %s", app.PeerPolicyMode())
	}
	mock.mu.Lock()
	gotPolicy := mock.policy.Policy
	mock.mu.Unlock()
	if gotPolicy != protocol.PeerPolicyAskOnWake {
		t.Fatalf("expected mock daemon policy AskOnWake, got %s", gotPolicy)
	}

	// 2. Toggle Sibling Context Updates switch OFF -> updates live pool & persists config.toml.
	ambientSwitch := requireAccess(t, tt, ui.RoleSwitch, "Sibling Context Updates")
	tt.ClickAt(ui.Point{X: ambientSwitch.Bounds.X + ambientSwitch.Bounds.W/2, Y: ambientSwitch.Bounds.Y + ambientSwitch.Bounds.H/2})
	waitForCondition(t, tt, 2*time.Second, func() bool {
		if mock.policySetCalls.Load() < 2 {
			return false
		}
		b, rErr := os.ReadFile(filepath.Join(homeDir, config.ConfigFileName))
		return rErr == nil && strings.Contains(string(b), `policy = "ask_on_wake"`) && strings.Contains(string(b), `ambient = "off"`)
	}, "peer.policy.set RPC and config.toml persistence after toggling Sibling Context Updates")

	if app.PeerAmbientMode() != protocol.PeerAmbientOff {
		t.Fatalf("expected PeerAmbientOff, got %s", app.PeerAmbientMode())
	}
	mock.mu.Lock()
	gotAmbient := mock.policy.Ambient
	mock.mu.Unlock()
	if gotAmbient != protocol.PeerAmbientOff {
		t.Fatalf("expected mock daemon ambient off, got %s", gotAmbient)
	}

	// 3. Verify config.toml persistence and clean reload with zero diagnostics.
	cfgBytes, err := os.ReadFile(filepath.Join(homeDir, config.ConfigFileName))
	if err != nil {
		t.Fatalf("read config.toml: %v", err)
	}
	cfgText := string(cfgBytes)
	if !strings.Contains(cfgText, `policy = "ask_on_wake"`) || !strings.Contains(cfgText, `ambient = "off"`) {
		t.Fatalf("expected config.toml to persist peer policy & ambient; got:\n%s", cfgText)
	}
	snap, diags, reloadErr := cfgMgr.Reload()
	if reloadErr != nil || len(diags) > 0 {
		t.Fatalf("expected clean config.toml reload, err=%v diags=%+v", reloadErr, diags)
	}
	if snap.Config.Peer.Policy != string(protocol.PeerPolicyAskOnWake) || snap.Config.Peer.Ambient != string(protocol.PeerAmbientOff) {
		t.Fatalf("unexpected reloaded peer config: %+v", snap.Config.Peer)
	}
}

func TestPeerLifecycleHooksDeduplicationAndEdgeTrigger(t *testing.T) {
	mock := newPeerMockDaemon("host-local")
	now := time.Now().UTC().Truncate(time.Millisecond)
	mock.peerMessages = []protocol.PeerMessage{
		{
			ID:            "pmsg-hist",
			ProjectID:     "proj-peer",
			FromSessionID: "sess-alpha",
			ToSessionID:   "sess-beta",
			Kind:          protocol.PeerMsgInfo,
			Body:          "Historical message present at startup",
			DeliveredSeq:  1,
			CreatedAt:     now.Add(-1 * time.Minute),
		},
	}

	pool := connectPeerMockPool(t, mock)
	defer pool.Close()
	hydratePeerWorkspace(t, pool, "host-local")

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	var hookMu sync.Mutex
	var peerMsgHooks []map[string]string
	var overlapHooks []map[string]string
	app.Vim().AddHookListener("test.peer.hooks", func(event vim.HookEvent, meta map[string]string) error {
		hookMu.Lock()
		defer hookMu.Unlock()
		switch event {
		case vim.HookPeerMessageReceived:
			peerMsgHooks = append(peerMsgHooks, meta)
		case vim.HookFileOverlapDetected:
			overlapHooks = append(overlapHooks, meta)
		}
		return nil
	})

	tt := ui.NewTester(app.View, 1380, 860)
	// First sync already ran inside gui.New; re-syncing same state must NOT fire historical hooks.
	app.SyncFromPool()
	tt.Frame()

	hookMu.Lock()
	if len(peerMsgHooks) != 0 || len(overlapHooks) != 0 {
		t.Fatalf("expected 0 hooks on initial historical state, got peerMsg=%d overlap=%d", len(peerMsgHooks), len(overlapHooks))
	}
	hookMu.Unlock()

	// 1. Push a brand-new peer message -> emits PeerMessageReceived exactly once.
	liveMsg := protocol.PeerMessage{
		ID:            "pmsg-live-1",
		ProjectID:     "proj-peer",
		FromSessionID: "sess-alpha",
		FromHarness:   protocol.HarnessCodex,
		FromBranch:    "feat/alpha",
		ToSessionID:   "sess-beta",
		Kind:          protocol.PeerMsgQuestion,
		Body:          "Can we coordinate schema.sql?",
		CreatedAt:     now.Add(5 * time.Second),
	}
	pmsgRaw, _ := json.Marshal(protocol.PeerMessagePayload{Message: liveMsg})
	mock.PushEvent(protocol.EventEnvelope{
		Seq:       0, // Unsequenced live peer event
		SessionID: "sess-beta",
		Type:      protocol.EventPeerMessage,
		Timestamp: now.Add(5 * time.Second),
		Payload:   pmsgRaw,
	})
	waitForCondition(t, tt, 2*time.Second, func() bool {
		hookMu.Lock()
		defer hookMu.Unlock()
		return len(peerMsgHooks) == 1
	}, "HookPeerMessageReceived for pmsg-live-1")

	hookMu.Lock()
	if peerMsgHooks[0]["message_id"] != "pmsg-live-1" || peerMsgHooks[0]["session_id"] != "sess-beta" || peerMsgHooks[0]["from_session_id"] != "sess-alpha" {
		t.Fatalf("unexpected HookPeerMessageReceived meta: %+v", peerMsgHooks[0])
	}
	hookMu.Unlock()

	// Re-emit same message ID with ReadAt set -> must NOT duplicate hook!
	readAt := now.Add(6 * time.Second)
	liveMsgRead := liveMsg
	liveMsgRead.ReadAt = &readAt
	pmsgReadRaw, _ := json.Marshal(protocol.PeerMessagePayload{Message: liveMsgRead})
	mock.PushEvent(protocol.EventEnvelope{
		Seq:       0,
		SessionID: "sess-beta",
		Type:      protocol.EventPeerMessage,
		Timestamp: readAt,
		Payload:   pmsgReadRaw,
	})
	time.Sleep(50 * time.Millisecond)
	app.SyncFromPool()
	tt.Frame()

	hookMu.Lock()
	if len(peerMsgHooks) != 1 {
		t.Fatalf("expected deduplicated HookPeerMessageReceived count=1 after ReadAt update, got %d", len(peerMsgHooks))
	}
	hookMu.Unlock()

	// 2. Push overlap update adding a NEW file collision alongside existing router.go ->
	//    edge-triggered HookFileOverlapDetected fires ONLY for the new collision.
	ovList := append(append([]protocol.FileOverlap(nil), mock.overlaps...), protocol.FileOverlap{
		ProjectID:     "proj-peer",
		FilePath:      "internal/store/schema.sql",
		SessionIDs:    []string{"sess-alpha", "sess-beta"},
		SessionTitles: []string{"Alpha Router Refactor", "Beta Handler Tests"},
		Branches:      []string{"feat/alpha", "feat/beta"},
		DetectedAt:    now.Add(10 * time.Second),
	})
	ovRaw, _ := json.Marshal(protocol.PeerOverlapUpdatedPayload{
		ProjectID: "proj-peer",
		Overlaps:  ovList,
	})
	mock.PushEvent(protocol.EventEnvelope{
		Seq:       0,
		Type:      protocol.EventPeerOverlapUpdated,
		Timestamp: now.Add(10 * time.Second),
		Payload:   ovRaw,
	})
	waitForCondition(t, tt, 2*time.Second, func() bool {
		hookMu.Lock()
		defer hookMu.Unlock()
		return len(overlapHooks) == 1
	}, "HookFileOverlapDetected for internal/store/schema.sql")

	hookMu.Lock()
	if overlapHooks[0]["file_path"] != "internal/store/schema.sql" || overlapHooks[0]["project_id"] != "proj-peer" {
		t.Fatalf("unexpected HookFileOverlapDetected meta: %+v", overlapHooks[0])
	}
	hookMu.Unlock()

	// Re-emitting identical overlap set must NOT trigger duplicate hook.
	mock.PushEvent(protocol.EventEnvelope{
		Seq:       0,
		Type:      protocol.EventPeerOverlapUpdated,
		Timestamp: now.Add(11 * time.Second),
		Payload:   ovRaw,
	})
	time.Sleep(50 * time.Millisecond)
	app.SyncFromPool()
	tt.Frame()

	hookMu.Lock()
	if len(overlapHooks) != 1 {
		t.Fatalf("expected edge-triggered HookFileOverlapDetected count=1 on duplicate emit, got %d", len(overlapHooks))
	}
	hookMu.Unlock()

	// Clear new overlap, then re-introduce it -> rising edge triggers once more.
	ovClearRaw, _ := json.Marshal(protocol.PeerOverlapUpdatedPayload{
		ProjectID: "proj-peer",
		Overlaps:  mock.overlaps,
	})
	mock.PushEvent(protocol.EventEnvelope{
		Seq:       0,
		Type:      protocol.EventPeerOverlapUpdated,
		Timestamp: now.Add(12 * time.Second),
		Payload:   ovClearRaw,
	})
	waitForCondition(t, tt, 2*time.Second, func() bool {
		return len(pool.Snapshot().OverlapsForSession("sess-alpha")) == 1
	}, "clearing schema.sql overlap")
	app.SyncFromPool()
	tt.Frame()

	mock.PushEvent(protocol.EventEnvelope{
		Seq:       0,
		Type:      protocol.EventPeerOverlapUpdated,
		Timestamp: now.Add(13 * time.Second),
		Payload:   ovRaw,
	})
	waitForCondition(t, tt, 2*time.Second, func() bool {
		hookMu.Lock()
		defer hookMu.Unlock()
		return len(overlapHooks) == 2
	}, "rising-edge HookFileOverlapDetected after overlap reappears")
}

func TestPeerErrorCodesBilingualLocalization(t *testing.T) {
	appEN := gui.New(gui.Options{Headless: true, InitialLocale: "en-US"})
	defer appEN.Close()
	appZH := gui.New(gui.Options{Headless: true, InitialLocale: "zh-CN"})
	defer appZH.Close()

	cases := []struct {
		name   string
		err    *protocol.RPCError
		wantEN string
		wantZH string
	}{
		{
			name:   "ERR_PEER_DISABLED",
			err:    protocol.NewPeerDisabledError("", nil),
			wantEN: "Peer collaboration is disabled",
			wantZH: "已关闭多会话协同",
		},
		{
			name:   "ERR_PEER_HOP_LIMIT_EXCEEDED",
			err:    protocol.NewPeerHopLimitError(4, 5),
			wantEN: "5/4",
			wantZH: "5/4",
		},
		{
			name:   "ERR_PEER_RATE_LIMITED",
			err:    protocol.NewPeerRateLimitedError(12, nil),
			wantEN: "12s",
			wantZH: "12 秒",
		},
		{
			name:   "ERR_PEER_SCOPE_DENIED",
			err:    protocol.NewPeerScopeDeniedError("", nil),
			wantEN: "outside the permitted project or session scope",
			wantZH: "无权跨项目或越权访问",
		},
		{
			name:   "ERR_PEER_TARGET_NOT_WORKING",
			err:    protocol.NewPeerTargetNotWorkingError("sess-idle", protocol.SessionIdle),
			wantEN: "Target session is not working (idle); non-working sessions are read-only.",
			wantZH: "目标会话当前未在运行中（idle）；非运行中会话仅支持只读查阅。",
		},
	}

	for _, tc := range cases {
		gotEN := appEN.LocalizeRPCError(tc.err)
		if !strings.Contains(gotEN, tc.wantEN) {
			t.Errorf("%s en-US = %q, want substring %q", tc.name, gotEN, tc.wantEN)
		}
		gotZH := appZH.LocalizeRPCError(tc.err)
		if !strings.Contains(gotZH, tc.wantZH) {
			t.Errorf("%s zh-CN = %q, want substring %q", tc.name, gotZH, tc.wantZH)
		}
		if gotEN == gotZH {
			t.Errorf("%s en-US and zh-CN must not be identical: %q", tc.name, gotEN)
		}
	}
}

func TestPeerQuickPickerArglessActionsAndClosedJumpTarget(t *testing.T) {
	mock := newPeerMockDaemon("host-local")
	baseTS := time.Now().UTC().Add(-2 * time.Minute).Truncate(time.Millisecond)
	mock.peerMessages = []protocol.PeerMessage{
		{
			ID:            "pmsg-live-target",
			ProjectID:     "proj-peer",
			FromSessionID: "sess-alpha",
			FromTitle:     "Alpha Router Refactor",
			FromHarness:   protocol.HarnessCodex,
			FromBranch:    "feat/alpha",
			ToSessionID:   "sess-beta",
			Kind:          protocol.PeerMsgQuestion,
			Body:          "Jumpable sibling message",
			CreatedAt:     baseTS,
		},
		{
			ID:            "pmsg-closed-target",
			ProjectID:     "proj-peer",
			FromSessionID: "sess-deleted-gone",
			FromTitle:     "Archived Worker",
			FromHarness:   protocol.HarnessAntigravity,
			FromBranch:    "feat/old",
			ToSessionID:   "sess-beta",
			Kind:          protocol.PeerMsgHandoff,
			Body:          "Handoff from closed sibling thread",
			CreatedAt:     baseTS.Add(5 * time.Second),
		},
	}

	pool := connectPeerMockPool(t, mock)
	defer pool.Close()
	hydratePeerWorkspace(t, pool, "host-local")

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)
	app.SyncFromPool()
	if !app.JumpToThread("host-local", "sess-beta") {
		t.Fatal("expected JumpToThread(sess-beta) to succeed")
	}
	tt.Frame()

	// 1. Arg-less peer.set_policy opens Settings General filtered to peer settings.
	if err := app.Vim().Registry().Execute("peer.set_policy", nil); err != nil {
		t.Fatalf("execute peer.set_policy nil: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Collaboration Policy") || !tt.HasText("Sibling Context Updates") {
		t.Fatalf("expected arg-less peer.set_policy to open filtered Settings; texts=%v", tt.Texts())
	}
	if err := app.Vim().Registry().Execute("app.settings_close", nil); err != nil {
		t.Fatalf("close settings: %v", err)
	}
	tt.Frame()

	// 2. Closed/missing sibling target renders disabled Jump button with bilingual tooltip
	//    and shows toast when executed via action.
	if err := tt.Click("Expand peer message from [" + string(protocol.HarnessAntigravity) + " · feat/old]"); err != nil {
		t.Fatalf("expand closed-target PeerCard: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Jump to thread · Sibling thread is no longer open.") {
		t.Fatalf("expected disabled Jump button accessibility label for closed target; texts=%v", tt.Texts())
	}
	if err := app.Vim().Registry().Execute("peer.jump_to_thread", map[string]string{
		"host_id":    "host-local",
		"session_id": "sess-deleted-gone",
	}); err != nil {
		t.Fatalf("execute peer.jump_to_thread missing: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Sibling thread is no longer open.") {
		t.Fatalf("expected toast feedback when jumping to closed sibling; texts=%v", tt.Texts())
	}

	// 3. Arg-less peer.jump_to_thread while focused on a PeerCard jumps directly to that sibling.
	if err := tt.Click("Expand peer message from [codex · feat/alpha]"); err != nil {
		t.Fatalf("click live PeerCard to focus it: %v", err)
	}
	tt.Frame()
	if err := app.Vim().Registry().Execute("peer.jump_to_thread", nil); err != nil {
		t.Fatalf("execute arg-less peer.jump_to_thread on focused PeerCard: %v", err)
	}
	tt.Frame()
	if app.Vim().ActiveTarget() != "sess-alpha" {
		t.Fatalf("expected arg-less peer.jump_to_thread on focused PeerCard to switch to sess-alpha, got %q", app.Vim().ActiveTarget())
	}

	// 4. Arg-less peer.jump_to_thread when NOT focused on a PeerCard opens Quick Picker on Threads tab.
	if !app.JumpToThread("host-local", "sess-clean") {
		t.Fatal("expected JumpToThread(sess-clean) to succeed")
	}
	tt.Frame()
	if err := app.Vim().Registry().Execute("peer.jump_to_thread", nil); err != nil {
		t.Fatalf("execute arg-less peer.jump_to_thread fallback: %v", err)
	}
	tt.Frame()
	if app.Vim().Mode() != vim.ModePicker || !tt.HasText("Alpha Router Refactor") {
		t.Fatalf("expected arg-less peer.jump_to_thread fallback to open Picker on Threads; mode=%s texts=%v", app.Vim().Mode(), tt.Texts())
	}
}

func TestPeerCardVimFoldFallbackVisualModeSearchAndPickerPreview(t *testing.T) {
	mock := newPeerMockDaemon("host-local")
	baseTS := time.Now().UTC().Add(-2 * time.Minute).Truncate(time.Millisecond)
	userPayload, _ := json.Marshal(protocol.TurnStartedPayload{
		TurnID: "turn-1",
		Prompt: "Opening user prompt",
	})
	mock.timelines["sess-beta"] = []protocol.EventEnvelope{
		{
			Seq:       1,
			SessionID: "sess-beta",
			TurnID:    "turn-1",
			Type:      protocol.EventTurnStarted,
			Timestamp: baseTS,
			Payload:   userPayload,
		},
	}
	mock.peerMessages = []protocol.PeerMessage{
		{
			ID:            "pmsg-vim",
			ProjectID:     "proj-peer",
			FromSessionID: "sess-alpha",
			FromTitle:     "Alpha Router Refactor",
			FromHarness:   protocol.HarnessCodex,
			FromBranch:    "feat/alpha",
			ToSessionID:   "sess-beta",
			Kind:          protocol.PeerMsgQuestion,
			Body:          "Header summary line\nHiddenNeedleToken only on line two.",
			CreatedAt:     baseTS.Add(2 * time.Second),
		},
	}
	// Also exercise empty-file overlap tooltip formatting (must not end with trailing colon).
	mock.overlaps = []protocol.FileOverlap{
		{
			ProjectID:  "proj-peer",
			FilePath:   "",
			SessionIDs: []string{"sess-alpha", "sess-beta"},
			Branches:   []string{"feat/alpha", "feat/beta"},
			DetectedAt: baseTS,
		},
	}

	pool := connectPeerMockPool(t, mock)
	defer pool.Close()
	hydratePeerWorkspace(t, pool, "host-local")

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	// Test at narrow width so sidebar Attention view exercises narrow diff-stat wrapping + overlap badge.
	tt := ui.NewTester(app.View, 1180, 820)
	app.SyncFromPool()
	if !app.JumpToThread("host-local", "sess-beta") {
		t.Fatal("expected JumpToThread(sess-beta) to succeed")
	}
	tt.Frame()

	// Verify empty-file overlap tooltip omits trailing colon.
	if !tt.HasText("⚠\uFE0E 1 · 1 file overlap (feat/alpha)") {
		t.Fatalf("expected clean no-file overlap tooltip without trailing colon; texts=%v", tt.Texts())
	}

	// 1. Collapsed PeerCard `/` search renders highlighted match snippet for line-2 needle.
	if err := app.Vim().Registry().Execute(vim.ActionSearchForward, nil); err != nil {
		t.Fatalf("open timeline search: %v", err)
	}
	tt.Frame()
	tt.Type("HiddenNeedleToken")
	tt.Frame()
	if !tt.HasText("HiddenNeedleToken") {
		t.Fatalf("expected collapsed PeerCard search snippet to surface HiddenNeedleToken; texts=%v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	// 2. Focus normal user message (index 0) and invoke `za` fallback -> toggles PeerCard!
	if err := app.Vim().Registry().Execute(vim.ActionNavTop, nil); err != nil {
		t.Fatalf("nav top: %v", err)
	}
	tt.Frame()
	if err := app.Vim().Registry().Execute(vim.ActionTimelineToggleFold, nil); err != nil {
		t.Fatalf("za fallback toggle: %v", err)
	}
	tt.Frame()
	if !tt.HasText("HiddenNeedleToken only on line two.") {
		t.Fatalf("expected za fallback to expand PeerCard; texts=%v", tt.Texts())
	}
	// Collapse back so we verify Visual mode works even when PeerCard starts collapsed.
	if err := app.Vim().Registry().Execute(vim.ActionTimelineToggleFold, nil); err != nil {
		t.Fatalf("za collapse: %v", err)
	}
	tt.Frame()

	// 3. Navigate to PeerCard (`G`) and enter Visual mode (`v`) -> renders VISUAL banner & body!
	if err := app.Vim().Registry().Execute(vim.ActionNavBottom, nil); err != nil {
		t.Fatalf("nav bottom to PeerCard: %v", err)
	}
	tt.Frame()
	if err := app.Vim().Registry().Execute(vim.ActionTimelineVisualChar, nil); err != nil {
		t.Fatalf("enter visual mode on PeerCard: %v", err)
	}
	tt.Frame()
	if app.Vim().Mode() != vim.ModeVisual || !tt.HasText("VISUAL · y copy · Esc exit") {
		t.Fatalf("expected Visual mode banner on PeerCard; mode=%s texts=%v", app.Vim().Mode(), tt.Texts())
	}
	if err := app.Vim().Registry().Execute(vim.ActionModeNormal, nil); err != nil {
		t.Fatalf("exit visual mode: %v", err)
	}
	tt.Frame()

	// 4. Quick Picker Threads preview shows PeerCard sender tag + kind instead of generic SYSTEM.
	if err := app.Vim().Registry().Execute(vim.ActionPickerOpen, map[string]string{"category": "threads"}); err != nil {
		t.Fatalf("open threads picker: %v", err)
	}
	tt.Frame()
	tt.Type("Beta Handler Tests")
	tt.Frame()
	if !tt.HasText("[codex · feat/alpha] · question") {
		t.Fatalf("expected Quick Picker preview to show PeerCard sender+kind '[codex · feat/alpha] · question'; texts=%v", tt.Texts())
	}
}

func TestPeerSettingsOffDisablesSwitchAndRPCFailureRollsBack(t *testing.T) {
	homeDir := t.TempDir()
	cfgMgr, _, err := config.NewManager(homeDir)
	if err != nil {
		t.Fatalf("config.NewManager: %v", err)
	}

	mock := newPeerMockDaemon("host-local")
	pool := connectPeerMockPool(t, mock)
	defer pool.Close()
	hydratePeerWorkspace(t, pool, "host-local")

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
		ConfigMgr:     cfgMgr,
		HomeDir:       homeDir,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 960)
	app.SyncFromPool()
	tt.Frame()

	// Open Settings filtered to peer.
	if err := app.Vim().Registry().Execute("peer.set_policy", nil); err != nil {
		t.Fatalf("open peer settings: %v", err)
	}
	tt.Frame()

	// 1. Switch policy to Off -> Sibling Context Updates switch becomes disabled and ignores clicks.
	if err := tt.Click("Off"); err != nil {
		t.Fatalf("click Off: %v", err)
	}
	waitForCondition(t, tt, 2*time.Second, func() bool {
		if mock.policySetCalls.Load() < 1 {
			return false
		}
		b, rErr := os.ReadFile(filepath.Join(homeDir, config.ConfigFileName))
		return rErr == nil && strings.Contains(string(b), `policy = "off"`)
	}, "policy=off persisted")

	callsBefore := mock.policySetCalls.Load()
	sw := requireAccess(t, tt, ui.RoleSwitch, "Sibling Context Updates")
	tt.ClickAt(ui.Point{X: sw.Bounds.X + sw.Bounds.W/2, Y: sw.Bounds.Y + sw.Bounds.H/2})
	tt.Frame()
	time.Sleep(40 * time.Millisecond)
	tt.Frame()
	if mock.policySetCalls.Load() != callsBefore || app.PeerAmbientMode() != protocol.PeerAmbientDelta {
		t.Fatalf("expected disabled switch under Off policy to ignore clicks; calls=%d->%d ambient=%s",
			callsBefore, mock.policySetCalls.Load(), app.PeerAmbientMode())
	}

	// 2. Inject RPC failure on peer.policy.set -> rolls back UI state, does NOT write config.toml, shows error toast.
	mock.failPolicySet.Store(true)
	if err := tt.Click("Auto"); err != nil {
		t.Fatalf("click Auto under failing RPC: %v", err)
	}
	waitForCondition(t, tt, 2*time.Second, func() bool {
		return mock.policySetCalls.Load() > callsBefore && app.PeerPolicyMode() == protocol.PeerPolicyOff
	}, "RPC failure rollback to PeerPolicyOff")

	if !tt.HasText("Peer access denied outside the permitted project or session scope.") {
		t.Fatalf("expected localized error toast on peer.policy.set failure; texts=%v", tt.Texts())
	}
	cfgBytes, err := os.ReadFile(filepath.Join(homeDir, config.ConfigFileName))
	if err != nil {
		t.Fatalf("read config.toml after rollback: %v", err)
	}
	if strings.Contains(string(cfgBytes), `auto_collaborate`) || !strings.Contains(string(cfgBytes), `policy = "off"`) {
		t.Fatalf("config.toml must NOT persist failed policy change; got:\n%s", string(cfgBytes))
	}
}

func TestPeerSettingsPolicyDetailedSubtitlesZhCN(t *testing.T) {
	mock := newPeerMockDaemon("host-local")
	pool := connectPeerMockPool(t, mock)
	defer pool.Close()
	hydratePeerWorkspace(t, pool, "host-local")

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "zh-CN",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 960)
	app.SyncFromPool()
	tt.Frame()

	if err := app.Vim().Registry().Execute("peer.set_policy", nil); err != nil {
		t.Fatalf("open peer settings: %v", err)
	}
	tt.Frame()

	for _, want := range []string{
		"协作策略",
		"关闭",
		"完全隔离。同项目其他会话之间不共享文件修改提醒、上下文增量，也不互发协同消息。",
		"无感感知",
		"只读感知。会话可只读查阅同项目其他会话，并感知运行中会话之间的文件碰撞，但不会互发消息或唤醒对方。",
		"唤醒审批",
		"唤醒运行中同伴前需经你批准。运行中会话经确认后可与其他运行中会话协作；非运行中会话仅支持只读查阅。",
		"自动协同",
		"运行中会话全自动协同。运行中会话会自动互相通知、按需唤醒并协调共同修改的文件；非运行中会话仅支持只读查阅。",
	} {
		if !tt.HasText(want) {
			t.Fatalf("expected zh-CN Peer Collaboration settings subtitle %q; texts=%v", want, tt.Texts())
		}
	}
}

func TestPeerApprovalBoundaryWakeAndSpawnBadges(t *testing.T) {
	mock := newPeerMockDaemon("host-local")
	baseTS := time.Now().UTC().Add(-1 * time.Minute).Truncate(time.Millisecond)

	wakePayload, _ := json.Marshal(protocol.ApprovalRequest{
		ApprovalID: "appr-wake-1",
		SessionID:  "sess-alpha",
		Kind:       protocol.ApprovalCommand,
		Boundary:   protocol.BoundaryPeerWake,
		Command:    "", // verify fallback to ReasonCode when Command is empty
		ReasonCode: "peer_wake",
		Options: []protocol.ApprovalDecision{
			protocol.DecisionApproveOnce,
			protocol.DecisionApproveSession,
			protocol.DecisionDeny,
		},
		CreatedAt: baseTS,
	})
	spawnPayload, _ := json.Marshal(protocol.ApprovalRequest{
		ApprovalID: "appr-spawn-1",
		SessionID:  "sess-beta",
		Kind:       protocol.ApprovalCommand,
		Boundary:   protocol.BoundaryPeerSpawn,
		Command:    "peer.spawn Beta Worker",
		ReasonCode: "peer_spawn",
		Options: []protocol.ApprovalDecision{
			protocol.DecisionApproveOnce,
			protocol.DecisionApproveSession,
			protocol.DecisionDeny,
		},
		CreatedAt: baseTS.Add(time.Second),
	})
	mock.timelines["sess-alpha"] = []protocol.EventEnvelope{
		{
			Seq:       1,
			SessionID: "sess-alpha",
			Type:      protocol.EventApprovalRequested,
			Timestamp: baseTS,
			Payload:   wakePayload,
		},
	}
	mock.timelines["sess-beta"] = []protocol.EventEnvelope{
		{
			Seq:       2,
			SessionID: "sess-beta",
			Type:      protocol.EventApprovalRequested,
			Timestamp: baseTS.Add(time.Second),
			Payload:   spawnPayload,
		},
	}

	pool := connectPeerMockPool(t, mock)
	defer pool.Close()
	hydratePeerWorkspace(t, pool, "host-local")

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)
	app.SyncFromPool()

	// 1. BoundaryPeerWake on sess-alpha renders "Peer Wake" (not "Command") and falls back to ReasonCode.
	if !app.JumpToThread("host-local", "sess-alpha") {
		t.Fatal("expected JumpToThread(sess-alpha) to succeed")
	}
	tt.Frame()
	if !tt.HasText("Peer Wake") {
		t.Fatalf("expected BoundaryPeerWake badge 'Peer Wake'; texts=%v", tt.Texts())
	}
	if tt.HasText("Command") {
		t.Fatalf("expected BoundaryPeerWake NOT to fall back to generic 'Command' badge; texts=%v", tt.Texts())
	}
	if !tt.HasText("⚠ Approval needed: peer_wake") {
		t.Fatalf("expected empty-Command approval banner to fall back to ReasonCode 'peer_wake'; texts=%v", tt.Texts())
	}

	// Switch to zh-CN and verify localized "同伴唤醒".
	if err := app.Vim().Registry().Execute(vim.ActionToggleLocale, nil); err != nil {
		t.Fatalf("toggle locale to zh-CN: %v", err)
	}
	tt.Frame()
	if !tt.HasText("同伴唤醒") {
		t.Fatalf("expected zh-CN BoundaryPeerWake badge '同伴唤醒'; texts=%v", tt.Texts())
	}

	// 2. BoundaryPeerSpawn on sess-beta renders "拉起子会话" (zh-CN) and "Peer Spawn" (en-US), not "Command".
	if !app.JumpToThread("host-local", "sess-beta") {
		t.Fatal("expected JumpToThread(sess-beta) to succeed")
	}
	tt.Frame()
	if !tt.HasText("拉起子会话") {
		t.Fatalf("expected zh-CN BoundaryPeerSpawn badge '拉起子会话'; texts=%v", tt.Texts())
	}
	if tt.HasText("命令执行") {
		t.Fatalf("expected zh-CN BoundaryPeerSpawn NOT to fall back to generic '命令执行' badge; texts=%v", tt.Texts())
	}

	if err := app.Vim().Registry().Execute(vim.ActionToggleLocale, nil); err != nil {
		t.Fatalf("toggle locale back to en-US: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Peer Spawn") {
		t.Fatalf("expected en-US BoundaryPeerSpawn badge 'Peer Spawn'; texts=%v", tt.Texts())
	}
	if tt.HasText("Command") {
		t.Fatalf("expected en-US BoundaryPeerSpawn NOT to fall back to generic 'Command' badge; texts=%v", tt.Texts())
	}
	if !tt.HasText("⚠ Approval needed: peer.spawn Beta Worker") {
		t.Fatalf("expected BoundaryPeerSpawn approval banner title; texts=%v", tt.Texts())
	}
}

func TestPeerSpawnCardBadgeAndBidirectionalJump(t *testing.T) {
	mock := newPeerMockDaemon("host-local")
	baseTS := time.Now().UTC().Add(-2 * time.Minute).Truncate(time.Millisecond)
	mock.sessions[1].ParentSessionID = "sess-alpha"
	mock.peerMessages = []protocol.PeerMessage{
		{
			ID:            "pmsg-spawn-1",
			ProjectID:     "proj-peer",
			FromSessionID: "sess-alpha",
			FromTitle:     "Alpha Router Refactor",
			FromHarness:   protocol.HarnessCodex,
			FromBranch:    "feat/alpha",
			ToSessionID:   "sess-beta",
			ToTitle:       "Beta Handler Tests",
			Kind:          protocol.PeerMsgSpawn,
			Body:          "Spawned child worker for handler tests.\nFull spawn task details on second line.",
			DeliveredSeq:  1,
			CreatedAt:     baseTS,
		},
	}

	pool := connectPeerMockPool(t, mock)
	defer pool.Close()
	hydratePeerWorkspace(t, pool, "host-local")

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)
	app.SyncFromPool()

	// 1. On parent thread (sess-alpha): outgoing PeerMsgSpawn card renders "Spawned" with recipient tag [omp · feat/beta],
	//    and Jump navigates parent -> child.
	if !app.JumpToThread("host-local", "sess-alpha") {
		t.Fatal("expected JumpToThread(sess-alpha) to succeed")
	}
	tt.Frame()
	if !tt.HasText("Spawned") {
		t.Fatalf("expected PeerMsgSpawn badge 'Spawned' on parent thread; texts=%v", tt.Texts())
	}
	if err := tt.Click("Expand peer message sent to [omp · feat/beta]"); err != nil {
		t.Fatalf("expand spawn PeerCard on parent: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Jump to thread ↗"); err != nil {
		t.Fatalf("click Jump to thread on parent spawn card: %v", err)
	}
	tt.Frame()
	if app.Vim().ActiveTarget() != "sess-beta" {
		t.Fatalf("expected parent -> child jump to reach sess-beta, got %q", app.Vim().ActiveTarget())
	}

	// 2. On child thread (sess-beta): verify zh-CN "已拉起" badge and Jump navigates child -> parent.
	if err := app.Vim().Registry().Execute(vim.ActionToggleLocale, nil); err != nil {
		t.Fatalf("toggle locale to zh-CN: %v", err)
	}
	tt.Frame()
	if !tt.HasText("已拉起") {
		t.Fatalf("expected zh-CN PeerMsgSpawn badge '已拉起' on child thread; texts=%v", tt.Texts())
	}
	// Note: peerFoldKey is keyed by MsgKey which is shared for the same peer message ID,
	// so expand if collapsed before clicking Jump.
	if !tt.HasText("跳转到对话 ↗") {
		if err := tt.Click("展开来自 [codex · feat/alpha] 的同伴消息"); err != nil {
			t.Fatalf("expand spawn PeerCard on child: %v", err)
		}
		tt.Frame()
	}
	if err := tt.Click("跳转到对话 ↗"); err != nil {
		t.Fatalf("click Jump to thread on child spawn card: %v", err)
	}
	tt.Frame()
	if app.Vim().ActiveTarget() != "sess-alpha" {
		t.Fatalf("expected child -> parent jump to reach sess-alpha, got %q", app.Vim().ActiveTarget())
	}
}

func TestSessionLineageHeaderPillAndSidebarIndicator(t *testing.T) {
	mock := newPeerMockDaemon("host-local")
	now := time.Now().UTC().Truncate(time.Millisecond)
	mock.sessions[1].ParentSessionID = "sess-alpha"
	mock.sessions = append(mock.sessions, protocol.Session{
		ID:              "sess-orphan",
		ProjectID:       "proj-peer",
		WorktreeID:      "wt-main",
		HostID:          "host-local",
		ParentSessionID: "sess-deleted-991122",
		Title:           "Orphan Spawned Worker",
		Harness:         protocol.HarnessCodex,
		Model:           "gpt-5.3-codex",
		AccessMode:      protocol.AccessAsk,
		Status:          protocol.SessionIdle,
		CreatedAt:       now.Add(-90 * time.Second),
		UpdatedAt:       now.Add(-15 * time.Second),
	})

	pool := connectPeerMockPool(t, mock)
	defer pool.Close()
	hydratePeerWorkspace(t, pool, "host-local")

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)
	app.SyncFromPool()

	// 1. Root thread (sess-alpha) shows NO header parent pill; sidebar shows child lineage indicator
	//    only for the two child sessions (sess-beta and sess-orphan), never for root sessions.
	if !app.JumpToThread("host-local", "sess-alpha") {
		t.Fatal("expected JumpToThread(sess-alpha) to succeed")
	}
	tt.Frame()
	if !tt.HasText("Child · From Alpha Router Refactor") {
		t.Fatalf("expected sidebar child lineage badge for sess-beta; texts=%v", tt.Texts())
	}
	if !tt.HasText("Child · From 991122") {
		t.Fatalf("expected sidebar child lineage badge with short ID fallback for sess-orphan; texts=%v", tt.Texts())
	}
	childGlyphCount := 0
	for _, txt := range tt.Texts() {
		if txt == "↳" {
			childGlyphCount++
		}
	}
	if childGlyphCount != 2 {
		t.Fatalf("expected exactly 2 sidebar '↳' lineage glyphs (zero noise on root threads), got %d; texts=%v", childGlyphCount, tt.Texts())
	}

	// Verify Projects sidebar view also renders child lineage indicators with zero noise on root threads.
	if err := app.Vim().Registry().Execute(vim.ActionSidebarViewProjects, nil); err != nil {
		t.Fatalf("switch to Projects view: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Child · From Alpha Router Refactor") || !tt.HasText("Child · From 991122") {
		t.Fatalf("expected Projects sidebar child lineage badges; texts=%v", tt.Texts())
	}
	if err := app.Vim().Registry().Execute(vim.ActionSidebarViewAttention, nil); err != nil {
		t.Fatalf("switch back to Attention view: %v", err)
	}
	tt.Frame()

	// 2. Switch to child thread (sess-beta): chat header shows clickable parent pill -> clicking jumps to sess-alpha!
	if !app.JumpToThread("host-local", "sess-beta") {
		t.Fatal("expected JumpToThread(sess-beta) to succeed")
	}
	tt.Frame()
	if !tt.HasText("From Alpha Router Refactor") {
		t.Fatalf("expected chat header parent pill 'From Alpha Router Refactor'; texts=%v", tt.Texts())
	}
	if !tt.HasText("Jump to parent thread: Alpha Router Refactor") {
		t.Fatalf("expected chat header parent pill label/tooltip; texts=%v", tt.Texts())
	}

	// Verify zh-CN header pill & sidebar indicator localization before clicking.
	if err := app.Vim().Registry().Execute(vim.ActionToggleLocale, nil); err != nil {
		t.Fatalf("toggle locale to zh-CN: %v", err)
	}
	tt.Frame()
	if !tt.HasText("派生自 Alpha Router Refactor") || !tt.HasText("子会话 · 派生自 Alpha Router Refactor") {
		t.Fatalf("expected zh-CN lineage header pill and sidebar badge; texts=%v", tt.Texts())
	}

	if err := tt.Click("跳转到父会话：Alpha Router Refactor"); err != nil {
		t.Fatalf("click chat header parent lineage pill: %v", err)
	}
	tt.Frame()
	if app.Vim().ActiveTarget() != "sess-alpha" {
		t.Fatalf("expected clicking parent lineage pill to jump to sess-alpha, got %q", app.Vim().ActiveTarget())
	}

	// 3. Switch to orphan child thread (sess-orphan with deleted parent): graceful short ID fallback & disabled jump.
	if err := app.Vim().Registry().Execute(vim.ActionToggleLocale, nil); err != nil {
		t.Fatalf("toggle locale back to en-US: %v", err)
	}
	if !app.JumpToThread("host-local", "sess-orphan") {
		t.Fatal("expected JumpToThread(sess-orphan) to succeed")
	}
	tt.Frame()
	if !tt.HasText("From 991122") {
		t.Fatalf("expected orphan chat header parent pill to fall back to short ID 'From 991122'; texts=%v", tt.Texts())
	}
	if !tt.HasText("From 991122 · Sibling thread is no longer open.") {
		t.Fatalf("expected disabled parent pill accessible label for deleted parent; texts=%v", tt.Texts())
	}
	// Clicking disabled pill must not navigate away from sess-orphan.
	_ = tt.Click("From 991122 · Sibling thread is no longer open.")
	tt.Frame()
	if app.Vim().ActiveTarget() != "sess-orphan" {
		t.Fatalf("expected clicking disabled deleted-parent pill to remain on sess-orphan, got %q", app.Vim().ActiveTarget())
	}
}

func TestSidebarNestedChildTreeOrderingBadgesAndHygiene(t *testing.T) {
	mock := newPeerMockDaemon("host-local")
	now := time.Now().UTC().Truncate(time.Millisecond)

	// Set timestamps so child (sess-beta) and grandchild (sess-gamma) are NEWER than
	// both their parent (sess-alpha) and an unrelated root (sess-newer-root).
	// Expected Projects order: sess-orphan (-20s), sess-newer-root (-45s),
	// sess-alpha (-2m) -> sess-beta (-10s, depth 1) -> sess-gamma (-5s, depth 2),
	// sess-clean (-3m).
	mock.sessions[0].UpdatedAt = now.Add(-2 * time.Minute) // sess-alpha (Codex, root)
	mock.sessions[1].ParentSessionID = "sess-alpha"
	mock.sessions[1].UpdatedAt = now.Add(-10 * time.Second) // sess-beta (OMP, direct child of sess-alpha)
	mock.sessions[2].UpdatedAt = now.Add(-3 * time.Minute)  // sess-clean (OpenCode, root)
	mock.sessions = append(mock.sessions,
		protocol.Session{
			ID:         "sess-newer-root",
			ProjectID:  "proj-peer",
			WorktreeID: "wt-main",
			HostID:     "host-local",
			Title:      "Newer Root Thread",
			Harness:    protocol.HarnessCodex,
			Model:      "gpt-5.3-codex",
			AccessMode: protocol.AccessAsk,
			Status:     protocol.SessionIdle,
			CreatedAt:  now.Add(-50 * time.Second),
			UpdatedAt:  now.Add(-45 * time.Second),
		},
		protocol.Session{
			ID:              "sess-gamma",
			ProjectID:       "proj-peer",
			WorktreeID:      "wt-beta",
			HostID:          "host-local",
			ParentSessionID: "sess-beta",
			Title:           "Gamma Sub-Worker",
			Harness:         protocol.HarnessOMP,
			Model:           "anthropic/claude-opus-4-6",
			AccessMode:      protocol.AccessAsk,
			Status:          protocol.SessionIdle,
			CreatedAt:       now.Add(-8 * time.Second),
			UpdatedAt:       now.Add(-5 * time.Second),
		},
		protocol.Session{
			ID:              "sess-orphan",
			ProjectID:       "proj-peer",
			WorktreeID:      "wt-main",
			HostID:          "host-local",
			ParentSessionID: "sess-deleted-991122",
			Title:           "Orphan Spawned Worker",
			Harness:         protocol.HarnessCodex,
			Model:           "gpt-5.3-codex",
			AccessMode:      protocol.AccessAsk,
			Status:          protocol.SessionIdle,
			CreatedAt:       now.Add(-25 * time.Second),
			UpdatedAt:       now.Add(-20 * time.Second),
		},
	)
	mock.archivedSessions = []protocol.Session{
		{
			ID:              "sess-arch-child",
			ProjectID:       "proj-peer",
			WorktreeID:      "wt-beta",
			HostID:          "host-local",
			ParentSessionID: "sess-alpha",
			Title:           "Archived Sub-Agent Worker",
			Harness:         protocol.HarnessOMP,
			Status:          protocol.SessionIdle,
			Archived:        true,
			CreatedAt:       now.Add(-10 * time.Minute),
			UpdatedAt:       now.Add(-5 * time.Minute),
		},
		{
			ID:         "sess-arch-root",
			ProjectID:  "proj-peer",
			WorktreeID: "wt-main",
			HostID:     "host-local",
			Title:      "Archived Root Session",
			Harness:    protocol.HarnessCodex,
			Status:     protocol.SessionIdle,
			Archived:   true,
			CreatedAt:  now.Add(-12 * time.Minute),
			UpdatedAt:  now.Add(-6 * time.Minute),
		},
	}

	pool := connectPeerMockPool(t, mock)
	defer pool.Close()
	hydratePeerWorkspace(t, pool, "host-local")

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)
	app.SyncFromPool()

	// Select a root session so no chat header parent pill interferes with sidebar text checks.
	if !app.JumpToThread("host-local", "sess-alpha") {
		t.Fatal("expected JumpToThread(sess-alpha) to succeed")
	}
	if err := app.Vim().Registry().Execute(vim.ActionSidebarViewProjects, nil); err != nil {
		t.Fatalf("switch to Projects view: %v", err)
	}
	tt.Frame()

	// 1. Verify parent-child visual ordering in Projects view:
	//    sess-orphan < sess-newer-root < sess-alpha < sess-beta < sess-gamma < sess-clean
	btnOrphan := requireAccess(t, tt, ui.RoleButton, "Orphan Spawned Worker")
	btnNewerRoot := requireAccess(t, tt, ui.RoleButton, "Newer Root Thread")
	btnAlpha := requireAccess(t, tt, ui.RoleButton, "Alpha Router Refactor")
	btnBeta := requireAccess(t, tt, ui.RoleButton, "Beta Handler Tests")
	btnGamma := requireAccess(t, tt, ui.RoleButton, "Gamma Sub-Worker")
	btnClean := requireAccess(t, tt, ui.RoleButton, "Clean Docs Thread")
	if !(btnOrphan.Bounds.Y < btnNewerRoot.Bounds.Y &&
		btnNewerRoot.Bounds.Y < btnAlpha.Bounds.Y &&
		btnAlpha.Bounds.Y < btnBeta.Bounds.Y &&
		btnBeta.Bounds.Y < btnGamma.Bounds.Y &&
		btnGamma.Bounds.Y < btnClean.Bounds.Y) {
		t.Fatalf("unexpected Projects visual vertical order: orphan=%.1f newerRoot=%.1f alpha=%.1f beta=%.1f gamma=%.1f clean=%.1f",
			btnOrphan.Bounds.Y, btnNewerRoot.Bounds.Y, btnAlpha.Bounds.Y, btnBeta.Bounds.Y, btnGamma.Bounds.Y, btnClean.Bounds.Y)
	}

	// 2. Verify semantic badges and zero noise on root sessions (en-US).
	if !tt.HasText("Child") {
		t.Fatalf("expected direct nested child sess-beta to render visible 'Child' badge; texts=%v", tt.Texts())
	}
	if !tt.HasText("From Beta Handler Tests") {
		t.Fatalf("expected grandchild sess-gamma (depth=2) to render visible 'From Beta Handler Tests' badge; texts=%v", tt.Texts())
	}
	if !tt.HasText("From 991122") {
		t.Fatalf("expected detached child sess-orphan (depth=0) to render visible 'From 991122' badge; texts=%v", tt.Texts())
	}

	countExactText := func(target string) int {
		n := 0
		for _, txt := range tt.Texts() {
			if txt == target {
				n++
			}
		}
		return n
	}
	if got := countExactText("↳"); got != 3 {
		t.Fatalf("expected exactly 3 '↳' glyphs (zero noise on 3 root threads), got %d; texts=%v", got, tt.Texts())
	}
	if got := countExactText("Child"); got != 1 {
		t.Fatalf("expected exactly 1 visible 'Child' badge (direct nested child sess-beta only), got %d; texts=%v", got, tt.Texts())
	}

	// Verify nested child badge is horizontally indented past detached depth-0 child badge,
	// and nested child row uses tighter vertical padding than root row.
	badgeOrphan, ok := tt.Find("Child · From 991122")
	if !ok {
		t.Fatalf("expected to find bounds for detached badge 'Child · From 991122'")
	}
	badgeBeta, ok := tt.Find("Child · From Alpha Router Refactor")
	if !ok {
		t.Fatalf("expected to find bounds for nested badge 'Child · From Alpha Router Refactor'")
	}
	badgeGamma, ok := tt.Find("Child · From Beta Handler Tests")
	if !ok {
		t.Fatalf("expected to find bounds for grandchild badge 'Child · From Beta Handler Tests'")
	}
	if !(badgeBeta.X > badgeOrphan.X && badgeGamma.X > badgeOrphan.X) {
		t.Fatalf("expected nested child badges to be horizontally indented past depth-0 badge: orphanX=%.1f betaX=%.1f gammaX=%.1f",
			badgeOrphan.X, badgeBeta.X, badgeGamma.X)
	}
	if badgeBeta.W <= 0 || badgeBeta.H <= 0 {
		t.Fatalf("expected non-zero bounds for nested child badge, got %+v", badgeBeta)
	}
	if btnBeta.Bounds.H >= btnAlpha.Bounds.H {
		t.Fatalf("expected nested child row height (%.1f) < root row height (%.1f) due to tighter vertical padding",
			btnBeta.Bounds.H, btnAlpha.Bounds.H)
	}

	// Verify flatThreads / Ctrl+1..9 keyboard shortcut ordering matches visual order 1:1
	// (slot 3 = sess-alpha, slot 4 = sess-beta, slot 5 = sess-gamma).
	if err := app.Vim().Registry().Execute(vim.ActionSessionSelect4, nil); err != nil {
		t.Fatalf("ActionSessionSelect4: %v", err)
	}
	tt.Frame()
	if app.Vim().ActiveTarget() != "sess-beta" {
		t.Fatalf("expected Ctrl+4 to select nested child sess-beta in visual slot 4, got %q", app.Vim().ActiveTarget())
	}
	if !app.JumpToThread("host-local", "sess-alpha") {
		t.Fatal("expected JumpToThread(sess-alpha) to succeed")
	}
	tt.Frame()

	// 3. Verify zh-CN localization of nested, grandchild, and detached badges.
	if err := app.Vim().Registry().Execute(vim.ActionToggleLocale, nil); err != nil {
		t.Fatalf("toggle locale to zh-CN: %v", err)
	}
	tt.Frame()
	for _, wantZH := range []string{"子会话", "派生自 Beta Handler Tests", "派生自 991122"} {
		if !tt.HasText(wantZH) {
			t.Fatalf("expected zh-CN Projects sidebar badge %q; texts=%v", wantZH, tt.Texts())
		}
	}
	if got := countExactText("子会话"); got != 1 {
		t.Fatalf("expected exactly 1 visible '子会话' badge on direct nested child, got %d; texts=%v", got, tt.Texts())
	}
	if err := app.Vim().Registry().Execute(vim.ActionToggleLocale, nil); err != nil {
		t.Fatalf("toggle locale back to en-US: %v", err)
	}
	tt.Frame()

	// 4. Verify Attention & Recent flat modes keep parent-child nesting and horizontal indentation.
	for _, tc := range []struct {
		name   string
		action string
	}{
		{"Attention", vim.ActionSidebarViewAttention},
		{"Recent", vim.ActionSidebarViewRecent},
	} {
		if err := app.Vim().Registry().Execute(tc.action, nil); err != nil {
			t.Fatalf("switch to %s view: %v", tc.name, err)
		}
		tt.Frame()
		aBtn := requireAccess(t, tt, ui.RoleButton, "Alpha Router Refactor")
		bBtn := requireAccess(t, tt, ui.RoleButton, "Beta Handler Tests")
		gBtn := requireAccess(t, tt, ui.RoleButton, "Gamma Sub-Worker")
		if !(aBtn.Bounds.Y < bBtn.Bounds.Y && bBtn.Bounds.Y < gBtn.Bounds.Y) {
			t.Fatalf("[%s] expected alpha < beta < gamma vertical order, got alpha=%.1f beta=%.1f gamma=%.1f",
				tc.name, aBtn.Bounds.Y, bBtn.Bounds.Y, gBtn.Bounds.Y)
		}
		oBadge, ok := tt.Find("Child · From 991122")
		if !ok {
			t.Fatalf("[%s] expected to find detached badge 'Child · From 991122'", tc.name)
		}
		bBadge, ok := tt.Find("Child · From Alpha Router Refactor")
		if !ok {
			t.Fatalf("[%s] expected to find nested badge 'Child · From Alpha Router Refactor'", tc.name)
		}
		if bBadge.X <= oBadge.X {
			t.Fatalf("[%s] expected nested child badge indented in flat list: orphanX=%.1f betaX=%.1f",
				tc.name, oBadge.X, bBadge.X)
		}
		if !tt.HasText("Child") || !tt.HasText("From 991122") {
			t.Fatalf("[%s] expected 'Child' and 'From 991122' badges; texts=%v", tc.name, tt.Texts())
		}
	}

	// 5. Verify Harness mode detaches cross-harness child: sess-alpha is Codex while sess-beta is OMP,
	//    so sess-beta is Depth 0 in the OMP group ("From Alpha Router Refactor") while sess-gamma (OMP)
	//    nests directly under sess-beta ("Child")!
	if err := app.Vim().Registry().Execute(vim.ActionSidebarViewHarness, nil); err != nil {
		t.Fatalf("switch to Harness view: %v", err)
	}
	tt.Frame()
	if !tt.HasText("From Alpha Router Refactor") {
		t.Fatalf("expected cross-harness detached child sess-beta to display 'From Alpha Router Refactor' in Harness view; texts=%v", tt.Texts())
	}
	if !tt.HasText("Child") {
		t.Fatalf("expected same-harness child sess-gamma to display 'Child' beneath sess-beta in Harness view; texts=%v", tt.Texts())
	}
	hBetaBadge, ok := tt.Find("Child · From Alpha Router Refactor")
	if !ok {
		t.Fatalf("[Harness] expected to find detached badge 'Child · From Alpha Router Refactor'")
	}
	hGammaBadge, ok := tt.Find("Child · From Beta Handler Tests")
	if !ok {
		t.Fatalf("[Harness] expected to find nested badge 'Child · From Beta Handler Tests'")
	}
	if hGammaBadge.X <= hBetaBadge.X {
		t.Fatalf("[Harness] expected sess-gamma indented beneath detached sess-beta: betaX=%.1f gammaX=%.1f",
			hBetaBadge.X, hGammaBadge.X)
	}

	// 6. Verify Archived Sessions modal renders detached child lineage badge on archived sub-agent
	//    sessions and zero lineage noise on archived root sessions.
	if err := app.Vim().Registry().Execute(vim.ActionSidebarViewProjects, nil); err != nil {
		t.Fatalf("switch back to Projects view: %v", err)
	}
	tt.Frame()
	if err := tt.Click("View archived sessions"); err != nil {
		t.Fatalf("open Archived sessions modal: %v", err)
	}
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return tt.HasText("Archived Sub-Agent Worker") && tt.HasText("Archived Root Session")
	}, "archived sessions list to hydrate in modal")

	if !tt.HasText("From Alpha Router Refactor") {
		t.Fatalf("expected archived child session row to display detached 'From Alpha Router Refactor' badge; texts=%v", tt.Texts())
	}
	// Sidebar has 3 '↳' glyphs + archived modal adds exactly 1 more (for sess-arch-child, zero for sess-arch-root).
	if got := countExactText("↳"); got != 4 {
		t.Fatalf("expected exactly 4 total '↳' glyphs (3 sidebar + 1 archived child, zero on archived root), got %d; texts=%v", got, tt.Texts())
	}

	// 7. Verify zero reactive hygiene violations across all view transitions, selections, and modal flows.
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("detected %d untracked signal reads:\n%v", len(u), u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Errorf("detected %d owned-scope signal writes:\n%v", len(w), w)
	}
	if st := tt.StaticEffects(); len(st) > 0 {
		t.Errorf("detected %d static effects:\n%v", len(st), st)
	}
	if sw := tt.StoreWrites(); len(sw) > 0 {
		t.Errorf("detected %d outside store writes:\n%v", len(sw), sw)
	}
}

func TestPeerWokenTurnSuppressesXMLMarksWokeAndShowsAssistantProvenance(t *testing.T) {
	mock := newPeerMockDaemon("host-local")
	baseTS := time.Now().UTC().Add(-2 * time.Minute).Truncate(time.Millisecond)

	wakePrompt := `<skein_peer_message id="pmsg-wake-1" from="sess-alpha" from_title="Alpha Router Refactor" from_harness="codex" from_branch="feat/alpha" kind="question">Can you expose the router helper?</skein_peer_message>`
	wakePayload, _ := json.Marshal(protocol.TurnStartedPayload{
		TurnID: "turn-wake-1",
		Prompt: wakePrompt,
	})
	asstPayload, _ := json.Marshal(protocol.MessageCompletedPayload{
		MessageID: "asst-wake-1",
		Role:      protocol.RoleAssistant,
		Content:   "Yes, exposing the router helper in this branch.",
	})
	mock.timelines["sess-beta"] = []protocol.EventEnvelope{
		{
			Seq:       1,
			SessionID: "sess-beta",
			TurnID:    "turn-wake-1",
			Type:      protocol.EventTurnStarted,
			Timestamp: baseTS,
			Payload:   wakePayload,
		},
		{
			Seq:       2,
			SessionID: "sess-beta",
			TurnID:    "turn-wake-1",
			Type:      protocol.EventMessageCompleted,
			Timestamp: baseTS.Add(3 * time.Second),
			Payload:   asstPayload,
		},
	}
	mock.peerMessages = []protocol.PeerMessage{
		{
			ID:            "pmsg-wake-1",
			ProjectID:     "proj-peer",
			FromSessionID: "sess-alpha",
			FromTitle:     "Alpha Router Refactor",
			FromHarness:   protocol.HarnessCodex,
			FromBranch:    "feat/alpha",
			ToSessionID:   "sess-beta",
			ToTitle:       "Beta Handler Tests",
			Kind:          protocol.PeerMsgQuestion,
			Body:          "Can you expose the router helper?",
			DeliveredSeq:  1,
			CreatedAt:     baseTS,
		},
	}

	pool := connectPeerMockPool(t, mock)
	defer pool.Close()
	hydratePeerWorkspace(t, pool, "host-local")

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)
	app.SyncFromPool()
	if !app.JumpToThread("host-local", "sess-beta") {
		t.Fatal("expected JumpToThread(sess-beta) to succeed")
	}
	tt.Frame()

	// 1. Raw XML wrapper must NOT render as a duplicate human user bubble.
	if tt.HasText("<skein_peer_message") {
		t.Fatalf("expected raw XML peer prompt to be suppressed; texts=%v", tt.Texts())
	}

	// 2. PeerCard displays woke cue, and assistant reply header displays peer provenance pill.
	for _, want := range []string{
		"[codex · feat/alpha]",
		"question",
		"· woke",
		"Can you expose the router helper?",
		"↩ Replying to [codex · feat/alpha]",
		"Yes, exposing the router helper in this branch.",
	} {
		if !tt.HasText(want) {
			t.Fatalf("expected peer-woken timeline to show %q; texts=%v", want, tt.Texts())
		}
	}

	// 3. Switch to zh-CN and verify localized woke badge and assistant provenance pill.
	if err := app.Vim().Registry().Execute(vim.ActionToggleLocale, nil); err != nil {
		t.Fatalf("toggle locale to zh-CN: %v", err)
	}
	tt.Frame()
	for _, wantZH := range []string{
		"· 已唤醒",
		"收到",
		"↩ 回应 [codex · feat/alpha]",
	} {
		if !tt.HasText(wantZH) {
			t.Fatalf("expected zh-CN peer-woken timeline to show %q; texts=%v", wantZH, tt.Texts())
		}
	}
}

func TestPeerOutgoingDirectionRecipientTagAndReplyQuotePreview(t *testing.T) {
	mock := newPeerMockDaemon("host-local")
	baseTS := time.Now().UTC().Add(-2 * time.Minute).Truncate(time.Millisecond)

	mock.peerMessages = []protocol.PeerMessage{
		{
			ID:            "pmsg-out-1",
			ProjectID:     "proj-peer",
			FromSessionID: "sess-alpha",
			FromTitle:     "Alpha Router Refactor",
			FromHarness:   protocol.HarnessCodex,
			FromBranch:    "feat/alpha",
			ToSessionID:   "sess-beta",
			ToTitle:       "Beta Handler Tests",
			Kind:          protocol.PeerMsgQuestion,
			Body:          "Should we preserve the v1 route handler?",
			DeliveredSeq:  1,
			CreatedAt:     baseTS,
		},
		{
			ID:            "pmsg-reply-2",
			ProjectID:     "proj-peer",
			FromSessionID: "sess-beta",
			FromTitle:     "Beta Handler Tests",
			FromHarness:   protocol.HarnessOMP,
			FromBranch:    "feat/beta",
			ToSessionID:   "sess-alpha",
			ToTitle:       "Alpha Router Refactor",
			Kind:          protocol.PeerMsgAnswer,
			ReplyToID:     "pmsg-out-1",
			Body:          "Confirmed compatibility plan\nYes, **preserve** the v1 route handler for compatibility.",
			DeliveredSeq:  2,
			CreatedAt:     baseTS.Add(3 * time.Second),
		},
		{
			ID:            "pmsg-bcast-3",
			ProjectID:     "proj-peer",
			FromSessionID: "sess-alpha",
			FromTitle:     "Alpha Router Refactor",
			FromHarness:   protocol.HarnessCodex,
			FromBranch:    "feat/alpha",
			ToSessionID:   "",
			Kind:          protocol.PeerMsgInfo,
			Body:          "Broadcast update to sibling threads",
			DeliveredSeq:  3,
			CreatedAt:     baseTS.Add(6 * time.Second),
		},
	}

	pool := connectPeerMockPool(t, mock)
	defer pool.Close()
	hydratePeerWorkspace(t, pool, "host-local")

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)
	app.SyncFromPool()
	if !app.JumpToThread("host-local", "sess-alpha") {
		t.Fatal("expected JumpToThread(sess-alpha) to succeed")
	}
	tt.Frame()

	// 1. Outgoing peer message in sender's timeline shows "↗ Sent" badge and recipient tag [omp · feat/beta],
	//    and outgoing broadcast adds an independent Broadcast chip plus [All peers].
	texts := tt.Texts()
	joined := strings.Join(texts, "\n")
	if !strings.Contains(joined, "↗ Sent") || !tt.HasText("[omp · feat/beta]") {
		t.Fatalf("expected outgoing PeerCard to display direction '↗ Sent' and recipient '[omp · feat/beta]'; texts=%v", texts)
	}
	if !tt.HasText("Broadcast") || !tt.HasText("[All peers]") {
		t.Fatalf("expected outgoing broadcast PeerCard to display 'Broadcast' chip and '[All peers]'; texts=%v", texts)
	}
	if !tt.HasText("↩") {
		t.Fatalf("expected reply PeerCard to show '↩' quote cue; texts=%v", texts)
	}
	// Reply aggregation on the parent card shows a receipt strip with latest reply preview.
	if !tt.HasText("1 reply") || !tt.HasText("· [omp · feat/beta]") || !tt.HasText("Confirmed compatibility plan Yes, **preserve** the v1 route handler for compatibility.") {
		t.Fatalf("expected parent PeerCard to show reply receipt count/sender/preview; texts=%v", texts)
	}

	// 2. Navigate to the reply PeerCard (index 1: middle of the 3 peer cards) and expand it via Vim fold toggle.
	if err := app.Vim().Registry().Execute(vim.ActionNavTop, nil); err != nil {
		t.Fatalf("nav top: %v", err)
	}
	if err := app.Vim().Registry().Execute(vim.ActionTimelineMsgNext, nil); err != nil {
		t.Fatalf("nav next to reply card: %v", err)
	}
	tt.Frame()
	if err := app.Vim().Registry().Execute(vim.ActionTimelineToggleFold, nil); err != nil {
		t.Fatalf("expand reply card: %v", err)
	}
	tt.Frame()

	for _, want := range []string{
		"↩ Replying to You: Should we preserve the v1 route handler?",
		"Yes, preserve the v1 route handler for compatibility.",
	} {
		if !tt.HasText(want) {
			t.Fatalf("expected expanded reply PeerCard to show %q; texts=%v", want, tt.Texts())
		}
	}
	if !tt.HasText("Yes, preserve the v1 route handler for compatibility.") {
		t.Fatalf("expected expanded PeerCard body to render Markdown; texts=%v", tt.Texts())
	}

	// 3. Switch to zh-CN and verify localized reply quote preview and broadcast label.
	if err := app.Vim().Registry().Execute(vim.ActionToggleLocale, nil); err != nil {
		t.Fatalf("toggle locale to zh-CN: %v", err)
	}
	tt.Frame()
	wantReplyZH := "↩ 回复 我：Should we preserve the v1 route handler?"
	if !tt.HasText(wantReplyZH) {
		t.Fatalf("expected zh-CN reply quote preview %q; texts=%v", wantReplyZH, tt.Texts())
	}
	if !tt.HasText("[全部同伴]") {
		t.Fatalf("expected zh-CN outgoing broadcast tag '[全部同伴]'; texts=%v", tt.Texts())
	}
}

func TestPeerOverlapSteerRendersAsAlertPeerCardNotUserBubble(t *testing.T) {
	mock := newPeerMockDaemon("host-local")
	baseTS := time.Now().UTC().Add(-2 * time.Minute).Truncate(time.Millisecond)

	userPayload, _ := json.Marshal(protocol.TurnStartedPayload{
		TurnID: "turn-1",
		Prompt: "Refactor router middleware",
	})
	steerPayload, _ := json.Marshal(protocol.TurnSteeredPayload{
		TurnID:      "turn-1",
		Instruction: "[skein peer overlap] sess-alpha (feat/alpha) also modified internal/daemon/router.go",
	})
	mock.timelines["sess-beta"] = []protocol.EventEnvelope{
		{
			Seq:       1,
			SessionID: "sess-beta",
			TurnID:    "turn-1",
			Type:      protocol.EventTurnStarted,
			Timestamp: baseTS,
			Payload:   userPayload,
		},
		{
			Seq:       2,
			SessionID: "sess-beta",
			TurnID:    "turn-1",
			Type:      protocol.EventTurnSteered,
			Timestamp: baseTS.Add(2 * time.Second),
			Payload:   steerPayload,
		},
	}

	pool := connectPeerMockPool(t, mock)
	defer pool.Close()
	hydratePeerWorkspace(t, pool, "host-local")

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)
	app.SyncFromPool()
	if !app.JumpToThread("host-local", "sess-beta") {
		t.Fatal("expected JumpToThread(sess-beta) to succeed")
	}
	tt.Frame()

	// Must NOT render raw [skein peer overlap] prefix or human steer user badge.
	if tt.HasText("[skein peer overlap]") || tt.HasText("↳ Steer") {
		t.Fatalf("expected overlap steer to render as PeerCard, not human user bubble; texts=%v", tt.Texts())
	}
	for _, want := range []string{
		"alert",
		"· steered",
		"sess-alpha (feat/alpha) also modified internal/daemon/router.go",
	} {
		if !tt.HasText(want) {
			t.Fatalf("expected overlap alert PeerCard to show %q; texts=%v", want, tt.Texts())
		}
	}

	// Verify zh-CN alert + steered labels.
	if err := app.Vim().Registry().Execute(vim.ActionToggleLocale, nil); err != nil {
		t.Fatalf("toggle locale to zh-CN: %v", err)
	}
	tt.Frame()
	for _, wantZH := range []string{"告警", "· 已插话"} {
		if !tt.HasText(wantZH) {
			t.Fatalf("expected zh-CN overlap alert PeerCard to show %q; texts=%v", wantZH, tt.Texts())
		}
	}
}

func TestPeerSettingsConflictAutoSteerLiveAndPersisted(t *testing.T) {
	homeDir := t.TempDir()
	cfgMgr, _, err := config.NewManager(homeDir)
	if err != nil {
		t.Fatalf("config.NewManager: %v", err)
	}

	mock := newPeerMockDaemon("host-local")
	pool := connectPeerMockPool(t, mock)
	defer pool.Close()
	hydratePeerWorkspace(t, pool, "host-local")

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
		ConfigMgr:     cfgMgr,
		HomeDir:       homeDir,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 960)
	app.SyncFromPool()
	tt.Frame()

	// Open Settings filtered to peer.
	if err := app.Vim().Registry().Execute("peer.set_policy", nil); err != nil {
		t.Fatalf("open peer settings: %v", err)
	}
	tt.Frame()

	if !tt.HasText("Conflict Auto-Steer") {
		t.Fatalf("expected Conflict Auto-Steer row in peer settings; texts=%v", tt.Texts())
	}
	if !app.PeerSteerOnConflict() {
		t.Fatal("expected PeerSteerOnConflict default true")
	}

	// 1. Toggle Conflict Auto-Steer OFF -> sends steer_on_conflict: false RPC & persists to config.toml.
	steerSwitch := requireAccess(t, tt, ui.RoleSwitch, "Conflict Auto-Steer")
	tt.ClickAt(ui.Point{X: steerSwitch.Bounds.X + steerSwitch.Bounds.W/2, Y: steerSwitch.Bounds.Y + steerSwitch.Bounds.H/2})
	waitForCondition(t, tt, 2*time.Second, func() bool {
		if mock.policySetCalls.Load() < 1 {
			return false
		}
		b, rErr := os.ReadFile(filepath.Join(homeDir, config.ConfigFileName))
		return rErr == nil && strings.Contains(string(b), "steer_on_conflict = false")
	}, "peer.policy_set RPC and config.toml persistence for Conflict Auto-Steer")

	if app.PeerSteerOnConflict() {
		t.Fatal("expected app.PeerSteerOnConflict() == false after toggling OFF")
	}
	mock.mu.Lock()
	gotSteerParam := mock.lastPolicySet.SteerOnConflict
	gotPolicySteer := mock.policy.SteerOnConflict
	mock.mu.Unlock()
	if gotSteerParam == nil || *gotSteerParam || gotPolicySteer {
		t.Fatalf("expected mock daemon to receive steer_on_conflict=false; param=%v policy=%v", gotSteerParam, gotPolicySteer)
	}

	snap, diags, reloadErr := cfgMgr.Reload()
	if reloadErr != nil || len(diags) > 0 {
		t.Fatalf("expected clean config.toml reload, err=%v diags=%+v", reloadErr, diags)
	}
	if snap.Config.Peer.SteerOnConflict {
		t.Fatalf("expected reloaded Peer.SteerOnConflict == false; got %+v", snap.Config.Peer)
	}

	// 2. Verify RPC failure rolls back PeerSteerOnConflict cleanly.
	mock.failPolicySet.Store(true)
	callsBeforeFail := mock.policySetCalls.Load()
	steerSwitch = requireAccess(t, tt, ui.RoleSwitch, "Conflict Auto-Steer")
	tt.ClickAt(ui.Point{X: steerSwitch.Bounds.X + steerSwitch.Bounds.W/2, Y: steerSwitch.Bounds.Y + steerSwitch.Bounds.H/2})
	waitForCondition(t, tt, 2*time.Second, func() bool {
		return mock.policySetCalls.Load() > callsBeforeFail && !app.PeerSteerOnConflict()
	}, "RPC failure rollback of Conflict Auto-Steer to false")
	mock.failPolicySet.Store(false)

	// 3. Switch policy to Off -> Conflict Auto-Steer switch becomes disabled and ignores clicks.
	callsBeforeOff := mock.policySetCalls.Load()
	if err := tt.Click("Off"); err != nil {
		t.Fatalf("click Off: %v", err)
	}
	waitForCondition(t, tt, 2*time.Second, func() bool {
		return mock.policySetCalls.Load() > callsBeforeOff && app.PeerPolicyMode() == protocol.PeerPolicyOff
	}, "policy=off applied")
	callsWhileOff := mock.policySetCalls.Load()
	steerSwitch = requireAccess(t, tt, ui.RoleSwitch, "Conflict Auto-Steer")
	tt.ClickAt(ui.Point{X: steerSwitch.Bounds.X + steerSwitch.Bounds.W/2, Y: steerSwitch.Bounds.Y + steerSwitch.Bounds.H/2})
	tt.Frame()
	time.Sleep(40 * time.Millisecond)
	tt.Frame()
	if mock.policySetCalls.Load() != callsWhileOff || app.PeerSteerOnConflict() {
		t.Fatalf("expected disabled Conflict Auto-Steer switch under Off policy to ignore clicks; calls=%d->%d steer=%v",
			callsWhileOff, mock.policySetCalls.Load(), app.PeerSteerOnConflict())
	}

	// 4. Verify zh-CN localization.
	if err := app.Vim().Registry().Execute(vim.ActionToggleLocale, nil); err != nil {
		t.Fatalf("toggle locale to zh-CN: %v", err)
	}
	tt.Frame()
	if !tt.HasText("文件冲突自动插话") {
		t.Fatalf("expected zh-CN Conflict Auto-Steer label; texts=%v", tt.Texts())
	}
}

func TestPeerSelvedgeHopRouteAndCoupling(t *testing.T) {
	mock := newPeerMockDaemon("host-local")
	baseTS := time.Now().UTC().Add(-2 * time.Minute).Truncate(time.Millisecond)

	// Mark sess-beta as running so the peer-woken turn starts live (!Done).
	for i := range mock.sessions {
		if mock.sessions[i].ID == "sess-beta" {
			mock.sessions[i].Status = protocol.SessionRunning
		}
	}

	wakePrompt := `<skein_peer_message id="pmsg-wake-1" from="sess-alpha" from_title="Alpha Router Refactor" from_harness="codex" from_branch="feat/alpha" kind="question" hop_depth="3">Can you expose the router helper?</skein_peer_message>`
	wakePayload, _ := json.Marshal(protocol.TurnStartedPayload{
		TurnID: "turn-wake-1",
		Prompt: wakePrompt,
	})
	mock.timelines["sess-beta"] = []protocol.EventEnvelope{
		{
			Seq:       1,
			SessionID: "sess-beta",
			TurnID:    "turn-wake-1",
			Type:      protocol.EventTurnStarted,
			Timestamp: baseTS,
			Payload:   wakePayload,
		},
	}
	mock.peerMessages = []protocol.PeerMessage{
		{
			ID:            "pmsg-wake-1",
			ProjectID:     "proj-peer",
			FromSessionID: "sess-alpha",
			FromTitle:     "Alpha Router Refactor",
			FromHarness:   protocol.HarnessCodex,
			FromBranch:    "feat/alpha",
			ToSessionID:   "sess-beta",
			ToTitle:       "Beta Handler Tests",
			Kind:          protocol.PeerMsgQuestion,
			Body:          "Can you expose the router helper?",
			HopDepth:      3,
			DeliveredSeq:  1,
			CreatedAt:     baseTS,
		},
	}

	pool := connectPeerMockPool(t, mock)
	defer pool.Close()
	hydratePeerWorkspace(t, pool, "host-local")

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)
	app.SyncFromPool()
	if !app.JumpToThread("host-local", "sess-beta") {
		t.Fatal("expected JumpToThread(sess-beta) to succeed")
	}
	tt.Frame()

	// 1. Live coupling while assistant turn is in-flight (!Done).
	liveCoupling := app.PeerCardCouplingForTest("sess-beta", "pmsg-wake-1")
	if !liveCoupling.Coupled || !liveCoupling.Live {
		t.Fatalf("expected live coupling {Coupled:true, Live:true}, got %+v", liveCoupling)
	}

	// Collapsed woke card shows direction badge, identity, secondary cues, and body preview.
	for _, want := range []string{
		"[codex · feat/alpha]",
		"question",
		"↘ Received",
		"· woke",
		"· hop 3",
		"Can you expose the router helper?",
	} {
		if !tt.HasText(want) {
			t.Fatalf("expected collapsed Selvedge woke card to show %q; texts=%v", want, tt.Texts())
		}
	}

	// 2. Expand docket: verify hop footer, branch pills, and accessible route label.
	if err := tt.Click("Expand peer message from [codex · feat/alpha]"); err != nil {
		t.Fatalf("click expand toggle: %v", err)
	}
	tt.Frame()

	wantRouteEN := "From Alpha Router Refactor to Beta Handler Tests"
	requireAccess(t, tt, ui.RoleGroup, wantRouteEN)
	for _, want := range []string{
		"hop 3",
		"feat/alpha",
		"feat/beta",
		wantRouteEN,
	} {
		if !tt.HasText(want) {
			t.Fatalf("expected expanded Selvedge docket to show %q; texts=%v", want, tt.Texts())
		}
	}

	// 3. Toggle locale to zh-CN and verify localized hop cue, footer meta, route label, and existing woke strings.
	if err := app.Vim().Registry().Execute(vim.ActionToggleLocale, nil); err != nil {
		t.Fatalf("toggle locale to zh-CN: %v", err)
	}
	tt.Frame()
	wantRouteZH := "从 Alpha Router Refactor 发往 Beta Handler Tests"
	requireAccess(t, tt, ui.RoleGroup, wantRouteZH)
	for _, wantZH := range []string{
		"· 第 3 跳",
		"第 3 跳",
		"· 已唤醒",
		"收到",
		"当前会话",
		wantRouteZH,
	} {
		if !tt.HasText(wantZH) {
			t.Fatalf("expected zh-CN Selvedge docket to show %q; texts=%v", wantZH, tt.Texts())
		}
	}

	// 4. Complete the assistant turn -> coupling settles to {Coupled:true, Live:false}.
	asstPayload, _ := json.Marshal(protocol.MessageCompletedPayload{
		MessageID: "asst-wake-1",
		Role:      protocol.RoleAssistant,
		Content:   "Yes, exposing the router helper in this branch.",
	})
	mock.PushEvent(protocol.EventEnvelope{
		Seq:       2,
		SessionID: "sess-beta",
		TurnID:    "turn-wake-1",
		Type:      protocol.EventMessageCompleted,
		Timestamp: baseTS.Add(3 * time.Second),
		Payload:   asstPayload,
	})
	donePayload, _ := json.Marshal(protocol.TurnCompletedPayload{
		TurnID:     "turn-wake-1",
		StopReason: "end_turn",
	})
	mock.PushEvent(protocol.EventEnvelope{
		Seq:       3,
		SessionID: "sess-beta",
		TurnID:    "turn-wake-1",
		Type:      protocol.EventTurnCompleted,
		Timestamp: baseTS.Add(4 * time.Second),
		Payload:   donePayload,
	})

	waitForCondition(t, tt, 2*time.Second, func() bool {
		c := app.PeerCardCouplingForTest("sess-beta", "pmsg-wake-1")
		return c.Coupled && !c.Live && tt.HasText("Yes, exposing the router helper in this branch.")
	}, "coupled peer card to settle after MessageCompleted")
}

func TestPeerCardUnifiedChromeReplyQuoteFallbackAndReceiptJump(t *testing.T) {
	mock := newPeerMockDaemon("host-local")
	baseTS := time.Now().UTC().Add(-2 * time.Minute).Truncate(time.Millisecond)
	mock.peerMessages = []protocol.PeerMessage{
		{
			ID:            "pmsg-parent",
			ProjectID:     "proj-peer",
			FromSessionID: "sess-alpha",
			FromTitle:     "Alpha Router Refactor",
			FromHarness:   protocol.HarnessCodex,
			FromBranch:    "feat/alpha",
			ToSessionID:   "sess-beta",
			ToTitle:       "Beta Handler Tests",
			ToHarness:     protocol.HarnessOMP,
			ToBranch:      "feat/beta",
			Kind:          protocol.PeerMsgQuestion,
			Body:          "Parent question body line one\nParent question body line two",
			Artifacts:     []string{"parent-artifact.go"},
			DeliveredSeq:  1,
			CreatedAt:     baseTS,
		},
		{
			ID:            "pmsg-reply",
			ProjectID:     "proj-peer",
			FromSessionID: "sess-beta",
			FromTitle:     "Beta Handler Tests",
			FromHarness:   protocol.HarnessOMP,
			FromBranch:    "feat/beta",
			ToSessionID:   "sess-alpha",
			ToTitle:       "Alpha Router Refactor",
			Kind:          protocol.PeerMsgAnswer,
			ReplyToID:     "pmsg-parent",
			Body:          "Reply body from beta.",
			Artifacts:     []string{"reply-artifact.go"},
			DeliveredSeq:  2,
			CreatedAt:     baseTS.Add(time.Second),
		},
		{
			ID:            "pmsg-orphan",
			ProjectID:     "proj-peer",
			FromSessionID: "sess-beta",
			FromTitle:     "Beta Handler Tests",
			FromHarness:   protocol.HarnessOMP,
			FromBranch:    "feat/beta",
			ToSessionID:   "sess-alpha",
			ToTitle:       "Alpha Router Refactor",
			Kind:          protocol.PeerMsgAnswer,
			ReplyToID:     "pmsg-missing-parent",
			Body:          "Orphan reply body.",
			DeliveredSeq:  3,
			CreatedAt:     baseTS.Add(2 * time.Second),
		},
	}

	pool := connectPeerMockPool(t, mock)
	defer pool.Close()
	hydratePeerWorkspace(t, pool, "host-local")

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 900)
	app.SyncFromPool()
	if !app.JumpToThread("host-local", "sess-alpha") {
		t.Fatal("expected JumpToThread(sess-alpha) to succeed")
	}
	tt.Frame()

	// 1. Outgoing parent shows Sent badge, joined preview, and aggregated reply receipt.
	for _, want := range []string{
		"↗ Sent",
		"Parent question body line one Parent question body line two",
		"1 reply",
		"· [omp · feat/beta]",
		"Reply body from beta.",
	} {
		if !tt.HasText(want) {
			t.Fatalf("expected parent peer card to show %q; texts=%v", want, tt.Texts())
		}
	}
	if tt.HasText("parent-artifact.go") || tt.HasText("reply-artifact.go") {
		t.Fatalf("expected collapsed peer cards to hide artifact rows; texts=%v", tt.Texts())
	}

	// 2. Incoming reply quote renders "You" for the current session; missing parent falls back cleanly.
	for _, want := range []string{
		"↘ Received",
		"↩ Replying to You: Parent question body line one",
		"↩ Replying to an earlier message",
	} {
		if !tt.HasText(want) {
			t.Fatalf("expected incoming reply/orphan card to show %q; texts=%v", want, tt.Texts())
		}
	}

	// 3. Clicking the reply quote expands and scrolls/focuses its parent in the timeline.
	quoteLabel := "↩ Replying to You: Parent question body line one"
	if err := tt.Click(quoteLabel); err != nil {
		t.Fatalf("click reply quote: %v", err)
	}
	tt.Frame()
	if !tt.HasText("parent-artifact.go") {
		t.Fatalf("expected quote click to expand parent card and show its artifacts; texts=%v", tt.Texts())
	}

	// 4. Clicking the parent's reply receipt expands/focuses the latest reply card.
	if err := tt.Click("↩ 1 reply · [omp · feat/beta]"); err != nil {
		t.Fatalf("click reply receipt: %v", err)
	}
	tt.Frame()
	if !tt.HasText("reply-artifact.go") {
		t.Fatalf("expected receipt click to expand latest reply card and show its artifacts; texts=%v", tt.Texts())
	}
}

func TestQueueTrayFormatsPeerAndSubagentXMLPreviewsCleanly(t *testing.T) {
	mkEnv := func(seq uint64, typ protocol.EventType, payload any) protocol.EventEnvelope {
		t.Helper()
		env, err := protocol.NewEventEnvelope(seq, seq, "sess-alpha", "t1", time.Date(2026, 12, 31, 8, 0, int(seq), 0, time.UTC), typ, payload)
		if err != nil {
			t.Fatalf("NewEventEnvelope: %v", err)
		}
		return *env
	}
	mock := newPeerMockDaemon("host-local")
	mock.sessions[0].Status = protocol.SessionRunning
	mock.timelines["sess-alpha"] = []protocol.EventEnvelope{
		mkEnv(1, protocol.EventTurnQueued, protocol.TurnQueuedPayload{
			SessionID: "sess-alpha",
			QueueID:   "q-subagent",
			Action:    "queued",
			Position:  1,
			Prompt:    "<skein_subagent_completed child_session_id=\"child_1\" role=\"task\" harness=\"agy\" status=\"end_turn\">\n<title>Slice 2 Worker</title>\n<final_reply>Finished projection fix</final_reply>\n</skein_subagent_completed>",
		}),
		mkEnv(2, protocol.EventTurnQueued, protocol.TurnQueuedPayload{
			SessionID: "sess-alpha",
			QueueID:   "q-watch",
			Action:    "queued",
			Position:  2,
			Prompt:    "<skein_peer_watch_triggered watch_id=\"pw_1\" target=\"sess-beta\" reason=\"reply\">\n<reply from=\"sess-beta\" id=\"pm_9\">Tests green on beta</reply>\n</skein_peer_watch_triggered>",
		}),
		mkEnv(3, protocol.EventTurnQueued, protocol.TurnQueuedPayload{
			SessionID: "sess-alpha",
			QueueID:   "q-overlap",
			Action:    "queued",
			Position:  3,
			Prompt:    "[skein peer overlap] router.go is also touched by sess-beta",
		}),
		mkEnv(4, protocol.EventTurnQueued, protocol.TurnQueuedPayload{
			SessionID: "sess-alpha",
			QueueID:   "q-human",
			Action:    "queued",
			Position:  4,
			Prompt:    "Follow-up line 1\nFollow-up line 2",
		}),
	}

	pool := connectPeerMockPool(t, mock)
	defer pool.Close()
	hydratePeerWorkspace(t, pool, "host-local")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := pool.HydrateSessionTimeline(ctx, "host-local", "sess-alpha"); err != nil {
		t.Fatalf("HydrateSessionTimeline: %v", err)
	}

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 900)
	app.SyncFromPool()
	if !app.JumpToThread("host-local", "sess-alpha") {
		t.Fatal("expected JumpToThread(sess-alpha) to succeed")
	}
	tt.Frame()

	for _, want := range []string{
		"[agy] Slice 2 Worker · Finished projection fix",
		"[sess-beta] Tests green on beta",
		"[overlap] router.go is also touched by sess-beta",
		"Follow-up line 1 Follow-up line 2",
	} {
		if !tt.HasText(want) {
			t.Fatalf("expected queue tray to display %q; texts=%v", want, tt.Texts())
		}
	}
	for _, txt := range tt.Texts() {
		if strings.Contains(txt, "<skein_") {
			t.Fatalf("queue tray leaked raw XML tag in UI text: %q", txt)
		}
	}
}
