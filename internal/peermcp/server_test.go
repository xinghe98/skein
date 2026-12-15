package peermcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/xinghe98/skein/internal/peercli"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

// --- Fake PeerBackend harness for deterministic unit tests ---

type fakeBackendFactory struct {
	mu           sync.Mutex
	dialErr      error
	dialCount    atomic.Int32
	closeCount   atomic.Int32
	onRoles      func(ctx context.Context, connID int, params protocol.PeerRolesParams) (protocol.PeerRolesResult, error)
	onHarnesses  func(ctx context.Context, connID int, params protocol.PeerHarnessesParams) (protocol.PeerHarnessesResult, error)
	onList       func(ctx context.Context, connID int, params protocol.PeerListParams) (protocol.PeerListResult, error)
	onDigest     func(ctx context.Context, connID int, params protocol.PeerDigestParams) (protocol.PeerDigestResult, error)
	onDiff       func(ctx context.Context, connID int, params protocol.PeerDiffParams) (protocol.PeerDiffResult, error)
	onSend       func(ctx context.Context, connID int, params protocol.PeerSendParams) (protocol.PeerSendResult, error)
	onAsk        func(ctx context.Context, connID int, params peercli.AskParams) (peercli.AskResult, error)
	onWait       func(ctx context.Context, connID int, params protocol.PeerWaitParams) (protocol.PeerWaitResult, error)
	onSpawn      func(ctx context.Context, connID int, params protocol.PeerSpawnParams, timeout time.Duration) (protocol.PeerSpawnResult, error)
}

func (f *fakeBackendFactory) dial(ctx context.Context) (PeerBackend, error) {
	id := int(f.dialCount.Add(1))
	f.mu.Lock()
	err := f.dialErr
	f.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return &fakeBackendConn{factory: f, id: id}, nil
}

type fakeBackendConn struct {
	factory *fakeBackendFactory
	id      int
	closed  atomic.Bool
}

func (c *fakeBackendConn) Roles(ctx context.Context, params protocol.PeerRolesParams) (protocol.PeerRolesResult, error) {
	if c.factory.onRoles != nil {
		return c.factory.onRoles(ctx, c.id, params)
	}
	return protocol.PeerRolesResult{}, nil
}

func (c *fakeBackendConn) Harnesses(ctx context.Context, params protocol.PeerHarnessesParams) (protocol.PeerHarnessesResult, error) {
	if c.factory.onHarnesses != nil {
		return c.factory.onHarnesses(ctx, c.id, params)
	}
	return protocol.PeerHarnessesResult{}, nil
}

func (c *fakeBackendConn) List(ctx context.Context, params protocol.PeerListParams) (protocol.PeerListResult, error) {
	if c.factory.onList != nil {
		return c.factory.onList(ctx, c.id, params)
	}
	return protocol.PeerListResult{}, nil
}

func (c *fakeBackendConn) Digest(ctx context.Context, params protocol.PeerDigestParams) (protocol.PeerDigestResult, error) {
	if c.factory.onDigest != nil {
		return c.factory.onDigest(ctx, c.id, params)
	}
	return protocol.PeerDigestResult{}, nil
}

func (c *fakeBackendConn) Diff(ctx context.Context, params protocol.PeerDiffParams) (protocol.PeerDiffResult, error) {
	if c.factory.onDiff != nil {
		return c.factory.onDiff(ctx, c.id, params)
	}
	return protocol.PeerDiffResult{}, nil
}

func (c *fakeBackendConn) Send(ctx context.Context, params protocol.PeerSendParams) (protocol.PeerSendResult, error) {
	if c.factory.onSend != nil {
		return c.factory.onSend(ctx, c.id, params)
	}
	return protocol.PeerSendResult{}, nil
}

func (c *fakeBackendConn) Ask(ctx context.Context, params peercli.AskParams) (peercli.AskResult, error) {
	if c.factory.onAsk != nil {
		return c.factory.onAsk(ctx, c.id, params)
	}
	return peercli.AskResult{}, nil
}

func (c *fakeBackendConn) Wait(ctx context.Context, params protocol.PeerWaitParams) (protocol.PeerWaitResult, error) {
	if c.factory.onWait != nil {
		return c.factory.onWait(ctx, c.id, params)
	}
	return protocol.PeerWaitResult{}, nil
}

func (c *fakeBackendConn) Spawn(ctx context.Context, params protocol.PeerSpawnParams, timeout time.Duration) (protocol.PeerSpawnResult, error) {
	if c.factory.onSpawn != nil {
		return c.factory.onSpawn(ctx, c.id, params, timeout)
	}
	return protocol.PeerSpawnResult{}, nil
}

func (c *fakeBackendConn) Close() error {
	if c.closed.CompareAndSwap(false, true) {
		c.factory.closeCount.Add(1)
	}
	return nil
}

type rawRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

func envLookup(m map[string]string) func(string) (string, bool) {
	return func(key string) (string, bool) {
		v, ok := m[key]
		return v, ok
	}
}

func runBatch(t *testing.T, opts ServerOptions, lines ...string) ([]rawRPCResponse, string) {
	t.Helper()
	var in bytes.Buffer
	for _, line := range lines {
		in.WriteString(line)
		in.WriteByte('\n')
	}
	var out, errOut bytes.Buffer
	opts.In = &in
	opts.Out = &out
	opts.ErrOut = &errOut

	srv := NewServer(opts)
	if err := srv.Serve(context.Background()); err != nil {
		t.Fatalf("Serve returned error: %v (stderr=%q)", err, errOut.String())
	}

	var resps []rawRPCResponse
	sc := bufio.NewScanner(&out)
	sc.Buffer(make([]byte, 64*1024), maxScannerLineBytes)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var r rawRPCResponse
		if err := json.Unmarshal(line, &r); err != nil {
			t.Fatalf("stdout contained invalid JSON-RPC line %q: %v", string(line), err)
		}
		resps = append(resps, r)
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("scan stdout: %v", err)
	}
	return resps, errOut.String()
}

func findResponseByID(t *testing.T, resps []rawRPCResponse, wantRawID string) rawRPCResponse {
	t.Helper()
	for _, r := range resps {
		if string(bytes.TrimSpace(r.ID)) == wantRawID {
			return r
		}
	}
	t.Fatalf("missing response for id=%s in %+v", wantRawID, resps)
	return rawRPCResponse{}
}

func mustUnmarshalCallResult(t *testing.T, resp rawRPCResponse) CallToolResult {
	t.Helper()
	if resp.Error != nil {
		t.Fatalf("unexpected JSON-RPC error: %+v", resp.Error)
	}
	var res CallToolResult
	if err := json.Unmarshal(resp.Result, &res); err != nil {
		t.Fatalf("unmarshal CallToolResult: %v (raw=%s)", err, string(resp.Result))
	}
	if len(res.Content) != 1 || res.Content[0].Type != "text" {
		t.Fatalf("expected single text content block, got %+v", res.Content)
	}
	return res
}

// --- 1. MCP Protocol Handshake & Compatibility ---

