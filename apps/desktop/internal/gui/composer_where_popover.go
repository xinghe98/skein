package gui

import (
	"context"
	"strings"
	"time"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

type whereBranchEntry struct {
	Key         string
	Name        string
	Secondary   string
	WorktreeID  string
	IsCurrent   bool
	IsDefault   bool
	IsWorktree  bool
	IsMainWT    bool
	SharedCount int
}

// whereRowKind classifies a selectable row in the Worktree popover. Only
// whereRowWorktree switches immediately; the two "new" kinds create a
// worktree and therefore need a second keyboard Enter (signoff §3).
type whereRowKind int

const (
	whereRowWorktree whereRowKind = iota
	whereRowBranch
	whereRowCreate
)

type whereRow struct {
	Key          string
	Kind         whereRowKind
	Entry        whereBranchEntry
	Label        string
	CreateBranch string
}

func (r whereRow) createsWorktree() bool { return r.Kind != whereRowWorktree }

func (app *App) setWhereHighlight(key string) {
	app.whereHighlightKey = key
	ensureString(&app.whereHighlightSig).Set(key)
}

func (app *App) setWhereArmed(key string) {
	app.whereArmedCreateKey = key
	ensureString(&app.whereArmedSig).Set(key)
}

func (app *App) resetWhereKeyboardState() {
	app.setWhereArmed("")
	app.setWhereHighlight("")
}

func (app *App) resetWhereCreateState() {
	ensureString(&app.whereCreateBranchDraft).Set("")
	app.whereCreateFocusPending = false
	app.whereCreateWasFocused = false
}

func (app *App) validateWorktreeBranchName(raw string) (string, string) {
	m := app.msgs()
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", m.WhereCreateRequiredErr()
	}
	if trimmed == "@" ||
		strings.HasPrefix(trimmed, "-") ||
		strings.HasPrefix(trimmed, "/") ||
		strings.HasSuffix(trimmed, "/") ||
		strings.HasPrefix(trimmed, ".") ||
		strings.HasSuffix(trimmed, ".") ||
		strings.HasSuffix(trimmed, ".lock") ||
		strings.Contains(trimmed, "..") ||
		strings.Contains(trimmed, "@{") ||
		strings.Contains(trimmed, "//") ||
		strings.Contains(trimmed, "/.") ||
		strings.Contains(trimmed, ".lock/") {
		return "", m.WhereCreateInvalidNameErr()
	}
	for _, r := range trimmed {
		if unicode.IsSpace(r) || r < 0x20 || r == 0x7f {
			return "", m.WhereCreateInvalidNameErr()
		}
		switch r {
		case '~', '^', ':', '?', '*', '[', '\\':
			return "", m.WhereCreateInvalidNameErr()
		}
	}
	return trimmed, ""
}

func renderInlineSpinnerBox(key string, size float32, accent, muted s.Color, accLabel string, animate, reduceMotion bool) {
	box := ui.Box().Key(key).
		Style(s.Width(size), s.Height(size), s.NoShrink(true))
	if accLabel != "" {
		box.Role(ui.RoleStatus).Label(accLabel)
	}
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		drawBootSpinnerLoader(p, r, accent, muted, animate, reduceMotion)
	})
}

func (app *App) worktreeMoveStatusText() string {
	m := app.msgs()
	if app.worktreeMoveInFlight {
		branch := strings.TrimSpace(app.worktreeMoveTargetBranch)
		if app.worktreeMoveCreating {
			if branch != "" {
				return m.WorktreeCreatingNamedStatus(branch)
			}
			return m.WorktreeCreatingStatus()
		}
		if branch != "" {
			return m.WorktreeMovingNamedStatus(branch)
		}
		return m.WorktreeMovingStatus()
	}
	if app.sessionCreateInFlight && app.draftStartingCreatingWorktree {
		if branch := strings.TrimSpace(app.draftStartingWorktreeBranch); branch != "" {
			return m.WorktreeCreatingNamedStatus(branch)
		}
		return m.WorktreeCreatingStatus()
	}
	return m.WorktreeMovingStatus()
}

func (app *App) composerStartingStatusText(harness protocol.HarnessKind) string {
	m := app.msgs()
	if app.draftStartingCreatingWorktree {
		if branch := strings.TrimSpace(app.draftStartingWorktreeBranch); branch != "" {
			return m.ComposerCreatingNamedWorktreeSession(branch, string(harness))
		}
		return m.ComposerCreatingWorktreeSession(string(harness))
	}
	return m.ComposerStartingSession(string(harness))
}

func (app *App) openWhereCreateSubmenu(initial string) {
	app.whereSubmenu = "create"
	ensureString(&app.whereCreateBranchDraft).Set(strings.TrimSpace(initial))
	app.whereCreateFocusPending = true
	app.whereCreateWasFocused = false
	app.worktreeMoveTargetRowKey = ""
	app.setWhereArmed("")
	app.worktreeSwitcherErr = ""
	app.notifyOverlay()
}

func (app *App) exitWhereCreateSubmenu() {
	app.whereSubmenu = ""
	app.resetWhereCreateState()
	app.worktreeSwitcherErr = ""
	app.whereSearchFocusPending = true
	app.notifyOverlay()
}

func (app *App) submitWhereCreateSubmenu(raw string) {
	if app.worktreeMoveInFlight || app.sessionCreateInFlight {
		return
	}
	validBranch, errMsg := app.validateWorktreeBranchName(raw)
	if errMsg != "" {
		app.worktreeSwitcherErr = errMsg
		app.whereCreateFocusPending = true
		app.notifyOverlay()
		return
	}
	app.worktreeSwitcherErr = ""
	app.worktreeMoveTargetRowKey = ""
	app.moveActiveThreadWorktree("", true, validBranch)
}

func (app *App) openWherePopover() {
	if app.securityAlert != nil {
		return
	}
	th := app.activeThread()
	pg := app.activeProject()
	if th == nil && pg == nil {
		return
	}
	if app.sessionCreateInFlight {
		app.showToastInfo(app.composerStartingStatusText(app.effectiveComposerHarness()))
		return
	}
	if th != nil {
		if reason := app.threadControlBlockedReason(th); reason != "" {
			app.showToastError(reason)
			return
		}
	} else if app.isActiveHostSyncing() {
		app.showToastWarning(app.msgs().TooltipSyncingBlocked())
		return
	}
	if ensureBool(&app.wherePopoverOpen).Peek() {
		app.closeWherePopover()
		return
	}
	app.dismissAllTransientOverlays(true)
	ensureBool(&app.wherePopoverOpen).Set(true)
	app.whereSubmenu = ""
	app.resetWhereCreateState()
	ensureString(&app.whereBranchQuery).Set("")
	app.whereProjectQuery = ""
	ensureString(&app.whereProjectQuerySig).Set("")
	app.whereSearchWasFocused = false
	app.whereSearchFocusPending = true
	app.resetWhereKeyboardState()
	app.worktreeSwitcherErr = ""
	app.vim.SetMode(vim.ModeOverlay)
	app.vim.SetContext(vim.CtxOverlay)
	app.notifyOverlay()
	app.notifyComposer()
	app.notifyVim()
	if app.activeProjectIsGit() {
		if th != nil {
			app.refreshProjectBranchesAsync(th.HostID, th.ProjectID)
		} else if pg != nil {
			app.refreshProjectBranchesAsync(pg.HostID, pg.ID)
		}
	}
}

func (app *App) closeWherePopover() {
	if !ensureBool(&app.wherePopoverOpen).Peek() || app.worktreeMoveInFlight {
		return
	}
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
	app.worktreeMoveTargetRowKey = ""
	app.returnFocusFromComposerPopover()
	app.notifyOverlay()
	app.notifyComposer()
	app.notifyVim()
}

