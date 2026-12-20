package gui

import (
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/vim"
)

func splitPlatformMods(mods ui.Modifiers) (shift, ctrl, alt, cmd bool) {
	shift = mods&ui.Shift != 0
	alt = mods&ui.Alt != 0
	if runtime.GOOS == "darwin" {
		cmd = mods&ui.Super != 0
		ctrl = mods&ui.Ctrl != 0
	} else {
		// On Windows/Linux, preserve explicit Ctrl (<C-...>); Engine's CtrlCmdFallback
		// transparently resolves unbound <C-x> to <Cmd-x> (e.g. Ctrl+P -> <Cmd-p>).
		ctrl = mods&ui.Ctrl != 0
		cmd = mods&ui.Super != 0 && mods&ui.Ctrl == 0
	}
	return shift, ctrl, alt, cmd
}

func isNonPrintableUIKey(k ui.Key) bool {
	switch k {
	case ui.KeyEscape, ui.KeyEnter, ui.KeyTab, ui.KeyBackspace, ui.KeyDelete, ui.KeyInsert,
		ui.KeyHome, ui.KeyEnd, ui.KeyPageUp, ui.KeyPageDown,
		ui.KeyLeft, ui.KeyRight, ui.KeyUp, ui.KeyDown,
		ui.KeyF1, ui.KeyF2, ui.KeyF3, ui.KeyF4, ui.KeyF5, ui.KeyF6,
		ui.KeyF7, ui.KeyF8, ui.KeyF9, ui.KeyF10, ui.KeyF11, ui.KeyF12:
		return true
	default:
		return false
	}
}

func (app *App) recordKeyDownScan(now time.Time, ev ui.InputEvent) {
	if ev.Kind != ui.InputKeyDown {
		return
	}
	app.lastKeyDownCode = ev.Code
	app.lastKeyDownMods = ev.Mods
	app.lastKeyDownAt = now
	if !app.IsPeekOverlayOpen() {
		app.recordUserTyping(now)
	}
}

func (app *App) consumeRecentPhysicalScan(now time.Time, ev ui.InputEvent) (phys string, shift bool) {
	if ev.Code != 0 {
		phys = uiCodeName(ev.Code)
		shift = ev.Mods&ui.Shift != 0
		return phys, shift
	}
	if app.lastKeyDownCode != 0 && (now.IsZero() || app.lastKeyDownAt.IsZero() || now.Sub(app.lastKeyDownAt) <= 150*time.Millisecond) {
		phys = uiCodeName(app.lastKeyDownCode)
		shift = app.lastKeyDownMods&ui.Shift != 0
		app.lastKeyDownCode = 0
		return phys, shift
	}
	return "", ev.Mods&ui.Shift != 0
}

// buildVimKeyEventFromKeyDown converts a non-printable or Ctrl/Alt/Cmd-modified
// ui.InputKeyDown into a vim.KeyEvent. Returns ok=false for plain printable keys
// that will arrive next via ui.InputText.
func (app *App) buildVimKeyEventFromKeyDown(now time.Time, ev ui.InputEvent) (vim.KeyEvent, bool) {
	if ev.Kind != ui.InputKeyDown {
		return vim.KeyEvent{}, false
	}
	app.recordKeyDownScan(now, ev)

	shift, ctrl, alt, cmd := splitPlatformMods(ev.Mods)
	hasCommandMod := ctrl || alt || cmd

	if ev.Key == ui.KeySpace && !hasCommandMod && !shift {
		return vim.KeyEvent{
			LogicalKey:  "Space",
			PhysicalKey: "Space",
		}, true
	}

	if !hasCommandMod && !isNonPrintableUIKey(ev.Key) {
		return vim.KeyEvent{}, false
	}

	keyName := uiKeyName(ev.Key)
	phys := uiCodeName(ev.Code)
	if keyName == "" && phys == "" {
		return vim.KeyEvent{}, false
	}
	if keyName == "" {
		keyName = phys
	}
	return vim.KeyEvent{
		LogicalKey:  keyName,
		PhysicalKey: phys,
		Shift:       shift,
		Ctrl:        ctrl,
		Alt:         alt,
		Cmd:         cmd,
	}, true
}

func (app *App) scheduleTimeoutWakeup(now time.Time) {
	app.cancelTimeoutTimer()
	if app.vim == nil || app.headless || app.window() == nil {
		return
	}
	deadline := app.vim.PendingDeadline()
	if deadline.IsZero() {
		return
	}
	if now.IsZero() {
		now = time.Now()
	}
	wait := deadline.Sub(now)
	if wait < time.Millisecond {
		wait = time.Millisecond
	}
	app.timeoutMu.Lock()
	app.timeoutTimer = time.AfterFunc(wait+5*time.Millisecond, func() {
		app.timeoutMu.Lock()
		app.timeoutTimer = nil
		app.timeoutMu.Unlock()
		app.postUI(func() {
			app.flushExpiredVimTimeout(app.clockNow())
		})
	})
	app.timeoutMu.Unlock()
}

