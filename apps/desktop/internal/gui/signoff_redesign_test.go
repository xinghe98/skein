package gui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestS3TurnRailThresholdAndFocusTick(t *testing.T) {
	if timelineShowsTurnRail(5, 400) {
		t.Fatal("turn rail must stay hidden for < 6 messages")
	}
	if timelineShowsTurnRail(8, 0) {
		t.Fatal("turn rail must stay hidden when timeline does not scroll (MaxY == 0)")
	}
	if !timelineShowsTurnRail(6, 1) {
		t.Fatal("turn rail must appear when len(msgs) >= 6 and MaxY > 0")
	}
	if got := timelineFocusTickOffset(protocol.RoleAssistant); got != (assistantMetaRowH-timelineFocusTickH)/2 {
		t.Fatalf("unexpected assistant focus tick offset %.1f", got)
	}
	if got := timelineFocusTickOffset(protocol.RoleUser); got <= 0 {
		t.Fatalf("expected positive user focus tick offset, got %.1f", got)
	}

	// Render a long scrollable chat and verify the turn rail sits on the RIGHT side of the timeline.
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()
	th := app.activeThread()
	th.Messages = nil
	for i := 1; i <= 8; i++ {
		role := protocol.RoleUser
		body := "Short user message " + string(rune('A'+i))
		if i%2 == 0 {
			role = protocol.RoleAssistant
			body = "Assistant reply with several lines of explanation.\nLine two.\nLine three.\nLine four.\nLine five.\nLine six."
		}
		th.Messages = append(th.Messages, &timelineMessage{
			ID:      i,
			MsgKey:  "rail-msg",
			Role:    role,
			Harness: protocol.HarnessOMP,
			Content: body,
			Done:    true,
		})
	}
	tt := ui.NewTester(app.View, 1380, 720)
	// Second frame picks up tracked scroll MaxY from layout pass 1.
	tt.Frame()
	tick, ok := tt.AccessByRole(ui.RoleButton, "Turn 1 of 8")
	if !ok {
		t.Fatalf("expected Turn 1 of 8 rail tick on scrollable 8-message chat; maxY=%.1f", app.timelineScroll.MaxY())
	}
	logAcc, ok := tt.AccessByRole(ui.RoleLog, "")
	if ok && tick.Bounds.X < logAcc.Bounds.X+logAcc.Bounds.W*0.5 {
		t.Fatalf("expected turn rail on RIGHT side of timeline, tick=%+v log=%+v", tick.Bounds, logAcc.Bounds)
	}
}

func TestS4PopoverListFixedOverflowMath(t *testing.T) {
	if fixedListOverflows(6, popoverListRowH, popoverListGap, whereListMaxH) {
		t.Fatal("6 rows of 32px + 5*2px = 202px should not overflow 232px")
	}
	if !fixedListOverflows(7, popoverListRowH, popoverListGap, whereListMaxH) {
		t.Fatal("7 rows of 32px + 6*2px = 236px must overflow 232px")
	}
	if popoverListRightInset(false) != 0 {
		t.Fatalf("expected 0 right inset when not overflowing, got %.1f", popoverListRightInset(false))
	}
	if got := popoverListRightInset(true); got < 8 {
		t.Fatalf("expected >= 8 right inset when overflowing, got %.1f", got)
	}
}

