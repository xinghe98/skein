package gui

import (
	"math"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/apps/desktop/locales"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	composerContextBarHeightNormal   float32 = 2.5
	composerContextBarHeightElevated float32 = 3.0
	composerContextBarMinFillW       float32 = 4.0
)

// ContextUsageLevelColor maps a canonical Layer 1 ContextUsageLevel onto its
// WCAG AA semantic token from ThemeSpec without any raw color literals.
func ContextUsageLevelColor(spec ThemeSpec, level client.ContextUsageLevel) style.Color {
	switch level {
	case client.ContextLevelCritical:
		if spec.Tokens.StatusFailed.IsSet() {
			return spec.Tokens.StatusFailed
		}
		if spec.BadgeDeletion.IsSet() {
			return spec.BadgeDeletion
		}
	case client.ContextLevelWarning:
		if spec.Tokens.StatusApproval.IsSet() {
			return spec.Tokens.StatusApproval
		}
		if spec.BadgeWarning.IsSet() {
			return spec.BadgeWarning
		}
	default:
		if spec.Tokens.StatusDone.IsSet() {
			return spec.Tokens.StatusDone
		}
		if spec.BadgeSuccess.IsSet() {
			return spec.BadgeSuccess
		}
	}
	if spec.UI != nil && spec.UI.Accent.IsSet() {
		return spec.UI.Accent
	}
	return style.Palette.Accent
}

// drawComposerTopEdgeContextBar paints the OMP-in-Term style context window
// progress bar flush along the flat top rim of the composer card between its
// rounded top-left and top-right corners.
func drawComposerTopEdgeContextBar(
	p *ui.Painter,
	r ui.Rect,
	usage *client.ContextWindowUsage,
	spec ThemeSpec,
	inset float32,
) {
	if p == nil || !usage.Valid() || r.W <= 4 || r.H <= 4 {
		return
	}
	effInset := inset
	if effInset < 0 {
		effInset = 0
	}
	if r.W <= 2*effInset+8 {
		effInset = max(float32(0), r.W*0.12)
	}
	trackX := r.X + effInset
	trackW := r.W - 2*effInset
	if trackW <= 2 {
		return
	}

	barH := composerContextBarHeightNormal
	if usage.Level != client.ContextLevelNormal {
		barH = composerContextBarHeightElevated
	}
	radius := barH * 0.5
	trackY := r.Y

	trackCol := resolvePainterColor(p, spec.Tokens.HairlineBorder)
	p.Fill(ui.Rect{X: trackX, Y: trackY, W: trackW, H: barH}, trackCol, radius)

	if usage.UsedTokens <= 0 {
		return
	}
	ratio := float32(usage.Ratio)
	if ratio < 0 {
		ratio = 0
	} else if ratio > 1 {
		ratio = 1
	}
	fillW := trackW * ratio
	if fillW < composerContextBarMinFillW {
		fillW = composerContextBarMinFillW
	}
	if fillW > trackW {
		fillW = trackW
	}
	fillCol := resolvePainterColor(p, ContextUsageLevelColor(spec, usage.Level))
	p.Fill(ui.Rect{X: trackX, Y: trackY, W: fillW, H: barH}, fillCol, radius)
}

func (app *App) contextUsageHarnessesForHost(hostID string) []protocol.HarnessInfo {
	if hs, ok := app.hostStateForID(hostID); ok && len(hs.Harnesses) > 0 {
		return hs.Harnesses
	}
	return app.harnessCatalogForHost(hostID)
}

