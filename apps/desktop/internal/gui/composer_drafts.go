package gui

import (
	"encoding/json"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui/editor"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

type composerDraftEntry struct {
	Text           string                            `json:"text,omitempty"`
	Attachments    []protocol.ContextAttachment      `json:"attachments,omitempty"`
	AttachmentMeta map[string]composerAttachmentInfo `json:"-"`
	PickedFiles    map[string]bool                   `json:"picked_files,omitempty"`
	PickedSessions map[string]pickedSessionMention   `json:"picked_sessions,omitempty"`
	UpdatedAtMs    int64                             `json:"updated_at_ms,omitempty"`
}

type projectNewDraftEntry struct {
	composerDraftEntry
	Harness        protocol.HarnessKind `json:"harness,omitempty"`
	Model          string               `json:"model,omitempty"`
	Effort         string               `json:"effort,omitempty"`
	AccessMode     protocol.AccessMode  `json:"access_mode,omitempty"`
	WorktreeID     string               `json:"worktree_id,omitempty"`
	WorktreeBranch string               `json:"worktree_branch,omitempty"`
	CreateWorktree bool                 `json:"create_worktree,omitempty"`
}

type persistedComposerDraftsFile struct {
	Version          int                             `json:"version"`
	SessionDrafts    map[string]composerDraftEntry   `json:"session_drafts,omitempty"`
	ProjectNewDrafts map[string]projectNewDraftEntry `json:"project_new_drafts,omitempty"`
}

func cloneComposerDraftEntry(in composerDraftEntry) composerDraftEntry {
	out := composerDraftEntry{
		Text:        in.Text,
		UpdatedAtMs: in.UpdatedAtMs,
	}
	if len(in.Attachments) > 0 {
		out.Attachments = slices.Clone(in.Attachments)
	}
	if len(in.AttachmentMeta) > 0 {
		out.AttachmentMeta = maps.Clone(in.AttachmentMeta)
	}
	if len(in.PickedFiles) > 0 {
		out.PickedFiles = maps.Clone(in.PickedFiles)
	}
	if len(in.PickedSessions) > 0 {
		out.PickedSessions = maps.Clone(in.PickedSessions)
	}
	return out
}

func stripInlineBlobsForDisk(in composerDraftEntry) composerDraftEntry {
	out := cloneComposerDraftEntry(in)
	out.AttachmentMeta = nil
	if len(out.Attachments) > 0 {
		sanitized := make([]protocol.ContextAttachment, 0, len(out.Attachments))
		for _, att := range out.Attachments {
			if strings.HasPrefix(strings.ToLower(strings.TrimSpace(att.Content)), "data:") {
				att.Content = ""
			}
			sanitized = append(sanitized, att)
		}
		out.Attachments = sanitized
	}
	return out
}

func restoredAttachmentInfo(att protocol.ContextAttachment) composerAttachmentInfo {
	key := strings.TrimSpace(att.Path)
	norm := strings.ReplaceAll(key, "\\", "/")
	base := path.Base(norm)
	if base == "." || base == "/" {
		base = key
	}
	return composerAttachmentInfo{
		Key:      key,
		BaseName: base,
		RelPath:  key,
		Category: protocol.ClassifyArtifactCategory(key),
		IsImage:  protocol.IsImageContextAttachment(att),
	}
}

func (app *App) ensureDraftMaps() {
	if app.sessionDrafts == nil {
		app.sessionDrafts = make(map[string]composerDraftEntry)
	}
	if app.projectNewDrafts == nil {
		app.projectNewDrafts = make(map[string]projectNewDraftEntry)
	}
}

func (app *App) currentDraftProjectID() string {
	if app == nil || !app.draftProjectMode {
		return ""
	}
	if id := strings.TrimSpace(app.selectedProjectID); id != "" {
		if pg := app.projectByID(id); pg != nil {
			return pg.ID
		}
	}
	if pg := app.activeProject(); pg != nil {
		return pg.ID
	}
	return ""
}

func (app *App) currentDraftSessionID() string {
	if app == nil || app.draftProjectMode {
		return ""
	}
	if id := strings.TrimSpace(app.activeThreadID); id != "" {
		if th := app.threadByID(id); th != nil {
			return th.ID
		}
	}
	return ""
}

func (app *App) captureCurrentComposerDraftEntry(syncEditor bool) composerDraftEntry {
	if syncEditor && app.composerCtrl != nil && (!app.vimEnabled || app.vim.Mode() == vim.ModeInsert) {
		app.composerCtrl.syncFromEditorInInsert()
	}
	return composerDraftEntry{
		Text:           app.composerDraft,
		Attachments:    slices.Clone(app.composerAttachments),
		AttachmentMeta: maps.Clone(app.composerAttachmentMeta),
		PickedFiles:    maps.Clone(app.composerPickedFiles),
		PickedSessions: maps.Clone(app.composerPickedSessions),
		UpdatedAtMs:    app.clockNow().UnixMilli(),
	}
}

func (app *App) captureCurrentProjectNewDraftEntry(syncEditor bool) projectNewDraftEntry {
	base := app.captureCurrentComposerDraftEntry(syncEditor)
	wtID := app.draftWorktreeID
	wtBranch := app.draftWorktreeBranch
	createWT := app.draftCreateWorktree
	if !app.projectIsGit(app.currentDraftProjectID()) {
		wtID = ""
		wtBranch = ""
		createWT = false
	}
	return projectNewDraftEntry{
		composerDraftEntry: base,
		Harness:            app.preferredHarness,
		Model:              app.draftModel,
		Effort:             app.draftEffort,
		AccessMode:         app.draftAccessMode,
		WorktreeID:         wtID,
		WorktreeBranch:     wtBranch,
		CreateWorktree:     createWT,
	}
}

// syncCurrentComposerDraftInMemory updates the active session or draft-project
// entry in memory without disk I/O or per-keystroke sidebar re-renders.
func (app *App) syncCurrentComposerDraftInMemory() {
	if app == nil {
		return
	}
	app.ensureDraftMaps()
	if app.draftProjectMode {
		projID := app.currentDraftProjectID()
		if projID == "" {
			return
		}
		_, had := app.projectNewDrafts[projID]
		if !client.HasComposerDraftContent(app.composerDraft, app.composerAttachments) {
			if had {
				delete(app.projectNewDrafts, projID)
				app.notifySidebar()
			}
			return
		}
		app.projectNewDrafts[projID] = app.captureCurrentProjectNewDraftEntry(false)
		if !had {
			app.notifySidebar()
		}
		return
	}
	sessID := app.currentDraftSessionID()
	if sessID == "" {
		return
	}
	if !client.HasComposerDraftContent(app.composerDraft, app.composerAttachments) {
		delete(app.sessionDrafts, sessID)
		return
	}
	app.sessionDrafts[sessID] = app.captureCurrentComposerDraftEntry(false)
}

// saveCurrentComposerDraft flushes the live editor buffer and attachments into
// the outgoing session or project-draft slot and persists drafts to disk.
func (app *App) saveCurrentComposerDraft() {
	if app == nil {
		return
	}
	app.ensureDraftMaps()
	if app.composerCtrl != nil && (!app.vimEnabled || app.vim.Mode() == vim.ModeInsert) {
		app.composerCtrl.syncFromEditorInInsert()
	}
	if app.draftProjectMode {
		projID := app.currentDraftProjectID()
		if projID == "" {
			return
		}
		if !client.HasComposerDraftContent(app.composerDraft, app.composerAttachments) {
			if _, ok := app.projectNewDrafts[projID]; ok {
				delete(app.projectNewDrafts, projID)
				app.persistComposerDrafts()
			}
			return
		}
		app.projectNewDrafts[projID] = app.captureCurrentProjectNewDraftEntry(false)
		app.persistComposerDrafts()
		return
	}
	sessID := app.currentDraftSessionID()
	if sessID == "" {
		return
	}
	if !client.HasComposerDraftContent(app.composerDraft, app.composerAttachments) {
		if _, ok := app.sessionDrafts[sessID]; ok {
			delete(app.sessionDrafts, sessID)
			app.persistComposerDrafts()
		}
		return
	}
	app.sessionDrafts[sessID] = app.captureCurrentComposerDraftEntry(false)
	app.persistComposerDrafts()
}

func (app *App) applyComposerDraftEntry(entry composerDraftEntry, hasEntry bool) {
	if app.composerCtrl != nil {
		app.composerCtrl.disarmDoubleCtrlC()
	}
	app.resetComposerPromptHistory()
	app.resetComposerAutocompleteForContextSwitch()
	if app.composerPickedFiles == nil {
		app.composerPickedFiles = make(map[string]bool)
	} else {
		clear(app.composerPickedFiles)
	}
	if app.composerPickedSessions == nil {
		app.composerPickedSessions = make(map[string]pickedSessionMention)
	} else {
		clear(app.composerPickedSessions)
	}
	app.composerAttachments = nil
	if app.composerAttachmentMeta == nil {
		app.composerAttachmentMeta = make(map[string]composerAttachmentInfo)
	} else {
		clear(app.composerAttachmentMeta)
	}

	if hasEntry && client.HasComposerDraftContent(entry.Text, entry.Attachments) {
		app.composerDraft = entry.Text
		if len(entry.Attachments) > 0 {
			app.composerAttachments = slices.Clone(entry.Attachments)
			for _, att := range app.composerAttachments {
				key := strings.TrimSpace(att.Path)
				if key == "" {
					continue
				}
				if info, ok := entry.AttachmentMeta[key]; ok {
					app.composerAttachmentMeta[key] = info
				} else {
					app.composerAttachmentMeta[key] = restoredAttachmentInfo(att)
				}
			}
		}
		for k, v := range entry.PickedFiles {
			app.composerPickedFiles[k] = v
		}
		for k, v := range entry.PickedSessions {
			app.composerPickedSessions[k] = v
		}
	} else {
		app.composerDraft = ""
	}

	app.syncComposerFromDraft()
	if app.composerCtrl != nil && app.composerDraft != "" {
		endPos := len(app.composerDraft)
		app.composerCtrl.buf.SetSelection(endPos, endPos)
		app.composerCtrl.syncSelectionToState()
		app.composerCtrl.state.Refresh()
		if app.vim.Mode() == vim.ModeInsert {
			app.vim.SetTokenPrefix(app.composerCtrl.buf.TokenPrefixAtCursor())
		}
	}
}

// loadComposerDraftForCurrentContext restores the saved draft (if any) for the
// newly active session or draft-project mode, placing the cursor at the end.
func (app *App) loadComposerDraftForCurrentContext() {
	if app == nil {
		return
	}
	app.ensureDraftMaps()
	if app.draftProjectMode {
		projID := app.currentDraftProjectID()
		if projID != "" {
			if entry, ok := app.projectNewDrafts[projID]; ok && client.HasComposerDraftContent(entry.Text, entry.Attachments) {
				if app.isKnownStructuredHarness(entry.Harness) {
					app.preferredHarness = entry.Harness
				}
				if strings.TrimSpace(entry.Model) != "" {
					app.draftModel = entry.Model
				}
				if strings.TrimSpace(entry.Effort) != "" {
					app.draftEffort = entry.Effort
				}
				if entry.AccessMode != "" {
					app.draftAccessMode = entry.AccessMode
				}
				if !app.projectIsGit(projID) {
					app.draftWorktreeID = ""
					app.draftWorktreeBranch = ""
					app.draftCreateWorktree = false
				} else {
					if strings.TrimSpace(entry.WorktreeID) != "" {
						app.draftWorktreeID = entry.WorktreeID
					}
					if strings.TrimSpace(entry.WorktreeBranch) != "" {
						app.draftWorktreeBranch = entry.WorktreeBranch
					}
					if entry.CreateWorktree {
						app.draftCreateWorktree = true
					}
				}
				app.applyComposerDraftEntry(entry.composerDraftEntry, true)
				return
			}
		}
		app.applyComposerDraftEntry(composerDraftEntry{}, false)
		return
	}
	sessID := app.currentDraftSessionID()
	if sessID != "" {
		if entry, ok := app.sessionDrafts[sessID]; ok && client.HasComposerDraftContent(entry.Text, entry.Attachments) {
			app.applyComposerDraftEntry(entry, true)
			return
		}
	}
	app.applyComposerDraftEntry(composerDraftEntry{}, false)
}

// clearActiveComposerDraft removes the saved draft entry for the active session
// or draft-project slot and persists the change.
func (app *App) clearActiveComposerDraft() bool {
	if app == nil {
		return false
	}
	app.ensureDraftMaps()
	removed := false
	if app.draftProjectMode {
		if projID := app.currentDraftProjectID(); projID != "" {
			if _, ok := app.projectNewDrafts[projID]; ok {
				delete(app.projectNewDrafts, projID)
				removed = true
			}
		}
	} else if sessID := app.currentDraftSessionID(); sessID != "" {
		if _, ok := app.sessionDrafts[sessID]; ok {
			delete(app.sessionDrafts, sessID)
			removed = true
		}
	}
	if removed {
		app.persistComposerDrafts()
	}
	return removed
}

// clearComposerInput clears the live composer text, attachments, autocomplete,
// double-Ctrl+C state, and removes the active draft slot.
func (app *App) clearComposerInput() {
	if app == nil {
		return
	}
	app.clearActiveComposerDraft()
	app.resetComposerPromptHistory()
	if app.composerCtrl != nil {
		app.composerCtrl.disarmDoubleCtrlC()
	}
	app.composerDraft = ""
	if app.composerPickedFiles != nil {
		clear(app.composerPickedFiles)
	}
	if app.composerPickedSessions != nil {
		clear(app.composerPickedSessions)
	}
	app.clearComposerAttachments()
	app.resetComposerAutocompleteForContextSwitch()
	app.syncComposerFromDraft()
	app.notifyComposer()
	app.notifySidebar()
}

// discardSessionDraft removes a saved session draft (and clears the composer if
// that session is currently active).
func (app *App) discardSessionDraft(threadID string) {
	if app == nil || strings.TrimSpace(threadID) == "" {
		return
	}
	app.ensureDraftMaps()
	delete(app.sessionDrafts, threadID)
	if !app.draftProjectMode && app.activeThreadID == threadID {
		app.resetComposerPromptHistory()
		if app.composerCtrl != nil {
			app.composerCtrl.disarmDoubleCtrlC()
		}
		app.composerDraft = ""
		if app.composerPickedFiles != nil {
			clear(app.composerPickedFiles)
		}
		if app.composerPickedSessions != nil {
			clear(app.composerPickedSessions)
		}
		app.clearComposerAttachments()
		app.resetComposerAutocompleteForContextSwitch()
		app.syncComposerFromDraft()
	}
	app.persistComposerDrafts()
	app.notifySidebar()
	app.notifyComposer()
}

// discardProjectNewDraft removes a saved project new-session draft (and clears
// the composer if currently editing that project's draft).
func (app *App) discardProjectNewDraft(projectID string) {
	if app == nil || strings.TrimSpace(projectID) == "" {
		return
	}
	app.ensureDraftMaps()
	delete(app.projectNewDrafts, projectID)
	if app.draftProjectMode && app.currentDraftProjectID() == projectID {
		app.resetComposerPromptHistory()
		if app.composerCtrl != nil {
			app.composerCtrl.disarmDoubleCtrlC()
		}
		app.composerDraft = ""
		if app.composerPickedFiles != nil {
			clear(app.composerPickedFiles)
		}
		if app.composerPickedSessions != nil {
			clear(app.composerPickedSessions)
		}
		app.clearComposerAttachments()
		app.resetComposerAutocompleteForContextSwitch()
		app.syncComposerFromDraft()
	}
	app.persistComposerDrafts()
	app.notifySidebar()
	app.notifyComposer()
}

// openDraftProjectMode saves the outgoing draft, switches into draftProjectMode
// for projects[projIdx], restores any saved projectNewDrafts entry, and focuses
// the composer in standard mode.
func (app *App) openDraftProjectMode(projIdx int) {
	if app == nil || len(app.projects) == 0 {
		return
	}
	projIdx = max(0, min(projIdx, len(app.projects)-1))
	pg := app.projects[projIdx]
	if pg == nil {
		return
	}
	alreadySameDraft := app.draftProjectMode && app.activeThread() == nil && app.currentDraftProjectID() == pg.ID
	if !alreadySameDraft {
		app.saveCurrentComposerDraft()
	}
	if app.sessionCreateInFlight {
		app.sessionCreateUserNavigatedAway = true
	}
	if app.awaitingNewThreadID != "" {
		app.awaitingNewThreadID = ""
		app.awaitingNewThreadUntil = time.Time{}
	}
	app.selectedProjIdx = projIdx
	app.selectedProjectID = pg.ID
	if app.collapsedProjects != nil {
		app.collapsedProjects[pg.ID] = false
	}
	app.draftProjectMode = true
	app.draftProjectExplicit = true
	app.viewingArchivedThread = nil
	app.viewingEphemeralThread = nil
	app.subagentTrayExpanded = false
	app.activeThreadID = ""
	app.syncActiveThreadIDSig()
	if !alreadySameDraft {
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
		app.commitPopoverOpen.Set(false)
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
		app.draftModel = ""
		app.draftEffort = ""
		app.draftWorktreeID = ""
		app.draftWorktreeBranch = ""
		app.draftCreateWorktree = false
		app.loadComposerDraftForCurrentContext()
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
	}
	app.focusStandardComposerIfReady()
	app.notifyWorkspace()
	app.notifyOverlay()
}

func (app *App) hasSessionDraft(threadID string) bool {
	if app == nil || strings.TrimSpace(threadID) == "" {
		return false
	}
	if !app.draftProjectMode && app.activeThreadID == threadID {
		if client.HasComposerDraftContent(app.composerDraft, app.composerAttachments) {
			return true
		}
	}
	entry, ok := app.sessionDrafts[threadID]
	return ok && client.HasComposerDraftContent(entry.Text, entry.Attachments)
}

func (app *App) hasProjectNewDraft(projectID string) bool {
	if app == nil || strings.TrimSpace(projectID) == "" {
		return false
	}
	if app.draftProjectMode && app.currentDraftProjectID() == projectID {
		if client.HasComposerDraftContent(app.composerDraft, app.composerAttachments) {
			return true
		}
	}
	entry, ok := app.projectNewDrafts[projectID]
	return ok && client.HasComposerDraftContent(entry.Text, entry.Attachments)
}

func (app *App) threadDraftSnippet(threadID string, isActive bool) string {
	if app == nil || isActive || strings.TrimSpace(threadID) == "" {
		return ""
	}
	entry, ok := app.sessionDrafts[threadID]
	if !ok {
		return ""
	}
	has, snippet := client.FormatComposerDraftSnippet(entry.Text, entry.Attachments, app.effectiveLocale())
	if !has {
		return ""
	}
	return snippet
}

func (app *App) projectNewDraftSnippet(projectID string, isActiveDraft bool) string {
	if app == nil || isActiveDraft || strings.TrimSpace(projectID) == "" {
		return ""
	}
	entry, ok := app.projectNewDrafts[projectID]
	if !ok {
		return ""
	}
	has, snippet := client.FormatComposerDraftSnippet(entry.Text, entry.Attachments, app.effectiveLocale())
	if !has {
		return ""
	}
	return snippet
}

func (app *App) projectNewDraftMatchesQuery(projID, rawQuery string) bool {
	if !app.hasProjectNewDraft(projID) {
		return false
	}
	q := strings.ToLower(strings.TrimSpace(rawQuery))
	if q == "" {
		return true
	}
	pg := app.projectByID(projID)
	if pg == nil {
		return false
	}
	entry := app.projectNewDrafts[projID]
	draftText := entry.Text
	if app.draftProjectMode && app.currentDraftProjectID() == projID && app.composerDraft != "" {
		draftText = app.composerDraft
	}
	branchMatch := pg.IsGit() && strings.Contains(strings.ToLower(entry.WorktreeBranch), q)
	return strings.Contains(strings.ToLower(pg.Name), q) ||
		strings.Contains(strings.ToLower(draftText), q) ||
		branchMatch ||
		strings.Contains(strings.ToLower(app.msgs().SidebarNewThread()), q)
}

func (app *App) visibleProjectNewDraftIDs() []string {
	if app == nil || (len(app.projectNewDrafts) == 0 && !app.draftProjectMode) {
		return nil
	}
	q := ensureString(&app.sidebarQuery).Peek()
	type draftOrder struct {
		projID    string
		updatedAt int64
	}
	items := make([]draftOrder, 0, len(app.projectNewDrafts)+1)
	seen := make(map[string]bool, len(app.projectNewDrafts)+1)
	for _, pg := range app.projects {
		if pg == nil || pg.ID == "" || seen[pg.ID] || !app.matchesSidebarHostFilter(pg.HostID) {
			continue
		}
		if !app.projectNewDraftMatchesQuery(pg.ID, q) {
			continue
		}
		entry := app.projectNewDrafts[pg.ID]
		seen[pg.ID] = true
		items = append(items, draftOrder{projID: pg.ID, updatedAt: entry.UpdatedAtMs})
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].updatedAt != items[j].updatedAt {
			return items[i].updatedAt > items[j].updatedAt
		}
		return items[i].projID < items[j].projID
	})
	ids := make([]string, len(items))
	for i, it := range items {
		ids[i] = it.projID
	}
	return ids
}

