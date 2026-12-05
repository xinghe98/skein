package vim

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxUndoHistory = 500
	maxDesiredCol  = 1 << 30
)

// VisualKind represents the active visual selection mode of a Buffer.
type VisualKind uint8

const (
	VisualNone VisualKind = iota
	VisualChar
	VisualLine
)

// Clipboard provides optional host clipboard hooks for Buffer yank/paste operations.
type Clipboard struct {
	Read  func() string
	Write func(string)
}

// BufferResult reports how Buffer.HandleKey processed a modal key chord.
type BufferResult struct {
	Handled     bool
	Changed     bool
	EnterInsert bool
	Yanked      string
}

type bufSnapshot struct {
	text   string
	cursor int
}

type findState struct {
	kind   rune // 'f', 'F', 't', 'T'
	target rune
}

type insertOpKind uint8

const (
	insOpText insertOpKind = iota + 1
	insOpBackspace
	insOpDeleteFwd
	insOpDeleteWordBack
	insOpDeleteLineStart
)

type insertOp struct {
	kind insertOpKind
	text string
}

type repeatSpec struct {
	insertEntry string
	chords      []string
	count       int
	preset      Preset
	insertOps   []insertOp
}

func cloneRepeatSpec(src *repeatSpec) *repeatSpec {
	if src == nil {
		return nil
	}
	out := &repeatSpec{
		insertEntry: src.insertEntry,
		count:       src.count,
		preset:      src.preset,
	}
	if len(src.chords) > 0 {
		out.chords = make([]string, len(src.chords))
		copy(out.chords, src.chords)
	}
	if len(src.insertOps) > 0 {
		out.insertOps = make([]insertOp, len(src.insertOps))
		copy(out.insertOps, src.insertOps)
	}
	return out
}

// Buffer is a zero-UI-dependency UTF-8 modal text buffer state machine shared
// by writable ChatComposer buffers and read-only Timeline message buffers.
type Buffer struct {
	text             string
	cursor           int
	anchor           int
	desiredCol       int
	readOnly         bool
	visual           VisualKind
	clipboard        Clipboard
	lastYank         string
	lastYankLinewise bool

	pendingOp      string
	pendingMotion  string
	pendingTextObj rune
	awaitChar      rune
	opCount        int
	bufCount       int
	hasExplicitCnt bool
	lastFind       findState

	undoStack  []bufSnapshot
	redoStack  []bufSnapshot
	inInsertTx bool
	replaying  bool

	cmdChords    []string
	cmdCount     int
	visualChords []string
	activeRepeat *repeatSpec
	lastRepeat   *repeatSpec
}

// NewBuffer creates a modal Buffer initialized with initial text and readOnly policy.
func NewBuffer(initial string, readOnly bool) *Buffer {
	b := &Buffer{
		text:     initial,
		readOnly: readOnly,
	}
	b.cursor = clampNormalCursor(b.text, 0)
	b.anchor = b.cursor
	b.desiredCol = runeColInLine(b.text, b.cursor)
	return b
}

// SetClipboard configures host clipboard Read/Write callbacks.
func (b *Buffer) SetClipboard(cb Clipboard) {
	b.clipboard = cb
}

// SetReadOnly updates whether mutating commands are blocked.
func (b *Buffer) SetReadOnly(ro bool) {
	b.readOnly = ro
	if ro {
		if b.pendingOp == "d" || b.pendingOp == "c" {
			b.clearPending()
		}
		if b.awaitChar == 'r' {
			b.clearPending()
		}
		b.inInsertTx = false
		b.activeRepeat = nil
	}
}

// ReadOnly reports whether the buffer rejects mutating operations.
func (b *Buffer) ReadOnly() bool {
	return b.readOnly
}

// Text returns the full UTF-8 buffer contents.
func (b *Buffer) Text() string {
	return b.text
}

// SetText replaces buffer contents while keeping cursor and selection clamped
// to valid UTF-8 rune boundaries.
func (b *Buffer) SetText(s string) {
	b.text = s
	if b.inInsertTx {
		b.cursor = clampRuneBoundary(b.text, b.cursor)
	} else {
		b.cursor = clampNormalCursor(b.text, b.cursor)
	}
	if b.visual != VisualNone {
		b.anchor = clampNormalCursor(b.text, b.anchor)
	} else {
		b.anchor = b.cursor
	}
	b.desiredCol = runeColInLine(b.text, b.cursor)
}

// Cursor returns the active cursor position as a UTF-8 byte offset.
func (b *Buffer) Cursor() int {
	return b.cursor
}

// Selection returns the selection anchor and head UTF-8 byte offsets.
func (b *Buffer) Selection() (anchorByte, headByte int) {
	if b.visual == VisualNone {
		return b.cursor, b.cursor
	}
	return b.anchor, b.cursor
}

// SetSelection sets the anchor and cursor byte offsets (clamped to valid UTF-8
// rune boundaries). When anchorByte != headByte, VisualChar mode becomes active
// unless VisualLine is already active.
func (b *Buffer) SetSelection(anchorByte, headByte int) {
	a := clampRuneBoundary(b.text, anchorByte)
	h := clampRuneBoundary(b.text, headByte)
	b.anchor = a
	b.cursor = h
	if a == h {
		b.visual = VisualNone
	} else if b.visual == VisualNone {
		b.visual = VisualChar
	}
	b.desiredCol = runeColInLine(b.text, b.cursor)
}

// VisualSelectionRange returns the half-open [startByte, endByte) byte range of
// the active Visual selection, including the rune under the cursor in VisualChar
// mode and full line bounds (including trailing '\n' when present) in VisualLine mode.
func (b *Buffer) VisualSelectionRange() (startByte, endByte int, active bool) {
	if b.visual == VisualNone {
		return 0, 0, false
	}
	lo, hi := b.anchor, b.cursor
	if lo > hi {
		lo, hi = hi, lo
	}
	lo = clampRuneBoundary(b.text, lo)
	hi = clampRuneBoundary(b.text, hi)

	switch b.visual {
	case VisualChar:
		end := hi
		if hi < len(b.text) {
			end = nextRuneEnd(b.text, hi)
		}
		return lo, end, true
	case VisualLine:
		start := lineStart(b.text, lo)
		end := lineEndWithNewline(b.text, hi)
		return start, end, true
	default:
		return 0, 0, false
	}
}

// Visual returns the current VisualKind (VisualNone, VisualChar, or VisualLine).
func (b *Buffer) Visual() VisualKind {
	return b.visual
}

// CancelVisual exits Visual mode and clears any pending operator state.
func (b *Buffer) CancelVisual() {
	b.visual = VisualNone
	b.anchor = b.cursor
	b.visualChords = nil
	b.clearPending()
}

// PendingOp returns the active pending operator ("d", "c", "y"), or "" if none.
func (b *Buffer) PendingOp() string {
	return b.pendingOp
}

// PendingDisplay returns a compact Neovim-style status string representing
// any in-progress count, operator, text-object prefix, motion prefix, or
// character-argument prompt inside the Buffer (e.g. "3", "d", "2d", "ci", "df", "g", "r").
// Returns "" when no multi-key buffer command is pending.
func (b *Buffer) PendingDisplay() string {
	if b == nil {
		return ""
	}
	if b.opCount <= 0 && b.pendingOp == "" && (!b.hasExplicitCnt || b.bufCount <= 0) &&
		b.pendingTextObj == 0 && b.pendingMotion == "" && b.awaitChar == 0 {
		return ""
	}
	var sb strings.Builder
	if b.opCount > 0 {
		sb.WriteString(strconv.Itoa(b.opCount))
	}
	sb.WriteString(b.pendingOp)
	if b.hasExplicitCnt && b.bufCount > 0 {
		sb.WriteString(strconv.Itoa(b.bufCount))
	}
	if b.pendingTextObj != 0 {
		sb.WriteRune(b.pendingTextObj)
	}
	sb.WriteString(b.pendingMotion)
	if b.awaitChar != 0 {
		sb.WriteRune(b.awaitChar)
	}
	return sb.String()
}

// LastYank returns the most recently yanked or deleted register text.
func (b *Buffer) LastYank() string {
	return b.lastYank
}

// TokenRangeAtCursor scans backward from Cursor() to the nearest preceding
// whitespace rune and returns the half-open UTF-8 byte range [start, end)
// along with the contiguous token prefix before the caret.
func (b *Buffer) TokenRangeAtCursor() (start, end int, prefix string) {
	cur := clampRuneBoundary(b.text, b.cursor)
	i := cur
	for i > 0 {
		r, sz := utf8.DecodeLastRuneInString(b.text[:i])
		if unicode.IsSpace(r) {
			break
		}
		i -= sz
	}
	return i, cur, b.text[i:cur]
}

// TokenPrefixAtCursor scans backward from Cursor() to the nearest preceding
// whitespace rune and returns the contiguous token prefix before the caret
// (used for @file and /cmd ASCII Guard detection).
func (b *Buffer) TokenPrefixAtCursor() string {
	_, _, prefix := b.TokenRangeAtCursor()
	return prefix
}

// ReplaceRange replaces the half-open UTF-8 byte span [start, end) with
// replacement, clamping bounds to valid UTF-8 rune boundaries in [0, len(b.text)]
// with start <= end. It records undo cleanly, cancels visual selection, and
// places the cursor immediately after replacement. Returns false if readOnly.
func (b *Buffer) ReplaceRange(start, end int, replacement string) bool {
	if b.readOnly {
		return false
	}
	start = clampRuneBoundary(b.text, start)
	end = clampRuneBoundary(b.text, end)
	if start > end {
		start, end = end, start
	}
	if b.inInsertTx {
		if len(b.undoStack) == 0 {
			b.pushUndo()
		}
	} else {
		b.pushUndo()
	}
	b.visual = VisualNone
	b.visualChords = nil
	b.clearPending()
	b.text = b.text[:start] + replacement + b.text[end:]
	b.cursor = start + len(replacement)
	b.anchor = b.cursor
	b.desiredCol = runeColInLine(b.text, b.cursor)
	return true
}

