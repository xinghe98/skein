package vim

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

type tomlKeymapDoc struct {
	Preset          string         `toml:"preset"`
	Leader          string         `toml:"leader"`
	WhichKeyDelayMS *int           `toml:"which_key_delay_ms"`
	TimeoutLenMS    *int           `toml:"timeoutlen_ms"`
	MatchMode       string         `toml:"match_mode"`
	Binds           []tomlBindRule `toml:"bind"`
}

type tomlBindRule struct {
	Mode     string            `toml:"mode"`
	Context  string            `toml:"context"`
	Keys     string            `toml:"keys"`
	Action   string            `toml:"action"`
	RHS      string            `toml:"rhs"`
	Remap    bool              `toml:"remap"`
	Unbind   bool              `toml:"unbind"`
	Desc     string            `toml:"desc"`
	Args     map[string]string `toml:"args"`
	Pipeline []ActionStep      `toml:"pipeline"`
}

type tomlHooksDoc struct {
	Hooks []tomlHookRule `toml:"hook"`
}

type tomlHookRule struct {
	Event    string       `toml:"event"`
	Filter   HookFilter   `toml:"filter"`
	Pipeline []ActionStep `toml:"pipeline"`
}

// LoadTOML parses and validates declarative keymap.toml and hooks.toml payloads
// with atomic snapshot rollback: if any syntax or semantic validation error occurs,
// the Engine's active bindings, preset, leader, and hooks remain 100% untouched.
func (e *Engine) LoadTOML(keymapBytes, hooksBytes []byte) ([]Diagnostic, error) {
	return e.LoadTOMLNamed("keymap.toml", keymapBytes, "hooks.toml", hooksBytes)
}

