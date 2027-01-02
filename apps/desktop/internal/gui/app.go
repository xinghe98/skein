// Package gui implements the thin MyGo Native UI view layer for skein,
// providing the desktop workbench layout without embedding orchestration, storage,
// or hardcoded keybindings.
package gui

import (
	"context"
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/xinghe98/skein/apps/desktop/locales"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/config"
	"github.com/xinghe98/skein/internal/plugin"
	"github.com/xinghe98/skein/internal/transport/pairmodel"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
	"github.com/xinghe98/skein/plugins/flash"
	whichkey "github.com/xinghe98/skein/plugins/which-key"
)

const (
	rightTabDiff      = 0
	rightTabFiles     = 1
	rightTabPlan      = 2
	rightTabArtifacts = 3
	rightTabOutline   = 4

	actionRemoteHostsOpen  = "remote.hosts_open"
	actionOpenInEditor     = "editor.open"
	actionSwitchHarness    = "session.switch_harness"
	actionSelectModel      = "session.select_model"
	actionSelectAccess     = "session.select_access"
	actionSelectWorktree   = "session.select_worktree"
	actionToggleEnvMode    = "session.toggle_env_mode"
	actionRefreshModels    = "harness.refresh_models"
	actionProjectOpenModal       = "app.open_project"
	actionProjectMoveUp          = "project.move_up"
	actionProjectMoveDown        = "project.move_down"
	actionNewThreadProjectPicker = "thread.new_choose_project"
	actionSettingsOpen           = "app.settings_open"
	actionSettingsClose    = "app.settings_close"
	actionUsageOpen        = "app.usage_open"
	actionArchivedOpen     = "app.archived_open"
	actionPeerSetPolicy       = "peer.set_policy"
	actionPeerJumpToThread    = "peer.jump_to_thread"
	actionToggleDesktopNotify = "ui.toggle_desktop_notify"
	actionAppCheckUpdates     = "app.check_updates"
	actionHarnessesOpen       = "app.harnesses_open"
	actionHarnessCheckUpdates = "harness.check_updates"
	actionHarnessUpgradeAll   = "harness.upgrade_all"
)

// Options configures an App instance for either a real OS window or headless ui.Tester.
type Options struct {
	Window           *mygo.Window
	Headless         bool
	EnableMotion     bool
	InitialLocale    string
	Pool             *client.Pool
	ConfigMgr        *config.Manager
	HomeDir          string
	AutoConnectLocal bool
	EditorLauncher     func(bin string, args []string) error
	DirectoryPicker    DirectoryPickerFunc
	SystemOpenLauncher func(path string) error
	RevealLauncher     func(path string) error
	SaveCopyFunc             func(srcPath, defaultName string) (string, error)
	SaveBytesFunc            func(defaultName string, data []byte) (string, error)
	FilePickerFunc           func(ctx context.Context, opts mygo.OpenDialogOptions) ([]string, error)
	UsageAutoRefreshInterval time.Duration
}

type pendingPlanResult struct {
	sessionID string
	saved     bool
	errText   string
}

type pendingPinRevert struct {
	sessionID string
	expected  bool
	revertTo  bool
}

type pendingProjectReorderRevert struct {
	hostID     string
	seq        uint64
	prevOrders map[string]int
}

type pendingACFetchDone struct {
	key string
	ok  bool
}

type pendingAppUpdatesOutcome struct {
	seq        uint64
	action     string // "check" | "rescan"
	quiet      bool
	checkedAt  time.Time
	count      int
	statusText string
	errText    string
}

// App holds thin presentation state for the Skein desktop shell.
type App struct {
	win                   atomic.Pointer[mygo.Window]
	windowFocused         atomic.Bool
	headless              bool
	headlessWindowBlurred bool
	motionEnabled         bool
	autoUnreadThreads     map[string]bool

	// Config, home dir, and live client pool integration
	configMgr        *config.Manager
	homeDir          string
	pool             *client.Pool
	poolUnsub        func()
	autoConnectLocal bool

	bgCtx    context.Context
	bgCancel context.CancelFunc
	bgWG     sync.WaitGroup

	poolMu               sync.Mutex
	poolDirty            atomic.Bool
	uiSyncScheduled      atomic.Bool
	poolEverSynced       bool
	syncedSessionRevs    map[string]uint64
	hydratingThreads     map[string]bool
	hydrateRetryAfter    map[string]time.Time
	usingLivePool                  bool
	localConnectInFlight           bool
	localConnectErr                string
	lastSyncedBootConnecting       bool
	lastSyncedLocalConnectInFlight bool
	lastSyncedLocalConnectErr      string
	hosts                          []client.HostState
	hostMap              map[string]client.HostState
	lastSyncedPatch      string
	lastSyncedThreadID   string
	thoughtExpanded      map[string]bool
	toolsExpanded        map[string]bool
	activityItemExpanded map[string]bool
	peerCardExpanded     map[string]bool

	pendingMergeResult          *mergeActionOutcome
	pendingDiffParse            *pendingDiffParseOutcome
	mergeConflict               *mergeConflictState
	mergeErrText                string
	pendingPairedClients        []pairmodel.PairedClient
	hasPendingPairedClients     bool
	pendingPairBundle           *protocol.PairingBundle
	pendingPairBundleErr        string
	hasPendingPairBundle        bool
	pendingActiveThreadID       string
	pendingClearAllNotes        bool
	pendingRemovedNoteIDs       []int
	pendingSendingNotesDone     bool
	pendingApprovalDone         bool
	pendingOpenProjDone         bool
	pendingOpenProjSucceeded    bool
	pendingOpenProjClearDraft   bool
	pendingOpenProjID           string
	pendingOpenProjHostID       string
	pendingFocusProjectID       string
	pendingOpenProjErr          string
	pendingDraftSessionDone      bool
	pendingDraftCreatedSessionID string
	pendingDraftRestoreText      string
	pendingDraftRestoreFiles    []string
	pendingDraftRestoreWorktree bool
	pendingDraftRestoreProjID   string
	pendingDraftRestoreWTID     string
	pendingDraftRestoreWTBranch string
	pendingDraftRestoreCreateWT bool
	pendingBrowseDirDone            bool
	pendingBrowseDirPath            string
	pendingBrowseDirErr             error
	pendingRemoteBrowseDone         bool
	pendingRemoteBrowseReqID        uint64
	pendingRemoteBrowseHostID       string
	pendingRemoteBrowseRes          protocol.BrowseProjectDirsResult
	pendingRemoteBrowseErr          error
	pendingRemoteBrowseFallbackHome bool
	pendingRemoteBrowseQuery        string
	pendingHarnessDone          bool
	pendingHarnessSucceeded     bool
	pendingHarnessSessionID     string
	pendingHarnessErr           string
	lastHarnessSwitchedSessionID string
	pendingWorktreeDone         bool
	pendingWorktreeSucceeded    bool
	pendingWorktreeErr          string
	pendingRefreshModelsDone    bool
	pendingPeerPolicyResults    []pendingPeerPolicyResult
	pendingToasts               []pendingToastItem
	pendingActionErrs           []string
	pendingRemoteErr            string
	pendingPlanResults          []pendingPlanResult
	pendingPinReverts            []pendingPinRevert
	pendingProjectReorderReverts []pendingProjectReorderRevert
	pendingHookEvents           []pendingHookEvent
	pendingACFilesDone          []pendingACFetchDone
	pendingACCommandsDone       []pendingACFetchDone
	pendingUpdatesOutcome       *pendingAppUpdatesOutcome
	pendingDesktopUpdateEvents  []pendingDesktopUpdateEvent
	pendingRolesOutcome         *pendingRolesOutcome
	pendingHarnessesOutcomes    []pendingHarnessesOutcome
	desktopUpdate               desktopSelfUpdateState

	pairedClients    []pairmodel.PairedClient
	activePairBundle *protocol.PairingBundle
	activePairQR     *qrMatrix
	pairBundleErr    string
	previewPairSeq   int
	pairTickMu           sync.Mutex
	pairTickCancel       context.CancelFunc
	sidebarAgeTickMu     sync.Mutex
	sidebarAgeTickCancel context.CancelFunc
	nowFn                func() time.Time
	pairCopyTarget   string
	pairCopyUntil    time.Time
	pairCopyTimer    *time.Timer

	remoteModalOpen   *ui.Signal[bool]
	remoteModalErr    string
	bundleJSONDraft   *ui.Signal[string]
	bundleInputHandle ui.Element

	archivedModalOpen      *ui.Signal[bool]
	archivedQuery          *ui.Signal[string]
	archivedSearchHandle   ui.Element
	archivedFocusPending   bool
	archivedThreads         []*threadItem
	viewingArchivedThread   *threadItem
	activeSubagentsByParent map[string][]client.ActiveSubagentItem
	ephemeralThreads        map[string]*threadItem
	viewingEphemeralThread  *threadItem
	subagentTrayExpanded    bool
	archivedLoading        bool
	archivedRev            *ui.Signal[uint64]
	archivedFetchSeq       atomic.Uint64
	pendingArchivedDone    bool
	pendingArchivedSeq     uint64
	pendingArchivedThreads []*threadItem

	approvalInFlight           bool
	questionDrafts             map[string]*questionDraftState
	questionApprovalID         string
	questionStepIdx            int
	questionSelected           map[string]map[string]bool
	questionOtherSig           *ui.Signal[string]
	questionOtherMap           map[string]string
	questionInputFocus         bool
	turnMetricsExpanded        map[int]bool
	userAttachExpanded         map[int]bool
	mergeInFlight              bool
	sendingNotes               bool
	openProjDraft              *ui.Signal[string]
	openProjHandle             ui.Element
	openProjInFlight           bool
	openProjCloning            bool
	openProjCancel             context.CancelFunc
	openProjReqSeq             uint64
	openProjModalErr           string
	openProjTargetHostID       string
	openProjFocusPending       bool
	projectModalOpen           *ui.Signal[bool]
	projectModalDismissedEmpty bool
	deleteConfirmOpen          *ui.Signal[bool]
	deleteConfirmTargetID      string
	deleteConfirmTargetTitle   string
	browseDirInFlight          bool
	remoteBrowseOpen           bool
	remoteBrowseHostID         string
	remoteBrowsePath           string
	remoteBrowseParentPath     string
	remoteBrowseRoots          []protocol.ProjectBrowseRoot
	remoteBrowseEntries        []protocol.ProjectDirEntry
	remoteBrowseTruncated      bool
	remoteBrowseIncludeHidden  bool
	remoteBrowseFilter         *ui.Signal[string]
	remoteBrowseInFlight         bool
	remoteBrowseErr              string
	remoteBrowseUnsupported      bool
	remoteBrowseReqID            uint64
	remoteBrowseLastPath         string
	remoteBrowseLastFallbackHome bool
	remoteBrowseServerQuery      string
	bootConnecting             bool
	directoryPicker            DirectoryPickerFunc

	defaultHarness              string
	defaultModel                string
	defaultEffort               string
	starredModels               map[string]bool
	starredOrder                []string
	preferredHarness            protocol.HarnessKind
	draftAccessMode             protocol.AccessMode
	draftProjectMode               bool
	draftProjectExplicit           bool
	sessionCreateInFlight          bool
	sessionCreateUserNavigatedAway bool
	draftStartingHarness           protocol.HarnessKind
	draftStartingCreatingWorktree  bool
	draftStartingWorktreeBranch    string
	draftPendingPrompt          string
	draftPendingAttachments     []string
	draftPendingRawAttachments  []protocol.ContextAttachment
	draftPendingSessionID       string
	draftModel                  string
	draftEffort                 string
	draftWorktreeID             string
	draftWorktreeBranch         string
	draftCreateWorktree         bool
	defaultEnvMode              string
	envMode                     string
	baseAccessBySession         map[string]protocol.AccessMode
	defaultBaseAccess           protocol.AccessMode
	accessPopoverOpen           *ui.Signal[bool]
	wherePopoverOpen            *ui.Signal[bool]
	whereSubmenu                string
	whereCreateBranchDraft      *ui.Signal[string]
	whereCreateInputHandle      ui.Element
	whereCreateFocusPending     bool
	whereCreateWasFocused       bool
	whereBranchQuery            *ui.Signal[string]
	whereProjectQuery           string
	whereProjectQuerySig        *ui.Signal[string]
	whereBranchSearchHandle     ui.Element
	whereProjectSearchHandle    ui.Element
	whereSearchWasFocused       bool
	whereSearchFocusPending     bool
	whereArmedCreateKey         string                    // keyboard-armed "new worktree" row awaiting a second Enter
	whereHighlightKey           string                    // keyboard/pointer highlighted row in the Worktree popover
	whereArmedSig               *ui.Signal[string]        // reactive mirror of whereArmedCreateKey for in-place row styling
	whereHighlightSig           *ui.Signal[string]        // reactive mirror of whereHighlightKey for in-place row styling
	metaFade                    map[string]*metaFadeState // thread ID -> fading "· Thinking Xs ›" placeholder fragment
	worktreeMoveInFlight        bool
	worktreeMoveCreating        bool
	worktreeMoveTargetBranch    string
	worktreeMoveTargetRowKey    string
	worktreeSwitcherErr         string
	modelPickerOpen             *ui.Signal[bool]
	modelPickerTab              string
	modelPickerQuery            *ui.Signal[string]
	modelPickerSearchHandle     ui.Element
	modelPickerSearchWasFocused bool
	harnessSwitchInFlight       bool
	harnessSwitcherErr          string
	refreshModelsInFlight       bool
	autoRefreshCatalogKeys      map[string]bool

	settingsOpen          bool
	settingsPage          string
	settingsQuery         *ui.Signal[string]
	settingsSearchHandle  ui.Element
	prevCtxBeforeSettings vim.Context
	editorCmdDraft        *ui.Signal[string]
	configWriteMu         sync.Mutex
	configSaveNotice      string
	disabledPlugins       []string
	updatesBusy           bool
	updatesAction         string
	updatesStatusText     string
	updatesErrText        string
	updatesLastCheckedAt  time.Time
	updatesReqSeq         uint64

	// Model Roles settings page state
	rolesSelectedHostID     string
	rolesLoading            bool
	rolesSaving             bool
	rolesErr                string
	rolesReqSeq             uint64
	rolesEditorOpen         bool
	rolesEditorIsNew        bool
	rolesEditorName         string
	rolesEditorNameDraft    *ui.Signal[string]
	rolesEditorHarness      protocol.HarnessKind
	rolesEditorModel        string
	rolesEditorModelQuery   *ui.Signal[string]
	rolesEditorModelPicker  bool
	rolesEditorPickerTab    string
	rolesEditorEffort       string
	rolesEditorAccessMode   protocol.AccessMode
	rolesEditorWhenDraft    *ui.Signal[string]
	rolesEditorEphemeral    bool
	rolesEditorEphemeralSig *ui.Signal[bool]
	rolesEditorFallbacks    []protocol.ModelRoleTarget
	rolesEditorFallbackPick int
	rolesEditorErr          string
	offlineRoles            map[string][]protocol.ResolvedModelRole

	// Harnesses Management & Upgrade settings page state
	harnessesSelectedHostID string
	harnessesLoading        bool
	harnessesCheckingAll    bool
	harnessesErr            string
	harnessesReqSeq         uint64
	harnessesStatusSeq      uint64
	harnessesCheckAllSeq    uint64
	harnessesBusyConfirm    *harnessesBusyConfirmState
	harnessesLogExpanded    map[string]bool
	harnessesPendingOps     map[string]string

	// Local Usage Statistics & Subscription Quotas page state
	usageSummary               *protocol.UsageSummaryResult
	usageRange                 protocol.UsageRange
	usageHarnessFilter         protocol.HarnessKind
	usageHostFilter            string
	usageChartMetric           string // "tokens" | "cost"
	usageLoading               bool
	usageRefreshInFlight       bool
	usageErr                   string
	usageReqSeq                uint64
	usageMu                    sync.Mutex
	pendingUsage               *pendingUsageOutcome
	usageQuotas                *protocol.UsageQuotasResult
	usageQuotasLoading         bool
	usageQuotasRefreshInFlight bool
	usageQuotasErr             string
	usageQuotasReqSeq          uint64
	pendingUsageQuotas         *pendingUsageQuotasOutcome
	usageQuotasDrawerOpen      *ui.Signal[bool]
	usageTickMu                sync.Mutex
	usageTickCancel            context.CancelFunc
	usageRefreshInterval       time.Duration
	usageLastRefreshedAt       time.Time

	// Fine-grained retained-signals layers (Layer A splits + Layer C persistent drafts + Layer D domain revisions)
	sidebarWidthSig        *ui.Signal[float32]
	rightPanelWidthSig     *ui.Signal[float32]
	sidebarWorkingExpanded *ui.Signal[bool]
	sidebarSettledExpanded *ui.Signal[bool]
	titleEditDraft     *ui.Signal[string]
	diffNoteDrafts     map[int]*ui.Signal[string]
	planStepDrafts     map[int]*ui.Signal[string]
	shellRev           *ui.Signal[uint64]
	themeRev           *ui.Signal[uint64]
	vimRev             *ui.Signal[uint64]
	sidebarRev         *ui.Signal[uint64]
	timelineRev        *ui.Signal[uint64]
	timelineListRev    *ui.Signal[uint64]
	focusedMsgIdxSig   *ui.Signal[int]
	composerRev        *ui.Signal[uint64]
	diffRev            *ui.Signal[uint64]
	planRev            *ui.Signal[uint64]
	settingsRev        *ui.Signal[uint64]
	overlayRev         *ui.Signal[uint64]
	terminalRev        *ui.Signal[uint64]
	pairingTickRev     *ui.Signal[uint64]
	sidebarAgeTickRev  *ui.Signal[uint64]
	usageRev           *ui.Signal[uint64]
	officeRev          *ui.Signal[uint64]

	toasts       toastCenter
	toastText    string
	toastIsError bool

	hookInitialized      bool
	hookBaselinedHosts   map[string]bool
	hookPrevHostPhase    map[string]client.ConnectionPhase
	hydratingHostOps     map[string]int
	hookSeenSessions     map[string]bool
	hookSessionRunning   map[string]bool
	hookSessionError     map[string]bool
	hookHostDisconnected map[string]bool
	hostFailedToastShown map[string]bool
	hookSeenApprovals    map[string]string
	hookSeenApprovalIDs  map[string]bool
	hookDiffPatches      map[string]string
	hookSeenPeerMsgs     map[string]bool
	hookLastPeerMsgSeq   map[string]uint64
	hookSeenOverlaps     map[string]bool

	// Wave 2 Attention Triage, In-Place Peek, Quiet Window, Read Dwell & Escalation
	allPendingApprovals    []pendingApprovalItem
	sessionWaitingSince    map[string]time.Time
	sessionWorkingSince    map[string]time.Time
	peekOverlayOpen        *ui.Signal[bool]
	peekSelectedApprovalID string
	peekDetailsExpanded    map[string]bool
	peekDeferredIDs        map[string]bool
	peekPrevCtx            vim.Context
	peekPrevMode           vim.Mode
	autoSummonPeek         bool
	doneInSightQuiet       bool
	escalationEnabled      bool
	chattyMutePrompt       bool
	attentionMu            sync.Mutex
	lastUserTypingAt       time.Time
	autoSummonTimer        *time.Timer
	autoSummonGen          uint64
	autoSummonDeadline     time.Time
	autoSummonPending      bool
	autoSummonTargetID     string
	autoSummonSeenIDs      map[string]bool
	unreadDwellTimer       *time.Timer
	unreadDwellGen         uint64
	unreadDwellThreadID    string
	unreadDwellDeadline    time.Time
	unreadDwellOverride    time.Duration
	approvalEscalationTier map[string]client.EscalationTier
	approvalNudged         map[string]bool
	chattyPingHistory      map[string][]time.Time
	chattyOfferSentAt      map[string]time.Time

	peerPolicyMode      protocol.PeerPolicyMode
	peerAmbientMode     protocol.PeerAmbientMode
	peerSteerOnConflict bool
	peerPolicyInFlight  bool
	peerPolicySeq       uint64

	soundConfig                   SoundConfig
	sound                         *SoundPlayer
	desktopNotifyConfig           DesktopNotifyConfig
	desktopNotifier               *DesktopNotifier
	approvalMode                  string
	autoApproveWorkspaceWrites    bool
	autoApproveSafeOfficeCommands bool
	backupBeforeOfficeOverwrite   bool

	awaitingNewThreadID    string
	awaitingNewThreadUntil time.Time

	securityAlert          *securityAlertState
	dismissedSecSig        string
	dismissedSessionErrors map[string]string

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
	sidebarSort              string
	sidebarHostFilter        string
	sidebarHostPanelOpen     *ui.Signal[bool]
	sidebarGroupMenuOpen             *ui.Signal[bool]
	newThreadProjPickerOpen          *ui.Signal[bool]
	newThreadProjQuery               *ui.Signal[string]
	newThreadProjHighlightSig        *ui.Signal[string]
	newThreadProjHighlightKey        string
	newThreadProjFocusPending        bool
	newThreadProjClosingProgrammatic bool
	newThreadProjSearchHandle        ui.Element
	insetCards               bool
	wideReading              bool
	diffOrderMode            string
	rightPanelOpen           bool
	rightPanelWidth          float32
	preferredRightPanelWidth float32
	rightTab                 int
	terminalOpen             bool
	terminalHeight           *ui.Signal[float32]
	winChromeMu              sync.Mutex
	winChromeOff             []func()

	// Theme & i18n state
	themes             []ThemeSpec
	renderThemes       []ThemeSpec
	themeIdx           int
	localeOverride     string
	localePinnedByUser bool

	// Modal & ActionRegistry engine (zero UI dependency) + ported/Lua plugin host
	vim                    *vim.Engine
	vimEnabled             bool
	standardWorkspaceReady bool
	flashRuntime           *flash.Runtime
	whichKeyRuntime        *whichkey.Runtime
	pluginMgr              *plugin.Manager
	uiCtxMu                sync.Mutex
	uiCtx                  *ui.Context
	fallbackClipboard      string
	submitFocus            string
	prevPaneCtx            vim.Context
	prevCtxBeforeOvl       vim.Context
	timeoutMu              sync.Mutex
	timeoutTimer           *time.Timer
	lastKeyDownCode        ui.KeyCode
	lastKeyDownMods        ui.Modifiers
	lastKeyDownAt          time.Time
	dropNextAltText        bool

	// Focus handles
	modalRootHandle       ui.Element
	composerHandle        ui.Element
	composerPromptHistory client.PromptHistoryState
	recentSentPrompts     map[string][]string
	searchHandle          ui.Element
	termHandle            ui.Element
	titleWrapHandle       ui.Element
	commitInputHandle     ui.Element
	noteHandles           map[int]ui.Element
	noteWasFocused        map[int]bool
	pendingFocusNoteID    int
	searchWasFocused      bool
	commitInputWasFocused bool
	titleEditActive       bool
	titleEditOrig         string
	renameFocusPending    bool

	// Flash, which-key, Picker, Search & Command Bar overlays
	flashActive                bool
	forceWhichKey              bool
	whichKeyMu                 sync.Mutex
	whichKeyTimer              *time.Timer
	whichKeyCancel             func()
	lastFrameNow               time.Time
	hasRenderedFrame           bool
	pickerOpen                 *ui.Signal[bool]
	pickerExecuted             bool
	pickerList                 listHandle
	pickerCategory             string
	pickerQuery                *ui.Signal[string]
	pickerIdx                  int
	pickerFocusPending         bool
	pickerInputHandle          ui.Element
	commandOpen                bool
	commandWasFocused          bool
	commandDraft               *ui.Signal[string]
	commandErr                 string
	commandFocusPending        bool
	commandHandle              ui.Element
	commandHistory             []string
	commandHistIdx             int
	commandCompOrigin          string
	commandCompIdx             int
	timelineSearchOpen         bool
	timelineSearchBackward     bool
	timelineSearchQuery        *ui.Signal[string]
	timelineSearchConfirmed    string
	timelineSearchMatchIdx     int
	timelineSearchFocusPending bool
	timelineSearchWasFocused   bool
	timelineSearchHandle       ui.Element

	// Projected workspace/session view state
	sidebarQuery      *ui.Signal[string]
	collapsedProjects map[string]bool
	collapsedGroups   map[string]bool
	selectedProjIdx         int
	selectedProjectID       string
	projects                []*projectGroup
	projectReorderSeqByHost map[string]uint64
	draggingProjectID       string
	projectDropTargetID     string
	projectDropAfter        bool
	flatThreads       []*threadItem
	activeIdx         int
	activeThreadID    string
	activeThreadIDSig *ui.Signal[string]
	focusedMsgIdx     int
	focusedCodeMsgIdx int
	focusedCodeIdx    int
	commitPopoverOpen *ui.Signal[bool]
	commitStrategy    string
	commitMsgDraft    *ui.Signal[string]

	// Timeline & composer modal buffers
	timelineList               listHandle
	timelineScroll             *ui.ScrollState
	lastTimelineThreadID       string
	lastTimelineMsgCount       int
	lastTimelineLastMsgID      int
	lastTimelineScrollY        float32
	timelinePinToLatest        bool
	timelineProgrammaticScroll bool
	timelineScrollDetached     bool
	timelineResetPending       bool
	syncFocusToViewport        bool
	timelineVisualMsgIdx       int
	timelineVisualCtrl         *vimEditorController
	composerCtrl               *vimEditorController
	composerPendingEntry       string
	mdOpts                     markdown.Options
	mdPlainOpts                markdown.Options
	thoughtMdOpts              markdown.Options
	mdTableInnerOpts           markdown.Options
	mdPreviewOpts              markdown.Options
	mdImageCache               *markdownImageCache
	mdLinkIdx                  *markdownLinkIndex
	mdTableCache               *markdownTableBlockCache
	mdMetaCache                *markdownMetaCache
	activeMarkdownViews        map[int]*markdown.ViewElement
	activeMarkdownChunkViews   map[int]map[int]*markdown.ViewElement
	inlineImageStripExpanded   map[string]bool
	composerDraft                string
	sessionDrafts                map[string]composerDraftEntry
	projectNewDrafts             map[string]projectNewDraftEntry
	composerACKind               composerACKind
	composerACQuery            string
	composerACStartByte        int
	composerACEndByte          int
	composerACIdx              int
	composerACScrollNeeded     bool
	composerACDismissed        bool
	composerACLastText         string
	composerACLastCursor       int
	composerACItems              []composerACItem
	composerACHasSiblingSessions bool
	composerACHasRoles           bool
	composerACFilesInFlight      map[string]bool
	composerACFilesLoaded        map[string]bool
	composerACCommandsInFlight   map[string]bool
	composerACCommandsLoaded     map[string]bool
	composerACRolesAttempted     map[string]bool
	composerPickedFiles          map[string]bool
	composerPickedSessions       map[string]pickedSessionMention
	nextMsgID                  int
	nextQueueSeq               int
	streamCounter              int
	planTrayExpanded           bool
	planTrayShowAll            bool

	// Right panel Diff / Files / Plan & Settings scroll/inspector state
	diffFiles               []protocol.DiffFileStat
	diffFilesRev            uint64
	parsedPatches           []editor.FilePatch
	diffPatchParsed         bool
	diffParseSeq            atomic.Uint64
	activeFileIdx           int
	activeHunkIdx           int
	diffState               *editor.DiffState
	diffNotes               []diffNote
	nextNoteID              int
	planSteps               []protocol.PlanStep
	planEditMode            bool
	planDirty               bool
	planSavingInFlight      bool
	planSavingSessionID     string
	planEditBackup          []protocol.PlanStep
	planEditOrigDirty       bool
	planInputWasFocused     bool
	planNewStepDraft        *ui.Signal[string]
	planNewStepHandle       ui.Element
	planStepHandles         map[int]ui.Element
	filesListScroll         *ui.ScrollState
	planListScroll          *ui.ScrollState
	settingsScroll          *ui.ScrollState
	keymapRowsScroll        *ui.ScrollState
	keymapFilter            *ui.Signal[string]
	keymapFilterHandle      ui.Element
	keymapFilterMode        string
	keymapEditOpen          bool
	keymapEditActionID      string
	keymapEditIsAdd         bool
	keymapEditOrigSlot      *vim.BindingSlot
	keymapEditOrigIsDefault bool
	keymapEditModeChoice    string
	keymapEditContext       vim.Context
	keymapEditSeq           *ui.Signal[string]
	keymapEditRecording     bool
	keymapEditErr           string
	keymapEditSeqHandle     ui.Element

	// Bottom Ghostty PTY drawer state
	term                *terminal.Terminal
	remotePTY           *client.PTYConn
	ptyRawSink          func([]byte)
	termErr             string
	termFocusPending    bool
	ptyEscMu            sync.Mutex
	ptyEscTimer         *time.Timer
	ptyEscCancel        func()
	ptyEscDeadline      time.Time
	ptyEscExpected      string
	dropNextSpaceText   bool

	// Office / Document / Spreadsheet workspace state
	attachMenuOpen                *ui.Signal[bool]
	composerFileDragOver          *ui.Signal[bool]
	composerAttachments           []protocol.ContextAttachment
	composerAttachmentMeta        map[string]composerAttachmentInfo
	attachStagingCount            int
	clipboardPasteReader          func() clipboardPastePayload
	lastWorkspaceDefaultProjectID string

	artifactsQuery    *ui.Signal[string]
	artifactsCategory string
	artifactsList     []protocol.ArtifactInfo
	artifactsLoading  bool
	artifactsErr      string
	artifactsScopeKey string
	artifactsScroll   *ui.ScrollState

	previewOpen          bool
	previewPath          string
	previewName          string
	previewCategory      string
	previewLoading       bool
	previewErr           string
	previewTable         *protocol.WorkspaceTablePreview
	previewSheet         string
	previewOffsetRow     int
	previewImage         ui.ImageSource
	previewImageZoom     bool
	previewMarkdownTable *protocol.MarkdownTable
	previewScroll        *ui.ScrollState
	previewHScroll       *ui.ScrollState

	backupsTargetPath  string
	backupsList        []protocol.WorkspaceBackupEntry
	backupsLoading     bool
	backupsRestoringID string
	backupsErr         string

	outlineTargetMsgID int
	outlineScroll      *ui.ScrollState

	projectMemoriesExpanded map[string]bool
	projectMemories         map[string][]protocol.MemoryRecord
	projectMemoriesLoading  map[string]bool
	projectMemoriesErr      map[string]string
	memoryEditProjectID     string
	memoryScopeChoice       string
	memoryKeyDraft          *ui.Signal[string]
	memoryContentDraft      *ui.Signal[string]
	memorySaving            bool

	officeToolchain        *protocol.OfficeToolchainReport
	officeToolchainLoading bool
	officeToolchainErr     string
	officeToolchainHostID  string

	pushStatus        *protocol.PushStatusResult
	pushStatusLoading bool
	pushStatusErr     string
	pushStatusHostID  string

	officeMu      sync.Mutex
	pendingOffice pendingOfficeBatch

	systemOpenLauncher func(path string) error
	revealLauncher     func(path string) error
	saveCopyFunc       func(srcPath, defaultName string) (string, error)
	saveBytesFunc      func(defaultName string, data []byte) (string, error)
	filePickerFunc     func(ctx context.Context, opts mygo.OpenDialogOptions) ([]string, error)
}

