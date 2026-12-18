package gui

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestComposerDraftsSwitchBetweenHistoricalSessions(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()
	tt := ui.NewTester(app.View, 1380, 860)
	tt.Frame()

	if len(app.flatThreads) < 2 {
		t.Fatalf("expected at least 2 seeded threads, got %d", len(app.flatThreads))
	}
	t1 := app.flatThreads[0]
	t2 := app.flatThreads[1]

	app.selectActiveThread(t1)
	tt.Frame()

	// Type draft text + add an attachment on thread 1.
	app.enterComposerInsert("i")
	app.composerCtrl.insertLiteral("fix flaky handshake test")
	app.addComposerAttachment(protocol.ContextAttachment{
		Kind: protocol.ContextAttachmentFile,
		Path: "internal/transport/ssh.go",
	}, composerAttachmentInfo{
		Key:      "internal/transport/ssh.go",
		BaseName: "ssh.go",
		RelPath:  "internal/transport/ssh.go",
	})
	tt.Frame()

	// While t1 is active, WeChat-style snippet is hidden in sidebar.
	if got := app.threadDraftSnippet(t1.ID, true); got != "" {
		t.Fatalf("expected active thread draft snippet to be hidden, got %q", got)
	}
	if tt.HasText("[Draft]") {
		t.Fatalf("expected active thread %s not to render [Draft] prefix in sidebar", t1.ID)
	}

	// Switch to t2 -> t1 preserves text + attachment and shows [Draft] snippet in sidebar; t2 starts empty.
	app.selectActiveThread(t2)
	tt.Frame()

	if app.composerDraft != "" {
		t.Fatalf("expected empty composer after switching to t2, got %q", app.composerDraft)
	}
	if len(app.composerAttachments) != 0 {
		t.Fatalf("expected 0 attachments after switching to t2, got %d", len(app.composerAttachments))
	}
	if got := app.threadDraftSnippet(t1.ID, false); got != "fix flaky handshake test" {
		t.Fatalf("expected t1 draft snippet %q, got %q", "fix flaky handshake test", got)
	}
	if !tt.HasText("[Draft]") || !tt.HasText("fix flaky handshake test") {
		t.Fatalf("expected sidebar draft row [Draft] + snippet after leaving t1; texts=%v", tt.Texts())
	}

	// Type an independent draft + attachment on t2.
	app.enterComposerInsert("i")
	app.composerCtrl.insertLiteral("audit tls certificate pinning")
	app.addComposerAttachment(protocol.ContextAttachment{
		Kind: protocol.ContextAttachmentFile,
		Path: "internal/transport/tls.go",
	}, composerAttachmentInfo{
		Key:      "internal/transport/tls.go",
		BaseName: "tls.go",
		RelPath:  "internal/transport/tls.go",
	})
	tt.Frame()

	// Switch back to t1 -> t1 draft + attachment restored, cursor at end; t2 now shows snippet in sidebar.
	app.selectActiveThread(t1)
	tt.Frame()

	if app.composerDraft != "fix flaky handshake test" {
		t.Fatalf("expected restored t1 draft %q, got %q", "fix flaky handshake test", app.composerDraft)
	}
	if len(app.composerAttachments) != 1 || app.composerAttachments[0].Path != "internal/transport/ssh.go" {
		t.Fatalf("expected restored t1 attachment ssh.go, got %+v", app.composerAttachments)
	}
	if got := app.composerCtrl.buf.Cursor(); got != len(app.composerDraft) {
		t.Fatalf("expected cursor at end (%d) of restored draft, got %d", len(app.composerDraft), got)
	}
	if got := app.threadDraftSnippet(t1.ID, true); got != "" {
		t.Fatalf("expected t1 draft snippet hidden again when active, got %q", got)
	}
	if got := app.threadDraftSnippet(t2.ID, false); got != "audit tls certificate pinning" {
		t.Fatalf("expected t2 draft snippet %q, got %q", "audit tls certificate pinning", got)
	}
	if !tt.HasText("[Draft]") || !tt.HasText("audit tls certificate pinning") {
		t.Fatalf("expected sidebar draft row for t2 after leaving t2; texts=%v", tt.Texts())
	}

	// Discard t2 draft -> removes map entry and hides sidebar draft row.
	app.discardSessionDraft(t2.ID)
	tt.Frame()
	if app.hasSessionDraft(t2.ID) {
		t.Fatalf("expected t2 draft removed after discardSessionDraft")
	}
	if tt.HasText("audit tls certificate pinning") || tt.HasText("[Draft]") {
		t.Fatalf("expected t2 sidebar draft row removed after discard; texts=%v", tt.Texts())
	}
}

