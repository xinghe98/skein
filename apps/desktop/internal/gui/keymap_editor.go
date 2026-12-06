package gui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/config"
	"github.com/xinghe98/skein/internal/plugin"
	"github.com/xinghe98/skein/internal/vim"
)

const (
	keymapFilterAll      = "all"
	keymapFilterBound    = "bound"
	keymapFilterUnbound  = "unbound"
	keymapFilterCustom   = "custom"
	keymapFilterConflict = "conflict"

	keymapModeBoth = "BOTH"
)

type keymapEditorRow struct {
	Bound          bool
	Binding        vim.EffectiveBinding
	ActionID       string
	Target         string
	Description    string
	Scope          string
	SourceText     string
	SourceCol      ui.Color
	PluginOwner    string
	IsDefaultLayer bool
	IsCustomized   bool
	HasConflict    bool
	ConflictNames  string
}

type keymapCatalogSnapshot struct {
	Rows          []keymapEditorRow
	TotalActions  int
	BoundActions  int
	UnboundCount  int
	BoundRowCount int
	CustomCount   int
	ConflictCount int
	HasTOMLRules  bool
}

func (app *App) hasKeymapTOMLDiagnostic() bool {
	for _, d := range app.diagnostics {
		if strings.EqualFold(filepath.Base(d.File), "keymap.toml") {
			return true
		}
	}
	return false
}

func (app *App) keymapSourceBadge(spec ThemeSpec, src vim.BindingSource, bound bool) (string, ui.Color) {
	m := app.msgs()
	if !bound {
		return m.SettingsKeymapSourceUnbound(), spec.UI.TextMuted
	}
	switch src {
	case vim.SourcePreset:
		return m.SettingsKeymapSourcePreset(), spec.UI.TextMuted
	case vim.SourceBuiltinPlugin:
		return m.SettingsKeymapSourceBuiltinPlugin(), spec.StatusVisual
	case vim.SourceTOML:
		return m.SettingsKeymapSourceTOML(), spec.BadgeSuccess
	case vim.SourcePlugin:
		return m.SettingsKeymapSourcePlugin(), spec.StatusVisual
	case vim.SourceApp:
		return m.SettingsKeymapSourceApp(), spec.UI.Accent
	default:
		return m.SettingsKeymapSourceApp(), spec.UI.Accent
	}
}

func primaryActionOfBinding(eb vim.EffectiveBinding) string {
	if eb.ActionID != "" {
		return eb.ActionID
	}
	if len(eb.Pipeline) > 0 {
		return eb.Pipeline[0].Action
	}
	return ""
}

func isDefaultBindingSource(src vim.BindingSource) bool {
	return src == vim.SourcePreset || src == vim.SourceBuiltinPlugin || src == vim.SourceApp
}

func (app *App) actionOwnerPlugin(actionID string) string {
	if app.pluginMgr == nil || actionID == "" {
		return ""
	}
	return app.pluginMgr.ActionOwnerPlugin(actionID)
}

func (app *App) buildKeymapCatalog(spec ThemeSpec) keymapCatalogSnapshot {
	allSpecs := app.vim.Registry().List()
	effective := app.vim.EffectiveBindings()
	defaults := app.vim.DefaultBindings()
	tomlRules := app.vim.TOMLRules()

	// Map each actionID to its default binding slots so we can detect unbinds and resets.
	defaultSlotsByAction := make(map[string][]vim.BindingSlot, len(defaults))
	for _, d := range defaults {
		act := primaryActionOfBinding(d)
		if act == "" {
			continue
		}
		defaultSlotsByAction[act] = append(defaultSlotsByAction[act], vim.BindingSlot{
			Mode:     d.Mode,
			Context:  d.Context,
			Sequence: d.Sequence,
		})
	}

	// Detect which actions have TOML overrides (either custom binds or unbinds of default slots).
	customizedActions := make(map[string]bool)
	unboundSlots := make(map[string]bool)
	for _, r := range tomlRules {
		if r.ActionID != "" {
			customizedActions[r.ActionID] = true
		}
		for _, st := range r.Pipeline {
			if st.Action != "" {
				customizedActions[st.Action] = true
			}
		}
		if r.Unbind {
			ctx := r.Context
			if ctx == "" {
				ctx = vim.CtxGlobal
			}
			norm := app.vim.NormalizeSequence(r.Sequence)
			unboundSlots[fmt.Sprintf("%s|%s|%s", r.Mode, ctx, norm)] = true
		}
	}
	for act, slots := range defaultSlotsByAction {
		for _, s := range slots {
			k := fmt.Sprintf("%s|%s|%s", s.Mode, s.Context, app.vim.NormalizeSequence(s.Sequence))
			if unboundSlots[k] {
				customizedActions[act] = true
				break
			}
		}
	}

	// Precompute real cross-action conflicts among currently active bindings.
	conflictMap := make(map[int][]string)
	for i := range effective {
		a := effective[i]
		actA := formatBindingTarget(a)
		tokA := a.Tokens
		if len(tokA) == 0 {
			tokA = vim.SplitSequence(a.Sequence)
		}
		for j := i + 1; j < len(effective); j++ {
			b := effective[j]
			if a.Mode != b.Mode || !vim.HasContextOverlap(a.Context, b.Context) {
				continue
			}
			actB := formatBindingTarget(b)
			if actA == actB {
				continue
			}
			tokB := b.Tokens
			if len(tokB) == 0 {
				tokB = vim.SplitSequence(b.Sequence)
			}
			if sequencesOverlap(tokA, tokB) {
				conflictMap[i] = appendUniqueString(conflictMap[i], actB)
				conflictMap[j] = appendUniqueString(conflictMap[j], actA)
			}
		}
	}

	boundActionSet := make(map[string]bool, len(effective))
	rows := make([]keymapEditorRow, 0, len(effective)+32)
	var customCount, conflictCount int

	for idx, eb := range effective {
		actID := primaryActionOfBinding(eb)
		if actID != "" {
			boundActionSet[actID] = true
		}
		ctxLocalized := app.localizedContextName(eb.Context)
		scope := fmt.Sprintf("%s · %s", eb.Mode, ctxLocalized)
		target := formatBindingTarget(eb)
		desc := eb.Description
		if eb.ActionID != "" {
			desc = app.localizedActionDesc(eb.ActionID, eb.Description)
		} else if actID != "" {
			desc = app.localizedActionDesc(actID, eb.Description)
		}
		srcText, srcCol := app.keymapSourceBadge(spec, eb.Source, true)
		isCustom := eb.Source == vim.SourceTOML || eb.Source == vim.SourcePlugin || (actID != "" && customizedActions[actID])
		conflicts := conflictMap[idx]
		hasConflict := len(conflicts) > 0
		if isCustom {
			customCount++
		}
		if hasConflict {
			conflictCount++
		}
		rows = append(rows, keymapEditorRow{
			Bound:          true,
			Binding:        eb,
			ActionID:       actID,
			Target:         target,
			Description:    desc,
			Scope:          scope,
			SourceText:     srcText,
			SourceCol:      srcCol,
			PluginOwner:    app.actionOwnerPlugin(actID),
			IsDefaultLayer: isDefaultBindingSource(eb.Source),
			IsCustomized:   isCustom,
			HasConflict:    hasConflict,
			ConflictNames:  strings.Join(conflicts, ", "),
		})
	}

	// Append every registered Action that currently has zero active bindings.
	totalActions := 0
	boundActions := 0
	unboundRows := make([]keymapEditorRow, 0, 32)
	for _, sp := range allSpecs {
		if strings.HasPrefix(sp.ID, "lua.keymap.") {
			continue
		}
		totalActions++
		if boundActionSet[sp.ID] {
			boundActions++
			continue
		}
		srcText, srcCol := app.keymapSourceBadge(spec, "", false)
		isCustom := customizedActions[sp.ID]
		if isCustom {
			customCount++
		}
		unboundRows = append(unboundRows, keymapEditorRow{
			Bound:        false,
			ActionID:     sp.ID,
			Target:       sp.ID,
			Description:  app.localizedActionDesc(sp.ID, sp.Description),
			Scope:        "—",
			SourceText:   srcText,
			SourceCol:    srcCol,
			PluginOwner:  app.actionOwnerPlugin(sp.ID),
			IsCustomized: isCustom,
		})
	}
	sort.Slice(unboundRows, func(i, j int) bool {
		return unboundRows[i].ActionID < unboundRows[j].ActionID
	})
	rows = append(rows, unboundRows...)

	return keymapCatalogSnapshot{
		Rows:          rows,
		TotalActions:  totalActions,
		BoundActions:  boundActions,
		UnboundCount:  len(unboundRows),
		BoundRowCount: len(effective),
		CustomCount:   customCount,
		ConflictCount: conflictCount,
		HasTOMLRules:  len(tomlRules) > 0,
	}
}