// New constructs a new App and wires all interactive capabilities into ActionRegistry.
func New(opts Options) *App {
	_ = EnsureBuiltinFontsRegistered()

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
	eng.SetContext(vim.CtxTimeline)
	eng.SetCtrlCmdFallback(runtime.GOOS != "darwin")
	flashRT := flash.NewRuntime(eng)
	wkRT := whichkey.NewRuntime(eng)
	bgCtx, bgCancel := context.WithCancel(context.Background())

	homeDir := strings.TrimSpace(opts.HomeDir)
	if homeDir == "" && opts.ConfigMgr != nil {
		if snap := opts.ConfigMgr.Current(); snap != nil {
			homeDir = snap.HomeDir
		}
	}

	defaultSound := DefaultSoundConfig()
	defaultDesktopNotify := DefaultDesktopNotifyConfig()
	app := &App{
		headless:                   opts.Headless,
		motionEnabled:              !opts.Headless || opts.EnableMotion,
		autoUnreadThreads:          make(map[string]bool),
		configMgr:                  opts.ConfigMgr,
		homeDir:                    homeDir,
		pool:                       opts.Pool,
		autoConnectLocal:           opts.AutoConnectLocal,
		bootConnecting:             bootConnecting,
		lastSyncedBootConnecting:   bootConnecting,
		usingLivePool:              bootConnecting,
		directoryPicker:            opts.DirectoryPicker,
		settingsPage:               settingsPageGeneral,
		usageRange:                 protocol.UsageRange30D,
		usageChartMetric:           "tokens",
		usageRefreshInterval:       opts.UsageAutoRefreshInterval,
		bgCtx:                      bgCtx,
		bgCancel:                   bgCancel,
		hostMap:                    make(map[string]client.HostState),
		hydratingThreads:           make(map[string]bool),
		hydrateRetryAfter:          make(map[string]time.Time),
		autoRefreshCatalogKeys:     make(map[string]bool),
		composerACFilesInFlight:    make(map[string]bool),
		composerACFilesLoaded:      make(map[string]bool),
		composerACCommandsInFlight: make(map[string]bool),
		composerACCommandsLoaded:   make(map[string]bool),
		composerPickedFiles:        make(map[string]bool),
		composerPickedSessions:     make(map[string]pickedSessionMention),
		sessionDrafts:              make(map[string]composerDraftEntry),
		projectNewDrafts:           make(map[string]projectNewDraftEntry),
		thoughtExpanded:            make(map[string]bool),
		toolsExpanded:              make(map[string]bool),
		activityItemExpanded:       make(map[string]bool),
		peerCardExpanded:           make(map[string]bool),
		activeSubagentsByParent:    make(map[string][]client.ActiveSubagentItem),
		ephemeralThreads:           make(map[string]*threadItem),
		hookSeenSessions:           make(map[string]bool),
		hookSessionRunning:         make(map[string]bool),
		hookSessionError:           make(map[string]bool),
		hookHostDisconnected:       make(map[string]bool),
		hookSeenApprovals:          make(map[string]string),
		hookSeenApprovalIDs:        make(map[string]bool),
		hookDiffPatches:            make(map[string]string),
		hookSeenPeerMsgs:           make(map[string]bool),
		hookLastPeerMsgSeq:         make(map[string]uint64),
		hookSeenOverlaps:           make(map[string]bool),
		sessionWaitingSince:        make(map[string]time.Time),
		sessionWorkingSince:        make(map[string]time.Time),
		peekDetailsExpanded:        make(map[string]bool),
		peekDeferredIDs:            make(map[string]bool),
		autoSummonSeenIDs:          make(map[string]bool),
		hookBaselinedHosts:         make(map[string]bool),
		hookPrevHostPhase:          make(map[string]client.ConnectionPhase),
		hostFailedToastShown:       make(map[string]bool),
		hydratingHostOps:           make(map[string]int),
		approvalEscalationTier:     make(map[string]client.EscalationTier),
		approvalNudged:             make(map[string]bool),
		chattyPingHistory:          make(map[string][]time.Time),
		chattyOfferSentAt:          make(map[string]time.Time),
		autoSummonPeek:             false,
		doneInSightQuiet:           true,
		escalationEnabled:          true,
		chattyMutePrompt:           true,
		peerPolicyMode:             protocol.PeerPolicyAutoCollaborate,
		peerAmbientMode:            protocol.PeerAmbientDelta,
		peerSteerOnConflict:        true,
		soundConfig:                defaultSound,
		sound:                      NewSoundPlayer(defaultSound, opts.Headless),
		desktopNotifyConfig:        defaultDesktopNotify,
		desktopNotifier:            NewDesktopNotifier(defaultDesktopNotify, opts.Headless),
		approvalMode:                  "boundary",
		autoApproveWorkspaceWrites:    true,
		autoApproveSafeOfficeCommands: true,
		backupBeforeOfficeOverwrite:   true,
		composerAttachmentMeta:        make(map[string]composerAttachmentInfo),
		mdImageCache:                  newMarkdownImageCache(32),
		activeMarkdownViews:           make(map[int]*markdown.ViewElement),
		activeMarkdownChunkViews:      make(map[int]map[int]*markdown.ViewElement),
		inlineImageStripExpanded:      make(map[string]bool),
		projectMemoriesExpanded:       make(map[string]bool),
		projectMemories:               make(map[string][]protocol.MemoryRecord),
		projectMemoriesLoading:        make(map[string]bool),
		projectMemoriesErr:            make(map[string]string),
		memoryScopeChoice:             "project",
		systemOpenLauncher:            opts.SystemOpenLauncher,
		revealLauncher:                opts.RevealLauncher,
		saveCopyFunc:                  opts.SaveCopyFunc,
		saveBytesFunc:                 opts.SaveBytesFunc,
		filePickerFunc:                opts.FilePickerFunc,
		statusbarStyle:             "minimal",
		imeMode:                    "remember",
		editorCmd:                  "nvim",
		editorCmdDraft:             ui.NewSignal("nvim"),
		questionDrafts:             make(map[string]*questionDraftState),
		questionSelected:           make(map[string]map[string]bool),
		questionOtherSig:           ui.NewSignal(""),
		questionOtherMap:           make(map[string]string),
		turnMetricsExpanded:        make(map[int]bool),
		userAttachExpanded:         make(map[int]bool),
		defaultEnvMode:             "local",
		envMode:                    "local",
		draftAccessMode:            protocol.AccessFullAuto,
		editorLauncher:             opts.EditorLauncher,
		sidebarOpen:                true,
		sidebarWidth:               248,
		preferredSidebarWidth:      248,
		sidebarView:                string(client.SidebarGroupProjects),
		sidebarSort:                string(client.SidebarSortUpdated),
		sidebarWorkingExpanded:     ui.NewSignal(true),
		sidebarSettledExpanded:     ui.NewSignal(false),
		insetCards:                 true,
		diffOrderMode:              DiffOrderSmart,
		rightPanelOpen:             false,
		rightPanelWidth:            440,
		preferredRightPanelWidth:   440,
		rightTab:                   rightTabDiff,
		terminalOpen:               false,
		terminalHeight:             ui.NewSignal(float32(210)),
		themes:                     BuiltinThemes(),
		renderThemes:               prepareRenderThemeCatalog(BuiltinThemes()),
		localeOverride:             opts.InitialLocale,
		vim:                        eng,
		vimEnabled:                 true,
		flashRuntime:               flashRT,
		whichKeyRuntime:            wkRT,
		keymapFilterMode:           keymapFilterAll,
		submitFocus:                "timeline",
		prevPaneCtx:                vim.CtxTimeline,
		prevCtxBeforeOvl:           vim.CtxTimeline,
		collapsedProjects:          make(map[string]bool),
		collapsedGroups:            make(map[string]bool),
		noteHandles:                make(map[int]ui.Element),
		noteWasFocused:             make(map[int]bool),
		planStepHandles:            make(map[int]ui.Element),
		focusedMsgIdx:              -1,
		focusedCodeMsgIdx:          -1,
		focusedCodeIdx:             -1,
		timelineVisualMsgIdx:       -1,
		commandHistIdx:             -1,
		commitStrategy:             "squash",
		projects:                   projects,
		diffFiles:                  diffFiles,
		diffFilesRev:               1,
		parsedPatches:              patches,
		diffPatchParsed:            true,
		activeFileIdx:              0,
		planSteps:                  planSteps,
		nextMsgID:                  100,
		nextNoteID:                 1,
		mdOpts: markdown.Options{
			Reveal: &markdown.Reveal{Unit: markdown.ByWord},
		},
		thoughtMdOpts: markdown.Options{
			Reveal: &markdown.Reveal{Unit: markdown.ByWord},
			Theme:  &markdown.Theme{},
		},
	}
	app.themeIdx = defaultBuiltinThemeIndex(app.themes)
	app.configureMarkdownOptions()
	if opts.Window != nil {
		app.win.Store(opts.Window)
		app.windowFocused.Store(opts.Window.IsFocused())
	}
	app.timelineScroll = ui.NewScrollState()
	app.filesListScroll = ui.NewScrollState()
	app.planListScroll = ui.NewScrollState()
	app.settingsScroll = ui.NewScrollState()
	app.keymapRowsScroll = ui.NewScrollState()
	app.artifactsScroll = ui.NewScrollState()
	app.previewScroll = ui.NewScrollState()
	app.previewHScroll = ui.NewScrollState()
	app.outlineScroll = ui.NewScrollState()
	app.initSignals()
	app.initRolesSignals()
	app.usageQuotasDrawerOpen = ui.NewSignal(false)
	app.peekOverlayOpen = ui.NewSignal(false)
	if opts.InitialLocale != "" {
		app.localePinnedByUser = true
	}

	app.rebuildFlatThreads()
	app.rebuildLocalPendingApprovals()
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
		app.syncActiveThreadIDSig()
		app.vim.SetActiveTarget(th.ID)
		if len(th.Messages) > 0 {
			app.setFocusedMsgIdx(len(th.Messages) - 1)
		} else {
			app.setFocusedMsgIdx(-1)
		}
	}
	app.initDiffView()
	app.registerActions()

	// Always run ReloadConfigs on boot so embedded ported plugins (plugins/flash,
	// plugins/which-key) and Layer-3 app defaults load cleanly even in headless mode.
	app.ReloadConfigs()
	app.loadPersistedComposerDrafts()
	if !app.headless {
		app.loadComposerDraftForCurrentContext()
	}
	app.syncMarkdownThemes()

	if app.pool != nil {
		app.poolUnsub = app.pool.Subscribe(func() {
			app.poolDirty.Store(true)
			app.invalidateUI()
		})
		app.syncFromPool()
		if app.autoConnectLocal {
			app.startLocalAutoConnect()
		}
	}

	return app
}

// FlashRuntime returns the ported Flash jump plugin runtime (plugins/flash).
func (app *App) FlashRuntime() *flash.Runtime {
	return app.flashRuntime
}

// WhichKeyRuntime returns the ported Which-Key plugin runtime (plugins/which-key).
func (app *App) WhichKeyRuntime() *whichkey.Runtime {
	return app.whichKeyRuntime
}

// PluginStatuses returns the active status list of built-in ported and user Lua plugins.
func (app *App) PluginStatuses() []plugin.PluginStatus {
	if app.pluginMgr == nil {
		return nil
	}
	return app.pluginMgr.PluginStatuses()
}

// SetEditorLauncher overrides the external $EDITOR command launcher (useful for testing).
func (app *App) SetEditorLauncher(fn func(bin string, args []string) error) {
	app.editorLauncher = fn
}

// SetSystemOpenLauncher overrides the OS default-app file launcher (useful for testing).
func (app *App) SetSystemOpenLauncher(fn func(path string) error) {
	app.systemOpenLauncher = fn
}

// SetRevealLauncher overrides the OS file-manager reveal launcher (useful for testing).
func (app *App) SetRevealLauncher(fn func(path string) error) {
	app.revealLauncher = fn
}

// SetSaveCopyFunc overrides the native Save Copy dialog (useful for testing).
func (app *App) SetSaveCopyFunc(fn func(srcPath, defaultName string) (string, error)) {
	app.saveCopyFunc = fn
}

// SetSaveBytesFunc overrides the native Save bytes dialog (useful for testing).
func (app *App) SetSaveBytesFunc(fn func(defaultName string, data []byte) (string, error)) {
	app.saveBytesFunc = fn
}

// SetFilePickerFunc overrides the native multi-file open dialog (useful for testing).
func (app *App) SetFilePickerFunc(fn func(ctx context.Context, opts mygo.OpenDialogOptions) ([]string, error)) {
	app.filePickerFunc = fn
}

func (app *App) window() *mygo.Window {
	if app == nil {
		return nil
	}
	return app.win.Load()
}

func (app *App) replaceWinChromeUnsubscribers(next []func()) {
	app.winChromeMu.Lock()
	prev := app.winChromeOff
	app.winChromeOff = next
	app.winChromeMu.Unlock()
	for _, off := range prev {
		if off != nil {
			off()
		}
	}
}

// BindWindow attaches a live *mygo.Window after creation and updates window title on locale shifts.
func (app *App) BindWindow(win *mygo.Window) {
	app.replaceWinChromeUnsubscribers(nil)

	app.win.Store(win)
	if win != nil {
		app.windowFocused.Store(win.IsFocused())
		spec := app.currentTheme()
		app.syncMarkdownThemes()
		if spec.Dark {
			mygo.Theme.SetSource(mygo.ThemeDark)
		} else {
			mygo.Theme.SetSource(mygo.ThemeLight)
		}
		syncNativeWindowChrome(win, spec, win.IsFocused())
		app.replaceWinChromeUnsubscribers([]func(){
			win.OnFocus(func() {
				app.windowFocused.Store(true)
				app.clearAutoUnreadOnFocusedActiveThread()
				app.refreshUsageIfStaleOnFocus()
				app.notifySidebarAgeTick()
				syncNativeWindowChrome(win, app.currentTheme(), true)
			}),
			win.OnBlur(func() {
				app.windowFocused.Store(false)
				app.cancelUnreadDwellClear()
				syncNativeWindowChrome(win, app.currentTheme(), false)
			}),
			win.OnHide(func() {
				app.windowFocused.Store(false)
				app.cancelUnreadDwellClear()
				if !app.headless {
					app.saveCurrentComposerDraft()
				}
			}),
			win.OnShow(func() {
				app.notifySidebarAgeTick()
				win.Invalidate()
			}),
		})
		if app.localeOverride != "" {
			mygo.App.SetLocale(app.localeOverride)
		}
		win.SetTitle(app.msgs().AppTitle())
		app.scheduleAllPendingToastTimers()
		app.startSidebarAgeTicker()
	} else {
		app.stopSidebarAgeTicker()
		app.windowFocused.Store(false)
	}
}

func (app *App) isViewingThread(sessionID string) bool {
	if app == nil || sessionID == "" || app.draftProjectMode || app.activeThreadID != sessionID {
		return false
	}
	if w := app.win.Load(); w != nil {
		return app.windowFocused.Load() && w.IsFocused()
	}
	return !app.headlessWindowBlurred
}

func (app *App) clearAutoUnreadOnFocusedActiveThread() {
	if app == nil || app.draftProjectMode {
		return
	}
	if th := app.activeThread(); th != nil && th.Unread && app.autoUnreadThreads[th.ID] {
		app.armUnreadDwellClear(th)
	}
}

// SetHeadlessWindowBlurredForTest simulates OS window blur/focus transitions in headless tests.
func (app *App) SetHeadlessWindowBlurredForTest(blurred bool) {
	if app == nil {
		return
	}
	wasBlurred := app.headlessWindowBlurred
	app.headlessWindowBlurred = blurred
	if blurred {
		app.cancelUnreadDwellClear()
		return
	}
	if wasBlurred && !blurred {
		app.clearAutoUnreadOnFocusedActiveThread()
		app.refreshUsageIfStaleOnFocus()
	}
}

// OpenSettings opens the desktop Settings screen (used by system tray actions).
func (app *App) OpenSettings() {
	if app == nil {
		return
	}
	app.openSettings("")
}

// Close releases optional native resources such as the Ghostty PTY session and background workers.
func (app *App) Close() {
	app.replaceWinChromeUnsubscribers(nil)
	app.cancelPTYEscapeTimer()
	app.cancelWhichKeyTimer()
	app.cancelTimeoutTimer()
	app.cancelUnreadDwellClear()
	app.cancelAutoSummonTimer()
	app.stopPairingTicker()
	app.stopSidebarAgeTicker()
	app.stopUsageAutoRefreshTicker()
	app.stopPairCopyTimer()
	app.stopAllToastTimers()
	if app.composerCtrl != nil {
		app.composerCtrl.stopDoubleCtrlCTimer()
	}
	if !app.headless {
		app.saveCurrentComposerDraft()
	}
	if app.pluginMgr != nil {
		app.pluginMgr.Close()
		app.pluginMgr = nil
	}
	if app.poolUnsub != nil {
		app.poolUnsub()
		app.poolUnsub = nil
	}
	if app.bgCancel != nil {
		app.bgCancel()
	}
	if app.desktopUpdate.downloadCancel != nil {
		app.desktopUpdate.downloadCancel()
		app.desktopUpdate.downloadCancel = nil
	}
	if app.term != nil {
		app.term.Close()
		app.term = nil
	}
	app.remotePTY = nil
	app.bgWG.Wait()
}

func (app *App) cancelTimeoutTimer() {
	app.timeoutMu.Lock()
	if app.timeoutTimer != nil {
		app.timeoutTimer.Stop()
		app.timeoutTimer = nil
	}
	app.timeoutMu.Unlock()
}

func (app *App) writeClipboardText(text string) {
	app.fallbackClipboard = text
	app.uiCtxMu.Lock()
	c := app.uiCtx
	app.uiCtxMu.Unlock()
	if c != nil {
		c.WriteClipboard(text)
	}
}

func (app *App) readClipboardText() string {
	app.uiCtxMu.Lock()
	c := app.uiCtx
	app.uiCtxMu.Unlock()
	if c != nil {
		if s := c.Clipboard().Text(); s != "" {
			return s
		}
	}
	return app.fallbackClipboard
}

func (app *App) invalidateUI() {
	if app == nil {
		return
	}
	if !app.uiSyncScheduled.CompareAndSwap(false, true) {
		return
	}
	if !app.postUIScheduled(func() {
		app.uiSyncScheduled.Store(false)
		app.drainAllAsyncAndSync()
	}) {
		app.uiSyncScheduled.Store(false)
	}
}

func normalizeWorkspacePaneContext(ctx vim.Context) vim.Context {
	switch ctx {
	case "", vim.CtxGlobal, vim.CtxChat, vim.CtxTimeline:
		return vim.CtxTimeline
	default:
		return ctx
	}
}

func isWorkspacePaneContext(ctx vim.Context) bool {
	switch ctx {
	case vim.CtxTimeline, vim.CtxComposer, vim.CtxSidebar, vim.CtxDiff, vim.CtxPTY:
		return true
	default:
		return false
	}
}

func (app *App) recordPaneTransition(next vim.Context) {
	next = normalizeWorkspacePaneContext(next)
	if !isWorkspacePaneContext(next) {
		return
	}
	cur := normalizeWorkspacePaneContext(app.vim.Context())
	if isWorkspacePaneContext(cur) && cur != next {
		app.prevPaneCtx = cur
	}
}

func (app *App) focusPaneContext(ctx vim.Context) {
	ctx = normalizeWorkspacePaneContext(ctx)
	switch ctx {
	case vim.CtxComposer:
		if !app.vimEnabled {
			app.enterComposerInsert("i")
		} else {
			app.focusComposerNormal()
		}
	case vim.CtxPTY:
		app.toggleTerminal(true)
	case vim.CtxSidebar:
		app.sidebarOpen = true
		app.notifyShell()
		app.returnToNormalFocus(vim.CtxSidebar)
	case vim.CtxDiff:
		app.rightPanelOpen = true
		app.notifyShell()
		app.returnToNormalFocus(vim.CtxDiff)
	default:
		app.returnToNormalFocus(vim.CtxTimeline)
	}
}

func (app *App) restoreFocusAfterWorkspaceSplitToggle() {
	if app.isComposerInputBlocked() {
		return
	}
	switch app.vim.Context() {
	case vim.CtxComposer:
		if app.composerCtrl != nil {
			app.composerCtrl.Focus()
		}
	case vim.CtxPTY:
		if app.terminalOpen {
			app.termHandle.Focus()
		}
	}
}

func (app *App) hasComposerNonModalPopoverOpen() bool {
	return app != nil && (app.accessPopoverOpen.Peek() || app.wherePopoverOpen.Peek() || app.modelPickerOpen.Peek() || app.commitPopoverOpen.Peek() || ensureBool(&app.attachMenuOpen).Peek())
}

func (app *App) isComposerInputBlocked() bool {
	return app != nil && (app.isStrictModalOpen() ||
		app.hasComposerNonModalPopoverOpen() ||
		ensureBool(&app.newThreadProjPickerOpen).Peek() ||
		ensureBool(&app.peekOverlayOpen).Peek() ||
		app.settingsOpen || app.pickerOpen.Peek() ||
		app.commandOpen || app.remoteModalOpen.Peek() ||
		app.archivedModalOpen.Peek() ||
		ensureBool(&app.usageQuotasDrawerOpen).Peek() ||
		app.isFlashActive())
}

func (app *App) cancelComposerFocusPending() {
	if app != nil && app.composerCtrl != nil {
		app.composerCtrl.focusPending = false
	}
}

func (app *App) closeComposerNonModalPopovers() {
	if app == nil {
		return
	}
	app.commitPopoverOpen.Set(false)
	app.commitInputWasFocused = false
	app.accessPopoverOpen.Set(false)
	app.wherePopoverOpen.Set(false)
	app.whereSubmenu = ""
	app.resetWhereCreateState()
	app.whereBranchQuery.Set("")
	app.whereProjectQuery = ""
	app.whereProjectQuerySig.Set("")
	app.whereSearchWasFocused = false
	app.whereSearchFocusPending = false
	app.resetWhereKeyboardState()
	app.worktreeSwitcherErr = ""
	app.modelPickerOpen.Set(false)
	app.modelPickerQuery.Set("")
	app.modelPickerSearchWasFocused = false
	app.harnessSwitcherErr = ""
	ensureBool(&app.attachMenuOpen).Set(false)
	app.notifyOverlay()
	app.notifyComposer()
}

func (app *App) handleComposerNonModalPopoverEscape() bool {
	if app == nil || !app.hasComposerNonModalPopoverOpen() {
		return false
	}
	if app.modelPickerOpen.Peek() {
		if app.harnessSwitchInFlight {
			return true
		}
		app.closeModelPicker()
		return true
	}
	if app.wherePopoverOpen.Peek() {
		if app.worktreeMoveInFlight {
			return true
		}
		if app.whereSubmenu == "create" {
			app.exitWhereCreateSubmenu()
			return true
		}
		if app.whereArmedCreateKey != "" {
			app.setWhereArmed("")
			return true
		}
		if app.whereSubmenu != "" {
			app.whereSubmenu = ""
			app.resetWhereCreateState()
			app.whereProjectQuery = ""
			app.whereProjectQuerySig.Set("")
			app.whereSearchWasFocused = false
			app.notifyOverlay()
			return true
		}
		app.closeWherePopover()
		return true
	}
	if app.accessPopoverOpen.Peek() {
		app.closeAccessPopover()
		return true
	}
	if ensureBool(&app.attachMenuOpen).Peek() {
		ensureBool(&app.attachMenuOpen).Set(false)
		app.returnFocusFromComposerPopover()
		app.notifyOverlay()
		app.notifyComposer()
		return true
	}
	if app.commitPopoverOpen.Peek() {
		if app.mergeInFlight {
			return true
		}
		app.mergeConflict = nil
		app.mergeErrText = ""
		app.commitPopoverOpen.Set(false)
		app.commitInputWasFocused = false
		app.returnFocusFromComposerPopover()
		app.notifyDiff()
		app.notifyOverlay()
		return true
	}
	return false
}

func (app *App) hasAvailableComposerWorkspace() bool {
	if app == nil || len(app.projects) == 0 || app.isBootConnecting() {
		return false
	}
	return app.activeThread() != nil || app.draftProjectMode || app.activeProject() != nil
}

func (app *App) canAutoFocusStandardComposer() bool {
	if app == nil || app.vimEnabled || !app.hasAvailableComposerWorkspace() {
		return false
	}
	if app.isComposerInputBlocked() ||
		app.forceWhichKey ||
		app.timelineSearchOpen ||
		app.titleEditActive ||
		app.planInputWasFocused {
		return false
	}
	if app.vim != nil {
		switch app.vim.Mode() {
		case vim.ModeTerminal, vim.ModeDiffNote, vim.ModePicker, vim.ModeCommand, vim.ModeOverlay:
			return false
		case vim.ModeInsert:
			if app.vim.Context() == vim.CtxOverlay {
				return false
			}
		}
	}
	return true
}

func (app *App) focusStandardComposerIfReady() bool {
	if !app.canAutoFocusStandardComposer() {
		return false
	}
	app.enterComposerInsert("i")
	return true
}

func (app *App) blurWorkspaceRootFocus(ctx vim.Context) {
	ctx = normalizeWorkspacePaneContext(ctx)
	app.recordPaneTransition(ctx)
	app.cancelComposerFocusPending()
	app.cancelPTYEscapeTimer()
	app.cancelWhichKeyTimer()
	app.cancelTimeoutTimer()
	app.titleEditActive = false
	app.flashActive = false
	prevMode := app.vim.Mode()
	if ctx != vim.CtxTimeline && app.timelineVisualMsgIdx >= 0 {
		app.timelineVisualMsgIdx = -1
		app.timelineVisualCtrl = nil
	}
	if app.vimEnabled && (app.imeMode == "always_off" || (app.imeMode == "off_on_normal" && prevMode == vim.ModeInsert)) {
		if targetID := app.vim.ActiveTarget(); targetID != "" {
			app.vim.SetSessionIME(targetID, false)
		}
	}
	app.vim.SetMode(vim.ModeNormal)
	app.vim.SetContext(ctx)
	app.modalRootHandle.Focus()
	app.notifyVim()
	app.notifyTimeline()
	app.notifyOverlay()
}

func (app *App) returnToNormalFocus(ctx vim.Context) {
	ctx = normalizeWorkspacePaneContext(ctx)
	if ctx == vim.CtxComposer {
		if !app.vimEnabled {
			app.enterComposerInsert("i")
		} else {
			app.enterComposerNormal()
		}
		return
	}
	app.blurWorkspaceRootFocus(ctx)
	if !app.vimEnabled {
		app.focusStandardComposerIfReady()
	}
}

