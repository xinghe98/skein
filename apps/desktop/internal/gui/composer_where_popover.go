package gui

import (
	"context"
	"strings"
	"time"
	"unicode"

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

func (app *App) resetWhereKeyboardState() {
	app.whereArmedCreateKey = ""
	app.whereHighlightKey = ""
}

func (app *App) resetWhereCreateState() {
	app.whereCreateBranchDraft = ""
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

func (app *App) openWhereCreateSubmenu(initial string) {
	app.whereSubmenu = "create"
	app.whereCreateBranchDraft = strings.TrimSpace(initial)
	app.whereCreateFocusPending = true
	app.whereCreateWasFocused = false
	app.whereArmedCreateKey = ""
	app.worktreeSwitcherErr = ""
}

func (app *App) exitWhereCreateSubmenu() {
	app.whereSubmenu = ""
	app.resetWhereCreateState()
	app.worktreeSwitcherErr = ""
	app.whereSearchFocusPending = true
}

func (app *App) submitWhereCreateSubmenu(raw string) {
	if app.worktreeMoveInFlight || app.sessionCreateInFlight {
		return
	}
	validBranch, errMsg := app.validateWorktreeBranchName(raw)
	if errMsg != "" {
		app.worktreeSwitcherErr = errMsg
		app.whereCreateFocusPending = true
		return
	}
	app.worktreeSwitcherErr = ""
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
		app.showToast(app.msgs().ComposerStartingSession(string(app.effectiveComposerHarness())), false)
		return
	}
	if th != nil {
		if reason := app.threadControlBlockedReason(th); reason != "" {
			app.showToastError(reason)
			return
		}
	} else if app.isActiveHostSyncing() {
		app.showToastError(app.msgs().TooltipSyncingBlocked())
		return
	}
	if app.wherePopoverOpen {
		app.closeWherePopover()
		return
	}
	app.dismissAllTransientOverlays(true)
	app.wherePopoverOpen = true
	app.whereSubmenu = ""
	app.resetWhereCreateState()
	app.whereBranchQuery = ""
	app.whereProjectQuery = ""
	app.whereSearchWasFocused = false
	app.whereSearchFocusPending = true
	app.resetWhereKeyboardState()
	app.worktreeSwitcherErr = ""
	app.vim.SetMode(vim.ModeOverlay)
	app.vim.SetContext(vim.CtxOverlay)
	if th != nil {
		app.refreshProjectBranchesAsync(th.HostID, th.ProjectID)
	} else if pg != nil {
		app.refreshProjectBranchesAsync(pg.HostID, pg.ID)
	}
}

func (app *App) closeWherePopover() {
	if !app.wherePopoverOpen || app.worktreeMoveInFlight {
		return
	}
	app.wherePopoverOpen = false
	app.whereSubmenu = ""
	app.resetWhereCreateState()
	app.whereBranchQuery = ""
	app.whereProjectQuery = ""
	app.whereSearchWasFocused = false
	app.whereSearchFocusPending = false
	app.resetWhereKeyboardState()
	app.worktreeSwitcherErr = ""
	app.returnFocusFromComposerPopover()
}

func (app *App) refreshProjectBranchesAsync(hostID, projectID string) {
	if app.pool == nil || strings.TrimSpace(projectID) == "" || !app.hasLivePoolHost(hostID) {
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
			return
		}
		if fromKeyboard && app.whereArmedCreateKey != r.Key {
			app.whereArmedCreateKey = r.Key
			app.whereHighlightKey = r.Key
			return
		}
		app.whereArmedCreateKey = ""
		app.moveActiveThreadWorktree("", true, validBranch)
		return
	}
	if r.createsWorktree() && fromKeyboard && app.whereArmedCreateKey != r.Key {
		app.whereArmedCreateKey = r.Key
		app.whereHighlightKey = r.Key
		return
	}
	app.whereArmedCreateKey = ""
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
			app.whereArmedCreateKey = ""
			return true
		}
		if !busy {
			app.closeWherePopover()
		}
		return true
	case ui.KeyDown, ui.KeyUp:
		app.whereArmedCreateKey = ""
		if len(rows) == 0 {
			return true
		}
		if key == ui.KeyDown {
			cur = min(len(rows)-1, cur+1)
		} else {
			cur = max(0, cur-1)
		}
		app.whereHighlightKey = rows[cur].Key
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

