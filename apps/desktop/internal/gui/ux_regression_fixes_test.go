package gui

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestDetectComposerAutocompleteTokenBoundaries(t *testing.T) {
	t.Parallel()

	type wantTok struct {
		start int
		end   int
		kind  composerACKind
		query string
	}
	cases := []struct {
		name   string
		text   string
		cursor int
		want   wantTok
	}{
		{
			name:   "CJK prefix and CJK query",
			text:   "使用rea对@百福",
			cursor: len("使用rea对@百福"),
			want:   wantTok{start: len("使用rea对"), end: len("使用rea对@百福"), kind: composerACFiles, query: "百福"},
		},
		{
			name:   "ASCII after CJK boundary",
			text:   "使用rea对@ssh",
			cursor: len("使用rea对@ssh"),
			want:   wantTok{start: len("使用rea对"), end: len("使用rea对@ssh"), kind: composerACFiles, query: "ssh"},
		},
		{
			name:   "ASCII paren prefix",
			text:   "(@main",
			cursor: len("(@main"),
			want:   wantTok{start: 1, end: len("(@main"), kind: composerACFiles, query: "main"},
		},
		{
			name:   "fullwidth paren prefix",
			text:   "（@main",
			cursor: len("（@main"),
			want:   wantTok{start: len("（"), end: len("（@main"), kind: composerACFiles, query: "main"},
		},
		{
			name:   "unclosed quoted path with spaces after CJK",
			text:   "请看@\"file with spaces",
			cursor: len("请看@\"file with spaces"),
			want:   wantTok{start: len("请看"), end: len("请看@\"file with spaces"), kind: composerACFiles, query: "file with spaces"},
		},
		{
			name:   "email prefix rejected",
			text:   "a@b.com",
			cursor: len("a@b.com"),
			want:   wantTok{kind: composerACNone},
		},
		{
			name:   "path prefix rejected",
			text:   "dir/@foo",
			cursor: len("dir/@foo"),
			want:   wantTok{kind: composerACNone},
		},
		{
			name:   "double at without boundary rejected",
			text:   "foo@bar@baz",
			cursor: len("foo@bar@baz"),
			want:   wantTok{kind: composerACNone},
		},
		{
			name:   "whitespace closes unquoted mention",
			text:   "@foo bar",
			cursor: len("@foo bar"),
			want:   wantTok{kind: composerACNone},
		},
		{
			name:   "cursor inside token after at",
			text:   "@foo bar",
			cursor: 1,
			want:   wantTok{start: 0, end: 1, kind: composerACFiles, query: ""},
		},
		{
			name:   "closed quoted path does not trigger",
			text:   "@\"foo bar\"",
			cursor: len("@\"foo bar\""),
			want:   wantTok{kind: composerACNone},
		},
		{
			name:   "ascii letter before quoted mention rejected",
			text:   "a@\"foo",
			cursor: len("a@\"foo"),
			want:   wantTok{kind: composerACNone},
		},
		{
			name:   "current line only",
			text:   "@prev\n使用对@新",
			cursor: len("@prev\n使用对@新"),
			want:   wantTok{start: len("@prev\n使用对"), end: len("@prev\n使用对@新"), kind: composerACFiles, query: "新"},
		},
		{
			name:   "slash command",
			text:   "please /review",
			cursor: len("please /review"),
			want:   wantTok{start: len("please "), end: len("please /review"), kind: composerACCommands, query: "review"},
		},
		{
			name:   "iOS/macOS Pinyin U+2006 syllable separators stripped from query",
			text:   "请联合 @de\u2006si\u2006gn",
			cursor: len("请联合 @de\u2006si\u2006gn"),
			want:   wantTok{start: len("请联合 "), end: len("请联合 @de\u2006si\u2006gn"), kind: composerACFiles, query: "design"},
		},
		{
			name:   "fullwidth commercial at triggers role mention after CJK",
			text:   "请联合＠de\u2006s",
			cursor: len("请联合＠de\u2006s"),
			want:   wantTok{start: len("请联合"), end: len("请联合＠de\u2006s"), kind: composerACFiles, query: "des"},
		},
		{
			name:   "fullwidth commercial at after ASCII letter rejected",
			text:   "a＠b.com",
			cursor: len("a＠b.com"),
			want:   wantTok{kind: composerACNone},
		},
		{
			name:   "fullwidth quoted path with spaces",
			text:   "请看＠\"file with spaces",
			cursor: len("请看＠\"file with spaces"),
			want:   wantTok{start: len("请看"), end: len("请看＠\"file with spaces"), kind: composerACFiles, query: "file with spaces"},
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			start, end, kind, query := detectComposerAutocompleteToken(tc.text, tc.cursor)
			if start != tc.want.start || end != tc.want.end || kind != tc.want.kind || query != tc.want.query {
				t.Fatalf("detectComposerAutocompleteToken(%q, %d) = (%d, %d, %v, %q), want (%d, %d, %v, %q)",
					tc.text, tc.cursor, start, end, kind, query, tc.want.start, tc.want.end, tc.want.kind, tc.want.query)
			}
		})
	}
}

