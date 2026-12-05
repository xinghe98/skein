// Package gui implements the thin MyGo Native UI view layer for skein,
// reproducing T3 Code's layout without embedding orchestration, storage,
// or hardcoded keybindings.
package gui

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/xinghe98/skein/apps/desktop/locales"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/config"
	"github.com/xinghe98/skein/internal/transport/pairmodel"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	rightTabDiff  = 0
	rightTabFiles = 1
	rightTabPlan  = 2

	actionRemoteHostsOpen  = "remote.hosts_open"
	actionOpenInEditor     = "editor.open"
	actionForkSession      = "session.fork"
	actionProjectOpenModal = "app.open_project"
	actionSettingsOpen     = "app.settings_open"
	actionSettingsClose    = "app.settings_close"
)

// Options configures an App instance for either a real OS window or headless ui.Tester.
type Options struct {
	Window           *mygo.Window
	Headless         bool
	InitialLocale    string
	Pool             *client.Pool
	ConfigMgr        *config.Manager
	HomeDir          string
	AutoConnectLocal bool
	EditorLauncher   func(bin string, args []string) error
	DirectoryPicker  DirectoryPickerFunc
}

type pendingPlanResult struct {
	sessionID string
	saved     bool
	errText   string
}

// App holds thin presentation state for the T3 Code desktop shell.
type App struct {
	win      *mygo.Window
	headless bool

	// Config, home dir, and live client pool integration
	configMgr        *config.Manager
	homeDir          string
	pool             *client.Pool
	poolUnsub        func()
	autoConnectLocal bool

	bgCtx    context.Context
	bgCancel context.CancelFunc
	bgWG     sync.WaitGroup

	poolMu             sync.Mutex
	poolDirty          atomic.Bool
	poolEverSynced     bool
	usingLivePool      bool
	localConnectErr    string
	hosts              []client.HostState
	hostMap            map[string]client.HostState
	lastSyncedPatch    string
	lastSyncedThreadID string
	thoughtExpanded    map[string]bool
	toolsExpanded      map[string]bool

	pendingMergeResult        *mergeActionOutcome
	mergeConflict             *mergeConflictState
	mergeErrText              string
	pendingPairedClients      []pairmodel.PairedClient
	hasPendingPairedClients   bool
	pendingPairBundle         *protocol.PairingBundle
	pendingPairBundleErr      string
	hasPendingPairBundle      bool
	pendingActiveThreadID     string
	pendingClearAllNotes      bool
	pendingRemovedNoteIDs     []int
	pendingSendingNotesDone   bool
	pendingApprovalDone       bool
	pendingOpenProjDone       bool
	pendingOpenProjSucceeded  bool
	pendingOpenProjClearDraft bool
	pendingOpenProjErr        string
	pendingBrowseDirDone      bool
	pendingBrowseDirPath      string
	pendingBrowseDirErr       error
	pendingActionErrs         []string
	pendingRemoteErr          string
	pendingHandoffDone bool
	pendingHandoffErr  string
	pendingPlanResults []pendingPlanResult
	pendingHookEvents  []pendingHookEvent

	pairedClients    []pairmodel.PairedClient
	activePairBundle *protocol.PairingBundle
	activePairQR     *qrMatrix
	pairBundleErr    string
	previewPairSeq   int
	pairTickMu       sync.Mutex
	pairTickCancel   context.CancelFunc
	pairCopyTarget   string
	pairCopyUntil    time.Time
	pairCopyTimer    *time.Timer

	remoteModalOpen    bool
	remoteModalWasOpen bool
	remoteModalErr     string
	bundleJSONDraft    string
	bundleInputHandle  ui.Handle

	approvalInFlight           bool
	mergeInFlight              bool
	sendingNotes               bool
	openProjDraft              string
	openProjHandle             ui.Handle
	openProjInFlight           bool
	openProjModalErr           string
	openProjTargetHostID       string
	openProjFocusPending       bool
	projectModalOpen           bool
	projectModalDismissedEmpty bool
	browseDirInFlight          bool
	bootConnecting             bool
	directoryPicker            DirectoryPickerFunc

	settingsOpen          bool
	settingsPage          string
	settingsQuery         string
	settingsSearchHandle  ui.Handle
	prevCtxBeforeSettings vim.Context
	editorCmdDraft        string
	configWriteMu         sync.Mutex
	configSaveNotice      string
	defaultShortcutsBound map[string]bool

	toastMu      sync.Mutex
	toastText    string
	toastIsError bool
	toastTimer   *time.Timer

	hookInitialized      bool
	hookSeenSessions     map[string]bool
	hookSessionRunning   map[string]bool
	hookSessionError     map[string]bool
	hookHostDisconnected map[string]bool
	hookSeenApprovals    map[string]string
	hookDiffPatches      map[string]string

	soundConfig                SoundConfig
	sound                      *SoundPlayer
	approvalMode               string
	autoApproveWorkspaceWrites bool

	handoffModalOpen        bool
	handoffGoalDraft        string
	handoffPromptDraft      string
	handoffPromptDirty      bool
	handoffFocusPending     bool
	handoffInFlight         bool
	handoffModalErr         string
	handoffGoalHandle       ui.Handle
	handoffPromptHandle     ui.Handle
	awaitingHandoffThreadID string
	awaitingHandoffUntil    time.Time

	securityAlert   *securityAlertState
	dismissedSecSig string

	diagnostics      []DiagnosticItem
	diagDismissed    bool
	diagIdx          int
	pendingThemeName string
	statusbarStyle   string
	showTabline      bool
	imeMode          string
	editorCmd        string
	editorLauncher   func(bin string, args []string) error

	// Layout & chrome state
	sidebarOpen              bool
	sidebarWidth             float32
	preferredSidebarWidth    float32
	sidebarView              string
	insetCards               bool
	diffOrderMode            string
	rightPanelOpen           bool
	rightPanelWidth          float32
	preferredRightPanelWidth float32
	rightTab                 int
	terminalOpen             bool
	terminalHeight           float32

	// Theme & i18n state
	themes             []ThemeSpec
	themeIdx           int
	localeOverride     string
	localePinnedByUser bool

	// Modal & ActionRegistry engine (zero UI dependency)
	vim *vim.Engine

	// Focus handles
	modalRootHandle       ui.Handle
	composerHandle        ui.Handle
	searchHandle          ui.Handle
	termHandle            ui.Handle
	titleWrapHandle       ui.Handle
	commitInputHandle     ui.Handle
	noteHandles           map[int]ui.Handle
	noteWasFocused        map[int]bool
	pendingFocusNoteID    int
	searchWasFocused      bool
	commitInputWasFocused bool
	titleEditActive       bool
	titleEditOrig         string

	// Flash, which-key, Picker & Command Bar overlays
	flashActive         bool
	forceWhichKey       bool
	whichKeyMu          sync.Mutex
	whichKeyTimer       *time.Timer
	lastFrameNow        time.Time
	pickerOpen          bool
	pickerWasOpen       bool
	pickerExecuted      bool
	pickerList          ui.ListState
	pickerCategory      string
	pickerQuery         string
	pickerIdx           int
	pickerFocusPending  bool
	pickerInputHandle   ui.Handle
	commandOpen         bool
	commandWasFocused   bool
	commandDraft        string
	commandErr          string
	commandFocusPending bool
	commandHandle       ui.Handle

	// Projected workspace/session view state
	sidebarQuery      string
	projects          []*projectGroup
	flatThreads       []*threadItem
	activeIdx         int
	activeThreadID    string
	focusedMsgIdx     int
	commitPopoverOpen bool
	commitStrategy    string
	commitMsgDraft    string

	// Timeline & composer state
	timelineList     ui.ListState
	mdOpts           markdown.Options
	composerDraft    string
	nextMsgID        int
	nextQueueSeq     int
	streamCounter    int
	planTrayExpanded bool
	planTrayShowAll  bool

	// Right panel Diff / Files / Plan state
	diffFiles         []protocol.DiffFileStat
	parsedPatches     []editor.FilePatch
	activeFileIdx     int
	diffState         *editor.DiffState
	diffNotes         []diffNote
	nextNoteID        int
	planSteps           []protocol.PlanStep
	planEditMode        bool
	planDirty           bool
	planSavingInFlight  bool
	planSavingSessionID string
	planEditBackup      []protocol.PlanStep
	planEditOrigDirty   bool
	planInputWasFocused bool
	planNewStepDraft    string
	planNewStepHandle   ui.Handle
	planStepHandles     map[int]ui.Handle

	// Bottom Ghostty PTY drawer state
	term              *terminal.Terminal
	remotePTY         *client.PTYConn
	termErr           string
	ptyEscMu          sync.Mutex
	ptyEscTimer       *time.Timer
	dropNextSpaceText bool
}

// New constructs a new App and wires all interactive capabilities into ActionRegistry.
func New(opts Options) *App {
	var (
		projects  []*projectGroup
		diffFiles []protocol.DiffFileStat
		planSteps []protocol.PlanStep
		patches   []editor.FilePatch
	)
	bootConnecting := opts.Pool != nil && opts.AutoConnectLocal
	if !bootConnecting {
		projects, diffFiles, planSteps = seedSmokeProjects()
		for _, src := range sampleDiffSources {
			patches = append(patches, editor.DiffPatch(src.Path, src.Path, src.Old, src.New))
		}
		rawPatch := editor.FormatPatch(patches)
		if parsed, err := editor.ParsePatch(rawPatch); err == nil && len(parsed) > 0 {
			patches = parsed
		}
	}

	reg := vim.NewActionRegistry()
	eng := vim.NewEngine(reg)
	bgCtx, bgCancel := context.WithCancel(context.Background())

	homeDir := strings.TrimSpace(opts.HomeDir)
	if homeDir == "" && opts.ConfigMgr != nil {
		if snap := opts.ConfigMgr.Current(); snap != nil {
			homeDir = snap.HomeDir
		}
	}

	defaultSound := DefaultSoundConfig()
	app := &App{
		win:                        opts.Window,
		headless:                   opts.Headless,
		configMgr:                  opts.ConfigMgr,
		homeDir:                    homeDir,
		pool:                       opts.Pool,
		autoConnectLocal:           opts.AutoConnectLocal,
		bootConnecting:             bootConnecting,
		usingLivePool:              bootConnecting,
		directoryPicker:            opts.DirectoryPicker,
		settingsPage:               settingsPageGeneral,
		bgCtx:                      bgCtx,
		bgCancel:                   bgCancel,
		hostMap:                    make(map[string]client.HostState),
		thoughtExpanded:            make(map[string]bool),
		toolsExpanded:              make(map[string]bool),
		hookSeenSessions:           make(map[string]bool),
		hookSessionRunning:         make(map[string]bool),
		hookSessionError:           make(map[string]bool),
		hookHostDisconnected:       make(map[string]bool),
		hookSeenApprovals:          make(map[string]string),
		hookDiffPatches:            make(map[string]string),
		soundConfig:                defaultSound,
		sound:                      NewSoundPlayer(defaultSound, opts.Headless),
		approvalMode:               "boundary",
		autoApproveWorkspaceWrites: true,
		statusbarStyle:             "minimal",
		imeMode:                    "remember",
		editorCmd:                  "nvim",
		editorCmdDraft:             "nvim",
		editorLauncher:             opts.EditorLauncher,
		sidebarOpen:              true,
		sidebarWidth:             248,
		preferredSidebarWidth:    248,
		sidebarView:              "attention",
		insetCards:               true,
		diffOrderMode:            DiffOrderSmart,
		rightPanelOpen:           true,
		rightPanelWidth:          440,
		preferredRightPanelWidth: 440,
		rightTab:                 rightTabDiff,
		terminalOpen:               false,
		terminalHeight:             210,
		themes:                     BuiltinThemes(),
		themeIdx:                   0,
		localeOverride:             opts.InitialLocale,
		vim:                        eng,
		noteHandles:                make(map[int]ui.Handle),
		noteWasFocused:             make(map[int]bool),
		planStepHandles:            make(map[int]ui.Handle),
		focusedMsgIdx:              -1,
		commitStrategy:             "squash",
		projects:                   projects,
		diffFiles:                  diffFiles,
		parsedPatches:              patches,
		activeFileIdx:              0,
		planSteps:                  planSteps,
		nextMsgID:                  100,
		nextNoteID:                 1,
		mdOpts: markdown.Options{
			Reveal: &markdown.Reveal{Unit: markdown.ByWord},
		},
	}
	if opts.InitialLocale != "" {
		app.localePinnedByUser = true
	}

	app.rebuildFlatThreads()
	defaultSelected := false
	for i, th := range app.flatThreads {
		if th.ID == "sess-ssh-pinning" {
			app.activeIdx = i
			defaultSelected = true
			break
		}
	}
	if !defaultSelected && len(app.flatThreads) > 0 {
		app.activeIdx = 0
	}
	if th := app.activeThread(); th != nil {
		app.activeThreadID = th.ID
		app.vim.SetActiveTarget(th.ID)
	}
	app.initDiffView()
	app.registerActions()

	if app.configMgr != nil || app.homeDir != "" {
		app.ReloadConfigs()
	}

	if app.pool != nil {
		app.poolUnsub = app.pool.Subscribe(func() {
			app.poolDirty.Store(true)
			if app.win != nil {
				app.win.Invalidate()
			}
		})
		app.syncFromPool()
		if app.autoConnectLocal {
			app.startLocalAutoConnect()
		}
	}

	return app
}

