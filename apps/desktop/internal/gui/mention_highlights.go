package gui

import (
	"fmt"
	"path"
	"sort"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/syntax"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	mentionPillBgAlpha     float32 = 0.14
	mentionPillBorderAlpha float32 = 0.32
	mentionPillHoverBorder float32 = 0.55
)

// mentionColorForKind maps each semantic mention kind to a WCAG AA theme token:
//   - Session (`@session`):  StatusWorking (crisp blue)
//   - Role    (`@role`):     Accent (signature indigo/lavender/gold)
//   - File    (`@file`):     Colleague2 (calm emerald/sage teal)
//   - Image   (`[Image #N]`): Colleague4 (warm amber/ochre)
func mentionColorForKind(spec ThemeSpec, kind protocol.MentionKind) s.Color {
	switch kind {
	case protocol.MentionKindSession:
		if spec.Tokens.StatusWorking.A > 0 {
			return spec.Tokens.StatusWorking
		}
	case protocol.MentionKindFile:
		if spec.Tokens.Colleague2.A > 0 {
			return spec.Tokens.Colleague2
		}
	case protocol.MentionKindImage:
		if spec.Tokens.Colleague4.A > 0 {
			return spec.Tokens.Colleague4
		}
	case protocol.MentionKindRole:
		if spec.UI != nil && spec.UI.Accent.A > 0 {
			return spec.UI.Accent
		}
	}
	if spec.UI != nil && spec.UI.Accent.A > 0 {
		return spec.UI.Accent
	}
	return s.Palette.Accent
}