func TestSidebarEmptyProjectHeaderAndEmptyRowEnterDraftMode(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()
	tt := ui.NewTester(app.View, 1380, 860)

	oldThread := &threadItem{
		ID: "sess-old", ProjectID: "proj-old", ProjectName: "Old Project",
		HostID: "host-local", Title: "Existing task", Status: protocol.SessionIdle,
	}
	app.projects = []*projectGroup{
		{ID: "proj-old", HostID: "host-local", Name: "Old Project", HostCapsule: "local", Threads: []*threadItem{oldThread}},
		{ID: "proj-empty", HostID: "host-local", Name: "Beta Empty", HostCapsule: "local"},
	}
	app.sidebarView = string(client.SidebarGroupProjects)
	app.selectedProjIdx = 0
	app.selectedProjectID = "proj-old"
	app.activeThreadID = oldThread.ID
	app.draftProjectMode = false
	app.rebuildFlatThreads()
	app.notifyWorkspace()
	app.notifySidebar()
	tt.Frame()

	hdrAcc, ok := tt.AccessByRole(ui.RoleButton, "Beta Empty")
	if !ok {
		t.Fatalf("empty project header not found in accessibility tree; texts=%v", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: hdrAcc.Bounds.X + hdrAcc.Bounds.W/2, Y: hdrAcc.Bounds.Y + hdrAcc.Bounds.H/2})
	tt.Frame()

	if !app.draftProjectMode || app.selectedProjectID != "proj-empty" || app.activeThread() != nil {
		t.Fatalf("expected draft mode for proj-empty, got draft=%v selected=%q active=%v",
			app.draftProjectMode, app.selectedProjectID, app.activeThread())
	}
	if app.collapsedProjects["proj-empty"] {
		t.Fatal("expected empty project expanded after header click")
	}

	// Already in draft mode for this project: header toggles collapse without leaving draft mode.
	hdrAcc, _ = tt.AccessByRole(ui.RoleButton, "Beta Empty")
	tt.ClickAt(ui.Point{X: hdrAcc.Bounds.X + hdrAcc.Bounds.W/2, Y: hdrAcc.Bounds.Y + hdrAcc.Bounds.H/2})
	tt.Frame()
	if !app.collapsedProjects["proj-empty"] || !app.draftProjectMode {
		t.Fatalf("expected second header click in draft mode to collapse while staying in draft mode, collapsed=%v draft=%v",
			app.collapsedProjects["proj-empty"], app.draftProjectMode)
	}

	// Switch back to an existing thread, then use the clickable "No threads yet" row.
	app.selectActiveThread(oldThread)
	app.collapsedProjects["proj-empty"] = false
	app.notifySidebar()
	tt.Frame()
	if app.draftProjectMode {
		t.Fatal("expected draftProjectMode cleared after selecting existing thread")
	}
	emptyLabel := app.msgs().SidebarProjectEmptyThreads()
	emptyAcc, ok := tt.AccessByRole(ui.RoleButton, emptyLabel)
	if !ok {
		t.Fatalf("expected clickable RoleButton %q for empty project row; access=%+v", emptyLabel, tt.AccessAll())
	}
	tt.ClickAt(ui.Point{X: emptyAcc.Bounds.X + emptyAcc.Bounds.W/2, Y: emptyAcc.Bounds.Y + emptyAcc.Bounds.H/2})
	tt.Frame()
	if !app.draftProjectMode || app.selectedProjectID != "proj-empty" || app.activeThread() != nil {
		t.Fatalf("expected clicking %q to enter proj-empty draft mode, got draft=%v selected=%q",
			emptyLabel, app.draftProjectMode, app.selectedProjectID)
	}
}