func (app *App) flushExpiredVimTimeout(now time.Time) {
	if app.vim == nil {
		return
	}
	if now.IsZero() {
		now = app.clockNow()
	}
	_, insertLit, fired := app.vim.FlushExpiredPending(now)
	if !fired {
		return
	}
	app.surfaceVimLastError()
	if insertLit != "" && app.composerCtrl != nil && app.vim.Context() == vim.CtxComposer && app.vim.Mode() == vim.ModeInsert {
		app.composerCtrl.insertLiteral(insertLit)
	}
	app.notifyVim()
	app.notifyComposer()
	app.notifyOverlay()
}

func ptyPrefixRawBytes(seq string) []byte {
	switch seq {
	case "<Esc>":
		return []byte{0x1b}
	case "<C-\\>":
		return []byte{0x1c}
	default:
		return nil
	}
}

// uiKeyFromWindowChord parses a single-chord <Cmd-...> or <A-...> sequence
// into MyGo window shortcut modifiers + Key, returning (_, _, false) for
// multi-key sequences or plain/Ctrl-only chords.
func uiKeyFromWindowChord(seq string) (mods ui.Modifiers, key ui.Key, ctrlEquiv string, ok bool) {
	if len(seq) < 4 || seq[0] != '<' || seq[len(seq)-1] != '>' {
		return 0, 0, "", false
	}
	inner := seq[1 : len(seq)-1]
	if strings.ContainsAny(inner, "<>") {
		return 0, 0, "", false
	}
	var modPart, keyPart string
	if strings.HasSuffix(inner, "--") {
		modPart = strings.TrimSuffix(inner, "--")
		modPart = strings.TrimSuffix(modPart, "-")
		keyPart = "-"
	} else {
		lastDash := strings.LastIndexByte(inner, '-')
		if lastDash <= 0 || lastDash >= len(inner)-1 {
			return 0, 0, "", false
		}
		modPart = inner[:lastDash]
		keyPart = inner[lastDash+1:]
	}

	var hasCmd, hasAlt, hasShift bool
	for _, tok := range strings.Split(modPart, "-") {
		switch tok {
		case "Cmd":
			hasCmd = true
			mods |= ui.Cmd
		case "A":
			hasAlt = true
			mods |= ui.Alt
		case "S":
			hasShift = true
			mods |= ui.Shift
		case "C":
			// Explicit <C-...> chords are dispatched via focus/root input routing
			// so context-specific Vim bindings (<C-d/u/f/b/w/j/r/[>) are preserved.
			return 0, 0, "", false
		default:
			return 0, 0, "", false
		}
	}
	if !hasCmd && !hasAlt {
		return 0, 0, "", false
	}
	k, found := chordTokenToUIKey(keyPart)
	if !found {
		return 0, 0, "", false
	}
	if hasCmd {
		ctrlEquiv = string(vim.NormalizeKeyWithCtrl(keyPart, hasShift, true, hasAlt, false))
	}
	return mods, k, ctrlEquiv, true
}

