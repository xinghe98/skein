// Command skein-icongen derives every platform app-icon asset from the single
// master illustration at design/logo/skein-master.png and mirrors the canonical
// mascot illustrations from design/mascot/*.png into desktop and mobile assets.
//
// The master is a square, full-bleed cel-shaded illustration (>= 1024 px).
// From it the tool writes:
//
//   - desktop: the packaged rounded squircle icon (1024), the pre-scaled
//     Windows/Linux rounded window icon (256), the pre-scaled rounded system
//     tray icon (64), and the macOS Dock variant (an ~824 px Big Sur squircle
//     on a transparent 1024 canvas);
//   - Android: adaptive-icon foregrounds (the illustration fills the 72 dp
//     visible viewport of the 108 dp layer), legacy square and round launcher
//     icons, and the adaptive background color sampled from the master's top
//     edge so the parallax margin blends in;
//   - mascot illustrations: byte-for-byte copies of design/mascot/*.png to
//     apps/desktop/internal/gui/mascot/<name>.png,
//     apps/mobile/shared/src/commonMain/composeResources/drawable/mascot_<name>.png,
//     and apps/mobile/iosApp/SkeinApp/Assets.xcassets/mascot_<stem>.imageset/
//     (with universal 1x Contents.json).
//
// Usage (from the repository root):
//
//	go run ./cmd/skein-icongen            # regenerate all assets
//	go run ./cmd/skein-icongen -root DIR  # read/write another checkout
//
// Resampling is Lanczos-3 in premultiplied linear-ish sRGB space using only the
// Go standard library. The Android status-bar glyph (ic_stat_skein.xml) is a
// hand-drawn monochrome vector and is not derived from the master.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"log"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	masterPath       = "design/logo/skein-master.png"
	androidRes       = "apps/mobile/androidApp/src/main/res"
	mascotSrcDir     = "design/mascot"
	desktopMascotDir = "apps/desktop/internal/gui/mascot"
	mobileMascotDir  = "apps/mobile/shared/src/commonMain/composeResources/drawable"
	iosAssetsDir     = "apps/mobile/iosApp/SkeinApp/Assets.xcassets"

	macBodyFrac      = 824.0 / 1024.0 // Big Sur icon grid body
	adaptiveViewport = 72.0 / 108.0   // visible part of an adaptive-icon layer
	squircleExponent = 5.0
	maskSupersample  = 4
)

type maskKind int

const (
	maskNone maskKind = iota
	maskCircle
	maskSquircle
)

// iconSpec describes one derived raster: the master is resampled to
// bodyFrac*size, clipped by mask and centered on a transparent canvas.
type iconSpec struct {
	size     int
	bodyFrac float64
	mask     maskKind
}

type asset struct {
	path string
	spec iconSpec
}

var androidDensities = []struct {
	name string
	mul  float64
}{
	{"mdpi", 1}, {"hdpi", 1.5}, {"xhdpi", 2}, {"xxhdpi", 3}, {"xxxhdpi", 4},
}

func assets() []asset {
	out := []asset{
		{"apps/desktop/resources/icon.png", iconSpec{1024, 1, maskSquircle}},
		{"apps/desktop/resources/icon-256.png", iconSpec{256, 1, maskSquircle}},
		{"apps/desktop/resources/icon-tray.png", iconSpec{64, 1, maskSquircle}},
		{"apps/desktop/resources/icon-macos.png", iconSpec{1024, macBodyFrac, maskSquircle}},
	}
	for _, d := range androidDensities {
		fg := int(math.Round(108 * d.mul))
		legacy := int(math.Round(48 * d.mul))
		out = append(out,
			asset{fmt.Sprintf("%s/drawable-%s/ic_launcher_foreground.png", androidRes, d.name),
				iconSpec{fg, adaptiveViewport, maskNone}},
			asset{fmt.Sprintf("%s/mipmap-%s/ic_launcher.png", androidRes, d.name),
				iconSpec{legacy, 1, maskNone}},
			asset{fmt.Sprintf("%s/mipmap-%s/ic_launcher_round.png", androidRes, d.name),
				iconSpec{legacy, 1, maskCircle}},
		)
	}
	return out
}

func main() {
	root := flag.String("root", ".", "repository root")
	flag.Parse()

	master, err := loadMaster(filepath.Join(*root, filepath.FromSlash(masterPath)))
	if err != nil {
		log.Fatal(err)
	}
	for _, a := range assets() {
		var buf bytes.Buffer
		if err := png.Encode(&buf, derive(master, a.spec)); err != nil {
			log.Fatalf("encode %s: %v", a.path, err)
		}
		writeFile(*root, a.path, buf.Bytes())
	}
	writeFile(*root, androidRes+"/drawable/ic_launcher_background.xml",
		[]byte(androidBackgroundXML(edgeColor(master))))
	if err := syncMascots(*root); err != nil {
		log.Fatal(err)
	}
}

type mascotCopy struct {
	src string
	dst string
}