// prepareStandardModeThreadClick clears conflicting transient focus/editing states
// before selectActiveThread handles the single composer focus transition in Standard mode,
// avoiding the redundant old-thread enterComposerInsert cycle triggered by returnToNormalFocus.
func (app *App) prepareStandardModeThreadClick() {
	if app == nil || app.vimEnabled {
		return
	}
	app.cancelComposerFocusPending()
	app.cancelPTYEscapeTimer()
	app.cancelWhichKeyTimer()
	app.cancelTimeoutTimer()
	app.titleEditActive = false
	app.flashActive = false
	app.planInputWasFocused = false
	if app.timelineSearchOpen {
		app.timelineSearchOpen = false
		app.timelineSearchFocusPending = false
		app.timelineSearchWasFocused = false
	}
	if app.vim != nil && (app.vim.Mode() != vim.ModeInsert || app.vim.Context() == vim.CtxOverlay) {
		app.vim.SetMode(vim.ModeNormal)
		app.vim.SetContext(vim.CtxSidebar)
	}
}

func (app *App) returnFocusFromComposerPopover() {
	if app.hasComposerNonModalPopoverOpen() {
		app.cancelComposerFocusPending()
		return
	}
	if app.focusStandardComposerIfReady() {
		return
	}
	app.returnToNormalFocus(vim.CtxChat)
}

func (app *App) applyVimMode(enabled bool) {
	app.vimEnabled = enabled
	app.composerPendingEntry = ""
	inBlockingContext := app.isComposerInputBlocked() || app.vim.Mode() == vim.ModeTerminal

	if !enabled {
		if app.flashRuntime != nil && app.flashActive {
			_, _ = app.flashRuntime.HandleKey("<Esc>")
		}
		if app.vim != nil {
			app.vim.ClearPending()
		}
		app.cancelWhichKeyTimer()
		app.cancelTimeoutTimer()
		app.cancelPTYEscapeTimer()
		app.forceWhichKey = false
		app.flashActive = false
		app.commandOpen = false
		app.commandWasFocused = false
		app.commandErr = ""
		app.commandFocusPending = false
		app.commandHistIdx = -1
		app.commandCompOrigin = ""
		app.commandCompIdx = -1

		app.timelineVisualMsgIdx = -1
		if app.timelineVisualCtrl != nil && app.timelineVisualCtrl.buf != nil {
			app.timelineVisualCtrl.buf.CancelVisual()
		}
		app.timelineVisualCtrl = nil

		if app.composerCtrl != nil {
			if app.vim != nil && app.vim.Context() == vim.CtxComposer && app.vim.Mode() == vim.ModeInsert {
				app.composerCtrl.syncFromEditorInInsert()
			} else {
				app.composerCtrl.syncExternalDraft()
				if app.composerCtrl.buf != nil {
					app.composerDraft = app.composerCtrl.buf.Text()
					app.composerCtrl.lastSyncedDraft = app.composerDraft
				}
			}
			app.composerCtrl.resetLocalPending()
			if app.composerCtrl.buf != nil {
				app.composerCtrl.buf.CancelVisual()
			}
			app.composerCtrl.state.CursorShape = editor.CursorBar
			app.composerCtrl.state.NoInputMethod = false
			app.composerCtrl.state.Refresh()
		}
		app.resetComposerAutocompleteForContextSwitch()

		if !inBlockingContext {
			if !app.focusStandardComposerIfReady() {
				app.vim.SetMode(vim.ModeNormal)
				app.vim.SetContext(vim.CtxTimeline)
			}
		}
		app.notifyAll()
		return
	}

	if app.composerCtrl != nil {
		app.composerCtrl.syncExternalDraft()
		app.composerCtrl.syncFromEditorInInsert()
	}
	app.resetComposerAutocompleteForContextSwitch()
	if !inBlockingContext {
		if app.vim.Context() == vim.CtxComposer && strings.TrimSpace(app.composerDraft) != "" {
			app.enterComposerInsert("i")
		} else {
			app.returnToNormalFocus(vim.CtxTimeline)
		}
	}
	app.notifyAll()
}

func (app *App) dismissAllTransientOverlays(keepSecurity bool) {
	app.cancelComposerFocusPending()
	app.cancelWhichKeyTimer()
	app.cancelTimeoutTimer()
	app.stopPairingTicker()
	app.forceWhichKey = false
	if app.vim != nil {
		app.vim.ClearPending()
	}
	if app.flashRuntime != nil && app.flashActive {
		_, _ = app.flashRuntime.HandleKey("<Esc>")
	}
	app.flashActive = false
	app.pickerOpen.Set(false)
	app.commandOpen = false
	app.commandWasFocused = false
	app.commandErr = ""
	app.remoteModalOpen.Set(false)
	app.archivedModalOpen.Set(false)
	ensureBool(&app.usageQuotasDrawerOpen).Set(false)
	app.projectModalOpen.Set(false)
	app.openProjModalErr = ""
	app.resetRemoteDirectoryBrowser()
	app.deleteConfirmOpen.Set(false)
	app.deleteConfirmTargetID = ""
	app.deleteConfirmTargetTitle = ""
	ensureBool(&app.peekOverlayOpen).Set(false)
	app.peekSelectedApprovalID = ""
	app.questionInputFocus = false
	app.sidebarGroupMenuOpen.Set(false)
	ensureBool(&app.sidebarHostPanelOpen).Set(false)
	app.resetNewThreadProjectPickerForDismiss()
	if app.timelineSearchOpen {
		app.timelineSearchOpen = false
		app.timelineSearchFocusPending = false
		app.timelineSearchWasFocused = false
	}
	app.closeComposerNonModalPopovers()
	app.resetComposerAutocompleteForContextSwitch()
	if !keepSecurity {
		app.securityAlert = nil
	}
	app.notifyOverlay()
	app.notifyVim()
	app.notifyTimeline()
}

func (app *App) selectActiveThread(th *threadItem) {
	if th == nil {
		return
	}
	wasDraftProjectMode := app.draftProjectMode
	wasViewingArchived := app.viewingArchivedThread != nil
	wasViewingEphemeral := app.viewingEphemeralThread != nil
	prevActiveID := app.activeThreadID
	switching := th.ID != app.activeThreadID || wasDraftProjectMode || wasViewingEphemeral
	if switching {
		app.saveCurrentComposerDraft()
	}
	prevHasDraft := prevActiveID != "" && app.hasSessionDraft(prevActiveID)
	nextHadDraft := app.hasSessionDraft(th.ID)
	app.draftProjectMode = false
	app.draftProjectExplicit = false
	app.viewingEphemeralThread = nil
	if th.Archived {
		app.viewingArchivedThread = th
	} else {
		app.viewingArchivedThread = nil
	}
	if app.sessionCreateInFlight && th.ID != app.draftPendingSessionID && th.ID != app.awaitingNewThreadID {
		app.sessionCreateUserNavigatedAway = true
	}
	if app.awaitingNewThreadID != "" && th.ID != app.awaitingNewThreadID {
		app.awaitingNewThreadID = ""
		app.awaitingNewThreadUntil = time.Time{}
	}
	for i, item := range app.flatThreads {
		if item.ID == th.ID {
			app.activeIdx = i
			break
		}
	}
	app.activeThreadID = th.ID
	app.syncActiveThreadIDSig()
	app.cancelUnreadDwellClear()
	if th.Unread {
		app.armUnreadDwellClear(th)
	}
	if th.ProjectID != "" {
		app.selectedProjectID = th.ProjectID
		for pi, pg := range app.projects {
			if pg.ID == th.ProjectID {
				app.selectedProjIdx = pi
				break
			}
		}
	}
	if len(th.Messages) > 0 {
		app.setFocusedMsgIdx(len(th.Messages) - 1)
	} else {
		app.setFocusedMsgIdx(-1)
	}
	app.syncFocusToViewport = false
	app.focusedCodeMsgIdx = -1
	app.focusedCodeIdx = -1
	if switching {
		app.subagentTrayExpanded = false
		app.timelineVisualMsgIdx = -1
		app.timelineVisualCtrl = nil
		app.resetTimelineViewportForSwitch(false)
		app.timelineSearchOpen = false
		app.timelineSearchFocusPending = false
		app.timelineSearchWasFocused = false
		app.timelineSearchConfirmed = ""
		app.timelineSearchMatchIdx = 0
		ensureString(&app.timelineSearchQuery).Set("")
		app.commitPopoverOpen.Set(false)
		app.commitMsgDraft.Set("")
		app.mergeConflict = nil
		app.mergeErrText = ""
		app.planEditMode = false
		app.planDirty = false
		app.planEditBackup = nil
		app.planEditOrigDirty = false
		app.planInputWasFocused = false
		app.planNewStepDraft.Set("")
		app.accessPopoverOpen.Set(false)
		app.sidebarGroupMenuOpen.Set(false)
		ensureBool(&app.sidebarHostPanelOpen).Set(false)
		app.resetNewThreadProjectPickerForDismiss()
		app.wherePopoverOpen.Set(false)
		app.whereSubmenu = ""
		app.resetWhereCreateState()
		app.whereBranchQuery.Set("")
		app.whereProjectQuery = ""
		app.whereProjectQuerySig.Set("")
		app.whereSearchWasFocused = false
		app.whereSearchFocusPending = false
		app.resetWhereKeyboardState()
		app.worktreeSwitcherErr = ""
		app.modelPickerOpen.Set(false)
		app.modelPickerQuery.Set("")
		app.modelPickerSearchWasFocused = false
		app.harnessSwitcherErr = ""
		app.loadComposerDraftForCurrentContext()
		app.resetOfficePanelForSwitch()
		if pg := app.projectByID(th.ProjectID); pg != nil {
			if !pg.IsGit() {
				app.clearDiffPanelState()
			}
			app.applyDefaultRightTabForProject(pg)
		}
	}
	app.vim.SetActiveTarget(th.ID)
	app.syncActiveThreadPanelsFromPool(th)
	app.captureMarkdownImageScopeSnapshot()
	app.clearThreadHydrateBackoff(th.ID)
	app.ensureThreadTimelineHydrated(th)
	if switching {
		app.focusStandardComposerIfReady()
	}
	app.notifyThreadSwitch(wasDraftProjectMode || prevHasDraft || nextHadDraft)
	if wasViewingArchived != (app.viewingArchivedThread != nil) || wasViewingEphemeral != (app.viewingEphemeralThread != nil) {
		app.notifyShell()
		if wasViewingArchived != (app.viewingArchivedThread != nil) {
			app.notifyArchived()
		}
	}
	app.notifyOverlay()
}

func (app *App) resetTimelineViewportForSwitch(pinToLatest bool) {
	app.timelineResetPending = true
	app.timelineScrollDetached = false
	app.timelineProgrammaticScroll = true
	app.timelinePinToLatest = pinToLatest
	app.lastTimelineThreadID = ""
	app.lastTimelineMsgCount = 0
	app.lastTimelineLastMsgID = 0
	app.lastTimelineScrollY = 0
}

func (app *App) scrollTimelineToLatestOnSend() {
	app.timelinePinToLatest = true
	app.syncFocusToViewport = false
	app.timelineProgrammaticScroll = true
	if msgs := app.activeTimelineMessages(); len(msgs) > 0 {
		app.setFocusedMsgIdx(len(msgs) - 1)
	}
	if !app.timelineList.AtEnd() || app.timelineScrollDetached || (app.timelineScroll.MaxY() > 0 && app.timelineScroll.Y() < app.timelineScroll.MaxY()-2) {
		app.timelineList.ScrollToEnd()
	}
	app.timelineScrollDetached = false
}

func (app *App) setLocale(next string) {
	if next != "zh-CN" && next != "en-US" {
		return
	}
	app.localeOverride = next
	app.localePinnedByUser = true
	if win := app.window(); win != nil {
		mygo.App.SetLocale(next)
		win.SetTitle(app.msgs().AppTitle())
	}
	app.notifyAll()
}

func (app *App) surfaceVimLastError() {
	if app.vim == nil {
		return
	}
	if err := app.vim.LastError(); err != nil {
		app.showToastError(err.Error())
	}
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
	app.notifyOverlay()
	app.notifySettings()
	app.stopPairCopyTimer()
	if app.headless || app.window() == nil {
		return
	}
	app.pairTickMu.Lock()
	app.pairCopyTimer = time.AfterFunc(1550*time.Millisecond, func() {
		app.pairTickMu.Lock()
		app.pairCopyTimer = nil
		app.pairTickMu.Unlock()
		app.postUI(func() {
			app.notifyOverlay()
			app.notifySettings()
		})
	})
	app.pairTickMu.Unlock()
}

