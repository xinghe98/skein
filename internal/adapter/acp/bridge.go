package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	acp "github.com/coder/acp-go-sdk"
	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
)

type queuedEmit struct {
	typ     protocol.EventType
	turnID  string
	payload any
}

type acpClientBridge struct {
	session *sessionHandle
}

// Compile-time interface assertions against github.com/coder/acp-go-sdk v0.20.0.
var (
	_ acp.Client                         = (*acpClientBridge)(nil)
	_ acp.ClientUnstableAuthStatusUpdate = (*acpClientBridge)(nil)
)

// SessionUpdate translates all 20 ACP v1 SessionUpdate union variants into canonical
// pkg/protocol events without holding sessionHandle.mu across Sink.Emit calls.
func (b *acpClientBridge) SessionUpdate(ctx context.Context, params acp.SessionNotification) error {
	s := b.session
	u := params.Update

	var out []queuedEmit
	var modelsChanged bool
	var updatedModels []protocol.ModelInfo
	var onModelsChanged func([]protocol.ModelInfo)

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}

	// Capture available_commands_update in BOTH live and LoadSession replay modes.
	if u.AvailableCommandsUpdate != nil {
		commandsChanged, updatedCommands := s.applyAvailableCommandsLocked(u.AvailableCommandsUpdate.AvailableCommands)
		onCommandsChanged := s.onCommandsChanged
		s.mu.Unlock()
		if commandsChanged && onCommandsChanged != nil {
			onCommandsChanged(updatedCommands)
		}
		return nil
	}

	// During LoadSession replay (initial resume or background reactive reconcile), suppress direct
	// timeline emissions while still refreshing metadata and capturing replay updates if reconciling.
	if s.suppressReplay || s.reconcileCapture != nil {
		if s.reconcileCapture != nil {
			s.reconcileCapture.recordUpdate(u)
		}
		switch {
		case u.SessionInfoUpdate != nil:
			if title, ok := u.SessionInfoUpdate.Title.Value(); ok {
				s.title = title
			} else if u.SessionInfoUpdate.Title.IsNull() {
				s.title = ""
			}
		case u.ConfigOptionUpdate != nil:
			modelsChanged, updatedModels = s.applyConfigStateLocked(u.ConfigOptionUpdate.ConfigOptions, nil)
			onModelsChanged = s.onModelsChanged
		case u.CurrentModeUpdate != nil:
			s.currentUpstreamMode = string(u.CurrentModeUpdate.CurrentModeId)
			s.syncAccessModeFromUpstreamLocked()
		case u.UsageUpdate != nil:
			if u.UsageUpdate.Cost != nil &&
				u.UsageUpdate.Cost.Amount > 0 &&
				strings.EqualFold(strings.TrimSpace(u.UsageUpdate.Cost.Currency), "USD") {
				s.prevReportedCostUSD = u.UsageUpdate.Cost.Amount
				s.hasPrevReportedCost = true
			}
			if u.UsageUpdate.Used > 0 {
				s.lastContextUsed = u.UsageUpdate.Used
			}
			if u.UsageUpdate.Size > 0 {
				s.lastContextSize = u.UsageUpdate.Size
			}
		}
		s.mu.Unlock()
		if modelsChanged && onModelsChanged != nil {
			onModelsChanged(updatedModels)
		}
		return nil
	}

	turnID := ""
	if s.activeTurn != nil {
		turnID = s.activeTurn.turnID
	}
	touchedUnsolicited := false
	currentOrUnsolicitedLocked := func() *turnState {
		if s.activeTurn != nil {
			turnID = s.activeTurn.turnID
			return s.activeTurn
		}
		ts := s.ensureUnsolicitedTurnLocked()
		turnID = ts.turnID
		touchedUnsolicited = true
		return ts
	}

	switch {
	case u.AgentThoughtChunk != nil:
		if u.AgentThoughtChunk.Content.Text != nil {
			delta := u.AgentThoughtChunk.Content.Text.Text
			if delta != "" {
				if s.activeTurn == nil && s.isReplayTailActiveLocked(time.Now()) {
					break
				}
				ts := currentOrUnsolicitedLocked()
				out = append(out, s.flushActiveMessageLocked(ts, true)...)
				if ts.activeThoughtID == "" {
					ts.thoughtSeq++
					ts.activeThoughtID = fmt.Sprintf("%s-thought-%d", ts.turnID, ts.thoughtSeq)
					ts.thoughtStartedAt = time.Now()
				}
				out = append(out, queuedEmit{
					typ:    protocol.EventThoughtDelta,
					turnID: turnID,
					payload: protocol.ThoughtDeltaPayload{
						ThoughtID: ts.activeThoughtID,
						Delta:     delta,
					},
				})
			}
		}

	case u.AgentMessageChunk != nil:
		if tb := u.AgentMessageChunk.Content.Text; tb != nil && tb.Text != "" {
			if s.activeTurn == nil && s.isReplayTailActiveLocked(time.Now()) {
				break
			}
			ts := currentOrUnsolicitedLocked()
			out = append(out, s.flushActiveThoughtLocked(ts)...)
			out = append(out, s.appendAgentMessageChunkLocked(ts, turnID, tb.Text)...)
		}

	case u.ToolCall != nil:
		tc := u.ToolCall
		toolID := string(tc.ToolCallId)
		if _, already := s.reconciledTools[toolID]; already {
			if s.activeTurn != nil {
				out = append(out, s.flushActiveThoughtLocked(s.activeTurn)...)
				out = append(out, s.flushActiveMessageLocked(s.activeTurn, true)...)
			}
			break
		}
		if s.activeTurn == nil {
			if st, seen := s.seenToolTerminal[toolID]; seen && isTerminalACPStatus(st) {
				s.armReplayTailLocked(time.Now())
				break
			}
			// A brand-new unseen tool call ends any trailing replay suppression immediately.
			s.replayTailUntil = time.Time{}
		}
		ts := currentOrUnsolicitedLocked()
		out = append(out, s.flushActiveThoughtLocked(ts)...)
		out = append(out, s.flushActiveMessageLocked(ts, true)...)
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
		normLocs := normalizeACPLocations(tc.Locations)
		tracked := &trackedToolCall{
			id:          toolID,
			name:        name,
			title:       title,
			acpKind:     tc.Kind,
			status:      tc.Status,
			locations:   normLocs,
			rawInput:    cloneRawJSON(tc.RawInput),
			prevOutput:  textOut,
			additions:   add,
			deletions:   del,
			startedAtMs: time.Now().UnixMilli(),
		}
		if tc.Status != acp.ToolCallStatusCompleted && tc.Status != acp.ToolCallStatusFailed {
			s.tools[toolID] = tracked
		} else {
			if tc.Status == acp.ToolCallStatusCompleted {
				s.observeBgControlToolLocked(toolID, name, title, tc.Status, tc.RawInput, textOut)
			}
			delete(s.activeBgTools, toolID)
			if s.seenToolTerminal == nil {
				s.seenToolTerminal = make(map[string]acp.ToolCallStatus)
			}
			s.seenToolTerminal[toolID] = tc.Status
		}

		locations := mapACPLocations(normLocs)
		filePaths := collectApprovalPaths(normLocs, diffs, extractRawInputPaths(tc.RawInput))

		toolKind := mapToolCallKind(tc.Kind, name)
		out = append(out, queuedEmit{
			typ:    protocol.EventToolCallStarted,
			turnID: turnID,
			payload: protocol.ToolCallPayload{
				ToolCallID: toolID,
				Name:       name,
				Kind:       toolKind,
				Input:      adapter.BoundToolInputJSONFor(name, toolKind, tc.RawInput),
				Locations:  locations,
				Status:     mapToolCallStatus(tc.Status, true),
			},
		})
		out = append(out, queuedEmit{
			typ:    protocol.EventWorkLogEntry,
			turnID: turnID,
			payload: protocol.WorkLogPayload{
				EntryID:   toolID,
				Kind:      mapWorkLogKind(tc.Kind, name),
				Title:     nonEmpty(title, toolID),
				FilePaths: filePaths,
				Additions: add,
				Deletions: del,
				Status:    mapWorkLogStatus(tc.Status),
			},
		})
		if len(diffs) > 0 {
			if diffPayload, ok := s.diffs.record("", diffs); ok {
				out = append(out, queuedEmit{
					typ:     protocol.EventDiffUpdated,
					turnID:  turnID,
					payload: diffPayload,
				})
			}
		}

	case u.ToolCallUpdate != nil:
		tu := u.ToolCallUpdate
		toolID := string(tu.ToolCallId)
		if _, already := s.reconciledTools[toolID]; already {
			break
		}
		if s.activeTurn == nil {
			if st, seen := s.seenToolTerminal[toolID]; seen && isTerminalACPStatus(st) {
				s.armReplayTailLocked(time.Now())
				break
			}
			_ = currentOrUnsolicitedLocked()
		}
		tracked := s.ensureTrackedToolLocked(toolID)

		if title, ok := tu.Title.Value(); ok && title != "" {
			tracked.title = normalizeACPTitle(title)
		}
		if name, ok := tu.Name.Value(); ok && name != "" {
			tracked.name = name
		}
		if kind, ok := tu.Kind.Value(); ok && kind != "" {
			tracked.acpKind = kind
		}
		statusVal, hasStatus := tu.Status.Value()
		if hasStatus && statusVal != "" {
			tracked.status = statusVal
		}
		if locs, ok := tu.Locations.Value(); ok {
			tracked.locations = normalizeACPLocations(locs)
		}
		if rawIn, ok := tu.RawInput.Value(); ok && len(rawIn) > 0 {
			tracked.rawInput = cloneRawJSON(rawIn)
		}

		var diffs []acp.ToolCallContentDiff
		var currOutput string
		if contentSlice, ok := tu.Content.Value(); ok {
			var add, del int
			diffs, currOutput, add, del = inspectToolCallContents(contentSlice)
			if len(diffs) > 0 {
				tracked.additions = add
				tracked.deletions = del
			}
		}
		if currOutput == "" {
			if rawOut, ok := tu.RawOutput.Value(); ok && len(rawOut) > 0 {
				currOutput = formatRawOutputText(rawOut)
			}
		}

		outputDelta := ""
		if currOutput != "" {
			if strings.HasPrefix(currOutput, tracked.prevOutput) {
				outputDelta = currOutput[len(tracked.prevOutput):]
			} else {
				outputDelta = currOutput
			}
			tracked.prevOutput = currOutput
			outputDelta = adapter.BoundToolOutputDelta(&tracked.emittedOutputBytes, outputDelta, adapter.MaxEmittedToolOutputBytes)
		}

		out = append(out, queuedEmit{
			typ:    protocol.EventToolCallUpdated,
			turnID: turnID,
			payload: protocol.ToolCallUpdatePayload{
				ToolCallID:  toolID,
				Status:      mapToolCallStatus(tracked.status, false),
				OutputDelta: outputDelta,
				Locations:   mapACPLocations(tracked.locations),
				Additions:   tracked.additions,
				Deletions:   tracked.deletions,
			},
		})

		if hasStatus && (statusVal == acp.ToolCallStatusCompleted || statusVal == acp.ToolCallStatusFailed) {
			if statusVal == acp.ToolCallStatusCompleted {
				s.observeBgControlToolLocked(toolID, tracked.name, tracked.title, statusVal, tracked.rawInput, tracked.prevOutput)
			}
			filePaths := collectApprovalPaths(tracked.locations, diffs, extractRawInputPaths(tracked.rawInput))
			out = append(out, queuedEmit{
				typ:    protocol.EventWorkLogEntry,
				turnID: turnID,
				payload: protocol.WorkLogPayload{
					EntryID:   toolID,
					Kind:      mapWorkLogKind(tracked.acpKind, nonEmpty(tracked.name, tracked.title)),
					Title:     nonEmpty(tracked.title, tracked.name, toolID),
					FilePaths: filePaths,
					Additions: tracked.additions,
					Deletions: tracked.deletions,
					Status:    mapWorkLogStatus(tracked.status),
				},
			})
			// Release completed/failed tool tracking buffers so long-lived ACP sessions do
			// not retain unbounded prevOutput / rawInput copies on the daemon heap.
			delete(s.tools, toolID)
			delete(s.activeBgTools, toolID)
			if s.seenToolTerminal == nil {
				s.seenToolTerminal = make(map[string]acp.ToolCallStatus)
			}
			s.seenToolTerminal[toolID] = statusVal
		}

		if len(diffs) > 0 {
			if diffPayload, ok := s.diffs.record("", diffs); ok {
				out = append(out, queuedEmit{
					typ:     protocol.EventDiffUpdated,
					turnID:  turnID,
					payload: diffPayload,
				})
			}
		}

	case u.Plan != nil:
		out = append(out, queuedEmit{
			typ:    protocol.EventPlanUpdated,
			turnID: turnID,
			payload: protocol.PlanUpdatedPayload{
				Steps: mapPlanEntries(u.Plan.Entries),
			},
		})

	case u.PlanUpdate != nil:
		if items := u.PlanUpdate.Plan.Items; items != nil {
			out = append(out, queuedEmit{
				typ:    protocol.EventPlanUpdated,
				turnID: turnID,
				payload: protocol.PlanUpdatedPayload{
					Steps: mapPlanEntries(items.Entries),
				},
			})
		} else if md := u.PlanUpdate.Plan.Markdown; md != nil {
			out = append(out, queuedEmit{
				typ:    protocol.EventPlanUpdated,
				turnID: turnID,
				payload: protocol.PlanUpdatedPayload{
					Steps: parseMarkdownPlanSteps(md.Content),
				},
			})
		}

	case u.UserMessageChunk != nil:
		text := ""
		if tb := u.UserMessageChunk.Content.Text; tb != nil {
			text = tb.Text
		}
		if s.profile.kind == protocol.HarnessAntigravity && isAntigravitySystemWakeupChunk(text) {
			s.reconcileSubagentWakeupMessageLocked(text)
		}
		if s.activeTurn == nil && s.bgWatchCancel != nil {
			if !isAntigravitySystemWakeupChunk(text) {
				s.armReplayTailLocked(time.Now())
			}
		}

	case u.PlanRemoved != nil:
		out = append(out, queuedEmit{
			typ:     protocol.EventPlanUpdated,
			turnID:  turnID,
			payload: protocol.PlanUpdatedPayload{Steps: []protocol.PlanStep{}},
		})

	case u.SubagentUpdate != nil:
		if s.activeTurn == nil {
			_ = currentOrUnsolicitedLocked()
		}
		sub := u.SubagentUpdate
		subID := string(sub.SessionId)
		title, _ := sub.Title.Value()
		desc, _ := sub.Description.Value()
		out = append(out, queuedEmit{
			typ:    protocol.EventWorkLogEntry,
			turnID: turnID,
			payload: protocol.WorkLogPayload{
				EntryID: subID,
				Kind:    "subagent",
				Title:   nonEmpty(title, desc, "Subagent "+subID),
				Summary: desc,
				Status:  "running",
			},
		})

	case u.SessionInfoUpdate != nil:
		changed := false
		if title, ok := u.SessionInfoUpdate.Title.Value(); ok {
			s.title = title
			changed = true
		} else if u.SessionInfoUpdate.Title.IsNull() {
			s.title = ""
			changed = true
		}
		if changed {
			out = append(out, queuedEmit{
				typ:     protocol.EventSessionUpdated,
				turnID:  "",
				payload: s.sessionSnapshotLocked(),
			})
		}

	case u.ConfigOptionUpdate != nil:
		modelsChanged, updatedModels = s.applyConfigStateLocked(u.ConfigOptionUpdate.ConfigOptions, nil)
		onModelsChanged = s.onModelsChanged
		out = append(out, queuedEmit{
			typ:     protocol.EventSessionUpdated,
			turnID:  "",
			payload: s.sessionSnapshotLocked(),
		})

	case u.CurrentModeUpdate != nil:
		s.currentUpstreamMode = string(u.CurrentModeUpdate.CurrentModeId)
		s.syncAccessModeFromUpstreamLocked()
		out = append(out, queuedEmit{
			typ:     protocol.EventSessionUpdated,
			turnID:  "",
			payload: s.sessionSnapshotLocked(),
		})

	case u.Notice != nil:
		if u.Notice.Severity == acp.NoticeSeverityError {
			msg := u.Notice.Title
			if u.Notice.Description != nil && strings.TrimSpace(*u.Notice.Description) != "" {
				msg += ": " + strings.TrimSpace(*u.Notice.Description)
			}
			code := protocol.CodeInternalError
			errCode := protocol.ErrInternal
			if protocol.IsQuotaExhaustedMessage(msg) {
				code = protocol.CodeRateLimited
				errCode = protocol.ErrQuotaExhausted
			}
			out = append(out, queuedEmit{
				typ:    protocol.EventSessionError,
				turnID: turnID,
				payload: protocol.SessionErrorPayload{
					Recoverable: true,
					Error: *protocol.NewRPCError(
						code,
						errCode,
						msg,
						nil,
					),
				},
			})
		}

	case u.UsageUpdate != nil:
		s.recordReportedCostLocked(u.UsageUpdate.Cost)
		if u.UsageUpdate.Used > 0 || (u.UsageUpdate.Used == 0 && u.UsageUpdate.Size > 0) {
			if u.UsageUpdate.Used != s.lastContextUsed {
				s.lastContextUsed = u.UsageUpdate.Used
				s.hasTurnContextUpdate = true
			}
		}
		if u.UsageUpdate.Size > 0 && u.UsageUpdate.Size != s.lastContextSize {
			s.lastContextSize = u.UsageUpdate.Size
			s.hasTurnContextUpdate = true
		}

	case u.CompactionUpdate != nil,
		u.CompactionSummaryChunk != nil,
		u.PromptSuggestionsUpdate != nil,
		u.SessionMessage != nil,
		u.SessionMessageChunk != nil:
		// Recognized ACP v1 notifications requiring no canonical timeline event.
	}
	if touchedUnsolicited && s.activeTurn == nil {
		s.resetUnsolicitedSettleTimerLocked()
	}
	s.mu.Unlock()

	if modelsChanged && onModelsChanged != nil {
		onModelsChanged(updatedModels)
	}
	for _, ev := range out {
		s.emit(ctx, ev.typ, ev.turnID, ev.payload)
	}
	return nil
}

