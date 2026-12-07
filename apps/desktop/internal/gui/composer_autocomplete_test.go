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
	filesByWT    map[string][]string
	commandsByID map[string][]protocol.SlashCommand
	filesCalls   []protocol.ListWorktreeFilesParams
	cmdCalls     []protocol.ListSessionCommandsParams
	turnCalls    []protocol.StartTurnParams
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
			sendOK(reqID, []protocol.Project{
				{ID: "proj-ac", HostID: "host-ac", Name: "skein", RootPath: "/repo/skein", DefaultBranch: "main"},
			})
		case protocol.MethodWorktreeList:
			sendOK(reqID, []protocol.WorktreeInfo{
				{ID: "wt-ac-main", ProjectID: "proj-ac", Name: "main", Path: "/repo/skein", Branch: "main", BaseBranch: "main", IsMain: true},
			})
		case protocol.MethodWorktreeDiff:
			m.mu.Lock()
			diff := protocol.DiffUpdatedPayload{
				WorktreeID:     "wt-ac-main",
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
			sendOK(reqID, []protocol.Session{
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

func setupACTestAppWithSize(t *testing.T, locale string, width, height int) (*acMockServer, *gui.App, *ui.Tester, func()) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	srv := newACMockServer()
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
		if app.ActiveThreadID() == "sess-ac-1" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if app.ActiveThreadID() != "sess-ac-1" {
		t.Fatalf("expected active thread sess-ac-1, got %q", app.ActiveThreadID())
	}

	cleanup := func() {
		app.Close()
		_ = pool.Close()
	}
	return srv, app, tt, cleanup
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

	// Filter with fuzzy query "trans" -> matches internal/transport/tls.go (Modified first) and internal/transport/ssh.go.
	tt.Type("trans")
	tt.Frame()
	if app.ComposerAutocompleteCount() != 2 {
		t.Fatalf("expected 2 filtered transport files, got %d", app.ComposerAutocompleteCount())
	}

	// Navigate with Down / Ctrl+N / Ctrl+P (Ctrl+P must NOT open command picker).
	tt.Key(0, ui.KeyDown)    // selects ssh.go (index 1)
	tt.Key(ui.Ctrl, ui.KeyP) // back to tls.go (index 0)
	if _, ok := tt.Find("picker-panel"); ok {
		t.Fatal("Ctrl+P while autocomplete is open must navigate autocomplete, not open fuzzy picker")
	}
	tt.Key(ui.Ctrl, ui.KeyN) // selects ssh.go (index 1)

	// Accept with Tab -> inserts @internal/transport/ssh.go with trailing space, closes popup, restores IME.
	tt.Key(0, ui.KeyTab)
	tt.Frame()

	if app.IsComposerAutocompleteOpen() {
		t.Fatal("expected autocomplete popover closed after accepting with Tab")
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
