package gui_test

import (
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

		// 3. Running thread with CanSteer=false: Ctrl+Enter shows unsupported-steer toast and preserves draft.
		if err := tt.Click("Running No-Steer Thread"); err != nil {
			t.Fatalf("select no-steer thread: %v", err)
		}
		tt.Type("i")
		tt.Type("Blocked Ctrl+Enter steer")
		tt.Key(ui.Ctrl, ui.KeyEnter)
		tt.Frame()
		if !tt.HasText("does not support mid-turn steering") {
			t.Fatalf("expected unsupported-steer toast on Ctrl+Enter; texts=%v", tt.Texts())
		}
		if app.ComposerDraft() != "Blocked Ctrl+Enter steer" {
			t.Fatalf("expected draft preserved when steer unsupported, got %q", app.ComposerDraft())
		}

		// Clear draft, exit to timeline, switch to idle thread -> Ctrl+Enter starts turn normally.
		tt.Key(0, ui.KeyEscape)
		tt.Type("dd")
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

		// 2. Running non-steerable thread in Standard mode: Ctrl+Enter shows toast & keeps draft.
		if err := tt.Click("Running No-Steer Thread"); err != nil {
			t.Fatalf("select no-steer thread: %v", err)
		}
		tt.Type("Blocked Standard Ctrl+Enter")
		tt.Key(ui.Ctrl, ui.KeyEnter)
		tt.Frame()
		if !tt.HasText("does not support mid-turn steering") {
			t.Fatalf("expected unsupported-steer toast in Standard mode; texts=%v", tt.Texts())
		}
		if app.ComposerDraft() != "Blocked Standard Ctrl+Enter" {
			t.Fatalf("expected draft preserved in Standard mode, got %q", app.ComposerDraft())
		}

		// 3. Idle thread in Standard mode: clear draft, type prompt, Ctrl+Enter starts turn.
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Key(0, ui.KeyBackspace)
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
		locale       string
		steerBtn     string
		queueBtn     string
		sendBtn      string
		steerTooltip string
		queueTooltip string
		sendTooltip  string
		idleHint     string
		noSteerTitle string
		idleTitle    string
	}{
		{
			locale:       "en-US",
			steerBtn:     "Steer",
			queueBtn:     "Queue",
			sendBtn:      "Send ↵",
			steerTooltip: "Steer the active turn",
			queueTooltip: "Queue for after this turn",
			sendTooltip:  "Enter",
			idleHint:     "Enter to send · Shift+Enter for newline",
			noSteerTitle: "Running No-Steer Thread",
			idleTitle:    "Idle Thread",
		},
		{
			locale:       "zh-CN",
			steerBtn:     "引导",
			queueBtn:     "排队",
			sendBtn:      "发送 ↵",
			steerTooltip: "引导当前轮次",
			queueTooltip: "排队，本轮结束后发送",
			sendTooltip:  "Enter",
			idleHint:     "Enter 发送 · Shift+Enter 换行",
			noSteerTitle: "Running No-Steer Thread",
			idleTitle:    "Idle Thread",
		},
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

			// S6: Running hides bottom enter hint; Steer button embeds dynamic keycap and Queue tooltip surfaces dynamic keycap.
			if tt.HasText(tc.idleHint) {
				t.Fatalf("[%s] expected enter hint hidden while running; texts=%v", tc.locale, tt.Texts())
			}
			steerAcc := requireAccess(t, tt, ui.RoleButton, tc.steerBtn)
			if !steerAcc.Disabled {
				t.Fatalf("[%s] expected %q disabled when draft is empty: %+v", tc.locale, tc.steerBtn, steerAcc)
			}
			if !strings.Contains(steerAcc.Description, tc.steerTooltip) || !strings.Contains(steerAcc.Description, "↵") {
				t.Fatalf("[%s] expected steer tooltip containing %q and dynamic keycap, got %q", tc.locale, tc.steerTooltip, steerAcc.Description)
			}
			queueAcc := requireAccess(t, tt, ui.RoleButton, tc.queueBtn)
			if !strings.Contains(queueAcc.Description, tc.queueTooltip) || !strings.Contains(queueAcc.Description, "↵") {
				t.Fatalf("[%s] expected queue tooltip containing %q and dynamic keycap, got %q", tc.locale, tc.queueTooltip, queueAcc.Description)
			}

			// Typing draft enables btn-send-turn.
			tt.Type("i")
			tt.Type("draft")
			steerAcc = requireAccess(t, tt, ui.RoleButton, tc.steerBtn)
			if steerAcc.Disabled {
				t.Fatalf("[%s] expected %q enabled with non-empty draft: %+v", tc.locale, tc.steerBtn, steerAcc)
			}
			tt.Key(0, ui.KeyEscape)
			tt.Type("dd")
			tt.Type(" k")

			// Running non-steerable thread: btn-send-turn stays disabled.
			if err := tt.Click(tc.noSteerTitle); err != nil {
				t.Fatalf("[%s] click %q: %v", tc.locale, tc.noSteerTitle, err)
			}
			noSteerAcc := requireAccess(t, tt, ui.RoleButton, tc.steerBtn)
			if !noSteerAcc.Disabled {
				t.Fatalf("[%s] expected %q disabled when CanSteer=false: %+v", tc.locale, tc.steerBtn, noSteerAcc)
			}

			// Idle thread: btn-send-turn displays Send ↵ / 发送 ↵ and clean idle enter hint.
			if err := tt.Click(tc.idleTitle); err != nil {
				t.Fatalf("[%s] click %q: %v", tc.locale, tc.idleTitle, err)
			}
			if !tt.HasText(tc.idleHint) {
				t.Fatalf("[%s] expected idle hint %q; texts=%v", tc.locale, tc.idleHint, tt.Texts())
			}
			sendAcc := requireAccess(t, tt, ui.RoleButton, tc.sendBtn)
			if !strings.Contains(sendAcc.Description, tc.sendTooltip) {
				t.Fatalf("[%s] expected idle send tooltip containing %q, got %q", tc.locale, tc.sendTooltip, sendAcc.Description)
			}
		})
	}
}