func (app *App) startPairingTicker() {
	hostsVisible := app.remoteModalOpen.Peek() || (app.settingsOpen && app.settingsPage == settingsPageHosts)
	if app.headless || app.window() == nil || !hostsVisible || app.activePairBundle == nil {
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
				app.postUI(func() {
					app.notifyPairingTick()
				})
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

func (app *App) now() time.Time {
	if app != nil && app.nowFn != nil {
		return app.nowFn()
	}
	return time.Now()
}

// SetNowFuncForTest overrides the wall clock used for sidebar relative age
// formatting so tests can verify second/minute/hour/day transitions deterministically.
func (app *App) SetNowFuncForTest(fn func() time.Time) {
	if app == nil {
		return
	}
	app.nowFn = fn
}

// NotifySidebarAgeTickForTest triggers a lightweight sidebar age signal refresh
// in headless tests after advancing the test clock via SetNowFuncForTest.
func (app *App) NotifySidebarAgeTickForTest() {
	app.notifySidebarAgeTick()
}

func (app *App) hasSubMinuteReadIdleThread(now time.Time) bool {
	if app == nil {
		return false
	}
	for _, th := range app.flatThreads {
		if th == nil || th.Archived {
			continue
		}
		if app.threadTrailingKind(th) != client.SidebarTrailingCompletedAge {
			continue
		}
		ts := th.effectiveCompletedAt()
		if !ts.IsZero() && now.Sub(ts) < time.Minute {
			return true
		}
	}
	return false
}

func (app *App) startSidebarAgeTicker() {
	if app == nil || app.headless || app.window() == nil {
		return
	}
	app.sidebarAgeTickMu.Lock()
	if app.sidebarAgeTickCancel != nil {
		app.sidebarAgeTickMu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(app.bgCtx)
	app.sidebarAgeTickCancel = cancel
	app.sidebarAgeTickMu.Unlock()

	app.bgWG.Add(1)
	go func() {
		defer app.bgWG.Done()
		ticker := time.NewTicker(1 * time.Second)
		defer ticker.Stop()
		ticks := 0
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				ticks++
				tickNow := ticks
				app.postUI(func() {
					now := app.now()
					escChanged := app.evaluateApprovalEscalations(now)
					if escChanged || app.hasSubMinuteReadIdleThread(now) || app.hasActiveAttentionOrWorkingThread() || app.IsPeekOverlayOpen() || tickNow%30 == 0 {
						app.notifySidebarAgeTick()
					}
					if escChanged {
						app.notifyOverlay()
					}
				})
			}
		}
	}()
}

func (app *App) stopSidebarAgeTicker() {
	if app == nil {
		return
	}
	app.sidebarAgeTickMu.Lock()
	cancel := app.sidebarAgeTickCancel
	app.sidebarAgeTickCancel = nil
	app.sidebarAgeTickMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// isThreadRunningItem mirrors client.IsSessionEffectivelyRunning on desktop's
// projected *threadItem view model so running-state detection stays 1:1 with Layer 1.
func isThreadRunningItem(th *threadItem) bool {
	if th == nil {
		return false
	}
	switch th.Status {
	case protocol.SessionWaitingApproval, protocol.SessionError, protocol.SessionStopped:
		return false
	case protocol.SessionRunning:
		return true
	}
	if th.LastError != nil && protocol.IsQuotaExhaustedRPCError(&th.LastError.Error) {
		return false
	}
	if th.TimelineIncomplete {
		return false
	}
	for i := len(th.Messages) - 1; i >= 0; i-- {
		m := th.Messages[i]
		if m == nil {
			continue
		}
		if m.Role == protocol.RoleAssistant && (!m.Done || m.ThoughtStreaming) {
			return true
		}
	}
	return false
}

func sessionErrorKey(e *protocol.SessionErrorPayload) string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("%s|%d|%s|%t", e.Error.ErrorCode, e.Error.Code, strings.TrimSpace(e.Error.Message), e.Recoverable)
}

func (app *App) filterDismissedSessionError(sessionID string, incoming *protocol.SessionErrorPayload) *protocol.SessionErrorPayload {
	if incoming == nil {
		if app != nil && app.dismissedSessionErrors != nil {
			delete(app.dismissedSessionErrors, sessionID)
		}
		return nil
	}
	if app != nil && app.dismissedSessionErrors != nil {
		if dismissedKey, ok := app.dismissedSessionErrors[sessionID]; ok && dismissedKey != "" {
			if sessionErrorKey(incoming) == dismissedKey {
				return nil
			}
			delete(app.dismissedSessionErrors, sessionID)
		}
	}
	cpErr := *incoming
	return &cpErr
}

func (app *App) clearThreadSessionErrorLocal(th *threadItem) bool {
	if app == nil || th == nil {
		return false
	}
	changed := false
	if th.LastError != nil {
		if key := sessionErrorKey(th.LastError); key != "" && th.ID != "" {
			if app.dismissedSessionErrors == nil {
				app.dismissedSessionErrors = make(map[string]string)
			}
			app.dismissedSessionErrors[th.ID] = key
		}
		th.LastError = nil
		changed = true
	}
	if th.Status == protocol.SessionError {
		th.Status = protocol.SessionIdle
		changed = true
	}
	return changed
}

func (app *App) dismissSessionError(threadID string) {
	if app == nil {
		return
	}
	tid := strings.TrimSpace(threadID)
	var th *threadItem
	if tid != "" {
		th = app.threadByID(tid)
	} else {
		th = app.activeThread()
		if th != nil {
			tid = th.ID
		}
	}
	if th == nil || th.LastError == nil {
		return
	}
	if key := sessionErrorKey(th.LastError); key != "" && tid != "" {
		if app.dismissedSessionErrors == nil {
			app.dismissedSessionErrors = make(map[string]string)
		}
		app.dismissedSessionErrors[tid] = key
	}
	th.LastError = nil
	app.notifyTimeline()
	app.notifyComposer()
	app.notifySidebar()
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
		app.notifyTimelineList()
		app.notifyTimeline()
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
	if th.Archived {
		for _, item := range app.archivedThreads {
			if item != nil && item.ID == th.ID {
				item.Title = title
			}
		}
		app.notifyArchived()
	}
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

// VimEnabled reports whether Vim modal keybindings and modal editing are enabled.
func (app *App) VimEnabled() bool { return app.vimEnabled }

// CurrentThemeName returns the active theme display name.
func (app *App) CurrentThemeName() string { return app.currentTheme().Name }

// EffectiveLocale returns the currently active UI locale ("en-US" or "zh-CN").
func (app *App) EffectiveLocale() string { return app.effectiveLocale() }

// IsProjectModalOpen reports whether the strict Open Project modal is open.
func (app *App) IsProjectModalOpen() bool {
	return app.projectModalOpen.Peek()
}

// IsRemoteDirectoryBrowserOpen reports whether the inline remote directory browser
// inside the Open Project modal is currently active.
func (app *App) IsRemoteDirectoryBrowserOpen() bool {
	return app.remoteBrowseOpen
}

// IsDeleteConfirmOpen reports whether the Delete Session confirmation modal is open.
func (app *App) IsDeleteConfirmOpen() bool {
	return ensureBool(&app.deleteConfirmOpen).Peek()
}

// IsHarnessSwitcherOpen reports whether the unified Model & Harness Picker popover is open.
func (app *App) IsHarnessSwitcherOpen() bool {
	return app.modelPickerOpen.Peek()
}

// IsModelPickerOpen reports whether the unified ModelPicker popover is open.
func (app *App) IsModelPickerOpen() bool {
	return app.modelPickerOpen.Peek()
}

// IsAccessPopoverOpen reports whether the Access & Plan popover is open.
func (app *App) IsAccessPopoverOpen() bool {
	return app.accessPopoverOpen.Peek()
}

// IsWorktreeSwitcherOpen reports whether the Place / Work-in / Branch popover is open.
func (app *App) IsWorktreeSwitcherOpen() bool {
	return app.wherePopoverOpen.Peek()
}

// IsWherePopoverOpen reports whether the Place / Work-in / Branch popover is open.
func (app *App) IsWherePopoverOpen() bool {
	return app.wherePopoverOpen.Peek()
}

// IsComposerAutocompleteOpen reports whether the inline @file or /command autocomplete popover is open.
func (app *App) IsComposerAutocompleteOpen() bool { return app.isComposerAutocompleteOpen() }

// ComposerAutocompleteKind returns the active autocomplete mode ("file", "command", or "").
func (app *App) ComposerAutocompleteKind() string {
	if !app.isComposerAutocompleteOpen() {
		return ""
	}
	switch app.composerACKind {
	case composerACFiles:
		return "file"
	case composerACCommands:
		return "command"
	default:
		return ""
	}
}

// ComposerAutocompleteCount returns the number of currently visible autocomplete candidates.
func (app *App) ComposerAutocompleteCount() int {
	if !app.isComposerAutocompleteOpen() {
		return 0
	}
	return len(app.composerACItems)
}

// ActiveThreadSharedWorktreeCount returns how many threads share the active thread's checkout.
func (app *App) ActiveThreadSharedWorktreeCount() int {
	if th := app.activeThread(); th != nil {
		return th.SharedWorktreeCount
	}
	return 0
}

// IsSettingsOpen reports whether the in-place Settings view is open.
func (app *App) IsSettingsOpen() bool { return app.settingsOpen }

// SoundPlayer returns the notification sound cue player.
func (app *App) SoundPlayer() *SoundPlayer { return app.sound }

// DesktopNotifier returns the OS desktop system notification dispatcher.
func (app *App) DesktopNotifier() *DesktopNotifier { return app.desktopNotifier }

// SidebarView returns the active sidebar classification mode
// ("projects", "attention", "status", "harness", or "recent").
func (app *App) SidebarView() string { return app.sidebarView }

// SidebarSort returns the active global sidebar sort order ("updated", "created", or "manual").
func (app *App) SidebarSort() string { return app.sidebarSort }

// SidebarHostFilter returns the active top-level host scope filter ID ("" = All Hosts).
func (app *App) SidebarHostFilter() string { return app.effectiveSidebarHostFilter() }

// SetSidebarHostFilter selects a top-level host scope ("" = All Hosts) and refreshes the sidebar.
func (app *App) SetSidebarHostFilter(hostID string) {
	norm := client.NormalizeSidebarHostFilter(hostID, app.sidebarHostScopeEntries())
	app.sidebarHostFilter = norm
	app.rebuildFlatThreads()
	app.notifySidebar()
	app.notifyShell()
}

// OpenProjectTargetHostID returns the currently selected target host ID in the Open Project modal.
func (app *App) OpenProjectTargetHostID() string { return app.openProjTargetHostID }

// IsSidebarGroupMenuOpen reports whether the sidebar classification & sort popover is open.
func (app *App) IsSidebarGroupMenuOpen() bool {
	return app.sidebarGroupMenuOpen.Peek()
}

// IsSidebarHostPanelOpen reports whether the top-level sidebar host switcher popover is open.
func (app *App) IsSidebarHostPanelOpen() bool {
	return ensureBool(&app.sidebarHostPanelOpen).Peek()
}

// InsetCards reports whether inset card framing is enabled.
func (app *App) InsetCards() bool { return app.insetCards }

// DiffOrderMode returns the active diff file ordering mode ("smart" or "alpha").
func (app *App) DiffOrderMode() string { return app.diffOrderMode }

// EnvMode returns the active workspace mode ("local" or "worktree") for new threads.
func (app *App) EnvMode() string { return normalizeEnvMode(app.envMode) }

// DefaultHarness returns the configured default harness preference ("" for auto-detect).
func (app *App) DefaultHarness() string { return app.defaultHarness }

// ActiveThreadID returns the ID of the currently selected thread (or "").
func (app *App) ActiveThreadID() string {
	if th := app.activeThread(); th != nil {
		return th.ID
	}
	return ""
}

// ActiveThreadHarness returns the harness of the currently selected thread,
// or the resolved draft harness when a project is open with no active thread.
func (app *App) ActiveThreadHarness() protocol.HarnessKind {
	if th := app.activeThread(); th != nil {
		return th.Harness
	}
	if app.activeProject() != nil {
		return app.effectiveComposerHarness()
	}
	return ""
}

// SelectedProjectID returns the ID of the currently active/selected project (or "").
func (app *App) SelectedProjectID() string {
	if pg := app.activeProject(); pg != nil {
		return pg.ID
	}
	return ""
}

// ActiveThreadModel returns the model ID of the currently selected thread,
// or the resolved draft model when a project is open with no active thread.
func (app *App) ActiveThreadModel() string {
	if th := app.activeThread(); th != nil {
		return th.ModelLabel
	}
	if app.activeProject() != nil {
		_, mod := app.resolveActiveModelInfo(nil)
		return mod.ID
	}
	return ""
}

// ActiveThreadEffort returns the active reasoning effort of the currently selected thread,
// or the resolved draft reasoning effort when a project is open with no active thread.
func (app *App) ActiveThreadEffort() string {
	if th := app.activeThread(); th != nil {
		return th.ReasoningEffort
	}
	if app.activeProject() != nil {
		_, mod := app.resolveActiveModelInfo(nil)
		return app.resolveEffectiveEffortFor(nil, mod)
	}
	return ""
}

// ActiveThreadAccessMode returns the active access mode of the currently selected thread,
// or the active draft access mode when a project is open with no active thread.
func (app *App) ActiveThreadAccessMode() protocol.AccessMode {
	if th := app.activeThread(); th != nil {
		return th.AccessMode
	}
	if app.activeProject() != nil {
		return app.effectiveDraftAccessMode()
	}
	return ""
}

// StarredModels returns the ordered list of starred `harness:model` keys.
func (app *App) StarredModels() []string {
	if len(app.starredOrder) == 0 {
		return nil
	}
	out := make([]string, len(app.starredOrder))
	copy(out, app.starredOrder)
	return out
}

// ActiveThreadWorktreeID returns the worktree ID of the currently selected thread.
func (app *App) ActiveThreadWorktreeID() string {
	if th := app.activeThread(); th != nil {
		return th.WorktreeID
	}
	return ""
}

// DraftWorktreeID returns the selected draft worktree ID before a session is created.
func (app *App) DraftWorktreeID() string { return app.draftWorktreeID }

// DraftWorktreeBranch returns the selected draft worktree branch before a session is created.
func (app *App) DraftWorktreeBranch() string { return app.draftWorktreeBranch }

// DraftCreateWorktree reports whether the next draft session is set to create an isolated worktree.
func (app *App) DraftCreateWorktree() bool { return app.draftCreateWorktree }

// FlatThreadIDs returns the ordered thread IDs matching sidebar display & j/k navigation.
func (app *App) FlatThreadIDs() []string {
	ids := make([]string, len(app.flatThreads))
	for i, th := range app.flatThreads {
		ids[i] = th.ID
	}
	return ids
}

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

// RightPanelOpen reports whether the right review panel is currently open.
func (app *App) RightPanelOpen() bool { return app.rightPanelOpen }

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

// ComposerDraft returns the current prompt buffer text.
func (app *App) ComposerDraft() string { return app.composerDraft }

// ComposerCursor returns the current byte cursor offset in the modal composer buffer.
func (app *App) ComposerCursor() int {
	if app.composerCtrl != nil && app.composerCtrl.buf != nil {
		return app.composerCtrl.buf.Cursor()
	}
	return 0
}

// FocusedMessageIndex returns the currently focused Timeline message index.
func (app *App) FocusedMessageIndex() int { return app.focusedMsgIdx }

// TimelineScrollY returns the current vertical scroll offset of the Chat Timeline.
func (app *App) TimelineScrollY() float32 { return app.timelineScroll.Y() }

// ActiveDiffFileIndex returns the selected right-panel diff file index.
func (app *App) ActiveDiffFileIndex() int { return app.activeFileIdx }

// ActiveDiffHunkIndex returns the active hunk index in the diff viewer.
func (app *App) ActiveDiffHunkIndex() int { return app.currentDiffHunkIndex() }

// RightPanelTab returns the active right-panel tab index (0=Diff, 1=Files, 2=Plan).
func (app *App) RightPanelTab() int { return app.rightTab }

// EffectivePendingDisplay returns the active pending key/count/operator display string
// across both the root vim.Engine and the active modal Buffer (Composer or Timeline Visual).
func (app *App) EffectivePendingDisplay() string {
	engBadge := formatPendingStatusBadge(app.vim.PendingCount(), app.vim.PendingSeq())
	var bufBadge string
	if app.timelineVisualMsgIdx >= 0 && app.timelineVisualCtrl != nil && app.timelineVisualCtrl.buf != nil {
		bufBadge = app.timelineVisualCtrl.buf.PendingDisplay()
	} else if app.vim.Context() == vim.CtxComposer && app.vim.Mode() != vim.ModeInsert && app.composerCtrl != nil && app.composerCtrl.buf != nil {
		bufBadge = app.composerCtrl.buf.PendingDisplay()
	}
	if engBadge != "" && bufBadge != "" {
		return engBadge + bufBadge
	}
	if bufBadge != "" {
		return bufBadge
	}
	return engBadge
}

// IsTimelineVisualActive reports whether in-place message Visual selection is active.
func (app *App) IsTimelineVisualActive() bool { return app.timelineVisualMsgIdx >= 0 }

// IsTimelineSearchOpen reports whether the Timeline / or ? search bar is open.
func (app *App) IsTimelineSearchOpen() bool { return app.timelineSearchOpen }

// SetPTYRawSinkForTest installs an optional raw byte sink for deterministic PTY passthrough tests.
func (app *App) SetPTYRawSinkForTest(fn func([]byte)) { app.ptyRawSink = fn }

// FlushVimTimeoutForTest advances pending multi-key timeout disambiguation to now.
func (app *App) FlushVimTimeoutForTest(now time.Time) { app.flushExpiredVimTimeout(now) }

// FlushPTYTimeoutForTest advances pending PTY escape-prefix passthrough to now on the caller goroutine.
func (app *App) FlushPTYTimeoutForTest(now time.Time) { app.flushExpiredPTYPrefix(now) }

func (app *App) rawCurrentTheme() ThemeSpec {
	return app.themes[app.themeIdx%len(app.themes)]
}

func (app *App) currentTheme() ThemeSpec {
	idx := app.themeIdx % len(app.themes)
	if len(app.renderThemes) == len(app.themes) {
		return app.renderThemes[idx]
	}
	return prepareRenderTheme(app.themes[idx])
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
	if app.draftProjectMode {
		return nil
	}
	if app.viewingArchivedThread != nil {
		return app.viewingArchivedThread
	}
	if app.viewingEphemeralThread != nil {
		return app.viewingEphemeralThread
	}
	if len(app.flatThreads) == 0 {
		return nil
	}
	idx := max(0, min(app.activeIdx, len(app.flatThreads)-1))
	return app.flatThreads[idx]
}

func (app *App) currentActiveThreadID() string {
	if th := app.activeThread(); th != nil {
		return th.ID
	}
	return ""
}

func (app *App) syncActiveThreadIDSig() {
	if app == nil {
		return
	}
	id := app.currentActiveThreadID()
	sig := ensureString(&app.activeThreadIDSig)
	if sig.Peek() != id {
		sig.Set(id)
	}
}

func (app *App) threadByID(threadID string) *threadItem {
	if threadID == "" {
		return nil
	}
	if app.viewingArchivedThread != nil && app.viewingArchivedThread.ID == threadID {
		return app.viewingArchivedThread
	}
	if app.viewingEphemeralThread != nil && app.viewingEphemeralThread.ID == threadID {
		return app.viewingEphemeralThread
	}
	for _, th := range app.flatThreads {
		if th != nil && th.ID == threadID {
			return th
		}
	}
	for _, pg := range app.projects {
		if pg == nil {
			continue
		}
		for _, th := range pg.Threads {
			if th != nil && th.ID == threadID {
				return th
			}
		}
	}
	if app.ephemeralThreads != nil {
		if eph, ok := app.ephemeralThreads[threadID]; ok && eph != nil {
			return eph
		}
	}
	return nil
}

func (app *App) activeProject() *projectGroup {
	if len(app.projects) == 0 {
		return nil
	}
	if th := app.activeThread(); th != nil {
		for _, pg := range app.projects {
			if pg.ID == th.ProjectID {
				return pg
			}
		}
	}
	if app.selectedProjectID != "" {
		for i, pg := range app.projects {
			if pg.ID == app.selectedProjectID {
				app.selectedProjIdx = i
				return pg
			}
		}
	}
	idx := max(0, min(app.selectedProjIdx, len(app.projects)-1))
	return app.projects[idx]
}

func (app *App) selectProject(projIdx int) {
	if len(app.projects) == 0 {
		return
	}
	projIdx = max(0, min(projIdx, len(app.projects)-1))
	pg := app.projects[projIdx]
	if len(pg.Threads) == 0 {
		app.openDraftProjectMode(projIdx)
		return
	}
	if app.sessionCreateInFlight {
		app.sessionCreateUserNavigatedAway = true
	}
	if app.awaitingNewThreadID != "" {
		app.awaitingNewThreadID = ""
		app.awaitingNewThreadUntil = time.Time{}
	}
	if app.collapsedProjects != nil {
		app.collapsedProjects[pg.ID] = false
	}
	app.sidebarGroupMenuOpen.Set(false)
	ensureBool(&app.sidebarHostPanelOpen).Set(false)
	app.resetNewThreadProjectPickerForDismiss()
	app.rebuildFlatThreads()
	sorted := app.sortedThreadsForProject(pg)
	var target *threadItem
	if len(sorted) > 0 {
		target = sorted[0]
	} else {
		target = pg.Threads[0]
	}
	app.selectActiveThread(target)
	app.selectedProjIdx = projIdx
	app.selectedProjectID = pg.ID
}

func (app *App) effectiveDraftAccessMode() protocol.AccessMode {
	switch app.draftAccessMode {
	case protocol.AccessAsk, protocol.AccessAutoEdit, protocol.AccessFullAuto, protocol.AccessPlan:
		return app.draftAccessMode
	default:
		return protocol.AccessFullAuto
	}
}

func (app *App) rebuildFlatThreads() {
	app.flatThreads = app.flatThreads[:0]
	q := strings.ToLower(strings.TrimSpace(app.sidebarQuery.Peek()))
	mode := client.NormalizeSidebarGroupMode(app.sidebarView)
	sortOrder := client.NormalizeSidebarSortOrder(app.sidebarSort)
	hostEntries := app.sidebarHostScopeEntries()
	effHostFilter := client.NormalizeSidebarHostFilter(app.sidebarHostFilter, hostEntries)
	matchesHost := func(hostID string) bool {
		if effHostFilter == "" {
			return true
		}
		return normalizeSidebarHostID(hostID) == effHostFilter
	}

	matchesQuery := func(pg *projectGroup, th *threadItem) bool {
		if q == "" {
			return true
		}
		if strings.Contains(strings.ToLower(th.Title), q) ||
			strings.Contains(strings.ToLower(pg.Name), q) {
			return true
		}
		if pg == nil || pg.IsGit() {
			return strings.Contains(strings.ToLower(th.SourceBranch()), q)
		}
		return false
	}

	var matched []*threadItem
	for _, pg := range app.projects {
		if pg == nil || !matchesHost(pg.HostID) {
			continue
		}
		for _, th := range pg.Threads {
			if th == nil || th.Ephemeral {
				continue
			}
			if matchesQuery(pg, th) {
				matched = append(matched, th)
			}
		}
	}

	switch mode {
	case client.SidebarGroupProjects:
		pinnedGrp, _ := app.buildPinnedGroup(matched, sortOrder)
		if pinnedGrp != nil && (q != "" || !app.collapsedGroups[client.SidebarGroupKindPinned]) {
			app.flatThreads = append(app.flatThreads, pinnedGrp.Threads...)
		}
		seenProj := make(map[string]bool, len(app.projects))
		appendProjectThreads := func(pg *projectGroup) {
			if pg == nil {
				return
			}
			if pg.ID != "" {
				if seenProj[pg.ID] {
					return
				}
				seenProj[pg.ID] = true
			}
			if q == "" && app.collapsedProjects[pg.ID] {
				return
			}
			projMatched := make([]*threadItem, 0, len(pg.Threads))
			for _, th := range pg.Threads {
				if th == nil || th.Pinned || th.Ephemeral {
					continue
				}
				if matchesQuery(pg, th) {
					projMatched = append(projMatched, th)
				}
			}
			sortThreadsByOrder(projMatched, sortOrder)
			projMatched = orderThreadsWithChildren(projMatched)
			app.flatThreads = append(app.flatThreads, projMatched...)
		}
		orderedProjects := app.orderedProjectsForSidebar(sortOrder)
		if len(hostEntries) >= 2 && effHostFilter == "" {
			for _, entry := range hostEntries {
				if q == "" && app.collapsedGroups["host:"+entry.HostID] {
					continue
				}
				for _, pg := range orderedProjects {
					if pg == nil || normalizeSidebarHostID(pg.HostID) != entry.HostID {
						continue
					}
					appendProjectThreads(pg)
				}
			}
		} else {
			for _, pg := range orderedProjects {
				if pg == nil || !matchesHost(pg.HostID) {
					continue
				}
				appendProjectThreads(pg)
			}
		}

	case client.SidebarGroupAttention:
		var pinned, needsYou, working, ready []*threadItem
		for _, th := range matched {
			rollup := app.parentSubagentRollup(th)
			switch {
			case th.Pinned:
				pinned = append(pinned, th)
			case th.NeedsAttention() || rollup.WaitingApproval:
				needsYou = append(needsYou, th)
			case app.isThreadRunning(th) || rollup.Count > 0:
				working = append(working, th)
			default:
				ready = append(ready, th)
			}
		}
		sortThreadsByOrder(pinned, sortOrder)
		sortThreadsByWaitingSinceAsc(app, needsYou)
		sortThreadsByWorkingSinceAsc(app, working)
		sortThreadsByOrder(ready, sortOrder)
		pinned = orderThreadsWithChildren(pinned)
		needsYou = orderThreadsWithChildren(needsYou)
		working = orderThreadsWithChildren(working)
		ready = orderThreadsWithChildren(ready)
		app.flatThreads = append(app.flatThreads, pinned...)
		app.flatThreads = append(app.flatThreads, needsYou...)
		app.flatThreads = append(app.flatThreads, working...)
		app.flatThreads = append(app.flatThreads, ready...)

	case client.SidebarGroupStatus:
		for _, g := range app.buildStatusGroups(matched, sortOrder) {
			if q == "" && app.collapsedGroups[g.CollapseKey] {
				continue
			}
			app.flatThreads = append(app.flatThreads, g.Threads...)
		}

	case client.SidebarGroupHarness:
		for _, g := range app.buildHarnessGroups(matched, sortOrder) {
			if q == "" && app.collapsedGroups[g.CollapseKey] {
				continue
			}
			app.flatThreads = append(app.flatThreads, g.Threads...)
		}

	case client.SidebarGroupRecent:
		sortThreadsByOrder(matched, sortOrder)
		matched = orderThreadsWithChildren(matched)
		app.flatThreads = append(app.flatThreads, matched...)
	}

	if app.activeThreadID != "" {
		for i, th := range app.flatThreads {
			if th.ID == app.activeThreadID {
				app.activeIdx = i
				return
			}
		}
		if !app.hasThreadInProjects(app.activeThreadID) {
			app.activeIdx = 0
			return
		}
	}
	if app.activeIdx >= len(app.flatThreads) {
		app.activeIdx = max(0, len(app.flatThreads)-1)
	}
}

func (app *App) hasThreadInProjects(threadID string) bool {
	for _, pg := range app.projects {
		for _, th := range pg.Threads {
			if th.ID == threadID {
				return true
			}
		}
	}
	return false
}

const maxSidebarShortcutSlots = 9

// sidebarShortcutThreads returns up to 9 currently visible sidebar threads in
// exact top-to-bottom visual display order across all 6 sidebar grouping modes.
// Both Ctrl+1..9 / Cmd+1..9 execution and the sidebar 1-9 keycap badges derive
// from this single helper so displayed numbers and shortcut targets never drift.
func (app *App) sidebarShortcutThreads() []*threadItem {
	if len(app.flatThreads) == 0 {
		return nil
	}
	hasQuery := strings.TrimSpace(app.sidebarQuery.Peek()) != ""
	mode := client.NormalizeSidebarGroupMode(app.sidebarView)

	ordered := app.flatThreads
	if mode == client.SidebarGroupAttention && !hasQuery {
		working, main, settled := classifySidebarThreads(app, app.flatThreads)
		ordered = make([]*threadItem, 0, len(main)+len(working)+len(settled))
		ordered = append(ordered, main...)
		if app.sidebarWorkingExpanded == nil || app.sidebarWorkingExpanded.Peek() {
			ordered = append(ordered, working...)
		}
		if app.sidebarSettledExpanded != nil && app.sidebarSettledExpanded.Peek() {
			ordered = append(ordered, settled...)
		}
	}
	if len(ordered) > maxSidebarShortcutSlots {
		ordered = ordered[:maxSidebarShortcutSlots]
	}
	out := make([]*threadItem, len(ordered))
	copy(out, ordered)
	return out
}

func (app *App) sidebarShortcutSlotMap() map[string]int {
	threads := app.sidebarShortcutThreads()
	if len(threads) == 0 {
		return nil
	}
	slots := make(map[string]int, len(threads))
	for i, th := range threads {
		if th == nil || th.ID == "" {
			continue
		}
		slots[th.ID] = i + 1
	}
	return slots
}

func (app *App) sessionSlotShortcutHint(slot int) (string, bool) {
	actionID := vim.ActionSessionSelectForSlot(slot)
	if actionID == "" || app.vim == nil {
		return "", false
	}
	seqs := app.vim.BindingsForAction(actionID)
	if len(seqs) == 0 {
		return "", false
	}
	return formatChordKeycap(seqs[0], runtime.GOOS), true
}

func (app *App) selectThreadByShortcutSlot(slot int) bool {
	if app.isStrictModalOpen() {
		return false
	}
	if slot < 1 || slot > maxSidebarShortcutSlots {
		return false
	}
	threads := app.sidebarShortcutThreads()
	if slot > len(threads) {
		return false
	}
	th := threads[slot-1]
	if th == nil {
		return false
	}
	if app.vim != nil && app.vimEnabled && app.vim.Mode() == vim.ModePicker {
		app.returnToNormalFocus(vim.CtxTimeline)
	}
	app.selectActiveThread(th)
	return true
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
	app.diffState.RenderAnnotation = func(a editor.DiffAnnotation) {
		noteID, ok := a.Key.(int)
		if !ok {
			return
		}
		app.renderDiffNoteCard(noteID)
	}
	app.diffState.RenderHunkActions = func(bar ui.Element, a *editor.DiffHunkActions) {
		c := ui.Current()
		bar.Style(
			style.Direction(style.Horizontal),
			style.Dynamic(func() style.Attr {
				return style.Gap(c.Theme().Space(1))
			}),
		)
		bar.Children(func() {
			ui.Button(func() string {
				app.shellRev.Get()
				return app.msgs().DiffRevertHunk()
			}).Key(fmt.Sprintf("hunk-revert-%d", a.Index)).Style(style.Padding(1, 6)).
				OnClick(func() {
					app.revertDiffHunk(a.Index)
				})
			ui.Button(func() string {
				app.shellRev.Get()
				return app.msgs().DiffKeepHunk()
			}).Key(fmt.Sprintf("hunk-keep-%d", a.Index)).Style(style.Padding(1, 6)).
				OnClick(func() {
					app.applyDiffHunk(a.Index)
				})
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
	if !app.activeProjectIsGit() {
		return
	}
	app.ensureActiveDiffPatchParsedOnly()
	if len(app.parsedPatches) == 0 {
		return
	}
	idx = max(0, min(idx, len(app.parsedPatches)-1))
	app.activeFileIdx = idx
	app.activeHunkIdx = 0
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
	app.notifyDiff()
}

func (app *App) syncDiffAnnotations() {
	if app.diffState == nil {
		return
	}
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
	app.diffState.Refresh()
}

func (app *App) addInlineNote(side editor.DiffSide, line int) {
	if !app.activeProjectIsGit() {
		return
	}
	noteID := app.nextNoteID
	initialText := app.msgs().DiffDefaultNoteTemplate(line + 1)
	app.diffNotes = append(app.diffNotes, diffNote{
		ID:      noteID,
		FileIdx: app.activeFileIdx,
		Side:    side,
		Line:    max(0, line),
		Text:    initialText,
	})
	app.diffNoteDraft(noteID, initialText).Set(initialText)
	app.nextNoteID++
	app.cancelComposerFocusPending()
	app.pendingFocusNoteID = noteID
	app.vim.SetMode(vim.ModeDiffNote)
	app.vim.SetContext(vim.CtxDiff)
	app.syncDiffAnnotations()
	app.notifyDiff()
	app.notifyVim()
}

func (app *App) sendAllDiffNotes() {
	if !app.activeProjectIsGit() {
		return
	}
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
		app.scrollTimelineToLatestOnSend()
		app.notifyDiff()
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
	if th != nil && th.Archived {
		th = app.reactivateViewingArchivedThreadOffline(th)
	}
	for _, n := range notes {
		app.sendAnnotationToAgent(n)
	}
	app.scrollTimelineToLatestOnSend()
}

func (app *App) applyDiffHunk(hunkIdx int) {
	if !app.activeProjectIsGit() {
		return
	}
	app.handleDiffHunkAction(hunkIdx, false)
}

func (app *App) revertDiffHunk(hunkIdx int) {
	if !app.activeProjectIsGit() {
		return
	}
	app.handleDiffHunkAction(hunkIdx, true)
}

func (app *App) handleDiffHunkAction(hunkIdx int, revert bool) {
	if !app.activeProjectIsGit() {
		return
	}
	if app.diffState == nil {
		return
	}
	app.ensureActiveDiffPatchParsedOnly()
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
	if total := len(app.diffState.Hunks()); total == 0 {
		app.activeHunkIdx = 0
	} else if app.activeHunkIdx >= total {
		app.activeHunkIdx = total - 1
	} else if app.activeHunkIdx < 0 {
		app.activeHunkIdx = 0
	}
	app.notifyDiff()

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

func (app *App) activeWorkspaceKind() protocol.WorkspaceKind {
	if th := app.activeThread(); th != nil {
		if pg := app.projectByID(th.ProjectID); pg != nil {
			return pg.EffectiveWorkspaceKind()
		}
	}
	if pg := app.activeProject(); pg != nil {
		return pg.EffectiveWorkspaceKind()
	}
	return protocol.WorkspaceKindGit
}

func (app *App) activeProjectIsGit() bool {
	return app.activeWorkspaceKind() != protocol.WorkspaceKindFolder
}

func (app *App) projectIsGit(projectID string) bool {
	if app == nil || strings.TrimSpace(projectID) == "" {
		return true
	}
	pg := app.projectByID(projectID)
	return pg == nil || pg.IsGit()
}

func (app *App) threadIsGit(th *threadItem) bool {
	if th == nil {
		return app.activeProjectIsGit()
	}
	return app.projectIsGit(th.ProjectID)
}

func (app *App) clearDiffPanelState() bool {
	if app == nil {
		return false
	}
	changed := len(app.diffFiles) > 0 || len(app.parsedPatches) > 0 || len(app.diffNotes) > 0 || app.lastSyncedPatch != ""
	app.invalidatePendingDiffParse()
	app.lastSyncedPatch = ""
	if len(app.diffFiles) > 0 {
		app.diffFiles = nil
		app.diffFilesRev++
	} else {
		app.diffFiles = nil
	}
	app.parsedPatches = nil
	app.diffNotes = nil
	app.diffPatchParsed = true
	app.activeFileIdx = 0
	app.activeHunkIdx = 0
	if app.diffState != nil {
		app.diffState.SetPatch(editor.FilePatch{})
		app.diffState.Annotations = app.diffState.Annotations[:0]
		app.diffState.Refresh()
	}
	return changed
}

func isGitOnlyAction(actionID string) bool {
	id := strings.TrimSpace(actionID)
	if id == "" {
		return false
	}
	if strings.HasPrefix(id, "diff.") {
		return true
	}
	switch id {
	case vim.ActionRightTabDiff, vim.ActionRightTabFiles, vim.ActionToggleCommitPopover:
		return true
	}
	return false
}

func isGitOnlyPickerAction(actionID string) bool {
	id := strings.TrimSpace(actionID)
	return isGitOnlyAction(id) || id == actionSelectWorktree
}

func (app *App) applyDefaultRightTabForProject(pg *projectGroup) {
	if pg == nil || pg.ID == "" {
		return
	}
	if !pg.IsGit() {
		app.lastWorkspaceDefaultProjectID = pg.ID
		if app.rightTab == rightTabDiff || app.rightTab == rightTabFiles {
			app.rightTab = rightTabArtifacts
		}
		if app.rightPanelOpen && app.rightTab == rightTabArtifacts {
			app.ensureArtifactsLoaded(false)
		}
		return
	}
	if app.lastWorkspaceDefaultProjectID == pg.ID {
		return
	}
	app.lastWorkspaceDefaultProjectID = pg.ID
	if app.rightTab == rightTabArtifacts {
		app.rightTab = rightTabDiff
	}
}

func (app *App) orderedDiffFiles() []OrderedDiffFile {
	return OrderDiffFilesForWorkspace(app.diffFiles, app.diffOrderMode, app.activeWorkspaceKind())
}

func (app *App) moveNav(delta int) {
	switch app.vim.Context() {
	case vim.CtxDiff:
		if app.rightTab == rightTabPlan {
			maxY := max(float32(0), app.planListScroll.MaxY())
			app.planListScroll.ScrollTo(app.planListScroll.X(), max(0, min(maxY, app.planListScroll.Y()+float32(delta)*48)))
			return
		}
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
	case vim.CtxSidebar:
		if len(app.flatThreads) > 0 {
			app.activeIdx = max(0, min(len(app.flatThreads)-1, app.activeIdx+delta))
			app.selectActiveThread(app.flatThreads[app.activeIdx])
		}
	default: // CtxTimeline / CtxChat primary buffer
		prevY := app.timelineScroll.Y()
		app.timelineScrollBy(float32(delta) * 52)
		if app.timelineScroll.MaxY() <= 0 || app.timelineScroll.Y() == prevY {
			th := app.activeThread()
			if th != nil && len(th.Messages) > 0 {
				nextIdx := app.focusedMsgIdx
				if nextIdx < 0 || nextIdx >= len(th.Messages) {
					nextIdx = len(th.Messages) - 1
				}
				nextIdx = max(0, min(len(th.Messages)-1, nextIdx+delta))
				app.setFocusedMsgIdx(nextIdx)
				app.syncFocusToViewport = false
				app.timelinePinToLatest = false
				app.timelineProgrammaticScroll = true
				app.timelineScrollDetached = true
				app.timelineList.HoldPlace()
				app.timelineList.ScrollIntoView(app.focusedMsgIdx)
			}
		}
	}
}

func (app *App) jumpNavExtreme(top bool, count int) {
	switch app.vim.Context() {
	case vim.CtxDiff:
		if app.rightTab == rightTabPlan {
			if top {
				app.planListScroll.ScrollTo(app.planListScroll.X(), 0)
			} else {
				app.planListScroll.ScrollTo(app.planListScroll.X(), max(0, app.planListScroll.MaxY()))
			}
			return
		}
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
	case vim.CtxSidebar:
		if len(app.flatThreads) > 0 {
			idx := 0
			if !top {
				idx = len(app.flatThreads) - 1
			}
			if count > 0 {
				idx = max(0, min(len(app.flatThreads)-1, count-1))
			}
			app.activeIdx = idx
			app.selectActiveThread(app.flatThreads[app.activeIdx])
		}
	default: // CtxTimeline / CtxChat primary buffer
		app.syncFocusToViewport = false
		th := app.activeThread()
		if th != nil && len(th.Messages) > 0 {
			if count > 0 {
				idx := max(0, min(len(th.Messages)-1, count-1))
				app.setFocusedMsgIdx(idx)
				app.timelinePinToLatest = false
				app.timelineProgrammaticScroll = true
				app.timelineScrollDetached = true
				app.timelineList.HoldPlace()
				app.timelineList.ScrollIntoView(idx)
				return
			}
			if top {
				app.setFocusedMsgIdx(0)
				app.timelinePinToLatest = false
				app.timelineProgrammaticScroll = true
				app.timelineScrollDetached = true
				app.timelineScroll.ScrollTo(app.timelineScroll.X(), 0)
				app.timelineList.HoldPlace()
				app.timelineList.ScrollTo(0, style.Start)
			} else {
				app.setFocusedMsgIdx(len(th.Messages) - 1)
				app.timelinePinToLatest = false
				app.timelineProgrammaticScroll = true
				app.timelineScrollDetached = false
				app.timelineScroll.ScrollTo(app.timelineScroll.X(), max(0, app.timelineScroll.MaxY()))
				app.timelineList.ScrollToEnd()
			}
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
		if msg.PeerCard != nil {
			key := msg.peerFoldKey()
			if app.peerCardExpanded == nil {
				app.peerCardExpanded = make(map[string]bool)
			}
			app.peerCardExpanded[key] = !app.peerCardExpanded[key]
			app.notifyTimeline()
			return
		}
		if msg.ThoughtText != "" {
			msg.ThoughtOpen = !msg.ThoughtOpen
			if msg.MsgKey != "" {
				app.thoughtExpanded[msg.MsgKey] = msg.ThoughtOpen
			}
			app.notifyTimeline()
			return
		}
	}
	for i := len(th.Messages) - 1; i >= 0; i-- {
		if th.Messages[i].PeerCard != nil {
			key := th.Messages[i].peerFoldKey()
			if app.peerCardExpanded == nil {
				app.peerCardExpanded = make(map[string]bool)
			}
			app.peerCardExpanded[key] = !app.peerCardExpanded[key]
			app.notifyTimeline()
			return
		}
		if th.Messages[i].ThoughtText != "" {
			th.Messages[i].ThoughtOpen = !th.Messages[i].ThoughtOpen
			if th.Messages[i].MsgKey != "" {
				app.thoughtExpanded[th.Messages[i].MsgKey] = th.Messages[i].ThoughtOpen
			}
			app.notifyTimeline()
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
		return msg != nil && (msg.Activity.HasActivity() || msg.WorkLogFiles != "" || len(msg.WorkLogEntries) > 0 || len(msg.ToolCalls) > 0)
	}
	if app.focusedMsgIdx >= 0 && app.focusedMsgIdx < len(th.Messages) {
		msg := th.Messages[app.focusedMsgIdx]
		if hasWork(msg) {
			key := msg.toolFoldKey()
			app.toolsExpanded[key] = !app.toolsExpanded[key]
			app.notifyTimeline()
			return
		}
	}
	for i := len(th.Messages) - 1; i >= 0; i-- {
		if hasWork(th.Messages[i]) {
			key := th.Messages[i].toolFoldKey()
			app.toolsExpanded[key] = !app.toolsExpanded[key]
			app.notifyTimeline()
			return
		}
	}
}

func (app *App) jumpNextNeedsYou() {
	var attentionThreads []*threadItem
	for _, th := range app.flatThreads {
		if app.threadNeedsAttention(th) {
			attentionThreads = append(attentionThreads, th)
		}
	}
	if len(attentionThreads) == 0 {
		app.showToastSuccess(app.msgs().SidebarAllClear())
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
	app.notifyShell()
	app.notifyDiff()
	app.notifyPlan()
}

func (app *App) cancelPlanEditMode() {
	if app.isActivePlanSaving() {
		return
	}
	app.planSteps = append([]protocol.PlanStep(nil), app.planEditBackup...)
	app.planDirty = app.planEditOrigDirty
	app.planEditBackup = nil
	app.planEditOrigDirty = false
	app.planNewStepDraft.Set("")
	app.planEditMode = false
	app.planInputWasFocused = false
	clear(app.planStepHandles)
	clear(app.planStepDrafts)
	if app.vim.Mode() == vim.ModeInsert && app.vim.Context() != vim.CtxComposer {
		app.returnToNormalFocus(vim.CtxDiff)
	}
	app.notifyPlan()
}

func (app *App) deletePlanStep(idx int) {
	if idx < 0 || idx >= len(app.planSteps) || app.isActivePlanSaving() {
		return
	}
	app.planSteps = append(app.planSteps[:idx], app.planSteps[idx+1:]...)
	app.planDirty = true
	nextHandles := make(map[int]ui.Element, len(app.planSteps))
	for k, h := range app.planStepHandles {
		if k < idx {
			nextHandles[k] = h
		} else if k > idx {
			nextHandles[k-1] = h
		}
	}
	app.planStepHandles = nextHandles
	clear(app.planStepDrafts)
	app.notifyPlan()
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
	app.notifyPlan()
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
		app.scrollTimelineToLatestOnSend()
		app.notifyPlan()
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

	if th.Archived {
		th = app.reactivateViewingArchivedThreadOffline(th)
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
	app.scrollTimelineToLatestOnSend()
	app.planDirty = false
	app.planEditMode = false
	app.planEditBackup = nil
	app.planEditOrigDirty = false
	app.planInputWasFocused = false
	app.showToastSuccess(app.msgs().PlanRevisedToast())
	app.returnToNormalFocus(vim.CtxDiff)
	app.notifyPlan()
	app.notifyTimelineList()
	app.notifyTimeline()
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
		app.enterComposerInsert("i")
		return nil
	})

	reg.Register(vim.ActionBufInsertAfter, "Enter INSERT mode after cursor in composer", func(map[string]string) error {
		app.enterComposerInsert("a")
		return nil
	})

	reg.Register(vim.ActionBufInsertLineStart, "Enter INSERT mode at line start in composer", func(map[string]string) error {
		app.enterComposerInsert("I")
		return nil
	})

	reg.Register(vim.ActionBufInsertLineEnd, "Enter INSERT mode at line end in composer", func(map[string]string) error {
		app.enterComposerInsert("A")
		return nil
	})

	reg.Register(vim.ActionBufOpenBelow, "Open new line below in composer INSERT mode", func(map[string]string) error {
		app.enterComposerInsert("o")
		return nil
	})

	reg.Register(vim.ActionBufOpenAbove, "Open new line above in composer INSERT mode", func(map[string]string) error {
		app.enterComposerInsert("O")
		return nil
	})

	reg.Register(vim.ActionModeNormal, "Return to NORMAL modal state", func(map[string]string) error {
		if app.vim.Context() == vim.CtxComposer {
			app.dismissAllTransientOverlays(true)
			app.enterComposerNormal()
			return nil
		}
		if app.timelineVisualMsgIdx >= 0 {
			app.timelineCancelVisual()
			return nil
		}
		ctx := vim.CtxTimeline
		switch app.vim.Context() {
		case vim.CtxSidebar, vim.CtxDiff, vim.CtxApproval, vim.CtxTimeline:
			ctx = app.vim.Context()
		}
		if (ctx == vim.CtxTimeline || ctx == vim.CtxChat) && app.timelineSearchConfirmed != "" {
			app.timelineSearchConfirmed = ""
			ensureString(&app.timelineSearchQuery).Set("")
			app.timelineSearchMatchIdx = 0
		}
		app.dismissAllTransientOverlays(true)
		if !app.vimEnabled && len(app.projects) > 0 {
			app.enterComposerInsert("i")
			return nil
		}
		app.returnToNormalFocus(ctx)
		return nil
	})

	reg.Register(vim.ActionModeTerminal, "Focus PTY terminal drawer", func(map[string]string) error {
		app.toggleTerminal(true)
		return nil
	})

	reg.Register(vim.ActionNavDown, "Scroll or select next item in active context", func(args map[string]string) error {
		app.moveNav(parseCountArg(args))
		return nil
	})

	reg.Register(vim.ActionNavUp, "Scroll or select previous item in active context", func(args map[string]string) error {
		app.moveNav(-parseCountArg(args))
		return nil
	})

	reg.Register(vim.ActionNavDownFast, "Fast scroll or jump 5 items down", func(args map[string]string) error {
		app.moveNav(5 * parseCountArg(args))
		return nil
	})

	reg.Register(vim.ActionNavUpFast, "Fast scroll or jump 5 items up", func(args map[string]string) error {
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

	reg.Register(vim.ActionNavTop, "Jump to top of buffer or pane", func(args map[string]string) error {
		c := 0
		if args != nil && args["count"] != "" {
			if parsed, err := strconv.Atoi(args["count"]); err == nil && parsed > 1 {
				c = parsed
			}
		}
		app.jumpNavExtreme(true, c)
		return nil
	})

	reg.Register(vim.ActionNavBottom, "Jump to bottom of buffer or pane", func(args map[string]string) error {
		c := 0
		if args != nil && args["count"] != "" {
			if parsed, err := strconv.Atoi(args["count"]); err == nil && parsed > 1 {
				c = parsed
			}
		}
		app.jumpNavExtreme(false, c)
		return nil
	})

	reg.Register(vim.ActionNavLeft, "Collapse sidebar fold or step previous right tab", func(map[string]string) error {
		switch app.vim.Context() {
		case vim.CtxSidebar:
			idx := app.activeProjectIndex()
			if idx >= 0 && idx < len(app.projects) && !app.collapsedProjects[app.projects[idx].ID] {
				app.toggleActiveProjectFold()
			}
		case vim.CtxDiff:
			app.stepRightTab(-1)
		}
		return nil
	})

	reg.Register(vim.ActionNavRight, "Expand sidebar fold/open thread or step next right tab", func(map[string]string) error {
		switch app.vim.Context() {
		case vim.CtxSidebar:
			idx := app.activeProjectIndex()
			if idx >= 0 && idx < len(app.projects) && app.collapsedProjects[app.projects[idx].ID] {
				app.toggleActiveProjectFold()
			} else {
				app.returnToNormalFocus(vim.CtxTimeline)
			}
		case vim.CtxDiff:
			app.stepRightTab(1)
		}
		return nil
	})

	reg.Register(vim.ActionPaneLeft, "Move focus to left split pane", func(map[string]string) error {
		if app.vim.Context() == vim.CtxDiff {
			app.returnToNormalFocus(vim.CtxTimeline)
			return nil
		}
		app.sidebarOpen = true
		app.notifyShell()
		app.returnToNormalFocus(vim.CtxSidebar)
		return nil
	})

	reg.Register(vim.ActionPaneRight, "Move focus to right split pane", func(map[string]string) error {
		if app.vim.Context() == vim.CtxSidebar {
			app.returnToNormalFocus(vim.CtxTimeline)
			return nil
		}
		app.rightPanelOpen = true
		app.notifyShell()
		app.returnToNormalFocus(vim.CtxDiff)
		return nil
	})

	reg.Register(vim.ActionPaneDown, "Move focus to lower split pane (Composer -> Terminal)", func(map[string]string) error {
		switch app.vim.Context() {
		case vim.CtxComposer:
			app.toggleTerminal(true)
		default:
			app.focusComposerNormal()
		}
		return nil
	})

	reg.Register(vim.ActionPaneUp, "Move focus to upper split pane (Terminal -> Composer -> Timeline)", func(map[string]string) error {
		switch app.vim.Context() {
		case vim.CtxPTY:
			app.focusComposerNormal()
		default:
			app.returnToNormalFocus(vim.CtxTimeline)
		}
		return nil
	})

	reg.Register(vim.ActionPaneTimeline, "Focus primary Chat Timeline buffer", func(map[string]string) error {
		app.returnToNormalFocus(vim.CtxTimeline)
		return nil
	})

	reg.Register(vim.ActionPaneComposer, "Focus ChatComposer in NORMAL mode", func(map[string]string) error {
		app.focusComposerNormal()
		return nil
	})

	reg.Register(vim.ActionPaneCycle, "Cycle focus across visible workspace panes", func(map[string]string) error {
		var order []vim.Context
		if app.sidebarOpen {
			order = append(order, vim.CtxSidebar)
		}
		order = append(order, vim.CtxTimeline, vim.CtxComposer)
		if app.rightPanelOpen {
			order = append(order, vim.CtxDiff)
		}
		if app.terminalOpen {
			order = append(order, vim.CtxPTY)
		}
		cur := normalizeWorkspacePaneContext(app.vim.Context())
		idx := 0
		for i, c := range order {
			if c == cur {
				idx = (i + 1) % len(order)
				break
			}
		}
		app.focusPaneContext(order[idx])
		return nil
	})

	reg.Register(vim.ActionPanePrev, "Focus previously active workspace pane", func(map[string]string) error {
		target := app.prevPaneCtx
		if target == "" {
			target = vim.CtxTimeline
		}
		app.focusPaneContext(target)
		return nil
	})

	reg.Register(vim.ActionToggleSidebar, "Toggle collapsible sidebar", func(map[string]string) error {
		app.sidebarOpen = !app.sidebarOpen
		app.notifyShell()
		if !app.sidebarOpen && app.vim.Context() == vim.CtxSidebar {
			app.returnToNormalFocus(vim.CtxTimeline)
		} else {
			app.restoreFocusAfterWorkspaceSplitToggle()
		}
		return nil
	})

	reg.Register(vim.ActionToggleRightPanel, "Toggle right review drawer", func(map[string]string) error {
		app.rightPanelOpen = !app.rightPanelOpen
		if app.rightPanelOpen {
			if !app.activeProjectIsGit() {
				if app.rightTab == rightTabDiff || app.rightTab == rightTabFiles {
					app.rightTab = rightTabArtifacts
				}
				if app.rightTab == rightTabArtifacts {
					app.ensureArtifactsLoaded(false)
				}
			} else if app.rightTab == rightTabDiff {
				app.ensureActiveDiffPatchParsed()
			}
		}
		app.notifyShell()
		if !app.rightPanelOpen && app.vim.Context() == vim.CtxDiff {
			app.returnToNormalFocus(vim.CtxTimeline)
		} else {
			app.restoreFocusAfterWorkspaceSplitToggle()
		}
		return nil
	})

	reg.Register(vim.ActionToggleTerminal, "Toggle bottom PTY drawer", func(map[string]string) error {
		app.toggleTerminal(!app.terminalOpen)
		return nil
	})

	reg.Register(vim.ActionPTYLeave, "Leave PTY focus back to Timeline NORMAL mode", func(map[string]string) error {
		app.returnToNormalFocus(vim.CtxTimeline)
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
		app.insertComposerNewline()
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

	reg.Register(vim.ActionCompletionNext, "Next completion item", func(map[string]string) error {
		if app.isComposerAutocompleteOpen() && len(app.composerACItems) > 0 {
			app.moveComposerACSelection(1)
		}
		return nil
	})

	reg.Register(vim.ActionCompletionPrev, "Previous completion item", func(map[string]string) error {
		if app.isComposerAutocompleteOpen() && len(app.composerACItems) > 0 {
			app.moveComposerACSelection(-1)
		}
		return nil
	})

	reg.Register(vim.ActionCompletionAccept, "Accept completion item", func(map[string]string) error {
		if app.isComposerAutocompleteOpen() && len(app.composerACItems) > 0 {
			app.acceptComposerAutocomplete(app.composerACIdx)
		}
		return nil
	})

	reg.Register(vim.ActionCompletionDismiss, "Dismiss completion menu", func(map[string]string) error {
		if app.isComposerAutocompleteOpen() {
			app.dismissComposerAutocomplete()
		}
		return nil
	})

	reg.Register(vim.ActionSidebarViewAttention, "Switch sidebar to Attention view", func(map[string]string) error {
		app.setSidebarViewPreference(string(client.SidebarGroupAttention))
		return nil
	})

	reg.Register(vim.ActionSidebarViewProjects, "Switch sidebar to Projects view", func(map[string]string) error {
		app.setSidebarViewPreference(string(client.SidebarGroupProjects))
		return nil
	})

	reg.Register(vim.ActionSidebarViewStatus, "Switch sidebar to Status view", func(map[string]string) error {
		app.setSidebarViewPreference(string(client.SidebarGroupStatus))
		return nil
	})

	reg.Register(vim.ActionSidebarViewHost, "Switch sidebar to Host view", func(map[string]string) error {
		app.sidebarHostFilter = ""
		app.setSidebarViewPreference(string(client.SidebarGroupProjects))
		app.notifyShell()
		return nil
	})

	reg.Register(vim.ActionSidebarViewHarness, "Switch sidebar to Harness view", func(map[string]string) error {
		app.setSidebarViewPreference(string(client.SidebarGroupHarness))
		return nil
	})

	reg.Register(vim.ActionSidebarViewRecent, "Switch sidebar to Recent view", func(map[string]string) error {
		app.setSidebarViewPreference(string(client.SidebarGroupRecent))
		return nil
	})

	reg.Register(vim.ActionSidebarSortUpdated, "Sort hosts, workspaces, and sessions by last updated", func(map[string]string) error {
		app.setSidebarSortPreference(string(client.SidebarSortUpdated))
		return nil
	})

	reg.Register(vim.ActionSidebarSortCreated, "Sort hosts, workspaces, and sessions by created time", func(map[string]string) error {
		app.setSidebarSortPreference(string(client.SidebarSortCreated))
		return nil
	})

	reg.Register(vim.ActionSidebarSortManual, "Sort sidebar manually (local host & drag order)", func(map[string]string) error {
		app.setSidebarSortPreference(string(client.SidebarSortManual))
		return nil
	})

	reg.Register(vim.ActionSidebarToggleGroupMenu, "Toggle sidebar classification and sort menu", func(map[string]string) error {
		app.toggleSidebarGroupMenu()
		return nil
	})

	reg.Register(vim.ActionSidebarCycleView, "Cycle sidebar classification mode", func(map[string]string) error {
		next := string(client.NextSidebarGroupMode(app.sidebarView))
		app.setSidebarViewPreference(next)
		return nil
	})

	reg.Register(vim.ActionJumpNextNeedsYou, "Jump to next thread needing attention", func(map[string]string) error {
		app.jumpNextNeedsYou()
		return nil
	})

	reg.Register(vim.ActionDiffToggleOrder, "Toggle smart/alphabetical diff order", func(map[string]string) error {
		if !app.activeProjectIsGit() {
			return nil
		}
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

	reg.Register(actionToggleDesktopNotify, "Toggle desktop system notifications", func(map[string]string) error {
		app.setDesktopNotifyEnabledPreference(!app.desktopNotifyConfig.Enabled)
		return nil
	})

	reg.Register(vim.ActionToggleIME, "Toggle per-session composer IME memory", func(map[string]string) error {
		targetID := "composer"
		if th := app.activeThread(); th != nil {
			targetID = th.ID
		}
		app.vim.SetActiveTarget(targetID)
		app.vim.ToggleSessionIME(targetID)
		app.notifyVim()
		return nil
	})

	// Timeline primary buffer actions
	reg.Register(vim.ActionTimelineToggleFold, "Toggle thought fold in active timeline message", func(map[string]string) error {
		app.toggleActiveThoughtFold()
		return nil
	})

	reg.Register(vim.ActionTimelineScrollDown, "Scroll timeline down", func(args map[string]string) error {
		app.timelineScrollBy(float32(52 * parseCountArg(args)))
		return nil
	})

	reg.Register(vim.ActionTimelineScrollUp, "Scroll timeline up", func(args map[string]string) error {
		app.timelineScrollBy(float32(-52 * parseCountArg(args)))
		return nil
	})

	reg.Register(vim.ActionTimelineHalfDown, "Scroll timeline half page down", func(args map[string]string) error {
		app.timelineScrollPage(0.5 * float32(parseCountArg(args)))
		return nil
	})

	reg.Register(vim.ActionTimelineHalfUp, "Scroll timeline half page up", func(args map[string]string) error {
		app.timelineScrollPage(-0.5 * float32(parseCountArg(args)))
		return nil
	})

	reg.Register(vim.ActionTimelinePageDown, "Scroll timeline full page down", func(args map[string]string) error {
		app.timelineScrollPage(0.9 * float32(parseCountArg(args)))
		return nil
	})

	reg.Register(vim.ActionTimelinePageUp, "Scroll timeline full page up", func(args map[string]string) error {
		app.timelineScrollPage(-0.9 * float32(parseCountArg(args)))
		return nil
	})

	reg.Register(vim.ActionTimelineCenter, "Center focused message in timeline", func(map[string]string) error {
		app.timelineAlignView("center")
		return nil
	})

	reg.Register(vim.ActionTimelineTopAlign, "Align focused message to top of timeline", func(map[string]string) error {
		app.timelineAlignView("top")
		return nil
	})

	reg.Register(vim.ActionTimelineBotAlign, "Align focused message to bottom of timeline", func(map[string]string) error {
		app.timelineAlignView("bottom")
		return nil
	})

	reg.Register(vim.ActionTimelineMsgNext, "Jump to next timeline message", func(args map[string]string) error {
		app.timelineStepMessage(parseCountArg(args))
		return nil
	})

	reg.Register(vim.ActionTimelineMsgPrev, "Jump to previous timeline message", func(args map[string]string) error {
		app.timelineStepMessage(-parseCountArg(args))
		return nil
	})

	reg.Register(vim.ActionTimelineCodeNext, "Jump to next fenced code block", func(args map[string]string) error {
		for range parseCountArg(args) {
			app.timelineStepCodeBlock(1)
		}
		return nil
	})

	reg.Register(vim.ActionTimelineCodePrev, "Jump to previous fenced code block", func(args map[string]string) error {
		for range parseCountArg(args) {
			app.timelineStepCodeBlock(-1)
		}
		return nil
	})

	reg.Register(vim.ActionTimelineYankMsg, "Yank focused message markdown to clipboard", func(map[string]string) error {
		app.timelineYankMessage()
		return nil
	})

	reg.Register(vim.ActionTimelineYankCode, "Yank focused or latest code block to clipboard", func(map[string]string) error {
		app.timelineYankCodeBlock()
		return nil
	})

	reg.Register(vim.ActionTimelineVisualChar, "Start characterwise Visual selection on focused message", func(map[string]string) error {
		app.timelineStartVisual(false)
		return nil
	})

	reg.Register(vim.ActionTimelineVisualLine, "Start linewise Visual selection on focused message", func(map[string]string) error {
		app.timelineStartVisual(true)
		return nil
	})

	reg.Register(vim.ActionSearchForward, "Search forward in timeline messages", func(map[string]string) error {
		app.openTimelineSearch(false)
		return nil
	})

	reg.Register(vim.ActionSearchBackward, "Search backward in timeline messages", func(map[string]string) error {
		app.openTimelineSearch(true)
		return nil
	})

	reg.Register(vim.ActionSearchNext, "Jump to next timeline search match", func(args map[string]string) error {
		for range parseCountArg(args) {
			app.stepTimelineSearch(false)
		}
		return nil
	})

	reg.Register(vim.ActionSearchPrev, "Jump to previous timeline search match", func(args map[string]string) error {
		for range parseCountArg(args) {
			app.stepTimelineSearch(true)
		}
		return nil
	})

	// Secondary window actions: Sidebar & Right Panel / Diff
	reg.Register(vim.ActionSidebarSearch, "Focus sidebar search input", func(map[string]string) error {
		app.focusSidebarSearch()
		return nil
	})

	reg.Register(vim.ActionSidebarRename, "Rename active session thread", func(map[string]string) error {
		app.startInlineThreadRename()
		return nil
	})

	reg.Register(vim.ActionSidebarToggleFold, "Fold or unfold active sidebar project", func(map[string]string) error {
		app.toggleActiveProjectFold()
		return nil
	})

	reg.Register(vim.ActionSessionSleep, "Put active session to sleep", func(map[string]string) error {
		app.sleepThread(app.activeThread())
		return nil
	})

	reg.Register(vim.ActionSessionToggleUnread, "Toggle session unread mark", func(map[string]string) error {
		if th := app.activeThread(); th != nil {
			app.setThreadUnread(th, !th.Unread)
		}
		return nil
	})

	reg.Register(vim.ActionSessionToggleMute, "Toggle session notification mute", func(map[string]string) error {
		if th := app.activeThread(); th != nil {
			app.setThreadMuted(th, !th.Muted)
		}
		return nil
	})

	reg.Register(vim.ActionSessionTogglePin, "Pin or unpin active thread", func(map[string]string) error {
		if th := app.activeThread(); th != nil {
			app.setThreadPinned(th, !th.Pinned)
		}
		return nil
	})

	reg.Register(vim.ActionSessionDelete, "Delete active session", func(map[string]string) error {
		app.requestDeleteThread(app.activeThread())
		return nil
	})

	reg.Register(vim.ActionRightTabNext, "Switch to next right-panel tab", func(args map[string]string) error {
		app.stepRightTab(parseCountArg(args))
		return nil
	})

	reg.Register(vim.ActionRightTabPrev, "Switch to previous right-panel tab", func(args map[string]string) error {
		app.stepRightTab(-parseCountArg(args))
		return nil
	})

	reg.Register(vim.ActionRightTabDiff, "Switch right panel to Diff tab", func(map[string]string) error {
		if !app.activeProjectIsGit() {
			return nil
		}
		app.setRightTab(rightTabDiff)
		return nil
	})

	reg.Register(vim.ActionRightTabFiles, "Switch right panel to Files tab", func(map[string]string) error {
		if !app.activeProjectIsGit() {
			return nil
		}
		app.setRightTab(rightTabFiles)
		return nil
	})

	reg.Register(vim.ActionRightTabPlan, "Switch right panel to Plan tab", func(map[string]string) error {
		app.setRightTab(rightTabPlan)
		return nil
	})

	reg.Register(vim.ActionToggleCommitPopover, "Toggle linear merge commit popover", func(map[string]string) error {
		if !app.activeProjectIsGit() {
			return nil
		}
		opening := !app.commitPopoverOpen.Peek()
		if opening {
			app.dismissAllTransientOverlays(true)
			app.commitPopoverOpen.Set(true)
			app.vim.SetMode(vim.ModeOverlay)
			app.vim.SetContext(vim.CtxOverlay)
			if app.commitStrategy == "" {
				app.commitStrategy = "squash"
			}
			if strings.TrimSpace(app.commitMsgDraft.Peek()) == "" {
				if th := app.activeThread(); th != nil && th.SourceBranch() != "" {
					scope := strings.TrimPrefix(th.SourceBranch(), "feat/")
					app.commitMsgDraft.Set(fmt.Sprintf("feat(%s): %s", scope, th.Title))
				}
			}
			app.rightPanelOpen = true
			app.rightTab = rightTabDiff
			app.ensureActiveDiffPatchParsed()
			app.notifyShell()
			app.notifyDiff()
			app.notifyVim()
			app.notifyOverlay()
		} else {
			app.commitPopoverOpen.Set(false)
			app.commitInputWasFocused = false
			app.returnFocusFromComposerPopover()
			app.notifyDiff()
			app.notifyOverlay()
		}
		return nil
	})

	reg.Register(vim.ActionDiffAddNote, "Add inline review note to active diff hunk", func(map[string]string) error {
		if !app.activeProjectIsGit() {
			return nil
		}
		app.rightPanelOpen = true
		app.rightTab = rightTabDiff
		app.ensureActiveDiffPatchParsed()
		app.notifyShell()
		app.notifyDiff()
		targetLine := 0
		if app.diffState != nil {
			if hunks := app.diffState.Hunks(); len(hunks) > 0 {
				hIdx := app.currentDiffHunkIndex()
				targetLine = max(0, hunks[hIdx].NewStart)
			}
		}
		app.addInlineNote(editor.DiffNew, targetLine)
		return nil
	})

	reg.Register(vim.ActionDiffSendAllNotes, "Send all inline diff notes to agent", func(map[string]string) error {
		if !app.activeProjectIsGit() {
			return nil
		}
		app.sendAllDiffNotes()
		return nil
	})

	reg.Register(vim.ActionDiffApplyHunk, "Keep/apply active diff hunk", func(map[string]string) error {
		if !app.activeProjectIsGit() {
			return nil
		}
		app.applyDiffHunk(app.currentDiffHunkIndex())
		return nil
	})

	reg.Register(vim.ActionDiffRevertHunk, "Revert active diff hunk", func(map[string]string) error {
		if !app.activeProjectIsGit() {
			return nil
		}
		app.revertDiffHunk(app.currentDiffHunkIndex())
		return nil
	})

	reg.Register(vim.ActionDiffHunkNext, "Jump to next diff hunk", func(args map[string]string) error {
		if !app.activeProjectIsGit() {
			return nil
		}
		app.stepDiffHunk(parseCountArg(args))
		return nil
	})

	reg.Register(vim.ActionDiffHunkPrev, "Jump to previous diff hunk", func(args map[string]string) error {
		if !app.activeProjectIsGit() {
			return nil
		}
		app.stepDiffHunk(-parseCountArg(args))
		return nil
	})

	reg.Register(vim.ActionDiffFileNext, "Select next changed file in diff panel", func(args map[string]string) error {
		if !app.activeProjectIsGit() {
			return nil
		}
		ordered := app.orderedDiffFiles()
		if len(ordered) > 0 {
			curPos := 0
			for i, item := range ordered {
				if item.OriginalIdx == app.activeFileIdx {
					curPos = i
					break
				}
			}
			nextPos := max(0, min(len(ordered)-1, curPos+parseCountArg(args)))
			app.selectDiffFile(ordered[nextPos].OriginalIdx)
		}
		return nil
	})

	reg.Register(vim.ActionDiffFilePrev, "Select previous changed file in diff panel", func(args map[string]string) error {
		if !app.activeProjectIsGit() {
			return nil
		}
		ordered := app.orderedDiffFiles()
		if len(ordered) > 0 {
			curPos := 0
			for i, item := range ordered {
				if item.OriginalIdx == app.activeFileIdx {
					curPos = i
					break
				}
			}
			nextPos := max(0, min(len(ordered)-1, curPos-parseCountArg(args)))
			app.selectDiffFile(ordered[nextPos].OriginalIdx)
		}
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

	reg.Register(vim.ActionApprovalFocus, "Focus pending approval banner", func(map[string]string) error {
		if th := app.activeThread(); th != nil && th.PendingApproval != nil {
			app.returnToNormalFocus(vim.CtxApproval)
		}
		return nil
	})

	reg.Register(vim.ActionApprovalPeekToggle, "Peek pending approvals overlay", func(map[string]string) error {
		app.TogglePeekOverlay()
		return nil
	})

	reg.Register(vim.ActionApprovalPeekNext, "Next pending approval in Peek overlay", func(map[string]string) error {
		app.StepPeekApproval(1)
		return nil
	})

	reg.Register(vim.ActionApprovalPeekPrev, "Previous pending approval in Peek overlay", func(map[string]string) error {
		app.StepPeekApproval(-1)
		return nil
	})

	reg.Register(vim.ActionApprovalPeekDefer, "Defer pending approval in Peek overlay", func(map[string]string) error {
		app.DeferPeekApproval()
		return nil
	})

	reg.Register(vim.ActionApprovalPeekJumpSession, "Open pending approval session from Peek overlay", func(map[string]string) error {
		app.JumpToPeekSession()
		return nil
	})

	reg.Register(vim.ActionCycleTheme, "Cycle built-in and custom themes", func(map[string]string) error {
		nextIdx := (app.themeIdx + 1) % len(app.themes)
		app.setThemePreference(app.themes[nextIdx].Name)
		app.syncMarkdownThemes()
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

	reg.Register(vim.ActionToggleVimMode, "Toggle Vim modal mode", func(map[string]string) error {
		next := !app.vimEnabled
		app.setVimModePreference(next)
		if next {
			app.showToastInfo(app.msgs().ToastVimModeEnabled())
		} else {
			app.showToastInfo(app.msgs().ToastVimModeDisabled())
		}
		return nil
	})

	reg.Register(vim.ActionNewThread, "Create a new thread in active project", func(map[string]string) error {
		app.createNewThread(app.activeProjectIndex())
		return nil
	})

	reg.Register(actionNewThreadProjectPicker, "Choose a project and start a new thread", func(map[string]string) error {
		app.toggleNewThreadProjectPicker()
		return nil
	})

	for slot := 1; slot <= maxSidebarShortcutSlots; slot++ {
		s := slot
		actID := vim.ActionSessionSelectForSlot(s)
		reg.Register(actID, fmt.Sprintf("Switch to session #%d", s), func(map[string]string) error {
			app.selectThreadByShortcutSlot(s)
			return nil
		})
	}

	reg.Register(actionRemoteHostsOpen, "Open Hosts & Pairing", func(map[string]string) error {
		app.openSettings(settingsPageHosts)
		return nil
	})

	reg.Register(actionProjectOpenModal, "Open project modal", func(map[string]string) error {
		app.openProjectModal(false)
		return nil
	})

	reg.Register(actionProjectMoveUp, "Move active project up", func(args map[string]string) error {
		if client.NormalizeSidebarGroupMode(app.sidebarView) != client.SidebarGroupProjects {
			return nil
		}
		projID := ""
		if args != nil {
			projID = strings.TrimSpace(args["project_id"])
		}
		if projID == "" {
			if idx := app.activeProjectIndex(); idx >= 0 && idx < len(app.projects) && app.projects[idx] != nil {
				projID = app.projects[idx].ID
			}
		}
		if projID != "" {
			app.moveProjectByDelta(projID, -1)
		}
		return nil
	})

	reg.Register(actionProjectMoveDown, "Move active project down", func(args map[string]string) error {
		if client.NormalizeSidebarGroupMode(app.sidebarView) != client.SidebarGroupProjects {
			return nil
		}
		projID := ""
		if args != nil {
			projID = strings.TrimSpace(args["project_id"])
		}
		if projID == "" {
			if idx := app.activeProjectIndex(); idx >= 0 && idx < len(app.projects) && app.projects[idx] != nil {
				projID = app.projects[idx].ID
			}
		}
		if projID != "" {
			app.moveProjectByDelta(projID, 1)
		}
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

	reg.Register(actionUsageOpen, "Open Usage & Spend", func(map[string]string) error {
		app.openSettings(settingsPageUsage)
		return nil
	})

	reg.Register(actionArchivedOpen, "Open Archived Sessions", func(map[string]string) error {
		app.openArchivedModal()
		return nil
	})

	reg.Register(actionAppCheckUpdates, "Check for Desktop Updates across all connected hosts", func(map[string]string) error {
		app.openSettings(settingsPageAbout)
		app.checkAllHostsDesktopUpdatesAsync()
		return nil
	})

	reg.Register(actionHarnessesOpen, "Open Harnesses management & upgrades", func(map[string]string) error {
		app.openSettings(settingsPageHarnesses)
		return nil
	})

	reg.Register(actionHarnessCheckUpdates, "Check for harness updates on active host", func(map[string]string) error {
		hid := app.ensureHarnessesSelectedHost()
		app.checkHarnessUpdatesAsync(hid, "", true)
		return nil
	})

	reg.Register(actionHarnessUpgradeAll, "Upgrade all upgradable harnesses on active host", func(map[string]string) error {
		hid := app.ensureHarnessesSelectedHost()
		app.upgradeHarnessAsync(hid, "", false)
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

	reg.Register(actionSwitchHarness, "Switch active thread harness", func(args map[string]string) error {
		if args != nil {
			if hk := protocol.HarnessKind(strings.TrimSpace(args["harness"])); hk != "" {
				app.switchActiveThreadHarnessWithModel(hk, strings.TrimSpace(args["model"]), strings.TrimSpace(args["effort"]))
				return nil
			}
		}
		app.openModelPicker()
		return nil
	})

	reg.Register(actionSelectModel, "Open model and reasoning effort picker", func(args map[string]string) error {
		if args != nil && strings.TrimSpace(args["model"]) != "" {
			th := app.activeThread()
			hk := protocol.HarnessKind(strings.TrimSpace(args["harness"]))
			if hk == "" {
				if th != nil {
					hk = th.Harness
				} else if app.activeProject() != nil {
					hk = app.effectiveComposerHarness()
				}
			}
			app.selectActiveThreadModel(hk, strings.TrimSpace(args["model"]), strings.TrimSpace(args["effort"]))
			return nil
		}
		app.openModelPicker()
		return nil
	})

	reg.Register(actionSelectAccess, "Open access level and plan mode popover", func(args map[string]string) error {
		if args != nil && strings.TrimSpace(args["mode"]) != "" {
			th := app.activeThread()
			if th != nil || app.activeProject() != nil {
				app.applySessionAccessMode(th, protocol.AccessMode(strings.TrimSpace(args["mode"])))
			}
			return nil
		}
		app.openAccessPopover()
		return nil
	})

	reg.Register(actionSelectWorktree, "Switch or create thread worktree", func(args map[string]string) error {
		if args != nil && (strings.TrimSpace(args["worktree_id"]) != "" || args["create_worktree"] == "true") {
			app.moveActiveThreadWorktree(
				strings.TrimSpace(args["worktree_id"]),
				args["create_worktree"] == "true",
				strings.TrimSpace(args["branch"]),
			)
			return nil
		}
		app.openWorktreeSwitcher()
		return nil
	})

	reg.Register(actionToggleEnvMode, "Toggle Local / Worktree workspace mode", func(map[string]string) error {
		app.toggleEnvMode()
		return nil
	})

	reg.Register(actionRefreshModels, "Refresh live model catalogs from harnesses", func(args map[string]string) error {
		hostID := app.activeHostID()
		var harness protocol.HarnessKind
		if args != nil {
			harness = protocol.HarnessKind(strings.TrimSpace(args["harness"]))
		}
		app.refreshHostModelsAsync(hostID, harness, true)
		return nil
	})

	reg.Register(actionPeerSetPolicy, "Update peer collaboration policy", func(args map[string]string) error {
		hasPolicy := args != nil && strings.TrimSpace(args["policy"]) != ""
		hasAmbient := args != nil && strings.TrimSpace(args["ambient"]) != ""
		hasSteer := args != nil && strings.TrimSpace(args["steer_on_conflict"]) != ""
		if !hasPolicy && !hasAmbient && !hasSteer {
			app.openSettings(settingsPageGeneral)
			ensureString(&app.settingsQuery).Set("peer")
			return nil
		}
		policy := app.PeerPolicyMode()
		ambient := app.PeerAmbientMode()
		steerOnConflict := app.PeerSteerOnConflict()
		if hasPolicy {
			if candidate := protocol.PeerPolicyMode(strings.TrimSpace(args["policy"])); candidate.Valid() {
				policy = candidate
			}
		}
		if hasAmbient {
			if candidate := protocol.PeerAmbientMode(strings.TrimSpace(args["ambient"])); candidate.Valid() {
				ambient = candidate
			}
		}
		if hasSteer {
			if parsed, err := strconv.ParseBool(strings.TrimSpace(args["steer_on_conflict"])); err == nil {
				steerOnConflict = parsed
			}
		}
		app.SetPeerPolicyWithSteer(policy, ambient, steerOnConflict)
		return nil
	})

	reg.Register(actionPeerJumpToThread, "Jump to sibling peer thread", func(args map[string]string) error {
		hostID := ""
		sessionID := ""
		if args != nil {
			hostID = strings.TrimSpace(args["host_id"])
			sessionID = strings.TrimSpace(args["session_id"])
		}
		if sessionID == "" {
			if th := app.activeThread(); th != nil && app.focusedMsgIdx >= 0 && app.focusedMsgIdx < len(th.Messages) {
				if msg := th.Messages[app.focusedMsgIdx]; msg != nil && msg.PeerCard != nil {
					hostID, sessionID = peerCardJumpTarget(th, msg.PeerCard)
				}
			}
		}
		if sessionID == "" {
			app.openPicker(pickerCatThreads)
			return nil
		}
		if !app.JumpToThread(hostID, sessionID) {
			app.showToastWarning(app.msgs().PeerCardJumpTargetClosed())
		}
		return nil
	})

	reg.Register(vim.ActionWhichKeyShow, "Show which-key popup", func(map[string]string) error {
		if app.whichKeyRuntime != nil && app.whichKeyRuntime.Enabled() {
			app.forceWhichKey = true
			app.notifyOverlay()
		}
		return nil
	})

	reg.Register(vim.ActionShortcutsOpen, "Open Keyboard Shortcuts", func(map[string]string) error {
		app.openSettings(settingsPageShortcuts)
		return nil
	})

	// Inject default desktop shortcuts cleanly in Layer 3 (SourceApp) so keymap.toml (Layer 4)
	// overrides and unbinds always take precedence.
	app.ensureDefaultShortcuts()
}

func (app *App) toggleTerminal(open bool) {
	app.terminalOpen = open
	if open {
		app.cancelComposerFocusPending()
		app.recordPaneTransition(vim.CtxPTY)
		app.vim.SetMode(vim.ModeTerminal)
		app.vim.SetContext(vim.CtxPTY)
		if !app.headless && app.term == nil && app.termErr == "" {
			app.spawnPTY()
		}
		app.termFocusPending = true
		app.termHandle.Focus()
	} else {
		app.termFocusPending = false
		if app.vim.Mode() == vim.ModeTerminal {
			app.returnToNormalFocus(vim.CtxTimeline)
		}
	}
	app.notifyShell()
	app.notifyTerminal()
	app.notifyVim()
}

func (app *App) sendPTYRawBytes(b []byte) {
	if len(b) == 0 {
		return
	}
	if app.ptyRawSink != nil {
		app.ptyRawSink(b)
		return
	}
	if app.term != nil {
		app.term.Send(b)
	}
}

func (app *App) cancelPTYEscapeTimer() {
	app.ptyEscMu.Lock()
	if app.ptyEscTimer != nil {
		app.ptyEscTimer.Stop()
		app.ptyEscTimer = nil
	}
	if app.ptyEscCancel != nil {
		app.ptyEscCancel()
		app.ptyEscCancel = nil
	}
	app.ptyEscDeadline = time.Time{}
	app.ptyEscExpected = ""
	app.ptyEscMu.Unlock()
}

func (app *App) flushExpiredPTYPrefix(now time.Time) {
	if now.IsZero() {
		now = app.clockNow()
	}
	app.ptyEscMu.Lock()
	expectedSeq := app.ptyEscExpected
	deadline := app.ptyEscDeadline
	if expectedSeq == "" || deadline.IsZero() || now.Before(deadline) {
		app.ptyEscMu.Unlock()
		return
	}
	if app.ptyEscTimer != nil {
		app.ptyEscTimer.Stop()
		app.ptyEscTimer = nil
	}
	if app.ptyEscCancel != nil {
		app.ptyEscCancel()
		app.ptyEscCancel = nil
	}
	app.ptyEscDeadline = time.Time{}
	app.ptyEscExpected = ""
	app.ptyEscMu.Unlock()

	if app.vim.Mode() == vim.ModeTerminal && app.vim.PendingSeq() == expectedSeq {
		app.vim.ClearPending()
		app.sendPTYRawBytes(ptyPrefixRawBytes(expectedSeq))
		app.notifyVim()
	}
}

func (app *App) schedulePTYPrefixPassthrough(expectedSeq string) {
	app.cancelPTYEscapeTimer()
	if expectedSeq == "" {
		return
	}
	now := app.clockNow()
	const ptyHold = 250 * time.Millisecond

	app.ptyEscMu.Lock()
	app.ptyEscExpected = expectedSeq
	app.ptyEscDeadline = now.Add(ptyHold)
	if !app.headless && app.window() != nil {
		app.ptyEscTimer = time.AfterFunc(ptyHold, func() {
			app.ptyEscMu.Lock()
			app.ptyEscTimer = nil
			app.ptyEscMu.Unlock()
			app.postUI(func() {
				app.flushExpiredPTYPrefix(app.clockNow())
			})
		})
	} else {
		app.uiCtxMu.Lock()
		c := app.uiCtx
		app.uiCtxMu.Unlock()
		if c != nil {
			app.ptyEscCancel = c.After(ptyHold, func() {
				app.flushExpiredPTYPrefix(app.clockNow())
			})
		}
	}
	app.ptyEscMu.Unlock()
}

func (app *App) terminalOnKeyHook(mods ui.Modifiers, key ui.Key) bool {
	if !app.vimEnabled {
		if app.term == nil && app.ptyRawSink != nil {
			if key == ui.KeyEscape && mods == 0 {
				app.sendPTYRawBytes([]byte{0x1b})
				return true
			}
			if key == ui.KeyBackslash && mods == ui.Ctrl {
				app.sendPTYRawBytes([]byte{0x1c})
				return true
			}
		}
		return false
	}
	now := app.clockNow()
	if app.vim.Mode() != vim.ModeTerminal {
		app.vim.SetMode(vim.ModeTerminal)
		app.vim.SetContext(vim.CtxPTY)
	}
	prevPending := app.vim.PendingSeq()
	hasCommandMod := mods&(ui.Ctrl|ui.Alt|ui.Super) != 0
	isBareEsc := key == ui.KeyEscape && mods == 0

	if prevPending != "" || isBareEsc || hasCommandMod {
		var chord vim.KeyChord
		if isBareEsc {
			chord = "<Esc>"
		} else if keyName := uiKeyName(key); keyName != "" {
			shift, ctrl, alt, cmd := splitPlatformMods(mods)
			chord = vim.NormalizeKeyWithCtrl(keyName, shift, ctrl, alt, cmd)
		}
		if chord != "" {
			act, ok := app.vim.Dispatch(now, chord)
			if ok && act != "" {
				app.surfaceVimLastError()
				app.cancelPTYEscapeTimer()
				return true
			}
			if ok && app.vim.PendingSeq() != "" {
				app.schedulePTYPrefixPassthrough(app.vim.PendingSeq())
				return true
			}
		}
		if prevPending != "" {
			// A held PTY escape prefix (<Esc> or <C-\>) was aborted by a non-matching follow-up
			// key within 250ms: synchronously flush the held prefix bytes BEFORE returning false
			// so the follow-up key arrives strictly after it (e.g. "\x1bj").
			app.cancelPTYEscapeTimer()
			app.vim.ClearPending()
			app.sendPTYRawBytes(ptyPrefixRawBytes(prevPending))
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
	if app.IsPeekOverlayOpen() {
		if item, idx := app.currentPeekItem(); idx >= 0 {
			app.resolveApprovalForSession(item.SessionID, item.HostID, item.Request.ApprovalID, decision, "")
		}
		return
	}
	th := app.activeThread()
	if th == nil || th.PendingApproval == nil {
		return
	}
	app.resolveApprovalForSession(th.ID, th.HostID, th.PendingApproval.ApprovalID, decision, "")
}

func (app *App) sleepThread(th *threadItem) {
	if th == nil || th.Status == protocol.SessionStopped {
		return
	}
	sessionID := th.ID
	hostID := app.resolvePoolHostID(th.HostID)
	th.Status = protocol.SessionStopped
	th.PendingApproval = nil
	app.notifySidebar()
	app.notifyTimeline()
	app.notifyComposer()
	if app.pool != nil && hostID != "" {
		app.bgWG.Add(1)
		go func() {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 5*time.Second)
			defer cancel()
			if _, err := app.pool.SleepSession(ctx, hostID, sessionID); err != nil {
				app.enqueueActionError(err)
			}
			app.poolDirty.Store(true)
			app.invalidateUI()
		}()
	}
}

func (app *App) setThreadUnread(th *threadItem, unread bool) {
	if th == nil {
		return
	}
	delete(app.autoUnreadThreads, th.ID)
	if th.Unread == unread {
		return
	}
	sessionID := th.ID
	hostID := app.resolvePoolHostID(th.HostID)
	th.Unread = unread
	app.notifySidebar()
	if app.pool != nil && hostID != "" {
		u := unread
		app.bgWG.Add(1)
		go func() {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 5*time.Second)
			defer cancel()
			if _, err := app.pool.SetSessionState(ctx, hostID, protocol.SetSessionStateParams{
				SessionID: sessionID,
				Unread:    &u,
			}); err != nil {
				app.enqueueActionError(err)
				app.poolDirty.Store(true)
				app.invalidateUI()
			}
		}()
	}
}

func (app *App) setThreadMuted(th *threadItem, muted bool) {
	if th == nil || th.Muted == muted {
		return
	}
	sessionID := th.ID
	hostID := app.resolvePoolHostID(th.HostID)
	th.Muted = muted
	if muted {
		app.clearSessionAttentionState(sessionID)
	}
	app.notifySidebar()
	app.notifyOverlay()
	if app.pool != nil && hostID != "" {
		mu := muted
		app.bgWG.Add(1)
		go func() {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 5*time.Second)
			defer cancel()
			if _, err := app.pool.SetSessionState(ctx, hostID, protocol.SetSessionStateParams{
				SessionID: sessionID,
				Muted:     &mu,
			}); err != nil {
				app.enqueueActionError(err)
			}
			app.poolDirty.Store(true)
			app.invalidateUI()
		}()
	}
}

func (app *App) setThreadPinned(th *threadItem, pinned bool) {
	if th == nil || th.Archived || th.Pinned == pinned {
		return
	}
	sessionID := th.ID
	hostID := app.resolvePoolHostID(th.HostID)
	prevPinned := th.Pinned
	th.Pinned = pinned
	app.rebuildFlatThreads()
	app.notifySidebar()
	app.notifyShell()
	app.notifyTimeline()
	if app.pool != nil && hostID != "" {
		pVal := pinned
		app.bgWG.Add(1)
		go func() {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 5*time.Second)
			defer cancel()
			if _, err := app.pool.SetSessionState(ctx, hostID, protocol.SetSessionStateParams{
				SessionID: sessionID,
				Pinned:    &pVal,
			}); err != nil {
				app.poolMu.Lock()
				app.pendingPinReverts = append(app.pendingPinReverts, pendingPinRevert{
					sessionID: sessionID,
					expected:  pVal,
					revertTo:  prevPinned,
				})
				app.poolMu.Unlock()
				app.enqueueActionError(err)
			}
			app.poolDirty.Store(true)
			app.invalidateUI()
		}()
	}
}

func (app *App) archiveThread(th *threadItem, archived bool) {
	if th == nil || strings.TrimSpace(th.ID) == "" {
		return
	}
	sessionID := th.ID
	hostID := app.resolvePoolHostID(th.HostID)

	if archived {
		wasActive := app.activeThreadID == sessionID
		if app.viewingArchivedThread != nil && app.viewingArchivedThread.ID == sessionID {
			app.viewingArchivedThread = nil
		}
		if app.viewingEphemeralThread != nil && app.viewingEphemeralThread.ID == sessionID {
			app.viewingEphemeralThread = nil
		}
		for _, pg := range app.projects {
			if pg == nil {
				continue
			}
			for i, item := range pg.Threads {
				if item != nil && item.ID == sessionID {
					pg.Threads = append(pg.Threads[:i], pg.Threads[i+1:]...)
					break
				}
			}
		}
		app.upsertArchivedThreadLocal(th)
		delete(app.syncedSessionRevs, sessionID)
		app.archivedFetchSeq.Add(1)
		app.rebuildFlatThreads()
		if wasActive {
			if len(app.flatThreads) > 0 {
				nextIdx := app.activeIdx
				if nextIdx >= len(app.flatThreads) {
					nextIdx = len(app.flatThreads) - 1
				}
				if nextIdx < 0 {
					nextIdx = 0
				}
				app.selectActiveThread(app.flatThreads[nextIdx])
			} else {
				app.activeThreadID = ""
				app.activeIdx = 0
				app.draftProjectMode = true
			}
		}
		app.notifySidebar()
		app.notifyTimelineList()
		app.notifyTimeline()
		app.notifyComposer()
		app.notifyShell()
		app.notifyArchived()
		app.notifyOverlay()

		if app.pool != nil && hostID != "" {
			app.bgWG.Add(1)
			go func() {
				defer app.bgWG.Done()
				ctx, cancel := context.WithTimeout(app.bgCtx, 5*time.Second)
				defer cancel()
				if err := app.pool.ArchiveSession(ctx, hostID, sessionID, true); err != nil {
					app.enqueueActionError(err)
				} else {
					fetchSeq := app.archivedFetchSeq.Add(1)
					items := app.fetchArchivedThreadsFromPool(ctx)
					app.poolMu.Lock()
					if fetchSeq >= app.pendingArchivedSeq {
						app.pendingArchivedThreads = items
						app.pendingArchivedSeq = fetchSeq
						app.pendingArchivedDone = true
					}
					app.poolMu.Unlock()
				}
				app.poolDirty.Store(true)
				app.invalidateUI()
			}()
		}
		return
	}

	// Reactivate (unarchive) an archived session back into the active workspace.
	app.removeArchivedThreadLocal(sessionID)
	app.archivedFetchSeq.Add(1)
	if app.pool == nil {
		var targetProj *projectGroup
		for _, pg := range app.projects {
			if pg != nil && pg.ID == th.ProjectID {
				targetProj = pg
				break
			}
		}
		if targetProj == nil && len(app.projects) > 0 {
			targetProj = app.projects[0]
		}
		var restoredPtr *threadItem
		if targetProj != nil {
			for _, item := range targetProj.Threads {
				if item != nil && item.ID == sessionID {
					item.Archived = false
					restoredPtr = item
					break
				}
			}
			if restoredPtr == nil {
				restored := *th
				restored.Archived = false
				restored.ProjectID = targetProj.ID
				if strings.TrimSpace(restored.ProjectName) == "" {
					restored.ProjectName = targetProj.Name
				}
				restoredPtr = &restored
				targetProj.Threads = append(targetProj.Threads, restoredPtr)
			}
		}
		wasViewingThis := app.viewingArchivedThread != nil && app.viewingArchivedThread.ID == sessionID
		if wasViewingThis {
			app.viewingArchivedThread = nil
		}
		app.rebuildFlatThreads()
		if wasViewingThis && restoredPtr != nil {
			app.selectActiveThread(restoredPtr)
		}
		app.notifySidebar()
		app.notifyTimelineList()
		app.notifyTimeline()
		app.notifyComposer()
		app.notifyShell()
		app.notifyArchived()
		app.notifyOverlay()
		return
	}

	app.notifySidebar()
	app.notifyArchived()
	app.notifyOverlay()

	if hostID != "" {
		app.bgWG.Add(1)
		go func() {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 5*time.Second)
			defer cancel()
			if err := app.pool.ArchiveSession(ctx, hostID, sessionID, false); err != nil {
				app.enqueueActionError(err)
				fetchSeq := app.archivedFetchSeq.Add(1)
				items := app.fetchArchivedThreadsFromPool(ctx)
				app.poolMu.Lock()
				if fetchSeq >= app.pendingArchivedSeq {
					app.pendingArchivedThreads = items
					app.pendingArchivedSeq = fetchSeq
					app.pendingArchivedDone = true
				}
				app.poolMu.Unlock()
			}
			app.poolDirty.Store(true)
			app.invalidateUI()
		}()
	}
}

func (app *App) reactivateViewingArchivedThreadOffline(th *threadItem) *threadItem {
	if app == nil || th == nil || !th.Archived {
		return th
	}
	sessionID := th.ID
	th.Archived = false
	app.removeArchivedThreadLocal(sessionID)
	app.archivedFetchSeq.Add(1)

	var targetProj *projectGroup
	for _, pg := range app.projects {
		if pg != nil && pg.ID == th.ProjectID {
			targetProj = pg
			break
		}
	}
	if targetProj == nil && len(app.projects) > 0 {
		targetProj = app.projects[0]
	}

	active := th
	if targetProj != nil {
		var existing *threadItem
		for _, item := range targetProj.Threads {
			if item != nil && item.ID == sessionID {
				existing = item
				break
			}
		}
		if existing != nil {
			existing.Archived = false
			active = existing
		} else {
			th.ProjectID = targetProj.ID
			if strings.TrimSpace(th.ProjectName) == "" {
				th.ProjectName = targetProj.Name
			}
			targetProj.Threads = append(targetProj.Threads, th)
			active = th
		}
	}
	if app.viewingArchivedThread != nil && app.viewingArchivedThread.ID == sessionID {
		app.viewingArchivedThread = nil
	}
	app.draftProjectMode = false
	app.draftProjectExplicit = false
	app.activeThreadID = active.ID
	app.rebuildFlatThreads()
	for i, item := range app.flatThreads {
		if item != nil && item.ID == active.ID {
			app.activeIdx = i
			break
		}
	}
	app.syncActiveThreadIDSig()
	app.notifySidebar()
	app.notifyShell()
	app.notifyArchived()
	app.notifyTimelineList()
	app.notifyTimeline()
	app.notifyComposer()
	return active
}

func (app *App) deleteThread(th *threadItem) {
	if th == nil {
		return
	}
	sessionID := th.ID
	hostID := app.resolvePoolHostID(th.HostID)
	wasActive := app.activeThreadID == sessionID
	if app.viewingArchivedThread != nil && app.viewingArchivedThread.ID == sessionID {
		app.viewingArchivedThread = nil
	}
	if app.viewingEphemeralThread != nil && app.viewingEphemeralThread.ID == sessionID {
		app.viewingEphemeralThread = nil
	}
	if app.ephemeralThreads != nil {
		delete(app.ephemeralThreads, sessionID)
	}

	for _, pg := range app.projects {
		if pg == nil {
			continue
		}
		for i, item := range pg.Threads {
			if item != nil && item.ID == sessionID {
				pg.Threads = append(pg.Threads[:i], pg.Threads[i+1:]...)
				break
			}
		}
	}
	delete(app.syncedSessionRevs, sessionID)
	if _, hadDraft := app.sessionDrafts[sessionID]; hadDraft {
		delete(app.sessionDrafts, sessionID)
		app.persistComposerDrafts()
	}
	if app.removeArchivedThreadLocal(sessionID) {
		app.archivedFetchSeq.Add(1)
		app.notifyArchived()
		app.notifyOverlay()
	}
	app.rebuildFlatThreads()
	if wasActive {
		app.activeThreadID = ""
		app.composerDraft = ""
		clear(app.composerPickedFiles)
		clear(app.composerPickedSessions)
		app.clearComposerAttachments()
		if len(app.flatThreads) > 0 {
			nextIdx := app.activeIdx
			if nextIdx >= len(app.flatThreads) {
				nextIdx = len(app.flatThreads) - 1
			}
			if nextIdx < 0 {
				nextIdx = 0
			}
			app.selectActiveThread(app.flatThreads[nextIdx])
		} else {
			app.activeIdx = 0
			app.draftProjectMode = true
			app.syncActiveThreadIDSig()
			app.loadComposerDraftForCurrentContext()
		}
	}
	app.notifySidebar()
	app.notifyTimelineList()
	app.notifyTimeline()
	app.notifyComposer()
	app.notifyShell()

	if app.pool != nil && hostID != "" {
		app.bgWG.Add(1)
		go func() {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 5*time.Second)
			defer cancel()
			if err := app.pool.DeleteSession(ctx, hostID, sessionID); err != nil {
				app.enqueueActionError(err)
			}
			app.poolDirty.Store(true)
			app.invalidateUI()
		}()
	}
}

func (app *App) applyLinearMerge() {
	if !app.activeProjectIsGit() {
		return
	}
	if app.mergeInFlight {
		return
	}
	th := app.activeThread()
	if th == nil {
		return
	}
	m := app.msgs()
	msg := strings.TrimSpace(app.commitMsgDraft.Peek())
	if app.commitStrategy == "squash" {
		if msg == "" || strings.HasPrefix(strings.ToLower(msg), "merge branch") {
			return
		}
	} else if msg == "" {
		msg = fmt.Sprintf("rebase %s onto %s", th.BranchName, app.resolveMergeTargetBranch(th))
	}
	app.mergeConflict = nil
	app.mergeErrText = ""

	if app.pool != nil {
		if !app.hasLivePoolHost(th.HostID) {
			app.mergeErrText = m.RemoteHostDisconnectedErr()
			app.notifyDiff()
			app.notifyOverlay()
			return
		}
		app.mergeInFlight = true
		app.notifyDiff()
		app.notifyOverlay()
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
	app.commitPopoverOpen.Set(false)
	app.returnToNormalFocus(vim.CtxChat)
	app.notifyTimelineList()
	app.notifyTimeline()
	app.notifyDiff()
	app.notifyOverlay()
}

func (app *App) askAgentToResolveConflict(mc *mergeConflictState) {
	if mc == nil {
		return
	}
	prompt := fmt.Sprintf("Resolve linear %s merge conflicts on branch `%s` in worktree. Conflicted files: %s",
		mc.Strategy, mc.Branch, strings.Join(mc.ConflictedFiles, ", "))
	app.mergeConflict = nil
	app.mergeErrText = ""
	app.commitPopoverOpen.Set(false)
	app.submitPromptText(prompt)
	app.returnToNormalFocus(vim.CtxChat)
	app.notifyDiff()
	app.notifyOverlay()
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
	app.notifySidebar()
	app.notifyTimeline()
	app.notifyComposer()
}

func (app *App) createNewThread(projIdx int) {
	app.createNewThreadWithOptions(projIdx, "", "", "", "")
}

func (app *App) createNewThreadWithOptions(
	projIdx int,
	customTitle string,
	customHarness protocol.HarnessKind,
	customAccess protocol.AccessMode,
	initialPrompt string,
) {
	app.createNewThreadWithOptionsAndAttachments(projIdx, customTitle, customHarness, customAccess, initialPrompt, nil)
}

func (app *App) createNewThreadWithOptionsAndAttachments(
	projIdx int,
	customTitle string,
	customHarness protocol.HarnessKind,
	customAccess protocol.AccessMode,
	initialPrompt string,
	initialAttachments []protocol.ContextAttachment,
) {
	if len(app.projects) == 0 {
		return
	}
	projIdx = max(0, min(projIdx, len(app.projects)-1))
	pg := app.projects[projIdx]
	m := app.msgs()
	if app.pool != nil {
		if app.isHostConnectingOrSyncing(pg.HostID) {
			app.showToastWarning(m.TooltipSyncingBlocked())
			return
		}
		if !app.hasLivePoolHost(pg.HostID) {
			app.showToastError(m.RemoteHostDisconnectedErr())
			return
		}
		if app.sessionCreateInFlight {
			return
		}
	}

	if strings.TrimSpace(initialPrompt) == "" && len(initialAttachments) == 0 {
		app.saveCurrentComposerDraft()
	}

	app.selectedProjIdx = projIdx
	app.selectedProjectID = pg.ID
	if app.collapsedProjects != nil {
		app.collapsedProjects[pg.ID] = false
	}

	harness := customHarness
	if !app.isKnownStructuredHarness(harness) {
		harness = app.resolveNewThreadHarness(pg.HostID)
	}
	modelID := strings.TrimSpace(app.draftModel)
	if modelID != "" && !app.isModelInHarnessCatalog(pg.HostID, harness, modelID) {
		modelID = ""
	}
	if modelID == "" {
		modelID = app.resolveNewThreadModel(pg.HostID, harness)
	}
	effort := strings.ToLower(strings.TrimSpace(app.draftEffort))
	if effort == "" {
		effort = strings.ToLower(strings.TrimSpace(app.defaultEffort))
	}
	accessMode := customAccess
	if accessMode == "" {
		accessMode = app.effectiveDraftAccessMode()
	}
	origDraftWTID := strings.TrimSpace(app.draftWorktreeID)
	origDraftWTBranch := strings.TrimSpace(app.draftWorktreeBranch)
	origDraftCreateWT := app.draftCreateWorktree
	worktreeID := origDraftWTID
	worktreeBranch := origDraftWTBranch
	createWT := origDraftCreateWT || (worktreeID == "" && normalizeEnvMode(app.envMode) == "worktree")
	if worktreeID != "" || !pg.IsGit() {
		createWT = false
	}
	baseBranch := strings.TrimSpace(pg.DefaultBranch)
	if !pg.IsGit() {
		worktreeBranch = ""
		baseBranch = ""
	}
	app.draftWorktreeID = ""
	app.draftWorktreeBranch = ""
	app.draftCreateWorktree = false
	localeTag := app.effectiveLocale()
	trimmedPrompt := strings.TrimSpace(initialPrompt)
	attsCopy := append([]protocol.ContextAttachment(nil), initialAttachments...)
	title := strings.TrimSpace(customTitle)
	if title == "" {
		if trimmedPrompt != "" || len(attsCopy) > 0 {
			title = protocol.DeriveSessionAutoTitle(trimmedPrompt, attsCopy, localeTag)
		} else {
			title = m.SidebarNewThread()
		}
	}
	var restoreFiles []string
	for _, att := range attsCopy {
		kind := strings.ToLower(strings.TrimSpace(att.Kind))
		if kind == protocol.ContextAttachmentSession || kind == protocol.ContextAttachmentRole {
			continue
		}
		if strings.TrimSpace(att.Path) != "" {
			restoreFiles = append(restoreFiles, strings.TrimSpace(att.Path))
		}
	}

	if app.pool != nil {
		hostID := app.resolvePoolHostID(pg.HostID)
		projID := pg.ID
		leavingSession := !app.draftProjectMode || app.activeThreadID != "" || app.viewingArchivedThread != nil || app.viewingEphemeralThread != nil
		app.draftProjectMode = true
		app.draftProjectExplicit = true
		app.viewingArchivedThread = nil
		app.viewingEphemeralThread = nil
		app.subagentTrayExpanded = false
		app.activeThreadID = ""
		app.syncActiveThreadIDSig()
		if leavingSession {
			if trimmedPrompt == "" && len(attsCopy) == 0 {
				if app.composerCtrl != nil {
					app.composerCtrl.disarmDoubleCtrlC()
				}
				app.resetComposerPromptHistory()
				app.composerDraft = ""
				clear(app.composerPickedFiles)
				clear(app.composerPickedSessions)
				app.clearComposerAttachments()
				app.syncComposerFromDraft()
			}
			app.awaitingNewThreadID = ""
			app.awaitingNewThreadUntil = time.Time{}
			app.setFocusedMsgIdx(-1)
			app.syncFocusToViewport = false
			app.timelineVisualMsgIdx = -1
			app.timelineVisualCtrl = nil
			app.resetTimelineViewportForSwitch(false)
			app.timelineSearchOpen = false
			app.timelineSearchFocusPending = false
			app.timelineSearchWasFocused = false
			app.timelineSearchConfirmed = ""
			app.timelineSearchMatchIdx = 0
			ensureString(&app.timelineSearchQuery).Set("")
			ensureBool(&app.commitPopoverOpen).Set(false)
			ensureBool(&app.accessPopoverOpen).Set(false)
			ensureBool(&app.sidebarGroupMenuOpen).Set(false)
			ensureBool(&app.sidebarHostPanelOpen).Set(false)
			app.resetNewThreadProjectPickerForDismiss()
			ensureBool(&app.wherePopoverOpen).Set(false)
			app.whereSubmenu = ""
			app.resetWhereCreateState()
			ensureString(&app.whereBranchQuery).Set("")
			app.whereProjectQuery = ""
			ensureString(&app.whereProjectQuerySig).Set("")
			app.whereSearchWasFocused = false
			app.whereSearchFocusPending = false
			app.resetWhereKeyboardState()
			app.worktreeSwitcherErr = ""
			ensureBool(&app.modelPickerOpen).Set(false)
			ensureString(&app.modelPickerQuery).Set("")
			app.resetComposerAutocompleteForContextSwitch()
			app.resetOfficePanelForSwitch()
			app.applyDefaultRightTabForProject(pg)
			app.invalidatePendingDiffParse()
			app.diffFiles = nil
			app.diffFilesRev++
			app.parsedPatches = nil
			app.diffPatchParsed = true
			app.planSteps = nil
			app.lastSyncedThreadID = ""
			app.lastSyncedPatch = ""
			if app.diffState != nil {
				app.diffState.SetPatch(editor.FilePatch{})
				app.diffState.Refresh()
			}
			app.vim.SetActiveTarget("")
		}
		app.sessionCreateInFlight = true
		app.sessionCreateUserNavigatedAway = false
		app.draftStartingHarness = harness
		app.draftStartingCreatingWorktree = createWT
		app.draftStartingWorktreeBranch = worktreeBranch
		app.draftPendingPrompt = trimmedPrompt
		app.draftPendingAttachments = formatTimelineAttachmentChips(attsCopy, nil)
		app.draftPendingRawAttachments = slices.Clone(attsCopy)
		app.draftPendingSessionID = ""
		app.notifyWorkspace()
		app.notifyOverlay()
		app.bgWG.Add(1)
		go func() {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 25*time.Second)
			defer cancel()
			created, err := app.pool.CreateSession(ctx, hostID, protocol.CreateSessionParams{
				ProjectID:       projID,
				WorktreeID:      worktreeID,
				CreateWorktree:  createWT,
				WorktreeBranch:  worktreeBranch,
				BaseBranch:      baseBranch,
				Title:           title,
				Locale:          localeTag,
				Harness:         harness,
				Model:           modelID,
				ReasoningEffort: effort,
				AccessMode:      accessMode,
			})
			if err != nil || strings.TrimSpace(created.ID) == "" {
				if err != nil {
					app.enqueueActionErrorWith(m, err)
				}
				app.poolMu.Lock()
				app.pendingDraftSessionDone = true
				if trimmedPrompt != "" {
					app.pendingDraftRestoreText = trimmedPrompt
					app.pendingDraftRestoreFiles = restoreFiles
				}
				app.pendingDraftRestoreWorktree = true
				app.pendingDraftRestoreProjID = projID
				app.pendingDraftRestoreWTID = origDraftWTID
				app.pendingDraftRestoreWTBranch = origDraftWTBranch
				app.pendingDraftRestoreCreateWT = origDraftCreateWT
				app.poolMu.Unlock()
				app.poolDirty.Store(true)
				app.invalidateUI()
				return
			}
			if createWT {
				wtCtx, wtCancel := context.WithTimeout(app.bgCtx, 8*time.Second)
				_, _ = app.pool.ListWorktrees(wtCtx, hostID, projID)
				wtCancel()
			}
			if created.ID != "" {
				app.poolMu.Lock()
				app.pendingActiveThreadID = created.ID
				app.pendingDraftCreatedSessionID = created.ID
				app.poolMu.Unlock()
				app.poolDirty.Store(true)
				app.invalidateUI()
			}
			if trimmedPrompt != "" && created.ID != "" {
				turnCtx, turnCancel := context.WithTimeout(app.bgCtx, 25*time.Second)
				_, turnErr := app.pool.StartTurn(turnCtx, hostID, protocol.StartTurnParams{
					SessionID:   created.ID,
					Prompt:      trimmedPrompt,
					Attachments: attsCopy,
				}, "")
				turnCancel()
				if turnErr != nil {
					app.enqueueActionErrorWith(m, turnErr)
				}
			}
			app.poolMu.Lock()
			app.pendingDraftSessionDone = true
			app.poolMu.Unlock()
			app.poolDirty.Store(true)
			app.invalidateUI()
		}()
		return
	}

	app.draftProjectMode = false
	app.draftProjectExplicit = false
	app.nextMsgID++
	var wtID, wtName, wtPath, branchName string
	var isMainWT bool
	if !pg.IsGit() {
		wtPath = pg.RootPath
		baseBranch = ""
		for _, wt := range pg.Worktrees {
			if wt.IsMain || wtID == "" {
				wtID = wt.ID
				if strings.TrimSpace(wt.Path) != "" {
					wtPath = wt.Path
				}
				if wt.IsMain {
					break
				}
			}
		}
	} else {
		wtID = pg.ID + "-main"
		wtName = "main"
		wtPath = pg.RootPath
		branchName = baseBranch
		if branchName == "" {
			branchName = strings.TrimSpace(pg.DefaultBranch)
		}
		if branchName == "" {
			branchName = "main"
		}
		isMainWT = true

		if createWT {
			wtID = fmt.Sprintf("wt-%d", app.nextMsgID)
			wtName = fmt.Sprintf("wt-%d", app.nextMsgID)
			wtPath = ""
			if worktreeBranch != "" {
				branchName = worktreeBranch
			} else {
				branchName = fmt.Sprintf("skein/%06x", app.nextMsgID)
			}
			isMainWT = false
			pg.Worktrees = append(pg.Worktrees, protocol.WorktreeInfo{
				ID:         wtID,
				ProjectID:  pg.ID,
				Name:       wtName,
				Branch:     branchName,
				BaseBranch: baseBranch,
				IsMain:     false,
			})
		} else {
			matchedWT := false
			if worktreeID != "" {
				for _, wt := range pg.Worktrees {
					if wt.ID == worktreeID {
						wtID = wt.ID
						wtName = wt.Name
						wtPath = wt.Path
						isMainWT = wt.IsMain
						if wt.Branch != "" {
							branchName = wt.Branch
						}
						matchedWT = true
						break
					}
				}
			}
			if !matchedWT {
				for _, wt := range pg.Worktrees {
					if wt.IsMain {
						wtID = wt.ID
						wtName = wt.Name
						wtPath = wt.Path
						if wt.Branch != "" {
							branchName = wt.Branch
						}
						break
					}
				}
			}
		}
	}

	hs, hasHost := app.hostStateForID(pg.HostID)
	resolvedModel := modelID
	if resolvedModel == "" {
		resolvedModel = defaultModelLabelForHarness(harness, hs, hasHost)
	}
	now := app.clockNow()
	nt := &threadItem{
		ID:             fmt.Sprintf("sess-new-%d", app.nextMsgID),
		ProjectID:      pg.ID,
		ProjectName:    pg.Name,
		HostID:         pg.HostID,
		HostCapsule:    pg.HostCapsule,
		WorktreeID:     wtID,
		WorktreeName:   wtName,
		WorktreePath:   wtPath,
		BranchName:     branchName,
		BaseBranch:     baseBranch,
		IsMainWorktree: isMainWT,
		SourceContext: &protocol.SessionSourceContext{
			RepoRoot:     pg.RootPath,
			WorktreePath: wtPath,
			Branch:       branchName,
		},
		Title:           title,
		Age:             "now",
		CreatedAt:       now,
		UpdatedAt:       now,
		Harness:         harness,
		ModelLabel:      resolvedModel,
		ReasoningEffort: effort,
		AccessMode:      accessMode,
		Status:          protocol.SessionIdle,
		Capabilities: protocol.Capabilities{
			CanSteer:            true,
			CanResume:           true,
			SupportsThinking:    true,
			SupportsApprovals:   true,
			SupportsModelSwitch: true,
			SupportsCancel:      true,
		},
	}
	pg.Threads = append([]*threadItem{nt}, pg.Threads...)
	recomputeProjectWorktreeCounts(pg)
	app.rebuildFlatThreads()
	for _, t := range app.flatThreads {
		if t.ID == nt.ID {
			app.selectActiveThread(t)
			break
		}
	}
	if trimmedPrompt != "" {
		app.submitPromptTextWithAttachments(trimmedPrompt, attsCopy)
	} else if !app.vimEnabled {
		app.enterComposerInsert("i")
	}
}

func (app *App) submitPrompt() {
	if app.composerCtrl != nil && (!app.vimEnabled || (app.vim.Context() == vim.CtxComposer && app.vim.Mode() == vim.ModeInsert)) {
		app.composerCtrl.syncFromEditorInInsert()
	}
	wasInsert := !app.vimEnabled || (app.vim.Context() == vim.CtxComposer && app.vim.Mode() == vim.ModeInsert)
	th := app.activeThread()
	if app.isActiveHostSyncing() {
		app.showToastWarning(app.msgs().TooltipSyncingBlocked())
		return
	}
	if app.sessionCreateInFlight {
		app.showToastInfo(app.msgs().ComposerStartingSession(string(app.effectiveComposerHarness())))
		return
	}
	if app.isSteerBlocked(th) {
		// The harness cannot steer a running turn: send directly queues the prompt
		// to auto-steer once the active turn finishes. Running + CanSteer is unchanged.
		app.queuePrompt()
		return
	}
	text := strings.TrimSpace(app.composerDraft)
	if text == "" && len(app.composerAttachments) == 0 {
		return
	}
	if text == "" && len(app.composerAttachments) > 0 {
		text = app.msgs().ComposerDefaultAttachPrompt()
	}
	if th == nil {
		pg := app.activeProject()
		if pg == nil {
			app.showToastError(app.msgs().ComposerNoProjectErr())
			return
		}
		if app.pool != nil && !app.hasLivePoolHost(pg.HostID) {
			app.showToastError(app.msgs().RemoteHostDisconnectedErr())
			return
		}
		atts := app.mergeComposerAttachments(nil, text)
		app.clearActiveComposerDraft()
		app.resetComposerPromptHistory()
		if app.composerCtrl != nil {
			app.composerCtrl.disarmDoubleCtrlC()
		}
		clear(app.composerPickedFiles)
		clear(app.composerPickedSessions)
		app.clearComposerAttachments()
		app.composerDraft = ""
		app.syncComposerFromDraft()
		app.notifySidebar()
		projIdx := app.activeProjectIndex()
		app.createNewThreadWithOptionsAndAttachments(projIdx, "", app.effectiveComposerHarness(), app.effectiveDraftAccessMode(), text, atts)
		app.scrollTimelineToLatestOnSend()
		if !app.vimEnabled {
			if app.composerCtrl != nil {
				app.composerCtrl.afterComposerSubmit(true)
			} else {
				app.enterComposerInsert("i")
			}
		} else if app.submitFocus == "composer" && app.composerCtrl != nil {
			app.composerCtrl.afterComposerSubmit(wasInsert)
		} else {
			app.returnToNormalFocus(vim.CtxTimeline)
		}
		return
	}
	atts := app.mergeComposerAttachments(th, text)
	app.recordSentPromptHistory(th.ID, text)
	app.clearActiveComposerDraft()
	app.resetComposerPromptHistory()
	if app.composerCtrl != nil {
		app.composerCtrl.disarmDoubleCtrlC()
	}
	clear(app.composerPickedFiles)
	clear(app.composerPickedSessions)
	app.clearComposerAttachments()
	app.composerDraft = ""
	app.syncComposerFromDraft()
	app.submitPromptTextWithAttachments(text, atts)
	app.scrollTimelineToLatestOnSend()
	if !app.vimEnabled {
		if app.composerCtrl != nil {
			app.composerCtrl.afterComposerSubmit(true)
		} else {
			app.enterComposerInsert("i")
		}
	} else if app.submitFocus == "composer" && app.composerCtrl != nil {
		app.composerCtrl.afterComposerSubmit(wasInsert)
	} else {
		app.returnToNormalFocus(vim.CtxTimeline)
	}
}

func (app *App) steerPrompt() {
	app.submitPrompt()
}

func (app *App) queuePrompt() {
	if app.composerCtrl != nil && (!app.vimEnabled || (app.vim.Context() == vim.CtxComposer && app.vim.Mode() == vim.ModeInsert)) {
		app.composerCtrl.syncFromEditorInInsert()
	}
	wasInsert := !app.vimEnabled || (app.vim.Context() == vim.CtxComposer && app.vim.Mode() == vim.ModeInsert)
	if app.isActiveHostSyncing() {
		app.showToastWarning(app.msgs().TooltipSyncingBlocked())
		return
	}
	th := app.activeThread()
	if th == nil {
		app.submitPrompt()
		return
	}
	text := strings.TrimSpace(app.composerDraft)
	if text == "" && len(app.composerAttachments) == 0 {
		return
	}
	if text == "" && len(app.composerAttachments) > 0 {
		text = app.msgs().ComposerDefaultAttachPrompt()
	}
	atts := app.mergeComposerAttachments(th, text)
	app.recordSentPromptHistory(th.ID, text)
	app.clearActiveComposerDraft()
	app.resetComposerPromptHistory()
	if app.composerCtrl != nil {
		app.composerCtrl.disarmDoubleCtrlC()
	}
	clear(app.composerPickedFiles)
	clear(app.composerPickedSessions)
	app.clearComposerAttachments()
	app.composerDraft = ""
	app.syncComposerFromDraft()
	app.queuePromptTextWithAttachments(text, atts)
	app.scrollTimelineToLatestOnSend()
	if !app.vimEnabled {
		if app.composerCtrl != nil {
			app.composerCtrl.afterComposerSubmit(true)
		} else {
			app.enterComposerInsert("i")
		}
	} else if wasInsert {
		app.enterComposerInsert("i")
		app.syncComposerFromDraft()
	}
}

func (app *App) queuePromptText(text string) {
	app.queuePromptTextWithAttachments(text, nil)
}

func (app *App) queuePromptTextWithAttachments(text string, atts []protocol.ContextAttachment) {
	text = strings.TrimSpace(text)
	th := app.activeThread()
	if text == "" || th == nil {
		return
	}
	if app.isActiveHostSyncing() {
		app.showToastWarning(app.msgs().TooltipSyncingBlocked())
		return
	}
	if app.pool != nil {
		if !app.hasLivePoolHost(th.HostID) {
			app.showToastError(app.msgs().RemoteHostDisconnectedErr())
			return
		}
		hostID := app.resolvePoolHostID(th.HostID)
		sessID := th.ID
		attsCopy := append([]protocol.ContextAttachment(nil), atts...)
		app.bgWG.Add(1)
		go func() {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 8*time.Second)
			defer cancel()
			if _, err := app.pool.QueueTurn(ctx, hostID, protocol.QueueTurnParams{
				SessionID:   sessID,
				Prompt:      text,
				Attachments: attsCopy,
			}); err != nil {
				app.enqueueActionError(err)
			}
			app.poolDirty.Store(true)
			app.invalidateUI()
		}()
		return
	}
	if th.Archived {
		th = app.reactivateViewingArchivedThreadOffline(th)
	}
	app.nextQueueSeq++
	th.QueuedTurns = append(th.QueuedTurns, client.QueuedTurn{
		QueueID:   fmt.Sprintf("q-%d", app.nextQueueSeq),
		SessionID: th.ID,
		Prompt:    text,
		CreatedAt: time.Now().UTC(),
	})
	app.notifyTimeline()
	app.notifyComposer()
}

func (app *App) promoteQueuedTurn(queueID string) {
	th := app.activeThread()
	if th == nil || strings.TrimSpace(queueID) == "" {
		return
	}
	if app.isActiveHostSyncing() {
		app.showToastWarning(app.msgs().TooltipSyncingBlocked())
		return
	}
	interruptPromote := app.isSteerBlocked(th)
	if interruptPromote && !th.Capabilities.SupportsCancel {
		app.showToastInfo(app.msgs().QueueTrayAutoSteerHint())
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
		app.scrollTimelineToLatestOnSend()
		app.bgWG.Add(1)
		go func() {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 8*time.Second)
			defer cancel()
			if _, err := app.pool.PromoteQueuedTurn(ctx, hostID, sessID, queueID, interruptPromote); err != nil {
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
			app.notifyTimeline()
			app.notifyComposer()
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
	app.submitPromptTextWithAttachments(text, nil)
}

func (app *App) submitPromptTextWithAttachments(text string, atts []protocol.ContextAttachment) {
	text = strings.TrimSpace(text)
	th := app.activeThread()
	if text == "" || th == nil {
		return
	}
	if app.isActiveHostSyncing() {
		app.showToastWarning(app.msgs().TooltipSyncingBlocked())
		return
	}
	if app.isSteerBlocked(th) {
		app.queuePromptTextWithAttachments(text, atts)
		app.scrollTimelineToLatestOnSend()
		return
	}
	if app.pool != nil {
		app.scrollTimelineToLatestOnSend()
		app.runPoolSubmitPrompt(th, text, atts)
		return
	}

	if th.Archived {
		th = app.reactivateViewingArchivedThreadOffline(th)
	}
	steered := app.isThreadRunning(th) && th.Capabilities.CanSteer
	app.nextMsgID++
	th.Messages = append(th.Messages, &timelineMessage{
		ID:             app.nextMsgID,
		Role:           protocol.RoleUser,
		Attachments:    formatContextAttachmentChips(atts),
		RawAttachments: slices.Clone(atts),
		Content:        text,
		Steered:        steered,
		Done:           true,
	})

	app.nextMsgID++
	reply := &timelineMessage{
		ID:         app.nextMsgID,
		Role:       protocol.RoleAssistant,
		ThoughtSec: "0.4",
	}
	th.Messages = append(th.Messages, reply)
	app.scrollTimelineToLatestOnSend()
	src := cannedStreamReplies[app.streamCounter%len(cannedStreamReplies)]
	app.streamCounter++

	if app.headless || app.window() == nil {
		reply.Content = src
		reply.Done = true
		if !th.Muted {
			app.sound.Play(SoundCueDone)
		}
		app.drainNextQueuedTurn(th)
		app.notifySidebar()
		app.notifyTimelineList()
		app.notifyTimeline()
		app.notifyComposer()
		return
	}

	th.Status = protocol.SessionRunning
	app.notifySidebar()
	app.notifyTimelineList()
	app.notifyTimeline()
	app.notifyComposer()
	app.bgWG.Add(1)
	go func() {
		defer app.bgWG.Done()
		var stopped atomic.Bool
		for i := 0; i < len(src); {
			if stopped.Load() {
				return
			}
			step := min(len(src)-i, 6)
			for step < len(src)-i && src[i+step]&0xC0 == 0x80 {
				step++
			}
			i += step
			partial := src[:i]
			timer := time.NewTimer(12 * time.Millisecond)
			select {
			case <-app.bgCtx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			if stopped.Load() {
				return
			}
			app.postUI(func() {
				if app.bgCtx.Err() != nil || reply.Done {
					stopped.Store(true)
					return
				}
				reply.Content = partial
				app.notifyTimeline()
			})
		}
		if app.bgCtx.Err() != nil || stopped.Load() {
			return
		}
		app.postUI(func() {
			if app.bgCtx.Err() != nil || reply.Done {
				return
			}
			reply.Done = true
			if th.Status == protocol.SessionStopped {
				return
			}
			th.Status = protocol.SessionIdle
			if !th.Muted {
				app.sound.Play(SoundCueDone)
			}
			app.drainNextQueuedTurn(th)
			app.notifySidebar()
			app.notifyTimeline()
			app.notifyComposer()
		})
	}()
}

// View mounts the retained MyGo 1.0 desktop shell once and binds reactive state
// via fine-grained signals, DynamicOn boundaries, and persistent widget state.
func (app *App) View() {
	c := ui.Current()
	if !app.motionEnabled {
		c.DisableAnimations()
	}
	if frameNow := c.Now(); !frameNow.IsZero() {
		app.lastFrameNow = frameNow
	}
	app.uiCtxMu.Lock()
	app.uiCtx = c
	app.uiCtxMu.Unlock()
	ui.OnCleanup(func() {
		app.uiCtxMu.Lock()
		if app.uiCtx == c {
			app.uiCtx = nil
			app.uiSyncScheduled.Store(false)
		}
		app.uiCtxMu.Unlock()
	})

	configurePlatformRootSurface(c)

	// Follow theme changes reactively without rebuilding the shell tree.
	ui.Effect(func() {
		app.themeRev.Get()
		spec := app.currentTheme()
		c.SetTheme(spec.UI)
		app.syncMarkdownThemes()
	})

	// Drain any pre-mount pool/async state and apply standard-mode initial
	// composer focus outside the View body (zero OwnedWrites / Untracked).
	c.Post(func() {
		app.drainAllAsyncAndSync()
	})

	// Root modal surface: receives NORMAL-mode keys with TextInputClient + TextInputOptions
	// so the OS disables CJK IME composition (NoInputMethod=true) in Vim NORMAL mode while
	// delivering single-letter modal keys and caret geometry cleanly.
	root := ui.Column().Key("skein-root").
		Style(
			style.Width(style.Fill),
			style.Height(style.Fill),
			style.Background(func() style.Color {
				app.themeRev.Get()
				app.shellRev.Get()
				if platformUseGrayscaleTextBackdrop() {
					return style.Transparent
				}
				spec := app.currentTheme()
				tb := computeTitleBarClearance(c.TitleBar().Get())
				if app.usesInsetCardChrome(tb) && !app.settingsOpen {
					return spec.Tokens.InsetFrameBg
				}
				return spec.UI.Background
			}),
		).
		Focusable().
		FocusRing(false).
		TabStop(false).
		AutoFocus().
		Ref(&app.modalRootHandle).
		OnKey(func(k ui.KeyEvent) bool {
			return app.handleRootModalInput(app.clockNow(), ui.InputEvent{
				Kind: ui.InputKeyDown, Key: k.Key, Physical: k.Physical, Code: k.Code, Mods: k.Mods, Repeat: k.Repeat,
			})
		}).
		TextInputClient(app.rootInputClient())
	if platformUseGrayscaleTextBackdrop() {
		root.Draw(func(p *ui.Painter, r ui.Rect) {
			raw := app.rawCurrentTheme()
			bg := raw.UI.Background
			tb := computeTitleBarClearance(c.TitleBar().Get())
			if app.usesInsetCardChrome(tb) && !app.settingsOpen {
				bg = raw.Tokens.InsetFrameBg
			}
			p.Fill(r, bg, 0)
		})
	}

	strictModalFn := func() bool {
		app.overlayRev.Get()
		return app.projectModalOpen.Get() || app.deleteConfirmOpen.Get() || app.securityAlert != nil
	}

	root.Children(func() {
		// App-wide Cmd/Ctrl shortcuts routed strictly through ActionRegistry.
		// Scoped inside a zero-element DynamicOn so shortcuts dynamically re-register
		// only when modal/overlay/context/keymap state changes, with zero UI rebuilds.
		type shortcutBindKey struct {
			blocked      bool
			settingsOpen bool
			vimEnabled   bool
			mode         vim.Mode
			ctx          vim.Context
			acOpen       bool
			settingsRev  uint64
		}
		ui.DynamicOn(func() shortcutBindKey {
			app.shellRev.Get()
			app.vimRev.Get()
			app.composerRev.Get()
			app.overlayRev.Get()
			sRev := app.settingsRev.Get()
			blocked := app.projectModalOpen.Get() ||
				app.deleteConfirmOpen.Get() ||
				app.securityAlert != nil ||
				app.pickerOpen.Get() ||
				app.remoteModalOpen.Get() ||
				app.archivedModalOpen.Get() ||
				ensureBool(&app.usageQuotasDrawerOpen).Get() ||
				app.accessPopoverOpen.Get() ||
				app.wherePopoverOpen.Get() ||
				app.modelPickerOpen.Get() ||
				app.commitPopoverOpen.Get() ||
				ensureBool(&app.newThreadProjPickerOpen).Get() ||
				ensureBool(&app.attachMenuOpen).Get() ||
				ensureBool(&app.peekOverlayOpen).Get() ||
				app.commandOpen ||
				app.timelineSearchOpen ||
				app.keymapEditOpen
			return shortcutBindKey{
				blocked:      blocked,
				settingsOpen: app.settingsOpen,
				vimEnabled:   app.vimEnabled,
				mode:         app.vim.Mode(),
				ctx:          app.vim.Context(),
				acOpen:       app.isComposerAutocompleteOpen(),
				settingsRev:  sRev,
			}
		}, func(k shortcutBindKey) {
			if !k.blocked {
				app.bindWindowShortcuts()
			}
		})

		ui.Column().Key("skein-shell-background").
			Style(style.Width(style.Fill), style.Height(style.Fill)).
			IgnoreInput(strictModalFn).
			AccessHidden(strictModalFn).
			Children(func() {
				shellBox := ui.Box().Key("skein-shell-stage").
					Style(
						style.Grow(1),
						style.Width(style.Fill),
						style.Dynamic(func() style.Attr {
							app.shellRev.Get()
							app.themeRev.Get()
							tb := computeTitleBarClearance(c.TitleBar().Get())
							spec := app.currentTheme()
							if app.usesInsetCardChrome(tb) && !app.settingsOpen {
								shellPad := app.shellOuterInsets(tb)
								return style.Of(
									style.Padding(shellPad.Top, shellPad.Right, shellPad.Bottom, shellPad.Left),
									style.Background(spec.Tokens.InsetFrameBg),
								)
							}
							return style.Of(
								style.Padding(0),
								style.Background(spec.Transparent),
							)
						}),
					)
				shellBox.Children(func() {
					ui.DynamicOn(func() bool {
						app.shellRev.Get()
						return app.settingsOpen
					}, func(inSettings bool) {
						if inSettings {
							app.renderSettingsShell(app.currentTheme())
						} else {
							app.renderWorkspaceStage()
						}
					})
				})
				app.renderStatusBar(app.currentTheme())
			})
	})

	spec := app.currentTheme()
	app.renderWhichKeyOverlay(spec)
	app.renderFlashStatusOverlay(spec)
	app.renderCommandBar(spec)
	app.renderPickerModal(spec)
	app.renderRemoteHostsModal(spec)
	app.renderArchivedSessionsModal(spec)
	app.renderUsageQuotasDrawer(spec)
	app.renderOpenProjectModal(spec)
	app.renderDeleteSessionConfirmModal(spec)
	app.renderKeymapRecorderModal(spec)
	app.renderPeekOverlay(spec)
	app.renderActionToast(spec)
	app.renderSecurityBlockingModal(spec)
	app.hasRenderedFrame = true
}

func (app *App) renderWorkspaceStage() {
	c := ui.Current()
	ui.Box().Key("workspace-stage").
		Style(
			style.Width(style.Fill),
			style.Height(style.Fill),
			transitionShellFade().attr(),
		).
		Children(func() {
			ui.DynamicOn(func() bool {
				app.shellRev.Get()
				return app.sidebarOpen
			}, func(open bool) {
				if open {
					ui.Split(app.sidebarWidthSig, func() {
						ui.Box().Style(
							style.Width(style.Fill),
							style.Height(style.Fill),
							style.Padding(func() style.Edges {
								app.shellRev.Get()
								if app.usesInsetCardChrome(computeTitleBarClearance(c.TitleBar().Get())) {
									return style.Pad(0, SpaceHair, 0, 0)
								}
								return style.Edges{}
							}),
						).Children(func() {
							app.renderSidebar(app.currentTheme())
						})
					}, func() {
						ui.Box().Style(
							style.Width(style.Fill),
							style.Height(style.Fill),
							style.Padding(func() style.Edges {
								app.shellRev.Get()
								if app.usesInsetCardChrome(computeTitleBarClearance(c.TitleBar().Get())) {
									return style.Pad(0, 0, 0, SpaceHair)
								}
								return style.Edges{}
							}),
						).Children(func() {
							app.renderWorkspaceArea(app.currentTheme())
						})
					}).Reset(248).Limits(ui.SplitLimits{
						FirstMin:  200,
						FirstMax:  380,
						SecondMin: 420,
					}).Style(style.Width(style.Fill), style.Height(style.Fill))

					type sidebarSplitSync struct {
						winW  float32
						width float32
						rev   uint64
					}
					lastClampedSidebarW := float32(-1)
					ui.Watch(func() sidebarSplitSync {
						return sidebarSplitSync{
							winW:  c.Size().Get().Width,
							width: app.sidebarWidthSig.Get(),
							rev:   app.shellRev.Get(),
						}
					}, func(cur, prev sidebarSplitSync) {
						if cur.winW != prev.winW || cur.rev != prev.rev {
							eff := app.effectiveSidebarWidth(cur.winW)
							app.sidebarWidth = eff
							lastClampedSidebarW = eff
							if cur.width != eff {
								app.sidebarWidthSig.Set(eff)
							}
							return
						}
						if cur.width != prev.width && prev.width != 0 {
							if cur.width == lastClampedSidebarW {
								app.sidebarWidth = cur.width
								return
							}
							lastClampedSidebarW = -1
							app.preferredSidebarWidth = clampFloat32(cur.width, 200, 380)
							app.sidebarWidth = cur.width
						}
					})
				} else {
					app.renderWorkspaceArea(app.currentTheme())
				}
			})
		})
}

func (app *App) renderWorkspaceArea(_ ThemeSpec) {
	c := ui.Current()

	wrapCenterCard := func(body func()) {
		col := ui.Column().Key("workspace-center-card").
			Style(
				style.Width(style.Fill),
				style.Height(style.Fill),
				transitionInteractiveColors().attr(),
				style.Dynamic(func() style.Attr {
					app.shellRev.Get()
					app.themeRev.Get()
					app.vimRev.Get()
					spec := app.currentTheme()
					tb := computeTitleBarClearance(c.TitleBar().Get())
					if !app.usesInsetCardChrome(tb) {
						return style.Of(
							style.Background(spec.UI.Background),
							style.Radius(0),
							style.BorderWidth(0),
						)
					}
					centerActive := app.vimEnabled && app.vim.Mode() == vim.ModeNormal &&
						(app.vim.Context() == vim.CtxChat || app.vim.Context() == vim.CtxTimeline)
					return insetPaneCardAttr(spec, tb, spec.UI.Background, centerActive)
				}),
			)
		col.Children(body)
	}

	renderCenterContent := func() {
		wrapCenterCard(func() {
			app.renderChatHeader(app.currentTheme())
			app.renderTabline(app.currentTheme())
			app.renderDiagnosticBanner(app.currentTheme())
			app.renderArchivedSessionBanner(app.currentTheme())
			app.renderEphemeralChildBanner(app.currentTheme())
			ui.Box().Style(style.Grow(1), style.Width(style.Fill)).Children(func() {
				app.renderCenterColumn(app.currentTheme())
			})
		})
	}

	type workspaceLayoutKey struct {
		zero      bool
		rightOpen bool
	}
	ui.DynamicOn(func() workspaceLayoutKey {
		app.shellRev.Get()
		app.sidebarRev.Get()
		return workspaceLayoutKey{
			zero:      len(app.projects) == 0 || app.isBootConnecting(),
			rightOpen: app.rightPanelOpen,
		}
	}, func(k workspaceLayoutKey) {
		if k.zero {
			wrapCenterCard(func() {
				app.renderChatHeader(app.currentTheme())
				app.renderDiagnosticBanner(app.currentTheme())
				ui.Box().Style(style.Grow(1), style.Width(style.Fill)).Children(func() {
					app.renderZeroProjectEmptyState(app.currentTheme())
				})
			})
			return
		}
		if k.rightOpen {
			sp := ui.Split(app.rightPanelWidthSig, func() {
				ui.Box().Style(
					style.Width(style.Fill),
					style.Height(style.Fill),
					style.Padding(func() style.Edges {
						app.shellRev.Get()
						if app.usesInsetCardChrome(computeTitleBarClearance(c.TitleBar().Get())) {
							return style.Pad(0, SpaceHair, 0, 0)
						}
						return style.Edges{}
					}),
				).Children(renderCenterContent)
			}, func() {
				ui.Box().Style(
					style.Width(style.Fill),
					style.Height(style.Fill),
					style.Padding(func() style.Edges {
						app.shellRev.Get()
						if app.usesInsetCardChrome(computeTitleBarClearance(c.TitleBar().Get())) {
							return style.Pad(0, 0, 0, SpaceHair)
						}
						return style.Edges{}
					}),
				).Children(func() {
					app.renderRightPanel(app.currentTheme())
				})
			}).Second().Reset(440)
			sp.Style(style.Width(style.Fill), style.Height(style.Fill))

			type rightSplitSync struct {
				winW     float32
				width    float32
				rev      uint64
				sidebarW float32
			}
			lastClampedRightW := float32(-1)
			ui.Watch(func() rightSplitSync {
				return rightSplitSync{
					winW:     c.Size().Get().Width,
					width:    app.rightPanelWidthSig.Get(),
					rev:      app.shellRev.Get(),
					sidebarW: app.sidebarWidthSig.Get(),
				}
			}, func(cur, prev rightSplitSync) {
				firstMin, secondMin, secondMax, eff := app.effectiveRightPanelLayout(cur.winW)
				sp.Limits(ui.SplitLimits{
					FirstMin:  firstMin,
					SecondMin: secondMin,
					SecondMax: secondMax,
				})
				if cur.winW != prev.winW || cur.rev != prev.rev || cur.sidebarW != prev.sidebarW {
					app.rightPanelWidth = eff
					lastClampedRightW = eff
					if cur.width != eff {
						app.rightPanelWidthSig.Set(eff)
					}
					return
				}
				if cur.width != prev.width && prev.width != 0 {
					if cur.width == lastClampedRightW {
						app.rightPanelWidth = cur.width
						return
					}
					lastClampedRightW = -1
					app.preferredRightPanelWidth = clampFloat32(cur.width, 300, 680)
					app.rightPanelWidth = cur.width
				}
			})
			return
		}
		renderCenterContent()
	})
}

func (app *App) renderCenterColumn(_ ThemeSpec) {
	ui.DynamicOn(func() bool {
		app.shellRev.Get()
		return app.terminalOpen
	}, func(open bool) {
		if open {
			ui.SplitVertical(app.terminalHeight, func() {
				app.renderChatPane(app.currentTheme())
			}, func() {
				app.renderTerminalDrawer(app.currentTheme())
			}).Second().Reset(210).Limits(ui.SplitLimits{
				FirstMin:  220,
				SecondMin: 120,
				SecondMax: 440,
			}).Style(style.Width(style.Fill), style.Height(style.Fill))
			return
		}
		app.renderChatPane(app.currentTheme())
	})
}

func (app *App) bindWindowShortcuts() {
	if app.isStrictModalOpen() || app.pickerOpen.Peek() || app.remoteModalOpen.Peek() || app.archivedModalOpen.Peek() || ensureBool(&app.usageQuotasDrawerOpen).Peek() || ensureBool(&app.peekOverlayOpen).Peek() || app.hasComposerNonModalPopoverOpen() || app.commandOpen || app.timelineSearchOpen || app.keymapEditOpen {
		return
	}
	curMode := app.vim.Mode()
	curCtx := app.vim.Context()
	lookupMode := curMode
	if !app.vimEnabled && curMode != vim.ModeTerminal && curMode != vim.ModeOverlay {
		lookupMode = vim.ModeInsert
	}

	contextMatches := func(bindCtx vim.Context) bool {
		if bindCtx == curCtx || bindCtx == vim.CtxGlobal {
			return true
		}
		if (curCtx == vim.CtxTimeline && bindCtx == vim.CtxChat) || (curCtx == vim.CtxChat && bindCtx == vim.CtxTimeline) {
			return true
		}
		return false
	}

	effective := app.vim.EffectiveBindings()
	explicitCtrlSeqs := make(map[string]bool)
	if runtime.GOOS != "darwin" && app.vimEnabled {
		for _, eb := range effective {
			if eb.Mode != lookupMode || !contextMatches(eb.Context) {
				continue
			}
			if strings.HasPrefix(eb.Sequence, "<C-") {
				explicitCtrlSeqs[eb.Sequence] = true
			}
		}
	}

	type shortcutSlot struct {
		mods ui.Modifiers
		key  ui.Key
	}
	registered := make(map[shortcutSlot]bool)
	registerSeq := func(eb vim.EffectiveBinding) {
		seq := eb.Sequence
		mods, key, ctrlEquiv, ok := uiKeyFromWindowChord(seq)
		if !ok {
			return
		}
		if app.isComposerAutocompleteOpen() && app.vim != nil {
			if _, ok := app.vim.LookupInContext(vim.ModeInsert, vim.CtxCompletion, vim.KeyChord(seq)); ok {
				return
			}
			if ctrlEquiv != "" {
				if _, ok := app.vim.LookupInContext(vim.ModeInsert, vim.CtxCompletion, vim.KeyChord(ctrlEquiv)); ok {
					return
				}
			}
		}
		if runtime.GOOS != "darwin" && ctrlEquiv != "" {
			// Do not let a <Cmd-x> window shortcut hijack an explicit <C-x> binding
			// in the active Mode×Context (e.g. <C-b> page-up in Timeline, <C-j> newline in Composer).
			if explicitCtrlSeqs[ctrlEquiv] {
				return
			}
			if !app.vimEnabled || curMode == vim.ModeInsert {
				switch ctrlEquiv {
				case "<C-c>", "<C-v>", "<C-x>", "<C-a>", "<C-z>", "<C-y>", "<C-w>", "<C-u>":
					return
				}
			}
		}
		slot := shortcutSlot{mods: mods, key: key}
		if registered[slot] {
			return
		}
		registered[slot] = true
		chord := vim.KeyChord(seq)
		actionID := eb.ActionID
		actionArgs := eb.Args
		ui.Shortcut(mods, key, func() {
			if app.composerCtrl != nil && (!app.vimEnabled || (app.vim.Context() == vim.CtxComposer && app.vim.Mode() == vim.ModeInsert)) {
				app.composerCtrl.syncFromEditorInInsert()
			}
			act, handled := app.vim.Dispatch(app.clockNow(), chord)
			if !handled && !app.vimEnabled && actionID != "" {
				if err := app.vim.Registry().Execute(actionID, actionArgs); err != nil {
					app.showToastError(err.Error())
				} else {
					act = actionID
					handled = true
				}
			}
			if handled {
				app.surfaceVimLastError()
				if act == vim.ActionComposerSubmit || act == vim.ActionComposerQueue || act == vim.ActionComposerSteer {
					app.syncComposerFromDraft()
				}
				app.notifyVim()
			}
		})
	}

	modeMatches := func(eb vim.EffectiveBinding) bool {
		if eb.Mode == lookupMode {
			return true
		}
		// In Standard mode (non-Vim), ActionSessionDelete is intentionally excluded from
		// ModeInsert so Vim Insert editing never mis-triggers it; expose its ModeNormal
		// binding in Standard mode where the confirmation dialog guards against accidents.
		if !app.vimEnabled && lookupMode == vim.ModeInsert && eb.Mode == vim.ModeNormal && eb.ActionID == vim.ActionSessionDelete {
			return true
		}
		return false
	}

	// Prefer context-specific bindings before global fallbacks.
	for _, passGlobal := range []bool{false, true} {
		for _, eb := range effective {
			if !modeMatches(eb) || !contextMatches(eb.Context) {
				continue
			}
			if (eb.Context == vim.CtxGlobal) != passGlobal {
				continue
			}
			if !app.vimEnabled && eb.ActionID == vim.ActionTogglePreset {
				continue
			}
			if app.settingsOpen && eb.Sequence != "<Cmd-,>" && eb.Sequence != "<Cmd-o>" && eb.Context != vim.CtxOverlay {
				continue
			}
			registerSeq(eb)
		}
	}
}

type rootInputClient struct{ app *App }

var (
	_ ui.TextInputClient  = rootInputClient{}
	_ ui.TextInputOptions = rootInputClient{}
)

func (app *App) rootInputClient() ui.TextInputClient { return rootInputClient{app} }

func (r rootInputClient) TextForRange(ui.TextInputRange) (string, ui.TextInputRange) {
	return "", ui.TextInputRange{}
}

func (r rootInputClient) Selection() ui.TextInputSelection {
	return ui.TextInputSelection{}
}

func (r rootInputClient) MarkedRange() (ui.TextInputRange, bool) {
	return ui.TextInputRange{}, false
}

func (r rootInputClient) ReplaceText(_ *ui.TextInputRange, s string) {
	if s == "" {
		return
	}
	r.app.handleRootModalInput(r.app.clockNow(), ui.InputEvent{Kind: ui.InputText, Text: s})
}

func (r rootInputClient) SetMarkedText(*ui.TextInputRange, string, ui.TextInputRange) {}

func (r rootInputClient) UnmarkText() {}

func (r rootInputClient) BoundsForRange(ui.TextInputRange) (ui.Rect, ui.TextInputRange, bool) {
	return ui.Rect{X: 0, Y: 0, W: 1, H: 16}, ui.TextInputRange{}, true
}

func (r rootInputClient) IndexForPoint(ui.Point) (int, bool) {
	return 0, false
}

func (r rootInputClient) NoInputMethod() bool {
	return r.app.vimEnabled && !r.app.vim.InputMethodEnabled()
}

func (r rootInputClient) ReadOnly() bool {
	return false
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

	if !app.IsPeekOverlayOpen() && (ev.Kind == ui.InputKeyDown || (ev.Kind == ui.InputText && ev.Text != "")) {
		app.recordUserTyping(now)
	}

	// Strict Open Project Modal gate: <Esc> dismisses, Tab cycles modal controls,
	// and unhandled root modal keys are swallowed so they never leak to workspace Vim.
	if app.projectModalOpen.Peek() {
		if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape && ev.Mods == 0 {
			if app.remoteBrowseOpen {
				app.resetRemoteDirectoryBrowser()
				app.openProjFocusPending = true
				app.notifyOverlay()
				return true
			}
			if !app.browseDirInFlight {
				app.closeOpenProjectModal(true)
			}
			return true
		}
		if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyTab {
			return false
		}
		if ev.Kind == ui.InputKeyDown || ev.Kind == ui.InputText {
			return true
		}
		return false
	}

	// Delete Session Confirmation Modal gate: <Esc> cancels without deleting, Tab cycles buttons,
	// and unhandled keys never leak to workspace Vim.
	if app.deleteConfirmOpen.Peek() {
		if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape && ev.Mods == 0 {
			app.cancelDeleteThread()
			return true
		}
		if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyTab {
			return false
		}
		if ev.Kind == ui.InputKeyDown || ev.Kind == ui.InputText {
			return true
		}
		return false
	}

	// In-place Settings gate: shortcut recorder takes priority over Settings navigation;
	// <Esc> exits back to workspace; when no text input inside Settings is focused,
	// [/], j/k, C-d/C-u, /, and : navigate Settings.
	if app.settingsOpen && !app.commandOpen && !app.pickerOpen.Peek() && !app.isFlashActive() {
		if app.keymapEditOpen {
			return app.handleKeymapRecorderInput(now, ev)
		}
		if app.IsUsageQuotasDrawerOpen() {
			if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape && ev.Mods == 0 {
				app.closeUsageQuotasDrawer()
				return true
			}
			if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyTab {
				return false
			}
			if ev.Kind == ui.InputKeyDown || ev.Kind == ui.InputText {
				return true
			}
			return false
		}
		nonModalTextFocused := app.isNonModalTextFocused()
		if ev.Kind == ui.InputKeyDown {
			if ev.Key == ui.KeyEscape && ev.Mods == 0 {
				app.closeSettings()
				return true
			}
			if !nonModalTextFocused {
				switch {
				case ev.Key == ui.KeyDown && ev.Mods == 0:
					app.scrollSettingsBy(56)
					return true
				case ev.Key == ui.KeyUp && ev.Mods == 0:
					app.scrollSettingsBy(-56)
					return true
				case ev.Key == ui.KeyPageDown || (app.vimEnabled && ev.Key == ui.KeyD && ev.Mods&ui.Ctrl != 0):
					app.scrollSettingsBy(220)
					return true
				case ev.Key == ui.KeyPageUp || (app.vimEnabled && ev.Key == ui.KeyU && ev.Mods&ui.Ctrl != 0):
					app.scrollSettingsBy(-220)
					return true
				}
			}
		}
		if app.vimEnabled && ev.Kind == ui.InputText && !nonModalTextFocused {
			colemak := app.vim.Preset() == vim.PresetColemakNEUI
			switch ev.Text {
			case "[":
				app.stepSettingsPage(-1)
				return true
			case "]":
				app.stepSettingsPage(1)
				return true
			case "/":
				app.settingsSearchHandle.Focus()
				return true
			case ":":
				app.openCommandBar()
				return true
			}
			if colemak {
				switch ev.Text {
				case "e":
					app.scrollSettingsBy(56)
					return true
				case "u":
					app.scrollSettingsBy(-56)
					return true
				case "E":
					app.scrollSettingsBy(220)
					return true
				case "U":
					app.scrollSettingsBy(-220)
					return true
				case ";":
					app.openCommandBar()
					return true
				}
			} else {
				switch ev.Text {
				case "j":
					app.scrollSettingsBy(56)
					return true
				case "k":
					app.scrollSettingsBy(-56)
					return true
				case "J":
					app.scrollSettingsBy(220)
					return true
				case "K":
					app.scrollSettingsBy(-220)
					return true
				}
			}
		}
		return false
	}

	// P1-1 Flash Jump Overlay input routing (delegated to plugins/flash.Runtime).
	if app.isFlashActive() && app.flashRuntime != nil {
		switch ev.Kind {
		case ui.InputKeyDown:
			switch ev.Key {
			case ui.KeyEscape:
				app.dropNextSpaceText = false
				_, active := app.flashRuntime.HandleKey("<Esc>")
				app.flashActive = active
				if !active {
					app.returnToNormalFocus(app.restoredOverlayContext())
				}
				app.notifyOverlay()
				app.notifyVim()
				return true
			case ui.KeyBackspace:
				app.dropNextSpaceText = false
				_, active := app.flashRuntime.HandleKey("<Backspace>")
				app.flashActive = active
				app.notifyOverlay()
				return true
			case ui.KeySpace:
				if ev.Mods == 0 {
					app.dropNextSpaceText = true
					_, active := app.flashRuntime.HandleKey("<Space>")
					app.flashActive = active
					app.notifyOverlay()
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
				_, active := app.flashRuntime.HandleKey(chord)
				app.flashActive = active
				if !active {
					break
				}
			}
			app.notifyOverlay()
			app.notifyVim()
			return true
		}
		return false
	}

	// Stacked In-Place Peek Approval Overlay gate: Esc defers, Tab/S-Tab navigate,
	// Enter opens session, y/a/d resolve for the peeked session without changing activeThreadID.
	if app.IsPeekOverlayOpen() {
		return app.handlePeekOverlayInput(now, ev)
	}

	if app.vim.Mode() == vim.ModeTerminal {
		switch ev.Kind {
		case ui.InputKeyDown:
			handled := app.terminalOnKeyHook(ev.Mods, ev.Key)
			if handled {
				app.notifyVim()
			}
			return handled
		case ui.InputText:
			if ev.Text == "" {
				return false
			}
			if !app.vimEnabled {
				if app.term == nil && app.ptyRawSink != nil {
					app.sendPTYRawBytes([]byte(ev.Text))
					return true
				}
				return false
			}
			for _, r := range ev.Text {
				prevPending := app.vim.PendingSeq()
				chord := vim.KeyChord(r)
				if r == ' ' {
					chord = "<Space>"
				}
				if prevPending != "" {
					act, ok := app.vim.Dispatch(now, chord)
					if ok && act != "" {
						app.surfaceVimLastError()
						app.cancelPTYEscapeTimer()
						app.notifyVim()
						continue
					}
					if ok && app.vim.PendingSeq() != "" {
						app.schedulePTYPrefixPassthrough(app.vim.PendingSeq())
						app.notifyVim()
						continue
					}
					app.cancelPTYEscapeTimer()
					app.vim.ClearPending()
					app.sendPTYRawBytes(ptyPrefixRawBytes(prevPending))
					app.notifyVim()
				}
				if app.term == nil && app.ptyRawSink != nil {
					app.sendPTYRawBytes([]byte(string(r)))
				}
			}
			return app.ptyRawSink != nil
		}
		return false
	}

	if ensureBool(&app.newThreadProjPickerOpen).Peek() && ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape && ev.Mods == 0 {
		app.closeNewThreadProjectPicker(true)
		return true
	}

	if app.sidebarGroupMenuOpen.Peek() && ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape && ev.Mods == 0 {
		app.closeSidebarGroupMenu()
		return true
	}

	if ensureBool(&app.sidebarHostPanelOpen).Peek() && ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape && ev.Mods == 0 {
		app.closeSidebarHostMenu()
		return true
	}

	if app.vim.Mode() == vim.ModePicker || app.vim.Mode() == vim.ModeDiffNote || app.vim.Mode() == vim.ModeCommand || app.vim.Mode() == vim.ModeOverlay {
		if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape && ev.Mods == 0 {
			if app.hasComposerNonModalPopoverOpen() {
				return app.handleComposerNonModalPopoverEscape()
			}
			app.dismissAllTransientOverlays(true)
			_, handled := app.vim.Dispatch(now, "<Esc>")
			if handled {
				app.surfaceVimLastError()
				app.notifyVim()
			}
			return handled
		}
		return false
	}

	if ev.Kind == ui.InputKeyDown &&
		isPrimaryPasteKeyEvent(ev.Key, ev.Mods) &&
		!app.isComposerInputBlocked() &&
		!app.timelineSearchOpen &&
		!app.titleEditActive &&
		!app.sidebarGroupMenuOpen.Peek() &&
		!ensureBool(&app.sidebarHostPanelOpen).Peek() &&
		!app.isNonModalTextFocused() &&
		(!app.vimEnabled || (app.vim.PendingSeq() == "" && app.vim.PendingCount() == 0)) {
		if app.tryDirectPasteAttachmentsIntoComposer() {
			if !app.vimEnabled {
				if app.vim.Context() != vim.CtxComposer || app.vim.Mode() != vim.ModeInsert {
					app.enterComposerInsert("i")
				} else if app.composerCtrl != nil {
					app.composerCtrl.Focus()
				}
			} else {
				if app.vim.Context() != vim.CtxComposer {
					app.vim.SetContext(vim.CtxComposer)
				}
				if app.composerCtrl != nil {
					app.composerCtrl.Focus()
				}
			}
			app.notifyVim()
			app.notifyComposer()
			app.notifyOverlay()
			return true
		}
	}

	if app.vim.Mode() != vim.ModeNormal && app.vim.Mode() != vim.ModeVisual && app.vim.Mode() != vim.ModeOpPending {
		if app.titleEditActive && ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape && ev.Mods == 0 {
			app.returnToNormalFocus(vim.CtxSidebar)
			return true
		}
		return false
	}

	if !app.vimEnabled {
		if ev.Kind == ui.InputKeyDown && ev.Mods == 0 {
			switch ev.Key {
			case ui.KeyEscape:
				if app.hasComposerNonModalPopoverOpen() {
					return app.handleComposerNonModalPopoverEscape()
				}
				if app.timelineSearchConfirmed != "" {
					app.timelineSearchConfirmed = ""
					app.timelineSearchQuery.Set("")
					app.timelineSearchMatchIdx = 0
					app.notifyTimeline()
					app.notifyOverlay()
					return true
				}
				return true
			case ui.KeyDown:
				app.timelineScrollBy(52)
				return true
			case ui.KeyUp:
				app.timelineScrollBy(-52)
				return true
			case ui.KeyPageDown:
				app.timelineScrollPage(0.9)
				return true
			case ui.KeyPageUp:
				app.timelineScrollPage(-0.9)
				return true
			}
		}
		return false
	}

	var handled bool
	switch ev.Kind {
	case ui.InputText:
		if ev.Text == "" {
			return false
		}
		if app.dropNextAltText {
			app.dropNextAltText = false
			return true
		}
		phys, shift := app.consumeRecentPhysicalScan(now, ev)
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
			var ok bool
			if i == 0 && phys != "" {
				_, ok = app.vim.DispatchEvent(now, vim.KeyEvent{
					LogicalKey:  logical,
					PhysicalKey: phys,
					Shift:       shift,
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
				app.surfaceVimLastError()
			}
		}

	case ui.InputKeyDown:
		app.dropNextSpaceText = false
		app.dropNextAltText = false
		wasPending := app.vim.PendingSeq() != "" || app.vim.PendingCount() > 0
		if evKey, ok := app.buildVimKeyEventFromKeyDown(now, ev); ok {
			_, handled = app.vim.DispatchEvent(now, evKey)
			if handled {
				app.surfaceVimLastError()
			}
			if handled && ev.Key == ui.KeySpace && ev.Mods == 0 {
				app.dropNextSpaceText = true
			}
			if handled && runtime.GOOS == "darwin" && ev.Mods&ui.Alt != 0 && ev.Mods&(ui.Ctrl|ui.Super) == 0 {
				app.dropNextAltText = true
			}
		}
		if !handled && ev.Key == ui.KeyEscape && ev.Mods == 0 && !wasPending &&
			app.vim.Mode() == vim.ModeNormal &&
			(app.vim.Context() == vim.CtxTimeline || app.vim.Context() == vim.CtxChat) &&
			app.timelineSearchConfirmed != "" {
			app.timelineSearchConfirmed = ""
			app.timelineSearchQuery.Set("")
			app.timelineSearchMatchIdx = 0
			app.notifyTimeline()
			app.notifyOverlay()
			handled = true
		}
		if !handled && ev.Key == ui.KeyEscape && ev.Mods == 0 {
			// Keep focus anchored on modalRootHandle in Vim NORMAL/Visual/OpPending mode
			// rather than letting MyGo's default KeyEscape handler blur focus to 0.
			handled = true
		}
		if !handled && ev.Mods == 0 {
			switch ev.Key {
			case ui.KeyDown:
				app.moveNav(1)
				handled = true
			case ui.KeyUp:
				app.moveNav(-1)
				handled = true
			case ui.KeyPageDown:
				app.timelineScrollPage(0.9)
				handled = true
			case ui.KeyPageUp:
				app.timelineScrollPage(-0.9)
				handled = true
			}
		}
	}

	if app.vim.PendingSeq() != "" {
		app.scheduleWhichKeyWakeup()
		app.scheduleTimeoutWakeup(now)
	} else {
		app.cancelWhichKeyTimer()
		app.cancelTimeoutTimer()
		app.forceWhichKey = false
	}
	if handled {
		app.notifyVim()
		app.notifyOverlay()
	}
	return handled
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
