package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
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
	want := map[string]iconSpec{
		"apps/desktop/resources/icon.png":                           {size: 1024, bodyFrac: 1, mask: maskSquircle},
		"apps/desktop/resources/icon-256.png":                       {size: 256, bodyFrac: 1, mask: maskSquircle},
		"apps/desktop/resources/icon-tray.png":                      {size: 64, bodyFrac: 1, mask: maskSquircle},
		"apps/desktop/resources/icon-macos.png":                     {size: 1024, bodyFrac: macBodyFrac, mask: maskSquircle},
		androidRes + "/drawable-xxxhdpi/ic_launcher_foreground.png": {size: 432, bodyFrac: adaptiveViewport, mask: maskNone},
		androidRes + "/mipmap-mdpi/ic_launcher.png":                 {size: 48, bodyFrac: 1, mask: maskNone},
		androidRes + "/mipmap-xxhdpi/ic_launcher_round.png":         {size: 144, bodyFrac: 1, mask: maskCircle},
	}
	got := map[string]iconSpec{}
	for _, a := range assets() {
		got[a.path] = a.spec
	}
	for p, spec := range want {
		if got[p] != spec {
			t.Errorf("%s: spec %+v, want %+v", p, got[p], spec)
		}
	}
	if len(got) != 4+len(androidDensities)*3 {
		t.Errorf("asset count = %d", len(got))
	}
}

func TestDeriveFullBleedSquircleHasTransparentCornersAndOpaqueEdges(t *testing.T) {
	out := derive(testMaster(), iconSpec{size: 256, bodyFrac: 1, mask: maskSquircle})
	if b := out.Bounds(); b.Dx() != 256 || b.Dy() != 256 {
		t.Fatalf("size = %v", b)
	}
	if a := out.NRGBAAt(0, 0).A; a != 0 {
		t.Fatalf("top-left corner alpha = %d, want 0 (transparent rounded corner)", a)
	}
	if a := out.NRGBAAt(255, 255).A; a != 0 {
		t.Fatalf("bottom-right corner alpha = %d, want 0 (transparent rounded corner)", a)
	}
	if a := out.NRGBAAt(128, 1).A; a != 255 {
		t.Fatalf("top edge midpoint alpha = %d, want 255 (full-bleed edge)", a)
	}
	if a := out.NRGBAAt(128, 128).A; a != 255 {
		t.Fatalf("center alpha = %d, want 255", a)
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

func TestSyncMascotsCopiesByteForByte(t *testing.T) {
	root := t.TempDir()
	srcDir := filepath.Join(root, filepath.FromSlash(mascotSrcDir))
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	wantWelcome := []byte("png-welcome-bytes")
	wantEmpty := []byte("png-empty-bytes")
	if err := os.WriteFile(filepath.Join(srcDir, "welcome.png"), wantWelcome, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "empty.png"), wantEmpty, 0o644); err != nil {
		t.Fatal(err)
	}

	if err := syncMascots(root); err != nil {
		t.Fatalf("syncMascots failed: %v", err)
	}

	checks := []struct {
		rel  string
		want []byte
	}{
		{desktopMascotDir + "/welcome.png", wantWelcome},
		{desktopMascotDir + "/empty.png", wantEmpty},
		{mobileMascotDir + "/mascot_welcome.png", wantWelcome},
		{mobileMascotDir + "/mascot_empty.png", wantEmpty},
		{iosMascotImagesetDir("welcome") + "/mascot_welcome.png", wantWelcome},
		{iosMascotImagesetDir("empty") + "/mascot_empty.png", wantEmpty},
	}
	for _, tc := range checks {
		got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(tc.rel)))
		if err != nil {
			t.Fatalf("read %s: %v", tc.rel, err)
		}
		if !bytes.Equal(got, tc.want) {
			t.Errorf("%s bytes mismatch", tc.rel)
		}
	}
	for _, stem := range []string{"welcome", "empty"} {
		contentsRel := iosMascotImagesetDir(stem) + "/Contents.json"
		raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(contentsRel)))
		if err != nil {
			t.Fatalf("read %s: %v", contentsRel, err)
		}
		verifyIosImagesetContentsJSON(t, contentsRel, raw, "mascot_"+stem+".png")
	}
}

func verifyIosImagesetContentsJSON(t *testing.T, rel string, raw []byte, wantFilename string) {
	t.Helper()
	var doc struct {
		Images []struct {
			Filename string `json:"filename"`
			Idiom    string `json:"idiom"`
		} `json:"images"`
		Info struct {
			Author  string `json:"author"`
			Version int    `json:"version"`
		} `json:"info"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal %s: %v", rel, err)
	}
	if len(doc.Images) != 1 || doc.Images[0].Filename != wantFilename || doc.Images[0].Idiom != "universal" {
		t.Errorf("%s images = %+v, want single universal %s", rel, doc.Images, wantFilename)
	}
	if doc.Info.Author != "xcode" || doc.Info.Version != 1 {
		t.Errorf("%s info = %+v, want author=xcode version=1", rel, doc.Info)
	}
}

func TestMascotCopiesMatchDesignSource(t *testing.T) {
	root := filepath.Join("..", "..")
	copies, err := mascotCopies(root)
	if err != nil {
		t.Fatalf("mascotCopies: %v", err)
	}
	seenSrc := map[string]bool{}
	for _, c := range copies {
		seenSrc[c.src] = true
		srcBytes, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(c.src)))
		if err != nil {
			t.Fatalf("read source %s: %v", c.src, err)
		}
		dstBytes, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(c.dst)))
		if err != nil {
			t.Fatalf("read copy %s (run `go run ./cmd/skein-icongen`): %v", c.dst, err)
		}
		if !bytes.Equal(srcBytes, dstBytes) {
			t.Errorf("%s differs from canonical source %s; run `go run ./cmd/skein-icongen`", c.dst, c.src)
		}
	}
	names, err := mascotNames(root)
	if err != nil {
		t.Fatalf("mascotNames: %v", err)
	}
	for _, name := range names {
		stem := strings.TrimSuffix(name, ".png")
		contentsRel := iosMascotImagesetDir(stem) + "/Contents.json"
		raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(contentsRel)))
		if err != nil {
			t.Fatalf("read %s (run `go run ./cmd/skein-icongen`): %v", contentsRel, err)
		}
		verifyIosImagesetContentsJSON(t, contentsRel, raw, "mascot_"+name)
	}
	for _, required := range []string{"design/mascot/welcome.png", "design/mascot/empty.png"} {
		if !seenSrc[required] {
			t.Errorf("missing required mascot source %s", required)
		}
	}
}
