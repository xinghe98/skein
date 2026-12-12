package gui

import (
	"context"
	"path"
	"sort"
	"strings"
	"time"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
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

type composerACItem struct {
	Kind       composerACKind
	InsertText string
	Primary    string
	Secondary  string
	InputHint  string
	Badge      string
	FilePath   string
	Modified   bool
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
		return
	}
	blocked := app.isComposerInputBlocked()
	if blocked || app.vim.Context() != vim.CtxComposer || (app.vimEnabled && app.vim.Mode() != vim.ModeInsert) {
		app.composerACKind = composerACNone
		app.composerACItems = nil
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
		return app.buildFileACItems(th, query)
	case composerACCommands:
		return app.buildCommandACItems(th, query)
	default:
		return nil
	}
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
			snap := app.pool.Snapshot()
			for _, fp := range snap.WorktreeFiles[cacheKey] {
				addFile(fp, false)
			}
			if projID != "" && cacheKey != "project:"+projID {
				for _, fp := range snap.WorktreeFiles["project:"+projID] {
					addFile(fp, false)
				}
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
	q := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(query, "\\", "/")))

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
		out = append(out, composerACItem{
			Kind:       composerACFiles,
			InsertText: "@" + rf.path + " ",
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
		snap := app.pool.Snapshot()
		cmds = snap.SessionCommands[th.ID]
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

	if item.Kind == composerACFiles && item.FilePath != "" {
		if app.composerPickedFiles == nil {
			app.composerPickedFiles = make(map[string]bool)
		}
		app.composerPickedFiles[item.FilePath] = true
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

// extractPromptAttachments resolves @file mentions in prompt text against picked files,
// workspace file indexes, and current diff files so adapters receive native ContextAttachments.
func (app *App) extractPromptAttachments(th *threadItem, text string) []protocol.ContextAttachment {
	if strings.TrimSpace(text) == "" {
		return nil
	}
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

	seen := make(map[string]bool)
	var out []protocol.ContextAttachment
	for _, field := range strings.Fields(text) {
		if !strings.HasPrefix(field, "@") || len(field) < 2 {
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
		if matched == "" || seen[matched] {
			continue
		}
		seen[matched] = true
		out = append(out, protocol.ContextAttachment{
			Kind: "file",
			Path: matched,
		})
	}
	return out
}

func formatContextAttachmentChips(atts []protocol.ContextAttachment) []string {
	if len(atts) == 0 {
		return nil
	}
	out := make([]string, 0, len(atts))
	for _, a := range atts {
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
					m := app.msgs()
					if app.composerACKind == composerACCommands {
						return m.AutocompleteCommandsTitle()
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
						m := app.msgs()
						if app.composerACKind == composerACCommands {
							return m.AutocompleteCommandsTitle()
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
				Style(s.Width(s.Fill), s.MaxHeight(220)).
				Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(SpaceHair)).Children(func() {
						ui.Dynamic(func() {
							app.composerRev.Get()
							app.overlayRev.Get()
							app.themeRev.Get()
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

							for i, it := range items {
								i, it := i, it
								isSel := i == app.composerACIdx
								rowKey := "composer-ac-item-" + it.InsertText
								rowLabel := it.Primary
								if it.Secondary != "" && it.Kind == composerACFiles {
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
						})
					})
				})
		})
	})
}