// ApplyInsertEntry positions the cursor (and opens a line for "o"/"O") to enter
// Insert mode for kind in {"i", "a", "I", "A", "o", "O"}. Returns false when readOnly
// or when kind is unrecognized.
func (b *Buffer) ApplyInsertEntry(kind string) bool {
	if b.readOnly {
		return false
	}
	switch kind {
	case "i", "a", "I", "A", "o", "O":
	default:
		return false
	}

	b.CancelVisual()
	b.pushUndo()
	b.inInsertTx = true
	if !b.replaying {
		b.activeRepeat = &repeatSpec{insertEntry: kind}
		if kind == "o" || kind == "O" {
			b.lastRepeat = b.activeRepeat
		}
	}

	ls, le := lineBounds(b.text, b.cursor)
	switch kind {
	case "i":
		b.cursor = clampRuneBoundary(b.text, b.cursor)
	case "a":
		if b.cursor < le {
			b.cursor = nextRuneEnd(b.text, b.cursor)
		}
	case "I":
		b.cursor = firstNonBlankInRange(b.text, ls, le)
	case "A":
		b.cursor = le
	case "o":
		b.text = b.text[:le] + "\n" + b.text[le:]
		b.cursor = le + 1
	case "O":
		b.text = b.text[:ls] + "\n" + b.text[ls:]
		b.cursor = ls
	}
	b.anchor = b.cursor
	b.desiredCol = runeColInLine(b.text, b.cursor)
	return true
}

// ExitInsert finalizes the current Insert-mode undo transaction and steps the
// cursor left by one rune if positioned at end-of-line on a non-empty line.
func (b *Buffer) ExitInsert() {
	if b.inInsertTx {
		b.inInsertTx = false
		if !b.replaying && len(b.undoStack) > 0 {
			top := b.undoStack[len(b.undoStack)-1]
			if top.text == b.text {
				// Discard no-op undo snapshot from bare i<Esc> without edits.
				b.undoStack = b.undoStack[:len(b.undoStack)-1]
			}
		}
		if !b.replaying && b.activeRepeat != nil {
			if b.activeRepeat.insertEntry == "" || b.activeRepeat.insertEntry == "o" || b.activeRepeat.insertEntry == "O" || len(b.activeRepeat.insertOps) > 0 {
				b.lastRepeat = b.activeRepeat
			}
			b.activeRepeat = nil
		}
	}
	ls, le := lineBounds(b.text, b.cursor)
	if b.cursor >= le && le > ls {
		b.cursor = prevRuneStart(b.text, le)
	} else {
		b.cursor = clampNormalCursor(b.text, b.cursor)
	}
	b.anchor = b.cursor
	b.desiredCol = runeColInLine(b.text, b.cursor)
}

func (b *Buffer) ensureInsertTx() {
	if !b.inInsertTx {
		b.pushUndo()
		b.inInsertTx = true
		if !b.replaying && b.activeRepeat == nil {
			b.activeRepeat = &repeatSpec{insertEntry: "i"}
		}
	}
}

func (b *Buffer) recordInsertOp(op insertOp) {
	if !b.replaying && b.activeRepeat != nil {
		b.activeRepeat.insertOps = append(b.activeRepeat.insertOps, op)
		b.lastRepeat = b.activeRepeat
	}
}

// InsertText inserts UTF-8 text s at the current cursor position in Insert mode.
func (b *Buffer) InsertText(s string) {
	if b.readOnly || s == "" {
		return
	}
	b.ensureInsertTx()
	cur := clampRuneBoundary(b.text, b.cursor)
	b.text = b.text[:cur] + s + b.text[cur:]
	b.cursor = cur + len(s)
	b.anchor = b.cursor
	b.desiredCol = runeColInLine(b.text, b.cursor)
	b.recordInsertOp(insertOp{kind: insOpText, text: s})
}

// Backspace deletes one UTF-8 rune before the cursor.
func (b *Buffer) Backspace() bool {
	if b.readOnly {
		return false
	}
	cur := clampRuneBoundary(b.text, b.cursor)
	if cur <= 0 {
		return false
	}
	b.ensureInsertTx()
	prev := prevRuneStart(b.text, cur)
	b.text = b.text[:prev] + b.text[cur:]
	b.cursor = prev
	b.anchor = b.cursor
	b.desiredCol = runeColInLine(b.text, b.cursor)
	b.recordInsertOp(insertOp{kind: insOpBackspace})
	return true
}

// DeleteForward deletes one UTF-8 rune at/after the cursor.
func (b *Buffer) DeleteForward() bool {
	if b.readOnly {
		return false
	}
	cur := clampRuneBoundary(b.text, b.cursor)
	if cur >= len(b.text) {
		return false
	}
	b.ensureInsertTx()
	next := nextRuneEnd(b.text, cur)
	b.text = b.text[:cur] + b.text[next:]
	b.cursor = cur
	b.anchor = b.cursor
	b.desiredCol = runeColInLine(b.text, b.cursor)
	b.recordInsertOp(insertOp{kind: insOpDeleteFwd})
	return true
}

// DeleteWordBack deletes one Vim word before the cursor (<C-w> in Insert mode).
func (b *Buffer) DeleteWordBack() bool {
	if b.readOnly {
		return false
	}
	cur := clampRuneBoundary(b.text, b.cursor)
	if cur <= 0 {
		return false
	}
	b.ensureInsertTx()
	ls := lineStart(b.text, cur)
	var start int
	if cur == ls {
		start = prevRuneStart(b.text, cur)
	} else {
		p := cur
		for p > ls {
			r, sz := utf8.DecodeLastRuneInString(b.text[:p])
			if r != ' ' && r != '\t' {
				break
			}
			p -= sz
		}
		if p == ls {
			start = ls
		} else {
			r, sz := utf8.DecodeLastRuneInString(b.text[:p])
			cls := wordCharClass(r, false)
			p -= sz
			for p > ls {
				pr, psz := utf8.DecodeLastRuneInString(b.text[:p])
				if wordCharClass(pr, false) != cls {
					break
				}
				p -= psz
			}
			start = p
		}
	}
	b.text = b.text[:start] + b.text[cur:]
	b.cursor = start
	b.anchor = b.cursor
	b.desiredCol = runeColInLine(b.text, b.cursor)
	b.recordInsertOp(insertOp{kind: insOpDeleteWordBack})
	return true
}

// DeleteToLineStart deletes from the cursor back to the beginning of the current line (<C-u> in Insert mode).
func (b *Buffer) DeleteToLineStart() bool {
	if b.readOnly {
		return false
	}
	cur := clampRuneBoundary(b.text, b.cursor)
	ls := lineStart(b.text, cur)
	if cur <= ls {
		return false
	}
	b.ensureInsertTx()
	b.text = b.text[:ls] + b.text[cur:]
	b.cursor = ls
	b.anchor = b.cursor
	b.desiredCol = 0
	b.recordInsertOp(insertOp{kind: insOpDeleteLineStart})
	return true
}

func (b *Buffer) pushUndo() {
	if b.replaying || b.readOnly {
		return
	}
	snap := bufSnapshot{
		text:   b.text,
		cursor: b.cursor,
	}
	if len(b.undoStack) >= maxUndoHistory {
		copy(b.undoStack, b.undoStack[1:])
		b.undoStack[len(b.undoStack)-1] = snap
	} else {
		b.undoStack = append(b.undoStack, snap)
	}
	b.redoStack = nil
}

// Undo restores the previous buffer snapshot.
func (b *Buffer) Undo() bool {
	if b.readOnly || len(b.undoStack) == 0 {
		return false
	}
	b.inInsertTx = false
	b.activeRepeat = nil
	b.CancelVisual()

	curSnap := bufSnapshot{text: b.text, cursor: b.cursor}
	last := b.undoStack[len(b.undoStack)-1]
	b.undoStack = b.undoStack[:len(b.undoStack)-1]
	if len(b.redoStack) >= maxUndoHistory {
		copy(b.redoStack, b.redoStack[1:])
		b.redoStack[len(b.redoStack)-1] = curSnap
	} else {
		b.redoStack = append(b.redoStack, curSnap)
	}

	b.text = last.text
	b.cursor = clampNormalCursor(b.text, last.cursor)
	b.anchor = b.cursor
	b.desiredCol = runeColInLine(b.text, b.cursor)
	return true
}

// Redo re-applies the most recently undone buffer snapshot.
func (b *Buffer) Redo() bool {
	if b.readOnly || len(b.redoStack) == 0 {
		return false
	}
	b.inInsertTx = false
	b.activeRepeat = nil
	b.CancelVisual()

	curSnap := bufSnapshot{text: b.text, cursor: b.cursor}
	next := b.redoStack[len(b.redoStack)-1]
	b.redoStack = b.redoStack[:len(b.redoStack)-1]
	if len(b.undoStack) >= maxUndoHistory {
		copy(b.undoStack, b.undoStack[1:])
		b.undoStack[len(b.undoStack)-1] = curSnap
	} else {
		b.undoStack = append(b.undoStack, curSnap)
	}

	b.text = next.text
	b.cursor = clampNormalCursor(b.text, next.cursor)
	b.anchor = b.cursor
	b.desiredCol = runeColInLine(b.text, b.cursor)
	return true
}

func (b *Buffer) setYank(s string, linewise bool) {
	b.lastYank = s
	b.lastYankLinewise = linewise
	if b.clipboard.Write != nil {
		b.clipboard.Write(s)
	}
}

func (b *Buffer) readPastePayload() (string, bool) {
	if b.clipboard.Read != nil {
		if s := b.clipboard.Read(); s != "" {
			if s == b.lastYank {
				return s, b.lastYankLinewise || strings.HasSuffix(s, "\n")
			}
			return s, strings.HasSuffix(s, "\n")
		}
	}
	if b.lastYank == "" {
		return "", false
	}
	return b.lastYank, b.lastYankLinewise || strings.HasSuffix(b.lastYank, "\n")
}

func (b *Buffer) clearPending() {
	b.pendingOp = ""
	b.pendingMotion = ""
	b.pendingTextObj = 0
	b.awaitChar = 0
	b.opCount = 0
	b.bufCount = 0
	b.hasExplicitCnt = false
	b.cmdChords = nil
	b.cmdCount = 0
}