func (s *sessionHandle) flushActiveThoughtLocked(ts *turnState) []queuedEmit {
	if ts == nil || ts.activeThoughtID == "" {
		return nil
	}
	id := ts.activeThoughtID
	dur := max(int64(0), time.Since(ts.thoughtStartedAt).Milliseconds())
	ts.activeThoughtID = ""
	ts.thoughtStartedAt = time.Time{}
	return []queuedEmit{{
		typ:    protocol.EventThoughtDelta,
		turnID: ts.turnID,
		payload: protocol.ThoughtDeltaPayload{
			ThoughtID:  id,
			DurationMs: dur,
			Completed:  true,
		},
	}}
}

func (s *sessionHandle) appendAgentMessageChunkLocked(ts *turnState, turnID, text string) []queuedEmit {
	if ts == nil || text == "" {
		return nil
	}
	for ts == s.activeTurn && ts.activeMsgID == "" && len(s.reconciledMsgs) > 0 && text != "" {
		cand := ts.reconcileSkipBuf.String() + text
		target := s.reconciledMsgs[0]
		if cand == target {
			ts.reconcileSkipBuf.Reset()
			s.reconciledMsgs = s.reconciledMsgs[1:]
			return nil
		}
		if strings.HasPrefix(target, cand) {
			ts.reconcileSkipBuf.Reset()
			ts.reconcileSkipBuf.WriteString(cand)
			return nil
		}
		if strings.HasPrefix(cand, target) {
			ts.reconcileSkipBuf.Reset()
			s.reconciledMsgs = s.reconciledMsgs[1:]
			text = cand[len(target):]
			continue
		}
		ts.reconcileSkipBuf.Reset()
		s.reconciledMsgs = nil
		text = cand
		break
	}
	if text == "" {
		return nil
	}
	if ts.activeMsgID == "" {
		ts.msgSeq++
		ts.activeMsgID = fmt.Sprintf("%s-msg-%d", ts.turnID, ts.msgSeq)
		ts.activeMsg.Reset()
		ts.activeMsgEmitted = false
	}
	ts.activeMsg.WriteString(text)
	if !ts.activeMsgEmitted {
		if !adapter.IsDegenerateToolFiller(ts.activeMsg.String()) {
			ts.activeMsgEmitted = true
			return []queuedEmit{{
				typ:    protocol.EventMessageDelta,
				turnID: turnID,
				payload: protocol.MessageDeltaPayload{
					MessageID: ts.activeMsgID,
					Role:      protocol.RoleAssistant,
					Delta:     ts.activeMsg.String(),
				},
			}}
		}
		return nil
	}
	return []queuedEmit{{
		typ:    protocol.EventMessageDelta,
		turnID: turnID,
		payload: protocol.MessageDeltaPayload{
			MessageID: ts.activeMsgID,
			Role:      protocol.RoleAssistant,
			Delta:     text,
		},
	}}
}