// mascotNames discovers and validates canonical PNG filenames in design/mascot.
func mascotNames(root string) ([]string, error) {
	srcDir := filepath.Join(root, filepath.FromSlash(mascotSrcDir))
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return nil, fmt.Errorf("read mascot source dir %s: %w", mascotSrcDir, err)
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".png") {
			continue
		}
		stem := strings.TrimSuffix(name, ".png")
		if !isValidResourceStem(stem) {
			return nil, fmt.Errorf("invalid mascot filename %q: stem must match [a-z0-9_]+", name)
		}
		names = append(names, name)
	}
	sort.Strings(names)
	if len(names) == 0 {
		return nil, fmt.Errorf("no PNG files found in %s", mascotSrcDir)
	}
	return names, nil
}

func iosMascotImagesetDir(stem string) string {
	return iosAssetsDir + "/mascot_" + stem + ".imageset"
}

func iosMascotContentsJSON(filename string) string {
	return fmt.Sprintf(`{
  "images" : [
    {
      "filename" : "%s",
      "idiom" : "universal"
    }
  ],
  "info" : {
    "author" : "xcode",
    "version" : 1
  }
}
`, filename)
}

// mascotCopies discovers canonical PNGs in design/mascot and returns every
// byte-for-byte desktop/mobile/iOS destination path relative to root.
func mascotCopies(root string) ([]mascotCopy, error) {
	names, err := mascotNames(root)
	if err != nil {
		return nil, err
	}
	out := make([]mascotCopy, 0, len(names)*3)
	for _, name := range names {
		stem := strings.TrimSuffix(name, ".png")
		srcRel := mascotSrcDir + "/" + name
		iosFilename := "mascot_" + name
		out = append(out,
			mascotCopy{
				src: srcRel,
				dst: desktopMascotDir + "/" + name,
			},
			mascotCopy{
				src: srcRel,
				dst: mobileMascotDir + "/mascot_" + name,
			},
			mascotCopy{
				src: srcRel,
				dst: iosMascotImagesetDir(stem) + "/" + iosFilename,
			},
		)
	}
	return out, nil
}

func isValidResourceStem(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' {
			continue
		}
		return false
	}
	return true
}

func syncMascots(root string) error {
	names, err := mascotNames(root)
	if err != nil {
		return err
	}
	copies, err := mascotCopies(root)
	if err != nil {
		return err
	}
	cache := make(map[string][]byte)
	for _, c := range copies {
		data, ok := cache[c.src]
		if !ok {
			data, err = os.ReadFile(filepath.Join(root, filepath.FromSlash(c.src)))
			if err != nil {
				return fmt.Errorf("read %s: %w", c.src, err)
			}
			cache[c.src] = data
		}
		writeFile(root, c.dst, data)
	}
	for _, name := range names {
		stem := strings.TrimSuffix(name, ".png")
		filename := "mascot_" + name
		writeFile(root, iosMascotImagesetDir(stem)+"/Contents.json", []byte(iosMascotContentsJSON(filename)))
	}
	return nil
}

func loadMaster(path string) (*image.NRGBA, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open master: %w", err)
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("decode master: %w", err)
	}
	b := img.Bounds()
	if b.Dx() != b.Dy() || b.Dx() < 1024 {
		return nil, fmt.Errorf("master must be square and >= 1024 px, got %dx%d", b.Dx(), b.Dy())
	}
	n := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(n, n.Bounds(), img, b.Min, draw.Src)
	return n, nil
}

func writeFile(root, rel string, data []byte) {
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		log.Fatalf("mkdir %s: %v", rel, err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		log.Fatalf("write %s: %v", rel, err)
	}
	fmt.Println("wrote", rel)
}

// derive resamples, masks and places the master for one asset.
func derive(master *image.NRGBA, s iconSpec) *image.NRGBA {
	body := int(math.Round(float64(s.size) * s.bodyFrac))
	scaled := resize(master, body)
	if s.mask != maskNone {
		applyMask(scaled, s.mask)
	}
	if body == s.size {
		return scaled
	}
	out := image.NewNRGBA(image.Rect(0, 0, s.size, s.size))
	o := (s.size - body) / 2
	draw.Draw(out, image.Rect(o, o, o+body, o+body), scaled, image.Point{}, draw.Src)
	return out
}

// ---------------------------------------------------------------------------
// Lanczos-3 resampling (separable, premultiplied alpha).

func lanczos(x float64) float64 {
	const a = 3
	if x == 0 {
		return 1
	}
	if x <= -a || x >= a {
		return 0
	}
	px := math.Pi * x
	return a * math.Sin(px) * math.Sin(px/a) / (px * px)
}

type tap struct {
	idx []int
	w   []float64
}

// taps precomputes, for each destination sample, the source indices and
// normalized weights along one axis.
func taps(src, dst int) []tap {
	scale := float64(src) / float64(dst)
	support := 3.0
	filterScale := 1.0
	if scale > 1 {
		support *= scale
		filterScale = scale
	}
	out := make([]tap, dst)
	for i := range out {
		center := (float64(i)+0.5)*scale - 0.5
		lo := int(math.Floor(center - support))
		hi := int(math.Ceil(center + support))
		var t tap
		sum := 0.0
		for j := lo; j <= hi; j++ {
			w := lanczos((float64(j) - center) / filterScale)
			if w == 0 {
				continue
			}
			k := min(max(j, 0), src-1)
			t.idx = append(t.idx, k)
			t.w = append(t.w, w)
			sum += w
		}
		for k := range t.w {
			t.w[k] /= sum
		}
		out[i] = t
	}
	return out
}

