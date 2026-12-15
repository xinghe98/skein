package gui

import (
	"math"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/qrcode"
)

const qrQuietZone = qrcode.QuietZone

// QRQuietZone returns the ISO/IEC 18004 quiet zone width in modules (4).
func QRQuietZone() int { return qrQuietZone }

// qrMatrix aliases the shared zero-dependency ISO/IEC 18004 QR matrix.
type qrMatrix = qrcode.Matrix

// encodeQRCode encodes payload as an ISO/IEC 18004 Byte-mode QR code (ECC Level L).
func encodeQRCode(payload []byte) (*qrMatrix, error) {
	return qrcode.Encode(payload)
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// paintQRCode renders a procedural QR matrix inside r with a 4-module quiet zone
// using pure native MyGo Painter.Fill calls (zero WebView/HTML).
func paintQRCode(p *ui.Painter, r ui.Rect, matrix *qrMatrix, expired bool, fg, bg style.Color) {
	if matrix == nil || matrix.Size <= 0 || r.W <= 0 || r.H <= 0 {
		return
	}
	if expired {
		fg = fg.Alpha(0.28)
	}
	p.Fill(r, bg, 8)
	quiet := qrQuietZone
	total := float32(matrix.Size + quiet*2)
	side := min(r.W, r.H)
	mod := side / total
	ox := r.X + (r.W-side)/2
	oy := r.Y + (r.H-side)/2

	// Merge horizontally contiguous dark modules per row (run-length merging)
	// and snap edges to integer pixel boundaries to eliminate gaps without ink bleed.
	for y := 0; y < matrix.Size; y++ {
		py0 := float32(math.Round(float64(oy + float32(y+quiet)*mod)))
		py1 := float32(math.Round(float64(oy + float32(y+quiet+1)*mod)))
		if py1 <= py0 {
			py1 = py0 + 1
		}
		for x := 0; x < matrix.Size; {
			if !matrix.At(x, y) {
				x++
				continue
			}
			startX := x
			for x < matrix.Size && matrix.At(x, y) {
				x++
			}
			px0 := float32(math.Round(float64(ox + float32(startX+quiet)*mod)))
			px1 := float32(math.Round(float64(ox + float32(x+quiet)*mod)))
			if px1 <= px0 {
				px1 = px0 + 1
			}
			p.Fill(ui.Rect{X: px0, Y: py0, W: px1 - px0, H: py1 - py0}, fg, 0)
		}
	}
}
