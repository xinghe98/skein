package adapter

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestBoundToolOutputDeltaCapsAndStaysUTF8Valid(t *testing.T) {
	var used int

	// 1. Small delta passes through untouched.
	small := BoundToolOutputDelta(&used, "hello\n", 64)
	if small != "hello\n" || used != 6 {
		t.Fatalf("small delta = %q (used=%d), want %q (used=6)", small, used, "hello\n")
	}

	// 2. Oversized multibyte UTF-8 delta truncates at rune boundary with explicit marker.
	cjk := strings.Repeat("中文", 100) // 600 bytes
	clipped := BoundToolOutputDelta(&used, cjk, 64)
	if !utf8.ValidString(clipped) {
		t.Fatalf("clipped output is not valid UTF-8: %q", clipped)
	}
	if !strings.Contains(clipped, "output truncated") {
		t.Fatalf("expected truncation marker, got %q", clipped)
	}
	if used != 64 {
		t.Fatalf("used = %d, want 64", used)
	}

	// 3. Subsequent deltas after budget exhaustion return empty string (no repeated markers).
	if next := BoundToolOutputDelta(&used, "more output", 64); next != "" {
		t.Fatalf("expected empty delta after budget exhausted, got %q", next)
	}
}

func TestBoundToolInputJSONPreservesPriorityMetadataAndValidity(t *testing.T) {
	// Small input passes through unchanged.
	small := json.RawMessage(`{"path":"main.go","StartLine":1}`)
	if got := BoundToolInputJSON(small, 1024); string(got) != string(small) {
		t.Fatalf("small input changed: got %s, want %s", string(got), string(small))
	}

	// 40 KiB write_file payload must be condensed below maxBytes while keeping valid JSON and path.
	hugePayload, err := json.Marshal(map[string]any{
		"path":    "internal/client/projection.go",
		"content": strings.Repeat("line of source code\n", 2048),
	})
	if err != nil {
		t.Fatalf("marshal huge payload: %v", err)
	}
	bounded := BoundToolInputJSON(hugePayload, MaxEmittedToolInputBytes)
	if len(bounded) > MaxEmittedToolInputBytes {
		t.Fatalf("bounded input len = %d, want <= %d", len(bounded), MaxEmittedToolInputBytes)
	}
	if !json.Valid(bounded) {
		t.Fatalf("bounded input is not valid JSON: %s", string(bounded))
	}
	var decoded map[string]any
	if err := json.Unmarshal(bounded, &decoded); err != nil {
		t.Fatalf("unmarshal bounded input: %v", err)
	}
	if decoded["path"] != "internal/client/projection.go" {
		t.Fatalf("expected priority key path preserved, got %+v", decoded)
	}
	if decoded["_truncated"] != true {
		t.Fatalf("expected _truncated=true, got %+v", decoded)
	}
}
