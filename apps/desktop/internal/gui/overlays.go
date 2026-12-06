package gui

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
	"github.com/xinghe98/skein/plugins/flash"
)

// -----------------------------------------------------------------------------
// P1-3: Non-Modal Diagnostic Banner
// -----------------------------------------------------------------------------

func (app *App) renderDiagnosticBanner(c *ui.Context, spec ThemeSpec) {
	if app.diagDismissed || len(app.diagnostics) == 0 {
		return
	}
	t := c.Theme()
	m := app.msgs()
	if app.diagIdx < 0 || app.diagIdx >= len(app.diagnostics) {
		app.diagIdx = 0
	}
	d := app.diagnostics[app.diagIdx]
	baseFile := filepath.Base(d.File)
	if baseFile == "" || baseFile == "." {
		baseFile = d.File
	}

	ui.Row(c.Key("diag-banner")).
		Role(ui.RoleAlert).
		FillWidth().
		Padding(6, 14).
		Gap(8).
		AlignItems(ui.Center).
		Background(spec.BadgeWarning.Alpha(0.16)).
		BorderWidth(0, 0, 1, 0).
		BorderColor(spec.BadgeWarning.Alpha(0.65)).
		Transition(transitionInlineBanner()).
		Children(func() {
			ui.Text(c, "⚠ "+m.DiagBannerTitle(baseFile, max(1, d.Line), max(1, d.Column), d.Message)).
				FontSize(12).
				Bold().
				SingleLine().
				TruncateMiddle().
				MinWidth(0).
				Tooltip(d.File).
				TextColor(t.Text).
				Grow(1)
			if len(app.diagnostics) > 1 {
				if ui.Button(c.Key("btn-diag-prev"), "<").
					Label(m.DiagPrevLabel()).
					KeepFocus().
					Padding(2, 6).
					Clicked() {
					app.diagIdx = (app.diagIdx - 1 + len(app.diagnostics)) % len(app.diagnostics)
				}
				ui.Text(c, m.DiagCounter(app.diagIdx+1, len(app.diagnostics))).
					FontSize(11).
					TextColor(t.Text)
				if ui.Button(c.Key("btn-diag-next"), ">").
					Label(m.DiagNextLabel()).
					KeepFocus().
					Padding(2, 6).
					Clicked() {
					app.diagIdx = (app.diagIdx + 1) % len(app.diagnostics)
				}
			}
			if ui.Button(c.Key("btn-diag-settings"), m.DiagViewInSettings()).
				KeepFocus().
				Padding(3, 10).
				Clicked() {
				app.openSettings(settingsPageShortcuts)
			}
			if ui.Button(c.Key("btn-diag-editor"), m.DiagOpenEditor(app.EditorDisplayName(), max(1, d.Line))).
				KeepFocus().
				Padding(3, 10).
				Clicked() {
				target := d.File
				if target != "" && !filepath.IsAbs(target) && app.homeDir != "" {
					target = filepath.Join(app.homeDir, target)
				}
				_ = app.OpenInEditor(target, max(1, d.Line))
			}
			if ui.Button(c.Key("btn-diag-dismiss"), "✕ "+m.DiagDismiss()).
				KeepFocus().
				Padding(3, 10).
				Clicked() {
				app.diagDismissed = true
			}
		})
}

// -----------------------------------------------------------------------------
// P1-1: Interactive Flash Jump Overlay
// -----------------------------------------------------------------------------

func (app *App) isFlashActive() bool {
	return app.vimEnabled && app.flashActive && app.flashRuntime != nil && app.flashRuntime.Active() && app.vim.Mode() == vim.ModeOverlay
}

func flashPlainMarkdown(s string) string {
	if s == "" {
		return ""
	}
	cleaned := strings.NewReplacer("**", "", "__", "", "~~", "", "```", "", "`", "").Replace(s)
	lines := strings.Split(cleaned, "\n")
	for i, ln := range lines {
		trimmed := strings.TrimLeft(ln, "#")
		if len(trimmed) < len(ln) && strings.HasPrefix(trimmed, " ") {
			lines[i] = strings.TrimPrefix(trimmed, " ")
		}
	}
	return strings.Join(lines, "\n")
}

func (app *App) capturePrevOverlayContext() {
	cur := app.vim.Context()
	switch cur {
	case "", vim.CtxPicker, vim.CtxOverlay, vim.CtxGlobal:
		if app.prevCtxBeforeOvl == "" ||
			app.prevCtxBeforeOvl == vim.CtxPicker ||
			app.prevCtxBeforeOvl == vim.CtxOverlay ||
			app.prevCtxBeforeOvl == vim.CtxGlobal {
			app.prevCtxBeforeOvl = vim.CtxTimeline
		}
	default:
		app.prevCtxBeforeOvl = cur
	}
}

func (app *App) restoredOverlayContext() vim.Context {
	switch app.prevCtxBeforeOvl {
	case vim.CtxSidebar, vim.CtxTimeline, vim.CtxChat, vim.CtxDiff, vim.CtxComposer, vim.CtxPTY, vim.CtxApproval:
		return app.prevCtxBeforeOvl
	default:
		return vim.CtxTimeline
	}
}

func (app *App) startFlashMode() {
	if !app.vimEnabled || app.flashRuntime == nil || !app.flashRuntime.Enabled() {
		return
	}
	app.capturePrevOverlayContext()
	app.dismissAllTransientOverlays(true)
	sources := app.collectFlashSources()
	if !app.flashRuntime.Start(sources, func(hit flash.Target) {
		app.jumpToFlashTarget(hit)
	}) {
		return
	}
	app.flashActive = true
	app.vim.SetContext(vim.CtxOverlay)
	app.modalRootHandle.Focus()
}

func (app *App) collectFlashSources() []flash.Source {
	var sources []flash.Source
	if app.sidebarOpen {
		for _, pg := range app.projects {
			for _, th := range pg.Threads {
				if app.indexOfThread(th.ID) < 0 {
					continue
				}
				sources = append(sources, flash.Source{
					ID:   "thread:" + th.ID,
					Text: th.Title,
				})
			}
		}
	}
	if th := app.activeThread(); th != nil {
		for idx, msg := range th.Messages {
			plain := flashPlainMarkdown(msg.Content)
			if plain == "" {
				continue
			}
			sources = append(sources, flash.Source{
				ID:   fmt.Sprintf("msg:%d", idx),
				Text: plain,
			})
		}
	}
	if app.rightPanelOpen && app.rightTab == rightTabFiles {
		for i, f := range app.diffFiles {
			sources = append(sources, flash.Source{
				ID:   fmt.Sprintf("file:%d", i),
				Text: f.Path,
			})
		}
	}
	return sources
}

