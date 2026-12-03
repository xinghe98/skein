package omp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	envHelperMode = "SKEIN_TEST_OMP_HELPER"
	envHelperLog  = "SKEIN_TEST_OMP_LOG"
)

func TestMain(m *testing.M) {
	if os.Getenv(envHelperMode) == "1" {
		os.Exit(runHelperOMPSubprocess(os.Args[1:]))
	}
	os.Exit(m.Run())
}

// TestHelperOMPProcess provides a named test entry point for the mock `omp` binary
// in addition to the early TestMain interceptor used when invoked directly via os.Args[0].
func TestHelperOMPProcess(t *testing.T) {
	if os.Getenv(envHelperMode) != "1" {
		return
	}
	os.Exit(runHelperOMPSubprocess(os.Args[1:]))
}

// --- Mock `omp` Subprocess Implementation ---

type helperProcessRecord struct {
	PID         int               `json:"pid"`
	Args        []string          `json:"args"`
	PINoTitle   string            `json:"pi_no_title"`
	Commands    []json.RawMessage `json:"commands"`
	UIResponses []json.RawMessage `json:"ui_responses"`
	CleanEOF    bool              `json:"clean_eof"`
}

func appendHelperRecord(logPath string, rec helperProcessRecord) {
	if logPath == "" {
		return
	}
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	b, err := json.Marshal(rec)
	if err != nil {
		return
	}
	_, _ = f.Write(append(b, '\n'))
}

func runHelperOMPSubprocess(args []string) int {
	for _, a := range args {
		if a == "--no-ui" || strings.HasPrefix(a, "--no-ui=") {
			_, _ = fmt.Fprintln(os.Stderr, "FATAL: --no-ui passed to mock omp")
			return 2
		}
	}

	if len(args) == 1 && args[0] == "--version" {
		_, _ = fmt.Fprintln(os.Stdout, "omp/19.1.1")
		return 0
	}

	var cwdArg, approvalModeArg, resumeArg string
	isRPC := false
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--mode":
			if i+1 < len(args) && args[i+1] == "rpc" {
				isRPC = true
				i++
			}
		case "--cwd":
			if i+1 < len(args) {
				cwdArg = args[i+1]
				i++
			}
		case "--approval-mode":
			if i+1 < len(args) {
				approvalModeArg = args[i+1]
				i++
			}
		case "--resume":
			if i+1 < len(args) {
				resumeArg = args[i+1]
				i++
			}
		}
	}
	if !isRPC {
		_, _ = fmt.Fprintf(os.Stderr, "unsupported mock omp args: %v\n", args)
		return 2
	}

	_ = approvalModeArg
	logPath := os.Getenv(envHelperLog)

	var recMu sync.Mutex
	rec := helperProcessRecord{
		PID:       os.Getpid(),
		Args:      append([]string(nil), args...),
		PINoTitle: os.Getenv("PI_NO_TITLE"),
	}

	var outMu sync.Mutex
	writeOut := func(v any) {
		b, err := json.Marshal(v)
		if err != nil {
			return
		}
		outMu.Lock()
		_, _ = os.Stdout.Write(append(b, '\n'))
		outMu.Unlock()
	}
	writeRawLine := func(line []byte) {
		outMu.Lock()
		_, _ = os.Stdout.Write(append(line, '\n'))
		outMu.Unlock()
	}

	sessionFile := resumeArg
	if sessionFile == "" {
		baseDir := cwdArg
		if baseDir == "" {
			baseDir = os.TempDir()
		}
		sessionFile = filepath.Join(baseDir, "mock-omp-session.jsonl")
	}

	// 1. Emit initial `ready` frame.
	writeOut(map[string]any{
		"type":                           "ready",
		"protocolVersion":                1,
		"supportedProtocolVersions":      []int{1, 2},
		"maxFrameBytes":                  DefaultMaxFrameBytes,
		"maxReassembledFrameBytes":       DefaultMaxReassembledFrameBytes,
		"supportsBashExcludeFromContext": true,
	})

	uiWaiters := make(map[string]chan extensionUIResponseFrame)
	var uiMu sync.Mutex
	registerUIWaiter := func(id string) chan extensionUIResponseFrame {
		ch := make(chan extensionUIResponseFrame, 1)
		uiMu.Lock()
		uiWaiters[id] = ch
		uiMu.Unlock()
		return ch
	}

	steerCh := make(chan string, 4)
	abortCh := make(chan struct{}, 4)

	var turnWG sync.WaitGroup
	reader := bufio.NewReaderSize(os.Stdin, 256*1024)

	for {
		line, err := reader.ReadBytes('\n')
		if err != nil {
			if errors.Is(err, io.EOF) {
				turnWG.Wait()
				// Flush trailing frame after stdin EOF to verify adapter drains stdout until EOF!
				writeOut(map[string]any{"type": "session_settled"})
				recMu.Lock()
				rec.CleanEOF = true
				snap := rec
				recMu.Unlock()
				appendHelperRecord(logPath, snap)
				return 0
			}
			return 1
		}

		trimmed := bytes.TrimSpace(line)
		if len(trimmed) == 0 {
			_, _ = fmt.Fprintln(os.Stderr, "blank line received on stdin")
			return 3
		}

		var env struct {
			ID      string `json:"id"`
			Type    string `json:"type"`
			Message string `json:"message"`
		}
		if err := json.Unmarshal(trimmed, &env); err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "invalid stdin JSON: %v\n", err)
			return 3
		}

		if env.Type == "extension_ui_response" {
			var uiResp extensionUIResponseFrame
			_ = json.Unmarshal(trimmed, &uiResp)
			recMu.Lock()
			rec.UIResponses = append(rec.UIResponses, append(json.RawMessage(nil), trimmed...))
			recMu.Unlock()

			uiMu.Lock()
			ch, ok := uiWaiters[uiResp.ID]
			uiMu.Unlock()
			if ok {
				ch <- uiResp
			}
			continue
		}

		recMu.Lock()
		rec.Commands = append(rec.Commands, append(json.RawMessage(nil), trimmed...))
		recMu.Unlock()

		switch env.Type {
		case "negotiate_protocol":
			writeOut(map[string]any{
				"id":      env.ID,
				"type":    "response",
				"command": "negotiate_protocol",
				"success": true,
				"data":    map[string]any{"protocolVersion": 2},
			})

		case "set_event_filter":
			if !bytes.Contains(trimmed, []byte(`"events":null`)) {
				writeOut(map[string]any{
					"id":      env.ID,
					"type":    "response",
					"command": "set_event_filter",
					"success": false,
					"error":   "events must be null",
				})
				continue
			}
			writeOut(map[string]any{
				"id":      env.ID,
				"type":    "response",
				"command": "set_event_filter",
				"success": true,
				"data":    map[string]any{"events": nil, "messageUpdates": "delta"},
			})

		case "get_state":
			writeOut(map[string]any{
				"id":      env.ID,
				"type":    "response",
				"command": "get_state",
				"success": true,
				"data": map[string]any{
					"sessionId":      "sess-omp-001",
					"sessionFile":    sessionFile,
					"model":          map[string]any{"provider": "openai", "id": "gpt-5"},
					"thinkingLevel":  "medium",
					"thinkingLevels": []string{"off", "low", "medium", "high"},
					"todoPhases":     []any{},
				},
			})

		case "set_model":
			writeOut(map[string]any{
				"id":      env.ID,
				"type":    "response",
				"command": "set_model",
				"success": true,
				"data":    map[string]any{},
			})

		case "steer":
			writeOut(map[string]any{
				"id":      env.ID,
				"type":    "response",
				"command": "steer",
				"success": true,
			})
			select {
			case steerCh <- env.Message:
			default:
			}

		case "abort":
			writeOut(map[string]any{
				"id":      env.ID,
				"type":    "response",
				"command": "abort",
				"success": true,
			})
			select {
			case abortCh <- struct{}{}:
			default:
			}

		case "prompt":
			turnID := env.ID
			promptText := env.Message
			writeOut(map[string]any{
				"id":      turnID,
				"type":    "response",
				"command": "prompt",
				"success": true,
				"data":    map[string]any{"agentInvoked": true},
			})

			turnWG.Add(1)
			go func() {
				defer turnWG.Done()
				runHelperPromptScenario(promptText, turnID, writeOut, writeRawLine, registerUIWaiter, steerCh, abortCh)
			}()
		}
	}
}

