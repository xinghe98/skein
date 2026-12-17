package gui

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/config"
	"github.com/xinghe98/skein/internal/plugin"
	"github.com/xinghe98/skein/internal/vim"
)

func kmTestClickRole(t *testing.T, tt *ui.Tester, role ui.AccessRole, label string) {
	t.Helper()
	acc, ok := tt.AccessByRole(role, label)
	if !ok || acc.Bounds.W <= 0 || acc.Bounds.H <= 0 {
		t.Fatalf("missing clickable %v %q; access=%+v texts=%v", role, label, tt.AccessAll(), tt.Texts())
	}
	tt.ClickAt(ui.Point{X: acc.Bounds.X + acc.Bounds.W/2, Y: acc.Bounds.Y + acc.Bounds.H/2})
}

func kmTestClickRolePrefix(t *testing.T, tt *ui.Tester, role ui.AccessRole, prefix string) {
	t.Helper()
	for _, acc := range tt.AccessAll() {
		if acc.Role == role && strings.HasPrefix(acc.Name, prefix) && acc.Bounds.W > 0 && acc.Bounds.H > 0 {
			tt.ClickAt(ui.Point{X: acc.Bounds.X + acc.Bounds.W/2, Y: acc.Bounds.Y + acc.Bounds.H/2})
			return
		}
	}
	t.Fatalf("missing clickable %v with prefix %q; access=%+v", role, prefix, tt.AccessAll())
}

func kmTestClickDialogRole(t *testing.T, tt *ui.Tester, role ui.AccessRole, label string) {
	t.Helper()
	all := tt.AccessAll()
	var (
		dlg    ui.AccessInfo
		dlgIdx = -1
	)
	for i, acc := range all {
		if acc.Role == ui.RoleDialog && acc.Bounds.W > 0 && acc.Bounds.H > 0 {
			dlg = acc
			dlgIdx = i
		}
	}
	if dlgIdx < 0 {
		t.Fatalf("expected open RoleDialog before clicking %v %q; access=%+v", role, label, all)
	}
	for _, acc := range all[dlgIdx+1:] {
		if acc.Role != role || acc.Name != label || acc.Bounds.W <= 0 || acc.Bounds.H <= 0 {
			continue
		}
		cx := acc.Bounds.X + acc.Bounds.W/2
		cy := acc.Bounds.Y + acc.Bounds.H/2
		if cx >= dlg.Bounds.X && cx <= dlg.Bounds.X+dlg.Bounds.W &&
			cy >= dlg.Bounds.Y && cy <= dlg.Bounds.Y+dlg.Bounds.H {
			tt.ClickAt(ui.Point{X: cx, Y: cy})
			return
		}
	}
	t.Fatalf("missing %v %q inside dialog %+v; access=%+v", role, label, dlg.Bounds, all)
}

func kmTestClickButtonNearText(t *testing.T, tt *ui.Tester, anchorText, btnLabel string) {
	t.Helper()
	anchorRect, ok := tt.Find(anchorText)
	if !ok || anchorRect.W <= 0 || anchorRect.H <= 0 {
		t.Fatalf("missing anchor text %q; texts=%v", anchorText, tt.Texts())
	}
	anchorY := anchorRect.Y + anchorRect.H/2

	var (
		best     ui.AccessInfo
		found    bool
		bestDist float64
	)
	for _, acc := range tt.AccessAll() {
		if acc.Role != ui.RoleButton || acc.Name != btnLabel || acc.Bounds.W <= 0 || acc.Bounds.H <= 0 {
			continue
		}
		cy := acc.Bounds.Y + acc.Bounds.H/2
		dist := math.Abs(float64(cy - anchorY))
		if !found || dist < bestDist {
			best = acc
			bestDist = dist
			found = true
		}
	}
	if !found {
		t.Fatalf("missing button %q near %q; access=%+v", btnLabel, anchorText, tt.AccessAll())
	}
	tt.ClickAt(ui.Point{X: best.Bounds.X + best.Bounds.W/2, Y: best.Bounds.Y + best.Bounds.H/2})
}

func kmTestSetFilter(t *testing.T, tt *ui.Tester, app *App, clearLabel, placeholder, query string) {
	t.Helper()
	if strings.TrimSpace(ensureString(&app.keymapFilter).Get()) != "" {
		kmTestClickRole(t, tt, ui.RoleButton, clearLabel)
	}
	if query != "" {
		kmTestClickRole(t, tt, ui.RoleTextField, placeholder)
		tt.Type(query)
	}
}

func kmTestHasTextContaining(tt *ui.Tester, substr string) bool {
	for _, txt := range tt.Texts() {
		if strings.Contains(txt, substr) {
			return true
		}
	}
	return false
}

func kmTestHasBinding(eng *vim.Engine, mode vim.Mode, ctx vim.Context, seq, actionID string, wantSrc vim.BindingSource) bool {
	for _, eb := range eng.EffectiveBindings() {
		if eb.Mode == mode && eb.Context == ctx && eb.Sequence == seq && primaryActionOfBinding(eb) == actionID {
			if wantSrc == "" || eb.Source == wantSrc {
				return true
			}
		}
	}
	return false
}

func kmTestHasActionBinding(eng *vim.Engine, actionID string) bool {
	for _, eb := range eng.EffectiveBindings() {
		if primaryActionOfBinding(eb) == actionID {
			return true
		}
	}
	return false
}

