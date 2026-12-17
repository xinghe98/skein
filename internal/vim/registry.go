package vim

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	maxRemapDepth     = 16
	maxHookDepth      = 8
	maxPendingCount   = 999999
	defaultLeaderKey  = "<Space>"
	defaultTimeoutLen = 300 * time.Millisecond
)

// ErrRemapDepthExceeded is returned when runtime key-to-key remap expansion
// exceeds maxRemapDepth.
var ErrRemapDepthExceeded = errors.New("vim: maximum remap depth exceeded")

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

// Unregister removes id from the registry if present.
func (r *ActionRegistry) Unregister(id string) {
	if r == nil || r.actions == nil {
		return
	}
	delete(r.actions, id)
}

// Has reports whether id is registered.
func (r *ActionRegistry) Has(id string) bool {
	_, ok := r.actions[id]
	return ok
}

// Spec returns the registered ActionSpec for id, if present.
func (r *ActionRegistry) Spec(id string) (ActionSpec, bool) {
	spec, ok := r.actions[id]
	return spec, ok
}

// Description returns the human-readable description registered for id, if any.
func (r *ActionRegistry) Description(id string) string {
	return r.actions[id].Description
}

// List returns all registered ActionSpecs sorted lexicographically by ID.
func (r *ActionRegistry) List() []ActionSpec {
	if r == nil || len(r.actions) == 0 {
		return nil
	}
	out := make([]ActionSpec, 0, len(r.actions))
	for _, spec := range r.actions {
		out = append(out, spec)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].ID < out[j].ID
	})
	return out
}

// BindingSource identifies which configuration layer defined an active keybinding.
type BindingSource string

const (
	SourcePreset        BindingSource = "preset"
	SourceBuiltinPlugin BindingSource = "builtin_plugin"
	SourceApp           BindingSource = "app"
	SourceTOML          BindingSource = "toml"
	SourcePlugin        BindingSource = "plugin"
)

