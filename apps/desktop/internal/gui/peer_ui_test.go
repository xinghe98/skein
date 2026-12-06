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
	mu           sync.Mutex
	hostID       string
	projects     []protocol.Project
	worktrees    map[string][]protocol.WorktreeInfo
	sessions     []protocol.Session
	timelines    map[string][]protocol.EventEnvelope
	presences    []protocol.PeerPresence
	overlaps     []protocol.FileOverlap
	peerMessages []protocol.PeerMessage
	policy       protocol.PeerPolicy

	listPeersCalls    atomic.Int32
	listMessagesCalls atomic.Int32
	policyGetCalls    atomic.Int32
	policySetCalls    atomic.Int32
	lastPolicySet     protocol.PeerPolicySetParams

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
			m.mu.Lock()
			list := append([]protocol.Session(nil), m.sessions...)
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
			m.mu.Lock()
			m.lastPolicySet = p
			if p.Policy != nil && p.Policy.Valid() {
				m.policy.Policy = *p.Policy
			}
			if p.Ambient != nil && p.Ambient.Valid() {
				m.policy.Ambient = *p.Ambient
			}
			updated := m.policy
			m.mu.Unlock()
			m.policySetCalls.Add(1)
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
			app.PeerPolicyMode() == protocol.PeerPolicyAskOnWake
	}, "refreshHostWorkspace to hydrate peer policy, presences, overlaps, and messages")

	if !tt.HasText("⚠ 1") {
		t.Fatalf("expected hydrated overlap warning badge '⚠ 1'; texts=%v", tt.Texts())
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
	wantAlphaTip := "⚠ 1 · 1 file overlap: internal/daemon/router.go (feat/beta)"
	wantBetaTip := "⚠ 1 · 1 file overlap: internal/daemon/router.go (feat/alpha)"
	if !tt.HasText(wantAlphaTip) {
		t.Fatalf("expected Attention sidebar overlap badge/label %q; texts=%v", wantAlphaTip, tt.Texts())
	}
	if !tt.HasText(wantBetaTip) {
		t.Fatalf("expected Attention sidebar overlap badge/label %q; texts=%v", wantBetaTip, tt.Texts())
	}
	// Clean thread has 0 overlaps: only 2 badges exist (sess-alpha and sess-beta), never 3.
	overlapTextCount := 0
	for _, txt := range tt.Texts() {
		if strings.HasPrefix(txt, "⚠ 1") {
			overlapTextCount++
		}
	}
	if overlapTextCount != 2 {
		t.Fatalf("expected exactly 2 overlap badges (zero noise on clean thread), got %d", overlapTextCount)
	}

	// Switch to Projects sidebar view and confirm badge parity + zero noise.
	if err := tt.Click("Projects"); err != nil {
		t.Fatalf("click Projects view: %v", err)
	}
	tt.Frame()
	if !tt.HasText(wantAlphaTip) {
		t.Fatalf("expected Projects sidebar overlap badge/label %q; texts=%v", wantAlphaTip, tt.Texts())
	}
	if !tt.HasText(wantBetaTip) {
		t.Fatalf("expected Projects sidebar overlap badge/label %q; texts=%v", wantBetaTip, tt.Texts())
	}
	overlapTextCount = 0
	for _, txt := range tt.Texts() {
		if strings.HasPrefix(txt, "⚠ 1") {
			overlapTextCount++
		}
	}
	if overlapTextCount != 2 {
		t.Fatalf("expected exactly 2 overlap badges in Projects view, got %d", overlapTextCount)
	}

	// Switch to zh-CN and confirm localized tooltip text.
	if err := app.Vim().Registry().Execute(vim.ActionToggleLocale, nil); err != nil {
		t.Fatalf("toggle locale: %v", err)
	}
	tt.Frame()
	wantAlphaTipZH := "⚠ 1 · 1 个文件碰撞：internal/daemon/router.go（feat/beta）"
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

	// 2. Collapsed by default: sender tag, kind badge, summary visible; body line 2, artifacts & Jump button hidden.
	for _, want := range []string{"[codex · feat/alpha]", "question", "Are you modifying router.go?"} {
		if !tt.HasText(want) {
			t.Fatalf("expected collapsed PeerCard to show %q; texts=%v", want, texts)
		}
	}
	for _, hidden := range []string{"Second line detail only visible when expanded.", "pkg/protocol/entities.go", "Jump to thread"} {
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
		"Jump to thread",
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
	for _, wantZH := range []string{"提问", "相关产物", "跳转到对话"} {
		if !tt.HasText(wantZH) {
			t.Fatalf("expected zh-CN expanded PeerCard to show %q; texts=%v", wantZH, tt.Texts())
		}
	}

	// 4. Click Jump to thread button -> switches active thread to sender sess-alpha!
	if err := tt.Click("跳转到对话"); err != nil {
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

	for _, want := range []string{"Collaboration Policy", "Off", "Ambient Read", "Ask on Wake", "Auto Collaborate", "Delta Ambient Injection"} {
		if !tt.HasText(want) {
			t.Fatalf("expected Peer Collaboration settings row text %q; texts=%v", want, tt.Texts())
		}
	}
	if app.PeerPolicyMode() != protocol.PeerPolicyAmbientRead || app.PeerAmbientMode() != protocol.PeerAmbientDelta {
		t.Fatalf("unexpected default peer policy state: policy=%s ambient=%s", app.PeerPolicyMode(), app.PeerAmbientMode())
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

	// 2. Toggle Delta Ambient Injection switch OFF -> updates live pool & persists config.toml.
	ambientSwitch := requireAccess(t, tt, ui.RoleSwitch, "Delta Ambient Injection")
	tt.ClickAt(ambientSwitch.Bounds.X+ambientSwitch.Bounds.W/2, ambientSwitch.Bounds.Y+ambientSwitch.Bounds.H/2)
	waitForCondition(t, tt, 2*time.Second, func() bool {
		return mock.policySetCalls.Load() >= 2
	}, "peer.policy.set RPC after toggling Delta Ambient Injection")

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
