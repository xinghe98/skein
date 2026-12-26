package gui

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestDesktopStructuredQuestionStateAndSubmit(t *testing.T) {
	app := New(Options{Headless: true})
	th := app.activeThread()
	if th == nil {
		t.Fatal("expected active thread in headless default state")
	}
	th.PendingApproval = &protocol.ApprovalRequest{
		ApprovalID: "apr-q-desk",
		SessionID:  th.ID,
		Kind:       protocol.ApprovalQuestion,
		Boundary:   protocol.BoundaryQuestion,
		Title:      "Setup wizard",
		Questions: []protocol.QuestionPrompt{
			{
				ID:         "mode",
				Header:     "Mode",
				Question:   "Choose mode",
				AllowOther: true,
				Options: []protocol.QuestionOption{
					{ID: "fast", Label: "Fast"},
					{ID: "thorough", Label: "Thorough"},
				},
			},
			{
				ID:           "note",
				Header:       "Note",
				Question:     "Extra notes",
				InitialValue: "default note",
				Skippable:    true,
			},
		},
	}

	app.syncQuestionDraftForApproval(th.PendingApproval)
	if app.questionApprovalID != "apr-q-desk" || app.questionStepIdx != 0 {
		t.Fatalf("unexpected initial question state: id=%q step=%d", app.questionApprovalID, app.questionStepIdx)
	}
	if app.questionOtherMap["note"] != "default note" {
		t.Fatalf("expected free-text initial_value prefilled, got %q", app.questionOtherMap["note"])
	}

	// Required question 0 is not yet answered.
	if isDesktopQuestionStepAnswered(th.PendingApproval.Questions[0], app.questionSelected["mode"], app.questionOtherMap["mode"]) {
		t.Fatal("expected required question 0 to be unanswered initially")
	}

	// Select option on step 0, advance to step 1, verify answers assembly.
	app.toggleQuestionOption(th.PendingApproval, th.PendingApproval.Questions[0], 0, "thorough")
	if !isDesktopQuestionStepAnswered(th.PendingApproval.Questions[0], app.questionSelected["mode"], "") {
		t.Fatal("expected question 0 to be answered after selecting option")
	}

	app.selectQuestionStep(th.PendingApproval, 1)
	if app.questionStepIdx != 1 || app.questionOtherSig.Peek() != "default note" {
		t.Fatalf("expected step 1 with prefilled signal, got step=%d text=%q", app.questionStepIdx, app.questionOtherSig.Peek())
	}
	app.questionOtherSig.Set("custom note")

	answers := app.buildDesktopQuestionAnswers(th.PendingApproval)
	if len(answers) != 2 {
		t.Fatalf("expected 2 answers, got %d", len(answers))
	}
	if answers[0].QuestionID != "mode" || len(answers[0].OptionIDs) != 1 || answers[0].OptionIDs[0] != "thorough" {
		t.Fatalf("unexpected answer[0]: %+v", answers[0])
	}
	if answers[1].QuestionID != "note" || answers[1].Other != "custom note" {
		t.Fatalf("unexpected answer[1]: %+v", answers[1])
	}

	// Submitting clears PendingApproval in headless local mode.
	app.resolveQuestion(false)
	if th.PendingApproval != nil {
		t.Fatalf("expected PendingApproval cleared after resolveQuestion, got %+v", th.PendingApproval)
	}
}

