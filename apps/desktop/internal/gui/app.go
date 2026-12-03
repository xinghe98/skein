// Package gui implements the thin MyGo Native UI view layer for skein,
// reproducing T3 Code's layout without embedding orchestration, storage,
// or hardcoded keybindings.
package gui

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/xinghe98/skein/apps/desktop/locales"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	rightTabDiff  = 0
	rightTabFiles = 1
	rightTabPlan  = 2
)

// Options configures an App instance for either a real OS window or headless ui.Tester.
type Options struct {
	Window        *mygo.Window
	Headless      bool
	InitialLocale string
}

// App holds thin presentation state for the T3 Code desktop shell.
type App struct {
	win      *mygo.Window
	headless bool

	// Layout & chrome state
	sidebarOpen     bool
	sidebarWidth    float32
	rightPanelOpen  bool
	rightPanelWidth float32
	rightTab        int
	terminalOpen    bool
	terminalHeight  float32

	// Theme & i18n state
	themes         []ThemeSpec
	themeIdx       int
	localeOverride string

	// Modal & ActionRegistry engine (zero UI dependency)
	vim *vim.Engine

	// Focus handles
	modalRootHandle ui.Handle
	composerHandle  ui.Handle
	searchHandle    ui.Handle
	termHandle      ui.Handle

	// Projected workspace/session view state
	sidebarQuery string
	projects     []*projectGroup
	flatThreads  []*threadItem
	activeIdx    int

	// Timeline & composer state
	timelineList  ui.ListState
	mdOpts        markdown.Options
	composerDraft string
	nextMsgID     int
	streamCounter int

	// Right panel Diff / Files / Plan state
	diffFiles     []protocol.DiffFileStat
	parsedPatches []editor.FilePatch
	activeFileIdx int
	diffState     *editor.DiffState
	diffNotes     []diffNote
	nextNoteID    int
	planSteps     []protocol.PlanStep

	// Bottom Ghostty PTY drawer state
	term    *terminal.Terminal
	termErr string
}

// New constructs a new App and wires all interactive capabilities into ActionRegistry.
func New(opts Options) *App {
	projects, diffFiles, planSteps := seedSmokeProjects()
	var patches []editor.FilePatch
	for _, src := range sampleDiffSources {
		patches = append(patches, editor.DiffPatch(src.Path, src.Path, src.Old, src.New))
	}
	rawPatch := editor.FormatPatch(patches)
	if parsed, err := editor.ParsePatch(rawPatch); err == nil && len(parsed) > 0 {
		patches = parsed
	}

	reg := vim.NewActionRegistry()
	eng := vim.NewEngine(reg)

	app := &App{
		win:             opts.Window,
		headless:        opts.Headless,
		sidebarOpen:     true,
		sidebarWidth:    248,
		rightPanelOpen:  true,
		rightPanelWidth: 440,
		rightTab:        rightTabDiff,
		terminalOpen:    false,
		terminalHeight:  210,
		themes:          BuiltinThemes(),
		themeIdx:        0,
		localeOverride:  opts.InitialLocale,
		vim:             eng,
		projects:        projects,
		diffFiles:       diffFiles,
		parsedPatches:   patches,
		activeFileIdx:   0,
		planSteps:       planSteps,
		nextMsgID:       100,
		nextNoteID:      1,
		mdOpts: markdown.Options{
			Reveal: &markdown.Reveal{Unit: markdown.ByWord},
		},
	}
	app.rebuildFlatThreads()
	if len(app.flatThreads) > 1 {
		app.activeIdx = 1 // Default to api-srv / SSH keepalive & Ed25519 pinning
	}
	app.initDiffView()
	app.registerActions()
	return app
}

// BindWindow attaches a live *mygo.Window after creation and updates window title on locale shifts.
func (app *App) BindWindow(win *mygo.Window) {
	app.win = win
	if win != nil {
		win.SetTitle(app.msgs().AppTitle())
	}
}

// Close releases optional native resources such as the Ghostty PTY session.
func (app *App) Close() {
	if app.term != nil {
		app.term.Close()
		app.term = nil
	}
}

