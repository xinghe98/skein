package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"image"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	defaultProjectIconProbeTimeout     = 5 * time.Second
	defaultProjectIconNegativeCooldown = 10 * time.Minute

	projectIconMaxManifestBytes = 256 << 10 // 256 KiB cap for JSON/HTML manifests
	projectIconMaxShallowDirs   = 12
	projectIconMaxIOSWalkDepth  = 4
	projectIconMaxIOSWalkDirs   = 64
)

var projectIconSkipDirs = map[string]struct{}{
	".git":         {},
	"node_modules": {},
	"vendor":       {},
	"dist":         {},
	"build":        {},
	"out":          {},
	"target":       {},
	".next":        {},
	".nuxt":        {},
	".svelte-kit":  {},
	".venv":        {},
	"venv":         {},
	"__pycache__":  {},
	".gradle":      {},
	"pods":         {},
	"deriveddata":  {},
	"testdata":     {},
	"fixtures":     {},
	"screenshots":  {},
}

func isProjectIconSkipDir(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" {
		return true
	}
	_, skip := projectIconSkipDirs[lower]
	return skip
}

// DiscoveredProjectIcon holds a successfully discovered and normalized 64x64 project logo.
type DiscoveredProjectIcon struct {
	IconPNGBase64     string
	IconHash          string
	IconSource        string
	IconSourceMtimeMs int64
}

// DiscoverProjectIcon inspects repoRoot using bounded manifest parsing (Tier 1) and
// well-known convention checks (Tier 2), returning the first valid normalized 64x64 PNG icon.
func DiscoverProjectIcon(repoRoot string) (DiscoveredProjectIcon, bool) {
	evalRoot, ok := resolveProjectIconRoot(repoRoot)
	if !ok {
		return DiscoveredProjectIcon{}, false
	}
	scanner := &projectIconScanner{
		evalRoot: evalRoot,
		seen:     make(map[string]struct{}, 32),
	}
	if icon, found := scanner.discoverTier1(); found {
		return icon, true
	}
	return scanner.discoverTier2()
}

type projectIconScanner struct {
	evalRoot string
	seen     map[string]struct{}
}

func (s *projectIconScanner) tryFile(absPath string) (DiscoveredProjectIcon, bool) {
	resolved, relSlash, mtimeMs, ok := resolveSafeIconCandidate(s.evalRoot, absPath)
	if !ok {
		return DiscoveredProjectIcon{}, false
	}
	key := normalizeComparePath(resolved)
	if _, already := s.seen[key]; already {
		return DiscoveredProjectIcon{}, false
	}
	s.seen[key] = struct{}{}

	b64, hash, err := decodeAndNormalizeProjectIconFile(resolved)
	if err != nil {
		return DiscoveredProjectIcon{}, false
	}
	return DiscoveredProjectIcon{
		IconPNGBase64:     b64,
		IconHash:          hash,
		IconSource:        relSlash,
		IconSourceMtimeMs: mtimeMs,
	}, true
}

func (s *projectIconScanner) tryRel(rel string) (DiscoveredProjectIcon, bool) {
	return s.tryFile(filepath.Join(s.evalRoot, filepath.FromSlash(rel)))
}

func (s *projectIconScanner) tryRelStemExts(stem string, exts ...string) (DiscoveredProjectIcon, bool) {
	for _, ext := range exts {
		if icon, ok := s.tryRel(stem + "." + ext); ok {
			return icon, true
		}
	}
	return DiscoveredProjectIcon{}, false
}

// -----------------------------------------------------------------------------
// Tier 1: Explicit Manifests & Config Declarations
// -----------------------------------------------------------------------------

func (s *projectIconScanner) discoverTier1() (DiscoveredProjectIcon, bool) {
	// 1. Explicit Skein override: .skein/icon.* and .skein/logo.*
	if icon, ok := s.tryRelStemExts(".skein/icon", "png", "svg", "webp", "ico", "jpg", "jpeg"); ok {
		return icon, true
	}
	if icon, ok := s.tryRelStemExts(".skein/logo", "png", "svg", "webp", "ico", "jpg", "jpeg"); ok {
		return icon, true
	}

	appSubdirs := listShallowSubdirs(s.evalRoot, "apps", projectIconMaxShallowDirs)

	// 2. mygo.json and shallow apps/*/mygo.json
	if icon, ok := s.tryMyGoManifest(filepath.Join(s.evalRoot, "mygo.json")); ok {
		return icon, true
	}
	for _, sub := range appSubdirs {
		if icon, ok := s.tryMyGoManifest(filepath.Join(s.evalRoot, "apps", sub, "mygo.json")); ok {
			return icon, true
		}
	}

	// 3. tauri.conf.json, src-tauri/tauri.conf.json, apps/*/src-tauri/tauri.conf.json
	tauriManifests := []string{
		filepath.Join(s.evalRoot, "tauri.conf.json"),
		filepath.Join(s.evalRoot, "src-tauri", "tauri.conf.json"),
	}
	for _, sub := range appSubdirs {
		tauriManifests = append(tauriManifests, filepath.Join(s.evalRoot, "apps", sub, "src-tauri", "tauri.conf.json"))
	}
	for _, mf := range tauriManifests {
		if icon, ok := s.tryTauriManifest(mf); ok {
			return icon, true
		}
	}

	// 4. wails.json -> build/appicon.png relative to wails.json
	wailsManifests := []string{filepath.Join(s.evalRoot, "wails.json")}
	for _, sub := range appSubdirs {
		wailsManifests = append(wailsManifests, filepath.Join(s.evalRoot, "apps", sub, "wails.json"))
	}
	for _, mf := range wailsManifests {
		if resolved, _, _, ok := resolveSafeIconCandidate(s.evalRoot, mf); ok {
			if icon, found := s.tryFile(filepath.Join(filepath.Dir(resolved), "build", "appicon.png")); found {
				return icon, true
			}
		}
	}

	// 5. app.json, app.config.json -> icon or expo.icon
	for _, name := range []string{"app.json", "app.config.json"} {
		if icon, ok := s.tryAppConfigManifest(filepath.Join(s.evalRoot, name)); ok {
			return icon, true
		}
	}

	// 6. package.json -> icon or build.icon (when pointing to an image file)
	if icon, ok := s.tryPackageJSONManifest(filepath.Join(s.evalRoot, "package.json")); ok {
		return icon, true
	}

	// 7. .NET project manifests (*.csproj, *.fsproj, *.vbproj at root, src/*, apps/*)
	if icon, ok := s.tryDotNetProjectManifests(appSubdirs); ok {
		return icon, true
	}

	// 8. Flutter pubspec.yaml / flutter_launcher_icons.yaml
	if icon, ok := s.tryFlutterManifest(filepath.Join(s.evalRoot, "flutter_launcher_icons.yaml")); ok {
		return icon, true
	}
	if icon, ok := s.tryFlutterManifest(filepath.Join(s.evalRoot, "pubspec.yaml")); ok {
		return icon, true
	}

	// 9. Web & Browser Extension manifests (supports both Web App Manifest array and MV2/MV3 object map)
	webManifests := []string{
		"public/manifest.webmanifest",
		"public/site.webmanifest",
		"public/manifest.json",
		"manifest.webmanifest",
		"manifest.json",
		"static/manifest.json",
		"app/manifest.json",
		"web/manifest.json",
		"frontend/public/manifest.webmanifest",
		"frontend/public/manifest.json",
		"web/public/manifest.webmanifest",
		"web/public/manifest.json",
		"client/public/manifest.webmanifest",
		"client/public/manifest.json",
	}
	for _, rel := range webManifests {
		if icon, ok := s.tryWebManifest(filepath.Join(s.evalRoot, filepath.FromSlash(rel))); ok {
			return icon, true
		}
	}

	// 10. HTML icon links
	htmlFiles := []string{
		"index.html",
		"public/index.html",
		"src/index.html",
		"app/index.html",
		"web/index.html",
		"frontend/index.html",
		"frontend/public/index.html",
		"client/index.html",
		"client/public/index.html",
	}
	for _, rel := range htmlFiles {
		if icon, ok := s.tryHTMLIconLinks(filepath.Join(s.evalRoot, filepath.FromSlash(rel))); ok {
			return icon, true
		}
	}

	return DiscoveredProjectIcon{}, false
}