// EffectiveBinding describes a resolved, non-unbound keybinding in Engine's active table.
type EffectiveBinding struct {
	Mode        Mode
	Context     Context
	Sequence    string
	Tokens      []string
	ActionID    string
	Args        map[string]string
	Pipeline    []ActionStep
	RHS         string
	Remap       bool
	Description string
	CustomDesc  bool
	Source      BindingSource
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

// Diagnostic describes a TOML configuration or keymap/hook validation error
// surfaced cleanly to the UI without breaking the previous valid snapshot.
type Diagnostic struct {
	File    string
	Line    int
	Column  int
	Code    string
	Message string
}

// KeyChord represents a normalized single key token such as "i", "E", "<Enter>",
// "<S-Enter>", "<Esc>", "<Space>", "<C-n>", or "<Cmd-b>".
type KeyChord string

// KeyEvent carries both the OS-translated logical key and the hardware/ANSI
// physical key so users with OS-level Colemak/AHK layouts can choose MatchMode.
type KeyEvent struct {
	LogicalKey  string
	PhysicalKey string
	Shift       bool
	Ctrl        bool
	Alt         bool
	Cmd         bool
}

// NormalizeKey converts platform-neutral key metadata into canonical KeyChord notation.
// cmdMod represents Command on macOS and Ctrl on Windows/Linux (<Cmd-...>).
func NormalizeKey(key string, shift, alt, cmdMod bool) KeyChord {
	return NormalizeKeyWithCtrl(key, shift, false, alt, cmdMod)
}

// NormalizeKeyWithCtrl converts key metadata into canonical KeyChord notation,
// preserving explicit Control modifiers (<C-...>) separately from <Cmd-...> when ctrl is true.
func NormalizeKeyWithCtrl(key string, shift, ctrl, alt, cmdMod bool) KeyChord {
	key = normalizeRawKeyCode(key)
	if key == "" {
		return ""
	}
	if key == " " {
		key = "Space"
	}
	// Single printable letter without Ctrl/Cmd/Alt preserves case for Shift (e.g. E, U, J, K).
	if len(key) == 1 && !ctrl && !cmdMod && !alt {
		if shift {
			return KeyChord(strings.ToUpper(key))
		}
		return KeyChord(key)
	}
	if len(key) == 1 && (ctrl || cmdMod || alt) {
		key = strings.ToLower(key)
	}

	var parts []string
	if cmdMod {
		parts = append(parts, "Cmd")
	}
	if ctrl {
		parts = append(parts, "C")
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
	return KeyChord(canonicalizeSpecialToken("<" + strings.Join(parts, "-") + ">"))
}

func normalizeRawKeyCode(key string) string {
	// Support W3C/HID physical scan names ("KeyA".."KeyZ", "Digit0".."Digit9", punctuation).
	if len(key) == 4 && strings.HasPrefix(key, "Key") && key[3] >= 'A' && key[3] <= 'Z' {
		return strings.ToLower(key[3:])
	}
	if len(key) == 6 && strings.HasPrefix(key, "Digit") && key[5] >= '0' && key[5] <= '9' {
		return key[5:]
	}
	switch key {
	case "Comma":
		return ","
	case "Period":
		return "."
	case "Slash":
		return "/"
	case "Semicolon":
		return ";"
	case "Quote":
		return "'"
	case "BracketLeft":
		return "["
	case "BracketRight":
		return "]"
	case "Backslash":
		return "\\"
	case "Minus":
		return "-"
	case "Equal":
		return "="
	case "Backquote":
		return "`"
	case "ArrowUp":
		return "Up"
	case "ArrowDown":
		return "Down"
	case "ArrowLeft":
		return "Left"
	case "ArrowRight":
		return "Right"
	}
	if spec, ok := canonicalSpecialKeyName(key); ok {
		return spec
	}
	return key
}

func shiftANSIPhysicalKey(normKey string) (string, bool) {
	switch normKey {
	case "1":
		return "!", true
	case "2":
		return "@", true
	case "3":
		return "#", true
	case "4":
		return "$", true
	case "5":
		return "%", true
	case "6":
		return "^", true
	case "7":
		return "&", true
	case "8":
		return "*", true
	case "9":
		return "(", true
	case "0":
		return ")", true
	case ";":
		return ":", true
	case "/":
		return "?", true
	case "[":
		return "{", true
	case "]":
		return "}", true
	case "-":
		return "_", true
	case "=":
		return "+", true
	case ",":
		return "<", true
	case ".":
		return ">", true
	case "'":
		return "\"", true
	case "`":
		return "~", true
	case "\\":
		return "|", true
	default:
		return "", false
	}
}

type bindingKey struct {
	mode    Mode
	context Context
	seq     string
}

type sourceMeta struct {
	file string
	line int
	col  int
}

type bindingRuleWithMeta struct {
	rule   BindingRule
	meta   sourceMeta
	source BindingSource
}

type compiledBinding struct {
	mode        Mode
	context     Context
	seq         string
	tokens      []string
	actionID    string
	args        map[string]string
	pipeline    []ActionStep
	rhs         string
	rhsTokens   []string
	remap       bool
	unbound     bool
	description string
	meta        sourceMeta
	source      BindingSource
}

func (b compiledBinding) primaryActionID() string {
	if b.actionID != "" {
		return b.actionID
	}
	if len(b.pipeline) > 0 {
		return b.pipeline[0].Action
	}
	return ""
}

type bindingTable struct {
	entries map[bindingKey]compiledBinding
	byMode  map[Mode][]bindingKey
}

func newBindingTable() *bindingTable {
	return &bindingTable{
		entries: make(map[bindingKey]compiledBinding, 64),
		byMode:  make(map[Mode][]bindingKey, 9),
	}
}

func buildBindingTable(preset Preset, leader string, builtinPlugin, app, toml, userPlugin []bindingRuleWithMeta) *bindingTable {
	t := newBindingTable()
	for _, rule := range BuiltinPresetRules(preset) {
		t.apply(rule, leader, sourceMeta{}, SourcePreset)
	}
	for _, item := range builtinPlugin {
		t.apply(item.rule, leader, item.meta, SourceBuiltinPlugin)
	}
	for _, item := range app {
		t.apply(item.rule, leader, item.meta, SourceApp)
	}
	for _, item := range toml {
		t.apply(item.rule, leader, item.meta, SourceTOML)
	}
	for _, item := range userPlugin {
		t.apply(item.rule, leader, item.meta, SourcePlugin)
	}
	return t
}

func buildBaseCanonicalTable(preset Preset, leader string) *bindingTable {
	if !IsValidPreset(preset) {
		preset = PresetQwertyHJKL
	}
	t := newBindingTable()
	for _, rule := range BuiltinPresetRules(preset) {
		t.apply(rule, leader, sourceMeta{}, SourcePreset)
	}
	return t
}

func compatContext(ctx Context) Context {
	switch ctx {
	case CtxTimeline:
		return CtxChat
	case CtxChat:
		return CtxTimeline
	default:
		return ""
	}
}

func contextInScope(entryCtx, activeCtx Context) bool {
	if entryCtx == activeCtx || entryCtx == CtxGlobal {
		return true
	}
	if compat := compatContext(activeCtx); compat != "" && entryCtx == compat {
		return true
	}
	return false
}

// HasContextOverlap reports whether bindings declared in contexts a and b can
// simultaneously apply to the same UI focus scope (accounting for CtxGlobal and
// CtxChat <-> CtxTimeline compatibility).
func HasContextOverlap(a, b Context) bool {
	if a == "" {
		a = CtxGlobal
	}
	if b == "" {
		b = CtxGlobal
	}
	if a == b || a == CtxGlobal || b == CtxGlobal {
		return true
	}
	if compat := compatContext(a); compat != "" && compat == b {
		return true
	}
	return false
}

func (t *bindingTable) apply(rule BindingRule, leader string, meta sourceMeta, source BindingSource) {
	ctx := rule.Context
	if ctx == "" {
		ctx = CtxGlobal
	}
	tokens := normalizeChordTokens(splitChordSequence(rule.Sequence), leader)
	if len(tokens) == 0 {
		return
	}
	full := strings.Join(tokens, "")
	key := bindingKey{mode: rule.Mode, context: ctx, seq: full}
	if _, exists := t.entries[key]; !exists {
		t.byMode[rule.Mode] = append(t.byMode[rule.Mode], key)
	}

	var rhsTokens []string
	if rule.RHS != "" {
		rhsTokens = normalizeChordTokens(splitChordSequence(rule.RHS), leader)
	}
	if source == "" {
		source = SourceApp
	}

	t.entries[key] = compiledBinding{
		mode:        rule.Mode,
		context:     ctx,
		seq:         full,
		tokens:      tokens,
		actionID:    rule.ActionID,
		args:        cloneStringMap(rule.Args),
		pipeline:    clonePipeline(rule.Pipeline),
		rhs:         rule.RHS,
		rhsTokens:   rhsTokens,
		remap:       rule.Remap,
		unbound:     rule.Unbind,
		description: rule.Description,
		meta:        meta,
		source:      source,
	}
}

func (t *bindingTable) lookup(mode Mode, activeCtx Context, seq string) (compiledBinding, bool) {
	if t == nil || seq == "" {
		return compiledBinding{}, false
	}
	if activeCtx != "" && activeCtx != CtxGlobal {
		if entry, exists := t.entries[bindingKey{mode: mode, context: activeCtx, seq: seq}]; exists {
			if entry.unbound {
				return compiledBinding{}, false
			}
			return entry, true
		}
		if compat := compatContext(activeCtx); compat != "" {
			if entry, exists := t.entries[bindingKey{mode: mode, context: compat, seq: seq}]; exists {
				if entry.unbound {
					return compiledBinding{}, false
				}
				return entry, true
			}
		}
	}
	if entry, exists := t.entries[bindingKey{mode: mode, context: CtxGlobal, seq: seq}]; exists {
		if entry.unbound {
			return compiledBinding{}, false
		}
		return entry, true
	}
	return compiledBinding{}, false
}

func (t *bindingTable) lookupExact(mode Mode, ctx Context, seq string) (compiledBinding, bool) {
	if t == nil || seq == "" {
		return compiledBinding{}, false
	}
	if ctx == "" {
		ctx = CtxGlobal
	}
	if entry, exists := t.entries[bindingKey{mode: mode, context: ctx, seq: seq}]; exists {
		if entry.unbound {
			return compiledBinding{}, false
		}
		return entry, true
	}
	return compiledBinding{}, false
}

func (t *bindingTable) isPrefix(mode Mode, activeCtx Context, prefixSeq string) bool {
	if t == nil || prefixSeq == "" {
		return false
	}
	pTokens := splitChordSequence(prefixSeq)
	if len(pTokens) == 0 {
		return false
	}
	seen := make(map[string]struct{}, 16)
	for _, k := range t.byMode[mode] {
		if !contextInScope(k.context, activeCtx) {
			continue
		}
		if _, dup := seen[k.seq]; dup {
			continue
		}
		seen[k.seq] = struct{}{}
		entry, ok := t.lookup(mode, activeCtx, k.seq)
		if !ok {
			continue
		}
		if len(entry.tokens) > len(pTokens) && tokensHavePrefix(entry.tokens, pTokens) {
			return true
		}
	}
	return false
}

func (t *bindingTable) hasMatchOrPrefix(mode Mode, activeCtx Context, seq string) bool {
	if _, ok := t.lookup(mode, activeCtx, seq); ok {
		return true
	}
	return t.isPrefix(mode, activeCtx, seq)
}

func detectRemapCycles(t *bindingTable, defaultFile string) []Diagnostic {
	if t == nil {
		return nil
	}
	if defaultFile == "" {
		defaultFile = "keymap.toml"
	}

	modes := []Mode{
		ModeNormal, ModeInsert, ModeVisual, ModeOpPending,
		ModeCommand, ModePicker, ModeTerminal, ModeDiffNote, ModeOverlay,
	}
	seenModes := make(map[Mode]bool, len(modes))
	for _, m := range modes {
		seenModes[m] = true
	}
	for m := range t.byMode {
		if !seenModes[m] {
			modes = append(modes, m)
		}
	}

	var diags []Diagnostic
	reported := make(map[string]bool)

	for _, mode := range modes {
		keys := t.byMode[mode]
		if len(keys) == 0 {
			continue
		}
		ctxList := []Context{CtxGlobal}
		seenCtx := map[Context]bool{CtxGlobal: true}
		for _, k := range keys {
			if !seenCtx[k.context] {
				seenCtx[k.context] = true
				ctxList = append(ctxList, k.context)
			}
			if compat := compatContext(k.context); compat != "" && !seenCtx[compat] {
				seenCtx[compat] = true
				ctxList = append(ctxList, compat)
			}
		}

		for _, scopeCtx := range ctxList {
			var nodes []string
			seenNode := make(map[string]bool, len(keys))
			for _, k := range keys {
				if !contextInScope(k.context, scopeCtx) {
					continue
				}
				if seenNode[k.seq] {
					continue
				}
				seenNode[k.seq] = true
				if entry, ok := t.lookup(mode, scopeCtx, k.seq); ok && entry.rhs != "" && entry.remap {
					nodes = append(nodes, k.seq)
				}
			}
			if len(nodes) == 0 {
				continue
			}

			color := make(map[string]int, len(nodes))
			var stack []string
			stackIdx := make(map[string]int, len(nodes))

			var dfs func(u string)
			dfs = func(u string) {
				color[u] = 1
				stackIdx[u] = len(stack)
				stack = append(stack, u)

				entry, ok := t.lookup(mode, scopeCtx, u)
				if ok && entry.rhs != "" && entry.remap {
					targets := rhsRemapTargets(t, mode, scopeCtx, entry.rhsTokens)
					for _, v := range targets {
						switch color[v] {
						case 0:
							if vEntry, vOK := t.lookup(mode, scopeCtx, v); vOK && vEntry.rhs != "" && vEntry.remap {
								dfs(v)
							}
						case 1:
							start := stackIdx[v]
							chain := make([]string, 0, len(stack)-start+1)
							chain = append(chain, stack[start:]...)
							chain = append(chain, v)
							sig := string(mode) + ":" + canonicalCycleSignature(stack[start:])
							if !reported[sig] {
								reported[sig] = true
								meta := pickCycleMeta(t, mode, scopeCtx, stack[start:], defaultFile)
								diags = append(diags, Diagnostic{
									File:    meta.file,
									Line:    meta.line,
									Column:  meta.col,
									Code:    "ERR_REMAP_CYCLE",
									Message: fmt.Sprintf("remap cycle detected in %s (%s): %s", mode, scopeCtx, strings.Join(chain, " -> ")),
								})
							}
						}
					}
				}

				stack = stack[:len(stack)-1]
				delete(stackIdx, u)
				color[u] = 2
			}

			for _, n := range nodes {
				if color[n] == 0 {
					dfs(n)
				}
			}
		}
	}

	return diags
}

func rhsRemapTargets(t *bindingTable, mode Mode, ctx Context, rhsTokens []string) []string {
	var targets []string
	seqBuf := ""
	innerCount := 0
	isCount := isCountCapableMode(mode)

	for _, tok := range rhsTokens {
		if isCount && seqBuf == "" {
			if len(tok) == 1 && tok[0] >= '1' && tok[0] <= '9' {
				innerCount = accumulateCount(innerCount, int(tok[0]-'0'))
				continue
			}
			if tok == "0" && innerCount > 0 {
				innerCount = accumulateCount(innerCount, 0)
				continue
			}
		}

		cand := seqBuf + tok
		if _, ok := t.lookup(mode, ctx, cand); ok {
			targets = append(targets, cand)
			seqBuf = ""
			innerCount = 0
			continue
		}
		if t.isPrefix(mode, ctx, cand) {
			seqBuf = cand
			continue
		}
		seqBuf = ""
		innerCount = 0
	}
	return targets
}

func canonicalCycleSignature(cycleNodes []string) string {
	if len(cycleNodes) == 0 {
		return ""
	}
	bestIdx := 0
	for i := 1; i < len(cycleNodes); i++ {
		if cycleNodes[i] < cycleNodes[bestIdx] {
			bestIdx = i
		}
	}
	rotated := make([]string, 0, len(cycleNodes))
	rotated = append(rotated, cycleNodes[bestIdx:]...)
	rotated = append(rotated, cycleNodes[:bestIdx]...)
	return strings.Join(rotated, "->")
}

func pickCycleMeta(t *bindingTable, mode Mode, ctx Context, cycleNodes []string, defaultFile string) sourceMeta {
	best := sourceMeta{file: defaultFile, line: 1, col: 1}
	for _, seq := range cycleNodes {
		if entry, ok := t.lookup(mode, ctx, seq); ok && entry.meta.line > 0 {
			best = entry.meta
			if best.file == "" {
				best.file = defaultFile
			}
			if best.col <= 0 {
				best.col = 1
			}
		}
	}
	return best
}

// Engine manages modal state, 5-layer preset/plugin/app/TOML bindings, counts,
// remaps, pipelines, lifecycle hooks, and IME policy.
type Engine struct {
	registry              *ActionRegistry
	mode                  Mode
	context               Context
	preset                Preset
	leader                string
	matchMode             MatchMode
	ctrlCmdFallback       bool
	whichKeyDelay         time.Duration
	whichKeyDelaySet      bool
	timeoutLen            time.Duration
	chordTimeout          time.Duration
	prefixKeepAlive       func(now time.Time) bool
	activeTable           *bindingTable
	baseTable             *bindingTable
	builtinPluginRules    []bindingRuleWithMeta
	appRules              []bindingRuleWithMeta
	tomlRules             []bindingRuleWithMeta
	pluginRules           []bindingRuleWithMeta
	pendingSeq            string
	pendingCount          int
	pendingSince          time.Time
	pendingExact          *compiledBinding
	pendingInsertText     string
	abortedInsertLiterals string
	lastErr               error
	rememberedIME         bool
	defaultSessionIME     bool
	sessionIME            map[string]bool
	activeTargetID        string
	tokenPrefix           string
	diagnostics           []Diagnostic
	onDiagnostics         func([]Diagnostic)
	hooks                 []HookRule
	hookListeners         []hookListenerEntry
	hookDepth             int
}

// NewEngine creates a modal Engine initialized to NORMAL mode and qwerty-hjkl.
func NewEngine(reg *ActionRegistry) *Engine {
	if reg == nil {
		reg = NewActionRegistry()
	}
	e := &Engine{
		registry:          reg,
		mode:              ModeNormal,
		context:           CtxChat,
		preset:            PresetQwertyHJKL,
		leader:            defaultLeaderKey,
		matchMode:         MatchLogical,
		whichKeyDelay:     250 * time.Millisecond,
		timeoutLen:        defaultTimeoutLen,
		chordTimeout:      900 * time.Millisecond,
		defaultSessionIME: true,
		sessionIME:        make(map[string]bool),
	}
	e.baseTable = buildBaseCanonicalTable(e.preset, e.leader)
	e.SetPreset(PresetQwertyHJKL)
	return e
}

func (e *Engine) clearPendingState() {
	e.pendingSeq = ""
	e.pendingCount = 0
	e.pendingSince = time.Time{}
	e.pendingExact = nil
	e.pendingInsertText = ""
}

// Registry returns the underlying ActionRegistry.
func (e *Engine) Registry() *ActionRegistry { return e.registry }

// Mode returns the active modal state.
func (e *Engine) Mode() Mode { return e.mode }

// SetMode switches the active modal state, clears partial chords/counts (preserving
// pendingCount when transitioning from ModeNormal into ModeOpPending), and emits
// HookModeChanged whenever the mode transitions.
func (e *Engine) SetMode(m Mode) {
	prev := e.mode
	e.mode = m
	e.pendingSeq = ""
	if !(prev == ModeNormal && m == ModeOpPending) {
		e.pendingCount = 0
	}
	e.pendingSince = time.Time{}
	e.pendingExact = nil
	e.pendingInsertText = ""
	if m != ModeInsert {
		e.tokenPrefix = ""
	}
	if prev != m {
		_ = e.EmitHook(HookModeChanged, map[string]string{
			"prev_mode": string(prev),
			"mode":      string(m),
			"context":   string(e.context),
		})
	}
}

// TimeoutLen returns the disambiguation timeout for dual exact+prefix bindings
// and ModeInsert multi-key chords (default 300ms).
func (e *Engine) TimeoutLen() time.Duration { return e.timeoutLen }

// SetTimeoutLen updates the disambiguation timeout duration.
func (e *Engine) SetTimeoutLen(d time.Duration) {
	if d < 0 {
		d = 0
	}
	e.timeoutLen = d
}

// PendingDeadline returns the expiration timestamp when a timeout-disambiguated
// prefix (either pendingExact != nil or an active ModeInsert prefix) is waiting;
// returns the zero time.Time otherwise.
func (e *Engine) PendingDeadline() time.Time {
	if e.pendingSeq == "" || e.pendingSince.IsZero() {
		return time.Time{}
	}
	if e.pendingExact != nil || e.mode == ModeInsert {
		return e.pendingSince.Add(e.timeoutLen)
	}
	return time.Time{}
}

// FlushExpiredPending checks whether PendingDeadline() has arrived at now.
// If pendingExact is waiting, it executes pendingExact and returns (act, "", true).
// If a ModeInsert chord prefix timed out (e.g. 'j' without 'k' for jk -> <Esc>),
// it clears pending state and returns ("", literal, true).
func (e *Engine) FlushExpiredPending(now time.Time) (actionID string, insertLiteral string, fired bool) {
	dl := e.PendingDeadline()
	if dl.IsZero() || now.Before(dl) {
		return "", "", false
	}
	if e.pendingExact != nil {
		exact := *e.pendingExact
		count := e.pendingCount
		e.clearPendingState()
		act, err := e.executeCompiledBinding(now, exact, count, 0)
		e.lastErr = err
		return act, "", true
	}
	if e.mode == ModeInsert {
		e.lastErr = nil
		lit := e.pendingInsertText
		if lit == "" {
			lit = e.pendingSeq
		}
		e.clearPendingState()
		return "", lit, true
	}
	return "", "", false
}

// DrainAbortedInsertLiterals returns and clears any buffered ModeInsert literal
// text recovered when an incomplete ModeInsert chord prefix aborted on a non-matching key.
func (e *Engine) DrainAbortedInsertLiterals() string {
	s := e.abortedInsertLiterals
	e.abortedInsertLiterals = ""
	return s
}

// SetCtrlCmdFallback enables or disables automatic fallback from <C-...> to <Cmd-...>
// when neither lookup nor isPrefix matches the explicit <C-...> sequence.
func (e *Engine) SetCtrlCmdFallback(on bool) {
	e.ctrlCmdFallback = on
}

// CtrlCmdFallback reports whether <C-...> -> <Cmd-...> fallback is enabled.
func (e *Engine) CtrlCmdFallback() bool {
	return e.ctrlCmdFallback
}

// PendingSeq returns the currently buffered incomplete chord sequence, if any.
func (e *Engine) PendingSeq() string { return e.pendingSeq }

// PendingCount returns the currently accumulated numeric count prefix (0 if none).
func (e *Engine) PendingCount() int { return e.pendingCount }

// PendingSince returns the timestamp when the current pending chord prefix
// began buffering, or the zero time.Time when no prefix is pending.
func (e *Engine) PendingSince() time.Time { return e.pendingSince }

// SetPrefixKeepAlive registers an optional host hook (e.g. from plugins/which-key)
// that keeps an active chord prefix alive past chordTimeout while returning true.
func (e *Engine) SetPrefixKeepAlive(fn func(now time.Time) bool) {
	e.prefixKeepAlive = fn
}

// WhichKeyDelay returns the configured delay before which-key hints activate
// (default 250ms, overridden by keymap.toml's which_key_delay_ms).
func (e *Engine) WhichKeyDelay() time.Duration {
	return e.whichKeyDelay
}

// SetWhichKeyDelay updates the delay before which-key hints activate.
func (e *Engine) SetWhichKeyDelay(d time.Duration) {
	if d < 0 {
		d = 0
	}
	e.whichKeyDelay = d
}

// HasConfigWhichKeyDelay reports whether keymap.toml explicitly specified which_key_delay_ms.
func (e *Engine) HasConfigWhichKeyDelay() bool {
	return e.whichKeyDelaySet
}

// NormalizeSequence expands <Leader> and canonicalizes all chord tokens in seq
// using the Engine's active leader key.
func (e *Engine) NormalizeSequence(seq string) string {
	leader := e.leader
	if leader == "" {
		leader = defaultLeaderKey
	}
	tokens := normalizeChordTokens(splitChordSequence(seq), leader)
	if len(tokens) == 0 {
		return ""
	}
	return strings.Join(tokens, "")
}

// SplitSequence splits a key chord sequence into raw tokens (such as "<Leader>",
// "<C-w>", "g", "g") without expanding <Leader>.
func SplitSequence(seq string) []string {
	return splitChordSequence(seq)
}

// CanonicalizeToken normalizes a single chord token (such as "<esc>", "<c-n>",
// "<S-j>", or " ") into canonical KeyChord notation.
func CanonicalizeToken(tok string) string {
	return canonicalizeSpecialToken(tok)
}

// ClearPending resets any incomplete buffered chord sequence and numeric count.
func (e *Engine) ClearPending() {
	e.clearPendingState()
}

// LastError returns the most recent action or pipeline execution error, if any.
func (e *Engine) LastError() error { return e.lastErr }

// Leader returns the normalized <Leader> key chord (default "<Space>").
func (e *Engine) Leader() string { return e.leader }

// SetLeader updates the <Leader> key sequence and rebuilds active bindings.
func (e *Engine) SetLeader(leader string) {
	norm := normalizeLeader(leader)
	e.leader = norm
	e.clearPendingState()
	e.baseTable = buildBaseCanonicalTable(e.preset, e.leader)
	e.activeTable = buildBindingTable(e.preset, e.leader, e.builtinPluginRules, e.appRules, e.tomlRules, e.pluginRules)
}

// MatchMode returns the active KeyEvent matching mode (MatchLogical or MatchPhysical).
func (e *Engine) MatchMode() MatchMode { return e.matchMode }

// SetMatchMode configures whether DispatchEvent prefers LogicalKey or PhysicalKey.
func (e *Engine) SetMatchMode(m MatchMode) {
	if m == "" {
		m = MatchLogical
	}
	if IsValidMatchMode(m) {
		e.matchMode = m
	}
}

func makeBindingRulesWithMeta(rules []BindingRule, file string, source BindingSource) []bindingRuleWithMeta {
	if len(rules) == 0 {
		return nil
	}
	out := make([]bindingRuleWithMeta, len(rules))
	for i, r := range rules {
		cloned := cloneBindingRule(r)
		if cloned.Context == "" {
			cloned.Context = CtxGlobal
		}
		out[i] = bindingRuleWithMeta{
			rule:   cloned,
			meta:   sourceMeta{file: file, line: i + 1, col: 1},
			source: source,
		}
	}
	return out
}

// SetBuiltinPluginBindings replaces Layer 2 (built-in ported plugin defaults,
// e.g. plugins/flash and plugins/which-key) strictly above Preset (Layer 1) and
// below App (Layer 3), TOML (Layer 4), and User Plugins (Layer 5).
// Candidate rules that introduce a remap cycle are rejected atomically.
func (e *Engine) SetBuiltinPluginBindings(rules []BindingRule) {
	candRules := makeBindingRulesWithMeta(rules, "builtin_plugin", SourceBuiltinPlugin)
	if e.leader == "" {
		e.leader = defaultLeaderKey
	}
	if e.baseTable == nil {
		e.baseTable = buildBaseCanonicalTable(e.preset, e.leader)
	}
	candActive := buildBindingTable(e.preset, e.leader, candRules, e.appRules, e.tomlRules, e.pluginRules)
	if cycleDiags := detectRemapCycles(candActive, "builtin_plugin"); len(cycleDiags) > 0 {
		e.SetDiagnostics(cycleDiags)
		return
	}
	e.builtinPluginRules = candRules
	e.clearPendingState()
	e.activeTable = candActive
	if len(e.diagnostics) > 0 && e.diagnostics[0].File == "builtin_plugin" {
		e.SetDiagnostics(nil)
	}
}

// SetAppBindings replaces Layer 3 (application default bindings) cleanly while
// preserving Preset (Layer 1), Built-in Plugins (Layer 2), TOML (Layer 4), and
// User Plugins (Layer 5). Candidate rules that introduce a remap cycle are
// rejected atomically.
func (e *Engine) SetAppBindings(rules []BindingRule) {
	candRules := makeBindingRulesWithMeta(rules, "app", SourceApp)
	if e.leader == "" {
		e.leader = defaultLeaderKey
	}
	if e.baseTable == nil {
		e.baseTable = buildBaseCanonicalTable(e.preset, e.leader)
	}
	candActive := buildBindingTable(e.preset, e.leader, e.builtinPluginRules, candRules, e.tomlRules, e.pluginRules)
	if cycleDiags := detectRemapCycles(candActive, "app"); len(cycleDiags) > 0 {
		e.SetDiagnostics(cycleDiags)
		return
	}
	e.appRules = candRules
	e.clearPendingState()
	e.activeTable = candActive
	if len(e.diagnostics) > 0 && e.diagnostics[0].File == "app" {
		e.SetDiagnostics(nil)
	}
}

// BindRule appends a programmatic BindingRule to Layer 3 (appRules) while
// preserving the 5-layer precedence stack (Preset < BuiltinPlugin < App < TOML < Plugin).
func (e *Engine) BindRule(rule BindingRule) {
	cloned := cloneBindingRule(rule)
	if cloned.Context == "" {
		cloned.Context = CtxGlobal
	}
	if e.leader == "" {
		e.leader = defaultLeaderKey
	}
	item := bindingRuleWithMeta{rule: cloned, source: SourceApp}
	e.appRules = append(e.appRules, item)
	if e.activeTable == nil || len(e.tomlRules) > 0 || len(e.pluginRules) > 0 {
		e.activeTable = buildBindingTable(e.preset, e.leader, e.builtinPluginRules, e.appRules, e.tomlRules, e.pluginRules)
		return
	}
	e.activeTable.apply(cloned, e.leader, sourceMeta{}, SourceApp)
}

// SetPluginBindings replaces Layer 5 (user Lua plugin bindings) cleanly while
// preserving Layers 1..4 (Preset < BuiltinPlugin < App < TOML < Plugin).
// If the candidate plugin rules introduce any remap cycle, they are rejected and
// ERR_REMAP_CYCLE diagnostics are recorded without mutating activeTable.
func (e *Engine) SetPluginBindings(rules []BindingRule) {
	candPluginRules := makeBindingRulesWithMeta(rules, "plugin", SourcePlugin)
	if e.leader == "" {
		e.leader = defaultLeaderKey
	}
	if e.baseTable == nil {
		e.baseTable = buildBaseCanonicalTable(e.preset, e.leader)
	}
	candActive := buildBindingTable(e.preset, e.leader, e.builtinPluginRules, e.appRules, e.tomlRules, candPluginRules)
	if cycleDiags := detectRemapCycles(candActive, "plugin"); len(cycleDiags) > 0 {
		e.SetDiagnostics(cycleDiags)
		return
	}
	e.pluginRules = candPluginRules
	e.clearPendingState()
	e.activeTable = candActive
	if len(e.diagnostics) > 0 && e.diagnostics[0].File == "plugin" {
		e.SetDiagnostics(nil)
	}
}

func (e *Engine) compiledToEffective(entry compiledBinding) EffectiveBinding {
	desc := entry.description
	if desc == "" && e.registry != nil {
		if actID := entry.primaryActionID(); actID != "" {
			desc = e.registry.Description(actID)
		}
	}
	var tokens []string
	if len(entry.tokens) > 0 {
		tokens = make([]string, len(entry.tokens))
		copy(tokens, entry.tokens)
	}
	return EffectiveBinding{
		Mode:        entry.mode,
		Context:     entry.context,
		Sequence:    entry.seq,
		Tokens:      tokens,
		ActionID:    entry.actionID,
		Args:        cloneStringMap(entry.args),
		Pipeline:    clonePipeline(entry.pipeline),
		RHS:         entry.rhs,
		Remap:       entry.remap,
		Description: desc,
		CustomDesc:  entry.description != "" && (entry.source == SourceTOML || entry.source == SourcePlugin),
		Source:      entry.source,
	}
}

func (e *Engine) effectiveBindingsFromTable(table *bindingTable) []EffectiveBinding {
	if table == nil {
		return nil
	}
	out := make([]EffectiveBinding, 0, len(table.entries))
	for _, entry := range table.entries {
		if entry.unbound {
			continue
		}
		out = append(out, e.compiledToEffective(entry))
	}
	if len(out) == 0 {
		return nil
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Mode != out[j].Mode {
			return out[i].Mode < out[j].Mode
		}
		if out[i].Context != out[j].Context {
			return out[i].Context < out[j].Context
		}
		return out[i].Sequence < out[j].Sequence
	})
	return out
}

// EffectiveBindings returns all active (non-unbound) bindings in Engine's active
// table sorted deterministically by Mode, Context, and Sequence.
func (e *Engine) EffectiveBindings() []EffectiveBinding {
	return e.effectiveBindingsFromTable(e.activeTable)
}

// DefaultBindings returns all active (non-unbound) bindings built from Layers
// 1+2+3 ONLY (Preset + BuiltinPlugin + App, excluding TOML and user plugins),
// sorted deterministically by Mode, Context, and Sequence.
func (e *Engine) DefaultBindings() []EffectiveBinding {
	leader := e.leader
	if leader == "" {
		leader = defaultLeaderKey
	}
	t := buildBindingTable(e.preset, leader, e.builtinPluginRules, e.appRules, nil, nil)
	return e.effectiveBindingsFromTable(t)
}

// TOMLRules returns a deep-cloned slice of the user keymap.toml rules loaded in
// Layer 4 (including explicit Unbind: true rules).
func (e *Engine) TOMLRules() []BindingRule {
	if len(e.tomlRules) == 0 {
		return nil
	}
	out := make([]BindingRule, len(e.tomlRules))
	for i, item := range e.tomlRules {
		out[i] = cloneBindingRule(item.rule)
	}
	return out
}

// ActiveBindingsInScope returns deduplicated active (non-unbound) bindings
// visible in (mode, ctx) by resolving ctx -> compatContext(ctx) -> CtxGlobal,
// sorted deterministically by Sequence.
func (e *Engine) ActiveBindingsInScope(mode Mode, ctx Context) []EffectiveBinding {
	if e.activeTable == nil {
		return nil
	}
	if ctx == "" {
		ctx = CtxGlobal
	}
	keys := e.activeTable.byMode[mode]
	if len(keys) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(keys))
	out := make([]EffectiveBinding, 0, len(keys))
	for _, k := range keys {
		if !contextInScope(k.context, ctx) {
			continue
		}
		if _, dup := seen[k.seq]; dup {
			continue
		}
		seen[k.seq] = struct{}{}
		entry, ok := e.activeTable.lookup(mode, ctx, k.seq)
		if !ok {
			continue
		}
		out = append(out, e.compiledToEffective(entry))
	}
	if len(out) == 0 {
		return nil
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Sequence < out[j].Sequence
	})
	return out
}

