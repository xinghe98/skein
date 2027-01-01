package gui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

var errNativeDialogUnavailable = errors.New("native directory chooser is unavailable in headless mode")

// DirectoryDialogOptions configures the native OS folder chooser.
type DirectoryDialogOptions struct {
	Title       string
	DefaultPath string
	ButtonLabel string
}

// DirectoryPickerFunc opens a directory chooser and returns ("", nil) when canceled.
type DirectoryPickerFunc func(ctx context.Context, opts DirectoryDialogOptions) (string, error)

// SetDirectoryPicker overrides the OS directory chooser (useful for headless testing).
func (app *App) SetDirectoryPicker(fn DirectoryPickerFunc) {
	app.directoryPicker = fn
}

func (app *App) defaultDirectoryPicker(ctx context.Context, opts DirectoryDialogOptions) (string, error) {
	win := app.window()
	if app.headless || win == nil {
		return "", errNativeDialogUnavailable
	}
	if ctx != nil && ctx.Err() != nil {
		return "", ctx.Err()
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:      win,
		Title:       opts.Title,
		DefaultPath: opts.DefaultPath,
		ButtonLabel: opts.ButtonLabel,
		Directory:   true,
		Multiple:    false,
	})
	if err != nil {
		return "", err
	}
	if len(paths) == 0 {
		return "", nil
	}
	return paths[0], nil
}

func (app *App) isStrictModalOpen() bool {
	return app.securityAlert != nil || ensureBool(&app.projectModalOpen).Peek() || ensureBool(&app.deleteConfirmOpen).Peek()
}

func (app *App) openProjectModal(auto bool) {
	if app.securityAlert != nil {
		return
	}
	if auto {
		if app.projectModalDismissedEmpty || app.settingsOpen || ensureBool(&app.projectModalOpen).Peek() {
			return
		}
	} else {
		app.projectModalDismissedEmpty = false
	}

	if !app.settingsOpen {
		app.capturePrevOverlayContext()
	}

	// Dismiss transient non-security overlays without breaking Settings if opened from Settings -> Projects.
	app.cancelComposerFocusPending()
	app.cancelWhichKeyTimer()
	app.forceWhichKey = false
	if app.vim != nil {
		app.vim.ClearPending()
	}
	if app.flashRuntime != nil && app.flashActive {
		_, _ = app.flashRuntime.HandleKey("<Esc>")
	}
	app.flashActive = false
	ensureBool(&app.pickerOpen).Set(false)
	ensureBool(&app.archivedModalOpen).Set(false)
	app.commandOpen = false
	app.commandWasFocused = false
	app.commandErr = ""
	app.closeComposerNonModalPopovers()
	ensureBool(&app.sidebarHostPanelOpen).Set(false)
	app.resetNewThreadProjectPickerForDismiss()
	app.resetRemoteDirectoryBrowser()
	ensureBool(&app.projectModalOpen).Set(true)
	app.openProjModalErr = ""
	app.openProjCloning = false
	app.openProjFocusPending = true
	app.openProjTargetHostID = app.defaultProjectTargetHostID()
	app.vim.SetMode(vim.ModeOverlay)
	app.vim.SetContext(vim.CtxOverlay)
	app.notifyOverlay()
	app.notifyShell()
	app.notifyVim()
}

func (app *App) openProjectModalForHost(hostID string) {
	app.openProjectModal(false)
	if !ensureBool(&app.projectModalOpen).Peek() {
		return
	}
	if trimmed := strings.TrimSpace(hostID); trimmed != "" {
		app.openProjTargetHostID = trimmed
		app.notifyOverlay()
	}
}

func (app *App) cancelOpenProjectInFlight() {
	app.poolMu.Lock()
	app.openProjReqSeq++
	if app.openProjCancel != nil {
		app.openProjCancel()
		app.openProjCancel = nil
	}
	app.openProjInFlight = false
	app.openProjCloning = false
	app.pendingOpenProjDone = false
	app.pendingOpenProjSucceeded = false
	app.pendingOpenProjClearDraft = false
	app.pendingOpenProjID = ""
	app.pendingOpenProjHostID = ""
	app.pendingOpenProjErr = ""
	app.poolMu.Unlock()
}

func (app *App) closeOpenProjectModal(userDismissed bool) {
	if !ensureBool(&app.projectModalOpen).Peek() {
		return
	}
	if app.openProjInFlight {
		app.cancelOpenProjectInFlight()
	}
	ensureBool(&app.projectModalOpen).Set(false)
	app.openProjModalErr = ""
	app.resetRemoteDirectoryBrowser()
	if userDismissed && len(app.projects) == 0 {
		app.projectModalDismissedEmpty = true
	}
	if app.settingsOpen {
		app.vim.SetMode(vim.ModeOverlay)
		app.vim.SetContext(vim.CtxOverlay)
		app.modalRootHandle.Focus()
		app.notifyOverlay()
		app.notifyShell()
		app.notifyVim()
		return
	}
	app.returnToNormalFocus(app.restoredOverlayContext())
	app.notifyOverlay()
	app.notifyShell()
}

func (app *App) availableProjectHosts() []client.HostState {
	hosts := app.effectiveHosts()
	if len(hosts) == 0 {
		phase := client.PhaseLive
		connected := true
		if app.pool != nil {
			phase = client.PhaseDisconnected
			connected = false
		}
		return []client.HostState{
			{
				Host: protocol.HostInfo{
					ID:        "host-local",
					Name:      "local",
					Mode:      protocol.TransportLocal,
					Address:   "127.0.0.1",
					Connected: connected,
				},
				ActiveMode: protocol.TransportLocal,
				Phase:      phase,
			},
		}
	}
	return hosts
}

func isLocalHostState(hs client.HostState) bool {
	if hs.ActiveMode == protocol.TransportLocal || hs.Host.Mode == protocol.TransportLocal {
		return true
	}
	if hs.ActiveMode == "" && hs.Host.Mode == "" && (hs.Host.ID == "host-local" || strings.EqualFold(hs.Host.Name, "local")) {
		return true
	}
	return false
}

func (app *App) defaultProjectTargetHostID() string {
	hosts := app.availableProjectHosts()
	if eff := app.effectiveSidebarHostFilter(); eff != "" {
		for _, hs := range hosts {
			if hs.Host.ID == eff && !app.isHostConnectingOrSyncing(hs.Host.ID) {
				return hs.Host.ID
			}
		}
	}
	for _, hs := range hosts {
		if isLocalHostState(hs) && !app.isHostConnectingOrSyncing(hs.Host.ID) {
			return hs.Host.ID
		}
	}
	for _, hs := range hosts {
		if !app.isHostConnectingOrSyncing(hs.Host.ID) {
			return hs.Host.ID
		}
	}
	for _, hs := range hosts {
		if isLocalHostState(hs) {
			return hs.Host.ID
		}
	}
	if len(hosts) > 0 {
		return hosts[0].Host.ID
	}
	return "host-local"
}

func (app *App) selectedProjectTargetHost() client.HostState {
	hosts := app.availableProjectHosts()
	if app.openProjTargetHostID != "" {
		for _, hs := range hosts {
			if hs.Host.ID == app.openProjTargetHostID && !app.isHostConnectingOrSyncing(hs.Host.ID) {
				return hs
			}
		}
	}
	for _, hs := range hosts {
		if isLocalHostState(hs) && !app.isHostConnectingOrSyncing(hs.Host.ID) {
			return hs
		}
	}
	for _, hs := range hosts {
		if !app.isHostConnectingOrSyncing(hs.Host.ID) {
			return hs
		}
	}
	for _, hs := range hosts {
		if isLocalHostState(hs) {
			return hs
		}
	}
	return hosts[0]
}