// Vim returns the underlying UI-independent modal engine.
func (app *App) Vim() *vim.Engine { return app.vim }

func (app *App) currentTheme() ThemeSpec {
	return app.themes[app.themeIdx%len(app.themes)]
}

func (app *App) effectiveLocale() string {
	if app.localeOverride != "" {
		return app.localeOverride
	}
	loc := i18n.Locale()
	if strings.HasPrefix(strings.ToLower(loc), "zh") {
		return "zh-CN"
	}
	return "en-US"
}

func (app *App) msgs() locales.Messages {
	return locales.In(app.effectiveLocale())
}

func (app *App) activeThread() *threadItem {
	if len(app.flatThreads) == 0 {
		return nil
	}
	idx := max(0, min(app.activeIdx, len(app.flatThreads)-1))
	return app.flatThreads[idx]
}

func (app *App) rebuildFlatThreads() {
	app.flatThreads = app.flatThreads[:0]
	q := strings.ToLower(strings.TrimSpace(app.sidebarQuery))
	for _, pg := range app.projects {
		for _, th := range pg.Threads {
			if q != "" &&
				!strings.Contains(strings.ToLower(th.Title), q) &&
				!strings.Contains(strings.ToLower(pg.Name), q) {
				continue
			}
			app.flatThreads = append(app.flatThreads, th)
		}
	}
	if app.activeIdx >= len(app.flatThreads) {
		app.activeIdx = max(0, len(app.flatThreads)-1)
	}
}

func (app *App) initDiffView() {
	app.diffState = &editor.DiffState{
		Layout:      editor.DiffUnified,
		HunkActions: true,
		Wrap:        true,
	}
	app.diffState.OnGutterButton = func(r editor.DiffLineRange) {
		app.addInlineNote(r.Side, r.End)
	}
	app.diffState.RenderAnnotation = func(c *ui.Context, a editor.DiffAnnotation) {
		noteID, ok := a.Key.(int)
		if !ok {
			return
		}
		app.renderDiffNoteCard(c, noteID)
	}
	app.diffNotes = append(app.diffNotes, diffNote{
		ID:      app.nextNoteID,
		FileIdx: 0,
		Side:    editor.DiffNew,
		Line:    21,
		Text:    "3 consecutive keepalive misses trigger reconnect + after_seq replay.",
	})
	app.nextNoteID++
	app.selectDiffFile(0)
}

func (app *App) selectDiffFile(idx int) {
	if len(app.parsedPatches) == 0 {
		return
	}
	idx = max(0, min(idx, len(app.parsedPatches)-1))
	app.activeFileIdx = idx
	if idx < len(sampleDiffSources) {
		src := sampleDiffSources[idx]
		if err := app.diffState.SetPatchFiles(app.parsedPatches[idx], src.Old, src.New); err != nil {
			app.diffState.SetPatch(app.parsedPatches[idx])
		}
	} else {
		app.diffState.SetPatch(app.parsedPatches[idx])
	}
	if app.diffState.Old != nil && idx < len(sampleDiffSources) {
		lang := editor.LanguageFor(sampleDiffSources[idx].Path)
		app.diffState.Old.SetLanguage(lang)
		app.diffState.New.SetLanguage(lang)
	}
	app.syncDiffAnnotations()
}

func (app *App) syncDiffAnnotations() {
	app.diffState.Annotations = app.diffState.Annotations[:0]
	for _, n := range app.diffNotes {
		if n.FileIdx != app.activeFileIdx {
			continue
		}
		app.diffState.Annotations = append(app.diffState.Annotations, editor.DiffAnnotation{
			Side:   n.Side,
			Line:   n.Line,
			Height: 84,
			Key:    n.ID,
		})
	}
}

func (app *App) addInlineNote(side editor.DiffSide, line int) {
	app.diffNotes = append(app.diffNotes, diffNote{
		ID:      app.nextNoteID,
		FileIdx: app.activeFileIdx,
		Side:    side,
		Line:    max(0, line),
		Text:    fmt.Sprintf("Review check on line %d", line+1),
	})
	app.nextNoteID++
	app.syncDiffAnnotations()
}