func kmTestPluginStatus(app *App, id string) (plugin.PluginStatus, bool) {
	for _, st := range app.PluginStatuses() {
		if st.ID == id {
			return st, true
		}
	}
	return plugin.PluginStatus{}, false
}

func TestKeymapEditorFullCatalogFiltersAndStandardMode(t *testing.T) {
	homeDir := t.TempDir()
	cfgPath := filepath.Join(homeDir, config.ConfigFileName)
	if err := os.WriteFile(cfgPath, []byte("language = \"en-US\"\npreset = \"qwerty-hjkl\"\n"), 0o600); err != nil {
		t.Fatalf("write config.toml: %v", err)
	}
	cfgMgr, diags, err := config.NewManager(homeDir)
	if err != nil || len(diags) != 0 {
		t.Fatalf("NewManager failed: err=%v diags=%+v", err, diags)
	}

	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
		ConfigMgr:     cfgMgr,
		HomeDir:       homeDir,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 1900)

	// 1. Open Settings -> Shortcuts & Input directly via <Cmd-S-k>.
	tt.Key(ui.Cmd|ui.Shift, ui.KeyK)
	if !app.IsSettingsOpen() || app.settingsPage != settingsPageShortcuts || !tt.HasText("Effective Keybindings") {
		t.Fatalf("expected <Cmd-S-k> to open Settings on Shortcuts & Input; open=%v page=%q texts=%v",
			app.IsSettingsOpen(), app.settingsPage, tt.Texts())
	}

	// 2. Close with Esc, then reopen via :shortcuts command bar.
	tt.Key(0, ui.KeyEscape)
	if app.IsSettingsOpen() {
		t.Fatal("expected Esc to close Settings")
	}
	tt.Type(":")
	tt.Type("shortcuts")
	tt.Key(0, ui.KeyEnter)
	if !app.IsSettingsOpen() || app.settingsPage != settingsPageShortcuts || !tt.HasText("Effective Keybindings") {
		t.Fatalf("expected :shortcuts to land on Settings -> Shortcuts & Input; open=%v page=%q",
			app.IsSettingsOpen(), app.settingsPage)
	}

	// 3. Verify the catalog enumerates ALL registered actions (bound + unbound).
	catalog := app.buildKeymapCatalog(app.currentTheme())
	if catalog.TotalActions <= 100 {
		t.Fatalf("expected TotalActions > 100, got %d", catalog.TotalActions)
	}
	if catalog.UnboundCount <= 0 {
		t.Fatalf("expected UnboundCount > 0, got %d", catalog.UnboundCount)
	}
	if catalog.BoundActions+catalog.UnboundCount != catalog.TotalActions {
		t.Fatalf("catalog counts inconsistent: bound=%d unbound=%d total=%d",
			catalog.BoundActions, catalog.UnboundCount, catalog.TotalActions)
	}
	wantSummary := app.msgs().SettingsKeymapAllActionsSummary(catalog.TotalActions, catalog.BoundActions, catalog.UnboundCount)
	if !tt.HasText(wantSummary) {
		t.Fatalf("expected catalog summary %q rendered; texts=%v", wantSummary, tt.Texts())
	}

	// Verify specific unbound actions exist in the catalog as unbound rows.
	unboundExpected := []string{"session.select_model", "editor.open", "mode.toggle_vim", "whichkey.show"}
	unboundFound := make(map[string]bool, len(unboundExpected))
	for _, r := range catalog.Rows {
		if !r.Bound {
			unboundFound[r.ActionID] = true
		}
	}
	for _, id := range unboundExpected {
		if !unboundFound[id] {
			t.Fatalf("expected %q to appear as an unbound row in catalog", id)
		}
	}

	// 4. Filter pill: switch to Unbound (N) -> hides bound-only rows, keeps unbound rows.
	kmTestClickRolePrefix(t, tt, ui.RoleRadio, "Unbound (")
	if app.keymapFilterMode != keymapFilterUnbound {
		t.Fatalf("expected keymapFilterMode=%q, got %q", keymapFilterUnbound, app.keymapFilterMode)
	}
	if tt.HasText("picker.open") || tt.HasText("nav.flash") {
		t.Fatalf("Unbound pill must hide bound-only actions (picker.open, nav.flash); texts=%v", tt.Texts())
	}
	if !tt.HasText("editor.open") || !tt.HasText("Not set") {
		t.Fatalf("Unbound pill must render unbound actions with 'Not set'; texts=%v", tt.Texts())
	}
	kmTestClickRolePrefix(t, tt, ui.RoleRadio, "All (")
	if app.keymapFilterMode != keymapFilterAll {
		t.Fatalf("expected keymapFilterMode=%q after clicking All pill, got %q", keymapFilterAll, app.keymapFilterMode)
	}

	// 5. Smart filter tokens: @unbound and @plugin.
	const filterPlaceholder = "Filter by key, action, or scope…"
	kmTestSetFilter(t, tt, app, "Clear", filterPlaceholder, "@unbound")
	if tt.HasText("picker.open") || tt.HasText("nav.flash") {
		t.Fatalf("@unbound must hide bound-only rows; texts=%v", tt.Texts())
	}
	for _, id := range unboundExpected {
		kmTestSetFilter(t, tt, app, "Clear", filterPlaceholder, "@unbound "+id)
		if !tt.HasText(id) || !tt.HasText("Unbound") || !tt.HasText("Not set") {
			t.Fatalf("@unbound %s must show unbound row for %q; texts=%v", id, id, tt.Texts())
		}
	}

	kmTestSetFilter(t, tt, app, "Clear", filterPlaceholder, "@plugin")
	if !tt.HasText("nav.flash") || !tt.HasText("flash") {
		t.Fatalf("@plugin must show nav.flash owned by flash; texts=%v", tt.Texts())
	}
	if !tt.HasText("whichkey.show") || !tt.HasText("which-key") {
		t.Fatalf("@plugin must show whichkey.show owned by which-key; texts=%v", tt.Texts())
	}
	if tt.HasText("picker.open") {
		t.Fatalf("@plugin must hide non-plugin action picker.open; texts=%v", tt.Texts())
	}
	kmTestSetFilter(t, tt, app, "Clear", filterPlaceholder, "")

	// 6. Toggle Vim Mode OFF (Standard mode): BOTH Standard Mode Shortcuts AND full
	//    Keyboard Shortcuts Editor remain visible and usable!
	kmTestClickRole(t, tt, ui.RoleSwitch, "Vim Mode")
	if app.VimEnabled() {
		t.Fatal("expected Vim Mode turned OFF")
	}
	if !tt.HasText("Standard Mode Shortcuts") {
		t.Fatalf("expected Standard Mode Shortcuts visible when Vim mode is OFF; texts=%v", tt.Texts())
	}
	if !tt.HasText("Effective Keybindings") {
		t.Fatalf("expected Effective Keybindings editor to remain visible in Standard mode; texts=%v", tt.Texts())
	}

	// Verify unbound action session.select_model can be bound and executed in Standard mode.
	kmTestSetFilter(t, tt, app, "Clear", filterPlaceholder, "session.select_model")
	if !tt.HasText("session.select_model") {
		t.Fatalf("expected session.select_model visible in Standard mode keymap editor; texts=%v", tt.Texts())
	}
	kmTestClickRole(t, tt, ui.RoleButton, "Set session.select_model")
	if !app.keymapEditOpen || app.keymapEditModeChoice != keymapModeBoth {
		t.Fatalf("expected recorder open in BOTH mode in Standard mode; open=%v modeChoice=%q",
			app.keymapEditOpen, app.keymapEditModeChoice)
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	if ensureString(&app.keymapEditSeq).Get() != "<Cmd-S-m>" {
		t.Fatalf("expected recorded sequence <Cmd-S-m> in Standard mode, got %q", ensureString(&app.keymapEditSeq).Get())
	}
	kmTestClickDialogRole(t, tt, ui.RoleButton, "Save to keymap.toml")
	if app.keymapEditOpen {
		t.Fatal("expected recorder modal closed after saving in Standard mode")
	}
	tt.Key(0, ui.KeyEscape)
	if app.IsSettingsOpen() {
		t.Fatal("expected Esc to close Settings in Standard mode")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	if !app.IsModelPickerOpen() {
		t.Fatalf("expected newly bound <Cmd-S-m> to open Model Picker in Standard mode")
	}
	tt.Key(0, ui.KeyEscape)
}

func TestKeymapEditorRecordConflictPersistAndExecute(t *testing.T) {
	homeDir := t.TempDir()
	cfgPath := filepath.Join(homeDir, config.ConfigFileName)
	kmPath := filepath.Join(homeDir, "keymap.toml")

	const userComment = "# My custom keymap comments"
	if err := os.WriteFile(cfgPath, []byte("language = \"en-US\"\npreset = \"qwerty-hjkl\"\n"), 0o600); err != nil {
		t.Fatalf("write config.toml: %v", err)
	}
	if err := os.WriteFile(kmPath, []byte(userComment+"\npreset = \"qwerty-hjkl\"\n"), 0o600); err != nil {
		t.Fatalf("write keymap.toml: %v", err)
	}

	cfgMgr, diags, err := config.NewManager(homeDir)
	if err != nil || len(diags) != 0 {
		t.Fatalf("NewManager failed: err=%v diags=%+v", err, diags)
	}

	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
		ConfigMgr:     cfgMgr,
		HomeDir:       homeDir,
	})
	defer app.Close()

	if d := app.Diagnostics(); len(d) != 0 {
		t.Fatalf("expected 0 diagnostics on startup, got %+v", d)
	}

	tt := ui.NewTester(app.View, 1380, 1900)
	const filterPlaceholder = "Filter by key, action, or scope…"

	// 1. Open Shortcuts & Input, filter to unbound session.select_model, open Key Recorder.
	tt.Key(ui.Cmd|ui.Shift, ui.KeyK)
	if !app.IsSettingsOpen() || app.settingsPage != settingsPageShortcuts {
		t.Fatalf("expected Settings on Shortcuts & Input; open=%v page=%q", app.IsSettingsOpen(), app.settingsPage)
	}
	kmTestSetFilter(t, tt, app, "Clear", filterPlaceholder, "session.select_model")
	kmTestClickRole(t, tt, ui.RoleButton, "Set session.select_model")
	if !app.keymapEditOpen || !app.keymapEditRecording {
		t.Fatalf("expected Key Recorder open & listening; open=%v recording=%v", app.keymapEditOpen, app.keymapEditRecording)
	}

	// 2. Conflict detection: record already-bound <Cmd-p> (picker.open in NORMAL/Global).
	tt.Key(ui.Cmd, ui.KeyP)
	if ensureString(&app.keymapEditSeq).Get() != "<Cmd-p>" {
		t.Fatalf("expected recorded conflict sequence <Cmd-p>, got %q", ensureString(&app.keymapEditSeq).Get())
	}
	if !kmTestHasTextContaining(tt, "Conflicts with") || !kmTestHasTextContaining(tt, "picker.open") {
		t.Fatalf("expected conflict warning banner referencing picker.open; texts=%v", tt.Texts())
	}
	hasConflictAlert := false
	for _, acc := range tt.AccessAll() {
		if acc.Role == ui.RoleAlert && acc.Bounds.W > 0 && acc.Bounds.H > 0 {
			hasConflictAlert = true
			break
		}
	}
	if !hasConflictAlert {
		t.Fatalf("expected conflict RoleAlert banner in Key Recorder modal; access=%+v", tt.AccessAll())
	}

	// 3. Clear, record <Leader>sm (Space -> s -> m in Vim mode), and Save.
	kmTestClickDialogRole(t, tt, ui.RoleButton, "Clear")
	if ensureString(&app.keymapEditSeq).Get() != "" {
		t.Fatalf("expected sequence cleared after Clear button, got %q", ensureString(&app.keymapEditSeq).Get())
	}
	if kmTestHasTextContaining(tt, "Conflicts with") {
		t.Fatalf("expected conflict warning cleared after Clear; texts=%v", tt.Texts())
	}

	tt.Key(0, ui.KeySpace)
	tt.Type("s")
	tt.Type("m")
	if ensureString(&app.keymapEditSeq).Get() != "<Leader>sm" {
		t.Fatalf("expected Space+s+m in Vim mode to record <Leader>sm, got %q", ensureString(&app.keymapEditSeq).Get())
	}
	kmTestClickDialogRole(t, tt, ui.RoleButton, "Save to keymap.toml")
	if app.keymapEditOpen {
		t.Fatalf("expected recorder modal closed after Save; err=%q", app.keymapEditErr)
	}

	// Verify keymap.toml preserves user comment & contains <Leader>sm -> session.select_model.
	kmRaw, err := os.ReadFile(kmPath)
	if err != nil {
		t.Fatalf("read keymap.toml: %v", err)
	}
	kmStr := string(kmRaw)
	if !strings.Contains(kmStr, userComment) {
		t.Fatalf("expected keymap.toml to preserve user comment:\n%s", kmStr)
	}
	if !strings.Contains(kmStr, `keys = "<Leader>sm"`) || !strings.Contains(kmStr, `action = "session.select_model"`) {
		t.Fatalf("expected keymap.toml to contain <Leader>sm -> session.select_model:\n%s", kmStr)
	}
	if !kmTestHasBinding(app.Vim(), vim.ModeNormal, vim.CtxGlobal, "<Space>sm", "session.select_model", vim.SourceTOML) {
		t.Fatalf("expected EffectiveBindings() to contain <Space>sm -> session.select_model (SourceTOML)")
	}

	// Close Settings and execute " sm" in NORMAL mode -> opens Model Picker!
	tt.Key(0, ui.KeyEscape)
	if app.IsSettingsOpen() {
		t.Fatal("expected Esc to close Settings")
	}
	tt.Type(" sm")
	if !app.IsModelPickerOpen() {
		t.Fatalf("expected typing ' sm' in NORMAL mode to execute session.select_model and open Model Picker")
	}
	tt.Key(0, ui.KeyEscape)
	if app.IsModelPickerOpen() {
		t.Fatal("expected Esc to close Model Picker")
	}

	// 4. Edit built-in ported plugin binding: nav.flash (default 's' from plugins/flash/init.lua).
	tt.Key(ui.Cmd|ui.Shift, ui.KeyK)
	kmTestSetFilter(t, tt, app, "Clear", filterPlaceholder, "nav.flash")
	if !tt.HasText("nav.flash") || !tt.HasText("Built-in Plugin") || !tt.HasText("flash") {
		t.Fatalf("expected nav.flash row with Built-in Plugin badge and flash owner; texts=%v", tt.Texts())
	}

	kmTestClickRole(t, tt, ui.RoleButton, "Edit nav.flash")
	if !app.keymapEditOpen || ensureString(&app.keymapEditSeq).Get() != "s" {
		t.Fatalf("expected Edit nav.flash recorder prefilled with 's'; open=%v seq=%q", app.keymapEditOpen, ensureString(&app.keymapEditSeq).Get())
	}
	kmTestClickDialogRole(t, tt, ui.RoleButton, "Clear")
	tt.Type("f")
	if ensureString(&app.keymapEditSeq).Get() != "f" {
		t.Fatalf("expected recorded key 'f', got %q", ensureString(&app.keymapEditSeq).Get())
	}
	kmTestClickDialogRole(t, tt, ui.RoleButton, "Save to keymap.toml")
	if app.keymapEditOpen {
		t.Fatalf("expected recorder closed after editing nav.flash; err=%q", app.keymapEditErr)
	}

	kmRaw, err = os.ReadFile(kmPath)
	if err != nil {
		t.Fatalf("read keymap.toml after nav.flash edit: %v", err)
	}
	kmStr = string(kmRaw)
	if !strings.Contains(kmStr, userComment) ||
		!strings.Contains(kmStr, `keys = "s"`) ||
		!strings.Contains(kmStr, `unbind = true`) ||
		!strings.Contains(kmStr, `keys = "f"`) ||
		!strings.Contains(kmStr, `action = "nav.flash"`) {
		t.Fatalf("expected keymap.toml to preserve comment, unbind 's', and bind 'f' -> nav.flash:\n%s", kmStr)
	}

	// Close Settings: 's' must NOT activate Flash, while 'f' DOES activate Flash!
	tt.Key(0, ui.KeyEscape)
	tt.Type("s")
	if app.isFlashActive() || app.Vim().Mode() != vim.ModeNormal {
		t.Fatalf("expected unbound 's' NOT to activate Flash; active=%v mode=%s", app.isFlashActive(), app.Vim().Mode())
	}
	tt.Type("f")
	if !app.isFlashActive() {
		t.Fatalf("expected newly bound 'f' to activate Flash; mode=%s", app.Vim().Mode())
	}
	tt.Key(0, ui.KeyEscape)
	if app.isFlashActive() || app.Vim().Mode() != vim.ModeNormal {
		t.Fatalf("expected Esc to exit Flash; active=%v mode=%s", app.isFlashActive(), app.Vim().Mode())
	}

	// 5. '+' Add Binding on nav.flash -> adds <Leader>f WITHOUT removing 'f'.
	tt.Key(ui.Cmd|ui.Shift, ui.KeyK)
	kmTestSetFilter(t, tt, app, "Clear", filterPlaceholder, "nav.flash")
	kmTestClickRole(t, tt, ui.RoleButton, "+ Add nav.flash")
	if !app.keymapEditOpen || !app.keymapEditIsAdd || ensureString(&app.keymapEditSeq).Get() != "" {
		t.Fatalf("expected Add Binding recorder open & empty; open=%v isAdd=%v seq=%q",
			app.keymapEditOpen, app.keymapEditIsAdd, ensureString(&app.keymapEditSeq).Get())
	}
	tt.Key(0, ui.KeySpace)
	tt.Type("f")
	if ensureString(&app.keymapEditSeq).Get() != "<Leader>f" {
		t.Fatalf("expected recorded extra binding <Leader>f, got %q", ensureString(&app.keymapEditSeq).Get())
	}
	kmTestClickDialogRole(t, tt, ui.RoleButton, "Save to keymap.toml")
	if app.keymapEditOpen {
		t.Fatalf("expected Add Binding recorder closed after Save; err=%q", app.keymapEditErr)
	}
	if !kmTestHasBinding(app.Vim(), vim.ModeNormal, vim.CtxGlobal, "f", vim.ActionFlashStart, vim.SourceTOML) ||
		!kmTestHasBinding(app.Vim(), vim.ModeNormal, vim.CtxGlobal, "<Space>f", vim.ActionFlashStart, vim.SourceTOML) {
		t.Fatalf("expected BOTH 'f' and '<Space>f' active for nav.flash after + Add")
	}
	// Verify both ' f' and 'f' trigger Flash live.
	tt.Key(0, ui.KeyEscape)
	tt.Type(" f")
	if !app.isFlashActive() {
		t.Fatal("expected added '<Leader>f' to activate Flash")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Type("f")
	if !app.isFlashActive() {
		t.Fatal("expected existing 'f' to keep activating Flash")
	}
	tt.Key(0, ui.KeyEscape)

	// 6. Reset nav.flash -> restores default 's' (SourceBuiltinPlugin) and removes nav.flash overrides
	//    while preserving session.select_model and user comments.
	tt.Key(ui.Cmd|ui.Shift, ui.KeyK)
	kmTestSetFilter(t, tt, app, "Clear", filterPlaceholder, "nav.flash")
	kmTestClickRole(t, tt, ui.RoleButton, "Reset nav.flash")
	if !kmTestHasBinding(app.Vim(), vim.ModeNormal, vim.CtxGlobal, "s", vim.ActionFlashStart, vim.SourceBuiltinPlugin) {
		t.Fatal("expected Reset nav.flash to restore default 's' (SourceBuiltinPlugin)")
	}
	if kmTestHasBinding(app.Vim(), vim.ModeNormal, vim.CtxGlobal, "f", vim.ActionFlashStart, "") ||
		kmTestHasBinding(app.Vim(), vim.ModeNormal, vim.CtxGlobal, "<Space>f", vim.ActionFlashStart, "") {
		t.Fatal("expected Reset nav.flash to remove custom 'f' and '<Space>f' bindings")
	}
	if !kmTestHasBinding(app.Vim(), vim.ModeNormal, vim.CtxGlobal, "<Space>sm", "session.select_model", vim.SourceTOML) {
		t.Fatal("expected Reset nav.flash to leave unrelated session.select_model binding intact")
	}

	// 7. Unbind default 's' on nav.flash -> persists unbind = true and makes nav.flash unbound.
	kmTestClickRole(t, tt, ui.RoleButton, "Unbind nav.flash s")
	if kmTestHasActionBinding(app.Vim(), vim.ActionFlashStart) {
		t.Fatal("expected nav.flash to be completely unbound after Unbind")
	}
	kmRaw, err = os.ReadFile(kmPath)
	if err != nil {
		t.Fatalf("read keymap.toml after Unbind: %v", err)
	}
	if !strings.Contains(string(kmRaw), `unbind = true`) || !strings.Contains(string(kmRaw), `keys = "s"`) {
		t.Fatalf("expected Unbind to persist unbind = true for 's':\n%s", string(kmRaw))
	}
	if !tt.HasText("Unbound") {
		t.Fatalf("expected nav.flash row to display Unbound badge; texts=%v", tt.Texts())
	}
	// Close Settings (clear filter focus via modal root first if needed by clicking Back or Esc).
	kmTestClickRole(t, tt, ui.RoleButton, "Back")
	if app.IsSettingsOpen() {
		t.Fatal("expected Back button to close Settings")
	}
	tt.Type("s")
	if app.isFlashActive() {
		t.Fatal("expected unbound 's' NOT to activate Flash")
	}

	// 8. Reset All -> strips all [[bind]] blocks while preserving user comment & preset, restoring nav.flash 's'.
	tt.Key(ui.Cmd|ui.Shift, ui.KeyK)
	kmTestClickRole(t, tt, ui.RoleButton, "Reset All")
	kmRaw, err = os.ReadFile(kmPath)
	if err != nil {
		t.Fatalf("read keymap.toml after Reset All: %v", err)
	}
	kmStr = string(kmRaw)
	if strings.Contains(kmStr, "[[bind]]") {
		t.Fatalf("expected Reset All to remove all [[bind]] blocks, got:\n%s", kmStr)
	}
	if !strings.Contains(kmStr, userComment) || !strings.Contains(kmStr, `preset = "qwerty-hjkl"`) {
		t.Fatalf("expected Reset All to preserve comment and preset:\n%s", kmStr)
	}
	if !kmTestHasBinding(app.Vim(), vim.ModeNormal, vim.CtxGlobal, "s", vim.ActionFlashStart, vim.SourceBuiltinPlugin) {
		t.Fatal("expected Reset All to restore default nav.flash 's'")
	}
	if kmTestHasActionBinding(app.Vim(), "session.select_model") {
		t.Fatal("expected Reset All to restore session.select_model to unbound")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Type("s")
	if !app.isFlashActive() {
		t.Fatal("expected 's' to activate Flash again after Reset All")
	}
	tt.Key(0, ui.KeyEscape)
}

func TestPortedPluginsDisablePersistCustomizeAndUserOverride(t *testing.T) {
	homeDir := t.TempDir()
	cfgPath := filepath.Join(homeDir, config.ConfigFileName)
	if err := os.WriteFile(cfgPath, []byte("language = \"en-US\"\neditor = \"nvim\"\n"), 0o600); err != nil {
		t.Fatalf("write config.toml: %v", err)
	}
	cfgMgr, diags, err := config.NewManager(homeDir)
	if err != nil || len(diags) != 0 {
		t.Fatalf("NewManager failed: err=%v diags=%+v", err, diags)
	}

	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
		ConfigMgr:     cfgMgr,
		HomeDir:       homeDir,
	})
	defer app.Close()

	// 1. Initial status: both built-in ported plugins discovered, enabled, not overridden.
	for _, id := range []string{"flash", "which-key"} {
		st, ok := kmTestPluginStatus(app, id)
		if !ok {
			t.Fatalf("expected %q in app.PluginStatuses(), got %+v", id, app.PluginStatuses())
		}
		if !st.Builtin || !st.Enabled || st.Overridden {
			t.Fatalf("unexpected initial status for %q: %+v", id, st)
		}
	}

	tt := ui.NewTester(app.View, 1280, 1900)

	// Open Settings -> Shortcuts & Input so Plugins & Extensions section is visible in viewport.
	tt.Key(ui.Cmd|ui.Shift, ui.KeyK)
	if !tt.HasText("Plugins & Extensions") || !tt.HasText("Flash Jump") || !tt.HasText("Which-Key") {
		t.Fatalf("expected Plugins & Extensions section with Flash Jump & Which-Key; texts=%v", tt.Texts())
	}
	for _, forbid := range []string{"folke/", "Ported from", "plugins/flash", "plugins/which-key"} {
		if kmTestHasTextContaining(tt, forbid) {
			t.Fatalf("Plugins & Extensions UI must not render %q; texts=%v", forbid, tt.Texts())
		}
	}

	// 2. Toggle Flash OFF via UI Switch -> persists disabled = ["flash"], disables Flash runtime & 's'.
	kmTestClickRole(t, tt, ui.RoleSwitch, "Flash Jump")
	if st, ok := kmTestPluginStatus(app, "flash"); !ok || st.Enabled {
		t.Fatalf("expected flash disabled after toggling switch; ok=%v st=%+v", ok, st)
	}
	if app.FlashRuntime().Enabled() {
		t.Fatal("expected FlashRuntime().Enabled() == false")
	}
	cfgRaw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read config.toml after disabling flash: %v", err)
	}
	if !strings.Contains(string(cfgRaw), "[plugins]") || !strings.Contains(string(cfgRaw), `disabled = ["flash"]`) {
		t.Fatalf("expected config.toml to persist disabled = [\"flash\"]:\n%s", string(cfgRaw))
	}

	tt.Key(0, ui.KeyEscape)
	tt.Type("s")
	if app.isFlashActive() || app.Vim().Mode() != vim.ModeNormal {
		t.Fatalf("expected 's' NOT to activate Flash while flash plugin is disabled; active=%v mode=%s",
			app.isFlashActive(), app.Vim().Mode())
	}

	// 3. Toggle Which-Key OFF via UI Switch -> persists both in disabled, suppresses Which-Key popup.
	tt.Key(ui.Cmd|ui.Shift, ui.KeyK)
	kmTestClickRole(t, tt, ui.RoleSwitch, "Which-Key")
	if st, ok := kmTestPluginStatus(app, "which-key"); !ok || st.Enabled {
		t.Fatalf("expected which-key disabled after toggling switch; ok=%v st=%+v", ok, st)
	}
	if app.WhichKeyRuntime().Enabled() {
		t.Fatal("expected WhichKeyRuntime().Enabled() == false")
	}
	cfgRaw, err = os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read config.toml after disabling which-key: %v", err)
	}
	if !strings.Contains(string(cfgRaw), `disabled = ["flash", "which-key"]`) {
		t.Fatalf("expected config.toml to persist disabled = [\"flash\", \"which-key\"]:\n%s", string(cfgRaw))
	}

	tt.Key(0, ui.KeyEscape)
	tt.Type(" ")
	app.ShowWhichKeyNow()
	tt.Frame()
	if kmTestHasTextContaining(tt, "which-key ·") || tt.HasText("+approval") {
		t.Fatalf("expected Which-Key popup suppressed when which-key plugin is disabled; texts=%v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)

	// 4. Toggle both back ON -> clears disabled in config.toml and restores Flash & Which-Key.
	tt.Key(ui.Cmd|ui.Shift, ui.KeyK)
	kmTestClickRole(t, tt, ui.RoleSwitch, "Flash Jump")
	kmTestClickRole(t, tt, ui.RoleSwitch, "Which-Key")
	if !app.FlashRuntime().Enabled() || !app.WhichKeyRuntime().Enabled() {
		t.Fatalf("expected both runtimes enabled after toggling switches back ON; flash=%v wk=%v",
			app.FlashRuntime().Enabled(), app.WhichKeyRuntime().Enabled())
	}
	cfgRaw, err = os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read config.toml after re-enabling plugins: %v", err)
	}
	if !strings.Contains(string(cfgRaw), `disabled = []`) {
		t.Fatalf("expected disabled = [] in config.toml after re-enabling both plugins:\n%s", string(cfgRaw))
	}

	tt.Key(0, ui.KeyEscape)
	tt.Type("s")
	if !app.isFlashActive() {
		t.Fatal("expected 's' to activate Flash after re-enabling flash plugin")
	}
	tt.Key(0, ui.KeyEscape)

	tt.Type(" ")
	app.ShowWhichKeyNow()
	tt.Frame()
	if !kmTestHasTextContaining(tt, "which-key ·") || !tt.HasText("+approval") {
		t.Fatalf("expected Which-Key popup restored after re-enabling which-key plugin; texts=%v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)

	// 5. Stub editorLauncher and click Customize on flash -> creates ~/.skein/plugins/flash/init.lua
	//    and invokes editorLauncher with that exact path.
	var (
		launchedBin  string
		launchedArgs []string
	)
	app.editorLauncher = func(bin string, args []string) error {
		launchedBin = bin
		launchedArgs = append([]string(nil), args...)
		return nil
	}

	tt.Key(ui.Cmd|ui.Shift, ui.KeyK)
	kmTestClickButtonNearText(t, tt, "Flash Jump", "Customize")

	wantOverridePath, err := filepath.Abs(filepath.Join(homeDir, "plugins", "flash", "init.lua"))
	if err != nil {
		t.Fatalf("abs override path: %v", err)
	}
	if _, statErr := os.Stat(wantOverridePath); statErr != nil {
		t.Fatalf("expected Customize to create %s on disk: %v", wantOverridePath, statErr)
	}
	if launchedBin != "nvim" {
		t.Fatalf("expected editorLauncher bin 'nvim', got %q (args=%v)", launchedBin, launchedArgs)
	}
	foundPathArg := false
	for _, arg := range launchedArgs {
		if filepath.Clean(arg) == filepath.Clean(wantOverridePath) {
			foundPathArg = true
			break
		}
	}
	if !foundPathArg {
		t.Fatalf("expected editorLauncher args to contain %q, got %v", wantOverridePath, launchedArgs)
	}

	// 6. Write custom Lua override configuring labels_qwerty="xyz" and binding 'F' -> nav.flash,
	//    reload configs, and verify Overridden status, FlashRuntime config, and live key execution.
	customFlashLua := `
skein.flash.configure({ labels_qwerty = "xyz" })
skein.keymap.set("n", "F", "nav.flash", { context = "global", desc = "Custom Flash jump" })
`
	if err := os.WriteFile(wantOverridePath, []byte(customFlashLua), 0o600); err != nil {
		t.Fatalf("write custom flash override: %v", err)
	}
	app.ReloadConfigs()
	tt.Frame()

	if d := app.Diagnostics(); len(d) != 0 {
		t.Fatalf("expected 0 diagnostics after custom flash override reload, got %+v", d)
	}
	flashSt, ok := kmTestPluginStatus(app, "flash")
	if !ok || !flashSt.Builtin || !flashSt.Enabled || !flashSt.Overridden {
		t.Fatalf("expected flash status Builtin=true Enabled=true Overridden=true, got ok=%v st=%+v", ok, flashSt)
	}
	if got := app.FlashRuntime().Config().LabelsQwerty; got != "xyz" {
		t.Fatalf("expected FlashRuntime().Config().LabelsQwerty == %q, got %q", "xyz", got)
	}
	if !tt.HasText("Overridden") || !tt.HasText("Open Script") {
		t.Fatalf("expected Overridden badge and Open Script button for overridden flash plugin; texts=%v", tt.Texts())
	}

	tt.Key(0, ui.KeyEscape)
	tt.Type("s")
	if app.isFlashActive() {
		t.Fatal("expected original 's' NOT to trigger Flash when overridden by user plugins/flash/init.lua")
	}
	tt.Type("F")
	if !app.isFlashActive() {
		t.Fatal("expected overridden 'F' to trigger Flash")
	}
	tt.Key(0, ui.KeyEscape)
	if app.isFlashActive() {
		t.Fatal("expected Esc to exit Flash")
	}
}

func TestKeymapEditorBilingualZhCN(t *testing.T) {
	homeDir := t.TempDir()
	cfgPath := filepath.Join(homeDir, config.ConfigFileName)
	if err := os.WriteFile(cfgPath, []byte("language = \"zh-CN\"\npreset = \"qwerty-hjkl\"\n"), 0o600); err != nil {
		t.Fatalf("write zh-CN config.toml: %v", err)
	}
	cfgMgr, diags, err := config.NewManager(homeDir)
	if err != nil || len(diags) != 0 {
		t.Fatalf("NewManager failed: err=%v diags=%+v", err, diags)
	}

	app := New(Options{
		Headless:      true,
		InitialLocale: "zh-CN",
		ConfigMgr:     cfgMgr,
		HomeDir:       homeDir,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 1900)

	tt.Key(ui.Cmd|ui.Shift, ui.KeyK)
	if !app.IsSettingsOpen() || app.settingsPage != settingsPageShortcuts {
		t.Fatalf("expected <Cmd-S-k> to open Settings on Shortcuts & Input in zh-CN; open=%v page=%q",
			app.IsSettingsOpen(), app.settingsPage)
	}

	for _, want := range []string{
		"快捷键与输入",
		"当前生效键位速查表",
		"插件与扩展",
		"全部 (",
		"已绑定 (",
		"未绑定 (",
		"打开 keymap.toml",
		"内置已启用",
		"自定义脚本",
		"Flash 快速跳转",
		"Which-Key 键位提示",
	} {
		if !kmTestHasTextContaining(tt, want) {
			t.Fatalf("zh-CN Shortcuts & Input page missing %q; texts=%v", want, tt.Texts())
		}
	}
	for _, forbid := range []string{"folke/", "移植自", "plugins/flash", "plugins/which-key"} {
		if kmTestHasTextContaining(tt, forbid) {
			t.Fatalf("zh-CN Plugins & Extensions UI must not render %q; texts=%v", forbid, tt.Texts())
		}
	}

	// Filter to an unbound action and open the Key Recorder modal to verify Chinese recorder copy.
	kmTestSetFilter(t, tt, app, "清空", "按按键、动作或作用域过滤…", "session.select_model")
	if !tt.HasText("session.select_model") || !tt.HasText("未绑定") || !tt.HasText("未设置") {
		t.Fatalf("expected zh-CN unbound row for session.select_model; texts=%v", tt.Texts())
	}

	kmTestClickRole(t, tt, ui.RoleButton, "设置 session.select_model")
	if !app.keymapEditOpen {
		t.Fatal("expected Key Recorder modal open in zh-CN")
	}

	for _, wantRec := range []string{
		"设置快捷键 · ",
		"直接按下想要的按键组合（支持多键序列），或在下方输入框手动填写。",
		"正在录制按键…",
		"停止录制",
		"按键序列",
		"模式",
		"作用域",
		"保存到 keymap.toml",
		"取消",
	} {
		if !kmTestHasTextContaining(tt, wantRec) {
			t.Fatalf("zh-CN Key Recorder modal missing %q; texts=%v", wantRec, tt.Texts())
		}
	}
	for _, forbidEn := range []string{"Edit Shortcut ·", "Listening for keys…", "Save to keymap.toml"} {
		if kmTestHasTextContaining(tt, forbidEn) {
			t.Fatalf("zh-CN Key Recorder modal leaked untranslated English copy %q; texts=%v", forbidEn, tt.Texts())
		}
	}

	tt.Key(0, ui.KeyEscape)
	if app.keymapEditOpen {
		t.Fatal("expected Esc to close zh-CN Key Recorder modal")
	}
	tt.Key(0, ui.KeyEscape)
	if app.IsSettingsOpen() {
		t.Fatal("expected second Esc to close Settings in zh-CN")
	}

	// Verify completion.* actions are present in the Keymap Catalog with zero conflicts
	// and localized Completion context scope in zh-CN.
	cat := app.buildKeymapCatalog(app.currentTheme())
	found := map[string]bool{}
	for _, row := range cat.Rows {
		if strings.HasPrefix(row.ActionID, "completion.") {
			found[row.ActionID] = true
			if row.HasConflict {
				t.Fatalf("default completion binding %+v unexpectedly flagged conflict (%s)", row.Binding, row.ConflictNames)
			}
			if !strings.Contains(row.Scope, "补全") {
				t.Fatalf("expected zh-CN Completion scope on %s, got %q", row.ActionID, row.Scope)
			}
		}
	}
	for _, wantID := range []string{
		vim.ActionCompletionNext,
		vim.ActionCompletionPrev,
		vim.ActionCompletionAccept,
		vim.ActionCompletionDismiss,
	} {
		if !found[wantID] {
			t.Fatalf("expected %q present in Keymap Catalog", wantID)
		}
	}
}
