package gui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	markdownImageCacheMaxEntries      = 32
	markdownMaxImageBytes             = 8 * 1024 * 1024 // 8 MiB
	markdownTableBlockCacheMaxEntries = 128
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

type markdownImageCache struct {
	mu         sync.Mutex
	maxEntries int
	entries    []markdownImageCacheEntry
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

// loadMarkdownImage resolves workspace-local and remote-workspace relative image
// references for inline Markdown rendering while strictly blocking external HTTP
// requests and workspace path traversal.
func (app *App) loadMarkdownImage(rawURL string) (ui.ImageSource, error) {
	raw := strings.TrimSpace(rawURL)
	if raw == "" {
		return nil, fmt.Errorf("empty image path")
	}
	if hasNonFileURIScheme(raw) {
		return nil, fmt.Errorf("external image URLs are blocked")
	}
	lower := strings.ToLower(raw)
	if strings.HasPrefix(lower, "file://") {
		raw = raw[len("file://"):]
		if strings.HasPrefix(strings.ToLower(raw), "localhost/") {
			raw = raw[len("localhost"):]
		}
		raw = safePercentDecode(raw)
	} else {
		raw = safePercentDecode(raw)
	}
	if idx := strings.IndexAny(raw, "?#"); idx >= 0 {
		raw = raw[:idx]
	}
	cleanSlash := cleanSlashPath(raw)
	if cleanSlash == "" {
		return nil, fmt.Errorf("invalid image path")
	}

	hostID, projID, wtID, rootPath, isLocal := app.resolveWorkspaceScope()
	cacheKey := hostID + "|" + projID + "|" + wtID + "|" + rootPath + "|" + cleanSlash
	if app.mdImageCache != nil {
		if cached, ok := app.mdImageCache.Get(cacheKey); ok {
			return cached, nil
		}
	}

	if isLocal {
		if strings.TrimSpace(rootPath) == "" {
			return nil, fmt.Errorf("no active workspace root")
		}
		rootNative := filepath.Clean(filepath.FromSlash(rootPath))
		var target string
		if isSlashAbsPath(cleanSlash) {
			target = filepath.Clean(filepath.FromSlash(cleanSlash))
		} else {
			if strings.HasPrefix(cleanSlash, "../") || cleanSlash == ".." {
				return nil, fmt.Errorf("image path escapes workspace")
			}
			target = filepath.Clean(filepath.Join(rootNative, filepath.FromSlash(strings.TrimPrefix(cleanSlash, "./"))))
		}
		rel, err := filepath.Rel(rootNative, target)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
			return nil, fmt.Errorf("image path outside workspace root")
		}
		fi, err := os.Stat(target)
		if err != nil {
			return nil, err
		}
		if fi.IsDir() || fi.Size() > markdownMaxImageBytes {
			return nil, fmt.Errorf("image exceeds size limit")
		}
		data, err := os.ReadFile(target)
		if err != nil {
			return nil, err
		}
		img, err := ui.DecodeImage(data)
		if err != nil {
			return nil, err
		}
		if app.mdImageCache != nil {
			app.mdImageCache.Put(cacheKey, img)
		}
		return img, nil
	}

	if app.pool == nil || !app.hasLivePoolHost(hostID) {
		return nil, fmt.Errorf("remote host unavailable")
	}
	if isSlashAbsPath(cleanSlash) || strings.HasPrefix(cleanSlash, "../") || cleanSlash == ".." {
		return nil, fmt.Errorf("remote image path must be workspace-relative")
	}
	resolvedHost := app.resolvePoolHostID(hostID)
	ctx, cancel := context.WithTimeout(app.bgCtx, 15*time.Second)
	defer cancel()
	data, _, err := app.pool.ReadWorkspaceFileAll(ctx, resolvedHost, projID, wtID, strings.TrimPrefix(cleanSlash, "./"), markdownMaxImageBytes+1)
	if err != nil {
		return nil, err
	}
	if len(data) > markdownMaxImageBytes {
		return nil, fmt.Errorf("remote image exceeds size limit")
	}
	img, err := ui.DecodeImage(data)
	if err != nil {
		return nil, err
	}
	if app.mdImageCache != nil {
		app.mdImageCache.Put(cacheKey, img)
	}
	return img, nil
}

// renderMarkdownCustomBlock wraps completed Markdown GFM tables with a compact
// action bar (Table R×C · Copy Excel · Export CSV · Expand) above MyGo's native
// table renderer without recursion.
func (app *App) renderMarkdownCustomBlock(d *parser.Document, i int) bool {
	if app == nil || d == nil {
		return false
	}
	b := d.Block(i)
	if b == nil || b.Kind != parser.Table || b.Open {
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