func (app *App) deriveBrowseStartDir() string {
	if draft := strings.TrimSpace(ensureString(&app.openProjDraft).Peek()); draft != "" {
		clean := filepath.Clean(draft)
		if info, err := os.Stat(clean); err == nil {
			if info.IsDir() {
				return clean
			}
			return filepath.Dir(clean)
		}
		parent := filepath.Dir(clean)
		if info, err := os.Stat(parent); err == nil && info.IsDir() {
			return parent
		}
	}
	for _, pg := range app.projects {
		if pg.RootPath != "" && (pg.HostCapsule == "local" || pg.HostID == "host-local") {
			parent := filepath.Dir(filepath.Clean(pg.RootPath))
			if info, err := os.Stat(parent); err == nil && info.IsDir() {
				return parent
			}
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return home
	}
	return ""
}

func (app *App) triggerBrowseLocalDirectory() {
	if app.browseDirInFlight || app.openProjInFlight {
		return
	}
	targetHost := app.selectedProjectTargetHost()
	if !isLocalHostState(targetHost) {
		app.openProjModalErr = app.msgs().ProjectRemoteHostBrowseHint()
		app.notifyOverlay()
		return
	}
	if app.pool != nil && !app.hasLivePoolHost(targetHost.Host.ID) {
		app.openProjModalErr = app.msgs().ProjectLocalHostDisconnectedHint()
		app.notifyOverlay()
		return
	}

	pickerFn := app.directoryPicker
	if pickerFn == nil {
		pickerFn = app.defaultDirectoryPicker
	}

	m := app.msgs()
	opts := DirectoryDialogOptions{
		Title:       m.ProjectModalTitle(),
		DefaultPath: app.deriveBrowseStartDir(),
		ButtonLabel: m.EmptyWorkspaceOpenProject(),
	}

	app.browseDirInFlight = true
	app.openProjModalErr = ""
	app.notifyOverlay()
	app.bgWG.Add(1)
	go func() {
		defer app.bgWG.Done()
		chosen, err := pickerFn(app.bgCtx, opts)
		if app.bgCtx.Err() != nil {
			return
		}
		app.poolMu.Lock()
		app.pendingBrowseDirDone = true
		app.pendingBrowseDirPath = chosen
		app.pendingBrowseDirErr = err
		app.poolMu.Unlock()
		app.invalidateUI()
	}()
}

func expandLocalHomePath(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || !strings.HasPrefix(trimmed, "~") {
		return trimmed
	}
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return trimmed
	}
	home = filepath.Clean(strings.TrimSpace(home))
	if trimmed == "~" {
		return home
	}
	if strings.HasPrefix(trimmed, "~/") || strings.HasPrefix(trimmed, `~\`) {
		return filepath.Join(home, trimmed[2:])
	}
	return trimmed
}

func (app *App) submitOpenProject(rawPath string) {
	m := app.msgs()
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" {
		app.openProjModalErr = m.ProjectErrEmptyPath()
		app.notifyOverlay()
		return
	}
	if app.openProjInFlight {
		return
	}

	targetHost := app.selectedProjectTargetHost()
	localTarget := isLocalHostState(targetHost)
	urlInfo, isGitURL := protocol.ParseGitCloneURL(trimmed)
	targetPath := trimmed
	if isGitURL {
		targetPath = urlInfo.CloneURL
	} else if localTarget {
		targetPath = filepath.Clean(expandLocalHomePath(trimmed))
		info, err := os.Stat(targetPath)
		if err != nil || !info.IsDir() {
			app.openProjModalErr = m.ProjectErrNotDir(targetPath)
			app.notifyOverlay()
			return
		}
	}

	app.openProjModalErr = ""

	if app.pool != nil {
		hid := app.resolvePoolHostID(targetHost.Host.ID)
		if hid == "" || !app.hasLivePoolHost(hid) {
			app.openProjModalErr = m.RemoteHostDisconnectedErr()
			app.notifyOverlay()
			return
		}
		name := ""
		if isGitURL {
			name = urlInfo.RepoName
		} else {
			name = filepath.Base(targetPath)
			if name == "" || name == "." || name == string(filepath.Separator) {
				name = targetPath
			}
		}
		openTimeout := 15 * time.Second
		if isGitURL {
			openTimeout = 180 * time.Second
		}
		ctx, cancel := context.WithTimeout(app.bgCtx, openTimeout)
		app.poolMu.Lock()
		app.openProjReqSeq++
		reqSeq := app.openProjReqSeq
		app.openProjCancel = cancel
		app.pendingOpenProjHostID = ""
		app.openProjInFlight = true
		app.openProjCloning = isGitURL
		app.poolMu.Unlock()
		app.notifyOverlay()
		app.bgWG.Add(1)
		go func() {
			defer app.bgWG.Done()
			defer cancel()
			opened, err := app.pool.OpenProject(ctx, hid, targetPath, name)
			app.poolMu.Lock()
			if reqSeq != app.openProjReqSeq {
				app.poolMu.Unlock()
				return
			}
			app.openProjCancel = nil
			app.pendingOpenProjDone = true
			if err != nil {
				app.pendingOpenProjErr = app.localizeOpenProjectError(err)
			} else {
				app.pendingOpenProjSucceeded = true
				app.pendingOpenProjClearDraft = true
				app.pendingOpenProjID = opened.ID
				pendingHostID := strings.TrimSpace(opened.HostID)
				if pendingHostID == "" {
					pendingHostID = hid
				}
				app.pendingOpenProjHostID = pendingHostID
				app.pendingOpenProjErr = ""
			}
			app.poolMu.Unlock()
			app.poolDirty.Store(true)
			app.invalidateUI()
			if err == nil && strings.TrimSpace(opened.ID) != "" && ctx.Err() == nil {
				app.refreshOpenedProjectAsync(hid, opened.ID)
			}
		}()
		return
	}

	// Headless / offline mode without a live daemon pool: accept Git URLs, Git repositories,
	// and plain folders (auto-detecting WorkspaceKind).
	wsKind := protocol.WorkspaceKindFolder
	defaultBranch := ""
	if isGitURL || !localTarget || hasGitDirectoryInAncestors(targetPath) {
		wsKind = protocol.WorkspaceKindGit
		defaultBranch = "main"
	}

	name := ""
	if isGitURL {
		name = urlInfo.RepoName
	} else {
		name = filepath.Base(targetPath)
		if name == "" || name == "." || name == string(filepath.Separator) {
			name = targetPath
		}
	}
	app.nextMsgID++
	capsule := formatHostCapsule(targetHost)
	if capsule == "" {
		capsule = "local"
	}
	pg := &projectGroup{
		ID:               fmt.Sprintf("proj-local-%d", app.nextMsgID),
		HostID:           targetHost.Host.ID,
		Name:             name,
		HostCapsule:      capsule,
		RootPath:         targetPath,
		DefaultBranch: defaultBranch,
		WorkspaceKind: wsKind,
	}
	targetNormHost := normalizeSidebarHostID(pg.HostID)
	var sameHost []*projectGroup
	for _, existing := range app.projects {
		if existing != nil && normalizeSidebarHostID(existing.HostID) == targetNormHost {
			sameHost = append(sameHost, existing)
		}
	}
	sortProjectGroupsForDisplay(sameHost)
	pg.SortOrder = 1
	for i, existing := range sameHost {
		existing.SortOrder = i + 2
	}
	app.projects = append([]*projectGroup{pg}, app.projects...)
	sortProjectGroupsForDisplay(app.projects)
	newIdx := 0
	for i, p := range app.projects {
		if p != nil && p.ID == pg.ID {
			newIdx = i
			break
		}
	}
	app.selectedProjIdx = newIdx
	app.selectedProjectID = pg.ID
	if !pg.IsGit() {
		app.diffFiles = nil
		app.parsedPatches = nil
		app.diffPatchParsed = true
		app.lastSyncedPatch = ""
	}
	app.applyDefaultRightTabForProject(pg)
	ensureString(&app.openProjDraft).Set("")
	app.openProjModalErr = ""
	app.resetRemoteDirectoryBrowser()
	ensureBool(&app.projectModalOpen).Set(false)
	app.projectModalDismissedEmpty = false
	app.settingsOpen = false
	if app.effectiveSidebarHostFilter() != "" && !app.matchesSidebarHostFilter(pg.HostID) {
		app.SetSidebarHostFilter(normalizeSidebarHostID(pg.HostID))
	}
	app.createNewThread(newIdx)
	app.returnToNormalFocus(vim.CtxTimeline)
	app.notifyWorkspace()
	app.notifyOverlay()
	app.notifyShell()
}

func (app *App) localizeOpenProjectError(err error) string {
	if err == nil {
		return ""
	}
	var rpcErr *protocol.RPCError
	if errors.As(err, &rpcErr) && rpcErr != nil {
		if rpcErr.ErrorCode == protocol.ErrGitCloneFailed {
			return app.localizeRPCError(err)
		}
		if rpcErr.ErrorCode == protocol.ErrProjectNotFound {
			if p := extractRPCStringArg(rpcErr.Args, "path"); p != "" &&
				!strings.Contains(strings.ToLower(rpcErr.Message), "not inside a git repository") {
				return app.msgs().ProjectErrNotDir(p)
			}
			return app.msgs().ProjectErrNotGitRepo()
		}
		if strings.Contains(strings.ToLower(rpcErr.Message), "not inside a git repository") {
			return app.msgs().ProjectErrNotGitRepo()
		}
	}
	if strings.Contains(strings.ToLower(err.Error()), "not inside a git repository") {
		return app.msgs().ProjectErrNotGitRepo()
	}
	return app.localizeRPCError(err)
}

func hasGitDirectoryInAncestors(dir string) bool {
	cur := filepath.Clean(dir)
	for {
		if _, err := os.Stat(filepath.Join(cur, ".git")); err == nil {
			return true
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return false
		}
		cur = parent
	}
}

func platformPathExample() string {
	if runtime.GOOS == "windows" {
		return `C:\Users\name\repo`
	}
	return "~/projects/repo"
}

func (app *App) focusProject(pg *projectGroup) {
	if pg == nil {
		return
	}
	ensureBool(&app.projectModalOpen).Set(false)
	app.openProjModalErr = ""
	app.resetRemoteDirectoryBrowser()
	app.settingsOpen = false
	for i, item := range app.projects {
		if item.ID == pg.ID {
			app.selectProject(i)
			break
		}
	}
	app.returnToNormalFocus(vim.CtxTimeline)
	app.notifyOverlay()
	app.notifyShell()
	app.notifyWorkspace()
}

func isRemoteBrowseUnsupportedErr(err error) bool {
	if err == nil {
		return false
	}
	var rpcErr *protocol.RPCError
	if errors.As(err, &rpcErr) && rpcErr != nil {
		return rpcErr.Code == protocol.CodeMethodNotFound ||
			rpcErr.ErrorCode == protocol.ErrMethodNotFound ||
			rpcErr.Code == protocol.CodeCapabilityUnsupported ||
			rpcErr.ErrorCode == protocol.ErrCapabilityUnsupported
	}
	return false
}

func isRemoteBrowseNotFoundErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, os.ErrNotExist) {
		return true
	}
	var rpcErr *protocol.RPCError
	if errors.As(err, &rpcErr) && rpcErr != nil {
		if rpcErr.Code == protocol.CodeNotFound || rpcErr.ErrorCode == protocol.ErrProjectNotFound {
			return true
		}
		if rpcErr.Code == protocol.CodeInvalidParams &&
			strings.Contains(strings.ToLower(rpcErr.Message), "not a directory") {
			return true
		}
	}
	return false
}

func (app *App) localizeRemoteBrowseError(err error) string {
	if err == nil {
		return ""
	}
	m := app.msgs()
	if isRemoteBrowseUnsupportedErr(err) {
		return m.ProjectBrowseRemoteUnsupported()
	}
	var rpcErr *protocol.RPCError
	if errors.As(err, &rpcErr) && rpcErr != nil {
		if rpcErr.ErrorCode == protocol.ErrProjectNotFound {
			if p := extractRPCStringArg(rpcErr.Args, "path"); p != "" {
				return m.ProjectErrNotDir(p)
			}
			return m.ProjectBrowseRemoteLoadFailed()
		}
		if rpcErr.Code == protocol.CodePolicyViolation ||
			(rpcErr.Code == protocol.CodeInvalidParams &&
				(strings.Contains(strings.ToLower(rpcErr.Message), "not readable") ||
					strings.Contains(strings.ToLower(rpcErr.Message), "not a directory"))) {
			return m.ProjectBrowseRemoteLoadFailed()
		}
	}
	if localized := strings.TrimSpace(app.localizeRPCError(err)); localized != "" {
		return localized
	}
	return m.ProjectBrowseRemoteLoadFailed()
}

func (app *App) resetRemoteDirectoryBrowser() {
	if app == nil {
		return
	}
	app.remoteBrowseOpen = false
	app.remoteBrowseHostID = ""
	app.remoteBrowsePath = ""
	app.remoteBrowseParentPath = ""
	app.remoteBrowseRoots = nil
	app.remoteBrowseEntries = nil
	app.remoteBrowseTruncated = false
	app.remoteBrowseIncludeHidden = false
	app.remoteBrowseInFlight = false
	app.remoteBrowseErr = ""
	app.remoteBrowseUnsupported = false
	app.remoteBrowseLastPath = ""
	app.remoteBrowseLastFallbackHome = false
	app.remoteBrowseServerQuery = ""
	app.remoteBrowseReqID++
	ensureString(&app.remoteBrowseFilter).Set("")
	app.poolMu.Lock()
	app.pendingRemoteBrowseDone = false
	app.pendingRemoteBrowseReqID = 0
	app.pendingRemoteBrowseHostID = ""
	app.pendingRemoteBrowseRes = protocol.BrowseProjectDirsResult{}
	app.pendingRemoteBrowseErr = nil
	app.pendingRemoteBrowseFallbackHome = false
	app.pendingRemoteBrowseQuery = ""
	app.poolMu.Unlock()
}

func (app *App) exitRemoteDirectoryBrowser() {
	if !app.remoteBrowseOpen {
		return
	}
	app.resetRemoteDirectoryBrowser()
	app.openProjFocusPending = true
	app.notifyOverlay()
}

func (app *App) openRemoteDirectoryBrowser(hostID string) {
	if app.pool == nil || app.openProjInFlight || app.browseDirInFlight {
		return
	}
	hid := app.resolvePoolHostID(strings.TrimSpace(hostID))
	if hid == "" || !app.hasLivePoolHost(hid) {
		app.openProjModalErr = app.msgs().ProjectBrowseRemoteDisconnectedHint()
		app.notifyOverlay()
		return
	}
	app.resetRemoteDirectoryBrowser()
	app.remoteBrowseOpen = true
	app.remoteBrowseHostID = hid
	app.openProjModalErr = ""
	initialPath := strings.TrimSpace(ensureString(&app.openProjDraft).Peek())
	fallbackHome := initialPath != ""
	app.fetchRemoteDirectory(hid, initialPath, fallbackHome)
	app.notifyOverlay()
}

func (app *App) fetchRemoteDirectory(hostID, targetPath string, fallbackHome bool) {
	if app.pool == nil {
		return
	}
	hid := app.resolvePoolHostID(strings.TrimSpace(hostID))
	if hid == "" || !app.hasLivePoolHost(hid) {
		app.remoteBrowseInFlight = false
		app.remoteBrowseUnsupported = false
		app.remoteBrowseErr = app.msgs().ProjectBrowseRemoteDisconnectedHint()
		app.notifyOverlay()
		return
	}
	app.remoteBrowseReqID++
	reqID := app.remoteBrowseReqID
	cleanTarget := strings.TrimSpace(targetPath)
	includeHidden := app.remoteBrowseIncludeHidden
	query := strings.TrimSpace(ensureString(&app.remoteBrowseFilter).Peek())
	app.remoteBrowseInFlight = true
	app.remoteBrowseErr = ""
	app.remoteBrowseUnsupported = false
	app.remoteBrowseLastPath = cleanTarget
	app.remoteBrowseLastFallbackHome = fallbackHome
	app.notifyOverlay()

	app.bgWG.Add(1)
	go func() {
		defer app.bgWG.Done()
		ctx, cancel := context.WithTimeout(app.bgCtx, 12*time.Second)
		defer cancel()
		res, err := app.pool.BrowseProjectDirs(ctx, hid, protocol.BrowseProjectDirsParams{
			Path:          cleanTarget,
			IncludeHidden: includeHidden,
			Query:         query,
			Limit:         300,
		})
		if app.bgCtx.Err() != nil {
			return
		}
		app.poolMu.Lock()
		if !app.pendingRemoteBrowseDone || reqID >= app.pendingRemoteBrowseReqID {
			app.pendingRemoteBrowseDone = true
			app.pendingRemoteBrowseReqID = reqID
			app.pendingRemoteBrowseHostID = hid
			app.pendingRemoteBrowseRes = res
			app.pendingRemoteBrowseErr = err
			app.pendingRemoteBrowseFallbackHome = fallbackHome
			app.pendingRemoteBrowseQuery = query
		}
		app.poolMu.Unlock()
		app.invalidateUI()
	}()
}

func (app *App) remoteBrowseHostCapsule() string {
	for _, hs := range app.availableProjectHosts() {
		if hs.Host.ID == app.remoteBrowseHostID {
			if capsule := formatHostCapsule(hs); capsule != "" {
				return capsule
			}
			if hs.Host.Name != "" {
				return hs.Host.Name
			}
		}
	}
	return app.remoteBrowseHostID
}

func (app *App) renderRemoteDirectoryBrowserPanel(
	filterSig *ui.Signal[string],
	isBusy func() bool,
	busyFn func() bool,
) {
	ui.Column().Key("remote-browse-panel").
		Style(s.Width(s.Fill), s.Gap(SpaceSnug)).
		Children(func() {
			// Header row: Back button, Title, Host capsule, Close (✕)
			ui.Row().Key("remote-browse-header").
				Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(Space2)).
				Children(func() {
					ui.Button(func() string {
						app.shellRev.Get()
						return "← " + app.msgs().ProjectBrowseRemoteBack()
					}).Key("btn-remote-browse-back").
						Style(
							s.Padding(Space1, SpaceSnug),
							s.FontSize(12),
							s.NoShrink(true),
							transitionInteractiveColors().attr(),
							s.Hover(s.Background(s.Palette.SurfaceHover)),
						).
						OnClick(func() {
							app.exitRemoteDirectoryBrowser()
						})

					ui.Text(func() string {
						app.shellRev.Get()
						return app.msgs().ProjectBrowseRemoteTitle()
					}).Style(
						s.FontSize(15),
						s.FontWeight(s.Bold),
						s.TextColor(s.Palette.Text),
						s.SingleLine(true),
						s.Grow(1),
						s.MinWidth(0),
					)

					ui.Dynamic(func() {
						app.overlayRev.Get()
						app.settingsRev.Get()
						app.themeRev.Get()
						capsule := app.remoteBrowseHostCapsule()
						if capsule == "" {
							return
						}
						spec := app.currentTheme()
						ui.Text("["+capsule+"]").Key("remote-browse-host-capsule").
							Style(
								s.FontSize(11),
								s.SingleLine(true),
								s.NoShrink(true),
								s.TextColor(s.Palette.TextMuted),
								s.Background(spec.SidebarBg),
								s.Padding(SpaceHair, SpaceTight),
								s.Radius(RadiusSM),
							)
					})

					closeBtn := ui.Button("✕").Key("btn-project-modal-close").
						Role(ui.RoleButton).
						Label(func() string {
							app.shellRev.Get()
							return app.msgs().CommonClose()
						}).
						Disabled(func() bool {
							app.overlayRev.Get()
							return app.browseDirInFlight
						}).
						Style(
							s.MinWidth(32),
							s.MinHeight(32),
							s.NoShrink(true),
							s.TextColor(s.Palette.TextMuted),
							s.Padding(4, 8),
							transitionInteractiveColors().attr(),
							s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)),
							s.Pressed(s.Background(s.Palette.SurfaceHover)),
						)
					closeBtn.OnClick(func() {
						if !app.browseDirInFlight {
							app.closeOpenProjectModal(true)
						}
					})
				})

			// Quick roots row (wrapping chips)
			ui.Dynamic(func() {
				app.overlayRev.Get()
				app.shellRev.Get()
				app.themeRev.Get()
				if len(app.remoteBrowseRoots) == 0 {
					return
				}
				m := app.msgs()
				ui.Row().Key("remote-browse-roots").
					Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(SpaceTight), s.Wrap(true)).
					Children(func() {
						for idx, root := range app.remoteBrowseRoots {
							root := root
							label := root.Label
							if root.Kind == protocol.ProjectBrowseRootHome || label == "Home" {
								label = m.ProjectBrowseRemoteRootHome()
							}
							if strings.TrimSpace(label) == "" {
								label = root.Path
							}
							active := app.remoteBrowsePath != "" && app.remoteBrowsePath == root.Path
							chipStyle := s.Of(
								s.Background(s.Palette.Surface),
								s.BorderColor(s.Palette.Border),
								s.TextColor(s.Palette.TextMuted),
								s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)),
							)
							if active {
								chipStyle = s.Of(
									s.Background(s.Palette.SurfaceHover),
									s.BorderColor(s.Palette.Accent),
									s.TextColor(s.Palette.Text),
								)
							}
							ui.Button(label).Key(fmt.Sprintf("remote-browse-root-%d", idx)).
								Disabled(app.remoteBrowseInFlight).
								Tooltip(root.Path).
								Style(
									s.FontSize(11),
									s.Padding(SpaceHair, Space2),
									s.BorderWidth(1),
									s.Radius(RadiusSM),
									transitionInteractiveColors().attr(),
									chipStyle,
								).
								OnClick(func() {
									if !app.remoteBrowseInFlight {
										filterSig.Set("")
										app.fetchRemoteDirectory(app.remoteBrowseHostID, root.Path, false)
									}
								})
						}
					})
			})

			// Current path bar (monospace, TruncateMiddle, Tooltip) + Up button
			ui.Row().Key("remote-browse-path-bar").
				Style(
					s.Width(s.Fill),
					s.Align(s.Center),
					s.Gap(Space2),
					s.Padding(SpaceTight, SpaceSnug),
					s.Background(s.Palette.Surface),
					s.BorderWidth(1),
					s.BorderColor(s.Palette.Border),
					s.Radius(RadiusLG),
				).
				Children(func() {
					ui.Dynamic(func() {
						app.overlayRev.Get()
						app.shellRev.Get()
						curPath := app.remoteBrowsePath
						display := curPath
						textCol := s.Palette.Text
						if display == "" {
							if app.remoteBrowseInFlight {
								display = app.msgs().ProjectBrowseRemoteLoading()
							} else {
								display = "—"
							}
							textCol = s.Palette.TextMuted
						}
						txt := ui.Text(display).Key("remote-browse-current-path").
							Style(
								s.Font("monospace"),
								s.FontSize(12),
								s.SingleLine(true),
								s.Grow(1),
								s.MinWidth(0),
								s.TextColor(textCol),
							).
							TruncateMiddle()
						if curPath != "" {
							txt.Tooltip(curPath)
						}
					})

					ui.Button(func() string {
						app.shellRev.Get()
						return "↑ " + app.msgs().ProjectBrowseRemoteUp()
					}).Key("btn-remote-browse-up").
						Role(ui.RoleButton).
						Label(func() string {
							app.shellRev.Get()
							return app.msgs().ProjectBrowseRemoteUp()
						}).
						Disabled(func() bool {
							app.overlayRev.Get()
							return app.remoteBrowseParentPath == "" || app.remoteBrowseInFlight
						}).
						Style(
							s.Padding(Space1, SpaceSnug),
							s.FontSize(12),
							s.NoShrink(true),
							transitionInteractiveColors().attr(),
							s.Hover(s.Background(s.Palette.SurfaceHover)),
						).
						OnClick(func() {
							if app.remoteBrowseParentPath != "" && !app.remoteBrowseInFlight {
								filterSig.Set("")
								app.fetchRemoteDirectory(app.remoteBrowseHostID, app.remoteBrowseParentPath, false)
							}
						})
				})

			// Filter input + Show Hidden toggle
			ui.Row().Key("remote-browse-filter-row").
				Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(Space2)).
				Children(func() {
					filterInp := ui.TextInput(filterSig).
						Placeholder(func() string {
							app.shellRev.Get()
							return app.msgs().ProjectBrowseRemoteFilterPlaceholder()
						}).
						OnTextKey(func(k ui.TextKey) bool {
							if k.Key == ui.KeyEscape && k.Mods == 0 {
								app.exitRemoteDirectoryBrowser()
								return true
							}
							if k.Key == ui.KeyEnter && k.Mods == 0 {
								filterSig.Set(k.Text())
								if !app.remoteBrowseInFlight && app.remoteBrowseOpen && !app.remoteBrowseUnsupported {
									target := app.remoteBrowsePath
									if target == "" {
										target = app.remoteBrowseLastPath
									}
									app.fetchRemoteDirectory(app.remoteBrowseHostID, target, false)
								}
								return true
							}
							return false
						}).
						Key("remote-browse-filter-input").
						Label(func() string {
							app.shellRev.Get()
							return app.msgs().ProjectBrowseRemoteFilterPlaceholder()
						}).
						Style(s.Grow(1), s.MinWidth(0))

					filterInp.OnChange(func() {
						if !app.remoteBrowseOpen || app.remoteBrowseUnsupported || app.remoteBrowseHostID == "" {
							return
						}
						needRPC := app.remoteBrowseTruncated
						if !needRPC && app.remoteBrowseServerQuery != "" {
							curQ := strings.ToLower(strings.TrimSpace(filterSig.Peek()))
							prevQ := strings.ToLower(strings.TrimSpace(app.remoteBrowseServerQuery))
							if !strings.Contains(curQ, prevQ) {
								needRPC = true
							}
						}
						if needRPC {
							target := app.remoteBrowsePath
							if target == "" {
								target = app.remoteBrowseLastPath
							}
							app.fetchRemoteDirectory(app.remoteBrowseHostID, target, false)
						}
					})

					ui.Button(func() string {
						app.shellRev.Get()
						return app.msgs().ProjectBrowseRemoteShowHidden()
					}).Key("btn-remote-browse-hidden").
						Role(ui.RoleButton).
						Label(func() string {
							app.shellRev.Get()
							return app.msgs().ProjectBrowseRemoteShowHidden()
						}).
						Checked(func() bool {
							app.overlayRev.Get()
							return app.remoteBrowseIncludeHidden
						}).
						Disabled(func() bool {
							app.overlayRev.Get()
							return app.remoteBrowseInFlight
						}).
						Style(
							s.Padding(Space1, SpaceSnug),
							s.FontSize(12),
							s.NoShrink(true),
							s.BorderWidth(1),
							s.BorderColor(s.Palette.Border),
							s.Background(s.Palette.Surface),
							s.TextColor(s.Palette.TextMuted),
							transitionInteractiveColors().attr(),
							s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)),
							s.Checked(
								s.Background(s.Palette.SurfaceHover),
								s.BorderColor(s.Palette.Accent),
								s.TextColor(s.Palette.Text),
							),
						).
						OnClick(func() {
							if !app.remoteBrowseInFlight && app.remoteBrowseOpen {
								app.remoteBrowseIncludeHidden = !app.remoteBrowseIncludeHidden
								target := app.remoteBrowsePath
								if target == "" {
									target = app.remoteBrowseLastPath
								}
								app.fetchRemoteDirectory(app.remoteBrowseHostID, target, false)
							}
						})
				})

			// Scrollable directory list
			ui.ScrollView().Key("remote-browse-list-scroll").
				Style(
					s.Width(s.Fill),
					s.MinHeight(140),
					s.MaxHeight(260),
					s.Background(s.Palette.Surface),
					s.BorderWidth(1),
					s.BorderColor(s.Palette.Border),
					s.Radius(RadiusLG),
					s.Padding(Space1),
				).
				Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(SpaceHair)).Children(func() {
						ui.Dynamic(func() {
							app.overlayRev.Get()
							app.shellRev.Get()
							app.themeRev.Get()
							filterRaw := filterSig.Get()
							m := app.msgs()
							spec := app.currentTheme()

							if app.remoteBrowseErr != "" {
								ui.Row().Key("remote-browse-error").
									Role(ui.RoleAlert).
									Style(
										s.Width(s.Fill),
										s.Padding(Space2, SpaceSnug),
										s.Gap(Space2),
										s.Align(s.Center),
										s.BorderWidth(1),
										s.Radius(RadiusLG),
										s.Background(spec.BadgeDeletion.Alpha(0.10)),
										s.BorderColor(spec.BadgeDeletion.Alpha(0.60)),
									).
									Children(func() {
										ui.Text("⚠ "+app.remoteBrowseErr).
											Style(
												s.FontSize(12),
												s.Grow(1),
												s.MinWidth(0),
												s.TextColor(spec.BadgeDeletion),
											)
										if !app.remoteBrowseUnsupported {
											ui.Button(m.ProjectBrowseRemoteRetry()).
												Key("btn-remote-browse-retry").
												Disabled(app.remoteBrowseInFlight).
												Style(
													s.FontSize(11),
													s.Padding(Space1, SpaceSnug),
													s.NoShrink(true),
													transitionInteractiveColors().attr(),
													s.Hover(s.Background(s.Palette.SurfaceHover)),
												).
												OnClick(func() {
													if !app.remoteBrowseInFlight {
														app.fetchRemoteDirectory(app.remoteBrowseHostID, app.remoteBrowseLastPath, app.remoteBrowseLastFallbackHome)
													}
												})
										}
									})
								if app.remoteBrowseUnsupported {
									return
								}
							}

							if app.remoteBrowseInFlight {
								ui.Row().Key("remote-browse-loading").
									Style(s.Width(s.Fill), s.Padding(Space4, Space3), s.Align(s.Center), s.Justify(s.Center), s.Gap(Space2)).
									Children(func() {
										ui.Text(m.ProjectBrowseRemoteLoading()).
											Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
									})
								return
							}

							if app.remoteBrowseErr != "" && len(app.remoteBrowseEntries) == 0 {
								return
							}

							q := strings.ToLower(strings.TrimSpace(filterRaw))
							filtered := app.remoteBrowseEntries
							if q != "" {
								filtered = make([]protocol.ProjectDirEntry, 0, len(app.remoteBrowseEntries))
								for _, ent := range app.remoteBrowseEntries {
									if strings.Contains(strings.ToLower(ent.Name), q) {
										filtered = append(filtered, ent)
									}
								}
							}

							if len(filtered) == 0 {
								emptyText := m.ProjectBrowseRemoteEmpty()
								if q != "" || strings.TrimSpace(app.remoteBrowseServerQuery) != "" {
									emptyText = m.ProjectBrowseRemoteEmptyFiltered()
								}
								ui.Row().Key("remote-browse-empty").
									Style(s.Width(s.Fill), s.Padding(Space4, Space3), s.Align(s.Center), s.Justify(s.Center)).
									Children(func() {
										ui.Text(emptyText).
											Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
									})
								return
							}

							for idx, ent := range filtered {
								ent := ent
								row := ui.Row().Key(fmt.Sprintf("remote-browse-entry-%d-%s", idx, ent.Name)).
									Role(ui.RoleButton).
									Label(ent.Name).
									Focusable().
									Style(
										s.Width(s.Fill),
										s.Align(s.Center),
										s.Gap(Space2),
										s.Padding(SpaceTight, SpaceSnug),
										s.Radius(RadiusMD),
										s.Cursor(s.CursorPointer),
										transitionInteractiveColors().attr(),
										s.Hover(s.Background(s.Palette.SurfaceHover)),
										s.Pressed(s.Background(s.Palette.SurfaceHover)),
									)
								row.OnClick(func() {
									if !app.remoteBrowseInFlight {
										filterSig.Set("")
										app.fetchRemoteDirectory(app.remoteBrowseHostID, ent.Path, false)
									}
								})
								row.Children(func() {
									ui.Box().Style(s.Width(16), s.Height(16), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
										if ent.IsGit {
											ui.Icon(iconFolderGit2).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.Accent))
										} else {
											ui.Text("▸").Style(s.FontSize(12), s.SingleLine(true), s.TextColor(s.Palette.TextMuted))
										}
									})
									nameCol := s.Palette.Text
									if ent.IsHidden {
										nameCol = s.Palette.TextMuted
									}
									ui.Text(ent.Name).
										Style(
											s.FontSize(13),
											s.SingleLine(true),
											s.Grow(1),
											s.MinWidth(0),
											s.TextColor(nameCol),
										).
										TruncateMiddle().
										Tooltip(ent.Path)
									if ent.IsGit {
										ui.Text(m.ProjectBrowseRemoteGitBadge()).
											Style(
												s.FontSize(10),
												s.FontWeight(s.Bold),
												s.SingleLine(true),
												s.NoShrink(true),
												s.TextColor(spec.BadgeSuccess),
												s.Background(spec.BadgeSuccess.Alpha(0.14)),
												s.Padding(SpaceHair, SpaceTight),
												s.Radius(RadiusSM),
											)
									}
									ui.Text("→").Style(s.FontSize(12), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
								})
							}

							if app.remoteBrowseTruncated {
								ui.Row().Key("remote-browse-truncated").
									Style(s.Width(s.Fill), s.Padding(SpaceTight, SpaceSnug), s.Align(s.Center)).
									Children(func() {
										ui.Text(m.ProjectBrowseRemoteTruncated(len(app.remoteBrowseEntries))).
											Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
									})
							}
						})
					})
				})

			// Footer row: Back + Select This Folder
			ui.Row().Key("remote-browse-footer").
				Style(s.Width(s.Fill), s.Gap(Space2), s.Justify(s.End), s.Align(s.Center)).
				Children(func() {
					ui.Button(func() string {
						app.shellRev.Get()
						return app.msgs().ProjectBrowseRemoteBack()
					}).Key("btn-remote-browse-footer-back").
						Style(s.Padding(6, 14)).
						OnClick(func() {
							app.exitRemoteDirectoryBrowser()
						})

					ui.PrimaryButton(func() string {
						app.shellRev.Get()
						return app.msgs().ProjectBrowseRemoteSelectCurrent()
					}).Key("btn-remote-browse-select").
						Disabled(func() bool {
							app.overlayRev.Get()
							return app.remoteBrowsePath == "" || app.remoteBrowseInFlight
						}).
						Style(s.Padding(6, 16)).
						OnClick(func() {
							if app.remoteBrowsePath != "" && !app.remoteBrowseInFlight {
								chosen := app.remoteBrowsePath
								ensureString(&app.openProjDraft).Set(chosen)
								app.openProjModalErr = ""
								app.resetRemoteDirectoryBrowser()
								app.openProjFocusPending = true
								app.notifyOverlay()
							}
						})
				})
		})
}

func (app *App) renderOpenProjectModal(_ ThemeSpec) {
	open := ensureBool(&app.projectModalOpen)
	onSignalFall(open, func() {
		app.openProjModalErr = ""
		app.resetRemoteDirectoryBrowser()
		if app.settingsOpen {
			app.vim.SetMode(vim.ModeOverlay)
			app.vim.SetContext(vim.CtxOverlay)
			app.modalRootHandle.Focus()
		} else if app.vim.Mode() == vim.ModeOverlay && !app.flashActive && app.securityAlert == nil {
			app.returnToNormalFocus(app.restoredOverlayContext())
		}
		app.notifyOverlay()
		app.notifyShell()
	})

	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		draftSig := ensureString(&app.openProjDraft)
		filterSig := ensureString(&app.remoteBrowseFilter)
		isBusy := func() bool {
			return app.openProjInFlight || app.browseDirInFlight
		}
		busyFn := func() bool {
			app.overlayRev.Get()
			return isBusy()
		}

		// Strict modal scrim: backdrop click swallows pointer events and NEVER auto-dismisses;
		// Escape closes the inline remote browser first; while openProjInFlight it cancels the request.
		backdrop.Key("open-project-modal-scrim").
			Style(
				s.Padding(Space5),
				transitionModalBackdrop().attr(),
				s.Background(func() s.Color {
					app.themeRev.Get()
					return app.currentTheme().Tokens.BackdropScrim
				}),
			).
			OnClick(func() {})
		backdrop.OverlayShortcut(0, ui.KeyEscape, func() {
			if app.remoteBrowseOpen {
				app.exitRemoteDirectoryBrowser()
				return
			}
			if !app.browseDirInFlight {
				app.closeOpenProjectModal(true)
			}
		})

		panel.Key("open-project-modal-panel").
			Role(ui.RoleDialog).
			Label(func() string {
				app.shellRev.Get()
				return app.msgs().ProjectModalTitle()
			}).
			Style(
				s.Width(560),
				s.MaxWidth(s.Percent(92)),
				s.MaxHeight(s.Percent(88)),
				s.Overflow(s.Scroll),
				s.Padding(16),
				s.Gap(SpaceSnug),
				s.BorderWidth(1),
				s.Radius(RadiusCard),
				s.Dynamic(func() s.Attr {
					app.themeRev.Get()
					spec := app.currentTheme()
					return s.Of(
						s.Background(spec.ComposerBg),
						s.BorderColor(spec.Tokens.HairlineBorder),
						s.Shadow(s.BoxShadow{X: 0, Y: 14, Blur: 36, Spread: 0, Color: spec.Tokens.ModalShadow}),
					)
				}),
			).
			OnClick(func() {})
		animateModalPanelEnter(panel)

		ui.Show(func() bool {
			app.overlayRev.Get()
			return app.remoteBrowseOpen
		}, func() {
			app.renderRemoteDirectoryBrowserPanel(filterSig, isBusy, busyFn)
		}, func() {
			ui.Column().Key("open-project-form-panel").
				Style(s.Width(s.Fill), s.Gap(SpaceSnug)).
				Children(func() {
					// Tier 1: Modal Header with explicit close button (×)
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(12)).Children(func() {
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
							ui.Text(func() string {
								app.shellRev.Get()
								return app.msgs().ProjectModalTitle()
							}).Style(s.FontSize(16), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
							ui.Text(func() string {
								app.shellRev.Get()
								return app.msgs().ProjectModalSubtitle()
							}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
						})
						closeBtn := ui.Button("✕").Key("btn-project-modal-close").
							Role(ui.RoleButton).
							Label(func() string {
								app.shellRev.Get()
								return app.msgs().CommonClose()
							}).
							Disabled(func() bool {
								app.overlayRev.Get()
								return app.browseDirInFlight
							}).
							Style(
								s.MinWidth(32),
								s.MinHeight(32),
								s.TextColor(s.Palette.TextMuted),
								s.Padding(4, 8),
								transitionInteractiveColors().attr(),
								s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)),
								s.Pressed(s.Background(s.Palette.SurfaceHover)),
							)
						closeBtn.OnClick(func() {
							if !app.browseDirInFlight {
								app.closeOpenProjectModal(true)
							}
						})
					})

					// Target Host Selector (when multiple hosts exist)
					ui.Dynamic(func() {
						app.overlayRev.Get()
						app.settingsRev.Get()
						app.shellRev.Get()
						hosts := app.availableProjectHosts()
						if len(hosts) <= 1 {
							return
						}
						m := app.msgs()
						targetHost := app.selectedProjectTargetHost()
						busy := isBusy()
						ui.Row().Key("project-target-host-row").
							Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Wrap(true)).
							Children(func() {
								ui.Text(m.ProjectTargetHostLabel()).
									Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
								ui.Row().Key("project-host-group").
									Role(ui.RoleRadioGroup).
									Style(s.Gap(6), s.Wrap(true)).
									Children(func() {
										for _, hs := range hosts {
											hs := hs
											hostConnecting := app.isHostConnectingOrSyncing(hs.Host.ID)
											selected := !hostConnecting && hs.Host.ID == targetHost.Host.ID
											lbl := formatHostCapsule(hs)
											if lbl == "" {
												lbl = hs.Host.Name
											}
											stateStyle := s.Hover(s.Background(s.Palette.SurfaceHover))
											if selected {
												stateStyle = s.Of(
													s.Background(s.Palette.SurfaceHover),
													s.BorderWidth(1),
													s.BorderColor(s.Palette.Accent),
													s.TextColor(s.Palette.Text),
												)
											}
											btn := ui.Button(lbl).Key("project-host-" + hs.Host.ID).
												Role(ui.RoleRadio).
												Checked(selected).
												Disabled(busy || hostConnecting).
												Style(
													s.Padding(3, 10),
													transitionInteractiveColors().attr(),
													stateStyle,
												)
											btn.OnClick(func() {
												if !isBusy() && !hostConnecting {
													app.openProjTargetHostID = hs.Host.ID
													app.openProjModalErr = ""
													app.resetRemoteDirectoryBrowser()
													app.notifyOverlay()
												}
											})
										}
									})
							})
					})

					// Tier 2: Primary Entry Card — Local Computer folder chooser or Remote Host directory browser
					ui.Column().Key("project-local-card").
						Style(
							s.Width(s.Fill),
							s.Padding(10, 14),
							s.Gap(6),
							s.Background(s.Palette.Surface),
							s.BorderWidth(1),
							s.BorderColor(s.Palette.Border),
							s.Radius(10),
						).
						Children(func() {
							useRemoteBrowseCard := func() bool {
								app.overlayRev.Get()
								app.settingsRev.Get()
								app.shellRev.Get()
								if app.pool == nil {
									return false
								}
								return !isLocalHostState(app.selectedProjectTargetHost())
							}
							ui.Show(useRemoteBrowseCard, func() {
								remoteDisabledFn := func() bool {
									app.overlayRev.Get()
									app.settingsRev.Get()
									app.shellRev.Get()
									targetHost := app.selectedProjectTargetHost()
									return !app.hasLivePoolHost(targetHost.Host.ID) || isBusy()
								}
								ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12), s.Wrap(true)).Children(func() {
									ui.Column().Style(s.Grow(1), s.MinWidth(200), s.Gap(2)).Children(func() {
										ui.Text(func() string {
											app.shellRev.Get()
											return app.msgs().ProjectBrowseRemoteTitle()
										}).Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
										ui.Text(func() string {
											app.shellRev.Get()
											return app.msgs().ProjectBrowseRemoteDesc()
										}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
									})
									ui.PrimaryButton(func() string {
										app.shellRev.Get()
										return app.msgs().ProjectBrowseRemoteBtn()
									}).Key("btn-browse-remote-folder").
										Disabled(remoteDisabledFn).
										Style(s.Padding(6, 14)).
										OnClick(func() {
											targetHost := app.selectedProjectTargetHost()
											if app.pool != nil && app.hasLivePoolHost(targetHost.Host.ID) && !isBusy() {
												app.openRemoteDirectoryBrowser(targetHost.Host.ID)
											}
										})
								})
								ui.Dynamic(func() {
									app.overlayRev.Get()
									app.settingsRev.Get()
									app.shellRev.Get()
									app.themeRev.Get()
									targetHost := app.selectedProjectTargetHost()
									if !app.hasLivePoolHost(targetHost.Host.ID) {
										spec := app.currentTheme()
										ui.Text(app.msgs().ProjectBrowseRemoteDisconnectedHint()).
											Style(s.FontSize(11), s.TextColor(spec.BadgeWarning))
									}
								})
							}, func() {
								browseDisabledFn := func() bool {
									app.overlayRev.Get()
									app.settingsRev.Get()
									app.shellRev.Get()
									targetHost := app.selectedProjectTargetHost()
									localTarget := isLocalHostState(targetHost)
									localDisconnected := localTarget && app.pool != nil && !app.hasLivePoolHost(targetHost.Host.ID)
									return !localTarget || localDisconnected || isBusy()
								}
								ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12), s.Wrap(true)).Children(func() {
									ui.Column().Style(s.Grow(1), s.MinWidth(200), s.Gap(2)).Children(func() {
										ui.Text(func() string {
											app.shellRev.Get()
											return app.msgs().ProjectBrowseLocalTitle()
										}).Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
										ui.Text(func() string {
											app.shellRev.Get()
											return app.msgs().ProjectBrowseLocalDesc()
										}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
									})
									ui.PrimaryButton(func() string {
										app.overlayRev.Get()
										app.shellRev.Get()
										if app.browseDirInFlight {
											return app.msgs().ProjectBrowsingBtn()
										}
										return app.msgs().ProjectBrowseLocalBtn()
									}).Key("btn-browse-local-folder").
										Disabled(browseDisabledFn).
										Style(s.Padding(6, 14)).
										OnClick(func() {
											targetHost := app.selectedProjectTargetHost()
											localTarget := isLocalHostState(targetHost)
											localDisconnected := localTarget && app.pool != nil && !app.hasLivePoolHost(targetHost.Host.ID)
											if localTarget && !localDisconnected && !isBusy() {
												app.triggerBrowseLocalDirectory()
											}
										})
								})
								ui.Dynamic(func() {
									app.overlayRev.Get()
									app.settingsRev.Get()
									app.shellRev.Get()
									app.themeRev.Get()
									targetHost := app.selectedProjectTargetHost()
									localTarget := isLocalHostState(targetHost)
									localDisconnected := localTarget && app.pool != nil && !app.hasLivePoolHost(targetHost.Host.ID)
									if !localTarget {
										ui.Text(app.msgs().ProjectRemoteHostBrowseHint()).
											Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
									} else if localDisconnected {
										spec := app.currentTheme()
										m := app.msgs()
										errDetail := app.localConnectErrorText()
										connecting := app.isLocalConnecting()
										ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
											ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
												ui.Text(m.ProjectLocalHostDisconnectedHint()).
													Style(s.Grow(1), s.FontSize(11), s.TextColor(spec.BadgeWarning))
												ui.Button(m.RemoteReconnectAction()).
													Key("btn-project-modal-reconnect-local").
													Disabled(connecting).
													Style(
														s.FontSize(11),
														s.TextColor(spec.BadgeWarning),
														s.Background(spec.BadgeWarning.Alpha(0.14)),
														s.Padding(SpaceHair, SpaceTight),
														s.Radius(RadiusMD),
													).
													OnClick(func() {
														app.retryLocalConnect()
													})
											})
											if errDetail != "" {
												ui.Text(errDetail).
													Key("project-local-connect-err").
													Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
											}
										})
									}
								})
							})
						})

					// Tier 3: Existing / Opened Projects (wrapped in ui.ScrollView so wheel scrolling works cleanly)
					ui.Show(func() bool {
						app.sidebarRev.Get()
						app.shellRev.Get()
						return len(app.projects) > 0
					}, func() {
						ui.Column().Key("project-recent-section").Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
							ui.Text(func() string {
								app.shellRev.Get()
								return app.msgs().ProjectRecentSection()
							}).Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
							ui.ScrollView().Key("project-modal-recent-scroll").
								Style(
									s.Width(s.Fill),
									s.MaxHeight(104),
									s.Background(s.Palette.Surface),
									s.BorderWidth(1),
									s.BorderColor(s.Palette.Border),
									s.Radius(10),
									s.Padding(4),
								).
								Children(func() {
									ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
										ui.Dynamic(func() {
											app.sidebarRev.Get()
											app.themeRev.Get()
											app.shellRev.Get()
											spec := app.currentTheme()
											for _, pg := range app.projects {
												pg := pg
												row := ui.Row().Key("project-modal-item-"+pg.ID).
													Role(ui.RoleButton).
													Label(pg.Name).
													Focusable().
													Style(
														s.Width(s.Fill),
														s.Align(s.Center),
														s.Gap(8),
														s.Padding(7, 10),
														s.Radius(6),
														s.Cursor(s.CursorPointer),
														transitionInteractiveColors().attr(),
														s.Hover(s.Background(s.Palette.SurfaceHover)),
														s.Pressed(s.Background(s.Palette.SurfaceHover)),
													)
												row.OnClick(func() {
													if !isBusy() {
														app.focusProject(pg)
													}
												})
												row.Children(func() {
													renderProjectBadge(spec, pg.ID, pg.Name, pg.IconHash, pg.IconPNGBase64, 20, 20, 9, 0, 0)
													ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
														ui.Text(pg.Name).
															Style(s.FontSize(13), s.FontWeight(s.Bold), s.SingleLine(true), s.TextColor(s.Palette.Text))
														if pg.RootPath != "" {
															ui.Text(pg.RootPath).
																Style(s.FontSize(11), s.SingleLine(true), s.MinWidth(0), s.TextColor(s.Palette.TextMuted)).
																TruncateMiddle().
																Tooltip(pg.RootPath)
														}
													})
													ui.Text("["+pg.HostCapsule+"]").
														Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Background(spec.SidebarBg), s.Padding(2, 6), s.Radius(4))
													ui.Text("→").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
												})
											}
										})
									})
								})
						})
					})

					// Tier 4: Manual Path Input (kept mounted outside dynamic error banner) + Footer Buttons
					ui.Column().Key("project-manual-section").Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
						ui.Text(func() string {
							app.shellRev.Get()
							return app.msgs().ProjectManualPathLabel()
						}).Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
						inp := ui.TextInput(draftSig).
							Placeholder(func() string {
								app.shellRev.Get()
								return app.msgs().ProjectManualPathPlaceholder(platformPathExample())
							}).
							OnTextKey(func(k ui.TextKey) bool {
								if k.Key == ui.KeyEscape && k.Mods == 0 {
									if !app.browseDirInFlight {
										app.closeOpenProjectModal(true)
									}
									return true
								}
								if k.Key == ui.KeyEnter && k.Mods == 0 {
									draftSig.Set(k.Text())
									app.submitOpenProject(k.Text())
									return true
								}
								return false
							}).Key("open-project-manual-input").
							Ref(&app.openProjHandle).
							Label(func() string {
								app.shellRev.Get()
								return app.msgs().ProjectManualPathLabel()
							}).
							Style(s.Width(s.Fill))

						if app.openProjFocusPending {
							app.openProjFocusPending = false
							inp.AutoFocus()
						}
						ui.Watch(app.overlayRev.Get, func(_, _ uint64) {
							if app.openProjFocusPending && app.openProjHandle.Valid() {
								app.openProjFocusPending = false
								app.openProjHandle.Focus()
							}
						})
						inp.OnChange(func() {
							if app.openProjModalErr != "" {
								app.openProjModalErr = ""
								app.notifyOverlay()
							}
						})

						ui.Show(func() bool {
							app.overlayRev.Get()
							return app.openProjModalErr != ""
						}, func() {
							ui.Row().Key("project-modal-error").
								Role(ui.RoleAlert).
								Style(
									s.Width(s.Fill),
									s.Padding(8, 10),
									s.Gap(8),
									s.Align(s.Center),
									s.BorderWidth(1),
									s.Radius(8),
									transitionInlineBanner().attr(),
									s.Dynamic(func() s.Attr {
										app.themeRev.Get()
										spec := app.currentTheme()
										return s.Of(
											s.Background(spec.BadgeDeletion.Alpha(0.10)),
											s.BorderColor(spec.BadgeDeletion.Alpha(0.60)),
										)
									}),
								).
								Children(func() {
									ui.Text(func() string {
										app.overlayRev.Get()
										return "⚠ " + app.openProjModalErr
									}).Style(
										s.FontSize(12),
										s.Grow(1),
										s.MinWidth(0),
										s.TextColor(func() s.Color {
											app.themeRev.Get()
											return app.currentTheme().BadgeDeletion
										}),
									)
								})
						})
					})

					// Footer Actions: Cancel + Open Project
					ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Justify(s.End), s.Align(s.Center)).Children(func() {
						ui.Button(func() string {
							app.shellRev.Get()
							return app.msgs().CommonCancel()
						}).Key("btn-project-modal-cancel").
							Disabled(func() bool {
								app.overlayRev.Get()
								return app.browseDirInFlight
							}).
							Style(s.Padding(6, 14)).
							OnClick(func() {
								if !app.browseDirInFlight {
									app.closeOpenProjectModal(true)
								}
							})
						submitLabelFn := func() string {
							app.overlayRev.Get()
							app.shellRev.Get()
							if app.openProjInFlight {
								if app.openProjCloning {
									return app.msgs().ProjectCloningBtn()
								}
								return app.msgs().ProjectOpeningBtn()
							}
							return app.msgs().EmptyWorkspaceOpenProject()
						}
						submitDisabledFn := func() bool {
							app.overlayRev.Get()
							app.shellRev.Get()
							targetHost := app.selectedProjectTargetHost()
							return strings.TrimSpace(draftSig.Get()) == "" || isBusy() || app.isHostConnectingOrSyncing(targetHost.Host.ID)
						}
						submitBtn := ui.ButtonBase().Key("btn-project-modal-submit").
							Group().
							Role(ui.RoleButton).
							Label(submitLabelFn).
							Disabled(submitDisabledFn).
							Style(
								s.Padding(6, 16),
								s.Radius(RadiusLG),
								s.Align(s.Center),
								s.Justify(s.Center),
								s.Gap(SpaceTight),
								s.NoShrink(true),
								transitionInteractiveColors().attr(),
								s.Dynamic(func() s.Attr {
									app.overlayRev.Get()
									app.shellRev.Get()
									app.themeRev.Get()
									spec := app.currentTheme()
									if app.openProjInFlight {
										return s.Of(
											s.Background(spec.Tokens.PrimaryBtnBg),
											s.Cursor(s.CursorDefault),
											s.Opacity(1),
										)
									}
									if submitDisabledFn() {
										return s.Of(
											s.Background(spec.Tokens.SecondaryBtnBg),
											s.Cursor(s.CursorDefault),
											s.Opacity(0.55),
										)
									}
									return s.Of(
										s.Background(spec.Tokens.PrimaryBtnBg),
										s.Hover(s.Background(spec.Tokens.PrimaryBtnHoverBg)),
										s.Pressed(s.Background(spec.Tokens.PrimaryBtnActiveBg)),
										s.Cursor(s.CursorPointer),
										s.Opacity(1),
									)
								}),
							).
							OnClick(func() {
								targetHost := app.selectedProjectTargetHost()
								if strings.TrimSpace(draftSig.Peek()) != "" && !isBusy() && !app.isHostConnectingOrSyncing(targetHost.Host.ID) {
									app.submitOpenProject(draftSig.Peek())
								}
							})
						submitBtn.Children(func() {
							c := ui.Current()
							type submitBtnStateKey struct {
								inFlight     bool
								cloning      bool
								disabled     bool
								animate      bool
								reduceMotion bool
								themeRev     uint64
								shellRev     uint64
							}
							ui.DynamicOn(func() submitBtnStateKey {
								app.overlayRev.Get()
								shellRev := app.shellRev.Get()
								themeRev := app.themeRev.Get()
								return submitBtnStateKey{
									inFlight:     app.openProjInFlight,
									cloning:      app.openProjCloning,
									disabled:     submitDisabledFn(),
									animate:      app.shouldAnimateThinkingIn(c),
									reduceMotion: c != nil && c.Preferences().ReduceMotion,
									themeRev:     themeRev,
									shellRev:     shellRev,
								}
							}, func(k submitBtnStateKey) {
								spec := app.currentTheme()
								m := app.msgs()
								if k.inFlight {
									lbl := m.ProjectOpeningBtn()
									if k.cloning {
										lbl = m.ProjectCloningBtn()
									}
									renderInlineSpinnerBox(
										"project-open-submit-spinner",
										14,
										spec.Tokens.PrimaryBtnText,
										spec.Tokens.PrimaryBtnText,
										lbl,
										k.animate,
										k.reduceMotion,
									)
									ui.Text(lbl).Style(
										s.FontSize(13),
										s.FontWeight(s.Semibold),
										s.SingleLine(true),
										s.TextColor(spec.Tokens.PrimaryBtnText),
									)
									return
								}
								fg := spec.Tokens.PrimaryBtnText
								if k.disabled {
									fg = spec.UI.TextMuted
								}
								ui.Text(m.EmptyWorkspaceOpenProject()).Style(
									s.FontSize(13),
									s.FontWeight(s.Semibold),
									s.SingleLine(true),
									s.TextColor(fg),
								)
							})
						})
					})
				})
		})
	})
}

func (m_app *App) renderZeroProjectEmptyState(_ ThemeSpec) {
	ui.Column().Key("empty-landing-pane").
		Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(24)).
		Children(func() {
			ui.Show(func() bool {
				m_app.shellRev.Get()
				m_app.sidebarRev.Get()
				m_app.overlayRev.Get()
				return m_app.isBootConnecting()
			}, func() {
				ui.Dynamic(func() {
					c := ui.Current()
					animate := m_app.shouldAnimateThinkingIn(c)
					reduceMotion := c != nil && c.Preferences().ReduceMotion
					renderBootLoadingIndicator(
						"boot-connecting-loader",
						s.Palette.Accent,
						s.Palette.TextMuted,
						m_app.msgs().BootConnectingTitle(),
						animate,
						reduceMotion,
					)
				})
			}, func() {
				ui.Column().Key("empty-landing-card").
					Style(
						s.Width(460),
						s.MaxWidth(s.Percent(92)),
						s.Padding(Space5, Space6),
						s.Gap(Space3),
						s.Background(s.Palette.Surface),
						s.BorderWidth(1),
						s.BorderColor(s.Palette.Border),
						s.Radius(RadiusXL),
					).
					Children(func() {
						renderCenteredMascotIfRoom(mascotWelcome, mascotLandingHeightDp, mascotLandingMinHeightDp)
						ui.Text(func() string {
							m_app.shellRev.Get()
							return m_app.msgs().EmptyLandingTitle()
						}).Style(s.FontSize(16), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
						ui.Text(func() string {
							m_app.shellRev.Get()
							return m_app.msgs().EmptyLandingBody()
						}).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
						ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Wrap(true)).Children(func() {
							ui.PrimaryButton(func() string {
								m_app.shellRev.Get()
								return m_app.msgs().EmptyLandingOpenBtn()
							}).Key("btn-empty-open-project").Style(s.Padding(7, 16)).
								OnClick(func() {
									m_app.openProjectModal(false)
								})
							ui.Button(func() string {
								m_app.shellRev.Get()
								return m_app.msgs().EmptyLandingSettingsBtn()
							}).Key("btn-empty-open-settings").Style(s.Padding(7, 14)).
								OnClick(func() {
									m_app.openSettings(settingsPageGeneral)
								})
						})
					})
			})
		})
}