func (app *App) jumpToFlashTarget(hit flash.Target) {
	app.flashActive = false
	switch {
	case strings.HasPrefix(hit.SourceID, "thread:"):
		tid := strings.TrimPrefix(hit.SourceID, "thread:")
		for _, th := range app.flatThreads {
			if th.ID == tid {
				app.selectActiveThread(th)
				break
			}
		}
		app.returnToNormalFocus(vim.CtxSidebar)

	case strings.HasPrefix(hit.SourceID, "msg:"):
		idxStr := strings.TrimPrefix(hit.SourceID, "msg:")
		if idx, err := strconv.Atoi(idxStr); err == nil {
			if th := app.activeThread(); th != nil && idx >= 0 && idx < len(th.Messages) {
				app.focusedMsgIdx = idx
				app.syncFocusToViewport = false
				app.timelinePinToLatest = false
				app.timelineProgrammaticScroll = true
				if idx == len(th.Messages)-1 {
					app.timelineScrollDetached = false
					app.timelineList.ScrollToEnd()
				} else {
					app.timelineScrollDetached = true
					app.timelineList.HoldPlace()
					app.timelineList.ScrollIntoView(idx)
				}
			}
		}
		app.returnToNormalFocus(vim.CtxTimeline)

	case strings.HasPrefix(hit.SourceID, "file:"):
		idxStr := strings.TrimPrefix(hit.SourceID, "file:")
		if idx, err := strconv.Atoi(idxStr); err == nil {
			app.activeHunkIdx = 0
			app.selectDiffFile(idx)
			app.rightPanelOpen = true
			app.rightTab = rightTabDiff
		}
		app.returnToNormalFocus(vim.CtxDiff)

	default:
		app.returnToNormalFocus(app.restoredOverlayContext())
	}
}

func (app *App) flashTargetsForSource(sourceID string) []flash.Target {
	if !app.isFlashActive() || app.flashRuntime == nil || app.flashRuntime.Query() == "" {
		return nil
	}
	all := app.flashRuntime.Targets()
	var matched []flash.Target
	for _, tgt := range all {
		if tgt.SourceID == sourceID {
			matched = append(matched, tgt)
		}
	}
	sort.Slice(matched, func(i, j int) bool {
		return matched[i].ByteOffset < matched[j].ByteOffset
	})
	return matched
}

func (app *App) renderFlashTextLine(
	c *ui.Context,
	spec ThemeSpec,
	sourceID string,
	text string,
	fontSize float32,
	baseColor ui.Color,
	bold bool,
) {
	if !app.isFlashActive() || app.flashRuntime == nil || app.flashRuntime.Query() == "" {
		el := ui.Text(c, text).FontSize(fontSize).SingleLine().TextColor(baseColor)
		if bold {
			el.Bold()
		}
		return
	}
	targets := app.flashTargetsForSource(sourceID)
	if len(targets) == 0 {
		el := ui.Text(c, text).FontSize(fontSize).SingleLine().TruncateMiddle().TextColor(baseColor.Alpha(0.45))
		if bold {
			el.Bold()
		}
		return
	}

	dimColor := baseColor.Alpha(0.45)
	badgeFg := EffectiveFlashLabelFg(spec)
	ui.Row(c).FillWidth().MinWidth(0).Clip().Gap(0).AlignItems(ui.Center).Children(func() {
		pos := 0
		for i, tgt := range targets {
			start := max(pos, min(tgt.ByteOffset, len(text)))
			end := max(start, min(tgt.ByteOffset+tgt.MatchLen, len(text)))
			if start > pos {
				pre := text[pos:start]
				if pr := []rune(pre); len(pr) > 18 {
					pre = "…" + string(pr[len(pr)-14:])
				}
				ui.Text(c, pre).FontSize(fontSize).SingleLine().TextColor(dimColor)
			}
			if end > start {
				ui.Text(c, text[start:end]).FontSize(fontSize).Bold().SingleLine().TextColor(baseColor)
			}
			if tgt.Label != "" {
				ui.Text(c, "["+tgt.Label+"]").
					Key(fmt.Sprintf("flash-pill-%s-%d", sourceID, i)).
					FontSize(max(10, fontSize-1)).
					Bold().
					SingleLine().
					TextColor(badgeFg).
					Background(spec.FlashLabelBg).
					Border(1, spec.UI.Border).
					Padding(0, 4).
					Radius(4)
			}
			pos = end
		}
		if pos < len(text) {
			ui.Text(c, text[pos:]).FontSize(fontSize).SingleLine().TruncateMiddle().MinWidth(0).TextColor(dimColor)
		}
	})
}

func (app *App) renderFlashHighlightedRich(c *ui.Context, spec ThemeSpec, sourceID, text string, baseColor ui.Color) bool {
	if !app.isFlashActive() || app.flashRuntime == nil || app.flashRuntime.Query() == "" {
		return false
	}
	plain := flashPlainMarkdown(text)
	targets := app.flashTargetsForSource(sourceID)
	if len(targets) == 0 {
		ui.Text(c, plain).TextColor(baseColor.Alpha(0.45))
		return true
	}

	dimColor := baseColor.Alpha(0.45)
	badgeFg := EffectiveFlashLabelFg(spec)
	var spans []ui.Span
	pos := 0
	for _, tgt := range targets {
		start := max(pos, min(tgt.ByteOffset, len(plain)))
		end := max(start, min(tgt.ByteOffset+tgt.MatchLen, len(plain)))
		if start > pos {
			spans = append(spans, ui.Span{
				Text:  plain[pos:start],
				Color: dimColor,
			})
		}
		if end > start {
			spans = append(spans, ui.Span{
				Text:      plain[start:end],
				Color:     baseColor,
				Weight:    700,
				Underline: true,
			})
		}
		if tgt.Label != "" {
			spans = append(spans, ui.Span{
				Text:       "[" + tgt.Label + "]",
				Color:      badgeFg,
				Background: spec.FlashLabelBg,
				Weight:     700,
				Radius:     4,
				PaddingX:   4,
				PaddingY:   1,
			})
		}
		pos = end
	}
	if pos < len(plain) {
		spans = append(spans, ui.Span{
			Text:  plain[pos:],
			Color: dimColor,
		})
	}
	ui.RichText(c, spans...)
	return true
}

func (app *App) renderFlashStatusOverlay(c *ui.Context, spec ThemeSpec) {
	if !app.vimEnabled || !app.isFlashActive() || app.flashRuntime == nil {
		return
	}
	t := c.Theme()
	m := app.msgs()
	query := app.flashRuntime.Query()
	targets := app.flashRuntime.Targets()
	borderCol := spec.FlashLabelBg
	if query != "" && len(targets) == 0 {
		borderCol = spec.BadgeDeletion
	}
	winW, _ := c.Size()
	maxW := float32(520)
	if winW > 0 && winW-32 < maxW {
		maxW = max(240, winW-32)
	}
	ui.Overlay(c, func() {
		ui.Row(c.Key("flash-overlay-bar")).
			Role(ui.RoleStatus).
			Absolute().
			Right(24).
			Bottom(34).
			MaxWidth(maxW).
			Padding(8, 12).
			Gap(8).
			AlignItems(ui.Center).
			Background(spec.ComposerBg).
			Border(1, borderCol).
			Radius(RadiusLG).
			Shadow(0, 6, 18, 0, spec.Tokens.ModalShadow).
			Transition(transitionOverlayBar()).
			Children(func() {
				ui.Text(c, m.FlashPrompt(query, len(targets))).
					FontSize(12).
					Bold().
					SingleLine().
					TruncateMiddle().
					MinWidth(0).
					TextColor(t.Text)
			})
	})
}

// -----------------------------------------------------------------------------
// which-key Floating Hint Overlay
// -----------------------------------------------------------------------------

