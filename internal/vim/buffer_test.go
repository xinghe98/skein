package vim_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/xinghe98/skein/internal/vim"
)

func feedBufferKeys(b *vim.Buffer, preset vim.Preset, chords ...string) vim.BufferResult {
	var last vim.BufferResult
	for _, c := range chords {
		last = b.HandleKey(c, 0, preset)
	}
	return last
}

func TestBufferUTF8MotionsDesiredColFindAndBracketMatch(t *testing.T) {
	// Multi-byte UTF-8: Chinese (3 bytes) + Emoji (4 bytes) + multiline.
	initial := "你好🚀世界\nhi\n第三行末尾!"
	b := vim.NewBuffer(initial, false)

	if b.Cursor() != 0 || b.Text() != initial || b.ReadOnly() {
		t.Fatalf("unexpected initial state: cur=%d ro=%v text=%q", b.Cursor(), b.ReadOnly(), b.Text())
	}

	// Move right across 你(0->3) -> 好(3->6) -> 🚀(6->10) -> 世(10->13) -> 界(13)
	feedBufferKeys(b, vim.PresetQwertyHJKL, "l", "l", "l", "l")
	if b.Cursor() != 13 {
		t.Fatalf("after 4l cursor = %d, want 13 ('界')", b.Cursor())
	}
	// Extra 'l' at end of line stays on '界' (byte 13), never stepping onto '\n' (byte 16).
	feedBufferKeys(b, vim.PresetQwertyHJKL, "l")
	if b.Cursor() != 13 {
		t.Fatalf("extra l at EOL cursor = %d, want 13", b.Cursor())
	}

	// Move down to short line "hi" (line 1 starts at 17, max col 1 -> byte 18 'i'),
	// then down again to "第三行末尾!" -> desiredCol=4 preserved -> lands on '尾' (rune col 4)!
	feedBufferKeys(b, vim.PresetQwertyHJKL, "j")
	if b.Cursor() != 18 {
		t.Fatalf("j onto short line cursor = %d, want 18 ('i')", b.Cursor())
	}
	feedBufferKeys(b, vim.PresetQwertyHJKL, "j")
	// Line 2 starts at byte 20 ("第三行末尾!"): 第(20), 三(23), 行(26), 末(29), 尾(32), !(35).
	if b.Cursor() != 32 {
		t.Fatalf("second j preserving desiredCol=4 cursor = %d, want 32 ('尾')", b.Cursor())
	}

	// 0, $, ^, gg, G, [count]G
	feedBufferKeys(b, vim.PresetQwertyHJKL, "0")
	if b.Cursor() != 20 {
		t.Fatalf("0 cursor = %d, want 20", b.Cursor())
	}
	feedBufferKeys(b, vim.PresetQwertyHJKL, "$")
	if b.Cursor() != 35 {
		t.Fatalf("$ cursor = %d, want 35 ('!')", b.Cursor())
	}
	feedBufferKeys(b, vim.PresetQwertyHJKL, "g", "g")
	if b.Cursor() != 0 {
		t.Fatalf("gg cursor = %d, want 0", b.Cursor())
	}
	b.HandleKey("G", 2, vim.PresetQwertyHJKL)
	if b.Cursor() != 17 {
		t.Fatalf("2G cursor = %d, want 17 (line 2 start)", b.Cursor())
	}
	feedBufferKeys(b, vim.PresetQwertyHJKL, "G")
	if b.Cursor() != 20 {
		t.Fatalf("G cursor = %d, want 20 (last line start)", b.Cursor())
	}

	// f / F / t / T / ; / , and % bracket matching
	b.SetText("fn(alpha, [beta, {gamma}], omega)")
	b.SetSelection(0, 0)
	feedBufferKeys(b, vim.PresetQwertyHJKL, "f", ",")
	if b.Cursor() != 8 {
		t.Fatalf("f, cursor = %d, want 8", b.Cursor())
	}
	feedBufferKeys(b, vim.PresetQwertyHJKL, ";")
	if b.Cursor() != 15 {
		t.Fatalf("; repeat f, cursor = %d, want 15", b.Cursor())
	}
	feedBufferKeys(b, vim.PresetQwertyHJKL, ",")
	if b.Cursor() != 8 {
		t.Fatalf(", reverse F, cursor = %d, want 8", b.Cursor())
	}
	feedBufferKeys(b, vim.PresetQwertyHJKL, "t", "[")
	if b.Cursor() != 9 {
		t.Fatalf("t[ cursor = %d, want 9 (space before '[')", b.Cursor())
	}
	feedBufferKeys(b, vim.PresetQwertyHJKL, "0", "%")
	// 0 moves to 'f', % scans forward to '(' at 2 and jumps to matching ')' at len-1 (32)!
	if b.Cursor() != 32 {
		t.Fatalf("0 then %% cursor = %d, want 32 (matching ')')", b.Cursor())
	}
	feedBufferKeys(b, vim.PresetQwertyHJKL, "%")
	if b.Cursor() != 2 {
		t.Fatalf("second %% cursor = %d, want 2 ('(')", b.Cursor())
	}
}

