package gui

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/egoist/mygo"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/config"
	"github.com/xinghe98/skein/internal/plugin"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

// DiagnosticItem unifies configuration diagnostics emitted by internal/config,
// internal/vim, internal/plugin, and themes/*.toml for the P1-3 Non-Modal Diagnostic Banner.
type DiagnosticItem struct {
	File    string
	Line    int
	Column  int
	Code    string
	Message string
}

type appConfigProvider struct {
	app *App
}

func (p appConfigProvider) Current() *config.Snapshot {
	if p.app == nil || p.app.configMgr == nil {
		return nil
	}
	return p.app.configMgr.Current()
}

// ReloadConfigs reloads ~/.skein/{config,keymap,hooks}.toml, themes/*.toml, and
// Lua plugins (init.lua + plugins/**/*.lua), preserving previous valid snapshots
// on failure and updating Diagnostics.
func (app *App) ReloadConfigs() {
	app.configWriteMu.Lock()
	defer app.configWriteMu.Unlock()
	app.reloadConfigsLocked()
}

func (app *App) reloadConfigsLocked() {
	var allDiags []DiagnosticItem

	// 1. Reload config.toml via config.Manager (retains last known-good Snapshot on error).
	if app.configMgr == nil && strings.TrimSpace(app.homeDir) != "" {
		if mgr, _, _ := config.NewManager(app.homeDir); mgr != nil {
			app.configMgr = mgr
		}
	}
	if app.configMgr != nil {
		snap, diags, _ := app.configMgr.Reload()
		for _, d := range diags {
			allDiags = append(allDiags, DiagnosticItem{
				File:    d.File,
				Line:    max(1, d.Line),
				Column:  max(1, d.Column),
				Code:    d.Code,
				Message: d.Message,
			})
		}
		if snap != nil {
			if app.homeDir == "" && snap.HomeDir != "" {
				app.homeDir = snap.HomeDir
			}
			app.applyAppConfig(snap.Config)
		}
	}

	homeDir := strings.TrimSpace(app.homeDir)

	// 2. Load themes/*.toml (preserving built-in themes + last known-good custom themes if errors occur).
	if homeDir != "" {
		themesDir := filepath.Join(homeDir, "themes")
		customThemes, themeDiags := LoadCustomThemes(themesDir)
		allDiags = append(allDiags, themeDiags...)
		if len(themeDiags) == 0 {
			app.setThemeCatalog(append(BuiltinThemes(), customThemes...))
		} else if len(customThemes) > 0 {
			// Retain valid themes even if another theme file failed.
			app.setThemeCatalog(append(BuiltinThemes(), customThemes...))
		}
		if app.pendingThemeName != "" {
			app.selectThemeByName(app.pendingThemeName)
		}
	}

	// 3. Reload keymap.toml & hooks.toml with atomic rollback inside vim.Engine.
	if homeDir != "" {
		keymapPath := filepath.Join(homeDir, "keymap.toml")
		hooksPath := filepath.Join(homeDir, "hooks.toml")
		keymapBytes, kmDiag := readOptionalTOML(keymapPath)
		hooksBytes, hkDiag := readOptionalTOML(hooksPath)
		if kmDiag != nil {
			allDiags = append(allDiags, *kmDiag)
		}
		if hkDiag != nil {
			allDiags = append(allDiags, *hkDiag)
		}
		if kmDiag == nil && hkDiag == nil {
			vimDiags, _ := app.vim.LoadTOMLNamed(keymapPath, keymapBytes, hooksPath, hooksBytes)
			for _, d := range vimDiags {
				allDiags = append(allDiags, DiagnosticItem{
					File:    d.File,
					Line:    max(1, d.Line),
					Column:  max(1, d.Column),
					Code:    d.Code,
					Message: d.Message,
				})
			}
			if len(vimDiags) == 0 {
				// Valid TOML committed atomically into Layer 4 (SourceTOML).
			}
		}
	}

	// Inject desktop default shortcuts in Layer 3 (SourceApp) strictly below keymap.toml (Layer 4).
	app.ensureDefaultShortcuts()

	// 4. Reload embedded ported plugins (plugins/flash, plugins/which-key -> Layer 2)
	// and user Lua scripts (~/.skein/init.lua & ~/.skein/plugins/** -> Layer 5).
	if app.pluginMgr == nil {
		app.pluginMgr = plugin.NewManager(plugin.Options{
			HomeDir:              homeDir,
			DisableDiskDiscovery: homeDir == "",
			Engine:               app.vim,
			ConfigProvider:       appConfigProvider{app: app},
			FlashRuntime:         app.flashRuntime,
			WhichKeyRuntime:      app.whichKeyRuntime,
			DisabledPlugins:      app.currentDisabledPlugins,
			WorkspaceSnapshot:    app.luaWorkspaceSnapshot,
			OnNotify:             app.onLuaNotify,
		})
	}
	luaDiags, _ := app.pluginMgr.Reload()
	for _, d := range luaDiags {
		allDiags = append(allDiags, DiagnosticItem{
			File:    d.File,
			Line:    max(1, d.Line),
			Column:  max(1, d.Column),
			Code:    d.Code,
			Message: d.Message,
		})
	}

	// Re-apply configured theme after custom themes + keymap load.
	if app.pendingThemeName != "" {
		app.selectThemeByName(app.pendingThemeName)
	}

	prevSig := diagnosticSignature(app.diagnostics)
	nextSig := diagnosticSignature(allDiags)
	app.diagnostics = allDiags
	if !app.hasConfigTOMLDiagnostic() {
		app.configSaveNotice = ""
	}
	if len(allDiags) > 0 && prevSig != nextSig {
		app.diagDismissed = false
		app.diagIdx = 0
	}
	if len(allDiags) == 0 {
		app.diagDismissed = false
		app.diagIdx = 0
	} else if app.diagIdx >= len(allDiags) {
		app.diagIdx = len(allDiags) - 1
	}

	if win := app.window(); win != nil {
		spec := app.currentTheme()
		if spec.Dark {
			mygo.Theme.SetSource(mygo.ThemeDark)
		} else {
			mygo.Theme.SetSource(mygo.ThemeLight)
		}
		syncNativeWindowChrome(win, spec, win.IsFocused())
		win.SetTitle(app.msgs().AppTitle())
	}
	app.notifyAll()
}

