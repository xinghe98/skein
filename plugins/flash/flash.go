// Package flash implements the built-in Flash Jump ported plugin
// (inspired by folke/flash.nvim) with zero UI-framework dependencies.
//
// It provides smartcase non-overlapping text matching, conflict-free home-row
// jump label assignment preserving the continuation-character invariant, and
// an interactive overlay key-handling Runtime bound to a *vim.Engine.
package flash

import (
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/xinghe98/skein/internal/vim"
)

const (
	// PluginID uniquely identifies the built-in Flash Jump plugin.
	PluginID = "flash"
	// ActionStart is the canonical ActionRegistry identifier that launches Flash.
	ActionStart = vim.ActionFlashStart
	// DefaultLabelsQwerty is the default home-row-first label pool for QWERTY presets.
	DefaultLabelsQwerty = "asdfghjklqwertyuiopzxcvbnm"
	// DefaultLabelsColemak is the default home-row-first label pool for Colemak-NEUI presets.
	DefaultLabelsColemak = "arstdhneioqwfpgjluyzxcvbkm"
)

// Source represents a visible text block eligible for Flash jump search.
type Source struct {
	ID   string
	Text string
}

// Target describes a matched substring in a Source along with its optional
// conflict-free single-character jump label.
type Target struct {
	SourceID   string
	ByteOffset int
	MatchLen   int
	Label      string
}

// Config configures Flash jump label pools and smartcase matching behavior.
// Empty label strings fall back to the built-in defaults, and a nil SmartCase
// defaults to true.
type Config struct {
	LabelsQwerty  string
	LabelsColemak string
	SmartCase     *bool
}

// DefaultConfig returns a fresh Config initialized with built-in QWERTY/Colemak
// label pools and SmartCase enabled.
func DefaultConfig() Config {
	sc := true
	return Config{
		LabelsQwerty:  DefaultLabelsQwerty,
		LabelsColemak: DefaultLabelsColemak,
		SmartCase:     &sc,
	}
}

func cloneConfig(cfg Config) Config {
	out := Config{
		LabelsQwerty:  cfg.LabelsQwerty,
		LabelsColemak: cfg.LabelsColemak,
	}
	if cfg.SmartCase != nil {
		v := *cfg.SmartCase
		out.SmartCase = &v
	}
	return out
}

// ComputeTargets searches sources for non-overlapping smartcase matches of
// query using DefaultConfig and assigns conflict-free single-character jump
// labels from the active preset's home-row pool.
func ComputeTargets(sources []Source, query string, preset vim.Preset) []Target {
	return ComputeTargetsWithConfig(sources, query, preset, DefaultConfig())
}

// ComputeTargetsWithConfig searches sources for non-overlapping matches of
// query and assigns conflict-free single-character jump labels from cfg's
// preset pool, strictly excluding any character that immediately follows any
// match in source text (folke/flash.nvim continuation invariant, both original
// rune and unicode.ToLower).
func ComputeTargetsWithConfig(sources []Source, query string, preset vim.Preset, cfg Config) []Target {
	if query == "" || len(sources) == 0 {
		return nil
	}

	smartCase := cfg.SmartCase == nil || *cfg.SmartCase
	caseSensitive := false
	qRunes := []rune(query)
	if smartCase {
		for _, r := range qRunes {
			if unicode.IsUpper(r) {
				caseSensitive = true
				break
			}
		}
	}
	if !caseSensitive {
		for i, r := range qRunes {
			qRunes[i] = unicode.ToLower(r)
		}
	}

	var targets []Target
	forbidden := make(map[rune]bool, 16)
	qLen := len(qRunes)

	for _, src := range sources {
		if src.Text == "" {
			continue
		}
		tRunes, offsets := decodeRunesWithOffsets(src.Text)
		if len(tRunes) < qLen {
			continue
		}

		for i := 0; i <= len(tRunes)-qLen; {
			matched := true
			for k := 0; k < qLen; k++ {
				tr := tRunes[i+k]
				if !caseSensitive {
					tr = unicode.ToLower(tr)
				}
				if tr != qRunes[k] {
					matched = false
					break
				}
			}
			if !matched {
				i++
				continue
			}

			byteStart := offsets[i]
			endIdx := i + qLen
			byteLen := offsets[endIdx] - byteStart

			targets = append(targets, Target{
				SourceID:   src.ID,
				ByteOffset: byteStart,
				MatchLen:   byteLen,
			})

			if endIdx < len(tRunes) {
				nextR := tRunes[endIdx]
				forbidden[nextR] = true
				forbidden[unicode.ToLower(nextR)] = true
			}

			i = endIdx
		}
	}

	if len(targets) == 0 {
		return nil
	}

	var pool string
	if preset == vim.PresetColemakNEUI {
		pool = cfg.LabelsColemak
		if pool == "" {
			pool = DefaultLabelsColemak
		}
	} else {
		pool = cfg.LabelsQwerty
		if pool == "" {
			pool = DefaultLabelsQwerty
		}
	}

	poolRunes := []rune(pool)
	poolIdx := 0
	used := make(map[rune]bool, len(poolRunes))

	for i := range targets {
		for poolIdx < len(poolRunes) && (forbidden[poolRunes[poolIdx]] || used[poolRunes[poolIdx]]) {
			poolIdx++
		}
		if poolIdx >= len(poolRunes) {
			break
		}
		r := poolRunes[poolIdx]
		targets[i].Label = string(r)
		used[r] = true
		poolIdx++
	}

	return targets
}