func (b *Buffer) commitRepeat(chords []string, count int, preset Preset, enterInsert bool) {
	if b.replaying {
		return
	}
	copied := make([]string, len(chords))
	copy(copied, chords)
	spec := &repeatSpec{
		chords: copied,
		count:  max(1, count),
		preset: preset,
	}
	if enterInsert {
		b.activeRepeat = spec
		b.lastRepeat = spec
	} else {
		b.activeRepeat = nil
		b.lastRepeat = spec
	}
}

type motionKind uint8

const (
	motionExclusive motionKind = iota
	motionInclusive
	motionLinewise
)

type motionTarget struct {
	pos   int
	kind  motionKind
	valid bool
}

// HandleKey processes a single key chord in Normal, Visual, or Operator-Pending state.
func (b *Buffer) HandleKey(chord string, count int, preset Preset) BufferResult {
	if chord == "" {
		return BufferResult{}
	}
	if !IsValidPreset(preset) {
		preset = PresetQwertyHJKL
	}
	norm := canonicalizeSpecialToken(chord)

	// 1. Awaiting target character for f/F/t/T or r<char>.
	if b.awaitChar != 0 {
		return b.handleAwaitChar(norm, count, preset)
	}

	// 2. <Esc> cancels pending operator/prefix or active Visual selection.
	if norm == "<Esc>" || norm == "<C-[>" {
		if b.pendingOp != "" || b.pendingMotion != "" || b.pendingTextObj != 0 || b.bufCount > 0 {
			b.clearPending()
			return BufferResult{Handled: true}
		}
		if b.visual != VisualNone {
			b.CancelVisual()
			return BufferResult{Handled: true}
		}
		return BufferResult{}
	}

	// 3. Internal count accumulation [1-9][0-9]* when not mid-prefix ("g" or text object "i"/"a").
	if b.pendingMotion == "" && b.pendingTextObj == 0 {
		if len(norm) == 1 && norm[0] >= '1' && norm[0] <= '9' {
			b.bufCount = accumulateCount(b.bufCount, int(norm[0]-'0'))
			b.hasExplicitCnt = true
			return BufferResult{Handled: true}
		}
		if norm == "0" && b.bufCount > 0 {
			b.bufCount = accumulateCount(b.bufCount, 0)
			b.hasExplicitCnt = true
			return BufferResult{Handled: true}
		}
	}

	effCount, explicitCount := b.resolveEffectiveCount(count)

	// 4. Pending text object suffix after 'i' or 'a' (in Op-Pending or Visual mode).
	if b.pendingTextObj != 0 {
		return b.handleTextObjectSuffix(norm, effCount, preset)
	}

	// 5. Pending 'g' prefix (gg, gJ).
	if b.pendingMotion == "g" {
		return b.handleGPrefix(norm, effCount, explicitCount, preset)
	}

	// 6. Operator-Pending mode ("d", "c", "y").
	if b.pendingOp != "" {
		return b.handleOperatorPending(norm, effCount, explicitCount, preset)
	}

	// 7. Visual mode (VisualChar / VisualLine).
	if b.visual != VisualNone {
		return b.handleVisual(norm, effCount, explicitCount, preset)
	}

	// 8. Normal mode.
	return b.handleNormal(norm, effCount, explicitCount, preset)
}

func (b *Buffer) resolveEffectiveCount(argCount int) (eff int, explicit bool) {
	explicit = b.hasExplicitCnt || b.opCount > 0 || argCount > 1
	combined := combineCounts(b.opCount, b.bufCount)
	if argCount > 1 {
		combined = combineCounts(combined, argCount)
	}
	if combined <= 0 {
		if argCount == 1 {
			return 1, b.hasExplicitCnt || b.opCount > 0
		}
		return 1, false
	}
	return combined, explicit
}

func decodeSingleCharChord(norm string) (rune, bool) {
	if norm == "<Space>" {
		return ' ', true
	}
	if norm == "<Tab>" {
		return '\t', true
	}
	if len(norm) > 1 && strings.HasPrefix(norm, "<") && strings.HasSuffix(norm, ">") {
		return 0, false
	}
	r, sz := utf8.DecodeRuneInString(norm)
	if r == utf8.RuneError || sz != len(norm) {
		return 0, false
	}
	return r, true
}

func (b *Buffer) handleAwaitChar(norm string, argCount int, preset Preset) BufferResult {
	kind := b.awaitChar
	b.awaitChar = 0

	if norm == "<Esc>" || norm == "<C-[>" {
		b.clearPending()
		return BufferResult{Handled: true}
	}

	if kind == 'r' {
		var repRune rune
		var ok bool
		if norm == "<Enter>" {
			repRune, ok = '\n', true
		} else {
			repRune, ok = decodeSingleCharChord(norm)
		}
		if !ok || b.readOnly {
			b.clearPending()
			return BufferResult{Handled: !b.readOnly}
		}
		cnt := max(1, b.cmdCount)
		chords := append(b.cmdChords, norm)
		b.clearPending()
		return b.execReplaceChar(repRune, cnt, chords, preset)
	}

	// kind is 'f', 'F', 't', or 'T'
	targetRune, ok := decodeSingleCharChord(norm)
	if !ok {
		b.clearPending()
		return BufferResult{Handled: true}
	}
	cnt, _ := b.resolveEffectiveCount(argCount)
	if b.cmdCount > 0 && cnt == 1 {
		cnt = b.cmdCount
	}
	b.lastFind = findState{kind: kind, target: targetRune}

	mt := b.computeFindMotion(kind, targetRune, cnt, b.pendingOp != "")
	if b.pendingOp != "" {
		op := b.pendingOp
		chords := append(b.cmdChords, norm)
		b.clearPending()
		if !mt.valid {
			return BufferResult{Handled: true}
		}
		return b.applyOperatorToMotion(op, mt, chords, cnt, preset)
	}

	if b.visual != VisualNone && !b.replaying {
		b.visualChords = append(b.visualChords, norm)
	}
	b.clearPending()
	if mt.valid {
		b.moveCursorTo(mt.pos, true)
	}
	return BufferResult{Handled: true}
}

func (b *Buffer) handleGPrefix(norm string, effCount int, explicitCount bool, preset Preset) BufferResult {
	b.pendingMotion = ""
	switch norm {
	case "g":
		lineNo := 1
		if explicitCount {
			lineNo = effCount
		}
		target := b.lineJumpPos(lineNo)
		mt := motionTarget{pos: target, kind: motionLinewise, valid: true}
		if b.pendingOp != "" {
			op := b.pendingOp
			chords := append(b.cmdChords, "g")
			b.clearPending()
			return b.applyOperatorToMotion(op, mt, chords, effCount, preset)
		}
		if b.visual != VisualNone && !b.replaying {
			b.visualChords = append(b.visualChords, "g")
		}
		b.clearPending()
		b.moveCursorTo(target, true)
		return BufferResult{Handled: true}

	case "J":
		if b.readOnly || b.pendingOp != "" || b.visual != VisualNone {
			b.clearPending()
			return BufferResult{Handled: !b.readOnly}
		}
		chords := []string{"g", "J"}
		b.clearPending()
		return b.execJoinLines(effCount, false, chords, preset)

	default:
		b.clearPending()
		return BufferResult{Handled: false}
	}
}

func (b *Buffer) handleTextObjectSuffix(norm string, effCount int, preset Preset) BufferResult {
	around := b.pendingTextObj == 'a'
	b.pendingTextObj = 0

	start, end, ok := b.resolveTextObject(norm, around)
	if b.pendingOp != "" {
		op := b.pendingOp
		chords := append(b.cmdChords, norm)
		b.clearPending()
		if !ok {
			return BufferResult{Handled: true}
		}
		return b.applyOperatorRange(op, start, end, false, chords, effCount, preset)
	}

	// Visual mode text object expansion (works in readOnly too!).
	if b.visual != VisualNone {
		if !b.replaying {
			b.visualChords = append(b.visualChords, norm)
		}
		b.bufCount = 0
		b.hasExplicitCnt = false
		if !ok {
			return BufferResult{Handled: true}
		}
		b.visual = VisualChar
		b.anchor = start
		if end > start {
			b.cursor = prevRuneStart(b.text, end)
		} else {
			b.cursor = start
		}
		b.desiredCol = runeColInLine(b.text, b.cursor)
		return BufferResult{Handled: true}
	}

	b.clearPending()
	return BufferResult{}
}

func (b *Buffer) handleOperatorPending(norm string, effCount int, explicitCount bool, preset Preset) BufferResult {
	op := b.pendingOp

	// Double-tap linewise operators: dd, cc, yy.
	if norm == op {
		chords := append(b.cmdChords, norm)
		b.clearPending()
		return b.execLinewiseOperator(op, effCount, chords, preset)
	}

	// Text object prefixes 'i' and 'a'.
	if norm == "i" || norm == "a" {
		b.pendingTextObj = rune(norm[0])
		b.cmdChords = append(b.cmdChords, norm)
		return BufferResult{Handled: true}
	}

	// 'g' prefix inside operator-pending (e.g. dgg, ygg, cgg).
	if norm == "g" {
		b.pendingMotion = "g"
		b.cmdChords = append(b.cmdChords, "g")
		return BufferResult{Handled: true}
	}

	// Character search motions f/F/t/T inside operator-pending.
	if norm == "f" || norm == "F" || norm == "t" || norm == "T" {
		b.awaitChar = rune(norm[0])
		b.cmdChords = append(b.cmdChords, norm)
		b.cmdCount = effCount
		return BufferResult{Handled: true}
	}

	mt, recognized := b.resolveStandardMotion(norm, effCount, explicitCount, preset, op)
	chords := append(b.cmdChords, norm)
	b.clearPending()
	if !recognized {
		return BufferResult{Handled: true}
	}
	if !mt.valid {
		return BufferResult{Handled: true}
	}
	return b.applyOperatorToMotion(op, mt, chords, effCount, preset)
}

