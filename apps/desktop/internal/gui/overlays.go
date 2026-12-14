package gui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
	"github.com/xinghe98/skein/plugins/flash"
)

// -----------------------------------------------------------------------------
// P1-3: Non-Modal Diagnostic Banner
// -----------------------------------------------------------------------------

func (app *App) renderDiagnosticBanner(_ ThemeSpec) {
	ui.Show(func() bool {
		app.shellRev.Get()
		app.settingsRev.Get()
		return len(app.diagnostics) > 0 && !app.diagDismissed
	}, func() {
		ui.Row().Key("diag-banner").
			Role(ui.RoleAlert).
			Style(
				style.Width(style.Fill),
				style.Padding(6, 14),
				style.Gap(8),
				style.Align(style.Center),
				style.BorderWidth(0, 0, 1, 0),
				transitionInlineBanner().attr(),
				style.Dynamic(func() style.Attr {
					app.themeRev.Get()
					spec := app.currentTheme()
					return style.Of(
						style.Background(spec.BadgeWarning.Alpha(0.16)),
						style.BorderColor(spec.BadgeWarning.Alpha(0.65)),
					)
				}),
			).
			Children(func() {
				ui.Dynamic(func() {
					app.shellRev.Get()
					app.settingsRev.Get()
					app.overlayRev.Get()
					if len(app.diagnostics) == 0 {
						return
					}
					m := app.msgs()
					idx := app.diagIdx
					if idx < 0 || idx >= len(app.diagnostics) {
						idx = 0
					}
					d := app.diagnostics[idx]
					baseFile := filepath.Base(d.File)
					if baseFile == "" || baseFile == "." {
						baseFile = d.File
					}

					ui.Text("⚠ "+m.DiagBannerTitle(baseFile, max(1, d.Line), max(1, d.Column), d.Message)).
						Style(style.FontSize(12), style.FontWeight(style.Bold), style.SingleLine(true), style.MinWidth(0), style.TextColor(style.Palette.Text), style.Grow(1)).
						TruncateMiddle().
						Tooltip(d.File)

					if len(app.diagnostics) > 1 {
						ui.Button("<").Key("btn-diag-prev").
							Label(m.DiagPrevLabel()).
							KeepFocus().Style(style.Padding(2, 6)).
							OnClick(func() {
								if len(app.diagnostics) > 0 {
									app.diagIdx = (app.diagIdx - 1 + len(app.diagnostics)) % len(app.diagnostics)
									app.notifyOverlay()
									app.notifyShell()
								}
							})
						ui.Text(m.DiagCounter(idx+1, len(app.diagnostics))).
							Style(style.FontSize(11), style.TextColor(style.Palette.Text))
						ui.Button(">").Key("btn-diag-next").
							Label(m.DiagNextLabel()).
							KeepFocus().Style(style.Padding(2, 6)).
							OnClick(func() {
								if len(app.diagnostics) > 0 {
									app.diagIdx = (app.diagIdx + 1) % len(app.diagnostics)
									app.notifyOverlay()
									app.notifyShell()
								}
							})
					}
					ui.Button(m.DiagViewInSettings()).Key("btn-diag-settings").
						KeepFocus().Style(style.Padding(3, 10)).
						OnClick(func() {
							app.openSettings(settingsPageShortcuts)
						})
					ui.Button(m.DiagOpenEditor(app.EditorDisplayName(), max(1, d.Line))).Key("btn-diag-editor").
						KeepFocus().Style(style.Padding(3, 10)).
						OnClick(func() {
							target := d.File
							if target != "" && !filepath.IsAbs(target) && app.homeDir != "" {
								target = filepath.Join(app.homeDir, target)
							}
							_ = app.OpenInEditor(target, max(1, d.Line))
						})
					ui.Button("✕ " + m.DiagDismiss()).Key("btn-diag-dismiss").
						KeepFocus().Style(style.Padding(3, 10)).
						OnClick(func() {
							app.diagDismissed = true
							app.notifyShell()
							app.notifySettings()
							app.notifyOverlay()
						})
				})
			})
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
	app.notifyOverlay()
	app.notifyVim()
	app.notifySidebar()
	app.notifyTimeline()
	app.notifyDiff()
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
			app.notifyShell()
			app.notifyDiff()
			app.notifyPlan()
		}
		app.returnToNormalFocus(vim.CtxDiff)

	default:
		app.returnToNormalFocus(app.restoredOverlayContext())
	}
	app.notifySidebar()
	app.notifyDiff()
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
	spec ThemeSpec,
	sourceID string,
	text string,
	fontSize float32,
	baseColor style.Color,
	bold bool,
) {
	weight := GeneratedMetrics().Typography.VFWeightRegular
	if bold {
		weight = int(style.Bold)
	}
	app.renderFlashTextLineWeighted(spec, sourceID, text, fontSize, baseColor, weight, true)
}

func (app *App) renderFlashTextLineWeighted(
	spec ThemeSpec,
	sourceID string,
	text string,
	fontSize float32,
	baseColor style.Color,
	weight int,
	truncateMiddle bool,
) {
	applyTruncate := func(el ui.Element) {
		if truncateMiddle {
			el.TruncateMiddle()
		}
	}
	if !app.isFlashActive() || app.flashRuntime == nil || app.flashRuntime.Query() == "" {
		attrs := []style.Attr{style.FontSize(fontSize), style.SingleLine(true), style.TextColor(baseColor)}
		if weight > 0 {
			attrs = append(attrs, style.FontWeight(weight))
		}
		applyTruncate(ui.Text(text).Style(attrs...))
		return
	}
	targets := app.flashTargetsForSource(sourceID)
	if len(targets) == 0 {
		attrs := []style.Attr{style.FontSize(fontSize), style.SingleLine(true), style.TextColor(baseColor.Alpha(0.45))}
		if weight > 0 {
			attrs = append(attrs, style.FontWeight(weight))
		}
		applyTruncate(ui.Text(text).Style(attrs...))
		return
	}

	dimColor := baseColor.Alpha(0.45)
	badgeFg := EffectiveFlashLabelFg(spec)
	matchWeight := weight
	if matchWeight < GeneratedMetrics().Typography.VFWeightMedium {
		matchWeight = GeneratedMetrics().Typography.VFWeightMedium
	}
	ui.Row().Style(style.Width(style.Fill), style.MinWidth(0), style.Overflow(style.Clip), style.Gap(0), style.Align(style.Center)).Children(func() {
		pos := 0
		for i, tgt := range targets {
			start := max(pos, min(tgt.ByteOffset, len(text)))
			end := max(start, min(tgt.ByteOffset+tgt.MatchLen, len(text)))
			if start > pos {
				pre := text[pos:start]
				if pr := []rune(pre); len(pr) > 18 {
					pre = "…" + string(pr[len(pr)-14:])
				}
				ui.Text(pre).Style(style.FontSize(fontSize), style.FontWeight(weight), style.SingleLine(true), style.TextColor(dimColor))
			}
			if end > start {
				ui.Text(text[start:end]).Style(style.FontSize(fontSize), style.FontWeight(matchWeight), style.SingleLine(true), style.TextColor(baseColor))
			}
			if tgt.Label != "" {
				ui.Text("["+tgt.Label+"]").
					Key(fmt.Sprintf("flash-pill-%s-%d", sourceID, i)).
					Style(style.FontSize(max(10, fontSize-1)), style.FontWeight(style.Bold), style.SingleLine(true), style.TextColor(badgeFg), style.Background(spec.FlashLabelBg), style.BorderWidth(1), style.BorderColor(spec.UI.Border), style.Padding(0, 4), style.Radius(4))
			}
			pos = end
		}
		if pos < len(text) {
			applyTruncate(ui.Text(text[pos:]).Style(style.FontSize(fontSize), style.FontWeight(weight), style.SingleLine(true), style.MinWidth(0), style.TextColor(dimColor)))
		}
	})
}