func decodeRunesWithOffsets(s string) ([]rune, []int) {
	runes := make([]rune, 0, len(s))
	offsets := make([]int, 0, len(s)+1)
	for idx, r := range s {
		runes = append(runes, r)
		offsets = append(offsets, idx)
	}
	offsets = append(offsets, len(s))
	return runes, offsets
}

// Runtime manages the interactive Flash Jump session state, configuration, and
// overlay key handling associated with a *vim.Engine.
type Runtime struct {
	mu      sync.RWMutex
	engine  *vim.Engine
	enabled bool
	cfg     Config

	active  bool
	sources []Source
	query   string
	targets []Target
	onJump  func(Target)
}

// NewRuntime creates a Flash Runtime bound to eng (which may be nil for
// standalone/headless use), starting enabled with DefaultConfig().
func NewRuntime(eng *vim.Engine) *Runtime {
	return &Runtime{
		engine:  eng,
		enabled: true,
		cfg:     DefaultConfig(),
	}
}

// Enabled reports whether Flash Jump is currently enabled.
func (r *Runtime) Enabled() bool {
	if r == nil {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.enabled
}

// SetEnabled enables or disables Flash Jump. If disabling while an interactive
// session is active, it cancels the session and restores vim.ModeNormal when
// the bound engine is currently in vim.ModeOverlay.
func (r *Runtime) SetEnabled(on bool) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.enabled = on
	wasActive := r.active
	eng := r.engine
	if !on && wasActive {
		r.clearSessionLocked()
	}
	r.mu.Unlock()

	if !on && wasActive && eng != nil && eng.Mode() == vim.ModeOverlay {
		eng.SetMode(vim.ModeNormal)
	}
}

// Config returns a defensive copy of the active Flash configuration.
func (r *Runtime) Config() Config {
	if r == nil {
		return DefaultConfig()
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return cloneConfig(r.cfg)
}

// Configure merges non-empty label strings and non-nil SmartCase from cfg into
// the active configuration, preserving existing values for unset fields.
func (r *Runtime) Configure(cfg Config) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if cfg.LabelsQwerty != "" {
		r.cfg.LabelsQwerty = cfg.LabelsQwerty
	}
	if cfg.LabelsColemak != "" {
		r.cfg.LabelsColemak = cfg.LabelsColemak
	}
	if cfg.SmartCase != nil {
		v := *cfg.SmartCase
		r.cfg.SmartCase = &v
	}
}

// ResetConfig restores the active configuration to DefaultConfig().
func (r *Runtime) ResetConfig() {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cfg = DefaultConfig()
}

// Active reports whether a Flash Jump session is currently active.
func (r *Runtime) Active() bool {
	if r == nil {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.active
}

// Query returns the active Flash Jump search query.
func (r *Runtime) Query() string {
	if r == nil {
		return ""
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.query
}

// Targets returns a defensive copy of the active Flash Jump targets and labels.
func (r *Runtime) Targets() []Target {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if len(r.targets) == 0 {
		return nil
	}
	out := make([]Target, len(r.targets))
	copy(out, r.targets)
	return out
}

// SetState updates the current Flash search query and computed targets.
func (r *Runtime) SetState(query string, targets []Target) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.query = query
	if len(targets) == 0 {
		r.targets = nil
		return
	}
	r.targets = make([]Target, len(targets))
	copy(r.targets, targets)
}

// Start snapshots visible text sources, stores onJump, resets query/targets,
// marks the session active, and enters vim.ModeOverlay when a vim.Engine is
// attached. Returns false without modifying state if the runtime is disabled.
func (r *Runtime) Start(sources []Source, onJump func(Target)) bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	if !r.enabled {
		r.mu.Unlock()
		return false
	}
	if len(sources) == 0 {
		r.sources = nil
	} else {
		r.sources = make([]Source, len(sources))
		copy(r.sources, sources)
	}
	r.onJump = onJump
	r.query = ""
	r.targets = nil
	r.active = true
	eng := r.engine
	r.mu.Unlock()

	if eng != nil {
		eng.SetMode(vim.ModeOverlay)
	}
	return true
}

