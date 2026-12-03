package gui

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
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
	d := app.diagnostics[0]

	ui.Row(c.Key("diag-banner")).
		FillWidth().
		Padding(6, 14).
		Gap(10).
		AlignItems(ui.Center).
		Background(spec.BadgeWarning.Alpha(0.16)).
		BorderWidth(0, 0, 1, 0).
		BorderColor(spec.BadgeWarning.Alpha(0.65)).
		Children(func() {
			ui.Text(c, "⚠ "+m.DiagBannerTitle(d.File, max(1, d.Line), max(1, d.Column), d.Message)).
				FontSize(12).
				Bold().
				TextColor(t.Text).
				Grow(1)
			if ui.Button(c.Key("btn-diag-editor"), m.DiagOpenEditor(app.EditorDisplayName(), max(1, d.Line))).
				KeepFocus().
				Padding(3, 10).
				Clicked() {
				_ = app.OpenInEditor(d.File, max(1, d.Line))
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
	return app.flashActive && app.vim.Mode() == vim.ModeOverlay
}

func (app *App) startFlashMode() {
	sources := app.collectFlashSources()
	app.flashActive = true
	app.vim.StartFlash(sources, func(hit vim.FlashTarget) {
		app.jumpToFlashTarget(hit)
	})
	app.vim.SetContext(vim.CtxOverlay)
	app.modalRootHandle.Focus()
}

func (app *App) collectFlashSources() []vim.FlashSource {
	var sources []vim.FlashSource
	for _, pg := range app.projects {
		for _, th := range pg.Threads {
			if app.indexOfThread(th.ID) < 0 {
				continue
			}
			sources = append(sources, vim.FlashSource{
				ID:   "thread:" + th.ID,
				Text: th.Title,
			})
		}
	}
	if th := app.activeThread(); th != nil {
		for idx, msg := range th.Messages {
			if msg.Content == "" {
				continue
			}
			sources = append(sources, vim.FlashSource{
				ID:   fmt.Sprintf("msg:%d", idx),
				Text: msg.Content,
			})
		}
	}
	for i, f := range app.diffFiles {
		sources = append(sources, vim.FlashSource{
			ID:   fmt.Sprintf("file:%d", i),
			Text: f.Path,
		})
	}
	return sources
}

func (app *App) jumpToFlashTarget(hit vim.FlashTarget) {
	app.flashActive = false
	switch {
	case strings.HasPrefix(hit.SourceID, "thread:"):
		tid := strings.TrimPrefix(hit.SourceID, "thread:")
		for i, th := range app.flatThreads {
			if th.ID == tid {
				app.activeIdx = i
				app.activeThreadID = tid
				app.focusedMsgIdx = -1
				app.vim.SetActiveTarget(tid)
				app.syncActiveThreadPanels(th, app.poolSnapshotOrEmpty())
				break
			}
		}
		app.returnToNormalFocus(vim.CtxSidebar)

	case strings.HasPrefix(hit.SourceID, "msg:"):
		idxStr := strings.TrimPrefix(hit.SourceID, "msg:")
		if idx, err := strconv.Atoi(idxStr); err == nil {
			if th := app.activeThread(); th != nil && idx >= 0 && idx < len(th.Messages) {
				app.focusedMsgIdx = idx
				app.timelineList.ScrollIntoView(idx)
			}
		}
		app.returnToNormalFocus(vim.CtxTimeline)

	case strings.HasPrefix(hit.SourceID, "file:"):
		idxStr := strings.TrimPrefix(hit.SourceID, "file:")
		if idx, err := strconv.Atoi(idxStr); err == nil {
			app.selectDiffFile(idx)
			app.rightPanelOpen = true
			app.rightTab = rightTabDiff
		}
		app.returnToNormalFocus(vim.CtxDiff)

	default:
		app.returnToNormalFocus(vim.CtxChat)
	}
}

func (app *App) flashTargetsForSource(sourceID string) []vim.FlashTarget {
	if !app.isFlashActive() || app.vim.FlashQuery() == "" {
		return nil
	}
	all := app.vim.FlashTargets()
	var matched []vim.FlashTarget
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
	if !app.isFlashActive() || app.vim.FlashQuery() == "" {
		el := ui.Text(c, text).FontSize(fontSize).SingleLine().TextColor(baseColor)
		if bold {
			el.Bold()
		}
		return
	}
	targets := app.flashTargetsForSource(sourceID)
	if len(targets) == 0 {
		el := ui.Text(c, text).FontSize(fontSize).SingleLine().TextColor(baseColor.Alpha(0.38)).Opacity(0.38)
		if bold {
			el.Bold()
		}
		return
	}

	dimColor := baseColor.Alpha(0.38)
	ui.Row(c).Gap(0).AlignItems(ui.Center).Children(func() {
		pos := 0
		for i, tgt := range targets {
			start := max(pos, min(tgt.ByteOffset, len(text)))
			end := max(start, min(tgt.ByteOffset+tgt.MatchLen, len(text)))
			if start > pos {
				ui.Text(c, text[pos:start]).FontSize(fontSize).SingleLine().TextColor(dimColor)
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
					TextColor(spec.FlashLabelFg).
					Background(spec.FlashLabelBg).
					Border(1, spec.UI.Border).
					Padding(0, 4).
					Radius(4)
			}
			pos = end
		}
		if pos < len(text) {
			ui.Text(c, text[pos:]).FontSize(fontSize).SingleLine().TextColor(dimColor)
		}
	})
}

func (app *App) renderFlashHighlightedRich(c *ui.Context, spec ThemeSpec, sourceID, text string, baseColor ui.Color) bool {
	if !app.isFlashActive() || app.vim.FlashQuery() == "" {
		return false
	}
	targets := app.flashTargetsForSource(sourceID)
	if len(targets) == 0 {
		ui.Text(c, text).TextColor(baseColor.Alpha(0.38)).Opacity(0.38)
		return true
	}

	dimColor := baseColor.Alpha(0.38)
	var spans []ui.Span
	pos := 0
	for _, tgt := range targets {
		start := max(pos, min(tgt.ByteOffset, len(text)))
		end := max(start, min(tgt.ByteOffset+tgt.MatchLen, len(text)))
		if start > pos {
			spans = append(spans, ui.Span{
				Text:  text[pos:start],
				Color: dimColor,
			})
		}
		if end > start {
			spans = append(spans, ui.Span{
				Text:      text[start:end],
				Color:     baseColor,
				Weight:    700,
				Underline: true,
			})
		}
		if tgt.Label != "" {
			spans = append(spans, ui.Span{
				Text:       "[" + tgt.Label + "]",
				Color:      spec.FlashLabelFg,
				Background: spec.FlashLabelBg,
				Weight:     700,
				Radius:     4,
				PaddingX:   4,
				PaddingY:   1,
			})
		}
		pos = end
	}
	if pos < len(text) {
		spans = append(spans, ui.Span{
			Text:  text[pos:],
			Color: dimColor,
		})
	}
	ui.RichText(c, spans...)
	return true
}

func (app *App) renderFlashStatusOverlay(c *ui.Context, spec ThemeSpec) {
	if !app.isFlashActive() {
		return
	}
	t := c.Theme()
	m := app.msgs()
	ui.Overlay(c, func() {
		ui.Row(c.Key("flash-overlay-bar")).
			Absolute().
			Left(24).
			Bottom(32).
			Padding(8, 12).
			Gap(8).
			AlignItems(ui.Center).
			Background(spec.ComposerBg).
			Border(1, spec.FlashLabelBg).
			Radius(8).
			Shadow(0, 6, 18, 0, ui.RGBA(0, 0, 0, 0.30)).
			Children(func() {
				ui.Text(c, m.FlashPrompt(app.vim.FlashQuery())).
					FontSize(12).
					Bold().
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
	if app.win == nil || app.headless {
		return
	}
	delay := app.vim.WhichKeyDelay() + 10*time.Millisecond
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
	pending := app.vim.PendingSeq()
	if pending == "" {
		app.forceWhichKey = false
		return
	}
	if !app.forceWhichKey && !app.vim.ShouldShowWhichKey(c.Now()) {
		return
	}
	hints := app.vim.PendingHints()
	if len(hints) == 0 {
		return
	}
	t := c.Theme()
	m := app.msgs()

	ui.Overlay(c, func() {
		ui.Column(c.Key("which-key-overlay")).
			Absolute().
			Right(16).
			Bottom(34).
			Width(340).
			Padding(10, 12).
			Gap(6).
			Background(spec.ComposerBg).
			Border(1, t.Border).
			Radius(10).
			Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, 0.34)).
			Children(func() {
				ui.Text(c, m.WhichKeyTitle(pending)).
					FontSize(12).
					Bold().
					TextColor(t.Accent)
				ui.Divider(c)
				for _, h := range hints {
					label := h.Label
					labelCol := t.Text
					if h.IsGroup {
						labelCol = t.Accent
					}
					ui.Row(c.Key("wk-"+h.Key)).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, h.Key).
							FontSize(11).
							Bold().
							TextColor(t.Accent).
							Background(t.Accent.Alpha(0.14)).
							Padding(2, 6).
							Radius(4)
						ui.Text(c, "→").FontSize(11).TextColor(t.TextMuted)
						ui.Text(c, label).FontSize(12).TextColor(labelCol).Grow(1).SingleLine()
					})
				}
			})
	})
}

// -----------------------------------------------------------------------------
// Neovim-style :command Bar (ModeCommand)
// -----------------------------------------------------------------------------

func (app *App) openCommandBar() {
	app.commandOpen = true
	app.commandDraft = ""
	app.commandErr = ""
	app.commandFocusPending = true
	app.vim.SetMode(vim.ModeCommand)
	app.vim.SetContext(vim.CtxGlobal)
}

func (app *App) closeCommandBar() {
	app.commandOpen = false
	app.commandErr = ""
	app.returnToNormalFocus(vim.CtxChat)
}

func (app *App) executeCommandLine(raw string) {
	cmd := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), ":"))
	if cmd == "" {
		app.closeCommandBar()
		return
	}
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
	case "hosts", "remote", "pair":
		app.closeCommandBar()
		app.openRemoteHostsModal()
		return
	case "picker", "files", "threads":
		app.closeCommandBar()
		app.openPicker(pickerCatAll)
		return
	case "reload":
		app.ReloadConfigs()
		app.closeCommandBar()
		return
	case "theme":
		if arg != "" {
			app.selectThemeByName(arg)
			if app.win != nil {
				if app.currentTheme().Dark {
					mygo.Theme.SetSource(mygo.ThemeDark)
				} else {
					mygo.Theme.SetSource(mygo.ThemeLight)
				}
			}
		} else {
			_ = app.vim.Registry().Execute(vim.ActionCycleTheme, nil)
		}
		app.closeCommandBar()
		return
	case "locale", "lang":
		if arg == "zh-CN" || arg == "en-US" {
			app.localeOverride = arg
			app.localePinnedByUser = true
		} else {
			_ = app.vim.Registry().Execute(vim.ActionToggleLocale, nil)
		}
		app.closeCommandBar()
		return
	case "preset":
		if arg == string(vim.PresetColemakNEUI) {
			app.vim.SetPreset(vim.PresetColemakNEUI)
		} else if arg == string(vim.PresetQwertyHJKL) {
			app.vim.SetPreset(vim.PresetQwertyHJKL)
		} else {
			_ = app.vim.Registry().Execute(vim.ActionTogglePreset, nil)
		}
		app.closeCommandBar()
		return
	}

	if app.vim.Registry().Has(cmd) {
		app.closeCommandBar()
		_ = app.vim.Registry().Execute(cmd, nil)
		return
	}
	app.commandErr = app.msgs().CommandUnknown(cmd)
}

