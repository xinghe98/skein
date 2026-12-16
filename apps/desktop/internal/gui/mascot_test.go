package gui

import (
	"context"
	"image"
	"image/color"
	"math"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestMascotEmbeddedBitmapsAndMemoization(t *testing.T) {
	cases := []struct {
		name      string
		kind      mascotKind
		wantW     int
		wantH     int
		targetH   float32
		wantRatio float64
	}{
		{
			name:      "welcome",
			kind:      mascotWelcome,
			wantW:     594,
			wantH:     640,
			targetH:   mascotLandingHeightDp,
			wantRatio: 594.0 / 640.0,
		},
		{
			name:      "empty",
			kind:      mascotEmpty,
			wantW:     501,
			wantH:     640,
			targetH:   mascotPanelHeightDp,
			wantRatio: 501.0 / 640.0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bmp1 := mascotBitmap(tc.kind)
			if bmp1 == nil {
				t.Fatalf("mascotBitmap(%s) returned nil", tc.name)
			}
			w, h := bmp1.Size()
			if w != tc.wantW || h != tc.wantH {
				t.Fatalf("mascotBitmap(%s).Size() = %dx%d, want %dx%d", tc.name, w, h, tc.wantW, tc.wantH)
			}
			ratio := float64(w) / float64(h)
			if math.Abs(ratio-tc.wantRatio) > 1e-6 {
				t.Fatalf("mascotBitmap(%s) aspect ratio = %.6f, want %.6f", tc.name, ratio, tc.wantRatio)
			}

			// Repeated calls must return the exact same memoized pointer via sync.Once.
			bmp2 := mascotBitmap(tc.kind)
			if bmp2 != bmp1 {
				t.Fatalf("mascotBitmap(%s) not memoized: %p != %p", tc.name, bmp2, bmp1)
			}

			// Display size preserves aspect ratio.
			dw, dh := mascotDisplaySize(bmp1, tc.targetH)
			if dh != tc.targetH {
				t.Fatalf("mascotDisplaySize height = %v, want %v", dh, tc.targetH)
			}
			wantDW := tc.targetH * float32(tc.wantW) / float32(tc.wantH)
			if math.Abs(float64(dw-wantDW)) > 1e-3 {
				t.Fatalf("mascotDisplaySize width = %v, want %v", dw, wantDW)
			}
		})
	}

	if got := mascotBitmap(mascotKind(255)); got != nil {
		t.Fatalf("mascotBitmap(unknown) = %v, want nil", got)
	}
	if w, h := mascotDisplaySize(nil, 100); w != 0 || h != 0 {
		t.Fatalf("mascotDisplaySize(nil, 100) = (%v, %v), want (0, 0)", w, h)
	}
	if w, h := mascotDisplaySize(mascotBitmap(mascotWelcome), 0); w != 0 || h != 0 {
		t.Fatalf("mascotDisplaySize(bmp, 0) = (%v, %v), want (0, 0)", w, h)
	}
	if w, h := mascotDisplaySize(mascotBitmap(mascotWelcome), -10); w != 0 || h != 0 {
		t.Fatalf("mascotDisplaySize(bmp, -10) = (%v, %v), want (0, 0)", w, h)
	}
	if w, h := mascotDisplaySize(mascotBitmap(mascotWelcome), float32(math.NaN())); w != 0 || h != 0 {
		t.Fatalf("mascotDisplaySize(bmp, NaN) = (%v, %v), want (0, 0)", w, h)
	}
}

func TestDecodeMascotBytesInvalidHandling(t *testing.T) {
	if bmp := decodeMascotBytes("empty.png", nil); bmp != nil {
		t.Fatalf("decodeMascotBytes(nil) = %v, want nil", bmp)
	}
	if bmp := decodeMascotBytes("empty.png", []byte{}); bmp != nil {
		t.Fatalf("decodeMascotBytes(empty) = %v, want nil", bmp)
	}
	if bmp := decodeMascotBytes("corrupt.png", []byte("not a valid png payload")); bmp != nil {
		t.Fatalf("decodeMascotBytes(corrupt) = %v, want nil", bmp)
	}
}

