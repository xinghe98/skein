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
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	envHelperMode       = "SKEIN_TEST_OMP_HELPER"
	envHelperLog        = "SKEIN_TEST_OMP_LOG"
	envHelperModelsMode = "SKEIN_TEST_OMP_MODELS_MODE"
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
	PID          int               `json:"pid"`
	Args         []string          `json:"args"`
	PINoTitle    string            `json:"pi_no_title"`
	PeerCredFile string            `json:"peer_cred_file,omitempty"`
	SessionIDEnv string            `json:"session_id_env,omitempty"`
	Commands     []json.RawMessage `json:"commands"`
	UIResponses  []json.RawMessage `json:"ui_responses"`
	CleanEOF     bool              `json:"clean_eof"`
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
		PID:          os.Getpid(),
		Args:         append([]string(nil), args...),
		PINoTitle:    os.Getenv("PI_NO_TITLE"),
		PeerCredFile: os.Getenv("SKEIN_PEER_CRED_FILE"),
		SessionIDEnv: os.Getenv("SKEIN_SESSION_ID"),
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

	if exitSignal := strings.TrimSpace(os.Getenv("SKEIN_TEST_OMP_EXIT_SIGNAL_FILE")); exitSignal != "" {
		go func() {
			for {
				if _, err := os.Stat(exitSignal); err == nil {
					_, _ = fmt.Fprintln(os.Stderr, "simulated abrupt omp subprocess exit")
					os.Exit(1)
				}
				time.Sleep(10 * time.Millisecond)
			}
		}()
	}

	if extSignal := strings.TrimSpace(os.Getenv("SKEIN_TEST_OMP_UNSOLICITED_SIGNAL_FILE")); extSignal != "" {
		go func() {
			for {
				if raw, err := os.ReadFile(extSignal); err == nil {
					if strings.TrimSpace(string(raw)) == "partial" {
						writeOut(map[string]any{
							"type": "message_update",
							"assistantMessageEvent": map[string]any{
								"type":         "text_delta",
								"contentIndex": 0,
								"delta":        "Background extension update.",
							},
						})
						writeOut(map[string]any{
							"type": "message_end",
							"message": map[string]any{
								"role":       "assistant",
								"stopReason": "stop",
								"content":    []map[string]any{{"type": "text", "text": "Background extension update."}},
							},
						})
					}
					return
				}
				time.Sleep(10 * time.Millisecond)
			}
		}()
	}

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

		case "get_available_models":
			switch strings.ToLower(strings.TrimSpace(os.Getenv(envHelperModelsMode))) {
			case "unsupported":
				writeOut(map[string]any{
					"id":      env.ID,
					"type":    "response",
					"command": "get_available_models",
					"success": false,
					"error":   "unknown command: get_available_models",
				})
			case "auth_error":
				writeOut(map[string]any{
					"id":      env.ID,
					"type":    "response",
					"command": "get_available_models",
					"success": false,
					"error": map[string]any{
						"message": "Authentication required: missing API key",
					},
				})
			case "hang":
				time.Sleep(5 * time.Second)
				return 0
			case "chunked":
				resp := map[string]any{
					"id":      env.ID,
					"type":    "response",
					"command": "get_available_models",
					"success": true,
					"data": map[string]any{
						"models": mockOMPAvailableModelsPayload(),
					},
				}
				emitChunkedFrame("models-chunk-1", resp, 128, writeRawLines)
			default:
				writeOut(map[string]any{
					"id":      env.ID,
					"type":    "response",
					"command": "get_available_models",
					"success": true,
					"data": map[string]any{
						"models": mockOMPAvailableModelsPayload(),
					},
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
			if failMsg := strings.TrimSpace(os.Getenv("SKEIN_TEST_OMP_SET_MODEL_FAIL")); failMsg != "" {
				writeOut(map[string]any{
					"id":      env.ID,
					"type":    "response",
					"command": "set_model",
					"success": false,
					"error":   failMsg,
				})
				continue
			}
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

func mockOMPAvailableModelsPayload() []map[string]any {
	return []map[string]any{
		{
			"provider": "anthropic",
			"id":       "claude-opus-4-6",
			"name":     "Claude Opus 4.6",
			"thinking": map[string]any{
				"mode":         "effort",
				"efforts":      []string{"low", "medium", "high", "X-High", "max"},
				"defaultLevel": "high",
			},
		},
		{
			"provider": "openai",
			"id":       "openai/gpt-5",
			"name":     "GPT-5",
		},
		{
			"provider":  "google-gemini",
			"id":        "gemini-2.5-flash",
			"name":      "Gemini 2.5 Flash",
			"reasoning": false,
		},
		{
			"provider":       "xai",
			"id":             "grok-4",
			"name":           "Grok 4",
			"thinkingLevels": []string{"low", "high"},
		},
		{
			"provider": "anthropic",
			"id":       "claude-hidden",
			"name":     "Hidden Claude",
			"hidden":   true,
		},
		{
			"provider":   "openai",
			"id":         "gpt-deprecated",
			"name":       "Deprecated GPT",
			"deprecated": true,
		},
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

	case strings.Contains(promptText, "[SCENARIO:AGENT_END_BEFORE_PROMPT_RESULT]"):
		writeOut(map[string]any{
			"type":      "message_update",
			"messageId": "msg-rpc-agent-end",
			"assistantMessageEvent": map[string]any{
				"type":         "text_delta",
				"contentIndex": 0,
				"delta":        "RPC turn reply",
			},
		})
		writeOut(map[string]any{
			"type":      "message_end",
			"messageId": "msg-rpc-agent-end",
			"message": map[string]any{
				"role":       "assistant",
				"stopReason": "stop",
				"content":    []map[string]any{{"type": "text", "text": "RPC turn reply"}},
			},
		})
		writeOut(map[string]any{
			"type":         "agent_end",
			"willContinue": false,
		})
		writeOut(map[string]any{
			"type":   "extension_ui_request",
			"id":     "ui-marker-after-agent-end",
			"method": "setTitle",
			"title":  "after-agent-end",
		})
		select {
		case <-steerCh:
		case <-time.After(5 * time.Second):
			return
		}
		writeOut(map[string]any{
			"type":           "prompt_result",
			"id":             turnID,
			"agentInvoked":   true,
			"status":         "completed",
			"sessionSettled": false,
		})
		writeOut(map[string]any{
			"type":   "extension_ui_request",
			"id":     "ui-marker-after-prompt-result",
			"method": "setTitle",
			"title":  "after-prompt-result",
		})
		select {
		case <-steerCh:
		case <-time.After(5 * time.Second):
			return
		}
		writeOut(map[string]any{
			"type": "session_settled",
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

	case strings.Contains(promptText, "[SCENARIO:EMPTY_MSGID_MULTI_PART]"):
		// Message #1 (empty messageId) with thinking + text_delta + tool call + message_end.
		writeOut(map[string]any{
			"type": "message_update",
			"assistantMessageEvent": map[string]any{
				"type":         "thinking_delta",
				"contentIndex": 0,
				"delta":        "Planning step...",
			},
		})
		writeOut(map[string]any{
			"type": "message_update",
			"assistantMessageEvent": map[string]any{
				"type":         "text_delta",
				"contentIndex": 1,
				"delta":        "First part",
			},
		})
		// text_end after text_delta MUST NOT duplicate the delta!
		writeOut(map[string]any{
			"type": "message_update",
			"assistantMessageEvent": map[string]any{
				"type":         "text_end",
				"contentIndex": 1,
				"content":      "First part",
			},
		})
		writeOut(map[string]any{
			"type": "message_end",
			"message": map[string]any{
				"role":    "assistant",
				"content": []map[string]any{{"type": "text", "text": "First part"}},
			},
		})
		// Non-assistant message_end must not affect assistant message sequencing.
		writeOut(map[string]any{
			"type": "message_end",
			"message": map[string]any{
				"role": "toolResult",
				"text": "ignored tool result",
			},
		})
		// Message #2 (empty messageId) separated by a tool call -> MUST get fresh ID (turnID-msg-2).
		writeOut(map[string]any{
			"type": "message_update",
			"assistantMessageEvent": map[string]any{
				"type":         "text_end",
				"contentIndex": 0,
				"content":      "Second part via text_end only",
			},
		})
		writeOut(map[string]any{
			"type": "message_end",
			"message": map[string]any{
				"role":    "assistant",
				"content": []map[string]any{},
			},
		})
		writeOut(map[string]any{
			"type":           "prompt_result",
			"id":             turnID,
			"agentInvoked":   true,
			"status":         "completed",
			"sessionSettled": true,
		})

	case strings.Contains(promptText, "[SCENARIO:OUT_OF_ORDER_SETTLED]"):
		writeOut(map[string]any{
			"type": "message_update",
			"assistantMessageEvent": map[string]any{
				"type":         "text_delta",
				"contentIndex": 0,
				"delta":        "Turn 2 empty-id reply",
			},
		})
		writeOut(map[string]any{
			"type": "message_end",
			"message": map[string]any{
				"role":    "assistant",
				"content": []map[string]any{{"type": "text", "text": "Turn 2 empty-id reply"}},
			},
		})
		// Emit session_settled BEFORE prompt_result(sessionSettled: false)!
		writeOut(map[string]any{
			"type": "session_settled",
		})
		writeOut(map[string]any{
			"type":           "prompt_result",
			"id":             turnID,
			"agentInvoked":   true,
			"status":         "completed",
			"sessionSettled": false,
		})

	case strings.Contains(promptText, "[SCENARIO:MESSAGE_END_ERROR]"):
		writeOut(map[string]any{
			"type": "message_end",
			"message": map[string]any{
				"role":         "assistant",
				"stopReason":   "error",
				"errorMessage": "provider overloaded: try again shortly",
				"content":      []map[string]any{},
			},
		})
		writeOut(map[string]any{
			"type":           "prompt_result",
			"id":             turnID,
			"agentInvoked":   true,
			"status":         "completed",
			"sessionSettled": true,
		})

	case strings.Contains(promptText, "[SCENARIO:USAGE_COST_MULTI_MSG]"):
		writeOut(map[string]any{
			"type":      "message_end",
			"messageId": "msg-usage-1",
			"message": map[string]any{
				"role":       "assistant",
				"provider":   "anthropic",
				"model":      "claude-sonnet-4-5",
				"stopReason": "toolUse",
				"content":    []map[string]any{{"type": "text", "text": "Step 1"}},
				"usage": map[string]any{
					"input":      1000,
					"output":     200,
					"cacheRead":  300,
					"cacheWrite": 150,
					"reasoning":  40,
					"cost": map[string]any{
						"input":      0.0030,
						"output":     0.0030,
						"cacheRead":  0.0001,
						"cacheWrite": 0.0005,
						"total":      0.0066,
					},
				},
			},
		})
		writeOut(map[string]any{
			"type":      "message_end",
			"messageId": "msg-usage-2",
			"message": map[string]any{
				"role":       "assistant",
				"provider":   "anthropic",
				"model":      "anthropic/claude-sonnet-4-5",
				"stopReason": "stop",
				"content":    []map[string]any{{"type": "text", "text": "Step 2 done."}},
				"usage": map[string]any{
					"inputTokens":      500,
					"outputTokens":     120,
					"cachedTokens":     600,
					"cacheWriteTokens": 80,
					"reasoningTokens":  25,
					"cost": map[string]any{
						"total": 0.0044,
					},
				},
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
	if !caps.CanSteer || !caps.CanResume ||
		!caps.SupportsThinking || !caps.SupportsApprovals ||
		!caps.SupportsModelSwitch || !caps.SupportsCancel {
		t.Fatalf("expected all 6 OMP capabilities to be true, got %+v", caps)
	}
	if len(info.Models) != 0 {
		t.Fatalf("expected Probe() to return nil/empty Models (no hardcoded lists), got %+v", info.Models)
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

// --- 4. Dynamic Model Discovery (`ModelDiscoverer`) & Live `ModelCatalogObserver` ---

func TestOMPModelDiscovererAndContextFingerprint(t *testing.T) {
	t.Setenv(envHelperMode, "1")
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)
	t.Setenv("USERPROFILE", fakeHome)
	t.Setenv("ANTHROPIC_API_KEY", "sk-ant-test-1")

	ompAgentDir := filepath.Join(fakeHome, ".omp", "agent")
	if err := os.MkdirAll(ompAgentDir, 0o755); err != nil {
		t.Fatal(err)
	}
	modelsJSON := filepath.Join(ompAgentDir, "models.json")
	if err := os.WriteFile(modelsJSON, []byte(`{"version":1}`), 0o600); err != nil {
		t.Fatal(err)
	}

	drv := NewDriver(helperExecutablePath(t))
	disc, ok := drv.(adapter.ModelDiscoverer)
	if !ok {
		t.Fatal("OMP Driver does not implement adapter.ModelDiscoverer")
	}
	if disc.DiscoveryTimeout() != 25*time.Second {
		t.Fatalf("DiscoveryTimeout() = %v, want 25s", disc.DiscoveryTimeout())
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	fp1, err := disc.ContextFingerprint(ctx)
	if err != nil || fp1 == "" {
		t.Fatalf("ContextFingerprint failed: fp=%q err=%v", fp1, err)
	}

	for _, mode := range []string{"", "chunked"} {
		t.Run("mode_"+mode, func(t *testing.T) {
			t.Setenv(envHelperModelsMode, mode)
			res, err := disc.DiscoverModels(ctx)
			if err != nil {
				t.Fatalf("DiscoverModels(mode=%q) failed: %v", mode, err)
			}
			if res.ContextHash != fp1 {
				t.Fatalf("ContextHash = %q, want %q", res.ContextHash, fp1)
			}
			if res.FetchedAt.IsZero() {
				t.Fatal("expected non-zero FetchedAt")
			}

			// Expect 4 visible, non-deprecated models with default `openai/gpt-5` hoisted to index 0!
			if len(res.Models) != 4 {
				t.Fatalf("expected 4 models, got %d: %+v", len(res.Models), res.Models)
			}

			// [0] Hoisted default from get_state (`openai/gpt-5`), provider prefix NOT doubled, inherits get_state thinkingLevels & thinkingLevel!
			m0 := res.Models[0]
			if m0.ID != "openai/gpt-5" || !m0.Default || m0.DisplayName != "GPT-5" || m0.Provider != "OpenAI" || m0.ReasoningEffort != "medium" {
				t.Fatalf("unexpected hoisted default model[0]: %+v", m0)
			}
			if !slices.Equal(m0.Efforts, []string{"off", "low", "medium", "high"}) {
				t.Fatalf("expected fallback thinkingLevels on model[0], got %v", m0.Efforts)
			}

			// [1] Claude Opus 4.6 with normalized `thinking.efforts` ("X-High" -> "xhigh") and `thinking.defaultLevel` ("high")
			m1 := res.Models[1]
			if m1.ID != "anthropic/claude-opus-4-6" || m1.Default || m1.Provider != "Anthropic" || m1.ReasoningEffort != "high" {
				t.Fatalf("unexpected model[1]: %+v", m1)
			}
			if !slices.Equal(m1.Efforts, []string{"low", "medium", "high", "xhigh", "max"}) {
				t.Fatalf("unexpected model[1] efforts: %v", m1.Efforts)
			}

			// [2] Gemini 2.5 Flash with `reasoning: false` -> must NOT inherit get_state thinkingLevels!
			m2 := res.Models[2]
			if m2.ID != "google-gemini/gemini-2.5-flash" || m2.Provider != "Google" || len(m2.Efforts) != 0 {
				t.Fatalf("expected reasoning=false model[2] to have no efforts and Google provider, got %+v", m2)
			}

			// [3] Grok 4 with explicit `thinkingLevels` and `xai` -> `xAI`
			m3 := res.Models[3]
			if m3.ID != "xai/grok-4" || m3.Provider != "xAI" || !slices.Equal(m3.Efforts, []string{"low", "high"}) {
				t.Fatalf("unexpected model[3]: %+v", m3)
			}
		})
	}

	// Editing ~/.omp/agent/models.json must invalidate ContextFingerprint.
	if err := os.WriteFile(modelsJSON, []byte(`{"version":2}`), 0o600); err != nil {
		t.Fatal(err)
	}
	fp2, err := disc.ContextFingerprint(ctx)
	if err != nil || fp2 == fp1 {
		t.Fatalf("expected ContextFingerprint to change after models.json edit: fp1=%q fp2=%q err=%v", fp1, fp2, err)
	}

	// Changing provider API key env must also invalidate ContextFingerprint.
	t.Setenv("ANTHROPIC_API_KEY", "sk-ant-test-2")
	fp3, err := disc.ContextFingerprint(ctx)
	if err != nil || fp3 == fp2 {
		t.Fatalf("expected ContextFingerprint to change after API key env change: fp2=%q fp3=%q err=%v", fp2, fp3, err)
	}
}

func TestOMPModelDiscovererErrorClassifications(t *testing.T) {
	t.Setenv(envHelperMode, "1")
	ctx := context.Background()

	t.Run("missing_executable", func(t *testing.T) {
		drv := NewDriver(filepath.Join(t.TempDir(), "missing-omp.exe")).(adapter.ModelDiscoverer)
		_, err := drv.DiscoverModels(ctx)
		var catErr *adapter.CatalogError
		if !errors.As(err, &catErr) || catErr.Code != adapter.CatalogFailMissingExecutable {
			t.Fatalf("expected CatalogFailMissingExecutable, got %v", err)
		}
	})

	t.Run("auth_required", func(t *testing.T) {
		t.Setenv(envHelperModelsMode, "auth_error")
		drv := NewDriver(helperExecutablePath(t)).(adapter.ModelDiscoverer)
		_, err := drv.DiscoverModels(ctx)
		var catErr *adapter.CatalogError
		if !errors.As(err, &catErr) || catErr.Code != adapter.CatalogFailAuthRequired {
			t.Fatalf("expected CatalogFailAuthRequired, got %v", err)
		}
	})

	t.Run("timeout", func(t *testing.T) {
		t.Setenv(envHelperModelsMode, "hang")
		drv := NewDriver(helperExecutablePath(t)).(adapter.ModelDiscoverer)
		tCtx, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
		defer cancel()
		_, err := drv.DiscoverModels(tCtx)
		var catErr *adapter.CatalogError
		if !errors.As(err, &catErr) || catErr.Code != adapter.CatalogFailTimeout {
			t.Fatalf("expected CatalogFailTimeout, got %v", err)
		}
	})
}

func TestOMPLiveSessionModelCatalogObserver(t *testing.T) {
	t.Setenv(envHelperMode, "1")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	t.Run("populates_models_and_notifies_on_handshake_without_plan_respawn", func(t *testing.T) {
		logPath := filepath.Join(t.TempDir(), "omp-obs.jsonl")
		drv := NewDriver(helperExecutablePath(t))
		handle, err := drv.StartSession(ctx, adapter.SessionConfig{
			SessionID:    "sess-omp-obs",
			WorktreePath: t.TempDir(),
			AccessMode:   protocol.AccessAsk,
			ExtraEnv:     map[string]string{envHelperLog: logPath},
		})
		if err != nil {
			t.Fatalf("StartSession failed: %v", err)
		}
		defer func() { _ = handle.Close() }()

		obs, ok := handle.(adapter.ModelCatalogObserver)
		if !ok {
			t.Fatal("OMP sessionHandle does not implement adapter.ModelCatalogObserver")
		}
		models := obs.DiscoveredModels()
		if len(models) != 4 || models[0].ID != "openai/gpt-5" || !models[0].Default {
			t.Fatalf("expected 4 discovered models with openai/gpt-5 default, got %+v", models)
		}

		// In-memory SetAccessMode(AccessPlan) must NOT respawn the subprocess.
		var respawnNotified atomic.Bool
		obs.SetOnModelsChanged(func([]protocol.ModelInfo) {
			respawnNotified.Store(true)
		})
		if err := handle.SetAccessMode(ctx, protocol.AccessPlan); err != nil {
			t.Fatalf("SetAccessMode(AccessPlan) failed: %v", err)
		}
		if respawnNotified.Load() {
			t.Fatal("SetAccessMode(AccessPlan) must update policy in-memory without respawning omp")
		}
		if err := handle.Close(); err != nil {
			t.Fatalf("Close failed: %v", err)
		}
		if recs := readHelperRecords(t, logPath); len(recs) != 1 || !recs[0].CleanEOF {
			t.Fatalf("expected 1 clean subprocess record across AccessPlan switch, got %+v", recs)
		}

		// Also verify pre-registered SetOnModelsChanged fires during spawnAndHandshake.
		h2 := newSessionHandle(helperExecutablePath(t), adapter.SessionConfig{
			SessionID:    "sess-omp-obs-cb",
			WorktreePath: t.TempDir(),
		}, protocol.AccessAsk)
		var notified []protocol.ModelInfo
		h2.SetOnModelsChanged(func(m []protocol.ModelInfo) {
			notified = m
		})
		if err := h2.spawnAndHandshake(ctx, protocol.AccessAsk, ""); err != nil {
			t.Fatalf("spawnAndHandshake failed: %v", err)
		}
		_ = h2.Close()
		if len(notified) != 4 || notified[0].ID != "openai/gpt-5" {
			t.Fatalf("expected SetOnModelsChanged callback during spawnAndHandshake, got %+v", notified)
		}
	})

	t.Run("unsupported_get_available_models_is_non_fatal", func(t *testing.T) {
		drv := NewDriver(helperExecutablePath(t))
		handle, err := drv.StartSession(ctx, adapter.SessionConfig{
			SessionID:    "sess-omp-obs-unsupported",
			WorktreePath: t.TempDir(),
			AccessMode:   protocol.AccessAsk,
			ExtraEnv: map[string]string{
				envHelperModelsMode: "unsupported",
			},
		})
		if err != nil {
			t.Fatalf("StartSession should succeed when get_available_models is unsupported, got: %v", err)
		}
		defer func() { _ = handle.Close() }()

		obs := handle.(adapter.ModelCatalogObserver)
		if models := obs.DiscoveredModels(); len(models) != 0 {
			t.Fatalf("expected empty DiscoveredModels when unsupported, got %+v", models)
		}
	})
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

func TestOMPCommandDiscovererBuiltinsAndSkills(t *testing.T) {
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)
	t.Setenv("USERPROFILE", fakeHome)

	workDir := t.TempDir()
	wsSkillDir := filepath.Join(workDir, ".omp", "skills", "code-audit")
	if err := os.MkdirAll(wsSkillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsSkillDir, "SKILL.md"), []byte("---\nname: code-audit\ndescription: Audit Go packages for bugs\n---\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	userOmpSkillDir := filepath.Join(fakeHome, ".omp", "agent", "skills", "release-notes")
	if err := os.MkdirAll(userOmpSkillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(userOmpSkillDir, "SKILL.md"), []byte("---\nname: release-notes\ndescription: Draft release changelog\n---\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	userAgentsSkillDir := filepath.Join(fakeHome, ".agents", "skills", "shared-skill")
	if err := os.MkdirAll(userAgentsSkillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(userAgentsSkillDir, "SKILL.md"), []byte("---\nname: shared-skill\ndescription: Cross-agent shared skill\n---\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Non-existent binary override proves DiscoverCommands requires zero subprocess overhead!
	drv := NewDriver(filepath.Join(t.TempDir(), "does-not-exist-omp.exe"))
	disc, ok := drv.(adapter.CommandDiscoverer)
	if !ok {
		t.Fatal("OMP Driver does not implement adapter.CommandDiscoverer")
	}

	cmds, err := disc.DiscoverCommands(context.Background(), workDir)
	if err != nil {
		t.Fatalf("DiscoverCommands failed: %v", err)
	}

	byName := make(map[string]protocol.SlashCommand, len(cmds))
	for _, c := range cmds {
		byName[c.Name] = c
	}

	for _, builtin := range []string{"plan", "compact", "clear", "review", "diff", "model", "help", "undo"} {
		got, ok := byName[builtin]
		if !ok || got.Source != "builtin" || got.Description == "" {
			t.Fatalf("expected builtin OMP command %q, got %+v", builtin, got)
		}
	}
	if got := byName["code-audit"]; got.Source != "skill" || got.Description != "Audit Go packages for bugs" {
		t.Fatalf("expected workspace skill code-audit, got %+v", got)
	}
	if got := byName["release-notes"]; got.Source != "skill" || got.Description != "Draft release changelog" {
		t.Fatalf("expected user ~/.omp/agent/skills release-notes, got %+v", got)
	}
	if got := byName["shared-skill"]; got.Source != "skill" || got.Description != "Cross-agent shared skill" {
		t.Fatalf("expected user ~/.agents/skills shared-skill, got %+v", got)
	}

	// Cancelled context must fail immediately.
	cCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := disc.DiscoverCommands(cCtx, workDir); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestOMPPeerAwarenessAttachmentAndExtraEnv(t *testing.T) {
	// 1. Unit check of formatPromptAndAttachments for peer_awareness.
	formatted, images := formatPromptAndAttachments(t.TempDir(), "Check sibling diff", []protocol.ContextAttachment{
		{
			Kind:    "peer_awareness",
			Content: "<skein_workspace_peers><peer id=\"sess-b\"/></skein_workspace_peers>",
		},
	})
	if len(images) != 0 {
		t.Fatalf("expected 0 images, got %d", len(images))
	}
	if !strings.Contains(formatted, `<context_attachment kind="peer_awareness">`) ||
		!strings.Contains(formatted, `<skein_workspace_peers><peer id="sess-b"/></skein_workspace_peers>`) ||
		!strings.Contains(formatted, "Check sibling diff") {
		t.Fatalf("unexpected OMP peer_awareness prompt formatting: %q", formatted)
	}

	// 2. End-to-end subprocess check verifying ExtraEnv propagation + prompt delivery.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	workDir := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "omp-peer.jsonl")
	credPath := filepath.Join(workDir, "peer.json")
	sink := newRecordingSink()

	drv := NewDriver(helperExecutablePath(t))
	handle, err := drv.StartSession(ctx, adapter.SessionConfig{
		SessionID:    "sess-omp-peer",
		WorktreePath: workDir,
		AccessMode:   protocol.AccessAsk,
		ExtraEnv: map[string]string{
			"":                     "ignored-empty-key",
			envHelperMode:          "1",
			envHelperLog:           logPath,
			"SKEIN_PEER_CRED_FILE": credPath,
			"SKEIN_SESSION_ID":     "sess-omp-peer",
		},
		Sink: sink,
	})
	if err != nil {
		t.Fatalf("StartSession failed: %v", err)
	}
	defer func() { _ = handle.Close() }()

	if err := handle.StartTurn(ctx, adapter.TurnRequest{
		TurnID: "turn-omp-peer",
		Prompt: "Proceed with worker sync",
		Attachments: []protocol.ContextAttachment{
			{
				Kind:    "peer_awareness",
				Content: "<skein_workspace_peers><peer id=\"sess-b\"/></skein_workspace_peers>",
			},
		},
	}); err != nil {
		t.Fatalf("StartTurn failed: %v", err)
	}
	sink.waitForEvent(t, protocol.EventTurnCompleted, 5*time.Second)
	if err := handle.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	recs := readHelperRecords(t, logPath)
	if len(recs) != 1 {
		t.Fatalf("expected 1 subprocess record, got %d", len(recs))
	}
	rec := recs[0]
	if rec.PeerCredFile != credPath || rec.SessionIDEnv != "sess-omp-peer" {
		t.Fatalf("expected peer ExtraEnv propagated to OMP subprocess, got cred=%q session=%q", rec.PeerCredFile, rec.SessionIDEnv)
	}
	foundPrompt := false
	for _, cmdRaw := range rec.Commands {
		var pc struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		}
		if json.Unmarshal(cmdRaw, &pc) == nil && pc.Type == "prompt" {
			if strings.Contains(pc.Message, `<context_attachment kind="peer_awareness">`) &&
				strings.Contains(pc.Message, `<skein_workspace_peers><peer id="sess-b"/></skein_workspace_peers>`) &&
				strings.Contains(pc.Message, "Proceed with worker sync") {
				foundPrompt = true
			}
		}
	}
	if !foundPrompt {
		t.Fatalf("expected peer_awareness XML in OMP prompt command, got %d commands", len(rec.Commands))
	}
}

func TestOMPMultiTurnEmptyMsgIDTextEndErrorAndOutOfOrderSettled(t *testing.T) {
	t.Setenv(envHelperMode, "1")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	sink := newRecordingSink()
	drv := NewDriver(helperExecutablePath(t))
	handle, err := drv.StartSession(ctx, adapter.SessionConfig{
		SessionID:    "sess-omp-regressions",
		WorktreePath: t.TempDir(),
		AccessMode:   protocol.AccessAsk,
		Sink:         sink,
	})
	if err != nil {
		t.Fatalf("StartSession failed: %v", err)
	}
	defer func() { _ = handle.Close() }()

	// Turn 1: empty messageId across two assistant messages + text_end fallback & dedup.
	if err := handle.StartTurn(ctx, adapter.TurnRequest{
		TurnID: "turn-empty-1",
		Prompt: "[SCENARIO:EMPTY_MSGID_MULTI_PART]",
	}); err != nil {
		t.Fatalf("StartTurn #1 failed: %v", err)
	}
	done1 := sink.waitForEvent(t, protocol.EventTurnCompleted, 5*time.Second)
	if done1.TurnID != "turn-empty-1" {
		t.Fatalf("expected turn-empty-1 completion, got %+v", done1)
	}

	// Turn 2: empty messageId again + out-of-order session_settled BEFORE prompt_result(sessionSettled=false).
	if err := handle.StartTurn(ctx, adapter.TurnRequest{
		TurnID: "turn-empty-2",
		Prompt: "[SCENARIO:OUT_OF_ORDER_SETTLED]",
	}); err != nil {
		t.Fatalf("StartTurn #2 failed: %v", err)
	}
	done2 := sink.waitForEvent(t, protocol.EventTurnCompleted, 5*time.Second)
	if done2.TurnID != "turn-empty-2" {
		t.Fatalf("expected turn-empty-2 completion without deadlock, got %+v", done2)
	}

	// Turn 3: empty content message_end with stopReason=error + errorMessage emits EventSessionError.
	if err := handle.StartTurn(ctx, adapter.TurnRequest{
		TurnID: "turn-msg-err-3",
		Prompt: "[SCENARIO:MESSAGE_END_ERROR]",
	}); err != nil {
		t.Fatalf("StartTurn #3 failed: %v", err)
	}
	done3 := sink.waitForEvent(t, protocol.EventTurnCompleted, 5*time.Second)
	if done3.TurnID != "turn-msg-err-3" {
		t.Fatalf("expected turn-msg-err-3 completion, got %+v", done3)
	}

	var (
		deltasByMsg    = map[string][]string{}
		completedByMsg = map[string]string{}
		thoughtIDs     []string
		msgEndErrs     []protocol.SessionErrorPayload
	)
	for _, ev := range sink.snapshot() {
		switch ev.Type {
		case protocol.EventMessageDelta:
			p := ev.Payload.(protocol.MessageDeltaPayload)
			if p.MessageID == "msg-default" {
				t.Fatalf("must never emit static msg-default during an active turn: %+v", ev)
			}
			deltasByMsg[p.MessageID] = append(deltasByMsg[p.MessageID], p.Delta)
		case protocol.EventMessageCompleted:
			p := ev.Payload.(protocol.MessageCompletedPayload)
			if p.MessageID == "msg-default" {
				t.Fatalf("must never emit static msg-default on completion: %+v", ev)
			}
			completedByMsg[p.MessageID] = p.Content
		case protocol.EventThoughtDelta:
			p := ev.Payload.(protocol.ThoughtDeltaPayload)
			thoughtIDs = append(thoughtIDs, p.ThoughtID)
		case protocol.EventSessionError:
			if ev.TurnID == "turn-msg-err-3" {
				msgEndErrs = append(msgEndErrs, ev.Payload.(protocol.SessionErrorPayload))
			}
		}
	}

	// Turn 1 msg-1: text_delta emitted once ("First part"), text_end did NOT duplicate it.
	if got := deltasByMsg["turn-empty-1-msg-1"]; len(got) != 1 || got[0] != "First part" {
		t.Fatalf("turn-empty-1-msg-1 deltas = %q, want [\"First part\"] (no text_end duplication)", got)
	}
	if completedByMsg["turn-empty-1-msg-1"] != "First part" {
		t.Fatalf("turn-empty-1-msg-1 completed = %q, want %q", completedByMsg["turn-empty-1-msg-1"], "First part")
	}

	// Turn 1 msg-2: text_end fallback emitted EventMessageDelta and buffered content for EventMessageCompleted.
	if got := deltasByMsg["turn-empty-1-msg-2"]; len(got) != 1 || got[0] != "Second part via text_end only" {
		t.Fatalf("turn-empty-1-msg-2 deltas = %q, want text_end fallback delta", got)
	}
	if completedByMsg["turn-empty-1-msg-2"] != "Second part via text_end only" {
		t.Fatalf("turn-empty-1-msg-2 completed = %q, want %q", completedByMsg["turn-empty-1-msg-2"], "Second part via text_end only")
	}

	// Turn 2 msg-1: distinct turn-scoped ID.
	if completedByMsg["turn-empty-2-msg-1"] != "Turn 2 empty-id reply" {
		t.Fatalf("turn-empty-2-msg-1 completed = %q, want %q", completedByMsg["turn-empty-2-msg-1"], "Turn 2 empty-id reply")
	}

	// Thought ID derived from turn-scoped msg ID.
	if len(thoughtIDs) == 0 || thoughtIDs[0] != "turn-empty-1-msg-1-th-0" {
		t.Fatalf("expected thought ID turn-empty-1-msg-1-th-0, got %v", thoughtIDs)
	}

	// Turn 3: message_end error emitted recoverable EventSessionError.
	if len(msgEndErrs) != 1 || !msgEndErrs[0].Recoverable || msgEndErrs[0].Error.Message != "provider overloaded: try again shortly" {
		t.Fatalf("expected single recoverable EventSessionError from message_end, got %+v", msgEndErrs)
	}
}

func TestOMPFormatPromptUploadedImages(t *testing.T) {
	workDir := t.TempDir()
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0x00, 0x00, 0x00, 0x0d}
	jpgBytes := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00}
	pngB64 := base64.StdEncoding.EncodeToString(pngBytes)
	jpgB64 := base64.StdEncoding.EncodeToString(jpgBytes)

	msg, images := formatPromptAndAttachments(workDir, "Check mobile images", []protocol.ContextAttachment{
		{
			Kind:    "file",
			Path:    "1000012345", // extensionless MediaStore name with Data URI
			Content: "data:image/png;base64," + pngB64,
		},
		{
			Kind:    "file",
			Path:    "photo.jpg", // clean raw base64
			Content: jpgB64,
		},
	})
	if msg != "Check mobile images" {
		t.Fatalf("formatted prompt = %q, want %q", msg, "Check mobile images")
	}
	if len(images) != 2 {
		t.Fatalf("expected 2 OMP image payloads, got %d: %+v", len(images), images)
	}
	if images[0].MimeType != "image/png" || images[0].Data != pngB64 {
		t.Fatalf("images[0] mismatch: %+v", images[0])
	}
	if images[1].MimeType != "image/jpeg" || images[1].Data != jpgB64 {
		t.Fatalf("images[1] mismatch: %+v", images[1])
	}
}

func TestOMPUsageCacheWriteCostAccumulationAndActiveModel(t *testing.T) {
	// 1. Direct unit checks on ompUsage.toTokenUsage and ompMessage.canonicalModel.
	t.Run("unit_helpers", func(t *testing.T) {
		u, ok := (ompUsage{CacheWrite: 120}).toTokenUsage()
		if !ok || u.CacheWriteTokens != 120 || u.CostUSD != 0 || u.CostSource != "" {
			t.Fatalf("cacheWrite-only toTokenUsage mismatch: u=%+v ok=%v", u, ok)
		}
		uCostOnly, ok := (ompUsage{Cost: &ompUsageCost{Total: 0.0125}}).toTokenUsage()
		if !ok || math.Abs(uCostOnly.CostUSD-0.0125) > 1e-9 || uCostOnly.CostSource != protocol.UsageCostSourceReported {
			t.Fatalf("cost-only toTokenUsage mismatch: u=%+v ok=%v", uCostOnly, ok)
		}
		uZeroCost, ok := (ompUsage{Cost: &ompUsageCost{Total: 0}}).toTokenUsage()
		if ok || uZeroCost.CostUSD != 0 || uZeroCost.CostSource != "" {
			t.Fatalf("zero-cost toTokenUsage should not be present: u=%+v ok=%v", uZeroCost, ok)
		}
		if got := (ompMessage{Provider: "anthropic", Model: "claude-sonnet-4-5"}).canonicalModel(); got != "anthropic/claude-sonnet-4-5" {
			t.Fatalf("canonicalModel(provider+model) = %q", got)
		}
		if got := (ompMessage{Provider: "anthropic", Model: "anthropic/claude-sonnet-4-5"}).canonicalModel(); got != "anthropic/claude-sonnet-4-5" {
			t.Fatalf("canonicalModel(prefixed) = %q", got)
		}
		if got := (ompMessage{Model: "gpt-5"}).canonicalModel(); got != "gpt-5" {
			t.Fatalf("canonicalModel(model-only) = %q", got)
		}
		if got := (ompMessage{Provider: "openrouter", UpstreamModel: "deepseek-r1"}).canonicalModel(); got != "openrouter/deepseek-r1" {
			t.Fatalf("canonicalModel(upstreamModel fallback) = %q", got)
		}
	})

	// 2. End-to-end subprocess check covering multi-message accumulation, CacheWriteTokens,
	// reported CostUSD/CostSource, ActiveModel(), and TurnCompletedPayload.Harness/Model.
	t.Setenv(envHelperMode, "1")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	sink := newRecordingSink()
	drv := NewDriver(helperExecutablePath(t))
	handle, err := drv.StartSession(ctx, adapter.SessionConfig{
		SessionID:    "sess-omp-usage",
		WorktreePath: t.TempDir(),
		AccessMode:   protocol.AccessAsk,
		Sink:         sink,
	})
	if err != nil {
		t.Fatalf("StartSession failed: %v", err)
	}
	defer func() { _ = handle.Close() }()

	amp, ok := handle.(adapter.ActiveModelProvider)
	if !ok {
		t.Fatal("OMP SessionHandle must implement adapter.ActiveModelProvider")
	}
	if got := amp.ActiveModel(); got != "openai/gpt-5" {
		t.Fatalf("initial ActiveModel() = %q, want %q", got, "openai/gpt-5")
	}

	// Turn 1: two message_end frames with CacheWrite/CacheWriteTokens, Cost, and per-message Model.
	if err := handle.StartTurn(ctx, adapter.TurnRequest{
		TurnID: "turn-usage-1",
		Prompt: "[SCENARIO:USAGE_COST_MULTI_MSG]",
	}); err != nil {
		t.Fatalf("Turn 1 StartTurn failed: %v", err)
	}
	done1Ev := sink.waitForEvent(t, protocol.EventTurnCompleted, 5*time.Second)
	done1 := done1Ev.Payload.(protocol.TurnCompletedPayload)
	if done1.Harness != protocol.HarnessOMP {
		t.Fatalf("Turn 1 Harness = %q, want %q", done1.Harness, protocol.HarnessOMP)
	}
	if done1.Model != "anthropic/claude-sonnet-4-5" {
		t.Fatalf("Turn 1 Model = %q, want %q", done1.Model, "anthropic/claude-sonnet-4-5")
	}
	if done1.Usage == nil {
		t.Fatal("Turn 1 expected non-nil Usage")
	}
	if done1.Usage.InputTokens != 1500 ||
		done1.Usage.OutputTokens != 320 ||
		done1.Usage.CachedTokens != 900 ||
		done1.Usage.CacheWriteTokens != 230 ||
		done1.Usage.ReasoningTokens != 65 {
		t.Fatalf("Turn 1 accumulated token usage mismatch: %+v", *done1.Usage)
	}
	if math.Abs(done1.Usage.CostUSD-0.0110) > 1e-9 || done1.Usage.CostSource != protocol.UsageCostSourceReported {
		t.Fatalf("Turn 1 cost mismatch: CostUSD=%v CostSource=%q", done1.Usage.CostUSD, done1.Usage.CostSource)
	}

	// Switch session model and run Turn 2 (no message-level model -> must fall back to h.model).
	if err := handle.SetModel(ctx, "anthropic/claude-opus-4-6"); err != nil {
		t.Fatalf("SetModel failed: %v", err)
	}
	if got := amp.ActiveModel(); got != "anthropic/claude-opus-4-6" {
		t.Fatalf("post-SetModel ActiveModel() = %q, want %q", got, "anthropic/claude-opus-4-6")
	}

	if err := handle.StartTurn(ctx, adapter.TurnRequest{
		TurnID: "turn-usage-2",
		Prompt: "[SCENARIO:SIMPLE]",
	}); err != nil {
		t.Fatalf("Turn 2 StartTurn failed: %v", err)
	}
	done2Ev := sink.waitForEvent(t, protocol.EventTurnCompleted, 5*time.Second)
	done2 := done2Ev.Payload.(protocol.TurnCompletedPayload)
	if done2.TurnID != "turn-usage-2" {
		t.Fatalf("expected turn-usage-2 completion, got %+v", done2)
	}
	if done2.Harness != protocol.HarnessOMP || done2.Model != "anthropic/claude-opus-4-6" {
		t.Fatalf("Turn 2 Harness/Model = (%q, %q), want (%q, %q)", done2.Harness, done2.Model, protocol.HarnessOMP, "anthropic/claude-opus-4-6")
	}
}

func TestOMPInitialModelAndReasoningEffortHandshake(t *testing.T) {
	t.Setenv(envHelperMode, "1")

	t.Run("explicit_model_and_effort_ordered", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		logPath := filepath.Join(t.TempDir(), "omp-init-model-effort.jsonl")
		sink := newRecordingSink()
		drv := NewDriver(helperExecutablePath(t))
		handle, err := drv.StartSession(ctx, adapter.SessionConfig{
			SessionID:       "sess-init-model-1",
			WorktreePath:    t.TempDir(),
			Model:           "anthropic/claude-opus-4-6",
			ReasoningEffort: "high",
			AccessMode:      protocol.AccessAsk,
			ExtraEnv:        map[string]string{envHelperLog: logPath},
			Sink:            sink,
		})
		if err != nil {
			t.Fatalf("StartSession failed: %v", err)
		}
		defer func() { _ = handle.Close() }()

		amp := handle.(adapter.ActiveModelProvider)
		if got := amp.ActiveModel(); got != "anthropic/claude-opus-4-6" {
			t.Fatalf("ActiveModel() = %q, want %q", got, "anthropic/claude-opus-4-6")
		}

		// Run a turn without per-message model override to prove h.model persists into TurnCompleted.
		if err := handle.StartTurn(ctx, adapter.TurnRequest{
			TurnID: "turn-init-model-1",
			Prompt: "[SCENARIO:SIMPLE]",
		}); err != nil {
			t.Fatalf("StartTurn failed: %v", err)
		}
		doneEv := sink.waitForEvent(t, protocol.EventTurnCompleted, 5*time.Second)
		if done := doneEv.Payload.(protocol.TurnCompletedPayload); done.Model != "anthropic/claude-opus-4-6" {
			t.Fatalf("TurnCompleted.Model = %q, want %q", done.Model, "anthropic/claude-opus-4-6")
		}

		if err := handle.Close(); err != nil {
			t.Fatalf("Close failed: %v", err)
		}

		recs := readHelperRecords(t, logPath)
		if len(recs) != 1 || !recs[0].CleanEOF {
			t.Fatalf("expected 1 clean subprocess record, got %+v", recs)
		}

		setModelIdx := -1
		setEffortIdx := -1
		for idx, raw := range recs[0].Commands {
			var head struct {
				Type     string `json:"type"`
				Provider string `json:"provider"`
				ModelID  string `json:"modelId"`
				Level    string `json:"level"`
			}
			if json.Unmarshal(raw, &head) != nil {
				continue
			}
			switch head.Type {
			case "set_model":
				if head.Provider != "anthropic" || head.ModelID != "claude-opus-4-6" {
					t.Fatalf("unexpected set_model payload: %+v", head)
				}
				setModelIdx = idx
			case "set_thinking_level":
				if head.Level != "high" {
					t.Fatalf("unexpected set_thinking_level payload: %+v", head)
				}
				setEffortIdx = idx
			}
		}
		if setModelIdx < 0 {
			t.Fatalf("expected set_model RPC during handshake; commands=%d", len(recs[0].Commands))
		}
		if setEffortIdx < 0 {
			t.Fatalf("expected set_thinking_level RPC during handshake; commands=%d", len(recs[0].Commands))
		}
		if setModelIdx >= setEffortIdx {
			t.Fatalf("expected set_model (idx=%d) strictly before set_thinking_level (idx=%d)", setModelIdx, setEffortIdx)
		}
	})

	t.Run("model_switch_reapplies_effort_matching_previous_default", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		logPath := filepath.Join(t.TempDir(), "omp-init-model-same-effort.jsonl")
		drv := NewDriver(helperExecutablePath(t))
		handle, err := drv.StartSession(ctx, adapter.SessionConfig{
			SessionID:       "sess-init-model-2",
			WorktreePath:    t.TempDir(),
			Model:           "anthropic/claude-opus-4-6",
			ReasoningEffort: "medium", // matches initial openai/gpt-5 default thinkingLevel
			AccessMode:      protocol.AccessAsk,
			ExtraEnv:        map[string]string{envHelperLog: logPath},
		})
		if err != nil {
			t.Fatalf("StartSession failed: %v", err)
		}
		if err := handle.Close(); err != nil {
			t.Fatalf("Close failed: %v", err)
		}

		recs := readHelperRecords(t, logPath)
		if len(recs) != 1 {
			t.Fatalf("expected 1 subprocess record, got %d", len(recs))
		}
		setModelIdx, setEffortIdx := -1, -1
		for idx, raw := range recs[0].Commands {
			var head struct {
				Type  string `json:"type"`
				Level string `json:"level"`
			}
			if json.Unmarshal(raw, &head) != nil {
				continue
			}
			if head.Type == "set_model" {
				setModelIdx = idx
			}
			if head.Type == "set_thinking_level" && head.Level == "medium" {
				setEffortIdx = idx
			}
		}
		if setModelIdx < 0 || setEffortIdx < 0 || setModelIdx >= setEffortIdx {
			t.Fatalf("expected set_model before set_thinking_level(medium), got setModelIdx=%d setEffortIdx=%d", setModelIdx, setEffortIdx)
		}
	})

	t.Run("unprefixed_model_resolved_against_discovered_models", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		logPath := filepath.Join(t.TempDir(), "omp-init-unprefixed.jsonl")
		drv := NewDriver(helperExecutablePath(t))
		handle, err := drv.StartSession(ctx, adapter.SessionConfig{
			SessionID:       "sess-init-model-3",
			WorktreePath:    t.TempDir(),
			Model:           "claude-opus-4-6",
			ReasoningEffort: "low",
			AccessMode:      protocol.AccessAsk,
			ExtraEnv:        map[string]string{envHelperLog: logPath},
		})
		if err != nil {
			t.Fatalf("StartSession failed: %v", err)
		}
		if got := handle.(adapter.ActiveModelProvider).ActiveModel(); got != "anthropic/claude-opus-4-6" {
			t.Fatalf("ActiveModel() = %q, want %q", got, "anthropic/claude-opus-4-6")
		}
		if err := handle.Close(); err != nil {
			t.Fatalf("Close failed: %v", err)
		}

		recs := readHelperRecords(t, logPath)
		if len(recs) != 1 {
			t.Fatalf("expected 1 subprocess record, got %d", len(recs))
		}
		setModelIdx, setEffortIdx := -1, -1
		for idx, raw := range recs[0].Commands {
			var head struct {
				Type     string `json:"type"`
				Provider string `json:"provider"`
				ModelID  string `json:"modelId"`
				Level    string `json:"level"`
			}
			if json.Unmarshal(raw, &head) != nil {
				continue
			}
			if head.Type == "set_model" && head.Provider == "anthropic" && head.ModelID == "claude-opus-4-6" {
				setModelIdx = idx
			}
			if head.Type == "set_thinking_level" && head.Level == "low" {
				setEffortIdx = idx
			}
		}
		if setModelIdx < 0 || setEffortIdx < 0 || setModelIdx >= setEffortIdx {
			t.Fatalf("expected resolved set_model(anthropic/claude-opus-4-6) before set_thinking_level(low), got setModelIdx=%d setEffortIdx=%d", setModelIdx, setEffortIdx)
		}
	})

	t.Run("matching_state_model_skips_redundant_set_model", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		for _, reqModel := range []string{"openai/gpt-5", "OPENAI/GPT-5", "gpt-5"} {
			logPath := filepath.Join(t.TempDir(), "omp-init-match.jsonl")
			drv := NewDriver(helperExecutablePath(t))
			handle, err := drv.StartSession(ctx, adapter.SessionConfig{
				SessionID:    "sess-init-match-" + reqModel,
				WorktreePath: t.TempDir(),
				Model:        reqModel,
				AccessMode:   protocol.AccessAsk,
				ExtraEnv:     map[string]string{envHelperLog: logPath},
			})
			if err != nil {
				t.Fatalf("StartSession(%q) failed: %v", reqModel, err)
			}
			if got := handle.(adapter.ActiveModelProvider).ActiveModel(); got != "openai/gpt-5" {
				t.Fatalf("ActiveModel(%q) = %q, want %q", reqModel, got, "openai/gpt-5")
			}
			if err := handle.Close(); err != nil {
				t.Fatalf("Close(%q) failed: %v", reqModel, err)
			}

			recs := readHelperRecords(t, logPath)
			if len(recs) != 1 {
				t.Fatalf("expected 1 subprocess record for %q, got %d", reqModel, len(recs))
			}
			for _, raw := range recs[0].Commands {
				var head struct {
					Type string `json:"type"`
				}
				if json.Unmarshal(raw, &head) == nil && head.Type == "set_model" {
					t.Fatalf("did not expect redundant set_model when requested model %q already matches state", reqModel)
				}
			}
		}
	})

	t.Run("set_model_rpc_failure_aborts_handshake_cleanly", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		logPath := filepath.Join(t.TempDir(), "omp-init-model-fail.jsonl")
		drv := NewDriver(helperExecutablePath(t))
		_, err := drv.StartSession(ctx, adapter.SessionConfig{
			SessionID:       "sess-init-model-fail",
			WorktreePath:    t.TempDir(),
			Model:           "anthropic/claude-opus-4-6",
			ReasoningEffort: "high",
			AccessMode:      protocol.AccessAsk,
			ExtraEnv: map[string]string{
				envHelperLog:                  logPath,
				"SKEIN_TEST_OMP_SET_MODEL_FAIL": "model anthropic/claude-opus-4-6 not available",
			},
		})
		if err == nil {
			t.Fatal("expected StartSession to fail when set_model RPC returns an error")
		}
		var rpcErr *protocol.RPCError
		if !errors.As(err, &rpcErr) {
			t.Fatalf("expected *protocol.RPCError, got %T: %v", err, err)
		}
		if !strings.Contains(rpcErr.Message, "set_model") || !strings.Contains(rpcErr.Message, "not available") {
			t.Fatalf("expected descriptive set_model failure message, got %q", rpcErr.Message)
		}

		recs := readHelperRecords(t, logPath)
		if len(recs) != 1 || !recs[0].CleanEOF {
			t.Fatalf("expected failed handshake to cleanly shut down subprocess, got %+v", recs)
		}
		for _, raw := range recs[0].Commands {
			var head struct {
				Type string `json:"type"`
			}
			if json.Unmarshal(raw, &head) == nil && head.Type == "set_thinking_level" {
				t.Fatal("set_thinking_level must not be sent after set_model fails")
			}
		}
	})

	t.Run("unresolvable_unprefixed_model_fails_handshake", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		logPath := filepath.Join(t.TempDir(), "omp-init-model-invalid.jsonl")
		drv := NewDriver(helperExecutablePath(t))
		_, err := drv.StartSession(ctx, adapter.SessionConfig{
			SessionID:    "sess-init-model-invalid",
			WorktreePath: t.TempDir(),
			Model:        "nonexistent-model-without-provider",
			AccessMode:   protocol.AccessAsk,
			ExtraEnv:     map[string]string{envHelperLog: logPath},
		})
		assertRPCError(t, err, protocol.CodeInvalidParams, protocol.ErrInvalidParams)

		recs := readHelperRecords(t, logPath)
		if len(recs) != 1 || !recs[0].CleanEOF {
			t.Fatalf("expected clean subprocess shutdown on invalid initial model, got %+v", recs)
		}
	})
}

func TestOMPIdleSubprocessExitTransitionsToStoppedWithoutError(t *testing.T) {
	t.Setenv(envHelperMode, "1")

	t.Run("idle_exit_emits_stopped_without_error", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		logPath := filepath.Join(t.TempDir(), "omp-idle-exit.jsonl")
		signalPath := filepath.Join(t.TempDir(), "exit-now")
		sink := newRecordingSink()
		drv := NewDriver(helperExecutablePath(t))

		handle, err := drv.StartSession(ctx, adapter.SessionConfig{
			SessionID:    "sess-omp-idle-exit",
			WorktreePath: t.TempDir(),
			AccessMode:   protocol.AccessAsk,
			Sink:         sink,
			ExtraEnv: map[string]string{
				envHelperLog:                     logPath,
				"SKEIN_TEST_OMP_EXIT_SIGNAL_FILE": signalPath,
			},
		})
		if err != nil {
			t.Fatalf("StartSession failed: %v", err)
		}
		defer func() { _ = handle.Close() }()

		// Trigger unexpected subprocess exit while the session is completely idle.
		if err := os.WriteFile(signalPath, []byte("exit"), 0o600); err != nil {
			t.Fatalf("write exit signal file: %v", err)
		}

		var stoppedSnap *protocol.Session
		deadline := time.After(5 * time.Second)
		for stoppedSnap == nil {
			select {
			case ev := <-sink.notify:
				if ev.Type == protocol.EventSessionError {
					t.Fatalf("idle OMP subprocess exit must NOT emit EventSessionError, got: %+v", ev.Payload)
				}
				if ev.Type == protocol.EventSessionUpdated {
					if snap, ok := ev.Payload.(protocol.Session); ok && snap.Status == protocol.SessionStopped {
						cp := snap
						stoppedSnap = &cp
					}
				}
			case <-deadline:
				t.Fatalf("timed out waiting for EventSessionUpdated(SessionStopped); events=%+v", sink.snapshot())
			}
		}

		if stoppedSnap.ID != "sess-omp-idle-exit" || stoppedSnap.Harness != protocol.HarnessOMP {
			t.Fatalf("unexpected stopped session snapshot: %+v", *stoppedSnap)
		}
		for _, ev := range sink.snapshot() {
			if ev.Type == protocol.EventSessionError {
				t.Fatalf("idle OMP subprocess exit emitted unexpected EventSessionError: %+v", ev.Payload)
			}
		}

		// Subsequent StartTurn fails cleanly rather than hanging.
		turnErr := handle.StartTurn(ctx, adapter.TurnRequest{TurnID: "after-idle-exit", Prompt: "hello"})
		assertRPCError(t, turnErr, protocol.CodeInvalidRequest, protocol.ErrSessionNotFound)
	})

	t.Run("active_turn_exit_still_emits_session_error", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		logPath := filepath.Join(t.TempDir(), "omp-active-crash.jsonl")
		signalPath := filepath.Join(t.TempDir(), "crash-now")
		sink := newRecordingSink()
		gate := &scriptedApprovalGate{
			fn: func(reqCtx context.Context, _ protocol.ApprovalRequest) (protocol.ApprovalResolution, error) {
				<-reqCtx.Done()
				return protocol.ApprovalResolution{}, reqCtx.Err()
			},
		}
		drv := NewDriver(helperExecutablePath(t))

		handle, err := drv.StartSession(ctx, adapter.SessionConfig{
			SessionID:    "sess-omp-active-crash",
			WorktreePath: t.TempDir(),
			AccessMode:   protocol.AccessAsk,
			Sink:         sink,
			Approvals:    gate,
			ExtraEnv: map[string]string{
				envHelperLog:                     logPath,
				"SKEIN_TEST_OMP_EXIT_SIGNAL_FILE": signalPath,
			},
		})
		if err != nil {
			t.Fatalf("StartSession failed: %v", err)
		}
		defer func() { _ = handle.Close() }()

		if err := handle.StartTurn(ctx, adapter.TurnRequest{
			TurnID: "turn-omp-crash",
			Prompt: "[SCENARIO:CANCEL]",
		}); err != nil {
			t.Fatalf("StartTurn failed: %v", err)
		}
		_ = sink.waitForEvent(t, protocol.EventApprovalRequested, 5*time.Second)

		if err := os.WriteFile(signalPath, []byte("crash"), 0o600); err != nil {
			t.Fatalf("write crash signal file: %v", err)
		}

		errEv := sink.waitForEvent(t, protocol.EventSessionError, 5*time.Second)
		errPayload := errEv.Payload.(protocol.SessionErrorPayload)
		if errPayload.Recoverable {
			t.Fatalf("expected Recoverable == false on mid-turn OMP crash, got %+v", errPayload)
		}
		doneEv := sink.waitForEvent(t, protocol.EventTurnCompleted, 5*time.Second)
		donePayload := doneEv.Payload.(protocol.TurnCompletedPayload)
		if donePayload.StopReason != "error" || donePayload.TurnID != "turn-omp-crash" {
			t.Fatalf("expected error TurnCompletedPayload for turn-omp-crash, got %+v", donePayload)
		}
	})
}

func TestOMPUnsolicitedExtensionTurns(t *testing.T) {
	mustDispatch := func(t *testing.T, p *ompProc, frame any) {
		t.Helper()
		raw, err := json.Marshal(frame)
		if err != nil {
			t.Fatalf("marshal frame: %v", err)
		}
		p.dispatchFrame(raw)
	}

	t.Run("agent_end_will_continue_and_trailing_session_settled", func(t *testing.T) {
		sink := newRecordingSink()
		h := newSessionHandle("mock-omp", adapter.SessionConfig{
			SessionID:    "sess-unsolicited-a",
			WorktreePath: t.TempDir(),
			Model:        "openai/gpt-5",
			Sink:         sink,
		}, protocol.AccessAsk)
		h.discoveredModels = []protocol.ModelInfo{
			{ID: "anthropic/claude-sonnet-4-5", ContextWindow: 200000},
		}
		p := &ompProc{parent: h}

		// Phase 1: message_update + tool_execution_start/end + message_end (usage & empty messageId) + agent_end(willContinue: true).
		mustDispatch(t, p, map[string]any{
			"type": "message_update",
			"assistantMessageEvent": map[string]any{
				"type":         "text_delta",
				"contentIndex": 0,
				"delta":        "Checking background task...",
			},
		})
		mustDispatch(t, p, map[string]any{
			"type":       "tool_execution_start",
			"toolCallId": "tc-ext-1",
			"toolName":   "bash",
			"args":       map[string]any{"command": "git status"},
			"intent":     "Inspect status",
		})
		mustDispatch(t, p, map[string]any{
			"type":       "tool_execution_end",
			"toolCallId": "tc-ext-1",
			"toolName":   "bash",
			"result": map[string]any{
				"content": []map[string]any{{"type": "text", "text": "clean\n"}},
			},
			"isError": false,
		})
		mustDispatch(t, p, map[string]any{
			"type": "message_end",
			"message": map[string]any{
				"role":       "assistant",
				"provider":   "anthropic",
				"model":      "claude-sonnet-4-5",
				"stopReason": "toolUse",
				"content":    []map[string]any{{"type": "text", "text": "Checking background task..."}},
				"usage": map[string]any{
					"input":      400,
					"output":     80,
					"cacheRead":  100,
					"cacheWrite": 20,
					"reasoning":  10,
					"cost":       map[string]any{"total": 0.0020},
				},
			},
		})
		mustDispatch(t, p, map[string]any{
			"type":         "agent_end",
			"willContinue": true,
		})

		// Must NOT complete yet on willContinue: true.
		if got := h.sessionSnapshot().Status; got != protocol.SessionRunning {
			t.Fatalf("status after agent_end(willContinue=true) = %q, want %q", got, protocol.SessionRunning)
		}
		for _, ev := range sink.snapshot() {
			if ev.Type == protocol.EventTurnCompleted {
				t.Fatalf("unexpected EventTurnCompleted after agent_end(willContinue=true): %+v", ev)
			}
		}

		// Phase 2: second assistant message + agent_end(willContinue: false) + trailing session_settled.
		mustDispatch(t, p, map[string]any{
			"type": "message_update",
			"assistantMessageEvent": map[string]any{
				"type":         "text_delta",
				"contentIndex": 0,
				"delta":        "All done.",
			},
		})
		mustDispatch(t, p, map[string]any{
			"type": "message_end",
			"message": map[string]any{
				"role":       "assistant",
				"provider":   "anthropic",
				"model":      "claude-sonnet-4-5",
				"stopReason": "stop",
				"content":    []map[string]any{{"type": "text", "text": "All done."}},
				"usage": map[string]any{
					"input":      600,
					"output":     120,
					"cacheRead":  200,
					"cacheWrite": 30,
					"reasoning":  15,
					"cost":       map[string]any{"total": 0.0030},
				},
			},
		})
		mustDispatch(t, p, map[string]any{
			"type":         "agent_end",
			"willContinue": false,
		})
		mustDispatch(t, p, map[string]any{
			"type": "session_settled",
		})

		events := sink.snapshot()
		var (
			extTurnID        string
			turnStartedCount int
			completedTurns   []protocol.TurnCompletedPayload
			completedMsgIDs  []string
			sawToolDoneTitle string
		)
		for _, ev := range events {
			switch ev.Type {
			case protocol.EventTurnStarted:
				turnStartedCount++
			case protocol.EventMessageDelta:
				pl := ev.Payload.(protocol.MessageDeltaPayload)
				if pl.MessageID == "msg-default" {
					t.Fatalf("unsolicited turn emitted static msg-default: %+v", ev)
				}
				if extTurnID == "" {
					extTurnID = ev.TurnID
				} else if ev.TurnID != extTurnID {
					t.Fatalf("EventMessageDelta TurnID = %q, want %q", ev.TurnID, extTurnID)
				}
			case protocol.EventMessageCompleted:
				pl := ev.Payload.(protocol.MessageCompletedPayload)
				if pl.MessageID == "msg-default" {
					t.Fatalf("unsolicited turn completed with static msg-default: %+v", ev)
				}
				completedMsgIDs = append(completedMsgIDs, pl.MessageID)
				if ev.TurnID != extTurnID {
					t.Fatalf("EventMessageCompleted TurnID = %q, want %q", ev.TurnID, extTurnID)
				}
			case protocol.EventToolCallStarted, protocol.EventToolCallUpdated:
				if ev.TurnID != extTurnID {
					t.Fatalf("tool event %q TurnID = %q, want %q", ev.Type, ev.TurnID, extTurnID)
				}
			case protocol.EventWorkLogEntry:
				if ev.TurnID != extTurnID {
					t.Fatalf("EventWorkLogEntry TurnID = %q, want %q", ev.TurnID, extTurnID)
				}
				wl := ev.Payload.(protocol.WorkLogPayload)
				if wl.EntryID == "tc-ext-1" && wl.Status == "done" {
					sawToolDoneTitle = wl.Title
				}
			case protocol.EventTurnCompleted:
				pl := ev.Payload.(protocol.TurnCompletedPayload)
				if ev.TurnID != extTurnID || pl.TurnID != extTurnID {
					t.Fatalf("EventTurnCompleted TurnID mismatch: ev=%q payload=%q want=%q", ev.TurnID, pl.TurnID, extTurnID)
				}
				completedTurns = append(completedTurns, pl)
			}
		}

		if turnStartedCount != 0 {
			t.Fatalf("expected 0 EventTurnStarted for unsolicited turn, got %d", turnStartedCount)
		}
		if !strings.HasPrefix(extTurnID, "ext-turn-") {
			t.Fatalf("expected ext-turn-* TurnID, got %q", extTurnID)
		}
		if len(completedMsgIDs) != 2 || completedMsgIDs[0] == completedMsgIDs[1] {
			t.Fatalf("expected 2 distinct assistant message IDs, got %v", completedMsgIDs)
		}
		if sawToolDoneTitle != "Inspect status" {
			t.Fatalf("expected completed worklog entry to preserve tool intent %q (matched activeTools), got %q", "Inspect status", sawToolDoneTitle)
		}
		if len(completedTurns) != 1 {
			t.Fatalf("expected exactly 1 EventTurnCompleted across agent_end + session_settled, got %d: %+v", len(completedTurns), completedTurns)
		}
		done := completedTurns[0]
		if done.StopReason != "end_turn" || done.Harness != protocol.HarnessOMP || done.Model != "anthropic/claude-sonnet-4-5" {
			t.Fatalf("unexpected TurnCompletedPayload metadata: %+v", done)
		}
		if done.Usage == nil {
			t.Fatal("expected non-nil Usage on unsolicited EventTurnCompleted")
		}
		wantCtxToks := protocol.EffectiveTotalTokens(protocol.HarnessOMP, protocol.TokenUsage{
			InputTokens:      600,
			OutputTokens:     120,
			CachedTokens:     200,
			CacheWriteTokens: 30,
			ReasoningTokens:  15,
		})
		if done.Usage.InputTokens != 1000 ||
			done.Usage.OutputTokens != 200 ||
			done.Usage.CachedTokens != 300 ||
			done.Usage.CacheWriteTokens != 50 ||
			done.Usage.ReasoningTokens != 25 ||
			done.Usage.ContextWindow != 200000 ||
			done.Usage.ContextTokens != wantCtxToks ||
			math.Abs(done.Usage.CostUSD-0.0050) > 1e-9 ||
			done.Usage.CostSource != protocol.UsageCostSourceReported {
			t.Fatalf("unexpected accumulated unsolicited Usage: %+v (want ContextTokens=%d)", *done.Usage, wantCtxToks)
		}
		if got := h.sessionSnapshot().Status; got != protocol.SessionIdle {
			t.Fatalf("final handle status = %q, want %q", got, protocol.SessionIdle)
		}
	})

	t.Run("session_settled_alone_completes_unsolicited_turn", func(t *testing.T) {
		sink := newRecordingSink()
		h := newSessionHandle("mock-omp", adapter.SessionConfig{
			SessionID:    "sess-unsolicited-b",
			WorktreePath: t.TempDir(),
			Model:        "openai/gpt-5",
			Sink:         sink,
		}, protocol.AccessAsk)
		p := &ompProc{parent: h}

		mustDispatch(t, p, map[string]any{
			"type": "message_update",
			"assistantMessageEvent": map[string]any{
				"type":         "text_delta",
				"contentIndex": 0,
				"delta":        "Settled without agent_end.",
			},
		})
		mustDispatch(t, p, map[string]any{
			"type": "message_end",
			"message": map[string]any{
				"role":       "assistant",
				"stopReason": "stop",
				"content":    []map[string]any{{"type": "text", "text": "Settled without agent_end."}},
			},
		})
		if got := h.sessionSnapshot().Status; got != protocol.SessionRunning {
			t.Fatalf("status before session_settled = %q, want %q", got, protocol.SessionRunning)
		}
		mustDispatch(t, p, map[string]any{
			"type": "session_settled",
		})

		var completed []protocol.TurnCompletedPayload
		for _, ev := range sink.snapshot() {
			if ev.Type == protocol.EventTurnStarted {
				t.Fatalf("unexpected EventTurnStarted: %+v", ev)
			}
			if ev.Type == protocol.EventTurnCompleted {
				completed = append(completed, ev.Payload.(protocol.TurnCompletedPayload))
			}
		}
		if len(completed) != 1 || !strings.HasPrefix(completed[0].TurnID, "ext-turn-") || completed[0].StopReason != "end_turn" {
			t.Fatalf("expected single ext-turn-* end_turn completion, got %+v", completed)
		}
		if got := h.sessionSnapshot().Status; got != protocol.SessionIdle {
			t.Fatalf("status after session_settled = %q, want %q", got, protocol.SessionIdle)
		}
	})

	t.Run("non_assistant_and_ignored_frames_never_spawn_ghost_turn", func(t *testing.T) {
		sink := newRecordingSink()
		h := newSessionHandle("mock-omp", adapter.SessionConfig{
			SessionID:    "sess-unsolicited-c",
			WorktreePath: t.TempDir(),
			Sink:         sink,
		}, protocol.AccessAsk)
		p := &ompProc{parent: h}

		mustDispatch(t, p, map[string]any{
			"type": "message_end",
			"message": map[string]any{
				"role": "custom",
				"text": "extension notification",
			},
		})
		mustDispatch(t, p, map[string]any{
			"type": "message_end",
			"message": map[string]any{
				"role": "user",
				"text": "injected user message",
			},
		})
		mustDispatch(t, p, map[string]any{
			"type": "message_update",
			"assistantMessageEvent": map[string]any{
				"type":         "text_start",
				"contentIndex": 0,
			},
		})
		mustDispatch(t, p, map[string]any{
			"type": "message_update",
			"assistantMessageEvent": map[string]any{
				"type":         "text_delta",
				"contentIndex": 0,
				"delta":        "",
			},
		})
		mustDispatch(t, p, map[string]any{
			"type": "message_update",
			"assistantMessageEvent": map[string]any{
				"type":         "text_end",
				"contentIndex": 0,
				"content":      "",
			},
		})
		mustDispatch(t, p, map[string]any{
			"type": "message_update",
			"assistantMessageEvent": map[string]any{
				"type": "done",
			},
		})
		mustDispatch(t, p, map[string]any{
			"type":         "agent_end",
			"willContinue": false,
		})
		mustDispatch(t, p, map[string]any{
			"type": "session_settled",
		})

		if events := sink.snapshot(); len(events) != 0 {
			t.Fatalf("expected 0 events for ignored/non-assistant frames on idle session, got %+v", events)
		}
		h.mu.Lock()
		unsolicited := h.unsolicitedTurn
		status := h.status
		h.mu.Unlock()
		if unsolicited != nil {
			t.Fatalf("expected nil unsolicitedTurn, got %+v", unsolicited)
		}
		if status != protocol.SessionIdle {
			t.Fatalf("status = %q, want %q", status, protocol.SessionIdle)
		}
	})

	t.Run("active_rpc_turn_ignores_agent_end_before_prompt_result", func(t *testing.T) {
		t.Setenv(envHelperMode, "1")
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		sink := newRecordingSink()
		drv := NewDriver(helperExecutablePath(t))
		handle, err := drv.StartSession(ctx, adapter.SessionConfig{
			SessionID:    "sess-unsolicited-d",
			WorktreePath: t.TempDir(),
			AccessMode:   protocol.AccessAsk,
			Sink:         sink,
		})
		if err != nil {
			t.Fatalf("StartSession failed: %v", err)
		}
		defer func() { _ = handle.Close() }()

		waitForTitle := func(wantTitle string) {
			t.Helper()
			deadline := time.After(5 * time.Second)
			for {
				select {
				case ev := <-sink.notify:
					if ev.Type == protocol.EventSessionUpdated {
						if sess, ok := ev.Payload.(protocol.Session); ok && sess.Title == wantTitle {
							return
						}
					}
				case <-deadline:
					t.Fatalf("timed out waiting for marker title %q; events=%+v", wantTitle, sink.snapshot())
				}
			}
		}

		if err := handle.StartTurn(ctx, adapter.TurnRequest{
			TurnID: "turn-rpc-agent-end",
			Prompt: "[SCENARIO:AGENT_END_BEFORE_PROMPT_RESULT]",
		}); err != nil {
			t.Fatalf("StartTurn failed: %v", err)
		}

		// Wait until agent_end{willContinue: false} has been processed.
		waitForTitle("after-agent-end")
		for _, ev := range sink.snapshot() {
			if ev.Type == protocol.EventTurnCompleted {
				t.Fatalf("agent_end prematurely completed active RPC turn: %+v", ev)
			}
		}
		if got := handle.(*sessionHandle).sessionSnapshot().Status; got != protocol.SessionRunning {
			t.Fatalf("status after agent_end during active RPC turn = %q, want %q", got, protocol.SessionRunning)
		}

		// Unblock prompt_result(sessionSettled: false); SteerTurn also confirms activeTurn is still live.
		if err := handle.SteerTurn(ctx, adapter.SteerRequest{
			TurnID:      "turn-rpc-agent-end",
			Instruction: "proceed-to-prompt-result",
		}); err != nil {
			t.Fatalf("SteerTurn #1 failed: %v", err)
		}

		// Wait until prompt_result(sessionSettled: false) has been processed.
		waitForTitle("after-prompt-result")
		for _, ev := range sink.snapshot() {
			if ev.Type == protocol.EventTurnCompleted {
				t.Fatalf("prompt_result(sessionSettled=false) completed before session_settled: %+v", ev)
			}
		}

		// Unblock session_settled.
		if err := handle.SteerTurn(ctx, adapter.SteerRequest{
			TurnID:      "turn-rpc-agent-end",
			Instruction: "proceed-to-session-settled",
		}); err != nil {
			t.Fatalf("SteerTurn #2 failed: %v", err)
		}

		doneEv := sink.waitForEvent(t, protocol.EventTurnCompleted, 5*time.Second)
		done := doneEv.Payload.(protocol.TurnCompletedPayload)
		if done.TurnID != "turn-rpc-agent-end" || done.StopReason != "end_turn" {
			t.Fatalf("unexpected TurnCompletedPayload: %+v", done)
		}
		if got := handle.(*sessionHandle).sessionSnapshot().Status; got != protocol.SessionIdle {
			t.Fatalf("final status = %q, want %q", got, protocol.SessionIdle)
		}
	})

	t.Run("start_turn_flushes_in_progress_unsolicited_turn_first", func(t *testing.T) {
		t.Setenv(envHelperMode, "1")
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		signalPath := filepath.Join(t.TempDir(), "unsolicited-trigger")
		sink := newRecordingSink()
		drv := NewDriver(helperExecutablePath(t))
		handle, err := drv.StartSession(ctx, adapter.SessionConfig{
			SessionID:    "sess-unsolicited-e",
			WorktreePath: t.TempDir(),
			AccessMode:   protocol.AccessAsk,
			Sink:         sink,
			ExtraEnv: map[string]string{
				"SKEIN_TEST_OMP_UNSOLICITED_SIGNAL_FILE": signalPath,
			},
		})
		if err != nil {
			t.Fatalf("StartSession failed: %v", err)
		}
		defer func() { _ = handle.Close() }()

		// Trigger an unsolicited turn that does NOT emit agent_end or session_settled.
		if err := os.WriteFile(signalPath, []byte("partial"), 0o600); err != nil {
			t.Fatalf("write unsolicited trigger: %v", err)
		}

		extMsgEv := sink.waitForEvent(t, protocol.EventMessageCompleted, 5*time.Second)
		extTurnID := extMsgEv.TurnID
		if !strings.HasPrefix(extTurnID, "ext-turn-") {
			t.Fatalf("expected unsolicited ext-turn-* TurnID, got %q", extTurnID)
		}
		if got := handle.(*sessionHandle).sessionSnapshot().Status; got != protocol.SessionRunning {
			t.Fatalf("status while unsolicited turn open = %q, want %q", got, protocol.SessionRunning)
		}
		for _, ev := range sink.snapshot() {
			if ev.Type == protocol.EventTurnCompleted {
				t.Fatalf("unexpected early EventTurnCompleted before StartTurn: %+v", ev)
			}
		}

		// Calling StartTurn must flush EventTurnCompleted for extTurnID BEFORE EventTurnStarted for the new turn.
		if err := handle.StartTurn(ctx, adapter.TurnRequest{
			TurnID: "turn-after-unsolicited",
			Prompt: "[SCENARIO:SIMPLE]",
		}); err != nil {
			t.Fatalf("StartTurn failed: %v", err)
		}

		// Wait for the new turn's EventTurnCompleted.
		deadline := time.After(5 * time.Second)
		for {
			select {
			case ev := <-sink.notify:
				if ev.Type == protocol.EventTurnCompleted && ev.TurnID == "turn-after-unsolicited" {
					goto verifyOrder
				}
			case <-deadline:
				t.Fatalf("timed out waiting for turn-after-unsolicited completion; events=%+v", sink.snapshot())
			}
		}

	verifyOrder:
		events := sink.snapshot()
		extCompletedIdx := -1
		newStartedIdx := -1
		newCompletedIdx := -1
		for idx, ev := range events {
			switch {
			case ev.Type == protocol.EventTurnStarted && ev.TurnID == extTurnID:
				t.Fatalf("unsolicited turn must never emit EventTurnStarted: %+v", ev)
			case ev.Type == protocol.EventTurnCompleted && ev.TurnID == extTurnID:
				if extCompletedIdx >= 0 {
					t.Fatalf("duplicate EventTurnCompleted for unsolicited turn %q", extTurnID)
				}
				extCompletedIdx = idx
			case ev.Type == protocol.EventTurnStarted && ev.TurnID == "turn-after-unsolicited":
				newStartedIdx = idx
			case ev.Type == protocol.EventTurnCompleted && ev.TurnID == "turn-after-unsolicited":
				newCompletedIdx = idx
			}
		}
		if extCompletedIdx < 0 || newStartedIdx < 0 || newCompletedIdx < 0 {
			t.Fatalf("missing expected lifecycle events: extCompleted=%d newStarted=%d newCompleted=%d", extCompletedIdx, newStartedIdx, newCompletedIdx)
		}
		if !(extCompletedIdx < newStartedIdx && newStartedIdx < newCompletedIdx) {
			t.Fatalf("expected EventTurnCompleted(%s)@%d < EventTurnStarted(turn-after-unsolicited)@%d < EventTurnCompleted(turn-after-unsolicited)@%d",
				extTurnID, extCompletedIdx, newStartedIdx, newCompletedIdx)
		}
		if got := handle.(*sessionHandle).sessionSnapshot().Status; got != protocol.SessionIdle {
			t.Fatalf("final status = %q, want %q", got, protocol.SessionIdle)
		}
	})

	t.Run("unsolicited_stop_reasons_and_disconnect", func(t *testing.T) {
		for _, tc := range []struct {
			name           string
			msgStopReason  string
			wantStopReason string
		}{
			{name: "length_maps_to_max_tokens", msgStopReason: "length", wantStopReason: "max_tokens"},
			{name: "error_maps_to_error", msgStopReason: "error", wantStopReason: "error"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				sink := newRecordingSink()
				h := newSessionHandle("mock-omp", adapter.SessionConfig{
					SessionID:    "sess-unsolicited-stop-" + tc.name,
					WorktreePath: t.TempDir(),
					Sink:         sink,
				}, protocol.AccessAsk)
				p := &ompProc{parent: h}

				mustDispatch(t, p, map[string]any{
					"type": "message_end",
					"message": map[string]any{
						"role":       "assistant",
						"stopReason": tc.msgStopReason,
						"content":    []map[string]any{{"type": "text", "text": "partial"}},
					},
				})
				mustDispatch(t, p, map[string]any{
					"type":         "agent_end",
					"willContinue": false,
				})

				var completed []protocol.TurnCompletedPayload
				for _, ev := range sink.snapshot() {
					if ev.Type == protocol.EventTurnCompleted {
						completed = append(completed, ev.Payload.(protocol.TurnCompletedPayload))
					}
				}
				if len(completed) != 1 || completed[0].StopReason != tc.wantStopReason {
					t.Fatalf("completed = %+v, want single StopReason=%q", completed, tc.wantStopReason)
				}
				if got := h.sessionSnapshot().Status; got != protocol.SessionIdle {
					t.Fatalf("status = %q, want %q", got, protocol.SessionIdle)
				}
			})
		}

		// Unexpected crash mid-unsolicited-turn emits EventSessionError + EventTurnCompleted(error).
		t.Run("crash_mid_unsolicited_turn_emits_error_and_completion", func(t *testing.T) {
			t.Setenv(envHelperMode, "1")
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()

			extSig := filepath.Join(t.TempDir(), "unsolicited-crash-trigger")
			exitSig := filepath.Join(t.TempDir(), "unsolicited-crash-exit")
			sink := newRecordingSink()
			drv := NewDriver(helperExecutablePath(t))
			handle, err := drv.StartSession(ctx, adapter.SessionConfig{
				SessionID:    "sess-unsolicited-crash",
				WorktreePath: t.TempDir(),
				AccessMode:   protocol.AccessAsk,
				Sink:         sink,
				ExtraEnv: map[string]string{
					"SKEIN_TEST_OMP_UNSOLICITED_SIGNAL_FILE": extSig,
					"SKEIN_TEST_OMP_EXIT_SIGNAL_FILE":        exitSig,
				},
			})
			if err != nil {
				t.Fatalf("StartSession failed: %v", err)
			}
			defer func() { _ = handle.Close() }()

			if err := os.WriteFile(extSig, []byte("partial"), 0o600); err != nil {
				t.Fatalf("write unsolicited trigger: %v", err)
			}
			msgEv := sink.waitForEvent(t, protocol.EventMessageCompleted, 5*time.Second)
			extTurnID := msgEv.TurnID
			if !strings.HasPrefix(extTurnID, "ext-turn-") {
				t.Fatalf("expected ext-turn-* TurnID, got %q", extTurnID)
			}

			if err := os.WriteFile(exitSig, []byte("crash"), 0o600); err != nil {
				t.Fatalf("write exit trigger: %v", err)
			}

			errEv := sink.waitForEvent(t, protocol.EventSessionError, 5*time.Second)
			errPayload := errEv.Payload.(protocol.SessionErrorPayload)
			if errPayload.Recoverable || errEv.TurnID != extTurnID {
				t.Fatalf("unexpected crash EventSessionError: ev=%+v", errEv)
			}
			doneEv := sink.waitForEvent(t, protocol.EventTurnCompleted, 5*time.Second)
			done := doneEv.Payload.(protocol.TurnCompletedPayload)
			if done.TurnID != extTurnID || done.StopReason != "error" {
				t.Fatalf("unexpected crash EventTurnCompleted: %+v", done)
			}
		})
	})
}

func TestOMPToolUseDotAndWhitespaceFillerSuppression(t *testing.T) {
	sink := newRecordingSink()
	h := newSessionHandle("omp", adapter.SessionConfig{
		SessionID:    "sess-omp-filler",
		WorktreePath: t.TempDir(),
		Sink:         sink,
	}, protocol.AccessFullAuto)

	ts := &activeTurnState{
		turnID:        "turn-1",
		startedAt:     time.Now(),
		msgBuffers:    make(map[string]*strings.Builder),
		msgEmitted:    make(map[string]bool),
		thoughtStarts: make(map[string]time.Time),
	}
	ts.startedOnce.Do(func() {})
	h.mu.Lock()
	h.activeTurn = ts
	h.mu.Unlock()

	// 1. Degenerate "." before toolUse (kimi-k3.2-flash / deepseek-flash pattern) -> completely suppressed!
	h.onMessageUpdate(messageUpdateFrame{
		MessageID: "m-dot",
		AssistantMessageEvent: assistantMessageEvent{
			Type:  "text_delta",
			Delta: ".",
		},
	})
	h.onMessageEnd(messageEndFrame{
		MessageID: "m-dot",
		Message: ompMessage{
			Role:       "assistant",
			StopReason: "toolUse",
			Content: []ompContentItem{
				{Type: "text", Text: "."},
				{Type: "toolCall"},
			},
		},
	})

	// 2. Pure whitespace "\n" (grok-4.7 pattern) -> completely suppressed!
	h.onMessageUpdate(messageUpdateFrame{
		MessageID: "m-ws",
		AssistantMessageEvent: assistantMessageEvent{
			Type:  "text_delta",
			Delta: "\n",
		},
	})
	h.onMessageEnd(messageEndFrame{
		MessageID: "m-ws",
		Message: ompMessage{
			Role:       "assistant",
			StopReason: "stop",
			Content:    []ompContentItem{{Type: "text", Text: "\n"}},
		},
	})

	// 3. Real prose starting with "." (".gitignore updated") -> buffered prefix flushed losslessly!
	h.onMessageUpdate(messageUpdateFrame{
		MessageID: "m-real",
		AssistantMessageEvent: assistantMessageEvent{
			Type:  "text_delta",
			Delta: ".",
		},
	})
	h.onMessageUpdate(messageUpdateFrame{
		MessageID: "m-real",
		AssistantMessageEvent: assistantMessageEvent{
			Type:  "text_delta",
			Delta: "gitignore updated",
		},
	})
	h.onMessageEnd(messageEndFrame{
		MessageID: "m-real",
		Message: ompMessage{
			Role:       "assistant",
			StopReason: "stop",
			Content:    []ompContentItem{{Type: "text", Text: ".gitignore updated"}},
		},
	})

	// 4. Genuine standalone "." final reply (stopReason=stop, no toolCall) -> preserved!
	h.onMessageUpdate(messageUpdateFrame{
		MessageID: "m-final-dot",
		AssistantMessageEvent: assistantMessageEvent{
			Type:  "text_delta",
			Delta: ".",
		},
	})
	h.onMessageEnd(messageEndFrame{
		MessageID: "m-final-dot",
		Message: ompMessage{
			Role:       "assistant",
			StopReason: "stop",
			Content:    []ompContentItem{{Type: "text", Text: "."}},
		},
	})

	evs := sink.snapshot()
	var deltas []protocol.MessageDeltaPayload
	var completed []protocol.MessageCompletedPayload
	for _, ev := range evs {
		switch ev.Type {
		case protocol.EventMessageDelta:
			deltas = append(deltas, ev.Payload.(protocol.MessageDeltaPayload))
		case protocol.EventMessageCompleted:
			completed = append(completed, ev.Payload.(protocol.MessageCompletedPayload))
		}
	}
	if len(deltas) != 1 || deltas[0].MessageID != "m-real" || deltas[0].Delta != ".gitignore updated" {
		t.Fatalf("expected single lossless delta for m-real only, got %+v", deltas)
	}
	if len(completed) != 2 ||
		completed[0].MessageID != "m-real" || completed[0].Content != ".gitignore updated" ||
		completed[1].MessageID != "m-final-dot" || completed[1].Content != "." {
		t.Fatalf("expected completed [m-real, m-final-dot] with m-dot/m-ws suppressed, got %+v", completed)
	}
}