func readOptionalTOML(path string) ([]byte, *DiagnosticItem) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			// Empty slice clears deleted custom rules cleanly inside LoadTOMLNamed.
			return []byte(""), nil
		}
		return nil, &DiagnosticItem{
			File:    path,
			Line:    1,
			Column:  1,
			Code:    "ERR_CONFIG_IO",
			Message: err.Error(),
		}
	}
	return data, nil
}

func (app *App) applyAppConfig(cfg config.AppConfig) {
	if cfg.Layout.SidebarWidth > 0 {
		w := clampFloat32(float32(cfg.Layout.SidebarWidth), 200, 380)
		app.preferredSidebarWidth = w
		app.sidebarWidth = w
		if app.sidebarWidthSig != nil {
			app.sidebarWidthSig.Set(w)
		}
	}
	if cfg.Layout.RightPanelWidth > 0 {
		w := clampFloat32(float32(cfg.Layout.RightPanelWidth), 300, 680)
		app.preferredRightPanelWidth = w
		app.rightPanelWidth = w
		if app.rightPanelWidthSig != nil {
			app.rightPanelWidthSig.Set(w)
		}
	}
	if cfg.Layout.TerminalHeight > 0 {
		app.terminalHeight.Set(clampFloat32(float32(cfg.Layout.TerminalHeight), 120, 440))
	}
	switch cfg.Layout.Statusbar {
	case "minimal", "lualine", "hidden":
		app.statusbarStyle = cfg.Layout.Statusbar
	default:
		app.statusbarStyle = "minimal"
	}
	app.showTabline = cfg.Layout.ShowTabline
	app.insetCards = cfg.Layout.InsetCards
	app.wideReading = cfg.Layout.WideReading
	sidebarChanged := false
	if client.IsValidSidebarGroupMode(cfg.Layout.SidebarView) {
		nextView := string(client.NormalizeSidebarGroupMode(cfg.Layout.SidebarView))
		if app.sidebarView != nextView {
			app.sidebarView = nextView
			sidebarChanged = true
		}
	} else if !client.IsValidSidebarGroupMode(app.sidebarView) {
		app.sidebarView = string(client.SidebarGroupProjects)
		sidebarChanged = true
	}
	if client.IsValidSidebarSortOrder(cfg.Layout.SidebarSort) {
		nextSort := string(client.NormalizeSidebarSortOrder(cfg.Layout.SidebarSort))
		if app.sidebarSort != nextSort {
			app.sidebarSort = nextSort
			sidebarChanged = true
		}
	} else if !client.IsValidSidebarSortOrder(app.sidebarSort) {
		app.sidebarSort = string(client.SidebarSortUpdated)
		sidebarChanged = true
	}
	if sidebarChanged {
		app.rebuildFlatThreads()
	}
	switch cfg.Layout.DiffOrder {
	case DiffOrderSmart, DiffOrderAlpha:
		app.diffOrderMode = cfg.Layout.DiffOrder
	default:
		app.diffOrderMode = DiffOrderSmart
	}

	app.soundConfig = SoundConfig{
		Enabled:     cfg.Notifications.SoundEnabled,
		OnDone:      cfg.Notifications.SoundOnDone,
		OnInput:     cfg.Notifications.SoundOnInput,
		OnAttention: cfg.Notifications.SoundOnAttention,
	}
	if app.sound != nil {
		app.sound.SetConfig(app.soundConfig)
	}
	app.desktopNotifyConfig = DesktopNotifyConfigFromAppConfig(cfg.Notifications)
	if app.desktopNotifier != nil {
		app.desktopNotifier.SetConfig(app.desktopNotifyConfig)
	}
	app.doneInSightQuiet = cfg.Notifications.DoneInSightQuiet
	app.escalationEnabled = cfg.Notifications.EscalationEnabled
	app.chattyMutePrompt = cfg.Notifications.ChattyMutePrompt

	switch cfg.Approval.Mode {
	case "boundary", "ask_all":
		app.approvalMode = cfg.Approval.Mode
	default:
		app.approvalMode = "boundary"
	}
	app.autoApproveWorkspaceWrites = cfg.Approval.AutoApproveWorkspaceWrites
	app.autoApproveSafeOfficeCommands = cfg.Approval.AutoApproveSafeOfficeCommands
	app.backupBeforeOfficeOverwrite = cfg.Approval.BackupBeforeOfficeOverwrite
	app.autoSummonPeek = cfg.Approval.AutoSummonPeek

	if pol := protocol.PeerPolicyMode(strings.TrimSpace(cfg.Peer.Policy)); pol.Valid() {
		app.peerPolicyMode = pol
	} else {
		app.peerPolicyMode = protocol.PeerPolicyAutoCollaborate
	}
	if amb := protocol.PeerAmbientMode(strings.TrimSpace(cfg.Peer.Ambient)); amb.Valid() {
		app.peerAmbientMode = amb
	} else {
		app.peerAmbientMode = protocol.PeerAmbientDelta
	}
	app.peerSteerOnConflict = cfg.Peer.SteerOnConflict

	switch cfg.Language {
	case "zh-CN", "en-US":
		app.localeOverride = cfg.Language
		if app.window() != nil {
			mygo.App.SetLocale(cfg.Language)
		}
	case "auto", "":
		if !app.localePinnedByUser {
			app.localeOverride = ""
			if app.window() != nil {
				mygo.App.SetLocale("")
			}
		}
	}

	if strings.TrimSpace(cfg.Theme) != "" {
		app.pendingThemeName = strings.TrimSpace(cfg.Theme)
		app.selectThemeByName(app.pendingThemeName)
	}

	switch cfg.Preset {
	case string(vim.PresetQwertyHJKL):
		app.vim.SetPreset(vim.PresetQwertyHJKL)
	case string(vim.PresetColemakNEUI):
		app.vim.SetPreset(vim.PresetColemakNEUI)
	}

	switch cfg.MatchMode {
	case string(vim.MatchLogical):
		app.vim.SetMatchMode(vim.MatchLogical)
	case string(vim.MatchPhysical):
		app.vim.SetMatchMode(vim.MatchPhysical)
	}

	switch cfg.SubmitFocus {
	case "composer":
		app.submitFocus = "composer"
	case "timeline", "":
		app.submitFocus = "timeline"
	}

	if cfg.IMEMode == "off_on_normal" || cfg.IMEMode == "remember" || cfg.IMEMode == "always_off" {
		prev := app.imeMode
		app.imeMode = cfg.IMEMode
		if app.vim != nil {
			app.vim.SetDefaultSessionIME(cfg.IMEMode != "always_off")
			if cfg.IMEMode == "always_off" {
				if targetID := app.vim.ActiveTarget(); targetID != "" {
					app.vim.SetSessionIME(targetID, false)
				}
				for _, th := range app.flatThreads {
					app.vim.SetSessionIME(th.ID, false)
				}
			} else if prev == "always_off" && cfg.IMEMode == "remember" {
				for _, th := range app.flatThreads {
					app.vim.SetSessionIME(th.ID, true)
				}
			}
		}
	}

	if strings.TrimSpace(cfg.Editor) != "" {
		app.editorCmd = strings.TrimSpace(cfg.Editor)
		ensureString(&app.editorCmdDraft).Set(app.editorCmd)
	}

	dh := strings.TrimSpace(cfg.DefaultHarness)
	if dh == "" || app.isKnownStructuredHarness(protocol.HarnessKind(dh)) {
		app.defaultHarness = dh
	}
	app.defaultModel = strings.TrimSpace(cfg.DefaultModel)
	app.defaultEffort = strings.ToLower(strings.TrimSpace(cfg.DefaultEffort))
	app.loadStarredModels(cfg.StarredModels)

	em := normalizeEnvMode(cfg.DefaultEnvMode)
	app.defaultEnvMode = em
	app.envMode = em

	app.disabledPlugins = append([]string(nil), cfg.Plugins.Disabled...)

	if app.vimEnabled != cfg.VimMode {
		app.applyVimMode(cfg.VimMode)
	}
}

