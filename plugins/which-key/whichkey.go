// Package whichkey implements the built-in ported Which-Key plugin
// (inspired by folke/which-key.nvim) on top of internal/vim without any UI
// framework dependency.
package whichkey

import (
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/xinghe98/skein/internal/vim"
)

const (
	// PluginID is the canonical identifier of the built-in which-key plugin.
	PluginID = "which-key"
	// ActionShow is the canonical ActionRegistry identifier for revealing the
	// which-key popup immediately.
	ActionShow = vim.ActionWhichKeyShow
	// DefaultDelay is the default hold delay before the which-key popup appears.
	DefaultDelay = 250 * time.Millisecond
)

// KeyHint describes a single immediate next-key candidate or nested prefix
// group displayed by the which-key popup for the active pending chord prefix.
type KeyHint struct {
	Key        string
	Label      string
	ActionID   string
	GroupID    string
	IsGroup    bool
	CustomDesc bool
}

// GroupSpec configures the semantic identifier and default display label for a
// multi-key prefix group.
type GroupSpec struct {
	ID    string
	Label string
}

// Config configures the which-key popup delay and semantic prefix group table.
type Config struct {
	DelayMS *int
	Groups  map[string]GroupSpec
}

// DefaultConfig returns a fresh copy of the default which-key configuration
// matching plugins/which-key/init.lua (250ms delay and the 9 canonical
// semantic groups).
func DefaultConfig() Config {
	delayMS := int(DefaultDelay / time.Millisecond)
	return Config{
		DelayMS: &delayMS,
		Groups: map[string]GroupSpec{
			"<Leader>a": {ID: "approval", Label: "+approval"},
			"<Leader>g": {ID: "diff", Label: "+diff"},
			"<Leader>o": {ID: "open", Label: "+open"},
			"<Leader>p": {ID: "picker", Label: "+picker"},
			"[":         {ID: "prev", Label: "+prev"},
			"]":         {ID: "next", Label: "+next"},
			"z":         {ID: "fold_view", Label: "+fold/view"},
			"y":         {ID: "yank", Label: "+yank"},
			"<C-w>":     {ID: "window", Label: "+window"},
		},
	}
}

// Runtime manages which-key visibility, delay resolution, prefix keep-alive
// coordination, and pending hint computation for a vim.Engine.
type Runtime struct {
	mu         sync.RWMutex
	engine     *vim.Engine
	enabled    bool
	cfg        Config
	groupGen   uint64
	groupOrder map[string]uint64
}

// NewRuntime creates an enabled which-key Runtime attached to eng and registers
// rt.ShouldShow as the engine's prefix keep-alive hook when eng is non-nil.
func NewRuntime(eng *vim.Engine) *Runtime {
	rt := &Runtime{
		engine:     eng,
		enabled:    true,
		cfg:        DefaultConfig(),
		groupOrder: make(map[string]uint64),
	}
	if eng != nil {
		eng.SetPrefixKeepAlive(rt.ShouldShow)
	}
	return rt
}

// Enabled reports whether the which-key plugin is currently enabled.
func (r *Runtime) Enabled() bool {
	if r == nil {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.enabled
}

// SetEnabled enables or disables which-key popup hints and prefix keep-alive.
func (r *Runtime) SetEnabled(on bool) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.enabled = on
	r.mu.Unlock()
}

// Config returns a defensive deep copy of the active plugin configuration.
func (r *Runtime) Config() Config {
	if r == nil {
		return DefaultConfig()
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return cloneConfig(r.cfg)
}

// Configure merges non-nil, non-negative DelayMS and any provided Groups into
// the active runtime configuration.
func (r *Runtime) Configure(cfg Config) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	if cfg.DelayMS != nil && *cfg.DelayMS >= 0 {
		v := *cfg.DelayMS
		r.cfg.DelayMS = &v
	}
	if len(cfg.Groups) > 0 {
		if r.cfg.Groups == nil {
			r.cfg.Groups = make(map[string]GroupSpec, len(cfg.Groups))
		}
		if r.groupOrder == nil {
			r.groupOrder = make(map[string]uint64, len(cfg.Groups))
		}
		r.groupGen++
		for k, spec := range cfg.Groups {
			if k == "" {
				continue
			}
			r.cfg.Groups[k] = spec
			r.groupOrder[k] = r.groupGen
		}
	}
}

// ResetConfig restores the runtime configuration to DefaultConfig().
func (r *Runtime) ResetConfig() {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cfg = DefaultConfig()
	r.groupGen = 0
	r.groupOrder = make(map[string]uint64)
}