func (app *App) renderFlashHighlightedRich(spec ThemeSpec, sourceID, text string, baseColor style.Color) bool {
	if !app.isFlashActive() || app.flashRuntime == nil || app.flashRuntime.Query() == "" {
		return false
	}
	plain := flashPlainMarkdown(text)
	targets := app.flashTargetsForSource(sourceID)
	if len(targets) == 0 {
		ui.Text(plain).Style(chatProseStyle(), style.TextColor(baseColor.Alpha(0.45)))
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
				Style: style.TextColor(dimColor),
			})
		}
		if end > start {
			spans = append(spans, ui.Span{
				Text: plain[start:end],
				Style: style.Of(style.TextColor(baseColor),
					style.FontWeight(700),
					style.Underline(true)),
			})
		}
		if tgt.Label != "" {
			spans = append(spans, ui.Span{
				Text:  "[" + tgt.Label + "]",
				Style: style.Of(style.TextColor(badgeFg), style.Background(spec.FlashLabelBg), style.FontWeight(700), style.Radius(4), style.Padding(1, 4)),
			})
		}
		pos = end
	}
	if pos < len(plain) {
		spans = append(spans, ui.Span{
			Text:  plain[pos:],
			Style: style.TextColor(dimColor),
		})
	}
	ui.Spans(spans).Style(chatProseStyle())
	return true
}