func TestMascotFitsHeight(t *testing.T) {
	if !mascotFitsHeight(420, 420) {
		t.Fatal("expected avail == min to fit")
	}
	if !mascotFitsHeight(800, 420) {
		t.Fatal("expected avail > min to fit")
	}
	if mascotFitsHeight(419.5, 420) {
		t.Fatal("expected avail < min not to fit")
	}
	if !mascotFitsHeight(100, 0) {
		t.Fatal("expected minHeightDp <= 0 to always fit")
	}
	if mascotFitsHeight(float32(math.NaN()), 260) {
		t.Fatal("expected NaN availHeightDp not to fit")
	}
}

func countDistinctColorsInRect(img *image.RGBA, r image.Rectangle) int {
	if img == nil {
		return 0
	}
	b := r.Intersect(img.Bounds())
	if b.Empty() {
		return 0
	}
	seen := make(map[color.RGBA]struct{}, 64)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			seen[img.RGBAAt(x, y)] = struct{}{}
		}
	}
	return len(seen)
}

func countPixelsDifferingFrom(img *image.RGBA, r image.Rectangle, bg color.RGBA, tolerance int) int {
	if img == nil {
		return 0
	}
	b := r.Intersect(img.Bounds())
	if b.Empty() {
		return 0
	}
	absDiff := func(a, c uint8) int {
		if a > c {
			return int(a - c)
		}
		return int(c - a)
	}
	count := 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			px := img.RGBAAt(x, y)
			if absDiff(px.R, bg.R) > tolerance || absDiff(px.G, bg.G) > tolerance || absDiff(px.B, bg.B) > tolerance {
				count++
			}
		}
	}
	return count
}

func TestMascotImageForHeight(t *testing.T) {
	// 1. Below threshold or non-positive height returns nil and paints zero visual pixels.
	var nilWhenShort *ui.ImageElement
	var nilWhenZeroH *ui.ImageElement
	var nilWhenNegH *ui.ImageElement
	ttShort := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			nilWhenShort = mascotImageForHeight(mascotEmpty, mascotPanelHeightDp, 200, mascotPanelMinHeightDp)
			nilWhenZeroH = mascotImageForHeight(mascotEmpty, 0, 500, mascotPanelMinHeightDp)
			nilWhenNegH = mascotImageForHeight(mascotEmpty, -24, 500, mascotPanelMinHeightDp)
		})
	}, 320, 200)
	ttShort.Frame()

	if nilWhenShort != nil {
		t.Fatalf("expected nil ImageElement when availHeightDp < minHeightDp, got %v", nilWhenShort)
	}
	if nilWhenZeroH != nil {
		t.Fatalf("expected nil ImageElement when heightDp == 0, got %v", nilWhenZeroH)
	}
	if nilWhenNegH != nil {
		t.Fatalf("expected nil ImageElement when heightDp < 0, got %v", nilWhenNegH)
	}
	shortFrame := ttShort.Image()
	bgShort := shortFrame.RGBAAt(2, 2)
	if nonBg := countPixelsDifferingFrom(shortFrame, shortFrame.Bounds(), bgShort, 4); nonBg != 0 {
		t.Fatalf("expected 0 painted pixels when mascotImageForHeight returns nil, got %d", nonBg)
	}

	// 2. When tall enough, returns a valid *ui.ImageElement with aspect-ratio-preserving bounds,
	//    paints non-background pixels, and stays hidden from the accessibility tree.
	var rendered *ui.ImageElement
	ttTall := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			rendered = mascotImageForHeight(mascotEmpty, mascotPanelHeightDp, 320, mascotPanelMinHeightDp)
		})
	}, 320, 320)
	ttTall.Frame()

	if rendered == nil {
		t.Fatal("expected non-nil *ui.ImageElement when availHeightDp >= minHeightDp")
	}
	wantW, wantH := mascotDisplaySize(mascotBitmap(mascotEmpty), mascotPanelHeightDp)
	bounds := rendered.Bounds()
	if math.Abs(float64(bounds.W-wantW)) > 1.5 || math.Abs(float64(bounds.H-wantH)) > 1.5 {
		t.Fatalf("rendered mascot bounds = %.2fx%.2f, want ~%.2fx%.2f", bounds.W, bounds.H, wantW, wantH)
	}
	tallFrame := ttTall.Image()
	bgTall := tallFrame.RGBAAt(2, 2)
	imgRect := image.Rect(int(bounds.X), int(bounds.Y), int(bounds.X+bounds.W), int(bounds.Y+bounds.H))
	if nonBg := countPixelsDifferingFrom(tallFrame, imgRect, bgTall, 10); nonBg < 500 {
		t.Fatalf("expected mascot pixels painted inside %v, got only %d non-bg pixels", imgRect, nonBg)
	}
	for _, acc := range ttTall.AccessAll() {
		if acc.Role == ui.RoleImage {
			t.Fatalf("decorative mascot must be AccessHidden(true), found RoleImage in access tree: %+v", acc)
		}
	}
}

