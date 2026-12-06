package gui

import (
	"io/fs"
	"strings"
	"testing"

	"github.com/xinghe98/skein/pkg/protocol"
)

// TestBrandLogosParseSupportedAndRasterizeColor verifies every colored SVG in
// brand_logos/ is registered, parses cleanly with zero unsupported SVG features,
// has a 24x24 viewBox/size, and rasterizes with non-transparent colored pixels.
func TestBrandLogosParseSupportedAndRasterizeColor(t *testing.T) {
	want := []protocol.BrandID{
		protocol.BrandCodex,
		protocol.BrandOMP,
		protocol.BrandOpenCode,
		protocol.BrandAntigravity,
		protocol.BrandOpenAI,
		protocol.BrandAnthropic,
		protocol.BrandGoogle,
		protocol.BrandXAI,
		protocol.BrandDeepSeek,
		protocol.BrandZhipu,
		protocol.BrandQwen,
		protocol.BrandMoonshot,
		protocol.BrandMeta,
		protocol.BrandMistral,
		protocol.BrandMiniMax,
		protocol.BrandOpenRouter,
	}
	if len(brandLogoFiles) != len(want) {
		t.Fatalf("brandLogoFiles has %d entries, want %d", len(brandLogoFiles), len(want))
	}

	listedFiles := make(map[string]bool, len(brandLogoFiles))
	listedIDs := make(map[protocol.BrandID]bool, len(brandLogoFiles))

	for _, it := range brandLogoFiles {
		listedFiles[it.file] = true
		listedIDs[it.id] = true

		if !it.id.Valid() {
			t.Fatalf("brand logo %s uses invalid BrandID %q", it.file, it.id)
		}
		if it.dst == nil || *it.dst == nil {
			t.Fatalf("brand logo %s was not parsed at init", it.file)
		}
		s := *it.dst
		if got := brandLogoSVG(it.id); got != s {
			t.Fatalf("brandLogoSVG(%q) returned unexpected SVG pointer", it.id)
		}
		if w, h := s.Size(); w != 24 || h != 24 {
			t.Fatalf("brand logo %s size = %vx%v, want 24x24", it.file, w, h)
		}
		if missing := s.Unsupported(); len(missing) > 0 {
			t.Fatalf("brand logo %s uses unsupported SVG features: %v", it.file, missing)
		}

		img := s.Image(24, 24, nil)
		if b := img.Bounds(); b.Dx() != 24 || b.Dy() != 24 {
			t.Fatalf("brand logo %s raster bounds = %v, want 24x24", it.file, b)
		}
		nonTransparent := 0
		colored := 0
		for y := 0; y < 24; y++ {
			for x := 0; x < 24; x++ {
				px := img.RGBAAt(x, y)
				if px.A == 0 {
					continue
				}
				nonTransparent++
				if px.R != px.G || px.G != px.B {
					colored++
				}
			}
		}
		if nonTransparent < 20 {
			t.Fatalf("brand logo %s rasterized too few visible pixels (%d)", it.file, nonTransparent)
		}
		if colored < 10 {
			t.Fatalf("brand logo %s rasterized too few colored pixels (%d / %d visible)", it.file, colored, nonTransparent)
		}
	}

	for _, id := range want {
		if !listedIDs[id] {
			t.Fatalf("canonical BrandID %q missing from brandLogoFiles", id)
		}
	}

	entries, err := fs.ReadDir(brandLogoFS, "brand_logos")
	if err != nil {
		t.Fatalf("read brand_logos dir: %v", err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".svg") && !listedFiles[e.Name()] {
			t.Fatalf("embedded brand logo %s is not registered in brandLogoFiles", e.Name())
		}
	}

	// Verify harness & model helpers and fallback.
	if harnessBrandLogoSVG(protocol.HarnessCodex) != brandLogoCodex {
		t.Fatalf("harnessBrandLogoSVG(HarnessCodex) did not return brandLogoCodex")
	}
	if harnessBrandLogoSVG(protocol.HarnessOMP) != brandLogoOMP {
		t.Fatalf("harnessBrandLogoSVG(HarnessOMP) did not return brandLogoOMP")
	}
	if harnessBrandLogoSVG(protocol.HarnessOpenCode) != brandLogoOpenCode {
		t.Fatalf("harnessBrandLogoSVG(HarnessOpenCode) did not return brandLogoOpenCode")
	}
	if harnessBrandLogoSVG(protocol.HarnessAntigravity) != brandLogoAntigravity {
		t.Fatalf("harnessBrandLogoSVG(HarnessAntigravity) did not return brandLogoAntigravity")
	}
	if brandLogoSVG(protocol.BrandID("unknown")) != brandLogoOpenRouter {
		t.Fatalf("brandLogoSVG(unknown) must fall back to brandLogoOpenRouter")
	}

	routingGrok := protocol.ModelInfo{
		ID:          "routing-group/grok-4.7",
		DisplayName: "Grok 4.7",
		Provider:    "routing group",
	}
	if got := modelBrandLogoSVG(routingGrok, protocol.HarnessOMP); got != brandLogoXAI {
		t.Fatalf("modelBrandLogoSVG(routing-group Grok 4.7) did not return brandLogoXAI")
	}
}
