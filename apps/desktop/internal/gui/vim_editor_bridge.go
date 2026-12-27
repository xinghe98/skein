package gui

import (
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/xinghe98/skein/internal/vim"
)

const composerDoubleCtrlCWindow = 1000 * time.Millisecond

func isComposerCtrlCKeyEvent(ev editor.InputEvent) bool {
	if ev.Kind != editor.InputKeyDown || ev.Key != ui.KeyC {
		return false
	}
	shift, ctrlMod, altMod, cmdMod := splitPlatformMods(ev.Mods)
	return ctrlMod && !shift && !altMod && !cmdMod
}

func isPrimaryPasteKeyEvent(key ui.Key, mods ui.Modifiers) bool {
	if key != ui.KeyV {
		return false
	}
	shift, ctrlMod, altMod, cmdMod := splitPlatformMods(mods)
	if shift || altMod {
		return false
	}
	if runtime.GOOS == "darwin" {
		return cmdMod && !ctrlMod
	}
	return ctrlMod && !cmdMod
}

func editorToUIInput(ev editor.InputEvent) ui.InputEvent {
	var kind ui.InputKind
	switch ev.Kind {
	case editor.InputKeyDown:
		kind = ui.InputKeyDown
	case editor.InputText:
		kind = ui.InputText
	case editor.InputCommand:
		kind = ui.InputCommand
	case editor.InputPointerDown:
		kind = ui.InputPointerDown
	case editor.InputPointerUp:
		kind = ui.InputPointerUp
	}
	return ui.InputEvent{
		Kind: kind, Key: ev.Key, Code: ev.Code, Mods: ev.Mods, Repeat: ev.Repeat,
		Text: ev.Text, X: ev.X, Y: ev.Y, Button: ev.Button, Clicks: ev.Clicks, Canceled: ev.Canceled,
	}
}

// vimEditorController bridges a headless *vim.Buffer with a MyGo editor.State.
// It powers both the writable modal ChatComposer and the read-only Timeline
// visual-selection message buffer.
type vimEditorController struct {
	app   *App
	buf   *vim.Buffer
	state editor.State

	handle            ui.Element
	readOnly          bool
	focusPending      bool
	pointerSelecting  bool
	dropNextSpaceText bool
	lastSyncedDraft   string

	// Mirrors unexported multi-key sub-states inside *vim.Buffer so window/global
	// bindings (like ':', '<Space>', '<Enter>') never hijack f:, f<Space>, r<Enter>, ci:, gg.
	awaitChar      bool
	pendingG       bool
	pendingTextObj bool
	hasCount       bool

	// Cached mention-highlight state for the writable composer editor.
	mentionLangKey   string
	mentionLastBuf   *editor.Buffer
	mentionLastVer   uint64
	mentionLastTheme uint64

	// Double Ctrl+C to clear input box state.
	ctrlCArmedAt     time.Time
	ctrlCTimerMu     sync.Mutex
	ctrlCExpireTimer *time.Timer
}

func newVimEditorController(app *App, initial string, readOnly bool) *vimEditorController {
	buf := vim.NewBuffer(initial, readOnly)
	if app != nil {
		buf.SetClipboard(vim.Clipboard{
			Read:  app.readClipboardText,
			Write: app.writeClipboardText,
		})
	}
	ctrl := &vimEditorController{
		app:             app,
		buf:             buf,
		readOnly:        readOnly,
		lastSyncedDraft: initial,
		state: editor.State{
			Buffer:            editor.NewBuffer(initial),
			Font:              editor.Font{Family: platformChatFont(), Size: chatBodyFontSize},
			LineHeight:        chatComposerLineHeight,
			ReadOnly:          readOnly,
			SoftWrap:          true,
			LineNumbers:       editor.LineNumbersOff,
			Whitespace:        editor.WhitespaceNone,
			NoIndentGuides:    true,
			NoFolding:         true,
			NoScrollPastEnd:   true,
			NoActiveLine:      true,
			NoAutoClose:       true,
			NoPointerHover:    true,
			NoDefinitionClick: true,
			NoDefinitionLink:  true,
			ScrollMargin:      -1,
		},
	}
	ctrl.state.OnInput = ctrl.onInput
	ctrl.syncSelectionToState()
	return ctrl
}

// Focus requests keyboard focus on the underlying editor.View element.
func (ctrl *vimEditorController) Focus() {
	if ctrl == nil {
		return
	}
	ctrl.focusPending = true
	if !ctrl.readOnly && ctrl.app != nil {
		ctrl.app.composerHandle.Focus()
	} else {
		ctrl.handle.Focus()
	}
}

func (ctrl *vimEditorController) resetLocalPending() {
	ctrl.awaitChar = false
	ctrl.pendingG = false
	ctrl.pendingTextObj = false
	ctrl.hasCount = false
}

func (ctrl *vimEditorController) isDoubleCtrlCArmed(now time.Time) bool {
	if ctrl == nil || ctrl.ctrlCArmedAt.IsZero() {
		return false
	}
	if now.IsZero() {
		if ctrl.app != nil {
			now = ctrl.app.clockNow()
		} else {
			now = time.Now()
		}
	}
	return now.Sub(ctrl.ctrlCArmedAt) <= composerDoubleCtrlCWindow
}

func (ctrl *vimEditorController) stopDoubleCtrlCTimer() {
	if ctrl == nil {
		return
	}
	ctrl.ctrlCTimerMu.Lock()
	if ctrl.ctrlCExpireTimer != nil {
		ctrl.ctrlCExpireTimer.Stop()
		ctrl.ctrlCExpireTimer = nil
	}
	ctrl.ctrlCTimerMu.Unlock()
}

func (ctrl *vimEditorController) disarmDoubleCtrlC() {
	if ctrl == nil {
		return
	}
	ctrl.stopDoubleCtrlCTimer()
	if ctrl.ctrlCArmedAt.IsZero() {
		return
	}
	ctrl.ctrlCArmedAt = time.Time{}
	if ctrl.app != nil {
		ctrl.app.notifyComposer()
	}
}

func (ctrl *vimEditorController) armDoubleCtrlC(now time.Time) {
	if ctrl == nil {
		return
	}
	if now.IsZero() {
		if ctrl.app != nil {
			now = ctrl.app.clockNow()
		} else {
			now = time.Now()
		}
	}
	ctrl.ctrlCArmedAt = now
	ctrl.stopDoubleCtrlCTimer()
	if ctrl.app != nil && !ctrl.app.headless && ctrl.app.window() != nil {
		app := ctrl.app
		ctrl.ctrlCTimerMu.Lock()
		ctrl.ctrlCExpireTimer = time.AfterFunc(composerDoubleCtrlCWindow+20*time.Millisecond, func() {
			ctrl.ctrlCTimerMu.Lock()
			ctrl.ctrlCExpireTimer = nil
			ctrl.ctrlCTimerMu.Unlock()
			app.postUI(func() {
				if !ctrl.isDoubleCtrlCArmed(app.clockNow()) && !ctrl.ctrlCArmedAt.IsZero() {
					ctrl.ctrlCArmedAt = time.Time{}
					app.notifyComposer()
				}
			})
		})
		ctrl.ctrlCTimerMu.Unlock()
	}
	if ctrl.app != nil {
		ctrl.app.notifyComposer()
	}
}

func (ctrl *vimEditorController) handleComposerCtrlC(now time.Time, ev editor.InputEvent) bool {
	if ctrl == nil || ctrl.app == nil {
		return false
	}
	app := ctrl.app
	ctrl.syncFromEditorInInsert()
	if sel := ui.Untrack(ctrl.state.Selection); sel.Anchor != sel.Head {
		ctrl.disarmDoubleCtrlC()
		return false
	}
	if ev.Repeat {
		return true
	}
	hasContent := ctrl.buf.Text() != "" || app.composerDraft != "" || len(app.composerAttachments) > 0
	if !hasContent {
		ctrl.disarmDoubleCtrlC()
		return true
	}
	if now.IsZero() {
		now = app.clockNow()
	}
	if !ctrl.ctrlCArmedAt.IsZero() && now.Sub(ctrl.ctrlCArmedAt) <= composerDoubleCtrlCWindow {
		ctrl.disarmDoubleCtrlC()
		app.clearComposerInput()
		return true
	}
	ctrl.armDoubleCtrlC(now)
	return true
}

