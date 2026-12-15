package gui

import (
	"context"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

type composerACKind int

const (
	composerACNone composerACKind = iota
	composerACFiles
	composerACCommands
)

const composerACMaxVisible = 50

type pickedSessionMention struct {
	Token     string
	SessionID string
	Title     string
}

type composerACItem struct {
	Kind                composerACKind
	InsertText          string
	Primary             string
	Secondary           string
	InputHint           string
	Badge               string
	FilePath            string
	Modified            bool
	IsSession           bool
	SessionID           string
	SessionTitle        string
	SessionHarness      protocol.HarnessKind
	SessionStatus       protocol.SessionStatus
	SessionBranch       string
	SessionActiveTool   string
	SessionTouchedCount int
	IsRole              bool
	RoleName            string
	RoleHarness         protocol.HarnessKind
	RoleModel           string
	RoleEffort          string
	RoleAccessMode      protocol.AccessMode
	RoleWhen            string
}

var offlineSmokeWorkspaceFiles = []string{
	"internal/transport/ssh.go",
	"internal/transport/tls.go",
	"apps/desktop/internal/gui/app.go",
	"apps/desktop/internal/gui/timeline.go",
	"apps/desktop/internal/gui/composer_model_picker.go",
	"cmd/skeind/main.go",
	"pkg/protocol/methods.go",
	"PLAN.md",
	"AGENTS.md",
}

func offlineSmokeSlashCommands(harness protocol.HarnessKind) []protocol.SlashCommand {
	base := []protocol.SlashCommand{
		{Name: "plan", Description: "Propose a structured plan before modifying files", Source: "builtin"},
		{Name: "compact", Description: "Summarize conversation history to free context window", Source: "builtin"},
		{Name: "review", Description: "Review workspace changes and current diff", Source: "builtin"},
		{Name: "diff", Description: "Inspect current worktree diff summary", Source: "builtin"},
		{Name: "clear", Description: "Reset active conversation context", Source: "builtin"},
	}
	switch harness {
	case protocol.HarnessAntigravity:
		return append(base,
			protocol.SlashCommand{Name: "boost", Description: "Invoke multi-perspective orchestration for complex work", Source: "agent"},
			protocol.SlashCommand{Name: "grill-me", Description: "Interview to align on design decisions before coding", Source: "agent"},
			protocol.SlashCommand{Name: "teamwork", Description: "Run autonomous agents in parallel on large tasks", Source: "agent"},
		)
	case protocol.HarnessOpenCode:
		return append(base,
			protocol.SlashCommand{Name: "commit", Description: "Summarize workspace changes and create a semantic commit", Source: "skill"},
		)
	case protocol.HarnessDroid:
		return append(base,
			protocol.SlashCommand{Name: "security-review", Description: "Audit workspace changes for security risks and access boundaries", Source: "agent"},
			protocol.SlashCommand{Name: "simplify", Description: "Refactor changed code for clarity, reuse, and maintainability", Source: "agent"},
		)
	default:
		return base
	}
}

func (app *App) isComposerAutocompleteOpen() bool {
	return app.composerACKind != composerACNone &&
		app.vim != nil &&
		app.vim.Context() == vim.CtxComposer &&
		(!app.vimEnabled || app.vim.Mode() == vim.ModeInsert) &&
		!app.composerACDismissed
}

func (app *App) dismissComposerAutocomplete() {
	app.composerACDismissed = true
	app.composerACKind = composerACNone
	app.composerACQuery = ""
	app.composerACItems = nil
	app.composerACIdx = 0
	app.composerACScrollNeeded = false
	app.composerACHasSiblingSessions = false
	app.composerACHasRoles = false
	app.notifyComposer()
	app.notifyOverlay()
}

func (app *App) resetComposerAutocompleteForContextSwitch() {
	app.dismissComposerAutocomplete()
	if app.composerCtrl != nil && app.composerCtrl.buf != nil {
		app.composerACLastText = app.composerCtrl.buf.Text()
		app.composerACLastCursor = app.composerCtrl.buf.Cursor()
	} else {
		app.composerACLastText = app.composerDraft
		app.composerACLastCursor = len(app.composerDraft)
	}
}

func (app *App) composerWorktreeFilesKey(th *threadItem) string {
	if th == nil {
		return ""
	}
	if strings.TrimSpace(th.WorktreeID) != "" {
		return strings.TrimSpace(th.WorktreeID)
	}
	if strings.TrimSpace(th.ProjectID) != "" {
		return "project:" + strings.TrimSpace(th.ProjectID)
	}
	return ""
}

func (app *App) composerFileScope(th *threadItem) (hostID, projID, wtID, cacheKey string, ok bool) {
	if th != nil {
		wtID = strings.TrimSpace(th.WorktreeID)
		projID = strings.TrimSpace(th.ProjectID)
		cacheKey = app.composerWorktreeFilesKey(th)
		if cacheKey == "" {
			return "", "", "", "", false
		}
		return th.HostID, projID, wtID, cacheKey, true
	}
	pg := app.activeProject()
	if pg == nil {
		return "", "", "", "", false
	}
	projID = strings.TrimSpace(pg.ID)
	hasPath := strings.TrimSpace(pg.RootPath) != ""
	if !app.draftCreateWorktree && strings.TrimSpace(app.draftWorktreeID) != "" {
		candWT := strings.TrimSpace(app.draftWorktreeID)
		for _, wt := range pg.Worktrees {
			if strings.TrimSpace(wt.ID) == candWT {
				if strings.TrimSpace(wt.Path) != "" {
					wtID = candWT
					hasPath = true
				}
				break
			}
		}
		if wtID == "" && hasPath {
			wtID = candWT
		}
	} else if !hasPath {
		for _, wt := range pg.Worktrees {
			if strings.TrimSpace(wt.Path) != "" && strings.TrimSpace(wt.ID) != "" {
				wtID = strings.TrimSpace(wt.ID)
				hasPath = true
				if wt.IsMain {
					break
				}
			}
		}
	}
	if app.pool != nil && !hasPath {
		return "", "", "", "", false
	}
	if wtID != "" {
		cacheKey = wtID
	} else if projID != "" {
		cacheKey = "project:" + projID
	} else if app.pool == nil {
		cacheKey = "offline"
	}
	if cacheKey == "" {
		return "", "", "", "", false
	}
	return pg.HostID, projID, wtID, cacheKey, true
}

func (app *App) syncComposerAutocompleteState() {
	if app.vim == nil || app.composerCtrl == nil || app.composerCtrl.buf == nil {
		app.composerACKind = composerACNone
		app.composerACItems = nil
		app.composerACHasSiblingSessions = false
		app.composerACHasRoles = false
		return
	}
	blocked := app.isComposerInputBlocked()
	if blocked || app.vim.Context() != vim.CtxComposer || (app.vimEnabled && app.vim.Mode() != vim.ModeInsert) {
		app.composerACKind = composerACNone
		app.composerACItems = nil
		app.composerACHasSiblingSessions = false
		app.composerACHasRoles = false
		return
	}

	buf := app.composerCtrl.buf
	text := buf.Text()
	cur := buf.Cursor()
	if text != app.composerACLastText {
		app.composerACDismissed = false
		app.composerACLastText = text
		app.composerACLastCursor = cur
	} else if cur != app.composerACLastCursor {
		app.composerACLastCursor = cur
	}

	if app.composerACDismissed {
		app.composerACKind = composerACNone
		app.composerACItems = nil
		app.composerACHasSiblingSessions = false
		app.composerACHasRoles = false
		return
	}

	start, end, prefix := buf.TokenRangeAtCursor()
	var kind composerACKind
	var query string
	switch {
	case strings.HasPrefix(prefix, "@"):
		kind = composerACFiles
		query = prefix[1:]
	case strings.HasPrefix(prefix, "/"):
		kind = composerACCommands
		query = prefix[1:]
	default:
		app.composerACKind = composerACNone
		app.composerACQuery = ""
		app.composerACItems = nil
		app.composerACIdx = 0
		app.composerACHasSiblingSessions = false
		app.composerACHasRoles = false
		return
	}

	if kind != app.composerACKind || query != app.composerACQuery {
		app.composerACIdx = 0
		app.composerACScrollNeeded = true
	}
	app.composerACKind = kind
	app.composerACQuery = query
	app.composerACStartByte = start
	app.composerACEndByte = end

	th := app.activeThread()
	if app.pool != nil {
		if kind == composerACFiles {
			app.ensureWorktreeFilesLoaded(th)
		} else if kind == composerACCommands && th != nil {
			app.ensureSessionCommandsLoaded(th)
		}
	}

	app.composerACItems = app.buildComposerACItems(th, kind, query)
	if len(app.composerACItems) == 0 {
		app.composerACIdx = 0
	} else if app.composerACIdx >= len(app.composerACItems) {
		app.composerACIdx = len(app.composerACItems) - 1
	} else if app.composerACIdx < 0 {
		app.composerACIdx = 0
	}
}

func (app *App) ensureWorktreeFilesLoaded(th *threadItem) {
	if app.pool == nil {
		return
	}
	rawHostID, projID, wtID, cacheKey, ok := app.composerFileScope(th)
	if !ok || !app.hasLivePoolHost(rawHostID) {
		return
	}
	hostID := app.resolvePoolHostID(rawHostID)
	reqKey := hostID + "|" + cacheKey
	if app.composerACFilesLoaded[reqKey] || app.composerACFilesInFlight[reqKey] {
		return
	}
	if app.composerACFilesInFlight == nil {
		app.composerACFilesInFlight = make(map[string]bool)
	}
	app.composerACFilesInFlight[reqKey] = true

	app.bgWG.Add(1)
	go func() {
		defer app.bgWG.Done()
		ctx, cancel := context.WithTimeout(app.bgCtx, 8*time.Second)
		defer cancel()
		_, err := app.pool.ListWorktreeFiles(ctx, hostID, protocol.ListWorktreeFilesParams{
			ProjectID:  projID,
			WorktreeID: wtID,
			Limit:      1500,
		})
		app.poolMu.Lock()
		app.pendingACFilesDone = append(app.pendingACFilesDone, pendingACFetchDone{
			key: reqKey,
			ok:  err == nil,
		})
		app.poolMu.Unlock()
		app.poolDirty.Store(true)
		app.invalidateUI()
	}()
}

func (app *App) ensureSessionCommandsLoaded(th *threadItem) {
	if app.pool == nil || th == nil || strings.TrimSpace(th.ID) == "" || !app.hasLivePoolHost(th.HostID) {
		return
	}
	hostID := app.resolvePoolHostID(th.HostID)
	reqKey := hostID + "|" + th.ID + "|" + string(th.Harness)
	if app.composerACCommandsLoaded[reqKey] || app.composerACCommandsInFlight[reqKey] {
		return
	}
	if app.composerACCommandsInFlight == nil {
		app.composerACCommandsInFlight = make(map[string]bool)
	}
	app.composerACCommandsInFlight[reqKey] = true
	sessID := th.ID

	app.bgWG.Add(1)
	go func() {
		defer app.bgWG.Done()
		ctx, cancel := context.WithTimeout(app.bgCtx, 15*time.Second)
		defer cancel()
		_, err := app.pool.ListSessionCommands(ctx, hostID, sessID)
		app.poolMu.Lock()
		app.pendingACCommandsDone = append(app.pendingACCommandsDone, pendingACFetchDone{
			key: reqKey,
			ok:  err == nil,
		})
		app.poolMu.Unlock()
		app.poolDirty.Store(true)
		app.invalidateUI()
	}()
}

func (app *App) isComposerACLoading(th *threadItem, kind composerACKind) bool {
	if app.pool == nil {
		return false
	}
	if kind == composerACFiles {
		rawHostID, _, _, cacheKey, ok := app.composerFileScope(th)
		if !ok {
			return false
		}
		hostID := app.resolvePoolHostID(rawHostID)
		return app.composerACFilesInFlight[hostID+"|"+cacheKey]
	}
	if kind == composerACCommands && th != nil {
		hostID := app.resolvePoolHostID(th.HostID)
		return app.composerACCommandsInFlight[hostID+"|"+th.ID+"|"+string(th.Harness)]
	}
	return false
}

func (app *App) buildComposerACItems(th *threadItem, kind composerACKind, query string) []composerACItem {
	switch kind {
	case composerACFiles:
		sessionItems, hasSiblings := app.buildSessionACItems(th, query)
		app.composerACHasSiblingSessions = hasSiblings
		roleItems, hasRoles := app.buildRoleACItems(th, query)
		app.composerACHasRoles = hasRoles
		fileItems := app.buildFileACItems(th, query)
		total := len(sessionItems) + len(roleItems) + len(fileItems)
		if total == 0 {
			return nil
		}
		combined := make([]composerACItem, 0, total)
		combined = append(combined, sessionItems...)
		combined = append(combined, roleItems...)
		combined = append(combined, fileItems...)
		return combined
	case composerACCommands:
		app.composerACHasSiblingSessions = false
		app.composerACHasRoles = false
		return app.buildCommandACItems(th, query)
	default:
		app.composerACHasSiblingSessions = false
		app.composerACHasRoles = false
		return nil
	}
}

func (app *App) candidateProjectSessions(th *threadItem) (
	sessions []protocol.Session,
	presences map[string]protocol.PeerPresence,
	worktrees map[string]protocol.WorktreeInfo,
	currentSessionID string,
	projectID string,
) {
	var hostID string
	if th != nil {
		currentSessionID = strings.TrimSpace(th.ID)
		projectID = strings.TrimSpace(th.ProjectID)
		hostID = strings.TrimSpace(th.HostID)
	} else if pg := app.activeProject(); pg != nil {
		projectID = strings.TrimSpace(pg.ID)
		hostID = strings.TrimSpace(pg.HostID)
	}
	if projectID == "" {
		return nil, nil, nil, currentSessionID, ""
	}

	if app.pool != nil {
		projSessions := app.pool.ProjectSessions(projectID)
		resolvedHost := ""
		if hostID != "" {
			resolvedHost = strings.TrimSpace(app.resolvePoolHostID(hostID))
		}
		sessions = make([]protocol.Session, 0, len(projSessions))
		for _, sess := range projSessions {
			if resolvedHost != "" {
				sessHost := strings.TrimSpace(sess.HostID)
				if sessHost != "" && sessHost != resolvedHost && sessHost != hostID {
					continue
				}
			}
			sessions = append(sessions, sess)
		}
		worktrees = make(map[string]protocol.WorktreeInfo)
		projWTs := app.pool.ProjectWorktrees(projectID)
		if len(projWTs) == 0 {
			projWTs = app.pool.ProjectWorktrees("")
		}
		for _, wt := range projWTs {
			if wtID := strings.TrimSpace(wt.ID); wtID != "" {
				worktrees[wtID] = wt
			}
		}
		return sessions, app.pool.PeerPresences(), worktrees, currentSessionID, projectID
	}

	var pg *projectGroup
	for _, p := range app.projects {
		if strings.TrimSpace(p.ID) == projectID && (hostID == "" || strings.TrimSpace(p.HostID) == hostID) {
			pg = p
			break
		}
	}
	if pg == nil {
		pg = app.activeProject()
	}
	if pg == nil {
		return nil, nil, nil, currentSessionID, projectID
	}

	sessions = make([]protocol.Session, 0, len(pg.Threads))
	presences = make(map[string]protocol.PeerPresence, len(pg.Threads))
	worktrees = make(map[string]protocol.WorktreeInfo, len(pg.Worktrees))
	for _, wt := range pg.Worktrees {
		if wtID := strings.TrimSpace(wt.ID); wtID != "" {
			worktrees[wtID] = wt
		}
	}
	for _, t := range pg.Threads {
		if t == nil || strings.TrimSpace(t.ID) == "" {
			continue
		}
		sessions = append(sessions, protocol.Session{
			ID:         t.ID,
			ProjectID:  projectID,
			WorktreeID: t.WorktreeID,
			HostID:     t.HostID,
			Title:      t.Title,
			Harness:    t.Harness,
			Status:     t.Status,
			CreatedAt:  t.CreatedAt,
			UpdatedAt:  t.UpdatedAt,
		})
		if t.PeerPresence != nil {
			presences[t.ID] = *t.PeerPresence
		} else if br := strings.TrimSpace(t.BranchName); br != "" {
			if _, hasWT := worktrees[strings.TrimSpace(t.WorktreeID)]; !hasWT {
				presences[t.ID] = protocol.PeerPresence{
					SessionID: t.ID,
					ProjectID: projectID,
					Title:     t.Title,
					Harness:   t.Harness,
					Status:    t.Status,
					Branch:    br,
				}
			}
		}
	}
	return sessions, presences, worktrees, currentSessionID, projectID
}

func sanitizeSessionMentionLabel(raw, fallbackID string) string {
	replacer := strings.NewReplacer("\r", " ", "\n", " ", "[", " ", "]", " ")
	fields := strings.Fields(replacer.Replace(raw))
	if len(fields) > 0 {
		return strings.Join(fields, " ")
	}
	return strings.TrimSpace(fallbackID)
}

func shortSessionMentionID(sessionID string) string {
	id := strings.TrimSpace(sessionID)
	runes := []rune(id)
	if len(runes) <= 8 {
		return id
	}
	return string(runes[len(runes)-6:])
}

func sessionMentionLabelMap(siblings []client.RankedSessionCandidate) map[string]string {
	sanitized := make(map[string]string, len(siblings))
	counts := make(map[string]int, len(siblings))
	for _, cand := range siblings {
		base := sanitizeSessionMentionLabel(cand.Title, cand.SessionID)
		sanitized[cand.SessionID] = base
		counts[strings.ToLower(base)]++
	}
	labels := make(map[string]string, len(siblings))
	for _, cand := range siblings {
		base := sanitized[cand.SessionID]
		if counts[strings.ToLower(base)] > 1 {
			if shortID := shortSessionMentionID(cand.SessionID); shortID != "" {
				base = base + " (" + shortID + ")"
			}
		}
		labels[cand.SessionID] = base
	}
	return labels
}

func (app *App) buildSessionACItems(th *threadItem, query string) ([]composerACItem, bool) {
	sessions, presences, worktrees, currentSessionID, projectID := app.candidateProjectSessions(th)
	if len(sessions) == 0 {
		return nil, false
	}
	allLimit := max(len(sessions), client.DefaultRankedSessionsLimit)
	allSiblings := client.RankProjectSessions(sessions, presences, worktrees, currentSessionID, projectID, "", allLimit)
	if len(allSiblings) == 0 {
		return nil, false
	}

	labels := sessionMentionLabelMap(allSiblings)
	ranked := client.RankProjectSessions(sessions, presences, worktrees, currentSessionID, projectID, query, client.DefaultRankedSessionsLimit)
	if len(ranked) == 0 {
		return nil, true
	}

	m := app.msgs()
	out := make([]composerACItem, 0, len(ranked))
	for _, cand := range ranked {
		label := labels[cand.SessionID]
		if label == "" {
			label = sanitizeSessionMentionLabel(cand.Title, cand.SessionID)
		}
		primary := strings.TrimSpace(cand.Title)
		if primary == "" {
			primary = cand.SessionID
		}

		var metaParts []string
		if cand.Harness != "" {
			_, harnessShort := harnessMarkAndShortName(cand.Harness)
			if strings.TrimSpace(harnessShort) != "" {
				metaParts = append(metaParts, harnessShort)
			}
		}
		if br := strings.TrimSpace(cand.Branch); br != "" {
			metaParts = append(metaParts, br)
		}
		if cand.TouchedCount > 0 {
			metaParts = append(metaParts, m.AutocompleteSessionFilesCount(cand.TouchedCount))
		}

		var badge string
		switch cand.Status {
		case protocol.SessionRunning:
			badge = m.StatusRunning()
		case protocol.SessionWaitingApproval:
			badge = m.StatusWaitingApproval()
		case protocol.SessionError:
			badge = m.StatusError()
		default:
			badge = m.StatusIdle()
		}

		out = append(out, composerACItem{
			Kind:                composerACFiles,
			InsertText:          "@[" + label + "] ",
			Primary:             primary,
			Secondary:           strings.Join(metaParts, " · "),
			Badge:               badge,
			IsSession:           true,
			SessionID:           cand.SessionID,
			SessionTitle:        primary,
			SessionHarness:      cand.Harness,
			SessionStatus:       cand.Status,
			SessionBranch:       cand.Branch,
			SessionActiveTool:   cand.ActiveTool,
			SessionTouchedCount: cand.TouchedCount,
		})
	}
	return out, true
}

func (app *App) composerRoleHostID(th *threadItem) string {
	if th != nil && strings.TrimSpace(th.HostID) != "" {
		return strings.TrimSpace(th.HostID)
	}
	return app.effectiveComposerHostID()
}

// scoreRoleMatch ranks delegatable model roles by exact > prefix > contains > subsequence
// across role Name, target Harness/short-name/Model, and When routing hint.
func scoreRoleMatch(r protocol.ResolvedModelRole, harnessShort, queryLower string) (int, bool) {
	if queryLower == "" {
		return 0, true
	}
	name := strings.ToLower(strings.TrimSpace(r.Name))
	target := r.EffectiveTarget.Normalized()
	harness := strings.ToLower(strings.TrimSpace(string(target.Harness)))
	short := strings.ToLower(strings.TrimSpace(harnessShort))
	model := strings.ToLower(strings.TrimSpace(target.Model))
	when := strings.ToLower(strings.TrimSpace(r.When))

	if name == queryLower || (name == protocol.BuiltinRoleTask && queryLower == protocol.LegacyBuiltinRoleFast) {
		return 0, true
	}
	if (harness != "" && harness == queryLower) ||
		(short != "" && short == queryLower) ||
		(model != "" && model == queryLower) {
		return 1, true
	}
	if strings.HasPrefix(name, queryLower) {
		return 2, true
	}
	if (harness != "" && strings.HasPrefix(harness, queryLower)) ||
		(short != "" && strings.HasPrefix(short, queryLower)) ||
		(model != "" && strings.HasPrefix(model, queryLower)) {
		return 3, true
	}
	if strings.Contains(name, queryLower) {
		return 4, true
	}
	if (harness != "" && strings.Contains(harness, queryLower)) ||
		(short != "" && strings.Contains(short, queryLower)) ||
		(model != "" && strings.Contains(model, queryLower)) {
		return 5, true
	}
	if when != "" && strings.HasPrefix(when, queryLower) {
		return 6, true
	}
	if when != "" && strings.Contains(when, queryLower) {
		return 7, true
	}
	if isSubsequenceLower(name, queryLower) {
		return 8, true
	}
	return 0, false
}

func (app *App) buildRoleACItems(th *threadItem, query string) ([]composerACItem, bool) {
	hostID := app.composerRoleHostID(th)
	delegatable := protocol.DelegatableRoles(app.rolesForHost(hostID))
	if len(delegatable) == 0 {
		return nil, false
	}

	q := strings.ToLower(strings.TrimSpace(query))
	type rankedRole struct {
		role  protocol.ResolvedModelRole
		score int
		order int
	}
	ranked := make([]rankedRole, 0, len(delegatable))
	for i, r := range delegatable {
		_, harnessShort := harnessMarkAndShortName(r.EffectiveTarget.Harness)
		score, ok := scoreRoleMatch(r, harnessShort, q)
		if !ok {
			continue
		}
		ranked = append(ranked, rankedRole{role: r, score: score, order: i})
	}
	if len(ranked) == 0 {
		return nil, true
	}
	if q != "" {
		sort.Slice(ranked, func(i, j int) bool {
			if ranked[i].score != ranked[j].score {
				return ranked[i].score < ranked[j].score
			}
			return ranked[i].order < ranked[j].order
		})
	}

	m := app.msgs()
	out := make([]composerACItem, 0, len(ranked))
	for _, rr := range ranked {
		r := rr.role
		target := r.EffectiveTarget.Normalized()
		secondary := protocol.FormatRoleTargetSummary(target)
		if when := strings.TrimSpace(r.When); when != "" {
			if secondary != "" {
				secondary += " · " + when
			} else {
				secondary = when
			}
		}
		badge := m.AutocompleteBadgeRole()
		if r.AccessMode == protocol.AccessPlan {
			badge = string(protocol.AccessPlan)
		}
		out = append(out, composerACItem{
			Kind:           composerACFiles,
			InsertText:     "@" + r.Name + " ",
			Primary:        "@" + r.Name,
			Secondary:      secondary,
			Badge:          badge,
			IsRole:         true,
			RoleName:       r.Name,
			RoleHarness:    target.Harness,
			RoleModel:      target.Model,
			RoleEffort:     target.Effort,
			RoleAccessMode: r.AccessMode,
			RoleWhen:       strings.TrimSpace(r.When),
		})
	}
	return out, true
}

func (app *App) candidateWorkspaceFiles(th *threadItem) ([]string, map[string]bool) {
	modified := make(map[string]bool, len(app.diffFiles))
	seen := make(map[string]bool)
	var out []string

	addFile := func(raw string, isMod bool) {
		clean := strings.TrimPrefix(strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/"), "./")
		if clean == "" {
			return
		}
		if isMod {
			modified[clean] = true
		}
		if seen[clean] {
			return
		}
		seen[clean] = true
		out = append(out, clean)
	}

	for _, df := range app.diffFiles {
		addFile(df.Path, true)
	}

	if app.pool != nil {
		_, projID, _, cacheKey, ok := app.composerFileScope(th)
		if ok {
			keys := []string{cacheKey}
			if projID != "" && cacheKey != "project:"+projID {
				keys = append(keys, "project:"+projID)
			}
			for _, fp := range app.pool.WorktreeFilesForKeys(keys...) {
				addFile(fp, false)
			}
		}
	} else if th != nil || app.activeProject() != nil {
		for _, fp := range offlineSmokeWorkspaceFiles {
			addFile(fp, false)
		}
	}
	return out, modified
}

func (app *App) buildFileACItems(th *threadItem, query string) []composerACItem {
	files, modified := app.candidateWorkspaceFiles(th)
	if len(files) == 0 {
		return nil
	}
	m := app.msgs()
	q := strings.ToLower(strings.TrimSpace(strings.TrimLeft(strings.ReplaceAll(query, "\\", "/"), "\"")))

	type rankedFile struct {
		path     string
		modified bool
		score    int
	}
	ranked := make([]rankedFile, 0, min(len(files), composerACMaxVisible*2))
	for _, fp := range files {
		score, ok := scoreFilePathMatch(fp, q)
		if !ok {
			continue
		}
		ranked = append(ranked, rankedFile{
			path:     fp,
			modified: modified[fp],
			score:    score,
		})
	}
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].score != ranked[j].score {
			return ranked[i].score < ranked[j].score
		}
		if ranked[i].modified != ranked[j].modified {
			return ranked[i].modified
		}
		if len(ranked[i].path) != len(ranked[j].path) {
			return len(ranked[i].path) < len(ranked[j].path)
		}
		return ranked[i].path < ranked[j].path
	})
	if len(ranked) > composerACMaxVisible {
		ranked = ranked[:composerACMaxVisible]
	}

	out := make([]composerACItem, 0, len(ranked))
	for _, rf := range ranked {
		base := path.Base(rf.path)
		dir := path.Dir(rf.path)
		if dir == "." {
			dir = ""
		}
		badge := ""
		if rf.modified {
			badge = m.AutocompleteBadgeModified()
		}
		insertText := "@" + rf.path + " "
		if strings.ContainsAny(rf.path, " \t") {
			insertText = "@\"" + rf.path + "\" "
		}
		out = append(out, composerACItem{
			Kind:       composerACFiles,
			InsertText: insertText,
			Primary:    base,
			Secondary:  dir,
			Badge:      badge,
			FilePath:   rf.path,
			Modified:   rf.modified,
		})
	}
	return out
}

