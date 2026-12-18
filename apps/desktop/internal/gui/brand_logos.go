package gui

import (
	"embed"
	"strings"
	"unicode"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/pkg/protocol"
)

// Vector brand SVG logos for harnesses and upstream model providers.
// Kept separate from icons/ so Lucide monochrome stroke icons stay isolated
// from brand marks. Render via renderBrandLogo (ui.Image), never ui.Icon, so
// multi-color fills/gradients (OMP, Antigravity, Droid, model providers) are preserved
// verbatim while theme-adaptive monochrome harness marks (Codex, OpenCode)
// resolve currentColor from the element's inherited TextColor.
//
//go:embed brand_logos/*.svg
var brandLogoFS embed.FS

var brandLogoFiles = []struct {
	id   protocol.BrandID
	file string
	dst  **ui.SVG
}{
	{protocol.BrandCodex, "codex.svg", &brandLogoCodex},
	{protocol.BrandOMP, "omp.svg", &brandLogoOMP},
	{protocol.BrandOpenCode, "opencode.svg", &brandLogoOpenCode},
	{protocol.BrandAntigravity, "antigravity.svg", &brandLogoAntigravity},
	{protocol.BrandDroid, "droid.svg", &brandLogoDroid},
	{protocol.BrandOpenAI, "openai.svg", &brandLogoOpenAI},
	{protocol.BrandAnthropic, "anthropic.svg", &brandLogoAnthropic},
	{protocol.BrandGoogle, "google.svg", &brandLogoGoogle},
	{protocol.BrandXAI, "xai.svg", &brandLogoXAI},
	{protocol.BrandDeepSeek, "deepseek.svg", &brandLogoDeepSeek},
	{protocol.BrandZhipu, "zhipu.svg", &brandLogoZhipu},
	{protocol.BrandQwen, "qwen.svg", &brandLogoQwen},
	{protocol.BrandMoonshot, "moonshot.svg", &brandLogoMoonshot},
	{protocol.BrandMeta, "meta.svg", &brandLogoMeta},
	{protocol.BrandMistral, "mistral.svg", &brandLogoMistral},
	{protocol.BrandMiniMax, "minimax.svg", &brandLogoMiniMax},
	{protocol.BrandOpenRouter, "openrouter.svg", &brandLogoOpenRouter},
}

var (
	brandLogoCodex       *ui.SVG
	brandLogoOMP         *ui.SVG
	brandLogoOpenCode    *ui.SVG
	brandLogoAntigravity *ui.SVG
	brandLogoDroid       *ui.SVG
	brandLogoOpenAI      *ui.SVG
	brandLogoAnthropic   *ui.SVG
	brandLogoGoogle      *ui.SVG
	brandLogoXAI         *ui.SVG
	brandLogoDeepSeek    *ui.SVG
	brandLogoZhipu       *ui.SVG
	brandLogoQwen        *ui.SVG
	brandLogoMoonshot    *ui.SVG
	brandLogoMeta        *ui.SVG
	brandLogoMistral     *ui.SVG
	brandLogoMiniMax     *ui.SVG
	brandLogoOpenRouter  *ui.SVG

	brandLogoByID map[protocol.BrandID]*ui.SVG
)

func init() {
	brandLogoByID = make(map[protocol.BrandID]*ui.SVG, len(brandLogoFiles))
	for _, it := range brandLogoFiles {
		data, err := brandLogoFS.ReadFile("brand_logos/" + it.file)
		if err != nil {
			panic("gui: missing embedded brand logo " + it.file + ": " + err.Error())
		}
		parsed := ui.MustParseSVG(data)
		*it.dst = parsed
		brandLogoByID[it.id] = parsed
	}
}

// brandLogoSVG returns the parsed brand SVG for id, falling back to the
// OpenRouter mark when id is unknown.
func brandLogoSVG(id protocol.BrandID) *ui.SVG {
	if s := brandLogoByID[id]; s != nil {
		return s
	}
	return brandLogoOpenRouter
}

// harnessBrandLogoSVG returns the brand SVG for a harness kind.
func harnessBrandLogoSVG(kind protocol.HarnessKind) *ui.SVG {
	return brandLogoSVG(protocol.ResolveHarnessBrand(kind))
}

// modelBrandLogoSVG returns the upstream provider SVG for a model.
func modelBrandLogoSVG(mod protocol.ModelInfo, harness protocol.HarnessKind) *ui.SVG {
	return brandLogoSVG(protocol.ResolveModelBrand(mod.ID, mod.DisplayName, mod.Provider, harness))
}

// renderBrandLogo draws a vector brand logo at size×size DIPs using ui.Image so
// chromatic fills/gradients are preserved verbatim and monochrome currentColor
// marks follow the element's inherited TextColor across dark and light themes.
func renderBrandLogo(id protocol.BrandID, size float32) ui.Element {
	return ui.Image(brandLogoSVG(id)).Fit(ui.Contain).Style(style.Width(size), style.Height(size)).Style(style.NoShrink(true))
}

// hasBrandLogoSVG reports whether id has a dedicated embedded vector brand SVG.
func hasBrandLogoSVG(id protocol.BrandID) bool {
	return id != "" && brandLogoByID[id] != nil
}

// harnessBrandMonogram returns a single uppercase glyph suitable as a clean
// fallback badge when a harness has no dedicated embedded vector SVG logo.
func harnessBrandMonogram(label string, kind protocol.HarnessKind) string {
	for _, raw := range []string{label, protocol.HarnessShortLabel(kind), string(kind)} {
		for _, r := range strings.TrimSpace(raw) {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				return strings.ToUpper(string(r))
			}
		}
	}
	return "?"
}

// renderHarnessBrandBadge renders the dedicated brand SVG for brand (or kind)
// when available, and falls back to a clean letter monogram badge for newly
// plugged-in harnesses that do not ship a dedicated embedded vector SVG.
func renderHarnessBrandBadge(brand protocol.BrandID, label string, kind protocol.HarnessKind, size float32) ui.Element {
	eff := brand
	if eff == "" && kind != "" {
		eff = protocol.ResolveHarnessBrand(kind)
	}
	if hasBrandLogoSVG(eff) {
		return renderBrandLogo(eff, size)
	}
	fontSize := max(float32(9), size*0.64)
	mono := harnessBrandMonogram(label, kind)
	badge := ui.Box().
		AccessHidden(true).
		Style(
			style.Width(size),
			style.Height(size),
			style.NoShrink(true),
			style.Radius(RadiusSM),
			style.Align(style.Center),
			style.Justify(style.Center),
		)
	badge.Children(func() {
		ui.Text(mono).Style(
			style.FontSize(fontSize),
			style.FontWeight(style.Bold),
			style.SingleLine(true),
			style.TextColor(style.Palette.Text),
		)
	})
	return badge
}
