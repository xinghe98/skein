package gui

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"os"
	"path"
	"strings"
	"sync"
	"unsafe"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/pkg/protocol"
)

const attachmentFingerprintCacheMaxEntries = 128

type attachmentFingerprintKey struct {
	ptrAddr uintptr
	length  int
	head    [32]byte
	mid     [32]byte
	tail    [32]byte
}

var attachmentFingerprintCache struct {
	mu      sync.Mutex
	entries map[attachmentFingerprintKey][32]byte
	order   []attachmentFingerprintKey
}

func makeAttachmentFingerprintKey(content string) attachmentFingerprintKey {
	n := len(content)
	k := attachmentFingerprintKey{
		ptrAddr: uintptr(unsafe.Pointer(unsafe.StringData(content))),
		length:  n,
	}
	if n == 0 {
		return k
	}
	copy(k.head[:], content)
	if n > 32 {
		midStart := (n - 32) / 2
		copy(k.mid[:], content[midStart:])
		copy(k.tail[:], content[n-32:])
	}
	return k
}

// cachedAttachmentSHA256 memoizes SHA-256 digests of large inline attachment
// payloads (multi-MB base64 images) without retaining the underlying strings,
// eliminating per-frame hashing stalls while streaming.
func cachedAttachmentSHA256(content string) [32]byte {
	key := makeAttachmentFingerprintKey(content)
	attachmentFingerprintCache.mu.Lock()
	if digest, ok := attachmentFingerprintCache.entries[key]; ok {
		attachmentFingerprintCache.mu.Unlock()
		return digest
	}
	attachmentFingerprintCache.mu.Unlock()

	digest := sha256.Sum256([]byte(content))

	attachmentFingerprintCache.mu.Lock()
	if attachmentFingerprintCache.entries == nil {
		attachmentFingerprintCache.entries = make(map[attachmentFingerprintKey][32]byte, attachmentFingerprintCacheMaxEntries)
	}
	if _, exists := attachmentFingerprintCache.entries[key]; !exists {
		for len(attachmentFingerprintCache.entries) >= attachmentFingerprintCacheMaxEntries && len(attachmentFingerprintCache.order) > 0 {
			evict := attachmentFingerprintCache.order[0]
			attachmentFingerprintCache.order = attachmentFingerprintCache.order[1:]
			delete(attachmentFingerprintCache.entries, evict)
		}
		if cap(attachmentFingerprintCache.order) > 4*attachmentFingerprintCacheMaxEntries && len(attachmentFingerprintCache.order) <= attachmentFingerprintCacheMaxEntries {
			attachmentFingerprintCache.order = append([]attachmentFingerprintKey(nil), attachmentFingerprintCache.order...)
		}
		attachmentFingerprintCache.entries[key] = digest
		attachmentFingerprintCache.order = append(attachmentFingerprintCache.order, key)
	}
	attachmentFingerprintCache.mu.Unlock()
	return digest
}

func (app *App) isUserAttachExpanded(msgID int) bool {
	if app == nil || app.userAttachExpanded == nil {
		return false
	}
	return app.userAttachExpanded[msgID]
}

func (app *App) setUserAttachExpanded(msgID int, expanded bool) {
	if app == nil {
		return
	}
	if app.userAttachExpanded == nil {
		app.userAttachExpanded = make(map[int]bool)
	}
	if expanded {
		app.userAttachExpanded[msgID] = true
	} else {
		delete(app.userAttachExpanded, msgID)
	}
}

func (app *App) openInlineImagePreview(name string, img ui.ImageSource) {
	if app == nil || img == nil {
		return
	}
	displayName := strings.TrimSpace(name)
	if displayName == "" {
		displayName = "image"
	}
	app.rightPanelOpen = true
	app.rightTab = rightTabArtifacts
	app.previewOpen = true
	app.previewPath = ""
	app.previewName = displayName
	app.previewCategory = protocol.ArtifactCategoryImage
	app.previewLoading = false
	app.previewErr = ""
	app.previewTable = nil
	app.previewSheet = ""
	app.previewOffsetRow = 0
	app.previewImage = img
	app.previewImageZoom = false
	app.previewMarkdownTable = nil
	app.notifyShell()
	app.notifyDiff()
	app.notifyOffice()
}