func (s *projectIconScanner) tryMyGoManifest(manifestPath string) (DiscoveredProjectIcon, bool) {
	raw, resolvedManifest, ok := readSafeManifestFile(s.evalRoot, manifestPath, projectIconMaxManifestBytes)
	if !ok {
		return DiscoveredProjectIcon{}, false
	}
	var cfg struct {
		Icon string `json:"icon"`
	}
	if err := json.Unmarshal(trimUTF8BOM(raw), &cfg); err != nil {
		return DiscoveredProjectIcon{}, false
	}
	iconRef := cleanManifestAssetRef(cfg.Icon)
	if iconRef == "" {
		return DiscoveredProjectIcon{}, false
	}
	return s.tryFile(resolveManifestRelativePath(filepath.Dir(resolvedManifest), iconRef))
}

type tauriIconCandidate struct {
	absPath string
	rank    int
	dist    int
	order   int
}

func (s *projectIconScanner) tryTauriManifest(manifestPath string) (DiscoveredProjectIcon, bool) {
	raw, resolvedManifest, ok := readSafeManifestFile(s.evalRoot, manifestPath, projectIconMaxManifestBytes)
	if !ok {
		return DiscoveredProjectIcon{}, false
	}
	var cfg struct {
		Bundle struct {
			Icon json.RawMessage `json:"icon"`
		} `json:"bundle"`
		Tauri struct {
			Bundle struct {
				Icon json.RawMessage `json:"icon"`
			} `json:"bundle"`
		} `json:"tauri"`
	}
	if err := json.Unmarshal(trimUTF8BOM(raw), &cfg); err != nil {
		return DiscoveredProjectIcon{}, false
	}

	refs := parseStringOrStringSlice(cfg.Bundle.Icon)
	if len(refs) == 0 {
		refs = parseStringOrStringSlice(cfg.Tauri.Bundle.Icon)
	}
	if len(refs) == 0 {
		return DiscoveredProjectIcon{}, false
	}

	baseDir := filepath.Dir(resolvedManifest)
	candidates := make([]tauriIconCandidate, 0, len(refs))
	for i, ref := range refs {
		cleaned := cleanManifestAssetRef(ref)
		if cleaned == "" {
			continue
		}
		absPath := resolveManifestRelativePath(baseDir, cleaned)
		resolved, _, _, valid := resolveSafeIconCandidate(s.evalRoot, absPath)
		if !valid {
			continue
		}
		ext := strings.ToLower(filepath.Ext(resolved))
		rank, dist := rankTauriCandidate(resolved, ext)
		candidates = append(candidates, tauriIconCandidate{
			absPath: resolved,
			rank:    rank,
			dist:    dist,
			order:   i,
		})
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].rank != candidates[j].rank {
			return candidates[i].rank < candidates[j].rank
		}
		if candidates[i].dist != candidates[j].dist {
			return candidates[i].dist < candidates[j].dist
		}
		return candidates[i].order < candidates[j].order
	})

	for _, c := range candidates {
		if icon, found := s.tryFile(c.absPath); found {
			return icon, true
		}
	}
	return DiscoveredProjectIcon{}, false
}

func rankTauriCandidate(resolvedPath, ext string) (rank int, dist int) {
	switch ext {
	case ".png":
		dim := fastImageMaxDim(resolvedPath)
		if dim >= projectIconTargetSize {
			// PNG >= 64px wins; prefer 64..256 closest to 128, then larger.
			if dim <= 256 {
				return 0, absInt(dim - 128)
			}
			return 0, 256 + dim
		}
		// Small PNG (< 64px) or unreadable header falls behind SVG.
		return 2, projectIconTargetSize - dim
	case ".svg":
		return 1, 0
	case ".webp", ".jpg", ".jpeg", ".gif", ".bmp", ".tif", ".tiff":
		return 2, 0
	case ".ico":
		return 3, 0
	case ".icns":
		return 4, 0
	default:
		return 5, 0
	}
}

func (s *projectIconScanner) tryAppConfigManifest(manifestPath string) (DiscoveredProjectIcon, bool) {
	raw, resolvedManifest, ok := readSafeManifestFile(s.evalRoot, manifestPath, projectIconMaxManifestBytes)
	if !ok {
		return DiscoveredProjectIcon{}, false
	}
	var cfg struct {
		Icon string `json:"icon"`
		Expo struct {
			Icon string `json:"icon"`
		} `json:"expo"`
	}
	if err := json.Unmarshal(trimUTF8BOM(raw), &cfg); err != nil {
		return DiscoveredProjectIcon{}, false
	}
	baseDir := filepath.Dir(resolvedManifest)
	for _, ref := range []string{cfg.Icon, cfg.Expo.Icon} {
		cleaned := cleanManifestAssetRef(ref)
		if cleaned == "" {
			continue
		}
		if icon, found := s.tryFile(resolveManifestRelativePath(baseDir, cleaned)); found {
			return icon, true
		}
	}
	return DiscoveredProjectIcon{}, false
}

func (s *projectIconScanner) tryPackageJSONManifest(manifestPath string) (DiscoveredProjectIcon, bool) {
	raw, resolvedManifest, ok := readSafeManifestFile(s.evalRoot, manifestPath, projectIconMaxManifestBytes)
	if !ok {
		return DiscoveredProjectIcon{}, false
	}
	var cfg struct {
		Icon  string          `json:"icon"`
		Build json.RawMessage `json:"build"`
	}
	if err := json.Unmarshal(trimUTF8BOM(raw), &cfg); err != nil {
		return DiscoveredProjectIcon{}, false
	}

	var refs []string
	if cleaned := cleanManifestAssetRef(cfg.Icon); cleaned != "" {
		refs = append(refs, cleaned)
	}
	if len(bytes.TrimSpace(cfg.Build)) > 0 {
		var buildCfg struct {
			Icon string `json:"icon"`
		}
		if json.Unmarshal(cfg.Build, &buildCfg) == nil {
			if cleaned := cleanManifestAssetRef(buildCfg.Icon); cleaned != "" {
				refs = append(refs, cleaned)
			}
		}
	}

	baseDir := filepath.Dir(resolvedManifest)
	for _, ref := range refs {
		if !isSupportedIconExtension(filepath.Ext(ref)) {
			continue
		}
		if icon, found := s.tryFile(resolveManifestRelativePath(baseDir, ref)); found {
			return icon, true
		}
	}
	return DiscoveredProjectIcon{}, false
}