// ShowWhichKeyNow reveals the which-key overlay immediately for the current PendingSeq
// (used by headless tests and manual inspection without waiting 250ms).
func (app *App) ShowWhichKeyNow() {
	app.forceWhichKey = true
}

func (app *App) scheduleWhichKeyWakeup() {
	app.cancelWhichKeyTimer()
	if app.win == nil || app.headless || app.whichKeyRuntime == nil || !app.whichKeyRuntime.Enabled() {
		return
	}
	delay := app.whichKeyRuntime.Delay() + 10*time.Millisecond
	app.whichKeyMu.Lock()
	app.whichKeyTimer = time.AfterFunc(delay, func() {
		app.whichKeyMu.Lock()
		app.whichKeyTimer = nil
		app.whichKeyMu.Unlock()
		if app.win != nil {
			app.win.Invalidate()
		}
	})
	app.whichKeyMu.Unlock()
}

func (app *App) cancelWhichKeyTimer() {
	app.whichKeyMu.Lock()
	if app.whichKeyTimer != nil {
		app.whichKeyTimer.Stop()
		app.whichKeyTimer = nil
	}
	app.whichKeyMu.Unlock()
}

func (app *App) renderWhichKeyOverlay(c *ui.Context, spec ThemeSpec) {
	if !app.vimEnabled || app.whichKeyRuntime == nil || !app.whichKeyRuntime.Enabled() {
		return
	}
	if app.pickerOpen || app.remoteModalOpen || app.projectModalOpen || app.accessPopoverOpen || app.wherePopoverOpen || app.modelPickerOpen || app.sidebarGroupMenuOpen || app.settingsOpen || app.securityAlert != nil || app.commandOpen || app.isFlashActive() {
		return
	}
	pending := app.vim.PendingSeq()
	if pending == "" {
		app.forceWhichKey = false
		return
	}
	if !app.forceWhichKey && !app.whichKeyRuntime.ShouldShow(c.Now()) {
		return
	}
	hints := app.whichKeyRuntime.PendingHints()
	if len(hints) == 0 {
		return
	}
	t := c.Theme()
	m := app.msgs()

	ui.Overlay(c, func() {
		ui.Column(c.Key("which-key-overlay")).
			Role(ui.RoleStatus).
			Absolute().
			Right(16).
			Bottom(34).
			Width(340).
			Padding(10, 12).
			Gap(6).
			Background(spec.ComposerBg).
			Border(1, spec.Tokens.HairlineBorder).
			Radius(RadiusXL).
			Shadow(0, 8, 24, 0, spec.Tokens.ModalShadow).
			Transition(transitionOverlayBar()).
			Children(func() {
				ui.Text(c, m.WhichKeyTitle(pending)).
					FontSize(12).
					Bold().
					TextColor(t.Accent)
				ui.Divider(c)
				ui.Scroll(c.Key("which-key-scroll")).MaxHeight(360).FillWidth().Children(func() {
					ui.Column(c).FillWidth().Gap(6).Children(func() {
						for _, h := range hints {
							var label string
							if h.IsGroup {
								label = app.localizedWhichKeyGroup(h.GroupID, h.Key, h.Label)
							} else if !h.CustomDesc && h.ActionID != "" {
								label = app.localizedActionDesc(h.ActionID, h.Label)
							} else {
								label = h.Label
							}
							labelCol := t.Text
							if h.IsGroup {
								labelCol = t.Accent
							}
							ui.Row(c.Key("wk-"+h.Key)).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
								ui.Text(c, h.Key).
									FontSize(11).
									Bold().
									MinWidth(52).
									TextAlign(ui.Center).
									TextColor(t.Accent).
									Background(t.Accent.Alpha(0.14)).
									Padding(2, 6).
									Radius(4)
								ui.Text(c, "→").FontSize(11).TextColor(t.TextMuted)
								ui.Text(c, label).FontSize(12).TextColor(labelCol).Grow(1).SingleLine().TruncateMiddle().MinWidth(0)
							})
						}
					})
				})
			})
	})
}

// -----------------------------------------------------------------------------
// Neovim-style :command Bar (ModeCommand)
// -----------------------------------------------------------------------------

func (app *App) openCommandBar() {
	if !app.vimEnabled {
		return
	}
	app.capturePrevOverlayContext()
	app.dismissAllTransientOverlays(true)
	app.commandOpen = true
	app.commandWasFocused = false
	app.commandDraft = ""
	app.commandErr = ""
	app.commandHistIdx = -1
	app.commandCompOrigin = ""
	app.commandCompIdx = -1
	app.commandFocusPending = true
	app.vim.SetMode(vim.ModeCommand)
	app.vim.SetContext(vim.CtxGlobal)
}

func (app *App) closeCommandBar() {
	app.commandOpen = false
	app.commandWasFocused = false
	app.commandErr = ""
	app.commandHistIdx = -1
	app.commandCompOrigin = ""
	app.commandCompIdx = -1
	app.returnToNormalFocus(app.restoredOverlayContext())
}

func (app *App) pushCommandHistory(cmd string) {
	cmd = strings.TrimSpace(cmd)
	if cmd == "" {
		return
	}
	if n := len(app.commandHistory); n > 0 && app.commandHistory[n-1] == cmd {
		app.commandHistIdx = -1
		return
	}
	app.commandHistory = append(app.commandHistory, cmd)
	if len(app.commandHistory) > 50 {
		app.commandHistory = append([]string(nil), app.commandHistory[len(app.commandHistory)-50:]...)
	}
	app.commandHistIdx = -1
}

func (app *App) commandCompletionCandidates(seed string) []string {
	trimmed := strings.TrimLeft(seed, " \t")
	trimmed = strings.TrimPrefix(trimmed, ":")
	trimmed = strings.TrimLeft(trimmed, " \t")

	if spaceIdx := strings.IndexByte(trimmed, ' '); spaceIdx > 0 {
		verb := strings.ToLower(trimmed[:spaceIdx])
		argPrefix := strings.ToLower(strings.TrimSpace(trimmed[spaceIdx+1:]))
		var argCands []string
		switch verb {
		case "theme":
			for _, th := range app.themes {
				argCands = append(argCands, th.Name)
			}
		case "locale", "lang":
			argCands = []string{"en-US", "zh-CN", "auto"}
		case "preset":
			argCands = []string{string(vim.PresetQwertyHJKL), string(vim.PresetColemakNEUI)}
		case "vim":
			argCands = []string{"on", "off", "toggle"}
		}
		var matches []string
		for _, c := range argCands {
			if strings.HasPrefix(strings.ToLower(c), argPrefix) {
				matches = append(matches, verb+" "+c)
			}
		}
		return matches
	}

	prefix := strings.ToLower(strings.TrimSpace(trimmed))
	builtins := []string{
		"settings",
		"shortcuts",
		"keymap",
		"hosts",
		"open",
		"picker",
		"reload",
		"projects",
		"attention",
		"inbox",
		"status",
		"host",
		"harness",
		"recent",
		"sort-updated",
		"sort-created",
		"theme",
		"locale",
		"preset",
		"vim",
		"q",
	}

	seen := make(map[string]bool, len(builtins)+64)
	var matches []string
	for _, cmd := range builtins {
		seen[cmd] = true
		if strings.HasPrefix(strings.ToLower(cmd), prefix) {
			matches = append(matches, cmd)
		}
	}
	for _, spec := range app.vim.Registry().List() {
		if seen[spec.ID] {
			continue
		}
		seen[spec.ID] = true
		if strings.HasPrefix(strings.ToLower(spec.ID), prefix) {
			matches = append(matches, spec.ID)
		}
	}
	return matches
}

