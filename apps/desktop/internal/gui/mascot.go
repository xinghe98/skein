package gui

import (
	_ "embed"
	"log"
	"math"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

//go:embed mascot/welcome.png
var mascotWelcomePNG []byte

//go:embed mascot/empty.png
var mascotEmptyPNG []byte

type mascotKind uint8

const (
	mascotWelcome mascotKind = iota
	mascotEmpty
)

const (
	mascotLandingHeightDp    float32 = 180
	mascotTimelineHeightDp   float32 = 160
	mascotPanelHeightDp      float32 = 112
	mascotLandingMinHeightDp float32 = 420
	mascotPanelMinHeightDp   float32 = 260
)

type cachedMascot struct {
	once sync.Once
	bmp  *ui.Bitmap
}

var (
	welcomeMascotCache cachedMascot
	emptyMascotCache   cachedMascot
)

// decodeMascotBytes decodes a PNG byte slice into a MyGo *ui.Bitmap.
// Decode errors or degenerate dimensions are logged once and return nil without panicking.
func decodeMascotBytes(name string, data []byte) *ui.Bitmap {
	if len(data) == 0 {
		log.Printf("skein gui: mascot %q has empty PNG payload", name)
		return nil
	}
	bmp, err := ui.DecodeBitmap(data)
	if err != nil || bmp == nil {
		log.Printf("skein gui: mascot %q decode failed: %v", name, err)
		return nil
	}
	if w, h := bmp.Size(); w <= 0 || h <= 0 {
		log.Printf("skein gui: mascot %q has invalid dimensions %dx%d", name, w, h)
		return nil
	}
	return bmp
}

// mascotBitmap lazily decodes and memoizes the embedded mascot PNG at most once per kind.
func mascotBitmap(kind mascotKind) *ui.Bitmap {
	switch kind {
	case mascotWelcome:
		welcomeMascotCache.once.Do(func() {
			welcomeMascotCache.bmp = decodeMascotBytes("welcome.png", mascotWelcomePNG)
		})
		return welcomeMascotCache.bmp
	case mascotEmpty:
		emptyMascotCache.once.Do(func() {
			emptyMascotCache.bmp = decodeMascotBytes("empty.png", mascotEmptyPNG)
		})
		return emptyMascotCache.bmp
	default:
		return nil
	}
}

// mascotDisplaySize computes the aspect-ratio-preserving (widthDp, heightDp)
// for rendering bmp at target heightDp.
func mascotDisplaySize(bmp *ui.Bitmap, heightDp float32) (widthDp, outHeightDp float32) {
	if bmp == nil || heightDp <= 0 || math.IsNaN(float64(heightDp)) || math.IsInf(float64(heightDp), 0) {
		return 0, 0
	}
	bw, bh := bmp.Size()
	if bw <= 0 || bh <= 0 {
		return 0, 0
	}
	return heightDp * float32(bw) / float32(bh), heightDp
}

// mascotFitsHeight reports whether availHeightDp has enough room for a mascot
// requiring at least minHeightDp.
func mascotFitsHeight(availHeightDp, minHeightDp float32) bool {
	if math.IsNaN(float64(minHeightDp)) {
		return false
	}
	if minHeightDp <= 0 {
		return true
	}
	if math.IsNaN(float64(availHeightDp)) {
		return false
	}
	return availHeightDp >= minHeightDp
}

// mascotImage emits a decorative, aspect-ratio-preserving static mascot image element
// sized to heightDp, or returns nil without emitting any node if unavailable or invalid.
func mascotImage(kind mascotKind, heightDp float32) *ui.ImageElement {
	if heightDp <= 0 {
		return nil
	}
	bmp := mascotBitmap(kind)
	if bmp == nil {
		return nil
	}
	w, h := mascotDisplaySize(bmp, heightDp)
	if w <= 0 || h <= 0 {
		return nil
	}
	img := ui.Image(bmp).Fit(ui.Contain)
	img.AccessHidden(true).Style(s.Width(w), s.Height(h), s.NoShrink(true))
	return img
}

// mascotImageForHeight emits mascotImage(kind, heightDp) only when availHeightDp
// meets minHeightDp; otherwise it returns nil without emitting any UI node.
func mascotImageForHeight(kind mascotKind, heightDp, availHeightDp, minHeightDp float32) *ui.ImageElement {
	if !mascotFitsHeight(availHeightDp, minHeightDp) {
		return nil
	}
	return mascotImage(kind, heightDp)
}

// renderMascotIfRoom reactively displays a decorative mascot when the window height
// meets minHeightDp, optionally rendering fallback when the window is too short.
func renderMascotIfRoom(kind mascotKind, heightDp, minHeightDp float32, fallback ...func()) {
	ui.Show(func() bool {
		c := ui.Current()
		if c == nil {
			return false
		}
		return mascotFitsHeight(c.Size().Get().Height, minHeightDp) && mascotBitmap(kind) != nil
	}, func() {
		_ = mascotImage(kind, heightDp)
	}, fallback...)
}

// renderCenteredMascotIfRoom reactively displays a horizontally centered decorative mascot
// for left-aligned containers (such as empty-landing-card), emitting zero wrapper nodes when hidden.
func renderCenteredMascotIfRoom(kind mascotKind, heightDp, minHeightDp float32) {
	ui.Show(func() bool {
		c := ui.Current()
		if c == nil {
			return false
		}
		return mascotFitsHeight(c.Size().Get().Height, minHeightDp) && mascotBitmap(kind) != nil
	}, func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center), s.Padding(0, 0, Space1, 0)).Children(func() {
			_ = mascotImage(kind, heightDp)
		})
	})
}