func (app *App) buildCommandACItems(th *threadItem, query string) []composerACItem {
	var cmds []protocol.SlashCommand
	if app.pool != nil && th != nil {
		cmds = app.pool.SessionCommands(th.ID)
	} else if th != nil || app.activeProject() != nil {
		var hk protocol.HarnessKind
		if th != nil {
			hk = th.Harness
		} else {
			hk = app.effectiveComposerHarness()
		}
		cmds = offlineSmokeSlashCommands(hk)
	}
	if len(cmds) == 0 {
		return nil
	}

	m := app.msgs()
	q := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(query, "/")))

	type rankedCmd struct {
		cmd   protocol.SlashCommand
		score int
		order int
	}
	ranked := make([]rankedCmd, 0, len(cmds))
	for i, cmd := range cmds {
		name := strings.TrimPrefix(strings.TrimSpace(cmd.Name), "/")
		if name == "" {
			continue
		}
		score, ok := scoreCommandMatch(name, cmd.Description, q)
		if !ok {
			continue
		}
		cmd.Name = name
		ranked = append(ranked, rankedCmd{cmd: cmd, score: score, order: i})
	}
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].score != ranked[j].score {
			return ranked[i].score < ranked[j].score
		}
		return ranked[i].order < ranked[j].order
	})
	if len(ranked) > composerACMaxVisible {
		ranked = ranked[:composerACMaxVisible]
	}

	out := make([]composerACItem, 0, len(ranked))
	for _, rc := range ranked {
		badge := m.AutocompleteBadgeAgent()
		if strings.EqualFold(rc.cmd.Source, "skill") {
			badge = m.AutocompleteBadgeSkill()
		}
		out = append(out, composerACItem{
			Kind:       composerACCommands,
			InsertText: "/" + rc.cmd.Name + " ",
			Primary:    "/" + rc.cmd.Name,
			Secondary:  strings.TrimSpace(rc.cmd.Description),
			InputHint:  strings.TrimSpace(rc.cmd.InputHint),
			Badge:      badge,
		})
	}
	return out
}