// SetEditorLauncher overrides the external $EDITOR command launcher (useful for testing).
func (app *App) SetEditorLauncher(fn func(bin string, args []string) error) {
	app.editorLauncher = fn
}

// BindWindow attaches a live *mygo.Window after creation and updates window title on locale shifts.
func (app *App) BindWindow(win *mygo.Window) {
	app.win = win
	if win != nil {
		if app.currentTheme().Dark {
			mygo.Theme.SetSource(mygo.ThemeDark)
		} else {
			mygo.Theme.SetSource(mygo.ThemeLight)
		}
		if app.localeOverride != "" {
			mygo.App.SetLocale(app.localeOverride)
		}
		win.SetTitle(app.msgs().AppTitle())
	}
}

// Close releases optional native resources such as the Ghostty PTY session and background workers.
func (app *App) Close() {
	app.cancelPTYEscapeTimer()
	app.cancelWhichKeyTimer()
	app.stopPairingTicker()
	app.stopPairCopyTimer()
	app.stopToastTimer()
	if app.poolUnsub != nil {
		app.poolUnsub()
		app.poolUnsub = nil
	}
	if app.bgCancel != nil {
		app.bgCancel()
	}
	if app.term != nil {
		app.term.Close()
		app.term = nil
	}
	app.remotePTY = nil
	app.bgWG.Wait()
}

func (app *App) invalidateUI() {
	if app.win != nil {
		app.win.Invalidate()
	}
}

func (app *App) returnToNormalFocus(ctx vim.Context) {
	app.cancelPTYEscapeTimer()
	app.cancelWhichKeyTimer()
	app.titleEditActive = false
	app.flashActive = false
	prevMode := app.vim.Mode()
	if app.imeMode == "always_off" || (app.imeMode == "off_on_normal" && prevMode == vim.ModeInsert) {
		if targetID := app.vim.ActiveTarget(); targetID != "" {
			app.vim.SetSessionIME(targetID, false)
		}
	}
	app.vim.SetMode(vim.ModeNormal)
	app.vim.SetContext(ctx)
	app.modalRootHandle.Focus()
}

func (app *App) dismissAllTransientOverlays(keepSecurity bool) {
	app.cancelWhichKeyTimer()
	app.stopPairingTicker()
	app.forceWhichKey = false
	if app.vim != nil {
		app.vim.ClearPending()
		if app.flashActive {
			_, _ = app.vim.HandleFlashKey("<Esc>")
		}
	}
	app.flashActive = false
	app.pickerOpen = false
	app.pickerWasOpen = false
	app.commandOpen = false
	app.commandWasFocused = false
	app.commandErr = ""
	app.remoteModalOpen = false
	app.remoteModalWasOpen = false
	app.commitPopoverOpen = false
	app.projectModalOpen = false
	app.openProjModalErr = ""
	app.handoffModalOpen = false
	app.handoffModalErr = ""
	if !keepSecurity {
		app.securityAlert = nil
	}
}

func (app *App) selectActiveThread(th *threadItem) {
	if th == nil {
		return
	}
	switching := th.ID != app.activeThreadID
	if app.awaitingHandoffThreadID != "" && th.ID != app.awaitingHandoffThreadID {
		app.awaitingHandoffThreadID = ""
		app.awaitingHandoffUntil = time.Time{}
	}
	for i, item := range app.flatThreads {
		if item.ID == th.ID {
			app.activeIdx = i
			break
		}
	}
	app.activeThreadID = th.ID
	app.focusedMsgIdx = -1
	if switching {
		app.commitPopoverOpen = false
		app.commitMsgDraft = ""
		app.mergeConflict = nil
		app.mergeErrText = ""
		app.planEditMode = false
		app.planDirty = false
		app.planEditBackup = nil
		app.planEditOrigDirty = false
		app.planInputWasFocused = false
		app.planNewStepDraft = ""
	}
	app.vim.SetActiveTarget(th.ID)
	app.syncActiveThreadPanels(th, app.poolSnapshotOrEmpty())
}

func (app *App) setLocale(next string) {
	if next != "zh-CN" && next != "en-US" {
		return
	}
	app.localeOverride = next
	app.localePinnedByUser = true
	if app.win != nil {
		mygo.App.SetLocale(next)
		app.win.SetTitle(app.msgs().AppTitle())
	}
}

func (app *App) stopToastTimer() {
	app.toastMu.Lock()
	if app.toastTimer != nil {
		app.toastTimer.Stop()
		app.toastTimer = nil
	}
	app.toastMu.Unlock()
}

func (app *App) clearToast() {
	app.stopToastTimer()
	app.toastText = ""
	app.toastIsError = false
}

func (app *App) showToast(msg string, isError bool) {
	msg = strings.TrimSpace(msg)
	if msg == "" {
		return
	}
	app.stopToastTimer()
	app.toastText = msg
	app.toastIsError = isError
	if app.headless || app.win == nil {
		return
	}
	app.toastMu.Lock()
	app.toastTimer = time.AfterFunc(5*time.Second, func() {
		app.toastMu.Lock()
		app.toastTimer = nil
		app.toastMu.Unlock()
		if app.win != nil {
			app.win.Update(func() {
				app.toastText = ""
				app.toastIsError = false
			})
		}
	})
	app.toastMu.Unlock()
}

func (app *App) showToastError(msg string) {
	app.showToast(msg, true)
}

func (app *App) stopPairCopyTimer() {
	app.pairTickMu.Lock()
	if app.pairCopyTimer != nil {
		app.pairCopyTimer.Stop()
		app.pairCopyTimer = nil
	}
	app.pairTickMu.Unlock()
}

func (app *App) markCopiedFeedback(target string) {
	app.pairCopyTarget = target
	app.pairCopyUntil = app.clockNow().Add(1500 * time.Millisecond)
	app.stopPairCopyTimer()
	if app.headless || app.win == nil {
		return
	}
	app.pairTickMu.Lock()
	app.pairCopyTimer = time.AfterFunc(1550*time.Millisecond, func() {
		app.pairTickMu.Lock()
		app.pairCopyTimer = nil
		app.pairTickMu.Unlock()
		app.invalidateUI()
	})
	app.pairTickMu.Unlock()
}

func (app *App) startPairingTicker() {
	hostsVisible := app.remoteModalOpen || (app.settingsOpen && app.settingsPage == settingsPageHosts)
	if app.headless || app.win == nil || !hostsVisible || app.activePairBundle == nil {
		return
	}
	app.pairTickMu.Lock()
	if app.pairTickCancel != nil {
		app.pairTickMu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(app.bgCtx)
	app.pairTickCancel = cancel
	app.pairTickMu.Unlock()

	app.bgWG.Add(1)
	go func() {
		defer app.bgWG.Done()
		ticker := time.NewTicker(1 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				app.invalidateUI()
			}
		}
	}()
}

