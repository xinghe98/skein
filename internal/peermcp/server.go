// Package peermcp implements the native stdio MCP (Model Context Protocol)
// JSON-RPC 2.0 server backing `skeind mcp-peer`.
//
// Hard Invariants:
//   - Zero dependency on github.com/egoist/mygo or any GUI toolkit.
//   - Zero third-party dependencies beyond Go standard library + internal/peercli + pkg/protocol.
//   - Strict stdio discipline: stdout carries only single-line JSON-RPC 2.0 frames;
//     all diagnostics go exclusively to stderr.
package peermcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/xinghe98/skein/internal/peercli"
	"github.com/xinghe98/skein/pkg/protocol"
)

// MCP server metadata and environment constants.
const (
	EnvPeerPolicy          = "SKEIN_PEER_POLICY"
	DefaultProtocolVersion = "2024-11-05"
	ServerName             = "skein-peer"
	ServerVersion          = "0.1.0"

	initialScannerBufBytes = 64 * 1024
	maxScannerLineBytes    = 16 * 1024 * 1024 // >= 8 MiB required for large prompts/diffs
	rolesDiscoveryTimeout  = 3 * time.Second
)

// Standard JSON-RPC 2.0 numeric error codes used on the MCP stdio transport.
const (
	rpcCodeParseError     = -32700
	rpcCodeInvalidRequest = -32600
	rpcCodeMethodNotFound = -32601
	rpcCodeInvalidParams  = -32602
	rpcCodeInternalError  = -32603
)

// PolicyMode defines which MCP tools and operations are exposed to the caller.
type PolicyMode string

const (
	PolicyFull        PolicyMode = "full"
	PolicyAmbientRead PolicyMode = "ambient_read"
	PolicyOff         PolicyMode = "off"
)

// PeerBackend abstracts a single loopback RPC connection to skeind.
// Each concurrent operation (such as parallel delegate waits) dials and closes
// its own PeerBackend so callers never contend on a shared client mutex.
type PeerBackend interface {
	Roles(ctx context.Context, params protocol.PeerRolesParams) (protocol.PeerRolesResult, error)
	Harnesses(ctx context.Context, params protocol.PeerHarnessesParams) (protocol.PeerHarnessesResult, error)
	List(ctx context.Context, params protocol.PeerListParams) (protocol.PeerListResult, error)
	Digest(ctx context.Context, params protocol.PeerDigestParams) (protocol.PeerDigestResult, error)
	Diff(ctx context.Context, params protocol.PeerDiffParams) (protocol.PeerDiffResult, error)
	Send(ctx context.Context, params protocol.PeerSendParams) (protocol.PeerSendResult, error)
	Ask(ctx context.Context, params peercli.AskParams) (peercli.AskResult, error)
	Wait(ctx context.Context, params protocol.PeerWaitParams) (protocol.PeerWaitResult, error)
	Spawn(ctx context.Context, params protocol.PeerSpawnParams, timeout time.Duration) (protocol.PeerSpawnResult, error)
	Close() error
}

var _ PeerBackend = (*peercli.Client)(nil)

// DialBackendFunc creates a fresh PeerBackend connection to skeind.
type DialBackendFunc func(ctx context.Context) (PeerBackend, error)

// ServerOptions configures IO streams, environment lookup, and backend dialing.
type ServerOptions struct {
	In        io.Reader
	Out       io.Writer
	ErrOut    io.Writer
	LookupEnv func(string) (string, bool)
	Dial      DialBackendFunc
}

// Server serves MCP JSON-RPC 2.0 requests over line-delimited stdio.
type Server struct {
	in        io.Reader
	out       *bufio.Writer
	errOut    io.Writer
	lookupEnv func(string) (string, bool)
	dial      DialBackendFunc

	writeMu  sync.Mutex
	errMu    sync.Mutex
	activeMu sync.Mutex
	active   map[string]context.CancelFunc
}