func (app *App) setThemeCatalog(list []ThemeSpec) {
	if len(list) == 0 {
		return
	}
	prevName := ""
	if app.themeIdx >= 0 && app.themeIdx < len(app.themes) {
		prevName = app.themes[app.themeIdx].Name
	}
	app.themes = list
	app.renderThemes = prepareRenderThemeCatalog(list)
	if prevName != "" {
		app.selectThemeByName(prevName)
	}
	if app.themeIdx >= len(app.themes) {
		app.themeIdx = defaultBuiltinThemeIndex(app.themes)
	}
}

func (app *App) selectThemeByName(name string) bool {
	target := strings.TrimSpace(name)
	if target == "" {
		return false
	}
	for i, th := range app.themes {
		if strings.EqualFold(th.Name, target) {
			app.themeIdx = i
			return true
		}
	}
	return false
}

// Diagnostics returns currently active configuration/theme/keymap diagnostics.
func (app *App) Diagnostics() []DiagnosticItem {
	if len(app.diagnostics) == 0 {
		return nil
	}
	out := make([]DiagnosticItem, len(app.diagnostics))
	copy(out, app.diagnostics)
	return out
}

// DismissDiagnostics hides the non-modal diagnostic banner until diagnostics change.
func (app *App) DismissDiagnostics() {
	app.diagDismissed = true
	app.notifyShell()
	app.notifySettings()
}

// EditorDisplayName returns a short human-readable editor name for buttons.
func (app *App) EditorDisplayName() string {
	fields := splitCommandFields(app.editorCmd)
	if len(fields) == 0 {
		return "nvim"
	}
	base := filepath.Base(fields[0])
	base = strings.TrimSuffix(base, filepath.Ext(base))
	if base == "" {
		return "nvim"
	}
	return base
}

// OpenInEditor spawns the configured editor command for file at 1-based line.
// When file is empty, it targets the active diff file or active worktree/project directory
// and never falls back to config.toml.
func (app *App) OpenInEditor(file string, line int) error {
	targetFile := strings.TrimSpace(file)
	if targetFile == "" {
		if app.activeProjectIsGit() && len(app.diffFiles) > 0 && app.activeFileIdx < len(app.diffFiles) {
			targetFile = app.diffFiles[app.activeFileIdx].Path
		} else if th := app.activeThread(); th != nil && strings.TrimSpace(th.WorktreePath) != "" {
			targetFile = strings.TrimSpace(th.WorktreePath)
		} else if th := app.activeThread(); th != nil {
			for _, pg := range app.projects {
				if pg.ID == th.ProjectID && strings.TrimSpace(pg.RootPath) != "" {
					targetFile = strings.TrimSpace(pg.RootPath)
					break
				}
			}
		} else if pg := app.activeProject(); pg != nil && strings.TrimSpace(pg.RootPath) != "" {
			targetFile = strings.TrimSpace(pg.RootPath)
		}
	}
	if targetFile == "" {
		return nil
	}
	if !filepath.IsAbs(targetFile) {
		if th := app.activeThread(); th != nil && strings.TrimSpace(th.WorktreePath) != "" {
			targetFile = filepath.Join(th.WorktreePath, targetFile)
		}
	}
	bin, args := BuildEditorCommand(app.editorCmd, targetFile, max(1, line))
	if bin == "" {
		return nil
	}
	if app.editorLauncher != nil {
		return app.editorLauncher(bin, args)
	}
	cmd := exec.Command(bin, args...)
	return cmd.Start()
}

// BuildEditorCommand expands an editor command template (supporting {file} and {line})
// into executable binary and argument slice.
func BuildEditorCommand(template, file string, line int) (string, []string) {
	fields := splitCommandFields(template)
	if len(fields) == 0 {
		fields = []string{"nvim"}
	}
	lineStr := strconv.Itoa(max(1, line))
	hasFilePlaceholder := false
	hasLinePlaceholder := false
	expanded := make([]string, 0, len(fields)+2)
	for _, part := range fields {
		if strings.Contains(part, "{file}") {
			hasFilePlaceholder = true
			part = strings.ReplaceAll(part, "{file}", file)
		}
		if strings.Contains(part, "{line}") {
			hasLinePlaceholder = true
			part = strings.ReplaceAll(part, "{line}", lineStr)
		}
		expanded = append(expanded, part)
	}

	bin := expanded[0]
	args := expanded[1:]
	base := strings.ToLower(strings.TrimSuffix(filepath.Base(bin), filepath.Ext(bin)))

	if !hasLinePlaceholder && line > 0 {
		switch base {
		case "nvim", "vim", "vi", "hx", "nano":
			args = append(args, "+"+lineStr)
		case "code", "code-insiders", "codium", "cursor":
			if !hasFilePlaceholder {
				args = append(args, "--goto", fmt.Sprintf("%s:%s", file, lineStr))
				hasFilePlaceholder = true
			}
		case "zed":
			if !hasFilePlaceholder && file != "" {
				args = append(args, fmt.Sprintf("%s:%s", file, lineStr))
				hasFilePlaceholder = true
			}
		}
	}
	if !hasFilePlaceholder && file != "" {
		args = append(args, file)
	}
	return bin, args
}