func emitChunkedFrame(chunkID string, payload any, chunkRawSize int, writeRawLine func([]byte)) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	var slices [][]byte
	for off := 0; off < len(raw); off += chunkRawSize {
		end := min(off+chunkRawSize, len(raw))
		slices = append(slices, raw[off:end])
	}
	if len(slices) < 2 {
		mid := max(1, len(raw)/2)
		slices = [][]byte{raw[:mid], raw[mid:]}
	}
	for i, part := range slices {
		env := map[string]any{
			"type":       "rpc_chunk",
			"chunkId":    chunkID,
			"index":      i,
			"count":      len(slices),
			"byteLength": len(raw),
			"data":       base64.StdEncoding.EncodeToString(part),
		}
		b, _ := json.Marshal(env)
		writeRawLine(b)
	}
}

func runHelperPromptScenario(
	promptText string,
	turnID string,
	writeOut func(any),
	writeRawLine func([]byte),
	registerUIWaiter func(string) chan extensionUIResponseFrame,
	steerCh <-chan string,
	abortCh <-chan struct{},
) {
	switch {
	case strings.Contains(promptText, "[SCENARIO:ERROR]"):
		writeOut(map[string]any{
			"type":           "prompt_result",
			"id":             turnID,
			"agentInvoked":   true,
			"status":         "error",
			"sessionSettled": true,
			"error": map[string]any{
				"message":   "upstream provider rate limit",
				"category":  "rate_limit",
				"transient": true,
			},
		})

	case strings.Contains(promptText, "[SCENARIO:CANCEL]"):
		uiCh := registerUIWaiter("ui-cancel-hang")
		writeOut(map[string]any{
			"type":       "tool_execution_start",
			"toolCallId": "tc-hang",
			"toolName":   "bash",
			"args":       map[string]any{"command": "sleep 60"},
			"intent":     "Long running command",
		})
		writeOut(map[string]any{
			"type":    "extension_ui_request",
			"id":      "ui-cancel-hang",
			"method":  "select",
			"title":   "Allow tool: bash\nCommand:\n  ? sleep 60",
			"options": []string{"Approve", "Deny"},
		})
		select {
		case <-abortCh:
		case <-uiCh:
			<-abortCh
		case <-time.After(5 * time.Second):
		}
		writeOut(map[string]any{
			"type":           "prompt_result",
			"id":             turnID,
			"agentInvoked":   true,
			"status":         "aborted",
			"sessionSettled": true,
		})

	case strings.Contains(promptText, "[SCENARIO:POLICY]"):
		// 1. Workspace file edit prompt
		editWait := registerUIWaiter("ui-pol-edit")
		writeOut(map[string]any{
			"type":       "tool_execution_start",
			"toolCallId": "tc-pol-edit",
			"toolName":   "edit",
			"args":       map[string]any{"path": "pkg/foo.go"},
			"intent":     "Edit foo.go",
		})
		writeOut(map[string]any{
			"type":    "extension_ui_request",
			"id":      "ui-pol-edit",
			"method":  "select",
			"title":   "Allow tool: edit\nPath: pkg/foo.go",
			"options": []string{"Approve Once", "Approve edit for this session", "Deny"},
		})
		<-editWait
		writeOut(map[string]any{
			"type":       "tool_execution_end",
			"toolCallId": "tc-pol-edit",
			"toolName":   "edit",
			"result":     map[string]any{"content": []map[string]any{{"type": "text", "text": "edited"}}},
			"isError":    false,
		})

		// 2. Shell command prompt
		cmdWait := registerUIWaiter("ui-pol-bash")
		writeOut(map[string]any{
			"type":       "tool_execution_start",
			"toolCallId": "tc-pol-bash",
			"toolName":   "bash",
			"args":       map[string]any{"command": "echo hi"},
			"intent":     "Echo hi",
		})
		writeOut(map[string]any{
			"type":    "extension_ui_request",
			"id":      "ui-pol-bash",
			"method":  "select",
			"title":   "Allow tool: bash\nCommand:\n  ? echo hi",
			"options": []string{"Approve", "Approve bash for this session", "Deny"},
		})
		<-cmdWait
		writeOut(map[string]any{
			"type":       "tool_execution_end",
			"toolCallId": "tc-pol-bash",
			"toolName":   "bash",
			"result":     map[string]any{"content": []map[string]any{{"type": "text", "text": "hi\n"}}},
			"isError":    false,
		})

		writeOut(map[string]any{
			"type":           "prompt_result",
			"id":             turnID,
			"agentInvoked":   true,
			"status":         "completed",
			"sessionSettled": true,
		})

	case strings.Contains(promptText, "[SCENARIO:SIMPLE]"):
		writeOut(map[string]any{
			"type":      "message_update",
			"messageId": "msg-simple",
			"assistantMessageEvent": map[string]any{
				"type":         "text_delta",
				"contentIndex": 0,
				"delta":        "Plan ready.",
			},
		})
		writeOut(map[string]any{
			"type":      "message_end",
			"messageId": "msg-simple",
			"message": map[string]any{
				"role":    "assistant",
				"content": []map[string]any{{"type": "text", "text": "Plan ready."}},
			},
		})
		writeOut(map[string]any{
			"type":           "prompt_result",
			"id":             turnID,
			"agentInvoked":   true,
			"status":         "completed",
			"sessionSettled": true,
		})

	default:
		// Full Roundtrip Scenario:
		// 1. Thinking delta + thinking_end
		writeOut(map[string]any{
			"type":      "message_update",
			"messageId": "msg-1",
			"assistantMessageEvent": map[string]any{
				"type":         "thinking_delta",
				"contentIndex": 0,
				"delta":        "Analyzing tests...",
			},
		})
		writeOut(map[string]any{
			"type":      "message_update",
			"messageId": "msg-1",
			"assistantMessageEvent": map[string]any{
				"type":         "thinking_end",
				"contentIndex": 0,
			},
		})

		// 2. Fire-and-forget UI frames (`notify` + `setTitle`)
		writeOut(map[string]any{
			"type":    "extension_ui_request",
			"id":      "ui-notify-1",
			"method":  "notify",
			"message": "Indexing complete",
		})
		writeOut(map[string]any{
			"type":   "extension_ui_request",
			"id":     "ui-title-1",
			"method": "setTitle",
			"title":  "OMP RPC Verification",
		})

		// 3. Headless `form` dialog -> must auto-reply `{"cancelled":true}` immediately!
		formWait := registerUIWaiter("ui-form-1")
		writeOut(map[string]any{
			"type":   "extension_ui_request",
			"id":     "ui-form-1",
			"method": "form",
			"title":  "Interactive Form",
		})
		formResp := <-formWait
		if formResp.Cancelled == nil || !*formResp.Cancelled {
			writeOut(map[string]any{
				"type":   "prompt_result",
				"id":     turnID,
				"status": "error",
				"error":  "expected cancelled:true for form",
			})
			return
		}

		// 4. Tool #1 (`bash`) -> `Approve` (DecisionApproveOnce)
		sel1Wait := registerUIWaiter("ui-sel-1")
		writeOut(map[string]any{
			"type":       "tool_execution_start",
			"toolCallId": "tc-1",
			"toolName":   "bash",
			"args":       map[string]any{"command": "go test ./..."},
			"intent":     "Run unit tests",
		})
		writeOut(map[string]any{
			"type":    "extension_ui_request",
			"id":      "ui-sel-1",
			"method":  "select",
			"title":   "Allow tool: bash\nCommand:\n  ? go test ./...",
			"options": []string{"Approve", "Approve bash for this session", "Deny"},
		})
		resp1 := <-sel1Wait
		if resp1.Value == nil || *resp1.Value != "Approve" {
			writeOut(map[string]any{
				"type":   "prompt_result",
				"id":     turnID,
				"status": "error",
				"error":  fmt.Sprintf("ui-sel-1 got %+v", resp1.Value),
			})
			return
		}
		writeOut(map[string]any{
			"type":       "tool_execution_update",
			"toolCallId": "tc-1",
			"toolName":   "bash",
			"partialResult": map[string]any{
				"content": []map[string]any{{"type": "text", "text": "ok  \tpkg/protocol\n"}},
			},
		})
		writeOut(map[string]any{
			"type":       "tool_stream_update",
			"toolCallId": "tc-1",
			"toolName":   "bash",
			"delta":      "ok  \tinternal/adapter\n",
		})
		writeOut(map[string]any{
			"type":       "tool_execution_end",
			"toolCallId": "tc-1",
			"toolName":   "bash",
			"result": map[string]any{
				"content": []map[string]any{{"type": "text", "text": "ok  \tpkg/protocol\n"}},
				"details": map[string]any{},
			},
			"isError": false,
		})

		// 5. Tool #2 (`bash`) -> `Approve bash for this session` (DecisionApproveSession)
		sel2Wait := registerUIWaiter("ui-sel-2")
		writeOut(map[string]any{
			"type":       "tool_execution_start",
			"toolCallId": "tc-2",
			"toolName":   "bash",
			"args":       map[string]any{"command": "go vet ./..."},
			"intent":     "Run go vet",
		})
		writeOut(map[string]any{
			"type":    "extension_ui_request",
			"id":      "ui-sel-2",
			"method":  "select",
			"title":   "Allow tool: bash\nCommand:\n  ? go vet ./...",
			"options": []string{"Approve Once", "Approve bash for this session", "Deny"},
		})
		resp2 := <-sel2Wait
		if resp2.Value == nil || *resp2.Value != "Approve bash for this session" {
			writeOut(map[string]any{
				"type":   "prompt_result",
				"id":     turnID,
				"status": "error",
				"error":  fmt.Sprintf("ui-sel-2 got %+v", resp2.Value),
			})
			return
		}
		writeOut(map[string]any{
			"type":       "tool_execution_end",
			"toolCallId": "tc-2",
			"toolName":   "bash",
			"result":     map[string]any{"content": []map[string]any{{"type": "text", "text": "vet clean\n"}}},
			"isError":    false,
		})

		// 6. Tool #3 (`bash`) -> `Deny` (DecisionDeny)
		sel3Wait := registerUIWaiter("ui-sel-3")
		writeOut(map[string]any{
			"type":       "tool_execution_start",
			"toolCallId": "tc-3",
			"toolName":   "bash",
			"args":       map[string]any{"command": "rm -rf /tmp/nope"},
			"intent":     "Dangerous command",
		})
		writeOut(map[string]any{
			"type":    "extension_ui_request",
			"id":      "ui-sel-3",
			"method":  "select",
			"title":   "Allow tool: bash\nCommand:\n  ? rm -rf /tmp/nope",
			"options": []string{"Approve", "Approve bash for this session", "Deny"},
		})
		resp3 := <-sel3Wait
		if resp3.Value == nil || *resp3.Value != "Deny" {
			writeOut(map[string]any{
				"type":   "prompt_result",
				"id":     turnID,
				"status": "error",
				"error":  fmt.Sprintf("ui-sel-3 got %+v", resp3.Value),
			})
			return
		}
		writeOut(map[string]any{
			"type":       "tool_execution_end",
			"toolCallId": "tc-3",
			"toolName":   "bash",
			"result":     map[string]any{"content": []map[string]any{{"type": "text", "text": "denied by user"}}},
			"isError":    true,
		})

		// 7. Server-side `method: "cancel"` for in-flight approval `ui-server-cancel`!
		writeOut(map[string]any{
			"type":    "extension_ui_request",
			"id":      "ui-server-cancel",
			"method":  "select",
			"title":   "Allow tool: bash\nCommand:\n  ? echo server-timeout",
			"options": []string{"Approve", "Deny"},
		})
		time.Sleep(40 * time.Millisecond)
		writeOut(map[string]any{
			"type":     "extension_ui_request",
			"id":       "ui-cancel-frame",
			"method":   "cancel",
			"targetId": "ui-server-cancel",
		})

		// 8. `todo_write` -> EventPlanUpdated
		writeOut(map[string]any{
			"type":       "tool_execution_start",
			"toolCallId": "tc-todo",
			"toolName":   "todo_write",
			"args":       map[string]any{},
			"intent":     "Update plan",
		})
		writeOut(map[string]any{
			"type":       "tool_execution_end",
			"toolCallId": "tc-todo",
			"toolName":   "todo_write",
			"result": map[string]any{
				"content": []map[string]any{{"type": "text", "text": "updated todos"}},
				"details": map[string]any{
					"todoPhases": []map[string]any{
						{
							"id":   "p1",
							"name": "Implementation",
							"tasks": []map[string]any{
								{"id": "t1", "content": "Implement chunk reassembler", "status": "completed"},
								{"id": "t2", "content": "Verify approval roundtrip", "status": "in_progress"},
							},
						},
					},
				},
			},
			"isError": false,
		})

		// 9. `edit` with `result.details.diff` delivered via `rpc_chunk` over live stdout!
		writeOut(map[string]any{
			"type":       "tool_execution_start",
			"toolCallId": "tc-edit",
			"toolName":   "edit",
			"args":       map[string]any{"path": "internal/adapter/omp/chunk.go"},
			"intent":     "Patch chunk.go",
		})
		diffPatch := "diff --git a/internal/adapter/omp/chunk.go b/internal/adapter/omp/chunk.go\n--- a/internal/adapter/omp/chunk.go\n+++ b/internal/adapter/omp/chunk.go\n@@ -1,2 +1,3 @@\n package omp\n+// verified\n-// old\n"
		emitChunkedFrame("live-chunk-1", map[string]any{
			"type":       "tool_execution_end",
			"toolCallId": "tc-edit",
			"toolName":   "edit",
			"result": map[string]any{
				"content": []map[string]any{{"type": "text", "text": "applied edit"}},
				"details": map[string]any{
					"diff": diffPatch,
				},
			},
			"isError": false,
		}, 96, writeRawLine)

		// 10. Wait for mid-turn `SteerTurn` before finishing!
		var steered string
		select {
		case steered = <-steerCh:
		case <-time.After(5 * time.Second):
		}

		finalText := "All checks passed."
		if steered != "" {
			finalText = "Steered & all checks passed."
		}

		writeOut(map[string]any{
			"type":      "message_update",
			"messageId": "msg-2",
			"assistantMessageEvent": map[string]any{
				"type":         "text_delta",
				"contentIndex": 0,
				"delta":        "Steered & ",
			},
		})
		writeOut(map[string]any{
			"type":      "message_update",
			"messageId": "msg-2",
			"assistantMessageEvent": map[string]any{
				"type":         "text_delta",
				"contentIndex": 0,
				"delta":        "all checks passed.",
			},
		})
		writeOut(map[string]any{
			"type":      "message_end",
			"messageId": "msg-2",
			"message": map[string]any{
				"role":       "assistant",
				"stopReason": "stop",
				"content":    []map[string]any{{"type": "text", "text": finalText}},
				"usage": map[string]any{
					"input":     1200,
					"output":    340,
					"cacheRead": 500,
					"reasoning": 80,
				},
			},
		})

		// Test `sessionSettled: false` followed by explicit `session_settled` frame!
		writeOut(map[string]any{
			"type":           "prompt_result",
			"id":             turnID,
			"agentInvoked":   true,
			"status":         "completed",
			"sessionSettled": false,
		})
		writeOut(map[string]any{
			"type": "session_settled",
		})
	}
}