func (app *App) stopPairingTicker() {
	app.pairTickMu.Lock()
	cancel := app.pairTickCancel
	app.pairTickCancel = nil
	app.pairTickMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func isThreadRunningItem(th *threadItem) bool {
	if th == nil {
		return false
	}
	if th.Status == protocol.SessionRunning {
		return true
	}
	return len(th.Messages) > 0 && !th.Messages[len(th.Messages)-1].Done
}

func (app *App) isThreadRunning(th *threadItem) bool {
	return isThreadRunningItem(th)
}

func (app *App) isSteerBlocked(th *threadItem) bool {
	return app.isThreadRunning(th) && !th.Capabilities.CanSteer
}

func (app *App) dismissOptimisticMessage(clientMsgID string) {
	id := strings.TrimSpace(clientMsgID)
	if id == "" {
		return
	}
	if app.pool != nil {
		_ = app.pool.DismissOptimistic(id)
		app.poolDirty.Store(true)
		app.syncFromPool()
		return
	}
	if th := app.activeThread(); th != nil {
		kept := th.Messages[:0]
		for _, msg := range th.Messages {
			if msg.IsOptimistic && msg.ClientMsgID == id {
				continue
			}
			kept = append(kept, msg)
		}
		th.Messages = kept
	}
}

func (app *App) isBootConnecting() bool {
	app.poolMu.Lock()
	v := app.bootConnecting
	app.poolMu.Unlock()
	return v
}

func (app *App) renameActiveSession(th *threadItem) {
	if th == nil {
		return
	}
	title := strings.TrimSpace(th.Title)
	if title == "" {
		if app.titleEditOrig != "" {
			th.Title = app.titleEditOrig
		}
		return
	}
	if title == app.titleEditOrig {
		return
	}
	app.titleEditOrig = title
	if app.pool == nil {
		return
	}
	if !app.hasLivePoolHost(th.HostID) {
		app.showToastError(app.msgs().RemoteHostDisconnectedErr())
		return
	}
	hostID := app.resolvePoolHostID(th.HostID)
	sessID := th.ID
	app.bgWG.Add(1)
	go func() {
		defer app.bgWG.Done()
		ctx, cancel := context.WithTimeout(app.bgCtx, 5*time.Second)
		defer cancel()
		if _, err := app.pool.RenameSession(ctx, hostID, sessID, title); err != nil {
			app.enqueueActionError(err)
		}
		app.poolDirty.Store(true)
		app.invalidateUI()
	}()
}

func (app *App) remoteHostCount() int {
	if len(app.hosts) > 0 {
		count := 0
		for _, hs := range app.hosts {
			if hs.Host.Mode != protocol.TransportLocal {
				count++
			}
		}
		return count
	}
	seen := make(map[string]struct{})
	for _, pg := range app.projects {
		if pg.HostCapsule == "" || pg.HostCapsule == "local" {
			continue
		}
		seen[pg.HostCapsule] = struct{}{}
	}
	return len(seen)
}

// Vim returns the underlying UI-independent modal engine.
func (app *App) Vim() *vim.Engine { return app.vim }

// CurrentThemeName returns the active theme display name.
func (app *App) CurrentThemeName() string { return app.currentTheme().Name }

// EffectiveLocale returns the currently active UI locale ("en-US" or "zh-CN").
func (app *App) EffectiveLocale() string { return app.effectiveLocale() }

// IsProjectModalOpen reports whether the strict Open Project modal is open.
func (app *App) IsProjectModalOpen() bool { return app.projectModalOpen }

// IsSettingsOpen reports whether the in-place Settings view is open.
func (app *App) IsSettingsOpen() bool { return app.settingsOpen }

// IsHandoffModalOpen reports whether the goal-directed Handoff modal is open.
func (app *App) IsHandoffModalOpen() bool { return app.handoffModalOpen }

// SoundPlayer returns the notification sound cue player.
func (app *App) SoundPlayer() *SoundPlayer { return app.sound }

// SidebarView returns the active sidebar grouping mode ("attention" or "projects").
func (app *App) SidebarView() string { return app.sidebarView }

// InsetCards reports whether Zeron v3 inset card framing is enabled.
func (app *App) InsetCards() bool { return app.insetCards }

// DiffOrderMode returns the active diff file ordering mode ("smart" or "alpha").
func (app *App) DiffOrderMode() string { return app.diffOrderMode }

// ProjectCount returns the number of currently loaded project groups.
func (app *App) ProjectCount() int { return len(app.projects) }

// PreferredSidebarWidth returns the user's preferred sidebar width before narrow-window clamping.
func (app *App) PreferredSidebarWidth() float32 { return app.preferredSidebarWidth }

// PreferredRightPanelWidth returns the user's preferred right review panel width before narrow-window clamping.
func (app *App) PreferredRightPanelWidth() float32 { return app.preferredRightPanelWidth }

// SidebarWidth returns the last rendered effective sidebar width.
func (app *App) SidebarWidth() float32 { return app.sidebarWidth }

// RightPanelWidth returns the last rendered effective right panel width.
func (app *App) RightPanelWidth() float32 { return app.rightPanelWidth }

func (app *App) chromeHorizontalOverhead() float32 {
	if app.insetCards {
		return 24
	}
	return 8
}

func (app *App) effectiveSidebarWidth(winW float32) float32 {
	w := clampFloat32(app.preferredSidebarWidth, 200, 380)
	if winW > 0 && winW < 1040 && app.sidebarOpen && app.rightPanelOpen {
		w = min(w, 200)
	}
	return w
}

func (app *App) effectiveRightPanelLayout(winW float32) (firstMin, secondMin, secondMax, effRight float32) {
	firstMin = 360
	secondMin = 300
	secondMax = 680
	effSide := float32(0)
	if app.sidebarOpen {
		effSide = app.effectiveSidebarWidth(winW)
	}
	overhead := app.chromeHorizontalOverhead()
	if winW > 0 && winW < 1040 && app.sidebarOpen && app.rightPanelOpen {
		firstMin = 320
		secondMin = 280
		avail := max(secondMin, winW-effSide-firstMin-overhead)
		secondMax = min(secondMax, avail)
	} else if winW > 0 && winW < 1120 && app.sidebarOpen {
		avail := max(secondMin, winW-effSide-firstMin-overhead)
		secondMax = min(secondMax, avail)
	}
	effRight = clampFloat32(app.preferredRightPanelWidth, secondMin, secondMax)
	return firstMin, secondMin, secondMax, effRight
}

func (app *App) estimatedCenterWidth(winW float32) float32 {
	if winW <= 0 {
		return 0
	}
	w := winW - app.chromeHorizontalOverhead()
	if app.sidebarOpen {
		w -= app.effectiveSidebarWidth(winW)
	}
	if app.rightPanelOpen {
		_, _, _, effRight := app.effectiveRightPanelLayout(winW)
		w -= effRight
	}
	if w < 200 {
		return 200
	}
	return w
}

func (app *App) currentTheme() ThemeSpec {
	return app.themes[app.themeIdx%len(app.themes)]
}

func (app *App) effectiveLocale() string {
	if app.localeOverride != "" {
		return app.localeOverride
	}
	loc := i18n.Locale()
	if strings.HasPrefix(strings.ToLower(loc), "zh") {
		return "zh-CN"
	}
	return "en-US"
}

func (app *App) msgs() locales.Messages {
	return locales.In(app.effectiveLocale())
}

func (app *App) activeThread() *threadItem {
	if len(app.flatThreads) == 0 {
		return nil
	}
	idx := max(0, min(app.activeIdx, len(app.flatThreads)-1))
	return app.flatThreads[idx]
}

func (app *App) rebuildFlatThreads() {
	app.flatThreads = app.flatThreads[:0]
	q := strings.ToLower(strings.TrimSpace(app.sidebarQuery))
	var matched []*threadItem
	for _, pg := range app.projects {
		for _, th := range pg.Threads {
			if q != "" &&
				!strings.Contains(strings.ToLower(th.Title), q) &&
				!strings.Contains(strings.ToLower(pg.Name), q) &&
				!strings.Contains(strings.ToLower(th.SourceBranch()), q) {
				continue
			}
			matched = append(matched, th)
		}
	}
	if app.sidebarView == "attention" {
		var needsYou, working, ready []*threadItem
		for _, th := range matched {
			switch {
			case th.NeedsAttention():
				needsYou = append(needsYou, th)
			case app.isThreadRunning(th):
				working = append(working, th)
			default:
				ready = append(ready, th)
			}
		}
		app.flatThreads = append(app.flatThreads, needsYou...)
		app.flatThreads = append(app.flatThreads, working...)
		app.flatThreads = append(app.flatThreads, ready...)
	} else {
		app.flatThreads = append(app.flatThreads, matched...)
	}
	if app.activeThreadID != "" {
		for i, th := range app.flatThreads {
			if th.ID == app.activeThreadID {
				app.activeIdx = i
				return
			}
		}
	}
	if app.activeIdx >= len(app.flatThreads) {
		app.activeIdx = max(0, len(app.flatThreads)-1)
	}
}

func (app *App) initDiffView() {
	app.diffState = &editor.DiffState{
		Layout:      editor.DiffUnified,
		HunkActions: true,
		Wrap:        true,
	}
	app.diffState.OnGutterButton = func(r editor.DiffLineRange) {
		app.addInlineNote(r.Side, r.End)
	}
	app.diffState.RenderAnnotation = func(c *ui.Context, a editor.DiffAnnotation) {
		noteID, ok := a.Key.(int)
		if !ok {
			return
		}
		app.renderDiffNoteCard(c, noteID)
	}
	app.diffState.RenderHunkActions = func(c *ui.Context, bar ui.Element, a *editor.DiffHunkActions) {
		t := c.Theme()
		m := app.msgs()
		bar.Row().Gap(t.Space(1))
		bar.Children(func() {
			if ui.Button(c.Key(fmt.Sprintf("hunk-revert-%d", a.Index)), m.DiffRevertHunk()).
				Padding(1, 6).
				Clicked() {
				app.revertDiffHunk(a.Index)
			}
			if ui.Button(c.Key(fmt.Sprintf("hunk-keep-%d", a.Index)), m.DiffKeepHunk()).
				Padding(1, 6).
				Clicked() {
				app.applyDiffHunk(a.Index)
			}
		})
	}
	if len(app.parsedPatches) > 0 {
		app.diffNotes = append(app.diffNotes, diffNote{
			ID:      app.nextNoteID,
			FileIdx: 0,
			Side:    editor.DiffNew,
			Line:    21,
			Text:    "3 consecutive keepalive misses trigger reconnect + after_seq replay.",
		})
		app.nextNoteID++
		app.selectDiffFile(0)
	}
}

func (app *App) selectDiffFile(idx int) {
	if len(app.parsedPatches) == 0 {
		return
	}
	idx = max(0, min(idx, len(app.parsedPatches)-1))
	app.activeFileIdx = idx
	if !app.usingLivePool && idx < len(sampleDiffSources) {
		src := sampleDiffSources[idx]
		if err := app.diffState.SetPatchFiles(app.parsedPatches[idx], src.Old, src.New); err != nil {
			app.diffState.SetPatch(app.parsedPatches[idx])
		}
		if app.diffState.Old != nil {
			lang := editor.LanguageFor(src.Path)
			app.diffState.Old.SetLanguage(lang)
			app.diffState.New.SetLanguage(lang)
		}
	} else {
		app.diffState.SetPatch(app.parsedPatches[idx])
	}
	app.syncDiffAnnotations()
}

func (app *App) syncDiffAnnotations() {
	app.diffState.Annotations = app.diffState.Annotations[:0]
	for _, n := range app.diffNotes {
		if n.FileIdx != app.activeFileIdx {
			continue
		}
		explicitLines := strings.Count(n.Text, "\n") + 1
		wrappedLines := len([]rune(n.Text))/38 + 1
		lineCount := max(explicitLines, wrappedLines)
		h := max(96, 78+lineCount*18)
		app.diffState.Annotations = append(app.diffState.Annotations, editor.DiffAnnotation{
			Side:   n.Side,
			Line:   n.Line,
			Height: float32(h),
			Key:    n.ID,
		})
	}
}

func (app *App) addInlineNote(side editor.DiffSide, line int) {
	noteID := app.nextNoteID
	app.diffNotes = append(app.diffNotes, diffNote{
		ID:      noteID,
		FileIdx: app.activeFileIdx,
		Side:    side,
		Line:    max(0, line),
		Text:    app.msgs().DiffDefaultNoteTemplate(line + 1),
	})
	app.nextNoteID++
	app.pendingFocusNoteID = noteID
	app.vim.SetMode(vim.ModeDiffNote)
	app.vim.SetContext(vim.CtxDiff)
	app.syncDiffAnnotations()
}

func (app *App) sendAllDiffNotes() {
	if len(app.diffNotes) == 0 || app.sendingNotes {
		return
	}
	notes := append([]diffNote(nil), app.diffNotes...)
	th := app.activeThread()
	if app.pool != nil {
		if th == nil || !app.hasLivePoolHost(th.HostID) {
			app.showToastError(app.msgs().RemoteHostDisconnectedErr())
			return
		}
		anns := make([]protocol.InlineAnnotation, 0, len(notes))
		for _, n := range notes {
			fp := "file"
			if n.FileIdx >= 0 && n.FileIdx < len(app.diffFiles) {
				fp = app.diffFiles[n.FileIdx].Path
			}
			sideStr := "new"
			if n.Side == editor.DiffOld {
				sideStr = "old"
			}
			anns = append(anns, protocol.InlineAnnotation{
				ID:        fmt.Sprintf("note-%d", n.ID),
				FilePath:  fp,
				Side:      sideStr,
				Line:      n.Line + 1,
				Comment:   n.Text,
				CreatedAt: time.Now().UTC(),
			})
		}
		hostID := app.resolvePoolHostID(th.HostID)
		sessID := th.ID
		app.sendingNotes = true
		app.bgWG.Add(1)
		go func() {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 8*time.Second)
			defer cancel()
			err := app.pool.SubmitAnnotations(ctx, hostID, protocol.SubmitAnnotationsParams{
				SessionID:   sessID,
				Annotations: anns,
			})
			app.poolMu.Lock()
			if err == nil {
				app.pendingClearAllNotes = true
			}
			app.pendingSendingNotesDone = true
			app.poolMu.Unlock()
			if err != nil {
				app.enqueueActionError(err)
			}
			app.poolDirty.Store(true)
			app.invalidateUI()
		}()
		return
	}
	for _, n := range notes {
		app.sendAnnotationToAgent(n)
	}
}

func (app *App) applyDiffHunk(hunkIdx int) {
	app.handleDiffHunkAction(hunkIdx, false)
}

func (app *App) revertDiffHunk(hunkIdx int) {
	app.handleDiffHunkAction(hunkIdx, true)
}

func (app *App) handleDiffHunkAction(hunkIdx int, revert bool) {
	if app.diffState == nil {
		return
	}
	var patchText string
	if app.activeFileIdx >= 0 && app.activeFileIdx < len(app.parsedPatches) {
		fp := app.parsedPatches[app.activeFileIdx]
		if hunkIdx >= 0 && hunkIdx < len(fp.Hunks) {
			single := editor.FilePatch{
				OldName: fp.OldName,
				NewName: fp.NewName,
				Hunks:   []editor.PatchHunk{fp.Hunks[hunkIdx]},
			}
			patchText = editor.FormatPatch([]editor.FilePatch{single})
		} else {
			patchText = editor.FormatPatch([]editor.FilePatch{fp})
		}
	}

	th := app.activeThread()
	if app.pool != nil {
		if th == nil || !app.hasLivePoolHost(th.HostID) {
			app.showToastError(app.msgs().RemoteHostDisconnectedErr())
			return
		}
	}

	hunks := app.diffState.Hunks()
	if hunkIdx >= 0 && hunkIdx < len(hunks) {
		if revert {
			app.diffState.Revert(hunkIdx)
		} else {
			app.diffState.Accept(hunkIdx)
		}
	}

	if th != nil && app.pool != nil && th.WorktreeID != "" && patchText != "" {
		hostID := app.resolvePoolHostID(th.HostID)
		wtID := th.WorktreeID
		app.bgWG.Add(1)
		go func() {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 8*time.Second)
			defer cancel()
			var err error
			if revert {
				err = app.pool.RevertHunk(ctx, hostID, wtID, patchText)
			} else {
				err = app.pool.ApplyHunk(ctx, hostID, wtID, patchText)
			}
			if err != nil {
				app.enqueueActionError(err)
			}
			_, _ = app.pool.DiffWorktree(ctx, hostID, wtID)
			app.poolDirty.Store(true)
			app.invalidateUI()
		}()
	}
}

func (app *App) orderedDiffFiles() []OrderedDiffFile {
	return OrderDiffFiles(app.diffFiles, app.diffOrderMode)
}

func (app *App) moveNav(delta int) {
	switch app.vim.Context() {
	case vim.CtxDiff:
		ordered := app.orderedDiffFiles()
		if len(ordered) > 0 {
			curPos := 0
			for i, item := range ordered {
				if item.OriginalIdx == app.activeFileIdx {
					curPos = i
					break
				}
			}
			nextPos := max(0, min(len(ordered)-1, curPos+delta))
			app.selectDiffFile(ordered[nextPos].OriginalIdx)
		}
	case vim.CtxTimeline:
		th := app.activeThread()
		if th != nil && len(th.Messages) > 0 {
			if app.focusedMsgIdx < 0 || app.focusedMsgIdx >= len(th.Messages) {
				app.focusedMsgIdx = len(th.Messages) - 1
			}
			app.focusedMsgIdx = max(0, min(len(th.Messages)-1, app.focusedMsgIdx+delta))
			app.timelineList.ScrollIntoView(app.focusedMsgIdx)
		}
	default:
		if len(app.flatThreads) > 0 {
			app.activeIdx = max(0, min(len(app.flatThreads)-1, app.activeIdx+delta))
			app.selectActiveThread(app.activeThread())
		}
	}
}

func (app *App) jumpNavExtreme(top bool, count int) {
	switch app.vim.Context() {
	case vim.CtxDiff:
		ordered := app.orderedDiffFiles()
		if len(ordered) > 0 {
			pos := 0
			if !top {
				pos = len(ordered) - 1
			}
			if count > 0 {
				pos = max(0, min(len(ordered)-1, count-1))
			}
			app.selectDiffFile(ordered[pos].OriginalIdx)
		}
	case vim.CtxTimeline:
		th := app.activeThread()
		if th != nil && len(th.Messages) > 0 {
			idx := 0
			if !top {
				idx = len(th.Messages) - 1
			}
			if count > 0 {
				idx = max(0, min(len(th.Messages)-1, count-1))
			}
			app.focusedMsgIdx = idx
			app.timelineList.ScrollIntoView(idx)
		}
	default:
		if len(app.flatThreads) > 0 {
			idx := 0
			if !top {
				idx = len(app.flatThreads) - 1
			}
			if count > 0 {
				idx = max(0, min(len(app.flatThreads)-1, count-1))
			}
			app.activeIdx = idx
			app.selectActiveThread(app.activeThread())
		}
	}
}