func splitCommandFields(cmd string) []string {
	var out []string
	var cur strings.Builder
	var quote rune
	escaped := false

	for _, r := range strings.TrimSpace(cmd) {
		if escaped {
			cur.WriteRune(r)
			escaped = false
			continue
		}
		if r == '\\' && quote != '\'' {
			escaped = true
			continue
		}
		if quote != 0 {
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
			continue
		}
		switch r {
		case '"', '\'':
			quote = r
		case ' ', '\t', '\r', '\n':
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(r)
		}
	}
	if escaped {
		cur.WriteByte('\\')
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

func diagnosticSignature(diags []DiagnosticItem) string {
	if len(diags) == 0 {
		return ""
	}
	var b strings.Builder
	for _, d := range diags {
		fmt.Fprintf(&b, "%s:%d:%d:%s:%s|", d.File, d.Line, d.Column, d.Code, d.Message)
	}
	return b.String()
}

func clampFloat32(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// -----------------------------------------------------------------------------
// Desktop Default Shortcuts (Layer 3: SourceApp, below keymap.toml Layer 4)
// -----------------------------------------------------------------------------

// ensureDefaultShortcuts registers desktop default shortcuts in Layer 3 (SourceApp)
// via Engine.SetAppBindings so any user override or unbind in keymap.toml (Layer 4)
// takes precedence automatically.
func (app *App) ensureDefaultShortcuts() {
	if app.vim == nil {
		return
	}
	app.vim.SetAppBindings([]vim.BindingRule{
		{Mode: vim.ModeNormal, Context: vim.CtxGlobal, Sequence: "<Cmd-,>", ActionID: actionSettingsOpen, Description: "Open Settings"},
		{Mode: vim.ModeInsert, Context: vim.CtxGlobal, Sequence: "<Cmd-,>", ActionID: actionSettingsOpen, Description: "Open Settings"},
		{Mode: vim.ModeOverlay, Context: vim.CtxGlobal, Sequence: "<Cmd-,>", ActionID: actionSettingsOpen, Description: "Toggle Settings"},
		{Mode: vim.ModeNormal, Context: vim.CtxGlobal, Sequence: "<Cmd-o>", ActionID: actionProjectOpenModal, Description: "Open Project"},
		{Mode: vim.ModeInsert, Context: vim.CtxGlobal, Sequence: "<Cmd-o>", ActionID: actionProjectOpenModal, Description: "Open Project"},
		{Mode: vim.ModeNormal, Context: vim.CtxGlobal, Sequence: "<Cmd-S-k>", ActionID: vim.ActionShortcutsOpen, Description: "Open Keyboard Shortcuts"},
		{Mode: vim.ModeInsert, Context: vim.CtxGlobal, Sequence: "<Cmd-S-k>", ActionID: vim.ActionShortcutsOpen, Description: "Open Keyboard Shortcuts"},
	})
}

func (app *App) currentDisabledPlugins() []string {
	if len(app.disabledPlugins) == 0 {
		return nil
	}
	out := make([]string, len(app.disabledPlugins))
	copy(out, app.disabledPlugins)
	return out
}

func (app *App) setPluginEnabledPreference(pluginID string, enabled bool) {
	id := strings.ToLower(strings.TrimSpace(pluginID))
	if id == "" {
		return
	}
	next := make([]string, 0, len(app.disabledPlugins)+1)
	seen := false
	for _, existing := range app.disabledPlugins {
		norm := strings.ToLower(strings.TrimSpace(existing))
		if norm == "" {
			continue
		}
		if norm == id {
			seen = true
			if !enabled {
				next = append(next, norm)
			}
			continue
		}
		next = append(next, norm)
	}
	if !enabled && !seen {
		next = append(next, id)
	}
	app.disabledPlugins = next

	quoted := make([]string, len(next))
	for i, item := range next {
		quoted[i] = strconv.Quote(item)
	}
	app.persistConfigUpdates([]configFieldUpdate{
		{Section: "plugins", Key: "disabled", Value: "[" + strings.Join(quoted, ", ") + "]"},
	})
	app.ReloadConfigs()
}

// -----------------------------------------------------------------------------
// MF-1: Line-Level Non-Clobber config.toml Persistence + Broken-TOML Guard
// -----------------------------------------------------------------------------

type configFieldUpdate struct {
	Section string
	Key     string
	Value   string // Pre-formatted TOML literal (e.g. `"zh-CN"`, `true`, `248`)
}

func (app *App) hasConfigTOMLDiagnostic() bool {
	for _, d := range app.diagnostics {
		if strings.EqualFold(filepath.Base(d.File), config.ConfigFileName) {
			return true
		}
	}
	return false
}

func (app *App) setLanguagePreference(lang string) {
	switch lang {
	case "en-US", "zh-CN":
		app.setLocale(lang)
	case "auto":
		app.localeOverride = ""
		app.localePinnedByUser = false
		if win := app.window(); win != nil {
			mygo.App.SetLocale("")
			win.SetTitle(app.msgs().AppTitle())
		}
	default:
		return
	}
	app.persistConfigUpdates([]configFieldUpdate{
		{Section: "", Key: "language", Value: strconv.Quote(lang)},
	})
	app.notifyAll()
}

func (app *App) setThemePreference(name string) {
	if !app.selectThemeByName(name) {
		return
	}
	app.pendingThemeName = app.currentTheme().Name
	if win := app.window(); win != nil {
		spec := app.currentTheme()
		if spec.Dark {
			mygo.Theme.SetSource(mygo.ThemeDark)
		} else {
			mygo.Theme.SetSource(mygo.ThemeLight)
		}
		syncNativeWindowChrome(win, spec, win.IsFocused())
	}
	app.persistConfigUpdates([]configFieldUpdate{
		{Section: "", Key: "theme", Value: strconv.Quote(app.currentTheme().Name)},
	})
	app.notifyTheme()
	app.notifySettings()
}

func (app *App) setVimModePreference(enabled bool) {
	app.applyVimMode(enabled)
	app.persistConfigUpdates([]configFieldUpdate{
		{Section: "", Key: "vim_mode", Value: strconv.FormatBool(enabled)},
	})
	app.notifyAll()
}

func (app *App) setPresetPreference(preset vim.Preset) {
	if !vim.IsValidPreset(preset) {
		return
	}
	app.vim.SetPreset(preset)
	app.persistConfigUpdates([]configFieldUpdate{
		{Section: "", Key: "preset", Value: strconv.Quote(string(preset))},
	})
	app.patchKeymapTopFieldIfPresent("preset", strconv.Quote(string(preset)))
	app.notifyVim()
	app.notifySettings()
}

func (app *App) setMatchModePreference(mode vim.MatchMode) {
	if !vim.IsValidMatchMode(mode) {
		return
	}
	app.vim.SetMatchMode(mode)
	app.persistConfigUpdates([]configFieldUpdate{
		{Section: "", Key: "match_mode", Value: strconv.Quote(string(mode))},
	})
	app.patchKeymapTopFieldIfPresent("match_mode", strconv.Quote(string(mode)))
	app.notifyVim()
	app.notifySettings()
}

func (app *App) setSubmitFocusPreference(focus string) {
	if focus != "timeline" && focus != "composer" {
		return
	}
	app.submitFocus = focus
	app.persistConfigUpdates([]configFieldUpdate{
		{Section: "", Key: "submit_focus", Value: strconv.Quote(focus)},
	})
	app.notifySettings()
}

func (app *App) patchKeymapTopFieldIfPresent(key, quotedVal string) {
	homeDir := strings.TrimSpace(app.homeDir)
	if homeDir == "" {
		return
	}
	kmPath := filepath.Join(homeDir, "keymap.toml")
	rawBytes, err := os.ReadFile(kmPath)
	if err != nil || len(rawBytes) == 0 {
		return
	}
	var rawMap map[string]any
	if _, decErr := toml.Decode(string(rawBytes), &rawMap); decErr != nil {
		return
	}
	if _, exists := rawMap[key]; !exists {
		return
	}
	patched := patchTOMLConfigInPlace(string(rawBytes), []configFieldUpdate{
		{Section: "", Key: key, Value: quotedVal},
	})
	_ = writeFileAtomically(homeDir, kmPath, []byte(patched))
}

// ensureConfigFileTemplate writes a helpful commented starter template if fname
// does not yet exist under homeDir, returning the resolved absolute path.
func (app *App) ensureConfigFileTemplate(fname string) string {
	homeDir := strings.TrimSpace(app.homeDir)
	if homeDir == "" {
		return fname
	}
	dst := filepath.Join(homeDir, fname)
	if _, err := os.Stat(dst); err == nil {
		return dst
	} else if !errors.Is(err, os.ErrNotExist) {
		return dst
	}
	var tpl string
	switch fname {
	case "config.toml":
		tpl = config.DefaultConfigTOML()
	case "keymap.toml":
		tpl = config.DefaultKeymapTOML()
	case "hooks.toml":
		tpl = config.DefaultHooksTOML()
	case "init.lua":
		tpl = "-- ~/.skein/init.lua — Sandboxed Neovim-style Lua customization\n-- Example:\n-- skein.keymap.set(\"i\", \"jk\", \"<Esc>\", { context = \"composer\", desc = \"Exit insert\" })\n"
	}
	if tpl != "" {
		_ = writeFileAtomically(homeDir, dst, []byte(tpl))
	}
	return dst
}

func (app *App) luaWorkspaceSnapshot() map[string]any {
	out := map[string]any{
		"mode":         string(app.vim.Mode()),
		"context":      string(app.vim.Context()),
		"vim_mode":     app.vimEnabled,
		"preset":       string(app.vim.Preset()),
		"submit_focus": app.submitFocus,
		"has_draft":    strings.TrimSpace(app.composerDraft) != "",
	}
	if th := app.activeThread(); th != nil {
		out["session_id"] = th.ID
		out["project_id"] = th.ProjectID
		out["project_name"] = th.ProjectName
		if app.threadIsGit(th) {
			out["branch"] = th.BranchName
		} else {
			out["branch"] = ""
		}
		out["harness"] = string(th.Harness)
	}
	return out
}

func (app *App) onLuaNotify(level, message string) {
	msg := strings.TrimSpace(message)
	if msg == "" {
		return
	}
	tone := ToastToneInfo
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "error", "err", "fatal":
		tone = ToastToneDanger
	case "warn", "warning":
		tone = ToastToneWarning
		msg = "⚠ " + msg
	case "success", "ok":
		tone = ToastToneSuccess
	case "neutral":
		tone = ToastToneNeutral
	}
	if app.window() != nil && !app.headless {
		app.postUI(func() {
			app.showToastSpec(ToastSpec{Title: msg, Tone: tone})
		})
		return
	}
	app.showToastSpec(ToastSpec{Title: msg, Tone: tone})
}

func (app *App) setIMEModePreference(mode string) {
	if mode != "remember" && mode != "off_on_normal" && mode != "always_off" {
		return
	}
	prev := app.imeMode
	app.imeMode = mode
	if app.vim != nil {
		app.vim.SetDefaultSessionIME(mode != "always_off")
		if mode == "always_off" {
			if targetID := app.vim.ActiveTarget(); targetID != "" {
				app.vim.SetSessionIME(targetID, false)
			}
			for _, th := range app.flatThreads {
				app.vim.SetSessionIME(th.ID, false)
			}
		} else if prev == "always_off" && mode == "remember" {
			for _, th := range app.flatThreads {
				app.vim.SetSessionIME(th.ID, true)
			}
		}
	}
	app.persistConfigUpdates([]configFieldUpdate{
		{Section: "", Key: "ime_mode", Value: strconv.Quote(mode)},
	})
	app.notifyVim()
	app.notifySettings()
}

func (app *App) setEditorPreference(cmd string) {
	trimmed := strings.TrimSpace(cmd)
	if trimmed == "" {
		return
	}
	app.editorCmd = trimmed
	app.editorCmdDraft.Set(trimmed)
	app.persistConfigUpdates([]configFieldUpdate{
		{Section: "", Key: "editor", Value: strconv.Quote(trimmed)},
	})
	app.notifySettings()
	app.notifyTimeline()
}

func (app *App) setDefaultHarnessPreference(harness string) {
	trimmed := strings.TrimSpace(harness)
	if trimmed != "" && !app.isKnownStructuredHarness(protocol.HarnessKind(trimmed)) {
		return
	}
	app.defaultHarness = trimmed
	app.preferredHarness = protocol.HarnessKind(trimmed)
	app.persistConfigUpdates([]configFieldUpdate{
		{Section: "", Key: "default_harness", Value: strconv.Quote(trimmed)},
	})
	app.notifySettings()
	app.notifyComposer()
}

func (app *App) setDefaultModelPreference(harness protocol.HarnessKind, modelID, effort string) {
	updates := make([]configFieldUpdate, 0, 3)
	if app.isKnownStructuredHarness(harness) {
		app.defaultHarness = string(harness)
		app.preferredHarness = harness
		updates = append(updates, configFieldUpdate{Section: "", Key: "default_harness", Value: strconv.Quote(string(harness))})
	}
	if mID := strings.TrimSpace(modelID); mID != "" {
		app.defaultModel = mID
		updates = append(updates, configFieldUpdate{Section: "", Key: "default_model", Value: strconv.Quote(mID)})
	}
	if ef := strings.ToLower(strings.TrimSpace(effort)); ef != "" {
		app.defaultEffort = ef
		updates = append(updates, configFieldUpdate{Section: "", Key: "default_effort", Value: strconv.Quote(ef)})
	}
	if len(updates) > 0 {
		app.persistConfigUpdates(updates)
	}
	app.notifySettings()
	app.notifyComposer()
}

func (app *App) setDefaultEffortPreference(effort string) {
	ef := strings.ToLower(strings.TrimSpace(effort))
	app.defaultEffort = ef
	app.persistConfigUpdates([]configFieldUpdate{
		{Section: "", Key: "default_effort", Value: strconv.Quote(ef)},
	})
	app.notifySettings()
	app.notifyComposer()
}

func canonicalStarredModelKey(harness protocol.HarnessKind, modelID string) string {
	h := strings.ToLower(strings.TrimSpace(string(harness)))
	m := strings.TrimSpace(modelID)
	if h == "" || m == "" {
		return ""
	}
	return h + ":" + m
}

func (app *App) loadStarredModels(items []string) {
	app.starredModels = make(map[string]bool, len(items))
	app.starredOrder = make([]string, 0, len(items))
	for _, raw := range items {
		k := strings.TrimSpace(raw)
		if k == "" {
			continue
		}
		if h, m, ok := strings.Cut(k, ":"); ok {
			k = canonicalStarredModelKey(protocol.HarnessKind(h), m)
		}
		if k == "" || app.starredModels[k] {
			continue
		}
		app.starredModels[k] = true
		app.starredOrder = append(app.starredOrder, k)
	}
}

func (app *App) isModelStarred(harness protocol.HarnessKind, modelID string) bool {
	if app.starredModels == nil {
		return false
	}
	return app.starredModels[canonicalStarredModelKey(harness, modelID)]
}

func (app *App) toggleStarredModel(harness protocol.HarnessKind, modelID string) bool {
	k := canonicalStarredModelKey(harness, modelID)
	if k == "" {
		return false
	}
	if app.starredModels == nil {
		app.starredModels = make(map[string]bool)
	}
	var starred bool
	if app.starredModels[k] {
		delete(app.starredModels, k)
		filtered := app.starredOrder[:0]
		for _, item := range app.starredOrder {
			if item != k {
				filtered = append(filtered, item)
			}
		}
		app.starredOrder = filtered
		starred = false
	} else {
		app.starredModels[k] = true
		app.starredOrder = append(app.starredOrder, k)
		starred = true
	}
	quoted := make([]string, len(app.starredOrder))
	for i, item := range app.starredOrder {
		quoted[i] = strconv.Quote(item)
	}
	app.persistConfigUpdates([]configFieldUpdate{
		{Section: "", Key: "starred_models", Value: "[" + strings.Join(quoted, ", ") + "]"},
	})
	app.notifyOverlay()
	app.notifyComposer()
	return starred
}

func (app *App) setDefaultEnvModePreference(mode string) {
	if mode != "local" && mode != "worktree" {
		return
	}
	app.defaultEnvMode = mode
	app.envMode = mode
	app.persistConfigUpdates([]configFieldUpdate{
		{Section: "", Key: "default_env_mode", Value: strconv.Quote(mode)},
	})
	app.notifySettings()
	app.notifyComposer()
}

func (app *App) setStatusbarPreference(style string) {
	if style != "minimal" && style != "lualine" && style != "hidden" {
		return
	}
	app.statusbarStyle = style
	app.persistConfigUpdates([]configFieldUpdate{
		{Section: "layout", Key: "statusbar", Value: strconv.Quote(style)},
	})
	app.notifyTheme()
	app.notifySettings()
}

func (app *App) setShowTablinePreference(show bool) {
	app.showTabline = show
	app.persistConfigUpdates([]configFieldUpdate{
		{Section: "layout", Key: "show_tabline", Value: strconv.FormatBool(show)},
	})
	app.notifyShell()
	app.notifySettings()
}

func (app *App) setInsetCardsPreference(enabled bool) {
	app.insetCards = enabled
	app.persistConfigUpdates([]configFieldUpdate{
		{Section: "layout", Key: "inset_cards", Value: strconv.FormatBool(enabled)},
	})
	app.notifyShell()
	app.notifyTheme()
	app.notifySidebar()
	app.notifySettings()
}

func (app *App) setWideReadingPreference(enabled bool) {
	app.wideReading = enabled
	app.persistConfigUpdates([]configFieldUpdate{
		{Section: "layout", Key: "wide_reading", Value: strconv.FormatBool(enabled)},
	})
	app.notifyTimeline()
	app.notifyShell()
	app.notifySettings()
}

func (app *App) setAutoApproveSafeOfficePreference(enabled bool) {
	app.autoApproveSafeOfficeCommands = enabled
	app.persistConfigUpdates([]configFieldUpdate{
		{Section: "approval", Key: "auto_approve_safe_office_commands", Value: strconv.FormatBool(enabled)},
	})
	app.notifySettings()
}

func (app *App) setBackupBeforeOfficeOverwritePreference(enabled bool) {
	app.backupBeforeOfficeOverwrite = enabled
	app.persistConfigUpdates([]configFieldUpdate{
		{Section: "approval", Key: "backup_before_office_overwrite", Value: strconv.FormatBool(enabled)},
	})
	app.notifySettings()
}

func (app *App) setSidebarViewPreference(view string) {
	if !client.IsValidSidebarGroupMode(view) {
		return
	}
	norm := string(client.NormalizeSidebarGroupMode(view))
	app.sidebarView = norm
	app.rebuildFlatThreads()
	app.persistConfigUpdates([]configFieldUpdate{
		{Section: "layout", Key: "sidebar_view", Value: strconv.Quote(norm)},
	})
	app.notifySidebar()
	app.notifySettings()
}

func (app *App) setSidebarSortPreference(sortOrder string) {
	if !client.IsValidSidebarSortOrder(sortOrder) {
		return
	}
	norm := string(client.NormalizeSidebarSortOrder(sortOrder))
	app.sidebarSort = norm
	app.rebuildFlatThreads()
	app.persistConfigUpdates([]configFieldUpdate{
		{Section: "layout", Key: "sidebar_sort", Value: strconv.Quote(norm)},
	})
	app.notifySidebar()
	app.notifySettings()
}

func (app *App) setDiffOrderPreference(mode string) {
	if mode != DiffOrderSmart && mode != DiffOrderAlpha {
		return
	}
	app.diffOrderMode = mode
	app.persistConfigUpdates([]configFieldUpdate{
		{Section: "layout", Key: "diff_order", Value: strconv.Quote(mode)},
	})
	app.notifyDiff()
	app.notifySettings()
}

func (app *App) setSoundEnabledPreference(enabled bool) {
	app.soundConfig.Enabled = enabled
	if app.sound != nil {
		app.sound.SetConfig(app.soundConfig)
	}
	app.persistConfigUpdates([]configFieldUpdate{
		{Section: "notifications", Key: "sound_enabled", Value: strconv.FormatBool(enabled)},
	})
	app.notifySettings()
}

func (app *App) setDesktopNotifyEnabledPreference(enabled bool) {
	app.desktopNotifyConfig.Enabled = enabled
	if app.desktopNotifier != nil {
		app.desktopNotifier.SetConfig(app.desktopNotifyConfig)
	}
	app.persistConfigUpdates([]configFieldUpdate{
		{Section: "notifications", Key: "desktop_enabled", Value: strconv.FormatBool(enabled)},
	})
	app.notifySettings()
}

func (app *App) setNotifyOnApprovalPreference(enabled bool) {
	app.desktopNotifyConfig.OnApproval = enabled
	if app.desktopNotifier != nil {
		app.desktopNotifier.SetConfig(app.desktopNotifyConfig)
	}
	app.persistConfigUpdates([]configFieldUpdate{
		{Section: "notifications", Key: "notify_on_approval", Value: strconv.FormatBool(enabled)},
	})
	app.notifySettings()
}

func (app *App) setNotifyOnInputPreference(enabled bool) {
	app.desktopNotifyConfig.OnInput = enabled
	if app.desktopNotifier != nil {
		app.desktopNotifier.SetConfig(app.desktopNotifyConfig)
	}
	app.persistConfigUpdates([]configFieldUpdate{
		{Section: "notifications", Key: "notify_on_input", Value: strconv.FormatBool(enabled)},
	})
	app.notifySettings()
}

func (app *App) setNotifyOnDonePreference(enabled bool) {
	app.desktopNotifyConfig.OnDone = enabled
	if app.desktopNotifier != nil {
		app.desktopNotifier.SetConfig(app.desktopNotifyConfig)
	}
	app.persistConfigUpdates([]configFieldUpdate{
		{Section: "notifications", Key: "notify_on_done", Value: strconv.FormatBool(enabled)},
	})
	app.notifySettings()
}

func (app *App) setNotifyOnErrorPreference(enabled bool) {
	app.desktopNotifyConfig.OnError = enabled
	if app.desktopNotifier != nil {
		app.desktopNotifier.SetConfig(app.desktopNotifyConfig)
	}
	app.persistConfigUpdates([]configFieldUpdate{
		{Section: "notifications", Key: "notify_on_error", Value: strconv.FormatBool(enabled)},
	})
	app.notifySettings()
}

func (app *App) setNotifyOnPeerAlertPreference(enabled bool) {
	app.desktopNotifyConfig.OnPeerAlert = enabled
	if app.desktopNotifier != nil {
		app.desktopNotifier.SetConfig(app.desktopNotifyConfig)
	}
	app.persistConfigUpdates([]configFieldUpdate{
		{Section: "notifications", Key: "notify_on_peer_alert", Value: strconv.FormatBool(enabled)},
	})
	app.notifySettings()
}

func (app *App) setAutoSummonPeekPreference(enabled bool) {
	app.autoSummonPeek = enabled
	if !enabled {
		app.cancelAutoSummonTimer()
	}
	app.persistConfigUpdates([]configFieldUpdate{
		{Section: "approval", Key: "auto_summon_peek", Value: strconv.FormatBool(enabled)},
	})
	app.notifySettings()
}

func (app *App) setDoneInSightQuietPreference(enabled bool) {
	app.doneInSightQuiet = enabled
	app.persistConfigUpdates([]configFieldUpdate{
		{Section: "notifications", Key: "done_in_sight_quiet", Value: strconv.FormatBool(enabled)},
	})
	app.notifySettings()
}

func (app *App) setEscalationEnabledPreference(enabled bool) {
	app.escalationEnabled = enabled
	app.evaluateApprovalEscalationsWithBaseline(app.now(), true)
	app.persistConfigUpdates([]configFieldUpdate{
		{Section: "notifications", Key: "escalation_enabled", Value: strconv.FormatBool(enabled)},
	})
	app.notifySidebar()
	app.notifyOverlay()
	app.notifySettings()
}

func (app *App) setChattyMutePromptPreference(enabled bool) {
	app.chattyMutePrompt = enabled
	app.persistConfigUpdates([]configFieldUpdate{
		{Section: "notifications", Key: "chatty_mute_prompt", Value: strconv.FormatBool(enabled)},
	})
	app.notifySettings()
}

func (app *App) setApprovalModePreference(mode string) {
	if mode != "boundary" && mode != "ask_all" {
		return
	}
	app.approvalMode = mode
	app.persistConfigUpdates([]configFieldUpdate{
		{Section: "approval", Key: "mode", Value: strconv.Quote(mode)},
	})
	app.notifySettings()
}

func (app *App) resetLayoutPreferences() {
	app.preferredSidebarWidth = 248
	app.sidebarWidth = 248
	if app.sidebarWidthSig != nil {
		app.sidebarWidthSig.Set(248)
	}
	app.preferredRightPanelWidth = 440
	app.rightPanelWidth = 440
	if app.rightPanelWidthSig != nil {
		app.rightPanelWidthSig.Set(440)
	}
	app.terminalHeight.Set(210)
	app.persistConfigUpdates([]configFieldUpdate{
		{Section: "layout", Key: "sidebar_width", Value: "248"},
		{Section: "layout", Key: "right_panel_width", Value: "440"},
		{Section: "layout", Key: "terminal_height", Value: "210"},
	})
	app.notifyShell()
	app.notifySettings()
}

func (app *App) persistConfigUpdates(updates []configFieldUpdate) {
	if len(updates) == 0 {
		return
	}
	app.configWriteMu.Lock()
	defer app.configWriteMu.Unlock()

	if app.hasConfigTOMLDiagnostic() {
		app.configSaveNotice = app.msgs().DiagConfigBrokenSaveHint()
		app.showToastWarning(app.configSaveNotice)
		return
	}
	homeDir := strings.TrimSpace(app.homeDir)
	if homeDir == "" {
		return
	}

	cfgPath := filepath.Join(homeDir, config.ConfigFileName)
	var existing string
	rawBytes, err := os.ReadFile(cfgPath)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			app.showToastError(err.Error())
			return
		}
	} else {
		existing = string(rawBytes)
	}

	patched := patchTOMLConfigInPlace(existing, updates)
	if err := writeFileAtomically(homeDir, cfgPath, []byte(patched)); err != nil {
		app.showToastError(err.Error())
		return
	}
	app.configSaveNotice = ""

	if app.configMgr == nil {
		if mgr, _, mgrErr := config.NewManager(homeDir); mgrErr == nil && mgr != nil {
			app.configMgr = mgr
		}
	} else {
		_, _, _ = app.configMgr.Reload()
	}
}