func (app *App) completeCommandInput(raw string, reverse bool) (string, bool) {
	seed := raw
	if app.commandCompIdx >= 0 && app.commandCompOrigin != "" {
		prevMatches := app.commandCompletionCandidates(app.commandCompOrigin)
		if app.commandCompIdx < len(prevMatches) && prevMatches[app.commandCompIdx] == raw {
			seed = app.commandCompOrigin
		} else {
			app.commandCompOrigin = raw
			app.commandCompIdx = -1
		}
	} else {
		app.commandCompOrigin = raw
		app.commandCompIdx = -1
	}

	matches := app.commandCompletionCandidates(seed)
	if len(matches) == 0 {
		return raw, false
	}

	if app.commandCompIdx < 0 {
		if reverse {
			app.commandCompIdx = len(matches) - 1
		} else {
			app.commandCompIdx = 0
			normSeed := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(seed), ":"))
			if len(matches) > 1 && strings.EqualFold(matches[0], normSeed) {
				app.commandCompIdx = 1
			}
		}
	} else {
		step := 1
		if reverse {
			step = -1
		}
		app.commandCompIdx = (app.commandCompIdx + step + len(matches)) % len(matches)
	}

	return matches[app.commandCompIdx], true
}

func (app *App) executeCommandLine(raw string) {
	cmd := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), ":"))
	if cmd == "" {
		app.closeCommandBar()
		return
	}
	app.pushCommandHistory(cmd)
	fields := strings.Fields(cmd)
	verb := strings.ToLower(fields[0])
	arg := ""
	if len(fields) > 1 {
		arg = strings.Join(fields[1:], " ")
	}

	switch verb {
	case "q", "quit", "cancel":
		app.closeCommandBar()
		return
	case "settings", "prefs", "preferences":
		app.closeCommandBar()
		app.openSettings(settingsPageGeneral)
		return
	case "shortcuts", "keymap", "keymaps":
		app.closeCommandBar()
		app.openSettings(settingsPageShortcuts)
		return
	case "hosts", "remote", "pair":
		app.closeCommandBar()
		app.openSettings(settingsPageHosts)
		return
	case "open", "project":
		app.closeCommandBar()
		app.openProjectModal(false)
		return
	case "picker", "files", "threads":
		app.closeCommandBar()
		app.openPicker(pickerCatAll)
		return
	case "reload":
		app.ReloadConfigs()
		app.closeCommandBar()
		return
	case "attention", "inbox":
		app.setSidebarViewPreference(string(client.SidebarGroupAttention))
		app.closeCommandBar()
		return
	case "projects":
		app.setSidebarViewPreference(string(client.SidebarGroupProjects))
		app.closeCommandBar()
		return
	case "status":
		app.setSidebarViewPreference(string(client.SidebarGroupStatus))
		app.closeCommandBar()
		return
	case "host":
		app.setSidebarViewPreference(string(client.SidebarGroupHost))
		app.closeCommandBar()
		return
	case "harness":
		app.setSidebarViewPreference(string(client.SidebarGroupHarness))
		app.closeCommandBar()
		return
	case "recent":
		app.setSidebarViewPreference(string(client.SidebarGroupRecent))
		app.closeCommandBar()
		return
	case "sort-updated":
		app.setSidebarSortPreference(string(client.SidebarSortUpdated))
		app.closeCommandBar()
		return
	case "sort-created":
		app.setSidebarSortPreference(string(client.SidebarSortCreated))
		app.closeCommandBar()
		return
	case "difforder":
		switch strings.ToLower(strings.TrimSpace(arg)) {
		case DiffOrderSmart:
			app.setDiffOrderPreference(DiffOrderSmart)
		case DiffOrderAlpha:
			app.setDiffOrderPreference(DiffOrderAlpha)
		default:
			if err := app.vim.Registry().Execute(vim.ActionDiffToggleOrder, nil); err != nil {
				app.showToastError(err.Error())
			}
		}
		app.closeCommandBar()
		return
	case "theme":
		if arg != "" {
			if !app.selectThemeByName(arg) {
				app.commandErr = app.msgs().ThemeNotFound(arg)
				return
			}
			app.setThemePreference(app.currentTheme().Name)
		} else {
			if err := app.vim.Registry().Execute(vim.ActionCycleTheme, nil); err != nil {
				app.showToastError(err.Error())
			}
		}
		app.closeCommandBar()
		return
	case "locale", "lang":
		if arg == "zh-CN" || arg == "en-US" || arg == "auto" {
			app.setLanguagePreference(arg)
		} else {
			if err := app.vim.Registry().Execute(vim.ActionToggleLocale, nil); err != nil {
				app.showToastError(err.Error())
			}
		}
		app.closeCommandBar()
		return
	case "preset":
		if arg == string(vim.PresetColemakNEUI) {
			app.setPresetPreference(vim.PresetColemakNEUI)
		} else if arg == string(vim.PresetQwertyHJKL) {
			app.setPresetPreference(vim.PresetQwertyHJKL)
		} else {
			if err := app.vim.Registry().Execute(vim.ActionTogglePreset, nil); err != nil {
				app.showToastError(err.Error())
			}
		}
		app.closeCommandBar()
		return
	case "vim":
		prevCtx := app.restoredOverlayContext()
		wasEnabled := app.vimEnabled
		var next bool
		switch strings.ToLower(strings.TrimSpace(arg)) {
		case "on", "true":
			next = true
		case "off", "false":
			next = false
		default:
			next = !app.vimEnabled
		}
		app.commandOpen = false
		app.commandWasFocused = false
		app.commandErr = ""
		app.commandHistIdx = -1
		app.commandCompOrigin = ""
		app.commandCompIdx = -1
		app.setVimModePreference(next)
		if next && wasEnabled {
			app.returnToNormalFocus(prevCtx)
		}
		if next {
			app.showToast(app.msgs().ToastVimModeEnabled(), false)
		} else {
			app.showToast(app.msgs().ToastVimModeDisabled(), false)
		}
		return
	}

	if app.vim.Registry().Has(cmd) {
		app.closeCommandBar()
		if err := app.vim.Registry().Execute(cmd, nil); err != nil {
			app.showToastError(err.Error())
		}
		return
	}
	app.commandErr = app.msgs().CommandUnknown(cmd)
}