// LoadTOMLNamed behaves like LoadTOML while attributing diagnostics to custom
// file paths (such as ~/.skein/keymap.toml and ~/.skein/hooks.toml).
func (e *Engine) LoadTOMLNamed(keymapFile string, keymapBytes []byte, hooksFile string, hooksBytes []byte) ([]Diagnostic, error) {
	if keymapFile == "" {
		keymapFile = "keymap.toml"
	}
	if hooksFile == "" {
		hooksFile = "hooks.toml"
	}

	// Start candidate state from current Engine configuration when a corresponding
	// byte slice is nil, or clean defaults when non-nil.
	candPreset := e.preset
	candLeader := e.leader
	candDelay := e.whichKeyDelay
	candDelaySet := e.whichKeyDelaySet
	candTimeoutLen := e.timeoutLen
	candMatchMode := e.matchMode
	candTOMLRules := cloneRulesWithMeta(e.tomlRules)
	candHooks := e.Hooks()

	var diags []Diagnostic

	if keymapBytes != nil {
		candLeader = defaultLeaderKey
		candDelay = 250 * time.Millisecond
		candDelaySet = false
		candTimeoutLen = defaultTimeoutLen
		candMatchMode = MatchLogical
		candTOMLRules = nil

		loc := scanTOMLLocations(keymapBytes)
		var doc tomlKeymapDoc
		md, err := toml.Decode(string(keymapBytes), &doc)
		if err != nil {
			diags = append(diags, parseErrorDiagnostic(keymapFile, err))
		} else {
			for _, uk := range md.Undecoded() {
				line, col := loc.lookupUndecoded(uk)
				diags = append(diags, Diagnostic{
					File:    keymapFile,
					Line:    line,
					Column:  col,
					Code:    "ERR_UNKNOWN_KEY",
					Message: fmt.Sprintf("unknown configuration key %q", uk.String()),
				})
			}

			if md.IsDefined("preset") {
				p := Preset(doc.Preset)
				if !IsValidPreset(p) {
					line, col := loc.topKey("preset")
					diags = append(diags, Diagnostic{
						File:    keymapFile,
						Line:    line,
						Column:  col,
						Code:    "ERR_UNKNOWN_PRESET",
						Message: fmt.Sprintf("unknown preset %q (expected %q or %q)", doc.Preset, PresetQwertyHJKL, PresetColemakNEUI),
					})
				} else {
					candPreset = p
				}
			}

			if md.IsDefined("leader") {
				if doc.Leader == "" {
					line, col := loc.topKey("leader")
					diags = append(diags, Diagnostic{
						File:    keymapFile,
						Line:    line,
						Column:  col,
						Code:    "ERR_INVALID_LEADER",
						Message: "leader key must not be empty",
					})
				} else {
					candLeader = normalizeLeader(doc.Leader)
				}
			}

			if doc.WhichKeyDelayMS != nil {
				if *doc.WhichKeyDelayMS < 0 {
					line, col := loc.topKey("which_key_delay_ms")
					diags = append(diags, Diagnostic{
						File:    keymapFile,
						Line:    line,
						Column:  col,
						Code:    "ERR_INVALID_DELAY",
						Message: fmt.Sprintf("which_key_delay_ms must be >= 0, got %d", *doc.WhichKeyDelayMS),
					})
				} else {
					candDelay = time.Duration(*doc.WhichKeyDelayMS) * time.Millisecond
					candDelaySet = true
				}
			}

			if doc.TimeoutLenMS != nil {
				if *doc.TimeoutLenMS < 0 {
					line, col := loc.topKey("timeoutlen_ms")
					diags = append(diags, Diagnostic{
						File:    keymapFile,
						Line:    line,
						Column:  col,
						Code:    "ERR_INVALID_DELAY",
						Message: fmt.Sprintf("timeoutlen_ms must be >= 0, got %d", *doc.TimeoutLenMS),
					})
				} else {
					candTimeoutLen = time.Duration(*doc.TimeoutLenMS) * time.Millisecond
				}
			}

			if md.IsDefined("match_mode") {
				mm := MatchMode(doc.MatchMode)
				if !IsValidMatchMode(mm) {
					line, col := loc.topKey("match_mode")
					diags = append(diags, Diagnostic{
						File:    keymapFile,
						Line:    line,
						Column:  col,
						Code:    "ERR_INVALID_MATCH_MODE",
						Message: fmt.Sprintf("unknown match_mode %q (expected %q or %q)", doc.MatchMode, MatchLogical, MatchPhysical),
					})
				} else {
					candMatchMode = mm
				}
			}

			for i, b := range doc.Binds {
				blockLine, blockCol := loc.arrayBlock("bind", i)

				mode, modeOK := ParseModeAlias(b.Mode)
				if !modeOK {
					line, col := loc.arrayBlockKey("bind", i, "mode", blockLine, blockCol)
					diags = append(diags, Diagnostic{
						File:    keymapFile,
						Line:    line,
						Column:  col,
						Code:    "ERR_UNKNOWN_MODE",
						Message: fmt.Sprintf("unknown mode %q in [[bind]]", b.Mode),
					})
				}

				ctx := CtxGlobal
				if b.Context != "" {
					ctx = Context(b.Context)
					if !IsValidContext(ctx) {
						line, col := loc.arrayBlockKey("bind", i, "context", blockLine, blockCol)
						diags = append(diags, Diagnostic{
							File:    keymapFile,
							Line:    line,
							Column:  col,
							Code:    "ERR_UNKNOWN_CONTEXT",
							Message: fmt.Sprintf("unknown context %q in [[bind]]", b.Context),
						})
					}
				}

				tokens := normalizeChordTokens(splitChordSequence(b.Keys), candLeader)
				if len(tokens) == 0 {
					line, col := loc.arrayBlockKey("bind", i, "keys", blockLine, blockCol)
					diags = append(diags, Diagnostic{
						File:    keymapFile,
						Line:    line,
						Column:  col,
						Code:    "ERR_EMPTY_KEYS",
						Message: "keys must not be empty in [[bind]]",
					})
				}

				targetCount := 0
				if b.Action != "" {
					targetCount++
				}
				if len(b.Pipeline) > 0 {
					targetCount++
				}
				if b.RHS != "" {
					targetCount++
				}
				if b.Unbind {
					targetCount++
				}
				if targetCount != 1 {
					diags = append(diags, Diagnostic{
						File:    keymapFile,
						Line:    blockLine,
						Column:  blockCol,
						Code:    "ERR_INVALID_BIND_TARGET",
						Message: "[[bind]] must specify exactly one of action, pipeline, rhs, or unbind = true",
					})
				}

				for stepIdx, step := range b.Pipeline {
					if strings.TrimSpace(step.Action) == "" {
						line, col := loc.arrayBlockKey("bind", i, "pipeline", blockLine, blockCol)
						diags = append(diags, Diagnostic{
							File:    keymapFile,
							Line:    line,
							Column:  col,
							Code:    "ERR_INVALID_PIPELINE",
							Message: fmt.Sprintf("[[bind]] pipeline step %d has empty action", stepIdx),
						})
					}
				}

				candTOMLRules = append(candTOMLRules, bindingRuleWithMeta{
					rule: BindingRule{
						Mode:        mode,
						Context:     ctx,
						Sequence:    b.Keys,
						ActionID:    b.Action,
						Args:        cloneStringMap(b.Args),
						Pipeline:    clonePipeline(b.Pipeline),
						RHS:         b.RHS,
						Remap:       b.Remap,
						Unbind:      b.Unbind,
						Description: b.Desc,
					},
					meta: sourceMeta{
						file: keymapFile,
						line: blockLine,
						col:  blockCol,
					},
					source: SourceTOML,
				})
			}
		}
	}

	if hooksBytes != nil {
		candHooks = nil
		loc := scanTOMLLocations(hooksBytes)
		var hdoc tomlHooksDoc
		md, err := toml.Decode(string(hooksBytes), &hdoc)
		if err != nil {
			diags = append(diags, parseErrorDiagnostic(hooksFile, err))
		} else {
			for _, uk := range md.Undecoded() {
				line, col := loc.lookupUndecoded(uk)
				diags = append(diags, Diagnostic{
					File:    hooksFile,
					Line:    line,
					Column:  col,
					Code:    "ERR_UNKNOWN_KEY",
					Message: fmt.Sprintf("unknown configuration key %q", uk.String()),
				})
			}

			for i, h := range hdoc.Hooks {
				blockLine, blockCol := loc.arrayBlock("hook", i)

				ev := HookEvent(h.Event)
				if !IsValidHookEvent(ev) {
					line, col := loc.arrayBlockKey("hook", i, "event", blockLine, blockCol)
					diags = append(diags, Diagnostic{
						File:    hooksFile,
						Line:    line,
						Column:  col,
						Code:    "ERR_UNKNOWN_HOOK_EVENT",
						Message: fmt.Sprintf("unknown hook event %q in [[hook]]", h.Event),
					})
				}

				if h.Filter.Context != "" && h.Filter.Context != "*" && !IsValidContext(Context(h.Filter.Context)) {
					line, col := loc.arrayBlockKey("hook", i, "filter", blockLine, blockCol)
					diags = append(diags, Diagnostic{
						File:    hooksFile,
						Line:    line,
						Column:  col,
						Code:    "ERR_UNKNOWN_CONTEXT",
						Message: fmt.Sprintf("unknown filter.context %q in [[hook]]", h.Filter.Context),
					})
				}

				filter := h.Filter
				if filter.Mode != "" && filter.Mode != "*" {
					parsedMode, modeOK := ParseModeAlias(filter.Mode)
					if !modeOK {
						line, col := loc.arrayBlockKey("hook", i, "filter", blockLine, blockCol)
						diags = append(diags, Diagnostic{
							File:    hooksFile,
							Line:    line,
							Column:  col,
							Code:    "ERR_UNKNOWN_MODE",
							Message: fmt.Sprintf("unknown filter.mode %q in [[hook]]", h.Filter.Mode),
						})
					} else {
						filter.Mode = string(parsedMode)
					}
				}

				if len(h.Pipeline) == 0 {
					line, col := loc.arrayBlockKey("hook", i, "pipeline", blockLine, blockCol)
					diags = append(diags, Diagnostic{
						File:    hooksFile,
						Line:    line,
						Column:  col,
						Code:    "ERR_INVALID_PIPELINE",
						Message: "[[hook]] pipeline must contain at least one step",
					})
				}
				for stepIdx, step := range h.Pipeline {
					if strings.TrimSpace(step.Action) == "" {
						line, col := loc.arrayBlockKey("hook", i, "pipeline", blockLine, blockCol)
						diags = append(diags, Diagnostic{
							File:    hooksFile,
							Line:    line,
							Column:  col,
							Code:    "ERR_INVALID_PIPELINE",
							Message: fmt.Sprintf("[[hook]] pipeline step %d has empty action", stepIdx),
						})
					}
				}

				candHooks = append(candHooks, HookRule{
					Event:    ev,
					Filter:   filter,
					Pipeline: clonePipeline(h.Pipeline),
				})
			}
		}
	}

	// Build candidate tables in isolation and run directed-graph remap cycle detection
	// before touching any live Engine field.
	var candActiveTable *bindingTable
	var candBaseTable *bindingTable
	if len(diags) == 0 {
		candBaseTable = buildBaseCanonicalTable(candPreset, candLeader)
		candActiveTable = buildBindingTable(candPreset, candLeader, e.builtinPluginRules, e.appRules, candTOMLRules, e.pluginRules)
		cycleDiags := detectRemapCycles(candActiveTable, keymapFile)
		if len(cycleDiags) > 0 {
			diags = append(diags, cycleDiags...)
		}
	}

	if len(diags) > 0 {
		e.SetDiagnostics(diags)
		return diags, fmt.Errorf("vim: TOML configuration error (%s: %s)", diags[0].Code, diags[0].Message)
	}

	// Atomic commit of validated candidate snapshot.
	e.preset = candPreset
	e.leader = candLeader
	e.whichKeyDelay = candDelay
	e.whichKeyDelaySet = candDelaySet
	e.timeoutLen = candTimeoutLen
	e.matchMode = candMatchMode
	e.tomlRules = candTOMLRules
	e.baseTable = candBaseTable
	e.activeTable = candActiveTable
	e.hooks = candHooks
	e.clearPendingState()
	e.SetDiagnostics(nil)
	return nil, nil
}

