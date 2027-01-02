package acp

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	acp "github.com/coder/acp-go-sdk"
	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	defaultUnsolicitedSettleDelay = 2500 * time.Millisecond
	defaultBgPollInitial          = 1500 * time.Millisecond
	defaultBgPollMax              = 5 * time.Second
	defaultBgSettleTimeout        = 2 * time.Minute
	defaultBgSubagentTimeout      = 45 * time.Minute
	defaultBgQuietConfirm         = 2500 * time.Millisecond
	defaultBgMaxWatchDuration     = 2 * time.Hour
	defaultBgLoadCallTimeout      = 15 * time.Second
	defaultBgStopWaitTimeout      = 3 * time.Second
	defaultBgReplayTailQuiet      = 1500 * time.Millisecond
	defaultBgPendingNudgePolls    = 2
	reactivePendingContinuePrompt = "Continue executing the pending tool and report the result."
)

type bgWatchTiming struct {
	unsolicitedSettle time.Duration
	pollInitial       time.Duration
	pollMax           time.Duration
	settleTimeout     time.Duration
	subagentTimeout   time.Duration
	quietConfirm      time.Duration
	maxWatchDuration  time.Duration
	pendingNudgePolls int
}

func (s *sessionHandle) effectiveBgTiming() bgWatchTiming {
	t := bgWatchTiming{
		unsolicitedSettle: defaultUnsolicitedSettleDelay,
		pollInitial:       defaultBgPollInitial,
		pollMax:           defaultBgPollMax,
		settleTimeout:     defaultBgSettleTimeout,
		subagentTimeout:   defaultBgSubagentTimeout,
		quietConfirm:      defaultBgQuietConfirm,
		maxWatchDuration:  defaultBgMaxWatchDuration,
		pendingNudgePolls: defaultBgPendingNudgePolls,
	}
	if s.bgTimingOverride != nil {
		o := s.bgTimingOverride
		if o.unsolicitedSettle > 0 {
			t.unsolicitedSettle = o.unsolicitedSettle
		}
		if o.pollInitial > 0 {
			t.pollInitial = o.pollInitial
		}
		if o.pollMax > 0 {
			t.pollMax = o.pollMax
		}
		if o.settleTimeout > 0 {
			t.settleTimeout = o.settleTimeout
		}
		if o.subagentTimeout > 0 {
			t.subagentTimeout = o.subagentTimeout
		}
		if o.quietConfirm > 0 {
			t.quietConfirm = o.quietConfirm
		}
		if o.maxWatchDuration > 0 {
			t.maxWatchDuration = o.maxWatchDuration
		}
		if o.pendingNudgePolls > 0 {
			t.pendingNudgePolls = o.pendingNudgePolls
		}
	}
	return t
}

// --- Unsolicited Turn Support (post-end_turn pushed SessionUpdates) ---

func (s *sessionHandle) ensureUnsolicitedTurnLocked() *turnState {
	if s.unsolicitedTurn == nil {
		s.unsolicitedTurn = &turnState{
			turnID:    fmt.Sprintf("ext-turn-%d", s.turnSeq.Add(1)),
			startedAt: time.Now(),
		}
	}
	if !s.closed && s.status != protocol.SessionWaitingApproval {
		s.status = protocol.SessionRunning
	}
	return s.unsolicitedTurn
}

func (s *sessionHandle) resetUnsolicitedSettleTimerLocked() {
	if s.unsolicitedTurn == nil || s.activeTurn != nil || s.closed {
		return
	}
	if len(s.tools) > 0 {
		if s.unsolicitedIdleTimer != nil {
			s.unsolicitedIdleTimer.Stop()
			s.unsolicitedIdleTimer = nil
		}
		return
	}
	delay := s.effectiveBgTiming().unsolicitedSettle
	target := s.unsolicitedTurn
	if s.unsolicitedIdleTimer != nil {
		s.unsolicitedIdleTimer.Stop()
	}
	s.unsolicitedIdleTimer = time.AfterFunc(delay, func() {
		s.completeUnsolicitedTurnIfMatch(target)
	})
}

func (s *sessionHandle) completeUnsolicitedTurnIfMatch(expected *turnState) {
	var pending []queuedEmit
	var turnID string
	var durMs int64
	var resolvedModel string

	s.mu.Lock()
	if s.closed || s.activeTurn != nil || s.unsolicitedTurn == nil {
		s.mu.Unlock()
		return
	}
	if expected != nil && s.unsolicitedTurn != expected {
		s.mu.Unlock()
		return
	}
	if len(s.tools) > 0 && expected != nil {
		s.mu.Unlock()
		return
	}
	ts := s.unsolicitedTurn
	s.unsolicitedTurn = nil
	if s.unsolicitedIdleTimer != nil {
		s.unsolicitedIdleTimer.Stop()
		s.unsolicitedIdleTimer = nil
	}
	pending = append(pending, s.flushActiveThoughtLocked(ts)...)
	pending = append(pending, s.flushActiveMessageLocked(ts, false)...)
	turnID = ts.turnID
	durMs = max(int64(0), time.Since(ts.startedAt).Milliseconds())
	resolvedModel = strings.TrimSpace(s.model)
	if !s.closed && len(s.pendingPerms) == 0 {
		s.status = protocol.SessionIdle
	}
	s.mu.Unlock()

	for _, ev := range pending {
		s.emit(context.Background(), ev.typ, ev.turnID, ev.payload)
	}
	s.emit(context.Background(), protocol.EventTurnCompleted, turnID, protocol.TurnCompletedPayload{
		TurnID:     turnID,
		StopReason: "end_turn",
		DurationMs: durMs,
		Harness:    s.profile.kind,
		Model:      resolvedModel,
	})
}

func (s *sessionHandle) flushAndClearUnsolicitedTurn(stopReason string) {
	var pending []queuedEmit
	var turnID string
	var durMs int64
	var resolvedModel string

	s.mu.Lock()
	ts := s.unsolicitedTurn
	if ts == nil {
		if s.unsolicitedIdleTimer != nil {
			s.unsolicitedIdleTimer.Stop()
			s.unsolicitedIdleTimer = nil
		}
		s.mu.Unlock()
		return
	}
	s.unsolicitedTurn = nil
	if s.unsolicitedIdleTimer != nil {
		s.unsolicitedIdleTimer.Stop()
		s.unsolicitedIdleTimer = nil
	}
	pending = append(pending, s.flushActiveThoughtLocked(ts)...)
	pending = append(pending, s.flushActiveMessageLocked(ts, false)...)
	turnID = ts.turnID
	durMs = max(int64(0), time.Since(ts.startedAt).Milliseconds())
	resolvedModel = strings.TrimSpace(s.model)
	s.mu.Unlock()

	if stopReason == "" {
		stopReason = "end_turn"
	}
	for _, ev := range pending {
		s.emit(context.Background(), ev.typ, ev.turnID, ev.payload)
	}
	s.emit(context.Background(), protocol.EventTurnCompleted, turnID, protocol.TurnCompletedPayload{
		TurnID:     turnID,
		StopReason: stopReason,
		DurationMs: durMs,
		Harness:    s.profile.kind,
		Model:      resolvedModel,
	})
}

// --- Antigravity Background Task Reactive Reconciler (standard ACP session/load) ---

type replayedToolCall struct {
	id        string
	name      string
	title     string
	acpKind   acp.ToolKind
	status    acp.ToolCallStatus
	locations []acp.ToolCallLocation
	rawInput  json.RawMessage
	output    string
	diffs     []acp.ToolCallContentDiff
	additions int
	deletions int
}

type loadReconcileCapture struct {
	// allTools retains every tool_call/tool_call_update replayed during session/load,
	// because Antigravity may replay still-active background tools BEFORE user_message_chunk.
	allTools map[string]*replayedToolCall

	// tailToolOrder records tool call IDs encountered after the most recent user_message_chunk.
	tailToolOrder []string
	tailToolSeen  map[string]struct{}

	// tailMsgs records each assistant message notification after the most recent user_message_chunk.
	tailMsgs []string

	// lastWasUser coalesces adjacent user_message_chunk fragments belonging to the same user prompt.
	lastWasUser    bool
	hasPendingUser bool
	pendingUserBuf strings.Builder

	// lastWasAgentMsg coalesces adjacent agent_message_chunk fragments replayed mid-stream.
	lastWasAgentMsg bool
}

func newLoadReconcileCapture() *loadReconcileCapture {
	return &loadReconcileCapture{
		allTools:     make(map[string]*replayedToolCall),
		tailToolSeen: make(map[string]struct{}),
	}
}

func isAntigravitySystemWakeupChunk(text string) bool {
	trimmed := strings.TrimSpace(text)
	return strings.HasPrefix(trimmed, "<SYSTEM_MESSAGE>") ||
		strings.HasPrefix(trimmed, "The following is a <SYSTEM_MESSAGE>")
}