func TestMCPProtocolHandshakeAndCompatibility(t *testing.T) {
	factory := &fakeBackendFactory{}
	resps, stderr := runBatch(t, ServerOptions{
		Dial:      factory.dial,
		LookupEnv: envLookup(nil),
	},
		`{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"codex","version":"1.0"}}}`,
		`{"jsonrpc":"2.0","id":"init-default","method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","id":1,"method":"server/discover"}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":null,"method":"notifications/cancelled","params":{"requestId":999}}`,
		`{"jsonrpc":"2.0","method":"notifications/unknown_event"}`,
		`{"jsonrpc":"2.0","id":2,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":3,"method":"resources/list"}`,
		`{"jsonrpc":"2.0","id":4,"method":"prompts/list"}`,
		`{"jsonrpc":"2.0","id":5,"method":"nonexistent/method"}`,
		`{not valid json`,
	)

	// Expect 8 responses (3 notifications must produce zero replies).
	if len(resps) != 8 {
		t.Fatalf("expected 8 responses, got %d: %+v", len(resps), resps)
	}

	// initialize with explicit protocolVersion and integer id 0.
	r0 := findResponseByID(t, resps, "0")
	var initExplicit InitializeResult
	if err := json.Unmarshal(r0.Result, &initExplicit); err != nil {
		t.Fatalf("unmarshal init result: %v", err)
	}
	if initExplicit.ProtocolVersion != "2025-03-26" ||
		initExplicit.ServerInfo.Name != ServerName ||
		initExplicit.ServerInfo.Version != ServerVersion ||
		initExplicit.Capabilities.Tools == nil {
		t.Fatalf("unexpected explicit initialize result: %+v", initExplicit)
	}

	// initialize with missing protocolVersion falls back to 2024-11-05.
	rDef := findResponseByID(t, resps, `"init-default"`)
	var initDef InitializeResult
	if err := json.Unmarshal(rDef.Result, &initDef); err != nil {
		t.Fatalf("unmarshal default init result: %v", err)
	}
	if initDef.ProtocolVersion != DefaultProtocolVersion {
		t.Fatalf("default protocolVersion = %q, want %q", initDef.ProtocolVersion, DefaultProtocolVersion)
	}

	// server/discover (Antigravity agy compatibility) returns empty object with no error.
	rDisc := findResponseByID(t, resps, "1")
	if rDisc.Error != nil || string(bytes.TrimSpace(rDisc.Result)) != "{}" {
		t.Fatalf("server/discover unexpected response: err=%+v result=%s", rDisc.Error, string(rDisc.Result))
	}

	// ping returns {}.
	rPing := findResponseByID(t, resps, "2")
	if rPing.Error != nil || string(bytes.TrimSpace(rPing.Result)) != "{}" {
		t.Fatalf("ping unexpected response: err=%+v result=%s", rPing.Error, string(rPing.Result))
	}

	// resources/list returns {"resources":[]}.
	rRes := findResponseByID(t, resps, "3")
	if rRes.Error != nil || string(bytes.TrimSpace(rRes.Result)) != `{"resources":[]}` {
		t.Fatalf("resources/list unexpected response: err=%+v result=%s", rRes.Error, string(rRes.Result))
	}

	// prompts/list returns {"prompts":[]}.
	rPrompts := findResponseByID(t, resps, "4")
	if rPrompts.Error != nil || string(bytes.TrimSpace(rPrompts.Result)) != `{"prompts":[]}` {
		t.Fatalf("prompts/list unexpected response: err=%+v result=%s", rPrompts.Error, string(rPrompts.Result))
	}

	// Unknown method returns -32601.
	rUnknown := findResponseByID(t, resps, "5")
	if rUnknown.Error == nil || rUnknown.Error.Code != rpcCodeMethodNotFound {
		t.Fatalf("expected -32601 error, got %+v", rUnknown)
	}

	// Parse error returns -32700 with id null and diagnostic on stderr only.
	rParse := findResponseByID(t, resps, "null")
	if rParse.Error == nil || rParse.Error.Code != rpcCodeParseError {
		t.Fatalf("expected -32700 parse error, got %+v", rParse)
	}
	if !strings.Contains(stderr, "invalid JSON-RPC frame") {
		t.Fatalf("expected parse diagnostic on stderr, got %q", stderr)
	}
}