func (app *App) renderFlashStatusOverlay(_ ThemeSpec) {
	c := ui.Current()
	ui.Show(func() bool {
		app.overlayRev.Get()
		app.vimRev.Get()
		return app.isFlashActive()
	}, func() {
		ui.Overlay(func() {
			ui.Row().Key("flash-overlay-bar").
				Role(ui.RoleStatus).
				Style(
					style.Position(style.Absolute),
					style.Right(24),
					style.Bottom(34),
					style.Padding(8, 12),
					style.Gap(8),
					style.Align(style.Center),
					style.BorderWidth(1),
					style.Radius(RadiusLG),
					transitionOverlayBar().attr(),
					style.Dynamic(func() style.Attr {
						app.overlayRev.Get()
						app.themeRev.Get()
						app.vimRev.Get()
						spec := app.currentTheme()
						borderCol := spec.FlashLabelBg
						if app.flashRuntime != nil && app.flashRuntime.Query() != "" && len(app.flashRuntime.Targets()) == 0 {
							borderCol = spec.BadgeDeletion
						}
						winW := c.Size().Get().Width
						maxW := float32(520)
						if winW > 0 && winW-32 < maxW {
							maxW = max(240, winW-32)
						}
						return style.Of(
							style.MaxWidth(maxW),
							style.Background(spec.ComposerBg),
							style.BorderColor(borderCol),
							style.Shadow(style.BoxShadow{X: 0, Y: 6, Blur: 18, Spread: 0, Color: spec.Tokens.ModalShadow}),
						)
					}),
				).
				Children(func() {
					ui.Text(func() string {
						app.overlayRev.Get()
						app.shellRev.Get()
						if app.flashRuntime == nil {
							return ""
						}
						return app.msgs().FlashPrompt(app.flashRuntime.Query(), len(app.flashRuntime.Targets()))
					}).
						Style(style.FontSize(12), style.FontWeight(style.Bold), style.SingleLine(true), style.MinWidth(0), style.TextColor(style.Palette.Text)).
						TruncateMiddle()
				})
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
	app.notifyOverlay()
}

func (app *App) scheduleWhichKeyWakeup() {
	app.cancelWhichKeyTimer()
	if app.whichKeyRuntime == nil || !app.whichKeyRuntime.Enabled() {
		return
	}
	delay := app.whichKeyRuntime.Delay() + 10*time.Millisecond
	app.whichKeyMu.Lock()
	if !app.headless && app.window() != nil {
		app.whichKeyTimer = time.AfterFunc(delay, func() {
			app.whichKeyMu.Lock()
			app.whichKeyTimer = nil
			app.whichKeyMu.Unlock()
			app.postUI(app.notifyOverlay)
		})
	} else {
		app.uiCtxMu.Lock()
		c := app.uiCtx
		app.uiCtxMu.Unlock()
		if c != nil {
			app.whichKeyCancel = c.After(delay, app.notifyOverlay)
		}
	}
	app.whichKeyMu.Unlock()
}

func (app *App) cancelWhichKeyTimer() {
	app.whichKeyMu.Lock()
	if app.whichKeyTimer != nil {
		app.whichKeyTimer.Stop()
		app.whichKeyTimer = nil
	}
	if app.whichKeyCancel != nil {
		app.whichKeyCancel()
		app.whichKeyCancel = nil
	}
	app.whichKeyMu.Unlock()
}

func (app *App) renderWhichKeyOverlay(_ ThemeSpec) {
	c := ui.Current()
	ui.Show(func() bool {
		app.overlayRev.Get()
		app.vimRev.Get()
		app.shellRev.Get()
		anyModal := ensureBool(&app.pickerOpen).Get() ||
			ensureBool(&app.remoteModalOpen).Get() ||
			ensureBool(&app.archivedModalOpen).Get() ||
			ensureBool(&app.projectModalOpen).Get() ||
			ensureBool(&app.deleteConfirmOpen).Get() ||
			ensureBool(&app.accessPopoverOpen).Get() ||
			ensureBool(&app.wherePopoverOpen).Get() ||
			ensureBool(&app.modelPickerOpen).Get() ||
			ensureBool(&app.sidebarGroupMenuOpen).Get() ||
			ensureBool(&app.newThreadProjPickerOpen).Get()
		if !app.vimEnabled || app.whichKeyRuntime == nil || !app.whichKeyRuntime.Enabled() {
			return false
		}
		if anyModal || app.settingsOpen || app.securityAlert != nil || app.commandOpen || app.isFlashActive() {
			return false
		}
		if app.vim.PendingSeq() == "" {
			return false
		}
		if !app.forceWhichKey && !app.whichKeyRuntime.ShouldShow(c.Now()) {
			return false
		}
		return len(app.whichKeyRuntime.PendingHints()) > 0
	}, func() {
		ui.Overlay(func() {
			ui.Column().Key("which-key-overlay").
				Role(ui.RoleStatus).
				Style(
					style.Position(style.Absolute),
					style.Right(16),
					style.Bottom(34),
					style.Width(340),
					style.Padding(10, 12),
					style.Gap(6),
					style.BorderWidth(1),
					style.Radius(RadiusXL),
					transitionOverlayBar().attr(),
					style.Dynamic(func() style.Attr {
						app.themeRev.Get()
						spec := app.currentTheme()
						return style.Of(
							style.Background(spec.ComposerBg),
							style.BorderColor(spec.Tokens.HairlineBorder),
							style.Shadow(style.BoxShadow{X: 0, Y: 8, Blur: 24, Spread: 0, Color: spec.Tokens.ModalShadow}),
						)
					}),
				).
				Children(func() {
					ui.Text(func() string {
						app.overlayRev.Get()
						app.vimRev.Get()
						app.shellRev.Get()
						return app.msgs().WhichKeyTitle(app.vim.PendingSeq())
					}).Style(style.FontSize(12), style.FontWeight(style.Bold), style.TextColor(style.Palette.Accent))
					ui.Divider()
					ui.ScrollView().Key("which-key-scroll").Style(style.MaxHeight(360), style.Width(style.Fill)).Children(func() {
						ui.Column().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
							ui.Dynamic(func() {
								app.overlayRev.Get()
								app.vimRev.Get()
								app.shellRev.Get()
								app.themeRev.Get()
								if app.whichKeyRuntime == nil {
									return
								}
								for _, h := range app.whichKeyRuntime.PendingHints() {
									var label string
									if h.IsGroup {
										label = app.localizedWhichKeyGroup(h.GroupID, h.Key, h.Label)
									} else if !h.CustomDesc && h.ActionID != "" {
										label = app.localizedActionDesc(h.ActionID, h.Label)
									} else {
										label = h.Label
									}
									labelCol := style.Palette.Text
									if h.IsGroup {
										labelCol = style.Palette.Accent
									}
									ui.Row().Key("wk-"+h.Key).Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
										ui.Text(h.Key).
											Style(
												style.FontSize(11),
												style.FontWeight(style.Bold),
												style.MinWidth(52),
												style.TextAlign(style.Center),
												style.TextColor(style.Palette.Accent),
												style.Background(style.Palette.Accent.Alpha(0.14)),
												style.Padding(2, 6),
												style.Radius(4),
											)
										ui.Text("→").Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
										ui.Text(label).Style(style.FontSize(12), style.TextColor(labelCol), style.Grow(1), style.SingleLine(true), style.MinWidth(0)).TruncateMiddle()
									})
								}
							})
						})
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
	ensureString(&app.commandDraft).Set("")
	app.commandErr = ""
	app.commandHistIdx = -1
	app.commandCompOrigin = ""
	app.commandCompIdx = -1
	app.commandFocusPending = true
	app.vim.SetMode(vim.ModeCommand)
	app.vim.SetContext(vim.CtxGlobal)
	app.notifyOverlay()
	app.notifyVim()
}

func (app *App) closeCommandBar() {
	app.commandOpen = false
	app.commandWasFocused = false
	app.commandErr = ""
	app.commandHistIdx = -1
	app.commandCompOrigin = ""
	app.commandCompIdx = -1
	app.returnToNormalFocus(app.restoredOverlayContext())
	app.notifyOverlay()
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
		"usage",
		"archived",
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
	case "usage", "tokens", "cost":
		app.closeCommandBar()
		app.openSettings(settingsPageUsage)
		return
	case "archived", "archive":
		app.closeCommandBar()
		app.openArchivedModal()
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
				app.notifyOverlay()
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
	app.notifyOverlay()
}

func (app *App) renderCommandBar(_ ThemeSpec) {
	ui.Show(func() bool {
		app.overlayRev.Get()
		app.vimRev.Get()
		return app.vimEnabled && app.commandOpen
	}, func() {
		draftSig := ensureString(&app.commandDraft)
		ui.Overlay(func() {
			ui.Column().Key("command-bar").
				Role(ui.RoleDialog).
				Style(
					style.Position(style.Absolute),
					style.Left(16),
					style.Right(16),
					style.Bottom(32),
					style.Padding(8, 12),
					style.Gap(4),
					style.BorderWidth(1),
					style.Radius(RadiusLG),
					transitionOverlayBar().attr(),
					style.Dynamic(func() style.Attr {
						app.themeRev.Get()
						spec := app.currentTheme()
						return style.Of(
							style.Background(spec.ComposerBg),
							style.BorderColor(spec.StatusCommand),
							style.Shadow(style.BoxShadow{X: 0, Y: 6, Blur: 20, Spread: 0, Color: spec.Tokens.ModalShadow}),
						)
					}),
				).
				Children(func() {
					ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
						ui.Text(":").Style(
							style.FontSize(13),
							style.FontWeight(style.Bold),
							style.TextColor(func() style.Color {
								app.themeRev.Get()
								return app.currentTheme().StatusCommand
							}),
						)
						lastTabCompleted := ""
						inp := ui.TextInput(draftSig).
							Placeholder(func() string {
								app.shellRev.Get()
								return app.msgs().CommandBarPlaceholder()
							}).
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
										lastTabCompleted = ""
										draftSig.Set(k.Text())
										app.executeCommandLine(k.Text())
										return true
									}
								case ui.KeyUp:
									if k.Mods == 0 {
										app.commandCompOrigin = ""
										app.commandCompIdx = -1
										lastTabCompleted = ""
										if len(app.commandHistory) > 0 {
											if app.commandHistIdx < 0 {
												app.commandHistIdx = len(app.commandHistory) - 1
											} else if app.commandHistIdx > 0 {
												app.commandHistIdx--
											}
											next := app.commandHistory[app.commandHistIdx]
											draftSig.Set(next)
											if app.commandErr != "" {
												app.commandErr = ""
												app.notifyOverlay()
											}
											k.SetText(next)
										}
										return true
									}
								case ui.KeyDown:
									if k.Mods == 0 {
										app.commandCompOrigin = ""
										app.commandCompIdx = -1
										lastTabCompleted = ""
										if len(app.commandHistory) > 0 && app.commandHistIdx >= 0 {
											if app.commandHistIdx < len(app.commandHistory)-1 {
												app.commandHistIdx++
												next := app.commandHistory[app.commandHistIdx]
												draftSig.Set(next)
												if app.commandErr != "" {
													app.commandErr = ""
													app.notifyOverlay()
												}
												k.SetText(next)
											} else {
												app.commandHistIdx = -1
												draftSig.Set("")
												if app.commandErr != "" {
													app.commandErr = ""
													app.notifyOverlay()
												}
												k.SetText("")
											}
										}
										return true
									}
								case ui.KeyTab:
									if k.Mods&^ui.Shift == 0 {
										reverse := k.Mods&ui.Shift != 0
										if completed, ok := app.completeCommandInput(k.Text(), reverse); ok {
											lastTabCompleted = completed
											draftSig.Set(completed)
											if app.commandErr != "" {
												app.commandErr = ""
												app.notifyOverlay()
											}
											k.SetText(completed)
										}
										return true
									}
								default:
									app.commandCompOrigin = ""
									app.commandCompIdx = -1
									lastTabCompleted = ""
								}
								return false
							}).Key("command-input").
							Ref(&app.commandHandle).
							Label(func() string {
								app.shellRev.Get()
								return app.msgs().CommandBarPlaceholder()
							}).
							Style(style.Grow(1))

						if app.commandFocusPending {
							app.commandFocusPending = false
							inp.AutoFocus()
						}
						inp.OnFocus(func(focused bool) {
							if focused {
								app.commandWasFocused = true
								return
							}
							if app.commandWasFocused && app.commandOpen {
								app.closeCommandBar()
							}
						})
						inp.OnChange(func() {
							if lastTabCompleted != "" && draftSig.Peek() == lastTabCompleted {
								lastTabCompleted = ""
								return
							}
							lastTabCompleted = ""
							app.commandCompOrigin = ""
							app.commandCompIdx = -1
							if app.commandErr != "" {
								app.commandErr = ""
								app.notifyOverlay()
							}
						})
					})

					ui.Show(func() bool {
						app.overlayRev.Get()
						return app.commandErr != ""
					}, func() {
						ui.Text(func() string {
							app.overlayRev.Get()
							return app.commandErr
						}).Key("command-bar-error").
							Role(ui.RoleAlert).
							Style(
								style.FontSize(11),
								style.TextColor(func() style.Color {
									app.themeRev.Get()
									return app.currentTheme().BadgeDeletion
								}),
								transitionInlineBanner().attr(),
							)
					})
				})
		})
	})
}

// -----------------------------------------------------------------------------
// P1-4: Remote Hosts & Pairing QR Modal
// -----------------------------------------------------------------------------

func (app *App) openRemoteHostsModal() {
	app.capturePrevOverlayContext()
	app.dismissAllTransientOverlays(true)
	ensureBool(&app.remoteModalOpen).Set(true)
	app.remoteModalErr = ""
	app.vim.SetMode(vim.ModeOverlay)
	app.vim.SetContext(vim.CtxOverlay)
	if hid := app.bestPairingHostID(); hid != "" && app.hasLivePoolHost(hid) {
		app.refreshPairedClientsAsync(hid)
	}
	if app.activePairBundle != nil {
		app.startPairingTicker()
	}
	app.notifyOverlay()
	app.notifyVim()
}

func (app *App) closeRemoteHostsModal() {
	ensureBool(&app.remoteModalOpen).Set(false)
	app.stopPairingTicker()
	app.returnToNormalFocus(app.restoredOverlayContext())
	app.notifyOverlay()
}

func (app *App) bestPairingHostID() string {
	for _, hs := range app.hosts {
		if hs.Phase == client.PhaseLive {
			return hs.Host.ID
		}
	}
	return app.activeHostID()
}

func marshalPairingBundleForTransfer(b *protocol.PairingBundle, indent bool) ([]byte, error) {
	if b == nil {
		return nil, fmt.Errorf("pairing bundle is nil")
	}
	cp := *b
	cp.WSSCandidates = nil
	if indent {
		return json.MarshalIndent(&cp, "", "  ")
	}
	return json.Marshal(&cp)
}

func compactWSSAddressLabel(rawURL string) string {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return ""
	}
	if u, err := url.Parse(trimmed); err == nil && u.Host != "" {
		return u.Host
	}
	return trimmed
}

func (app *App) selectPairingWSSURL(wssURL string) {
	if app.activePairBundle == nil || wssURL == "" || app.activePairBundle.WSSURL == wssURL {
		return
	}
	cp := *app.activePairBundle
	cp.WSSURL = wssURL
	app.setActivePairingBundle(&cp)
}

func (app *App) setActivePairingBundle(b *protocol.PairingBundle) {
	app.activePairBundle = b
	if b == nil {
		app.activePairQR = nil
		app.stopPairingTicker()
		app.notifyOverlay()
		app.notifySettings()
		return
	}
	raw, err := marshalPairingBundleForTransfer(b, false)
	if err != nil {
		app.activePairQR = nil
		app.notifyOverlay()
		app.notifySettings()
		return
	}
	mat, err := encodeQRCode(raw)
	if err != nil {
		app.activePairQR = nil
	} else {
		app.activePairQR = mat
	}
	if ensureBool(&app.remoteModalOpen).Peek() || (app.settingsOpen && app.settingsPage == settingsPageHosts) {
		app.startPairingTicker()
	}
	app.notifyOverlay()
	app.notifySettings()
}

func (app *App) generatePairingInvite(now time.Time) {
	app.pairBundleErr = ""
	hid := app.resolvePoolHostID(app.bestPairingHostID())
	if app.pool != nil {
		if !app.hasLivePoolHost(hid) {
			app.setActivePairingBundle(nil)
			app.pairBundleErr = app.msgs().RemoteHostDisconnectedErr()
			app.notifyOverlay()
			app.notifySettings()
			return
		}
		app.notifyOverlay()
		app.notifySettings()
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
		app.notifyOverlay()
		app.notifySettings()
		return
	}
	var bundle protocol.PairingBundle
	if err := json.Unmarshal([]byte(trimmed), &bundle); err != nil {
		app.remoteModalErr = err.Error()
		app.notifyOverlay()
		app.notifySettings()
		return
	}
	if app.pool == nil {
		app.setActivePairingBundle(&bundle)
		ensureString(&app.bundleJSONDraft).Set("")
		app.remoteModalErr = ""
		app.notifyOverlay()
		app.notifySettings()
		return
	}
	host, err := app.pool.RegisterPairingBundle(bundle)
	if err != nil {
		app.remoteModalErr = app.localizeRPCError(err)
		app.notifyOverlay()
		app.notifySettings()
		return
	}
	ensureString(&app.bundleJSONDraft).Set("")
	app.remoteModalErr = ""
	app.notifyOverlay()
	app.notifySettings()
	app.bgWG.Add(1)
	go func() {
		defer app.bgWG.Done()
		ctx, cancel := context.WithTimeout(app.bgCtx, 60*time.Second)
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

func (app *App) renderRemoteHostsModal(_ ThemeSpec) {
	c := ui.Current()
	open := ensureBool(&app.remoteModalOpen)
	onSignalFall(open, func() {
		app.stopPairingTicker()
		if app.vim.Mode() == vim.ModeOverlay && !app.flashActive && app.securityAlert == nil {
			app.returnToNormalFocus(app.restoredOverlayContext())
		}
		app.notifyOverlay()
	})

	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		bundleSig := ensureString(&app.bundleJSONDraft)

		backdrop.Key("remote-modal-backdrop").Style(
			style.Padding(style.Pad(Space5)),
			transitionModalBackdrop().attr(),
			style.Background(func() style.Color {
				app.themeRev.Get()
				return app.currentTheme().Tokens.BackdropScrim
			}),
		)
		panel.Key("remote-modal-panel")
		animateModalPanelEnter(panel)
		panel.Style(
			style.Width(820),
			style.MaxWidth(style.Percent(94)),
			style.Height(580),
			style.MaxHeight(style.Percent(90)),
			style.Padding(Space4),
			style.Gap(Space3),
			style.BorderWidth(1),
			style.Radius(RadiusCard),
			style.Dynamic(func() style.Attr {
				app.themeRev.Get()
				spec := app.currentTheme()
				return style.Of(
					style.Background(spec.ComposerBg),
					style.BorderColor(spec.Tokens.HairlineBorder),
					style.Shadow(style.BoxShadow{X: 0, Y: 12, Blur: 32, Spread: 0, Color: spec.Tokens.ModalShadow}),
				)
			}),
		)

		// Header
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
			ui.Text(func() string {
				app.shellRev.Get()
				return "◎ " + app.msgs().RemoteModalTitle()
			}).Style(style.FontSize(14), style.FontWeight(style.Bold))
			ui.Spacer()
			ui.Button(func() string {
				app.shellRev.Get()
				return "✕ " + app.msgs().RemoteModalClose()
			}).Key("btn-remote-close").Style(style.Padding(4, 10)).
				OnClick(func() {
					app.closeRemoteHostsModal()
				})
		})

		ui.ScrollView().Key("remote-modal-scroll").Style(style.Grow(1), style.Width(style.Fill)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Gap(14)).Children(func() {
				// 1. Configured Hosts List
				ui.Column().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
					ui.Dynamic(func() {
						app.overlayRev.Get()
						app.settingsRev.Get()
						app.shellRev.Get()
						app.themeRev.Get()
						spec := app.currentTheme()
						m := app.msgs()
						for _, hs := range app.effectiveHosts() {
							hs := hs
							ui.Column().Key("remote-host-"+hs.Host.ID).
								Style(
									style.Width(style.Fill),
									style.Padding(8, 10),
									style.Gap(4),
									style.Background(style.Palette.Surface),
									style.BorderWidth(1),
									style.BorderColor(style.Palette.Border),
									style.Radius(8),
									transitionInteractiveColors().attr(),
								).
								Children(func() {
									ui.Row().
										Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).
										Children(func() {
											ui.Text(hs.Host.Name).Style(style.FontSize(13), style.FontWeight(style.Bold))
											ui.Text(string(hs.ActiveMode)).
												Style(
													style.FontSize(11),
													style.TextColor(style.Palette.Accent),
													style.Background(style.Palette.Accent.Alpha(0.14)),
													style.Padding(2, 6),
													style.Radius(4),
												)
											phaseColor := style.Palette.TextMuted
											phaseBg := spec.SidebarBg
											if hs.Phase == client.PhaseLive {
												phaseColor = spec.BadgeSuccess
												phaseBg = phaseColor.Alpha(0.14)
											} else if hs.Phase == client.PhaseSyncingSeq || hs.Phase == client.PhaseFallbackRelay {
												phaseColor = spec.BadgeWarning
												phaseBg = phaseColor.Alpha(0.14)
											}
											ui.Text(app.localizedPhase(hs.Phase)).
												Style(style.FontSize(11), style.FontWeight(style.Bold), style.TextColor(phaseColor), style.Background(phaseBg), style.Padding(2, 6), style.Radius(4))
											ui.Text(hs.Host.Address).
												Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.MinWidth(0), style.Grow(1)).
												TruncateMiddle().
												Tooltip(hs.Host.Address)

											if app.pool != nil {
												if hs.Host.Connected {
													ui.Button(m.RemoteHostDisconnect()).Key("btn-host-disc-" + hs.Host.ID).
														Label(m.RemoteHostDisconnectLabel(hs.Host.Name)).Style(style.Padding(3, 8)).
														OnClick(func() {
															app.bgWG.Add(1)
															go func(id string) {
																defer app.bgWG.Done()
																if err := app.pool.DisconnectHost(id); err != nil {
																	app.enqueueActionError(err)
																}
																app.poolDirty.Store(true)
																app.invalidateUI()
															}(hs.Host.ID)
														})
												} else {
													ui.Button(m.RemoteHostConnect()).Key("btn-host-conn-" + hs.Host.ID).
														Label(m.RemoteHostConnectLabel(hs.Host.Name)).Style(style.Padding(3, 8)).
														OnClick(func() {
															app.bgWG.Add(1)
															go func(id string) {
																defer app.bgWG.Done()
																ctx, cancel := context.WithTimeout(app.bgCtx, 60*time.Second)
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
														})
												}
											}
										})
									if hs.LastError != nil {
										ui.Text(app.localizeRPCError(hs.LastError)).
											Role(ui.RoleAlert).
											Style(style.FontSize(11), style.TextColor(spec.BadgeDeletion))
									}
								})
						}
					})
				})

				// 2. Import / Re-pin PairingBundle JSON (kept mounted outside dynamic sections)
				ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
					ui.TextInput(bundleSig).
						Placeholder(func() string {
							app.shellRev.Get()
							return app.msgs().RemoteBundlePlaceholder()
						}).
						OnTextKey(func(k ui.TextKey) bool {
							if k.Key == ui.KeyEscape && k.Mods == 0 {
								app.closeRemoteHostsModal()
								return true
							}
							if k.Key == ui.KeyEnter && k.Mods == 0 {
								bundleSig.Set(k.Text())
								app.importPairingBundleJSON(k.Text())
								return true
							}
							return false
						}).Key("remote-bundle-input").
						Ref(&app.bundleInputHandle).
						Label(func() string {
							app.shellRev.Get()
							return app.msgs().RemoteBundlePlaceholder()
						}).
						Style(style.Grow(1))

					ui.Button(func() string {
						app.shellRev.Get()
						return app.msgs().RemoteBundleImport()
					}).Key("btn-bundle-import").
						Disabled(func() bool {
							return strings.TrimSpace(bundleSig.Get()) == ""
						}).
						Style(style.Padding(4, 10)).
						OnClick(func() {
							app.importPairingBundleJSON(bundleSig.Peek())
						})
				})
				ui.Show(func() bool {
					app.overlayRev.Get()
					return app.remoteModalErr != ""
				}, func() {
					ui.Text(func() string {
						app.overlayRev.Get()
						return app.remoteModalErr
					}).Role(ui.RoleAlert).Style(
						style.FontSize(11),
						style.TextColor(func() style.Color {
							app.themeRev.Get()
							return app.currentTheme().BadgeDeletion
						}),
					)
				})

				// 3. Pairing QR & 5:00 Countdown
				ui.Column().
					Style(
						style.Width(style.Fill),
						style.Padding(12),
						style.Gap(10),
						style.Background(style.Palette.Surface),
						style.BorderWidth(1),
						style.BorderColor(style.Palette.Border),
						style.Radius(10),
					).
					Children(func() {
						app.renderPairingQRSection(c, false, 0)
					})

				// 4. Paired Devices List
				ui.Column().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
					ui.Text(func() string {
						app.shellRev.Get()
						return app.msgs().RemotePairedClientsTitle()
					}).Style(style.FontSize(12), style.FontWeight(style.Bold))
					ui.Dynamic(func() {
						app.overlayRev.Get()
						app.settingsRev.Get()
						app.themeRev.Get()
						app.shellRev.Get()
						spec := app.currentTheme()
						m := app.msgs()
						if len(app.pairedClients) == 0 {
							ui.Text(m.RemotePairedClientsEmpty()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
							return
						}
						for _, pc := range app.pairedClients {
							pc := pc
							ui.Row().Key("paired-client-"+pc.ID).
								Style(
									style.Width(style.Fill),
									style.Padding(6, 10),
									style.Gap(8),
									style.Align(style.Center),
									style.Background(style.Palette.Surface),
									style.BorderWidth(1),
									style.BorderColor(style.Palette.Border),
									style.Radius(6),
								).
								Children(func() {
									ui.Text(pc.ClientName).Style(style.FontSize(12), style.FontWeight(style.Bold))
									ui.Text(pc.ClientPlatform).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.Grow(1))
									if pc.Revoked {
										ui.Text(m.RemoteRevokedBadge()).
											Style(style.FontSize(11), style.FontWeight(style.Bold), style.TextColor(style.Palette.TextMuted), style.Background(spec.SidebarBg), style.Padding(2, 8), style.Radius(999))
									} else if app.pool != nil {
										ui.Button(m.RemoteRevokeDevice()).Key("btn-revoke-" + pc.ID).
											Label(m.RemoteRevokeDeviceLabel(pc.ClientName)).Style(style.Padding(3, 8)).
											OnClick(func() {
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
											})
									}
								})
						}
					})
				})
			})
		})
	})
}