func (ctrl *vimEditorController) hasBufferPending() bool {
	if ctrl == nil || ctrl.buf == nil {
		return false
	}
	return ctrl.awaitChar ||
		ctrl.pendingG ||
		ctrl.pendingTextObj ||
		ctrl.hasCount ||
		ctrl.buf.PendingOp() != "" ||
		ctrl.buf.Visual() != vim.VisualNone
}

func (ctrl *vimEditorController) syncSelectionToState() {
	if ctrl == nil || ctrl.buf == nil {
		return
	}
	var wantAnchor, wantHead int
	if start, end, active := ctrl.buf.VisualSelectionRange(); active {
		anchorByte, headByte := ctrl.buf.Selection()
		if headByte < anchorByte {
			wantAnchor, wantHead = end, start
		} else {
			wantAnchor, wantHead = start, end
		}
	} else {
		cur := ctrl.buf.Cursor()
		wantAnchor, wantHead = cur, cur
	}
	curSel := ui.Untrack(ctrl.state.Selection)
	if curSel.Anchor != wantAnchor || curSel.Head != wantHead {
		ctrl.state.Select(wantAnchor, wantHead)
	}
}

func (ctrl *vimEditorController) syncVimToEditorState() {
	if ctrl == nil || ctrl.buf == nil {
		return
	}
	wantText := ctrl.buf.Text()
	if ctrl.state.Buffer == nil {
		ctrl.state.Buffer = editor.NewBuffer(wantText)
	} else if ctrl.state.Buffer.String() != wantText {
		ctrl.state.Buffer.Set(wantText)
	}
	ctrl.syncSelectionToState()
}

func (ctrl *vimEditorController) syncExternalDraft() {
	if ctrl == nil || ctrl.readOnly || ctrl.app == nil || ctrl.buf == nil {
		return
	}
	draft := ctrl.app.composerDraft
	if draft == ctrl.lastSyncedDraft {
		return
	}
	if draft == ctrl.buf.Text() && ctrl.state.Buffer != nil && draft == ctrl.state.Buffer.String() {
		ctrl.lastSyncedDraft = draft
		return
	}
	ctrl.resetLocalPending()
	ctrl.buf.CancelVisual()
	ctrl.buf.SetText(draft)
	if draft == "" {
		ctrl.buf.SetSelection(0, 0)
	}
	if ctrl.state.Buffer == nil {
		ctrl.state.Buffer = editor.NewBuffer(draft)
	} else if ctrl.state.Buffer.String() != draft {
		ctrl.state.Buffer.Reset(draft)
	}
	ctrl.lastSyncedDraft = draft
	ctrl.syncSelectionToState()
}

// syncFromEditorInInsert reverse-syncs native typing, paste, and CJK IME commits
// from MyGo's editor.State back into *vim.Buffer and app.composerDraft.
func (ctrl *vimEditorController) syncFromEditorInInsert() {
	if ctrl == nil || ctrl.readOnly || ctrl.buf == nil || ctrl.state.Buffer == nil {
		return
	}
	stateText := ctrl.state.Buffer.String()
	cur := ctrl.state.Cursor()
	oldText := ctrl.buf.Text()
	oldCur := ctrl.buf.Cursor()

	if stateText != oldText {
		prefixLen := oldCur
		suffixLen := len(oldText) - oldCur
		switch {
		case oldCur >= 0 && oldCur <= len(oldText) &&
			len(stateText) > len(oldText) &&
			strings.HasPrefix(stateText, oldText[:prefixLen]) &&
			strings.HasSuffix(stateText, oldText[oldCur:]):
			ins := stateText[prefixLen : len(stateText)-suffixLen]
			ctrl.buf.InsertText(ins)
			if ctrl.buf.Cursor() != cur {
				ctrl.buf.SetSelection(cur, cur)
			}

		case oldCur > 0 && oldCur <= len(oldText) &&
			cur >= 0 && cur < oldCur &&
			len(stateText) < len(oldText) &&
			oldText[:cur] == stateText[:cur] &&
			oldText[oldCur:] == stateText[cur:] &&
			utf8.RuneCountInString(oldText[cur:oldCur]) == 1:
			ctrl.buf.Backspace()

		default:
			ctrl.buf.SetText(stateText)
			ctrl.buf.SetSelection(cur, cur)
		}
		if ctrl.app != nil {
			ctrl.app.composerPromptHistory.Reset()
			ctrl.app.composerDraft = ctrl.buf.Text()
			ctrl.lastSyncedDraft = ctrl.app.composerDraft
			ctrl.app.syncCurrentComposerDraftInMemory()
		}
	} else if ui.Untrack(ctrl.state.Selection).Anchor == cur && cur != oldCur {
		ctrl.buf.SetSelection(cur, cur)
	}
}

func (ctrl *vimEditorController) syncPointerSelectionToVim() {
	if ctrl == nil || ctrl.buf == nil {
		return
	}
	sel := ui.Untrack(ctrl.state.Selection)
	if sel.Anchor == sel.Head {
		ctrl.buf.CancelVisual()
		ctrl.buf.SetSelection(sel.Head, sel.Head)
		if !ctrl.readOnly && ctrl.app != nil && ctrl.app.vim.Context() == vim.CtxComposer && ctrl.app.vim.Mode() != vim.ModeInsert {
			ctrl.app.vim.SetMode(vim.ModeNormal)
		}
	} else {
		ctrl.buf.SetSelection(sel.Anchor, sel.Head)
		if ctrl.app != nil {
			if ctrl.readOnly || ctrl.app.vim.Context() == vim.CtxComposer {
				ctrl.app.vim.SetMode(vim.ModeVisual)
			}
		}
	}
}

func (ctrl *vimEditorController) insertLiteral(lit string) {
	if ctrl == nil || ctrl.readOnly || lit == "" || ctrl.buf == nil {
		return
	}
	ctrl.syncFromEditorInInsert()
	ctrl.buf.InsertText(lit)
	if ctrl.app != nil {
		ctrl.app.composerDraft = ctrl.buf.Text()
		ctrl.lastSyncedDraft = ctrl.app.composerDraft
		ctrl.app.vim.SetTokenPrefix(ctrl.buf.TokenPrefixAtCursor())
	}
	ctrl.syncVimToEditorState()
	if ctrl.app != nil {
		ctrl.app.syncCurrentComposerDraftInMemory()
	}
}

