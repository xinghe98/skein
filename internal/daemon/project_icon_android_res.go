package daemon

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	xdraw "golang.org/x/image/draw"
)

const (
	androidAdaptiveCanvasSize  = 216 // 2x supersampled 108dp adaptive icon canvas
	androidAdaptiveCropInset   = 36  // 18dp / 108dp bleed margin -> 144x144 (72dp visible viewport)
	androidMaxColorValueFiles  = 16
	androidMaxColorResolveHops = 6
	androidMaxDrawableNesting  = 4
)

var androidDensityBuckets = []string{
	"xxxhdpi",
	"xxhdpi",
	"xhdpi",
	"hdpi",
	"mdpi",
	"nodpi",
}

var androidXMLBuckets = []string{
	"anydpi-v26",
	"anydpi",
	"v26",
	"v24",
	"nodpi",
	"",
}

type androidResRef struct {
	resType string // "mipmap", "drawable", "color"
	resName string
}

// tryAndroidModuleIcon inspects an Android source-set root (e.g. app/src/main,
// androidApp/src/main, composeApp/src/androidMain, android/app/src/main) for
// the launcher icon declared in AndroidManifest.xml (falling back to ic_launcher).
func (s *projectIconScanner) tryAndroidModuleIcon(moduleMainRel string) (DiscoveredProjectIcon, bool) {
	moduleMainRel = strings.Trim(strings.ReplaceAll(moduleMainRel, "\\", "/"), "/")
	if moduleMainRel == "" {
		return DiscoveredProjectIcon{}, false
	}
	resAbs := filepath.Join(s.evalRoot, filepath.FromSlash(moduleMainRel), "res")
	info, err := os.Stat(resAbs)
	if err != nil || !info.IsDir() {
		return DiscoveredProjectIcon{}, false
	}

	var refs []androidResRef
	manifestAbs := filepath.Join(s.evalRoot, filepath.FromSlash(moduleMainRel), "AndroidManifest.xml")
	if raw, _, ok := readSafeManifestFile(s.evalRoot, manifestAbs, projectIconMaxManifestBytes); ok {
		refs = append(refs, parseAndroidManifestIconRefs(trimUTF8BOM(raw))...)
	}
	// Always keep standard ic_launcher / ic_launcher_round as fallback.
	refs = appendUniqueAndroidResRef(refs, androidResRef{resType: "mipmap", resName: "ic_launcher"})
	refs = appendUniqueAndroidResRef(refs, androidResRef{resType: "mipmap", resName: "ic_launcher_round"})
	refs = appendUniqueAndroidResRef(refs, androidResRef{resType: "drawable", resName: "ic_launcher"})

	// Pass 1: Prefer pre-rendered raster mipmap/drawable (PNG/WebP/JPG) across densities.
	for _, ref := range refs {
		if ref.resType != "mipmap" && ref.resType != "drawable" {
			continue
		}
		if icon, ok := s.tryAndroidRasterResource(resAbs, ref.resType, ref.resName); ok {
			return icon, true
		}
	}

	// Pass 2: Resolve modern Android Adaptive Icon / VectorDrawable XML.
	var colors map[string]string
	colorsLoaded := false
	loadColors := func() map[string]string {
		if !colorsLoaded {
			colors = s.loadAndroidColorResources(resAbs)
			colorsLoaded = true
		}
		return colors
	}

	for _, ref := range refs {
		if ref.resType != "mipmap" && ref.resType != "drawable" {
			continue
		}
		if icon, ok := s.tryAndroidXMLResource(resAbs, ref.resType, ref.resName, loadColors); ok {
			return icon, true
		}
	}

	return DiscoveredProjectIcon{}, false
}

func appendUniqueAndroidResRef(list []androidResRef, item androidResRef) []androidResRef {
	if item.resType == "" || item.resName == "" {
		return list
	}
	for _, existing := range list {
		if existing.resType == item.resType && existing.resName == item.resName {
			return list
		}
	}
	return append(list, item)
}

func parseAndroidManifestIconRefs(raw []byte) []androidResRef {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	dec.Strict = false
	var primary, round []androidResRef
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		se, ok := tok.(xml.StartElement)
		if !ok || !strings.EqualFold(se.Name.Local, "application") {
			continue
		}
		for _, attr := range se.Attr {
			switch strings.ToLower(attr.Name.Local) {
			case "icon":
				if ref, ok := parseAndroidResRef(attr.Value); ok {
					primary = appendUniqueAndroidResRef(primary, ref)
				}
			case "roundicon":
				if ref, ok := parseAndroidResRef(attr.Value); ok {
					round = appendUniqueAndroidResRef(round, ref)
				}
			}
		}
		break
	}
	for _, r := range round {
		primary = appendUniqueAndroidResRef(primary, r)
	}
	return primary
}

func parseAndroidResRef(raw string) (androidResRef, bool) {
	s := strings.TrimSpace(raw)
	if !strings.HasPrefix(s, "@") {
		return androidResRef{}, false
	}
	body := strings.TrimPrefix(s, "@")
	if strings.HasPrefix(body, "android:") {
		body = strings.TrimPrefix(body, "android:")
	}
	resType, resName, ok := strings.Cut(body, "/")
	if !ok {
		return androidResRef{}, false
	}
	resType = strings.ToLower(strings.TrimSpace(resType))
	resName = strings.TrimSpace(resName)
	if resName == "" || strings.ContainsAny(resName, `/\..*?{}$`) {
		return androidResRef{}, false
	}
	switch resType {
	case "mipmap", "drawable", "color":
		return androidResRef{resType: resType, resName: resName}, true
	default:
		return androidResRef{}, false
	}
}

func (s *projectIconScanner) tryAndroidRasterResource(resAbs, resType, resName string) (DiscoveredProjectIcon, bool) {
	dirs := make([]string, 0, len(androidDensityBuckets)+1)
	for _, density := range androidDensityBuckets {
		dirs = append(dirs, resType+"-"+density)
	}
	dirs = append(dirs, resType)

	for _, dir := range dirs {
		for _, ext := range []string{".png", ".webp", ".jpg", ".jpeg"} {
			candidate := filepath.Join(resAbs, dir, resName+ext)
			if icon, ok := s.tryFile(candidate); ok {
				return icon, true
			}
		}
	}
	return DiscoveredProjectIcon{}, false
}