func (app *App) toggleActiveThoughtFold() {
	th := app.activeThread()
	if th == nil || len(th.Messages) == 0 {
		return
	}
	if app.focusedMsgIdx >= 0 && app.focusedMsgIdx < len(th.Messages) {
		msg := th.Messages[app.focusedMsgIdx]
		if msg.ThoughtText != "" {
			msg.ThoughtOpen = !msg.ThoughtOpen
			if msg.MsgKey != "" {
				app.thoughtExpanded[msg.MsgKey] = msg.ThoughtOpen
			}
			return
		}
	}
	for i := len(th.Messages) - 1; i >= 0; i-- {
		if th.Messages[i].ThoughtText != "" {
			th.Messages[i].ThoughtOpen = !th.Messages[i].ThoughtOpen
			if th.Messages[i].MsgKey != "" {
				app.thoughtExpanded[th.Messages[i].MsgKey] = th.Messages[i].ThoughtOpen
			}
			return
		}
	}
}

func (app *App) toggleActiveToolsFold() {
	th := app.activeThread()
	if th == nil || len(th.Messages) == 0 {
		return
	}
	hasWork := func(msg *timelineMessage) bool {
		return msg != nil && (msg.WorkLogFiles != "" || len(msg.WorkLogEntries) > 0 || len(msg.ToolCalls) > 0)
	}
	if app.focusedMsgIdx >= 0 && app.focusedMsgIdx < len(th.Messages) {
		msg := th.Messages[app.focusedMsgIdx]
		if hasWork(msg) {
			key := msg.toolFoldKey()
			app.toolsExpanded[key] = !app.toolsExpanded[key]
			return
		}
	}
	for i := len(th.Messages) - 1; i >= 0; i-- {
		if hasWork(th.Messages[i]) {
			key := th.Messages[i].toolFoldKey()
			app.toolsExpanded[key] = !app.toolsExpanded[key]
			return
		}
	}
}

func (app *App) jumpNextNeedsYou() {
	var attentionThreads []*threadItem
	for _, th := range app.flatThreads {
		if th.NeedsAttention() {
			attentionThreads = append(attentionThreads, th)
		}
	}
	if len(attentionThreads) == 0 {
		app.showToast(app.msgs().SidebarAllClear(), false)
		return
	}
	cur := app.activeThread()
	next := attentionThreads[0]
	if cur != nil {
		for i, th := range attentionThreads {
			if th.ID == cur.ID {
				next = attentionThreads[(i+1)%len(attentionThreads)]
				break
			}
		}
	}
	app.selectActiveThread(next)
	app.returnToNormalFocus(vim.CtxChat)
}

func (app *App) isActivePlanSaving() bool {
	return app.planSavingInFlight && app.planSavingSessionID != "" && app.activeThreadID == app.planSavingSessionID
}

func (app *App) enterPlanEditMode() {
	if !app.planEditMode {
		app.planEditBackup = append([]protocol.PlanStep(nil), app.planSteps...)
		app.planEditOrigDirty = app.planDirty
	}
	app.planEditMode = true
	app.rightPanelOpen = true
	app.rightTab = rightTabPlan
}

func (app *App) cancelPlanEditMode() {
	if app.isActivePlanSaving() {
		return
	}
	app.planSteps = append([]protocol.PlanStep(nil), app.planEditBackup...)
	app.planDirty = app.planEditOrigDirty
	app.planEditBackup = nil
	app.planEditOrigDirty = false
	app.planNewStepDraft = ""
	app.planEditMode = false
	app.planInputWasFocused = false
	clear(app.planStepHandles)
	if app.vim.Mode() == vim.ModeInsert && app.vim.Context() != vim.CtxComposer {
		app.returnToNormalFocus(vim.CtxDiff)
	}
}

func (app *App) deletePlanStep(idx int) {
	if idx < 0 || idx >= len(app.planSteps) || app.isActivePlanSaving() {
		return
	}
	app.planSteps = append(app.planSteps[:idx], app.planSteps[idx+1:]...)
	app.planDirty = true
	nextHandles := make(map[int]ui.Handle, len(app.planSteps))
	for k, h := range app.planStepHandles {
		if k < idx {
			nextHandles[k] = h
		} else if k > idx {
			nextHandles[k-1] = h
		}
	}
	app.planStepHandles = nextHandles
}

func (app *App) togglePlanEditMode() {
	if app.isActivePlanSaving() {
		return
	}
	if !app.planEditMode {
		app.enterPlanEditMode()
		return
	}
	app.planEditMode = false
	app.planEditBackup = nil
	app.planEditOrigDirty = false
	app.planInputWasFocused = false
	if app.vim.Mode() == vim.ModeInsert && app.vim.Context() != vim.CtxComposer {
		app.returnToNormalFocus(vim.CtxDiff)
	}
}

func (app *App) submitRevisedPlan() {
	if app.planSavingInFlight {
		return
	}
	th := app.activeThread()
	if th == nil {
		return
	}
	cleaned := make([]protocol.PlanStep, 0, len(app.planSteps))
	for i, st := range app.planSteps {
		title := strings.TrimSpace(st.Title)
		if title == "" {
			continue
		}
		id := strings.TrimSpace(st.ID)
		if id == "" {
			id = fmt.Sprintf("step-%d", i+1)
		}
		status := strings.TrimSpace(st.Status)
		if status == "" {
			status = "pending"
		}
		cleaned = append(cleaned, protocol.PlanStep{
			ID:     id,
			Title:  title,
			Status: status,
		})
	}
	app.planSteps = cleaned

	if app.pool != nil {
		if !app.hasLivePoolHost(th.HostID) {
			app.showToastError(app.msgs().RemoteHostDisconnectedErr())
			return
		}
		hostID := app.resolvePoolHostID(th.HostID)
		sessID := th.ID
		stepsCopy := append([]protocol.PlanStep(nil), cleaned...)
		app.planSavingInFlight = true
		app.planSavingSessionID = sessID
		app.bgWG.Add(1)
		go func() {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 8*time.Second)
			defer cancel()
			err := app.pool.UpdatePlan(ctx, hostID, protocol.UpdatePlanParams{
				SessionID:   sessID,
				Steps:       stepsCopy,
				SendToAgent: true,
			})
			res := pendingPlanResult{sessionID: sessID}
			if err != nil {
				res.errText = app.localizeRPCError(err)
			} else {
				res.saved = true
			}
			app.poolMu.Lock()
			app.pendingPlanResults = append(app.pendingPlanResults, res)
			app.poolMu.Unlock()
			app.poolDirty.Store(true)
			app.invalidateUI()
		}()
		return
	}

	var summary strings.Builder
	summary.WriteString(app.msgs().PlanSendRevisedBtn())
	summary.WriteString(":\n")
	for _, st := range cleaned {
		fmt.Fprintf(&summary, "- [%s] %s\n", st.Status, st.Title)
	}
	app.nextMsgID++
	th.Messages = append(th.Messages, &timelineMessage{
		ID:      app.nextMsgID,
		MsgKey:  fmt.Sprintf("plan-rev-%d", app.nextMsgID),
		Role:    protocol.RoleUser,
		Content: strings.TrimSpace(summary.String()),
		Done:    true,
	})
	app.planDirty = false
	app.planEditMode = false
	app.planEditBackup = nil
	app.planEditOrigDirty = false
	app.planInputWasFocused = false
	app.showToast(app.msgs().PlanRevisedToast(), false)
	app.returnToNormalFocus(vim.CtxDiff)
}

func parseCountArg(args map[string]string) int {
	if args == nil {
		return 1
	}
	raw, ok := args["count"]
	if !ok || raw == "" {
		return 1
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return 1
	}
	return n
}