func (b *Buffer) handleVisual(norm string, effCount int, explicitCount bool, preset Preset) BufferResult {
	switch norm {
	case "v":
		if b.visual == VisualChar {
			b.CancelVisual()
		} else {
			b.visual = VisualChar
			if !b.replaying {
				b.visualChords = append(b.visualChords, "v")
			}
		}
		b.bufCount = 0
		b.hasExplicitCnt = false
		return BufferResult{Handled: true}

	case "V":
		if b.visual == VisualLine {
			b.CancelVisual()
		} else {
			b.visual = VisualLine
			if !b.replaying {
				b.visualChords = append(b.visualChords, "V")
			}
		}
		b.bufCount = 0
		b.hasExplicitCnt = false
		return BufferResult{Handled: true}

	case "o":
		b.anchor, b.cursor = b.cursor, b.anchor
		b.desiredCol = runeColInLine(b.text, b.cursor)
		if !b.replaying {
			b.visualChords = append(b.visualChords, "o")
		}
		b.bufCount = 0
		b.hasExplicitCnt = false
		return BufferResult{Handled: true}

	case "y", "Y":
		start, end, ok := b.VisualSelectionRange()
		linewise := b.visual == VisualLine || norm == "Y"
		if norm == "Y" && ok {
			lo, hi := b.anchor, b.cursor
			if lo > hi {
				lo, hi = hi, lo
			}
			start = lineStart(b.text, lo)
			end = lineEndWithNewline(b.text, hi)
		}
		b.CancelVisual()
		if !ok {
			return BufferResult{Handled: true}
		}
		yanked := b.text[start:end]
		if linewise && !strings.HasSuffix(yanked, "\n") {
			yanked += "\n"
		}
		b.setYank(yanked, linewise)
		b.cursor = clampNormalCursor(b.text, start)
		b.anchor = b.cursor
		b.desiredCol = runeColInLine(b.text, b.cursor)
		return BufferResult{Handled: true, Yanked: yanked}

	case "d", "x", "D", "X":
		if b.readOnly {
			b.bufCount = 0
			b.hasExplicitCnt = false
			return BufferResult{Handled: false, Changed: false}
		}
		start, end, ok := b.VisualSelectionRange()
		linewise := b.visual == VisualLine || norm == "D" || norm == "X"
		if (norm == "D" || norm == "X") && ok {
			lo, hi := b.anchor, b.cursor
			if lo > hi {
				lo, hi = hi, lo
			}
			start = lineStart(b.text, lo)
			end = lineEndWithNewline(b.text, hi)
		}
		chords := append(append([]string(nil), b.visualChords...), norm)
		b.CancelVisual()
		if !ok {
			return BufferResult{Handled: true}
		}
		return b.applyOperatorRange("d", start, end, linewise, chords, 1, preset)

	case "c", "s", "C", "S":
		if b.readOnly {
			b.bufCount = 0
			b.hasExplicitCnt = false
			return BufferResult{Handled: false, Changed: false}
		}
		start, end, ok := b.VisualSelectionRange()
		linewise := b.visual == VisualLine || norm == "C" || norm == "S"
		if (norm == "C" || norm == "S") && ok {
			lo, hi := b.anchor, b.cursor
			if lo > hi {
				lo, hi = hi, lo
			}
			start = lineStart(b.text, lo)
			end = lineEndWithNewline(b.text, hi)
		}
		chords := append(append([]string(nil), b.visualChords...), norm)
		b.CancelVisual()
		if !ok {
			return BufferResult{Handled: true}
		}
		return b.applyOperatorRange("c", start, end, linewise, chords, 1, preset)

	case "p", "P":
		if b.readOnly {
			b.bufCount = 0
			b.hasExplicitCnt = false
			return BufferResult{Handled: false, Changed: false}
		}
		return b.execVisualPaste(norm, preset)
	}

	// Text objects inside Visual mode: Note in Colemak-NEUI 'i' is right-motion in Visual,
	// while in QWERTY 'i' and 'a' are text-object prefixes (and 'a' is text-object in both).
	if norm == "a" || (norm == "i" && preset != PresetColemakNEUI) {
		b.pendingTextObj = rune(norm[0])
		if !b.replaying {
			b.visualChords = append(b.visualChords, norm)
		}
		return BufferResult{Handled: true}
	}

	if norm == "g" {
		b.pendingMotion = "g"
		if !b.replaying {
			b.visualChords = append(b.visualChords, "g")
		}
		return BufferResult{Handled: true}
	}

	if norm == "f" || norm == "F" || norm == "t" || norm == "T" {
		b.awaitChar = rune(norm[0])
		b.cmdCount = effCount
		if !b.replaying {
			b.visualChords = append(b.visualChords, norm)
		}
		return BufferResult{Handled: true}
	}

	mt, recognized := b.resolveStandardMotion(norm, effCount, explicitCount, preset, "")
	b.bufCount = 0
	b.hasExplicitCnt = false
	if !recognized {
		return BufferResult{Handled: false}
	}
	if !b.replaying {
		b.visualChords = append(b.visualChords, norm)
	}
	if mt.valid {
		b.moveCursorTo(mt.pos, norm != "j" && norm != "k" && !isFastVerticalMotion(norm, preset, true))
	}
	return BufferResult{Handled: true}
}

func (b *Buffer) handleNormal(norm string, effCount int, explicitCount bool, preset Preset) BufferResult {
	defer func() {
		if b.pendingOp == "" && b.pendingMotion == "" && b.awaitChar == 0 && b.pendingTextObj == 0 {
			b.bufCount = 0
			b.hasExplicitCnt = false
		}
	}()

	// Visual mode entry.
	if norm == "v" {
		b.visual = VisualChar
		b.anchor = b.cursor
		if !b.replaying {
			b.visualChords = []string{"v"}
		}
		return BufferResult{Handled: true}
	}
	if norm == "V" {
		b.visual = VisualLine
		b.anchor = b.cursor
		if !b.replaying {
			b.visualChords = []string{"V"}
		}
		return BufferResult{Handled: true}
	}

	// Insert-entry keys (considering preset!).
	if insertKind, isInsert := resolveInsertEntryChord(norm, preset); isInsert {
		if b.readOnly {
			return BufferResult{Handled: false, Changed: false}
		}
		before := b.text
		ok := b.ApplyInsertEntry(insertKind)
		return BufferResult{
			Handled:     ok,
			Changed:     b.text != before,
			EnterInsert: ok,
		}
	}

	// Operators: d, c, y.
	if norm == "y" {
		b.pendingOp = "y"
		if explicitCount {
			b.opCount = effCount
		} else {
			b.opCount = 0
		}
		b.bufCount = 0
		b.hasExplicitCnt = false
		b.cmdChords = []string{"y"}
		return BufferResult{Handled: true}
	}
	if norm == "Y" {
		return b.execLinewiseOperator("y", effCount, []string{"Y"}, preset)
	}
	if norm == "d" || norm == "c" {
		if b.readOnly {
			return BufferResult{Handled: false, Changed: false}
		}
		b.pendingOp = norm
		if explicitCount {
			b.opCount = effCount
		} else {
			b.opCount = 0
		}
		b.bufCount = 0
		b.hasExplicitCnt = false
		b.cmdChords = []string{norm}
		return BufferResult{Handled: true}
	}

	// 'g' prefix (gg, gJ).
	if norm == "g" {
		b.pendingMotion = "g"
		b.cmdChords = []string{"g"}
		return BufferResult{Handled: true}
	}

	// Find motions f/F/t/T.
	if norm == "f" || norm == "F" || norm == "t" || norm == "T" {
		b.awaitChar = rune(norm[0])
		b.cmdChords = []string{norm}
		b.cmdCount = effCount
		return BufferResult{Handled: true}
	}

	// Single-key Normal mutations (blocked when readOnly == true).
	switch norm {
	case "D":
		if b.readOnly {
			return BufferResult{Handled: false, Changed: false}
		}
		_, le := lineBounds(b.text, b.cursor)
		return b.applyOperatorRange("d", b.cursor, le, false, []string{"D"}, 1, preset)

	case "C":
		if b.readOnly {
			return BufferResult{Handled: false, Changed: false}
		}
		_, le := lineBounds(b.text, b.cursor)
		return b.applyOperatorRange("c", b.cursor, le, false, []string{"C"}, 1, preset)

	case "x", "<Delete>":
		if b.readOnly {
			return BufferResult{Handled: false, Changed: false}
		}
		return b.execDeleteCharsForward(effCount, false, []string{norm}, preset)

	case "X":
		if b.readOnly {
			return BufferResult{Handled: false, Changed: false}
		}
		return b.execDeleteCharsBackward(effCount, []string{"X"}, preset)

	case "s":
		if b.readOnly {
			return BufferResult{Handled: false, Changed: false}
		}
		return b.execDeleteCharsForward(effCount, true, []string{"s"}, preset)

	case "S":
		if b.readOnly {
			return BufferResult{Handled: false, Changed: false}
		}
		return b.execLinewiseOperator("c", effCount, []string{"S"}, preset)

	case "r":
		if b.readOnly {
			return BufferResult{Handled: false, Changed: false}
		}
		b.awaitChar = 'r'
		b.cmdChords = []string{"r"}
		b.cmdCount = effCount
		return BufferResult{Handled: true}

	case "J":
		if !b.readOnly {
			return b.execJoinLines(effCount, true, []string{"J"}, preset)
		}
		// In readOnly mode under QWERTY, fall through so J can act as fast-down motion if applicable.
		if preset != PresetQwertyHJKL {
			return BufferResult{Handled: false, Changed: false}
		}

	case "p", "P":
		if b.readOnly {
			return BufferResult{Handled: false, Changed: false}
		}
		return b.execPaste(norm == "P", effCount, []string{norm}, preset)

	case "u":
		if preset != PresetColemakNEUI {
			if b.readOnly {
				return BufferResult{Handled: false, Changed: false}
			}
			changed := b.Undo()
			return BufferResult{Handled: true, Changed: changed}
		}

	case "l":
		if preset == PresetColemakNEUI {
			if b.readOnly {
				return BufferResult{Handled: false, Changed: false}
			}
			changed := b.Undo()
			return BufferResult{Handled: true, Changed: changed}
		}

	case "<C-r>":
		if b.readOnly {
			return BufferResult{Handled: false, Changed: false}
		}
		changed := b.Redo()
		return BufferResult{Handled: true, Changed: changed}

	case ".":
		if b.readOnly {
			return BufferResult{Handled: false, Changed: false}
		}
		return b.execDotRepeat(effCount, explicitCount)
	}

	// Standard directional, word, line, repeat-find, and bracket motions.
	mt, recognized := b.resolveStandardMotion(norm, effCount, explicitCount, preset, "")
	if !recognized {
		return BufferResult{Handled: false}
	}
	if mt.valid {
		isVert := isVerticalMotionChord(norm, preset, b.readOnly)
		b.moveCursorTo(mt.pos, !isVert)
		if norm == "$" || (preset == PresetColemakNEUI && norm == "I") || norm == "<End>" {
			b.desiredCol = maxDesiredCol
		}
	}
	return BufferResult{Handled: true}
}

