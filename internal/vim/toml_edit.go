package vim

import (
	"fmt"
	"strings"

	"github.com/BurntSushi/toml"
)

// BindingSlot identifies a canonical (Mode, Context, Sequence) keymap entry slot.
type BindingSlot struct {
	Mode     Mode
	Context  Context
	Sequence string
}

// KeymapSetRequest describes an Add or Replace edit against keymap.toml.
type KeymapSetRequest struct {
	ActionID        string
	NewMode         Mode
	NewContext      Context
	NewSequence     string
	Description     string
	ReplaceOld      *BindingSlot // nil = Add; non-nil = replace/edit an existing binding
	ReplaceOldIsDef bool         // true if ReplaceOld came from Preset/BuiltinPlugin/App -> emit unbind=true
}

type canonicalSlot struct {
	mode Mode
	ctx  Context
	seq  string
}

type parsedBindBlock struct {
	raw       string
	slot      canonicalSlot
	slotValid bool
	action    string
	rhs       string
	unbind    bool
}

// PatchKeymapSetBinding performs a comment-preserving Add or Replace edit on a
// keymap.toml document, keeping all untouched preamble settings/comments and
// untouched [[bind]] blocks (including [[bind.pipeline]] / [bind.args]) verbatim.
func PatchKeymapSetBinding(raw, defaultHeader, leader string, req KeymapSetRequest) (string, error) {
	actionID := strings.TrimSpace(req.ActionID)
	if actionID == "" {
		return "", fmt.Errorf("vim: keymap bind action_id must not be empty")
	}
	if !IsValidMode(req.NewMode) {
		return "", fmt.Errorf("vim: invalid mode %q", req.NewMode)
	}
	if !IsValidContext(req.NewContext) {
		return "", fmt.Errorf("vim: invalid context %q", req.NewContext)
	}

	var preamble string
	var blocks []parsedBindBlock
	var effectiveLeader string
	if strings.TrimSpace(raw) == "" {
		preamble = strings.TrimRight(defaultHeader, " \t\r\n")
		effectiveLeader = resolveKeymapEditLeader(leader, preamble)
	} else {
		var err error
		preamble, blocks, effectiveLeader, err = parseKeymapTOML(raw, leader)
		if err != nil {
			return "", err
		}
	}

	newTokens := normalizeChordTokens(splitChordSequence(req.NewSequence), effectiveLeader)
	if len(newTokens) == 0 {
		return "", fmt.Errorf("vim: keymap bind sequence must not be empty")
	}
	newSlot := canonicalSlot{
		mode: req.NewMode,
		ctx:  req.NewContext,
		seq:  strings.Join(newTokens, ""),
	}

	var oldSlot canonicalSlot
	hasReplaceOld := req.ReplaceOld != nil
	if hasReplaceOld {
		if !IsValidMode(req.ReplaceOld.Mode) {
			return "", fmt.Errorf("vim: invalid replace mode %q", req.ReplaceOld.Mode)
		}
		if !IsValidContext(req.ReplaceOld.Context) {
			return "", fmt.Errorf("vim: invalid replace context %q", req.ReplaceOld.Context)
		}
		oldTokens := normalizeChordTokens(splitChordSequence(req.ReplaceOld.Sequence), effectiveLeader)
		if len(oldTokens) == 0 {
			return "", fmt.Errorf("vim: replace sequence must not be empty")
		}
		oldSlot = canonicalSlot{
			mode: req.ReplaceOld.Mode,
			ctx:  req.ReplaceOld.Context,
			seq:  strings.Join(oldTokens, ""),
		}
	}

	if hasReplaceOld && oldSlot != newSlot {
		blocks = removeBlocksBySlot(blocks, oldSlot)
		if req.ReplaceOldIsDef {
			blocks = append(blocks, parsedBindBlock{
				raw:       formatUnbindBlock(*req.ReplaceOld),
				slot:      oldSlot,
				slotValid: true,
				unbind:    true,
			})
		}
	}

	blocks = removeBlocksBySlot(blocks, newSlot)
	blocks = append(blocks, parsedBindBlock{
		raw:       formatBindBlock(req.NewMode, req.NewContext, req.NewSequence, actionID, req.Description),
		slot:      newSlot,
		slotValid: true,
		action:    actionID,
	})

	return renderKeymapTOML(preamble, blocks), nil
}