func sequencesOverlap(a, b []string) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	minLen := min(len(a), len(b))
	for i := 0; i < minLen; i++ {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func appendUniqueString(dst []string, val string) []string {
	for _, existing := range dst {
		if existing == val {
			return dst
		}
	}
	return append(dst, val)
}

func (app *App) inferDefaultModeAndContext(actionID string) (modeChoice string, ctx vim.Context) {
	if !app.vimEnabled {
		if strings.HasPrefix(actionID, "composer.") {
			return string(vim.ModeInsert), vim.CtxComposer
		}
		return keymapModeBoth, vim.CtxGlobal
	}
	switch {
	case strings.HasPrefix(actionID, "composer."):
		return string(vim.ModeInsert), vim.CtxComposer
	case strings.HasPrefix(actionID, "timeline."), strings.HasPrefix(actionID, "search."), strings.HasPrefix(actionID, "buf."):
		return string(vim.ModeNormal), vim.CtxTimeline
	case strings.HasPrefix(actionID, "sidebar."):
		return string(vim.ModeNormal), vim.CtxSidebar
	case strings.HasPrefix(actionID, "diff."), strings.HasPrefix(actionID, "right."):
		return string(vim.ModeNormal), vim.CtxDiff
	case strings.HasPrefix(actionID, "approval."):
		return string(vim.ModeNormal), vim.CtxGlobal
	case strings.HasPrefix(actionID, "pty."):
		return string(vim.ModeTerminal), vim.CtxPTY
	default:
		return string(vim.ModeNormal), vim.CtxGlobal
	}
}

func (app *App) openKeymapRecorder(row keymapEditorRow, isAdd bool) {
	actionID := row.ActionID
	if actionID == "" {
		return
	}
	app.keymapEditOpen = true
	app.keymapEditActionID = actionID
	app.keymapEditIsAdd = isAdd
	app.keymapEditErr = ""
	app.keymapEditRecording = true

	if row.Bound && !isAdd {
		slot := vim.BindingSlot{
			Mode:     row.Binding.Mode,
			Context:  row.Binding.Context,
			Sequence: row.Binding.Sequence,
		}
		app.keymapEditOrigSlot = &slot
		app.keymapEditOrigIsDefault = row.IsDefaultLayer
		app.keymapEditModeChoice = string(row.Binding.Mode)
		app.keymapEditContext = row.Binding.Context
		app.keymapEditSeq = row.Binding.Sequence
	} else {
		app.keymapEditOrigSlot = nil
		app.keymapEditOrigIsDefault = false
		modeChoice, ctx := app.inferDefaultModeAndContext(actionID)
		app.keymapEditModeChoice = modeChoice
		app.keymapEditContext = ctx
		app.keymapEditSeq = ""
	}
	app.modalRootHandle.Focus()
}

func (app *App) closeKeymapRecorder() {
	app.keymapEditOpen = false
	app.keymapEditRecording = false
	app.keymapEditErr = ""
	app.keymapEditOrigSlot = nil
	app.keymapEditOrigIsDefault = false
	app.modalRootHandle.Focus()
}

func (app *App) targetModesForKeymapEdit() []vim.Mode {
	if app.keymapEditModeChoice == keymapModeBoth {
		return []vim.Mode{vim.ModeNormal, vim.ModeInsert}
	}
	if m, ok := vim.ParseModeAlias(app.keymapEditModeChoice); ok {
		return []vim.Mode{m}
	}
	return []vim.Mode{vim.ModeNormal}
}

func (app *App) findKeymapEditConflicts() []string {
	seq := strings.TrimSpace(app.keymapEditSeq)
	if seq == "" || app.vim == nil {
		return nil
	}
	ctx := app.keymapEditContext
	if ctx == "" {
		ctx = vim.CtxGlobal
	}
	normSeq := app.vim.NormalizeSequence(seq)
	if normSeq == "" {
		return nil
	}
	var names []string
	for _, mode := range app.targetModesForKeymapEdit() {
		hits := app.vim.FindConflicts(mode, ctx, normSeq)
		for _, h := range hits {
			act := primaryActionOfBinding(h)
			if act == app.keymapEditActionID && h.Sequence == normSeq {
				continue
			}
			if app.keymapEditOrigSlot != nil &&
				h.Mode == app.keymapEditOrigSlot.Mode &&
				h.Context == app.keymapEditOrigSlot.Context &&
				h.Sequence == app.vim.NormalizeSequence(app.keymapEditOrigSlot.Sequence) {
				continue
			}
			label := formatBindingTarget(h)
			if label != "" {
				names = appendUniqueString(names, label)
			}
		}
	}
	return names
}

func (app *App) handleKeymapRecorderInput(now time.Time, ev ui.InputEvent) bool {
	if !app.keymapEditOpen {
		return false
	}

	// If the user focused the manual sequence TextInput, let TextInput handle edits
	// except bare Esc (close recorder) or Enter (save).
	if !app.keymapEditRecording {
		if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape && ev.Mods == 0 {
			app.closeKeymapRecorder()
			return true
		}
		return false
	}

	switch ev.Kind {
	case ui.InputKeyDown:
		app.dropNextSpaceText = false
		app.dropNextAltText = false
		if ev.Mods == 0 {
			switch ev.Key {
			case ui.KeyEscape:
				app.closeKeymapRecorder()
				return true
			case ui.KeyEnter:
				if strings.TrimSpace(app.keymapEditSeq) != "" {
					app.saveKeymapEdit()
				} else {
					app.keymapEditRecording = false
				}
				return true
			case ui.KeyBackspace:
				toks := vim.SplitSequence(app.keymapEditSeq)
				if len(toks) > 0 {
					app.keymapEditSeq = strings.Join(toks[:len(toks)-1], "")
					app.keymapEditErr = ""
				}
				return true
			}
		}

		evKey, ok := app.buildVimKeyEventFromKeyDown(now, ev)
		if !ok {
			// Plain printable key arrives in subsequent InputText.
			return true
		}
		if ev.Key == ui.KeySpace && ev.Mods == 0 {
			app.dropNextSpaceText = true
		}
		if runtime.GOOS == "darwin" && ev.Mods&ui.Alt != 0 && ev.Mods&(ui.Ctrl|ui.Super) == 0 {
			app.dropNextAltText = true
		}

		// On Windows/Linux, map Ctrl+key in Standard mode or BOTH-mode global bindings to portable <Cmd-...>
		// so window-level OnWindowShortcut fires cleanly while typing in Composer as well.
		if runtime.GOOS != "darwin" && evKey.Ctrl && !evKey.Cmd &&
			(!app.vimEnabled || app.keymapEditModeChoice == keymapModeBoth || app.keymapEditContext == vim.CtxGlobal) {
			evKey.Cmd = true
			evKey.Ctrl = false
		}

		chord := string(app.vim.NormalizeChordEvent(evKey))
		if chord == "" {
			return true
		}
		app.appendRecordedChord(chord)
		return true

	case ui.InputText:
		if ev.Text == "" {
			return true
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
			var chord string
			if i == 0 && phys != "" {
				chord = string(app.vim.NormalizeChordEvent(vim.KeyEvent{
					LogicalKey:  logical,
					PhysicalKey: phys,
					Shift:       shift,
				}))
			} else if r == ' ' {
				chord = "<Space>"
			} else {
				chord = string(r)
			}
			if chord != "" {
				app.appendRecordedChord(chord)
			}
		}
		return true
	}

	return false
}

func (app *App) appendRecordedChord(chord string) {
	if chord == "" {
		return
	}
	// If recording starts with the active leader token in Vim mode, emit portable <Leader>.
	if app.keymapEditSeq == "" && app.vimEnabled && app.vim != nil && chord == app.vim.Leader() {
		chord = "<Leader>"
	}
	// If recording a single <Cmd-...> or <A-...> modifier chord and sequence was empty, replace cleanly.
	if app.keymapEditSeq == "" {
		app.keymapEditSeq = chord
	} else {
		app.keymapEditSeq += chord
	}
	app.keymapEditErr = ""
}

func (app *App) defaultKeymapHeaderForWrite() string {
	raw := config.DefaultKeymapTOML()
	if app.vim == nil {
		return raw
	}
	updates := []configFieldUpdate{
		{Section: "", Key: "preset", Value: fmt.Sprintf("%q", string(app.vim.Preset()))},
		{Section: "", Key: "leader", Value: fmt.Sprintf("%q", app.vim.Leader())},
		{Section: "", Key: "match_mode", Value: fmt.Sprintf("%q", string(app.vim.MatchMode()))},
	}
	return patchTOMLConfigInPlace(raw, updates)
}

func (app *App) persistPatchedKeymapTOML(patchFn func(raw, defaultHeader, leader string) (string, error)) bool {
	if app.vim == nil {
		return false
	}
	if app.hasKeymapTOMLDiagnostic() {
		msg := app.msgs().SettingsKeymapBrokenTOMLHint()
		app.keymapEditErr = msg
		app.showToastError(msg)
		return false
	}

	homeDir := strings.TrimSpace(app.homeDir)
	leader := app.vim.Leader()
	defaultHeader := app.defaultKeymapHeaderForWrite()

	var existing string
	if homeDir != "" {
		kmPath := filepath.Join(homeDir, "keymap.toml")
		rawBytes, err := os.ReadFile(kmPath)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				app.keymapEditErr = err.Error()
				app.showToastError(err.Error())
				return false
			}
		} else {
			existing = string(rawBytes)
		}
	}

	patched, err := patchFn(existing, defaultHeader, leader)
	if err != nil {
		app.keymapEditErr = err.Error()
		app.showToastError(err.Error())
		return false
	}

	// Validate candidate TOML with a dry-run Engine before touching disk or live state.
	dry := vim.NewEngine(nil)
	dry.SetPreset(app.vim.Preset())
	dry.SetLeader(leader)
	if diags, loadErr := dry.LoadTOML([]byte(patched), nil); loadErr != nil || len(diags) > 0 {
		errMsg := ""
		if len(diags) > 0 {
			errMsg = diags[0].Message
		} else if loadErr != nil {
			errMsg = loadErr.Error()
		}
		app.keymapEditErr = errMsg
		app.showToastError(errMsg)
		return false
	}

	if homeDir != "" {
		kmPath := filepath.Join(homeDir, "keymap.toml")
		app.configWriteMu.Lock()
		writeErr := writeFileAtomically(homeDir, kmPath, []byte(patched))
		if writeErr == nil {
			app.reloadConfigsLocked()
		}
		app.configWriteMu.Unlock()
		if writeErr != nil {
			app.keymapEditErr = writeErr.Error()
			app.showToastError(writeErr.Error())
			return false
		}
		return true
	}

	// Headless / no-homeDir fallback: apply directly to live Engine so in-memory tests work.
	if _, loadErr := app.vim.LoadTOML([]byte(patched), nil); loadErr != nil {
		app.keymapEditErr = loadErr.Error()
		app.showToastError(loadErr.Error())
		return false
	}
	return true
}