func (app *App) registerActions() {
	reg := app.vim.Registry()

	reg.Register(vim.ActionModeInsert, "Enter INSERT mode in composer", func(map[string]string) error {
		app.dismissAllTransientOverlays(true)
		if th := app.activeThread(); th != nil {
			app.vim.SetActiveTarget(th.ID)
			if app.imeMode == "always_off" {
				app.vim.SetSessionIME(th.ID, false)
			}
		} else if app.imeMode == "always_off" {
			if targetID := app.vim.ActiveTarget(); targetID != "" {
				app.vim.SetSessionIME(targetID, false)
			}
		}
		app.vim.SetTokenPrefix(lastWordPrefix(app.composerDraft))
		app.vim.SetMode(vim.ModeInsert)
		app.vim.SetContext(vim.CtxComposer)
		app.composerHandle.Focus()
		return nil
	})

	reg.Register(vim.ActionModeNormal, "Return to NORMAL modal state", func(map[string]string) error {
		ctx := vim.CtxChat
		switch app.vim.Context() {
		case vim.CtxSidebar, vim.CtxDiff, vim.CtxTimeline:
			ctx = app.vim.Context()
		}
		app.dismissAllTransientOverlays(true)
		app.returnToNormalFocus(ctx)
		return nil
	})

	reg.Register(vim.ActionModeTerminal, "Focus Ghostty PTY drawer", func(map[string]string) error {
		app.toggleTerminal(true)
		return nil
	})

	reg.Register(vim.ActionNavDown, "Select next item in active context", func(args map[string]string) error {
		app.moveNav(parseCountArg(args))
		return nil
	})

	reg.Register(vim.ActionNavUp, "Select previous item in active context", func(args map[string]string) error {
		app.moveNav(-parseCountArg(args))
		return nil
	})

	reg.Register(vim.ActionNavDownFast, "Jump 5 items down in active context", func(args map[string]string) error {
		app.moveNav(5 * parseCountArg(args))
		return nil
	})

	reg.Register(vim.ActionNavUpFast, "Jump 5 items up in active context", func(args map[string]string) error {
		app.moveNav(-5 * parseCountArg(args))
		return nil
	})

	reg.Register(vim.ActionNavLineStart, "Jump to start of line or first pane item", func(map[string]string) error {
		app.jumpNavExtreme(true, 0)
		return nil
	})

	reg.Register(vim.ActionNavLineEnd, "Jump to end of line or last pane item", func(map[string]string) error {
		app.jumpNavExtreme(false, 0)
		return nil
	})

	reg.Register(vim.ActionNavTop, "Jump to top item", func(args map[string]string) error {
		c := 0
		if args != nil && args["count"] != "" {
			if parsed, err := strconv.Atoi(args["count"]); err == nil && parsed > 1 {
				c = parsed
			}
		}
		app.jumpNavExtreme(true, c)
		return nil
	})

	reg.Register(vim.ActionNavBottom, "Jump to bottom item", func(args map[string]string) error {
		c := 0
		if args != nil && args["count"] != "" {
			if parsed, err := strconv.Atoi(args["count"]); err == nil && parsed > 1 {
				c = parsed
			}
		}
		app.jumpNavExtreme(false, c)
		return nil
	})

	reg.Register(vim.ActionNavLeft, "Focus sidebar context", func(map[string]string) error {
		app.sidebarOpen = true
		app.vim.SetContext(vim.CtxSidebar)
		return nil
	})

	reg.Register(vim.ActionNavRight, "Focus right review panel or chat", func(map[string]string) error {
		if app.rightPanelOpen {
			app.vim.SetContext(vim.CtxDiff)
		} else {
			app.vim.SetContext(vim.CtxChat)
		}
		return nil
	})

	reg.Register(vim.ActionPaneLeft, "Move focus to left pane", func(map[string]string) error {
		app.sidebarOpen = true
		app.vim.SetContext(vim.CtxSidebar)
		return nil
	})

	reg.Register(vim.ActionPaneRight, "Move focus to right review drawer", func(map[string]string) error {
		app.rightPanelOpen = true
		app.vim.SetContext(vim.CtxDiff)
		return nil
	})

	reg.Register(vim.ActionPaneDown, "Move focus to bottom terminal drawer", func(map[string]string) error {
		app.toggleTerminal(true)
		return nil
	})

	reg.Register(vim.ActionPaneUp, "Move focus to center chat timeline", func(map[string]string) error {
		app.returnToNormalFocus(vim.CtxTimeline)
		return nil
	})

	reg.Register(vim.ActionToggleSidebar, "Toggle collapsible sidebar", func(map[string]string) error {
		app.sidebarOpen = !app.sidebarOpen
		if !app.sidebarOpen && app.vim.Context() == vim.CtxSidebar {
			app.vim.SetContext(vim.CtxChat)
		}
		return nil
	})

	reg.Register(vim.ActionToggleRightPanel, "Toggle right review drawer", func(map[string]string) error {
		app.rightPanelOpen = !app.rightPanelOpen
		if !app.rightPanelOpen && app.vim.Context() == vim.CtxDiff {
			app.vim.SetContext(vim.CtxChat)
		}
		return nil
	})

	reg.Register(vim.ActionToggleTerminal, "Toggle bottom Ghostty PTY drawer", func(map[string]string) error {
		app.toggleTerminal(!app.terminalOpen)
		return nil
	})

	reg.Register(vim.ActionPTYLeave, "Leave PTY focus back to NORMAL mode", func(map[string]string) error {
		app.returnToNormalFocus(vim.CtxChat)
		return nil
	})

	reg.Register(vim.ActionPickerOpen, "Open dual-column fuzzy picker", func(args map[string]string) error {
		cat := pickerCatAll
		if args != nil && args["category"] != "" {
			cat = args["category"]
		}
		app.openPicker(cat)
		return nil
	})

	reg.Register(vim.ActionCommandOpen, "Open command bar", func(map[string]string) error {
		app.openCommandBar()
		return nil
	})

	reg.Register(vim.ActionComposerSubmit, "Submit composer prompt", func(map[string]string) error {
		app.submitPrompt()
		return nil
	})

	reg.Register(vim.ActionComposerNewline, "Insert newline in composer", func(map[string]string) error {
		return nil
	})

	reg.Register(vim.ActionComposerQueue, "Queue follow-up prompt", func(map[string]string) error {
		app.queuePrompt()
		return nil
	})

	reg.Register(vim.ActionComposerSteer, "Steer active turn", func(map[string]string) error {
		app.steerPrompt()
		return nil
	})

	reg.Register(vim.ActionTurnStop, "Stop active turn", func(map[string]string) error {
		app.cancelActiveTurn(app.activeThread())
		return nil
	})

	reg.Register(vim.ActionSidebarViewAttention, "Switch sidebar to Attention view", func(map[string]string) error {
		app.setSidebarViewPreference("attention")
		return nil
	})

	reg.Register(vim.ActionSidebarViewProjects, "Switch sidebar to Projects view", func(map[string]string) error {
		app.setSidebarViewPreference("projects")
		return nil
	})

	reg.Register(vim.ActionSidebarCycleView, "Cycle sidebar Attention/Projects view", func(map[string]string) error {
		next := "projects"
		if app.sidebarView == "projects" {
			next = "attention"
		}
		app.setSidebarViewPreference(next)
		return nil
	})

	reg.Register(vim.ActionJumpNextNeedsYou, "Jump to next thread needing attention", func(map[string]string) error {
		app.jumpNextNeedsYou()
		return nil
	})

	reg.Register(vim.ActionDiffToggleOrder, "Toggle smart/alphabetical diff order", func(map[string]string) error {
		next := DiffOrderAlpha
		if app.diffOrderMode == DiffOrderAlpha {
			next = DiffOrderSmart
		}
		app.setDiffOrderPreference(next)
		return nil
	})

	reg.Register(vim.ActionTimelineToggleTools, "Toggle tool/worklog fold in timeline", func(map[string]string) error {
		app.toggleActiveToolsFold()
		return nil
	})

	reg.Register(vim.ActionSessionHandoff, "Open goal-directed session handoff modal", func(map[string]string) error {
		app.openHandoffModal()
		return nil
	})

	reg.Register(vim.ActionPlanEditToggle, "Toggle editable plan mode", func(map[string]string) error {
		app.togglePlanEditMode()
		return nil
	})

	reg.Register(vim.ActionToggleInsetCards, "Toggle inset card shell framing", func(map[string]string) error {
		app.setInsetCardsPreference(!app.insetCards)
		return nil
	})

	reg.Register(vim.ActionToggleSound, "Toggle notification sound cues", func(map[string]string) error {
		app.setSoundEnabledPreference(!app.soundConfig.Enabled)
		return nil
	})

	reg.Register(vim.ActionToggleIME, "Toggle per-session composer IME memory", func(map[string]string) error {
		targetID := "composer"
		if th := app.activeThread(); th != nil {
			targetID = th.ID
		}
		app.vim.SetActiveTarget(targetID)
		app.vim.ToggleSessionIME(targetID)
		return nil
	})

	reg.Register(vim.ActionTimelineToggleFold, "Toggle thought fold in active timeline message", func(map[string]string) error {
		app.toggleActiveThoughtFold()
		return nil
	})

	reg.Register(vim.ActionToggleCommitPopover, "Toggle linear merge commit popover", func(map[string]string) error {
		opening := !app.commitPopoverOpen
		if opening {
			app.dismissAllTransientOverlays(true)
			app.commitPopoverOpen = true
			if app.commitStrategy == "" {
				app.commitStrategy = "squash"
			}
			if strings.TrimSpace(app.commitMsgDraft) == "" {
				if th := app.activeThread(); th != nil && th.SourceBranch() != "" {
					scope := strings.TrimPrefix(th.SourceBranch(), "feat/")
					app.commitMsgDraft = fmt.Sprintf("feat(%s): %s", scope, th.Title)
				}
			}
			app.rightPanelOpen = true
			app.rightTab = rightTabDiff
		} else {
			app.commitPopoverOpen = false
		}
		return nil
	})

	reg.Register(vim.ActionDiffAddNote, "Add inline review note to active diff line", func(map[string]string) error {
		app.rightPanelOpen = true
		app.rightTab = rightTabDiff
		targetLine := 0
		if app.diffState != nil {
			if hunks := app.diffState.Hunks(); len(hunks) > 0 {
				targetLine = max(0, hunks[0].NewStart)
			}
		}
		app.addInlineNote(editor.DiffNew, targetLine)
		return nil
	})

	reg.Register(vim.ActionDiffSendAllNotes, "Send all inline diff notes to agent", func(map[string]string) error {
		app.sendAllDiffNotes()
		return nil
	})

	reg.Register(vim.ActionDiffApplyHunk, "Keep/apply active diff hunk", func(map[string]string) error {
		app.applyDiffHunk(0)
		return nil
	})

	reg.Register(vim.ActionDiffRevertHunk, "Revert active diff hunk", func(map[string]string) error {
		app.revertDiffHunk(0)
		return nil
	})

	reg.Register(vim.ActionFlashStart, "Start Flash jump mode", func(map[string]string) error {
		app.startFlashMode()
		return nil
	})

	reg.Register(vim.ActionApprovalOnce, "Approve pending request once", func(map[string]string) error {
		app.resolveApproval(protocol.DecisionApproveOnce)
		return nil
	})

	reg.Register(vim.ActionApprovalSession, "Approve for session", func(map[string]string) error {
		app.resolveApproval(protocol.DecisionApproveSession)
		return nil
	})

	reg.Register(vim.ActionApprovalDeny, "Deny pending request", func(map[string]string) error {
		app.resolveApproval(protocol.DecisionDeny)
		return nil
	})

	reg.Register(vim.ActionCycleTheme, "Cycle built-in and custom themes", func(map[string]string) error {
		nextIdx := (app.themeIdx + 1) % len(app.themes)
		app.setThemePreference(app.themes[nextIdx].Name)
		return nil
	})

	reg.Register(vim.ActionToggleLocale, "Toggle zh-CN and en-US locales", func(map[string]string) error {
		next := "zh-CN"
		if app.effectiveLocale() == "zh-CN" {
			next = "en-US"
		}
		app.setLanguagePreference(next)
		return nil
	})

	reg.Register(vim.ActionTogglePreset, "Toggle qwerty-hjkl and colemak-neui keymap presets", func(map[string]string) error {
		next := vim.PresetColemakNEUI
		if app.vim.Preset() == vim.PresetColemakNEUI {
			next = vim.PresetQwertyHJKL
		}
		app.setPresetPreference(next)
		return nil
	})

	reg.Register(vim.ActionNewThread, "Create a new thread in active project", func(map[string]string) error {
		app.createNewThread(0)
		return nil
	})

	reg.Register(actionRemoteHostsOpen, "Open Hosts & Pairing", func(map[string]string) error {
		app.openSettings(settingsPageHosts)
		return nil
	})

	reg.Register(actionProjectOpenModal, "Open project modal", func(map[string]string) error {
		app.openProjectModal(false)
		return nil
	})

	reg.Register(actionSettingsOpen, "Open Settings", func(map[string]string) error {
		if app.settingsOpen {
			app.closeSettings()
		} else {
			app.openSettings(app.settingsPage)
		}
		return nil
	})

	reg.Register(actionSettingsClose, "Close Settings and return to workspace", func(map[string]string) error {
		app.closeSettings()
		return nil
	})

	reg.Register(actionOpenInEditor, "Open active file in configured $EDITOR", func(args map[string]string) error {
		file := ""
		line := 1
		if args != nil {
			file = args["file"]
			if l, err := strconv.Atoi(args["line"]); err == nil && l > 0 {
				line = l
			}
		}
		return app.OpenInEditor(file, line)
	})

	reg.Register(actionForkSession, "Fork active session thread", func(map[string]string) error {
		app.forkActiveThread()
		return nil
	})

	// MF-2: Inject default desktop shortcuts (<Cmd-,>, <Cmd-o>) cleanly through vim.Engine.
	app.defaultShortcutsBound = nil
	app.ensureDefaultShortcuts(nil)
}

func (app *App) toggleTerminal(open bool) {
	app.terminalOpen = open
	if open {
		app.vim.SetMode(vim.ModeTerminal)
		app.vim.SetContext(vim.CtxPTY)
		if !app.headless && app.term == nil && app.termErr == "" {
			app.spawnPTY()
		}
		app.termHandle.Focus()
	} else if app.vim.Mode() == vim.ModeTerminal {
		app.returnToNormalFocus(vim.CtxChat)
	}
}

func (app *App) cancelPTYEscapeTimer() {
	app.ptyEscMu.Lock()
	if app.ptyEscTimer != nil {
		app.ptyEscTimer.Stop()
		app.ptyEscTimer = nil
	}
	app.ptyEscMu.Unlock()
}

func (app *App) schedulePTYEscapePassthrough() {
	app.cancelPTYEscapeTimer()
	app.ptyEscMu.Lock()
	app.ptyEscTimer = time.AfterFunc(250*time.Millisecond, func() {
		app.ptyEscMu.Lock()
		app.ptyEscTimer = nil
		app.ptyEscMu.Unlock()
		flush := func() {
			if app.vim.Mode() == vim.ModeTerminal && app.vim.PendingSeq() == "<Esc>" {
				app.vim.ClearPending()
				if app.term != nil {
					app.term.Send([]byte{0x1b})
				}
			}
		}
		if app.win != nil {
			app.win.Update(flush)
		} else {
			flush()
		}
	})
	app.ptyEscMu.Unlock()
}

func (app *App) terminalOnKeyHook(mods ui.Modifiers, key ui.Key) bool {
	now := time.Now()
	if app.vim.Mode() != vim.ModeTerminal {
		app.vim.SetMode(vim.ModeTerminal)
		app.vim.SetContext(vim.CtxPTY)
	}
	if key == ui.KeyEscape && mods == 0 {
		act, ok := app.vim.Dispatch(now, "<Esc>")
		if ok && act == vim.ActionPTYLeave {
			app.cancelPTYEscapeTimer()
			return true
		}
		if ok && app.vim.PendingSeq() != "" {
			app.schedulePTYEscapePassthrough()
			return true
		}
	}
	if mods&ui.Ctrl != 0 {
		if keyName := uiKeyName(key); keyName != "" {
			chord := vim.NormalizeKeyWithCtrl(keyName, mods&ui.Shift != 0, true, mods&ui.Alt != 0, false)
			act, ok := app.vim.Dispatch(now, chord)
			if ok && (act == vim.ActionPTYLeave || app.vim.PendingSeq() != "") {
				app.cancelPTYEscapeTimer()
				return true
			}
		}
	}
	return false
}

// spawnPTY connects to the active live daemon PTY via pool.OpenPTY + terminalPTYConn
// when available, falling back cleanly to a local shell only when pool == nil or offline.
func (app *App) spawnPTY() {
	if app.term != nil {
		app.termHandle.Focus()
		return
	}
	hostID := app.activeHostID()
	if app.pool != nil && app.hasLivePoolHost(hostID) {
		th := app.activeThread()
		params := protocol.PTYOpenParams{Cols: 80, Rows: 24}
		if th != nil {
			params.ProjectID = th.ProjectID
			params.WorktreeID = th.WorktreeID
		}
		ctx, cancel := context.WithTimeout(app.bgCtx, 5*time.Second)
		ptyConn, err := app.pool.OpenPTY(ctx, hostID, params)
		cancel()
		if err != nil {
			app.termErr = err.Error()
			return
		}
		adapter := &terminalPTYConn{PTYConn: ptyConn}
		t, err := terminal.New(terminal.Options{
			Conn:          adapter,
			NoExitMessage: false,
			OnKey:         app.terminalOnKeyHook,
		})
		if err != nil {
			_ = ptyConn.Close()
			app.termErr = err.Error()
			return
		}
		app.remotePTY = ptyConn
		app.term = t
		app.termErr = ""
		app.termHandle.Focus()
		return
	}
	app.spawnLocalPTY()
}