// scoreFilePathMatch ranks normalized workspace file paths:
// 0 = exact basename prefix, 1 = segment/word-start match, 2 = substring match, 3 = ordered subsequence.
func scoreFilePathMatch(fp, queryLower string) (int, bool) {
	if queryLower == "" {
		return 0, true
	}
	lower := strings.ToLower(fp)
	base := strings.ToLower(path.Base(fp))
	if strings.HasPrefix(base, queryLower) {
		return 0, true
	}
	if idx := strings.Index(lower, queryLower); idx >= 0 {
		if idx == 0 {
			return 1, true
		}
		prev := lower[idx-1]
		if prev == '/' || prev == '-' || prev == '_' || prev == '.' || prev == ' ' {
			return 1, true
		}
		return 2, true
	}
	if isSubsequenceLower(lower, queryLower) {
		return 3, true
	}
	return 0, false
}

// scoreCommandMatch ranks slash commands by name prefix > name word-start > name substring > description > subsequence.
func scoreCommandMatch(name, desc, queryLower string) (int, bool) {
	if queryLower == "" {
		return 0, true
	}
	ln := strings.ToLower(name)
	if strings.HasPrefix(ln, queryLower) {
		return 0, true
	}
	if idx := strings.Index(ln, queryLower); idx >= 0 {
		if idx == 0 || ln[idx-1] == '-' || ln[idx-1] == '_' || ln[idx-1] == ':' || ln[idx-1] == '/' {
			return 1, true
		}
		return 2, true
	}
	if strings.Contains(strings.ToLower(desc), queryLower) {
		return 3, true
	}
	if isSubsequenceLower(ln, queryLower) {
		return 4, true
	}
	return 0, false
}

