package daemon

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
	"golang.org/x/image/bmp"
	"golang.org/x/image/tiff"
)

// -----------------------------------------------------------------------------
// Image Encoding Fixtures for Multi-Format Normalizer Tests
// -----------------------------------------------------------------------------

func makeSolidRGBA(w, h int, c color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

func encodePNGBytes(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func encodeJPEGBytes(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	return buf.Bytes()
}

func encodeGIFBytes(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := gif.Encode(&buf, img, nil); err != nil {
		t.Fatalf("encode gif: %v", err)
	}
	return buf.Bytes()
}

func encodeBMPBytes(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := bmp.Encode(&buf, img); err != nil {
		t.Fatalf("encode bmp: %v", err)
	}
	return buf.Bytes()
}

func encodeTIFFBytes(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := tiff.Encode(&buf, img, nil); err != nil {
		t.Fatalf("encode tiff: %v", err)
	}
	return buf.Bytes()
}

type icoTestEntry struct {
	w, h    int
	bpp     uint16
	payload []byte
}

func buildICOContainer(entries []icoTestEntry) []byte {
	var out bytes.Buffer
	// ICONDIR
	_ = binary.Write(&out, binary.LittleEndian, uint16(0))
	_ = binary.Write(&out, binary.LittleEndian, uint16(1))
	_ = binary.Write(&out, binary.LittleEndian, uint16(len(entries)))

	offset := uint32(6 + len(entries)*16)
	for _, e := range entries {
		bw := byte(e.w)
		if e.w >= 256 {
			bw = 0
		}
		bh := byte(e.h)
		if e.h >= 256 {
			bh = 0
		}
		out.WriteByte(bw)
		out.WriteByte(bh)
		out.WriteByte(0) // bColorCount
		out.WriteByte(0) // bReserved
		_ = binary.Write(&out, binary.LittleEndian, uint16(1))
		_ = binary.Write(&out, binary.LittleEndian, e.bpp)
		_ = binary.Write(&out, binary.LittleEndian, uint32(len(e.payload)))
		_ = binary.Write(&out, binary.LittleEndian, offset)
		offset += uint32(len(e.payload))
	}
	for _, e := range entries {
		out.Write(e.payload)
	}
	return out.Bytes()
}

func buildDIB32Payload(w, h int, topDown bool, c color.NRGBA) []byte {
	var buf bytes.Buffer
	rawH := int32(h * 2)
	if topDown {
		rawH = -rawH
	}
	// BITMAPINFOHEADER (40 bytes)
	_ = binary.Write(&buf, binary.LittleEndian, uint32(40))
	_ = binary.Write(&buf, binary.LittleEndian, int32(w))
	_ = binary.Write(&buf, binary.LittleEndian, rawH)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(32))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0)) // BI_RGB
	_ = binary.Write(&buf, binary.LittleEndian, uint32(w*h*4))
	_ = binary.Write(&buf, binary.LittleEndian, int32(0))
	_ = binary.Write(&buf, binary.LittleEndian, int32(0))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))

	for row := 0; row < h; row++ {
		for x := 0; x < w; x++ {
			buf.Write([]byte{c.B, c.G, c.R, c.A})
		}
	}
	// 1bpp AND mask (all 0 = opaque)
	andStride := ((w + 31) / 32) * 4
	buf.Write(make([]byte, andStride*h))
	return buf.Bytes()
}

func buildDIB24WithANDMaskPayload(w, h int, c color.RGBA, maskTopLeftTransparent bool) []byte {
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.LittleEndian, uint32(40))
	_ = binary.Write(&buf, binary.LittleEndian, int32(w))
	_ = binary.Write(&buf, binary.LittleEndian, int32(h*2))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(24))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))
	_ = binary.Write(&buf, binary.LittleEndian, int32(0))
	_ = binary.Write(&buf, binary.LittleEndian, int32(0))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))

	xorStride := ((w*24 + 31) / 32) * 4
	for row := 0; row < h; row++ {
		rowBytes := make([]byte, xorStride)
		for x := 0; x < w; x++ {
			rowBytes[x*3+0] = c.B
			rowBytes[x*3+1] = c.G
			rowBytes[x*3+2] = c.R
		}
		buf.Write(rowBytes)
	}
	andStride := ((w + 31) / 32) * 4
	andMask := make([]byte, andStride*h)
	if maskTopLeftTransparent {
		// Bottom-up: top row in image is row = h-1 in DIB.
		andMask[(h-1)*andStride] = 0x80 // x=0 transparent
	}
	buf.Write(andMask)
	return buf.Bytes()
}

func buildDIB8PalettedPayload(w, h int, c color.RGBA) []byte {
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.LittleEndian, uint32(40))
	_ = binary.Write(&buf, binary.LittleEndian, int32(w))
	_ = binary.Write(&buf, binary.LittleEndian, int32(h*2))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(8))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))
	_ = binary.Write(&buf, binary.LittleEndian, int32(0))
	_ = binary.Write(&buf, binary.LittleEndian, int32(0))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(2)) // clrUsed = 2
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))

	// Palette: idx 0 = black, idx 1 = c
	buf.Write([]byte{0, 0, 0, 0})
	buf.Write([]byte{c.B, c.G, c.R, 0})

	xorStride := ((w*8 + 31) / 32) * 4
	for row := 0; row < h; row++ {
		rowBytes := make([]byte, xorStride)
		for x := 0; x < w; x++ {
			rowBytes[x] = 1
		}
		buf.Write(rowBytes)
	}
	andStride := ((w + 31) / 32) * 4
	buf.Write(make([]byte, andStride*h))
	return buf.Bytes()
}

func buildDIB4PalettedPayload(w, h int, c color.RGBA) []byte {
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.LittleEndian, uint32(40))
	_ = binary.Write(&buf, binary.LittleEndian, int32(w))
	_ = binary.Write(&buf, binary.LittleEndian, int32(h*2))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(4))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))
	_ = binary.Write(&buf, binary.LittleEndian, int32(0))
	_ = binary.Write(&buf, binary.LittleEndian, int32(0))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(2))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))

	buf.Write([]byte{0, 0, 0, 0})
	buf.Write([]byte{c.B, c.G, c.R, 0})

	xorStride := ((w*4 + 31) / 32) * 4
	for row := 0; row < h; row++ {
		rowBytes := make([]byte, xorStride)
		for x := 0; x < w; x += 2 {
			rowBytes[x/2] = 0x11 // both nibbles = palette idx 1
		}
		buf.Write(rowBytes)
	}
	andStride := ((w + 31) / 32) * 4
	buf.Write(make([]byte, andStride*h))
	return buf.Bytes()
}

func buildDIB1PalettedPayload(w, h int, c color.RGBA) []byte {
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.LittleEndian, uint32(40))
	_ = binary.Write(&buf, binary.LittleEndian, int32(w))
	_ = binary.Write(&buf, binary.LittleEndian, int32(h*2))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))
	_ = binary.Write(&buf, binary.LittleEndian, int32(0))
	_ = binary.Write(&buf, binary.LittleEndian, int32(0))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(2))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))

	buf.Write([]byte{0, 0, 0, 0})
	buf.Write([]byte{c.B, c.G, c.R, 0})

	xorStride := ((w + 31) / 32) * 4
	for row := 0; row < h; row++ {
		rowBytes := make([]byte, xorStride)
		for i := range rowBytes {
			rowBytes[i] = 0xFF
		}
		buf.Write(rowBytes)
	}
	andStride := ((w + 31) / 32) * 4
	buf.Write(make([]byte, andStride*h))
	return buf.Bytes()
}

type icnsTestChunk struct {
	tag     string
	payload []byte
}

func buildICNSContainer(chunks []icnsTestChunk) []byte {
	var body bytes.Buffer
	for _, ch := range chunks {
		body.WriteString(ch.tag)
		_ = binary.Write(&body, binary.BigEndian, uint32(8+len(ch.payload)))
		body.Write(ch.payload)
	}
	var out bytes.Buffer
	out.WriteString("icns")
	_ = binary.Write(&out, binary.BigEndian, uint32(8+body.Len()))
	out.Write(body.Bytes())
	return out.Bytes()
}

func decodeNormalizedBase64PNG(t *testing.T, b64, hash string) *image.RGBA {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		t.Fatalf("base64 decode normalized png: %v", err)
	}
	sum := sha256.Sum256(raw)
	wantHash := hex.EncodeToString(sum[:8])
	if hash != wantHash {
		t.Fatalf("hash mismatch: got %q, want %q", hash, wantHash)
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("png.Decode normalized output: %v", err)
	}
	if img.Bounds().Dx() != 64 || img.Bounds().Dy() != 64 {
		t.Fatalf("normalized dimensions = %dx%d, want 64x64", img.Bounds().Dx(), img.Bounds().Dy())
	}
	rgba := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			rgba.Set(x, y, img.At(x, y))
		}
	}
	return rgba
}

func writeTestFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %q: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("write %q: %v", path, err)
	}
}

// -----------------------------------------------------------------------------
// Unit Tests: Multi-Format Decoding & 64x64 Normalization
// -----------------------------------------------------------------------------