// --- Test Helpers ---

type recordedEvent struct {
	Type    protocol.EventType
	TurnID  string
	Payload any
}

type recordingSink struct {
	mu     sync.Mutex
	events []recordedEvent
	notify chan recordedEvent
}

func newRecordingSink() *recordingSink {
	return &recordingSink{
		notify: make(chan recordedEvent, 256),
	}
}

func (s *recordingSink) Emit(_ context.Context, typ protocol.EventType, turnID string, payload any) error {
	ev := recordedEvent{Type: typ, TurnID: turnID, Payload: payload}
	s.mu.Lock()
	s.events = append(s.events, ev)
	s.mu.Unlock()
	select {
	case s.notify <- ev:
	default:
	}
	return nil
}

func (s *recordingSink) snapshot() []recordedEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]recordedEvent, len(s.events))
	copy(out, s.events)
	return out
}

func (s *recordingSink) waitForEvent(t *testing.T, typ protocol.EventType, timeout time.Duration) recordedEvent {
	t.Helper()
	deadline := time.After(timeout)
	for {
		select {
		case ev := <-s.notify:
			if ev.Type == typ {
				return ev
			}
		case <-deadline:
			t.Fatalf("timed out waiting for event %q; got so far: %d events", typ, len(s.snapshot()))
		}
	}
}

