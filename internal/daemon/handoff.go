package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/pkg/protocol"
)

// Token budgeting constants for portable context handoffs.
const (
	DefaultHandoffTokenCap = 16000
	MinHandoffTokenCap     = 1024
	MaxHandoffTokenCap     = 64000
	EnvHandoffTokenCap     = "SKEIN_CONTEXT_HANDOFF_TOKEN_CAP"

	HandoffModeFull  = "full"
	HandoffModeDelta = "delta"

	handoffCompactMaxRunes = 240
	handoffReplayPageSize  = 500
)

var dataURIBase64RE = regexp.MustCompile(`data:[a-zA-Z0-9.+/-]+;base64,[A-Za-z0-9+/=\s]{32,}`)

// HandoffBuildOptions configures portable context handoff compilation from the event store.
type HandoffBuildOptions struct {
	SourceSessionID string
	SourceHarness   protocol.HarnessKind
	TargetHarness   protocol.HarnessKind
	Mode            string // "full" | "delta"
	AfterSeq        uint64
	TokenCap        int
	Note            string
}

type handoffHistoryItem struct {
	seq      uint64
	kind     string // "user" | "steer" | "assistant" | "command" | "edit" | "plan" | "handoff" | "subagent"
	text     string
	toolName string
	cmdText  string
	status   string
	output   string
}

// ResolveHandoffTokenCap resolves the token budget cap for a portable handoff packet:
// if override > 0, clamps to [MinHandoffTokenCap, MaxHandoffTokenCap]; otherwise parses
// SKEIN_CONTEXT_HANDOFF_TOKEN_CAP if valid, falling back to DefaultHandoffTokenCap, and clamps.
func ResolveHandoffTokenCap(override int) int {
	capVal := DefaultHandoffTokenCap
	if override > 0 {
		capVal = override
	} else if raw := strings.TrimSpace(os.Getenv(EnvHandoffTokenCap)); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil {
			capVal = parsed
		}
	}
	if capVal < MinHandoffTokenCap {
		return MinHandoffTokenCap
	}
	if capVal > MaxHandoffTokenCap {
		return MaxHandoffTokenCap
	}
	return capVal
}

// compactHandoffText collapses all consecutive whitespace runs to a single space,
// trims surrounding whitespace, and truncates to maxRunes (ending with "...") when exceeded.
func compactHandoffText(raw string, maxRunes int) string {
	sanitized := sanitizeHandoffText(raw)
	collapsed := strings.Join(strings.Fields(sanitized), " ")
	if collapsed == "" || maxRunes <= 0 {
		return collapsed
	}
	runes := []rune(collapsed)
	if len(runes) <= maxRunes {
		return collapsed
	}
	if maxRunes <= 3 {
		return string(runes[:maxRunes])
	}
	return string(runes[:maxRunes-3]) + "..."
}

// estimateTokens computes a deterministic byte-based token estimate: (len(s)+3)/4
// (0 for empty strings, minimum 1 for non-empty strings).
func estimateTokens(s string) int {
	if len(s) == 0 {
		return 0
	}
	return (len(s) + 3) / 4
}

func sanitizeHandoffText(raw string) string {
	if raw == "" {
		return ""
	}
	cleaned := strings.ReplaceAll(raw, "\x00", "")
	cleaned = dataURIBase64RE.ReplaceAllString(cleaned, "[binary omitted]")
	return cleaned
}

func truncateUTF8Bytes(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	if maxBytes <= 3 {
		// Find largest valid UTF-8 prefix <= maxBytes.
		cut := maxBytes
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		return s[:cut]
	}
	limit := maxBytes - 3
	for limit > 0 && !utf8.RuneStart(s[limit]) {
		limit--
	}
	return strings.TrimRight(s[:limit], " \t\r\n") + "..."
}