func chordTokenToUIKey(tok string) (ui.Key, bool) {
	switch strings.ToLower(tok) {
	case "\\":
		return ui.KeyBackslash, true
	case ",":
		return ui.KeyComma, true
	case ".":
		return ui.KeyPeriod, true
	case "/":
		return ui.KeySlash, true
	case ";":
		return ui.KeySemicolon, true
	case "'":
		return ui.KeyQuote, true
	case "[":
		return ui.KeyBracketLeft, true
	case "]":
		return ui.KeyBracketRight, true
	case "-":
		return ui.KeyMinus, true
	case "=":
		return ui.KeyEqual, true
	case "`":
		return ui.KeyBackquote, true
	case "0":
		return ui.Key0, true
	case "1":
		return ui.Key1, true
	case "2":
		return ui.Key2, true
	case "3":
		return ui.Key3, true
	case "4":
		return ui.Key4, true
	case "5":
		return ui.Key5, true
	case "6":
		return ui.Key6, true
	case "7":
		return ui.Key7, true
	case "8":
		return ui.Key8, true
	case "9":
		return ui.Key9, true
	case "a":
		return ui.KeyA, true
	case "b":
		return ui.KeyB, true
	case "c":
		return ui.KeyC, true
	case "d":
		return ui.KeyD, true
	case "e":
		return ui.KeyE, true
	case "f":
		return ui.KeyF, true
	case "g":
		return ui.KeyG, true
	case "h":
		return ui.KeyH, true
	case "i":
		return ui.KeyI, true
	case "j":
		return ui.KeyJ, true
	case "k":
		return ui.KeyK, true
	case "l":
		return ui.KeyL, true
	case "m":
		return ui.KeyM, true
	case "n":
		return ui.KeyN, true
	case "o":
		return ui.KeyO, true
	case "p":
		return ui.KeyP, true
	case "q":
		return ui.KeyQ, true
	case "r":
		return ui.KeyR, true
	case "s":
		return ui.KeyS, true
	case "t":
		return ui.KeyT, true
	case "u":
		return ui.KeyU, true
	case "v":
		return ui.KeyV, true
	case "w":
		return ui.KeyW, true
	case "x":
		return ui.KeyX, true
	case "y":
		return ui.KeyY, true
	case "z":
		return ui.KeyZ, true
	case "space":
		return ui.KeySpace, true
	case "enter":
		return ui.KeyEnter, true
	case "esc":
		return ui.KeyEscape, true
	case "backspace":
		return ui.KeyBackspace, true
	case "delete":
		return ui.KeyDelete, true
	case "tab":
		return ui.KeyTab, true
	case "up":
		return ui.KeyUp, true
	case "down":
		return ui.KeyDown, true
	case "left":
		return ui.KeyLeft, true
	case "right":
		return ui.KeyRight, true
	case "home":
		return ui.KeyHome, true
	case "end":
		return ui.KeyEnd, true
	case "pageup":
		return ui.KeyPageUp, true
	case "pagedown":
		return ui.KeyPageDown, true
	case "f1":
		return ui.KeyF1, true
	case "f2":
		return ui.KeyF2, true
	case "f3":
		return ui.KeyF3, true
	case "f4":
		return ui.KeyF4, true
	case "f5":
		return ui.KeyF5, true
	case "f6":
		return ui.KeyF6, true
	case "f7":
		return ui.KeyF7, true
	case "f8":
		return ui.KeyF8, true
	case "f9":
		return ui.KeyF9, true
	case "f10":
		return ui.KeyF10, true
	case "f11":
		return ui.KeyF11, true
	case "f12":
		return ui.KeyF12, true
	default:
		return 0, false
	}
}

func uiKeyName(k ui.Key) string {
	switch k {
	case ui.KeyBackslash:
		return "\\"
	case ui.KeyComma:
		return ","
	case ui.KeyPeriod:
		return "."
	case ui.KeySlash:
		return "/"
	case ui.KeySemicolon:
		return ";"
	case ui.KeyQuote:
		return "'"
	case ui.KeyBracketLeft:
		return "["
	case ui.KeyBracketRight:
		return "]"
	case ui.KeyMinus:
		return "-"
	case ui.KeyEqual:
		return "="
	case ui.KeyBackquote:
		return "`"
	case ui.Key0:
		return "0"
	case ui.Key1:
		return "1"
	case ui.Key2:
		return "2"
	case ui.Key3:
		return "3"
	case ui.Key4:
		return "4"
	case ui.Key5:
		return "5"
	case ui.Key6:
		return "6"
	case ui.Key7:
		return "7"
	case ui.Key8:
		return "8"
	case ui.Key9:
		return "9"
	case ui.KeyA:
		return "a"
	case ui.KeyB:
		return "b"
	case ui.KeyC:
		return "c"
	case ui.KeyD:
		return "d"
	case ui.KeyE:
		return "e"
	case ui.KeyF:
		return "f"
	case ui.KeyG:
		return "g"
	case ui.KeyH:
		return "h"
	case ui.KeyI:
		return "i"
	case ui.KeyJ:
		return "j"
	case ui.KeyK:
		return "k"
	case ui.KeyL:
		return "l"
	case ui.KeyM:
		return "m"
	case ui.KeyN:
		return "n"
	case ui.KeyO:
		return "o"
	case ui.KeyP:
		return "p"
	case ui.KeyQ:
		return "q"
	case ui.KeyR:
		return "r"
	case ui.KeyS:
		return "s"
	case ui.KeyT:
		return "t"
	case ui.KeyU:
		return "u"
	case ui.KeyV:
		return "v"
	case ui.KeyW:
		return "w"
	case ui.KeyX:
		return "x"
	case ui.KeyY:
		return "y"
	case ui.KeyZ:
		return "z"
	case ui.KeySpace:
		return "Space"
	case ui.KeyEnter:
		return "Enter"
	case ui.KeyEscape:
		return "Esc"
	case ui.KeyBackspace:
		return "Backspace"
	case ui.KeyDelete:
		return "Delete"
	case ui.KeyTab:
		return "Tab"
	case ui.KeyUp:
		return "Up"
	case ui.KeyDown:
		return "Down"
	case ui.KeyLeft:
		return "Left"
	case ui.KeyRight:
		return "Right"
	case ui.KeyHome:
		return "Home"
	case ui.KeyEnd:
		return "End"
	case ui.KeyPageUp:
		return "PageUp"
	case ui.KeyPageDown:
		return "PageDown"
	case ui.KeyF1:
		return "F1"
	case ui.KeyF2:
		return "F2"
	case ui.KeyF3:
		return "F3"
	case ui.KeyF4:
		return "F4"
	case ui.KeyF5:
		return "F5"
	case ui.KeyF6:
		return "F6"
	case ui.KeyF7:
		return "F7"
	case ui.KeyF8:
		return "F8"
	case ui.KeyF9:
		return "F9"
	case ui.KeyF10:
		return "F10"
	case ui.KeyF11:
		return "F11"
	case ui.KeyF12:
		return "F12"
	default:
		return ""
	}
}

