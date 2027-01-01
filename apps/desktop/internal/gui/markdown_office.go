package gui

import (
	"context"
	"encoding/base64"
	"fmt"
	"html"
	"math"
	"net/url"
	"os"
	"path"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
	"unsafe"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/office"
	"github.com/xinghe98/skein/pkg/protocol"
	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"
)

const (
	markdownImageCacheMaxEntries      = 32
	markdownMaxImageBytes             = 8 * 1024 * 1024 // 8 MiB
	markdownTableBlockCacheMaxEntries = 128
	markdownInlineImageMaxDecodeSide  = 1600
	markdownInlineImageInitialCap     = 8
	markdownMaxCustomQuoteDepth       = 6
	markdownTableFullMarkdownCellCap  = 40
	markdownTableNestedViewCap        = 64
	markdownTableMeasureRowCap        = 40
	markdownTableWindowThreshold      = 20
	markdownTableInitialRows          = 12
	markdownTableStepRows             = 40
	markdownTableMaxInlineRows        = 120
	markdownTableMinColWidth          = 48
	markdownTableMaxColWidth          = 300
	markdownTableWideColWidth         = 520
)

type markdownTextCacheKey struct {
	length int
	hash   uint64
}

type markdownPtrKey struct {
	ptr    *byte
	length int
}

func hashMarkdownTextKey(src string) markdownTextCacheKey {
	var h uint64 = 14695981039346656037 // FNV-1a 64-bit offset basis
	for i := 0; i < len(src); i++ {
		h ^= uint64(src[i])
		h *= 1099511628211
	}
	return markdownTextCacheKey{length: len(src), hash: h}
}

func makeMarkdownPtrKey(src string) markdownPtrKey {
	return markdownPtrKey{ptr: unsafe.StringData(src), length: len(src)}
}

type markdownTableBlockCacheEntry struct {
	ptrKey markdownPtrKey
	src    string
	tables []protocol.MarkdownTable
}

// markdownTableBlockCache memoizes GFM table extraction for custom table blocks
// so reactive redraws never re-parse unchanged Markdown tables.
type markdownTableBlockCache struct {
	mu         sync.Mutex
	maxEntries int
	entries    map[markdownTextCacheKey]*markdownTableBlockCacheEntry
	byPtr      map[markdownPtrKey]*markdownTableBlockCacheEntry
	order      []markdownTextCacheKey
	hits       uint64
	misses     uint64
}

func newMarkdownTableBlockCache(maxEntries int) *markdownTableBlockCache {
	if maxEntries <= 0 {
		maxEntries = markdownTableBlockCacheMaxEntries
	}
	return &markdownTableBlockCache{
		maxEntries: maxEntries,
		entries:    make(map[markdownTextCacheKey]*markdownTableBlockCacheEntry, maxEntries),
		byPtr:      make(map[markdownPtrKey]*markdownTableBlockCacheEntry, maxEntries),
		order:      make([]markdownTextCacheKey, 0, maxEntries),
	}
}

func (c *markdownTableBlockCache) GetOrExtract(src string) []protocol.MarkdownTable {
	if src == "" {
		return nil
	}
	if c == nil {
		return client.ExtractMarkdownTables(src)
	}
	pk := makeMarkdownPtrKey(src)

	c.mu.Lock()
	if e := c.byPtr[pk]; e != nil {
		c.hits++
		tables := e.tables
		c.mu.Unlock()
		return tables
	}
	c.mu.Unlock()

	key := hashMarkdownTextKey(src)

	c.mu.Lock()
	if e := c.entries[key]; e != nil && e.src == src {
		c.hits++
		tables := e.tables
		c.mu.Unlock()
		return tables
	}
	c.mu.Unlock()

	tables := client.ExtractMarkdownTables(src)
	entry := &markdownTableBlockCacheEntry{
		ptrKey: pk,
		src:    src,
		tables: tables,
	}

	c.mu.Lock()
	c.misses++
	maxN := c.maxEntries
	if maxN <= 0 {
		maxN = markdownTableBlockCacheMaxEntries
	}
	if prev, exists := c.entries[key]; exists {
		if prev != nil && c.byPtr[prev.ptrKey] == prev {
			delete(c.byPtr, prev.ptrKey)
		}
		c.entries[key] = entry
		c.byPtr[pk] = entry
	} else {
		for len(c.entries) >= maxN && len(c.order) > 0 {
			evictKey := c.order[0]
			c.order = c.order[1:]
			if evicted, ok := c.entries[evictKey]; ok {
				if evicted != nil && c.byPtr[evicted.ptrKey] == evicted {
					delete(c.byPtr, evicted.ptrKey)
				}
				delete(c.entries, evictKey)
			}
		}
		if cap(c.order) > 4*maxN && len(c.order) <= maxN {
			c.order = append([]markdownTextCacheKey(nil), c.order...)
		}
		c.entries[key] = entry
		c.byPtr[pk] = entry
		c.order = append(c.order, key)
	}
	c.mu.Unlock()
	return tables
}

func (app *App) cachedMarkdownTables(tableSrc string) []protocol.MarkdownTable {
	if tableSrc == "" {
		return nil
	}
	if app == nil {
		return client.ExtractMarkdownTables(tableSrc)
	}
	if app.mdTableCache == nil {
		app.mdTableCache = newMarkdownTableBlockCache(markdownTableBlockCacheMaxEntries)
	}
	return app.mdTableCache.GetOrExtract(tableSrc)
}

type markdownImageCacheEntry struct {
	key string
	img ui.ImageSource
}

type markdownImageScopeSnapshot struct {
	valid            bool
	hostID           string
	resolvedPoolHost string
	projID           string
	wtID             string
	scopeRoot        string
	wtRoot           string
	projRoot         string
	previewBaseDir   string
	isLocal          bool
	linkIdx          *markdownLinkIndex
}

type markdownImageCache struct {
	mu         sync.Mutex
	maxEntries int
	entries    []markdownImageCacheEntry
	scope      markdownImageScopeSnapshot
}

func (c *markdownImageCache) SetScope(s markdownImageScopeSnapshot) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.scope = s
	c.mu.Unlock()
}

func (c *markdownImageCache) Scope() (markdownImageScopeSnapshot, bool) {
	if c == nil {
		return markdownImageScopeSnapshot{}, false
	}
	c.mu.Lock()
	s := c.scope
	c.mu.Unlock()
	return s, s.valid
}

func newMarkdownImageCache(maxEntries int) *markdownImageCache {
	if maxEntries <= 0 {
		maxEntries = markdownImageCacheMaxEntries
	}
	return &markdownImageCache{
		maxEntries: maxEntries,
		entries:    make([]markdownImageCacheEntry, 0, maxEntries),
	}
}

func (c *markdownImageCache) Get(key string) (ui.ImageSource, bool) {
	if c == nil || key == "" {
		return nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range c.entries {
		if c.entries[i].key == key {
			hit := c.entries[i]
			if i > 0 {
				copy(c.entries[1:i+1], c.entries[0:i])
				c.entries[0] = hit
			}
			return hit.img, true
		}
	}
	return nil, false
}

func (c *markdownImageCache) Put(key string, img ui.ImageSource) {
	if c == nil || key == "" || img == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range c.entries {
		if c.entries[i].key == key {
			c.entries[i].img = img
			if i > 0 {
				hit := c.entries[i]
				copy(c.entries[1:i+1], c.entries[0:i])
				c.entries[0] = hit
			}
			return
		}
	}
	maxN := c.maxEntries
	if maxN <= 0 {
		maxN = markdownImageCacheMaxEntries
	}
	if len(c.entries) >= maxN {
		c.entries = c.entries[:maxN-1]
	}
	c.entries = append([]markdownImageCacheEntry{{key: key, img: img}}, c.entries...)
}

func (c *markdownImageCache) Clear() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.entries = c.entries[:0]
	c.mu.Unlock()
}

func (c *markdownImageCache) IsEmpty() bool {
	if c == nil {
		return true
	}
	c.mu.Lock()
	empty := len(c.entries) == 0
	c.mu.Unlock()
	return empty
}

type markdownImageTarget struct {
	hostID           string
	resolvedPoolHost string
	projID           string
	wtID             string
	fetchPath        string
	previewTarget    string
	isLocalFile      bool
	localAbsPath     string
	isDataURI        bool
	dataURIExt       string
	cacheKeyBase     string
}

func previewMarkdownBaseDir(previewPath string) string {
	p := cleanSlashPath(previewPath)
	if p == "" {
		return ""
	}
	dir := path.Dir(p)
	if dir == "" || dir == "." || dir == "/" {
		return ""
	}
	return dir
}

func joinPreviewBaseDir(baseDir, relNorm string) string {
	base := cleanSlashPath(baseDir)
	if base == "" {
		return relNorm
	}
	if hasWindowsDrivePrefix(base) {
		drive := base[:2]
		rest := base[2:]
		joined := path.Clean(rest + "/" + relNorm)
		if !strings.HasPrefix(joined, "/") {
			joined = "/" + joined
		}
		return drive + joined
	}
	if strings.HasPrefix(base, "/") {
		return path.Clean(base + "/" + relNorm)
	}
	return path.Clean(base + "/" + relNorm)
}

func isSupportedInlineDataImageURI(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) < 12 || !strings.HasPrefix(strings.ToLower(trimmed), "data:") {
		return false
	}
	comma := strings.IndexByte(trimmed, ',')
	if comma <= 5 {
		return false
	}
	meta := strings.ToLower(strings.TrimSpace(trimmed[5:comma]))
	semi := strings.IndexByte(meta, ';')
	mimeType := meta
	if semi >= 0 {
		mimeType = strings.TrimSpace(meta[:semi])
	}
	switch mimeType {
	case "image/png", "image/jpeg", "image/jpg", "image/gif", "image/webp", "image/bmp", "image/svg+xml":
		return true
	default:
		return false
	}
}

func parseInlineDataImageURI(raw string) (extHint string, data []byte, err error) {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) < 12 || !strings.HasPrefix(strings.ToLower(trimmed), "data:") {
		return "", nil, fmt.Errorf("invalid data URI")
	}
	comma := strings.IndexByte(trimmed, ',')
	if comma <= 5 {
		return "", nil, fmt.Errorf("malformed data URI")
	}
	meta := strings.TrimSpace(trimmed[5:comma])
	payload := trimmed[comma+1:]
	if len(payload) == 0 {
		return "", nil, fmt.Errorf("empty data URI image")
	}
	if len(payload) > markdownMaxImageBytes*2 {
		return "", nil, fmt.Errorf("data URI image exceeds size limit")
	}

	parts := strings.Split(meta, ";")
	mimeType := strings.ToLower(strings.TrimSpace(parts[0]))
	isBase64 := false
	for _, p := range parts[1:] {
		if strings.EqualFold(strings.TrimSpace(p), "base64") {
			isBase64 = true
		}
	}

	switch mimeType {
	case "image/png":
		extHint = ".png"
	case "image/jpeg", "image/jpg":
		extHint = ".jpg"
	case "image/gif":
		extHint = ".gif"
	case "image/webp":
		extHint = ".webp"
	case "image/bmp":
		extHint = ".bmp"
	case "image/svg+xml":
		extHint = ".svg"
	default:
		return "", nil, fmt.Errorf("unsupported data URI media type")
	}

	if isBase64 {
		cleaned := strings.Map(func(r rune) rune {
			if r == ' ' || r == '\t' || r == '\r' || r == '\n' {
				return -1
			}
			return r
		}, payload)
		if decoded, dErr := base64.StdEncoding.DecodeString(cleaned); dErr == nil {
			data = decoded
		} else if decodedRaw, rawErr := base64.RawStdEncoding.DecodeString(strings.TrimRight(cleaned, "=")); rawErr == nil {
			data = decodedRaw
		} else {
			return "", nil, fmt.Errorf("invalid base64 image data")
		}
	} else if mimeType == "image/svg+xml" {
		if unescaped, uErr := url.PathUnescape(payload); uErr == nil {
			data = []byte(unescaped)
		} else {
			data = []byte(safePercentDecode(payload))
		}
	} else {
		return "", nil, fmt.Errorf("non-base64 raster data URI unsupported")
	}

	if len(data) == 0 {
		return "", nil, fmt.Errorf("empty image payload")
	}
	if len(data) > markdownMaxImageBytes {
		return "", nil, fmt.Errorf("image exceeds size limit")
	}
	return extHint, data, nil
}