type rankedWebIcon struct {
	src        string
	monochrome bool
	band       int
	dist       int
	extRank    int
	order      int
}

func (s *projectIconScanner) tryWebManifest(manifestPath string) (DiscoveredProjectIcon, bool) {
	raw, resolvedManifest, ok := readSafeManifestFile(s.evalRoot, manifestPath, projectIconMaxManifestBytes)
	if !ok {
		return DiscoveredProjectIcon{}, false
	}
	var mf struct {
		Icons json.RawMessage `json:"icons"`
	}
	if err := json.Unmarshal(trimUTF8BOM(raw), &mf); err != nil {
		return DiscoveredProjectIcon{}, false
	}
	trimmedIcons := bytes.TrimSpace(mf.Icons)
	if len(trimmedIcons) == 0 || bytes.Equal(trimmedIcons, []byte("null")) {
		return DiscoveredProjectIcon{}, false
	}

	var ranked []rankedWebIcon
	switch trimmedIcons[0] {
	case '[':
		var list []struct {
			Src     string `json:"src"`
			Sizes   string `json:"sizes"`
			Type    string `json:"type"`
			Purpose string `json:"purpose"`
		}
		if err := json.Unmarshal(trimmedIcons, &list); err != nil || len(list) == 0 {
			return DiscoveredProjectIcon{}, false
		}
		ranked = make([]rankedWebIcon, 0, len(list))
		for i, item := range list {
			src := cleanManifestAssetRef(item.Src)
			if src == "" {
				continue
			}
			monochrome := strings.Contains(strings.ToLower(item.Purpose), "monochrome")
			size, isAny := parseBestIconSize(item.Sizes)
			ext := strings.ToLower(filepath.Ext(src))
			isSVG := ext == ".svg" || strings.EqualFold(strings.TrimSpace(item.Type), "image/svg+xml")
			band, dist := rankWebIconSizeBand(size, isAny || isSVG)
			ranked = append(ranked, rankedWebIcon{
				src:        src,
				monochrome: monochrome,
				band:       band,
				dist:       dist,
				extRank:    webIconExtRank(ext, item.Type),
				order:      i,
			})
		}
	case '{':
		// Browser extension MV2/MV3 manifest: {"icons": {"16": "icon16.png", "128": "icon128.png"}}
		var iconMap map[string]string
		if err := json.Unmarshal(trimmedIcons, &iconMap); err != nil || len(iconMap) == 0 {
			return DiscoveredProjectIcon{}, false
		}
		keys := make([]string, 0, len(iconMap))
		for k := range iconMap {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		ranked = make([]rankedWebIcon, 0, len(keys))
		for i, k := range keys {
			src := cleanManifestAssetRef(iconMap[k])
			if src == "" {
				continue
			}
			size, _ := strconv.Atoi(strings.TrimSpace(k))
			ext := strings.ToLower(filepath.Ext(src))
			band, dist := rankWebIconSizeBand(size, ext == ".svg")
			ranked = append(ranked, rankedWebIcon{
				src:     src,
				band:    band,
				dist:    dist,
				extRank: webIconExtRank(ext, ""),
				order:   i,
			})
		}
	default:
		return DiscoveredProjectIcon{}, false
	}

	if len(ranked) == 0 {
		return DiscoveredProjectIcon{}, false
	}

	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].monochrome != ranked[j].monochrome {
			return !ranked[i].monochrome
		}
		if ranked[i].band != ranked[j].band {
			return ranked[i].band < ranked[j].band
		}
		if ranked[i].dist != ranked[j].dist {
			return ranked[i].dist < ranked[j].dist
		}
		if ranked[i].extRank != ranked[j].extRank {
			return ranked[i].extRank < ranked[j].extRank
		}
		return ranked[i].order < ranked[j].order
	})

	manifestDir := filepath.Dir(resolvedManifest)
	for _, item := range ranked {
		for _, candidatePath := range resolveWebAssetPaths(s.evalRoot, manifestDir, item.src) {
			if icon, found := s.tryFile(candidatePath); found {
				return icon, true
			}
		}
	}
	return DiscoveredProjectIcon{}, false
}

func rankWebIconSizeBand(size int, isScalable bool) (band, dist int) {
	switch {
	case size >= 64 && size <= 256:
		return 0, absInt(size - 128)
	case isScalable:
		return 1, 0
	case size > 256:
		return 2, size - 256
	case size == 0:
		return 3, 0
	default: // 0 < size < 64
		return 4, 64 - size
	}
}

type dotNetProjectCandidate struct {
	absPath string
	rank    int
	order   int
}

func (s *projectIconScanner) tryDotNetProjectManifests(appSubdirs []string) (DiscoveredProjectIcon, bool) {
	dirs := []string{s.evalRoot}
	for _, sub := range listShallowSubdirs(s.evalRoot, "src", projectIconMaxShallowDirs) {
		dirs = append(dirs, filepath.Join(s.evalRoot, "src", sub))
	}
	for _, sub := range appSubdirs {
		dirs = append(dirs, filepath.Join(s.evalRoot, "apps", sub))
	}

	var projFiles []string
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		var local []string
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			name := entry.Name()
			ext := strings.ToLower(filepath.Ext(name))
			if ext != ".csproj" && ext != ".fsproj" && ext != ".vbproj" {
				continue
			}
			lower := strings.ToLower(name)
			if strings.Contains(lower, ".test") || strings.Contains(lower, "tests.") {
				continue
			}
			local = append(local, filepath.Join(dir, name))
		}
		sort.Strings(local)
		projFiles = append(projFiles, local...)
	}
	if len(projFiles) == 0 {
		return DiscoveredProjectIcon{}, false
	}

	var ranked []dotNetProjectCandidate
	order := 0
	for _, projPath := range projFiles {
		raw, resolvedProj, ok := readSafeManifestFile(s.evalRoot, projPath, projectIconMaxManifestBytes)
		if !ok {
			continue
		}
		isUIApp, refs := parseDotNetProjectIcons(trimUTF8BOM(raw))
		if len(refs) == 0 {
			continue
		}
		baseDir := filepath.Dir(resolvedProj)
		appBoost := 0
		if !isUIApp {
			appBoost = 10
		}
		for _, r := range refs {
			cleaned := cleanManifestAssetRef(r.ref)
			if cleaned == "" {
				continue
			}
			absPath := resolveManifestRelativePath(baseDir, cleaned)
			ranked = append(ranked, dotNetProjectCandidate{
				absPath: absPath,
				rank:    appBoost + r.rank,
				order:   order,
			})
			order++
		}
	}

	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].rank != ranked[j].rank {
			return ranked[i].rank < ranked[j].rank
		}
		return ranked[i].order < ranked[j].order
	})

	for _, c := range ranked {
		if icon, found := s.tryFile(c.absPath); found {
			return icon, true
		}
	}
	return DiscoveredProjectIcon{}, false
}

