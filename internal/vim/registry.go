package vim

import (
	"fmt"
	"strings"
	"time"
)

// ActionFunc executes a registered named action with optional arguments.
type ActionFunc func(args map[string]string) error

// ActionSpec describes a registered action in ActionRegistry.
type ActionSpec struct {
	ID          string
	Description string
	Handler     ActionFunc
}

// ActionRegistry stores named actions so UI components and keymaps communicate
// strictly through action identifiers.
type ActionRegistry struct {
	actions map[string]ActionSpec
}

// NewActionRegistry creates an empty ActionRegistry.
func NewActionRegistry() *ActionRegistry {
	return &ActionRegistry{
		actions: make(map[string]ActionSpec),
	}
}

// Register binds id to handler, replacing any prior registration for id.
func (r *ActionRegistry) Register(id, description string, handler ActionFunc) {
	r.actions[id] = ActionSpec{
		ID:          id,
		Description: description,
		Handler:     handler,
	}
}

// Has reports whether id is registered.
func (r *ActionRegistry) Has(id string) bool {
	_, ok := r.actions[id]
	return ok
}

// Execute invokes the registered handler for id.
func (r *ActionRegistry) Execute(id string, args map[string]string) error {
	spec, ok := r.actions[id]
	if !ok {
		return fmt.Errorf("vim: unknown action %q", id)
	}
	if spec.Handler == nil {
		return nil
	}
	return spec.Handler(args)
}

// KeyChord represents a normalized single key token such as "i", "E", "<Enter>",
// "<S-Enter>", "<Esc>", "<Space>", or "<Cmd-b>".
type KeyChord string

// NormalizeKey converts platform-neutral key metadata into canonical KeyChord notation.
// cmdMod represents Command on macOS and Ctrl on Windows/Linux (<Cmd-...>).
func NormalizeKey(key string, shift, alt, cmdMod bool) KeyChord {
	if key == "" {
		return ""
	}
	if key == " " {
		key = "Space"
	}
	// Single printable letter without Cmd/Alt preserves case for Shift (e.g. E, U, J, K).
	if len(key) == 1 && !cmdMod && !alt {
		if shift {
			return KeyChord(strings.ToUpper(key))
		}
		return KeyChord(key)
	}

	var parts []string
	if cmdMod {
		parts = append(parts, "Cmd")
	}
	if alt {
		parts = append(parts, "A")
	}
	if shift {
		parts = append(parts, "S")
	}
	parts = append(parts, key)
	if len(parts) == 1 && len(key) == 1 {
		return KeyChord(key)
	}
	return KeyChord("<" + strings.Join(parts, "-") + ">")
}

type bindingKey struct {
	mode    Mode
	context Context
	seq     string
}

// Engine manages current modal state, active preset, chord buffering, and IME policy.
type Engine struct {
	registry      *ActionRegistry
	mode          Mode
	context       Context
	preset        Preset
	bindings      map[bindingKey]string
	prefixes      map[bindingKey]bool
	pendingSeq    string
	pendingSince  time.Time
	chordTimeout  time.Duration
	rememberedIME bool
}

// NewEngine creates a modal Engine initialized to NORMAL mode and qwerty-hjkl.
func NewEngine(reg *ActionRegistry) *Engine {
	if reg == nil {
		reg = NewActionRegistry()
	}
	e := &Engine{
		registry:     reg,
		mode:         ModeNormal,
		context:      CtxChat,
		preset:       PresetQwertyHJKL,
		chordTimeout: 900 * time.Millisecond,
	}
	e.SetPreset(PresetQwertyHJKL)
	return e
}

// Registry returns the underlying ActionRegistry.
func (e *Engine) Registry() *ActionRegistry { return e.registry }

// Mode returns the active modal state.
func (e *Engine) Mode() Mode { return e.mode }

// SetMode switches the active modal state and clears any partial chord.
func (e *Engine) SetMode(m Mode) {
	e.mode = m
	e.pendingSeq = ""
}

// Context returns the current UI focus context.
func (e *Engine) Context() Context { return e.context }

// SetContext updates the current UI focus context.
func (e *Engine) SetContext(ctx Context) {
	e.context = ctx
}

// Preset returns the active keymap preset.
func (e *Engine) Preset() Preset { return e.preset }