func TestSimultaneousInlineAndPeekQuestionDraftsIsolated(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	th := app.activeThread()
	if th == nil {
		t.Fatal("expected active thread")
	}
	inlineReq := &protocol.ApprovalRequest{
		ApprovalID: "apr-inline-A",
		SessionID:  th.ID,
		Kind:       protocol.ApprovalQuestion,
		Boundary:   protocol.BoundaryQuestion,
		Title:      "Inline Question A",
		Questions: []protocol.QuestionPrompt{
			{
				ID:         "qA",
				Header:     "Step A",
				Question:   "Pick option for Thread A",
				AllowOther: true,
				Options: []protocol.QuestionOption{
					{ID: "optA1", Label: "Alpha"},
					{ID: "optA2", Label: "Beta"},
				},
			},
		},
	}
	peekReq := protocol.ApprovalRequest{
		ApprovalID: "apr-peek-B",
		SessionID:  "sess-other-B",
		Kind:       protocol.ApprovalQuestion,
		Boundary:   protocol.BoundaryQuestion,
		Title:      "Peek Question B",
		Questions: []protocol.QuestionPrompt{
			{
				ID:         "qB1",
				Header:     "Step B1",
				Question:   "Pick option for Thread B",
				AllowOther: true,
				Options: []protocol.QuestionOption{
					{ID: "optB1", Label: "Gamma"},
					{ID: "optB2", Label: "Delta"},
				},
			},
			{
				ID:           "qB2",
				Header:       "Step B2",
				Question:     "Comment for Thread B",
				InitialValue: "init-B",
			},
		},
	}
	th.PendingApproval = inlineReq
	app.setAllPendingApprovals([]pendingApprovalItem{
		{
			HostID:       "host-local",
			SessionID:    "sess-other-B",
			SessionTitle: "Background Thread B",
			ProjectName:  "skein",
			Boundary:     protocol.BoundaryQuestion,
			Request:      peekReq,
		},
	})

	// 1. Edit Thread A's inline draft.
	app.syncQuestionDraftForApproval(inlineReq)
	app.toggleQuestionOption(inlineReq, inlineReq.Questions[0], 0, "optA2")
	draftA := app.questionDrafts["apr-inline-A"]
	if draftA == nil {
		t.Fatal("expected draftA created")
	}
	draftA.otherSig.Set("custom-A")
	draftA.otherMap["qA"] = "custom-A"

	// 2. Open Peek for Thread B, select an option, advance to step 1, and type into B.
	app.OpenPeekOverlay("apr-peek-B")
	app.syncQuestionDraftForApproval(&peekReq)
	app.toggleQuestionOption(&peekReq, peekReq.Questions[0], 0, "optB1")
	app.selectQuestionStep(&peekReq, 1)
	draftB := app.questionDrafts["apr-peek-B"]
	if draftB == nil {
		t.Fatal("expected draftB created")
	}
	draftB.otherSig.Set("custom-B")

	// 3. Thread A's inline draft must be 100% intact despite editing & stepping Thread B!
	if draftA.stepIdx != 0 {
		t.Fatalf("draftA.stepIdx corrupted: got %d, want 0", draftA.stepIdx)
	}
	if len(draftA.selected["qA"]) != 1 || !draftA.selected["qA"]["optA2"] {
		t.Fatalf("draftA selection corrupted: got %v", draftA.selected["qA"])
	}
	if draftA.otherMap["qA"] != "custom-A" || draftA.otherSig.Peek() != "custom-A" {
		t.Fatalf("draftA text corrupted: map=%q sig=%q", draftA.otherMap["qA"], draftA.otherSig.Peek())
	}

	// 4. Resolving Peek B clears ONLY draftB and leaves draftA intact.
	app.resolveQuestionForSession(peekReq.SessionID, "host-local", &peekReq, app.buildDesktopQuestionAnswers(&peekReq), false)
	if _, exists := app.questionDrafts["apr-peek-B"]; exists {
		t.Fatal("expected draftB cleared after resolving Peek B")
	}
	if _, exists := app.questionDrafts["apr-inline-A"]; !exists {
		t.Fatal("resolving Peek B must NOT clear inline draftA")
	}
	ansA := app.buildDesktopQuestionAnswers(inlineReq)
	if len(ansA) != 1 || len(ansA[0].OptionIDs) != 1 || ansA[0].OptionIDs[0] != "optA2" || ansA[0].Other != "custom-A" {
		t.Fatalf("unexpected inline Thread A answers after Peek B resolved: %+v", ansA)
	}
}

