package gui_test

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/apps/desktop/internal/gui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

type acMockServer struct {
	mu           sync.Mutex
	activeSrv    *pipeJSONStream
	seq          uint64
	sessionSeq   uint64
	projects     []protocol.Project
	worktrees    map[string][]protocol.WorktreeInfo
	sessions     map[string][]protocol.Session
	presences    map[string][]protocol.PeerPresence
	roles        []protocol.ResolvedModelRole
	filesByWT    map[string][]string
	commandsByID map[string][]protocol.SlashCommand
	filesCalls   []protocol.ListWorktreeFilesParams
	cmdCalls     []protocol.ListSessionCommandsParams
	rolesCalls   int
	turnCalls    []protocol.StartTurnParams
	createCalls  []protocol.CreateSessionParams
	diffPatch    string
	diffFiles    []protocol.DiffFileStat
}

func newACMockServer() *acMockServer {
	return &acMockServer{
		seq: 1,
		filesByWT: map[string][]string{
			"wt-ac-main": {
				"README.md",
				"cmd/skeind/main.go",
				"internal/transport/ssh.go",
				"internal/transport/tls.go",
				"apps/desktop/internal/gui/composer_autocomplete.go",
			},
		},
		commandsByID: map[string][]protocol.SlashCommand{
			"sess-ac-1": {
				{Name: "plan", Description: "Create a structured implementation plan", InputHint: "<task>", Source: "agent"},
				{Name: "compact", Description: "Summarize conversation history", Source: "agent"},
				{Name: "impeccable", Description: "Polish frontend interface craft", Source: "skill"},
				{Name: "grill-me", Description: "Interview to align design decisions", Source: "agent"},
			},
		},
		diffFiles: []protocol.DiffFileStat{
			{Path: "internal/transport/tls.go", Status: "M", Additions: 12, Deletions: 2},
		},
		diffPatch: "diff --git a/internal/transport/tls.go b/internal/transport/tls.go\n--- a/internal/transport/tls.go\n+++ b/internal/transport/tls.go\n@@ -1,1 +1,2 @@\n package transport\n+// updated\n",
	}
}

func (m *acMockServer) Mode() protocol.TransportMode { return protocol.TransportLocal }

func (m *acMockServer) Dial(_ context.Context, _ transport.EndpointConfig) (transport.Stream, error) {
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	cli := &pipeJSONStream{r: s2cR, w: c2sW}
	srv := &pipeJSONStream{r: c2sR, w: s2cW}
	go m.serve(srv)
	return cli, nil
}

func (m *acMockServer) pushCommandsUpdated(sessionID string, cmds []protocol.SlashCommand) {
	m.mu.Lock()
	m.commandsByID[sessionID] = append([]protocol.SlashCommand(nil), cmds...)
	srv := m.activeSrv
	m.seq++
	m.sessionSeq++
	seq := m.seq
	sseq := m.sessionSeq
	m.mu.Unlock()
	if srv == nil {
		return
	}
	env, err := protocol.NewEventEnvelope(seq, sseq, sessionID, "", time.Now().UTC(), protocol.EventCommandsUpdated, protocol.CommandsUpdatedPayload{
		Commands: cmds,
	})
	if err != nil {
		return
	}
	notif, err := protocol.NewNotification(protocol.NotifyEvent, env)
	if err != nil {
		return
	}
	raw, err := json.Marshal(notif)
	if err != nil {
		return
	}
	_ = srv.WriteFrame(context.Background(), raw)
}

func (m *acMockServer) pushRolesUpdated(roles []protocol.ResolvedModelRole) {
	m.mu.Lock()
	m.roles = append([]protocol.ResolvedModelRole(nil), roles...)
	srv := m.activeSrv
	m.mu.Unlock()
	if srv == nil {
		return
	}
	notif, err := protocol.NewNotification(protocol.NotifyRolesUpdated, protocol.RolesUpdatedPayload{
		Roles: roles,
	})
	if err != nil {
		return
	}
	raw, err := json.Marshal(notif)
	if err != nil {
		return
	}
	_ = srv.WriteFrame(context.Background(), raw)
}

func (m *acMockServer) serve(s *pipeJSONStream) {
	defer s.Close()
	caps := protocol.Capabilities{
		CanSteer:            true,
		CanResume:           true,
		SupportsThinking:    true,
		SupportsApprovals:   true,
		SupportsModelSwitch: true,
		SupportsCancel:      true,
	}
	now := time.Now().UTC()

	sendOK := func(reqID json.RawMessage, res any) {
		resp, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      reqID,
			"result":  res,
		})
		_ = s.WriteFrame(context.Background(), resp)
	}

	for {
		raw, err := s.ReadFrame(context.Background())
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
		reqID := append(json.RawMessage(nil), req.ID...)

		switch req.Method {
		case protocol.MethodAuthHandshake:
			sendOK(reqID, protocol.AuthHandshakeResponse{
				HostID:        "host-ac",
				HostName:      "acbox",
				DaemonVersion: "0.2.0",
				SchemaVersion: protocol.SchemaVersion,
				CurrentSeq:    1,
				ZeroTelemetry: true,
				Harnesses: []protocol.HarnessInfo{
					{
						Kind:          protocol.HarnessAntigravity,
						DisplayName:   "Antigravity ACP",
						Available:     true,
						Capabilities:  caps,
						CatalogStatus: "ready",
						Models: []protocol.ModelInfo{
							{ID: "gemini-3-pro", DisplayName: "Gemini 3 Pro", Provider: "Google", Default: true},
						},
					},
				},
			})
		case protocol.MethodEventsReplay:
			sendOK(reqID, protocol.ReplayEventsResult{Events: nil, CurrentSeq: 1, HasMore: false})
		case protocol.MethodEventsSubscribe:
			m.mu.Lock()
			m.activeSrv = s
			m.mu.Unlock()
			sendOK(reqID, map[string]any{"subscribed": true})
		case protocol.MethodProjectList:
			m.mu.Lock()
			projs := append([]protocol.Project(nil), m.projects...)
			m.mu.Unlock()
			if len(projs) == 0 {
				projs = []protocol.Project{
					{ID: "proj-ac", HostID: "host-ac", Name: "skein", RootPath: "/repo/skein", DefaultBranch: "main"},
				}
			}
			sendOK(reqID, projs)
		case protocol.MethodWorktreeList:
			var p struct {
				ProjectID string `json:"project_id"`
			}
			_ = json.Unmarshal(req.Params, &p)
			m.mu.Lock()
			var wts []protocol.WorktreeInfo
			if m.worktrees != nil {
				wts = append([]protocol.WorktreeInfo(nil), m.worktrees[p.ProjectID]...)
			}
			m.mu.Unlock()
			if len(wts) == 0 && (p.ProjectID == "" || p.ProjectID == "proj-ac") {
				wts = []protocol.WorktreeInfo{
					{ID: "wt-ac-main", ProjectID: "proj-ac", Name: "main", Path: "/repo/skein", Branch: "main", BaseBranch: "main", IsMain: true},
				}
			}
			sendOK(reqID, wts)
		case protocol.MethodWorktreeDiff:
			var p struct {
				WorktreeID string `json:"worktree_id"`
			}
			_ = json.Unmarshal(req.Params, &p)
			wtID := p.WorktreeID
			if wtID == "" {
				wtID = "wt-ac-main"
			}
			m.mu.Lock()
			diff := protocol.DiffUpdatedPayload{
				WorktreeID:     wtID,
				Patch:          m.diffPatch,
				Files:          append([]protocol.DiffFileStat(nil), m.diffFiles...),
				TotalAdditions: 12,
				TotalDeletions: 2,
			}
			m.mu.Unlock()
			sendOK(reqID, diff)
		case protocol.MethodWorktreeFiles:
			var p protocol.ListWorktreeFilesParams
			_ = json.Unmarshal(req.Params, &p)
			m.mu.Lock()
			m.filesCalls = append(m.filesCalls, p)
			files := append([]string(nil), m.filesByWT[p.WorktreeID]...)
			if len(files) == 0 {
				files = append([]string(nil), m.filesByWT["wt-ac-main"]...)
			}
			m.mu.Unlock()
			sendOK(reqID, protocol.ListWorktreeFilesResult{
				WorktreeID: p.WorktreeID,
				Files:      files,
			})
		case protocol.MethodSessionList:
			var p struct {
				ProjectID string `json:"project_id"`
			}
			_ = json.Unmarshal(req.Params, &p)
			m.mu.Lock()
			var sessList []protocol.Session
			if m.sessions != nil {
				sessList = append([]protocol.Session(nil), m.sessions[p.ProjectID]...)
			}
			m.mu.Unlock()
			if m.sessions == nil {
				sessList = []protocol.Session{
					{
						ID:           "sess-ac-1",
						ProjectID:    "proj-ac",
						WorktreeID:   "wt-ac-main",
						HostID:       "host-ac",
						Title:        "Autocomplete verification session",
						Harness:      protocol.HarnessAntigravity,
						Model:        "gemini-3-pro",
						AccessMode:   protocol.AccessAsk,
						Status:       protocol.SessionIdle,
						Capabilities: caps,
						CreatedAt:    now.Add(-5 * time.Minute),
						UpdatedAt:    now,
					},
				}
			}
			sendOK(reqID, sessList)
		case protocol.MethodSessionCreate:
			var p protocol.CreateSessionParams
			_ = json.Unmarshal(req.Params, &p)
			m.mu.Lock()
			m.createCalls = append(m.createCalls, p)
			created := protocol.Session{
				ID:           "sess-ac-draft-new",
				ProjectID:    p.ProjectID,
				WorktreeID:   p.WorktreeID,
				HostID:       "host-ac",
				Title:        p.Title,
				Harness:      p.Harness,
				Model:        p.Model,
				AccessMode:   p.AccessMode,
				Status:       protocol.SessionIdle,
				Capabilities: caps,
				CreatedAt:    now,
				UpdatedAt:    now,
			}
			if m.sessions != nil {
				m.sessions[p.ProjectID] = append(m.sessions[p.ProjectID], created)
			}
			m.mu.Unlock()
			sendOK(reqID, created)
		case protocol.MethodPeerList:
			var p protocol.PeerListParams
			_ = json.Unmarshal(req.Params, &p)
			m.mu.Lock()
			peers := append([]protocol.PeerPresence(nil), m.presences[p.ProjectID]...)
			m.mu.Unlock()
			sendOK(reqID, protocol.PeerListResult{
				ProjectID: p.ProjectID,
				Peers:     peers,
			})
		case protocol.MethodRolesList:
			m.mu.Lock()
			m.rolesCalls++
			roles := append([]protocol.ResolvedModelRole(nil), m.roles...)
			m.mu.Unlock()
			sendOK(reqID, protocol.RolesListResult{
				Roles: roles,
			})
		case protocol.MethodSessionCommands:
			var p protocol.ListSessionCommandsParams
			_ = json.Unmarshal(req.Params, &p)
			m.mu.Lock()
			m.cmdCalls = append(m.cmdCalls, p)
			cmds := append([]protocol.SlashCommand(nil), m.commandsByID[p.SessionID]...)
			m.mu.Unlock()
			sendOK(reqID, cmds)
		case protocol.MethodApprovalList:
			sendOK(reqID, []protocol.ApprovalRequest{})
		case protocol.MethodTurnStart:
			var p protocol.StartTurnParams
			_ = json.Unmarshal(req.Params, &p)
			m.mu.Lock()
			m.turnCalls = append(m.turnCalls, p)
			m.mu.Unlock()
			sendOK(reqID, map[string]any{"turn_id": "turn-1"})
		default:
			sendOK(reqID, map[string]any{"ok": true})
		}
	}
}

