package daemon

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
	_ "golang.org/x/image/bmp"
	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

const (
	projectIconTargetSize     = 64
	projectIconMaxRasterBytes = 2 << 20   // 2 MiB
	projectIconMaxSVGBytes    = 512 << 10 // 512 KiB
	projectIconMaxDimension   = 4096
	projectIconMaxPixels      = 16_000_000
	projectIconMaxAspectRatio = 2.2
)

var (
	pngMagicSignature  = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
	icnsMagicSignature = []byte{'i', 'c', 'n', 's'}
)

// decodeAndNormalizeProjectIconFile reads path under strict byte limits, decodes any
// supported raster/container/vector format, normalizes it into a centered 64x64 RGBA PNG,
// and returns base64-encoded PNG bytes plus the first 16 lowercase hex chars of its SHA-256.
func decodeAndNormalizeProjectIconFile(path string) (pngBase64 string, hash string, err error) {
	ext := strings.ToLower(filepath.Ext(path))
	maxBytes := int64(projectIconMaxRasterBytes)
	if ext == ".svg" {
		maxBytes = projectIconMaxSVGBytes
	}

	data, err := readBoundedIconBytes(path, maxBytes)
	if err != nil {
		return "", "", err
	}
	return decodeAndNormalizeProjectIcon(data, ext)
}

func readBoundedIconBytes(path string, maxBytes int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("project icon is not a regular file")
	}
	if info.Size() <= 0 {
		return nil, errors.New("project icon file is empty")
	}
	if info.Size() > maxBytes {
		return nil, fmt.Errorf("project icon size %d exceeds limit %d", info.Size(), maxBytes)
	}

	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("project icon size exceeds limit %d", maxBytes)
	}
	return data, nil
}

func decodeAndNormalizeProjectIcon(data []byte, extHint string) (pngBase64 string, hash string, err error) {
	if len(data) == 0 {
		return "", "", errors.New("project icon payload is empty")
	}
	ext := strings.ToLower(strings.TrimSpace(extHint))

	isSVG := ext == ".svg" || looksLikeSVG(data)
	if isSVG {
		if len(data) > projectIconMaxSVGBytes {
			return "", "", fmt.Errorf("svg project icon size %d exceeds limit %d", len(data), projectIconMaxSVGBytes)
		}
		canvas, svgErr := decodeSVGTo64x64(data)
		if svgErr != nil {
			return "", "", svgErr
		}
		return encodeNormalizedProjectIcon(canvas)
	}

	if len(data) > projectIconMaxRasterBytes {
		return "", "", fmt.Errorf("raster project icon size %d exceeds limit %d", len(data), projectIconMaxRasterBytes)
	}

	var img image.Image
	switch {
	case isICNSData(data):
		img, err = decodeICNS(data)
	case isICOData(data):
		img, err = decodeICO(data)
	default:
		img, err = decodeStandardRaster(data)
	}
	if err != nil {
		return "", "", err
	}

	canvas, err := normalizeRasterTo64x64(img)
	if err != nil {
		return "", "", err
	}
	return encodeNormalizedProjectIcon(canvas)
}

func encodeNormalizedProjectIcon(canvas *image.RGBA) (string, string, error) {
	if canvas == nil {
		return "", "", errors.New("project icon canvas is nil")
	}
	if !hasNonTransparentPixel(canvas) {
		return "", "", errors.New("project icon is completely transparent")
	}

	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&buf, canvas); err != nil {
		return "", "", fmt.Errorf("encode normalized project icon png: %w", err)
	}
	pngBytes := buf.Bytes()
	sum := sha256.Sum256(pngBytes)
	return base64.StdEncoding.EncodeToString(pngBytes), hex.EncodeToString(sum[:8]), nil
}

func validateIconDimensions(w, h int) error {
	if w <= 0 || h <= 0 {
		return errors.New("project icon has non-positive dimensions")
	}
	if w > projectIconMaxDimension || h > projectIconMaxDimension {
		return fmt.Errorf("project icon dimensions %dx%d exceed max %d", w, h, projectIconMaxDimension)
	}
	if int64(w)*int64(h) > projectIconMaxPixels {
		return fmt.Errorf("project icon pixel count %d exceeds max %d", int64(w)*int64(h), projectIconMaxPixels)
	}
	return validateIconAspectRatio(float64(w), float64(h))
}

func validateIconAspectRatio(w, h float64) error {
	if w <= 0 || h <= 0 || math.IsNaN(w) || math.IsNaN(h) || math.IsInf(w, 0) || math.IsInf(h, 0) {
		return errors.New("project icon has invalid dimensions")
	}
	ratio := w / h
	if ratio < 1 {
		ratio = h / w
	}
	if ratio > projectIconMaxAspectRatio {
		return fmt.Errorf("project icon aspect ratio %.2f exceeds max %.2f", ratio, projectIconMaxAspectRatio)
	}
	return nil
}

func decodeStandardRaster(data []byte) (image.Image, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("decode raster config: %w", err)
	}
	if err := validateIconDimensions(cfg.Width, cfg.Height); err != nil {
		return nil, err
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("decode raster image: %w", err)
	}
	b := img.Bounds()
	if err := validateIconDimensions(b.Dx(), b.Dy()); err != nil {
		return nil, err
	}
	return img, nil
}

func normalizeRasterTo64x64(img image.Image) (*image.RGBA, error) {
	if img == nil {
		return nil, errors.New("source image is nil")
	}
	srcBounds := img.Bounds()
	srcW, srcH := srcBounds.Dx(), srcBounds.Dy()
	if err := validateIconDimensions(srcW, srcH); err != nil {
		return nil, err
	}

	maxDim := srcW
	if srcH > maxDim {
		maxDim = srcH
	}
	scale := float64(projectIconTargetSize) / float64(maxDim)
	dstW := int(math.Round(float64(srcW) * scale))
	dstH := int(math.Round(float64(srcH) * scale))
	if dstW < 1 {
		dstW = 1
	} else if dstW > projectIconTargetSize {
		dstW = projectIconTargetSize
	}
	if dstH < 1 {
		dstH = 1
	} else if dstH > projectIconTargetSize {
		dstH = projectIconTargetSize
	}
	offX := (projectIconTargetSize - dstW) / 2
	offY := (projectIconTargetSize - dstH) / 2

	dst := image.NewRGBA(image.Rect(0, 0, projectIconTargetSize, projectIconTargetSize))
	dstRect := image.Rect(offX, offY, offX+dstW, offY+dstH)
	xdraw.CatmullRom.Scale(dst, dstRect, img, srcBounds, xdraw.Src, nil)

	if !hasNonTransparentPixel(dst) {
		return nil, errors.New("normalized project icon is completely transparent")
	}
	return dst, nil
}

