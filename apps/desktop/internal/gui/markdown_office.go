package gui

import (
	"context"
	"fmt"
	"os"
	"path"
	"sort"
	"strings"
	"sync"
	"time"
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
	cacheKeyBase     string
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
	if protocol.IsPreviewableImageExt(p) {
		return true
	}
	ext := strings.ToLower(path.Ext(strings.ReplaceAll(strings.TrimSpace(p), `\`, "/")))
	return ext == ".svg"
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
	}
	if bmp, err := ui.DecodeBitmapScaled(data, markdownInlineImageMaxDecodeSide); err == nil && bmp != nil {
		return bmp, nil
	}
	return ui.DecodeImage(data)
}

func (app *App) captureMarkdownImageScopeSnapshot() markdownImageScopeSnapshot {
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
		isLocal:          isLocal,
		linkIdx:          idx,
	}
	if app.mdImageCache != nil {
		app.mdImageCache.SetScope(snap)
	}
	return snap
}

func resolveMarkdownImageTargetWithScope(rawURL string, snap markdownImageScopeSnapshot) (markdownImageTarget, error) {
	raw := strings.TrimSpace(rawURL)
	if raw == "" {
		return markdownImageTarget{}, fmt.Errorf("empty image path")
	}
	if hasNonFileURIScheme(raw) {
		return markdownImageTarget{}, fmt.Errorf("external image URLs are blocked")
	}
	norm, ok := protocol.NormalizeImageReferenceURL(raw)
	if !ok {
		return markdownImageTarget{}, fmt.Errorf("invalid or blocked image URL")
	}
	if hasDotDotSegment(norm) {
		return markdownImageTarget{}, fmt.Errorf("image path escapes workspace")
	}

	hostID, projID, wtID, scopeRoot, isLocal := snap.hostID, snap.projID, snap.wtID, snap.scopeRoot, snap.isLocal
	wtRoot, projRoot := snap.wtRoot, snap.projRoot
	if wtRoot == "" {
		wtRoot = scopeRoot
	}

	matchedRel := ""
	if !isSlashAbsPath(norm) && snap.linkIdx != nil {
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

		candidates := []string{norm}
		if matchedRel != "" && !strings.EqualFold(matchedRel, strings.TrimPrefix(norm, "./")) {
			candidates = append(candidates, matchedRel)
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
		case wtRoot != "" && func() bool { r, ok := stripWorkspaceRootPrefix(norm, wtRoot); if ok { fetchPath = r }; return ok }():
		case scopeRoot != "" && func() bool { r, ok := stripWorkspaceRootPrefix(norm, scopeRoot); if ok { fetchPath = r }; return ok }():
		case projRoot != "" && func() bool { r, ok := stripWorkspaceRootPrefix(norm, projRoot); if ok { fetchPath = r }; return ok }():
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
	snap := app.captureMarkdownImageScopeSnapshot()
	return resolveMarkdownImageTargetWithScope(rawURL, snap)
}

// loadMarkdownImageAsyncSafe is wired to markdown.Options.LoadImage (invoked by
// MyGo on a background goroutine). It reads the mutex-protected workspace scope
// snapshot captured on the UI thread so concurrent renders never race on UI state.
func (app *App) loadMarkdownImageAsyncSafe(rawURL string) (ui.ImageSource, error) {
	if app == nil {
		return nil, fmt.Errorf("app unavailable")
	}
	if app.mdImageCache != nil {
		if snap, ok := app.mdImageCache.Scope(); ok {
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

// loadMarkdownImage resolves workspace-local, allowed agent-brain, and
// remote-workspace image references for inline Markdown rendering while
// strictly blocking external HTTP requests and workspace path traversal.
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
	target, err := app.resolveMarkdownImageTargetSpec(rawURL)
	if err != nil {
		return ui.NewSignal(inlineImageLoadState{done: true, err: err.Error()})
	}
	if cached, ok := app.peekCachedMarkdownImage(target); ok {
		return ui.NewSignal(inlineImageLoadState{done: true, src: cached, target: target})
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

func (app *App) renderInlineImageCardWithState(
	key string,
	ref protocol.MarkdownImageRef,
	stateSig *ui.Signal[inlineImageLoadState],
	compact bool,
	hideOnError bool,
) {
	caption := inlineImageCardCaption(ref)
	mutedPath := ref.NormalizedPath
	if mutedPath == "" {
		mutedPath = strings.TrimSpace(ref.RawURL)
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
			// Explicit ![alt](url) embed: quiet loading or unavailable placeholder.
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
					}
					ui.Text(sub).
						Style(
							s.FontSize(10.5),
							s.SingleLine(true),
							s.TextColor(s.Palette.TextMuted),
						).
						TruncateMiddle()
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

func (app *App) renderInlineImageStrip(keyPrefix string, refs []protocol.MarkdownImageRef, hideOnError bool) {
	app.renderInlineImageStripInternal(keyPrefix, refs, hideOnError, false)
}

func (app *App) renderInlineImageGalleryRefs(keyPrefix string, refs []protocol.MarkdownImageRef) {
	app.renderInlineImageStripInternal(keyPrefix, refs, true, true)
}

func (app *App) renderAssistantInlineImageGallery(keyPrefix string, md string) {
	refs := protocol.ExtractMarkdownGalleryImageRefs(md)
	if len(refs) == 0 {
		return
	}
	refs = filterDesktopGalleryImageRefs(md, refs)
	if len(refs) == 0 {
		return
	}
	app.renderInlineImageGalleryRefs(keyPrefix, refs)
}

func (app *App) renderInlineImageStripInternal(keyPrefix string, refs []protocol.MarkdownImageRef, defaultHideOnError bool, respectExplicit bool) {
	if len(refs) == 0 {
		return
	}
	type stripItem struct {
		idx         int
		ref         protocol.MarkdownImageRef
		hideOnError bool
		sig         *ui.Signal[inlineImageLoadState]
	}

	hideFor := func(r protocol.MarkdownImageRef) bool {
		if respectExplicit {
			return !r.Explicit
		}
		return defaultHideOnError
	}

	headN := min(len(refs), markdownInlineImageInitialCap)
	headItems := make([]stripItem, headN)
	allHiddenUntilLoaded := true
	for i := 0; i < headN; i++ {
		h := hideFor(refs[i])
		if !h {
			allHiddenUntilLoaded = false
		}
		headItems[i] = stripItem{
			idx:         i,
			ref:         refs[i],
			hideOnError: h,
			sig:         app.useMarkdownImage(refs[i].RawURL),
		}
	}

	hasOverflow := len(refs) > markdownInlineImageInitialCap
	var expandAll *ui.Signal[bool]
	if hasOverflow {
		expandAll = ui.NewSignal(false)
	}
	compact := len(refs) > 1

	renderContents := func() {
		ui.Column().Key(keyPrefix + "-strip").
			Style(s.Width(s.Fill), s.Gap(SpaceTight)).
			Children(func() {
				if compact {
					ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(Space2), s.Align(s.Start)).Children(func() {
						for _, it := range headItems {
							app.renderInlineImageCardWithState(
								fmt.Sprintf("%s-img-%d", keyPrefix, it.idx),
								it.ref,
								it.sig,
								true,
								it.hideOnError,
							)
						}
						if hasOverflow {
							ui.Show(expandAll.Get, func() {
								for i := markdownInlineImageInitialCap; i < len(refs); i++ {
									r := refs[i]
									app.renderInlineImageCard(
										fmt.Sprintf("%s-img-%d", keyPrefix, i),
										r,
										true,
										hideFor(r),
									)
								}
							})
						}
					})
				} else {
					it := headItems[0]
					app.renderInlineImageCardWithState(
						fmt.Sprintf("%s-img-0", keyPrefix),
						it.ref,
						it.sig,
						false,
						it.hideOnError,
					)
				}

				if hasOverflow {
					remaining := len(refs) - markdownInlineImageInitialCap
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
// already renders in-place inside completed Paragraph blocks so mixed paragraphs
// never produce duplicate cards in the message-level gallery.
func filterDesktopGalleryImageRefs(md string, refs []protocol.MarkdownImageRef) []protocol.MarkdownImageRef {
	if len(refs) == 0 || !strings.Contains(md, "![") {
		return refs
	}
	doc := parser.Parse(md)
	var inPlace map[string]bool
	for i := 0; i < doc.Len(); i++ {
		b := doc.Block(i)
		if b == nil || b.Kind != parser.Paragraph {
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

func containsCarouselFence(md string) bool {
	if (!strings.Contains(md, "```") && !strings.Contains(md, "~~~")) || len(md) < 12 {
		return false
	}
	// Quick case-insensitive scan for "carousel" before line scanning.
	lower := strings.ToLower(md)
	if !strings.Contains(lower, "carousel") {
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

func extractParagraphLocalImages(d *parser.Document, i int) (refs []protocol.MarkdownImageRef, stripSpans []paragraphImageSpan, hasOtherContent bool) {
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
			} else if _, ok := protocol.NormalizeImageReferenceURL(n.Dest); !ok {
				// External image stays in text rendering.
				hasOtherContent = true
			}
		case parser.SoftBreak, parser.LineBreak:
		case parser.Text:
			if strings.TrimSpace(n.Text) != "" {
				hasOtherContent = true
			}
		case parser.Link:
			// Treat [![alt](local.png)](dest) where link contains ONLY local images as image-only.
			linkHasOnlyLocalImg := false
			linkHasOther := false
			for j := k + 1; j < n.Next; j = in[j].Next {
				ch := &in[j]
				if ch.Kind == parser.Image && !ch.Pending {
					if _, ok := protocol.NormalizeImageReferenceURL(ch.Dest); ok {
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

	// Collect local image refs and exact byte spans to strip for mixed paragraphs.
	var walk func(lo, hi int)
	walk = func(lo, hi int) {
		for k := lo; k < hi; k = in[k].Next {
			n := &in[k]
			if n.Kind == parser.Image && !n.Pending {
				if norm, ok := protocol.NormalizeImageReferenceURL(n.Dest); ok {
					alt := strings.TrimSpace(parser.PlainText(in[k+1 : n.Next]))
					if alt == "" {
						alt = path.Base(norm)
					}
					refs = append(refs, protocol.MarkdownImageRef{
						RawURL:         strings.TrimSpace(n.Dest),
						NormalizedPath: norm,
						Alt:            alt,
						Explicit:       true,
						Standalone:     true,
					})
					stripSpans = append(stripSpans, paragraphImageSpan{start: n.Start, end: n.End})
				}
				continue
			}
			if n.Kind == parser.Link {
				// If link wraps only local image(s), strip the whole link syntax.
				prevLen := len(refs)
				hasNonImgChild := false
				for j := k + 1; j < n.Next; j = in[j].Next {
					ch := &in[j]
					if ch.Kind == parser.Image && !ch.Pending {
						if _, ok := protocol.NormalizeImageReferenceURL(ch.Dest); ok {
							continue
						}
					}
					if ch.Kind == parser.SoftBreak || ch.Kind == parser.LineBreak || (ch.Kind == parser.Text && strings.TrimSpace(ch.Text) == "") {
						continue
					}
					hasNonImgChild = true
				}
				walk(k+1, n.Next)
				if !hasNonImgChild && len(refs) > prevLen {
					stripSpans = stripSpans[:prevLen]
					stripSpans = append(stripSpans, paragraphImageSpan{start: n.Start, end: n.End})
				}
				continue
			}
			if k+1 < n.Next {
				walk(k+1, n.Next)
			}
		}
	}
	walk(0, len(in))

	return refs, stripSpans, hasOtherContent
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
		sb.WriteString(fullSrc[cur:sp.start])
		cur = sp.end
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
	return strings.TrimSpace(raw)
}

// renderMarkdownCustomBlock renders Skein-native GFM table action bars,
// Antigravity ````carousel` image strips, and inline/mixed-paragraph image cards
// directly inside Markdown views without recursion.
func (app *App) renderMarkdownCustomBlock(d *parser.Document, i int) bool {
	if app == nil || d == nil {
		return false
	}
	b := d.Block(i)
	if b == nil {
		return false
	}
	if d.Streaming() && b.Open {
		if b.Kind == parser.Paragraph {
			app.captureMarkdownImageScopeSnapshot()
		}
		return false
	}

	// 1. Antigravity ````carousel` fenced image showcase blocks.
	if b.Kind == parser.CodeBlock && b.Fenced && protocol.IsCarouselFenceInfo(b.Info()) {
		refs := protocol.ExtractCarouselImages(d.Lines(i))
		if len(refs) == 0 {
			return false
		}
		app.renderInlineImageStrip(fmt.Sprintf("md-carousel-%d-%d", b.Start, b.End), refs, false)
		return true
	}

	// 2. Completed paragraphs containing local/workspace ![alt](url) images.
	if b.Kind == parser.Paragraph {
		refs, stripSpans, hasOther := extractParagraphLocalImages(d, i)
		if len(refs) == 0 {
			return false
		}
		if !hasOther {
			app.renderInlineImageStrip(fmt.Sprintf("md-img-para-%d-%d", b.Start, b.End), refs, false)
			return true
		}
		if app.mdTableInnerOpts.Theme == nil {
			app.configureMarkdownOptions()
		}
		textOnlySrc := stripParagraphImageSpans(d, i, b, stripSpans)
		ui.Column().Key(fmt.Sprintf("md-mixed-para-%d-%d", b.Start, b.End)).
			Style(s.Width(s.Fill), s.Gap(Space2)).
			Children(func() {
				if textOnlySrc != "" {
					markdown.View(textOnlySrc, &app.mdTableInnerOpts)
				}
				app.renderInlineImageStrip(fmt.Sprintf("md-mixed-img-%d-%d", b.Start, b.End), refs, false)
			})
		return true
	}

	// 3. Completed GFM pipe tables with Office action bar.
	if b.Kind != parser.Table {
		return false
	}
	fullSrc := d.Source()
	if b.Start < 0 || b.End <= b.Start || b.End > len(fullSrc) {
		return false
	}
	tableSrc := fullSrc[b.Start:b.End]
	tables := app.cachedMarkdownTables(tableSrc)
	if len(tables) == 0 {
		return false
	}
	tbl := tables[0]
	rowCount := len(tbl.Rows)
	colCount := len(tbl.Headers)
	spec := app.currentTheme()
	m := app.msgs()

	ui.Column().Key(fmt.Sprintf("md-table-card-%d-%d", b.Start, b.End)).
		Style(
			s.Width(s.Fill),
			s.Radius(RadiusMD),
			s.BorderWidth(1),
			s.BorderColor(spec.Tokens.HairlineBorder),
			s.Overflow(s.Clip),
		).
		Children(func() {
			ui.Row().
				Style(
					s.Width(s.Fill),
					s.Padding(Space1, Space2),
					s.Gap(Space1),
					s.Align(s.Center),
					s.Background(spec.Tokens.TrayBg),
					s.BorderWidth(0, 0, 1, 0),
					s.BorderColor(spec.Tokens.HairlineBorder),
				).
				Children(func() {
					ui.Text(m.MarkdownTableHeader(rowCount, colCount)).
						Style(
							s.FontSize(chatDetailFontSize),
							s.FontWeight(s.Medium),
							s.FontFeatures("tnum"),
							s.SingleLine(true),
							s.TextColor(s.Palette.TextMuted),
						)
					ui.Spacer()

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
								s.Pressed(s.Background(spec.Tokens.MenuSelectedBg)),
							)
						btn.Children(func() {
							ui.Text(label).Style(s.FontSize(chatDetailFontSize), s.SingleLine(true), s.TextColor(s.Palette.TextMuted))
						})
						btn.OnClick(onClick)
					}

					renderMiniBtn(fmt.Sprintf("md-tbl-tsv-%d", b.Start), m.PreviewCopyExcel(), func() {
						app.writeClipboardText(client.FormatMarkdownTableTSV(tbl))
						app.showToast(app.msgs().PreviewCopiedTSVToast(), false)
					})
					renderMiniBtn(fmt.Sprintf("md-tbl-csv-%d", b.Start), m.PreviewExportCSV(), func() {
						app.exportMarkdownTableCSV(tbl, "table.csv")
					})
					renderMiniBtn(fmt.Sprintf("md-tbl-expand-%d", b.Start), m.MarkdownTableExpand(), func() {
						app.openMarkdownTablePreview(tbl)
					})
				})

			ui.Box().Style(s.Width(s.Fill), s.Padding(Space1, Space2)).Children(func() {
				markdown.View(tableSrc, &app.mdTableInnerOpts)
			})
		})
	return true
}

func (app *App) exportMarkdownTableCSV(tbl protocol.MarkdownTable, defaultName string) {
	csvBytes := []byte(client.FormatMarkdownTableCSV(tbl, true))
	if app.saveBytesFunc != nil || app.headless {
		dest, err := app.saveBytesViaDialog(defaultName, csvBytes)
		if err != nil {
			app.showToastError(err.Error())
		} else if dest != "" {
			app.showToast(app.msgs().PreviewExportedCSVToast(dest), false)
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
			app.showToast(app.msgs().AssistantExportSavedMDToast(dest), false)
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
				app.showToast(app.msgs().AssistantExportCopiedMDToast(), false)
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
				app.showToast(app.msgs().AssistantExportCopiedTextToast(), false)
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
					app.showToast(app.msgs().PreviewCopiedTSVToast(), false)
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