// FindConflicts returns all active effective bindings in mode whose context
// overlaps ctx (HasContextOverlap(eb.Context, ctx)) and whose normalized token
// sequence equals, is a strict prefix of, or has seq as a strict prefix.
func (e *Engine) FindConflicts(mode Mode, ctx Context, seq string) []EffectiveBinding {
	if e.activeTable == nil {
		return nil
	}
	leader := e.leader
	if leader == "" {
		leader = defaultLeaderKey
	}
	normTokens := normalizeChordTokens(splitChordSequence(seq), leader)
	if len(normTokens) == 0 {
		return nil
	}
	if ctx == "" {
		ctx = CtxGlobal
	}
	all := e.EffectiveBindings()
	var conflicts []EffectiveBinding
	for _, eb := range all {
		if eb.Mode != mode || len(eb.Tokens) == 0 {
			continue
		}
		if !HasContextOverlap(eb.Context, ctx) {
			continue
		}
		if tokensHavePrefix(eb.Tokens, normTokens) || tokensHavePrefix(normTokens, eb.Tokens) {
			conflicts = append(conflicts, eb)
		}
	}
	if len(conflicts) == 0 {
		return nil
	}
	return conflicts
}

// ResolveEntryDescription resolves a human-readable label for eb using the
// binding's own Description, falling back to ActionRegistry.Description(primaryAction),
// then primaryAction, then "→ " + eb.RHS.
func (e *Engine) ResolveEntryDescription(eb EffectiveBinding) string {
	if eb.Description != "" {
		return eb.Description
	}
	primaryAction := eb.ActionID
	if primaryAction == "" && len(eb.Pipeline) > 0 {
		primaryAction = eb.Pipeline[0].Action
	}
	if primaryAction != "" && e.registry != nil {
		if desc := e.registry.Description(primaryAction); desc != "" {
			return desc
		}
	}
	if primaryAction != "" {
		return primaryAction
	}
	if eb.RHS != "" {
		return "→ " + eb.RHS
	}
	return ""
}

