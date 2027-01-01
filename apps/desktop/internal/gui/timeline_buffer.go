package gui

import (
	"strings"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/xinghe98/skein/internal/vim"
)

func (app *App) ensureComposerController() *vimEditorController {
	if app.composerCtrl == nil {
		app.composerCtrl = newVimEditorController(app, app.composerDraft, false)
	}
	return app.composerCtrl
}

// rebindComposerControllerForRemount returns a controller with a fresh
// editor.State when renderFloatingComposer mounts while a previous branch's
// editor.View is still live (e.g. during ui.DynamicOn swaps in app.go).
// Without a fresh editor.State, the outgoing branch's OnCleanup wipes ed.c = nil
// on the shared embedded editor after the incoming branch mounts.
func (app *App) rebindComposerControllerForRemount() *vimEditorController {
	old := app.ensureComposerController()
	if !app.composerHandle.Valid() {
		return old
	}
	old.stopDoubleCtrlCTimer()
	text := app.composerDraft
	if old.state.Buffer != nil {
		text = old.state.Buffer.String()
	}
	sel := ui.Untrack(old.state.Selection)
	next := &vimEditorController{
		app:               app,
		buf:               old.buf,
		readOnly:          old.readOnly,
		focusPending:      old.focusPending || old.state.Focused(),
		pointerSelecting:  old.pointerSelecting,
		dropNextSpaceText: old.dropNextSpaceText,
		lastSyncedDraft:   old.lastSyncedDraft,
		awaitChar:         old.awaitChar,
		pendingG:          old.pendingG,
		pendingTextObj:    old.pendingTextObj,
		hasCount:          old.hasCount,
		state: editor.State{
			Buffer:            editor.NewBuffer(text),
			ReadOnly:          old.state.ReadOnly,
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
			CursorShape:       old.state.CursorShape,
			NoInputMethod:     old.state.NoInputMethod,
			Placeholder:       old.state.Placeholder,
			Label:             old.state.Label,
			Theme:             old.state.Theme,
		},
	}
	next.state.OnInput = next.onInput
	next.state.Select(sel.Anchor, sel.Head)
	app.composerCtrl = next
	return next
}

func (app *App) enterComposerInsert(entryKind string) {
	if !app.vimEnabled {
		if app.timelineVisualMsgIdx >= 0 {
			app.timelineVisualMsgIdx = -1
			app.timelineVisualCtrl = nil
		}
		if app.timelineSearchOpen {
			app.timelineSearchOpen = false
			app.timelineSearchFocusPending = false
			app.timelineSearchWasFocused = false
		}
		app.dismissAllTransientOverlays(true)

		targetID := "composer"
		if th := app.activeThread(); th != nil {
			targetID = th.ID
		}
		app.vim.SetActiveTarget(targetID)

		ctrl := app.ensureComposerController()
		ctrl.syncExternalDraft()
		ctrl.syncFromEditorInInsert()
		ctrl.resetLocalPending()
		ctrl.buf.CancelVisual()

		app.composerDraft = ctrl.buf.Text()
		ctrl.lastSyncedDraft = app.composerDraft

		app.recordPaneTransition(vim.CtxComposer)
		app.vim.SetContext(vim.CtxComposer)
		app.vim.SetMode(vim.ModeInsert)
		app.vim.SetTokenPrefix("")

		if app.hasAvailableComposerWorkspace() {
			app.standardWorkspaceReady = true
		}
		if ctrl.state.Buffer == nil || ctrl.state.Buffer.String() != app.composerDraft {
			ctrl.syncVimToEditorState()
		}
		ctrl.state.ReadOnly = false
		ctrl.state.CursorShape = editor.CursorBar
		ctrl.state.NoInputMethod = false
		ctrl.state.Refresh()
		ctrl.Focus()
		app.notifyVim()
		app.notifyComposer()
		app.notifyTimeline()
		app.notifyOverlay()
		return
	}

	if entryKind == "" {
		entryKind = "i"
	}
	if app.timelineVisualMsgIdx >= 0 {
		app.timelineVisualMsgIdx = -1
		app.timelineVisualCtrl = nil
	}
	if app.timelineSearchOpen {
		app.timelineSearchOpen = false
		app.timelineSearchFocusPending = false
		app.timelineSearchWasFocused = false
	}
	app.dismissAllTransientOverlays(true)

	targetID := "composer"
	if th := app.activeThread(); th != nil {
		targetID = th.ID
	}
	app.vim.SetActiveTarget(targetID)
	if app.imeMode == "always_off" {
		app.vim.SetSessionIME(targetID, false)
	}

	ctrl := app.ensureComposerController()
	ctrl.disarmDoubleCtrlC()
	ctrl.syncExternalDraft()
	ctrl.resetLocalPending()

	effectiveEntry := entryKind
	if ctrl.buf.Text() == "" {
		effectiveEntry = "i"
	}
	if !ctrl.buf.ApplyInsertEntry(effectiveEntry) {
		ctrl.buf.ApplyInsertEntry("i")
	}

	app.composerDraft = ctrl.buf.Text()
	ctrl.lastSyncedDraft = app.composerDraft

	app.recordPaneTransition(vim.CtxComposer)
	app.vim.SetContext(vim.CtxComposer)
	app.vim.SetMode(vim.ModeInsert)
	app.vim.SetTokenPrefix(ctrl.buf.TokenPrefixAtCursor())
	app.resetComposerAutocompleteForContextSwitch()

	ctrl.syncVimToEditorState()
	ctrl.state.CursorShape = editor.CursorBar
	ctrl.state.NoInputMethod = !app.vim.InputMethodEnabled()
	ctrl.state.Refresh()
	ctrl.Focus()
	app.notifyVim()
	app.notifyComposer()
	app.notifyTimeline()
	app.notifyOverlay()
}