func TestS4WorktreeKeyboardStateMachineAndArmedCreate(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	// Seed a project with 2 existing worktrees and 2 un-checked-out branches.
	pg := app.activeProject()
	th := app.activeThread()
	if pg == nil || th == nil {
		t.Fatal("expected active project and thread")
	}
	pg.Worktrees = []protocol.WorktreeInfo{
		{ID: "wt-main", ProjectID: pg.ID, Name: "main", Branch: "main", IsMain: true},
		{ID: "wt-feat", ProjectID: pg.ID, Name: "wt-auth", Branch: "feat/wss", IsMain: false},
	}
	pg.Branches = []protocol.BranchRef{
		{Name: "main", IsDefault: true, WorktreeID: "wt-main"},
		{Name: "feat/wss", Current: true, WorktreeID: "wt-feat"},
		{Name: "feat/fresh-branch"},
		{Name: "fix/unmerged"},
	}
	th.WorktreeID = "wt-feat"
	th.IsMainWorktree = false

	wts, brs := app.buildWhereBranchEntries(th)
	if len(wts) != 2 || !wts[0].IsCurrent || !wts[1].IsMainWT {
		t.Fatalf("expected [current, main] worktrees, got %+v", wts)
	}
	if len(brs) != 2 || brs[0].Name != "feat/fresh-branch" || brs[1].Name != "fix/unmerged" {
		t.Fatalf("expected 2 un-checked-out branches, got %+v", brs)
	}

	// Empty query: ONLY existing worktrees + create-auto (never un-checked-out branches).
	emptyRows, brStart := app.buildWhereRows(wts, brs, "")
	if brStart != -1 || len(emptyRows) != 3 || emptyRows[2].Kind != whereRowCreate {
		t.Fatalf("unexpected empty-query rows: brStart=%d rows=%+v", brStart, emptyRows)
	}

	// Query matching an un-checked-out branch exactly: hides bottom create-named row!
	exactRows, brStartExact := app.buildWhereRows(wts, brs, "feat/fresh-branch")
	if brStartExact != 0 || len(exactRows) != 1 || exactRows[0].Kind != whereRowBranch {
		t.Fatalf("exact branch query must show only that branch row and hide bottom create: brStart=%d rows=%+v", brStartExact, exactRows)
	}

	// Query with no exact match: shows matching branch + bottom create-named row.
	qRows, qBrStart := app.buildWhereRows(wts, brs, "fresh")
	if qBrStart != 0 || len(qRows) != 2 || qRows[0].Kind != whereRowBranch || qRows[1].Kind != whereRowCreate {
		t.Fatalf("unexpected partial query rows: brStart=%d rows=%+v", qBrStart, qRows)
	}
	if got := whereDefaultHighlight(qRows); got != qRows[0].Key {
		t.Fatalf("expected default highlight on first matching branch %q, got %q", qRows[0].Key, got)
	}

	// Keyboard state machine on open popover: first Enter on create-class row arms; Esc disarms without closing!
	app.openWherePopover()
	ensureString(&app.whereBranchQuery).Set("fresh")
	app.whereHighlightKey = qRows[0].Key

	// 1st Enter -> arms (does NOT close popover or move yet).
	app.handleWhereKey(ui.KeyEnter, qRows, false)
	if app.whereArmedCreateKey != qRows[0].Key || !ensureBool(&app.wherePopoverOpen).Get() {
		t.Fatalf("1st Enter on branch row must arm create and keep popover open: armed=%q open=%v", app.whereArmedCreateKey, ensureBool(&app.wherePopoverOpen).Get())
	}
	// Esc while armed -> ONLY disarms, keeps popover open!
	app.handleWhereKey(ui.KeyEscape, qRows, false)
	if app.whereArmedCreateKey != "" || !ensureBool(&app.wherePopoverOpen).Get() {
		t.Fatalf("Esc while armed must only disarm without closing: armed=%q open=%v", app.whereArmedCreateKey, ensureBool(&app.wherePopoverOpen).Get())
	}
	// Arm again, then ArrowDown -> disarms and moves highlight to bottom create row.
	app.handleWhereKey(ui.KeyEnter, qRows, false)
	if app.whereArmedCreateKey != qRows[0].Key {
		t.Fatal("expected re-armed on branch row")
	}
	app.handleWhereKey(ui.KeyDown, qRows, false)
	if app.whereArmedCreateKey != "" || app.whereHighlightKey != qRows[1].Key {
		t.Fatalf("ArrowDown must disarm and advance highlight to %q: armed=%q hl=%q", qRows[1].Key, app.whereArmedCreateKey, app.whereHighlightKey)
	}
	// 1st Enter on bottom create row arms; 2nd Enter executes!
	app.handleWhereKey(ui.KeyEnter, qRows, false)
	if app.whereArmedCreateKey != qRows[1].Key {
		t.Fatalf("1st Enter on create-named must arm, got %q", app.whereArmedCreateKey)
	}
	app.handleWhereKey(ui.KeyEnter, qRows, false)
	if app.whereArmedCreateKey != "" || ensureBool(&app.wherePopoverOpen).Get() {
		t.Fatalf("2nd Enter on armed create-named must execute and close popover: armed=%q open=%v", app.whereArmedCreateKey, ensureBool(&app.wherePopoverOpen).Get())
	}

	// Mouse click on create row executes in 1 click without arming.
	app.openWherePopover()
	app.activateWhereRow(qRows[0], false)
	if app.whereArmedCreateKey != "" || ensureBool(&app.wherePopoverOpen).Get() {
		t.Fatalf("pointer click on branch row must create immediately without arming: armed=%q open=%v", app.whereArmedCreateKey, ensureBool(&app.wherePopoverOpen).Get())
	}

	// Bottom create-auto row MUST open the "create" custom-naming submenu instead of auto-creating.
	prevWTID := th.WorktreeID
	app.openWherePopover()
	app.whereHighlightKey = emptyRows[2].Key
	app.handleWhereKey(ui.KeyEnter, emptyRows, false)
	if !ensureBool(&app.wherePopoverOpen).Get() || app.whereSubmenu != "create" || app.whereArmedCreateKey != "" || th.WorktreeID != prevWTID {
		t.Fatalf("Enter on create-auto must open custom-naming submenu without arming or auto-creating: open=%v sub=%q armed=%q wt=%q", ensureBool(&app.wherePopoverOpen).Get(), app.whereSubmenu, app.whereArmedCreateKey, th.WorktreeID)
	}
	app.exitWhereCreateSubmenu()
	if !ensureBool(&app.wherePopoverOpen).Get() || app.whereSubmenu != "" {
		t.Fatalf("exitWhereCreateSubmenu must return to root menu while keeping popover open: open=%v sub=%q", ensureBool(&app.wherePopoverOpen).Get(), app.whereSubmenu)
	}
	app.activateWhereRow(emptyRows[2], false)
	if !ensureBool(&app.wherePopoverOpen).Get() || app.whereSubmenu != "create" || th.WorktreeID != prevWTID {
		t.Fatalf("pointer click on create-auto must open custom-naming submenu without auto-creating: open=%v sub=%q wt=%q", ensureBool(&app.wherePopoverOpen).Get(), app.whereSubmenu, th.WorktreeID)
	}

	// Invalid branch name typed into search box routes to custom-naming submenu with error instead of creating.
	app.exitWhereCreateSubmenu()
	invalidRows, _ := app.buildWhereRows(wts, brs, "bad name")
	lastInvalid := invalidRows[len(invalidRows)-1]
	app.activateWhereRow(lastInvalid, false)
	if !ensureBool(&app.wherePopoverOpen).Get() || app.whereSubmenu != "create" || app.worktreeSwitcherErr == "" || ensureString(&app.whereCreateBranchDraft).Get() != "bad name" {
		t.Fatalf("invalid create-named row must open custom-naming submenu with error: open=%v sub=%q err=%q draft=%q", ensureBool(&app.wherePopoverOpen).Get(), app.whereSubmenu, app.worktreeSwitcherErr, ensureString(&app.whereCreateBranchDraft).Get())
	}
}

