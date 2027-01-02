package gui

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui/editor"
	"github.com/xinghe98/skein/apps/desktop/locales"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/transport/pairmodel"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

// terminalPTYConn adapts *client.PTYConn (Resize(cols, rows uint16) error)
// to MyGo terminal.Options.Conn's expected Resize(cols, rows int) error signature.
type terminalPTYConn struct {
	*client.PTYConn
}

func (a *terminalPTYConn) Resize(cols, rows int) error {
	if cols <= 0 {
		cols = 80
	}
	if rows <= 0 {
		rows = 24
	}
	return a.PTYConn.Resize(uint16(min(cols, 65535)), uint16(min(rows, 65535)))
}

type securityAlertState struct {
	HostID    string
	Host      string
	ErrorCode protocol.ErrorCode
	Expected  string
	Actual    string
	Signature string
}

type mergeConflictState struct {
	ProjectID       string
	WorktreeID      string
	Branch          string
	Strategy        string
	ConflictedFiles []string
	Message         string
}

type pendingHookEvent struct {
	Event vim.HookEvent
	Meta  map[string]string
}

const asyncDiffParseThresholdBytes = 128 * 1024

type pendingDiffParseOutcome struct {
	seq      uint64
	threadID string
	patch    string
	parsed   []editor.FilePatch
}

// canonicalWorktreeKey normalizes a session or worktree membership within a project
// so sessions with empty WorktreeID (default main checkout) and sessions explicitly
// referencing the project's IsMain worktree map to the exact same checkout bucket.
func canonicalWorktreeKey(projectID, worktreeID string, wts []protocol.WorktreeInfo) string {
	trimmed := strings.TrimSpace(worktreeID)
	if trimmed == "" {
		return "main:" + projectID
	}
	for _, wt := range wts {
		if wt.ID == trimmed && wt.IsMain {
			return "main:" + projectID
		}
	}
	return "wt:" + trimmed
}

func extractRPCStringArg(args map[string]any, keys ...string) string {
	if args == nil {
		return ""
	}
	for _, k := range keys {
		if v, ok := args[k]; ok && v != nil {
			s := strings.TrimSpace(fmt.Sprint(v))
			if s != "" && s != "<nil>" {
				return s
			}
		}
	}
	return ""
}

func extractRPCIntArg(args map[string]any, keys ...string) int {
	if args == nil {
		return 0
	}
	for _, k := range keys {
		raw, ok := args[k]
		if !ok || raw == nil {
			continue
		}
		switch v := raw.(type) {
		case int:
			return v
		case int64:
			return int(v)
		case float64:
			return int(v)
		}
	}
	return 0
}

func localizedHarnessArgLabel(args map[string]any) string {
	raw := extractRPCStringArg(args, "harness")
	if raw == "" {
		return "harness"
	}
	_, shortName := harnessMarkAndShortName(protocol.HarnessKind(strings.ToLower(raw)))
	if strings.TrimSpace(shortName) != "" {
		return shortName
	}
	return raw
}

func (app *App) localizeRPCError(err error) string {
	return localizeRPCErrorWith(app.msgs(), err)
}

func localizeRPCErrorWith(m locales.Messages, err error) string {
	if err == nil {
		return ""
	}
	var rpcErr *protocol.RPCError
	if errors.As(err, &rpcErr) && rpcErr != nil {
		switch rpcErr.ErrorCode {
		case protocol.ErrUnauthorized:
			return m.ErrUnauthorized()
		case protocol.ErrPairingExpired:
			return m.ErrPairingExpired()
		case protocol.ErrPairingInvalidCode:
			return m.ErrPairingInvalidCode(extractRPCIntArg(rpcErr.Args, "attempts_left", "attemptsLeft"))
		case protocol.ErrCertFingerprintMismatch:
			host := extractRPCStringArg(rpcErr.Args, "host")
			exp := extractRPCStringArg(rpcErr.Args, "expected")
			act := extractRPCStringArg(rpcErr.Args, "actual")
			if host != "" || act != "" {
				return m.ErrCertFingerprintMismatchDetail(host, exp, act)
			}
			return m.ErrCertFingerprintMismatch(exp)
		case protocol.ErrSessionNotFound:
			return m.ErrSessionNotFound(extractRPCStringArg(rpcErr.Args, "session_id", "sessionId"))
		case protocol.ErrSessionBusy:
			return m.ErrSessionBusy()
		case protocol.ErrHarnessUnavailable:
			harness := extractRPCStringArg(rpcErr.Args, "harness")
			reason := extractRPCStringArg(rpcErr.Args, "reason")
			if reason != "" {
				if harness == "" {
					harness = "?"
				}
				return m.ErrHarnessUnavailableDetail(harness, reason)
			}
			return m.ErrHarnessUnavailable(harness)
		case protocol.ErrCapabilityUnsupported:
			return m.ErrCapabilityUnsupported(extractRPCStringArg(rpcErr.Args, "capability"))
		case protocol.ErrWorktreeNotFound:
			return m.ErrWorktreeNotFound(extractRPCStringArg(rpcErr.Args, "worktree_id", "worktreeId"))
		case protocol.ErrGitCloneFailed:
			urlStr := extractRPCStringArg(rpcErr.Args, "url")
			reason := extractRPCStringArg(rpcErr.Args, "reason")
			if reason != "" {
				return m.ErrGitCloneFailed(urlStr, reason)
			}
			return m.ErrGitCloneFailedGeneric(urlStr)
		case protocol.ErrRelayUnreachable:
			relayURL := extractRPCStringArg(rpcErr.Args, "relay_url", "relayUrl")
			if relayURL == "" && strings.Contains(strings.ToLower(rpcErr.Message), "disconnected") {
				return m.RemoteHostDisconnectedErr()
			}
			return m.ErrRelayUnreachable(relayURL)
		case protocol.ErrRelayRouteNotFound:
			return m.ErrRelayRouteNotFound(extractRPCStringArg(rpcErr.Args, "route_id", "routeId"))
		case protocol.ErrRelayE2EEAuthFailed:
			host := extractRPCStringArg(rpcErr.Args, "host")
			exp := extractRPCStringArg(rpcErr.Args, "expected")
			act := extractRPCStringArg(rpcErr.Args, "actual")
			return m.ErrRelayE2EEAuthFailed(host, exp, act)
		case protocol.ErrWorktreeConflict:
			return m.ErrWorktreeConflict(extractRPCStringArg(rpcErr.Args, "branch"))
		case protocol.ErrWorktreeDirty:
			return m.ErrWorktreeDirty(extractRPCStringArg(rpcErr.Args, "path"))
		case protocol.ErrAntigravityPrintBlocked:
			return m.ErrAntigravityPrintBlocked()
		case protocol.ErrPeerDisabled:
			return m.ErrPeerDisabled()
		case protocol.ErrPeerHopLimitExceeded:
			return m.ErrPeerHopLimitExceeded(
				extractRPCIntArg(rpcErr.Args, "hop_depth", "hopDepth"),
				extractRPCIntArg(rpcErr.Args, "max_hop_depth", "maxHopDepth"),
			)
		case protocol.ErrPeerRateLimited:
			return m.ErrPeerRateLimited(extractRPCIntArg(rpcErr.Args, "retry_after_sec", "retryAfterSec"))
		case protocol.ErrPeerScopeDenied:
			return m.ErrPeerScopeDenied()
		case protocol.ErrPeerTargetNotWorking:
			return m.ErrPeerTargetNotWorking(extractRPCStringArg(rpcErr.Args, "status"))
		case protocol.ErrUpdateNotAvailable:
			return m.ErrUpdateNotAvailable()
		case protocol.ErrUpdateChecksumMismatch:
			return m.ErrUpdateChecksumMismatch()
		case protocol.ErrUpdateInvalidManifest:
			return m.ErrUpdateInvalidManifest()
		case protocol.ErrQuotaExhausted:
			return m.ErrQuotaExhausted()
		case protocol.ErrHarnessUpgradeInProgress:
			return m.ErrHarnessUpgradeInProgress(localizedHarnessArgLabel(rpcErr.Args))
		case protocol.ErrHarnessUpgradeBusySessions:
			active := extractRPCIntArg(rpcErr.Args, "active_sessions", "activeSessions")
			if active <= 0 {
				active = 1
			}
			return m.ErrHarnessUpgradeBusySessions(localizedHarnessArgLabel(rpcErr.Args), active)
		case protocol.ErrHarnessUpgradeUnsupported:
			return m.ErrHarnessUpgradeUnsupported(localizedHarnessArgLabel(rpcErr.Args))
		case protocol.ErrHarnessUpgradeFailed:
			return m.ErrHarnessUpgradeFailed(localizedHarnessArgLabel(rpcErr.Args))
		case protocol.ErrMethodNotFound:
			return m.ErrMethodNotFound()
		}
		if protocol.IsQuotaExhaustedRPCError(rpcErr) {
			return m.ErrQuotaExhausted()
		}
		if strings.TrimSpace(rpcErr.Message) != "" {
			return rpcErr.Message
		}
	}
	return err.Error()
}

func (app *App) enqueueActionError(err error) {
	app.enqueueActionErrorWith(app.msgs(), err)
}

func (app *App) enqueueActionErrorWith(m locales.Messages, err error) {
	if err == nil {
		return
	}
	msg := localizeRPCErrorWith(m, err)
	if strings.TrimSpace(msg) == "" {
		return
	}
	app.poolMu.Lock()
	app.pendingActionErrs = append(app.pendingActionErrs, msg)
	app.poolMu.Unlock()
}

func (app *App) drainPendingAsyncState() {
	if app.drainPendingAsyncStateCore() {
		app.settleAsyncModelPickerSuccess()
	}
}

func (app *App) settleAsyncModelPickerSuccess() {
	app.harnessSwitchInFlight = false
	app.harnessSwitcherErr = ""
	switchedSID := app.lastHarnessSwitchedSessionID
	app.lastHarnessSwitchedSessionID = ""
	var switchedTh *threadItem
	if switchedSID != "" {
		switchedTh = app.threadByID(switchedSID)
	} else {
		switchedTh = app.activeThread()
	}
	if app.clearThreadSessionErrorLocal(switchedTh) {
		app.notifyTimeline()
		app.notifyComposer()
		app.notifySidebar()
	}
	if !ensureBool(&app.modelPickerOpen).Peek() {
		return
	}
	th := app.activeThread()
	var targetHarness protocol.HarnessKind
	var modelID string
	if th != nil {
		targetHarness = th.Harness
		modelID = th.ModelLabel
	} else {
		targetHarness = app.effectiveComposerHarness()
		modelID = app.draftModel
	}
	app.finishModelPickerSelection(targetHarness, modelID)
}

func (app *App) drainPendingAsyncStateCore() bool {
	now := app.now()
	app.CheckUnreadDwellAt(now)
	if app.HasPendingAutoSummon() {
		app.tryFireAutoSummon(now, 0, true)
	}

	app.poolMu.Lock()
	activeTID := app.pendingActiveThreadID
	app.pendingActiveThreadID = ""
	clearNotes := app.pendingClearAllNotes
	app.pendingClearAllNotes = false
	removedIDs := app.pendingRemovedNoteIDs
	app.pendingRemovedNoteIDs = nil
	sendingDone := app.pendingSendingNotesDone
	app.pendingSendingNotesDone = false
	approvalDone := app.pendingApprovalDone
	app.pendingApprovalDone = false
	openProjDone := app.pendingOpenProjDone
	app.pendingOpenProjDone = false
	openProjSucceeded := app.pendingOpenProjSucceeded
	app.pendingOpenProjSucceeded = false
	clearProjDraft := app.pendingOpenProjClearDraft
	app.pendingOpenProjClearDraft = false
	openProjID := app.pendingOpenProjID
	app.pendingOpenProjID = ""
	openProjHostID := app.pendingOpenProjHostID
	app.pendingOpenProjHostID = ""
	openProjErr := app.pendingOpenProjErr
	app.pendingOpenProjErr = ""
	draftSessDone := app.pendingDraftSessionDone
	app.pendingDraftSessionDone = false
	draftCreatedSessID := app.pendingDraftCreatedSessionID
	app.pendingDraftCreatedSessionID = ""
	draftRestoreText := app.pendingDraftRestoreText
	app.pendingDraftRestoreText = ""
	draftRestoreFiles := app.pendingDraftRestoreFiles
	app.pendingDraftRestoreFiles = nil
	draftRestoreWorktree := app.pendingDraftRestoreWorktree
	app.pendingDraftRestoreWorktree = false
	draftRestoreProjID := app.pendingDraftRestoreProjID
	app.pendingDraftRestoreProjID = ""
	draftRestoreWTID := app.pendingDraftRestoreWTID
	app.pendingDraftRestoreWTID = ""
	draftRestoreWTBranch := app.pendingDraftRestoreWTBranch
	app.pendingDraftRestoreWTBranch = ""
	draftRestoreCreateWT := app.pendingDraftRestoreCreateWT
	app.pendingDraftRestoreCreateWT = false
	browseDirDone := app.pendingBrowseDirDone
	app.pendingBrowseDirDone = false
	browseDirPath := app.pendingBrowseDirPath
	app.pendingBrowseDirPath = ""
	browseDirErr := app.pendingBrowseDirErr
	app.pendingBrowseDirErr = nil
	remoteBrowseDone := app.pendingRemoteBrowseDone
	app.pendingRemoteBrowseDone = false
	remoteBrowseReqID := app.pendingRemoteBrowseReqID
	app.pendingRemoteBrowseReqID = 0
	remoteBrowseHostID := app.pendingRemoteBrowseHostID
	app.pendingRemoteBrowseHostID = ""
	remoteBrowseRes := app.pendingRemoteBrowseRes
	app.pendingRemoteBrowseRes = protocol.BrowseProjectDirsResult{}
	remoteBrowseErr := app.pendingRemoteBrowseErr
	app.pendingRemoteBrowseErr = nil
	remoteBrowseFallbackHome := app.pendingRemoteBrowseFallbackHome
	app.pendingRemoteBrowseFallbackHome = false
	remoteBrowseQuery := app.pendingRemoteBrowseQuery
	app.pendingRemoteBrowseQuery = ""
	harnessDone := app.pendingHarnessDone
	app.pendingHarnessDone = false
	harnessSucceeded := app.pendingHarnessSucceeded
	app.pendingHarnessSucceeded = false
	harnessSessionID := app.pendingHarnessSessionID
	app.pendingHarnessSessionID = ""
	harnessErr := app.pendingHarnessErr
	app.pendingHarnessErr = ""
	worktreeDone := app.pendingWorktreeDone
	app.pendingWorktreeDone = false
	worktreeSucceeded := app.pendingWorktreeSucceeded
	app.pendingWorktreeSucceeded = false
	worktreeErr := app.pendingWorktreeErr
	app.pendingWorktreeErr = ""
	refreshModelsDone := app.pendingRefreshModelsDone
	app.pendingRefreshModelsDone = false
	peerPolicyResults := app.pendingPeerPolicyResults
	app.pendingPeerPolicyResults = nil
	toasts := app.pendingToasts
	app.pendingToasts = nil
	remoteErr := app.pendingRemoteErr
	app.pendingRemoteErr = ""
	planResults := app.pendingPlanResults
	app.pendingPlanResults = nil
	errs := app.pendingActionErrs
	app.pendingActionErrs = nil
	pinReverts := app.pendingPinReverts
	app.pendingPinReverts = nil
	projectReorderReverts := app.pendingProjectReorderReverts
	app.pendingProjectReorderReverts = nil
	hooks := app.pendingHookEvents
	app.pendingHookEvents = nil
	acFilesDone := app.pendingACFilesDone
	app.pendingACFilesDone = nil
	acCommandsDone := app.pendingACCommandsDone
	app.pendingACCommandsDone = nil
	updatesOutcome := app.pendingUpdatesOutcome
	app.pendingUpdatesOutcome = nil
	desktopUpdateEvents := app.pendingDesktopUpdateEvents
	app.pendingDesktopUpdateEvents = nil
	rolesOutcome := app.pendingRolesOutcome
	app.pendingRolesOutcome = nil
	harnessesOutcomes := app.pendingHarnessesOutcomes
	app.pendingHarnessesOutcomes = nil
	app.poolMu.Unlock()

	hadAnyAsync := activeTID != "" ||
		clearNotes ||
		len(removedIDs) > 0 ||
		sendingDone ||
		approvalDone ||
		openProjDone ||
		openProjSucceeded ||
		clearProjDraft ||
		openProjID != "" ||
		openProjHostID != "" ||
		openProjErr != "" ||
		draftSessDone ||
		draftCreatedSessID != "" ||
		draftRestoreText != "" ||
		len(draftRestoreFiles) > 0 ||
		draftRestoreWorktree ||
		browseDirDone ||
		browseDirPath != "" ||
		browseDirErr != nil ||
		remoteBrowseDone ||
		harnessDone ||
		harnessSucceeded ||
		harnessErr != "" ||
		worktreeDone ||
		worktreeSucceeded ||
		worktreeErr != "" ||
		refreshModelsDone ||
		len(peerPolicyResults) > 0 ||
		len(toasts) > 0 ||
		remoteErr != "" ||
		len(planResults) > 0 ||
		len(errs) > 0 ||
		len(pinReverts) > 0 ||
		len(projectReorderReverts) > 0 ||
		len(hooks) > 0 ||
		len(acFilesDone) > 0 ||
		len(acCommandsDone) > 0 ||
		updatesOutcome != nil ||
		len(desktopUpdateEvents) > 0 ||
		rolesOutcome != nil ||
		len(harnessesOutcomes) > 0
	if !hadAnyAsync {
		return false
	}

	for _, d := range acFilesDone {
		delete(app.composerACFilesInFlight, d.key)
		if d.ok {
			if app.composerACFilesLoaded == nil {
				app.composerACFilesLoaded = make(map[string]bool)
			}
			app.composerACFilesLoaded[d.key] = true
		}
	}
	for _, d := range acCommandsDone {
		delete(app.composerACCommandsInFlight, d.key)
		if d.ok {
			if app.composerACCommandsLoaded == nil {
				app.composerACCommandsLoaded = make(map[string]bool)
			}
			app.composerACCommandsLoaded[d.key] = true
		}
	}

	if clearNotes {
		app.diffNotes = nil
		app.syncDiffAnnotations()
	} else if len(removedIDs) > 0 {
		for _, id := range removedIDs {
			app.removeInlineNote(id)
		}
	}
	if sendingDone {
		app.sendingNotes = false
	}
	if approvalDone {
		app.approvalInFlight = false
	}
	if openProjDone {
		app.openProjInFlight = false
		app.openProjCloning = false
	}
	if clearProjDraft {
		ensureString(&app.openProjDraft).Set("")
	}
	if openProjSucceeded {
		app.openProjModalErr = ""
		app.resetRemoteDirectoryBrowser()
		ensureBool(&app.projectModalOpen).Set(false)
		app.projectModalDismissedEmpty = false
		if app.settingsOpen {
			app.settingsOpen = false
			app.stopUsageAutoRefreshTicker()
		}
		targetOpenHost := strings.TrimSpace(openProjHostID)
		if targetOpenHost == "" {
			for _, pg := range app.projects {
				if pg != nil && pg.ID == openProjID {
					targetOpenHost = strings.TrimSpace(pg.HostID)
					break
				}
			}
		}
		if targetOpenHost != "" && app.effectiveSidebarHostFilter() != "" && !app.matchesSidebarHostFilter(targetOpenHost) {
			app.SetSidebarHostFilter(normalizeSidebarHostID(targetOpenHost))
		}
		if openProjID != "" {
			app.selectedProjectID = openProjID
			app.pendingFocusProjectID = openProjID
			if app.collapsedProjects != nil {
				app.collapsedProjects[openProjID] = false
			}
			for i, pg := range app.projects {
				if pg.ID == openProjID {
					app.selectProject(i)
					app.pendingFocusProjectID = ""
					break
				}
			}
		}
		app.returnToNormalFocus(vim.CtxChat)
	}
	createNavSuppressed := app.sessionCreateUserNavigatedAway || app.settingsOpen
	if draftCreatedSessID != "" {
		app.draftPendingSessionID = draftCreatedSessID
	}
	if draftSessDone {
		app.sessionCreateInFlight = false
		app.sessionCreateUserNavigatedAway = false
		app.draftStartingHarness = ""
		app.draftStartingCreatingWorktree = false
		app.draftStartingWorktreeBranch = ""
		app.draftPendingPrompt = ""
		app.draftPendingAttachments = nil
		app.draftPendingRawAttachments = nil
		app.draftPendingSessionID = ""
		if !createNavSuppressed {
			if draftRestoreText != "" && strings.TrimSpace(app.composerDraft) == "" {
				app.composerDraft = draftRestoreText
				app.syncComposerFromDraft()
				app.syncCurrentComposerDraftInMemory()
			}
			if len(draftRestoreFiles) > 0 {
				if app.composerPickedFiles == nil {
					app.composerPickedFiles = make(map[string]bool, len(draftRestoreFiles))
				}
				for _, fp := range draftRestoreFiles {
					app.composerPickedFiles[fp] = true
				}
			}
			if draftRestoreWorktree &&
				(draftRestoreProjID == "" || app.SelectedProjectID() == draftRestoreProjID) &&
				app.activeThread() == nil &&
				app.draftWorktreeID == "" &&
				app.draftWorktreeBranch == "" &&
				!app.draftCreateWorktree {
				app.draftWorktreeID = draftRestoreWTID
				app.draftWorktreeBranch = draftRestoreWTBranch
				app.draftCreateWorktree = draftRestoreCreateWT
			}
			app.focusStandardComposerIfReady()
		}
	}
	if openProjErr != "" {
		if app.projectModalOpen.Peek() {
			app.openProjModalErr = openProjErr
		} else {
			app.showToastError(openProjErr)
		}
	}
	if browseDirDone {
		app.browseDirInFlight = false
		if browseDirErr != nil {
			if errors.Is(browseDirErr, errNativeDialogUnavailable) {
				app.openProjModalErr = app.msgs().ProjectBrowseUnavailableErr()
			} else {
				app.openProjModalErr = browseDirErr.Error()
			}
			app.openProjFocusPending = true
		} else if strings.TrimSpace(browseDirPath) != "" {
			clean := filepath.Clean(strings.TrimSpace(browseDirPath))
			ensureString(&app.openProjDraft).Set(clean)
			app.submitOpenProject(clean)
		}
	}
	if remoteBrowseDone {
		if app.remoteBrowseOpen &&
			remoteBrowseReqID == app.remoteBrowseReqID &&
			remoteBrowseHostID == app.remoteBrowseHostID {
			if remoteBrowseErr != nil {
				if isRemoteBrowseUnsupportedErr(remoteBrowseErr) {
					app.remoteBrowseInFlight = false
					app.remoteBrowseUnsupported = true
					app.remoteBrowseErr = app.msgs().ProjectBrowseRemoteUnsupported()
				} else if remoteBrowseFallbackHome && isRemoteBrowseNotFoundErr(remoteBrowseErr) {
					app.fetchRemoteDirectory(app.remoteBrowseHostID, "", false)
				} else {
					app.remoteBrowseInFlight = false
					app.remoteBrowseUnsupported = false
					app.remoteBrowseErr = app.localizeRemoteBrowseError(remoteBrowseErr)
				}
			} else {
				app.remoteBrowseInFlight = false
				app.remoteBrowseErr = ""
				app.remoteBrowseUnsupported = false
				app.remoteBrowsePath = remoteBrowseRes.Path
				app.remoteBrowseParentPath = remoteBrowseRes.ParentPath
				app.remoteBrowseRoots = remoteBrowseRes.Roots
				app.remoteBrowseEntries = remoteBrowseRes.Entries
				app.remoteBrowseTruncated = remoteBrowseRes.Truncated
				app.remoteBrowseServerQuery = remoteBrowseQuery
			}
		}
	}
	if harnessDone {
		app.harnessSwitchInFlight = false
	}
	if harnessSucceeded {
		app.harnessSwitchInFlight = false
		app.harnessSwitcherErr = ""
		app.lastHarnessSwitchedSessionID = harnessSessionID
		var targetTh *threadItem
		if harnessSessionID != "" {
			targetTh = app.threadByID(harnessSessionID)
		} else {
			targetTh = app.activeThread()
		}
		app.clearThreadSessionErrorLocal(targetTh)
	}
	if harnessErr != "" {
		if ensureBool(&app.modelPickerOpen).Peek() {
			app.harnessSwitcherErr = harnessErr
		} else {
			app.showToastError(harnessErr)
		}
	}
	if worktreeDone {
		app.worktreeMoveInFlight = false
		app.worktreeMoveCreating = false
		app.worktreeMoveTargetBranch = ""
		app.worktreeMoveTargetRowKey = ""
	}
	if worktreeSucceeded {
		app.worktreeSwitcherErr = ""
		app.whereBranchQuery.Set("")
		app.whereSubmenu = ""
		app.resetWhereCreateState()
		if app.wherePopoverOpen.Peek() {
			app.wherePopoverOpen.Set(false)
			app.whereSearchWasFocused = false
			app.whereSearchFocusPending = false
			app.resetWhereKeyboardState()
			app.returnFocusFromComposerPopover()
		}
	}
	if worktreeErr != "" {
		if app.wherePopoverOpen.Peek() {
			app.worktreeSwitcherErr = worktreeErr
		} else {
			app.showToastError(worktreeErr)
		}
	}
	if refreshModelsDone {
		app.refreshModelsInFlight = false
	}
	for _, ppr := range peerPolicyResults {
		if ppr.gen != app.peerPolicySeq {
			continue
		}
		app.peerPolicyInFlight = false
		if ppr.succeeded {
			if ppr.appliedPolicy.Valid() {
				app.peerPolicyMode = ppr.appliedPolicy
			}
			if ppr.appliedAmbient.Valid() {
				app.peerAmbientMode = ppr.appliedAmbient
			}
			app.peerSteerOnConflict = ppr.appliedSteerOnConflict
			app.persistConfigUpdates([]configFieldUpdate{
				{Section: "peer", Key: "policy", Value: strconv.Quote(string(app.PeerPolicyMode()))},
				{Section: "peer", Key: "ambient", Value: strconv.Quote(string(app.PeerAmbientMode()))},
				{Section: "peer", Key: "steer_on_conflict", Value: strconv.FormatBool(app.PeerSteerOnConflict())},
			})
		} else {
			if ppr.prevPolicy.Valid() {
				app.peerPolicyMode = ppr.prevPolicy
			}
			if ppr.prevAmbient.Valid() {
				app.peerAmbientMode = ppr.prevAmbient
			}
			app.peerSteerOnConflict = ppr.prevSteerOnConflict
		}
	}
	if remoteErr != "" {
		app.remoteModalErr = remoteErr
	}
	if updatesOutcome != nil && updatesOutcome.seq == app.updatesReqSeq {
		app.updatesBusy = false
		app.updatesAction = ""
		if !updatesOutcome.checkedAt.IsZero() {
			app.updatesLastCheckedAt = updatesOutcome.checkedAt
		}
		if updatesOutcome.errText != "" {
			app.updatesErrText = updatesOutcome.errText
			app.updatesStatusText = ""
		} else {
			app.updatesErrText = ""
			if !updatesOutcome.quiet {
				app.updatesStatusText = updatesOutcome.statusText
			}
		}
	}
	if len(desktopUpdateEvents) > 0 {
		if app.applyPendingDesktopUpdateEvents(desktopUpdateEvents) {
			app.notifyShell()
		}
	}
	if rolesOutcome != nil {
		app.applyPendingRolesOutcome(rolesOutcome)
	}
	if len(harnessesOutcomes) > 0 {
		app.applyPendingHarnessesOutcomes(harnessesOutcomes)
	}
	for _, pr := range planResults {
		if app.planSavingSessionID == "" || app.planSavingSessionID == pr.sessionID {
			app.planSavingInFlight = false
			app.planSavingSessionID = ""
		}
		if pr.errText != "" {
			app.showToastError(pr.errText)
			continue
		}
		if pr.saved {
			stillOnSession := pr.sessionID != "" && app.activeThreadID == pr.sessionID
			if stillOnSession {
				app.planDirty = false
				app.planEditMode = false
				app.planEditBackup = nil
				app.planEditOrigDirty = false
				app.planInputWasFocused = false
				ensureString(&app.planNewStepDraft).Set("")
				app.returnToNormalFocus(vim.CtxDiff)
			}
			app.showToastSuccess(app.msgs().PlanRevisedToast())
		}
	}
	if activeTID != "" && !createNavSuppressed {
		app.draftProjectMode = false
		app.draftProjectExplicit = false
		app.viewingArchivedThread = nil
		app.viewingEphemeralThread = nil
		app.awaitingNewThreadID = activeTID
		app.awaitingNewThreadUntil = app.clockNow().Add(10 * time.Second)
		app.rebuildFlatThreads()
		for _, th := range app.flatThreads {
			if th.ID == activeTID {
				app.selectActiveThread(th)
				app.awaitingNewThreadID = ""
				app.awaitingNewThreadUntil = time.Time{}
				app.focusStandardComposerIfReady()
				break
			}
		}
	}
	if len(pinReverts) > 0 {
		pinReverted := false
		for _, rev := range pinReverts {
			if cur := app.threadByID(rev.sessionID); cur != nil && cur.Pinned == rev.expected {
				cur.Pinned = rev.revertTo
				pinReverted = true
			}
		}
		if pinReverted {
			app.rebuildFlatThreads()
		}
	}
	if len(projectReorderReverts) > 0 {
		reverted := false
		for _, rev := range projectReorderReverts {
			if curSeq := app.projectReorderSeqByHost[rev.hostID]; curSeq != 0 && rev.seq != curSeq {
				continue
			}
			for _, pg := range app.projects {
				if pg == nil || normalizeSidebarHostID(pg.HostID) != rev.hostID {
					continue
				}
				if prevOrder, ok := rev.prevOrders[pg.ID]; ok {
					pg.SortOrder = prevOrder
					reverted = true
				}
			}
		}
		if reverted {
			sortProjectGroupsForDisplay(app.projects)
			app.syncSelectedProjectIndex()
			app.rebuildFlatThreads()
		}
	}
	for _, item := range toasts {
		tone := item.Tone
		if item.IsError {
			tone = ToastToneDanger
		}
		app.showToastSpec(ToastSpec{Title: item.Text, Tone: tone})
	}
	if len(errs) > 0 {
		app.showToastError(errs[len(errs)-1])
	}
	for _, ev := range hooks {
		_ = app.vim.EmitHook(ev.Event, ev.Meta)
	}
	app.notifyWorkspace()
	app.notifyOverlay()
	app.notifySettings()
	return harnessSucceeded
}

func (app *App) localConnectErrorText() string {
	if app == nil {
		return ""
	}
	app.poolMu.Lock()
	errStr := app.localConnectErr
	app.poolMu.Unlock()
	return errStr
}

func (app *App) isLocalConnecting() bool {
	if app == nil {
		return false
	}
	app.poolMu.Lock()
	connecting := app.localConnectInFlight || app.bootConnecting
	app.poolMu.Unlock()
	return connecting
}

func (app *App) retryLocalConnect() {
	if app == nil || app.pool == nil {
		return
	}
	app.startLocalAutoConnect()
}

func (app *App) startLocalAutoConnect() {
	if app.pool == nil {
		return
	}
	app.poolMu.Lock()
	if app.localConnectInFlight {
		app.poolMu.Unlock()
		return
	}
	app.localConnectInFlight = true
	app.bootConnecting = true
	app.localConnectErr = ""
	app.poolMu.Unlock()
	app.poolDirty.Store(true)
	app.invalidateUI()

	app.bgWG.Add(1)
	go func() {
		defer app.bgWG.Done()
		ctx, cancel := context.WithTimeout(app.bgCtx, 15*time.Second)
		defer cancel()

		hs, err := app.pool.ConnectLocal(ctx, app.homeDir, true, nil)
		if err != nil {
			app.poolMu.Lock()
			app.localConnectInFlight = false
			app.localConnectErr = err.Error()
			app.bootConnecting = false
			app.poolMu.Unlock()
			app.poolDirty.Store(true)
			app.invalidateUI()
			return
		}

		app.poolMu.Lock()
		app.localConnectErr = ""
		app.poolMu.Unlock()
		app.refreshHostWorkspace(app.bgCtx, hs.Host.ID)
		app.poolMu.Lock()
		app.localConnectInFlight = false
		app.bootConnecting = false
		app.poolMu.Unlock()
		app.poolDirty.Store(true)
		app.invalidateUI()
	}()
}