type scriptedApprovalGate struct {
	fn func(ctx context.Context, req protocol.ApprovalRequest) (protocol.ApprovalResolution, error)
}

func (g *scriptedApprovalGate) RequestApproval(ctx context.Context, req protocol.ApprovalRequest) (protocol.ApprovalResolution, error) {
	return g.fn(ctx, req)
}

func helperExecutablePath(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err == nil && exe != "" {
		return exe
	}
	return os.Args[0]
}

func readHelperRecords(t *testing.T, logPath string) []helperProcessRecord {
	t.Helper()
	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read helper log %s: %v", logPath, err)
	}
	var out []helperProcessRecord
	for _, line := range bytes.Split(raw, []byte{'\n'}) {
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) == 0 {
			continue
		}
		var rec helperProcessRecord
		if err := json.Unmarshal(trimmed, &rec); err != nil {
			t.Fatalf("unmarshal helper log line: %v", err)
		}
		out = append(out, rec)
	}
	return out
}

// --- 1. `rpc_chunk` Base64 Reassembly Unit Tests ---

func TestChunkReassemblerValid2MiBMultiChunk(t *testing.T) {
	// Construct a > 2 MiB JSON frame containing multi-byte UTF-8 runes across chunk boundaries.
	largeText := strings.Repeat("Skein-OMP-协议分块验证-🚀-", 110_000) // ~2.97 MiB UTF-8
	origObj := map[string]any{
		"type":       "tool_execution_end",
		"toolCallId": "tc-huge",
		"toolName":   "bash",
		"result": map[string]any{
			"content": []map[string]any{
				{"type": "text", "text": largeText},
			},
		},
		"isError": false,
	}
	origBytes, err := json.Marshal(origObj)
	if err != nil {
		t.Fatalf("marshal large payload: %v", err)
	}
	if len(origBytes) < 2<<20 {
		t.Fatalf("expected > 2 MiB payload, got %d bytes", len(origBytes))
	}

	// Deliberately slice on an odd prime byte step (524,287) so multi-byte UTF-8 runes are split mid-rune!
	const step = 524287
	var chunks [][]byte
	for off := 0; off < len(origBytes); off += step {
		end := min(off+step, len(origBytes))
		chunks = append(chunks, origBytes[off:end])
	}
	if len(chunks) < 4 {
		t.Fatalf("expected >= 4 chunks, got %d", len(chunks))
	}

	r := newChunkReassembler(DefaultMaxReassembledFrameBytes)
	for i, part := range chunks {
		line, err := json.Marshal(map[string]any{
			"type":       "rpc_chunk",
			"chunkId":    "rpc-big-1",
			"index":      i,
			"count":      len(chunks),
			"byteLength": len(origBytes),
			"data":       base64.StdEncoding.EncodeToString(part),
		})
		if err != nil {
			t.Fatalf("marshal chunk %d: %v", i, err)
		}

		frame, ready, feedErr := r.FeedLine(line)
		if feedErr != nil {
			t.Fatalf("chunk %d unexpected error: %v", i, feedErr)
		}
		if i < len(chunks)-1 {
			if ready || frame != nil {
				t.Fatalf("chunk %d prematurely marked ready", i)
			}
		} else {
			if !ready {
				t.Fatal("final chunk did not produce ready frame")
			}
			if !bytes.Equal(frame, origBytes) {
				t.Fatalf("reassembled frame mismatch: got %d bytes, want %d bytes", len(frame), len(origBytes))
			}
		}
	}

	if err := r.CheckEOF(); err != nil {
		t.Fatalf("CheckEOF on clean state failed: %v", err)
	}
}