func TestZeroProjectLandingMascotVisibilityAndHygiene(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	emptySrv := newProjectIconMockServer()
	pool := client.NewPool(client.PoolOptions{
		LocalDialer:          emptySrv,
		DisableAutoReconnect: true,
	})
	defer pool.Close()

	if err := pool.AddHost(protocol.HostInfo{
		ID:            emptySrv.hostID,
		Name:          emptySrv.hostName,
		Mode:          protocol.TransportLocal,
		Address:       "mock://empty-landing",
		ZeroTelemetry: true,
	}, "mascot-test-token"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, emptySrv.hostID); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	baseNow := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	tt := ui.NewTesterWith(app.View, 1280, 800, ui.TesterOptions{Now: baseNow})
	if app.IsProjectModalOpen() {
		app.closeOpenProjectModal(true)
	}
	tt.Frame()

	// 1. At 1280x800 (>= 420dp): landing copy and welcome mascot pixels are rendered above "No project open".
	if !tt.HasText("No project open") {
		t.Fatalf("expected 'No project open' on zero-project landing; texts=%v", tt.Texts())
	}
	if !tt.HasText("Open Project…") {
		t.Fatalf("expected 'Open Project…' on zero-project landing; texts=%v", tt.Texts())
	}
	bodyRect, ok := tt.Find(app.msgs().EmptyLandingBody())
	if !ok {
		t.Fatalf("could not locate landing body text; texts=%v", tt.Texts())
	}
	tallFrame := tt.Image()
	// The welcome mascot sits centered horizontally above the title/body inside empty-landing-card.
	mascotBandTall := image.Rect(
		int(bodyRect.X+bodyRect.W*0.20),
		max(50, int(bodyRect.Y-215)),
		int(bodyRect.X+bodyRect.W*0.80),
		max(55, int(bodyRect.Y-45)),
	)
	tallDistinct := countDistinctColorsInRect(tallFrame, mascotBandTall)
	if tallDistinct < 32 {
		t.Fatalf("expected rich welcome mascot pixels above 'No project open' at 1280x800 in %v, got only %d distinct colors", mascotBandTall, tallDistinct)
	}
	// Decorative mascot must never appear as an accessibility RoleImage.
	for _, acc := range tt.AccessAll() {
		if acc.Role == ui.RoleImage {
			t.Fatalf("decorative welcome mascot must be AccessHidden(true), found RoleImage: %+v", acc)
		}
	}

	// 2. Resize to 1280x360 (< 420dp): mascot hides reactively while title and primary button remain visible.
	tt.Resize(1280, 360)
	tt.Frame()

	if !tt.HasText("No project open") {
		t.Fatalf("expected 'No project open' to remain visible at 1280x360; texts=%v", tt.Texts())
	}
	if !tt.HasText("Open Project…") {
		t.Fatalf("expected 'Open Project…' to remain visible at 1280x360; texts=%v", tt.Texts())
	}
	bodyRectShort, ok := tt.Find(app.msgs().EmptyLandingBody())
	if !ok {
		t.Fatalf("could not locate landing body text at 1280x360; texts=%v", tt.Texts())
	}
	shortFrame := tt.Image()
	// Above the title (which sits ~34dp above bodyRectShort.Y), there should be no mascot artwork —
	// only uniform background/surface (plus at most the 1px card border).
	bandAboveTitleShort := image.Rect(
		int(bodyRectShort.X+bodyRectShort.W*0.20),
		max(48, int(bodyRectShort.Y-110)),
		int(bodyRectShort.X+bodyRectShort.W*0.80),
		max(52, int(bodyRectShort.Y-40)),
	)
	shortDistinct := countDistinctColorsInRect(shortFrame, bandAboveTitleShort)
	if shortDistinct > 8 {
		t.Fatalf("expected mascot hidden above title at 1280x360 in %v, but found %d distinct colors", bandAboveTitleShort, shortDistinct)
	}

	// 3. Resize back to 1280x800: mascot reappears cleanly.
	tt.Resize(1280, 800)
	tt.Frame()
	reappearBody, ok := tt.Find(app.msgs().EmptyLandingBody())
	if !ok {
		t.Fatalf("could not locate landing body after restoring 1280x800")
	}
	reappearBand := image.Rect(
		int(reappearBody.X+reappearBody.W*0.20),
		max(50, int(reappearBody.Y-215)),
		int(reappearBody.X+reappearBody.W*0.80),
		max(55, int(reappearBody.Y-45)),
	)
	if distinct := countDistinctColorsInRect(tt.Image(), reappearBand); distinct < 32 {
		t.Fatalf("expected welcome mascot to reappear after resize back to 1280x800, got only %d distinct colors", distinct)
	}

	// 4. Reactive hygiene must remain 100% clean across mount and resizes.
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("detected %d untracked signal reads:\n%v", len(u), u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Errorf("detected %d owned-scope signal writes:\n%v", len(w), w)
	}
	if st := tt.StaticEffects(); len(st) > 0 {
		t.Errorf("detected %d static effects:\n%v", len(st), st)
	}
	if sw := tt.StoreWrites(); len(sw) > 0 {
		t.Errorf("detected %d outside store writes:\n%v", len(sw), sw)
	}
}