func writeFileAtomically(dir, dstPath string, payload []byte) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmpFile, err := os.CreateTemp(dir, ".config.toml.tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmpFile.Write(payload); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, dstPath); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// patchTOMLConfigInPlace updates only the specified (section, key) pairs while
// preserving every existing comment, unknown field, section ordering, and line ending.
func patchTOMLConfigInPlace(raw string, updates []configFieldUpdate) string {
	eol := "\n"
	if strings.Contains(raw, "\r\n") {
		eol = "\r\n"
	}
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	var lines []string
	if normalized == "" {
		lines = nil
	} else {
		hasTrailingNL := strings.HasSuffix(normalized, "\n")
		trimmedNL := strings.TrimSuffix(normalized, "\n")
		lines = strings.Split(trimmedNL, "\n")
		_ = hasTrailingNL
	}

	for _, upd := range updates {
		lines = upsertTOMLLine(lines, upd.Section, upd.Key, upd.Value)
	}
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, eol) + eol
}

func upsertTOMLLine(lines []string, section, key, value string) []string {
	curSection := ""
	firstSectionIdx := -1
	targetSectionHeaderIdx := -1
	targetSectionEndIdx := len(lines)

	for i, orig := range lines {
		noComment := stripTOMLLineComment(orig)
		trimmed := strings.TrimSpace(noComment)
		if trimmed == "" {
			continue
		}
		if secName, ok := parseTOMLSectionHeader(trimmed); ok {
			if firstSectionIdx == -1 {
				firstSectionIdx = i
			}
			if curSection == section && section != "" && targetSectionHeaderIdx != -1 && targetSectionEndIdx == len(lines) {
				targetSectionEndIdx = i
			}
			curSection = secName
			if curSection == section && section != "" && targetSectionHeaderIdx == -1 {
				targetSectionHeaderIdx = i
			}
			continue
		}
		if curSection != section {
			continue
		}
		eqIdx := strings.IndexByte(noComment, '=')
		if eqIdx < 0 {
			continue
		}
		lhsRaw := noComment[:eqIdx]
		lhsKey := strings.Trim(strings.TrimSpace(lhsRaw), `"'`)
		if lhsKey != key {
			continue
		}
		// Replace value in-place, preserving leading indentation, key formatting, and any inline # comment.
		commentSuffix := ""
		if len(noComment) < len(orig) {
			commentSuffix = orig[len(noComment):]
			// Preserve spacing before '#'
			rhsNoComment := noComment[eqIdx+1:]
			trailSpaces := len(rhsNoComment) - len(strings.TrimRight(rhsNoComment, " \t"))
			if trailSpaces > 0 {
				commentSuffix = rhsNoComment[len(rhsNoComment)-trailSpaces:] + commentSuffix
			} else {
				commentSuffix = " " + commentSuffix
			}
		}
		lines[i] = lhsRaw + "= " + value + commentSuffix
		return lines
	}

	newLine := key + " = " + value
	if section == "" {
		insertAt := len(lines)
		if firstSectionIdx >= 0 {
			insertAt = firstSectionIdx
			// Insert before blank lines immediately preceding the first [section].
			for insertAt > 0 && strings.TrimSpace(lines[insertAt-1]) == "" {
				insertAt--
			}
		}
		return insertLineAt(lines, insertAt, newLine)
	}

	if targetSectionHeaderIdx >= 0 {
		insertAt := targetSectionEndIdx
		for insertAt > targetSectionHeaderIdx+1 && strings.TrimSpace(lines[insertAt-1]) == "" {
			insertAt--
		}
		return insertLineAt(lines, insertAt, newLine)
	}

	// Section does not exist yet: append cleanly.
	if len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) != "" {
		lines = append(lines, "")
	}
	lines = append(lines, "["+section+"]", newLine)
	return lines
}

func insertLineAt(lines []string, idx int, line string) []string {
	if idx < 0 {
		idx = 0
	}
	if idx >= len(lines) {
		return append(lines, line)
	}
	out := make([]string, 0, len(lines)+1)
	out = append(out, lines[:idx]...)
	out = append(out, line)
	out = append(out, lines[idx:]...)
	return out
}

func parseTOMLSectionHeader(trimmed string) (string, bool) {
	if strings.HasPrefix(trimmed, "[[") && strings.HasSuffix(trimmed, "]]") {
		return strings.TrimSpace(trimmed[2 : len(trimmed)-2]), true
	}
	if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
		return strings.TrimSpace(trimmed[1 : len(trimmed)-1]), true
	}
	return "", false
}

func stripTOMLLineComment(line string) string {
	inSingle := false
	inDouble := false
	escaped := false
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if escaped {
			escaped = false
			continue
		}
		if ch == '\\' && inDouble {
			escaped = true
			continue
		}
		if ch == '\'' && !inDouble {
			inSingle = !inSingle
			continue
		}
		if ch == '"' && !inSingle {
			inDouble = !inDouble
			continue
		}
		if ch == '#' && !inSingle && !inDouble {
			return line[:i]
		}
	}
	return line
}