// SetPreset loads the declarative bindings for p (`qwerty-hjkl` or `colemak-neui`).
func (e *Engine) SetPreset(p Preset) {
	e.preset = p
	e.pendingSeq = ""
	e.bindings = make(map[bindingKey]string, 48)
	e.prefixes = make(map[bindingKey]bool, 24)
	for _, rule := range BuiltinPresetRules(p) {
		e.bind(rule.Mode, rule.Context, rule.Sequence, rule.ActionID)
	}
}

// TogglePreset flips between qwerty-hjkl and colemak-neui.
func (e *Engine) TogglePreset() Preset {
	if e.preset == PresetQwertyHJKL {
		e.SetPreset(PresetColemakNEUI)
	} else {
		e.SetPreset(PresetQwertyHJKL)
	}
	return e.preset
}

// InputMethodEnabled reports whether the OS IME should be active.
// In NORMAL / VISUAL / OP-PENDING modes, IME is disabled (`InputMethod(false)`)
// so single-letter modal commands bypass CJK composition.
func (e *Engine) InputMethodEnabled() bool {
	switch e.mode {
	case ModeInsert, ModeCommand, ModePicker, ModeDiffNote, ModeTerminal:
		return true
	default:
		return false
	}
}

// InsertHintKey returns the primary key that enters INSERT mode in the active preset.
func (e *Engine) InsertHintKey() string {
	if e.preset == PresetColemakNEUI {
		return "k"
	}
	return "i"
}

// NavHintKeys returns the directional navigation legend for the active preset.
func (e *Engine) NavHintKeys() string {
	if e.preset == PresetColemakNEUI {
		return "n/e/u/i"
	}
	return "h/j/k/l"
}

func (e *Engine) bind(mode Mode, ctx Context, seq, actionID string) {
	tokens := splitChordSequence(seq)
	if len(tokens) == 0 {
		return
	}
	for i := 1; i < len(tokens); i++ {
		prefix := strings.Join(tokens[:i], "")
		e.prefixes[bindingKey{mode: mode, context: ctx, seq: prefix}] = true
	}
	full := strings.Join(tokens, "")
	e.bindings[bindingKey{mode: mode, context: ctx, seq: full}] = actionID
}

// Dispatch resolves a single KeyChord against (Mode, Context) -> (Mode, CtxGlobal)
// and executes the matched action if registered. It returns handled=true when the
// key was consumed as either a complete binding or a valid multi-key chord prefix.
func (e *Engine) Dispatch(now time.Time, chord KeyChord) (actionID string, handled bool) {
	if chord == "" {
		return "", false
	}
	if e.pendingSeq != "" && !e.pendingSince.IsZero() && now.Sub(e.pendingSince) > e.chordTimeout {
		e.pendingSeq = ""
	}

	candidate := e.pendingSeq + string(chord)
	if act, ok := e.lookupAction(candidate); ok {
		e.pendingSeq = ""
		_ = e.registry.Execute(act, nil)
		return act, true
	}
	if e.isPrefix(candidate) {
		e.pendingSeq = candidate
		e.pendingSince = now
		return "", true
	}

	// If a multi-key prefix timed out or mismatched, retry chord fresh once.
	if e.pendingSeq != "" {
		e.pendingSeq = ""
		if act, ok := e.lookupAction(string(chord)); ok {
			_ = e.registry.Execute(act, nil)
			return act, true
		}
		if e.isPrefix(string(chord)) {
			e.pendingSeq = string(chord)
			e.pendingSince = now
			return "", true
		}
	}

	return "", false
}

func (e *Engine) lookupAction(seq string) (string, bool) {
	for _, ctx := range []Context{e.context, CtxGlobal} {
		if act, ok := e.bindings[bindingKey{mode: e.mode, context: ctx, seq: seq}]; ok {
			return act, true
		}
	}
	return "", false
}

func (e *Engine) isPrefix(seq string) bool {
	for _, ctx := range []Context{e.context, CtxGlobal} {
		if e.prefixes[bindingKey{mode: e.mode, context: ctx, seq: seq}] {
			return true
		}
	}
	return false
}

func splitChordSequence(seq string) []string {
	var out []string
	for i := 0; i < len(seq); {
		if seq[i] == '<' {
			end := strings.IndexByte(seq[i:], '>')
			if end > 0 {
				out = append(out, seq[i:i+end+1])
				i += end + 1
				continue
			}
		}
		out = append(out, seq[i:i+1])
		i++
	}
	return out
}