func TestProjectIconDecodeMultiFormatNormalization(t *testing.T) {
	red := color.RGBA{R: 220, G: 40, B: 40, A: 255}
	green := color.RGBA{R: 30, G: 190, B: 70, A: 255}
	blue := color.RGBA{R: 40, G: 90, B: 230, A: 255}
	amber := color.RGBA{R: 235, G: 160, B: 30, A: 255}

	t.Run("PNG_rectangular_centered_fit", func(t *testing.T) {
		raw := encodePNGBytes(t, makeSolidRGBA(100, 50, red))
		b64, hash, err := decodeAndNormalizeProjectIcon(raw, ".png")
		if err != nil {
			t.Fatalf("decode PNG: %v", err)
		}
		out := decodeNormalizedBase64PNG(t, b64, hash)
		// 100x50 -> scaled to 64x32 centered at y in [16, 48).
		if a := out.RGBAAt(32, 4).A; a != 0 {
			t.Fatalf("expected top margin pixel transparent, got alpha=%d", a)
		}
		if a := out.RGBAAt(32, 60).A; a != 0 {
			t.Fatalf("expected bottom margin pixel transparent, got alpha=%d", a)
		}
		center := out.RGBAAt(32, 32)
		if center.A < 250 || center.R < 200 || center.G > 60 {
			t.Fatalf("unexpected center color %+v", center)
		}
	})

	t.Run("JPEG", func(t *testing.T) {
		raw := encodeJPEGBytes(t, makeSolidRGBA(80, 80, green))
		b64, hash, err := decodeAndNormalizeProjectIcon(raw, ".jpg")
		if err != nil {
			t.Fatalf("decode JPEG: %v", err)
		}
		out := decodeNormalizedBase64PNG(t, b64, hash)
		c := out.RGBAAt(32, 32)
		if c.A != 255 || c.G < 160 {
			t.Fatalf("unexpected JPEG center color %+v", c)
		}
	})

	t.Run("GIF", func(t *testing.T) {
		raw := encodeGIFBytes(t, makeSolidRGBA(48, 48, blue))
		b64, hash, err := decodeAndNormalizeProjectIcon(raw, ".gif")
		if err != nil {
			t.Fatalf("decode GIF: %v", err)
		}
		out := decodeNormalizedBase64PNG(t, b64, hash)
		c := out.RGBAAt(32, 32)
		if c.A != 255 || c.B < 200 {
			t.Fatalf("unexpected GIF center color %+v", c)
		}
	})

	t.Run("BMP", func(t *testing.T) {
		raw := encodeBMPBytes(t, makeSolidRGBA(64, 64, amber))
		b64, hash, err := decodeAndNormalizeProjectIcon(raw, ".bmp")
		if err != nil {
			t.Fatalf("decode BMP: %v", err)
		}
		out := decodeNormalizedBase64PNG(t, b64, hash)
		c := out.RGBAAt(32, 32)
		if c.A != 255 || c.R < 210 || c.G < 140 {
			t.Fatalf("unexpected BMP center color %+v", c)
		}
	})

	t.Run("TIFF", func(t *testing.T) {
		raw := encodeTIFFBytes(t, makeSolidRGBA(64, 64, blue))
		b64, hash, err := decodeAndNormalizeProjectIcon(raw, ".tiff")
		if err != nil {
			t.Fatalf("decode TIFF: %v", err)
		}
		out := decodeNormalizedBase64PNG(t, b64, hash)
		c := out.RGBAAt(32, 32)
		if c.A != 255 || c.B < 200 {
			t.Fatalf("unexpected TIFF center color %+v", c)
		}
	})

	t.Run("ICO_PNG_selection", func(t *testing.T) {
		// 16px red DIB, 64px green PNG, 256px blue PNG -> must prefer 64px green PNG.
		ico := buildICOContainer([]icoTestEntry{
			{w: 16, h: 16, bpp: 32, payload: buildDIB32Payload(16, 16, false, color.NRGBA{R: 220, G: 20, B: 20, A: 255})},
			{w: 256, h: 256, bpp: 32, payload: encodePNGBytes(t, makeSolidRGBA(256, 256, blue))},
			{w: 64, h: 64, bpp: 32, payload: encodePNGBytes(t, makeSolidRGBA(64, 64, green))},
		})
		b64, hash, err := decodeAndNormalizeProjectIcon(ico, ".ico")
		if err != nil {
			t.Fatalf("decode ICO (PNG): %v", err)
		}
		out := decodeNormalizedBase64PNG(t, b64, hash)
		c := out.RGBAAt(32, 32)
		if c.G < 170 || c.R > 60 || c.B > 100 {
			t.Fatalf("expected 64px green PNG entry, got %+v", c)
		}
	})

	t.Run("ICO_DIB_32bpp_bottomUp_and_topDown", func(t *testing.T) {
		for _, topDown := range []bool{false, true} {
			ico := buildICOContainer([]icoTestEntry{
				{w: 32, h: 32, bpp: 32, payload: buildDIB32Payload(32, 32, topDown, color.NRGBA{R: 15, G: 180, B: 220, A: 255})},
			})
			b64, hash, err := decodeAndNormalizeProjectIcon(ico, ".ico")
			if err != nil {
				t.Fatalf("decode ICO 32bpp DIB (topDown=%v): %v", topDown, err)
			}
			out := decodeNormalizedBase64PNG(t, b64, hash)
			c := out.RGBAAt(32, 32)
			if c.A < 250 || c.B < 200 || c.G < 160 {
				t.Fatalf("unexpected 32bpp DIB color (topDown=%v): %+v", topDown, c)
			}
		}
	})

	t.Run("ICO_DIB_24bpp_AND_mask_and_8bpp_paletted", func(t *testing.T) {
		ico24 := buildICOContainer([]icoTestEntry{
			{w: 64, h: 64, bpp: 24, payload: buildDIB24WithANDMaskPayload(64, 64, red, true)},
		})
		b64, hash, err := decodeAndNormalizeProjectIcon(ico24, ".ico")
		if err != nil {
			t.Fatalf("decode ICO 24bpp DIB: %v", err)
		}
		out24 := decodeNormalizedBase64PNG(t, b64, hash)
		if out24.RGBAAt(0, 0).A != 0 {
			t.Fatalf("expected masked top-left pixel transparent, got alpha=%d", out24.RGBAAt(0, 0).A)
		}
		if out24.RGBAAt(32, 32).R < 200 {
			t.Fatalf("expected opaque red center, got %+v", out24.RGBAAt(32, 32))
		}

		ico8 := buildICOContainer([]icoTestEntry{
			{w: 32, h: 32, bpp: 8, payload: buildDIB8PalettedPayload(32, 32, green)},
		})
		b64, hash, err = decodeAndNormalizeProjectIcon(ico8, ".ico")
		if err != nil {
			t.Fatalf("decode ICO 8bpp paletted DIB: %v", err)
		}
		out8 := decodeNormalizedBase64PNG(t, b64, hash)
		if out8.RGBAAt(32, 32).G < 160 {
			t.Fatalf("expected green 8bpp center, got %+v", out8.RGBAAt(32, 32))
		}

		ico4 := buildICOContainer([]icoTestEntry{
			{w: 32, h: 32, bpp: 4, payload: buildDIB4PalettedPayload(32, 32, blue)},
		})
		b64, hash, err = decodeAndNormalizeProjectIcon(ico4, ".ico")
		if err != nil {
			t.Fatalf("decode ICO 4bpp paletted DIB: %v", err)
		}
		out4 := decodeNormalizedBase64PNG(t, b64, hash)
		if out4.RGBAAt(32, 32).B < 200 {
			t.Fatalf("expected blue 4bpp center, got %+v", out4.RGBAAt(32, 32))
		}

		ico1 := buildICOContainer([]icoTestEntry{
			{w: 32, h: 32, bpp: 1, payload: buildDIB1PalettedPayload(32, 32, amber)},
		})
		b64, hash, err = decodeAndNormalizeProjectIcon(ico1, ".ico")
		if err != nil {
			t.Fatalf("decode ICO 1bpp paletted DIB: %v", err)
		}
		out1 := decodeNormalizedBase64PNG(t, b64, hash)
		if out1.RGBAAt(32, 32).R < 200 {
			t.Fatalf("expected amber 1bpp center, got %+v", out1.RGBAAt(32, 32))
		}

		// Legacy 32bpp BGRX DIB where every alpha byte is 0 falls back to AND mask (opaque).
		ico32Legacy := buildICOContainer([]icoTestEntry{
			{w: 32, h: 32, bpp: 32, payload: buildDIB32Payload(32, 32, false, color.NRGBA{R: 210, G: 50, B: 180, A: 0})},
		})
		b64, hash, err = decodeAndNormalizeProjectIcon(ico32Legacy, ".ico")
		if err != nil {
			t.Fatalf("decode legacy 32bpp BGRX DIB: %v", err)
		}
		outLegacy := decodeNormalizedBase64PNG(t, b64, hash)
		if outLegacy.RGBAAt(32, 32).A < 250 || outLegacy.RGBAAt(32, 32).R < 180 {
			t.Fatalf("expected opaque magenta legacy 32bpp DIB center, got %+v", outLegacy.RGBAAt(32, 32))
		}
	})

	t.Run("ICNS_PNG_chunk_priority", func(t *testing.T) {
		// Provide icp4 (16px red), ic08 (256px blue), icp6 (64px green) -> icp6 should win.
		icns := buildICNSContainer([]icnsTestChunk{
			{tag: "icp4", payload: encodePNGBytes(t, makeSolidRGBA(16, 16, red))},
			{tag: "ic08", payload: encodePNGBytes(t, makeSolidRGBA(256, 256, blue))},
			{tag: "icp6", payload: encodePNGBytes(t, makeSolidRGBA(64, 64, green))},
		})
		b64, hash, err := decodeAndNormalizeProjectIcon(icns, ".icns")
		if err != nil {
			t.Fatalf("decode ICNS: %v", err)
		}
		out := decodeNormalizedBase64PNG(t, b64, hash)
		c := out.RGBAAt(32, 32)
		if c.G < 170 || c.R > 60 {
			t.Fatalf("expected icp6 green chunk, got %+v", c)
		}
	})

	t.Run("SVG_oksvg_rasterization", func(t *testing.T) {
		svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><rect x="10" y="10" width="80" height="80" rx="12" fill="#2563EB"/></svg>`)
		b64, hash, err := decodeAndNormalizeProjectIcon(svg, ".svg")
		if err != nil {
			t.Fatalf("decode SVG: %v", err)
		}
		out := decodeNormalizedBase64PNG(t, b64, hash)
		c := out.RGBAAt(32, 32)
		if c.A < 250 || c.B < 200 {
			t.Fatalf("expected blue rasterized SVG center, got %+v", c)
		}
		if out.RGBAAt(0, 0).A != 0 {
			t.Fatalf("expected SVG transparent corner, got alpha=%d", out.RGBAAt(0, 0).A)
		}

		// SVG without viewBox (declared width/height)
		svgNoVB := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="80" height="80"><circle cx="40" cy="40" r="30" fill="#10B981"/></svg>`)
		b64, hash, err = decodeAndNormalizeProjectIcon(svgNoVB, ".svg")
		if err != nil {
			t.Fatalf("decode SVG without viewBox: %v", err)
		}
		outNoVB := decodeNormalizedBase64PNG(t, b64, hash)
		if outNoVB.RGBAAt(32, 32).G < 150 {
			t.Fatalf("expected green center for no-viewBox SVG, got %+v", outNoVB.RGBAAt(32, 32))
		}

		// SVG without viewBox or width/height falls back to 64x64.
		svgFallback := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><rect x="8" y="8" width="48" height="48" fill="#EF4444"/></svg>`)
		b64, hash, err = decodeAndNormalizeProjectIcon(svgFallback, ".svg")
		if err != nil {
			t.Fatalf("decode SVG fallback viewBox: %v", err)
		}
		outFallback := decodeNormalizedBase64PNG(t, b64, hash)
		if outFallback.RGBAAt(32, 32).R < 200 {
			t.Fatalf("expected red center for fallback SVG, got %+v", outFallback.RGBAAt(32, 32))
		}

		// SVG using currentColor.
		svgCC := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="currentColor" d="M2 2h20v20H2z"/></svg>`)
		b64, hash, err = decodeAndNormalizeProjectIcon(svgCC, ".svg")
		if err != nil {
			t.Fatalf("decode currentColor SVG: %v", err)
		}
		outCC := decodeNormalizedBase64PNG(t, b64, hash)
		if outCC.RGBAAt(32, 32).A < 200 {
			t.Fatalf("expected opaque center for currentColor SVG, got %+v", outCC.RGBAAt(32, 32))
		}
	})
}