func TestComposerCJKAndUnclosedQuotedAutocompleteAcceptance(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "zh-CN"})
	defer app.Close()
	tt := ui.NewTester(app.View, 1360, 860)
	tt.Frame()

	app.diffFiles = append(app.diffFiles,
		protocol.DiffFileStat{Path: "docs/新百福钉.apk", Status: "M"},
		protocol.DiffFileStat{Path: "docs/Q3 Budget.xlsx", Status: "M"},
	)

	app.enterComposerInsert("i")
	if app.vim.Context() != vim.CtxComposer || app.vim.Mode() != vim.ModeInsert {
		t.Fatalf("expected composer insert mode, got ctx=%v mode=%v", app.vim.Context(), app.vim.Mode())
	}
	app.composerCtrl.insertLiteral("使用rea对@百福")
	app.composerDraft = app.composerCtrl.buf.Text()
	app.syncComposerAutocompleteState()
	tt.Frame()

	if !app.isComposerAutocompleteOpen() {
		t.Fatalf("expected @ autocomplete open after CJK prefix, query=%q kind=%v", app.composerACQuery, app.composerACKind)
	}
	idx := -1
	for i, item := range app.composerACItems {
		if item.FilePath == "docs/新百福钉.apk" {
			idx = i
			break
		}
	}
	if idx < 0 {
		t.Fatalf("expected docs/新百福钉.apk candidate for query %q, items=%+v", app.composerACQuery, app.composerACItems)
	}
	if !app.acceptComposerAutocomplete(idx) {
		t.Fatal("expected acceptComposerAutocomplete to succeed")
	}
	if got, want := app.ComposerDraft(), "使用rea对@docs/新百福钉.apk "; got != want {
		t.Fatalf("CJK completion replaced wrong range: got %q, want %q", got, want)
	}
	if app.vim.IsASCIIGuardActive() || !app.vim.InputMethodEnabled() {
		t.Fatalf("expected IME restored after accepting completion, guard=%v ime=%v",
			app.vim.IsASCIIGuardActive(), app.vim.InputMethodEnabled())
	}

	// Unclosed quoted path containing a space stays open across the space and replaces from @"...
	app.composerDraft = ""
	app.composerCtrl.lastSyncedDraft = "__force_external_sync__"
	app.composerCtrl.syncExternalDraft()
	app.composerCtrl.insertLiteral("请看@\"Q3")
	app.composerDraft = app.composerCtrl.buf.Text()
	app.composerACDismissed = false
	app.syncComposerAutocompleteState()
	tt.Frame()
	if !app.isComposerAutocompleteOpen() || app.composerACQuery != "Q3" {
		t.Fatalf("expected quoted autocomplete open with query Q3, got open=%v query=%q", app.isComposerAutocompleteOpen(), app.composerACQuery)
	}
	app.composerCtrl.insertLiteral(" Budget")
	app.composerDraft = app.composerCtrl.buf.Text()
	app.syncComposerAutocompleteState()
	if !app.isComposerAutocompleteOpen() || app.composerACQuery != "Q3 Budget" {
		t.Fatalf("expected unclosed quoted trigger to survive space, got open=%v query=%q", app.isComposerAutocompleteOpen(), app.composerACQuery)
	}
	idx = -1
	for i, item := range app.composerACItems {
		if item.FilePath == "docs/Q3 Budget.xlsx" {
			idx = i
			break
		}
	}
	if idx < 0 {
		t.Fatalf("expected docs/Q3 Budget.xlsx candidate, query=%q", app.composerACQuery)
	}
	if !app.acceptComposerAutocomplete(idx) {
		t.Fatal("expected quoted autocomplete acceptance to succeed")
	}
	if got, want := app.ComposerDraft(), "请看@\"docs/Q3 Budget.xlsx\" "; got != want {
		t.Fatalf("quoted completion = %q, want %q", got, want)
	}
}

// uxOpenMockServer is a minimal JSON-RPC transport mock for project.open tests.
type uxOpenMockServer struct {
	mu           sync.Mutex
	hostID       string
	seq          int
	projects     []protocol.Project
	openGate     chan struct{}
	openStarted  chan struct{}
	openErr      *protocol.RPCError
	lastOpenPath string
	lastOpenName string
}

func newUxOpenMockServer(hostID string) *uxOpenMockServer {
	return &uxOpenMockServer{
		hostID:      hostID,
		openStarted: make(chan struct{}, 8),
	}
}