type dotNetIconRef struct {
	ref  string
	rank int
}

func parseDotNetProjectIcons(raw []byte) (isUIApp bool, refs []dotNetIconRef) {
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
		tag := strings.ToLower(strings.TrimSpace(se.Name.Local))
		switch tag {
		case "outputtype":
			var val string
			if dec.DecodeElement(&val, &se) == nil {
				v := strings.ToLower(strings.TrimSpace(val))
				if v == "winexe" || v == "exe" {
					isUIApp = true
				}
			}
		case "usewpf", "usewindowsforms", "usemaui", "usewinui":
			var val string
			if dec.DecodeElement(&val, &se) == nil && strings.EqualFold(strings.TrimSpace(val), "true") {
				isUIApp = true
			}
		case "applicationicon":
			var val string
			if dec.DecodeElement(&val, &se) == nil && strings.TrimSpace(val) != "" {
				refs = append(refs, dotNetIconRef{ref: val, rank: 0})
			}
		case "mauiicon":
			for _, attr := range se.Attr {
				if strings.EqualFold(attr.Name.Local, "Include") || strings.EqualFold(attr.Name.Local, "Update") {
					if strings.TrimSpace(attr.Value) != "" {
						refs = append(refs, dotNetIconRef{ref: attr.Value, rank: 1})
					}
				}
			}
		case "packageicon":
			var val string
			if dec.DecodeElement(&val, &se) == nil && strings.TrimSpace(val) != "" {
				refs = append(refs, dotNetIconRef{ref: val, rank: 2})
			}
		case "resource", "content", "none", "avaloniaresource":
			for _, attr := range se.Attr {
				if !strings.EqualFold(attr.Name.Local, "Include") {
					continue
				}
				val := strings.TrimSpace(attr.Value)
				if val == "" || strings.ContainsAny(val, "*?;") {
					continue
				}
				if isLikelyNamedAppIconPath(val) {
					refs = append(refs, dotNetIconRef{ref: val, rank: 3})
				}
			}
		}
	}
	return isUIApp, refs
}

func isLikelyNamedAppIconPath(ref string) bool {
	norm := strings.ReplaceAll(strings.TrimSpace(ref), "\\", "/")
	ext := strings.ToLower(filepath.Ext(norm))
	if !isSupportedIconExtension(ext) {
		return false
	}
	base := strings.ToLower(strings.TrimSuffix(filepath.Base(norm), filepath.Ext(norm)))
	switch base {
	case "appicon", "applogo", "app_icon", "app-icon", "app_logo", "app-logo", "icon", "logo":
		return true
	default:
		return false
	}
}

func (s *projectIconScanner) tryFlutterManifest(manifestPath string) (DiscoveredProjectIcon, bool) {
	raw, resolvedManifest, ok := readSafeManifestFile(s.evalRoot, manifestPath, projectIconMaxManifestBytes)
	if !ok {
		return DiscoveredProjectIcon{}, false
	}
	refs := extractFlutterLauncherIconPaths(string(trimUTF8BOM(raw)))
	if len(refs) == 0 {
		return DiscoveredProjectIcon{}, false
	}
	baseDir := filepath.Dir(resolvedManifest)
	for _, ref := range refs {
		cleaned := cleanManifestAssetRef(ref)
		if cleaned == "" {
			continue
		}
		if icon, found := s.tryFile(resolveManifestRelativePath(baseDir, cleaned)); found {
			return icon, true
		}
	}
	return DiscoveredProjectIcon{}, false
}

func extractFlutterLauncherIconPaths(doc string) []string {
	lines := strings.Split(strings.ReplaceAll(doc, "\r\n", "\n"), "\n")
	inSection := false
	sectionIndent := 0
	var primary, secondary []string

	for _, rawLine := range lines {
		line := stripYAMLInlineComment(rawLine)
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " \t"))
		if indent == 0 {
			lower := strings.ToLower(trimmed)
			if strings.HasPrefix(lower, "flutter_launcher_icons:") ||
				strings.HasPrefix(lower, "flutter_icons:") ||
				strings.HasPrefix(lower, "icons_launcher:") {
				inSection = true
				sectionIndent = indent
			} else {
				inSection = false
			}
			continue
		}
		if !inSection || indent <= sectionIndent {
			continue
		}
		key, val, ok := strings.Cut(trimmed, ":")
		if !ok {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(key))
		v := strings.TrimSpace(val)
		v = strings.Trim(v, `"'`)
		if v == "" {
			continue
		}
		switch k {
		case "image_path":
			primary = append(primary, v)
		case "image_path_android", "image_path_ios", "image_path_web", "image_path_windows", "image_path_macos", "image_path_linux":
			secondary = append(secondary, v)
		}
	}
	return append(primary, secondary...)
}

func stripYAMLInlineComment(line string) string {
	var quote byte
	for i := 0; i < len(line); i++ {
		c := line[i]
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			quote = c
			continue
		}
		if c == '#' && (i == 0 || line[i-1] == ' ' || line[i-1] == '\t') {
			return line[:i]
		}
	}
	return line
}

type htmlIconLink struct {
	href       string
	priority   int
	sizeDist   int
	order      int
}

func (s *projectIconScanner) tryHTMLIconLinks(htmlPath string) (DiscoveredProjectIcon, bool) {
	raw, resolvedHTML, ok := readSafeManifestFile(s.evalRoot, htmlPath, projectIconMaxManifestBytes)
	if !ok {
		return DiscoveredProjectIcon{}, false
	}
	links := extractHTMLIconLinks(string(trimUTF8BOM(raw)))
	if len(links) == 0 {
		return DiscoveredProjectIcon{}, false
	}

	sort.SliceStable(links, func(i, j int) bool {
		if links[i].priority != links[j].priority {
			return links[i].priority < links[j].priority
		}
		if links[i].sizeDist != links[j].sizeDist {
			return links[i].sizeDist < links[j].sizeDist
		}
		return links[i].order < links[j].order
	})

	htmlDir := filepath.Dir(resolvedHTML)
	for _, link := range links {
		for _, candidatePath := range resolveWebAssetPaths(s.evalRoot, htmlDir, link.href) {
			if icon, found := s.tryFile(candidatePath); found {
				return icon, true
			}
		}
	}
	return DiscoveredProjectIcon{}, false
}