func hasNonTransparentPixel(img *image.RGBA) bool {
	if img == nil {
		return false
	}
	pix := img.Pix
	for i := 3; i < len(pix); i += 4 {
		if pix[i] > 0 {
			return true
		}
	}
	return false
}

// -----------------------------------------------------------------------------
// ICO Parser (Embedded PNG + DIB BMP 32/24/8/4/1 bpp + AND mask)
// -----------------------------------------------------------------------------

func isICOData(data []byte) bool {
	return len(data) >= 6 &&
		data[0] == 0x00 && data[1] == 0x00 &&
		data[2] == 0x01 && data[3] == 0x00
}

type icoCandidate struct {
	index   int
	w       int
	h       int
	bpp     int
	isPNG   bool
	payload []byte
}

func decodeICO(data []byte) (image.Image, error) {
	if !isICOData(data) {
		return nil, errors.New("invalid ico header")
	}
	count := int(binary.LittleEndian.Uint16(data[4:6]))
	if count <= 0 {
		return nil, errors.New("ico contains no entries")
	}
	dirEnd := 6 + count*16
	if dirEnd > len(data) {
		return nil, errors.New("ico directory truncated")
	}

	candidates := make([]icoCandidate, 0, count)
	for i := 0; i < count; i++ {
		off := 6 + i*16
		w := int(data[off])
		if w == 0 {
			w = 256
		}
		h := int(data[off+1])
		if h == 0 {
			h = 256
		}
		bpp := int(binary.LittleEndian.Uint16(data[off+6 : off+8]))
		resSize := binary.LittleEndian.Uint32(data[off+8 : off+12])
		resOffset := binary.LittleEndian.Uint32(data[off+12 : off+16])

		if resSize == 0 || uint64(resOffset)+uint64(resSize) > uint64(len(data)) {
			continue
		}
		payload := data[resOffset : resOffset+resSize]

		cand := icoCandidate{
			index:   i,
			w:       w,
			h:       h,
			bpp:     bpp,
			payload: payload,
		}
		if bytes.HasPrefix(payload, pngMagicSignature) {
			cand.isPNG = true
			if cfg, err := png.DecodeConfig(bytes.NewReader(payload)); err == nil && cfg.Width > 0 && cfg.Height > 0 {
				cand.w = cfg.Width
				cand.h = cfg.Height
			}
			if cand.bpp == 0 {
				cand.bpp = 32
			}
		} else if len(payload) >= 40 {
			headerSize := binary.LittleEndian.Uint32(payload[0:4])
			if headerSize >= 40 && uint64(headerSize) <= uint64(len(payload)) {
				dibW := int(int32(binary.LittleEndian.Uint32(payload[4:8])))
				dibRawH := int(int32(binary.LittleEndian.Uint32(payload[8:12])))
				if dibRawH < 0 {
					dibRawH = -dibRawH
				}
				dibH := dibRawH / 2
				dibBPP := int(binary.LittleEndian.Uint16(payload[14:16]))
				if dibW > 0 && dibH > 0 {
					cand.w = dibW
					cand.h = dibH
				}
				if dibBPP > 0 {
					cand.bpp = dibBPP
				}
			}
		}

		if err := validateIconDimensions(cand.w, cand.h); err != nil {
			continue
		}
		candidates = append(candidates, cand)
	}

	if len(candidates) == 0 {
		return nil, errors.New("ico contains no valid icon entries")
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		return icoCandidateBetter(candidates[i], candidates[j])
	})

	var lastErr error
	for _, cand := range candidates {
		var (
			img image.Image
			err error
		)
		if cand.isPNG {
			img, err = decodeStandardRaster(cand.payload)
		} else {
			img, err = decodeICODIB(cand.payload)
		}
		if err == nil && img != nil {
			return img, nil
		}
		lastErr = err
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, errors.New("failed to decode any ico entry")
}

func icoCandidateBetter(a, b icoCandidate) bool {
	aGe64 := a.w >= projectIconTargetSize && a.h >= projectIconTargetSize
	bGe64 := b.w >= projectIconTargetSize && b.h >= projectIconTargetSize
	if aGe64 != bGe64 {
		return aGe64
	}

	aHighColor := a.isPNG || a.bpp >= 24
	bHighColor := b.isPNG || b.bpp >= 24
	if aHighColor != bHighColor {
		return aHighColor
	}

	aMax := max(a.w, a.h)
	bMax := max(b.w, b.h)
	if aGe64 {
		// Prefer >= 64px closest to 64/128/256 (i.e. smaller dimension >= 64 first).
		if aMax != bMax {
			return aMax < bMax
		}
	} else {
		// When all entries are < 64px, prefer the largest dimensions.
		aArea := a.w * a.h
		bArea := b.w * b.h
		if aArea != bArea {
			return aArea > bArea
		}
	}

	if a.bpp != b.bpp {
		return a.bpp > b.bpp
	}
	if a.isPNG != b.isPNG {
		return a.isPNG
	}
	return a.index < b.index
}