func (app *App) enterComposerNormal() {
	if !app.vimEnabled {
		app.enterComposerInsert("i")
		return
	}
	ctrl := app.ensureComposerController()
	ctrl.disarmDoubleCtrlC()
	ctrl.syncFromEditorInInsert()
	ctrl.buf.ExitInsert()
	ctrl.resetLocalPending()

	app.composerDraft = ctrl.buf.Text()
	ctrl.lastSyncedDraft = app.composerDraft

	if app.imeMode == "off_on_normal" || app.imeMode == "always_off" {
		if targetID := app.vim.ActiveTarget(); targetID != "" {
			app.vim.SetSessionIME(targetID, false)
		}
	}

	app.recordPaneTransition(vim.CtxComposer)
	app.vim.SetContext(vim.CtxComposer)
	app.vim.SetMode(vim.ModeNormal)
	app.resetComposerAutocompleteForContextSwitch()
	ctrl.syncVimToEditorState()
	ctrl.state.CursorShape = editor.CursorBlock
	ctrl.state.NoInputMethod = true
	ctrl.state.Refresh()
	ctrl.Focus()
	app.notifyVim()
	app.notifyComposer()
	app.notifyOverlay()
}

func (app *App) focusComposerNormal() {
	if !app.vimEnabled {
		app.enterComposerInsert("i")
		return
	}
	if app.timelineVisualMsgIdx >= 0 {
		app.timelineVisualMsgIdx = -1
		app.timelineVisualCtrl = nil
	}
	if app.timelineSearchOpen {
		app.timelineSearchOpen = false
		app.timelineSearchFocusPending = false
		app.timelineSearchWasFocused = false
	}
	app.dismissAllTransientOverlays(true)

	targetID := "composer"
	if th := app.activeThread(); th != nil {
		targetID = th.ID
	}
	app.vim.SetActiveTarget(targetID)
	if app.imeMode == "always_off" {
		app.vim.SetSessionIME(targetID, false)
	}

	ctrl := app.ensureComposerController()
	ctrl.disarmDoubleCtrlC()
	ctrl.syncExternalDraft()
	ctrl.buf.CancelVisual()
	ctrl.resetLocalPending()

	if app.imeMode == "off_on_normal" || app.imeMode == "always_off" {
		app.vim.SetSessionIME(targetID, false)
	}

	app.recordPaneTransition(vim.CtxComposer)
	app.vim.SetContext(vim.CtxComposer)
	app.vim.SetMode(vim.ModeNormal)
	app.resetComposerAutocompleteForContextSwitch()
	ctrl.syncVimToEditorState()
	ctrl.state.CursorShape = editor.CursorBlock
	ctrl.state.NoInputMethod = true
	ctrl.state.Refresh()
	ctrl.Focus()
	app.notifyVim()
	app.notifyComposer()
	app.notifyTimeline()
	app.notifyOverlay()
}

