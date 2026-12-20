package gui

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/config"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

type pipeReaderAlias = io.PipeReader
type pipeWriterAlias = io.PipeWriter

func newPipePairImpl() (*io.PipeReader, *io.PipeWriter) {
	return io.Pipe()
}

func TestAttentionReadDwellPreservesUnreadOnRapidSwitchAndClearsAfterOneSecond(t *testing.T) {
	curNow := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()
	app.SetNowFuncForTest(func() time.Time { return curNow })

	thA := &threadItem{
		ID: "sess-dwell-a", ProjectID: "proj-dw", ProjectName: "dwell", BranchName: "main",
		Title: "Unread Thread A", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle,
		Unread: true, CreatedAt: curNow.Add(-5 * time.Minute), UpdatedAt: curNow.Add(-1 * time.Minute),
	}
	thB := &threadItem{
		ID: "sess-dwell-b", ProjectID: "proj-dw", ProjectName: "dwell", BranchName: "feat/b",
		Title: "Unread Thread B", Harness: protocol.HarnessOMP, Status: protocol.SessionIdle,
		Unread: true, CreatedAt: curNow.Add(-6 * time.Minute), UpdatedAt: curNow.Add(-2 * time.Minute),
	}
	thC := &threadItem{
		ID: "sess-dwell-c", ProjectID: "proj-dw", ProjectName: "dwell", BranchName: "feat/c",
		Title: "Read Baseline C", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle,
		Unread: false, CreatedAt: curNow.Add(-7 * time.Minute), UpdatedAt: curNow.Add(-3 * time.Minute),
	}
	app.projects = []*projectGroup{{
		ID: "proj-dw", HostID: "host-local", Name: "dwell", HostCapsule: "local",
		Threads: []*threadItem{thC, thA, thB},
	}}
	app.rebuildFlatThreads()
	app.selectActiveThread(thC)

	// 1. Switch to Unread Thread A at t=0: immediately Unread remains true and dwell is armed.
	app.selectActiveThread(thA)
	if !thA.Unread {
		t.Fatal("Unread Thread A must NOT clear at 0ms")
	}
	if !app.HasPendingUnreadDwell() {
		t.Fatal("expected 1s unread dwell timer armed on selecting Unread Thread A")
	}

	// At t=500ms (< 1000ms): still unread!
	curNow = curNow.Add(500 * time.Millisecond)
	if app.CheckUnreadDwellAt(curNow) || !thA.Unread {
		t.Fatal("Unread Thread A must remain unread at 500ms (< READ_MS)")
	}

	// Rapidly switch away to Thread B at t=600ms: Thread A's dwell is cancelled and A stays Unread!
	curNow = curNow.Add(100 * time.Millisecond)
	app.selectActiveThread(thB)
	if !thA.Unread {
		t.Fatal("switching away before 1s must preserve Thread A Unread=true")
	}
	if !thB.Unread {
		t.Fatal("Thread B must remain Unread=true immediately after switching")
	}

	// Blur window at t=900ms (300ms on Thread B): cancels Thread B's dwell timer too!
	curNow = curNow.Add(300 * time.Millisecond)
	app.SetHeadlessWindowBlurredForTest(true)
	if app.HasPendingUnreadDwell() {
		t.Fatal("blurring window before 1s must cancel armed unread dwell timer")
	}
	curNow = curNow.Add(2 * time.Second)
	if app.CheckUnreadDwellAt(curNow) || !thB.Unread {
		t.Fatal("Thread B must stay Unread=true while window is blurred")
	}

	// Refocus window with auto-unread mark on Thread B and wait >= 1000ms -> clears cleanly!
	app.autoUnreadThreads[thB.ID] = true
	app.SetHeadlessWindowBlurredForTest(false)
	if !thB.Unread || !app.HasPendingUnreadDwell() {
		t.Fatal("refocusing window must arm 1s dwell rather than clearing at 0ms")
	}
	curNow = curNow.Add(client.AttentionReadDwell - 50*time.Millisecond)
	if app.CheckUnreadDwellAt(curNow) || !thB.Unread {
		t.Fatal("Thread B must stay unread at 950ms")
	}
	curNow = curNow.Add(50 * time.Millisecond)
	if !app.CheckUnreadDwellAt(curNow) || thB.Unread {
		t.Fatal("Thread B must clear Unread=false once >= 1000ms dwell completes in view")
	}
	if !thA.Unread {
		t.Fatal("Thread A (which was left after 600ms) must still remain Unread=true")
	}
}

