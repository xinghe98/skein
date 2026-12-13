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
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestDesktopNotifierHeadlessFilteringBoundsAndSanitization(t *testing.T) {
	def := gui.DefaultDesktopNotifyConfig()
	if !def.Enabled || !def.OnApproval || !def.OnInput || !def.OnDone || !def.OnError || !def.OnPeerAlert {
		t.Fatalf("DefaultDesktopNotifyConfig() = %+v, want all true", def)
	}

	mapped := gui.DesktopNotifyConfigFromAppConfig(config.NotificationsConfig{
		DesktopEnabled:    true,
		NotifyOnApproval:  false,
		NotifyOnInput:     true,
		NotifyOnDone:      false,
		NotifyOnError:     true,
		NotifyOnPeerAlert: false,
	})
	if !mapped.Enabled || mapped.OnApproval || !mapped.OnInput || mapped.OnDone || !mapped.OnError || mapped.OnPeerAlert {
		t.Fatalf("DesktopNotifyConfigFromAppConfig() = %+v, unexpected mapping", mapped)
	}

	notifier := gui.NewDesktopNotifier(def, true)
	if !notifier.IsHeadless() {
		t.Fatal("expected IsHeadless() == true")
	}

	start := time.Now()
	allKinds := []gui.DesktopNotifyKind{
		gui.DesktopNotifyApproval,
		gui.DesktopNotifyInput,
		gui.DesktopNotifyDone,
		gui.DesktopNotifyError,
		gui.DesktopNotifyPeerAlert,
	}
	for _, k := range allKinds {
		notifier.Notify(gui.DesktopNotification{
			Kind:      k,
			Title:     "Title " + string(k),
			Body:      "Body " + string(k),
			SessionID: "sess-1",
			HostID:    "host-1",
		})
	}
	notifier.Notify(gui.DesktopNotification{
		Kind:  gui.DesktopNotifyKind("invalid"),
		Title: "Ignored",
		Body:  "Ignored",
	})
	if elapsed := time.Since(start); elapsed > 200*time.Millisecond {
		t.Fatalf("headless Notify blocked unexpectedly for %v", elapsed)
	}

	got := notifier.RecentNotifications()
	if len(got) != len(allKinds) {
		t.Fatalf("RecentNotifications() len = %d, want %d (%+v)", len(got), len(allKinds), got)
	}
	for i, k := range allKinds {
		if got[i].Kind != k {
			t.Fatalf("RecentNotifications()[%d].Kind = %q, want %q", i, got[i].Kind, k)
		}
	}

	// Defensive copy check.
	got[0].Title = "mutated"
	if again := notifier.RecentNotifications(); again[0].Title == "mutated" {
		t.Fatal("RecentNotifications() did not return a defensive copy")
	}

	// Master toggle off silences everything.
	notifier.ClearRecentNotifications()
	notifier.SetConfig(gui.DesktopNotifyConfig{
		Enabled:     false,
		OnApproval:  true,
		OnInput:     true,
		OnDone:      true,
		OnError:     true,
		OnPeerAlert: true,
	})
	for _, k := range allKinds {
		if notifier.ShouldNotify(k) {
			t.Fatalf("ShouldNotify(%q) = true with Enabled=false, want false", k)
		}
		notifier.Notify(gui.DesktopNotification{Kind: k, Title: "Muted", Body: "Muted"})
	}
	if len(notifier.RecentNotifications()) != 0 {
		t.Fatalf("expected 0 notifications when master toggle off, got %+v", notifier.RecentNotifications())
	}

	// Per-event selective filtering.
	notifier.SetConfig(gui.DesktopNotifyConfig{
		Enabled:     true,
		OnApproval:  false,
		OnInput:     true,
		OnDone:      false,
		OnError:     false,
		OnPeerAlert: true,
	})
	for _, k := range allKinds {
		notifier.Notify(gui.DesktopNotification{Kind: k, Title: "T", Body: "B"})
	}
	got = notifier.RecentNotifications()
	if len(got) != 2 || got[0].Kind != gui.DesktopNotifyInput || got[1].Kind != gui.DesktopNotifyPeerAlert {
		t.Fatalf("selective filtering got %+v, want [input, peer_alert]", got)
	}

	// Sanitization: drop all-blank/control-only, fallback empty title to "Skein",
	// strip control chars / newlines, and cap long text cleanly.
	notifier.ClearRecentNotifications()
	notifier.SetConfig(gui.DefaultDesktopNotifyConfig())
	notifier.Notify(gui.DesktopNotification{Kind: gui.DesktopNotifyDone, Title: "   \n\t\x00 ", Body: "  \r\n\x1b "})
	if len(notifier.RecentNotifications()) != 0 {
		t.Fatalf("expected blank/control-only notification to be dropped, got %+v", notifier.RecentNotifications())
	}

	longBody := strings.Repeat("a", 300)
	notifier.Notify(gui.DesktopNotification{
		Kind:      gui.DesktopNotifyApproval,
		Title:     " \t\r\n ",
		Body:      "curl\x00 https://example.com\n\t--silent  " + longBody,
		SessionID: " sess-42 ",
		HostID:    " host-9 ",
		Boundary:  " network ",
	})
	got = notifier.RecentNotifications()
	if len(got) != 1 {
		t.Fatalf("expected 1 sanitized notification, got %d", len(got))
	}
	if got[0].Title != "Skein" {
		t.Fatalf("empty title fallback = %q, want %q", got[0].Title, "Skein")
	}
	if strings.ContainsAny(got[0].Body, "\x00\r\n\t") {
		t.Fatalf("sanitized body retained control/whitespace chars: %q", got[0].Body)
	}
	if !strings.HasSuffix(got[0].Body, "…") || len([]rune(got[0].Body)) > 240 {
		t.Fatalf("expected sanitized body truncated to <=240 runes with ellipsis, len=%d body=%q", len([]rune(got[0].Body)), got[0].Body)
	}
	if got[0].SessionID != "sess-42" || got[0].HostID != "host-9" || got[0].Boundary != "network" {
		t.Fatalf("expected trimmed metadata, got %+v", got[0])
	}

	// Bounded 64-entry history keeps the latest entries.
	notifier.ClearRecentNotifications()
	for i := 0; i < 80; i++ {
		kind := gui.DesktopNotifyDone
		if i%2 == 1 {
			kind = gui.DesktopNotifyError
		}
		notifier.Notify(gui.DesktopNotification{
			Kind:  kind,
			Title: "Item",
			Body:  strings.Repeat("x", (i%5)+1),
		})
	}
	recent := notifier.RecentNotifications()
	if len(recent) != 64 {
		t.Fatalf("bounded RecentNotifications() len = %d, want 64", len(recent))
	}
	if recent[0].Kind != gui.DesktopNotifyDone || recent[63].Kind != gui.DesktopNotifyError {
		t.Fatalf("unexpected bounded history endpoints: first=%q last=%q", recent[0].Kind, recent[63].Kind)
	}
}