// Delay returns the effective delay before which-key activates. An explicit
// keymap.toml which_key_delay_ms setting always takes precedence over plugin
// configuration; otherwise the plugin's DelayMS or DefaultDelay is returned.
func (r *Runtime) Delay() time.Duration {
	if r == nil {
		return DefaultDelay
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.delayLocked()
}

func (r *Runtime) delayLocked() time.Duration {
	if r.engine != nil && r.engine.HasConfigWhichKeyDelay() {
		return r.engine.WhichKeyDelay()
	}
	if r.cfg.DelayMS != nil && *r.cfg.DelayMS >= 0 {
		return time.Duration(*r.cfg.DelayMS) * time.Millisecond
	}
	return DefaultDelay
}

// ShouldShow reports whether the which-key popup should be displayed at now
// for the engine's current pending chord prefix.
func (r *Runtime) ShouldShow(now time.Time) bool {
	if r == nil {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()

	if !r.enabled || r.engine == nil || r.engine.Mode() == vim.ModeTerminal {
		return false
	}
	if r.engine.PendingSeq() == "" {
		return false
	}
	since := r.engine.PendingSince()
	if since.IsZero() {
		return false
	}
	if now.Sub(since) < r.delayLocked() {
		return false
	}
	return len(r.pendingHintsLocked()) > 0
}

// PendingHints computes the deduplicated, lexicographically sorted next-key
// hints and nested groups under the engine's current PendingSeq() in the
// active (Mode, Context) scope.
func (r *Runtime) PendingHints() []KeyHint {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.pendingHintsLocked()
}

func (r *Runtime) pendingHintsLocked() []KeyHint {
	if !r.enabled || r.engine == nil {
		return nil
	}
	pending := r.engine.PendingSeq()
	if pending == "" {
		return nil
	}
	prefixTokens := vim.SplitSequence(pending)
	if len(prefixTokens) == 0 {
		return nil
	}

	bindings := r.engine.ActiveBindingsInScope(r.engine.Mode(), r.engine.Context())
	if len(bindings) == 0 {
		return nil
	}

	byNextKey := make(map[string]*KeyHint)
	for _, eb := range bindings {
		tokens := eb.Tokens
		if len(tokens) == 0 {
			tokens = vim.SplitSequence(eb.Sequence)
		}
		if len(tokens) <= len(prefixTokens) || !tokensHavePrefix(tokens, prefixTokens) {
			continue
		}

		nextKey := tokens[len(prefixTokens)]
		hint, exists := byNextKey[nextKey]
		if !exists {
			hint = &KeyHint{Key: nextKey}
			byNextKey[nextKey] = hint
		}

		if len(tokens) == len(prefixTokens)+1 {
			primaryAction := eb.ActionID
			if primaryAction == "" && len(eb.Pipeline) > 0 {
				primaryAction = eb.Pipeline[0].Action
			}
			hint.ActionID = primaryAction
			hint.CustomDesc = eb.CustomDesc
			if primaryAction != "" {
				hint.GroupID = ""
			}
			if label := r.engine.ResolveEntryDescription(eb); label != "" {
				hint.Label = label
			}
		} else {
			hint.IsGroup = true
			if hint.ActionID == "" {
				groupID, groupLabel := r.lookupGroupLocked(prefixTokens, nextKey)
				hint.GroupID = groupID
				if hint.Label == "" {
					hint.Label = groupLabel
				}
			}
		}
	}

	if len(byNextKey) == 0 {
		return nil
	}

	out := make([]KeyHint, 0, len(byNextKey))
	for _, h := range byNextKey {
		if h.IsGroup && h.ActionID != "" {
			h.GroupID = ""
		}
		if h.Label == "" {
			if h.ActionID != "" {
				h.Label = h.ActionID
			} else {
				_, h.Label = r.lookupGroupLocked(prefixTokens, h.Key)
			}
		}
		out = append(out, *h)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Key < out[j].Key
	})
	return out
}

func (r *Runtime) lookupGroupLocked(prefixTokens []string, nextKey string) (groupID string, label string) {
	fullPrefix := strings.Join(prefixTokens, "") + nextKey
	if spec, ok := r.matchGroupLocked(fullPrefix); ok {
		label = spec.Label
		if label == "" {
			label = "+" + nextKey
		}
		return spec.ID, label
	}
	if spec, ok := r.matchGroupLocked(nextKey); ok {
		label = spec.Label
		if label == "" {
			label = "+" + nextKey
		}
		return spec.ID, label
	}
	return "", "+" + nextKey
}

func (r *Runtime) matchGroupLocked(target string) (GroupSpec, bool) {
	if target == "" || r.engine == nil || len(r.cfg.Groups) == 0 {
		return GroupSpec{}, false
	}
	var (
		found    bool
		bestSpec GroupSpec
		bestGen  uint64
		bestKey  string
	)
	for rawKey, spec := range r.cfg.Groups {
		if r.engine.NormalizeSequence(rawKey) != target {
			continue
		}
		gen := r.groupOrder[rawKey]
		if !found ||
			gen > bestGen ||
			(gen == bestGen && (rawKey == target && bestKey != target ||
				((rawKey == target) == (bestKey == target) && rawKey < bestKey))) {
			found = true
			bestSpec = spec
			bestGen = gen
			bestKey = rawKey
		}
	}
	return bestSpec, found
}

func cloneConfig(cfg Config) Config {
	var delayCopy *int
	if cfg.DelayMS != nil {
		v := *cfg.DelayMS
		delayCopy = &v
	}
	var groupsCopy map[string]GroupSpec
	if cfg.Groups != nil {
		groupsCopy = make(map[string]GroupSpec, len(cfg.Groups))
		for k, v := range cfg.Groups {
			groupsCopy[k] = v
		}
	}
	return Config{
		DelayMS: delayCopy,
		Groups:  groupsCopy,
	}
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
