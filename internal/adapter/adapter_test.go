package adapter_test

import (
	"errors"
	"testing"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestAntigravityACPArgsCompliance(t *testing.T) {
	canonical := adapter.AntigravityACPArgs()
	if err := adapter.ValidateAntigravityArgs(canonical); err != nil {
		t.Fatalf("canonical AntigravityACPArgs failed validation: %v", err)
	}

	forbiddenCases := [][]string{
		{"-p", "fix bug"},
		{"--print", "fix bug"},
		{"acp", "--stdio", "--disable-telemetry", "-p"},
		{"acp", "--stdio", "--disable-telemetry", "--print=json"},
		{"-p=hello"},
	}
	for _, args := range forbiddenCases {
		err := adapter.ValidateAntigravityArgs(args)
		if err == nil {
			t.Fatalf("expected error for forbidden args %v, got nil", args)
		}
		var rpcErr *protocol.RPCError
		if !errors.As(err, &rpcErr) {
			t.Fatalf("expected *protocol.RPCError for %v, got %T", args, err)
		}
		if rpcErr.ErrorCode != protocol.ErrAntigravityPrintBlocked {
			t.Fatalf("expected error code %q for %v, got %q", protocol.ErrAntigravityPrintBlocked, args, rpcErr.ErrorCode)
		}
	}

	missingTelemetryCases := [][]string{
		{},
		{"run"},
		{"acp", "--stdio"},
	}
	for _, args := range missingTelemetryCases {
		if err := adapter.ValidateAntigravityArgs(args); err == nil {
			t.Fatalf("expected validation failure for incomplete args %v", args)
		}
	}
}

func TestSessionConfigForkTokenValidation(t *testing.T) {
	if err := (adapter.SessionConfig{}).ValidateTokens(); err != nil {
		t.Fatalf("empty tokens should pass ValidateTokens: %v", err)
	}
	if err := (adapter.SessionConfig{ResumeToken: "tok_parent"}).ValidateTokens(); err != nil {
		t.Fatalf("resume-only should pass ValidateTokens: %v", err)
	}
	if err := (adapter.SessionConfig{ForkSourceToken: "tok_parent"}).ValidateTokens(); err != nil {
		t.Fatalf("fork-only should pass ValidateTokens: %v", err)
	}
	if err := (adapter.SessionConfig{ForkSourceToken: "tok_parent"}).ValidateForkConfig(); err != nil {
		t.Fatalf("fork-only should pass ValidateForkConfig: %v", err)
	}

	bothErr := (adapter.SessionConfig{
		ResumeToken:     "tok_a",
		ForkSourceToken: "tok_b",
	}).ValidateTokens()
	var rpcErr *protocol.RPCError
	if !errors.As(bothErr, &rpcErr) || rpcErr.Code != protocol.CodeInvalidParams || rpcErr.ErrorCode != protocol.ErrInvalidParams {
		t.Fatalf("expected invalid params RPCError when both tokens set, got %v", bothErr)
	}

	emptyForkErr := (adapter.SessionConfig{}).ValidateForkConfig()
	rpcErr = nil
	if !errors.As(emptyForkErr, &rpcErr) || rpcErr.Code != protocol.CodeInvalidParams || rpcErr.ErrorCode != protocol.ErrInvalidParams {
		t.Fatalf("expected invalid params RPCError when ForkSourceToken empty, got %v", emptyForkErr)
	}
}