func TestBufferColemakNEUIMotionsAndInsertEntry(t *testing.T) {
	var lines []string
	for i := 1; i <= 8; i++ {
		lines = append(lines, fmt.Sprintf("line-%d-abcd", i))
	}
	b := vim.NewBuffer(strings.Join(lines, "\n"), false)

	// Colemak: i=right, e=down, E=down 5, u=up, U=up 5, n=left, I=$, N=0, k=insert
	feedBufferKeys(b, vim.PresetColemakNEUI, "i", "i", "e")
	// Line 2 starts at 12, col 2 -> byte 14 ('n')
	if b.Cursor() != 14 {
		t.Fatalf("Colemak i,i,e cursor = %d, want 14", b.Cursor())
	}
	feedBufferKeys(b, vim.PresetColemakNEUI, "E") // down 5 lines -> line 7 (idx 6)
	if got := b.Text()[b.Cursor() : b.Cursor()+5]; got != "ne-7-" {
		t.Fatalf("Colemak E landed at %q, want 'ne-7-'", got)
	}
	feedBufferKeys(b, vim.PresetColemakNEUI, "U") // up 5 lines -> line 2 (idx 1)
	if got := b.Text()[b.Cursor() : b.Cursor()+5]; got != "ne-2-" {
		t.Fatalf("Colemak U landed at %q, want 'ne-2-'", got)
	}
	feedBufferKeys(b, vim.PresetColemakNEUI, "I") // end of line 2 ('d' at byte 22)
	if b.Text()[b.Cursor()] != 'd' {
		t.Fatalf("Colemak I landed on %q, want 'd'", b.Text()[b.Cursor()])
	}
	feedBufferKeys(b, vim.PresetColemakNEUI, "N") // start of line 2 ('l' at byte 12)
	if b.Cursor() != 12 {
		t.Fatalf("Colemak N cursor = %d, want 12", b.Cursor())
	}
	res := b.HandleKey("k", 1, vim.PresetColemakNEUI)
	if !res.Handled || !res.EnterInsert {
		t.Fatalf("Colemak k = %+v, want EnterInsert=true", res)
	}
	b.ExitInsert()
}