// extractHTMLIconLinks scans <link ...> tags in HTML without external parser dependencies,
// stripping HTML comments, filtering rel for icon / apple-touch-icon / shortcut icon,
// and ignoring remote/data URLs.
func extractHTMLIconLinks(doc string) []htmlIconLink {
	cleaned := stripHTMLComments(doc)
	lower := strings.ToLower(cleaned)

	var out []htmlIconLink
	pos := 0
	order := 0
	for pos < len(lower) {
		idx := strings.Index(lower[pos:], "<link")
		if idx < 0 {
			break
		}
		start := pos + idx
		afterName := start + len("<link")
		if afterName >= len(lower) {
			break
		}
		nextCh := lower[afterName]
		if nextCh != ' ' && nextCh != '\t' && nextCh != '\n' && nextCh != '\r' && nextCh != '/' && nextCh != '>' {
			pos = afterName
			continue
		}

		// Locate closing '>' outside quotes.
		end := afterName
		var quote byte
		for end < len(cleaned) {
			c := cleaned[end]
			if quote != 0 {
				if c == quote {
					quote = 0
				}
			} else if c == '"' || c == '\'' {
				quote = c
			} else if c == '>' {
				break
			}
			end++
		}
		if end >= len(cleaned) {
			break
		}

		attrs := parseHTMLTagAttrs(cleaned[afterName:end])
		pos = end + 1

		relTokens := strings.Fields(strings.ToLower(attrs["rel"]))
		isAppleTouch := false
		isIcon := false
		for _, tok := range relTokens {
			switch tok {
			case "apple-touch-icon", "apple-touch-icon-precomposed":
				isAppleTouch = true
			case "icon":
				isIcon = true
			}
		}
		if !isAppleTouch && !isIcon {
			continue
		}

		href := cleanHTMLHref(attrs["href"])
		if href == "" {
			continue
		}

		ext := strings.ToLower(filepath.Ext(href))
		typ := strings.ToLower(strings.TrimSpace(attrs["type"]))
		size, _ := parseBestIconSize(attrs["sizes"])

		var prio int
		switch {
		case isAppleTouch:
			prio = 0
		case ext == ".png" || ext == ".webp" || typ == "image/png" || typ == "image/webp":
			prio = 1
		case ext == ".svg" || typ == "image/svg+xml":
			prio = 2
		case ext == ".jpg" || ext == ".jpeg" || ext == ".gif":
			prio = 3
		case ext == ".ico" || typ == "image/x-icon" || typ == "image/vnd.microsoft.icon":
			prio = 4
		default:
			prio = 5
		}

		sizeDist := 1000
		if size >= 64 && size <= 256 {
			sizeDist = absInt(size - 128)
		} else if size > 256 {
			sizeDist = 256 + (size - 256)
		} else if size > 0 {
			sizeDist = 500 + (64 - size)
		}

		out = append(out, htmlIconLink{
			href:     href,
			priority: prio,
			sizeDist: sizeDist,
			order:    order,
		})
		order++
	}
	return out
}

func stripHTMLComments(s string) string {
	if !strings.Contains(s, "<!--") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	i := 0
	for i < len(s) {
		idx := strings.Index(s[i:], "<!--")
		if idx < 0 {
			b.WriteString(s[i:])
			break
		}
		b.WriteString(s[i : i+idx])
		endIdx := strings.Index(s[i+idx+4:], "-->")
		if endIdx < 0 {
			break
		}
		i = i + idx + 4 + endIdx + 3
	}
	return b.String()
}

func parseHTMLTagAttrs(body string) map[string]string {
	attrs := make(map[string]string, 4)
	i := 0
	n := len(body)
	for i < n {
		for i < n && (body[i] == ' ' || body[i] == '\t' || body[i] == '\n' || body[i] == '\r' || body[i] == '/') {
			i++
		}
		if i >= n {
			break
		}
		nameStart := i
		for i < n && body[i] != '=' && body[i] != ' ' && body[i] != '\t' && body[i] != '\n' && body[i] != '\r' && body[i] != '/' {
			i++
		}
		name := strings.ToLower(strings.TrimSpace(body[nameStart:i]))
		for i < n && (body[i] == ' ' || body[i] == '\t' || body[i] == '\n' || body[i] == '\r') {
			i++
		}
		val := ""
		if i < n && body[i] == '=' {
			i++
			for i < n && (body[i] == ' ' || body[i] == '\t' || body[i] == '\n' || body[i] == '\r') {
				i++
			}
			if i < n && (body[i] == '"' || body[i] == '\'') {
				q := body[i]
				i++
				valStart := i
				for i < n && body[i] != q {
					i++
				}
				val = body[valStart:i]
				if i < n && body[i] == q {
					i++
				}
			} else {
				valStart := i
				for i < n && body[i] != ' ' && body[i] != '\t' && body[i] != '\n' && body[i] != '\r' {
					i++
				}
				val = body[valStart:i]
			}
		}
		if name != "" {
			attrs[name] = val
		}
	}
	return attrs
}

// -----------------------------------------------------------------------------
// Tier 2: Well-Known Conventions (Direct os.Stat, No Unbounded Recursive Walk)
// -----------------------------------------------------------------------------