// BuildContextHandoff compiles a token-budgeted, deterministic ContextHandoffPacket from
// source session canonical events in st, preserving the 6 canonical turn item types
// while skipping thought deltas, message deltas, raw approvals, and binary/image blobs.
func BuildContextHandoff(ctx context.Context, st *store.Store, opts HandoffBuildOptions) (protocol.ContextHandoffPacket, error) {
	sourceID := strings.TrimSpace(opts.SourceSessionID)
	if sourceID == "" {
		return protocol.ContextHandoffPacket{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"source_session_id is required",
			nil,
		)
	}
	if st == nil {
		return protocol.ContextHandoffPacket{}, protocol.NewRPCError(
			protocol.CodeInternalError,
			protocol.ErrInternal,
			"handoff store is nil",
			nil,
		)
	}

	sourceHarness := opts.SourceHarness
	var wtPath, projRoot string
	if sess, err := st.GetSession(ctx, sourceID); err == nil {
		if sourceHarness == "" {
			sourceHarness = sess.Harness
		}
		if sess.SourceContext != nil {
			wtPath = strings.TrimSpace(sess.SourceContext.WorktreePath)
			projRoot = strings.TrimSpace(sess.SourceContext.RepoRoot)
		}
		if wtPath == "" && strings.TrimSpace(sess.WorktreeID) != "" {
			if wt, wtErr := st.GetWorktree(ctx, sess.WorktreeID); wtErr == nil {
				wtPath = strings.TrimSpace(wt.Path)
			}
		}
		if projRoot == "" && strings.TrimSpace(sess.ProjectID) != "" {
			if proj, pErr := st.GetProject(ctx, sess.ProjectID); pErr == nil {
				projRoot = strings.TrimSpace(proj.RootPath)
			}
		}
	}

	mode := strings.TrimSpace(opts.Mode)
	if mode == "" {
		if opts.AfterSeq > 0 {
			mode = HandoffModeDelta
		} else {
			mode = HandoffModeFull
		}
	}
	afterSeq := opts.AfterSeq
	if mode == HandoffModeFull {
		afterSeq = 0
	}

	tokenCap := ResolveHandoffTokenCap(opts.TokenCap)

	var originalRequest string
	if afterSeq > 0 {
		var err error
		originalRequest, err = findOriginalUserRequest(ctx, st, sourceID)
		if err != nil {
			return protocol.ContextHandoffPacket{}, err
		}
	}

	events, err := replayAllSessionEvents(ctx, st, sourceID, afterSeq)
	if err != nil {
		return protocol.ContextHandoffPacket{}, err
	}

	fromSeq := afterSeq
	toSeq := afterSeq
	if len(events) > 0 {
		fromSeq = events[0].Seq
		toSeq = events[len(events)-1].Seq
	}

	var (
		items          []handoffHistoryItem
		changedFiles   []string
		changedFileSet = make(map[string]struct{})
		latestPlan     []protocol.PlanStep
		diffAdditions  int
		diffDeletions  int
		hasDiffStats   bool
		lastDiffSig    string
		toolItemByID        = make(map[string]int)
		toolKindByID        = make(map[string]string)
		subagentItemByEntry = make(map[string]int)
	)

	addChangedFile := func(path string) {
		p := normalizePeerPath(path, wtPath, projRoot)
		if p == "" {
			return
		}
		if _, exists := changedFileSet[p]; exists {
			return
		}
		changedFileSet[p] = struct{}{}
		changedFiles = append(changedFiles, p)
	}

	for _, env := range events {
		switch env.Type {
		// Explicitly skip streaming deltas, reasoning thoughts, approvals, and lifecycle noise.
		case protocol.EventThoughtDelta,
			protocol.EventMessageDelta,
			protocol.EventApprovalRequested,
			protocol.EventApprovalResolved,
			protocol.EventSessionCreated,
			protocol.EventSessionUpdated,
			protocol.EventTurnCompleted,
			protocol.EventSessionError:
			continue

		// 1. User messages
		case protocol.EventTurnStarted:
			var p protocol.TurnStartedPayload
			if json.Unmarshal(env.Payload, &p) != nil {
				continue
			}
			cleanPrompt := strings.TrimSpace(sanitizeHandoffText(p.Prompt))
			if cleanPrompt == "" {
				continue
			}
			if originalRequest == "" {
				originalRequest = cleanPrompt
			}
			items = append(items, handoffHistoryItem{
				seq:  env.Seq,
				kind: "user",
				text: cleanPrompt,
			})

		case protocol.EventTurnSteered:
			var p protocol.TurnSteeredPayload
			if json.Unmarshal(env.Payload, &p) != nil {
				continue
			}
			cleanInstr := strings.TrimSpace(sanitizeHandoffText(p.Instruction))
			if cleanInstr == "" && len(p.Annotations) > 0 {
				var parts []string
				for _, ann := range p.Annotations {
					norm := normalizePeerPath(ann.FilePath, wtPath, projRoot)
					addChangedFile(norm)
					displayPath := norm
					if displayPath == "" {
						displayPath = ann.FilePath
					}
					parts = append(parts, fmt.Sprintf("%s:%d %s", displayPath, ann.Line, strings.TrimSpace(ann.Comment)))
				}
				cleanInstr = strings.Join(parts, "; ")
			} else {
				for _, ann := range p.Annotations {
					addChangedFile(ann.FilePath)
				}
			}
			if cleanInstr == "" {
				continue
			}
			items = append(items, handoffHistoryItem{
				seq:  env.Seq,
				kind: "steer",
				text: cleanInstr,
			})

		// 2. Assistant messages
		case protocol.EventMessageCompleted:
			var p protocol.MessageCompletedPayload
			if json.Unmarshal(env.Payload, &p) != nil {
				continue
			}
			cleanContent := strings.TrimSpace(sanitizeHandoffText(p.Content))
			if cleanContent == "" {
				continue
			}
			items = append(items, handoffHistoryItem{
				seq:  env.Seq,
				kind: "assistant",
				text: cleanContent,
			})

		// 3, 4, 6. WorkLog entries (commands, edits, prior handoffs, delegated subagents)
		case protocol.EventWorkLogEntry:
			var p protocol.WorkLogPayload
			if json.Unmarshal(env.Payload, &p) != nil {
				continue
			}
			if len(p.FilePaths) > 0 {
				normPaths := make([]string, 0, len(p.FilePaths))
				for _, fp := range p.FilePaths {
					if norm := normalizePeerPath(fp, wtPath, projRoot); norm != "" {
						addChangedFile(norm)
						normPaths = append(normPaths, norm)
					}
				}
				p.FilePaths = normPaths
			}
			if p.Subagent != nil {
				summary := formatWorkLogSubagentSummary(p)
				if summary != "" {
					compact := compactHandoffText(summary, handoffCompactMaxRunes)
					dedupKey := strings.TrimSpace(p.EntryID)
					if dedupKey == "" && strings.TrimSpace(p.Subagent.ChildSessionID) != "" {
						dedupKey = "child:" + strings.TrimSpace(p.Subagent.ChildSessionID)
					}
					if dedupKey != "" {
						if idx, exists := subagentItemByEntry[dedupKey]; exists {
							items[idx].seq = env.Seq
							items[idx].text = compact
							continue
						}
					}
					idx := len(items)
					items = append(items, handoffHistoryItem{
						seq:  env.Seq,
						kind: "subagent",
						text: compact,
					})
					if dedupKey != "" {
						subagentItemByEntry[dedupKey] = idx
					}
				}
				continue
			}
			kind := strings.ToLower(strings.TrimSpace(p.Kind))
			switch kind {
			case "command":
				summary := formatWorkLogSummary(p)
				if summary != "" {
					items = append(items, handoffHistoryItem{
						seq:  env.Seq,
						kind: "command",
						text: compactHandoffText(summary, handoffCompactMaxRunes),
					})
				}
			case "edit":
				summary := formatWorkLogEditSummary(p)
				if summary != "" {
					items = append(items, handoffHistoryItem{
						seq:  env.Seq,
						kind: "edit",
						text: compactHandoffText(summary, handoffCompactMaxRunes),
					})
				}
			case "handoff", "subagent":
				summary := formatWorkLogSummary(p)
				if summary != "" {
					items = append(items, handoffHistoryItem{
						seq:  env.Seq,
						kind: "handoff",
						text: compactHandoffText(summary, handoffCompactMaxRunes),
					})
				}
			}

		// 3 & 4. Tool call command executions & file edit locations
		case protocol.EventToolCallStarted:
			var p protocol.ToolCallPayload
			if json.Unmarshal(env.Payload, &p) != nil {
				continue
			}
			tcKind := strings.ToLower(strings.TrimSpace(p.Kind))
			if p.ToolCallID != "" {
				toolKindByID[p.ToolCallID] = tcKind
			}
			if tcKind == "edit" {
				for _, loc := range p.Locations {
					addChangedFile(loc.Path)
				}
				continue
			}
			if isCommandToolCall(tcKind, p.Name) {
				cmdText := extractCommandSummary(p.Name, p.Input)
				item := handoffHistoryItem{
					seq:      env.Seq,
					kind:     "command",
					toolName: strings.TrimSpace(p.Name),
					cmdText:  cmdText,
					status:   strings.TrimSpace(p.Status),
				}
				item.text = formatCommandToolItem(item)
				idx := len(items)
				items = append(items, item)
				if p.ToolCallID != "" {
					toolItemByID[p.ToolCallID] = idx
				}
			}

		case protocol.EventToolCallUpdated:
			var p protocol.ToolCallUpdatePayload
			if json.Unmarshal(env.Payload, &p) != nil {
				continue
			}
			if tcKind := toolKindByID[p.ToolCallID]; tcKind == "edit" || p.Additions > 0 || p.Deletions > 0 {
				for _, loc := range p.Locations {
					addChangedFile(loc.Path)
				}
			}
			if idx, ok := toolItemByID[p.ToolCallID]; ok {
				if stStr := strings.TrimSpace(p.Status); stStr != "" {
					items[idx].status = stStr
				}
				if out := strings.TrimSpace(sanitizeHandoffText(p.OutputDelta)); out != "" {
					if items[idx].output == "" {
						items[idx].output = out
					} else if len(items[idx].output) < 400 {
						items[idx].output += " " + out
					}
				}
				items[idx].text = formatCommandToolItem(items[idx])
			}

		// 4. File changes from DiffUpdated
		case protocol.EventDiffUpdated:
			var p protocol.DiffUpdatedPayload
			if json.Unmarshal(env.Payload, &p) != nil {
				continue
			}
			var paths []string
			for _, f := range p.Files {
				if fp := normalizePeerPath(f.Path, wtPath, projRoot); fp != "" {
					addChangedFile(fp)
					paths = append(paths, fp)
				}
			}
			diffAdditions = p.TotalAdditions
			diffDeletions = p.TotalDeletions
			hasDiffStats = true
			if len(paths) > 0 {
				sig := fmt.Sprintf("%s|+%d|-%d", strings.Join(paths, ","), p.TotalAdditions, p.TotalDeletions)
				if sig != lastDiffSig {
					lastDiffSig = sig
					desc := fmt.Sprintf("Modified %d files (+%d/-%d): %s", len(paths), p.TotalAdditions, p.TotalDeletions, strings.Join(paths, ", "))
					items = append(items, handoffHistoryItem{
						seq:  env.Seq,
						kind: "edit",
						text: compactHandoffText(desc, handoffCompactMaxRunes),
					})
				}
			}

		// 5. Checkpoints / Plans
		case protocol.EventPlanUpdated:
			var p protocol.PlanUpdatedPayload
			if json.Unmarshal(env.Payload, &p) != nil {
				continue
			}
			if len(p.Steps) > 0 {
				latestPlan = make([]protocol.PlanStep, len(p.Steps))
				copy(latestPlan, p.Steps)
				doneCount := 0
				var titles []string
				for _, step := range p.Steps {
					if strings.EqualFold(strings.TrimSpace(step.Status), "done") {
						doneCount++
					}
					if t := strings.TrimSpace(step.Title); t != "" {
						titles = append(titles, fmt.Sprintf("[%s] %s", step.Status, t))
					}
				}
				summary := fmt.Sprintf("Plan (%d/%d done, %d changed files): %s", doneCount, len(p.Steps), len(changedFiles), strings.Join(titles, "; "))
				items = append(items, handoffHistoryItem{
					seq:  env.Seq,
					kind: "plan",
					text: compactHandoffText(summary, handoffCompactMaxRunes),
				})
			}
		}
	}

	note := strings.TrimSpace(sanitizeHandoffText(opts.Note))
	compactOrigReq := compactHandoffText(originalRequest, 800)

	now := time.Now().UTC()
	packet := protocol.ContextHandoffPacket{
		SourceSessionID: sourceID,
		SourceHarness:   sourceHarness,
		TargetHarness:   opts.TargetHarness,
		Mode:            mode,
		FromSeq:         fromSeq,
		ToSeq:           toSeq,
		TokenCap:        tokenCap,
		OriginalRequest: compactOrigReq,
		ChangedFiles:    changedFiles,
		PlanSteps:       latestPlan,
		GeneratedAt:     now,
	}

	// Empty PromptText if 0 eligible items and no note, changed files, or plan steps.
	if len(items) == 0 && note == "" && len(changedFiles) == 0 && len(latestPlan) == 0 {
		return packet, nil
	}

	maxBytes := tokenCap * 4
	openTag := fmt.Sprintf(
		"<portable_context_handoff mode=%q source_session=%q source_harness=%q target_harness=%q seq_range=\"%d..%d\">\n",
		mode, sourceID, string(sourceHarness), string(opts.TargetHarness), fromSeq, toSeq,
	)
	closeTag := "</portable_context_handoff>"

	headerBudgetBytes := maxBytes - len(openTag) - len(closeTag) - 64
	if len(items) > 0 {
		// Reserve at least 55% of total byte budget for recent history items.
		cappedHeader := (maxBytes * 45) / 100
		if cappedHeader < headerBudgetBytes {
			headerBudgetBytes = cappedHeader
		}
	}
	if headerBudgetBytes < 128 {
		headerBudgetBytes = 128
	}

	headerStr := buildHandoffHeader(compactOrigReq, note, changedFiles, diffAdditions, diffDeletions, hasDiffStats, latestPlan, headerBudgetBytes)

	// Walk eligible history items backward from newest to oldest, fitting strictly inside maxBytes.
	const historyWrapperReserve = 48 // `<history omitted_items="999999">\n</history>\n`
	remainingBytes := maxBytes - len(openTag) - len(headerStr) - len(closeTag) - historyWrapperReserve
	if remainingBytes < 0 {
		remainingBytes = 0
	}

	var selectedRev []string
	included := 0
	for i := len(items) - 1; i >= 0; i-- {
		line := formatHandoffHistoryLine(items[i]) + "\n"
		if len(line) <= remainingBytes {
			selectedRev = append(selectedRev, line)
			remainingBytes -= len(line)
			included++
			continue
		}
		if included == 0 && remainingBytes > 32 {
			prefix := fmt.Sprintf("[%s] ", items[i].kind)
			availText := remainingBytes - len(prefix) - 1
			if availText > 16 {
				truncLine := prefix + truncateUTF8Bytes(items[i].text, availText) + "\n"
				selectedRev = append(selectedRev, truncLine)
				remainingBytes -= len(truncLine)
				included++
			}
		}
		break
	}
	omitted := len(items) - included

	var out strings.Builder
	out.WriteString(openTag)
	out.WriteString(headerStr)
	if len(selectedRev) > 0 {
		if omitted > 0 {
			fmt.Fprintf(&out, "<history omitted_items=\"%d\">\n", omitted)
		} else {
			out.WriteString("<history>\n")
		}
		for i := len(selectedRev) - 1; i >= 0; i-- {
			out.WriteString(selectedRev[i])
		}
		out.WriteString("</history>\n")
	}
	out.WriteString(closeTag)

	promptText := out.String()
	if len(promptText) > maxBytes {
		innerMax := maxBytes - len(openTag) - len(closeTag) - 1
		if innerMax < 0 {
			innerMax = 0
		}
		inner := strings.TrimPrefix(promptText, openTag)
		inner = strings.TrimSuffix(inner, closeTag)
		promptText = openTag + truncateUTF8Bytes(inner, innerMax) + "\n" + closeTag
	}

	packet.IncludedItems = included
	packet.OmittedItems = omitted
	packet.PromptText = promptText
	packet.EstimatedTokens = estimateTokens(promptText)
	return packet, nil
}