func isSubsequenceLower(haystack, needle string) bool {
	if needle == "" {
		return true
	}
	hRunes := []rune(haystack)
	nRunes := []rune(needle)
	j := 0
	for i := 0; i < len(hRunes) && j < len(nRunes); i++ {
		if unicode.ToLower(hRunes[i]) == unicode.ToLower(nRunes[j]) {
			j++
		}
	}
	return j == len(nRunes)
}

func (app *App) moveComposerACSelection(delta int) {
	n := len(app.composerACItems)
	if n == 0 {
		return
	}
	next := (app.composerACIdx + delta) % n
	if next < 0 {
		next += n
	}
	app.composerACIdx = next
	app.composerACScrollNeeded = true
	app.notifyComposer()
	app.notifyOverlay()
}

func (app *App) acceptComposerAutocomplete(idx int) bool {
	if !app.isComposerAutocompleteOpen() || len(app.composerACItems) == 0 || app.composerCtrl == nil || app.composerCtrl.buf == nil {
		return false
	}
	if idx < 0 || idx >= len(app.composerACItems) {
		idx = app.composerACIdx
	}
	if idx < 0 || idx >= len(app.composerACItems) {
		return false
	}

	item := app.composerACItems[idx]
	ctrl := app.composerCtrl
	ctrl.syncFromEditorInInsert()

	start, end, prefix := ctrl.buf.TokenRangeAtCursor()
	if !strings.HasPrefix(prefix, "@") && !strings.HasPrefix(prefix, "/") {
		start = app.composerACStartByte
		end = app.composerACEndByte
	}
	if !ctrl.buf.ReplaceRange(start, end, item.InsertText) {
		return false
	}

	if item.Kind == composerACFiles {
		if item.IsSession && item.SessionID != "" {
			if app.composerPickedSessions == nil {
				app.composerPickedSessions = make(map[string]pickedSessionMention)
			}
			tok := strings.TrimSpace(item.InsertText)
			app.composerPickedSessions[tok] = pickedSessionMention{
				Token:     tok,
				SessionID: item.SessionID,
				Title:     item.SessionTitle,
			}
		} else if !item.IsRole && item.FilePath != "" {
			if app.composerPickedFiles == nil {
				app.composerPickedFiles = make(map[string]bool)
			}
			app.composerPickedFiles[item.FilePath] = true
		}
	}

	app.composerDraft = ctrl.buf.Text()
	ctrl.lastSyncedDraft = app.composerDraft
	app.composerACLastText = app.composerDraft
	app.composerACLastCursor = ctrl.buf.Cursor()
	if app.vimEnabled {
		app.vim.SetTokenPrefix(ctrl.buf.TokenPrefixAtCursor())
		ctrl.state.NoInputMethod = !app.vim.InputMethodEnabled()
	} else {
		app.vim.SetTokenPrefix("")
		ctrl.state.NoInputMethod = false
	}
	ctrl.syncVimToEditorState()
	ctrl.state.Refresh()

	app.composerACKind = composerACNone
	app.composerACQuery = ""
	app.composerACItems = nil
	app.composerACIdx = 0
	app.composerACScrollNeeded = false
	app.composerACHasSiblingSessions = false
	app.composerACHasRoles = false
	ctrl.Focus()
	app.notifyComposer()
	app.notifyOverlay()
	app.notifyVim()
	return true
}