func (s *projectIconScanner) discoverTier2() (DiscoveredProjectIcon, bool) {
	// Root conventions
	if icon, ok := s.tryRelStemExts("icon", "png", "svg", "webp", "ico", "jpg", "jpeg"); ok {
		return icon, true
	}
	if icon, ok := s.tryRelStemExts("logo", "png", "svg", "webp", "ico", "jpg", "jpeg"); ok {
		return icon, true
	}
	if icon, ok := s.tryRelStemExts("app-icon", "png", "svg"); ok {
		return icon, true
	}
	if icon, ok := s.tryRel("apple-touch-icon.png"); ok {
		return icon, true
	}
	if icon, ok := s.tryRelStemExts("favicon", "png", "svg", "ico"); ok {
		return icon, true
	}

	// .github/
	if icon, ok := s.tryRelStemExts(".github/logo", "png", "svg", "webp"); ok {
		return icon, true
	}
	if icon, ok := s.tryRelStemExts(".github/icon", "png", "svg", "webp"); ok {
		return icon, true
	}

	// Web / App assets
	webDirect := []string{
		"app/icon.png", "app/icon.svg", "app/icon.ico",
		"src/app/icon.png", "src/app/icon.svg", "src/app/icon.ico",
		"app/apple-icon.png",
		"src/app/apple-icon.png",
		"public/logo.png", "public/logo.svg", "public/logo.webp",
		"public/icon.png", "public/icon.svg", "public/icon.webp",
		"public/apple-touch-icon.png",
		"public/favicon.png", "public/favicon.svg", "public/favicon.ico",
		"static/logo.png", "static/logo.svg", "static/logo.webp",
		"static/icon.png", "static/icon.svg", "static/icon.webp",
		"static/favicon.png", "static/favicon.svg", "static/favicon.ico",
		"src/assets/logo.png", "src/assets/logo.svg", "src/assets/logo.webp",
		"src/assets/icon.png", "src/assets/icon.svg", "src/assets/icon.webp",
		"assets/logo.png", "assets/logo.svg", "assets/logo.webp",
		"assets/icon.png", "assets/icon.svg", "assets/icon.webp",
		"assets/app_icon.png", "assets/app-icon.png",
		"assets/icon/app_icon.png", "assets/icon/app-icon.png", "assets/icon/icon.png", "assets/icon/logo.png",
		"assets/icons/app_icon.png", "assets/icons/app-icon.png", "assets/icons/icon.png", "assets/icons/logo.png",
		"assets/images/logo.png", "assets/images/app_icon.png", "assets/images/icon.png",
		"images/logo.png", "images/logo.svg", "images/logo.webp",
		"img/logo.png", "img/logo.svg", "img/logo.webp",
		"web/icons/Icon-192.png", "web/favicon.png", "web/favicon.svg", "web/favicon.ico",
		"frontend/public/logo.png", "frontend/public/logo.svg", "frontend/public/icon.png", "frontend/public/app_icon.png", "frontend/public/app-icon.png", "frontend/public/favicon.png", "frontend/public/favicon.svg", "frontend/public/favicon.ico",
		"frontend/src/assets/logo.png", "frontend/src/assets/logo.svg", "frontend/src/assets/icon.png", "frontend/src/assets/images/logo.png", "frontend/src/assets/images/logo-universal.png",
		"client/public/logo.png", "client/public/logo.svg", "client/public/icon.png", "client/public/app_icon.png", "client/public/favicon.png", "client/public/favicon.svg", "client/public/favicon.ico",
	}
	for _, rel := range webDirect {
		if icon, ok := s.tryRel(rel); ok {
			return icon, true
		}
	}

	// Desktop / Native
	desktopDirect := []string{
		"resources/icon.png", "resources/icon.svg", "resources/icon.ico",
		"resources/icon-256.png",
		"Assets/AppLogo.png", "Assets/AppIcon.png", "Assets/AppIcon.ico",
		"Resources/AppIcon/appicon.svg", "Resources/AppIcon/appicon.png",
		"build/appicon.png",
		"build/icon.png", "build/icon.ico", "build/icon.icns",
		"windows/runner/resources/app_icon.ico",
		"apps/desktop/resources/icon.png", "apps/desktop/resources/icon.svg",
		"apps/desktop/resources/icon-256.png",
		"src-tauri/icons/128x128.png",
		"src-tauri/icons/icon.png",
		"src-tauri/icons/icon.ico",
	}
	for _, rel := range desktopDirect {
		if icon, ok := s.tryRel(rel); ok {
			return icon, true
		}
	}

	// Mobile & Apple native (Android mipmaps + bounded iOS/macOS AppIcon.appiconset lookup)
	mobileDirect := []string{
		"android/app/src/main/res/mipmap-xxxhdpi/ic_launcher.png",
		"android/app/src/main/res/mipmap-xxhdpi/ic_launcher.png",
		"apps/mobile/androidApp/src/main/res/mipmap-xxxhdpi/ic_launcher.png",
	}
	for _, rel := range mobileDirect {
		if icon, ok := s.tryRel(rel); ok {
			return icon, true
		}
	}
	for _, appleBase := range []string{"ios", "macos", "apps/mobile/iosApp"} {
		if icon, ok := s.tryIOSAppIconSet(filepath.Join(s.evalRoot, filepath.FromSlash(appleBase))); ok {
			return icon, true
		}
	}

	// Shallow monorepo / solution fallback: up to 12 sorted subdirs under apps/, src/, and packages/
	for _, parent := range []string{"apps", "src", "packages"} {
		subs := listShallowSubdirs(s.evalRoot, parent, projectIconMaxShallowDirs)
		for _, sub := range subs {
			prefix := parent + "/" + sub + "/"
			for _, stem := range []string{
				"public/logo", "public/icon", "public/app_icon", "public/favicon",
				"resources/icon", "resources/logo", "Resources/AppLogo", "Resources/AppIcon",
				"assets/logo", "assets/icon", "assets/app_icon",
				"Assets/AppLogo", "Assets/AppIcon", "Assets/logo", "Assets/icon",
			} {
				if icon, ok := s.tryRelStemExts(prefix+stem, "png", "svg", "webp", "ico"); ok {
					return icon, true
				}
			}
		}
	}

	return DiscoveredProjectIcon{}, false
}

type iosIconPNG struct {
	absPath string
	maxDim  int
	size    int64
	name    string
}

func (s *projectIconScanner) tryIOSAppIconSet(baseDir string) (DiscoveredProjectIcon, bool) {
	info, err := os.Stat(baseDir)
	if err != nil || !info.IsDir() {
		return DiscoveredProjectIcon{}, false
	}

	type walkNode struct {
		dir   string
		depth int
	}
	queue := []walkNode{{dir: baseDir, depth: 0}}
	visitedDirs := 0

	for len(queue) > 0 && visitedDirs < projectIconMaxIOSWalkDirs {
		cur := queue[0]
		queue = queue[1:]
		visitedDirs++

		entries, err := os.ReadDir(cur.dir)
		if err != nil {
			continue
		}
		sort.Slice(entries, func(i, j int) bool {
			return entries[i].Name() < entries[j].Name()
		})

		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			name := entry.Name()
			if strings.HasPrefix(name, ".") || isProjectIconSkipDir(name) {
				continue
			}
			childPath := filepath.Join(cur.dir, name)
			if strings.EqualFold(name, "AppIcon.appiconset") {
				if icon, found := s.tryLargestPNGInDir(childPath); found {
					return icon, true
				}
				continue
			}
			if cur.depth < projectIconMaxIOSWalkDepth {
				queue = append(queue, walkNode{dir: childPath, depth: cur.depth + 1})
			}
		}
	}
	return DiscoveredProjectIcon{}, false
}

func (s *projectIconScanner) tryLargestPNGInDir(dir string) (DiscoveredProjectIcon, bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return DiscoveredProjectIcon{}, false
	}
	var pngs []iosIconPNG
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.EqualFold(filepath.Ext(name), ".png") {
			continue
		}
		absPath := filepath.Join(dir, name)
		resolved, _, _, ok := resolveSafeIconCandidate(s.evalRoot, absPath)
		if !ok {
			continue
		}
		var fileSize int64
		if info, statErr := os.Stat(resolved); statErr == nil {
			fileSize = info.Size()
		}
		pngs = append(pngs, iosIconPNG{
			absPath: resolved,
			maxDim:  fastImageMaxDim(resolved),
			size:    fileSize,
			name:    name,
		})
	}
	sort.Slice(pngs, func(i, j int) bool {
		if pngs[i].maxDim != pngs[j].maxDim {
			return pngs[i].maxDim > pngs[j].maxDim
		}
		if pngs[i].size != pngs[j].size {
			return pngs[i].size > pngs[j].size
		}
		return pngs[i].name < pngs[j].name
	})
	for _, item := range pngs {
		if icon, ok := s.tryFile(item.absPath); ok {
			return icon, true
		}
	}
	return DiscoveredProjectIcon{}, false
}

// -----------------------------------------------------------------------------
// Path Safety & Manifest Parsing Helpers
// -----------------------------------------------------------------------------