func (s *projectIconScanner) findAndroidXMLResourceFile(resAbs, resType, resName string) (string, string, int64, []byte, bool) {
	for _, suffix := range androidXMLBuckets {
		dir := resType
		if suffix != "" {
			dir = resType + "-" + suffix
		}
		candidate := filepath.Join(resAbs, dir, resName+".xml")
		raw, resolved, ok := readSafeManifestFile(s.evalRoot, candidate, projectIconMaxManifestBytes)
		if !ok {
			continue
		}
		_, relSlash, mtimeMs, safe := resolveSafeIconCandidate(s.evalRoot, resolved)
		if !safe {
			continue
		}
		return resolved, relSlash, mtimeMs, trimUTF8BOM(raw), true
	}
	return "", "", 0, nil, false
}

func (s *projectIconScanner) tryAndroidXMLResource(
	resAbs, resType, resName string,
	loadColors func() map[string]string,
) (DiscoveredProjectIcon, bool) {
	resolved, relSlash, mtimeMs, raw, ok := s.findAndroidXMLResourceFile(resAbs, resType, resName)
	if !ok {
		return DiscoveredProjectIcon{}, false
	}
	key := normalizeComparePath(resolved)
	if _, already := s.seen[key]; already {
		return DiscoveredProjectIcon{}, false
	}
	s.seen[key] = struct{}{}

	rootTag := peekXMLRootTag(raw)
	switch strings.ToLower(rootTag) {
	case "adaptive-icon":
		canvas, err := s.renderAndroidAdaptiveIcon(resAbs, raw, loadColors())
		if err != nil {
			return DiscoveredProjectIcon{}, false
		}
		b64, hash, err := encodeNormalizedProjectIcon(canvas)
		if err != nil {
			return DiscoveredProjectIcon{}, false
		}
		return DiscoveredProjectIcon{
			IconPNGBase64:     b64,
			IconHash:          hash,
			IconSource:        relSlash,
			IconSourceMtimeMs: mtimeMs,
		}, true
	case "vector":
		svgData, err := androidVectorXMLToSVG(raw, loadColors())
		if err != nil {
			return DiscoveredProjectIcon{}, false
		}
		canvas, err := decodeSVGTo64x64(svgData)
		if err != nil {
			return DiscoveredProjectIcon{}, false
		}
		b64, hash, err := encodeNormalizedProjectIcon(canvas)
		if err != nil {
			return DiscoveredProjectIcon{}, false
		}
		return DiscoveredProjectIcon{
			IconPNGBase64:     b64,
			IconHash:          hash,
			IconSource:        relSlash,
			IconSourceMtimeMs: mtimeMs,
		}, true
	case "layer-list", "inset", "shape":
		layerImg, err := s.renderAndroidDrawableXMLToCanvas(resAbs, raw, androidAdaptiveCanvasSize, loadColors(), 0)
		if err != nil {
			return DiscoveredProjectIcon{}, false
		}
		canvas, err := normalizeRasterTo64x64(layerImg)
		if err != nil {
			return DiscoveredProjectIcon{}, false
		}
		b64, hash, err := encodeNormalizedProjectIcon(canvas)
		if err != nil {
			return DiscoveredProjectIcon{}, false
		}
		return DiscoveredProjectIcon{
			IconPNGBase64:     b64,
			IconHash:          hash,
			IconSource:        relSlash,
			IconSourceMtimeMs: mtimeMs,
		}, true
	default:
		return DiscoveredProjectIcon{}, false
	}
}

func peekXMLRootTag(raw []byte) string {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	dec.Strict = false
	for {
		tok, err := dec.Token()
		if err != nil {
			return ""
		}
		if se, ok := tok.(xml.StartElement); ok {
			return se.Name.Local
		}
	}
}

// loadAndroidColorResources reads res/values/colors.xml and other bounded XML
// files under res/values/ into a name -> raw-value lookup table.
func (s *projectIconScanner) loadAndroidColorResources(resAbs string) map[string]string {
	colors := make(map[string]string, 16)
	valuesDir := filepath.Join(resAbs, "values")
	entries, err := os.ReadDir(valuesDir)
	if err != nil {
		return colors
	}

	var files []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".xml") {
			continue
		}
		files = append(files, entry.Name())
	}
	sort.Slice(files, func(i, j int) bool {
		// Prioritize colors.xml before other values files.
		iColors := strings.EqualFold(files[i], "colors.xml")
		jColors := strings.EqualFold(files[j], "colors.xml")
		if iColors != jColors {
			return iColors
		}
		return files[i] < files[j]
	})
	if len(files) > androidMaxColorValueFiles {
		files = files[:androidMaxColorValueFiles]
	}

	for _, name := range files {
		raw, _, ok := readSafeManifestFile(s.evalRoot, filepath.Join(valuesDir, name), projectIconMaxManifestBytes)
		if !ok {
			continue
		}
		parseAndroidColorValuesXML(trimUTF8BOM(raw), colors)
	}
	return colors
}

func parseAndroidColorValuesXML(raw []byte, dst map[string]string) {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	dec.Strict = false
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		tag := strings.ToLower(se.Name.Local)
		if tag != "color" && tag != "item" {
			continue
		}
		var name, itemType string
		for _, attr := range se.Attr {
			switch strings.ToLower(attr.Name.Local) {
			case "name":
				name = strings.TrimSpace(attr.Value)
			case "type":
				itemType = strings.ToLower(strings.TrimSpace(attr.Value))
			}
		}
		if tag == "item" && itemType != "color" {
			continue
		}
		if name == "" {
			continue
		}
		var val string
		if dec.DecodeElement(&val, &se) == nil {
			val = strings.TrimSpace(val)
			if val != "" {
				if _, exists := dst[name]; !exists {
					dst[name] = val
				}
			}
		}
	}
}

type androidAdaptiveLayerSpec struct {
	drawableRef string
	inlineXML   []byte
}

func parseAndroidAdaptiveIconLayers(raw []byte) (bg, fg androidAdaptiveLayerSpec, hasBG, hasFG bool) {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	dec.Strict = false
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		tag := strings.ToLower(se.Name.Local)
		if tag != "background" && tag != "foreground" {
			continue
		}
		var spec androidAdaptiveLayerSpec
		for _, attr := range se.Attr {
			if strings.EqualFold(attr.Name.Local, "drawable") {
				spec.drawableRef = strings.TrimSpace(attr.Value)
			}
		}
		if spec.drawableRef == "" {
			spec.inlineXML = readFirstDrawableChildXML(dec, se.Name.Local)
		} else {
			_ = dec.Skip()
		}
		if spec.drawableRef != "" || len(spec.inlineXML) > 0 {
			if tag == "background" {
				bg = spec
				hasBG = true
			} else {
				fg = spec
				hasFG = true
			}
		}
	}
	return bg, fg, hasBG, hasFG
}