// NewServer constructs a stdio MCP Server using the supplied options.
func NewServer(opts ServerOptions) *Server {
	in := opts.In
	if in == nil {
		in = os.Stdin
	}
	out := opts.Out
	if out == nil {
		out = os.Stdout
	}
	errOut := opts.ErrOut
	if errOut == nil {
		errOut = os.Stderr
	}
	lookupEnv := opts.LookupEnv
	if lookupEnv == nil {
		lookupEnv = os.LookupEnv
	}
	dialFn := opts.Dial
	if dialFn == nil {
		dialFn = defaultDialBackend(lookupEnv)
	}
	return &Server{
		in:        in,
		out:       bufio.NewWriterSize(out, 64*1024),
		errOut:    errOut,
		lookupEnv: lookupEnv,
		dial:      dialFn,
		active:    make(map[string]context.CancelFunc),
	}
}

func defaultDialBackend(lookupEnv func(string) (string, bool)) DialBackendFunc {
	return func(ctx context.Context) (PeerBackend, error) {
		creds, err := peercli.DiscoverCredentials(lookupEnv)
		if err != nil {
			return nil, err
		}
		return peercli.Dial(ctx, creds)
	}
}

// --- MCP JSON-RPC 2.0 wire types ---

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type initializeParams struct {
	ProtocolVersion string `json:"protocolVersion,omitempty"`
}

// InitializeResult is returned by the MCP `initialize` handshake.
type InitializeResult struct {
	ProtocolVersion string             `json:"protocolVersion"`
	Capabilities    ServerCapabilities `json:"capabilities"`
	ServerInfo      ServerInfo         `json:"serverInfo"`
}

// ServerCapabilities declares the MCP capabilities supported by skein-peer.
type ServerCapabilities struct {
	Tools map[string]any `json:"tools"`
}

// ServerInfo identifies the MCP server name and version.
type ServerInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// ToolDefinition describes an MCP tool exposed by `tools/list`.
type ToolDefinition struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// ToolsListResult is the payload returned by `tools/list`.
type ToolsListResult struct {
	Tools []ToolDefinition `json:"tools"`
}

// ResourcesListResult is the payload returned by `resources/list`.
type ResourcesListResult struct {
	Resources []any `json:"resources"`
}

// PromptsListResult is the payload returned by `prompts/list`.
type PromptsListResult struct {
	Prompts []any `json:"prompts"`
}

// CallToolParams decodes `tools/call` request parameters.
type CallToolParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

// ContentBlock is a single content item inside CallToolResult.
type ContentBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// CallToolResult is the standard MCP response payload for `tools/call`.
type CallToolResult struct {
	Content []ContentBlock `json:"content"`
	IsError bool           `json:"isError"`
}

type cancelledNotificationParams struct {
	RequestID json.RawMessage `json:"requestId"`
}

type scannedLine struct {
	data []byte
	err  error
}

// Serve runs the line-delimited JSON-RPC 2.0 loop until stdin reaches EOF or ctx is canceled.
// All in-flight request goroutines are awaited before returning.
func (s *Server) Serve(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	serveCtx, cancelServe := context.WithCancel(ctx)
	defer cancelServe()

	lines := make(chan scannedLine, 16)
	feederDone := make(chan struct{})
	go func() {
		defer close(feederDone)
		defer close(lines)
		scanner := bufio.NewScanner(s.in)
		scanner.Buffer(make([]byte, initialScannerBufBytes), maxScannerLineBytes)
		for scanner.Scan() {
			raw := bytes.TrimSpace(scanner.Bytes())
			if len(raw) == 0 {
				continue
			}
			lineCopy := make([]byte, len(raw))
			copy(lineCopy, raw)
			select {
			case lines <- scannedLine{data: lineCopy}:
			case <-serveCtx.Done():
				return
			}
		}
		if err := scanner.Err(); err != nil {
			select {
			case lines <- scannedLine{err: err}:
			case <-serveCtx.Done():
			}
		}
	}()

	var wg sync.WaitGroup
	var scanErr error

readLoop:
	for {
		select {
		case <-serveCtx.Done():
			scanErr = serveCtx.Err()
			break readLoop
		case item, ok := <-lines:
			if !ok {
				break readLoop
			}
			if item.err != nil {
				scanErr = item.err
				break readLoop
			}
			s.handleLine(serveCtx, &wg, item.data)
		}
	}

	if scanErr != nil {
		cancelServe()
	}
	wg.Wait()
	if scanErr == nil {
		<-feederDone
	}
	return scanErr
}