func hasDotDotSegment(p string) bool {
	for _, seg := range strings.Split(strings.ReplaceAll(p, `\`, "/"), "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}

func isMarkdownInlineImageExt(p string) bool {
	return protocol.IsPreviewableOrVectorImageExt(p)
}

func desktopImageRefDedupKey(normPath string) string {
	cleaned := strings.TrimPrefix(strings.TrimSpace(normPath), "./")
	if len(cleaned) >= 2 && isASCIIAlpha(cleaned[0]) && cleaned[1] == ':' {
		return strings.ToLower(cleaned)
	}
	return cleaned
}

func decodeMarkdownImageBytes(data []byte, pathHint string) (ui.ImageSource, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("empty image payload")
	}
	if strings.EqualFold(path.Ext(strings.ReplaceAll(strings.TrimSpace(pathHint), `\`, "/")), ".svg") {
		if svg, err := ui.ParseSVG(data); err == nil && svg != nil {
			if w, h := svg.Size(); w > 0 && h > 0 {
				return svg, nil
			}
		}
		return nil, fmt.Errorf("invalid SVG image")
	}
	if bmp, err := ui.DecodeBitmapScaled(data, markdownInlineImageMaxDecodeSide); err == nil && bmp != nil {
		return bmp, nil
	}
	return ui.DecodeImage(data)
}

func (app *App) captureMarkdownImageScopeSnapshot() markdownImageScopeSnapshot {
	return app.captureMarkdownImageScopeSnapshotWithBaseDir("")
}

func (app *App) captureMarkdownImageScopeSnapshotWithBaseDir(previewBaseDir string) markdownImageScopeSnapshot {
	hostID, projID, wtID, scopeRoot, isLocal := app.resolveWorkspaceScope()
	idx := app.ensureMarkdownLinkIndex()
	wtRoot, projRoot := "", ""
	if idx != nil {
		wtRoot = idx.worktreeRoot
		projRoot = idx.projectRoot
	}
	if wtRoot == "" {
		wtRoot = scopeRoot
	}
	resolvedHost := ""
	if !isLocal && app.pool != nil && app.hasLivePoolHost(hostID) {
		resolvedHost = app.resolvePoolHostID(hostID)
	}
	snap := markdownImageScopeSnapshot{
		valid:            true,
		hostID:           hostID,
		resolvedPoolHost: resolvedHost,
		projID:           projID,
		wtID:             wtID,
		scopeRoot:        scopeRoot,
		wtRoot:           wtRoot,
		projRoot:         projRoot,
		previewBaseDir:   cleanSlashPath(previewBaseDir),
		isLocal:          isLocal,
		linkIdx:          idx,
	}
	if app.mdImageCache != nil && previewBaseDir == "" {
		app.mdImageCache.SetScope(snap)
	} else if app.mdImageCache != nil {
		if _, hasExisting := app.mdImageCache.Scope(); !hasExisting {
			app.mdImageCache.SetScope(snap)
		}
	}
	return snap
}

func resolveMarkdownImageTargetWithScope(rawURL string, snap markdownImageScopeSnapshot) (markdownImageTarget, error) {
	raw := strings.TrimSpace(rawURL)
	if raw == "" {
		return markdownImageTarget{}, fmt.Errorf("empty image path")
	}
	if strings.HasPrefix(strings.ToLower(raw), "data:") {
		extHint, _, err := parseInlineDataImageURI(raw)
		if err != nil {
			return markdownImageTarget{}, err
		}
		key := fmt.Sprintf("data|%d|%x", len(raw), hashMarkdownTextKey(raw).hash)
		return markdownImageTarget{
			fetchPath:     "image" + extHint,
			previewTarget: raw,
			isDataURI:     true,
			dataURIExt:    extHint,
			cacheKeyBase:  key,
		}, nil
	}
	if hasNonFileURIScheme(raw) {
		return markdownImageTarget{}, fmt.Errorf("external image URLs are blocked")
	}
	norm, ok := protocol.NormalizeImageReferenceURL(raw)
	if !ok {
		return markdownImageTarget{}, fmt.Errorf("invalid or blocked image URL")
	}

	// Resolve relative paths (including safe ../ staying within workspace root)
	// against previewBaseDir when rendering a Markdown document inside Preview Drawer.
	previewResolved := ""
	if snap.previewBaseDir != "" && !isSlashAbsPath(norm) {
		joined := joinPreviewBaseDir(snap.previewBaseDir, norm)
		if !isSlashAbsPath(joined) && hasDotDotSegment(joined) {
			return markdownImageTarget{}, fmt.Errorf("image path escapes workspace")
		}
		previewResolved = joined
	} else if hasDotDotSegment(norm) {
		return markdownImageTarget{}, fmt.Errorf("image path escapes workspace")
	}

	hostID, projID, wtID, scopeRoot, isLocal := snap.hostID, snap.projID, snap.wtID, snap.scopeRoot, snap.isLocal
	wtRoot, projRoot := snap.wtRoot, snap.projRoot
	if wtRoot == "" {
		wtRoot = scopeRoot
	}

	matchedRel := ""
	if !isSlashAbsPath(norm) && !hasDotDotSegment(norm) && snap.linkIdx != nil {
		if parsed, ok := parseMarkdownFileLinkCore(raw, snap.linkIdx.worktreeRoot, snap.linkIdx.projectRoot, snap.linkIdx.diffIdx.match, snap.linkIdx.wtIdx.match); ok &&
			(parsed.MatchedDiffIdx >= 0 || parsed.MatchedWorktreePath != "") &&
			parsed.RelativePath != "" && !hasDotDotSegment(parsed.RelativePath) {
			matchedRel = strings.TrimPrefix(parsed.RelativePath, "./")
		}
	}

	if isLocal {
		var roots []string
		addRoot := func(r string) {
			r = strings.TrimSpace(r)
			if r == "" {
				return
			}
			cleanR := cleanSlashPath(r)
			for _, prev := range roots {
				if strings.EqualFold(cleanSlashPath(prev), cleanR) {
					return
				}
			}
			roots = append(roots, r)
		}
		addRoot(wtRoot)
		addRoot(scopeRoot)
		addRoot(projRoot)

		var candidates []string
		addCand := func(c string) {
			c = strings.TrimSpace(c)
			if c == "" {
				return
			}
			for _, prev := range candidates {
				if strings.EqualFold(prev, c) {
					return
				}
			}
			candidates = append(candidates, c)
		}
		if previewResolved != "" {
			addCand(previewResolved)
		}
		if !hasDotDotSegment(norm) {
			addCand(norm)
		}
		if matchedRel != "" && !strings.EqualFold(matchedRel, strings.TrimPrefix(norm, "./")) {
			addCand(matchedRel)
		}

		var fallbackTarget markdownImageTarget
		var hasFallback bool
		var lastErr error

		tryResolve := func(root, cand string) (markdownImageTarget, bool, error) {
			absPath, displaySlash, _, err := office.ResolveReadableImagePath(root, cand)
			if err != nil {
				return markdownImageTarget{}, false, err
			}
			t := markdownImageTarget{
				hostID:        hostID,
				projID:        projID,
				wtID:          wtID,
				fetchPath:     displaySlash,
				previewTarget: displaySlash,
				isLocalFile:   true,
				localAbsPath:  absPath,
				cacheKeyBase:  "local|" + absPath,
			}
			if fi, sErr := os.Stat(absPath); sErr == nil && !fi.IsDir() {
				return t, true, nil
			}
			return t, false, nil
		}

		for _, cand := range candidates {
			if len(roots) == 0 {
				t, exists, err := tryResolve("", cand)
				if err != nil {
					lastErr = err
					continue
				}
				if exists {
					return t, nil
				}
				if !hasFallback {
					fallbackTarget, hasFallback = t, true
				}
				continue
			}
			for _, root := range roots {
				t, exists, err := tryResolve(root, cand)
				if err != nil {
					lastErr = err
					continue
				}
				if exists {
					return t, nil
				}
				if !hasFallback {
					fallbackTarget, hasFallback = t, true
				}
			}
		}
		if hasFallback {
			return fallbackTarget, nil
		}
		if lastErr != nil {
			return markdownImageTarget{}, lastErr
		}
		return markdownImageTarget{}, fmt.Errorf("image path outside workspace root")
	}

	// Remote host via pool.
	var fetchPath string
	if isSlashAbsPath(norm) {
		switch {
		case wtRoot != "" && func() bool {
			r, ok := stripWorkspaceRootPrefix(norm, wtRoot)
			if ok {
				fetchPath = r
			}
			return ok
		}():
		case scopeRoot != "" && func() bool {
			r, ok := stripWorkspaceRootPrefix(norm, scopeRoot)
			if ok {
				fetchPath = r
			}
			return ok
		}():
		case projRoot != "" && func() bool {
			r, ok := stripWorkspaceRootPrefix(norm, projRoot)
			if ok {
				fetchPath = r
			}
			return ok
		}():
		default:
			if protocol.IsAgentArtifactSubpath(norm) && isMarkdownInlineImageExt(norm) {
				fetchPath = norm
			} else {
				return markdownImageTarget{}, fmt.Errorf("remote image path must be workspace-relative")
			}
		}
		if hasDotDotSegment(fetchPath) {
			return markdownImageTarget{}, fmt.Errorf("image path escapes workspace")
		}
		if !isSlashAbsPath(fetchPath) {
			fetchPath = strings.TrimPrefix(fetchPath, "./")
		}
	} else if previewResolved != "" {
		if hasDotDotSegment(previewResolved) {
			return markdownImageTarget{}, fmt.Errorf("image path escapes workspace")
		}
		fetchPath = strings.TrimPrefix(previewResolved, "./")
	} else {
		fetchPath = strings.TrimPrefix(norm, "./")
		if matchedRel != "" {
			fetchPath = matchedRel
		}
	}
	if fetchPath == "" {
		return markdownImageTarget{}, fmt.Errorf("invalid image path")
	}

	return markdownImageTarget{
		hostID:           hostID,
		resolvedPoolHost: snap.resolvedPoolHost,
		projID:           projID,
		wtID:             wtID,
		fetchPath:        fetchPath,
		previewTarget:    fetchPath,
		isLocalFile:      false,
		cacheKeyBase:     fmt.Sprintf("remote|%s|%s|%s|%s", snap.resolvedPoolHost, projID, wtID, fetchPath),
	}, nil
}

func (app *App) resolveMarkdownImageTargetSpec(rawURL string) (markdownImageTarget, error) {
	return app.resolveMarkdownImageTargetSpecWithBaseDir(rawURL, "")
}

func (app *App) resolveMarkdownImageTargetSpecWithBaseDir(rawURL, previewBaseDir string) (markdownImageTarget, error) {
	snap := app.captureMarkdownImageScopeSnapshotWithBaseDir(previewBaseDir)
	return resolveMarkdownImageTargetWithScope(rawURL, snap)
}

// loadMarkdownImageAsyncSafe is wired to markdown.Options.LoadImage (invoked by
// MyGo on a background goroutine). It reads the mutex-protected workspace scope
// snapshot captured on the UI thread so concurrent renders never race on UI state.
func (app *App) loadMarkdownImageAsyncSafe(rawURL string) (ui.ImageSource, error) {
	return app.loadMarkdownImageAsyncSafeWithBaseDir(rawURL, "")
}

func (app *App) loadMarkdownImageAsyncSafeWithBaseDir(rawURL, previewBaseDir string) (ui.ImageSource, error) {
	if app == nil {
		return nil, fmt.Errorf("app unavailable")
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(rawURL)), "data:") {
		target, err := resolveMarkdownImageTargetWithScope(rawURL, markdownImageScopeSnapshot{valid: true})
		if err != nil {
			return nil, err
		}
		return app.loadResolvedMarkdownImage(target)
	}
	if app.mdImageCache != nil {
		if snap, ok := app.mdImageCache.Scope(); ok {
			if previewBaseDir != "" {
				snap.previewBaseDir = cleanSlashPath(previewBaseDir)
			}
			target, err := resolveMarkdownImageTargetWithScope(rawURL, snap)
			if err != nil {
				return nil, err
			}
			return app.loadResolvedMarkdownImage(target)
		}
	}
	return nil, fmt.Errorf("workspace scope not initialized")
}

// resolveMarkdownImageTarget resolves rawURL into fetch/preview targets for the
// active local or remote workspace scope while rejecting external URLs and
// workspace-escaping traversals.
func (app *App) resolveMarkdownImageTarget(rawURL string) (fetchPath string, previewTarget string, isLocalFile bool, localAbsPath string, ok bool) {
	t, err := app.resolveMarkdownImageTargetSpec(rawURL)
	if err != nil {
		return "", "", false, "", false
	}
	return t.fetchPath, t.previewTarget, t.isLocalFile, t.localAbsPath, true
}

func (app *App) peekCachedMarkdownImage(target markdownImageTarget) (ui.ImageSource, bool) {
	if app == nil || app.mdImageCache == nil || app.mdImageCache.IsEmpty() {
		return nil, false
	}
	if target.isDataURI {
		return app.mdImageCache.Get(target.cacheKeyBase)
	}
	if target.isLocalFile {
		fi, err := os.Stat(target.localAbsPath)
		if err != nil || fi.IsDir() || fi.Size() > markdownMaxImageBytes {
			return nil, false
		}
		cacheKey := fmt.Sprintf("%s|%d|%d", target.cacheKeyBase, fi.ModTime().UnixNano(), fi.Size())
		return app.mdImageCache.Get(cacheKey)
	}
	if target.resolvedPoolHost == "" {
		return nil, false
	}
	return app.mdImageCache.Get(target.cacheKeyBase)
}

func (app *App) loadResolvedMarkdownImage(target markdownImageTarget) (ui.ImageSource, error) {
	if target.isDataURI {
		if app.mdImageCache != nil {
			if cached, ok := app.mdImageCache.Get(target.cacheKeyBase); ok {
				return cached, nil
			}
		}
		extHint, data, err := parseInlineDataImageURI(target.previewTarget)
		if err != nil {
			return nil, err
		}
		img, err := decodeMarkdownImageBytes(data, "inline"+extHint)
		if err != nil {
			return nil, err
		}
		if app.mdImageCache != nil {
			app.mdImageCache.Put(target.cacheKeyBase, img)
		}
		return img, nil
	}
	if target.isLocalFile {
		fi, err := os.Stat(target.localAbsPath)
		if err != nil {
			return nil, err
		}
		if fi.IsDir() || fi.Size() > markdownMaxImageBytes {
			return nil, fmt.Errorf("image exceeds size limit")
		}
		cacheKey := fmt.Sprintf("%s|%d|%d", target.cacheKeyBase, fi.ModTime().UnixNano(), fi.Size())
		if app.mdImageCache != nil {
			if cached, ok := app.mdImageCache.Get(cacheKey); ok {
				return cached, nil
			}
		}
		data, err := os.ReadFile(target.localAbsPath)
		if err != nil {
			return nil, err
		}
		if len(data) > markdownMaxImageBytes {
			return nil, fmt.Errorf("image exceeds size limit")
		}
		img, err := decodeMarkdownImageBytes(data, target.localAbsPath)
		if err != nil {
			return nil, err
		}
		if app.mdImageCache != nil {
			app.mdImageCache.Put(cacheKey, img)
		}
		return img, nil
	}

	if app.pool == nil || target.resolvedPoolHost == "" {
		return nil, fmt.Errorf("remote host unavailable")
	}
	if app.mdImageCache != nil {
		if cached, ok := app.mdImageCache.Get(target.cacheKeyBase); ok {
			return cached, nil
		}
	}
	baseCtx := app.bgCtx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	ctx, cancel := context.WithTimeout(baseCtx, 15*time.Second)
	defer cancel()
	data, _, err := app.pool.ReadWorkspaceFileAll(ctx, target.resolvedPoolHost, target.projID, target.wtID, target.fetchPath, markdownMaxImageBytes+1)
	if err != nil {
		return nil, err
	}
	if len(data) > markdownMaxImageBytes {
		return nil, fmt.Errorf("remote image exceeds size limit")
	}
	img, err := decodeMarkdownImageBytes(data, target.fetchPath)
	if err != nil {
		return nil, err
	}
	if app.mdImageCache != nil {
		app.mdImageCache.Put(target.cacheKeyBase, img)
	}
	return img, nil
}

// loadMarkdownImage resolves workspace-local, allowed agent-brain, offline
// data-URI, and remote-workspace image references for inline Markdown rendering
// while strictly blocking external HTTP requests and workspace path traversal.
func (app *App) loadMarkdownImage(rawURL string) (ui.ImageSource, error) {
	target, err := app.resolveMarkdownImageTargetSpec(rawURL)
	if err != nil {
		return nil, err
	}
	return app.loadResolvedMarkdownImage(target)
}

type inlineImageLoadState struct {
	done   bool
	src    ui.ImageSource
	target markdownImageTarget
	err    string
}

func (app *App) useMarkdownImage(rawURL string) *ui.Signal[inlineImageLoadState] {
	return app.useMarkdownImageWithBaseDir(rawURL, "")
}

func (app *App) useMarkdownImageWithBaseDir(rawURL, previewBaseDir string) *ui.Signal[inlineImageLoadState] {
	target, err := app.resolveMarkdownImageTargetSpecWithBaseDir(rawURL, previewBaseDir)
	if err != nil {
		return ui.NewSignal(inlineImageLoadState{done: true, err: err.Error()})
	}
	if cached, ok := app.peekCachedMarkdownImage(target); ok {
		return ui.NewSignal(inlineImageLoadState{done: true, src: cached, target: target})
	}
	if target.isDataURI {
		src, loadErr := app.loadResolvedMarkdownImage(target)
		next := inlineImageLoadState{done: true, src: src, target: target}
		if loadErr != nil {
			next.err = loadErr.Error()
		}
		return ui.NewSignal(next)
	}
	sig := ui.NewSignal(inlineImageLoadState{target: target})
	c := ui.Current()
	alive := true
	ui.OnCleanup(func() { alive = false })
	app.bgWG.Add(1)
	go func() {
		defer app.bgWG.Done()
		src, loadErr := app.loadResolvedMarkdownImage(target)
		next := inlineImageLoadState{done: true, src: src, target: target}
		if loadErr != nil {
			next.err = loadErr.Error()
		}
		if c != nil {
			c.Post(func() {
				if alive {
					sig.Set(next)
				}
			})
		}
	}()
	return sig
}

func inlineImageCardCaption(ref protocol.MarkdownImageRef) string {
	alt := strings.TrimSpace(ref.Alt)
	if alt != "" {
		return alt
	}
	if ref.NormalizedPath != "" {
		return path.Base(ref.NormalizedPath)
	}
	return path.Base(strings.ReplaceAll(strings.TrimSpace(ref.RawURL), `\`, "/"))
}

type desktopImageCardItem struct {
	ref      protocol.MarkdownImageRef
	linkDest string
}

func summarizeInlineImageError(errText string) string {
	trimmed := strings.TrimSpace(errText)
	if trimmed == "" {
		return ""
	}
	lower := strings.ToLower(trimmed)
	switch {
	case strings.Contains(lower, "no such file") ||
		strings.Contains(lower, "cannot find the file") ||
		strings.Contains(lower, "cannot find the path") ||
		strings.Contains(lower, "file not found") ||
		strings.Contains(lower, "does not exist"):
		return "File not found"
	case strings.Contains(lower, "permission denied") || strings.Contains(lower, "access is denied"):
		return "Access denied"
	case strings.Contains(lower, "escapes workspace") || strings.Contains(lower, "outside workspace"):
		return "Outside workspace"
	case strings.Contains(lower, "size limit"):
		return "Image exceeds size limit"
	}
	if idx := strings.LastIndex(trimmed, ": "); idx > 0 && idx+2 < len(trimmed) {
		trimmed = strings.TrimSpace(trimmed[idx+2:])
	}
	runes := []rune(trimmed)
	if len(runes) > 64 {
		return string(runes[:63]) + "…"
	}
	return trimmed
}

func formatCompactImageLinkLabel(dest string) string {
	dest = strings.TrimSpace(dest)
	if dest == "" {
		return ""
	}
	if u, err := url.Parse(dest); err == nil && u.Host != "" {
		return u.Host + " ↗"
	}
	runes := []rune(dest)
	if len(runes) > 36 {
		return string(runes[:35]) + "… ↗"
	}
	return dest + " ↗"
}

func (app *App) renderInlineImageCardWithState(
	key string,
	ref protocol.MarkdownImageRef,
	stateSig *ui.Signal[inlineImageLoadState],
	compact bool,
	hideOnError bool,
) {
	app.renderInlineImageCardWithLink(key, desktopImageCardItem{ref: ref}, stateSig, compact, hideOnError)
}

func (app *App) renderInlineImageCardWithLink(
	key string,
	item desktopImageCardItem,
	stateSig *ui.Signal[inlineImageLoadState],
	compact bool,
	hideOnError bool,
) {
	ref := item.ref
	linkDest := strings.TrimSpace(item.linkDest)
	caption := inlineImageCardCaption(ref)
	mutedPath := ref.NormalizedPath
	if mutedPath == "" {
		mutedPath = strings.TrimSpace(ref.RawURL)
	}
	if strings.HasPrefix(strings.ToLower(mutedPath), "data:") {
		mutedPath = "inline image"
	}

	ui.Dynamic(func() {
		st := stateSig.Get()
		app.themeRev.Get()
		spec := app.currentTheme()
		m := app.msgs()

		if st.src == nil {
			if hideOnError {
				return
			}
			// Explicit ![alt](url) embed: quiet loading or concise unavailable error placeholder.
			cardW := s.Of(s.Width(s.Fill), s.MaxWidth(540))
			if compact {
				cardW = s.Width(224)
			}
			ui.Column().Key(key+"-placeholder").
				Role(ui.RoleImage).
				Label(caption).
				Style(
					cardW,
					s.Radius(RadiusMD),
					s.BorderWidth(1),
					s.BorderColor(spec.Tokens.HairlineBorder),
					s.Background(spec.Tokens.CardBg),
					s.Padding(Space2, SpaceSnug),
					s.Gap(Space1),
				).
				Children(func() {
					ui.Text(caption).
						Style(
							s.FontSize(chatDetailFontSize),
							s.FontWeight(s.Medium),
							s.SingleLine(true),
							s.TextColor(s.Palette.Text),
						).
						TruncateMiddle()
					sub := mutedPath
					if !st.done {
						sub = m.PreviewLoading()
					} else if st.err != "" {
						errSummary := summarizeInlineImageError(st.err)
						if mutedPath != "" && !strings.EqualFold(mutedPath, errSummary) {
							sub = mutedPath + " · " + errSummary
						} else {
							sub = errSummary
						}
					}
					ui.Text(sub).
						Style(
							s.FontSize(10.5),
							s.SingleLine(true),
							s.TextColor(s.Palette.TextMuted),
						).
						TruncateMiddle()
					if linkDest != "" {
						linkLabel := formatCompactImageLinkLabel(linkDest)
						linkBtn := ui.ButtonBase().Key(key + "-ext-link").
							Role(ui.RoleLink).
							Label(linkLabel).
							Tooltip(linkDest).
							KeepFocus().
							TabStop(false).
							Style(s.Cursor(s.CursorPointer))
						linkBtn.Children(func() {
							ui.Text(linkLabel).Style(
								s.FontSize(10.5),
								s.FontWeight(s.Medium),
								s.SingleLine(true),
								s.TextColor(s.Palette.Accent),
							).TruncateMiddle()
						})
						linkBtn.OnClick(func() {
							app.handleMarkdownLink(linkDest)
						})
					}
				})
			return
		}

		imgSrc := st.src
		previewTarget := st.target.previewTarget
		if previewTarget == "" {
			previewTarget = ref.NormalizedPath
		}
		if previewTarget == "" {
			previewTarget = ref.RawURL
		}

		cardSize := s.Of(s.Width(s.Fill), s.MaxWidth(540))
		if compact {
			cardSize = s.Width(224)
		}

		renderImageBody := func() {
			if compact {
				ui.Box().
					Style(
						s.Width(s.Fill),
						s.Height(168),
						s.Background(spec.Tokens.TrayBg),
						s.Padding(Space2),
						s.Align(s.Center),
						s.Justify(s.Center),
					).
					Children(func() {
						ui.Image(func() ui.ImageSource { return imgSrc }).
							Fit(ui.Contain).
							Label(caption).
							Style(
								s.Width(s.Fill),
								s.Height(s.Fill),
								s.MaxWidth(208),
								s.MaxHeight(152),
							)
					})
			} else {
				ui.Box().
					Style(
						s.Width(s.Fill),
						s.MinHeight(72),
						s.Background(spec.Tokens.TrayBg),
						s.Padding(Space2),
						s.Align(s.Center),
						s.Justify(s.Center),
					).
					Children(func() {
						imgEl := ui.Image(func() ui.ImageSource { return imgSrc }).
							Fit(ui.Contain).
							Label(caption)
						if iw, ih := ui.ImageSize(imgSrc); iw > 0 && ih > 0 {
							dispW, dispH := iw, ih
							if dispW > 520 {
								dispH = dispH * (520 / dispW)
								dispW = 520
							}
							if dispH > 320 {
								dispW = dispW * (320 / dispH)
								dispH = 320
							}
							imgEl.Style(
								s.Width(dispW),
								s.MaxWidth(s.Percent(100)),
								s.MaxHeight(320),
								s.Height(s.Auto),
								s.AspectRatio(iw/ih),
							)
						} else {
							imgEl.Style(s.MaxWidth(520), s.MaxHeight(320))
						}
					})
			}
		}

		if linkDest != "" {
			// Linked image ([![alt](local.png)](https://...)): keep image preview
			// clickable AND preserve the external link as a sibling affordance
			// without nesting interactive buttons.
			ui.Column().Key(key).
				Style(
					cardSize,
					s.Radius(RadiusMD),
					s.BorderWidth(1),
					s.BorderColor(spec.Tokens.HairlineBorder),
					s.Background(spec.Tokens.CardBg),
					s.Overflow(s.Clip),
				).
				Children(func() {
					imgBtn := ui.ButtonBase().Key(key+"-img-btn").
						Role(ui.RoleButton).
						Label(caption).
						Tooltip(previewTarget).
						KeepFocus().
						TabStop(false).
						Style(s.Width(s.Fill), s.Cursor(s.CursorPointer))
					imgBtn.Children(renderImageBody)
					imgBtn.OnClick(func() {
						app.openArtifactPreview(previewTarget, protocol.ArtifactCategoryImage)
					})

					ui.Row().
						Style(
							s.Width(s.Fill),
							s.Padding(SpaceTight, Space2),
							s.Gap(Space1),
							s.Align(s.Center),
							s.BorderWidth(1, 0, 0, 0),
							s.BorderColor(spec.Tokens.HairlineBorder),
						).
						Children(func() {
							ui.Text(caption).
								Style(
									s.FontSize(chatDetailFontSize),
									s.FontWeight(s.Medium),
									s.SingleLine(true),
									s.MinWidth(0),
									s.Grow(1),
									s.TextColor(s.Palette.Text),
								).
								TruncateMiddle()
							linkLabel := formatCompactImageLinkLabel(linkDest)
							linkBtn := ui.ButtonBase().Key(key+"-ext-link").
								Role(ui.RoleLink).
								Label(linkLabel).
								Tooltip(linkDest).
								KeepFocus().
								TabStop(false).
								Style(
									s.Padding(1, Space1),
									s.Radius(RadiusSM),
									s.NoShrink(true),
									s.Cursor(s.CursorPointer),
									s.Hover(s.Background(s.Palette.SurfaceHover)),
								)
							linkBtn.Children(func() {
								ui.Text(linkLabel).Style(
									s.FontSize(10.5),
									s.FontWeight(s.Medium),
									s.SingleLine(true),
									s.TextColor(s.Palette.Accent),
								)
							})
							linkBtn.OnClick(func() {
								app.handleMarkdownLink(linkDest)
							})
							prevBtn := ui.ButtonBase().Key(key+"-preview-btn").
								Role(ui.RoleButton).
								Label(m.ArtifactsActionPreview()).
								KeepFocus().
								TabStop(false).
								Style(
									s.Padding(1, Space1),
									s.Radius(RadiusSM),
									s.NoShrink(true),
									s.Cursor(s.CursorPointer),
									s.Hover(s.Background(s.Palette.SurfaceHover)),
								)
							prevBtn.Children(func() {
								ui.Text(m.ArtifactsActionPreview()).Style(
									s.FontSize(10.5),
									s.SingleLine(true),
									s.TextColor(s.Palette.TextMuted),
								)
							})
							prevBtn.OnClick(func() {
								app.openArtifactPreview(previewTarget, protocol.ArtifactCategoryImage)
							})
						})
				})
			return
		}

		btn := ui.ButtonBase().Key(key).
			Role(ui.RoleButton).
			Label(caption).
			Tooltip(previewTarget).
			KeepFocus().
			TabStop(false).
			Style(
				cardSize,
				s.Radius(RadiusMD),
				s.BorderWidth(1),
				s.BorderColor(spec.Tokens.HairlineBorder),
				s.Background(spec.Tokens.CardBg),
				s.Overflow(s.Clip),
				s.Cursor(s.CursorPointer),
				s.Hover(s.BorderColor(s.Palette.Accent.Alpha(0.55))),
				s.Pressed(s.BorderColor(s.Palette.Accent)),
			)
		btn.Children(func() {
			ui.Column().Style(s.Width(s.Fill)).Children(func() {
				renderImageBody()

				// Caption bar with truncated alt/name and quiet Preview affordance.
				ui.Row().
					Style(
						s.Width(s.Fill),
						s.Padding(SpaceTight, Space2),
						s.Gap(Space1),
						s.Align(s.Center),
						s.BorderWidth(1, 0, 0, 0),
						s.BorderColor(spec.Tokens.HairlineBorder),
					).
					Children(func() {
						ui.Text(caption).
							Style(
								s.FontSize(chatDetailFontSize),
								s.FontWeight(s.Medium),
								s.SingleLine(true),
								s.MinWidth(0),
								s.Grow(1),
								s.TextColor(s.Palette.Text),
							).
							TruncateMiddle()
						ui.Text(m.ArtifactsActionPreview()).
							Style(
								s.FontSize(10.5),
								s.SingleLine(true),
								s.NoShrink(true),
								s.TextColor(s.Palette.Accent),
							)
					})
			})
		})
		btn.OnClick(func() {
			app.openArtifactPreview(previewTarget, protocol.ArtifactCategoryImage)
		})
	})
}

func (app *App) renderInlineImageCard(key string, ref protocol.MarkdownImageRef, compact bool, hideOnError bool) {
	sig := app.useMarkdownImage(ref.RawURL)
	app.renderInlineImageCardWithState(key, ref, sig, compact, hideOnError)
}

func (app *App) renderInlineImageCardWithBaseDir(key string, item desktopImageCardItem, compact bool, hideOnError bool, baseDir string) {
	sig := app.useMarkdownImageWithBaseDir(item.ref.RawURL, baseDir)
	app.renderInlineImageCardWithLink(key, item, sig, compact, hideOnError)
}

func (app *App) renderInlineImageStrip(keyPrefix string, refs []protocol.MarkdownImageRef, hideOnError bool) {
	app.renderInlineImageStripWithBaseDir(keyPrefix, refs, hideOnError, "")
}

func (app *App) renderInlineImageStripWithBaseDir(keyPrefix string, refs []protocol.MarkdownImageRef, hideOnError bool, baseDir string) {
	items := make([]desktopImageCardItem, len(refs))
	for i, r := range refs {
		items[i] = desktopImageCardItem{ref: r}
	}
	app.renderInlineImageStripItems(keyPrefix, items, hideOnError, false, baseDir)
}

func (app *App) renderInlineImageGalleryRefs(keyPrefix string, refs []protocol.MarkdownImageRef) {
	app.renderInlineImageGalleryRefsWithBaseDir(keyPrefix, refs, "")
}

func (app *App) renderInlineImageGalleryRefsWithBaseDir(keyPrefix string, refs []protocol.MarkdownImageRef, baseDir string) {
	items := make([]desktopImageCardItem, len(refs))
	for i, r := range refs {
		items[i] = desktopImageCardItem{ref: r}
	}
	app.renderInlineImageStripItems(keyPrefix, items, true, true, baseDir)
}

func (app *App) renderAssistantInlineImageGallery(keyPrefix string, md string) {
	app.renderAssistantInlineImageGalleryWithBaseDir(keyPrefix, md, "")
}

func (app *App) renderAssistantInlineImageGalleryWithBaseDir(keyPrefix string, md string, baseDir string) {
	refs := protocol.ExtractMarkdownGalleryImageRefs(md)
	if len(refs) == 0 {
		return
	}
	refs = filterDesktopGalleryImageRefs(md, refs)
	if len(refs) == 0 {
		return
	}
	app.renderInlineImageGalleryRefsWithBaseDir(keyPrefix, refs, baseDir)
}

func (app *App) renderInlineImageStripInternal(keyPrefix string, refs []protocol.MarkdownImageRef, defaultHideOnError bool, respectExplicit bool) {
	items := make([]desktopImageCardItem, len(refs))
	for i, r := range refs {
		items[i] = desktopImageCardItem{ref: r}
	}
	app.renderInlineImageStripItems(keyPrefix, items, defaultHideOnError, respectExplicit, "")
}

func (app *App) renderInlineImageStripItems(keyPrefix string, items []desktopImageCardItem, defaultHideOnError bool, respectExplicit bool, baseDir string) {
	if len(items) == 0 {
		return
	}
	type stripItem struct {
		idx         int
		item        desktopImageCardItem
		hideOnError bool
		sig         *ui.Signal[inlineImageLoadState]
	}

	hideFor := func(r protocol.MarkdownImageRef) bool {
		if respectExplicit {
			return !r.Explicit
		}
		return defaultHideOnError
	}

	headN := min(len(items), markdownInlineImageInitialCap)
	headItems := make([]stripItem, headN)
	allHiddenUntilLoaded := true
	for i := 0; i < headN; i++ {
		h := hideFor(items[i].ref)
		if !h {
			allHiddenUntilLoaded = false
		}
		headItems[i] = stripItem{
			idx:         i,
			item:        items[i],
			hideOnError: h,
			sig:         app.useMarkdownImageWithBaseDir(items[i].ref.RawURL, baseDir),
		}
	}

	hasOverflow := len(items) > markdownInlineImageInitialCap
	var expandAll *ui.Signal[bool]
	if hasOverflow {
		expandAll = ui.NewSignal(app.isInlineImageStripExpanded(keyPrefix))
	}
	compact := len(items) > 1

	renderContents := func() {
		ui.Column().Key(keyPrefix+"-strip").
			Style(s.Width(s.Fill), s.Gap(SpaceTight)).
			Children(func() {
				if compact {
					ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(Space2), s.Align(s.Start)).Children(func() {
						for _, it := range headItems {
							app.renderInlineImageCardWithLink(
								fmt.Sprintf("%s-img-%d", keyPrefix, it.idx),
								it.item,
								it.sig,
								true,
								it.hideOnError,
							)
						}
						if hasOverflow {
							ui.Show(expandAll.Get, func() {
								for i := markdownInlineImageInitialCap; i < len(items); i++ {
									it := items[i]
									app.renderInlineImageCardWithBaseDir(
										fmt.Sprintf("%s-img-%d", keyPrefix, i),
										it,
										true,
										hideFor(it.ref),
										baseDir,
									)
								}
							})
						}
					})
				} else {
					it := headItems[0]
					app.renderInlineImageCardWithLink(
						fmt.Sprintf("%s-img-0", keyPrefix),
						it.item,
						it.sig,
						false,
						it.hideOnError,
					)
				}

				if hasOverflow {
					remaining := len(items) - markdownInlineImageInitialCap
					ui.Show(func() bool { return !expandAll.Get() }, func() {
						btn := ui.ButtonBase().Key(keyPrefix+"-expand").
							Role(ui.RoleButton).
							Label(func() string {
								app.themeRev.Get()
								return fmt.Sprintf("+%d %s", remaining, app.msgs().ArtifactsFilterImages())
							}).
							KeepFocus().
							TabStop(false).
							Style(
								s.Padding(Space1, Space2),
								s.Radius(RadiusPill),
								s.BorderWidth(1),
								s.Cursor(s.CursorPointer),
								s.Dynamic(func() s.Attr {
									app.themeRev.Get()
									spec := app.currentTheme()
									return s.Of(
										s.Background(spec.Tokens.CardBg),
										s.BorderColor(spec.Tokens.HairlineBorder),
										s.Hover(s.Background(s.Palette.SurfaceHover)),
									)
								}),
							)
						btn.Children(func() {
							ui.Text(func() string {
								app.themeRev.Get()
								return fmt.Sprintf("+%d %s", remaining, app.msgs().ArtifactsFilterImages())
							}).Style(
								s.FontSize(chatDetailFontSize),
								s.FontWeight(s.Medium),
								s.SingleLine(true),
								s.TextColor(s.Palette.TextMuted),
							)
						})
						btn.OnClick(func() {
							app.setInlineImageStripExpanded(keyPrefix, true)
							expandAll.Set(true)
						})
					})
				}
			})
	}

	if allHiddenUntilLoaded {
		ui.Show(func() bool {
			for _, it := range headItems {
				if it.sig.Get().src != nil {
					return true
				}
			}
			return false
		}, renderContents)
		return
	}
	renderContents()
}

// filterDesktopGalleryImageRefs excludes image refs that renderMarkdownCustomBlock
// already renders in-place inside completed Paragraph blocks (including inside
// quotes up to markdownMaxCustomQuoteDepth) so mixed paragraphs never produce
// duplicate cards in the message-level gallery.
func filterDesktopGalleryImageRefs(md string, refs []protocol.MarkdownImageRef) []protocol.MarkdownImageRef {
	if len(refs) == 0 || !strings.Contains(md, "![") {
		return refs
	}
	doc := parser.Parse(preprocessMarkdownForDisplay(md))
	var inPlace map[string]bool
	for i := 0; i < doc.Len(); i++ {
		b := doc.Block(i)
		if b == nil || b.Kind != parser.Paragraph {
			continue
		}
		quoteDepth := 0
		inFootnote := false
		for p := b.Parent; p > 0; {
			pb := doc.Block(p)
			if pb == nil {
				break
			}
			if pb.Kind == parser.Quote {
				quoteDepth++
			}
			if pb.Kind == parser.FootnoteDefinition {
				inFootnote = true
			}
			p = pb.Parent
		}
		// Quotes deeper than markdownMaxCustomQuoteDepth fall back to Block==nil,
		// so their paragraph images are not rendered by renderMarkdownCustomBlock.
		if quoteDepth > markdownMaxCustomQuoteDepth || inFootnote {
			continue
		}
		for _, in := range doc.Inlines(i) {
			if in.Kind != parser.Image || in.Pending {
				continue
			}
			if norm, ok := protocol.NormalizeImageReferenceURL(in.Dest); ok {
				if inPlace == nil {
					inPlace = make(map[string]bool, 4)
				}
				inPlace[desktopImageRefDedupKey(norm)] = true
			}
		}
	}
	if len(inPlace) == 0 {
		return refs
	}
	out := make([]protocol.MarkdownImageRef, 0, len(refs))
	for _, r := range refs {
		if !inPlace[desktopImageRefDedupKey(r.NormalizedPath)] {
			out = append(out, r)
		}
	}
	return out
}

func markdownContainsFoldASCII(s, needle string) bool {
	if len(needle) == 0 || len(needle) > len(s) {
		return false
	}
	for i := 0; i+len(needle) <= len(s); i++ {
		match := true
		for j := range len(needle) {
			a, b := s[i+j], needle[j]
			if a >= 'A' && a <= 'Z' {
				a += 'a' - 'A'
			}
			if b >= 'A' && b <= 'Z' {
				b += 'a' - 'A'
			}
			if a != b {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

// containsCarouselFence performs a zero-allocation case-insensitive scan for a
// fenced ```carousel / ~~~carousel block opener.
func containsCarouselFence(md string) bool {
	if (!strings.Contains(md, "```") && !strings.Contains(md, "~~~")) || len(md) < 12 {
		return false
	}
	if !markdownContainsFoldASCII(md, "carousel") {
		return false
	}
	for pos := 0; pos < len(md); {
		nl := strings.IndexByte(md[pos:], '\n')
		var line string
		if nl < 0 {
			line = md[pos:]
			pos = len(md)
		} else {
			line = md[pos : pos+nl]
			pos += nl + 1
		}
		if fc, fl, ok := parseMarkdownFenceOpen(line); ok {
			trimmed := strings.TrimLeft(line, " ")
			if len(trimmed) >= fl && trimmed[0] == fc {
				if protocol.IsCarouselFenceInfo(trimmed[fl:]) {
					return true
				}
			}
		}
	}
	return false
}

type paragraphImageSpan struct {
	start int
	end   int
}

func matchInlineRenderableImageDest(dest string) (norm string, ok bool) {
	if n, nOK := protocol.NormalizeImageReferenceURL(dest); nOK {
		return n, true
	}
	if isSupportedInlineDataImageURI(dest) {
		return "", true
	}
	return "", false
}

func isDistinctImageLinkDest(linkDest string, ref protocol.MarkdownImageRef) bool {
	trimmed := strings.TrimSpace(linkDest)
	if trimmed == "" {
		return false
	}
	if strings.EqualFold(trimmed, strings.TrimSpace(ref.RawURL)) {
		return false
	}
	if linkNorm, ok := protocol.NormalizeImageReferenceURL(trimmed); ok && ref.NormalizedPath != "" {
		if strings.EqualFold(desktopImageRefDedupKey(linkNorm), desktopImageRefDedupKey(ref.NormalizedPath)) {
			return false
		}
	}
	return true
}

func extractParagraphLocalImages(d *parser.Document, i int) (items []desktopImageCardItem, stripSpans []paragraphImageSpan, hasOtherContent bool) {
	in := d.Inlines(i)
	if len(in) == 0 {
		return nil, nil, false
	}
	hasAnyImg := false
	for k := range in {
		if in[k].Kind == parser.Image && !in[k].Pending {
			hasAnyImg = true
			break
		}
	}
	if !hasAnyImg {
		return nil, nil, false
	}

	// Determine whether top-level inlines contain non-whitespace prose/links/code.
	for k := 0; k < len(in); k = in[k].Next {
		n := &in[k]
		switch n.Kind {
		case parser.Image:
			if n.Pending {
				hasOtherContent = true
			} else if _, ok := matchInlineRenderableImageDest(n.Dest); !ok {
				// External image stays in text rendering.
				hasOtherContent = true
			}
		case parser.SoftBreak, parser.LineBreak:
		case parser.Text:
			if strings.TrimSpace(n.Text) != "" {
				hasOtherContent = true
			}
		case parser.Link:
			// Treat [![alt](local.png)](dest) where link contains ONLY local/data-URI images as image-only
			// (while preserving dest as a clickable link affordance on the card!).
			linkHasOnlyLocalImg := false
			linkHasOther := false
			for j := k + 1; j < n.Next; j = in[j].Next {
				ch := &in[j]
				if ch.Kind == parser.Image && !ch.Pending {
					if _, ok := matchInlineRenderableImageDest(ch.Dest); ok {
						linkHasOnlyLocalImg = true
						continue
					}
				}
				if ch.Kind == parser.SoftBreak || ch.Kind == parser.LineBreak || (ch.Kind == parser.Text && strings.TrimSpace(ch.Text) == "") {
					continue
				}
				linkHasOther = true
			}
			if !linkHasOnlyLocalImg || linkHasOther {
				hasOtherContent = true
			}
		default:
			hasOtherContent = true
		}
	}

	// Collect local/data-URI image items and exact byte spans to strip for mixed paragraphs.
	var walk func(lo, hi int)
	walk = func(lo, hi int) {
		for k := lo; k < hi; k = in[k].Next {
			n := &in[k]
			if n.Kind == parser.Image && !n.Pending {
				if norm, ok := matchInlineRenderableImageDest(n.Dest); ok {
					alt := strings.TrimSpace(parser.PlainText(in[k+1 : n.Next]))
					if alt == "" {
						if norm != "" {
							alt = path.Base(norm)
						} else {
							alt = "image"
						}
					}
					items = append(items, desktopImageCardItem{
						ref: protocol.MarkdownImageRef{
							RawURL:         strings.TrimSpace(n.Dest),
							NormalizedPath: norm,
							Alt:            alt,
							Explicit:       true,
							Standalone:     true,
						},
					})
					stripSpans = append(stripSpans, paragraphImageSpan{start: n.Start, end: n.End})
				}
				continue
			}
			if n.Kind == parser.Link {
				// If link wraps only local/data-URI image(s), strip the whole link syntax
				// and preserve the link's destination on the extracted image card(s).
				prevLen := len(items)
				hasNonImgChild := false
				for j := k + 1; j < n.Next; j = in[j].Next {
					ch := &in[j]
					if ch.Kind == parser.Image && !ch.Pending {
						if _, ok := matchInlineRenderableImageDest(ch.Dest); ok {
							continue
						}
					}
					if ch.Kind == parser.SoftBreak || ch.Kind == parser.LineBreak || (ch.Kind == parser.Text && strings.TrimSpace(ch.Text) == "") {
						continue
					}
					hasNonImgChild = true
				}
				walk(k+1, n.Next)
				if !hasNonImgChild && len(items) > prevLen {
					stripSpans = stripSpans[:prevLen]
					stripSpans = append(stripSpans, paragraphImageSpan{start: n.Start, end: n.End})
					for idx := prevLen; idx < len(items); idx++ {
						if isDistinctImageLinkDest(n.Dest, items[idx].ref) {
							items[idx].linkDest = strings.TrimSpace(n.Dest)
						}
					}
				}
				continue
			}
			if k+1 < n.Next {
				walk(k+1, n.Next)
			}
		}
	}
	walk(0, len(in))

	return items, stripSpans, hasOtherContent
}

func isEmphasisOrStrikeDelimByte(b byte) bool {
	return b == '*' || b == '_' || b == '~'
}

func stripEmptyEmphasisWrappers(s string) string {
	for {
		trimmed := strings.TrimSpace(s)
		if trimmed == "" {
			return ""
		}
		if trimmed == "**" || trimmed == "****" || trimmed == "******" ||
			trimmed == "__" || trimmed == "____" || trimmed == "______" ||
			trimmed == "~~" || trimmed == "~~~~" {
			return ""
		}
		return trimmed
	}
}

func stripParagraphImageSpans(d *parser.Document, i int, b *parser.Block, spans []paragraphImageSpan) string {
	fullSrc := d.Source()
	if b.Start < 0 || b.End <= b.Start || b.End > len(fullSrc) {
		return ""
	}
	sorted := make([]paragraphImageSpan, len(spans))
	copy(sorted, spans)
	sort.Slice(sorted, func(a, c int) bool {
		return sorted[a].start < sorted[c].start
	})

	var sb strings.Builder
	cur := b.Start
	for _, sp := range sorted {
		if sp.start < cur || sp.end > b.End || sp.end <= sp.start {
			continue
		}
		before := fullSrc[cur:sp.start]
		afterNextByte := byte(0)
		if sp.end < b.End {
			afterNextByte = fullSrc[sp.end]
		}
		// Prevent broken emphasis like "**See **" when stripping an image right
		// before a closing emphasis/strikethrough delimiter.
		if isEmphasisOrStrikeDelimByte(afterNextByte) {
			before = strings.TrimRight(before, " \t")
		}
		sb.WriteString(before)
		cur = sp.end

		// Prevent broken emphasis like "** See**" after an opening delimiter,
		// and collapse double spaces left by removing an inline image mid-sentence.
		builtStr := sb.String()
		if len(builtStr) > 0 && cur < b.End {
			prevByte := builtStr[len(builtStr)-1]
			if isEmphasisOrStrikeDelimByte(prevByte) {
				for cur < b.End && (fullSrc[cur] == ' ' || fullSrc[cur] == '\t') {
					cur++
				}
			} else if (prevByte == ' ' || prevByte == '\t') && (fullSrc[cur] == ' ' || fullSrc[cur] == '\t') {
				for cur < b.End && (fullSrc[cur] == ' ' || fullSrc[cur] == '\t') {
					cur++
				}
			}
		}
	}
	if cur < b.End {
		sb.WriteString(fullSrc[cur:b.End])
	}

	raw := sb.String()
	inQuote := false
	for p := b.Parent; p >= 0; {
		pb := d.Block(p)
		if pb == nil {
			break
		}
		if pb.Kind == parser.Quote {
			inQuote = true
			break
		}
		p = pb.Parent
	}
	if inQuote {
		lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
		for idx, ln := range lines {
			t := strings.TrimLeft(ln, " \t")
			for strings.HasPrefix(t, ">") {
				t = strings.TrimLeft(strings.TrimPrefix(t, ">"), " \t")
			}
			lines[idx] = t
		}
		raw = strings.Join(lines, "\n")
	}
	return stripEmptyEmphasisWrappers(raw)
}

// markdownAlertSVGs holds Skein's crisp Lucide-style vector alert icons for
// GitHub alerts (Note, Tip, Important, Warning, Caution), parsed once lazily.
var markdownAlertSVGs = sync.OnceValue(func() [5]*ui.SVG {
	defs := [5]string{
		// 0: Note (info circle)
		`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="10"/><path d="M12 16v-4"/><path d="M12 8h.01"/></svg>`,
		// 1: Tip (lightbulb)
		`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"><path d="M15 14c.2-1 .7-1.7 1.5-2.5 1-.9 1.5-2.2 1.5-3.5A6 6 0 0 0 6 8c0 1 .2 2.2 1.5 3.5.7.7 1.3 1.5 1.5 2.5"/><path d="M9 18h6"/><path d="M10 22h4"/></svg>`,
		// 2: Important (message square exclamation)
		`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"><path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z"/><path d="M12 7v4"/><path d="M12 15h.01"/></svg>`,
		// 3: Warning (triangle alert)
		`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"><path d="m21.73 18-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3"/><path d="M12 9v4"/><path d="M12 17h.01"/></svg>`,
		// 4: Caution (octagon alert)
		`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"><path d="M7.86 2h8.28L22 7.86v8.28L16.14 22H7.86L2 16.14V7.86z"/><path d="M12 8v4"/><path d="M12 16h.01"/></svg>`,
	}
	var out [5]*ui.SVG
	for idx, raw := range defs {
		svg, err := ui.ParseSVG([]byte(raw))
		if err == nil {
			out[idx] = svg
		}
	}
	return out
})

func markdownAlertIcon(a parser.Alert) *ui.SVG {
	if a == parser.NoAlert {
		return nil
	}
	idx := int(a) - 1
	icons := markdownAlertSVGs()
	if idx < 0 || idx >= len(icons) {
		return nil
	}
	return icons[idx]
}

// cloneMarkdownInnerOpts creates a recursion-safe nested markdown.Options
// (ShareSelection == true) without copying markdown.Options' internal sync.Map
// by value.
func (app *App) cloneMarkdownInnerOpts(theme *markdown.Theme, withCodeBlock bool) *markdown.Options {
	if app.mdTableInnerOpts.Theme == nil || app.mdOpts.Theme == nil {
		app.configureMarkdownOptions()
	}
	if theme == nil {
		theme = app.mdTableInnerOpts.Theme
	}
	opts := &markdown.Options{
		Theme:          theme,
		Extensions:     parser.Default | parser.ExtDollarMath | parser.ExtFrontmatter,
		OnLink:         app.mdTableInnerOpts.OnLink,
		CodeLink:       app.mdTableInnerOpts.CodeLink,
		LinkMenu:       app.mdTableInnerOpts.LinkMenu,
		Preview:        app.mdTableInnerOpts.Preview,
		LoadImage:      app.mdTableInnerOpts.LoadImage,
		AnchorBlock:    app.mdTableInnerOpts.AnchorBlock,
		HTML:           app.mdTableInnerOpts.HTML,
		ShareSelection: true,
		Block:          nil,
	}
	opts.EnableFrontmatter()
	if withCodeBlock {
		opts.CodeBlock = app.mdOpts.CodeBlock
	}
	return opts
}

type ledgerTableCell struct {
	raw          string
	plain        string
	measureLines []string
}

// unescapeTableCellPipes unescapes Markdown table cell pipe escapes with
// backslash-parity: an odd run of backslashes before `|` drops one backslash
// (`\|` -> `|`, `\\\|` -> `\\|`), while an even run stays intact (`\\|` -> `\\|`).
func unescapeTableCellPipes(raw string) string {
	if !strings.ContainsRune(raw, '|') || !strings.ContainsRune(raw, '\\') {
		return raw
	}
	var b strings.Builder
	changed := false
	last := 0
	for i := 0; i < len(raw); i++ {
		if raw[i] != '|' {
			continue
		}
		slashes := 0
		for j := i - 1; j >= 0 && raw[j] == '\\'; j-- {
			slashes++
		}
		if slashes%2 == 1 {
			if !changed {
				b.Grow(len(raw))
				changed = true
			}
			b.WriteString(raw[last : i-1])
			b.WriteByte('|')
			last = i + 1
		}
	}
	if !changed {
		return raw
	}
	b.WriteString(raw[last:])
	return b.String()
}

func isTableCellHorizontalRule(trimmed string) bool {
	if len(trimmed) < 3 {
		return false
	}
	var marker byte
	count := 0
	for i := 0; i < len(trimmed); i++ {
		c := trimmed[i]
		if c == ' ' || c == '\t' {
			continue
		}
		if c != '-' && c != '*' && c != '_' {
			return false
		}
		if marker == 0 {
			marker = c
		} else if c != marker {
			return false
		}
		count++
	}
	return count >= 3
}

// guardTableCellInlineMarkdown prevents CommonMark block starters inside a
// single-line table cell from hijacking markdown.View into lists, headings,
// blockquotes, thematic breaks, code fences, or link/footnote definitions.
func guardTableCellInlineMarkdown(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return s
	}
	// Thematic break / horizontal rule (---, ***, ___).
	if isTableCellHorizontalRule(s) {
		return `\` + s
	}
	switch s[0] {
	case '#':
		j := 0
		for j < len(s) && j < 6 && s[j] == '#' {
			j++
		}
		if j == len(s) || s[j] == ' ' || s[j] == '\t' {
			return `\` + s
		}
	case '>':
		return `\` + s
	case '-', '+', '*':
		if len(s) == 1 || s[1] == ' ' || s[1] == '\t' {
			return `\` + s
		}
	case '`':
		j := 0
		for j < len(s) && s[j] == '`' {
			j++
		}
		// Only a backtick fence opener (3+ ticks with no closing backtick on the line)
		// triggers a CommonMark fenced code block; ```code``` stays an inline code span.
		if j >= 3 && !strings.ContainsRune(s[j:], '`') {
			return `\` + s
		}
	case '~':
		j := 0
		for j < len(s) && s[j] == '~' {
			j++
		}
		if j >= 3 {
			return `\` + s
		}
	case '[':
		// Guard against footnote or link reference definition syntax inside a cell.
		if closeIdx := strings.IndexByte(s, ']'); closeIdx > 1 && closeIdx+1 < len(s) && s[closeIdx+1] == ':' {
			return `\` + s
		}
	}
	// Ordered list starter: 1-9 digits followed by '.' or ')' and whitespace or end.
	if s[0] >= '0' && s[0] <= '9' {
		j := 0
		for j < len(s) && j < 9 && s[j] >= '0' && s[j] <= '9' {
			j++
		}
		if j < len(s) && (s[j] == '.' || s[j] == ')') && (j+1 == len(s) || s[j+1] == ' ' || s[j+1] == '\t') {
			return s[:j] + `\` + s[j:]
		}
	}
	return s
}

func isASCIIEscapableMarkdownPunct(b byte) bool {
	switch b {
	case '!', '"', '#', '$', '%', '&', '\'', '(', ')', '*', '+', ',', '-', '.', '/',
		':', ';', '<', '=', '>', '?', '@', '[', '\\', ']', '^', '_', '`', '{', '|', '}', '~':
		return true
	default:
		return false
	}
}

func markupContainsClosingTagFold(s, lowerName string) bool {
	if lowerName == "" || len(s) < len(lowerName)+3 {
		return false
	}
	needle := "</" + lowerName
	for i := 0; i+len(needle) <= len(s); i++ {
		if s[i] != '<' {
			continue
		}
		match := true
		for j := range len(needle) {
			a := s[i+j]
			if a >= 'A' && a <= 'Z' {
				a += 'a' - 'A'
			}
			if a != needle[j] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

func tableCellHasPairedEmphasis(raw string, delim string) bool {
	n := len(delim)
	if n == 0 {
		return false
	}
	for i := 0; i+n <= len(raw); i++ {
		if raw[i:i+n] != delim {
			continue
		}
		if delim == "*" || delim == "_" {
			// Single delimiter: skip runs of 2+ (handled as strong/strike).
			if i > 0 && raw[i-1] == delim[0] {
				continue
			}
			if i+n < len(raw) && raw[i+n] == delim[0] {
				continue
			}
		}
		if i > 0 && raw[i-1] == '\\' {
			continue
		}
		after := i + n
		if after >= len(raw) || raw[after] == ' ' || raw[after] == '\t' {
			continue
		}
		if delim[0] == '_' && i > 0 && (isASCIIAlpha(raw[i-1]) || isASCIIDigit(raw[i-1])) {
			continue
		}
		for j := after + 1; j+n <= len(raw); j++ {
			if raw[j:j+n] != delim {
				continue
			}
			if delim == "*" || delim == "_" {
				if j > 0 && raw[j-1] == delim[0] {
					continue
				}
				if j+n < len(raw) && raw[j+n] == delim[0] {
					continue
				}
			}
			if raw[j-1] == '\\' {
				continue
			}
			if raw[j-1] == ' ' || raw[j-1] == '\t' {
				continue
			}
			if delim[0] == '_' && j+n < len(raw) && (isASCIIAlpha(raw[j+n]) || isASCIIDigit(raw[j+n])) {
				continue
			}
			return true
		}
	}
	return false
}

func tableCellHasInlineMath(raw string) bool {
	for i := 0; i < len(raw); i++ {
		if raw[i] == '\\' && i+1 < len(raw) {
			i++
			continue
		}
		if raw[i] != '$' {
			continue
		}
		if i+1 < len(raw) && raw[i+1] == '$' {
			if strings.Index(raw[i+2:], "$$") >= 0 {
				return true
			}
			i++
			continue
		}
		if i+1 >= len(raw) || raw[i+1] == ' ' || raw[i+1] == '\t' {
			continue
		}
		j := i + 1
		closePos := -1
		for j < len(raw) {
			if raw[j] == '\\' && j+1 < len(raw) {
				j += 2
				continue
			}
			if raw[j] == '$' {
				if j+1 < len(raw) && raw[j+1] == '$' {
					break
				}
				closePos = j
				break
			}
			j++
		}
		if closePos < 0 {
			continue
		}
		if isInvalidInlineMathCloserPrevByte(raw[closePos-1]) {
			continue
		}
		if closePos+1 < len(raw) && isInvalidInlineMathCloserNextByte(raw[closePos+1]) {
			continue
		}
		if looksLikeShellOrProseFalseMath(raw[i+1:closePos], isASCIIDigit(raw[i+1])) {
			continue
		}
		return true
	}
	return false
}

func tableCellHasHTMLTag(raw string) bool {
	for i := 0; i < len(raw); i++ {
		if raw[i] != '<' {
			continue
		}
		j := i + 1
		closing := false
		if j < len(raw) && raw[j] == '/' {
			closing = true
			j++
		}
		if j >= len(raw) || !isASCIIAlpha(raw[j]) {
			continue
		}
		nameStart := j
		for j < len(raw) && (isASCIIAlpha(raw[j]) || (j > nameStart && isASCIIDigit(raw[j]))) {
			j++
		}
		if j >= len(raw) {
			continue
		}
		if raw[j] != '>' && raw[j] != '/' && raw[j] != ' ' && raw[j] != '\t' {
			continue
		}
		gt := strings.IndexByte(raw[j:], '>')
		if gt < 0 {
			continue
		}
		lower := strings.ToLower(raw[nameStart:j])
		switch lower {
		case "br", "img", "hr", "wbr", "input":
			return true
		}
		if closing {
			if strings.Contains(strings.ToLower(raw[:i]), "<"+lower) {
				return true
			}
			continue
		}
		if markupContainsClosingTagFold(raw[j+gt+1:], lower) {
			return true
		}
	}
	return false
}

func tableCellHasInlineMarkdown(raw string) bool {
	if raw == "" {
		return false
	}
	if strings.ContainsRune(raw, '`') {
		return true
	}
	if strings.Contains(raw, "![") || strings.Contains(raw, "](") || strings.Contains(raw, "][") || strings.Contains(raw, "[^") {
		return true
	}
	if strings.Contains(raw, "**") && tableCellHasPairedEmphasis(raw, "**") {
		return true
	}
	if strings.Contains(raw, "__") && tableCellHasPairedEmphasis(raw, "__") {
		return true
	}
	if strings.Contains(raw, "~~") && tableCellHasPairedEmphasis(raw, "~~") {
		return true
	}
	if strings.ContainsRune(raw, '*') && tableCellHasPairedEmphasis(raw, "*") {
		return true
	}
	if strings.ContainsRune(raw, '_') && tableCellHasPairedEmphasis(raw, "_") {
		return true
	}
	if strings.ContainsRune(raw, '<') && tableCellHasHTMLTag(raw) {
		return true
	}
	if strings.ContainsRune(raw, '&') {
		for i := 0; i < len(raw); i++ {
			if raw[i] != '&' {
				continue
			}
			j := i + 1
			if j < len(raw) && raw[j] == '#' {
				j++
			}
			start := j
			for j < len(raw) && (isASCIIAlpha(raw[j]) || isASCIIDigit(raw[j])) {
				j++
			}
			if j > start && j < len(raw) && raw[j] == ';' {
				return true
			}
		}
	}
	if strings.ContainsRune(raw, '\\') {
		for i := 0; i+1 < len(raw); i++ {
			if raw[i] == '\\' && isASCIIEscapableMarkdownPunct(raw[i+1]) {
				return true
			}
		}
	}
	if strings.ContainsRune(raw, '$') && tableCellHasInlineMath(raw) {
		return true
	}
	if strings.Contains(raw, "http://") || strings.Contains(raw, "https://") || strings.Contains(raw, "www.") {
		return true
	}
	if at := strings.IndexByte(raw, '@'); at > 0 && at+1 < len(raw) {
		left := isASCIIAlpha(raw[at-1]) || isASCIIDigit(raw[at-1])
		right := strings.ContainsRune(raw[at+1:], '.')
		if left && right {
			return true
		}
	}
	return false
}

func isInlineMarkdownFormattingHTMLTag(tag string) (isBreak bool, isFormatting bool) {
	t := strings.ToLower(strings.Trim(tag, "<>/ \t\n\r"))
	if i := strings.IndexAny(t, " \t\n\r"); i >= 0 {
		t = t[:i]
	}
	switch t {
	case "br":
		return true, true
	case "b", "strong", "i", "em", "u", "ins", "s", "del", "strike",
		"code", "kbd", "samp", "mark", "sub", "sup", "small", "span", "a":
		return false, true
	default:
		return false, false
	}
}

// plainTextWithoutInlineFormattingHTML returns plain text for inline nodes while
// stripping formatting HTML tags (<b>, <i>, <code>, <br>, etc.) so raw tags do
// not inflate table column measurement or pollute accessibility labels.
func plainTextWithoutInlineFormattingHTML(in []parser.Inline) string {
	lines := plainLinesWithoutInlineFormattingHTML(in)
	return strings.TrimSpace(strings.Join(lines, " "))
}

func plainLinesWithoutInlineFormattingHTML(in []parser.Inline) []string {
	var b strings.Builder
	for k := range in {
		n := &in[k]
		switch n.Kind {
		case parser.Text, parser.Code, parser.Math, parser.Mention, parser.Reference:
			b.WriteString(n.Text)
		case parser.HTML:
			if isBr, isFmt := isInlineMarkdownFormattingHTMLTag(n.Text); isFmt {
				if isBr {
					b.WriteByte('\n')
				}
				continue
			}
			b.WriteString(n.Text)
		case parser.SoftBreak:
			b.WriteByte(' ')
		case parser.LineBreak:
			b.WriteByte('\n')
		case parser.FootnoteRef:
			b.WriteString("[" + n.Text + "]")
		}
	}
	raw := b.String()
	parts := strings.Split(raw, "\n")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

type parentMarkdownDefs struct {
	linkDefs     string
	footnoteDefs map[string]string
}

func extractParentMarkdownDefs(d *parser.Document) parentMarkdownDefs {
	if d == nil {
		return parentMarkdownDefs{}
	}
	fullSrc := d.Source()
	if fullSrc == "" || !strings.Contains(fullSrc, "]:") {
		return parentMarkdownDefs{}
	}

	var out parentMarkdownDefs

	// 1. Collect parsed FootnoteDefinition blocks directly from Document AST.
	for bi := 1; bi < d.Len(); bi++ {
		fb := d.Block(bi)
		if fb == nil || fb.Kind != parser.FootnoteDefinition {
			continue
		}
		if fb.Start >= 0 && fb.End > fb.Start && fb.End <= len(fullSrc) {
			if out.footnoteDefs == nil {
				out.footnoteDefs = make(map[string]string, 4)
			}
			lbl := parser.NormalizeLabel(fb.Label())
			if _, exists := out.footnoteDefs[lbl]; !exists {
				out.footnoteDefs[lbl] = strings.TrimRight(fullSrc[fb.Start:fb.End], "\r\n")
			}
		}
	}

	// 2. Scan link reference definitions (`[label]: dest ...`) outside fenced code blocks.
	lines := strings.Split(strings.ReplaceAll(fullSrc, "\r\n", "\n"), "\n")
	var linkLines []string
	inFence := false
	var fenceChar byte
	fenceLen := 0
	fenceQuoteDepth := 0

	for i := 0; i < len(lines); i++ {
		line := lines[i]
		qDepth, _ := stripMarkdownQuotePrefixes(line)
		if inFence && fenceQuoteDepth > 0 && qDepth < fenceQuoteDepth {
			inFence = false
			fenceChar = 0
			fenceLen = 0
			fenceQuoteDepth = 0
		}
		if fqd, fc, fl, finfo, _, ok := parsePreprocessFenceLine(line); ok {
			if !inFence {
				inFence = true
				fenceChar = fc
				fenceLen = fl
				fenceQuoteDepth = fqd
				continue
			}
			if fqd == fenceQuoteDepth && fc == fenceChar && fl >= fenceLen && strings.TrimSpace(finfo) == "" {
				inFence = false
				fenceChar = 0
				fenceLen = 0
				fenceQuoteDepth = 0
				continue
			}
		}
		if inFence {
			continue
		}
		if isLinkReferenceDefinitionLine(line) {
			linkLines = append(linkLines, line)
			// Capture optional continuation title on the immediate next line.
			if i+1 < len(lines) {
				nextTrim := strings.TrimSpace(lines[i+1])
				if len(nextTrim) >= 2 && ((nextTrim[0] == '"' && strings.HasSuffix(nextTrim, `"`)) ||
					(nextTrim[0] == '\'' && strings.HasSuffix(nextTrim, `'`)) ||
					(nextTrim[0] == '(' && strings.HasSuffix(nextTrim, `)`))) {
					linkLines = append(linkLines, lines[i+1])
					i++
				}
			}
		}
	}
	if len(linkLines) > 0 {
		out.linkDefs = strings.Join(linkLines, "\n")
	}
	return out
}

func isLinkReferenceDefinitionLine(line string) bool {
	i := 0
	for i < len(line) && i < 3 && line[i] == ' ' {
		i++
	}
	if i >= len(line) || line[i] != '[' {
		return false
	}
	if i+1 < len(line) && line[i+1] == '^' {
		return false
	}
	closeIdx := -1
	for j := i + 1; j < len(line); j++ {
		if line[j] == '\\' && j+1 < len(line) {
			j++
			continue
		}
		if line[j] == '[' {
			return false
		}
		if line[j] == ']' {
			closeIdx = j
			break
		}
	}
	if closeIdx <= i+1 || closeIdx+1 >= len(line) || line[closeIdx+1] != ':' {
		return false
	}
	rest := strings.TrimSpace(line[closeIdx+2:])
	return rest != ""
}

func appendParentMarkdownDefs(innerSrc string, defs parentMarkdownDefs) string {
	if innerSrc == "" || !strings.ContainsRune(innerSrc, '[') {
		return innerSrc
	}
	var extra []string
	if defs.linkDefs != "" {
		extra = append(extra, defs.linkDefs)
	}
	if len(defs.footnoteDefs) > 0 && strings.Contains(innerSrc, "[^") {
		seen := make(map[string]bool)
		for pos := 0; pos < len(innerSrc); {
			rel := strings.Index(innerSrc[pos:], "[^")
			if rel < 0 {
				break
			}
			start := pos + rel + 2
			endRel := strings.IndexByte(innerSrc[start:], ']')
			if endRel <= 0 {
				pos = start
				continue
			}
			rawLabel := innerSrc[start : start+endRel]
			pos = start + endRel + 1
			// Skip if this is already a definition (`[^label]:`).
			if pos < len(innerSrc) && innerSrc[pos] == ':' {
				continue
			}
			norm := parser.NormalizeLabel(rawLabel)
			if seen[norm] {
				continue
			}
			if defText, ok := defs.footnoteDefs[norm]; ok {
				seen[norm] = true
				extra = append(extra, defText)
			}
		}
	}
	if len(extra) == 0 {
		return innerSrc
	}
	return innerSrc + "\n\n" + strings.Join(extra, "\n\n")
}

// -----------------------------------------------------------------------------
// Raw HTML Block Handler (Options.HTML)
// -----------------------------------------------------------------------------

func isHTMLCommentsOnly(trimmed string) bool {
	s := trimmed
	for {
		s = strings.TrimSpace(s)
		if s == "" {
			return true
		}
		if !strings.HasPrefix(s, "<!--") {
			return false
		}
		end := strings.Index(s[4:], "-->")
		if end < 0 {
			return false
		}
		s = s[4+end+3:]
	}
}

func countStandaloneHTMLBreaks(trimmed string) (int, bool) {
	s := trimmed
	count := 0
	for {
		s = strings.TrimSpace(s)
		if s == "" {
			return count, count > 0
		}
		if !strings.HasPrefix(s, "<") {
			return 0, false
		}
		gt := strings.IndexByte(s, '>')
		if gt < 0 {
			return 0, false
		}
		inner := strings.ToLower(strings.TrimSpace(s[1:gt]))
		inner = strings.TrimRight(inner, "/ \t")
		if inner != "br" {
			return 0, false
		}
		count++
		s = s[gt+1:]
	}
}

type parsedHTMLDetails struct {
	summary     string
	body        string
	initialOpen bool
	complete    bool
}

func parseHTMLDetailsBlock(trimmed string) (parsedHTMLDetails, bool) {
	if strings.Contains(trimmed, preprocessDetailsBlankSentinel) {
		trimmed = strings.ReplaceAll(trimmed, preprocessDetailsBlankSentinel, "")
	}
	lower := strings.ToLower(trimmed)
	if !strings.HasPrefix(lower, "<details") {
		return parsedHTMLDetails{}, false
	}
	if len(lower) > len("<details") {
		next := lower[len("<details")]
		if next != '>' && next != ' ' && next != '\t' && next != '\n' && next != '\r' {
			return parsedHTMLDetails{}, false
		}
	}
	openEnd := strings.IndexByte(trimmed, '>')
	if openEnd < 0 {
		return parsedHTMLDetails{}, false
	}
	openTag := strings.ToLower(trimmed[:openEnd+1])
	initialOpen := strings.Contains(openTag, " open") || strings.Contains(openTag, "\topen")

	afterOpen := trimmed[openEnd+1:]
	afterOpenLower := strings.ToLower(afterOpen)
	sumStart := strings.Index(afterOpenLower, "<summary")
	if sumStart < 0 {
		// Omitted <summary>: default localized title is resolved by renderMarkdownHTMLBlock.
		closeIdx := strings.LastIndex(afterOpenLower, "</details>")
		if closeIdx >= 0 {
			return parsedHTMLDetails{
				summary:     "",
				body:        strings.TrimSpace(afterOpen[:closeIdx]),
				initialOpen: initialOpen,
				complete:    true,
			}, true
		}
		if strings.TrimSpace(afterOpen) == "" {
			return parsedHTMLDetails{
				summary:     "",
				initialOpen: initialOpen,
				complete:    false,
			}, true
		}
		return parsedHTMLDetails{
			summary:     "",
			body:        strings.TrimSpace(afterOpen),
			initialOpen: initialOpen,
			complete:    true,
		}, true
	}
	sumTagEndRel := strings.IndexByte(afterOpen[sumStart:], '>')
	if sumTagEndRel < 0 {
		return parsedHTMLDetails{}, false
	}
	sumContentStart := sumStart + sumTagEndRel + 1
	sumCloseRel := strings.Index(afterOpenLower[sumContentStart:], "</summary>")
	if sumCloseRel < 0 {
		return parsedHTMLDetails{}, false
	}
	summaryRaw := afterOpen[sumContentStart : sumContentStart+sumCloseRel]
	summary := strings.TrimSpace(html.UnescapeString(stripSimpleHTMLTags(summaryRaw)))

	rest := afterOpen[sumContentStart+sumCloseRel+len("</summary>"):]
	restLower := strings.ToLower(rest)
	closeIdx := strings.LastIndex(restLower, "</details>")
	if closeIdx >= 0 {
		body := strings.TrimSpace(rest[:closeIdx])
		return parsedHTMLDetails{
			summary:     summary,
			body:        body,
			initialOpen: initialOpen,
			complete:    true,
		}, true
	}
	// Split blank-line <details>\n<summary>...</summary> block (body follows in Markdown).
	if strings.TrimSpace(rest) == "" {
		return parsedHTMLDetails{
			summary:     summary,
			initialOpen: initialOpen,
			complete:    false,
		}, true
	}
	return parsedHTMLDetails{
		summary:     summary,
		body:        strings.TrimSpace(rest),
		initialOpen: initialOpen,
		complete:    true,
	}, true
}

func stripSimpleHTMLTags(s string) string {
	if !strings.ContainsRune(s, '<') {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] == '<' {
			if gt := strings.IndexByte(s[i:], '>'); gt >= 0 {
				i += gt + 1
				continue
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func parseHTMLAttrValue(tag, attrName string) string {
	lower := strings.ToLower(tag)
	needle := strings.ToLower(attrName)
	for pos := 0; pos < len(lower); {
		rel := strings.Index(lower[pos:], needle)
		if rel < 0 {
			return ""
		}
		idx := pos + rel
		if idx > 0 {
			prev := lower[idx-1]
			if prev != ' ' && prev != '\t' && prev != '\n' && prev != '\r' {
				pos = idx + len(needle)
				continue
			}
		}
		after := idx + len(needle)
		for after < len(tag) && (tag[after] == ' ' || tag[after] == '\t') {
			after++
		}
		if after >= len(tag) || tag[after] != '=' {
			pos = idx + len(needle)
			continue
		}
		after++
		for after < len(tag) && (tag[after] == ' ' || tag[after] == '\t') {
			after++
		}
		if after >= len(tag) {
			return ""
		}
		q := tag[after]
		if q == '"' || q == '\'' {
			end := strings.IndexByte(tag[after+1:], q)
			if end < 0 {
				return ""
			}
			return html.UnescapeString(strings.TrimSpace(tag[after+1 : after+1+end]))
		}
		end := after
		for end < len(tag) && tag[end] != ' ' && tag[end] != '\t' && tag[end] != '>' && tag[end] != '/' {
			end++
		}
		return html.UnescapeString(strings.TrimSpace(tag[after:end]))
	}
	return ""
}

func parseStandaloneLocalHTMLImages(trimmed string) ([]protocol.MarkdownImageRef, bool) {
	s := trimmed
	var refs []protocol.MarkdownImageRef
	for {
		s = strings.TrimSpace(s)
		if s == "" {
			return refs, len(refs) > 0
		}
		if !strings.HasPrefix(s, "<") {
			return nil, false
		}
		gt := strings.IndexByte(s, '>')
		if gt < 0 {
			return nil, false
		}
		tag := s[:gt+1]
		s = s[gt+1:]
		tagLow := strings.ToLower(strings.TrimSpace(tag[1 : len(tag)-1]))
		name := strings.TrimPrefix(tagLow, "/")
		if sp := strings.IndexAny(name, " \t\r\n/"); sp >= 0 {
			name = name[:sp]
		}
		switch name {
		case "p", "div", "figure", "center", "br":
			continue
		case "img":
			src := parseHTMLAttrValue(tag, "src")
			if src == "" {
				return nil, false
			}
			norm, ok := matchInlineRenderableImageDest(src)
			if !ok {
				// External http(s) <img> must stay blocked/fallback.
				return nil, false
			}
			alt := parseHTMLAttrValue(tag, "alt")
			if alt == "" {
				if norm != "" {
					alt = path.Base(norm)
				} else {
					alt = "image"
				}
			}
			refs = append(refs, protocol.MarkdownImageRef{
				RawURL:         src,
				NormalizedPath: norm,
				Alt:            alt,
				Explicit:       true,
				Standalone:     true,
			})
		default:
			return nil, false
		}
	}
}

// renderMarkdownHTMLBlock handles raw HTML blocks for markdown.Options.HTML:
// hides comments and dangling </details>, renders <br> spacers, collapsible
// <details><summary>, and standalone local/data-URI <img> cards, falling back
// cleanly to subtle muted monospace for arbitrary HTML.
func (app *App) renderMarkdownHTMLBlock(rawHTML, baseDir string) {
	trimmed := strings.TrimSpace(rawHTML)
	if trimmed == "" {
		return
	}
	if isHTMLCommentsOnly(trimmed) || strings.EqualFold(trimmed, "</details>") {
		return
	}
	if brCount, ok := countStandaloneHTMLBreaks(trimmed); ok {
		ui.Box().Style(s.Width(s.Fill), s.Height(float32(min(brCount, 4))*Space2))
		return
	}
	if det, ok := parseHTMLDetailsBlock(trimmed); ok {
		summaryFn := func() string {
			if det.summary != "" {
				return det.summary
			}
			if app != nil {
				if app.themeRev != nil {
					app.themeRev.Get()
				}
				return app.msgs().MarkdownDetailsDefault()
			}
			return "Details"
		}
		if !det.complete {
			ui.Row().
				Style(
					s.Width(s.Fill),
					s.Padding(Space1, Space2),
					s.Radius(RadiusSM),
					s.Align(s.Center),
					s.Gap(Space1),
					s.Dynamic(func() s.Attr {
						if app != nil && app.themeRev != nil {
							app.themeRev.Get()
						}
						return s.Background(markdownQuoteSurface(app.currentTheme()))
					}),
				).
				Children(func() {
					ui.Text("▾").Style(s.FontSize(chatDetailFontSize), s.TextColor(s.Palette.TextMuted)).Unselectable()
					ui.Text(summaryFn).Style(
						s.Font(platformChatFont()),
						s.FontSize(14),
						s.FontWeight(s.Medium),
						s.TextColor(s.Palette.Text),
					)
				})
			return
		}

		expanded := ui.NewSignal(det.initialOpen)
		innerOpts := app.cloneMarkdownInnerOpts(nil, true)
		// Lazy <details> inner views mount outside the outer View's build group;
		// keeping ShareSelection on would leak them into MyGo's window-global
		// selection slice on every expand/collapse cycle.
		innerOpts.ShareSelection = false
		if baseDir != "" {
			bd := baseDir
			innerOpts.LoadImage = func(rawURL string) (ui.ImageSource, error) {
				return app.loadMarkdownImageAsyncSafeWithBaseDir(rawURL, bd)
			}
			innerOpts.HTML = func(rawHTML string) {
				app.renderMarkdownHTMLBlock(rawHTML, bd)
			}
		}
		bd := baseDir
		innerOpts.Block = func(childDoc *parser.Document, childIdx int) bool {
			return app.renderMarkdownCustomBlockWithLayout(childDoc, childIdx, 0, 0, nil, bd)
		}
		bodyPre := preprocessMarkdownForDisplay(det.body)

		ui.Column().
			Role(ui.RoleGroup).
			Label(summaryFn).
			Style(
				s.Width(s.Fill),
				s.Radius(RadiusMD),
				s.BorderWidth(1),
				s.Overflow(s.Clip),
				s.Dynamic(func() s.Attr {
					if app != nil && app.themeRev != nil {
						app.themeRev.Get()
					}
					spec := app.currentTheme()
					return s.Of(
						s.Background(spec.Tokens.CardBg),
						s.BorderColor(spec.Tokens.HairlineBorder),
					)
				}),
			).
			Children(func() {
				hdr := ui.ButtonBase().
					Role(ui.RoleButton).
					Label(summaryFn).
					Expanded(expanded.Get).
					KeepFocus().
					TabStop(false).
					Style(
						s.Width(s.Fill),
						s.Padding(SpaceTight, SpaceSnug),
						s.Cursor(s.CursorPointer),
						s.Hover(s.Background(s.Palette.SurfaceHover)),
					)
				hdr.Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(SpaceTight)).Children(func() {
						ui.Text(func() string {
							if expanded.Get() {
								return "▾"
							}
							return "▸"
						}).Style(s.FontSize(chatDetailFontSize), s.TextColor(s.Palette.TextMuted), s.NoShrink(true)).Unselectable()
						ui.Text(summaryFn).Style(
							s.Font(platformChatFont()),
							s.FontSize(14),
							s.FontWeight(s.Medium),
							s.Grow(1),
							s.MinWidth(0),
							s.TextColor(s.Palette.Text),
						)
					})
				})
				hdr.OnClick(func() {
					expanded.Update(func(v bool) bool { return !v })
				})

				if bodyPre != "" {
					ui.Show(expanded.Get, func() {
						ui.Column().
							Style(
								s.Width(s.Fill),
								s.Padding(Space2, SpaceSnug),
								s.BorderWidth(1, 0, 0, 0),
								s.Dynamic(func() s.Attr {
									if app != nil && app.themeRev != nil {
										app.themeRev.Get()
									}
									return s.BorderColor(markdownHairline(app.currentTheme()).Alpha(0.60))
								}),
							).
							Children(func() {
								markdown.View(bodyPre, innerOpts)
							})
					})
				}
			})
		return
	}
	if imgRefs, ok := parseStandaloneLocalHTMLImages(trimmed); ok {
		keyHash := hashMarkdownTextKey(trimmed).hash
		app.renderInlineImageStripWithBaseDir(fmt.Sprintf("md-html-img-%x", keyHash), imgRefs, false, baseDir)
		return
	}

	// Fallback: subtle muted monospace for arbitrary raw HTML blocks.
	ui.Text(rawHTML).Style(
		s.Font(platformCodeFont()),
		s.FontSize(chatBodyFontSize*chatCodeSizeRatio),
		s.LineHeight(chatCodeLineHeight),
		s.TextColor(s.Palette.TextMuted),
	)
}

func stripQuotePrefixLine(line string, nestedInContainer bool) string {
	i := 0
	if nestedInContainer {
		for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
			i++
		}
	} else {
		for i < len(line) && i < 3 && line[i] == ' ' {
			i++
		}
	}
	if i < len(line) && line[i] == '>' {
		i++
		if i < len(line) && line[i] == ' ' {
			i++
		} else if i < len(line) && line[i] == '\t' {
			return "   " + line[i+1:]
		}
		return line[i:]
	}
	return line
}

func parseGFMAlertMarkerLine(line string) (parser.Alert, string, bool) {
	s := strings.TrimSpace(line)
	if len(s) < 4 || s[0] != '[' || s[1] != '!' {
		return parser.NoAlert, "", false
	}
	closeIdx := strings.IndexByte(s, ']')
	if closeIdx < 0 {
		return parser.NoAlert, "", false
	}
	name := s[2:closeIdx]
	var kind parser.Alert
	switch {
	case strings.EqualFold(name, "NOTE"):
		kind = parser.AlertNote
	case strings.EqualFold(name, "TIP"):
		kind = parser.AlertTip
	case strings.EqualFold(name, "IMPORTANT"):
		kind = parser.AlertImportant
	case strings.EqualFold(name, "WARNING"):
		kind = parser.AlertWarning
	case strings.EqualFold(name, "CAUTION"):
		kind = parser.AlertCaution
	default:
		return parser.NoAlert, "", false
	}
	rest := strings.TrimSpace(s[closeIdx+1:])
	return kind, rest, true
}

func extractQuoteInnerMarkdown(fullSrc string, b *parser.Block) (string, parser.Alert) {
	if b == nil || b.Start < 0 || b.End <= b.Start || b.End > len(fullSrc) {
		return "", parser.NoAlert
	}
	raw := strings.ReplaceAll(fullSrc[b.Start:b.End], "\r\n", "\n")
	raw = strings.ReplaceAll(raw, "\r", "\n")
	lines := strings.Split(raw, "\n")
	nested := b.Parent > 0
	for idx, ln := range lines {
		lines[idx] = stripQuotePrefixLine(ln, nested)
	}
	alertKind := b.Alert
	startIdx := 0
	for startIdx < len(lines) && strings.TrimSpace(lines[startIdx]) == "" {
		startIdx++
	}
	if startIdx < len(lines) {
		if kind, rest, ok := parseGFMAlertMarkerLine(lines[startIdx]); ok {
			alertKind = kind
			if rest != "" {
				lines[startIdx] = rest
			} else {
				startIdx++
				for startIdx < len(lines) && strings.TrimSpace(lines[startIdx]) == "" {
					startIdx++
				}
				lines = lines[startIdx:]
			}
		} else if b.Alert != parser.NoAlert {
			wantMarker := "[!" + b.Alert.String() + "]"
			if strings.EqualFold(strings.TrimSpace(lines[startIdx]), wantMarker) {
				startIdx++
				for startIdx < len(lines) && strings.TrimSpace(lines[startIdx]) == "" {
					startIdx++
				}
				lines = lines[startIdx:]
			}
		}
	}
	out := strings.TrimRight(strings.Join(lines, "\n"), " \t\n")
	if strings.TrimSpace(out) == "" {
		return "", alertKind
	}
	return out, alertKind
}

func (app *App) markdownAlertTitle(kind parser.Alert) string {
	m := app.msgs()
	switch kind {
	case parser.AlertNote:
		return m.MarkdownAlertNote()
	case parser.AlertTip:
		return m.MarkdownAlertTip()
	case parser.AlertImportant:
		return m.MarkdownAlertImportant()
	case parser.AlertWarning:
		return m.MarkdownAlertWarning()
	case parser.AlertCaution:
		return m.MarkdownAlertCaution()
	default:
		return ""
	}
}

func (app *App) markdownTableFitsMeasure(
	c *ui.Context,
	totalNatW float32,
	containerMaxW float32,
	dynamicContainerW func() float32,
	ancestorIndent float32,
) bool {
	if c == nil && containerMaxW <= 0 && dynamicContainerW == nil {
		return true
	}
	var avail float32
	switch {
	case dynamicContainerW != nil:
		avail = dynamicContainerW()
	case containerMaxW > 0:
		avail = containerMaxW
	default:
		if app.shellRev != nil {
			app.shellRev.Get()
		}
		if app.settingsRev != nil {
			app.settingsRev.Get()
		}
		winW := c.Size().Get().Width
		if winW <= 0 {
			return true
		}
		avail = app.estimatedCenterWidth(winW) - 56
		maxCol := float32(760) - timelineFocusSlotW
		if app.wideReading {
			maxCol = float32(1120) - timelineFocusSlotW
		}
		if avail > maxCol {
			avail = maxCol
		}
	}
	avail -= ancestorIndent
	if avail < 160 {
		avail = 160
	}
	return totalNatW <= avail
}

func buildProtocolTableFromCells(headerCells []ledgerTableCell, bodyRows [][]ledgerTableCell, aligns []parser.Align) protocol.MarkdownTable {
	headers := make([]string, len(headerCells))
	for i, c := range headerCells {
		headers[i] = c.raw
	}
	alignStrs := make([]string, len(headerCells))
	for i := 0; i < len(headerCells) && i < len(aligns); i++ {
		switch aligns[i] {
		case parser.AlignLeft:
			alignStrs[i] = "left"
		case parser.AlignCenter:
			alignStrs[i] = "center"
		case parser.AlignRight:
			alignStrs[i] = "right"
		}
	}
	rows := make([][]string, len(bodyRows))
	for rIdx, row := range bodyRows {
		outRow := make([]string, len(headerCells))
		for cIdx := 0; cIdx < len(headerCells) && cIdx < len(row); cIdx++ {
			outRow[cIdx] = row[cIdx].raw
		}
		rows[rIdx] = outRow
	}
	return protocol.MarkdownTable{
		Headers:    headers,
		Alignments: alignStrs,
		Rows:       rows,
	}
}

func (app *App) renderEditorialLedgerTable(
	d *parser.Document,
	i int,
	b *parser.Block,
	containerMaxW float32,
	quoteDepth int,
	dynamicContainerW func() float32,
	baseDir string,
) bool {
	fullSrc := d.Source()
	if b.Start < 0 || b.End <= b.Start || b.End > len(fullSrc) {
		return false
	}
	app.captureMarkdownImageScopeSnapshotWithBaseDir(baseDir)

	tableSrc := fullSrc[b.Start:b.End]
	tables := app.cachedMarkdownTables(tableSrc)
	if app.mdOpts.Theme == nil || app.mdTableInnerOpts.Theme == nil {
		app.configureMarkdownOptions()
	}

	var headerCells []ledgerTableCell
	var bodyRows [][]ledgerTableCell
	for rowIdx := range d.Children(i) {
		rb := d.Block(rowIdx)
		if rb == nil || rb.Kind != parser.TableRow {
			continue
		}
		var cells []ledgerTableCell
		for cellIdx := range d.Children(rowIdx) {
			cb := d.Block(cellIdx)
			if cb == nil || cb.Kind != parser.TableCell {
				continue
			}
			raw := ""
			if cb.Start >= 0 && cb.End > cb.Start && cb.End <= len(fullSrc) {
				raw = unescapeTableCellPipes(strings.TrimSpace(fullSrc[cb.Start:cb.End]))
			}
			inlines := d.Inlines(cellIdx)
			measureLines := plainLinesWithoutInlineFormattingHTML(inlines)
			plain := strings.TrimSpace(strings.Join(measureLines, " "))
			if raw == "" && plain != "" {
				raw = plain
			}
			cells = append(cells, ledgerTableCell{raw: raw, plain: plain, measureLines: measureLines})
		}
		if rb.Header && len(headerCells) == 0 {
			headerCells = cells
		} else {
			bodyRows = append(bodyRows, cells)
		}
	}

	var tbl protocol.MarkdownTable
	if len(tables) > 0 {
		tbl = tables[0]
	}
	if len(headerCells) == 0 && len(tbl.Headers) > 0 {
		headerCells = make([]ledgerTableCell, len(tbl.Headers))
		for k, h := range tbl.Headers {
			h = unescapeTableCellPipes(strings.TrimSpace(h))
			headerCells[k] = ledgerTableCell{raw: h, plain: h, measureLines: []string{h}}
		}
	}
	if len(bodyRows) == 0 && len(tbl.Rows) > 0 {
		bodyRows = make([][]ledgerTableCell, len(tbl.Rows))
		for rIdx, row := range tbl.Rows {
			cells := make([]ledgerTableCell, len(row))
			for k, val := range row {
				val = unescapeTableCellPipes(strings.TrimSpace(val))
				cells[k] = ledgerTableCell{raw: val, plain: val, measureLines: []string{val}}
			}
			bodyRows[rIdx] = cells
		}
	}

	numCols := max(len(b.Align), len(headerCells))
	for _, row := range bodyRows {
		if len(row) > numCols {
			numCols = len(row)
		}
	}
	if numCols == 0 {
		return false
	}
	for len(headerCells) < numCols {
		headerCells = append(headerCells, ledgerTableCell{})
	}
	for rIdx := range bodyRows {
		for len(bodyRows[rIdx]) < numCols {
			bodyRows[rIdx] = append(bodyRows[rIdx], ledgerTableCell{})
		}
	}

	// Keep exported tbl 1:1 aligned with MyGo's parsed headerCells and bodyRows.
	if len(tables) == 0 || len(tbl.Headers) != len(headerCells) || len(tbl.Rows) != len(bodyRows) {
		tbl = buildProtocolTableFromCells(headerCells, bodyRows, b.Align)
	}

	aligns := make([]s.Alignment, numCols)
	for k := 0; k < numCols; k++ {
		aligns[k] = s.Start
		if k < len(b.Align) {
			switch b.Align[k] {
			case parser.AlignCenter:
				aligns[k] = s.Center
			case parser.AlignRight:
				aligns[k] = s.End
			}
		}
	}

	colPads := make([][2]float32, numCols)
	for k := 0; k < numCols; k++ {
		startPad := Space3
		if k == 0 {
			startPad = 0
		}
		endPad := Space3
		if k == numCols-1 {
			endPad = 0
		}
		colPads[k] = [2]float32{startPad, endPad}
	}

	c := ui.Current()
	headerMeasureAttr := s.Of(s.Font(platformChatFont()), s.FontSize(14), s.FontWeight(s.Semibold), s.FontFeatures("tnum"))
	bodyMeasureAttr := s.Of(s.Font(platformChatFont()), s.FontSize(14), s.FontFeatures("tnum"))
	measureText := func(txt string, attr s.Attr) float32 {
		if txt == "" {
			return 0
		}
		if c != nil {
			if l := c.ShapeText(txt, attr, 0); l != nil {
				return l.Width
			}
		}
		return float32(utf8.RuneCountInString(txt)) * 9
	}
	codeMeasureAttr := s.Of(s.Font(platformCodeFont()), s.FontSize(13), s.FontFeatures("tnum"))
	measureCell := func(cell ledgerTableCell, attr s.Attr) float32 {
		var widest float32
		if len(cell.measureLines) == 0 {
			widest = measureText(cell.plain, attr)
		} else {
			for _, ln := range cell.measureLines {
				if w := measureText(ln, attr); w > widest {
					widest = w
				}
			}
		}
		if widest > 0 && strings.ContainsRune(cell.raw, '`') {
			codeLines := cell.measureLines
			if len(codeLines) == 0 {
				codeLines = []string{cell.plain}
			}
			var codeW float32
			for _, ln := range codeLines {
				ln = strings.ReplaceAll(ln, "`", "")
				if w := measureText(ln, codeMeasureAttr); w > codeW {
					codeW = w
				}
			}
			codeW += Space2
			if codeW > widest {
				widest = codeW
			}
		}
		return widest
	}

	maxColW := float32(markdownTableMaxColWidth)
	if numCols <= 3 {
		maxColW = float32(markdownTableWideColWidth)
	}
	measureRowCap := min(len(bodyRows), markdownTableMeasureRowCap)
	colW := make([]float32, numCols)
	for k := 0; k < numCols; k++ {
		maxW := measureCell(headerCells[k], headerMeasureAttr)
		for rIdx := 0; rIdx < measureRowCap; rIdx++ {
			if w := measureCell(bodyRows[rIdx][k], bodyMeasureAttr); w > maxW {
				maxW = w
			}
		}
		if maxW < float32(markdownTableMinColWidth) {
			maxW = float32(markdownTableMinColWidth)
		} else if maxW > maxColW {
			maxW = maxColW
		}
		colW[k] = float32(math.Ceil(float64(maxW))) + colPads[k][0] + colPads[k][1]
	}

	totalNatW := float32(0)
	for _, w := range colW {
		totalNatW += w
	}

	// Account for enclosing list and blockquote indentation so nested tables
	// activate horizontal scrolling cleanly instead of clipping.
	var listDepth, quoteAncestors int
	for p := b.Parent; p > 0; {
		pb := d.Block(p)
		if pb == nil {
			break
		}
		switch pb.Kind {
		case parser.List:
			listDepth++
		case parser.Quote:
			quoteAncestors++
		}
		p = pb.Parent
	}
	ancestorIndent := float32(listDepth)*24 + float32(quoteAncestors+quoteDepth)*28

	cellTheme := *app.mdOpts.Theme
	cellTheme.FontSize = 14
	cellTheme.LineHeight = 21.0 / 14.0
	cellTheme.CodeSize = 12.0 / 14.0
	cellTheme.InlineCodeSize = 12.0 / 14.0
	cellTheme.CodeLineHeight = 18.0 / 12.0
	cellTheme.BlockSpacing = 0
	cellOpts := app.cloneMarkdownInnerOpts(&cellTheme, false)
	if baseDir != "" {
		bd := baseDir
		cellOpts.LoadImage = func(rawURL string) (ui.ImageSource, error) {
			return app.loadMarkdownImageAsyncSafeWithBaseDir(rawURL, bd)
		}
		cellOpts.HTML = func(rawHTML string) {
			app.renderMarkdownHTMLBlock(rawHTML, bd)
		}
	}

	parentDefs := extractParentMarkdownDefs(d)
	totalCells := (len(bodyRows) + 1) * numCols
	useMarkdownForAllCells := totalCells <= markdownTableFullMarkdownCellCap
	nestedMarkdownCells := 0

	renderCellContent := func(cell ledgerTableCell, align s.Alignment, isHeader bool) {
		hasMD := tableCellHasInlineMarkdown(cell.raw)
		if ((useMarkdownForAllCells && cell.raw != "") || hasMD) && nestedMarkdownCells < markdownTableNestedViewCap {
			cellSrc := guardTableCellInlineMarkdown(cell.raw)
			if cellSrc != "" {
				cellSrc = appendParentMarkdownDefs(cellSrc, parentDefs)
				extra := s.Of(s.Width(s.Fill), s.TextAlign(align), s.FontFeatures("tnum"))
				if isHeader {
					extra = s.Of(extra, s.FontWeight(s.Semibold))
				}
				nestedMarkdownCells++
				markdown.View(cellSrc, cellOpts).Style(extra)
				return
			}
		}
		textAttr := s.Of(
			s.Width(s.Fill),
			s.Font(platformChatFont()),
			s.FontSize(14),
			s.LineHeight(21.0/14.0),
			s.FontFeatures("tnum"),
			s.TextAlign(align),
			s.TextColor(s.Palette.Text),
		)
		if isHeader {
			textAttr = s.Of(textAttr, s.FontWeight(s.Semibold))
		}
		ui.Text(cell.plain).Style(textAttr)
	}

	rowCount := len(tbl.Rows)
	colCount := len(tbl.Headers)
	m := app.msgs()

	// Hoist tableFitsMeasure to a single ui.Memo[bool] per table so wide/tall
	// tables do not recompute layout geometry on every cell's s.Dynamic closure.
	var fitsMemo *ui.Memo[bool]
	if c != nil || containerMaxW > 0 || dynamicContainerW != nil {
		fitsMemo = ui.NewMemo(func() bool {
			return app.markdownTableFitsMeasure(c, totalNatW, containerMaxW, dynamicContainerW, ancestorIndent)
		})
	}
	tableFitsMeasure := func() bool {
		if fitsMemo == nil {
			return true
		}
		return fitsMemo.Get()
	}

	tableKey := fmt.Sprintf("md-tbl-%x-%d-%d", hashMarkdownTextKey(tableSrc).hash, b.Start, quoteDepth)
	totalBodyRows := len(bodyRows)
	inlineRowLimit := min(totalBodyRows, markdownTableMaxInlineRows)
	initialShownRows := totalBodyRows
	if totalBodyRows > markdownTableWindowThreshold {
		initialShownRows = min(markdownTableInitialRows, totalBodyRows)
		if saved := app.markdownTableVisibleRows(tableKey, initialShownRows); saved > 0 {
			if saved > inlineRowLimit {
				saved = inlineRowLimit
			}
			if saved < initialShownRows {
				saved = initialShownRows
			}
			initialShownRows = saved
		}
	}
	shownRowsSig := ui.NewSignal(initialShownRows)

	renderMiniBtn := func(key, label string, onClick func()) {
		btn := ui.ButtonBase().Key(key).
			Role(ui.RoleButton).
			Label(label).
			KeepFocus().
			TabStop(false).
			Style(
				s.Padding(2, SpaceTight),
				s.Radius(RadiusSM),
				s.Cursor(s.CursorPointer),
				s.Hover(s.Background(s.Palette.SurfaceHover)),
				s.Dynamic(func() s.Attr {
					if app.themeRev != nil {
						app.themeRev.Get()
					}
					return s.Pressed(s.Background(app.currentTheme().Tokens.MenuSelectedBg))
				}),
			)
		btn.Children(func() {
			ui.Text(label).Style(s.Font(platformChatFont()), s.FontSize(chatDetailFontSize), s.SingleLine(true), s.TextColor(s.Palette.TextMuted))
		})
		btn.OnClick(onClick)
	}

	ui.Column().Key(fmt.Sprintf("md-table-card-%d", b.Start)).
		Style(s.Width(s.Fill)).
		Children(func() {
			// Flush transparent top action bar.
			ui.Row().
				Style(
					s.Width(s.Fill),
					s.Padding(0, 0, SpaceTight, 0),
					s.Gap(Space1),
					s.Align(s.Center),
				).
				Children(func() {
					ui.Text(m.MarkdownTableHeader(rowCount, colCount)).
						Style(
							s.Font(platformChatFont()),
							s.FontSize(chatDetailFontSize),
							s.FontWeight(s.Medium),
							s.FontFeatures("tnum"),
							s.SingleLine(true),
							s.TextColor(s.Palette.TextMuted),
						).
						Unselectable()
					ui.Spacer()

					renderMiniBtn(fmt.Sprintf("md-tbl-tsv-%d", b.Start), m.PreviewCopyExcel(), func() {
						app.writeClipboardText(client.FormatMarkdownTableTSV(tbl))
						app.showToastSuccess(app.msgs().PreviewCopiedTSVToast())
					})
					renderMiniBtn(fmt.Sprintf("md-tbl-csv-%d", b.Start), m.PreviewExportCSV(), func() {
						app.exportMarkdownTableCSV(tbl, "table.csv")
					})
					renderMiniBtn(fmt.Sprintf("md-tbl-expand-%d", b.Start), m.MarkdownTableExpand(), func() {
						app.openMarkdownTablePreview(tbl)
					})
				})

			// Windowed Editorial Ledger grid: when >20 body rows, show the first
			// 12 rows inline with a footer for +40 / show-all (<=120) / expand modal
			// / collapse; nested markdown.View cells are capped at 64 per table.
			ui.DynamicOn(func() int {
				shown := shownRowsSig.Get()
				if shown < 1 {
					shown = 1
				}
				if shown > inlineRowLimit {
					shown = inlineRowLimit
				}
				return shown
			}, func(shownRows int) {
				nestedMarkdownCells = 0
				// Booktabs / Editorial Ledger table grid: when the table fits the container
				// measure, omit ScrollX so columns stretch flush edge-to-edge under the
				// action bar; when wider than the viewport, switch to ScrollX + fixed
				// measured widths so wide tables scroll horizontally without clipping.
				ui.Column().Style(
					s.Width(s.Fill),
					s.Dynamic(func() s.Attr {
						if tableFitsMeasure() {
							return s.Attr{}
						}
						return s.Overflow(s.ScrollX)
					}),
				).Children(func() {
					ui.Column().Role(ui.RoleTable).
						Style(
							s.Dynamic(func() s.Attr {
								if tableFitsMeasure() {
									return s.Width(s.Fill)
								}
								return s.Of(s.Width(totalNatW), s.NoShrink(true))
							}),
						).
						Children(func() {
							cellSizing := func(k int) s.Attr {
								return s.Dynamic(func() s.Attr {
									if tableFitsMeasure() {
										return s.Of(s.Grow(colW[k]), s.MinWidth(0))
									}
									return s.Of(s.Width(colW[k]), s.MinWidth(colW[k]), s.NoShrink(true))
								})
							}

							// Header row
							ui.Row().Role(ui.RoleRow).
								Style(
									s.Width(s.Fill),
									s.Align(s.Start),
									s.BorderWidth(0, 0, 1, 0),
									s.Dynamic(func() s.Attr {
										if app.themeRev != nil {
											app.themeRev.Get()
										}
										return s.BorderColor(markdownHairline(app.currentTheme()))
									}),
								).
								Children(func() {
									for k := range numCols {
										colIdx := k
										cell := headerCells[colIdx]
										startPad, endPad := colPads[colIdx][0], colPads[colIdx][1]
										ui.Column().
											Role(ui.RoleColumnHeader).
											Label(cell.plain).
											Style(
												cellSizing(colIdx),
												s.Padding(Space2, endPad, Space2, startPad),
											).
											Children(func() {
												renderCellContent(cell, aligns[colIdx], true)
											})
									}
								})

							// Body rows (windowed)
							visibleRows := min(shownRows, totalBodyRows)
							for rIdx := 0; rIdx < visibleRows; rIdx++ {
								row := bodyRows[rIdx]
								isLast := rIdx == visibleRows-1
								ui.Row().Role(ui.RoleRow).
									Style(
										s.Width(s.Fill),
										s.Align(s.Start),
										s.BorderWidth(0, 0, 1, 0),
										s.Dynamic(func() s.Attr {
											if app.themeRev != nil {
												app.themeRev.Get()
											}
											hairline := markdownHairline(app.currentTheme())
											if isLast {
												return s.BorderColor(hairline.Alpha(0.75))
											}
											return s.BorderColor(hairline.Alpha(0.55))
										}),
									).
									Children(func() {
										for k := range numCols {
											colIdx := k
											cell := row[colIdx]
											startPad, endPad := colPads[colIdx][0], colPads[colIdx][1]
											ui.Column().
												Role(ui.RoleCell).
												Label(cell.plain).
												Style(
													cellSizing(colIdx),
													s.Padding(Space2, endPad, Space2, startPad),
												).
												Children(func() {
													renderCellContent(cell, aligns[colIdx], false)
												})
										}
									})
							}
						})
				})

				if totalBodyRows > markdownTableWindowThreshold {
					needFooter := shownRows < totalBodyRows || shownRows > initialShownRows || totalBodyRows > markdownTableMaxInlineRows
					if !needFooter {
						return
					}
					ui.Row().
						Style(
							s.Width(s.Fill),
							s.Padding(SpaceTight, 0, 0, 0),
							s.Gap(Space1),
							s.Align(s.Center),
							s.Wrap(true),
						).
						Children(func() {
							if shownRows < totalBodyRows && shownRows < inlineRowLimit {
								more := min(markdownTableStepRows, inlineRowLimit-shownRows)
								nextShown := shownRows + more
								renderMiniBtn(
									fmt.Sprintf("md-tbl-more-%d-%d", b.Start, shownRows),
									m.MarkdownTableShowMore(more, shownRows, totalBodyRows),
									func() {
										shownRowsSig.Set(nextShown)
										app.setMarkdownTableVisibleRows(tableKey, nextShown)
									},
								)
							}
							if shownRows < totalBodyRows && totalBodyRows <= markdownTableMaxInlineRows && totalBodyRows-shownRows > markdownTableStepRows {
								renderMiniBtn(
									fmt.Sprintf("md-tbl-all-%d", b.Start),
									m.MarkdownTableShowAll(totalBodyRows),
									func() {
										shownRowsSig.Set(totalBodyRows)
										app.setMarkdownTableVisibleRows(tableKey, totalBodyRows)
									},
								)
							}
							renderMiniBtn(
								fmt.Sprintf("md-tbl-modal-%d", b.Start),
								m.MarkdownTableExpand(),
								func() {
									app.openMarkdownTablePreview(tbl)
								},
							)
							if shownRows > initialShownRows {
								renderMiniBtn(
									fmt.Sprintf("md-tbl-collapse-%d", b.Start),
									m.MarkdownTableCollapse(),
									func() {
										shownRowsSig.Set(initialShownRows)
										app.setMarkdownTableVisibleRows(tableKey, initialShownRows)
									},
								)
							}
						})
				}
			})
		})
	return true
}

func (app *App) renderEditorialQuoteOrAlert(
	d *parser.Document,
	b *parser.Block,
	containerMaxW float32,
	quoteDepth int,
	dynamicContainerW func() float32,
	baseDir string,
) bool {
	innerSrc, alertKind := extractQuoteInnerMarkdown(d.Source(), b)
	if innerSrc == "" {
		return false
	}
	if app.mdOpts.Theme == nil || app.mdTableInnerOpts.Theme == nil {
		app.configureMarkdownOptions()
	}
	app.captureMarkdownImageScopeSnapshotWithBaseDir(baseDir)

	spec := app.currentTheme()
	if spec.UI == nil {
		return false
	}

	parentDefs := extractParentMarkdownDefs(d)
	innerSrc = appendParentMarkdownDefs(innerSrc, parentDefs)

	configureNestedOpts := func(opts *markdown.Options) {
		if baseDir != "" {
			bd := baseDir
			opts.LoadImage = func(rawURL string) (ui.ImageSource, error) {
				return app.loadMarkdownImageAsyncSafeWithBaseDir(rawURL, bd)
			}
			opts.HTML = func(rawHTML string) {
				app.renderMarkdownHTMLBlock(rawHTML, bd)
			}
		}
		if quoteDepth < markdownMaxCustomQuoteDepth {
			nextDepth := quoteDepth + 1
			mw := containerMaxW
			dynW := dynamicContainerW
			bd := baseDir
			opts.Block = func(childDoc *parser.Document, childIdx int) bool {
				return app.renderMarkdownCustomBlockWithLayout(childDoc, childIdx, mw, nextDepth, dynW, bd)
			}
		}
	}

	if alertKind == parser.NoAlert {
		quoteTheme := *app.mdOpts.Theme
		quoteTheme.Text = quoteTheme.QuoteText
		quoteOpts := app.cloneMarkdownInnerOpts(&quoteTheme, true)
		configureNestedOpts(quoteOpts)

		ui.Box().Key(fmt.Sprintf("md-quote-%d-%d", quoteDepth, b.Start)).
			Role(ui.RoleGroup).
			Style(
				s.Width(s.Fill),
				s.Radius(RadiusMD),
				s.Overflow(s.Clip),
				s.Dynamic(func() s.Attr {
					if app.themeRev != nil {
						app.themeRev.Get()
					}
					return s.Background(markdownQuoteSurface(app.currentTheme()))
				}),
			).
			Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Stretch)).Children(func() {
					ui.Box().Style(
						s.Width(2),
						s.Margin(Space2, 0, Space2, Space2),
						s.Radius(1),
						s.NoShrink(true),
						s.Dynamic(func() s.Attr {
							if app.themeRev != nil {
								app.themeRev.Get()
							}
							return s.Background(markdownQuoteBarColor(app.currentTheme()))
						}),
					)
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Padding(SpaceSnug, Space3, SpaceSnug, Space3)).Children(func() {
						markdown.View(innerSrc, quoteOpts)
					})
				})
			})
		return true
	}

	alertIdx := int(alertKind) - 1
	alertTitleFn := func() string {
		if app.themeRev != nil {
			app.themeRev.Get()
		}
		return app.markdownAlertTitle(alertKind)
	}
	alertTheme := *app.mdOpts.Theme
	alertTheme.Text = spec.UI.Text
	alertOpts := app.cloneMarkdownInnerOpts(&alertTheme, true)
	configureNestedOpts(alertOpts)

	ui.Box().Key(fmt.Sprintf("md-alert-%d-%d", quoteDepth, b.Start)).
		Role(ui.RoleGroup).
		Label(alertTitleFn).
		Style(
			s.Width(s.Fill),
			s.Radius(RadiusLG),
			s.Overflow(s.Clip),
			s.BorderWidth(1),
			s.Dynamic(func() s.Attr {
				if app.themeRev != nil {
					app.themeRev.Get()
				}
				_, bg, border, _ := markdownAlertColors(app.currentTheme(), alertIdx)
				return s.Of(s.Background(bg), s.BorderColor(border))
			}),
		).
		Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Stretch)).Children(func() {
				ui.Box().Style(
					s.Width(2),
					s.Margin(Space2, 0, Space2, Space2),
					s.Radius(1),
					s.NoShrink(true),
					s.Dynamic(func() s.Attr {
						if app.themeRev != nil {
							app.themeRev.Get()
						}
						_, _, _, bar := markdownAlertColors(app.currentTheme(), alertIdx)
						return s.Background(bar)
					}),
				)
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Padding(SpaceSnug, Space3, SpaceSnug, Space3), s.Gap(Space1)).Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(SpaceTight)).Children(func() {
						if ic := markdownAlertIcon(alertKind); ic != nil {
							ui.Icon(ic).Style(
								s.Width(15),
								s.Height(15),
								s.NoShrink(true),
								s.Dynamic(func() s.Attr {
									if app.themeRev != nil {
										app.themeRev.Get()
									}
									ink, _, _, _ := markdownAlertColors(app.currentTheme(), alertIdx)
									return s.TextColor(ink)
								}),
							)
						}
						ui.Text(alertTitleFn).Style(
							s.Font(platformChatFont()),
							s.FontSize(14),
							s.FontWeight(s.Semibold),
							s.SingleLine(true),
							s.Dynamic(func() s.Attr {
								if app.themeRev != nil {
									app.themeRev.Get()
								}
								ink, _, _, _ := markdownAlertColors(app.currentTheme(), alertIdx)
								return s.TextColor(ink)
							}),
						)
					})
					markdown.View(innerSrc, alertOpts)
				})
			})
		})
	return true
}