func buildHandoffHeader(
	originalReq string,
	note string,
	changedFiles []string,
	diffAdd int,
	diffDel int,
	hasDiffStats bool,
	planSteps []protocol.PlanStep,
	budgetBytes int,
) string {
	var b strings.Builder

	if originalReq != "" {
		reqBudget := (budgetBytes * 35) / 100
		if reqBudget < 120 {
			reqBudget = 120
		}
		if rem := budgetBytes - b.Len() - 48; reqBudget > rem && rem > 32 {
			reqBudget = rem
		}
		reqBody := truncateUTF8Bytes(originalReq, reqBudget)
		fmt.Fprintf(&b, "<original_request>%s</original_request>\n", reqBody)
	}

	if note != "" {
		noteBudget := (budgetBytes * 25) / 100
		if noteBudget < 100 {
			noteBudget = 100
		}
		if rem := budgetBytes - b.Len() - 40; noteBudget > rem && rem > 32 {
			noteBudget = rem
		}
		if budgetBytes-b.Len() > 40 {
			noteBody := truncateUTF8Bytes(note, noteBudget)
			fmt.Fprintf(&b, "<handoff_note>%s</handoff_note>\n", noteBody)
		}
	}

	if len(changedFiles) > 0 {
		filesBudget := budgetBytes - b.Len()
		if len(planSteps) > 0 {
			filesBudget = (filesBudget * 50) / 100
		}
		if filesBudget > 64 {
			var fb strings.Builder
			if hasDiffStats {
				fmt.Fprintf(&fb, "<changed_files count=\"%d\" additions=\"+%d\" deletions=\"-%d\">\n", len(changedFiles), diffAdd, diffDel)
			} else {
				fmt.Fprintf(&fb, "<changed_files count=\"%d\">\n", len(changedFiles))
			}
			const closeFiles = "</changed_files>\n"
			const moreReserve = 28
			shown := 0
			for _, f := range changedFiles {
				line := "- " + f + "\n"
				if shown >= 40 || fb.Len()+len(line)+len(closeFiles)+moreReserve > filesBudget {
					fmt.Fprintf(&fb, "- ... (+%d more)\n", len(changedFiles)-shown)
					break
				}
				fb.WriteString(line)
				shown++
			}
			fb.WriteString(closeFiles)
			b.WriteString(fb.String())
		}
	}

	if len(planSteps) > 0 {
		planBudget := budgetBytes - b.Len()
		if planBudget > 48 {
			var pb strings.Builder
			pb.WriteString("<plan>\n")
			const closePlan = "</plan>\n"
			const moreReserve = 28
			shown := 0
			for _, step := range planSteps {
				st := strings.TrimSpace(step.Status)
				if st == "" {
					st = "pending"
				}
				line := fmt.Sprintf("- [%s] %s\n", st, compactHandoffText(step.Title, 160))
				if pb.Len()+len(line)+len(closePlan)+moreReserve > planBudget {
					fmt.Fprintf(&pb, "- ... (+%d more steps)\n", len(planSteps)-shown)
					break
				}
				pb.WriteString(line)
				shown++
			}
			pb.WriteString(closePlan)
			b.WriteString(pb.String())
		}
	}

	return b.String()
}