func TestProjectIconSecurityAndQualityGuards(t *testing.T) {
	red := color.RGBA{R: 220, G: 50, B: 50, A: 255}

	t.Run("reject_banner_aspect_ratio_raster_and_svg", func(t *testing.T) {
		bannerPNG := encodePNGBytes(t, makeSolidRGBA(300, 100, red))
		if _, _, err := decodeAndNormalizeProjectIcon(bannerPNG, ".png"); err == nil {
			t.Fatalf("expected 300x100 banner PNG (ratio 3.0 > 2.2) to be rejected")
		}

		bannerSVG := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 300 100"><rect width="300" height="100" fill="#ff0000"/></svg>`)
		if _, _, err := decodeAndNormalizeProjectIcon(bannerSVG, ".svg"); err == nil {
			t.Fatalf("expected 300x100 banner SVG to be rejected")
		}
	})

	t.Run("reject_oversize_files", func(t *testing.T) {
		dir := t.TempDir()
		bigRaster := filepath.Join(dir, "huge.png")
		writeTestFile(t, bigRaster, make([]byte, projectIconMaxRasterBytes+16))
		if _, _, err := decodeAndNormalizeProjectIconFile(bigRaster); err == nil {
			t.Fatalf("expected >2MiB raster file to be rejected")
		}

		bigSVG := filepath.Join(dir, "huge.svg")
		buf := append([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><!--`), bytes.Repeat([]byte("a"), projectIconMaxSVGBytes)...)
		buf = append(buf, []byte(`--><rect width="64" height="64" fill="red"/></svg>`)...)
		writeTestFile(t, bigSVG, buf)
		if _, _, err := decodeAndNormalizeProjectIconFile(bigSVG); err == nil {
			t.Fatalf("expected >512KiB SVG file to be rejected")
		}
	})

	t.Run("reject_transparent_and_unsafe_svg", func(t *testing.T) {
		emptyPNG := encodePNGBytes(t, image.NewRGBA(image.Rect(0, 0, 64, 64)))
		if _, _, err := decodeAndNormalizeProjectIcon(emptyPNG, ".png"); err == nil {
			t.Fatalf("expected fully transparent PNG to be rejected")
		}

		entitySVG := []byte(`<!DOCTYPE svg [<!ENTITY lol "lol">]><svg viewBox="0 0 64 64"><rect width="64" height="64" fill="red"/></svg>`)
		if _, _, err := decodeAndNormalizeProjectIcon(entitySVG, ".svg"); err == nil {
			t.Fatalf("expected SVG with <!ENTITY/<!DOCTYPE internal subset to be rejected")
		}

		scriptSVG := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><script>alert(1)</script><rect width="64" height="64" fill="red"/></svg>`)
		if _, _, err := decodeAndNormalizeProjectIcon(scriptSVG, ".svg"); err == nil {
			t.Fatalf("expected SVG with <script> to be rejected")
		}

		emptySVG := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"></svg>`)
		if _, _, err := decodeAndNormalizeProjectIcon(emptySVG, ".svg"); err == nil {
			t.Fatalf("expected empty transparent SVG to be rejected")
		}
	})

	t.Run("corrupt_primary_falls_through_to_valid_candidate", func(t *testing.T) {
		repo := t.TempDir()
		writeTestFile(t, filepath.Join(repo, ".skein", "icon.png"), []byte("not-a-valid-png"))
		writeTestFile(t, filepath.Join(repo, "icon.svg"), []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"></svg>`))
		writeTestFile(t, filepath.Join(repo, "favicon.png"), encodePNGBytes(t, makeSolidRGBA(64, 64, red)))

		got, ok := DiscoverProjectIcon(repo)
		if !ok {
			t.Fatalf("expected discovery to fall through to favicon.png")
		}
		if got.IconSource != "favicon.png" {
			t.Fatalf("IconSource = %q, want %q", got.IconSource, "favicon.png")
		}
		decodeNormalizedBase64PNG(t, got.IconPNGBase64, got.IconHash)
	})

	t.Run("reject_path_traversal_and_symlink_escape", func(t *testing.T) {
		parent := t.TempDir()
		outside := filepath.Join(parent, "secret.png")
		writeTestFile(t, outside, encodePNGBytes(t, makeSolidRGBA(64, 64, red)))

		repo := filepath.Join(parent, "repo")
		if err := os.MkdirAll(repo, 0o755); err != nil {
			t.Fatalf("mkdir repo: %v", err)
		}
		// Traversal via mygo.json must be rejected.
		writeTestFile(t, filepath.Join(repo, "mygo.json"), []byte(`{"icon":"../secret.png"}`))
		if got, ok := DiscoverProjectIcon(repo); ok {
			t.Fatalf("expected traversal outside repoRoot to be rejected, got %+v", got)
		}

		// Symlink escape inside .skein/icon.png must also be rejected when OS permits creating symlinks.
		linkPath := filepath.Join(repo, ".skein", "icon.png")
		if err := os.MkdirAll(filepath.Dir(linkPath), 0o755); err != nil {
			t.Fatalf("mkdir .skein: %v", err)
		}
		if err := os.Symlink(outside, linkPath); err == nil {
			if got, ok := DiscoverProjectIcon(repo); ok {
				t.Fatalf("expected symlink escape outside repoRoot to be rejected, got %+v", got)
			}
		}
	})
}

// -----------------------------------------------------------------------------
// Unit Tests: Manifest & Convention Discovery
// -----------------------------------------------------------------------------

func TestProjectIconManifestDiscovery(t *testing.T) {
	red := encodePNGBytes(t, makeSolidRGBA(64, 64, color.RGBA{R: 220, G: 40, B: 40, A: 255}))
	green128 := encodePNGBytes(t, makeSolidRGBA(128, 128, color.RGBA{R: 30, G: 200, B: 80, A: 255}))
	blue32 := encodePNGBytes(t, makeSolidRGBA(32, 32, color.RGBA{R: 40, G: 90, B: 230, A: 255}))
	amber192 := encodePNGBytes(t, makeSolidRGBA(192, 192, color.RGBA{R: 235, G: 160, B: 30, A: 255}))

	t.Run("skein_override_beats_all", func(t *testing.T) {
		repo := t.TempDir()
		writeTestFile(t, filepath.Join(repo, ".skein", "icon.png"), red)
		writeTestFile(t, filepath.Join(repo, "mygo.json"), []byte(`{"icon":"resources/icon.png"}`))
		writeTestFile(t, filepath.Join(repo, "resources", "icon.png"), green128)
		got, ok := DiscoverProjectIcon(repo)
		if !ok || got.IconSource != ".skein/icon.png" {
			t.Fatalf("got ok=%v source=%q, want .skein/icon.png", ok, got.IconSource)
		}
	})

	t.Run("apps_desktop_mygo_json", func(t *testing.T) {
		repo := t.TempDir()
		writeTestFile(t, filepath.Join(repo, "apps", "desktop", "mygo.json"), []byte(`{"name":"skein","icon":"resources/icon.png"}`))
		writeTestFile(t, filepath.Join(repo, "apps", "desktop", "resources", "icon.png"), green128)
		writeTestFile(t, filepath.Join(repo, "favicon.png"), red)

		got, ok := DiscoverProjectIcon(repo)
		if !ok || got.IconSource != "apps/desktop/resources/icon.png" {
			t.Fatalf("got ok=%v source=%q, want apps/desktop/resources/icon.png", ok, got.IconSource)
		}
	})

	t.Run("actual_skein_repo_root", func(t *testing.T) {
		repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
		if err != nil {
			t.Skip("cannot resolve repo root")
		}
		if _, err := os.Stat(filepath.Join(repoRoot, "apps", "desktop", "mygo.json")); err != nil {
			t.Skip("skein desktop mygo.json not present")
		}
		got, ok := DiscoverProjectIcon(repoRoot)
		if !ok {
			t.Fatalf("expected DiscoverProjectIcon to find Skein's desktop logo")
		}
		if got.IconSource != "apps/desktop/resources/icon.png" {
			t.Fatalf("IconSource = %q, want %q", got.IconSource, "apps/desktop/resources/icon.png")
		}
		decodeNormalizedBase64PNG(t, got.IconPNGBase64, got.IconHash)
	})

	t.Run("tauri_conf_json_ranking", func(t *testing.T) {
		repo := t.TempDir()
		writeTestFile(t, filepath.Join(repo, "src-tauri", "tauri.conf.json"), []byte(`{
			"bundle": {
				"icon": ["icons/32x32.png", "icons/icon.ico", "icons/128x128.png", "icons/icon.icns"]
			}
		}`))
		writeTestFile(t, filepath.Join(repo, "src-tauri", "icons", "32x32.png"), blue32)
		writeTestFile(t, filepath.Join(repo, "src-tauri", "icons", "128x128.png"), green128)
		writeTestFile(t, filepath.Join(repo, "src-tauri", "icons", "icon.ico"), buildICOContainer([]icoTestEntry{
			{w: 32, h: 32, bpp: 32, payload: buildDIB32Payload(32, 32, false, color.NRGBA{R: 255, A: 255})},
		}))
		writeTestFile(t, filepath.Join(repo, "src-tauri", "icons", "icon.icns"), buildICNSContainer([]icnsTestChunk{
			{tag: "icp6", payload: red},
		}))

		got, ok := DiscoverProjectIcon(repo)
		if !ok || got.IconSource != "src-tauri/icons/128x128.png" {
			t.Fatalf("got ok=%v source=%q, want src-tauri/icons/128x128.png", ok, got.IconSource)
		}
	})

	t.Run("manifest_webmanifest_ranking", func(t *testing.T) {
		repo := t.TempDir()
		writeTestFile(t, filepath.Join(repo, "public", "manifest.webmanifest"), []byte(`{
			"icons": [
				{"src": "/mono-192.png", "sizes": "192x192", "type": "image/png", "purpose": "monochrome"},
				{"src": "/small-32.png", "sizes": "32x32", "type": "image/png"},
				{"src": "/brand-192.png?v=2", "sizes": "192x192", "type": "image/png", "purpose": "any"}
			]
		}`))
		writeTestFile(t, filepath.Join(repo, "public", "mono-192.png"), red)
		writeTestFile(t, filepath.Join(repo, "public", "small-32.png"), blue32)
		writeTestFile(t, filepath.Join(repo, "public", "brand-192.png"), amber192)

		got, ok := DiscoverProjectIcon(repo)
		if !ok || got.IconSource != "public/brand-192.png" {
			t.Fatalf("got ok=%v source=%q, want public/brand-192.png", ok, got.IconSource)
		}
	})

	t.Run("index_html_links_and_filtering", func(t *testing.T) {
		repo := t.TempDir()
		writeTestFile(t, filepath.Join(repo, "index.html"), []byte(`<!doctype html>
<html><head>
  <!-- <link rel="apple-touch-icon" href="/commented.png"> -->
  <link rel="icon" href="https://cdn.example.com/remote.png">
  <link rel="icon" href="data:image/png;base64,AAAA">
  <link rel="shortcut icon" href="/favicon.ico">
  <link rel="icon" type="image/png" href="/brand.png?hash=123">
</head></html>`))
		writeTestFile(t, filepath.Join(repo, "public", "commented.png"), red)
		writeTestFile(t, filepath.Join(repo, "public", "favicon.ico"), buildICOContainer([]icoTestEntry{
			{w: 32, h: 32, bpp: 32, payload: buildDIB32Payload(32, 32, false, color.NRGBA{R: 255, A: 255})},
		}))
		writeTestFile(t, filepath.Join(repo, "public", "brand.png"), green128)

		got, ok := DiscoverProjectIcon(repo)
		if !ok || got.IconSource != "public/brand.png" {
			t.Fatalf("got ok=%v source=%q, want public/brand.png", ok, got.IconSource)
		}
	})

	t.Run("wails_app_and_package_json", func(t *testing.T) {
		repoWails := t.TempDir()
		writeTestFile(t, filepath.Join(repoWails, "wails.json"), []byte(`{"name":"demo"}`))
		writeTestFile(t, filepath.Join(repoWails, "build", "appicon.png"), green128)
		got, ok := DiscoverProjectIcon(repoWails)
		if !ok || got.IconSource != "build/appicon.png" {
			t.Fatalf("wails.json: got ok=%v source=%q, want build/appicon.png", ok, got.IconSource)
		}

		repoExpo := t.TempDir()
		writeTestFile(t, filepath.Join(repoExpo, "app.json"), []byte(`{"expo":{"icon":"./assets/expo.png"}}`))
		writeTestFile(t, filepath.Join(repoExpo, "assets", "expo.png"), amber192)
		got, ok = DiscoverProjectIcon(repoExpo)
		if !ok || got.IconSource != "assets/expo.png" {
			t.Fatalf("app.json expo.icon: got ok=%v source=%q, want assets/expo.png", ok, got.IconSource)
		}

		repoPkg := t.TempDir()
		writeTestFile(t, filepath.Join(repoPkg, "package.json"), []byte(`{"name":"electron-app","build":{"icon":"desktop/app.png"}}`))
		writeTestFile(t, filepath.Join(repoPkg, "desktop", "app.png"), red)
		got, ok = DiscoverProjectIcon(repoPkg)
		if !ok || got.IconSource != "desktop/app.png" {
			t.Fatalf("package.json build.icon: got ok=%v source=%q, want desktop/app.png", ok, got.IconSource)
		}
	})

	t.Run("tier2_ios_appiconset_and_shallow_monorepo", func(t *testing.T) {
		repoIOS := t.TempDir()
		appIconDir := filepath.Join(repoIOS, "ios", "DemoApp", "Assets.xcassets", "AppIcon.appiconset")
		writeTestFile(t, filepath.Join(appIconDir, "icon-32.png"), blue32)
		writeTestFile(t, filepath.Join(appIconDir, "icon-192.png"), amber192)
		got, ok := DiscoverProjectIcon(repoIOS)
		if !ok || got.IconSource != "ios/DemoApp/Assets.xcassets/AppIcon.appiconset/icon-192.png" {
			t.Fatalf("got ok=%v source=%q, want largest AppIcon.appiconset PNG", ok, got.IconSource)
		}

		repoMono := t.TempDir()
		writeTestFile(t, filepath.Join(repoMono, "apps", "web", "public", "favicon.png"), red)
		got, ok = DiscoverProjectIcon(repoMono)
		if !ok || got.IconSource != "apps/web/public/favicon.png" {
			t.Fatalf("got ok=%v source=%q, want apps/web/public/favicon.png", ok, got.IconSource)
		}
	})
}

// -----------------------------------------------------------------------------
// Integration Tests: Lazy Async Trigger, Push Broadcast, Caching & Refresh
// -----------------------------------------------------------------------------

type iconTestDriver struct {
	kind protocol.HarnessKind
}

func (d *iconTestDriver) Kind() protocol.HarnessKind { return d.kind }

func (d *iconTestDriver) Probe(context.Context) (protocol.HarnessInfo, error) {
	return protocol.HarnessInfo{
		Kind:        d.kind,
		DisplayName: "Mock Icon Driver",
		Available:   true,
		Capabilities: protocol.Capabilities{
			CanSteer:       true,
			CanResume:      true,
			SupportsCancel: true,
		},
	}, nil
}

func (d *iconTestDriver) StartSession(_ context.Context, cfg adapter.SessionConfig) (adapter.SessionHandle, error) {
	sessCtx, cancel := context.WithCancel(context.Background())
	return &iconTestHandle{
		kind:    d.kind,
		cfg:     cfg,
		sessCtx: sessCtx,
		cancel:  cancel,
	}, nil
}

type iconTestHandle struct {
	kind    protocol.HarnessKind
	cfg     adapter.SessionConfig
	sessCtx context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
}

func (h *iconTestHandle) Kind() protocol.HarnessKind { return h.kind }
func (h *iconTestHandle) Capabilities() protocol.Capabilities {
	return protocol.Capabilities{CanSteer: true, CanResume: true, SupportsCancel: true}
}
func (h *iconTestHandle) StartTurn(_ context.Context, req adapter.TurnRequest) error {
	h.wg.Add(1)
	go func() {
		defer h.wg.Done()
		_ = h.cfg.Sink.Emit(h.sessCtx, protocol.EventMessageCompleted, req.TurnID, protocol.MessageCompletedPayload{
			MessageID: "msg_" + req.TurnID,
			Role:      protocol.RoleAssistant,
			Content:   "ok: " + req.Prompt,
		})
		_ = h.cfg.Sink.Emit(h.sessCtx, protocol.EventTurnCompleted, req.TurnID, protocol.TurnCompletedPayload{
			TurnID:     req.TurnID,
			StopReason: "end_turn",
		})
	}()
	return nil
}
func (h *iconTestHandle) SteerTurn(context.Context, adapter.SteerRequest) error { return nil }
func (h *iconTestHandle) CancelTurn(context.Context, string) error              { return nil }
func (h *iconTestHandle) SetModel(context.Context, string) error                { return nil }
func (h *iconTestHandle) SetAccessMode(context.Context, protocol.AccessMode) error {
	return nil
}
func (h *iconTestHandle) Close() error {
	h.cancel()
	h.wg.Wait()
	return nil
}

type iconTestWireFrame struct {
	JSONRPC string             `json:"jsonrpc"`
	ID      *protocol.ID       `json:"id,omitempty"`
	Method  string             `json:"method,omitempty"`
	Params  json.RawMessage    `json:"params,omitempty"`
	Result  json.RawMessage    `json:"result,omitempty"`
	Error   *protocol.RPCError `json:"error,omitempty"`
}

type iconTestRPCClient struct {
	stream  transport.Stream
	writeMu sync.Mutex
	nextID  atomic.Int64

	pendMu  sync.Mutex
	pending map[string]chan iconTestWireFrame

	eventsCh         chan protocol.EventEnvelope
	projectUpdatedCh chan protocol.Project

	doneCh    chan struct{}
	closeOnce sync.Once
}

func dialIconTestRPC(t *testing.T, ctx context.Context, srv *Server) *iconTestRPCClient {
	t.Helper()
	stream, err := transport.NewLocalDialer().Dial(ctx, transport.EndpointConfig{
		HostID:      "local",
		PrimaryMode: protocol.TransportLocal,
		Address:     srv.LoopbackWSURL(),
		Token:       srv.LocalToken(),
	})
	if err != nil {
		t.Fatalf("LocalDialer.Dial: %v", err)
	}
	c := &iconTestRPCClient{
		stream:           stream,
		pending:          make(map[string]chan iconTestWireFrame),
		eventsCh:         make(chan protocol.EventEnvelope, 128),
		projectUpdatedCh: make(chan protocol.Project, 32),
		doneCh:           make(chan struct{}),
	}
	go c.readLoop()
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func (c *iconTestRPCClient) readLoop() {
	defer func() {
		c.pendMu.Lock()
		for k, ch := range c.pending {
			close(ch)
			delete(c.pending, k)
		}
		c.pendMu.Unlock()
		close(c.doneCh)
	}()
	for {
		raw, err := c.stream.ReadFrame(context.Background())
		if err != nil {
			return
		}
		var frame iconTestWireFrame
		if json.Unmarshal(raw, &frame) != nil {
			continue
		}
		if frame.Method != "" && (frame.ID == nil || frame.ID.IsZero()) {
			switch frame.Method {
			case protocol.NotifyEvent:
				var env protocol.EventEnvelope
				if json.Unmarshal(frame.Params, &env) == nil {
					select {
					case c.eventsCh <- env:
					default:
					}
				}
			case protocol.NotifyProjectUpdated:
				var payload protocol.ProjectUpdatedPayload
				if json.Unmarshal(frame.Params, &payload) == nil {
					select {
					case c.projectUpdatedCh <- payload.Project:
					default:
					}
				}
			}
			continue
		}
		if frame.ID != nil && !frame.ID.IsZero() {
			key := frame.ID.String()
			c.pendMu.Lock()
			ch, ok := c.pending[key]
			if ok {
				delete(c.pending, key)
			}
			c.pendMu.Unlock()
			if ok {
				ch <- frame
			}
		}
	}
}

func (c *iconTestRPCClient) Call(ctx context.Context, method string, params any, out any) error {
	id := protocol.IntID(c.nextID.Add(1))
	req, err := protocol.NewRequest(id, method, params)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(req)
	if err != nil {
		return err
	}
	respCh := make(chan iconTestWireFrame, 1)
	key := id.String()
	c.pendMu.Lock()
	c.pending[key] = respCh
	c.pendMu.Unlock()

	c.writeMu.Lock()
	writeErr := c.stream.WriteFrame(ctx, raw)
	c.writeMu.Unlock()
	if writeErr != nil {
		c.pendMu.Lock()
		delete(c.pending, key)
		c.pendMu.Unlock()
		return writeErr
	}
	select {
	case frame, ok := <-respCh:
		if !ok {
			return errors.New("rpc stream closed before response")
		}
		if frame.Error != nil {
			return frame.Error
		}
		if out != nil && len(bytes.TrimSpace(frame.Result)) > 0 {
			return json.Unmarshal(frame.Result, out)
		}
		return nil
	case <-ctx.Done():
		c.pendMu.Lock()
		delete(c.pending, key)
		c.pendMu.Unlock()
		return ctx.Err()
	}
}

func (c *iconTestRPCClient) WaitForTurnCompleted(t *testing.T, srv *Server, sessionID, turnID string, timeout time.Duration) {
	t.Helper()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case env := <-c.eventsCh:
			if env.Type == protocol.EventTurnCompleted && env.TurnID == turnID {
				return
			}
		case <-ticker.C:
			if srv != nil && !srv.Orchestrator().IsSessionRunning(sessionID) {
				if page, err := srv.Store().ReplayEvents(context.Background(), protocol.ReplayEventsParams{
					SessionID: sessionID,
					Limit:     200,
				}); err == nil {
					for _, ev := range page.Events {
						if ev.Type == protocol.EventTurnCompleted && ev.TurnID == turnID {
							return
						}
					}
				}
			}
		case <-timer.C:
			t.Fatalf("timed out waiting for turn %q to complete", turnID)
		}
	}
}

func (c *iconTestRPCClient) WaitForProjectUpdated(t *testing.T, timeout time.Duration) protocol.Project {
	t.Helper()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case p := <-c.projectUpdatedCh:
		return p
	case <-timer.C:
		t.Fatalf("timed out waiting for project.updated notification")
		return protocol.Project{}
	}
}