// buildComposerMentionLookup constructs the deterministic MentionLookup for the active
// (or draft) composer context, along with a compact revision key used to avoid redundant
// syntax-language rebuilds across frames.
func (app *App) buildComposerMentionLookup(th *threadItem) (protocol.MentionLookup, string) {
	sessions, presences, worktrees, currentSessionID, projectID := app.candidateProjectSessions(th)
	isGit := app.projectIsGit(projectID)
	allLimit := max(len(sessions), client.DefaultRankedSessionsLimit)
	allSiblings := client.RankProjectSessionsForWorkspace(sessions, presences, worktrees, currentSessionID, projectID, "", allLimit, isGit)
	siblingLabels := sessionMentionLabelMap(allSiblings)

	pickedSessions := make(map[string]protocol.MentionSessionRef, len(app.composerPickedSessions))
	for tok, p := range app.composerPickedSessions {
		if strings.TrimSpace(p.SessionID) == "" {
			continue
		}
		pickedSessions[tok] = protocol.MentionSessionRef{
			ID:    p.SessionID,
			Title: p.Title,
		}
	}

	bySessID := make(map[string]protocol.MentionSessionRef, len(allSiblings))
	bySessLabel := make(map[string]protocol.MentionSessionRef, len(allSiblings))
	bySessTitle := make(map[string]protocol.MentionSessionRef, len(allSiblings))
	titleCount := make(map[string]int, len(allSiblings))
	bySessRawTitle := make(map[string]protocol.MentionSessionRef, len(allSiblings))
	rawTitleCount := make(map[string]int, len(allSiblings))

	for _, cand := range allSiblings {
		ref := protocol.MentionSessionRef{ID: cand.SessionID, Title: cand.Title}
		bySessID[strings.ToLower(cand.SessionID)] = ref
		if lbl := strings.TrimSpace(siblingLabels[cand.SessionID]); lbl != "" {
			bySessLabel[strings.ToLower(lbl)] = ref
		}
		san := strings.ToLower(sanitizeSessionMentionLabel(cand.Title, cand.SessionID))
		titleCount[san]++
		if titleCount[san] == 1 {
			bySessTitle[san] = ref
		} else {
			delete(bySessTitle, san)
		}
		rawT := strings.ToLower(strings.TrimSpace(cand.Title))
		if rawT != "" {
			rawTitleCount[rawT]++
			if rawTitleCount[rawT] == 1 {
				bySessRawTitle[rawT] = ref
			} else {
				delete(bySessRawTitle, rawT)
			}
		}
	}

	delegatableRoles := protocol.DelegatableRoles(app.rolesForHost(app.composerRoleHostID(th)))
	roleMap := make(map[string]protocol.MentionRoleRef, len(delegatableRoles))
	for _, r := range delegatableRoles {
		roleMap[protocol.CanonicalRoleName(r.Name)] = protocol.MentionRoleRef{
			Name:          r.Name,
			TargetSummary: protocol.FormatRoleTargetSummary(r.EffectiveTarget),
		}
	}

	files, _ := app.candidateWorkspaceFiles(th)
	dirs := protocol.ExtractWorkspaceDirectories(files)
	knownExact := make(map[string]string, len(files)+len(dirs)*2+len(app.composerPickedFiles))
	byBase := make(map[string]string, len(files)+len(dirs))
	baseCount := make(map[string]int, len(files)+len(dirs))

	registerFile := func(fp string) {
		clean := strings.TrimPrefix(strings.ReplaceAll(strings.TrimSpace(fp), "\\", "/"), "./")
		if clean == "" {
			return
		}
		if _, dup := knownExact[clean]; dup {
			return
		}
		knownExact[clean] = clean
		if strings.HasSuffix(clean, "/") {
			trimmed := strings.TrimRight(clean, "/")
			if trimmed != "" && strings.ContainsRune(trimmed, '/') {
				if _, exists := knownExact[trimmed]; !exists {
					knownExact[trimmed] = clean
				}
			}
			b := protocol.MentionPathDisplayBase(clean)
			if b != "" && b != "/" {
				baseCount[b]++
				if baseCount[b] == 1 {
					byBase[b] = clean
				} else {
					delete(byBase, b)
				}
			}
			return
		}
		b := path.Base(clean)
		baseCount[b]++
		if baseCount[b] == 1 {
			byBase[b] = clean
		} else {
			delete(byBase, b)
		}
	}
	for fp := range app.composerPickedFiles {
		registerFile(fp)
	}
	for _, fp := range files {
		registerFile(fp)
	}
	for _, dirPath := range dirs {
		registerFile(dirPath)
	}

	imagesMap := protocol.BuildMentionImagesMap(app.composerAttachments)

	lookup := protocol.MentionLookup{
		PickedSessions:         pickedSessions,
		SessionByID:            bySessID,
		SessionByLabel:         bySessLabel,
		SessionByTitle:         bySessTitle,
		SessionByRawTitle:      bySessRawTitle,
		Roles:                  roleMap,
		ExactFiles:             knownExact,
		UniqueFileBase:         byBase,
		Images:                 imagesMap,
		AllowQuotedExtFallback: hasRecognizedFileExtension,
	}

	var keyB strings.Builder
	fmt.Fprintf(&keyB, "p:%s|s:%s|sc:%d|ps:%d|rc:%d|fc:%d|pf:%d|ic:%d",
		projectID, currentSessionID, len(allSiblings), len(pickedSessions), len(roleMap), len(knownExact), len(app.composerPickedFiles), len(imagesMap))
	for _, r := range delegatableRoles {
		keyB.WriteByte('|')
		keyB.WriteString(r.Name)
	}
	for _, cand := range allSiblings {
		keyB.WriteByte('|')
		keyB.WriteString(cand.SessionID)
		keyB.WriteByte(':')
		keyB.WriteString(cand.Title)
	}
	for i := 1; i <= len(imagesMap); i++ {
		if ref, ok := imagesMap[i]; ok {
			keyB.WriteString("|img:")
			keyB.WriteString(ref.Path)
		}
	}
	return lookup, keyB.String()
}

// makeComposerMentionLanguage creates a lightweight single-line syntax.Language that
// tokenizes resolved `@[session]`, `@role`, `@file`, and `[Image #N]` mentions into
// distinct TokenKinds styled by the composer editor Theme.
func makeComposerMentionLanguage(lookup protocol.MentionLookup) *syntax.Language {
	return &syntax.Language{
		Name: "skein-composer",
		Tokenizer: syntax.TokenizerFunc(func(line string, _ uint64, tokens []syntax.Token) ([]syntax.Token, uint64) {
			if len(line) == 0 {
				return tokens, 0
			}
			if !protocol.TextMayContainMention(line) {
				return append(tokens, syntax.Token{End: len(line), Kind: syntax.TokenText}), 0
			}
			spans, _ := protocol.FindMentionSpans(line, lookup)
			if len(spans) == 0 {
				return append(tokens, syntax.Token{End: len(line), Kind: syntax.TokenText}), 0
			}
			pos := 0
			for _, sp := range spans {
				if sp.Start < pos || sp.End <= sp.Start || sp.End > len(line) {
					continue
				}
				if sp.Start > pos {
					tokens = append(tokens, syntax.Token{End: sp.Start, Kind: syntax.TokenText})
				}
				kind := syntax.TokenType
				switch sp.Kind {
				case protocol.MentionKindSession:
					kind = syntax.TokenLink
				case protocol.MentionKindRole:
					kind = syntax.TokenMeta
				case protocol.MentionKindFile:
					kind = syntax.TokenType
				case protocol.MentionKindImage:
					kind = syntax.TokenString
				}
				tokens = append(tokens, syntax.Token{End: sp.End, Kind: kind})
				pos = sp.End
			}
			if pos < len(line) {
				tokens = append(tokens, syntax.Token{End: len(line), Kind: syntax.TokenText})
			}
			return tokens, 0
		}),
	}
}