// BindingsForAction returns the deduplicated list of human-readable key sequences
// that trigger actionID in the current active binding table.
func (e *Engine) BindingsForAction(actionID string) []string {
	if actionID == "" || e.activeTable == nil {
		return nil
	}
	all := e.EffectiveBindings()
	seen := make(map[string]struct{}, 4)
	var prioritized, rest []string

	matchesAction := func(eb EffectiveBinding) bool {
		if eb.ActionID == actionID {
			return true
		}
		for _, step := range eb.Pipeline {
			if step.Action == actionID {
				return true
			}
		}
		if eb.RHS != "" {
			table := e.baseTable
			if eb.Remap {
				table = e.activeTable
			}
			if table != nil {
				rhsNorm := strings.Join(normalizeChordTokens(splitChordSequence(eb.RHS), e.leader), "")
				if target, ok := table.lookup(eb.Mode, eb.Context, rhsNorm); ok && target.primaryActionID() == actionID {
					return true
				}
			}
		}
		return false
	}

	for _, eb := range all {
		if !matchesAction(eb) {
			continue
		}
		if eb.Mode == e.mode && contextInScope(eb.Context, e.context) {
			if _, dup := seen[eb.Sequence]; !dup {
				seen[eb.Sequence] = struct{}{}
				prioritized = append(prioritized, eb.Sequence)
			}
		}
	}
	for _, eb := range all {
		if !matchesAction(eb) {
			continue
		}
		if _, dup := seen[eb.Sequence]; !dup {
			seen[eb.Sequence] = struct{}{}
			rest = append(rest, eb.Sequence)
		}
	}
	out := append(prioritized, rest...)
	if len(out) == 0 {
		return nil
	}
	return out
}

