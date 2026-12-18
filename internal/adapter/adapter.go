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
	"fmt"
	"strings"
	"time"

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
	ReasoningEffort string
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

// SteerRequest injects mid-turn instructions, context attachments, or Diff review annotations.
type SteerRequest struct {
	TurnID      string
	Instruction string
	Attachments []protocol.ContextAttachment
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

// ReasoningEffortSetter is an optional extension implemented by live SessionHandles
// that accept dynamic reasoning/thinking effort updates.
type ReasoningEffortSetter interface {
	SetReasoningEffort(ctx context.Context, effort string) error
}

// ActiveModelProvider is an optional extension implemented by live SessionHandles
// that report the concrete model ID negotiated or active in the upstream harness
// (for example when a session starts with an empty model override and inherits the
// harness default model).
type ActiveModelProvider interface {
	ActiveModel() string
}

// ModelCatalogFailureCode classifies dynamic model catalog discovery failures so
// callers know whether cached models may be preserved (transient errors) or must
// be invalidated immediately (auth_required / missing_executable).
type ModelCatalogFailureCode string

const (
	CatalogFailTimeout           ModelCatalogFailureCode = "timeout"
	CatalogFailFailed            ModelCatalogFailureCode = "failed"
	CatalogFailMissingExecutable ModelCatalogFailureCode = "missing_executable"
	CatalogFailAuthRequired      ModelCatalogFailureCode = "auth_required"
)

// CatalogError wraps a dynamic model discovery failure with a machine-readable code.
type CatalogError struct {
	Code ModelCatalogFailureCode
	Err  error
}

func (e *CatalogError) Error() string {
	if e == nil {
		return ""
	}
	if e.Err == nil {
		return string(e.Code)
	}
	return fmt.Sprintf("%s: %v", e.Code, e.Err)
}

func (e *CatalogError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// AllowsStale reports whether a previously discovered catalog may be retained as
// stale after this failure. Auth and missing-binary failures invalidate stale data.
func (e *CatalogError) AllowsStale() bool {
	if e == nil {
		return true
	}
	switch e.Code {
	case CatalogFailAuthRequired, CatalogFailMissingExecutable:
		return false
	default:
		return true
	}
}

// ModelDiscoveryResult carries the live model list returned by an upstream harness
// along with the context fingerprint under which it was fetched.
type ModelDiscoveryResult struct {
	Models      []protocol.ModelInfo
	ContextHash string
	FetchedAt   time.Time
}

// ModelDiscoverer is an optional extension implemented by Drivers that dynamically
// query their installed CLI/ACP/RPC harness for live available models.
type ModelDiscoverer interface {
	// ContextFingerprint returns a cheap, deterministic SHA-256 hash covering the
	// resolved binary metadata, harness auth/config files, and relevant env vars.
	ContextFingerprint(ctx context.Context) (string, error)
	// DiscoverModels queries the real upstream harness for live available models.
	DiscoverModels(ctx context.Context) (ModelDiscoveryResult, error)
	// DiscoveryTimeout returns the harness-appropriate discovery timeout.
	DiscoveryTimeout() time.Duration
}

// ModelCatalogObserver is an optional extension implemented by live SessionHandles
// so models discovered during session startup or upstream config updates flow
// immediately into the daemon's ModelCatalogManager.
type ModelCatalogObserver interface {
	DiscoveredModels() []protocol.ModelInfo
	SetOnModelsChanged(fn func([]protocol.ModelInfo))
}

// CommandDiscoverer is an optional interface implemented by Drivers that can
// enumerate agent-native slash commands and workspace skills for a working directory.
type CommandDiscoverer interface {
	DiscoverCommands(ctx context.Context, cwd string) ([]protocol.SlashCommand, error)
}

// CommandCatalogObserver is an optional interface implemented by live SessionHandles
// that observe session-scoped slash commands dynamically (e.g. ACP available_commands_update).
type CommandCatalogObserver interface {
	DiscoveredCommands() []protocol.SlashCommand
	SetOnCommandsChanged(fn func([]protocol.SlashCommand))
}

// QuotaFetchCode classifies subscription quota probe failures so UsageQuotaManager
// knows whether previously cached readings may be retained as stale (transient/timeout)
// or must be invalidated immediately (auth_required / missing_executable / unsupported).
type QuotaFetchCode string

const (
	QuotaFailTimeout           QuotaFetchCode = "timeout"
	QuotaFailTransient         QuotaFetchCode = "transient"
	QuotaFailFailed            QuotaFetchCode = "failed"
	QuotaFailAuthRequired      QuotaFetchCode = "auth_required"
	QuotaFailMissingExecutable QuotaFetchCode = "missing_executable"
	QuotaFailUnsupported       QuotaFetchCode = "unsupported"
)

// QuotaError wraps a harness subscription quota fetch failure with a machine-readable code.
type QuotaError struct {
	Code QuotaFetchCode
	Err  error
}

func (e *QuotaError) Error() string {
	if e == nil {
		return ""
	}
	if e.Err == nil {
		return string(e.Code)
	}
	return fmt.Sprintf("%s: %v", e.Code, e.Err)
}

func (e *QuotaError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// AllowsStale reports whether a previously cached quota snapshot may be kept as stale
// after this failure. Auth loss, missing binaries, and unsupported CLIs invalidate stale data.
func (e *QuotaError) AllowsStale() bool {
	if e == nil {
		return true
	}
	switch e.Code {
	case QuotaFailAuthRequired, QuotaFailMissingExecutable, QuotaFailUnsupported:
		return false
	default:
		return true
	}
}

// QuotaFetchResult carries normalized subscription quota entries reported directly
// by an installed harness CLI/RPC alongside its context fingerprint.
type QuotaFetchResult struct {
	Entries     []protocol.UsageQuotaEntry
	ContextHash string
	FetchedAt   time.Time
}

// QuotaFetcher is an optional extension implemented by Drivers that can query
// remaining subscription quotas strictly via the installed harness's own CLI/RPC
// and harness-managed login (never reading OAuth tokens or calling vendor APIs directly).
type QuotaFetcher interface {
	QuotaContextFingerprint(ctx context.Context) (string, error)
	FetchQuotas(ctx context.Context) (QuotaFetchResult, error)
	QuotaFreshTTL() time.Duration
	QuotaManualFloor() time.Duration
	QuotaTimeout() time.Duration
}

// QuotaLiveObserver is an optional extension implemented by live SessionHandles
// that receive real-time rate-limit / quota push notifications during active sessions
// (e.g. Codex `account/rateLimits/updated`).
type QuotaLiveObserver interface {
	SetOnQuotasChanged(fn func([]protocol.UsageQuotaEntry))
}

// Driver probes availability and spawns isolated SessionHandles for a HarnessKind.
type Driver interface {
	Kind() protocol.HarnessKind
	Probe(ctx context.Context) (protocol.HarnessInfo, error)
	StartSession(ctx context.Context, cfg SessionConfig) (SessionHandle, error)
}

// HarnessUpgradePlan describes how a harness checks for updates and executes an in-place upgrade.
type HarnessUpgradePlan struct {
	SupportsCheck   bool
	SupportsUpgrade bool
	Method          string // "native" | "npm" | "pnpm" | "bun" | "brew" | "scoop" | "custom"
	CommandPreview  string
	// Upgrade command specification (executed directly without a shell).
	UpgradeBinary string
	UpgradeArgs   []string
	UpgradeEnv    map[string]string
	StripEnvKeys  []string
}

// HarnessUpdateCheckResult reports the result of checking whether a newer harness version exists.
type HarnessUpdateCheckResult struct {
	Status        string // protocol.HarnessUpdateCheck*
	LatestVersion string
	Message       string
	OutputTail    string
}

// HarnessUpgrader is an optional extension implemented by Drivers that support
// inspecting upgrade plans, checking for newer versions, and executing upgrades.
type HarnessUpgrader interface {
	ResolveUpgradePlan(ctx context.Context, customCommand []string) (HarnessUpgradePlan, error)
	CheckForUpdate(ctx context.Context, currentVersion string, customCommand []string) (HarnessUpdateCheckResult, error)
}

// AntigravityUpdateArgs returns the canonical CLI arguments for updating the Antigravity CLI.
// It NEVER invokes print mode (`-p` / `--print`).
func AntigravityUpdateArgs() []string {
	return []string{"update"}
}

// ValidateAntigravityUpdateArgs enforces that Antigravity upgrade invocations never pass
// `-p`, `--print`, or `--prompt`, and when using default mode invoke `update`.
func ValidateAntigravityUpdateArgs(args []string, allowCustom bool) error {
	for _, raw := range args {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "-p" ||
			trimmed == "--print" ||
			trimmed == "--prompt" ||
			strings.HasPrefix(trimmed, "-p=") ||
			strings.HasPrefix(trimmed, "--print=") ||
			strings.HasPrefix(trimmed, "--prompt=") {
			return protocol.NewRPCError(
				protocol.CodePolicyViolation,
				protocol.ErrAntigravityPrintBlocked,
				"antigravity compliance violation: -p/--print/--prompt is strictly forbidden",
				map[string]any{"arg": trimmed},
			)
		}
	}
	if !allowCustom {
		if len(args) != 1 || strings.TrimSpace(args[0]) != "update" {
			return protocol.NewRPCError(
				protocol.CodePolicyViolation,
				protocol.ErrInvalidParams,
				"antigravity upgrade must use exact args `update`",
				map[string]any{"args": args},
			)
		}
	}
	return nil
}

// AntigravityACPArgs returns the canonical, compliance-verified CLI arguments
// for starting Antigravity in ACP stdio mode with telemetry disabled.
func AntigravityACPArgs() []string {
	return []string{"acp", "--stdio", "--disable-telemetry"}
}

// AntigravityUsageArgs returns the canonical read-only CLI arguments for querying
// Antigravity account subscription quotas (`agy usage --json`, available in agy >= 1.5.22).
// It NEVER invokes print mode (`-p` / `--print`).
func AntigravityUsageArgs() []string {
	return []string{"usage", "--json"}
}

// ValidateAntigravityUsageArgs enforces that read-only Antigravity quota queries
// strictly invoke the official `usage` subcommand in JSON mode and unconditionally
// block `-p`, `--print`, or `--prompt`.
func ValidateAntigravityUsageArgs(args []string) error {
	for _, raw := range args {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "-p" ||
			trimmed == "--print" ||
			trimmed == "--prompt" ||
			strings.HasPrefix(trimmed, "-p=") ||
			strings.HasPrefix(trimmed, "--print=") ||
			strings.HasPrefix(trimmed, "--prompt=") {
			return protocol.NewRPCError(
				protocol.CodePolicyViolation,
				protocol.ErrAntigravityPrintBlocked,
				"antigravity compliance violation: -p/--print/--prompt is strictly forbidden",
				map[string]any{"arg": trimmed},
			)
		}
	}
	if len(args) != 2 || strings.TrimSpace(args[0]) != "usage" || strings.TrimSpace(args[1]) != "--json" {
		return protocol.NewRPCError(
			protocol.CodePolicyViolation,
			protocol.ErrInvalidParams,
			"antigravity quota query must use exact read-only args `usage --json`",
			map[string]any{"args": args},
		)
	}
	return nil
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