func TestChunkReassemblerRejectsMalformedSequences(t *testing.T) {
	validJSON := []byte(`{"type":"session_settled"}`)
	mid := len(validJSON) / 2
	b64Part0 := base64.StdEncoding.EncodeToString(validJSON[:mid])
	b64Part1 := base64.StdEncoding.EncodeToString(validJSON[mid:])

	mustMarshal := func(v any) []byte {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}

	cases := []struct {
		name      string
		lines     [][]byte
		expectEOF bool
	}{
		{
			name: "count_less_than_2",
			lines: [][]byte{
				mustMarshal(map[string]any{
					"type": "rpc_chunk", "chunkId": "c1", "index": 0, "count": 1,
					"byteLength": len(validJSON), "data": base64.StdEncoding.EncodeToString(validJSON),
				}),
			},
		},
		{
			name: "exceeds_max_reassembled_bytes",
			lines: [][]byte{
				mustMarshal(map[string]any{
					"type": "rpc_chunk", "chunkId": "c2", "index": 0, "count": 2,
					"byteLength": DefaultMaxReassembledFrameBytes + 1, "data": b64Part0,
				}),
			},
		},
		{
			name: "non_zero_start_index",
			lines: [][]byte{
				mustMarshal(map[string]any{
					"type": "rpc_chunk", "chunkId": "c3", "index": 1, "count": 2,
					"byteLength": len(validJSON), "data": b64Part1,
				}),
			},
		},
		{
			name: "non_contiguous_index",
			lines: [][]byte{
				mustMarshal(map[string]any{
					"type": "rpc_chunk", "chunkId": "c4", "index": 0, "count": 3,
					"byteLength": len(validJSON), "data": b64Part0,
				}),
				mustMarshal(map[string]any{
					"type": "rpc_chunk", "chunkId": "c4", "index": 2, "count": 3,
					"byteLength": len(validJSON), "data": b64Part1,
				}),
			},
		},
		{
			name: "mismatched_chunk_id",
			lines: [][]byte{
				mustMarshal(map[string]any{
					"type": "rpc_chunk", "chunkId": "c5-a", "index": 0, "count": 2,
					"byteLength": len(validJSON), "data": b64Part0,
				}),
				mustMarshal(map[string]any{
					"type": "rpc_chunk", "chunkId": "c5-b", "index": 1, "count": 2,
					"byteLength": len(validJSON), "data": b64Part1,
				}),
			},
		},
		{
			name: "interleaved_regular_frame",
			lines: [][]byte{
				mustMarshal(map[string]any{
					"type": "rpc_chunk", "chunkId": "c6", "index": 0, "count": 2,
					"byteLength": len(validJSON), "data": b64Part0,
				}),
				[]byte(`{"type":"session_settled"}`),
			},
		},
		{
			name: "corrupt_base64_data",
			lines: [][]byte{
				mustMarshal(map[string]any{
					"type": "rpc_chunk", "chunkId": "c7", "index": 0, "count": 2,
					"byteLength": len(validJSON), "data": "%%%NOT_BASE64%%%",
				}),
			},
		},
		{
			name: "total_byte_length_shortfall",
			lines: [][]byte{
				mustMarshal(map[string]any{
					"type": "rpc_chunk", "chunkId": "c8", "index": 0, "count": 2,
					"byteLength": len(validJSON) + 10, "data": b64Part0,
				}),
				mustMarshal(map[string]any{
					"type": "rpc_chunk", "chunkId": "c8", "index": 1, "count": 2,
					"byteLength": len(validJSON) + 10, "data": b64Part1,
				}),
			},
		},
		{
			name: "total_byte_length_overflow",
			lines: [][]byte{
				mustMarshal(map[string]any{
					"type": "rpc_chunk", "chunkId": "c9", "index": 0, "count": 2,
					"byteLength": len(validJSON) - 2, "data": b64Part0,
				}),
				mustMarshal(map[string]any{
					"type": "rpc_chunk", "chunkId": "c9", "index": 1, "count": 2,
					"byteLength": len(validJSON) - 2, "data": b64Part1,
				}),
			},
		},
		{
			name: "invalid_utf8_after_decode",
			lines: [][]byte{
				mustMarshal(map[string]any{
					"type": "rpc_chunk", "chunkId": "c10", "index": 0, "count": 2,
					"byteLength": 4, "data": base64.StdEncoding.EncodeToString([]byte{0xff, 0xfe}),
				}),
				mustMarshal(map[string]any{
					"type": "rpc_chunk", "chunkId": "c10", "index": 1, "count": 2,
					"byteLength": 4, "data": base64.StdEncoding.EncodeToString([]byte{0xfd, 0xfc}),
				}),
			},
		},
		{
			name:      "incomplete_at_eof",
			expectEOF: true,
			lines: [][]byte{
				mustMarshal(map[string]any{
					"type": "rpc_chunk", "chunkId": "c11", "index": 0, "count": 2,
					"byteLength": len(validJSON), "data": b64Part0,
				}),
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newChunkReassembler(DefaultMaxReassembledFrameBytes)
			var gotErr error
			for _, ln := range tc.lines {
				_, _, err := r.FeedLine(ln)
				if err != nil {
					gotErr = err
					break
				}
			}
			if tc.expectEOF && gotErr == nil {
				gotErr = r.CheckEOF()
			}
			if gotErr == nil {
				t.Fatalf("expected structured parse error for case %s, got nil", tc.name)
			}
			var rpcErr *protocol.RPCError
			if !errors.As(gotErr, &rpcErr) {
				t.Fatalf("expected *protocol.RPCError, got %T (%v)", gotErr, gotErr)
			}
			if rpcErr.ErrorCode != protocol.ErrParseError {
				t.Fatalf("expected ErrParseError, got %s", rpcErr.ErrorCode)
			}
		})
	}
}