func (app *App) renderCommandBar(c *ui.Context, spec ThemeSpec) {
	if !app.commandOpen {
		return
	}
	m := app.msgs()
	ui.Overlay(c, func() {
		ui.Column(c.Key("command-bar")).
			Absolute().
			Left(16).
			Right(16).
			Bottom(32).
			Padding(8, 12).
			Gap(4).
			Background(spec.ComposerBg).
			Border(1, spec.StatusCommand).
			Radius(8).
			Shadow(0, 6, 20, 0, ui.RGBA(0, 0, 0, 0.35)).
			Children(func() {
				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, ":").FontSize(13).Bold().TextColor(spec.StatusCommand)
					ui.TextInput(c.Key("command-input"), &app.commandDraft).
						Bind(&app.commandHandle).
						Placeholder(m.CommandBarPlaceholder()).
						Label(m.CommandBarPlaceholder()).
						Grow(1).
						OnTextKey(func(k ui.TextKey) bool {
							if k.Key == ui.KeyEscape && k.Mods == 0 {
								app.closeCommandBar()
								return true
							}
							if k.Key == ui.KeyEnter && k.Mods == 0 {
								app.commandDraft = k.Text()
								app.executeCommandLine(app.commandDraft)
								return true
							}
							return false
						})
				})
				if app.commandFocusPending {
					app.commandFocusPending = false
					app.commandHandle.Focus(c)
				}
				if app.commandErr != "" {
					ui.Text(c, app.commandErr).FontSize(11).TextColor(spec.BadgeDeletion)
				}
			})
	})
}

