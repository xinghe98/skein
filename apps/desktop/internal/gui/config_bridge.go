package gui

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/xinghe98/skein/internal/config"
	"github.com/xinghe98/skein/internal/vim"
)

// DiagnosticItem unifies configuration diagnostics emitted by internal/config,
// internal/vim, and themes/*.toml for the P1-3 Non-Modal Diagnostic Banner.
type DiagnosticItem struct {
	File    string
	Line    int
	Column  int
	Code    string
	Message string
}

// ReloadConfigs reloads ~/.skein/{config,keymap,hooks}.toml and themes/*.toml,
// preserving the previous valid snapshots on failure and updating Diagnostics.
func (app *App) ReloadConfigs() {
	var allDiags []DiagnosticItem

	// 1. Reload config.toml via config.Manager (retains last known-good Snapshot on error).
	if app.configMgr == nil && strings.TrimSpace(app.homeDir) != "" {
		if mgr, _, err := config.NewManager(app.homeDir); err == nil && mgr != nil {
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
		}
	}

	// Re-apply configured theme after custom themes + keymap load.
	if app.pendingThemeName != "" {
		app.selectThemeByName(app.pendingThemeName)
	}

	prevSig := diagnosticSignature(app.diagnostics)
	nextSig := diagnosticSignature(allDiags)
	app.diagnostics = allDiags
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

	if app.win != nil {
		if app.currentTheme().Dark {
			mygo.Theme.SetSource(mygo.ThemeDark)
		} else {
			mygo.Theme.SetSource(mygo.ThemeLight)
		}
		app.win.SetTitle(app.msgs().AppTitle())
		app.win.Invalidate()
	}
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
		app.sidebarWidth = clampFloat32(float32(cfg.Layout.SidebarWidth), 200, 380)
	}
	if cfg.Layout.RightPanelWidth > 0 {
		app.rightPanelWidth = clampFloat32(float32(cfg.Layout.RightPanelWidth), 300, 680)
	}
	if cfg.Layout.TerminalHeight > 0 {
		app.terminalHeight = clampFloat32(float32(cfg.Layout.TerminalHeight), 120, 440)
	}
	switch cfg.Layout.Statusbar {
	case "minimal", "lualine", "hidden":
		app.statusbarStyle = cfg.Layout.Statusbar
	default:
		app.statusbarStyle = "minimal"
	}
	app.showTabline = cfg.Layout.ShowTabline

	switch cfg.Language {
	case "zh-CN", "en-US":
		app.localeOverride = cfg.Language
		if app.win != nil {
			mygo.App.SetLocale(cfg.Language)
		}
	case "auto", "":
		if !app.localePinnedByUser {
			app.localeOverride = ""
			if app.win != nil {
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

	if cfg.IMEMode == "off_on_normal" || cfg.IMEMode == "remember" || cfg.IMEMode == "always_off" {
		app.imeMode = cfg.IMEMode
		if app.vim != nil {
			app.vim.SetDefaultSessionIME(cfg.IMEMode != "always_off")
		}
	}

	if strings.TrimSpace(cfg.Editor) != "" {
		app.editorCmd = strings.TrimSpace(cfg.Editor)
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
	if prevName != "" {
		app.selectThemeByName(prevName)
	}
	if app.themeIdx >= len(app.themes) {
		app.themeIdx = 0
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
func (app *App) OpenInEditor(file string, line int) error {
	targetFile := strings.TrimSpace(file)
	if targetFile == "" {
		if len(app.diffFiles) > 0 && app.activeFileIdx < len(app.diffFiles) {
			targetFile = app.diffFiles[app.activeFileIdx].Path
		} else if app.homeDir != "" {
			targetFile = filepath.Join(app.homeDir, "config.toml")
		} else {
			targetFile = "config.toml"
		}
	}
	if targetFile != "" && targetFile != "config.toml" && !filepath.IsAbs(targetFile) {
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