func (app *App) handleComposerAutocompleteKey(ev ui.InputEvent) bool {
	if !app.isComposerAutocompleteOpen() {
		return false
	}
	if ev.Kind != ui.InputKeyDown {
		return false
	}
	shift, ctrlMod, altMod, cmdMod := splitPlatformMods(ev.Mods)

	// <C-e> dismisses autocomplete popup while staying in INSERT mode (standard Vim i_CTRL-E).
	if ctrlMod && !shift && !altMod && !cmdMod && ev.Key == ui.KeyE {
		app.dismissComposerAutocomplete()
		return true
	}

	// <Esc> closes autocomplete. In Vim mode, return false so Vim also exits INSERT -> NORMAL;
	// in Standard mode (!app.vimEnabled), consume <Esc> so only the popup closes while keeping draft & Composer focus.
	if ev.Key == ui.KeyEscape && ev.Mods == 0 {
		app.dismissComposerAutocomplete()
		return !app.vimEnabled
	}

	if len(app.composerACItems) == 0 {
		return false
	}

	switch {
	case ev.Key == ui.KeyDown && ev.Mods == 0:
		app.moveComposerACSelection(1)
		return true
	case ev.Key == ui.KeyUp && ev.Mods == 0:
		app.moveComposerACSelection(-1)
		return true
	case ctrlMod && !shift && !altMod && !cmdMod && ev.Key == ui.KeyN:
		app.moveComposerACSelection(1)
		return true
	case ctrlMod && !shift && !altMod && !cmdMod && ev.Key == ui.KeyP:
		app.moveComposerACSelection(-1)
		return true
	case ev.Key == ui.KeyTab && !ctrlMod && !altMod && !cmdMod:
		if shift {
			app.moveComposerACSelection(-1)
			return true
		}
		return app.acceptComposerAutocomplete(app.composerACIdx)
	case ev.Key == ui.KeyEnter && ev.Mods == 0:
		return app.acceptComposerAutocomplete(app.composerACIdx)
	}
	return false
}

func isValidRoleMentionPrefixRune(r rune) bool {
	if unicode.IsSpace(r) {
		return true
	}
	switch r {
	case '[', '_', '-', '/', '\\', '.', '@':
		return false
	}
	if unicode.IsLetter(r) || unicode.IsDigit(r) {
		return false
	}
	return unicode.IsPunct(r) || unicode.IsSymbol(r)
}