func formatHandoffHistoryLine(item handoffHistoryItem) string {
	return fmt.Sprintf("[%s] %s", item.kind, item.text)
}

func isCommandToolCall(kind, name string) bool {
	if kind == "execute" || kind == "command" {
		return true
	}
	lower := strings.ToLower(strings.TrimSpace(name))
	switch lower {
	case "shell", "bash", "sh", "exec", "command", "run_command", "terminal", "powershell", "pwsh":
		return true
	default:
		return false
	}
}

func extractCommandSummary(name string, rawInput json.RawMessage) string {
	cmd := ""
	if len(rawInput) > 0 {
		var obj map[string]any
		if json.Unmarshal(rawInput, &obj) == nil && len(obj) > 0 {
			for _, key := range []string{"command", "cmd", "CommandLine", "script"} {
				if v, ok := obj[key]; ok {
					if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
						cmd = strings.TrimSpace(s)
						break
					}
				}
			}
			if cmd == "" {
				if rawArgs, ok := obj["args"].([]any); ok && len(rawArgs) > 0 {
					var parts []string
					for _, a := range rawArgs {
						parts = append(parts, fmt.Sprint(a))
					}
					cmd = strings.Join(parts, " ")
				}
			}
		} else {
			var str string
			if json.Unmarshal(rawInput, &str) == nil {
				cmd = strings.TrimSpace(str)
			}
		}
	}
	name = strings.TrimSpace(name)
	if cmd == "" {
		return name
	}
	if name == "" {
		return cmd
	}
	return name + ": " + cmd
}