func (s *Server) handleLine(ctx context.Context, wg *sync.WaitGroup, raw []byte) {
	var req rpcRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		s.logf("invalid JSON-RPC frame: %v", err)
		s.writeError(json.RawMessage("null"), rpcCodeParseError, "Parse error", nil)
		return
	}

	rawID := normalizeRawID(req.ID)
	notification := isNotificationID(rawID)

	if strings.TrimSpace(req.Method) == "" {
		if !notification {
			s.writeError(rawID, rpcCodeInvalidRequest, "Invalid Request: method is required", nil)
		}
		return
	}

	// JSON-RPC notifications (no id or null id) must never receive a response frame.
	if notification {
		s.handleNotification(req.Method, req.Params)
		return
	}

	// Handle fast, non-blocking protocol methods inline so handshake ordering is
	// deterministic and `ping` never queues behind long-running tool calls.
	switch req.Method {
	case "initialize":
		s.writeResult(rawID, s.handleInitialize(req.Params))
		return
	case "ping", "server/discover":
		s.writeResult(rawID, map[string]any{})
		return
	case "resources/list":
		s.writeResult(rawID, ResourcesListResult{Resources: []any{}})
		return
	case "prompts/list":
		s.writeResult(rawID, PromptsListResult{Prompts: []any{}})
		return
	case "tools/list", "tools/call":
		// Dispatch potentially blocking RPC-backed methods concurrently so
		// long `wait` / `delegate` calls never block `ping` or sibling calls.
		wg.Add(1)
		go func(id json.RawMessage, method string, params json.RawMessage) {
			defer wg.Done()
			reqCtx, cancel := context.WithCancel(ctx)
			reqKey := canonicalRequestKey(id)
			s.registerActive(reqKey, cancel)
			defer func() {
				s.unregisterActive(reqKey)
				cancel()
			}()

			switch method {
			case "tools/list":
				tools := s.buildTools(reqCtx)
				if tools == nil {
					tools = []ToolDefinition{}
				}
				s.writeResult(id, ToolsListResult{Tools: tools})
			case "tools/call":
				s.handleToolsCall(reqCtx, id, params)
			}
		}(rawID, req.Method, req.Params)
		return
	default:
		s.writeError(rawID, rpcCodeMethodNotFound, fmt.Sprintf("Method not found: %s", req.Method), nil)
	}
}

func (s *Server) handleNotification(method string, params json.RawMessage) {
	switch method {
	case "notifications/initialized":
		// Silently acknowledged per MCP specification.
	case "notifications/cancelled":
		var p cancelledNotificationParams
		if len(bytes.TrimSpace(params)) > 0 {
			if err := json.Unmarshal(params, &p); err == nil {
				if key := canonicalRequestKey(normalizeRawID(p.RequestID)); key != "" {
					s.cancelActive(key)
				}
			}
		}
	default:
		// Ignore any other notifications without replying.
	}
}

func (s *Server) handleInitialize(params json.RawMessage) InitializeResult {
	var p initializeParams
	if len(bytes.TrimSpace(params)) > 0 {
		_ = json.Unmarshal(params, &p)
	}
	protoVersion := strings.TrimSpace(p.ProtocolVersion)
	if protoVersion == "" {
		protoVersion = DefaultProtocolVersion
	}
	return InitializeResult{
		ProtocolVersion: protoVersion,
		Capabilities: ServerCapabilities{
			Tools: map[string]any{},
		},
		ServerInfo: ServerInfo{
			Name:    ServerName,
			Version: ServerVersion,
		},
	}
}