func decodeICODIB(payload []byte) (image.Image, error) {
	if len(payload) < 40 {
		return nil, errors.New("ico dib payload too short")
	}
	headerSize := int(binary.LittleEndian.Uint32(payload[0:4]))
	if headerSize < 40 || headerSize > len(payload) {
		return nil, fmt.Errorf("invalid ico dib header size %d", headerSize)
	}
	width := int(int32(binary.LittleEndian.Uint32(payload[4:8])))
	rawHeight := int(int32(binary.LittleEndian.Uint32(payload[8:12])))
	bitCount := int(binary.LittleEndian.Uint16(payload[14:16]))
	compression := binary.LittleEndian.Uint32(payload[16:20])
	clrUsed := int(binary.LittleEndian.Uint32(payload[32:36]))

	if compression != 0 && !(compression == 3 && bitCount == 32) {
		return nil, fmt.Errorf("unsupported ico dib compression %d", compression)
	}

	topDown := rawHeight < 0
	absH := rawHeight
	if absH < 0 {
		absH = -absH
	}
	height := absH / 2
	if err := validateIconDimensions(width, height); err != nil {
		return nil, err
	}

	var palette []color.NRGBA
	xorOffset := headerSize
	if bitCount <= 8 {
		if bitCount != 1 && bitCount != 4 && bitCount != 8 {
			return nil, fmt.Errorf("unsupported ico dib bit depth %d", bitCount)
		}
		numColors := clrUsed
		if numColors == 0 {
			numColors = 1 << uint(bitCount)
		}
		if numColors < 0 || numColors > 256 {
			return nil, fmt.Errorf("invalid ico dib palette size %d", numColors)
		}
		palEnd := xorOffset + numColors*4
		if palEnd > len(payload) {
			return nil, errors.New("ico dib palette truncated")
		}
		palette = make([]color.NRGBA, numColors)
		for i := 0; i < numColors; i++ {
			p := xorOffset + i*4
			palette[i] = color.NRGBA{
				R: payload[p+2],
				G: payload[p+1],
				B: payload[p],
				A: 255,
			}
		}
		xorOffset = palEnd
	} else if bitCount == 24 || bitCount == 32 {
		if compression == 3 && headerSize == 40 {
			xorOffset += 12
		}
	} else {
		return nil, fmt.Errorf("unsupported ico dib bit depth %d", bitCount)
	}

	xorRowStride := ((width*bitCount + 31) / 32) * 4
	xorSize := int64(xorRowStride) * int64(height)
	if xorOffset < 0 || int64(xorOffset)+xorSize > int64(len(payload)) {
		return nil, errors.New("ico dib pixel data truncated")
	}

	andOffset := xorOffset + int(xorSize)
	andRowStride := ((width + 31) / 32) * 4
	hasANDMask := int64(andOffset)+int64(andRowStride)*int64(height) <= int64(len(payload))

	andTransparent := func(row, x int) bool {
		if !hasANDMask {
			return false
		}
		b := payload[andOffset+row*andRowStride+x/8]
		return ((b >> (7 - uint(x%8))) & 1) != 0
	}

	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	anyNonZeroAlpha := false

	for row := 0; row < height; row++ {
		dstY := height - 1 - row
		if topDown {
			dstY = row
		}
		rowOff := xorOffset + row*xorRowStride

		switch bitCount {
		case 32:
			for x := 0; x < width; x++ {
				p := rowOff + x*4
				a := payload[p+3]
				if a != 0 {
					anyNonZeroAlpha = true
				}
				img.SetNRGBA(x, dstY, color.NRGBA{
					R: payload[p+2],
					G: payload[p+1],
					B: payload[p],
					A: a,
				})
			}
		case 24:
			for x := 0; x < width; x++ {
				p := rowOff + x*3
				a := uint8(255)
				if andTransparent(row, x) {
					a = 0
				}
				img.SetNRGBA(x, dstY, color.NRGBA{
					R: payload[p+2],
					G: payload[p+1],
					B: payload[p],
					A: a,
				})
			}
		case 8:
			for x := 0; x < width; x++ {
				idx := int(payload[rowOff+x])
				var c color.NRGBA
				if idx < len(palette) {
					c = palette[idx]
				} else {
					c = color.NRGBA{A: 255}
				}
				if andTransparent(row, x) {
					c.A = 0
				}
				img.SetNRGBA(x, dstY, c)
			}
		case 4:
			for x := 0; x < width; x++ {
				b := payload[rowOff+x/2]
				var idx int
				if x%2 == 0 {
					idx = int((b >> 4) & 0x0F)
				} else {
					idx = int(b & 0x0F)
				}
				var c color.NRGBA
				if idx < len(palette) {
					c = palette[idx]
				} else {
					c = color.NRGBA{A: 255}
				}
				if andTransparent(row, x) {
					c.A = 0
				}
				img.SetNRGBA(x, dstY, c)
			}
		case 1:
			for x := 0; x < width; x++ {
				b := payload[rowOff+x/8]
				idx := int((b >> (7 - uint(x%8))) & 1)
				var c color.NRGBA
				if idx < len(palette) {
					c = palette[idx]
				} else {
					c = color.NRGBA{A: 255}
				}
				if andTransparent(row, x) {
					c.A = 0
				}
				img.SetNRGBA(x, dstY, c)
			}
		}
	}

	// Legacy 32bpp BGRX DIBs have A==0 on every pixel; fall back to AND mask or opaque.
	if bitCount == 32 && !anyNonZeroAlpha {
		for row := 0; row < height; row++ {
			dstY := height - 1 - row
			if topDown {
				dstY = row
			}
			for x := 0; x < width; x++ {
				off := img.PixOffset(x, dstY)
				if andTransparent(row, x) {
					img.Pix[off+3] = 0
				} else {
					img.Pix[off+3] = 255
				}
			}
		}
	}

	return img, nil
}

// -----------------------------------------------------------------------------
// ICNS Parser (Prioritizing Embedded PNG Chunks)
// -----------------------------------------------------------------------------

func isICNSData(data []byte) bool {
	return len(data) >= 8 && bytes.HasPrefix(data, icnsMagicSignature)
}

type icnsChunk struct {
	tag      string
	priority int
	payload  []byte
}

func icnsPNGTagPriority(tag string) int {
	switch tag {
	case "icp6": // 64x64 PNG
		return 1
	case "ic11": // 32x32@2x = 64x64 PNG
		return 2
	case "ic07": // 128x128 PNG
		return 3
	case "ic12": // 64x64@2x = 128x128 PNG
		return 4
	case "ic08": // 256x256 PNG
		return 5
	case "ic13": // 128x128@2x = 256x256 PNG
		return 6
	case "ic09": // 512x512 PNG
		return 7
	case "ic14": // 256x256@2x = 512x512 PNG
		return 8
	case "ic10": // 1024x1024 PNG
		return 9
	case "icp5": // 32x32 PNG
		return 10
	case "icp4": // 16x16 PNG
		return 11
	default:
		return 12
	}
}