func TestPanelMascotIfRoomThresholdAndFallback(t *testing.T) {
	tt := ui.NewTester(func() {
		ui.Column().
			Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(Space4), s.Gap(Space3)).
			Children(func() {
				renderMascotIfRoom(mascotEmpty, mascotPanelHeightDp, mascotPanelMinHeightDp, func() {
					ui.Text("fallback-marker").Style(s.FontSize(12))
				})
				ui.Text("Empty panel hint").Style(s.FontSize(12))
			})
	}, 400, 320)
	tt.Frame()

	// At 400x320 (>= 260dp): mascot renders and fallback is hidden.
	if !tt.HasText("Empty panel hint") {
		t.Fatalf("expected hint text at 400x320; texts=%v", tt.Texts())
	}
	if tt.HasText("fallback-marker") {
		t.Fatalf("expected fallback hidden when height >= 260dp; texts=%v", tt.Texts())
	}
	hintTall, ok := tt.Find("Empty panel hint")
	if !ok {
		t.Fatal("could not find hint text at 400x320")
	}
	mascotAreaTall := image.Rect(120, max(0, int(hintTall.Y-128)), 280, max(1, int(hintTall.Y-8)))
	if distinct := countDistinctColorsInRect(tt.Image(), mascotAreaTall); distinct < 24 {
		t.Fatalf("expected empty mascot pixels above hint at 400x320 in %v, got %d distinct colors", mascotAreaTall, distinct)
	}

	// At 400x200 (< 260dp): mascot hides and fallback appears.
	tt.Resize(400, 200)
	tt.Frame()

	if !tt.HasText("Empty panel hint") {
		t.Fatalf("expected hint text at 400x200; texts=%v", tt.Texts())
	}
	if !tt.HasText("fallback-marker") {
		t.Fatalf("expected fallback visible when height < 260dp; texts=%v", tt.Texts())
	}
	// Above the fallback text should contain only uniform background pixels (zero mascot).
	fallbackRect, ok := tt.Find("fallback-marker")
	if !ok {
		t.Fatal("could not find fallback-marker at 400x200")
	}
	aboveFallback := image.Rect(120, 4, 280, max(5, int(fallbackRect.Y-4)))
	shortFrame := tt.Image()
	bg := shortFrame.RGBAAt(2, 2)
	if nonBg := countPixelsDifferingFrom(shortFrame, aboveFallback, bg, 4); nonBg != 0 {
		t.Fatalf("expected 0 mascot pixels above fallback at 400x200 in %v, got %d", aboveFallback, nonBg)
	}

	// Reactive hygiene must remain 100% clean.
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("detected %d untracked signal reads:\n%v", len(u), u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Errorf("detected %d owned-scope signal writes:\n%v", len(w), w)
	}
	if st := tt.StaticEffects(); len(st) > 0 {
		t.Errorf("detected %d static effects:\n%v", len(st), st)
	}
	if sw := tt.StoreWrites(); len(sw) > 0 {
		t.Errorf("detected %d outside store writes:\n%v", len(sw), sw)
	}
}