func (s *uxOpenMockServer) Mode() protocol.TransportMode { return protocol.TransportLocal }

func (s *uxOpenMockServer) Dial(context.Context, transport.EndpointConfig) (transport.Stream, error) {
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	cli := &uxTestStream{r: s2cR, w: c2sW}
	srv := &uxTestStream{r: c2sR, w: s2cW}
	go s.serve(srv)
	return cli, nil
}

type uxTestStream struct {
	r   *io.PipeReader
	w   *io.PipeWriter
	mu  sync.Mutex
	dec *json.Decoder
}

func (p *uxTestStream) Mode() protocol.TransportMode { return protocol.TransportLocal }

func (p *uxTestStream) ReadFrame(context.Context) ([]byte, error) {
	if p.dec == nil {
		p.dec = json.NewDecoder(p.r)
	}
	var raw json.RawMessage
	if err := p.dec.Decode(&raw); err != nil {
		return nil, err
	}
	return raw, nil
}

func (p *uxTestStream) WriteFrame(_ context.Context, frame []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	_, err := p.w.Write(append(append([]byte(nil), frame...), '\n'))
	return err
}

func (p *uxTestStream) Close() error {
	_ = p.r.Close()
	return p.w.Close()
}

func (s *uxOpenMockServer) serve(st *uxTestStream) {
	defer st.Close()
	sendOK := func(id json.RawMessage, res any) {
		resp, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "result": res})
		_ = st.WriteFrame(context.Background(), resp)
	}
	sendErr := func(id json.RawMessage, rpcErr *protocol.RPCError) {
		resp, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "error": rpcErr})
		_ = st.WriteFrame(context.Background(), resp)
	}

	for {
		raw, err := st.ReadFrame(context.Background())
		if err != nil {
			return
		}
		var envelope struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(raw, &envelope); err != nil {
			continue
		}
		switch envelope.Method {
		case protocol.MethodAuthHandshake:
			sendOK(envelope.ID, protocol.AuthHandshakeResponse{
				HostID:        s.hostID,
				HostName:      s.hostID,
				SchemaVersion: protocol.SchemaVersion,
				DaemonVersion: "0.1.0",
				ZeroTelemetry: true,
			})
		case protocol.MethodEventsReplay:
			sendOK(envelope.ID, protocol.ReplayEventsResult{CurrentSeq: 1})
		case protocol.MethodEventsSubscribe:
			sendOK(envelope.ID, map[string]any{"subscribed": true})
		case protocol.MethodProjectList:
			s.mu.Lock()
			out := append([]protocol.Project(nil), s.projects...)
			s.mu.Unlock()
			sendOK(envelope.ID, out)
		case protocol.MethodWorktreeList:
			sendOK(envelope.ID, []protocol.WorktreeInfo{})
		case protocol.MethodSessionList:
			sendOK(envelope.ID, []protocol.Session{})
		case protocol.MethodApprovalList:
			sendOK(envelope.ID, []protocol.ApprovalRequest{})
		case protocol.MethodProjectOpen:
			var p struct {
				RootPath string `json:"root_path"`
				Path     string `json:"path"`
				Name     string `json:"name"`
			}
			_ = json.Unmarshal(envelope.Params, &p)
			root := strings.TrimSpace(p.RootPath)
			if root == "" {
				root = strings.TrimSpace(p.Path)
			}
			s.mu.Lock()
			s.lastOpenPath = root
			s.lastOpenName = p.Name
			openErr := s.openErr
			s.seq++
			proj := protocol.Project{
				ID:            fmt.Sprintf("proj-ux-opened-%d", s.seq),
				HostID:        s.hostID,
				Name:          p.Name,
				RootPath:      root,
				WorkspaceKind: protocol.WorkspaceKindGit,
			}
			gate := s.openGate
			s.mu.Unlock()

			if gate != nil {
				s.openStarted <- struct{}{}
				idCopy := append(json.RawMessage(nil), envelope.ID...)
				go func(g <-chan struct{}, id json.RawMessage, opened protocol.Project, rErr *protocol.RPCError) {
					<-g
					if rErr != nil {
						sendErr(id, rErr)
						return
					}
					s.mu.Lock()
					s.projects = append(s.projects, opened)
					s.mu.Unlock()
					sendOK(id, opened)
				}(gate, idCopy, proj, openErr)
				continue
			}

			if openErr != nil {
				sendErr(envelope.ID, openErr)
				continue
			}
			s.mu.Lock()
			s.projects = append(s.projects, proj)
			s.mu.Unlock()
			sendOK(envelope.ID, proj)
		default:
			sendOK(envelope.ID, map[string]any{"ok": true})
		}
	}
}