func TestComposerDraftsCreateNewThreadPreservesOutgoingAndNewDraft(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "zh-CN"})
	defer app.Close()
	tt := ui.NewTester(app.View, 1380, 860)
	tt.Frame()

	orig := app.activeThread()
	if orig == nil {
		t.Fatal("expected initial active thread")
	}
	app.enterComposerInsert("i")
	app.composerCtrl.insertLiteral("保留旧会话里的草稿内容")
	tt.Frame()

	// Clicking "+ New thread" while orig has unsent text must preserve orig's draft and start the new thread empty.
	app.createNewThread(0)
	tt.Frame()

	created := app.activeThread()
	if created == nil || created.ID == orig.ID {
		t.Fatalf("expected newly created active thread different from %s", orig.ID)
	}
	if app.composerDraft != "" {
		t.Fatalf("expected newly created thread to start with empty composer, got %q", app.composerDraft)
	}
	if got := app.threadDraftSnippet(orig.ID, false); got != "保留旧会话里的草稿内容" {
		t.Fatalf("expected outgoing thread draft preserved, got %q", got)
	}
	if !tt.HasText("[草稿]") || !tt.HasText("保留旧会话里的草稿内容") {
		t.Fatalf("expected outgoing thread %s to render [草稿] row in sidebar", orig.ID)
	}

	// Type a draft in the new thread and switch back to orig -> both drafts are preserved.
	app.enterComposerInsert("i")
	app.composerCtrl.insertLiteral("新会话的未发送草稿")
	tt.Frame()

	app.selectActiveThread(orig)
	tt.Frame()
	if app.composerDraft != "保留旧会话里的草稿内容" {
		t.Fatalf("expected orig draft restored, got %q", app.composerDraft)
	}
	if got := app.threadDraftSnippet(created.ID, false); got != "新会话的未发送草稿" {
		t.Fatalf("expected new thread draft preserved, got %q", got)
	}
	if !tt.HasText("[草稿]") || !tt.HasText("新会话的未发送草稿") {
		t.Fatalf("expected new thread %s to render [草稿] row in sidebar", created.ID)
	}
}