func formatCommandToolItem(item handoffHistoryItem) string {
	var parts []string
	if item.cmdText != "" {
		parts = append(parts, item.cmdText)
	} else if item.toolName != "" {
		parts = append(parts, item.toolName)
	}
	if item.status != "" {
		parts = append(parts, "("+item.status+")")
	}
	if item.output != "" {
		parts = append(parts, "-> "+item.output)
	}
	return compactHandoffText(strings.Join(parts, " "), handoffCompactMaxRunes)
}

func formatWorkLogSummary(p protocol.WorkLogPayload) string {
	var parts []string
	if t := strings.TrimSpace(p.Title); t != "" {
		parts = append(parts, t)
	}
	if s := strings.TrimSpace(p.Summary); s != "" {
		parts = append(parts, s)
	}
	if st := strings.TrimSpace(p.Status); st != "" && st != "done" {
		parts = append(parts, "("+st+")")
	}
	return strings.Join(parts, ": ")
}

func formatWorkLogEditSummary(p protocol.WorkLogPayload) string {
	var parts []string
	if t := strings.TrimSpace(p.Title); t != "" {
		parts = append(parts, t)
	}
	if len(p.FilePaths) > 0 {
		parts = append(parts, strings.Join(p.FilePaths, ", "))
	}
	if p.Additions > 0 || p.Deletions > 0 {
		parts = append(parts, fmt.Sprintf("+%d/-%d", p.Additions, p.Deletions))
	}
	if s := strings.TrimSpace(p.Summary); s != "" {
		parts = append(parts, s)
	}
	return strings.Join(parts, " ")
}