func TestPingNeverBlockedBySlowToolCallAndCancellation(t *testing.T) {
	waitEntered := make(chan struct{})
	waitCanceled := make(chan struct{})

	factory := &fakeBackendFactory{
		onWait: func(ctx context.Context, connID int, params protocol.PeerWaitParams) (protocol.PeerWaitResult, error) {
			close(waitEntered)
			<-ctx.Done()
			close(waitCanceled)
			return protocol.PeerWaitResult{}, ctx.Err()
		},
	}

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	var errOut bytes.Buffer

	srv := NewServer(ServerOptions{
		In:        inR,
		Out:       outW,
		ErrOut:    &errOut,
		Dial:      factory.dial,
		LookupEnv: envLookup(nil),
	})

	serveDone := make(chan error, 1)
	go func() {
		err := srv.Serve(context.Background())
		_ = outW.Close()
		serveDone <- err
	}()

	responses := make(chan rawRPCResponse, 8)
	go func() {
		sc := bufio.NewScanner(outR)
		for sc.Scan() {
			var r rawRPCResponse
			if err := json.Unmarshal(sc.Bytes(), &r); err == nil {
				responses <- r
			}
		}
		close(responses)
	}()

	writeReq := func(line string) {
		t.Helper()
		if _, err := io.WriteString(inW, line+"\n"); err != nil {
			t.Fatalf("write request: %v", err)
		}
	}

	// Start blocking wait tool call.
	writeReq(`{"jsonrpc":"2.0","id":"slow-1","method":"tools/call","params":{"name":"skein_peers","arguments":{"action":"wait","session_id":"sess-target"}}}`)

	select {
	case <-waitEntered:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for slow tool call to enter backend Wait")
	}

	// Send ping while slow-1 is blocked; ping must respond immediately.
	writeReq(`{"jsonrpc":"2.0","id":"ping-1","method":"ping"}`)

	select {
	case r := <-responses:
		if string(bytes.TrimSpace(r.ID)) != `"ping-1"` {
			t.Fatalf("expected ping-1 response first, got id=%s", string(r.ID))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ping was blocked by slow tools/call")
	}

	// Cancel slow-1 via MCP notifications/cancelled.
	writeReq(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":"slow-1"}}`)

	select {
	case <-waitCanceled:
	case <-time.After(2 * time.Second):
		t.Fatal("notifications/cancelled did not cancel in-flight tools/call")
	}

	select {
	case r := <-responses:
		if string(bytes.TrimSpace(r.ID)) != `"slow-1"` {
			t.Fatalf("expected slow-1 response after cancel, got id=%s", string(r.ID))
		}
		callRes := mustUnmarshalCallResult(t, r)
		if !callRes.IsError {
			t.Fatalf("expected canceled tool call to return isError=true, got %+v", callRes)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for canceled slow-1 response")
	}

	_ = inW.Close()
	select {
	case err := <-serveDone:
		if err != nil {
			t.Fatalf("Serve returned error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Serve did not exit after stdin EOF")
	}
}

// --- 2. Dynamic tools/list & Policy Gating ---

func TestToolsListDynamicRolesAndFallback(t *testing.T) {
	t.Run("injects available non-default roles without rigid enum", func(t *testing.T) {
		factory := &fakeBackendFactory{
			onRoles: func(ctx context.Context, connID int, params protocol.PeerRolesParams) (protocol.PeerRolesResult, error) {
				return protocol.PeerRolesResult{
					Roles: []protocol.ResolvedModelRole{
						{
							Name:            "default",
							Builtin:         true,
							Configured:      true,
							Available:       true,
							EffectiveTarget: protocol.ModelRoleTarget{Harness: protocol.HarnessCodex, Model: "gpt-5.4"},
							When:            "Primary model",
						},
						{
							Name:            "task",
							Builtin:         true,
							Configured:      true,
							Available:       true,
							EffectiveTarget: protocol.ModelRoleTarget{Harness: protocol.HarnessDroid, Model: "deepseek-v4.1-flash-1017"},
							When:            "Fast routine edits and exploration",
						},
						{
							Name:            "review",
							Builtin:         true,
							Configured:      true,
							Available:       true,
							EffectiveTarget: protocol.ModelRoleTarget{Harness: protocol.HarnessCodex, Model: "gpt-5.4", Effort: "high"},
							When:            "Independent code review",
						},
						{
							Name:            "plan",
							Builtin:         true,
							Configured:      false,
							Available:       false,
							EffectiveTarget: protocol.ModelRoleTarget{Harness: protocol.HarnessOMP},
							When:            "Should be excluded because unconfigured",
						},
						{
							Name:              "offline-custom",
							Configured:        true,
							Available:         false,
							UnavailableReason: "binary missing",
							EffectiveTarget:   protocol.ModelRoleTarget{Harness: protocol.HarnessOpenCode, Model: "o3"},
						},
						{
							Name:            "security",
							Configured:      true,
							Available:       true,
							EffectiveTarget: protocol.ModelRoleTarget{Harness: protocol.HarnessAntigravity, Model: "gemini-3-pro"},
							When:            "Security audit",
						},
					},
				}, nil
			},
		}

		resps, _ := runBatch(t, ServerOptions{
			Dial:      factory.dial,
			LookupEnv: envLookup(nil),
		}, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)

		var listRes ToolsListResult
		if err := json.Unmarshal(resps[0].Result, &listRes); err != nil {
			t.Fatalf("unmarshal tools/list: %v", err)
		}
		if len(listRes.Tools) != 3 {
			t.Fatalf("expected 3 tools, got %d", len(listRes.Tools))
		}
		delegate := listRes.Tools[0]
		if delegate.Name != ToolDelegate {
			t.Fatalf("first tool = %q, want %q", delegate.Name, ToolDelegate)
		}
		if !strings.Contains(delegate.Description, "- task [droid/deepseek-v4.1-flash-1017]: Fast routine edits and exploration") {
			t.Fatalf("delegate description missing task summary:\n%s", delegate.Description)
		}
		if !strings.Contains(delegate.Description, "- review [codex/gpt-5.4 (high)]: Independent code review") {
			t.Fatalf("delegate description missing review summary:\n%s", delegate.Description)
		}
		if !strings.Contains(delegate.Description, "- security [agy/gemini-3-pro]: Security audit") {
			t.Fatalf("delegate description missing custom role summary:\n%s", delegate.Description)
		}
		for _, excluded := range []string{"default", "plan", "offline-custom"} {
			if strings.Contains(delegate.Description, "- "+excluded) {
				t.Fatalf("delegate description should exclude %q:\n%s", excluded, delegate.Description)
			}
		}

		props := delegate.InputSchema["properties"].(map[string]any)
		roleProp := props["role"].(map[string]any)
		roleDesc, _ := roleProp["description"].(string)
		if !strings.Contains(roleDesc, "task, review, security") {
			t.Fatalf("role description should list available slugs, got %q", roleDesc)
		}
		if _, hasEnum := roleProp["enum"]; hasEnum {
			t.Fatalf("role property must not enforce rigid enum (found %v)", roleProp["enum"])
		}
		if factory.closeCount.Load() != factory.dialCount.Load() {
			t.Fatalf("backend connection leak: dialed=%d closed=%d", factory.dialCount.Load(), factory.closeCount.Load())
		}
	})

	t.Run("gracefully degrades to static schema when skeind unreachable", func(t *testing.T) {
		factory := &fakeBackendFactory{dialErr: errors.New("connection refused")}
		resps, stderr := runBatch(t, ServerOptions{
			Dial:      factory.dial,
			LookupEnv: envLookup(nil),
		}, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)

		if resps[0].Error != nil {
			t.Fatalf("tools/list must degrade gracefully without error, got %+v", resps[0].Error)
		}
		var listRes ToolsListResult
		if err := json.Unmarshal(resps[0].Result, &listRes); err != nil {
			t.Fatalf("unmarshal tools/list: %v", err)
		}
		if len(listRes.Tools) != 3 || listRes.Tools[0].Name != ToolDelegate {
			t.Fatalf("expected 3 fallback tools, got %+v", listRes.Tools)
		}
		if strings.Contains(listRes.Tools[0].Description, "Available roles:") {
			t.Fatalf("fallback description should not contain dynamic roles header: %s", listRes.Tools[0].Description)
		}
		if !strings.Contains(stderr, "roles discovery skipped") {
			t.Fatalf("expected stderr diagnostic on fallback, got %q", stderr)
		}
	})
}

func TestPolicyGating(t *testing.T) {
	t.Run("off policy returns empty tools array and blocks calls", func(t *testing.T) {
		factory := &fakeBackendFactory{}
		resps, _ := runBatch(t, ServerOptions{
			Dial:      factory.dial,
			LookupEnv: envLookup(map[string]string{EnvPeerPolicy: "off"}),
		},
			`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
			`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"skein_roles","arguments":{}}}`,
			`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"skein_delegate","arguments":{"role":"task","prompt":"hi"}}}`,
		)

		rList := findResponseByID(t, resps, "1")
		if string(bytes.TrimSpace(rList.Result)) != `{"tools":[]}` {
			t.Fatalf("off policy tools/list = %s, want {\"tools\":[]}", string(rList.Result))
		}
		if factory.dialCount.Load() != 0 {
			t.Fatalf("off policy should not dial backend, dialed=%d", factory.dialCount.Load())
		}
		for _, id := range []string{"2", "3"} {
			res := mustUnmarshalCallResult(t, findResponseByID(t, resps, id))
			if !res.IsError {
				t.Fatalf("id=%s expected isError=true under off policy", id)
			}
		}
	})

	t.Run("ambient_read exposes read-only tools and rejects write calls", func(t *testing.T) {
		factory := &fakeBackendFactory{
			onList: func(ctx context.Context, connID int, params protocol.PeerListParams) (protocol.PeerListResult, error) {
				return protocol.PeerListResult{ProjectID: "p1", Peers: []protocol.PeerPresence{}}, nil
			},
			onRoles: func(ctx context.Context, connID int, params protocol.PeerRolesParams) (protocol.PeerRolesResult, error) {
				return protocol.PeerRolesResult{Roles: []protocol.ResolvedModelRole{}}, nil
			},
		}

		resps, _ := runBatch(t, ServerOptions{
			Dial:      factory.dial,
			LookupEnv: envLookup(map[string]string{EnvPeerPolicy: "ambient_read"}),
		},
			`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
			`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"skein_delegate","arguments":{"role":"task","prompt":"nope"}}}`,
			`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"skein_peers","arguments":{"action":"send","session_id":"s1","message":"hi"}}}`,
			`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"skein_peers","arguments":{"action":"ask","session_id":"s1","message":"hi"}}}`,
			`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"skein_peers","arguments":{"action":"wait","session_id":"s1"}}}`,
			`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"skein_peers","arguments":{"action":"list"}}}`,
			`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"skein_roles"}}`,
		)

		rList := findResponseByID(t, resps, "1")
		var listRes ToolsListResult
		if err := json.Unmarshal(rList.Result, &listRes); err != nil {
			t.Fatalf("unmarshal tools/list: %v", err)
		}
		if len(listRes.Tools) != 2 || listRes.Tools[0].Name != ToolRoles || listRes.Tools[1].Name != ToolPeers {
			t.Fatalf("ambient_read should expose [skein_roles, skein_peers], got %+v", listRes.Tools)
		}
		props := listRes.Tools[1].InputSchema["properties"].(map[string]any)
		actionEnum := props["action"].(map[string]any)["enum"].([]any)
		if len(actionEnum) != 3 || actionEnum[0] != "list" || actionEnum[1] != "read" || actionEnum[2] != "diff" {
			t.Fatalf("ambient_read skein_peers action enum = %v, want [list read diff]", actionEnum)
		}

		// Disallowed calls return isError=true.
		for _, id := range []string{"2", "3", "4", "5"} {
			res := mustUnmarshalCallResult(t, findResponseByID(t, resps, id))
			if !res.IsError {
				t.Fatalf("id=%s expected isError=true in ambient_read mode, got %+v", id, res)
			}
		}
		// Read-only calls succeed.
		for _, id := range []string{"6", "7"} {
			res := mustUnmarshalCallResult(t, findResponseByID(t, resps, id))
			if res.IsError {
				t.Fatalf("id=%s expected success in ambient_read mode, got %+v", id, res)
			}
		}
	})

	for _, policy := range []string{"", "auto_collaborate", "ask_on_wake"} {
		t.Run("full policy "+policy, func(t *testing.T) {
			factory := &fakeBackendFactory{}
			resps, _ := runBatch(t, ServerOptions{
				Dial:      factory.dial,
				LookupEnv: envLookup(map[string]string{EnvPeerPolicy: policy}),
			}, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
			var listRes ToolsListResult
			if err := json.Unmarshal(resps[0].Result, &listRes); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			if len(listRes.Tools) != 3 {
				t.Fatalf("policy %q expected 3 tools, got %d", policy, len(listRes.Tools))
			}
		})
	}
}

// --- 3. skein_delegate ---

func TestDelegateSingleFlatTask(t *testing.T) {
	var (
		gotSpawn protocol.PeerSpawnParams
		gotWait  protocol.PeerWaitParams
	)
	factory := &fakeBackendFactory{
		onSpawn: func(ctx context.Context, connID int, params protocol.PeerSpawnParams, timeout time.Duration) (protocol.PeerSpawnResult, error) {
			gotSpawn = params
			return protocol.PeerSpawnResult{
				Session: protocol.Session{
					ID:      "child-flat-1",
					Role:    "review",
					Harness: protocol.HarnessCodex,
					Model:   "gpt-5.4",
					Status:  protocol.SessionRunning,
				},
				Dispatched: true,
			}, nil
		},
		onWait: func(ctx context.Context, connID int, params protocol.PeerWaitParams) (protocol.PeerWaitResult, error) {
			gotWait = params
			return protocol.PeerWaitResult{
				Matched:      true,
				Presence:     &protocol.PeerPresence{SessionID: "child-flat-1", Status: protocol.SessionIdle},
				FinalReply:   "LGTM with one minor note.",
				ChangedFiles: []string{"internal/foo.go"},
				DurationMs:   420,
			}, nil
		},
	}

	resps, _ := runBatch(t, ServerOptions{
		Dial:      factory.dial,
		LookupEnv: envLookup(nil),
	}, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"skein_delegate","arguments":{"context":"Repo: skein","role":"review","model":"gpt-5.4","effort":"high","title":"Review diff","prompt":"Audit internal/foo.go","worktree":true,"ephemeral":false,"timeout_seconds":90}}}`)

	callRes := mustUnmarshalCallResult(t, resps[0])
	if callRes.IsError {
		t.Fatalf("expected success, got error: %s", callRes.Content[0].Text)
	}
	if gotSpawn.Role != "review" || gotSpawn.Model != "gpt-5.4" || gotSpawn.ReasoningEffort != "high" ||
		gotSpawn.Title != "Review diff" || !gotSpawn.CreateWorktree ||
		gotSpawn.Ephemeral == nil || *gotSpawn.Ephemeral != false {
		t.Fatalf("unexpected spawn params: %+v", gotSpawn)
	}
	if gotSpawn.Prompt != "Repo: skein\n\nAudit internal/foo.go" {
		t.Fatalf("unexpected prompt with context: %q", gotSpawn.Prompt)
	}
	if gotWait.TargetSessionID != "child-flat-1" || gotWait.Until != "idle" || gotWait.TimeoutMS != 90000 {
		t.Fatalf("unexpected wait params: %+v", gotWait)
	}

	var out DelegateResult
	if err := json.Unmarshal([]byte(callRes.Content[0].Text), &out); err != nil {
		t.Fatalf("unmarshal DelegateResult: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(out.Results))
	}
	r := out.Results[0]
	if r.Index != 0 || r.SessionID != "child-flat-1" || r.Role != "review" ||
		r.Harness != "codex" || r.Model != "gpt-5.4" || r.Status != "idle" ||
		r.TimedOut || r.Reply != "LGTM with one minor note." || r.Error != "" {
		t.Fatalf("unexpected delegate result item: %+v", r)
	}
	if factory.dialCount.Load() != 1 || factory.closeCount.Load() != 1 {
		t.Fatalf("expected 1 dial and 1 close, got dial=%d close=%d", factory.dialCount.Load(), factory.closeCount.Load())
	}
}

func TestDelegateBatchParallelFanOutAndPartialFailure(t *testing.T) {
	// Barrier ensures task 0 and task 2 genuinely run Wait concurrently on distinct connections.
	var (
		mu             sync.Mutex
		inWaitCount    int
		barrierRelease = make(chan struct{})
		waitConnIDs    = make(map[string]int)
		spawnedPrompts = make(map[string]string)
	)

	factory := &fakeBackendFactory{
		onSpawn: func(ctx context.Context, connID int, params protocol.PeerSpawnParams, timeout time.Duration) (protocol.PeerSpawnResult, error) {
			mu.Lock()
			spawnedPrompts[params.Title] = params.Prompt
			mu.Unlock()

			if params.Title == "fail-task" {
				return protocol.PeerSpawnResult{}, errors.New("daemon rejected role")
			}
			sessID := "sess-" + params.Title
			return protocol.PeerSpawnResult{
				Session: protocol.Session{
					ID:      sessID,
					Role:    params.Role,
					Harness: protocol.HarnessDroid,
					Model:   "deepseek-v4.1-flash-1017",
					Status:  protocol.SessionRunning,
				},
				Dispatched: true,
			}, nil
		},
		onWait: func(ctx context.Context, connID int, params protocol.PeerWaitParams) (protocol.PeerWaitResult, error) {
			mu.Lock()
			waitConnIDs[params.TargetSessionID] = connID
			inWaitCount++
			if inWaitCount == 2 {
				close(barrierRelease)
			}
			mu.Unlock()

			select {
			case <-barrierRelease:
			case <-time.After(3 * time.Second):
				return protocol.PeerWaitResult{}, errors.New("parallel wait barrier timed out — tasks did not run concurrently")
			}

			return protocol.PeerWaitResult{
				Matched:    true,
				Presence:   &protocol.PeerPresence{SessionID: params.TargetSessionID, Status: protocol.SessionIdle},
				FinalReply: "done:" + params.TargetSessionID,
			}, nil
		},
	}

	req := `{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"skein_delegate","arguments":{` +
		`"context":"Shared spec v1",` +
		`"tasks":[` +
		`{"role":"task","title":"t0","prompt":"Do A"},` +
		`{"role":"task","title":"fail-task","prompt":"Do B"},` +
		`{"harness":"droid","title":"t2","prompt":"Do C"}` +
		`]}}}`

	resps, _ := runBatch(t, ServerOptions{
		Dial:      factory.dial,
		LookupEnv: envLookup(nil),
	}, req)

	callRes := mustUnmarshalCallResult(t, resps[0])
	if callRes.IsError {
		t.Fatalf("partial failure must set isError=false, got text=%s", callRes.Content[0].Text)
	}

	var out DelegateResult
	if err := json.Unmarshal([]byte(callRes.Content[0].Text), &out); err != nil {
		t.Fatalf("unmarshal DelegateResult: %v", err)
	}
	if len(out.Results) != 3 {
		t.Fatalf("expected 3 results in order, got %d", len(out.Results))
	}

	// Verify order preserved and partial failure isolated.
	if out.Results[0].Index != 0 || out.Results[0].SessionID != "sess-t0" || out.Results[0].Reply != "done:sess-t0" || out.Results[0].Error != "" {
		t.Fatalf("unexpected results[0]: %+v", out.Results[0])
	}
	if out.Results[1].Index != 1 || out.Results[1].Status != "error" || !strings.Contains(out.Results[1].Error, "daemon rejected role") {
		t.Fatalf("unexpected results[1]: %+v", out.Results[1])
	}
	if out.Results[2].Index != 2 || out.Results[2].SessionID != "sess-t2" || out.Results[2].Reply != "done:sess-t2" || out.Results[2].Error != "" {
		t.Fatalf("unexpected results[2]: %+v", out.Results[2])
	}

	// Verify each concurrent Wait used a distinct backend connection and all connections closed.
	if waitConnIDs["sess-t0"] == waitConnIDs["sess-t2"] {
		t.Fatalf("parallel waits reused the same backend connection: %+v", waitConnIDs)
	}
	if factory.dialCount.Load() != 3 || factory.closeCount.Load() != 3 {
		t.Fatalf("expected 3 dials and 3 closes, got dial=%d close=%d", factory.dialCount.Load(), factory.closeCount.Load())
	}

	// Verify shared context was prepended to every task prompt.
	for title, wantSuffix := range map[string]string{"t0": "Do A", "fail-task": "Do B", "t2": "Do C"} {
		want := "Shared spec v1\n\n" + wantSuffix
		if spawnedPrompts[title] != want {
			t.Fatalf("prompt[%s] = %q, want %q", title, spawnedPrompts[title], want)
		}
	}
}

func TestDelegateAllFailSetsIsError(t *testing.T) {
	factory := &fakeBackendFactory{
		onSpawn: func(ctx context.Context, connID int, params protocol.PeerSpawnParams, timeout time.Duration) (protocol.PeerSpawnResult, error) {
			return protocol.PeerSpawnResult{
				Session: protocol.Session{ID: "s-wait-fail", Role: params.Role, Harness: protocol.HarnessCodex, Status: protocol.SessionRunning},
			}, nil
		},
		onWait: func(ctx context.Context, connID int, params protocol.PeerWaitParams) (protocol.PeerWaitResult, error) {
			return protocol.PeerWaitResult{}, errors.New("wait transport closed")
		},
	}

	resps, _ := runBatch(t, ServerOptions{
		Dial:      factory.dial,
		LookupEnv: envLookup(nil),
	}, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"skein_delegate","arguments":{"tasks":[{"role":"task","prompt":"one"},{"role":"review","prompt":"two"}]}}}`)

	callRes := mustUnmarshalCallResult(t, resps[0])
	if !callRes.IsError {
		t.Fatalf("when all tasks fail, isError must be true; got %+v", callRes)
	}
	var out DelegateResult
	if err := json.Unmarshal([]byte(callRes.Content[0].Text), &out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(out.Results) != 2 || out.Results[0].SessionID != "s-wait-fail" || out.Results[0].Error == "" || out.Results[1].Error == "" {
		t.Fatalf("unexpected all-failed result: %+v", out)
	}
}