func resolveProjectIconRoot(repoRoot string) (string, bool) {
	trimmed := strings.TrimSpace(repoRoot)
	if trimmed == "" {
		return "", false
	}
	clean := filepath.Clean(trimmed)
	evalRoot, err := filepath.EvalSymlinks(clean)
	if err != nil {
		evalRoot, err = filepath.Abs(clean)
		if err != nil {
			return "", false
		}
	}
	absRoot, err := filepath.Abs(evalRoot)
	if err != nil {
		return "", false
	}
	absRoot = normalizeWindowsDriveLetter(filepath.Clean(absRoot))
	info, err := os.Stat(absRoot)
	if err != nil || !info.IsDir() {
		return "", false
	}
	return absRoot, true
}

func resolveSafeIconCandidate(evalRoot, absCandidate string) (resolvedPath string, relSlash string, mtimeMs int64, ok bool) {
	if evalRoot == "" || strings.TrimSpace(absCandidate) == "" {
		return "", "", 0, false
	}
	resolved, err := filepath.EvalSymlinks(absCandidate)
	if err != nil {
		return "", "", 0, false
	}
	resolved, err = filepath.Abs(resolved)
	if err != nil {
		return "", "", 0, false
	}
	resolved = normalizeWindowsDriveLetter(filepath.Clean(resolved))

	normRoot := normalizeComparePath(evalRoot)
	normResolved := normalizeComparePath(resolved)
	if normResolved == normRoot || !isSubpathOrEqual(normResolved, normRoot) {
		return "", "", 0, false
	}

	rel, err := filepath.Rel(evalRoot, resolved)
	if err != nil || rel == "" || rel == "." || rel == ".." ||
		strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", "", 0, false
	}

	info, err := os.Stat(resolved)
	if err != nil || !info.Mode().IsRegular() {
		return "", "", 0, false
	}
	return resolved, filepath.ToSlash(rel), info.ModTime().UnixMilli(), true
}

func normalizeWindowsDriveLetter(p string) string {
	if runtime.GOOS == "windows" && len(p) >= 2 && p[1] == ':' && p[0] >= 'a' && p[0] <= 'z' {
		return strings.ToUpper(p[:1]) + p[1:]
	}
	return p
}

func readSafeManifestFile(evalRoot, absPath string, maxBytes int64) ([]byte, string, bool) {
	resolved, _, _, ok := resolveSafeIconCandidate(evalRoot, absPath)
	if !ok {
		return nil, "", false
	}
	f, err := os.Open(resolved)
	if err != nil {
		return nil, "", false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil || len(data) == 0 || int64(len(data)) > maxBytes {
		return nil, "", false
	}
	return data, resolved, true
}

func listShallowSubdirs(evalRoot, parentRel string, maxDirs int) []string {
	parentAbs := filepath.Join(evalRoot, filepath.FromSlash(parentRel))
	entries, err := os.ReadDir(parentAbs)
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasPrefix(name, ".") || isProjectIconSkipDir(name) {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	if len(names) > maxDirs {
		names = names[:maxDirs]
	}
	return names
}

func trimUTF8BOM(b []byte) []byte {
	return bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
}

func parseStringOrStringSlice(raw json.RawMessage) []string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	var single string
	if json.Unmarshal(trimmed, &single) == nil {
		if strings.TrimSpace(single) != "" {
			return []string{single}
		}
		return nil
	}
	var list []string
	if json.Unmarshal(trimmed, &list) == nil {
		return list
	}
	return nil
}

func cleanManifestAssetRef(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "http://") ||
		strings.HasPrefix(lower, "https://") ||
		strings.HasPrefix(lower, "//") ||
		strings.HasPrefix(lower, "data:") ||
		strings.HasPrefix(lower, "javascript:") ||
		strings.HasPrefix(lower, "mailto:") {
		return ""
	}
	if q := strings.IndexAny(s, "?#"); q >= 0 {
		s = s[:q]
	}
	s = strings.TrimSpace(s)
	if s == "" || strings.ContainsAny(s, "{}$") {
		return ""
	}
	if unescaped, err := url.PathUnescape(s); err == nil {
		s = unescaped
	}
	return s
}

func cleanHTMLHref(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	// Support Create React App %PUBLIC_URL%/favicon.png references cleanly.
	if strings.HasPrefix(s, "%PUBLIC_URL%") {
		s = strings.TrimPrefix(s, "%PUBLIC_URL%")
		if s == "" {
			return ""
		}
	}
	if strings.HasPrefix(s, "%") {
		return ""
	}
	return cleanManifestAssetRef(s)
}

func resolveManifestRelativePath(baseDir, ref string) string {
	cleaned := filepath.FromSlash(strings.ReplaceAll(ref, "\\", "/"))
	if filepath.IsAbs(cleaned) {
		return cleaned
	}
	return filepath.Join(baseDir, cleaned)
}

func resolveWebAssetPaths(evalRoot, manifestDir, ref string) []string {
	norm := strings.ReplaceAll(ref, "\\", "/")
	if strings.HasPrefix(norm, "/") {
		rel := filepath.FromSlash(strings.TrimLeft(norm, "/"))
		if rel == "" {
			return nil
		}
		return []string{
			filepath.Join(manifestDir, "public", rel),
			filepath.Join(evalRoot, "public", rel),
			filepath.Join(manifestDir, rel),
			filepath.Join(evalRoot, "static", rel),
			filepath.Join(evalRoot, rel),
		}
	}
	rel := filepath.FromSlash(norm)
	return []string{
		filepath.Join(manifestDir, rel),
		filepath.Join(manifestDir, "public", rel),
		filepath.Join(evalRoot, "public", rel),
		filepath.Join(evalRoot, rel),
	}
}

func isSupportedIconExtension(ext string) bool {
	switch strings.ToLower(strings.TrimSpace(ext)) {
	case ".png", ".svg", ".webp", ".ico", ".icns", ".jpg", ".jpeg", ".gif", ".bmp", ".tif", ".tiff":
		return true
	default:
		return false
	}
}

func webIconExtRank(ext, mimeType string) int {
	ext = strings.ToLower(ext)
	mimeType = strings.ToLower(strings.TrimSpace(mimeType))
	switch {
	case ext == ".png" || mimeType == "image/png":
		return 0
	case ext == ".webp" || mimeType == "image/webp":
		return 1
	case ext == ".svg" || mimeType == "image/svg+xml":
		return 2
	case ext == ".jpg" || ext == ".jpeg" || ext == ".gif":
		return 3
	case ext == ".ico":
		return 4
	default:
		return 5
	}
}

func parseBestIconSize(sizesAttr string) (bestSize int, isAny bool) {
	fields := strings.Fields(strings.ToLower(strings.TrimSpace(sizesAttr)))
	bestScore := 1 << 30
	for _, f := range fields {
		if f == "any" {
			isAny = true
			continue
		}
		wStr, hStr, ok := strings.Cut(f, "x")
		if !ok {
			continue
		}
		w, errW := strconv.Atoi(wStr)
		h, errH := strconv.Atoi(hStr)
		if errW != nil || errH != nil || w <= 0 || h <= 0 {
			continue
		}
		if err := validateIconAspectRatio(float64(w), float64(h)); err != nil {
			continue
		}
		dim := max(w, h)
		var score int
		switch {
		case dim >= 64 && dim <= 256:
			score = absInt(dim - 128)
		case dim > 256:
			score = 1000 + (dim - 256)
		default:
			score = 2000 + (64 - dim)
		}
		if score < bestScore {
			bestScore = score
			bestSize = dim
		}
	}
	return bestSize, isAny
}