func (app *App) renderCommandBar(c *ui.Context, spec ThemeSpec) {
	if !app.vimEnabled || !app.commandOpen {
		return
	}
	m := app.msgs()
	ui.Overlay(c, func() {
		ui.Column(c.Key("command-bar")).
			Role(ui.RoleDialog).
			Absolute().
			Left(16).
			Right(16).
			Bottom(32).
			Padding(8, 12).
			Gap(4).
			Background(spec.ComposerBg).
			Border(1, spec.StatusCommand).
			Radius(RadiusLG).
			Shadow(0, 6, 20, 0, spec.Tokens.ModalShadow).
			Transition(transitionOverlayBar()).
			Children(func() {
				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, ":").FontSize(13).Bold().TextColor(spec.StatusCommand)
					tabCompleted := false
					inp := ui.TextInput(c.Key("command-input"), &app.commandDraft).
						Bind(&app.commandHandle).
						Placeholder(m.CommandBarPlaceholder()).
						Label(m.CommandBarPlaceholder()).
						Grow(1).
						OnTextKey(func(k ui.TextKey) bool {
							switch k.Key {
							case ui.KeyEscape:
								if k.Mods == 0 {
									app.closeCommandBar()
									return true
								}
							case ui.KeyEnter:
								if k.Mods == 0 {
									app.commandCompOrigin = ""
									app.commandCompIdx = -1
									app.commandDraft = k.Text()
									app.executeCommandLine(app.commandDraft)
									return true
								}
							case ui.KeyUp:
								if k.Mods == 0 {
									app.commandCompOrigin = ""
									app.commandCompIdx = -1
									if len(app.commandHistory) > 0 {
										if app.commandHistIdx < 0 {
											app.commandHistIdx = len(app.commandHistory) - 1
										} else if app.commandHistIdx > 0 {
											app.commandHistIdx--
										}
										next := app.commandHistory[app.commandHistIdx]
										app.commandDraft = next
										app.commandErr = ""
										k.SetText(next)
									}
									return true
								}
							case ui.KeyDown:
								if k.Mods == 0 {
									app.commandCompOrigin = ""
									app.commandCompIdx = -1
									if len(app.commandHistory) > 0 && app.commandHistIdx >= 0 {
										if app.commandHistIdx < len(app.commandHistory)-1 {
											app.commandHistIdx++
											next := app.commandHistory[app.commandHistIdx]
											app.commandDraft = next
											app.commandErr = ""
											k.SetText(next)
										} else {
											app.commandHistIdx = -1
											app.commandDraft = ""
											app.commandErr = ""
											k.SetText("")
										}
									}
									return true
								}
							case ui.KeyTab:
								if k.Mods&^ui.Shift == 0 {
									reverse := k.Mods&ui.Shift != 0
									if completed, ok := app.completeCommandInput(k.Text(), reverse); ok {
										app.commandDraft = completed
										app.commandErr = ""
										k.SetText(completed)
										tabCompleted = true
									}
									return true
								}
							default:
								app.commandCompOrigin = ""
								app.commandCompIdx = -1
							}
							return false
						})
					if inp.Changed() && !tabCompleted {
						app.commandCompOrigin = ""
						app.commandCompIdx = -1
						app.commandErr = ""
					}
				})
				if app.commandFocusPending {
					app.commandFocusPending = false
					app.commandHandle.Focus(c)
				} else {
					focused := app.commandHandle.Focused(c)
					if app.commandWasFocused && !focused {
						app.closeCommandBar()
						return
					}
					if focused {
						app.commandWasFocused = true
					}
				}
				if app.commandErr != "" {
					ui.Text(c.Key("command-bar-error"), app.commandErr).
						Role(ui.RoleAlert).
						FontSize(11).
						TextColor(spec.BadgeDeletion).
						Transition(transitionInlineBanner())
				}
			})
	})
}

// -----------------------------------------------------------------------------
// P1-4: Remote Hosts & Pairing QR Modal
// -----------------------------------------------------------------------------

func (app *App) openRemoteHostsModal() {
	app.capturePrevOverlayContext()
	app.dismissAllTransientOverlays(true)
	app.remoteModalOpen = true
	app.remoteModalErr = ""
	app.vim.SetMode(vim.ModeOverlay)
	app.vim.SetContext(vim.CtxOverlay)
	if hid := app.bestPairingHostID(); hid != "" && app.hasLivePoolHost(hid) {
		app.refreshPairedClientsAsync(hid)
	}
	if app.activePairBundle != nil {
		app.startPairingTicker()
	}
}

func (app *App) closeRemoteHostsModal() {
	app.remoteModalOpen = false
	app.stopPairingTicker()
	app.returnToNormalFocus(app.restoredOverlayContext())
}

func (app *App) bestPairingHostID() string {
	for _, hs := range app.hosts {
		if hs.Phase == client.PhaseLive {
			return hs.Host.ID
		}
	}
	return app.activeHostID()
}

func (app *App) setActivePairingBundle(b *protocol.PairingBundle) {
	app.activePairBundle = b
	if b == nil {
		app.activePairQR = nil
		app.stopPairingTicker()
		return
	}
	raw, err := json.Marshal(b)
	if err != nil {
		app.activePairQR = nil
		return
	}
	mat, err := encodeQRCode(raw)
	if err == nil {
		app.activePairQR = mat
	}
	if app.remoteModalOpen || (app.settingsOpen && app.settingsPage == settingsPageHosts) {
		app.startPairingTicker()
	}
}

func (app *App) generatePairingInvite(now time.Time) {
	app.pairBundleErr = ""
	hid := app.resolvePoolHostID(app.bestPairingHostID())
	if app.pool != nil {
		if !app.hasLivePoolHost(hid) {
			app.setActivePairingBundle(nil)
			app.pairBundleErr = app.msgs().RemoteHostDisconnectedErr()
			return
		}
		app.bgWG.Add(1)
		go func() {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 5*time.Second)
			defer cancel()
			bundle, err := app.pool.CreatePairInvite(ctx, hid)
			app.poolMu.Lock()
			if err != nil {
				app.pendingPairBundle = nil
				app.pendingPairBundleErr = app.localizeRPCError(err)
			} else {
				cp := bundle
				app.pendingPairBundle = &cp
				app.pendingPairBundleErr = ""
			}
			app.hasPendingPairBundle = true
			app.poolMu.Unlock()
			app.poolDirty.Store(true)
			app.invalidateUI()
		}()
		return
	}

	// Deterministic local/headless preview bundle when no live pool is attached.
	app.previewPairSeq++
	code := fmt.Sprintf("SKN-%04d-%04d", 4820+app.previewPairSeq, 1030+app.previewPairSeq*7)
	b := &protocol.PairingBundle{
		SchemaVersion:         protocol.SchemaVersion,
		HostName:              "devbox",
		WSSURL:                "wss://100.84.12.9:49280/ws",
		CertFingerprintSHA256: "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		Relay: &protocol.RelayEndpoint{
			RelayURL:            "https://relay.example.net",
			RouteID:             "rt-devbox-01",
			HostPublicKeyX25519: "x25519-host-pubkey-demo",
		},
		OneTimeCode: code,
		ExpiresAt:   now.Add(5 * time.Minute),
	}
	app.setActivePairingBundle(b)
}