func TestAttentionDoneInSightSuppressesSoundAndDesktopNotification(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	srv := newStatusDotMockDaemon()
	srv.projects = []protocol.Project{
		{ID: "proj-dis", HostID: srv.hostID, Name: "skein", RootPath: "/ws/skein", DefaultBranch: "main"},
	}
	srv.worktrees["proj-dis"] = []protocol.WorktreeInfo{
		{ID: "wt-main", ProjectID: "proj-dis", Name: "main", Path: "/ws/skein", Branch: "main", IsMain: true},
	}
	srv.sessions = []protocol.Session{
		{
			ID: "sess-in-sight", ProjectID: "proj-dis", HostID: srv.hostID, WorktreeID: "wt-main",
			Title: "In Sight Session", Harness: protocol.HarnessCodex, Status: protocol.SessionRunning,
			CreatedAt: now.Add(-5 * time.Minute), UpdatedAt: now,
		},
	}

	pool := connectStatusDotPool(t, srv)
	app := New(Options{Headless: true, InitialLocale: "en-US", Pool: pool})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 900)
	waitForStatusDotCondition(t, tt, 3*time.Second, func() bool {
		return app.findThread(srv.hostID, "sess-in-sight") != nil
	}, "session hydrated")
	app.selectActiveThread(app.findThread(srv.hostID, "sess-in-sight"))
	tt.Frame()

	app.SoundPlayer().ClearRecentCues()
	app.DesktopNotifier().ClearRecentNotifications()

	// 1. Active & focused + DoneInSightQuiet=true (default): suppress BOTH sound and desktop notification.
	srv.pushEvent("sess-in-sight", "t1", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID: "t1", StopReason: "end_turn",
	})
	waitForStatusDotCondition(t, tt, 3*time.Second, func() bool {
		th := app.findThread(srv.hostID, "sess-in-sight")
		return th != nil && th.Status == protocol.SessionIdle
	}, "turn 1 completed in sight")
	if slices.Contains(app.SoundPlayer().RecentCues(), SoundCueDone) {
		t.Fatalf("Done-in-Sight must suppress SoundCueDone while viewing focused active thread; cues=%v", app.SoundPlayer().RecentCues())
	}
	if len(app.DesktopNotifier().RecentNotifications()) != 0 {
		t.Fatalf("Done-in-Sight must suppress DesktopNotifyDone while viewing focused active thread; notifs=%+v", app.DesktopNotifier().RecentNotifications())
	}

	// 2. Blur window -> turn completes -> sound AND desktop notification DO fire!
	app.SetHeadlessWindowBlurredForTest(true)
	srv.pushEvent("sess-in-sight", "t2", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID: "t2", Harness: protocol.HarnessCodex, Prompt: "bg run",
	})
	waitForStatusDotCondition(t, tt, 3*time.Second, func() bool {
		th := app.findThread(srv.hostID, "sess-in-sight")
		return th != nil && th.Status == protocol.SessionRunning
	}, "turn 2 started")
	srv.pushEvent("sess-in-sight", "t2", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID: "t2", StopReason: "end_turn",
	})
	waitForStatusDotCondition(t, tt, 3*time.Second, func() bool {
		return slices.Contains(app.SoundPlayer().RecentCues(), SoundCueDone) && len(app.DesktopNotifier().RecentNotifications()) > 0
	}, "blurred completion emits SoundCueDone and DesktopNotifyDone")

	// 3. Refocus window with DoneInSightQuiet disabled -> sound AND desktop notification DO fire!
	app.SetHeadlessWindowBlurredForTest(false)
	app.setDoneInSightQuietPreference(false)
	app.SoundPlayer().ClearRecentCues()
	app.DesktopNotifier().ClearRecentNotifications()
	srv.pushEvent("sess-in-sight", "t3", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID: "t3", Harness: protocol.HarnessCodex, Prompt: "loud run",
	})
	waitForStatusDotCondition(t, tt, 3*time.Second, func() bool {
		th := app.findThread(srv.hostID, "sess-in-sight")
		return th != nil && th.Status == protocol.SessionRunning
	}, "turn 3 started")
	srv.pushEvent("sess-in-sight", "t3", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID: "t3", StopReason: "end_turn",
	})
	waitForStatusDotCondition(t, tt, 3*time.Second, func() bool {
		return slices.Contains(app.SoundPlayer().RecentCues(), SoundCueDone) && len(app.DesktopNotifier().RecentNotifications()) > 0
	}, "done-in-sight disabled emits sound and notification")
}