func TestBufferInsertEntriesTokenPrefixUndoRedoAndDotRepeat(t *testing.T) {
	b := vim.NewBuffer("  hello world", false)

	// 'I' jumps to first non-whitespace ('h' at byte 2)
	if !b.ApplyInsertEntry("I") || b.Cursor() != 2 {
		t.Fatalf("ApplyInsertEntry('I') cursor = %d, want 2", b.Cursor())
	}
	b.InsertText("say ")
	b.ExitInsert()
	if b.Text() != "  say hello world" || b.Cursor() != 6 {
		t.Fatalf("after I + 'say ' + ExitInsert: text=%q cur=%d", b.Text(), b.Cursor())
	}

	// ExitInsert at EOL '\n' on a non-empty line steps left 1 UTF-8 rune!
	eolBuf := vim.NewBuffer("中文\nnext", false)
	if !eolBuf.ApplyInsertEntry("A") || eolBuf.Cursor() != 6 { // byte 6 is '\n'
		t.Fatalf("ApplyInsertEntry('A') cursor = %d, want 6 ('\\n')", eolBuf.Cursor())
	}
	eolBuf.ExitInsert()
	if eolBuf.Cursor() != 3 { // '文' starts at byte 3
		t.Fatalf("ExitInsert at '\\n' cursor = %d, want 3 ('文')", eolBuf.Cursor())
	}

	// 'A' appends at EOL + TokenPrefixAtCursor check for @file and /cmd
	if !b.ApplyInsertEntry("A") {
		t.Fatal("ApplyInsertEntry('A') failed")
	}
	b.InsertText(" @internal/vim/buffer.go")
	if got := b.TokenPrefixAtCursor(); got != "@internal/vim/buffer.go" {
		t.Fatalf("TokenPrefixAtCursor = %q, want '@internal/vim/buffer.go'", got)
	}
	b.InsertText(" ")
	if got := b.TokenPrefixAtCursor(); got != "" {
		t.Fatalf("TokenPrefixAtCursor after space = %q, want empty", got)
	}
	b.InsertText("/review")
	if got := b.TokenPrefixAtCursor(); got != "/review" {
		t.Fatalf("TokenPrefixAtCursor = %q, want '/review'", got)
	}
	// DeleteWordBack (<C-w>) deletes "review", leaving "/"
	if !b.DeleteWordBack() || b.TokenPrefixAtCursor() != "/" {
		t.Fatalf("after DeleteWordBack prefix = %q, want '/'", b.TokenPrefixAtCursor())
	}
	b.Backspace() // deletes '/'
	b.ExitInsert()

	// Undo restores prior state atomically; Redo re-applies it!
	afterA := b.Text()
	if !b.Undo() || b.Text() != "  say hello world" {
		t.Fatalf("after Undo text = %q, want '  say hello world'", b.Text())
	}
	if !b.Redo() || b.Text() != afterA {
		t.Fatalf("after Redo text = %q, want %q", b.Text(), afterA)
	}

	// Dot-repeat (.) on ciw + InsertText + ExitInsert!
	b = vim.NewBuffer("alpha beta gamma", false)
	res := feedBufferKeys(b, vim.PresetQwertyHJKL, "c", "i", "w")
	if !res.EnterInsert || b.Text() != " beta gamma" {
		t.Fatalf("ciw = %+v, text=%q", res, b.Text())
	}
	b.InsertText("ONE")
	b.ExitInsert()
	if b.Text() != "ONE beta gamma" {
		t.Fatalf("after ciw ONE: %q", b.Text())
	}
	// Jump to 'beta' with w, press '.' -> replaces 'beta' with 'ONE'!
	feedBufferKeys(b, vim.PresetQwertyHJKL, "w", ".")
	if b.Text() != "ONE ONE gamma" {
		t.Fatalf("after w + . : text = %q, want 'ONE ONE gamma'", b.Text())
	}
	// Single 'u' undoes the entire '.' repeat cleanly!
	feedBufferKeys(b, vim.PresetQwertyHJKL, "u")
	if b.Text() != "ONE beta gamma" {
		t.Fatalf("after u on dot-repeat: text = %q, want 'ONE beta gamma'", b.Text())
	}
	feedBufferKeys(b, vim.PresetQwertyHJKL, "<C-r>")
	if b.Text() != "ONE ONE gamma" {
		t.Fatalf("after <C-r>: text = %q, want 'ONE ONE gamma'", b.Text())
	}

	// DeleteForward & DeleteToLineStart in Insert mode
	b = vim.NewBuffer("abcdef", false)
	b.ApplyInsertEntry("i")
	b.SetSelection(3, 3)
	if !b.DeleteForward() || b.Text() != "abcef" {
		t.Fatalf("DeleteForward text = %q, want 'abcef'", b.Text())
	}
	if !b.DeleteToLineStart() || b.Text() != "ef" || b.Cursor() != 0 {
		t.Fatalf("DeleteToLineStart text = %q cur=%d, want 'ef' & 0", b.Text(), b.Cursor())
	}
	b.ExitInsert()

	// Open below ('o') / Open above ('O'), Visual d/c/p, X/s/S/D/C, W/B/E/iW/aW, and 500-step undo cap!
	b = vim.NewBuffer("first\nlast", false)
	res = b.HandleKey("o", 1, vim.PresetQwertyHJKL)
	if !res.Handled || !res.Changed || !res.EnterInsert {
		t.Fatalf("HandleKey('o') = %+v", res)
	}
	b.InsertText("middle")
	b.ExitInsert()
	if b.Text() != "first\nmiddle\nlast" {
		t.Fatalf("after o + middle: %q", b.Text())
	}
	res = b.HandleKey("O", 1, vim.PresetQwertyHJKL)
	if !res.EnterInsert {
		t.Fatalf("HandleKey('O') = %+v", res)
	}
	b.InsertText("above-middle")
	b.ExitInsert()
	if b.Text() != "first\nabove-middle\nmiddle\nlast" {
		t.Fatalf("after O + above-middle: %q", b.Text())
	}

	// Visual paste ('p') replacing selection + fallback to lastYank when Clipboard.Read() returns ""
	b = vim.NewBuffer("foo bar baz", false)
	b.SetClipboard(vim.Clipboard{
		Read: func() string { return "" },
	})
	feedBufferKeys(b, vim.PresetQwertyHJKL, "y", "i", "w") // lastYank = "foo"
	feedBufferKeys(b, vim.PresetQwertyHJKL, "w", "v", "i", "w", "p")
	if b.Text() != "foo foo baz" {
		t.Fatalf("visual paste fallback to lastYank: got %q, want 'foo foo baz'", b.Text())
	}

	// WORD motions (W, B, E) and iW/aW on punctuation-laden tokens
	b = vim.NewBuffer("foo.bar/baz qux-quux end", false)
	feedBufferKeys(b, vim.PresetQwertyHJKL, "W")
	if b.Cursor() != 12 {
		t.Fatalf("W cursor = %d, want 12 ('qux-quux')", b.Cursor())
	}
	feedBufferKeys(b, vim.PresetQwertyHJKL, "d", "a", "W")
	if b.Text() != "foo.bar/baz end" {
		t.Fatalf("after daW: got %q, want 'foo.bar/baz end'", b.Text())
	}
	feedBufferKeys(b, vim.PresetQwertyHJKL, "B", "E")
	if b.Cursor() != 10 {
		t.Fatalf("B then E cursor = %d, want 10 ('z' of foo.bar/baz)", b.Cursor())
	}

	// 505 edits -> Undo stack capped cleanly at 500 without panic or leak
	b = vim.NewBuffer("", false)
	for i := 0; i < 505; i++ {
		b.ApplyInsertEntry("A")
		b.InsertText("x")
		b.ExitInsert()
	}
	undoCount := 0
	for b.Undo() {
		undoCount++
	}
	if undoCount != 500 {
		t.Fatalf("undoCount = %d, want 500 cap", undoCount)
	}
}