func (app *App) spawnLocalPTY() {
	if app.term != nil {
		app.termHandle.Focus()
		return
	}
	t, err := terminal.New(terminal.Options{
		NoExitMessage: false,
		OnKey:         app.terminalOnKeyHook,
	})
	if err != nil {
		app.termErr = err.Error()
		return
	}
	app.term = t
	app.termErr = ""
	app.termHandle.Focus()
}

func (app *App) resolveApproval(decision protocol.ApprovalDecision) {
	if app.isActiveHostSyncing() {
		app.showToastError(app.msgs().TooltipSyncingBlocked())
		return
	}
	if app.approvalInFlight {
		return
	}
	th := app.activeThread()
	if th == nil || th.PendingApproval == nil {
		return
	}
	req := *th.PendingApproval
	if app.pool != nil {
		if !app.hasLivePoolHost(th.HostID) {
			app.showToastError(app.msgs().RemoteHostDisconnectedErr())
			return
		}
		hostID := app.resolvePoolHostID(th.HostID)
		app.approvalInFlight = true
		app.bgWG.Add(1)
		go func() {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 5*time.Second)
			defer cancel()
			err := app.pool.RespondApproval(ctx, hostID, protocol.RespondApprovalParams{
				ApprovalID: req.ApprovalID,
				SessionID:  req.SessionID,
				Decision:   decision,
			})
			app.poolMu.Lock()
			app.pendingApprovalDone = true
			app.poolMu.Unlock()
			if err != nil {
				app.enqueueActionError(err)
			}
			app.poolDirty.Store(true)
			app.invalidateUI()
		}()
		return
	}
	cmd := req.Command
	th.PendingApproval = nil
	th.Status = protocol.SessionIdle
	app.nextMsgID++
	th.Messages = append(th.Messages, &timelineMessage{
		ID:      app.nextMsgID,
		Role:    protocol.RoleAssistant,
		Content: app.msgs().ApprovalResolvedMessage(string(decision), cmd),
		Done:    true,
	})
	app.rebuildFlatThreads()
	app.drainNextQueuedTurn(th)
}

func (app *App) applyLinearMerge() {
	if app.mergeInFlight {
		return
	}
	th := app.activeThread()
	if th == nil {
		return
	}
	m := app.msgs()
	msg := strings.TrimSpace(app.commitMsgDraft)
	if app.commitStrategy == "squash" {
		if msg == "" || strings.HasPrefix(strings.ToLower(msg), "merge branch") {
			return
		}
	} else if msg == "" {
		msg = fmt.Sprintf("rebase %s onto main", th.BranchName)
	}
	app.mergeConflict = nil
	app.mergeErrText = ""

	if app.pool != nil {
		if !app.hasLivePoolHost(th.HostID) {
			app.mergeErrText = m.RemoteHostDisconnectedErr()
			return
		}
		app.mergeInFlight = true
		app.runPoolMergeWorktree(th, app.commitStrategy, msg)
		return
	}

	app.nextMsgID++
	th.Messages = append(th.Messages, &timelineMessage{
		ID:      app.nextMsgID,
		Role:    protocol.RoleAssistant,
		Content: m.CommitAppliedMessage(app.commitStrategy, msg),
		Done:    true,
	})
	app.commitPopoverOpen = false
	app.returnToNormalFocus(vim.CtxChat)
}

func (app *App) askAgentToResolveConflict(mc *mergeConflictState) {
	if mc == nil {
		return
	}
	prompt := fmt.Sprintf("Resolve linear %s merge conflicts on branch `%s` in worktree. Conflicted files: %s",
		mc.Strategy, mc.Branch, strings.Join(mc.ConflictedFiles, ", "))
	app.mergeConflict = nil
	app.mergeErrText = ""
	app.commitPopoverOpen = false
	app.submitPromptText(prompt)
	app.returnToNormalFocus(vim.CtxChat)
}

func (app *App) retryOptimisticMessage(clientMsgID string) {
	if app.pool == nil || strings.TrimSpace(clientMsgID) == "" {
		return
	}
	app.bgWG.Add(1)
	go func() {
		defer app.bgWG.Done()
		ctx, cancel := context.WithTimeout(app.bgCtx, 8*time.Second)
		defer cancel()
		if err := app.pool.RetryOptimistic(ctx, clientMsgID); err != nil {
			app.enqueueActionError(err)
		}
		app.poolDirty.Store(true)
		app.invalidateUI()
	}()
}

func (app *App) cycleSessionModel(th *threadItem) {
	if th == nil || !th.Capabilities.SupportsModelSwitch {
		return
	}
	if app.pool != nil && !app.hasLivePoolHost(th.HostID) {
		app.showToastError(app.msgs().RemoteHostDisconnectedErr())
		return
	}
	candidates := []string{"gpt-5", "claude-sonnet-4", "codex-mini"}
	if hs, ok := app.activeHostState(); ok {
		for _, hi := range hs.Harnesses {
			if hi.Kind == th.Harness && len(hi.Models) > 0 {
				candidates = candidates[:0]
				for _, mod := range hi.Models {
					candidates = append(candidates, mod.ID)
				}
				break
			}
		}
	}
	next := candidates[0]
	for i, c := range candidates {
		if c == th.ModelLabel {
			next = candidates[(i+1)%len(candidates)]
			break
		}
	}
	if app.pool != nil {
		hostID := app.resolvePoolHostID(th.HostID)
		sessID := th.ID
		app.bgWG.Add(1)
		go func() {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 5*time.Second)
			defer cancel()
			if err := app.pool.SetSessionModel(ctx, hostID, sessID, next); err != nil {
				app.enqueueActionError(err)
			}
			app.poolDirty.Store(true)
			app.invalidateUI()
		}()
		return
	}
	th.ModelLabel = next
}

func (app *App) forkActiveThread() {
	th := app.activeThread()
	if th == nil || !th.Capabilities.CanFork {
		return
	}
	if app.pool != nil {
		if !app.hasLivePoolHost(th.HostID) {
			app.showToastError(app.msgs().RemoteHostDisconnectedErr())
			return
		}
		hostID := app.resolvePoolHostID(th.HostID)
		sessID := th.ID
		wtID := th.WorktreeID
		title := th.Title + " (fork)"
		app.bgWG.Add(1)
		go func() {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 6*time.Second)
			defer cancel()
			forked, err := app.pool.ForkSession(ctx, hostID, sessID, title, wtID)
			if err != nil {
				app.enqueueActionError(err)
			} else if forked.ID != "" {
				app.poolMu.Lock()
				app.pendingActiveThreadID = forked.ID
				app.poolMu.Unlock()
			}
			app.poolDirty.Store(true)
			app.invalidateUI()
		}()
		return
	}
	var srcCtx *protocol.SessionSourceContext
	if th.SourceContext != nil {
		cp := *th.SourceContext
		srcCtx = &cp
	} else {
		srcCtx = &protocol.SessionSourceContext{
			WorktreePath: th.WorktreePath,
			Branch:       th.SourceBranch(),
		}
	}
	app.nextMsgID++
	forked := &threadItem{
		ID:            fmt.Sprintf("sess-fork-%d", app.nextMsgID),
		ProjectID:     th.ProjectID,
		ProjectName:   th.ProjectName,
		HostID:        th.HostID,
		HostCapsule:   th.HostCapsule,
		WorktreeID:    th.WorktreeID,
		WorktreeName:  th.WorktreeName,
		WorktreePath:  th.WorktreePath,
		BranchName:    th.SourceBranch(),
		Title:         th.Title + " (fork)",
		Age:           "now",
		Harness:       th.Harness,
		ModelLabel:    th.ModelLabel,
		AccessMode:    th.AccessMode,
		Status:        protocol.SessionIdle,
		Capabilities:  th.Capabilities,
		SourceContext: srcCtx,
		Messages:      append([]*timelineMessage(nil), th.Messages...),
	}
	for _, pg := range app.projects {
		if pg.ID == th.ProjectID {
			pg.Threads = append([]*threadItem{forked}, pg.Threads...)
			break
		}
	}
	app.activeThreadID = forked.ID
	app.rebuildFlatThreads()
}

func (app *App) cancelActiveTurn(th *threadItem) {
	if th == nil || !th.Capabilities.SupportsCancel {
		return
	}
	if app.pool != nil {
		if !app.hasLivePoolHost(th.HostID) {
			app.showToastError(app.msgs().RemoteHostDisconnectedErr())
			return
		}
		hostID := app.resolvePoolHostID(th.HostID)
		sessID := th.ID
		app.bgWG.Add(1)
		go func() {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 5*time.Second)
			defer cancel()
			if err := app.pool.CancelTurn(ctx, hostID, sessID, ""); err != nil {
				app.enqueueActionError(err)
			}
			app.poolDirty.Store(true)
			app.invalidateUI()
		}()
		return
	}
	if len(th.Messages) > 0 {
		th.Messages[len(th.Messages)-1].Done = true
	}
	th.Status = protocol.SessionIdle
}

func (app *App) createNewThread(projIdx int) {
	if len(app.projects) == 0 {
		return
	}
	projIdx = max(0, min(projIdx, len(app.projects)-1))
	pg := app.projects[projIdx]

	if app.pool != nil {
		if !app.hasLivePoolHost(pg.HostID) {
			app.showToastError(app.msgs().RemoteHostDisconnectedErr())
			return
		}
		hostID := app.resolvePoolHostID(pg.HostID)
		projID := pg.ID
		title := app.msgs().SidebarNewThread()
		app.bgWG.Add(1)
		go func() {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 6*time.Second)
			defer cancel()
			created, err := app.pool.CreateSession(ctx, hostID, protocol.CreateSessionParams{
				ProjectID:  projID,
				Title:      title,
				Harness:    protocol.HarnessCodex,
				AccessMode: protocol.AccessAsk,
			})
			if err != nil {
				app.enqueueActionError(err)
			} else if created.ID != "" {
				app.poolMu.Lock()
				app.pendingActiveThreadID = created.ID
				app.poolMu.Unlock()
			}
			app.poolDirty.Store(true)
			app.invalidateUI()
		}()
		return
	}

	branch := pg.DefaultBranch
	if strings.TrimSpace(branch) == "" {
		branch = "main"
	}
	app.nextMsgID++
	nt := &threadItem{
		ID:           fmt.Sprintf("sess-new-%d", app.nextMsgID),
		ProjectID:    pg.ID,
		ProjectName:  pg.Name,
		HostID:       pg.HostID,
		HostCapsule:  pg.HostCapsule,
		WorktreeName: branch,
		WorktreePath: pg.RootPath,
		BranchName:   branch,
		SourceContext: &protocol.SessionSourceContext{
			RepoRoot:     pg.RootPath,
			WorktreePath: pg.RootPath,
			Branch:       branch,
		},
		Title:        app.msgs().SidebarNewThread(),
		Age:          "now",
		Harness:      protocol.HarnessCodex,
		ModelLabel:   "codex app-server",
		AccessMode:   protocol.AccessAsk,
		Status:       protocol.SessionIdle,
		Capabilities: protocol.Capabilities{
			CanSteer:            true,
			CanFork:             true,
			CanResume:           true,
			SupportsThinking:    true,
			SupportsApprovals:   true,
			SupportsModelSwitch: true,
			SupportsCancel:      true,
		},
	}
	pg.Threads = append([]*threadItem{nt}, pg.Threads...)
	app.rebuildFlatThreads()
	for _, t := range app.flatThreads {
		if t.ID == nt.ID {
			app.selectActiveThread(t)
			break
		}
	}
}

func (app *App) submitPrompt() {
	th := app.activeThread()
	if app.isActiveHostSyncing() {
		app.showToastError(app.msgs().TooltipSyncingBlocked())
		return
	}
	if app.isSteerBlocked(th) {
		app.showToastError(app.msgs().TooltipUnsupportedSteer())
		return
	}
	text := strings.TrimSpace(app.composerDraft)
	if text == "" {
		return
	}
	app.composerDraft = ""
	app.submitPromptText(text)
}

func (app *App) steerPrompt() {
	app.submitPrompt()
}

func (app *App) queuePrompt() {
	if app.isActiveHostSyncing() {
		app.showToastError(app.msgs().TooltipSyncingBlocked())
		return
	}
	text := strings.TrimSpace(app.composerDraft)
	if text == "" {
		return
	}
	app.composerDraft = ""
	app.queuePromptText(text)
}

