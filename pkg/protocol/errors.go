// Package protocol defines the zero-dependency, language-neutral wire contract
// shared between skeind (headless daemon), internal/client, and UI frontends.
//
// Invariants:
//   - Zero external module dependencies (Go standard library only).
//   - Language-independent error handling: structured ErrorCode + Args map for
//     client-side ICU MessageFormat localization (no UI reliance on raw English/Chinese strings).
package protocol

import (
	"errors"
	"fmt"
	"strings"
)

// Standard JSON-RPC 2.0 numeric error codes and skein domain range (-32000..-32099).
const (
	CodeParseError     = -32700
	CodeInvalidRequest = -32600
	CodeMethodNotFound = -32601
	CodeInvalidParams  = -32602
	CodeInternalError  = -32603

	CodeUnauthorized       = -32001
	CodePairingExpired     = -32002
	CodeFingerprintInvalid = -32003
	CodeNotFound           = -32004
	CodeConflict           = -32005
	CodeHarnessUnavailable = -32006
	CodeCapabilityUnsupported = -32007
	CodeApprovalExpired    = -32008
	CodePolicyViolation    = -32009
	CodeRelayError         = -32010
	CodeRateLimited        = -32011
)

// ErrorCode is a stable, language-independent machine identifier mapped to
// localized messages in locales/{en-US,zh-CN}.json by thin clients.
type ErrorCode string

const (
	ErrParseError              ErrorCode = "ERR_PARSE_ERROR"
	ErrInvalidRequest          ErrorCode = "ERR_INVALID_REQUEST"
	ErrMethodNotFound          ErrorCode = "ERR_METHOD_NOT_FOUND"
	ErrInvalidParams           ErrorCode = "ERR_INVALID_PARAMS"
	ErrInternal                ErrorCode = "ERR_INTERNAL"
	ErrUnauthorized            ErrorCode = "ERR_UNAUTHORIZED"
	ErrPairingExpired          ErrorCode = "ERR_PAIRING_EXPIRED"
	ErrPairingInvalidCode      ErrorCode = "ERR_PAIRING_INVALID_CODE"
	ErrCertFingerprintMismatch ErrorCode = "ERR_CERT_FINGERPRINT_MISMATCH"
	ErrRelayUnreachable        ErrorCode = "ERR_RELAY_UNREACHABLE"
	ErrRelayRouteNotFound      ErrorCode = "ERR_RELAY_ROUTE_NOT_FOUND"
	ErrRelayE2EEAuthFailed     ErrorCode = "ERR_RELAY_E2EE_AUTH_FAILED"
	ErrProjectNotFound         ErrorCode = "ERR_PROJECT_NOT_FOUND"
	ErrGitCloneFailed          ErrorCode = "ERR_GIT_CLONE_FAILED"
	ErrWorktreeNotFound        ErrorCode = "ERR_WORKTREE_NOT_FOUND"
	ErrWorktreeConflict        ErrorCode = "ERR_WORKTREE_CONFLICT"
	ErrWorktreeDirty           ErrorCode = "ERR_WORKTREE_DIRTY"
	ErrSessionNotFound         ErrorCode = "ERR_SESSION_NOT_FOUND"
	ErrSessionBusy             ErrorCode = "ERR_SESSION_BUSY"
	ErrHarnessUnavailable      ErrorCode = "ERR_HARNESS_UNAVAILABLE"
	ErrCapabilityUnsupported   ErrorCode = "ERR_CAPABILITY_UNSUPPORTED"
	ErrApprovalNotFound        ErrorCode = "ERR_APPROVAL_NOT_FOUND"
	ErrApprovalExpired         ErrorCode = "ERR_APPROVAL_EXPIRED"
	ErrAntigravityPrintBlocked ErrorCode = "ERR_ANTIGRAVITY_PRINT_BLOCKED"
	ErrPeerDisabled            ErrorCode = "ERR_PEER_DISABLED"
	ErrPeerHopLimitExceeded    ErrorCode = "ERR_PEER_HOP_LIMIT_EXCEEDED"
	ErrPeerRateLimited         ErrorCode = "ERR_PEER_RATE_LIMITED"
	ErrPeerScopeDenied         ErrorCode = "ERR_PEER_SCOPE_DENIED"
	ErrPeerTargetNotWorking    ErrorCode = "ERR_PEER_TARGET_NOT_WORKING"
	ErrRoleNotFound            ErrorCode = "ERR_ROLE_NOT_FOUND"
	ErrRoleUnavailable         ErrorCode = "ERR_ROLE_UNAVAILABLE"
	ErrQuotaExhausted          ErrorCode = "ERR_QUOTA_EXHAUSTED"
	ErrUpdateNotAvailable         ErrorCode = "ERR_UPDATE_NOT_AVAILABLE"
	ErrUpdateChecksumMismatch     ErrorCode = "ERR_UPDATE_CHECKSUM_MISMATCH"
	ErrUpdateInvalidManifest      ErrorCode = "ERR_UPDATE_INVALID_MANIFEST"
	ErrHarnessUpgradeInProgress   ErrorCode = "ERR_HARNESS_UPGRADE_IN_PROGRESS"
	ErrHarnessUpgradeBusySessions ErrorCode = "ERR_HARNESS_UPGRADE_BUSY_SESSIONS"
	ErrHarnessUpgradeUnsupported  ErrorCode = "ERR_HARNESS_UPGRADE_UNSUPPORTED"
	ErrHarnessUpgradeFailed       ErrorCode = "ERR_HARNESS_UPGRADE_FAILED"
)