func (s *Server) handleToolsCall(ctx context.Context, id json.RawMessage, params json.RawMessage) {
	var p CallToolParams
	trimmed := bytes.TrimSpace(params)
	if len(trimmed) == 0 {
		s.writeError(id, rpcCodeInvalidParams, "Invalid params: missing tools/call parameters", nil)
		return
	}
	if err := json.Unmarshal(trimmed, &p); err != nil {
		s.writeError(id, rpcCodeInvalidParams, fmt.Sprintf("Invalid params: %v", err), nil)
		return
	}
	if strings.TrimSpace(p.Name) == "" {
		s.writeError(id, rpcCodeInvalidParams, "Invalid params: tool name is required", nil)
		return
	}

	result := s.callTool(ctx, strings.TrimSpace(p.Name), p.Arguments)
	s.writeResult(id, result)
}

func (s *Server) effectivePolicy() PolicyMode {
	if s.lookupEnv == nil {
		return PolicyFull
	}
	raw, ok := s.lookupEnv(EnvPeerPolicy)
	if !ok {
		return PolicyFull
	}
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", string(protocol.PeerPolicyAutoCollaborate), string(protocol.PeerPolicyAskOnWake):
		return PolicyFull
	case string(protocol.PeerPolicyAmbientRead):
		return PolicyAmbientRead
	case string(protocol.PeerPolicyOff):
		return PolicyOff
	default:
		s.logf("unrecognized %s=%q; failing closed to off", EnvPeerPolicy, raw)
		return PolicyOff
	}
}

func (s *Server) registerActive(key string, cancel context.CancelFunc) {
	if key == "" {
		return
	}
	s.activeMu.Lock()
	s.active[key] = cancel
	s.activeMu.Unlock()
}

func (s *Server) unregisterActive(key string) {
	if key == "" {
		return
	}
	s.activeMu.Lock()
	delete(s.active, key)
	s.activeMu.Unlock()
}

func (s *Server) cancelActive(key string) {
	s.activeMu.Lock()
	cancel, ok := s.active[key]
	s.activeMu.Unlock()
	if ok && cancel != nil {
		cancel()
	}
}

func (s *Server) writeResult(id json.RawMessage, result any) {
	if result == nil {
		result = map[string]any{}
	}
	s.writeResponse(rpcResponse{
		JSONRPC: protocol.JSONRPCVersion,
		ID:      id,
		Result:  result,
	})
}

func (s *Server) writeError(id json.RawMessage, code int, message string, data any) {
	s.writeResponse(rpcResponse{
		JSONRPC: protocol.JSONRPCVersion,
		ID:      id,
		Error: &rpcError{
			Code:    code,
			Message: message,
			Data:    data,
		},
	})
}

func (s *Server) writeResponse(resp rpcResponse) {
	if len(resp.ID) == 0 {
		resp.ID = json.RawMessage("null")
	}
	encoded, err := json.Marshal(resp)
	if err != nil {
		s.logf("failed to marshal JSON-RPC response: %v", err)
		return
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	if _, err := s.out.Write(encoded); err != nil {
		s.logf("failed to write JSON-RPC response: %v", err)
		return
	}
	if err := s.out.WriteByte('\n'); err != nil {
		s.logf("failed to write response delimiter: %v", err)
		return
	}
	if err := s.out.Flush(); err != nil {
		s.logf("failed to flush JSON-RPC response: %v", err)
	}
}

func (s *Server) logf(format string, args ...any) {
	if s.errOut == nil {
		return
	}
	s.errMu.Lock()
	defer s.errMu.Unlock()
	_, _ = fmt.Fprintf(s.errOut, "[skein-peer] "+format+"\n", args...)
}

func normalizeRawID(raw json.RawMessage) json.RawMessage {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil
	}
	cp := make([]byte, len(trimmed))
	copy(cp, trimmed)
	return cp
}

func isNotificationID(raw json.RawMessage) bool {
	return len(raw) == 0 || bytes.Equal(raw, []byte("null"))
}

func canonicalRequestKey(raw json.RawMessage) string {
	if isNotificationID(raw) {
		return ""
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, raw); err != nil {
		return string(raw)
	}
	return compact.String()
}