func (app *App) refreshProjectBranchesAsync(hostID, projectID string) {
	if app.pool == nil || strings.TrimSpace(projectID) == "" || !app.hasLivePoolHost(hostID) {
		return
	}
	if !app.projectIsGit(projectID) {
		return
	}
	resolvedHost := app.resolvePoolHostID(hostID)
	app.bgWG.Add(1)
	go func() {
		defer app.bgWG.Done()
		ctx, cancel := context.WithTimeout(app.bgCtx, 5*time.Second)
		defer cancel()
		if _, err := app.pool.ListBranches(ctx, resolvedHost, projectID); err == nil {
			app.poolDirty.Store(true)
			app.invalidateUI()
		}
	}()
}

// buildWhereBranchEntries strictly separates existing worktrees (switchable
// right away) from branches that are not checked out anywhere (which can only
// seed a NEW worktree). Worktrees come back current-first, main checkout
// second, then the rest in daemon order.
func (app *App) buildWhereBranchEntries(th *threadItem) (worktrees, branches []whereBranchEntry) {
	var pg *projectGroup
	var projectID string
	var wts []protocol.WorktreeInfo
	var curWTKey string

	if th != nil {
		projectID = th.ProjectID
		pg = app.projectByID(th.ProjectID)
		wts = app.projectWorktreesForThread(th)
		curWTKey = canonicalWorktreeKey(th.ProjectID, th.WorktreeID, wts)
	} else {
		pg = app.activeProject()
		if pg == nil {
			return nil, nil
		}
		projectID = pg.ID
		wts = append(wts, pg.Worktrees...)
		if app.draftWorktreeID != "" {
			curWTKey = canonicalWorktreeKey(pg.ID, app.draftWorktreeID, wts)
		} else if !app.draftCreateWorktree {
			for _, wt := range wts {
				if wt.IsMain {
					curWTKey = canonicalWorktreeKey(pg.ID, wt.ID, wts)
					break
				}
			}
		}
	}

	defaultBranch := ""
	if pg != nil {
		defaultBranch = strings.TrimSpace(pg.DefaultBranch)
	}

	seenBranches := make(map[string]bool, len(wts)+4)
	seenWTs := make(map[string]bool, len(wts))
	var current, mainWT, rest []whereBranchEntry

	for _, wt := range wts {
		if seenWTs[wt.ID] {
			continue
		}
		seenWTs[wt.ID] = true
		name := strings.TrimSpace(wt.Branch)
		secondary := ""
		if name == "" {
			name = strings.TrimSpace(wt.Name)
		} else if wtName := strings.TrimSpace(wt.Name); wtName != "" && wtName != name {
			secondary = wtName
		}
		if name == "" {
			name = wt.ID
		}
		if b := strings.TrimSpace(wt.Branch); b != "" {
			seenBranches[b] = true
		}
		entry := whereBranchEntry{
			Key:         "wt-" + wt.ID,
			Name:        name,
			Secondary:   secondary,
			WorktreeID:  wt.ID,
			IsCurrent:   curWTKey != "" && canonicalWorktreeKey(projectID, wt.ID, wts) == curWTKey,
			IsDefault:   wt.IsMain || (defaultBranch != "" && name == defaultBranch),
			IsWorktree:  !wt.IsMain,
			IsMainWT:    wt.IsMain,
			SharedCount: app.worktreeSessionCount(projectID, wt.ID),
		}
		switch {
		case entry.IsCurrent:
			current = append(current, entry)
		case entry.IsMainWT:
			mainWT = append(mainWT, entry)
		default:
			rest = append(rest, entry)
		}
	}
	worktrees = append(append(current, mainWT...), rest...)
	if th == nil && app.draftCreateWorktree && strings.TrimSpace(app.draftWorktreeBranch) != "" {
		draftBranch := strings.TrimSpace(app.draftWorktreeBranch)
		seenBranches[draftBranch] = true
		worktrees = append([]whereBranchEntry{{
			Key:        "wt-draft-new",
			Name:       draftBranch,
			IsCurrent:  true,
			IsWorktree: true,
			IsMainWT:   false,
		}}, worktrees...)
	}

	if pg != nil {
		for _, br := range pg.Branches {
			name := strings.TrimSpace(br.Name)
			if name == "" || seenBranches[name] {
				continue
			}
			if br.WorktreeID != "" {
				// Checked out in a worktree the list above already covers (or one
				// the daemon has not reported yet): never offer it as "new".
				continue
			}
			seenBranches[name] = true
			branches = append(branches, whereBranchEntry{
				Key:       "br-" + name,
				Name:      name,
				IsDefault: br.IsDefault || (defaultBranch != "" && name == defaultBranch),
			})
		}
	}
	return worktrees, branches
}

func whereEntryMatches(e whereBranchEntry, qLower string) bool {
	if qLower == "" {
		return true
	}
	return strings.Contains(strings.ToLower(e.Name), qLower) || strings.Contains(strings.ToLower(e.Secondary), qLower)
}

// buildWhereRows turns entries plus the current query into the ordered list
// of selectable rows. Empty query: worktrees only + "new isolated worktree".
// With a query: matching worktrees, then matching not-checked-out branches
// (group "Create from branch"), then "+ New “query”" unless an exact name
// already exists among worktrees or branches.
func (app *App) buildWhereRows(worktrees, branches []whereBranchEntry, query string) (rows []whereRow, branchGroupStart int) {
	m := app.msgs()
	query = strings.TrimSpace(query)
	qLower := strings.ToLower(query)
	branchGroupStart = -1
	exact := false
	for _, e := range worktrees {
		if !whereEntryMatches(e, qLower) {
			continue
		}
		if query != "" && strings.EqualFold(e.Name, query) {
			exact = true
		}
		rows = append(rows, whereRow{Key: e.Key, Kind: whereRowWorktree, Entry: e, Label: e.Name})
	}
	if query != "" {
		for _, e := range branches {
			if !whereEntryMatches(e, qLower) {
				continue
			}
			if strings.EqualFold(e.Name, query) {
				exact = true
			}
			if branchGroupStart < 0 {
				branchGroupStart = len(rows)
			}
			rows = append(rows, whereRow{Key: e.Key, Kind: whereRowBranch, Entry: e, Label: e.Name, CreateBranch: e.Name})
		}
	}
	switch {
	case query == "":
		rows = append(rows, whereRow{Key: "create-auto", Kind: whereRowCreate, Label: m.WhereCreateAutoWorktree()})
	case !exact:
		rows = append(rows, whereRow{Key: "create-named", Kind: whereRowCreate, Label: m.WhereCreateNamedWorktree(query), CreateBranch: query})
	}
	return rows, branchGroupStart
}

// whereDefaultHighlight picks the first worktree match, else the first
// branch match, else the bottom "new" row.
func whereDefaultHighlight(rows []whereRow) string {
	for _, r := range rows {
		if r.Kind == whereRowWorktree {
			return r.Key
		}
	}
	for _, r := range rows {
		if r.Kind == whereRowBranch {
			return r.Key
		}
	}
	if len(rows) > 0 {
		return rows[len(rows)-1].Key
	}
	return ""
}

func whereRowIndex(rows []whereRow, key string) int {
	for i, r := range rows {
		if r.Key == key {
			return i
		}
	}
	return -1
}

// activateWhereRow performs a row's action. The bottom "New isolated worktree"
// row always opens the custom-name submenu instead of auto-naming; typed custom
// names validate first; fromKeyboard routes valid create rows through the
// two-step armed confirmation while pointer clicks act at once.
func (app *App) activateWhereRow(r whereRow, fromKeyboard bool) {
	if r.Kind == whereRowCreate && strings.TrimSpace(r.CreateBranch) == "" {
		app.openWhereCreateSubmenu("")
		return
	}
	if r.Kind == whereRowCreate {
		validBranch, errMsg := app.validateWorktreeBranchName(r.CreateBranch)
		if errMsg != "" {
			app.openWhereCreateSubmenu(r.CreateBranch)
			app.worktreeSwitcherErr = errMsg
			app.notifyOverlay()
			return
		}
		if fromKeyboard && app.whereArmedCreateKey != r.Key {
			app.setWhereArmed(r.Key)
			app.setWhereHighlight(r.Key)
			return
		}
		app.setWhereArmed("")
		app.worktreeMoveTargetRowKey = r.Key
		app.moveActiveThreadWorktree("", true, validBranch)
		return
	}
	if r.createsWorktree() && fromKeyboard && app.whereArmedCreateKey != r.Key {
		app.setWhereArmed(r.Key)
		app.setWhereHighlight(r.Key)
		return
	}
	app.setWhereArmed("")
	app.worktreeMoveTargetRowKey = r.Key
	switch r.Kind {
	case whereRowWorktree:
		app.moveActiveThreadWorktree(r.Entry.WorktreeID, false, "")
	default:
		app.moveActiveThreadWorktree("", true, r.CreateBranch)
	}
}