func decodeICNS(data []byte) (image.Image, error) {
	if !isICNSData(data) {
		return nil, errors.New("invalid icns header")
	}
	declaredLen := int(binary.BigEndian.Uint32(data[4:8]))
	end := len(data)
	if declaredLen >= 8 && declaredLen < end {
		end = declaredLen
	}

	var chunks []icnsChunk
	offset := 8
	for offset+8 <= end {
		tag := string(data[offset : offset+4])
		chunkLen := int(binary.BigEndian.Uint32(data[offset+4 : offset+8]))
		if chunkLen < 8 || offset+chunkLen > end {
			break
		}
		payload := data[offset+8 : offset+chunkLen]
		if bytes.HasPrefix(payload, pngMagicSignature) {
			chunks = append(chunks, icnsChunk{
				tag:      tag,
				priority: icnsPNGTagPriority(tag),
				payload:  payload,
			})
		}
		offset += chunkLen
	}

	if len(chunks) == 0 {
		return nil, errors.New("icns contains no embedded png chunks")
	}

	sort.SliceStable(chunks, func(i, j int) bool {
		return chunks[i].priority < chunks[j].priority
	})

	var lastErr error
	for _, ch := range chunks {
		img, err := decodeStandardRaster(ch.payload)
		if err == nil && img != nil {
			return img, nil
		}
		lastErr = err
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, errors.New("failed to decode any icns png chunk")
}

// -----------------------------------------------------------------------------
// Pure-Go SVG Rasterizer (oksvg + rasterx)
// -----------------------------------------------------------------------------

func looksLikeSVG(data []byte) bool {
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}))
	if len(trimmed) == 0 || trimmed[0] != '<' {
		return false
	}
	sampleLen := len(trimmed)
	if sampleLen > 1024 {
		sampleLen = 1024
	}
	lower := strings.ToLower(string(trimmed[:sampleLen]))
	return strings.HasPrefix(lower, "<svg") || strings.Contains(lower, "<svg")
}

func validateSVGSafety(data []byte) error {
	lower := strings.ToLower(string(data))
	if strings.Contains(lower, "<!entity") {
		return errors.New("svg rejected: contains <!ENTITY declaration")
	}
	if strings.Contains(lower, "<script") {
		return errors.New("svg rejected: contains <script tag")
	}
	if idx := strings.Index(lower, "<!doctype"); idx >= 0 {
		rest := lower[idx:]
		closeIdx := strings.IndexByte(rest, '>')
		doctypeSnippet := rest
		if closeIdx >= 0 {
			doctypeSnippet = rest[:closeIdx]
		}
		// Reject internal DTD subset entity expansion or SYSTEM external references.
		if strings.Contains(doctypeSnippet, "[") || strings.Contains(doctypeSnippet, "system") {
			return errors.New("svg rejected: unsafe <!DOCTYPE declaration")
		}
	}
	return nil
}

func decodeSVGTo64x64(data []byte) (*image.RGBA, error) {
	return decodeSVGToCanvas(data, projectIconTargetSize)
}

func decodeSVGToCanvas(data []byte, targetSize int) (dst *image.RGBA, retErr error) {
	if targetSize <= 0 {
		targetSize = projectIconTargetSize
	}
	if err := validateSVGSafety(data); err != nil {
		return nil, err
	}

	defer func() {
		if r := recover(); r != nil {
			dst = nil
			retErr = fmt.Errorf("svg rasterization panic: %v", r)
		}
	}()

	cleanData := bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	vbX, vbY, vbW, vbH, declaredW, declaredH := parseSVGRootViewport(cleanData)

	// oksvg does not apply icon.SetTarget() to gradientUnits="userSpaceOnUse" gradients;
	// compute the exact target transform prefix so prepareSVGForOksvg aligns them for
	// both Web/Figma SVGs and translated Android VectorDrawables.
	gradTransformPrefix := computeUserSpaceGradTransformPrefix(vbX, vbY, vbW, vbH, declaredW, declaredH, targetSize)

	rasterize := func(icon *oksvg.SvgIcon) (*image.RGBA, error) {
		if icon == nil {
			return nil, errors.New("svg icon is nil")
		}
		vw, vh := icon.ViewBox.W, icon.ViewBox.H
		if vw <= 0 || vh <= 0 {
			if declaredW > 0 && declaredH > 0 {
				vw, vh = declaredW, declaredH
			} else {
				vw, vh = float64(targetSize), float64(targetSize)
			}
			icon.ViewBox.X = 0
			icon.ViewBox.Y = 0
			icon.ViewBox.W = vw
			icon.ViewBox.H = vh
		}
		if err := validateIconAspectRatio(vw, vh); err != nil {
			return nil, err
		}

		maxDim := vw
		if vh > maxDim {
			maxDim = vh
		}
		scale := float64(targetSize) / maxDim
		targetW := vw * scale
		targetH := vh * scale
		offX := (float64(targetSize) - targetW) / 2.0
		offY := (float64(targetSize) - targetH) / 2.0

		icon.SetTarget(offX, offY, targetW, targetH)
		out := image.NewRGBA(image.Rect(0, 0, targetSize, targetSize))
		scanner := rasterx.NewScannerGV(targetSize, targetSize, out, out.Bounds())
		dasher := rasterx.NewDasher(targetSize, targetSize, scanner)
		icon.Draw(dasher, 1.0)
		if !hasNonTransparentPixel(out) {
			return nil, errors.New("rasterized svg is completely transparent")
		}
		return out, nil
	}

	tryStream := func(payload []byte) (*image.RGBA, error) {
		icon, err := oksvg.ReadIconStream(bytes.NewReader(payload), oksvg.IgnoreErrorMode)
		if err == nil {
			if out, rErr := rasterize(icon); rErr == nil {
				return out, nil
			} else {
				err = rErr
			}
		}
		// Retry monochrome currentColor SVGs (case-insensitive) with a balanced neutral color.
		if strings.Contains(strings.ToLower(string(payload)), "currentcolor") {
			replaced := replaceCurrentColorCaseInsensitive(payload, "#8E96A4")
			if ccIcon, ccErr := oksvg.ReadIconStream(bytes.NewReader(replaced), oksvg.IgnoreErrorMode); ccErr == nil {
				if out, rErr := rasterize(ccIcon); rErr == nil {
					return out, nil
				}
			}
		}
		return nil, err
	}

	// Sanitize modern Web/Figma SVG features that oksvg either hard-fails on
	// (color(display-p3 ...), #RRGGBBAA, transparent, @media inside <style>) or
	// mis-renders (<mask>/<clipPath> outside <defs>, unscaled userSpaceOnUse gradients).
	if needsSVGSanitization(cleanData, gradTransformPrefix != "") {
		if sanitized := prepareSVGForOksvg(cleanData, true, gradTransformPrefix); len(sanitized) > 0 {
			if out, sErr := tryStream(sanitized); sErr == nil {
				return out, nil
			}
		}
		if sanitized := prepareSVGForOksvg(cleanData, false, gradTransformPrefix); len(sanitized) > 0 {
			if out, sErr := tryStream(sanitized); sErr == nil {
				return out, nil
			}
		}
	}

	if out, err := tryStream(cleanData); err == nil {
		return out, nil
	} else {
		// Final fallback: attempt sanitized stream even if heuristic missed an edge case.
		if sanitized := prepareSVGForOksvg(cleanData, false, gradTransformPrefix); len(sanitized) > 0 && !bytes.Equal(sanitized, cleanData) {
			if out2, err2 := tryStream(sanitized); err2 == nil {
				return out2, nil
			}
		}
		return nil, err
	}
}