func (ctrl *vimEditorController) syncBeforeComposerBuild(spec ThemeSpec, placeholder, label string) {
	if ctrl == nil || ctrl.app == nil {
		return
	}
	app := ctrl.app
	ctrl.syncExternalDraft()

	inComposer := app.vim.Context() == vim.CtxComposer && !app.isComposerInputBlocked()
	ctrl.state.Font = editor.Font{Family: platformChatFont(), Size: chatBodyFontSize}
	ctrl.state.LineHeight = chatComposerLineHeight
	ctrl.state.ReadOnly = ctrl.readOnly || app.isComposerInputBlocked()
	if !app.vimEnabled {
		if !ctrl.state.ReadOnly {
			ctrl.syncFromEditorInInsert()
		}
		app.vim.SetTokenPrefix("")
		app.syncComposerAutocompleteState()
		ctrl.state.Placeholder = placeholder
		ctrl.state.Label = label
		ctrl.state.NoInputMethod = ctrl.state.ReadOnly
		cursorCol := spec.UI.Accent
		if inComposer {
			ctrl.state.CursorShape = editor.CursorBar
		} else {
			ctrl.state.CursorShape = editor.CursorNone
		}
		selCol := spec.UI.Selection
		ctrl.state.Theme = &editor.Theme{
			Background:        spec.ComposerBg,
			Text:              spec.UI.Text,
			Cursor:            cursorCol,
			Selection:         selCol,
			InactiveSelection: selCol.Alpha(0.55),
		}
		ctrl.syncComposerMentionHighlights(spec)
		ctrl.state.Refresh()
		return
	}

	mode := app.vim.Mode()
	if inComposer && mode == vim.ModeInsert {
		ctrl.syncFromEditorInInsert()
		app.vim.SetTokenPrefix(ctrl.buf.TokenPrefixAtCursor())
	} else {
		if ctrl.pointerSelecting {
			ctrl.syncPointerSelectionToVim()
		} else {
			ctrl.syncVimToEditorState()
		}
		if mode != vim.ModeInsert {
			app.vim.SetTokenPrefix("")
		}
	}
	app.syncComposerAutocompleteState()

	ctrl.state.Placeholder = placeholder
	ctrl.state.Label = label
	ctrl.state.NoInputMethod = !(inComposer && mode == vim.ModeInsert && app.vim.InputMethodEnabled())

	cursorCol := spec.FocusNormal
	switch {
	case !inComposer:
		ctrl.state.CursorShape = editor.CursorNone
	case mode == vim.ModeInsert:
		ctrl.state.CursorShape = editor.CursorBar
		cursorCol = spec.StatusInsert
	case mode == vim.ModeOpPending || ctrl.buf.PendingOp() != "":
		ctrl.state.CursorShape = editor.CursorUnderline
		cursorCol = spec.FocusNormal
	case mode == vim.ModeVisual || ctrl.buf.Visual() != vim.VisualNone:
		ctrl.state.CursorShape = editor.CursorBlock
		cursorCol = spec.StatusVisual
	default:
		ctrl.state.CursorShape = editor.CursorBlock
		cursorCol = spec.FocusNormal
	}

	selCol := spec.UI.Selection
	if mode == vim.ModeVisual || ctrl.buf.Visual() != vim.VisualNone {
		selCol = VisualSelectionBg(spec)
	}
	ctrl.state.Theme = &editor.Theme{
		Background:        spec.ComposerBg,
		Text:              spec.UI.Text,
		Cursor:            cursorCol,
		Selection:         selCol,
		InactiveSelection: selCol.Alpha(0.55),
	}
	ctrl.syncComposerMentionHighlights(spec)
	ctrl.state.Refresh()
}

func (ctrl *vimEditorController) syncBeforeTimelineVisualBuild(spec ThemeSpec, msgContent, label string) {
	if ctrl == nil || ctrl.buf == nil {
		return
	}
	if ctrl.buf.Text() != msgContent {
		ctrl.buf.SetText(msgContent)
	}
	if ctrl.pointerSelecting {
		ctrl.syncPointerSelectionToVim()
	} else {
		ctrl.syncVimToEditorState()
	}

	// Keep editor.State.ReadOnly = false so MyGo 1.0's TextInputClient delivers
	// single-character Vim motions (w, iw, y, j, k) to onReadOnlyTimelineInput;
	// read-only immutability is enforced strictly by ctrl.readOnly + *vim.Buffer.
	ctrl.state.Font = editor.Font{Family: platformChatFont(), Size: chatBodyFontSize}
	ctrl.state.LineHeight = chatComposerLineHeight
	ctrl.state.ReadOnly = false
	ctrl.state.FitContent = true
	ctrl.state.NoScrollbars = true
	ctrl.state.NoInputMethod = true
	ctrl.state.Label = label

	cursorCol := spec.StatusVisual
	if ctrl.buf.PendingOp() != "" {
		ctrl.state.CursorShape = editor.CursorUnderline
		cursorCol = spec.FocusNormal
	} else {
		ctrl.state.CursorShape = editor.CursorBlock
	}
	selCol := VisualSelectionBg(spec)
	ctrl.state.Theme = &editor.Theme{
		Background:        spec.UI.Surface,
		Text:              spec.UI.Text,
		Cursor:            cursorCol,
		Selection:         selCol,
		InactiveSelection: selCol,
	}
	ctrl.state.Refresh()
}

func (ctrl *vimEditorController) buildView(key string) ui.Element {
	el := editor.View(&ctrl.state).Key(key)
	if !ctrl.readOnly && ctrl.app != nil {
		el.Ref(&ctrl.app.composerHandle)
		el.ContextMenu(ctrl.composerContextMenu)
	} else {
		el.Ref(&ctrl.handle)
		if ctrl.readOnly {
			el.ContextMenu(ctrl.readOnlyContextMenu)
		}
	}
	if ctrl.focusPending {
		ctrl.focusPending = false
		if ctrl.readOnly || ctrl.app == nil || (!ctrl.app.isComposerInputBlocked() && ctrl.app.vim.Mode() != vim.ModeTerminal && ctrl.app.vim.Mode() != vim.ModeDiffNote) {
			el.Focus()
		}
	}
	return el
}

func (ctrl *vimEditorController) hasReadOnlySelection() bool {
	if ctrl == nil || ctrl.buf == nil || ctrl.buf.Text() == "" {
		return false
	}
	if _, _, ok := ctrl.buf.VisualSelectionRange(); ok {
		return true
	}
	sel := ui.Untrack(ctrl.state.Selection)
	return sel.Anchor != sel.Head
}

func (ctrl *vimEditorController) copyReadOnlySelection() bool {
	if ctrl == nil || ctrl.buf == nil || ctrl.app == nil {
		return false
	}
	app := ctrl.app
	if ctrl.pointerSelecting {
		ctrl.syncPointerSelectionToVim()
		ctrl.pointerSelecting = false
	}
	if ctrl.buf.Visual() != vim.VisualNone {
		res := ctrl.buf.HandleKey("y", 0, app.vim.Preset())
		if res.Yanked != "" {
			app.showToastSuccess(app.msgs().TimelineToastCopiedSelection(utf8.RuneCountInString(res.Yanked)))
			app.timelineCancelVisual()
			return true
		}
	}
	sel := ui.Untrack(ctrl.state.Selection)
	text := ctrl.buf.Text()
	lo, hi := sel.Anchor, sel.Head
	if lo > hi {
		lo, hi = hi, lo
	}
	if lo >= 0 && hi <= len(text) && lo < hi {
		yanked := text[lo:hi]
		app.writeClipboardText(yanked)
		app.showToastSuccess(app.msgs().TimelineToastCopiedSelection(utf8.RuneCountInString(yanked)))
		app.timelineCancelVisual()
		return true
	}
	return false
}

func (ctrl *vimEditorController) selectAllReadOnly() {
	if ctrl == nil || ctrl.buf == nil || ctrl.app == nil {
		return
	}
	text := ctrl.buf.Text()
	if len(text) == 0 {
		return
	}
	ctrl.pointerSelecting = false
	ctrl.resetLocalPending()
	ctrl.buf.CancelVisual()
	ctrl.buf.SetSelection(0, len(text))
	ctrl.syncVimToEditorState()
	ctrl.app.vim.SetContext(vim.CtxTimeline)
	ctrl.app.vim.SetMode(vim.ModeVisual)
	ctrl.state.Refresh()
	ctrl.app.notifyVim()
	ctrl.app.notifyTimeline()
}

// readOnlyContextMenu replaces MyGo editor's default context menu in Timeline Visual
// mode so no mutating action (Cut, Paste, Toggle Comment, Transform) can ever run.
func (ctrl *vimEditorController) readOnlyContextMenu(m *ui.Menu) {
	if ctrl == nil || m == nil {
		return
	}
	copyLabel := "Copy"
	selectAllLabel := "Select All"
	if ctrl.app != nil {
		copyLabel = ctrl.app.msgs().CopyLabel()
		selectAllLabel = ctrl.app.msgs().SelectAllLabel()
	}
	hasText := ctrl.buf != nil && ctrl.buf.Text() != ""
	m.Item(copyLabel).Shortcut(ui.Cmd, ui.KeyC).Disabled(!ctrl.hasReadOnlySelection()).OnClick(func() {
		ctrl.copyReadOnlySelection()
	})
	m.Item(selectAllLabel).Shortcut(ui.Cmd, ui.KeyA).Disabled(!hasText).OnClick(func() {
		ctrl.selectAllReadOnly()
	})
}