// -----------------------------------------------------------------------------
// P1-4: Remote Hosts & Pairing QR Modal
// -----------------------------------------------------------------------------

func (app *App) openRemoteHostsModal() {
	app.remoteModalOpen = true
	app.remoteModalErr = ""
	app.vim.SetMode(vim.ModeOverlay)
	app.vim.SetContext(vim.CtxOverlay)
	if hid := app.bestPairingHostID(); hid != "" && app.hasLivePoolHost(hid) {
		app.refreshPairedClientsAsync(hid)
	}
}

func (app *App) closeRemoteHostsModal() {
	app.remoteModalOpen = false
	app.returnToNormalFocus(vim.CtxChat)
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
}

func (app *App) generatePairingInvite(now time.Time) {
	app.pairBundleErr = ""
	hid := app.resolvePoolHostID(app.bestPairingHostID())
	if app.pool != nil && app.hasLivePoolHost(hid) {
		app.bgWG.Add(1)
		go func() {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 5*time.Second)
			defer cancel()
			bundle, err := app.pool.CreatePairInvite(ctx, hid)
			app.poolMu.Lock()
			if err != nil {
				app.pendingPairBundle = nil
				app.pendingPairBundleErr = err.Error()
			} else {
				cp := bundle
				app.pendingPairBundle = &cp
				app.pendingPairBundleErr = ""
			}
			app.hasPendingPairBundle = true
			app.poolMu.Unlock()
			app.poolDirty.Store(true)
			if app.win != nil {
				app.win.Invalidate()
			}
		}()
		return
	}

	// Deterministic local/headless preview bundle when no live host is connected.
	app.previewPairSeq++
	code := fmt.Sprintf("SKN-%04d-%04d", 4820+app.previewPairSeq, 1030+app.previewPairSeq*7)
	b := &protocol.PairingBundle{
		SchemaVersion:         protocol.SchemaVersion,
		HostName:              "devbox",
		WSSURL:                "wss://100.84.12.9:49280/ws",
		CertFingerprintSHA256: "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		Relay: &protocol.RelayEndpoint{
			RelayURL:            "wss://relay.example.net/v1/route",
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
		app.remoteModalErr = err.Error()
		return
	}
	app.bundleJSONDraft = ""
	app.remoteModalErr = ""
	app.bgWG.Add(1)
	go func() {
		defer app.bgWG.Done()
		ctx, cancel := context.WithTimeout(app.bgCtx, 8*time.Second)
		defer cancel()
		_ = app.pool.ConnectHost(ctx, host.ID)
		app.refreshHostWorkspace(app.bgCtx, host.ID)
	}()
}

