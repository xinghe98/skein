package client

import (
	"slices"
	"testing"
)

func TestNormalizePromptHistory(t *testing.T) {
	got := NormalizePromptHistory(
		[]string{"  ", "first prompt", "first prompt", "second\nprompt", "  first prompt  "},
		[]string{"first prompt", "queued prompt"},
		[]string{"queued prompt", "optimistic prompt"},
	)
	want := []string{"first prompt", "second\nprompt", "first prompt", "queued prompt", "optimistic prompt"}
	if !slices.Equal(got, want) {
		t.Fatalf("NormalizePromptHistory = %#v, want %#v", got, want)
	}
	if empty := NormalizePromptHistory([]string{"", "   \n\t  "}); len(empty) != 0 {
		t.Fatalf("expected empty history for blank inputs, got %#v", empty)
	}
}

func TestPromptHistoryStateCycleAndRestoreDraft(t *testing.T) {
	var h PromptHistoryState
	entries := []string{"first", "second", "third"}

	// Down when not browsing does nothing.
	if got, ok := h.StepDown("draft", 5, 5); ok || got != "draft" {
		t.Fatalf("StepDown while idle = (%q, %v), want (%q, false)", got, ok, "draft")
	}

	// Up saves current draft and recalls newest entry.
	got, ok := h.StepUp(entries, "wip draft", len("wip draft"), len("wip draft"))
	if !ok || got != "third" || !h.IsBrowsing() {
		t.Fatalf("first StepUp = (%q, %v, browsing=%v), want (third, true, true)", got, ok, h.IsBrowsing())
	}

	// Stepping Up walks backward to oldest and clamps cleanly at index 0.
	if got, ok = h.StepUp(entries, got, len(got), len(got)); !ok || got != "second" {
		t.Fatalf("second StepUp = (%q, %v), want (second, true)", got, ok)
	}
	if got, ok = h.StepUp(entries, got, len(got), len(got)); !ok || got != "first" {
		t.Fatalf("third StepUp = (%q, %v), want (first, true)", got, ok)
	}
	if got, ok = h.StepUp(entries, got, len(got), len(got)); !ok || got != "first" {
		t.Fatalf("clamped StepUp = (%q, %v), want (first, true)", got, ok)
	}

	// Stepping Down walks forward and restores the original draft past newest.
	if got, ok = h.StepDown(got, len(got), len(got)); !ok || got != "second" {
		t.Fatalf("first StepDown = (%q, %v), want (second, true)", got, ok)
	}
	if got, ok = h.StepDown(got, len(got), len(got)); !ok || got != "third" {
		t.Fatalf("second StepDown = (%q, %v), want (third, true)", got, ok)
	}
	if got, ok = h.StepDown(got, len(got), len(got)); !ok || got != "wip draft" || h.IsBrowsing() {
		t.Fatalf("restore StepDown = (%q, %v, browsing=%v), want (wip draft, true, false)", got, ok, h.IsBrowsing())
	}

	// Subsequent Down after exiting browsing does nothing.
	if got, ok = h.StepDown(got, len(got), len(got)); ok || got != "wip draft" {
		t.Fatalf("post-restore StepDown = (%q, %v), want (wip draft, false)", got, ok)
	}
}

func TestPromptHistoryStateMultilineCursorRules(t *testing.T) {
	var h PromptHistoryState
	entries := []string{"older\nmultiline\nprompt", "latest\nmultiline"}

	// Multiline live draft: cursor on line 2 must NOT hijack Up.
	draft := "line one\nline two"
	if got, ok := h.StepUp(entries, draft, len(draft), len(draft)); ok || got != draft {
		t.Fatalf("StepUp on line 2 of draft = (%q, %v), want unhandled", got, ok)
	}

	// Moving cursor to line 1 of draft engages history.
	got, ok := h.StepUp(entries, draft, 4, 4)
	if !ok || got != "latest\nmultiline" {
		t.Fatalf("StepUp on line 1 of draft = (%q, %v), want latest multiline", got, ok)
	}

	// Untouched cursor immediately cycles through multiline history entries on Up/Down.
	got, ok = h.StepUp(entries, got, len(got), len(got))
	if !ok || got != "older\nmultiline\nprompt" {
		t.Fatalf("rapid StepUp over multiline entry = (%q, %v), want older multiline", got, ok)
	}

	// Once user explicitly moves cursor inside a recalled multiline prompt,
	// Up on middle line and Down on middle line pass through to the editor.
	h.MarkCursorMoved()
	midOffset := len("older\nmulti")
	if cur, handled := h.StepUp(entries, got, midOffset, midOffset); handled || cur != got {
		t.Fatalf("StepUp on middle line after cursor move = (%q, %v), want unhandled", cur, handled)
	}
	if cur, handled := h.StepDown(got, midOffset, midOffset); handled || cur != got {
		t.Fatalf("StepDown on middle line after cursor move = (%q, %v), want unhandled", cur, handled)
	}

	// Reaching line 1 enables stepping Up; reaching last line enables stepping Down.
	lastLineOffset := len("older\nmultiline\npro")
	if next, handled := h.StepDown(got, lastLineOffset, lastLineOffset); !handled || next != "latest\nmultiline" {
		t.Fatalf("StepDown on last line after cursor move = (%q, %v), want latest multiline", next, handled)
	}
}

func TestPromptHistoryStateSelectionAndExternalEditGuards(t *testing.T) {
	var h PromptHistoryState
	entries := []string{"one", "two"}

	// Non-empty selection must not hijack Up.
	if got, ok := h.StepUp(entries, "abc", 0, 3); ok || got != "abc" {
		t.Fatalf("StepUp with selection = (%q, %v), want unhandled", got, ok)
	}

	// Recall "two", then simulate user typing/editing it to "two edited".
	got, ok := h.StepUp(entries, "orig", 4, 4)
	if !ok || got != "two" {
		t.Fatalf("recall = (%q, %v), want two", got, ok)
	}
	edited := "two edited"
	// StepDown must not wipe user edits with stale "orig".
	if res, handled := h.StepDown(edited, len(edited), len(edited)); handled || res != edited || h.IsBrowsing() {
		t.Fatalf("StepDown after external edit = (%q, %v, browsing=%v), want unhandled & reset", res, handled, h.IsBrowsing())
	}
	// StepUp from edited text saves edited text as the new draft.
	if res, handled := h.StepUp(entries, edited, len(edited), len(edited)); !handled || res != "two" {
		t.Fatalf("StepUp after edit = (%q, %v), want two", res, handled)
	}
	if res, handled := h.StepDown("two", 3, 3); !handled || res != edited {
		t.Fatalf("StepDown restores edited draft = (%q, %v), want %q", res, handled, edited)
	}
}
