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
	"sync/atomic"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	envHelperMode     = "SKEIN_TEST_OMP_HELPER"
	envHelperLog      = "SKEIN_TEST_OMP_LOG"
	envHelperForkMode = "SKEIN_TEST_OMP_FORK_MODE"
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
	hasApprovalMode := false
	isRPC := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--mode":
			if i+1 < len(args) && args[i+1] == "rpc" {
				isRPC = true
				i++
			}
		case arg == "--cwd":
			if i+1 < len(args) {
				cwdArg = args[i+1]
				i++
			}
		case arg == "--approval-mode":
			hasApprovalMode = true
			if i+1 < len(args) {
				approvalModeArg = args[i+1]
				i++
			}
		case strings.HasPrefix(arg, "--approval-mode="):
			hasApprovalMode = true
			approvalModeArg = strings.TrimPrefix(arg, "--approval-mode=")
		case arg == "--resume":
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
	if hasApprovalMode {
		switch approvalModeArg {
		case "always-ask", "always-ask-cached", "write", "yolo":
		default:
			_, _ = fmt.Fprintf(
				os.Stderr,
				"Error: Invalid --approval-mode value: %q. Expected one of: always-ask, always-ask-cached, write, yolo.\n",
				approvalModeArg,
			)
			return 1
		}
	}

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
	writeRawLines := func(lines [][]byte) {
		outMu.Lock()
		for _, line := range lines {
			_, _ = os.Stdout.Write(append(line, '\n'))
		}
		outMu.Unlock()
	}

	baseDir := cwdArg
	if baseDir == "" {
		baseDir = os.TempDir()
	}
	sessionID := "sess-omp-001"
	sessionFile := resumeArg
	if sessionFile == "" {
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

		case "fork":
			switch strings.ToLower(strings.TrimSpace(os.Getenv(envHelperForkMode))) {
			case "cancelled":
				writeOut(map[string]any{
					"id":      env.ID,
					"type":    "response",
					"command": "fork",
					"success": true,
					"data":    map[string]any{"cancelled": true},
				})
			case "busy":
				writeOut(map[string]any{
					"id":      env.ID,
					"type":    "response",
					"command": "fork",
					"success": false,
					"error": map[string]any{
						"category": "session_busy",
						"message":  "session_busy: turn in progress",
					},
				})
			case "same_file":
				writeOut(map[string]any{
					"id":      env.ID,
					"type":    "response",
					"command": "fork",
					"success": true,
					"data":    map[string]any{"cancelled": false},
				})
			default:
				sessionFile = filepath.Join(baseDir, "forked-"+filepath.Base(sessionFile))
				sessionID = "sess-omp-forked"
				writeOut(map[string]any{
					"id":      env.ID,
					"type":    "response",
					"command": "fork",
					"success": true,
					"data":    map[string]any{"cancelled": false},
				})
			}

		case "get_state":
			writeOut(map[string]any{
				"id":      env.ID,
				"type":    "response",
				"command": "get_state",
				"success": true,
				"data": map[string]any{
					"sessionId":      sessionID,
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

		case "set_thinking_level":
			if os.Getenv("SKEIN_TEST_OMP_EFFORT_UNSUPPORTED") == "1" {
				writeOut(map[string]any{
					"id":      env.ID,
					"type":    "response",
					"command": "set_thinking_level",
					"success": false,
					"error":   "unknown command: set_thinking_level",
				})
				continue
			}
			writeOut(map[string]any{
				"id":      env.ID,
				"type":    "response",
				"command": "set_thinking_level",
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
				runHelperPromptScenario(promptText, turnID, writeOut, writeRawLines, registerUIWaiter, steerCh, abortCh)
			}()
		}
	}
}

func emitChunkedFrame(chunkID string, payload any, chunkRawSize int, writeRawLines func([][]byte)) {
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
	lines := make([][]byte, 0, len(slices))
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
		lines = append(lines, b)
	}
	writeRawLines(lines)
}

func runHelperPromptScenario(
	promptText string,
	turnID string,
	writeOut func(any),
	writeRawLines func([][]byte),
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

	case strings.Contains(promptText, "[SCENARIO:PLAN_POLICY]"):
		// 1. Workspace file edit -> must be auto-denied in AccessPlan.
		editWait := registerUIWaiter("ui-plan-edit")
		writeOut(map[string]any{
			"type":       "tool_execution_start",
			"toolCallId": "tc-plan-edit",
			"toolName":   "edit",
			"args":       map[string]any{"path": "pkg/foo.go"},
			"intent":     "Edit foo.go",
		})
		writeOut(map[string]any{
			"type":    "extension_ui_request",
			"id":      "ui-plan-edit",
			"method":  "select",
			"title":   "Allow tool: edit\nPath: pkg/foo.go",
			"options": []string{"Approve Once", "Approve edit for this session", "Deny"},
		})
		editResp := <-editWait
		if editResp.Value == nil || *editResp.Value != "Deny" {
			writeOut(map[string]any{
				"type":   "prompt_result",
				"id":     turnID,
				"status": "error",
				"error":  fmt.Sprintf("ui-plan-edit expected Deny, got %+v", editResp.Value),
			})
			return
		}
		writeOut(map[string]any{
			"type":       "tool_execution_end",
			"toolCallId": "tc-plan-edit",
			"toolName":   "edit",
			"result":     map[string]any{"content": []map[string]any{{"type": "text", "text": "denied in plan mode"}}},
			"isError":    true,
		})

		// 2. Shell command -> must be auto-denied in AccessPlan.
		cmdWait := registerUIWaiter("ui-plan-bash")
		writeOut(map[string]any{
			"type":       "tool_execution_start",
			"toolCallId": "tc-plan-bash",
			"toolName":   "bash",
			"args":       map[string]any{"command": "echo hi"},
			"intent":     "Echo hi",
		})
		writeOut(map[string]any{
			"type":    "extension_ui_request",
			"id":      "ui-plan-bash",
			"method":  "select",
			"title":   "Allow tool: bash\nCommand:\n  ? echo hi",
			"options": []string{"Approve", "Approve bash for this session", "Deny"},
		})
		cmdResp := <-cmdWait
		if cmdResp.Value == nil || *cmdResp.Value != "Deny" {
			writeOut(map[string]any{
				"type":   "prompt_result",
				"id":     turnID,
				"status": "error",
				"error":  fmt.Sprintf("ui-plan-bash expected Deny, got %+v", cmdResp.Value),
			})
			return
		}
		writeOut(map[string]any{
			"type":       "tool_execution_end",
			"toolCallId": "tc-plan-bash",
			"toolName":   "bash",
			"result":     map[string]any{"content": []map[string]any{{"type": "text", "text": "denied in plan mode"}}},
			"isError":    true,
		})

		// 3. External MCP tool -> must be auto-denied in AccessPlan.
		mcpWait := registerUIWaiter("ui-plan-mcp")
		writeOut(map[string]any{
			"type":       "tool_execution_start",
			"toolCallId": "tc-plan-mcp",
			"toolName":   "mcp__github__create_issue",
			"args":       map[string]any{"repo": "xinghe98/skein", "title": "test"},
			"intent":     "Create GitHub issue",
		})
		writeOut(map[string]any{
			"type":    "extension_ui_request",
			"id":      "ui-plan-mcp",
			"method":  "select",
			"title":   "Allow tool: mcp__github__create_issue",
			"options": []string{"Approve", "Approve mcp__github__create_issue for this session", "Deny"},
		})
		mcpResp := <-mcpWait
		if mcpResp.Value == nil || *mcpResp.Value != "Deny" {
			writeOut(map[string]any{
				"type":   "prompt_result",
				"id":     turnID,
				"status": "error",
				"error":  fmt.Sprintf("ui-plan-mcp expected Deny, got %+v", mcpResp.Value),
			})
			return
		}
		writeOut(map[string]any{
			"type":       "tool_execution_end",
			"toolCallId": "tc-plan-mcp",
			"toolName":   "mcp__github__create_issue",
			"result":     map[string]any{"content": []map[string]any{{"type": "text", "text": "denied in plan mode"}}},
			"isError":    true,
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
		}, 96, writeRawLines)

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
	if len(info.Models) == 0 || !strings.Contains(info.Models[0].ID, "/") || !info.Models[0].Default || len(info.Models[0].Efforts) == 0 {
		t.Fatalf("expected curated OMP provider/modelId models on Probe, got %+v", info.Models)
	}

	if err := validateOMPArgs([]string{"--mode", "rpc", "--no-ui"}); err == nil {
		t.Fatal("expected --no-ui to be rejected by validateOMPArgs")
	}

	// Verify buildOMPRPCArgs emits `--approval-mode always-ask` across every Skein AccessMode.
	for _, mode := range []protocol.AccessMode{
		protocol.AccessAsk,
		protocol.AccessAutoEdit,
		protocol.AccessFullAuto,
		protocol.AccessPlan,
	} {
		args, err := buildOMPRPCArgs("/tmp/ws", mode, "")
		if err != nil {
			t.Fatalf("buildOMPRPCArgs(%q) failed: %v", mode, err)
		}
		assertArgFlagValue(t, args, "--approval-mode", "always-ask")
	}

	// Verify validateOMPArgs and mock subprocess strictly enforce the real omp --approval-mode allowlist.
	for _, valid := range []string{"always-ask", "always-ask-cached", "write", "yolo"} {
		if err := validateOMPArgs([]string{"--mode", "rpc", "--approval-mode", valid}); err != nil {
			t.Fatalf("expected valid --approval-mode %q to pass validateOMPArgs, got %v", valid, err)
		}
		if err := validateOMPArgs([]string{"--mode", "rpc", "--approval-mode=" + valid}); err != nil {
			t.Fatalf("expected valid --approval-mode=%q to pass validateOMPArgs, got %v", valid, err)
		}
	}
	for _, invalidArgs := range [][]string{
		{"--mode", "rpc", "--approval-mode", "default"},
		{"--mode", "rpc", "--approval-mode", "plan"},
		{"--mode", "rpc", "--approval-mode=default"},
		{"--mode", "rpc", "--approval-mode=plan"},
		{"--mode", "rpc", "--approval-mode"},
	} {
		if err := validateOMPArgs(invalidArgs); err == nil {
			t.Fatalf("expected invalid args %v to be rejected by validateOMPArgs", invalidArgs)
		}
		if code := runHelperOMPSubprocess(invalidArgs); code == 0 {
			t.Fatalf("expected mock omp subprocess to exit non-zero for invalid args %v", invalidArgs)
		}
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

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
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
	assertArgFlagValue(t, rec.Args, "--approval-mode", "always-ask")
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

// --- 3. `SetModel` Splitting & In-Memory `SetAccessMode` Enforcement (`ask`/`auto_edit`/`full_auto`/`plan`) ---

func TestOMPSetModelAndAccessMode(t *testing.T) {
	t.Setenv(envHelperMode, "1")
	worktreeDir := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "omp-access-mode.jsonl")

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

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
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

	// 5. Transition into `AccessPlan` in-memory (no process restart!):
	//    `evaluateAccessPolicy` must auto-deny edit, bash, and external MCP without consulting ApprovalGate.
	if err := handle.SetAccessMode(ctx, protocol.AccessPlan); err != nil {
		t.Fatalf("SetAccessMode(AccessPlan) failed: %v", err)
	}
	planUpd := sink.waitForEvent(t, protocol.EventSessionUpdated, 5*time.Second)
	if planUpd.Payload.(protocol.Session).AccessMode != protocol.AccessPlan {
		t.Fatalf("expected AccessPlan in EventSessionUpdated, got %+v", planUpd.Payload)
	}

	if err := handle.StartTurn(ctx, adapter.TurnRequest{
		TurnID: "turn-plan-3",
		Prompt: "[SCENARIO:PLAN_POLICY]",
	}); err != nil {
		t.Fatalf("StartTurn in plan mode failed: %v", err)
	}
	planDone := sink.waitForEvent(t, protocol.EventTurnCompleted, 5*time.Second)
	if planDone.Payload.(protocol.TurnCompletedPayload).StopReason != "end_turn" {
		t.Fatalf("expected end_turn in plan policy scenario, got %+v", planDone.Payload)
	}

	gatePromptsMu.Lock()
	if len(gatePrompts) != 0 {
		t.Fatalf("in AccessPlan expected 0 prompts to hit ApprovalGate, got %v", gatePrompts)
	}
	gatePromptsMu.Unlock()

	// 6. Transition back out of `AccessPlan` -> `AccessAsk` in-memory (no process restart!):
	//    both edit and bash prompts route to ApprovalGate again.
	if err := handle.SetAccessMode(ctx, protocol.AccessAsk); err != nil {
		t.Fatalf("SetAccessMode(AccessAsk) failed: %v", err)
	}
	askUpd := sink.waitForEvent(t, protocol.EventSessionUpdated, 5*time.Second)
	if askUpd.Payload.(protocol.Session).AccessMode != protocol.AccessAsk {
		t.Fatalf("expected AccessAsk in EventSessionUpdated, got %+v", askUpd.Payload)
	}

	if err := handle.StartTurn(ctx, adapter.TurnRequest{
		TurnID: "turn-ask-4",
		Prompt: "[SCENARIO:POLICY]",
	}); err != nil {
		t.Fatalf("StartTurn in ask mode failed: %v", err)
	}
	_ = sink.waitForEvent(t, protocol.EventTurnCompleted, 5*time.Second)

	gatePromptsMu.Lock()
	if len(gatePrompts) != 2 || gatePrompts[0] != "ui-pol-edit" || gatePrompts[1] != "ui-pol-bash" {
		t.Fatalf("in AccessAsk expected [ui-pol-edit ui-pol-bash] to hit ApprovalGate, got %v", gatePrompts)
	}
	gatePrompts = nil
	gatePromptsMu.Unlock()

	// 7. Reject unsupported access mode cleanly.
	assertRPCError(t, handle.SetAccessMode(ctx, protocol.AccessMode("unsupported")), protocol.CodeInvalidParams, protocol.ErrInvalidParams)

	if err := handle.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	// 8. Reject SetAccessMode after Close.
	assertRPCError(t, handle.SetAccessMode(ctx, protocol.AccessPlan), protocol.CodeInvalidRequest, protocol.ErrSessionNotFound)

	records := readHelperRecords(t, logPath)
	if len(records) != 1 {
		t.Fatalf("expected exactly 1 omp subprocess lifecycle (zero restarts across all AccessMode transitions), got %d", len(records))
	}

	// Verify single process used `--approval-mode always-ask` (no `--resume`), handled `set_model`
	// with split provider/modelId, received Deny responses for all 3 AccessPlan requests, and exited cleanly.
	rec := records[0]
	if !rec.CleanEOF {
		t.Fatal("omp subprocess did not exit via clean stdin EOF + stdout drain")
	}
	assertArgFlagValue(t, rec.Args, "--approval-mode", "always-ask")
	if strings.Contains(strings.Join(rec.Args, " "), "--resume") {
		t.Fatalf("unexpected --resume in initial omp args: %v", rec.Args)
	}
	sawSplitSetModel := false
	for _, rawCmd := range rec.Commands {
		var sm setModelCmd
		if err := json.Unmarshal(rawCmd, &sm); err == nil && sm.Type == "set_model" {
			if sm.Provider == "anthropic" && sm.ModelID == "claude-sonnet-4-5" {
				sawSplitSetModel = true
			}
		}
	}
	if !sawSplitSetModel {
		t.Fatalf("expected set_model command with provider=anthropic & modelId=claude-sonnet-4-5 in subprocess commands")
	}

	deniedPlanIDs := map[string]bool{}
	for _, rawUI := range rec.UIResponses {
		var u extensionUIResponseFrame
		if err := json.Unmarshal(rawUI, &u); err != nil {
			t.Fatal(err)
		}
		if u.Value != nil && *u.Value == "Deny" {
			deniedPlanIDs[u.ID] = true
		}
	}
	for _, wantID := range []string{"ui-plan-edit", "ui-plan-bash", "ui-plan-mcp"} {
		if !deniedPlanIDs[wantID] {
			t.Fatalf("expected AccessPlan auto-deny response for %q, got denied IDs %v", wantID, deniedPlanIDs)
		}
	}
}

func TestOMPStartSessionInPlanMode(t *testing.T) {
	t.Setenv(envHelperMode, "1")
	worktreeDir := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "omp-start-plan.jsonl")
	sink := newRecordingSink()

	var gateCalled atomic.Bool
	gate := &scriptedApprovalGate{
		fn: func(_ context.Context, req protocol.ApprovalRequest) (protocol.ApprovalResolution, error) {
			gateCalled.Store(true)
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
		SessionID:    "sess-start-plan",
		WorktreePath: worktreeDir,
		AccessMode:   protocol.AccessPlan,
		ExtraEnv:     map[string]string{envHelperLog: logPath},
		Sink:         sink,
		Approvals:    gate,
	})
	if err != nil {
		t.Fatalf("StartSession(AccessPlan) failed: %v", err)
	}
	defer func() { _ = handle.Close() }()

	if err := handle.StartTurn(ctx, adapter.TurnRequest{
		TurnID: "turn-start-plan-1",
		Prompt: "[SCENARIO:PLAN_POLICY]",
	}); err != nil {
		t.Fatalf("StartTurn in initial AccessPlan failed: %v", err)
	}
	doneEv := sink.waitForEvent(t, protocol.EventTurnCompleted, 5*time.Second)
	if doneEv.Payload.(protocol.TurnCompletedPayload).StopReason != "end_turn" {
		t.Fatalf("expected end_turn for initial AccessPlan session, got %+v", doneEv.Payload)
	}
	if gateCalled.Load() {
		t.Fatal("ApprovalGate must not be called when AccessPlan auto-denies edit/bash/MCP")
	}

	if err := handle.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	records := readHelperRecords(t, logPath)
	if len(records) != 1 || !records[0].CleanEOF {
		t.Fatalf("expected 1 clean subprocess record, got %+v", records)
	}
	assertArgFlagValue(t, records[0].Args, "--approval-mode", "always-ask")
}

// --- 4. Native Session Forking (`StartForkedSession`, `ForkSourceToken`, `SessionForker`) ---

func extractCommandTypes(t *testing.T, cmds []json.RawMessage) []string {
	t.Helper()
	out := make([]string, 0, len(cmds))
	for _, raw := range cmds {
		var env struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(raw, &env); err != nil {
			t.Fatalf("unmarshal command %q: %v", string(raw), err)
		}
		out = append(out, env.Type)
	}
	return out
}

func assertArgFlagValue(t *testing.T, args []string, flag, want string) {
	t.Helper()
	for i := 0; i < len(args)-1; i++ {
		if args[i] == flag {
			if args[i+1] != want {
				t.Fatalf("arg %s: got %q, want %q (all args: %v)", flag, args[i+1], want, args)
			}
			return
		}
	}
	t.Fatalf("expected flag %s %q in args %v", flag, want, args)
}

func assertCommandPrefix(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) < len(want) {
		t.Fatalf("command sequence too short: got %v, want prefix %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("command[%d]: got %q, want %q (full got=%v, want prefix=%v)", i, got[i], want[i], got, want)
		}
	}
}