func (c *iconTestRPCClient) AssertNoProjectUpdated(t *testing.T, wait time.Duration) {
	t.Helper()
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case p := <-c.projectUpdatedCh:
		t.Fatalf("unexpected project.updated notification received: id=%q hash=%q source=%q", p.ID, p.IconHash, p.IconSource)
	case <-timer.C:
	}
}

func (c *iconTestRPCClient) Close() error {
	var err error
	c.closeOnce.Do(func() {
		err = c.stream.Close()
		<-c.doneCh
	})
	return err
}

func initIconTestGitRepo(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
	run("init")
	run("config", "user.name", "Skein Test")
	run("config", "user.email", "test@skein.local")
	run("config", "core.autocrlf", "false")
	writeTestFile(t, filepath.Join(repo, "README.md"), []byte("hello\n"))
	run("add", "README.md")
	run("commit", "-m", "init")
	run("branch", "-M", "main")
	return repo
}

func startIconTestServer(t *testing.T) (*Server, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	srv, err := NewServer(ctx, Config{
		HomeDir:            filepath.Join(t.TempDir(), "skein-home"),
		LoopbackListen:     "127.0.0.1:0",
		DisableAutoWSS:     true,
		SkipCatalogPrewarm: true,
		Drivers:            []adapter.Driver{&iconTestDriver{kind: protocol.HarnessCodex}},
	})
	if err != nil {
		cancel()
		t.Fatalf("NewServer: %v", err)
	}
	if err := srv.Start(ctx); err != nil {
		cancel()
		t.Fatalf("Server.Start: %v", err)
	}
	t.Cleanup(func() {
		cancel()
		shCtx, shCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shCancel()
		if err := srv.Shutdown(shCtx); err != nil {
			t.Errorf("Server.Shutdown: %v", err)
		}
	})
	return srv, cancel
}

