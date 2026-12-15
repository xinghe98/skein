package peermcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/xinghe98/skein/internal/peercli"
	"github.com/xinghe98/skein/pkg/protocol"
)

// MCP tool names exposed by skein-peer.
const (
	ToolDelegate = "skein_delegate"
	ToolRoles    = "skein_roles"
	ToolPeers    = "skein_peers"

	maxDelegateConcurrency    = 6
	defaultDelegateTimeoutSec = 300
	minDelegateTimeoutSec     = 5
	maxDelegateTimeoutSec     = 600
	defaultSpawnTimeout       = 120 * time.Second

	defaultPeerTimeoutSec = 60
	minPeerTimeoutSec     = 1
	maxPeerTimeoutSec     = 600
)

// DelegateTaskResult is the per-subtask output item returned by `skein_delegate`.
type DelegateTaskResult struct {
	Index        int      `json:"index"`
	SessionID    string   `json:"session_id,omitempty"`
	Role         string   `json:"role,omitempty"`
	Harness      string   `json:"harness,omitempty"`
	Model        string   `json:"model,omitempty"`
	Status       string   `json:"status,omitempty"`
	TimedOut     bool     `json:"timed_out"`
	Reply        string   `json:"reply,omitempty"`
	ChangedFiles []string `json:"changed_files,omitempty"`
	DurationMs   int64    `json:"duration_ms,omitempty"`
	Error        string   `json:"error,omitempty"`
}

// DelegateResult is the aggregated JSON response payload returned by `skein_delegate`.
type DelegateResult struct {
	Results []DelegateTaskResult `json:"results"`
}

// RolesOutput is the structured JSON response payload returned by `skein_roles`.
type RolesOutput struct {
	Roles     []protocol.ResolvedModelRole `json:"roles"`
	Harnesses []protocol.HarnessInfo       `json:"harnesses,omitempty"`
}

type delegateTaskInput struct {
	Role      string `json:"role,omitempty"`
	Harness   string `json:"harness,omitempty"`
	Model     string `json:"model,omitempty"`
	Effort    string `json:"effort,omitempty"`
	Prompt    string `json:"prompt"`
	Title     string `json:"title,omitempty"`
	Worktree  bool   `json:"worktree,omitempty"`
	Ephemeral *bool  `json:"ephemeral,omitempty"`
}

type delegateArgs struct {
	Context        string              `json:"context,omitempty"`
	Tasks          []delegateTaskInput `json:"tasks,omitempty"`
	Role           string              `json:"role,omitempty"`
	Harness        string              `json:"harness,omitempty"`
	Model          string              `json:"model,omitempty"`
	Effort         string              `json:"effort,omitempty"`
	Prompt         string              `json:"prompt,omitempty"`
	Title          string              `json:"title,omitempty"`
	Worktree       bool                `json:"worktree,omitempty"`
	Ephemeral      *bool               `json:"ephemeral,omitempty"`
	Wait           *bool               `json:"wait,omitempty"`
	TimeoutSeconds *int                `json:"timeout_seconds,omitempty"`
}

type preparedDelegateTask struct {
	index     int
	role      string
	harness   protocol.HarnessKind
	model     string
	effort    string
	title     string
	prompt    string
	worktree  bool
	ephemeral *bool
}

type rolesArgs struct {
	IncludeHarnesses bool `json:"include_harnesses,omitempty"`
}

type peersArgs struct {
	Action         string `json:"action"`
	SessionID      string `json:"session_id,omitempty"`
	Message        string `json:"message,omitempty"`
	Wake           bool   `json:"wake,omitempty"`
	Steer          bool   `json:"steer,omitempty"`
	Full           bool   `json:"full,omitempty"`
	TimeoutSeconds *int   `json:"timeout_seconds,omitempty"`
	Until          string `json:"until,omitempty"`
	IncludeSelf    bool   `json:"include_self,omitempty"`
}

// --- Tool schema construction ---

func (s *Server) buildTools(ctx context.Context) []ToolDefinition {
	switch s.effectivePolicy() {
	case PolicyOff:
		return []ToolDefinition{}
	case PolicyAmbientRead:
		return []ToolDefinition{
			rolesToolDefinition(),
			peersToolDefinition(true),
		}
	default:
		roles := s.discoverDelegatableRoles(ctx)
		return []ToolDefinition{
			delegateToolDefinition(roles),
			rolesToolDefinition(),
			peersToolDefinition(false),
		}
	}
}

