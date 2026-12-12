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

	"github.com/egoist/mygo/style"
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
	SourceCol      style.Color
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

func (app *App) keymapSourceBadge(spec ThemeSpec, src vim.BindingSource, bound bool) (string, style.Color) {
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
		ensureString(&app.keymapEditSeq).Set(row.Binding.Sequence)
	} else {
		app.keymapEditOrigSlot = nil
		app.keymapEditOrigIsDefault = false
		modeChoice, ctx := app.inferDefaultModeAndContext(actionID)
		app.keymapEditModeChoice = modeChoice
		app.keymapEditContext = ctx
		ensureString(&app.keymapEditSeq).Set("")
	}
	app.modalRootHandle.Focus()
	app.notifyOverlay()
	app.notifySettings()
}

func (app *App) closeKeymapRecorder() {
	app.keymapEditOpen = false
	app.keymapEditRecording = false
	app.keymapEditErr = ""
	app.keymapEditOrigSlot = nil
	app.keymapEditOrigIsDefault = false
	app.modalRootHandle.Focus()
	app.notifyOverlay()
	app.notifySettings()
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
	seq := strings.TrimSpace(ensureString(&app.keymapEditSeq).Peek())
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
				if strings.TrimSpace(ensureString(&app.keymapEditSeq).Peek()) != "" {
					app.saveKeymapEdit()
				} else {
					app.keymapEditRecording = false
					app.notifyOverlay()
				}
				return true
			case ui.KeyBackspace:
				toks := vim.SplitSequence(ensureString(&app.keymapEditSeq).Peek())
				if len(toks) > 0 {
					ensureString(&app.keymapEditSeq).Set(strings.Join(toks[:len(toks)-1], ""))
					app.keymapEditErr = ""
					app.notifyOverlay()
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
	seqSig := ensureString(&app.keymapEditSeq)
	cur := seqSig.Peek()
	// If recording starts with the active leader token in Vim mode, emit portable <Leader>.
	if cur == "" && app.vimEnabled && app.vim != nil && chord == app.vim.Leader() {
		chord = "<Leader>"
	}
	// If recording a single <Cmd-...> or <A-...> modifier chord and sequence was empty, replace cleanly.
	if cur == "" {
		seqSig.Set(chord)
	} else {
		seqSig.Set(cur + chord)
	}
	app.keymapEditErr = ""
	app.notifyOverlay()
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
	app.notifyVim()
	app.notifySidebar()
	app.notifySettings()
	app.notifyOverlay()
	return true
}

func (app *App) saveKeymapEdit() bool {
	seq := strings.TrimSpace(ensureString(&app.keymapEditSeq).Peek())
	if seq == "" {
		app.keymapEditErr = app.msgs().SettingsKeymapErrEmptySeq()
		app.notifyOverlay()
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
	app.notifyVim()
	app.notifySidebar()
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
		app.notifySettings()
		app.notifySidebar()
		app.notifyVim()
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
		app.notifySettings()
		app.notifySidebar()
		app.notifyVim()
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
		app.notifySettings()
		app.notifySidebar()
		app.notifyVim()
		app.showToast(app.msgs().SettingsKeymapResetAllToast(), false)
	}
	return ok
}

// -----------------------------------------------------------------------------
// Ported & Lua Plugins Section (Settings -> Shortcuts & Input)
// -----------------------------------------------------------------------------

func (app *App) renderSettingBlockPlugins(_ ThemeSpec) {
	ui.Column().Key("settings-plugins-block").Style(style.Width(style.Fill)).Children(func() {
		ui.Dynamic(func() {
			app.settingsRev.Get()
			app.vimRev.Get()
			app.themeRev.Get()
			spec := app.currentTheme()
			m := app.msgs()
			isZh := app.effectiveLocale() == "zh-CN"

			var statuses []plugin.PluginStatus
			if app.pluginMgr != nil {
				statuses = app.pluginMgr.PluginStatuses()
			}
			if len(statuses) == 0 {
				ui.Column().Key("settings-plugins-empty").
					Style(style.Width(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Padding(20, 14)).
					Children(func() {
						ui.Text(m.SettingsPluginEmpty()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
					})
				return
			}

			for i, st := range statuses {
				st := st
				if i > 0 {
					renderSettingsRule()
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
				var statusCol style.Color
				switch {
				case !st.Enabled:
					statusLabel = m.SettingsPluginStatusDisabled()
					statusCol = style.Palette.TextMuted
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

				ui.Row().Key("settings-plugin-row-"+st.ID).
					Style(
						style.Width(style.Fill), style.MinHeight(60), style.Padding(12, 16), style.Gap(12), style.Align(style.Center), style.Wrap(true),
						style.Hover(style.Background(style.Palette.SurfaceHover.Alpha(0.45))),
					).
					Children(func() {
						ui.Column().Style(style.Grow(1), style.MinWidth(220), style.Gap(3)).Children(func() {
							ui.Row().Style(style.Align(style.Center), style.Gap(6), style.Wrap(true)).Children(func() {
								ui.Text(displayName).Style(style.FontSize(13), style.FontWeight(style.Bold), style.TextColor(style.Palette.Text))
								ui.Text("plugins/"+st.ID).
									Style(style.FontSize(10), style.SingleLine(true), style.TextColor(style.Palette.TextMuted), style.Background(spec.SidebarBg), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Padding(1, 6), style.Radius(RadiusSM))
								ui.Text(statusLabel).
									Style(style.FontSize(10), style.FontWeight(style.Bold), style.SingleLine(true), style.TextColor(statusCol), style.Background(statusCol.Alpha(0.14)), style.Padding(1, 7), style.Radius(RadiusPill))
							})
							if displayDesc != "" {
								ui.Text(displayDesc).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
							}
							if metaText != "" {
								ui.Text(metaText).Style(style.FontSize(10), style.TextColor(style.Palette.TextMuted))
							}
						})

						ui.Row().Style(style.NoShrink(true), style.Gap(8), style.Align(style.Center)).Children(func() {
							btnText := m.SettingsPluginCustomizeBtn()
							if st.Overridden || !st.Builtin {
								btnText = m.SettingsPluginOpenScriptBtn()
							}
							ui.Button(btnText).Key("btn-plugin-script-" + st.ID).
								KeepFocus().Style(style.Padding(4, 10)).
								OnClick(func() {
									app.openPluginScriptInEditor(st)
								})
							sig := ui.NewSignal(st.Enabled)
							ui.Switch(sig, "").Key("switch-plugin-" + st.ID).
								Label(displayName).
								OnChange(func() { app.setPluginEnabledPreference(st.ID, sig.Peek()) })
						})
					})
			}
		})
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

func (app *App) renderSettingBlockKeymapInspector(_ ThemeSpec) {
	m := app.msgs()
	filterSig := ensureString(&app.keymapFilter)

	ui.Column().Key("settings-keymap-inspector-block").Style(style.Width(style.Fill)).Children(func() {
		// Top Search Row + Quick Actions (mounted persistently outside dynamic rows so typing never resets focus)
		ui.Column().Key("settings-keymap-filter-wrap").
			Style(style.Width(style.Fill), style.Padding(10, 14), style.Gap(8)).
			Children(func() {
				ui.Row().Key("settings-keymap-filter-row").
					Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).
					Children(func() {
						ui.TextInput(filterSig).
							Placeholder(m.SettingsKeymapFilterPlaceholder()).
							OnTextKey(func(k ui.TextKey) bool {
								if k.Key == ui.KeyEscape && k.Mods == 0 {
									// Let Settings' Escape shortcut close Settings cleanly from the filter input.
									return false
								}
								return false
							}).
							OnChange(func() {
								app.keymapRowsScroll.ScrollTo(app.keymapRowsScroll.X(), 0)
							}).
							Key("settings-keymap-filter").
							Ref(&app.keymapFilterHandle).
							Label(m.SettingsKeymapFilterPlaceholder()).
							Style(style.Grow(1))

						ui.Show(func() bool {
							return strings.TrimSpace(filterSig.Get()) != ""
						}, func() {
							ui.Button("✕").Key("btn-keymap-filter-clear").
								Label(m.SettingsSearchClear()).
								KeepFocus().Style(style.Padding(3, 6)).
								OnClick(func() {
									filterSig.Set("")
									app.keymapRowsScroll.ScrollTo(app.keymapRowsScroll.X(), 0)
								})
						})

						ui.Button(m.SettingsKeymapBtnOpenTOML()).Key("btn-keymap-open-toml").
							KeepFocus().Style(style.Padding(4, 9)).
							OnClick(func() {
								targetPath := app.ensureConfigFileTemplate("keymap.toml")
								_ = app.OpenInEditor(targetPath, 1)
							})

						ui.Show(func() bool {
							app.settingsRev.Get()
							app.vimRev.Get()
							return app.vim != nil && len(app.vim.TOMLRules()) > 0
						}, func() {
							ui.Button(m.SettingsKeymapBtnResetAll()).Key("btn-keymap-reset-all").
								KeepFocus().Style(style.Padding(4, 9)).
								OnClick(func() {
									app.resetAllKeybindings()
								})
						})
					})

				ui.Text(m.SettingsKeymapEditorDesc()).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))

				// Filter Mode Pills + Action Summary (reacts to catalog/mode changes without remounting TextInput)
				ui.Dynamic(func() {
					app.settingsRev.Get()
					app.vimRev.Get()
					spec := app.currentTheme()
					catalog := app.buildKeymapCatalog(spec)
					curFilterMode := app.keymapFilterMode
					if curFilterMode == "" {
						curFilterMode = keymapFilterAll
					}
					ui.Row().Key("settings-keymap-summary-row").
						Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center), style.Wrap(true)).
						Children(func() {
							filterOpts := []segmentedOption{
								{ID: keymapFilterAll, Label: m.SettingsKeymapFilterAll(len(catalog.Rows))},
								{ID: keymapFilterBound, Label: m.SettingsKeymapFilterBound(catalog.BoundRowCount)},
								{ID: keymapFilterUnbound, Label: m.SettingsKeymapFilterUnbound(catalog.UnboundCount)},
								{ID: keymapFilterCustom, Label: m.SettingsKeymapFilterCustom(catalog.CustomCount)},
							}
							if catalog.ConflictCount > 0 || curFilterMode == keymapFilterConflict {
								filterOpts = append(filterOpts, segmentedOption{
									ID:    keymapFilterConflict,
									Label: m.SettingsKeymapFilterConflict(catalog.ConflictCount),
								})
							}
							renderSegmentedControl("keymap-filter-mode", filterOpts, func() string {
								app.settingsRev.Get()
								if app.keymapFilterMode == "" {
									return keymapFilterAll
								}
								return app.keymapFilterMode
							}, func(next string) {
								app.keymapFilterMode = next
								app.keymapRowsScroll.ScrollTo(app.keymapRowsScroll.X(), 0)
								app.notifySettings()
							})
							ui.Spacer()
							ui.Text(m.SettingsKeymapAllActionsSummary(catalog.TotalActions, catalog.BoundActions, catalog.UnboundCount)).
								Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
						})
				})
			})

		renderSettingsRule()

		// Five-Column VS Code-Style Header
		ui.Row().Key("settings-keymap-header").
			Style(
				style.Width(style.Fill), style.Padding(8, 14), style.Gap(8), style.Align(style.Center),
				style.Background(func() style.Color {
					app.themeRev.Get()
					return app.currentTheme().SidebarBg
				}),
			).
			Children(func() {
				ui.Text(m.SettingsKeymapColAction()).
					Style(style.FontSize(11), style.FontWeight(style.Bold), style.Grow(1), style.MinWidth(0), style.SingleLine(true), style.TextColor(style.Palette.TextMuted))
				ui.Text(m.SettingsKeymapColKeys()).
					Style(style.FontSize(11), style.FontWeight(style.Bold), style.Width(124), style.SingleLine(true), style.TextColor(style.Palette.TextMuted))
				ui.Text(m.SettingsKeymapColContext()).
					Style(style.FontSize(11), style.FontWeight(style.Bold), style.Width(132), style.SingleLine(true), style.TextColor(style.Palette.TextMuted))
				ui.Text(m.SettingsKeymapColSource()).
					Style(style.FontSize(11), style.FontWeight(style.Bold), style.Width(88), style.SingleLine(true), style.TextColor(style.Palette.TextMuted))
				ui.Text(m.SettingsKeymapColActions()).
					Style(style.FontSize(11), style.FontWeight(style.Bold), style.Width(156), style.SingleLine(true), style.TextColor(style.Palette.TextMuted))
			})

		// Dynamic Filtered Keymap Rows List
		ui.Dynamic(func() {
			filterText := filterSig.Get()
			app.settingsRev.Get()
			app.vimRev.Get()
			app.themeRev.Get()
			spec := app.currentTheme()
			curMsgs := app.msgs()

			catalog := app.buildKeymapCatalog(spec)
			curFilterMode := app.keymapFilterMode
			if curFilterMode == "" {
				curFilterMode = keymapFilterAll
			}

			rawTokens := strings.Fields(strings.ToLower(strings.TrimSpace(filterText)))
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

			activeFilter := curFilterMode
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

			if len(filtered) == 0 {
				renderSettingsRule()
				ui.Column().Key("settings-keymap-empty").
					Style(style.Width(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Padding(20, 14)).
					Children(func() {
						ui.Text(curMsgs.SettingsSearchEmpty(filterText)).
							Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
					})
				return
			}

			ui.ScrollView().Key("settings-keymap-rows-scroll").
				TrackScroll(app.keymapRowsScroll).
				Style(style.MaxHeight(480), style.Width(style.Fill)).
				Children(func() {
					ui.Column().Style(style.Width(style.Fill)).Children(func() {
						for i, r := range filtered {
							r := r
							renderSettingsRule()
							rowKey := fmt.Sprintf("keymap-row-%d-%s-%s-%s-%s", i, r.ActionID, r.Binding.Mode, r.Binding.Context, r.Binding.Sequence)
							ui.Row().Key(rowKey).
								Style(
									style.Width(style.Fill), style.Padding(7, 14), style.Gap(8), style.Align(style.Center),
									style.Hover(style.Background(style.Palette.SurfaceHover.Alpha(0.45))),
								).
								Children(func() {
									// Column 1: Action / Target + Description + Plugin/Conflict badge
									ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
										ui.Row().Style(style.Width(style.Fill), style.MinWidth(0), style.Align(style.Center), style.Gap(6)).Children(func() {
											ui.Text(r.Target).
												Style(style.FontSize(12), style.FontWeight(style.Bold), style.SingleLine(true), style.TextColor(style.Palette.Text)).TruncateMiddle().
												Tooltip(r.Target)

											if r.PluginOwner != "" {
												ui.Text(r.PluginOwner).
													Style(style.FontSize(9), style.FontWeight(style.Bold), style.SingleLine(true), style.TextColor(spec.StatusVisual), style.Background(spec.StatusVisual.Alpha(0.14)), style.Padding(1, 5), style.Radius(RadiusSM))
											}
											if r.HasConflict {
												ui.Text("!").
													Style(style.FontSize(10), style.FontWeight(style.Bold), style.TextColor(spec.BadgeWarning), style.Background(spec.BadgeWarning.Alpha(0.18)), style.Padding(0, 5), style.Radius(RadiusPill)).
													Tooltip(r.ConflictNames)
											}
										})
										if r.Description != "" && r.Description != r.Target {
											ui.Text(r.Description).
												Style(style.FontSize(11), style.SingleLine(true), style.TextColor(style.Palette.TextMuted)).TruncateMiddle()
										}
									})

									// Column 2: Keybinding pill (clickable to open recorder)
									ui.Row().Style(style.Width(124), style.MinWidth(0), style.Align(style.Center)).Children(func() {
										if r.Bound {
											pill := ui.Row().Key("keymap-keycap-"+rowKey).
												Role(ui.RoleButton).
												Label(r.Binding.Sequence).
												Style(
													style.Cursor(style.CursorPointer),
													style.Background(style.Palette.Accent.Alpha(0.14)),
													style.Padding(2, 6), style.Radius(RadiusSM),
													style.Hover(style.Background(style.Palette.Accent.Alpha(0.24))),
													style.Pressed(style.Background(style.Palette.Accent.Alpha(0.32))),
													transitionInteractiveColors().attr(),
												)
											pill.OnClick(func() {
												if r.ActionID != "" {
													app.openKeymapRecorder(r, false)
												}
											})
											pill.Children(func() {
												ui.Text(r.Binding.Sequence).
													Style(style.FontSize(11), style.FontWeight(style.Bold), style.SingleLine(true), style.TextColor(style.Palette.Accent)).TruncateMiddle().
													Tooltip(r.Binding.Sequence)
											})
										} else {
											dash := ui.Row().Key("keymap-unbound-"+rowKey).
												Role(ui.RoleButton).
												Label(curMsgs.SettingsKeymapUnboundDash()).
												Style(
													style.Cursor(style.CursorPointer),
													style.Background(spec.SidebarBg),
													style.BorderWidth(1), style.BorderColor(style.Palette.Border),
													style.Padding(2, 6), style.Radius(RadiusSM),
													style.Hover(style.Background(style.Palette.SurfaceHover), style.BorderColor(style.Palette.BorderStrong)),
													style.Pressed(style.Background(style.Palette.SurfacePressed)),
													transitionInteractiveColors().attr(),
												)
											dash.OnClick(func() {
												if r.ActionID != "" {
													app.openKeymapRecorder(r, false)
												}
											})
											dash.Children(func() {
												ui.Text(curMsgs.SettingsKeymapUnboundDash()).
													Style(style.FontSize(10), style.SingleLine(true), style.TextColor(style.Palette.TextMuted))
											})
										}
									})

									// Column 3: Scope (Mode · Context)
									ui.Box().Style(style.Width(132), style.MinWidth(0)).Children(func() {
										ui.Text(r.Scope).
											Style(style.FontSize(11), style.SingleLine(true), style.TextColor(style.Palette.TextMuted)).TruncateMiddle()
									})

									// Column 4: Source Badge
									ui.Row().Style(style.Width(88), style.MinWidth(0), style.Align(style.Center)).Children(func() {
										ui.Text(r.SourceText).
											Style(style.FontSize(10), style.FontWeight(style.Bold), style.SingleLine(true), style.TextColor(r.SourceCol), style.Background(spec.SidebarBg), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Padding(2, 6), style.Radius(RadiusPill)).TruncateMiddle()
									})

									// Column 5: Interactive Actions (Set/Edit, +Add, Unbind, Reset)
									ui.Row().Style(style.Width(156), style.NoShrink(true), style.Gap(4), style.Align(style.Center)).Children(func() {
										if r.ActionID != "" {
											editLabel := curMsgs.SettingsKeymapBtnEdit()
											if !r.Bound {
												editLabel = curMsgs.SettingsKeymapBtnSet()
											}
											ui.Button(editLabel).Key("btn-km-edit-" + rowKey).
												Label(editLabel + " " + r.ActionID).
												KeepFocus().Style(style.Padding(2, 6)).
												OnClick(func() {
													app.openKeymapRecorder(r, false)
												})
											if r.Bound {
												ui.Button("+").Key("btn-km-add-" + rowKey).
													Label(curMsgs.SettingsKeymapBtnAdd() + " " + r.ActionID).
													Tooltip(curMsgs.SettingsKeymapBtnAdd()).
													KeepFocus().Style(style.Padding(2, 5)).
													OnClick(func() {
														app.openKeymapRecorder(r, true)
													})
											}
										}
										if r.Bound && r.Binding.Source != vim.SourcePlugin {
											ui.Button(curMsgs.SettingsKeymapBtnRemove()).Key("btn-km-del-" + rowKey).
												Label(curMsgs.SettingsKeymapBtnRemove() + " " + r.Target + " " + r.Binding.Sequence).
												KeepFocus().Style(style.Padding(2, 6)).
												OnClick(func() {
													app.removeKeymapRowBinding(r)
												})
										}
										if r.ActionID != "" && r.IsCustomized {
											ui.Button(curMsgs.SettingsKeymapBtnReset()).Key("btn-km-reset-" + rowKey).
												Label(curMsgs.SettingsKeymapBtnReset() + " " + r.ActionID).
												KeepFocus().Style(style.Padding(2, 6)).
												OnClick(func() {
													app.resetActionKeybindings(r.ActionID)
												})
										}
									})
								})
						}
					})
				})
		})
	})
}

// -----------------------------------------------------------------------------
// Interactive Keybinding Recorder Overlay Modal
// -----------------------------------------------------------------------------

func (app *App) renderKeymapRecorderModal(_ ThemeSpec) {
	ui.Show(func() bool {
		app.overlayRev.Get()
		app.shellRev.Get()
		return app.settingsOpen && app.keymapEditOpen
	}, func() {
		ui.Overlay(func() {
			ui.Shortcut(0, ui.KeyEscape, func() {
				app.closeKeymapRecorder()
			})
			c := ui.Current()
			size := c.Size()
			seqSig := ensureString(&app.keymapEditSeq)

			titleFn := func() string {
				app.overlayRev.Get()
				app.settingsRev.Get()
				app.shellRev.Get()
				m := app.msgs()
				actionDesc := app.localizedActionDesc(app.keymapEditActionID, app.keymapEditActionID)
				if app.keymapEditIsAdd {
					return m.SettingsKeymapRecorderAddTitle(actionDesc)
				}
				return m.SettingsKeymapRecorderTitle(actionDesc)
			}

			backdrop := ui.Box().Key("keymap-recorder-backdrop").
				Style(
					style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0),
					style.Align(style.Center), style.Justify(style.Center), style.Padding(Space5),
					style.Background(func() style.Color {
						app.themeRev.Get()
						return app.currentTheme().Tokens.BackdropScrim
					}),
					transitionModalBackdrop().attr(),
				).
				OnClick(func() {
					app.closeKeymapRecorder()
				})

			backdrop.Children(func() {
				card := ui.Column().Key("keymap-recorder-modal").
					Role(ui.RoleDialog).
					Label(titleFn).
					Style(
						style.Width(func() style.Length {
							winW := size.Get().Width
							modalW := float32(560)
							if winW > 0 && winW-48 < modalW {
								modalW = max(340, winW-48)
							}
							return style.Px(modalW)
						}),
						style.MaxWidth(style.Percent(94)),
						style.Padding(18, 20), style.Gap(14),
						style.Background(style.Palette.Surface),
						style.BorderWidth(1),
						style.BorderColor(func() style.Color {
							app.themeRev.Get()
							return app.currentTheme().Tokens.HairlineBorder
						}),
						style.Radius(RadiusXL),
						style.Shadow(func() style.BoxShadow {
							app.themeRev.Get()
							return style.BoxShadow{X: 0, Y: 12, Blur: 32, Spread: 0, Color: app.currentTheme().Tokens.ModalShadow}
						}),
					).
					OnClick(func() {})
				animateModalPanelEnter(card).Children(func() {
					// Header
					ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
						ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
							ui.Text(titleFn).Style(style.FontSize(15), style.FontWeight(style.Bold), style.SingleLine(true), style.TextColor(style.Palette.Text)).TruncateMiddle()
							ui.Text(func() string {
								app.overlayRev.Get()
								return app.keymapEditActionID
							}).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
						})
						ui.Button("✕").Key("btn-km-rec-close").
							Label(func() string {
								app.shellRev.Get()
								return app.msgs().CommonClose()
							}).
							KeepFocus().Style(style.Padding(3, 8)).
							OnClick(func() {
								app.closeKeymapRecorder()
							})
					})

					ui.Text(func() string {
						app.shellRev.Get()
						return app.msgs().SettingsKeymapRecorderHint()
					}).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))

					// Live Key Capture Display Box
					captureBox := ui.Row().Key("keymap-recorder-capture-box").
						Style(
							style.Width(style.Fill), style.MinHeight(52), style.Padding(10, 14), style.Gap(8), style.Align(style.Center),
							style.Background(func() style.Color {
								app.themeRev.Get()
								return app.currentTheme().ComposerBg
							}),
							style.BorderWidth(func() float32 {
								app.overlayRev.Get()
								app.themeRev.Get()
								return BorderEmphasisWidth(app.currentTheme().Dark, app.keymapEditRecording)
							}),
							style.BorderColor(func() style.Color {
								app.overlayRev.Get()
								app.themeRev.Get()
								if app.keymapEditRecording {
									return app.currentTheme().Tokens.ActiveBorder
								}
								return style.Palette.Border
							}),
							style.When(func() bool {
								app.overlayRev.Get()
								return !app.keymapEditRecording
							}, style.Hover(style.BorderColor(style.Palette.BorderStrong))),
							style.Radius(RadiusLG), style.Cursor(style.CursorPointer),
							transitionInteractiveColors().attr(),
						)
					captureBox.OnClick(func() {
						app.keymapEditRecording = true
						app.modalRootHandle.Focus()
						app.notifyOverlay()
					})
					captureBox.Children(func() {
						ui.Dynamic(func() {
							seqText := seqSig.Get()
							app.overlayRev.Get()
							app.settingsRev.Get()
							app.shellRev.Get()
							curMsgs := app.msgs()
							toks := vim.SplitSequence(seqText)
							if len(toks) == 0 {
								hintText := curMsgs.SettingsKeymapUnboundDash()
								if app.keymapEditRecording {
									hintText = curMsgs.SettingsKeymapRecorderListening()
								}
								ui.Text(hintText).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted), style.Grow(1))
								return
							}
							ui.Row().Style(style.Grow(1), style.Gap(6), style.Align(style.Center), style.Wrap(true)).Children(func() {
								for idx, tok := range toks {
									ui.Text(tok).Key(fmt.Sprintf("rec-tok-%d", idx)).
										Style(
											style.FontSize(13), style.FontWeight(style.Bold),
											style.TextColor(style.Palette.Accent),
											style.Background(style.Palette.Accent.Alpha(0.16)),
											style.BorderWidth(1), style.BorderColor(style.Palette.Accent.Alpha(0.4)),
											style.Padding(3, 9), style.Radius(RadiusMD),
										)
								}
							})
						})

						ui.Button(func() string {
							app.overlayRev.Get()
							app.settingsRev.Get()
							app.shellRev.Get()
							if app.keymapEditRecording {
								return app.msgs().SettingsKeymapRecorderStopBtn()
							}
							return app.msgs().SettingsKeymapRecorderStartBtn()
						}).Key("btn-km-rec-toggle").
							KeepFocus().Style(style.Padding(4, 9)).
							OnClick(func() {
								app.keymapEditRecording = !app.keymapEditRecording
								if app.keymapEditRecording {
									app.modalRootHandle.Focus()
								}
								app.notifyOverlay()
							})

						ui.Show(func() bool {
							return seqSig.Get() != ""
						}, func() {
							ui.Button(func() string {
								app.shellRev.Get()
								return app.msgs().SettingsKeymapRecorderClearBtn()
							}).Key("btn-km-rec-clear").
								KeepFocus().Style(style.Padding(4, 9)).
								OnClick(func() {
									seqSig.Set("")
									app.keymapEditErr = ""
									app.notifyOverlay()
								})
						})
					})

					// Manual Sequence Input (mounted persistently outside dynamic badges/errors so typing never loses focus)
					ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
						ui.Text(func() string {
							app.shellRev.Get()
							return app.msgs().SettingsKeymapRecorderSeqLabel()
						}).Style(style.FontSize(11), style.FontWeight(style.Bold), style.TextColor(style.Palette.TextMuted))
						ui.TextInput(seqSig).
							Placeholder(func() string {
								app.shellRev.Get()
								return app.msgs().SettingsKeymapRecorderSeqPlaceholder()
							}).
							OnTextKey(func(k ui.TextKey) bool {
								switch k.Key {
								case ui.KeyEscape:
									if k.Mods == 0 {
										app.closeKeymapRecorder()
										return true
									}
								case ui.KeyEnter:
									if k.Mods == 0 {
										seqSig.Set(k.Text())
										app.saveKeymapEdit()
										return true
									}
								}
								return false
							}).
							OnChange(func() {
								if app.keymapEditErr != "" {
									app.keymapEditErr = ""
									app.notifyOverlay()
								}
							}).
							Key("keymap-recorder-seq-input").
							Ref(&app.keymapEditSeqHandle).
							Label(func() string {
								app.shellRev.Get()
								return app.msgs().SettingsKeymapRecorderSeqLabel()
							}).
							OnFocus(func(focused bool) {
								if focused && app.keymapEditRecording {
									app.keymapEditRecording = false
									app.notifyOverlay()
								}
							}).
							Style(style.Width(style.Fill))
					})

					// Mode Selector Chips
					ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
						ui.Text(func() string {
							app.shellRev.Get()
							return app.msgs().SettingsKeymapRecorderModeLabel()
						}).Style(style.FontSize(11), style.FontWeight(style.Bold), style.TextColor(style.Palette.TextMuted))
						ui.DynamicOn(func() string {
							app.shellRev.Get()
							return app.effectiveLocale()
						}, func(string) {
							modeOpts := []segmentedOption{
								{ID: string(vim.ModeNormal), Label: string(vim.ModeNormal)},
								{ID: string(vim.ModeInsert), Label: string(vim.ModeInsert)},
								{ID: keymapModeBoth, Label: app.msgs().SettingsKeymapRecorderBothModes()},
								{ID: string(vim.ModeVisual), Label: string(vim.ModeVisual)},
								{ID: string(vim.ModeTerminal), Label: string(vim.ModeTerminal)},
								{ID: string(vim.ModeOverlay), Label: string(vim.ModeOverlay)},
							}
							renderSegmentedControl("keymap-rec-mode", modeOpts, func() string {
								app.overlayRev.Get()
								return app.keymapEditModeChoice
							}, func(next string) {
								app.keymapEditModeChoice = next
								app.notifyOverlay()
							})
						})
					})

					// Context Selector Chips
					ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
						ui.Text(func() string {
							app.shellRev.Get()
							return app.msgs().SettingsKeymapRecorderContextLabel()
						}).Style(style.FontSize(11), style.FontWeight(style.Bold), style.TextColor(style.Palette.TextMuted))
						ui.DynamicOn(func() string {
							app.shellRev.Get()
							return app.effectiveLocale()
						}, func(string) {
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
							renderSegmentedControl("keymap-rec-ctx", ctxOpts, func() string {
								app.overlayRev.Get()
								return string(app.keymapEditContext)
							}, func(next string) {
								app.keymapEditContext = vim.Context(next)
								app.notifyOverlay()
							})
						})
					})

					// Conflict Warning Banner
					ui.Dynamic(func() {
						seqSig.Get()
						app.overlayRev.Get()
						app.settingsRev.Get()
						app.shellRev.Get()
						app.vimRev.Get()
						app.themeRev.Get()
						conflicts := app.findKeymapEditConflicts()
						if len(conflicts) == 0 {
							return
						}
						spec := app.currentTheme()
						curMsgs := app.msgs()
						ui.Row().Key("keymap-recorder-conflict").
							Role(ui.RoleAlert).
							Style(
								style.Width(style.Fill), style.Padding(8, 12), style.Gap(8), style.Align(style.Center),
								style.Background(spec.BadgeWarning.Alpha(0.14)),
								style.BorderWidth(1), style.BorderColor(spec.BadgeWarning.Alpha(0.55)),
								style.Radius(RadiusMD),
								transitionInlineBanner().attr(),
							).
							Children(func() {
								ui.Text("⚠ "+curMsgs.SettingsKeymapConflictWarning(len(conflicts), strings.Join(conflicts, ", "))).
									Style(style.FontSize(11), style.TextColor(style.Palette.Text))
							})
					})

					// Validation Error Banner
					ui.Show(func() bool {
						app.overlayRev.Get()
						return app.keymapEditErr != ""
					}, func() {
						ui.Row().Key("keymap-recorder-error").
							Role(ui.RoleAlert).
							Style(
								style.Width(style.Fill), style.Padding(8, 12),
								style.Background(func() style.Color {
									app.themeRev.Get()
									return app.currentTheme().BadgeDeletion.Alpha(0.14)
								}),
								style.BorderWidth(1),
								style.BorderColor(func() style.Color {
									app.themeRev.Get()
									return app.currentTheme().BadgeDeletion.Alpha(0.55)
								}),
								style.Radius(RadiusMD),
								transitionInlineBanner().attr(),
							).
							Children(func() {
								ui.Text(func() string {
									app.overlayRev.Get()
									return app.keymapEditErr
								}).Style(style.FontSize(11), style.TextColor(style.Palette.Text))
							})
					})

					// Footer Buttons
					ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
						ui.Spacer()
						ui.Button(func() string {
							app.shellRev.Get()
							return app.msgs().CommonCancel()
						}).Key("btn-km-rec-cancel").Style(style.Padding(6, 14)).
							OnClick(func() {
								app.closeKeymapRecorder()
							})
						ui.PrimaryButton(func() string {
							app.shellRev.Get()
							return app.msgs().SettingsKeymapRecorderSaveBtn()
						}).Key("btn-km-rec-save").Style(style.Padding(6, 16)).
							OnClick(func() {
								app.saveKeymapEdit()
							})
					})
				})
			})
		})
	})
}
