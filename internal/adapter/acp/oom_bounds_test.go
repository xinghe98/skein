package acp

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	acp "github.com/coder/acp-go-sdk"
	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
)

type boundsTestSink struct {
	mu     sync.Mutex
	events []boundsTestEvent
}

type boundsTestEvent struct {
	typ     protocol.EventType
	turnID  string
	payload any
}

func (r *boundsTestSink) Emit(_ context.Context, typ protocol.EventType, turnID string, payload any) error {
	r.mu.Lock()
	r.events = append(r.events, boundsTestEvent{typ: typ, turnID: turnID, payload: payload})
	r.mu.Unlock()
	return nil
}

func TestACPToolCallBoundsOutputInputAndPrunesCompletedState(t *testing.T) {
	ctx := context.Background()
	sink := &boundsTestSink{}
	s := &sessionHandle{
		cfg: adapter.SessionConfig{
			SessionID: "sess-acp-bounds",
			Sink:      sink,
		},
		pendingPerms: make(map[string]context.CancelFunc),
		tools:        make(map[string]*trackedToolCall),
		diffs:        newDiffTracker(t.TempDir()),
		activeTurn:   &turnState{turnID: "turn-bounds"},
	}
	bridge := &acpClientBridge{session: s}

	// 1. Oversized 40 KiB write_file input must be condensed below adapter.MaxEmittedToolInputBytes.
	hugeRawIn, err := json.Marshal(map[string]any{
		"Path":    "apps/mobile/shared/SkeinAppViewModel.kt",
		"Content": strings.Repeat("val x = 1\n", 4500),
	})
	if err != nil {
		t.Fatalf("marshal hugeRawIn: %v", err)
	}

	var startNotif acp.SessionNotification
	startJSON, _ := json.Marshal(map[string]any{
		"sessionId": "acp-1",
		"update": map[string]any{
			"sessionUpdate": "tool_call",
			"toolCallId":    "tc-huge-1",
			"title":         "read_file",
			"kind":          "read",
			"status":        "in_progress",
			"rawInput":      json.RawMessage(hugeRawIn),
		},
	})
	if err := json.Unmarshal(startJSON, &startNotif); err != nil {
		t.Fatalf("unmarshal tool_call: %v", err)
	}
	if err := bridge.SessionUpdate(ctx, startNotif); err != nil {
		t.Fatalf("SessionUpdate(tool_call): %v", err)
	}

	// 2. Oversized 48 KiB read_file output on completion must be capped and completed tool pruned from s.tools.
	hugeOut := strings.Repeat("0123456789abcdef\n", 3000) // ~51 KiB
	var endNotif acp.SessionNotification
	endJSON, _ := json.Marshal(map[string]any{
		"sessionId": "acp-1",
		"update": map[string]any{
			"sessionUpdate": "tool_call_update",
			"toolCallId":    "tc-huge-1",
			"status":        "completed",
			"rawOutput":     hugeOut,
		},
	})
	if err := json.Unmarshal(endJSON, &endNotif); err != nil {
		t.Fatalf("unmarshal tool_call_update: %v", err)
	}
	if err := bridge.SessionUpdate(ctx, endNotif); err != nil {
		t.Fatalf("SessionUpdate(tool_call_update): %v", err)
	}

	s.mu.Lock()
	remainingTools := len(s.tools)
	s.mu.Unlock()
	if remainingTools != 0 {
		t.Fatalf("expected completed tool call pruned from s.tools, got %d remaining", remainingTools)
	}

	var sawStarted, sawUpdated bool
	for _, ev := range sink.events {
		switch ev.typ {
		case protocol.EventToolCallStarted:
			sawStarted = true
			p := ev.payload.(protocol.ToolCallPayload)
			if len(p.Input) > adapter.MaxEmittedToolInputBytes {
				t.Fatalf("ToolCallPayload.Input len = %d, want <= %d", len(p.Input), adapter.MaxEmittedToolInputBytes)
			}
			if !json.Valid(p.Input) {
				t.Fatalf("ToolCallPayload.Input must remain valid JSON")
			}
		case protocol.EventToolCallUpdated:
			sawUpdated = true
			p := ev.payload.(protocol.ToolCallUpdatePayload)
			if len(p.OutputDelta) > adapter.MaxEmittedToolOutputBytes+128 {
				t.Fatalf("ToolCallUpdatePayload.OutputDelta len = %d, want bounded near %d", len(p.OutputDelta), adapter.MaxEmittedToolOutputBytes)
			}
			if !strings.Contains(p.OutputDelta, "output truncated") {
				t.Fatalf("expected truncation suffix in OutputDelta")
			}
		}
	}
	if !sawStarted || !sawUpdated {
		t.Fatalf("expected both tool.started (%v) and tool.updated (%v)", sawStarted, sawUpdated)
	}
}