func (app *App) renderWhereChipAndPopover(c *ui.Context, spec ThemeSpec, th *threadItem, centerW float32, compact, ultraCompact bool) {
	if th == nil && app.activeProject() == nil {
		return
	}
	t := c.Theme()
	m := app.msgs()
	reg := app.vim.Registry()
	syncing := app.isActiveHostSyncing()
	running := app.isThreadRunning(th)
	starting := app.sessionCreateInFlight
	wtDisabled := running || syncing || app.worktreeMoveInFlight || starting

	isMainWT, display, full := app.formatWhereChipSegments(th, compact, ultraCompact)

	wtTip := full + " — " + m.BranchToolbarSwitchWorktreeTooltip()
	if syncing {
		wtTip = m.TooltipSyncingBlocked()
	} else if running {
		wtTip = m.ErrSessionBusy()
	} else if app.worktreeMoveInFlight {
		wtTip = m.WorktreeMovingStatus()
	} else if starting {
		wtTip = m.ComposerStartingSession(string(app.effectiveComposerHarness()))
	}

	maxChipW := float32(320)
	if centerW > 0 {
		if ultraCompact {
			maxChipW = max(float32(96), centerW-240)
		} else if compact {
			maxChipW = max(float32(130), centerW-270)
		} else {
			maxChipW = min(float32(340), max(float32(180), centerW-340))
		}
	}

	padH := Space2
	if compact {
		padH = SpaceTight
	}

	trigger := ui.ButtonBase(c.Key("composer-where-chip")).
		Role(ui.RoleButton).
		Label(display).
		Tooltip(wtTip).
		KeepFocus().
		Disabled(wtDisabled).
		Height(26).
		MinWidth(0).
		MaxWidth(maxChipW).
		Padding(0, padH).
		Gap(Space1).
		Radius(RadiusLG).
		AlignItems(ui.Center).
		Transition(transitionInteractiveColors())
	if !wtDisabled {
		trigger.Cursor(ui.CursorPointer)
	}
	if app.wherePopoverOpen || (trigger.Hovered() && !wtDisabled) {
		trigger.Background(t.SurfaceHover)
	}

	iconCol := t.TextMuted
	textCol := t.TextMuted
	if !wtDisabled {
		if !isMainWT {
			iconCol = t.Accent
		}
		if app.wherePopoverOpen || trigger.Hovered() {
			textCol = t.Text
			if isMainWT {
				iconCol = t.Text
			}
		}
	}

	trigger.Children(func() {
		ui.Icon(c, worktreeIcon(isMainWT)).Size(14, 14).Shrink(0).TextColor(iconCol)
		ui.Text(c, display).
			FontSize(12).
			SingleLine().
			TruncateMiddle().
			MinWidth(0).
			TextColor(textCol)
		ui.Text(c, "▾").FontSize(10).SingleLine().Shrink(0).TextColor(t.TextMuted)
	})

	if trigger.Clicked() && !wtDisabled {
		_ = reg.Execute(actionSelectWorktree, nil)
	}

	// Quiet shared-worktree collision indicator next to the place chip.
	if th != nil && th.SharedWorktreeCount > 1 {
		warnTip := m.BranchToolbarSharedWorktreeTooltip(app.sharedWorktreeThreadTitles(th))
		if syncing {
			warnTip = m.TooltipSyncingBlocked()
		} else if running {
			warnTip = m.ErrSessionBusy()
		}
		warnFull := m.BranchToolbarSharedWorktreeWarning(th.SharedWorktreeCount)
		warnText := "⚠ " + warnFull
		if compact {
			warnText = "⚠"
		}
		warnBtn := ui.ButtonBase(c.Key("shared-worktree-warning")).
			Role(ui.RoleButton).
			Label("⚠ "+warnFull).
			Tooltip(warnTip).
			KeepFocus().
			Disabled(wtDisabled).
			Height(24).
			Padding(0, SpaceTight).
			Radius(RadiusPill).
			Background(spec.BadgeWarning.Alpha(0.14)).
			Border(1, spec.BadgeWarning.Alpha(0.65)).
			AlignItems(ui.Center)
		if !wtDisabled {
			warnBtn.Cursor(ui.CursorPointer)
		}
		warnBtn.Children(func() {
			ui.Text(c, warnText).FontSize(11).Bold().SingleLine().TextColor(t.Text)
		})
		if warnBtn.Clicked() && !wtDisabled {
			_ = reg.Execute(actionSelectWorktree, nil)
		}
	}

	if !app.wherePopoverOpen {
		return
	}

	disarmedByEsc := false
	pop := ui.PopoverBase(c, trigger, &app.wherePopoverOpen, func(panel ui.Element) {
		panel.Key("composer-where-popover").
			Label(m.WorktreeSwitcherTitle()).
			AttachTo(trigger, ui.AnchorTopStart, ui.AnchorBottomStart).
			Margin(0, 0, SpaceTight, 0).
			AttachEdgeMargin(Space2).
			Background(spec.Tokens.PopoverBg).
			Border(1, spec.Tokens.HairlineBorder).
			Radius(RadiusXL).
			Shadow(0, 10, 28, 0, spec.Tokens.ModalShadow)

		if app.whereSubmenu == "create" && !app.worktreeMoveInFlight && panel.OverlayShortcut(0, ui.KeyEscape) {
			app.exitWhereCreateSubmenu()
			disarmedByEsc = true
		} else if app.whereArmedCreateKey != "" && panel.OverlayShortcut(0, ui.KeyEscape) {
			app.whereArmedCreateKey = ""
			disarmedByEsc = true
		}

		if app.whereSubmenu == "create" {
			app.renderWhereCreateSubmenu(c, spec, th)
		} else {
			app.renderWhereRootMenu(c, panel, spec, th)
		}
	})

	if pop.Valid() {
		pop.Transition(transitionPopover())
	}
	if pop.Dismissed() {
		if app.worktreeMoveInFlight || disarmedByEsc {
			app.wherePopoverOpen = true
		} else {
			app.whereSubmenu = ""
			app.resetWhereCreateState()
			app.whereBranchQuery = ""
			app.whereProjectQuery = ""
			app.whereSearchWasFocused = false
			app.whereSearchFocusPending = false
			app.resetWhereKeyboardState()
			app.worktreeSwitcherErr = ""
			app.returnFocusFromComposerPopover()
		}
	}
}