const (
	userBubbleImageMaxInitial = 8
	userBubbleSingleMaxW      = float32(260)
	userBubbleSingleMaxH      = float32(200)
	userBubbleSingleMinW      = float32(96)
	userBubbleSingleMinH      = float32(72)
	userBubbleGridTileW       = float32(116)
	userBubbleGridTileH       = float32(88)
)

// isPreviewableImageAttachment reports whether a ContextAttachment represents an
// image that should render as an inline thumbnail preview inside a user bubble.
func isPreviewableImageAttachment(att protocol.ContextAttachment) bool {
	kind := strings.ToLower(strings.TrimSpace(att.Kind))
	if kind == protocol.ContextAttachmentSession || kind == protocol.ContextAttachmentRole {
		return false
	}
	if kind == "image" {
		return true
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(att.Content)), "data:image/") {
		return true
	}
	return isMarkdownInlineImageExt(att.Path)
}

// decodeInlineAttachmentImage decodes either a data:image/...;base64,... URI or
// a raw base64-encoded image payload into a scaled ui.ImageSource.
func decodeInlineAttachmentImage(content, pathHint string) (ui.ImageSource, error) {
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return nil, fmt.Errorf("empty inline image content")
	}
	if len(trimmed) > markdownMaxImageBytes*2 {
		return nil, fmt.Errorf("inline image payload exceeds size limit")
	}

	b64 := trimmed
	hint := strings.TrimSpace(pathHint)
	if strings.HasPrefix(strings.ToLower(trimmed), "data:") {
		comma := strings.IndexByte(trimmed, ',')
		if comma < 0 {
			return nil, fmt.Errorf("malformed data URI")
		}
		header := strings.ToLower(trimmed[:comma])
		if !strings.HasPrefix(header, "data:image/") {
			return nil, fmt.Errorf("non-image data URI")
		}
		if !strings.Contains(header, ";base64") {
			return nil, fmt.Errorf("unsupported non-base64 data URI")
		}
		if hint == "" {
			if strings.Contains(header, "image/svg") {
				hint = "inline.svg"
			} else if strings.Contains(header, "image/png") {
				hint = "inline.png"
			} else if strings.Contains(header, "image/jpeg") || strings.Contains(header, "image/jpg") {
				hint = "inline.jpg"
			} else if strings.Contains(header, "image/webp") {
				hint = "inline.webp"
			}
		}
		b64 = trimmed[comma+1:]
	}

	cleanB64 := strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' || r == ' ' || r == '\t' {
			return -1
		}
		return r
	}, b64)
	if cleanB64 == "" {
		return nil, fmt.Errorf("empty base64 image payload")
	}

	raw, err := base64.StdEncoding.DecodeString(cleanB64)
	if err != nil {
		raw, err = base64.RawStdEncoding.DecodeString(cleanB64)
		if err != nil {
			return nil, fmt.Errorf("decode inline image base64: %w", err)
		}
	}
	if len(raw) == 0 || len(raw) > markdownMaxImageBytes {
		return nil, fmt.Errorf("inline image decoded size out of bounds")
	}
	return decodeMarkdownImageBytes(raw, hint)
}