func TestBufferOperatorsTextObjectsVisualClipboardAndJoin(t *testing.T) {
	var sysClip string
	cb := vim.Clipboard{
		Read:  func() string { return sysClip },
		Write: func(s string) { sysClip = s },
	}

	b := vim.NewBuffer(`call("hello", 'world', `+"`raw`"+`, [1, (2 + 3), {k: v}])`, false)
	b.SetClipboard(cb)

	// PendingOp inspection + di" (jumps forward to "hello" on the same line!)
	b.HandleKey("d", 1, vim.PresetQwertyHJKL)
	if b.PendingOp() != "d" {
		t.Fatalf("PendingOp() = %q, want 'd'", b.PendingOp())
	}
	feedBufferKeys(b, vim.PresetQwertyHJKL, "i", "\"")
	if b.PendingOp() != "" || sysClip != "hello" || !strings.HasPrefix(b.Text(), `call("", 'world'`) {
		t.Fatalf("after di\": text=%q clip=%q", b.Text(), sysClip)
	}

	// da' deletes 'world' including quotes
	feedBufferKeys(b, vim.PresetQwertyHJKL, "d", "a", "'")
	if !strings.HasPrefix(b.Text(), `call("", , `) {
		t.Fatalf("after da': text=%q", b.Text())
	}

	// yi` yanks raw without mutating
	res := feedBufferKeys(b, vim.PresetQwertyHJKL, "y", "i", "`")
	if res.Yanked != "raw" || b.LastYank() != "raw" || sysClip != "raw" {
		t.Fatalf("yi` yanked=%q last=%q clip=%q", res.Yanked, b.LastYank(), sysClip)
	}

	// Nested bracket text objects: di( -> removes "2 + 3", da{ -> removes "{k: v}", di[ -> empties [...]
	feedBufferKeys(b, vim.PresetQwertyHJKL, "f", "2", "d", "i", "(")
	if !strings.Contains(b.Text(), "[1, (), {k: v}]") {
		t.Fatalf("after di(: text=%q", b.Text())
	}
	feedBufferKeys(b, vim.PresetQwertyHJKL, "f", "k", "d", "a", "}")
	if !strings.Contains(b.Text(), "[1, (), ]") {
		t.Fatalf("after da}: text=%q", b.Text())
	}
	feedBufferKeys(b, vim.PresetQwertyHJKL, "d", "i", "]")
	if !strings.HasSuffix(b.Text(), "[])") {
		t.Fatalf("after di]: text=%q", b.Text())
	}

	// VisualChar ('v') on multi-byte UTF-8 + 'o' swap + 'y' yank + VisualLine ('V') + 'p'/'P'
	b = vim.NewBuffer("甲乙丙丁\n第二行\n第三行", false)
	b.SetClipboard(cb)
	feedBufferKeys(b, vim.PresetQwertyHJKL, "l", "v", "l") // selects "乙丙" (bytes 3..9)
	if b.Visual() != vim.VisualChar {
		t.Fatalf("expected VisualChar, got %v", b.Visual())
	}
	s, e, active := b.VisualSelectionRange()
	if !active || s != 3 || e != 9 || b.Text()[s:e] != "乙丙" {
		t.Fatalf("VisualChar range = (%d, %d, %v) %q, want (3, 9, true) '乙丙'", s, e, active, b.Text()[s:e])
	}
	// 'o' swaps anchor and cursor while keeping exact same VisualSelectionRange!
	feedBufferKeys(b, vim.PresetQwertyHJKL, "o")
	a, h := b.Selection()
	if a != 6 || h != 3 {
		t.Fatalf("after Visual 'o' Selection() = (%d, %d), want (6, 3)", a, h)
	}
	res = feedBufferKeys(b, vim.PresetQwertyHJKL, "y")
	if b.Visual() != vim.VisualNone || res.Yanked != "乙丙" || sysClip != "乙丙" {
		t.Fatalf("after Visual y: visual=%v yanked=%q clip=%q", b.Visual(), res.Yanked, sysClip)
	}

	// Linewise yy + p + J + r<char> + [count]dd
	feedBufferKeys(b, vim.PresetQwertyHJKL, "j", "y", "y")
	if sysClip != "第二行\n" {
		t.Fatalf("yy clip = %q, want '第二行\\n'", sysClip)
	}
	feedBufferKeys(b, vim.PresetQwertyHJKL, "G", "p")
	if b.Text() != "甲乙丙丁\n第二行\n第三行\n第二行" {
		t.Fatalf("after G + linewise p: text=%q", b.Text())
	}
	feedBufferKeys(b, vim.PresetQwertyHJKL, "g", "g", "J")
	if b.Text() != "甲乙丙丁 第二行\n第三行\n第二行" {
		t.Fatalf("after J: text=%q", b.Text())
	}
	feedBufferKeys(b, vim.PresetQwertyHJKL, "r", "-")
	if b.Text() != "甲乙丙丁-第二行\n第三行\n第二行" {
		t.Fatalf("after r-: text=%q", b.Text())
	}
	b.HandleKey("d", 2, vim.PresetQwertyHJKL)
	b.HandleKey("d", 1, vim.PresetQwertyHJKL)
	if b.Text() != "第二行" {
		t.Fatalf("after 2dd: text=%q, want '第二行'", b.Text())
	}
}