// handleWhereKey implements the Worktree popover keyboard state machine.
// It returns true when the key was consumed.
func (app *App) handleWhereKey(key ui.Key, rows []whereRow, busy bool) bool {
	cur := whereRowIndex(rows, app.whereHighlightKey)
	if cur < 0 {
		cur = whereRowIndex(rows, whereDefaultHighlight(rows))
	}
	switch key {
	case ui.KeyEscape:
		if app.whereArmedCreateKey != "" {
			app.setWhereArmed("")
			return true
		}
		if !busy {
			app.closeWherePopover()
		}
		return true
	case ui.KeyDown, ui.KeyUp:
		app.setWhereArmed("")
		if len(rows) == 0 {
			return true
		}
		if key == ui.KeyDown {
			cur = min(len(rows)-1, cur+1)
		} else {
			cur = max(0, cur-1)
		}
		app.setWhereHighlight(rows[cur].Key)
		return true
	case ui.KeyEnter:
		if busy || cur < 0 || cur >= len(rows) {
			return true
		}
		app.activateWhereRow(rows[cur], true)
		return true
	}
	return false
}

func (app *App) resolveDraftBranch(pg *projectGroup) string {
	if pg == nil {
		return "main"
	}
	if !pg.IsGit() {
		return ""
	}
	if app.draftCreateWorktree && strings.TrimSpace(app.draftWorktreeBranch) != "" {
		return strings.TrimSpace(app.draftWorktreeBranch)
	}
	if app.draftWorktreeID != "" {
		for _, wt := range pg.Worktrees {
			if wt.ID == app.draftWorktreeID {
				if b := strings.TrimSpace(wt.Branch); b != "" {
					return b
				}
				if n := strings.TrimSpace(wt.Name); n != "" {
					return n
				}
				break
			}
		}
	}
	if b := strings.TrimSpace(app.draftWorktreeBranch); b != "" {
		return b
	}
	if b := strings.TrimSpace(pg.DefaultBranch); b != "" {
		return b
	}
	for _, wt := range pg.Worktrees {
		if wt.IsMain && strings.TrimSpace(wt.Branch) != "" {
			return strings.TrimSpace(wt.Branch)
		}
	}
	return "main"
}

func (app *App) formatWhereChipSegments(th *threadItem, compact, ultraCompact bool) (isMain bool, display, full string) {
	m := app.msgs()
	var branch, proj, host string

	if th != nil {
		isMain = th.IsMainWorktree
		branch = strings.TrimSpace(th.SourceBranch())
		if branch == "" {
			branch = strings.TrimSpace(th.WorktreeName)
		}
		proj = strings.TrimSpace(th.ProjectName)
		host = strings.TrimSpace(th.HostCapsule)
	} else if pg := app.activeProject(); pg != nil {
		isMain = normalizeEnvMode(app.envMode) != "worktree" && !app.draftCreateWorktree
		if app.draftCreateWorktree && strings.TrimSpace(app.draftWorktreeBranch) != "" {
			isMain = false
			branch = strings.TrimSpace(app.draftWorktreeBranch)
		} else if app.draftWorktreeID != "" {
			for _, wt := range pg.Worktrees {
				if wt.ID == app.draftWorktreeID {
					isMain = wt.IsMain
					branch = strings.TrimSpace(wt.Branch)
					if branch == "" {
						branch = strings.TrimSpace(wt.Name)
					}
					break
				}
			}
		}
		if branch == "" && app.draftWorktreeBranch != "" {
			branch = strings.TrimSpace(app.draftWorktreeBranch)
		}
		if branch == "" {
			branch = strings.TrimSpace(pg.DefaultBranch)
		}
		if branch == "" {
			for _, wt := range pg.Worktrees {
				if wt.IsMain && strings.TrimSpace(wt.Branch) != "" {
					branch = strings.TrimSpace(wt.Branch)
					break
				}
			}
		}
		proj = strings.TrimSpace(pg.Name)
		host = strings.TrimSpace(pg.HostCapsule)
	}

	if !app.activeProjectIsGit() {
		if proj == "" {
			if pg := app.activeProject(); pg != nil {
				proj = strings.TrimSpace(pg.Name)
				if host == "" {
					host = strings.TrimSpace(pg.HostCapsule)
				}
			}
		}
		if proj == "" {
			proj = m.WorkspaceKindFolder()
		}
		showHost := len(app.hosts) > 1 || (host != "" && !strings.EqualFold(host, "local"))
		if showHost && host != "" {
			full = host + " › " + proj
		} else {
			full = proj
		}
		if ultraCompact {
			display = proj
		} else {
			display = full
		}
		return true, display, full
	}

	if branch == "" {
		branch = m.WhereBranchNoRef()
	}
	showHost := len(app.hosts) > 1 || (host != "" && !strings.EqualFold(host, "local"))

	fullParts := make([]string, 0, 3)
	if showHost && host != "" {
		fullParts = append(fullParts, host)
	}
	if proj != "" {
		fullParts = append(fullParts, proj)
	}
	fullParts = append(fullParts, branch)
	full = strings.Join(fullParts, " › ")

	switch {
	case ultraCompact:
		display = branch
	case compact:
		if proj != "" && proj != branch {
			display = proj + " › " + branch
		} else {
			display = branch
		}
	default:
		display = full
	}
	return isMain, display, full
}