func (app *App) useAttachmentImage(att protocol.ContextAttachment) *ui.Signal[inlineImageLoadState] {
	attPath := strings.TrimSpace(att.Path)
	inlineContent := strings.TrimSpace(att.Content)
	if inlineContent != "" {
		if app.mdImageCache == nil {
			app.mdImageCache = newMarkdownImageCache(markdownImageCacheMaxEntries)
		}
		sum := cachedAttachmentSHA256(inlineContent)
		cacheKey := "inline:" + hex.EncodeToString(sum[:])
		if cached, ok := app.mdImageCache.Get(cacheKey); ok {
			return ui.NewSignal(inlineImageLoadState{
				done:   true,
				src:    cached,
				target: markdownImageTarget{previewTarget: attPath, cacheKeyBase: cacheKey},
			})
		}
		c := ui.Current()
		if app.headless || c == nil {
			if img, err := decodeInlineAttachmentImage(inlineContent, attPath); err == nil && img != nil {
				app.mdImageCache.Put(cacheKey, img)
				return ui.NewSignal(inlineImageLoadState{
					done:   true,
					src:    img,
					target: markdownImageTarget{previewTarget: attPath, cacheKeyBase: cacheKey},
				})
			} else if attPath == "" {
				errMsg := "inline image unavailable"
				if err != nil {
					errMsg = err.Error()
				}
				return ui.NewSignal(inlineImageLoadState{done: true, err: errMsg})
			}
		} else {
			sig := ui.NewSignal(inlineImageLoadState{
				target: markdownImageTarget{previewTarget: attPath, cacheKeyBase: cacheKey},
			})
			alive := true
			ui.OnCleanup(func() { alive = false })
			var fallbackTarget markdownImageTarget
			var hasFallbackTarget bool
			if attPath != "" {
				if t, err := app.resolveMarkdownImageTargetSpec(attPath); err == nil {
					fallbackTarget = t
					hasFallbackTarget = true
				}
			}
			app.bgWG.Add(1)
			go func() {
				defer app.bgWG.Done()
				img, err := decodeInlineAttachmentImage(inlineContent, attPath)
				if err == nil && img != nil {
					app.mdImageCache.Put(cacheKey, img)
					next := inlineImageLoadState{
						done:   true,
						src:    img,
						target: markdownImageTarget{previewTarget: attPath, cacheKeyBase: cacheKey},
					}
					c.Post(func() {
						if alive {
							sig.Set(next)
						}
					})
					return
				}
				if hasFallbackTarget {
					if fbImg, fbErr := app.loadResolvedMarkdownImage(fallbackTarget); fbErr == nil && fbImg != nil {
						next := inlineImageLoadState{
							done:   true,
							src:    fbImg,
							target: fallbackTarget,
						}
						c.Post(func() {
							if alive {
								sig.Set(next)
							}
						})
						return
					}
				}
				errMsg := "inline image unavailable"
				if err != nil {
					errMsg = err.Error()
				}
				c.Post(func() {
					if alive {
						sig.Set(inlineImageLoadState{done: true, err: errMsg})
					}
				})
			}()
			return sig
		}
	}
	return app.useMarkdownImage(attPath)
}