// readFirstDrawableChildXML consumes tokens until the matching </parentLocal>
// and captures the first inline <vector>, <shape>, <inset>, <layer-list>, or <color>
// element (including inside <aapt:attr name="android:drawable">).
func readFirstDrawableChildXML(dec *xml.Decoder, parentLocal string) []byte {
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return nil
		}
		switch t := tok.(type) {
		case xml.StartElement:
			local := strings.ToLower(t.Name.Local)
			if local == "vector" || local == "shape" || local == "inset" || local == "layer-list" || local == "color" {
				captured := captureXMLElement(dec, t)
				// Drain remaining tokens inside parentLocal.
				for depth > 0 {
					nt, nerr := dec.Token()
					if nerr != nil {
						break
					}
					switch nt.(type) {
					case xml.StartElement:
						depth++
					case xml.EndElement:
						depth--
					}
				}
				return captured
			}
			depth++
		case xml.EndElement:
			depth--
			if depth == 0 && strings.EqualFold(t.Name.Local, parentLocal) {
				return nil
			}
		}
	}
	return nil
}

func captureXMLElement(dec *xml.Decoder, start xml.StartElement) []byte {
	cleanStart := func(se xml.StartElement) xml.StartElement {
		out := xml.StartElement{Name: xml.Name{Local: se.Name.Local}}
		for _, attr := range se.Attr {
			if attr.Name.Local == "xmlns" || attr.Name.Space == "xmlns" {
				continue
			}
			out.Attr = append(out.Attr, xml.Attr{
				Name:  xml.Name{Local: attr.Name.Local},
				Value: attr.Value,
			})
		}
		return out
	}
	var buf bytes.Buffer
	enc := xml.NewEncoder(&buf)
	_ = enc.EncodeToken(cleanStart(start))
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			_ = enc.EncodeToken(cleanStart(t))
		case xml.EndElement:
			depth--
			_ = enc.EncodeToken(xml.EndElement{Name: xml.Name{Local: t.Name.Local}})
		case xml.CharData:
			_ = enc.EncodeToken(t.Copy())
		}
	}
	_ = enc.Flush()
	return buf.Bytes()
}

func (s *projectIconScanner) renderAndroidAdaptiveIcon(resAbs string, raw []byte, colors map[string]string) (*image.RGBA, error) {
	bgSpec, fgSpec, hasBG, hasFG := parseAndroidAdaptiveIconLayers(raw)
	if !hasBG && !hasFG {
		return nil, errors.New("adaptive-icon has neither background nor foreground")
	}

	composite := image.NewRGBA(image.Rect(0, 0, androidAdaptiveCanvasSize, androidAdaptiveCanvasSize))
	renderedLayers := 0

	if hasBG {
		if bgImg, err := s.renderAdaptiveLayerSpec(resAbs, bgSpec, androidAdaptiveCanvasSize, colors, 0); err == nil && bgImg != nil {
			draw.Draw(composite, composite.Bounds(), bgImg, bgImg.Bounds().Min, draw.Over)
			renderedLayers++
		}
	}
	if hasFG {
		if fgImg, err := s.renderAdaptiveLayerSpec(resAbs, fgSpec, androidAdaptiveCanvasSize, colors, 0); err == nil && fgImg != nil {
			draw.Draw(composite, composite.Bounds(), fgImg, fgImg.Bounds().Min, draw.Over)
			renderedLayers++
		}
	}
	if renderedLayers == 0 || !hasNonTransparentPixel(composite) {
		return nil, errors.New("adaptive-icon produced empty image")
	}

	// Crop the standard Android adaptive-icon 72dp visible center out of the 108dp canvas.
	cropRect := image.Rect(
		androidAdaptiveCropInset,
		androidAdaptiveCropInset,
		androidAdaptiveCanvasSize-androidAdaptiveCropInset,
		androidAdaptiveCanvasSize-androidAdaptiveCropInset,
	)
	cropped := image.NewRGBA(image.Rect(0, 0, cropRect.Dx(), cropRect.Dy()))
	draw.Draw(cropped, cropped.Bounds(), composite, cropRect.Min, draw.Src)

	if !hasNonTransparentPixel(cropped) {
		// Fall back to full uncropped canvas if foreground drew outside safe zone.
		return normalizeRasterTo64x64(composite)
	}
	return normalizeRasterTo64x64(cropped)
}

func (s *projectIconScanner) renderAdaptiveLayerSpec(
	resAbs string,
	spec androidAdaptiveLayerSpec,
	size int,
	colors map[string]string,
	depth int,
) (*image.RGBA, error) {
	if depth > androidMaxDrawableNesting {
		return nil, errors.New("android drawable nesting exceeded")
	}
	if len(spec.inlineXML) > 0 {
		return s.renderAndroidDrawableXMLToCanvas(resAbs, spec.inlineXML, size, colors, depth)
	}
	return s.renderAndroidDrawableRefToCanvas(resAbs, spec.drawableRef, size, colors, depth)
}

func (s *projectIconScanner) renderAndroidDrawableRefToCanvas(
	resAbs, refStr string,
	size int,
	colors map[string]string,
	depth int,
) (*image.RGBA, error) {
	if depth > androidMaxDrawableNesting {
		return nil, errors.New("android drawable nesting exceeded")
	}
	refStr = strings.TrimSpace(refStr)
	if refStr == "" {
		return nil, errors.New("empty android drawable reference")
	}

	// Direct inline hex color or @color/... reference.
	if strings.HasPrefix(refStr, "#") || strings.HasPrefix(strings.ToLower(refStr), "@color/") || strings.HasPrefix(strings.ToLower(refStr), "@android:color/") {
		c, ok := resolveAndroidColorRGBA(refStr, colors, 0)
		if !ok {
			return nil, fmt.Errorf("unresolved android color %q", refStr)
		}
		return makeSolidAndroidCanvas(size, c), nil
	}

	ref, ok := parseAndroidResRef(refStr)
	if !ok {
		return nil, fmt.Errorf("invalid android resource ref %q", refStr)
	}
	if ref.resType == "color" {
		c, ok := resolveAndroidColorRGBA(refStr, colors, 0)
		if !ok {
			return nil, fmt.Errorf("unresolved android color %q", refStr)
		}
		return makeSolidAndroidCanvas(size, c), nil
	}

	// Prefer XML vector/drawable if present (common for adaptive-icon layers), then raster.
	if _, _, _, xmlBytes, found := s.findAndroidXMLResourceFile(resAbs, ref.resType, ref.resName); found {
		if img, err := s.renderAndroidDrawableXMLToCanvas(resAbs, xmlBytes, size, colors, depth+1); err == nil && img != nil {
			return img, nil
		}
	}

	// Fall back to raster PNG/WebP/JPG in mipmap-* or drawable-*.
	dirs := make([]string, 0, len(androidDensityBuckets)+1)
	for _, density := range androidDensityBuckets {
		dirs = append(dirs, ref.resType+"-"+density)
	}
	dirs = append(dirs, ref.resType)
	for _, dir := range dirs {
		for _, ext := range []string{".png", ".webp", ".jpg", ".jpeg"} {
			candidate := filepath.Join(resAbs, dir, ref.resName+ext)
			resolved, _, _, safe := resolveSafeIconCandidate(s.evalRoot, candidate)
			if !safe {
				continue
			}
			raw, err := readBoundedIconBytes(resolved, projectIconMaxRasterBytes)
			if err != nil {
				continue
			}
			srcImg, err := decodeStandardRaster(raw)
			if err != nil {
				continue
			}
			return scaleImageToSquareCanvas(srcImg, size), nil
		}
	}

	return nil, fmt.Errorf("android resource %s not found", refStr)
}