func (app *App) refreshOpenedProjectAsync(hostID, projectID string) {
	hid := strings.TrimSpace(hostID)
	pid := strings.TrimSpace(projectID)
	if app.pool == nil || hid == "" || pid == "" || app.bgCtx == nil || app.bgCtx.Err() != nil {
		return
	}
	app.bgWG.Add(1)
	go func() {
		defer app.bgWG.Done()
		callCtx, cancel := context.WithTimeout(app.bgCtx, 15*time.Second)
		defer cancel()

		var wg sync.WaitGroup
		wg.Add(3)

		// 1. Hydrate worktrees for this newly opened project only (reusing inline worktrees
		// when OpenProject already populated them) and fetch per-worktree diffs best-effort
		// for Git-tracked repositories only.
		go func() {
			defer wg.Done()
			wts := app.pool.ProjectWorktrees(pid)
			if len(wts) == 0 {
				var err error
				wts, err = app.pool.ListWorktrees(callCtx, hid, pid)
				if err != nil {
					return
				}
			}
			if !app.pool.Snapshot().IsGitProject(pid) {
				return
			}
			if _, hasBranches := app.pool.ProjectBranches(pid); !hasBranches && callCtx.Err() == nil {
				_, _ = app.pool.ListBranches(callCtx, hid, pid)
			}
			sem := make(chan struct{}, 6)
			var diffWG sync.WaitGroup
			for _, wt := range wts {
				wtID := strings.TrimSpace(wt.ID)
				if wtID == "" || callCtx.Err() != nil {
					continue
				}
				diffWG.Add(1)
				sem <- struct{}{}
				go func(worktreeID string) {
					defer diffWG.Done()
					defer func() { <-sem }()
					_, _ = app.pool.DiffWorktree(callCtx, hid, worktreeID)
				}(wtID)
			}
			diffWG.Wait()
		}()

		// 2. Hydrate sessions scoped only to the newly opened project.
		go func() {
			defer wg.Done()
			_, _ = app.pool.ListSessions(callCtx, hid, pid, false)
		}()

		// 3. Hydrate project peer mailbox messages best-effort.
		go func() {
			defer wg.Done()
			_, _ = app.pool.ListPeerMessages(callCtx, hid, protocol.PeerMessagesParams{
				ProjectID: pid,
				Limit:     100,
			})
		}()

		wg.Wait()
		app.poolDirty.Store(true)
		app.invalidateUI()
	}()
}

func (app *App) refreshHostWorkspace(ctx context.Context, hostID string) {
	trimmed := strings.TrimSpace(hostID)
	if app.pool == nil || trimmed == "" {
		return
	}
	app.beginHostSync(trimmed)
	defer func() {
		app.endHostSync(trimmed)
		app.poolDirty.Store(true)
		app.invalidateUI()
	}()
	callCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()

	_ = app.pool.HydrateHostWorkspace(callCtx, trimmed)
}

func (app *App) beginHostSync(hostID string) {
	if app == nil {
		return
	}
	hid := strings.TrimSpace(hostID)
	if hid == "" {
		return
	}
	app.poolMu.Lock()
	if app.hydratingHostOps == nil {
		app.hydratingHostOps = make(map[string]int)
	}
	app.hydratingHostOps[hid]++
	app.poolMu.Unlock()
}

func (app *App) endHostSync(hostID string) {
	if app == nil {
		return
	}
	hid := strings.TrimSpace(hostID)
	if hid == "" {
		return
	}
	app.poolMu.Lock()
	if n := app.hydratingHostOps[hid]; n > 1 {
		app.hydratingHostOps[hid] = n - 1
	} else {
		delete(app.hydratingHostOps, hid)
	}
	app.poolMu.Unlock()
}

func (app *App) isHostSyncInFlight(hostID string) bool {
	if app == nil {
		return false
	}
	hid := strings.TrimSpace(hostID)
	app.poolMu.Lock()
	inFlight := app.bootConnecting || (hid != "" && app.hydratingHostOps[hid] > 0)
	app.poolMu.Unlock()
	return inFlight
}

func (app *App) isHostHookBaselined(hostID string) bool {
	if app == nil {
		return false
	}
	if app.pool == nil {
		return true
	}
	hid := strings.TrimSpace(hostID)
	if hid != "" {
		return app.hookBaselinedHosts[hid]
	}
	if len(app.hosts) == 1 {
		return app.hookBaselinedHosts[strings.TrimSpace(app.hosts[0].Host.ID)]
	}
	return app.hookBaselinedHosts[""]
}

func (app *App) clearThreadHydrateBackoff(sessionID string) {
	if app == nil {
		return
	}
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		return
	}
	app.poolMu.Lock()
	delete(app.hydrateRetryAfter, sid)
	app.poolMu.Unlock()
}

func (app *App) ensureThreadTimelineHydrated(th *threadItem) {
	if app.pool == nil || th == nil || app.bgCtx == nil || app.bgCtx.Err() != nil {
		return
	}
	sid := strings.TrimSpace(th.ID)
	if sid == "" {
		return
	}
	hid := strings.TrimSpace(th.HostID)
	if hid == "" {
		if pg := app.projectByID(th.ProjectID); pg != nil {
			hid = strings.TrimSpace(pg.HostID)
		}
	}
	hid = strings.TrimSpace(app.resolvePoolHostID(hid))
	if hid != "" {
		if _, ok := app.pool.HostState(hid); !ok {
			if pg := app.projectByID(th.ProjectID); pg != nil && strings.TrimSpace(pg.HostID) != "" {
				cand := strings.TrimSpace(app.resolvePoolHostID(strings.TrimSpace(pg.HostID)))
				if _, okCand := app.pool.HostState(cand); okCand {
					hid = cand
				}
			}
		}
	}
	if hid == "" {
		hid = strings.TrimSpace(app.resolvePoolHostID(app.activeHostID()))
	}
	if hid == "" {
		return
	}
	needsArchivedHydrate := th.Archived && !app.pool.IsSessionTimelineBackfilled(sid)
	needsEphemeralHydrate := th.Ephemeral && len(th.Messages) == 0 && !app.pool.IsSessionTimelineBackfilled(sid)
	if !th.TimelineIncomplete && !needsArchivedHydrate && !needsEphemeralHydrate && !app.pool.NeedsSessionTimelineBackfill(sid) {
		return
	}
	app.poolMu.Lock()
	if app.hydratingThreads == nil {
		app.hydratingThreads = make(map[string]bool)
	}
	if app.hydratingThreads[sid] {
		app.poolMu.Unlock()
		return
	}
	if retryAt, hasBackoff := app.hydrateRetryAfter[sid]; hasBackoff && time.Now().Before(retryAt) {
		app.poolMu.Unlock()
		return
	}
	delete(app.hydrateRetryAfter, sid)
	app.hydratingThreads[sid] = true
	app.poolMu.Unlock()

	app.bgWG.Add(1)
	go func() {
		defer app.bgWG.Done()
		cleaned := false
		defer func() {
			if !cleaned {
				app.poolMu.Lock()
				delete(app.hydratingThreads, sid)
				app.poolMu.Unlock()
			}
		}()
		callCtx, cancel := context.WithTimeout(app.bgCtx, 30*time.Second)
		defer cancel()
		err := app.pool.HydrateSessionTimeline(callCtx, hid, sid)
		app.poolMu.Lock()
		delete(app.hydratingThreads, sid)
		if err != nil {
			if app.hydrateRetryAfter == nil {
				app.hydrateRetryAfter = make(map[string]time.Time)
			}
			app.hydrateRetryAfter[sid] = time.Now().Add(time.Second)
		} else {
			delete(app.hydrateRetryAfter, sid)
		}
		cleaned = true
		app.poolMu.Unlock()
		app.poolDirty.Store(true)
		app.invalidateUI()
	}()
}

func (app *App) hasLocalConnectStateDrift() bool {
	if app == nil {
		return false
	}
	app.poolMu.Lock()
	drift := app.bootConnecting != app.lastSyncedBootConnecting ||
		app.localConnectInFlight != app.lastSyncedLocalConnectInFlight ||
		app.localConnectErr != app.lastSyncedLocalConnectErr
	app.poolMu.Unlock()
	return drift
}

func (app *App) syncFromPoolIfNeeded() {
	if app.pool == nil {
		return
	}
	// Always sync when dirty, unsynced, or when local boot/connect status transitioned.
	if app.poolDirty.Swap(false) || !app.poolEverSynced || app.hasLocalConnectStateDrift() {
		app.syncFromPool()
	}
}

// SyncFromPool immediately pulls the latest snapshot from the attached *client.Pool.
func (app *App) SyncFromPool() {
	app.syncFromPool()
}

type sidebarThreadMeta struct {
	projectID           string
	projectName         string
	iconHash            string
	hostID              string
	hostCapsule         string
	parentSessionID     string
	worktreeID          string
	branch              string
	isMainWT            bool
	sharedWorktreeCount int
	title               string
	age                 string
	lastCompletedMs     int64
	status              protocol.SessionStatus
	running             bool
	backgroundSubagents int
	backgroundTools     int
	unread              bool
	muted               bool
	pinned              bool
	additions           int
	deletions           int
	hasPendingAppr      bool
	apprID              string
	apprSummary         string
	hasLastErr          bool
	lastErrCode         protocol.ErrorCode
	lastErrMsg          string
	overlapCount        int
	harness             protocol.HarnessKind
	lastTurnHarness     protocol.HarnessKind
	usedHarnessesKey    string
	role                string
	ephemeral           bool
	modelLabel          string
	effort              string
	accessMode          protocol.AccessMode
}

type activeThreadHeaderMeta struct {
	projectID       string
	projectName     string
	hostID          string
	hostCapsule     string
	parentSessionID string
	title           string
	pinned          bool
	archived        bool
	additions       int
	deletions       int
	branch          string
	worktreeID      string
}

type activeThreadComposerMeta struct {
	status              protocol.SessionStatus
	running             bool
	capabilities        protocol.Capabilities
	harness             protocol.HarnessKind
	lastTurnHarness     protocol.HarnessKind
	usedHarnessesKey    string
	role                string
	ephemeral           bool
	modelLabel          string
	effort              string
	accessMode          protocol.AccessMode
	worktreeID          string
	branch              string
	sharedWorktreeCount int
	queuedCount         int
	hasPendingAppr      bool
	apprID              string
	hasLastErr          bool
	overlapCount        int
	ctxValid            bool
	ctxUsedTokens       int64
	ctxMaxTokens        int64
	ctxLevel            client.ContextUsageLevel
	ctxIsLive           bool
}

type activeThreadTimelineMeta struct {
	status              protocol.SessionStatus
	running             bool
	backgroundSubagents int
	backgroundTools     int
	queuedCount         int
	hasPendingAppr bool
	apprID         string
	apprSummary    string
	hasLastErr     bool
	lastErrCode    protocol.ErrorCode
	lastErrMsg     string
	overlapCount   int
	title          string
	harness        protocol.HarnessKind
	modelLabel     string
	effort         string
	accessMode     protocol.AccessMode
	branch         string
	additions      int
	deletions      int
	presenceTool   string
	presenceFiles  int
}

type activeThreadMetaSnapshot struct {
	header   activeThreadHeaderMeta
	composer activeThreadComposerMeta
	timeline activeThreadTimelineMeta
}

func captureSidebarThreadMeta(th *threadItem) sidebarThreadMeta {
	if th == nil {
		return sidebarThreadMeta{}
	}
	meta := sidebarThreadMeta{
		projectID:           th.ProjectID,
		projectName:         th.ProjectName,
		iconHash:            th.IconHash,
		hostID:              th.HostID,
		hostCapsule:         th.HostCapsule,
		parentSessionID:     th.ParentSessionID,
		worktreeID:          th.WorktreeID,
		branch:              th.SourceBranch(),
		isMainWT:            th.IsMainWorktree,
		sharedWorktreeCount: th.SharedWorktreeCount,
		title:               th.Title,
		age:                 th.Age,
		lastCompletedMs:     timeUnixMilliOrZero(th.effectiveCompletedAt()),
		status:              th.Status,
		running:             isThreadRunningItem(th),
		backgroundSubagents: th.BackgroundSubagents,
		backgroundTools:     th.BackgroundTools,
		unread:              th.Unread,
		muted:               th.Muted,
		pinned:              th.Pinned,
		additions:           th.Additions,
		deletions:           th.Deletions,
		hasPendingAppr:      th.PendingApproval != nil,
		hasLastErr:          th.LastError != nil,
		overlapCount:        th.OverlapCount,
		harness:             th.Harness,
		lastTurnHarness:     th.effectiveLastTurnHarness(),
		usedHarnessesKey:    th.displayHarnessesKey(),
		role:                th.Role,
		ephemeral:           th.Ephemeral,
		modelLabel:          th.ModelLabel,
		effort:              th.ReasoningEffort,
		accessMode:          th.AccessMode,
	}
	if th.PendingApproval != nil {
		meta.apprID = th.PendingApproval.ApprovalID
		meta.apprSummary = approvalRequestSummary(th.PendingApproval)
	}
	if th.LastError != nil {
		meta.lastErrCode = th.LastError.Error.ErrorCode
		meta.lastErrMsg = th.LastError.Error.Message
	}
	return meta
}

func captureActiveThreadMeta(th *threadItem) activeThreadMetaSnapshot {
	if th == nil {
		return activeThreadMetaSnapshot{}
	}
	running := isThreadRunningItem(th)
	branch := th.SourceBranch()
	apprID := ""
	apprSummary := ""
	if th.PendingApproval != nil {
		apprID = th.PendingApproval.ApprovalID
		apprSummary = approvalRequestSummary(th.PendingApproval)
	}
	var lastErrCode protocol.ErrorCode
	lastErrMsg := ""
	if th.LastError != nil {
		lastErrCode = th.LastError.Error.ErrorCode
		lastErrMsg = th.LastError.Error.Message
	}
	var ctxValid, ctxIsLive bool
	var ctxUsed, ctxMax int64
	var ctxLevel client.ContextUsageLevel
	if th.ContextUsage != nil && th.ContextUsage.Valid() {
		ctxValid = true
		ctxUsed = th.ContextUsage.UsedTokens
		ctxMax = th.ContextUsage.MaxTokens
		ctxLevel = th.ContextUsage.Level
		ctxIsLive = th.ContextUsage.IsLive
	}
	presenceTool := ""
	presenceFiles := 0
	if th.PeerPresence != nil {
		presenceTool = th.PeerPresence.ActiveTool
		presenceFiles = len(th.PeerPresence.TouchedFiles)
	}
	return activeThreadMetaSnapshot{
		header: activeThreadHeaderMeta{
			projectID:       th.ProjectID,
			projectName:     th.ProjectName,
			hostID:          th.HostID,
			hostCapsule:     th.HostCapsule,
			parentSessionID: th.ParentSessionID,
			title:           th.Title,
			pinned:          th.Pinned,
			archived:        th.Archived,
			additions:       th.Additions,
			deletions:       th.Deletions,
			branch:          branch,
			worktreeID:      th.WorktreeID,
		},
		composer: activeThreadComposerMeta{
			status:              th.Status,
			running:             running,
			capabilities:        th.Capabilities,
			harness:             th.Harness,
			modelLabel:          th.ModelLabel,
			effort:              th.ReasoningEffort,
			accessMode:          th.AccessMode,
			worktreeID:          th.WorktreeID,
			branch:              branch,
			sharedWorktreeCount: th.SharedWorktreeCount,
			queuedCount:         len(th.QueuedTurns),
			hasPendingAppr:      th.PendingApproval != nil,
			apprID:              apprID,
			hasLastErr:          th.LastError != nil,
			overlapCount:        th.OverlapCount,
			ctxValid:            ctxValid,
			ctxUsedTokens:       ctxUsed,
			ctxMaxTokens:        ctxMax,
			ctxLevel:            ctxLevel,
			ctxIsLive:           ctxIsLive,
		},
		timeline: activeThreadTimelineMeta{
			status:              th.Status,
			running:             running,
			backgroundSubagents: th.BackgroundSubagents,
			backgroundTools:     th.BackgroundTools,
			queuedCount:         len(th.QueuedTurns),
			hasPendingAppr: th.PendingApproval != nil,
			apprID:         apprID,
			apprSummary:    apprSummary,
			hasLastErr:     th.LastError != nil,
			lastErrCode:    lastErrCode,
			lastErrMsg:     lastErrMsg,
			overlapCount:   th.OverlapCount,
			title:          th.Title,
			harness:        th.Harness,
			modelLabel:     th.ModelLabel,
			effort:         th.ReasoningEffort,
			accessMode:     th.AccessMode,
			branch:         branch,
			additions:      th.Additions,
			deletions:      th.Deletions,
			presenceTool:   presenceTool,
			presenceFiles:  presenceFiles,
		},
	}
}

func hostsStateChanged(prev, next []client.HostState) bool {
	if len(prev) != len(next) {
		return true
	}
	for i := range prev {
		a, b := prev[i], next[i]
		if a.Host.ID != b.Host.ID ||
			a.Host.Name != b.Host.Name ||
			a.Host.Mode != b.Host.Mode ||
			a.Host.Address != b.Host.Address ||
			a.Host.Connected != b.Host.Connected ||
			a.Host.DaemonVersion != b.Host.DaemonVersion ||
			a.ActiveMode != b.ActiveMode ||
			a.Phase != b.Phase ||
			a.ReconnectFailures != b.ReconnectFailures {
			return true
		}
		if (a.Phase == client.PhaseSyncingSeq || b.Phase == client.PhaseSyncingSeq) &&
			(a.SyncLocalSeq != b.SyncLocalSeq || a.SyncTargetSeq != b.SyncTargetSeq) {
			return true
		}
		if (a.LastError == nil) != (b.LastError == nil) {
			return true
		}
		if a.LastError != nil && (a.LastError.ErrorCode != b.LastError.ErrorCode || a.LastError.Message != b.LastError.Message) {
			return true
		}
		if len(a.Harnesses) != len(b.Harnesses) {
			return true
		}
		for j := range a.Harnesses {
			ha, hb := a.Harnesses[j], b.Harnesses[j]
			if ha.Kind != hb.Kind ||
				ha.Available != hb.Available ||
				ha.DisplayName != hb.DisplayName ||
				ha.Version != hb.Version ||
				ha.BinaryPath != hb.BinaryPath ||
				ha.CatalogStatus != hb.CatalogStatus ||
				ha.CatalogError != hb.CatalogError ||
				len(ha.Models) != len(hb.Models) {
				return true
			}
		}
		if !harnessUpgradeStatesEqual(a.HarnessUpgrades, b.HarnessUpgrades) {
			return true
		}
		if a.UpdatesDir != b.UpdatesDir || a.UpdatesURL != b.UpdatesURL || !appUpdateReleasesEqual(a.HostedUpdates, b.HostedUpdates) {
			return true
		}
		if !resolvedModelRolesEqual(a.Roles, b.Roles) {
			return true
		}
	}
	return false
}

func harnessUpgradeStatesEqual(a, b []protocol.HarnessUpgradeState) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		sa, sb := a[i], b[i]
		if sa.Kind != sb.Kind ||
			sa.Phase != sb.Phase ||
			sa.CheckStatus != sb.CheckStatus ||
			sa.SupportsCheck != sb.SupportsCheck ||
			sa.SupportsUpgrade != sb.SupportsUpgrade ||
			sa.Method != sb.Method ||
			sa.CommandPreview != sb.CommandPreview ||
			sa.CurrentVersion != sb.CurrentVersion ||
			sa.LatestVersion != sb.LatestVersion ||
			sa.PreviousVersion != sb.PreviousVersion ||
			sa.ActiveSessions != sb.ActiveSessions ||
			sa.OutputTail != sb.OutputTail ||
			sa.ErrorCode != sb.ErrorCode ||
			sa.ErrorMessage != sb.ErrorMessage ||
			!sa.UpdatedAt.Equal(sb.UpdatedAt) {
			return false
		}
	}
	return true
}

func resolvedModelRolesEqual(a, b []protocol.ResolvedModelRole) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		ra, rb := a[i], b[i]
		if ra.Name != rb.Name ||
			ra.Builtin != rb.Builtin ||
			ra.Configured != rb.Configured ||
			ra.Target != rb.Target ||
			ra.EffectiveTarget != rb.EffectiveTarget ||
			ra.FallbackUsed != rb.FallbackUsed ||
			ra.Available != rb.Available ||
			ra.UnavailableReason != rb.UnavailableReason ||
			ra.AccessMode != rb.AccessMode ||
			ra.When != rb.When ||
			ra.Ephemeral != rb.Ephemeral ||
			!slices.Equal(ra.Fallback, rb.Fallback) {
			return false
		}
	}
	return true
}

func appUpdateReleasesEqual(a, b []protocol.AppUpdateRelease) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		ra, rb := a[i], b[i]
		if ra.Target != rb.Target ||
			ra.Channel != rb.Channel ||
			ra.ReleaseID != rb.ReleaseID ||
			ra.VersionName != rb.VersionName ||
			ra.VersionCode != rb.VersionCode ||
			ra.MinAndroidSDK != rb.MinAndroidSDK ||
			ra.FileName != rb.FileName ||
			ra.SizeBytes != rb.SizeBytes ||
			ra.SHA256 != rb.SHA256 ||
			ra.SigningCertSHA256 != rb.SigningCertSHA256 ||
			ra.GitCommit != rb.GitCommit ||
			!ra.BuiltAt.Equal(rb.BuiltAt) ||
			ra.Notes != rb.Notes ||
			ra.Source != rb.Source ||
			ra.ExternalURL != rb.ExternalURL {
			return false
		}
	}
	return true
}

func projectsListChanged(prev, next []*projectGroup) bool {
	if len(prev) != len(next) {
		return true
	}
	for i := range prev {
		a, b := prev[i], next[i]
		if a == nil || b == nil {
			if a != b {
				return true
			}
			continue
		}
		if a.ID != b.ID ||
			a.HostID != b.HostID ||
			a.Name != b.Name ||
			a.HostCapsule != b.HostCapsule ||
			a.RootPath != b.RootPath ||
			a.DefaultBranch != b.DefaultBranch ||
			a.WorkspaceKind != b.WorkspaceKind ||
			a.IconHash != b.IconHash ||
			a.SortOrder != b.SortOrder ||
			len(a.Worktrees) != len(b.Worktrees) ||
			len(a.Branches) != len(b.Branches) {
			return true
		}
		for j := range a.Worktrees {
			wa, wb := a.Worktrees[j], b.Worktrees[j]
			if wa.ID != wb.ID || wa.Name != wb.Name || wa.Path != wb.Path || wa.Branch != wb.Branch ||
				wa.BaseBranch != wb.BaseBranch || wa.IsMain != wb.IsMain || wa.Dirty != wb.Dirty ||
				wa.Additions != wb.Additions || wa.Deletions != wb.Deletions || wa.ChangedFiles != wb.ChangedFiles {
				return true
			}
		}
		for j := range a.Branches {
			if a.Branches[j].Name != b.Branches[j].Name || a.Branches[j].WorktreeID != b.Branches[j].WorktreeID {
				return true
			}
		}
	}
	return false
}

func collectThreadIDs(list []*threadItem) []string {
	if len(list) == 0 {
		return nil
	}
	out := make([]string, len(list))
	for i, th := range list {
		if th != nil {
			out[i] = th.ID
		}
	}
	return out
}

func threadIDOrderEqual(prev []string, next []*threadItem) bool {
	if len(prev) != len(next) {
		return false
	}
	for i, id := range prev {
		if next[i] == nil || next[i].ID != id {
			return false
		}
	}
	return true
}

func timelineMessageIDsMatch(prevIDs []int, next []*timelineMessage) bool {
	if len(prevIDs) != len(next) {
		return false
	}
	for i, id := range prevIDs {
		if next[i] == nil || next[i].ID != id {
			return false
		}
	}
	return true
}

func diffFileStatsEqual(a, b []protocol.DiffFileStat) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Path != b[i].Path ||
			a[i].OldPath != b[i].OldPath ||
			a[i].Status != b[i].Status ||
			a[i].Additions != b[i].Additions ||
			a[i].Deletions != b[i].Deletions ||
			a[i].Binary != b[i].Binary ||
			a[i].SizeBytes != b[i].SizeBytes ||
			a[i].Category != b[i].Category ||
			a[i].BackupID != b[i].BackupID {
			return false
		}
	}
	return true
}

func planStepsEqual(a, b []protocol.PlanStep) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func isTransientPendingTimelineMessage(pm *timelineMessage) bool {
	if pm == nil || pm.IsOptimistic {
		return true
	}
	if strings.HasPrefix(pm.MsgKey, "turn-pending-") {
		return true
	}
	if pm.TurnID == "" && (strings.HasPrefix(pm.MsgKey, "thought-") || strings.HasPrefix(pm.MsgKey, "tool-")) {
		return true
	}
	return false
}

func findOverlappingTimelineMessage(pm *timelineMessage, current []*timelineMessage) int {
	if pm == nil {
		return -1
	}
	for i, nm := range current {
		if nm == nil || (pm.PeerCard != nil) != (nm.PeerCard != nil) {
			continue
		}
		if pm.PeerCard != nil && nm.PeerCard != nil {
			pid := strings.TrimSpace(pm.PeerCard.MessageID)
			nid := strings.TrimSpace(nm.PeerCard.MessageID)
			if pid != "" && nid != "" && pid == nid {
				return i
			}
		}
		if pm.MsgKey != "" && nm.MsgKey != "" && pm.MsgKey == nm.MsgKey {
			return i
		}
		if pm.ID != 0 && nm.ID != 0 && pm.ID == nm.ID && pm.Role == nm.Role {
			return i
		}
	}
	pTurn := strings.TrimSpace(pm.TurnID)
	pContent := strings.TrimSpace(pm.Content)
	for i, nm := range current {
		if nm == nil || nm.IsOptimistic || (pm.PeerCard != nil) != (nm.PeerCard != nil) {
			continue
		}
		if pm.PeerCard != nil && nm.PeerCard != nil {
			pid := strings.TrimSpace(pm.PeerCard.MessageID)
			nid := strings.TrimSpace(nm.PeerCard.MessageID)
			if pid != "" && nid != "" && pid != nid {
				continue
			}
		}
		nTurn := strings.TrimSpace(nm.TurnID)
		if pTurn != "" && nTurn != "" {
			if pTurn != nTurn || pm.Role != nm.Role {
				continue
			}
			if pm.Role == protocol.RoleUser {
				if pContent == strings.TrimSpace(nm.Content) {
					return i
				}
				continue
			}
			if pm.MsgKey != "" && nm.MsgKey != "" && pm.MsgKey != nm.MsgKey &&
				!strings.HasPrefix(nm.MsgKey, "turn-pending-") {
				continue
			}
			return i
		}
		if pm.Role == nm.Role && pContent != "" && pContent == strings.TrimSpace(nm.Content) {
			return i
		}
	}
	return -1
}

// mergePreservedTimelineMessages preserves non-overlapping historical messages from
// older ahead of (or anchored within) current while a timeline snapshot is transiently
// incomplete (e.g. immediately after promoting an archived thread before events.replay
// finishes catching up), preventing previously hydrated history from flickering away.
func mergePreservedTimelineMessages(older, current []*timelineMessage) []*timelineMessage {
	if len(older) == 0 {
		return current
	}
	if len(current) == 0 {
		return append([]*timelineMessage(nil), older...)
	}
	var leading []*timelineMessage
	afterIdx := make(map[int][]*timelineMessage)
	lastMatched := -1
	preservedCount := 0

	for _, pm := range older {
		if isTransientPendingTimelineMessage(pm) {
			continue
		}
		if ci := findOverlappingTimelineMessage(pm, current); ci >= 0 {
			if ci > lastMatched {
				lastMatched = ci
			}
			continue
		}
		cp := *pm
		preservedCount++
		if lastMatched < 0 {
			leading = append(leading, &cp)
		} else {
			afterIdx[lastMatched] = append(afterIdx[lastMatched], &cp)
		}
	}
	if preservedCount == 0 {
		return current
	}
	out := make([]*timelineMessage, 0, len(current)+preservedCount)
	out = append(out, leading...)
	for i, nm := range current {
		out = append(out, nm)
		if extras := afterIdx[i]; len(extras) > 0 {
			out = append(out, extras...)
		}
	}
	return out
}