func (app *App) importPairingBundleJSON(rawJSON string) {
	trimmed := strings.TrimSpace(rawJSON)
	if trimmed == "" {
		return
	}
	if strings.HasPrefix(strings.ToUpper(trimmed), "SKN-") {
		app.remoteModalErr = app.msgs().RemoteBundleShortCodeHint()
		return
	}
	var bundle protocol.PairingBundle
	if err := json.Unmarshal([]byte(trimmed), &bundle); err != nil {
		app.remoteModalErr = err.Error()
		return
	}
	if app.pool == nil {
		app.setActivePairingBundle(&bundle)
		app.bundleJSONDraft = ""
		app.remoteModalErr = ""
		return
	}
	host, err := app.pool.RegisterPairingBundle(bundle)
	if err != nil {
		app.remoteModalErr = app.localizeRPCError(err)
		return
	}
	app.bundleJSONDraft = ""
	app.remoteModalErr = ""
	app.bgWG.Add(1)
	go func() {
		defer app.bgWG.Done()
		ctx, cancel := context.WithTimeout(app.bgCtx, 8*time.Second)
		defer cancel()
		if err := app.pool.ConnectHost(ctx, host.ID); err != nil {
			app.poolMu.Lock()
			app.pendingRemoteErr = app.localizeRPCError(err)
			app.poolMu.Unlock()
		} else {
			app.refreshHostWorkspace(app.bgCtx, host.ID)
		}
		app.poolDirty.Store(true)
		app.invalidateUI()
	}()
}