func TestAttentionWaitingEscalationLadder30sRingAnd120sNudge(t *testing.T) {
	baseNow := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	curNow := baseNow

	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()
	app.SetNowFuncForTest(func() time.Time { return curNow })

	thWait := &threadItem{
		ID: "sess-esc", ProjectID: "proj-esc", ProjectName: "skein", BranchName: "feat/esc",
		Title: "Waiting Escalation Thread", Harness: protocol.HarnessOMP,
		Status:    protocol.SessionWaitingApproval,
		CreatedAt: baseNow.Add(-5 * time.Minute),
		UpdatedAt: baseNow,
		PendingApproval: &protocol.ApprovalRequest{
			ApprovalID: "appr-esc-1",
			SessionID:  "sess-esc",
			Kind:       protocol.ApprovalCommand,
			Command:    "terraform apply",
			CreatedAt:  baseNow,
		},
	}
	app.projects = []*projectGroup{{
		ID: "proj-esc", HostID: "host-local", Name: "skein", HostCapsule: "local",
		Threads: []*threadItem{thWait},
	}}
	app.rebuildFlatThreads()
	app.rebuildLocalPendingApprovals()
	app.SoundPlayer().ClearRecentCues()
	app.DesktopNotifier().ClearRecentNotifications()

	tt := ui.NewTester(app.View, 1380, 900)

	// At +10s: EscalationNone, elapsed text "10s" (NO "ago"), no nudge yet.
	curNow = baseNow.Add(10 * time.Second)
	app.TickAttentionForTest(curNow)
	tt.Frame()
	if got := app.threadWaitingEscalationTier(thWait, curNow); got != client.EscalationNone {
		t.Fatalf("at +10s expected EscalationNone, got %q", got)
	}
	if !tt.HasText("10s") || tt.HasText("10s ago") {
		t.Fatalf("expected active elapsed '10s' without 'ago'; texts=%v", tt.Texts())
	}
	if len(app.SoundPlayer().RecentCues()) != 0 || len(app.DesktopNotifier().RecentNotifications()) != 0 {
		t.Fatal("must not fire nudge sound or OS notification at +10s")
	}

	// At +35s: EscalationRing, elapsed text "35s", still no 120s nudge.
	curNow = baseNow.Add(35 * time.Second)
	app.TickAttentionForTest(curNow)
	tt.Frame()
	if got := app.threadWaitingEscalationTier(thWait, curNow); got != client.EscalationRing {
		t.Fatalf("at +35s expected EscalationRing, got %q", got)
	}
	if !tt.HasText("35s") {
		t.Fatalf("expected elapsed '35s' at +35s; texts=%v", tt.Texts())
	}
	if len(app.SoundPlayer().RecentCues()) != 0 || len(app.DesktopNotifier().RecentNotifications()) != 0 {
		t.Fatal("must not fire 120s nudge sound/notification at +35s")
	}

	// At +125s: EscalationNudge -> plays SoundCueAttention ONCE and dispatches OS notification with waiting elapsed!
	curNow = baseNow.Add(125 * time.Second)
	app.TickAttentionForTest(curNow)
	tt.Frame()
	if got := app.threadWaitingEscalationTier(thWait, curNow); got != client.EscalationNudge {
		t.Fatalf("at +125s expected EscalationNudge, got %q", got)
	}
	if !slices.Contains(app.SoundPlayer().RecentCues(), SoundCueAttention) {
		t.Fatalf("expected SoundCueAttention at +125s, got %v", app.SoundPlayer().RecentCues())
	}
	notifs := app.DesktopNotifier().RecentNotifications()
	if len(notifs) != 1 || notifs[0].Kind != DesktopNotifyApproval || !strings.Contains(notifs[0].Body, "Waiting 2m") {
		t.Fatalf("expected 1 escalated approval notification containing 'Waiting 2m', got %+v", notifs)
	}

	// Subsequent tick at +150s must NOT duplicate the nudge!
	curNow = baseNow.Add(150 * time.Second)
	app.TickAttentionForTest(curNow)
	if len(app.DesktopNotifier().RecentNotifications()) != 1 {
		t.Fatalf("expected nudge deduplicated per approvalID, got %d notifications", len(app.DesktopNotifier().RecentNotifications()))
	}

	// Muting cancels escalation tier cleanly.
	app.setThreadMuted(thWait, true)
	if got := app.threadWaitingEscalationTier(thWait, curNow); got != client.EscalationNone {
		t.Fatalf("muted session must report EscalationNone, got %q", got)
	}
}