func setupUxPoolApp(t *testing.T, hostID string, srv *uxOpenMockServer) (*client.Pool, *App, *ui.Tester) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pool := client.NewPool(client.PoolOptions{LocalDialer: srv, DisableAutoReconnect: true})
	t.Cleanup(func() { _ = pool.Close() })
	if err := pool.AddHost(protocol.HostInfo{
		ID: hostID, Name: hostID, Mode: protocol.TransportLocal,
		Address: "mock://" + hostID, ZeroTelemetry: true,
	}, "tok"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, hostID); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	app := New(Options{Headless: true, InitialLocale: "en-US", Pool: pool, HomeDir: t.TempDir()})
	t.Cleanup(app.Close)
	tt := ui.NewTester(app.View, 1380, 860)
	app.SyncFromPool()
	tt.Frame()
	return pool, app, tt
}

func TestOpenProjectCancelInFlightViaButtonAndEscapeAndIgnoresLateReply(t *testing.T) {
	srv := newUxOpenMockServer("host-cancel")
	_, app, tt := setupUxPoolApp(t, "host-cancel", srv)
	repoDir := t.TempDir()

	openWithGate := func(gate chan struct{}) {
		srv.mu.Lock()
		srv.openGate = gate
		srv.mu.Unlock()
		app.openProjectModal(false)
		app.openProjTargetHostID = "host-cancel"
		tt.Frame()
		app.submitOpenProject(repoDir)
		if !app.openProjInFlight || !app.IsProjectModalOpen() {
			t.Fatalf("expected open in flight with modal open, inFlight=%v modalOpen=%v err=%q",
				app.openProjInFlight, app.IsProjectModalOpen(), app.openProjModalErr)
		}
		select {
		case <-srv.openStarted:
		case <-time.After(3 * time.Second):
			t.Fatal("timed out waiting for project.open RPC to reach server")
		}
	}

	// 1. Cancel button remains enabled and dismisses the modal.
	gate1 := make(chan struct{})
	openWithGate(gate1)
	tt.Frame()
	cancelAcc, ok := tt.AccessByRole(ui.RoleButton, app.msgs().CommonCancel())
	if !ok {
		t.Fatal("expected Cancel button accessible while openProjInFlight")
	}
	tt.ClickAt(ui.Point{X: cancelAcc.Bounds.X + cancelAcc.Bounds.W/2, Y: cancelAcc.Bounds.Y + cancelAcc.Bounds.H/2})
	tt.Frame()
	if app.IsProjectModalOpen() || app.openProjInFlight {
		t.Fatalf("expected modal closed and openProjInFlight false after Cancel click, modal=%v inFlight=%v",
			app.IsProjectModalOpen(), app.openProjInFlight)
	}
	seqAfterCancel := app.openProjReqSeq
	selectedBefore := app.SelectedProjectID()
	close(gate1)
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		tt.Frame()
		time.Sleep(10 * time.Millisecond)
	}
	if app.openProjReqSeq != seqAfterCancel || app.IsProjectModalOpen() || app.SelectedProjectID() != selectedBefore {
		t.Fatalf("late reply from canceled request must be ignored: seq=%d/%d modal=%v selected=%q/%q",
			app.openProjReqSeq, seqAfterCancel, app.IsProjectModalOpen(), app.SelectedProjectID(), selectedBefore)
	}

	// 2. Close (X) button also works while openProjInFlight.
	gate2 := make(chan struct{})
	openWithGate(gate2)
	tt.Frame()
	var closeAcc ui.AccessInfo
	foundClose := false
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleButton && a.Name == app.msgs().CommonClose() && a.Bounds.X > 380 && a.Bounds.X+a.Bounds.W < 1000 {
			closeAcc = a
			foundClose = true
			break
		}
	}
	if !foundClose {
		t.Fatal("expected modal Close button accessible while openProjInFlight")
	}
	tt.ClickAt(ui.Point{X: closeAcc.Bounds.X + closeAcc.Bounds.W/2, Y: closeAcc.Bounds.Y + closeAcc.Bounds.H/2})
	tt.Frame()
	if app.IsProjectModalOpen() || app.openProjInFlight {
		t.Fatalf("expected Close X to cancel in-flight OpenProject, modal=%v inFlight=%v",
			app.IsProjectModalOpen(), app.openProjInFlight)
	}
	close(gate2)

	// 3. <Esc> also cancels and closes while openProjInFlight.
	gate3 := make(chan struct{})
	openWithGate(gate3)
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if app.IsProjectModalOpen() || app.openProjInFlight {
		t.Fatalf("expected Escape to cancel in-flight OpenProject, modal=%v inFlight=%v",
			app.IsProjectModalOpen(), app.openProjInFlight)
	}
	close(gate3)
	time.Sleep(50 * time.Millisecond)
}