// RPCError carries both JSON-RPC 2.0 standard fields and structured i18n metadata.
type RPCError struct {
	Code      int            `json:"code"`
	ErrorCode ErrorCode      `json:"error_code"`
	Message   string         `json:"message"`
	Args      map[string]any `json:"args,omitempty"`
}

// Error implements the standard error interface for diagnostic logging.
func (e *RPCError) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.ErrorCode != "" {
		return fmt.Sprintf("[%s:%d] %s", e.ErrorCode, e.Code, e.Message)
	}
	return fmt.Sprintf("[%d] %s", e.Code, e.Message)
}

// NewRPCError constructs a language-neutral RPCError with optional template arguments.
func NewRPCError(code int, errCode ErrorCode, debugMsg string, args map[string]any) *RPCError {
	return &RPCError{
		Code:      code,
		ErrorCode: errCode,
		Message:   debugMsg,
		Args:      args,
	}
}

// NewPeerDisabledError constructs a structured error indicating peer collaboration is disabled.
func NewPeerDisabledError(debugMsg string, args map[string]any) *RPCError {
	if debugMsg == "" {
		debugMsg = "peer collaboration is disabled by policy"
	}
	return NewRPCError(CodePolicyViolation, ErrPeerDisabled, debugMsg, args)
}

// NewPeerHopLimitError constructs a structured error when peer wake/message propagation
// exceeds the configured max_hop_depth guardrail.
func NewPeerHopLimitError(maxHopDepth, hopDepth int) *RPCError {
	return NewRPCError(
		CodePolicyViolation,
		ErrPeerHopLimitExceeded,
		fmt.Sprintf("peer hop depth %d exceeds max_hop_depth %d", hopDepth, maxHopDepth),
		map[string]any{
			"max_hop_depth": maxHopDepth,
			"hop_depth":     hopDepth,
		},
	)
}

// NewPeerRateLimitedError constructs a structured error when a peer wake/send hits cooldown.
func NewPeerRateLimitedError(retryAfterSec int, args map[string]any) *RPCError {
	merged := make(map[string]any, len(args)+1)
	for k, v := range args {
		merged[k] = v
	}
	merged["retry_after_sec"] = retryAfterSec
	return NewRPCError(
		CodeRateLimited,
		ErrPeerRateLimited,
		fmt.Sprintf("peer wake rate limited; retry after %ds", retryAfterSec),
		merged,
	)
}

// NewPeerScopeDeniedError constructs a structured error when a caller attempts to access
// or message a peer outside its permitted project/session scope.
func NewPeerScopeDeniedError(debugMsg string, args map[string]any) *RPCError {
	if debugMsg == "" {
		debugMsg = "peer access denied across project or session scope"
	}
	return NewRPCError(CodePolicyViolation, ErrPeerScopeDenied, debugMsg, args)
}

// NewPeerTargetNotWorkingError constructs a structured error when an active peer
// collaboration call (such as peer.send or peer.ask) targets a non-working session.
// Non-working sessions remain accessible via read-only peer.list / peer.digest / peer.diff.
func NewPeerTargetNotWorkingError(targetSessionID string, status SessionStatus) *RPCError {
	if status == "" {
		status = SessionIdle
	}
	msg := fmt.Sprintf(
		"target peer session %s is not working (status=%s); only working sessions participate in active collaboration — use read-only 'skeind peer read %s' or 'skeind peer diff %s' to inspect it",
		targetSessionID, status, targetSessionID, targetSessionID,
	)
	return NewRPCError(CodeConflict, ErrPeerTargetNotWorking, msg, map[string]any{
		"to_session_id": targetSessionID,
		"status":        string(status),
	})
}

// IsErrorCode reports whether err wraps an *RPCError with the given canonical ErrorCode.
func IsErrorCode(err error, code ErrorCode) bool {
	var rpcErr *RPCError
	return errors.As(err, &rpcErr) && rpcErr != nil && rpcErr.ErrorCode == code
}

// IsPeerError reports whether err wraps a structured peer domain *RPCError.
func IsPeerError(err error) bool {
	var rpcErr *RPCError
	if !errors.As(err, &rpcErr) || rpcErr == nil {
		return false
	}
	switch rpcErr.ErrorCode {
	case ErrPeerDisabled, ErrPeerHopLimitExceeded, ErrPeerRateLimited, ErrPeerScopeDenied, ErrPeerTargetNotWorking:
		return true
	default:
		return false
	}
}

// IsQuotaExhaustedMessage reports whether a raw harness or upstream error message
// indicates that model/subscription usage quota or rate allowance has been exhausted.
func IsQuotaExhaustedMessage(msg string) bool {
	lower := strings.ToLower(strings.TrimSpace(msg))
	if lower == "" {
		return false
	}
	for _, needle := range []string{
		"model_usage_exhausted",
		"usage_exhausted",
		"quota_exhausted",
		"quota exceeded",
		"exceeded your current quota",
		"insufficient_quota",
		"insufficient quota",
		"usage limit reached",
		"usage limit exceeded",
		"out of quota",
		"resource_exhausted",
		"credit balance is too low",
		"rate_limit_exceeded",
		"too many requests",
	} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

// IsQuotaExhaustedRPCError reports whether err represents a model quota / usage exhaustion error.
func IsQuotaExhaustedRPCError(err *RPCError) bool {
	if err == nil {
		return false
	}
	return err.ErrorCode == ErrQuotaExhausted || IsQuotaExhaustedMessage(err.Message)
}