func TestQuestionCardSubmitGuardA11yBalancedParensAndNarrowRebuild(t *testing.T) {
	// 1. Balanced parentheses in Markdown link paths (e.g., docs/foo_(v2).md).
	paths := extractQuestionMentionedArtifacts("Please inspect [spec v2](docs/foo_(v2).md) and [notes](<plans/a (b)/c.md>).")
	if len(paths) != 2 || paths[0] != "docs/foo_(v2).md" || paths[1] != "plans/a (b)/c.md" {
		t.Fatalf("unexpected extracted artifact paths: %v", paths)
	}

	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	th := app.activeThread()
	if th == nil {
		t.Fatal("expected active thread")
	}
	req := &protocol.ApprovalRequest{
		ApprovalID: "apr-q-p1",
		SessionID:  th.ID,
		Kind:       protocol.ApprovalQuestion,
		Boundary:   protocol.BoundaryQuestion,
		Title:      "Choose strategy",
		Questions: []protocol.QuestionPrompt{
			{
				ID:         "q-single",
				Header:     "Single",
				Question:   "Select one strategy",
				AllowOther: true,
				Options: []protocol.QuestionOption{
					{ID: "", Label: "First unnamed option"},
					{ID: "", Label: "Second unnamed option"},
				},
			},
			{
				ID:          "q-multi",
				Header:      "Multi",
				Question:    "Select features",
				MultiSelect: true,
				Options: []protocol.QuestionOption{
					{ID: "f1", Label: "Feature One"},
					{ID: "f2", Label: "Feature Two"},
				},
			},
		},
	}
	th.PendingApproval = req
	app.notifyAll()

	tt := ui.NewTester(app.View, 1280, 860)

	// 2. Single-select option rows expose RoleRadio + Focusable even when opt.ID is empty.
	opt1, ok1 := tt.AccessByRole(ui.RoleRadio, "First unnamed option")
	opt2, ok2 := tt.AccessByRole(ui.RoleRadio, "Second unnamed option")
	if !ok1 || !ok2 {
		t.Fatalf("expected RoleRadio for both unnamed single-select options; access=%+v", tt.AccessAll())
	}
	if !opt1.Focusable || !opt2.Focusable {
		t.Fatalf("expected option rows Focusable; opt1=%+v opt2=%+v", opt1, opt2)
	}

	// 3. Pressing Enter inside empty Other TextInput on unanswered required step must NOT submit!
	otherPh := app.msgs().QuestionOtherPlaceholder()
	otherAcc, ok := tt.AccessByRole(ui.RoleTextField, otherPh)
	if !ok {
		for _, a := range tt.AccessAll() {
			if a.Role == ui.RoleTextField && a.Placeholder == otherPh {
				otherAcc = a
				ok = true
				break
			}
		}
	}
	if !ok {
		t.Fatalf("expected Other text input field (%q); access=%+v", otherPh, tt.AccessAll())
	}
	tt.ClickAt(ui.Point{X: otherAcc.Bounds.X + otherAcc.Bounds.W/2, Y: otherAcc.Bounds.Y + otherAcc.Bounds.H/2})
	tt.Key(0, ui.KeyEnter)
	if th.PendingApproval == nil {
		t.Fatal("pressing Enter on empty required step must NOT submit PendingApproval")
	}

	// 4. Unrelated timelineRev streaming bumps must NOT tear down focused Other TextInput.
	madeBeforeTimelineBump := tt.Stats().Made
	app.notifyTimeline()
	tt.Frame()
	if gotMade := tt.Stats().Made; gotMade != madeBeforeTimelineBump {
		t.Fatalf("unrelated timelineRev bump tore down question card nodes: made before=%d after=%d", madeBeforeTimelineBump, gotMade)
	}

	// 5. Switch to multi-select step 1 -> options expose RoleCheckBox.
	app.selectQuestionStep(req, 1)
	tt.Frame()
	if cb, ok := tt.AccessByRole(ui.RoleCheckBox, "Feature One"); !ok || !cb.Focusable {
		t.Fatalf("expected focusable RoleCheckBox for multi-select option; ok=%v cb=%+v", ok, cb)
	}
}