func TestS4ModelPickerInUseDotEqualHeightPlaceholderPrettyNameAndSubtitle(t *testing.T) {
	// prettyModelName strips provider prefix and formats title-case + numeric dot joins.
	cases := map[string]string{
		"anthropic/claude-opus-4-6": "Claude Opus 4.6",
		"openai/gpt-5-3-codex":      "GPT 5.3 Codex",
		"zhipu/glm-4-7":             "GLM 4.7",
		"gpt-6.2-sol":               "GPT 6.2 Sol",
	}
	for in, want := range cases {
		if got := prettyModelName(in); got != want {
			t.Errorf("prettyModelName(%q) = %q, want %q", in, got, want)
		}
	}

	// Subtitle hidden for single-provider harness tab, shown for multi-provider or Starred tab.
	singleProv := []modelCatalogEntry{
		{Harness: protocol.HarnessCodex, Model: protocol.ModelInfo{ID: "a", Provider: "OpenAI"}},
		{Harness: protocol.HarnessCodex, Model: protocol.ModelInfo{ID: "b", Provider: "openai"}},
	}
	if modelPickerNeedsSubtitle("codex", singleProv) {
		t.Fatal("single-provider harness tab must hide subtitle")
	}
	if !modelPickerNeedsSubtitle("starred", singleProv) {
		t.Fatal("starred tab must always show subtitle")
	}
	multiProv := []modelCatalogEntry{
		{Harness: protocol.HarnessOMP, Model: protocol.ModelInfo{ID: "a", Provider: "Anthropic"}},
		{Harness: protocol.HarnessOMP, Model: protocol.ModelInfo{ID: "b", Provider: "OpenAI"}},
	}
	if !modelPickerNeedsSubtitle("omp", multiProv) {
		t.Fatal("multi-provider harness tab must show subtitle")
	}

	// Slider visibility rule.
	if !modelPickerShowsEffortSlider("omp", protocol.HarnessOMP) {
		t.Fatal("expected slider on current harness tab")
	}
	if !modelPickerShowsEffortSlider("starred", protocol.HarnessOMP) {
		t.Fatal("expected slider on starred tab")
	}
	if modelPickerShowsEffortSlider("codex", protocol.HarnessOMP) {
		t.Fatal("expected placeholder (no slider) on non-current harness tab")
	}

	// Visual/layout check: current tab vs non-current tab keep equal slider/placeholder height and show in-use dot.
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()
	tt := ui.NewTester(app.View, 1380, 860)
	app.openModelPicker()
	tt.Frame()
	// Let the popover enter scale animation settle so AccessInfo.Bounds reflects resting layout height.
	tt.Advance(250 * time.Millisecond)

	if !tt.HasText("Reasoning · Claude Opus 4.6") {
		t.Fatalf("expected effort slider titled with current model name; texts=%v", tt.Texts())
	}
	if !tt.HasText("In use by this thread") {
		t.Fatalf("expected current harness tab to carry in-use dot accessible label; texts=%v", tt.Texts())
	}
	sliderAcc, ok := tt.AccessByRole(ui.RoleSlider, "REASONING")
	if !ok {
		t.Fatal("expected effort slider on current harness tab")
	}
	_ = sliderAcc

	// Switch to Codex tab (non-current; smoke active thread uses OMP) -> placeholder replaces slider!
	codexTab, ok := tt.AccessByRole(ui.RoleTab, "Codex")
	if !ok {
		t.Fatal("missing Codex tab")
	}
	tt.ClickAt(ui.Point{X: codexTab.Bounds.X + codexTab.Bounds.W/2, Y: codexTab.Bounds.Y + codexTab.Bounds.H/2})
	if !tt.HasText("Pick a model to adjust its reasoning effort") {
		t.Fatalf("expected generic other-tab placeholder hint; texts=%v", tt.Texts())
	}
	if _, hasSlider := tt.AccessByRole(ui.RoleSlider, "REASONING"); hasSlider {
		t.Fatal("other harness tab must not render the active model's effort slider")
	}
	placeholderAcc, ok := tt.AccessByRole(ui.RoleStatus, "Pick a model to adjust its reasoning effort")
	if !ok {
		t.Fatalf("missing effort slider placeholder RoleStatus; access=%+v", tt.AccessAll())
	}
	if placeholderAcc.Bounds.H != effortSliderBlockH {
		t.Fatalf("expected placeholder height %.1f == effortSliderBlockH %.1f", placeholderAcc.Bounds.H, effortSliderBlockH)
	}
}