func (s *projectIconScanner) renderAndroidDrawableXMLToCanvas(
	resAbs string,
	raw []byte,
	size int,
	colors map[string]string,
	depth int,
) (*image.RGBA, error) {
	if depth > androidMaxDrawableNesting {
		return nil, errors.New("android drawable xml nesting exceeded")
	}
	rootTag := strings.ToLower(peekXMLRootTag(raw))
	switch rootTag {
	case "vector":
		svgData, err := androidVectorXMLToSVG(raw, colors)
		if err != nil {
			return nil, err
		}
		return decodeSVGToCanvas(svgData, size)
	case "color":
		c, ok := parseAndroidColorDrawableXML(raw, colors)
		if !ok {
			return nil, errors.New("invalid android color drawable")
		}
		return makeSolidAndroidCanvas(size, c), nil
	case "shape":
		svgData, err := androidShapeXMLToSVG(raw, colors)
		if err != nil {
			return nil, err
		}
		return decodeSVGToCanvas(svgData, size)
	case "inset":
		return s.renderAndroidInsetXMLToCanvas(resAbs, raw, size, colors, depth)
	case "layer-list":
		return s.renderAndroidLayerListXMLToCanvas(resAbs, raw, size, colors, depth)
	case "bitmap":
		ref := parseAndroidBitmapDrawableSrc(raw)
		if ref == "" {
			return nil, errors.New("bitmap drawable missing src")
		}
		return s.renderAndroidDrawableRefToCanvas(resAbs, ref, size, colors, depth+1)
	default:
		return nil, fmt.Errorf("unsupported android drawable root <%s>", rootTag)
	}
}

func (s *projectIconScanner) renderAndroidInsetXMLToCanvas(
	resAbs string,
	raw []byte,
	size int,
	colors map[string]string,
	depth int,
) (*image.RGBA, error) {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	dec.Strict = false
	var drawableRef string
	var insetFrac float64
	var inlineXML []byte
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		se, ok := tok.(xml.StartElement)
		if !ok || !strings.EqualFold(se.Name.Local, "inset") {
			continue
		}
		for _, attr := range se.Attr {
			switch strings.ToLower(attr.Name.Local) {
			case "drawable":
				drawableRef = strings.TrimSpace(attr.Value)
			case "inset":
				insetFrac = parseAndroidInsetFraction(attr.Value)
			}
		}
		if drawableRef == "" {
			inlineXML = readFirstDrawableChildXML(dec, se.Name.Local)
		}
		break
	}
	var inner *image.RGBA
	var err error
	if len(inlineXML) > 0 {
		inner, err = s.renderAndroidDrawableXMLToCanvas(resAbs, inlineXML, size, colors, depth+1)
	} else {
		inner, err = s.renderAndroidDrawableRefToCanvas(resAbs, drawableRef, size, colors, depth+1)
	}
	if err != nil {
		return nil, err
	}
	if insetFrac <= 0 || insetFrac >= 0.45 {
		return inner, nil
	}
	pad := int(math.Round(float64(size) * insetFrac))
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	dstRect := image.Rect(pad, pad, size-pad, size-pad)
	xdraw.CatmullRom.Scale(dst, dstRect, inner, inner.Bounds(), xdraw.Over, nil)
	return dst, nil
}

func parseAndroidInsetFraction(raw string) float64 {
	s := strings.TrimSpace(strings.ToLower(raw))
	if strings.HasSuffix(s, "%") {
		if v, err := strconv.ParseFloat(strings.TrimSuffix(s, "%"), 64); err == nil && v > 0 && v < 45 {
			return v / 100.0
		}
		return 0
	}
	v := parseAndroidDimen(s)
	if v > 0 && v < 48 {
		return v / 108.0
	}
	return 0
}

func (s *projectIconScanner) renderAndroidLayerListXMLToCanvas(
	resAbs string,
	raw []byte,
	size int,
	colors map[string]string,
	depth int,
) (*image.RGBA, error) {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	dec.Strict = false
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	count := 0
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		se, ok := tok.(xml.StartElement)
		if !ok || !strings.EqualFold(se.Name.Local, "item") {
			continue
		}
		if count >= 8 {
			break
		}
		var ref string
		for _, attr := range se.Attr {
			if strings.EqualFold(attr.Name.Local, "drawable") {
				ref = strings.TrimSpace(attr.Value)
			}
		}
		var layer *image.RGBA
		var lerr error
		if ref != "" {
			layer, lerr = s.renderAndroidDrawableRefToCanvas(resAbs, ref, size, colors, depth+1)
			_ = dec.Skip()
		} else if child := readFirstDrawableChildXML(dec, se.Name.Local); len(child) > 0 {
			layer, lerr = s.renderAndroidDrawableXMLToCanvas(resAbs, child, size, colors, depth+1)
		}
		if lerr == nil && layer != nil {
			draw.Draw(dst, dst.Bounds(), layer, layer.Bounds().Min, draw.Over)
			count++
		}
	}
	if count == 0 || !hasNonTransparentPixel(dst) {
		return nil, errors.New("layer-list produced empty image")
	}
	return dst, nil
}

func parseAndroidColorDrawableXML(raw []byte, colors map[string]string) (color.NRGBA, bool) {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	dec.Strict = false
	for {
		tok, err := dec.Token()
		if err != nil {
			return color.NRGBA{}, false
		}
		se, ok := tok.(xml.StartElement)
		if !ok || !strings.EqualFold(se.Name.Local, "color") {
			continue
		}
		for _, attr := range se.Attr {
			if strings.EqualFold(attr.Name.Local, "color") {
				return resolveAndroidColorRGBA(attr.Value, colors, 0)
			}
		}
	}
}