// Unbind masks or deletes a binding for (mode, ctx, seq) and cleanly updates prefixes.
func (e *Engine) Unbind(mode Mode, ctx Context, seq string) {
	e.BindRule(BindingRule{
		Mode:     mode,
		Context:  ctx,
		Sequence: seq,
		Unbind:   true,
	})
}

// ValidateRemapCycles inspects the active binding table for remap=true cycles.
func (e *Engine) ValidateRemapCycles() []Diagnostic {
	return detectRemapCycles(e.activeTable, "keymap.toml")
}

// HasActiveBinding reports whether chord is currently bound (or a multi-key prefix)
// in the active (Mode, Context) or (Mode, CtxGlobal) scope.
func (e *Engine) HasActiveBinding(chord KeyChord) bool {
	if chord == "" {
		return false
	}
	tokens := normalizeChordTokens(splitChordSequence(string(chord)), e.leader)
	if len(tokens) == 0 {
		return false
	}
	norm := strings.Join(tokens, "")
	_, _, exactOK, prefixOK := e.resolveCandidate(e.mode, e.context, norm)
	return exactOK || prefixOK
}

// Context returns the current UI focus context.
func (e *Engine) Context() Context { return e.context }

// SetContext updates the current UI focus context.
func (e *Engine) SetContext(ctx Context) {
	e.context = ctx
}

// Preset returns the active keymap preset.
func (e *Engine) Preset() Preset { return e.preset }