func (c *loadReconcileCapture) flushUserBoundary() {
	if !c.hasPendingUser {
		return
	}
	userText := c.pendingUserBuf.String()
	c.pendingUserBuf.Reset()
	c.hasPendingUser = false
	c.lastWasUser = false
	c.lastWasAgentMsg = false
	if isAntigravitySystemWakeupChunk(userText) {
		return
	}
	// Human user turn boundary: reset tail slices while preserving allTools.
	c.tailMsgs = c.tailMsgs[:0]
	c.tailToolOrder = c.tailToolOrder[:0]
	clear(c.tailToolSeen)
}

func (c *loadReconcileCapture) finalize() {
	c.flushUserBoundary()
}

func (c *loadReconcileCapture) recordUpdate(u acp.SessionUpdate) {
	switch {
	case u.UserMessageChunk != nil:
		c.lastWasAgentMsg = false
		c.lastWasUser = true
		c.hasPendingUser = true
		if tb := u.UserMessageChunk.Content.Text; tb != nil && tb.Text != "" {
			c.pendingUserBuf.WriteString(tb.Text)
		}

	case u.AgentMessageChunk != nil:
		c.flushUserBoundary()
		if tb := u.AgentMessageChunk.Content.Text; tb != nil && tb.Text != "" {
			if c.lastWasAgentMsg && len(c.tailMsgs) > 0 {
				c.tailMsgs[len(c.tailMsgs)-1] += tb.Text
			} else {
				c.tailMsgs = append(c.tailMsgs, tb.Text)
				c.lastWasAgentMsg = true
			}
		}

	case u.AgentThoughtChunk != nil:
		c.flushUserBoundary()
		c.lastWasAgentMsg = false

	case u.ToolCall != nil:
		c.flushUserBoundary()
		c.lastWasAgentMsg = false
		tc := u.ToolCall
		toolID := string(tc.ToolCallId)
		title := normalizeACPTitle(tc.Title)
		name := title
		if tc.Name != nil && strings.TrimSpace(*tc.Name) != "" {
			name = strings.TrimSpace(*tc.Name)
		}
		if title == "" {
			title = name
		}
		diffs, textOut, add, del := inspectToolCallContents(tc.Content)
		if textOut == "" && len(tc.RawOutput) > 0 {
			textOut = formatRawOutputText(tc.RawOutput)
		}
		rt := &replayedToolCall{
			id:        toolID,
			name:      name,
			title:     title,
			acpKind:   tc.Kind,
			status:    tc.Status,
			locations: normalizeACPLocations(tc.Locations),
			rawInput:  cloneRawJSON(tc.RawInput),
			output:    textOut,
			diffs:     diffs,
			additions: add,
			deletions: del,
		}
		c.allTools[toolID] = rt
		if _, seen := c.tailToolSeen[toolID]; !seen {
			c.tailToolSeen[toolID] = struct{}{}
			c.tailToolOrder = append(c.tailToolOrder, toolID)
		}

	case u.ToolCallUpdate != nil:
		c.flushUserBoundary()
		c.lastWasAgentMsg = false
		tu := u.ToolCallUpdate
		toolID := string(tu.ToolCallId)
		rt, ok := c.allTools[toolID]
		if !ok {
			rt = &replayedToolCall{
				id:     toolID,
				status: acp.ToolCallStatusInProgress,
			}
			c.allTools[toolID] = rt
		}
		if title, ok := tu.Title.Value(); ok && title != "" {
			rt.title = normalizeACPTitle(title)
		}
		if name, ok := tu.Name.Value(); ok && name != "" {
			rt.name = name
		}
		if kind, ok := tu.Kind.Value(); ok && kind != "" {
			rt.acpKind = kind
		}
		if st, ok := tu.Status.Value(); ok && st != "" {
			rt.status = st
		}
		if locs, ok := tu.Locations.Value(); ok {
			rt.locations = normalizeACPLocations(locs)
		}
		if rawIn, ok := tu.RawInput.Value(); ok && len(rawIn) > 0 {
			rt.rawInput = cloneRawJSON(rawIn)
		}
		if contentSlice, ok := tu.Content.Value(); ok {
			diffs, textOut, add, del := inspectToolCallContents(contentSlice)
			if len(diffs) > 0 {
				rt.diffs = diffs
				rt.additions = add
				rt.deletions = del
			}
			if textOut != "" {
				rt.output = textOut
			}
		}
		if rawOut, ok := tu.RawOutput.Value(); ok && len(rawOut) > 0 && rt.output == "" {
			rt.output = formatRawOutputText(rawOut)
		}
		if _, seen := c.tailToolSeen[toolID]; !seen {
			c.tailToolSeen[toolID] = struct{}{}
			c.tailToolOrder = append(c.tailToolOrder, toolID)
		}
	}
}

func isDaemonToolInput(rawInput json.RawMessage) bool {
	if len(rawInput) == 0 {
		return false
	}
	var m map[string]any
	if err := json.Unmarshal(rawInput, &m); err != nil || m == nil {
		return false
	}
	for _, k := range []string{"IsDaemon", "isDaemon", "is_daemon"} {
		if v, ok := m[k].(bool); ok && v {
			return true
		}
	}
	return false
}

func isTerminalACPStatus(st acp.ToolCallStatus) bool {
	return st == acp.ToolCallStatusCompleted || st == acp.ToolCallStatusFailed
}

func cloneTrackedTool(tc *trackedToolCall) *trackedToolCall {
	if tc == nil {
		return nil
	}
	cp := *tc
	cp.locations = slices.Clone(tc.locations)
	cp.rawInput = cloneRawJSON(tc.rawInput)
	return &cp
}

func (s *sessionHandle) mergeAndCollectActiveBgToolsLocked() map[string]*trackedToolCall {
	if s.activeBgTools == nil {
		s.activeBgTools = make(map[string]*trackedToolCall)
	}
	for id, tc := range s.tools {
		if tc == nil || isTerminalACPStatus(tc.status) || isDaemonToolInput(tc.rawInput) {
			continue
		}
		s.activeBgTools[id] = cloneTrackedTool(tc)
	}
	for id := range s.activeBgTools {
		if st, seen := s.seenToolTerminal[id]; seen && isTerminalACPStatus(st) {
			delete(s.activeBgTools, id)
		}
	}
	if len(s.activeBgTools) == 0 {
		return nil
	}
	out := make(map[string]*trackedToolCall, len(s.activeBgTools))
	for id, tc := range s.activeBgTools {
		out[id] = cloneTrackedTool(tc)
	}
	return out
}

func (s *sessionHandle) canWatchAntigravityBackgroundLocked() bool {
	if s.closed || s.profile.kind != protocol.HarnessAntigravity || s.acpSessionID == "" {
		return false
	}
	return s.agentCaps.LoadSession
}

func canonicalAntigravityToolName(name, title string) string {
	for _, raw := range []string{name, title} {
		n := strings.ToLower(strings.TrimSpace(raw))
		if strings.HasPrefix(n, "run ") {
			n = strings.TrimSpace(n[4:])
		}
		if n != "" {
			return n
		}
	}
	return ""
}