func formatWorkLogSubagentSummary(p protocol.WorkLogPayload) string {
	if p.Subagent == nil {
		return formatWorkLogSummary(p)
	}
	sa := p.Subagent
	role := strings.TrimSpace(sa.Role)
	if role == "" {
		role = "worker"
	}
	target := string(sa.Harness)
	if m := strings.TrimSpace(sa.Model); m != "" {
		if target != "" {
			target += "/"
		}
		target += m
	}

	var b strings.Builder
	b.WriteString(role)
	if target != "" {
		fmt.Fprintf(&b, " (%s)", target)
	}

	title := compactHandoffText(p.Title, 64)
	if title == "" {
		title = compactHandoffText(sa.Prompt, 64)
	}
	if title != "" {
		b.WriteString(": ")
		b.WriteString(title)
	}

	reply := compactHandoffText(sa.FinalReply, 140)
	if reply == "" {
		reply = compactHandoffText(p.Summary, 100)
	}
	if reply != "" {
		b.WriteString(" -> ")
		b.WriteString(reply)
	} else if st := strings.TrimSpace(p.Status); st != "" && st != "done" {
		fmt.Fprintf(&b, " (%s)", st)
	}

	if len(p.FilePaths) > 0 {
		shown := p.FilePaths
		suffix := ""
		if len(shown) > 4 {
			suffix = fmt.Sprintf(", +%d", len(shown)-4)
			shown = shown[:4]
		}
		b.WriteString(" [")
		b.WriteString(strings.Join(shown, ", "))
		b.WriteString(suffix)
		b.WriteByte(']')
	}
	return b.String()
}