// renderMarkdownCustomBlock renders Skein-native Editorial Ledger GFM tables,
// Atelier Editorial blockquotes & GitHub alerts, Antigravity ````carousel`
// image strips, and inline/mixed-paragraph image cards directly inside
// Markdown views without unbounded recursion.
func (app *App) renderMarkdownCustomBlock(d *parser.Document, i int) bool {
	return app.renderMarkdownCustomBlockWithLayout(d, i, 0, 0, nil, "")
}

func (app *App) renderMarkdownCustomBlockWithLayout(
	d *parser.Document,
	i int,
	containerMaxW float32,
	quoteDepth int,
	dynamicContainerW func() float32,
	baseDir string,
) bool {
	if app == nil || d == nil {
		return false
	}
	b := d.Block(i)
	if b == nil {
		return false
	}
	// While streaming, only defer open tail Paragraphs (MyGo's unheal() bumps
	// b.rev++ on Paragraphs when SetStreaming(false) fires). Render Tables,
	// Quotes/Alerts, and Carousels LIVE so trailing blocks never get stuck
	// in default styling after stream completion.
	if d.Streaming() && b.Open && b.Kind == parser.Paragraph {
		app.captureMarkdownImageScopeSnapshotWithBaseDir(baseDir)
		return false
	}

	// 1. Antigravity ````carousel` fenced image showcase blocks (live once >= 1 image parsed).
	if b.Kind == parser.CodeBlock && b.Fenced && protocol.IsCarouselFenceInfo(b.Info()) {
		refs := protocol.ExtractCarouselImages(d.Lines(i))
		if len(refs) == 0 {
			return false
		}
		keyPrefix := fmt.Sprintf("md-carousel-%s-%d-%d", app.activeThreadID, quoteDepth, b.Start)
		app.renderInlineImageStripWithBaseDir(keyPrefix, refs, false, baseDir)
		return true
	}

	// 1b. Oversized code blocks (>160 lines, >20 KiB, or a >4096-byte line) render
	// through the windowed 48-line tokenized well so giant blocks never freeze.
	if b.Kind == parser.CodeBlock && !protocol.IsCarouselFenceInfo(b.Info()) && markdownCodeBlockNeedsWindowing(d, i, b) {
		app.renderWindowedOversizedCodeBlock(d, i, b, quoteDepth)
		return true
	}

	// 2. Completed paragraphs containing local/workspace/data-URI ![alt](url) images.
	if b.Kind == parser.Paragraph {
		if quoteDepth > markdownMaxCustomQuoteDepth {
			return false
		}
		items, stripSpans, hasOther := extractParagraphLocalImages(d, i)
		if len(items) == 0 {
			return false
		}
		keyPrefix := fmt.Sprintf("md-img-para-%s-%d-%d", app.activeThreadID, quoteDepth, b.Start)
		if !hasOther {
			app.renderInlineImageStripItems(keyPrefix, items, false, false, baseDir)
			return true
		}
		if app.mdTableInnerOpts.Theme == nil {
			app.configureMarkdownOptions()
		}
		textOnlySrc := stripParagraphImageSpans(d, i, b, stripSpans)
		mixedOpts := app.cloneMarkdownInnerOpts(nil, false)
		if baseDir != "" {
			bd := baseDir
			mixedOpts.LoadImage = func(rawURL string) (ui.ImageSource, error) {
				return app.loadMarkdownImageAsyncSafeWithBaseDir(rawURL, bd)
			}
			mixedOpts.HTML = func(rawHTML string) {
				app.renderMarkdownHTMLBlock(rawHTML, bd)
			}
		}
		if textOnlySrc != "" {
			textOnlySrc = appendParentMarkdownDefs(textOnlySrc, extractParentMarkdownDefs(d))
		}
		ui.Column().Key(fmt.Sprintf("md-mixed-para-%d-%d", quoteDepth, b.Start)).
			Style(s.Width(s.Fill), s.Gap(Space2)).
			Children(func() {
				if textOnlySrc != "" {
					markdown.View(textOnlySrc, mixedOpts)
				}
				app.renderInlineImageStripItems(fmt.Sprintf("md-mixed-img-%s-%d-%d", app.activeThreadID, quoteDepth, b.Start), items, false, false, baseDir)
			})
		return true
	}

	// 3. Atelier Editorial blockquotes & GitHub alerts (rendered live while streaming).
	if b.Kind == parser.Quote {
		return app.renderEditorialQuoteOrAlert(d, b, containerMaxW, quoteDepth, dynamicContainerW, baseDir)
	}

	// 4. GFM pipe tables as flush Editorial Ledger grids with Office action bar (live while streaming).
	if b.Kind == parser.Table {
		return app.renderEditorialLedgerTable(d, i, b, containerMaxW, quoteDepth, dynamicContainerW, baseDir)
	}

	return false
}

