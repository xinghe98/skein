package main

import (
	"image"
	"image/color"
	"math"
	"strings"
	"testing"
)

// testMaster is a synthetic 1024 master: flat background with a centered
// contrasting square, enough to check placement, masking and sampling.
func testMaster() *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, 1024, 1024))
	bg := color.NRGBA{0x33, 0x4F, 0xDF, 0xFF}
	fg := color.NRGBA{0xC6, 0xF4, 0x32, 0xFF}
	for y := 0; y < 1024; y++ {
		for x := 0; x < 1024; x++ {
			c := bg
			if x >= 384 && x < 640 && y >= 384 && y < 640 {
				c = fg
			}
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

func near(a, b uint8) bool { return math.Abs(float64(a)-float64(b)) <= 3 }

func TestDeriveFullBleedKeepsColorsAndOpacity(t *testing.T) {
	out := derive(testMaster(), iconSpec{size: 256, bodyFrac: 1})
	if b := out.Bounds(); b.Dx() != 256 || b.Dy() != 256 {
		t.Fatalf("size = %v", b)
	}
	if c := out.NRGBAAt(2, 2); c.A != 255 || !near(c.B, 0xDF) {
		t.Fatalf("corner = %v, want opaque background", c)
	}
	if c := out.NRGBAAt(128, 128); !near(c.G, 0xF4) {
		t.Fatalf("center = %v, want foreground", c)
	}
}

func TestDeriveMaskedAndAdaptiveVariants(t *testing.T) {
	m := testMaster()
	mac := derive(m, iconSpec{size: 256, bodyFrac: macBodyFrac, mask: maskSquircle})
	if mac.NRGBAAt(2, 2).A != 0 || mac.NRGBAAt(128, 128).A != 255 {
		t.Fatal("macOS icon must have transparent corners and an opaque body")
	}
	round := derive(m, iconSpec{size: 96, bodyFrac: 1, mask: maskCircle})
	if round.NRGBAAt(1, 1).A != 0 || round.NRGBAAt(48, 48).A != 255 {
		t.Fatal("round launcher must be clipped to a circle")
	}
	fg := derive(m, iconSpec{size: 216, bodyFrac: adaptiveViewport})
	// 216 * 72/108 = 144 px body, inset 36 px on each side.
	if fg.NRGBAAt(20, 20).A != 0 {
		t.Fatal("adaptive foreground margin must be transparent")
	}
	if fg.NRGBAAt(40, 40).A != 255 || fg.NRGBAAt(175, 175).A != 255 {
		t.Fatal("adaptive foreground must fill the 72dp viewport")
	}
}

func TestAssetsCoverEveryPlatformSize(t *testing.T) {
	want := map[string]int{
		"apps/desktop/resources/icon.png":                           1024,
		"apps/desktop/resources/icon-256.png":                       256,
		"apps/desktop/resources/icon-macos.png":                     1024,
		androidRes + "/drawable-xxxhdpi/ic_launcher_foreground.png": 432,
		androidRes + "/mipmap-mdpi/ic_launcher.png":                 48,
		androidRes + "/mipmap-xxhdpi/ic_launcher_round.png":         144,
	}
	got := map[string]int{}
	for _, a := range assets() {
		got[a.path] = a.spec.size
	}
	for p, size := range want {
		if got[p] != size {
			t.Errorf("%s: size %d, want %d", p, got[p], size)
		}
	}
	if len(got) != 3+len(androidDensities)*3 {
		t.Errorf("asset count = %d", len(got))
	}
}

func TestAdaptiveBackgroundMatchesMasterEdge(t *testing.T) {
	c := edgeColor(testMaster())
	if c != (color.NRGBA{0x33, 0x4F, 0xDF, 0xFF}) {
		t.Fatalf("edge color = %v", c)
	}
	if xml := androidBackgroundXML(c); !strings.Contains(xml, `android:fillColor="#334FDF"`) {
		t.Fatalf("background xml missing fill color:\n%s", xml)
	}
}

func TestResizePreservesFlatColor(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 1024, 1024))
	for i := 0; i < len(src.Pix); i += 4 {
		src.Pix[i], src.Pix[i+1], src.Pix[i+2], src.Pix[i+3] = 10, 200, 90, 255
	}
	out := resize(src, 48)
	for _, xy := range [][2]int{{0, 0}, {47, 47}, {24, 24}} {
		if c := out.NRGBAAt(xy[0], xy[1]); c != (color.NRGBA{10, 200, 90, 255}) {
			t.Fatalf("pixel %v = %v, want unchanged flat color", xy, c)
		}
	}
}