// Cancel clears the interactive Flash session state (active, query, targets,
// sources, and jump callback).
func (r *Runtime) Cancel() {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.clearSessionLocked()
	r.mu.Unlock()
}

// HandleKey processes a key chord during an interactive Flash Jump session:
//   - Returns (nil, false) if the session is inactive or if the attached engine
//     is not in vim.ModeOverlay.
//   - <Esc> cancels the session, restores vim.ModeNormal when an engine is
//     attached, and returns (nil, false).
//   - <Backspace> deletes the last rune of the search query, recomputes targets
//     using the active preset and configuration, and returns (nil, true).
//   - An exact label hit (when query != "" and len(targets) > 0) cancels the
//     session, restores vim.ModeNormal when an engine is attached, invokes
//     onJump(hit), and returns (&hit, false).
//   - A printable character (including <Space> -> " ") appends to the query,
//     recomputes targets, and returns (nil, true).
func (r *Runtime) HandleKey(chord vim.KeyChord) (jumped *Target, active bool) {
	if r == nil {
		return nil, false
	}
	r.mu.RLock()
	isActive := r.active
	eng := r.engine
	r.mu.RUnlock()

	if !isActive || (eng != nil && eng.Mode() != vim.ModeOverlay) {
		return nil, false
	}
	if chord == "" {
		return nil, true
	}

	raw := vim.CanonicalizeToken(string(chord))

	if raw == "<Esc>" {
		r.mu.Lock()
		r.clearSessionLocked()
		r.mu.Unlock()
		if eng != nil {
			eng.SetMode(vim.ModeNormal)
		}
		return nil, false
	}

	preset := vim.PresetQwertyHJKL
	if eng != nil {
		preset = eng.Preset()
	}

	if raw == "<Backspace>" {
		r.mu.Lock()
		if !r.active {
			r.mu.Unlock()
			return nil, false
		}
		if r.query != "" {
			runes := []rune(r.query)
			nextQuery := string(runes[:len(runes)-1])
			targets := ComputeTargetsWithConfig(r.sources, nextQuery, preset, r.cfg)
			r.query = nextQuery
			r.targets = targets
		}
		r.mu.Unlock()
		return nil, true
	}

	r.mu.Lock()
	if !r.active {
		r.mu.Unlock()
		return nil, false
	}

	if r.query != "" && len(r.targets) > 0 {
		for _, t := range r.targets {
			if t.Label != "" && (t.Label == raw || (raw == "<Space>" && t.Label == " ")) {
				hit := t
				cb := r.onJump
				r.clearSessionLocked()
				r.mu.Unlock()
				if eng != nil {
					eng.SetMode(vim.ModeNormal)
				}
				if cb != nil {
					cb(hit)
				}
				return &hit, false
			}
		}
	}

	if ch, ok := printableFlashChar(raw); ok {
		nextQuery := r.query + ch
		targets := ComputeTargetsWithConfig(r.sources, nextQuery, preset, r.cfg)
		r.query = nextQuery
		r.targets = targets
	}
	r.mu.Unlock()

	return nil, true
}

func (r *Runtime) clearSessionLocked() {
	r.active = false
	r.query = ""
	r.targets = nil
	r.sources = nil
	r.onJump = nil
}

func printableFlashChar(chord string) (string, bool) {
	if chord == "<Space>" {
		return " ", true
	}
	if len(chord) > 1 && strings.HasPrefix(chord, "<") && strings.HasSuffix(chord, ">") {
		return "", false
	}
	r, size := utf8.DecodeRuneInString(chord)
	if r == utf8.RuneError || size != len(chord) || !unicode.IsPrint(r) {
		return "", false
	}
	return chord, true
}