func parseErrorDiagnostic(file string, err error) Diagnostic {
	line, col := 1, 1
	msg := err.Error()
	var pe toml.ParseError
	if errors.As(err, &pe) {
		if pe.Position.Line > 0 {
			line = pe.Position.Line
		} else if pe.Line > 0 {
			line = pe.Line
		}
		if pe.Position.Col > 0 {
			col = pe.Position.Col
		}
		if pe.Message != "" {
			msg = pe.Message
		}
	}
	return Diagnostic{
		File:    file,
		Line:    line,
		Column:  col,
		Code:    "ERR_TOML_SYNTAX",
		Message: msg,
	}
}

func cloneRulesWithMeta(src []bindingRuleWithMeta) []bindingRuleWithMeta {
	if len(src) == 0 {
		return nil
	}
	out := make([]bindingRuleWithMeta, len(src))
	for i, item := range src {
		out[i] = bindingRuleWithMeta{
			rule: BindingRule{
				Mode:        item.rule.Mode,
				Context:     item.rule.Context,
				Sequence:    item.rule.Sequence,
				ActionID:    item.rule.ActionID,
				Args:        cloneStringMap(item.rule.Args),
				Pipeline:    clonePipeline(item.rule.Pipeline),
				RHS:         item.rule.RHS,
				Remap:       item.rule.Remap,
				Unbind:      item.rule.Unbind,
				Description: item.rule.Description,
			},
			meta:   item.meta,
			source: item.source,
		}
	}
	return out
}