func assertRPCError(t *testing.T, err error, wantCode int, wantErrCode protocol.ErrorCode) *protocol.RPCError {
	t.Helper()
	if err == nil {
		t.Fatalf("expected *protocol.RPCError (%s/%d), got nil", wantErrCode, wantCode)
	}
	var rpcErr *protocol.RPCError
	if !errors.As(err, &rpcErr) || rpcErr == nil {
		t.Fatalf("expected *protocol.RPCError, got %T (%v)", err, err)
	}
	if rpcErr.Code != wantCode || rpcErr.ErrorCode != wantErrCode {
		t.Fatalf("got RPCError (%s/%d: %s), want (%s/%d)", rpcErr.ErrorCode, rpcErr.Code, rpcErr.Message, wantErrCode, wantCode)
	}
	return rpcErr
}

func TestOMPStartForkedSessionAndForkSourceToken(t *testing.T) {
	t.Setenv(envHelperMode, "1")

	t.Run("StartForkedSession_cross_worktree_and_plan_mode", func(t *testing.T) {
		parentDir := t.TempDir()
		childDir := t.TempDir()
		parentSessionFile := filepath.Join(parentDir, "parent-session.jsonl")
		logPath := filepath.Join(t.TempDir(), "omp-fork-starter.jsonl")
		sink := newRecordingSink()

		var gateCalled atomic.Bool
		gate := &scriptedApprovalGate{
			fn: func(_ context.Context, req protocol.ApprovalRequest) (protocol.ApprovalResolution, error) {
				gateCalled.Store(true)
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
		starter, ok := drv.(adapter.SessionForkStarter)
		if !ok {
			t.Fatal("OMP Driver does not implement adapter.SessionForkStarter")
		}

		handle, err := starter.StartForkedSession(ctx, adapter.SessionConfig{
			SessionID:       "sess-fork-child-1",
			ForkSourceToken: parentSessionFile,
			WorktreePath:    childDir,
			AccessMode:      protocol.AccessAsk,
			ExtraEnv:        map[string]string{envHelperLog: logPath},
			Sink:            sink,
			Approvals:       gate,
		})
		if err != nil {
			t.Fatalf("StartForkedSession failed: %v", err)
		}
		defer func() { _ = handle.Close() }()

		childToken := handle.(adapter.ResumeTokenProvider).ResumeToken()
		wantChildToken := filepath.Join(childDir, "forked-parent-session.jsonl")
		if childToken != wantChildToken {
			t.Fatalf("forked ResumeToken: got %q, want %q", childToken, wantChildToken)
		}
		if childToken == parentSessionFile {
			t.Fatalf("forked ResumeToken must differ from parent session file %q", parentSessionFile)
		}

		// Execute a turn on the forked child session to confirm it is live and usable.
		if err := handle.StartTurn(ctx, adapter.TurnRequest{
			TurnID: "turn-fork-1",
			Prompt: "[SCENARIO:SIMPLE]",
		}); err != nil {
			t.Fatalf("StartTurn on forked handle failed: %v", err)
		}
		doneEv := sink.waitForEvent(t, protocol.EventTurnCompleted, 5*time.Second)
		if doneEv.Payload.(protocol.TurnCompletedPayload).StopReason != "end_turn" {
			t.Fatalf("unexpected StopReason: %+v", doneEv.Payload)
		}

		// Transition into AccessPlan in-memory: must NOT respawn or re-fork, must preserve childToken,
		// and must enforce read-only plan policy on the existing process.
		if err := handle.SetAccessMode(ctx, protocol.AccessPlan); err != nil {
			t.Fatalf("SetAccessMode(AccessPlan) on forked handle failed: %v", err)
		}
		planUpd := sink.waitForEvent(t, protocol.EventSessionUpdated, 5*time.Second)
		if planUpd.Payload.(protocol.Session).AccessMode != protocol.AccessPlan {
			t.Fatalf("expected AccessPlan in EventSessionUpdated, got %+v", planUpd.Payload)
		}
		if handle.(adapter.ResumeTokenProvider).ResumeToken() != childToken {
			t.Fatalf("ResumeToken changed after AccessPlan transition: got %q, want %q", handle.(adapter.ResumeTokenProvider).ResumeToken(), childToken)
		}

		if err := handle.StartTurn(ctx, adapter.TurnRequest{
			TurnID: "turn-fork-plan-2",
			Prompt: "[SCENARIO:PLAN_POLICY]",
		}); err != nil {
			t.Fatalf("StartTurn in plan mode on forked handle failed: %v", err)
		}
		planDone := sink.waitForEvent(t, protocol.EventTurnCompleted, 5*time.Second)
		if planDone.Payload.(protocol.TurnCompletedPayload).StopReason != "end_turn" {
			t.Fatalf("unexpected plan turn StopReason: %+v", planDone.Payload)
		}
		if gateCalled.Load() {
			t.Fatal("ApprovalGate must not be called when forked handle is in AccessPlan")
		}

		if err := handle.Close(); err != nil {
			t.Fatalf("Close forked handle failed: %v", err)
		}

		records := readHelperRecords(t, logPath)
		if len(records) != 1 {
			t.Fatalf("expected 1 subprocess record (fork spawn with in-memory AccessPlan transition), got %d", len(records))
		}

		if !records[0].CleanEOF {
			t.Fatal("fork subprocess did not exit cleanly on stdin EOF")
		}
		assertArgFlagValue(t, records[0].Args, "--resume", parentSessionFile)
		assertArgFlagValue(t, records[0].Args, "--cwd", childDir)
		assertArgFlagValue(t, records[0].Args, "--approval-mode", "always-ask")
		cmdTypes0 := extractCommandTypes(t, records[0].Commands)
		assertCommandPrefix(t, cmdTypes0, []string{"negotiate_protocol", "set_event_filter", "fork", "get_state"})
		forkCount := 0
		for _, c := range cmdTypes0 {
			if c == "fork" {
				forkCount++
			}
		}
		if forkCount != 1 {
			t.Fatalf("expected exactly 1 fork command, got %d (%v)", forkCount, cmdTypes0)
		}
	})

	t.Run("StartSession_with_ForkSourceToken", func(t *testing.T) {
		parentDir := t.TempDir()
		childDir := t.TempDir()
		parentSessionFile := filepath.Join(parentDir, "origin.jsonl")
		logPath := filepath.Join(t.TempDir(), "omp-start-fork.jsonl")

		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		drv := NewDriver(helperExecutablePath(t))
		handle, err := drv.StartSession(ctx, adapter.SessionConfig{
			SessionID:       "sess-fork-direct",
			ForkSourceToken: parentSessionFile,
			WorktreePath:    childDir,
			ExtraEnv:        map[string]string{envHelperLog: logPath},
		})
		if err != nil {
			t.Fatalf("StartSession(ForkSourceToken) failed: %v", err)
		}

		gotTok := handle.(adapter.ResumeTokenProvider).ResumeToken()
		wantTok := filepath.Join(childDir, "forked-origin.jsonl")
		if gotTok != wantTok {
			t.Fatalf("ResumeToken: got %q, want %q", gotTok, wantTok)
		}

		if err := handle.Close(); err != nil {
			t.Fatalf("Close failed: %v", err)
		}

		records := readHelperRecords(t, logPath)
		if len(records) != 1 || !records[0].CleanEOF {
			t.Fatalf("expected 1 clean subprocess record, got %+v", records)
		}
		assertArgFlagValue(t, records[0].Args, "--resume", parentSessionFile)
		assertArgFlagValue(t, records[0].Args, "--cwd", childDir)
		assertArgFlagValue(t, records[0].Args, "--approval-mode", "always-ask")
		cmdTypes := extractCommandTypes(t, records[0].Commands)
		wantCmds := []string{"negotiate_protocol", "set_event_filter", "fork", "get_state"}
		if len(cmdTypes) != len(wantCmds) {
			t.Fatalf("commands: got %v, want %v", cmdTypes, wantCmds)
		}
		assertCommandPrefix(t, cmdTypes, wantCmds)
	})
}

func TestOMPForkErrorPaths(t *testing.T) {
	t.Setenv(envHelperMode, "1")

	cases := []struct {
		name         string
		forkMode     string
		wantCode     int
		wantErrCode  protocol.ErrorCode
		wantCommands []string
	}{
		{
			name:         "cancelled",
			forkMode:     "cancelled",
			wantCode:     protocol.CodeConflict,
			wantErrCode:  protocol.ErrInvalidRequest,
			wantCommands: []string{"negotiate_protocol", "set_event_filter", "fork"},
		},
		{
			name:         "session_busy",
			forkMode:     "busy",
			wantCode:     protocol.CodeConflict,
			wantErrCode:  protocol.ErrSessionBusy,
			wantCommands: []string{"negotiate_protocol", "set_event_filter", "fork"},
		},
		{
			name:         "same_file",
			forkMode:     "same_file",
			wantCode:     protocol.CodeInternalError,
			wantErrCode:  protocol.ErrInternal,
			wantCommands: []string{"negotiate_protocol", "set_event_filter", "fork", "get_state"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			workDir := t.TempDir()
			parentFile := filepath.Join(workDir, "parent.jsonl")
			logPath := filepath.Join(t.TempDir(), "omp-fork-err-"+tc.name+".jsonl")

			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()

			drv := NewDriver(helperExecutablePath(t))
			starter := drv.(adapter.SessionForkStarter)
			handle, err := starter.StartForkedSession(ctx, adapter.SessionConfig{
				SessionID:       "sess-fork-err-" + tc.name,
				ForkSourceToken: parentFile,
				WorktreePath:    workDir,
				ExtraEnv: map[string]string{
					envHelperLog:      logPath,
					envHelperForkMode: tc.forkMode,
				},
			})
			if handle != nil {
				_ = handle.Close()
				t.Fatalf("expected nil handle on fork error %s", tc.name)
			}

			assertRPCError(t, err, tc.wantCode, tc.wantErrCode)

			records := readHelperRecords(t, logPath)
			if len(records) != 1 {
				t.Fatalf("expected 1 subprocess record, got %d", len(records))
			}
			if !records[0].CleanEOF {
				t.Fatalf("subprocess for %s was not cleanly closed on error", tc.name)
			}
			gotCmds := extractCommandTypes(t, records[0].Commands)
			if len(gotCmds) != len(tc.wantCommands) {
				t.Fatalf("commands for %s: got %v, want %v", tc.name, gotCmds, tc.wantCommands)
			}
			assertCommandPrefix(t, gotCmds, tc.wantCommands)
		})
	}
}

func TestOMPForkValidationErrors(t *testing.T) {
	ctx := context.Background()
	// Intentionally point at a nonexistent binary to verify token validation happens BEFORE binary lookup/spawn.
	nonexistentBin := filepath.Join(t.TempDir(), "does-not-exist-omp")
	drv := NewDriver(nonexistentBin)
	starter := drv.(adapter.SessionForkStarter)

	t.Run("StartSession_both_tokens", func(t *testing.T) {
		_, err := drv.StartSession(ctx, adapter.SessionConfig{
			ResumeToken:     "/tmp/a.jsonl",
			ForkSourceToken: "/tmp/b.jsonl",
		})
		assertRPCError(t, err, protocol.CodeInvalidParams, protocol.ErrInvalidParams)
	})

	t.Run("StartForkedSession_empty_fork_token", func(t *testing.T) {
		_, err := starter.StartForkedSession(ctx, adapter.SessionConfig{
			ForkSourceToken: "   ",
		})
		assertRPCError(t, err, protocol.CodeInvalidParams, protocol.ErrInvalidParams)
	})

	t.Run("StartForkedSession_both_tokens", func(t *testing.T) {
		_, err := starter.StartForkedSession(ctx, adapter.SessionConfig{
			ResumeToken:     "/tmp/a.jsonl",
			ForkSourceToken: "/tmp/b.jsonl",
		})
		assertRPCError(t, err, protocol.CodeInvalidParams, protocol.ErrInvalidParams)
	})

	t.Run("spawnAndHandshake_both_tokens", func(t *testing.T) {
		h := newSessionHandle(nonexistentBin, adapter.SessionConfig{}, protocol.AccessAsk)
		err := h.spawnAndHandshake(ctx, protocol.AccessAsk, "/tmp/a.jsonl", "/tmp/b.jsonl")
		assertRPCError(t, err, protocol.CodeInvalidParams, protocol.ErrInvalidParams)
	})
}

func TestOMPLiveSessionForker(t *testing.T) {
	t.Setenv(envHelperMode, "1")
	parentDir := t.TempDir()
	childDir := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "omp-live-fork.jsonl")
	sink := newRecordingSink()

	gate := &scriptedApprovalGate{
		fn: func(ctx context.Context, _ protocol.ApprovalRequest) (protocol.ApprovalResolution, error) {
			<-ctx.Done()
			return protocol.ApprovalResolution{}, ctx.Err()
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	drv := NewDriver(helperExecutablePath(t))
	handle, err := drv.StartSession(ctx, adapter.SessionConfig{
		SessionID:    "sess-live-parent",
		WorktreePath: parentDir,
		AccessMode:   protocol.AccessAsk,
		ExtraEnv:     map[string]string{envHelperLog: logPath},
		Sink:         sink,
		Approvals:    gate,
	})
	if err != nil {
		t.Fatalf("StartSession parent failed: %v", err)
	}
	defer func() { _ = handle.Close() }()

	parentToken := handle.(adapter.ResumeTokenProvider).ResumeToken()
	if parentToken == "" {
		t.Fatal("expected non-empty parent ResumeToken")
	}

	forker, ok := handle.(adapter.SessionForker)
	if !ok {
		t.Fatal("OMP sessionHandle does not implement adapter.SessionForker")
	}

	// 1. Start a blocking turn and verify ForkSession is rejected with ErrSessionBusy while active.
	if err := handle.StartTurn(ctx, adapter.TurnRequest{
		TurnID: "turn-busy-1",
		Prompt: "[SCENARIO:CANCEL]",
	}); err != nil {
		t.Fatalf("StartTurn busy scenario failed: %v", err)
	}
	_ = sink.waitForEvent(t, protocol.EventApprovalRequested, 5*time.Second)

	if _, err := forker.ForkSession(ctx, childDir); err == nil {
		t.Fatal("expected ForkSession to fail during active turn")
	} else {
		assertRPCError(t, err, protocol.CodeConflict, protocol.ErrSessionBusy)
	}

	// Cancel the active turn and wait until parent returns to idle.
	if err := handle.CancelTurn(ctx, "turn-busy-1"); err != nil {
		t.Fatalf("CancelTurn failed: %v", err)
	}
	_ = sink.waitForEvent(t, protocol.EventTurnCompleted, 5*time.Second)

	// 2. Fork while idle into a different target worktree directory.
	forkedTok, err := forker.ForkSession(ctx, childDir)
	if err != nil {
		t.Fatalf("ForkSession(childDir) failed: %v", err)
	}
	wantForkedTok := filepath.Join(childDir, "forked-"+filepath.Base(parentToken))
	if forkedTok != wantForkedTok {
		t.Fatalf("ForkSession(childDir): got %q, want %q", forkedTok, wantForkedTok)
	}
	if forkedTok == parentToken {
		t.Fatalf("ForkSession returned unchanged parent token %q", parentToken)
	}
	if gotParent := handle.(adapter.ResumeTokenProvider).ResumeToken(); gotParent != parentToken {
		t.Fatalf("parent ResumeToken mutated after ForkSession: got %q, want %q", gotParent, parentToken)
	}

	// 3. Fork while idle with empty targetCwd -> defaults to parent's WorktreePath.
	defaultCwdTok, err := forker.ForkSession(ctx, "")
	if err != nil {
		t.Fatalf("ForkSession(\"\") failed: %v", err)
	}
	wantDefaultCwdTok := filepath.Join(parentDir, "forked-"+filepath.Base(parentToken))
	if defaultCwdTok != wantDefaultCwdTok {
		t.Fatalf("ForkSession(\"\"): got %q, want %q", defaultCwdTok, wantDefaultCwdTok)
	}
	if gotParent := handle.(adapter.ResumeTokenProvider).ResumeToken(); gotParent != parentToken {
		t.Fatalf("parent ResumeToken mutated after second ForkSession: got %q, want %q", gotParent, parentToken)
	}

	// 4. Parent handle must still be able to run turns on its original session!
	if err := handle.StartTurn(ctx, adapter.TurnRequest{
		TurnID: "turn-parent-after-fork",
		Prompt: "[SCENARIO:SIMPLE]",
	}); err != nil {
		t.Fatalf("parent StartTurn after ForkSession failed: %v", err)
	}
	afterEv := sink.waitForEvent(t, protocol.EventTurnCompleted, 5*time.Second)
	if afterEv.Payload.(protocol.TurnCompletedPayload).StopReason != "end_turn" {
		t.Fatalf("expected parent post-fork turn end_turn, got %+v", afterEv.Payload)
	}

	// 5. Verify Close + ForkSession on closed handle returns ErrSessionNotFound.
	if err := handle.Close(); err != nil {
		t.Fatalf("parent Close failed: %v", err)
	}
	if _, err := forker.ForkSession(ctx, childDir); err == nil {
		t.Fatal("expected ForkSession on closed handle to fail")
	} else {
		assertRPCError(t, err, protocol.CodeInvalidRequest, protocol.ErrSessionNotFound)
	}

	// 6. Verify subprocess wire logs: two isolated fork helpers + one untouched parent process!
	records := readHelperRecords(t, logPath)
	if len(records) != 3 {
		t.Fatalf("expected 3 subprocess records (2 fork helpers + 1 parent), got %d", len(records))
	}

	// Helper #1 (childDir)
	if !records[0].CleanEOF {
		t.Fatal("fork helper #1 did not exit via clean stdin EOF")
	}
	assertArgFlagValue(t, records[0].Args, "--resume", parentToken)
	assertArgFlagValue(t, records[0].Args, "--cwd", childDir)
	assertArgFlagValue(t, records[0].Args, "--approval-mode", "always-ask")
	assertCommandPrefix(t, extractCommandTypes(t, records[0].Commands), []string{"negotiate_protocol", "set_event_filter", "fork", "get_state"})

	// Helper #2 (empty targetCwd -> parentDir)
	if !records[1].CleanEOF {
		t.Fatal("fork helper #2 did not exit via clean stdin EOF")
	}
	assertArgFlagValue(t, records[1].Args, "--resume", parentToken)
	assertArgFlagValue(t, records[1].Args, "--cwd", parentDir)
	assertArgFlagValue(t, records[1].Args, "--approval-mode", "always-ask")
	assertCommandPrefix(t, extractCommandTypes(t, records[1].Commands), []string{"negotiate_protocol", "set_event_filter", "fork", "get_state"})

	// Parent subprocess (closed last): must NEVER have received a `fork` command!
	if !records[2].CleanEOF {
		t.Fatal("parent subprocess did not exit via clean stdin EOF")
	}
	assertArgFlagValue(t, records[2].Args, "--approval-mode", "always-ask")
	for _, cmdType := range extractCommandTypes(t, records[2].Commands) {
		if cmdType == "fork" {
			t.Fatalf("parent subprocess must never receive a direct fork command; commands=%v", extractCommandTypes(t, records[2].Commands))
		}
	}
}

func TestOMPSetReasoningEffortSupportedAndUnsupported(t *testing.T) {
	t.Setenv(envHelperMode, "1")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	for _, tc := range []struct {
		name        string
		unsupported bool
		wantEffort  string
	}{
		{name: "supported", unsupported: false, wantEffort: "high"},
		{name: "unsupported_ignored_gracefully", unsupported: true, wantEffort: "max"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			worktreeDir := t.TempDir()
			logPath := filepath.Join(t.TempDir(), "omp-effort.jsonl")
			sink := newRecordingSink()
			extraEnv := map[string]string{envHelperLog: logPath}
			if tc.unsupported {
				extraEnv["SKEIN_TEST_OMP_EFFORT_UNSUPPORTED"] = "1"
			}

			drv := NewDriver(helperExecutablePath(t))
			handle, err := drv.StartSession(ctx, adapter.SessionConfig{
				SessionID:    "sess-effort-" + tc.name,
				WorktreePath: worktreeDir,
				AccessMode:   protocol.AccessAsk,
				ExtraEnv:     extraEnv,
				Sink:         sink,
			})
			if err != nil {
				t.Fatalf("StartSession failed: %v", err)
			}
			defer func() { _ = handle.Close() }()

			setter, ok := handle.(adapter.ReasoningEffortSetter)
			if !ok {
				t.Fatal("omp handle must implement adapter.ReasoningEffortSetter")
			}
			if err := setter.SetReasoningEffort(ctx, tc.wantEffort); err != nil {
				t.Fatalf("SetReasoningEffort(%q) failed: %v", tc.wantEffort, err)
			}
			updEv := sink.waitForEvent(t, protocol.EventSessionUpdated, 5*time.Second)
			if got := updEv.Payload.(protocol.Session).ReasoningEffort; got != tc.wantEffort {
				t.Fatalf("EventSessionUpdated ReasoningEffort = %q, want %q", got, tc.wantEffort)
			}
			if err := handle.Close(); err != nil {
				t.Fatalf("Close: %v", err)
			}

			recs := readHelperRecords(t, logPath)
			if len(recs) != 1 {
				t.Fatalf("expected 1 subprocess record, got %d", len(recs))
			}
			sawCmd := false
			for _, raw := range recs[0].Commands {
				var cmd setThinkingLevelCmd
				if json.Unmarshal(raw, &cmd) == nil && cmd.Type == "set_thinking_level" && cmd.Level == tc.wantEffort {
					sawCmd = true
				}
			}
			if !sawCmd {
				t.Fatalf("expected set_thinking_level(%q) command in helper wire log", tc.wantEffort)
			}
		})
	}
}