func resolveInsertEntryChord(norm string, preset Preset) (string, bool) {
	if preset == PresetColemakNEUI {
		switch norm {
		case "k":
			return "i", true
		case "K":
			return "I", true
		case "a", "A", "o", "O":
			return norm, true
		default:
			return "", false
		}
	}
	switch norm {
	case "i", "a", "I", "A", "o", "O":
		return norm, true
	default:
		return "", false
	}
}

func isFastVerticalMotion(norm string, preset Preset, allowJ bool) bool {
	if preset == PresetColemakNEUI {
		return norm == "E" || norm == "U"
	}
	if norm == "K" {
		return true
	}
	return allowJ && norm == "J"
}

func isVerticalMotionChord(norm string, preset Preset, allowQwertyJ bool) bool {
	if norm == "<Down>" || norm == "<Up>" {
		return true
	}
	if preset == PresetColemakNEUI {
		return norm == "e" || norm == "u" || norm == "E" || norm == "U"
	}
	return norm == "j" || norm == "k" || norm == "K" || (allowQwertyJ && norm == "J")
}

func (b *Buffer) resolveStandardMotion(norm string, count int, explicitCount bool, preset Preset, op string) (motionTarget, bool) {
	canonical := norm
	if preset == PresetColemakNEUI {
		switch norm {
		case "n":
			canonical = "h"
		case "e":
			canonical = "j"
		case "u":
			canonical = "k"
		case "i":
			canonical = "l"
		case "E":
			return b.verticalMotion(5 * max(1, count)), true
		case "U":
			return b.verticalMotion(-5 * max(1, count)), true
		case "N":
			canonical = "0"
		case "I":
			canonical = "$"
		case "j":
			canonical = "e"
		case "h", "k", "l":
			// Overridden in Colemak-NEUI (n/e/u/i/k/l).
			return motionTarget{}, false
		}
	} else {
		if norm == "K" {
			return b.verticalMotion(-5 * max(1, count)), true
		}
		if norm == "J" && (b.readOnly || b.visual != VisualNone || op != "") {
			return b.verticalMotion(5 * max(1, count)), true
		}
	}

	switch canonical {
	case "h", "<Left>":
		return b.horizMotion(-max(1, count)), true
	case "l", "<Right>":
		return b.horizMotion(max(1, count)), true
	case "j", "<Down>":
		return b.verticalMotion(max(1, count)), true
	case "k", "<Up>":
		return b.verticalMotion(-max(1, count)), true
	case "0", "<Home>":
		ls := lineStart(b.text, b.cursor)
		return motionTarget{pos: ls, kind: motionExclusive, valid: true}, true
	case "^":
		ls, le := lineBounds(b.text, b.cursor)
		pos := firstNonBlankInRange(b.text, ls, le)
		pos = clampNormalInLine(b.text, ls, le, pos)
		return motionTarget{pos: pos, kind: motionExclusive, valid: true}, true
	case "$", "<End>":
		ls, le := lineBounds(b.text, b.cursor)
		if op != "" {
			// Operator + $ deletes/changes/yanks through end of line content.
			if le > ls {
				return motionTarget{pos: prevRuneStart(b.text, le), kind: motionInclusive, valid: true}, true
			}
			return motionTarget{pos: ls, kind: motionExclusive, valid: true}, true
		}
		pos := clampNormalInLine(b.text, ls, le, le)
		return motionTarget{pos: pos, kind: motionInclusive, valid: true}, true
	case "G":
		if explicitCount {
			return motionTarget{pos: b.lineJumpPos(count), kind: motionLinewise, valid: true}, true
		}
		return motionTarget{pos: b.lastLinePos(), kind: motionLinewise, valid: true}, true
	case "w":
		return b.wordForwardMotion(max(1, count), false, op), true
	case "W":
		return b.wordForwardMotion(max(1, count), true, op), true
	case "b":
		return b.wordBackwardMotion(max(1, count), false), true
	case "B":
		return b.wordBackwardMotion(max(1, count), true), true
	case "e":
		return b.wordEndMotion(max(1, count), false), true
	case "E":
		return b.wordEndMotion(max(1, count), true), true
	case ";":
		if b.lastFind.kind == 0 {
			return motionTarget{}, true
		}
		return b.computeFindMotion(b.lastFind.kind, b.lastFind.target, max(1, count), op != ""), true
	case ",":
		if b.lastFind.kind == 0 {
			return motionTarget{}, true
		}
		return b.computeFindMotion(invertFindKind(b.lastFind.kind), b.lastFind.target, max(1, count), op != ""), true
	case "%":
		pos, ok := b.matchBracketMotion()
		return motionTarget{pos: pos, kind: motionInclusive, valid: ok}, true
	default:
		return motionTarget{}, false
	}
}

func invertFindKind(k rune) rune {
	switch k {
	case 'f':
		return 'F'
	case 'F':
		return 'f'
	case 't':
		return 'T'
	case 'T':
		return 't'
	default:
		return k
	}
}

func (b *Buffer) moveCursorTo(pos int, updateDesiredCol bool) {
	b.cursor = clampNormalCursor(b.text, pos)
	if b.visual == VisualNone {
		b.anchor = b.cursor
	}
	if updateDesiredCol {
		b.desiredCol = runeColInLine(b.text, b.cursor)
	}
}

func (b *Buffer) horizMotion(delta int) motionTarget {
	ls, le := lineBounds(b.text, b.cursor)
	pos := b.cursor
	if delta < 0 {
		for step := 0; step < -delta && pos > ls; step++ {
			pos = prevRuneStart(b.text, pos)
		}
	} else if delta > 0 {
		limit := le
		if b.pendingOp == "" && le > ls {
			limit = prevRuneStart(b.text, le)
		}
		for step := 0; step < delta && pos < limit; step++ {
			pos = nextRuneEnd(b.text, pos)
		}
	}
	return motionTarget{pos: pos, kind: motionExclusive, valid: true}
}

func (b *Buffer) verticalMotion(lineDelta int) motionTarget {
	lines := splitLineRanges(b.text)
	if len(lines) == 0 {
		return motionTarget{pos: 0, kind: motionLinewise, valid: true}
	}
	curIdx := lineIndexAt(lines, b.cursor)
	targetIdx := curIdx + lineDelta
	if targetIdx < 0 {
		targetIdx = 0
	} else if targetIdx >= len(lines) {
		targetIdx = len(lines) - 1
	}
	tl := lines[targetIdx]
	pos := byteAtRuneColInNormalLine(b.text, tl.start, tl.end, b.desiredCol)
	return motionTarget{pos: pos, kind: motionLinewise, valid: true}
}

func (b *Buffer) lineJumpPos(oneBasedLine int) int {
	lines := splitLineRanges(b.text)
	if len(lines) == 0 {
		return 0
	}
	idx := oneBasedLine - 1
	if idx < 0 {
		idx = 0
	} else if idx >= len(lines) {
		idx = len(lines) - 1
	}
	tl := lines[idx]
	pos := firstNonBlankInRange(b.text, tl.start, tl.end)
	return clampNormalInLine(b.text, tl.start, tl.end, pos)
}

func (b *Buffer) lastLinePos() int {
	lines := splitLineRanges(b.text)
	if len(lines) == 0 {
		return 0
	}
	tl := lines[len(lines)-1]
	pos := firstNonBlankInRange(b.text, tl.start, tl.end)
	return clampNormalInLine(b.text, tl.start, tl.end, pos)
}

func (b *Buffer) wordForwardMotion(count int, bigWord bool, op string) motionTarget {
	if len(b.text) == 0 {
		return motionTarget{pos: 0, kind: motionExclusive, valid: true}
	}
	// Classic Vim: 'cw' / 'cW' on a non-whitespace rune changes to end-of-word without eating trailing spaces.
	if op == "c" && b.cursor < len(b.text) {
		r, _ := utf8.DecodeRuneInString(b.text[b.cursor:])
		if !unicode.IsSpace(r) {
			return b.wordEndMotion(count, bigWord)
		}
	}

	pos := b.cursor
	for step := 0; step < count && pos < len(b.text); step++ {
		r, sz := utf8.DecodeRuneInString(b.text[pos:])
		cls := wordCharClass(r, bigWord)
		if cls != 0 {
			pos += sz
			for pos < len(b.text) {
				nr, nsz := utf8.DecodeRuneInString(b.text[pos:])
				if wordCharClass(nr, bigWord) != cls {
					break
				}
				pos += nsz
			}
		}
		if op != "" && step == count-1 {
			// With an operator (e.g. dw), skip horizontal whitespace on the current line only.
			for pos < len(b.text) {
				nr, nsz := utf8.DecodeRuneInString(b.text[pos:])
				if nr != ' ' && nr != '\t' {
					break
				}
				pos += nsz
			}
		} else {
			for pos < len(b.text) {
				nr, nsz := utf8.DecodeRuneInString(b.text[pos:])
				if !unicode.IsSpace(nr) {
					break
				}
				pos += nsz
			}
		}
	}
	if op == "" {
		pos = clampNormalCursor(b.text, pos)
	}
	return motionTarget{pos: pos, kind: motionExclusive, valid: true}
}