func (app *App) syncFromPool() {
	if app.pool == nil {
		return
	}
	wasSynced := app.poolEverSynced
	wasUsingLivePool := app.usingLivePool
	app.poolMu.Lock()
	curBootConnecting := app.bootConnecting
	curLocalConnectInFlight := app.localConnectInFlight
	curLocalConnectErr := app.localConnectErr
	app.poolMu.Unlock()
	bootConnectingChanged := curBootConnecting != app.lastSyncedBootConnecting
	localConnectChanged := bootConnectingChanged ||
		curLocalConnectInFlight != app.lastSyncedLocalConnectInFlight ||
		curLocalConnectErr != app.lastSyncedLocalConnectErr
	app.lastSyncedBootConnecting = curBootConnecting
	app.lastSyncedLocalConnectInFlight = curLocalConnectInFlight
	app.lastSyncedLocalConnectErr = curLocalConnectErr

	prevHosts := app.hosts
	prevProjects := app.projects
	prevFlatOrder := collectThreadIDs(app.flatThreads)
	prevPeerPolicyMode := app.peerPolicyMode
	prevPeerAmbientMode := app.peerAmbientMode
	prevPeerSteer := app.peerSteerOnConflict
	prevSecSig := ""
	if app.securityAlert != nil {
		prevSecSig = app.securityAlert.Signature
	}

	app.poolEverSynced = true
	snap, currentRevs := app.pool.SnapshotDelta(app.syncedSessionRevs)
	hostsChanged := hostsStateChanged(prevHosts, snap.Hosts)

	prevHostPhase := make(map[string]client.ConnectionPhase, len(prevHosts))
	for _, hs := range prevHosts {
		prevHostPhase[hs.Host.ID] = hs.Phase
	}

	hostMap := make(map[string]client.HostState, len(snap.Hosts))
	anyLive := false
	newlyLiveHost := false
	securityAlertOpened := false
	for _, hs := range snap.Hosts {
		hostMap[hs.Host.ID] = hs
		if hs.Phase == client.PhaseLive {
			anyLive = true
			if prevPhase, existed := prevHostPhase[hs.Host.ID]; !existed || prevPhase != client.PhaseLive {
				newlyLiveHost = true
			}
		}
		if hs.Phase == client.PhaseDisconnected && hs.LastError != nil &&
			(hs.LastError.ErrorCode == protocol.ErrCertFingerprintMismatch ||
				hs.LastError.ErrorCode == protocol.ErrRelayE2EEAuthFailed) {
			alert := buildSecurityAlert(hs)
			if alert.Signature != app.dismissedSecSig {
				app.dismissAllTransientOverlays(true)
				app.securityAlert = alert
				app.stopUsageAutoRefreshTicker()
				app.vim.SetMode(vim.ModeOverlay)
				app.vim.SetContext(vim.CtxOverlay)
				if alert.Signature != prevSecSig {
					securityAlertOpened = true
				}
			}
		}
	}
	app.hosts = snap.Hosts
	app.hostMap = hostMap
	app.syncReconnectFailureToasts(snap.Hosts)
	app.syncUsageQuotasFromHosts(snap.Hosts)

	// Preserve smoke workspace only when no live host has connected and pool has zero data.
	if anyLive || len(snap.Projects) > 0 || len(snap.Sessions) > 0 {
		app.usingLivePool = true
	}
	if !app.usingLivePool && len(snap.Projects) == 0 && len(snap.Sessions) == 0 {
		app.notifyOverlay()
		app.notifySettings()
		app.notifyShell()
		app.notifyVim()
		return
	}
	app.syncPeerPolicyFromSnapshot(snap)
	prevActiveSessionIDs := make(map[string]struct{}, len(app.flatThreads))
	for _, pg := range app.projects {
		if pg == nil {
			continue
		}
		for _, th := range pg.Threads {
			if th != nil && th.ID != "" {
				prevActiveSessionIDs[th.ID] = struct{}{}
			}
		}
	}
	if len(snap.Projects) == 0 && len(snap.Sessions) == 0 {
		app.syncedSessionRevs = nil
		app.projects = nil
		app.flatThreads = nil
		app.viewingArchivedThread = nil
		app.viewingEphemeralThread = nil
		app.ephemeralThreads = make(map[string]*threadItem)
		app.activeSubagentsByParent = make(map[string][]client.ActiveSubagentItem)
		app.sessionWaitingSince = make(map[string]time.Time)
		app.sessionWorkingSince = make(map[string]time.Time)
		app.setAllPendingApprovals(nil)
		app.subagentTrayExpanded = false
		app.activeThreadID = ""
		app.syncActiveThreadIDSig()
		app.setFocusedMsgIdx(-1)
		app.syncFocusToViewport = false
		app.timelineVisualMsgIdx = -1
		app.timelineVisualCtrl = nil
		app.resetTimelineViewportForSwitch(false)
		app.invalidatePendingDiffParse()
		app.diffFiles = nil
		app.diffFilesRev++
		app.parsedPatches = nil
		app.diffPatchParsed = true
		app.lastSyncedPatch = ""
		app.lastSyncedThreadID = ""
		app.planSteps = nil
		if app.diffState != nil {
			app.diffState.SetPatch(editor.FilePatch{})
			app.diffState.Refresh()
		}
		app.syncArchivedModalWithActiveSessions(prevActiveSessionIDs, snap.Sessions)
		if !curBootConnecting {
			app.openProjectModal(true)
		}
		app.notifyWorkspace()
		app.notifyOverlay()
		if hostsChanged || localConnectChanged {
			app.notifySettings()
		}
		if newlyLiveHost && app.isUsagePageVisible() {
			app.refreshUsageSummarySilentAsync()
			if app.isUsageQuotasDrawerVisible() {
				app.refreshUsageQuotasSilentAsync()
			}
			app.restartUsageAutoRefreshTicker()
		}
		if newlyLiveHost && app.settingsOpen && app.settingsPage == settingsPageHarnesses {
			app.refreshHarnessUpgradeStatusAsync(app.ensureHarnessesSelectedHost())
		}
		return
	}

	prevActiveID := app.activeThreadID
	prevThreadsByID := make(map[string]*threadItem, len(app.flatThreads))
	for _, th := range app.flatThreads {
		if th != nil && th.ID != "" {
			prevThreadsByID[th.ID] = th
		}
	}
	for _, pg := range app.projects {
		if pg == nil {
			continue
		}
		for _, th := range pg.Threads {
			if th != nil && th.ID != "" {
				if _, exists := prevThreadsByID[th.ID]; !exists {
					prevThreadsByID[th.ID] = th
				}
			}
		}
	}

	var prevActiveMsgIDs []int
	var prevActiveMeta activeThreadMetaSnapshot
	prevActive := prevThreadsByID[prevActiveID]
	if prevActive == nil && app.viewingArchivedThread != nil && app.viewingArchivedThread.ID == prevActiveID {
		prevActive = app.viewingArchivedThread
	}
	if prevActive == nil && app.viewingEphemeralThread != nil && app.viewingEphemeralThread.ID == prevActiveID {
		prevActive = app.viewingEphemeralThread
	}
	if prevActive != nil {
		prevActiveMeta = captureActiveThreadMeta(prevActive)
		prevActiveMsgIDs = make([]int, len(prevActive.Messages))
		for i, m := range prevActive.Messages {
			if m != nil {
				prevActiveMsgIDs[i] = m.ID
			}
		}
	}

	groupsByProj := make(map[string]*projectGroup, len(snap.Projects))
	var groups []*projectGroup

	for _, proj := range snap.Projects {
		resolvedHostID := proj.HostID
		capsule := proj.HostID
		if hs, ok := lookupPoolHostState(proj.HostID, hostMap, snap.Hosts); ok {
			resolvedHostID = hs.Host.ID
			capsule = formatHostCapsule(hs)
		} else if capsule == "" {
			capsule = "local"
		}
		pg := &projectGroup{
			ID:            proj.ID,
			HostID:        resolvedHostID,
			Name:          proj.Name,
			HostCapsule:   capsule,
			RootPath:      proj.RootPath,
			DefaultBranch: proj.DefaultBranch,
			WorkspaceKind: proj.WorkspaceKind,
			IconPNGBase64: proj.IconPNGBase64,
			IconHash:      proj.IconHash,
			SortOrder:     proj.SortOrder,
			CreatedAt:     proj.CreatedAt,
			UpdatedAt:     proj.UpdatedAt,
			Worktrees:     append([]protocol.WorktreeInfo(nil), snap.Worktrees[proj.ID]...),
			Branches:      append([]protocol.BranchRef(nil), snap.Branches[proj.ID]...),
		}
		groupsByProj[proj.ID] = pg
		groups = append(groups, pg)
	}

	// Collect child/subagent session harnesses per parent in deterministic order so
	// parent rows immediately reflect cross-harness subagents even before store backfill.
	type childHarnessEntry struct {
		parentID  string
		createdAt time.Time
		id        string
		harness   protocol.HarnessKind
	}
	childEntries := make([]childHarnessEntry, 0)
	for _, sess := range snap.Sessions {
		parentID := strings.TrimSpace(sess.ParentSessionID)
		if parentID == "" || parentID == sess.ID {
			continue
		}
		h := client.CanonicalHarnessKind(client.EffectiveLastTurnHarness(sess))
		if h == "" {
			continue
		}
		childEntries = append(childEntries, childHarnessEntry{
			parentID:  parentID,
			createdAt: sess.CreatedAt,
			id:        sess.ID,
			harness:   h,
		})
	}
	sort.Slice(childEntries, func(i, j int) bool {
		if !childEntries[i].createdAt.Equal(childEntries[j].createdAt) {
			return childEntries[i].createdAt.Before(childEntries[j].createdAt)
		}
		return childEntries[i].id < childEntries[j].id
	})
	childHarnessesByParent := make(map[string][]protocol.HarnessKind)
	for _, ce := range childEntries {
		childHarnessesByParent[ce.parentID] = client.MergeUsedHarnesses(childHarnessesByParent[ce.parentID], ce.harness)
	}

	// Ensure every non-ephemeral session belongs to a project group.
	// Ephemeral subagent sessions stay hidden from the main sidebar session list.
	sessionList := make([]protocol.Session, 0, len(snap.Sessions))
	for _, sess := range snap.Sessions {
		if sess.Ephemeral {
			continue
		}
		sessionList = append(sessionList, sess)
	}
	sort.Slice(sessionList, func(i, j int) bool {
		if !sessionList[i].CreatedAt.Equal(sessionList[j].CreatedAt) {
			return sessionList[i].CreatedAt.After(sessionList[j].CreatedAt)
		}
		return sessionList[i].ID < sessionList[j].ID
	})

	// Group sessions by canonical checkout bucket (unifying empty WorktreeID and
	// explicit IsMain worktree IDs per project) so SharedWorktreeCount is accurate
	// for both main checkouts and isolated worktrees.
	worktreeBucketCounts := make(map[string]int, len(sessionList))
	for _, sess := range sessionList {
		projID := sess.ProjectID
		if projID == "" {
			projID = "proj-" + sess.HostID
		}
		key := canonicalWorktreeKey(projID, sess.WorktreeID, snap.Worktrees[sess.ProjectID])
		worktreeBucketCounts[key]++
	}

	pendingExpandedByKey := indexPendingActivityExpanded(app.activityItemExpanded)
	fullSnapshot := app.syncedSessionRevs == nil
	changedSessions := make(map[string]bool)
	sidebarChanged := false

	var promotedArchived *threadItem
	if app.viewingArchivedThread != nil {
		archID := app.viewingArchivedThread.ID
		if _, isNowActive := snap.Sessions[archID]; isNowActive {
			promotedArchived = app.viewingArchivedThread
			app.viewingArchivedThread = nil
			prevActiveID = archID
			app.draftProjectMode = false
			app.draftProjectExplicit = false
			sidebarChanged = true
		}
	}

	for _, sess := range sessionList {
		pg := groupsByProj[sess.ProjectID]
		if pg == nil {
			projID := sess.ProjectID
			if projID == "" {
				projID = "proj-" + sess.HostID
			}
			resolvedHostID := sess.HostID
			capsule := sess.HostID
			if hs, ok := lookupPoolHostState(sess.HostID, hostMap, snap.Hosts); ok {
				resolvedHostID = hs.Host.ID
				capsule = formatHostCapsule(hs)
			}
			if capsule == "" {
				capsule = "local"
			}
			pg = &projectGroup{
				ID:          projID,
				HostID:      resolvedHostID,
				Name:        projID,
				HostCapsule: capsule,
				Worktrees:   append([]protocol.WorktreeInfo(nil), snap.Worktrees[projID]...),
				Branches:    append([]protocol.BranchRef(nil), snap.Branches[projID]...),
			}
			groupsByProj[projID] = pg
			groups = append(groups, pg)
		}

		isGit := pg.IsGit()
		wtName := ""
		wtPath := ""
		branchName := ""
		baseBranch := ""
		isMainWT := false
		var matchedWT *protocol.WorktreeInfo
		if isGit {
			wtName = "main"
			branchName = strings.TrimSpace(pg.DefaultBranch)
			if branchName == "" {
				branchName = "main"
			}
			isMainWT = sess.WorktreeID == ""
			for i := range snap.Worktrees[sess.ProjectID] {
				wt := snap.Worktrees[sess.ProjectID][i]
				if wt.ID == sess.WorktreeID || (sess.WorktreeID == "" && wt.IsMain) {
					matchedWT = &wt
					if wt.Name != "" {
						wtName = wt.Name
					}
					if wt.Path != "" {
						wtPath = wt.Path
					}
					if wt.Branch != "" {
						branchName = wt.Branch
					}
					baseBranch = wt.BaseBranch
					isMainWT = wt.IsMain
					break
				}
			}
		} else {
			for i := range snap.Worktrees[sess.ProjectID] {
				wt := snap.Worktrees[sess.ProjectID][i]
				if wt.ID == sess.WorktreeID || (sess.WorktreeID == "" && wt.IsMain) {
					matchedWT = &wt
					if wt.Path != "" {
						wtPath = wt.Path
					}
					break
				}
			}
			if wtPath == "" {
				wtPath = strings.TrimSpace(pg.RootPath)
			}
		}
		sharedCount := 1
		if isGit {
			wtBucket := canonicalWorktreeKey(pg.ID, sess.WorktreeID, snap.Worktrees[sess.ProjectID])
			sharedCount = max(1, worktreeBucketCounts[wtBucket])
		}

		modelLabel := sess.Model
		if modelLabel == "" {
			modelLabel = string(sess.Harness)
		}
		if modelLabel == "" {
			modelLabel = "codex"
		}

		var pendingAppr *protocol.ApprovalRequest
		if list := snap.Approvals[sess.ID]; len(list) > 0 {
			cp := list[0]
			pendingAppr = &cp
		}

		var diffPayload protocol.DiffUpdatedPayload
		hasDiffPayload := false
		if isGit {
			if d, ok := snap.Diffs[sess.ID]; ok {
				diffPayload = d
				hasDiffPayload = true
			} else if sess.WorktreeID != "" {
				if d, ok := snap.DiffForWorktree(sess.WorktreeID); ok {
					diffPayload = d
					hasDiffPayload = true
				}
			}
		}

		var srcCtx *protocol.SessionSourceContext
		if sess.SourceContext != nil {
			cpCtx := *sess.SourceContext
			srcCtx = &cpCtx
			if !isGit {
				srcCtx.Branch = ""
				if matchedWT != nil && strings.TrimSpace(matchedWT.Path) != "" {
					wtCleanPath := strings.TrimSpace(matchedWT.Path)
					ctxCleanPath := strings.TrimSpace(srcCtx.WorktreePath)
					if ctxCleanPath == "" || !strings.EqualFold(filepath.Clean(ctxCleanPath), filepath.Clean(wtCleanPath)) {
						srcCtx.WorktreePath = wtCleanPath
					}
				}
			} else if matchedWT != nil && sess.WorktreeID != "" {
				wtBranch := strings.TrimSpace(matchedWT.Branch)
				wtCleanPath := strings.TrimSpace(matchedWT.Path)
				ctxBranch := strings.TrimSpace(srcCtx.Branch)
				ctxCleanPath := strings.TrimSpace(srcCtx.WorktreePath)
				pathDisagrees := wtCleanPath != "" && (ctxCleanPath == "" || !strings.EqualFold(filepath.Clean(ctxCleanPath), filepath.Clean(wtCleanPath)))
				if wtBranch != "" && (ctxBranch == "" || pathDisagrees) {
					srcCtx.Branch = wtBranch
				}
				if pathDisagrees {
					srcCtx.WorktreePath = wtCleanPath
				}
			}
			if wtPath == "" && strings.TrimSpace(srcCtx.WorktreePath) != "" {
				wtPath = strings.TrimSpace(srcCtx.WorktreePath)
			}
		}

		overlaps := snap.OverlapsForSession(sess.ID)
		var presence *protocol.PeerPresence
		if pres, ok := snap.PeerPresences[sess.ID]; ok {
			cpPres := pres
			presence = &cpPres
		}

		title := sess.Title
		if app.titleEditActive && app.activeThreadID == sess.ID {
			if cur := app.activeThread(); cur != nil && cur.ID == sess.ID && strings.TrimSpace(cur.Title) != "" {
				title = cur.Title
			}
		}

		var prevTh *threadItem
		var beforeSide sidebarThreadMeta
		if existing, ok := prevThreadsByID[sess.ID]; ok && existing != nil {
			prevTh = existing
			delete(prevThreadsByID, sess.ID)
			beforeSide = captureSidebarThreadMeta(prevTh)
		} else {
			sidebarChanged = true
		}

		tl := snap.Timelines[sess.ID]
		curRev := currentRevs[sess.ID]
		prevRev, hadPrevRev := app.syncedSessionRevs[sess.ID]
		sessionChanged := !hadPrevRev || prevRev == 0 || prevRev != curRev || prevTh == nil || tl != nil

		usedHarnesses := client.MergeUsedHarnesses(sess.UsedHarnesses, childHarnessesByParent[sess.ID]...)
		if !sessionChanged {
			// Incremental fast path: session revision is unchanged and timeline was omitted by
			// SnapshotDelta. Reuse prevTh, prevTh.Messages, prevTh.ContextUsage, LastError, and
			// QueuedTurns intact without re-running ComputeSessionContextUsage or timeline projection.
			prevTh.ProjectID = pg.ID
			prevTh.ProjectName = pg.Name
			prevTh.IconPNGBase64 = pg.IconPNGBase64
			prevTh.IconHash = pg.IconHash
			prevTh.HostID = pg.HostID
			prevTh.HostCapsule = pg.HostCapsule
			prevTh.ParentSessionID = strings.TrimSpace(sess.ParentSessionID)
			prevTh.WorktreeID = sess.WorktreeID
			prevTh.WorktreeName = wtName
			prevTh.WorktreePath = wtPath
			prevTh.BranchName = branchName
			prevTh.BaseBranch = baseBranch
			prevTh.IsMainWorktree = isMainWT
			prevTh.SharedWorktreeCount = sharedCount
			prevTh.Title = title
			prevTh.Age = formatRelativeAge(sess.UpdatedAt)
			prevTh.CreatedAt = sess.CreatedAt
			prevTh.UpdatedAt = sess.UpdatedAt
			prevTh.LastCompletedAt = cloneTimePtr(sess.LastCompletedAt)
			prevTh.Harness = sess.Harness
			prevTh.LastTurnHarness = sess.LastTurnHarness
			prevTh.UsedHarnesses = usedHarnesses
			prevTh.Role = sess.Role
			prevTh.Ephemeral = sess.Ephemeral
			prevTh.ModelLabel = modelLabel
			prevTh.ReasoningEffort = sess.ReasoningEffort
			prevTh.AccessMode = sess.AccessMode
			prevTh.Status = sess.Status
			prevTh.BackgroundSubagents = sess.BackgroundSubagents
			prevTh.BackgroundTools = sess.BackgroundTools
			prevTh.BackgroundActivities = append([]protocol.BackgroundActivity(nil), sess.BackgroundActivities...)
			prevTh.Unread = sess.Unread
			prevTh.Muted = sess.Muted
			prevTh.Pinned = sess.Pinned
			prevTh.Capabilities = sess.Capabilities
			prevTh.SourceContext = srcCtx
			prevTh.PendingApproval = pendingAppr
			prevTh.OverlapCount = len(overlaps)
			prevTh.PeerOverlaps = overlaps
			prevTh.PeerPresence = presence
			if !isGit {
				prevTh.Additions = 0
				prevTh.Deletions = 0
				prevTh.RawPatch = ""
			} else if hasDiffPayload {
				additions, deletions := 0, 0
				for _, f := range diffPayload.Files {
					if f.Additions > 0 {
						additions += f.Additions
					}
					if f.Deletions > 0 {
						deletions += f.Deletions
					}
				}
				if additions == 0 && diffPayload.TotalAdditions > 0 {
					additions = diffPayload.TotalAdditions
				}
				if deletions == 0 && diffPayload.TotalDeletions > 0 {
					deletions = diffPayload.TotalDeletions
				}
				prevTh.Additions = additions
				prevTh.Deletions = deletions
				prevTh.RawPatch = diffPayload.Patch
			}
			if captureSidebarThreadMeta(prevTh) != beforeSide {
				sidebarChanged = true
			}
			pg.Threads = append(pg.Threads, prevTh)
			continue
		}

		changedSessions[sess.ID] = true

		additions := 0
		deletions := 0
		if isGit {
			additions = sess.Additions
			deletions = sess.Deletions
			if hasDiffPayload {
				additions = 0
				deletions = 0
				for _, f := range diffPayload.Files {
					if f.Additions > 0 {
						additions += f.Additions
					}
					if f.Deletions > 0 {
						deletions += f.Deletions
					}
				}
				if additions == 0 && diffPayload.TotalAdditions > 0 {
					additions = diffPayload.TotalAdditions
				}
				if deletions == 0 && diffPayload.TotalDeletions > 0 {
					deletions = diffPayload.TotalDeletions
				}
			}
		}

		var lastErr *protocol.SessionErrorPayload
		var queuedTurns []client.QueuedTurn
		if tl != nil {
			lastErr = app.filterDismissedSessionError(sess.ID, tl.LastError)
			if len(tl.QueuedTurns) > 0 {
				queuedTurns = append([]client.QueuedTurn(nil), tl.QueuedTurns...)
			}
		}

		var hostHarnesses []protocol.HarnessInfo
		if hs, ok := snap.HostByID(sess.HostID); ok {
			hostHarnesses = hs.Harnesses
		} else if hs, ok := lookupPoolHostState(sess.HostID, hostMap, snap.Hosts); ok {
			hostHarnesses = hs.Harnesses
		} else if pg != nil && pg.HostID != "" {
			if hs, ok := snap.HostByID(pg.HostID); ok {
				hostHarnesses = hs.Harnesses
			}
		}
		contextUsage := client.ComputeSessionContextUsage(
			sess.Harness,
			sess.Model,
			hostHarnesses,
			tl,
			sess.Status == protocol.SessionRunning,
		)

		msgs := app.buildTimelineFromSnapshotIndexed(sess, tl, diffPayload, snap, pendingExpandedByKey)
		if prevTh != nil && len(prevTh.Messages) > 0 {
			if len(msgs) == 0 {
				if tl == nil || tl.TimelineIncomplete {
					msgs = append([]*timelineMessage(nil), prevTh.Messages...)
				}
			} else if tl != nil && tl.TimelineIncomplete {
				msgs = mergePreservedTimelineMessages(prevTh.Messages, msgs)
				reconcileTimelineMessages(prevTh.Messages, msgs)
			} else {
				reconcileTimelineMessages(prevTh.Messages, msgs)
			}
		} else if promotedArchived != nil && promotedArchived.ID == sess.ID && len(promotedArchived.Messages) > 0 {
			if len(msgs) == 0 {
				msgs = append([]*timelineMessage(nil), promotedArchived.Messages...)
			} else if tl != nil && tl.TimelineIncomplete {
				msgs = mergePreservedTimelineMessages(promotedArchived.Messages, msgs)
				reconcileTimelineMessages(promotedArchived.Messages, msgs)
			} else {
				reconcileTimelineMessages(promotedArchived.Messages, msgs)
			}
		} else if len(msgs) > 0 {
			reconcileTimelineMessages(nil, msgs)
		}
		nextTh := threadItem{
			ID:                  sess.ID,
			ProjectID:           pg.ID,
			ProjectName:         pg.Name,
			IconPNGBase64:       pg.IconPNGBase64,
			IconHash:            pg.IconHash,
			HostID:              pg.HostID,
			HostCapsule:         pg.HostCapsule,
			ParentSessionID:     strings.TrimSpace(sess.ParentSessionID),
			WorktreeID:          sess.WorktreeID,
			WorktreeName:        wtName,
			WorktreePath:        wtPath,
			BranchName:          branchName,
			BaseBranch:          baseBranch,
			IsMainWorktree:      isMainWT,
			SharedWorktreeCount: sharedCount,
			Title:               title,
			Age:                 formatRelativeAge(sess.UpdatedAt),
			CreatedAt:           sess.CreatedAt,
			UpdatedAt:           sess.UpdatedAt,
			LastCompletedAt:     cloneTimePtr(sess.LastCompletedAt),
			Harness:             sess.Harness,
			LastTurnHarness:     sess.LastTurnHarness,
			UsedHarnesses:       usedHarnesses,
			Role:                sess.Role,
			Ephemeral:           sess.Ephemeral,
			ModelLabel:          modelLabel,
			ReasoningEffort:     sess.ReasoningEffort,
			AccessMode:          sess.AccessMode,
			Status:              sess.Status,
			TimelineIncomplete:  tl != nil && tl.TimelineIncomplete,
			Unread:              sess.Unread,
			Muted:               sess.Muted,
			Pinned:              sess.Pinned,
			Capabilities:        sess.Capabilities,
			SourceContext:       srcCtx,
			QueuedTurns:         queuedTurns,
			Additions:           additions,
			Deletions:           deletions,
			RawPatch:            diffPayload.Patch,
			PendingApproval:     pendingAppr,
			LastError:           lastErr,
			OverlapCount:        len(overlaps),
			PeerOverlaps:        overlaps,
			PeerPresence:        presence,
			TimelineToolActive:  client.SessionTimelineHasOpenToolStep(tl),
			BackgroundSubagents:  sess.BackgroundSubagents,
			BackgroundTools:      sess.BackgroundTools,
			BackgroundActivities: append([]protocol.BackgroundActivity(nil), sess.BackgroundActivities...),
			ContextUsage:        contextUsage,
			Messages:            msgs,
		}
		var th *threadItem
		if prevTh != nil {
			*prevTh = nextTh
			th = prevTh
			if captureSidebarThreadMeta(th) != beforeSide {
				sidebarChanged = true
			}
		} else {
			th = &nextTh
		}
		pg.Threads = append(pg.Threads, th)
	}

	if len(prevThreadsByID) > 0 {
		sidebarChanged = true
		draftRemoved := false
		for id, prevTh := range prevThreadsByID {
			if prevTh == nil {
				continue
			}
			if _, ok := app.sessionDrafts[id]; !ok {
				continue
			}
			hs, ok := hostMap[prevTh.HostID]
			if !ok || hs.Phase != client.PhaseLive {
				continue
			}
			if app.viewingArchivedThread != nil && app.viewingArchivedThread.ID == id {
				continue
			}
			isArchived := false
			for _, arch := range app.archivedThreads {
				if arch != nil && arch.ID == id {
					isArchived = true
					break
				}
			}
			if !isArchived {
				delete(app.sessionDrafts, id)
				draftRemoved = true
			}
		}
		if draftRemoved {
			app.persistComposerDrafts()
		}
	}

	sortProjectGroupsForDisplay(groups)

	projectsChanged := projectsListChanged(prevProjects, groups)
	app.projects = groups
	if len(groups) > 0 {
		app.projectModalDismissedEmpty = false
		if app.pendingFocusProjectID != "" {
			for i, pg := range groups {
				if pg.ID == app.pendingFocusProjectID {
					app.selectedProjIdx = i
					app.selectedProjectID = pg.ID
					app.pendingFocusProjectID = ""
					app.viewingArchivedThread = nil
					app.viewingEphemeralThread = nil
					if len(pg.Threads) > 0 {
						prevActiveID = pg.Threads[0].ID
						app.draftProjectMode = false
						app.draftProjectExplicit = false
					} else {
						prevActiveID = ""
						app.draftProjectMode = true
						app.draftProjectExplicit = false
					}
					break
				}
			}
		}
		if app.selectedProjectID != "" {
			matchedProj := false
			for i, pg := range groups {
				if pg.ID == app.selectedProjectID {
					app.selectedProjIdx = i
					matchedProj = true
					if app.draftProjectMode && len(pg.Threads) > 0 && app.awaitingNewThreadID == "" && !app.sessionCreateInFlight && !app.hasProjectNewDraft(pg.ID) && !app.draftProjectExplicit {
						app.draftProjectMode = false
					}
					break
				}
			}
			if !matchedProj {
				app.selectedProjIdx = max(0, min(app.selectedProjIdx, len(groups)-1))
				app.selectedProjectID = groups[app.selectedProjIdx].ID
			}
		} else {
			app.selectedProjIdx = max(0, min(app.selectedProjIdx, len(groups)-1))
			app.selectedProjectID = groups[app.selectedProjIdx].ID
		}
	} else {
		app.selectedProjectID = ""
		app.pendingFocusProjectID = ""
		app.selectedProjIdx = 0
		app.draftProjectMode = false
		app.draftProjectExplicit = false
		app.viewingArchivedThread = nil
		app.viewingEphemeralThread = nil
	}
	switchedAwaiting := false
	if app.awaitingNewThreadID != "" {
		foundAwaiting := false
		for _, pg := range groups {
			for _, th := range pg.Threads {
				if th.ID == app.awaitingNewThreadID {
					foundAwaiting = true
					break
				}
			}
			if foundAwaiting {
				break
			}
		}
		if foundAwaiting {
			switchedAwaiting = app.awaitingNewThreadID != prevActiveID
			if switchedAwaiting {
				app.saveCurrentComposerDraft()
			}
			prevActiveID = app.awaitingNewThreadID
			app.draftProjectMode = false
			app.draftProjectExplicit = false
			app.viewingArchivedThread = nil
			app.viewingEphemeralThread = nil
			app.awaitingNewThreadID = ""
			app.awaitingNewThreadUntil = time.Time{}
		} else if !app.awaitingNewThreadUntil.IsZero() && app.clockNow().After(app.awaitingNewThreadUntil) {
			app.awaitingNewThreadID = ""
			app.awaitingNewThreadUntil = time.Time{}
		}
	}
	if switchedAwaiting {
		app.setFocusedMsgIdx(-1)
		app.syncFocusToViewport = false
		app.timelineVisualMsgIdx = -1
		app.timelineVisualCtrl = nil
		app.resetTimelineViewportForSwitch(true)
		app.timelineSearchOpen = false
		app.timelineSearchFocusPending = false
		app.timelineSearchWasFocused = false
		app.timelineSearchConfirmed = ""
		app.timelineSearchMatchIdx = 0
		ensureString(&app.timelineSearchQuery).Set("")
		ensureBool(&app.commitPopoverOpen).Set(false)
		ensureString(&app.commitMsgDraft).Set("")
		app.mergeConflict = nil
		app.mergeErrText = ""
	}
	if app.viewingArchivedThread != nil {
		if pg := groupsByProj[app.viewingArchivedThread.ProjectID]; pg != nil {
			if strings.TrimSpace(pg.Name) != "" {
				app.viewingArchivedThread.ProjectName = pg.Name
			}
			if strings.TrimSpace(pg.HostID) != "" {
				app.viewingArchivedThread.HostID = pg.HostID
			}
			if strings.TrimSpace(pg.HostCapsule) != "" {
				app.viewingArchivedThread.HostCapsule = pg.HostCapsule
			}
			app.viewingArchivedThread.IconHash = pg.IconHash
			app.viewingArchivedThread.IconPNGBase64 = pg.IconPNGBase64
		}
		app.syncViewingArchivedThreadFromSnapshot(snap, currentRevs, hostMap, pendingExpandedByKey, changedSessions)
	}

	// Upsert live ephemeral child sessions off-sidebar (never added to pg.Threads / flatThreads)
	// and reconcile viewingEphemeralThread if the user is inspecting one in real time.
	app.syncEphemeralThreadsFromSnapshot(snap, currentRevs, groupsByProj, hostMap, childHarnessesByParent, pendingExpandedByKey, changedSessions)
	if app.viewingEphemeralThread != nil {
		ephID := app.viewingEphemeralThread.ID
		if updated, ok := app.ephemeralThreads[ephID]; ok && updated != nil {
			app.viewingEphemeralThread = updated
		} else if sess, exists := snap.Sessions[ephID]; exists && !sess.Ephemeral && !sess.Archived {
			app.viewingEphemeralThread = nil
			prevActiveID = ephID
			sidebarChanged = true
		} else {
			parentID := strings.TrimSpace(app.viewingEphemeralThread.ParentSessionID)
			app.viewingEphemeralThread = nil
			app.subagentTrayExpanded = false
			if parentID != "" && app.hasThreadInProjects(parentID) {
				prevActiveID = parentID
			} else {
				prevActiveID = ""
			}
			sidebarChanged = true
		}
	}

	prevActiveSubagents := app.activeSubagentsByParent
	nextActiveSubagents := client.BuildActiveSubagentsByParent(snap)
	if !fullSnapshot && len(prevActiveSubagents) > 0 {
		mergeDeltaOmittedActiveSubagents(nextActiveSubagents, prevActiveSubagents, snap)
	}
	activeSubagentsChanged := !activeSubagentsByParentEqual(prevActiveSubagents, nextActiveSubagents)
	app.activeSubagentsByParent = nextActiveSubagents
	if activeSubagentsChanged {
		sidebarChanged = true
	}

	// Project authoritative WaitingSince & WorkingSince timestamps from Layer 1
	// for every session, preserving previously computed WorkingSince on unchanged
	// delta snapshots where snap.Timelines[id] was omitted.
	prevWaitingSince := app.sessionWaitingSince
	prevWorkingSince := app.sessionWorkingSince
	nextWaitingSince := make(map[string]time.Time, len(snap.Sessions))
	nextWorkingSince := make(map[string]time.Time, len(snap.Sessions))
	for _, sess := range snap.Sessions {
		if sess.Ephemeral {
			continue
		}
		subs := nextActiveSubagents[sess.ID]
		nextWaitingSince[sess.ID] = client.EffectiveSessionWaitingSince(sess, snap.Approvals[sess.ID], subs)
		tl := snap.Timelines[sess.ID]
		if tl == nil && !fullSnapshot && !changedSessions[sess.ID] && prevWorkingSince != nil {
			if prevTS, ok := prevWorkingSince[sess.ID]; ok && !prevTS.IsZero() {
				nextWorkingSince[sess.ID] = prevTS
				continue
			}
		}
		nextWorkingSince[sess.ID] = client.EffectiveSessionWorkingSince(sess, tl, subs)
	}
	app.sessionWaitingSince = nextWaitingSince
	app.sessionWorkingSince = nextWorkingSince
	_ = prevWaitingSince

	// Project the FULL cross-host approval/question queue from snap.AllApprovals()
	// (chronological ascending) so Peek overlay never drops items past index 0.
	prevPendingCount := len(app.allPendingApprovals)
	prevPendingIDs := make([]string, prevPendingCount)
	for i, it := range app.allPendingApprovals {
		prevPendingIDs[i] = it.Request.ApprovalID
	}
	rawAllApprovals := snap.AllApprovals()
	projectedApprovals := make([]pendingApprovalItem, 0, len(rawAllApprovals))
	projNameByID := make(map[string]string, len(snap.Projects))
	for _, p := range snap.Projects {
		projNameByID[p.ID] = p.Name
	}
	for _, req := range rawAllApprovals {
		sess, hasSess := snap.Sessions[req.SessionID]
		wsRoot := ""
		sessTitle := ""
		projID := ""
		projName := ""
		hostID := ""
		createdAt := req.CreatedAt
		if hasSess {
			wsRoot = sessionWorkspaceRootFromSnapshot(sess, snap)
			sessTitle = strings.TrimSpace(sess.Title)
			projID = sess.ProjectID
			projName = strings.TrimSpace(projNameByID[sess.ProjectID])
			hostID = sess.HostID
			if createdAt.IsZero() {
				createdAt = nextWaitingSince[sess.ID]
			}
		}
		if projName == "" && projID != "" {
			projName = projID
		}
		projectedApprovals = append(projectedApprovals, pendingApprovalItem{
			Request:       req,
			SessionID:     req.SessionID,
			SessionTitle:  sessTitle,
			ProjectID:     projID,
			ProjectName:   projName,
			HostID:        hostID,
			WorkspaceRoot: wsRoot,
			Boundary:      protocol.ClassifyApprovalBoundary(req, wsRoot),
			CreatedAt:     createdAt,
		})
	}
	approvalsQueueChanged := len(projectedApprovals) != prevPendingCount
	if !approvalsQueueChanged {
		for i, it := range projectedApprovals {
			if it.Request.ApprovalID != prevPendingIDs[i] {
				approvalsQueueChanged = true
				break
			}
		}
	}
	app.setAllPendingApprovals(projectedApprovals)
	if approvalsQueueChanged {
		sidebarChanged = true
	}

	origActiveID := app.activeThreadID
	app.activeThreadID = prevActiveID
	app.rebuildFlatThreads()
	if !threadIDOrderEqual(prevFlatOrder, app.flatThreads) {
		sidebarChanged = true
	}

	var diffChanged, planChanged bool
	activeTh := app.activeThread()
	activeThreadSwitched := switchedAwaiting ||
		(activeTh == nil && origActiveID != "") ||
		(activeTh != nil && activeTh.ID != origActiveID)
	if activeTh != nil {
		app.activeThreadID = activeTh.ID
		app.vim.SetActiveTarget(activeTh.ID)
		if pg := app.projectByID(activeTh.ProjectID); pg != nil {
			app.applyDefaultRightTabForProject(pg)
		}
		diffChanged, planChanged = app.syncActiveThreadPanelsDelta(activeTh, snap, fullSnapshot || changedSessions[activeTh.ID])
		explicitHydrate := activeThreadSwitched || promotedArchived != nil || newlyLiveHost || bootConnectingChanged
		if !curBootConnecting && (explicitHydrate || activeTh.TimelineIncomplete) {
			if explicitHydrate {
				app.clearThreadHydrateBackoff(activeTh.ID)
			}
			app.ensureThreadTimelineHydrated(activeTh)
		}
	} else if pg := app.activeProject(); pg != nil {
		if !pg.IsGit() && app.clearDiffPanelState() {
			diffChanged = true
		}
		app.applyDefaultRightTabForProject(pg)
	}
	if switchedAwaiting {
		app.loadComposerDraftForCurrentContext()
		app.focusStandardComposerIfReady()
	}

	app.syncedSessionRevs = currentRevs

	activeSessionChanged := activeTh != nil && changedSessions[activeTh.ID]
	activeSubagentTrayChanged := activeTh != nil &&
		!activeSubagentItemsEqual(prevActiveSubagents[activeTh.ID], app.activeSubagentsByParent[activeTh.ID])
	activeTimelineStructChanged := activeThreadSwitched
	var activeHeaderChanged, activeComposerChanged, activeTimelineMetaChanged bool
	if activeTh != nil && !activeThreadSwitched {
		if activeSessionChanged {
			activeTimelineStructChanged = !timelineMessageIDsMatch(prevActiveMsgIDs, activeTh.Messages)
		}
		curMeta := captureActiveThreadMeta(activeTh)
		activeHeaderChanged = curMeta.header != prevActiveMeta.header
		activeComposerChanged = curMeta.composer != prevActiveMeta.composer
		activeTimelineMetaChanged = curMeta.timeline != prevActiveMeta.timeline
	}

	app.syncArchivedModalWithActiveSessions(prevActiveSessionIDs, snap.Sessions)
	app.syncPeerPolicyFromSnapshot(snap)
	peerPolicyChanged := app.peerPolicyMode != prevPeerPolicyMode ||
		app.peerAmbientMode != prevPeerAmbientMode ||
		app.peerSteerOnConflict != prevPeerSteer
	app.emitLifecycleHooksFromSnapshotDelta(snap, changedSessions, fullSnapshot)

	if !wasSynced || !wasUsingLivePool || bootConnectingChanged {
		app.notifyWorkspace()
		app.notifySettings()
		app.notifyOverlay()
		if newlyLiveHost && app.isUsagePageVisible() {
			app.refreshUsageSummarySilentAsync()
			if app.isUsageQuotasDrawerVisible() {
				app.refreshUsageQuotasSilentAsync()
			}
			app.restartUsageAutoRefreshTicker()
		}
		if newlyLiveHost && app.settingsOpen && app.settingsPage == settingsPageHarnesses {
			app.refreshHarnessUpgradeStatusAsync(app.ensureHarnessesSelectedHost())
		}
		return
	}

	app.disableAnimationsIfHeadless()
	app.syncActiveThreadIDSig()

	if hostsChanged || projectsChanged || activeThreadSwitched || activeHeaderChanged || diffChanged || localConnectChanged {
		bumpRev(app.shellRev)
	}
	if hostsChanged || projectsChanged || sidebarChanged || activeThreadSwitched {
		bumpRev(app.sidebarRev)
	}
	if activeThreadSwitched || activeSessionChanged || activeTimelineMetaChanged || activeSubagentTrayChanged || hostsChanged {
		bumpRev(app.timelineRev)
	}
	if activeThreadSwitched || activeTimelineStructChanged {
		bumpRev(app.timelineListRev)
	}
	autocompleteOpen := app.composerACKind != composerACNone
	if hostsChanged || projectsChanged || activeThreadSwitched || activeComposerChanged || promotedArchived != nil ||
		(autocompleteOpen && (activeSessionChanged || sidebarChanged)) {
		bumpRev(app.composerRev)
	}
	if promotedArchived != nil {
		bumpRev(app.archivedRev)
	}
	if activeThreadSwitched || diffChanged {
		bumpRev(app.diffRev)
	}
	if activeThreadSwitched || planChanged {
		bumpRev(app.planRev)
	}
	if activeThreadSwitched || activeTimelineStructChanged || diffChanged || projectsChanged {
		bumpRev(app.officeRev)
	}
	if activeThreadSwitched || securityAlertOpened || hostsChanged || activeComposerChanged {
		bumpRev(app.vimRev)
	}
	if hostsChanged || peerPolicyChanged || projectsChanged || localConnectChanged {
		bumpRev(app.settingsRev)
	}
	if securityAlertOpened || approvalsQueueChanged || hostsChanged || projectsChanged || diffChanged || localConnectChanged ||
		(autocompleteOpen && (activeSessionChanged || sidebarChanged)) ||
		app.hasComposerNonModalPopoverOpen() || app.pickerOpen.Peek() || app.remoteModalOpen.Peek() || app.IsPeekOverlayOpen() {
		bumpRev(app.overlayRev)
	}
	if newlyLiveHost && app.isUsagePageVisible() {
		app.refreshUsageSummarySilentAsync()
		if app.isUsageQuotasDrawerVisible() {
			app.refreshUsageQuotasSilentAsync()
		}
		app.restartUsageAutoRefreshTicker()
	}
	if newlyLiveHost && app.settingsOpen && app.settingsPage == settingsPageHarnesses {
		app.refreshHarnessUpgradeStatusAsync(app.ensureHarnessesSelectedHost())
	}
}