func (app *App) exportMarkdownTableCSV(tbl protocol.MarkdownTable, defaultName string) {
	csvBytes := []byte(client.FormatMarkdownTableCSV(tbl, true))
	if app.saveBytesFunc != nil || app.headless {
		dest, err := app.saveBytesViaDialog(defaultName, csvBytes)
		if err != nil {
			app.showToastError(err.Error())
		} else if dest != "" {
			app.showToastSuccess(app.msgs().PreviewExportedCSVToast(dest))
		}
		return
	}
	app.bgWG.Add(1)
	go func() {
		defer app.bgWG.Done()
		dest, err := app.saveBytesViaDialog(defaultName, csvBytes)
		var out pendingRemoteFileActionOutcome
		out.name = defaultName
		if err != nil {
			out.err = err.Error()
		} else if dest != "" {
			out.savedPath = dest
		}
		if out.err != "" || out.savedPath != "" {
			app.officeMu.Lock()
			app.pendingOffice.remoteFileActions = append(app.pendingOffice.remoteFileActions, out)
			app.officeMu.Unlock()
			app.invalidateUI()
		}
	}()
}

func (app *App) saveAssistantMarkdown(content string) {
	data := []byte(content)
	if app.saveBytesFunc != nil || app.headless {
		dest, err := app.saveBytesViaDialog("response.md", data)
		if err != nil {
			app.showToastError(err.Error())
		} else if dest != "" {
			app.showToastSuccess(app.msgs().AssistantExportSavedMDToast(dest))
		}
		return
	}
	app.bgWG.Add(1)
	go func() {
		defer app.bgWG.Done()
		dest, err := app.saveBytesViaDialog("response.md", data)
		var out pendingRemoteFileActionOutcome
		out.name = "response.md"
		if err != nil {
			out.err = err.Error()
		} else if dest != "" {
			out.savedPath = dest
		}
		if out.err != "" || out.savedPath != "" {
			app.officeMu.Lock()
			app.pendingOffice.remoteFileActions = append(app.pendingOffice.remoteFileActions, out)
			app.officeMu.Unlock()
			app.invalidateUI()
		}
	}()
}