func (b *Buffer) wordBackwardMotion(count int, bigWord bool) motionTarget {
	pos := b.cursor
	for step := 0; step < count && pos > 0; step++ {
		pos = prevRuneStart(b.text, pos)
		for pos > 0 {
			r, _ := utf8.DecodeRuneInString(b.text[pos:])
			if !unicode.IsSpace(r) {
				break
			}
			pos = prevRuneStart(b.text, pos)
		}
		r, _ := utf8.DecodeRuneInString(b.text[pos:])
		cls := wordCharClass(r, bigWord)
		if cls != 0 {
			for pos > 0 {
				prev := prevRuneStart(b.text, pos)
				pr, _ := utf8.DecodeRuneInString(b.text[prev:])
				if wordCharClass(pr, bigWord) != cls {
					break
				}
				pos = prev
			}
		}
	}
	return motionTarget{pos: pos, kind: motionExclusive, valid: true}
}

func (b *Buffer) wordEndMotion(count int, bigWord bool) motionTarget {
	if len(b.text) == 0 {
		return motionTarget{pos: 0, kind: motionInclusive, valid: true}
	}
	pos := b.cursor
	for step := 0; step < count; step++ {
		if pos < len(b.text) {
			next := nextRuneEnd(b.text, pos)
			if next >= len(b.text) {
				pos = clampNormalCursor(b.text, len(b.text))
				break
			}
			pos = next
		}
		for pos < len(b.text) {
			r, sz := utf8.DecodeRuneInString(b.text[pos:])
			if !unicode.IsSpace(r) {
				break
			}
			if pos+sz >= len(b.text) {
				break
			}
			pos += sz
		}
		if pos < len(b.text) {
			r, _ := utf8.DecodeRuneInString(b.text[pos:])
			cls := wordCharClass(r, bigWord)
			if cls != 0 {
				for {
					next := nextRuneEnd(b.text, pos)
					if next >= len(b.text) {
						break
					}
					nr, _ := utf8.DecodeRuneInString(b.text[next:])
					if wordCharClass(nr, bigWord) != cls {
						break
					}
					pos = next
				}
			}
		}
	}
	return motionTarget{pos: pos, kind: motionInclusive, valid: true}
}

func (b *Buffer) computeFindMotion(kind rune, target rune, count int, forOp bool) motionTarget {
	ls, le := lineBounds(b.text, b.cursor)
	if ls == le {
		return motionTarget{valid: false}
	}

	switch kind {
	case 'f', 't':
		pos := nextRuneEnd(b.text, b.cursor)
		foundPos := -1
		rem := max(1, count)
		for pos < le {
			r, sz := utf8.DecodeRuneInString(b.text[pos:])
			if r == target {
				rem--
				if rem == 0 {
					foundPos = pos
					break
				}
			}
			pos += sz
		}
		if foundPos < 0 {
			return motionTarget{valid: false}
		}
		if kind == 't' {
			before := prevRuneStart(b.text, foundPos)
			if !forOp && before == b.cursor {
				return motionTarget{pos: b.cursor, kind: motionInclusive, valid: true}
			}
			return motionTarget{pos: before, kind: motionInclusive, valid: true}
		}
		return motionTarget{pos: foundPos, kind: motionInclusive, valid: true}

	case 'F', 'T':
		pos := b.cursor
		foundPos := -1
		rem := max(1, count)
		for pos > ls {
			pos = prevRuneStart(b.text, pos)
			r, _ := utf8.DecodeRuneInString(b.text[pos:])
			if r == target {
				rem--
				if rem == 0 {
					foundPos = pos
					break
				}
			}
		}
		if foundPos < 0 {
			return motionTarget{valid: false}
		}
		if kind == 'T' {
			after := nextRuneEnd(b.text, foundPos)
			return motionTarget{pos: after, kind: motionExclusive, valid: true}
		}
		return motionTarget{pos: foundPos, kind: motionExclusive, valid: true}
	}
	return motionTarget{valid: false}
}

func (b *Buffer) matchBracketMotion() (int, bool) {
	if len(b.text) == 0 {
		return 0, false
	}
	_, le := lineBounds(b.text, b.cursor)
	bracketPos := -1
	var br rune
	for p := b.cursor; p < le; {
		r, sz := utf8.DecodeRuneInString(b.text[p:])
		if isBracketRune(r) {
			bracketPos = p
			br = r
			break
		}
		p += sz
	}
	if bracketPos < 0 {
		return 0, false
	}

	switch br {
	case '(', '[', '{':
		closeBr := matchingBracket(br)
		depth := 1
		for p := bracketPos + 1; p < len(b.text); {
			r, sz := utf8.DecodeRuneInString(b.text[p:])
			if r == br {
				depth++
			} else if r == closeBr {
				depth--
				if depth == 0 {
					return p, true
				}
			}
			p += sz
		}
	case ')', ']', '}':
		openBr := matchingBracket(br)
		depth := 1
		for p := bracketPos; p > 0; {
			p = prevRuneStart(b.text, p)
			r, _ := utf8.DecodeRuneInString(b.text[p:])
			if r == br {
				depth++
			} else if r == openBr {
				depth--
				if depth == 0 {
					return p, true
				}
			}
		}
	}
	return 0, false
}

func isBracketRune(r rune) bool {
	switch r {
	case '(', ')', '[', ']', '{', '}':
		return true
	default:
		return false
	}
}

func matchingBracket(r rune) rune {
	switch r {
	case '(':
		return ')'
	case ')':
		return '('
	case '[':
		return ']'
	case ']':
		return '['
	case '{':
		return '}'
	case '}':
		return '{'
	default:
		return 0
	}
}

func (b *Buffer) resolveTextObject(obj string, around bool) (start, end int, ok bool) {
	switch obj {
	case "w":
		return b.wordTextObject(false, around)
	case "W":
		return b.wordTextObject(true, around)
	case "\"", "'", "`":
		return b.quoteTextObject(rune(obj[0]), around)
	case "(", ")", "b":
		return b.pairTextObject('(', ')', around)
	case "[", "]":
		return b.pairTextObject('[', ']', around)
	case "{", "}", "B":
		return b.pairTextObject('{', '}', around)
	default:
		return 0, 0, false
	}
}

func (b *Buffer) wordTextObject(bigWord bool, around bool) (int, int, bool) {
	ls, le := lineBounds(b.text, b.cursor)
	if ls == le || b.cursor >= le {
		return ls, le, ls < le || len(b.text) > 0
	}
	r, _ := utf8.DecodeRuneInString(b.text[b.cursor:])
	cls := wordCharClass(r, bigWord)

	start := b.cursor
	for start > ls {
		prev := prevRuneStart(b.text, start)
		pr, _ := utf8.DecodeRuneInString(b.text[prev:])
		if wordCharClass(pr, bigWord) != cls {
			break
		}
		start = prev
	}
	end := nextRuneEnd(b.text, b.cursor)
	for end < le {
		nr, nsz := utf8.DecodeRuneInString(b.text[end:])
		if wordCharClass(nr, bigWord) != cls {
			break
		}
		end += nsz
	}

	if !around {
		return start, end, true
	}

	if cls != 0 {
		if end < le {
			wsEnd := end
			for wsEnd < le && (b.text[wsEnd] == ' ' || b.text[wsEnd] == '\t') {
				wsEnd++
			}
			if wsEnd > end {
				return start, wsEnd, true
			}
		}
		wsStart := start
		for wsStart > ls && (b.text[wsStart-1] == ' ' || b.text[wsStart-1] == '\t') {
			wsStart--
		}
		return wsStart, end, true
	}

	// Cursor started on whitespace: 'aw' includes the following word on the line (or preceding word).
	if end < le {
		nr, nsz := utf8.DecodeRuneInString(b.text[end:])
		ncls := wordCharClass(nr, bigWord)
		wEnd := end + nsz
		for wEnd < le {
			rr, rsz := utf8.DecodeRuneInString(b.text[wEnd:])
			if wordCharClass(rr, bigWord) != ncls {
				break
			}
			wEnd += rsz
		}
		return start, wEnd, true
	}
	return start, end, true
}

func (b *Buffer) quoteTextObject(q rune, around bool) (int, int, bool) {
	ls, le := lineBounds(b.text, b.cursor)
	if ls == le {
		return 0, 0, false
	}
	var quotes []int
	escaped := false
	for p := ls; p < le; {
		r, sz := utf8.DecodeRuneInString(b.text[p:])
		if escaped {
			escaped = false
			p += sz
			continue
		}
		if r == '\\' {
			escaped = true
			p += sz
			continue
		}
		if r == q {
			quotes = append(quotes, p)
		}
		p += sz
	}
	if len(quotes) < 2 {
		return 0, 0, false
	}

	openIdx, closeIdx := -1, -1
	for i := 0; i+1 < len(quotes); i += 2 {
		if b.cursor >= quotes[i] && b.cursor <= quotes[i+1] {
			openIdx, closeIdx = quotes[i], quotes[i+1]
			break
		}
	}
	if openIdx < 0 {
		for i := 0; i+1 < len(quotes); i += 2 {
			if quotes[i] > b.cursor {
				openIdx, closeIdx = quotes[i], quotes[i+1]
				break
			}
		}
	}
	if openIdx < 0 {
		return 0, 0, false
	}

	qLen := utf8.RuneLen(q)
	if around {
		return openIdx, closeIdx + qLen, true
	}
	return openIdx + qLen, closeIdx, true
}