func TestProjectIconLazyLifecycleIntegration(t *testing.T) {
	repo := initIconTestGitRepo(t)
	iconPath := filepath.Join(repo, "resources", "icon.png")
	writeTestFile(t, filepath.Join(repo, "mygo.json"), []byte(`{"name":"demo","icon":"resources/icon.png"}`))
	writeTestFile(t, iconPath, encodePNGBytes(t, makeSolidRGBA(128, 128, color.RGBA{R: 25, G: 130, B: 235, A: 255})))

	srv, _ := startIconTestServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	cli := dialIconTestRPC(t, ctx, srv)
	var subRes SubscribeEventsResult
	if err := cli.Call(ctx, protocol.MethodEventsSubscribe, protocol.SubscribeEventsParams{}, &subRes); err != nil {
		t.Fatalf("events.subscribe: %v", err)
	}

	// 1. project.open & project.list must NOT probe disk; icons remain empty initially.
	var openRes ProjectOpenResult
	if err := cli.Call(ctx, protocol.MethodProjectOpen, ProjectOpenParams{Path: repo}, &openRes); err != nil {
		t.Fatalf("project.open: %v", err)
	}
	if openRes.IconPNGBase64 != "" || openRes.IconHash != "" || openRes.IconSource != "" {
		t.Fatalf("project.open must not probe icon eagerly, got hash=%q source=%q", openRes.IconHash, openRes.IconSource)
	}
	var listed []protocol.Project
	if err := cli.Call(ctx, protocol.MethodProjectList, nil, &listed); err != nil {
		t.Fatalf("project.list: %v", err)
	}
	if len(listed) != 1 || listed[0].IconHash != "" || listed[0].IconPNGBase64 != "" {
		t.Fatalf("project.list before turn.start must have empty icon, got %+v", listed)
	}
	cli.AssertNoProjectUpdated(t, 120*time.Millisecond)

	// 2. session.create still must NOT trigger icon probe.
	var sess protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: openRes.ID,
		Harness:   protocol.HarnessCodex,
	}, &sess); err != nil {
		t.Fatalf("session.create: %v", err)
	}
	cli.AssertNoProjectUpdated(t, 150*time.Millisecond)
	if st, err := srv.Store().GetProjectIconState(ctx, openRes.ID); err != nil || st.IconProbedAtMs != 0 || st.IconHash != "" {
		t.Fatalf("expected zero icon probe before turn.start, got state=%+v err=%v", st, err)
	}

	// 3. turn.start triggers lazy async probe and pushes NotifyProjectUpdated to admin WS client.
	var turn1 StartTurnRPCResult
	if err := cli.Call(ctx, protocol.MethodTurnStart, StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sess.ID, Prompt: "first turn"},
	}, &turn1); err != nil {
		t.Fatalf("turn.start #1: %v", err)
	}

	pushed1 := cli.WaitForProjectUpdated(t, 5*time.Second)
	cli.WaitForTurnCompleted(t, srv, sess.ID, turn1.TurnID, 5*time.Second)

	if pushed1.ID != openRes.ID {
		t.Fatalf("project.updated ID = %q, want %q", pushed1.ID, openRes.ID)
	}
	if pushed1.IconSource != "resources/icon.png" {
		t.Fatalf("project.updated IconSource = %q, want %q", pushed1.IconSource, "resources/icon.png")
	}
	if len(pushed1.IconHash) != 16 || pushed1.IconPNGBase64 == "" {
		t.Fatalf("expected 16-char hash and non-empty base64 PNG, got hash=%q b64len=%d", pushed1.IconHash, len(pushed1.IconPNGBase64))
	}
	decodeNormalizedBase64PNG(t, pushed1.IconPNGBase64, pushed1.IconHash)

	// 4. Subsequent project.list returns persisted icon; reopening project.open preserves it.
	listed = nil
	if err := cli.Call(ctx, protocol.MethodProjectList, nil, &listed); err != nil {
		t.Fatalf("project.list after probe: %v", err)
	}
	if len(listed) != 1 || listed[0].IconHash != pushed1.IconHash || listed[0].IconPNGBase64 != pushed1.IconPNGBase64 {
		t.Fatalf("project.list did not return persisted icon: got %+v", listed)
	}

	var reopenRes ProjectOpenResult
	if err := cli.Call(ctx, protocol.MethodProjectOpen, ProjectOpenParams{Path: repo}, &reopenRes); err != nil {
		t.Fatalf("project.open reopen: %v", err)
	}
	if reopenRes.IconHash != pushed1.IconHash || reopenRes.IconPNGBase64 != pushed1.IconPNGBase64 || reopenRes.IconSource != pushed1.IconSource {
		t.Fatalf("reopening project.open did not preserve cached icon: got hash=%q source=%q", reopenRes.IconHash, reopenRes.IconSource)
	}

	// 5. Subsequent turn.start with unchanged mtime hits fast path (no redundant broadcast).
	var turn2 StartTurnRPCResult
	if err := cli.Call(ctx, protocol.MethodTurnStart, StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sess.ID, Prompt: "second turn unchanged"},
	}, &turn2); err != nil {
		t.Fatalf("turn.start #2: %v", err)
	}
	cli.WaitForTurnCompleted(t, srv, sess.ID, turn2.TurnID, 5*time.Second)
	cli.AssertNoProjectUpdated(t, 200*time.Millisecond)

	// 6. Updating source icon content + mtime refreshes and pushes new IconHash.
	oldStat, err := os.Stat(iconPath)
	if err != nil {
		t.Fatalf("stat iconPath: %v", err)
	}
	writeTestFile(t, iconPath, encodePNGBytes(t, makeSolidRGBA(128, 128, color.RGBA{R: 230, G: 70, B: 30, A: 255})))
	bumpedTime := oldStat.ModTime().Add(5 * time.Second)
	if err := os.Chtimes(iconPath, bumpedTime, bumpedTime); err != nil {
		t.Fatalf("chtimes iconPath: %v", err)
	}

	var turn3 StartTurnRPCResult
	if err := cli.Call(ctx, protocol.MethodTurnStart, StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sess.ID, Prompt: "third turn updated icon"},
	}, &turn3); err != nil {
		t.Fatalf("turn.start #3: %v", err)
	}
	pushed2 := cli.WaitForProjectUpdated(t, 5*time.Second)
	cli.WaitForTurnCompleted(t, srv, sess.ID, turn3.TurnID, 5*time.Second)

	if pushed2.IconHash == "" || pushed2.IconHash == pushed1.IconHash {
		t.Fatalf("expected refreshed distinct IconHash, prev=%q got=%q", pushed1.IconHash, pushed2.IconHash)
	}
	decodeNormalizedBase64PNG(t, pushed2.IconPNGBase64, pushed2.IconHash)

	// 7. Deleting source icon and starting a new turn clears cached icon and broadcasts empty hash.
	if err := os.Remove(iconPath); err != nil {
		t.Fatalf("remove iconPath: %v", err)
	}
	var turn4 StartTurnRPCResult
	if err := cli.Call(ctx, protocol.MethodTurnStart, StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sess.ID, Prompt: "fourth turn deleted icon"},
	}, &turn4); err != nil {
		t.Fatalf("turn.start #4: %v", err)
	}
	pushed3 := cli.WaitForProjectUpdated(t, 5*time.Second)
	cli.WaitForTurnCompleted(t, srv, sess.ID, turn4.TurnID, 5*time.Second)

	if pushed3.IconHash != "" || pushed3.IconPNGBase64 != "" || pushed3.IconSource != "" {
		t.Fatalf("expected cleared icon after source deletion, got hash=%q source=%q", pushed3.IconHash, pushed3.IconSource)
	}
}

func TestProjectIconNegativeProbeCooldown(t *testing.T) {
	repo := initIconTestGitRepo(t)
	srv, _ := startIconTestServer(t)

	var clockMu sync.Mutex
	fakeNow := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	srv.projectIcons.setNowFn(func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return fakeNow
	})
	srv.projectIcons.setNegativeCooldown(10 * time.Minute)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	cli := dialIconTestRPC(t, ctx, srv)
	var subRes SubscribeEventsResult
	if err := cli.Call(ctx, protocol.MethodEventsSubscribe, protocol.SubscribeEventsParams{}, &subRes); err != nil {
		t.Fatalf("events.subscribe: %v", err)
	}

	var openRes ProjectOpenResult
	if err := cli.Call(ctx, protocol.MethodProjectOpen, ProjectOpenParams{Path: repo}, &openRes); err != nil {
		t.Fatalf("project.open: %v", err)
	}
	var sess protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: openRes.ID,
		Harness:   protocol.HarnessCodex,
	}, &sess); err != nil {
		t.Fatalf("session.create: %v", err)
	}

	// Turn 1: repo has no icon -> records negative probe timestamp and does NOT push project.updated.
	var turn1 StartTurnRPCResult
	if err := cli.Call(ctx, protocol.MethodTurnStart, StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sess.ID, Prompt: "negative probe"},
	}, &turn1); err != nil {
		t.Fatalf("turn.start #1: %v", err)
	}
	cli.WaitForTurnCompleted(t, srv, sess.ID, turn1.TurnID, 5*time.Second)

	deadline := time.Now().Add(3 * time.Second)
	for {
		st, err := srv.Store().GetProjectIconState(ctx, openRes.ID)
		if err == nil && st.IconProbedAtMs > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("expected negative IconProbedAtMs to be persisted")
		}
		time.Sleep(15 * time.Millisecond)
	}
	cli.AssertNoProjectUpdated(t, 120*time.Millisecond)

	// Add icon while still inside 10-minute negative cooldown -> Turn 2 skips re-probe.
	writeTestFile(t, filepath.Join(repo, "icon.png"), encodePNGBytes(t, makeSolidRGBA(64, 64, color.RGBA{R: 90, G: 200, B: 90, A: 255})))
	clockMu.Lock()
	fakeNow = fakeNow.Add(5 * time.Minute)
	clockMu.Unlock()

	var turn2 StartTurnRPCResult
	if err := cli.Call(ctx, protocol.MethodTurnStart, StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sess.ID, Prompt: "within cooldown"},
	}, &turn2); err != nil {
		t.Fatalf("turn.start #2: %v", err)
	}
	cli.WaitForTurnCompleted(t, srv, sess.ID, turn2.TurnID, 5*time.Second)
	cli.AssertNoProjectUpdated(t, 200*time.Millisecond)

	// Advance clock past cooldown -> Turn 3 discovers icon.png and pushes project.updated.
	clockMu.Lock()
	fakeNow = fakeNow.Add(6 * time.Minute)
	clockMu.Unlock()

	var turn3 StartTurnRPCResult
	if err := cli.Call(ctx, protocol.MethodTurnStart, StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sess.ID, Prompt: "after cooldown"},
	}, &turn3); err != nil {
		t.Fatalf("turn.start #3: %v", err)
	}
	pushed := cli.WaitForProjectUpdated(t, 5*time.Second)
	cli.WaitForTurnCompleted(t, srv, sess.ID, turn3.TurnID, 5*time.Second)
	if pushed.IconSource != "icon.png" || pushed.IconHash == "" {
		t.Fatalf("expected icon.png after cooldown expiry, got source=%q hash=%q", pushed.IconSource, pushed.IconHash)
	}
}