func computeUserSpaceGradTransformPrefix(vbX, vbY, vbW, vbH, declaredW, declaredH float64, targetSize int) string {
	vw, vh := vbW, vbH
	if vw <= 0 || vh <= 0 {
		vw, vh = declaredW, declaredH
		vbX, vbY = 0, 0
	}
	if vw <= 0 || vh <= 0 {
		vw, vh = float64(targetSize), float64(targetSize)
		vbX, vbY = 0, 0
	}
	maxDim := math.Max(vw, vh)
	scale := float64(targetSize) / maxDim
	offX := (float64(targetSize) - vw*scale) / 2.0
	offY := (float64(targetSize) - vh*scale) / 2.0
	tx := offX - vbX
	ty := offY - vbY
	if math.Abs(scale-1.0) < 1e-6 && math.Abs(tx) < 1e-6 && math.Abs(ty) < 1e-6 {
		return ""
	}
	if math.Abs(tx) < 1e-6 && math.Abs(ty) < 1e-6 {
		return fmt.Sprintf("scale(%g)", scale)
	}
	return fmt.Sprintf("translate(%g %g) scale(%g)", tx, ty, scale)
}

func needsSVGSanitization(data []byte, hasGradTransform bool) bool {
	lower := strings.ToLower(string(data))
	if hasGradTransform && strings.Contains(lower, "userspaceonuse") {
		return true
	}
	for _, needle := range []string{
		"<mask",
		"<clippath",
		"<filter",
		"<foreignobject",
		"@media",
		"@supports",
		"@keyframes",
		"color(",
		"oklch(",
		"oklab(",
		"lch(",
		"lab(",
		"color-mix(",
		"var(",
		"light-dark(",
		"hsla(",
		"transparent",
	} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	// Detect 4-digit (#RGBA) or 8-digit (#RRGGBBAA) CSS hex colors.
	return containsAlphaHexColor(lower)
}

func containsAlphaHexColor(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] != '#' {
			continue
		}
		j := i + 1
		for j < len(s) && isHexDigit(s[j]) {
			j++
		}
		n := j - (i + 1)
		if n == 4 || n == 8 {
			return true
		}
		i = j
	}
	return false
}