// renderAssistantOfficeExportPills renders quiet document-export action pills
// inside the assistant message footer (Copy MD, Copy Text, Copy Table, Save .md, Outline).
func (app *App) renderAssistantOfficeExportPills(threadID string, msgID int, msgIdxFn func() int, hasTables, hasOutline bool) {
	ui.Row().Key(fmt.Sprintf("asst-export-pills-%d", msgID)).
		Style(s.Align(s.Center), s.Gap(Space1), s.Wrap(true)).
		Children(func() {
			renderPill := func(key string, labelFn func() string, onClick func()) {
				btn := ui.ButtonBase().Key(key).
					Role(ui.RoleButton).
					Label(labelFn).
					KeepFocus().
					TabStop(false).
					Style(
						s.Height(assistantMetaRowH),
						s.Padding(0, SpaceTight),
						s.Radius(RadiusSM),
						s.Align(s.Center),
						s.Cursor(s.CursorPointer),
						transitionInteractiveColors().attr(),
						s.Hover(s.Background(s.Palette.SurfaceHover)),
						s.Pressed(s.Background(s.Palette.SurfaceHover)),
					)
				btn.Children(func() {
					ui.Text(labelFn).Style(
						s.FontSize(11),
						s.SingleLine(true),
						s.TextColor(s.Palette.TextMuted),
					)
				})
				btn.OnClick(onClick)
			}

			renderPill(fmt.Sprintf("btn-asst-copy-md-%d", msgID), func() string {
				app.themeRev.Get()
				return app.msgs().AssistantExportCopyMD()
			}, func() {
				_, curMsg := app.resolveTimelineMessage(threadID, msgID, msgIdxFn)
				if curMsg == nil {
					return
				}
				app.writeClipboardText(curMsg.Content)
				app.showToastSuccess(app.msgs().AssistantExportCopiedMDToast())
			})

			renderPill(fmt.Sprintf("btn-asst-copy-text-%d", msgID), func() string {
				app.themeRev.Get()
				return app.msgs().AssistantExportCopyText()
			}, func() {
				_, curMsg := app.resolveTimelineMessage(threadID, msgID, msgIdxFn)
				if curMsg == nil {
					return
				}
				app.writeClipboardText(client.StripMarkdownToPlainText(curMsg.Content))
				app.showToastSuccess(app.msgs().AssistantExportCopiedTextToast())
			})

			if hasTables {
				renderPill(fmt.Sprintf("btn-asst-copy-table-%d", msgID), func() string {
					app.themeRev.Get()
					return app.msgs().AssistantExportCopyTable()
				}, func() {
					_, curMsg := app.resolveTimelineMessage(threadID, msgID, msgIdxFn)
					if curMsg == nil {
						return
					}
					tables := app.cachedMarkdownTables(curMsg.Content)
					if len(tables) == 0 {
						return
					}
					parts := make([]string, 0, len(tables))
					for _, t := range tables {
						parts = append(parts, client.FormatMarkdownTableTSV(t))
					}
					app.writeClipboardText(strings.Join(parts, "\n\n"))
					app.showToastSuccess(app.msgs().PreviewCopiedTSVToast())
				})
			}

			renderPill(fmt.Sprintf("btn-asst-save-md-%d", msgID), func() string {
				app.themeRev.Get()
				return app.msgs().AssistantExportSaveMD()
			}, func() {
				_, curMsg := app.resolveTimelineMessage(threadID, msgID, msgIdxFn)
				if curMsg == nil {
					return
				}
				app.saveAssistantMarkdown(curMsg.Content)
			})

			if hasOutline {
				renderPill(fmt.Sprintf("btn-asst-outline-%d", msgID), func() string {
					app.themeRev.Get()
					return app.msgs().AssistantExportOutline()
				}, func() {
					app.outlineTargetMsgID = msgID
					app.setRightTab(rightTabOutline)
					app.notifyOffice()
				})
			}
		})
}