func (app *App) registerActions() {
	reg := app.vim.Registry()

	reg.Register(vim.ActionModeInsert, "Enter INSERT mode in composer", func(map[string]string) error {
		app.vim.SetMode(vim.ModeInsert)
		app.vim.SetContext(vim.CtxComposer)
		app.composerHandle.Focus()
		return nil
	})

	reg.Register(vim.ActionModeNormal, "Return to NORMAL modal state", func(map[string]string) error {
		app.vim.SetMode(vim.ModeNormal)
		app.vim.SetContext(vim.CtxChat)
		app.modalRootHandle.Focus()
		return nil
	})

	reg.Register(vim.ActionNavDown, "Select next item", func(map[string]string) error {
		if len(app.flatThreads) > 0 {
			app.activeIdx = min(len(app.flatThreads)-1, app.activeIdx+1)
		}
		return nil
	})

	reg.Register(vim.ActionNavUp, "Select previous item", func(map[string]string) error {
		if len(app.flatThreads) > 0 {
			app.activeIdx = max(0, app.activeIdx-1)
		}
		return nil
	})

	reg.Register(vim.ActionNavDownFast, "Jump 5 items down", func(map[string]string) error {
		if len(app.flatThreads) > 0 {
			app.activeIdx = min(len(app.flatThreads)-1, app.activeIdx+5)
		}
		return nil
	})

	reg.Register(vim.ActionNavUpFast, "Jump 5 items up", func(map[string]string) error {
		if len(app.flatThreads) > 0 {
			app.activeIdx = max(0, app.activeIdx-5)
		}
		return nil
	})

	reg.Register(vim.ActionNavLeft, "Focus sidebar context", func(map[string]string) error {
		app.sidebarOpen = true
		app.vim.SetContext(vim.CtxSidebar)
		return nil
	})

	reg.Register(vim.ActionNavRight, "Focus right review panel or chat", func(map[string]string) error {
		if app.rightPanelOpen {
			app.vim.SetContext(vim.CtxDiff)
		} else {
			app.vim.SetContext(vim.CtxChat)
		}
		return nil
	})

	reg.Register(vim.ActionPaneLeft, "Move focus to left pane", func(map[string]string) error {
		app.sidebarOpen = true
		app.vim.SetContext(vim.CtxSidebar)
		return nil
	})

	reg.Register(vim.ActionPaneRight, "Move focus to right review drawer", func(map[string]string) error {
		app.rightPanelOpen = true
		app.vim.SetContext(vim.CtxDiff)
		return nil
	})

	reg.Register(vim.ActionPaneDown, "Move focus to bottom terminal drawer", func(map[string]string) error {
		app.toggleTerminal(true)
		return nil
	})

	reg.Register(vim.ActionPaneUp, "Move focus to center chat timeline", func(map[string]string) error {
		app.vim.SetMode(vim.ModeNormal)
		app.vim.SetContext(vim.CtxChat)
		app.modalRootHandle.Focus()
		return nil
	})

	reg.Register(vim.ActionToggleSidebar, "Toggle collapsible sidebar", func(map[string]string) error {
		app.sidebarOpen = !app.sidebarOpen
		return nil
	})

	reg.Register(vim.ActionToggleRightPanel, "Toggle right review drawer", func(map[string]string) error {
		app.rightPanelOpen = !app.rightPanelOpen
		return nil
	})

	reg.Register(vim.ActionToggleTerminal, "Toggle bottom Ghostty PTY drawer", func(map[string]string) error {
		app.toggleTerminal(!app.terminalOpen)
		return nil
	})

	reg.Register(vim.ActionPTYLeave, "Leave PTY focus back to NORMAL mode", func(map[string]string) error {
		app.vim.SetMode(vim.ModeNormal)
		app.vim.SetContext(vim.CtxChat)
		app.modalRootHandle.Focus()
		return nil
	})

	reg.Register(vim.ActionComposerSubmit, "Submit composer prompt", func(map[string]string) error {
		app.submitPrompt()
		return nil
	})

	reg.Register(vim.ActionComposerNewline, "Insert newline in composer", func(map[string]string) error {
		// Handled by allowing TextArea default newline insertion when matched.
		return nil
	})

	reg.Register(vim.ActionApprovalOnce, "Approve pending request once", func(map[string]string) error {
		app.resolveApproval(protocol.DecisionApproveOnce)
		return nil
	})

	reg.Register(vim.ActionApprovalSession, "Approve for session", func(map[string]string) error {
		app.resolveApproval(protocol.DecisionApproveSession)
		return nil
	})

	reg.Register(vim.ActionApprovalDeny, "Deny pending request", func(map[string]string) error {
		app.resolveApproval(protocol.DecisionDeny)
		return nil
	})

	reg.Register(vim.ActionCycleTheme, "Cycle built-in themes", func(map[string]string) error {
		app.themeIdx = (app.themeIdx + 1) % len(app.themes)
		if app.win != nil {
			if app.currentTheme().Dark {
				mygo.Theme.SetSource(mygo.ThemeDark)
			} else {
				mygo.Theme.SetSource(mygo.ThemeLight)
			}
		}
		return nil
	})

	reg.Register(vim.ActionToggleLocale, "Toggle zh-CN and en-US locales", func(map[string]string) error {
		next := "zh-CN"
		if app.effectiveLocale() == "zh-CN" {
			next = "en-US"
		}
		app.localeOverride = next
		if app.win != nil {
			mygo.App.SetLocale(next)
			app.win.SetTitle(app.msgs().AppTitle())
		}
		return nil
	})

	reg.Register(vim.ActionTogglePreset, "Toggle qwerty-hjkl and colemak-neui keymap presets", func(map[string]string) error {
		app.vim.TogglePreset()
		return nil
	})

	reg.Register(vim.ActionNewThread, "Create a new thread in active project", func(map[string]string) error {
		app.createNewThread(0)
		return nil
	})
}