func (ctrl *vimEditorController) composerContextMenu(m *ui.Menu) {
	if ctrl == nil || m == nil || ctrl.app == nil {
		return
	}
	app := ctrl.app
	msgs := app.msgs()
	blocked := app.isComposerInputBlocked()
	sel := ui.Untrack(ctrl.state.Selection)
	hasSelection := sel.Anchor != sel.Head || (ctrl.buf != nil && ctrl.buf.Visual() != vim.VisualNone)
	hasText := (ctrl.state.Buffer != nil && ctrl.state.Buffer.Len() > 0) || (ctrl.buf != nil && ctrl.buf.Text() != "")

	m.Item(msgs.CutLabel()).Shortcut(ui.Cmd, ui.KeyX).Disabled(blocked || !hasSelection).OnClick(func() {
		if app.isComposerInputBlocked() {
			return
		}
		if app.vimEnabled && app.vim.Mode() != vim.ModeInsert {
			ctrl.syncVimToEditorState()
		}
		ctrl.state.Run(editor.Cut)
		if ctrl.buf != nil && ctrl.buf.Visual() != vim.VisualNone {
			ctrl.buf.CancelVisual()
			if app.vimEnabled {
				app.vim.SetMode(vim.ModeNormal)
			}
		}
		ctrl.syncFromEditorInInsert()
		app.syncComposerAutocompleteState()
		app.notifyVim()
		app.notifyComposer()
	})
	m.Item(msgs.CopyLabel()).Shortcut(ui.Cmd, ui.KeyC).Disabled(!hasSelection).OnClick(func() {
		if app.vimEnabled && app.vim.Mode() != vim.ModeInsert {
			ctrl.syncVimToEditorState()
		}
		ctrl.state.Run(editor.Copy)
	})
	m.Item(msgs.PasteLabel()).Shortcut(ui.Cmd, ui.KeyV).Disabled(blocked).OnClick(func() {
		if app.isComposerInputBlocked() {
			return
		}
		if !app.tryDirectPasteAttachmentsIntoComposer() {
			if app.vimEnabled && app.vim.Mode() != vim.ModeInsert {
				app.enterComposerInsert("i")
			}
			ctrl.state.Run(editor.Paste)
			ctrl.syncFromEditorInInsert()
			app.syncComposerAutocompleteState()
		}
		app.notifyVim()
		app.notifyComposer()
		app.notifyOverlay()
	})
	m.Separator()
	m.Item(msgs.SelectAllLabel()).Shortcut(ui.Cmd, ui.KeyA).Disabled(!hasText).OnClick(func() {
		ctrl.state.Run(editor.SelectAll)
		if app.vimEnabled && app.vim.Mode() != vim.ModeInsert {
			ctrl.syncPointerSelectionToVim()
		}
		app.notifyVim()
		app.notifyComposer()
	})
}

func resolveEventChord(eng *vim.Engine, ev vim.KeyEvent) vim.KeyChord {
	rawKey := ev.LogicalKey
	shift := ev.Shift
	if eng != nil && eng.MatchMode() == vim.MatchPhysical && ev.PhysicalKey != "" {
		normPhys := normalizePhysicalScanForChord(ev.PhysicalKey)
		if shift && !ev.Ctrl && !ev.Alt && !ev.Cmd {
			if shiftedSym, ok := shiftSymbolForChord(normPhys); ok {
				rawKey = shiftedSym
				shift = false
			} else {
				rawKey = normPhys
			}
		} else {
			rawKey = normPhys
		}
	} else if rawKey == "" {
		rawKey = ev.PhysicalKey
	}
	return vim.NormalizeKeyWithCtrl(rawKey, shift, ev.Ctrl, ev.Alt, ev.Cmd)
}

func normalizePhysicalScanForChord(phys string) string {
	if len(phys) == 4 && strings.HasPrefix(phys, "Key") && phys[3] >= 'A' && phys[3] <= 'Z' {
		return strings.ToLower(phys[3:])
	}
	if len(phys) == 6 && strings.HasPrefix(phys, "Digit") && phys[5] >= '0' && phys[5] <= '9' {
		return phys[5:]
	}
	switch phys {
	case "Comma":
		return ","
	case "Period":
		return "."
	case "Slash":
		return "/"
	case "Semicolon":
		return ";"
	case "Quote":
		return "'"
	case "BracketLeft":
		return "["
	case "BracketRight":
		return "]"
	case "Backslash":
		return "\\"
	case "Minus":
		return "-"
	case "Equal":
		return "="
	case "Backquote":
		return "`"
	case "ArrowUp":
		return "Up"
	case "ArrowDown":
		return "Down"
	case "ArrowLeft":
		return "Left"
	case "ArrowRight":
		return "Right"
	default:
		return phys
	}
}

func shiftSymbolForChord(normKey string) (string, bool) {
	switch normKey {
	case "1":
		return "!", true
	case "2":
		return "@", true
	case "3":
		return "#", true
	case "4":
		return "$", true
	case "5":
		return "%", true
	case "6":
		return "^", true
	case "7":
		return "&", true
	case "8":
		return "*", true
	case "9":
		return "(", true
	case "0":
		return ")", true
	case ";":
		return ":", true
	case "/":
		return "?", true
	case "[":
		return "{", true
	case "]":
		return "}", true
	case "-":
		return "_", true
	case "=":
		return "+", true
	case ",":
		return "<", true
	case ".":
		return ">", true
	case "'":
		return "\"", true
	case "`":
		return "~", true
	case "\\":
		return "|", true
	default:
		return "", false
	}
}

func (ctrl *vimEditorController) updateLocalPendingBeforeHandleKey(chord string, preset vim.Preset) {
	if ctrl.awaitChar {
		ctrl.awaitChar = false
		ctrl.hasCount = false
		return
	}
	if chord == "<Esc>" || chord == "<C-[>" {
		ctrl.resetLocalPending()
		return
	}
	if !ctrl.pendingG && !ctrl.pendingTextObj {
		if len(chord) == 1 && chord[0] >= '1' && chord[0] <= '9' {
			ctrl.hasCount = true
			return
		}
		if chord == "0" && ctrl.hasCount {
			return
		}
	}
	if ctrl.pendingTextObj {
		ctrl.pendingTextObj = false
		ctrl.hasCount = false
		return
	}
	if ctrl.pendingG {
		ctrl.pendingG = false
		ctrl.hasCount = false
		return
	}
	if ctrl.buf.PendingOp() != "" {
		switch chord {
		case "i", "a":
			ctrl.pendingTextObj = true
		case "g":
			ctrl.pendingG = true
		case "f", "F", "t", "T":
			ctrl.awaitChar = true
		default:
			ctrl.hasCount = false
		}
		return
	}
	if ctrl.buf.Visual() != vim.VisualNone {
		switch {
		case chord == "a" || (chord == "i" && preset != vim.PresetColemakNEUI):
			ctrl.pendingTextObj = true
		case chord == "g":
			ctrl.pendingG = true
		case chord == "f" || chord == "F" || chord == "t" || chord == "T":
			ctrl.awaitChar = true
		default:
			ctrl.hasCount = false
		}
		return
	}
	switch chord {
	case "g":
		ctrl.pendingG = true
	case "f", "F", "t", "T":
		ctrl.awaitChar = true
	case "r":
		if !ctrl.readOnly {
			ctrl.awaitChar = true
		}
	default:
		ctrl.hasCount = false
	}
}