func TestAttentionChattySessionMuteToastOfferAndAction(t *testing.T) {
	curNow := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()
	app.SetNowFuncForTest(func() time.Time { return curNow })

	thFront := &threadItem{
		ID: "sess-front", ProjectID: "proj-ch", ProjectName: "skein", BranchName: "main",
		Title: "Active Work", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle,
	}
	thChatty := &threadItem{
		ID: "sess-chatty", ProjectID: "proj-ch", ProjectName: "skein", BranchName: "feat/noise",
		Title: "Noisy Background Bot", Harness: protocol.HarnessOMP, Status: protocol.SessionIdle,
	}
	app.projects = []*projectGroup{{
		ID: "proj-ch", HostID: "host-local", Name: "skein", HostCapsule: "local",
		Threads: []*threadItem{thFront, thChatty},
	}}
	app.rebuildFlatThreads()
	app.selectActiveThread(thFront)

	tt := ui.NewTester(app.View, 1380, 900)

	// 1st and 2nd background pings -> no chatty mute toast yet.
	app.recordBackgroundAttentionPing(thChatty.ID, thChatty.Title, thChatty.Muted, curNow)
	curNow = curNow.Add(30 * time.Second)
	app.recordBackgroundAttentionPing(thChatty.ID, thChatty.Title, thChatty.Muted, curNow)
	tt.Frame()
	if tt.HasText("Frequent alerts from Noisy Background Bot") {
		t.Fatal("must not offer chatty mute toast before reaching threshold of 3 pings")
	}

	// 3rd background ping within 5 minutes -> surfaces non-blocking toast with Mute session action!
	curNow = curNow.Add(30 * time.Second)
	app.recordBackgroundAttentionPing(thChatty.ID, thChatty.Title, thChatty.Muted, curNow)
	tt.Frame()
	if !tt.HasText("Frequent alerts from Noisy Background Bot") || !tt.HasText("Mute this session to stay focused.") {
		t.Fatalf("expected chatty mute offer toast; texts=%v", tt.Texts())
	}

	// Clicking the Mute session toast action mutes thChatty!
	if err := tt.Click("Mute session"); err != nil {
		t.Fatalf("click Mute session toast action: %v", err)
	}
	if !thChatty.Muted {
		t.Fatal("expected clicking Mute session toast action to mute the chatty session")
	}
}

