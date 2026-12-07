package gui

import (
	"embed"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/pkg/protocol"
)

// Multi-color brand SVG logos for harnesses and upstream model providers.
// Kept separate from icons/ so Lucide monochrome currentColor rules stay
// isolated from colored vector marks. Render via renderBrandLogo (ui.Image),
// never ui.Icon, to preserve full RGB and gradient colors.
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

// brandLogoSVG returns the parsed colored SVG for id, falling back to the
// OpenRouter mark when id is unknown.
func brandLogoSVG(id protocol.BrandID) *ui.SVG {
	if s := brandLogoByID[id]; s != nil {
		return s
	}
	return brandLogoOpenRouter
}

// harnessBrandLogoSVG returns the colored brand SVG for a harness kind.
func harnessBrandLogoSVG(kind protocol.HarnessKind) *ui.SVG {
	return brandLogoSVG(protocol.ResolveHarnessBrand(kind))
}

// modelBrandLogoSVG returns the colored upstream provider SVG for a model.
func modelBrandLogoSVG(mod protocol.ModelInfo, harness protocol.HarnessKind) *ui.SVG {
	return brandLogoSVG(protocol.ResolveModelBrand(mod.ID, mod.DisplayName, mod.Provider, harness))
}

// renderBrandLogo draws a colored vector brand logo at size×size DIPs using
// ui.Image so all brand fills and gradients are preserved verbatim.
func renderBrandLogo(id protocol.BrandID, size float32) ui.Element {
	return ui.Image(brandLogoSVG(id)).Fit(ui.Contain).Style(style.Width(size), style.Height(size)).Style(style.NoShrink(true))
}
