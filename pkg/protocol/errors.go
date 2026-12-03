// Package protocol defines the zero-dependency, language-neutral wire contract
// shared between skeind (headless daemon), internal/client, and UI frontends.
//
// Invariants:
//   - Zero external module dependencies (Go standard library only).
//   - Language-independent error handling: structured ErrorCode + Args map for
//     client-side ICU MessageFormat localization (no UI reliance on raw English/Chinese strings).
package protocol

import "fmt"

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