// activeComposerContextUsage resolves the context window occupancy for the
// active composer target:
//   - Active thread: uses the projected th.ContextUsage, immediately recomputing
//     the denominator against the currently selected model & host catalog if
//     th.ModelLabel switched before the next daemon snapshot arrives (and
//     falling back to a 0% baseline when the thread has no turns yet).
//   - Draft mode (activeProject != nil, activeThread == nil): resolves a 0%
//     baseline from the selected or default model's maximum context window.
func (app *App) activeComposerContextUsage() *client.ContextWindowUsage {
	th := app.activeThread()
	if th != nil {
		harnesses := app.contextUsageHarnessesForHost(th.HostID)
		activeModel := strings.TrimSpace(th.ModelLabel)
		if strings.EqualFold(activeModel, string(th.Harness)) {
			activeModel = ""
		}

		if th.ContextUsage.Valid() {
			u := th.ContextUsage
			maxTokens := client.ResolveModelContextWindow(
				th.Harness,
				activeModel,
				harnesses,
				u.MaxTokens,
				u.ModelID,
			)
			if maxTokens <= 0 {
				return u.Clone()
			}
			effectiveModel := activeModel
			if effectiveModel == "" {
				effectiveModel = strings.TrimSpace(u.ModelID)
			}
			if maxTokens != u.MaxTokens || (effectiveModel != "" && !strings.EqualFold(effectiveModel, strings.TrimSpace(u.ModelID))) {
				return client.BuildContextWindowUsage(u.UsedTokens, maxTokens, effectiveModel, u.IsEstimated, u.IsLive)
			}
			return u.Clone()
		}

		if activeModel == "" {
			_, mod := app.resolveActiveModelInfo(th)
			if mid := strings.TrimSpace(mod.ID); mid != "" && !strings.EqualFold(mid, string(th.Harness)) {
				activeModel = mid
			}
		}
		maxTokens := client.ResolveModelContextWindow(th.Harness, activeModel, harnesses, 0, "")
		if maxTokens <= 0 {
			return nil
		}
		return client.BuildContextWindowUsage(0, maxTokens, activeModel, false, false)
	}

	// Draft mode: show a 0% baseline against the selected/default model's context limit.
	if app.activeProject() == nil {
		return nil
	}
	hostID := app.effectiveComposerHostID()
	harness := app.effectiveComposerHarness()
	harnesses := app.contextUsageHarnessesForHost(hostID)
	_, mod := app.resolveActiveModelInfo(nil)
	modelID := strings.TrimSpace(mod.ID)
	if strings.EqualFold(modelID, string(harness)) {
		modelID = ""
	}
	if modelID == "" {
		modelID = strings.TrimSpace(app.draftModel)
	}
	maxTokens := mod.ContextWindow
	if maxTokens <= 0 {
		maxTokens = client.ResolveModelContextWindow(harness, modelID, harnesses, 0, "")
	}
	if maxTokens <= 0 && modelID != "" {
		maxTokens = protocol.LookupModelContextWindow(modelID)
	}
	if maxTokens <= 0 {
		return nil
	}
	return client.BuildContextWindowUsage(0, maxTokens, modelID, false, false)
}

func formatComposerContextTooltip(usage *client.ContextWindowUsage, locale string) string {
	if !usage.Valid() {
		return ""
	}
	msgs := locales.In(locale)
	prefix := ""
	if usage.IsEstimated && usage.UsedTokens > 0 {
		prefix = "~"
	}
	pctStr := prefix + client.FormatContextUsagePercent(usage.Percent)
	usedStr := prefix + client.FormatCompactTokensForLocale(usage.UsedTokens, locale)
	maxStr := client.FormatCompactTokensForLocale(usage.MaxTokens, locale)
	remStr := prefix + client.FormatCompactTokensForLocale(usage.RemainingTokens(), locale)
	if modelID := strings.TrimSpace(usage.ModelID); modelID != "" {
		return msgs.ComposerContextWindowTooltipWithModel(pctStr, usedStr, maxStr, remStr, modelID)
	}
	return msgs.ComposerContextWindowTooltip(pctStr, usedStr, maxStr, remStr)
}