// applyComposerMentionThemeTokens configures the editor.Theme token styles for
// inline session, role, file, and attached-image mentions.
func applyComposerMentionThemeTokens(theme *editor.Theme, spec ThemeSpec) {
	if theme == nil {
		return
	}
	theme.Tokens[syntax.TokenLink] = editor.TokenStyle{
		Color: mentionColorForKind(spec, protocol.MentionKindSession),
		Bold:  true,
	}
	theme.Tokens[syntax.TokenMeta] = editor.TokenStyle{
		Color: mentionColorForKind(spec, protocol.MentionKindRole),
		Bold:  true,
	}
	theme.Tokens[syntax.TokenType] = editor.TokenStyle{
		Color: mentionColorForKind(spec, protocol.MentionKindFile),
		Bold:  true,
	}
	theme.Tokens[syntax.TokenString] = editor.TokenStyle{
		Color: mentionColorForKind(spec, protocol.MentionKindImage),
		Bold:  true,
	}
}

// syncComposerMentionHighlights refreshes the composer editor's live mention syntax
// language and tinted TextBackgrounds whenever text, mention candidates, or theme change.
func (ctrl *vimEditorController) syncComposerMentionHighlights(spec ThemeSpec) {
	if ctrl == nil || ctrl.readOnly || ctrl.app == nil || ctrl.state.Buffer == nil {
		return
	}
	applyComposerMentionThemeTokens(ctrl.state.Theme, spec)

	buf := ctrl.state.Buffer
	ver := buf.Version()
	text := buf.String()
	if !protocol.TextMayContainMention(text) {
		if len(ctrl.state.TextBackgrounds) > 0 {
			ctrl.state.TextBackgrounds = nil
		}
		ctrl.mentionLastBuf = buf
		ctrl.mentionLastVer = ver
		ctrl.mentionLastTheme = ctrl.app.themeRev.Peek()
		return
	}

	th := ctrl.app.activeThread()
	lookup, lookupKey := ctrl.app.buildComposerMentionLookup(th)
	themeRev := ctrl.app.themeRev.Peek()

	if ctrl.mentionLastBuf != buf || ctrl.mentionLangKey != lookupKey {
		buf.SetLanguage(makeComposerMentionLanguage(lookup))
		ctrl.mentionLastBuf = buf
		ctrl.mentionLangKey = lookupKey
	} else if ctrl.mentionLastVer == ver && ctrl.mentionLastTheme == themeRev {
		return
	}

	spans, _ := protocol.FindMentionSpans(text, lookup)
	if len(spans) == 0 {
		ctrl.state.TextBackgrounds = nil
	} else {
		bgs := make([]editor.TextBackground, 0, len(spans))
		for _, sp := range spans {
			col := mentionColorForKind(spec, sp.Kind)
			bgs = append(bgs, editor.TextBackground{
				Start: sp.Start,
				End:   sp.End,
				Color: col.Alpha(mentionPillBgAlpha),
			})
		}
		ctrl.state.TextBackgrounds = bgs
	}
	ctrl.mentionLastVer = ver
	ctrl.mentionLastTheme = themeRev
}