// clampedPopoverWidth computes an explicit pixel width clamped to the current
// window width instead of combining Width(...) with MaxWidthPercent(...) on a
// shrink-wrapped PopoverBase panel child (which leaves a right-side gap).
func clampedPopoverWidth(c *ui.Context, ideal float32) float32 {
	popW := ideal
	if winW, _ := c.Size(); winW > 0 {
		maxW := max(float32(220), winW-2*Space3)
		if popW > maxW {
			popW = maxW
		}
	}
	return popW
}

const whereListMaxH float32 = 232

func (app *App) renderWhereRootMenu(c *ui.Context, panel ui.Element, spec ThemeSpec, th *threadItem) {
	t := c.Theme()
	m := app.msgs()
	busy := app.worktreeMoveInFlight || app.sessionCreateInFlight
	popW := clampedPopoverWidth(c, 308)
	padV, padH := EvenInset(Space2)
	itemRadius := NestedRadius(RadiusXL, Space2)

	worktrees, branches := app.buildWhereBranchEntries(th)
	query := strings.TrimSpace(app.whereBranchQuery)
	rows, branchGroupStart := app.buildWhereRows(worktrees, branches, query)

	// The bottom create row lives outside the scroll area; everything above
	// it scrolls. Overflow is a pure function of the fixed 32px row count.
	listRows := rows
	var createRow *whereRow
	if n := len(rows); n > 0 && rows[n-1].Kind == whereRowCreate {
		listRows = rows[:n-1]
		createRow = &rows[n-1]
	}
	listCount := len(listRows)
	if branchGroupStart >= 0 {
		listCount++ // group header row has the same fixed height
	}
	overflow := fixedListOverflows(listCount, popoverListRowH, popoverListGap, whereListMaxH)
	listRightPad := popoverListRightInset(overflow)

	if whereRowIndex(rows, app.whereHighlightKey) < 0 {
		app.whereHighlightKey = whereDefaultHighlight(rows)
	}
	if app.whereArmedCreateKey != "" && whereRowIndex(rows, app.whereArmedCreateKey) < 0 {
		app.whereArmedCreateKey = ""
	}

	rowClicked := false
	renderRow := func(r whereRow) {
		highlighted := r.Key == app.whereHighlightKey
		armed := r.Key == app.whereArmedCreateKey
		row := ui.Row(c.Key("where-item-"+r.Key)).
			Label(r.Label).
			Disabled(busy).
			Focusable().
			KeepFocus().
			FillWidth().
			Height(popoverListRowH).
			Padding(0, Space2).
			Gap(Space2).
			Radius(itemRadius).
			AlignItems(ui.Center).
			Transition(transitionInteractiveColors())
		if r.Kind == whereRowCreate {
			row.Role(ui.RoleButton)
		} else {
			row.Role(ui.RoleOption).Checked(r.Entry.IsCurrent)
		}
		if !busy {
			row.Cursor(ui.CursorPointer)
		}
		switch {
		case armed:
			row.Background(spec.Tokens.MenuSelectedBg).Border(1, t.Accent)
		case highlighted || (row.Hovered() && !busy):
			row.Background(spec.Tokens.MenuSelectedBg).Border(1, spec.Transparent)
		default:
			row.Border(1, spec.Transparent)
		}
		if row.Hovered() && !busy && !armed {
			app.whereHighlightKey = r.Key
		}
		if row.Clicked() && !busy {
			rowClicked = true
			app.activateWhereRow(r, false)
		}
		row.Children(func() {
			slotCol := t.TextMuted
			if r.Entry.IsCurrent {
				slotCol = t.Accent
			}
			// Fixed 16px leading slot: ✓ for the current worktree, otherwise the
			// row's single-meaning icon (folder-git-2 / git-fork / git-branch / +).
			ui.Box(c).Size(16, 16).Shrink(0).Center().Children(func() {
				switch {
				case r.Kind == whereRowCreate:
					ui.Text(c, "+").FontSize(14).SingleLine().TextColor(t.Accent)
				case r.Entry.IsCurrent:
					ui.Text(c, "✓").FontSize(12).Bold().SingleLine().TextColor(t.Accent)
				case r.Kind == whereRowBranch:
					ui.Icon(c, iconGitBranch).Size(14, 14).TextColor(slotCol)
				default:
					ui.Icon(c, worktreeIcon(r.Entry.IsMainWT)).Size(14, 14).TextColor(slotCol)
				}
			})
			ui.Text(c, r.Label).
				FontSize(12).
				SingleLine().
				TruncateMiddle().
				MinWidth(0).
				Grow(1).
				TextColor(t.Text)
			switch {
			case armed:
				ui.Text(c.Key("where-armed-hint-"+r.Key), m.WhereCreateArmedHint()).
					FontSize(11).
					SingleLine().
					Shrink(0).
					TextColor(t.Accent)
			case r.Kind == whereRowBranch:
				ui.Text(c, m.WhereBranchNewTag()).FontSize(11).SingleLine().Shrink(0).TextColor(t.TextMuted)
			case r.Kind == whereRowWorktree:
				if r.Entry.SharedCount > 1 {
					ui.Text(c, m.WorktreeSharedCount(r.Entry.SharedCount)).
						FontSize(11).
						FontFeatures("tnum").
						SingleLine().
						Shrink(0).
						TextColor(t.TextMuted)
				}
				trailing := r.Entry.Secondary
				if trailing == "" && r.Entry.IsDefault {
					trailing = m.WhereBranchDefault()
				}
				if trailing != "" {
					ui.Text(c, trailing).
						FontSize(11).
						SingleLine().
						TruncateMiddle().
						MinWidth(0).
						MaxWidth(110).
						TextColor(t.TextMuted)
				}
			}
		})
	}

	ui.Column(c.Key("composer-where-root")).
		Width(popW).
		Padding(padV, padH).
		Gap(SpaceTight).
		Children(func() {
			ui.Row(c.Key("where-title-row")).
				FillWidth().
				Padding(SpaceHair, Space1, 0, Space1).
				AlignItems(ui.Center).
				Children(func() {
					ui.Text(c, m.WorktreeSwitcherTitle()).
						FontSize(11).
						FontWeight(600).
						SingleLine().
						TextColor(t.TextMuted)
				})

			// Search field: 12px, 28px tall, left inset Space2 so the caret lines
			// up with the 16px icon slot of the rows below.
			searchInp := ui.TextInput(c.Key("where-branch-search"), &app.whereBranchQuery).
				Bind(&app.whereBranchSearchHandle).
				Placeholder(m.WhereBranchSearch()).
				Label(m.WhereBranchSearch()).
				FillWidth().
				FontSize(12).
				Height(28).
				Padding(0, Space2).
				ReadOnly(busy).
				OnTextKey(func(k ui.TextKey) bool {
					if k.Mods != 0 {
						return false
					}
					switch k.Key {
					case ui.KeyEnter, ui.KeyEscape, ui.KeyUp, ui.KeyDown:
						if k.Key == ui.KeyEnter && strings.TrimSpace(k.Text()) != query {
							// Enter before the frame caught up with typing: rebuild rows
							// against the live text so the action matches what is shown.
							app.whereBranchQuery = k.Text()
							liveRows, _ := app.buildWhereRows(worktrees, branches, app.whereBranchQuery)
							if whereRowIndex(liveRows, app.whereHighlightKey) < 0 {
								app.whereHighlightKey = whereDefaultHighlight(liveRows)
							}
							return app.handleWhereKey(k.Key, liveRows, busy)
						}
						return app.handleWhereKey(k.Key, rows, busy)
					}
					return false
				})
			if app.whereSearchFocusPending {
				app.whereSearchFocusPending = false
				app.whereBranchSearchHandle.Focus(c)
			}
			focused := app.whereBranchSearchHandle.Focused(c)
			if searchInp.PressedInside() || (focused && !app.whereSearchWasFocused) {
				app.vim.SetMode(vim.ModeInsert)
				app.vim.SetContext(vim.CtxOverlay)
			}
			app.whereSearchWasFocused = focused
			if searchInp.Changed() {
				app.worktreeSwitcherErr = ""
				// Any typing disarms a pending create and re-targets the highlight.
				app.whereArmedCreateKey = ""
				app.whereHighlightKey = ""
			}

			ui.Scroll(c.Key("where-branch-scroll")).
				FillWidth().
				MaxHeight(whereListMaxH).
				ScrollbarStyle(popoverScrollbarStyle(t)).
				Children(func() {
					ui.Column(c).
						FillWidth().
						Padding(0, listRightPad, 0, 0).
						Gap(popoverListGap).
						Children(func() {
							if len(listRows) == 0 && createRow == nil {
								ui.Column(c).FillWidth().Padding(Space3, Space2).Gap(SpaceHair).AlignItems(ui.Center).Children(func() {
									ui.Text(c, m.WhereBranchNone()).FontSize(11).Bold().TextColor(t.TextMuted)
									ui.Text(c, m.WhereBranchNoneHint()).FontSize(11).TextColor(t.TextMuted)
								})
								return
							}
							for i, r := range listRows {
								if i == branchGroupStart {
									ui.Row(c.Key("where-group-from-branch")).
										FillWidth().
										Height(popoverListRowH).
										Padding(0, Space2).
										AlignItems(ui.End).
										Children(func() {
											ui.Text(c, m.WhereGroupFromBranch()).
												FontSize(11).
												SingleLine().
												Padding(0, 0, SpaceTight, 0).
												TextColor(t.TextMuted)
										})
								}
								renderRow(r)
							}
						})
				})

			if busy {
				ui.Row(c.Key("where-moving-status")).
					Role(ui.RoleStatus).
					FillWidth().
					Padding(SpaceTight, Space2).
					Background(t.Accent.Alpha(0.14)).
					Radius(itemRadius).
					Transition(transitionInlineBanner()).
					Children(func() {
						ui.Text(c, m.WorktreeMovingStatus()).FontSize(11).Bold().TextColor(t.Accent)
					})
			}

			if app.worktreeSwitcherErr != "" {
				ui.Row(c.Key("where-popover-error")).
					Role(ui.RoleAlert).
					FillWidth().
					Padding(SpaceTight, Space2).
					Gap(SpaceTight).
					AlignItems(ui.Center).
					Background(spec.BadgeDeletion.Alpha(0.10)).
					Border(1, spec.BadgeDeletion.Alpha(0.75)).
					Radius(itemRadius).
					Transition(transitionInlineBanner()).
					Children(func() {
						ui.Text(c, "⚠ "+app.worktreeSwitcherErr).
							FontSize(11).
							TextColor(spec.BadgeDeletion).
							Grow(1).
							MinWidth(0)
					})
			}

			if createRow != nil {
				ui.Box(c).FillWidth().Height(1).Background(spec.Tokens.HairlineBorder)
				ui.Column(c).FillWidth().Padding(0, listRightPad, 0, 0).Children(func() {
					renderRow(*createRow)
				})
			}

			if !rowClicked && !focused && !busy {
				switch {
				case panel.OverlayShortcut(0, ui.KeyDown):
					app.handleWhereKey(ui.KeyDown, rows, busy)
				case panel.OverlayShortcut(0, ui.KeyUp):
					app.handleWhereKey(ui.KeyUp, rows, busy)
				case panel.OverlayShortcut(0, ui.KeyEnter):
					app.handleWhereKey(ui.KeyEnter, rows, busy)
				}
			}
		})
}