func TestOpenProjectAutoAlignsSidebarHostFilter(t *testing.T) {
	// Offline mode: opening on host-local while filtered to host-devbox switches filter.
	offline := New(Options{Headless: true, InitialLocale: "en-US"})
	defer offline.Close()
	offline.hosts = []client.HostState{
		{Host: protocol.HostInfo{ID: "host-devbox", Name: "devbox", Mode: protocol.TransportSSH, Connected: true}, Phase: client.PhaseLive},
		{Host: protocol.HostInfo{ID: "host-local", Name: "local", Mode: protocol.TransportLocal, Connected: true}, Phase: client.PhaseLive},
	}
	offline.projects = []*projectGroup{
		{ID: "proj-dev", HostID: "host-devbox", Name: "dev-proj", HostCapsule: "devbox·SSH"},
	}
	offline.selectedProjectID = "proj-dev"
	offline.SetSidebarHostFilter("host-devbox")
	if offline.SidebarHostFilter() != "host-devbox" {
		t.Fatalf("expected initial host filter host-devbox, got %q", offline.SidebarHostFilter())
	}
	offline.openProjectModal(false)
	offline.openProjTargetHostID = "host-local"
	offline.submitOpenProject(t.TempDir())
	if offline.SidebarHostFilter() != "host-local" || !offline.matchesSidebarHostFilter(offline.activeProject().HostID) {
		t.Fatalf("offline cross-host open did not align host filter: filter=%q projHost=%q",
			offline.SidebarHostFilter(), offline.activeProject().HostID)
	}

	// Async drain core aligns host filter from pendingOpenProjHostID.
	offline.poolMu.Lock()
	offline.pendingOpenProjDone = true
	offline.pendingOpenProjSucceeded = true
	offline.pendingOpenProjClearDraft = true
	offline.pendingOpenProjID = "proj-dev"
	offline.pendingOpenProjHostID = "host-devbox"
	offline.poolMu.Unlock()
	offline.SetSidebarHostFilter("host-local")
	_ = offline.drainPendingAsyncStateCore()
	if offline.SidebarHostFilter() != "host-devbox" || offline.SelectedProjectID() != "proj-dev" {
		t.Fatalf("drainPendingAsyncStateCore did not align filter to opened host: filter=%q selected=%q",
			offline.SidebarHostFilter(), offline.SelectedProjectID())
	}
}

func TestPoolOpenProjectCrossHostAutoAlignsSidebarHostFilterEndToEnd(t *testing.T) {
	srvLocal := newUxOpenMockServer("host-local")
	srvDev := newUxOpenMockServer("host-devbox")
	srvLocal.projects = []protocol.Project{{ID: "proj-existing-local", HostID: "host-local", Name: "local-old", RootPath: "/repo/local-old"}}
	srvDev.projects = []protocol.Project{{ID: "proj-on-devbox", HostID: "host-devbox", Name: "remote-only", RootPath: "/repo/dev-remote"}}

	dialer := &uxMultiHostDialer{byHost: map[string]*uxOpenMockServer{
		"host-local":  srvLocal,
		"host-devbox": srvDev,
	}}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pool := client.NewPool(client.PoolOptions{LocalDialer: dialer, DisableAutoReconnect: true})
	t.Cleanup(func() { _ = pool.Close() })
	for _, hid := range []string{"host-local", "host-devbox"} {
		if err := pool.AddHost(protocol.HostInfo{
			ID: hid, Name: hid, Mode: protocol.TransportLocal, Address: "mock://" + hid, ZeroTelemetry: true,
		}, "tok"); err != nil {
			t.Fatalf("AddHost %s: %v", hid, err)
		}
		if err := pool.ConnectHost(ctx, hid); err != nil {
			t.Fatalf("ConnectHost %s: %v", hid, err)
		}
		if _, err := pool.ListProjects(ctx, hid); err != nil {
			t.Fatalf("ListProjects %s: %v", hid, err)
		}
	}

	app := New(Options{Headless: true, InitialLocale: "en-US", Pool: pool, HomeDir: t.TempDir()})
	t.Cleanup(app.Close)
	tt := ui.NewTester(app.View, 1380, 860)
	app.SyncFromPool()
	tt.Frame()

	app.SetSidebarHostFilter("host-devbox")
	if app.SidebarHostFilter() != "host-devbox" {
		t.Fatalf("expected host-devbox filter before open, got %q", app.SidebarHostFilter())
	}

	app.openProjectModal(false)
	app.openProjTargetHostID = "host-local"
	app.submitOpenProject(t.TempDir())

	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		app.SyncFromPool()
		openedID := mustFirstOpenedID(app, "host-local")
		if pg := app.projectByID(openedID); !app.IsProjectModalOpen() && openedID != "" && pg != nil &&
			app.SidebarHostFilter() == "host-local" && app.matchesSidebarHostFilter(pg.HostID) {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for host filter alignment to host-local (filter=%q selected=%q projects=%d modal=%v err=%q)",
		app.SidebarHostFilter(), app.SelectedProjectID(), app.ProjectCount(), app.IsProjectModalOpen(), app.openProjModalErr)
}