func resize(src *image.NRGBA, size int) *image.NRGBA {
	sw := src.Bounds().Dx()
	if sw == size {
		out := image.NewNRGBA(src.Bounds())
		copy(out.Pix, src.Pix)
		return out
	}
	// Premultiplied float source.
	in := make([]float64, sw*sw*4)
	for i := 0; i < sw*sw; i++ {
		a := float64(src.Pix[i*4+3]) / 255
		in[i*4+0] = float64(src.Pix[i*4+0]) / 255 * a
		in[i*4+1] = float64(src.Pix[i*4+1]) / 255 * a
		in[i*4+2] = float64(src.Pix[i*4+2]) / 255 * a
		in[i*4+3] = a
	}
	tx := taps(sw, size)
	// Horizontal pass: sw rows x size cols.
	mid := make([]float64, sw*size*4)
	for y := 0; y < sw; y++ {
		for x, t := range tx {
			var acc [4]float64
			for k, sx := range t.idx {
				p := in[(y*sw+sx)*4:]
				w := t.w[k]
				acc[0] += p[0] * w
				acc[1] += p[1] * w
				acc[2] += p[2] * w
				acc[3] += p[3] * w
			}
			copy(mid[(y*size+x)*4:], acc[:])
		}
	}
	// Vertical pass.
	out := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y, t := range tx {
		for x := 0; x < size; x++ {
			var acc [4]float64
			for k, sy := range t.idx {
				p := mid[(sy*size+x)*4:]
				w := t.w[k]
				acc[0] += p[0] * w
				acc[1] += p[1] * w
				acc[2] += p[2] * w
				acc[3] += p[3] * w
			}
			out.SetNRGBA(x, y, toNRGBA(acc))
		}
	}
	return out
}

func toNRGBA(p [4]float64) color.NRGBA {
	a := clamp01(p[3])
	if a <= 0 {
		return color.NRGBA{}
	}
	return color.NRGBA{to8(p[0] / a), to8(p[1] / a), to8(p[2] / a), to8(a)}
}

// ---------------------------------------------------------------------------
// Masks.

func insideMask(m maskKind, u, v float64) bool {
	if m == maskCircle {
		return u*u+v*v <= 1
	}
	return math.Pow(u, squircleExponent)+math.Pow(v, squircleExponent) <= 1
}

// applyMask clips img to a circle or an Apple-style superellipse with
// supersampled edge coverage.
func applyMask(img *image.NRGBA, m maskKind) {
	w := img.Bounds().Dx()
	half := float64(w) / 2
	const ss = maskSupersample
	for y := 0; y < w; y++ {
		for x := 0; x < w; x++ {
			n := 0
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					px := float64(x) + (float64(sx)+0.5)/ss
					py := float64(y) + (float64(sy)+0.5)/ss
					if insideMask(m, math.Abs(px-half)/half, math.Abs(py-half)/half) {
						n++
					}
				}
			}
			if n == ss*ss {
				continue
			}
			i := img.PixOffset(x, y)
			img.Pix[i+3] = uint8(math.Round(float64(img.Pix[i+3]) * float64(n) / (ss * ss)))
		}
	}
}

// ---------------------------------------------------------------------------
// Adaptive background.

// edgeColor is the per-channel median of the master's top edge band, which is
// flat background in the illustration.
func edgeColor(img *image.NRGBA) color.NRGBA {
	w := img.Bounds().Dx()
	band := max(w/64, 1)
	var ch [3][]int
	for y := 0; y < band; y++ {
		for x := 0; x < w; x++ {
			c := img.NRGBAAt(x, y)
			ch[0] = append(ch[0], int(c.R))
			ch[1] = append(ch[1], int(c.G))
			ch[2] = append(ch[2], int(c.B))
		}
	}
	med := func(v []int) uint8 { sort.Ints(v); return uint8(v[len(v)/2]) }
	return color.NRGBA{med(ch[0]), med(ch[1]), med(ch[2]), 255}
}

func androidBackgroundXML(c color.NRGBA) string {
	return fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<!-- Generated by cmd/skein-icongen from design/logo/skein-master.png. Do not edit by hand. -->
<vector xmlns:android="http://schemas.android.com/apk/res/android"
    android:width="108dp"
    android:height="108dp"
    android:viewportWidth="108"
    android:viewportHeight="108">
    <path
        android:fillColor="#%02X%02X%02X"
        android:pathData="M0,0h108v108h-108z" />
</vector>
`, c.R, c.G, c.B)
}

// ---------------------------------------------------------------------------
// Helpers.

func clamp01(v float64) float64 { return math.Max(0, math.Min(1, v)) }

func to8(v float64) uint8 { return uint8(math.Round(clamp01(v) * 255)) }