func parseJSONObjectMap(rawInput json.RawMessage) map[string]any {
	if len(rawInput) == 0 {
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal(rawInput, &m); err != nil {
		return nil
	}
	return m
}

func stringFieldCI(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func stringSliceFieldCI(m map[string]any, keys ...string) []string {
	for _, k := range keys {
		arr, ok := m[k].([]any)
		if !ok || len(arr) == 0 {
			continue
		}
		out := make([]string, 0, len(arr))
		for _, v := range arr {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return nil
}

func countSliceFieldCI(m map[string]any, keys ...string) int {
	for _, k := range keys {
		if arr, ok := m[k].([]any); ok && len(arr) > 0 {
			return len(arr)
		}
	}
	return 0
}

func intFieldCI(m map[string]any, keys ...string) int {
	for _, k := range keys {
		switch v := m[k].(type) {
		case float64:
			if int(v) > 0 {
				return int(v)
			}
		case int:
			if v > 0 {
				return v
			}
		}
	}
	return 0
}

func isTerminalSubagentState(state string) bool {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "idle", "killed", "stopped", "completed", "done", "failed":
		return true
	default:
		return false
	}
}

type parsedSubagentListResult struct {
	running      int
	completedIDs map[string]struct{}
}

func parseSubagentListOutput(output string) (parsedSubagentListResult, bool) {
	trimmed := strings.TrimSpace(output)
	if trimmed == "" {
		return parsedSubagentListResult{}, false
	}
	lower := strings.ToLower(trimmed)
	if strings.Contains(lower, "0 active subagent") || strings.Contains(lower, "no active subagent") {
		return parsedSubagentListResult{running: 0}, true
	}
	start := strings.IndexByte(trimmed, '[')
	end := strings.LastIndexByte(trimmed, ']')
	if start < 0 || end <= start {
		return parsedSubagentListResult{}, false
	}
	var items []map[string]any
	if err := json.Unmarshal([]byte(trimmed[start:end+1]), &items); err != nil {
		return parsedSubagentListResult{}, false
	}
	res := parsedSubagentListResult{}
	for _, item := range items {
		state := stringFieldCI(item, "state", "status")
		if isTerminalSubagentState(state) {
			if cid := stringFieldCI(item, "conversationId", "conversation_id", "id"); cid != "" {
				if res.completedIDs == nil {
					res.completedIDs = make(map[string]struct{})
				}
				res.completedIDs[cid] = struct{}{}
			}
			continue
		}
		res.running++
	}
	return res, true
}

func parseRunningSubagentCountFromListOutput(output string) (int, bool) {
	res, ok := parseSubagentListOutput(output)
	return res.running, ok
}

func isSwarmMonitorWorker(name, brief string) bool {
	if strings.EqualFold(strings.TrimSpace(name), "monitor") {
		return true
	}
	return strings.Contains(strings.ToLower(brief), "swarm_monitor")
}

func isMentionIdentByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_' || b == '-'
}

func isMentionPrefixBoundary(b byte) bool {
	return !((b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9'))
}

func extractSwarmMentions(text string) []string {
	var out []string
	var seen map[string]struct{}
	for i := 0; i < len(text); i++ {
		if text[i] != '@' {
			continue
		}
		if i > 0 && !isMentionPrefixBoundary(text[i-1]) {
			continue
		}
		j := i + 1
		for j < len(text) && isMentionIdentByte(text[j]) {
			j++
		}
		if j == i+1 {
			continue
		}
		name := strings.ToLower(text[i+1 : j])
		if seen == nil {
			seen = make(map[string]struct{})
		}
		if _, dup := seen[name]; !dup {
			seen[name] = struct{}{}
			out = append(out, name)
		}
		i = j - 1
	}
	return out
}

func isSwarmDonePost(text string) bool {
	trimmed := strings.TrimSpace(text)
	if len(trimmed) < len("[done]") || !strings.EqualFold(trimmed[:len("[done]")], "[done]") {
		return false
	}
	return len(extractSwarmMentions(trimmed)) == 0
}

func swarmActivityMatchesWorker(it protocol.BackgroundActivity, workerName string) bool {
	if it.Kind != protocol.BackgroundActivitySwarm {
		return false
	}
	w := strings.ToLower(strings.TrimSpace(workerName))
	if w == "" {
		return false
	}
	if strings.EqualFold(it.ID, "swarm:"+w) {
		return true
	}
	t := strings.ToLower(strings.TrimSpace(it.Title))
	if t == w || strings.HasPrefix(t, w+":") {
		return true
	}
	// Handle sharded worker roster names ("worker-1") spawned via tasks[] where Title is "worker: <task>".
	if dash := strings.LastIndexByte(w, '-'); dash > 0 && dash+1 < len(w) {
		allDigits := true
		for i := dash + 1; i < len(w); i++ {
			if w[i] < '0' || w[i] > '9' {
				allDigits = false
				break
			}
		}
		if allDigits {
			base := w[:dash]
			if strings.HasPrefix(t, base+":") {
				return true
			}
		}
	}
	return false
}

type swarmStatusMember struct {
	Name   string `json:"name"`
	Role   string `json:"role"`
	State  string `json:"state"`
	Killed bool   `json:"killed"`
}

func parseSwarmStatusOutput(output string) ([]swarmStatusMember, bool) {
	trimmed := strings.TrimSpace(output)
	if trimmed == "" {
		return nil, false
	}
	start := strings.IndexByte(trimmed, '{')
	end := strings.LastIndexByte(trimmed, '}')
	if start < 0 || end <= start {
		return nil, false
	}
	var obj struct {
		Members *[]swarmStatusMember `json:"members"`
	}
	if err := json.Unmarshal([]byte(trimmed[start:end+1]), &obj); err != nil || obj.Members == nil {
		return nil, false
	}
	return *obj.Members, true
}

func extractAntigravitySubagentSenderID(text string) string {
	if strings.Contains(text, "[swarm]") {
		return ""
	}
	idx := strings.Index(text, "sender=")
	if idx < 0 {
		return ""
	}
	rest := text[idx+len("sender="):]
	end := 0
	for end < len(rest) {
		c := rest[end]
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == ']' || c == '>' || c == '"' || c == '\'' {
			break
		}
		end++
	}
	senderID := strings.TrimSpace(rest[:end])
	if senderID == "" || strings.Contains(senderID, "/task-") {
		return ""
	}
	return senderID
}

func classifyBgToolKind(name, title string) protocol.BackgroundActivityKind {
	switch canonicalAntigravityToolName(name, title) {
	case "schedule":
		return protocol.BackgroundActivityTimer
	default:
		return protocol.BackgroundActivityCommand
	}
}

func extractConversationIDFromOutput(output string) string {
	trimmed := strings.TrimSpace(output)
	if trimmed == "" {
		return ""
	}
	start := strings.IndexByte(trimmed, '{')
	end := strings.LastIndexByte(trimmed, '}')
	if start < 0 || end <= start {
		return ""
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(trimmed[start:end+1]), &obj); err != nil || obj == nil {
		return ""
	}
	return stringFieldCI(obj, "conversationId", "conversation_id")
}

func shortenBgTitle(raw string, maxRunes int) string {
	fields := strings.Fields(strings.TrimSpace(raw))
	if len(fields) == 0 {
		return ""
	}
	s := strings.Join(fields, " ")
	runes := []rune(s)
	if maxRunes <= 0 || len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes-1]) + "…"
}

func (s *sessionHandle) clearPendingBackgroundLocked() {
	clear(s.activeBgTools)
	s.pendingSubagentWakeups = 0
	s.pendingBgSubagents = nil
}

func (s *sessionHandle) removePendingBgSubagentLocked(match func(protocol.BackgroundActivity) bool) bool {
	if len(s.pendingBgSubagents) == 0 {
		s.pendingSubagentWakeups = 0
		return false
	}
	removed := false
	kept := s.pendingBgSubagents[:0]
	for _, it := range s.pendingBgSubagents {
		if !removed && match(it) {
			removed = true
			continue
		}
		kept = append(kept, it)
	}
	if len(kept) == 0 {
		s.pendingBgSubagents = nil
	} else {
		s.pendingBgSubagents = kept
	}
	s.pendingSubagentWakeups = len(s.pendingBgSubagents)
	return removed
}

func (s *sessionHandle) removeAllPendingBgMatchingLocked(match func(protocol.BackgroundActivity) bool) bool {
	if len(s.pendingBgSubagents) == 0 {
		s.pendingSubagentWakeups = 0
		return false
	}
	removed := false
	kept := s.pendingBgSubagents[:0]
	for _, it := range s.pendingBgSubagents {
		if match(it) {
			removed = true
			continue
		}
		kept = append(kept, it)
	}
	if len(kept) == 0 {
		s.pendingBgSubagents = nil
	} else {
		s.pendingBgSubagents = kept
	}
	s.pendingSubagentWakeups = len(s.pendingBgSubagents)
	return removed
}

func (s *sessionHandle) popOldestPendingBgSubagentLocked() {
	if len(s.pendingBgSubagents) == 0 {
		s.pendingSubagentWakeups = 0
		return
	}
	if len(s.pendingBgSubagents) == 1 {
		s.pendingBgSubagents = nil
		s.pendingSubagentWakeups = 0
		return
	}
	s.pendingBgSubagents = append([]protocol.BackgroundActivity(nil), s.pendingBgSubagents[1:]...)
	s.pendingSubagentWakeups = len(s.pendingBgSubagents)
}

func (s *sessionHandle) reconcileSubagentWakeupMessageLocked(text string) {
	senderID := extractAntigravitySubagentSenderID(text)
	if senderID == "" {
		return
	}
	s.removePendingBgSubagentLocked(func(it protocol.BackgroundActivity) bool {
		return it.Kind == protocol.BackgroundActivitySubagent &&
			it.ChildSessionID != "" &&
			it.ChildSessionID == senderID
	})
}

func (s *sessionHandle) buildBgActivityItemsLocked(openBgTools map[string]*trackedToolCall) []protocol.BackgroundActivity {
	if len(s.pendingBgSubagents) == 0 && len(openBgTools) == 0 {
		return nil
	}
	items := make([]protocol.BackgroundActivity, 0, len(s.pendingBgSubagents)+len(openBgTools))
	items = append(items, s.pendingBgSubagents...)
	for id, tc := range openBgTools {
		if tc == nil {
			continue
		}
		title := shortenBgTitle(nonEmpty(tc.title, tc.name, id), 80)
		started := tc.startedAtMs
		if started <= 0 {
			started = time.Now().UnixMilli()
			tc.startedAtMs = started
		}
		items = append(items, protocol.BackgroundActivity{
			ID:           id,
			Kind:         classifyBgToolKind(tc.name, tc.title),
			Title:        title,
			SourceToolID: id,
			StartedAtMs:  started,
		})
	}
	return protocol.NormalizeBackgroundActivities(items)
}

// observeBgControlToolLocked tracks Antigravity agent/subagent control tools that return
// ToolCallStatusCompleted synchronously at launch time while leaving background subagents
// or swarm workers active to wake the parent session reactively after end_turn.
func (s *sessionHandle) observeBgControlToolLocked(
	toolID string,
	name string,
	title string,
	status acp.ToolCallStatus,
	rawInput json.RawMessage,
	output string,
) {
	if s.profile.kind != protocol.HarnessAntigravity || status != acp.ToolCallStatusCompleted || toolID == "" {
		return
	}
	toolName := canonicalAntigravityToolName(name, title)
	switch toolName {
	case "invoke_subagent", "send_message", "manage_subagents", "swarm", "post_message":
	default:
		return
	}
	if s.processedBgControlTools == nil {
		s.processedBgControlTools = make(map[string]struct{})
	}
	if _, already := s.processedBgControlTools[toolID]; already {
		return
	}
	m := parseJSONObjectMap(rawInput)
	// Read-only status calls often omit output in live ACP streams while replay carries it.
	// Defer processedBgControlTools recording until output is populated so replay can parse it.
	if toolName == "manage_subagents" {
		if strings.EqualFold(stringFieldCI(m, "Action", "action"), "list") && strings.TrimSpace(output) == "" {
			return
		}
	}
	if toolName == "swarm" {
		if strings.EqualFold(stringFieldCI(m, "action", "Action"), "status") && strings.TrimSpace(output) == "" {
			return
		}
	}
	s.processedBgControlTools[toolID] = struct{}{}
	nowMs := time.Now().UnixMilli()

	switch toolName {
	case "invoke_subagent":
		convID := extractConversationIDFromOutput(output)
		entryID := nonEmpty(convID, toolID)
		label := shortenBgTitle(nonEmpty(stringFieldCI(m, "Role", "role"), stringFieldCI(m, "Prompt", "prompt"), title, toolName), 64)
		s.pendingBgSubagents = append(s.pendingBgSubagents, protocol.BackgroundActivity{
			ID:             entryID,
			Kind:           protocol.BackgroundActivitySubagent,
			Title:          label,
			SourceToolID:   toolID,
			ChildSessionID: convID,
			StartedAtMs:    nowMs,
		})
		s.pendingSubagentWakeups = len(s.pendingBgSubagents)

	case "send_message":
		recipient := stringFieldCI(m, "Recipient", "recipient")
		label := shortenBgTitle(nonEmpty(recipient, stringFieldCI(m, "Message", "message"), title, toolName), 64)
		s.pendingBgSubagents = append(s.pendingBgSubagents, protocol.BackgroundActivity{
			ID:             toolID,
			Kind:           protocol.BackgroundActivitySubagent,
			Title:          label,
			SourceToolID:   toolID,
			ChildSessionID: recipient,
			StartedAtMs:    nowMs,
		})
		s.pendingSubagentWakeups = len(s.pendingBgSubagents)

	case "manage_subagents":
		action := strings.ToLower(stringFieldCI(m, "Action", "action"))
		switch action {
		case "kill_all":
			s.pendingSubagentWakeups = 0
			s.pendingBgSubagents = nil
		case "kill":
			ids := stringSliceFieldCI(m, "ConversationIds", "conversationIds", "conversation_ids")
			if len(ids) > 0 {
				for _, cid := range ids {
					if !s.removePendingBgSubagentLocked(func(it protocol.BackgroundActivity) bool {
						return it.ChildSessionID == cid || it.ID == cid
					}) {
						s.popOldestPendingBgSubagentLocked()
					}
				}
			} else {
				s.popOldestPendingBgSubagentLocked()
			}
			s.pendingSubagentWakeups = len(s.pendingBgSubagents)
		case "list":
			if parsed, ok := parseSubagentListOutput(output); ok {
				if parsed.running == 0 {
					s.pendingSubagentWakeups = 0
					s.pendingBgSubagents = nil
				} else if len(parsed.completedIDs) > 0 {
					s.removeAllPendingBgMatchingLocked(func(it protocol.BackgroundActivity) bool {
						if it.Kind != protocol.BackgroundActivitySubagent || it.ChildSessionID == "" {
							return false
						}
						_, done := parsed.completedIDs[it.ChildSessionID]
						return done
					})
				}
			}
		}

	case "post_message":
		text := stringFieldCI(m, "text", "Text")
		if isSwarmDonePost(text) {
			s.removeAllPendingBgMatchingLocked(func(it protocol.BackgroundActivity) bool {
				return it.Kind == protocol.BackgroundActivitySwarm
			})
			return
		}
		if len(s.knownSwarmWorkers) == 0 {
			return
		}
		mentions := extractSwarmMentions(text)
		var toWake []string
		wakeSet := make(map[string]struct{})
		for _, mention := range mentions {
			if mention == "coordinator" {
				continue
			}
			if mention == "all" {
				for w := range s.knownSwarmWorkers {
					if _, dup := wakeSet[w]; !dup {
						wakeSet[w] = struct{}{}
						toWake = append(toWake, w)
					}
				}
				continue
			}
			if _, known := s.knownSwarmWorkers[mention]; known {
				if _, dup := wakeSet[mention]; !dup {
					wakeSet[mention] = struct{}{}
					toWake = append(toWake, mention)
				}
			}
		}
		if len(toWake) == 0 {
			return
		}
		slices.Sort(toWake)
		for _, w := range toWake {
			exists := false
			for _, it := range s.pendingBgSubagents {
				if swarmActivityMatchesWorker(it, w) {
					exists = true
					break
				}
			}
			if exists {
				continue
			}
			s.pendingBgSubagents = append(s.pendingBgSubagents, protocol.BackgroundActivity{
				ID:           "swarm:" + w,
				Kind:         protocol.BackgroundActivitySwarm,
				Title:        w,
				SourceToolID: toolID,
				StartedAtMs:  nowMs,
			})
		}
		s.pendingSubagentWakeups = len(s.pendingBgSubagents)

	case "swarm":
		action := strings.ToLower(stringFieldCI(m, "action", "Action"))
		switch action {
		case "add":
			workerName := stringFieldCI(m, "name", "Name")
			brief := stringFieldCI(m, "brief", "Brief")
			if isSwarmMonitorWorker(workerName, brief) {
				return
			}
			tasks := stringSliceFieldCI(m, "tasks", "Tasks")
			added := len(tasks)
			if added <= 0 {
				added = max(1, intFieldCI(m, "n", "N"))
			}
			baseLower := strings.ToLower(strings.TrimSpace(workerName))
			for i := 0; i < added; i++ {
				if baseLower != "" {
					if s.knownSwarmWorkers == nil {
						s.knownSwarmWorkers = make(map[string]struct{})
					}
					rosterName := baseLower
					if added > 1 {
						rosterName = fmt.Sprintf("%s-%d", baseLower, i+1)
					}
					s.knownSwarmWorkers[rosterName] = struct{}{}
				}
				entryID := toolID
				if added > 1 {
					entryID = fmt.Sprintf("%s#%d", toolID, i+1)
				}
				label := workerName
				if i < len(tasks) && strings.TrimSpace(tasks[i]) != "" {
					label = nonEmpty(workerName+": "+strings.TrimSpace(tasks[i]), tasks[i])
				} else if added > 1 && workerName != "" {
					label = fmt.Sprintf("%s-%d", workerName, i+1)
				}
				s.pendingBgSubagents = append(s.pendingBgSubagents, protocol.BackgroundActivity{
					ID:           entryID,
					Kind:         protocol.BackgroundActivitySwarm,
					Title:        shortenBgTitle(nonEmpty(label, toolName), 64),
					SourceToolID: toolID,
					StartedAtMs:  nowMs,
				})
			}
			s.pendingSubagentWakeups = len(s.pendingBgSubagents)

		case "kill":
			workerName := stringFieldCI(m, "name", "Name")
			if workerName != "" {
				delete(s.knownSwarmWorkers, strings.ToLower(workerName))
			}
			if isSwarmMonitorWorker(workerName, "") {
				return
			}
			if workerName == "" || !s.removePendingBgSubagentLocked(func(it protocol.BackgroundActivity) bool {
				return swarmActivityMatchesWorker(it, workerName)
			}) {
				s.popOldestPendingBgSubagentLocked()
			}
			s.pendingSubagentWakeups = len(s.pendingBgSubagents)

		case "status":
			members, ok := parseSwarmStatusOutput(output)
			if !ok {
				return
			}
			workingCount := 0
			var nonWorking []string
			for _, mem := range members {
				nameLower := strings.ToLower(strings.TrimSpace(mem.Name))
				if strings.EqualFold(strings.TrimSpace(mem.Role), "coordinator") || nameLower == "coordinator" {
					continue
				}
				if isSwarmMonitorWorker(nameLower, "") {
					continue
				}
				if mem.Killed {
					delete(s.knownSwarmWorkers, nameLower)
				} else if nameLower != "" {
					if s.knownSwarmWorkers == nil {
						s.knownSwarmWorkers = make(map[string]struct{})
					}
					s.knownSwarmWorkers[nameLower] = struct{}{}
				}
				if !mem.Killed && strings.EqualFold(strings.TrimSpace(mem.State), "working") {
					workingCount++
				} else if nameLower != "" {
					nonWorking = append(nonWorking, nameLower)
				}
			}
			if workingCount == 0 {
				s.removeAllPendingBgMatchingLocked(func(it protocol.BackgroundActivity) bool {
					return it.Kind == protocol.BackgroundActivitySwarm
				})
				return
			}
			if len(nonWorking) > 0 {
				s.removeAllPendingBgMatchingLocked(func(it protocol.BackgroundActivity) bool {
					if it.Kind != protocol.BackgroundActivitySwarm {
						return false
					}
					for _, name := range nonWorking {
						if swarmActivityMatchesWorker(it, name) {
							return true
						}
					}
					return false
				})
			}
		}
	}
}

func (s *sessionHandle) recordReconciledToolTerminalLocked(toolID string, st acp.ToolCallStatus) {
	if toolID == "" {
		return
	}
	delete(s.activeBgTools, toolID)
	if s.seenToolTerminal == nil {
		s.seenToolTerminal = make(map[string]acp.ToolCallStatus)
	}
	s.seenToolTerminal[toolID] = st
	if s.reconciledTools == nil {
		s.reconciledTools = make(map[string]struct{})
	}
	s.reconciledTools[toolID] = struct{}{}
}

func (s *sessionHandle) isReplayTailActiveLocked(now time.Time) bool {
	return !s.replayTailUntil.IsZero() && now.Before(s.replayTailUntil)
}

func (s *sessionHandle) armReplayTailLocked(now time.Time) {
	quiet := defaultBgReplayTailQuiet
	if s.bgTimingOverride != nil && s.bgTimingOverride.unsolicitedSettle > 0 && s.bgTimingOverride.unsolicitedSettle < quiet {
		quiet = s.bgTimingOverride.unsolicitedSettle
	}
	s.replayTailUntil = now.Add(quiet)
}

func (s *sessionHandle) emitBackgroundState(subagents, tools int) {
	s.emitBackgroundStateWithItems(subagents, tools, nil)
}

func (s *sessionHandle) emitBackgroundStateWithItems(subagents, tools int, items []protocol.BackgroundActivity) {
	items = protocol.NormalizeBackgroundActivities(items)
	subagents = max(0, subagents)
	tools = max(0, tools)
	if len(items) > 0 {
		itemSub, itemTool := protocol.SummarizeBackgroundActivities(items)
		subagents = max(subagents, itemSub)
		tools = max(tools, itemTool)
	}
	s.mu.Lock()
	if s.lastEmittedBgSubagents == subagents &&
		s.lastEmittedBgTools == tools &&
		protocol.EqualBackgroundActivities(s.lastEmittedBgItems, items) {
		s.mu.Unlock()
		return
	}
	s.lastEmittedBgSubagents = subagents
	s.lastEmittedBgTools = tools
	s.lastEmittedBgItems = slices.Clone(items)
	s.mu.Unlock()
	s.emit(context.Background(), protocol.EventSessionBackgroundUpdated, "", protocol.SessionBackgroundPayload{
		BackgroundSubagents:  subagents,
		BackgroundTools:      tools,
		BackgroundActivities: items,
	})
}

func (s *sessionHandle) emitBackgroundSnapshot(pendingSubagents int, openBgTools map[string]*trackedToolCall) {
	s.mu.Lock()
	items := s.buildBgActivityItemsLocked(openBgTools)
	s.mu.Unlock()
	s.emitBackgroundStateWithItems(pendingSubagents, len(openBgTools), items)
}

func (s *sessionHandle) startBackgroundReconciler(
	openBgTools map[string]*trackedToolCall,
	pendingSubagents int,
	baselineMsgs []string,
) {
	if len(openBgTools) == 0 && pendingSubagents <= 0 {
		s.emitBackgroundState(0, 0)
		return
	}
	s.mu.Lock()
	if s.closed || s.activeTurn != nil || !s.canWatchAntigravityBackgroundLocked() {
		s.mu.Unlock()
		return
	}
	if s.bgWatchCancel != nil {
		s.bgWatchCancel()
	}
	watchCtx, watchCancel := context.WithCancel(s.sessionCtx)
	doneCh := make(chan struct{})
	s.bgWatchCancel = watchCancel
	s.bgWatchDone = doneCh

	seenTerminalCopy := make(map[string]acp.ToolCallStatus, len(s.seenToolTerminal))
	for k, v := range s.seenToolTerminal {
		seenTerminalCopy[k] = v
	}
	items := s.buildBgActivityItemsLocked(openBgTools)
	s.mu.Unlock()

	s.emitBackgroundStateWithItems(pendingSubagents, len(openBgTools), items)
	go s.runBackgroundReconciler(watchCtx, watchCancel, doneCh, openBgTools, pendingSubagents, slices.Clone(baselineMsgs), seenTerminalCopy)
}

func (s *sessionHandle) stopBackgroundWatchAndWait(ctx context.Context) {
	s.mu.Lock()
	cancel := s.bgWatchCancel
	done := s.bgWatchDone
	s.bgWatchCancel = nil
	s.bgWatchDone = nil

	var (
		contPermCancels []context.CancelFunc
		contPromptStop  context.CancelFunc
		contSID         acp.SessionId
		hasReactiveCont bool
	)
	if s.activeTurn != nil && s.activeTurn.isReactiveContinuation {
		hasReactiveCont = true
		s.activeTurn.cancelRequested = true
		contPromptStop = s.activeTurn.promptCancel
		contSID = s.acpSessionID
		for id, fn := range s.pendingPerms {
			contPermCancels = append(contPermCancels, fn)
			delete(s.pendingPerms, id)
		}
	}
	s.mu.Unlock()

	for _, fn := range contPermCancels {
		fn()
	}
	if hasReactiveCont && contSID != "" && s.conn != nil {
		cancelCtx, cancelTimeout := context.WithTimeout(context.Background(), 500*time.Millisecond)
		_ = s.conn.Cancel(cancelCtx, acp.CancelNotification{SessionId: contSID})
		cancelTimeout()
	}
	if contPromptStop != nil {
		contPromptStop()
	}
	if cancel != nil {
		cancel()
	}
	if done == nil {
		return
	}
	waitTimeout := defaultBgStopWaitTimeout
	if ctx != nil {
		select {
		case <-done:
			return
		case <-ctx.Done():
			return
		case <-time.After(waitTimeout):
			return
		}
	}
	select {
	case <-done:
	case <-time.After(waitTimeout):
	}
}

func (s *sessionHandle) runBackgroundReconciler(
	watchCtx context.Context,
	watchCancel context.CancelFunc,
	doneCh chan struct{},
	openBgTools map[string]*trackedToolCall,
	initialPendingSubagents int,
	baselineMsgs []string,
	knownTerminal map[string]acp.ToolCallStatus,
) {
	defer func() {
		watchCancel()
		s.mu.Lock()
		isCurrent := s.bgWatchDone == doneCh
		if isCurrent {
			s.bgWatchCancel = nil
			s.bgWatchDone = nil
		}
		s.mu.Unlock()
		if isCurrent {
			s.emitBackgroundState(0, 0)
		}
		close(doneCh)
	}()

	timing := s.effectiveBgTiming()
	maxDeadline := time.Now().Add(timing.maxWatchDuration)
	interval := timing.pollInitial

	pendingTools := openBgTools
	if pendingTools == nil {
		pendingTools = make(map[string]*trackedToolCall)
	}
	pendingSubagents := max(0, initialPendingSubagents)
	emittedMsgs := baselineMsgs
	prevTailMsgCount := len(baselineMsgs)
	emittedToolStatus := knownTerminal
	if emittedToolStatus == nil {
		emittedToolStatus = make(map[string]acp.ToolCallStatus)
	}
	emittedToolOutput := make(map[string]string, len(pendingTools))
	emittedToolBytes := make(map[string]int, len(pendingTools))
	for id, tc := range pendingTools {
		emittedToolStatus[id] = tc.status
		emittedToolOutput[id] = tc.prevOutput
		emittedToolBytes[id] = tc.emittedOutputBytes
	}

	var (
		reactiveTurnID              string
		reactiveStartedAt           time.Time
		reactiveMsgSeq              int
		reactiveOpenMsgID           string
		reactiveOpenMsgBuf          strings.Builder
		postToolDeadline            time.Time
		quietConfirmDeadline        time.Time
		subagentDeadline            time.Time
		reactiveCompleted           bool
		completedPendingToolInCycle bool
	)
	pendingPolls := make(map[string]int)
	pendingNudged := make(map[string]bool)

	ensureReactiveTurn := func() string {
		if reactiveTurnID == "" {
			reactiveTurnID = fmt.Sprintf("ext-turn-%d", s.turnSeq.Add(1))
			reactiveStartedAt = time.Now()
			reactiveCompleted = false
			s.mu.Lock()
			if !completedPendingToolInCycle && pendingSubagents > 0 {
				s.popOldestPendingBgSubagentLocked()
				pendingSubagents = s.pendingSubagentWakeups
			}
			if !s.closed && s.activeTurn == nil && s.status != protocol.SessionWaitingApproval {
				s.status = protocol.SessionRunning
			}
			s.mu.Unlock()
			s.emitBackgroundSnapshot(pendingSubagents, pendingTools)
		}
		return reactiveTurnID
	}

	flushReactiveOpenMsg := func() []queuedEmit {
		if reactiveOpenMsgID == "" {
			return nil
		}
		msgID := reactiveOpenMsgID
		content := reactiveOpenMsgBuf.String()
		tid := reactiveTurnID
		reactiveOpenMsgID = ""
		reactiveOpenMsgBuf.Reset()
		if content == "" {
			return nil
		}
		s.mu.Lock()
		s.reconciledMsgs = append(s.reconciledMsgs, content)
		s.mu.Unlock()
		return []queuedEmit{{
			typ:    protocol.EventMessageCompleted,
			turnID: tid,
			payload: protocol.MessageCompletedPayload{
				MessageID: msgID,
				Role:      protocol.RoleAssistant,
				Content:   content,
			},
		}}
	}

	completeReactiveTurn := func() {
		if reactiveTurnID == "" || reactiveCompleted {
			return
		}
		reactiveCompleted = true
		for _, ev := range flushReactiveOpenMsg() {
			s.emit(context.Background(), ev.typ, ev.turnID, ev.payload)
		}
		s.mu.Lock()
		resolvedModel := strings.TrimSpace(s.model)
		if !s.closed && s.activeTurn == nil && len(s.pendingPerms) == 0 {
			s.status = protocol.SessionIdle
		}
		s.mu.Unlock()
		durMs := max(int64(0), time.Since(reactiveStartedAt).Milliseconds())
		s.emit(context.Background(), protocol.EventTurnCompleted, reactiveTurnID, protocol.TurnCompletedPayload{
			TurnID:     reactiveTurnID,
			StopReason: "end_turn",
			DurationMs: durMs,
			Harness:    s.profile.kind,
			Model:      resolvedModel,
		})
	}

	resetSettledReactiveCycle := func() {
		completeReactiveTurn()
		reactiveTurnID = ""
		reactiveStartedAt = time.Time{}
		reactiveMsgSeq = 0
		reactiveOpenMsgID = ""
		reactiveOpenMsgBuf.Reset()
		reactiveCompleted = false
		completedPendingToolInCycle = false
		postToolDeadline = time.Time{}
		quietConfirmDeadline = time.Time{}
	}

	defer completeReactiveTurn()

	timer := time.NewTimer(interval)
	defer timer.Stop()

	for {
		select {
		case <-watchCtx.Done():
			return
		case <-s.sessionCtx.Done():
			return
		case <-timer.C:
		}

		if time.Now().After(maxDeadline) {
			s.mu.Lock()
			s.clearPendingBackgroundLocked()
			s.mu.Unlock()
			return
		}

		s.mu.Lock()
		if s.closed || s.activeTurn != nil || watchCtx.Err() != nil {
			s.mu.Unlock()
			return
		}
		sid := s.acpSessionID
		cap := newLoadReconcileCapture()
		s.reconcileCapture = cap
		s.mu.Unlock()

		loadCtx, loadCancel := context.WithTimeout(watchCtx, defaultBgLoadCallTimeout)
		resp, err := s.conn.LoadSession(loadCtx, acp.LoadSessionRequest{
			SessionId:  sid,
			Cwd:        s.cwd,
			McpServers: []acp.McpServer{},
		})
		loadCancel()

		var (
			modelsChanged   bool
			updatedModels   []protocol.ModelInfo
			onModelsChanged func([]protocol.ModelInfo)
		)
		s.mu.Lock()
		if s.reconcileCapture == cap {
			s.reconcileCapture = nil
		}
		if err == nil && !s.closed {
			cap.finalize()
			modelsChanged, updatedModels = s.applyConfigStateLocked(resp.ConfigOptions, resp.Modes)
			onModelsChanged = s.onModelsChanged
		}
		aborted := s.closed || s.activeTurn != nil || watchCtx.Err() != nil
		s.mu.Unlock()

		if modelsChanged && onModelsChanged != nil {
			onModelsChanged(updatedModels)
		}
		if err != nil || aborted {
			return
		}

		var emits []queuedEmit
		hadProgress := false
		emittedNewMsg := false
		stuckPendingID := ""

		// 1. Reconcile tracked pending background tools.
		pendingIDs := make([]string, 0, len(pendingTools))
		for id := range pendingTools {
			pendingIDs = append(pendingIDs, id)
		}
		slices.Sort(pendingIDs)

		for _, id := range pendingIDs {
			tracked := pendingTools[id]
			rt := cap.allTools[id]
			if rt == nil {
				// Tool disappeared from load replay: treat as completed so we can observe any reply.
				completedPendingToolInCycle = true
				delete(pendingTools, id)
				delete(pendingPolls, id)
				emittedToolStatus[id] = acp.ToolCallStatusCompleted
				s.mu.Lock()
				delete(s.activeBgTools, id)
				s.mu.Unlock()
				hadProgress = true
				continue
			}

			outDelta := computeOutputDelta(emittedToolOutput[id], rt.output)
			if rt.output != "" {
				emittedToolOutput[id] = rt.output
			}
			emittedCount := emittedToolBytes[id]
			outDelta = adapter.BoundToolOutputDelta(&emittedCount, outDelta, adapter.MaxEmittedToolOutputBytes)
			emittedToolBytes[id] = emittedCount

			if isTerminalACPStatus(rt.status) {
				completedPendingToolInCycle = true
				emits = append(emits, flushReactiveOpenMsg()...)
				tid := ensureReactiveTurn()
				name := nonEmpty(rt.name, tracked.name, rt.title, tracked.title, id)
				title := nonEmpty(rt.title, tracked.title, name)
				kind := rt.acpKind
				if kind == "" {
					kind = tracked.acpKind
				}
				locs := rt.locations
				if len(locs) == 0 {
					locs = tracked.locations
				}
				rawIn := rt.rawInput
				if len(rawIn) == 0 {
					rawIn = tracked.rawInput
				}
				add := rt.additions
				del := rt.deletions
				if add == 0 && del == 0 {
					add = tracked.additions
					del = tracked.deletions
				}
				emits = append(emits, queuedEmit{
					typ:    protocol.EventToolCallUpdated,
					turnID: tid,
					payload: protocol.ToolCallUpdatePayload{
						ToolCallID:  id,
						Status:      mapToolCallStatus(rt.status, false),
						OutputDelta: outDelta,
						Locations:   mapACPLocations(locs),
						Additions:   add,
						Deletions:   del,
					},
				})
				emits = append(emits, queuedEmit{
					typ:    protocol.EventWorkLogEntry,
					turnID: tid,
					payload: protocol.WorkLogPayload{
						EntryID:   id,
						Kind:      mapWorkLogKind(kind, name),
						Title:     nonEmpty(title, id),
						FilePaths: collectApprovalPaths(locs, rt.diffs, extractRawInputPaths(rawIn)),
						Additions: add,
						Deletions: del,
						Status:    mapWorkLogStatus(rt.status),
					},
				})
				if len(rt.diffs) > 0 {
					s.mu.Lock()
					diffPayload, ok := s.diffs.record("", rt.diffs)
					s.mu.Unlock()
					if ok {
						emits = append(emits, queuedEmit{
							typ:     protocol.EventDiffUpdated,
							turnID:  tid,
							payload: diffPayload,
						})
					}
				}
				delete(pendingTools, id)
				delete(pendingPolls, id)
				emittedToolStatus[id] = rt.status
				s.mu.Lock()
				s.recordReconciledToolTerminalLocked(id, rt.status)
				if rt.status == acp.ToolCallStatusCompleted {
					s.observeBgControlToolLocked(id, name, title, rt.status, rawIn, rt.output)
					pendingSubagents = s.pendingSubagentWakeups
				}
				s.mu.Unlock()
				hadProgress = true
			} else {
				if rt.status == acp.ToolCallStatusPending && !pendingNudged[id] {
					tracked.status = rt.status
					if len(rt.rawInput) > 0 {
						tracked.rawInput = cloneRawJSON(rt.rawInput)
					}
					if len(rt.locations) > 0 {
						tracked.locations = slices.Clone(rt.locations)
					}
					if rt.title != "" {
						tracked.title = rt.title
					}
					if rt.name != "" {
						tracked.name = rt.name
					}
					if rt.acpKind != "" {
						tracked.acpKind = rt.acpKind
					}
					pendingPolls[id]++
					if pendingPolls[id] >= timing.pendingNudgePolls && stuckPendingID == "" {
						stuckPendingID = id
					}
				} else {
					delete(pendingPolls, id)
				}
				if outDelta != "" && reactiveTurnID != "" {
					emits = append(emits, queuedEmit{
						typ:    protocol.EventToolCallUpdated,
						turnID: reactiveTurnID,
						payload: protocol.ToolCallUpdatePayload{
							ToolCallID:  id,
							Status:      mapToolCallStatus(rt.status, false),
							OutputDelta: outDelta,
						},
					})
					hadProgress = true
				}
			}
		}

		// 2. Discover any brand-new follow-up tool calls launched during the reactive wakeup.
		for _, id := range cap.tailToolOrder {
			if _, isPending := pendingTools[id]; isPending {
				continue
			}
			if prevSt, seen := emittedToolStatus[id]; seen && isTerminalACPStatus(prevSt) {
				continue
			}
			rt := cap.allTools[id]
			if rt == nil {
				continue
			}
			emits = append(emits, flushReactiveOpenMsg()...)
			tid := ensureReactiveTurn()
			name := nonEmpty(rt.name, rt.title, id)
			title := nonEmpty(rt.title, name)
			toolKind := mapToolCallKind(rt.acpKind, name)
			locs := mapACPLocations(rt.locations)
			filePaths := collectApprovalPaths(rt.locations, rt.diffs, extractRawInputPaths(rt.rawInput))

			emits = append(emits, queuedEmit{
				typ:    protocol.EventToolCallStarted,
				turnID: tid,
				payload: protocol.ToolCallPayload{
					ToolCallID: id,
					Name:       name,
					Kind:       toolKind,
					Input:      adapter.BoundToolInputJSONFor(name, toolKind, rt.rawInput),
					Locations:  locs,
					Status:     mapToolCallStatus(rt.status, true),
				},
			})
			emits = append(emits, queuedEmit{
				typ:    protocol.EventWorkLogEntry,
				turnID: tid,
				payload: protocol.WorkLogPayload{
					EntryID:   id,
					Kind:      mapWorkLogKind(rt.acpKind, name),
					Title:     nonEmpty(title, id),
					FilePaths: filePaths,
					Additions: rt.additions,
					Deletions: rt.deletions,
					Status:    mapWorkLogStatus(rt.status),
				},
			})
			if isTerminalACPStatus(rt.status) {
				var outBytes int
				outDelta := adapter.BoundToolOutputDelta(&outBytes, rt.output, adapter.MaxEmittedToolOutputBytes)
				emits = append(emits, queuedEmit{
					typ:    protocol.EventToolCallUpdated,
					turnID: tid,
					payload: protocol.ToolCallUpdatePayload{
						ToolCallID:  id,
						Status:      mapToolCallStatus(rt.status, false),
						OutputDelta: outDelta,
						Locations:   locs,
						Additions:   rt.additions,
						Deletions:   rt.deletions,
					},
				})
				emittedToolStatus[id] = rt.status
				s.mu.Lock()
				s.recordReconciledToolTerminalLocked(id, rt.status)
				if rt.status == acp.ToolCallStatusCompleted {
					s.observeBgControlToolLocked(id, name, title, rt.status, rt.rawInput, rt.output)
					pendingSubagents = s.pendingSubagentWakeups
				}
				s.mu.Unlock()
			} else if !isDaemonToolInput(rt.rawInput) {
				trackedNew := &trackedToolCall{
					id:          id,
					name:        name,
					title:       title,
					acpKind:     rt.acpKind,
					status:      rt.status,
					locations:   slices.Clone(rt.locations),
					rawInput:    cloneRawJSON(rt.rawInput),
					prevOutput:  rt.output,
					additions:   rt.additions,
					deletions:   rt.deletions,
					startedAtMs: time.Now().UnixMilli(),
				}
				pendingTools[id] = trackedNew
				s.mu.Lock()
				if s.activeBgTools == nil {
					s.activeBgTools = make(map[string]*trackedToolCall)
				}
				s.activeBgTools[id] = cloneTrackedTool(trackedNew)
				s.mu.Unlock()
				emittedToolStatus[id] = rt.status
				emittedToolOutput[id] = rt.output
				if rt.status == acp.ToolCallStatusPending && !pendingNudged[id] {
					pendingPolls[id] = 1
					if pendingPolls[id] >= timing.pendingNudgePolls && stuckPendingID == "" {
						stuckPendingID = id
					}
				}
			}
			if len(rt.diffs) > 0 {
				s.mu.Lock()
				diffPayload, ok := s.diffs.record("", rt.diffs)
				s.mu.Unlock()
				if ok {
					emits = append(emits, queuedEmit{
						typ:     protocol.EventDiffUpdated,
						turnID:  tid,
						payload: diffPayload,
					})
				}
			}
			hadProgress = true
		}

		// 3. Diff new reactive assistant messages beyond the Turn-N baseline.
		newMsgs := diffReplayedMessages(cap.tailMsgs, emittedMsgs)
		newDistinctOffset := len(newMsgs) - max(0, len(cap.tailMsgs)-prevTailMsgCount)
		prevTailMsgCount = max(prevTailMsgCount, len(cap.tailMsgs))
		for i, msg := range newMsgs {
			emittedMsgs = append(emittedMsgs, msg)
			if i >= newDistinctOffset && reactiveOpenMsgID != "" {
				emits = append(emits, flushReactiveOpenMsg()...)
			}
			if strings.TrimSpace(msg) == "" || adapter.IsDegenerateToolFiller(msg) {
				continue
			}
			tid := ensureReactiveTurn()
			if reactiveOpenMsgID == "" {
				reactiveMsgSeq++
				reactiveOpenMsgID = fmt.Sprintf("%s-msg-%d", tid, reactiveMsgSeq)
				reactiveOpenMsgBuf.Reset()
			}
			reactiveOpenMsgBuf.WriteString(msg)
			emits = append(emits, queuedEmit{
				typ:    protocol.EventMessageDelta,
				turnID: tid,
				payload: protocol.MessageDeltaPayload{
					MessageID: reactiveOpenMsgID,
					Role:      protocol.RoleAssistant,
					Delta:     msg,
				},
			})
			hadProgress = true
			emittedNewMsg = true
		}

		for _, ev := range emits {
			if watchCtx.Err() != nil {
				return
			}
			s.emit(context.Background(), ev.typ, ev.turnID, ev.payload)
		}

		// 4. Unblock a reactive tool stuck in `pending` waiting for ACP RequestPermission.
		// Antigravity ACP never dispatches session/request_permission during session/load or
		// session/resume, so a reactive wakeup tool (e.g. from `schedule` in AccessAsk or an
		// irreversible command in AccessFullAuto) would deadlock indefinitely unless we attach
		// an internal continuation session/prompt so RequestPermission can flow through bridge.
		if stuckPendingID != "" {
			pendingNudged[stuckPendingID] = true
			delete(pendingPolls, stuckPendingID)
			for _, ev := range flushReactiveOpenMsg() {
				if watchCtx.Err() != nil {
					return
				}
				s.emit(context.Background(), ev.typ, ev.turnID, ev.payload)
			}
			tid := ensureReactiveTurn()
			handled, nextBgTools, nextPendingSubagents, nextBaselineMsgs := s.runPendingToolContinuation(
				watchCtx,
				tid,
				reactiveStartedAt,
				reactiveMsgSeq,
				stuckPendingID,
				pendingTools,
			)
			if handled {
				reactiveCompleted = true
				if (len(nextBgTools) == 0 && nextPendingSubagents <= 0) || watchCtx.Err() != nil {
					return
				}
				// Continuation turn itself armed or still has pending background tool(s)/subagent(s):
				// reset reconciler state in place to keep watching cleanly without spawning a racy goroutine.
				pendingTools = nextBgTools
				if pendingTools == nil {
					pendingTools = make(map[string]*trackedToolCall)
				}
				pendingSubagents = max(0, nextPendingSubagents)
				emittedMsgs = nextBaselineMsgs
				prevTailMsgCount = len(nextBaselineMsgs)
				emittedToolOutput = make(map[string]string, len(pendingTools))
				emittedToolBytes = make(map[string]int, len(pendingTools))
				for id, tc := range pendingTools {
					emittedToolStatus[id] = tc.status
					emittedToolOutput[id] = tc.prevOutput
					emittedToolBytes[id] = tc.emittedOutputBytes
				}
				reactiveTurnID = ""
				reactiveStartedAt = time.Time{}
				reactiveMsgSeq = 0
				reactiveOpenMsgID = ""
				reactiveOpenMsgBuf.Reset()
				postToolDeadline = time.Time{}
				quietConfirmDeadline = time.Time{}
				subagentDeadline = time.Time{}
				reactiveCompleted = false
				completedPendingToolInCycle = false
				clear(pendingPolls)
				s.emitBackgroundSnapshot(pendingSubagents, pendingTools)
				interval = timing.pollInitial
				timer.Reset(interval)
				continue
			}
		}

		s.emitBackgroundSnapshot(pendingSubagents, pendingTools)
		now := time.Now()
		switch {
		case len(pendingTools) > 0:
			postToolDeadline = time.Time{}
			quietConfirmDeadline = time.Time{}
			subagentDeadline = time.Time{}
			if hadProgress {
				interval = timing.pollInitial
			} else {
				interval = min(interval+interval/2, timing.pollMax)
			}

		case reactiveTurnID != "":
			subagentDeadline = time.Time{}
			if emittedNewMsg {
				quietConfirmDeadline = now.Add(timing.quietConfirm)
				postToolDeadline = time.Time{}
				interval = timing.quietConfirm
			} else if hadProgress {
				// Reactive wakeup executed synchronous tool(s); wait for post-tool output.
				quietConfirmDeadline = time.Time{}
				postToolDeadline = now.Add(timing.settleTimeout)
				interval = timing.pollInitial
			} else if !quietConfirmDeadline.IsZero() && !now.Before(quietConfirmDeadline) {
				// Current reactive wakeup turn has settled cleanly.
				resetSettledReactiveCycle()
				if pendingSubagents <= 0 {
					return
				}
				subagentDeadline = now.Add(timing.subagentTimeout)
				interval = timing.pollInitial
			} else if !quietConfirmDeadline.IsZero() {
				interval = max(25*time.Millisecond, time.Until(quietConfirmDeadline))
			} else {
				if postToolDeadline.IsZero() {
					postToolDeadline = now.Add(timing.settleTimeout)
				}
				if now.After(postToolDeadline) {
					resetSettledReactiveCycle()
					if pendingSubagents <= 0 {
						return
					}
					subagentDeadline = now.Add(timing.subagentTimeout)
					interval = timing.pollInitial
				} else {
					interval = min(interval+interval/2, timing.pollMax)
				}
			}

		case pendingSubagents > 0:
			// Awaiting asynchronous completion/reply from spawned background subagent(s)/worker(s).
			if subagentDeadline.IsZero() {
				subagentDeadline = now.Add(timing.subagentTimeout)
			}
			if now.After(subagentDeadline) {
				s.mu.Lock()
				s.clearPendingBackgroundLocked()
				s.mu.Unlock()
				return
			}
			interval = min(interval+interval/2, timing.pollMax)

		default:
			// No active reactive turn and no pending subagents (e.g. pending tool disappeared from load):
			// wait up to settleTimeout for any post-tool reply before concluding.
			if postToolDeadline.IsZero() {
				postToolDeadline = now.Add(timing.settleTimeout)
			}
			if now.After(postToolDeadline) {
				return
			}
			if hadProgress {
				interval = timing.pollInitial
			} else {
				interval = min(interval+interval/2, timing.pollMax)
			}
		}

		timer.Reset(interval)
	}
}

func (s *sessionHandle) runPendingToolContinuation(
	watchCtx context.Context,
	turnID string,
	startedAt time.Time,
	msgSeq int,
	stuckToolID string,
	pendingTools map[string]*trackedToolCall,
) (handled bool, nextBgTools map[string]*trackedToolCall, nextPendingSubagents int, nextBaselineMsgs []string) {
	s.mu.Lock()
	if s.closed || s.activeTurn != nil || watchCtx.Err() != nil {
		s.mu.Unlock()
		return false, nil, 0, nil
	}
	contCtx, contCancel := context.WithCancel(watchCtx)
	ts := &turnState{
		turnID:                 turnID,
		startedAt:              startedAt,
		promptCtx:              contCtx,
		promptCancel:           contCancel,
		done:                   make(chan struct{}),
		isReactiveContinuation: true,
		msgSeq:                 msgSeq,
	}
	s.activeTurn = ts
	s.status = protocol.SessionRunning
	s.turnReportedCostUSD = 0
	s.hasTurnReportedCost = false
	for id, tc := range pendingTools {
		if tc == nil {
			continue
		}
		if _, exists := s.tools[id]; !exists {
			s.tools[id] = cloneTrackedTool(tc)
		}
	}
	sid := s.acpSessionID
	s.mu.Unlock()

	defer func() {
		contCancel()
		close(ts.done)
	}()

	resp, promptErr := s.conn.Prompt(contCtx, acp.PromptRequest{
		SessionId: sid,
		Prompt: []acp.ContentBlock{
			acp.TextBlock(reactivePendingContinuePrompt),
		},
	})

	var (
		pendingEvents []queuedEmit
		usageDelta    *protocol.TokenUsage
		wasCancelled  bool
		resolvedModel string
		permCancels   []context.CancelFunc
	)

	s.mu.Lock()
	pendingEvents = append(pendingEvents, s.flushActiveThoughtLocked(ts)...)
	pendingEvents = append(pendingEvents, s.flushActiveMessageLocked(ts, false)...)
	wasCancelled = ts.cancelRequested || watchCtx.Err() != nil
	if resp.Usage != nil {
		u := s.computeTurnUsageDeltaLocked(*resp.Usage)
		usageDelta = &u
	}
	if s.hasTurnReportedCost && s.turnReportedCostUSD > 0 {
		if usageDelta == nil {
			usageDelta = &protocol.TokenUsage{}
		}
		usageDelta.CostUSD = s.turnReportedCostUSD
		usageDelta.CostSource = protocol.UsageCostSourceReported
	}
	if (s.lastContextUsed > 0 || s.lastContextSize > 0) && (usageDelta != nil || s.hasTurnContextUpdate) {
		if usageDelta == nil {
			usageDelta = &protocol.TokenUsage{}
		}
		if s.lastContextUsed > 0 {
			usageDelta.ContextTokens = s.lastContextUsed
		}
		if s.lastContextSize > 0 {
			usageDelta.ContextWindow = s.lastContextSize
		}
	}
	s.turnReportedCostUSD = 0
	s.hasTurnReportedCost = false
	s.hasTurnContextUpdate = false
	resolvedModel = strings.TrimSpace(s.model)
	for id, cancel := range s.pendingPerms {
		permCancels = append(permCancels, cancel)
		delete(s.pendingPerms, id)
	}
	finalToolStatus := "done"
	if promptErr != nil || wasCancelled {
		finalToolStatus = "failed"
	}
	if !wasCancelled {
		// Prevent re-watching the already-unblocked pending tool if upstream omitted its terminal update.
		delete(s.tools, stuckToolID)
		delete(s.activeBgTools, stuckToolID)
	}
	if promptErr == nil && !wasCancelled && resp.StopReason == acp.StopReasonEndTurn && s.canWatchAntigravityBackgroundLocked() {
		nextBgTools = s.mergeAndCollectActiveBgToolsLocked()
		nextPendingSubagents = s.pendingSubagentWakeups
		if len(nextBgTools) > 0 || nextPendingSubagents > 0 {
			nextBaselineMsgs = slices.Clone(ts.seenRawMsgs)
		}
	}
	clear(s.reconciledTools)
	s.reconciledMsgs = nil
	pendingEvents = append(pendingEvents, s.finalizeOpenToolsLocked(turnID, finalToolStatus)...)
	if s.activeTurn == ts {
		s.activeTurn = nil
	}
	stopReason := mapStopReason(resp.StopReason, promptErr, wasCancelled)
	if !s.closed {
		if stopReason == "error" {
			s.status = protocol.SessionError
		} else {
			s.status = protocol.SessionIdle
		}
	}
	s.mu.Unlock()

	for _, cancel := range permCancels {
		cancel()
	}
	for _, ev := range pendingEvents {
		s.emit(context.Background(), ev.typ, ev.turnID, ev.payload)
	}
	if promptErr != nil && stopReason == "error" {
		s.emitPromptError(turnID, promptErr)
	}
	durMs := max(int64(0), time.Since(startedAt).Milliseconds())
	s.emit(context.Background(), protocol.EventTurnCompleted, turnID, protocol.TurnCompletedPayload{
		TurnID:     turnID,
		StopReason: stopReason,
		DurationMs: durMs,
		Harness:    s.profile.kind,
		Model:      resolvedModel,
		Usage:      usageDelta,
	})
	return true, nextBgTools, nextPendingSubagents, nextBaselineMsgs
}

func computeOutputDelta(prev, curr string) string {
	if curr == "" || curr == prev {
		return ""
	}
	if prev != "" && strings.HasPrefix(curr, prev) {
		return curr[len(prev):]
	}
	return curr
}

// diffReplayedMessages returns the ordered suffix of replayed assistant messages that appear
// strictly after the already-emitted baseline messages. It tolerates both 1:1 per-message chunks
// and split/merged chunks between live streaming and session/load replay.
func diffReplayedMessages(replayed, baseline []string) []string {
	if len(replayed) == 0 {
		return nil
	}
	if len(baseline) == 0 {
		return slices.Clone(replayed)
	}

	rIdx := 0
	remInChunk := ""
	for _, want := range baseline {
		if want == "" {
			continue
		}
		if remInChunk == "" && rIdx < len(replayed) && replayed[rIdx] == want {
			rIdx++
			continue
		}
		// Handle split chunks (multiple replayed chunks concatenating to `want`) or
		// merged chunks (one replayed chunk starting with `want` followed by new text).
		var acc strings.Builder
		if remInChunk != "" {
			acc.WriteString(remInChunk)
			remInChunk = ""
		}
		matched := false
		for {
			cur := acc.String()
			if cur == want {
				matched = true
				break
			}
			if strings.HasPrefix(cur, want) {
				remInChunk = cur[len(want):]
				matched = true
				break
			}
			if !strings.HasPrefix(want, cur) || rIdx >= len(replayed) {
				break
			}
			acc.WriteString(replayed[rIdx])
			rIdx++
		}
		if !matched {
			// Baseline drifted (e.g. compaction); fall back to exact suffix after matching tail count.
			if len(replayed) <= len(baseline) {
				return nil
			}
			return slices.Clone(replayed[len(baseline):])
		}
	}

	var out []string
	if remInChunk != "" {
		out = append(out, remInChunk)
	}
	if rIdx < len(replayed) {
		out = append(out, replayed[rIdx:]...)
	}
	return out
}