type uxMultiHostDialer struct {
	byHost map[string]*uxOpenMockServer
}

func (d *uxMultiHostDialer) Mode() protocol.TransportMode { return protocol.TransportLocal }

func (d *uxMultiHostDialer) Dial(ctx context.Context, ep transport.EndpointConfig) (transport.Stream, error) {
	if s := d.byHost[ep.HostID]; s != nil {
		return s.Dial(ctx, ep)
	}
	return nil, fmt.Errorf("no mock server for host %q", ep.HostID)
}

func mustFirstOpenedID(app *App, hostID string) string {
	for _, pg := range app.projects {
		if pg != nil && pg.HostID == hostID && strings.HasPrefix(pg.ID, "proj-ux-opened-") {
			return pg.ID
		}
	}
	return ""
}

func TestOpenProjectModalShowsSpinnerAndSupportsGitCloneURL(t *testing.T) {
	srv := newUxOpenMockServer("host-git-open")
	_, app, tt := setupUxPoolApp(t, "host-git-open", srv)

	// 1. Opening a local folder renders an inline spinner (RoleStatus) and "Opening…" inside submit button.
	gateFolder := make(chan struct{})
	srv.mu.Lock()
	srv.openGate = gateFolder
	srv.mu.Unlock()

	localDir := t.TempDir()
	app.openProjectModal(false)
	app.openProjTargetHostID = "host-git-open"
	ensureString(&app.openProjDraft).Set(localDir)
	tt.Frame()
	app.submitOpenProject(localDir)
	select {
	case <-srv.openStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for folder project.open RPC")
	}
	tt.Frame()

	if !app.openProjInFlight || app.openProjCloning {
		t.Fatalf("expected folder open inFlight=true cloning=false, got inFlight=%v cloning=%v",
			app.openProjInFlight, app.openProjCloning)
	}
	openingText := app.msgs().ProjectOpeningBtn()
	btnAcc, ok := tt.AccessByRole(ui.RoleButton, openingText)
	if !ok || !btnAcc.Disabled {
		t.Fatalf("expected disabled submit button labeled %q during open; ok=%v acc=%+v", openingText, ok, btnAcc)
	}
	if !hasSubmitSpinnerPixels(tt, btnAcc.Bounds) {
		t.Fatalf("expected drawn spinner pixels inside btn-project-modal-submit during folder open; bounds=%+v", btnAcc.Bounds)
	}
	close(gateFolder)
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		app.SyncFromPool()
		if !app.IsProjectModalOpen() && !app.openProjInFlight {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if app.IsProjectModalOpen() || app.openProjInFlight {
		t.Fatalf("expected folder open to complete and close modal; modal=%v inFlight=%v err=%q",
			app.IsProjectModalOpen(), app.openProjInFlight, app.openProjModalErr)
	}

	// 2. Opening a Git HTTPS URL on a local host bypasses os.Stat, shows "Cloning…" spinner, and opens cleanly.
	gateGit := make(chan struct{})
	srv.mu.Lock()
	srv.openGate = gateGit
	srv.openErr = nil
	srv.mu.Unlock()

	gitURL := "https://github.com/xinghe98/skein.git"
	app.openProjectModal(false)
	app.openProjTargetHostID = "host-git-open"
	ensureString(&app.openProjDraft).Set(gitURL)
	tt.Frame()
	app.submitOpenProject(gitURL)
	select {
	case <-srv.openStarted:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for Git URL project.open RPC (modalErr=%q)", app.openProjModalErr)
	}
	tt.Frame()

	if !app.openProjInFlight || !app.openProjCloning {
		t.Fatalf("expected Git URL open inFlight=true cloning=true, got inFlight=%v cloning=%v",
			app.openProjInFlight, app.openProjCloning)
	}
	cloningText := app.msgs().ProjectCloningBtn()
	cloneBtnAcc, ok := tt.AccessByRole(ui.RoleButton, cloningText)
	if !ok || !cloneBtnAcc.Disabled {
		t.Fatalf("expected disabled submit button labeled %q while cloning Git URL; ok=%v acc=%+v", cloningText, ok, cloneBtnAcc)
	}
	if !hasSubmitSpinnerPixels(tt, cloneBtnAcc.Bounds) {
		t.Fatalf("expected drawn spinner pixels inside btn-project-modal-submit while cloning Git URL; bounds=%+v", cloneBtnAcc.Bounds)
	}
	close(gateGit)
	deadline = time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		app.SyncFromPool()
		if !app.IsProjectModalOpen() && !app.openProjInFlight {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if app.IsProjectModalOpen() || app.openProjInFlight {
		t.Fatalf("expected Git URL open to succeed; modal=%v inFlight=%v err=%q",
			app.IsProjectModalOpen(), app.openProjInFlight, app.openProjModalErr)
	}
	srv.mu.Lock()
	gotPath, gotName := srv.lastOpenPath, srv.lastOpenName
	srv.mu.Unlock()
	if gotPath != gitURL || gotName != "skein" {
		t.Fatalf("server received path=%q name=%q, want path=%q name=%q", gotPath, gotName, gitURL, "skein")
	}

	// 3. Clone failure surfaces localized ERR_GIT_CLONE_FAILED inside the open modal (keeping modal open).
	srv.mu.Lock()
	srv.openGate = nil
	srv.openErr = protocol.NewRPCError(
		protocol.CodeInternalError,
		protocol.ErrGitCloneFailed,
		"git clone failed: repository not found",
		map[string]any{"url": "git@github.com:org/missing.git", "reason": "repository not found"},
	)
	srv.mu.Unlock()

	app.openProjectModal(false)
	app.openProjTargetHostID = "host-git-open"
	ensureString(&app.openProjDraft).Set("git@github.com:org/missing.git")
	tt.Frame()
	app.submitOpenProject("git@github.com:org/missing.git")

	deadline = time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		app.SyncFromPool()
		if !app.openProjInFlight && app.openProjModalErr != "" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !app.IsProjectModalOpen() {
		t.Fatal("expected modal to remain open after git clone failure")
	}
	if !strings.Contains(app.openProjModalErr, "git@github.com:org/missing.git") ||
		!strings.Contains(app.openProjModalErr, "repository not found") {
		t.Fatalf("expected localized git clone failure details, got %q", app.openProjModalErr)
	}
}

func hasSubmitSpinnerPixels(tt *ui.Tester, container ui.Rect) bool {
	img := tt.Image()
	if img == nil || container.W <= 0 || container.H <= 0 {
		return false
	}
	bounds := img.Bounds()
	// Primary submit button has horizontal padding=16 and a 14x14 spinner box on the left.
	x0 := max(bounds.Min.X, int(container.X)+14)
	x1 := min(bounds.Max.X, int(container.X)+32)
	y0 := max(bounds.Min.Y, int(container.Y+container.H/2)-8)
	y1 := min(bounds.Max.Y, int(container.Y+container.H/2)+8)
	if x1 <= x0 || y1 <= y0 {
		return false
	}
	bg := img.RGBAAt(max(bounds.Min.X, int(container.X)+4), max(bounds.Min.Y, int(container.Y)+4))
	diff := 0
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			px := img.RGBAAt(x, y)
			dr := int(px.R) - int(bg.R)
			dg := int(px.G) - int(bg.G)
			db := int(px.B) - int(bg.B)
			if dr*dr+dg*dg+db*db > 120 {
				diff++
			}
		}
	}
	return diff >= 8
}