func isRoleMentionSlugByte(ch byte) bool {
	return (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '_' || ch == '-'
}

func isValidRoleMentionSuffixRune(r rune) bool {
	if unicode.IsSpace(r) {
		return true
	}
	switch r {
	case '/', '\\', '.', '@', '_', '-':
		return false
	}
	if unicode.IsLetter(r) || unicode.IsDigit(r) {
		return false
	}
	return unicode.IsPunct(r) || unicode.IsSymbol(r)
}

// extractPromptAttachments resolves @[session] / @sessionID mentions, @<role> mentions,
// and @file mentions in prompt text against picked mentions, sibling project sessions,
// configured host model roles, workspace file indexes, and current diff files so
// adapters receive native ContextAttachments.
func (app *App) extractPromptAttachments(th *threadItem, text string) []protocol.ContextAttachment {
	if strings.TrimSpace(text) == "" {
		return nil
	}

	sessions, presences, worktrees, currentSessionID, projectID := app.candidateProjectSessions(th)
	allLimit := max(len(sessions), client.DefaultRankedSessionsLimit)
	allSiblings := client.RankProjectSessions(sessions, presences, worktrees, currentSessionID, projectID, "", allLimit)
	siblingLabels := sessionMentionLabelMap(allSiblings)

	bySessID := make(map[string]client.RankedSessionCandidate, len(allSiblings))
	bySessLabel := make(map[string]client.RankedSessionCandidate, len(allSiblings))
	bySessTitle := make(map[string]client.RankedSessionCandidate, len(allSiblings))
	titleCount := make(map[string]int, len(allSiblings))
	bySessRawTitle := make(map[string]client.RankedSessionCandidate, len(allSiblings))
	rawTitleCount := make(map[string]int, len(allSiblings))

	for _, cand := range allSiblings {
		bySessID[strings.ToLower(cand.SessionID)] = cand
		if lbl := strings.TrimSpace(siblingLabels[cand.SessionID]); lbl != "" {
			bySessLabel[strings.ToLower(lbl)] = cand
		}
		san := strings.ToLower(sanitizeSessionMentionLabel(cand.Title, cand.SessionID))
		titleCount[san]++
		if titleCount[san] == 1 {
			bySessTitle[san] = cand
		} else {
			delete(bySessTitle, san)
		}
		rawT := strings.ToLower(strings.TrimSpace(cand.Title))
		if rawT != "" {
			rawTitleCount[rawT]++
			if rawTitleCount[rawT] == 1 {
				bySessRawTitle[rawT] = cand
			} else {
				delete(bySessRawTitle, rawT)
			}
		}
	}

	var out []protocol.ContextAttachment
	seenSessions := make(map[string]bool)
	addSession := func(id, title string) {
		id = strings.TrimSpace(id)
		if id == "" || seenSessions[id] {
			return
		}
		title = strings.TrimSpace(title)
		if title == "" {
			if cand, ok := bySessID[strings.ToLower(id)]; ok {
				title = strings.TrimSpace(cand.Title)
			}
		}
		if title == "" {
			title = id
		}
		seenSessions[id] = true
		out = append(out, protocol.ContextAttachment{
			Kind:    protocol.ContextAttachmentSession,
			Path:    id,
			Content: title,
		})
	}

	// 1. Resolve bracketed @[...] session mentions and mask matched spans so inner words
	// cannot falsely match @file mentions.
	remaining := []byte(text)
	for pos := 0; pos < len(text); {
		rel := strings.Index(text[pos:], "@[")
		if rel < 0 {
			break
		}
		start := pos + rel
		if start > 0 {
			prevRune, _ := utf8.DecodeLastRuneInString(text[:start])
			if !unicode.IsSpace(prevRune) && !strings.ContainsRune("([{,;:", prevRune) {
				pos = start + 2
				continue
			}
		}
		closeRel := strings.IndexByte(text[start+2:], ']')
		if closeRel < 0 {
			break
		}
		end := start + 2 + closeRel + 1
		tok := text[start:end]
		inner := text[start+2 : end-1]
		matched := false

		if picked, ok := app.composerPickedSessions[tok]; ok && strings.TrimSpace(picked.SessionID) != "" {
			addSession(picked.SessionID, picked.Title)
			matched = true
		} else {
			innerSanLower := strings.ToLower(sanitizeSessionMentionLabel(inner, ""))
			innerRawLower := strings.ToLower(strings.TrimSpace(inner))
			switch {
			case innerSanLower != "" && bySessLabel[innerSanLower].SessionID != "":
				cand := bySessLabel[innerSanLower]
				addSession(cand.SessionID, cand.Title)
				matched = true
			case innerSanLower != "" && bySessTitle[innerSanLower].SessionID != "":
				cand := bySessTitle[innerSanLower]
				addSession(cand.SessionID, cand.Title)
				matched = true
			case innerRawLower != "" && bySessRawTitle[innerRawLower].SessionID != "":
				cand := bySessRawTitle[innerRawLower]
				addSession(cand.SessionID, cand.Title)
				matched = true
			case innerRawLower != "" && bySessID[innerRawLower].SessionID != "":
				cand := bySessID[innerRawLower]
				addSession(cand.SessionID, cand.Title)
				matched = true
			}
		}

		if matched {
			for i := start; i < end; i++ {
				remaining[i] = ' '
			}
		}
		pos = end
	}

	// Build workspace file index early so both quoted @"..." and unquoted @file mentions share it.
	files, _ := app.candidateWorkspaceFiles(th)
	knownExact := make(map[string]string, len(files)+len(app.composerPickedFiles))
	byBase := make(map[string]string, len(files))
	baseCount := make(map[string]int, len(files))

	register := func(fp string) {
		clean := strings.TrimPrefix(strings.ReplaceAll(strings.TrimSpace(fp), "\\", "/"), "./")
		if clean == "" {
			return
		}
		knownExact[clean] = clean
		b := path.Base(clean)
		baseCount[b]++
		if baseCount[b] == 1 {
			byBase[b] = clean
		} else {
			delete(byBase, b)
		}
	}
	for fp := range app.composerPickedFiles {
		register(fp)
	}
	for _, fp := range files {
		register(fp)
	}

	seenFiles := make(map[string]bool)
	addFileAttachment := func(matched string) {
		matched = strings.TrimSpace(matched)
		if matched == "" || seenFiles[matched] {
			return
		}
		seenFiles[matched] = true
		out = append(out, protocol.ContextAttachment{
			Kind: protocol.ContextAttachmentFile,
			Path: matched,
		})
	}

	// 1.5. Resolve quoted @"..." file mentions (supporting filenames with spaces and CJK)
	// before whitespace splitting, masking matched spans just like @[session].
	remStr := string(remaining)
	for pos := 0; pos < len(remStr); {
		rel := strings.Index(remStr[pos:], "@\"")
		if rel < 0 {
			break
		}
		start := pos + rel
		if start > 0 {
			prevRune, _ := utf8.DecodeLastRuneInString(remStr[:start])
			if !unicode.IsSpace(prevRune) && !strings.ContainsRune("([{,;:", prevRune) {
				pos = start + 2
				continue
			}
		}
		closeRel := strings.IndexByte(remStr[start+2:], '"')
		if closeRel < 0 {
			break
		}
		end := start + 2 + closeRel + 1
		inner := remStr[start+2 : end-1]
		if !strings.ContainsAny(inner, "\r\n") {
			clean := strings.TrimPrefix(strings.ReplaceAll(strings.TrimSpace(inner), "\\", "/"), "./")
			matched := ""
			if clean != "" {
				if exact, ok := knownExact[clean]; ok {
					matched = exact
				} else if uniq, ok := byBase[clean]; ok {
					matched = uniq
				} else if !strings.HasPrefix(clean, "../") && clean != ".." && hasRecognizedFileExtension(path.Base(clean)) {
					matched = clean
				}
			}
			if matched != "" {
				addFileAttachment(matched)
				for i := start; i < end; i++ {
					remaining[i] = ' '
				}
			}
		}
		pos = end
	}

	// 1.75. Resolve standalone @<role> mentions against configured & available non-default
	// host roles after masking @[session] and @"..." spans and before parsing @file mentions.
	delegatableRoles := protocol.DelegatableRoles(app.rolesForHost(app.composerRoleHostID(th)))
	if len(delegatableRoles) > 0 {
		roleByName := make(map[string]protocol.ResolvedModelRole, len(delegatableRoles))
		for _, r := range delegatableRoles {
			roleByName[protocol.CanonicalRoleName(r.Name)] = r
		}
		seenRoles := make(map[string]bool, len(delegatableRoles))
		roleScan := string(remaining)
		for pos := 0; pos < len(roleScan); {
			rel := strings.IndexByte(roleScan[pos:], '@')
			if rel < 0 {
				break
			}
			atIdx := pos + rel
			// Skip any unmatched single-line @[...] or @"..." spans so inner text cannot match @role.
			if atIdx+1 < len(roleScan) && (roleScan[atIdx+1] == '[' || roleScan[atIdx+1] == '"') {
				closeCh := byte(']')
				if roleScan[atIdx+1] == '"' {
					closeCh = '"'
				}
				if closeRel := strings.IndexByte(roleScan[atIdx+2:], closeCh); closeRel >= 0 &&
					!strings.ContainsAny(roleScan[atIdx+2:atIdx+2+closeRel], "\r\n") {
					pos = atIdx + 2 + closeRel + 1
					continue
				}
			}
			if atIdx > 0 {
				prevRune, _ := utf8.DecodeLastRuneInString(roleScan[:atIdx])
				if !isValidRoleMentionPrefixRune(prevRune) {
					pos = atIdx + 1
					continue
				}
			}
			slugStart := atIdx + 1
			slugEnd := slugStart
			for slugEnd < len(roleScan) && isRoleMentionSlugByte(roleScan[slugEnd]) {
				slugEnd++
			}
			if slugEnd == slugStart {
				pos = atIdx + 1
				continue
			}
			if slugEnd < len(roleScan) {
				nextRune, _ := utf8.DecodeRuneInString(roleScan[slugEnd:])
				if !isValidRoleMentionSuffixRune(nextRune) {
					pos = slugEnd
					continue
				}
			}
			candSlug := protocol.CanonicalRoleName(roleScan[slugStart:slugEnd])
			if role, ok := roleByName[candSlug]; ok {
				if !seenRoles[role.Name] {
					seenRoles[role.Name] = true
					out = append(out, protocol.ContextAttachment{
						Kind:    protocol.ContextAttachmentRole,
						Path:    role.Name,
						Content: protocol.FormatRoleTargetSummary(role.EffectiveTarget),
					})
				}
				for i := atIdx; i < slugEnd; i++ {
					remaining[i] = ' '
				}
			}
			pos = slugEnd
		}
	}

	// 2. Resolve unbracketed @<sessionID> mentions against current project siblings.
	fields := strings.Fields(string(remaining))
	consumedField := make([]bool, len(fields))
	for i, field := range fields {
		if !strings.HasPrefix(field, "@") || len(field) < 2 {
			continue
		}
		raw := strings.TrimPrefix(field, "@")
		for _, candStr := range []string{raw, strings.TrimRight(raw, ",.;:!?)]}")} {
			if candStr == "" {
				continue
			}
			if cand, ok := bySessID[strings.ToLower(candStr)]; ok {
				addSession(cand.SessionID, cand.Title)
				consumedField[i] = true
				break
			}
		}
	}

	// 3. Resolve unquoted @file mentions against picked files, workspace indexes, and diff files.
	for i, field := range fields {
		if consumedField[i] || !strings.HasPrefix(field, "@") || len(field) < 2 {
			continue
		}
		raw := strings.TrimPrefix(field, "@")
		candidates := []string{raw, strings.TrimRight(raw, ",.;:!?)]}")}
		matched := ""
		for _, cand := range candidates {
			cand = strings.TrimPrefix(strings.ReplaceAll(cand, "\\", "/"), "./")
			if cand == "" {
				continue
			}
			if exact, ok := knownExact[cand]; ok {
				matched = exact
				break
			}
			if uniq, ok := byBase[cand]; ok {
				matched = uniq
				break
			}
		}
		addFileAttachment(matched)
	}
	return out
}

func formatContextAttachmentChips(atts []protocol.ContextAttachment) []string {
	if len(atts) == 0 {
		return nil
	}
	out := make([]string, 0, len(atts))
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
		if strings.TrimSpace(a.Path) == "" {
			continue
		}
		clean := strings.ReplaceAll(strings.TrimSpace(a.Path), "\\", "/")
		out = append(out, "@"+path.Base(clean))
	}
	return out
}