func (s *Server) discoverDelegatableRoles(ctx context.Context) []protocol.ResolvedModelRole {
	discCtx, cancel := context.WithTimeout(ctx, rolesDiscoveryTimeout)
	defer cancel()

	backend, err := s.dial(discCtx)
	if err != nil {
		s.logf("roles discovery skipped (dial failed): %v", err)
		return nil
	}
	defer func() { _ = backend.Close() }()

	res, err := backend.Roles(discCtx, protocol.PeerRolesParams{})
	if err != nil {
		s.logf("roles discovery skipped (peer.roles failed): %v", err)
		return nil
	}
	return filterDelegatableRoles(res.Roles)
}

func filterDelegatableRoles(roles []protocol.ResolvedModelRole) []protocol.ResolvedModelRole {
	if len(roles) == 0 {
		return nil
	}
	out := make([]protocol.ResolvedModelRole, 0, len(roles))
	for _, r := range roles {
		if !r.Configured || !r.Available {
			continue
		}
		if protocol.CanonicalRoleName(r.Name) == protocol.BuiltinRoleDefault {
			continue
		}
		cp := r
		cp.Name = protocol.CanonicalRoleName(r.Name)
		out = append(out, cp)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func formatDelegatableRoleLine(r protocol.ResolvedModelRole) string {
	name := protocol.CanonicalRoleName(r.Name)
	target := r.EffectiveTarget.Normalized()
	if target.Harness == "" {
		target = r.Target.Normalized()
	}

	var targetLabel strings.Builder
	if target.Harness != "" {
		targetLabel.WriteString(string(target.Harness))
		if target.Model != "" {
			targetLabel.WriteByte('/')
			targetLabel.WriteString(target.Model)
		}
		if target.Effort != "" {
			targetLabel.WriteString(" (")
			targetLabel.WriteString(target.Effort)
			targetLabel.WriteByte(')')
		}
	}

	when := strings.TrimSpace(r.When)
	switch {
	case targetLabel.Len() > 0 && when != "":
		return fmt.Sprintf("- %s [%s]: %s", name, targetLabel.String(), when)
	case targetLabel.Len() > 0:
		return fmt.Sprintf("- %s [%s]", name, targetLabel.String())
	case when != "":
		return fmt.Sprintf("- %s: %s", name, when)
	default:
		return fmt.Sprintf("- %s", name)
	}
}

func delegateToolDefinition(roles []protocol.ResolvedModelRole) ToolDefinition {
	var desc strings.Builder
	desc.WriteString("Delegate one task or fan out multiple independent subtasks in parallel to other Skein-configured harnesses/model roles to offload routine work, save flagship model cost, or get independent review/exploration. Child sessions start with zero prior context, so provide self-contained goals, relevant file paths, and acceptance criteria.")

	roleDesc := "Configured Skein model role slug (e.g. task, review, plan, or a custom role; specify either role or harness)."
	if len(roles) > 0 {
		lines := make([]string, 0, len(roles))
		slugs := make([]string, 0, len(roles))
		for _, r := range roles {
			lines = append(lines, formatDelegatableRoleLine(r))
			slugs = append(slugs, protocol.CanonicalRoleName(r.Name))
		}
		desc.WriteString("\n\nAvailable roles:\n")
		desc.WriteString(strings.Join(lines, "\n"))
		roleDesc = fmt.Sprintf(
			"Configured Skein model role slug. Available now: %s (any valid configured role slug is accepted; specify either role or harness).",
			strings.Join(slugs, ", "),
		)
	}

	taskItemProps := func() map[string]any {
		return map[string]any{
			"role": map[string]any{
				"type":        "string",
				"description": roleDesc,
			},
			"harness": map[string]any{
				"type":        "string",
				"enum":        []string{"codex", "omp", "opencode", "agy", "droid"},
				"description": "Direct target harness (alternative to role).",
			},
			"model": map[string]any{
				"type":        "string",
				"description": "Optional model identifier override.",
			},
			"effort": map[string]any{
				"type":        "string",
				"description": "Optional reasoning effort override (e.g. low, medium, high, xhigh).",
			},
			"prompt": map[string]any{
				"type":        "string",
				"description": "Complete, self-contained task instructions including goals, file paths, and acceptance criteria.",
			},
			"title": map[string]any{
				"type":        "string",
				"description": "Optional short title for the child session.",
			},
			"worktree": map[string]any{
				"type":        "boolean",
				"description": "Create an isolated Git worktree for this subtask.",
			},
			"ephemeral": map[string]any{
				"type":        "boolean",
				"description": "Override whether the child session is ephemeral.",
			},
		}
	}

	topProps := taskItemProps()
	topProps["context"] = map[string]any{
		"type":        "string",
		"description": "Optional shared background or contract prepended to every subtask prompt.",
	}
	topProps["tasks"] = map[string]any{
		"type":        "array",
		"description": "Batch of independent subtasks to run concurrently (up to 6 in parallel). When omitted, top-level fields are used as a single task.",
		"items": map[string]any{
			"type":       "object",
			"properties": taskItemProps(),
			"required":   []string{"prompt"},
		},
	}
	topProps["wait"] = map[string]any{
		"type":        "boolean",
		"default":     true,
		"description": "Wait for all spawned subtasks to finish and return their final replies (default true). Set false to return session IDs immediately.",
	}
	topProps["timeout_seconds"] = map[string]any{
		"type":        "integer",
		"default":     defaultDelegateTimeoutSec,
		"minimum":     minDelegateTimeoutSec,
		"maximum":     maxDelegateTimeoutSec,
		"description": "Wait timeout in seconds (default 300, clamped to 5..600).",
	}

	return ToolDefinition{
		Name:        ToolDelegate,
		Description: desc.String(),
		InputSchema: map[string]any{
			"type":       "object",
			"properties": topProps,
		},
	}
}

func rolesToolDefinition() ToolDefinition {
	return ToolDefinition{
		Name:        ToolRoles,
		Description: "List configured and available Skein model roles on this host (target harness, model, effort, access_mode, and when guidance). Optionally include the host harness and model catalog.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"include_harnesses": map[string]any{
					"type":        "boolean",
					"description": "When true, also return available host harnesses and their model catalogs.",
				},
			},
		},
	}
}

