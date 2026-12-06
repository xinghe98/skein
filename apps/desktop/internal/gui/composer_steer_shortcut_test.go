package gui_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/apps/desktop/internal/gui"
	"github.com/xinghe98/skein/internal/config"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

func newComposerSteerTestFixtures(t *testing.T) (*reviewMockServer, []protocol.Session) {
	t.Helper()
	now := time.Now().UTC()
	srv := newReviewMockServer()
	srv.projects = []protocol.Project{
		{ID: "proj-steer", HostID: srv.hostID, Name: "steerproj", RootPath: "/ws/steer", DefaultBranch: "main"},
	}
	srv.worktrees["proj-steer"] = []protocol.WorktreeInfo{
		{ID: "wt-steer", ProjectID: "proj-steer", Name: "main", Path: "/ws/steer", Branch: "main"},
	}
	sessions := []protocol.Session{
		{
			ID: "sess-steer-running", ProjectID: "proj-steer", HostID: srv.hostID, WorktreeID: "wt-steer",
			Title: "Running Steerable Thread", Harness: protocol.HarnessCodex, Status: protocol.SessionRunning,
			Capabilities: protocol.Capabilities{CanSteer: true, SupportsCancel: true},
			CreatedAt:    now, UpdatedAt: now,
		},
		{
			ID: "sess-steer-blocked", ProjectID: "proj-steer", HostID: srv.hostID, WorktreeID: "wt-steer",
			Title: "Running No-Steer Thread", Harness: protocol.HarnessCodex, Status: protocol.SessionRunning,
			Capabilities: protocol.Capabilities{CanSteer: false, SupportsCancel: true},
			CreatedAt:    now.Add(-1 * time.Minute), UpdatedAt: now,
		},
		{
			ID: "sess-steer-idle", ProjectID: "proj-steer", HostID: srv.hostID, WorktreeID: "wt-steer",
			Title: "Idle Thread", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle,
			Capabilities: protocol.Capabilities{CanSteer: true, SupportsCancel: true},
			CreatedAt:    now.Add(-2 * time.Minute), UpdatedAt: now,
		},
	}
	srv.sessions = sessions
	return srv, sessions
}