func TestDesktopNotifierConfigReloadAndSettingsPersistence(t *testing.T) {
	homeDir := t.TempDir()
	cfgPath := filepath.Join(homeDir, config.ConfigFileName)
	initialTOML := `language = "en-US"

[notifications]
desktop_enabled = true
notify_on_approval = true
notify_on_input = false
notify_on_done = true
notify_on_error = true
notify_on_peer_alert = false
`
	if err := os.WriteFile(cfgPath, []byte(initialTOML), 0o600); err != nil {
		t.Fatalf("write config.toml: %v", err)
	}
	cfgMgr, diags, err := config.NewManager(homeDir)
	if err != nil || len(diags) != 0 {
		t.Fatalf("config.NewManager failed: err=%v diags=%+v", err, diags)
	}

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		ConfigMgr:     cfgMgr,
		HomeDir:       homeDir,
	})
	defer app.Close()

	gotCfg := app.DesktopNotifier().Config()
	if !gotCfg.Enabled || !gotCfg.OnApproval || gotCfg.OnInput || !gotCfg.OnDone || !gotCfg.OnError || gotCfg.OnPeerAlert {
		t.Fatalf("initial DesktopNotifier config mismatch: %+v", gotCfg)
	}

	// Hot-reload after editing config.toml on disk.
	updatedTOML := `language = "en-US"

[notifications]
desktop_enabled = true
notify_on_approval = true
notify_on_input = true
notify_on_done = true
notify_on_error = true
notify_on_peer_alert = true
`
	if err := os.WriteFile(cfgPath, []byte(updatedTOML), 0o600); err != nil {
		t.Fatalf("rewrite config.toml: %v", err)
	}
	app.ReloadConfigs()
	gotCfg = app.DesktopNotifier().Config()
	if !gotCfg.Enabled || !gotCfg.OnInput || !gotCfg.OnPeerAlert {
		t.Fatalf("reloaded DesktopNotifier config mismatch: %+v", gotCfg)
	}

	// Open Settings and toggle switches via Search + General page; verify persistence.
	tt := ui.NewTester(app.View, 1380, 1100)
	tt.Key(ui.Cmd, ui.KeyComma)
	clickByRole(t, tt, ui.RoleTab, "General")

	// Search settings for "Peer Alerts" and toggle it OFF.
	if err := tt.Click("Filter settings…"); err != nil {
		t.Fatalf("focus settings search input: %v", err)
	}
	tt.Type("Peer Alerts")
	tt.Frame()
	if !tt.HasText("Peer Alerts") {
		t.Fatalf("expected Settings search to surface Peer Alerts; texts=%v", tt.Texts())
	}
	clickByRole(t, tt, ui.RoleSwitch, "Peer Alerts")
	if app.DesktopNotifier().Config().OnPeerAlert {
		t.Fatal("expected OnPeerAlert toggled to false")
	}

	// Clear search and test toggling System Notifications master switch via UI & ActionRegistry.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if err := app.Vim().Registry().Execute("ui.toggle_desktop_notify", nil); err != nil {
		t.Fatalf("execute ui.toggle_desktop_notify: %v", err)
	}
	tt.Frame()
	if app.DesktopNotifier().Config().Enabled {
		t.Fatal("expected DesktopNotifier Enabled toggled to false by action")
	}

	diskBytes, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read persisted config.toml: %v", err)
	}
	disk := string(diskBytes)
	for _, want := range []string{"notify_on_peer_alert = false", "desktop_enabled = false"} {
		if !strings.Contains(disk, want) {
			t.Fatalf("persisted config.toml missing %q:\n%s", want, disk)
		}
	}

	// Reload into a fresh App and verify persisted values survive restart.
	reloadedMgr, diags, err := config.NewManager(homeDir)
	if err != nil || len(diags) != 0 {
		t.Fatalf("reloaded config.NewManager failed: err=%v diags=%+v", err, diags)
	}
	app2 := gui.New(gui.Options{
		Headless:  true,
		ConfigMgr: reloadedMgr,
		HomeDir:   homeDir,
	})
	defer app2.Close()

	gotCfg2 := app2.DesktopNotifier().Config()
	if gotCfg2.Enabled || gotCfg2.OnPeerAlert || !gotCfg2.OnApproval || !gotCfg2.OnInput || !gotCfg2.OnDone || !gotCfg2.OnError {
		t.Fatalf("reloaded app2 DesktopNotifier config mismatch: %+v", gotCfg2)
	}
}