type pairingBadgeKey struct {
	hasBundle bool
	preview   bool
	hasWSS    bool
	hasRelay  bool
	themeRev  uint64
	locale    string
}

type pairingBundleCardKey struct {
	bundle       *protocol.PairingBundle
	qr           *qrMatrix
	code         string
	wssURL       string
	expiresUnixN int64
	themeRev     uint64
	locale       string
}

func (app *App) renderPairingQRSection(c *ui.Context, wrapQRRow bool, rightMinWidth float32) {
	ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8), style.Wrap(true)).Children(func() {
		ui.PrimaryButton(func() string {
			app.overlayRev.Get()
			app.settingsRev.Get()
			app.pairingTickRev.Get()
			app.shellRev.Get()
			m := app.msgs()
			if app.activePairBundle != nil && app.activePairBundle.ExpiresAt.Sub(c.Now()) <= 0 {
				return m.RemoteRegeneratePairing()
			}
			return m.RemoteGeneratePairing()
		}).Key("btn-gen-pair-code").Style(style.Padding(5, 12)).
			OnClick(func() {
				app.generatePairingInvite(c.Now())
			})

		ui.DynamicOn(func() pairingBadgeKey {
			app.overlayRev.Get()
			app.settingsRev.Get()
			app.shellRev.Get()
			themeRev := app.themeRev.Get()
			b := app.activePairBundle
			if b == nil {
				return pairingBadgeKey{}
			}
			return pairingBadgeKey{
				hasBundle: true,
				preview:   app.pool == nil,
				hasWSS:    b.WSSURL != "",
				hasRelay:  b.Relay != nil,
				themeRev:  themeRev,
				locale:    app.effectiveLocale(),
			}
		}, func(k pairingBadgeKey) {
			if !k.hasBundle {
				return
			}
			spec := app.currentTheme()
			m := app.msgs()
			if k.preview {
				ui.Text(m.RemotePairingPreviewBadge()).
					Style(style.FontSize(11), style.FontWeight(style.Bold), style.TextColor(spec.BadgeWarning), style.Background(spec.BadgeWarning.Alpha(0.14)), style.Padding(2, 8), style.Radius(999))
			}
			if k.hasWSS {
				ui.Text(m.RemoteChannelDirectWSS()).
					Style(style.FontSize(11), style.FontWeight(style.Bold), style.TextColor(spec.BadgeSuccess), style.Background(spec.BadgeSuccess.Alpha(0.14)), style.Padding(2, 8), style.Radius(999))
			}
			if k.hasRelay {
				ui.Text(m.RemoteChannelRelayFallback()).
					Style(style.FontSize(11), style.FontWeight(style.Bold), style.TextColor(spec.BadgeSuccess), style.Background(spec.BadgeSuccess.Alpha(0.14)), style.Padding(2, 8), style.Radius(999))
			}
		})
	})

	ui.Show(func() bool {
		app.overlayRev.Get()
		app.settingsRev.Get()
		return app.pairBundleErr != ""
	}, func() {
		ui.Text(func() string {
			app.overlayRev.Get()
			app.settingsRev.Get()
			return app.pairBundleErr
		}).Role(ui.RoleAlert).Style(
			style.FontSize(11),
			style.TextColor(func() style.Color {
				app.themeRev.Get()
				return app.currentTheme().BadgeDeletion
			}),
		)
	})

	ui.DynamicOn(func() pairingBundleCardKey {
		app.overlayRev.Get()
		app.settingsRev.Get()
		app.shellRev.Get()
		themeRev := app.themeRev.Get()
		b := app.activePairBundle
		if b == nil {
			return pairingBundleCardKey{}
		}
		return pairingBundleCardKey{
			bundle:       b,
			qr:           app.activePairQR,
			code:         b.OneTimeCode,
			wssURL:       b.WSSURL,
			expiresUnixN: b.ExpiresAt.UnixNano(),
			themeRev:     themeRev,
			locale:       app.effectiveLocale(),
		}
	}, func(k pairingBundleCardKey) {
		if k.bundle == nil {
			return
		}
		b := k.bundle
		qr := k.qr
		spec := app.currentTheme()
		m := app.msgs()

		remainingFn := func() time.Duration {
			app.pairingTickRev.Get()
			rem := b.ExpiresAt.Sub(c.Now())
			if rem < 0 {
				return 0
			}
			return rem
		}
		expiredFn := func() bool {
			return remainingFn() <= 0
		}

		if initRem := b.ExpiresAt.Sub(c.Now()); initRem > 0 && c != nil {
			ui.OnCleanup(c.After(initRem+50*time.Millisecond, func() {
				app.bumpDomainRev(app.pairingTickRev)
			}))
		}

		ui.Watch(func() int64 {
			app.overlayRev.Get()
			app.settingsRev.Get()
			if app.pairCopyTarget == "" || app.pairCopyUntil.IsZero() {
				return 0
			}
			return app.pairCopyUntil.UnixNano()
		}, func(untilNano, _ int64) {
			if untilNano == 0 || c == nil {
				return
			}
			if d := app.pairCopyUntil.Sub(c.Now()); d > 0 {
				ui.OnCleanup(c.After(d+50*time.Millisecond, func() {
					app.notifyOverlay()
					app.notifySettings()
				}))
			}
		})

		rowAttrs := []style.Attr{
			style.Width(style.Fill),
			style.Gap(16),
			style.Align(style.Center),
		}
		if wrapQRRow {
			rowAttrs = append(rowAttrs, style.Wrap(true))
		}

		ui.Row().Style(rowAttrs...).Children(func() {
			// Procedural QR Canvas (Native MyGo Painter, zero WebView; stays mounted across 1 Hz ticks)
			qrBox := ui.Box().Key("pairing-qr-canvas").Style(style.Width(224), style.Height(224)).
				Role(ui.RoleImage).
				Label(m.RemotePairingQRLabel(b.OneTimeCode)).
				Style(style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(8), style.Align(style.Center), style.Justify(style.Center)).
				Draw(func(p *ui.Painter, r ui.Rect) {
					paintQRCode(p, r, qr, b.ExpiresAt.Sub(p.Now()) <= 0, QRForegroundColor(), QRBackgroundColor())
				})
			qrBox.Children(func() {
				ui.Show(expiredFn, func() {
					ui.Text(m.RemotePairingExpiredBadge()).
						Style(style.FontSize(12), style.FontWeight(style.Bold), style.TextColor(ContrastInk(spec.BadgeDeletion)), style.Background(spec.BadgeDeletion), style.Padding(4, 10), style.Radius(6))
				})
			})

			ui.Watch(expiredFn, func(expired, _ bool) {
				if expired {
					app.stopPairingTicker()
					qrBox.Repaint()
				}
			})

			colAttrs := []style.Attr{style.Grow(1), style.Gap(8)}
			if rightMinWidth > 0 {
				colAttrs = append(colAttrs, style.MinWidth(rightMinWidth))
			} else {
				colAttrs = append(colAttrs, style.MinWidth(0))
			}

			ui.Column().Style(colAttrs...).Children(func() {
				ui.Text(m.RemotePairingCodeLabel()).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
				ui.Row().Style(style.Align(style.Center), style.Gap(8), style.Wrap(true)).Children(func() {
					ui.Text(b.OneTimeCode).
						Style(
							style.FontSize(20),
							style.FontWeight(style.Bold),
							style.TextColor(func() style.Color {
								if expiredFn() {
									return style.Palette.TextMuted
								}
								return style.Palette.Text
							}),
							style.Background(spec.SidebarBg),
							style.BorderWidth(1),
							style.BorderColor(style.Palette.Border),
							style.Padding(6, 12),
							style.Radius(6),
						)
					ui.Button(func() string {
						app.overlayRev.Get()
						app.settingsRev.Get()
						app.shellRev.Get()
						curM := app.msgs()
						if app.pairCopyTarget == "code" && c.Now().Before(app.pairCopyUntil) {
							return curM.CopiedFeedback()
						}
						return curM.CopyLabel()
					}).Key("btn-copy-pair-code").
						Disabled(expiredFn).Style(style.Padding(4, 10)).
						OnClick(func() {
							app.writeClipboardText(b.OneTimeCode)
							app.markCopiedFeedback("code")
						})
					ui.Button(func() string {
						app.overlayRev.Get()
						app.settingsRev.Get()
						app.shellRev.Get()
						curM := app.msgs()
						if app.pairCopyTarget == "bundle" && c.Now().Before(app.pairCopyUntil) {
							return curM.CopiedFeedback()
						}
						return curM.RemoteCopyBundleJSON()
					}).Key("btn-copy-pair-bundle").
						Disabled(expiredFn).Style(style.Padding(4, 10)).
						OnClick(func() {
							if raw, err := marshalPairingBundleForTransfer(b, true); err == nil {
								app.writeClipboardText(string(raw))
								app.markCopiedFeedback("bundle")
							}
						})
				})

				if b.WSSURL != "" {
					ui.Text(b.WSSURL).
						Style(
							style.Width(style.Fill),
							style.MinWidth(0),
							style.FontSize(11),
							style.SingleLine(true),
							style.TextColor(style.Palette.TextMuted),
						).
						TruncateMiddle().
						Tooltip(b.WSSURL)
				}

				if len(b.WSSCandidates) > 1 {
					ui.Row().Style(style.Width(style.Fill), style.Gap(6), style.Wrap(true)).Children(func() {
						for idx, cand := range b.WSSCandidates {
							candURL := cand
							label := compactWSSAddressLabel(candURL)
							if label == "" {
								continue
							}
							selected := candURL == b.WSSURL
							btnAttrs := []style.Attr{
								style.FontSize(11),
								style.Padding(3, 8),
								style.Radius(RadiusPill),
								style.BorderWidth(1),
							}
							if selected {
								btnAttrs = append(btnAttrs,
									style.FontWeight(style.Bold),
									style.Background(style.Palette.Accent.Alpha(0.16)),
									style.BorderColor(style.Palette.Accent),
									style.TextColor(style.Palette.Accent),
								)
							} else {
								btnAttrs = append(btnAttrs,
									style.Background(spec.SidebarBg),
									style.BorderColor(style.Palette.Border),
									style.TextColor(style.Palette.TextMuted),
								)
							}
							ui.Button(label).
								Key("btn-pair-addr-" + strconv.Itoa(idx)).
								KeepFocus().
								Tooltip(candURL).
								Style(btnAttrs...).
								OnClick(func() {
									app.selectPairingWSSURL(candURL)
								})
						}
					})
				}

				ui.Show(expiredFn, func() {
					ui.Text(m.RemotePairingExpired()).
						Role(ui.RoleAlert).
						Style(style.FontSize(12), style.FontWeight(style.Bold), style.TextColor(spec.BadgeDeletion))
				}, func() {
					ui.Text(func() string {
						app.shellRev.Get()
						return app.msgs().RemotePairingCountdown(formatPairingCountdown(remainingFn()))
					}).Key("pair-countdown-text").
						Role(ui.RoleTimer).
						Style(style.FontSize(12), style.TextColor(style.Palette.Text)).
						ContentTransition(contentTransitionNumeric())
				})

				ui.ProgressBar(func() float64 {
					rem := remainingFn()
					p := rem.Seconds() / 300.0
					if p > 1 {
						return 1
					}
					if p < 0 {
						return 0
					}
					return p
				}).
					Style(
						style.Width(style.Fill),
						style.Height(6),
						style.TextColor(func() style.Color {
							rem := remainingFn()
							if rem <= 0 {
								return style.Palette.TextMuted
							}
							if rem < 45*time.Second {
								return spec.BadgeWarning
							}
							return style.Palette.Accent
						}),
					).
					Label(func() string {
						app.shellRev.Get()
						return app.msgs().RemotePairingCountdown(formatPairingCountdown(remainingFn()))
					})
			})
		})
	})
}