func TestComposerCtrlEnterSteerInVimInsertVimNormalAndStandardModes(t *testing.T) {
	t.Run("VimInsertAndNormalModes", func(t *testing.T) {
		srv, _ := newComposerSteerTestFixtures(t)
		pool := connectReviewPool(t, srv)

		app := gui.New(gui.Options{
			Headless:      true,
			InitialLocale: "en-US",
			Pool:          pool,
		})
		defer app.Close()

		// Explicitly disable Ctrl->Cmd fallback to verify explicit <C-Enter> binding works on all platforms (including macOS).
		app.Vim().SetCtrlCmdFallback(false)

		tt := ui.NewTester(app.View, 1440, 900)
		if !app.VimEnabled() {
			t.Fatal("expected Vim mode enabled by default")
		}

		// 1. Vim INSERT mode: Ctrl+Enter steers running thread via turn.steer (not turn.start).
		tt.Type("i")
		if app.Vim().Mode() != vim.ModeInsert || app.Vim().Context() != vim.CtxComposer {
			t.Fatalf("expected ModeInsert/CtxComposer, got %s/%s", app.Vim().Mode(), app.Vim().Context())
		}
		tt.Type("Interject from Vim Insert")
		tt.Key(ui.Ctrl, ui.KeyEnter)

		waitForCondition(t, tt, 3*time.Second, func() bool {
			srv.mu.Lock()
			n := len(srv.steeredCalls)
			srv.mu.Unlock()
			return n == 1 && tt.HasText("Interject from Vim Insert") && tt.HasText("↳ Steer")
		}, "Ctrl+Enter in Vim Insert mode dispatched turn.steer")

		srv.mu.Lock()
		if len(srv.startedTurns) != 0 || srv.steeredCalls[0].Instruction != "Interject from Vim Insert" {
			t.Fatalf("unexpected RPCs after Insert Ctrl+Enter: starts=%d steers=%+v", len(srv.startedTurns), srv.steeredCalls)
		}
		srv.mu.Unlock()
		if app.ComposerDraft() != "" {
			t.Fatalf("expected empty draft after Insert Ctrl+Enter steer, got %q", app.ComposerDraft())
		}

		// 2. Vim NORMAL mode inside CtxComposer: Ctrl+Enter steers running thread directly.
		tt.Type("i")
		tt.Type("Interject from Vim Normal")
		tt.Key(0, ui.KeyEscape)
		if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxComposer {
			t.Fatalf("expected ModeNormal/CtxComposer after Esc, got %s/%s", app.Vim().Mode(), app.Vim().Context())
		}
		tt.Key(ui.Ctrl, ui.KeyEnter)

		waitForCondition(t, tt, 3*time.Second, func() bool {
			srv.mu.Lock()
			n := len(srv.steeredCalls)
			srv.mu.Unlock()
			return n == 2 && tt.HasText("Interject from Vim Normal")
		}, "Ctrl+Enter in Vim Normal mode dispatched turn.steer")

		srv.mu.Lock()
		if len(srv.startedTurns) != 0 || srv.steeredCalls[1].Instruction != "Interject from Vim Normal" {
			t.Fatalf("unexpected RPCs after Normal Ctrl+Enter: starts=%d steers=%+v", len(srv.startedTurns), srv.steeredCalls)
		}
		srv.mu.Unlock()

		// 3. Running thread with CanSteer=false: empty draft shows Zeron circular Stop only; typing reveals enabled Queue pill; Ctrl+Enter and plain Enter directly queue to auto-steer after turn.
		if err := tt.Click("Running No-Steer Thread"); err != nil {
			t.Fatalf("select no-steer thread: %v", err)
		}
		if _, ok := tt.AccessByRole(ui.RoleButton, "Steer"); ok {
			t.Fatalf("expected no Steer button when CanSteer=false; texts=%v", tt.Texts())
		}
		if _, ok := tt.AccessByRole(ui.RoleButton, "Queue"); ok {
			t.Fatalf("expected Queue hidden while draft empty on !CanSteer (Zeron Stop morph); texts=%v", tt.Texts())
		}
		requireAccess(t, tt, ui.RoleButton, "Stop")
		tt.Type("i")
		tt.Type("Auto-steer via Ctrl+Enter")
		queueNoSteer := requireAccess(t, tt, ui.RoleButton, "Queue")
		if queueNoSteer.Disabled || !strings.Contains(queueNoSteer.Description, "automatically steers after this turn") {
			t.Fatalf("expected enabled Queue pill with auto-steer tooltip when draft is non-empty on !CanSteer: %+v", queueNoSteer)
		}
		tt.Key(ui.Ctrl, ui.KeyEnter)
		waitForCondition(t, tt, 3*time.Second, func() bool {
			srv.mu.Lock()
			n := len(srv.queuedCalls)
			srv.mu.Unlock()
			return n == 1 && tt.HasText("Queued (1)") && tt.HasText("Auto-steers after this turn") && tt.HasText("Auto-steer via Ctrl+Enter")
		}, "Ctrl+Enter on running !CanSteer thread dispatched turn.queue")

		if tt.HasText("does not support mid-turn steering") {
			t.Fatalf("unexpected unsupported-steer text after Ctrl+Enter; texts=%v", tt.Texts())
		}
		if _, ok := tt.AccessByRole(ui.RoleButton, "Steer now"); ok {
			t.Fatalf("expected no disabled Steer now button on !CanSteer queue tray")
		}
		requireAccess(t, tt, ui.RoleButton, "Remove")
		if app.ComposerDraft() != "" {
			t.Fatalf("expected empty draft after queueing via Ctrl+Enter, got %q", app.ComposerDraft())
		}
		if app.Vim().Mode() != vim.ModeInsert || app.Vim().Context() != vim.CtxComposer {
			t.Fatalf("expected composer to remain in INSERT mode for consecutive follow-ups, got %s/%s", app.Vim().Mode(), app.Vim().Context())
		}

		// Plain Enter in INSERT mode on !CanSteer also queues directly without error.
		tt.Type("Auto-steer via plain Enter")
		tt.Key(0, ui.KeyEnter)
		waitForCondition(t, tt, 3*time.Second, func() bool {
			srv.mu.Lock()
			n := len(srv.queuedCalls)
			srv.mu.Unlock()
			return n == 2 && tt.HasText("Queued (2)") && tt.HasText("Auto-steer via plain Enter")
		}, "plain Enter on running !CanSteer thread dispatched turn.queue")

		srv.mu.Lock()
		if len(srv.startedTurns) != 0 || len(srv.steeredCalls) != 2 ||
			srv.queuedCalls[0].Prompt != "Auto-steer via Ctrl+Enter" ||
			srv.queuedCalls[1].Prompt != "Auto-steer via plain Enter" {
			t.Fatalf("unexpected RPCs after !CanSteer submits: starts=%d steers=%d queued=%+v", len(srv.startedTurns), len(srv.steeredCalls), srv.queuedCalls)
		}
		srv.mu.Unlock()

		// Exit to timeline, switch to idle thread -> Ctrl+Enter starts turn normally.
		tt.Key(0, ui.KeyEscape)
		tt.Type(" k")
		if err := tt.Click("Idle Thread"); err != nil {
			t.Fatalf("select idle thread: %v", err)
		}
		tt.Type("i")
		tt.Type("Start turn via Ctrl+Enter")
		tt.Key(ui.Ctrl, ui.KeyEnter)

		waitForCondition(t, tt, 3*time.Second, func() bool {
			srv.mu.Lock()
			n := len(srv.startedTurns)
			srv.mu.Unlock()
			return n == 1 && srv.startedTurns[0].Prompt == "Start turn via Ctrl+Enter"
		}, "Ctrl+Enter on idle thread dispatched turn.start")
	})

	t.Run("StandardNonVimMode", func(t *testing.T) {
		homeDir := t.TempDir()
		cfgPath := filepath.Join(homeDir, config.ConfigFileName)
		if err := os.WriteFile(cfgPath, []byte("language = \"en-US\"\nvim_mode = false\n"), 0o600); err != nil {
			t.Fatalf("write config.toml: %v", err)
		}
		cfgMgr, diags, err := config.NewManager(homeDir)
		if err != nil || len(diags) != 0 {
			t.Fatalf("NewManager failed: err=%v diags=%+v", err, diags)
		}

		srv, _ := newComposerSteerTestFixtures(t)
		pool := connectReviewPool(t, srv)

		app := gui.New(gui.Options{
			Headless:      true,
			InitialLocale: "en-US",
			ConfigMgr:     cfgMgr,
			HomeDir:       homeDir,
			Pool:          pool,
		})
		defer app.Close()

		if app.VimEnabled() {
			t.Fatal("expected Vim mode disabled in Standard mode subtest")
		}

		tt := ui.NewTester(app.View, 1440, 900)

		// 1. Running steerable thread: type directly & press Ctrl+Enter -> single turn.steer RPC!
		tt.Type("Interject from Standard Mode")
		tt.Key(ui.Ctrl, ui.KeyEnter)

		waitForCondition(t, tt, 3*time.Second, func() bool {
			srv.mu.Lock()
			n := len(srv.steeredCalls)
			srv.mu.Unlock()
			return n == 1 && tt.HasText("Interject from Standard Mode") && tt.HasText("↳ Steer")
		}, "Ctrl+Enter in Standard mode dispatched turn.steer")

		srv.mu.Lock()
		if len(srv.steeredCalls) != 1 || len(srv.startedTurns) != 0 || srv.steeredCalls[0].Instruction != "Interject from Standard Mode" {
			t.Fatalf("expected exactly 1 steer RPC and 0 start RPCs, got steers=%+v starts=%+v", srv.steeredCalls, srv.startedTurns)
		}
		srv.mu.Unlock()
		if app.ComposerDraft() != "" {
			t.Fatalf("expected empty draft after Standard Ctrl+Enter steer, got %q", app.ComposerDraft())
		}

		// 2. Running non-steerable thread in Standard mode: Ctrl+Enter and primary Queue pill click directly queue to auto-steer after turn.
		if err := tt.Click("Running No-Steer Thread"); err != nil {
			t.Fatalf("select no-steer thread: %v", err)
		}
		tt.Type("Auto-steer Standard Ctrl+Enter")
		tt.Key(ui.Ctrl, ui.KeyEnter)
		waitForCondition(t, tt, 3*time.Second, func() bool {
			srv.mu.Lock()
			n := len(srv.queuedCalls)
			srv.mu.Unlock()
			return n == 1 && tt.HasText("Queued (1)") && tt.HasText("Auto-steers after this turn") && tt.HasText("Auto-steer Standard Ctrl+Enter")
		}, "Ctrl+Enter in Standard mode on !CanSteer dispatched turn.queue")

		if tt.HasText("does not support mid-turn steering") {
			t.Fatalf("unexpected unsupported-steer toast in Standard mode; texts=%v", tt.Texts())
		}
		if _, ok := tt.AccessByRole(ui.RoleButton, "Steer now"); ok {
			t.Fatalf("expected no Steer now button on !CanSteer queue tray in Standard mode")
		}
		if app.ComposerDraft() != "" {
			t.Fatalf("expected empty draft after Standard mode Ctrl+Enter queue, got %q", app.ComposerDraft())
		}

		// Clicking primary Queue pill in Standard mode also queues directly and keeps composer ready for typing.
		tt.Type("Auto-steer Standard Click")
		if err := tt.Click("Queue"); err != nil {
			t.Fatalf("click Queue pill in Standard mode: %v", err)
		}
		waitForCondition(t, tt, 3*time.Second, func() bool {
			srv.mu.Lock()
			n := len(srv.queuedCalls)
			srv.mu.Unlock()
			return n == 2 && tt.HasText("Queued (2)") && tt.HasText("Auto-steer Standard Click")
		}, "clicking Queue pill in Standard mode on !CanSteer dispatched turn.queue")

		srv.mu.Lock()
		if len(srv.startedTurns) != 0 || len(srv.steeredCalls) != 1 ||
			srv.queuedCalls[0].Prompt != "Auto-steer Standard Ctrl+Enter" ||
			srv.queuedCalls[1].Prompt != "Auto-steer Standard Click" {
			t.Fatalf("unexpected RPCs in Standard mode !CanSteer: starts=%d steers=%d queued=%+v", len(srv.startedTurns), len(srv.steeredCalls), srv.queuedCalls)
		}
		srv.mu.Unlock()

		// 3. Idle thread in Standard mode: type prompt, Ctrl+Enter starts turn.
		if err := tt.Click("Idle Thread"); err != nil {
			t.Fatalf("select idle thread: %v", err)
		}
		tt.Type("Idle submit from Standard Ctrl+Enter")
		tt.Key(ui.Ctrl, ui.KeyEnter)

		waitForCondition(t, tt, 3*time.Second, func() bool {
			srv.mu.Lock()
			n := len(srv.startedTurns)
			srv.mu.Unlock()
			return n == 1 && srv.startedTurns[0].Prompt == "Idle submit from Standard Ctrl+Enter"
		}, "Ctrl+Enter on idle thread in Standard mode dispatched turn.start")
	})
}