// -----------------------------------------------------------------------------
// Wide Reading Header Control
// -----------------------------------------------------------------------------

func (app *App) renderHeaderWideReadingBtn(isCompact func() bool) {
	ui.Show(func() bool {
		app.shellRev.Get()
		app.sidebarRev.Get()
		return (app.activeThread() != nil || app.activeProject() != nil) && !isCompact()
	}, func() {
		activeFn := func() bool {
			app.shellRev.Get()
			app.settingsRev.Get()
			return app.wideReading
		}
		btn := ui.ButtonBase().Key("btn-header-wide-reading").
			Role(ui.RoleButton).
			Checked(activeFn).
			Label(func() string {
				app.themeRev.Get()
				return app.msgs().HeaderWideReadingToggle()
			}).
			Tooltip(func() string {
				app.themeRev.Get()
				return app.msgs().HeaderWideReadingTooltip()
			}).
			KeepFocus().
			Style(
				s.NoShrink(true),
				s.Padding(SpaceHair, SpaceTight),
				s.Radius(RadiusMD),
				s.Align(s.Center),
				s.BorderWidth(1),
				s.Cursor(s.CursorPointer),
				s.Dynamic(func() s.Attr {
					app.themeRev.Get()
					spec := app.currentTheme()
					if activeFn() {
						return s.Of(
							s.Background(s.Palette.Accent.Alpha(0.14)),
							s.BorderColor(s.Palette.Accent.Alpha(0.45)),
						)
					}
					return s.Of(
						s.Background(spec.Transparent),
						s.BorderColor(spec.Tokens.HairlineBorder),
						s.Hover(s.Background(s.Palette.SurfaceHover)),
					)
				}),
			)
		btn.Children(func() {
			ui.Text(func() string {
				app.themeRev.Get()
				return app.msgs().HeaderWideReadingToggle()
			}).Style(
				s.FontSize(11),
				s.SingleLine(true),
				s.TextColor(func() s.Color {
					if activeFn() {
						return s.Palette.Accent
					}
					return s.Palette.TextMuted
				}),
			)
		})
		btn.OnClick(func() {
			app.setWideReadingPreference(!app.wideReading)
		})
	})
}