func (app *App) renderRemoteHostsModal(c *ui.Context, spec ThemeSpec) {
	if !app.remoteModalOpen {
		if app.remoteModalWasOpen {
			app.remoteModalWasOpen = false
			if app.vim.Mode() == vim.ModeOverlay && !app.flashActive {
				app.returnToNormalFocus(vim.CtxChat)
			}
		}
		return
	}
	app.remoteModalWasOpen = true
	t := c.Theme()
	m := app.msgs()

	dlg := ui.DialogBase(c, &app.remoteModalOpen, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, 0.50)).Padding(24)
		panel.Width(820).
			MaxWidthPercent(94).
			Height(580).
			MaxHeightPercent(90).
			Padding(16).
			Gap(12).
			Background(spec.ComposerBg).
			Border(1, t.Border).
			Radius(12).
			Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, 0.36)).
			Children(func() {
				// Header
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Text(c, "◎ "+m.RemoteModalTitle()).FontSize(14).Bold()
					ui.Text(c, m.SidebarZeroTelemetry()).
						FontSize(11).
						Bold().
						TextColor(spec.BadgeSuccess).
						Background(spec.BadgeSuccess.Alpha(0.14)).
						Padding(2, 8).
						Radius(999)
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
								ui.Row(c.Key("remote-host-"+hs.Host.ID)).
									FillWidth().
									Padding(8, 10).
									Gap(8).
									AlignItems(ui.Center).
									Background(t.Surface).
									Border(1, t.Border).
									Radius(8).
									Children(func() {
										ui.Text(c, hs.Host.Name).FontSize(13).Bold()
										ui.Text(c, string(hs.ActiveMode)).
											FontSize(11).
											TextColor(t.Accent).
											Background(t.Accent.Alpha(0.14)).
											Padding(2, 6).
											Radius(4)
										phaseColor := t.TextMuted
										if hs.Phase == client.PhaseLive {
											phaseColor = spec.BadgeSuccess
										} else if hs.Phase == client.PhaseSyncingSeq || hs.Phase == client.PhaseFallbackRelay {
											phaseColor = spec.BadgeWarning
										}
										ui.Text(c, app.localizedPhase(hs.Phase)).
											FontSize(11).
											Bold().
											TextColor(phaseColor).
											Background(phaseColor.Alpha(0.14)).
											Padding(2, 6).
											Radius(4)
										ui.Text(c, hs.Host.Address).FontSize(11).TextColor(t.TextMuted).SingleLine().Grow(1)
										if app.pool != nil {
											if hs.Host.Connected {
												if ui.Button(c.Key("btn-host-disc-"+hs.Host.ID), m.RemoteHostDisconnect()).
													Padding(3, 8).
													Clicked() {
													go func(id string) { _ = app.pool.DisconnectHost(id) }(hs.Host.ID)
												}
											} else {
												if ui.Button(c.Key("btn-host-conn-"+hs.Host.ID), m.RemoteHostConnect()).
													Padding(3, 8).
													Clicked() {
													go func(id string) {
														ctx, cancel := context.WithTimeout(app.bgCtx, 8*time.Second)
														defer cancel()
														_ = app.pool.ConnectHost(ctx, id)
														app.refreshHostWorkspace(app.bgCtx, id)
													}(hs.Host.ID)
												}
											}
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
								Grow(1)
							if ui.Button(c.Key("btn-bundle-import"), m.RemoteBundleImport()).
								Disabled(strings.TrimSpace(app.bundleJSONDraft) == "").
								Padding(4, 10).
								Clicked() {
								app.importPairingBundleJSON(app.bundleJSONDraft)
							}
						})
						if app.remoteModalErr != "" {
							ui.Text(c, app.remoteModalErr).FontSize(11).TextColor(spec.BadgeDeletion)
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
								ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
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
									ui.Text(c, app.pairBundleErr).FontSize(11).TextColor(spec.BadgeDeletion)
								}

								if app.activePairBundle != nil {
									b := app.activePairBundle
									rem := b.ExpiresAt.Sub(c.Now())
									expired := rem <= 0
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
											Size(148, 148).
											Role(ui.RoleImage).
											Label(m.RemotePairingQRLabel(b.OneTimeCode)).
											Border(1, t.Border).
											Radius(8).
											Draw(func(p *ui.Painter, r ui.Rect) {
												paintQRCode(p, r, qr, expired, ui.Hex("#111318"), ui.Hex("#ffffff"))
											})
										if expired {
											qrBox.Opacity(0.42)
										}

										ui.Column(c).Grow(1).Gap(8).Children(func() {
											ui.Text(c, m.RemotePairingCodeLabel()).FontSize(11).TextColor(t.TextMuted)
											ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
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
												if ui.Button(c.Key("btn-copy-pair-code"), m.CopyLabel()).
													Disabled(expired).
													Padding(4, 10).
													Clicked() {
													if app.win != nil && !app.headless {
														mygo.Clipboard.WriteText(b.OneTimeCode)
													}
												}
											})

											if expired {
												ui.Text(c, m.RemotePairingExpired()).
													FontSize(12).
													Bold().
													TextColor(spec.BadgeDeletion)
											} else {
												ui.Text(c, m.RemotePairingCountdown(formatPairingCountdown(rem))).
													FontSize(12).
													TextColor(t.Text)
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
											if !pc.Revoked && app.pool != nil {
												if ui.Button(c.Key("btn-revoke-"+pc.ID), m.RemoteRevokeDevice()).
													Padding(3, 8).
													Clicked() {
													hid := app.bestPairingHostID()
													go func(hostID, clientID string) {
														ctx, cancel := context.WithTimeout(app.bgCtx, 5*time.Second)
														defer cancel()
														_ = app.pool.RevokePairedClient(ctx, hostID, clientID)
														app.refreshPairedClientsAsync(hostID)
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
		app.remoteModalWasOpen = false
		app.returnToNormalFocus(vim.CtxChat)
	}
}

func formatPairingCountdown(d time.Duration) string {
	total := int(d.Seconds())
	if total < 0 {
		total = 0
	}
	return fmt.Sprintf("%02d:%02d", total/60, total%60)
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
			Background(ui.RGBA(0, 0, 0, 0.65)).
			Padding(24).
			Children(func() {
				ui.Column(c.Key("security-modal-panel")).
					Role(ui.RoleDialog).
					Width(620).
					MaxWidthPercent(94).
					Padding(18).
					Gap(12).
					Background(spec.ComposerBg).
					Border(2, spec.BadgeDeletion).
					Radius(12).
					Shadow(0, 14, 36, 0, ui.RGBA(0, 0, 0, 0.45)).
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
									go func() { _ = app.pool.DisconnectHost(hid) }()
								}
							}
							if ui.PrimaryButton(c.Key("btn-sec-repin"), m.SecurityActionRepin()).
								Padding(5, 12).
								Clicked() {
								app.dismissedSecSig = alert.Signature
								app.securityAlert = nil
								app.openRemoteHostsModal()
							}
						})
					})
			})
	})
}