func (app *App) toggleTerminal(open bool) {
	app.terminalOpen = open
	if open {
		app.vim.SetMode(vim.ModeTerminal)
		app.vim.SetContext(vim.CtxPTY)
		if !app.headless && app.term == nil && app.termErr == "" {
			app.spawnLocalPTY()
		}
		app.termHandle.Focus()
	} else if app.vim.Mode() == vim.ModeTerminal {
		app.vim.SetMode(vim.ModeNormal)
		app.vim.SetContext(vim.CtxChat)
		app.modalRootHandle.Focus()
	}
}

func (app *App) spawnLocalPTY() {
	if app.term != nil {
		app.termHandle.Focus()
		return
	}
	t, err := terminal.New(terminal.Options{
		NoExitMessage: false,
		OnKey: func(mods ui.Modifiers, key ui.Key) bool {
			if key == ui.KeyEscape && mods == 0 {
				if app.vim.Mode() != vim.ModeTerminal {
					app.vim.SetMode(vim.ModeTerminal)
					app.vim.SetContext(vim.CtxPTY)
				}
				if _, ok := app.vim.Dispatch(time.Now(), "<Esc>"); ok {
					// Consume Escape only when <Esc><Esc> completes pty.leave,
					// or buffer prefix while letting single Esc work if needed?
					// In ModeTerminal, <Esc><Esc> is bound to pty.leave: consume chord steps
					// so double-Esc exits cleanly to NORMAL mode.
					return true
				}
			}
			return false
		},
	})
	if err != nil {
		app.termErr = err.Error()
		return
	}
	app.term = t
	app.termErr = ""
	app.termHandle.Focus()
}