func (app *App) syncViewingArchivedThreadFromSnapshot(
	snap client.StateSnapshot,
	currentRevs map[string]uint64,
	hostMap map[string]client.HostState,
	pendingExpandedByKey map[string][]string,
	changedSessions map[string]bool,
) {
	th := app.viewingArchivedThread
	if th == nil || strings.TrimSpace(th.ID) == "" {
		return
	}
	archID := th.ID
	tl := snap.Timelines[archID]
	curRev := currentRevs[archID]
	prevRev, hadPrevRev := app.syncedSessionRevs[archID]

	isGit := snap.IsGitProject(th.ProjectID) && app.projectIsGit(th.ProjectID)
	var diffPayload protocol.DiffUpdatedPayload
	hasDiffPayload := false
	if isGit {
		if d, ok := snap.Diffs[archID]; ok {
			diffPayload = d
			hasDiffPayload = true
		} else if th.WorktreeID != "" {
			if d, ok := snap.DiffForWorktree(th.WorktreeID); ok {
				diffPayload = d
				hasDiffPayload = true
			}
		}
	}

	if !isGit {
		th.WorktreeName = ""
		th.BranchName = ""
		th.BaseBranch = ""
		th.IsMainWorktree = false
		th.Additions = 0
		th.Deletions = 0
		th.RawPatch = ""
		if th.SourceContext != nil {
			th.SourceContext.Branch = ""
		}
	} else if hasDiffPayload {
		additions, deletions := 0, 0
		for _, f := range diffPayload.Files {
			if f.Additions > 0 {
				additions += f.Additions
			}
			if f.Deletions > 0 {
				deletions += f.Deletions
			}
		}
		if additions == 0 && diffPayload.TotalAdditions > 0 {
			additions = diffPayload.TotalAdditions
		}
		if deletions == 0 && diffPayload.TotalDeletions > 0 {
			deletions = diffPayload.TotalDeletions
		}
		th.Additions = additions
		th.Deletions = deletions
		th.RawPatch = diffPayload.Patch
	}

	if tl == nil {
		return
	}
	if hadPrevRev && prevRev != 0 && prevRev == curRev && len(th.Messages) > 0 {
		return
	}

	archSess := protocol.Session{
		ID:              th.ID,
		ProjectID:       th.ProjectID,
		HostID:          th.HostID,
		ParentSessionID: th.ParentSessionID,
		WorktreeID:      th.WorktreeID,
		Title:           th.Title,
		CreatedAt:       th.CreatedAt,
		UpdatedAt:       th.UpdatedAt,
		LastCompletedAt: cloneTimePtr(th.LastCompletedAt),
		Harness:         th.Harness,
		LastTurnHarness: th.LastTurnHarness,
		UsedHarnesses:   th.UsedHarnesses,
		Role:            th.Role,
		Ephemeral:       th.Ephemeral,
		Model:           th.ModelLabel,
		ReasoningEffort: th.ReasoningEffort,
		AccessMode:      th.AccessMode,
		Status:          th.Status,
		Unread:          th.Unread,
		Muted:           th.Muted,
		Pinned:          th.Pinned,
		Archived:        true,
		Capabilities:    th.Capabilities,
		SourceContext:   th.SourceContext,
	}

	lastErr := app.filterDismissedSessionError(archID, tl.LastError)
	var queuedTurns []client.QueuedTurn
	if len(tl.QueuedTurns) > 0 {
		queuedTurns = append([]client.QueuedTurn(nil), tl.QueuedTurns...)
	}

	var hostHarnesses []protocol.HarnessInfo
	if hs, ok := snap.HostByID(th.HostID); ok {
		hostHarnesses = hs.Harnesses
	} else if hs, ok := lookupPoolHostState(th.HostID, hostMap, snap.Hosts); ok {
		hostHarnesses = hs.Harnesses
	}
	contextUsage := client.ComputeSessionContextUsage(
		archSess.Harness,
		archSess.Model,
		hostHarnesses,
		tl,
		false,
	)

	msgs := app.buildTimelineFromSnapshotIndexed(archSess, tl, diffPayload, snap, pendingExpandedByKey)
	if len(th.Messages) > 0 {
		archIncomplete := tl.TimelineIncomplete || (app.pool != nil && !app.pool.IsSessionTimelineBackfilled(archID))
		if len(msgs) == 0 {
			if archIncomplete {
				msgs = append([]*timelineMessage(nil), th.Messages...)
			}
		} else if archIncomplete {
			msgs = mergePreservedTimelineMessages(th.Messages, msgs)
			reconcileTimelineMessages(th.Messages, msgs)
		} else {
			reconcileTimelineMessages(th.Messages, msgs)
		}
	} else if len(msgs) > 0 {
		reconcileTimelineMessages(nil, msgs)
	}
	th.Messages = msgs
	th.TimelineIncomplete = tl.TimelineIncomplete
	th.QueuedTurns = queuedTurns
	th.LastError = lastErr
	th.ContextUsage = contextUsage
	changedSessions[archID] = true
}

func (app *App) syncEphemeralThreadsFromSnapshot(
	snap client.StateSnapshot,
	currentRevs map[string]uint64,
	groupsByProj map[string]*projectGroup,
	hostMap map[string]client.HostState,
	childHarnessesByParent map[string][]protocol.HarnessKind,
	pendingExpandedByKey map[string][]string,
	changedSessions map[string]bool,
) {
	prevMap := app.ephemeralThreads
	nextMap := make(map[string]*threadItem)
	for mapKey, sess := range snap.Sessions {
		if strings.TrimSpace(sess.ID) == "" {
			sess.ID = strings.TrimSpace(mapKey)
		}
		if sess.ID == "" || !sess.Ephemeral || sess.Archived {
			continue
		}

		pg := groupsByProj[sess.ProjectID]
		isGit := snap.IsGitProject(sess.ProjectID)
		if pg != nil && !pg.IsGit() {
			isGit = false
		}
		projID := sess.ProjectID
		projName := projID
		resolvedHostID := sess.HostID
		capsule := sess.HostID
		iconPNGBase64 := ""
		iconHash := ""
		defaultBranch := ""
		if isGit {
			defaultBranch = "main"
		}
		if pg != nil {
			projID = pg.ID
			projName = pg.Name
			resolvedHostID = pg.HostID
			capsule = pg.HostCapsule
			iconPNGBase64 = pg.IconPNGBase64
			iconHash = pg.IconHash
			if isGit && strings.TrimSpace(pg.DefaultBranch) != "" {
				defaultBranch = strings.TrimSpace(pg.DefaultBranch)
			}
		} else {
			if projID == "" {
				projID = "proj-" + sess.HostID
				projName = projID
			}
			if hs, ok := lookupPoolHostState(sess.HostID, hostMap, snap.Hosts); ok {
				resolvedHostID = hs.Host.ID
				capsule = formatHostCapsule(hs)
			}
			if capsule == "" {
				capsule = "local"
			}
		}

		wtName := ""
		wtPath := ""
		branchName := defaultBranch
		baseBranch := ""
		isMainWT := false
		var matchedWT *protocol.WorktreeInfo
		if isGit {
			wtName = "main"
			isMainWT = sess.WorktreeID == ""
			for i := range snap.Worktrees[sess.ProjectID] {
				wt := snap.Worktrees[sess.ProjectID][i]
				if wt.ID == sess.WorktreeID || (sess.WorktreeID == "" && wt.IsMain) {
					matchedWT = &wt
					if wt.Name != "" {
						wtName = wt.Name
					}
					if wt.Path != "" {
						wtPath = wt.Path
					}
					if wt.Branch != "" {
						branchName = wt.Branch
					}
					baseBranch = wt.BaseBranch
					isMainWT = wt.IsMain
					break
				}
			}
		} else {
			for i := range snap.Worktrees[sess.ProjectID] {
				wt := snap.Worktrees[sess.ProjectID][i]
				if wt.ID == sess.WorktreeID || (sess.WorktreeID == "" && wt.IsMain) {
					matchedWT = &wt
					if wt.Path != "" {
						wtPath = wt.Path
					}
					break
				}
			}
			if wtPath == "" && pg != nil {
				wtPath = strings.TrimSpace(pg.RootPath)
			}
		}

		modelLabel := sess.Model
		if modelLabel == "" {
			modelLabel = string(sess.Harness)
		}
		if modelLabel == "" {
			modelLabel = "codex"
		}

		var pendingAppr *protocol.ApprovalRequest
		if list := snap.Approvals[sess.ID]; len(list) > 0 {
			cp := list[0]
			pendingAppr = &cp
		}

		var diffPayload protocol.DiffUpdatedPayload
		hasDiffPayload := false
		if isGit {
			if d, ok := snap.Diffs[sess.ID]; ok {
				diffPayload = d
				hasDiffPayload = true
			} else if sess.WorktreeID != "" {
				if d, ok := snap.DiffForWorktree(sess.WorktreeID); ok {
					diffPayload = d
					hasDiffPayload = true
				}
			}
		}

		var srcCtx *protocol.SessionSourceContext
		if sess.SourceContext != nil {
			cpCtx := *sess.SourceContext
			srcCtx = &cpCtx
			if !isGit {
				srcCtx.Branch = ""
				if matchedWT != nil && strings.TrimSpace(matchedWT.Path) != "" {
					wtCleanPath := strings.TrimSpace(matchedWT.Path)
					ctxCleanPath := strings.TrimSpace(srcCtx.WorktreePath)
					if ctxCleanPath == "" || !strings.EqualFold(filepath.Clean(ctxCleanPath), filepath.Clean(wtCleanPath)) {
						srcCtx.WorktreePath = wtCleanPath
					}
				}
			} else if matchedWT != nil && sess.WorktreeID != "" {
				wtBranch := strings.TrimSpace(matchedWT.Branch)
				wtCleanPath := strings.TrimSpace(matchedWT.Path)
				ctxBranch := strings.TrimSpace(srcCtx.Branch)
				ctxCleanPath := strings.TrimSpace(srcCtx.WorktreePath)
				pathDisagrees := wtCleanPath != "" && (ctxCleanPath == "" || !strings.EqualFold(filepath.Clean(ctxCleanPath), filepath.Clean(wtCleanPath)))
				if wtBranch != "" && (ctxBranch == "" || pathDisagrees) {
					srcCtx.Branch = wtBranch
				}
				if pathDisagrees {
					srcCtx.WorktreePath = wtCleanPath
				}
			}
			if wtPath == "" && strings.TrimSpace(srcCtx.WorktreePath) != "" {
				wtPath = strings.TrimSpace(srcCtx.WorktreePath)
			}
		}

		overlaps := snap.OverlapsForSession(sess.ID)
		var presence *protocol.PeerPresence
		if pres, ok := snap.PeerPresences[sess.ID]; ok {
			cpPres := pres
			presence = &cpPres
		}

		var prevTh *threadItem
		if prevMap != nil {
			prevTh = prevMap[sess.ID]
		}
		if prevTh == nil && app.viewingEphemeralThread != nil && app.viewingEphemeralThread.ID == sess.ID {
			prevTh = app.viewingEphemeralThread
		}

		tl := snap.Timelines[sess.ID]
		curRev := currentRevs[sess.ID]
		prevRev, hadPrevRev := app.syncedSessionRevs[sess.ID]
		sessionChanged := !hadPrevRev || prevRev == 0 || prevRev != curRev || prevTh == nil || tl != nil
		usedHarnesses := client.MergeUsedHarnesses(sess.UsedHarnesses, childHarnessesByParent[sess.ID]...)

		if !sessionChanged {
			prevTh.ProjectID = projID
			prevTh.ProjectName = projName
			prevTh.IconPNGBase64 = iconPNGBase64
			prevTh.IconHash = iconHash
			prevTh.HostID = resolvedHostID
			prevTh.HostCapsule = capsule
			prevTh.ParentSessionID = strings.TrimSpace(sess.ParentSessionID)
			prevTh.WorktreeID = sess.WorktreeID
			prevTh.WorktreeName = wtName
			prevTh.WorktreePath = wtPath
			prevTh.BranchName = branchName
			prevTh.BaseBranch = baseBranch
			prevTh.IsMainWorktree = isMainWT
			prevTh.Title = sess.Title
			prevTh.Age = formatRelativeAge(sess.UpdatedAt)
			prevTh.CreatedAt = sess.CreatedAt
			prevTh.UpdatedAt = sess.UpdatedAt
			prevTh.LastCompletedAt = cloneTimePtr(sess.LastCompletedAt)
			prevTh.Harness = sess.Harness
			prevTh.LastTurnHarness = sess.LastTurnHarness
			prevTh.UsedHarnesses = usedHarnesses
			prevTh.Role = sess.Role
			prevTh.Ephemeral = true
			prevTh.ModelLabel = modelLabel
			prevTh.ReasoningEffort = sess.ReasoningEffort
			prevTh.AccessMode = sess.AccessMode
			prevTh.Status = sess.Status
			prevTh.BackgroundSubagents = sess.BackgroundSubagents
			prevTh.BackgroundTools = sess.BackgroundTools
			prevTh.BackgroundActivities = append([]protocol.BackgroundActivity(nil), sess.BackgroundActivities...)
			prevTh.Unread = sess.Unread
			prevTh.Muted = sess.Muted
			prevTh.Pinned = false
			prevTh.Capabilities = sess.Capabilities
			prevTh.SourceContext = srcCtx
			prevTh.PendingApproval = pendingAppr
			prevTh.OverlapCount = len(overlaps)
			prevTh.PeerOverlaps = overlaps
			prevTh.PeerPresence = presence
			if !isGit {
				prevTh.Additions = 0
				prevTh.Deletions = 0
				prevTh.RawPatch = ""
			} else if hasDiffPayload {
				additions, deletions := 0, 0
				for _, f := range diffPayload.Files {
					if f.Additions > 0 {
						additions += f.Additions
					}
					if f.Deletions > 0 {
						deletions += f.Deletions
					}
				}
				if additions == 0 && diffPayload.TotalAdditions > 0 {
					additions = diffPayload.TotalAdditions
				}
				if deletions == 0 && diffPayload.TotalDeletions > 0 {
					deletions = diffPayload.TotalDeletions
				}
				prevTh.Additions = additions
				prevTh.Deletions = deletions
				prevTh.RawPatch = diffPayload.Patch
			}
			nextMap[sess.ID] = prevTh
			continue
		}

		changedSessions[sess.ID] = true

		additions := 0
		deletions := 0
		if isGit {
			additions = sess.Additions
			deletions = sess.Deletions
			if hasDiffPayload {
				additions = 0
				deletions = 0
				for _, f := range diffPayload.Files {
					if f.Additions > 0 {
						additions += f.Additions
					}
					if f.Deletions > 0 {
						deletions += f.Deletions
					}
				}
				if additions == 0 && diffPayload.TotalAdditions > 0 {
					additions = diffPayload.TotalAdditions
				}
				if deletions == 0 && diffPayload.TotalDeletions > 0 {
					deletions = diffPayload.TotalDeletions
				}
			}
		}

		var lastErr *protocol.SessionErrorPayload
		var queuedTurns []client.QueuedTurn
		if tl != nil {
			lastErr = app.filterDismissedSessionError(sess.ID, tl.LastError)
			if len(tl.QueuedTurns) > 0 {
				queuedTurns = append([]client.QueuedTurn(nil), tl.QueuedTurns...)
			}
		}

		var hostHarnesses []protocol.HarnessInfo
		if hs, ok := snap.HostByID(sess.HostID); ok {
			hostHarnesses = hs.Harnesses
		} else if hs, ok := lookupPoolHostState(sess.HostID, hostMap, snap.Hosts); ok {
			hostHarnesses = hs.Harnesses
		} else if resolvedHostID != "" {
			if hs, ok := snap.HostByID(resolvedHostID); ok {
				hostHarnesses = hs.Harnesses
			}
		}
		contextUsage := client.ComputeSessionContextUsage(
			sess.Harness,
			sess.Model,
			hostHarnesses,
			tl,
			sess.Status == protocol.SessionRunning,
		)

		msgs := app.buildTimelineFromSnapshotIndexed(sess, tl, diffPayload, snap, pendingExpandedByKey)
		if prevTh != nil && len(prevTh.Messages) > 0 {
			if len(msgs) == 0 {
				if tl == nil || tl.TimelineIncomplete {
					msgs = append([]*timelineMessage(nil), prevTh.Messages...)
				}
			} else if tl != nil && tl.TimelineIncomplete {
				msgs = mergePreservedTimelineMessages(prevTh.Messages, msgs)
				reconcileTimelineMessages(prevTh.Messages, msgs)
			} else {
				reconcileTimelineMessages(prevTh.Messages, msgs)
			}
		} else if len(msgs) > 0 {
			reconcileTimelineMessages(nil, msgs)
		}

		nextTh := threadItem{
			ID:                  sess.ID,
			ProjectID:           projID,
			ProjectName:         projName,
			IconPNGBase64:       iconPNGBase64,
			IconHash:            iconHash,
			HostID:              resolvedHostID,
			HostCapsule:         capsule,
			ParentSessionID:     strings.TrimSpace(sess.ParentSessionID),
			WorktreeID:          sess.WorktreeID,
			WorktreeName:        wtName,
			WorktreePath:        wtPath,
			BranchName:          branchName,
			BaseBranch:          baseBranch,
			IsMainWorktree:      isMainWT,
			SharedWorktreeCount: 1,
			Title:               sess.Title,
			Age:                 formatRelativeAge(sess.UpdatedAt),
			CreatedAt:           sess.CreatedAt,
			UpdatedAt:           sess.UpdatedAt,
			LastCompletedAt:     cloneTimePtr(sess.LastCompletedAt),
			Harness:             sess.Harness,
			LastTurnHarness:     sess.LastTurnHarness,
			UsedHarnesses:       usedHarnesses,
			Role:                sess.Role,
			Ephemeral:           true,
			ModelLabel:          modelLabel,
			ReasoningEffort:     sess.ReasoningEffort,
			AccessMode:          sess.AccessMode,
			Status:              sess.Status,
			TimelineIncomplete:  tl != nil && tl.TimelineIncomplete,
			Unread:              sess.Unread,
			Muted:               sess.Muted,
			Pinned:              false,
			Capabilities:        sess.Capabilities,
			SourceContext:       srcCtx,
			QueuedTurns:         queuedTurns,
			Additions:           additions,
			Deletions:           deletions,
			RawPatch:            diffPayload.Patch,
			PendingApproval:     pendingAppr,
			LastError:           lastErr,
			OverlapCount:        len(overlaps),
			PeerOverlaps:        overlaps,
			PeerPresence:        presence,
			TimelineToolActive:  client.SessionTimelineHasOpenToolStep(tl),
			BackgroundSubagents:  sess.BackgroundSubagents,
			BackgroundTools:      sess.BackgroundTools,
			BackgroundActivities: append([]protocol.BackgroundActivity(nil), sess.BackgroundActivities...),
			ContextUsage:        contextUsage,
			Messages:            msgs,
		}
		var th *threadItem
		if prevTh != nil {
			*prevTh = nextTh
			th = prevTh
		} else {
			th = &nextTh
		}
		nextMap[sess.ID] = th
	}
	app.ephemeralThreads = nextMap
}

func (app *App) syncArchivedModalWithActiveSessions(prevActiveIDs map[string]struct{}, activeSessions map[string]protocol.Session) {
	if app == nil {
		return
	}
	pruned := false
	if len(app.archivedThreads) > 0 {
		kept := app.archivedThreads[:0]
		for _, th := range app.archivedThreads {
			if th != nil {
				if th.Ephemeral {
					pruned = true
					continue
				}
				if sess, isNowActive := activeSessions[th.ID]; isNowActive && !sess.Ephemeral {
					pruned = true
					continue
				}
			}
			kept = append(kept, th)
		}
		app.archivedThreads = kept
	}
	nonEphemeralCount := 0
	activeSetChanged := false
	for id, sess := range activeSessions {
		if sess.Ephemeral {
			continue
		}
		nonEphemeralCount++
		if _, ok := prevActiveIDs[id]; !ok {
			activeSetChanged = true
		}
	}
	if nonEphemeralCount != len(prevActiveIDs) {
		activeSetChanged = true
	}
	if pruned {
		app.notifyArchived()
	}
	if app.IsArchivedModalOpen() && activeSetChanged {
		app.refreshArchivedThreads()
	}
}

func (app *App) syncPeerPolicyFromSnapshot(snap client.StateSnapshot) {
	if app.peerPolicyInFlight || len(snap.PeerPolicies) == 0 {
		return
	}
	hostID := app.activeHostID()
	projectID := ""
	if th := app.activeThread(); th != nil {
		if th.HostID != "" {
			hostID = app.resolvePoolHostID(th.HostID)
		}
		projectID = th.ProjectID
	} else if pg := app.activeProject(); pg != nil {
		if pg.HostID != "" {
			hostID = app.resolvePoolHostID(pg.HostID)
		}
		projectID = pg.ID
	}
	pol, ok := snap.PeerPolicyForProject(hostID, projectID)
	if !ok && hostID != "" {
		pol, ok = snap.PeerPolicyForProject(hostID, "")
	}
	if !ok {
		for _, hs := range snap.Hosts {
			if p, found := snap.PeerPolicyForProject(hs.Host.ID, ""); found {
				pol = p
				ok = true
				break
			}
		}
	}
	if !ok {
		return
	}
	if pol.Policy.Valid() {
		app.peerPolicyMode = pol.Policy
	}
	if pol.Ambient.Valid() {
		app.peerAmbientMode = pol.Ambient
	}
	app.peerSteerOnConflict = pol.SteerOnConflict
}

func (app *App) emitLifecycleHooksFromSnapshot(snap client.StateSnapshot) {
	app.emitLifecycleHooksFromSnapshotDelta(snap, nil, true)
}