func TestProjectIconDotNetFlutterExtensionAndFullstackDiscovery(t *testing.T) {
	png64 := encodePNGBytes(t, makeSolidRGBA(64, 64, color.RGBA{R: 30, G: 144, B: 255, A: 255}))
	png128 := encodePNGBytes(t, makeSolidRGBA(128, 128, color.RGBA{R: 16, G: 185, B: 129, A: 255}))
	ico := buildICOContainer([]icoTestEntry{
		{w: 64, h: 64, bpp: 32, payload: png64},
	})

	t.Run("dotnet_wpf_src_csproj_application_icon", func(t *testing.T) {
		root := t.TempDir()
		writeTestFile(t, filepath.Join(root, "src", "Hr.Core", "Hr.Core.csproj"), []byte(`<Project Sdk="Microsoft.NET.Sdk"><PropertyGroup><TargetFramework>net10.0</TargetFramework></PropertyGroup></Project>`))
		writeTestFile(t, filepath.Join(root, "src", "Hr.Wpf", "Hr.Wpf.csproj"), []byte(`
<Project Sdk="Microsoft.NET.Sdk">
  <PropertyGroup>
    <OutputType>WinExe</OutputType>
    <UseWPF>true</UseWPF>
    <ApplicationIcon>Assets\AppIcon.ico</ApplicationIcon>
  </PropertyGroup>
  <ItemGroup>
    <Resource Include="Assets/AppLogo.png" />
  </ItemGroup>
</Project>`))
		writeTestFile(t, filepath.Join(root, "src", "Hr.Wpf", "Assets", "AppIcon.ico"), ico)
		writeTestFile(t, filepath.Join(root, "src", "Hr.Wpf", "Assets", "AppLogo.png"), png128)

		got, ok := DiscoverProjectIcon(root)
		if !ok {
			t.Fatal("expected .NET WPF project icon discovery to succeed")
		}
		if got.IconSource != "src/Hr.Wpf/Assets/AppIcon.ico" {
			t.Fatalf("IconSource = %q, want %q", got.IconSource, "src/Hr.Wpf/Assets/AppIcon.ico")
		}
		decodeNormalizedBase64PNG(t, got.IconPNGBase64, got.IconHash)
	})

	t.Run("dotnet_maui_and_resource_fallback", func(t *testing.T) {
		root := t.TempDir()
		writeTestFile(t, filepath.Join(root, "DemoApp.csproj"), []byte(`
<Project Sdk="Microsoft.NET.Sdk">
  <PropertyGroup><UseMaui>true</UseMaui></PropertyGroup>
  <ItemGroup><MauiIcon Include="Resources\AppIcon\appicon.png" /></ItemGroup>
</Project>`))
		writeTestFile(t, filepath.Join(root, "Resources", "AppIcon", "appicon.png"), png128)

		got, ok := DiscoverProjectIcon(root)
		if !ok || got.IconSource != "Resources/AppIcon/appicon.png" {
			t.Fatalf("expected MauiIcon hit, got ok=%v source=%q", ok, got.IconSource)
		}

		rootRes := t.TempDir()
		writeTestFile(t, filepath.Join(rootRes, "src", "Desktop", "Desktop.csproj"), []byte(`
<Project Sdk="Microsoft.NET.Sdk">
  <PropertyGroup><OutputType>WinExe</OutputType></PropertyGroup>
  <ItemGroup><Resource Include="Assets/AppLogo.png" /></ItemGroup>
</Project>`))
		writeTestFile(t, filepath.Join(rootRes, "src", "Desktop", "Assets", "AppLogo.png"), png128)

		gotRes, ok := DiscoverProjectIcon(rootRes)
		if !ok || gotRes.IconSource != "src/Desktop/Assets/AppLogo.png" {
			t.Fatalf("expected csproj Resource AppLogo hit, got ok=%v source=%q", ok, gotRes.IconSource)
		}
	})

	t.Run("flutter_pubspec_launcher_icons", func(t *testing.T) {
		root := t.TempDir()
		writeTestFile(t, filepath.Join(root, "pubspec.yaml"), []byte(`
name: demo_flutter
dependencies:
  flutter:
    sdk: flutter
flutter_launcher_icons:
  image_path: "assets/icon/app_icon.png" # comment
  windows:
    generate: true
`))
		writeTestFile(t, filepath.Join(root, "assets", "icon", "app_icon.png"), png128)

		got, ok := DiscoverProjectIcon(root)
		if !ok || got.IconSource != "assets/icon/app_icon.png" {
			t.Fatalf("expected Flutter pubspec icon hit, got ok=%v source=%q", ok, got.IconSource)
		}
	})

	t.Run("browser_extension_mv3_manifest_object_icons", func(t *testing.T) {
		root := t.TempDir()
		writeTestFile(t, filepath.Join(root, "public", "manifest.json"), []byte(`{
  "manifest_version": 3,
  "name": "Demo Ext",
  "icons": {
    "16": "icons/small.png",
    "48": "icons/med.png",
    "128": "icons/large.png"
  }
}`))
		writeTestFile(t, filepath.Join(root, "public", "icons", "small.png"), encodePNGBytes(t, makeSolidRGBA(16, 16, color.RGBA{R: 255, G: 0, B: 0, A: 255})))
		writeTestFile(t, filepath.Join(root, "public", "icons", "med.png"), encodePNGBytes(t, makeSolidRGBA(48, 48, color.RGBA{R: 0, G: 255, B: 0, A: 255})))
		writeTestFile(t, filepath.Join(root, "public", "icons", "large.png"), png128)

		got, ok := DiscoverProjectIcon(root)
		if !ok || got.IconSource != "public/icons/large.png" {
			t.Fatalf("expected MV3 128px icon hit, got ok=%v source=%q", ok, got.IconSource)
		}
	})

	t.Run("frontend_public_and_src_shallow_fallback", func(t *testing.T) {
		rootFE := t.TempDir()
		writeTestFile(t, filepath.Join(rootFE, "frontend", "public", "app_icon.png"), png128)
		gotFE, ok := DiscoverProjectIcon(rootFE)
		if !ok || gotFE.IconSource != "frontend/public/app_icon.png" {
			t.Fatalf("expected frontend/public/app_icon.png hit, got ok=%v source=%q", ok, gotFE.IconSource)
		}

		rootSrc := t.TempDir()
		writeTestFile(t, filepath.Join(rootSrc, "src", "MyApp", "Assets", "AppLogo.png"), png128)
		gotSrc, ok := DiscoverProjectIcon(rootSrc)
		if !ok || gotSrc.IconSource != "src/MyApp/Assets/AppLogo.png" {
			t.Fatalf("expected src/MyApp/Assets/AppLogo.png hit, got ok=%v source=%q", ok, gotSrc.IconSource)
		}
	})
}

