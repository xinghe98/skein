package vim

import "fmt"

// HookEvent identifies a lifecycle event emitted through Engine's EventBus.
type HookEvent string

const (
	HookSessionCreated      HookEvent = "SessionCreated"
	HookTurnStarted         HookEvent = "TurnStarted"
	HookTurnCompleted       HookEvent = "TurnCompleted"
	HookApprovalRequested   HookEvent = "ApprovalRequested"
	HookDiffUpdated         HookEvent = "DiffUpdated"
	HookModeChanged         HookEvent = "ModeChanged"
	HookPeerMessageReceived HookEvent = "PeerMessageReceived"
	HookFileOverlapDetected HookEvent = "FileOverlapDetected"
)

// AllHookEvents returns all canonical lifecycle HookEvents in deterministic order.
func AllHookEvents() []HookEvent {
	return []HookEvent{
		HookSessionCreated,
		HookTurnStarted,
		HookTurnCompleted,
		HookApprovalRequested,
		HookDiffUpdated,
		HookModeChanged,
		HookPeerMessageReceived,
		HookFileOverlapDetected,
	}
}

// IsValidHookEvent reports whether ev is one of the 8 canonical lifecycle events.
func IsValidHookEvent(ev HookEvent) bool {
	switch ev {
	case HookSessionCreated, HookTurnStarted, HookTurnCompleted,
		HookApprovalRequested, HookDiffUpdated, HookModeChanged,
		HookPeerMessageReceived, HookFileOverlapDetected:
		return true
	default:
		return false
	}
}

// HookFilter constrains when a HookRule triggers ("" or "*" matches all).
type HookFilter struct {
	Context string `toml:"context"`
	Mode    string `toml:"mode"`
	Harness string `toml:"harness"`
}

// Matches reports whether f matches the active context, mode, and harness.
func (f HookFilter) Matches(ctx, mode, harness string) bool {
	return matchWildcard(f.Context, ctx) &&
		matchModeWildcard(f.Mode, mode) &&
		matchWildcard(f.Harness, harness)
}

func matchModeWildcard(pattern, actual string) bool {
	if pattern == "" || pattern == "*" {
		return true
	}
	if pm, ok := ParseModeAlias(pattern); ok {
		if am, ok2 := ParseModeAlias(actual); ok2 {
			return pm == am
		}
		return string(pm) == actual
	}
	return pattern == actual
}

func matchWildcard(pattern, actual string) bool {
	if pattern == "" || pattern == "*" {
		return true
	}
	return pattern == actual
}

// HookRule binds a lifecycle HookEvent + optional HookFilter to an action Pipeline.
type HookRule struct {
	Event    HookEvent    `toml:"event"`
	Filter   HookFilter   `toml:"filter"`
	Pipeline []ActionStep `toml:"pipeline"`
}

// HookCallback handles a lifecycle HookEvent dispatched through Engine.EmitHook.
type HookCallback func(event HookEvent, meta map[string]string) error

type hookListenerEntry struct {
	id string
	fn HookCallback
}

// AddHookListener registers or replaces a programmatic hook listener keyed by id.
// If fn is nil, any existing listener registered under id is removed.
func (e *Engine) AddHookListener(id string, fn HookCallback) {
	if fn == nil {
		e.RemoveHookListener(id)
		return
	}
	if id != "" {
		for i := range e.hookListeners {
			if e.hookListeners[i].id == id {
				e.hookListeners[i].fn = fn
				return
			}
		}
	}
	e.hookListeners = append(e.hookListeners, hookListenerEntry{
		id: id,
		fn: fn,
	})
}

// RemoveHookListener removes any programmatic hook listener registered under id.
func (e *Engine) RemoveHookListener(id string) {
	if id == "" || len(e.hookListeners) == 0 {
		return
	}
	n := 0
	for _, entry := range e.hookListeners {
		if entry.id != id {
			e.hookListeners[n] = entry
			n++
		}
	}
	e.hookListeners = e.hookListeners[:n]
}

// ClearHookListeners removes all programmatic hook listeners from the Engine.
func (e *Engine) ClearHookListeners() {
	e.hookListeners = nil
}

// RegisterHook appends rule to the Engine's active lifecycle hooks.
func (e *Engine) RegisterHook(rule HookRule) {
	cloned := HookRule{
		Event:    rule.Event,
		Filter:   rule.Filter,
		Pipeline: clonePipeline(rule.Pipeline),
	}
	e.hooks = append(e.hooks, cloned)
}

// Hooks returns a deep copy of the currently registered lifecycle hooks.
func (e *Engine) Hooks() []HookRule {
	if len(e.hooks) == 0 {
		return nil
	}
	out := make([]HookRule, len(e.hooks))
	for i, h := range e.hooks {
		out[i] = HookRule{
			Event:    h.Event,
			Filter:   h.Filter,
			Pipeline: clonePipeline(h.Pipeline),
		}
	}
	return out
}

// EmitHook dispatches event to all matching HookRules and programmatic hook
// listeners sequentially. If any step or listener returns an error, execution
// stops immediately and returns it.
func (e *Engine) EmitHook(event HookEvent, meta map[string]string) error {
	if len(e.hooks) == 0 && len(e.hookListeners) == 0 {
		return nil
	}
	if e.hookDepth >= maxHookDepth {
		return fmt.Errorf("vim: maximum hook recursion depth (%d) exceeded on %s", maxHookDepth, event)
	}
	e.hookDepth++
	defer func() {
		e.hookDepth--
	}()

	actualCtx := string(e.context)
	actualMode := string(e.mode)
	var actualHarness string
	if meta != nil {
		if v := meta["context"]; v != "" {
			actualCtx = v
		}
		if v := meta["mode"]; v != "" {
			actualMode = v
		}
		actualHarness = meta["harness"]
	}

	// Snapshot hooks slice so hooks registering/reloading during emission cannot corrupt iteration.
	snapshot := make([]HookRule, len(e.hooks))
	copy(snapshot, e.hooks)

	baseArgs := make(map[string]string, len(meta)+3)
	baseArgs["event"] = string(event)
	baseArgs["context"] = actualCtx
	baseArgs["mode"] = actualMode
	for k, v := range meta {
		baseArgs[k] = v
	}

	for _, rule := range snapshot {
		if rule.Event != event {
			continue
		}
		if !rule.Filter.Matches(actualCtx, actualMode, actualHarness) {
			continue
		}
		if err := e.ExecutePipeline(rule.Pipeline, baseArgs); err != nil {
			return err
		}
	}

	if len(e.hookListeners) > 0 {
		listeners := make([]hookListenerEntry, len(e.hookListeners))
		copy(listeners, e.hookListeners)
		for _, listener := range listeners {
			if listener.fn == nil {
				continue
			}
			if err := listener.fn(event, cloneStringMap(baseArgs)); err != nil {
				return err
			}
		}
	}
	return nil
}