func peersToolDefinition(readOnly bool) ToolDefinition {
	actions := []string{"list", "read", "diff", "send", "ask", "wait"}
	desc := "Inspect and collaborate with sibling Skein sessions in the current workspace (list peers, read digests, inspect diffs, send messages, ask questions, or wait for state transitions)."
	actionDesc := "Peer operation to execute: list, read, diff, send, ask, or wait."
	sessionIDDesc := "Target sibling session ID (required for read, diff, send, ask, wait)."
	if readOnly {
		actions = []string{"list", "read", "diff"}
		desc = "Read-only inspection of sibling Skein sessions in the current workspace (list peers, read digests, or inspect diffs)."
		actionDesc = "Read-only peer operation to execute: list, read, or diff."
		sessionIDDesc = "Target sibling session ID (required for read and diff)."
	}

	props := map[string]any{
		"action": map[string]any{
			"type":        "string",
			"enum":        actions,
			"description": actionDesc,
		},
		"session_id": map[string]any{
			"type":        "string",
			"description": sessionIDDesc,
		},
		"full": map[string]any{
			"type":        "boolean",
			"description": "For action=read, request the full digest instead of delta.",
		},
		"include_self": map[string]any{
			"type":        "boolean",
			"description": "For action=list, include the caller's own session.",
		},
	}
	if !readOnly {
		props["message"] = map[string]any{
			"type":        "string",
			"description": "Message body (required for send and ask).",
		}
		props["wake"] = map[string]any{
			"type":        "boolean",
			"description": "For action=send, wake the target session if idle.",
		}
		props["steer"] = map[string]any{
			"type":        "boolean",
			"description": "For action=send, steer an active target turn when supported.",
		}
		props["timeout_seconds"] = map[string]any{
			"type":        "integer",
			"description": "For action=ask or wait, maximum wait duration in seconds (default 60, clamped to 1..600).",
		}
		props["until"] = map[string]any{
			"type":        "string",
			"enum":        []string{"idle", "reply", "waiting_approval", "turn_completed", "any"},
			"description": "For action=wait, target condition to wait for (default idle).",
		}
	}

	return ToolDefinition{
		Name:        ToolPeers,
		Description: desc,
		InputSchema: map[string]any{
			"type":       "object",
			"properties": props,
			"required":   []string{"action"},
		},
	}
}

