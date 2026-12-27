package gui

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

const maxRecentSentPromptsPerSession = 64

// activeSessionPromptHistory returns the normalized (oldest -> newest) prompt
// history for the active session, combining confirmed user messages, queued
// turns, and locally recorded optimistic submissions.
func (app *App) activeSessionPromptHistory() []string {
	if app == nil || app.draftProjectMode {
		return nil
	}
	th := app.activeThread()
	if th == nil {
		return nil
	}

	var msgPrompts []string
	if len(th.Messages) > 0 {
		msgPrompts = make([]string, 0, len(th.Messages))
		for _, m := range th.Messages {
			if m == nil || m.Role != protocol.RoleUser {
				continue
			}
			msgPrompts = append(msgPrompts, m.Content)
		}
	}

	var queuedPrompts []string
	if len(th.QueuedTurns) > 0 {
		queuedPrompts = make([]string, 0, len(th.QueuedTurns))
		for _, q := range th.QueuedTurns {
			queuedPrompts = append(queuedPrompts, q.Prompt)
		}
	}

	var recent []string
	if app.recentSentPrompts != nil {
		recent = app.recentSentPrompts[th.ID]
	}

	return client.NormalizePromptHistory(msgPrompts, queuedPrompts, recent)
}

func (app *App) recordSentPromptHistory(sessionID, prompt string) {
	if app == nil {
		return
	}
	sessionID = strings.TrimSpace(sessionID)
	prompt = strings.TrimSpace(prompt)
	if sessionID == "" || prompt == "" {
		return
	}
	if app.recentSentPrompts == nil {
		app.recentSentPrompts = make(map[string][]string)
	}
	cur := app.recentSentPrompts[sessionID]
	if len(cur) > 0 && cur[len(cur)-1] == prompt {
		return
	}
	cur = append(cur, prompt)
	if len(cur) > maxRecentSentPromptsPerSession {
		cur = append([]string(nil), cur[len(cur)-maxRecentSentPromptsPerSession:]...)
	}
	app.recentSentPrompts[sessionID] = cur
}

func (app *App) resetComposerPromptHistory() {
	if app == nil {
		return
	}
	app.composerPromptHistory.Reset()
}

func (app *App) applyComposerPromptHistoryText(text string) {
	if app == nil {
		return
	}
	app.composerDraft = text
	if ctrl := app.composerCtrl; ctrl != nil && !ctrl.readOnly {
		ctrl.resetLocalPending()
		ctrl.buf.CancelVisual()
		ctrl.buf.SetText(text)
		endPos := len(text)
		ctrl.buf.SetSelection(endPos, endPos)
		if ctrl.state.Buffer == nil {
			ctrl.state.Buffer = editor.NewBuffer(text)
		} else if ctrl.state.Buffer.String() != text {
			ctrl.state.Buffer.Set(text)
		}
		ctrl.lastSyncedDraft = text
		ctrl.syncSelectionToState()
		if app.vim != nil {
			app.vim.SetTokenPrefix("")
		}
		// Keep autocomplete suppressed on recalled prompts (such as "/compact" or
		// "@file") until the user actually edits the text, so subsequent Up/Down
		// presses keep cycling prompt history cleanly.
		app.resetComposerAutocompleteForContextSwitch()
		app.syncCurrentComposerDraftInMemory()
		ctrl.state.Refresh()
		app.notifyComposer()
		app.notifyOverlay()
		return
	}
	app.resetComposerAutocompleteForContextSwitch()
	app.syncCurrentComposerDraftInMemory()
	app.notifyComposer()
	app.notifyOverlay()
}

func (ctrl *vimEditorController) handleComposerPromptHistoryKey(ev editor.InputEvent) bool {
	if ctrl == nil || ctrl.readOnly || ctrl.app == nil || ctrl.buf == nil {
		return false
	}
	if ev.Kind != editor.InputKeyDown || ev.Mods != 0 {
		return false
	}
	if ev.Key != ui.KeyUp && ev.Key != ui.KeyDown {
		return false
	}
	app := ctrl.app
	if app.isComposerInputBlocked() || app.isComposerAutocompleteOpen() || app.hasComposerNonModalPopoverOpen() {
		return false
	}
	if app.vimEnabled && (app.vim.Mode() != vim.ModeInsert || app.vim.PendingSeq() != "" || ctrl.hasBufferPending()) {
		return false
	}

	ctrl.syncFromEditorInInsert()
	sel := ui.Untrack(ctrl.state.Selection)
	curText := ctrl.buf.Text()

	var (
		nextText string
		handled  bool
	)
	if ev.Key == ui.KeyUp {
		entries := app.activeSessionPromptHistory()
		nextText, handled = app.composerPromptHistory.StepUp(entries, curText, sel.Anchor, sel.Head)
	} else {
		nextText, handled = app.composerPromptHistory.StepDown(curText, sel.Anchor, sel.Head)
	}
	if !handled {
		return false
	}
	if nextText != curText || sel.Anchor != len(nextText) || sel.Head != len(nextText) {
		app.applyComposerPromptHistoryText(nextText)
	}
	return true
}

func (ctrl *vimEditorController) noteComposerHistoryKeyDown(ev editor.InputEvent) {
	if ctrl == nil || ctrl.readOnly || ctrl.app == nil || ev.Kind != editor.InputKeyDown {
		return
	}
	switch ev.Key {
	case ui.KeyLeft, ui.KeyRight, ui.KeyHome, ui.KeyEnd, ui.KeyPageUp, ui.KeyPageDown:
		ctrl.app.composerPromptHistory.MarkCursorMoved()
	case ui.KeyBackspace, ui.KeyDelete, ui.KeyEnter:
		ctrl.app.composerPromptHistory.Reset()
	}
}
