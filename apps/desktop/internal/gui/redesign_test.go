package gui_test

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/apps/desktop/internal/gui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/config"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

func assertNoTelemetryMarketing(t *testing.T, label string, texts []string) {
	t.Helper()
	forbidden := regexp.MustCompile(`(?i)(0tel|0\s+telemetry|zero[\s-]telemetry|no\s+telemetry|零遥测|无遥测)`)
	for _, txt := range texts {
		if forbidden.MatchString(txt) {
			t.Errorf("[%s] forbidden telemetry marketing copy rendered: %q", label, txt)
		}
	}
}

// multiHostOpenProjectServer verifies OpenProject is routed to the modal's selected host.
type multiHostOpenProjectServer struct {
	mu          sync.Mutex
	hostID      string
	mode        protocol.TransportMode
	openedPaths []string
}

func (s *multiHostOpenProjectServer) Mode() protocol.TransportMode { return s.mode }

func (s *multiHostOpenProjectServer) Dial(_ context.Context, _ transport.EndpointConfig) (transport.Stream, error) {
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	cli := &pipeJSONStream{r: s2cR, w: c2sW}
	srv := &pipeJSONStream{r: c2sR, w: s2cW}
	go s.serve(srv)
	return cli, nil
}

func (s *multiHostOpenProjectServer) serve(st *pipeJSONStream) {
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
		switch req.Method {
		case protocol.MethodAuthHandshake:
			sendOK(protocol.AuthHandshakeResponse{
				SchemaVersion: protocol.SchemaVersion,
				DaemonVersion: "0.1.0-test",
				HostID:        s.hostID,
				HostName:      s.hostID,
				CurrentSeq:    1,
				ZeroTelemetry: true,
			})
		case protocol.MethodEventsReplay:
			sendOK(protocol.ReplayEventsResult{Events: nil, CurrentSeq: 1, HasMore: false})
		case protocol.MethodEventsSubscribe:
			sendOK(map[string]any{"subscribed": true})
		case protocol.MethodProjectList:
			sendOK([]protocol.Project{})
		case protocol.MethodProjectOpen:
			var p struct {
				RootPath string `json:"root_path"`
				Name     string `json:"name"`
			}
			_ = json.Unmarshal(req.Params, &p)
			s.mu.Lock()
			s.openedPaths = append(s.openedPaths, p.RootPath)
			s.mu.Unlock()
			sendOK(protocol.Project{
				ID:            "proj-opened-" + s.hostID,
				HostID:        s.hostID,
				Name:          p.Name,
				RootPath:      p.RootPath,
				DefaultBranch: "main",
			})
		case protocol.MethodSessionList:
			sendOK([]protocol.Session{})
		case protocol.MethodApprovalList:
			sendOK([]protocol.ApprovalRequest{})
		case protocol.MethodWorktreeList:
			sendOK([]any{})
		default:
			sendOK(map[string]any{"ok": true})
		}
	}
}