func (s *sessionHandle) flushActiveMessageLocked(ts *turnState, beforeToolOrThought bool) []queuedEmit {
	if ts == nil {
		return nil
	}
	var promoted []queuedEmit
	if ts.reconcileSkipBuf.Len() > 0 {
		buffered := ts.reconcileSkipBuf.String()
		ts.reconcileSkipBuf.Reset()
		s.reconciledMsgs = nil
		promoted = s.appendAgentMessageChunkLocked(ts, ts.turnID, buffered)
	}
	if ts.activeMsgID == "" {
		return promoted
	}
	id := ts.activeMsgID
	content := ts.activeMsg.String()
	wasEmitted := ts.activeMsgEmitted
	ts.activeMsgID = ""
	ts.activeMsg.Reset()
	ts.activeMsgEmitted = false
	if content != "" {
		ts.seenRawMsgs = append(ts.seenRawMsgs, content)
	}
	if !wasEmitted {
		if strings.TrimSpace(content) == "" || (beforeToolOrThought && adapter.IsDegenerateToolFiller(content)) {
			return promoted
		}
	}
	return append(promoted, queuedEmit{
		typ:    protocol.EventMessageCompleted,
		turnID: ts.turnID,
		payload: protocol.MessageCompletedPayload{
			MessageID: id,
			Role:      protocol.RoleAssistant,
			Content:   content,
		},
	})
}