func (app *App) renderRemoteHostsModal(c *ui.Context, spec ThemeSpec) {
	if !app.remoteModalOpen {
		if app.remoteModalWasOpen {
			app.remoteModalWasOpen = false
			app.stopPairingTicker()
			if app.vim.Mode() == vim.ModeOverlay && !app.flashActive && app.securityAlert == nil {
				app.returnToNormalFocus(app.restoredOverlayContext())
			}
		}
		return
	}
	app.remoteModalWasOpen = true
	t := c.Theme()
	m := app.msgs()

	dlg := ui.DialogBase(c.Key("remote-modal-backdrop"), &app.remoteModalOpen, func(backdrop, panel ui.Element) {
		backdrop.Background(spec.Tokens.BackdropScrim).Padding(Space5).Transition(transitionModalBackdrop())
		panel.Key("remote-modal-panel")
		animateModalPanelEnter(c, panel)
		panel.Width(820).
			MaxWidthPercent(94).
			Height(580).
			MaxHeightPercent(90).
			Padding(Space4).
			Gap(Space3).
			Background(spec.ComposerBg).
			Border(1, spec.Tokens.HairlineBorder).
			Radius(RadiusCard).
			Shadow(0, 12, 32, 0, spec.Tokens.ModalShadow).
			Children(func() {
				// Header
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Text(c, "◎ "+m.RemoteModalTitle()).FontSize(14).Bold()
					ui.Spacer(c)
					if ui.Button(c.Key("btn-remote-close"), "✕ "+m.RemoteModalClose()).
						Padding(4, 10).
						Clicked() {
						app.closeRemoteHostsModal()
					}
				})

				ui.Scroll(c.Key("remote-modal-scroll")).Grow(1).FillWidth().Children(func() {
					ui.Column(c).FillWidth().Gap(14).Children(func() {
						// 1. Configured Hosts List
						hosts := app.effectiveHosts()
						ui.Column(c).FillWidth().Gap(6).Children(func() {
							for _, hs := range hosts {
								hs := hs
								ui.Column(c.Key("remote-host-"+hs.Host.ID)).
									FillWidth().
									Padding(8, 10).
									Gap(4).
									Background(t.Surface).
									Border(1, t.Border).
									Radius(8).
									Transition(transitionInteractiveColors()).
									Children(func() {
										ui.Row(c).
											FillWidth().
											Gap(8).
											AlignItems(ui.Center).
											Children(func() {
												ui.Text(c, hs.Host.Name).FontSize(13).Bold()
												ui.Text(c, string(hs.ActiveMode)).
													FontSize(11).
													TextColor(t.Accent).
													Background(t.Accent.Alpha(0.14)).
													Padding(2, 6).
													Radius(4)
												phaseColor := t.TextMuted
												phaseBg := spec.SidebarBg
												if hs.Phase == client.PhaseLive {
													phaseColor = spec.BadgeSuccess
													phaseBg = phaseColor.Alpha(0.14)
												} else if hs.Phase == client.PhaseSyncingSeq || hs.Phase == client.PhaseFallbackRelay {
													phaseColor = spec.BadgeWarning
													phaseBg = phaseColor.Alpha(0.14)
												}
												ui.Text(c, app.localizedPhase(hs.Phase)).
													FontSize(11).
													Bold().
													TextColor(phaseColor).
													Background(phaseBg).
													Padding(2, 6).
													Radius(4)
												ui.Text(c, hs.Host.Address).
													FontSize(11).
													TextColor(t.TextMuted).
													SingleLine().
													TruncateMiddle().
													MinWidth(0).
													Tooltip(hs.Host.Address).
													Grow(1)
												if app.pool != nil {
													if hs.Host.Connected {
														if ui.Button(c.Key("btn-host-disc-"+hs.Host.ID), m.RemoteHostDisconnect()).
															Label(m.RemoteHostDisconnectLabel(hs.Host.Name)).
															Padding(3, 8).
															Clicked() {
															app.bgWG.Add(1)
															go func(id string) {
																defer app.bgWG.Done()
																if err := app.pool.DisconnectHost(id); err != nil {
																	app.enqueueActionError(err)
																}
																app.poolDirty.Store(true)
																app.invalidateUI()
															}(hs.Host.ID)
														}
													} else {
														if ui.Button(c.Key("btn-host-conn-"+hs.Host.ID), m.RemoteHostConnect()).
															Label(m.RemoteHostConnectLabel(hs.Host.Name)).
															Padding(3, 8).
															Clicked() {
															app.bgWG.Add(1)
															go func(id string) {
																defer app.bgWG.Done()
																ctx, cancel := context.WithTimeout(app.bgCtx, 8*time.Second)
																defer cancel()
																if err := app.pool.ConnectHost(ctx, id); err != nil {
																	app.poolMu.Lock()
																	app.pendingRemoteErr = app.localizeRPCError(err)
																	app.poolMu.Unlock()
																} else {
																	app.refreshHostWorkspace(app.bgCtx, id)
																}
																app.poolDirty.Store(true)
																app.invalidateUI()
															}(hs.Host.ID)
														}
													}
												}
											})
										if hs.LastError != nil {
											ui.Text(c, app.localizeRPCError(hs.LastError)).
												Role(ui.RoleAlert).
												FontSize(11).
												TextColor(spec.BadgeDeletion)
										}
									})
							}
						})

						// 2. Import / Re-pin PairingBundle JSON
						ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
							ui.TextInput(c.Key("remote-bundle-input"), &app.bundleJSONDraft).
								Bind(&app.bundleInputHandle).
								Placeholder(m.RemoteBundlePlaceholder()).
								Label(m.RemoteBundlePlaceholder()).
								Grow(1).
								OnTextKey(func(k ui.TextKey) bool {
									if k.Key == ui.KeyEscape && k.Mods == 0 {
										app.closeRemoteHostsModal()
										return true
									}
									if k.Key == ui.KeyEnter && k.Mods == 0 {
										app.bundleJSONDraft = k.Text()
										app.importPairingBundleJSON(app.bundleJSONDraft)
										return true
									}
									return false
								})
							if ui.Button(c.Key("btn-bundle-import"), m.RemoteBundleImport()).
								Disabled(strings.TrimSpace(app.bundleJSONDraft) == "").
								Padding(4, 10).
								Clicked() {
								app.importPairingBundleJSON(app.bundleJSONDraft)
							}
						})
						if app.remoteModalErr != "" {
							ui.Text(c, app.remoteModalErr).Role(ui.RoleAlert).FontSize(11).TextColor(spec.BadgeDeletion)
						}

						// 3. Pairing QR & 5:00 Countdown
						ui.Column(c).
							FillWidth().
							Padding(12).
							Gap(10).
							Background(t.Surface).
							Border(1, t.Border).
							Radius(10).
							Children(func() {
								ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Wrap().Children(func() {
									genLabel := m.RemoteGeneratePairing()
									if app.activePairBundle != nil && app.activePairBundle.ExpiresAt.Sub(c.Now()) <= 0 {
										genLabel = m.RemoteRegeneratePairing()
									}
									if ui.PrimaryButton(c.Key("btn-gen-pair-code"), genLabel).
										Padding(5, 12).
										Clicked() {
										app.generatePairingInvite(c.Now())
									}
									if app.activePairBundle != nil {
										if app.pool == nil {
											ui.Text(c, m.RemotePairingPreviewBadge()).
												FontSize(11).
												Bold().
												TextColor(spec.BadgeWarning).
												Background(spec.BadgeWarning.Alpha(0.14)).
												Padding(2, 8).
												Radius(999)
										}
										if app.activePairBundle.WSSURL != "" {
											ui.Text(c, m.RemoteChannelDirectWSS()).
												FontSize(11).
												Bold().
												TextColor(spec.BadgeSuccess).
												Background(spec.BadgeSuccess.Alpha(0.14)).
												Padding(2, 8).
												Radius(999)
										}
										if app.activePairBundle.Relay != nil {
											ui.Text(c, m.RemoteChannelRelayFallback()).
												FontSize(11).
												Bold().
												TextColor(spec.BadgeSuccess).
												Background(spec.BadgeSuccess.Alpha(0.14)).
												Padding(2, 8).
												Radius(999)
										}
									}
								})

								if app.pairBundleErr != "" {
									ui.Text(c, app.pairBundleErr).Role(ui.RoleAlert).FontSize(11).TextColor(spec.BadgeDeletion)
								}

								if app.activePairBundle != nil {
									b := app.activePairBundle
									rem := b.ExpiresAt.Sub(c.Now())
									expired := rem <= 0
									if expired {
										app.stopPairingTicker()
									}
									if rem < 0 {
										rem = 0
									}
									progress := rem.Seconds() / 300.0
									if progress > 1 {
										progress = 1
									}
									if progress < 0 {
										progress = 0
									}

									ui.Row(c).FillWidth().Gap(16).AlignItems(ui.Center).Children(func() {
										// Procedural QR Canvas (Native MyGo Painter, zero WebView)
										qr := app.activePairQR
										qrBox := ui.Box(c.Key("pairing-qr-canvas")).
											Size(224, 224).
											Role(ui.RoleImage).
											Label(m.RemotePairingQRLabel(b.OneTimeCode)).
											Border(1, t.Border).
											Radius(8).
											Center().
											Draw(func(p *ui.Painter, r ui.Rect) {
												paintQRCode(p, r, qr, expired, QRForegroundColor(), QRBackgroundColor())
											})
										if expired {
											qrBox.Children(func() {
												ui.Text(c, m.RemotePairingExpiredBadge()).
													FontSize(12).
													Bold().
													TextColor(ContrastInk(spec.BadgeDeletion)).
													Background(spec.BadgeDeletion).
													Padding(4, 10).
													Radius(6)
											})
										}

										ui.Column(c).Grow(1).Gap(8).Children(func() {
											ui.Text(c, m.RemotePairingCodeLabel()).FontSize(11).TextColor(t.TextMuted)
											ui.Row(c).AlignItems(ui.Center).Gap(8).Wrap().Children(func() {
												codeCol := t.Text
												if expired {
													codeCol = t.TextMuted
												}
												ui.Text(c, b.OneTimeCode).
													FontSize(20).
													Bold().
													TextColor(codeCol).
													Background(spec.SidebarBg).
													Border(1, t.Border).
													Padding(6, 12).
													Radius(6)
												copyCodeLabel := m.CopyLabel()
												if app.pairCopyTarget == "code" && c.Now().Before(app.pairCopyUntil) {
													copyCodeLabel = m.CopiedFeedback()
												}
												if ui.Button(c.Key("btn-copy-pair-code"), copyCodeLabel).
													Disabled(expired).
													Padding(4, 10).
													Clicked() {
													if app.win != nil && !app.headless {
														mygo.Clipboard.WriteText(b.OneTimeCode)
													}
													app.markCopiedFeedback("code")
												}
												copyBundleLabel := m.RemoteCopyBundleJSON()
												if app.pairCopyTarget == "bundle" && c.Now().Before(app.pairCopyUntil) {
													copyBundleLabel = m.CopiedFeedback()
												}
												if ui.Button(c.Key("btn-copy-pair-bundle"), copyBundleLabel).
													Disabled(expired).
													Padding(4, 10).
													Clicked() {
													if raw, err := json.MarshalIndent(b, "", "  "); err == nil {
														if app.win != nil && !app.headless {
															mygo.Clipboard.WriteText(string(raw))
														}
														app.markCopiedFeedback("bundle")
													}
												}
											})

											if expired {
												ui.Text(c, m.RemotePairingExpired()).
													Role(ui.RoleAlert).
													FontSize(12).
													Bold().
													TextColor(spec.BadgeDeletion)
											} else {
												ui.Text(c.Key("pair-countdown-text"), m.RemotePairingCountdown(formatPairingCountdown(rem))).
													Role(ui.RoleTimer).
													FontSize(12).
													TextColor(t.Text).
													ContentTransition(contentTransitionNumeric())
											}

											barColor := t.Accent
											if expired {
												barColor = t.TextMuted
											} else if rem < 45*time.Second {
												barColor = spec.BadgeWarning
											}
											ui.Progress(c, progress).
												FillWidth().
												Height(6).
												TextColor(barColor).
												Label(m.RemotePairingCountdown(formatPairingCountdown(rem)))
										})
									})
								}
							})

						// 4. Paired Devices List
						ui.Column(c).FillWidth().Gap(6).Children(func() {
							ui.Text(c, m.RemotePairedClientsTitle()).FontSize(12).Bold()
							if len(app.pairedClients) == 0 {
								ui.Text(c, m.RemotePairedClientsEmpty()).FontSize(12).TextColor(t.TextMuted)
							} else {
								for _, pc := range app.pairedClients {
									pc := pc
									ui.Row(c.Key("paired-client-"+pc.ID)).
										FillWidth().
										Padding(6, 10).
										Gap(8).
										AlignItems(ui.Center).
										Background(t.Surface).
										Border(1, t.Border).
										Radius(6).
										Children(func() {
											ui.Text(c, pc.ClientName).FontSize(12).Bold()
											ui.Text(c, pc.ClientPlatform).FontSize(11).TextColor(t.TextMuted).Grow(1)
											if pc.Revoked {
												ui.Text(c, m.RemoteRevokedBadge()).
													FontSize(11).
													Bold().
													TextColor(t.TextMuted).
													Background(spec.SidebarBg).
													Padding(2, 8).
													Radius(999)
											} else if app.pool != nil {
												if ui.Button(c.Key("btn-revoke-"+pc.ID), m.RemoteRevokeDevice()).
													Label(m.RemoteRevokeDeviceLabel(pc.ClientName)).
													Padding(3, 8).
													Clicked() {
													hid := app.bestPairingHostID()
													app.bgWG.Add(1)
													go func(hostID, clientID string) {
														defer app.bgWG.Done()
														ctx, cancel := context.WithTimeout(app.bgCtx, 5*time.Second)
														defer cancel()
														if err := app.pool.RevokePairedClient(ctx, hostID, clientID); err != nil {
															app.poolMu.Lock()
															app.pendingRemoteErr = app.localizeRPCError(err)
															app.poolMu.Unlock()
														} else {
															app.refreshPairedClientsAsync(hostID)
														}
														app.poolDirty.Store(true)
														app.invalidateUI()
													}(hid, pc.ID)
												}
											}
										})
								}
							}
						})
					})
				})
			})
	})

	if dlg.Dismissed() || !app.remoteModalOpen {
		app.stopPairingTicker()
		app.remoteModalWasOpen = false
		app.returnToNormalFocus(app.restoredOverlayContext())
	}
}