func TestOpenProjectModalDirectoryPickerCancelInvalidAndRemoteHostGuard(t *testing.T) {
	// Create a valid fake local git repo and a non-git temp dir.
	validRepo := t.TempDir()
	if err := os.Mkdir(filepath.Join(validRepo, ".git"), 0o755); err != nil {
		t.Fatalf("mkdir .git: %v", err)
	}
	nonGitDir := t.TempDir()

	var mu sync.Mutex
	nextPickPath := ""
	var nextPickErr error
	setNextPick := func(p string, err error) {
		mu.Lock()
		nextPickPath = p
		nextPickErr = err
		mu.Unlock()
	}

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		DirectoryPicker: func(ctx context.Context, opts gui.DirectoryDialogOptions) (string, error) {
			mu.Lock()
			p, err := nextPickPath, nextPickErr
			mu.Unlock()
			return p, err
		},
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)
	initialProjCount := app.ProjectCount()

	// Open modal via <Cmd-o>.
	tt.Key(ui.Cmd, ui.KeyO)
	if !app.IsProjectModalOpen() || !tt.HasText("Open from Local Computer") {
		t.Fatalf("expected Open Project modal open; texts=%v", tt.Texts())
	}

	// 1. Cancel directory picker ("", nil) -> modal stays open, draft preserved, NO error banner.
	if err := tt.Click("Enter folder or Git repository path or URL"); err != nil {
		// Focus manual path input by label
		if err2 := tt.Click("Or enter folder or repository path / Git URL"); err2 != nil {
			t.Fatalf("focus manual path input: %v / %v", err, err2)
		}
	}
	tt.Type("/draft/path")
	setNextPick("", nil)
	if err := tt.Click("Browse Local Folder…"); err != nil {
		t.Fatalf("click Browse Local Folder: %v", err)
	}
	waitForCondition(t, tt, 2*time.Second, func() bool {
		return tt.HasText("Browse Local Folder…")
	}, "directory picker cancel settles")
	if !app.IsProjectModalOpen() {
		t.Fatal("canceling OS folder chooser must keep Open Project modal open")
	}
	if tt.HasText("not a valid Git repository") || tt.HasText("does not exist") || tt.HasText("unavailable") {
		t.Fatalf("canceling OS folder chooser must not show error; texts=%v", tt.Texts())
	}

	// 2. Nonexistent path picked -> modal stays open and shows inline RoleAlert error.
	missingDir := filepath.Join(nonGitDir, "does-not-exist-folder")
	setNextPick(missingDir, nil)
	if err := tt.Click("Browse Local Folder…"); err != nil {
		t.Fatalf("click Browse Local Folder (nonexistent): %v", err)
	}
	waitForCondition(t, tt, 2*time.Second, func() bool {
		return tt.HasText("does not exist")
	}, "inline RoleAlert error for nonexistent directory")
	if !app.IsProjectModalOpen() {
		t.Fatal("nonexistent path must keep modal open with inline error")
	}

	// 2b. Plain non-Git folder picked -> opens cleanly as a Folder workspace!
	setNextPick(nonGitDir, nil)
	if err := tt.Click("Browse Local Folder…"); err != nil {
		t.Fatalf("click Browse Local Folder (non-git): %v", err)
	}
	waitForCondition(t, tt, 2*time.Second, func() bool {
		return !app.IsProjectModalOpen()
	}, "non-git plain folder opens and closes modal")
	if app.ProjectCount() != initialProjCount+1 {
		t.Fatalf("expected project count %d after opening plain folder, got %d", initialProjCount+1, app.ProjectCount())
	}
	initialProjCount = app.ProjectCount()

	// Reopen modal for remote host and Git repo checks.
	tt.Key(ui.Cmd, ui.KeyO)
	if !app.IsProjectModalOpen() {
		t.Fatal("expected Open Project modal reopened")
	}

	// 3. Remote host disables Browse Local Folder button.
	if err := tt.Click("Or enter folder or repository path / Git URL"); err != nil {
		t.Fatalf("focus manual input: %v", err)
	}
	tt.Type(string([]rune{'\x00'})) // no-op safety; select & replace via direct clear
	// Click remote host pill first to verify remote host disables Browse Local Folder button.
	if err := tt.Click("devbox·SSH"); err != nil {
		t.Fatalf("select remote host devbox·SSH: %v", err)
	}
	if acc, ok := tt.AccessByRole(ui.RoleButton, "Browse Local Folder…"); !ok || !acc.Disabled {
		t.Fatalf("expected Browse Local Folder disabled for remote host; ok=%v acc=%+v", ok, acc)
	}
	if !tt.HasText("only available for the local host") {
		t.Fatalf("expected remote host browse hint; texts=%v", tt.Texts())
	}

	// Switch back to local host -> Browse Local Folder re-enabled.
	if err := tt.Click("local"); err != nil {
		t.Fatalf("switch back to local host: %v", err)
	}
	if acc, ok := tt.AccessByRole(ui.RoleButton, "Browse Local Folder…"); !ok || acc.Disabled {
		t.Fatalf("expected Browse Local Folder enabled for local host; ok=%v acc=%+v", ok, acc)
	}

	// 4. Valid local Git repo picked -> opens project and closes modal automatically.
	setNextPick(validRepo, nil)
	if err := tt.Click("Browse Local Folder…"); err != nil {
		t.Fatalf("click Browse Local Folder (valid repo): %v", err)
	}
	waitForCondition(t, tt, 2*time.Second, func() bool {
		return !app.IsProjectModalOpen() && app.ProjectCount() == initialProjCount+1
	}, "valid git repo opens project and closes modal")

	// 5. Verify multi-host pool routes OpenProject to modal's SELECTED host (not bestPairingHostID).
	ctx := context.Background()
	localSrv := &multiHostOpenProjectServer{hostID: "host-local", mode: protocol.TransportLocal}
	remoteSrv := &multiHostOpenProjectServer{hostID: "host-remote", mode: protocol.TransportSSH}
	pool := client.NewPool(client.PoolOptions{
		LocalDialer:          localSrv,
		SSHDialer:            remoteSrv,
		DisableAutoReconnect: true,
	})
	defer pool.Close()

	// Add remote host FIRST so bestPairingHostID() would return "host-remote" if misused!
	_ = pool.AddHost(protocol.HostInfo{
		ID:            "host-remote",
		Name:          "remote-box",
		Mode:          protocol.TransportSSH,
		Address:       "ssh://remote-box",
		ZeroTelemetry: true,
	}, "tok")
	_ = pool.AddHost(protocol.HostInfo{
		ID:            "host-local",
		Name:          "local",
		Mode:          protocol.TransportLocal,
		Address:       "127.0.0.1",
		ZeroTelemetry: true,
	}, "tok")
	if err := pool.ConnectHost(ctx, "host-remote"); err != nil {
		t.Fatalf("connect remote: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-local"); err != nil {
		t.Fatalf("connect local: %v", err)
	}

	appMulti := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
		DirectoryPicker: func(ctx context.Context, opts gui.DirectoryDialogOptions) (string, error) {
			return validRepo, nil
		},
	})
	defer appMulti.Close()
	ttMulti := ui.NewTester(appMulti.View, 1380, 860)

	// Modal auto-opens for empty live pool, defaulting target host to local (even though remote was added first).
	if !appMulti.IsProjectModalOpen() {
		t.Fatalf("expected auto-opened project modal on empty live pool")
	}
	if err := ttMulti.Click("Browse Local Folder…"); err != nil {
		t.Fatalf("click Browse Local Folder on multi-host modal: %v", err)
	}
	waitForCondition(t, ttMulti, 3*time.Second, func() bool {
		localSrv.mu.Lock()
		n := len(localSrv.openedPaths)
		localSrv.mu.Unlock()
		return n > 0
	}, "OpenProject routed to local host")

	remoteSrv.mu.Lock()
	remoteOpened := len(remoteSrv.openedPaths)
	remoteSrv.mu.Unlock()
	if remoteOpened != 0 {
		t.Fatalf("expected 0 OpenProject calls on remote host when local selected, got %d", remoteOpened)
	}
}