// PatchKeymapRemoveBinding removes any [[bind]] block matching slot from raw,
// and when isDefault is true appends an explicit unbind = true block to mask
// the underlying Preset/BuiltinPlugin/App binding.
func PatchKeymapRemoveBinding(raw, defaultHeader, leader string, slot BindingSlot, isDefault bool) (string, error) {
	if !IsValidMode(slot.Mode) {
		return "", fmt.Errorf("vim: invalid mode %q", slot.Mode)
	}
	if !IsValidContext(slot.Context) {
		return "", fmt.Errorf("vim: invalid context %q", slot.Context)
	}

	var preamble string
	var blocks []parsedBindBlock
	var effectiveLeader string
	if strings.TrimSpace(raw) == "" {
		preamble = strings.TrimRight(defaultHeader, " \t\r\n")
		effectiveLeader = resolveKeymapEditLeader(leader, preamble)
	} else {
		var err error
		preamble, blocks, effectiveLeader, err = parseKeymapTOML(raw, leader)
		if err != nil {
			return "", err
		}
	}

	tokens := normalizeChordTokens(splitChordSequence(slot.Sequence), effectiveLeader)
	if len(tokens) == 0 {
		return "", fmt.Errorf("vim: keymap remove sequence must not be empty")
	}
	target := canonicalSlot{
		mode: slot.Mode,
		ctx:  slot.Context,
		seq:  strings.Join(tokens, ""),
	}

	blocks = removeBlocksBySlot(blocks, target)
	if isDefault {
		blocks = append(blocks, parsedBindBlock{
			raw:       formatUnbindBlock(slot),
			slot:      target,
			slotValid: true,
			unbind:    true,
		})
	}

	return renderKeymapTOML(preamble, blocks), nil
}

// PatchKeymapResetAction removes all [[bind]] blocks targeting actionID as well
// as any unbind = true blocks masking any slot in defaultSlots, restoring
// actionID to its default bindings while preserving all other TOML entries.
func PatchKeymapResetAction(raw, leader, actionID string, defaultSlots []BindingSlot) (string, error) {
	actionID = strings.TrimSpace(actionID)
	if actionID == "" {
		return "", fmt.Errorf("vim: reset action_id must not be empty")
	}
	if strings.TrimSpace(raw) == "" {
		return "", nil
	}

	preamble, blocks, effectiveLeader, err := parseKeymapTOML(raw, leader)
	if err != nil {
		return "", err
	}

	defaultSet := make(map[canonicalSlot]bool, len(defaultSlots))
	for _, ds := range defaultSlots {
		mode, modeOK := ParseModeAlias(string(ds.Mode))
		if !modeOK {
			return "", fmt.Errorf("vim: invalid default slot mode %q", ds.Mode)
		}
		ctx := ds.Context
		if ctx == "" {
			ctx = CtxGlobal
		}
		if !IsValidContext(ctx) {
			return "", fmt.Errorf("vim: invalid default slot context %q", ds.Context)
		}
		tokens := normalizeChordTokens(splitChordSequence(ds.Sequence), effectiveLeader)
		if len(tokens) == 0 {
			return "", fmt.Errorf("vim: default slot sequence must not be empty")
		}
		defaultSet[canonicalSlot{
			mode: mode,
			ctx:  ctx,
			seq:  strings.Join(tokens, ""),
		}] = true
	}

	kept := make([]parsedBindBlock, 0, len(blocks))
	for _, blk := range blocks {
		if blk.action == actionID {
			continue
		}
		if blk.unbind && blk.slotValid && defaultSet[blk.slot] {
			continue
		}
		kept = append(kept, blk)
	}

	return renderKeymapTOML(preamble, kept), nil
}

// PatchKeymapResetAll preserves the top-level preamble (settings and comments
// before the first [[bind]] header) verbatim and removes all [[bind]] blocks.
func PatchKeymapResetAll(raw string) string {
	preamble, _ := splitKeymapPreambleAndBlocks(raw)
	trimmed := strings.TrimRight(preamble, " \t\r\n")
	if trimmed == "" {
		return ""
	}
	return trimmed + "\n"
}

