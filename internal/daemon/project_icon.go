package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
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
	evalRoot        string
	seen            map[string]struct{}
	appSubdirs      []string
	subProjectRoots []string
	subRootsLoaded  bool
}

var projectIconNonAppTopDirs = map[string]struct{}{
	"apps":        {},
	"src":         {},
	"packages":    {},
	"mobile":      {},
	"frontend":    {},
	"web":         {},
	"client":      {},
	"app":         {},
	"flutter":     {},
	"desktop":     {},
	"electron":    {},
	"site":        {},
	"extension":   {},
	"backend":     {},
	"server":      {},
	"api":         {},
	"docs":        {},
	"doc":         {},
	"demos":       {},
	"demo":        {},
	"examples":    {},
	"example":     {},
	"test":        {},
	"tests":       {},
	"e2e":         {},
	"scripts":     {},
	"tools":       {},
	"tool":        {},
	"buildsrc":    {},
	"gradle":      {},
	"infra":       {},
	"deploy":      {},
	"deployments": {},
	"k8s":         {},
	"docker":      {},
	"assets":      {},
	"public":      {},
	"static":      {},
	"images":      {},
	"img":         {},
	"resources":   {},
	"design":      {},
	"spec":        {},
	"locales":     {},
	"plugins":     {},
	"cmd":         {},
	"internal":    {},
	"pkg":         {},
	"lib":         {},
	"ios":         {},
	"macos":       {},
	"android":     {},
	"windows":     {},
	"linux":       {},
}

var projectIconPrimarySubDirs = []string{
	"mobile",
	"frontend",
	"web",
	"client",
	"app",
	"flutter",
	"desktop",
	"electron",
	"site",
	"extension",
}

var projectIconAppDirMarkers = []string{
	"package.json",
	"pubspec.yaml",
	"index.html",
	"manifest.json",
	"manifest.webmanifest",
	"build.gradle.kts",
	"build.gradle",
	"mygo.json",
	"tauri.conf.json",
	"wails.json",
	"next.config.js",
	"next.config.mjs",
	"next.config.ts",
	"vite.config.ts",
	"vite.config.js",
	"astro.config.mjs",
	"astro.config.ts",
	"nuxt.config.ts",
	"angular.json",
	"src/main/AndroidManifest.xml",
	"app/src/main/AndroidManifest.xml",
	"src/app/favicon.ico",
	"app/favicon.ico",
}

func (s *projectIconScanner) ensureSubProjectRoots() ([]string, []string) {
	if s.subRootsLoaded {
		return s.appSubdirs, s.subProjectRoots
	}
	s.subRootsLoaded = true
	s.appSubdirs = listShallowSubdirs(s.evalRoot, "apps", projectIconMaxShallowDirs)

	roots := make([]string, 0, len(s.appSubdirs)+len(projectIconPrimarySubDirs)+projectIconMaxShallowDirs)
	seen := make(map[string]struct{}, 32)
	addRoot := func(rel string) {
		rel = strings.Trim(strings.ReplaceAll(rel, "\\", "/"), "/")
		if rel == "" {
			return
		}
		key := strings.ToLower(rel)
		if _, dup := seen[key]; dup {
			return
		}
		info, err := os.Stat(filepath.Join(s.evalRoot, filepath.FromSlash(rel)))
		if err != nil || !info.IsDir() {
			return
		}
		seen[key] = struct{}{}
		roots = append(roots, rel)
	}

	// 1. Monorepo apps/* sub-projects.
	for _, sub := range s.appSubdirs {
		addRoot("apps/" + sub)
	}
	// 2. Well-known primary app sub-directories (e.g. mobile/, frontend/, site/, extension/).
	for _, sub := range projectIconPrimarySubDirs {
		addRoot(sub)
	}
	// 3. Other top-level app directories containing recognizable app markers (e.g. userWeb/, adminWeb/).
	if entries, err := os.ReadDir(s.evalRoot); err == nil {
		var extra []string
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			name := entry.Name()
			if strings.HasPrefix(name, ".") || isProjectIconSkipDir(name) {
				continue
			}
			lower := strings.ToLower(name)
			if _, skip := projectIconNonAppTopDirs[lower]; skip {
				continue
			}
			if _, dup := seen[lower]; dup {
				continue
			}
			if dirHasAnyAppMarker(filepath.Join(s.evalRoot, name)) {
				extra = append(extra, name)
			}
		}
		sort.Strings(extra)
		if len(extra) > projectIconMaxShallowDirs {
			extra = extra[:projectIconMaxShallowDirs]
		}
		for _, name := range extra {
			addRoot(name)
		}
	}

	s.subProjectRoots = roots
	return s.appSubdirs, s.subProjectRoots
}

