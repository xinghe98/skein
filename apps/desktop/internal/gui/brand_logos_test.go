package gui

import (
	"bytes"
	"image/color"
	"io/fs"
	"strings"
	"testing"

	"github.com/xinghe98/skein/pkg/protocol"
)

// TestBrandLogosParseSupportedAndRasterizeColor verifies every SVG in
// brand_logos/ is registered, parses cleanly with zero unsupported SVG features,
// has a 24x24 viewBox/size, and rasterizes accurately — both theme-adaptive
// monochrome currentColor harness marks (Codex, OpenCode) and chromatic brand
// marks (OMP, Antigravity, Droid, and all upstream model providers).
func TestBrandLogosParseSupportedAndRasterizeColor(t *testing.T) {
	want := []protocol.BrandID{
		protocol.BrandCodex,
		protocol.BrandOMP,
		protocol.BrandOpenCode,
		protocol.BrandAntigravity,
		protocol.BrandDroid,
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

	monochromeCurrentColor := map[protocol.BrandID]bool{
		protocol.BrandCodex:    true,
		protocol.BrandOpenCode: true,
	}
	lightInk := color.NRGBA{R: 235, G: 235, B: 240, A: 255}
	darkInk := color.NRGBA{R: 24, G: 24, B: 27, A: 255}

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

		if monochromeCurrentColor[it.id] {
			lightImg := s.Image(24, 24, lightInk)
			darkImg := s.Image(24, 24, darkInk)
			if b := lightImg.Bounds(); b.Dx() != 24 || b.Dy() != 24 {
				t.Fatalf("brand logo %s light raster bounds = %v, want 24x24", it.file, b)
			}
			if b := darkImg.Bounds(); b.Dx() != 24 || b.Dy() != 24 {
				t.Fatalf("brand logo %s dark raster bounds = %v, want 24x24", it.file, b)
			}
			if bytes.Equal(lightImg.Pix, darkImg.Pix) {
				t.Fatalf("monochrome brand logo %s did not respond to currentColor", it.file)
			}

			lightVisible, lightBright := 0, 0
			darkVisible, darkLow := 0, 0
			opaqueFrame, translucentInner := 0, 0
			for y := 0; y < 24; y++ {
				for x := 0; x < 24; x++ {
					lpx := lightImg.RGBAAt(x, y)
					if lpx.A > 0 {
						lightVisible++
						if lpx.A >= 200 && lpx.R >= 180 && lpx.G >= 180 && lpx.B >= 180 {
							lightBright++
						}
						if lpx.A >= 240 {
							opaqueFrame++
						} else if lpx.A >= 40 && lpx.A <= 110 {
							translucentInner++
						}
					}
					dpx := darkImg.RGBAAt(x, y)
					if dpx.A > 0 {
						darkVisible++
						if dpx.A >= 200 && dpx.R <= 50 && dpx.G <= 50 && dpx.B <= 50 {
							darkLow++
						}
					}
				}
			}
			if lightVisible < 20 || darkVisible < 20 {
				t.Fatalf("monochrome brand logo %s rasterized too few visible pixels (light=%d, dark=%d)", it.file, lightVisible, darkVisible)
			}
			if lightBright < 20 {
				t.Fatalf("monochrome brand logo %s did not tint bright under lightInk (%d bright pixels)", it.file, lightBright)
			}
			if darkLow < 20 {
				t.Fatalf("monochrome brand logo %s did not tint dark under darkInk (%d dark pixels)", it.file, darkLow)
			}
			if it.id == protocol.BrandOpenCode {
				if opaqueFrame < 20 || translucentInner < 10 {
					t.Fatalf("opencode.svg missing expected two-tone opacity layers (opaqueFrame=%d, translucentInner=%d)", opaqueFrame, translucentInner)
				}
			}
			continue
		}

		img := s.Image(24, 24, nil)
		if b := img.Bounds(); b.Dx() != 24 || b.Dy() != 24 {
			t.Fatalf("brand logo %s raster bounds = %v, want 24x24", it.file, b)
		}
		nonTransparent := 0
		colored := 0
		ompWarmPink, ompCoolCyan := 0, 0
		agyRedOrange, agyYellowGreen, agyBlue := 0, 0, 0
		droidOrange := 0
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
				if px.A >= 128 {
					r := int(px.R) * 255 / int(px.A)
					g := int(px.G) * 255 / int(px.A)
					b := int(px.B) * 255 / int(px.A)
					if r > g+40 && r > b {
						ompWarmPink++
					}
					if b > r+40 && g > r+40 {
						ompCoolCyan++
					}
					if r > b+40 && r > g+20 {
						agyRedOrange++
					}
					if g > b+25 && g >= 110 {
						agyYellowGreen++
					}
					if b > r+40 && b >= 140 {
						agyBlue++
					}
					if r >= 190 && r > g+60 && g > b+35 {
						droidOrange++
					}
				}
			}
		}
		if nonTransparent < 20 {
			t.Fatalf("brand logo %s rasterized too few visible pixels (%d)", it.file, nonTransparent)
		}
		if colored < 10 {
			t.Fatalf("brand logo %s rasterized too few colored pixels (%d / %d visible)", it.file, colored, nonTransparent)
		}
		if it.id == protocol.BrandOMP {
			if ompWarmPink < 8 || ompCoolCyan < 8 {
				t.Fatalf("omp.svg missing multi-hue magenta-to-cyan gradient (pink=%d, cyan=%d)", ompWarmPink, ompCoolCyan)
			}
		}
		if it.id == protocol.BrandAntigravity {
			if agyRedOrange < 5 || agyYellowGreen < 5 || agyBlue < 10 {
				t.Fatalf("antigravity.svg missing rainbow hues (redOrange=%d, yellowGreen=%d, blue=%d)", agyRedOrange, agyYellowGreen, agyBlue)
			}
		}
		if it.id == protocol.BrandDroid {
			if droidOrange < 40 {
				t.Fatalf("droid.svg missing expected Factory orange gradient pixels (droidOrange=%d)", droidOrange)
			}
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
	if harnessBrandLogoSVG(protocol.HarnessDroid) != brandLogoDroid {
		t.Fatalf("harnessBrandLogoSVG(HarnessDroid) did not return brandLogoDroid")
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
	droidAuto := protocol.ModelInfo{
		ID:          "auto",
		DisplayName: "Auto Model",
		Provider:    "Factory",
	}
	if got := modelBrandLogoSVG(droidAuto, protocol.HarnessDroid); got != brandLogoDroid {
		t.Fatalf("modelBrandLogoSVG(Factory Auto Model) did not return brandLogoDroid")
	}
}