func (s *sessionHandle) ensureTrackedToolLocked(toolID string) *trackedToolCall {
	if existing, ok := s.tools[toolID]; ok {
		return existing
	}
	tc := &trackedToolCall{
		id:     toolID,
		status: acp.ToolCallStatusInProgress,
	}
	s.tools[toolID] = tc
	return tc
}

// RequestPermission enforces Skein's AccessMode policy and routes interactive prompts
// through ApprovalGate while guaranteeing immediate `cancelled` resolution on CancelTurn.
func (b *acpClientBridge) RequestPermission(
	ctx context.Context,
	params acp.RequestPermissionRequest,
) (acp.RequestPermissionResponse, error) {
	s := b.session
	toolCallID := string(params.ToolCall.ToolCallId)

	title, _ := params.ToolCall.Title.Value()
	title = normalizeACPTitle(title)
	kind, hasKind := params.ToolCall.Kind.Value()
	rawInput, hasRawInput := params.ToolCall.RawInput.Value()
	locs, hasLocs := params.ToolCall.Locations.Value()
	contentSlice, _ := params.ToolCall.Content.Value()

	diffs, _, _, _ := inspectToolCallContents(contentSlice)

	s.mu.Lock()
	if s.closed || (s.activeTurn != nil && s.activeTurn.cancelRequested) {
		s.mu.Unlock()
		return acp.RequestPermissionResponse{
			Outcome: acp.NewRequestPermissionOutcomeCancelled(),
		}, nil
	}

	if cached, ok := s.tools[toolCallID]; ok {
		if !hasKind || kind == "" {
			kind = cached.acpKind
		}
		if title == "" {
			title = nonEmpty(cached.title, cached.name)
		}
		if !hasRawInput || len(rawInput) == 0 {
			rawInput = cached.rawInput
		}
		if !hasLocs || len(locs) == 0 {
			locs = cached.locations
		}
	}

	accessMode := s.accessMode
	cwd := s.cwd
	sessionID := s.cfg.SessionID
	turnID := ""
	if s.activeTurn != nil {
		turnID = s.activeTurn.turnID
	}

	cmdStr, cmdCwd, rawPaths, reason := inspectRawToolInput(rawInput)
	allPaths := collectApprovalPaths(locs, diffs, rawPaths)

	switch accessMode {
	case protocol.AccessFullAuto:
		s.mu.Unlock()
		return acp.RequestPermissionResponse{
			Outcome: selectPermissionOutcome(params.Options, protocol.DecisionApproveOnce),
		}, nil

	case protocol.AccessPlan:
		s.mu.Unlock()
		if kind == acp.ToolKindRead || kind == acp.ToolKindSearch || kind == acp.ToolKindThink {
			return acp.RequestPermissionResponse{
				Outcome: selectPermissionOutcome(params.Options, protocol.DecisionApproveOnce),
			}, nil
		}
		return acp.RequestPermissionResponse{
			Outcome: selectPermissionOutcome(params.Options, protocol.DecisionDeny),
		}, nil

	case protocol.AccessAutoEdit:
		if kind == acp.ToolKindEdit || kind == acp.ToolKindDelete || kind == acp.ToolKindMove {
			candidateReq := protocol.ApprovalRequest{
				Kind:      protocol.ApprovalFileEdit,
				Command:   cmdStr,
				Cwd:       nonEmpty(cmdCwd, cwd),
				FilePath:  firstOrEmpty(allPaths),
				FilePaths: append([]string(nil), allPaths...),
			}
			allInside := len(allPaths) > 0 && protocol.ClassifyApprovalBoundary(candidateReq, cwd) == protocol.BoundaryWorkspaceWrite
			for _, p := range allPaths {
				if !isWithinWorktree(cwd, p) {
					allInside = false
					break
				}
			}
			if allInside {
				s.mu.Unlock()
				return acp.RequestPermissionResponse{
					Outcome: selectPermissionOutcome(params.Options, protocol.DecisionApproveOnce),
				}, nil
			}
		}
	}

	approvalID := fmt.Sprintf("acp-perm-%d", s.approvalSeq.Add(1))
	permCtx, permCancel := context.WithCancel(ctx)
	s.pendingPerms[approvalID] = permCancel
	s.mu.Unlock()

	defer func() {
		permCancel()
		s.mu.Lock()
		delete(s.pendingPerms, approvalID)
		s.mu.Unlock()
	}()

	approvalKind := mapApprovalKind(kind, title)
	if approvalKind == protocol.ApprovalCommand && cmdStr == "" {
		cmdStr = title
	}
	approvalReq := protocol.ApprovalRequest{
		ApprovalID: approvalID,
		SessionID:  sessionID,
		TurnID:     turnID,
		ToolCallID: toolCallID,
		Kind:       approvalKind,
		Command:    cmdStr,
		Cwd:        nonEmpty(cmdCwd, cwd),
		FilePath:   firstOrEmpty(allPaths),
		FilePaths:  append([]string(nil), allPaths...),
		Patch:      firstDiffPatch(cwd, diffs),
		ReasonCode: nonEmpty(reason, title),
		Options:    mapApprovalOptions(params.Options),
		CreatedAt:  time.Now().UTC(),
	}

	s.emit(permCtx, protocol.EventApprovalRequested, turnID, approvalReq)

	if s.cfg.Approvals == nil {
		s.emit(context.Background(), protocol.EventApprovalResolved, turnID, protocol.ApprovalResolution{
			ApprovalID: approvalID,
			SessionID:  sessionID,
			Decision:   protocol.DecisionDeny,
			Note:       "no approval gate configured",
			ResolvedAt: time.Now().UTC(),
		})
		return acp.RequestPermissionResponse{
			Outcome: selectPermissionOutcome(params.Options, protocol.DecisionDeny),
		}, nil
	}

	res, err := s.cfg.Approvals.RequestApproval(permCtx, approvalReq)

	s.mu.Lock()
	turnCancelled := s.closed || (s.activeTurn != nil && s.activeTurn.cancelRequested)
	s.mu.Unlock()

	if permCtx.Err() != nil || turnCancelled || errors.Is(err, context.Canceled) {
		s.emit(context.Background(), protocol.EventApprovalResolved, turnID, protocol.ApprovalResolution{
			ApprovalID: approvalID,
			SessionID:  sessionID,
			Decision:   protocol.DecisionDeny,
			Note:       "cancelled",
			ResolvedAt: time.Now().UTC(),
		})
		return acp.RequestPermissionResponse{
			Outcome: acp.NewRequestPermissionOutcomeCancelled(),
		}, nil
	}

	if err != nil {
		s.emit(context.Background(), protocol.EventApprovalResolved, turnID, protocol.ApprovalResolution{
			ApprovalID: approvalID,
			SessionID:  sessionID,
			Decision:   protocol.DecisionDeny,
			Note:       err.Error(),
			ResolvedAt: time.Now().UTC(),
		})
		return acp.RequestPermissionResponse{
			Outcome: selectPermissionOutcome(params.Options, protocol.DecisionDeny),
		}, nil
	}

	if res.ApprovalID == "" {
		res.ApprovalID = approvalID
	}
	if res.SessionID == "" {
		res.SessionID = sessionID
	}
	if res.ResolvedAt.IsZero() {
		res.ResolvedAt = time.Now().UTC()
	}
	s.emit(context.Background(), protocol.EventApprovalResolved, turnID, res)

	return acp.RequestPermissionResponse{
		Outcome: selectPermissionOutcome(params.Options, res.Decision),
	}, nil
}