func (ctrl *vimEditorController) onInput(ev editor.InputEvent) bool {
	if ctrl == nil || ctrl.app == nil || ctrl.buf == nil {
		return false
	}
	app := ctrl.app
	now := ev.Time
	if now.IsZero() {
		now = app.clockNow()
	}

	if app.isStrictModalOpen() || app.settingsOpen || app.pickerOpen.Peek() || app.commandOpen || app.remoteModalOpen.Peek() || app.archivedModalOpen.Peek() || app.isFlashActive() || app.IsPeekOverlayOpen() {
		if ev.Kind == editor.InputText || ev.Kind == editor.InputCommand {
			return true
		}
		return false
	}

	if !ctrl.readOnly && app.hasComposerNonModalPopoverOpen() {
		switch ev.Kind {
		case editor.InputPointerDown:
			if ev.Button != 0 {
				return false
			}
			ctrl.state.ReadOnly = false
		case editor.InputPointerMove, editor.InputPointerUp, editor.InputScroll:
			return false
		case editor.InputKeyDown:
			if ev.Key == ui.KeyEscape && ev.Mods == 0 {
				return app.handleComposerNonModalPopoverEscape()
			}
			if ev.Key == ui.KeyTab && (ev.Mods == 0 || ev.Mods == ui.Shift) {
				return false
			}
			return true
		default:
			return true
		}
	}

	if ctrl.readOnly {
		handled := ctrl.onReadOnlyTimelineInput(now, ev)
		if handled || ev.Kind == editor.InputPointerDown || ev.Kind == editor.InputPointerUp {
			app.notifyVim()
			app.notifyTimeline()
		}
		return handled
	}
	handled := ctrl.onComposerInput(now, ev)
	if handled || ev.Kind == editor.InputPointerDown || ev.Kind == editor.InputPointerUp {
		app.notifyVim()
		app.notifyComposer()
		app.notifyOverlay()
	}
	return handled
}

func (ctrl *vimEditorController) onReadOnlyTimelineInput(now time.Time, ev editor.InputEvent) bool {
	app := ctrl.app

	switch ev.Kind {
	case editor.InputPointerDown:
		if ev.Button == 0 {
			ctrl.pointerSelecting = true
			app.vim.SetContext(vim.CtxTimeline)
		}
		return false

	case editor.InputPointerMove:
		return false

	case editor.InputPointerUp:
		if ctrl.pointerSelecting {
			ctrl.syncPointerSelectionToVim()
			ctrl.pointerSelecting = false
		}
		return false

	case editor.InputScroll:
		return false

	case editor.InputCommand:
		switch ev.Text {
		case "copy":
			_ = ctrl.copyReadOnlySelection()
		case "selectAll":
			ctrl.selectAllReadOnly()
		}
		// Block all mutating commands (paste, cut, undo, redo, delete) in read-only timeline visual mode.
		return true

	case editor.InputKeyDown:
		app.recordUserTyping(now)
		if !ctrl.hasBufferPending() && app.vim.PendingSeq() == "" && isPrimaryPasteKeyEvent(ev.Key, ev.Mods) {
			if app.tryDirectPasteAttachmentsIntoComposer() {
				return true
			}
		}
		evKey, ok := app.buildVimKeyEventFromKeyDown(now, editorToUIInput(ev))
		if !ok {
			// Consume unrecognized / printable-keydown events so editor.dispatch can
			// never mutate the buffer while ctrl.state.ReadOnly == false; printable
			// characters still arrive via subsequent InputText (TextInputClient).
			return true
		}
		if ev.Key == ui.KeySpace && ev.Mods == 0 {
			ctrl.dropNextSpaceText = true
		}
		chord := resolveEventChord(app.vim, evKey)
		if chord == "<Cmd-c>" || chord == "<C-c>" {
			_ = ctrl.copyReadOnlySelection()
			return true
		}
		if chord == "<Cmd-a>" || chord == "<C-a>" {
			ctrl.selectAllReadOnly()
			return true
		}
		_ = ctrl.feedReadOnlyChord(string(chord))
		return true

	case editor.InputText:
		if ev.Text == "" {
			return true
		}
		phys, shift := app.consumeRecentPhysicalScan(now, editorToUIInput(ev))
		for i, r := range ev.Text {
			if i == 0 && r == ' ' && ctrl.dropNextSpaceText {
				ctrl.dropNextSpaceText = false
				continue
			}
			ctrl.dropNextSpaceText = false
			logical := string(r)
			if r == ' ' {
				logical = "Space"
			}
			var chord vim.KeyChord
			if i == 0 && app.vim.MatchMode() == vim.MatchPhysical && phys != "" {
				chord = resolveEventChord(app.vim, vim.KeyEvent{
					LogicalKey:  logical,
					PhysicalKey: phys,
					Shift:       shift,
				})
			} else if r == ' ' {
				chord = "<Space>"
			} else {
				chord = vim.KeyChord(r)
			}
			_ = ctrl.feedReadOnlyChord(string(chord))
		}
		return true
	}
	return true
}

func (ctrl *vimEditorController) feedReadOnlyChord(chord string) bool {
	app := ctrl.app
	if chord == "" {
		return false
	}
	if !ctrl.awaitChar && (chord == "<Esc>" || chord == "<C-[>") {
		ctrl.resetLocalPending()
		app.timelineCancelVisual()
		return true
	}
	if !ctrl.awaitChar && chord == "<Backspace>" {
		chord = "<Left>"
	}
	preset := app.vim.Preset()
	ctrl.updateLocalPendingBeforeHandleKey(chord, preset)
	res := ctrl.buf.HandleKey(chord, 0, preset)
	if res.Yanked != "" {
		app.showToastSuccess(app.msgs().TimelineToastCopiedSelection(utf8.RuneCountInString(res.Yanked)))
		app.timelineCancelVisual()
		return true
	}
	ctrl.syncVimToEditorState()
	switch {
	case ctrl.buf.PendingOp() != "":
		app.vim.SetMode(vim.ModeOpPending)
	case ctrl.buf.Visual() != vim.VisualNone:
		app.vim.SetMode(vim.ModeVisual)
	default:
		app.vim.SetMode(vim.ModeNormal)
	}
	return true
}

func (ctrl *vimEditorController) onComposerInput(now time.Time, ev editor.InputEvent) bool {
	app := ctrl.app
	if !app.vimEnabled {
		return ctrl.onComposerStandardInput(now, ev)
	}

	switch ev.Kind {
	case editor.InputPointerDown:
		ctrl.disarmDoubleCtrlC()
		app.composerPromptHistory.MarkCursorMoved()
		if ev.Button == 0 {
			targetID := "composer"
			if th := app.activeThread(); th != nil {
				targetID = th.ID
			}
			app.vim.SetActiveTarget(targetID)
			if app.imeMode == "always_off" {
				app.vim.SetSessionIME(targetID, false)
			}

			if app.vim.Context() != vim.CtxComposer {
				// Clicking Composer from outside (e.g. Timeline NORMAL) enters Composer INSERT
				// to match intuitive mouse UX while placing caret at clicked location.
				if app.timelineVisualMsgIdx >= 0 {
					app.timelineVisualMsgIdx = -1
					app.timelineVisualCtrl = nil
				}
				if app.timelineSearchOpen {
					app.closeTimelineSearch(true)
				}
				app.dismissAllTransientOverlays(true)
				ctrl.resetLocalPending()
				ctrl.buf.ApplyInsertEntry("i")
				app.vim.SetContext(vim.CtxComposer)
				app.vim.SetMode(vim.ModeInsert)
				app.resetComposerAutocompleteForContextSwitch()
				ctrl.state.CursorShape = editor.CursorBar
				ctrl.state.NoInputMethod = !app.vim.InputMethodEnabled()
				ctrl.state.Refresh()
				return false
			}

			// Already in CtxComposer: if in ModeNormal/ModeVisual, single-click moves cursor
			// while staying in Composer NORMAL; double-clicking anywhere enters INSERT.
			if app.vim.Mode() != vim.ModeInsert {
				if ev.Clicks >= 2 {
					ctrl.pointerSelecting = false
					ctrl.syncPointerSelectionToVim()
					app.enterComposerInsert("i")
					return false
				}
				ctrl.pointerSelecting = true
				return false
			}
		}
		return false

	case editor.InputPointerMove:
		return false

	case editor.InputPointerUp:
		if ctrl.pointerSelecting {
			ctrl.pointerSelecting = false
		}
		return false

	case editor.InputScroll:
		return false
	}

	if app.vim.Mode() == vim.ModeInsert {
		return ctrl.onComposerInsertInput(now, ev)
	}
	return ctrl.onComposerModalInput(now, ev)
}