func (app *App) saveKeymapEdit() bool {
	seq := strings.TrimSpace(app.keymapEditSeq)
	if seq == "" {
		app.keymapEditErr = app.msgs().SettingsKeymapErrEmptySeq()
		return false
	}
	actionID := app.keymapEditActionID
	ctx := app.keymapEditContext
	if ctx == "" {
		ctx = vim.CtxGlobal
	}
	modes := app.targetModesForKeymapEdit()
	origSlot := app.keymapEditOrigSlot
	origIsDefault := app.keymapEditOrigIsDefault
	isAdd := app.keymapEditIsAdd

	ok := app.persistPatchedKeymapTOML(func(raw, defaultHeader, leader string) (string, error) {
		cur := raw
		var err error
		for i, mode := range modes {
			req := vim.KeymapSetRequest{
				ActionID:    actionID,
				NewMode:     mode,
				NewContext:  ctx,
				NewSequence: seq,
			}
			if i == 0 && !isAdd && origSlot != nil {
				slotCopy := *origSlot
				req.ReplaceOld = &slotCopy
				req.ReplaceOldIsDef = origIsDefault
			}
			cur, err = vim.PatchKeymapSetBinding(cur, defaultHeader, leader, req)
			if err != nil {
				return "", err
			}
		}
		return cur, nil
	})
	if !ok {
		return false
	}
	app.closeKeymapRecorder()
	app.showToast(app.msgs().SettingsKeymapSavedToast(seq, actionID), false)
	return true
}