type lineCol struct {
	line int
	col  int
}

type blockLocation struct {
	header lineCol
	keys   map[string]lineCol
}

type tomlLocations struct {
	top    map[string]lineCol
	arrays map[string][]*blockLocation
}

func scanTOMLLocations(data []byte) tomlLocations {
	loc := tomlLocations{
		top:    make(map[string]lineCol),
		arrays: make(map[string][]*blockLocation),
	}
	lines := strings.Split(string(data), "\n")
	var currentBlock *blockLocation

	for idx, rawLine := range lines {
		lineNo := idx + 1
		stripped := stripTOMLComment(rawLine)
		trimmed := strings.TrimSpace(stripped)
		if trimmed == "" {
			continue
		}
		firstCol := strings.Index(rawLine, trimmed[:1]) + 1
		if firstCol <= 0 {
			firstCol = 1
		}

		if strings.HasPrefix(trimmed, "[[") && strings.HasSuffix(trimmed, "]]") {
			name := strings.TrimSpace(trimmed[2 : len(trimmed)-2])
			blk := &blockLocation{
				header: lineCol{line: lineNo, col: firstCol},
				keys:   make(map[string]lineCol),
			}
			loc.arrays[name] = append(loc.arrays[name], blk)
			currentBlock = blk
			continue
		}
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			currentBlock = nil
			continue
		}

		if eq := strings.IndexByte(trimmed, '='); eq > 0 {
			keyName := strings.Trim(strings.TrimSpace(trimmed[:eq]), `"'`)
			if keyName != "" {
				pos := lineCol{line: lineNo, col: firstCol}
				if currentBlock != nil {
					if _, exists := currentBlock.keys[keyName]; !exists {
						currentBlock.keys[keyName] = pos
					}
				} else {
					if _, exists := loc.top[keyName]; !exists {
						loc.top[keyName] = pos
					}
				}
			}
		}
	}

	return loc
}