func selectPermissionOutcome(options []acp.PermissionOption, d protocol.ApprovalDecision) acp.RequestPermissionOutcome {
	findKind := func(targets ...acp.PermissionOptionKind) (acp.PermissionOptionId, bool) {
		for _, target := range targets {
			for _, opt := range options {
				if opt.Kind == target {
					return opt.OptionId, true
				}
			}
		}
		return "", false
	}
	switch d {
	case protocol.DecisionApproveOnce:
		if id, ok := findKind(acp.PermissionOptionKindAllowOnce, acp.PermissionOptionKindAllowAlways); ok {
			return acp.NewRequestPermissionOutcomeSelected(id)
		}
	case protocol.DecisionApproveSession:
		if id, ok := findKind(acp.PermissionOptionKindAllowAlways, acp.PermissionOptionKindAllowOnce); ok {
			return acp.NewRequestPermissionOutcomeSelected(id)
		}
	case protocol.DecisionDeny:
		if id, ok := findKind(acp.PermissionOptionKindRejectOnce, acp.PermissionOptionKindRejectAlways); ok {
			return acp.NewRequestPermissionOutcomeSelected(id)
		}
	}
	return acp.NewRequestPermissionOutcomeCancelled()
}

// Remaining acp.Client methods: Fs and Terminal are advertised false in Initialize,
// so any unsolicited call receives JSON-RPC MethodNotFound (-32601).

func (b *acpClientBridge) ReadTextFile(context.Context, acp.ReadTextFileRequest) (acp.ReadTextFileResponse, error) {
	return acp.ReadTextFileResponse{}, acp.NewMethodNotFound(acp.ClientMethodFsReadTextFile)
}

func (b *acpClientBridge) WriteTextFile(context.Context, acp.WriteTextFileRequest) (acp.WriteTextFileResponse, error) {
	return acp.WriteTextFileResponse{}, acp.NewMethodNotFound(acp.ClientMethodFsWriteTextFile)
}

func (b *acpClientBridge) CreateTerminal(context.Context, acp.CreateTerminalRequest) (acp.CreateTerminalResponse, error) {
	return acp.CreateTerminalResponse{}, acp.NewMethodNotFound(acp.ClientMethodTerminalCreate)
}

func (b *acpClientBridge) KillTerminal(context.Context, acp.KillTerminalRequest) (acp.KillTerminalResponse, error) {
	return acp.KillTerminalResponse{}, acp.NewMethodNotFound(acp.ClientMethodTerminalKill)
}

func (b *acpClientBridge) TerminalOutput(context.Context, acp.TerminalOutputRequest) (acp.TerminalOutputResponse, error) {
	return acp.TerminalOutputResponse{}, acp.NewMethodNotFound(acp.ClientMethodTerminalOutput)
}

func (b *acpClientBridge) ReleaseTerminal(context.Context, acp.ReleaseTerminalRequest) (acp.ReleaseTerminalResponse, error) {
	return acp.ReleaseTerminalResponse{}, acp.NewMethodNotFound(acp.ClientMethodTerminalRelease)
}