func (app *App) emitLifecycleHooksFromSnapshotDelta(
	snap client.StateSnapshot,
	changedSessions map[string]bool,
	fullSnapshot bool,
) {
	if app.vim == nil {
		return
	}
	if app.hookBaselinedHosts == nil {
		app.hookBaselinedHosts = make(map[string]bool)
	}
	if app.hookPrevHostPhase == nil {
		app.hookPrevHostPhase = make(map[string]client.ConnectionPhase)
	}

	hostStateByID := make(map[string]client.HostState, len(snap.Hosts))
	for _, hs := range snap.Hosts {
		hid := strings.TrimSpace(hs.Host.ID)
		if hid != "" {
			hostStateByID[hid] = hs
		}
	}

	isHostBaselined := func(rawHostID string) bool {
		hid := strings.TrimSpace(rawHostID)
		if hid != "" {
			return app.hookBaselinedHosts[hid]
		}
		if len(snap.Hosts) == 1 {
			return app.hookBaselinedHosts[strings.TrimSpace(snap.Hosts[0].Host.ID)]
		}
		return app.hookBaselinedHosts[""]
	}

	isHostCatchingUp := func(rawHostID string) bool {
		hid := strings.TrimSpace(rawHostID)
		if hid == "" && len(snap.Hosts) == 1 {
			hid = strings.TrimSpace(snap.Hosts[0].Host.ID)
		}
		if hid == "" {
			return false
		}
		if app.isHostSyncInFlight(hid) {
			return true
		}
		if hs, ok := hostStateByID[hid]; ok {
			return hs.Hydrating || hs.Phase == client.PhaseSyncingSeq
		}
		return false
	}

	now := app.now()
	nextSeen := make(map[string]bool, len(snap.Sessions))
	nextRunning := make(map[string]bool, len(snap.Sessions))
	nextApprovals := make(map[string]string, len(snap.Sessions))
	nextApprovalIDs := make(map[string]bool, len(app.allPendingApprovals))
	nextPatches := make(map[string]string, len(snap.Sessions))
	nextErrors := make(map[string]bool, len(snap.Sessions))
	nextHostDisc := make(map[string]bool, len(snap.Hosts))
	nextHostPhase := make(map[string]client.ConnectionPhase, len(snap.Hosts))

	var (
		playDone       bool
		playNeedsInput bool
		playAttention  bool
	)

	for _, hs := range snap.Hosts {
		hid := strings.TrimSpace(hs.Host.ID)
		isDisc := hs.Phase == client.PhaseDisconnected
		nextHostDisc[hs.Host.ID] = isDisc
		nextHostPhase[hid] = hs.Phase
		prevPhase := app.hookPrevHostPhase[hid]
		// Only alert on unexpected disconnect from a previously live, baselined host
		// (never during initial startup connect, failed cold-boot dial, or manual disconnect).
		if app.hookBaselinedHosts[hid] &&
			prevPhase == client.PhaseLive &&
			isDisc &&
			hs.LastError != nil &&
			!app.hookHostDisconnected[hs.Host.ID] {
			playAttention = true
			app.notifyDesktopHostDisconnected(hs)
		}
	}

	for _, sess := range snap.Sessions {
		if sess.Ephemeral {
			continue
		}
		hostBaselined := isHostBaselined(sess.HostID)
		hostCatchingUp := isHostCatchingUp(sess.HostID)
		if hostBaselined && hostCatchingUp {
			// Preserve pre-catchup baseline for this host while multi-page replay /
			// re-hydration is in flight so intermediate replay pages never trigger bursts.
			if app.hookSeenSessions[sess.ID] {
				nextSeen[sess.ID] = true
			}
			if app.hookSessionRunning[sess.ID] {
				nextRunning[sess.ID] = true
			}
			if app.hookSessionError[sess.ID] {
				nextErrors[sess.ID] = true
			}
			if prevAppr, ok := app.hookSeenApprovals[sess.ID]; ok {
				nextApprovals[sess.ID] = prevAppr
			}
			if list := snap.Approvals[sess.ID]; len(list) > 0 {
				for _, rawReq := range list {
					if rawReq.ApprovalID != "" && app.hookSeenApprovalIDs[rawReq.ApprovalID] {
						nextApprovalIDs[rawReq.ApprovalID] = true
					}
				}
			}
			if prevPatch, ok := app.hookDiffPatches[sess.ID]; ok {
				nextPatches[sess.ID] = prevPatch
			}
			continue
		}

		canEmit := hostBaselined && !hostCatchingUp
		meta := map[string]string{
			"harness":    string(sess.Harness),
			"session_id": sess.ID,
		}
		nextSeen[sess.ID] = true
		if canEmit && !app.hookSeenSessions[sess.ID] {
			_ = app.vim.EmitHook(vim.HookSessionCreated, meta)
		}

		nowRunning := sess.Status == protocol.SessionRunning
		nextRunning[sess.ID] = nowRunning
		if !sess.Unread {
			delete(app.autoUnreadThreads, sess.ID)
		}
		if canEmit {
			prevRunning := app.hookSessionRunning[sess.ID]
			if !prevRunning && nowRunning {
				delete(app.autoUnreadThreads, sess.ID)
				_ = app.vim.EmitHook(vim.HookTurnStarted, meta)
			} else if prevRunning && sess.Status == protocol.SessionIdle {
				_ = app.vim.EmitHook(vim.HookTurnCompleted, meta)
				suppressedDone := client.ShouldSuppressDoneInSight(
					app.isViewingThread(sess.ID),
					app.isWindowFocused(),
					app.doneInSightQuietEnabled(),
				)
				if !sess.Muted && !suppressedDone {
					playDone = true
					app.notifyDesktopTurnCompleted(sess, snap)
					app.recordBackgroundAttentionPing(sess.ID, sess.Title, sess.Muted, now)
				}
				if sess.Unread {
					if app.isViewingThread(sess.ID) {
						if th := app.findThread(sess.HostID, sess.ID); th != nil {
							app.setThreadUnread(th, false)
						}
					} else {
						if app.autoUnreadThreads == nil {
							app.autoUnreadThreads = make(map[string]bool)
						}
						app.autoUnreadThreads[sess.ID] = true
					}
				}
			}
		}

		isErr := sess.Status == protocol.SessionError
		nextErrors[sess.ID] = isErr
		if canEmit && isErr && !app.hookSessionError[sess.ID] && !sess.Muted {
			playAttention = true
			app.notifyDesktopSessionError(sess, snap)
			app.recordBackgroundAttentionPing(sess.ID, sess.Title, sess.Muted, now)
		}

		apprID := ""
		if list := snap.Approvals[sess.ID]; len(list) > 0 {
			apprID = list[0].ApprovalID
			for _, rawReq := range list {
				reqCopy := rawReq
				if reqCopy.ApprovalID == "" {
					continue
				}
				nextApprovalIDs[reqCopy.ApprovalID] = true
				alreadySeen := app.hookSeenApprovalIDs[reqCopy.ApprovalID] || app.hookSeenApprovals[sess.ID] == reqCopy.ApprovalID
				if !canEmit {
					// Pre-existing approvals loaded during startup/hydration must not
					// auto-summon Peek once the baseline completes.
					if app.autoSummonSeenIDs == nil {
						app.autoSummonSeenIDs = make(map[string]bool)
					}
					app.autoSummonSeenIDs[reqCopy.ApprovalID] = true
					continue
				}
				if !alreadySeen {
					_ = app.vim.EmitHook(vim.HookApprovalRequested, meta)
					if !sess.Muted {
						playNeedsInput = true
						app.notifyDesktopApprovalRequested(sess, &reqCopy, snap)
						app.recordBackgroundAttentionPing(sess.ID, sess.Title, sess.Muted, now)
						app.maybeScheduleAutoSummonForApproval(reqCopy, sess.Muted, now)
					}
				}
			}
		}
		nextApprovals[sess.ID] = apprID

		var patch string
		hasPatchInSnap := false
		if d, ok := snap.Diffs[sess.ID]; ok {
			patch = d.Patch
			hasPatchInSnap = true
		} else if sess.WorktreeID != "" {
			if d, ok := snap.DiffForWorktree(sess.WorktreeID); ok {
				patch = d.Patch
				hasPatchInSnap = true
			}
		}
		if !hasPatchInSnap && !fullSnapshot && changedSessions != nil && !changedSessions[sess.ID] {
			patch = app.hookDiffPatches[sess.ID]
		}
		nextPatches[sess.ID] = patch
		if canEmit && patch != "" && app.hookDiffPatches[sess.ID] != patch {
			_ = app.vim.EmitHook(vim.HookDiffUpdated, meta)
		}
	}

	app.hookSeenSessions = nextSeen
	app.hookSessionRunning = nextRunning
	app.hookSeenApprovals = nextApprovals
	app.hookSeenApprovalIDs = nextApprovalIDs
	app.hookDiffPatches = nextPatches
	app.hookSessionError = nextErrors
	app.hookHostDisconnected = nextHostDisc
	app.hookPrevHostPhase = nextHostPhase

	app.emitPeerLifecycleHooks(snap, isHostBaselined, isHostCatchingUp)

	// Evaluate approval escalations BEFORE marking newly hydrated hosts as baselined
	// so pre-existing >120s approvals record their visual tier & approvalNudged silently
	// without firing startup sounds or OS notifications.
	app.evaluateApprovalEscalations(now)

	// Mark hosts whose initial connect + replay + workspace hydration has settled as baselined.
	if len(snap.Hosts) == 0 {
		app.hookBaselinedHosts[""] = true
	} else {
		for _, hs := range snap.Hosts {
			hid := strings.TrimSpace(hs.Host.ID)
			if hid == "" {
				continue
			}
			if hs.Phase == client.PhaseLive && !hs.Hydrating && !app.isHostSyncInFlight(hid) {
				app.hookBaselinedHosts[hid] = true
			}
		}
	}
	app.hookInitialized = true

	// Coalesce cues per snapshot delta so simultaneous events never stutter audio playback.
	if playNeedsInput {
		app.sound.Play(SoundCueNeedsInput)
	}
	if playDone {
		app.sound.Play(SoundCueDone)
	}
	if playAttention {
		app.sound.Play(SoundCueAttention)
	}
}

type peerHookCandidate struct {
	key        string
	sessionID  string
	msg        protocol.PeerMessage
	isReceiver bool
}

func peerMessageHookKey(sessionID string, pm protocol.PeerMessage) string {
	if id := strings.TrimSpace(pm.ID); id != "" {
		return "id:" + id
	}
	return fmt.Sprintf("anon:%s|%d|%s|%s",
		strings.TrimSpace(sessionID),
		pm.DeliveredSeq,
		pm.CreatedAt.UTC().Format(time.RFC3339Nano),
		strings.TrimSpace(pm.Body),
	)
}

func overlapHookKey(projectID string, ov protocol.FileOverlap) string {
	pid := strings.TrimSpace(ov.ProjectID)
	if pid == "" {
		pid = strings.TrimSpace(projectID)
	}
	sids := append([]string(nil), ov.SessionIDs...)
	sort.Strings(sids)
	return pid + "|" + strings.TrimSpace(ov.FilePath) + "|" + strings.Join(sids, ",")
}

func (app *App) emitPeerLifecycleHooks(
	snap client.StateSnapshot,
	isHostBaselined func(string) bool,
	isHostCatchingUp func(string) bool,
) {
	if app.hookSeenPeerMsgs == nil {
		app.hookSeenPeerMsgs = make(map[string]bool)
	}
	if app.hookLastPeerMsgSeq == nil {
		app.hookLastPeerMsgSeq = make(map[string]uint64)
	}

	projHostByID := make(map[string]string, len(snap.Projects))
	for _, p := range snap.Projects {
		if strings.TrimSpace(p.ID) != "" {
			projHostByID[p.ID] = strings.TrimSpace(p.HostID)
		}
	}
	resolveHostID := func(sessionID, projectID string) string {
		if sess, ok := snap.Sessions[sessionID]; ok && strings.TrimSpace(sess.HostID) != "" {
			return strings.TrimSpace(sess.HostID)
		}
		if hid := projHostByID[strings.TrimSpace(projectID)]; hid != "" {
			return hid
		}
		return ""
	}

	// 1. PeerMessageReceived: deduplicated by message ID (and seq/timestamp fallback),
	// preferring the receiving session so direct messages projected on both sender &
	// recipient timelines emit exactly once and never re-fire on history/ReadAt syncs.
	tlSessionIDs := make([]string, 0, len(snap.Timelines))
	for sid := range snap.Timelines {
		tlSessionIDs = append(tlSessionIDs, sid)
	}
	sort.Strings(tlSessionIDs)

	candidatesByKey := make(map[string]peerHookCandidate)
	for _, sid := range tlSessionIDs {
		tl := snap.Timelines[sid]
		if tl == nil || len(tl.PeerMessages) == 0 {
			continue
		}
		for _, pm := range tl.PeerMessages {
			key := peerMessageHookKey(sid, pm)
			isRecv := strings.TrimSpace(pm.ToSessionID) == sid ||
				(strings.TrimSpace(pm.ToSessionID) == "" && strings.TrimSpace(pm.FromSessionID) != sid)
			cand := peerHookCandidate{
				key:        key,
				sessionID:  sid,
				msg:        pm,
				isReceiver: isRecv,
			}
			if prev, exists := candidatesByKey[key]; !exists || (!prev.isReceiver && cand.isReceiver) {
				candidatesByKey[key] = cand
			}
		}
	}

	orderedMsgs := make([]peerHookCandidate, 0, len(candidatesByKey))
	for _, cand := range candidatesByKey {
		orderedMsgs = append(orderedMsgs, cand)
	}
	sort.SliceStable(orderedMsgs, func(i, j int) bool {
		a, b := orderedMsgs[i].msg, orderedMsgs[j].msg
		if !a.CreatedAt.Equal(b.CreatedAt) {
			return a.CreatedAt.Before(b.CreatedAt)
		}
		if a.DeliveredSeq != b.DeliveredSeq {
			return a.DeliveredSeq < b.DeliveredSeq
		}
		return orderedMsgs[i].key < orderedMsgs[j].key
	})

	for _, cand := range orderedMsgs {
		pm := cand.msg
		targetSID := strings.TrimSpace(pm.ToSessionID)
		if targetSID == "" {
			targetSID = cand.sessionID
		}
		targetHostID := resolveHostID(targetSID, pm.ProjectID)
		hostBaselined := isHostBaselined(targetHostID)
		hostCatchingUp := isHostCatchingUp(targetHostID)
		if hostBaselined && hostCatchingUp {
			continue
		}
		alreadySeen := app.hookSeenPeerMsgs[cand.key]
		if !alreadySeen && strings.TrimSpace(pm.ID) == "" && pm.DeliveredSeq > 0 && pm.DeliveredSeq <= app.hookLastPeerMsgSeq[targetSID] {
			alreadySeen = true
		}
		app.hookSeenPeerMsgs[cand.key] = true
		if pm.DeliveredSeq > app.hookLastPeerMsgSeq[targetSID] {
			app.hookLastPeerMsgSeq[targetSID] = pm.DeliveredSeq
		}
		if !hostBaselined || alreadySeen {
			continue
		}
		harness := ""
		if sess, ok := snap.Sessions[targetSID]; ok {
			harness = string(sess.Harness)
		} else if pm.FromHarness != "" {
			harness = string(pm.FromHarness)
		}
		meta := map[string]string{
			"harness":         harness,
			"session_id":      targetSID,
			"project_id":      strings.TrimSpace(pm.ProjectID),
			"message_id":      strings.TrimSpace(pm.ID),
			"from_session_id": strings.TrimSpace(pm.FromSessionID),
			"to_session_id":   strings.TrimSpace(pm.ToSessionID),
			"from_branch":     strings.TrimSpace(pm.FromBranch),
			"kind":            string(pm.Kind),
		}
		_ = app.vim.EmitHook(vim.HookPeerMessageReceived, meta)
		if pm.Kind == protocol.PeerMsgAlert {
			app.notifyDesktopPeerAlert(pm, targetSID, snap)
			if sess, ok := snap.Sessions[targetSID]; ok {
				app.recordBackgroundAttentionPing(targetSID, sess.Title, sess.Muted, app.now())
			} else {
				app.recordBackgroundAttentionPing(targetSID, "", false, app.now())
			}
		}
	}

	// 2. FileOverlapDetected: edge-triggered via hookSeenOverlaps; fires only when a
	// new (project, file_path, sessions) collision appears.
	projIDs := make([]string, 0, len(snap.PeerOverlaps))
	for pid := range snap.PeerOverlaps {
		projIDs = append(projIDs, pid)
	}
	sort.Strings(projIDs)

	nextOverlaps := make(map[string]bool)
	for _, pid := range projIDs {
		for _, ov := range snap.PeerOverlaps[pid] {
			key := overlapHookKey(pid, ov)
			ovProjID := strings.TrimSpace(ov.ProjectID)
			if ovProjID == "" {
				ovProjID = pid
			}
			sids := append([]string(nil), ov.SessionIDs...)
			sort.Strings(sids)
			primarySID := ""
			if len(sids) > 0 {
				primarySID = sids[0]
			}
			ovHostID := resolveHostID(primarySID, ovProjID)
			hostBaselined := isHostBaselined(ovHostID)
			hostCatchingUp := isHostCatchingUp(ovHostID)
			if hostBaselined && hostCatchingUp {
				if app.hookSeenOverlaps[key] {
					nextOverlaps[key] = true
				}
				continue
			}
			nextOverlaps[key] = true
			if !hostBaselined || app.hookSeenOverlaps[key] {
				continue
			}
			harness := ""
			if primarySID != "" {
				if sess, ok := snap.Sessions[primarySID]; ok {
					harness = string(sess.Harness)
				}
			}
			meta := map[string]string{
				"harness":       harness,
				"session_id":    primarySID,
				"project_id":    ovProjID,
				"file_path":     strings.TrimSpace(ov.FilePath),
				"session_ids":   strings.Join(sids, ","),
				"branches":      strings.Join(ov.Branches, ","),
				"same_worktree": strconv.FormatBool(ov.SameWorktree),
			}
			_ = app.vim.EmitHook(vim.HookFileOverlapDetected, meta)
		}
	}
	app.hookSeenOverlaps = nextOverlaps
}

func sessionNotificationLabel(sess protocol.Session) string {
	if title := strings.TrimSpace(sess.Title); title != "" {
		return title
	}
	if id := strings.TrimSpace(sess.ID); id != "" {
		return id
	}
	return "Skein"
}

func sessionWorkspaceRootFromSnapshot(sess protocol.Session, snap client.StateSnapshot) string {
	for _, wt := range snap.Worktrees[sess.ProjectID] {
		if wt.ID == sess.WorktreeID || (sess.WorktreeID == "" && wt.IsMain) {
			if p := strings.TrimSpace(wt.Path); p != "" {
				return p
			}
		}
	}
	if sess.SourceContext != nil {
		if p := strings.TrimSpace(sess.SourceContext.WorktreePath); p != "" {
			return p
		}
	}
	for _, proj := range snap.Projects {
		if proj.ID == sess.ProjectID {
			if p := strings.TrimSpace(proj.RootPath); p != "" {
				return p
			}
			break
		}
	}
	return ""
}

const desktopHostFailedToastKeyPrefix = "host-connect-failed:"

func hostFailedToastKey(hostID string) string {
	return desktopHostFailedToastKeyPrefix + strings.TrimSpace(hostID)
}

func isNonFallbackSecurityRPCError(err *protocol.RPCError) bool {
	if err == nil {
		return false
	}
	return err.ErrorCode == protocol.ErrCertFingerprintMismatch ||
		err.ErrorCode == protocol.ErrRelayE2EEAuthFailed
}

func (app *App) syncReconnectFailureToasts(hosts []client.HostState) {
	if app.hostFailedToastShown == nil {
		app.hostFailedToastShown = make(map[string]bool)
	}
	seen := make(map[string]struct{}, len(hosts))
	m := app.msgs()
	for _, hs := range hosts {
		hid := strings.TrimSpace(hs.Host.ID)
		if hid == "" {
			continue
		}
		seen[hid] = struct{}{}
		if hs.Phase == client.PhaseLive || hs.ReconnectFailures == 0 {
			if app.hostFailedToastShown[hid] {
				delete(app.hostFailedToastShown, hid)
				app.dismissToastByKey(hostFailedToastKey(hid))
			}
			continue
		}
		if hs.Phase == client.PhaseDisconnected &&
			hs.ReconnectFailures >= client.MaxReconnectFailuresBeforeAlert &&
			!isNonFallbackSecurityRPCError(hs.LastError) &&
			!app.hostFailedToastShown[hid] {
			app.hostFailedToastShown[hid] = true
			hostName := strings.TrimSpace(hs.Host.Name)
			title := m.HostConnectFailedRetries(client.MaxReconnectFailuresBeforeAlert)
			if hostName != "" {
				title = m.HostConnectFailedRetriesNamed(hostName, client.MaxReconnectFailuresBeforeAlert)
			}
			body := ""
			if hs.LastError != nil {
				body = localizeRPCErrorWith(m, hs.LastError)
			}
			if strings.TrimSpace(body) == "" {
				body = m.NotifyBodyErrorFallback()
			}
			targetID := hs.Host.ID
			isLocal := isLocalHostState(hs)
			app.showToastSpec(ToastSpec{
				Title: title,
				Body:  body,
				Tone:  ToastToneDanger,
				Key:   hostFailedToastKey(hid),
				Action: &ToastAction{
					Label: m.ProjectBrowseRemoteRetry(),
					Run: func() {
						delete(app.hostFailedToastShown, hid)
						if app.pool == nil {
							return
						}
						if isLocal {
							app.retryLocalConnect()
							return
						}
						app.beginHostSync(targetID)
						app.bgWG.Add(1)
						go func() {
							defer app.bgWG.Done()
							defer func() {
								app.endHostSync(targetID)
								app.poolDirty.Store(true)
								app.invalidateUI()
							}()
							ctx, cancel := context.WithTimeout(app.bgCtx, 45*time.Second)
							defer cancel()
							if err := app.pool.ConnectHost(ctx, targetID); err != nil {
								app.enqueueActionError(err)
							} else {
								app.refreshHostWorkspace(app.bgCtx, targetID)
							}
						}()
					},
				},
			})
		}
	}
	for hid := range app.hostFailedToastShown {
		if _, ok := seen[hid]; !ok {
			delete(app.hostFailedToastShown, hid)
			app.dismissToastByKey(hostFailedToastKey(hid))
		}
	}
}

func (app *App) notifyDesktopHostDisconnected(hs client.HostState) {
	if app.desktopNotifier == nil {
		return
	}
	m := app.msgs()
	hostLabel := firstNonEmptyString(hs.Host.Name, hs.Host.ID, "local")
	body := ""
	if hs.LastError != nil {
		body = localizeRPCErrorWith(m, hs.LastError)
	}
	if strings.TrimSpace(body) == "" {
		body = m.NotifyBodyErrorFallback()
	}
	app.desktopNotifier.Notify(DesktopNotification{
		Kind:   DesktopNotifyError,
		Title:  m.NotifyTitleHostDisconnected(hostLabel),
		Body:   body,
		HostID: hs.Host.ID,
	})
}

func (app *App) notifyDesktopTurnCompleted(sess protocol.Session, snap client.StateSnapshot) {
	if app.desktopNotifier == nil {
		return
	}
	m := app.msgs()
	body := ""
	if tl := snap.Timelines[sess.ID]; tl != nil {
		for i := len(tl.Messages) - 1; i >= 0; i-- {
			if tl.Messages[i].Role == protocol.RoleAssistant {
				if content := strings.TrimSpace(tl.Messages[i].Content); content != "" {
					body = content
					break
				}
			}
		}
	}
	if body == "" {
		if th := app.findThread(sess.HostID, sess.ID); th != nil {
			for i := len(th.Messages) - 1; i >= 0; i-- {
				if th.Messages[i] != nil && th.Messages[i].Role == protocol.RoleAssistant {
					if content := strings.TrimSpace(th.Messages[i].Content); content != "" {
						body = content
						break
					}
				}
			}
		}
	}
	if body == "" {
		body = m.NotifyBodyDoneFallback()
	}
	app.desktopNotifier.Notify(DesktopNotification{
		Kind:      DesktopNotifyDone,
		Title:     m.NotifyTitleDone(sessionNotificationLabel(sess)),
		Body:      body,
		SessionID: sess.ID,
		HostID:    sess.HostID,
	})
}

func (app *App) notifyDesktopSessionError(sess protocol.Session, snap client.StateSnapshot) {
	if app.desktopNotifier == nil {
		return
	}
	m := app.msgs()
	body := ""
	if tl := snap.Timelines[sess.ID]; tl != nil && tl.LastError != nil {
		body = localizeRPCErrorWith(m, &tl.LastError.Error)
	}
	if strings.TrimSpace(body) == "" {
		if th := app.findThread(sess.HostID, sess.ID); th != nil && th.LastError != nil {
			body = localizeRPCErrorWith(m, &th.LastError.Error)
		}
	}
	if strings.TrimSpace(body) == "" {
		body = m.NotifyBodyErrorFallback()
	}
	app.desktopNotifier.Notify(DesktopNotification{
		Kind:      DesktopNotifyError,
		Title:     m.NotifyTitleError(sessionNotificationLabel(sess)),
		Body:      body,
		SessionID: sess.ID,
		HostID:    sess.HostID,
	})
}

func (app *App) notifyDesktopApprovalRequested(sess protocol.Session, req *protocol.ApprovalRequest, snap client.StateSnapshot) {
	if app.desktopNotifier == nil || req == nil {
		return
	}
	m := app.msgs()
	label := sessionNotificationLabel(sess)
	workspaceRoot := sessionWorkspaceRootFromSnapshot(sess, snap)
	boundary := protocol.ClassifyApprovalBoundary(*req, workspaceRoot)
	isInput := isQuestionApproval(req) || boundary == protocol.BoundaryQuestion

	if isInput {
		firstQuestion := ""
		if len(req.Questions) > 0 {
			firstQuestion = req.Questions[0].Question
		}
		body := firstNonEmptyString(
			firstQuestion,
			req.Message,
			req.Title,
			approvalRequestSummary(req),
			m.NotifyBodyInputFallback(),
		)
		app.desktopNotifier.Notify(DesktopNotification{
			Kind:      DesktopNotifyInput,
			Title:     m.NotifyTitleInput(label),
			Body:      body,
			SessionID: sess.ID,
			HostID:    sess.HostID,
			Boundary:  string(boundary),
		})
		return
	}

	body := firstNonEmptyString(
		approvalRequestSummary(req),
		req.Message,
		m.NotifyBodyApprovalFallback(),
	)
	app.desktopNotifier.Notify(DesktopNotification{
		Kind:      DesktopNotifyApproval,
		Title:     m.NotifyTitleApproval(label),
		Body:      body,
		SessionID: sess.ID,
		HostID:    sess.HostID,
		Boundary:  string(boundary),
	})
}

func (app *App) notifyDesktopPeerAlert(pm protocol.PeerMessage, targetSID string, snap client.StateSnapshot) {
	if app.desktopNotifier == nil {
		return
	}
	hostID := ""
	if sess, ok := snap.Sessions[targetSID]; ok {
		if sess.Muted {
			return
		}
		hostID = sess.HostID
	}
	m := app.msgs()
	sender := firstNonEmptyString(pm.FromTitle, pm.FromBranch, pm.FromSessionID, m.PeerSenderFallback())
	body := firstNonEmptyString(pm.Body, m.NotifyBodyPeerAlertFallback())
	app.desktopNotifier.Notify(DesktopNotification{
		Kind:      DesktopNotifyPeerAlert,
		Title:     m.NotifyTitlePeerAlert(sender),
		Body:      body,
		SessionID: targetSID,
		HostID:    hostID,
	})
}

type timelineBuildEntry struct {
	msg *timelineMessage
	seq uint64
	ts  time.Time
}

func peerBeforeNormal(pSeq uint64, pTS time.Time, nSeq uint64, nTS time.Time) bool {
	if !pTS.IsZero() && !nTS.IsZero() && !pTS.Equal(nTS) {
		return pTS.Before(nTS)
	}
	if pSeq > 0 && nSeq > 0 && pSeq != nSeq {
		return pSeq < nSeq
	}
	return false
}

func peerBuildEntryBeforeNormalEntry(p, n timelineBuildEntry) bool {
	if !p.ts.IsZero() && !n.ts.IsZero() && !p.ts.Equal(n.ts) {
		return p.ts.Before(n.ts)
	}
	if p.seq > 0 && n.seq > 0 && p.seq != n.seq {
		return p.seq < n.seq
	}
	if p.msg != nil && p.msg.PeerCard != nil &&
		(p.msg.PeerCard.WokeTurn || p.msg.PeerCard.SteeredTurn) &&
		n.msg != nil && n.msg.Role == protocol.RoleAssistant {
		return true
	}
	return false
}

func orderDesktopPeerEntries(entries []timelineBuildEntry) {
	if len(entries) <= 1 {
		return
	}
	allSeq := true
	allTS := true
	for _, e := range entries {
		if e.seq == 0 {
			allSeq = false
		}
		if e.ts.IsZero() {
			allTS = false
		}
	}
	switch {
	case allTS:
		sort.SliceStable(entries, func(i, j int) bool {
			if !entries[i].ts.Equal(entries[j].ts) {
				return entries[i].ts.Before(entries[j].ts)
			}
			if entries[i].seq > 0 && entries[j].seq > 0 && entries[i].seq != entries[j].seq {
				return entries[i].seq < entries[j].seq
			}
			return false
		})
	case allSeq:
		sort.SliceStable(entries, func(i, j int) bool {
			return entries[i].seq < entries[j].seq
		})
	}
}

func orderDesktopTimelineMessages(in []client.TimelineMessage) []client.TimelineMessage {
	if len(in) <= 1 {
		return in
	}
	allSeq := true
	alreadySorted := true
	for i, m := range in {
		if m.Seq == 0 {
			allSeq = false
			break
		}
		if i > 0 && m.Seq < in[i-1].Seq {
			alreadySorted = false
		}
	}
	if !allSeq || alreadySorted {
		return in
	}
	out := slices.Clone(in)
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Seq < out[j].Seq
	})
	return out
}

func orderDesktopTimelineThoughts(in []client.ThoughtBlock) []client.ThoughtBlock {
	if len(in) <= 1 {
		return in
	}
	allSeq := true
	alreadySorted := true
	for i, tb := range in {
		if tb.Seq == 0 {
			allSeq = false
			break
		}
		if i > 0 && tb.Seq < in[i-1].Seq {
			alreadySorted = false
		}
	}
	if !allSeq || alreadySorted {
		return in
	}
	out := slices.Clone(in)
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Seq < out[j].Seq
	})
	return out
}

func orderDesktopTimelineTools(in []client.ToolCallState) []client.ToolCallState {
	if len(in) <= 1 {
		return in
	}
	allSeq := true
	alreadySorted := true
	for i, tc := range in {
		if tc.Seq == 0 {
			allSeq = false
			break
		}
		if i > 0 && tc.Seq < in[i-1].Seq {
			alreadySorted = false
		}
	}
	if !allSeq || alreadySorted {
		return in
	}
	out := slices.Clone(in)
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Seq < out[j].Seq
	})
	return out
}

type desktopTurnSeqBucket[T any] struct {
	items    []T
	consumed []bool
	start    int
	seqOf    func(T) uint64
}

func (b *desktopTurnSeqBucket[T]) hasRemaining() bool {
	if b == nil {
		return false
	}
	return b.start < len(b.items)
}

func (b *desktopTurnSeqBucket[T]) drain(maxSeq uint64, takeAll bool) []T {
	if b == nil || b.start >= len(b.items) {
		return nil
	}
	if len(b.consumed) < len(b.items) {
		grown := make([]bool, len(b.items))
		copy(grown, b.consumed)
		b.consumed = grown
	}
	var out []T
	if takeAll || maxSeq == 0 {
		for i := b.start; i < len(b.items); i++ {
			if b.consumed[i] {
				continue
			}
			b.consumed[i] = true
			out = append(out, b.items[i])
		}
		b.start = len(b.items)
		return out
	}
	for i := b.start; i < len(b.items); i++ {
		if b.consumed[i] {
			continue
		}
		seq := b.seqOf(b.items[i])
		if seq == 0 || seq <= maxSeq {
			b.consumed[i] = true
			out = append(out, b.items[i])
		}
	}
	for b.start < len(b.items) && b.consumed[b.start] {
		b.start++
	}
	return out
}

func (b *desktopTurnSeqBucket[T]) hasRemainingAfter(cutoffSeq uint64, pred func(T) bool) bool {
	if b == nil || b.start >= len(b.items) {
		return false
	}
	for i := b.start; i < len(b.items); i++ {
		if i < len(b.consumed) && b.consumed[i] {
			continue
		}
		if b.seqOf(b.items[i]) > cutoffSeq && pred(b.items[i]) {
			return true
		}
	}
	return false
}

func effectiveDesktopMessageAnchor(m client.TimelineMessage) (uint64, time.Time) {
	seq := m.Seq
	if m.LastSeq > seq {
		seq = m.LastSeq
	}
	ts := m.Timestamp
	if !m.UpdatedAt.IsZero() && (ts.IsZero() || m.UpdatedAt.After(ts)) {
		ts = m.UpdatedAt
	}
	return seq, ts
}

func clonePeerTrigger(t *client.PeerTurnTrigger) *client.PeerTurnTrigger {
	if t == nil {
		return nil
	}
	cp := *t
	if len(t.Artifacts) > 0 {
		cp.Artifacts = append([]string(nil), t.Artifacts...)
	}
	return &cp
}

func enrichPeerTurnTriggerFromMessage(trigger *client.PeerTurnTrigger, pm protocol.PeerMessage) {
	if trigger == nil {
		return
	}
	if trigger.FromSessionID == "" {
		trigger.FromSessionID = strings.TrimSpace(pm.FromSessionID)
	}
	if trigger.FromTitle == "" {
		trigger.FromTitle = strings.TrimSpace(pm.FromTitle)
	}
	if trigger.FromHarness == "" {
		trigger.FromHarness = protocol.HarnessKind(strings.TrimSpace(string(pm.FromHarness)))
	}
	if trigger.FromBranch == "" {
		trigger.FromBranch = strings.TrimSpace(pm.FromBranch)
	}
	if !trigger.Kind.Valid() && pm.Kind.Valid() {
		trigger.Kind = pm.Kind
	}
	if trigger.ReplyToID == "" {
		trigger.ReplyToID = strings.TrimSpace(pm.ReplyToID)
	}
	if trigger.Body == "" {
		trigger.Body = strings.TrimSpace(pm.Body)
	}
	if len(trigger.Artifacts) == 0 && len(pm.Artifacts) > 0 {
		trigger.Artifacts = append([]string(nil), pm.Artifacts...)
	}
	if trigger.HopDepth == 0 && pm.HopDepth > 0 {
		trigger.HopDepth = pm.HopDepth
	}
}

func enrichPeerTurnTriggerFromState(
	trigger *client.PeerTurnTrigger,
	presences map[string]protocol.PeerPresence,
	sessions map[string]protocol.Session,
) {
	if trigger == nil {
		return
	}
	fromSID := strings.TrimSpace(trigger.FromSessionID)
	if fromSID == "" {
		return
	}
	if pres, ok := presences[fromSID]; ok {
		if trigger.FromHarness == "" {
			trigger.FromHarness = protocol.HarnessKind(strings.TrimSpace(string(pres.Harness)))
		}
		if trigger.FromBranch == "" {
			trigger.FromBranch = strings.TrimSpace(pres.Branch)
		}
		if trigger.FromTitle == "" {
			trigger.FromTitle = strings.TrimSpace(pres.Title)
		}
	}
	if fromSess, ok := sessions[fromSID]; ok {
		if trigger.FromHarness == "" {
			trigger.FromHarness = protocol.HarnessKind(strings.TrimSpace(string(fromSess.Harness)))
		}
		if trigger.FromBranch == "" && fromSess.SourceContext != nil {
			trigger.FromBranch = strings.TrimSpace(fromSess.SourceContext.Branch)
		}
		if trigger.FromTitle == "" {
			trigger.FromTitle = strings.TrimSpace(fromSess.Title)
		}
	}
}