func TestStrictModalBlockingZeroProjectEmptyLandingAndDismissLatch(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	emptySrv := &guiMockSyncServer{emptyWorkspace: true}
	emptyPool := client.NewPool(client.PoolOptions{LocalDialer: emptySrv, DisableAutoReconnect: true})
	defer emptyPool.Close()

	if err := emptyPool.AddHost(protocol.HostInfo{
		ID:            "host-local",
		Name:          "local",
		Mode:          protocol.TransportLocal,
		Address:       "mock://local",
		ZeroTelemetry: true,
	}, "tok"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := emptyPool.ConnectHost(ctx, "host-local"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          emptyPool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)

	// 1. Live empty pool auto-opens the strict Open Project modal.
	if !app.IsProjectModalOpen() {
		t.Fatalf("expected Open Project modal auto-opened for 0-project workspace")
	}

	// 2. Click all 4 corners of scrim (over sidebar, bottom-left Settings, header, bottom center) ->
	//    modal MUST NOT dismiss, Settings MUST NOT open, sidebar MUST NOT collapse.
	for _, pt := range [][2]float32{
		{20, 20},
		{20, 810},
		{1300, 20},
		{700, 820},
	} {
		tt.ClickAt(ui.Point{X: pt[0], Y: pt[1]})
		if !app.IsProjectModalOpen() {
			t.Fatalf("clicking scrim at (%.0f, %.0f) must NOT close strict Open Project modal", pt[0], pt[1])
		}
		if app.IsSettingsOpen() {
			t.Fatalf("clicking behind scrim at (%.0f, %.0f) leaked through to Settings", pt[0], pt[1])
		}
	}

	// 3. Wheel outside modal -> must not crash or close modal.
	tt.Wheel(ui.Point{X: 20, Y: 200}, 0, 120, false, 0)
	tt.Frame()
	if !app.IsProjectModalOpen() {
		t.Fatal("wheel event on scrim must not close modal")
	}

	// 4. Global shortcuts and bare NORMAL keys must ALL be blocked while strict modal is open.
	tt.Key(ui.Cmd, ui.KeyB)
	tt.Key(ui.Cmd, ui.KeyJ)
	tt.Key(ui.Cmd, ui.KeyBackslash)
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Key(ui.Cmd, ui.KeyComma)
	for _, ch := range []string{"i", "s", ":", "y"} {
		tt.Type(ch)
	}
	if !app.IsProjectModalOpen() || app.IsSettingsOpen() || app.Vim().Mode() != vim.ModeOverlay {
		t.Fatalf("shortcuts/keys leaked past strict modal: modal=%v settings=%v mode=%s",
			app.IsProjectModalOpen(), app.IsSettingsOpen(), app.Vim().Mode())
	}

	// 5. Verify all 3 explicit close controls: × button, Cancel button, and <Esc>.
	// 5a. Close via top-right × button.
	if err := tt.Click("✕"); err != nil {
		t.Fatalf("click modal close ×: %v", err)
	}
	if app.IsProjectModalOpen() {
		t.Fatal("clicking × must close Open Project modal")
	}

	// 6. projectModalDismissedEmpty latch: repeated SyncFromPool() with 0 projects must NOT auto-reopen modal.
	app.SyncFromPool()
	tt.Frame()
	if app.IsProjectModalOpen() {
		t.Fatal("projectModalDismissedEmpty latch failed: SyncFromPool auto-reopened dismissed modal")
	}

	// 7. Zero-project empty landing page must have ZERO stale composer / diff / commit / editor controls.
	for _, forbid := range []string{"Send ↵", "Diff", "Files (0)", "Plan", "Open in nvim", "Commit"} {
		if tt.HasText(forbid) {
			t.Fatalf("zero-project empty landing must not render %q; texts=%v", forbid, tt.Texts())
		}
	}
	if _, hasSend := tt.AccessByRole(ui.RoleButton, "Send"); hasSend {
		t.Fatalf("zero-project empty landing must not render Send button")
	}
	if !tt.HasText("No project open") || !tt.HasText("Open Project…") || !tt.HasText("Settings") {
		t.Fatalf("expected clean empty landing CTA + bottom-left Settings; texts=%v", tt.Texts())
	}

	// 8. Bottom-left Settings button MUST remain clickable in 0-project empty state.
	if err := tt.Click("Settings"); err != nil {
		t.Fatalf("click bottom-left Settings in empty state: %v", err)
	}
	if !app.IsSettingsOpen() {
		t.Fatal("bottom-left Settings must open in 0-project empty state")
	}
	tt.Key(0, ui.KeyEscape)
	if app.IsSettingsOpen() {
		t.Fatal("<Esc> must close Settings back to empty landing")
	}

	// 9. Manual reopen via CTA button MUST bypass latch; then test Cancel button.
	if err := tt.Click("Open Project…"); err != nil {
		t.Fatalf("click Open Project… CTA: %v", err)
	}
	if !app.IsProjectModalOpen() {
		t.Fatal("manual click on Open Project… must reopen modal despite dismiss latch")
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatalf("click Cancel button: %v", err)
	}
	if app.IsProjectModalOpen() {
		t.Fatal("Cancel button must close modal")
	}

	// 10. Manual reopen via <Cmd-o>; then test <Esc> close.
	tt.Key(ui.Cmd, ui.KeyO)
	if !app.IsProjectModalOpen() {
		t.Fatal("<Cmd-o> must reopen modal")
	}
	tt.Key(0, ui.KeyEscape)
	if app.IsProjectModalOpen() {
		t.Fatal("<Esc> must close Open Project modal")
	}
}

func TestSettingsFlowSearchMinWindowAndZeroTelemetryCopy(t *testing.T) {
	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	// Test at minimum supported window size 920x580.
	tt := ui.NewTester(app.View, 920, 580)
	assertNoTelemetryMarketing(t, "main-920x580", tt.Texts())

	// Verify slimmed main screen has zero header settings clutter or telemetry badges.
	for _, forbid := range []string{"Theme:", "Lang:", "Preset:", "Options", "IME: ON", "IME: EN", "0Tel", "0 Telemetry"} {
		if tt.HasText(forbid) {
			t.Fatalf("slimmed main screen at 920x580 must not contain %q; texts=%v", forbid, tt.Texts())
		}
	}

	// Open Settings via <Cmd-,>.
	tt.Key(ui.Cmd, ui.KeyComma)
	if !app.IsSettingsOpen() || !tt.HasText("Language & Region") {
		t.Fatalf("expected <Cmd-,> to open General Settings page; texts=%v", tt.Texts())
	}

	// Walk all 6 Settings pages at 920x580 and assert valid UTF-8 + zero telemetry copy.
	pages := []struct {
		navLabel string
		wantText string
	}{
		{"General", "Default External Editor"},
		{"Appearance", "Status Bar Style"},
		{"Shortcuts & Input", "IME Memory Policy"},
		{"Projects", "+ Add Local Project…"},
		{"Hosts & Pairing", "Mobile & Remote Pairing"},
		{"About", "Protocol Schema"},
	}
	for _, p := range pages {
		if err := tt.Click(p.navLabel); err != nil {
			t.Fatalf("click Settings nav %q: %v", p.navLabel, err)
		}
		texts := tt.Texts()
		assertNoTelemetryMarketing(t, "settings-"+p.navLabel, texts)
		if !tt.HasText(p.wantText) {
			t.Fatalf("Settings page %q missing %q; texts=%v", p.navLabel, p.wantText, texts)
		}
		for _, txt := range texts {
			if !utf8.ValidString(txt) || strings.ContainsRune(txt, '\ufffd') {
				t.Fatalf("invalid UTF-8 on Settings page %q: %q", p.navLabel, txt)
			}
		}
		if p.navLabel == "Appearance" {
			if !tt.HasText("Multi-segment") {
				t.Fatalf("Appearance page missing Multi-segment statusbar label; texts=%v", texts)
			}
			for _, txt := range texts {
				if strings.Contains(strings.ToLower(txt), "lualine") {
					t.Fatalf("Appearance page must not expose internal Lualine label: %q", txt)
				}
			}
		}
		if p.navLabel == "About" {
			for _, wantAbout := range []string{"Version & Protocol", "Protocol Schema", "Config Directory", "Detected Harnesses"} {
				if !tt.HasText(wantAbout) {
					t.Fatalf("About page missing %q; texts=%v", wantAbout, texts)
				}
			}
			for _, forbidAbout := range []string{"Direct3D 11", "Metal", "OpenGL", "go1.", "Runtime & Platform"} {
				for _, txt := range texts {
					if strings.Contains(txt, forbidAbout) {
						t.Fatalf("About page must not contain %q, got %q", forbidAbout, txt)
					}
				}
			}
		}
	}

	// Test real-time cross-page search filter.
	if err := tt.Click("Filter settings…"); err != nil {
		t.Fatalf("focus Settings search input: %v", err)
	}
	tt.Type("ime")
	if !tt.HasText("Search Results") || !tt.HasText("IME Memory Policy") {
		t.Fatalf("expected cross-page search results for 'ime'; texts=%v", tt.Texts())
	}
	if err := tt.Click("Clear"); err != nil {
		t.Fatalf("click Clear search: %v", err)
	}
	if tt.HasText("Search Results") {
		t.Fatalf("expected search results cleared; texts=%v", tt.Texts())
	}

	// Open Project modal from Settings -> Projects and check internal scroll wheel works.
	if err := tt.Click("Projects"); err != nil {
		t.Fatalf("click Projects nav: %v", err)
	}
	if err := tt.Click("+ Add Local Project…"); err != nil {
		t.Fatalf("click Add Local Project: %v", err)
	}
	if !app.IsProjectModalOpen() {
		t.Fatal("expected Open Project modal opened from Settings -> Projects")
	}
	assertNoTelemetryMarketing(t, "project-modal", tt.Texts())
	// Wheel over center modal panel (recent projects list).
	tt.Wheel(ui.Point{X: 460, Y: 300}, 0, -60, false, 0)
	tt.Frame()
	if !app.IsProjectModalOpen() {
		t.Fatal("wheel inside modal must keep modal open")
	}
	tt.Key(0, ui.KeyEscape)
	if app.IsProjectModalOpen() {
		t.Fatal("<Esc> must close project modal")
	}
	// Settings should still be open underneath; <Esc> again exits Settings back to workspace.
	if !app.IsSettingsOpen() {
		t.Fatal("expected Settings still open after closing project modal")
	}
	tt.Key(0, ui.KeyEscape)
	if app.IsSettingsOpen() {
		t.Fatal("second <Esc> must exit Settings")
	}
}

func TestConfigWritebackNonClobberAndBrokenTOMLGuard(t *testing.T) {
	homeDir := t.TempDir()
	cfgPath := filepath.Join(homeDir, "config.toml")
	initialCfg := strings.Join([]string{
		"# 自定义注释：请务必保留此注释",
		`language = "en-US" # keep inline comment`,
		`theme = "Skein Dark"`,
		`preset = "qwerty-hjkl"`,
		`match_mode = "logical"`,
		`submit_focus = "timeline"`,
		`ime_mode = "remember"`,
		`editor = "nvim"`,
		"",
		"[layout]",
		"# layout comment",
		`statusbar = "minimal"`,
		"show_tabline = false",
		"",
		"[daemon]",
		`loopback_listen = "127.0.0.1:49281"`,
		"",
		"[harnesses.codex]",
		`binary = "/usr/local/bin/codex"`,
		"",
	}, "\n")
	if err := os.WriteFile(cfgPath, []byte(initialCfg), 0o600); err != nil {
		t.Fatalf("write config.toml: %v", err)
	}

	cfgMgr, initDiags, err := config.NewManager(homeDir)
	if err != nil || len(initDiags) != 0 {
		t.Fatalf("config.NewManager: err=%v diags=%+v", err, initDiags)
	}
	app := gui.New(gui.Options{
		Headless:  true,
		ConfigMgr: cfgMgr,
		HomeDir:   homeDir,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)

	// Open Settings and modify language, theme, statusbar, and preset.
	tt.Key(ui.Cmd, ui.KeyComma)
	if err := tt.Click("简体中文"); err != nil {
		t.Fatalf("select zh-CN: %v", err)
	}
	if err := tt.Click("外观"); err != nil {
		t.Fatalf("click Appearance (zh-CN): %v", err)
	}
	if err := tt.Click("Everforest"); err != nil {
		t.Fatalf("select Everforest: %v", err)
	}
	if err := tt.Click("多段"); err != nil {
		t.Fatalf("select Multi-segment statusbar: %v", err)
	}
	if err := tt.Click("快捷键与输入"); err != nil {
		t.Fatalf("click Shortcuts & Input (zh-CN): %v", err)
	}
	if err := tt.Click("colemak-neui"); err != nil {
		t.Fatalf("select colemak-neui: %v", err)
	}

	// Verify MF-1: updated keys persisted AND every comment, untouched keys, [daemon], [harnesses] preserved byte-for-byte!
	afterBytes, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read updated config.toml: %v", err)
	}
	after := string(afterBytes)
	for _, want := range []string{
		"# 自定义注释：请务必保留此注释",
		`language = "zh-CN" # keep inline comment`,
		`theme = "Everforest"`,
		`preset = "colemak-neui"`,
		`match_mode = "logical"`,
		`submit_focus = "timeline"`,
		"# layout comment",
		`statusbar = "lualine"`,
		"[daemon]",
		`loopback_listen = "127.0.0.1:49281"`,
		"[harnesses.codex]",
		`binary = "/usr/local/bin/codex"`,
	} {
		if !strings.Contains(after, want) {
			t.Fatalf("MF-1 non-clobber writeback missing %q in:\n%s", want, after)
		}
	}

	// Verify fresh config.Manager parses the patched file with zero diagnostics.
	_, diags, reloadErr := cfgMgr.Reload()
	if reloadErr != nil || len(diags) != 0 {
		t.Fatalf("patched config.toml failed validation: err=%v diags=%+v\n%s", reloadErr, diags, after)
	}

	// Verify Broken-TOML Guard: write syntactically invalid config.toml, reload, attempt change ->
	// disk bytes MUST remain untouched and inline notice must appear!
	brokenRaw := "# broken user edit\nlanguage = \"en-US\n[unclosed\n"
	if err := os.WriteFile(cfgPath, []byte(brokenRaw), 0o600); err != nil {
		t.Fatalf("write broken config.toml: %v", err)
	}
	app.ReloadConfigs()
	tt.Frame()
	if err := tt.Click("外观"); err != nil {
		t.Fatalf("click Appearance while config broken: %v", err)
	}
	if err := tt.Click("Gruvbox"); err != nil {
		t.Fatalf("select Gruvbox while config broken: %v", err)
	}
	stillBroken, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read broken config.toml: %v", err)
	}
	if string(stillBroken) != brokenRaw {
		t.Fatalf("Broken-TOML guard failed: config.toml was overwritten!\ngot:\n%s\nwant:\n%s", string(stillBroken), brokenRaw)
	}
	if !tt.HasText("config.toml") || !tt.HasText("⚠") {
		t.Fatalf("expected inline Broken-TOML non-clobber notice in Settings; texts=%v", tt.Texts())
	}
}