func TestDelegateWaitFalseTimeoutClampAndValidation(t *testing.T) {
	var (
		mu          sync.Mutex
		waitCalled  atomic.Int32
		waitTimeMSs []int
	)
	factory := &fakeBackendFactory{
		onSpawn: func(ctx context.Context, connID int, params protocol.PeerSpawnParams, timeout time.Duration) (protocol.PeerSpawnResult, error) {
			return protocol.PeerSpawnResult{
				Session:    protocol.Session{ID: "s-" + params.Title, Harness: protocol.HarnessOMP, Status: protocol.SessionRunning},
				Dispatched: true,
			}, nil
		},
		onWait: func(ctx context.Context, connID int, params protocol.PeerWaitParams) (protocol.PeerWaitResult, error) {
			waitCalled.Add(1)
			mu.Lock()
			waitTimeMSs = append(waitTimeMSs, params.TimeoutMS)
			mu.Unlock()
			return protocol.PeerWaitResult{Matched: false, TimedOut: true}, nil
		},
	}

	resps, _ := runBatch(t, ServerOptions{
		Dial:      factory.dial,
		LookupEnv: envLookup(nil),
	},
		// wait=false must not call Wait.
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"skein_delegate","arguments":{"wait":false,"tasks":[{"harness":"omp","title":"a","prompt":"p1"},{"harness":"omp","title":"b","prompt":"p2"}]}}}`,
		// timeout_seconds=1 clamps to 5s (5000ms).
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"skein_delegate","arguments":{"harness":"omp","title":"min","prompt":"p","timeout_seconds":1}}}`,
		// timeout_seconds=9999 clamps to 600s (600000ms).
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"skein_delegate","arguments":{"harness":"omp","title":"max","prompt":"p","timeout_seconds":9999}}}`,
		// default timeout_seconds=300s (300000ms).
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"skein_delegate","arguments":{"harness":"omp","title":"def","prompt":"p"}}}`,
		// validation failures: empty args, missing prompt, missing role/harness, invalid harness, invalid role.
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"skein_delegate","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"skein_delegate","arguments":{"role":"task"}}}`,
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"skein_delegate","arguments":{"prompt":"orphan"}}}`,
		`{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"skein_delegate","arguments":{"harness":"pty","prompt":"nope"}}}`,
		`{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"skein_delegate","arguments":{"role":"Bad Role!","prompt":"nope"}}}`,
	)

	// id=1: wait=false
	r1 := mustUnmarshalCallResult(t, findResponseByID(t, resps, "1"))
	if r1.IsError {
		t.Fatalf("wait=false failed: %s", r1.Content[0].Text)
	}
	var out1 DelegateResult
	_ = json.Unmarshal([]byte(r1.Content[0].Text), &out1)
	if len(out1.Results) != 2 || out1.Results[0].SessionID != "s-a" || out1.Results[1].SessionID != "s-b" {
		t.Fatalf("unexpected wait=false results: %+v", out1)
	}

	// id=2,3,4: exactly 3 wait calls (none from id=1), with clamped timeouts.
	if waitCalled.Load() != 3 {
		t.Fatalf("waitCalled = %d, want 3", waitCalled.Load())
	}
	gotSet := map[int]bool{}
	for _, ms := range waitTimeMSs {
		gotSet[ms] = true
	}
	for _, want := range []int{5000, 300000, 600000} {
		if !gotSet[want] {
			t.Fatalf("expected wait TimeoutMS %d in %v", want, waitTimeMSs)
		}
	}

	// TimedOut from Wait is reported cleanly with isError=false.
	r2 := mustUnmarshalCallResult(t, findResponseByID(t, resps, "2"))
	if r2.IsError {
		t.Fatalf("timed_out wait should return isError=false, got %+v", r2)
	}
	var out2 DelegateResult
	_ = json.Unmarshal([]byte(r2.Content[0].Text), &out2)
	if !out2.Results[0].TimedOut {
		t.Fatalf("expected timed_out=true in result: %+v", out2.Results[0])
	}

	// id=5..9 validation errors.
	for _, id := range []string{"5", "6", "7", "8", "9"} {
		res := mustUnmarshalCallResult(t, findResponseByID(t, resps, id))
		if !res.IsError {
			t.Fatalf("validation case id=%s should return isError=true, got %+v", id, res)
		}
	}
}

func TestDelegateConcurrencyCapAtSix(t *testing.T) {
	var (
		active    atomic.Int32
		maxActive atomic.Int32
	)
	factory := &fakeBackendFactory{
		onSpawn: func(ctx context.Context, connID int, params protocol.PeerSpawnParams, timeout time.Duration) (protocol.PeerSpawnResult, error) {
			cur := active.Add(1)
			for {
				prev := maxActive.Load()
				if cur <= prev || maxActive.CompareAndSwap(prev, cur) {
					break
				}
			}
			time.Sleep(25 * time.Millisecond)
			active.Add(-1)
			return protocol.PeerSpawnResult{
				Session:    protocol.Session{ID: "cap-" + params.Title, Harness: protocol.HarnessDroid, Status: protocol.SessionRunning},
				Dispatched: true,
			}, nil
		},
	}

	tasks := make([]map[string]any, 0, 8)
	for i := 0; i < 8; i++ {
		tasks = append(tasks, map[string]any{
			"harness": "droid",
			"title":   fmt.Sprintf("k%d", i),
			"prompt":  fmt.Sprintf("task %d", i),
		})
	}
	reqBytes, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]any{
			"name": ToolDelegate,
			"arguments": map[string]any{
				"wait":  false,
				"tasks": tasks,
			},
		},
	})

	resps, _ := runBatch(t, ServerOptions{
		Dial:      factory.dial,
		LookupEnv: envLookup(nil),
	}, string(reqBytes))

	callRes := mustUnmarshalCallResult(t, resps[0])
	if callRes.IsError {
		t.Fatalf("unexpected error: %s", callRes.Content[0].Text)
	}
	var out DelegateResult
	if err := json.Unmarshal([]byte(callRes.Content[0].Text), &out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(out.Results) != 8 {
		t.Fatalf("expected 8 results, got %d", len(out.Results))
	}
	for i, r := range out.Results {
		if r.Index != i || r.SessionID != fmt.Sprintf("cap-k%d", i) {
			t.Fatalf("result[%d] out of order or mismatched: %+v", i, r)
		}
	}
	if peak := maxActive.Load(); peak > maxDelegateConcurrency {
		t.Fatalf("peak concurrency = %d, must not exceed %d", peak, maxDelegateConcurrency)
	}
	if factory.dialCount.Load() != 8 || factory.closeCount.Load() != 8 {
		t.Fatalf("expected 8 dials and 8 closes, got dial=%d close=%d", factory.dialCount.Load(), factory.closeCount.Load())
	}
}

// --- 4. skein_roles & skein_peers ---

func TestRolesAndPeersDispatch(t *testing.T) {
	var (
		mu              sync.Mutex
		gotListParams   protocol.PeerListParams
		gotDigestParams []protocol.PeerDigestParams
		gotDiffParams   protocol.PeerDiffParams
		gotSendParams   protocol.PeerSendParams
		gotAskParams    peercli.AskParams
		gotWaitParams   protocol.PeerWaitParams
		harnessesCalled atomic.Int32
	)

	factory := &fakeBackendFactory{
		onRoles: func(ctx context.Context, connID int, params protocol.PeerRolesParams) (protocol.PeerRolesResult, error) {
			return protocol.PeerRolesResult{
				Roles: []protocol.ResolvedModelRole{
					{Name: "task", Configured: true, Available: true, EffectiveTarget: protocol.ModelRoleTarget{Harness: protocol.HarnessDroid, Model: "flash"}},
				},
			}, nil
		},
		onHarnesses: func(ctx context.Context, connID int, params protocol.PeerHarnessesParams) (protocol.PeerHarnessesResult, error) {
			harnessesCalled.Add(1)
			return protocol.PeerHarnessesResult{
				Harnesses: []protocol.HarnessInfo{
					{Kind: protocol.HarnessDroid, DisplayName: "Droid", Available: true},
				},
			}, nil
		},
		onList: func(ctx context.Context, connID int, params protocol.PeerListParams) (protocol.PeerListResult, error) {
			mu.Lock()
			gotListParams = params
			mu.Unlock()
			return protocol.PeerListResult{
				ProjectID: "proj-1",
				Peers:     []protocol.PeerPresence{{SessionID: "s-peer", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle}},
				Policy:    protocol.DefaultPeerPolicy(),
			}, nil
		},
		onDigest: func(ctx context.Context, connID int, params protocol.PeerDigestParams) (protocol.PeerDigestResult, error) {
			mu.Lock()
			gotDigestParams = append(gotDigestParams, params)
			mu.Unlock()
			return protocol.PeerDigestResult{SessionID: params.TargetSessionID, Mode: params.Mode, Summary: "ok"}, nil
		},
		onDiff: func(ctx context.Context, connID int, params protocol.PeerDiffParams) (protocol.PeerDiffResult, error) {
			mu.Lock()
			gotDiffParams = params
			mu.Unlock()
			return protocol.PeerDiffResult{SessionID: params.TargetSessionID, Patch: "+line"}, nil
		},
		onSend: func(ctx context.Context, connID int, params protocol.PeerSendParams) (protocol.PeerSendResult, error) {
			mu.Lock()
			gotSendParams = params
			mu.Unlock()
			return protocol.PeerSendResult{
				Message: protocol.PeerMessage{ID: "msg-1", ToSessionID: params.ToSessionID, Body: params.Body},
				Woke:    params.Wake,
				Steered: params.Steer,
			}, nil
		},
		onAsk: func(ctx context.Context, connID int, params peercli.AskParams) (peercli.AskResult, error) {
			mu.Lock()
			gotAskParams = params
			mu.Unlock()
			return peercli.AskResult{
				Sent: protocol.PeerSendResult{Message: protocol.PeerMessage{ID: "q-1"}},
				Wait: protocol.PeerWaitResult{Matched: true, FinalReply: "answer-1"},
			}, nil
		},
		onWait: func(ctx context.Context, connID int, params protocol.PeerWaitParams) (protocol.PeerWaitResult, error) {
			mu.Lock()
			gotWaitParams = params
			mu.Unlock()
			return protocol.PeerWaitResult{Matched: true, FinalReply: "idle-now"}, nil
		},
	}

	resps, _ := runBatch(t, ServerOptions{
		Dial:      factory.dial,
		LookupEnv: envLookup(nil),
	},
		`{"jsonrpc":"2.0","id":"r1","method":"tools/call","params":{"name":"skein_roles","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":"r2","method":"tools/call","params":{"name":"skein_roles","arguments":{"include_harnesses":true}}}`,
		`{"jsonrpc":"2.0","id":"p-list","method":"tools/call","params":{"name":"skein_peers","arguments":{"action":"list","include_self":true}}}`,
		`{"jsonrpc":"2.0","id":"p-read","method":"tools/call","params":{"name":"skein_peers","arguments":{"action":"read","session_id":"s-peer"}}}`,
		`{"jsonrpc":"2.0","id":"p-read-full","method":"tools/call","params":{"name":"skein_peers","arguments":{"action":"read","session_id":"s-peer","full":true}}}`,
		`{"jsonrpc":"2.0","id":"p-diff","method":"tools/call","params":{"name":"skein_peers","arguments":{"action":"diff","session_id":"s-peer"}}}`,
		`{"jsonrpc":"2.0","id":"p-send","method":"tools/call","params":{"name":"skein_peers","arguments":{"action":"send","session_id":"s-peer","message":"hello","wake":true,"steer":true}}}`,
		`{"jsonrpc":"2.0","id":"p-ask","method":"tools/call","params":{"name":"skein_peers","arguments":{"action":"ask","session_id":"s-peer","message":"status?","timeout_seconds":42}}}`,
		`{"jsonrpc":"2.0","id":"p-wait","method":"tools/call","params":{"name":"skein_peers","arguments":{"action":"wait","session_id":"s-peer","until":"turn_completed","timeout_seconds":15}}}`,
		`{"jsonrpc":"2.0","id":"p-bad","method":"tools/call","params":{"name":"skein_peers","arguments":{"action":"read"}}}`,
		`{"jsonrpc":"2.0","id":"unknown-tool","method":"tools/call","params":{"name":"does_not_exist","arguments":{}}}`,
	)

	// skein_roles without include_harnesses
	r1 := mustUnmarshalCallResult(t, findResponseByID(t, resps, `"r1"`))
	if r1.IsError {
		t.Fatalf("r1 failed: %s", r1.Content[0].Text)
	}
	var outR1 RolesOutput
	_ = json.Unmarshal([]byte(r1.Content[0].Text), &outR1)
	if len(outR1.Roles) != 1 || len(outR1.Harnesses) != 0 {
		t.Fatalf("unexpected r1 output: %+v", outR1)
	}

	// skein_roles with include_harnesses=true
	r2 := mustUnmarshalCallResult(t, findResponseByID(t, resps, `"r2"`))
	if r2.IsError {
		t.Fatalf("r2 failed: %s", r2.Content[0].Text)
	}
	var outR2 RolesOutput
	_ = json.Unmarshal([]byte(r2.Content[0].Text), &outR2)
	if len(outR2.Roles) != 1 || len(outR2.Harnesses) != 1 || harnessesCalled.Load() != 1 {
		t.Fatalf("unexpected r2 output: %+v (harnessesCalled=%d)", outR2, harnessesCalled.Load())
	}

	for _, id := range []string{`"p-list"`, `"p-read"`, `"p-read-full"`, `"p-diff"`, `"p-send"`, `"p-ask"`, `"p-wait"`} {
		res := mustUnmarshalCallResult(t, findResponseByID(t, resps, id))
		if res.IsError {
			t.Fatalf("%s returned error: %s", id, res.Content[0].Text)
		}
	}

	if !gotListParams.IncludeSelf {
		t.Fatalf("expected list include_self=true")
	}
	if len(gotDigestParams) != 2 {
		t.Fatalf("expected 2 digest calls, got %d", len(gotDigestParams))
	}
	modes := map[string]bool{gotDigestParams[0].Mode: true, gotDigestParams[1].Mode: true}
	if !modes[""] || !modes["full"] {
		t.Fatalf("expected delta (\"\") and \"full\" digest modes, got %+v", gotDigestParams)
	}
	if gotDiffParams.TargetSessionID != "s-peer" {
		t.Fatalf("unexpected diff params: %+v", gotDiffParams)
	}
	if gotSendParams.ToSessionID != "s-peer" || gotSendParams.Body != "hello" || !gotSendParams.Wake || !gotSendParams.Steer {
		t.Fatalf("unexpected send params: %+v", gotSendParams)
	}
	if gotAskParams.TargetSessionID != "s-peer" || gotAskParams.Body != "status?" || gotAskParams.Timeout != 42*time.Second {
		t.Fatalf("unexpected ask params: %+v", gotAskParams)
	}
	if gotWaitParams.TargetSessionID != "s-peer" || gotWaitParams.Until != "turn_completed" || gotWaitParams.TimeoutMS != 15000 {
		t.Fatalf("unexpected wait params: %+v", gotWaitParams)
	}

	// Missing session_id and unknown tool both return CallToolResult{isError: true}.
	if !mustUnmarshalCallResult(t, findResponseByID(t, resps, `"p-bad"`)).IsError {
		t.Fatal("expected p-bad to return isError=true")
	}
	if !mustUnmarshalCallResult(t, findResponseByID(t, resps, `"unknown-tool"`)).IsError {
		t.Fatal("expected unknown-tool to return isError=true")
	}
}

func TestScannerSupportsLinesLargerThan8MB(t *testing.T) {
	largeBody := strings.Repeat("x", 9*1024*1024) // 9 MiB (> 8 MiB requirement)
	var gotLen int
	factory := &fakeBackendFactory{
		onSend: func(ctx context.Context, connID int, params protocol.PeerSendParams) (protocol.PeerSendResult, error) {
			gotLen = len(params.Body)
			return protocol.PeerSendResult{
				Message: protocol.PeerMessage{ID: "big-1", ToSessionID: params.ToSessionID},
			}, nil
		},
	}

	reqPayload, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]any{
			"name": ToolPeers,
			"arguments": map[string]any{
				"action":     "send",
				"session_id": "s-big",
				"message":    largeBody,
			},
		},
	})
	if err != nil {
		t.Fatalf("marshal large request: %v", err)
	}

	resps, _ := runBatch(t, ServerOptions{
		Dial:      factory.dial,
		LookupEnv: envLookup(nil),
	}, string(reqPayload))

	res := mustUnmarshalCallResult(t, resps[0])
	if res.IsError {
		t.Fatalf("large line request failed: %s", res.Content[0].Text)
	}
	if gotLen != len(largeBody) {
		t.Fatalf("received body length = %d, want %d", gotLen, len(largeBody))
	}
}

// --- 5. End-to-End cmd/skeind `mcp-peer` Subcommand Routing ---

func TestSkeindMCPPeerSubcommandRoutingEndToEnd(t *testing.T) {
	const token = "skp_mcp_e2e_token"

	mux := http.NewServeMux()
	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		if transport.ExtractBearerToken(r) != token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		stream := transport.NewWSStream(conn, protocol.TransportLocal, nil)
		defer func() { _ = stream.Close() }()

		for {
			raw, err := stream.ReadFrame(r.Context())
			if err != nil {
				return
			}
			var req protocol.Request
			if err := json.Unmarshal(raw, &req); err != nil {
				return
			}
			switch req.Method {
			case protocol.MethodAuthHandshake:
				resp, _ := protocol.NewResponse(*req.ID, protocol.AuthHandshakeResponse{
					HostID:        "local",
					HostName:      "mock-host",
					DaemonVersion: "0.1.0-test",
					SchemaVersion: protocol.SchemaVersion,
					ZeroTelemetry: true,
				})
				b, _ := json.Marshal(resp)
				_ = stream.WriteFrame(r.Context(), b)

			case protocol.MethodPeerRoles:
				resp, _ := protocol.NewResponse(*req.ID, protocol.PeerRolesResult{
					Roles: []protocol.ResolvedModelRole{
						{
							Name:            "task",
							Builtin:         true,
							Configured:      true,
							Available:       true,
							EffectiveTarget: protocol.ModelRoleTarget{Harness: protocol.HarnessDroid, Model: "deepseek-v4.1-flash-1017"},
							When:            "Routine tasks",
						},
					},
				})
				b, _ := json.Marshal(resp)
				_ = stream.WriteFrame(r.Context(), b)
			}
		}
	})
	wsSrv := httptest.NewServer(mux)
	defer wsSrv.Close()

	// Compile cmd/skeind binary to verify full compilation + `case "mcp-peer"` routing.
	binName := "skeind"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	binPath := filepath.Join(t.TempDir(), binName)
	buildCmd := exec.Command("go", "build", "-o", binPath, "github.com/xinghe98/skein/cmd/skeind")
	if buildOut, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("go build cmd/skeind failed: %v\n%s", err, string(buildOut))
	}

	skeinHome := filepath.Join(t.TempDir(), "unused-home")
	credPath := filepath.Join(t.TempDir(), "peer-cred.json")
	wsURL := "ws" + strings.TrimPrefix(wsSrv.URL, "http") + "/ws"
	credPayload, _ := json.Marshal(peercli.Credentials{
		Addr:      wsSrv.URL,
		WSURL:     wsURL,
		Token:     token,
		SessionID: "sess-caller",
		ProjectID: "proj-e2e",
	})
	if err := os.WriteFile(credPath, credPayload, 0o600); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, binPath, "mcp-peer")
	cmd.Env = append(os.Environ(),
		"SKEIN_HOME="+skeinHome,
		peercli.EnvCredFile+"="+credPath,
		EnvPeerPolicy+"=auto_collaborate",
	)
	cmd.Stdin = strings.NewReader(strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05"}}`,
		`{"jsonrpc":"2.0","id":2,"method":"server/discover"}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"skein_roles","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"ping"}`,
	}, "\n") + "\n")

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		t.Fatalf("skeind mcp-peer failed: %v\nstderr=%s\nstdout=%s", err, stderr.String(), stdout.String())
	}

	var resps []rawRPCResponse
	sc := bufio.NewScanner(&stdout)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var r rawRPCResponse
		if err := json.Unmarshal(line, &r); err != nil {
			t.Fatalf("invalid stdout line %q: %v", string(line), err)
		}
		resps = append(resps, r)
	}
	if len(resps) != 5 {
		t.Fatalf("expected 5 responses, got %d (stderr=%q)", len(resps), stderr.String())
	}

	// tools/list should contain dynamic role from mock WS skeind.
	rTools := findResponseByID(t, resps, "3")
	var listRes ToolsListResult
	if err := json.Unmarshal(rTools.Result, &listRes); err != nil {
		t.Fatalf("unmarshal tools/list: %v", err)
	}
	if len(listRes.Tools) != 3 || !strings.Contains(listRes.Tools[0].Description, "deepseek-v4.1-flash-1017") {
		t.Fatalf("expected dynamic role in tools/list, got %+v", listRes.Tools)
	}

	// skein_roles call should return the mocked role over loopback WS.
	rRoles := mustUnmarshalCallResult(t, findResponseByID(t, resps, "4"))
	if rRoles.IsError || !strings.Contains(rRoles.Content[0].Text, "deepseek-v4.1-flash-1017") {
		t.Fatalf("unexpected skein_roles output: %+v", rRoles)
	}

	// Zero daemon startup invariant: SKEIN_HOME must remain untouched.
	if _, err := os.Stat(filepath.Join(skeinHome, "state.db")); !os.IsNotExist(err) {
		t.Fatalf("skeind mcp-peer must not initialize state.db, stat err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(skeinHome, "daemon.json")); !os.IsNotExist(err) {
		t.Fatalf("skeind mcp-peer must not create daemon.json, stat err=%v", err)
	}
}