func formatComposerContextBreakdownParts(usage *client.ContextWindowUsage, locale string) []string {
	if !usage.Valid() {
		return nil
	}
	msgs := locales.In(locale)
	prefix := ""
	if usage.IsEstimated && usage.UsedTokens > 0 {
		prefix = "~"
	}
	usedStr := prefix + client.FormatCompactTokensForLocale(usage.UsedTokens, locale)
	maxStr := client.FormatCompactTokensForLocale(usage.MaxTokens, locale)
	remStr := prefix + client.FormatCompactTokensForLocale(usage.RemainingTokens(), locale)
	return []string{
		msgs.ComposerContextWindowUsed(usedStr),
		msgs.ComposerContextWindowLimit(maxStr),
		msgs.ComposerContextWindowRemaining(remStr),
	}
}

type composerContextUsageKey struct {
	valid       bool
	usedTokens  int64
	maxTokens   int64
	pctTenths   int64
	level       client.ContextUsageLevel
	modelID     string
	isEstimated bool
	isLive      bool
	locale      string
	themeRev    uint64
}

func (app *App) resolveComposerContextUsageKey() composerContextUsageKey {
	app.composerRev.Get()
	app.timelineRev.Get()
	app.sidebarRev.Get()
	app.shellRev.Get()
	tRev := app.themeRev.Get()
	loc := app.effectiveLocale()
	u := app.activeComposerContextUsage()
	if !u.Valid() {
		return composerContextUsageKey{locale: loc, themeRev: tRev}
	}
	pctTenths := int64(math.Round(u.Percent * 10.0))
	if pctTenths < 0 {
		pctTenths = 0
	}
	return composerContextUsageKey{
		valid:       true,
		usedTokens:  u.UsedTokens,
		maxTokens:   u.MaxTokens,
		pctTenths:   pctTenths,
		level:       u.Level,
		modelID:     u.ModelID,
		isEstimated: u.IsEstimated,
		isLive:      u.IsLive,
		locale:      loc,
		themeRev:    tRev,
	}
}

func composerContextUsageFromKey(k composerContextUsageKey) *client.ContextWindowUsage {
	if !k.valid || k.maxTokens <= 0 {
		return nil
	}
	u := client.BuildContextWindowUsage(k.usedTokens, k.maxTokens, k.modelID, k.isEstimated, k.isLive)
	if u != nil {
		u.Percent = float64(k.pctTenths) / 10.0
		u.Level = k.level
	}
	return u
}