func isHexDigit(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

func replaceCurrentColorCaseInsensitive(data []byte, replacement string) []byte {
	const needle = "currentcolor"
	s := string(data)
	lower := strings.ToLower(s)
	if !strings.Contains(lower, needle) {
		return data
	}
	var b strings.Builder
	b.Grow(len(s))
	pos := 0
	for {
		idx := strings.Index(lower[pos:], needle)
		if idx < 0 {
			b.WriteString(s[pos:])
			break
		}
		b.WriteString(s[pos : pos+idx])
		b.WriteString(replacement)
		pos += idx + len(needle)
	}
	return []byte(b.String())
}

// prepareSVGForOksvg rewrites an SVG into a clean subset compatible with oksvg:
//   - Drops <mask>, <clipPath>, <filter>, <foreignObject>, and <metadata> subtrees
//     so unimplemented mask/clip shapes are not rasterized as opaque foreground paths.
//   - Optionally drops <g filter="url(...)"> subtrees nested inside <g mask="url(...)">
//     (Figma/Vite Display-P3 mesh-blur overlays that spill outside the silhouette when
//     unmasked).
//   - Normalizes CSS hex colors (#RGBA, #RRGGBBAA -> rgba(...)), transparent -> none,
//     and strips unsupported CSS Color 4 declarations (color(display-p3 ...), oklch(...),
//     var(...), etc.) so earlier sRGB fallbacks take effect.
//   - Strips @media / @supports / @keyframes blocks inside <style> elements so oksvg's
//     flat CSS class parser succeeds.
func prepareSVGForOksvg(data []byte, dropMaskedFilters bool, gradTransformPrefix string) []byte {
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = false

	var out bytes.Buffer
	enc := xml.NewEncoder(&out)

	skipDepth := 0
	inStyle := false
	var styleBuf strings.Builder
	maskDepthStack := make([]bool, 0, 8)
	rootEmitted := false

	inMaskedGroup := func() bool {
		for _, m := range maskDepthStack {
			if m {
				return true
			}
		}
		return false
	}

	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if skipDepth > 0 {
				skipDepth++
				continue
			}
			local := strings.ToLower(t.Name.Local)
			switch local {
			case "mask", "clippath", "filter", "foreignobject", "metadata":
				skipDepth = 1
				continue
			}

			hasMaskAttr := false
			hasFilterAttr := false
			for _, attr := range t.Attr {
				al := strings.ToLower(attr.Name.Local)
				if al == "mask" && strings.Contains(strings.ToLower(attr.Value), "url(") {
					hasMaskAttr = true
				}
				if al == "filter" && strings.Contains(strings.ToLower(attr.Value), "url(") {
					hasFilterAttr = true
				}
			}
			if dropMaskedFilters && hasFilterAttr && inMaskedGroup() {
				skipDepth = 1
				continue
			}

			maskDepthStack = append(maskDepthStack, hasMaskAttr)
			if local == "style" {
				inStyle = true
				styleBuf.Reset()
			}

			cleanEl := xml.StartElement{Name: xml.Name{Local: t.Name.Local}}
			if local == "svg" && !rootEmitted {
				rootEmitted = true
				cleanEl.Attr = append(cleanEl.Attr, xml.Attr{
					Name:  xml.Name{Local: "xmlns"},
					Value: "http://www.w3.org/2000/svg",
				})
			}
			seenAttr := make(map[string]int, len(t.Attr))
			isUserSpaceGrad := false
			gradTransformIdx := -1
			if gradTransformPrefix != "" && (local == "lineargradient" || local == "radialgradient") {
				for _, attr := range t.Attr {
					if strings.EqualFold(attr.Name.Local, "gradientUnits") &&
						strings.EqualFold(strings.TrimSpace(attr.Value), "userSpaceOnUse") {
						isUserSpaceGrad = true
						break
					}
				}
			}
			for _, attr := range t.Attr {
				if attr.Name.Local == "xmlns" || attr.Name.Space == "xmlns" {
					continue
				}
				al := strings.ToLower(attr.Name.Local)
				switch al {
				case "mask", "clip-path", "filter":
					continue
				}
				val := attr.Value
				if al == "style" {
					val = sanitizeSVGInlineStyle(val)
					if val == "" {
						continue
					}
				} else if isSVGColorAttr(al) {
					norm, ok := sanitizeSVGColorValue(val)
					if !ok {
						continue
					}
					val = norm
				} else if isUserSpaceGrad && al == "gradienttransform" {
					val = strings.TrimSpace(gradTransformPrefix + " " + val)
				}
				cleanAttr := xml.Attr{
					Name:  xml.Name{Local: attr.Name.Local},
					Value: val,
				}
				if prevIdx, dup := seenAttr[al]; dup {
					cleanEl.Attr[prevIdx] = cleanAttr
					if al == "gradienttransform" {
						gradTransformIdx = prevIdx
					}
				} else {
					seenAttr[al] = len(cleanEl.Attr)
					if al == "gradienttransform" {
						gradTransformIdx = len(cleanEl.Attr)
					}
					cleanEl.Attr = append(cleanEl.Attr, cleanAttr)
				}
			}
			if isUserSpaceGrad && gradTransformIdx < 0 {
				cleanEl.Attr = append(cleanEl.Attr, xml.Attr{
					Name:  xml.Name{Local: "gradientTransform"},
					Value: gradTransformPrefix,
				})
			}
			_ = enc.EncodeToken(cleanEl)

		case xml.EndElement:
			if skipDepth > 0 {
				skipDepth--
				continue
			}
			if len(maskDepthStack) > 0 {
				maskDepthStack = maskDepthStack[:len(maskDepthStack)-1]
			}
			if inStyle && strings.EqualFold(t.Name.Local, "style") {
				inStyle = false
				cleanedCSS := sanitizeSVGStyleBlock(styleBuf.String())
				if cleanedCSS != "" {
					_ = enc.EncodeToken(xml.CharData([]byte(cleanedCSS)))
				}
				styleBuf.Reset()
			}
			_ = enc.EncodeToken(xml.EndElement{Name: xml.Name{Local: t.Name.Local}})

		case xml.CharData:
			if skipDepth > 0 {
				continue
			}
			if inStyle {
				styleBuf.Write(t)
				continue
			}
			_ = enc.EncodeToken(t.Copy())
		}
	}
	if err := enc.Flush(); err != nil {
		return nil
	}
	return out.Bytes()
}

func isSVGColorAttr(lowerName string) bool {
	switch lowerName {
	case "fill", "stroke", "color", "stop-color":
		return true
	default:
		return false
	}
}

func sanitizeSVGInlineStyle(raw string) string {
	parts := strings.Split(raw, ";")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		k, v, ok := strings.Cut(part, ":")
		if !ok {
			continue
		}
		kTrim := strings.TrimSpace(k)
		kl := strings.ToLower(kTrim)
		vTrim := strings.TrimSpace(v)
		if kl == "mask" || kl == "mask-type" || kl == "clip-path" || kl == "filter" {
			continue
		}
		if isSVGColorAttr(kl) {
			norm, valid := sanitizeSVGColorValue(vTrim)
			if !valid {
				continue
			}
			vTrim = norm
		} else if hasUnsupportedCSSFunc(strings.ToLower(vTrim)) {
			continue
		}
		out = append(out, kTrim+":"+vTrim)
	}
	return strings.Join(out, ";")
}

func hasUnsupportedCSSFunc(lowerVal string) bool {
	for _, fn := range []string{
		"color(", "oklch(", "oklab(", "lch(", "lab(", "color-mix(", "var(", "light-dark(",
	} {
		if strings.Contains(lowerVal, fn) {
			return true
		}
	}
	return false
}

// normalizeCSSRGBFunc normalizes modern space-separated CSS Color 4 rgb(r g b / a)
// syntax into comma-separated rgb(r,g,b) / rgba(r,g,b,a) accepted by oksvg.
func normalizeCSSRGBFunc(lower string) (string, bool) {
	if !strings.HasSuffix(lower, ")") {
		return "", false
	}
	isRGBA := strings.HasPrefix(lower, "rgba(")
	body := strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(lower, "rgba("), "rgb("), ")")
	if strings.Contains(body, ",") {
		return lower, true
	}
	left, alpha, hasSlash := strings.Cut(body, "/")
	parts := strings.Fields(left)
	if len(parts) != 3 {
		return "", false
	}
	if hasSlash {
		a := strings.TrimSpace(alpha)
		if a == "" {
			return "", false
		}
		return fmt.Sprintf("rgba(%s,%s,%s,%s)", parts[0], parts[1], parts[2], a), true
	}
	if isRGBA {
		return fmt.Sprintf("rgba(%s,%s,%s,1)", parts[0], parts[1], parts[2]), true
	}
	return fmt.Sprintf("rgb(%s,%s,%s)", parts[0], parts[1], parts[2]), true
}

