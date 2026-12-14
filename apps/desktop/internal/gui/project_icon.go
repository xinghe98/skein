package gui

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strings"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const maxProjectIconCacheEntries = 128

type projectIconCacheEntry struct {
	bmp     *ui.Bitmap
	invalid bool
}

type projectIconCache struct {
	mu      sync.RWMutex
	maxSize int
	entries map[string]projectIconCacheEntry
	order   []string
}

func newProjectIconCache(maxSize int) *projectIconCache {
	if maxSize <= 0 {
		maxSize = maxProjectIconCacheEntries
	}
	return &projectIconCache{
		maxSize: maxSize,
		entries: make(map[string]projectIconCacheEntry, maxSize),
	}
}

var defaultProjectIconCache = newProjectIconCache(maxProjectIconCacheEntries)

// projectIconCacheKey returns a stable cache key for a project's PNG icon payload,
// or "" when no base64 image data is present.
func projectIconCacheKey(iconHash, iconPNGBase64 string) string {
	trimmedB64 := strings.TrimSpace(iconPNGBase64)
	if trimmedB64 == "" {
		return ""
	}
	if h := strings.TrimSpace(iconHash); h != "" {
		return "h:" + h
	}
	sum := sha256.Sum256([]byte(trimmedB64))
	return "b:" + hex.EncodeToString(sum[:])
}

func (c *projectIconCache) decode(iconHash, iconPNGBase64 string) *ui.Bitmap {
	key := projectIconCacheKey(iconHash, iconPNGBase64)
	if key == "" {
		return nil
	}

	c.mu.RLock()
	ent, ok := c.entries[key]
	c.mu.RUnlock()
	if ok {
		if ent.invalid {
			return nil
		}
		return ent.bmp
	}

	// Decode base64 + PNG outside the cache lock so concurrent renders never stall.
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(iconPNGBase64))
	var bmp *ui.Bitmap
	invalid := err != nil || len(raw) == 0
	if !invalid {
		bmp, err = ui.DecodeBitmap(raw)
		if err != nil || bmp == nil {
			invalid = true
			bmp = nil
		} else if w, h := bmp.Size(); w <= 0 || h <= 0 {
			invalid = true
			bmp = nil
		}
	}

	c.mu.Lock()
	if existing, exists := c.entries[key]; exists {
		c.mu.Unlock()
		if existing.invalid {
			return nil
		}
		return existing.bmp
	}
	if c.entries == nil {
		c.entries = make(map[string]projectIconCacheEntry, c.maxSize)
	}
	for len(c.entries) >= c.maxSize && len(c.order) > 0 {
		oldest := c.order[0]
		c.order = c.order[1:]
		delete(c.entries, oldest)
	}
	c.entries[key] = projectIconCacheEntry{bmp: bmp, invalid: invalid}
	c.order = append(c.order, key)
	c.mu.Unlock()

	if invalid {
		return nil
	}
	return bmp
}

func (c *projectIconCache) len() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return len(c.entries)
}

func (c *projectIconCache) reset() {
	c.mu.Lock()
	clear(c.entries)
	c.order = nil
	c.mu.Unlock()
}

// decodeProjectIconBitmap returns a cached MyGo *ui.Bitmap decoded from iconPNGBase64,
// or nil when no valid image payload is available. Failed decodes are negatively cached
// so render frames never re-attempt invalid payloads.
func decodeProjectIconBitmap(iconHash, iconPNGBase64 string) *ui.Bitmap {
	return defaultProjectIconCache.decode(iconHash, iconPNGBase64)
}

func (app *App) projectGroupByID(projID string) *projectGroup {
	id := strings.TrimSpace(projID)
	if app == nil || id == "" {
		return nil
	}
	for _, pg := range app.projects {
		if pg != nil && pg.ID == id {
			return pg
		}
	}
	return nil
}

// projectIconForID returns the latest cached icon hash and PNG base64 for projID.
func (app *App) projectIconForID(projID string) (hash, pngBase64 string) {
	if pg := app.projectGroupByID(projID); pg != nil {
		return pg.IconHash, pg.IconPNGBase64
	}
	return "", ""
}

// resolveThreadProjectIcon returns the project icon payload for a thread, falling back
// to the live projectGroup record when the thread was optimistically created before a
// pool snapshot propagated the project's icon.
func (app *App) resolveThreadProjectIcon(th *threadItem) (hash, pngBase64 string) {
	if th == nil {
		return "", ""
	}
	if strings.TrimSpace(th.IconPNGBase64) != "" {
		return th.IconHash, th.IconPNGBase64
	}
	return app.projectIconForID(th.ProjectID)
}