type aggregatedThought struct {
	turnID         string
	firstThoughtID string
	parts          []string
	durationMs     int64
	streaming      bool
	startedAt      time.Time
	hasAny         bool
}

func (a *aggregatedThought) add(tb client.ThoughtBlock) {
	if !a.hasAny {
		a.hasAny = true
		a.turnID = tb.TurnID
		a.firstThoughtID = tb.ThoughtID
		a.startedAt = tb.Timestamp
	} else {
		if a.firstThoughtID == "" && tb.ThoughtID != "" {
			a.firstThoughtID = tb.ThoughtID
		}
		if !tb.Timestamp.IsZero() && (a.startedAt.IsZero() || tb.Timestamp.Before(a.startedAt)) {
			a.startedAt = tb.Timestamp
		}
	}
	if tb.Content != "" {
		a.parts = append(a.parts, tb.Content)
	}
	if tb.DurationMs > 0 {
		a.durationMs += tb.DurationMs
	}
	if !tb.Completed {
		a.streaming = true
	}
}

func formatThoughtDurationSec(durationMs int64) string {
	if durationMs <= 0 {
		return ""
	}
	sec := float64(durationMs) / 1000.0
	if sec < 0.1 {
		return "0.1"
	}
	return fmt.Sprintf("%.1f", sec)
}

func applyAggregatedThought(tm *timelineMessage, agg *aggregatedThought) {
	if tm == nil || agg == nil || !agg.hasAny {
		return
	}
	tm.ThoughtText = strings.Join(agg.parts, "\n\n")
	tm.ThoughtStreaming = agg.streaming
	tm.ThoughtStartedAt = agg.startedAt
	if !agg.streaming {
		tm.ThoughtSec = formatThoughtDurationSec(agg.durationMs)
	} else {
		tm.ThoughtSec = ""
	}
}

func normalizeDesktopStopReason(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "cancelled", "canceled", "user_cancelled", "aborted":
		return "cancelled"
	case "max_tokens", "length", "max_output_tokens":
		return "max_tokens"
	case "error", "failed":
		return "error"
	default:
		return ""
	}
}

func pendingTurnMsgKey(sessionID, turnID string) string {
	return fmt.Sprintf("turn-pending-%s-%s", sessionID, turnID)
}

func pendingTurnSegmentKey(sessionID, turnID string, segIdx int) string {
	base := pendingTurnMsgKey(sessionID, turnID)
	if segIdx > 0 {
		return fmt.Sprintf("%s-seg-%d", base, segIdx)
	}
	return base
}

func hasActiveToolCall(tcs []client.ToolCallState) bool {
	for _, tc := range tcs {
		switch strings.ToLower(strings.TrimSpace(tc.Status)) {
		case "", "running", "pending", "in_progress":
			return true
		}
	}
	return false
}

func hasActiveWorkLog(wls []protocol.WorkLogPayload) bool {
	for _, wl := range wls {
		if client.IsActivityStatusActive(wl.Status) {
			return true
		}
	}
	return false
}

func hasActiveAssistantForTurn(msgs []*timelineMessage, turnID string) bool {
	tid := strings.TrimSpace(turnID)
	for _, m := range msgs {
		if m == nil || m.Role != protocol.RoleAssistant || m.PeerCard != nil || m.Done {
			continue
		}
		if tid == "" || strings.TrimSpace(m.TurnID) == tid {
			return true
		}
	}
	return false
}

func clearTurnMetricsForUncompletedTurn(msgs []*timelineMessage, turnID string) {
	tid := strings.TrimSpace(turnID)
	if tid == "" {
		return
	}
	for _, m := range msgs {
		if m == nil || m.Role != protocol.RoleAssistant || m.PeerCard != nil {
			continue
		}
		if strings.TrimSpace(m.TurnID) == tid && m.TurnMetrics != nil {
			m.TurnMetrics = nil
		}
	}
}

func indexPendingActivityExpanded(expanded map[string]bool) map[string][]string {
	if len(expanded) == 0 {
		return nil
	}
	var byPendingKey map[string][]string
	for detailKey, open := range expanded {
		if !open || !strings.HasPrefix(detailKey, "turn-pending-") {
			continue
		}
		sep := strings.IndexByte(detailKey, '|')
		if sep <= 0 || sep+1 >= len(detailKey) {
			continue
		}
		prefix := detailKey[:sep]
		itemID := detailKey[sep+1:]
		if byPendingKey == nil {
			byPendingKey = make(map[string][]string)
		}
		byPendingKey[prefix] = append(byPendingKey[prefix], itemID)
	}
	return byPendingKey
}

func normalizePoolActivityPathKey(p string) string {
	clean := strings.TrimSpace(strings.ReplaceAll(p, "\\", "/"))
	if clean == "" {
		return ""
	}
	clean = path.Clean(clean)
	if clean == "." || clean == "/" {
		return ""
	}
	return strings.TrimPrefix(clean, "./")
}

func buildActivitySummaryFromItems(items []client.ActivityItem) client.ActivitySummary {
	if len(items) == 0 {
		return client.ActivitySummary{}
	}
	summary := client.ActivitySummary{
		Items: items,
	}
	seenEdited := make(map[string]bool)
	unkeyedEdits := 0
	for _, it := range items {
		isLinkedFollowUp := it.Collab != nil && it.Collab.Kind == client.CollabKindFollowUp && it.Collab.LinkedItemID != ""
		if !isLinkedFollowUp {
			summary.TotalCount++
		}
		if it.Active {
			summary.ActiveCount++
			if it.Category == client.ActivityCategoryCommand {
				summary.ActiveCommandCount++
			}
		}
		if it.Status == "failed" {
			summary.FailedCount++
		}
		switch it.Category {
		case client.ActivityCategoryCommand:
			summary.CommandCount++
		case client.ActivityCategorySubagent:
			if it.Collab == nil || it.Collab.Kind != client.CollabKindFollowUp {
				summary.SubagentCount++
			}
		case client.ActivityCategoryEdit:
			addedAnyPath := false
			for _, fp := range it.FilePaths {
				norm := normalizePoolActivityPathKey(fp)
				if norm == "" {
					continue
				}
				addedAnyPath = true
				if !seenEdited[norm] {
					seenEdited[norm] = true
					summary.EditedFiles = append(summary.EditedFiles, fp)
				}
			}
			if !addedAnyPath {
				unkeyedEdits++
			}
		default:
			summary.ToolCount++
		}
	}
	summary.EditedFileCount = len(summary.EditedFiles) + unkeyedEdits
	return summary
}

func filterPrecomputedTurnActivityItems(
	tm *timelineMessage,
	turnItems []client.ActivityItem,
	singleActivityMsgInTurn bool,
) ([]client.ActivityItem, bool) {
	if tm == nil || len(turnItems) == 0 {
		return nil, false
	}
	rawIDs := make(map[string]struct{}, len(tm.ToolCalls)+len(tm.WorkLogEntries))
	hasBlankID := false
	for _, tc := range tm.ToolCalls {
		if id := strings.TrimSpace(tc.ToolCallID); id != "" {
			rawIDs[id] = struct{}{}
		} else {
			hasBlankID = true
		}
	}
	for _, wl := range tm.WorkLogEntries {
		if id := strings.TrimSpace(wl.EntryID); id != "" {
			rawIDs[id] = struct{}{}
		} else {
			hasBlankID = true
		}
	}
	if hasBlankID {
		if singleActivityMsgInTurn {
			return turnItems, true
		}
		return nil, false
	}
	if len(rawIDs) == 0 {
		return nil, false
	}

	matchedRaw := make(map[string]struct{}, len(rawIDs))
	allBelong := true
	for _, it := range turnItems {
		id := strings.TrimSpace(it.ID)
		_, direct := rawIDs[id]
		linked := false
		if !direct && it.Collab != nil && it.Collab.Kind == client.CollabKindFollowUp {
			if lid := strings.TrimSpace(it.Collab.LinkedItemID); lid != "" {
				_, linked = rawIDs[lid]
			}
		}
		if direct {
			matchedRaw[id] = struct{}{}
		} else if !linked {
			allBelong = false
		}
	}
	if len(matchedRaw) < len(rawIDs) {
		return nil, false
	}
	if allBelong {
		return turnItems, true
	}

	filtered := make([]client.ActivityItem, 0, len(rawIDs))
	for _, it := range turnItems {
		id := strings.TrimSpace(it.ID)
		if _, ok := rawIDs[id]; ok {
			filtered = append(filtered, it)
			continue
		}
		if it.Collab != nil && it.Collab.Kind == client.CollabKindFollowUp {
			if lid := strings.TrimSpace(it.Collab.LinkedItemID); lid != "" {
				if _, ok := rawIDs[lid]; ok {
					filtered = append(filtered, it)
				}
			}
		}
	}
	if len(filtered) == 0 {
		return nil, false
	}
	return filtered, true
}

func applyPrecomputedMessageActivity(tm *timelineMessage, sum client.ActivitySummary) {
	if tm == nil {
		return
	}
	tm.Activity = sum
	if len(tm.Activity.EditedFiles) > 0 {
		bases := make([]string, 0, len(tm.Activity.EditedFiles))
		for _, fp := range tm.Activity.EditedFiles {
			if base := activityPathBase(fp); base != "" {
				bases = append(bases, base)
			}
		}
		if len(bases) > 0 {
			tm.WorkLogFiles = strings.Join(bases, ", ")
		}
	} else if len(tm.WorkLogEntries) > 0 && tm.WorkLogFiles == "" {
		tm.WorkLogFiles = tm.WorkLogEntries[len(tm.WorkLogEntries)-1].Title
	}
	addSum, delSum := 0, 0
	for _, it := range tm.Activity.Items {
		addSum += it.Additions
		delSum += it.Deletions
	}
	tm.WorkLogAdd = addSum
	tm.WorkLogDel = delSum
}

func (app *App) buildTimelineFromSnapshot(
	sess protocol.Session,
	tl *client.SessionTimeline,
	diff protocol.DiffUpdatedPayload,
) []*timelineMessage {
	return app.buildTimelineFromSnapshotWithState(sess, tl, diff, client.StateSnapshot{})
}

func (app *App) buildTimelineFromSnapshotWithState(
	sess protocol.Session,
	tl *client.SessionTimeline,
	diff protocol.DiffUpdatedPayload,
	snap client.StateSnapshot,
) []*timelineMessage {
	return app.buildTimelineFromSnapshotIndexed(
		sess,
		tl,
		diff,
		snap,
		indexPendingActivityExpanded(app.activityItemExpanded),
	)
}