func (ctrl *vimEditorController) onComposerStandardInput(now time.Time, ev editor.InputEvent) bool {
	app := ctrl.app

	switch ev.Kind {
	case editor.InputPointerDown:
		ctrl.disarmDoubleCtrlC()
		app.composerPromptHistory.MarkCursorMoved()
		if ev.Button == 0 {
			app.closeComposerNonModalPopovers()
			if app.timelineSearchOpen {
				app.timelineSearchOpen = false
				app.timelineSearchFocusPending = false
				app.timelineSearchWasFocused = false
			}
			app.vim.SetContext(vim.CtxComposer)
			app.vim.SetMode(vim.ModeInsert)
			ctrl.state.ReadOnly = false
			ctrl.state.CursorShape = editor.CursorBar
			ctrl.state.NoInputMethod = false
			ctrl.state.Refresh()
		}
		return false

	case editor.InputPointerMove, editor.InputPointerUp, editor.InputScroll:
		return false

	case editor.InputCommand:
		app.recordUserTyping(now)
		switch ev.Text {
		case "paste", "pasteAndMatchStyle", "cut", "undo", "redo", "deleteBackward", "deleteForward":
			app.composerPromptHistory.Reset()
		}
		if ev.Text == "paste" || ev.Text == "pasteAndMatchStyle" {
			if app.tryDirectPasteAttachmentsIntoComposer() {
				return true
			}
		}
		return false

	case editor.InputKeyDown:
		app.recordUserTyping(now)
		if isComposerCtrlCKeyEvent(ev) {
			return ctrl.handleComposerCtrlC(now, ev)
		}
		if uiKeyName(ev.Key) != "" {
			ctrl.disarmDoubleCtrlC()
		}
		if ev.Key != ui.KeyTab && (app.vim.Context() != vim.CtxComposer || app.vim.Mode() != vim.ModeInsert) {
			app.vim.SetContext(vim.CtxComposer)
			app.vim.SetMode(vim.ModeInsert)
			ctrl.state.CursorShape = editor.CursorBar
			ctrl.state.NoInputMethod = false
			ctrl.state.Refresh()
		}
		if app.vim.Context() == vim.CtxComposer && app.vim.Mode() == vim.ModeInsert {
			ctrl.syncFromEditorInInsert()
			app.syncComposerAutocompleteState()
			if app.handleComposerAutocompleteKey(editorToUIInput(ev)) {
				return true
			}
			if (ev.Key == ui.KeyUp || ev.Key == ui.KeyDown) && ev.Mods == 0 {
				if ctrl.handleComposerPromptHistoryKey(ev) {
					ctrl.disarmDoubleCtrlC()
					return true
				}
			}
		}
		if isPrimaryPasteKeyEvent(ev.Key, ev.Mods) {
			app.composerPromptHistory.Reset()
			if app.tryDirectPasteAttachmentsIntoComposer() {
				return true
			}
			return false
		}
		shift, ctrlMod, altMod, cmdMod := splitPlatformMods(ev.Mods)
		hasPrimaryMod := cmdMod || ctrlMod
		if ev.Key == ui.KeyEnter {
			if (shift && hasPrimaryMod && !altMod) || (altMod && !shift && !hasPrimaryMod) {
				ctrl.syncFromEditorInInsert()
				app.queuePrompt()
				return true
			}
			if hasPrimaryMod && !shift && !altMod {
				ctrl.syncFromEditorInInsert()
				app.steerPrompt()
				return true
			}
			if shift && !hasPrimaryMod && !altMod {
				app.composerPromptHistory.Reset()
				app.insertComposerNewline()
				return true
			}
			if !shift && !hasPrimaryMod && !altMod {
				ctrl.syncFromEditorInInsert()
				app.submitPrompt()
				return true
			}
		}
		if ev.Key == ui.KeyBackspace && shift && hasPrimaryMod && !altMod {
			for _, eb := range app.vim.EffectiveBindings() {
				if eb.ActionID == vim.ActionSessionDelete && eb.Sequence == "<Cmd-S-Backspace>" {
					ctrl.syncFromEditorInInsert()
					if err := app.vim.Registry().Execute(eb.ActionID, eb.Args); err != nil {
						app.showToastError(err.Error())
					}
					return true
				}
			}
		}
		if ev.Key == ui.KeyEscape && ev.Mods == 0 {
			if app.hasComposerNonModalPopoverOpen() {
				return app.handleComposerNonModalPopoverEscape()
			}
			if sel := ctrl.state.Selection(); sel.Anchor != sel.Head {
				ctrl.state.Select(sel.Head, sel.Head)
				return true
			}
			return true
		}
		ctrl.noteComposerHistoryKeyDown(ev)
		return false

	case editor.InputText:
		app.recordUserTyping(now)
		ctrl.disarmDoubleCtrlC()
		if ev.Text != "" {
			app.composerPromptHistory.Reset()
		}
		if app.vim.Context() != vim.CtxComposer || app.vim.Mode() != vim.ModeInsert {
			app.vim.SetContext(vim.CtxComposer)
			app.vim.SetMode(vim.ModeInsert)
			ctrl.state.CursorShape = editor.CursorBar
			ctrl.state.NoInputMethod = false
			ctrl.state.Refresh()
		}
		return false
	}

	return false
}