func (app *App) insertComposerNewline() {
	ctrl := app.ensureComposerController()
	if app.vim.Mode() == vim.ModeInsert {
		ctrl.syncFromEditorInInsert()
	}
	ctrl.buf.InsertText("\n")
	app.composerDraft = ctrl.buf.Text()
	ctrl.lastSyncedDraft = app.composerDraft
	ctrl.syncVimToEditorState()
	app.syncCurrentComposerDraftInMemory()
	ctrl.state.Refresh()
	if app.vim.Mode() == vim.ModeInsert {
		app.vim.SetTokenPrefix(ctrl.buf.TokenPrefixAtCursor())
	}
	app.notifyComposer()
	app.notifyVim()
}

func (app *App) syncComposerFromDraft() {
	if app.composerCtrl == nil {
		return
	}
	ctrl := app.composerCtrl
	ctrl.resetLocalPending()
	ctrl.buf.CancelVisual()
	ctrl.buf.SetText(app.composerDraft)
	if app.composerDraft == "" {
		ctrl.buf.SetSelection(0, 0)
	}
	if ctrl.state.Buffer == nil {
		ctrl.state.Buffer = editor.NewBuffer(app.composerDraft)
	} else if ctrl.state.Buffer.String() != app.composerDraft {
		ctrl.state.Buffer.Reset(app.composerDraft)
	}
	ctrl.lastSyncedDraft = app.composerDraft
	ctrl.syncSelectionToState()
	ctrl.state.Refresh()
	if app.vim.Mode() == vim.ModeInsert {
		app.vim.SetTokenPrefix(ctrl.buf.TokenPrefixAtCursor())
	} else {
		app.vim.SetTokenPrefix("")
	}
	if app.composerDraft == "" {
		clear(app.composerPickedFiles)
		clear(app.composerPickedSessions)
		app.resetComposerAutocompleteForContextSwitch()
	}
	app.notifyComposer()
	app.notifyVim()
}

func (app *App) timelineScrollBy(deltaDIP float32) {
	app.timelineList.HoldPlace()
	app.timelinePinToLatest = false
	app.timelineProgrammaticScroll = true
	app.timelineScrollDetached = true
	th := app.activeThread()
	prevFocused := app.focusedMsgIdx
	nextFocused := prevFocused
	if th != nil && len(th.Messages) > 0 {
		if nextFocused < 0 || nextFocused >= len(th.Messages) {
			nextFocused = len(th.Messages) - 1
		}
	}
	prevY := app.timelineScroll.Y()
	maxY := app.timelineScroll.MaxY()
	if maxY < 0 {
		maxY = 0
	}
	nextY := prevY + deltaDIP
	if nextY < 0 {
		nextY = 0
	}
	if nextY > maxY {
		nextY = maxY
	}
	app.timelineScroll.ScrollTo(app.timelineScroll.X(), nextY)
	if maxY > 0 && nextY >= maxY {
		app.timelineScrollDetached = false
	}
	if nextY != prevY {
		app.syncFocusToViewport = true
		if maxY > 0 && th != nil && len(th.Messages) > 1 {
			if nextY <= 0 {
				nextFocused = 0
			} else if nextY >= maxY {
				nextFocused = len(th.Messages) - 1
			} else if first, last := app.timelineList.Visible(); last >= first && first >= 0 {
				if firstMsg, lastMsg, ok := app.timelineRowRangeToMsgRange(first, last); ok && lastMsg < len(th.Messages) {
					if nextFocused < firstMsg {
						nextFocused = firstMsg
					}
					if nextFocused > lastMsg {
						nextFocused = lastMsg
					}
				}
			}
		}
	}
	if nextFocused != prevFocused {
		app.setFocusedMsgIdx(nextFocused)
	}
}

func (app *App) timelineScrollPage(fraction float32) {
	viewportH := float32(480)
	if app.terminalOpen && ensureFloat32(&app.terminalHeight).Peek() > 0 {
		viewportH = max(240, 640-ensureFloat32(&app.terminalHeight).Peek())
	}
	app.timelineScrollBy(viewportH * fraction)
}