func parseAndroidBitmapDrawableSrc(raw []byte) string {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	dec.Strict = false
	for {
		tok, err := dec.Token()
		if err != nil {
			return ""
		}
		se, ok := tok.(xml.StartElement)
		if !ok || !strings.EqualFold(se.Name.Local, "bitmap") {
			continue
		}
		for _, attr := range se.Attr {
			if strings.EqualFold(attr.Name.Local, "src") {
				return strings.TrimSpace(attr.Value)
			}
		}
	}
}

func androidShapeXMLToSVG(raw []byte, colors map[string]string) ([]byte, error) {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	dec.Strict = false
	shapeType := "rectangle"
	var solidColor *color.NRGBA
	var hasGrad bool
	var gradType string
	var gradAngle float64
	var startCol, centerCol, endCol *color.NRGBA

	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch strings.ToLower(se.Name.Local) {
		case "shape":
			for _, attr := range se.Attr {
				if strings.EqualFold(attr.Name.Local, "shape") {
					shapeType = strings.ToLower(strings.TrimSpace(attr.Value))
				}
			}
		case "solid":
			for _, attr := range se.Attr {
				if strings.EqualFold(attr.Name.Local, "color") {
					if c, ok := resolveAndroidColorRGBA(attr.Value, colors, 0); ok {
						cc := c
						solidColor = &cc
					}
				}
			}
		case "gradient":
			hasGrad = true
			gradType = "linear"
			for _, attr := range se.Attr {
				switch strings.ToLower(attr.Name.Local) {
				case "type":
					gradType = strings.ToLower(strings.TrimSpace(attr.Value))
				case "angle":
					if v, err := strconv.ParseFloat(strings.TrimSpace(attr.Value), 64); err == nil {
						gradAngle = v
					}
				case "startcolor":
					if c, ok := resolveAndroidColorRGBA(attr.Value, colors, 0); ok {
						cc := c
						startCol = &cc
					}
				case "centercolor":
					if c, ok := resolveAndroidColorRGBA(attr.Value, colors, 0); ok {
						cc := c
						centerCol = &cc
					}
				case "endcolor":
					if c, ok := resolveAndroidColorRGBA(attr.Value, colors, 0); ok {
						cc := c
						endCol = &cc
					}
				}
			}
		}
	}

	var b strings.Builder
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 108 108">`)
	fillAttr := ""
	if hasGrad && startCol != nil && endCol != nil {
		b.WriteString(`<defs>`)
		if gradType == "radial" {
			b.WriteString(`<radialGradient id="sg0" gradientUnits="userSpaceOnUse" cx="54" cy="54" r="54">`)
		} else {
			rad := gradAngle * math.Pi / 180.0
			dx := math.Cos(rad) * 54.0
			dy := -math.Sin(rad) * 54.0
			fmt.Fprintf(&b, `<linearGradient id="sg0" gradientUnits="userSpaceOnUse" x1="%.2f" y1="%.2f" x2="%.2f" y2="%.2f">`,
				54.0-dx, 54.0-dy, 54.0+dx, 54.0+dy)
		}
		writeSVGGradientStop(&b, 0, *startCol)
		if centerCol != nil {
			writeSVGGradientStop(&b, 0.5, *centerCol)
		}
		writeSVGGradientStop(&b, 1, *endCol)
		if gradType == "radial" {
			b.WriteString(`</radialGradient></defs>`)
		} else {
			b.WriteString(`</linearGradient></defs>`)
		}
		fillAttr = `fill="url(#sg0)"`
	} else if solidColor != nil && solidColor.A > 0 {
		fillAttr = fmt.Sprintf(`fill="%s" fill-opacity="%.4f"`, formatHexRGB(*solidColor), float64(solidColor.A)/255.0)
	} else {
		return nil, errors.New("android shape has no visible fill")
	}

	if shapeType == "oval" {
		fmt.Fprintf(&b, `<circle cx="54" cy="54" r="54" %s/>`, fillAttr)
	} else {
		fmt.Fprintf(&b, `<rect x="0" y="0" width="108" height="108" %s/>`, fillAttr)
	}
	b.WriteString(`</svg>`)
	return []byte(b.String()), nil
}

// -----------------------------------------------------------------------------
// Android VectorDrawable XML -> SVG Translator
// -----------------------------------------------------------------------------

type androidGradStop struct {
	offset float64
	col    color.NRGBA
}

type androidGradientDef struct {
	id       string
	gradType string // "linear", "radial", "sweep"
	startX   float64
	startY   float64
	endX     float64
	endY     float64
	centerX  float64
	centerY  float64
	radius   float64
	tileMode string
	stops    []androidGradStop
}

type androidPathBuilder struct {
	pathData         string
	fillColor        string
	fillGradID       string
	fillAlpha        float64
	hasFillAlpha     bool
	fillType         string
	strokeColor      string
	strokeGradID     string
	strokeAlpha      float64
	hasStrokeAlpha   bool
	strokeWidth      string
	strokeLineCap    string
	strokeLineJoin   string
	strokeMiterLimit string
}