func TestSidebarWaitingApprovalStaysInNeedsYouNotWorkingAndShowsElapsedVsSettledAge(t *testing.T) {
	baseNow := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()
	app.SetNowFuncForTest(func() time.Time { return baseNow })

	settledAt := baseNow.Add(-8 * time.Minute)
	thWaitOld := &threadItem{
		ID: "sess-wait-4m", ProjectID: "proj-sb", ProjectName: "skein", BranchName: "feat/w-old",
		Title: "Wait 4m Oldest", Harness: protocol.HarnessOMP, Status: protocol.SessionWaitingApproval,
		CreatedAt: baseNow.Add(-20 * time.Minute), UpdatedAt: baseNow.Add(-4 * time.Minute),
		PendingApproval: &protocol.ApprovalRequest{
			ApprovalID: "appr-4m", SessionID: "sess-wait-4m", Kind: protocol.ApprovalCommand,
			Command: "rm -rf tmp", CreatedAt: baseNow.Add(-4 * time.Minute),
		},
	}
	thWaitNew := &threadItem{
		ID: "sess-wait-1m", ProjectID: "proj-sb", ProjectName: "skein", BranchName: "feat/w-new",
		Title: "Wait 1m Newer", Harness: protocol.HarnessCodex, Status: protocol.SessionWaitingApproval,
		CreatedAt: baseNow.Add(-15 * time.Minute), UpdatedAt: baseNow.Add(-1 * time.Minute),
		PendingApproval: &protocol.ApprovalRequest{
			ApprovalID: "appr-1m", SessionID: "sess-wait-1m", Kind: protocol.ApprovalCommand,
			Command: "go test ./...", CreatedAt: baseNow.Add(-1 * time.Minute),
		},
	}
	thWorkOld := &threadItem{
		ID: "sess-work-6m", ProjectID: "proj-sb", ProjectName: "skein", BranchName: "feat/r-old",
		Title: "Work 6m Oldest", Harness: protocol.HarnessOpenCode, Status: protocol.SessionRunning,
		CreatedAt: baseNow.Add(-25 * time.Minute), UpdatedAt: baseNow.Add(-6 * time.Minute),
	}
	thWorkNew := &threadItem{
		ID: "sess-work-2m", ProjectID: "proj-sb", ProjectName: "skein", BranchName: "feat/r-new",
		Title: "Work 2m Newer", Harness: protocol.HarnessAntigravity, Status: protocol.SessionRunning,
		CreatedAt: baseNow.Add(-12 * time.Minute), UpdatedAt: baseNow.Add(-2 * time.Minute),
	}
	thSettled := &threadItem{
		ID: "sess-settled-8m", ProjectID: "proj-sb", ProjectName: "skein", BranchName: "main",
		Title: "Settled 8m Read", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle,
		CreatedAt: baseNow.Add(-30 * time.Minute), UpdatedAt: settledAt, LastCompletedAt: &settledAt,
	}

	app.projects = []*projectGroup{{
		ID: "proj-sb", HostID: "host-local", Name: "skein", HostCapsule: "local",
		// Intentionally scrambled order (newer before older).
		Threads: []*threadItem{thWaitNew, thWorkNew, thSettled, thWaitOld, thWorkOld},
	}}
	app.sidebarView = string(client.SidebarGroupAttention)
	app.rebuildFlatThreads()
	app.rebuildLocalPendingApprovals()

	// 1. Verify isSidebarWorkingThread NEVER swallows waiting approvals!
	if isSidebarWorkingThread(app, thWaitOld) || isSidebarWorkingThread(app, thWaitNew) {
		t.Fatal("isSidebarWorkingThread must return false for WaitingApproval threads")
	}
	if !isSidebarWorkingThread(app, thWorkOld) || !isSidebarWorkingThread(app, thWorkNew) {
		t.Fatal("isSidebarWorkingThread must return true for SessionRunning threads")
	}

	// 2. Verify classifySidebarThreads puts waiting approvals in main (top) and ONLY running threads in working (bottom).
	working, mainList, _ := classifySidebarThreads(app, app.flatThreads)
	wantMain := []string{"sess-wait-4m", "sess-wait-1m", "sess-settled-8m"}
	wantWorking := []string{"sess-work-6m", "sess-work-2m"}
	if got := threadIDsOf(mainList); !slices.Equal(got, wantMain) {
		t.Fatalf("Attention main list = %v, want %v (longest-waiting first, waiting approvals at top)", got, wantMain)
	}
	if got := threadIDsOf(working); !slices.Equal(got, wantWorking) {
		t.Fatalf("Attention working drawer = %v, want %v (longest-working first, zero waiting approvals)", got, wantWorking)
	}

	// 3. Verify rendered sidebar shows active elapsed WITHOUT "ago" ("4m", "1m", "6m", "2m")
	//    while settled read row keeps "8m ago".
	tt := ui.NewTester(app.View, 1380, 920)
	tt.Frame()
	for _, want := range []string{"4m", "1m", "6m", "2m", "8m ago"} {
		if !tt.HasText(want) {
			t.Fatalf("sidebar missing expected duration %q; texts=%v", want, tt.Texts())
		}
	}
	for _, forbidden := range []string{"4m ago", "6m ago", "2m ago"} {
		if tt.HasText(forbidden) {
			t.Fatalf("active waiting/working thread must NOT show %q; texts=%v", forbidden, tt.Texts())
		}
	}

	// 4. Verify Status view also sorts Needs You & Working ascending (longest first).
	if err := app.Vim().Registry().Execute(vim.ActionSidebarViewStatus, nil); err != nil {
		t.Fatalf("switch to status view: %v", err)
	}
	tt.Frame()
	wantStatusFlat := []string{"sess-wait-4m", "sess-wait-1m", "sess-work-6m", "sess-work-2m", "sess-settled-8m"}
	if got := app.FlatThreadIDs(); !slices.Equal(got, wantStatusFlat) {
		t.Fatalf("Status view FlatThreadIDs = %v, want %v", got, wantStatusFlat)
	}
}