func (b *acpClientBridge) WaitForTerminalExit(context.Context, acp.WaitForTerminalExitRequest) (acp.WaitForTerminalExitResponse, error) {
	return acp.WaitForTerminalExitResponse{}, acp.NewMethodNotFound(acp.ClientMethodTerminalWaitForExit)
}

func (b *acpClientBridge) CreateElicitation(ctx context.Context, req acp.CreateElicitationRequest) (acp.CreateElicitationResponse, error) {
	s := b.session
	if s.cfg.Approvals == nil {
		return acp.CreateElicitationResponse{
			Decline: &acp.CreateElicitationDecline{Action: "decline"},
		}, nil
	}

	s.mu.Lock()
	var turnID string
	if s.activeTurn != nil {
		turnID = s.activeTurn.turnID
	}
	sessionID := s.cfg.SessionID
	s.mu.Unlock()

	approvalID := fmt.Sprintf("acp-elicit-%s-%d", sessionID, s.approvalSeq.Add(1))

	var (
		parsedForm  *protocol.ParsedElicitationForm
		approvalReq protocol.ApprovalRequest
		isURL       bool
	)

	switch {
	case req.Form != nil:
		schemaRaw, err := json.Marshal(req.Form.RequestedSchema)
		if err != nil {
			return acp.CreateElicitationResponse{
				Decline: &acp.CreateElicitationDecline{Action: "decline"},
			}, nil
		}
		parsed, err := protocol.ParseElicitationForm(req.Form.Message, schemaRaw, true)
		if err != nil || len(parsed.Questions) == 0 {
			return acp.CreateElicitationResponse{
				Decline: &acp.CreateElicitationDecline{Action: "decline"},
			}, nil
		}
		parsedForm = parsed
		toolCallID := ""
		if req.Form.Session != nil && req.Form.Session.ToolCallId != nil {
			toolCallID = string(*req.Form.Session.ToolCallId)
		}
		title := ""
		if req.Form.RequestedSchema.Title != nil {
			title = strings.TrimSpace(*req.Form.RequestedSchema.Title)
		}
		approvalReq = protocol.ApprovalRequest{
			ApprovalID: approvalID,
			SessionID:  sessionID,
			TurnID:     turnID,
			ToolCallID: toolCallID,
			Kind:       protocol.ApprovalQuestion,
			Boundary:   protocol.BoundaryQuestion,
			Title:      title,
			Message:    strings.TrimSpace(req.Form.Message),
			Questions:  parsed.Questions,
			Options:    []protocol.ApprovalDecision{protocol.DecisionAnswer, protocol.DecisionDeny},
			CreatedAt:  time.Now().UTC(),
		}

	case req.Url != nil:
		isURL = true
		toolCallID := ""
		if req.Url.Session != nil && req.Url.Session.ToolCallId != nil {
			toolCallID = string(*req.Url.Session.ToolCallId)
		}
		promptText := strings.TrimSpace(req.Url.Message)
		if u := strings.TrimSpace(req.Url.Url); u != "" {
			if promptText != "" {
				promptText += "\n" + u
			} else {
				promptText = u
			}
		}
		approvalReq = protocol.ApprovalRequest{
			ApprovalID: approvalID,
			SessionID:  sessionID,
			TurnID:     turnID,
			ToolCallID: toolCallID,
			Kind:       protocol.ApprovalQuestion,
			Boundary:   protocol.BoundaryQuestion,
			Title:      "External Link",
			Message:    promptText,
			Questions: []protocol.QuestionPrompt{
				{
					ID:       "url",
					Question: promptText,
					Options: []protocol.QuestionOption{
						{ID: "accept", Label: "Continue"},
						{ID: "decline", Label: "Decline"},
					},
				},
			},
			Options:   []protocol.ApprovalDecision{protocol.DecisionAnswer, protocol.DecisionDeny},
			CreatedAt: time.Now().UTC(),
		}

	default:
		return acp.CreateElicitationResponse{
			Decline: &acp.CreateElicitationDecline{Action: "decline"},
		}, nil
	}

	reqCtx, reqCancel := context.WithCancel(ctx)
	s.mu.Lock()
	if s.closed || s.activeTurn == nil || s.activeTurn.cancelRequested {
		s.mu.Unlock()
		reqCancel()
		return acp.CreateElicitationResponse{
			Cancel: &acp.CreateElicitationCancel{Action: "cancel"},
		}, nil
	}
	s.pendingPerms[approvalID] = reqCancel
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		delete(s.pendingPerms, approvalID)
		s.mu.Unlock()
		reqCancel()
	}()

	s.emit(reqCtx, protocol.EventApprovalRequested, turnID, approvalReq)

	res, err := s.cfg.Approvals.RequestApproval(reqCtx, approvalReq)
	if reqCtx.Err() != nil || err != nil || res.Decision == protocol.DecisionDeny {
		note := res.Note
		if note == "" {
			if reqCtx.Err() != nil || errors.Is(err, context.Canceled) {
				note = "cancelled"
			} else if err != nil {
				note = err.Error()
			}
		}
		s.emit(context.Background(), protocol.EventApprovalResolved, turnID, protocol.ApprovalResolution{
			ApprovalID: approvalID,
			SessionID:  sessionID,
			Decision:   protocol.DecisionDeny,
			Note:       note,
			ResolvedAt: time.Now().UTC(),
		})
		return acp.CreateElicitationResponse{
			Cancel: &acp.CreateElicitationCancel{Action: "cancel"},
		}, nil
	}

	if res.ApprovalID == "" {
		res.ApprovalID = approvalID
	}
	if res.SessionID == "" {
		res.SessionID = sessionID
	}
	if res.ResolvedAt.IsZero() {
		res.ResolvedAt = time.Now().UTC()
	}
	s.emit(context.Background(), protocol.EventApprovalResolved, turnID, res)

	if isURL {
		for _, a := range res.Answers {
			for _, oid := range a.OptionIDs {
				if oid == "decline" {
					return acp.CreateElicitationResponse{
						Decline: &acp.CreateElicitationDecline{Action: "decline"},
					}, nil
				}
			}
		}
		return acp.CreateElicitationResponse{
			Accept: &acp.CreateElicitationAccept{Action: "accept"},
		}, nil
	}

	rawContent, buildErr := parsedForm.BuildContent(res.Answers)
	if buildErr != nil {
		return acp.CreateElicitationResponse{
			Cancel: &acp.CreateElicitationCancel{Action: "cancel"},
		}, nil
	}
	return acp.CreateElicitationResponse{
		Accept: &acp.CreateElicitationAccept{
			Action:  "accept",
			Content: toACPElicitationContent(rawContent),
		},
	}, nil
}