func TestBufferReadOnlyTimelineSelectionAndYankSafety(t *testing.T) {
	var yanked string
	b := vim.NewBuffer("只读消息 first line\ncode_block(foo_bar)\nthird line", true)
	b.SetClipboard(vim.Clipboard{
		Write: func(s string) { yanked = s },
	})

	if !b.ReadOnly() {
		t.Fatal("expected ReadOnly() == true")
	}

	// Motions, f/t, %, v/V, text objects, and y/yy/Y ALL work in readOnly mode!
	feedBufferKeys(b, vim.PresetQwertyHJKL, "j", "f", "(")
	if b.Text()[b.Cursor()] != '(' {
		t.Fatalf("readOnly j + f( landed at %q, want '('", b.Text()[b.Cursor()])
	}
	feedBufferKeys(b, vim.PresetQwertyHJKL, "v", "i", "(")
	s, e, active := b.VisualSelectionRange()
	if !active || b.Text()[s:e] != "foo_bar" {
		t.Fatalf("readOnly vi( = (%d, %d, %v) %q, want 'foo_bar'", s, e, active, b.Text()[s:e])
	}
	res := feedBufferKeys(b, vim.PresetQwertyHJKL, "y")
	if !res.Handled || res.Changed || res.Yanked != "foo_bar" || yanked != "foo_bar" {
		t.Fatalf("readOnly visual y = %+v, clip=%q", res, yanked)
	}
	res = feedBufferKeys(b, vim.PresetQwertyHJKL, "y", "y")
	if !res.Handled || res.Changed || res.Yanked != "code_block(foo_bar)\n" {
		t.Fatalf("readOnly yy = %+v", res)
	}

	// Every mutating key MUST return Handled: false, Changed: false and leave Text() untouched!
	orig := b.Text()
	for _, mutKey := range []string{"i", "a", "I", "A", "o", "O", "d", "c", "D", "C", "x", "X", "s", "S", "r", "p", "P", "u", "<C-r>", "."} {
		r := b.HandleKey(mutKey, 1, vim.PresetQwertyHJKL)
		if r.Handled || r.Changed || r.EnterInsert {
			t.Fatalf("readOnly HandleKey(%q) = %+v, want Handled=false Changed=false EnterInsert=false", mutKey, r)
		}
	}
	if b.ApplyInsertEntry("i") || b.Backspace() || b.DeleteForward() || b.DeleteWordBack() || b.DeleteToLineStart() || b.Undo() || b.Redo() {
		t.Fatal("expected all mutating Buffer methods to return false when readOnly == true")
	}
	b.InsertText("injected")
	if b.Text() != orig {
		t.Fatalf("readOnly buffer was mutated: got %q, want %q", b.Text(), orig)
	}
}