func parseKeymapTOML(raw, leader string) (string, []parsedBindBlock, string, error) {
	preamble, rawBlocks := splitKeymapPreambleAndBlocks(raw)
	effectiveLeader := resolveKeymapEditLeader(leader, preamble)

	blocks := make([]parsedBindBlock, 0, len(rawBlocks))
	for idx, rawBlock := range rawBlocks {
		var doc struct {
			Binds []tomlBindRule `toml:"bind"`
		}
		if _, err := toml.Decode(rawBlock, &doc); err != nil {
			return "", nil, "", fmt.Errorf("vim: parse keymap.toml [[bind]] block %d: %w", idx+1, err)
		}
		blk := parsedBindBlock{raw: rawBlock}
		if len(doc.Binds) > 0 {
			b := doc.Binds[0]
			mode, modeOK := ParseModeAlias(b.Mode)
			ctx := CtxGlobal
			if b.Context != "" {
				ctx = Context(b.Context)
			}
			tokens := normalizeChordTokens(splitChordSequence(b.Keys), effectiveLeader)
			if modeOK && IsValidContext(ctx) && len(tokens) > 0 {
				blk.slot = canonicalSlot{
					mode: mode,
					ctx:  ctx,
					seq:  strings.Join(tokens, ""),
				}
				blk.slotValid = true
			}
			blk.action = b.Action
			blk.rhs = b.RHS
			blk.unbind = b.Unbind
		}
		blocks = append(blocks, blk)
	}

	return preamble, blocks, effectiveLeader, nil
}

func resolveKeymapEditLeader(leader, preamble string) string {
	if strings.TrimSpace(leader) != "" {
		return normalizeLeader(leader)
	}
	if strings.TrimSpace(preamble) != "" {
		var preDoc struct {
			Leader string `toml:"leader"`
		}
		if _, err := toml.Decode(preamble, &preDoc); err == nil && preDoc.Leader != "" {
			return normalizeLeader(preDoc.Leader)
		}
	}
	return defaultLeaderKey
}

func splitKeymapPreambleAndBlocks(raw string) (string, []string) {
	if raw == "" {
		return "", nil
	}
	lines := strings.Split(raw, "\n")
	var headerLines []int
	var inTripleDouble, inTripleSingle bool

	for idx, line := range lines {
		if !inTripleDouble && !inTripleSingle && isBindArrayHeader(line) {
			headerLines = append(headerLines, idx)
		}
		inTripleDouble, inTripleSingle = advanceTOMLMultilineState(line, inTripleDouble, inTripleSingle)
	}

	if len(headerLines) == 0 {
		return raw, nil
	}

	blockStarts := make([]int, len(headerLines))
	blockStarts[0] = headerLines[0]
	if headerLines[0] > 0 {
		s := headerLines[0]
		for s > 0 && strings.HasPrefix(strings.TrimSpace(strings.TrimSuffix(lines[s-1], "\r")), "#") {
			s--
		}
		if s < headerLines[0] && s > 0 && strings.TrimSpace(strings.TrimSuffix(lines[s-1], "\r")) == "" {
			blockStarts[0] = s
		}
	}
	preamble := strings.Join(lines[:blockStarts[0]], "\n")

	for i := 1; i < len(headerLines); i++ {
		s := headerLines[i]
		for s-1 > headerLines[i-1] {
			prev := strings.TrimSpace(strings.TrimSuffix(lines[s-1], "\r"))
			if strings.HasPrefix(prev, "#") {
				s--
				continue
			}
			break
		}
		blockStarts[i] = s
	}

	blocks := make([]string, 0, len(headerLines))
	for i := 0; i < len(headerLines); i++ {
		end := len(lines)
		if i+1 < len(headerLines) {
			end = blockStarts[i+1]
		}
		rawBlock := trimBlankEdgeLines(strings.Join(lines[blockStarts[i]:end], "\n"))
		blocks = append(blocks, rawBlock)
	}
	return preamble, blocks
}

func isBindArrayHeader(line string) bool {
	cleaned := strings.TrimSpace(stripTOMLComment(strings.TrimSuffix(line, "\r")))
	if !strings.HasPrefix(cleaned, "[[") || !strings.HasSuffix(cleaned, "]]") {
		return false
	}
	inner := strings.TrimSpace(cleaned[2 : len(cleaned)-2])
	inner = strings.Trim(inner, `"'`)
	return inner == "bind"
}