func attachmentDisplayName(att protocol.ContextAttachment) string {
	p := strings.ReplaceAll(strings.TrimSpace(att.Path), `\`, "/")
	if p != "" {
		base := path.Base(p)
		if base != "" && base != "." && base != "/" {
			return base
		}
	}
	return "image"
}

func userBubbleAttachmentsCacheKey(msg *timelineMessage, themeRev uint64) string {
	if msg == nil || (len(msg.RawAttachments) == 0 && len(msg.Attachments) == 0) {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "t:%d|", themeRev)
	for _, a := range msg.RawAttachments {
		b.WriteString(a.Kind)
		b.WriteByte(':')
		b.WriteString(a.Path)
		if a.StartLine > 0 || a.EndLine > 0 {
			fmt.Fprintf(&b, ":%d-%d", a.StartLine, a.EndLine)
		}
		if a.Content != "" {
			sum := cachedAttachmentSHA256(a.Content)
			fmt.Fprintf(&b, ":%d:%x", len(a.Content), sum[:8])
		}
		b.WriteByte('\x00')
	}
	b.WriteByte('|')
	for _, c := range msg.Attachments {
		b.WriteString(c)
		b.WriteByte('\x00')
	}
	return b.String()
}

// drawAttachmentImageGlyph paints a crisp 12x12 image frame glyph for missing-file
// attachment fallback pills without introducing unregistered SVG assets.
func drawAttachmentImageGlyph(p *ui.Painter, r ui.Rect, col s.Color) {
	if r.W < 6 || r.H < 6 {
		return
	}
	resolved := resolvePainterColor(p, col)
	if resolved.A == 0 {
		return
	}
	x0, y0 := r.X+1, r.Y+1.5
	w, h := r.W-2, r.H-3
	var frame ui.Path
	frame.MoveTo(x0, y0).LineTo(x0+w, y0).LineTo(x0+w, y0+h).LineTo(x0, y0+h).Close()
	p.StrokePath(&frame, 1.1, resolved)

	var peaks ui.Path
	peaks.MoveTo(x0+1.2, y0+h-1.2).
		LineTo(x0+w*0.38, y0+h*0.46).
		LineTo(x0+w*0.62, y0+h*0.72).
		LineTo(x0+w*0.80, y0+h*0.52).
		LineTo(x0+w-1.2, y0+h-1.2)
	p.StrokePath(&peaks, 1.0, resolved)
}

func (app *App) renderUserBubbleAttachments(
	spec ThemeSpec,
	msgID int,
	rawAtts []protocol.ContextAttachment,
	fallbackChips []string,
) {
	type bubblePillKind int
	const (
		pillKindFile bubblePillKind = iota
		pillKindSession
		pillKindRole
		pillKindAnnotation
	)
	type bubbleAttachmentPill struct {
		key       string
		kind      bubblePillKind
		isDir     bool
		label     string
		tooltip   string
		clickDest string // optional markdown/session link destination (never set for roles)
	}

	renderPills := func(pills []bubbleAttachmentPill) {
		if len(pills) == 0 {
			return
		}
		ui.Row().Style(s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
			for i, pill := range pills {
				pill := pill
				var col s.Color
				var glyph string
				weight := s.Semibold
				switch pill.kind {
				case pillKindSession:
					col = mentionColorForKind(spec, protocol.MentionKindSession)
				case pillKindRole:
					col = mentionColorForKind(spec, protocol.MentionKindRole)
					glyph = "✦"
				case pillKindAnnotation:
					col = spec.Tokens.StatusPlan
					if col.A == 0 {
						col = mentionColorForKind(spec, protocol.MentionKindFile)
					}
					glyph = "◫"
					weight = s.Medium
				default:
					col = mentionColorForKind(spec, protocol.MentionKindFile)
					glyph = "◫"
					weight = s.Medium
				}

				key := pill.key
				if key == "" {
					key = fmt.Sprintf("user-att-pill-%d-%d", msgID, i)
				}
				baseAttrs := []s.Attr{
					s.Align(s.Center),
					s.Gap(SpaceHair + 1),
					s.Padding(2, 7),
					s.MaxWidth(260),
					s.MinWidth(0),
					s.Radius(RadiusPill),
					s.BorderWidth(1),
					s.BorderColor(col.Alpha(mentionPillBorderAlpha)),
					s.Background(col.Alpha(mentionPillBgAlpha)),
				}

				renderContent := func() {
					if pill.isDir && iconFolder != nil {
						ui.Icon(iconFolder).
							AccessHidden(true).
							Style(
								s.Width(10),
								s.Height(10),
								s.NoShrink(true),
								s.TextColor(col),
							)
					} else if glyph != "" {
						ui.Text(glyph).
							AccessHidden(true).
							Style(
								s.FontSize(9.5),
								s.SingleLine(true),
								s.NoShrink(true),
								s.TextColor(col),
							)
					}
					ui.Text(pill.label).
						Style(
							s.FontSize(11),
							s.FontWeight(weight),
							s.SingleLine(true),
							s.MinWidth(0),
							s.TextColor(col),
						).
						TruncateMiddle()
				}

				if pill.clickDest != "" {
					dest := pill.clickDest
					row := ui.Row().Key(key).
						Label(pill.label).
						KeepFocus().
						Style(append(baseAttrs,
							s.Cursor(s.CursorPointer),
							transitionInteractiveColors().attr(),
							s.Hover(s.BorderColor(col.Alpha(mentionPillHoverBorder))),
							s.Pressed(s.BorderColor(col)),
						)...)
					if pill.tooltip != "" {
						row.Tooltip(pill.tooltip)
					}
					row.Children(renderContent)
					row.OnClick(func() {
						app.handleMarkdownLink(dest)
					})
					continue
				}

				chipRow := ui.Row().Key(key).
					Label(pill.label).
					Style(baseAttrs...)
				if pill.tooltip != "" {
					chipRow.Tooltip(pill.tooltip)
				}
				chipRow.Children(renderContent)
			}
		})
	}

	classifyFallbackChip := func(idx int, chip string) bubbleAttachmentPill {
		trimmed := strings.TrimSpace(chip)
		if strings.HasPrefix(trimmed, "◈ @") {
			return bubbleAttachmentPill{
				key:   fmt.Sprintf("user-att-fb-sess-%d-%d", msgID, idx),
				kind:  pillKindSession,
				label: chip,
			}
		}
		if strings.Contains(trimmed, ":L") {
			return bubbleAttachmentPill{
				key:   fmt.Sprintf("user-att-fb-ann-%d-%d", msgID, idx),
				kind:  pillKindAnnotation,
				label: chip,
			}
		}
		return bubbleAttachmentPill{
			key:   fmt.Sprintf("user-att-fb-file-%d-%d", msgID, idx),
			kind:  pillKindFile,
			label: chip,
		}
	}

	if len(rawAtts) == 0 {
		fallbackPills := make([]bubbleAttachmentPill, 0, len(fallbackChips))
		for i, chip := range fallbackChips {
			fallbackPills = append(fallbackPills, classifyFallbackChip(i, chip))
		}
		renderPills(fallbackPills)
		return
	}

	var imageAtts []protocol.ContextAttachment
	var otherAtts []protocol.ContextAttachment
	for _, att := range rawAtts {
		if isPreviewableImageAttachment(att) {
			imageAtts = append(imageAtts, att)
		} else {
			otherAtts = append(otherAtts, att)
		}
	}

	// Preserve structured role, session, and file pills alongside any extra non-attachment
	// chips present in fallbackChips (e.g. inline diff annotations).
	otherPills := make([]bubbleAttachmentPill, 0, len(otherAtts))
	for i, att := range otherAtts {
		kind := strings.ToLower(strings.TrimSpace(att.Kind))
		if kind == protocol.ContextAttachmentRole {
			roleName := protocol.CanonicalRoleName(att.Path)
			if roleName == "" {
				continue
			}
			otherPills = append(otherPills, bubbleAttachmentPill{
				key:     fmt.Sprintf("user-att-role-%d-%d-%s", msgID, i, roleName),
				kind:    pillKindRole,
				label:   "@" + roleName,
				tooltip: strings.TrimSpace(att.Content),
			})
			continue
		}
		if kind == protocol.ContextAttachmentSession {
			sessID := strings.TrimSpace(att.Path)
			title := strings.TrimSpace(att.Content)
			if title == "" {
				title = sessID
			}
			if title == "" {
				continue
			}
			tip := title
			if sessID != "" && sessID != title {
				tip = title + " (" + shortSessionMentionID(sessID) + ")"
			}
			clickDest := ""
			if sessID != "" {
				clickDest = "skein://session/" + sessID
			}
			otherPills = append(otherPills, bubbleAttachmentPill{
				key:       fmt.Sprintf("user-att-sess-%d-%d-%s", msgID, i, sessID),
				kind:      pillKindSession,
				label:     "◈ @" + title,
				tooltip:   tip,
				clickDest: clickDest,
			})
			continue
		}
		filePath := strings.TrimSpace(att.Path)
		isDir := protocol.IsMentionDirPath(filePath)
		for _, c := range formatTimelineAttachmentChips([]protocol.ContextAttachment{att}, nil) {
			clickDest := ""
			if !isDir {
				clickDest = filePath
				if clickDest != "" && att.StartLine > 0 {
					clickDest = fmt.Sprintf("%s:L%d", clickDest, att.StartLine)
				}
			}
			otherPills = append(otherPills, bubbleAttachmentPill{
				key:       fmt.Sprintf("user-att-file-%d-%d", msgID, i),
				kind:      pillKindFile,
				isDir:     isDir,
				label:     c,
				tooltip:   filePath,
				clickDest: clickDest,
			})
		}
	}
	if len(fallbackChips) > 0 {
		rawChipCounts := make(map[string]int, len(rawAtts))
		for _, c := range formatTimelineAttachmentChips(rawAtts, nil) {
			rawChipCounts[c]++
		}
		for i, c := range fallbackChips {
			if rawChipCounts[c] > 0 {
				rawChipCounts[c]--
				continue
			}
			otherPills = append(otherPills, classifyFallbackChip(len(otherPills)+i, c))
		}
	}

	if len(imageAtts) == 0 {
		renderPills(otherPills)
		return
	}

	sigs := make([]*ui.Signal[inlineImageLoadState], len(imageAtts))
	for i, att := range imageAtts {
		sigs[i] = app.useAttachmentImage(att)
	}

	renderFallbackPill := func(key, label, previewPath string) {
		cursor := s.CursorDefault
		if previewPath != "" {
			cursor = s.CursorPointer
		}
		btn := ui.ButtonBase().Key(key).
			Role(ui.RoleButton).
			Label(label).
			Tooltip(previewPath).
			KeepFocus().
			TabStop(false).
			Style(
				s.Align(s.Center),
				s.Gap(Space1),
				s.Padding(2, 6),
				s.Radius(RadiusSM),
				s.Background(s.Palette.Accent.Alpha(0.14)),
				s.Cursor(cursor),
			)
		btn.Children(func() {
			ui.Box().AccessHidden(true).
				Style(s.Width(12), s.Height(12), s.NoShrink(true)).
				Draw(func(p *ui.Painter, r ui.Rect) {
					drawAttachmentImageGlyph(p, r, s.Palette.Accent)
				})
			ui.Text("@"+label).
				Style(
					s.FontSize(11),
					s.SingleLine(true),
					s.TextColor(s.Palette.Accent),
				)
		})
		if previewPath != "" {
			btn.OnClick(func() {
				app.openArtifactPreview(previewPath, protocol.ArtifactCategoryImage)
			})
		}
	}

	renderThumb := func(idx int, att protocol.ContextAttachment, sig *ui.Signal[inlineImageLoadState], gridTile bool) {
		label := attachmentDisplayName(att)
		rawPath := strings.TrimSpace(att.Path)
		key := fmt.Sprintf("user-att-img-%d-%d", msgID, idx)

		ui.Dynamic(func() {
			st := sig.Get()
			app.themeRev.Get()
			curSpec := app.currentTheme()
			m := app.msgs()

			previewPath := strings.TrimSpace(st.target.previewTarget)
			if previewPath == "" {
				previewPath = rawPath
			}
			tooltip := previewPath
			if tooltip == "" {
				tooltip = label
			}

			if st.src == nil {
				if !st.done {
					loadW, loadH := userBubbleSingleMinW, userBubbleSingleMinH
					if gridTile {
						loadW, loadH = userBubbleGridTileW, userBubbleGridTileH
					}
					ui.Box().Key(key+"-loading").
						Role(ui.RoleImage).
						Label(label).
						Style(
							s.Width(loadW),
							s.Height(loadH),
							s.Radius(RadiusMD),
							s.BorderWidth(1),
							s.BorderColor(curSpec.Tokens.HairlineBorder),
							s.Background(curSpec.Tokens.TrayBg),
							s.Align(s.Center),
							s.Justify(s.Center),
							s.Padding(Space1),
						).
						Children(func() {
							ui.Text(m.PreviewLoading()).
								Style(s.FontSize(10), s.SingleLine(true), s.TextColor(s.Palette.TextMuted)).
								TruncateMiddle()
						})
					return
				}
				renderFallbackPill(key+"-fallback", label, previewPath)
				return
			}

			imgSrc := st.src
			hasInlineContent := strings.TrimSpace(att.Content) != ""
			btnAttrs := []s.Attr{
				s.Radius(RadiusMD),
				s.BorderWidth(1),
				s.BorderColor(curSpec.Tokens.HairlineBorder),
				s.Background(curSpec.Tokens.TrayBg),
				s.Overflow(s.Clip),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Cursor(s.CursorPointer),
				s.Hover(s.BorderColor(s.Palette.Accent.Alpha(0.55))),
				s.Pressed(s.BorderColor(s.Palette.Accent)),
				transitionInteractiveColors().attr(),
			}

			if gridTile {
				btnAttrs = append(btnAttrs, s.Width(userBubbleGridTileW), s.Height(userBubbleGridTileH))
			} else {
				btnAttrs = append(btnAttrs,
					s.MinWidth(userBubbleSingleMinW),
					s.MinHeight(userBubbleSingleMinH),
					s.MaxWidth(userBubbleSingleMaxW),
					s.MaxHeight(userBubbleSingleMaxH),
				)
			}

			btn := ui.ButtonBase().Key(key).
				Role(ui.RoleButton).
				Label(label).
				Tooltip(tooltip).
				KeepFocus().
				TabStop(false).
				Style(btnAttrs...)

			btn.Children(func() {
				if gridTile {
					ui.Image(func() ui.ImageSource { return imgSrc }).
						Fit(ui.Contain).
						Label(label).
						Style(s.Width(s.Fill), s.Height(s.Fill))
					return
				}
				dispW, dispH := float32(200), float32(140)
				if iw, ih := ui.ImageSize(imgSrc); iw > 0 && ih > 0 {
					dispW, dispH = iw, ih
					if dispW > userBubbleSingleMaxW {
						dispH = dispH * (userBubbleSingleMaxW / dispW)
						dispW = userBubbleSingleMaxW
					}
					if dispH > userBubbleSingleMaxH {
						dispW = dispW * (userBubbleSingleMaxH / dispH)
						dispH = userBubbleSingleMaxH
					}
					if dispW < userBubbleSingleMinW {
						dispW = userBubbleSingleMinW
					}
					if dispH < userBubbleSingleMinH {
						dispH = userBubbleSingleMinH
					}
				}
				ui.Image(func() ui.ImageSource { return imgSrc }).
					Fit(ui.Contain).
					Label(label).
					Style(
						s.Width(dispW),
						s.Height(dispH),
						s.MaxWidth(userBubbleSingleMaxW),
						s.MaxHeight(userBubbleSingleMaxH),
					)
			})
			btn.OnClick(func() {
				if previewPath != "" {
					if !hasInlineContent {
						app.openArtifactPreview(previewPath, protocol.ArtifactCategoryImage)
						return
					}
					// For inline base64 attachments that also carry a filename hint,
					// prefer opening the workspace file only if it actually exists locally;
					// otherwise preview the decoded in-memory image directly.
					if target, err := app.resolveMarkdownImageTargetSpec(previewPath); err == nil && target.isLocalFile {
						if fi, sErr := os.Stat(target.localAbsPath); sErr == nil && !fi.IsDir() {
							app.openArtifactPreview(previewPath, protocol.ArtifactCategoryImage)
							return
						}
					}
				}
				app.openInlineImagePreview(label, imgSrc)
			})
		})
	}

	ui.Column().Key(fmt.Sprintf("user-atts-%d", msgID)).Style(s.Gap(SpaceTight)).Children(func() {
		if len(imageAtts) == 1 {
			renderThumb(0, imageAtts[0], sigs[0], false)
		} else {
			expanded := ui.NewSignal(app.isUserAttachExpanded(msgID))
			ui.Dynamic(func() {
				isExpanded := expanded.Get()
				visible := len(imageAtts)
				hidden := 0
				if !isExpanded && visible > userBubbleImageMaxInitial {
					hidden = visible - userBubbleImageMaxInitial
					visible = userBubbleImageMaxInitial
				}
				ui.Row().Style(s.Gap(SpaceTight), s.Wrap(true), s.Align(s.Center)).Children(func() {
					for i := 0; i < visible; i++ {
						renderThumb(i, imageAtts[i], sigs[i], true)
					}
					if hidden > 0 {
						moreLabel := fmt.Sprintf("+%d", hidden)
						moreBtn := ui.ButtonBase().Key(fmt.Sprintf("user-att-img-more-%d", msgID)).
							Role(ui.RoleButton).
							Label(moreLabel).
							KeepFocus().
							TabStop(false).
							Style(
								s.Height(28),
								s.Padding(0, Space2),
								s.Radius(RadiusMD),
								s.BorderWidth(1),
								s.BorderColor(spec.Tokens.HairlineBorder),
								s.Background(spec.Tokens.TrayBg),
								s.Align(s.Center),
								s.Justify(s.Center),
								s.Cursor(s.CursorPointer),
								s.Hover(s.BorderColor(s.Palette.Accent.Alpha(0.55))),
							)
						moreBtn.Children(func() {
							ui.Text(moreLabel).
								Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
						})
						moreBtn.OnClick(func() {
							app.setUserAttachExpanded(msgID, true)
							expanded.Set(true)
						})
					}
				})
			})
		}
		renderPills(otherPills)
	})
}