// --- Tool execution dispatch ---

func (s *Server) callTool(ctx context.Context, name string, rawArgs json.RawMessage) CallToolResult {
	policy := s.effectivePolicy()
	if policy == PolicyOff {
		return toolErrorResult("Skein peer tools are disabled by policy (SKEIN_PEER_POLICY=off)")
	}

	switch name {
	case ToolDelegate:
		if policy != PolicyFull {
			return toolErrorResult(fmt.Sprintf("%s is disabled under policy %q", ToolDelegate, policy))
		}
		return s.callDelegate(ctx, rawArgs)
	case ToolRoles:
		return s.callRoles(ctx, rawArgs)
	case ToolPeers:
		return s.callPeers(ctx, rawArgs, policy == PolicyAmbientRead)
	default:
		return toolErrorResult(fmt.Sprintf("unknown tool %q", name))
	}
}

func (s *Server) callDelegate(ctx context.Context, rawArgs json.RawMessage) CallToolResult {
	var args delegateArgs
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolErrorResult(fmt.Sprintf("invalid %s arguments: %v", ToolDelegate, err))
	}

	tasks, err := prepareDelegateTasks(args)
	if err != nil {
		return toolErrorResult(err.Error())
	}

	waitForCompletion := true
	if args.Wait != nil {
		waitForCompletion = *args.Wait
	}
	timeoutSec := clampIntPtr(args.TimeoutSeconds, defaultDelegateTimeoutSec, minDelegateTimeoutSec, maxDelegateTimeoutSec)
	waitTimeout := time.Duration(timeoutSec) * time.Second
	spawnTimeout := defaultSpawnTimeout
	if waitTimeout < spawnTimeout {
		spawnTimeout = waitTimeout
	}

	results := make([]DelegateTaskResult, len(tasks))
	sem := make(chan struct{}, maxDelegateConcurrency)
	var wg sync.WaitGroup

	for _, task := range tasks {
		wg.Add(1)
		go func(t preparedDelegateTask) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				results[t.index] = failedDelegateResult(t, ctx.Err())
				return
			}
			results[t.index] = s.executeDelegateTask(ctx, t, waitForCompletion, spawnTimeout, waitTimeout)
		}(task)
	}
	wg.Wait()

	failedCount := 0
	for _, r := range results {
		if r.Error != "" {
			failedCount++
		}
	}

	return toolJSONResult(DelegateResult{Results: results}, failedCount == len(results))
}

func (s *Server) executeDelegateTask(
	ctx context.Context,
	task preparedDelegateTask,
	waitForCompletion bool,
	spawnTimeout time.Duration,
	waitTimeout time.Duration,
) DelegateTaskResult {
	backend, err := s.dial(ctx)
	if err != nil {
		return failedDelegateResult(task, err)
	}
	defer func() { _ = backend.Close() }()

	spawnRes, err := backend.Spawn(ctx, protocol.PeerSpawnParams{
		Role:            task.role,
		Harness:         task.harness,
		Model:           task.model,
		ReasoningEffort: task.effort,
		Title:           task.title,
		Prompt:          task.prompt,
		CreateWorktree:  task.worktree,
		Ephemeral:       task.ephemeral,
	}, spawnTimeout)
	if err != nil {
		return failedDelegateResult(task, err)
	}

	res := DelegateTaskResult{
		Index:     task.index,
		SessionID: spawnRes.Session.ID,
		Role:      firstNonEmpty(spawnRes.Session.Role, task.role),
		Harness:   firstNonEmpty(string(spawnRes.Session.Harness), string(task.harness)),
		Model:     firstNonEmpty(spawnRes.Session.Model, task.model),
		Status:    resolveSpawnStatus(spawnRes),
		TimedOut:  false,
	}

	if !waitForCompletion {
		return res
	}

	waitRes, err := backend.Wait(ctx, protocol.PeerWaitParams{
		TargetSessionID: spawnRes.Session.ID,
		Until:           "idle",
		TimeoutMS:       int(waitTimeout.Milliseconds()),
	})
	if err != nil {
		res.Status = "error"
		res.Error = formatToolError(err)
		return res
	}

	res.TimedOut = waitRes.TimedOut
	res.Reply = extractWaitReply(waitRes)
	res.ChangedFiles = waitRes.ChangedFiles
	res.DurationMs = waitRes.DurationMs
	res.Status = resolveWaitStatus(spawnRes.Session.Status, waitRes)
	return res
}