func (app *App) timelineAlignView(mode string) {
	th := app.activeThread()
	if th == nil || len(th.Messages) == 0 {
		return
	}
	idx := app.focusedMsgIdx
	if idx < 0 || idx >= len(th.Messages) {
		idx = len(th.Messages) - 1
		app.setFocusedMsgIdx(idx)
	}
	align := s.Center
	switch mode {
	case "top", "start":
		align = s.Start
	case "bottom", "end":
		align = s.End
	default:
		align = s.Center
	}
	app.syncFocusToViewport = false
	app.timelinePinToLatest = false
	app.timelineProgrammaticScroll = true
	app.timelineScrollDetached = true
	app.timelineList.HoldPlace()
	app.timelineList.ScrollTo(app.timelineFirstRowForMsgIdx(idx), align)
}

func (app *App) timelineStepMessage(delta int) {
	th := app.activeThread()
	if th == nil || len(th.Messages) == 0 {
		return
	}
	needsTimelineNotify := false
	if app.timelineVisualMsgIdx >= 0 {
		app.timelineVisualMsgIdx = -1
		if app.timelineVisualCtrl != nil && app.timelineVisualCtrl.buf != nil {
			app.timelineVisualCtrl.buf.CancelVisual()
		}
		app.timelineVisualCtrl = nil
		if app.vim.Mode() == vim.ModeVisual {
			app.vim.SetMode(vim.ModeNormal)
		}
		needsTimelineNotify = true
	}
	cur := app.focusedMsgIdx
	if cur < 0 || cur >= len(th.Messages) {
		cur = len(th.Messages) - 1
	}
	app.syncFocusToViewport = false
	next := max(0, min(len(th.Messages)-1, cur+delta))
	app.setFocusedMsgIdx(next)
	if app.focusedCodeMsgIdx != next {
		if app.focusedCodeMsgIdx >= 0 || app.focusedCodeIdx >= 0 {
			needsTimelineNotify = true
		}
		app.focusedCodeMsgIdx = -1
		app.focusedCodeIdx = -1
	}
	app.timelinePinToLatest = false
	app.timelineProgrammaticScroll = true
	app.timelineScrollDetached = true
	app.timelineList.HoldPlace()
	app.timelineList.ScrollIntoView(app.timelineFirstRowForMsgIdx(next))
	if needsTimelineNotify {
		app.notifyTimeline()
	}
	app.notifyVim()
}

type timelineCodeBlockRef struct {
	msgIdx  int
	codeIdx int
}

func stripBlockquotePrefixes(line string) (rest string, quoteDepth int) {
	depth, unquoted := stripMarkdownQuotePrefixes(line)
	return unquoted, depth
}

func stripNBlockquotePrefixes(line string, depth int) string {
	s := line
	for n := 0; n < depth; n++ {
		i := 0
		for i < len(s) && i < 3 && s[i] == ' ' {
			i++
		}
		if i >= len(s) || s[i] != '>' {
			break
		}
		s = s[i+1:]
		if len(s) > 0 && s[0] == ' ' {
			s = s[1:]
		} else if len(s) > 0 && s[0] == '\t' {
			s = "   " + s[1:]
		}
	}
	return s
}

func stripLeadingIndentCols(s string, maxCols int) string {
	if maxCols <= 0 || s == "" {
		return s
	}
	cols := 0
	i := 0
	for i < len(s) && cols < maxCols {
		switch s[i] {
		case ' ':
			cols++
			i++
		case '\t':
			tabW := 4 - (cols % 4)
			if cols+tabW > maxCols {
				rem := (cols + tabW) - maxCols
				return strings.Repeat(" ", rem) + s[i+1:]
			}
			cols += tabW
			i++
		default:
			return s[i:]
		}
	}
	return s[i:]
}