func (app *App) queuePromptText(text string) {
	text = strings.TrimSpace(text)
	th := app.activeThread()
	if text == "" || th == nil {
		return
	}
	if app.isActiveHostSyncing() {
		app.showToastError(app.msgs().TooltipSyncingBlocked())
		return
	}
	if app.pool != nil {
		if !app.hasLivePoolHost(th.HostID) {
			app.showToastError(app.msgs().RemoteHostDisconnectedErr())
			return
		}
		hostID := app.resolvePoolHostID(th.HostID)
		sessID := th.ID
		app.bgWG.Add(1)
		go func() {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 8*time.Second)
			defer cancel()
			if _, err := app.pool.QueueTurn(ctx, hostID, protocol.QueueTurnParams{
				SessionID: sessID,
				Prompt:    text,
			}); err != nil {
				app.enqueueActionError(err)
			}
			app.poolDirty.Store(true)
			app.invalidateUI()
		}()
		return
	}
	app.nextQueueSeq++
	th.QueuedTurns = append(th.QueuedTurns, client.QueuedTurn{
		QueueID:   fmt.Sprintf("q-%d", app.nextQueueSeq),
		SessionID: th.ID,
		Prompt:    text,
		CreatedAt: time.Now().UTC(),
	})
}

func (app *App) promoteQueuedTurn(queueID string) {
	th := app.activeThread()
	if th == nil || strings.TrimSpace(queueID) == "" {
		return
	}
	if app.isActiveHostSyncing() {
		app.showToastError(app.msgs().TooltipSyncingBlocked())
		return
	}
	if app.isSteerBlocked(th) {
		app.showToastError(app.msgs().TooltipUnsupportedSteer())
		return
	}
	var found *client.QueuedTurn
	idx := -1
	for i := range th.QueuedTurns {
		if th.QueuedTurns[i].QueueID == queueID {
			cp := th.QueuedTurns[i]
			found = &cp
			idx = i
			break
		}
	}
	if found == nil {
		return
	}
	if app.pool != nil {
		if !app.hasLivePoolHost(th.HostID) {
			app.showToastError(app.msgs().RemoteHostDisconnectedErr())
			return
		}
		hostID := app.resolvePoolHostID(th.HostID)
		sessID := th.ID
		prompt := found.Prompt
		isSteer := app.isThreadRunning(th) && th.Capabilities.CanSteer
		app.bgWG.Add(1)
		go func() {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 8*time.Second)
			defer cancel()
			if err := app.pool.DequeueTurn(ctx, hostID, sessID, queueID); err != nil {
				app.enqueueActionError(err)
				app.poolDirty.Store(true)
				app.invalidateUI()
				return
			}
			var err error
			if isSteer {
				_, err = app.pool.SteerTurn(ctx, hostID, protocol.SteerTurnParams{
					SessionID:   sessID,
					Instruction: prompt,
				}, "")
			} else {
				_, err = app.pool.StartTurn(ctx, hostID, protocol.StartTurnParams{
					SessionID: sessID,
					Prompt:    prompt,
				}, "")
			}
			if err != nil {
				app.enqueueActionError(err)
			}
			app.poolDirty.Store(true)
			app.invalidateUI()
		}()
		return
	}
	th.QueuedTurns = append(th.QueuedTurns[:idx], th.QueuedTurns[idx+1:]...)
	app.submitPromptText(found.Prompt)
}

func (app *App) removeQueuedTurn(queueID string) {
	th := app.activeThread()
	if th == nil || strings.TrimSpace(queueID) == "" {
		return
	}
	if app.pool != nil {
		if !app.hasLivePoolHost(th.HostID) {
			app.showToastError(app.msgs().RemoteHostDisconnectedErr())
			return
		}
		hostID := app.resolvePoolHostID(th.HostID)
		sessID := th.ID
		app.bgWG.Add(1)
		go func() {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 6*time.Second)
			defer cancel()
			if err := app.pool.DequeueTurn(ctx, hostID, sessID, queueID); err != nil {
				app.enqueueActionError(err)
			}
			app.poolDirty.Store(true)
			app.invalidateUI()
		}()
		return
	}
	for i := range th.QueuedTurns {
		if th.QueuedTurns[i].QueueID == queueID {
			th.QueuedTurns = append(th.QueuedTurns[:i], th.QueuedTurns[i+1:]...)
			break
		}
	}
}

func (app *App) drainNextQueuedTurn(th *threadItem) {
	if app.pool != nil || th == nil || len(th.QueuedTurns) == 0 {
		return
	}
	if app.isThreadRunning(th) || th.PendingApproval != nil {
		return
	}
	next := th.QueuedTurns[0]
	th.QueuedTurns = th.QueuedTurns[1:]
	app.submitPromptText(next.Prompt)
}

func (app *App) submitPromptText(text string) {
	text = strings.TrimSpace(text)
	th := app.activeThread()
	if text == "" || th == nil {
		return
	}
	if app.isActiveHostSyncing() {
		app.showToastError(app.msgs().TooltipSyncingBlocked())
		return
	}
	if app.isSteerBlocked(th) {
		app.showToastError(app.msgs().TooltipUnsupportedSteer())
		return
	}
	if app.pool != nil {
		app.runPoolSubmitPrompt(th, text)
		return
	}

	steered := app.isThreadRunning(th) && th.Capabilities.CanSteer
	app.nextMsgID++
	th.Messages = append(th.Messages, &timelineMessage{
		ID:      app.nextMsgID,
		Role:    protocol.RoleUser,
		Content: text,
		Steered: steered,
		Done:    true,
	})

	app.nextMsgID++
	reply := &timelineMessage{
		ID:         app.nextMsgID,
		Role:       protocol.RoleAssistant,
		ThoughtSec: "0.4",
	}
	th.Messages = append(th.Messages, reply)
	src := cannedStreamReplies[app.streamCounter%len(cannedStreamReplies)]
	app.streamCounter++

	if app.headless || app.win == nil {
		reply.Content = src
		reply.Done = true
		app.sound.Play(SoundCueDone)
		app.drainNextQueuedTurn(th)
		return
	}

	th.Status = protocol.SessionRunning
	go func() {
		for i := 0; i < len(src); {
			step := min(len(src)-i, 6)
			for step < len(src)-i && src[i+step]&0xC0 == 0x80 {
				step++
			}
			i += step
			partial := src[:i]
			time.Sleep(12 * time.Millisecond)
			stopped := false
			app.win.Update(func() {
				if reply.Done {
					stopped = true
					return
				}
				reply.Content = partial
			})
			if stopped {
				return
			}
		}
		app.win.Update(func() {
			reply.Done = true
			th.Status = protocol.SessionIdle
			app.sound.Play(SoundCueDone)
			app.drainNextQueuedTurn(th)
		})
	}()
}

// View builds a frame of the T3 Code desktop shell.
func (app *App) View(c *ui.Context) {
	if frameNow := c.Now(); !frameNow.IsZero() {
		app.lastFrameNow = frameNow
	}
	app.drainPendingAsyncState()
	app.syncPendingRemoteAsyncResults()
	app.applyPendingPoolMergeResult()
	app.syncFromPoolIfNeeded()

	spec := app.currentTheme()
	c.SetTheme(spec.UI)
	winW, _ := c.Size()

	rootBg := spec.UI.Background
	if app.insetCards && !app.settingsOpen {
		rootBg = spec.Tokens.InsetFrameBg
	}

	// Root modal surface: receives NORMAL-mode keys with TextCaret + InputMethod(false)
	// so the OS disables CJK IME composition while delivering single-letter modal keys.
	root := ui.Column(c.Key("skein-root")).
		Fill().
		Focusable().
		TabStop(false).
		AutoFocus().
		Bind(&app.modalRootHandle).
		TextCaret(ui.Rect{X: 0, Y: 0, W: 1, H: 16}).
		InputMethod(app.vim.InputMethodEnabled()).
		Background(rootBg)

	root.HandleInput(func(ev ui.InputEvent) bool {
		return app.handleRootModalInput(app.clockNow(), ev)
	})

	// App-wide Cmd/Ctrl shortcuts routed strictly through ActionRegistry.
	app.bindWindowShortcuts(c)

	strictModal := app.isStrictModalOpen()

	root.Children(func() {
		ui.Column(c.Key("skein-shell-background")).
			Fill().
			IgnoreInput(strictModal).
			AccessHidden(strictModal).
			Children(func() {
				shellBox := ui.Box(c).Grow(1).FillWidth()
				if app.insetCards && !app.settingsOpen {
					shellBox.Padding(EvenInset(Space1)).Background(spec.Tokens.InsetFrameBg)
				}
				shellBox.Children(func() {
					if app.settingsOpen {
						app.renderSettingsShell(c, spec)
					} else if app.sidebarOpen {
						preSidebar := app.effectiveSidebarWidth(winW)
						effSidebar := preSidebar
						app.sidebarWidth = effSidebar
						ui.Split(c, &effSidebar, func() {
							pane := ui.Box(c).Fill()
							if app.insetCards {
								pane.Padding(0, SpaceHair, 0, 0)
							}
							pane.Children(func() {
								app.renderSidebar(c, spec)
							})
						}, func() {
							pane := ui.Box(c).Fill()
							if app.insetCards {
								pane.Padding(0, 0, 0, SpaceHair)
							}
							pane.Children(func() {
								app.renderWorkspaceArea(c, spec)
							})
						}).SplitReset(248).SplitLimits(ui.SplitLimits{
							FirstMin:  200,
							FirstMax:  380,
							SecondMin: 420,
						}).Fill()
						if effSidebar != preSidebar {
							app.preferredSidebarWidth = clampFloat32(effSidebar, 200, 380)
						}
						app.sidebarWidth = effSidebar
					} else {
						app.renderWorkspaceArea(c, spec)
					}
				})
				app.renderStatusBar(c, spec)
			})
	})

	app.renderWhichKeyOverlay(c, spec)
	app.renderFlashStatusOverlay(c, spec)
	app.renderCommandBar(c, spec)
	app.renderPickerModal(c, spec)
	app.renderRemoteHostsModal(c, spec)
	app.renderOpenProjectModal(c, spec)
	app.renderHandoffModal(c, spec)
	app.renderActionToast(c, spec)
	app.renderSecurityBlockingModal(c, spec)
}

func (app *App) renderWorkspaceArea(c *ui.Context, spec ThemeSpec) {
	centerActive := app.vim.Mode() == vim.ModeNormal && (app.vim.Context() == vim.CtxChat || app.vim.Context() == vim.CtxTimeline)
	centerBorderCol := spec.Tokens.HairlineBorder
	if centerActive {
		centerBorderCol = spec.Tokens.ActiveBorder
	}

	wrapCenterCard := func(body func()) {
		col := ui.Column(c.Key("workspace-center-card")).Fill()
		if app.insetCards {
			col.Background(spec.UI.Background).
				Radius(RadiusCard).
				Clip().
				Border(BorderEmphasisWidth(spec.Dark, centerActive), centerBorderCol)
		}
		col.Children(body)
	}

	if len(app.projects) == 0 || app.isBootConnecting() {
		wrapCenterCard(func() {
			app.renderChatHeader(c, spec)
			app.renderDiagnosticBanner(c, spec)
			ui.Box(c).Grow(1).FillWidth().Children(func() {
				app.renderZeroProjectEmptyState(c, spec)
			})
		})
		return
	}

	winW, _ := c.Size()
	firstMin, secondMin, secondMax, preRight := app.effectiveRightPanelLayout(winW)
	effRight := preRight
	app.rightPanelWidth = effRight

	renderCenterContent := func() {
		wrapCenterCard(func() {
			app.renderTabline(c, spec)
			app.renderChatHeader(c, spec)
			app.renderDiagnosticBanner(c, spec)
			ui.Box(c).Grow(1).FillWidth().Children(func() {
				app.renderCenterColumn(c, spec)
			})
		})
	}

	if app.rightPanelOpen {
		ui.Split(c, &effRight, func() {
			pane := ui.Box(c).Fill()
			if app.insetCards {
				pane.Padding(0, SpaceHair, 0, 0)
			}
			pane.Children(renderCenterContent)
		}, func() {
			pane := ui.Box(c).Fill()
			if app.insetCards {
				pane.Padding(0, 0, 0, SpaceHair)
			}
			pane.Children(func() {
				app.renderRightPanel(c, spec)
			})
		}).SplitSecond().SplitReset(440).SplitLimits(ui.SplitLimits{
			FirstMin:  firstMin,
			SecondMin: secondMin,
			SecondMax: secondMax,
		}).Fill()
		if effRight != preRight {
			app.preferredRightPanelWidth = clampFloat32(effRight, 300, 680)
		}
		app.rightPanelWidth = effRight
		return
	}
	renderCenterContent()
}

func (app *App) renderCenterColumn(c *ui.Context, spec ThemeSpec) {
	if app.terminalOpen {
		ui.SplitVertical(c, &app.terminalHeight, func() {
			app.renderChatPane(c, spec)
		}, func() {
			app.renderTerminalDrawer(c, spec)
		}).SplitSecond().SplitReset(210).SplitLimits(ui.SplitLimits{
			FirstMin:  220,
			SecondMin: 120,
			SecondMax: 440,
		}).Fill()
		return
	}
	app.renderChatPane(c, spec)
}