// normalizeCSSHSLFunc converts hsl()/hsla() (including space-separated CSS Color 4
// and alpha forms) into rgba(r,g,b,a) accepted by oksvg.
func normalizeCSSHSLFunc(lower string) (string, bool) {
	if !strings.HasSuffix(lower, ")") {
		return "", false
	}
	body := strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(lower, "hsla("), "hsl("), ")")
	var hStr, sStr, lStr, aStr string
	if strings.Contains(body, ",") {
		parts := strings.Split(body, ",")
		if len(parts) != 3 && len(parts) != 4 {
			return "", false
		}
		hStr, sStr, lStr = strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]), strings.TrimSpace(parts[2])
		if len(parts) == 4 {
			aStr = strings.TrimSpace(parts[3])
		}
	} else {
		left, alpha, hasSlash := strings.Cut(body, "/")
		parts := strings.Fields(left)
		if len(parts) != 3 {
			return "", false
		}
		hStr, sStr, lStr = parts[0], parts[1], parts[2]
		if hasSlash {
			aStr = strings.TrimSpace(alpha)
		}
	}
	hStr = strings.TrimSuffix(hStr, "deg")
	h, err1 := strconv.ParseFloat(hStr, 64)
	s, err2 := strconv.ParseFloat(strings.TrimSuffix(sStr, "%"), 64)
	l, err3 := strconv.ParseFloat(strings.TrimSuffix(lStr, "%"), 64)
	if err1 != nil || err2 != nil || err3 != nil {
		return "", false
	}
	alpha := 1.0
	if aStr != "" {
		if strings.HasSuffix(aStr, "%") {
			if av, err := strconv.ParseFloat(strings.TrimSuffix(aStr, "%"), 64); err == nil {
				alpha = clampUnitFloat(av / 100.0)
			} else {
				return "", false
			}
		} else if av, err := strconv.ParseFloat(aStr, 64); err == nil {
			alpha = clampUnitFloat(av)
		} else {
			return "", false
		}
	}
	h = math.Mod(math.Mod(h, 360)+360, 360)
	s = clampUnitFloat(s / 100.0)
	l = clampUnitFloat(l / 100.0)
	c := (1 - math.Abs(2*l-1)) * s
	x := c * (1 - math.Abs(math.Mod(h/60.0, 2)-1))
	m := l - c/2
	var rp, gp, bp float64
	switch {
	case h < 60:
		rp, gp, bp = c, x, 0
	case h < 120:
		rp, gp, bp = x, c, 0
	case h < 180:
		rp, gp, bp = 0, c, x
	case h < 240:
		rp, gp, bp = 0, x, c
	case h < 300:
		rp, gp, bp = x, 0, c
	default:
		rp, gp, bp = c, 0, x
	}
	r := uint8(math.Round((rp + m) * 255))
	g := uint8(math.Round((gp + m) * 255))
	b := uint8(math.Round((bp + m) * 255))
	if alpha >= 0.9999 {
		return fmt.Sprintf("rgb(%d,%d,%d)", r, g, b), true
	}
	return fmt.Sprintf("rgba(%d,%d,%d,%.4f)", r, g, b, alpha), true
}

// sanitizeSVGColorValue converts CSS color values that oksvg rejects (#RGBA,
// #RRGGBBAA, transparent) into oksvg-compatible forms, and reports false for
// unsupported CSS Color 4 functions so prior sRGB fallbacks remain intact.
func sanitizeSVGColorValue(raw string) (string, bool) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "", false
	}
	lower := strings.ToLower(v)
	if lower == "transparent" {
		return "none", true
	}
	if strings.HasPrefix(lower, "rgb(") || strings.HasPrefix(lower, "rgba(") {
		if norm, ok := normalizeCSSRGBFunc(lower); ok {
			return norm, true
		}
		return "", false
	}
	if strings.HasPrefix(lower, "hsl(") || strings.HasPrefix(lower, "hsla(") {
		if norm, ok := normalizeCSSHSLFunc(lower); ok {
			return norm, true
		}
		return "", false
	}
	if hasUnsupportedCSSFunc(lower) {
		return "", false
	}
	if strings.HasPrefix(v, "#") {
		hexStr := v[1:]
		switch len(hexStr) {
		case 4: // CSS #RGBA
			r, ok1 := parseHexNibble(hexStr[0])
			g, ok2 := parseHexNibble(hexStr[1])
			b, ok3 := parseHexNibble(hexStr[2])
			a, ok4 := parseHexNibble(hexStr[3])
			if ok1 && ok2 && ok3 && ok4 {
				return fmt.Sprintf("rgba(%d,%d,%d,%.4f)", r*17, g*17, b*17, float64(a*17)/255.0), true
			}
			return "", false
		case 8: // CSS #RRGGBBAA (alpha LAST)
			parsed, err := strconv.ParseUint(hexStr, 16, 32)
			if err == nil {
				r := uint8((parsed >> 24) & 0xFF)
				g := uint8((parsed >> 16) & 0xFF)
				b := uint8((parsed >> 8) & 0xFF)
				a := uint8(parsed & 0xFF)
				return fmt.Sprintf("rgba(%d,%d,%d,%.4f)", r, g, b, float64(a)/255.0), true
			}
			return "", false
		}
	}
	return v, true
}