func markdownListContentIndentCols(unquoted string) (int, bool) {
	i := 0
	cols := 0
	for i < len(unquoted) && cols < 4 {
		if unquoted[i] == ' ' {
			cols++
			i++
		} else {
			break
		}
	}
	if i >= len(unquoted) || cols >= 4 {
		return 0, false
	}
	ch := unquoted[i]
	if ch == '-' || ch == '*' || ch == '+' {
		if isTableCellHorizontalRule(strings.TrimSpace(unquoted)) {
			return 0, false
		}
		if i+1 < len(unquoted) && (unquoted[i+1] == ' ' || unquoted[i+1] == '\t') {
			return cols + 2, true
		}
		return 0, false
	}
	digits := 0
	for i < len(unquoted) && digits < 9 && unquoted[i] >= '0' && unquoted[i] <= '9' {
		digits++
		i++
	}
	if digits > 0 && i < len(unquoted) && (unquoted[i] == '.' || unquoted[i] == ')') {
		if i+1 < len(unquoted) && (unquoted[i+1] == ' ' || unquoted[i+1] == '\t') {
			return cols + digits + 2, true
		}
	}
	return 0, false
}

func extractFencedCodeBlocks(md string) []string {
	if md == "" {
		return nil
	}
	var blocks []string
	inFence := false
	fenceChar := byte(0)
	fenceLen := 0
	fenceQuoteDepth := 0
	fenceIndentCols := 0
	listIndentCols := 0
	var buf []string

	for pos := 0; pos < len(md); {
		nl := strings.IndexByte(md[pos:], '\n')
		var line string
		if nl < 0 {
			line = md[pos:]
			pos = len(md)
		} else {
			line = md[pos : pos+nl]
			pos += nl + 1
		}
		line = strings.TrimSuffix(line, "\r")

		for {
			if !inFence {
				unquoted, qDepth := stripBlockquotePrefixes(line)
				if strings.TrimSpace(unquoted) == "" {
					break
				}
				if li, isList := markdownListContentIndentCols(unquoted); isList {
					listIndentCols = li
					break
				}
				indentCols := markdownLeadingIndentCols(unquoted)
				if listIndentCols > 0 && indentCols < listIndentCols {
					listIndentCols = 0
				}
				maxAllowedFenceIndent := 3 + listIndentCols
				if indentCols <= maxAllowedFenceIndent {
					trimmedLeft := strings.TrimLeft(unquoted, " \t")
					if len(trimmedLeft) >= 3 && (trimmedLeft[0] == '`' || trimmedLeft[0] == '~') {
						ch := trimmedLeft[0]
						n := 0
						for n < len(trimmedLeft) && trimmedLeft[n] == ch {
							n++
						}
						info := trimmedLeft[n:]
						if ch != '`' || !strings.ContainsRune(info, '`') {
							inFence = true
							fenceChar = ch
							fenceLen = n
							fenceQuoteDepth = qDepth
							fenceIndentCols = indentCols
							buf = buf[:0]
							break
						}
					}
				}
				break
			}

			// Inside fenced code block: verify enclosing blockquote prefixes still match.
			if fenceQuoteDepth > 0 {
				_, actualDepth := stripBlockquotePrefixes(line)
				if actualDepth < fenceQuoteDepth {
					blocks = append(blocks, strings.Join(buf, "\n"))
					inFence = false
					fenceChar = 0
					fenceLen = 0
					fenceQuoteDepth = 0
					fenceIndentCols = 0
					buf = buf[:0]
					// Re-evaluate this non-quoted line outside the closed fence.
					continue
				}
			}

			unquoted := line
			if fenceQuoteDepth > 0 {
				unquoted = stripNBlockquotePrefixes(line, fenceQuoteDepth)
			}
			closeIndentCols := markdownLeadingIndentCols(unquoted)
			trimmedLeft := strings.TrimLeft(unquoted, " \t")
			maxCloseIndent := max(3, fenceIndentCols)
			if closeIndentCols <= maxCloseIndent && len(trimmedLeft) >= fenceLen && trimmedLeft[0] == fenceChar {
				n := 0
				for n < len(trimmedLeft) && trimmedLeft[n] == fenceChar {
					n++
				}
				if n >= fenceLen && strings.TrimSpace(trimmedLeft[n:]) == "" {
					blocks = append(blocks, strings.Join(buf, "\n"))
					inFence = false
					fenceChar = 0
					fenceLen = 0
					fenceQuoteDepth = 0
					fenceIndentCols = 0
					buf = buf[:0]
					break
				}
			}

			codeLine := stripLeadingIndentCols(unquoted, fenceIndentCols)
			buf = append(buf, codeLine)
			break
		}
	}
	if inFence && len(buf) > 0 {
		blocks = append(blocks, strings.Join(buf, "\n"))
	}
	return blocks
}