func setupACTestAppWithServer(t *testing.T, srv *acMockServer, locale string, width, height int, targetSessionID string) (*acMockServer, *gui.App, *ui.Tester, func()) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	pool := client.NewPool(client.PoolOptions{LocalDialer: srv, DisableAutoReconnect: true})
	if err := pool.AddHost(protocol.HostInfo{
		ID:            "host-ac",
		Name:          "acbox",
		Mode:          protocol.TransportLocal,
		Address:       "mock://ac",
		ZeroTelemetry: true,
	}, "tok"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-ac"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	projs, err := pool.ListProjects(ctx, "host-ac")
	if err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	for _, p := range projs {
		wts, _ := pool.ListWorktrees(ctx, "host-ac", p.ID)
		for _, wt := range wts {
			_, _ = pool.DiffWorktree(ctx, "host-ac", wt.ID)
		}
		_, _ = pool.ListSessions(ctx, "host-ac", p.ID, false)
		_, _ = pool.ListPeers(ctx, "host-ac", protocol.PeerListParams{ProjectID: p.ID})
	}
	if len(srv.roles) > 0 {
		_, _ = pool.ListRoles(ctx, "host-ac", false)
	}

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: locale,
		HomeDir:       t.TempDir(),
		Pool:          pool,
	})
	tt := ui.NewTester(app.View, float32(width), float32(height))

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if app.ActiveThreadID() != "" {
			if targetSessionID == "" || app.ActiveThreadID() == targetSessionID {
				break
			}
			if app.JumpToThread("host-ac", targetSessionID) {
				tt.Frame()
				if app.ActiveThreadID() == targetSessionID {
					break
				}
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if targetSessionID != "" && app.ActiveThreadID() != targetSessionID {
		t.Fatalf("expected active thread %q, got %q", targetSessionID, app.ActiveThreadID())
	}

	cleanup := func() {
		app.Close()
		_ = pool.Close()
	}
	return srv, app, tt, cleanup
}

func setupACTestAppWithSize(t *testing.T, locale string, width, height int) (*acMockServer, *gui.App, *ui.Tester, func()) {
	t.Helper()
	return setupACTestAppWithServer(t, newACMockServer(), locale, width, height, "sess-ac-1")
}

func setupACTestApp(t *testing.T, locale string) (*acMockServer, *gui.App, *ui.Tester, func()) {
	t.Helper()
	return setupACTestAppWithSize(t, locale, 1360, 860)
}

func waitForACItems(t *testing.T, tt *ui.Tester, app *gui.App, wantKind string, minCount int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if app.IsComposerAutocompleteOpen() && app.ComposerAutocompleteKind() == wantKind && app.ComposerAutocompleteCount() >= minCount {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for autocomplete kind=%q count>=%d (open=%v kind=%q count=%d)",
		wantKind, minCount, app.IsComposerAutocompleteOpen(), app.ComposerAutocompleteKind(), app.ComposerAutocompleteCount())
}

func TestComposerAtFileAutocompleteAndAttachments(t *testing.T) {
	srv, app, tt, cleanup := setupACTestApp(t, "en-US")
	defer cleanup()

	// Enter composer INSERT mode and type '@'.
	tt.Type("i")
	if app.Vim().Context() != vim.CtxComposer || app.Vim().Mode() != vim.ModeInsert {
		t.Fatalf("expected composer INSERT, got ctx=%s mode=%s", app.Vim().Context(), app.Vim().Mode())
	}

	tt.Type("Inspect @")
	waitForACItems(t, tt, app, "file", 5)

	if !tt.HasText("Files") {
		t.Fatal("expected Files header in @ autocomplete popover")
	}
	if !tt.HasText("modified") {
		t.Fatal("expected modified badge on diff file tls.go")
	}

	// Verify worktree.files RPC was actually invoked.
	srv.mu.Lock()
	filesCalls := len(srv.filesCalls)
	srv.mu.Unlock()
	if filesCalls == 0 {
		t.Fatal("expected worktree.files RPC to be called when typing '@'")
	}

	// Filter with fuzzy query "trans" -> matches folder internal/transport/ (index 0, basename prefix),
	// followed by internal/transport/tls.go (index 1, Modified) and internal/transport/ssh.go (index 2).
	tt.Type("trans")
	tt.Frame()
	if app.ComposerAutocompleteCount() != 3 {
		t.Fatalf("expected 3 filtered transport candidates (dir + 2 files), got %d", app.ComposerAutocompleteCount())
	}

	// Navigate with Tab / Shift+Tab / Down / Ctrl+N / Ctrl+P (Ctrl+P must NOT open command picker).
	tt.Key(0, ui.KeyTab)        // selects tls.go (index 1); must NOT accept prematurely
	tt.Key(ui.Shift, ui.KeyTab) // back to internal/transport/ (index 0)
	if !app.IsComposerAutocompleteOpen() {
		t.Fatal("expected Tab / Shift+Tab to cycle autocomplete without closing popover")
	}
	tt.Key(0, ui.KeyDown)    // selects tls.go (index 1)
	tt.Key(ui.Ctrl, ui.KeyP) // back to internal/transport/ (index 0)
	if _, ok := tt.Find("picker-panel"); ok {
		t.Fatal("Ctrl+P while autocomplete is open must navigate autocomplete, not open fuzzy picker")
	}
	tt.Key(ui.Ctrl, ui.KeyN) // selects tls.go (index 1)
	tt.Key(ui.Ctrl, ui.KeyN) // selects ssh.go (index 2)

	// Accept with Enter -> inserts @internal/transport/ssh.go with trailing space, closes popup, restores IME.
	tt.Key(0, ui.KeyEnter)
	tt.Frame()

	if app.IsComposerAutocompleteOpen() {
		t.Fatal("expected autocomplete popover closed after accepting with Enter")
	}
	wantDraft := "Inspect @internal/transport/ssh.go "
	if got := app.ComposerDraft(); got != wantDraft {
		t.Fatalf("expected draft %q, got %q", wantDraft, got)
	}
	if app.Vim().IsASCIIGuardActive() || !app.Vim().InputMethodEnabled() {
		t.Fatalf("expected ASCII guard cleared & IME restored after accepting @file, guard=%v ime=%v",
			app.Vim().IsASCIIGuardActive(), app.Vim().InputMethodEnabled())
	}

	// Also add a second file via click.
	tt.Type("and @tls")
	tt.Frame()
	if !app.IsComposerAutocompleteOpen() || app.ComposerAutocompleteCount() < 1 {
		t.Fatalf("expected @tls to reopen file autocomplete, open=%v count=%d", app.IsComposerAutocompleteOpen(), app.ComposerAutocompleteCount())
	}
	rowAcc, ok := tt.AccessByRole(ui.RoleListItem, "internal/transport/tls.go")
	if !ok {
		t.Fatalf("expected clickable RoleListItem row for internal/transport/tls.go; access=%+v", tt.AccessAll())
	}
	tt.ClickAt(ui.Point{X: rowAcc.Bounds.X + rowAcc.Bounds.W/2, Y: rowAcc.Bounds.Y + rowAcc.Bounds.H/2})
	tt.Frame()
	if app.IsComposerAutocompleteOpen() {
		t.Fatal("expected autocomplete closed after mouse click acceptance")
	}
	if !strings.Contains(app.ComposerDraft(), "@internal/transport/tls.go ") {
		t.Fatalf("expected clicked file inserted in draft, got %q", app.ComposerDraft())
	}

	// Submit prompt with Enter -> turn.start receives both native ContextAttachments.
	tt.Key(0, ui.KeyEnter)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		srv.mu.Lock()
		n := len(srv.turnCalls)
		srv.mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	srv.mu.Lock()
	defer srv.mu.Unlock()
	if len(srv.turnCalls) != 1 {
		t.Fatalf("expected 1 turn.start call, got %d", len(srv.turnCalls))
	}
	gotAtts := srv.turnCalls[0].Attachments
	if len(gotAtts) != 2 {
		t.Fatalf("expected 2 file attachments on turn.start, got %+v", gotAtts)
	}
	if gotAtts[0].Kind != "file" || gotAtts[0].Path != "internal/transport/ssh.go" ||
		gotAtts[1].Kind != "file" || gotAtts[1].Path != "internal/transport/tls.go" {
		t.Fatalf("unexpected attachments: %+v", gotAtts)
	}
}

func TestComposerSlashCommandAutocompleteAndLiveUpdates(t *testing.T) {
	srv, app, tt, cleanup := setupACTestApp(t, "en-US")
	defer cleanup()

	tt.Type("i")
	tt.Type("/")
	waitForACItems(t, tt, app, "command", 4)

	if !tt.HasText("Commands") {
		t.Fatal("expected Commands header in / autocomplete popover")
	}
	if !tt.HasText("/plan") || !tt.HasText("/impeccable") {
		t.Fatal("expected live session commands /plan and /impeccable in popover")
	}
	if !tt.HasText("skill") || !tt.HasText("cmd") {
		t.Fatal("expected skill and cmd badges in popover")
	}

	// Verify live EventCommandsUpdated dynamically refreshes visible commands.
	srv.pushCommandsUpdated("sess-ac-1", []protocol.SlashCommand{
		{Name: "plan", Description: "Create a structured plan", Source: "agent"},
		{Name: "boost", Description: "Deep parallel orchestration", Source: "agent"},
		{Name: "hyperframes", Description: "Render video motion graphics", Source: "skill"},
	})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if tt.HasText("/hyperframes") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !tt.HasText("/hyperframes") {
		t.Fatal("expected live EventCommandsUpdated to add /hyperframes to open autocomplete popover")
	}

	// Filter to /hyp and accept with Enter (must complete, NOT submit turn).
	tt.Type("hyp")
	tt.Frame()
	if app.ComposerAutocompleteCount() != 1 {
		t.Fatalf("expected 1 filtered command for /hyp, got %d", app.ComposerAutocompleteCount())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()

	if app.IsComposerAutocompleteOpen() {
		t.Fatal("expected autocomplete closed after Enter acceptance")
	}
	if got := app.ComposerDraft(); got != "/hyperframes " {
		t.Fatalf("expected draft %q after Enter completion, got %q", "/hyperframes ", got)
	}
	srv.mu.Lock()
	turns := len(srv.turnCalls)
	srv.mu.Unlock()
	if turns != 0 {
		t.Fatalf("Enter while autocomplete is open must accept completion rather than submitting turn, got %d turn calls", turns)
	}
	if app.Vim().IsASCIIGuardActive() || !app.Vim().InputMethodEnabled() {
		t.Fatalf("expected IME restored after /command completion, guard=%v ime=%v",
			app.Vim().IsASCIIGuardActive(), app.Vim().InputMethodEnabled())
	}
}

func TestComposerAutocompleteDismissAndNonTriggers(t *testing.T) {
	srv, app, tt, cleanup := setupACTestApp(t, "en-US")
	defer cleanup()

	tt.Type("i")

	// Email addresses and mid-word slashes must NOT trigger autocomplete.
	tt.Type("email user@example.com path src/foo.go ")
	tt.Frame()
	if app.IsComposerAutocompleteOpen() {
		t.Fatalf("expected email and path slashes not to trigger autocomplete, got kind=%q", app.ComposerAutocompleteKind())
	}

	// Typing @ triggers autocomplete; <C-e> dismisses while staying in INSERT, then <Enter> submits literally.
	tt.Type("@README")
	waitForACItems(t, tt, app, "file", 1)

	tt.Key(ui.Ctrl, ui.KeyE)
	tt.Frame()
	if app.IsComposerAutocompleteOpen() {
		t.Fatal("expected <C-e> to dismiss autocomplete popover")
	}
	if app.Vim().Mode() != vim.ModeInsert {
		t.Fatalf("expected <C-e> to remain in INSERT mode, got %s", app.Vim().Mode())
	}

	// Pressing Enter immediately submits instead of accepting autocomplete.
	tt.Key(0, ui.KeyEnter)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		srv.mu.Lock()
		n := len(srv.turnCalls)
		srv.mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	srv.mu.Lock()
	if len(srv.turnCalls) != 1 {
		srv.mu.Unlock()
		t.Fatalf("expected Enter after <C-e> dismiss to submit turn, got %d calls", len(srv.turnCalls))
	}
	srv.mu.Unlock()

	// Re-enter INSERT, type /plan, press <Esc> -> closes autocomplete AND exits INSERT to NORMAL.
	tt.Type("i")
	tt.Type("/plan")
	waitForACItems(t, tt, app, "command", 1)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if app.IsComposerAutocompleteOpen() {
		t.Fatal("expected <Esc> to close autocomplete popover")
	}
	if app.Vim().Mode() != vim.ModeNormal {
		t.Fatalf("expected <Esc> to exit INSERT -> NORMAL, got %s", app.Vim().Mode())
	}
}

func TestComposerAutocompleteChineseLocaleAndNarrowBounds(t *testing.T) {
	_, app, tt, cleanup := setupACTestAppWithSize(t, "zh-CN", 920, 580)
	defer cleanup()

	tt.Type("i")
	tt.Type("@")
	waitForACItems(t, tt, app, "file", 5)

	if !tt.HasText("文件引用") || !tt.HasText("已修改") {
		t.Fatal("expected zh-CN file autocomplete header '文件引用' and badge '已修改'")
	}

	popAcc, ok := tt.AccessByRole(ui.RoleList, "文件引用")
	if !ok {
		t.Fatalf("expected autocomplete popover RoleList '文件引用'; access=%+v", tt.AccessAll())
	}
	assertBoundsInViewport(t, "composer-autocomplete-popover", popAcc.Bounds, 920.5, 580.5)

	// Switch to / commands and verify zh-CN command labels.
	tt.Key(0, ui.KeyBackspace)
	tt.Type("/")
	waitForACItems(t, tt, app, "command", 4)
	if !tt.HasText("斜杠命令") || !tt.HasText("技能") || !tt.HasText("命令") {
		t.Fatal("expected zh-CN slash command labels '斜杠命令', '技能', '命令'")
	}
}

func newMultiSessionACMockServer() *acMockServer {
	now := time.Now().UTC()
	caps := protocol.Capabilities{
		CanSteer:            true,
		CanResume:           true,
		SupportsThinking:    true,
		SupportsApprovals:   true,
		SupportsModelSwitch: true,
		SupportsCancel:      true,
	}
	srv := newACMockServer()
	srv.projects = []protocol.Project{
		{ID: "proj-ac", HostID: "host-ac", Name: "skein", RootPath: "/repo/skein", DefaultBranch: "main"},
		{ID: "proj-other", HostID: "host-ac", Name: "other-repo", RootPath: "/repo/other", DefaultBranch: "main"},
	}
	srv.worktrees = map[string][]protocol.WorktreeInfo{
		"proj-ac": {
			{ID: "wt-ac-main", ProjectID: "proj-ac", Name: "main", Path: "/repo/skein", Branch: "main", BaseBranch: "main", IsMain: true},
			{ID: "wt-ac-feat", ProjectID: "proj-ac", Name: "file-links", Path: "/repo/skein-wt", Branch: "feat/file-links", BaseBranch: "main", IsMain: false},
		},
		"proj-other": {
			{ID: "wt-other-main", ProjectID: "proj-other", Name: "main", Path: "/repo/other", Branch: "main", BaseBranch: "main", IsMain: true},
		},
	}
	srv.sessions = map[string][]protocol.Session{
		"proj-ac": {
			{
				ID:           "sess-ac-1",
				ProjectID:    "proj-ac",
				WorktreeID:   "wt-ac-main",
				HostID:       "host-ac",
				Title:        "Autocomplete verification session",
				Harness:      protocol.HarnessAntigravity,
				Model:        "gemini-3-pro",
				AccessMode:   protocol.AccessAsk,
				Status:       protocol.SessionIdle,
				Capabilities: caps,
				CreatedAt:    now.Add(-10 * time.Minute),
				UpdatedAt:    now,
			},
			{
				ID:           "sess-ac-2",
				ProjectID:    "proj-ac",
				WorktreeID:   "wt-ac-feat",
				HostID:       "host-ac",
				Title:        "File Link UI Optimization",
				Harness:      protocol.HarnessAntigravity,
				Model:        "gemini-3-pro",
				AccessMode:   protocol.AccessAutoEdit,
				Status:       protocol.SessionRunning,
				Capabilities: caps,
				CreatedAt:    now.Add(-8 * time.Minute),
				// Deliberately older than idle sess-ac-3 to verify active-status ranking priority.
				UpdatedAt: now.Add(-3 * time.Minute),
			},
			{
				ID:           "sess-ac-3",
				ProjectID:    "proj-ac",
				WorktreeID:   "wt-ac-main",
				HostID:       "host-ac",
				Title:        "Auth Refactor",
				Harness:      protocol.HarnessCodex,
				Model:        "gpt-5.3-codex",
				AccessMode:   protocol.AccessAsk,
				Status:       protocol.SessionIdle,
				Capabilities: caps,
				CreatedAt:    now.Add(-6 * time.Minute),
				UpdatedAt:    now.Add(-2 * time.Minute),
			},
		},
		"proj-other": {
			{
				ID:           "sess-other",
				ProjectID:    "proj-other",
				WorktreeID:   "wt-other-main",
				HostID:       "host-ac",
				Title:        "Other Project Worker",
				Harness:      protocol.HarnessOpenCode,
				Model:        "claude-sonnet",
				AccessMode:   protocol.AccessAsk,
				Status:       protocol.SessionRunning,
				Capabilities: caps,
				CreatedAt:    now.Add(-4 * time.Minute),
				UpdatedAt:    now,
			},
		},
	}
	srv.presences = map[string][]protocol.PeerPresence{
		"proj-ac": {
			{
				SessionID:  "sess-ac-2",
				ProjectID:  "proj-ac",
				WorktreeID: "wt-ac-feat",
				Branch:     "feat/file-links",
				Harness:    protocol.HarnessAntigravity,
				Title:      "File Link UI Optimization",
				Status:     protocol.SessionRunning,
				ActiveTool: "edit_file",
				TouchedFiles: []string{
					"apps/desktop/internal/gui/timeline.go",
					"apps/desktop/internal/gui/markdown.go",
				},
				UpdatedAt: now.Add(-3 * time.Minute),
			},
		},
	}
	return srv
}

func TestComposerAtSessionAutocompleteDividerAndAttachments(t *testing.T) {
	srv, app, tt, cleanup := setupACTestAppWithServer(t, newMultiSessionACMockServer(), "en-US", 1360, 860, "sess-ac-1")
	defer cleanup()

	// Enter composer INSERT mode and type '@'.
	tt.Type("i")
	if app.Vim().Context() != vim.CtxComposer || app.Vim().Mode() != vim.ModeInsert {
		t.Fatalf("expected composer INSERT, got ctx=%s mode=%s", app.Vim().Context(), app.Vim().Mode())
	}

	tt.Type("Coordinate with @")
	waitForACItems(t, tt, app, "file", 7) // 2 sibling sessions + 5 workspace files

	// Header switches from "Files" to "Mentions" when same-project sibling sessions exist.
	if !tt.HasText("Mentions") {
		t.Fatalf("expected Mentions header in @ autocomplete popover; texts=%v", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleHeading, "Sessions"); !ok {
		t.Fatalf("expected Sessions section heading in @ autocomplete popover; access=%+v", tt.AccessAll())
	}
	filesHeaderAcc, ok := tt.AccessByRole(ui.RoleHeading, "Files")
	if !ok {
		t.Fatalf("expected Files section heading in @ autocomplete popover; access=%+v", tt.AccessAll())
	}

	// Prominent full-width 2px divider separates Sessions and Files.
	popAcc, ok := tt.AccessByRole(ui.RoleList, "Mentions")
	if !ok {
		t.Fatalf("expected Mentions RoleList popover; access=%+v", tt.AccessAll())
	}
	popRect := popAcc.Bounds
	divRect, ok := tt.Find("composer-ac-section-divider")
	if !ok {
		t.Fatal("expected composer-ac-section-divider between Sessions and Files")
	}
	if divRect.H < 1.9 || divRect.H > 2.1 {
		t.Fatalf("expected prominent ~2px section divider height, got %.4f", divRect.H)
	}
	if divRect.W < 100 {
		t.Fatalf("expected full-width section divider, got width %.1f", divRect.W)
	}
	if divRect.X < popRect.X-0.5 || divRect.X+divRect.W > popRect.X+popRect.W+0.5 {
		t.Fatalf("section divider overflows popover horizontally: div=%+v pop=%+v", divRect, popRect)
	}

	// Strict project & self scoping: sess-other (proj-other) and sess-ac-1 (self) MUST NOT appear as options.
	if _, ok := tt.AccessByRole(ui.RoleListItem, "Other Project Worker"); ok {
		t.Fatal("unrelated project session sess-other must not appear in @ autocomplete")
	}
	if _, ok := tt.AccessByRole(ui.RoleListItem, "Autocomplete verification session"); ok {
		t.Fatal("current session sess-ac-1 must not appear in @ autocomplete")
	}

	// Active running session sess-ac-2 sorts before idle sess-ac-3, before divider, before files.
	sess2Acc, ok := tt.AccessByRole(ui.RoleListItem, "File Link UI Optimization")
	if !ok {
		t.Fatalf("expected sibling session sess-ac-2 option in @ autocomplete; access=%+v", tt.AccessAll())
	}
	sess3Acc, ok := tt.AccessByRole(ui.RoleListItem, "Auth Refactor")
	if !ok {
		t.Fatalf("expected sibling session sess-ac-3 option in @ autocomplete; access=%+v", tt.AccessAll())
	}
	file1Acc, ok := tt.AccessByRole(ui.RoleListItem, "internal/transport/tls.go")
	if !ok {
		t.Fatalf("expected file row internal/transport/tls.go in @ autocomplete; access=%+v", tt.AccessAll())
	}
	if !(sess2Acc.Bounds.Y < sess3Acc.Bounds.Y &&
		sess3Acc.Bounds.Y < divRect.Y &&
		divRect.Y < filesHeaderAcc.Bounds.Y &&
		filesHeaderAcc.Bounds.Y < file1Acc.Bounds.Y) {
		t.Fatalf("unexpected vertical order: sess2=%.1f sess3=%.1f div=%.1f filesHdr=%.1f file1=%.1f",
			sess2Acc.Bounds.Y, sess3Acc.Bounds.Y, divRect.Y, filesHeaderAcc.Bounds.Y, file1Acc.Bounds.Y)
	}
	if !tt.HasText("Antigravity · feat/file-links · 2 files") {
		t.Fatalf("expected session secondary metadata with touched file count; texts=%v", tt.Texts())
	}
	if !tt.HasText("running") || !tt.HasText("idle") {
		t.Fatalf("expected localized session status badges 'running' and 'idle'; texts=%v", tt.Texts())
	}

	// Navigating with Down crosses seamlessly from Sessions (0 -> 1) into Files (2).
	tt.Key(0, ui.KeyDown) // sess-ac-3 (index 1)
	tt.Frame()
	if acc, ok := tt.AccessByRole(ui.RoleListItem, "Auth Refactor"); !ok || !acc.Selected {
		t.Fatalf("expected Down to select Auth Refactor (index 1), ok=%v acc=%+v", ok, acc)
	}
	tt.Key(0, ui.KeyDown) // internal/transport/tls.go (index 2, first file)
	tt.Frame()
	if acc, ok := tt.AccessByRole(ui.RoleListItem, "internal/transport/tls.go"); !ok || !acc.Selected {
		t.Fatalf("expected second Down to cross divider into first file row, ok=%v acc=%+v", ok, acc)
	}
	tt.Key(0, ui.KeyUp)
	tt.Key(0, ui.KeyUp)
	tt.Frame()

	// Filter to "@optimiz" -> matches only sess-ac-2 (0 files match) and hides section divider.
	tt.Type("optimiz")
	tt.Frame()
	if app.ComposerAutocompleteCount() != 1 {
		t.Fatalf("expected 1 filtered match for @optimiz, got %d", app.ComposerAutocompleteCount())
	}
	if _, ok := tt.AccessByRole(ui.RoleListItem, "File Link UI Optimization"); !ok {
		t.Fatal("expected sess-ac-2 to match @optimiz")
	}
	if _, ok := tt.Find("composer-ac-section-divider"); ok {
		t.Fatal("section divider must be hidden when no files match")
	}
	if _, ok := tt.AccessByRole(ui.RoleHeading, "Files"); ok {
		t.Fatal("Files section header must be hidden when no files match")
	}

	// Non-matching query displays unified empty state copy when sibling sessions exist.
	tt.Type("zzz")
	tt.Frame()
	if app.ComposerAutocompleteCount() != 0 {
		t.Fatalf("expected 0 matches for @optimizzzz, got %d", app.ComposerAutocompleteCount())
	}
	if !tt.HasText("No matching sessions or files") {
		t.Fatalf("expected unified empty state copy 'No matching sessions or files'; texts=%v", tt.Texts())
	}
	tt.Key(0, ui.KeyBackspace)
	tt.Key(0, ui.KeyBackspace)
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	if app.ComposerAutocompleteCount() != 1 {
		t.Fatalf("expected 1 match restored after backspace, got %d", app.ComposerAutocompleteCount())
	}

	// Accept session with Enter -> inserts @[File Link UI Optimization] , closes popup, restores IME.
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if app.IsComposerAutocompleteOpen() {
		t.Fatal("expected autocomplete popover closed after accepting session with Enter")
	}
	wantDraft := "Coordinate with @[File Link UI Optimization] "
	if got := app.ComposerDraft(); got != wantDraft {
		t.Fatalf("expected draft %q, got %q", wantDraft, got)
	}
	if app.Vim().IsASCIIGuardActive() || !app.Vim().InputMethodEnabled() {
		t.Fatalf("expected ASCII guard cleared & IME restored after accepting @session, guard=%v ime=%v",
			app.Vim().IsASCIIGuardActive(), app.Vim().InputMethodEnabled())
	}

	// Also attach a file via @tls + mouse click.
	tt.Type("and @tls")
	tt.Frame()
	if !app.IsComposerAutocompleteOpen() || app.ComposerAutocompleteCount() < 1 {
		t.Fatalf("expected @tls to open autocomplete with file match, open=%v count=%d",
			app.IsComposerAutocompleteOpen(), app.ComposerAutocompleteCount())
	}
	rowAcc, ok := tt.AccessByRole(ui.RoleListItem, "internal/transport/tls.go")
	if !ok {
		t.Fatalf("expected clickable RoleListItem for internal/transport/tls.go; access=%+v", tt.AccessAll())
	}
	tt.ClickAt(ui.Point{X: rowAcc.Bounds.X + rowAcc.Bounds.W/2, Y: rowAcc.Bounds.Y + rowAcc.Bounds.H/2})
	tt.Frame()
	if app.IsComposerAutocompleteOpen() {
		t.Fatal("expected autocomplete closed after clicking file row")
	}

	// Submit with Enter -> turn.start receives BOTH session and file ContextAttachments.
	tt.Key(0, ui.KeyEnter)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		srv.mu.Lock()
		n := len(srv.turnCalls)
		srv.mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	srv.mu.Lock()
	if len(srv.turnCalls) != 1 {
		srv.mu.Unlock()
		t.Fatalf("expected 1 turn.start call, got %d", len(srv.turnCalls))
	}
	gotAtts := append([]protocol.ContextAttachment(nil), srv.turnCalls[0].Attachments...)
	srv.mu.Unlock()

	if len(gotAtts) != 2 {
		t.Fatalf("expected 2 attachments (1 session + 1 file) on turn.start, got %+v", gotAtts)
	}
	if gotAtts[0].Kind != protocol.ContextAttachmentSession ||
		gotAtts[0].Path != "sess-ac-2" ||
		gotAtts[0].Content != "File Link UI Optimization" {
		t.Fatalf("unexpected session attachment: %+v", gotAtts[0])
	}
	if gotAtts[1].Kind != protocol.ContextAttachmentFile ||
		gotAtts[1].Path != "internal/transport/tls.go" {
		t.Fatalf("unexpected file attachment: %+v", gotAtts[1])
	}

	// Verify timeline renders the session attachment chip with ◈ @<title>.
	tt.Frame()
	if !tt.HasText("◈ @File Link UI Optimization") {
		t.Fatalf("expected timeline user bubble to display session chip '◈ @File Link UI Optimization'; texts=%v", tt.Texts())
	}

	// Verify zero reactive hygiene violations across the entire autocomplete interaction.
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

func TestComposerAtSessionAutocompleteDraftModeAndChinese(t *testing.T) {
	_, app, tt, cleanup := setupACTestAppWithServer(t, newMultiSessionACMockServer(), "zh-CN", 920, 580, "sess-ac-1")
	defer cleanup()

	// 1. Active thread in zh-CN on narrow 920x580 viewport.
	tt.Type("i")
	tt.Type("@")
	waitForACItems(t, tt, app, "file", 7)

	for _, want := range []string{"引用", "同项目会话", "文件引用", "2 个文件"} {
		if !tt.HasText(want) {
			t.Fatalf("expected zh-CN session autocomplete label %q; texts=%v", want, tt.Texts())
		}
	}
	if _, ok := tt.Find("composer-ac-section-divider"); !ok {
		t.Fatal("expected composer-ac-section-divider in zh-CN session autocomplete")
	}
	popAcc, ok := tt.AccessByRole(ui.RoleList, "引用")
	if !ok {
		t.Fatalf("expected RoleList '引用' in zh-CN; access=%+v", tt.AccessAll())
	}
	assertBoundsInViewport(t, "composer-autocomplete-popover-zh", popAcc.Bounds, 920.5, 580.5)

	// Verify zh-CN empty state for combined mentions.
	tt.Type("zzznoMatch")
	tt.Frame()
	if !tt.HasText("未找到匹配的会话或文件") {
		t.Fatalf("expected zh-CN empty state '未找到匹配的会话或文件'; texts=%v", tt.Texts())
	}
	// Exit INSERT back to NORMAL and clear draft.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	// 2. Enter Draft Mode (activeThread == nil) while keeping proj-ac selected:
	//    collapse other-repo first, confirm proj-ac active, then collapse skein so flatThreads is empty.
	if err := tt.Click("other-repo"); err != nil {
		t.Fatalf("collapse other-repo: %v", err)
	}
	tt.Frame()
	if !app.JumpToThread("host-ac", "sess-ac-1") {
		t.Fatal("expected JumpToThread sess-ac-1 to keep proj-ac selected")
	}
	tt.Frame()
	skeinBtn, ok := tt.AccessByRole(ui.RoleButton, "skein")
	if !ok {
		t.Fatalf("missing skein project toggle button")
	}
	tt.ClickAt(ui.Point{X: skeinBtn.Bounds.X + skeinBtn.Bounds.W/2, Y: skeinBtn.Bounds.Y + skeinBtn.Bounds.H/2})
	tt.Frame()
	if app.ActiveThreadID() != "" {
		t.Fatalf("expected Draft Mode (ActiveThreadID == \"\"), got %q", app.ActiveThreadID())
	}
	if app.SelectedProjectID() != "proj-ac" {
		t.Fatalf("expected SelectedProjectID == \"proj-ac\" in Draft Mode, got %q", app.SelectedProjectID())
	}

	// Open composer INSERT and clear prior text, then type '@'.
	tt.Type("i")
	for range 16 {
		tt.Key(0, ui.KeyBackspace)
	}
	tt.Type("@")
	waitForACItems(t, tt, app, "file", 8) // ALL 3 active sessions in proj-ac + 5 workspace files

	for _, title := range []string{"Autocomplete verification session", "File Link UI Optimization", "Auth Refactor"} {
		if _, ok := tt.AccessByRole(ui.RoleListItem, title); !ok {
			t.Fatalf("expected Draft Mode to list all proj-ac sessions including %q; access=%+v", title, tt.AccessAll())
		}
	}
	if _, ok := tt.AccessByRole(ui.RoleListItem, "Other Project Worker"); ok {
		t.Fatal("Draft Mode must still exclude unrelated project session sess-other")
	}
	if _, ok := tt.Find("composer-ac-section-divider"); !ok {
		t.Fatal("expected composer-ac-section-divider in Draft Mode")
	}
}

func TestComposerAtSessionAutocompleteDuplicateTitleAndUnbracketedID(t *testing.T) {
	now := time.Now().UTC()
	caps := protocol.Capabilities{
		CanSteer:            true,
		CanResume:           true,
		SupportsThinking:    true,
		SupportsApprovals:   true,
		SupportsModelSwitch: true,
		SupportsCancel:      true,
	}
	srv := newACMockServer()
	srv.projects = []protocol.Project{
		{ID: "proj-ac", HostID: "host-ac", Name: "skein", RootPath: "/repo/skein", DefaultBranch: "main"},
	}
	srv.sessions = map[string][]protocol.Session{
		"proj-ac": {
			{
				ID:           "sess-ac-1",
				ProjectID:    "proj-ac",
				WorktreeID:   "wt-ac-main",
				HostID:       "host-ac",
				Title:        "Current Session",
				Harness:      protocol.HarnessAntigravity,
				Status:       protocol.SessionIdle,
				Capabilities: caps,
				CreatedAt:    now.Add(-10 * time.Minute),
				UpdatedAt:    now,
			},
			{
				ID:           "sess-dup-111111",
				ProjectID:    "proj-ac",
				WorktreeID:   "wt-ac-main",
				HostID:       "host-ac",
				Title:        "API Cleanup",
				Harness:      protocol.HarnessCodex,
				Status:       protocol.SessionRunning,
				Capabilities: caps,
				CreatedAt:    now.Add(-8 * time.Minute),
				UpdatedAt:    now.Add(-1 * time.Minute),
			},
			{
				ID:           "sess-dup-222222",
				ProjectID:    "proj-ac",
				WorktreeID:   "wt-ac-main",
				HostID:       "host-ac",
				Title:        "API Cleanup",
				Harness:      protocol.HarnessOpenCode,
				Status:       protocol.SessionIdle,
				Capabilities: caps,
				CreatedAt:    now.Add(-7 * time.Minute),
				UpdatedAt:    now.Add(-2 * time.Minute),
			},
		},
	}

	srv, app, tt, cleanup := setupACTestAppWithServer(t, srv, "en-US", 1360, 860, "sess-ac-1")
	defer cleanup()

	tt.Type("i")
	tt.Type("Compare @cleanup")
	waitForACItems(t, tt, app, "file", 2)

	// Pick the second duplicate-titled session (sess-dup-222222) via Tab + Enter -> disambiguated with short ID suffix.
	tt.Key(0, ui.KeyTab)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	wantDraft := "Compare @[API Cleanup (222222)] "
	if got := app.ComposerDraft(); got != wantDraft {
		t.Fatalf("expected disambiguated draft %q, got %q", wantDraft, got)
	}

	// Also add an unbracketed @<sessionID> mention manually and submit.
	tt.Type("with @sess-dup-111111")
	tt.Key(ui.Ctrl, ui.KeyE) // dismiss autocomplete so Enter submits literally
	tt.Frame()
	tt.Key(0, ui.KeyEnter)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		srv.mu.Lock()
		n := len(srv.turnCalls)
		srv.mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	srv.mu.Lock()
	defer srv.mu.Unlock()
	if len(srv.turnCalls) != 1 {
		t.Fatalf("expected 1 turn.start call, got %d", len(srv.turnCalls))
	}
	gotAtts := srv.turnCalls[0].Attachments
	if len(gotAtts) != 2 {
		t.Fatalf("expected 2 distinct session attachments, got %+v", gotAtts)
	}
	if gotAtts[0].Kind != protocol.ContextAttachmentSession || gotAtts[0].Path != "sess-dup-222222" || gotAtts[0].Content != "API Cleanup" ||
		gotAtts[1].Kind != protocol.ContextAttachmentSession || gotAtts[1].Path != "sess-dup-111111" || gotAtts[1].Content != "API Cleanup" {
		t.Fatalf("unexpected disambiguated/unbracketed session attachments: %+v", gotAtts)
	}
}

func testDelegatableACRoles() []protocol.ResolvedModelRole {
	return []protocol.ResolvedModelRole{
		{
			Name:            protocol.BuiltinRoleDefault,
			Builtin:         true,
			Configured:      true,
			Target:          protocol.ModelRoleTarget{Harness: protocol.HarnessCodex, Model: "gpt-5.3-codex", Effort: "medium"},
			EffectiveTarget: protocol.ModelRoleTarget{Harness: protocol.HarnessCodex, Model: "gpt-5.3-codex", Effort: "medium"},
			Available:       true,
		},
		{
			Name:            protocol.BuiltinRoleTask,
			Builtin:         true,
			Configured:      true,
			Target:          protocol.ModelRoleTarget{Harness: protocol.HarnessDroid, Model: "deepseek-v4.1-flash-1017"},
			EffectiveTarget: protocol.ModelRoleTarget{Harness: protocol.HarnessDroid, Model: "deepseek-v4.1-flash-1017"},
			Available:       true,
			When:            "Routine subtasks and quick searches",
			Ephemeral:       true,
		},
		{
			Name:            protocol.BuiltinRoleReview,
			Builtin:         true,
			Configured:      true,
			Target:          protocol.ModelRoleTarget{Harness: protocol.HarnessOMP, Model: "anthropic/claude-sonnet-4-5", Effort: "high"},
			EffectiveTarget: protocol.ModelRoleTarget{Harness: protocol.HarnessOMP, Model: "anthropic/claude-sonnet-4-5", Effort: "high"},
			Available:       true,
			AccessMode:      protocol.AccessPlan,
			When:            "Read-only code review",
			Ephemeral:       true,
		},
		{
			Name:              protocol.BuiltinRolePlan,
			Builtin:           true,
			Configured:        false,
			Available:         false,
			UnavailableReason: "not_configured",
			AccessMode:        protocol.AccessPlan,
		},
		{
			Name:            "auditor",
			Builtin:         false,
			Configured:      true,
			Target:          protocol.ModelRoleTarget{Harness: protocol.HarnessCodex, Model: "gpt-5.2-codex", Effort: "high"},
			EffectiveTarget: protocol.ModelRoleTarget{Harness: protocol.HarnessCodex, Model: "gpt-5.2-codex", Effort: "high"},
			Available:       true,
			When:            "Security and architecture audit",
			Ephemeral:       true,
		},
		{
			Name:              "offline_agy",
			Builtin:           false,
			Configured:        true,
			Target:            protocol.ModelRoleTarget{Harness: protocol.HarnessAntigravity, Model: "gemini-4-neon"},
			EffectiveTarget:   protocol.ModelRoleTarget{Harness: protocol.HarnessAntigravity, Model: "gemini-4-neon"},
			Available:         false,
			UnavailableReason: "harness_unavailable",
		},
	}
}

func TestComposerAtAutocompleteStrictOrderSessionsRolesFilesAndSubmit(t *testing.T) {
	srv := newMultiSessionACMockServer()
	srv.roles = testDelegatableACRoles()

	srv, app, tt, cleanup := setupACTestAppWithServer(t, srv, "en-US", 1360, 860, "sess-ac-1")
	defer cleanup()

	tt.Type("i")
	tt.Type("@")
	// 2 sibling sessions + 3 delegatable roles (task, review, auditor) + 5 workspace files + 8 ancestor dirs = 18 items.
	waitForACItems(t, tt, app, "file", 18)
	if app.ComposerAutocompleteCount() != 18 {
		t.Fatalf("expected exactly 18 @ items (2 sessions + 3 roles + 5 files + 8 dirs), got %d", app.ComposerAutocompleteCount())
	}

	// Default, unconfigured plan, and unavailable offline_agy roles MUST be excluded.
	for _, hidden := range []string{"@default", "@plan", "@offline_agy"} {
		if _, ok := tt.AccessByRole(ui.RoleListItem, hidden); ok {
			t.Fatalf("non-delegatable role %q must not appear in @ autocomplete", hidden)
		}
	}

	// Verify all three section headers exist.
	sessHdr, ok := tt.AccessByRole(ui.RoleHeading, "Sessions")
	if !ok {
		t.Fatalf("expected Sessions section heading; access=%+v", tt.AccessAll())
	}
	rolesHdr, ok := tt.AccessByRole(ui.RoleHeading, "Roles")
	if !ok {
		t.Fatalf("expected Roles section heading; access=%+v", tt.AccessAll())
	}
	filesHdr, ok := tt.AccessByRole(ui.RoleHeading, "Files")
	if !ok {
		t.Fatalf("expected Files section heading; access=%+v", tt.AccessAll())
	}

	// Verify strict vertical order: Sessions -> Roles -> Files!
	sess2Acc, ok := tt.AccessByRole(ui.RoleListItem, "File Link UI Optimization")
	if !ok {
		t.Fatal("missing sibling session File Link UI Optimization")
	}
	sess3Acc, ok := tt.AccessByRole(ui.RoleListItem, "Auth Refactor")
	if !ok {
		t.Fatal("missing sibling session Auth Refactor")
	}
	taskAcc, ok := tt.AccessByRole(ui.RoleListItem, "@task")
	if !ok {
		t.Fatalf("missing role @task; access=%+v", tt.AccessAll())
	}
	reviewAcc, ok := tt.AccessByRole(ui.RoleListItem, "@review")
	if !ok {
		t.Fatalf("missing role @review; access=%+v", tt.AccessAll())
	}
	auditorAcc, ok := tt.AccessByRole(ui.RoleListItem, "@auditor")
	if !ok {
		t.Fatalf("missing role @auditor; access=%+v", tt.AccessAll())
	}
	file1Acc, ok := tt.AccessByRole(ui.RoleListItem, "internal/transport/tls.go")
	if !ok {
		t.Fatalf("missing file internal/transport/tls.go; access=%+v", tt.AccessAll())
	}

	if !(sessHdr.Bounds.Y < sess2Acc.Bounds.Y &&
		sess2Acc.Bounds.Y < sess3Acc.Bounds.Y &&
		sess3Acc.Bounds.Y < rolesHdr.Bounds.Y &&
		rolesHdr.Bounds.Y < taskAcc.Bounds.Y &&
		taskAcc.Bounds.Y < reviewAcc.Bounds.Y &&
		reviewAcc.Bounds.Y < auditorAcc.Bounds.Y &&
		auditorAcc.Bounds.Y < filesHdr.Bounds.Y &&
		filesHdr.Bounds.Y < file1Acc.Bounds.Y) {
		t.Fatalf("strict Sessions -> Roles -> Files vertical order violated: sessHdr=%.1f sess2=%.1f sess3=%.1f rolesHdr=%.1f task=%.1f review=%.1f auditor=%.1f filesHdr=%.1f file1=%.1f",
			sessHdr.Bounds.Y, sess2Acc.Bounds.Y, sess3Acc.Bounds.Y, rolesHdr.Bounds.Y,
			taskAcc.Bounds.Y, reviewAcc.Bounds.Y, auditorAcc.Bounds.Y, filesHdr.Bounds.Y, file1Acc.Bounds.Y)
	}

	// Verify target summary & badges for role rows.
	if !tt.HasText("droid/deepseek-v4.1-flash-1017 · Routine subtasks and quick searches") {
		t.Fatalf("expected @task secondary target+when summary; texts=%v", tt.Texts())
	}
	if !tt.HasText("Role") || !tt.HasText("plan") {
		t.Fatalf("expected role badges 'Role' and 'plan'; texts=%v", tt.Texts())
	}

	// Verify keyboard Down navigation traverses Sessions -> Roles -> Files in exact order.
	tt.Key(0, ui.KeyDown) // index 1: sess-ac-3
	tt.Key(0, ui.KeyDown) // index 2: @task
	tt.Frame()
	if acc, ok := tt.AccessByRole(ui.RoleListItem, "@task"); !ok || !acc.Selected {
		t.Fatalf("expected 2x Down to select @task right after Sessions; ok=%v acc=%+v", ok, acc)
	}
	tt.Key(0, ui.KeyDown) // index 3: @review
	tt.Key(0, ui.KeyDown) // index 4: @auditor
	tt.Key(0, ui.KeyDown) // index 5: internal/transport/tls.go
	tt.Frame()
	if acc, ok := tt.AccessByRole(ui.RoleListItem, "internal/transport/tls.go"); !ok || !acc.Selected {
		t.Fatalf("expected Down past @auditor to land on first file row; ok=%v acc=%+v", ok, acc)
	}

	// Verify filtering by when, harness, and role name.
	tt.Type("security") // matches @auditor via When
	tt.Frame()
	if app.ComposerAutocompleteCount() != 1 {
		t.Fatalf("expected 1 match for @security (auditor via When), got %d", app.ComposerAutocompleteCount())
	}
	if _, ok := tt.AccessByRole(ui.RoleListItem, "@auditor"); !ok {
		t.Fatal("expected @auditor to match When query @security")
	}

	for range len("security") {
		tt.Key(0, ui.KeyBackspace)
	}
	tt.Type("droid") // matches @task via Harness
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleListItem, "@task"); !ok {
		t.Fatalf("expected @task to match harness query @droid; texts=%v", tt.Texts())
	}

	for range len("droid") {
		tt.Key(0, ui.KeyBackspace)
	}
	tt.Type("tas") // matches @task via Name prefix without matching sibling sessions
	tt.Frame()
	if acc, ok := tt.AccessByRole(ui.RoleListItem, "@task"); !ok || !acc.Selected {
		t.Fatalf("expected @task selected first for @tas; ok=%v acc=%+v", ok, acc)
	}

	// Accept @task with Enter -> inserts "@task ", closes popover, restores IME.
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if app.IsComposerAutocompleteOpen() {
		t.Fatal("expected autocomplete closed after accepting @task with Enter")
	}
	if got := app.ComposerDraft(); got != "@task " {
		t.Fatalf("expected draft \"@task \", got %q", got)
	}
	if app.Vim().IsASCIIGuardActive() || !app.Vim().InputMethodEnabled() {
		t.Fatalf("expected ASCII guard cleared & IME restored after accepting @task")
	}

	// Add prompt text + file mention + submit -> turn.start gets ContextAttachmentRole + ContextAttachmentFile,
	// and timeline bubble renders @task chip.
	tt.Type("summarize @README.md")
	tt.Key(ui.Ctrl, ui.KeyE)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		srv.mu.Lock()
		n := len(srv.turnCalls)
		srv.mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	srv.mu.Lock()
	if len(srv.turnCalls) != 1 {
		srv.mu.Unlock()
		t.Fatalf("expected 1 turn.start call, got %d", len(srv.turnCalls))
	}
	gotAtts := append([]protocol.ContextAttachment(nil), srv.turnCalls[0].Attachments...)
	srv.mu.Unlock()

	if len(gotAtts) != 2 {
		t.Fatalf("expected 2 attachments (1 role + 1 file), got %+v", gotAtts)
	}
	if gotAtts[0].Kind != protocol.ContextAttachmentRole ||
		gotAtts[0].Path != "task" ||
		gotAtts[0].Content != "droid/deepseek-v4.1-flash-1017" {
		t.Fatalf("unexpected role attachment: %+v", gotAtts[0])
	}
	if gotAtts[1].Kind != protocol.ContextAttachmentFile ||
		gotAtts[1].Path != "README.md" {
		t.Fatalf("unexpected file attachment: %+v", gotAtts[1])
	}

	// Verify optimistic user bubble displays @task chip.
	tt.Frame()
	if !tt.HasText("@task") {
		t.Fatalf("expected user bubble to render @task chip; texts=%v", tt.Texts())
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signal reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Errorf("owned-scope signal writes: %v", w)
	}
	if st := tt.StaticEffects(); len(st) > 0 {
		t.Errorf("static effects: %v", st)
	}
	if sw := tt.StoreWrites(); len(sw) > 0 {
		t.Errorf("store writes: %v", sw)
	}
}

func TestComposerAtRoleAutocompleteZhCNAndDraftMode(t *testing.T) {
	srv := newMultiSessionACMockServer()
	srv.roles = testDelegatableACRoles()

	srv, app, tt, cleanup := setupACTestAppWithServer(t, srv, "zh-CN", 1100, 720, "sess-ac-1")
	defer cleanup()

	// 1. Verify zh-CN localized Roles section header and badge.
	tt.Type("i")
	tt.Type("@")
	waitForACItems(t, tt, app, "file", 10)
	for _, want := range []string{"引用", "同项目会话", "角色", "文件引用", "plan"} {
		if !tt.HasText(want) {
			t.Fatalf("expected zh-CN autocomplete text %q; texts=%v", want, tt.Texts())
		}
	}
	if _, ok := tt.AccessByRole(ui.RoleHeading, "角色"); !ok {
		t.Fatalf("expected zh-CN Roles RoleHeading '角色'; access=%+v", tt.AccessAll())
	}

	// Dismiss and switch to Draft Mode (activeThread == nil) while keeping proj-ac selected.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if err := tt.Click("other-repo"); err != nil {
		t.Fatalf("collapse other-repo: %v", err)
	}
	tt.Frame()
	if !app.JumpToThread("host-ac", "sess-ac-1") {
		t.Fatal("expected JumpToThread sess-ac-1 to keep proj-ac selected")
	}
	tt.Frame()
	skeinBtn, ok := tt.AccessByRole(ui.RoleButton, "skein")
	if !ok {
		t.Fatal("missing skein project toggle button")
	}
	tt.ClickAt(ui.Point{X: skeinBtn.Bounds.X + skeinBtn.Bounds.W/2, Y: skeinBtn.Bounds.Y + skeinBtn.Bounds.H/2})
	tt.Frame()
	if app.ActiveThreadID() != "" {
		t.Fatalf("expected Draft Mode, got activeThread=%q", app.ActiveThreadID())
	}

	tt.Type("i")
	tt.Key(0, ui.KeyBackspace) // remove earlier '@'
	tt.Type("@")
	// Draft mode: all 3 sessions in proj-ac + 3 delegatable roles + 5 files = 11 items.
	waitForACItems(t, tt, app, "file", 11)
	if _, ok := tt.AccessByRole(ui.RoleListItem, "@task"); !ok {
		t.Fatalf("expected @task role available in Draft Mode; access=%+v", tt.AccessAll())
	}
}

func TestComposerAtRoleAutocompleteCursorAtEnd(t *testing.T) {
	runCase := func(t *testing.T, vimEnabled bool, prefix, after string, viaClick bool) {
		t.Helper()
		srv := newMultiSessionACMockServer()
		srv.roles = testDelegatableACRoles()

		_, app, tt, cleanup := setupACTestAppWithServer(t, srv, "zh-CN", 1100, 720, "sess-ac-1")
		defer cleanup()

		if !vimEnabled {
			if err := app.Vim().Registry().Execute(vim.ActionToggleVimMode, nil); err != nil {
				t.Fatalf("disable Vim mode: %v", err)
			}
			tt.Frame()
		} else {
			tt.Type("i")
			tt.Frame()
		}

		if prefix != "" {
			tt.Type(prefix)
			tt.Frame()
		}
		if after != "" {
			tt.Type(after)
			tt.Frame()
			for range []rune(after) {
				tt.Key(0, ui.KeyLeft)
			}
			tt.Frame()
		}
		tt.Type("@")
		waitForACItems(t, tt, app, "file", 10)

		if viaClick {
			taskAcc, ok := tt.AccessByRole(ui.RoleListItem, "@task")
			if !ok {
				t.Fatalf("missing @task item; access=%+v", tt.AccessAll())
			}
			tt.ClickAt(ui.Point{
				X: taskAcc.Bounds.X + taskAcc.Bounds.W/2,
				Y: taskAcc.Bounds.Y + taskAcc.Bounds.H/2,
			})
		} else {
			// Move from 2 sibling sessions down to first role (@task) and accept with Enter
			tt.Key(0, ui.KeyDown)
			tt.Key(0, ui.KeyDown)
			tt.Frame()
			tt.Key(0, ui.KeyEnter)
		}
		tt.Frame()

		wantText := prefix + "@task " + after
		wantCur := len(prefix) + len("@task ")
		if got := app.ComposerDraft(); got != wantText {
			t.Fatalf("draft = %q, want %q", got, wantText)
		}
		if got := app.ComposerCursor(); got != wantCur {
			t.Fatalf("composer cursor = %d, want %d (text=%q)", got, wantCur, app.ComposerDraft())
		}

		// Typing immediately after accepting @task must insert AFTER "@task ", never between "@" and "task".
		tt.Type("看看")
		tt.Frame()
		wantTyped := prefix + "@task 看看" + after
		if got := app.ComposerDraft(); got != wantTyped {
			t.Fatalf("after follow-up typing: draft = %q, want %q (cur=%d)", got, wantTyped, app.ComposerCursor())
		}
	}

	t.Run("standard_bare_at_click", func(t *testing.T) { runCase(t, false, "", "", true) })
	t.Run("standard_bare_at_enter", func(t *testing.T) { runCase(t, false, "", "", false) })
	t.Run("vim_bare_at_click", func(t *testing.T) { runCase(t, true, "", "", true) })
	t.Run("vim_cjk_prefix_click", func(t *testing.T) { runCase(t, true, "请让 ", "", true) })
	t.Run("standard_cjk_mid_sentence_click", func(t *testing.T) { runCase(t, false, "请让 ", " 复核一下", true) })
}

func TestComposerAutocompleteTabShiftTabCyclingAndCustomKeymap(t *testing.T) {
	runMode := func(t *testing.T, vimEnabled bool) {
		t.Helper()
		srv, app, tt, cleanup := setupACTestApp(t, "zh-CN")
		defer cleanup()

		if !vimEnabled {
			if err := app.Vim().Registry().Execute(vim.ActionToggleVimMode, nil); err != nil {
				t.Fatalf("disable Vim mode: %v", err)
			}
			tt.Frame()
		} else {
			tt.Type("i")
			tt.Frame()
		}

		// 1. '@' completion: header hint advertises Tab/⇧Tab · ↵ · Esc, Tab wraps forward, Shift+Tab wraps backward.
		// Candidates for "@trans": [0]=internal/transport/, [1]=internal/transport/tls.go, [2]=internal/transport/ssh.go.
		tt.Type("@trans")
		waitForACItems(t, tt, app, "file", 3)

		if !tt.HasText("Tab/⇧Tab · ↵ · Esc") {
			t.Fatalf("expected updated hint 'Tab/⇧Tab · ↵ · Esc' in popover header; texts=%v", tt.Texts())
		}
		if acc, ok := tt.AccessByRole(ui.RoleListItem, "internal/transport/"); !ok || !acc.Selected {
			t.Fatalf("expected initial selection on internal/transport/, ok=%v acc=%+v", ok, acc)
		}

		// Tab -> tls.go (index 1) without closing popover or inserting '\t'.
		tt.Key(0, ui.KeyTab)
		tt.Frame()
		if !app.IsComposerAutocompleteOpen() {
			t.Fatal("Tab must cycle selection rather than closing @ autocomplete")
		}
		if acc, ok := tt.AccessByRole(ui.RoleListItem, "internal/transport/tls.go"); !ok || !acc.Selected {
			t.Fatalf("expected Tab to select tls.go, ok=%v acc=%+v", ok, acc)
		}

		// Second Tab -> ssh.go (index 2).
		tt.Key(0, ui.KeyTab)
		tt.Frame()
		if acc, ok := tt.AccessByRole(ui.RoleListItem, "internal/transport/ssh.go"); !ok || !acc.Selected {
			t.Fatalf("expected second Tab to select ssh.go, ok=%v acc=%+v", ok, acc)
		}

		// Third Tab wraps back to internal/transport/ (index 0).
		tt.Key(0, ui.KeyTab)
		tt.Frame()
		if acc, ok := tt.AccessByRole(ui.RoleListItem, "internal/transport/"); !ok || !acc.Selected {
			t.Fatalf("expected third Tab to wrap back to internal/transport/, ok=%v acc=%+v", ok, acc)
		}

		// Shift+Tab wraps backward from index 0 -> ssh.go (index 2).
		tt.Key(ui.Shift, ui.KeyTab)
		tt.Frame()
		if !app.IsComposerAutocompleteOpen() {
			t.Fatal("Shift+Tab must cycle backward without closing @ autocomplete")
		}
		if acc, ok := tt.AccessByRole(ui.RoleListItem, "internal/transport/ssh.go"); !ok || !acc.Selected {
			t.Fatalf("expected Shift+Tab to wrap to ssh.go, ok=%v acc=%+v", ok, acc)
		}

		// Enter confirms ssh.go without submitting the turn.
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		if app.IsComposerAutocompleteOpen() {
			t.Fatal("expected Enter to accept @ completion and close popover")
		}
		if got := app.ComposerDraft(); got != "@internal/transport/ssh.go " {
			t.Fatalf("expected draft %q, got %q", "@internal/transport/ssh.go ", got)
		}
		srv.mu.Lock()
		turnsAfterAt := len(srv.turnCalls)
		srv.mu.Unlock()
		if turnsAfterAt != 0 {
			t.Fatalf("Enter accepting @ completion must not submit turn, got %d calls", turnsAfterAt)
		}

		// 2. '/' slash command completion: Tab / Shift+Tab cycle commands, Enter confirms without sending.
		tt.Type("/")
		waitForACItems(t, tt, app, "command", 4)
		if acc, ok := tt.AccessByRole(ui.RoleListItem, "/plan"); !ok || !acc.Selected {
			t.Fatalf("expected initial slash selection on /plan, ok=%v acc=%+v", ok, acc)
		}

		tt.Key(0, ui.KeyTab) // index 1: /compact
		tt.Frame()
		if !app.IsComposerAutocompleteOpen() {
			t.Fatal("Tab must cycle / slash commands without closing popover")
		}
		if acc, ok := tt.AccessByRole(ui.RoleListItem, "/compact"); !ok || !acc.Selected {
			t.Fatalf("expected Tab to select /compact, ok=%v acc=%+v", ok, acc)
		}

		tt.Key(0, ui.KeyTab) // index 2: /impeccable
		tt.Frame()
		if acc, ok := tt.AccessByRole(ui.RoleListItem, "/impeccable"); !ok || !acc.Selected {
			t.Fatalf("expected second Tab to select /impeccable, ok=%v acc=%+v", ok, acc)
		}

		tt.Key(ui.Shift, ui.KeyTab) // back to index 1: /compact
		tt.Frame()
		if acc, ok := tt.AccessByRole(ui.RoleListItem, "/compact"); !ok || !acc.Selected {
			t.Fatalf("expected Shift+Tab to step back to /compact, ok=%v acc=%+v", ok, acc)
		}

		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		if app.IsComposerAutocompleteOpen() {
			t.Fatal("expected Enter to accept /compact and close popover")
		}
		wantDraft := "@internal/transport/ssh.go /compact "
		if got := app.ComposerDraft(); got != wantDraft {
			t.Fatalf("expected draft %q, got %q", wantDraft, got)
		}

		// 3. Single-item match: Tab keeps popover open and does not prematurely accept.
		tt.Type("@README")
		waitForACItems(t, tt, app, "file", 1)
		tt.Key(0, ui.KeyTab)
		tt.Frame()
		if !app.IsComposerAutocompleteOpen() {
			t.Fatal("Tab on single completion candidate must keep popover open rather than accepting")
		}
		if strings.Contains(app.ComposerDraft(), "\t") {
			t.Fatalf("Tab must not insert literal tab into draft: %q", app.ComposerDraft())
		}

		// 4. Zero-item match: Tab does not insert '\t' or blur Composer; Enter still submits literal draft.
		tt.Type("zzz_no_match")
		tt.Frame()
		if !app.IsComposerAutocompleteOpen() || app.ComposerAutocompleteCount() != 0 {
			t.Fatalf("expected open empty autocomplete, open=%v count=%d",
				app.IsComposerAutocompleteOpen(), app.ComposerAutocompleteCount())
		}
		tt.Key(0, ui.KeyTab)
		tt.Frame()
		if strings.Contains(app.ComposerDraft(), "\t") {
			t.Fatalf("Tab on 0-match autocomplete must not insert literal tab: %q", app.ComposerDraft())
		}
		tt.Key(0, ui.KeyEnter)
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			tt.Frame()
			srv.mu.Lock()
			n := len(srv.turnCalls)
			srv.mu.Unlock()
			if n == 1 {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		srv.mu.Lock()
		gotTurns := len(srv.turnCalls)
		srv.mu.Unlock()
		if gotTurns != 1 {
			t.Fatalf("expected Enter on 0-match autocomplete to submit literal prompt, got %d turns", gotTurns)
		}
	}

	t.Run("vim_mode", func(t *testing.T) { runMode(t, true) })
	t.Run("standard_mode", func(t *testing.T) { runMode(t, false) })

	t.Run("custom_completion_keymap_override", func(t *testing.T) {
		_, app, tt, cleanup := setupACTestApp(t, "en-US")
		defer cleanup()

		// User overrides in context = "completion": rebind <Tab> -> completion.accept, <C-j> -> completion.next.
		customTOML := []byte(`
[[bind]]
mode = "INSERT"
context = "completion"
keys = "<Tab>"
action = "completion.accept"

[[bind]]
mode = "INSERT"
context = "completion"
keys = "<C-j>"
action = "completion.next"
`)
		if diags, err := app.Vim().LoadTOML(customTOML, nil); err != nil || len(diags) != 0 {
			t.Fatalf("LoadTOML failed: err=%v diags=%+v", err, diags)
		}

		tt.Type("i")
		tt.Type("@trans")
		waitForACItems(t, tt, app, "file", 2)

		// Dynamic header hint reflects custom accept key (<Tab>) instead of default Tab/⇧Tab cycling.
		if tt.HasText("Tab/⇧Tab · ↵ · Esc") {
			t.Fatalf("expected dynamic header hint to update after rebinding <Tab> to accept; texts=%v", tt.Texts())
		}
		foundCustomHint := false
		for _, txt := range tt.Texts() {
			if strings.Contains(txt, "/⇧Tab · Tab · Esc") {
				foundCustomHint = true
				break
			}
		}
		if !foundCustomHint {
			t.Fatalf("expected custom hint ending with '/⇧Tab · Tab · Esc'; texts=%v", tt.Texts())
		}

		// Custom <C-j> moves selection from internal/transport/ (index 0) -> tls.go (index 1); custom <Tab> accepts it!
		tt.Key(ui.Ctrl, ui.KeyJ)
		tt.Frame()
		if acc, ok := tt.AccessByRole(ui.RoleListItem, "internal/transport/tls.go"); !ok || !acc.Selected {
			t.Fatalf("expected custom <C-j> to select tls.go, ok=%v acc=%+v", ok, acc)
		}
		tt.Key(0, ui.KeyTab)
		tt.Frame()
		if app.IsComposerAutocompleteOpen() {
			t.Fatal("expected custom <Tab> -> completion.accept to accept and close popover")
		}
		if got := app.ComposerDraft(); got != "@internal/transport/tls.go " {
			t.Fatalf("expected draft %q after custom <Tab> accept, got %q", "@internal/transport/tls.go ", got)
		}
	})
}

func TestComposerAtDirectoryAutocompleteHighlightAndSubmit(t *testing.T) {
	srv := newACMockServer()
	srv.filesByWT["wt-ac-main"] = append(srv.filesByWT["wt-ac-main"], "docs/design specs/plan.md")

	srv, app, tt, cleanup := setupACTestAppWithServer(t, srv, "en-US", 1360, 860, "sess-ac-1")
	defer cleanup()

	tt.Type("i")
	tt.Type("Review @gui")
	waitForACItems(t, tt, app, "file", 2)

	// Exact folder basename match `apps/desktop/internal/gui/` ranks first ahead of files inside it.
	if acc, ok := tt.AccessByRole(ui.RoleListItem, "apps/desktop/internal/gui/"); !ok || !acc.Selected {
		t.Fatalf("expected apps/desktop/internal/gui/ selected first for @gui; ok=%v acc=%+v", ok, acc)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := app.ComposerDraft(); got != "Review @apps/desktop/internal/gui/ " {
		t.Fatalf("expected folder draft %q, got %q", "Review @apps/desktop/internal/gui/ ", got)
	}

	// Trailing-slash directory query `@internal/transport/` keeps directory first followed by direct children.
	tt.Type("and @internal/transport/")
	waitForACItems(t, tt, app, "file", 3)
	if acc, ok := tt.AccessByRole(ui.RoleListItem, "internal/transport/"); !ok || !acc.Selected {
		t.Fatalf("expected exact dir internal/transport/ selected first for @internal/transport/; ok=%v acc=%+v", ok, acc)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()

	// Folder containing spaces inserts quoted `@"docs/design specs/" `.
	tt.Type("and @specs")
	waitForACItems(t, tt, app, "file", 1)
	if acc, ok := tt.AccessByRole(ui.RoleListItem, "docs/design specs/"); !ok || !acc.Selected {
		t.Fatalf("expected spaced folder docs/design specs/ selected first for @specs; ok=%v acc=%+v", ok, acc)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()

	wantDraft := `Review @apps/desktop/internal/gui/ and @internal/transport/ and @"docs/design specs/" `
	if got := app.ComposerDraft(); got != wantDraft {
		t.Fatalf("unexpected draft after folder completions:\ngot:  %q\nwant: %q", got, wantDraft)
	}

	// Submit turn -> receives all 3 directory ContextAttachments cleanly.
	tt.Key(0, ui.KeyEnter)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		srv.mu.Lock()
		n := len(srv.turnCalls)
		srv.mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	srv.mu.Lock()
	defer srv.mu.Unlock()
	if len(srv.turnCalls) != 1 {
		t.Fatalf("expected 1 turn.start call, got %d", len(srv.turnCalls))
	}
	gotAtts := srv.turnCalls[0].Attachments
	// Canonical extraction precedence puts quoted @"..." before unquoted @dir/.
	wantPaths := []string{
		"docs/design specs/",
		"apps/desktop/internal/gui/",
		"internal/transport/",
	}
	if len(gotAtts) != len(wantPaths) {
		t.Fatalf("expected %d directory attachments, got %+v", len(wantPaths), gotAtts)
	}
	for i, wp := range wantPaths {
		if gotAtts[i].Kind != protocol.ContextAttachmentFile || gotAtts[i].Path != wp {
			t.Fatalf("attachment[%d] = %+v, want file path %q", i, gotAtts[i], wp)
		}
	}
}

func TestComposerAtRoleLazyLoadWhenHydrationMissedRoles(t *testing.T) {
	srv := newACMockServer()
	// Start with empty roles during initial HydrateHostWorkspace so HostState.Roles is initially empty.
	srv, app, tt, cleanup := setupACTestAppWithServer(t, srv, "en-US", 1360, 860, "sess-ac-1")
	defer cleanup()

	// Daemon roles become available after initial hydration (e.g. hydration transient failure/timeout).
	srv.mu.Lock()
	initialCalls := srv.rolesCalls
	srv.roles = []protocol.ResolvedModelRole{
		{
			Name:       protocol.BuiltinRoleDefault,
			Builtin:    true,
			Configured: true,
			Available:  true,
			EffectiveTarget: protocol.ModelRoleTarget{
				Harness: protocol.HarnessAntigravity,
				Model:   "gemini-3-pro",
			},
		},
		{
			Name:       "design",
			Builtin:    false,
			Configured: true,
			Available:  true,
			EffectiveTarget: protocol.ModelRoleTarget{
				Harness: protocol.HarnessOMP,
				Model:   "kimi-k3",
			},
			When:      "UI/UX design review",
			Ephemeral: true,
		},
	}
	srv.mu.Unlock()

	tt.Type("i")
	tt.Type("请联合 ＠de\u2006s")
	waitForACItems(t, tt, app, "file", 1)

	deadline := time.Now().Add(2 * time.Second)
	foundDesign := false
	for time.Now().Before(deadline) {
		tt.Frame()
		if _, ok := tt.AccessByRole(ui.RoleListItem, "@design"); ok {
			foundDesign = true
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !foundDesign {
		t.Fatalf("expected lazy roles.list to populate @design candidate on @ trigger; texts=%v", tt.Texts())
	}

	srv.mu.Lock()
	gotCalls := srv.rolesCalls
	srv.mu.Unlock()
	if gotCalls <= initialCalls {
		t.Fatalf("expected ensureHostRolesLoaded to call roles.list (before=%d after=%d)", initialCalls, gotCalls)
	}

	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := app.ComposerDraft(); got != "请联合 @design " {
		t.Fatalf("expected fullwidth ＠ + U+2006 role query to replace with ASCII @design, got %q", got)
	}
}