// androidVectorXMLToSVG translates an Android <vector> VectorDrawable XML document
// (including <group> transforms, <path> fills/strokes, #AARRGGBB colors, @color refs,
// and <aapt:attr><gradient> linear/radial gradients) into a clean standalone SVG.
func androidVectorXMLToSVG(raw []byte, colors map[string]string) ([]byte, error) {
	if err := validateSVGSafety(raw); err != nil {
		return nil, err
	}

	dec := xml.NewDecoder(bytes.NewReader(raw))
	dec.Strict = false

	var (
		vw, vh     float64
		wFallback  float64
		hFallback  float64
		rootAlpha  float64 = 1.0
		foundRoot  bool
		grads      []androidGradientDef
		body       strings.Builder
		curPath    *androidPathBuilder
		curAaptFor string // "fill" or "stroke"
		curGrad    *androidGradientDef
		skipDepth  int
	)

	flushPath := func(p *androidPathBuilder) {
		if p == nil || strings.TrimSpace(p.pathData) == "" {
			return
		}
		body.WriteString(`<path d="`)
		xml.EscapeText(&body, []byte(p.pathData))
		body.WriteByte('"')

		// Fill (Android defaults to none when fillColor is omitted).
		fillAlpha := 1.0
		if p.hasFillAlpha {
			fillAlpha = clampUnitFloat(p.fillAlpha)
		}
		if p.fillGradID != "" {
			fmt.Fprintf(&body, ` fill="url(#%s)"`, p.fillGradID)
			if fillAlpha < 1.0 {
				fmt.Fprintf(&body, ` fill-opacity="%.4f"`, fillAlpha)
			}
		} else if p.fillColor != "" {
			if c, ok := resolveAndroidColorRGBA(p.fillColor, colors, 0); ok && c.A > 0 {
				effAlpha := (float64(c.A) / 255.0) * fillAlpha
				if effAlpha > 0 {
					fmt.Fprintf(&body, ` fill="%s"`, formatHexRGB(c))
					if effAlpha < 0.9999 {
						fmt.Fprintf(&body, ` fill-opacity="%.4f"`, effAlpha)
					}
				} else {
					body.WriteString(` fill="none"`)
				}
			} else {
				body.WriteString(` fill="none"`)
			}
		} else {
			body.WriteString(` fill="none"`)
		}

		if strings.EqualFold(p.fillType, "evenodd") {
			body.WriteString(` fill-rule="evenodd"`)
		} else if strings.EqualFold(p.fillType, "nonzero") {
			body.WriteString(` fill-rule="nonzero"`)
		}

		// Stroke.
		strokeAlpha := 1.0
		if p.hasStrokeAlpha {
			strokeAlpha = clampUnitFloat(p.strokeAlpha)
		}
		hasStroke := false
		if p.strokeGradID != "" {
			fmt.Fprintf(&body, ` stroke="url(#%s)"`, p.strokeGradID)
			if strokeAlpha < 1.0 {
				fmt.Fprintf(&body, ` stroke-opacity="%.4f"`, strokeAlpha)
			}
			hasStroke = true
		} else if p.strokeColor != "" {
			if c, ok := resolveAndroidColorRGBA(p.strokeColor, colors, 0); ok && c.A > 0 {
				effAlpha := (float64(c.A) / 255.0) * strokeAlpha
				if effAlpha > 0 {
					fmt.Fprintf(&body, ` stroke="%s"`, formatHexRGB(c))
					if effAlpha < 0.9999 {
						fmt.Fprintf(&body, ` stroke-opacity="%.4f"`, effAlpha)
					}
					hasStroke = true
				}
			}
		}
		if hasStroke {
			if sw := parseAndroidDimen(p.strokeWidth); sw > 0 {
				fmt.Fprintf(&body, ` stroke-width="%g"`, sw)
			}
			switch strings.ToLower(strings.TrimSpace(p.strokeLineCap)) {
			case "round", "butt", "square":
				fmt.Fprintf(&body, ` stroke-linecap="%s"`, strings.ToLower(strings.TrimSpace(p.strokeLineCap)))
			}
			switch strings.ToLower(strings.TrimSpace(p.strokeLineJoin)) {
			case "round", "miter", "bevel":
				fmt.Fprintf(&body, ` stroke-linejoin="%s"`, strings.ToLower(strings.TrimSpace(p.strokeLineJoin)))
			}
			if ml, err := strconv.ParseFloat(strings.TrimSpace(p.strokeMiterLimit), 64); err == nil && ml > 0 {
				fmt.Fprintf(&body, ` stroke-miterlimit="%g"`, ml)
			}
		}
		body.WriteString(`/>`)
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
			case "vector":
				foundRoot = true
				for _, attr := range t.Attr {
					switch strings.ToLower(attr.Name.Local) {
					case "viewportwidth":
						vw = parseAndroidDimen(attr.Value)
					case "viewportheight":
						vh = parseAndroidDimen(attr.Value)
					case "width":
						wFallback = parseAndroidDimen(attr.Value)
					case "height":
						hFallback = parseAndroidDimen(attr.Value)
					case "alpha":
						if a, err := strconv.ParseFloat(strings.TrimSpace(attr.Value), 64); err == nil {
							rootAlpha = clampUnitFloat(a)
						}
					}
				}
			case "clip-path":
				skipDepth = 1
			case "group":
				tf := buildAndroidGroupTransform(t.Attr)
				if tf != "" {
					fmt.Fprintf(&body, `<g transform="%s">`, tf)
				} else {
					body.WriteString(`<g>`)
				}
			case "path":
				p := &androidPathBuilder{}
				for _, attr := range t.Attr {
					switch strings.ToLower(attr.Name.Local) {
					case "pathdata":
						p.pathData = strings.TrimSpace(attr.Value)
					case "fillcolor":
						p.fillColor = strings.TrimSpace(attr.Value)
					case "fillalpha":
						if v, err := strconv.ParseFloat(strings.TrimSpace(attr.Value), 64); err == nil {
							p.fillAlpha = v
							p.hasFillAlpha = true
						}
					case "filltype":
						p.fillType = strings.TrimSpace(attr.Value)
					case "strokecolor":
						p.strokeColor = strings.TrimSpace(attr.Value)
					case "strokealpha":
						if v, err := strconv.ParseFloat(strings.TrimSpace(attr.Value), 64); err == nil {
							p.strokeAlpha = v
							p.hasStrokeAlpha = true
						}
					case "strokewidth":
						p.strokeWidth = strings.TrimSpace(attr.Value)
					case "strokelinecap":
						p.strokeLineCap = strings.TrimSpace(attr.Value)
					case "strokelinejoin":
						p.strokeLineJoin = strings.TrimSpace(attr.Value)
					case "strokemiterlimit":
						p.strokeMiterLimit = strings.TrimSpace(attr.Value)
					}
				}
				curPath = p
			case "attr":
				if curPath != nil {
					for _, attr := range t.Attr {
						if strings.EqualFold(attr.Name.Local, "name") {
							n := strings.ToLower(strings.TrimSpace(attr.Value))
							switch {
							case strings.HasSuffix(n, "fillcolor"):
								curAaptFor = "fill"
							case strings.HasSuffix(n, "strokecolor"):
								curAaptFor = "stroke"
							}
						}
					}
				}
			case "gradient":
				if curPath != nil && curAaptFor != "" {
					g := &androidGradientDef{
						id:       fmt.Sprintf("ag%d", len(grads)),
						gradType: "linear",
					}
					var startC, centerC, endC *color.NRGBA
					for _, attr := range t.Attr {
						switch strings.ToLower(attr.Name.Local) {
						case "type":
							g.gradType = strings.ToLower(strings.TrimSpace(attr.Value))
						case "startx":
							g.startX, _ = strconv.ParseFloat(strings.TrimSpace(attr.Value), 64)
						case "starty":
							g.startY, _ = strconv.ParseFloat(strings.TrimSpace(attr.Value), 64)
						case "endx":
							g.endX, _ = strconv.ParseFloat(strings.TrimSpace(attr.Value), 64)
						case "endy":
							g.endY, _ = strconv.ParseFloat(strings.TrimSpace(attr.Value), 64)
						case "centerx":
							g.centerX, _ = strconv.ParseFloat(strings.TrimSpace(attr.Value), 64)
						case "centery":
							g.centerY, _ = strconv.ParseFloat(strings.TrimSpace(attr.Value), 64)
						case "gradientradius":
							g.radius, _ = strconv.ParseFloat(strings.TrimSpace(attr.Value), 64)
						case "tilemode":
							g.tileMode = strings.ToLower(strings.TrimSpace(attr.Value))
						case "startcolor":
							if c, ok := resolveAndroidColorRGBA(attr.Value, colors, 0); ok {
								cc := c
								startC = &cc
							}
						case "centercolor":
							if c, ok := resolveAndroidColorRGBA(attr.Value, colors, 0); ok {
								cc := c
								centerC = &cc
							}
						case "endcolor":
							if c, ok := resolveAndroidColorRGBA(attr.Value, colors, 0); ok {
								cc := c
								endC = &cc
							}
						}
					}
					if startC != nil {
						g.stops = append(g.stops, androidGradStop{offset: 0, col: *startC})
					}
					if centerC != nil {
						g.stops = append(g.stops, androidGradStop{offset: 0.5, col: *centerC})
					}
					if endC != nil {
						g.stops = append(g.stops, androidGradStop{offset: 1, col: *endC})
					}
					curGrad = g
				}
			case "item":
				if curGrad != nil {
					var off float64
					var colVal string
					for _, attr := range t.Attr {
						switch strings.ToLower(attr.Name.Local) {
						case "offset":
							off, _ = strconv.ParseFloat(strings.TrimSpace(attr.Value), 64)
						case "color":
							colVal = strings.TrimSpace(attr.Value)
						}
					}
					if c, ok := resolveAndroidColorRGBA(colVal, colors, 0); ok {
						curGrad.stops = append(curGrad.stops, androidGradStop{
							offset: clampUnitFloat(off),
							col:    c,
						})
					}
				}
			}
		case xml.EndElement:
			if skipDepth > 0 {
				skipDepth--
				continue
			}
			local := strings.ToLower(t.Name.Local)
			switch local {
			case "group":
				body.WriteString(`</g>`)
			case "gradient":
				if curGrad != nil && len(curGrad.stops) > 0 && curPath != nil {
					grads = append(grads, *curGrad)
					if curAaptFor == "fill" {
						curPath.fillGradID = curGrad.id
					} else if curAaptFor == "stroke" {
						curPath.strokeGradID = curGrad.id
					}
				}
				curGrad = nil
			case "attr":
				curAaptFor = ""
			case "path":
				flushPath(curPath)
				curPath = nil
				curAaptFor = ""
				curGrad = nil
			}
		}
	}

	if !foundRoot || body.Len() == 0 {
		return nil, errors.New("android vector xml has no drawable paths")
	}
	if vw <= 0 || vh <= 0 {
		vw, vh = wFallback, hFallback
	}
	if vw <= 0 || vh <= 0 {
		vw, vh = 108, 108
	}
	if err := validateIconAspectRatio(vw, vh); err != nil {
		return nil, err
	}

	var out strings.Builder
	fmt.Fprintf(&out, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %g %g">`, vw, vh)
	if len(grads) > 0 {
		out.WriteString(`<defs>`)
		for _, g := range grads {
			spread := ""
			switch g.tileMode {
			case "mirror":
				spread = ` spreadMethod="reflect"`
			case "repeat":
				spread = ` spreadMethod="repeat"`
			}
			if g.gradType == "radial" {
				r := g.radius
				if r <= 0 {
					r = math.Max(vw, vh) / 2.0
				}
				fmt.Fprintf(&out, `<radialGradient id="%s" gradientUnits="userSpaceOnUse" cx="%g" cy="%g" r="%g"%s>`,
					g.id, g.centerX, g.centerY, r, spread)
				for _, st := range g.stops {
					writeSVGGradientStop(&out, st.offset, st.col)
				}
				out.WriteString(`</radialGradient>`)
			} else {
				fmt.Fprintf(&out, `<linearGradient id="%s" gradientUnits="userSpaceOnUse" x1="%g" y1="%g" x2="%g" y2="%g"%s>`,
					g.id, g.startX, g.startY, g.endX, g.endY, spread)
				for _, st := range g.stops {
					writeSVGGradientStop(&out, st.offset, st.col)
				}
				out.WriteString(`</linearGradient>`)
			}
		}
		out.WriteString(`</defs>`)
	}
	if rootAlpha < 0.9999 {
		fmt.Fprintf(&out, `<g opacity="%.4f">%s</g>`, rootAlpha, body.String())
	} else {
		out.WriteString(body.String())
	}
	out.WriteString(`</svg>`)
	return []byte(out.String()), nil
}