func dirHasAnyAppMarker(dirAbs string) bool {
	for _, marker := range projectIconAppDirMarkers {
		if info, err := os.Stat(filepath.Join(dirAbs, filepath.FromSlash(marker))); err == nil && !info.IsDir() {
			return true
		}
	}
	return false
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

	appSubdirs, subProjectRoots := s.ensureSubProjectRoots()

	// 2. mygo.json and shallow apps/*/mygo.json (plus sub-projects)
	if icon, ok := s.tryMyGoManifest(filepath.Join(s.evalRoot, "mygo.json")); ok {
		return icon, true
	}
	for _, subRoot := range subProjectRoots {
		if icon, ok := s.tryMyGoManifest(filepath.Join(s.evalRoot, filepath.FromSlash(subRoot), "mygo.json")); ok {
			return icon, true
		}
	}

	// 3. tauri.conf.json, src-tauri/tauri.conf.json, <subRoot>/src-tauri/tauri.conf.json
	tauriManifests := []string{
		filepath.Join(s.evalRoot, "tauri.conf.json"),
		filepath.Join(s.evalRoot, "src-tauri", "tauri.conf.json"),
	}
	for _, subRoot := range subProjectRoots {
		tauriManifests = append(tauriManifests, filepath.Join(s.evalRoot, filepath.FromSlash(subRoot), "src-tauri", "tauri.conf.json"))
	}
	for _, mf := range tauriManifests {
		if icon, ok := s.tryTauriManifest(mf); ok {
			return icon, true
		}
	}

	// 4. wails.json -> build/appicon.png relative to wails.json
	wailsManifests := []string{filepath.Join(s.evalRoot, "wails.json")}
	for _, subRoot := range subProjectRoots {
		wailsManifests = append(wailsManifests, filepath.Join(s.evalRoot, filepath.FromSlash(subRoot), "wails.json"))
	}
	for _, mf := range wailsManifests {
		if resolved, _, _, ok := resolveSafeIconCandidate(s.evalRoot, mf); ok {
			if icon, found := s.tryFile(filepath.Join(filepath.Dir(resolved), "build", "appicon.png")); found {
				return icon, true
			}
		}
	}

	// 5. app.json, app.config.json -> icon or expo.icon (root + sub-projects)
	for _, name := range []string{"app.json", "app.config.json"} {
		if icon, ok := s.tryAppConfigManifest(filepath.Join(s.evalRoot, name)); ok {
			return icon, true
		}
	}
	for _, subRoot := range subProjectRoots {
		base := filepath.Join(s.evalRoot, filepath.FromSlash(subRoot))
		for _, name := range []string{"app.json", "app.config.json"} {
			if icon, ok := s.tryAppConfigManifest(filepath.Join(base, name)); ok {
				return icon, true
			}
		}
	}

	// 6. package.json -> icon or build.{icon,mac.icon,win.icon,linux.icon} (root + sub-projects)
	if icon, ok := s.tryPackageJSONManifest(filepath.Join(s.evalRoot, "package.json")); ok {
		return icon, true
	}
	for _, subRoot := range subProjectRoots {
		if icon, ok := s.tryPackageJSONManifest(filepath.Join(s.evalRoot, filepath.FromSlash(subRoot), "package.json")); ok {
			return icon, true
		}
	}

	// 7. .NET project manifests (*.csproj, *.fsproj, *.vbproj at root, src/*, apps/*)
	if icon, ok := s.tryDotNetProjectManifests(appSubdirs); ok {
		return icon, true
	}

	// 8. Flutter pubspec.yaml / flutter_launcher_icons.yaml (root + sub-projects such as mobile/, frontend/)
	if icon, ok := s.tryFlutterManifest(filepath.Join(s.evalRoot, "flutter_launcher_icons.yaml")); ok {
		return icon, true
	}
	if icon, ok := s.tryFlutterManifest(filepath.Join(s.evalRoot, "pubspec.yaml")); ok {
		return icon, true
	}
	for _, subRoot := range subProjectRoots {
		base := filepath.Join(s.evalRoot, filepath.FromSlash(subRoot))
		if icon, ok := s.tryFlutterManifest(filepath.Join(base, "flutter_launcher_icons.yaml")); ok {
			return icon, true
		}
		if icon, ok := s.tryFlutterManifest(filepath.Join(base, "pubspec.yaml")); ok {
			return icon, true
		}
	}

	// 9. Kotlin / Compose Multiplatform Desktop Gradle iconFile declarations
	gradleFiles := []string{
		"build.gradle.kts",
		"build.gradle",
		"composeApp/build.gradle.kts",
		"composeApp/build.gradle",
		"desktopApp/build.gradle.kts",
		"desktopApp/build.gradle",
	}
	for _, subRoot := range subProjectRoots {
		gradleFiles = append(gradleFiles, subRoot+"/build.gradle.kts", subRoot+"/build.gradle")
	}
	for _, rel := range gradleFiles {
		if icon, ok := s.tryGradleComposeIconManifest(filepath.Join(s.evalRoot, filepath.FromSlash(rel))); ok {
			return icon, true
		}
	}

	// 10. Web & Browser Extension manifests (supports both Web App Manifest array and MV2/MV3 object map)
	rootWebManifests := []string{
		"public/manifest.webmanifest",
		"public/site.webmanifest",
		"public/manifest.json",
		"manifest.webmanifest",
		"manifest.json",
		"static/manifest.json",
		"static/manifest.webmanifest",
		"app/manifest.json",
		"web/manifest.json",
	}
	for _, rel := range rootWebManifests {
		if icon, ok := s.tryWebManifest(s.evalRoot, filepath.Join(s.evalRoot, filepath.FromSlash(rel))); ok {
			return icon, true
		}
	}
	for _, subRoot := range subProjectRoots {
		projectBase := filepath.Join(s.evalRoot, filepath.FromSlash(subRoot))
		for _, rel := range []string{
			"public/manifest.webmanifest",
			"public/site.webmanifest",
			"public/manifest.json",
			"manifest.webmanifest",
			"manifest.json",
			"static/manifest.json",
			"static/manifest.webmanifest",
		} {
			if icon, ok := s.tryWebManifest(projectBase, filepath.Join(projectBase, filepath.FromSlash(rel))); ok {
				return icon, true
			}
		}
	}

	// 11. HTML / JSX Document icon links (root + sub-projects)
	rootHTMLFiles := []string{
		"index.html",
		"public/index.html",
		"src/index.html",
		"src/app.html",
		"app/index.html",
		"web/index.html",
		"pages/_document.tsx",
		"pages/_document.ts",
		"pages/_document.jsx",
		"pages/_document.js",
		"src/pages/_document.tsx",
		"src/pages/_document.ts",
		"src/pages/_document.jsx",
		"src/pages/_document.js",
	}
	for _, rel := range rootHTMLFiles {
		if icon, ok := s.tryHTMLIconLinks(s.evalRoot, filepath.Join(s.evalRoot, filepath.FromSlash(rel))); ok {
			return icon, true
		}
	}
	for _, subRoot := range subProjectRoots {
		projectBase := filepath.Join(s.evalRoot, filepath.FromSlash(subRoot))
		for _, rel := range []string{
			"index.html",
			"public/index.html",
			"src/index.html",
			"src/app.html",
			"pages/_document.tsx",
			"pages/_document.ts",
			"pages/_document.jsx",
			"pages/_document.js",
			"src/pages/_document.tsx",
			"src/pages/_document.ts",
			"src/pages/_document.jsx",
			"src/pages/_document.js",
		} {
			if icon, ok := s.tryHTMLIconLinks(projectBase, filepath.Join(projectBase, filepath.FromSlash(rel))); ok {
				return icon, true
			}
		}
	}

	// 12. Next.js App Router metadata.icons declarations (root + sub-projects)
	nextLayoutRel := []string{
		"app/layout.tsx",
		"app/layout.ts",
		"app/layout.jsx",
		"app/layout.js",
		"src/app/layout.tsx",
		"src/app/layout.ts",
		"src/app/layout.jsx",
		"src/app/layout.js",
	}
	for _, rel := range nextLayoutRel {
		if icon, ok := s.tryNextMetadataIcons(s.evalRoot, filepath.Join(s.evalRoot, filepath.FromSlash(rel))); ok {
			return icon, true
		}
	}
	for _, subRoot := range subProjectRoots {
		projectBase := filepath.Join(s.evalRoot, filepath.FromSlash(subRoot))
		for _, rel := range nextLayoutRel {
			if icon, ok := s.tryNextMetadataIcons(projectBase, filepath.Join(projectBase, filepath.FromSlash(rel))); ok {
				return icon, true
			}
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
			Mac  struct {
				Icon string `json:"icon"`
			} `json:"mac"`
			Win struct {
				Icon string `json:"icon"`
			} `json:"win"`
			Linux struct {
				Icon string `json:"icon"`
			} `json:"linux"`
		}
		if json.Unmarshal(cfg.Build, &buildCfg) == nil {
			for _, candidate := range []string{buildCfg.Icon, buildCfg.Linux.Icon, buildCfg.Win.Icon, buildCfg.Mac.Icon} {
				if cleaned := cleanManifestAssetRef(candidate); cleaned != "" {
					refs = append(refs, cleaned)
				}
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

func (s *projectIconScanner) tryWebManifest(projectBase, manifestPath string) (DiscoveredProjectIcon, bool) {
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
		for _, candidatePath := range resolveWebAssetPaths(s.evalRoot, projectBase, manifestDir, item.src) {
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
		case "image_path_android", "image_path_ios", "image_path_web", "image_path_windows", "image_path_macos", "image_path_linux", "adaptive_icon_foreground":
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
	inlineData string
	priority   int
	sizeDist   int
	order      int
}

func (s *projectIconScanner) tryHTMLIconLinks(projectBase, htmlPath string) (DiscoveredProjectIcon, bool) {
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
		if link.inlineData != "" {
			b64, hash, err := decodeInlineDataIconURI(link.inlineData)
			if err != nil {
				continue
			}
			_, relSlash, mtimeMs, safe := resolveSafeIconCandidate(s.evalRoot, resolvedHTML)
			if !safe {
				continue
			}
			return DiscoveredProjectIcon{
				IconPNGBase64:     b64,
				IconHash:          hash,
				IconSource:        relSlash,
				IconSourceMtimeMs: mtimeMs,
			}, true
		}
		for _, candidatePath := range resolveWebAssetPaths(s.evalRoot, projectBase, htmlDir, link.href) {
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

		rawHref := strings.TrimSpace(attrs["href"])
		if strings.HasPrefix(strings.ToLower(rawHref), "data:image/") {
			out = append(out, htmlIconLink{
				inlineData: rawHref,
				priority:   6, // Always prefer file-backed links over inline data URIs.
				sizeDist:   1000,
				order:      order,
			})
			order++
			continue
		}

		href := cleanHTMLHref(rawHref)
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
// Next.js App Router metadata.icons Parser (app/layout.*, src/app/layout.*)
// -----------------------------------------------------------------------------

type nextMetadataIconRef struct {
	ref      string
	priority int
	order    int
}

func (s *projectIconScanner) tryNextMetadataIcons(projectBase, layoutPath string) (DiscoveredProjectIcon, bool) {
	raw, resolvedLayout, ok := readSafeManifestFile(s.evalRoot, layoutPath, projectIconMaxManifestBytes)
	if !ok {
		return DiscoveredProjectIcon{}, false
	}
	refs := extractNextMetadataIconRefs(string(trimUTF8BOM(raw)))
	if len(refs) == 0 {
		return DiscoveredProjectIcon{}, false
	}
	sort.SliceStable(refs, func(i, j int) bool {
		if refs[i].priority != refs[j].priority {
			return refs[i].priority < refs[j].priority
		}
		return refs[i].order < refs[j].order
	})
	layoutDir := filepath.Dir(resolvedLayout)
	for _, item := range refs {
		for _, candidatePath := range resolveWebAssetPaths(s.evalRoot, projectBase, layoutDir, item.ref) {
			if icon, found := s.tryFile(candidatePath); found {
				return icon, true
			}
		}
	}
	return DiscoveredProjectIcon{}, false
}

func extractNextMetadataIconRefs(src string) []nextMetadataIconRef {
	cleaned := stripJSComments(src)
	var out []nextMetadataIconRef
	order := 0

	pos := 0
	for pos < len(cleaned) {
		idx := findJSPropertyKey(cleaned, pos, "icons")
		if idx < 0 {
			break
		}
		valStart := skipJSWhitespace(cleaned, idx)
		if valStart >= len(cleaned) {
			break
		}
		switch cleaned[valStart] {
		case '"', '\'':
			lit, nextPos := readJSStringLiteral(cleaned, valStart)
			if ref := cleanManifestAssetRef(lit); ref != "" && isSupportedIconExtension(filepath.Ext(ref)) {
				out = append(out, nextMetadataIconRef{ref: ref, priority: nextIconExtPriority(ref, false), order: order})
				order++
			}
			pos = nextPos
		case '{', '[':
			block, nextPos := readJSBalancedBlock(cleaned, valStart)
			if block != "" {
				collectNextIconsFromBlock(block, &out, &order)
			}
			pos = nextPos
		default:
			pos = valStart + 1
		}
	}
	return out
}

func collectNextIconsFromBlock(block string, out *[]nextMetadataIconRef, order *int) {
	seen := make(map[string]struct{}, 8)
	addRef := func(raw string, isApple bool, isShortcut bool) {
		ref := cleanManifestAssetRef(raw)
		if ref == "" || !isSupportedIconExtension(filepath.Ext(ref)) {
			return
		}
		prio := nextIconExtPriority(ref, isApple)
		if isShortcut && prio < 4 {
			prio = 4
		}
		key := fmt.Sprintf("%d:%s", prio, ref)
		if _, dup := seen[key]; dup {
			return
		}
		seen[key] = struct{}{}
		*out = append(*out, nextMetadataIconRef{ref: ref, priority: prio, order: *order})
		*order++
	}

	// Scan targeted keys first: apple, icon, url, shortcut.
	for _, keySpec := range []struct {
		name       string
		isApple    bool
		isShortcut bool
	}{
		{name: "apple", isApple: true},
		{name: "icon"},
		{name: "url"},
		{name: "shortcut", isShortcut: true},
	} {
		pos := 0
		for pos < len(block) {
			idx := findJSPropertyKey(block, pos, keySpec.name)
			if idx < 0 {
				break
			}
			valStart := skipJSWhitespace(block, idx)
			if valStart >= len(block) {
				break
			}
			switch block[valStart] {
			case '"', '\'':
				lit, nextPos := readJSStringLiteral(block, valStart)
				addRef(lit, keySpec.isApple, keySpec.isShortcut)
				pos = nextPos
			case '{', '[':
				sub, nextPos := readJSBalancedBlock(block, valStart)
				for _, lit := range extractQuotedStringLiterals(sub) {
					addRef(lit, keySpec.isApple, keySpec.isShortcut)
				}
				pos = nextPos
			default:
				pos = valStart + 1
			}
		}
	}

	// Fallback for plain string arrays: icons: ["/icon.png", "/favicon.ico"]
	if len(*out) == 0 && strings.HasPrefix(strings.TrimSpace(block), "[") {
		for _, lit := range extractQuotedStringLiterals(block) {
			addRef(lit, false, false)
		}
	}
}

func nextIconExtPriority(ref string, isApple bool) int {
	if isApple {
		return 0
	}
	switch strings.ToLower(filepath.Ext(ref)) {
	case ".png", ".webp":
		return 1
	case ".svg":
		return 2
	case ".jpg", ".jpeg", ".gif":
		return 3
	case ".ico":
		return 4
	default:
		return 5
	}
}

func stripJSComments(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	i := 0
	n := len(s)
	var quote byte
	for i < n {
		c := s[i]
		if quote != 0 {
			b.WriteByte(c)
			if c == '\\' && i+1 < n {
				i++
				b.WriteByte(s[i])
			} else if c == quote {
				quote = 0
			}
			i++
			continue
		}
		if c == '"' || c == '\'' || c == '`' {
			quote = c
			b.WriteByte(c)
			i++
			continue
		}
		if c == '/' && i+1 < n && s[i+1] == '/' {
			i += 2
			for i < n && s[i] != '\n' {
				i++
			}
			continue
		}
		if c == '/' && i+1 < n && s[i+1] == '*' {
			i += 2
			for i+1 < n && !(s[i] == '*' && s[i+1] == '/') {
				i++
			}
			if i+1 < n {
				i += 2
			}
			continue
		}
		b.WriteByte(c)
		i++
	}
	return b.String()
}

func isJSIdentChar(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '$'
}

// findJSPropertyKey locates `key:` outside string literals starting at from,
// returning the index immediately after ':' or -1 if not found.
func findJSPropertyKey(s string, from int, key string) int {
	n := len(s)
	klen := len(key)
	var quote byte
	for i := from; i < n; i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' && i+1 < n {
				i++
			} else if c == quote {
				quote = 0
			}
			continue
		}
		if c == '"' || c == '\'' || c == '`' {
			quote = c
			continue
		}
		if i+klen <= n && s[i:i+klen] == key {
			if i > 0 && isJSIdentChar(s[i-1]) {
				continue
			}
			after := skipJSWhitespace(s, i+klen)
			if after < n && s[after] == ':' {
				return after + 1
			}
		}
	}
	return -1
}

func skipJSWhitespace(s string, i int) int {
	for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r') {
		i++
	}
	return i
}

func readJSStringLiteral(s string, start int) (string, int) {
	if start >= len(s) {
		return "", start
	}
	q := s[start]
	i := start + 1
	for i < len(s) && s[i] != q {
		if s[i] == '\\' && i+1 < len(s) {
			i += 2
			continue
		}
		i++
	}
	if i >= len(s) {
		return "", len(s)
	}
	return s[start+1 : i], i + 1
}

func readJSBalancedBlock(s string, start int) (string, int) {
	if start >= len(s) {
		return "", start
	}
	openCh := s[start]
	var closeCh byte
	if openCh == '{' {
		closeCh = '}'
	} else if openCh == '[' {
		closeCh = ']'
	} else {
		return "", start + 1
	}
	depth := 1
	i := start + 1
	var quote byte
	for i < len(s) && depth > 0 {
		c := s[i]
		if quote != 0 {
			if c == '\\' && i+1 < len(s) {
				i += 2
				continue
			}
			if c == quote {
				quote = 0
			}
			i++
			continue
		}
		switch c {
		case '"', '\'', '`':
			quote = c
		case openCh:
			depth++
		case closeCh:
			depth--
		}
		i++
	}
	if depth != 0 {
		return "", i
	}
	return s[start:i], i
}

// -----------------------------------------------------------------------------
// Tier 2: Well-Known Conventions (Direct os.Stat, No Unbounded Recursive Walk)
// -----------------------------------------------------------------------------

func (s *projectIconScanner) discoverTier2() (DiscoveredProjectIcon, bool) {
	_, subProjectRoots := s.ensureSubProjectRoots()

	// Root conventions
	if icon, ok := s.tryRelStemExts("icon", "png", "svg", "webp", "ico", "jpg", "jpeg"); ok {
		return icon, true
	}
	if icon, ok := s.tryRelStemExts("logo", "png", "svg", "webp", "ico", "jpg", "jpeg"); ok {
		return icon, true
	}
	if icon, ok := s.tryRelStemExts("app-icon", "png", "svg", "webp"); ok {
		return icon, true
	}
	if icon, ok := s.tryRelStemExts("app_icon", "png", "svg", "webp"); ok {
		return icon, true
	}
	if icon, ok := s.tryRelStemExts("appicon", "png", "svg", "webp"); ok {
		return icon, true
	}
	if icon, ok := s.tryRel("apple-touch-icon.png"); ok {
		return icon, true
	}
	if icon, ok := s.tryRelStemExts("favicon", "png", "svg", "webp", "ico"); ok {
		return icon, true
	}

	// .github/
	if icon, ok := s.tryRelStemExts(".github/logo", "png", "svg", "webp"); ok {
		return icon, true
	}
	if icon, ok := s.tryRelStemExts(".github/icon", "png", "svg", "webp"); ok {
		return icon, true
	}

	// Web / React / Next.js / Angular / Flutter root assets
	webDirect := []string{
		"app/icon.png", "app/icon.svg", "app/icon.webp", "app/icon.ico", "app/icon.jpg", "app/icon.jpeg",
		"src/app/icon.png", "src/app/icon.svg", "src/app/icon.webp", "src/app/icon.ico", "src/app/icon.jpg", "src/app/icon.jpeg",
		"app/apple-icon.png", "app/apple-icon.jpg", "app/apple-icon.jpeg",
		"src/app/apple-icon.png", "src/app/apple-icon.jpg", "src/app/apple-icon.jpeg",
		"app/favicon.ico", "src/app/favicon.ico",
		"public/logo.png", "public/logo.svg", "public/logo.webp",
		"public/icon.png", "public/icon.svg", "public/icon.webp",
		"public/app_icon.png", "public/app_icon.svg", "public/app-icon.png", "public/app-icon.svg", "public/appicon.png", "public/appicon.svg",
		"public/apple-touch-icon.png", "public/apple-touch-icon-precomposed.png",
		"public/logo192.png", "public/logo512.png",
		"public/android-chrome-192x192.png", "public/android-chrome-512x512.png",
		"public/icons/icon-192.png", "public/icons/icon-192x192.png", "public/icons/icon-512.png", "public/icons/icon-512x512.png",
		"public/images/logo.png", "public/images/logo.svg", "public/img/logo.png", "public/img/logo.svg", "public/assets/logo.png", "public/assets/logo.svg",
		"public/favicon.png", "public/favicon.svg", "public/favicon.webp", "public/favicon.ico",
		"static/logo.png", "static/logo.svg", "static/logo.webp",
		"static/icon.png", "static/icon.svg", "static/icon.webp",
		"static/app_icon.png", "static/apple-touch-icon.png",
		"static/favicon.png", "static/favicon.svg", "static/favicon.webp", "static/favicon.ico",
		"src/favicon.png", "src/favicon.svg", "src/favicon.ico",
		"src/assets/logo.png", "src/assets/logo.svg", "src/assets/logo.webp",
		"src/assets/icon.png", "src/assets/icon.svg", "src/assets/icon.webp",
		"src/assets/app_icon.png", "src/assets/app-icon.png", "src/assets/appicon.png",
		"src/assets/images/logo.png", "src/assets/images/logo.svg", "src/assets/imgs/logo.png",
		"assets/logo.png", "assets/logo.svg", "assets/logo.webp",
		"assets/icon.png", "assets/icon.svg", "assets/icon.webp",
		"assets/app_icon.png", "assets/app-icon.png", "assets/appicon.png", "assets/appicon.svg", "assets/appicon.webp",
		"assets/icon/app_icon.png", "assets/icon/app-icon.png", "assets/icon/appicon.png", "assets/icon/icon.png", "assets/icon/logo.png",
		"assets/icons/app_icon.png", "assets/icons/app-icon.png", "assets/icons/appicon.png", "assets/icons/icon.png", "assets/icons/logo.png",
		"assets/images/logo.png", "assets/images/app_icon.png", "assets/images/appicon.png", "assets/images/icon.png",
		"images/logo.png", "images/logo.svg", "images/logo.webp",
		"img/logo.png", "img/logo.svg", "img/logo.webp",
		"web/icons/Icon-192.png", "web/icons/Icon-512.png", "web/apple-touch-icon.png",
		"web/favicon.png", "web/favicon.svg", "web/favicon.ico",
	}
	for _, rel := range webDirect {
		if icon, ok := s.tryRel(rel); ok {
			return icon, true
		}
	}

	// Desktop / Native / KMP Compose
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
		"composeApp/src/commonMain/composeResources/drawable/app_icon.png",
		"composeApp/src/commonMain/composeResources/drawable/app_icon.svg",
		"composeApp/src/commonMain/composeResources/drawable/appicon.png",
		"composeApp/src/commonMain/composeResources/drawable/icon.png",
		"composeApp/src/commonMain/composeResources/drawable/logo.png",
		"composeApp/src/desktopMain/resources/icon.png",
		"composeApp/src/desktopMain/resources/icon.ico",
		"composeApp/src/desktopMain/resources/icon.icns",
		"composeApp/src/desktopMain/resources/app_icon.png",
	}
	for _, rel := range desktopDirect {
		if icon, ok := s.tryRel(rel); ok {
			return icon, true
		}
	}

	// Sub-project Web / React / Next.js / Flutter / Desktop assets (e.g. mobile/, frontend/, site/, userWeb/, adminWeb/, apps/*)
	subProjectAssetPaths := []string{
		"app/icon.png", "app/icon.svg", "app/icon.webp", "app/icon.ico",
		"src/app/icon.png", "src/app/icon.svg", "src/app/icon.webp", "src/app/icon.ico",
		"app/apple-icon.png", "src/app/apple-icon.png",
		"public/logo.png", "public/logo.svg", "public/logo.webp",
		"public/icon.png", "public/icon.svg", "public/icon.webp",
		"public/app_icon.png", "public/app-icon.png", "public/appicon.png",
		"public/apple-touch-icon.png",
		"public/logo192.png", "public/logo512.png",
		"public/android-chrome-192x192.png", "public/android-chrome-512x512.png",
		"public/icons/icon-192.png", "public/icons/icon-512.png",
		"public/images/logo.png", "public/images/logo.svg",
		"public/favicon.png", "public/favicon.svg", "public/favicon.webp", "public/favicon.ico",
		"static/logo.png", "static/logo.svg", "static/icon.png", "static/favicon.png", "static/favicon.svg", "static/favicon.ico",
		"app/favicon.ico", "src/app/favicon.ico", "src/favicon.png", "src/favicon.svg", "src/favicon.ico",
		"assets/appicon.png", "assets/appicon.svg", "assets/appicon.webp",
		"assets/app_icon.png", "assets/app-icon.png",
		"assets/logo.png", "assets/logo.svg", "assets/logo.webp",
		"assets/icon.png", "assets/icon.svg", "assets/icon.webp",
		"assets/icon/app_icon.png", "assets/icon/app-icon.png", "assets/icon/appicon.png", "assets/icon/icon.png", "assets/icon/logo.png",
		"assets/icons/app_icon.png", "assets/icons/app-icon.png", "assets/icons/appicon.png", "assets/icons/icon.png", "assets/icons/logo.png",
		"assets/images/logo.png", "assets/images/app_icon.png", "assets/images/appicon.png", "assets/images/icon.png",
		"src/assets/logo.png", "src/assets/logo.svg", "src/assets/icon.png", "src/assets/icon.svg",
		"src/assets/images/logo.png", "src/assets/images/logo-universal.png",
		"resources/icon.png", "resources/icon.svg", "resources/icon.ico",
		"Assets/AppLogo.png", "Assets/AppIcon.png", "Assets/AppIcon.ico",
		"web/icons/Icon-192.png", "web/icons/Icon-512.png", "web/favicon.png", "web/favicon.svg", "web/favicon.ico",
		"windows/runner/resources/app_icon.ico",
	}
	for _, subRoot := range subProjectRoots {
		prefix := subRoot + "/"
		for _, rel := range subProjectAssetPaths {
			if icon, ok := s.tryRel(prefix + rel); ok {
				return icon, true
			}
		}
	}

	// Mobile & Apple native:
	// Android modules (Kotlin/Gradle app/, KMP androidApp/ & composeApp/, Flutter android/app/,
	// plus sub-projects such as mobile/android/app/ & apps/mobile/androidApp/) — supports
	// AndroidManifest.xml android:icon, PNG/WebP mipmaps, and Adaptive Icon / VectorDrawable XML.
	androidModuleRoots := []string{
		"app/src/main",
		"androidApp/src/main",
		"composeApp/src/androidMain",
		"android/app/src/main",
	}
	for _, subRoot := range subProjectRoots {
		androidModuleRoots = append(androidModuleRoots,
			subRoot+"/android/app/src/main",
			subRoot+"/androidApp/src/main",
			subRoot+"/app/src/main",
			subRoot+"/composeApp/src/androidMain",
		)
	}
	for _, modRel := range androidModuleRoots {
		if icon, ok := s.tryAndroidModuleIcon(modRel); ok {
			return icon, true
		}
	}

	appleBases := []string{"ios", "macos", "apps/mobile/iosApp"}
	for _, subRoot := range subProjectRoots {
		appleBases = append(appleBases, subRoot+"/ios", subRoot+"/macos", subRoot+"/iosApp")
	}
	for _, appleBase := range appleBases {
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
				"public/logo", "public/icon", "public/app_icon", "public/appicon", "public/favicon",
				"resources/icon", "resources/logo", "Resources/AppLogo", "Resources/AppIcon",
				"assets/logo", "assets/icon", "assets/app_icon", "assets/appicon",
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
	// Support common Web framework asset base-path placeholders cleanly:
	// Create React App (%PUBLIC_URL%), SvelteKit (%sveltekit.assets%), Vite (%BASE_URL%), Vue CLI (<%= BASE_URL %>).
	for _, prefix := range []string{
		"%PUBLIC_URL%",
		"%sveltekit.assets%",
		"%BASE_URL%",
		"<%= BASE_URL %>",
		"<%=BASE_URL%>",
	} {
		if strings.HasPrefix(s, prefix) {
			s = strings.TrimPrefix(s, prefix)
			if s == "" {
				return ""
			}
			if !strings.HasPrefix(s, "/") {
				s = "/" + s
			}
			break
		}
	}
	if strings.HasPrefix(s, "%") || strings.HasPrefix(s, "<%") {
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

func resolveWebAssetPaths(evalRoot, projectBase, manifestDir, ref string) []string {
	if projectBase == "" {
		projectBase = evalRoot
	}
	norm := strings.ReplaceAll(ref, "\\", "/")
	var candidates []string
	add := func(p string) {
		for _, existing := range candidates {
			if existing == p {
				return
			}
		}
		candidates = append(candidates, p)
	}
	if strings.HasPrefix(norm, "/") {
		rel := filepath.FromSlash(strings.TrimLeft(norm, "/"))
		if rel == "" {
			return nil
		}
		add(filepath.Join(projectBase, "public", rel))
		add(filepath.Join(manifestDir, "public", rel))
		add(filepath.Join(projectBase, "static", rel))
		add(filepath.Join(manifestDir, "static", rel))
		add(filepath.Join(manifestDir, rel))
		add(filepath.Join(projectBase, rel))
		if projectBase != evalRoot {
			add(filepath.Join(evalRoot, "public", rel))
			add(filepath.Join(evalRoot, "static", rel))
			add(filepath.Join(evalRoot, rel))
		}
		return candidates
	}
	rel := filepath.FromSlash(norm)
	add(filepath.Join(manifestDir, rel))
	add(filepath.Join(projectBase, "public", rel))
	add(filepath.Join(manifestDir, "public", rel))
	add(filepath.Join(projectBase, "static", rel))
	add(filepath.Join(projectBase, rel))
	if projectBase != evalRoot {
		add(filepath.Join(evalRoot, "public", rel))
		add(filepath.Join(evalRoot, "static", rel))
		add(filepath.Join(evalRoot, rel))
	}
	return candidates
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
	// Skip fast path for XML icons (e.g. Android adaptive-icon referencing separate
	// foreground/background/colors XMLs) so edits to referenced layer files refresh.
	if prev.IconHash != "" && prev.IconSource != "" && !strings.HasSuffix(strings.ToLower(prev.IconSource), ".xml") {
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