func (app *App) bindWindowShortcuts(c *ui.Context) {
	if app.isStrictModalOpen() || app.pickerOpen || app.remoteModalOpen {
		return
	}
	type shortcutSpec struct {
		key   ui.Key
		chord vim.KeyChord
	}
	specs := []shortcutSpec{
		{key: ui.KeyComma, chord: "<Cmd-,>"},
		{key: ui.KeyO, chord: "<Cmd-o>"},
	}
	if !app.settingsOpen {
		specs = append(specs,
			shortcutSpec{key: ui.KeyB, chord: "<Cmd-b>"},
			shortcutSpec{key: ui.KeyJ, chord: "<Cmd-j>"},
			shortcutSpec{key: ui.KeyBackslash, chord: "<Cmd-\\>"},
			shortcutSpec{key: ui.KeyT, chord: "<Cmd-t>"},
			shortcutSpec{key: ui.KeyL, chord: "<Cmd-l>"},
			shortcutSpec{key: ui.KeyM, chord: "<Cmd-m>"},
			shortcutSpec{key: ui.KeyN, chord: "<Cmd-n>"},
			shortcutSpec{key: ui.KeyP, chord: "<Cmd-p>"},
		)
	}
	for _, s := range specs {
		s := s
		if app.vim.HasActiveBinding(s.chord) {
			c.OnWindowShortcut(ui.Cmd, s.key, func() {
				_, _ = app.vim.Dispatch(app.clockNow(), s.chord)
			})
		}
	}
}

func (app *App) handleRootModalInput(now time.Time, ev ui.InputEvent) bool {
	if now.IsZero() {
		now = app.clockNow()
	}

	// P1-5 Hard Security Gate: Security Blocking Modal cannot be bypassed with <Esc>.
	if app.securityAlert != nil {
		if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape {
			return true
		}
		return false
	}

	// Strict Open Project Modal gate: only <Esc> dismisses; all other modal keys are swallowed.
	if app.projectModalOpen {
		if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape && ev.Mods == 0 {
			if !app.openProjInFlight && !app.browseDirInFlight {
				app.closeOpenProjectModal(true)
			}
			return true
		}
		if ev.Kind == ui.InputKeyDown || ev.Kind == ui.InputText {
			return true
		}
		return false
	}

	// Strict Goal-Directed Handoff Modal gate: only <Esc> dismisses; all other modal keys are swallowed.
	if app.handoffModalOpen {
		if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape && ev.Mods == 0 {
			if !app.handoffInFlight {
				app.closeHandoffModal()
			}
			return true
		}
		if ev.Kind == ui.InputKeyDown || ev.Kind == ui.InputText {
			return true
		}
		return false
	}

	// In-place Settings gate: <Esc> exits back to workspace.
	if app.settingsOpen && !app.commandOpen && !app.pickerOpen && !app.isFlashActive() {
		if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape && ev.Mods == 0 {
			app.closeSettings()
			return true
		}
		return false
	}

	// P1-1 Flash Jump Overlay input routing.
	if app.isFlashActive() {
		switch ev.Kind {
		case ui.InputKeyDown:
			switch ev.Key {
			case ui.KeyEscape:
				app.dropNextSpaceText = false
				_, active := app.vim.HandleFlashKey("<Esc>")
				app.flashActive = active
				if !active {
					app.returnToNormalFocus(vim.CtxChat)
				}
				return true
			case ui.KeyBackspace:
				app.dropNextSpaceText = false
				_, active := app.vim.HandleFlashKey("<Backspace>")
				app.flashActive = active
				return true
			case ui.KeySpace:
				if ev.Mods == 0 {
					app.dropNextSpaceText = true
					_, active := app.vim.HandleFlashKey("<Space>")
					app.flashActive = active
					return true
				}
			}
		case ui.InputText:
			if ev.Text == "" {
				return false
			}
			for i, r := range ev.Text {
				if i == 0 && r == ' ' && app.dropNextSpaceText {
					app.dropNextSpaceText = false
					continue
				}
				app.dropNextSpaceText = false
				var chord vim.KeyChord
				if r == ' ' {
					chord = "<Space>"
				} else {
					chord = vim.KeyChord(r)
				}
				_, active := app.vim.HandleFlashKey(chord)
				app.flashActive = active
				if !active {
					break
				}
			}
			return true
		}
		return false
	}

	if app.vim.Mode() == vim.ModeTerminal {
		if ev.Kind == ui.InputKeyDown {
			if ev.Key == ui.KeyEscape && ev.Mods == 0 {
				act, handled := app.vim.Dispatch(now, "<Esc>")
				if handled && act == vim.ActionPTYLeave {
					app.cancelPTYEscapeTimer()
					return true
				}
				if handled && app.vim.PendingSeq() != "" {
					app.schedulePTYEscapePassthrough()
					return true
				}
			}
			if ev.Mods&ui.Ctrl != 0 {
				if keyName := uiKeyName(ev.Key); keyName != "" {
					chord := vim.NormalizeKeyWithCtrl(keyName, ev.Mods&ui.Shift != 0, true, ev.Mods&ui.Alt != 0, false)
					act, handled := app.vim.Dispatch(now, chord)
					if handled && (act == vim.ActionPTYLeave || app.vim.PendingSeq() != "") {
						app.cancelPTYEscapeTimer()
						return true
					}
				}
			}
		}
		return false
	}

	if app.vim.Mode() == vim.ModePicker || app.vim.Mode() == vim.ModeDiffNote || app.vim.Mode() == vim.ModeCommand || app.vim.Mode() == vim.ModeOverlay {
		if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape && ev.Mods == 0 {
			app.dismissAllTransientOverlays(true)
			_, handled := app.vim.Dispatch(now, "<Esc>")
			return handled
		}
		return false
	}

	if app.vim.Mode() != vim.ModeNormal && app.vim.Mode() != vim.ModeVisual && app.vim.Mode() != vim.ModeOpPending {
		return false
	}

	var handled bool
	switch ev.Kind {
	case ui.InputText:
		if ev.Text == "" {
			return false
		}
		for i, r := range ev.Text {
			if i == 0 && r == ' ' && app.dropNextSpaceText {
				app.dropNextSpaceText = false
				continue
			}
			app.dropNextSpaceText = false
			logical := string(r)
			if r == ' ' {
				logical = "Space"
			}
			phys := uiCodeName(ev.Code)
			if phys == "" {
				phys = logical
			}
			var ok bool
			if app.vim.MatchMode() == vim.MatchPhysical && phys != "" {
				_, ok = app.vim.DispatchEvent(now, vim.KeyEvent{
					LogicalKey:  logical,
					PhysicalKey: phys,
					Shift:       ev.Mods&ui.Shift != 0,
				})
			} else {
				var chord vim.KeyChord
				if r == ' ' {
					chord = "<Space>"
				} else {
					chord = vim.KeyChord(r)
				}
				_, ok = app.vim.Dispatch(now, chord)
			}
			if ok {
				handled = true
			}
		}

	case ui.InputKeyDown:
		switch ev.Key {
		case ui.KeyEscape:
			app.dropNextSpaceText = false
			_, handled = app.vim.Dispatch(now, "<Esc>")
		case ui.KeySpace:
			if ev.Mods == 0 {
				_, handled = app.vim.Dispatch(now, "<Space>")
				if handled {
					app.dropNextSpaceText = true
				}
			}
		case ui.KeyEnter:
			app.dropNextSpaceText = false
			_, handled = app.vim.Dispatch(now, "<Enter>")
		default:
			app.dropNextSpaceText = false
			if ev.Mods&(ui.Cmd|ui.Ctrl|ui.Alt) != 0 {
				if keyName := uiKeyName(ev.Key); keyName != "" {
					phys := uiCodeName(ev.Code)
					if app.vim.MatchMode() == vim.MatchPhysical && phys != "" {
						_, handled = app.vim.DispatchEvent(now, vim.KeyEvent{
							LogicalKey:  keyName,
							PhysicalKey: phys,
							Shift:       ev.Mods&ui.Shift != 0,
							Ctrl:        ev.Mods&ui.Ctrl != 0 && ev.Mods&ui.Cmd == 0,
							Alt:         ev.Mods&ui.Alt != 0,
							Cmd:         ev.Mods&ui.Cmd != 0,
						})
					} else {
						chord := vim.NormalizeKeyWithCtrl(
							keyName,
							ev.Mods&ui.Shift != 0,
							ev.Mods&ui.Ctrl != 0 && ev.Mods&ui.Cmd == 0,
							ev.Mods&ui.Alt != 0,
							ev.Mods&ui.Cmd != 0,
						)
						_, handled = app.vim.Dispatch(now, chord)
					}
				}
			}
		}
	}

	if app.vim.PendingSeq() != "" {
		app.scheduleWhichKeyWakeup()
	} else {
		app.cancelWhichKeyTimer()
		app.forceWhichKey = false
	}
	return handled
}

func uiKeyName(k ui.Key) string {
	switch k {
	case ui.KeyBackslash:
		return "\\"
	case ui.KeyComma:
		return ","
	case ui.Key0:
		return "0"
	case ui.Key1:
		return "1"
	case ui.Key2:
		return "2"
	case ui.Key3:
		return "3"
	case ui.Key4:
		return "4"
	case ui.Key5:
		return "5"
	case ui.Key6:
		return "6"
	case ui.Key7:
		return "7"
	case ui.Key8:
		return "8"
	case ui.Key9:
		return "9"
	case ui.KeyA:
		return "a"
	case ui.KeyB:
		return "b"
	case ui.KeyC:
		return "c"
	case ui.KeyD:
		return "d"
	case ui.KeyE:
		return "e"
	case ui.KeyF:
		return "f"
	case ui.KeyG:
		return "g"
	case ui.KeyH:
		return "h"
	case ui.KeyI:
		return "i"
	case ui.KeyJ:
		return "j"
	case ui.KeyK:
		return "k"
	case ui.KeyL:
		return "l"
	case ui.KeyM:
		return "m"
	case ui.KeyN:
		return "n"
	case ui.KeyO:
		return "o"
	case ui.KeyP:
		return "p"
	case ui.KeyQ:
		return "q"
	case ui.KeyR:
		return "r"
	case ui.KeyS:
		return "s"
	case ui.KeyT:
		return "t"
	case ui.KeyU:
		return "u"
	case ui.KeyV:
		return "v"
	case ui.KeyW:
		return "w"
	case ui.KeyX:
		return "x"
	case ui.KeyY:
		return "y"
	case ui.KeyZ:
		return "z"
	case ui.KeySpace:
		return "Space"
	case ui.KeyEnter:
		return "Enter"
	case ui.KeyEscape:
		return "Esc"
	case ui.KeyBackspace:
		return "Backspace"
	default:
		return ""
	}
}

func uiCodeName(c ui.KeyCode) string {
	switch c {
	case ui.CodeKeyA:
		return "KeyA"
	case ui.CodeKeyB:
		return "KeyB"
	case ui.CodeKeyC:
		return "KeyC"
	case ui.CodeKeyD:
		return "KeyD"
	case ui.CodeKeyE:
		return "KeyE"
	case ui.CodeKeyF:
		return "KeyF"
	case ui.CodeKeyG:
		return "KeyG"
	case ui.CodeKeyH:
		return "KeyH"
	case ui.CodeKeyI:
		return "KeyI"
	case ui.CodeKeyJ:
		return "KeyJ"
	case ui.CodeKeyK:
		return "KeyK"
	case ui.CodeKeyL:
		return "KeyL"
	case ui.CodeKeyM:
		return "KeyM"
	case ui.CodeKeyN:
		return "KeyN"
	case ui.CodeKeyO:
		return "KeyO"
	case ui.CodeKeyP:
		return "KeyP"
	case ui.CodeKeyQ:
		return "KeyQ"
	case ui.CodeKeyR:
		return "KeyR"
	case ui.CodeKeyS:
		return "KeyS"
	case ui.CodeKeyT:
		return "KeyT"
	case ui.CodeKeyU:
		return "KeyU"
	case ui.CodeKeyV:
		return "KeyV"
	case ui.CodeKeyW:
		return "KeyW"
	case ui.CodeKeyX:
		return "KeyX"
	case ui.CodeKeyY:
		return "KeyY"
	case ui.CodeKeyZ:
		return "KeyZ"
	case ui.CodeDigit0:
		return "Digit0"
	case ui.CodeDigit1:
		return "Digit1"
	case ui.CodeDigit2:
		return "Digit2"
	case ui.CodeDigit3:
		return "Digit3"
	case ui.CodeDigit4:
		return "Digit4"
	case ui.CodeDigit5:
		return "Digit5"
	case ui.CodeDigit6:
		return "Digit6"
	case ui.CodeDigit7:
		return "Digit7"
	case ui.CodeDigit8:
		return "Digit8"
	case ui.CodeDigit9:
		return "Digit9"
	case ui.CodeComma:
		return "Comma"
	default:
		return ""
	}
}

func lastWordPrefix(s string) string {
	if s == "" {
		return ""
	}
	lastSpace := strings.LastIndexAny(s, " \t\r\n")
	if lastSpace == len(s)-1 {
		return ""
	}
	return s[lastSpace+1:]
}
