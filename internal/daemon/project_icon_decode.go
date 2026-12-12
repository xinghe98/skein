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
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"math"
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

	f, err := os.Open(path)
	if err != nil {
		return "", "", err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return "", "", err
	}
	if !info.Mode().IsRegular() {
		return "", "", errors.New("project icon is not a regular file")
	}
	if info.Size() <= 0 {
		return "", "", errors.New("project icon file is empty")
	}
	if info.Size() > maxBytes {
		return "", "", fmt.Errorf("project icon size %d exceeds limit %d", info.Size(), maxBytes)
	}

	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return "", "", err
	}
	if int64(len(data)) > maxBytes {
		return "", "", fmt.Errorf("project icon size exceeds limit %d", maxBytes)
	}
	return decodeAndNormalizeProjectIcon(data, ext)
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

func decodeSVGTo64x64(data []byte) (dst *image.RGBA, retErr error) {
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
	declaredW, declaredH := parseSVGRootDimensions(cleanData)

	rasterize := func(icon *oksvg.SvgIcon) (*image.RGBA, error) {
		if icon == nil {
			return nil, errors.New("svg icon is nil")
		}
		vw, vh := icon.ViewBox.W, icon.ViewBox.H
		if vw <= 0 || vh <= 0 {
			if declaredW > 0 && declaredH > 0 {
				vw, vh = declaredW, declaredH
			} else {
				vw, vh = float64(projectIconTargetSize), float64(projectIconTargetSize)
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
		scale := float64(projectIconTargetSize) / maxDim
		targetW := vw * scale
		targetH := vh * scale
		offX := (float64(projectIconTargetSize) - targetW) / 2.0
		offY := (float64(projectIconTargetSize) - targetH) / 2.0

		icon.SetTarget(offX, offY, targetW, targetH)
		out := image.NewRGBA(image.Rect(0, 0, projectIconTargetSize, projectIconTargetSize))
		scanner := rasterx.NewScannerGV(projectIconTargetSize, projectIconTargetSize, out, out.Bounds())
		dasher := rasterx.NewDasher(projectIconTargetSize, projectIconTargetSize, scanner)
		icon.Draw(dasher, 1.0)
		if !hasNonTransparentPixel(out) {
			return nil, errors.New("rasterized svg is completely transparent")
		}
		return out, nil
	}

	icon, err := oksvg.ReadIconStream(bytes.NewReader(cleanData), oksvg.IgnoreErrorMode)
	if err == nil {
		if out, rErr := rasterize(icon); rErr == nil {
			return out, nil
		} else {
			err = rErr
		}
	}

	// Retry monochrome currentColor SVGs with a balanced neutral stroke/fill color.
	if strings.Contains(strings.ToLower(string(cleanData)), "currentcolor") {
		if ccIcon, ccErr := oksvg.ReadReplacingCurrentColor(bytes.NewReader(cleanData), "#8E96A4", oksvg.IgnoreErrorMode); ccErr == nil {
			if out, rErr := rasterize(ccIcon); rErr == nil {
				return out, nil
			}
		}
	}

	return nil, err
}

func parseSVGRootDimensions(data []byte) (float64, float64) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = false
	for {
		tok, err := dec.Token()
		if err != nil {
			return 0, 0
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		if !strings.EqualFold(se.Name.Local, "svg") {
			continue
		}
		var w, h float64
		for _, attr := range se.Attr {
			switch strings.ToLower(attr.Name.Local) {
			case "width":
				w = parseSVGLength(attr.Value)
			case "height":
				h = parseSVGLength(attr.Value)
			}
		}
		return w, h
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
