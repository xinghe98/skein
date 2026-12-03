package vim

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	maxRemapDepth    = 16
	maxHookDepth     = 8
	maxPendingCount  = 999999
	defaultLeaderKey = "<Space>"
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

// FlashTarget represents a single Flash jump match and its conflict-free label.
type FlashTarget struct {
	SourceID   string
	ByteOffset int
	MatchLen   int
	Label      string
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
	// Support W3C/HID physical scan names ("KeyA".."KeyZ", "Digit0".."Digit9") seamlessly.
	if len(key) == 4 && strings.HasPrefix(key, "Key") && key[3] >= 'A' && key[3] <= 'Z' {
		return strings.ToLower(key[3:])
	}
	if len(key) == 6 && strings.HasPrefix(key, "Digit") && key[5] >= '0' && key[5] <= '9' {
		return key[5:]
	}
	return key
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
	rule BindingRule
	meta sourceMeta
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

func buildBindingTable(preset Preset, leader string, custom, plugin []bindingRuleWithMeta) *bindingTable {
	t := newBindingTable()
	for _, rule := range BuiltinPresetRules(preset) {
		t.apply(rule, leader, sourceMeta{})
	}
	for _, item := range custom {
		t.apply(item.rule, leader, item.meta)
	}
	for _, item := range plugin {
		t.apply(item.rule, leader, item.meta)
	}
	return t
}

func buildBaseCanonicalTable(leader string) *bindingTable {
	t := newBindingTable()
	for _, rule := range BuiltinBaseCanonicalRules() {
		t.apply(rule, leader, sourceMeta{})
	}
	return t
}

func (t *bindingTable) apply(rule BindingRule, leader string, meta sourceMeta) {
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
	}
	if entry, exists := t.entries[bindingKey{mode: mode, context: CtxGlobal, seq: seq}]; exists {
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
		if k.context != activeCtx && k.context != CtxGlobal {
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
		}

		for _, scopeCtx := range ctxList {
			var nodes []string
			seenNode := make(map[string]bool, len(keys))
			for _, k := range keys {
				if k.context != scopeCtx && k.context != CtxGlobal {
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

// Engine manages modal state, layered presets/custom bindings, counts, remaps,
// pipelines, which-key hints, Flash jump, lifecycle hooks, and IME policy.
type Engine struct {
	registry       *ActionRegistry
	mode           Mode
	context        Context
	preset         Preset
	leader         string
	matchMode      MatchMode
	whichKeyDelay  time.Duration
	chordTimeout   time.Duration
	activeTable    *bindingTable
	baseTable      *bindingTable
	customRules    []bindingRuleWithMeta
	pluginRules    []bindingRuleWithMeta
	pendingSeq     string
	pendingCount   int
	pendingSince   time.Time
	lastErr           error
	rememberedIME     bool
	defaultSessionIME bool
	sessionIME        map[string]bool
	activeTargetID string
	tokenPrefix    string
	diagnostics    []Diagnostic
	onDiagnostics  func([]Diagnostic)
	flashQuery     string
	flashTargets   []FlashTarget
	flashSources   []FlashSource
	flashOnJump    func(FlashTarget)
	hooks          []HookRule
	hookListeners  []hookListenerEntry
	hookDepth      int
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
		chordTimeout:      900 * time.Millisecond,
		defaultSessionIME: true,
		sessionIME:        make(map[string]bool),
	}
	e.baseTable = buildBaseCanonicalTable(e.leader)
	e.SetPreset(PresetQwertyHJKL)
	return e
}

// Registry returns the underlying ActionRegistry.
func (e *Engine) Registry() *ActionRegistry { return e.registry }

// Mode returns the active modal state.
func (e *Engine) Mode() Mode { return e.mode }

// SetMode switches the active modal state, clears partial chords/counts, and
// emits HookModeChanged whenever the mode transitions.
func (e *Engine) SetMode(m Mode) {
	prev := e.mode
	e.mode = m
	e.pendingSeq = ""
	e.pendingCount = 0
	e.pendingSince = time.Time{}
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

// PendingSeq returns the currently buffered incomplete chord sequence, if any.
func (e *Engine) PendingSeq() string { return e.pendingSeq }

// PendingCount returns the currently accumulated numeric count prefix (0 if none).
func (e *Engine) PendingCount() int { return e.pendingCount }

// ClearPending resets any incomplete buffered chord sequence and numeric count.
func (e *Engine) ClearPending() {
	e.pendingSeq = ""
	e.pendingCount = 0
	e.pendingSince = time.Time{}
}

// LastError returns the most recent action or pipeline execution error, if any.
func (e *Engine) LastError() error { return e.lastErr }

// Leader returns the normalized <Leader> key chord (default "<Space>").
func (e *Engine) Leader() string { return e.leader }

// SetLeader updates the <Leader> key sequence and rebuilds active bindings.
func (e *Engine) SetLeader(leader string) {
	norm := normalizeLeader(leader)
	e.leader = norm
	e.pendingSeq = ""
	e.pendingCount = 0
	e.pendingSince = time.Time{}
	e.baseTable = buildBaseCanonicalTable(e.leader)
	e.activeTable = buildBindingTable(e.preset, e.leader, e.customRules, e.pluginRules)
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

// BindRule layers a programmatic BindingRule (action, pipeline, noremap/remap RHS,
// or unbind) onto the active binding table.
func (e *Engine) BindRule(rule BindingRule) {
	if e.activeTable == nil {
		e.activeTable = buildBindingTable(e.preset, e.leader, e.customRules, e.pluginRules)
	}
	item := bindingRuleWithMeta{rule: rule}
	e.customRules = append(e.customRules, item)
	e.activeTable.apply(rule, e.leader, sourceMeta{})
}

// SetPluginBindings replaces the plugin binding layer cleanly while preserving
// customRules from keymap.toml (preset -> customRules -> pluginRules).
func (e *Engine) SetPluginBindings(rules []BindingRule) {
	if len(rules) == 0 {
		e.pluginRules = nil
	} else {
		cloned := make([]bindingRuleWithMeta, len(rules))
		for i, r := range rules {
			ctx := r.Context
			if ctx == "" {
				ctx = CtxGlobal
			}
			cloned[i] = bindingRuleWithMeta{
				rule: BindingRule{
					Mode:        r.Mode,
					Context:     ctx,
					Sequence:    r.Sequence,
					ActionID:    r.ActionID,
					Args:        cloneStringMap(r.Args),
					Pipeline:    clonePipeline(r.Pipeline),
					RHS:         r.RHS,
					Remap:       r.Remap,
					Unbind:      r.Unbind,
					Description: r.Description,
				},
			}
		}
		e.pluginRules = cloned
	}
	if e.leader == "" {
		e.leader = defaultLeaderKey
	}
	if e.baseTable == nil {
		e.baseTable = buildBaseCanonicalTable(e.leader)
	}
	e.pendingSeq = ""
	e.pendingCount = 0
	e.pendingSince = time.Time{}
	e.activeTable = buildBindingTable(e.preset, e.leader, e.customRules, e.pluginRules)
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
	return e.activeTable.hasMatchOrPrefix(e.mode, e.context, norm)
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
// preserving any custom rules layered on top.
func (e *Engine) SetPreset(p Preset) {
	e.preset = p
	e.pendingSeq = ""
	e.pendingCount = 0
	e.pendingSince = time.Time{}
	if e.leader == "" {
		e.leader = defaultLeaderKey
	}
	if e.baseTable == nil {
		e.baseTable = buildBaseCanonicalTable(e.leader)
	}
	e.activeTable = buildBindingTable(p, e.leader, e.customRules, e.pluginRules)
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

// DispatchEvent selects PhysicalKey (falling back to LogicalKey if empty) when
// MatchPhysical is active, or LogicalKey when MatchLogical is active, normalizes
// modifiers into a KeyChord, and dispatches it.
func (e *Engine) DispatchEvent(now time.Time, ev KeyEvent) (string, bool) {
	rawKey := ev.LogicalKey
	if e.matchMode == MatchPhysical && ev.PhysicalKey != "" {
		rawKey = ev.PhysicalKey
	} else if rawKey == "" {
		rawKey = ev.PhysicalKey
	}
	chord := NormalizeKeyWithCtrl(rawKey, ev.Shift, ev.Ctrl, ev.Alt, ev.Cmd)
	return e.Dispatch(now, chord)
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

// Dispatch resolves a single KeyChord against (Mode, Context) -> (Mode, CtxGlobal),
// accumulating leading numeric counts in NORMAL/VISUAL/OP-PENDING and expanding
// noremap/remap RHS or multi-step pipelines.
func (e *Engine) Dispatch(now time.Time, chord KeyChord) (actionID string, handled bool) {
	if chord == "" {
		return "", false
	}
	tokens := normalizeChordTokens(splitChordSequence(string(chord)), e.leader)
	if len(tokens) == 0 {
		return "", false
	}
	normChord := strings.Join(tokens, "")

	// Keep active which-key prefixes alive while the popup is visible so reading hints
	// past chordTimeout never silently drops the prefix and fires a bare NORMAL key
	// (such as y/a/d approvals). Fast chords without an active which-key popup still expire.
	if e.pendingSeq != "" && !e.pendingSince.IsZero() && now.Sub(e.pendingSince) > e.chordTimeout && !e.ShouldShowWhichKey(now) {
		e.pendingSeq = ""
		e.pendingCount = 0
		e.pendingSince = time.Time{}
	}

	// <Esc> clears pendingSeq and pendingCount unless completing a chord such as <Esc><Esc> in ModeTerminal.
	if normChord == "<Esc>" {
		if e.pendingSeq == "" || !e.activeTable.hasMatchOrPrefix(e.mode, e.context, e.pendingSeq+normChord) {
			if e.pendingSeq != "" || e.pendingCount > 0 {
				e.pendingSeq = ""
				e.pendingCount = 0
				e.pendingSince = time.Time{}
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
	if entry, ok := e.activeTable.lookup(e.mode, e.context, candidate); ok {
		count := e.pendingCount
		e.pendingSeq = ""
		e.pendingCount = 0
		e.pendingSince = time.Time{}
		act, err := e.executeCompiledBinding(now, entry, count, 0)
		e.lastErr = err
		return act, true
	}
	if e.activeTable.isPrefix(e.mode, e.context, candidate) {
		e.pendingSeq = candidate
		e.pendingSince = now
		return "", true
	}

	// If an in-flight multi-key chord mismatched (within chordTimeout), abort the
	// broken sequence cleanly without firing the trailing key as an unintended
	// standalone command (e.g. unbound <Leader>l must not fire standalone l).
	if e.pendingSeq != "" {
		e.pendingSeq = ""
		e.pendingCount = 0
		e.pendingSince = time.Time{}
		return "", false
	}

	e.pendingCount = 0
	return "", false
}

func (e *Engine) executeCompiledBinding(now time.Time, entry compiledBinding, pendingCount int, depth int) (string, error) {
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
		return e.feedRHSSequence(now, entry.rhsTokens, pendingCount, !entry.remap, depth+1, entry.meta)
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

func (e *Engine) feedRHSSequence(now time.Time, tokens []string, outerCount int, useBaseTable bool, depth int, meta sourceMeta) (string, error) {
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
		if isCountCapableMode(e.mode) && seqBuf == "" {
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
		if target, ok := table.lookup(e.mode, e.context, cand); ok {
			combined := combineCounts(outerCount, innerCount)
			outerCount = 0
			innerCount = 0
			seqBuf = ""
			act, err := e.executeCompiledBinding(now, target, combined, depth)
			if act != "" {
				lastAction = act
			}
			if err != nil {
				return lastAction, err
			}
			continue
		}
		if table.isPrefix(e.mode, e.context, cand) {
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

func canonicalizeSpecialToken(tok string) string {
	if tok == " " {
		return "<Space>"
	}
	if len(tok) < 3 || tok[0] != '<' || tok[len(tok)-1] != '>' {
		return tok
	}
	inner := tok[1 : len(tok)-1]
	switch strings.ToLower(inner) {
	case "space":
		return "<Space>"
	case "esc", "escape":
		return "<Esc>"
	case "enter", "cr", "return":
		return "<Enter>"
	case "s-enter", "s-cr", "s-return":
		return "<S-Enter>"
	case "c-space":
		return "<C-Space>"
	case "bs", "backspace":
		return "<Backspace>"
	case "tab":
		return "<Tab>"
	case "s-tab":
		return "<S-Tab>"
	}

	// Canonicalize modifier prefixes (<c-x> -> <C-x>, <cmd-x> -> <Cmd-x>, <m-x>/<a-x> -> <A-x>).
	if strings.Contains(inner, "-") {
		parts := strings.Split(inner, "-")
		keyPart := parts[len(parts)-1]
		var hasCmd, hasCtrl, hasAlt, hasShift bool
		validMods := true
		for _, mod := range parts[:len(parts)-1] {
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
				keyPart = strings.ToLower(keyPart)
			} else {
				switch strings.ToLower(keyPart) {
				case "space":
					keyPart = "Space"
				case "enter", "cr", "return":
					keyPart = "Enter"
				case "esc", "escape":
					keyPart = "Esc"
				case "bs", "backspace":
					keyPart = "Backspace"
				case "tab":
					keyPart = "Tab"
				}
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