func TestDefaultShortcutsPersistenceAndUserOverride(t *testing.T) {
	homeDir := t.TempDir()
	keymapPath := filepath.Join(homeDir, "keymap.toml")

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		HomeDir:       homeDir,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)

	// 1. After startup (which runs ReloadConfigs), <Cmd-,> and <Cmd-o> MUST both work.
	tt.Key(ui.Cmd, ui.KeyComma)
	if !app.IsSettingsOpen() {
		t.Fatal("MF-2: <Cmd-,> failed to open Settings after initial ReloadConfigs")
	}
	tt.Key(ui.Cmd, ui.KeyComma)
	if app.IsSettingsOpen() {
		t.Fatal("MF-2: <Cmd-,> failed to toggle Settings closed")
	}
	tt.Key(ui.Cmd, ui.KeyO)
	if !app.IsProjectModalOpen() {
		t.Fatal("MF-2: <Cmd-o> failed to open Project modal after initial ReloadConfigs")
	}
	tt.Key(0, ui.KeyEscape)
	if app.IsProjectModalOpen() {
		t.Fatal("<Esc> failed to close Project modal")
	}

	// 2. Subsequent ReloadConfigs() with no user override keeps <Cmd-,> and <Cmd-o> alive.
	app.ReloadConfigs()
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyComma)
	if !app.IsSettingsOpen() {
		t.Fatal("MF-2: <Cmd-,> was wiped by ReloadConfigs()")
	}
	tt.Key(0, ui.KeyEscape)

	// 3. User writes unbind = true for <Cmd-,> in keymap.toml -> <Cmd-,> MUST be disabled across reloads!
	unbindTOML := `
[[bind]]
mode = "NORMAL"
keys = "<Cmd-,>"
unbind = true
`
	if err := os.WriteFile(keymapPath, []byte(unbindTOML), 0o600); err != nil {
		t.Fatalf("write keymap.toml unbind: %v", err)
	}
	app.ReloadConfigs()
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyComma)
	if app.IsSettingsOpen() {
		t.Fatal("MF-2: user unbind = true for <Cmd-,> was overridden by default shortcut injection")
	}
	// Reload again -> unbind must persist.
	app.ReloadConfigs()
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyComma)
	if app.IsSettingsOpen() {
		t.Fatal("MF-2: user unbind = true for <Cmd-,> did not survive second ReloadConfigs()")
	}

	// 4. User remaps <Cmd-,> to picker.open -> user remap wins!
	remapTOML := `
[[bind]]
mode = "NORMAL"
keys = "<Cmd-,>"
action = "picker.open"
`
	if err := os.WriteFile(keymapPath, []byte(remapTOML), 0o600); err != nil {
		t.Fatalf("write keymap.toml remap: %v", err)
	}
	app.ReloadConfigs()
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyComma)
	if app.IsSettingsOpen() || app.Vim().Mode() != vim.ModePicker {
		t.Fatalf("MF-2: user remap of <Cmd-,> to picker.open did not win; settings=%v mode=%s",
			app.IsSettingsOpen(), app.Vim().Mode())
	}
}