func (app *App) timelineStepCodeBlock(delta int) {
	th := app.activeThread()
	if th == nil || len(th.Messages) == 0 {
		app.showToastInfo(app.msgs().TimelineNoCodeBlock())
		return
	}
	var all []timelineCodeBlockRef
	for mi, msg := range th.Messages {
		blocks := extractFencedCodeBlocks(msg.Content)
		for ci := range blocks {
			all = append(all, timelineCodeBlockRef{msgIdx: mi, codeIdx: ci})
		}
	}
	if len(all) == 0 {
		app.showToastInfo(app.msgs().TimelineNoCodeBlock())
		return
	}
	if app.timelineVisualMsgIdx >= 0 {
		app.timelineCancelVisual()
	}

	curPos := -1
	for i, ref := range all {
		if ref.msgIdx == app.focusedCodeMsgIdx && ref.codeIdx == app.focusedCodeIdx {
			curPos = i
			break
		}
	}

	var nextPos int
	if curPos >= 0 {
		nextPos = max(0, min(len(all)-1, curPos+delta))
	} else if delta < 0 {
		nextPos = len(all) - 1
		if app.focusedMsgIdx >= 0 {
			for i := len(all) - 1; i >= 0; i-- {
				if all[i].msgIdx <= app.focusedMsgIdx {
					nextPos = i
					break
				}
			}
		}
	} else {
		nextPos = 0
		if app.focusedMsgIdx >= 0 {
			for i, ref := range all {
				if ref.msgIdx >= app.focusedMsgIdx {
					nextPos = i
					break
				}
			}
		}
	}

	chosen := all[nextPos]
	app.syncFocusToViewport = false
	app.timelinePinToLatest = false
	app.timelineProgrammaticScroll = true
	app.timelineScrollDetached = true
	app.focusedCodeMsgIdx = chosen.msgIdx
	app.focusedCodeIdx = chosen.codeIdx
	app.setFocusedMsgIdx(chosen.msgIdx)
	app.timelineList.HoldPlace()
	app.timelineList.ScrollIntoView(app.timelineFirstRowForMsgIdx(chosen.msgIdx))
	app.notifyTimeline()
}

func (app *App) timelineYankMessage() {
	th := app.activeThread()
	if th == nil || len(th.Messages) == 0 {
		return
	}
	idx := app.focusedMsgIdx
	if idx < 0 || idx >= len(th.Messages) {
		idx = len(th.Messages) - 1
		app.setFocusedMsgIdx(idx)
	}
	content := th.Messages[idx].Content
	app.writeClipboardText(content)
	app.showToastSuccess(app.msgs().TimelineToastCopiedMsg(utf8.RuneCountInString(content)))
}

func (app *App) timelineYankCodeBlock() {
	th := app.activeThread()
	if th == nil || len(th.Messages) == 0 {
		app.showToastInfo(app.msgs().TimelineNoCodeBlock())
		return
	}

	var chosen string
	found := false

	// 1. Prefer explicitly focused code block on the active message.
	if app.focusedCodeMsgIdx >= 0 && app.focusedCodeMsgIdx < len(th.Messages) &&
		(app.focusedMsgIdx < 0 || app.focusedCodeMsgIdx == app.focusedMsgIdx) {
		blocks := extractFencedCodeBlocks(th.Messages[app.focusedCodeMsgIdx].Content)
		if app.focusedCodeIdx >= 0 && app.focusedCodeIdx < len(blocks) {
			chosen = blocks[app.focusedCodeIdx]
			found = true
		}
	}

	// 2. Otherwise inspect the currently focused message's last fenced code block.
	if !found && app.focusedMsgIdx >= 0 && app.focusedMsgIdx < len(th.Messages) {
		blocks := extractFencedCodeBlocks(th.Messages[app.focusedMsgIdx].Content)
		if len(blocks) > 0 {
			app.focusedCodeMsgIdx = app.focusedMsgIdx
			app.focusedCodeIdx = len(blocks) - 1
			chosen = blocks[len(blocks)-1]
			found = true
		}
	}

	// 3. Fallback to the latest message containing any fenced code block.
	if !found {
		for mi := len(th.Messages) - 1; mi >= 0; mi-- {
			blocks := extractFencedCodeBlocks(th.Messages[mi].Content)
			if len(blocks) > 0 {
				app.setFocusedMsgIdx(mi)
				app.focusedCodeMsgIdx = mi
				app.focusedCodeIdx = len(blocks) - 1
				chosen = blocks[len(blocks)-1]
				found = true
				break
			}
		}
	}

	if !found {
		app.showToastInfo(app.msgs().TimelineNoCodeBlock())
		return
	}

	trimmed := strings.TrimSuffix(chosen, "\n")
	lines := 1
	if trimmed != "" {
		lines = strings.Count(trimmed, "\n") + 1
	}
	app.writeClipboardText(chosen)
	app.showToastSuccess(app.msgs().TimelineToastCopiedCode(lines))
	app.notifyTimeline()
}