func formatPairingCountdown(d time.Duration) string {
	total := int(d.Seconds())
	if total < 0 {
		total = 0
	}
	return fmt.Sprintf("%02d:%02d", total/60, total%60)
}

func (app *App) renderActionToast(c *ui.Context, spec ThemeSpec) {
	if app.toastText == "" || app.securityAlert != nil {
		return
	}
	t := c.Theme()
	m := app.msgs()
	borderCol := t.Border
	accentCol := t.Accent
	if app.toastIsError {
		borderCol = spec.BadgeDeletion.Alpha(0.75)
		accentCol = spec.BadgeDeletion
	}
	winW, _ := c.Size()
	rightOffset := float32(16)
	if app.rightPanelOpen && !app.settingsOpen && app.rightPanelWidth > 0 && winW >= app.rightPanelWidth+280 {
		rightOffset = app.rightPanelWidth + 16
	}
	toastMaxW := float32(460)
	if winW > 0 {
		availW := winW - rightOffset - 16
		if app.sidebarOpen && !app.settingsOpen && app.sidebarWidth > 0 && availW-app.sidebarWidth >= 220 {
			availW -= app.sidebarWidth
		}
		toastMaxW = min(float32(460), max(float32(220), availW))
	}
	toastTop := float32(54)
	if app.showTabline && !app.settingsOpen {
		toastTop += 32
	}
	if !app.diagDismissed && len(app.diagnostics) > 0 && !app.settingsOpen {
		toastTop += 44
	}
	ui.Overlay(c, func() {
		ui.Row(c.Key("action-toast")).
			Role(ui.RoleAlert).
			Absolute().
			Top(toastTop).
			Right(rightOffset).
			MaxWidth(toastMaxW).
			Padding(8, 12).
			Gap(10).
			AlignItems(ui.Center).
			Background(spec.ComposerBg).
			Border(1, borderCol).
			Radius(RadiusLG).
			Shadow(0, 8, 22, 0, spec.Tokens.ModalShadow).
			Transition(transitionToast()).
			Children(func() {
				ui.Text(c, app.toastText).
					FontSize(12).
					TextColor(accentCol).
					Grow(1).
					MinWidth(0)
				if ui.Button(c.Key("btn-toast-dismiss"), "✕").
					Label(m.ToastDismissLabel()).
					KeepFocus().
					Padding(2, 6).
					Clicked() {
					app.clearToast()
				}
			})
	})
}

// -----------------------------------------------------------------------------
// P1-5: High-Risk Security Blocking Modal (Zero "Ignore risk" button)
// -----------------------------------------------------------------------------

func (app *App) renderSecurityBlockingModal(c *ui.Context, spec ThemeSpec) {
	alert := app.securityAlert
	if alert == nil {
		return
	}
	t := c.Theme()
	m := app.msgs()

	bodyText := m.SecurityModalBodyCert(alert.Host)
	if alert.ErrorCode == protocol.ErrRelayE2EEAuthFailed {
		bodyText = m.SecurityModalBodyRelay(alert.Host)
	}

	ui.Overlay(c, func() {
		ui.Box(c.Key("security-modal-backdrop")).
			Absolute().
			Left(0).Top(0).Right(0).Bottom(0).
			Center().
			Modal().
			Background(spec.Tokens.BackdropScrim).
			Padding(Space5).
			Transition(transitionModalBackdrop()).
			Children(func() {
				panel := ui.Column(c.Key("security-modal-panel")).
					Role(ui.RoleAlertDialog).
					Label(m.SecurityModalTitle()).
					Width(620).
					MaxWidthPercent(94).
					Padding(18).
					Gap(Space3).
					Background(spec.ComposerBg).
					Border(2, spec.BadgeDeletion).
					Radius(RadiusCard).
					Shadow(0, 14, 36, 0, spec.Tokens.ModalShadow)
				animateModalPanelEnter(c, panel).
					Children(func() {
						ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
							ui.Text(c, "⛔ "+m.SecurityModalTitle()).
								FontSize(15).
								Bold().
								TextColor(spec.BadgeDeletion)
						})

						ui.Text(c, bodyText).FontSize(12).TextColor(t.Text)

						ui.Column(c).
							FillWidth().
							Padding(10).
							Gap(6).
							Background(t.Surface).
							Border(1, t.Border).
							Radius(8).
							Children(func() {
								ui.Text(c, m.SecurityExpectedLabel()).FontSize(11).Bold().TextColor(t.TextMuted)
								ui.Text(c, formatFingerprintGroups(alert.Expected)).
									FontSize(12).
									Selectable().
									TextColor(spec.BadgeSuccess)

								ui.Text(c, m.SecurityActualLabel()).FontSize(11).Bold().TextColor(t.TextMuted)
								ui.Text(c, formatFingerprintGroups(alert.Actual)).
									FontSize(12).
									Selectable().
									TextColor(spec.BadgeDeletion)
							})

						// Hard security invariant: ONLY Re-pin or Disconnect & Close — NEVER any bypass button.
						ui.Row(c).FillWidth().Gap(8).Justify(ui.End).Children(func() {
							if ui.Button(c.Key("btn-sec-disconnect"), m.SecurityActionDisconnect()).
								Padding(5, 12).
								Clicked() {
								app.dismissedSecSig = alert.Signature
								hid := alert.HostID
								app.securityAlert = nil
								if app.pool != nil && hid != "" {
									app.bgWG.Add(1)
									go func() {
										defer app.bgWG.Done()
										_ = app.pool.DisconnectHost(hid)
									}()
								}
								app.returnToNormalFocus(vim.CtxChat)
							}
							if ui.PrimaryButton(c.Key("btn-sec-repin"), m.SecurityActionRepin()).
								Padding(5, 12).
								Clicked() {
								app.dismissedSecSig = alert.Signature
								app.securityAlert = nil
								app.openSettings(settingsPageHosts)
							}
						})
					})
			})
	})
}