func TestAttentionSettingsConfigPersistenceAndSearch(t *testing.T) {
	homeDir := t.TempDir()
	cfgPath := filepath.Join(homeDir, config.ConfigFileName)
	if err := os.WriteFile(cfgPath, []byte("language = \"en-US\"\n"), 0o600); err != nil {
		t.Fatalf("write config.toml: %v", err)
	}
	cfgMgr, diags, err := config.NewManager(homeDir)
	if err != nil || len(diags) != 0 {
		t.Fatalf("config.NewManager: err=%v diags=%+v", err, diags)
	}

	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
		ConfigMgr:     cfgMgr,
		HomeDir:       homeDir,
	})
	defer app.Close()

	// Verify Wave 1 defaults synced into App.
	if app.AutoSummonPeekEnabled() {
		t.Fatal("default auto_summon_peek must be false")
	}
	if !app.DoneInSightQuietEnabled() || !app.EscalationEnabled() || !app.ChattyMutePromptEnabled() {
		t.Fatal("default done_in_sight_quiet / escalation_enabled / chatty_mute_prompt must be true")
	}

	// Open Settings -> General and toggle all 4 switches via Settings search!
	tt := ui.NewTester(app.View, 1380, 1100)
	app.openSettings(settingsPageGeneral)
	tt.Frame()

	toggleBySearch := func(query, label string) {
		t.Helper()
		ensureString(&app.settingsQuery).Set(query)
		tt.Frame()
		sw, ok := tt.AccessByRole(ui.RoleSwitch, label)
		if !ok {
			t.Fatalf("missing Settings switch %q for query %q; texts=%v", label, query, tt.Texts())
		}
		tt.ClickAt(ui.Point{X: sw.Bounds.X + sw.Bounds.W/2, Y: sw.Bounds.Y + sw.Bounds.H/2})
		tt.Frame()
	}

	toggleBySearch("Auto-summon", "Auto-summon approvals")
	toggleBySearch("Quiet when viewing", "Quiet when viewing")
	toggleBySearch("Waiting escalation", "Waiting escalation")
	toggleBySearch("chatty", "Suggest muting chatty sessions")

	if !app.AutoSummonPeekEnabled() || app.DoneInSightQuietEnabled() || app.EscalationEnabled() || app.ChattyMutePromptEnabled() {
		t.Fatalf("unexpected toggled states: auto=%v quiet=%v esc=%v chatty=%v",
			app.AutoSummonPeekEnabled(), app.DoneInSightQuietEnabled(), app.EscalationEnabled(), app.ChattyMutePromptEnabled())
	}

	diskBytes, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read persisted config.toml: %v", err)
	}
	disk := string(diskBytes)
	for _, want := range []string{
		"auto_summon_peek = true",
		"done_in_sight_quiet = false",
		"escalation_enabled = false",
		"chatty_mute_prompt = false",
	} {
		if !strings.Contains(disk, want) {
			t.Fatalf("persisted config.toml missing %q:\n%s", want, disk)
		}
	}

	// Reload into a fresh App and confirm all 4 values survive restart!
	mgr2, diags2, err := config.NewManager(homeDir)
	if err != nil || len(diags2) != 0 {
		t.Fatalf("reloaded config.NewManager: err=%v diags=%+v", err, diags2)
	}
	app2 := New(Options{Headless: true, ConfigMgr: mgr2, HomeDir: homeDir})
	defer app2.Close()

	if !app2.AutoSummonPeekEnabled() || app2.DoneInSightQuietEnabled() || app2.EscalationEnabled() || app2.ChattyMutePromptEnabled() {
		t.Fatalf("reloaded app2 states mismatch: auto=%v quiet=%v esc=%v chatty=%v",
			app2.AutoSummonPeekEnabled(), app2.DoneInSightQuietEnabled(), app2.EscalationEnabled(), app2.ChattyMutePromptEnabled())
	}
}