func TestBufferPendingDisplayAndReset(t *testing.T) {
	var nilBuf *vim.Buffer
	if got := nilBuf.PendingDisplay(); got != "" {
		t.Fatalf("nil Buffer PendingDisplay() = %q, want empty", got)
	}

	b := vim.NewBuffer("alpha beta gamma delta\nsecond line", false)
	if got := b.PendingDisplay(); got != "" {
		t.Fatalf("idle PendingDisplay() = %q, want empty", got)
	}

	// Count "3" -> "3", then <Esc> -> ""
	b.HandleKey("3", 0, vim.PresetQwertyHJKL)
	if got := b.PendingDisplay(); got != "3" {
		t.Fatalf("after '3' PendingDisplay() = %q, want '3'", got)
	}
	b.HandleKey("<Esc>", 0, vim.PresetQwertyHJKL)
	if got := b.PendingDisplay(); got != "" {
		t.Fatalf("after '3' + <Esc> PendingDisplay() = %q, want empty", got)
	}

	// Operator "d" -> "d", then completing motion "w" -> ""
	b.HandleKey("d", 0, vim.PresetQwertyHJKL)
	if got := b.PendingDisplay(); got != "d" {
		t.Fatalf("after 'd' PendingDisplay() = %q, want 'd'", got)
	}
	b.HandleKey("w", 0, vim.PresetQwertyHJKL)
	if got := b.PendingDisplay(); got != "" {
		t.Fatalf("after 'dw' PendingDisplay() = %q, want empty", got)
	}

	// "2" then "d" -> "2d", then <Esc> -> ""
	feedBufferKeys(b, vim.PresetQwertyHJKL, "2", "d")
	if got := b.PendingDisplay(); got != "2d" {
		t.Fatalf("after '2' + 'd' PendingDisplay() = %q, want '2d'", got)
	}
	b.HandleKey("<Esc>", 0, vim.PresetQwertyHJKL)
	if got := b.PendingDisplay(); got != "" {
		t.Fatalf("after '2d' + <Esc> PendingDisplay() = %q, want empty", got)
	}

	// "d" then "3" -> "d3", then completing motion "l" -> ""
	feedBufferKeys(b, vim.PresetQwertyHJKL, "d", "3")
	if got := b.PendingDisplay(); got != "d3" {
		t.Fatalf("after 'd' + '3' PendingDisplay() = %q, want 'd3'", got)
	}
	b.HandleKey("l", 0, vim.PresetQwertyHJKL)
	if got := b.PendingDisplay(); got != "" {
		t.Fatalf("after 'd3l' PendingDisplay() = %q, want empty", got)
	}

	// "c" then "i" -> "ci", then completing text object "w" -> ""
	feedBufferKeys(b, vim.PresetQwertyHJKL, "c", "i")
	if got := b.PendingDisplay(); got != "ci" {
		t.Fatalf("after 'c' + 'i' PendingDisplay() = %q, want 'ci'", got)
	}
	b.HandleKey("w", 0, vim.PresetQwertyHJKL)
	if got := b.PendingDisplay(); got != "" {
		t.Fatalf("after 'ciw' PendingDisplay() = %q, want empty", got)
	}
	b.ExitInsert()

	// "d" then "f" -> "df", then <Esc> -> "", and "df" + char -> ""
	feedBufferKeys(b, vim.PresetQwertyHJKL, "d", "f")
	if got := b.PendingDisplay(); got != "df" {
		t.Fatalf("after 'd' + 'f' PendingDisplay() = %q, want 'df'", got)
	}
	b.HandleKey("<Esc>", 0, vim.PresetQwertyHJKL)
	if got := b.PendingDisplay(); got != "" {
		t.Fatalf("after 'df' + <Esc> PendingDisplay() = %q, want empty", got)
	}
	feedBufferKeys(b, vim.PresetQwertyHJKL, "d", "f", " ")
	if got := b.PendingDisplay(); got != "" {
		t.Fatalf("after 'df ' PendingDisplay() = %q, want empty", got)
	}

	// "g" -> "g", then completing "g" ("gg") -> ""
	b.HandleKey("g", 0, vim.PresetQwertyHJKL)
	if got := b.PendingDisplay(); got != "g" {
		t.Fatalf("after 'g' PendingDisplay() = %q, want 'g'", got)
	}
	b.HandleKey("g", 0, vim.PresetQwertyHJKL)
	if got := b.PendingDisplay(); got != "" {
		t.Fatalf("after 'gg' PendingDisplay() = %q, want empty", got)
	}

	// "r" -> "r", then <Esc> -> "", and "r" + char -> ""
	b.HandleKey("r", 0, vim.PresetQwertyHJKL)
	if got := b.PendingDisplay(); got != "r" {
		t.Fatalf("after 'r' PendingDisplay() = %q, want 'r'", got)
	}
	b.HandleKey("<Esc>", 0, vim.PresetQwertyHJKL)
	if got := b.PendingDisplay(); got != "" {
		t.Fatalf("after 'r' + <Esc> PendingDisplay() = %q, want empty", got)
	}
	feedBufferKeys(b, vim.PresetQwertyHJKL, "r", "X")
	if got := b.PendingDisplay(); got != "" {
		t.Fatalf("after 'rX' PendingDisplay() = %q, want empty", got)
	}
}