// SetPreset loads the declarative bindings for p (`qwerty-hjkl` or `colemak-neui`),
// preserving any layered built-in plugin, app, TOML, and user plugin rules on top.
func (e *Engine) SetPreset(p Preset) {
	e.preset = p
	e.clearPendingState()
	if e.leader == "" {
		e.leader = defaultLeaderKey
	}
	e.baseTable = buildBaseCanonicalTable(p, e.leader)
	e.activeTable = buildBindingTable(p, e.leader, e.builtinPluginRules, e.appRules, e.tomlRules, e.pluginRules)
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

// SetActiveTarget updates the active session/composer target ID used for per-session IME memory.
func (e *Engine) SetActiveTarget(targetID string) {
	e.activeTargetID = targetID
}

// ActiveTarget returns the active target ID used for per-session IME memory.
func (e *Engine) ActiveTarget() string {
	return e.activeTargetID
}

// SetTokenPrefix records the active composer token prefix at the caret for ASCII Guard checks.
func (e *Engine) SetTokenPrefix(prefix string) {
	e.tokenPrefix = prefix
}

// TokenPrefix returns the currently tracked composer token prefix.
func (e *Engine) TokenPrefix() string {
	return e.tokenPrefix
}

// SetDefaultSessionIME updates the fallback INSERT-mode IME state used for sessions
// that have not overridden IME via ToggleSessionIME (false when ime_mode = "always_off").
func (e *Engine) SetDefaultSessionIME(enabled bool) {
	e.defaultSessionIME = enabled
}

// DefaultSessionIME reports the fallback INSERT-mode IME preference.
func (e *Engine) DefaultSessionIME() bool {
	return e.defaultSessionIME
}

// SessionIME reports the remembered INSERT-mode IME preference for targetID (defaults to defaultSessionIME).
func (e *Engine) SessionIME(targetID string) bool {
	if targetID == "" {
		return e.defaultSessionIME
	}
	v, ok := e.sessionIME[targetID]
	if !ok {
		return e.defaultSessionIME
	}
	return v
}

// SetSessionIME stores the per-session INSERT-mode IME preference for targetID.
func (e *Engine) SetSessionIME(targetID string, enabled bool) {
	if targetID == "" {
		return
	}
	e.sessionIME[targetID] = enabled
	e.rememberedIME = enabled
}

// ToggleSessionIME flips the remembered INSERT-mode IME preference for targetID and returns the new value.
func (e *Engine) ToggleSessionIME(targetID string) bool {
	next := !e.SessionIME(targetID)
	if targetID != "" {
		e.sessionIME[targetID] = next
	}
	e.rememberedIME = next
	return next
}

// IsASCIIGuardActive reports whether INSERT mode is currently suppressing the OS IME
// because the user is typing an unclosed word-initial @file or /command token.
func (e *Engine) IsASCIIGuardActive() bool {
	return e.mode == ModeInsert && hasASCIIGuardPrefix(e.tokenPrefix)
}

func hasASCIIGuardPrefix(prefix string) bool {
	if len(prefix) == 0 {
		return false
	}
	if prefix[0] != '@' && prefix[0] != '/' {
		return false
	}
	return !strings.ContainsAny(prefix, " \t\r\n")
}

// EffectiveIME computes whether OS IME composition should be enabled for targetID
// given the current modal state and unclosed token prefix at the caret.
func (e *Engine) EffectiveIME(targetID, currentTokenPrefix string) bool {
	switch e.mode {
	case ModeInsert:
		if hasASCIIGuardPrefix(currentTokenPrefix) {
			return false
		}
		return e.SessionIME(targetID)
	case ModeCommand, ModePicker, ModeDiffNote, ModeTerminal:
		return true
	default:
		return false
	}
}

// InputMethodEnabled reports whether the OS IME should be active.
// In NORMAL / VISUAL / OP-PENDING modes, IME is disabled (`InputMethod(false)`)
// so single-letter modal commands bypass CJK composition. In INSERT mode, it obeys
// per-session IMEMemory and temporarily suppresses IME on unclosed `@` or `/` tokens.
func (e *Engine) InputMethodEnabled() bool {
	return e.EffectiveIME(e.activeTargetID, e.tokenPrefix)
}

// Diagnostics returns a copy of the active TOML/configuration validation diagnostics.
func (e *Engine) Diagnostics() []Diagnostic {
	if len(e.diagnostics) == 0 {
		return nil
	}
	out := make([]Diagnostic, len(e.diagnostics))
	copy(out, e.diagnostics)
	return out
}

// SetDiagnostics updates active configuration diagnostics and invokes any registered listener.
func (e *Engine) SetDiagnostics(diags []Diagnostic) {
	if len(diags) == 0 {
		e.diagnostics = nil
	} else {
		e.diagnostics = make([]Diagnostic, len(diags))
		copy(e.diagnostics, diags)
	}
	if e.onDiagnostics != nil {
		e.onDiagnostics(e.Diagnostics())
	}
}

// OnDiagnostics registers a callback notified whenever configuration diagnostics change.
func (e *Engine) OnDiagnostics(fn func([]Diagnostic)) {
	e.onDiagnostics = fn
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

// NormalizeChordEvent selects PhysicalKey (falling back to LogicalKey if empty)
// when MatchPhysical is active, or LogicalKey when MatchLogical is active,
// resolves shifted ANSI punctuation in physical mode, and normalizes modifiers
// into a canonical KeyChord.
func (e *Engine) NormalizeChordEvent(ev KeyEvent) KeyChord {
	rawKey := ev.LogicalKey
	shift := ev.Shift
	if e.matchMode == MatchPhysical && ev.PhysicalKey != "" {
		normPhys := normalizeRawKeyCode(ev.PhysicalKey)
		if shift && !ev.Ctrl && !ev.Alt && !ev.Cmd {
			if shiftedSym, ok := shiftANSIPhysicalKey(normPhys); ok {
				rawKey = shiftedSym
				shift = false
			} else {
				rawKey = normPhys
			}
		} else {
			rawKey = normPhys
		}
	} else if rawKey == "" {
		rawKey = ev.PhysicalKey
	}
	return NormalizeKeyWithCtrl(rawKey, shift, ev.Ctrl, ev.Alt, ev.Cmd)
}

// DispatchEvent selects PhysicalKey (falling back to LogicalKey if empty) when
// MatchPhysical is active, or LogicalKey when MatchLogical is active, normalizes
// modifiers into a KeyChord, and dispatches it.
func (e *Engine) DispatchEvent(now time.Time, ev KeyEvent) (string, bool) {
	return e.Dispatch(now, e.NormalizeChordEvent(ev))
}

// ExecutePipeline executes steps sequentially, cloning each step's Args map so
// static rule definitions are never mutated. Execution stops immediately and
// returns the error if any step returns a non-nil error.
func (e *Engine) ExecutePipeline(steps []ActionStep, extraArgs map[string]string) error {
	for _, step := range steps {
		args := make(map[string]string, len(extraArgs)+len(step.Args)+1)
		for k, v := range extraArgs {
			args[k] = v
		}
		for k, v := range step.Args {
			args[k] = v
		}
		if err := e.registry.Execute(step.Action, args); err != nil {
			return err
		}
	}
	return nil
}

func ctrlToCmdSeq(seq string) (string, bool) {
	if !strings.Contains(seq, "<C-") {
		return "", false
	}
	tokens := splitChordSequence(seq)
	changed := false
	for i, tok := range tokens {
		if strings.HasPrefix(tok, "<C-") {
			tokens[i] = "<Cmd-" + tok[3:]
			changed = true
		}
	}
	if !changed {
		return "", false
	}
	return strings.Join(tokens, ""), true
}

func (e *Engine) resolveCandidate(mode Mode, ctx Context, seq string) (string, compiledBinding, bool, bool) {
	if e.activeTable == nil || seq == "" {
		return seq, compiledBinding{}, false, false
	}
	entry, exactOK := e.activeTable.lookup(mode, ctx, seq)
	prefixOK := e.activeTable.isPrefix(mode, ctx, seq)
	if !exactOK && !prefixOK && e.ctrlCmdFallback {
		if alt, ok := ctrlToCmdSeq(seq); ok {
			altEntry, altExact := e.activeTable.lookup(mode, ctx, alt)
			altPrefix := e.activeTable.isPrefix(mode, ctx, alt)
			if altExact || altPrefix {
				return alt, altEntry, altExact, altPrefix
			}
		}
	}
	return seq, entry, exactOK, prefixOK
}

func (e *Engine) lookupExactCandidate(mode Mode, ctx Context, chord KeyChord) (compiledBinding, bool) {
	if e.activeTable == nil || chord == "" {
		return compiledBinding{}, false
	}
	tokens := normalizeChordTokens(splitChordSequence(string(chord)), e.leader)
	if len(tokens) == 0 {
		return compiledBinding{}, false
	}
	norm := strings.Join(tokens, "")
	if entry, ok := e.activeTable.lookupExact(mode, ctx, norm); ok {
		return entry, true
	}
	if e.ctrlCmdFallback {
		if alt, ok := ctrlToCmdSeq(norm); ok {
			if altEntry, altOK := e.activeTable.lookupExact(mode, ctx, alt); altOK {
				return altEntry, true
			}
		}
	}
	return compiledBinding{}, false
}

// LookupInContext resolves a single KeyChord strictly within (mode, ctx) without
// falling back to CtxGlobal and without mutating Engine's mode, context, or
// pending chord state. Useful for transient overlays such as CtxCompletion.
func (e *Engine) LookupInContext(mode Mode, ctx Context, chord KeyChord) (EffectiveBinding, bool) {
	entry, ok := e.lookupExactCandidate(mode, ctx, chord)
	if !ok {
		return EffectiveBinding{}, false
	}
	return e.compiledToEffective(entry), true
}

// DispatchInContext resolves and executes a single KeyChord strictly within
// (mode, ctx) without falling back to CtxGlobal and without mutating Engine's
// active mode, context, or pending chord state.
func (e *Engine) DispatchInContext(now time.Time, mode Mode, ctx Context, chord KeyChord) (actionID string, handled bool) {
	e.lastErr = nil
	entry, ok := e.lookupExactCandidate(mode, ctx, chord)
	if !ok {
		return "", false
	}
	act, err := e.executeCompiledBindingInContext(now, mode, ctx, entry, 0, 0)
	e.lastErr = err
	return act, true
}

func chordToInsertLiteral(normChord string) (string, bool) {
	if normChord == "<Space>" {
		return " ", true
	}
	if len(normChord) > 1 && strings.HasPrefix(normChord, "<") && strings.HasSuffix(normChord, ">") {
		return "", false
	}
	r, size := utf8.DecodeRuneInString(normChord)
	if r == utf8.RuneError || size == 0 || !unicode.IsPrint(r) {
		return "", false
	}
	return normChord, true
}

// Dispatch resolves a single KeyChord against (Mode, Context) -> (Mode, CtxGlobal),
// accumulating leading numeric counts in NORMAL/VISUAL/OP-PENDING and expanding
// noremap/remap RHS or multi-step pipelines.
func (e *Engine) Dispatch(now time.Time, chord KeyChord) (actionID string, handled bool) {
	e.lastErr = nil
	if chord == "" {
		return "", false
	}
	tokens := normalizeChordTokens(splitChordSequence(string(chord)), e.leader)
	if len(tokens) == 0 {
		return "", false
	}
	normChord := strings.Join(tokens, "")

	// Keep active prefixes alive while a host keep-alive hook (e.g. which-key popup)
	// is active, and never silently drop pendingExact or ModeInsert buffered literals
	// before FlushExpiredPending.
	if e.pendingSeq != "" && e.pendingExact == nil && e.mode != ModeInsert &&
		!e.pendingSince.IsZero() && now.Sub(e.pendingSince) > e.chordTimeout &&
		!(e.prefixKeepAlive != nil && e.prefixKeepAlive(now)) {
		e.clearPendingState()
	}

	// <Esc> clears pendingSeq and pendingCount in non-Insert modes unless completing
	// a chord such as <Esc><Esc> in ModeTerminal.
	if normChord == "<Esc>" && e.mode != ModeInsert && e.pendingExact == nil {
		_, _, escExact, escPrefix := e.resolveCandidate(e.mode, e.context, e.pendingSeq+normChord)
		if e.pendingSeq == "" || (!escExact && !escPrefix) {
			if e.pendingSeq != "" || e.pendingCount > 0 {
				e.clearPendingState()
				return "", true
			}
		}
	}

	// Leading count prefix [1-9][0-9]* in NORMAL, VISUAL, OP-PENDING when no partial chord is open.
	if isCountCapableMode(e.mode) && e.pendingSeq == "" {
		if len(normChord) == 1 && normChord[0] >= '1' && normChord[0] <= '9' {
			e.pendingCount = accumulateCount(e.pendingCount, int(normChord[0]-'0'))
			return "", true
		}
		if normChord == "0" && e.pendingCount > 0 {
			e.pendingCount = accumulateCount(e.pendingCount, 0)
			return "", true
		}
	}

	candidate := e.pendingSeq + normChord
	resolvedSeq, entry, exactOK, prefixOK := e.resolveCandidate(e.mode, e.context, candidate)
	if exactOK && prefixOK {
		entryCopy := entry
		e.pendingSeq = resolvedSeq
		e.pendingSince = now
		e.pendingExact = &entryCopy
		if e.mode == ModeInsert {
			if lit, ok := chordToInsertLiteral(normChord); ok {
				e.pendingInsertText += lit
			}
		}
		return "", true
	}
	if exactOK {
		count := e.pendingCount
		e.clearPendingState()
		act, err := e.executeCompiledBinding(now, entry, count, 0)
		e.lastErr = err
		return act, true
	}
	if prefixOK {
		e.pendingSeq = resolvedSeq
		e.pendingSince = now
		e.pendingExact = nil
		if e.mode == ModeInsert {
			if lit, ok := chordToInsertLiteral(normChord); ok {
				e.pendingInsertText += lit
			}
		}
		return "", true
	}

	// If an in-flight multi-key chord mismatched:
	//   1. When pendingExact != nil, execute pendingExact first, then re-dispatch chord!
	//   2. When in ModeInsert, recover aborted prefix literals (+ current literal if unbound)
	//      into DrainAbortedInsertLiterals() so fast typing never swallows characters.
	if e.pendingSeq != "" {
		if e.pendingExact != nil {
			exact := *e.pendingExact
			count := e.pendingCount
			e.clearPendingState()
			_, err := e.executeCompiledBinding(now, exact, count, 0)
			act2, ok2 := e.Dispatch(now, chord)
			if err != nil && e.lastErr == nil {
				e.lastErr = err
			}
			return act2, ok2
		}
		if e.mode == ModeInsert {
			abortedPrefix := e.pendingInsertText
			e.clearPendingState()
			e.abortedInsertLiterals += abortedPrefix
			_, _, newExact, newPrefix := e.resolveCandidate(e.mode, e.context, normChord)
			if newExact || newPrefix {
				return e.Dispatch(now, chord)
			}
			if lit, ok := chordToInsertLiteral(normChord); ok {
				e.abortedInsertLiterals += lit
			}
			return "", false
		}
		e.clearPendingState()
		return "", false
	}

	e.pendingCount = 0
	return "", false
}

func (e *Engine) executeCompiledBinding(now time.Time, entry compiledBinding, pendingCount int, depth int) (string, error) {
	return e.executeCompiledBindingInContext(now, e.mode, e.context, entry, pendingCount, depth)
}

func (e *Engine) executeCompiledBindingInContext(now time.Time, execMode Mode, execCtx Context, entry compiledBinding, pendingCount int, depth int) (string, error) {
	if depth > maxRemapDepth {
		e.SetDiagnostics([]Diagnostic{{
			File:    defaultIfEmpty(entry.meta.file, "keymap.toml"),
			Line:    max(1, entry.meta.line),
			Column:  max(1, entry.meta.col),
			Code:    "ERR_REMAP_CYCLE",
			Message: fmt.Sprintf("runtime remap depth exceeded (%d) expanding %q", maxRemapDepth, entry.seq),
		}})
		return "", ErrRemapDepthExceeded
	}

	if entry.rhs != "" {
		return e.feedRHSSequenceInContext(now, execMode, execCtx, entry.rhsTokens, pendingCount, !entry.remap, depth+1, entry.meta)
	}

	effectiveCount := 1
	if pendingCount > 0 {
		effectiveCount = pendingCount
	}
	countStr := strconv.Itoa(effectiveCount)

	if len(entry.pipeline) > 0 {
		var lastAct string
		for _, step := range entry.pipeline {
			args := cloneStringMap(step.Args)
			if args == nil {
				args = make(map[string]string, 1)
			}
			if pendingCount > 0 {
				args["count"] = countStr
			} else if _, has := args["count"]; !has {
				args["count"] = countStr
			}
			lastAct = step.Action
			if err := e.registry.Execute(step.Action, args); err != nil {
				return lastAct, err
			}
		}
		if entry.actionID != "" {
			return entry.actionID, nil
		}
		return lastAct, nil
	}

	if entry.actionID != "" {
		args := cloneStringMap(entry.args)
		if args == nil {
			args = make(map[string]string, 1)
		}
		if pendingCount > 0 {
			args["count"] = countStr
		} else if _, has := args["count"]; !has {
			args["count"] = countStr
		}
		err := e.registry.Execute(entry.actionID, args)
		return entry.actionID, err
	}

	return "", nil
}

func (e *Engine) feedRHSSequenceInContext(now time.Time, execMode Mode, execCtx Context, tokens []string, outerCount int, useBaseTable bool, depth int, meta sourceMeta) (string, error) {
	if depth > maxRemapDepth {
		e.SetDiagnostics([]Diagnostic{{
			File:    defaultIfEmpty(meta.file, "keymap.toml"),
			Line:    max(1, meta.line),
			Column:  max(1, meta.col),
			Code:    "ERR_REMAP_CYCLE",
			Message: fmt.Sprintf("runtime remap depth exceeded (%d)", maxRemapDepth),
		}})
		return "", ErrRemapDepthExceeded
	}

	table := e.activeTable
	if useBaseTable {
		table = e.baseTable
	}

	var lastAction string
	seqBuf := ""
	innerCount := 0

	for _, tok := range tokens {
		if isCountCapableMode(execMode) && seqBuf == "" {
			if len(tok) == 1 && tok[0] >= '1' && tok[0] <= '9' {
				innerCount = accumulateCount(innerCount, int(tok[0]-'0'))
				continue
			}
			if tok == "0" && innerCount > 0 {
				innerCount = accumulateCount(innerCount, 0)
				continue
			}
		}

		cand := seqBuf + tok
		if target, ok := table.lookup(execMode, execCtx, cand); ok {
			combined := combineCounts(outerCount, innerCount)
			outerCount = 0
			innerCount = 0
			seqBuf = ""
			act, err := e.executeCompiledBindingInContext(now, execMode, execCtx, target, combined, depth)
			if act != "" {
				lastAction = act
			}
			if err != nil {
				return lastAction, err
			}
			continue
		}
		if table.isPrefix(execMode, execCtx, cand) {
			seqBuf = cand
			continue
		}

		seqBuf = ""
		innerCount = 0
	}

	return lastAction, nil
}

func isCountCapableMode(m Mode) bool {
	return m == ModeNormal || m == ModeVisual || m == ModeOpPending
}

func accumulateCount(cur, digit int) int {
	next := cur*10 + digit
	if next > maxPendingCount {
		return maxPendingCount
	}
	return next
}

func combineCounts(outer, inner int) int {
	if outer > 0 && inner > 0 {
		prod := outer * inner
		if prod > maxPendingCount {
			return maxPendingCount
		}
		return prod
	}
	if outer > 0 {
		return outer
	}
	if inner > 0 {
		return inner
	}
	return 0
}

func normalizeLeader(leader string) string {
	if leader == "" || leader == " " {
		return defaultLeaderKey
	}
	tokens := splitChordSequence(leader)
	if len(tokens) == 0 {
		return defaultLeaderKey
	}
	out := make([]string, 0, len(tokens))
	for _, tok := range tokens {
		if strings.EqualFold(tok, "<leader>") {
			out = append(out, defaultLeaderKey)
			continue
		}
		out = append(out, canonicalizeSpecialToken(tok))
	}
	return strings.Join(out, "")
}

func normalizeChordTokens(tokens []string, leader string) []string {
	if len(tokens) == 0 {
		return nil
	}
	if leader == "" {
		leader = defaultLeaderKey
	}
	leaderTokens := splitChordSequence(leader)
	out := make([]string, 0, len(tokens))
	for _, tok := range tokens {
		if strings.EqualFold(tok, "<leader>") {
			for _, lt := range leaderTokens {
				out = append(out, canonicalizeSpecialToken(lt))
			}
			continue
		}
		out = append(out, canonicalizeSpecialToken(tok))
	}
	return out
}

func canonicalSpecialKeyName(raw string) (string, bool) {
	lower := strings.ToLower(raw)
	switch lower {
	case "space":
		return "Space", true
	case "esc", "escape":
		return "Esc", true
	case "enter", "cr", "return":
		return "Enter", true
	case "bs", "backspace":
		return "Backspace", true
	case "tab":
		return "Tab", true
	case "up", "arrowup":
		return "Up", true
	case "down", "arrowdown":
		return "Down", true
	case "left", "arrowleft":
		return "Left", true
	case "right", "arrowright":
		return "Right", true
	case "home":
		return "Home", true
	case "end":
		return "End", true
	case "pageup", "pgup":
		return "PageUp", true
	case "pagedown", "pgdn":
		return "PageDown", true
	case "del", "delete":
		return "Delete", true
	}
	if len(lower) >= 2 && len(lower) <= 3 && lower[0] == 'f' {
		if n, err := strconv.Atoi(lower[1:]); err == nil && n >= 1 && n <= 12 {
			return fmt.Sprintf("F%d", n), true
		}
	}
	return "", false
}

func canonicalizeSpecialToken(tok string) string {
	if tok == " " {
		return "<Space>"
	}
	if len(tok) < 3 || tok[0] != '<' || tok[len(tok)-1] != '>' {
		return tok
	}
	inner := tok[1 : len(tok)-1]
	if spec, ok := canonicalSpecialKeyName(inner); ok {
		return "<" + spec + ">"
	}

	// Canonicalize modifier prefixes (<c-x> -> <C-x>, <cmd-x> -> <Cmd-x>, <m-x>/<a-x> -> <A-x>, <S-j> -> J).
	if strings.Contains(inner, "-") {
		var modTokens []string
		var keyPart string
		if strings.HasSuffix(inner, "--") && len(inner) > 2 {
			modTokens = strings.Split(inner[:len(inner)-2], "-")
			keyPart = "-"
		} else {
			parts := strings.Split(inner, "-")
			modTokens = parts[:len(parts)-1]
			keyPart = parts[len(parts)-1]
		}

		var hasCmd, hasCtrl, hasAlt, hasShift bool
		validMods := len(modTokens) > 0
		for _, mod := range modTokens {
			switch strings.ToLower(mod) {
			case "cmd", "d":
				hasCmd = true
			case "c", "ctrl":
				hasCtrl = true
			case "a", "alt", "m", "meta":
				hasAlt = true
			case "s", "shift":
				hasShift = true
			default:
				validMods = false
			}
		}
		if validMods && keyPart != "" {
			if len(keyPart) == 1 && ((keyPart[0] >= 'a' && keyPart[0] <= 'z') || (keyPart[0] >= 'A' && keyPart[0] <= 'Z')) {
				if hasShift && !hasCmd && !hasCtrl && !hasAlt {
					return strings.ToUpper(keyPart)
				}
				keyPart = strings.ToLower(keyPart)
			} else if spec, ok := canonicalSpecialKeyName(keyPart); ok {
				keyPart = spec
			}
			var normParts []string
			if hasCmd {
				normParts = append(normParts, "Cmd")
			}
			if hasCtrl {
				normParts = append(normParts, "C")
			}
			if hasAlt {
				normParts = append(normParts, "A")
			}
			if hasShift {
				normParts = append(normParts, "S")
			}
			normParts = append(normParts, keyPart)
			return "<" + strings.Join(normParts, "-") + ">"
		}
	}

	return tok
}

func splitChordSequence(seq string) []string {
	var out []string
	for i := 0; i < len(seq); {
		if seq[i] == ' ' {
			out = append(out, "<Space>")
			i++
			continue
		}
		if seq[i] == '<' {
			end := strings.IndexByte(seq[i:], '>')
			if end > 0 {
				out = append(out, seq[i:i+end+1])
				i += end + 1
				continue
			}
		}
		// Advance by UTF-8 rune if non-ASCII single character appears.
		rSize := 1
		if seq[i] >= 0x80 {
			for rSize < len(seq)-i && (seq[i+rSize]&0xC0) == 0x80 {
				rSize++
			}
		}
		out = append(out, seq[i:i+rSize])
		i += rSize
	}
	return out
}

func tokensHavePrefix(tokens, prefix []string) bool {
	if len(tokens) < len(prefix) {
		return false
	}
	for i := range prefix {
		if tokens[i] != prefix[i] {
			return false
		}
	}
	return true
}

func cloneBindingRule(r BindingRule) BindingRule {
	return BindingRule{
		Mode:        r.Mode,
		Context:     r.Context,
		Sequence:    r.Sequence,
		ActionID:    r.ActionID,
		Args:        cloneStringMap(r.Args),
		Pipeline:    clonePipeline(r.Pipeline),
		RHS:         r.RHS,
		Remap:       r.Remap,
		Unbind:      r.Unbind,
		Description: r.Description,
	}
}

func cloneStringMap(m map[string]string) map[string]string {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func clonePipeline(steps []ActionStep) []ActionStep {
	if len(steps) == 0 {
		return nil
	}
	out := make([]ActionStep, len(steps))
	for i, s := range steps {
		out[i] = ActionStep{
			Action: s.Action,
			Args:   cloneStringMap(s.Args),
		}
	}
	return out
}

func defaultIfEmpty(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}