func prepareDelegateTasks(args delegateArgs) ([]preparedDelegateTask, error) {
	rawTasks := args.Tasks
	if len(rawTasks) == 0 {
		hasFlat := strings.TrimSpace(args.Prompt) != "" ||
			strings.TrimSpace(args.Role) != "" ||
			strings.TrimSpace(args.Harness) != "" ||
			strings.TrimSpace(args.Model) != "" ||
			strings.TrimSpace(args.Effort) != "" ||
			strings.TrimSpace(args.Title) != "" ||
			args.Worktree ||
			args.Ephemeral != nil
		if !hasFlat {
			return nil, errors.New("at least one task is required (provide tasks[] or top-level role/harness and prompt)")
		}
		rawTasks = []delegateTaskInput{{
			Role:      args.Role,
			Harness:   args.Harness,
			Model:     args.Model,
			Effort:    args.Effort,
			Prompt:    args.Prompt,
			Title:     args.Title,
			Worktree:  args.Worktree,
			Ephemeral: args.Ephemeral,
		}}
	}

	sharedCtx := strings.TrimSpace(args.Context)
	prepared := make([]preparedDelegateTask, 0, len(rawTasks))
	for i, raw := range rawTasks {
		prompt := strings.TrimSpace(raw.Prompt)
		if prompt == "" {
			return nil, fmt.Errorf("tasks[%d]: prompt is required", i)
		}

		role := protocol.NormalizeRoleName(raw.Role)
		if role != "" {
			if err := protocol.ValidateRoleName(role); err != nil {
				return nil, fmt.Errorf("tasks[%d]: %s", i, formatToolError(err))
			}
		}

		harness := protocol.HarnessKind(strings.ToLower(strings.TrimSpace(raw.Harness)))
		if harness != "" && !protocol.IsStructuredHarness(harness) {
			return nil, fmt.Errorf("tasks[%d]: invalid harness %q (expected codex|omp|opencode|agy|droid)", i, raw.Harness)
		}
		if role == "" && harness == "" {
			return nil, fmt.Errorf("tasks[%d]: either role or harness is required", i)
		}

		effort := strings.ToLower(strings.TrimSpace(raw.Effort))
		if effort != "" && !protocol.IsValidRoleEffort(effort) {
			return nil, fmt.Errorf("tasks[%d]: invalid effort %q", i, raw.Effort)
		}

		fullPrompt := prompt
		if sharedCtx != "" {
			fullPrompt = sharedCtx + "\n\n" + prompt
		}

		var ephCopy *bool
		if raw.Ephemeral != nil {
			v := *raw.Ephemeral
			ephCopy = &v
		}

		prepared = append(prepared, preparedDelegateTask{
			index:     i,
			role:      role,
			harness:   harness,
			model:     strings.TrimSpace(raw.Model),
			effort:    effort,
			title:     strings.TrimSpace(raw.Title),
			prompt:    fullPrompt,
			worktree:  raw.Worktree,
			ephemeral: ephCopy,
		})
	}
	return prepared, nil
}

func (s *Server) callRoles(ctx context.Context, rawArgs json.RawMessage) CallToolResult {
	var args rolesArgs
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolErrorResult(fmt.Sprintf("invalid %s arguments: %v", ToolRoles, err))
	}

	backend, err := s.dial(ctx)
	if err != nil {
		return toolErrorResult(formatToolError(err))
	}
	defer func() { _ = backend.Close() }()

	rolesRes, err := backend.Roles(ctx, protocol.PeerRolesParams{})
	if err != nil {
		return toolErrorResult(formatToolError(err))
	}
	roles := rolesRes.Roles
	if roles == nil {
		roles = []protocol.ResolvedModelRole{}
	}

	out := RolesOutput{
		Roles: roles,
	}
	if args.IncludeHarnesses {
		harnessesRes, err := backend.Harnesses(ctx, protocol.PeerHarnessesParams{})
		if err != nil {
			return toolErrorResult(formatToolError(err))
		}
		harnesses := harnessesRes.Harnesses
		if harnesses == nil {
			harnesses = []protocol.HarnessInfo{}
		}
		out.Harnesses = harnesses
	}

	return toolJSONResult(out, false)
}