func formatPairingCountdown(d time.Duration) string {
	total := int(d.Seconds())
	if total < 0 {
		total = 0
	}
	return fmt.Sprintf("%02d:%02d", total/60, total%60)
}

func (app *App) renderActionToast(_ ThemeSpec) {
	c := ui.Current()
	ui.Show(func() bool {
		app.overlayRev.Get()
		return app.toastText != "" && app.securityAlert == nil
	}, func() {
		ui.Overlay(func() {
			ui.Row().Key("action-toast").
				Role(ui.RoleAlert).
				Style(
					style.Position(style.Absolute),
					style.Padding(8, 12),
					style.Gap(10),
					style.Align(style.Center),
					style.BorderWidth(1),
					style.Radius(RadiusLG),
					transitionToast().attr(),
					style.Dynamic(func() style.Attr {
						app.overlayRev.Get()
						app.shellRev.Get()
						app.themeRev.Get()
						app.settingsRev.Get()
						spec := app.currentTheme()
						borderCol := style.Palette.Border
						if app.toastIsError {
							borderCol = spec.BadgeDeletion.Alpha(0.75)
						}
						winW := c.Size().Get().Width
						rightW := app.rightPanelWidthSig.Get()
						if rightW <= 0 {
							rightW = app.rightPanelWidth
						}
						sideW := app.sidebarWidthSig.Get()
						if sideW <= 0 {
							sideW = app.sidebarWidth
						}
						rightOffset := float32(16)
						if app.rightPanelOpen && !app.settingsOpen && rightW > 0 && winW >= rightW+280 {
							rightOffset = rightW + 16
						}
						toastMaxW := float32(460)
						if winW > 0 {
							availW := winW - rightOffset - 16
							if app.sidebarOpen && !app.settingsOpen && sideW > 0 && availW-sideW >= 220 {
								availW -= sideW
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
						return style.Of(
							style.Top(toastTop),
							style.Right(rightOffset),
							style.MaxWidth(toastMaxW),
							style.Background(spec.ComposerBg),
							style.BorderColor(borderCol),
							style.Shadow(style.BoxShadow{X: 0, Y: 8, Blur: 22, Spread: 0, Color: spec.Tokens.ModalShadow}),
						)
					}),
				).
				Children(func() {
					ui.Text(func() string {
						app.overlayRev.Get()
						return app.toastText
					}).Style(
						style.FontSize(12),
						style.Grow(1),
						style.MinWidth(0),
						style.TextColor(func() style.Color {
							app.overlayRev.Get()
							app.themeRev.Get()
							if app.toastIsError {
								return app.currentTheme().BadgeDeletion
							}
							return style.Palette.Accent
						}),
					)
					ui.Button("✕").Key("btn-toast-dismiss").
						Label(func() string {
							app.shellRev.Get()
							return app.msgs().ToastDismissLabel()
						}).
						KeepFocus().Style(style.Padding(2, 6)).
						OnClick(func() {
							app.clearToast()
						})
				})
		})
	})
}

// -----------------------------------------------------------------------------
// P1-5: High-Risk Security Blocking Modal (Zero "Ignore risk" button)
// -----------------------------------------------------------------------------

func (app *App) renderSecurityBlockingModal(_ ThemeSpec) {
	ui.Show(func() bool {
		app.overlayRev.Get()
		return app.securityAlert != nil
	}, func() {
		ui.Overlay(func() {
			ui.Box().Key("security-modal-backdrop").
				Style(
					style.Position(style.Absolute),
					style.Left(0),
					style.Top(0),
					style.Right(0),
					style.Bottom(0),
					style.Align(style.Center),
					style.Justify(style.Center),
					style.Padding(Space5),
					transitionModalBackdrop().attr(),
					style.Background(func() style.Color {
						app.themeRev.Get()
						return app.currentTheme().Tokens.BackdropScrim
					}),
				).Modal().
				Children(func() {
					panel := ui.Column().Key("security-modal-panel").
						Role(ui.RoleAlertDialog).
						Label(func() string {
							app.shellRev.Get()
							return app.msgs().SecurityModalTitle()
						}).
						Style(
							style.Width(620),
							style.MaxWidth(style.Percent(94)),
							style.Padding(18),
							style.Gap(Space3),
							style.BorderWidth(2),
							style.Radius(RadiusCard),
							style.Dynamic(func() style.Attr {
								app.themeRev.Get()
								spec := app.currentTheme()
								return style.Of(
									style.Background(spec.ComposerBg),
									style.BorderColor(spec.BadgeDeletion),
									style.Shadow(style.BoxShadow{X: 0, Y: 14, Blur: 36, Spread: 0, Color: spec.Tokens.ModalShadow}),
								)
							}),
						)
					animateModalPanelEnter(panel).
						Children(func() {
							ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
								ui.Text(func() string {
									app.shellRev.Get()
									return "⛔ " + app.msgs().SecurityModalTitle()
								}).Style(
									style.FontSize(15),
									style.FontWeight(style.Bold),
									style.TextColor(func() style.Color {
										app.themeRev.Get()
										return app.currentTheme().BadgeDeletion
									}),
								)
							})

							ui.Text(func() string {
								app.overlayRev.Get()
								app.shellRev.Get()
								alert := app.securityAlert
								if alert == nil {
									return ""
								}
								m := app.msgs()
								if alert.ErrorCode == protocol.ErrRelayE2EEAuthFailed {
									return m.SecurityModalBodyRelay(alert.Host)
								}
								return m.SecurityModalBodyCert(alert.Host)
							}).Style(style.FontSize(12), style.TextColor(style.Palette.Text))

							ui.Column().
								Style(style.Width(style.Fill), style.Padding(10), style.Gap(6), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(8)).
								Children(func() {
									ui.Text(func() string {
										app.shellRev.Get()
										return app.msgs().SecurityExpectedLabel()
									}).Style(style.FontSize(11), style.FontWeight(style.Bold), style.TextColor(style.Palette.TextMuted))
									ui.Text(func() string {
										app.overlayRev.Get()
										if app.securityAlert == nil {
											return ""
										}
										return formatFingerprintGroups(app.securityAlert.Expected)
									}).Style(
										style.FontSize(12),
										style.TextColor(func() style.Color {
											app.themeRev.Get()
											return app.currentTheme().BadgeSuccess
										}),
									).Selectable()

									ui.Text(func() string {
										app.shellRev.Get()
										return app.msgs().SecurityActualLabel()
									}).Style(style.FontSize(11), style.FontWeight(style.Bold), style.TextColor(style.Palette.TextMuted))
									ui.Text(func() string {
										app.overlayRev.Get()
										if app.securityAlert == nil {
											return ""
										}
										return formatFingerprintGroups(app.securityAlert.Actual)
									}).Style(
										style.FontSize(12),
										style.TextColor(func() style.Color {
											app.themeRev.Get()
											return app.currentTheme().BadgeDeletion
										}),
									).Selectable()
								})

							// Hard security invariant: ONLY Re-pin or Disconnect & Close — NEVER any bypass button.
							ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Justify(style.End)).Children(func() {
								ui.Button(func() string {
									app.shellRev.Get()
									return app.msgs().SecurityActionDisconnect()
								}).Key("btn-sec-disconnect").Style(style.Padding(5, 12)).
									OnClick(func() {
										alert := app.securityAlert
										if alert != nil {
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
										}
										app.returnToNormalFocus(vim.CtxChat)
										app.notifyOverlay()
										app.notifyShell()
									})
								ui.PrimaryButton(func() string {
									app.shellRev.Get()
									return app.msgs().SecurityActionRepin()
								}).Key("btn-sec-repin").Style(style.Padding(5, 12)).
									OnClick(func() {
										if app.securityAlert != nil {
											app.dismissedSecSig = app.securityAlert.Signature
											app.securityAlert = nil
										}
										app.openSettings(settingsPageHosts)
										app.notifyOverlay()
									})
							})
						})
				})
		})
	})
}