func TestProjectIconKotlinAndroidAndKMPDiscovery(t *testing.T) {
	png128 := encodePNGBytes(t, makeSolidRGBA(128, 128, color.RGBA{R: 20, G: 180, B: 120, A: 255}))

	t.Run("adaptive_icon_gradient_vector_layers", func(t *testing.T) {
		root := t.TempDir()
		writeTestFile(t, filepath.Join(root, "app", "src", "main", "AndroidManifest.xml"), []byte(`<?xml version="1.0" encoding="utf-8"?>
<manifest xmlns:android="http://schemas.android.com/apk/res/android">
  <application android:icon="@mipmap/ic_launcher" android:roundIcon="@mipmap/ic_launcher_round" />
</manifest>`))
		writeTestFile(t, filepath.Join(root, "app", "src", "main", "res", "mipmap-anydpi", "ic_launcher.xml"), []byte(`<?xml version="1.0" encoding="utf-8"?>
<adaptive-icon xmlns:android="http://schemas.android.com/apk/res/android">
  <background android:drawable="@drawable/ic_launcher_background" />
  <foreground android:drawable="@drawable/ic_launcher_foreground" />
</adaptive-icon>`))
		writeTestFile(t, filepath.Join(root, "app", "src", "main", "res", "drawable", "ic_launcher_background.xml"), []byte(`<?xml version="1.0" encoding="utf-8"?>
<vector xmlns:android="http://schemas.android.com/apk/res/android"
    xmlns:aapt="http://schemas.android.com/aapt"
    android:width="108dp"
    android:height="108dp"
    android:viewportWidth="108"
    android:viewportHeight="108">
  <path android:pathData="M0,0h108v108h-108z">
    <aapt:attr name="android:fillColor">
      <gradient android:type="linear" android:startX="10" android:startY="10" android:endX="98" android:endY="98">
        <item android:color="#FF183A54" android:offset="0.0" />
        <item android:color="#FF07131D" android:offset="1.0" />
      </gradient>
    </aapt:attr>
  </path>
  <path android:pathData="M0,0h108v108h-108z">
    <aapt:attr name="android:fillColor">
      <gradient android:type="radial" android:centerX="68" android:centerY="68" android:gradientRadius="38">
        <item android:color="#471EE0B8" android:offset="0.0" />
        <item android:color="#001EE0B8" android:offset="1.0" />
      </gradient>
    </aapt:attr>
  </path>
</vector>`))
		writeTestFile(t, filepath.Join(root, "app", "src", "main", "res", "drawable", "ic_launcher_foreground.xml"), []byte(`<?xml version="1.0" encoding="utf-8"?>
<vector xmlns:android="http://schemas.android.com/apk/res/android"
    xmlns:aapt="http://schemas.android.com/aapt"
    android:width="108dp"
    android:height="108dp"
    android:viewportWidth="108"
    android:viewportHeight="108">
  <path android:fillColor="#00000000" android:pathData="M38,54 L70,54" android:strokeLineCap="round" android:strokeWidth="12">
    <aapt:attr name="android:strokeColor">
      <gradient android:type="linear" android:startX="38" android:startY="54" android:endX="70" android:endY="54">
        <item android:color="#FFFFFFFF" android:offset="0.0" />
        <item android:color="#FF1EE0B8" android:offset="1.0" />
      </gradient>
    </aapt:attr>
  </path>
</vector>`))

		got, ok := DiscoverProjectIcon(root)
		if !ok {
			t.Fatal("expected Android adaptive-icon gradient vector discovery to succeed")
		}
		if got.IconSource != "app/src/main/res/mipmap-anydpi/ic_launcher.xml" {
			t.Fatalf("IconSource = %q, want %q", got.IconSource, "app/src/main/res/mipmap-anydpi/ic_launcher.xml")
		}
		img := decodeNormalizedBase64PNG(t, got.IconPNGBase64, got.IconHash)
		// Corner should reflect the dark navy background gradient, not transparent.
		corner := img.RGBAAt(2, 2)
		if corner.A < 240 || corner.B < corner.R {
			t.Fatalf("expected opaque dark-navy corner pixel, got %+v", corner)
		}
		// Verify gradient orientation: bottom-right (radial mint glow) has stronger green than top-right,
		// and foreground stroke transitions from white-ish on left to mint on right.
		br := img.RGBAAt(52, 52)
		tr := img.RGBAAt(52, 10)
		if br.G <= tr.G {
			t.Fatalf("expected bottom-right radial mint glow stronger than top-right: br=%+v tr=%+v", br, tr)
		}
		leftStroke := img.RGBAAt(22, 32)
		rightStroke := img.RGBAAt(42, 32)
		if leftStroke.R <= rightStroke.R {
			t.Fatalf("expected linear stroke gradient from white (left) to mint (right): left=%+v right=%+v", leftStroke, rightStroke)
		}
	})

	t.Run("adaptive_icon_layer_xml_edit_refreshes_on_reprobe", func(t *testing.T) {
		repo := initIconTestGitRepo(t)
		writeTestFile(t, filepath.Join(repo, "app", "src", "main", "AndroidManifest.xml"), []byte(`<manifest xmlns:android="http://schemas.android.com/apk/res/android"><application android:icon="@mipmap/ic_launcher"/></manifest>`))
		writeTestFile(t, filepath.Join(repo, "app", "src", "main", "res", "mipmap-anydpi", "ic_launcher.xml"), []byte(`<adaptive-icon xmlns:android="http://schemas.android.com/apk/res/android"><background android:drawable="@drawable/ic_bg"/><foreground android:drawable="@drawable/ic_fg"/></adaptive-icon>`))
		writeTestFile(t, filepath.Join(repo, "app", "src", "main", "res", "drawable", "ic_bg.xml"), []byte(`<vector xmlns:android="http://schemas.android.com/apk/res/android" android:width="108dp" android:height="108dp" android:viewportWidth="108" android:viewportHeight="108"><path android:fillColor="#112233" android:pathData="M0,0h108v108h-108z"/></vector>`))
		fgPath := filepath.Join(repo, "app", "src", "main", "res", "drawable", "ic_fg.xml")
		writeTestFile(t, fgPath, []byte(`<vector xmlns:android="http://schemas.android.com/apk/res/android" android:width="108dp" android:height="108dp" android:viewportWidth="108" android:viewportHeight="108"><path android:fillColor="#FF0000" android:pathData="M34,34h40v40h-40z"/></vector>`))

		srv, _ := startIconTestServer(t)
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		cli := dialIconTestRPC(t, ctx, srv)
		var subRes SubscribeEventsResult
		if err := cli.Call(ctx, protocol.MethodEventsSubscribe, protocol.SubscribeEventsParams{}, &subRes); err != nil {
			t.Fatalf("events.subscribe: %v", err)
		}
		var openRes ProjectOpenResult
		if err := cli.Call(ctx, protocol.MethodProjectOpen, ProjectOpenParams{Path: repo}, &openRes); err != nil {
			t.Fatalf("project.open: %v", err)
		}
		var sess protocol.Session
		if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{ProjectID: openRes.ID, Harness: protocol.HarnessCodex}, &sess); err != nil {
			t.Fatalf("session.create: %v", err)
		}

		var turn1 StartTurnRPCResult
		if err := cli.Call(ctx, protocol.MethodTurnStart, StartTurnRPCParams{StartTurnParams: protocol.StartTurnParams{SessionID: sess.ID, Prompt: "probe 1"}}, &turn1); err != nil {
			t.Fatalf("turn.start #1: %v", err)
		}
		pushed1 := cli.WaitForProjectUpdated(t, 5*time.Second)
		cli.WaitForTurnCompleted(t, srv, sess.ID, turn1.TurnID, 5*time.Second)
		if pushed1.IconSource != "app/src/main/res/mipmap-anydpi/ic_launcher.xml" || pushed1.IconHash == "" {
			t.Fatalf("unexpected first adaptive icon push: source=%q hash=%q", pushed1.IconSource, pushed1.IconHash)
		}

		// Modify ONLY ic_fg.xml (leaving ic_launcher.xml untouched) -> next turn must still refresh IconHash.
		writeTestFile(t, fgPath, []byte(`<vector xmlns:android="http://schemas.android.com/apk/res/android" android:width="108dp" android:height="108dp" android:viewportWidth="108" android:viewportHeight="108"><path android:fillColor="#00FF00" android:pathData="M34,34h40v40h-40z"/></vector>`))
		var turn2 StartTurnRPCResult
		if err := cli.Call(ctx, protocol.MethodTurnStart, StartTurnRPCParams{StartTurnParams: protocol.StartTurnParams{SessionID: sess.ID, Prompt: "probe 2"}}, &turn2); err != nil {
			t.Fatalf("turn.start #2: %v", err)
		}
		pushed2 := cli.WaitForProjectUpdated(t, 5*time.Second)
		cli.WaitForTurnCompleted(t, srv, sess.ID, turn2.TurnID, 5*time.Second)
		if pushed2.IconHash == "" || pushed2.IconHash == pushed1.IconHash {
			t.Fatalf("expected refreshed hash after editing referenced ic_fg.xml, prev=%q got=%q", pushed1.IconHash, pushed2.IconHash)
		}
	})

	t.Run("adaptive_icon_color_resource_and_vector_fg", func(t *testing.T) {
		root := t.TempDir()
		writeTestFile(t, filepath.Join(root, "app", "src", "main", "AndroidManifest.xml"), []byte(`
<manifest xmlns:android="http://schemas.android.com/apk/res/android">
  <application android:icon="@mipmap/ic_launcher" />
</manifest>`))
		writeTestFile(t, filepath.Join(root, "app", "src", "main", "res", "values", "colors.xml"), []byte(`
<resources>
  <color name="brand_blue">#1565C0</color>
  <color name="ic_launcher_background">@color/brand_blue</color>
</resources>`))
		writeTestFile(t, filepath.Join(root, "app", "src", "main", "res", "mipmap-anydpi-v26", "ic_launcher.xml"), []byte(`
<adaptive-icon xmlns:android="http://schemas.android.com/apk/res/android">
  <background android:drawable="@color/ic_launcher_background" />
  <foreground android:drawable="@drawable/ic_launcher_foreground" />
</adaptive-icon>`))
		writeTestFile(t, filepath.Join(root, "app", "src", "main", "res", "drawable", "ic_launcher_foreground.xml"), []byte(`
<vector xmlns:android="http://schemas.android.com/apk/res/android"
    android:width="108dp" android:height="108dp"
    android:viewportWidth="108" android:viewportHeight="108">
  <path android:fillColor="#FFFFFF" android:pathData="M34,34h40v40h-40z" />
</vector>`))

		got, ok := DiscoverProjectIcon(root)
		if !ok || got.IconSource != "app/src/main/res/mipmap-anydpi-v26/ic_launcher.xml" {
			t.Fatalf("got ok=%v source=%q, want mipmap-anydpi-v26/ic_launcher.xml", ok, got.IconSource)
		}
		img := decodeNormalizedBase64PNG(t, got.IconPNGBase64, got.IconHash)
		// Outer corner inside 72dp crop is blue background; center is white square.
		if bg := img.RGBAAt(2, 2); bg.B < 160 || bg.R > 60 {
			t.Fatalf("expected blue background corner, got %+v", bg)
		}
		if fg := img.RGBAAt(32, 32); fg.R < 240 || fg.G < 240 || fg.B < 240 {
			t.Fatalf("expected white foreground center, got %+v", fg)
		}
	})

	t.Run("android_manifest_custom_mipmap_name_and_kmp_gradle", func(t *testing.T) {
		rootAndroid := t.TempDir()
		writeTestFile(t, filepath.Join(rootAndroid, "app", "src", "main", "AndroidManifest.xml"), []byte(`
<manifest xmlns:android="http://schemas.android.com/apk/res/android">
  <application android:icon="@mipmap/ic_custom_brand" />
</manifest>`))
		writeTestFile(t, filepath.Join(rootAndroid, "app", "src", "main", "res", "mipmap-xhdpi", "ic_custom_brand.png"), png128)

		got, ok := DiscoverProjectIcon(rootAndroid)
		if !ok || got.IconSource != "app/src/main/res/mipmap-xhdpi/ic_custom_brand.png" {
			t.Fatalf("expected custom manifest mipmap hit, got ok=%v source=%q", ok, got.IconSource)
		}

		rootKMP := t.TempDir()
		writeTestFile(t, filepath.Join(rootKMP, "composeApp", "build.gradle.kts"), []byte(`
compose.desktop {
  application {
    nativeDistributions {
      linux {
        iconFile.set(project.file("src/desktopMain/resources/app_brand.png"))
      }
    }
  }
}`))
		writeTestFile(t, filepath.Join(rootKMP, "composeApp", "src", "desktopMain", "resources", "app_brand.png"), png128)
		gotKMP, ok := DiscoverProjectIcon(rootKMP)
		if !ok || gotKMP.IconSource != "composeApp/src/desktopMain/resources/app_brand.png" {
			t.Fatalf("expected KMP Gradle iconFile hit, got ok=%v source=%q", ok, gotKMP.IconSource)
		}
	})
}