// renderProjectBadge renders a project's detected raster logo when available, or falls back
// to the tinted 2-character monogram badge when no valid icon has been discovered yet.
func renderProjectBadge(
	spec ThemeSpec,
	projID, projName, iconHash, iconPNGBase64 string,
	width, height, fontSize float32,
	padV, padH float32,
) {
	if bmp := decodeProjectIconBitmap(iconHash, iconPNGBase64); bmp != nil {
		boxW, boxH := width, height
		if boxW <= 0 && boxH > 0 {
			boxW = boxH
		} else if boxH <= 0 && boxW > 0 {
			boxH = boxW
		} else if boxW <= 0 && boxH <= 0 {
			boxW, boxH = 16, 16
		}
		imgSide := min(boxW, boxH)
		if imgSide <= 0 {
			imgSide = 16
		}
		lbl := strings.TrimSpace(projName)
		if lbl == "" {
			lbl = strings.TrimSpace(projID)
		}
		badgeRadius := RadiusSM
		if boxW >= 20 && boxH >= 20 {
			badgeRadius = RadiusMD
		}
		ui.Box().Style(
			s.Width(boxW),
			s.Height(boxH),
			s.NoShrink(true),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Radius(badgeRadius),
			s.Overflow(s.Clip),
		).Children(func() {
			img := ui.Image(bmp).
				Fit(ui.Contain).
				Style(s.Width(imgSide), s.Height(imgSide), s.Radius(badgeRadius), s.NoShrink(true)).
				Role(ui.RoleImage)
			if lbl != "" {
				img.Label(lbl)
			}
		})
		return
	}

	badgeCode := projectBadgeCode(projName)
	badgeBg, badgeFg := projectBadgeTint(spec, projID+"|"+projName)
	if padV > 0 || padH > 0 {
		ui.Text(badgeCode).Style(
			s.FontSize(fontSize),
			s.FontWeight(s.Bold),
			s.SingleLine(true),
			s.NoShrink(true),
			s.TextColor(badgeFg),
			s.Background(badgeBg),
			s.Padding(padV, padH),
			s.Radius(RadiusSM),
		)
		return
	}

	boxW, boxH := width, height
	if boxW <= 0 {
		boxW = 20
	}
	if boxH <= 0 {
		boxH = 16
	}
	badgeRadius := RadiusSM
	if boxW >= 20 && boxH >= 20 {
		badgeRadius = RadiusMD
	}
	ui.Box().Style(
		s.Width(boxW),
		s.Height(boxH),
		s.NoShrink(true),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Radius(badgeRadius),
		s.Background(badgeBg),
	).Children(func() {
		ui.Text(badgeCode).Style(
			s.FontSize(fontSize),
			s.FontWeight(s.Bold),
			s.SingleLine(true),
			s.TextColor(badgeFg),
		)
	})
}

type projectGroupBadgeKey struct {
	name     string
	iconKey  string
	themeRev uint64
}

// renderReactiveProjectGroupBadge renders a project-group header badge that reactively
// transitions between the monogram fallback and the real logo image as NotifyProjectUpdated
// arrives or the active theme changes, rebuilding only when name, iconKey, or themeRev changes.
func (app *App) renderReactiveProjectGroupBadge(projID string, width, height, fontSize float32) {
	ui.DynamicOn(func() projectGroupBadgeKey {
		app.sidebarRev.Get()
		app.shellRev.Get()
		tr := app.themeRev.Get()
		if pg := app.projectGroupByID(projID); pg != nil {
			return projectGroupBadgeKey{
				name:     pg.Name,
				iconKey:  projectIconCacheKey(pg.IconHash, pg.IconPNGBase64),
				themeRev: tr,
			}
		}
		return projectGroupBadgeKey{themeRev: tr}
	}, func(k projectGroupBadgeKey) {
		var iconHash, iconB64 string
		if pg := app.projectGroupByID(projID); pg != nil {
			iconHash = pg.IconHash
			iconB64 = pg.IconPNGBase64
		}
		renderProjectBadge(app.currentTheme(), projID, k.name, iconHash, iconB64, width, height, fontSize, 0, 0)
	})
}