// -----------------------------------------------------------------------------
// Delete Session Confirmation Modal
// -----------------------------------------------------------------------------

func (app *App) requestDeleteThread(th *threadItem) {
	if th == nil || app.securityAlert != nil {
		return
	}
	app.capturePrevOverlayContext()
	app.dismissAllTransientOverlays(true)
	title := strings.TrimSpace(th.Title)
	if title == "" {
		title = th.ID
	}
	app.deleteConfirmTargetID = th.ID
	app.deleteConfirmTargetTitle = title
	ensureBool(&app.deleteConfirmOpen).Set(true)
	app.vim.SetMode(vim.ModeOverlay)
	app.vim.SetContext(vim.CtxOverlay)
	app.notifyOverlay()
	app.notifyVim()
	app.notifyShell()
}

func (app *App) cancelDeleteThread() {
	if !ensureBool(&app.deleteConfirmOpen).Peek() {
		return
	}
	ensureBool(&app.deleteConfirmOpen).Set(false)
	app.deleteConfirmTargetID = ""
	app.deleteConfirmTargetTitle = ""
	app.returnToNormalFocus(app.restoredOverlayContext())
	app.notifyOverlay()
	app.notifyShell()
}

func (app *App) confirmDeleteThread() {
	if !ensureBool(&app.deleteConfirmOpen).Peek() {
		return
	}
	targetID := app.deleteConfirmTargetID
	ensureBool(&app.deleteConfirmOpen).Set(false)
	app.deleteConfirmTargetID = ""
	app.deleteConfirmTargetTitle = ""

	var target *threadItem
	for _, pg := range app.projects {
		if pg == nil {
			continue
		}
		for _, item := range pg.Threads {
			if item != nil && item.ID == targetID {
				target = item
				break
			}
		}
		if target != nil {
			break
		}
	}
	if target == nil {
		for _, item := range app.archivedThreads {
			if item != nil && item.ID == targetID {
				target = item
				break
			}
		}
	}
	if target != nil {
		app.deleteThread(target)
	}
	app.returnToNormalFocus(app.restoredOverlayContext())
	app.notifyOverlay()
	app.notifyShell()
}