func TestProjectIconSubdirFlutterDiscovery(t *testing.T) {
	png128 := encodePNGBytes(t, makeSolidRGBA(128, 128, color.RGBA{R: 50, G: 130, B: 245, A: 255}))
	png192 := encodePNGBytes(t, makeSolidRGBA(192, 192, color.RGBA{R: 240, G: 110, B: 40, A: 255}))

	t.Run("mobile_subdir_flutter_appicon_without_launcher_icons_config", func(t *testing.T) {
		root := t.TempDir()
		writeTestFile(t, filepath.Join(root, "backend", "main.go"), []byte("package main\n"))
		writeTestFile(t, filepath.Join(root, "mobile", "pubspec.yaml"), []byte("name: luma\nflutter:\n  assets:\n    - assets/\n"))
		writeTestFile(t, filepath.Join(root, "mobile", "assets", "appicon.png"), png128)
		writeTestFile(t, filepath.Join(root, "mobile", "android", "app", "src", "main", "res", "mipmap-xxxhdpi", "ic_launcher.png"), png192)

		got, ok := DiscoverProjectIcon(root)
		if !ok || got.IconSource != "mobile/assets/appicon.png" {
			t.Fatalf("expected mobile/assets/appicon.png hit, got ok=%v source=%q", ok, got.IconSource)
		}
	})

	t.Run("mobile_subdir_flutter_falls_back_to_android_mipmap", func(t *testing.T) {
		root := t.TempDir()
		writeTestFile(t, filepath.Join(root, "mobile", "pubspec.yaml"), []byte("name: luma\n"))
		writeTestFile(t, filepath.Join(root, "mobile", "android", "app", "src", "main", "AndroidManifest.xml"), []byte(`<manifest xmlns:android="http://schemas.android.com/apk/res/android"><application android:icon="@mipmap/ic_launcher"/></manifest>`))
		writeTestFile(t, filepath.Join(root, "mobile", "android", "app", "src", "main", "res", "mipmap-xxxhdpi", "ic_launcher.png"), png192)

		got, ok := DiscoverProjectIcon(root)
		if !ok || got.IconSource != "mobile/android/app/src/main/res/mipmap-xxxhdpi/ic_launcher.png" {
			t.Fatalf("expected mobile/android mipmap hit, got ok=%v source=%q", ok, got.IconSource)
		}
	})

	t.Run("frontend_subdir_flutter_pubspec_launcher_icons", func(t *testing.T) {
		root := t.TempDir()
		writeTestFile(t, filepath.Join(root, "backend", "go.mod"), []byte("module demo\n"))
		writeTestFile(t, filepath.Join(root, "frontend", "pubspec.yaml"), []byte(`
name: fast_app
flutter_launcher_icons:
  android: true
  image_path: "assets/icon/icon.png"
`))
		writeTestFile(t, filepath.Join(root, "frontend", "assets", "icon", "icon.png"), png128)

		got, ok := DiscoverProjectIcon(root)
		if !ok || got.IconSource != "frontend/assets/icon/icon.png" {
			t.Fatalf("expected frontend/assets/icon/icon.png hit, got ok=%v source=%q", ok, got.IconSource)
		}
	})
}

func TestProjectIconReactAndWebDiscovery(t *testing.T) {
	png128 := encodePNGBytes(t, makeSolidRGBA(128, 128, color.RGBA{R: 16, G: 185, B: 129, A: 255}))
	ico32 := buildICOContainer([]icoTestEntry{
		{w: 32, h: 32, bpp: 32, payload: buildDIB32Payload(32, 32, false, color.NRGBA{R: 37, G: 99, B: 235, A: 255})},
	})

	t.Run("modern_svg_display_p3_mask_filter_at_media_and_css_color4", func(t *testing.T) {
		// Mirrors Vite 6 / Figma Display-P3 SVG export with mask + blurred filter overlay.
		figmaSVG := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="48" height="48" fill="none" viewBox="0 0 48 48">
  <path fill="#863bff" d="M8 8h32v32H8z" style="fill:#863bff;fill:color(display-p3 .5252 .23 1);fill-opacity:1"/>
  <mask id="a" width="48" height="48" x="0" y="0" maskUnits="userSpaceOnUse"><path fill="#000" d="M0 0h48v48H0z"/></mask>
  <g mask="url(#a)"><g filter="url(#b)"><ellipse cx="24" cy="24" fill="#ede6ff" rx="40" ry="40" style="fill:#ede6ff;fill:color(display-p3 .9275 .9033 1);fill-opacity:1"/></g></g>
  <defs><filter id="b"><feGaussianBlur stdDeviation="7"/></filter></defs>
</svg>`)
		b64, hash, err := decodeAndNormalizeProjectIcon(figmaSVG, ".svg")
		if err != nil {
			t.Fatalf("expected Figma Display-P3 SVG to decode cleanly: %v", err)
		}
		img := decodeNormalizedBase64PNG(t, b64, hash)
		// Corner should remain transparent (mask + blurred overflow ellipse stripped); center should be purple #863bff.
		if img.RGBAAt(1, 1).A != 0 {
			t.Fatalf("expected transparent corner after stripping masked filter overflow, got %+v", img.RGBAAt(1, 1))
		}
		center := img.RGBAAt(32, 32)
		if center.A < 240 || center.B < 200 || center.R < 100 || center.G > 100 {
			t.Fatalf("expected purple #863bff center, got %+v", center)
		}

		// Dark-mode @media CSS block + #RRGGBBAA + transparent + space-separated rgb() + hsla().
		modernSVG := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64">
  <style>
    .bg { fill: #1D4ED8FF; }
    @media (prefers-color-scheme: dark) {
      .bg { fill: oklch(0.8 0.1 240); }
    }
  </style>
  <rect class="bg" x="4" y="4" width="56" height="56" rx="8"/>
  <rect x="0" y="0" width="64" height="64" fill="transparent"/>
  <circle cx="32" cy="32" r="14" fill="rgb(16 185 129 / 1)" stroke="hsla(45, 95%, 55%, 0.9)" stroke-width="4"/>
</svg>`)
		b64m, hashm, err := decodeAndNormalizeProjectIcon(modernSVG, ".svg")
		if err != nil {
			t.Fatalf("expected modern @media/CSS4 SVG to decode cleanly: %v", err)
		}
		imgM := decodeNormalizedBase64PNG(t, b64m, hashm)
		if c := imgM.RGBAAt(32, 32); c.A < 240 || c.G < 150 {
			t.Fatalf("expected green circle center, got %+v", c)
		}

		// Figma 512x512 SVG with gradientUnits="userSpaceOnUse" must scale gradient coordinates to 64x64.
		scaledGradSVG := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 512 512">
  <defs>
    <linearGradient id="g" gradientUnits="userSpaceOnUse" x1="0" y1="0" x2="512" y2="0">
      <stop offset="0" stop-color="#FF0000"/>
      <stop offset="1" stop-color="#0000FF"/>
    </linearGradient>
  </defs>
  <rect x="0" y="0" width="512" height="512" fill="url(#g)"/>
</svg>`)
		b64g, hashg, err := decodeAndNormalizeProjectIcon(scaledGradSVG, ".svg")
		if err != nil {
			t.Fatalf("expected 512x512 userSpaceOnUse gradient SVG to decode: %v", err)
		}
		imgG := decodeNormalizedBase64PNG(t, b64g, hashg)
		left := imgG.RGBAAt(4, 32)
		right := imgG.RGBAAt(60, 32)
		if left.R < 180 || right.B < 180 {
			t.Fatalf("expected red on left and blue on right after userSpaceOnUse scaling, left=%+v right=%+v", left, right)
		}
	})

	t.Run("nextjs_app_router_metadata_icons_and_src_app_favicon", func(t *testing.T) {
		// Case 1: Next.js inside userWeb/ subdir with metadata.icons in src/app/layout.tsx.
		rootMeta := t.TempDir()
		writeTestFile(t, filepath.Join(rootMeta, "Server", "main.go"), []byte("package main\n"))
		writeTestFile(t, filepath.Join(rootMeta, "adminWeb", "package.json"), []byte(`{"name":"admin"}`))
		writeTestFile(t, filepath.Join(rootMeta, "adminWeb", "index.html"), []byte(`<link rel="icon" href="/vite.svg" />`))
		writeTestFile(t, filepath.Join(rootMeta, "userWeb", "package.json"), []byte(`{"name":"user-web"}`))
		writeTestFile(t, filepath.Join(rootMeta, "userWeb", "public", "logo.png"), png128)
		writeTestFile(t, filepath.Join(rootMeta, "userWeb", "src", "app", "favicon.ico"), ico32)
		writeTestFile(t, filepath.Join(rootMeta, "userWeb", "src", "app", "layout.tsx"), []byte(`
export const metadata = {
  title: "MyBlog",
  icons: {
    icon: "/favicon.ico",
    apple: "/logo.png",
  },
};
`))
		gotMeta, ok := DiscoverProjectIcon(rootMeta)
		if !ok || gotMeta.IconSource != "userWeb/public/logo.png" {
			t.Fatalf("expected userWeb/public/logo.png from Next.js metadata.icons, got ok=%v source=%q", ok, gotMeta.IconSource)
		}

		// Case 2: Next.js inside userWeb/ subdir with only src/app/favicon.ico (no metadata.icons).
		rootFav := t.TempDir()
		writeTestFile(t, filepath.Join(rootFav, "userWeb", "package.json"), []byte(`{"name":"user-web"}`))
		writeTestFile(t, filepath.Join(rootFav, "userWeb", "src", "app", "favicon.ico"), ico32)
		gotFav, ok := DiscoverProjectIcon(rootFav)
		if !ok || gotFav.IconSource != "userWeb/src/app/favicon.ico" {
			t.Fatalf("expected userWeb/src/app/favicon.ico hit, got ok=%v source=%q", ok, gotFav.IconSource)
		}
	})

	t.Run("html_inline_data_svg_and_sveltekit_and_cra_logo192", func(t *testing.T) {
		rootInline := t.TempDir()
		writeTestFile(t, filepath.Join(rootInline, "index.html"), []byte(`<!doctype html><html><head>
<link rel="icon" type="image/svg+xml" href="data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 32 32'%3E%3Crect width='32' height='32' rx='6' fill='%232563EB'/%3E%3C/svg%3E" />
</head></html>`))
		gotInline, ok := DiscoverProjectIcon(rootInline)
		if !ok || gotInline.IconSource != "index.html" {
			t.Fatalf("expected inline data:image/svg+xml hit from index.html, got ok=%v source=%q", ok, gotInline.IconSource)
		}
		imgInline := decodeNormalizedBase64PNG(t, gotInline.IconPNGBase64, gotInline.IconHash)
		if c := imgInline.RGBAAt(32, 32); c.A < 240 || c.B < 200 {
			t.Fatalf("expected blue inline SVG center, got %+v", c)
		}

		rootSvelte := t.TempDir()
		writeTestFile(t, filepath.Join(rootSvelte, "src", "app.html"), []byte(`<link rel="icon" href="%sveltekit.assets%/brand.png" />`))
		writeTestFile(t, filepath.Join(rootSvelte, "static", "brand.png"), png128)
		gotSvelte, ok := DiscoverProjectIcon(rootSvelte)
		if !ok || gotSvelte.IconSource != "static/brand.png" {
			t.Fatalf("expected SvelteKit static/brand.png hit, got ok=%v source=%q", ok, gotSvelte.IconSource)
		}

		rootCRA := t.TempDir()
		writeTestFile(t, filepath.Join(rootCRA, "public", "logo192.png"), png128)
		gotCRA, ok := DiscoverProjectIcon(rootCRA)
		if !ok || gotCRA.IconSource != "public/logo192.png" {
			t.Fatalf("expected CRA public/logo192.png hit, got ok=%v source=%q", ok, gotCRA.IconSource)
		}
	})

	t.Run("site_and_extension_subdirs_ignore_demos", func(t *testing.T) {
		root := t.TempDir()
		writeTestFile(t, filepath.Join(root, "demos", "landing", "public", "logo.png"), png128)
		writeTestFile(t, filepath.Join(root, "site", "public", "apple-touch-icon.png"), png128)
		got, ok := DiscoverProjectIcon(root)
		if !ok || got.IconSource != "site/public/apple-touch-icon.png" {
			t.Fatalf("expected site/public/apple-touch-icon.png hit (skipping demos), got ok=%v source=%q", ok, got.IconSource)
		}
	})
}