func TestComposerSteerButtonAndHintsBilingual(t *testing.T) {
	cases := []struct {
		locale               string
		stopBtn              string
		steerBtn             string
		queueBtn             string
		sendBtn              string
		steerTooltip         string
		queueTooltip         string
		sendTooltip          string
		sendAfterTurnTooltip string
		autoSteerHint        string
		steerNowBtn          string
		removeBtn            string
		forbiddenUnsupported string
		idleHint             string
		noSteerTitle         string
		idleTitle            string
	}{
		{
			locale:               "en-US",
			stopBtn:              "Stop",
			steerBtn:             "Steer",
			queueBtn:             "Queue",
			sendBtn:              "Send",
			steerTooltip:         "Steer the active turn",
			queueTooltip:         "Queue for after this turn",
			sendTooltip:          "Enter",
			sendAfterTurnTooltip: "automatically steers after this turn",
			autoSteerHint:        "Auto-steers after this turn",
			steerNowBtn:          "Steer now",
			removeBtn:            "Remove",
			forbiddenUnsupported: "does not support mid-turn steering",
			idleHint:             "Enter to send · Shift+Enter for newline",
			noSteerTitle:         "Running No-Steer Thread",
			idleTitle:            "Idle Thread",
		},
		{
			locale:               "zh-CN",
			stopBtn:              "停止",
			steerBtn:             "引导",
			queueBtn:             "排队",
			sendBtn:              "发送",
			steerTooltip:         "引导当前轮次",
			queueTooltip:         "排队，本轮结束后发送",
			sendTooltip:          "Enter",
			sendAfterTurnTooltip: "本轮结束后自动引导",
			autoSteerHint:        "本轮结束后自动引导",
			steerNowBtn:          "立即引导",
			removeBtn:            "移除",
			forbiddenUnsupported: "不支持中途引导",
			idleHint:             "Enter 发送 · Shift+Enter 换行",
			noSteerTitle:         "Running No-Steer Thread",
			idleTitle:            "Idle Thread",
		},
	}

	assertZeronCircle := func(t *testing.T, locale, name string, b ui.Rect) {
		t.Helper()
		if b.W < 27 || b.W > 29 || b.H < 27 || b.H > 29 {
			t.Fatalf("[%s] expected Zeron 28x28 circular button %q, got bounds=%+v", locale, name, b)
		}
	}
	assertZeronLabeledPill := func(t *testing.T, locale, name string, b ui.Rect) {
		t.Helper()
		if b.H < 27 || b.H > 29 || b.W <= b.H+10 {
			t.Fatalf("[%s] expected Zeron 28px labeled pill %q (W > H+10), got bounds=%+v", locale, name, b)
		}
	}

	for _, tc := range cases {
		t.Run(tc.locale, func(t *testing.T) {
			srv, _ := newComposerSteerTestFixtures(t)
			pool := connectReviewPool(t, srv)

			app := gui.New(gui.Options{
				Headless:      true,
				InitialLocale: tc.locale,
				Pool:          pool,
			})
			defer app.Close()

			tt := ui.NewTester(app.View, 1440, 900)

			// Running with empty draft: Zeron stopping() morphs to a single 28x28 circular Stop button.
			if tt.HasText(tc.idleHint) {
				t.Fatalf("[%s] expected enter hint hidden while running; texts=%v", tc.locale, tt.Texts())
			}
			stopAcc := requireAccess(t, tt, ui.RoleButton, tc.stopBtn)
			if stopAcc.Disabled {
				t.Fatalf("[%s] expected %q enabled while running: %+v", tc.locale, tc.stopBtn, stopAcc)
			}
			assertZeronCircle(t, tc.locale, tc.stopBtn, stopAcc.Bounds)
			if _, ok := tt.AccessByRole(ui.RoleButton, tc.steerBtn); ok {
				t.Fatalf("[%s] expected Steer hidden when running with empty draft (Zeron morph)", tc.locale)
			}
			if _, ok := tt.AccessByRole(ui.RoleButton, tc.queueBtn); ok {
				t.Fatalf("[%s] expected Queue hidden when running with empty draft (Zeron morph)", tc.locale)
			}

			// Typing draft reveals secondary Stop circle + Queue pill + primary labeled Steer pill (distinct from idle Send without hovering).
			tt.Type("i")
			tt.Type("draft")
			steerAcc := requireAccess(t, tt, ui.RoleButton, tc.steerBtn)
			if steerAcc.Disabled {
				t.Fatalf("[%s] expected %q enabled with non-empty draft: %+v", tc.locale, tc.steerBtn, steerAcc)
			}
			assertZeronLabeledPill(t, tc.locale, tc.steerBtn, steerAcc.Bounds)
			if !tt.HasText(tc.steerBtn) {
				t.Fatalf("[%s] expected visible Steer text %q on primary pill without hovering; texts=%v", tc.locale, tc.steerBtn, tt.Texts())
			}
			if !strings.Contains(steerAcc.Description, tc.steerTooltip) || !strings.Contains(steerAcc.Description, "↵") {
				t.Fatalf("[%s] expected steer tooltip containing %q and dynamic keycap, got %q", tc.locale, tc.steerTooltip, steerAcc.Description)
			}
			queueAcc := requireAccess(t, tt, ui.RoleButton, tc.queueBtn)
			if queueAcc.Disabled {
				t.Fatalf("[%s] expected %q enabled with non-empty draft: %+v", tc.locale, tc.queueBtn, queueAcc)
			}
			if !strings.Contains(queueAcc.Description, tc.queueTooltip) || !strings.Contains(queueAcc.Description, "↵") {
				t.Fatalf("[%s] expected queue tooltip containing %q and dynamic keycap, got %q", tc.locale, tc.queueTooltip, queueAcc.Description)
			}
			tt.Key(0, ui.KeyEscape)
			tt.Type("dd")

			// Running non-steerable thread: empty draft morphs to circular Stop (no Steer or Queue); typing reveals primary labeled Queue pill with auto-steer tooltip.
			tt.Type(" k")
			if err := tt.Click(tc.noSteerTitle); err != nil {
				t.Fatalf("[%s] click %q: %v", tc.locale, tc.noSteerTitle, err)
			}
			noSteerStop := requireAccess(t, tt, ui.RoleButton, tc.stopBtn)
			assertZeronCircle(t, tc.locale, tc.stopBtn, noSteerStop.Bounds)
			if _, ok := tt.AccessByRole(ui.RoleButton, tc.steerBtn); ok {
				t.Fatalf("[%s] expected no disabled %q button when CanSteer=false", tc.locale, tc.steerBtn)
			}
			if _, ok := tt.AccessByRole(ui.RoleButton, tc.queueBtn); ok {
				t.Fatalf("[%s] expected %q hidden when draft empty on CanSteer=false (Zeron Stop morph)", tc.locale, tc.queueBtn)
			}
			if tt.HasText(tc.forbiddenUnsupported) {
				t.Fatalf("[%s] forbidden unsupported-steer copy rendered: texts=%v", tc.locale, tt.Texts())
			}

			// Typing draft reveals secondary Stop circle + enabled primary labeled Queue pill (distinct from idle Send & Steer without hovering).
			tt.Type("i")
			tt.Type("follow up")
			noSteerQueue := requireAccess(t, tt, ui.RoleButton, tc.queueBtn)
			if noSteerQueue.Disabled {
				t.Fatalf("[%s] expected %q enabled when CanSteer=false with draft: %+v", tc.locale, tc.queueBtn, noSteerQueue)
			}
			assertZeronLabeledPill(t, tc.locale, tc.queueBtn, noSteerQueue.Bounds)
			if !tt.HasText(tc.queueBtn) {
				t.Fatalf("[%s] expected visible Queue text %q on primary pill without hovering; texts=%v", tc.locale, tc.queueBtn, tt.Texts())
			}
			if !strings.Contains(noSteerQueue.Description, tc.sendAfterTurnTooltip) || !strings.Contains(noSteerQueue.Description, "↵") {
				t.Fatalf("[%s] expected auto-steer tooltip containing %q and dynamic keycap, got %q", tc.locale, tc.sendAfterTurnTooltip, noSteerQueue.Description)
			}
			if !tt.HasText(tc.autoSteerHint) {
				t.Fatalf("[%s] expected subtle muted %q cue while typing draft on !CanSteer; texts=%v", tc.locale, tc.autoSteerHint, tt.Texts())
			}
			if strings.Contains(noSteerQueue.Description, tc.forbiddenUnsupported) || tt.HasText(tc.forbiddenUnsupported) {
				t.Fatalf("[%s] forbidden unsupported-steer copy rendered: desc=%q texts=%v", tc.locale, noSteerQueue.Description, tt.Texts())
			}
			if _, ok := tt.AccessByRole(ui.RoleButton, tc.steerBtn); ok {
				t.Fatalf("[%s] expected no disabled %q button when CanSteer=false with draft", tc.locale, tc.steerBtn)
			}

			// Clicking Queue pill sends via turn.queue and shows auto-steer Queue Tray (with #1 numbering, omitting Steer now).
			if err := tt.Click(tc.queueBtn); err != nil {
				t.Fatalf("[%s] click %q on !CanSteer thread: %v", tc.locale, tc.queueBtn, err)
			}
			waitForCondition(t, tt, 3*time.Second, func() bool {
				srv.mu.Lock()
				n := len(srv.queuedCalls)
				srv.mu.Unlock()
				return n == 1 && tt.HasText(tc.autoSteerHint) && tt.HasText("#1") && tt.HasText("follow up")
			}, "clicking Queue pill on running !CanSteer queues with auto-steer hint and #1 numbering")

			if _, ok := tt.AccessByRole(ui.RoleButton, tc.steerNowBtn); ok {
				t.Fatalf("[%s] expected no %q button in Queue Tray when CanSteer=false", tc.locale, tc.steerNowBtn)
			}
			requireAccess(t, tt, ui.RoleButton, tc.removeBtn)
			if tt.HasText(tc.forbiddenUnsupported) {
				t.Fatalf("[%s] forbidden unsupported-steer copy rendered after send; texts=%v", tc.locale, tt.Texts())
			}
			srv.mu.Lock()
			if len(srv.startedTurns) != 0 || len(srv.steeredCalls) != 0 {
				t.Fatalf("[%s] expected 0 turn.start/turn.steer on !CanSteer click, got starts=%d steers=%d", tc.locale, len(srv.startedTurns), len(srv.steeredCalls))
			}
			srv.mu.Unlock()

			// Exit to timeline, then select idle thread: 28x28 circular Send button (no "Send ↵" text), disabled when empty, enabled with draft.
			tt.Key(0, ui.KeyEscape)
			tt.Type(" k")
			if err := tt.Click(tc.idleTitle); err != nil {
				t.Fatalf("[%s] click %q: %v", tc.locale, tc.idleTitle, err)
			}
			if !tt.HasText(tc.idleHint) {
				t.Fatalf("[%s] expected idle hint %q; texts=%v", tc.locale, tc.idleHint, tt.Texts())
			}
			if tt.HasText(tc.sendBtn + " ↵") {
				t.Fatalf("[%s] Zeron send button must be icon-only circle, not %q text; texts=%v", tc.locale, tc.sendBtn+" ↵", tt.Texts())
			}
			sendAcc := requireAccess(t, tt, ui.RoleButton, tc.sendBtn)
			if !sendAcc.Disabled {
				t.Fatalf("[%s] expected idle %q disabled when draft is empty: %+v", tc.locale, tc.sendBtn, sendAcc)
			}
			assertZeronCircle(t, tc.locale, tc.sendBtn, sendAcc.Bounds)
			if !strings.Contains(sendAcc.Description, tc.sendTooltip) {
				t.Fatalf("[%s] expected idle send tooltip containing %q, got %q", tc.locale, tc.sendTooltip, sendAcc.Description)
			}

			tt.Type("i")
			tt.Type("hello")
			sendAcc = requireAccess(t, tt, ui.RoleButton, tc.sendBtn)
			if sendAcc.Disabled {
				t.Fatalf("[%s] expected idle %q enabled with non-empty draft: %+v", tc.locale, tc.sendBtn, sendAcc)
			}
			assertZeronCircle(t, tc.locale, tc.sendBtn, sendAcc.Bounds)
		})
	}
}