func (app *App) timelineStartVisual(linewise bool) {
	if !app.vimEnabled {
		return
	}
	th := app.activeThread()
	if th == nil || len(th.Messages) == 0 {
		return
	}
	if app.timelineSearchOpen {
		app.closeTimelineSearch(true)
	}
	app.dismissAllTransientOverlays(true)

	idx := app.focusedMsgIdx
	if idx < 0 || idx >= len(th.Messages) {
		idx = len(th.Messages) - 1
		app.setFocusedMsgIdx(idx)
	}

	msgText := th.Messages[idx].Content
	ctrl := newVimEditorController(app, msgText, true)
	ctrl.state.FitContent = true
	ctrl.state.NoScrollbars = true
	ctrl.state.NoInputMethod = true

	chord := "v"
	if linewise {
		chord = "V"
	}
	ctrl.buf.HandleKey(chord, 0, app.vim.Preset())
	ctrl.syncVimToEditorState()
	ctrl.state.CursorShape = editor.CursorBlock
	ctrl.state.Refresh()

	app.timelineVisualMsgIdx = idx
	app.timelineVisualCtrl = ctrl
	app.vim.SetContext(vim.CtxTimeline)
	app.vim.SetMode(vim.ModeVisual)
	app.syncFocusToViewport = false
	app.timelinePinToLatest = false
	app.timelineProgrammaticScroll = true
	app.timelineScrollDetached = true
	app.timelineList.HoldPlace()
	app.timelineList.ScrollIntoView(app.timelineFirstRowForMsgIdx(idx))
	ctrl.Focus()
	app.notifyTimeline()
	app.notifyVim()
}

func (app *App) timelineCancelVisual() {
	app.timelineVisualMsgIdx = -1
	if app.timelineVisualCtrl != nil && app.timelineVisualCtrl.buf != nil {
		app.timelineVisualCtrl.buf.CancelVisual()
	}
	app.timelineVisualCtrl = nil
	app.returnToNormalFocus(vim.CtxTimeline)
}

func (app *App) timelineSearchMatches(query string) []int {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil
	}
	th := app.activeThread()
	if th == nil || len(th.Messages) == 0 {
		return nil
	}
	var matches []int
	for i, msg := range th.Messages {
		if strings.Contains(strings.ToLower(msg.Content), q) {
			matches = append(matches, i)
			continue
		}
		if msg.ThoughtOpen && msg.ThoughtText != "" && strings.Contains(strings.ToLower(msg.ThoughtText), q) {
			matches = append(matches, i)
			continue
		}
		for _, att := range msg.Attachments {
			if strings.Contains(strings.ToLower(att), q) {
				matches = append(matches, i)
				break
			}
		}
	}
	return matches
}