func uiCodeName(c ui.KeyCode) string {
	switch c {
	case ui.CodeKeyA:
		return "KeyA"
	case ui.CodeKeyB:
		return "KeyB"
	case ui.CodeKeyC:
		return "KeyC"
	case ui.CodeKeyD:
		return "KeyD"
	case ui.CodeKeyE:
		return "KeyE"
	case ui.CodeKeyF:
		return "KeyF"
	case ui.CodeKeyG:
		return "KeyG"
	case ui.CodeKeyH:
		return "KeyH"
	case ui.CodeKeyI:
		return "KeyI"
	case ui.CodeKeyJ:
		return "KeyJ"
	case ui.CodeKeyK:
		return "KeyK"
	case ui.CodeKeyL:
		return "KeyL"
	case ui.CodeKeyM:
		return "KeyM"
	case ui.CodeKeyN:
		return "KeyN"
	case ui.CodeKeyO:
		return "KeyO"
	case ui.CodeKeyP:
		return "KeyP"
	case ui.CodeKeyQ:
		return "KeyQ"
	case ui.CodeKeyR:
		return "KeyR"
	case ui.CodeKeyS:
		return "KeyS"
	case ui.CodeKeyT:
		return "KeyT"
	case ui.CodeKeyU:
		return "KeyU"
	case ui.CodeKeyV:
		return "KeyV"
	case ui.CodeKeyW:
		return "KeyW"
	case ui.CodeKeyX:
		return "KeyX"
	case ui.CodeKeyY:
		return "KeyY"
	case ui.CodeKeyZ:
		return "KeyZ"
	case ui.CodeDigit0:
		return "Digit0"
	case ui.CodeDigit1:
		return "Digit1"
	case ui.CodeDigit2:
		return "Digit2"
	case ui.CodeDigit3:
		return "Digit3"
	case ui.CodeDigit4:
		return "Digit4"
	case ui.CodeDigit5:
		return "Digit5"
	case ui.CodeDigit6:
		return "Digit6"
	case ui.CodeDigit7:
		return "Digit7"
	case ui.CodeDigit8:
		return "Digit8"
	case ui.CodeDigit9:
		return "Digit9"
	case ui.CodeComma:
		return "Comma"
	case ui.CodePeriod:
		return "Period"
	case ui.CodeSlash:
		return "Slash"
	case ui.CodeSemicolon:
		return "Semicolon"
	case ui.CodeQuote:
		return "Quote"
	case ui.CodeBracketLeft:
		return "BracketLeft"
	case ui.CodeBracketRight:
		return "BracketRight"
	case ui.CodeBackslash:
		return "Backslash"
	case ui.CodeMinus:
		return "Minus"
	case ui.CodeEqual:
		return "Equal"
	case ui.CodeBackquote:
		return "Backquote"
	case ui.CodeArrowUp:
		return "ArrowUp"
	case ui.CodeArrowDown:
		return "ArrowDown"
	case ui.CodeArrowLeft:
		return "ArrowLeft"
	case ui.CodeArrowRight:
		return "ArrowRight"
	case ui.CodeEnter:
		return "Enter"
	case ui.CodeEscape:
		return "Esc"
	case ui.CodeBackspace:
		return "Backspace"
	case ui.CodeDelete:
		return "Delete"
	case ui.CodeTab:
		return "Tab"
	case ui.CodeSpace:
		return "Space"
	default:
		return ""
	}
}