func TestZeroMyGoDependency(t *testing.T) {
	cmd := exec.Command("go", "list", "-deps", "github.com/xinghe98/skein/internal/peermcp")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list -deps failed: %v\n%s", err, string(out))
	}
	for _, pkg := range strings.Split(string(out), "\n") {
		pkg = strings.TrimSpace(pkg)
		if strings.Contains(pkg, "github.com/egoist/mygo") {
			t.Fatalf("architecture boundary violation: internal/peermcp must not depend on mygo, found %q", pkg)
		}
	}
	// Verify zero unexpected direct external imports in production package.
	cmdDirect := exec.Command("go", "list", "-f", "{{range .Imports}}{{println .}}{{end}}", "github.com/xinghe98/skein/internal/peermcp")
	directOut, err := cmdDirect.CombinedOutput()
	if err != nil {
		t.Fatalf("go list imports failed: %v\n%s", err, string(directOut))
	}
	for _, imp := range strings.Split(string(directOut), "\n") {
		imp = strings.TrimSpace(imp)
		if imp == "" {
			continue
		}
		if strings.Contains(imp, ".") && !strings.HasPrefix(imp, "github.com/xinghe98/skein/") {
			t.Fatalf("internal/peermcp production code must not import external dependency %q", imp)
		}
	}
	if fmt.Sprintf("%s", ServerName) == "" {
		t.Fatal("ServerName must be non-empty")
	}
}