func toACPElicitationContent(raw map[string]any) map[string]acp.ElicitationContentValue {
	if len(raw) == 0 {
		return nil
	}
	out := make(map[string]acp.ElicitationContentValue, len(raw))
	for k, v := range raw {
		switch x := v.(type) {
		case string:
			out[k] = acp.NewElicitationContentValueString(x)
		case bool:
			out[k] = acp.NewElicitationContentValueBoolean(x)
		case int64:
			out[k] = acp.NewElicitationContentValueInteger(x)
		case int:
			out[k] = acp.NewElicitationContentValueInteger(int64(x))
		case float64:
			out[k] = acp.NewElicitationContentValueNumber(x)
		case []string:
			out[k] = acp.NewElicitationContentValueStringArray(x...)
		}
	}
	return out
}

func (b *acpClientBridge) CompleteElicitation(context.Context, acp.CompleteElicitationNotification) error {
	return nil
}

func (b *acpClientBridge) UnstableAuthStatusUpdate(context.Context, acp.UnstableAuthStatusUpdateNotification) error {
	return nil
}

// --- Pure mapping helpers ---

func mapToolCallKind(k acp.ToolKind, name string) string {
	switch k {
	case acp.ToolKindRead:
		return "read"
	case acp.ToolKindEdit, acp.ToolKindDelete, acp.ToolKindMove:
		return "edit"
	case acp.ToolKindExecute:
		return "execute"
	case acp.ToolKindSearch, acp.ToolKindFetch:
		return "search"
	default:
		lower := strings.ToLower(strings.TrimSpace(name))
		if strings.HasPrefix(lower, "mcp") {
			return "mcp"
		}
		return "other"
	}
}

func mapWorkLogKind(k acp.ToolKind, name string) string {
	if adapter.IsCollabTool(name, string(k)) {
		if adapter.IsCollabFollowUpOrMetaTool(name) {
			return "tool"
		}
		return "subagent"
	}
	switch k {
	case acp.ToolKindRead:
		return "read"
	case acp.ToolKindEdit, acp.ToolKindDelete, acp.ToolKindMove:
		return "edit"
	case acp.ToolKindSearch, acp.ToolKindFetch:
		return "search"
	case acp.ToolKindExecute:
		return "command"
	default:
		base := strings.ToLower(strings.TrimSpace(name))
		if idx := strings.LastIndexAny(base, ":/\\"); idx >= 0 && idx+1 < len(base) {
			base = base[idx+1:]
		}
		switch base {
		case "bash", "shell", "sh", "zsh", "pwsh", "powershell", "cmd",
			"exec", "execute", "run_command", "run_shell_command", "terminal", "run_tests":
			return "command"
		default:
			return "tool"
		}
	}
}

func mapToolCallStatus(st acp.ToolCallStatus, isStart bool) string {
	switch st {
	case acp.ToolCallStatusPending:
		return "pending"
	case acp.ToolCallStatusCompleted:
		return "done"
	case acp.ToolCallStatusFailed:
		return "failed"
	case acp.ToolCallStatusInProgress:
		return "running"
	default:
		if isStart && st == "" {
			return "running"
		}
		return "running"
	}
}

func mapWorkLogStatus(st acp.ToolCallStatus) string {
	switch st {
	case acp.ToolCallStatusCompleted:
		return "done"
	case acp.ToolCallStatusFailed:
		return "failed"
	default:
		return "running"
	}
}

type locationDedupeKey struct {
	pathKey   string
	startLine int
}

func normalizeACPLocations(locs []acp.ToolCallLocation) []acp.ToolCallLocation {
	if len(locs) == 0 {
		return nil
	}
	seen := make(map[locationDedupeKey]struct{}, len(locs))
	out := make([]acp.ToolCallLocation, 0, len(locs))
	for _, loc := range locs {
		norm := normalizeACPPath(loc.Path)
		if norm == "" {
			continue
		}
		startLine := 0
		if loc.Line != nil && *loc.Line > 0 {
			startLine = int(*loc.Line)
		}
		key := locationDedupeKey{
			pathKey:   canonicalACPPathKey(norm),
			startLine: startLine,
		}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		cp := loc
		cp.Path = norm
		out = append(out, cp)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func mapACPLocations(locs []acp.ToolCallLocation) []protocol.FileLocation {
	if len(locs) == 0 {
		return nil
	}
	seen := make(map[locationDedupeKey]struct{}, len(locs))
	out := make([]protocol.FileLocation, 0, len(locs))
	for _, loc := range locs {
		norm := normalizeACPPath(loc.Path)
		if norm == "" {
			continue
		}
		startLine := 0
		if loc.Line != nil && *loc.Line > 0 {
			startLine = int(*loc.Line)
		}
		key := locationDedupeKey{
			pathKey:   canonicalACPPathKey(norm),
			startLine: startLine,
		}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, protocol.FileLocation{
			Path:      norm,
			StartLine: startLine,
		})
	}
	return out
}

func normalizeACPTitle(title string) string {
	if title == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(title))
	for i := 0; i < len(title); {
		atBoundary := i == 0 || isACPTitlePathBoundary(title[i-1])
		if atBoundary {
			if len(title)-i >= 7 && strings.EqualFold(title[i:i+7], "file://") {
				end := i + 7
				for end < len(title) && !isACPTitleURITerminator(title[end]) {
					end++
				}
				rawURI := title[i:end]
				if norm := normalizeACPPath(rawURI); norm != "" {
					b.WriteString(norm)
				} else {
					b.WriteString(rawURI)
				}
				i = end
				continue
			}
			if hasLeadingSlashWindowsDrive(title[i:]) {
				i++
				continue
			}
		}
		b.WriteByte(title[i])
		i++
	}
	return b.String()
}

func isACPTitlePathBoundary(ch byte) bool {
	switch ch {
	case ' ', '\t', '\n', '\r', '"', '\'', '`', '(', '[', '{', ',', ';':
		return true
	default:
		return false
	}
}

func isACPTitleURITerminator(ch byte) bool {
	switch ch {
	case ' ', '\t', '\n', '\r', '"', '\'', '`', ')', ']', '}', ',', ';':
		return true
	default:
		return false
	}
}

func inspectToolCallContents(contents []acp.ToolCallContent) (diffs []acp.ToolCallContentDiff, text string, additions, deletions int) {
	var tb strings.Builder
	for _, c := range contents {
		if c.Content != nil && c.Content.Content.Text != nil {
			tb.WriteString(c.Content.Content.Text.Text)
		}
		if c.Diff != nil {
			d := *c.Diff
			d.Path = normalizeACPPath(d.Path)
			diffs = append(diffs, d)
			_, add, del, _ := buildUnifiedFilePatch(d.Path, d.OldText, d.NewText)
			additions += add
			deletions += del
		}
	}
	return diffs, tb.String(), additions, deletions
}