func (app *App) resolveApproval(decision protocol.ApprovalDecision) {
	th := app.activeThread()
	if th == nil || th.PendingApproval == nil {
		return
	}
	cmd := th.PendingApproval.Command
	th.PendingApproval = nil
	th.Status = protocol.SessionIdle
	app.nextMsgID++
	th.Messages = append(th.Messages, &timelineMessage{
		ID:      app.nextMsgID,
		Role:    protocol.RoleAssistant,
		Content: fmt.Sprintf("Approval `%s` applied for `%s`.", decision, cmd),
		Done:    true,
	})
}

func (app *App) createNewThread(projIdx int) {
	if len(app.projects) == 0 {
		return
	}
	projIdx = max(0, min(projIdx, len(app.projects)-1))
	pg := app.projects[projIdx]
	app.nextMsgID++
	nt := &threadItem{
		ID:           fmt.Sprintf("sess-new-%d", app.nextMsgID),
		ProjectID:    pg.ID,
		ProjectName:  pg.Name,
		HostCapsule:  pg.HostCapsule,
		WorktreeName: "main",
		BranchName:   "main",
		Title:        app.msgs().SidebarNewThread(),
		Age:          "now",
		Harness:      protocol.HarnessCodex,
		ModelLabel:   "codex app-server",
		AccessMode:   protocol.AccessAsk,
		Status:       protocol.SessionIdle,
		Capabilities: protocol.Capabilities{
			CanSteer:            true,
			CanFork:             true,
			CanResume:           true,
			SupportsThinking:    true,
			SupportsApprovals:   true,
			SupportsModelSwitch: true,
			SupportsCancel:      true,
		},
	}
	pg.Threads = append([]*threadItem{nt}, pg.Threads...)
	app.rebuildFlatThreads()
	for i, t := range app.flatThreads {
		if t.ID == nt.ID {
			app.activeIdx = i
			break
		}
	}
}

func (app *App) submitPrompt() {
	text := strings.TrimSpace(app.composerDraft)
	th := app.activeThread()
	if text == "" || th == nil {
		return
	}
	app.composerDraft = ""
	app.nextMsgID++
	th.Messages = append(th.Messages, &timelineMessage{
		ID:      app.nextMsgID,
		Role:    protocol.RoleUser,
		Content: text,
		Done:    true,
	})

	app.nextMsgID++
	reply := &timelineMessage{
		ID:         app.nextMsgID,
		Role:       protocol.RoleAssistant,
		ThoughtSec: "0.4",
	}
	th.Messages = append(th.Messages, reply)
	src := cannedStreamReplies[app.streamCounter%len(cannedStreamReplies)]
	app.streamCounter++

	if app.headless || app.win == nil {
		reply.Content = src
		reply.Done = true
		return
	}

	th.Status = protocol.SessionRunning
	go func() {
		for i := 0; i < len(src); {
			step := min(len(src)-i, 6)
			for step < len(src)-i && src[i+step]&0xC0 == 0x80 {
				step++
			}
			i += step
			partial := src[:i]
			time.Sleep(12 * time.Millisecond)
			stopped := false
			app.win.Update(func() {
				if reply.Done {
					stopped = true
					return
				}
				reply.Content = partial
			})
			if stopped {
				return
			}
		}
		app.win.Update(func() {
			reply.Done = true
			th.Status = protocol.SessionIdle
		})
	}()
}

// View builds a frame of the T3 Code desktop shell.
func (app *App) View(c *ui.Context) {
	spec := app.currentTheme()
	c.SetTheme(spec.UI)

	// Root modal surface: receives NORMAL-mode keys with TextCaret + InputMethod(false)
	// so the OS disables CJK IME composition while delivering single-letter modal keys.
	root := ui.Column(c.Key("skein-root")).
		Fill().
		Focusable().
		TabStop(false).
		AutoFocus().
		Bind(&app.modalRootHandle).
		TextCaret(ui.Rect{X: 0, Y: 0, W: 1, H: 16}).
		InputMethod(app.vim.InputMethodEnabled()).
		Background(spec.UI.Background)

	root.HandleInput(func(ev ui.InputEvent) bool {
		return app.handleRootModalInput(c.Now(), ev)
	})

	// App-wide Cmd/Ctrl shortcuts routed strictly through ActionRegistry.
	app.bindWindowShortcuts(c)

	root.Children(func() {
		ui.Box(c).Grow(1).FillWidth().Children(func() {
			if app.sidebarOpen {
				ui.Split(c, &app.sidebarWidth, func() {
					app.renderSidebar(c, spec)
				}, func() {
					app.renderWorkspaceArea(c, spec)
				}).SplitReset(248).SplitLimits(ui.SplitLimits{
					FirstMin:  200,
					FirstMax:  380,
					SecondMin: 420,
				}).Fill()
			} else {
				app.renderWorkspaceArea(c, spec)
			}
		})
		app.renderStatusBar(c, spec)
	})
}

