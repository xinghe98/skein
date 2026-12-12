package gui

import (
	"testing"

	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestDesktopSessionContextMenuActionsAndShortcut(t *testing.T) {
	app := New(Options{Headless: true})
	th := app.activeThread()
	if th == nil {
		t.Fatal("expected initial active thread")
	}
	origID := th.ID
	initialCount := len(app.flatThreads)

	// Verify <Cmd-S-Backspace> is bound to ActionSessionDelete.
	bindings := app.vim.BindingsForAction(vim.ActionSessionDelete)
	foundShortcut := false
	for _, b := range bindings {
		if b == "<Cmd-S-Backspace>" {
			foundShortcut = true
			break
		}
	}
	if !foundShortcut {
		t.Fatalf("expected <Cmd-S-Backspace> bound to %s, got %v", vim.ActionSessionDelete, bindings)
	}

	reg := app.vim.Registry()

	// 1. Toggle unread via ActionRegistry, then verify selecting the thread auto-clears unread.
	if err := reg.Execute(vim.ActionSessionToggleUnread, nil); err != nil {
		t.Fatalf("Execute ActionSessionToggleUnread: %v", err)
	}
	if !th.Unread {
		t.Fatal("expected thread.Unread=true after toggle")
	}
	app.selectActiveThread(th)
	if th.Unread {
		t.Fatal("expected selecting active thread to auto-clear Unread")
	}

	// 2. Toggle mute on and off.
	if err := reg.Execute(vim.ActionSessionToggleMute, nil); err != nil {
		t.Fatalf("Execute ActionSessionToggleMute: %v", err)
	}
	if !th.Muted {
		t.Fatal("expected thread.Muted=true after toggle")
	}

	// 3. Sleep transitions status to SessionStopped.
	if err := reg.Execute(vim.ActionSessionSleep, nil); err != nil {
		t.Fatalf("Execute ActionSessionSleep: %v", err)
	}
	if th.Status != protocol.SessionStopped {
		t.Fatalf("expected SessionStopped after sleep, got %q", th.Status)
	}

	// 4. Delete removes the thread and selects another (or enters draft mode if empty).
	if err := reg.Execute(vim.ActionSessionDelete, nil); err != nil {
		t.Fatalf("Execute ActionSessionDelete: %v", err)
	}
	if len(app.flatThreads) != initialCount-1 {
		t.Fatalf("expected %d threads after delete, got %d", initialCount-1, len(app.flatThreads))
	}
	for _, item := range app.flatThreads {
		if item.ID == origID {
			t.Fatalf("deleted thread %q still present in flatThreads", origID)
		}
	}
}