func (app *App) buildTimelineFromSnapshotIndexed(
	sess protocol.Session,
	tl *client.SessionTimeline,
	diff protocol.DiffUpdatedPayload,
	snap client.StateSnapshot,
	pendingExpandedByKey map[string][]string,
) []*timelineMessage {
	if tl == nil {
		return nil
	}
	var normalEntries []timelineBuildEntry

	// Pre-group cached ActivitySummary items by TurnID once in O(A) so per-turn
	// assistant messages reuse the pool's already-deduplicated summary instead of
	// running client.SummarizeActivity a second time on every sync.
	var activityItemsByTurn map[string][]client.ActivityItem
	if tl.ActivitySummary != nil && len(tl.ActivitySummary.Items) > 0 {
		activityItemsByTurn = make(map[string][]client.ActivityItem)
		for _, it := range tl.ActivitySummary.Items {
			if tid := strings.TrimSpace(it.TurnID); tid != "" {
				activityItemsByTurn[tid] = append(activityItemsByTurn[tid], it)
			}
		}
	}

	orderedMessages := orderDesktopTimelineMessages(tl.Messages)
	orderedThoughts := orderDesktopTimelineThoughts(tl.Thoughts)
	orderedTools := orderDesktopTimelineTools(tl.ToolCalls)

	// Bucket thoughts, tool calls, and worklogs per turnID in chronological sequence
	// order so multi-segment turns (e.g. ask_question lead-in or turn.steered barriers)
	// drain strictly within each segment boundary instead of sucking post-barrier activity
	// back onto the first assistant message.
	thoughtsByTurn := make(map[string]*desktopTurnSeqBucket[client.ThoughtBlock])
	rawThoughtsByTurn := make(map[string][]client.ThoughtBlock, len(orderedThoughts))
	var thoughtTurnOrder []string
	var unkeyedThought aggregatedThought
	for _, tb := range orderedThoughts {
		if tid := strings.TrimSpace(tb.TurnID); tid != "" {
			b, exists := thoughtsByTurn[tid]
			if !exists {
				b = &desktopTurnSeqBucket[client.ThoughtBlock]{seqOf: func(x client.ThoughtBlock) uint64 { return x.Seq }}
				thoughtsByTurn[tid] = b
				thoughtTurnOrder = append(thoughtTurnOrder, tid)
			}
			b.items = append(b.items, tb)
			rawThoughtsByTurn[tid] = append(rawThoughtsByTurn[tid], tb)
		} else {
			unkeyedThought.add(tb)
		}
	}

	toolsByTurn := make(map[string]*desktopTurnSeqBucket[client.ToolCallState])
	toolTurnByID := make(map[string]string, len(orderedTools))
	toolSeqByID := make(map[string]uint64, len(orderedTools))
	var toolTurnOrder []string
	var unkeyedTools []client.ToolCallState
	for _, tc := range orderedTools {
		if tcID := strings.TrimSpace(tc.ToolCallID); tcID != "" {
			if tc.Seq > 0 {
				toolSeqByID[tcID] = tc.Seq
			}
			if tid := strings.TrimSpace(tc.TurnID); tid != "" {
				toolTurnByID[tcID] = tid
			}
		}
		if tid := strings.TrimSpace(tc.TurnID); tid != "" {
			b, exists := toolsByTurn[tid]
			if !exists {
				b = &desktopTurnSeqBucket[client.ToolCallState]{seqOf: func(x client.ToolCallState) uint64 { return x.Seq }}
				toolsByTurn[tid] = b
				toolTurnOrder = append(toolTurnOrder, tid)
			}
			b.items = append(b.items, tc)
		} else {
			unkeyedTools = append(unkeyedTools, tc)
		}
	}

	workLogEffectiveSeq := func(wl protocol.WorkLogPayload) uint64 {
		if wl.Seq > 0 {
			return wl.Seq
		}
		if id := strings.TrimSpace(wl.EntryID); id != "" {
			return toolSeqByID[id]
		}
		return 0
	}
	workLogsByTurn := make(map[string]*desktopTurnSeqBucket[protocol.WorkLogPayload])
	var workLogTurnOrder []string
	var unkeyedWorkLogs []protocol.WorkLogPayload
	for _, wl := range tl.WorkLog {
		tid := strings.TrimSpace(wl.TurnID)
		if tid == "" {
			if entryID := strings.TrimSpace(wl.EntryID); entryID != "" {
				tid = toolTurnByID[entryID]
			}
		}
		if tid != "" {
			b, exists := workLogsByTurn[tid]
			if !exists {
				b = &desktopTurnSeqBucket[protocol.WorkLogPayload]{seqOf: workLogEffectiveSeq}
				workLogsByTurn[tid] = b
				workLogTurnOrder = append(workLogTurnOrder, tid)
			}
			b.items = append(b.items, wl)
		} else {
			unkeyedWorkLogs = append(unkeyedWorkLogs, wl)
		}
	}

	harnessByTurn := make(map[string]protocol.HarnessKind)
	turnHasNonFillerAssistant := make(map[string]bool)
	turnHasSteer := make(map[string]bool)
	for _, msg := range orderedMessages {
		tid := strings.TrimSpace(msg.TurnID)
		if tid == "" {
			continue
		}
		if msg.Harness != "" {
			harnessByTurn[tid] = msg.Harness
		}
		switch msg.Role {
		case protocol.RoleUser:
			if msg.Steered {
				turnHasSteer[tid] = true
			}
		case protocol.RoleAssistant:
			if len(msg.Attachments) > 0 || len(msg.Annotations) > 0 || !client.IsDegenerateToolFillerText(msg.Content) {
				turnHasNonFillerAssistant[tid] = true
			}
		}
	}

	isTurnCompleted := func(turnID string) bool {
		tid := strings.TrimSpace(turnID)
		if tid == "" || len(tl.Turns) == 0 {
			return false
		}
		summary, ok := tl.Turns[tid]
		return ok && summary.Completed
	}

	// Filter out degenerate filler assistant messages (e.g. standalone "." or "\n"
	// emitted before tool calls by kimi/deepseek/grok gateways) before lookahead
	// scanning so their thoughts and tools fold into unified activity cards rather
	// than fragmenting into repeated "." cards with export chips.
	if len(orderedMessages) > 0 {
		isSessionRunning := sess.Status == protocol.SessionRunning
		filtered := make([]client.TimelineMessage, 0, len(orderedMessages))
		for _, msg := range orderedMessages {
			tid := strings.TrimSpace(msg.TurnID)
			turnHasToolsOrWL := (tid != "" && (toolsByTurn[tid] != nil || workLogsByTurn[tid] != nil)) ||
				(tid == "" && (len(unkeyedTools) > 0 || len(unkeyedWorkLogs) > 0))
			turnHasThoughts := (tid != "" && thoughtsByTurn[tid] != nil) ||
				(tid == "" && unkeyedThought.hasAny)
			isTurnRunning := tid != "" && isSessionRunning && !isTurnCompleted(tid)
			if client.IsTransparentFillerAssistantMessage(
				msg,
				turnHasToolsOrWL,
				turnHasThoughts,
				tid != "" && turnHasNonFillerAssistant[tid],
				tid != "" && turnHasSteer[tid],
				isTurnRunning,
			) {
				continue
			}
			filtered = append(filtered, msg)
		}
		orderedMessages = filtered
	}

	// Pre-scan per-message lookahead inside each turnID so completed assistant
	// segments never swallow thoughts/tools/worklogs occurring after a steer
	// barrier or belonging to a later assistant segment.
	nextSteerSeqAfter := make([]uint64, len(orderedMessages))
	hasLaterAssistantInTurn := make([]bool, len(orderedMessages))
	seenSteerSeqByTurn := make(map[string]uint64)
	seenAsstByTurn := make(map[string]bool)
	for i := len(orderedMessages) - 1; i >= 0; i-- {
		m := orderedMessages[i]
		tid := strings.TrimSpace(m.TurnID)
		if tid == "" {
			continue
		}
		nextSteerSeqAfter[i] = seenSteerSeqByTurn[tid]
		hasLaterAssistantInTurn[i] = seenAsstByTurn[tid]
		switch m.Role {
		case protocol.RoleUser:
			if m.Steered && m.Seq > 0 {
				seenSteerSeqByTurn[tid] = m.Seq
			}
		case protocol.RoleAssistant:
			seenAsstByTurn[tid] = true
		}
	}

	peerMsgByID := make(map[string]protocol.PeerMessage, len(tl.PeerMessages))
	allPeerMsgs := make([]protocol.PeerMessage, 0, len(tl.PeerMessages))
	for _, pm := range tl.PeerMessages {
		allPeerMsgs = append(allPeerMsgs, pm)
		if id := strings.TrimSpace(pm.ID); id != "" {
			peerMsgByID[id] = pm
		}
	}
	peerTriggerByTurn := make(map[string]*client.PeerTurnTrigger)
	wokePeerIDs := make(map[string]bool)
	steeredPeerIDs := make(map[string]bool)
	triggerSeqByPeerID := make(map[string]uint64)
	triggerTSByPeerID := make(map[string]time.Time)

	pendingCountByTurn := make(map[string]int)
	assistantTurnSeen := make(map[string]bool)
	var lastAssistant *timelineMessage
	lastUserTurnID := ""
	lastActiveTurnID := ""
	var lastUserTimestamp time.Time
	var lastSteerTimestamp time.Time
	var lastUserHarness protocol.HarnessKind
	pendingUserTurnID := ""
	hasActiveRemainingAfter := func(turnID string, cutoffSeq uint64) bool {
		tid := strings.TrimSpace(turnID)
		if tid == "" {
			return false
		}
		if b := thoughtsByTurn[tid]; b != nil && b.hasRemainingAfter(cutoffSeq, func(tb client.ThoughtBlock) bool { return !tb.Completed }) {
			return true
		}
		if b := toolsByTurn[tid]; b != nil && b.hasRemainingAfter(cutoffSeq, func(tc client.ToolCallState) bool { return client.IsActivityStatusActive(tc.Status) }) {
			return true
		}
		if b := workLogsByTurn[tid]; b != nil && b.hasRemainingAfter(cutoffSeq, func(wl protocol.WorkLogPayload) bool { return client.IsActivityStatusActive(wl.Status) }) {
			return true
		}
		return false
	}

	emitPendingTurnCard := func(turnID string, maxSeq uint64, takeAll bool, settledByBarrier bool) {
		tid := strings.TrimSpace(turnID)
		if tid == "" {
			return
		}
		var turnThoughts []client.ThoughtBlock
		if b := thoughtsByTurn[tid]; b != nil {
			turnThoughts = b.drain(maxSeq, takeAll)
		}
		var tcs []client.ToolCallState
		if b := toolsByTurn[tid]; b != nil {
			tcs = b.drain(maxSeq, takeAll)
		}
		var wls []protocol.WorkLogPayload
		if b := workLogsByTurn[tid]; b != nil {
			wls = b.drain(maxSeq, takeAll)
		}
		if len(turnThoughts) == 0 && len(tcs) == 0 && len(wls) == 0 {
			return
		}
		var agg *aggregatedThought
		if len(turnThoughts) > 0 {
			a := &aggregatedThought{}
			for _, tb := range turnThoughts {
				a.add(tb)
			}
			agg = a
		}
		segIdx := pendingCountByTurn[tid]
		pendingCountByTurn[tid] = segIdx + 1
		key := pendingTurnSegmentKey(sess.ID, tid, segIdx)
		assistantTurnSeen[tid] = true
		pendingCard := &timelineMessage{
			ID:             stableIntID(key),
			MsgKey:         key,
			TurnID:         tid,
			Role:           protocol.RoleAssistant,
			Harness:        resolveTimelineHarness(harnessByTurn[tid], sess.Harness),
			ThoughtOpen:    app.thoughtExpanded[key],
			ToolCalls:      append([]client.ToolCallState(nil), tcs...),
			WorkLogEntries: append([]protocol.WorkLogPayload(nil), wls...),
			PeerTrigger:    clonePeerTrigger(peerTriggerByTurn[tid]),
		}
		if agg != nil && agg.hasAny {
			applyAggregatedThought(pendingCard, agg)
			if pendingCard.ThoughtStreaming && pendingCard.ThoughtStartedAt.IsZero() {
				if tid == strings.TrimSpace(lastUserTurnID) && !lastUserTimestamp.IsZero() {
					pendingCard.ThoughtStartedAt = lastUserTimestamp
				} else {
					pendingCard.ThoughtStartedAt = sess.UpdatedAt
				}
			}
		}
		// Keep settled tool-only turns and pre-steer barrier cards Done=true even when
		// a later turn or post-steer segment is running, and never let orphaned active
		// tools/worklogs on non-running sessions trap isThreadRunning(th) in a busy state.
		turnCompleted := isTurnCompleted(tid)
		hasActiveToolOrWorkLog := sess.Status == protocol.SessionRunning && (hasActiveToolCall(tcs) || hasActiveWorkLog(wls))
		pendingCard.Done = !pendingCard.ThoughtStreaming && !hasActiveToolOrWorkLog && (settledByBarrier || turnCompleted || sess.Status != protocol.SessionRunning)

		var pendingSeq uint64
		var pendingTS time.Time
		for _, tb := range turnThoughts {
			if tb.Seq > 0 && (pendingSeq == 0 || tb.Seq < pendingSeq) {
				pendingSeq = tb.Seq
			}
			if !tb.Timestamp.IsZero() && (pendingTS.IsZero() || tb.Timestamp.Before(pendingTS)) {
				pendingTS = tb.Timestamp
			}
		}
		for _, tc := range tcs {
			if tc.Seq > 0 && (pendingSeq == 0 || tc.Seq < pendingSeq) {
				pendingSeq = tc.Seq
			}
			if !tc.Timestamp.IsZero() && (pendingTS.IsZero() || tc.Timestamp.Before(pendingTS)) {
				pendingTS = tc.Timestamp
			}
		}
		for _, wl := range wls {
			if s := workLogEffectiveSeq(wl); s > 0 && (pendingSeq == 0 || s < pendingSeq) {
				pendingSeq = s
			}
		}
		lastAssistant = pendingCard
		normalEntries = append(normalEntries, timelineBuildEntry{
			msg: pendingCard,
			seq: pendingSeq,
			ts:  pendingTS,
		})
	}

	for idx, m := range orderedMessages {
		tid := strings.TrimSpace(m.TurnID)
		if tid != "" && m.Harness != "" {
			harnessByTurn[tid] = m.Harness
		}
		if m.Role == protocol.RoleUser {
			if m.Steered {
				// Flush any thoughts/tools/worklogs that happened BEFORE this steer barrier
				// so pre-steer activity stays above the steer bubble / peer steer card and
				// post-steer activity renders live below it.
				if tid != "" && m.Seq > 0 {
					emitPendingTurnCard(tid, m.Seq, false, true)
				}
				if tid != "" {
					lastActiveTurnID = tid
				}
				if !m.Timestamp.IsZero() {
					lastSteerTimestamp = m.Timestamp
				}
			} else {
				prevPending := strings.TrimSpace(pendingUserTurnID)
				if prevPending != "" && prevPending != tid {
					emitPendingTurnCard(prevPending, 0, true, true)
					pendingUserTurnID = ""
				}
				if lastActiveTurnID != "" && lastActiveTurnID != tid && lastActiveTurnID != prevPending {
					emitPendingTurnCard(lastActiveTurnID, 0, true, true)
				}
				if tid != "" {
					lastActiveTurnID = tid
				}
			}
			if trigger, ok := client.ParsePeerTurnPrompt(m.Content, m.Steered); ok && trigger != nil {
				trigID := strings.TrimSpace(trigger.MessageID)
				if trigID != "" {
					if pm, exists := peerMsgByID[trigID]; exists {
						enrichPeerTurnTriggerFromMessage(trigger, pm)
					}
				}
				enrichPeerTurnTriggerFromState(trigger, snap.PeerPresences, snap.Sessions)
				if tid != "" {
					prev, exists := peerTriggerByTurn[tid]
					if !exists || prev == nil || (prev.OverlapNotice && !trigger.OverlapNotice) {
						peerTriggerByTurn[tid] = clonePeerTrigger(trigger)
					}
				}
				if !m.Steered {
					pendingUserTurnID = m.TurnID
					lastUserTurnID = m.TurnID
					lastUserTimestamp = m.Timestamp
					lastUserHarness = m.Harness
				}
				if trigID != "" {
					if _, exists := peerMsgByID[trigID]; exists {
						if m.Steered {
							steeredPeerIDs[trigID] = true
						} else if !trigger.OverlapNotice {
							wokePeerIDs[trigID] = true
						}
						if m.Seq > 0 && triggerSeqByPeerID[trigID] == 0 {
							triggerSeqByPeerID[trigID] = m.Seq
						}
						if !m.Timestamp.IsZero() && triggerTSByPeerID[trigID].IsZero() {
							triggerTSByPeerID[trigID] = m.Timestamp
						}
						continue
					}
				}
				synth := client.SynthesizePeerMessageFromTrigger(sess.ID, m, trigger)
				if strings.TrimSpace(synth.ProjectID) == "" {
					synth.ProjectID = sess.ProjectID
				}
				synthID := strings.TrimSpace(synth.ID)
				if synthID != "" {
					if _, dup := peerMsgByID[synthID]; !dup {
						peerMsgByID[synthID] = synth
						allPeerMsgs = append(allPeerMsgs, synth)
					}
					if m.Steered {
						steeredPeerIDs[synthID] = true
					} else if !trigger.OverlapNotice {
						wokePeerIDs[synthID] = true
					}
					if m.Seq > 0 && triggerSeqByPeerID[synthID] == 0 {
						triggerSeqByPeerID[synthID] = m.Seq
					}
					if !m.Timestamp.IsZero() && triggerTSByPeerID[synthID].IsZero() {
						triggerTSByPeerID[synthID] = m.Timestamp
					}
				} else {
					allPeerMsgs = append(allPeerMsgs, synth)
				}
				continue
			}
		}
		key := m.ID
		if key == "" {
			key = fmt.Sprintf("%s-%d", sess.ID, m.Seq)
		}
		atts := formatTimelineAttachmentChips(m.Attachments, m.Annotations)

		pendingKey := ""
		if m.Role == protocol.RoleAssistant && tid != "" {
			segIdx := pendingCountByTurn[tid]
			pendingCountByTurn[tid] = segIdx + 1
			pendingKey = pendingTurnSegmentKey(sess.ID, tid, segIdx)
		}

		thoughtOpen := false
		if open, exists := app.thoughtExpanded[key]; exists {
			thoughtOpen = open
		} else if pendingKey != "" {
			if open, exists := app.thoughtExpanded[pendingKey]; exists {
				thoughtOpen = open
				app.thoughtExpanded[key] = open
			}
		}
		if pendingKey != "" {
			if _, exists := app.toolsExpanded[key]; !exists {
				if open, hadPending := app.toolsExpanded[pendingKey]; hadPending {
					app.toolsExpanded[key] = open
				}
			}
			if len(pendingExpandedByKey) > 0 {
				if itemIDs := pendingExpandedByKey[pendingKey]; len(itemIDs) > 0 {
					for _, itemID := range itemIDs {
						nextDetailKey := key + "|" + itemID
						if _, exists := app.activityItemExpanded[nextDetailKey]; !exists {
							app.activityItemExpanded[nextDetailKey] = true
						}
					}
				}
			}
		}

		tm := &timelineMessage{
			ID:             stableIntID(key),
			MsgKey:         key,
			TurnID:         m.TurnID,
			Role:           m.Role,
			Attachments:    atts,
			RawAttachments: slices.Clone(m.Attachments),
			ThoughtOpen:    thoughtOpen,
			Content:        m.Content,
			Done:           !m.Streaming,
			StopReason:     normalizeDesktopStopReason(m.StopReason),
			Steered:        m.Steered,
		}
		if m.Role == protocol.RoleUser && !m.Steered {
			pendingUserTurnID = m.TurnID
			lastUserTurnID = m.TurnID
			lastUserTimestamp = m.Timestamp
			lastUserHarness = m.Harness
		}
		entrySeq := m.Seq
		entryTS := m.Timestamp
		if m.Role == protocol.RoleAssistant {
			if tid != "" && tid == strings.TrimSpace(pendingUserTurnID) {
				pendingUserTurnID = ""
			}
			tm.Harness = resolveTimelineHarness(m.Harness, sess.Harness)
			if tid != "" {
				assistantTurnSeen[tid] = true
				lastActiveTurnID = tid
				if trig := peerTriggerByTurn[tid]; trig != nil {
					tm.PeerTrigger = clonePeerTrigger(trig)
				}
			}

			effEndSeq := m.Seq
			if m.LastSeq > effEndSeq {
				effEndSeq = m.LastSeq
			}
			var cutoffSeq uint64
			var takeAll bool
			if m.Streaming {
				if nextSteerSeqAfter[idx] > 0 {
					cutoffSeq = nextSteerSeqAfter[idx]
				} else if hasLaterAssistantInTurn[idx] && effEndSeq > 0 {
					cutoffSeq = effEndSeq
				} else {
					takeAll = true
				}
			} else {
				hasProse := strings.TrimSpace(m.Content) != ""
				shouldSplit := effEndSeq > 0 && (nextSteerSeqAfter[idx] > 0 ||
					hasLaterAssistantInTurn[idx] ||
					(hasProse && ((sess.Status == protocol.SessionRunning && !isTurnCompleted(tid)) ||
						hasActiveRemainingAfter(tid, effEndSeq))))
				if shouldSplit {
					cutoffSeq = effEndSeq
				} else {
					takeAll = true
				}
			}

			if tid != "" {
				if b := thoughtsByTurn[tid]; b != nil {
					if turnThoughts := b.drain(cutoffSeq, takeAll); len(turnThoughts) > 0 {
						agg := &aggregatedThought{}
						for _, tb := range turnThoughts {
							agg.add(tb)
						}
						if agg.hasAny {
							applyAggregatedThought(tm, agg)
							if tm.ThoughtStreaming {
								tm.Done = false
							}
						}
					}
				}
				if b := toolsByTurn[tid]; b != nil {
					if tcs := b.drain(cutoffSeq, takeAll); len(tcs) > 0 {
						tm.ToolCalls = append([]client.ToolCallState(nil), tcs...)
						if sess.Status == protocol.SessionRunning && hasActiveToolCall(tcs) {
							tm.Done = false
						}
					}
				}
				if b := workLogsByTurn[tid]; b != nil {
					if wls := b.drain(cutoffSeq, takeAll); len(wls) > 0 {
						tm.WorkLogEntries = append([]protocol.WorkLogPayload(nil), wls...)
						if sess.Status == protocol.SessionRunning && hasActiveWorkLog(wls) {
							tm.Done = false
						}
					}
				}
			}
			lastAssistant = tm
			entrySeq, entryTS = effectiveDesktopMessageAnchor(m)
		}
		normalEntries = append(normalEntries, timelineBuildEntry{
			msg: tm,
			seq: entrySeq,
			ts:  entryTS,
		})
	}

	// Flush remaining unattached keyed thoughts/tools/worklogs into synthetic assistant
	// cards (critical for Turn 2+ before the assistant's first message.delta arrives, as
	// well as post-steer and post-intermediate-message activity within an ongoing turn).
	seenUnattachedTurn := make(map[string]bool)
	flushRemainingTurn := func(turnID string) {
		if seenUnattachedTurn[turnID] {
			return
		}
		seenUnattachedTurn[turnID] = true
		settled := lastActiveTurnID != "" && turnID != lastActiveTurnID
		emitPendingTurnCard(turnID, 0, true, settled)
	}
	for _, turnID := range thoughtTurnOrder {
		if b := thoughtsByTurn[turnID]; b != nil && b.hasRemaining() {
			flushRemainingTurn(turnID)
		}
	}
	for _, turnID := range toolTurnOrder {
		if b := toolsByTurn[turnID]; b != nil && b.hasRemaining() {
			flushRemainingTurn(turnID)
		}
	}
	for _, turnID := range workLogTurnOrder {
		if b := workLogsByTurn[turnID]; b != nil && b.hasRemaining() {
			flushRemainingTurn(turnID)
		}
	}

	var unkeyedCard *timelineMessage
	if unkeyedThought.hasAny || len(unkeyedTools) > 0 {
		key := fmt.Sprintf("turn-pending-%s-%d", sess.ID, len(normalEntries))
		if unkeyedThought.firstThoughtID != "" {
			key = "thought-" + unkeyedThought.firstThoughtID
		} else if len(unkeyedTools) > 0 && unkeyedTools[0].ToolCallID != "" {
			key = "tool-" + unkeyedTools[0].ToolCallID
		}
		pendingCard := &timelineMessage{
			ID:          stableIntID(key),
			MsgKey:      key,
			Role:        protocol.RoleAssistant,
			Harness:     sess.Harness,
			ThoughtOpen: app.thoughtExpanded[key],
			ToolCalls:   append([]client.ToolCallState(nil), unkeyedTools...),
		}
		unkeyedCard = pendingCard
		if trimmedLastUser := strings.TrimSpace(lastUserTurnID); trimmedLastUser != "" && !assistantTurnSeen[trimmedLastUser] {
			pendingCard.TurnID = lastUserTurnID
			pendingCard.PeerTrigger = clonePeerTrigger(peerTriggerByTurn[trimmedLastUser])
		}
		if unkeyedThought.hasAny {
			applyAggregatedThought(pendingCard, &unkeyedThought)
			if pendingCard.ThoughtStreaming && pendingCard.ThoughtStartedAt.IsZero() {
				if !lastUserTimestamp.IsZero() {
					pendingCard.ThoughtStartedAt = lastUserTimestamp
				} else {
					pendingCard.ThoughtStartedAt = sess.UpdatedAt
				}
			}
		}
		// Keep unbound historical unkeyed cards (and unkeyed cards bound to an
		// already-completed turn) Done=true even when a later turn is running,
		// while keeping orphaned tools on non-running sessions Done=true.
		unkeyedActiveTool := sess.Status == protocol.SessionRunning && hasActiveToolCall(unkeyedTools)
		unkeyedLiveBySession := sess.Status == protocol.SessionRunning &&
			((pendingCard.TurnID != "" && !isTurnCompleted(pendingCard.TurnID)) || strings.TrimSpace(lastUserTurnID) == "")
		pendingCard.Done = !pendingCard.ThoughtStreaming && !unkeyedActiveTool && !unkeyedLiveBySession
		var pendingSeq uint64
		var pendingTS time.Time
		if unkeyedThought.hasAny && !unkeyedThought.startedAt.IsZero() {
			pendingTS = unkeyedThought.startedAt
		}
		if len(unkeyedTools) > 0 {
			pendingSeq = unkeyedTools[0].Seq
			if pendingTS.IsZero() {
				pendingTS = unkeyedTools[0].Timestamp
			}
		}
		lastAssistant = pendingCard
		normalEntries = append(normalEntries, timelineBuildEntry{
			msg: pendingCard,
			seq: pendingSeq,
			ts:  pendingTS,
		})
	}

	// Attach truly unkeyed worklogs and the session diff chip to the latest assistant entry.
	if lastAssistant == nil && len(unkeyedWorkLogs) > 0 {
		key := fmt.Sprintf("worklog-%s-%d", sess.ID, len(unkeyedWorkLogs))
		wlMsg := &timelineMessage{
			ID:      stableIntID(key),
			MsgKey:  key,
			Role:    protocol.RoleAssistant,
			Harness: resolveTimelineHarness(lastUserHarness, sess.Harness),
			Done:    sess.Status != protocol.SessionRunning,
		}
		lastAssistant = wlMsg
		normalEntries = append(normalEntries, timelineBuildEntry{msg: wlMsg})
	}
	if lastAssistant != nil {
		asst := lastAssistant
		if len(unkeyedWorkLogs) > 0 {
			asst.WorkLogEntries = append(asst.WorkLogEntries, unkeyedWorkLogs...)
		}
		if len(diff.Files) > 0 && snap.IsGitProject(sess.ProjectID) {
			asst.ShowFilesChip = true
			// Snapshot the diff stats onto the message so the inline summary never
			// reads app.diffFiles, which follows whatever worktree is active now.
			asst.FilesChanged = len(diff.Files)
			asst.DiffAdd, asst.DiffDel = 0, 0
			for _, f := range diff.Files {
				asst.DiffAdd += max(0, f.Additions)
				asst.DiffDel += max(0, f.Deletions)
			}
		}
	}

	activityMsgCountByTurn := make(map[string]int)
	for _, entry := range normalEntries {
		if entry.msg == nil || entry.msg.Role != protocol.RoleAssistant {
			continue
		}
		if len(entry.msg.ToolCalls) == 0 && len(entry.msg.WorkLogEntries) == 0 {
			continue
		}
		if tid := strings.TrimSpace(entry.msg.TurnID); tid != "" {
			activityMsgCountByTurn[tid]++
		}
	}

	lastAssistantIdxByTurn := make(map[string]int)
	for i, entry := range normalEntries {
		if entry.msg == nil || entry.msg.Role != protocol.RoleAssistant {
			continue
		}
		tm := entry.msg
		tid := strings.TrimSpace(tm.TurnID)
		if len(tm.ToolCalls) > 0 || len(tm.WorkLogEntries) > 0 {
			hasUnkeyed := (tm == unkeyedCard) || (tm == lastAssistant && len(unkeyedWorkLogs) > 0)
			appliedPrecomputed := false
			if tid != "" && !hasUnkeyed && len(activityItemsByTurn) > 0 {
				if turnItems := activityItemsByTurn[tid]; len(turnItems) > 0 {
					if filtered, ok := filterPrecomputedTurnActivityItems(tm, turnItems, activityMsgCountByTurn[tid] == 1); ok {
						applyPrecomputedMessageActivity(tm, buildActivitySummaryFromItems(filtered))
						appliedPrecomputed = true
					}
				}
			}
			if !appliedPrecomputed {
				populateMessageActivity(tm)
				client.EnrichSubagentCollabContext(tm.Activity.Items, resolveTimelineHarness(tm.Harness, sess.Harness), sess.Model, sess.ReasoningEffort)
			}
		}
		if tid != "" {
			lastAssistantIdxByTurn[tid] = i
		}
	}
	for i, entry := range normalEntries {
		tm := entry.msg
		if tm == nil || tm.Role != protocol.RoleAssistant {
			continue
		}
		tid := strings.TrimSpace(tm.TurnID)
		if tid != "" {
			if lastAssistantIdxByTurn[tid] != i {
				continue
			}
			var summaryPtr *client.TurnSummary
			if len(tl.Turns) > 0 {
				if s, ok := tl.Turns[tid]; ok {
					sCopy := s
					summaryPtr = &sCopy
				}
			}
			if tm.StopReason == "" && summaryPtr != nil {
				tm.StopReason = normalizeDesktopStopReason(summaryPtr.StopReason)
			}
			var msgPtr *client.TimelineMessage
			if tm.Content != "" {
				msgPtr = &client.TimelineMessage{
					TurnID:    tid,
					Role:      tm.Role,
					Harness:   tm.Harness,
					Content:   tm.Content,
					Streaming: !tm.Done,
				}
			}
			tm.TurnMetrics = client.ComputeTurnMetrics(tm.Harness, summaryPtr, msgPtr, rawThoughtsByTurn[tid], !tm.Done)
		} else if !tm.Done {
			var msgPtr *client.TimelineMessage
			if tm.Content != "" {
				msgPtr = &client.TimelineMessage{
					Role:      tm.Role,
					Harness:   tm.Harness,
					Content:   tm.Content,
					Streaming: true,
				}
			}
			var unkeyedThoughts []client.ThoughtBlock
			if tm.ThoughtText != "" {
				unkeyedThoughts = []client.ThoughtBlock{{Content: tm.ThoughtText}}
			}
			tm.TurnMetrics = client.ComputeTurnMetrics(tm.Harness, nil, msgPtr, unkeyedThoughts, true)
		}
	}

	// Build collapsible peer collaboration cards from tl.PeerMessages plus any
	// synthesized trigger notices, then interleave chronologically / by sequence
	// with normal timeline messages.
	peerReplyIndex := client.IndexPeerMessagesByID(allPeerMsgs)
	peerRepliesByParent := client.IndexPeerRepliesByParentID(sess.ID, allPeerMsgs, snap.PeerPresences, snap.Sessions)
	ephemeralSubagentChildIDs := client.EphemeralSubagentCardChildIDs(tl.WorkLog)
	var peerEntries []timelineBuildEntry
	for idx, pm := range allPeerMsgs {
		if client.IsSubsumedEphemeralSpawnPeerMessage(sess.ID, pm, ephemeralSubagentChildIDs) {
			continue
		}
		fromHarness := pm.FromHarness
		fromBranch := strings.TrimSpace(pm.FromBranch)
		fromTitle := strings.TrimSpace(pm.FromTitle)
		if fromSID := strings.TrimSpace(pm.FromSessionID); fromSID != "" {
			if pres, ok := snap.PeerPresences[fromSID]; ok {
				if fromHarness == "" {
					fromHarness = pres.Harness
				}
				if fromBranch == "" {
					fromBranch = strings.TrimSpace(pres.Branch)
				}
				if fromTitle == "" {
					fromTitle = strings.TrimSpace(pres.Title)
				}
			}
			if fromSess, ok := snap.Sessions[fromSID]; ok {
				if fromHarness == "" {
					fromHarness = fromSess.Harness
				}
				if fromBranch == "" && fromSess.SourceContext != nil {
					fromBranch = strings.TrimSpace(fromSess.SourceContext.Branch)
				}
				if fromTitle == "" {
					fromTitle = strings.TrimSpace(fromSess.Title)
				}
			}
		}

		toHarness := pm.ToHarness
		toBranch := strings.TrimSpace(pm.ToBranch)
		toTitle := strings.TrimSpace(pm.ToTitle)
		if toSID := strings.TrimSpace(pm.ToSessionID); toSID != "" {
			if pres, ok := snap.PeerPresences[toSID]; ok {
				if toHarness == "" {
					toHarness = pres.Harness
				}
				if toBranch == "" {
					toBranch = strings.TrimSpace(pres.Branch)
				}
				if toTitle == "" {
					toTitle = strings.TrimSpace(pres.Title)
				}
			}
			if toSess, ok := snap.Sessions[toSID]; ok {
				if toHarness == "" {
					toHarness = toSess.Harness
				}
				if toBranch == "" && toSess.SourceContext != nil {
					toBranch = strings.TrimSpace(toSess.SourceContext.Branch)
				}
				if toTitle == "" {
					toTitle = strings.TrimSpace(toSess.Title)
				}
			}
		}

		cp := client.ResolvePeerCounterpart(sess.ID, pm, snap.PeerPresences, snap.Sessions)
		replyCtx, hasReply := client.ResolvePeerReplyContextWithIndex(pm, peerReplyIndex, snap.PeerPresences, snap.Sessions)

		pmID := strings.TrimSpace(pm.ID)
		key := "peer-" + pmID
		if key == "peer-" {
			key = fmt.Sprintf("peer-%s-%d-%d", sess.ID, pm.DeliveredSeq, idx)
		}
		kind := pm.Kind
		if !kind.Valid() {
			kind = protocol.PeerMsgInfo
		}
		isWoke := pmID != "" && wokePeerIDs[pmID]
		isSteered := pmID != "" && steeredPeerIDs[pmID]
		card := &timelinePeerCard{
			MessageID:            pm.ID,
			ProjectID:            pm.ProjectID,
			Direction:            cp.Direction,
			CounterpartSessionID: cp.SessionID,
			CounterpartTitle:     cp.Title,
			CounterpartHarness:   cp.Harness,
			CounterpartBranch:    cp.Branch,
			FromSessionID:        pm.FromSessionID,
			FromTitle:            fromTitle,
			FromHarness:          fromHarness,
			FromBranch:           fromBranch,
			ToSessionID:          pm.ToSessionID,
			ToTitle:              toTitle,
			ToHarness:            toHarness,
			ToBranch:             toBranch,
			Kind:                 kind,
			ReplyToID:            strings.TrimSpace(pm.ReplyToID),
			Body:                 pm.Body,
			Summary:              client.SummarizePeerPreview(pm.Body, 180),
			Artifacts:            append([]string(nil), pm.Artifacts...),
			HopDepth:             pm.HopDepth,
			WokeTurn:             isWoke,
			SteeredTurn:          isSteered,
			Replies:              peerRepliesByParent[strings.TrimSpace(pm.ID)],
			DeliveredSeq:         pm.DeliveredSeq,
			CreatedAt:            pm.CreatedAt,
		}
		if hasReply {
			card.ReplyToSender = replyCtx.SenderTag
			card.ReplyToSenderSessionID = replyCtx.SenderSessionID
			card.ReplyToPreview = replyCtx.Preview
		}
		var trigSeq uint64
		var trigTS time.Time
		if pmID != "" {
			trigSeq = triggerSeqByPeerID[pmID]
			trigTS = triggerTSByPeerID[pmID]
		}
		entrySeq := pm.DeliveredSeq
		if (isWoke || isSteered) && trigSeq > 0 {
			entrySeq = trigSeq
		} else if entrySeq == 0 {
			entrySeq = trigSeq
		}
		entryTS := pm.CreatedAt
		if (isWoke || isSteered) && !trigTS.IsZero() {
			entryTS = trigTS
		} else if entryTS.IsZero() {
			entryTS = trigTS
		}
		peerEntries = append(peerEntries, timelineBuildEntry{
			msg: &timelineMessage{
				ID:       stableIntID(key),
				MsgKey:   key,
				Role:     protocol.RoleSystem,
				PeerCard: card,
				Content:  pm.Body,
				Done:     true,
			},
			seq: entrySeq,
			ts:  entryTS,
		})
	}
	orderDesktopPeerEntries(peerEntries)

	out := make([]*timelineMessage, 0, len(normalEntries)+len(peerEntries)+len(tl.Optimistic))
	ni, pi := 0, 0
	for ni < len(normalEntries) && pi < len(peerEntries) {
		if peerBuildEntryBeforeNormalEntry(peerEntries[pi], normalEntries[ni]) {
			out = append(out, peerEntries[pi].msg)
			pi++
		} else {
			out = append(out, normalEntries[ni].msg)
			ni++
		}
	}
	for ; ni < len(normalEntries); ni++ {
		out = append(out, normalEntries[ni].msg)
	}
	for ; pi < len(peerEntries); pi++ {
		out = append(out, peerEntries[pi].msg)
	}

	// Append optimistic bubbles immediately (P1-6).
	for _, opt := range tl.Optimistic {
		key := "opt-" + opt.ClientMsgID
		steered := opt.Kind == client.OptimisticKindTurnSteer
		out = append(out, &timelineMessage{
			ID:             stableIntID(key),
			MsgKey:         key,
			Role:           protocol.RoleUser,
			Attachments:    formatTimelineAttachmentChips(opt.Attachments, opt.Annotations),
			RawAttachments: slices.Clone(opt.Attachments),
			Content:        opt.Text,
			Done:           true,
			IsOptimistic:   true,
			ClientMsgID:    opt.ClientMsgID,
			DeliveryFailed: opt.DeliveryFailed,
			Steered:        steered,
		})
		if !steered && !opt.DeliveryFailed {
			lastUserTurnID = ""
			lastUserTimestamp = opt.CreatedAt
			lastUserHarness = ""
		} else if steered && !opt.DeliveryFailed && !opt.CreatedAt.IsZero() {
			lastSteerTimestamp = opt.CreatedAt
		}
	}

	// When a turn has started and the harness has not emitted its first thought or answer chunk yet,
	// project an immediate live "Thinking…" placeholder below the latest user prompt, steered bubble,
	// peer-woken card, or peer-steered card.
	if sess.Status == protocol.SessionRunning && len(out) > 0 {
		lastMsg := out[len(out)-1]
		trimmedLastUserTurn := strings.TrimSpace(lastUserTurnID)
		needPending := (lastMsg.Role == protocol.RoleUser && !lastMsg.DeliveryFailed && !lastMsg.Steered) ||
			(lastMsg.PeerCard != nil && lastMsg.PeerCard.WokeTurn && trimmedLastUserTurn != "" && !assistantTurnSeen[trimmedLastUserTurn])
		if needPending {
			key := fmt.Sprintf("turn-pending-%s-%s", sess.ID, lastMsg.MsgKey)
			if trimmedLastUserTurn != "" {
				key = pendingTurnSegmentKey(sess.ID, trimmedLastUserTurn, pendingCountByTurn[trimmedLastUserTurn])
			}
			startedAt := lastUserTimestamp
			if startedAt.IsZero() {
				startedAt = sess.UpdatedAt
			}
			var peerTrig *client.PeerTurnTrigger
			if trimmedLastUserTurn != "" {
				peerTrig = clonePeerTrigger(peerTriggerByTurn[trimmedLastUserTurn])
			}
			out = append(out, &timelineMessage{
				ID:               stableIntID(key),
				MsgKey:           key,
				TurnID:           lastUserTurnID,
				Role:             protocol.RoleAssistant,
				Harness:          resolveTimelineHarness(lastUserHarness, resolveTimelineHarness(harnessByTurn[trimmedLastUserTurn], sess.Harness)),
				ThoughtOpen:      app.thoughtExpanded[key],
				ThoughtStreaming: true,
				ThoughtStartedAt: startedAt,
				PeerTrigger:      peerTrig,
				Done:             false,
			})
		} else if lastMsg.Role == protocol.RoleUser && !lastMsg.DeliveryFailed && lastMsg.Steered {
			tid := strings.TrimSpace(lastMsg.TurnID)
			if tid == "" {
				tid = lastActiveTurnID
			}
			if (tid == "" || !isTurnCompleted(tid)) && !hasActiveAssistantForTurn(out, tid) {
				keySeed := tid
				if keySeed == "" {
					keySeed = lastMsg.MsgKey
				}
				key := fmt.Sprintf("turn-pending-%s-%s-steer-%d", sess.ID, keySeed, lastMsg.ID)
				resolvedHarness := resolveTimelineHarness(harnessByTurn[tid], sess.Harness)
				var turnMetrics *client.TurnMetrics
				if tid != "" && len(tl.Turns) > 0 {
					if s, ok := tl.Turns[tid]; ok {
						sCopy := s
						turnMetrics = client.ComputeTurnMetrics(resolvedHarness, &sCopy, nil, nil, true)
					}
				}
				clearTurnMetricsForUncompletedTurn(out, tid)
				startedAt := lastSteerTimestamp
				if startedAt.IsZero() {
					startedAt = sess.UpdatedAt
				}
				out = append(out, &timelineMessage{
					ID:               stableIntID(key),
					MsgKey:           key,
					TurnID:           tid,
					Role:             protocol.RoleAssistant,
					Harness:          resolvedHarness,
					ThoughtOpen:      app.thoughtExpanded[key],
					ThoughtStreaming: true,
					ThoughtStartedAt: startedAt,
					TurnMetrics:      turnMetrics,
					Done:             false,
				})
			}
		} else if lastMsg.PeerCard != nil && lastMsg.PeerCard.SteeredTurn &&
			lastActiveTurnID != "" && !isTurnCompleted(lastActiveTurnID) && !hasActiveAssistantForTurn(out, lastActiveTurnID) {
			tid := lastActiveTurnID
			key := fmt.Sprintf("turn-pending-%s-%s-peersteer-%d", sess.ID, tid, lastMsg.ID)
			resolvedHarness := resolveTimelineHarness(harnessByTurn[tid], sess.Harness)
			var turnMetrics *client.TurnMetrics
			if len(tl.Turns) > 0 {
				if s, ok := tl.Turns[tid]; ok {
					sCopy := s
					turnMetrics = client.ComputeTurnMetrics(resolvedHarness, &sCopy, nil, nil, true)
				}
			}
			clearTurnMetricsForUncompletedTurn(out, tid)
			startedAt := lastMsg.PeerCard.CreatedAt
			if startedAt.IsZero() {
				startedAt = sess.UpdatedAt
			}
			out = append(out, &timelineMessage{
				ID:               stableIntID(key),
				MsgKey:           key,
				TurnID:           tid,
				Role:             protocol.RoleAssistant,
				Harness:          resolvedHarness,
				ThoughtOpen:      app.thoughtExpanded[key],
				ThoughtStreaming: true,
				ThoughtStartedAt: startedAt,
				TurnMetrics:      turnMetrics,
				Done:             false,
			})
		}
	}
	return out
}

// TimelineMessageDebugForTest is a read-only projection snapshot exposed for
// external gui_test regression suites to inspect exact per-segment timeline
// structure, ActivitySummary scoping, TurnMetrics placement, and row ID adoption.
type TimelineMessageDebugForTest struct {
	ID                    int
	MsgKey                string
	TurnID                string
	Role                  protocol.MessageRole
	Harness               protocol.HarnessKind
	Steered               bool
	Done                  bool
	ThoughtText           string
	ThoughtStreaming      bool
	Content               string
	ToolCallIDs           []string
	WorkLogIDs            []string
	ActivityItemIDs       []string
	ActivitySubagentCount int
	ActivityActiveCount   int
	HasTurnMetrics        bool
	TurnMetricsIsLive     bool
	PeerSteeredTurn       bool
}

// InspectThreadTimelineForTest returns a snapshot of the projected timeline rows
// currently held by the thread (hostID, sessionID).
func (app *App) InspectThreadTimelineForTest(hostID, sessionID string) []TimelineMessageDebugForTest {
	th := app.findThread(hostID, sessionID)
	if th == nil {
		return nil
	}
	out := make([]TimelineMessageDebugForTest, 0, len(th.Messages))
	for _, m := range th.Messages {
		if m == nil {
			continue
		}
		d := TimelineMessageDebugForTest{
			ID:                    m.ID,
			MsgKey:                m.MsgKey,
			TurnID:                m.TurnID,
			Role:                  m.Role,
			Harness:               m.Harness,
			Steered:               m.Steered,
			Done:                  m.Done,
			ThoughtText:           m.ThoughtText,
			ThoughtStreaming:      m.ThoughtStreaming,
			Content:               m.Content,
			ActivitySubagentCount: m.Activity.SubagentCount,
			ActivityActiveCount:   m.Activity.ActiveCount,
			HasTurnMetrics:        m.TurnMetrics != nil,
			TurnMetricsIsLive:     m.TurnMetrics != nil && m.TurnMetrics.IsLive,
			PeerSteeredTurn:       m.PeerCard != nil && m.PeerCard.SteeredTurn,
		}
		for _, tc := range m.ToolCalls {
			d.ToolCallIDs = append(d.ToolCallIDs, tc.ToolCallID)
		}
		for _, wl := range m.WorkLogEntries {
			d.WorkLogIDs = append(d.WorkLogIDs, wl.EntryID)
		}
		for _, it := range m.Activity.Items {
			d.ActivityItemIDs = append(d.ActivityItemIDs, it.ID)
		}
		out = append(out, d)
	}
	return out
}

func resolveTimelineHarness(msgHarness, sessHarness protocol.HarnessKind) protocol.HarnessKind {
	if msgHarness != "" {
		return msgHarness
	}
	return sessHarness
}

func formatTimelineAttachmentChips(atts []protocol.ContextAttachment, anns []protocol.InlineAnnotation) []string {
	if len(atts) == 0 && len(anns) == 0 {
		return nil
	}
	out := make([]string, 0, len(atts)+len(anns))
	for _, a := range atts {
		if strings.EqualFold(strings.TrimSpace(a.Kind), protocol.ContextAttachmentSession) {
			label := strings.TrimSpace(a.Content)
			if label == "" {
				label = strings.TrimSpace(a.Path)
			}
			if label == "" {
				continue
			}
			out = append(out, "◈ @"+label)
			continue
		}
		if strings.EqualFold(strings.TrimSpace(a.Kind), protocol.ContextAttachmentRole) {
			roleName := protocol.CanonicalRoleName(a.Path)
			if roleName == "" {
				continue
			}
			out = append(out, "@"+roleName)
			continue
		}
		p := strings.TrimSpace(a.Path)
		if p == "" {
			continue
		}
		base := protocol.MentionPathDisplayBase(p)
		if base == "" {
			base = filepath.Base(strings.ReplaceAll(p, "\\", "/"))
		}
		if a.StartLine > 0 {
			out = append(out, fmt.Sprintf("@%s:L%d", base, a.StartLine))
		} else {
			out = append(out, "@"+base)
		}
	}
	for _, ann := range anns {
		p := strings.TrimSpace(ann.FilePath)
		if p == "" {
			continue
		}
		base := filepath.Base(strings.ReplaceAll(p, "\\", "/"))
		out = append(out, fmt.Sprintf("@%s:L%d", base, ann.Line))
	}
	return out
}

func lookupPoolHostState(candidate string, hostMap map[string]client.HostState, hosts []client.HostState) (client.HostState, bool) {
	if candidate != "" {
		if hs, ok := hostMap[candidate]; ok {
			return hs, true
		}
	}
	if hs, ok := hostMap["host-local"]; ok {
		return hs, true
	}
	if len(hosts) == 1 {
		return hosts[0], true
	}
	return client.HostState{}, false
}

func (app *App) resolvePoolHostID(candidate string) string {
	if app.pool == nil {
		return candidate
	}
	if candidate != "" {
		if _, ok := app.pool.HostState(candidate); ok {
			return candidate
		}
	}
	if _, ok := app.pool.HostState("host-local"); ok {
		return "host-local"
	}
	if len(app.hosts) == 1 && app.hosts[0].Host.ID != "" {
		if _, ok := app.pool.HostState(app.hosts[0].Host.ID); ok {
			return app.hosts[0].Host.ID
		}
	}
	return candidate
}

func (app *App) invalidatePendingDiffParse() {
	if app == nil {
		return
	}
	app.diffParseSeq.Add(1)
	app.poolMu.Lock()
	app.pendingDiffParse = nil
	app.poolMu.Unlock()
}

func (app *App) syncActiveThreadPanelsFromPool(th *threadItem) {
	_, _ = app.syncActiveThreadPanelsFromPoolResult(th)
}

func (app *App) syncActiveThreadPanelsFromPoolResult(th *threadItem) (diffChanged bool, planChanged bool) {
	if th == nil || !app.usingLivePool || app.pool == nil {
		return false, false
	}
	diffPayload, _, planSteps, hasPlan := app.pool.SessionPanelState(th.ID, th.WorktreeID)
	return app.applyActiveThreadPanelDataResult(th, diffPayload, true, planSteps, hasPlan)
}

func (app *App) syncActiveThreadPanels(th *threadItem, snap client.StateSnapshot) {
	_, _ = app.syncActiveThreadPanelsDelta(th, snap, true)
}

func (app *App) syncActiveThreadPanelsDelta(
	th *threadItem,
	snap client.StateSnapshot,
	diffAuthoritative bool,
) (diffChanged bool, planChanged bool) {
	if th == nil || !app.usingLivePool {
		return false, false
	}
	threadSwitched := th.ID != app.lastSyncedThreadID
	if !diffAuthoritative && threadSwitched && app.pool != nil {
		return app.syncActiveThreadPanelsFromPoolResult(th)
	}
	var diffPayload protocol.DiffUpdatedPayload
	hasDiffInSnap := false
	isGit := snap.IsGitProject(th.ProjectID) && app.threadIsGit(th)
	if isGit {
		if d, ok := snap.Diffs[th.ID]; ok {
			diffPayload = d
			hasDiffInSnap = true
		} else if th.WorktreeID != "" {
			if d, ok := snap.DiffForWorktree(th.WorktreeID); ok {
				diffPayload = d
				hasDiffInSnap = true
			}
		}
	}
	planSteps, hasPlan := snap.Plans[th.ID]
	return app.applyActiveThreadPanelDataResult(th, diffPayload, !isGit || diffAuthoritative || hasDiffInSnap, planSteps, hasPlan)
}

func (app *App) applyActiveThreadPanelData(
	th *threadItem,
	diffPayload protocol.DiffUpdatedPayload,
	planSteps []protocol.PlanStep,
	hasPlan bool,
) {
	_, _ = app.applyActiveThreadPanelDataResult(th, diffPayload, true, planSteps, hasPlan)
}

func (app *App) applyActiveThreadPanelDataResult(
	th *threadItem,
	diffPayload protocol.DiffUpdatedPayload,
	applyDiff bool,
	planSteps []protocol.PlanStep,
	hasPlan bool,
) (diffChanged bool, planChanged bool) {
	if th == nil || !app.usingLivePool {
		return false, false
	}
	threadSwitched := th.ID != app.lastSyncedThreadID
	if !app.threadIsGit(th) {
		if app.clearDiffPanelState() || threadSwitched {
			diffChanged = true
		}
		app.lastSyncedThreadID = th.ID
		if app.rightTab == rightTabDiff || app.rightTab == rightTabFiles {
			app.rightTab = rightTabArtifacts
		}
	} else if applyDiff && (diffPayload.Patch != app.lastSyncedPatch || threadSwitched || !diffFileStatsEqual(app.diffFiles, diffPayload.Files)) {
		diffChanged = true
		app.invalidatePendingDiffParse()
		app.lastSyncedPatch = diffPayload.Patch
		app.lastSyncedThreadID = th.ID
		app.diffFiles = append([]protocol.DiffFileStat(nil), diffPayload.Files...)
		app.diffFilesRev++
		app.parsedPatches = nil
		app.diffPatchParsed = false
		if app.activeFileIdx >= len(app.diffFiles) {
			app.activeFileIdx = max(0, len(app.diffFiles)-1)
		}
		if app.rightPanelOpen && app.rightTab == rightTabDiff {
			app.ensureActiveDiffPatchParsed()
		} else if app.diffState != nil {
			app.diffState.SetPatch(editor.FilePatch{})
		}
	}

	if threadSwitched {
		app.planDirty = false
		app.planEditMode = false
		app.planEditBackup = nil
		ensureString(&app.planNewStepDraft).Set("")
	}
	if !app.planDirty && !app.planEditMode {
		var nextSteps []protocol.PlanStep
		if hasPlan {
			nextSteps = append([]protocol.PlanStep(nil), planSteps...)
		}
		if threadSwitched || !planStepsEqual(app.planSteps, nextSteps) {
			app.planSteps = nextSteps
			planChanged = true
		}
	}
	return diffChanged, planChanged
}