func TestQueueTrayNumberingBoundedScrollAndSyncLockout(t *testing.T) {
	srv, _ := newComposerSteerTestFixtures(t)
	pool := connectReviewPool(t, srv)

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1280, 760)
	// Push 8 queued turns onto the running steerable session to verify #1/#2 numbering and bounded 180px scroll height.
	for i := 1; i <= 8; i++ {
		srv.pushEvent("sess-steer-running", "", protocol.EventTurnQueued, protocol.TurnQueuedPayload{
			QueueID:   fmt.Sprintf("q-bound-%d", i),
			SessionID: "sess-steer-running",
			Prompt:    fmt.Sprintf("Queued follow-up task %d", i),
			Action:    "queued",
			Position:  i,
		})
	}
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return tt.HasText("Queued (8)") && tt.HasText("#1") && tt.HasText("#2")
	}, "8 queued turns rendered with #1/#2 numbering")

	headerRect, okHdr := tt.Find("Queued (8)")
	if !okHdr {
		t.Fatalf("missing Queue Tray header 'Queued (8)'; texts=%v", tt.Texts())
	}
	composerInput := requireAccess(t, tt, ui.RoleTextField, "Send")
	// Tray header + bounded 180px scroll container + padding must stay compact above composer (<= 240px total).
	trayHeight := composerInput.Bounds.Y - headerRect.Y
	if trayHeight > 260 {
		t.Fatalf("expected Queue Tray bounded by MaxHeight(180) scroll container, got header-to-composer span %.1fpx (>260px)", trayHeight)
	}

	// Verify Steer now and Remove buttons are enabled while live.
	steerNowAcc := requireAccess(t, tt, ui.RoleButton, "Steer now")
	removeAcc := requireAccess(t, tt, ui.RoleButton, "Remove")
	if steerNowAcc.Disabled || removeAcc.Disabled {
		t.Fatalf("expected Steer now and Remove enabled when live; steer=%+v remove=%+v", steerNowAcc, removeAcc)
	}

	// Simulate reconnect with server ahead while events.replay blocks -> PhaseSyncingSeq disables Steer now & Remove.
	gate := make(chan struct{})
	srv.mu.Lock()
	srv.replayGate = gate
	srv.mu.Unlock()
	srv.seq.Add(5)
	_ = pool.DisconnectHost(srv.hostID)
	reconnDone := make(chan error, 1)
	go func() {
		reconnDone <- pool.ConnectHost(context.Background(), srv.hostID)
	}()
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return pool.IsSyncing(srv.hostID)
	}, "host entered PhaseSyncingSeq")
	tt.Frame()
	steerSync := requireAccess(t, tt, ui.RoleButton, "Steer now")
	remSync := requireAccess(t, tt, ui.RoleButton, "Remove")
	if !steerSync.Disabled || !remSync.Disabled {
		t.Fatalf("expected Steer now and Remove disabled while host syncing; steer=%+v remove=%+v", steerSync, remSync)
	}

	// Release replay gate -> reconnect completes and buttons unlock cleanly.
	close(gate)
	if err := <-reconnDone; err != nil {
		t.Fatalf("reconnect after replay gate: %v", err)
	}
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return !pool.IsSyncing(srv.hostID)
	}, "host returned to live after replay")
	tt.Frame()
	if acc := requireAccess(t, tt, ui.RoleButton, "Steer now"); acc.Disabled {
		t.Fatalf("expected Steer now unlocked after sync completes: %+v", acc)
	}
}