func formatRawOutputText(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var obj map[string]any
	if json.Unmarshal(raw, &obj) == nil {
		for _, k := range []string{"output", "stdout", "text", "result"} {
			if v, ok := obj[k].(string); ok && v != "" {
				return v
			}
		}
	}
	return string(raw)
}

func inspectRawToolInput(raw json.RawMessage) (command, cwd string, paths []string, reason string) {
	if len(raw) == 0 || string(raw) == "null" {
		return "", "", nil, ""
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return "", "", nil, ""
	}
	for _, k := range []string{"command", "cmd"} {
		if v, ok := obj[k].(string); ok && v != "" {
			command = v
			break
		}
	}
	if command == "" {
		if arr, ok := obj["command"].([]any); ok && len(arr) > 0 {
			parts := make([]string, 0, len(arr))
			for _, item := range arr {
				if s, ok := item.(string); ok {
					parts = append(parts, s)
				}
			}
			command = strings.Join(parts, " ")
		}
	}
	for _, k := range []string{"cwd", "workdir", "workingDirectory"} {
		if v, ok := obj[k].(string); ok {
			if norm := normalizeACPPath(v); norm != "" {
				cwd = norm
				break
			}
		}
	}
	for _, k := range []string{"reason", "description"} {
		if v, ok := obj[k].(string); ok && v != "" {
			reason = v
			break
		}
	}
	seenPaths := make(map[string]struct{})
	addPath := func(raw string) {
		p := normalizeACPPath(raw)
		if p == "" {
			return
		}
		key := canonicalACPPathKey(p)
		if _, dup := seenPaths[key]; dup {
			return
		}
		seenPaths[key] = struct{}{}
		paths = append(paths, p)
	}
	for _, k := range []string{
		"path", "file_path", "filePath", "file",
		"old_path", "new_path", "oldPath", "newPath",
		"from", "to", "source", "destination", "target",
	} {
		if v, ok := obj[k].(string); ok {
			addPath(v)
		}
	}
	for _, k := range []string{"paths", "files", "file_paths", "filePaths"} {
		if arr, ok := obj[k].([]any); ok {
			for _, item := range arr {
				if s, ok := item.(string); ok {
					addPath(s)
				}
			}
		}
	}
	return command, cwd, paths, reason
}

func extractRawInputPaths(raw json.RawMessage) []string {
	_, _, paths, _ := inspectRawToolInput(raw)
	return paths
}

func collectApprovalPaths(locs []acp.ToolCallLocation, diffs []acp.ToolCallContentDiff, extra []string) []string {
	seen := make(map[string]struct{})
	var out []string
	add := func(raw string) {
		p := normalizeACPPath(raw)
		if p == "" {
			return
		}
		key := canonicalACPPathKey(p)
		if _, ok := seen[key]; !ok {
			seen[key] = struct{}{}
			out = append(out, p)
		}
	}
	for _, l := range locs {
		add(l.Path)
	}
	for _, d := range diffs {
		add(d.Path)
	}
	for _, p := range extra {
		add(p)
	}
	return out
}

func firstDiffPatch(worktreePath string, diffs []acp.ToolCallContentDiff) string {
	if len(diffs) == 0 {
		return ""
	}
	dt := newDiffTracker(worktreePath)
	if payload, ok := dt.record("", diffs); ok {
		return payload.Patch
	}
	return ""
}

func mapApprovalKind(k acp.ToolKind, title string) protocol.ApprovalKind {
	switch k {
	case acp.ToolKindEdit, acp.ToolKindDelete, acp.ToolKindMove:
		return protocol.ApprovalFileEdit
	case acp.ToolKindFetch:
		return protocol.ApprovalNetwork
	case acp.ToolKindExecute:
		return protocol.ApprovalCommand
	default:
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(title)), "mcp") {
			return protocol.ApprovalExternalMCP
		}
		return protocol.ApprovalCommand
	}
}

func mapApprovalOptions(opts []acp.PermissionOption) []protocol.ApprovalDecision {
	var hasOnce, hasAlways, hasReject bool
	for _, opt := range opts {
		switch opt.Kind {
		case acp.PermissionOptionKindAllowOnce:
			hasOnce = true
		case acp.PermissionOptionKindAllowAlways:
			hasAlways = true
		case acp.PermissionOptionKindRejectOnce, acp.PermissionOptionKindRejectAlways:
			hasReject = true
		}
	}
	var out []protocol.ApprovalDecision
	if hasOnce {
		out = append(out, protocol.DecisionApproveOnce)
	}
	if hasAlways {
		out = append(out, protocol.DecisionApproveSession)
	}
	if hasReject {
		out = append(out, protocol.DecisionDeny)
	}
	if len(out) == 0 {
		return []protocol.ApprovalDecision{
			protocol.DecisionApproveOnce,
			protocol.DecisionDeny,
		}
	}
	return out
}

func mapPlanEntries(entries []acp.PlanEntry) []protocol.PlanStep {
	steps := make([]protocol.PlanStep, 0, len(entries))
	for i, e := range entries {
		status := "pending"
		switch e.Status {
		case acp.PlanEntryStatusPending:
			status = "pending"
		case acp.PlanEntryStatusInProgress:
			status = "in_progress"
		case acp.PlanEntryStatusCompleted:
			status = "done"
		}
		steps = append(steps, protocol.PlanStep{
			ID:     fmt.Sprintf("step-%d", i+1),
			Title:  e.Content,
			Status: status,
		})
	}
	return steps
}

func parseMarkdownPlanSteps(md string) []protocol.PlanStep {
	var steps []protocol.PlanStep
	for _, rawLine := range strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		status := "pending"
		title := line
		switch {
		case strings.HasPrefix(line, "- [x] "), strings.HasPrefix(line, "- [X] "):
			status = "done"
			title = strings.TrimSpace(line[6:])
		case strings.HasPrefix(line, "- [-] "), strings.HasPrefix(line, "- [~] "):
			status = "in_progress"
			title = strings.TrimSpace(line[6:])
		case strings.HasPrefix(line, "- [ ] "):
			status = "pending"
			title = strings.TrimSpace(line[6:])
		case strings.HasPrefix(line, "- "), strings.HasPrefix(line, "* "):
			title = strings.TrimSpace(line[2:])
		default:
			continue
		}
		if title != "" {
			steps = append(steps, protocol.PlanStep{
				ID:     fmt.Sprintf("step-%d", len(steps)+1),
				Title:  title,
				Status: status,
			})
		}
	}
	return steps
}

func cloneRawJSON(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	cp := make(json.RawMessage, len(raw))
	copy(cp, raw)
	return cp
}

func nonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func firstOrEmpty(vals []string) string {
	if len(vals) == 0 {
		return ""
	}
	return vals[0]
}