func buildAndroidGroupTransform(attrs []xml.Attr) string {
	var tx, ty, px, py, rot float64
	sx, sy := 1.0, 1.0
	hasAny := false
	for _, attr := range attrs {
		v, err := strconv.ParseFloat(strings.TrimSpace(attr.Value), 64)
		if err != nil {
			continue
		}
		switch strings.ToLower(attr.Name.Local) {
		case "translatex":
			tx = v
			hasAny = true
		case "translatey":
			ty = v
			hasAny = true
		case "pivotx":
			px = v
			hasAny = true
		case "pivoty":
			py = v
			hasAny = true
		case "rotation":
			rot = v
			hasAny = true
		case "scalex":
			sx = v
			hasAny = true
		case "scaley":
			sy = v
			hasAny = true
		}
	}
	if !hasAny {
		return ""
	}
	var parts []string
	if tx+px != 0 || ty+py != 0 {
		parts = append(parts, fmt.Sprintf("translate(%g %g)", tx+px, ty+py))
	}
	if rot != 0 {
		parts = append(parts, fmt.Sprintf("rotate(%g)", rot))
	}
	if sx != 1 || sy != 1 {
		parts = append(parts, fmt.Sprintf("scale(%g %g)", sx, sy))
	}
	if px != 0 || py != 0 {
		parts = append(parts, fmt.Sprintf("translate(%g %g)", -px, -py))
	}
	return strings.Join(parts, " ")
}

func writeSVGGradientStop(b *strings.Builder, offset float64, c color.NRGBA) {
	fmt.Fprintf(b, `<stop offset="%.4f" stop-color="%s" stop-opacity="%.4f"/>`,
		clampUnitFloat(offset), formatHexRGB(c), float64(c.A)/255.0)
}

func formatHexRGB(c color.NRGBA) string {
	return fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B)
}