// --- 2. Probe, `--no-ui` Ban & Full RPC Subprocess Roundtrip Tests ---

func TestOMPProbeAndNoUIBan(t *testing.T) {
	t.Setenv(envHelperMode, "1")

	drv := NewDriver(helperExecutablePath(t))
	if drv.Kind() != protocol.HarnessOMP {
		t.Fatalf("expected Kind %q, got %q", protocol.HarnessOMP, drv.Kind())
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	info, err := drv.Probe(ctx)
	if err != nil {
		t.Fatalf("Probe failed: %v", err)
	}
	if !info.Available {
		t.Fatal("expected Available == true")
	}
	if info.Version != "omp/19.1.1" {
		t.Fatalf("expected Version %q, got %q", "omp/19.1.1", info.Version)
	}
	caps := info.Capabilities
	if !caps.CanSteer || !caps.CanFork || !caps.CanResume ||
		!caps.SupportsThinking || !caps.SupportsApprovals ||
		!caps.SupportsModelSwitch || !caps.SupportsCancel {
		t.Fatalf("expected all 7 OMP capabilities to be true, got %+v", caps)
	}

	if err := validateOMPArgs([]string{"--mode", "rpc", "--no-ui"}); err == nil {
		t.Fatal("expected --no-ui to be rejected by validateOMPArgs")
	}
}

func TestOMPRPCRoundtripApprovalsSteerAndEvents(t *testing.T) {
	t.Setenv(envHelperMode, "1")
	worktreeDir := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "omp-helper.jsonl")

	// Write a tiny PNG fixture to test inline Base64 image attachment encoding.
	imgPath := filepath.Join(worktreeDir, "diagram.png")
	pngBytes := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}
	if err := os.WriteFile(imgPath, pngBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	sink := newRecordingSink()
	serverCancelGateEntered := make(chan struct{}, 1)
	serverCancelGateUnblocked := make(chan error, 1)

	gate := &scriptedApprovalGate{
		fn: func(ctx context.Context, req protocol.ApprovalRequest) (protocol.ApprovalResolution, error) {
			switch req.ApprovalID {
			case "ui-sel-1":
				return protocol.ApprovalResolution{
					ApprovalID: req.ApprovalID,
					SessionID:  req.SessionID,
					Decision:   protocol.DecisionApproveOnce,
				}, nil
			case "ui-sel-2":
				return protocol.ApprovalResolution{
					ApprovalID: req.ApprovalID,
					SessionID:  req.SessionID,
					Decision:   protocol.DecisionApproveSession,
				}, nil
			case "ui-sel-3":
				return protocol.ApprovalResolution{
					ApprovalID: req.ApprovalID,
					SessionID:  req.SessionID,
					Decision:   protocol.DecisionDeny,
				}, nil
			case "ui-server-cancel":
				select {
				case serverCancelGateEntered <- struct{}{}:
				default:
				}
				<-ctx.Done()
				serverCancelGateUnblocked <- ctx.Err()
				return protocol.ApprovalResolution{}, ctx.Err()
			case "ui-cancel-hang":
				<-ctx.Done()
				return protocol.ApprovalResolution{}, ctx.Err()
			default:
				return protocol.ApprovalResolution{
					ApprovalID: req.ApprovalID,
					SessionID:  req.SessionID,
					Decision:   protocol.DecisionDeny,
				}, nil
			}
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	drv := NewDriver(helperExecutablePath(t))
	handle, err := drv.StartSession(ctx, adapter.SessionConfig{
		SessionID:    "sess-roundtrip-1",
		WorktreePath: worktreeDir,
		AccessMode:   protocol.AccessAsk,
		ExtraEnv:     map[string]string{envHelperLog: logPath},
		Sink:         sink,
		Approvals:    gate,
	})
	if err != nil {
		t.Fatalf("StartSession failed: %v", err)
	}
	defer func() { _ = handle.Close() }()

	rtp, ok := handle.(adapter.ResumeTokenProvider)
	if !ok {
		t.Fatal("handle does not implement adapter.ResumeTokenProvider")
	}
	expectedResume := filepath.Join(worktreeDir, "mock-omp-session.jsonl")
	if rtp.ResumeToken() != expectedResume {
		t.Fatalf("expected ResumeToken %q, got %q", expectedResume, rtp.ResumeToken())
	}

	// Start full roundtrip turn with image + code range attachments.
	err = handle.StartTurn(ctx, adapter.TurnRequest{
		TurnID: "turn-full-1",
		Prompt: "Verify full OMP roundtrip",
		Attachments: []protocol.ContextAttachment{
			{Kind: "file", Path: "diagram.png"},
			{Kind: "range", Path: "internal/adapter/omp/chunk.go", StartLine: 10, EndLine: 25, Content: "const DefaultMaxFrameBytes = 1 << 20"},
		},
	})
	if err != nil {
		t.Fatalf("StartTurn failed: %v", err)
	}

	// Wait for server-initiated `method: "cancel"` to unblock ApprovalGate!
	select {
	case <-serverCancelGateEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for ui-server-cancel to enter ApprovalGate")
	}
	select {
	case cancelErr := <-serverCancelGateUnblocked:
		if !errors.Is(cancelErr, context.Canceled) {
			t.Fatalf("expected context.Canceled on server cancel, got %v", cancelErr)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for server method:cancel to cancel ApprovalGate")
	}

	// Inject mid-turn SteerTurn with diff review annotation!
	err = handle.SteerTurn(ctx, adapter.SteerRequest{
		TurnID:      "turn-full-1",
		Instruction: "Ensure UTF-8 validation is checked",
		Annotations: []protocol.InlineAnnotation{
			{
				ID:       "ann-1",
				FilePath: "internal/adapter/omp/chunk.go",
				Side:     "new",
				Line:     42,
				Comment:  "Verify count >= 2 invariant",
			},
		},
	})
	if err != nil {
		t.Fatalf("SteerTurn failed: %v", err)
	}

	doneEv := sink.waitForEvent(t, protocol.EventTurnCompleted, 5*time.Second)
	donePayload, ok := doneEv.Payload.(protocol.TurnCompletedPayload)
	if !ok {
		t.Fatalf("unexpected TurnCompletedPayload type %T", doneEv.Payload)
	}
	if donePayload.TurnID != "turn-full-1" || donePayload.StopReason != "end_turn" {
		t.Fatalf("unexpected TurnCompletedPayload: %+v", donePayload)
	}
	if donePayload.Usage == nil ||
		donePayload.Usage.InputTokens != 1200 ||
		donePayload.Usage.OutputTokens != 340 ||
		donePayload.Usage.CachedTokens != 500 ||
		donePayload.Usage.ReasoningTokens != 80 {
		t.Fatalf("unexpected TokenUsage: %+v", donePayload.Usage)
	}

	// Verify all canonical events emitted during the turn!
	counts := map[protocol.EventType]int{}
	for _, ev := range sink.snapshot() {
		counts[ev.Type]++
	}
	requiredEvents := []protocol.EventType{
		protocol.EventTurnStarted,
		protocol.EventThoughtDelta,
		protocol.EventSessionUpdated, // from setTitle
		protocol.EventToolCallStarted,
		protocol.EventToolCallUpdated,
		protocol.EventWorkLogEntry,
		protocol.EventApprovalRequested,
		protocol.EventApprovalResolved,
		protocol.EventPlanUpdated,
		protocol.EventDiffUpdated,
		protocol.EventTurnSteered,
		protocol.EventMessageDelta,
		protocol.EventMessageCompleted,
		protocol.EventTurnCompleted,
	}
	for _, reqTyp := range requiredEvents {
		if counts[reqTyp] == 0 {
			t.Fatalf("expected canonical event %q to be emitted at least once, counts=%v", reqTyp, counts)
		}
	}

	// Turn #2: Error turn (`prompt_result` status == "error") -> EventSessionError + EventTurnCompleted("error")
	if err := handle.StartTurn(ctx, adapter.TurnRequest{
		TurnID: "turn-err-2",
		Prompt: "[SCENARIO:ERROR]",
	}); err != nil {
		t.Fatalf("StartTurn error scenario failed: %v", err)
	}
	errEv := sink.waitForEvent(t, protocol.EventSessionError, 5*time.Second)
	errPayload := errEv.Payload.(protocol.SessionErrorPayload)
	if !errPayload.Recoverable || !strings.Contains(errPayload.Error.Message, "rate limit") {
		t.Fatalf("unexpected SessionErrorPayload: %+v", errPayload)
	}
	errTurnDone := sink.waitForEvent(t, protocol.EventTurnCompleted, 5*time.Second)
	if errTurnDone.Payload.(protocol.TurnCompletedPayload).StopReason != "error" {
		t.Fatalf("expected error StopReason, got %+v", errTurnDone.Payload)
	}

	// Turn #3: CancelTurn while approval dialog is waiting!
	if err := handle.StartTurn(ctx, adapter.TurnRequest{
		TurnID: "turn-cancel-3",
		Prompt: "[SCENARIO:CANCEL]",
	}); err != nil {
		t.Fatalf("StartTurn cancel scenario failed: %v", err)
	}
	_ = sink.waitForEvent(t, protocol.EventApprovalRequested, 5*time.Second)
	if err := handle.CancelTurn(ctx, "turn-cancel-3"); err != nil {
		t.Fatalf("CancelTurn failed: %v", err)
	}
	cancelTurnDone := sink.waitForEvent(t, protocol.EventTurnCompleted, 5*time.Second)
	if cancelTurnDone.Payload.(protocol.TurnCompletedPayload).StopReason != "cancelled" {
		t.Fatalf("expected cancelled StopReason, got %+v", cancelTurnDone.Payload)
	}

	// Close handle and inspect subprocess wire log!
	if err := handle.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	records := readHelperRecords(t, logPath)
	if len(records) != 1 {
		t.Fatalf("expected 1 subprocess record, got %d", len(records))
	}
	rec := records[0]
	if !rec.CleanEOF {
		t.Fatal("expected subprocess to observe clean stdin EOF and drain stdout")
	}
	if rec.PINoTitle != "1" {
		t.Fatalf("expected PI_NO_TITLE=1, got %q", rec.PINoTitle)
	}

	// Verify NO extension_ui_response was ever sent for `ui-server-cancel` or `ui-cancel-frame`!
	for _, rawUI := range rec.UIResponses {
		var u extensionUIResponseFrame
		if err := json.Unmarshal(rawUI, &u); err != nil {
			t.Fatal(err)
		}
		if u.ID == "ui-server-cancel" || u.ID == "ui-cancel-frame" {
			t.Fatalf("adapter illegally sent extension_ui_response for server-cancelled ID %q: %s", u.ID, string(rawUI))
		}
	}

	// Verify prompt attachment & steer annotation wire formatting!
	var sawPromptWithImageAndTag, sawSteerWithReviewNote bool
	for _, rawCmd := range rec.Commands {
		var pc promptCmd
		if err := json.Unmarshal(rawCmd, &pc); err == nil && pc.Type == "prompt" {
			if len(pc.Images) == 1 &&
				pc.Images[0].Type == "image" &&
				pc.Images[0].MimeType == "image/png" &&
				pc.Images[0].Data == base64.StdEncoding.EncodeToString(pngBytes) &&
				strings.Contains(pc.Message, `<context_attachment kind="range" path="internal/adapter/omp/chunk.go" lines="10-25">`) {
				sawPromptWithImageAndTag = true
			}
		}
		var sc steerCmd
		if err := json.Unmarshal(rawCmd, &sc); err == nil && sc.Type == "steer" {
			if strings.Contains(sc.Message, `<diff_review_note file="internal/adapter/omp/chunk.go" side="new" line="42">Verify count >= 2 invariant</diff_review_note>`) {
				sawSteerWithReviewNote = true
			}
		}
	}
	if !sawPromptWithImageAndTag {
		t.Fatal("expected prompt wire frame to carry base64 image + <context_attachment> block")
	}
	if !sawSteerWithReviewNote {
		t.Fatal("expected steer wire frame to carry <diff_review_note> block")
	}
}

// --- 3. `SetModel` Splitting & `SetAccessMode(AccessPlan)` Idle Respawn Check ---

func TestOMPSetModelAndAccessModePlanRespawn(t *testing.T) {
	t.Setenv(envHelperMode, "1")
	worktreeDir := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "omp-respawn.jsonl")

	sink := newRecordingSink()
	var gatePromptsMu sync.Mutex
	var gatePrompts []string
	gate := &scriptedApprovalGate{
		fn: func(_ context.Context, req protocol.ApprovalRequest) (protocol.ApprovalResolution, error) {
			gatePromptsMu.Lock()
			gatePrompts = append(gatePrompts, req.ApprovalID)
			gatePromptsMu.Unlock()
			return protocol.ApprovalResolution{
				ApprovalID: req.ApprovalID,
				SessionID:  req.SessionID,
				Decision:   protocol.DecisionApproveOnce,
			}, nil
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	drv := NewDriver(helperExecutablePath(t))
	handle, err := drv.StartSession(ctx, adapter.SessionConfig{
		SessionID:    "sess-mode-1",
		WorktreePath: worktreeDir,
		AccessMode:   protocol.AccessAsk,
		ExtraEnv:     map[string]string{envHelperLog: logPath},
		Sink:         sink,
		Approvals:    gate,
	})
	if err != nil {
		t.Fatalf("StartSession failed: %v", err)
	}
	defer func() { _ = handle.Close() }()

	// 1. Reject malformed model IDs without `<provider>/<modelId>`.
	if err := handle.SetModel(ctx, "claude-sonnet-4-5"); err == nil {
		t.Fatal("expected error for model ID missing provider prefix")
	}

	// 2. Verify SetModel("anthropic/claude-sonnet-4-5") splits provider & modelId and emits EventSessionUpdated.
	if err := handle.SetModel(ctx, "anthropic/claude-sonnet-4-5"); err != nil {
		t.Fatalf("SetModel failed: %v", err)
	}
	updEv := sink.waitForEvent(t, protocol.EventSessionUpdated, 5*time.Second)
	if updSess := updEv.Payload.(protocol.Session); updSess.Model != "anthropic/claude-sonnet-4-5" {
		t.Fatalf("expected updated Session.Model %q, got %q", "anthropic/claude-sonnet-4-5", updSess.Model)
	}

	// 3. Switch `ask` -> `auto_edit` (in-memory zero restart!): workspace file edit auto-approves, bash still asks gate.
	if err := handle.SetAccessMode(ctx, protocol.AccessAutoEdit); err != nil {
		t.Fatalf("SetAccessMode(AccessAutoEdit) failed: %v", err)
	}
	_ = sink.waitForEvent(t, protocol.EventSessionUpdated, 5*time.Second)

	if err := handle.StartTurn(ctx, adapter.TurnRequest{
		TurnID: "turn-pol-1",
		Prompt: "[SCENARIO:POLICY]",
	}); err != nil {
		t.Fatalf("StartTurn policy 1 failed: %v", err)
	}
	_ = sink.waitForEvent(t, protocol.EventTurnCompleted, 5*time.Second)

	gatePromptsMu.Lock()
	if len(gatePrompts) != 1 || gatePrompts[0] != "ui-pol-bash" {
		t.Fatalf("in AccessAutoEdit expected only ui-pol-bash to hit ApprovalGate, got %v", gatePrompts)
	}
	gatePrompts = nil
	gatePromptsMu.Unlock()

	// 4. Switch `auto_edit` -> `full_auto` (in-memory zero restart!): neither edit nor bash hits gate.
	if err := handle.SetAccessMode(ctx, protocol.AccessFullAuto); err != nil {
		t.Fatalf("SetAccessMode(AccessFullAuto) failed: %v", err)
	}
	_ = sink.waitForEvent(t, protocol.EventSessionUpdated, 5*time.Second)

	if err := handle.StartTurn(ctx, adapter.TurnRequest{
		TurnID: "turn-pol-2",
		Prompt: "[SCENARIO:POLICY]",
	}); err != nil {
		t.Fatalf("StartTurn policy 2 failed: %v", err)
	}
	_ = sink.waitForEvent(t, protocol.EventTurnCompleted, 5*time.Second)

	gatePromptsMu.Lock()
	if len(gatePrompts) != 0 {
		t.Fatalf("in AccessFullAuto expected 0 prompts to hit ApprovalGate, got %v", gatePrompts)
	}
	gatePromptsMu.Unlock()

	// 5. Transition into `AccessPlan` while idle -> gracefully closes proc #1 and respawns proc #2 with `--approval-mode plan --resume <sessionFile>`!
	resumeTok := handle.(adapter.ResumeTokenProvider).ResumeToken()
	if err := handle.SetAccessMode(ctx, protocol.AccessPlan); err != nil {
		t.Fatalf("SetAccessMode(AccessPlan) failed: %v", err)
	}
	planUpd := sink.waitForEvent(t, protocol.EventSessionUpdated, 5*time.Second)
	if planUpd.Payload.(protocol.Session).AccessMode != protocol.AccessPlan {
		t.Fatalf("expected AccessPlan in EventSessionUpdated, got %+v", planUpd.Payload)
	}

	// Run a turn on the respawned Plan-mode process!
	if err := handle.StartTurn(ctx, adapter.TurnRequest{
		TurnID: "turn-plan-3",
		Prompt: "[SCENARIO:SIMPLE]",
	}); err != nil {
		t.Fatalf("StartTurn in plan mode failed: %v", err)
	}
	_ = sink.waitForEvent(t, protocol.EventTurnCompleted, 5*time.Second)

	// 6. Transition back out of `AccessPlan` -> `AccessAsk` while idle -> respawns proc #3 with `--approval-mode default --resume <sessionFile>`!
	if err := handle.SetAccessMode(ctx, protocol.AccessAsk); err != nil {
		t.Fatalf("SetAccessMode(AccessAsk) failed: %v", err)
	}
	askUpd := sink.waitForEvent(t, protocol.EventSessionUpdated, 5*time.Second)
	if askUpd.Payload.(protocol.Session).AccessMode != protocol.AccessAsk {
		t.Fatalf("expected AccessAsk in EventSessionUpdated, got %+v", askUpd.Payload)
	}

	if err := handle.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	records := readHelperRecords(t, logPath)
	if len(records) != 3 {
		t.Fatalf("expected exactly 3 omp process lifecycles (initial + plan respawn + ask respawn), got %d", len(records))
	}

	// Verify Process #1: `--approval-mode default` (no `--resume`), handled `set_model` with split provider/modelId, and exited cleanly!
	if !records[0].CleanEOF {
		t.Fatal("proc #1 did not exit via clean stdin EOF + stdout drain")
	}
	args0 := strings.Join(records[0].Args, " ")
	if !strings.Contains(args0, "--approval-mode default") || strings.Contains(args0, "--resume") {
		t.Fatalf("unexpected proc #1 args: %v", records[0].Args)
	}
	sawSplitSetModel := false
	for _, rawCmd := range records[0].Commands {
		var sm setModelCmd
		if err := json.Unmarshal(rawCmd, &sm); err == nil && sm.Type == "set_model" {
			if sm.Provider == "anthropic" && sm.ModelID == "claude-sonnet-4-5" {
				sawSplitSetModel = true
			}
		}
	}
	if !sawSplitSetModel {
		t.Fatalf("expected set_model command with provider=anthropic & modelId=claude-sonnet-4-5 in proc #1 commands")
	}

	// Verify Process #2 (Plan Respawn): `--approval-mode plan --resume <resumeTok>` and distinct PID + CleanEOF!
	if !records[1].CleanEOF {
		t.Fatal("proc #2 did not exit via clean stdin EOF + stdout drain")
	}
	args1 := strings.Join(records[1].Args, " ")
	if !strings.Contains(args1, "--approval-mode plan") || !strings.Contains(args1, "--resume "+resumeTok) {
		t.Fatalf("expected proc #2 to respawn with --approval-mode plan --resume %s, got %v", resumeTok, records[1].Args)
	}

	// Verify Process #3 (Exit Plan Respawn): `--approval-mode default --resume <resumeTok>` + CleanEOF!
	if !records[2].CleanEOF {
		t.Fatal("proc #3 did not exit via clean stdin EOF + stdout drain")
	}
	args2 := strings.Join(records[2].Args, " ")
	if !strings.Contains(args2, "--approval-mode default") || !strings.Contains(args2, "--resume "+resumeTok) {
		t.Fatalf("expected proc #3 to respawn with --approval-mode default --resume %s, got %v", resumeTok, records[2].Args)
	}
}