func (b *Buffer) pairTextObject(openCh, closeCh rune, around bool) (int, int, bool) {
	if len(b.text) == 0 {
		return 0, 0, false
	}
	cur := clampRuneBoundary(b.text, b.cursor)

	findMatchingForward := func(openPos int) (int, bool) {
		depth := 1
		for p := openPos + utf8.RuneLen(openCh); p < len(b.text); {
			r, sz := utf8.DecodeRuneInString(b.text[p:])
			if r == openCh {
				depth++
			} else if r == closeCh {
				depth--
				if depth == 0 {
					return p, true
				}
			}
			p += sz
		}
		return 0, false
	}

	findMatchingBackward := func(closePos int) (int, bool) {
		depth := 1
		for p := closePos; p > 0; {
			p = prevRuneStart(b.text, p)
			r, _ := utf8.DecodeRuneInString(b.text[p:])
			if r == closeCh {
				depth++
			} else if r == openCh {
				depth--
				if depth == 0 {
					return p, true
				}
			}
		}
		return 0, false
	}

	openIdx, closeIdx := -1, -1
	if cur < len(b.text) {
		r, _ := utf8.DecodeRuneInString(b.text[cur:])
		if r == openCh {
			if c, ok := findMatchingForward(cur); ok {
				openIdx, closeIdx = cur, c
			}
		} else if r == closeCh {
			if o, ok := findMatchingBackward(cur); ok {
				openIdx, closeIdx = o, cur
			}
		}
	}

	if openIdx < 0 {
		// Scan backward from cur to find innermost enclosing openCh.
		depth := 0
		for p := cur; p > 0; {
			p = prevRuneStart(b.text, p)
			r, _ := utf8.DecodeRuneInString(b.text[p:])
			if r == closeCh {
				depth++
			} else if r == openCh {
				if depth == 0 {
					if c, ok := findMatchingForward(p); ok && c >= cur {
						openIdx, closeIdx = p, c
						break
					}
				} else {
					depth--
				}
			}
		}
	}

	if openIdx < 0 {
		// Look ahead on the current line just like Vim!
		_, le := lineBounds(b.text, cur)
		for p := cur; p < le; {
			r, sz := utf8.DecodeRuneInString(b.text[p:])
			if r == openCh {
				if c, ok := findMatchingForward(p); ok {
					openIdx, closeIdx = p, c
				}
				break
			}
			p += sz
		}
	}

	if openIdx < 0 {
		return 0, 0, false
	}
	if around {
		return openIdx, closeIdx + utf8.RuneLen(closeCh), true
	}
	return openIdx + utf8.RuneLen(openCh), closeIdx, true
}

func (b *Buffer) applyOperatorToMotion(op string, mt motionTarget, chords []string, count int, preset Preset) BufferResult {
	if mt.kind == motionLinewise {
		lo, hi := b.cursor, mt.pos
		if lo > hi {
			lo, hi = hi, lo
		}
		start := lineStart(b.text, lo)
		end := lineEndWithNewline(b.text, hi)
		return b.applyOperatorRange(op, start, end, true, chords, count, preset)
	}

	start, end := b.cursor, mt.pos
	if start <= end {
		if mt.kind == motionInclusive && end < len(b.text) {
			end = nextRuneEnd(b.text, end)
		}
	} else {
		start, end = end, start
		if mt.kind == motionInclusive && end < len(b.text) {
			// Backward inclusive motion (uncommon, e.g. F is exclusive, % backward is inclusive!)
			end = nextRuneEnd(b.text, end)
		}
	}
	return b.applyOperatorRange(op, start, end, false, chords, count, preset)
}

func (b *Buffer) execLinewiseOperator(op string, count int, chords []string, preset Preset) BufferResult {
	lines := splitLineRanges(b.text)
	if len(lines) == 0 {
		if op == "c" && !b.readOnly {
			b.pushUndo()
			b.inInsertTx = true
			b.commitRepeat(chords, count, preset, true)
			return BufferResult{Handled: true, EnterInsert: true}
		}
		return BufferResult{Handled: true}
	}
	curIdx := lineIndexAt(lines, b.cursor)
	lastIdx := curIdx + max(1, count) - 1
	if lastIdx >= len(lines) {
		lastIdx = len(lines) - 1
	}
	start := lines[curIdx].start
	end := lineEndWithNewline(b.text, lines[lastIdx].start)
	return b.applyOperatorRange(op, start, end, true, chords, count, preset)
}

func (b *Buffer) applyOperatorRange(op string, start, end int, linewise bool, chords []string, count int, preset Preset) BufferResult {
	start = clampRuneBoundary(b.text, start)
	end = clampRuneBoundary(b.text, end)
	if start > end {
		start, end = end, start
	}

	switch op {
	case "y":
		yanked := b.text[start:end]
		if linewise && !strings.HasSuffix(yanked, "\n") {
			yanked += "\n"
		}
		b.setYank(yanked, linewise)
		return BufferResult{Handled: true, Yanked: yanked}

	case "d":
		if b.readOnly {
			return BufferResult{Handled: false, Changed: false}
		}
		if len(b.text) == 0 || (start == end && !linewise) {
			return BufferResult{Handled: true, Changed: false}
		}
		yanked := b.text[start:end]
		if linewise && !strings.HasSuffix(yanked, "\n") {
			yanked += "\n"
		}

		delStart, delEnd := start, end
		deletedFinalLine := false
		if linewise && delEnd == len(b.text) && delStart > 0 && b.text[delStart-1] == '\n' {
			delStart--
			deletedFinalLine = true
		}

		b.pushUndo()
		b.text = b.text[:delStart] + b.text[delEnd:]
		b.setYank(yanked, linewise)

		if linewise {
			var targetPos int
			if deletedFinalLine {
				ls := lineStart(b.text, delStart)
				le := lineEnd(b.text, ls)
				targetPos = firstNonBlankInRange(b.text, ls, le)
			} else {
				ls := lineStart(b.text, min(delStart, len(b.text)))
				le := lineEnd(b.text, ls)
				targetPos = firstNonBlankInRange(b.text, ls, le)
			}
			b.cursor = clampNormalCursor(b.text, targetPos)
		} else {
			b.cursor = clampNormalCursor(b.text, delStart)
		}
		b.anchor = b.cursor
		b.desiredCol = runeColInLine(b.text, b.cursor)
		b.commitRepeat(chords, count, preset, false)
		return BufferResult{Handled: true, Changed: true, Yanked: yanked}

	case "c":
		if b.readOnly {
			return BufferResult{Handled: false, Changed: false}
		}
		yanked := b.text[start:end]
		if linewise && !strings.HasSuffix(yanked, "\n") {
			yanked += "\n"
		}

		b.pushUndo()
		b.inInsertTx = true

		if linewise {
			// Preserve the line slot itself (strip content before trailing '\n' if present).
			contentEnd := end
			if contentEnd > start && b.text[contentEnd-1] == '\n' {
				contentEnd--
			}
			changed := contentEnd != start
			b.text = b.text[:start] + b.text[contentEnd:]
			b.cursor = start
			b.anchor = b.cursor
			b.desiredCol = 0
			b.setYank(yanked, true)
			b.commitRepeat(chords, count, preset, true)
			return BufferResult{Handled: true, Changed: changed, EnterInsert: true, Yanked: yanked}
		}

		changed := end != start
		b.text = b.text[:start] + b.text[end:]
		b.cursor = start
		b.anchor = b.cursor
		b.desiredCol = runeColInLine(b.text, b.cursor)
		if yanked != "" {
			b.setYank(yanked, false)
		}
		b.commitRepeat(chords, count, preset, true)
		return BufferResult{Handled: true, Changed: changed, EnterInsert: true, Yanked: yanked}
	}

	return BufferResult{}
}

func (b *Buffer) execDeleteCharsForward(count int, enterInsert bool, chords []string, preset Preset) BufferResult {
	_, le := lineBounds(b.text, b.cursor)
	if b.cursor >= le {
		if enterInsert {
			b.pushUndo()
			b.inInsertTx = true
			b.commitRepeat(chords, count, preset, true)
			return BufferResult{Handled: true, EnterInsert: true}
		}
		return BufferResult{Handled: true, Changed: false}
	}
	end := b.cursor
	for i := 0; i < max(1, count) && end < le; i++ {
		end = nextRuneEnd(b.text, end)
	}
	if enterInsert {
		return b.applyOperatorRange("c", b.cursor, end, false, chords, count, preset)
	}
	return b.applyOperatorRange("d", b.cursor, end, false, chords, count, preset)
}

func (b *Buffer) execDeleteCharsBackward(count int, chords []string, preset Preset) BufferResult {
	ls, _ := lineBounds(b.text, b.cursor)
	if b.cursor <= ls {
		return BufferResult{Handled: true, Changed: false}
	}
	start := b.cursor
	for i := 0; i < max(1, count) && start > ls; i++ {
		start = prevRuneStart(b.text, start)
	}
	return b.applyOperatorRange("d", start, b.cursor, false, chords, count, preset)
}

func (b *Buffer) execReplaceChar(rep rune, count int, chords []string, preset Preset) BufferResult {
	_, le := lineBounds(b.text, b.cursor)
	cnt := max(1, count)
	end := b.cursor
	for i := 0; i < cnt; i++ {
		if end >= le {
			// Vim aborts [count]r<c> when fewer than count runes remain on the line.
			return BufferResult{Handled: true, Changed: false}
		}
		end = nextRuneEnd(b.text, end)
	}

	b.pushUndo()
	replacement := strings.Repeat(string(rep), cnt)
	b.text = b.text[:b.cursor] + replacement + b.text[end:]
	if rep == '\n' {
		b.cursor = b.cursor + len(replacement)
	} else {
		b.cursor = b.cursor + len(replacement) - utf8.RuneLen(rep)
	}
	b.cursor = clampNormalCursor(b.text, b.cursor)
	b.anchor = b.cursor
	b.desiredCol = runeColInLine(b.text, b.cursor)
	b.commitRepeat(chords, cnt, preset, false)
	return BufferResult{Handled: true, Changed: true}
}

func (b *Buffer) execJoinLines(count int, withSpace bool, chords []string, preset Preset) BufferResult {
	joins := max(1, count)
	if joins > 1 {
		joins--
	}
	_, le := lineBounds(b.text, b.cursor)
	if le >= len(b.text) {
		return BufferResult{Handled: true, Changed: false}
	}

	b.pushUndo()
	joinCursor := b.cursor
	changed := false

	for step := 0; step < joins; step++ {
		ls, curLE := lineBounds(b.text, b.cursor)
		if curLE >= len(b.text) {
			break
		}
		nextStart := curLE + 1
		nextLE := lineEnd(b.text, nextStart)
		trimmedNext := nextStart
		if withSpace {
			for trimmedNext < nextLE && (b.text[trimmedNext] == ' ' || b.text[trimmedNext] == '\t') {
				trimmedNext++
			}
		}
		sep := ""
		if withSpace && curLE > ls && trimmedNext < nextLE {
			lastR, _ := utf8.DecodeLastRuneInString(b.text[ls:curLE])
			firstNextR, _ := utf8.DecodeRuneInString(b.text[trimmedNext:nextLE])
			if !unicode.IsSpace(lastR) && firstNextR != ')' {
				sep = " "
			}
		}
		joinCursor = curLE
		b.text = b.text[:curLE] + sep + b.text[trimmedNext:]
		b.cursor = clampNormalCursor(b.text, joinCursor)
		changed = true
	}

	b.anchor = b.cursor
	b.desiredCol = runeColInLine(b.text, b.cursor)
	if changed {
		b.commitRepeat(chords, count, preset, false)
	}
	return BufferResult{Handled: true, Changed: changed}
}