func (app *App) removeKeymapRowBinding(row keymapEditorRow) bool {
	if !row.Bound {
		return false
	}
	slot := vim.BindingSlot{
		Mode:     row.Binding.Mode,
		Context:  row.Binding.Context,
		Sequence: row.Binding.Sequence,
	}
	isDefault := row.IsDefaultLayer
	ok := app.persistPatchedKeymapTOML(func(raw, defaultHeader, leader string) (string, error) {
		return vim.PatchKeymapRemoveBinding(raw, defaultHeader, leader, slot, isDefault)
	})
	if ok {
		target := row.ActionID
		if target == "" {
			target = row.Target
		}
		app.showToast(app.msgs().SettingsKeymapRemovedToast(row.Binding.Sequence, target), false)
	}
	return ok
}

func (app *App) resetActionKeybindings(actionID string) bool {
	if actionID == "" || app.vim == nil {
		return false
	}
	var defSlots []vim.BindingSlot
	for _, d := range app.vim.DefaultBindings() {
		if primaryActionOfBinding(d) == actionID {
			defSlots = append(defSlots, vim.BindingSlot{
				Mode:     d.Mode,
				Context:  d.Context,
				Sequence: d.Sequence,
			})
		}
	}
	ok := app.persistPatchedKeymapTOML(func(raw, _ string, leader string) (string, error) {
		return vim.PatchKeymapResetAction(raw, leader, actionID, defSlots)
	})
	if ok {
		app.showToast(app.msgs().SettingsKeymapResetToast(actionID), false)
	}
	return ok
}

func (app *App) resetAllKeybindings() bool {
	ok := app.persistPatchedKeymapTOML(func(raw, defaultHeader, _ string) (string, error) {
		if strings.TrimSpace(raw) == "" {
			return defaultHeader, nil
		}
		return vim.PatchKeymapResetAll(raw), nil
	})
	if ok {
		app.showToast(app.msgs().SettingsKeymapResetAllToast(), false)
	}
	return ok
}

// -----------------------------------------------------------------------------
// Ported & Lua Plugins Section (Settings -> Shortcuts & Input)
// -----------------------------------------------------------------------------

func (app *App) renderSettingBlockPlugins(c *ui.Context, spec ThemeSpec) {
	t := c.Theme()
	m := app.msgs()
	isZh := app.effectiveLocale() == "zh-CN"

	var statuses []plugin.PluginStatus
	if app.pluginMgr != nil {
		statuses = app.pluginMgr.PluginStatuses()
	}

	ui.Column(c.Key("settings-plugins-block")).FillWidth().Children(func() {
		if len(statuses) == 0 {
			ui.Column(c.Key("settings-plugins-empty")).
				FillWidth().
				Center().
				Padding(20, 14).
				Children(func() {
					ui.Text(c, m.SettingsPluginEmpty()).FontSize(12).TextColor(t.TextMuted)
				})
			return
		}

		for i, st := range statuses {
			st := st
			if i > 0 {
				renderSettingsRule(c)
			}
			displayName := st.Name
			displayDesc := st.Description
			if isZh {
				if st.NameZh != "" {
					displayName = st.NameZh
				}
				if st.DescriptionZh != "" {
					displayDesc = st.DescriptionZh
				}
			}
			if displayName == "" {
				displayName = st.ID
			}

			var statusLabel string
			var statusCol ui.Color
			switch {
			case !st.Enabled:
				statusLabel = m.SettingsPluginStatusDisabled()
				statusCol = t.TextMuted
			case st.Overridden:
				statusLabel = m.SettingsPluginStatusOverridden()
				statusCol = spec.BadgeWarning
			case st.Builtin:
				statusLabel = m.SettingsPluginStatusBuiltin()
				statusCol = spec.BadgeSuccess
			default:
				statusLabel = m.SettingsPluginStatusUser()
				statusCol = spec.StatusVisual
			}

			metaParts := make([]string, 0, 2)
			if st.Source != "" {
				metaParts = append(metaParts, m.SettingsPluginSourceLabel(st.Source))
			} else if st.ScriptPath != "" {
				metaParts = append(metaParts, m.SettingsPluginUserPathLabel(st.ScriptPath))
			}
			if len(st.ProvidesActions) > 0 {
				metaParts = append(metaParts, m.SettingsPluginActionsCount(len(st.ProvidesActions)))
			}
			metaText := strings.Join(metaParts, " · ")

			ui.Row(c.Key("settings-plugin-row-"+st.ID)).
				FillWidth().
				MinHeight(60).
				Padding(12, 16).
				Gap(12).
				AlignItems(ui.Center).
				Wrap().
				Children(func() {
					ui.Column(c).Grow(1).MinWidth(220).Gap(3).Children(func() {
						ui.Row(c).AlignItems(ui.Center).Gap(6).Wrap().Children(func() {
							ui.Text(c, displayName).FontSize(13).Bold().TextColor(t.Text)
							ui.Text(c, "plugins/"+st.ID).
								FontSize(10).
								SingleLine().
								TextColor(t.TextMuted).
								Background(spec.SidebarBg).
								Border(1, t.Border).
								Padding(1, 6).
								Radius(RadiusSM)
							ui.Text(c, statusLabel).
								FontSize(10).
								Bold().
								SingleLine().
								TextColor(statusCol).
								Background(statusCol.Alpha(0.14)).
								Padding(1, 7).
								Radius(RadiusPill)
						})
						if displayDesc != "" {
							ui.Text(c, displayDesc).FontSize(11).TextColor(t.TextMuted)
						}
						if metaText != "" {
							ui.Text(c, metaText).FontSize(10).TextColor(t.TextMuted)
						}
					})

					ui.Row(c).Shrink(0).Gap(8).AlignItems(ui.Center).Children(func() {
						btnText := m.SettingsPluginCustomizeBtn()
						if st.Overridden || !st.Builtin {
							btnText = m.SettingsPluginOpenScriptBtn()
						}
						if ui.Button(c.Key("btn-plugin-script-"+st.ID), btnText).
							KeepFocus().
							Padding(4, 10).
							Clicked() {
							app.openPluginScriptInEditor(st)
						}
						enabled := st.Enabled
						sw := ui.Switch(c.Key("switch-plugin-"+st.ID), &enabled).
							Label(displayName)
						if sw.Changed() {
							app.setPluginEnabledPreference(st.ID, enabled)
						}
					})
				})
		}
	})
}

