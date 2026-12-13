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

func TestIsCollabToolAndBoundToolInputJSONFor(t *testing.T) {
	collabCases := []struct {
		name string
		kind string
		want bool
	}{
		{"invoke_subagent", "other", true},
		{"default_api:invoke_subagent", "", true},
		{"spawn_agent", "other", true},
		{"send_message", "other", true},
		{"define_subagent", "other", true},
		{"task", "other", true},
		{"agent", "other", true},
		{"sub_agent", "other", true},
		{"delegate", "other", true},
		{"dispatch_agent", "other", true},
		{"custom_tool", "subagent", true},
		{"custom_tool", "collab_agent", true},
		{"read_file", "read", false},
		{"write_file", "edit", false},
		{"bash", "execute", false},
		{"manage_subagents", "other", false},
	}
	for _, tc := range collabCases {
		if got := IsCollabTool(tc.name, tc.kind); got != tc.want {
			t.Errorf("IsCollabTool(%q, %q) = %v, want %v", tc.name, tc.kind, got, tc.want)
		}
	}

	// 1. 18 KiB invoke_subagent payload passes untouched under 24 KiB collab budget.
	raw18K, err := json.Marshal(map[string]any{
		"TypeName":  "self",
		"Role":      "Core Engineer",
		"Model":     "inherit",
		"Workspace": "branch",
		"Prompt":    strings.Repeat("Subagent brief instruction line.\n", 500), // ~16.5 KiB
	})
	if err != nil {
		t.Fatal(err)
	}
	got18K := BoundToolInputJSONFor("invoke_subagent", "other", raw18K)
	if string(got18K) != string(raw18K) {
		t.Fatalf("expected 18 KiB collab payload preserved verbatim (got %d vs %d)", len(got18K), len(raw18K))
	}

	// 2. 36 KiB invoke_subagent payload condenses <= 24 KiB keeping metadata and ~20 KiB Prompt (not 256B!).
	raw36K, err := json.Marshal(map[string]any{
		"TypeName":  "self",
		"Role":      "Protocol Engineer",
		"Model":     "pro",
		"Workspace": "branch",
		"Prompt":    strings.Repeat("Detailed specification paragraph line 0123456789.\n", 750), // ~36 KiB
	})
	if err != nil {
		t.Fatal(err)
	}
	got36K := BoundToolInputJSONFor("invoke_subagent", "other", raw36K)
	if len(got36K) > MaxEmittedCollabInputBytes {
		t.Fatalf("condensed collab payload = %d bytes, want <= %d", len(got36K), MaxEmittedCollabInputBytes)
	}
	if !json.Valid(got36K) {
		t.Fatalf("condensed collab payload is invalid JSON")
	}
	var decoded map[string]any
	if err := json.Unmarshal(got36K, &decoded); err != nil {
		t.Fatalf("unmarshal condensed collab payload: %v", err)
	}
	if decoded["Role"] != "Protocol Engineer" || decoded["TypeName"] != "self" || decoded["Model"] != "pro" || decoded["Workspace"] != "branch" {
		t.Fatalf("expected collab metadata preserved, got %+v", decoded)
	}
	promptStr, _ := decoded["Prompt"].(string)
	if len(promptStr) < 18*1024 {
		t.Fatalf("expected generous remaining budget (>=18 KiB) for Prompt, got %d bytes", len(promptStr))
	}
	if decoded["_truncated"] != true || int(decoded["_original_bytes"].(float64)) != len(raw36K) {
		t.Fatalf("expected _truncated and _original_bytes=%d, got %+v", len(raw36K), decoded)
	}

	// 3. 36 KiB OMP task with multiple narrative keys (context + tasks) splits budget cleanly <= 24 KiB.
	rawOMP, err := json.Marshal(map[string]any{
		"context": strings.Repeat("Shared architecture context line.\n", 400), // ~13.6 KiB
		"tasks": []map[string]any{
			{"name": "SliceA", "agent": "reviewer", "task": strings.Repeat("Audit slice A thoroughly. ", 450)},
			{"name": "SliceB", "agent": "reviewer", "task": strings.Repeat("Audit slice B thoroughly. ", 450)},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	gotOMP := BoundToolInputJSONFor("task", "other", rawOMP)
	if len(gotOMP) > MaxEmittedCollabInputBytes || !json.Valid(gotOMP) {
		t.Fatalf("condensed OMP task invalid or oversized: len=%d valid=%v", len(gotOMP), json.Valid(gotOMP))
	}
	var ompDecoded map[string]any
	if err := json.Unmarshal(gotOMP, &ompDecoded); err != nil {
		t.Fatal(err)
	}
	if ctxStr, _ := ompDecoded["context"].(string); len(ctxStr) < 4096 {
		t.Fatalf("expected generous context retained in multi-narrative OMP task, got %d bytes", len(ctxStr))
	}
	if tasksArr, _ := ompDecoded["tasks"].([]any); len(tasksArr) != 2 {
		t.Fatalf("expected both OMP tasks retained, got %+v", ompDecoded["tasks"])
	}

	// 4. Non-collab write_file remains capped at MaxEmittedToolInputBytes (8 KiB).
	rawWrite, _ := json.Marshal(map[string]any{
		"path":    "foo.go",
		"content": strings.Repeat("code\n", 3000),
	})
	gotWrite := BoundToolInputJSONFor("write_file", "edit", rawWrite)
	if len(gotWrite) > MaxEmittedToolInputBytes {
		t.Fatalf("non-collab payload = %d bytes, want <= %d", len(gotWrite), MaxEmittedToolInputBytes)
	}
}