func replayAllSessionEvents(ctx context.Context, st *store.Store, sessionID string, afterSeq uint64) ([]protocol.EventEnvelope, error) {
	var all []protocol.EventEnvelope
	cursor := afterSeq
	for {
		page, err := st.ReplayEvents(ctx, protocol.ReplayEventsParams{
			SessionID: sessionID,
			AfterSeq:  cursor,
			Limit:     handoffReplayPageSize,
		})
		if err != nil {
			return nil, err
		}
		if len(page.Events) == 0 {
			break
		}
		all = append(all, page.Events...)
		cursor = page.Events[len(page.Events)-1].Seq
		if !page.HasMore {
			break
		}
	}
	return all, nil
}

func findOriginalUserRequest(ctx context.Context, st *store.Store, sessionID string) (string, error) {
	var cursor uint64
	for {
		page, err := st.ReplayEvents(ctx, protocol.ReplayEventsParams{
			SessionID: sessionID,
			AfterSeq:  cursor,
			Limit:     handoffReplayPageSize,
		})
		if err != nil {
			return "", err
		}
		if len(page.Events) == 0 {
			return "", nil
		}
		for _, env := range page.Events {
			if env.Type == protocol.EventTurnStarted {
				var p protocol.TurnStartedPayload
				if json.Unmarshal(env.Payload, &p) == nil {
					if clean := strings.TrimSpace(sanitizeHandoffText(p.Prompt)); clean != "" {
						return clean, nil
					}
				}
			}
		}
		cursor = page.Events[len(page.Events)-1].Seq
		if !page.HasMore {
			return "", nil
		}
	}
}