func (s *Server) callPeers(ctx context.Context, rawArgs json.RawMessage, readOnly bool) CallToolResult {
	var args peersArgs
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolErrorResult(fmt.Sprintf("invalid %s arguments: %v", ToolPeers, err))
	}

	action := strings.ToLower(strings.TrimSpace(args.Action))
	if action == "" {
		return toolErrorResult("action is required")
	}

	if readOnly {
		switch action {
		case "list", "read", "diff":
		default:
			return toolErrorResult(fmt.Sprintf("action %q is forbidden in ambient_read policy mode (allowed: list, read, diff)", action))
		}
	}

	sessionID := strings.TrimSpace(args.SessionID)
	switch action {
	case "list":
		backend, err := s.dial(ctx)
		if err != nil {
			return toolErrorResult(formatToolError(err))
		}
		defer func() { _ = backend.Close() }()

		res, err := backend.List(ctx, protocol.PeerListParams{
			IncludeSelf: args.IncludeSelf,
		})
		if err != nil {
			return toolErrorResult(formatToolError(err))
		}
		if res.Peers == nil {
			res.Peers = []protocol.PeerPresence{}
		}
		return toolJSONResult(res, false)

	case "read":
		if sessionID == "" {
			return toolErrorResult("session_id is required for action=read")
		}
		backend, err := s.dial(ctx)
		if err != nil {
			return toolErrorResult(formatToolError(err))
		}
		defer func() { _ = backend.Close() }()

		mode := ""
		if args.Full {
			mode = "full"
		}
		res, err := backend.Digest(ctx, protocol.PeerDigestParams{
			TargetSessionID: sessionID,
			Mode:            mode,
		})
		if err != nil {
			return toolErrorResult(formatToolError(err))
		}
		return toolJSONResult(res, false)

	case "diff":
		if sessionID == "" {
			return toolErrorResult("session_id is required for action=diff")
		}
		backend, err := s.dial(ctx)
		if err != nil {
			return toolErrorResult(formatToolError(err))
		}
		defer func() { _ = backend.Close() }()

		res, err := backend.Diff(ctx, protocol.PeerDiffParams{
			TargetSessionID: sessionID,
		})
		if err != nil {
			return toolErrorResult(formatToolError(err))
		}
		return toolJSONResult(res, false)

	case "send":
		if sessionID == "" {
			return toolErrorResult("session_id is required for action=send")
		}
		if strings.TrimSpace(args.Message) == "" {
			return toolErrorResult("message is required for action=send")
		}
		backend, err := s.dial(ctx)
		if err != nil {
			return toolErrorResult(formatToolError(err))
		}
		defer func() { _ = backend.Close() }()

		res, err := backend.Send(ctx, protocol.PeerSendParams{
			ToSessionID: sessionID,
			Kind:        protocol.PeerMsgInfo,
			Body:        args.Message,
			Wake:        args.Wake,
			Steer:       args.Steer,
		})
		if err != nil {
			return toolErrorResult(formatToolError(err))
		}
		return toolJSONResult(res, false)

	case "ask":
		if sessionID == "" {
			return toolErrorResult("session_id is required for action=ask")
		}
		if strings.TrimSpace(args.Message) == "" {
			return toolErrorResult("message is required for action=ask")
		}
		timeoutSec := clampIntPtr(args.TimeoutSeconds, defaultPeerTimeoutSec, minPeerTimeoutSec, maxPeerTimeoutSec)

		backend, err := s.dial(ctx)
		if err != nil {
			return toolErrorResult(formatToolError(err))
		}
		defer func() { _ = backend.Close() }()

		res, err := backend.Ask(ctx, peercli.AskParams{
			TargetSessionID: sessionID,
			Body:            args.Message,
			Timeout:         time.Duration(timeoutSec) * time.Second,
		})
		if err != nil {
			return toolErrorResult(formatToolError(err))
		}
		return toolJSONResult(res, false)

	case "wait":
		if sessionID == "" {
			return toolErrorResult("session_id is required for action=wait")
		}
		until := strings.ToLower(strings.TrimSpace(args.Until))
		if until == "" {
			until = "idle"
		}
		if !isValidWaitUntil(until) {
			return toolErrorResult(fmt.Sprintf("invalid until %q (expected idle|reply|waiting_approval|turn_completed|any)", args.Until))
		}
		timeoutSec := clampIntPtr(args.TimeoutSeconds, defaultPeerTimeoutSec, minPeerTimeoutSec, maxPeerTimeoutSec)

		backend, err := s.dial(ctx)
		if err != nil {
			return toolErrorResult(formatToolError(err))
		}
		defer func() { _ = backend.Close() }()

		res, err := backend.Wait(ctx, protocol.PeerWaitParams{
			TargetSessionID: sessionID,
			Until:           until,
			TimeoutMS:       int((time.Duration(timeoutSec) * time.Second).Milliseconds()),
		})
		if err != nil {
			return toolErrorResult(formatToolError(err))
		}
		return toolJSONResult(res, false)

	default:
		return toolErrorResult(fmt.Sprintf("unknown action %q (expected list|read|diff|send|ask|wait)", args.Action))
	}
}