// buildUserBubbleMentionSpans builds rich inline ui.Spans for a user message bubble,
// highlighting resolved `@[session]`, `@role`, and `@file` tokens that belong to the
// message's attachments/annotations and compositing any active timeline search matches.
func buildUserBubbleMentionSpans(
	spec ThemeSpec,
	content string,
	rawAtts []protocol.ContextAttachment,
	fallbackChips []string,
	searchQuery string,
) ([]ui.Span, bool) {
	if content == "" {
		return nil, false
	}

	var mentionSpans []protocol.MentionSpan
	if protocol.TextMayContainMention(content) && (len(rawAtts) > 0 || len(fallbackChips) > 0) {
		lookup := protocol.BuildBubbleMentionLookup(rawAtts, nil, fallbackChips)
		mentionSpans, _ = protocol.FindMentionSpans(content, lookup)
	}

	type byteRange struct {
		start, end int
	}
	var searchRanges []byteRange
	q := strings.TrimSpace(searchQuery)
	if q != "" {
		lowerContent := strings.ToLower(content)
		lowerQ := strings.ToLower(q)
		if len(lowerContent) == len(content) {
			for pos := 0; pos < len(lowerContent); {
				rel := strings.Index(lowerContent[pos:], lowerQ)
				if rel < 0 {
					break
				}
				st := pos + rel
				en := st + len(lowerQ)
				if en > len(content) {
					break
				}
				searchRanges = append(searchRanges, byteRange{start: st, end: en})
				pos = en
			}
		} else {
			// Rune-level case-folding fallback when byte length changes under strings.ToLower
			// (e.g. Turkish dotted capital I 'İ'), preserving both mentions and search highlights.
			for _, rg := range findCaseInsensitiveRanges(content, q) {
				searchRanges = append(searchRanges, byteRange{start: rg[0], end: rg[1]})
			}
		}
	}

	if len(mentionSpans) == 0 && len(searchRanges) == 0 {
		return nil, false
	}

	cuts := make([]int, 0, 2+len(mentionSpans)*2+len(searchRanges)*2)
	cuts = append(cuts, 0, len(content))
	for _, sp := range mentionSpans {
		if sp.Start >= 0 && sp.End <= len(content) && sp.Start < sp.End {
			cuts = append(cuts, sp.Start, sp.End)
		}
	}
	for _, sr := range searchRanges {
		if sr.start >= 0 && sr.end <= len(content) && sr.start < sr.end {
			cuts = append(cuts, sr.start, sr.end)
		}
	}
	sort.Ints(cuts)
	uniqCuts := cuts[:0]
	for _, c := range cuts {
		if len(uniqCuts) == 0 || uniqCuts[len(uniqCuts)-1] != c {
			uniqCuts = append(uniqCuts, c)
		}
	}

	mentionKindAt := func(pos int) (protocol.MentionKind, bool) {
		for _, sp := range mentionSpans {
			if pos >= sp.Start && pos < sp.End {
				return sp.Kind, true
			}
		}
		return "", false
	}
	isSearchAt := func(pos int) bool {
		for _, sr := range searchRanges {
			if pos >= sr.start && pos < sr.end {
				return true
			}
		}
		return false
	}

	spans := make([]ui.Span, 0, len(uniqCuts)-1)
	for i := 0; i+1 < len(uniqCuts); i++ {
		segStart, segEnd := uniqCuts[i], uniqCuts[i+1]
		if segStart >= segEnd {
			continue
		}
		seg := content[segStart:segEnd]
		if isSearchAt(segStart) {
			spans = append(spans, ui.Span{
				Text: seg,
				Style: s.Of(
					s.TextColor(s.Palette.Text),
					s.Background(spec.SearchHighlightBg),
					s.FontWeight(700),
					s.Underline(true),
					s.Radius(3),
					s.Padding(0, 2),
				),
			})
			continue
		}
		if kind, ok := mentionKindAt(segStart); ok {
			col := mentionColorForKind(spec, kind)
			weight := s.Semibold
			if kind == protocol.MentionKindFile {
				weight = s.Medium
			}
			spans = append(spans, ui.Span{
				Text: seg,
				Style: s.Of(
					s.TextColor(col),
					s.Background(col.Alpha(mentionPillBgAlpha)),
					s.FontWeight(weight),
					s.Radius(RadiusSM),
					s.Padding(0, 3),
				),
			})
			continue
		}
		spans = append(spans, ui.Span{
			Text:  seg,
			Style: s.TextColor(s.Palette.Text),
		})
	}
	return spans, len(spans) > 0
}