func (app *App) composerDraftsFilePath() string {
	if app == nil || app.headless {
		return ""
	}
	dir := strings.TrimSpace(app.homeDir)
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "drafts.json")
}

func (app *App) loadPersistedComposerDrafts() {
	fp := app.composerDraftsFilePath()
	if fp == "" {
		return
	}
	data, err := os.ReadFile(fp)
	if err != nil || len(data) == 0 {
		return
	}
	var payload persistedComposerDraftsFile
	if err := json.Unmarshal(data, &payload); err != nil {
		return
	}
	app.ensureDraftMaps()
	for id, entry := range payload.SessionDrafts {
		if strings.TrimSpace(id) == "" || !client.HasComposerDraftContent(entry.Text, entry.Attachments) {
			continue
		}
		app.sessionDrafts[id] = cloneComposerDraftEntry(entry)
	}
	for id, entry := range payload.ProjectNewDrafts {
		if strings.TrimSpace(id) == "" || !client.HasComposerDraftContent(entry.Text, entry.Attachments) {
			continue
		}
		cp := entry
		cp.composerDraftEntry = cloneComposerDraftEntry(entry.composerDraftEntry)
		app.projectNewDrafts[id] = cp
	}
}

func (app *App) persistComposerDrafts() {
	fp := app.composerDraftsFilePath()
	if fp == "" {
		return
	}
	payload := persistedComposerDraftsFile{
		Version:          1,
		SessionDrafts:    make(map[string]composerDraftEntry),
		ProjectNewDrafts: make(map[string]projectNewDraftEntry),
	}
	for id, entry := range app.sessionDrafts {
		if strings.TrimSpace(id) == "" || !client.HasComposerDraftContent(entry.Text, entry.Attachments) {
			continue
		}
		payload.SessionDrafts[id] = stripInlineBlobsForDisk(entry)
	}
	for id, entry := range app.projectNewDrafts {
		if strings.TrimSpace(id) == "" || !client.HasComposerDraftContent(entry.Text, entry.Attachments) {
			continue
		}
		cp := entry
		cp.composerDraftEntry = stripInlineBlobsForDisk(entry.composerDraftEntry)
		payload.ProjectNewDrafts[id] = cp
	}
	if len(payload.SessionDrafts) == 0 && len(payload.ProjectNewDrafts) == 0 {
		_ = os.Remove(fp)
		return
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(fp), 0o700); err != nil {
		return
	}
	tmp := fp + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, fp)
}