func advanceTOMLMultilineState(line string, inTripleDouble, inTripleSingle bool) (bool, bool) {
	line = strings.TrimSuffix(line, "\r")
	var inDouble, inSingle, escaped bool

	for i := 0; i < len(line); {
		if inTripleDouble {
			if line[i] == '\\' && i+1 < len(line) {
				i += 2
				continue
			}
			if strings.HasPrefix(line[i:], `"""`) {
				inTripleDouble = false
				i += 3
				continue
			}
			i++
			continue
		}
		if inTripleSingle {
			if strings.HasPrefix(line[i:], `'''`) {
				inTripleSingle = false
				i += 3
				continue
			}
			i++
			continue
		}
		if inDouble {
			if escaped {
				escaped = false
				i++
				continue
			}
			if line[i] == '\\' {
				escaped = true
				i++
				continue
			}
			if line[i] == '"' {
				inDouble = false
			}
			i++
			continue
		}
		if inSingle {
			if line[i] == '\'' {
				inSingle = false
			}
			i++
			continue
		}

		if line[i] == '#' {
			break
		}
		if strings.HasPrefix(line[i:], `"""`) {
			inTripleDouble = true
			i += 3
			continue
		}
		if strings.HasPrefix(line[i:], `'''`) {
			inTripleSingle = true
			i += 3
			continue
		}
		if line[i] == '"' {
			inDouble = true
			i++
			continue
		}
		if line[i] == '\'' {
			inSingle = true
			i++
			continue
		}
		i++
	}
	return inTripleDouble, inTripleSingle
}

func removeBlocksBySlot(blocks []parsedBindBlock, target canonicalSlot) []parsedBindBlock {
	if len(blocks) == 0 {
		return nil
	}
	out := make([]parsedBindBlock, 0, len(blocks))
	for _, blk := range blocks {
		if blk.slotValid && blk.slot == target {
			continue
		}
		out = append(out, blk)
	}
	return out
}

func formatBindKeys(seq string) string {
	tokens := splitChordSequence(seq)
	out := make([]string, 0, len(tokens))
	for _, tok := range tokens {
		if strings.EqualFold(tok, "<leader>") {
			out = append(out, "<Leader>")
			continue
		}
		out = append(out, canonicalizeSpecialToken(tok))
	}
	return strings.Join(out, "")
}

func formatBindBlock(mode Mode, ctx Context, seq, actionID, desc string) string {
	var b strings.Builder
	b.WriteString("[[bind]]\n")
	b.WriteString("mode = ")
	b.WriteString(quoteTOMLString(string(mode)))
	b.WriteString("\ncontext = ")
	b.WriteString(quoteTOMLString(string(ctx)))
	b.WriteString("\nkeys = ")
	b.WriteString(quoteTOMLString(formatBindKeys(seq)))
	b.WriteString("\naction = ")
	b.WriteString(quoteTOMLString(actionID))
	if strings.TrimSpace(desc) != "" {
		b.WriteString("\ndesc = ")
		b.WriteString(quoteTOMLString(desc))
	}
	return b.String()
}

func formatUnbindBlock(slot BindingSlot) string {
	var b strings.Builder
	b.WriteString("[[bind]]\n")
	b.WriteString("mode = ")
	b.WriteString(quoteTOMLString(string(slot.Mode)))
	b.WriteString("\ncontext = ")
	b.WriteString(quoteTOMLString(string(slot.Context)))
	b.WriteString("\nkeys = ")
	b.WriteString(quoteTOMLString(formatBindKeys(slot.Sequence)))
	b.WriteString("\nunbind = true")
	return b.String()
}

func quoteTOMLString(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 || r == 0x7f {
				fmt.Fprintf(&b, `\u%04X`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

func trimBlankEdgeLines(s string) string {
	lines := strings.Split(s, "\n")
	start := 0
	for start < len(lines) && strings.TrimSpace(lines[start]) == "" {
		start++
	}
	end := len(lines)
	for end > start && strings.TrimSpace(lines[end-1]) == "" {
		end--
	}
	if start >= end {
		return ""
	}
	return strings.Join(lines[start:end], "\n")
}

func renderKeymapTOML(preamble string, blocks []parsedBindBlock) string {
	parts := make([]string, 0, len(blocks)+1)
	trimmedPreamble := strings.TrimRight(preamble, " \t\r\n")
	if trimmedPreamble != "" {
		parts = append(parts, trimmedPreamble)
	}
	for _, blk := range blocks {
		trimmedBlock := trimBlankEdgeLines(blk.raw)
		if trimmedBlock != "" {
			parts = append(parts, trimmedBlock)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, "\n\n") + "\n"
}