func TestComposerDraftsProjectNewDraftModeLifecycle(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()
	tt := ui.NewTester(app.View, 1380, 860)
	tt.Frame()

	if len(app.projects) == 0 || len(app.flatThreads) == 0 {
		t.Fatal("expected seeded projects and threads")
	}
	pg := app.projects[0]
	existingThread := app.flatThreads[0]

	// Open draft project mode, type a draft + configure draft model/worktree, then switch away.
	app.openDraftProjectMode(0)
	tt.Frame()
	if !app.draftProjectMode || app.activeThread() != nil {
		t.Fatal("expected app to be in draftProjectMode")
	}
	app.draftModel = "gpt-5.4"
	app.draftEffort = "high"
	app.draftWorktreeBranch = "feat/draft-preview"
	app.draftCreateWorktree = true
	app.enterComposerInsert("i")
	app.composerCtrl.insertLiteral("scaffold new worktree session")
	app.addComposerAttachment(protocol.ContextAttachment{
		Kind: protocol.ContextAttachmentFile,
		Path: "PLAN.md",
	}, composerAttachmentInfo{Key: "PLAN.md", BaseName: "PLAN.md", RelPath: "PLAN.md"})
	tt.Frame()

	// Switch to an existing thread -> project new draft is saved and visible in sidebar.
	app.selectActiveThread(existingThread)
	tt.Frame()

	if app.draftProjectMode {
		t.Fatal("expected draftProjectMode=false after switching to existing thread")
	}
	if got := app.projectNewDraftSnippet(pg.ID, false); got != "scaffold new worktree session" {
		t.Fatalf("expected project new draft snippet, got %q", got)
	}
	if !tt.HasText("[Draft]") || !tt.HasText("scaffold new worktree session") {
		t.Fatalf("expected sidebar project draft row and preview in projects view; texts=%v", tt.Texts())
	}

	// Switch sidebar to non-project mode (Recent) -> Drafts section renders the project new draft row.
	app.sidebarView = string(client.SidebarGroupRecent)
	app.notifySidebar()
	tt.Frame()
	if !tt.HasText("Drafts") || !tt.HasText("scaffold new worktree session") {
		t.Fatalf("expected Drafts section and project draft row in Recent sidebar view; texts=%v", tt.Texts())
	}

	// Re-open draft project mode -> restores text, attachments, model, effort, worktree settings.
	app.openDraftProjectMode(0)
	tt.Frame()
	if !app.draftProjectMode {
		t.Fatal("expected draftProjectMode=true after openDraftProjectMode")
	}
	if app.composerDraft != "scaffold new worktree session" {
		t.Fatalf("expected restored project draft text, got %q", app.composerDraft)
	}
	if len(app.composerAttachments) != 1 || app.composerAttachments[0].Path != "PLAN.md" {
		t.Fatalf("expected restored project draft attachment PLAN.md, got %+v", app.composerAttachments)
	}
	if app.draftModel != "gpt-5.4" || app.draftEffort != "high" || app.draftWorktreeBranch != "feat/draft-preview" || !app.draftCreateWorktree {
		t.Fatalf("expected restored draft options, got model=%q effort=%q branch=%q createWT=%v",
			app.draftModel, app.draftEffort, app.draftWorktreeBranch, app.draftCreateWorktree)
	}

	// Discard project new draft -> clears composer and removes sidebar draft row.
	app.discardProjectNewDraft(pg.ID)
	tt.Frame()
	if app.hasProjectNewDraft(pg.ID) {
		t.Fatal("expected projectNewDraft cleared after discard")
	}
	if app.composerDraft != "" || len(app.composerAttachments) != 0 {
		t.Fatalf("expected active composer cleared on discard, got text=%q atts=%d", app.composerDraft, len(app.composerAttachments))
	}

	// Re-enter draft and submit -> creates thread and clears projectNewDraft.
	app.composerCtrl.insertLiteral("launch new session now")
	tt.Frame()
	app.submitPrompt()
	tt.Frame()
	if app.hasProjectNewDraft(pg.ID) {
		t.Fatal("expected projectNewDraft cleared on submitPrompt")
	}
	if app.composerDraft != "" {
		t.Fatalf("expected composer cleared after submit, got %q", app.composerDraft)
	}
}

func TestComposerDraftsClearedOnSubmitQueueAndDelete(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()
	tt := ui.NewTester(app.View, 1380, 860)
	tt.Frame()

	t1 := app.flatThreads[0]
	t2 := app.flatThreads[1]
	app.selectActiveThread(t1)
	tt.Frame()

	// Submit clears draft.
	app.enterComposerInsert("i")
	app.composerCtrl.insertLiteral("submit me")
	tt.Frame()
	app.submitPrompt()
	tt.Frame()
	if app.hasSessionDraft(t1.ID) {
		t.Fatal("expected session draft cleared after submitPrompt")
	}

	// Queue clears draft.
	app.enterComposerInsert("i")
	app.composerCtrl.insertLiteral("queue me")
	tt.Frame()
	app.queuePrompt()
	tt.Frame()
	if app.hasSessionDraft(t1.ID) {
		t.Fatal("expected session draft cleared after queuePrompt")
	}

	// Deleting a thread cleans up its saved draft.
	app.enterComposerInsert("i")
	app.composerCtrl.insertLiteral("draft before delete")
	tt.Frame()
	app.selectActiveThread(t2)
	tt.Frame()
	if !app.hasSessionDraft(t1.ID) {
		t.Fatal("expected t1 draft saved before delete")
	}
	app.deleteThread(t1)
	tt.Frame()
	if app.hasSessionDraft(t1.ID) {
		t.Fatal("expected deleted thread draft to be cleaned up")
	}
}