func stripTOMLComment(line string) string {
	var inSingle, inDouble, escaped bool
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if escaped {
			escaped = false
			continue
		}
		if inDouble && ch == '\\' {
			escaped = true
			continue
		}
		if ch == '"' && !inSingle {
			inDouble = !inDouble
			continue
		}
		if ch == '\'' && !inDouble {
			inSingle = !inSingle
			continue
		}
		if ch == '#' && !inSingle && !inDouble {
			return line[:i]
		}
	}
	return line
}

func (l tomlLocations) topKey(key string) (int, int) {
	if pos, ok := l.top[key]; ok && pos.line > 0 {
		return pos.line, pos.col
	}
	return 1, 1
}

func (l tomlLocations) arrayBlock(arrayName string, idx int) (int, int) {
	blocks := l.arrays[arrayName]
	if idx >= 0 && idx < len(blocks) {
		return blocks[idx].header.line, blocks[idx].header.col
	}
	return 1, 1
}

func (l tomlLocations) arrayBlockKey(arrayName string, idx int, key string, fallbackLine, fallbackCol int) (int, int) {
	blocks := l.arrays[arrayName]
	if idx >= 0 && idx < len(blocks) {
		if pos, ok := blocks[idx].keys[key]; ok && pos.line > 0 {
			return pos.line, pos.col
		}
	}
	if fallbackLine > 0 {
		return fallbackLine, max(1, fallbackCol)
	}
	return 1, 1
}

func (l tomlLocations) lookupUndecoded(uk toml.Key) (int, int) {
	if len(uk) == 0 {
		return 1, 1
	}
	if len(uk) == 1 {
		return l.topKey(uk[0])
	}
	if blocks, ok := l.arrays[uk[0]]; ok {
		lastKey := uk[len(uk)-1]
		for _, blk := range blocks {
			if pos, found := blk.keys[lastKey]; found && pos.line > 0 {
				return pos.line, pos.col
			}
		}
		if len(blocks) > 0 {
			return blocks[0].header.line, blocks[0].header.col
		}
	}
	return l.topKey(uk[0])
}