func (app *App) renderWhereCreateSubmenu(c *ui.Context, spec ThemeSpec, th *threadItem) {
	t := c.Theme()
	m := app.msgs()
	busy := app.worktreeMoveInFlight || app.sessionCreateInFlight
	popW := clampedPopoverWidth(c, 308)
	padV, padH := EvenInset(Space2)
	itemRadius := NestedRadius(RadiusXL, Space2)

	baseBranch := ""
	if th != nil {
		baseBranch = strings.TrimSpace(app.resolveMergeTargetBranch(th))
	} else if pg := app.activeProject(); pg != nil {
		baseBranch = strings.TrimSpace(pg.DefaultBranch)
	}
	if baseBranch == "" {
		baseBranch = "main"
	}

	ui.Column(c.Key("composer-where-create")).
		Width(popW).
		Padding(padV, padH).
		Gap(Space2).
		Children(func() {
			ui.Row(c.Key("where-create-header")).
				FillWidth().
				Gap(SpaceTight).
				AlignItems(ui.Center).
				Children(func() {
					backBtn := ui.ButtonBase(c.Key("where-create-back")).
						Role(ui.RoleButton).
						Label(m.WhereBack()).
						KeepFocus().
						Disabled(busy).
						Height(24).
						Padding(0, SpaceTight).
						Radius(itemRadius).
						AlignItems(ui.Center).
						Transition(transitionInteractiveColors())
					if !busy {
						backBtn.Cursor(ui.CursorPointer)
						if backBtn.Hovered() {
							backBtn.Background(t.SurfaceHover)
						}
					}
					backBtn.Children(func() {
						ui.Text(c, "← "+m.WhereBack()).FontSize(11).SingleLine().TextColor(t.TextMuted)
					})
					if backBtn.Clicked() && !busy {
						app.exitWhereCreateSubmenu()
					}
					ui.Text(c, m.WhereCreateTitle()).
						FontSize(12).
						FontWeight(600).
						SingleLine().
						TruncateMiddle().
						MinWidth(0).
						Grow(1).
						TextColor(t.Text)
				})

			ui.Text(c.Key("where-create-base-hint"), m.WhereCreateBaseHint(baseBranch)).
				FontSize(11).
				SingleLine().
				TruncateMiddle().
				FillWidth().
				Padding(0, Space1).
				TextColor(t.TextMuted)

			nameInp := ui.TextInput(c.Key("where-create-branch-input"), &app.whereCreateBranchDraft).
				Bind(&app.whereCreateInputHandle).
				Placeholder(m.WorktreeNewBranchPlaceholder()).
				Label(m.WorktreeNewBranchPlaceholder()).
				FillWidth().
				FontSize(12).
				Height(28).
				Padding(0, Space2).
				ReadOnly(busy).
				OnTextKey(func(k ui.TextKey) bool {
					if k.Mods != 0 {
						return false
					}
					switch k.Key {
					case ui.KeyEnter:
						app.whereCreateBranchDraft = k.Text()
						app.submitWhereCreateSubmenu(k.Text())
						return true
					case ui.KeyEscape:
						if !busy {
							app.exitWhereCreateSubmenu()
						}
						return true
					}
					return false
				})
			if app.whereCreateFocusPending {
				app.whereCreateFocusPending = false
				app.whereCreateInputHandle.Focus(c)
			}
			focused := app.whereCreateInputHandle.Focused(c)
			if nameInp.PressedInside() || (focused && !app.whereCreateWasFocused) {
				app.vim.SetMode(vim.ModeInsert)
				app.vim.SetContext(vim.CtxOverlay)
			}
			app.whereCreateWasFocused = focused
			if nameInp.Changed() {
				app.worktreeSwitcherErr = ""
			}

			if busy {
				ui.Row(c.Key("where-moving-status")).
					Role(ui.RoleStatus).
					FillWidth().
					Padding(SpaceTight, Space2).
					Background(t.Accent.Alpha(0.14)).
					Radius(itemRadius).
					Transition(transitionInlineBanner()).
					Children(func() {
						ui.Text(c, m.WorktreeMovingStatus()).FontSize(11).Bold().TextColor(t.Accent)
					})
			}

			if app.worktreeSwitcherErr != "" {
				ui.Row(c.Key("where-popover-error")).
					Role(ui.RoleAlert).
					FillWidth().
					Padding(SpaceTight, Space2).
					Gap(SpaceTight).
					AlignItems(ui.Center).
					Background(spec.BadgeDeletion.Alpha(0.10)).
					Border(1, spec.BadgeDeletion.Alpha(0.75)).
					Radius(itemRadius).
					Transition(transitionInlineBanner()).
					Children(func() {
						ui.Text(c, "⚠ "+app.worktreeSwitcherErr).
							FontSize(11).
							TextColor(spec.BadgeDeletion).
							Grow(1).
							MinWidth(0)
					})
			}

			ui.Row(c.Key("where-create-actions")).
				FillWidth().
				Gap(Space2).
				AlignItems(ui.Center).
				Children(func() {
					ui.Spacer(c)
					if ui.Button(c.Key("where-create-cancel"), m.WhereBack()).
						KeepFocus().
						Disabled(busy).
						Padding(Space1, SpaceSnug).
						Clicked() && !busy {
						app.exitWhereCreateSubmenu()
					}
					if ui.PrimaryButton(c.Key("where-create-submit"), m.WorktreeNewCreateBtn()).
						KeepFocus().
						Disabled(busy).
						Padding(Space1, Space3).
						Clicked() && !busy {
						app.submitWhereCreateSubmenu(app.whereCreateBranchDraft)
					}
				})
		})
}