func (app *App) renderComposerAutocompleteOverlay(_ ThemeSpec, anchor ui.Element, _ *threadItem, dockW float32) {
	c := ui.Current()
	itemRadius := NestedRadius(RadiusXL, Space1)

	computePopW := func() float32 {
		winW := c.Size().Get().Width
		effDockW := dockW
		if winW > 0 {
			centerW := app.estimatedCenterWidth(winW)
			if centerW <= 0 {
				centerW = 780
			}
			effDockW = min(float32(780), max(float32(220), centerW-40))
		}
		popW := min(float32(440), max(float32(280), effDockW))
		if winW > 0 {
			maxW := max(float32(220), winW-2*Space2)
			if popW > maxW {
				popW = maxW
			}
		}
		return popW
	}

	ui.Show(func() bool {
		app.composerRev.Get()
		app.overlayRev.Get()
		app.vimRev.Get()
		app.sidebarRev.Get()
		app.settingsRev.Get()
		app.syncComposerAutocompleteState()
		return app.isComposerAutocompleteOpen()
	}, func() {
		ui.AttachTo(anchor, ui.Placement{
			Side:       ui.SideTop,
			Align:      s.Start,
			Offset:     SpaceTight,
			EdgeMargin: Space2,
		}, func(panel ui.Element) {
			panel.Key("composer-autocomplete-popover").
				Role(ui.RoleList).
				Label(func() string {
					app.composerRev.Get()
					app.overlayRev.Get()
					app.sidebarRev.Get()
					app.settingsRev.Get()
					m := app.msgs()
					if app.composerACKind == composerACCommands {
						return m.AutocompleteCommandsTitle()
					}
					if app.composerACHasSiblingSessions || app.composerACHasRoles {
						return m.AutocompleteMentionsTitle()
					}
					return m.AutocompleteFilesTitle()
				}).
				KeepFocus().
				OnPressOutside(func() {
					app.dismissComposerAutocomplete()
				}).
				Style(
					s.Direction(s.Vertical),
					s.MaxWidth(s.Percent(92)),
					s.Padding(Space1),
					s.Gap(SpaceHair),
					s.Radius(RadiusXL),
					s.BorderWidth(1),
					transitionPopover().attr(),
					s.Dynamic(func() s.Attr {
						app.themeRev.Get()
						app.composerRev.Get()
						app.shellRev.Get()
						curSpec := app.currentTheme()
						return s.Of(
							s.Width(computePopW()),
							s.Background(curSpec.Tokens.PopoverBg),
							s.BorderColor(curSpec.Tokens.HairlineBorder),
							s.Shadow(s.BoxShadow{X: 0, Y: 10, Blur: 28, Spread: 0, Color: curSpec.Tokens.ModalShadow}),
						)
					}),
				)

			// Header strip
			ui.Row().Key("composer-ac-header").
				Style(s.Width(s.Fill), s.Padding(SpaceHair, Space2), s.Gap(Space2), s.Align(s.Center)).
				Children(func() {
					ui.Text(func() string {
						app.composerRev.Get()
						app.overlayRev.Get()
						if app.composerACKind == composerACCommands {
							return "/"
						}
						return "@"
					}).Style(s.FontSize(12), s.FontWeight(s.Bold), s.NoShrink(true), s.TextColor(s.Palette.Accent))
					ui.Text(func() string {
						app.composerRev.Get()
						app.overlayRev.Get()
						app.sidebarRev.Get()
						app.settingsRev.Get()
						m := app.msgs()
						if app.composerACKind == composerACCommands {
							return m.AutocompleteCommandsTitle()
						}
						if app.composerACHasSiblingSessions || app.composerACHasRoles {
							return m.AutocompleteMentionsTitle()
						}
						return m.AutocompleteFilesTitle()
					}).Style(s.FontSize(11), s.FontWeight(s.Bold), s.SingleLine(true), s.TextColor(s.Palette.Text))
					ui.Spacer()
					ui.Show(func() bool {
						app.shellRev.Get()
						return computePopW() >= 320
					}, func() {
						ui.Text(func() string {
							app.composerRev.Get()
							app.overlayRev.Get()
							return app.msgs().AutocompleteHintKeys()
						}).Style(s.FontSize(10), s.SingleLine(true), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
					})
				})

			ui.Box().Style(
				s.Width(s.Fill),
				s.Height(1),
				s.Background(func() s.Color {
					app.themeRev.Get()
					return app.currentTheme().Tokens.HairlineBorder
				}),
			)

			ui.ScrollView().Key("composer-ac-scroll").
				ScrollbarStyle(popoverScrollbarStyle(nil)).
				Style(
					s.Width(s.Fill),
					s.Dynamic(func() s.Attr {
						app.composerRev.Get()
						app.overlayRev.Get()
						app.sidebarRev.Get()
						app.settingsRev.Get()
						if app.composerACKind == composerACFiles && (app.composerACHasSiblingSessions || app.composerACHasRoles) {
							return s.MaxHeight(280)
						}
						return s.MaxHeight(220)
					}),
				).
				Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(SpaceHair)).Children(func() {
						ui.Dynamic(func() {
							app.composerRev.Get()
							app.overlayRev.Get()
							app.themeRev.Get()
							app.sidebarRev.Get()
							app.settingsRev.Get()
							app.syncComposerAutocompleteState()

							curSpec := app.currentTheme()
							curTh := app.activeThread()
							m := app.msgs()
							kind := app.composerACKind
							items := app.composerACItems
							loading := app.isComposerACLoading(curTh, kind)
							scrollNeeded := app.composerACScrollNeeded
							app.composerACScrollNeeded = false

							if len(items) == 0 {
								msg := m.AutocompleteNoFiles()
								if kind == composerACCommands {
									msg = m.AutocompleteNoCommands()
								} else if kind == composerACFiles && (app.composerACHasSiblingSessions || app.composerACHasRoles) {
									msg = m.AutocompleteNoMentions()
								}
								if loading {
									msg = m.AutocompleteLoadingFiles()
									if kind == composerACCommands {
										msg = m.AutocompleteLoadingCommands()
									}
								}
								ui.Row().Key("composer-ac-empty").
									Role(ui.RoleStatus).
									Style(s.Width(s.Fill), s.Padding(Space3, Space2), s.Justify(s.Center)).
									Children(func() {
										ui.Text(msg).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
									})
								return
							}

							renderSectionHeader := func(key, glyph string, glyphCol s.Color, title string, count int) {
								ui.Row().Key(key).
									Role(ui.RoleHeading).
									Label(title).
									Style(s.Width(s.Fill), s.Padding(SpaceHair, Space2), s.Gap(Space1+1), s.Align(s.Center)).
									Children(func() {
										ui.Text(glyph).Style(s.FontSize(10), s.NoShrink(true), s.TextColor(glyphCol))
										ui.Text(title).Style(s.FontSize(10), s.FontWeight(s.Bold), s.SingleLine(true), s.TextColor(s.Palette.TextMuted))
										ui.Spacer()
										ui.Text(strconv.Itoa(count)).Style(s.FontSize(10), s.SingleLine(true), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
									})
							}

							renderItemRow := func(i int, it composerACItem) {
								isSel := i == app.composerACIdx
								rowKey := "composer-ac-item-" + it.InsertText
								rowLabel := it.Primary
								if it.Kind == composerACFiles && it.IsSession {
									rowKey = "composer-ac-sess-" + it.SessionID
									if t := strings.TrimSpace(it.SessionTitle); t != "" {
										rowLabel = t
									} else {
										rowLabel = it.SessionID
									}
								} else if it.Kind == composerACFiles && it.IsRole {
									rowKey = "composer-ac-role-" + it.RoleName
									rowLabel = it.Primary
								} else if it.Secondary != "" && it.Kind == composerACFiles {
									rowLabel = it.FilePath
								}

								row := ui.Row().Key(rowKey).
									Role(ui.RoleOption).
									Label(rowLabel).
									Checked(isSel).
									KeepFocus().
									Style(
										s.Width(s.Fill),
										s.Padding(SpaceTight, Space2),
										s.Gap(Space2),
										s.Radius(itemRadius),
										s.Align(s.Center),
										s.Cursor(s.CursorPointer),
										transitionInteractiveColors().attr(),
									)
								if isSel {
									row.Style(s.Background(curSpec.Tokens.MenuSelectedBg))
									if scrollNeeded {
										row.ScrollIntoView(ui.ScrollIntoViewOptions{})
									}
								} else {
									row.Style(
										s.Hover(s.Background(s.Palette.SurfaceHover)),
										s.Pressed(s.Background(s.Palette.SurfaceHover)),
									)
								}

								row.OnClick(func() {
									app.acceptComposerAutocomplete(i)
								})

								row.Children(func() {
									if it.Kind == composerACFiles && it.IsSession {
										statusCol := s.Palette.TextMuted
										switch it.SessionStatus {
										case protocol.SessionRunning:
											statusCol = curSpec.Tokens.StatusWorking
										case protocol.SessionWaitingApproval:
											statusCol = curSpec.Tokens.StatusApproval
										case protocol.SessionError:
											statusCol = curSpec.Tokens.StatusFailed
										}
										ui.Box().Style(
											s.Width(6),
											s.Height(6),
											s.NoShrink(true),
											s.Radius(RadiusPill),
											s.Background(statusCol),
										)
										if it.Secondary != "" {
											ui.Text(it.Primary).
												Style(s.FontSize(12), s.FontWeight(s.Bold), s.SingleLine(true), s.MinWidth(0), s.TextColor(s.Palette.Text))
											ui.Text(it.Secondary).
												Style(s.FontSize(11), s.SingleLine(true), s.Grow(1), s.MinWidth(0), s.TextColor(s.Palette.TextMuted)).TruncateMiddle()
										} else {
											ui.Text(it.Primary).
												Style(s.FontSize(12), s.FontWeight(s.Bold), s.SingleLine(true), s.Grow(1), s.MinWidth(0), s.TextColor(s.Palette.Text))
										}
										if it.Badge != "" {
											ui.Text(it.Badge).
												Style(
													s.FontSize(10),
													s.FontWeight(s.Bold),
													s.SingleLine(true),
													s.NoShrink(true),
													s.TextColor(statusCol),
													s.Background(statusCol.Alpha(0.14)),
													s.Padding(1, Space1+1),
													s.Radius(RadiusSM),
												)
										}
										return
									}

									if it.Kind == composerACFiles && it.IsRole {
										iconCol := s.Palette.TextMuted
										if isSel {
											iconCol = s.Palette.Accent
										}
										ui.Image(harnessBrandLogoSVG(it.RoleHarness)).
											Fit(ui.Contain).
											AccessHidden(true).
											Style(s.Width(13), s.Height(13), s.NoShrink(true), s.TextColor(iconCol))
										nameCol := s.Palette.Text
										if isSel {
											nameCol = s.Palette.Accent
										}
										ui.Text(it.Primary).
											Style(s.FontSize(12), s.FontWeight(s.Bold), s.SingleLine(true), s.NoShrink(true), s.TextColor(nameCol))
										if it.Secondary != "" {
											ui.Text(it.Secondary).
												Style(s.FontSize(11), s.SingleLine(true), s.Grow(1), s.MinWidth(0), s.TextColor(s.Palette.TextMuted)).TruncateMiddle()
										} else {
											ui.Spacer()
										}
										if it.Badge != "" {
											badgeCol := s.Palette.Accent
											badgeBg := s.Palette.Accent.Alpha(0.14)
											if it.RoleAccessMode == protocol.AccessPlan {
												badgeCol = curSpec.Tokens.StatusApproval
												badgeBg = curSpec.Tokens.StatusApproval.Alpha(0.14)
											}
											ui.Text(it.Badge).
												Style(
													s.FontSize(10),
													s.FontWeight(s.Bold),
													s.SingleLine(true),
													s.NoShrink(true),
													s.TextColor(badgeCol),
													s.Background(badgeBg),
													s.Padding(1, Space1+1),
													s.Radius(RadiusSM),
												)
										}
										return
									}

									if it.Kind == composerACFiles {
										glyphCol := s.Palette.TextMuted
										if it.Modified || isSel {
											glyphCol = s.Palette.Accent
										}
										ui.Text("◫").Style(s.FontSize(11), s.NoShrink(true), s.TextColor(glyphCol))
										ui.Text(it.Primary).
											Style(s.FontSize(12), s.FontWeight(s.Bold), s.SingleLine(true), s.NoShrink(true), s.TextColor(s.Palette.Text))
										if it.Secondary != "" {
											ui.Text(it.Secondary).
												Style(s.FontSize(11), s.SingleLine(true), s.Grow(1), s.MinWidth(0), s.TextColor(s.Palette.TextMuted)).TruncateMiddle()
										} else {
											ui.Spacer()
										}
										if it.Badge != "" {
											ui.Text(it.Badge).
												Style(s.FontSize(10), s.FontWeight(s.Bold), s.SingleLine(true), s.NoShrink(true), s.TextColor(s.Palette.Accent), s.Background(s.Palette.Accent.Alpha(0.14)), s.Padding(1, Space1+1), s.Radius(RadiusSM))
										}
										return
									}

									// Slash command row
									ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
										ui.Row().Style(s.Width(s.Fill), s.Gap(Space1+1), s.Align(s.Center)).Children(func() {
											nameCol := s.Palette.Text
											if isSel {
												nameCol = s.Palette.Accent
											}
											ui.Text(it.Primary).
												Style(s.FontSize(12), s.FontWeight(s.Bold), s.SingleLine(true), s.NoShrink(true), s.TextColor(nameCol))
											if it.InputHint != "" {
												ui.Text(it.InputHint).
													Style(s.FontSize(11), s.SingleLine(true), s.Grow(1), s.MinWidth(0), s.TextColor(s.Palette.TextMuted)).TruncateMiddle()
											} else {
												ui.Spacer()
											}
											if it.Badge != "" {
												ui.Text(it.Badge).
													Style(s.FontSize(10), s.SingleLine(true), s.NoShrink(true), s.TextColor(s.Palette.TextMuted), s.Background(curSpec.Tokens.TrayBg), s.Padding(1, Space1+1), s.Radius(RadiusSM))
											}
										})
										if it.Secondary != "" {
											ui.Text(it.Secondary).
												Style(s.FontSize(11), s.SingleLine(true), s.MinWidth(0), s.TextColor(s.Palette.TextMuted)).TruncateMiddle()
										}
									})
								})
							}

							if kind == composerACFiles {
								sessionCount := 0
								for _, it := range items {
									if !it.IsSession {
										break
									}
									sessionCount++
								}
								roleStart := sessionCount
								roleCount := 0
								for i := roleStart; i < len(items); i++ {
									if !items[i].IsRole {
										break
									}
									roleCount++
								}
								fileStart := roleStart + roleCount
								fileCount := len(items) - fileStart

								renderSectionDivider := func(key string) {
									dividerAlpha := float32(0.50)
									if curSpec.Dark {
										dividerAlpha = 0.65
									}
									ui.Box().Key(key).
										Role(ui.RoleSeparator).
										Label(key).
										Style(
											s.Width(s.Fill),
											s.Height(2),
											s.Margin(SpaceTight, Space1),
											s.Background(s.Palette.BorderStrong.Alpha(dividerAlpha)),
										)
								}

								if sessionCount > 0 {
									renderSectionHeader("composer-ac-section-sessions", "◈", s.Palette.Accent, m.AutocompleteSessionsSection(), sessionCount)
									for i := 0; i < sessionCount; i++ {
										renderItemRow(i, items[i])
									}
								}

								if sessionCount > 0 && (roleCount > 0 || fileCount > 0) {
									renderSectionDivider("composer-ac-section-divider")
								}

								if roleCount > 0 {
									renderSectionHeader("composer-ac-section-roles", "✦", s.Palette.Accent, m.AutocompleteSectionRoles(), roleCount)
									for i := roleStart; i < fileStart; i++ {
										renderItemRow(i, items[i])
									}
								}

								if roleCount > 0 && fileCount > 0 {
									divKey := "composer-ac-section-divider-roles"
									if sessionCount == 0 {
										divKey = "composer-ac-section-divider"
									}
									renderSectionDivider(divKey)
								}

								if fileCount > 0 {
									if app.composerACHasSiblingSessions || app.composerACHasRoles {
										renderSectionHeader("composer-ac-section-files", "◫", s.Palette.TextMuted, m.AutocompleteFilesSection(), fileCount)
									}
									for i := fileStart; i < len(items); i++ {
										renderItemRow(i, items[i])
									}
								}
								return
							}

							for i, it := range items {
								renderItemRow(i, it)
							}
						})
					})
				})
		})
	})
}