func TestBufferTokenRangeAtCursorAndReplaceRange(t *testing.T) {
	// 1. ASCII mid-sentence @mention replacement + Undo/Redo.
	b := vim.NewBuffer("please check @vim/buf and explain", false)
	caretAfterToken := len("please check @vim/buf")
	b.SetSelection(caretAfterToken, caretAfterToken)
	start, end, prefix := b.TokenRangeAtCursor()
	if start != len("please check ") || end != caretAfterToken || prefix != "@vim/buf" {
		t.Fatalf("ASCII TokenRangeAtCursor = (%d, %d, %q), want (%d, %d, '@vim/buf')", start, end, prefix, len("please check "), caretAfterToken)
	}
	if got := b.TokenPrefixAtCursor(); got != prefix {
		t.Fatalf("TokenPrefixAtCursor = %q, want %q", got, prefix)
	}
	if !b.ReplaceRange(start, end, "@internal/vim/buffer.go ") {
		t.Fatal("ReplaceRange returned false on writable buffer")
	}
	wantText := "please check @internal/vim/buffer.go  and explain"
	wantCur := len("please check @internal/vim/buffer.go ")
	if b.Text() != wantText || b.Cursor() != wantCur {
		t.Fatalf("after ASCII ReplaceRange: text=%q cur=%d, want %q cur=%d", b.Text(), b.Cursor(), wantText, wantCur)
	}
	if a, h := b.Selection(); a != wantCur || h != wantCur || b.Visual() != vim.VisualNone {
		t.Fatalf("unexpected selection after ReplaceRange: (%d, %d) visual=%v", a, h, b.Visual())
	}
	if !b.Undo() || b.Text() != "please check @vim/buf and explain" {
		t.Fatalf("Undo did not restore pre-replacement text: got %q", b.Text())
	}
	if !b.Redo() || b.Text() != wantText {
		t.Fatalf("Redo did not re-apply replacement: got %q", b.Text())
	}

	// 2. CJK UTF-8 multibyte text before @ and / tokens.
	cjk := "请检查 @vim/buf 以及 /rev 逻辑"
	b = vim.NewBuffer(cjk, false)
	atEnd := strings.Index(cjk, " 以及")
	b.SetSelection(atEnd, atEnd)
	start, end, prefix = b.TokenRangeAtCursor()
	wantStart := len("请检查 ") // 3*3 + 1 = 10 bytes
	if start != wantStart || end != atEnd || prefix != "@vim/buf" {
		t.Fatalf("CJK @ TokenRangeAtCursor = (%d, %d, %q), want (%d, %d, '@vim/buf')", start, end, prefix, wantStart, atEnd)
	}
	if !b.ReplaceRange(start, end, "@internal/vim/buffer.go") {
		t.Fatal("CJK @ ReplaceRange returned false")
	}
	wantCJKAt := "请检查 @internal/vim/buffer.go 以及 /rev 逻辑"
	if b.Text() != wantCJKAt || b.Cursor() != wantStart+len("@internal/vim/buffer.go") {
		t.Fatalf("after CJK @ ReplaceRange: text=%q cur=%d", b.Text(), b.Cursor())
	}
	// Verify desiredCol updated in rune columns (not bytes) by moving down onto a second line.
	b.SetText("你好 @buf\n第一二三四五六七八九十")
	b.SetSelection(len("你好 @buf"), len("你好 @buf"))
	s, e, p := b.TokenRangeAtCursor()
	if p != "@buf" {
		t.Fatalf("expected '@buf', got %q", p)
	}
	b.ReplaceRange(s, e, "@abc")
	// Line 0 is "你好 @abc" (7 runes); cursor is at end (rune col 7). Moving down in Normal mode uses desiredCol.
	b.HandleKey("j", 1, vim.PresetQwertyHJKL)
	// Line 1 has 11 CJK runes; rune col 7 is the 8th rune '七' (index 7: 第0 一1 二2 三3 四4 五5 六6 七7).
	line1Start := len("你好 @abc\n")
	if b.Cursor() != line1Start+7*3 {
		t.Fatalf("after ReplaceRange + j, cursor=%d, want %d ('七')", b.Cursor(), line1Start+7*3)
	}

	// CJK before /slash command (including full-width ideographic space).
	slashCJK := "请执行　/rev 测试"
	b = vim.NewBuffer(slashCJK, false)
	slashEnd := strings.Index(slashCJK, " 测试")
	b.SetSelection(slashEnd, slashEnd)
	s, e, p = b.TokenRangeAtCursor()
	if p != "/rev" || s != len("请执行　") || e != slashEnd {
		t.Fatalf("CJK / TokenRangeAtCursor = (%d, %d, %q), want (%d, %d, '/rev')", s, e, p, len("请执行　"), slashEnd)
	}
	b.ReplaceRange(s, e, "/review ")
	if b.Text() != "请执行　/review  测试" {
		t.Fatalf("after CJK / ReplaceRange: text=%q", b.Text())
	}

	// 3. Start-of-buffer replacement for /command and empty buffer.
	b = vim.NewBuffer("/co", false)
	b.SetSelection(len("/co"), len("/co"))
	s, e, p = b.TokenRangeAtCursor()
	if s != 0 || e != 3 || p != "/co" {
		t.Fatalf("start-of-buffer TokenRangeAtCursor = (%d, %d, %q), want (0, 3, '/co')", s, e, p)
	}
	b.ReplaceRange(s, e, "/compact ")
	if b.Text() != "/compact " || b.Cursor() != len("/compact ") {
		t.Fatalf("after start-of-buffer ReplaceRange: text=%q cur=%d", b.Text(), b.Cursor())
	}
	if !b.Undo() || b.Text() != "/co" {
		t.Fatalf("start-of-buffer Undo got %q, want '/co'", b.Text())
	}

	empty := vim.NewBuffer("", false)
	if es, ee, ep := empty.TokenRangeAtCursor(); es != 0 || ee != 0 || ep != "" {
		t.Fatalf("empty buffer TokenRangeAtCursor = (%d, %d, %q), want (0, 0, '')", es, ee, ep)
	}

	// 4. Visual mode cancellation, UTF-8 boundary clamping, inverted range, and read-only rejection.
	b = vim.NewBuffer("甲乙丙丁", false)
	b.SetSelection(0, 6) // enters VisualChar
	if b.Visual() != vim.VisualChar {
		t.Fatalf("expected VisualChar before ReplaceRange, got %v", b.Visual())
	}
	// Pass mid-rune byte offsets (4 -> clamps to 3 '乙', 1 -> clamps to 0 '甲'; swapped to [0, 3)).
	if !b.ReplaceRange(4, 1, "X") {
		t.Fatal("ReplaceRange with mid-rune/inverted bounds failed")
	}
	if b.Visual() != vim.VisualNone || b.Text() != "X乙丙丁" || b.Cursor() != 1 {
		t.Fatalf("after clamped ReplaceRange: visual=%v text=%q cur=%d", b.Visual(), b.Text(), b.Cursor())
	}
	// Out-of-bounds clamping.
	if !b.ReplaceRange(-50, 999, "reset") || b.Text() != "reset" || b.Cursor() != 5 {
		t.Fatalf("out-of-bounds ReplaceRange: text=%q cur=%d", b.Text(), b.Cursor())
	}

	ro := vim.NewBuffer("readonly @buf", true)
	ro.SetSelection(len("readonly @buf"), len("readonly @buf"))
	if ro.ReplaceRange(9, 13, "@file.go") {
		t.Fatal("ReplaceRange must return false on read-only buffer")
	}
	if ro.Text() != "readonly @buf" {
		t.Fatalf("read-only buffer mutated to %q", ro.Text())
	}

	// 5. Inside an Insert transaction: ReplaceRange participates in the insert tx cleanly.
	b = vim.NewBuffer("hello ", false)
	if !b.ApplyInsertEntry("A") {
		t.Fatal("ApplyInsertEntry('A') failed")
	}
	b.InsertText("@buf")
	s, e, p = b.TokenRangeAtCursor()
	if p != "@buf" {
		t.Fatalf("insert tx TokenRangeAtCursor prefix = %q, want '@buf'", p)
	}
	if !b.ReplaceRange(s, e, "@buffer.go ") {
		t.Fatal("ReplaceRange inside insert tx failed")
	}
	b.ExitInsert()
	if b.Text() != "hello @buffer.go " {
		t.Fatalf("insert tx ReplaceRange text = %q, want 'hello @buffer.go '", b.Text())
	}
	if !b.Undo() || b.Text() != "hello " {
		t.Fatalf("insert tx Undo text = %q, want 'hello '", b.Text())
	}
}
