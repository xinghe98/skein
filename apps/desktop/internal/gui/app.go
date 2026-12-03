// Package gui implements the thin MyGo Native UI view layer for skein,
// reproducing T3 Code's layout without embedding orchestration, storage,
// or hardcoded keybindings.
package gui

import (
	"fmt"
	"strings"
	"sync"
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
	modalRootHandle       ui.Handle
	composerHandle        ui.Handle
	searchHandle          ui.Handle
	termHandle            ui.Handle
	titleWrapHandle       ui.Handle
	commitInputHandle     ui.Handle
	noteHandles           map[int]ui.Handle
	noteWasFocused        map[int]bool
	pendingFocusNoteID    int
	searchWasFocused      bool
	commitInputWasFocused bool
	titleEditActive       bool

	// Projected workspace/session view state
	sidebarQuery      string
	projects          []*projectGroup
	flatThreads       []*threadItem
	activeIdx         int
	activeThreadID    string
	focusedMsgIdx     int
	commitPopoverOpen bool
	commitStrategy    string
	commitMsgDraft    string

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
	term              *terminal.Terminal
	termErr           string
	ptyEscMu          sync.Mutex
	ptyEscTimer       *time.Timer
	dropNextSpaceText bool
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
		noteHandles:     make(map[int]ui.Handle),
		noteWasFocused:  make(map[int]bool),
		focusedMsgIdx:   -1,
		commitStrategy:  "squash",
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
	if th := app.activeThread(); th != nil {
		app.activeThreadID = th.ID
		app.vim.SetActiveTarget(th.ID)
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
	app.cancelPTYEscapeTimer()
	if app.term != nil {
		app.term.Close()
		app.term = nil
	}
}

func (app *App) returnToNormalFocus(ctx vim.Context) {
	app.cancelPTYEscapeTimer()
	app.titleEditActive = false
	app.vim.SetMode(vim.ModeNormal)
	app.vim.SetContext(ctx)
	app.modalRootHandle.Focus()
}

func (app *App) remoteHostCount() int {
	seen := make(map[string]struct{})
	for _, pg := range app.projects {
		if pg.HostCapsule == "" || pg.HostCapsule == "local" {
			continue
		}
		seen[pg.HostCapsule] = struct{}{}
	}
	return len(seen)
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
	if app.activeThreadID != "" {
		for i, th := range app.flatThreads {
			if th.ID == app.activeThreadID {
				app.activeIdx = i
				return
			}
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
	noteID := app.nextNoteID
	app.diffNotes = append(app.diffNotes, diffNote{
		ID:      noteID,
		FileIdx: app.activeFileIdx,
		Side:    side,
		Line:    max(0, line),
		Text:    app.msgs().DiffDefaultNoteTemplate(line + 1),
	})
	app.nextNoteID++
	app.pendingFocusNoteID = noteID
	app.vim.SetMode(vim.ModeDiffNote)
	app.vim.SetContext(vim.CtxDiff)
	app.syncDiffAnnotations()
}

func (app *App) moveNav(delta int) {
	switch app.vim.Context() {
	case vim.CtxDiff:
		if len(app.diffFiles) > 0 {
			next := max(0, min(len(app.diffFiles)-1, app.activeFileIdx+delta))
			app.selectDiffFile(next)
		}
	case vim.CtxTimeline:
		th := app.activeThread()
		if th != nil && len(th.Messages) > 0 {
			if app.focusedMsgIdx < 0 || app.focusedMsgIdx >= len(th.Messages) {
				app.focusedMsgIdx = len(th.Messages) - 1
			}
			app.focusedMsgIdx = max(0, min(len(th.Messages)-1, app.focusedMsgIdx+delta))
			app.timelineList.ScrollIntoView(app.focusedMsgIdx)
		}
	default:
		if len(app.flatThreads) > 0 {
			app.activeIdx = max(0, min(len(app.flatThreads)-1, app.activeIdx+delta))
			app.focusedMsgIdx = -1
			if th := app.activeThread(); th != nil {
				app.activeThreadID = th.ID
				app.vim.SetActiveTarget(th.ID)
			}
		}
	}
}

func (app *App) toggleActiveThoughtFold() {
	th := app.activeThread()
	if th == nil || len(th.Messages) == 0 {
		return
	}
	if app.focusedMsgIdx >= 0 && app.focusedMsgIdx < len(th.Messages) {
		msg := th.Messages[app.focusedMsgIdx]
		if msg.ThoughtText != "" {
			msg.ThoughtOpen = !msg.ThoughtOpen
			return
		}
	}
	for i := len(th.Messages) - 1; i >= 0; i-- {
		if th.Messages[i].ThoughtText != "" {
			th.Messages[i].ThoughtOpen = !th.Messages[i].ThoughtOpen
			return
		}
	}
}

func (app *App) registerActions() {
	reg := app.vim.Registry()

	reg.Register(vim.ActionModeInsert, "Enter INSERT mode in composer", func(map[string]string) error {
		if th := app.activeThread(); th != nil {
			app.vim.SetActiveTarget(th.ID)
		}
		app.vim.SetTokenPrefix(lastWordPrefix(app.composerDraft))
		app.vim.SetMode(vim.ModeInsert)
		app.vim.SetContext(vim.CtxComposer)
		app.composerHandle.Focus()
		return nil
	})

	reg.Register(vim.ActionModeNormal, "Return to NORMAL modal state", func(map[string]string) error {
		ctx := vim.CtxChat
		switch app.vim.Context() {
		case vim.CtxSidebar, vim.CtxDiff, vim.CtxTimeline:
			ctx = app.vim.Context()
		}
		app.returnToNormalFocus(ctx)
		return nil
	})

	reg.Register(vim.ActionNavDown, "Select next item in active context", func(map[string]string) error {
		app.moveNav(1)
		return nil
	})

	reg.Register(vim.ActionNavUp, "Select previous item in active context", func(map[string]string) error {
		app.moveNav(-1)
		return nil
	})

	reg.Register(vim.ActionNavDownFast, "Jump 5 items down in active context", func(map[string]string) error {
		app.moveNav(5)
		return nil
	})

	reg.Register(vim.ActionNavUpFast, "Jump 5 items up in active context", func(map[string]string) error {
		app.moveNav(-5)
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
		app.returnToNormalFocus(vim.CtxTimeline)
		return nil
	})

	reg.Register(vim.ActionToggleSidebar, "Toggle collapsible sidebar", func(map[string]string) error {
		app.sidebarOpen = !app.sidebarOpen
		if !app.sidebarOpen && app.vim.Context() == vim.CtxSidebar {
			app.vim.SetContext(vim.CtxChat)
		}
		return nil
	})

	reg.Register(vim.ActionToggleRightPanel, "Toggle right review drawer", func(map[string]string) error {
		app.rightPanelOpen = !app.rightPanelOpen
		if !app.rightPanelOpen && app.vim.Context() == vim.CtxDiff {
			app.vim.SetContext(vim.CtxChat)
		}
		return nil
	})

	reg.Register(vim.ActionToggleTerminal, "Toggle bottom Ghostty PTY drawer", func(map[string]string) error {
		app.toggleTerminal(!app.terminalOpen)
		return nil
	})

	reg.Register(vim.ActionPTYLeave, "Leave PTY focus back to NORMAL mode", func(map[string]string) error {
		app.returnToNormalFocus(vim.CtxChat)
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

	reg.Register(vim.ActionToggleIME, "Toggle per-session composer IME memory", func(map[string]string) error {
		targetID := "composer"
		if th := app.activeThread(); th != nil {
			targetID = th.ID
		}
		app.vim.SetActiveTarget(targetID)
		app.vim.ToggleSessionIME(targetID)
		return nil
	})

	reg.Register(vim.ActionTimelineToggleFold, "Toggle thought fold in active timeline message", func(map[string]string) error {
		app.toggleActiveThoughtFold()
		return nil
	})

	reg.Register(vim.ActionToggleCommitPopover, "Toggle linear merge commit popover", func(map[string]string) error {
		app.commitPopoverOpen = !app.commitPopoverOpen
		if app.commitPopoverOpen {
			if app.commitStrategy == "" {
				app.commitStrategy = "squash"
			}
			if strings.TrimSpace(app.commitMsgDraft) == "" {
				if th := app.activeThread(); th != nil && th.BranchName != "" {
					scope := strings.TrimPrefix(th.BranchName, "feat/")
					app.commitMsgDraft = fmt.Sprintf("feat(%s): %s", scope, th.Title)
				}
			}
			app.rightPanelOpen = true
			app.rightTab = rightTabDiff
		}
		return nil
	})

	reg.Register(vim.ActionFlashStart, "Start Flash jump mode", func(map[string]string) error {
		app.vim.SetMode(vim.ModeOverlay)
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
		app.returnToNormalFocus(vim.CtxChat)
	}
}

func (app *App) cancelPTYEscapeTimer() {
	app.ptyEscMu.Lock()
	if app.ptyEscTimer != nil {
		app.ptyEscTimer.Stop()
		app.ptyEscTimer = nil
	}
	app.ptyEscMu.Unlock()
}

func (app *App) schedulePTYEscapePassthrough() {
	app.cancelPTYEscapeTimer()
	app.ptyEscMu.Lock()
	app.ptyEscTimer = time.AfterFunc(250*time.Millisecond, func() {
		app.ptyEscMu.Lock()
		app.ptyEscTimer = nil
		app.ptyEscMu.Unlock()
		flush := func() {
			if app.vim.Mode() == vim.ModeTerminal && app.vim.PendingSeq() == "<Esc>" {
				app.vim.ClearPending()
				if app.term != nil {
					app.term.Send([]byte{0x1b})
				}
			}
		}
		if app.win != nil {
			app.win.Update(flush)
		} else {
			flush()
		}
	})
	app.ptyEscMu.Unlock()
}

func (app *App) spawnLocalPTY() {
	if app.term != nil {
		app.termHandle.Focus()
		return
	}
	t, err := terminal.New(terminal.Options{
		NoExitMessage: false,
		OnKey: func(mods ui.Modifiers, key ui.Key) bool {
			now := time.Now()
			if app.vim.Mode() != vim.ModeTerminal {
				app.vim.SetMode(vim.ModeTerminal)
				app.vim.SetContext(vim.CtxPTY)
			}
			if key == ui.KeyEscape && mods == 0 {
				act, ok := app.vim.Dispatch(now, "<Esc>")
				if ok && act == vim.ActionPTYLeave {
					app.cancelPTYEscapeTimer()
					return true
				}
				if ok && app.vim.PendingSeq() != "" {
					app.schedulePTYEscapePassthrough()
					return true
				}
			}
			if mods&ui.Ctrl != 0 {
				if keyName := uiKeyName(key); keyName != "" {
					chord := vim.NormalizeKeyWithCtrl(keyName, mods&ui.Shift != 0, true, mods&ui.Alt != 0, false)
					act, ok := app.vim.Dispatch(now, chord)
					if ok && (act == vim.ActionPTYLeave || app.vim.PendingSeq() != "") {
						app.cancelPTYEscapeTimer()
						return true
					}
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
		Content: app.msgs().ApprovalResolvedMessage(string(decision), cmd),
		Done:    true,
	})
}

func (app *App) applyLinearMerge() {
	th := app.activeThread()
	if th == nil {
		return
	}
	m := app.msgs()
	msg := strings.TrimSpace(app.commitMsgDraft)
	if app.commitStrategy == "squash" {
		if msg == "" || strings.HasPrefix(strings.ToLower(msg), "merge branch") {
			return
		}
	} else if msg == "" {
		msg = fmt.Sprintf("rebase %s onto main", th.BranchName)
	}
	app.nextMsgID++
	th.Messages = append(th.Messages, &timelineMessage{
		ID:      app.nextMsgID,
		Role:    protocol.RoleAssistant,
		Content: m.CommitAppliedMessage(app.commitStrategy, msg),
		Done:    true,
	})
	app.commitPopoverOpen = false
	app.returnToNormalFocus(vim.CtxChat)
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
			app.activeThreadID = nt.ID
			app.focusedMsgIdx = -1
			app.vim.SetActiveTarget(nt.ID)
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
	winW, _ := c.Size()
	secondMax := float32(680)
	if winW > 0 && winW < 1120 && app.sidebarOpen {
		avail := max(float32(300), winW-app.sidebarWidth-360)
		secondMax = min(secondMax, avail)
		if app.rightPanelOpen && app.rightPanelWidth > secondMax {
			app.rightPanelWidth = secondMax
		}
	}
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
					SecondMax: secondMax,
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
	type shortcutSpec struct {
		key   ui.Key
		chord vim.KeyChord
	}
	specs := []shortcutSpec{
		{key: ui.KeyB, chord: "<Cmd-b>"},
		{key: ui.KeyJ, chord: "<Cmd-j>"},
		{key: ui.KeyBackslash, chord: "<Cmd-\\>"},
		{key: ui.KeyT, chord: "<Cmd-t>"},
		{key: ui.KeyL, chord: "<Cmd-l>"},
		{key: ui.KeyM, chord: "<Cmd-m>"},
		{key: ui.KeyN, chord: "<Cmd-n>"},
	}
	for _, s := range specs {
		s := s
		if app.vim.HasActiveBinding(s.chord) {
			c.OnWindowShortcut(ui.Cmd, s.key, func() {
				_, _ = app.vim.Dispatch(c.Now(), s.chord)
			})
		}
	}
}

func (app *App) handleRootModalInput(now time.Time, ev ui.InputEvent) bool {
	if app.vim.Mode() == vim.ModeTerminal {
		if ev.Kind == ui.InputKeyDown {
			if ev.Key == ui.KeyEscape && ev.Mods == 0 {
				act, handled := app.vim.Dispatch(now, "<Esc>")
				if handled && act == vim.ActionPTYLeave {
					app.cancelPTYEscapeTimer()
					return true
				}
				if handled && app.vim.PendingSeq() != "" {
					app.schedulePTYEscapePassthrough()
					return true
				}
			}
			if ev.Mods&ui.Ctrl != 0 {
				if keyName := uiKeyName(ev.Key); keyName != "" {
					chord := vim.NormalizeKeyWithCtrl(keyName, ev.Mods&ui.Shift != 0, true, ev.Mods&ui.Alt != 0, false)
					act, handled := app.vim.Dispatch(now, chord)
					if handled && (act == vim.ActionPTYLeave || app.vim.PendingSeq() != "") {
						app.cancelPTYEscapeTimer()
						return true
					}
				}
			}
		}
		return false
	}
	if app.vim.Mode() == vim.ModePicker || app.vim.Mode() == vim.ModeDiffNote {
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
		anyHandled := false
		for i, r := range ev.Text {
			if i == 0 && r == ' ' && app.dropNextSpaceText {
				app.dropNextSpaceText = false
				continue
			}
			app.dropNextSpaceText = false
			var chord vim.KeyChord
			if r == ' ' {
				chord = "<Space>"
			} else {
				chord = vim.KeyChord(r)
			}
			if _, handled := app.vim.Dispatch(now, chord); handled {
				anyHandled = true
			}
		}
		return anyHandled
	case ui.InputKeyDown:
		switch ev.Key {
		case ui.KeyEscape:
			app.dropNextSpaceText = false
			_, handled := app.vim.Dispatch(now, "<Esc>")
			return handled
		case ui.KeySpace:
			if ev.Mods == 0 {
				_, handled := app.vim.Dispatch(now, "<Space>")
				if handled {
					app.dropNextSpaceText = true
				}
				return handled
			}
		case ui.KeyEnter:
			app.dropNextSpaceText = false
			_, handled := app.vim.Dispatch(now, "<Enter>")
			return handled
		}
		app.dropNextSpaceText = false
		if ev.Mods&(ui.Cmd|ui.Alt) != 0 {
			if keyName := uiKeyName(ev.Key); keyName != "" {
				chord := vim.NormalizeKey(keyName, ev.Mods&ui.Shift != 0, ev.Mods&ui.Alt != 0, ev.Mods&ui.Cmd != 0)
				_, handled := app.vim.Dispatch(now, chord)
				return handled
			}
		}
	}
	return false
}

func uiKeyName(k ui.Key) string {
	switch k {
	case ui.KeyBackslash:
		return "\\"
	case ui.KeyA:
		return "a"
	case ui.KeyB:
		return "b"
	case ui.KeyC:
		return "c"
	case ui.KeyD:
		return "d"
	case ui.KeyE:
		return "e"
	case ui.KeyF:
		return "f"
	case ui.KeyG:
		return "g"
	case ui.KeyH:
		return "h"
	case ui.KeyI:
		return "i"
	case ui.KeyJ:
		return "j"
	case ui.KeyK:
		return "k"
	case ui.KeyL:
		return "l"
	case ui.KeyM:
		return "m"
	case ui.KeyN:
		return "n"
	case ui.KeyO:
		return "o"
	case ui.KeyP:
		return "p"
	case ui.KeyQ:
		return "q"
	case ui.KeyR:
		return "r"
	case ui.KeyS:
		return "s"
	case ui.KeyT:
		return "t"
	case ui.KeyU:
		return "u"
	case ui.KeyV:
		return "v"
	case ui.KeyW:
		return "w"
	case ui.KeyX:
		return "x"
	case ui.KeyY:
		return "y"
	case ui.KeyZ:
		return "z"
	case ui.KeySpace:
		return "Space"
	case ui.KeyEnter:
		return "Enter"
	case ui.KeyEscape:
		return "Esc"
	default:
		return ""
	}
}

func lastWordPrefix(s string) string {
	if s == "" {
		return ""
	}
	lastSpace := strings.LastIndexAny(s, " \t\r\n")
	if lastSpace == len(s)-1 {
		return ""
	}
	return s[lastSpace+1:]
}