func TestS5ThinkingDurationFormatAndFourMetaStates(t *testing.T) {
	durCases := []struct {
		d    time.Duration
		want string
	}{
		{0, "0.0s"},
		{1400 * time.Millisecond, "1.4s"},
		{9900 * time.Millisecond, "9.9s"},
		{10 * time.Second, "10s"},
		{59 * time.Second, "59s"},
		{72 * time.Second, "1m 12s"},
	}
	for _, tc := range durCases {
		if got := formatThinkingElapsed(tc.d); got != tc.want {
			t.Errorf("formatThinkingElapsed(%v) = %q, want %q", tc.d, got, tc.want)
		}
	}

	if assistantMetaStateFor(&timelineMessage{ThoughtStreaming: true}) != metaStreaming {
		t.Fatal("expected metaStreaming")
	}
	if assistantMetaStateFor(&timelineMessage{ThoughtText: "abc", ThoughtSec: "1.4"}) != metaThoughtDone {
		t.Fatal("expected metaThoughtDone")
	}
	if assistantMetaStateFor(&timelineMessage{ThoughtSec: "1.4"}) != metaThoughtNoTimer {
		t.Fatal("expected metaThoughtNoTimer")
	}
	if assistantMetaStateFor(&timelineMessage{Content: "plain"}) != metaNoThought {
		t.Fatal("expected metaNoThought")
	}

	// Plain assistant reply without thought renders fixed meta row ([OMP logo] OMP) with NO disclosure button.
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()
	th := app.activeThread()
	th.Messages = []*timelineMessage{
		{ID: 1, MsgKey: "u1", Role: protocol.RoleUser, Content: "Hi", Done: true},
		{ID: 2, MsgKey: "a1", Role: protocol.RoleAssistant, Harness: protocol.HarnessOMP, Content: "Plain answer.", Done: true},
	}
	tt := ui.NewTester(app.View, 1280, 760)
	if !tt.HasText("OMP") {
		t.Fatalf("expected harness provenance in meta row; texts=%v", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleImage, "OMP"); !ok {
		t.Fatalf("expected colored OMP logo in meta row; access=%+v", tt.AccessAll())
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "Thought"); ok {
		t.Fatal("no-thought reply must not expose a clickable Thought disclosure button")
	}
}

func TestS6ActionKeycapPerPlatformAndDynamicOverride(t *testing.T) {
	if got := pickActionKeycap([]string{"<C-Enter>", "<Cmd-Enter>"}, "darwin"); got != "⌘↵" {
		t.Fatalf("darwin Cmd/Ctrl steer keycap = %q, want ⌘↵", got)
	}
	if got := pickActionKeycap([]string{"<C-Enter>"}, "darwin"); got != "⌃↵" {
		t.Fatalf("darwin Ctrl-only steer keycap = %q, want ⌃↵", got)
	}
	if got := pickActionKeycap([]string{"<C-Enter>", "<Cmd-Enter>"}, "windows"); got != "Ctrl+↵" {
		t.Fatalf("windows steer keycap = %q, want Ctrl+↵", got)
	}
	if got := pickActionKeycap([]string{"<Cmd-S-Enter>", "<C-S-Enter>", "<A-Enter>"}, "darwin"); got != "⌘⇧↵" {
		t.Fatalf("darwin queue keycap = %q, want ⌘⇧↵", got)
	}
	if got := pickActionKeycap([]string{"<Cmd-S-Enter>", "<C-S-Enter>", "<A-Enter>"}, "linux"); got != "Ctrl+Shift+↵" {
		t.Fatalf("linux queue keycap = %q, want Ctrl+Shift+↵", got)
	}

	// Dynamic reverse lookup through Engine.BindingsForAction reflects live registry state.
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()
	if got := actionKeycap(app, vim.ActionComposerSteer); got == "" {
		t.Fatal("expected non-empty dynamic keycap for ActionComposerSteer")
	}
	if got := actionKeycap(app, vim.ActionComposerQueue); got == "" {
		t.Fatal("expected non-empty dynamic keycap for ActionComposerQueue")
	}
	if got := actionKeycap(app, vim.ActionComposerSubmit); got != "↵" {
		t.Fatalf("expected ActionComposerSubmit keycap '↵', got %q", got)
	}
}