func (app *App) openPluginScriptInEditor(st plugin.PluginStatus) {
	if st.Builtin && !st.Overridden {
		if app.pluginMgr != nil {
			if path, err := app.pluginMgr.EnsurePluginOverrideScript(st.ID); err == nil && path != "" {
				_ = app.OpenInEditor(path, 1)
				return
			} else if err != nil {
				app.showToastError(err.Error())
				return
			}
		}
	}
	if st.ScriptPath != "" && !strings.HasPrefix(st.ScriptPath, "builtin://") {
		_ = app.OpenInEditor(st.ScriptPath, 1)
	}
}

// -----------------------------------------------------------------------------
// VS Code-Style Keyboard Shortcuts Editor (Settings -> Shortcuts & Input)
// -----------------------------------------------------------------------------

func (app *App) renderSettingBlockKeymapInspector(c *ui.Context, spec ThemeSpec) {
	t := c.Theme()
	m := app.msgs()

	catalog := app.buildKeymapCatalog(spec)
	if app.keymapFilterMode == "" {
		app.keymapFilterMode = keymapFilterAll
	}

	rawTokens := strings.Fields(strings.ToLower(strings.TrimSpace(app.keymapFilter)))
	var textTokens []string
	var filterSpecial string
	for _, tok := range rawTokens {
		switch tok {
		case "@unbound", "@unset":
			filterSpecial = keymapFilterUnbound
		case "@bound":
			filterSpecial = keymapFilterBound
		case "@custom", "@source:user", "@toml":
			filterSpecial = keymapFilterCustom
		case "@conflict", "@conflicts":
			filterSpecial = keymapFilterConflict
		case "@plugin", "@plugins":
			filterSpecial = "plugin"
		default:
			textTokens = append(textTokens, tok)
		}
	}

	activeFilter := app.keymapFilterMode
	if filterSpecial != "" {
		activeFilter = filterSpecial
	}

	filtered := make([]keymapEditorRow, 0, len(catalog.Rows))
	for _, r := range catalog.Rows {
		switch activeFilter {
		case keymapFilterBound:
			if !r.Bound {
				continue
			}
		case keymapFilterUnbound:
			if r.Bound {
				continue
			}
		case keymapFilterCustom:
			if !r.IsCustomized {
				continue
			}
		case keymapFilterConflict:
			if !r.HasConflict {
				continue
			}
		case "plugin":
			if r.PluginOwner == "" && r.Binding.Source != vim.SourceBuiltinPlugin && r.Binding.Source != vim.SourcePlugin {
				continue
			}
		}

		if len(textTokens) > 0 {
			haystack := strings.ToLower(strings.Join([]string{
				string(r.Binding.Mode),
				string(r.Binding.Context),
				r.Scope,
				r.Binding.Sequence,
				r.ActionID,
				r.Target,
				r.Binding.RHS,
				r.Binding.Description,
				r.Description,
				string(r.Binding.Source),
				r.SourceText,
				r.PluginOwner,
			}, " "))
			matched := true
			for _, tok := range textTokens {
				if !strings.Contains(haystack, tok) {
					matched = false
					break
				}
			}
			if !matched {
				continue
			}
		}
		filtered = append(filtered, r)
	}

	ui.Column(c.Key("settings-keymap-inspector-block")).FillWidth().Children(func() {
		// Top Search Row + Quick Actions (VS Code style: filter input at the very top)
		ui.Column(c.Key("settings-keymap-filter-wrap")).
			FillWidth().
			Padding(10, 14).
			Gap(8).
			Children(func() {
				ui.Row(c.Key("settings-keymap-filter-row")).
					FillWidth().
					Gap(8).
					AlignItems(ui.Center).
					Children(func() {
						filterInp := ui.TextInput(c.Key("settings-keymap-filter"), &app.keymapFilter).
							Bind(&app.keymapFilterHandle).
							Placeholder(m.SettingsKeymapFilterPlaceholder()).
							Label(m.SettingsKeymapFilterPlaceholder()).
							Grow(1).
							OnTextKey(func(k ui.TextKey) bool {
								if k.Key == ui.KeyEscape && k.Mods == 0 {
									if strings.TrimSpace(app.keymapFilter) != "" {
										app.keymapFilter = ""
										app.keymapRowsScroll.Y = 0
										k.SetText("")
									} else {
										app.modalRootHandle.Focus(c)
									}
									return true
								}
								return false
							})
						if filterInp.Changed() {
							app.keymapRowsScroll.Y = 0
						}
						if strings.TrimSpace(app.keymapFilter) != "" {
							if ui.Button(c.Key("btn-keymap-filter-clear"), "✕").
								Label(m.SettingsSearchClear()).
								KeepFocus().
								Padding(3, 6).
								Clicked() {
								app.keymapFilter = ""
								app.keymapRowsScroll.Y = 0
							}
						}
						if ui.Button(c.Key("btn-keymap-open-toml"), m.SettingsKeymapBtnOpenTOML()).
							KeepFocus().
							Padding(4, 9).
							Clicked() {
							targetPath := app.ensureConfigFileTemplate("keymap.toml")
							_ = app.OpenInEditor(targetPath, 1)
						}
						if catalog.HasTOMLRules {
							if ui.Button(c.Key("btn-keymap-reset-all"), m.SettingsKeymapBtnResetAll()).
								KeepFocus().
								Padding(4, 9).
								Clicked() {
								app.resetAllKeybindings()
							}
						}
					})

				ui.Text(c, m.SettingsKeymapEditorDesc()).FontSize(11).TextColor(t.TextMuted)

				ui.Row(c.Key("settings-keymap-summary-row")).
					FillWidth().
					Gap(8).
					AlignItems(ui.Center).
					Wrap().
					Children(func() {
						filterOpts := []segmentedOption{
							{ID: keymapFilterAll, Label: m.SettingsKeymapFilterAll(len(catalog.Rows))},
							{ID: keymapFilterBound, Label: m.SettingsKeymapFilterBound(catalog.BoundRowCount)},
							{ID: keymapFilterUnbound, Label: m.SettingsKeymapFilterUnbound(catalog.UnboundCount)},
							{ID: keymapFilterCustom, Label: m.SettingsKeymapFilterCustom(catalog.CustomCount)},
						}
						if catalog.ConflictCount > 0 || app.keymapFilterMode == keymapFilterConflict {
							filterOpts = append(filterOpts, segmentedOption{
								ID:    keymapFilterConflict,
								Label: m.SettingsKeymapFilterConflict(catalog.ConflictCount),
							})
						}
						renderSegmentedControl(c, "keymap-filter-mode", filterOpts, app.keymapFilterMode, func(next string) {
							app.keymapFilterMode = next
							app.keymapRowsScroll.Y = 0
						})
						ui.Spacer(c)
						ui.Text(c, m.SettingsKeymapAllActionsSummary(catalog.TotalActions, catalog.BoundActions, catalog.UnboundCount)).
							FontSize(11).
							TextColor(t.TextMuted)
					})
			})

		renderSettingsRule(c)

		// Five-Column VS Code-Style Header
		ui.Row(c.Key("settings-keymap-header")).
			FillWidth().
			Padding(8, 14).
			Gap(8).
			AlignItems(ui.Center).
			Background(spec.SidebarBg).
			Children(func() {
				ui.Text(c, m.SettingsKeymapColAction()).
					FontSize(11).
					Bold().
					Grow(1).
					MinWidth(0).
					SingleLine().
					TextColor(t.TextMuted)
				ui.Text(c, m.SettingsKeymapColKeys()).
					FontSize(11).
					Bold().
					Width(124).
					SingleLine().
					TextColor(t.TextMuted)
				ui.Text(c, m.SettingsKeymapColContext()).
					FontSize(11).
					Bold().
					Width(132).
					SingleLine().
					TextColor(t.TextMuted)
				ui.Text(c, m.SettingsKeymapColSource()).
					FontSize(11).
					Bold().
					Width(88).
					SingleLine().
					TextColor(t.TextMuted)
				ui.Text(c, m.SettingsKeymapColActions()).
					FontSize(11).
					Bold().
					Width(156).
					SingleLine().
					TextColor(t.TextMuted)
			})

		if len(filtered) == 0 {
			renderSettingsRule(c)
			ui.Column(c.Key("settings-keymap-empty")).
				FillWidth().
				Center().
				Padding(20, 14).
				Children(func() {
					ui.Text(c, m.SettingsSearchEmpty(app.keymapFilter)).
						FontSize(12).
						TextColor(t.TextMuted)
				})
			return
		}

		ui.Scroll(c.Key("settings-keymap-rows-scroll")).
			TrackScroll(&app.keymapRowsScroll).
			MaxHeight(480).
			FillWidth().
			Children(func() {
			ui.Column(c).FillWidth().Children(func() {
				for i, r := range filtered {
					r := r
					renderSettingsRule(c)
					rowKey := fmt.Sprintf("keymap-row-%d-%s-%s-%s-%s", i, r.ActionID, r.Binding.Mode, r.Binding.Context, r.Binding.Sequence)
					ui.Row(c.Key(rowKey)).
						FillWidth().
						Padding(7, 14).
						Gap(8).
						AlignItems(ui.Center).
						Children(func() {
							// Column 1: Action / Target + Description + Plugin/Conflict badge
							ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
								ui.Row(c).FillWidth().MinWidth(0).AlignItems(ui.Center).Gap(6).Children(func() {
									ui.Text(c, r.Target).
										FontSize(12).
										Bold().
										SingleLine().
										TruncateMiddle().
										Tooltip(r.Target).
										TextColor(t.Text)
									if r.PluginOwner != "" {
										ui.Text(c, r.PluginOwner).
											FontSize(9).
											Bold().
											SingleLine().
											TextColor(spec.StatusVisual).
											Background(spec.StatusVisual.Alpha(0.14)).
											Padding(1, 5).
											Radius(RadiusSM)
									}
									if r.HasConflict {
										ui.Text(c, "!").
											FontSize(10).
											Bold().
											Tooltip(r.ConflictNames).
											TextColor(spec.BadgeWarning).
											Background(spec.BadgeWarning.Alpha(0.18)).
											Padding(0, 5).
											Radius(RadiusPill)
									}
								})
								if r.Description != "" && r.Description != r.Target {
									ui.Text(c, r.Description).
										FontSize(11).
										SingleLine().
										TruncateMiddle().
										TextColor(t.TextMuted)
								}
							})

							// Column 2: Keybinding pill (clickable to open recorder)
							ui.Row(c).Width(124).MinWidth(0).AlignItems(ui.Center).Children(func() {
								if r.Bound {
									pill := ui.Row(c.Key("keymap-keycap-"+rowKey)).
										Role(ui.RoleButton).
										Label(r.Binding.Sequence).
										Cursor(ui.CursorPointer).
										Background(t.Accent.Alpha(0.14)).
										Padding(2, 6).
										Radius(RadiusSM)
									if r.ActionID != "" && pill.Clicked() {
										app.openKeymapRecorder(r, false)
									}
									pill.Children(func() {
										ui.Text(c, r.Binding.Sequence).
											FontSize(11).
											Bold().
											SingleLine().
											TruncateMiddle().
											Tooltip(r.Binding.Sequence).
											TextColor(t.Accent)
									})
								} else {
									dash := ui.Row(c.Key("keymap-unbound-"+rowKey)).
										Role(ui.RoleButton).
										Label(m.SettingsKeymapUnboundDash()).
										Cursor(ui.CursorPointer).
										Background(spec.SidebarBg).
										Border(1, t.Border).
										Padding(2, 6).
										Radius(RadiusSM)
									if r.ActionID != "" && dash.Clicked() {
										app.openKeymapRecorder(r, false)
									}
									dash.Children(func() {
										ui.Text(c, m.SettingsKeymapUnboundDash()).
											FontSize(10).
											SingleLine().
											TextColor(t.TextMuted)
									})
								}
							})

							// Column 3: Scope (Mode · Context)
							ui.Box(c).Width(132).MinWidth(0).Children(func() {
								ui.Text(c, r.Scope).
									FontSize(11).
									SingleLine().
									TruncateMiddle().
									TextColor(t.TextMuted)
							})

							// Column 4: Source Badge
							ui.Row(c).Width(88).MinWidth(0).AlignItems(ui.Center).Children(func() {
								ui.Text(c, r.SourceText).
									FontSize(10).
									Bold().
									SingleLine().
									TruncateMiddle().
									TextColor(r.SourceCol).
									Background(spec.SidebarBg).
									Border(1, t.Border).
									Padding(2, 6).
									Radius(RadiusPill)
							})

							// Column 5: Interactive Actions (Set/Edit, +Add, Unbind, Reset)
							ui.Row(c).Width(156).Shrink(0).Gap(4).AlignItems(ui.Center).Children(func() {
								if r.ActionID != "" {
									editLabel := m.SettingsKeymapBtnEdit()
									if !r.Bound {
										editLabel = m.SettingsKeymapBtnSet()
									}
									if ui.Button(c.Key("btn-km-edit-"+rowKey), editLabel).
										Label(editLabel+" "+r.ActionID).
										KeepFocus().
										Padding(2, 6).
										Clicked() {
										app.openKeymapRecorder(r, false)
									}
									if r.Bound {
										if ui.Button(c.Key("btn-km-add-"+rowKey), "+").
											Label(m.SettingsKeymapBtnAdd()+" "+r.ActionID).
											Tooltip(m.SettingsKeymapBtnAdd()).
											KeepFocus().
											Padding(2, 5).
											Clicked() {
											app.openKeymapRecorder(r, true)
										}
									}
								}
								if r.Bound && r.Binding.Source != vim.SourcePlugin {
									if ui.Button(c.Key("btn-km-del-"+rowKey), m.SettingsKeymapBtnRemove()).
										Label(m.SettingsKeymapBtnRemove()+" "+r.Target+" "+r.Binding.Sequence).
										KeepFocus().
										Padding(2, 6).
										Clicked() {
										app.removeKeymapRowBinding(r)
									}
								}
								if r.ActionID != "" && r.IsCustomized {
									if ui.Button(c.Key("btn-km-reset-"+rowKey), m.SettingsKeymapBtnReset()).
										Label(m.SettingsKeymapBtnReset()+" "+r.ActionID).
										KeepFocus().
										Padding(2, 6).
										Clicked() {
										app.resetActionKeybindings(r.ActionID)
									}
								}
							})
						})
				}
			})
		})
	})
}