func (app *App) renderWhereChipAndPopover(_ ThemeSpec, _ *threadItem, centerW float32, compact, ultraCompact bool) {
	c := ui.Current()
	open := ensureBool(&app.wherePopoverOpen)

	ui.Show(func() bool {
		app.composerRev.Get()
		app.sidebarRev.Get()
		app.shellRev.Get()
		return app.activeThread() != nil || app.activeProject() != nil
	}, func() {
		readLayout := func() (effCenterW float32, isCompact, isUltra bool) {
			app.shellRev.Get()
			if app.sidebarWidthSig != nil {
				app.sidebarWidthSig.Get()
			}
			if app.rightPanelWidthSig != nil {
				app.rightPanelWidthSig.Get()
			}
			winW := c.Size().Get().Width
			if winW > 0 {
				cw := app.estimatedCenterWidth(winW)
				return cw, winW < 1080 || (cw > 0 && cw < 560), cw > 0 && cw < 450
			}
			return centerW, compact, ultraCompact
		}

		type whereChipSnap struct {
			isMain           bool
			isFolder         bool
			display          string
			full             string
			disabled         bool
			tip              string
			busyWorktree     bool
			startingWorktree bool
			animate          bool
			reduceMotion     bool
		}

		readChip := func() whereChipSnap {
			app.composerRev.Get()
			app.overlayRev.Get()
			app.sidebarRev.Get()
			app.timelineRev.Get()
			app.shellRev.Get()
			app.themeRev.Get()
			curTh := app.activeThread()
			m := app.msgs()
			_, isCompact, isUltra := readLayout()
			syncing := app.isActiveHostSyncing()
			running := app.isThreadRunning(curTh)
			starting := app.sessionCreateInFlight
			startingWorktree := !app.worktreeMoveInFlight && starting && app.draftStartingCreatingWorktree
			busyWorktree := app.worktreeMoveInFlight || startingWorktree
			wtDisabled := running || syncing || app.worktreeMoveInFlight || starting
			isFolder := !app.activeProjectIsGit()
			isMainWT, display, full := app.formatWhereChipSegments(curTh, isCompact, isUltra)

			if busyWorktree {
				creating := (app.worktreeMoveInFlight && app.worktreeMoveCreating) || startingWorktree
				branch := strings.TrimSpace(app.worktreeMoveTargetBranch)
				if !app.worktreeMoveInFlight {
					branch = strings.TrimSpace(app.draftStartingWorktreeBranch)
				}
				switch {
				case creating && branch != "":
					display = m.WorktreeChipCreating(branch)
				case creating:
					display = m.WorktreeChipCreatingAuto()
				default:
					display = m.WorktreeChipMoving()
				}
			}

			wtTip := full + " — " + m.BranchToolbarSwitchWorktreeTooltip()
			if isFolder {
				_, _, _, rootPath, _ := app.resolveWorkspaceScope()
				if rootPath == "" {
					rootPath = full
				}
				wtTip = m.WorkspaceFolderChipTooltip(rootPath)
			}
			if syncing {
				wtTip = m.TooltipSyncingBlocked()
			} else if running {
				wtTip = m.ErrSessionBusy()
			} else if busyWorktree {
				wtTip = app.worktreeMoveStatusText()
			} else if starting {
				wtTip = app.composerStartingStatusText(app.effectiveComposerHarness())
			}
			return whereChipSnap{
				isMain:           isMainWT,
				isFolder:         isFolder,
				display:          display,
				full:             full,
				disabled:         wtDisabled,
				tip:              wtTip,
				busyWorktree:     busyWorktree,
				startingWorktree: startingWorktree,
				animate:          app.shouldAnimateThinkingIn(c),
				reduceMotion:     c != nil && c.Preferences().ReduceMotion,
			}
		}

		isDisabled := func() bool { return readChip().disabled }

		trigger := ui.ButtonBase().Key("composer-where-chip").
			Group().
			Role(ui.RoleButton).
			Label(func() string { return readChip().display }).
			Tooltip(func() string { return readChip().tip }).
			KeepFocus().
			Disabled(isDisabled).
			Style(
				s.Height(26),
				s.MinWidth(0),
				s.MaxWidth(func() s.Length {
					cw, isCompact, isUltra := readLayout()
					if cw <= 0 {
						return s.Px(320)
					}
					if isUltra {
						return s.Px(max(float32(96), cw-240))
					}
					if isCompact {
						return s.Px(max(float32(130), cw-270))
					}
					return s.Px(min(float32(340), max(float32(180), cw-340)))
				}),
				s.Padding(func() s.Edges {
					_, isCompact, _ := readLayout()
					if isCompact {
						return s.Pad(0, SpaceTight)
					}
					return s.Pad(0, Space2)
				}),
				s.Gap(Space1),
				s.Radius(RadiusLG),
				s.Align(s.Center),
				transitionInteractiveColors().attr(),
				s.When(func() bool { return !isDisabled() },
					s.Cursor(s.CursorPointer),
					s.Hover(s.Background(s.Palette.SurfaceHover)),
					s.Pressed(s.Background(s.Palette.SurfaceHover)),
				),
				s.When(open, s.Background(s.Palette.SurfaceHover)),
				s.When(func() bool { return readChip().busyWorktree }, s.Background(s.Palette.Accent.Alpha(0.12))),
			)

		trigger.Children(func() {
			type whereChipIconKey struct {
				busy             bool
				startingWorktree bool
				animate          bool
				reduceMotion     bool
				themeRev         uint64
			}
			ui.DynamicOn(func() whereChipIconKey {
				st := readChip()
				return whereChipIconKey{
					busy:             st.busyWorktree,
					startingWorktree: st.startingWorktree,
					animate:          st.animate,
					reduceMotion:     st.reduceMotion,
					themeRev:         app.themeRev.Get(),
				}
			}, func(k whereChipIconKey) {
				if k.startingWorktree {
					renderWorkingMascotLoaderBox(
						"composer-where-chip-mascot",
						mascotStartingChipSize,
						s.Palette.Accent,
						app.worktreeMoveStatusText(),
						k.animate,
						k.reduceMotion,
					)
					return
				}
				if k.busy {
					renderInlineSpinnerBox(
						"composer-where-chip-spinner",
						14,
						s.Palette.Accent,
						s.Palette.TextMuted,
						app.worktreeMoveStatusText(),
						k.animate,
						k.reduceMotion,
					)
					return
				}
				ui.Icon(func() *ui.SVG {
					st := readChip()
					if st.isFolder {
						return iconFolder
					}
					return worktreeIcon(st.isMain)
				}).
					Style(
						s.Width(14),
						s.Height(14),
						s.NoShrink(true),
						s.TextColor(func() s.Color {
							st := readChip()
							if !st.disabled {
								if !st.isMain {
									return s.Palette.Accent
								}
								if open.Get() {
									return s.Palette.Text
								}
							}
							return s.Palette.TextMuted
						}),
						s.When(func() bool {
							st := readChip()
							return !st.disabled && st.isMain
						}, s.GroupHover(s.TextColor(s.Palette.Text))),
					)
			})
			ui.Text(func() string { return readChip().display }).
				Style(
					s.FontSize(12),
					s.SingleLine(true),
					s.MinWidth(0),
					s.TextColor(func() s.Color {
						st := readChip()
						if st.busyWorktree {
							return s.Palette.Accent
						}
						if !st.disabled && open.Get() {
							return s.Palette.Text
						}
						return s.Palette.TextMuted
					}),
					s.When(func() bool { return !isDisabled() }, s.GroupHover(s.TextColor(s.Palette.Text))),
				).TruncateMiddle()
			ui.Text("▾").Style(s.FontSize(10), s.SingleLine(true), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
		})

		trigger.OnClick(func() {
			curTh := app.activeThread()
			if !app.isThreadRunning(curTh) && !app.isActiveHostSyncing() && !app.worktreeMoveInFlight && !app.sessionCreateInFlight {
				_ = app.vim.Registry().Execute(actionSelectWorktree, nil)
			}
		})

		// Quiet shared-worktree collision indicator next to the place chip.
		ui.Show(func() bool {
			app.composerRev.Get()
			app.sidebarRev.Get()
			app.shellRev.Get()
			if !app.activeProjectIsGit() {
				return false
			}
			curTh := app.activeThread()
			return curTh != nil && curTh.SharedWorktreeCount > 1
		}, func() {
			warnLabelFn := func() string {
				app.composerRev.Get()
				app.sidebarRev.Get()
				app.overlayRev.Get()
				app.shellRev.Get()
				app.themeRev.Get()
				curTh := app.activeThread()
				if curTh == nil {
					return "⚠"
				}
				return "⚠ " + app.msgs().BranchToolbarSharedWorktreeWarning(curTh.SharedWorktreeCount)
			}
			warnTextFn := func() string {
				_, isCompact, _ := readLayout()
				if isCompact {
					return "⚠"
				}
				return warnLabelFn()
			}
			warnTipFn := func() string {
				app.composerRev.Get()
				app.sidebarRev.Get()
				app.overlayRev.Get()
				app.shellRev.Get()
				app.themeRev.Get()
				curTh := app.activeThread()
				m := app.msgs()
				if app.isActiveHostSyncing() {
					return m.TooltipSyncingBlocked()
				}
				if app.isThreadRunning(curTh) {
					return m.ErrSessionBusy()
				}
				return m.BranchToolbarSharedWorktreeTooltip(app.sharedWorktreeThreadTitles(curTh))
			}

			warnBtn := ui.ButtonBase().Key("shared-worktree-warning").
				Role(ui.RoleButton).
				Label(warnLabelFn).
				Tooltip(warnTipFn).
				KeepFocus().
				Disabled(isDisabled).
				Style(
					s.Height(24),
					s.Padding(0, SpaceTight),
					s.Radius(RadiusSM),
					s.BorderWidth(1),
					s.Align(s.Center),
					s.Dynamic(func() s.Attr {
						app.themeRev.Get()
						curSpec := app.currentTheme()
						return s.Of(
							s.Background(curSpec.BadgeWarning.Alpha(0.14)),
							s.BorderColor(curSpec.BadgeWarning.Alpha(0.65)),
						)
					}),
					s.When(func() bool { return !isDisabled() },
						s.Cursor(s.CursorPointer),
						s.Hover(s.Background(s.Palette.SurfaceHover)),
						s.Pressed(s.Background(s.Palette.SurfaceHover)),
					),
				)
			warnBtn.Children(func() {
				ui.Text(warnTextFn).Style(s.FontSize(11), s.FontWeight(s.Bold), s.SingleLine(true), s.TextColor(s.Palette.Text))
			})
			warnBtn.OnClick(func() {
				curTh := app.activeThread()
				if !app.isThreadRunning(curTh) && !app.isActiveHostSyncing() && !app.worktreeMoveInFlight && !app.sessionCreateInFlight {
					_ = app.vim.Registry().Execute(actionSelectWorktree, nil)
				}
			})
		})

		onSignalFall(open, func() {
			if app.worktreeMoveInFlight {
				open.Set(true)
				return
			}
			app.whereSubmenu = ""
			app.resetWhereCreateState()
			ensureString(&app.whereBranchQuery).Set("")
			app.whereProjectQuery = ""
			ensureString(&app.whereProjectQuerySig).Set("")
			app.whereSearchWasFocused = false
			app.whereSearchFocusPending = false
			app.resetWhereKeyboardState()
			app.worktreeSwitcherErr = ""
			app.worktreeMoveTargetRowKey = ""
			if !app.isComposerInputBlocked() && (app.vim.Mode() == vim.ModeOverlay || app.vim.Context() == vim.CtxOverlay) {
				app.returnFocusFromComposerPopover()
			}
			app.notifyOverlay()
			app.notifyComposer()
			app.notifyVim()
		})

		ui.PopoverBase(trigger, open, func(panel ui.Element) {
			panel.Key("composer-where-popover").
				Label(func() string {
					app.overlayRev.Get()
					app.shellRev.Get()
					app.sidebarRev.Get()
					app.themeRev.Get()
					if !app.activeProjectIsGit() {
						return app.msgs().WorkspaceFolderMenuTitle()
					}
					return app.msgs().WorktreeSwitcherTitle()
				}).
				Style(
					transitionPopover().attr(),
					s.Radius(RadiusXL),
					s.BorderWidth(1),
					s.Dynamic(func() s.Attr {
						app.themeRev.Get()
						curSpec := app.currentTheme()
						return s.Of(
							s.Background(curSpec.Tokens.PopoverBg),
							s.BorderColor(curSpec.Tokens.HairlineBorder),
							s.Shadow(s.BoxShadow{X: 0, Y: 10, Blur: 28, Spread: 0, Color: curSpec.Tokens.ModalShadow}),
						)
					}),
				)

			panel.OverlayShortcut(0, ui.KeyEscape, func() {
				if app.worktreeMoveInFlight {
					return
				}
				if app.whereSubmenu == "create" {
					app.exitWhereCreateSubmenu()
					return
				}
				if app.whereArmedCreateKey != "" {
					app.setWhereArmed("")
					return
				}
				app.closeWherePopover()
			})

			ui.DynamicOn(func() int {
				app.overlayRev.Get()
				app.shellRev.Get()
				app.sidebarRev.Get()
				if !app.activeProjectIsGit() {
					return 2
				}
				if app.whereSubmenu == "create" {
					return 1
				}
				return 0
			}, func(mode int) {
				switch mode {
				case 2:
					app.renderWhereFolderMenu()
				case 1:
					app.renderWhereCreateSubmenu()
				default:
					app.renderWhereRootMenu()
				}
			})
		}, ui.Placement{Side: ui.SideTop, Align: s.Start, Offset: SpaceTight, EdgeMargin: Space2})
	})
}

// clampedPopoverWidth computes an explicit pixel width clamped to the current
// window width instead of combining Width(...) with MaxWidthPercent(...) on a
// shrink-wrapped PopoverBase panel child (which leaves a right-side gap).
func clampedPopoverWidth(ideal float32) float32 {
	c := ui.Current()
	popW := ideal
	if winW := c.Size().Get().Width; winW > 0 {
		maxW := max(float32(220), winW-2*Space3)
		if popW > maxW {
			popW = maxW
		}
	}
	return popW
}

const whereListMaxH float32 = 232

func (app *App) renderWhereRowItem(_ ThemeSpec, r whereRow, rows []whereRow, itemRadius float32, busy bool) {
	m := app.msgs()
	hlSig := ensureString(&app.whereHighlightSig)
	armedSig := ensureString(&app.whereArmedSig)
	isArmedFn := func() bool {
		a := armedSig.Get()
		if a == "" {
			a = app.whereArmedCreateKey
		}
		return a != "" && whereRowIndex(rows, a) >= 0 && a == r.Key
	}
	isHighlightedFn := func() bool {
		hl := hlSig.Get()
		if hl == "" {
			hl = app.whereHighlightKey
		}
		if whereRowIndex(rows, hl) < 0 {
			hl = whereDefaultHighlight(rows)
		}
		return hl == r.Key
	}

	row := ui.Row().Key("where-item-"+r.Key).
		Label(r.Label).
		Disabled(busy).
		Focusable().
		KeepFocus().
		Style(
			s.Width(s.Fill),
			s.Height(popoverListRowH),
			s.Padding(0, Space2),
			s.Gap(Space2),
			s.Radius(itemRadius),
			s.Align(s.Center),
			transitionInteractiveColors().attr(),
			s.Dynamic(func() s.Attr {
				app.themeRev.Get()
				curSpec := app.currentTheme()
				armed := isArmedFn()
				highlighted := isHighlightedFn()
				switch {
				case armed:
					return s.Of(s.Background(curSpec.Tokens.MenuSelectedBg), s.BorderWidth(1), s.BorderColor(s.Palette.Accent))
				case highlighted:
					return s.Of(s.Background(curSpec.Tokens.MenuSelectedBg), s.BorderWidth(1), s.BorderColor(curSpec.Transparent))
				default:
					if !busy {
						return s.Of(
							s.BorderWidth(1),
							s.BorderColor(curSpec.Transparent),
							s.Hover(s.Background(curSpec.Tokens.MenuSelectedBg)),
							s.Pressed(s.Background(curSpec.Tokens.MenuSelectedBg)),
						)
					}
					return s.Of(s.BorderWidth(1), s.BorderColor(curSpec.Transparent))
				}
			}),
		)
	if r.Kind == whereRowCreate {
		row.Role(ui.RoleButton)
	} else {
		row.Role(ui.RoleOption).Checked(r.Entry.IsCurrent)
	}
	if !busy {
		row.Style(s.Cursor(s.CursorPointer))
	}
	row.OnHover(func(in bool) {
		if in && !app.worktreeMoveInFlight && !app.sessionCreateInFlight && app.whereArmedCreateKey == "" && app.whereHighlightKey != r.Key {
			app.setWhereHighlight(r.Key)
		}
	})
	row.OnClick(func() {
		if !app.worktreeMoveInFlight && !app.sessionCreateInFlight {
			app.activateWhereRow(r, false)
		}
	})
	row.Children(func() {
		slotCol := s.Palette.TextMuted
		if r.Entry.IsCurrent {
			slotCol = s.Palette.Accent
		}
		// Fixed 16px leading slot: spinner for active moving row, ✓ for the current worktree,
		// otherwise the row's single-meaning icon (folder-git-2 / git-fork / git-branch / +).
		c := ui.Current()
		isMovingThisRow := busy && app.worktreeMoveInFlight && app.worktreeMoveTargetRowKey == r.Key
		ui.Box().Style(s.Width(16), s.Height(16), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			switch {
			case isMovingThisRow:
				renderInlineSpinnerBox(
					"where-row-spinner-"+r.Key,
					14,
					s.Palette.Accent,
					s.Palette.TextMuted,
					app.worktreeMoveStatusText(),
					app.shouldAnimateThinkingIn(c),
					c != nil && c.Preferences().ReduceMotion,
				)
			case r.Kind == whereRowCreate:
				ui.Text("+").Style(s.FontSize(14), s.SingleLine(true), s.TextColor(s.Palette.Accent))
			case r.Entry.IsCurrent:
				ui.Text("✓").Style(s.FontSize(12), s.FontWeight(s.Bold), s.SingleLine(true), s.TextColor(s.Palette.Accent))
			case r.Kind == whereRowBranch:
				ui.Icon(iconGitBranch).Style(s.Width(14), s.Height(14), s.TextColor(slotCol))
			default:
				ui.Icon(worktreeIcon(r.Entry.IsMainWT)).Style(s.Width(14), s.Height(14), s.TextColor(slotCol))
			}
		})
		ui.Text(r.Label).
			Style(s.FontSize(12), s.SingleLine(true), s.MinWidth(0), s.Grow(1), s.TextColor(s.Palette.Text)).TruncateMiddle()

		ui.Show(isArmedFn, func() {
			ui.Text(m.WhereCreateArmedHint()).Key("where-armed-hint-"+r.Key).
				Style(s.FontSize(11), s.SingleLine(true), s.NoShrink(true), s.TextColor(s.Palette.Accent))
		}, func() {
			switch r.Kind {
			case whereRowCreate:
				if strings.TrimSpace(r.CreateBranch) == "" && !busy {
					ui.Text("›").Style(s.FontSize(12), s.SingleLine(true), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
				}
			case whereRowBranch:
				ui.Text(m.WhereBranchNewTag()).Style(s.FontSize(11), s.SingleLine(true), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
			case whereRowWorktree:
				if r.Entry.SharedCount > 1 {
					ui.Text(m.WorktreeSharedCount(r.Entry.SharedCount)).
						Style(s.FontSize(11), s.FontFeatures("tnum"), s.SingleLine(true), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
				}
				trailing := r.Entry.Secondary
				if trailing == "" && r.Entry.IsDefault {
					trailing = m.WhereBranchDefault()
				}
				if trailing != "" {
					ui.Text(trailing).
						Style(s.FontSize(11), s.SingleLine(true), s.MinWidth(0), s.MaxWidth(110), s.TextColor(s.Palette.TextMuted)).TruncateMiddle()
				}
			}
		})
	})
}

func (app *App) renderWhereRootMenu() {
	padV, padH := EvenInset(Space2)
	itemRadius := NestedRadius(RadiusXL, Space2)
	querySig := ensureString(&app.whereBranchQuery)

	busyFn := func() bool {
		app.overlayRev.Get()
		app.composerRev.Get()
		return app.worktreeMoveInFlight || app.sessionCreateInFlight
	}

	computeLiveRows := func(rawQuery string) (rows []whereRow, branchGroupStart int) {
		worktrees, branches := app.buildWhereBranchEntries(app.activeThread())
		return app.buildWhereRows(worktrees, branches, rawQuery)
	}

	splitWhereRows := func(rows []whereRow, branchGroupStart int) (listRows []whereRow, createRow *whereRow, listRightPad float32) {
		listRows = rows
		if n := len(rows); n > 0 && rows[n-1].Kind == whereRowCreate {
			listRows = rows[:n-1]
			cr := rows[n-1]
			createRow = &cr
		}
		listCount := len(listRows)
		if branchGroupStart >= 0 {
			listCount++
		}
		overflow := fixedListOverflows(listCount, popoverListRowH, popoverListGap, whereListMaxH)
		return listRows, createRow, popoverListRightInset(overflow)
	}

	handleRootKey := func(key ui.Key) {
		busy := app.worktreeMoveInFlight || app.sessionCreateInFlight
		if busy {
			return
		}
		rows, _ := computeLiveRows(querySig.Peek())
		if whereRowIndex(rows, app.whereHighlightKey) < 0 {
			app.whereHighlightKey = whereDefaultHighlight(rows)
		}
		app.handleWhereKey(key, rows, busy)
	}

	rootCol := ui.Column().Key("composer-where-root").
		Style(
			s.Width(func() s.Length { return s.Px(clampedPopoverWidth(308)) }),
			s.Padding(padV, padH),
			s.Gap(SpaceTight),
		)

	rootCol.OverlayShortcut(0, ui.KeyDown, func() { handleRootKey(ui.KeyDown) })
	rootCol.OverlayShortcut(0, ui.KeyUp, func() { handleRootKey(ui.KeyUp) })
	rootCol.OverlayShortcut(0, ui.KeyEnter, func() { handleRootKey(ui.KeyEnter) })

	rootCol.Children(func() {
		ui.Row().Key("where-title-row").
			Style(s.Width(s.Fill), s.Padding(SpaceHair, Space1, 0, Space1), s.Align(s.Center)).
			Children(func() {
				ui.Text(func() string {
					app.overlayRev.Get()
					app.shellRev.Get()
					app.themeRev.Get()
					return app.msgs().WorktreeSwitcherTitle()
				}).Style(s.FontSize(11), s.FontWeight(600), s.SingleLine(true), s.TextColor(s.Palette.TextMuted))
			})

		// Persistent search field: 12px, 28px tall, left inset Space2 so the caret lines
		// up with the 16px icon slot of the rows below. Mounted outside the dynamic list
		// so typing never resets focus.
		searchLabelFn := func() string {
			app.overlayRev.Get()
			app.shellRev.Get()
			app.themeRev.Get()
			return app.msgs().WhereBranchSearch()
		}
		searchInp := ui.TextInput(querySig).
			Placeholder(searchLabelFn).
			ReadOnly(busyFn).
			OnTextKey(func(k ui.TextKey) bool {
				if k.Mods != 0 {
					return false
				}
				switch k.Key {
				case ui.KeyEnter, ui.KeyEscape, ui.KeyUp, ui.KeyDown:
					busy := app.worktreeMoveInFlight || app.sessionCreateInFlight
					liveText := k.Text()
					if k.Key == ui.KeyEnter && liveText != querySig.Peek() {
						// Enter before the frame caught up with typing: sync query
						// against the live text so the action matches what is shown.
						querySig.Set(liveText)
					}
					rows, _ := computeLiveRows(liveText)
					if whereRowIndex(rows, app.whereHighlightKey) < 0 {
						app.whereHighlightKey = whereDefaultHighlight(rows)
					}
					return app.handleWhereKey(k.Key, rows, busy)
				}
				return false
			})
		searchEl := searchInp.Key("where-branch-search").
			Ref(&app.whereBranchSearchHandle).
			Label(searchLabelFn).
			Style(s.Width(s.Fill), s.FontSize(12), s.Height(28), s.Padding(0, Space2)).
			OnFocus(func(focused bool) {
				app.whereSearchWasFocused = focused
				if focused {
					app.vim.SetMode(vim.ModeInsert)
					app.vim.SetContext(vim.CtxOverlay)
					app.notifyVim()
				}
			}).
			OnPressInside(func() {
				app.vim.SetMode(vim.ModeInsert)
				app.vim.SetContext(vim.CtxOverlay)
				app.notifyVim()
			}).
			OnChange(func() {
				app.worktreeSwitcherErr = ""
				// Any typing disarms a pending create and re-targets the highlight.
				app.setWhereArmed("")
				app.setWhereHighlight("")
				app.notifyOverlay()
			})

		if app.whereSearchFocusPending {
			app.whereSearchFocusPending = false
			searchEl.AutoFocus()
		}
		ui.Watch(func() uint64 {
			return app.overlayRev.Get()
		}, func(_, _ uint64) {
			if app.whereSearchFocusPending {
				app.whereSearchFocusPending = false
				app.whereBranchSearchHandle.Focus()
			}
		})

		ui.ScrollView().Key("where-branch-scroll").
			ScrollbarStyle(popoverScrollbarStyle(nil)).
			Style(s.Width(s.Fill), s.MaxHeight(whereListMaxH)).
			Children(func() {
				ui.Dynamic(func() {
					app.overlayRev.Get()
					app.composerRev.Get()
					app.sidebarRev.Get()
					app.themeRev.Get()
					query := strings.TrimSpace(querySig.Get())
					curSpec := app.currentTheme()
					m := app.msgs()
					busy := app.worktreeMoveInFlight || app.sessionCreateInFlight

					rows, branchGroupStart := computeLiveRows(query)
					listRows, createRow, listRightPad := splitWhereRows(rows, branchGroupStart)

					ui.Column().
						Style(s.Width(s.Fill), s.Padding(0, listRightPad, 0, 0), s.Gap(popoverListGap)).
						Children(func() {
							if len(listRows) == 0 && createRow == nil {
								ui.Column().Style(s.Width(s.Fill), s.Padding(Space3, Space2), s.Gap(SpaceHair), s.Align(s.Center)).Children(func() {
									ui.Text(m.WhereBranchNone()).Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
									ui.Text(m.WhereBranchNoneHint()).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
								})
								return
							}
							for i, r := range listRows {
								if i == branchGroupStart {
									ui.Row().Key("where-group-from-branch").
										Style(s.Width(s.Fill), s.Height(popoverListRowH), s.Padding(0, Space2), s.Align(s.End)).
										Children(func() {
											ui.Text(m.WhereGroupFromBranch()).
												Style(s.FontSize(11), s.SingleLine(true), s.Padding(0, 0, SpaceTight, 0), s.TextColor(s.Palette.TextMuted))
										})
								}
								app.renderWhereRowItem(curSpec, r, rows, itemRadius, busy)
							}
						})
				})
			})

		ui.Show(busyFn, func() {
			c := ui.Current()
			statusTextFn := func() string {
				app.overlayRev.Get()
				app.composerRev.Get()
				app.themeRev.Get()
				return app.worktreeMoveStatusText()
			}
			ui.Row().Key("where-moving-status").
				Role(ui.RoleStatus).
				Label(statusTextFn).
				Style(
					s.Width(s.Fill),
					s.Padding(SpaceTight, Space2),
					s.Gap(SpaceTight),
					s.Align(s.Center),
					s.Background(s.Palette.Accent.Alpha(0.14)),
					s.Radius(itemRadius),
					transitionInlineBanner().attr(),
				).
				Children(func() {
					renderInlineSpinnerBox(
						"where-moving-spinner",
						14,
						s.Palette.Accent,
						s.Palette.TextMuted,
						app.worktreeMoveStatusText(),
						app.shouldAnimateThinkingIn(c),
						c != nil && c.Preferences().ReduceMotion,
					)
					ui.Text(statusTextFn).
						Style(s.FontSize(11), s.FontWeight(s.Bold), s.SingleLine(true), s.MinWidth(0), s.Grow(1), s.TextColor(s.Palette.Accent)).
						TruncateMiddle()
				})
		})

		ui.Show(func() bool {
			app.overlayRev.Get()
			return app.worktreeSwitcherErr != ""
		}, func() {
			ui.Row().Key("where-popover-error").
				Role(ui.RoleAlert).
				Style(
					s.Width(s.Fill),
					s.Padding(SpaceTight, Space2),
					s.Gap(SpaceTight),
					s.Align(s.Center),
					s.BorderWidth(1),
					s.Radius(itemRadius),
					transitionInlineBanner().attr(),
					s.Dynamic(func() s.Attr {
						app.themeRev.Get()
						curSpec := app.currentTheme()
						return s.Of(
							s.Background(curSpec.BadgeDeletion.Alpha(0.10)),
							s.BorderColor(curSpec.BadgeDeletion.Alpha(0.75)),
						)
					}),
				).
				Children(func() {
					ui.Text(func() string {
						app.overlayRev.Get()
						return "⚠ " + app.worktreeSwitcherErr
					}).Style(
						s.FontSize(11),
						s.TextColor(func() s.Color {
							app.themeRev.Get()
							return app.currentTheme().BadgeDeletion
						}),
						s.Grow(1),
						s.MinWidth(0),
					)
				})
		})

		ui.Dynamic(func() {
			app.overlayRev.Get()
			app.composerRev.Get()
			app.sidebarRev.Get()
			app.themeRev.Get()
			query := strings.TrimSpace(querySig.Get())
			curSpec := app.currentTheme()
			busy := app.worktreeMoveInFlight || app.sessionCreateInFlight

			rows, branchGroupStart := computeLiveRows(query)
			_, createRow, listRightPad := splitWhereRows(rows, branchGroupStart)
			if createRow == nil {
				return
			}

			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(curSpec.Tokens.HairlineBorder))
			ui.Column().Style(s.Width(s.Fill), s.Padding(0, listRightPad, 0, 0)).Children(func() {
				app.renderWhereRowItem(curSpec, *createRow, rows, itemRadius, busy)
			})
		})
	})
}

func (app *App) renderWhereCreateSubmenu() {
	padV, padH := EvenInset(Space2)
	itemRadius := NestedRadius(RadiusXL, Space2)
	draftSig := ensureString(&app.whereCreateBranchDraft)

	busyFn := func() bool {
		app.overlayRev.Get()
		app.composerRev.Get()
		return app.worktreeMoveInFlight || app.sessionCreateInFlight
	}

	ui.Column().Key("composer-where-create").
		Style(
			s.Width(func() s.Length { return s.Px(clampedPopoverWidth(308)) }),
			s.Padding(padV, padH),
			s.Gap(Space2),
		).
		Children(func() {
			ui.Row().Key("where-create-header").
				Style(s.Width(s.Fill), s.Gap(SpaceTight), s.Align(s.Center)).
				Children(func() {
					backLabelFn := func() string {
						app.overlayRev.Get()
						app.shellRev.Get()
						app.themeRev.Get()
						return app.msgs().WhereBack()
					}
					backBtn := ui.ButtonBase().Key("where-create-back").
						Role(ui.RoleButton).
						Label(backLabelFn).
						KeepFocus().
						Disabled(busyFn).
						Style(
							s.Height(24),
							s.Padding(0, SpaceTight),
							s.Radius(itemRadius),
							s.Align(s.Center),
							transitionInteractiveColors().attr(),
							s.When(func() bool { return !busyFn() },
								s.Cursor(s.CursorPointer),
								s.Hover(s.Background(s.Palette.SurfaceHover)),
								s.Pressed(s.Background(s.Palette.SurfaceHover)),
							),
						)
					backBtn.Children(func() {
						ui.Text(func() string {
							app.overlayRev.Get()
							app.shellRev.Get()
							app.themeRev.Get()
							return "← " + app.msgs().WhereBack()
						}).Style(s.FontSize(11), s.SingleLine(true), s.TextColor(s.Palette.TextMuted))
					})
					backBtn.OnClick(func() {
						if !app.worktreeMoveInFlight && !app.sessionCreateInFlight {
							app.exitWhereCreateSubmenu()
						}
					})
					ui.Text(func() string {
						app.overlayRev.Get()
						app.shellRev.Get()
						app.themeRev.Get()
						return app.msgs().WhereCreateTitle()
					}).Style(s.FontSize(12), s.FontWeight(600), s.SingleLine(true), s.MinWidth(0), s.Grow(1), s.TextColor(s.Palette.Text)).TruncateMiddle()
				})

			ui.Text(func() string {
				app.overlayRev.Get()
				app.composerRev.Get()
				app.sidebarRev.Get()
				app.shellRev.Get()
				app.themeRev.Get()
				baseBranch := ""
				if curTh := app.activeThread(); curTh != nil {
					baseBranch = strings.TrimSpace(app.resolveMergeTargetBranch(curTh))
				} else if pg := app.activeProject(); pg != nil {
					baseBranch = strings.TrimSpace(pg.DefaultBranch)
				}
				if baseBranch == "" {
					baseBranch = "main"
				}
				return app.msgs().WhereCreateBaseHint(baseBranch)
			}).Key("where-create-base-hint").
				Style(s.FontSize(11), s.SingleLine(true), s.Width(s.Fill), s.Padding(0, Space1), s.TextColor(s.Palette.TextMuted)).TruncateMiddle()

			placeholderFn := func() string {
				app.overlayRev.Get()
				app.shellRev.Get()
				app.themeRev.Get()
				return app.msgs().WorktreeNewBranchPlaceholder()
			}
			nameInp := ui.TextInput(draftSig).
				Placeholder(placeholderFn).
				ReadOnly(busyFn).
				OnTextKey(func(k ui.TextKey) bool {
					if k.Mods != 0 {
						return false
					}
					switch k.Key {
					case ui.KeyEnter:
						draftSig.Set(k.Text())
						app.submitWhereCreateSubmenu(k.Text())
						return true
					case ui.KeyEscape:
						if !app.worktreeMoveInFlight && !app.sessionCreateInFlight {
							app.exitWhereCreateSubmenu()
						}
						return true
					}
					return false
				})
			nameEl := nameInp.Key("where-create-branch-input").
				Ref(&app.whereCreateInputHandle).
				Label(placeholderFn).
				Style(s.Width(s.Fill), s.FontSize(12), s.Height(28), s.Padding(0, Space2)).
				OnFocus(func(focused bool) {
					app.whereCreateWasFocused = focused
					if focused {
						app.vim.SetMode(vim.ModeInsert)
						app.vim.SetContext(vim.CtxOverlay)
						app.notifyVim()
					}
				}).
				OnPressInside(func() {
					app.vim.SetMode(vim.ModeInsert)
					app.vim.SetContext(vim.CtxOverlay)
					app.notifyVim()
				}).
				OnChange(func() {
					if app.worktreeSwitcherErr != "" {
						app.worktreeSwitcherErr = ""
						app.notifyOverlay()
					}
				})

			if app.whereCreateFocusPending {
				app.whereCreateFocusPending = false
				nameEl.AutoFocus()
			}
			ui.Watch(func() uint64 {
				return app.overlayRev.Get()
			}, func(_, _ uint64) {
				if app.whereCreateFocusPending {
					app.whereCreateFocusPending = false
					app.whereCreateInputHandle.Focus()
				}
			})

			ui.Show(busyFn, func() {
				c := ui.Current()
				statusTextFn := func() string {
					app.overlayRev.Get()
					app.composerRev.Get()
					app.themeRev.Get()
					return app.worktreeMoveStatusText()
				}
				ui.Row().Key("where-moving-status").
					Role(ui.RoleStatus).
					Label(statusTextFn).
					Style(
						s.Width(s.Fill),
						s.Padding(SpaceTight, Space2),
						s.Gap(SpaceTight),
						s.Align(s.Center),
						s.Background(s.Palette.Accent.Alpha(0.14)),
						s.Radius(itemRadius),
						transitionInlineBanner().attr(),
					).
					Children(func() {
						renderInlineSpinnerBox(
							"where-moving-spinner",
							14,
							s.Palette.Accent,
							s.Palette.TextMuted,
							app.worktreeMoveStatusText(),
							app.shouldAnimateThinkingIn(c),
							c != nil && c.Preferences().ReduceMotion,
						)
						ui.Text(statusTextFn).
							Style(s.FontSize(11), s.FontWeight(s.Bold), s.SingleLine(true), s.MinWidth(0), s.Grow(1), s.TextColor(s.Palette.Accent)).
							TruncateMiddle()
					})
			})

			ui.Show(func() bool {
				app.overlayRev.Get()
				return app.worktreeSwitcherErr != ""
			}, func() {
				ui.Row().Key("where-popover-error").
					Role(ui.RoleAlert).
					Style(
						s.Width(s.Fill),
						s.Padding(SpaceTight, Space2),
						s.Gap(SpaceTight),
						s.Align(s.Center),
						s.BorderWidth(1),
						s.Radius(itemRadius),
						transitionInlineBanner().attr(),
						s.Dynamic(func() s.Attr {
							app.themeRev.Get()
							curSpec := app.currentTheme()
							return s.Of(
								s.Background(curSpec.BadgeDeletion.Alpha(0.10)),
								s.BorderColor(curSpec.BadgeDeletion.Alpha(0.75)),
							)
						}),
					).
					Children(func() {
						ui.Text(func() string {
							app.overlayRev.Get()
							return "⚠ " + app.worktreeSwitcherErr
						}).Style(
							s.FontSize(11),
							s.TextColor(func() s.Color {
								app.themeRev.Get()
								return app.currentTheme().BadgeDeletion
							}),
							s.Grow(1),
							s.MinWidth(0),
						)
					})
			})

			ui.Row().Key("where-create-actions").
				Style(s.Width(s.Fill), s.Gap(Space2), s.Align(s.Center)).
				Children(func() {
					ui.Spacer()
					ui.Button(func() string {
						app.overlayRev.Get()
						app.shellRev.Get()
						app.themeRev.Get()
						return app.msgs().WhereBack()
					}).Key("where-create-cancel").
						KeepFocus().
						Disabled(busyFn).
						Style(s.Padding(Space1, SpaceSnug)).
						OnClick(func() {
							if !app.worktreeMoveInFlight && !app.sessionCreateInFlight {
								app.exitWhereCreateSubmenu()
							}
						})
					ui.PrimaryButton(func() string {
						app.overlayRev.Get()
						app.composerRev.Get()
						app.shellRev.Get()
						app.themeRev.Get()
						if busyFn() {
							return app.msgs().WorktreeCreatingBtn()
						}
						return app.msgs().WorktreeNewCreateBtn()
					}).Key("where-create-submit").
						KeepFocus().
						Disabled(busyFn).
						Style(s.Padding(Space1, Space3)).
						OnClick(func() {
							if !app.worktreeMoveInFlight && !app.sessionCreateInFlight {
								app.submitWhereCreateSubmenu(draftSig.Peek())
							}
						})
				})
		})
}

func (app *App) renderWhereFolderMenu() {
	padV, padH := EvenInset(Space2)
	ui.Column().Key("composer-where-folder").
		Style(
			s.Width(func() s.Length { return s.Px(clampedPopoverWidth(308)) }),
			s.Padding(padV, padH),
			s.Gap(Space2),
		).
		Children(func() {
			ui.Dynamic(func() {
				app.overlayRev.Get()
				app.shellRev.Get()
				app.sidebarRev.Get()
				app.officeRev.Get()
				app.themeRev.Get()
				m := app.msgs()
				pg := app.activeProject()
				_, _, _, rootPath, isLocal := app.resolveWorkspaceScope()

				ui.Column().Style(s.Width(s.Fill), s.Gap(SpaceHair)).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(Space1)).Children(func() {
						ui.Text(m.WorkspaceFolderMenuTitle()).Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
						kindLabel := m.WorkspaceKindFolder()
						if pg != nil && pg.IsGit() {
							kindLabel = m.WorkspaceKindGit()
						}
						ui.Text(kindLabel).Style(
							s.FontSize(10.5),
							s.FontWeight(s.Medium),
							s.TextColor(s.Palette.Accent),
							s.Background(s.Palette.Accent.Alpha(0.14)),
							s.Padding(1, 6),
							s.Radius(RadiusSM),
						)
					})
					ui.Text(m.WorkspaceFolderMenuHint()).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				})
				if rootPath != "" {
					ui.Text(rootPath).
						Style(s.Font("monospace"), s.FontSize(11), s.SingleLine(true), s.TextColor(s.Palette.TextMuted)).
						TruncateMiddle().
						Tooltip(rootPath)
				}
				if isLocal && rootPath != "" {
					ui.Row().Style(s.Width(s.Fill), s.Gap(Space1), s.Wrap(true)).Children(func() {
						ui.Button(m.MarkdownLinkRevealInFolder()).Key("where-folder-reveal").
							KeepFocus().
							Style(s.Padding(Space1, Space2)).
							OnClick(func() {
								app.closeWherePopover()
								if err := app.revealPathInFileManager(rootPath); err != nil {
									app.showToastError(m.MarkdownLinkSystemOpenFailed(rootPath, err.Error()))
								}
							})
						ui.Button(m.MarkdownLinkOpenSystemApp()).Key("where-folder-open").
							KeepFocus().
							Style(s.Padding(Space1, Space2)).
							OnClick(func() {
								app.closeWherePopover()
								if err := app.openPathWithSystemApp(rootPath); err != nil {
									app.showToastError(m.MarkdownLinkSystemOpenFailed(rootPath, err.Error()))
								}
							})
					})
				}
			})
		})
}