func fastImageMaxDim(path string) int {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(io.LimitReader(f, 64<<10))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return 0
	}
	return max(cfg.Width, cfg.Height)
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// -----------------------------------------------------------------------------
// Lazy Async Project Icon Manager
// -----------------------------------------------------------------------------

type projectIconManager struct {
	store            *store.Store
	onProjectUpdated func(protocol.Project)
	shutdownCh       <-chan struct{}
	bgWG             *sync.WaitGroup

	baseCtx    context.Context
	baseCancel context.CancelFunc

	mu               sync.Mutex
	closing          bool
	inFlight         map[string]struct{}
	negativeProbed   map[string]int64
	nowFn            func() time.Time
	negativeCooldown time.Duration
	probeTimeout     time.Duration
}

func newProjectIconManager(
	st *store.Store,
	onProjectUpdated func(protocol.Project),
	shutdownCh <-chan struct{},
	bgWG *sync.WaitGroup,
) *projectIconManager {
	baseCtx, baseCancel := context.WithCancel(context.Background())
	return &projectIconManager{
		store:            st,
		onProjectUpdated: onProjectUpdated,
		shutdownCh:       shutdownCh,
		bgWG:             bgWG,
		baseCtx:          baseCtx,
		baseCancel:       baseCancel,
		inFlight:         make(map[string]struct{}),
		negativeProbed:   make(map[string]int64),
		nowFn:            func() time.Time { return time.Now().UTC() },
		negativeCooldown: defaultProjectIconNegativeCooldown,
		probeTimeout:     defaultProjectIconProbeTimeout,
	}
}

func (m *projectIconManager) Close() {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.closing = true
	m.mu.Unlock()
	m.baseCancel()
}

func (m *projectIconManager) setNegativeCooldown(d time.Duration) {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.negativeCooldown = d
	m.mu.Unlock()
}

func (m *projectIconManager) setNowFn(fn func() time.Time) {
	if m == nil || fn == nil {
		return
	}
	m.mu.Lock()
	m.nowFn = fn
	m.mu.Unlock()
}

// ScheduleProbe asynchronously probes projectID's repository for a project logo without
// blocking the caller. Concurrent probes for the same projectID are deduplicated.
func (m *projectIconManager) ScheduleProbe(projectID string) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" || m == nil || m.store == nil {
		return
	}

	m.mu.Lock()
	if m.closing {
		m.mu.Unlock()
		return
	}
	if m.shutdownCh != nil {
		select {
		case <-m.shutdownCh:
			m.mu.Unlock()
			return
		default:
		}
	}
	if _, busy := m.inFlight[projectID]; busy {
		m.mu.Unlock()
		return
	}
	m.inFlight[projectID] = struct{}{}
	probeTimeout := m.probeTimeout
	if probeTimeout <= 0 {
		probeTimeout = defaultProjectIconProbeTimeout
	}
	if m.bgWG != nil {
		m.bgWG.Add(1)
	}
	m.mu.Unlock()

	go func() {
		defer func() {
			m.mu.Lock()
			delete(m.inFlight, projectID)
			m.mu.Unlock()
			if m.bgWG != nil {
				m.bgWG.Done()
			}
		}()

		probeCtx, cancel := context.WithTimeout(m.baseCtx, probeTimeout)
		defer cancel()
		m.probeProject(probeCtx, projectID)
	}()
}

func (m *projectIconManager) probeProject(ctx context.Context, projectID string) {
	if ctx.Err() != nil {
		return
	}
	proj, err := m.store.GetProject(ctx, projectID)
	if err != nil {
		return
	}
	prev, err := m.store.GetProjectIconState(ctx, projectID)
	if err != nil {
		return
	}

	m.mu.Lock()
	nowFn := m.nowFn
	negCooldown := m.negativeCooldown
	m.mu.Unlock()
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	nowMs := nowFn().UTC().UnixMilli()

	// A root that cannot be resolved (locked checkout, vanished mount) is not
	// "no icon". Keep any cached logo instead of wiping it into the negative
	// cooldown, and do not record a negative probe for a first look either.
	evalRoot, rootOK := resolveProjectIconRoot(proj.RootPath)
	if !rootOK {
		return
	}

	// Fast path 1: cached icon still exists inside repoRoot with unchanged mtime.
	if prev.IconHash != "" && prev.IconSource != "" {
		cachedAbs := filepath.Join(evalRoot, filepath.FromSlash(prev.IconSource))
		if _, _, mtimeMs, safe := resolveSafeIconCandidate(evalRoot, cachedAbs); safe && mtimeMs == prev.IconSourceMtimeMs {
			return
		}
	}

	// Fast path 2: recent in-process negative probe within cooldown window.
	// Scoped in memory per daemon lifecycle so upgrading/restarting skeind with
	// improved detector rules allows previously unmatched projects to re-probe
	// on their next session start without waiting out a stale DB timestamp.
	if prev.IconHash == "" && negCooldown > 0 {
		m.mu.Lock()
		lastNegMs := m.negativeProbed[projectID]
		m.mu.Unlock()
		if lastNegMs > 0 && nowMs-lastNegMs < negCooldown.Milliseconds() {
			return
		}
	}

	if ctx.Err() != nil {
		return
	}
	discovered, found := DiscoverProjectIcon(proj.RootPath)
	if ctx.Err() != nil {
		return
	}

	var nextState store.ProjectIconState
	if found {
		m.mu.Lock()
		delete(m.negativeProbed, projectID)
		m.mu.Unlock()
		nextState = store.ProjectIconState{
			IconPNGBase64:     discovered.IconPNGBase64,
			IconHash:          discovered.IconHash,
			IconSource:        discovered.IconSource,
			IconSourceMtimeMs: discovered.IconSourceMtimeMs,
			IconProbedAtMs:    nowMs,
		}
	} else {
		m.mu.Lock()
		m.negativeProbed[projectID] = nowMs
		m.mu.Unlock()
		nextState = store.ProjectIconState{
			IconPNGBase64:     "",
			IconHash:          "",
			IconSource:        "",
			IconSourceMtimeMs: 0,
			IconProbedAtMs:    nowMs,
		}
	}

	if err := m.store.UpdateProjectIcon(ctx, projectID, nextState); err != nil {
		return
	}
	if nextState.IconHash == prev.IconHash {
		return
	}

	updatedProj, err := m.store.GetProject(ctx, projectID)
	if err != nil {
		updatedProj = proj
		updatedProj.IconPNGBase64 = nextState.IconPNGBase64
		updatedProj.IconHash = nextState.IconHash
		updatedProj.IconSource = nextState.IconSource
	}
	if m.onProjectUpdated != nil {
		m.onProjectUpdated(updatedProj)
	}
}