func (app *App) ensureActiveDiffPatchParsedOnly() bool {
	if app == nil || app.diffPatchParsed {
		return false
	}
	app.diffPatchParsed = true
	if strings.TrimSpace(app.lastSyncedPatch) != "" {
		if parsed, err := editor.ParsePatch(app.lastSyncedPatch); err == nil {
			app.parsedPatches = parsed
		} else {
			app.parsedPatches = nil
		}
	} else {
		app.parsedPatches = nil
	}
	if app.activeFileIdx >= len(app.parsedPatches) {
		app.activeFileIdx = max(0, len(app.parsedPatches)-1)
	}
	return true
}

func (app *App) startAsyncDiffPatchParse(threadID, patch string) {
	if app == nil {
		return
	}
	app.diffPatchParsed = true
	app.parsedPatches = nil
	if app.diffState != nil {
		app.diffState.SetPatch(editor.FilePatch{})
	}
	seq := app.diffParseSeq.Add(1)
	app.bgWG.Add(1)
	go func() {
		defer app.bgWG.Done()
		if app.bgCtx != nil && app.bgCtx.Err() != nil {
			return
		}
		var parsed []editor.FilePatch
		if strings.TrimSpace(patch) != "" {
			if p, err := editor.ParsePatch(patch); err == nil {
				parsed = p
			}
		}
		if app.diffParseSeq.Load() != seq {
			return
		}
		app.poolMu.Lock()
		if app.diffParseSeq.Load() == seq {
			app.pendingDiffParse = &pendingDiffParseOutcome{
				seq:      seq,
				threadID: threadID,
				patch:    patch,
				parsed:   parsed,
			}
		}
		app.poolMu.Unlock()
		app.invalidateUI()
	}()
}

func (app *App) drainPendingDiffParse() {
	if app == nil {
		return
	}
	app.poolMu.Lock()
	outcome := app.pendingDiffParse
	app.pendingDiffParse = nil
	app.poolMu.Unlock()
	if outcome == nil {
		return
	}
	if outcome.seq != app.diffParseSeq.Load() ||
		outcome.threadID != app.lastSyncedThreadID ||
		outcome.patch != app.lastSyncedPatch {
		return
	}
	app.parsedPatches = outcome.parsed
	app.diffPatchParsed = true
	if app.activeFileIdx >= len(app.parsedPatches) {
		app.activeFileIdx = max(0, len(app.parsedPatches)-1)
	}
	if len(app.parsedPatches) > 0 {
		app.selectDiffFile(app.activeFileIdx)
	} else if app.diffState != nil {
		app.diffState.SetPatch(editor.FilePatch{})
		app.notifyDiff()
	} else {
		app.notifyDiff()
	}
}

func (app *App) ensureActiveDiffPatchParsed() {
	if app == nil || app.diffPatchParsed {
		return
	}
	if !app.headless && len(app.lastSyncedPatch) > asyncDiffParseThresholdBytes {
		app.startAsyncDiffPatchParse(app.lastSyncedThreadID, app.lastSyncedPatch)
		return
	}
	if !app.ensureActiveDiffPatchParsedOnly() {
		return
	}
	if len(app.parsedPatches) > 0 {
		app.selectDiffFile(app.activeFileIdx)
	} else if app.diffState != nil {
		app.diffState.SetPatch(editor.FilePatch{})
	}
}

func (app *App) activeHostID() string {
	if th := app.activeThread(); th != nil && th.HostID != "" {
		return app.resolvePoolHostID(th.HostID)
	}
	if pg := app.activeProject(); pg != nil && pg.HostID != "" {
		return app.resolvePoolHostID(pg.HostID)
	}
	if len(app.hosts) > 0 {
		return app.hosts[0].Host.ID
	}
	return ""
}

func (app *App) activeHostState() (client.HostState, bool) {
	hid := app.activeHostID()
	if hid == "" {
		return client.HostState{}, false
	}
	if hs, ok := app.hostMap[hid]; ok {
		return hs, true
	}
	for _, hs := range app.hosts {
		if hs.Host.ID == hid {
			return hs, true
		}
	}
	return client.HostState{}, false
}

func (app *App) isActiveHostSyncing() bool {
	if app.pool == nil {
		return false
	}
	hid := app.activeHostID()
	if hid == "" {
		return false
	}
	return app.pool.IsSyncing(hid)
}

func (app *App) hasLivePoolHost(hostID string) bool {
	if app.pool == nil {
		return false
	}
	hid := app.resolvePoolHostID(hostID)
	if hid == "" {
		return false
	}
	hs, ok := app.pool.HostState(hid)
	return ok && hs.Phase == client.PhaseLive
}

func isConnectingOrSyncingPhase(phase client.ConnectionPhase) bool {
	switch phase {
	case client.PhaseConnectingLocal, client.PhaseConnectingSSH, client.PhaseConnectingWSS, client.PhaseFallbackRelay, client.PhaseSyncingSeq:
		return true
	default:
		return false
	}
}

func (app *App) isHostConnectingOrSyncing(hostID string) bool {
	hid := app.resolvePoolHostID(hostID)
	if hid == "" {
		hid = strings.TrimSpace(hostID)
	}
	if hid == "" {
		return false
	}
	if app.pool != nil {
		if hs, ok := app.pool.HostState(hid); ok {
			return isConnectingOrSyncingPhase(hs.Phase)
		}
	}
	for _, hs := range app.hosts {
		if hs.Host.ID == hid {
			return isConnectingOrSyncingPhase(hs.Phase)
		}
	}
	return false
}

func (app *App) isSettingsAddProjectLocked() bool {
	hosts := app.effectiveHosts()
	hasConnecting := false
	hasLive := false
	for _, hs := range hosts {
		phase := hs.Phase
		if app.pool != nil {
			if live, ok := app.pool.HostState(hs.Host.ID); ok {
				phase = live.Phase
			}
		}
		if phase == client.PhaseLive {
			hasLive = true
		} else if isConnectingOrSyncingPhase(phase) {
			hasConnecting = true
		}
	}
	return hasConnecting && !hasLive
}

func (app *App) isSettingsPeerPolicyLocked() bool {
	return app.isSettingsAddProjectLocked()
}

func (app *App) hostBannerStatus(hs client.HostState) string {
	lbl, _, _ := app.hostBannerBadge(app.currentTheme(), hs)
	return lbl
}

func (app *App) hostBannerBadge(spec ThemeSpec, hs client.HostState) (string, style.Color, bool) {
	m := app.msgs()
	if app.isActiveHostSyncing() || hs.Phase == client.PhaseSyncingSeq {
		return "↻ " + m.HostPhaseSyncing(), spec.BadgeWarning, false
	}
	switch hs.Phase {
	case client.PhaseConnectingWSS, client.PhaseConnectingSSH, client.PhaseConnectingLocal, client.PhaseFallbackRelay:
		return app.localizedPhase(hs.Phase), spec.BadgeWarning, false
	case client.PhaseDisconnected:
		if app.usingLivePool {
			return m.HostPhaseDisconnected() + " · " + m.RemoteReconnectAction(), spec.BadgeDeletion, true
		}
	}
	if app.pool != nil && !app.usingLivePool {
		app.poolMu.Lock()
		errStr := app.localConnectErr
		app.poolMu.Unlock()
		if errStr != "" {
			return m.RemoteOfflineFallback(), spec.BadgeWarning, false
		}
	}
	return "", spec.BadgeWarning, false
}

func (app *App) localizedPhase(phase client.ConnectionPhase) string {
	m := app.msgs()
	switch phase {
	case client.PhaseLive:
		return m.HostPhaseLive()
	case client.PhaseSyncingSeq:
		return m.HostPhaseSyncing()
	case client.PhaseConnectingWSS:
		return m.HostPhaseConnectingWSS()
	case client.PhaseFallbackRelay:
		return m.HostPhaseFallbackRelay()
	case client.PhaseConnectingSSH:
		return m.HostPhaseConnectingSSH()
	case client.PhaseConnectingLocal:
		return m.HostPhaseConnectingLocal()
	default:
		return m.HostPhaseDisconnected()
	}
}

func formatHostCapsule(hs client.HostState) string {
	name := hs.Host.Name
	if name == "" {
		name = hs.Host.ID
	}
	switch hs.ActiveMode {
	case protocol.TransportSSH:
		if strings.HasSuffix(name, "·SSH") {
			return name
		}
		return name + "·SSH"
	case protocol.TransportWSS:
		if strings.HasSuffix(name, "·WSS") {
			return name
		}
		return name + "·WSS"
	case protocol.TransportRelay:
		if strings.HasSuffix(name, "·Relay(E2EE)") {
			return name
		}
		return name + "·Relay(E2EE)"
	default:
		if name == "local" {
			return "local"
		}
		return name
	}
}

func buildSecurityAlert(hs client.HostState) *securityAlertState {
	le := hs.LastError
	host := hs.Host.Name
	expected := hs.Host.CertFingerprintSHA256
	actual := ""
	if le != nil && le.Args != nil {
		if v := fmt.Sprint(le.Args["host"]); v != "" && v != "<nil>" {
			host = v
		}
		if v := fmt.Sprint(le.Args["expected"]); v != "" && v != "<nil>" {
			expected = v
		}
		if v := fmt.Sprint(le.Args["actual"]); v != "" && v != "<nil>" {
			actual = v
		}
	}
	if host == "" {
		host = hs.Host.Address
	}
	if host == "" {
		host = hs.Host.ID
	}
	code := protocol.ErrCertFingerprintMismatch
	if le != nil {
		code = le.ErrorCode
	}
	sig := fmt.Sprintf("%s|%s|%s|%s", hs.Host.ID, code, expected, actual)
	return &securityAlertState{
		HostID:    hs.Host.ID,
		Host:      host,
		ErrorCode: code,
		Expected:  expected,
		Actual:    actual,
		Signature: sig,
	}
}

// TriggerSecurityMismatch allows tests or transport listeners to surface the
// P1-5 High-Risk Security Blocking Modal immediately.
func (app *App) TriggerSecurityMismatch(hostID string, rpcErr *protocol.RPCError) {
	if rpcErr == nil {
		return
	}
	hs := client.HostState{
		Host: protocol.HostInfo{
			ID:   hostID,
			Name: hostID,
		},
		Phase:     client.PhaseDisconnected,
		LastError: rpcErr,
	}
	app.dismissAllTransientOverlays(true)
	app.dismissedSecSig = ""
	app.securityAlert = buildSecurityAlert(hs)
	app.stopUsageAutoRefreshTicker()
	if app.vim != nil {
		app.vim.SetMode(vim.ModeOverlay)
		app.vim.SetContext(vim.CtxOverlay)
	}
	app.notifyOverlay()
	app.notifyShell()
	app.notifyVim()
}

func formatFingerprintGroups(fp string) string {
	trimmed := strings.TrimSpace(fp)
	if trimmed == "" {
		return "—"
	}
	prefix := ""
	rest := trimmed
	if idx := strings.IndexByte(trimmed, ':'); idx >= 0 {
		prefix = trimmed[:idx+1] + " "
		rest = trimmed[idx+1:]
	}
	var groups []string
	for i := 0; i < len(rest); i += 4 {
		end := min(i+4, len(rest))
		groups = append(groups, rest[i:end])
	}
	return prefix + strings.Join(groups, " ")
}

func stableIntID(s string) int {
	h := fnv.New32a()
	_, _ = h.Write([]byte(s))
	return int(h.Sum32() & 0x7fffffff)
}

func formatRelativeAge(ts time.Time) string {
	if ts.IsZero() {
		return "now"
	}
	d := time.Since(ts)
	if d < time.Minute {
		return "now"
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	if d < 24*time.Hour {
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}

func cloneTimePtr(ts *time.Time) *time.Time {
	if ts == nil || ts.IsZero() {
		return nil
	}
	cp := ts.UTC()
	return &cp
}

func timeUnixMilliOrZero(ts time.Time) int64 {
	if ts.IsZero() {
		return 0
	}
	return ts.UTC().UnixMilli()
}

func (app *App) threadTrailingKind(th *threadItem) client.SidebarTrailingKind {
	if th == nil {
		return client.SidebarTrailingNone
	}
	rollup := app.parentSubagentRollup(th)
	return client.ResolveSessionTrailingKind(
		th.Status,
		app.isThreadRunning(th),
		th.PendingApproval != nil,
		isQuestionApproval(th.PendingApproval),
		rollup.WaitingApproval,
		rollup.Count,
		th.Unread,
		th.Archived,
	)
}

func (app *App) formatSidebarCompletedAge(th *threadItem, now time.Time) string {
	if th == nil {
		return ""
	}
	ts := th.effectiveCompletedAt()
	unit, count := client.ComputeRelativeAgeBucket(ts, now)
	m := app.msgs()
	switch unit {
	case client.RelativeAgeJustNow:
		return m.SidebarCompletedAgeJustNow()
	case client.RelativeAgeSeconds:
		return m.SidebarCompletedAgeSeconds(count)
	case client.RelativeAgeMinutes:
		return m.SidebarCompletedAgeMinutes(count)
	case client.RelativeAgeHours:
		return m.SidebarCompletedAgeHours(count)
	case client.RelativeAgeDays:
		return m.SidebarCompletedAgeDays(count)
	default:
		return ""
	}
}

func (app *App) runPoolSubmitPrompt(th *threadItem, text string, attachments []protocol.ContextAttachment) {
	if app.pool == nil || th == nil {
		return
	}
	hostID := app.resolvePoolHostID(th.HostID)
	if hostID == "" {
		hostID = app.activeHostID()
	}
	sessionID := th.ID
	attsCopy := append([]protocol.ContextAttachment(nil), attachments...)
	app.scrollTimelineToLatestOnSend()

	app.bgWG.Add(1)
	go func() {
		defer app.bgWG.Done()
		ctx, cancel := context.WithTimeout(app.bgCtx, 25*time.Second)
		defer cancel()
		_, err := app.pool.SendMessage(ctx, hostID, protocol.SendTurnParams{
			SessionID:   sessionID,
			Prompt:      text,
			Attachments: attsCopy,
			Delivery:    protocol.SendDeliveryAuto,
		}, "")
		if err != nil {
			app.enqueueActionError(err)
		}
		app.poolDirty.Store(true)
		app.invalidateUI()
	}()
}

func (app *App) runPoolMergeWorktree(th *threadItem, strategy, commitMsg string) {
	if app.pool == nil || th == nil {
		return
	}
	hostID := app.resolvePoolHostID(th.HostID)
	if hostID == "" {
		hostID = app.activeHostID()
	}
	m := app.msgs()
	params := client.MergeWorktreeParams{
		ProjectID:     th.ProjectID,
		WorktreeID:    th.WorktreeID,
		SourceBranch:  th.BranchName,
		TargetBranch:  app.resolveMergeTargetBranch(th),
		Strategy:      strategy,
		CommitMessage: commitMsg,
	}

	app.bgWG.Add(1)
	go func() {
		defer app.bgWG.Done()
		ctx, cancel := context.WithTimeout(app.bgCtx, 25*time.Second)
		defer cancel()
		err := app.pool.MergeWorktree(ctx, hostID, params)
		if err != nil {
			var rpcErr *protocol.RPCError
			if errors.As(err, &rpcErr) && rpcErr != nil && rpcErr.ErrorCode == protocol.ErrWorktreeConflict {
				files := extractStringSliceArg(rpcErr.Args, "conflicted_files")
				app.poolMu.Lock()
				app.pendingMergeResult = &mergeActionOutcome{
					Conflict: &mergeConflictState{
						ProjectID:       th.ProjectID,
						WorktreeID:      th.WorktreeID,
						Branch:          th.BranchName,
						Strategy:        strategy,
						ConflictedFiles: files,
						Message:         rpcErr.Message,
					},
				}
				app.poolMu.Unlock()
			} else {
				app.poolMu.Lock()
				app.pendingMergeResult = &mergeActionOutcome{ErrText: localizeRPCErrorWith(m, err)}
				app.poolMu.Unlock()
			}
		} else {
			app.poolMu.Lock()
			app.pendingMergeResult = &mergeActionOutcome{
				Success:  true,
				Strategy: strategy,
				Message:  commitMsg,
			}
			app.poolMu.Unlock()
		}
		app.poolDirty.Store(true)
		app.invalidateUI()
	}()
}

func (app *App) applyPendingPoolMergeResult() {
	app.poolMu.Lock()
	res := app.pendingMergeResult
	app.pendingMergeResult = nil
	app.poolMu.Unlock()
	if res == nil {
		return
	}
	app.mergeInFlight = false
	if res.Conflict != nil {
		app.mergeConflict = res.Conflict
		app.commitPopoverOpen.Set(true)
		app.notifyDiff()
		app.notifyOverlay()
		return
	}
	if res.ErrText != "" {
		app.mergeErrText = res.ErrText
		app.commitPopoverOpen.Set(true)
		app.notifyDiff()
		app.notifyOverlay()
		return
	}
	if res.Success {
		app.mergeConflict = nil
		app.mergeErrText = ""
		app.commitPopoverOpen.Set(false)
		if th := app.activeThread(); th != nil {
			app.nextMsgID++
			th.Messages = append(th.Messages, &timelineMessage{
				ID:      app.nextMsgID,
				Role:    protocol.RoleAssistant,
				Content: app.msgs().CommitAppliedMessage(res.Strategy, res.Message),
				Done:    true,
			})
		}
		app.returnToNormalFocus(vim.CtxChat)
		app.notifyWorkspace()
		app.notifyOverlay()
	}
}

func extractStringSliceArg(args map[string]any, key string) []string {
	if args == nil {
		return nil
	}
	raw, ok := args[key]
	if !ok || raw == nil {
		return nil
	}
	switch v := raw.(type) {
	case []string:
		return append([]string(nil), v...)
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s := strings.TrimSpace(fmt.Sprint(item)); s != "" {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

func (app *App) activeHostedUpdates() (hostID string, updatesDir string, releases []protocol.AppUpdateRelease) {
	if app == nil {
		return "", "", nil
	}
	hs, ok := app.activeHostState()
	if !ok && len(app.hosts) > 0 {
		hs = app.hosts[0]
		ok = true
	}
	if !ok {
		return "", "", nil
	}
	hostID = hs.Host.ID
	updatesDir = strings.TrimSpace(hs.UpdatesDir)
	if len(hs.HostedUpdates) > 0 {
		releases = append([]protocol.AppUpdateRelease(nil), hs.HostedUpdates...)
	}
	return hostID, updatesDir, releases
}

func (app *App) activeHostedUpdatesURL() string {
	if app == nil {
		return ""
	}
	hs, ok := app.activeHostState()
	if !ok && len(app.hosts) > 0 {
		hs = app.hosts[0]
		ok = true
	}
	if !ok {
		return ""
	}
	return strings.TrimSpace(hs.UpdatesURL)
}

func (app *App) resolveUpdatesHostID(hostID string) string {
	if app == nil || app.pool == nil {
		return ""
	}
	if hid := strings.TrimSpace(hostID); hid != "" {
		resolved := app.resolvePoolHostID(hid)
		if app.hasLivePoolHost(resolved) {
			return resolved
		}
		return ""
	}
	if hid := app.activeHostID(); hid != "" && app.hasLivePoolHost(hid) {
		return hid
	}
	if hid := app.bestPairingHostID(); hid != "" && app.hasLivePoolHost(hid) {
		return app.resolvePoolHostID(hid)
	}
	for _, hs := range app.hosts {
		if hs.Host.ID != "" && app.hasLivePoolHost(hs.Host.ID) {
			return hs.Host.ID
		}
	}
	return ""
}

func (app *App) canQueryHostUpdates() bool {
	return app.resolveUpdatesHostID("") != ""
}

func (app *App) checkHostUpdatesAsync(hostID string) {
	app.runHostUpdatesOpAsync(hostID, "check", false)
}

func (app *App) checkHostUpdatesQuietAsync(hostID string) {
	app.runHostUpdatesOpAsync(hostID, "check", true)
}

func (app *App) refreshHostUpdatesAsync(hostID string) {
	app.runHostUpdatesOpAsync(hostID, "rescan", false)
}

func (app *App) runHostUpdatesOpAsync(hostID, action string, quiet bool) {
	if app == nil || app.pool == nil || app.updatesBusy {
		return
	}
	resolvedHost := app.resolveUpdatesHostID(hostID)
	if resolvedHost == "" {
		return
	}
	if action != "rescan" {
		action = "check"
	}

	app.updatesReqSeq++
	seq := app.updatesReqSeq
	app.updatesBusy = true
	app.updatesAction = action
	app.updatesErrText = ""
	if !quiet {
		app.updatesStatusText = ""
	}
	msgs := app.msgs()
	app.notifySettings()

	app.bgWG.Add(1)
	go func(reqSeq uint64, hid, op string, isQuiet bool, m locales.Messages) {
		defer app.bgWG.Done()
		ctx, cancel := context.WithTimeout(app.bgCtx, 10*time.Second)
		defer cancel()

		var (
			res protocol.AppUpdateCheckResult
			err error
		)
		if op == "rescan" {
			res, err = app.pool.RefreshAppUpdates(ctx, hid)
		} else {
			res, err = app.pool.CheckAppUpdate(ctx, hid, protocol.AppUpdateCheckParams{})
		}

		if err != nil && app.bgCtx != nil && app.bgCtx.Err() != nil {
			return
		}

		outcome := &pendingAppUpdatesOutcome{
			seq:    reqSeq,
			action: op,
			quiet:  isQuiet,
		}
		if err != nil {
			if !(isQuiet && protocol.IsErrorCode(err, protocol.ErrMethodNotFound)) {
				outcome.errText = localizeRPCErrorWith(m, err)
			}
		} else {
			count := len(res.Releases)
			if count == 0 && res.Release != nil {
				count = 1
			}
			checkedAt := res.CheckedAt
			if checkedAt.IsZero() {
				checkedAt = time.Now().UTC()
			}
			outcome.count = count
			outcome.checkedAt = checkedAt
			if !isQuiet {
				if op == "rescan" {
					outcome.statusText = m.SettingsUpdatesPushedOk(count)
				} else {
					outcome.statusText = m.SettingsUpdatesCheckedOk(count)
				}
			}
		}

		app.poolMu.Lock()
		app.pendingUpdatesOutcome = outcome
		app.poolMu.Unlock()
		app.poolDirty.Store(true)
		app.invalidateUI()
	}(seq, resolvedHost, action, quiet, msgs)
}

func (app *App) refreshPairedClientsAsync(hostID string) {
	hostID = app.resolvePoolHostID(hostID)
	if app.pool == nil || !app.hasLivePoolHost(hostID) {
		return
	}
	app.bgWG.Add(1)
	go func() {
		defer app.bgWG.Done()
		ctx, cancel := context.WithTimeout(app.bgCtx, 5*time.Second)
		defer cancel()
		clients, err := app.pool.ListPairedClients(ctx, hostID)
		app.poolMu.Lock()
		if err == nil {
			app.pendingPairedClients = clients
			app.hasPendingPairedClients = true
		}
		app.poolMu.Unlock()
		app.poolDirty.Store(true)
		app.invalidateUI()
	}()
}

func (app *App) syncPendingRemoteAsyncResults() {
	app.poolMu.Lock()
	changed := false
	if app.hasPendingPairedClients {
		app.pairedClients = app.pendingPairedClients
		app.hasPendingPairedClients = false
		changed = true
	}
	if app.hasPendingPairBundle {
		app.setActivePairingBundle(app.pendingPairBundle)
		app.pairBundleErr = app.pendingPairBundleErr
		app.hasPendingPairBundle = false
		changed = true
	}
	app.poolMu.Unlock()
	if changed {
		app.notifySettings()
		app.notifyOverlay()
	}
}

type mergeActionOutcome struct {
	Success  bool
	Strategy string
	Message  string
	Conflict *mergeConflictState
	ErrText  string
}

// LocalizeRPCError formats a structured protocol.RPCError using the active desktop locale.
func (app *App) LocalizeRPCError(err error) string {
	return app.localizeRPCError(err)
}

// PeerPolicyMode returns the active peer collaboration policy mode.
func (app *App) PeerPolicyMode() protocol.PeerPolicyMode {
	if !app.peerPolicyMode.Valid() {
		return protocol.PeerPolicyAutoCollaborate
	}
	return app.peerPolicyMode
}

// PeerAmbientMode returns the active ambient peer awareness injection mode.
func (app *App) PeerAmbientMode() protocol.PeerAmbientMode {
	if !app.peerAmbientMode.Valid() {
		return protocol.PeerAmbientDelta
	}
	return app.peerAmbientMode
}

// PeerSteerOnConflict reports whether mid-turn conflict auto-steer is enabled.
func (app *App) PeerSteerOnConflict() bool {
	return app.peerSteerOnConflict
}

type pendingPeerPolicyResult struct {
	gen                    uint64
	succeeded              bool
	appliedPolicy          protocol.PeerPolicyMode
	appliedAmbient         protocol.PeerAmbientMode
	appliedSteerOnConflict bool
	prevPolicy             protocol.PeerPolicyMode
	prevAmbient            protocol.PeerAmbientMode
	prevSteerOnConflict    bool
}

// SetPeerPolicy applies peer collaboration policy and ambient injection mode to the
// active live host via client.Pool.SetPeerPolicy and persists local config.toml defaults
// once the live host confirms (or immediately when offline), preserving the current
// conflict auto-steer setting.
func (app *App) SetPeerPolicy(policy protocol.PeerPolicyMode, ambient protocol.PeerAmbientMode) {
	app.SetPeerPolicyWithSteer(policy, ambient, app.PeerSteerOnConflict())
}

// SetPeerPolicyWithSteer applies peer collaboration policy, ambient injection mode, and
// conflict auto-steer preference to the active live host via client.Pool.SetPeerPolicy
// and persists local config.toml defaults once confirmed (or immediately when offline).
func (app *App) SetPeerPolicyWithSteer(
	policy protocol.PeerPolicyMode,
	ambient protocol.PeerAmbientMode,
	steerOnConflict bool,
) {
	prevPolicy := app.PeerPolicyMode()
	prevAmbient := app.PeerAmbientMode()
	prevSteer := app.PeerSteerOnConflict()

	nextPolicy := prevPolicy
	if policy.Valid() {
		nextPolicy = policy
	}
	nextAmbient := prevAmbient
	if ambient.Valid() {
		nextAmbient = ambient
	}
	app.peerPolicyMode = nextPolicy
	app.peerAmbientMode = nextAmbient
	app.peerSteerOnConflict = steerOnConflict
	app.notifySettings()

	hostID := ""
	if app.pool != nil {
		hostID = app.activeHostID()
		if !app.hasLivePoolHost(hostID) {
			hostID = ""
			for _, hs := range app.hosts {
				if hs.Phase == client.PhaseLive && hs.Host.ID != "" {
					hostID = hs.Host.ID
					break
				}
			}
		}
	}
	if hostID == "" {
		app.persistConfigUpdates([]configFieldUpdate{
			{Section: "peer", Key: "policy", Value: strconv.Quote(string(nextPolicy))},
			{Section: "peer", Key: "ambient", Value: strconv.Quote(string(nextAmbient))},
			{Section: "peer", Key: "steer_on_conflict", Value: strconv.FormatBool(steerOnConflict)},
		})
		return
	}

	app.peerPolicySeq++
	gen := app.peerPolicySeq
	pVal := nextPolicy
	aVal := nextAmbient
	sVal := steerOnConflict
	app.peerPolicyInFlight = true
	app.bgWG.Add(1)
	go func() {
		defer app.bgWG.Done()
		ctx, cancel := context.WithTimeout(app.bgCtx, 8*time.Second)
		defer cancel()
		res, err := app.pool.SetPeerPolicy(ctx, hostID, protocol.PeerPolicySetParams{
			Policy:          &pVal,
			Ambient:         &aVal,
			SteerOnConflict: &sVal,
		})
		outcome := pendingPeerPolicyResult{
			gen:                    gen,
			succeeded:              err == nil,
			appliedPolicy:          pVal,
			appliedAmbient:         aVal,
			appliedSteerOnConflict: sVal,
			prevPolicy:             prevPolicy,
			prevAmbient:            prevAmbient,
			prevSteerOnConflict:    prevSteer,
		}
		if err == nil {
			if res.Policy.Valid() {
				outcome.appliedPolicy = res.Policy
			}
			if res.Ambient.Valid() {
				outcome.appliedAmbient = res.Ambient
			}
			outcome.appliedSteerOnConflict = res.SteerOnConflict
		} else {
			app.enqueueActionError(err)
		}
		app.poolMu.Lock()
		app.pendingPeerPolicyResults = append(app.pendingPeerPolicyResults, outcome)
		app.poolMu.Unlock()
		app.poolDirty.Store(true)
		app.invalidateUI()
	}()
}

// findThread looks up a thread by sessionID across all project groups, preferring
// a match on hostID when non-empty.
func (app *App) findThread(hostID, sessionID string) *threadItem {
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		return nil
	}
	wantHost := strings.TrimSpace(hostID)
	if wantHost != "" {
		wantHost = app.resolvePoolHostID(wantHost)
	}
	var fallback *threadItem
	for _, pg := range app.projects {
		for _, th := range pg.Threads {
			if th.ID != sid {
				continue
			}
			if wantHost != "" && app.resolvePoolHostID(th.HostID) == wantHost {
				return th
			}
			if fallback == nil {
				fallback = th
			}
		}
	}
	return fallback
}

// resolveParentThread resolves the parent thread for th if th.ParentSessionID is set.
// When the parent thread is no longer present, label falls back cleanly to a short session ID
// and exists is false.
func (app *App) resolveParentThread(th *threadItem) (parent *threadItem, label string, exists bool) {
	if th == nil {
		return nil, "", false
	}
	parentID := strings.TrimSpace(th.ParentSessionID)
	if parentID == "" {
		return nil, "", false
	}
	if p := app.findThread(th.HostID, parentID); p != nil {
		title := strings.TrimSpace(p.Title)
		if title == "" {
			title = shortSessionMentionID(parentID)
		}
		return p, title, true
	}
	return nil, shortSessionMentionID(parentID), false
}

// hasThread reports whether a thread with the given sessionID currently exists in the sidebar model.
func (app *App) hasThread(hostID, sessionID string) bool {
	return app.findThread(hostID, sessionID) != nil
}

// JumpToThread selects and focuses the sibling session identified by (hostID, sessionID).
func (app *App) JumpToThread(hostID, sessionID string) bool {
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		return false
	}
	wantHost := strings.TrimSpace(hostID)
	if wantHost != "" {
		wantHost = app.resolvePoolHostID(wantHost)
	}

	var matchedProjIdx = -1
	var matchedProj *projectGroup
	var matchedThread *threadItem
	for pi, pg := range app.projects {
		for _, th := range pg.Threads {
			if th.ID != sid {
				continue
			}
			if wantHost != "" && app.resolvePoolHostID(th.HostID) == wantHost {
				matchedProjIdx = pi
				matchedProj = pg
				matchedThread = th
				break
			}
			if matchedThread == nil {
				matchedProjIdx = pi
				matchedProj = pg
				matchedThread = th
			}
		}
		if matchedThread != nil && (wantHost == "" || app.resolvePoolHostID(matchedThread.HostID) == wantHost) {
			break
		}
	}
	if matchedThread == nil {
		return false
	}

	if app.settingsOpen {
		app.settingsOpen = false
		ensureString(&app.settingsQuery).Set("")
		app.stopPairingTicker()
		app.stopUsageAutoRefreshTicker()
	}
	app.dismissAllTransientOverlays(true)
	if matchedProj != nil {
		if app.collapsedProjects == nil {
			app.collapsedProjects = make(map[string]bool)
		}
		app.collapsedProjects[matchedProj.ID] = false
		app.selectedProjIdx = matchedProjIdx
		app.selectedProjectID = matchedProj.ID
	}
	if strings.TrimSpace(ensureString(&app.sidebarQuery).Get()) != "" && app.indexOfThread(matchedThread.ID) < 0 {
		ensureString(&app.sidebarQuery).Set("")
	}
	app.rebuildFlatThreads()
	app.selectActiveThread(matchedThread)
	app.returnToNormalFocus(vim.CtxTimeline)
	return true
}

var _ = ([]pairmodel.PairedClient)(nil)