// sanitizeSVGStyleBlock strips CSS comments and nested at-rules (@media, @supports,
// @keyframes, @layer, @font-face, @import) that break oksvg's flat class parser,
// and sanitizes declarations inside remaining rules.
func sanitizeSVGStyleBlock(css string) string {
	// Strip /* ... */ comments.
	var noComments strings.Builder
	i := 0
	for i < len(css) {
		if i+1 < len(css) && css[i] == '/' && css[i+1] == '*' {
			end := strings.Index(css[i+2:], "*/")
			if end < 0 {
				break
			}
			i += 2 + end + 2
			continue
		}
		noComments.WriteByte(css[i])
		i++
	}
	src := noComments.String()

	var out strings.Builder
	pos := 0
	for pos < len(src) {
		for pos < len(src) && (src[pos] == ' ' || src[pos] == '\t' || src[pos] == '\n' || src[pos] == '\r') {
			pos++
		}
		if pos >= len(src) {
			break
		}
		// Skip CSS at-rules (@media { ... }, @import ...;).
		if src[pos] == '@' {
			braceIdx := strings.IndexByte(src[pos:], '{')
			semiIdx := strings.IndexByte(src[pos:], ';')
			if semiIdx >= 0 && (braceIdx < 0 || semiIdx < braceIdx) {
				pos += semiIdx + 1
				continue
			}
			if braceIdx < 0 {
				break
			}
			pos += braceIdx + 1
			depth := 1
			for pos < len(src) && depth > 0 {
				if src[pos] == '{' {
					depth++
				} else if src[pos] == '}' {
					depth--
				}
				pos++
			}
			continue
		}

		braceIdx := strings.IndexByte(src[pos:], '{')
		if braceIdx < 0 {
			break
		}
		selector := strings.TrimSpace(src[pos : pos+braceIdx])
		pos += braceIdx + 1
		endIdx := strings.IndexByte(src[pos:], '}')
		if endIdx < 0 {
			break
		}
		body := sanitizeSVGInlineStyle(src[pos : pos+endIdx])
		pos += endIdx + 1

		// oksvg only understands simple class selectors; keep rules with non-empty bodies.
		if selector != "" && body != "" && !strings.ContainsAny(selector, "{}") {
			out.WriteString(selector)
			out.WriteByte('{')
			out.WriteString(body)
			out.WriteByte('}')
		}
	}
	return out.String()
}

// decodeInlineDataIconURI safely decodes a bounded inline data:image/... URI
// (such as <link rel="icon" href="data:image/svg+xml,...">) into a normalized 64x64 PNG.
func decodeInlineDataIconURI(raw string) (pngBase64 string, hash string, err error) {
	s := strings.TrimSpace(raw)
	if len(s) == 0 || len(s) > projectIconMaxSVGBytes*2 {
		return "", "", errors.New("inline data icon URI empty or exceeds limit")
	}
	if !strings.HasPrefix(strings.ToLower(s), "data:") {
		return "", "", errors.New("not a data URI")
	}
	rest := s[len("data:"):]
	meta, payloadStr, ok := strings.Cut(rest, ",")
	if !ok || strings.TrimSpace(payloadStr) == "" {
		return "", "", errors.New("malformed data URI")
	}

	metaParts := strings.Split(strings.ToLower(strings.TrimSpace(meta)), ";")
	mimeType := strings.TrimSpace(metaParts[0])
	isBase64 := false
	for _, p := range metaParts[1:] {
		if strings.TrimSpace(p) == "base64" {
			isBase64 = true
		}
	}

	var extHint string
	switch mimeType {
	case "image/svg+xml":
		extHint = ".svg"
	case "image/png":
		extHint = ".png"
	case "image/webp":
		extHint = ".webp"
	case "image/x-icon", "image/vnd.microsoft.icon":
		extHint = ".ico"
	case "image/jpeg":
		extHint = ".jpg"
	case "image/gif":
		extHint = ".gif"
	default:
		return "", "", fmt.Errorf("unsupported inline data icon mime %q", mimeType)
	}

	var payload []byte
	if isBase64 {
		compact := strings.Map(func(r rune) rune {
			if r == ' ' || r == '\t' || r == '\r' || r == '\n' {
				return -1
			}
			return r
		}, payloadStr)
		decoded, decErr := base64.StdEncoding.DecodeString(compact)
		if decErr != nil {
			decoded, decErr = base64.RawStdEncoding.DecodeString(compact)
			if decErr != nil {
				return "", "", decErr
			}
		}
		payload = decoded
	} else {
		if extHint != ".svg" {
			return "", "", errors.New("non-base64 inline raster data URI unsupported")
		}
		unescaped := payloadStr
		if u, uErr := url.PathUnescape(payloadStr); uErr == nil {
			unescaped = u
		}
		unescaped = html.UnescapeString(unescaped)
		payload = []byte(unescaped)
	}

	return decodeAndNormalizeProjectIcon(payload, extHint)
}

func parseSVGRootViewport(data []byte) (vbX, vbY, vbW, vbH, w, h float64) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = false
	for {
		tok, err := dec.Token()
		if err != nil {
			return 0, 0, 0, 0, 0, 0
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		if !strings.EqualFold(se.Name.Local, "svg") {
			continue
		}
		for _, attr := range se.Attr {
			switch strings.ToLower(attr.Name.Local) {
			case "viewbox":
				parts := strings.FieldsFunc(attr.Value, func(r rune) bool {
					return r == ',' || r == ' ' || r == '\t' || r == '\n' || r == '\r'
				})
				if len(parts) == 4 {
					x, e1 := strconv.ParseFloat(parts[0], 64)
					y, e2 := strconv.ParseFloat(parts[1], 64)
					vw, e3 := strconv.ParseFloat(parts[2], 64)
					vh, e4 := strconv.ParseFloat(parts[3], 64)
					if e1 == nil && e2 == nil && e3 == nil && e4 == nil && vw > 0 && vh > 0 {
						vbX, vbY, vbW, vbH = x, y, vw, vh
					}
				}
			case "width":
				w = parseSVGLength(attr.Value)
			case "height":
				h = parseSVGLength(attr.Value)
			}
		}
		return vbX, vbY, vbW, vbH, w, h
	}
}

func parseSVGLength(raw string) float64 {
	s := strings.TrimSpace(strings.ToLower(raw))
	if s == "" || strings.HasSuffix(s, "%") {
		return 0
	}
	for _, suffix := range []string{"px", "pt", "pc", "mm", "cm", "in", "em", "rem"} {
		if strings.HasSuffix(s, suffix) {
			s = strings.TrimSpace(strings.TrimSuffix(s, suffix))
			break
		}
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}