func (ctrl *vimEditorController) onComposerInsertInput(now time.Time, ev editor.InputEvent) bool {
	app := ctrl.app
	app.vim.SetContext(vim.CtxComposer)
	ctrl.syncFromEditorInInsert()
	app.vim.SetTokenPrefix(ctrl.buf.TokenPrefixAtCursor())
	app.syncComposerAutocompleteState()

	switch ev.Kind {
	case editor.InputCommand:
		app.recordUserTyping(now)
		switch ev.Text {
		case "paste", "pasteAndMatchStyle", "cut", "undo", "redo", "deleteBackward", "deleteForward":
			app.composerPromptHistory.Reset()
		}
		if ev.Text == "paste" || ev.Text == "pasteAndMatchStyle" {
			if app.tryDirectPasteAttachmentsIntoComposer() {
				return true
			}
		}
		return false

	case editor.InputKeyDown:
		app.recordUserTyping(now)
		if app.handleComposerAutocompleteKey(editorToUIInput(ev)) {
			ctrl.disarmDoubleCtrlC()
			return true
		}
		// Let plain unbound Space arrive via InputText so OS keyboard spacing stays natural.
		if ev.Key == ui.KeySpace && ev.Mods == 0 {
			ctrl.disarmDoubleCtrlC()
			if !app.vim.HasActiveBinding("<Space>") && app.vim.PendingSeq() == "" {
				app.recordKeyDownScan(now, editorToUIInput(ev))
				return false
			}
			ctrl.dropNextSpaceText = true
		}

		evKey, ok := app.buildVimKeyEventFromKeyDown(now, editorToUIInput(ev))
		if !ok {
			if (ev.Key == ui.KeyUp || ev.Key == ui.KeyDown) && ev.Mods == 0 {
				if ctrl.handleComposerPromptHistoryKey(ev) {
					ctrl.disarmDoubleCtrlC()
					return true
				}
			}
			if uiKeyName(ev.Key) != "" {
				ctrl.disarmDoubleCtrlC()
			}
			ctrl.noteComposerHistoryKeyDown(ev)
			return false
		}

		lenBefore := len(ctrl.buf.Text())
		act, handled := app.vim.DispatchEvent(now, evKey)
		if lit := app.vim.DrainAbortedInsertLiterals(); lit != "" {
			app.composerPromptHistory.Reset()
			ctrl.insertLiteral(lit)
		}

		if handled {
			ctrl.disarmDoubleCtrlC()
			if app.vim.PendingSeq() != "" {
				app.scheduleTimeoutWakeup(now)
				return true
			}
			app.cancelTimeoutTimer()
			app.surfaceVimLastError()
			switch act {
			case vim.ActionModeNormal:
				app.enterComposerNormal()
				return true

			case vim.ActionComposerSubmit, vim.ActionComposerQueue, vim.ActionComposerSteer:
				app.syncComposerFromDraft()
				return true

			case vim.ActionComposerNewline:
				app.composerPromptHistory.Reset()
				if len(ctrl.buf.Text()) == lenBefore {
					app.insertComposerNewline()
				}
				return true

			default:
				ctrl.state.NoInputMethod = !app.vim.InputMethodEnabled()
				ctrl.state.Refresh()
				return true
			}
		}

		if (ev.Key == ui.KeyUp || ev.Key == ui.KeyDown) && ev.Mods == 0 {
			if ctrl.handleComposerPromptHistoryKey(ev) {
				ctrl.disarmDoubleCtrlC()
				return true
			}
		}

		if isComposerCtrlCKeyEvent(ev) {
			return ctrl.handleComposerCtrlC(now, ev)
		}
		if uiKeyName(ev.Key) != "" {
			ctrl.disarmDoubleCtrlC()
		}

		if isPrimaryPasteKeyEvent(ev.Key, ev.Mods) {
			app.composerPromptHistory.Reset()
			if app.tryDirectPasteAttachmentsIntoComposer() {
				return true
			}
			return false
		}

		// Standard Vim Insert-mode convenience deletions (<C-w>, <C-u>) when unbound in Engine.
		shift, ctrlMod, altMod, cmdMod := splitPlatformMods(ev.Mods)
		if ctrlMod && !shift && !altMod && !cmdMod {
			switch ev.Key {
			case ui.KeyW:
				if ctrl.buf.DeleteWordBack() {
					app.composerPromptHistory.Reset()
					app.composerDraft = ctrl.buf.Text()
					ctrl.lastSyncedDraft = app.composerDraft
					app.vim.SetTokenPrefix(ctrl.buf.TokenPrefixAtCursor())
					app.syncComposerAutocompleteState()
					ctrl.syncVimToEditorState()
					app.syncCurrentComposerDraftInMemory()
				}
				return true
			case ui.KeyU:
				if ctrl.buf.DeleteToLineStart() {
					app.composerPromptHistory.Reset()
					app.composerDraft = ctrl.buf.Text()
					ctrl.lastSyncedDraft = app.composerDraft
					app.vim.SetTokenPrefix(ctrl.buf.TokenPrefixAtCursor())
					app.syncComposerAutocompleteState()
					ctrl.syncVimToEditorState()
					app.syncCurrentComposerDraftInMemory()
				}
				return true
			}
		}
		ctrl.noteComposerHistoryKeyDown(ev)
		return false

	case editor.InputText:
		app.recordUserTyping(now)
		ctrl.disarmDoubleCtrlC()
		if ev.Text == "" {
			return false
		}
		app.composerPromptHistory.Reset()
		if ctrl.dropNextSpaceText && ev.Text == " " {
			ctrl.dropNextSpaceText = false
			return true
		}
		ctrl.dropNextSpaceText = false

		needsModalScan := app.vim.PendingSeq() != ""
		if !needsModalScan {
			for _, r := range ev.Text {
				ch := vim.KeyChord(r)
				if r == ' ' {
					ch = "<Space>"
				}
				if app.vim.HasActiveBinding(ch) {
					needsModalScan = true
					break
				}
			}
		}
		if !needsModalScan {
			return false
		}

		for byteIdx, r := range ev.Text {
			var chord vim.KeyChord
			if r == ' ' {
				chord = "<Space>"
			} else {
				chord = vim.KeyChord(r)
			}
			if app.vim.Mode() != vim.ModeInsert {
				_ = ctrl.feedComposerModalChord(now, chord, nil)
				continue
			}
			if app.vim.PendingSeq() == "" && !app.vim.HasActiveBinding(chord) {
				ctrl.insertLiteral(string(r))
				continue
			}
			lenBefore := len(ctrl.buf.Text())
			act, handled := app.vim.Dispatch(now, chord)
			if lit := app.vim.DrainAbortedInsertLiterals(); lit != "" {
				ctrl.insertLiteral(lit)
			}
			if app.vim.PendingSeq() != "" {
				if byteIdx+utf8.RuneLen(r) >= len(ev.Text) {
					app.scheduleTimeoutWakeup(now)
				}
				continue
			}
			app.cancelTimeoutTimer()
			if handled {
				app.surfaceVimLastError()
				switch act {
				case vim.ActionModeNormal:
					app.enterComposerNormal()
				case vim.ActionComposerSubmit, vim.ActionComposerQueue, vim.ActionComposerSteer:
					app.syncComposerFromDraft()
				case vim.ActionComposerNewline:
					if len(ctrl.buf.Text()) == lenBefore {
						app.insertComposerNewline()
					}
				default:
					ctrl.state.NoInputMethod = !app.vim.InputMethodEnabled()
					ctrl.state.Refresh()
				}
			}
		}
		return true
	}

	return false
}

func (ctrl *vimEditorController) onComposerModalInput(now time.Time, ev editor.InputEvent) bool {
	app := ctrl.app
	app.vim.SetContext(vim.CtxComposer)
	ctrl.disarmDoubleCtrlC()

	switch ev.Kind {
	case editor.InputCommand:
		app.recordUserTyping(now)
		switch ev.Text {
		case "copy":
			if ctrl.buf.Visual() != vim.VisualNone {
				_ = ctrl.feedComposerModalChord(now, "y", nil)
			}
			return true
		case "paste", "pasteAndMatchStyle":
			if app.tryDirectPasteAttachmentsIntoComposer() {
				return true
			}
			_ = ctrl.feedComposerModalChord(now, "p", nil)
			return true
		case "undo":
			if ctrl.buf.Undo() {
				app.composerDraft = ctrl.buf.Text()
				ctrl.lastSyncedDraft = app.composerDraft
				ctrl.syncVimToEditorState()
				app.syncCurrentComposerDraftInMemory()
			}
			return true
		case "redo":
			if ctrl.buf.Redo() {
				app.composerDraft = ctrl.buf.Text()
				ctrl.lastSyncedDraft = app.composerDraft
				ctrl.syncVimToEditorState()
				app.syncCurrentComposerDraftInMemory()
			}
			return true
		default:
			return true
		}

	case editor.InputKeyDown:
		app.recordUserTyping(now)
		if !ctrl.hasBufferPending() && app.vim.PendingSeq() == "" && isPrimaryPasteKeyEvent(ev.Key, ev.Mods) {
			if app.tryDirectPasteAttachmentsIntoComposer() {
				return true
			}
		}
		evKey, ok := app.buildVimKeyEventFromKeyDown(now, editorToUIInput(ev))
		if !ok {
			return false
		}
		if ev.Key == ui.KeySpace && ev.Mods == 0 {
			ctrl.dropNextSpaceText = true
		}
		chord := resolveEventChord(app.vim, evKey)
		return ctrl.feedComposerModalChord(now, chord, &evKey)

	case editor.InputText:
		app.recordUserTyping(now)
		if ev.Text == "" {
			return true
		}
		phys, shift := app.consumeRecentPhysicalScan(now, editorToUIInput(ev))
		for i, r := range ev.Text {
			if i == 0 && r == ' ' && ctrl.dropNextSpaceText {
				ctrl.dropNextSpaceText = false
				continue
			}
			ctrl.dropNextSpaceText = false
			logical := string(r)
			if r == ' ' {
				logical = "Space"
			}
			var evPtr *vim.KeyEvent
			var chord vim.KeyChord
			if i == 0 && phys != "" {
				ke := vim.KeyEvent{
					LogicalKey:  logical,
					PhysicalKey: phys,
					Shift:       shift,
				}
				evPtr = &ke
				chord = resolveEventChord(app.vim, ke)
			} else if r == ' ' {
				chord = "<Space>"
			} else {
				chord = vim.KeyChord(r)
			}
			_ = ctrl.feedComposerModalChord(now, chord, evPtr)
		}
		return true
	}

	return false
}