// -----------------------------------------------------------------------------
// Interactive Keybinding Recorder Overlay Modal
// -----------------------------------------------------------------------------

func (app *App) renderKeymapRecorderModal(c *ui.Context, spec ThemeSpec) {
	if !app.settingsOpen || !app.keymapEditOpen {
		return
	}
	t := c.Theme()
	m := app.msgs()
	actionDesc := app.localizedActionDesc(app.keymapEditActionID, app.keymapEditActionID)
	title := m.SettingsKeymapRecorderTitle(actionDesc)
	if app.keymapEditIsAdd {
		title = m.SettingsKeymapRecorderAddTitle(actionDesc)
	}
	conflicts := app.findKeymapEditConflicts()
	winW, _ := c.Size()
	modalW := float32(560)
	if winW > 0 && winW-48 < modalW {
		modalW = max(340, winW-48)
	}

	ui.Overlay(c, func() {
		backdrop := ui.Box(c.Key("keymap-recorder-backdrop")).
			Absolute().
			Left(0).Top(0).Right(0).Bottom(0).
			Center().
			Background(spec.Tokens.BackdropScrim).
			Padding(Space5).
			Transition(transitionModalBackdrop()).
			OnClick(func() {
				app.closeKeymapRecorder()
			})

		backdrop.Children(func() {
			card := ui.Column(c.Key("keymap-recorder-modal")).
				Role(ui.RoleDialog).
				Label(title).
				Width(modalW).
				MaxWidthPercent(94).
				Padding(18, 20).
				Gap(14).
				Background(t.Surface).
				Border(1, spec.Tokens.HairlineBorder).
				Radius(RadiusXL).
				Shadow(0, 12, 32, 0, spec.Tokens.ModalShadow).
				OnClick(func() {})
			animateModalPanelEnter(c, card).Children(func() {
				// Header
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						ui.Text(c, title).FontSize(15).Bold().SingleLine().TruncateMiddle().TextColor(t.Text)
						ui.Text(c, app.keymapEditActionID).FontSize(11).TextColor(t.TextMuted)
					})
					if ui.Button(c.Key("btn-km-rec-close"), "✕").
						Label(m.CommonClose()).
						KeepFocus().
						Padding(3, 8).
						Clicked() {
						app.closeKeymapRecorder()
					}
				})

				ui.Text(c, m.SettingsKeymapRecorderHint()).FontSize(12).TextColor(t.TextMuted)

				// Live Key Capture Display Box
				captureBorder := t.Border
				if app.keymapEditRecording {
					captureBorder = spec.Tokens.ActiveBorder
				}
				captureBox := ui.Row(c.Key("keymap-recorder-capture-box")).
					FillWidth().
					MinHeight(52).
					Padding(10, 14).
					Gap(8).
					AlignItems(ui.Center).
					Background(spec.ComposerBg).
					Border(BorderEmphasisWidth(spec.Dark, app.keymapEditRecording), captureBorder).
					Radius(RadiusLG).
					Cursor(ui.CursorPointer)
				if captureBox.Clicked() {
					app.keymapEditRecording = true
					app.modalRootHandle.Focus(c)
				}
				captureBox.Children(func() {
					toks := vim.SplitSequence(app.keymapEditSeq)
					if len(toks) == 0 {
						hintText := m.SettingsKeymapUnboundDash()
						if app.keymapEditRecording {
							hintText = m.SettingsKeymapRecorderListening()
						}
						ui.Text(c, hintText).FontSize(13).TextColor(t.TextMuted).Grow(1)
					} else {
						ui.Row(c).Grow(1).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
							for idx, tok := range toks {
								ui.Text(c.Key(fmt.Sprintf("rec-tok-%d", idx)), tok).
									FontSize(13).
									Bold().
									TextColor(t.Accent).
									Background(t.Accent.Alpha(0.16)).
									Border(1, t.Accent.Alpha(0.4)).
									Padding(3, 9).
									Radius(RadiusMD)
							}
						})
					}
					recToggleLabel := m.SettingsKeymapRecorderStartBtn()
					if app.keymapEditRecording {
						recToggleLabel = m.SettingsKeymapRecorderStopBtn()
					}
					if ui.Button(c.Key("btn-km-rec-toggle"), recToggleLabel).
						KeepFocus().
						Padding(4, 9).
						Clicked() {
						app.keymapEditRecording = !app.keymapEditRecording
						if app.keymapEditRecording {
							app.modalRootHandle.Focus(c)
						}
					}
					if app.keymapEditSeq != "" {
						if ui.Button(c.Key("btn-km-rec-clear"), m.SettingsKeymapRecorderClearBtn()).
							KeepFocus().
							Padding(4, 9).
							Clicked() {
							app.keymapEditSeq = ""
							app.keymapEditErr = ""
						}
					}
				})

				// Manual Sequence Input
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					ui.Text(c, m.SettingsKeymapRecorderSeqLabel()).FontSize(11).Bold().TextColor(t.TextMuted)
					seqInp := ui.TextInput(c.Key("keymap-recorder-seq-input"), &app.keymapEditSeq).
						Bind(&app.keymapEditSeqHandle).
						Placeholder(m.SettingsKeymapRecorderSeqPlaceholder()).
						Label(m.SettingsKeymapRecorderSeqLabel()).
						FillWidth().
						OnTextKey(func(k ui.TextKey) bool {
							switch k.Key {
							case ui.KeyEscape:
								if k.Mods == 0 {
									app.closeKeymapRecorder()
									return true
								}
							case ui.KeyEnter:
								if k.Mods == 0 {
									app.keymapEditSeq = k.Text()
									app.saveKeymapEdit()
									return true
								}
							}
							return false
						})
					if app.keymapEditSeqHandle.Focused(c) && app.keymapEditRecording {
						app.keymapEditRecording = false
					}
					if seqInp.Changed() {
						app.keymapEditErr = ""
					}
				})

				// Mode Selector Chips
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					ui.Text(c, m.SettingsKeymapRecorderModeLabel()).FontSize(11).Bold().TextColor(t.TextMuted)
					modeOpts := []segmentedOption{
						{ID: string(vim.ModeNormal), Label: string(vim.ModeNormal)},
						{ID: string(vim.ModeInsert), Label: string(vim.ModeInsert)},
						{ID: keymapModeBoth, Label: m.SettingsKeymapRecorderBothModes()},
						{ID: string(vim.ModeVisual), Label: string(vim.ModeVisual)},
						{ID: string(vim.ModeTerminal), Label: string(vim.ModeTerminal)},
						{ID: string(vim.ModeOverlay), Label: string(vim.ModeOverlay)},
					}
					renderSegmentedControl(c, "keymap-rec-mode", modeOpts, app.keymapEditModeChoice, func(next string) {
						app.keymapEditModeChoice = next
					})
				})

				// Context Selector Chips
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					ui.Text(c, m.SettingsKeymapRecorderContextLabel()).FontSize(11).Bold().TextColor(t.TextMuted)
					ctxList := []vim.Context{
						vim.CtxGlobal,
						vim.CtxTimeline,
						vim.CtxComposer,
						vim.CtxSidebar,
						vim.CtxDiff,
						vim.CtxApproval,
						vim.CtxPTY,
						vim.CtxOverlay,
					}
					ctxOpts := make([]segmentedOption, 0, len(ctxList))
					for _, ctxVal := range ctxList {
						ctxOpts = append(ctxOpts, segmentedOption{
							ID:    string(ctxVal),
							Label: app.localizedContextName(ctxVal),
						})
					}
					renderSegmentedControl(c, "keymap-rec-ctx", ctxOpts, string(app.keymapEditContext), func(next string) {
						app.keymapEditContext = vim.Context(next)
					})
				})

				// Conflict Warning Banner
				if len(conflicts) > 0 {
					ui.Row(c.Key("keymap-recorder-conflict")).
						Role(ui.RoleAlert).
						FillWidth().
						Padding(8, 12).
						Gap(8).
						AlignItems(ui.Center).
						Background(spec.BadgeWarning.Alpha(0.14)).
						Border(1, spec.BadgeWarning.Alpha(0.55)).
						Radius(RadiusMD).
						Children(func() {
							ui.Text(c, "⚠ "+m.SettingsKeymapConflictWarning(len(conflicts), strings.Join(conflicts, ", "))).
								FontSize(11).
								TextColor(t.Text)
						})
				}

				// Validation Error Banner
				if app.keymapEditErr != "" {
					ui.Row(c.Key("keymap-recorder-error")).
						Role(ui.RoleAlert).
						FillWidth().
						Padding(8, 12).
						Background(spec.BadgeDeletion.Alpha(0.14)).
						Border(1, spec.BadgeDeletion.Alpha(0.55)).
						Radius(RadiusMD).
						Children(func() {
							ui.Text(c, app.keymapEditErr).FontSize(11).TextColor(t.Text)
						})
				}

				// Footer Buttons
				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Spacer(c)
					if ui.Button(c.Key("btn-km-rec-cancel"), m.CommonCancel()).
						Padding(6, 14).
						Clicked() {
						app.closeKeymapRecorder()
					}
					if ui.PrimaryButton(c.Key("btn-km-rec-save"), m.SettingsKeymapRecorderSaveBtn()).
						Padding(6, 16).
						Clicked() {
						app.saveKeymapEdit()
					}
				})
			})
		})
	})
}