// --- Helpers ---

func decodeToolArgs(raw json.RawMessage, dst any) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	return json.Unmarshal(trimmed, dst)
}

func toolJSONResult(payload any, isError bool) CallToolResult {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return toolErrorResult(fmt.Sprintf("failed to encode tool result: %v", err))
	}
	return CallToolResult{
		Content: []ContentBlock{{
			Type: "text",
			Text: string(encoded),
		}},
		IsError: isError,
	}
}

func toolErrorResult(message string) CallToolResult {
	return CallToolResult{
		Content: []ContentBlock{{
			Type: "text",
			Text: strings.TrimSpace(message),
		}},
		IsError: true,
	}
}

func failedDelegateResult(task preparedDelegateTask, err error) DelegateTaskResult {
	return DelegateTaskResult{
		Index:    task.index,
		Role:     task.role,
		Harness:  string(task.harness),
		Model:    task.model,
		Status:   "error",
		TimedOut: false,
		Error:    formatToolError(err),
	}
}

func formatToolError(err error) string {
	if err == nil {
		return ""
	}
	var rpcErr *protocol.RPCError
	if errors.As(err, &rpcErr) && rpcErr != nil {
		if rpcErr.ErrorCode != "" && rpcErr.Message != "" {
			return fmt.Sprintf("%s: %s", rpcErr.ErrorCode, rpcErr.Message)
		}
		if rpcErr.Message != "" {
			return rpcErr.Message
		}
	}
	return err.Error()
}

func resolveSpawnStatus(spawnRes protocol.PeerSpawnResult) string {
	if spawnRes.Session.Status != "" {
		return string(spawnRes.Session.Status)
	}
	if spawnRes.Dispatched {
		return string(protocol.SessionRunning)
	}
	return string(protocol.SessionIdle)
}

func resolveWaitStatus(spawnStatus protocol.SessionStatus, waitRes protocol.PeerWaitResult) string {
	if waitRes.Presence != nil && waitRes.Presence.Status != "" {
		return string(waitRes.Presence.Status)
	}
	if waitRes.TimedOut {
		if spawnStatus != "" {
			return string(spawnStatus)
		}
		return "timed_out"
	}
	if waitRes.Matched {
		return string(protocol.SessionIdle)
	}
	if spawnStatus != "" {
		return string(spawnStatus)
	}
	return "unknown"
}

func extractWaitReply(waitRes protocol.PeerWaitResult) string {
	if s := strings.TrimSpace(waitRes.FinalReply); s != "" {
		return s
	}
	if waitRes.Reply != nil {
		if s := strings.TrimSpace(waitRes.Reply.Body); s != "" {
			return s
		}
	}
	return ""
}

func clampIntPtr(v *int, fallback, minVal, maxVal int) int {
	if v == nil {
		return fallback
	}
	n := *v
	if n < minVal {
		return minVal
	}
	if n > maxVal {
		return maxVal
	}
	return n
}

func isValidWaitUntil(until string) bool {
	switch until {
	case "idle", "reply", "waiting_approval", "turn_completed", "any":
		return true
	default:
		return false
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
