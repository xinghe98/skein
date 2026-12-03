// Package adapter defines the UI-independent contract implemented by all
// harness drivers (OpenCode ACP, Antigravity ACP, Codex app-server, OMP RPC,
// and the cross-platform PTY escape hatch).
//
// Hard Invariants:
//   - Zero dependency on github.com/egoist/mygo or any GUI package.
//   - Antigravity compliance: ONLY `agy acp --stdio --disable-telemetry` is allowed;
//     passing `-p` or `--print` to `agy` is strictly blocked at the contract layer.
package adapter

import (
	"context"
	"strings"

	"github.com/xinghe98/skein/pkg/protocol"
)

// EventSink receives normalized canonical events emitted by an active session.
// Sequence numbers are assigned monotonically by skeind's store/orchestrator.
type EventSink interface {
	Emit(ctx context.Context, typ protocol.EventType, turnID string, payload any) error
}

// ApprovalGate suspends a tool execution until the user or session policy resolves it.
type ApprovalGate interface {
	RequestApproval(ctx context.Context, req protocol.ApprovalRequest) (protocol.ApprovalResolution, error)
}

// SessionConfig configures a newly spawned or resumed harness session.
type SessionConfig struct {
	SessionID       string
	ResumeToken     string
	WorktreePath    string
	Model           string
	AccessMode      protocol.AccessMode
	ExtraEnv        map[string]string
	BinaryOverride  string
	Sink            EventSink
	Approvals       ApprovalGate
}

// TurnRequest describes a user prompt turn submitted to a running SessionHandle.
type TurnRequest struct {
	TurnID      string
	Prompt      string
	Attachments []protocol.ContextAttachment
}

// SteerRequest injects mid-turn instructions or Diff review annotations.
type SteerRequest struct {
	TurnID      string
	Instruction string
	Annotations []protocol.InlineAnnotation
}

// SessionHandle controls a live harness subprocess bound to a single session/worktree.
type SessionHandle interface {
	Kind() protocol.HarnessKind
	Capabilities() protocol.Capabilities

	StartTurn(ctx context.Context, req TurnRequest) error
	SteerTurn(ctx context.Context, req SteerRequest) error
	CancelTurn(ctx context.Context, turnID string) error
	SetModel(ctx context.Context, modelID string) error
	SetAccessMode(ctx context.Context, mode protocol.AccessMode) error

	Close() error
}

// ResumeTokenProvider is an optional extension implemented by SessionHandles
// that negotiate a persistent upstream thread/session identifier during StartSession.
type ResumeTokenProvider interface {
	ResumeToken() string
}

// Driver probes availability and spawns isolated SessionHandles for a HarnessKind.
type Driver interface {
	Kind() protocol.HarnessKind
	Probe(ctx context.Context) (protocol.HarnessInfo, error)
	StartSession(ctx context.Context, cfg SessionConfig) (SessionHandle, error)
}

// AntigravityACPArgs returns the canonical, compliance-verified CLI arguments
// for starting Antigravity in ACP stdio mode with telemetry disabled.
func AntigravityACPArgs() []string {
	return []string{"acp", "--stdio", "--disable-telemetry"}
}

// ValidateAntigravityArgs enforces the non-negotiable compliance rule that
// Antigravity must never be invoked with `-p` or `--print`, and must run via `acp`.
func ValidateAntigravityArgs(args []string) error {
	for _, raw := range args {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "-p" ||
			trimmed == "--print" ||
			strings.HasPrefix(trimmed, "-p=") ||
			strings.HasPrefix(trimmed, "--print=") {
			return protocol.NewRPCError(
				protocol.CodePolicyViolation,
				protocol.ErrAntigravityPrintBlocked,
				"antigravity compliance violation: -p/--print is strictly forbidden",
				map[string]any{"arg": trimmed},
			)
		}
	}
	if len(args) == 0 || args[0] != "acp" {
		return protocol.NewRPCError(
			protocol.CodePolicyViolation,
			protocol.ErrInvalidParams,
			"antigravity must be invoked via the official `acp` subcommand",
			nil,
		)
	}
	hasDisableTelemetry := false
	for _, raw := range args[1:] {
		if raw == "--disable-telemetry" {
			hasDisableTelemetry = true
			break
		}
	}
	if !hasDisableTelemetry {
		return protocol.NewRPCError(
			protocol.CodePolicyViolation,
			protocol.ErrInvalidParams,
			"antigravity invocation must include --disable-telemetry",
			nil,
		)
	}
	return nil
}