func (b *Buffer) execPaste(before bool, count int, chords []string, preset Preset) BufferResult {
	payload, linewise := b.readPastePayload()
	if payload == "" {
		return BufferResult{Handled: true, Changed: false}
	}
	cnt := max(1, count)
	b.pushUndo()

	if linewise {
		clean := strings.TrimSuffix(payload, "\n")
		block := clean
		for i := 1; i < cnt; i++ {
			block += "\n" + clean
		}
		if len(b.text) == 0 {
			b.text = block
			b.cursor = clampNormalCursor(b.text, firstNonBlankInRange(b.text, 0, lineEnd(b.text, 0)))
		} else if before {
			ls := lineStart(b.text, b.cursor)
			b.text = b.text[:ls] + block + "\n" + b.text[ls:]
			b.cursor = clampNormalCursor(b.text, firstNonBlankInRange(b.text, ls, lineEnd(b.text, ls)))
		} else {
			le := lineEnd(b.text, b.cursor)
			if le < len(b.text) && b.text[le] == '\n' {
				insPos := le + 1
				b.text = b.text[:insPos] + block + "\n" + b.text[insPos:]
				b.cursor = clampNormalCursor(b.text, firstNonBlankInRange(b.text, insPos, lineEnd(b.text, insPos)))
			} else {
				insPos := le + 1
				b.text = b.text[:le] + "\n" + block
				b.cursor = clampNormalCursor(b.text, firstNonBlankInRange(b.text, insPos, lineEnd(b.text, insPos)))
			}
		}
		b.anchor = b.cursor
		b.desiredCol = runeColInLine(b.text, b.cursor)
		b.commitRepeat(chords, cnt, preset, false)
		return BufferResult{Handled: true, Changed: true}
	}

	repeated := strings.Repeat(payload, cnt)
	ls, le := lineBounds(b.text, b.cursor)
	insPos := b.cursor
	if !before && le > ls && b.cursor < le {
		insPos = nextRuneEnd(b.text, b.cursor)
	}
	b.text = b.text[:insPos] + repeated + b.text[insPos:]
	endPos := insPos + len(repeated)
	if endPos > insPos {
		b.cursor = clampNormalCursor(b.text, prevRuneStart(b.text, endPos))
	} else {
		b.cursor = clampNormalCursor(b.text, insPos)
	}
	b.anchor = b.cursor
	b.desiredCol = runeColInLine(b.text, b.cursor)
	b.commitRepeat(chords, cnt, preset, false)
	return BufferResult{Handled: true, Changed: true}
}

func (b *Buffer) execVisualPaste(norm string, preset Preset) BufferResult {
	payload, _ := b.readPastePayload()
	start, end, ok := b.VisualSelectionRange()
	wasLine := b.visual == VisualLine
	chords := append(append([]string(nil), b.visualChords...), norm)
	b.CancelVisual()
	if !ok || payload == "" {
		return BufferResult{Handled: true, Changed: false}
	}

	replaced := b.text[start:end]
	b.pushUndo()

	ins := payload
	if wasLine {
		hasTrailingNL := end > start && b.text[end-1] == '\n'
		clean := strings.TrimSuffix(payload, "\n")
		if hasTrailingNL {
			ins = clean + "\n"
		} else {
			ins = clean
		}
	} else {
		ins = strings.TrimSuffix(payload, "\n")
	}

	b.text = b.text[:start] + ins + b.text[end:]
	b.setYank(replaced, wasLine)
	if len(ins) > 0 && !wasLine {
		b.cursor = clampNormalCursor(b.text, prevRuneStart(b.text, start+len(ins)))
	} else {
		b.cursor = clampNormalCursor(b.text, start)
	}
	b.anchor = b.cursor
	b.desiredCol = runeColInLine(b.text, b.cursor)
	b.commitRepeat(chords, 1, preset, false)
	return BufferResult{Handled: true, Changed: true}
}

func (b *Buffer) execDotRepeat(count int, explicitCount bool) BufferResult {
	if b.lastRepeat == nil {
		return BufferResult{Handled: true, Changed: false}
	}
	rep := cloneRepeatSpec(b.lastRepeat)
	if explicitCount && count > 0 {
		rep.count = count
	}

	beforeText := b.text
	b.pushUndo()
	b.replaying = true
	defer func() {
		b.replaying = false
		b.lastRepeat = rep
	}()

	if rep.insertEntry != "" {
		cnt := max(1, rep.count)
		for i := 0; i < cnt; i++ {
			if b.ApplyInsertEntry(rep.insertEntry) {
				b.replayInsertOps(rep.insertOps)
				b.ExitInsert()
			}
		}
	} else if len(rep.chords) > 0 {
		var lastRes BufferResult
		for idx, ch := range rep.chords {
			argCnt := 0
			if idx == 0 {
				argCnt = max(1, rep.count)
			}
			lastRes = b.HandleKey(ch, argCnt, rep.preset)
		}
		if lastRes.EnterInsert {
			b.replayInsertOps(rep.insertOps)
			b.ExitInsert()
		}
	}

	if b.text == beforeText && len(b.undoStack) > 0 {
		b.undoStack = b.undoStack[:len(b.undoStack)-1]
		return BufferResult{Handled: true, Changed: false}
	}
	return BufferResult{Handled: true, Changed: b.text != beforeText}
}

func (b *Buffer) replayInsertOps(ops []insertOp) {
	for _, op := range ops {
		switch op.kind {
		case insOpText:
			b.InsertText(op.text)
		case insOpBackspace:
			b.Backspace()
		case insOpDeleteFwd:
			b.DeleteForward()
		case insOpDeleteWordBack:
			b.DeleteWordBack()
		case insOpDeleteLineStart:
			b.DeleteToLineStart()
		}
	}
}

// --- UTF-8 & Line Geometry Helpers ---

type lineRange struct {
	start int
	end   int // index of '\n' or len(s)
}

func splitLineRanges(s string) []lineRange {
	if len(s) == 0 {
		return nil
	}
	var out []lineRange
	lineStartIdx := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			out = append(out, lineRange{start: lineStartIdx, end: i})
			lineStartIdx = i + 1
		}
	}
	out = append(out, lineRange{start: lineStartIdx, end: len(s)})
	return out
}

func lineIndexAt(lines []lineRange, pos int) int {
	for i, lr := range lines {
		if pos >= lr.start && pos <= lr.end {
			return i
		}
	}
	if len(lines) > 0 {
		return len(lines) - 1
	}
	return 0
}

func clampRuneBoundary(s string, pos int) int {
	if pos <= 0 {
		return 0
	}
	if pos >= len(s) {
		return len(s)
	}
	for pos > 0 && !utf8.RuneStart(s[pos]) {
		pos--
	}
	return pos
}

func lineStart(s string, pos int) int {
	pos = clampRuneBoundary(s, pos)
	idx := strings.LastIndexByte(s[:pos], '\n')
	if idx < 0 {
		return 0
	}
	return idx + 1
}

func lineEnd(s string, pos int) int {
	pos = clampRuneBoundary(s, pos)
	idx := strings.IndexByte(s[pos:], '\n')
	if idx < 0 {
		return len(s)
	}
	return pos + idx
}

func lineBounds(s string, pos int) (int, int) {
	return lineStart(s, pos), lineEnd(s, pos)
}

func lineEndWithNewline(s string, pos int) int {
	le := lineEnd(s, pos)
	if le < len(s) && s[le] == '\n' {
		return le + 1
	}
	return le
}

func prevRuneStart(s string, pos int) int {
	if pos <= 0 {
		return 0
	}
	if pos > len(s) {
		pos = len(s)
	}
	_, sz := utf8.DecodeLastRuneInString(s[:pos])
	if sz <= 0 {
		return pos - 1
	}
	return pos - sz
}

func nextRuneEnd(s string, pos int) int {
	if pos < 0 {
		return 0
	}
	if pos >= len(s) {
		return len(s)
	}
	_, sz := utf8.DecodeRuneInString(s[pos:])
	if sz <= 0 {
		return pos + 1
	}
	return pos + sz
}

func clampNormalInLine(s string, ls, le, pos int) int {
	if ls >= le {
		return ls
	}
	if pos < ls {
		return ls
	}
	maxPos := prevRuneStart(s, le)
	if pos > maxPos {
		return maxPos
	}
	return clampRuneBoundary(s, pos)
}

func clampNormalCursor(s string, pos int) int {
	if len(s) == 0 {
		return 0
	}
	pos = clampRuneBoundary(s, pos)
	ls, le := lineBounds(s, pos)
	return clampNormalInLine(s, ls, le, pos)
}

func firstNonBlankInRange(s string, ls, le int) int {
	p := ls
	for p < le {
		r, sz := utf8.DecodeRuneInString(s[p:])
		if r != ' ' && r != '\t' {
			return p
		}
		p += sz
	}
	return le
}

func runeColInLine(s string, pos int) int {
	pos = clampRuneBoundary(s, pos)
	ls := lineStart(s, pos)
	if pos <= ls {
		return 0
	}
	return utf8.RuneCountInString(s[ls:pos])
}

func byteAtRuneColInNormalLine(s string, ls, le, col int) int {
	if ls >= le {
		return ls
	}
	if col <= 0 {
		return ls
	}
	p := ls
	curCol := 0
	maxPos := prevRuneStart(s, le)
	for p < maxPos && curCol < col {
		p = nextRuneEnd(s, p)
		curCol++
	}
	return p
}

func wordCharClass(r rune, bigWord bool) int {
	if unicode.IsSpace(r) {
		return 0
	}
	if bigWord {
		return 1
	}
	if r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) {
		return 1
	}
	return 2
}