func (app *App) updateTimelineSearchLive() {
	matches := app.timelineSearchMatches(ensureString(&app.timelineSearchQuery).Peek())
	if len(matches) == 0 {
		app.timelineSearchMatchIdx = 0
		app.notifyTimeline()
		return
	}
	matchPos := 0
	if app.timelineSearchBackward {
		matchPos = len(matches) - 1
		if app.focusedMsgIdx >= 0 {
			for i := len(matches) - 1; i >= 0; i-- {
				if matches[i] <= app.focusedMsgIdx {
					matchPos = i
					break
				}
			}
		}
	} else {
		if app.focusedMsgIdx >= 0 {
			for i, mIdx := range matches {
				if mIdx >= app.focusedMsgIdx {
					matchPos = i
					break
				}
			}
		}
	}
	app.syncFocusToViewport = false
	app.timelinePinToLatest = false
	app.timelineProgrammaticScroll = true
	app.timelineScrollDetached = true
	app.timelineSearchMatchIdx = matchPos
	app.setFocusedMsgIdx(matches[matchPos])
	app.timelineList.HoldPlace()
	app.timelineList.ScrollIntoView(app.timelineFirstRowForMsgIdx(matches[matchPos]))
	app.notifyTimeline()
}

func (app *App) openTimelineSearch(backward bool) {
	if app.timelineVisualMsgIdx >= 0 {
		app.timelineVisualMsgIdx = -1
		app.timelineVisualCtrl = nil
	}
	app.dismissAllTransientOverlays(true)

	app.timelineSearchOpen = true
	app.timelineSearchBackward = backward
	ensureString(&app.timelineSearchQuery).Set("")
	app.timelineSearchFocusPending = true
	app.timelineSearchWasFocused = false

	app.vim.SetMode(vim.ModeCommand)
	app.vim.SetContext(vim.CtxTimeline)
	app.notifyTimeline()
	app.notifyVim()
	app.notifyOverlay()
	app.timelineSearchHandle.Focus()
}

func (app *App) closeTimelineSearch(keepConfirmed bool) {
	app.timelineSearchOpen = false
	app.timelineSearchFocusPending = false
	app.timelineSearchWasFocused = false

	if !keepConfirmed {
		ensureString(&app.timelineSearchQuery).Set("")
		app.timelineSearchConfirmed = ""
		app.timelineSearchMatchIdx = 0
		app.returnToNormalFocus(vim.CtxTimeline)
		return
	}

	q := strings.TrimSpace(ensureString(&app.timelineSearchQuery).Peek())
	if q != "" {
		app.timelineSearchConfirmed = q
	} else if strings.TrimSpace(app.timelineSearchConfirmed) == "" {
		app.timelineSearchConfirmed = ""
		app.timelineSearchMatchIdx = 0
		app.returnToNormalFocus(vim.CtxTimeline)
		return
	}

	matches := app.timelineSearchMatches(app.timelineSearchConfirmed)
	if len(matches) > 0 {
		app.syncFocusToViewport = false
		app.timelinePinToLatest = false
		app.timelineProgrammaticScroll = true
		app.timelineScrollDetached = true
		app.timelineSearchMatchIdx = max(0, min(app.timelineSearchMatchIdx, len(matches)-1))
		targetMsg := matches[app.timelineSearchMatchIdx]
		app.setFocusedMsgIdx(targetMsg)
		app.timelineList.HoldPlace()
		app.timelineList.ScrollIntoView(app.timelineFirstRowForMsgIdx(targetMsg))
	} else {
		app.timelineSearchMatchIdx = 0
	}
	app.returnToNormalFocus(vim.CtxTimeline)
}

func (app *App) stepTimelineSearch(reverse bool) {
	q := strings.TrimSpace(app.timelineSearchConfirmed)
	if q == "" {
		q = strings.TrimSpace(ensureString(&app.timelineSearchQuery).Peek())
	}
	if q == "" {
		return
	}
	matches := app.timelineSearchMatches(q)
	if len(matches) == 0 {
		if app.timelineSearchConfirmed == "" && !app.timelineSearchOpen {
			app.showToastInfo(app.msgs().TimelineSearchNoMatch())
		}
		return
	}
	cur := max(0, min(app.timelineSearchMatchIdx, len(matches)-1))
	step := 1
	if app.timelineSearchBackward != reverse {
		step = -1
	}
	next := (cur + step + len(matches)) % len(matches)
	app.syncFocusToViewport = false
	app.timelinePinToLatest = false
	app.timelineProgrammaticScroll = true
	app.timelineScrollDetached = true
	app.timelineSearchMatchIdx = next
	app.setFocusedMsgIdx(matches[next])
	app.timelineList.HoldPlace()
	app.timelineList.ScrollIntoView(app.timelineFirstRowForMsgIdx(matches[next]))
	app.notifyTimeline()
}