// renderComposerContextReadout renders the whisper-quiet OMP-style tabular
// context window readout chip inside the composer bottom action row (zero
// vertical layout overhead; clicking toggles the inline breakdown strip).
func (app *App) renderComposerContextReadout(expanded *ui.Signal[bool]) {
	readUsage := func() (*client.ContextWindowUsage, string, string) {
		app.composerRev.Get()
		app.timelineRev.Get()
		app.sidebarRev.Get()
		app.shellRev.Get()
		app.themeRev.Get()
		app.settingsRev.Get()
		loc := app.effectiveLocale()
		u := app.activeComposerContextUsage()
		if !u.Valid() {
			return nil, "", loc
		}
		readout := client.FormatContextUsagePercentReadout(u)
		if readout == "" {
			return nil, "", loc
		}
		return u, readout, loc
	}

	ui.Show(func() bool {
		u, _, _ := readUsage()
		return u != nil
	}, func() {
		ui.ButtonBase().Key("composer-context-usage").
			Role(ui.RoleButton).
			Group().
			Label(func() string {
				u, readout, loc := readUsage()
				if u == nil {
					return ""
				}
				return locales.In(loc).ComposerContextWindowTitle() + " · " + readout
			}).
			Tooltip(func() string {
				u, _, loc := readUsage()
				if u == nil {
					return ""
				}
				return formatComposerContextTooltip(u, loc)
			}).
			KeepFocus().
			TabStop(false).
			Expanded(func() bool { return expanded.Get() }).
			Style(
				style.NoShrink(true),
				style.Align(style.Center),
				style.Gap(Space1),
				style.Padding(SpaceHair, SpaceTight),
				style.Radius(RadiusSM),
				style.Cursor(style.CursorPointer),
				transitionInteractiveColors().attr(),
				style.Dynamic(func() style.Attr {
					app.themeRev.Get()
					spec := app.currentTheme()
					return style.Of(
						style.Background(spec.Transparent),
						style.Hover(style.Background(style.Palette.SurfaceHover)),
						style.Pressed(style.Background(spec.Tokens.MenuSelectedBg)),
					)
				}),
			).
			OnClick(func() {
				expanded.Set(!expanded.Peek())
			}).
			Children(func() {
				ui.Box().Style(
					style.Width(5),
					style.Height(5),
					style.Radius(RadiusPill),
					style.NoShrink(true),
					style.Background(func() style.Color {
						u, _, _ := readUsage()
						spec := app.currentTheme()
						level := client.ContextLevelNormal
						if u != nil {
							level = u.Level
						}
						return ContextUsageLevelColor(spec, level)
					}),
				)
				ui.Text(func() string {
					_, readout, _ := readUsage()
					return readout
				}).Style(
					style.Font(platformChatFont()),
					style.FontSize(10.5),
					style.FontFeatures("tnum"),
					style.SingleLine(true),
					style.NoShrink(true),
					style.Dynamic(func() style.Attr {
						u, _, _ := readUsage()
						spec := app.currentTheme()
						level := client.ContextLevelNormal
						if u != nil {
							level = u.Level
						}
						switch level {
						case client.ContextLevelCritical:
							return style.Of(
								style.FontWeight(600),
								style.TextColor(ContextUsageLevelColor(spec, client.ContextLevelCritical)),
							)
						case client.ContextLevelWarning:
							return style.Of(
								style.FontWeight(500),
								style.TextColor(ContextUsageLevelColor(spec, client.ContextLevelWarning)),
							)
						default:
							return style.Of(
								style.TextColor(style.Palette.TextMuted),
								style.GroupHover(style.TextColor(style.Palette.Text)),
								style.GroupPressed(style.TextColor(style.Palette.Text)),
							)
						}
					}),
				)
			})
	})
}

func (app *App) renderComposerContextDetailDrawer(expanded *ui.Signal[bool]) {
	ui.Show(func() bool { return expanded.Get() }, func() {
		ui.DynamicOn(func() composerContextUsageKey {
			return app.resolveComposerContextUsageKey()
		}, func(k composerContextUsageKey) {
			usage := composerContextUsageFromKey(k)
			if !usage.Valid() {
				return
			}
			parts := formatComposerContextBreakdownParts(usage, k.locale)
			if len(parts) == 0 {
				return
			}
			spec := app.currentTheme()
			ui.Row().Key("composer-context-detail").
				Style(
					style.Width(style.Fill),
					style.Wrap(true),
					style.Align(style.Center),
					style.Gap(SpaceTight),
					style.Padding(Space1, Space2),
					style.Radius(RadiusMD),
					transitionDisclosureBody().attr(),
					style.Background(spec.Tokens.TrayBg),
					style.BorderWidth(1),
					style.BorderColor(spec.Tokens.HairlineBorder),
				).
				Children(func() {
					for i, part := range parts {
						if i > 0 {
							ui.Text("·").Style(
								style.FontSize(10.5),
								style.SingleLine(true),
								style.NoShrink(true),
								style.TextColor(style.Palette.TextMuted),
							)
						}
						ui.Text(part).Style(
							style.Font(platformChatFont()),
							style.FontSize(10.5),
							style.FontFeatures("tnum"),
							style.SingleLine(true),
							style.NoShrink(true),
							style.TextColor(style.Palette.TextMuted),
						)
					}
					if modelID := strings.TrimSpace(usage.ModelID); modelID != "" {
						ui.Text("·").Style(
							style.FontSize(10.5),
							style.SingleLine(true),
							style.NoShrink(true),
							style.TextColor(style.Palette.TextMuted),
						)
						ui.Text(modelID).Style(
							style.Font("monospace"),
							style.FontSize(10.5),
							style.SingleLine(true),
							style.MinWidth(0),
							style.TextColor(style.Palette.TextMuted),
						).TruncateMiddle()
					}
				})
		})
	})
}