func (app *App) renderWorkspaceArea(c *ui.Context, spec ThemeSpec) {
	ui.Column(c).Fill().Children(func() {
		app.renderChatHeader(c, spec)
		ui.Box(c).Grow(1).FillWidth().Children(func() {
			if app.rightPanelOpen {
				ui.Split(c, &app.rightPanelWidth, func() {
					app.renderCenterColumn(c, spec)
				}, func() {
					app.renderRightPanel(c, spec)
				}).SplitSecond().SplitReset(440).SplitLimits(ui.SplitLimits{
					FirstMin:  360,
					SecondMin: 300,
					SecondMax: 680,
				}).Fill()
			} else {
				app.renderCenterColumn(c, spec)
			}
		})
	})
}

func (app *App) renderCenterColumn(c *ui.Context, spec ThemeSpec) {
	if app.terminalOpen {
		ui.SplitVertical(c, &app.terminalHeight, func() {
			app.renderChatPane(c, spec)
		}, func() {
			app.renderTerminalDrawer(c, spec)
		}).SplitSecond().SplitReset(210).SplitLimits(ui.SplitLimits{
			FirstMin:  220,
			SecondMin: 120,
			SecondMax: 440,
		}).Fill()
		return
	}
	app.renderChatPane(c, spec)
}

func (app *App) bindWindowShortcuts(c *ui.Context) {
	reg := app.vim.Registry()
	c.OnWindowShortcut(ui.Cmd, ui.KeyB, func() { _ = reg.Execute(vim.ActionToggleSidebar, nil) })
	c.OnWindowShortcut(ui.Cmd, ui.KeyJ, func() { _ = reg.Execute(vim.ActionToggleTerminal, nil) })
	c.OnWindowShortcut(ui.Cmd, ui.KeyBackslash, func() { _ = reg.Execute(vim.ActionToggleRightPanel, nil) })
	c.OnWindowShortcut(ui.Cmd, ui.KeyT, func() { _ = reg.Execute(vim.ActionCycleTheme, nil) })
	c.OnWindowShortcut(ui.Cmd, ui.KeyL, func() { _ = reg.Execute(vim.ActionToggleLocale, nil) })
	c.OnWindowShortcut(ui.Cmd, ui.KeyM, func() { _ = reg.Execute(vim.ActionTogglePreset, nil) })
}

func (app *App) handleRootModalInput(now time.Time, ev ui.InputEvent) bool {
	if app.vim.Mode() == vim.ModeTerminal {
		if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape && ev.Mods == 0 {
			_, handled := app.vim.Dispatch(now, "<Esc>")
			return handled
		}
		return false
	}
	if app.vim.Mode() != vim.ModeNormal {
		return false
	}
	switch ev.Kind {
	case ui.InputText:
		if ev.Text == "" {
			return false
		}
		var chord vim.KeyChord
		if ev.Text == " " {
			chord = "<Space>"
		} else {
			chord = vim.KeyChord(ev.Text)
		}
		_, handled := app.vim.Dispatch(now, chord)
		return handled
	case ui.InputKeyDown:
		switch ev.Key {
		case ui.KeyEscape:
			_, handled := app.vim.Dispatch(now, "<Esc>")
			return handled
		case ui.KeySpace:
			_, handled := app.vim.Dispatch(now, "<Space>")
			return handled
		}
	}
	return false
}