func TestComposerDoubleCtrlCStandardAndVimInsertModes(t *testing.T) {
	cases := []struct {
		name       string
		vimEnabled bool
	}{
		{name: "standard_mode", vimEnabled: false},
		{name: "vim_insert_mode", vimEnabled: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app := New(Options{Headless: true, InitialLocale: "en-US"})
			defer app.Close()
			app.vimEnabled = tc.vimEnabled
			tt := ui.NewTester(app.View, 1380, 860)
			tt.Frame()

			app.enterComposerInsert("i")
			ctrl := app.ensureComposerController()
			tt.Frame()

			t0 := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
			app.lastFrameNow = t0

			seedInput := func(text string) {
				app.composerDraft = text
				app.syncComposerFromDraft()
				ctrl.buf.SetSelection(len(text), len(text))
				ctrl.syncSelectionToState()
				ctrl.state.Refresh()
				app.addComposerAttachment(protocol.ContextAttachment{
					Kind: protocol.ContextAttachmentFile,
					Path: "README.md",
				}, composerAttachmentInfo{Key: "README.md", BaseName: "README.md", RelPath: "README.md"})
				tt.Frame()
			}

			// 1. First Ctrl+C arms without clearing; 2nd within 1s clears text + attachments + draft.
			seedInput("draft to clear")
			ctrlC := func(at time.Time, repeat bool) bool {
				app.lastFrameNow = at
				return ctrl.onInput(editor.InputEvent{
					Kind:   editor.InputKeyDown,
					Key:    ui.KeyC,
					Mods:   ui.Ctrl,
					Repeat: repeat,
					Time:   at,
				})
			}

			if !ctrlC(t0, false) {
				t.Fatal("expected 1st Ctrl+C to be consumed")
			}
			if !ctrl.isDoubleCtrlCArmed(t0) {
				t.Fatal("expected double Ctrl+C to be armed after 1st press")
			}
			if app.composerDraft != "draft to clear" || len(app.composerAttachments) != 1 {
				t.Fatalf("expected 1st Ctrl+C not to clear input, got text=%q atts=%d", app.composerDraft, len(app.composerAttachments))
			}
			tt.Frame()
			if !tt.HasText("Press Ctrl+C again to clear") {
				t.Fatalf("expected composer-ctrl-c-hint to render while armed; texts=%v", tt.Texts())
			}

			// Bare modifier keydown (Key==0) must NOT disarm.
			ctrl.onInput(editor.InputEvent{Kind: editor.InputKeyDown, Key: 0, Mods: ui.Ctrl, Time: t0.Add(100 * time.Millisecond)})
			if !ctrl.isDoubleCtrlCArmed(t0.Add(100 * time.Millisecond)) {
				t.Fatal("expected bare modifier keydown not to disarm double Ctrl+C")
			}

			// Key auto-repeat must NOT clear input.
			if !ctrlC(t0.Add(200*time.Millisecond), true) {
				t.Fatal("expected repeated Ctrl+C to be consumed")
			}
			if app.composerDraft != "draft to clear" {
				t.Fatalf("expected repeated Ctrl+C not to clear input, got %q", app.composerDraft)
			}

			// 2nd Ctrl+C within 1s clears text + attachments + draft.
			if !ctrlC(t0.Add(400*time.Millisecond), false) {
				t.Fatal("expected 2nd Ctrl+C within window to be consumed")
			}
			if app.composerDraft != "" || ctrl.buf.Text() != "" || len(app.composerAttachments) != 0 {
				t.Fatalf("expected 2nd Ctrl+C to clear composer & attachments, got text=%q buf=%q atts=%d",
					app.composerDraft, ctrl.buf.Text(), len(app.composerAttachments))
			}
			if ctrl.isDoubleCtrlCArmed(t0.Add(400 * time.Millisecond)) {
				t.Fatal("expected double Ctrl+C disarmed after clearing")
			}
			if th := app.activeThread(); th != nil && app.hasSessionDraft(th.ID) {
				t.Fatal("expected session draft deleted after double Ctrl+C clear")
			}

			// 2. 2nd Ctrl+C after >1s re-arms without clearing.
			t1 := t0.Add(2 * time.Second)
			seedInput("keep after timeout")
			if !ctrlC(t1, false) {
				t.Fatal("expected initial Ctrl+C consumed")
			}
			t2 := t1.Add(1200 * time.Millisecond)
			if !ctrlC(t2, false) {
				t.Fatal("expected expired 2nd Ctrl+C consumed")
			}
			if app.composerDraft != "keep after timeout" {
				t.Fatalf("expected expired 2nd Ctrl+C to re-arm without clearing, got %q", app.composerDraft)
			}
			if !ctrl.isDoubleCtrlCArmed(t2) {
				t.Fatal("expected double Ctrl+C re-armed at t2")
			}

			// 3. Intervening key disarms so next Ctrl+C arms instead of clearing.
			ctrl.onInput(editor.InputEvent{
				Kind: editor.InputKeyDown,
				Key:  ui.KeyA,
				Time: t2.Add(100 * time.Millisecond),
			})
			if ctrl.isDoubleCtrlCArmed(t2.Add(100 * time.Millisecond)) {
				t.Fatal("expected intervening key to disarm double Ctrl+C")
			}
			if !ctrlC(t2.Add(200*time.Millisecond), false) {
				t.Fatal("expected Ctrl+C after disarm to be consumed")
			}
			if app.composerDraft != "keep after timeout" {
				t.Fatalf("expected Ctrl+C after disarm to arm instead of clear, got %q", app.composerDraft)
			}

			// 4. Active selection preserves native Copy (returns false, disarms, does not clear).
			ctrl.state.Select(0, 4)
			app.lastFrameNow = t2.Add(300 * time.Millisecond)
			if ctrlC(t2.Add(300*time.Millisecond), false) {
				t.Fatal("expected Ctrl+C with active selection to return false for native Copy")
			}
			if ctrl.isDoubleCtrlCArmed(t2.Add(300 * time.Millisecond)) {
				t.Fatal("expected selection Ctrl+C to disarm double Ctrl+C")
			}
			if app.composerDraft != "keep after timeout" {
				t.Fatalf("expected selection Ctrl+C not to clear input, got %q", app.composerDraft)
			}

			// 5. In Vim mode, verify mode remained Insert throughout.
			if tc.vimEnabled && app.vim.Mode() != vim.ModeInsert {
				t.Fatalf("expected vim mode to remain Insert, got %v", app.vim.Mode())
			}
		})
	}
}

func TestComposerDraftsChineseLabelFormatting(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "zh-CN"})
	defer app.Close()
	if got := app.msgs().SidebarDraftPrefix(); !strings.Contains(got, "草稿") {
		t.Fatalf("expected zh-CN SidebarDraftPrefix to contain 草稿, got %q", got)
	}
	if got := app.msgs().ComposerCtrlCClearHint(); !strings.Contains(got, "Ctrl+C") {
		t.Fatalf("expected zh-CN ComposerCtrlCClearHint to mention Ctrl+C, got %q", got)
	}
}