func isComposerEngineChord(eng *vim.Engine, chord vim.KeyChord) bool {
	s := string(chord)
	if s == "" {
		return false
	}
	if s == "<Enter>" || s == ":" {
		return true
	}
	if eng != nil && eng.Preset() == vim.PresetColemakNEUI && s == ";" {
		return true
	}
	if eng != nil && s == eng.Leader() {
		return true
	}
	if strings.HasPrefix(s, "<Cmd-") || strings.HasPrefix(s, "<A-") {
		return true
	}
	if strings.HasPrefix(s, "<C-") && s != "<C-r>" && s != "<C-[>" {
		return true
	}
	return false
}

func (ctrl *vimEditorController) feedComposerModalChord(now time.Time, chord vim.KeyChord, evOpt *vim.KeyEvent) bool {
	app := ctrl.app
	s := string(chord)
	if s == "" {
		return true
	}

	// 1. If *vim.Buffer is mid-command (awaiting f/F/t/T/r target, pendingOp, g, text object, or Visual),
	// *vim.Buffer takes strict priority.
	if ctrl.hasBufferPending() {
		if !ctrl.awaitChar && (s == "<Esc>" || s == "<C-[>") {
			ctrl.resetLocalPending()
			_ = ctrl.buf.HandleKey("<Esc>", 0, app.vim.Preset())
			app.vim.ClearPending()
			app.cancelTimeoutTimer()
			app.cancelWhichKeyTimer()
			app.forceWhichKey = false
			app.vim.SetContext(vim.CtxComposer)
			app.vim.SetMode(vim.ModeNormal)
			ctrl.state.CursorShape = editor.CursorBlock
			ctrl.state.NoInputMethod = true
			ctrl.syncVimToEditorState()
			ctrl.state.Refresh()
			return true
		}
		if !ctrl.awaitChar && s == "<Backspace>" {
			s = "<Left>"
		}
		ctrl.applyBufferKeyInComposer(s)
		return true
	}

	// 2. Hard invariant: bare <Esc> / <C-[> in CtxComposer ModeNormal clears pending state
	// and ALWAYS stays in CtxComposer + ModeNormal (never jumps back to Timeline!).
	if s == "<Esc>" || s == "<C-[>" {
		ctrl.resetLocalPending()
		app.vim.ClearPending()
		app.cancelTimeoutTimer()
		app.cancelWhichKeyTimer()
		app.forceWhichKey = false
		app.vim.SetContext(vim.CtxComposer)
		app.vim.SetMode(vim.ModeNormal)
		ctrl.state.CursorShape = editor.CursorBlock
		ctrl.state.NoInputMethod = true
		ctrl.syncVimToEditorState()
		ctrl.state.Refresh()
		return true
	}

	// 3. Window/global multi-key sequences (<Leader>*, <C-w>*, <Cmd-*>, ':', '<Enter>').
	if app.vim.PendingSeq() != "" || isComposerEngineChord(app.vim, chord) {
		var act string
		var handled bool
		if evOpt != nil {
			act, handled = app.vim.DispatchEvent(now, *evOpt)
		} else {
			act, handled = app.vim.Dispatch(now, chord)
		}
		if app.vim.PendingSeq() != "" {
			app.scheduleWhichKeyWakeup()
			app.scheduleTimeoutWakeup(now)
			return true
		}
		app.cancelWhichKeyTimer()
		app.cancelTimeoutTimer()
		app.forceWhichKey = false

		if handled {
			app.surfaceVimLastError()
			if act == vim.ActionComposerSubmit || act == vim.ActionComposerQueue || act == vim.ActionComposerSteer {
				app.syncComposerFromDraft()
			}
			return true
		}
		return true
	}

	// 4. All buffer motions, operators, counts, undo/redo, dot-repeat, and i/a/I/A/o/O insert entries.
	if s == "<Backspace>" {
		s = "<Left>"
	}
	ctrl.applyBufferKeyInComposer(s)
	return true
}

func (ctrl *vimEditorController) applyBufferKeyInComposer(chord string) {
	app := ctrl.app
	preset := app.vim.Preset()
	ctrl.updateLocalPendingBeforeHandleKey(chord, preset)
	res := ctrl.buf.HandleKey(chord, 0, preset)

	app.composerDraft = ctrl.buf.Text()
	ctrl.lastSyncedDraft = app.composerDraft
	ctrl.syncVimToEditorState()
	app.syncCurrentComposerDraftInMemory()

	switch {
	case res.EnterInsert:
		ctrl.resetLocalPending()
		if app.imeMode == "always_off" {
			if targetID := app.vim.ActiveTarget(); targetID != "" {
				app.vim.SetSessionIME(targetID, false)
			}
		}
		app.vim.SetContext(vim.CtxComposer)
		app.vim.SetMode(vim.ModeInsert)
		app.vim.SetTokenPrefix(ctrl.buf.TokenPrefixAtCursor())
		app.resetComposerAutocompleteForContextSwitch()
		ctrl.state.CursorShape = editor.CursorBar
		ctrl.state.NoInputMethod = !app.vim.InputMethodEnabled()

	case ctrl.buf.PendingOp() != "":
		app.vim.SetContext(vim.CtxComposer)
		app.vim.SetMode(vim.ModeOpPending)
		ctrl.state.CursorShape = editor.CursorUnderline
		ctrl.state.NoInputMethod = true

	case ctrl.buf.Visual() != vim.VisualNone:
		app.vim.SetContext(vim.CtxComposer)
		app.vim.SetMode(vim.ModeVisual)
		ctrl.state.CursorShape = editor.CursorBlock
		ctrl.state.NoInputMethod = true

	default:
		app.vim.SetContext(vim.CtxComposer)
		app.vim.SetMode(vim.ModeNormal)
		ctrl.state.CursorShape = editor.CursorBlock
		ctrl.state.NoInputMethod = true
	}
	ctrl.state.Refresh()
}

func (ctrl *vimEditorController) afterComposerSubmit(wasInsert bool) {
	app := ctrl.app
	if app == nil {
		return
	}
	ctrl.disarmDoubleCtrlC()
	if !app.vimEnabled {
		app.vim.SetContext(vim.CtxComposer)
		app.vim.SetMode(vim.ModeInsert)
		app.vim.SetTokenPrefix("")
		ctrl.state.CursorShape = editor.CursorBar
		ctrl.state.NoInputMethod = false
		ctrl.state.Refresh()
		ctrl.Focus()
		app.notifyVim()
		app.notifyComposer()
		return
	}
	if app.submitFocus == "composer" {
		app.vim.SetContext(vim.CtxComposer)
		if wasInsert {
			ctrl.buf.ApplyInsertEntry("i")
			app.vim.SetMode(vim.ModeInsert)
			app.vim.SetTokenPrefix("")
			ctrl.state.CursorShape = editor.CursorBar
			ctrl.state.NoInputMethod = !app.vim.InputMethodEnabled()
		} else {
			app.vim.SetMode(vim.ModeNormal)
			ctrl.state.CursorShape = editor.CursorBlock
			ctrl.state.NoInputMethod = true
		}
		ctrl.state.Refresh()
		ctrl.Focus()
		app.notifyVim()
		app.notifyComposer()
		return
	}
	app.returnToNormalFocus(vim.CtxTimeline)
}