func (app *App) renderDeleteSessionConfirmModal(_ ThemeSpec) {
	open := ensureBool(&app.deleteConfirmOpen)
	onSignalFall(open, func() {
		app.deleteConfirmTargetID = ""
		app.deleteConfirmTargetTitle = ""
		if app.vim.Mode() == vim.ModeOverlay && !app.flashActive && app.securityAlert == nil && !app.projectModalOpen.Peek() && !app.archivedModalOpen.Peek() {
			app.returnToNormalFocus(app.restoredOverlayContext())
		}
		app.notifyOverlay()
		app.notifyShell()
	})

	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		backdrop.Key("delete-session-modal-scrim").
			Style(
				style.Padding(Space5),
				transitionModalBackdrop().attr(),
				style.Background(func() style.Color {
					app.themeRev.Get()
					return app.currentTheme().Tokens.BackdropScrim
				}),
			).
			OnClick(func() {
				app.cancelDeleteThread()
			})
		backdrop.OverlayShortcut(0, ui.KeyEscape, func() {
			app.cancelDeleteThread()
		})

		panel.Key("delete-session-modal-panel").
			Role(ui.RoleAlertDialog).
			Label(func() string {
				app.shellRev.Get()
				return app.msgs().SessionDeleteConfirmTitle()
			}).
			Style(
				style.Width(440),
				style.MaxWidth(style.Percent(92)),
				style.Padding(20),
				style.Gap(Space4),
				style.BorderWidth(1),
				style.Radius(RadiusCard),
				style.Dynamic(func() style.Attr {
					app.themeRev.Get()
					spec := app.currentTheme()
					return style.Of(
						style.Background(spec.ComposerBg),
						style.BorderColor(spec.Tokens.HairlineBorder),
						style.Shadow(style.BoxShadow{X: 0, Y: 14, Blur: 36, Spread: 0, Color: spec.Tokens.ModalShadow}),
					)
				}),
			).
			OnClick(func() {})
		animateModalPanelEnter(panel)

		// Header row: danger icon + title
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(Space2)).Children(func() {
			ui.Box().Style(
				style.Width(30),
				style.Height(30),
				style.Radius(RadiusMD),
				style.Align(style.Center),
				style.Justify(style.Center),
				style.NoShrink(true),
				style.Background(func() style.Color {
					app.themeRev.Get()
					return app.currentTheme().Tokens.StatusFailed.Alpha(0.14)
				}),
			).Children(func() {
				ui.Icon(iconTrash2).Style(
					style.Width(16),
					style.Height(16),
					style.TextColor(func() style.Color {
						app.themeRev.Get()
						return app.currentTheme().Tokens.StatusFailed
					}),
				)
			})
			ui.Text(func() string {
				app.shellRev.Get()
				return app.msgs().SessionDeleteConfirmTitle()
			}).Style(style.FontSize(15), style.FontWeight(style.Bold), style.TextColor(style.Palette.Text), style.Grow(1), style.MinWidth(0))
		})

		// Body displaying target session title
		ui.Text(func() string {
			app.overlayRev.Get()
			app.shellRev.Get()
			title := strings.TrimSpace(app.deleteConfirmTargetTitle)
			if title == "" {
				title = app.deleteConfirmTargetID
			}
			return app.msgs().SessionDeleteConfirmBody(title)
		}).Key("delete-session-modal-body").
			Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted))

		// Action buttons: Cancel + Danger Confirm
		ui.Row().Style(style.Width(style.Fill), style.Gap(Space2), style.Justify(style.End), style.Align(style.Center)).Children(func() {
			ui.Button(func() string {
				app.shellRev.Get()
				return app.msgs().SessionDeleteConfirmCancel()
			}).Key("btn-delete-session-cancel").
				Style(
					style.Padding(6, 14),
					style.Radius(RadiusMD),
					transitionInteractiveColors().attr(),
				).
				OnClick(func() {
					app.cancelDeleteThread()
				})

			ui.Button(func() string {
				app.shellRev.Get()
				return app.msgs().SessionDeleteConfirmAction()
			}).Key("btn-delete-session-confirm").
				Style(
					style.Padding(6, 14),
					style.Radius(RadiusMD),
					style.FontWeight(style.Bold),
					style.BorderWidth(1),
					transitionInteractiveColors().attr(),
					style.Dynamic(func() style.Attr {
						app.themeRev.Get()
						spec := app.currentTheme()
						dangerBg := spec.Tokens.StatusFailed
						dangerInk := ContrastInk(dangerBg)
						return style.Of(
							style.Background(dangerBg),
							style.BorderColor(dangerBg),
							style.TextColor(dangerInk),
							style.Hover(style.Background(dangerBg.Alpha(0.88)), style.BorderColor(dangerBg.Alpha(0.88))),
							style.Pressed(style.Background(dangerBg.Alpha(0.80)), style.BorderColor(dangerBg.Alpha(0.80))),
						)
					}),
				).
				OnClick(func() {
					app.confirmDeleteThread()
				})
		})
	})
}