func clampUnitFloat(v float64) float64 {
	if math.IsNaN(v) || v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func parseAndroidDimen(raw string) float64 {
	s := strings.TrimSpace(strings.ToLower(raw))
	for _, suffix := range []string{"dip", "dp", "px", "sp", "pt", "mm", "in"} {
		if strings.HasSuffix(s, suffix) {
			s = strings.TrimSpace(strings.TrimSuffix(s, suffix))
			break
		}
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

// resolveAndroidColorRGBA parses Android hex colors (#RGB, #ARGB, #RRGGBB, #AARRGGBB)
// as well as @color/<name> and @android:color/<builtin> references.
func resolveAndroidColorRGBA(raw string, colors map[string]string, depth int) (color.NRGBA, bool) {
	if depth > androidMaxColorResolveHops {
		return color.NRGBA{}, false
	}
	s := strings.TrimSpace(raw)
	if s == "" {
		return color.NRGBA{}, false
	}
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "@android:color/") {
		switch strings.TrimPrefix(lower, "@android:color/") {
		case "white":
			return color.NRGBA{R: 255, G: 255, B: 255, A: 255}, true
		case "black":
			return color.NRGBA{R: 0, G: 0, B: 0, A: 255}, true
		case "transparent":
			return color.NRGBA{A: 0}, true
		default:
			return color.NRGBA{}, false
		}
	}
	if strings.HasPrefix(lower, "@color/") {
		name := strings.TrimSpace(s[len("@color/"):])
		if val, ok := colors[name]; ok {
			return resolveAndroidColorRGBA(val, colors, depth+1)
		}
		return color.NRGBA{}, false
	}
	if !strings.HasPrefix(s, "#") {
		return color.NRGBA{}, false
	}
	hexStr := s[1:]
	switch len(hexStr) {
	case 3: // #RGB
		r, ok1 := parseHexNibble(hexStr[0])
		g, ok2 := parseHexNibble(hexStr[1])
		b, ok3 := parseHexNibble(hexStr[2])
		if !ok1 || !ok2 || !ok3 {
			return color.NRGBA{}, false
		}
		return color.NRGBA{R: r * 17, G: g * 17, B: b * 17, A: 255}, true
	case 4: // #ARGB
		a, ok0 := parseHexNibble(hexStr[0])
		r, ok1 := parseHexNibble(hexStr[1])
		g, ok2 := parseHexNibble(hexStr[2])
		b, ok3 := parseHexNibble(hexStr[3])
		if !ok0 || !ok1 || !ok2 || !ok3 {
			return color.NRGBA{}, false
		}
		return color.NRGBA{R: r * 17, G: g * 17, B: b * 17, A: a * 17}, true
	case 6: // #RRGGBB
		v, err := strconv.ParseUint(hexStr, 16, 32)
		if err != nil {
			return color.NRGBA{}, false
		}
		return color.NRGBA{
			R: uint8((v >> 16) & 0xFF),
			G: uint8((v >> 8) & 0xFF),
			B: uint8(v & 0xFF),
			A: 255,
		}, true
	case 8: // #AARRGGBB (Android order: Alpha FIRST)
		v, err := strconv.ParseUint(hexStr, 16, 32)
		if err != nil {
			return color.NRGBA{}, false
		}
		return color.NRGBA{
			A: uint8((v >> 24) & 0xFF),
			R: uint8((v >> 16) & 0xFF),
			G: uint8((v >> 8) & 0xFF),
			B: uint8(v & 0xFF),
		}, true
	default:
		return color.NRGBA{}, false
	}
}

func parseHexNibble(c byte) (uint8, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	default:
		return 0, false
	}
}

func makeSolidAndroidCanvas(size int, c color.NRGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: c}, image.Point{}, draw.Src)
	return img
}

func scaleImageToSquareCanvas(src image.Image, size int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	if sw <= 0 || sh <= 0 {
		return dst
	}
	maxDim := max(sw, sh)
	scale := float64(size) / float64(maxDim)
	dw := max(1, min(size, int(math.Round(float64(sw)*scale))))
	dh := max(1, min(size, int(math.Round(float64(sh)*scale))))
	offX := (size - dw) / 2
	offY := (size - dh) / 2
	xdraw.CatmullRom.Scale(dst, image.Rect(offX, offY, offX+dw, offY+dh), src, sb, xdraw.Src, nil)
	return dst
}

// -----------------------------------------------------------------------------
// Kotlin / Compose Desktop Gradle iconFile manifest parser
// -----------------------------------------------------------------------------

func (s *projectIconScanner) tryGradleComposeIconManifest(gradlePath string) (DiscoveredProjectIcon, bool) {
	raw, resolvedGradle, ok := readSafeManifestFile(s.evalRoot, gradlePath, projectIconMaxManifestBytes)
	if !ok {
		return DiscoveredProjectIcon{}, false
	}
	refs := extractGradleIconFilePaths(string(trimUTF8BOM(raw)))
	if len(refs) == 0 {
		return DiscoveredProjectIcon{}, false
	}
	baseDir := filepath.Dir(resolvedGradle)
	for _, ref := range refs {
		cleaned := cleanManifestAssetRef(ref)
		if cleaned == "" || !isSupportedIconExtension(filepath.Ext(cleaned)) {
			continue
		}
		if icon, found := s.tryFile(resolveManifestRelativePath(baseDir, cleaned)); found {
			return icon, true
		}
	}
	return DiscoveredProjectIcon{}, false
}

// extractGradleIconFilePaths extracts Compose Multiplatform desktop iconFile paths
// such as iconFile.set(project.file("src/desktopMain/resources/icon.png")).
func extractGradleIconFilePaths(doc string) []string {
	lines := strings.Split(strings.ReplaceAll(doc, "\r\n", "\n"), "\n")
	var pngRefs, otherRefs []string
	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "//") {
			continue
		}
		lower := strings.ToLower(line)
		idx := strings.Index(lower, "iconfile")
		if idx < 0 {
			continue
		}
		rest := line[idx+len("iconfile"):]
		for _, lit := range extractQuotedStringLiterals(rest) {
			ext := strings.ToLower(filepath.Ext(lit))
			if !isSupportedIconExtension(ext) {
				continue
			}
			if ext == ".png" || ext == ".svg" || ext == ".webp" {
				pngRefs = append(pngRefs, lit)
			} else {
				otherRefs = append(otherRefs, lit)
			}
		}
	}
	return append(pngRefs, otherRefs...)
}

func extractQuotedStringLiterals(s string) []string {
	var out []string
	i := 0
	for i < len(s) {
		if s[i] == '"' || s[i] == '\'' {
			q := s[i]
			i++
			start := i
			for i < len(s) && s[i] != q {
				if s[i] == '\\' && i+1 < len(s) {
					i += 2
					continue
				}
				i++
			}
			if i < len(s) && i > start {
				out = append(out, s[start:i])
			}
			i++
			continue
		}
		i++
	}
	return out
}