func TestDesktopNotifierLivePoolEventsAndMutedSuppression(t *testing.T) {
	now := time.Now().UTC()
	srv := newUpgradeMockServer()
	srv.projects = []protocol.Project{{
		ID:            "proj-notify",
		HostID:        srv.hostID,
		Name:          "skein",
		RootPath:      "/repo/skein",
		DefaultBranch: "main",
	}}
	srv.worktrees["proj-notify"] = []protocol.WorktreeInfo{{
		ID:     "wt-main",
		Name:   "main",
		Path:   "/repo/skein",
		Branch: "main",
		IsMain: true,
	}}
	srv.sessions = []protocol.Session{
		{
			ID:         "sess-live",
			HostID:     srv.hostID,
			ProjectID:  "proj-notify",
			WorktreeID: "wt-main",
			Title:      "Ship desktop notify",
			Harness:    protocol.HarnessCodex,
			Model:      "gpt-5.4",
			Status:     protocol.SessionRunning,
			Muted:      false,
			CreatedAt:  now.Add(-5 * time.Minute),
			UpdatedAt:  now,
		},
		{
			ID:         "sess-muted",
			HostID:     srv.hostID,
			ProjectID:  "proj-notify",
			WorktreeID: "wt-main",
			Title:      "Muted background task",
			Harness:    protocol.HarnessCodex,
			Model:      "gpt-5.4",
			Status:     protocol.SessionRunning,
			Muted:      true,
			CreatedAt:  now.Add(-4 * time.Minute),
			UpdatedAt:  now,
		},
	}

	pool := connectUpgradePool(t, srv)
	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 900)
	app.DesktopNotifier().ClearRecentNotifications()

	findNotif := func(kind gui.DesktopNotifyKind, sessionID string) (gui.DesktopNotification, bool) {
		for _, n := range app.DesktopNotifier().RecentNotifications() {
			if n.Kind == kind && n.SessionID == sessionID {
				return n, true
			}
		}
		return gui.DesktopNotification{}, false
	}

	// 1. Unmuted TurnCompleted -> DesktopNotifyDone with assistant snippet.
	srv.pushEvent("sess-live", "t1", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "msg-done-1",
		Role:      protocol.RoleAssistant,
		Delta:     "All desktop notification checks passed.",
	})
	srv.pushEvent("sess-live", "t1", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "t1",
		StopReason: "end_turn",
	})
	waitForCondition(t, tt, 3*time.Second, func() bool {
		_, ok := findNotif(gui.DesktopNotifyDone, "sess-live")
		return ok
	}, "DesktopNotifyDone recorded on unmuted turn completion")
	doneNotif, _ := findNotif(gui.DesktopNotifyDone, "sess-live")
	if !strings.Contains(doneNotif.Title, "Ship desktop notify") || !strings.Contains(doneNotif.Body, "All desktop notification checks passed.") {
		t.Fatalf("unexpected done notification: %+v", doneNotif)
	}

	// 2. Unmuted ApprovalRequested (command/network) -> DesktopNotifyApproval.
	srv.pushEvent("sess-live", "t2", protocol.EventApprovalRequested, protocol.ApprovalRequest{
		ApprovalID: "appr-net-1",
		SessionID:  "sess-live",
		Kind:       protocol.ApprovalNetwork,
		Command:    "curl https://api.example.com",
		Options:    []protocol.ApprovalDecision{protocol.DecisionApproveOnce, protocol.DecisionDeny},
	})
	waitForCondition(t, tt, 3*time.Second, func() bool {
		_, ok := findNotif(gui.DesktopNotifyApproval, "sess-live")
		return ok
	}, "DesktopNotifyApproval recorded on unmuted approval request")
	apprNotif, _ := findNotif(gui.DesktopNotifyApproval, "sess-live")
	if apprNotif.Boundary != string(protocol.BoundaryNetwork) || !strings.Contains(apprNotif.Body, "curl https://api.example.com") {
		t.Fatalf("unexpected approval notification: %+v", apprNotif)
	}

	// Resolve first approval, then send an interactive Question -> DesktopNotifyInput.
	srv.pushEvent("sess-live", "t2", protocol.EventApprovalResolved, protocol.ApprovalResolution{
		ApprovalID: "appr-net-1",
		SessionID:  "sess-live",
		Decision:   protocol.DecisionApproveOnce,
		ResolvedAt: time.Now().UTC(),
	})
	srv.pushEvent("sess-live", "t3", protocol.EventApprovalRequested, protocol.ApprovalRequest{
		ApprovalID: "appr-q-1",
		SessionID:  "sess-live",
		Kind:       protocol.ApprovalQuestion,
		Boundary:   protocol.BoundaryQuestion,
		Questions: []protocol.QuestionPrompt{{
			ID:       "q1",
			Question: "Which release channel should be targeted?",
		}},
		Options: []protocol.ApprovalDecision{protocol.DecisionAnswer},
	})
	waitForCondition(t, tt, 3*time.Second, func() bool {
		_, ok := findNotif(gui.DesktopNotifyInput, "sess-live")
		return ok
	}, "DesktopNotifyInput recorded on unmuted question request")
	inputNotif, _ := findNotif(gui.DesktopNotifyInput, "sess-live")
	if inputNotif.Boundary != string(protocol.BoundaryQuestion) || !strings.Contains(inputNotif.Body, "Which release channel") {
		t.Fatalf("unexpected input notification: %+v", inputNotif)
	}

	// 3. Unmuted SessionError -> DesktopNotifyError.
	srv.pushEvent("sess-live", "t3", protocol.EventSessionError, protocol.SessionErrorPayload{
		Error: *protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, "adapter exited unexpectedly", nil),
	})
	waitForCondition(t, tt, 3*time.Second, func() bool {
		_, ok := findNotif(gui.DesktopNotifyError, "sess-live")
		return ok
	}, "DesktopNotifyError recorded on unmuted session error")
	errNotif, _ := findNotif(gui.DesktopNotifyError, "sess-live")
	if !strings.Contains(errNotif.Body, "adapter exited unexpectedly") {
		t.Fatalf("unexpected error notification: %+v", errNotif)
	}

	// 4. Unmuted PeerMsgAlert -> DesktopNotifyPeerAlert.
	srv.pushEvent("sess-live", "", protocol.EventPeerMessage, protocol.PeerMessagePayload{
		Message: protocol.PeerMessage{
			ID:            "pmsg-alert-1",
			ProjectID:     "proj-notify",
			FromSessionID: "sess-peer-2",
			FromTitle:     "Refactor transport",
			ToSessionID:   "sess-live",
			Kind:          protocol.PeerMsgAlert,
			Body:          "Potential conflict in config_bridge.go",
			CreatedAt:     time.Now().UTC(),
		},
	})
	waitForCondition(t, tt, 3*time.Second, func() bool {
		_, ok := findNotif(gui.DesktopNotifyPeerAlert, "sess-live")
		return ok
	}, "DesktopNotifyPeerAlert recorded on unmuted peer alert")
	peerNotif, _ := findNotif(gui.DesktopNotifyPeerAlert, "sess-live")
	if !strings.Contains(peerNotif.Title, "Refactor transport") || !strings.Contains(peerNotif.Body, "config_bridge.go") {
		t.Fatalf("unexpected peer alert notification: %+v", peerNotif)
	}

	// 5. Muted session must NOT emit any notifications across all event types!
	app.DesktopNotifier().ClearRecentNotifications()
	srv.pushEvent("sess-muted", "mt1", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "mt1",
		StopReason: "end_turn",
	})
	srv.pushEvent("sess-muted", "mt2", protocol.EventApprovalRequested, protocol.ApprovalRequest{
		ApprovalID: "appr-muted-cmd",
		SessionID:  "sess-muted",
		Kind:       protocol.ApprovalCommand,
		Command:    "rm -rf build",
		Options:    []protocol.ApprovalDecision{protocol.DecisionApproveOnce, protocol.DecisionDeny},
	})
	srv.pushEvent("sess-muted", "mt2", protocol.EventSessionError, protocol.SessionErrorPayload{
		Error: *protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, "muted failure", nil),
	})
	srv.pushEvent("sess-muted", "", protocol.EventPeerMessage, protocol.PeerMessagePayload{
		Message: protocol.PeerMessage{
			ID:            "pmsg-alert-muted",
			ProjectID:     "proj-notify",
			FromSessionID: "sess-peer-2",
			FromTitle:     "Sibling",
			ToSessionID:   "sess-muted",
			Kind:          protocol.PeerMsgAlert,
			Body:          "Muted alert body",
			CreatedAt:     time.Now().UTC(),
		},
	})

	// Push a sentinel event on sess-live to ensure all prior events have been processed in FIFO order.
	srv.pushEvent("sess-live", "t4", protocol.EventApprovalResolved, protocol.ApprovalResolution{
		ApprovalID: "appr-q-1",
		SessionID:  "sess-live",
		Decision:   protocol.DecisionAnswer,
		ResolvedAt: time.Now().UTC(),
	})
	srv.pushEvent("sess-live", "t5", protocol.EventApprovalRequested, protocol.ApprovalRequest{
		ApprovalID: "appr-sentinel",
		SessionID:  "sess-live",
		Kind:       protocol.ApprovalCommand,
		Command:    "echo sentinel",
		Options:    []protocol.ApprovalDecision{protocol.DecisionApproveOnce, protocol.DecisionDeny},
	})
	waitForCondition(t, tt, 3*time.Second, func() bool {
		for _, n := range app.DesktopNotifier().RecentNotifications() {
			if n.SessionID == "sess-live" && strings.Contains(n.Body, "echo sentinel") {
				return true
			}
		}
		return false
	}, "sentinel unmuted event processed")

	for _, n := range app.DesktopNotifier().RecentNotifications() {
		if n.SessionID == "sess-muted" {
			t.Fatalf("expected 0 notifications for muted session, got %+v", n)
		}
	}
}
