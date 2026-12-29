package peercli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

func envLookup(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		v, ok := m[k]
		return v, ok
	}
}

func TestDiscoverCredentialsPriorityAndValidation(t *testing.T) {
	t.Run("cred_file_takes_priority_over_env", func(t *testing.T) {
		credPath := filepath.Join(t.TempDir(), "peer-cred.json")
		payload := `{
			"addr": "http://127.0.0.1:18971",
			"ws_url": "ws://127.0.0.1:18971/ws",
			"token": "skp_from_file",
			"session_id": "sess-file",
			"project_id": "proj-file"
		}`
		if err := os.WriteFile(credPath, []byte(payload), 0o600); err != nil {
			t.Fatal(err)
		}

		creds, err := DiscoverCredentials(envLookup(map[string]string{
			EnvCredFile:  credPath,
			EnvAddr:      "http://127.0.0.1:19999",
			EnvToken:     "skp_from_env",
			EnvSessionID: "sess-env",
			EnvProjectID: "proj-env",
		}))
		if err != nil {
			t.Fatalf("DiscoverCredentials failed: %v", err)
		}
		if creds.WSURL != "ws://127.0.0.1:18971/ws" ||
			creds.Token != "skp_from_file" ||
			creds.SessionID != "sess-file" ||
			creds.ProjectID != "proj-file" {
			t.Fatalf("unexpected credentials from file: %+v", creds)
		}
	})

	t.Run("cred_file_derives_ws_url_from_addr", func(t *testing.T) {
		credPath := filepath.Join(t.TempDir(), "peer-cred-addr.json")
		if err := os.WriteFile(credPath, []byte(`{"addr":"http://127.0.0.1:18972/","token":"skp_addr"}`), 0o600); err != nil {
			t.Fatal(err)
		}
		creds, err := DiscoverCredentials(envLookup(map[string]string{
			EnvCredFile:  credPath,
			EnvSessionID: "sess-fallback",
			EnvProjectID: "proj-fallback",
		}))
		if err != nil {
			t.Fatalf("DiscoverCredentials failed: %v", err)
		}
		if creds.WSURL != "ws://127.0.0.1:18972/ws" || creds.SessionID != "sess-fallback" || creds.ProjectID != "proj-fallback" {
			t.Fatalf("unexpected derived credentials: %+v", creds)
		}
	})

	t.Run("env_fallback_derives_ws_url", func(t *testing.T) {
		for _, tc := range []struct {
			in   string
			want string
		}{
			{"http://127.0.0.1:18971", "ws://127.0.0.1:18971/ws"},
			{"http://127.0.0.1:18971/", "ws://127.0.0.1:18971/ws"},
			{"http://localhost:18971/ws", "ws://localhost:18971/ws"},
			{"ws://127.0.0.1:18971/ws", "ws://127.0.0.1:18971/ws"},
			{"127.0.0.1:18971", "ws://127.0.0.1:18971/ws"},
			{"http://[::1]:18971", "ws://[::1]:18971/ws"},
		} {
			creds, err := DiscoverCredentials(envLookup(map[string]string{
				EnvAddr:      tc.in,
				EnvToken:     "skp_env_tok",
				EnvSessionID: "sess-1",
				EnvProjectID: "proj-1",
			}))
			if err != nil {
				t.Fatalf("DiscoverCredentials(%q) failed: %v", tc.in, err)
			}
			if creds.WSURL != tc.want {
				t.Fatalf("DeriveWSURL(%q) = %q, want %q", tc.in, creds.WSURL, tc.want)
			}
		}
	})

	t.Run("rejects_non_loopback_and_missing_creds", func(t *testing.T) {
		if _, err := DeriveWSURL("http://192.168.1.50:18971"); err == nil {
			t.Fatal("expected non-loopback IP to be rejected")
		}
		if _, err := DeriveWSURL("ws://example.com/ws"); err == nil {
			t.Fatal("expected non-loopback hostname to be rejected")
		}
		if _, err := DeriveWSURL("https://127.0.0.1:18971"); err == nil {
			t.Fatal("expected unsupported https:// scheme to be rejected")
		}
		if _, err := DiscoverCredentials(envLookup(map[string]string{})); !protocol.IsErrorCode(err, protocol.ErrUnauthorized) {
			t.Fatalf("expected ErrUnauthorized when missing creds, got %v", err)
		}
		if _, err := DiscoverCredentials(envLookup(map[string]string{
			EnvCredFile: filepath.Join(t.TempDir(), "missing.json"),
		})); !protocol.IsErrorCode(err, protocol.ErrUnauthorized) {
			t.Fatalf("expected ErrUnauthorized for missing cred file, got %v", err)
		}
		badJSON := filepath.Join(t.TempDir(), "bad.json")
		_ = os.WriteFile(badJSON, []byte("{broken"), 0o600)
		if _, err := DiscoverCredentials(envLookup(map[string]string{
			EnvCredFile: badJSON,
		})); !protocol.IsErrorCode(err, protocol.ErrInvalidParams) {
			t.Fatalf("expected ErrInvalidParams for broken cred JSON, got %v", err)
		}
	})
}

// --- Mock Loopback WebSocket JSON-RPC Server ---

type recordedRPC struct {
	Method string
	Params json.RawMessage
}

type mockPeerServer struct {
	t             *testing.T
	srv           *httptest.Server
	expectedToken string

	mu            sync.Mutex
	seenAuthHdrs  []string
	seenHandshakes []protocol.AuthHandshakeRequest
	calls         []recordedRPC
	emitNoise     bool
	handlers      map[string]func(params json.RawMessage) (any, *protocol.RPCError)
}

func newMockPeerServer(t *testing.T, expectedToken string) *mockPeerServer {
	t.Helper()
	m := &mockPeerServer{
		t:             t,
		expectedToken: expectedToken,
		handlers:      make(map[string]func(json.RawMessage) (any, *protocol.RPCError)),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/ws", m.handleWS)
	m.srv = httptest.NewServer(mux)
	t.Cleanup(m.srv.Close)
	return m
}

func (m *mockPeerServer) httpAddr() string {
	return m.srv.URL
}

func (m *mockPeerServer) wsURL() string {
	return "ws" + strings.TrimPrefix(m.srv.URL, "http") + "/ws"
}

func (m *mockPeerServer) on(method string, fn func(params json.RawMessage) (any, *protocol.RPCError)) {
	m.mu.Lock()
	m.handlers[method] = fn
	m.mu.Unlock()
}

func (m *mockPeerServer) recordedCalls() []recordedRPC {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]recordedRPC, len(m.calls))
	copy(out, m.calls)
	return out
}

func (m *mockPeerServer) handleWS(w http.ResponseWriter, r *http.Request) {
	hdrToken := transport.ExtractBearerToken(r)
	m.mu.Lock()
	m.seenAuthHdrs = append(m.seenAuthHdrs, hdrToken)
	m.mu.Unlock()

	if m.expectedToken != "" && hdrToken != m.expectedToken {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(protocol.NewRPCError(protocol.CodeUnauthorized, protocol.ErrUnauthorized, "invalid bearer token", nil))
		return
	}

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	stream := transport.NewWSStream(conn, protocol.TransportLocal, nil)
	defer func() { _ = stream.Close() }()

	authed := false
	for {
		raw, err := stream.ReadFrame(r.Context())
		if err != nil {
			return
		}
		var req protocol.Request
		if err := json.Unmarshal(raw, &req); err != nil {
			return
		}

		if req.Method == protocol.MethodAuthHandshake {
			var hs protocol.AuthHandshakeRequest
			_ = json.Unmarshal(req.Params, &hs)
			m.mu.Lock()
			m.seenHandshakes = append(m.seenHandshakes, hs)
			m.mu.Unlock()

			if m.expectedToken != "" && hs.Token != m.expectedToken {
				resp := protocol.NewErrorResponse(*req.ID, protocol.NewRPCError(protocol.CodeUnauthorized, protocol.ErrUnauthorized, "bad handshake token", nil))
				b, _ := json.Marshal(resp)
				_ = stream.WriteFrame(r.Context(), b)
				continue
			}
			authed = true
			resp, _ := protocol.NewResponse(*req.ID, protocol.AuthHandshakeResponse{
				HostID:        "local",
				HostName:      "test-host",
				DaemonVersion: "0.1.0-test",
				SchemaVersion: protocol.SchemaVersion,
				ZeroTelemetry: true,
			})
			b, _ := json.Marshal(resp)
			_ = stream.WriteFrame(r.Context(), b)
			continue
		}

		if !authed {
			resp := protocol.NewErrorResponse(*req.ID, protocol.NewRPCError(protocol.CodeUnauthorized, protocol.ErrUnauthorized, "handshake required", nil))
			b, _ := json.Marshal(resp)
			_ = stream.WriteFrame(r.Context(), b)
			continue
		}

		m.mu.Lock()
		m.calls = append(m.calls, recordedRPC{Method: req.Method, Params: append(json.RawMessage(nil), req.Params...)})
		fn := m.handlers[req.Method]
		emitNoise := m.emitNoise
		m.mu.Unlock()

		if emitNoise {
			notif, _ := protocol.NewNotification(protocol.NotifyHeartbeat, map[string]any{"ts": time.Now().UTC()})
			nb, _ := json.Marshal(notif)
			_ = stream.WriteFrame(r.Context(), nb)
		}

		if fn == nil {
			resp := protocol.NewErrorResponse(*req.ID, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, "unhandled method "+req.Method, nil))
			b, _ := json.Marshal(resp)
			_ = stream.WriteFrame(r.Context(), b)
			continue
		}

		res, rpcErr := fn(req.Params)
		var resp *protocol.Response
		if rpcErr != nil {
			resp = protocol.NewErrorResponse(*req.ID, rpcErr)
		} else {
			resp, _ = protocol.NewResponse(*req.ID, res)
		}
		b, _ := json.Marshal(resp)
		_ = stream.WriteFrame(r.Context(), b)
	}
}

func TestPeerCLIAllSubcommandsJSONAndText(t *testing.T) {
	srv := newMockPeerServer(t, "skp_secret_123")
	srv.emitNoise = true

	// Write credentials file to exercise priority-1 discovery.
	credFile := filepath.Join(t.TempDir(), "cred.json")
	credJSON, _ := json.Marshal(Credentials{
		Addr:      srv.httpAddr(),
		WSURL:     srv.wsURL(),
		Token:     "skp_secret_123",
		SessionID: "sess-caller",
		ProjectID: "proj-1",
	})
	if err := os.WriteFile(credFile, credJSON, 0o600); err != nil {
		t.Fatal(err)
	}
	baseEnv := envLookup(map[string]string{EnvCredFile: credFile})

	// 1. peer.list
	srv.on(protocol.MethodPeerList, func(raw json.RawMessage) (any, *protocol.RPCError) {
		var p protocol.PeerListParams
		_ = json.Unmarshal(raw, &p)
		if p.ProjectID != "proj-1" || p.CallerSessionID != "sess-caller" {
			return nil, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "unexpected list params", nil)
		}
		return protocol.PeerListResult{
			ProjectID: "proj-1",
			Peers: []protocol.PeerPresence{
				{
					SessionID:     "sess-b",
					ProjectID:     "proj-1",
					Title:         "API worker",
					Harness:       protocol.HarnessCodex,
					Branch:        "feat/api",
					Status:        protocol.SessionRunning,
					ActiveTool:    "edit",
					CurrentIntent: "Update handlers",
					TouchedFiles:  []string{"internal/api/handler.go"},
					LastSeq:       42,
				},
			},
			Overlaps: []protocol.FileOverlap{
				{ProjectID: "proj-1", FilePath: "internal/api/handler.go", SessionIDs: []string{"sess-caller", "sess-b"}, SameWorktree: false},
			},
			Claims: []protocol.PeerClaim{
				{ID: "clm-1", ProjectID: "proj-1", SessionID: "sess-b", PathGlob: "internal/api/**", Note: "API refactor"},
			},
			Policy: protocol.DefaultPeerPolicy(),
		}, nil
	})

	// 2. peer.digest
	srv.on(protocol.MethodPeerDigest, func(raw json.RawMessage) (any, *protocol.RPCError) {
		var p protocol.PeerDigestParams
		_ = json.Unmarshal(raw, &p)
		if p.TargetSessionID != "sess-b" || p.CallerSessionID != "sess-caller" {
			return nil, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "bad digest target", nil)
		}
		mode := p.Mode
		if mode == "" {
			mode = "delta"
		}
		return protocol.PeerDigestResult{
			SessionID:       p.TargetSessionID,
			ProjectID:       "proj-1",
			Harness:         protocol.HarnessCodex,
			Branch:          "feat/api",
			Status:          protocol.SessionIdle,
			Mode:            mode,
			FromSeq:         p.AfterSeq,
			ToSeq:           55,
			TokenCap:        p.TokenCap,
			EstimatedTokens: 120,
			DigestText:      "Completed handler refactor and unit tests.",
		}, nil
	})

	// 3. peer.diff
	srv.on(protocol.MethodPeerDiff, func(raw json.RawMessage) (any, *protocol.RPCError) {
		var p protocol.PeerDiffParams
		_ = json.Unmarshal(raw, &p)
		if p.TargetSessionID != "sess-b" || p.MaxBytes != 4096 {
			return nil, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "bad diff params", nil)
		}
		return protocol.PeerDiffResult{
			SessionID:      "sess-b",
			Branch:         "feat/api",
			Patch:          "diff --git a/a.go b/a.go\n+func New() {}\n",
			Files:          []protocol.DiffFileStat{{Path: "a.go", Status: "M", Additions: 1}},
			TotalAdditions: 1,
			TotalDeletions: 0,
		}, nil
	})

	// 4. peer.send
	srv.on(protocol.MethodPeerSend, func(raw json.RawMessage) (any, *protocol.RPCError) {
		var p protocol.PeerSendParams
		_ = json.Unmarshal(raw, &p)
		return protocol.PeerSendResult{
			Message: protocol.PeerMessage{
				ID:            "msg-100",
				ProjectID:     p.ProjectID,
				FromSessionID: p.FromSessionID,
				ToSessionID:   p.ToSessionID,
				Kind:          p.Kind,
				ReplyToID:     p.ReplyToID,
				Body:          p.Body,
				Artifacts:     p.Artifacts,
			},
			Woke:    p.Wake,
			Steered: p.Steer,
		}, nil
	})

	// 5. peer.messages
	srv.on(protocol.MethodPeerMessages, func(raw json.RawMessage) (any, *protocol.RPCError) {
		var p protocol.PeerMessagesParams
		_ = json.Unmarshal(raw, &p)
		if !p.UnreadOnly || !p.MarkRead || p.Limit != 5 || p.SessionID != "sess-caller" {
			return nil, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "unexpected messages params", nil)
		}
		return protocol.PeerMessagesResult{
			Messages: []protocol.PeerMessage{
				{
					ID:            "msg-99",
					FromSessionID: "sess-b",
					Kind:          protocol.PeerMsgAnswer,
					ReplyToID:     "msg-80",
					Body:          "Ready to integrate.",
					Artifacts:     []string{"internal/api/handler.go"},
				},
			},
			UnreadCount: 0,
		}, nil
	})

	// 6. peer.wait
	srv.on(protocol.MethodPeerWait, func(raw json.RawMessage) (any, *protocol.RPCError) {
		var p protocol.PeerWaitParams
		_ = json.Unmarshal(raw, &p)
		if p.Until == "reply" && p.ReplyToID == "msg-100" {
			return protocol.PeerWaitResult{
				Matched: true,
				Reason:  "reply_received",
				Reply: &protocol.PeerMessage{
					ID:            "msg-101",
					FromSessionID: "sess-b",
					Kind:          protocol.PeerMsgAnswer,
					ReplyToID:     "msg-100",
					Body:          "Use v2 endpoint.",
				},
			}, nil
		}
		return protocol.PeerWaitResult{
			Matched: true,
			Reason:  p.Until,
			Presence: &protocol.PeerPresence{
				SessionID: p.TargetSessionID,
				Status:    protocol.SessionWaitingApproval,
				LastSeq:   60,
			},
		}, nil
	})

	// 7. peer.claim
	srv.on(protocol.MethodPeerClaim, func(raw json.RawMessage) (any, *protocol.RPCError) {
		var p protocol.PeerClaimParams
		_ = json.Unmarshal(raw, &p)
		if p.Release {
			return protocol.PeerClaimResult{Claims: nil}, nil
		}
		return protocol.PeerClaimResult{
			Claims: []protocol.PeerClaim{
				{ID: "clm-2", ProjectID: p.ProjectID, SessionID: p.SessionID, PathGlob: p.Paths[0], Note: p.Note},
			},
		}, nil
	})

	run := func(args ...string) (int, string, string) {
		var out, errBuf bytes.Buffer
		code := Run(context.Background(), args, RunOptions{
			Stdout:    &out,
			Stderr:    &errBuf,
			LookupEnv: baseEnv,
		})
		return code, out.String(), errBuf.String()
	}

	// Test `list --json` and text
	code, out, errOut := run("list", "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("list --json failed: code=%d stderr=%q", code, errOut)
	}
	var listRes protocol.PeerListResult
	if err := json.Unmarshal([]byte(out), &listRes); err != nil || len(listRes.Peers) != 1 || listRes.Peers[0].SessionID != "sess-b" {
		t.Fatalf("unexpected list --json output: err=%v out=%q", err, out)
	}
	code, out, _ = run("list")
	if code != 0 || !strings.Contains(out, "sess-b") || !strings.Contains(out, "overlaps (1):") || !strings.Contains(out, "claims (1):") {
		t.Fatalf("unexpected list text output: code=%d out=%q", code, out)
	}

	// Test `read <session-id> --full --after-seq 10 --token-cap 300 --json` (flags AFTER positional!)
	code, out, errOut = run("read", "sess-b", "--full", "--after-seq", "10", "--token-cap", "300", "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("read --json failed: code=%d stderr=%q", code, errOut)
	}
	var digRes protocol.PeerDigestResult
	if err := json.Unmarshal([]byte(out), &digRes); err != nil || digRes.Mode != "full" || digRes.FromSeq != 10 || digRes.TokenCap != 300 {
		t.Fatalf("unexpected digest output: err=%v res=%+v", err, digRes)
	}
	code, out, _ = run("read", "sess-b", "--delta")
	if code != 0 || !strings.Contains(out, "mode=delta") || !strings.Contains(out, "Completed handler refactor") {
		t.Fatalf("unexpected read text output: code=%d out=%q", code, out)
	}

	// Test `diff <session-id> --max-bytes 4096 --json` and text
	code, out, errOut = run("diff", "sess-b", "--max-bytes", "4096", "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("diff --json failed: code=%d stderr=%q", code, errOut)
	}
	var diffRes protocol.PeerDiffResult
	if err := json.Unmarshal([]byte(out), &diffRes); err != nil || !strings.Contains(diffRes.Patch, "+func New()") {
		t.Fatalf("unexpected diff output: err=%v res=%+v", err, diffRes)
	}
	code, out, _ = run("diff", "sess-b", "--max-bytes", "4096")
	if code != 0 || !strings.Contains(out, "diff sess-b") || !strings.Contains(out, "+func New()") {
		t.Fatalf("unexpected diff text output: code=%d out=%q", code, out)
	}

	// Test `send <session-id> "<msg>" --wake --steer --kind handoff --reply-to msg-1 --artifact a.go --artifact b.go --json`
	code, out, errOut = run("send", "sess-b", "Please review", "--wake", "--steer", "--kind", "handoff", "--reply-to", "msg-1", "--artifact", "a.go", "--artifact", "b.go", "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("send --json failed: code=%d stderr=%q", code, errOut)
	}
	var sendRes protocol.PeerSendResult
	if err := json.Unmarshal([]byte(out), &sendRes); err != nil || !sendRes.Woke || !sendRes.Steered || sendRes.Message.Kind != protocol.PeerMsgHandoff || len(sendRes.Message.Artifacts) != 2 {
		t.Fatalf("unexpected send output: err=%v res=%+v", err, sendRes)
	}
	code, out, errOut = run("send", "sess-b", "--wake", "--", "-dashed body")
	if code != 0 || errOut != "" || !strings.Contains(out, "sent msg-100") {
		t.Fatalf("unexpected send text output: code=%d out=%q stderr=%q", code, out, errOut)
	}

	// Test `messages --unread --mark-read --limit 5 --json` and text
	code, out, errOut = run("messages", "--unread", "--mark-read", "--limit", "5", "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("messages --json failed: code=%d stderr=%q", code, errOut)
	}
	var msgsRes protocol.PeerMessagesResult
	if err := json.Unmarshal([]byte(out), &msgsRes); err != nil || len(msgsRes.Messages) != 1 || msgsRes.Messages[0].ID != "msg-99" {
		t.Fatalf("unexpected messages output: err=%v res=%+v", err, msgsRes)
	}
	code, out, _ = run("messages", "--unread", "--mark-read", "--limit", "5")
	if code != 0 || !strings.Contains(out, "Ready to integrate.") {
		t.Fatalf("unexpected messages text output: code=%d out=%q", code, out)
	}

	// Test `ask <session-id> "<msg>" --timeout 15s --json` (must send PeerMsgQuestion+Wake=true then wait with ReplyToID=msg-100)
	code, out, errOut = run("ask", "sess-b", "Which API version?", "--timeout", "15s", "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("ask --json failed: code=%d stderr=%q", code, errOut)
	}
	var askRes AskResult
	if err := json.Unmarshal([]byte(out), &askRes); err != nil ||
		askRes.Sent.Message.Kind != protocol.PeerMsgQuestion ||
		!askRes.Sent.Woke ||
		askRes.Wait.Reply == nil ||
		askRes.Wait.Reply.Body != "Use v2 endpoint." {
		t.Fatalf("unexpected ask output: err=%v res=%+v", err, askRes)
	}
	code, out, _ = run("ask", "sess-b", "Which API version?")
	if code != 0 || !strings.Contains(out, "Use v2 endpoint.") {
		t.Fatalf("unexpected ask text output: code=%d out=%q", code, out)
	}

	// Test `wait <session-id> --until waiting_approval --timeout 10s --json`
	code, out, errOut = run("wait", "sess-b", "--until", "waiting_approval", "--timeout", "10s", "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("wait --json failed: code=%d stderr=%q", code, errOut)
	}
	var waitRes protocol.PeerWaitResult
	if err := json.Unmarshal([]byte(out), &waitRes); err != nil || !waitRes.Matched || waitRes.Reason != "waiting_approval" {
		t.Fatalf("unexpected wait output: err=%v res=%+v", err, waitRes)
	}

	// Test `claim <path...> --note "..." --json` and `claim --release --json`
	code, out, errOut = run("claim", "internal/peercli/**", "cmd/skeind/peer_cmd.go", "--note", "slice B1", "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("claim --json failed: code=%d stderr=%q", code, errOut)
	}
	var claimRes protocol.PeerClaimResult
	if err := json.Unmarshal([]byte(out), &claimRes); err != nil || len(claimRes.Claims) != 1 || claimRes.Claims[0].Note != "slice B1" {
		t.Fatalf("unexpected claim output: err=%v res=%+v", err, claimRes)
	}
	code, out, errOut = run("claim", "--release", "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("claim --release --json failed: code=%d stderr=%q", code, errOut)
	}

	// Verify auth handshake schema was strictly used on every connection.
	srv.mu.Lock()
	hsCount := len(srv.seenHandshakes)
	firstHS := srv.seenHandshakes[0]
	firstHdr := srv.seenAuthHdrs[0]
	srv.mu.Unlock()
	if hsCount == 0 || firstHdr != "skp_secret_123" || firstHS.Token != "skp_secret_123" || firstHS.SchemaVersion != protocol.SchemaVersion {
		t.Fatalf("unexpected handshake/header: count=%d hdr=%q hs=%+v", hsCount, firstHdr, firstHS)
	}
}

func TestPeerCLIStructuredPeerErrorsAndEnvFallback(t *testing.T) {
	srv := newMockPeerServer(t, "skp_env_only")

	env := envLookup(map[string]string{
		EnvAddr:      srv.httpAddr(),
		EnvToken:     "skp_env_only",
		EnvSessionID: "sess-a",
		EnvProjectID: "proj-a",
	})

	cases := []struct {
		name     string
		method   string
		args     []string
		rpcErr   *protocol.RPCError
		wantCode protocol.ErrorCode
	}{
		{
			name:     "peer_disabled",
			method:   protocol.MethodPeerList,
			args:     []string{"list", "--json"},
			rpcErr:   protocol.NewPeerDisabledError("peer collaboration disabled", map[string]any{"project_id": "proj-a"}),
			wantCode: protocol.ErrPeerDisabled,
		},
		{
			name:     "hop_limit_exceeded",
			method:   protocol.MethodPeerSend,
			args:     []string{"send", "sess-b", "ping", "--wake", "--json"},
			rpcErr:   protocol.NewPeerHopLimitError(4, 5),
			wantCode: protocol.ErrPeerHopLimitExceeded,
		},
		{
			name:     "rate_limited",
			method:   protocol.MethodPeerSend,
			args:     []string{"ask", "sess-b", "ping?", "--json"},
			rpcErr:   protocol.NewPeerRateLimitedError(5, map[string]any{"target_session_id": "sess-b"}),
			wantCode: protocol.ErrPeerRateLimited,
		},
		{
			name:     "scope_denied",
			method:   protocol.MethodPeerDigest,
			args:     []string{"read", "sess-other-proj", "--json"},
			rpcErr:   protocol.NewPeerScopeDeniedError("cross-project read denied", nil),
			wantCode: protocol.ErrPeerScopeDenied,
		},
		{
			name:     "target_not_working",
			method:   protocol.MethodPeerSend,
			args:     []string{"ask", "sess-idle", "what changed?", "--json"},
			rpcErr:   protocol.NewPeerTargetNotWorkingError("sess-idle", protocol.SessionIdle),
			wantCode: protocol.ErrPeerTargetNotWorking,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv.on(tc.method, func(json.RawMessage) (any, *protocol.RPCError) {
				return nil, tc.rpcErr
			})

			var stdout, stderr bytes.Buffer
			code := Run(context.Background(), tc.args, RunOptions{
				Stdout:    &stdout,
				Stderr:    &stderr,
				LookupEnv: env,
			})
			if code == 0 {
				t.Fatalf("expected non-zero exit code for %s", tc.name)
			}
			if stdout.Len() != 0 {
				t.Fatalf("expected empty stdout on error, got %q", stdout.String())
			}
			var gotErr protocol.RPCError
			if err := json.Unmarshal(stderr.Bytes(), &gotErr); err != nil {
				t.Fatalf("expected structured JSON RPCError on stderr, err=%v raw=%q", err, stderr.String())
			}
			if gotErr.ErrorCode != tc.wantCode {
				t.Fatalf("error_code = %q, want %q (raw=%q)", gotErr.ErrorCode, tc.wantCode, stderr.String())
			}

			// Text mode (without --json) must also include error code and exit non-zero.
			textArgs := make([]string, 0, len(tc.args))
			for _, a := range tc.args {
				if a != "--json" {
					textArgs = append(textArgs, a)
				}
			}
			stdout.Reset()
			stderr.Reset()
			code = Run(context.Background(), textArgs, RunOptions{
				Stdout:    &stdout,
				Stderr:    &stderr,
				LookupEnv: env,
			})
			if code == 0 || !strings.Contains(stderr.String(), string(tc.wantCode)) {
				t.Fatalf("expected text error containing %q with non-zero code, got code=%d stderr=%q", tc.wantCode, code, stderr.String())
			}
		})
	}

	// Verify bad bearer token surfaces ERR_UNAUTHORIZED cleanly.
	var stdout, stderr bytes.Buffer
	code := Run(context.Background(), []string{"list", "--json"}, RunOptions{
		Stdout: &stdout,
		Stderr: &stderr,
		LookupEnv: envLookup(map[string]string{
			EnvAddr:  srv.httpAddr(),
			EnvToken: "skp_wrong_token",
		}),
	})
	if code == 0 {
		t.Fatal("expected non-zero exit code for wrong bearer token")
	}
	var authErr protocol.RPCError
	if err := json.Unmarshal(stderr.Bytes(), &authErr); err != nil || authErr.ErrorCode != protocol.ErrUnauthorized {
		t.Fatalf("expected ERR_UNAUTHORIZED JSON error, err=%v raw=%q", err, stderr.String())
	}

	// Verify `ask` did NOT call peer.wait when peer.send failed with ERR_PEER_RATE_LIMITED.
	for _, c := range srv.recordedCalls() {
		if c.Method == protocol.MethodPeerWait {
			t.Fatalf("expected peer.wait not to be called after peer.send failure, got %+v", c)
		}
	}

	// Verify `ask` returns clean structured timed_out result when peer.wait times out.
	srv.on(protocol.MethodPeerSend, func(raw json.RawMessage) (any, *protocol.RPCError) {
		return protocol.PeerSendResult{
			Message: protocol.PeerMessage{ID: "msg-timeout", Kind: protocol.PeerMsgQuestion, ToSessionID: "sess-b", Body: "ping?"},
			Woke:    true,
		}, nil
	})
	srv.on(protocol.MethodPeerWait, func(raw json.RawMessage) (any, *protocol.RPCError) {
		var p protocol.PeerWaitParams
		_ = json.Unmarshal(raw, &p)
		if p.ReplyToID != "msg-timeout" || p.Until != "reply" {
			return nil, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "bad wait params", nil)
		}
		return protocol.PeerWaitResult{Matched: false, TimedOut: true, Reason: "timeout"}, nil
	})
	stdout.Reset()
	stderr.Reset()
	code = Run(context.Background(), []string{"ask", "sess-b", "ping?", "--timeout", "2s", "--json"}, RunOptions{
		Stdout:    &stdout,
		Stderr:    &stderr,
		LookupEnv: env,
	})
	if code != 0 || stderr.Len() != 0 {
		t.Fatalf("ask timeout --json failed: code=%d stderr=%q", code, stderr.String())
	}
	var askTimeout AskResult
	if err := json.Unmarshal(stdout.Bytes(), &askTimeout); err != nil || !askTimeout.Wait.TimedOut || askTimeout.Sent.Message.ID != "msg-timeout" {
		t.Fatalf("unexpected ask timeout result: err=%v res=%+v", err, askTimeout)
	}
	// Verify `list` text formatting marks non-working peers as read-only while keeping working peers clean.
	t.Run("list_marks_non_working_read_only", func(t *testing.T) {
		srv.on(protocol.MethodPeerList, func(json.RawMessage) (any, *protocol.RPCError) {
			return protocol.PeerListResult{
				ProjectID: "proj-a",
				Peers: []protocol.PeerPresence{
					{SessionID: "sess-run", ProjectID: "proj-a", Harness: protocol.HarnessCodex, Branch: "main", Status: protocol.SessionRunning, LastSeq: 10},
					{SessionID: "sess-idle", ProjectID: "proj-a", Harness: protocol.HarnessAntigravity, Branch: "main", Status: protocol.SessionIdle, LastSeq: 8},
					{SessionID: "sess-err", ProjectID: "proj-a", Harness: protocol.HarnessOMP, Branch: "main", Status: protocol.SessionError, LastSeq: 5},
				},
				Policy: protocol.DefaultPeerPolicy(),
			}, nil
		})
		var stdout, stderr bytes.Buffer
		code := Run(context.Background(), []string{"list"}, RunOptions{
			Stdout:    &stdout,
			Stderr:    &stderr,
			LookupEnv: env,
		})
		if code != 0 {
			t.Fatalf("list exit=%d stderr=%s", code, stderr.String())
		}
		out := stdout.String()
		for _, want := range []string{
			"- sess-run [running]",
			"- sess-idle [idle, read-only]",
			"- sess-err [error, read-only]",
		} {
			if !strings.Contains(out, want) {
				t.Fatalf("peer list text missing %q:\n%s", want, out)
			}
		}
	})
}

func TestPeerCLIUsageValidationAndHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer

	// Root help
	if code := Run(context.Background(), []string{}, RunOptions{Stdout: &stdout, Stderr: &stderr}); code != 0 ||
		!strings.Contains(stdout.String(), "Usage: skeind peer") ||
		!strings.Contains(stdout.String(), "harnesses") ||
		!strings.Contains(stdout.String(), "roles") ||
		!strings.Contains(stdout.String(), "spawn") {
		t.Fatalf("expected help exit 0 with harnesses, roles & spawn, got code=%d out=%q", code, stdout.String())
	}

	// Subcommand help
	for _, tc := range []struct {
		subcmd string
		wants  []string
	}{
		{"send", []string{"skeind peer send", "--to"}},
		{"ask", []string{"skeind peer ask", "--to"}},
		{"wait", []string{"skeind peer wait", "--to"}},
		{"harnesses", []string{"skeind peer harnesses"}},
		{"roles", []string{"skeind peer roles", "--project", "--json"}},
		{"spawn", []string{"skeind peer spawn", "--role", "--ephemeral", "--keep-open"}},
	} {
		stdout.Reset()
		stderr.Reset()
		if code := Run(context.Background(), []string{tc.subcmd, "--help"}, RunOptions{Stdout: &stdout, Stderr: &stderr}); code != 0 {
			t.Fatalf("expected %s help exit 0, got code=%d stderr=%q", tc.subcmd, code, stderr.String())
		}
		for _, want := range tc.wants {
			if !strings.Contains(stdout.String(), want) {
				t.Fatalf("expected %s help to contain %q, got %q", tc.subcmd, want, stdout.String())
			}
		}
	}

	badInvocations := [][]string{
		{"unknown-cmd"},
		{"read"},
		{"read", "sess-1", "--full", "--delta"},
		{"diff"},
		{"send", "sess-1"},
		{"send", "", "hi"},
		{"send", "sess-1", "   "},
		{"send", "--to", "sess-1"},
		{"send", "--to", "", "hi"},
		{"send", "--to", "   ", "hi"},
		{"send", "--to", "sess-1", "   "},
		{"send", "--to", "sess-1", "sess-2", "hi"},
		{"send", "--to", "sess-1", "sess-1", "hi"},
		{"send", "sess-1", "hi", "--kind", "bogus"},
		{"send", "sess-1", "hi", "--kind", "spawn"},
		{"ask", "sess-1"},
		{"ask", "", "hi"},
		{"ask", "sess-1", "   "},
		{"ask", "--to", "sess-1"},
		{"ask", "--to", "", "hi"},
		{"ask", "--to", "sess-1", "   "},
		{"ask", "--to", "sess-1", "sess-2", "hi"},
		{"ask", "--to", "sess-1", "sess-1", "hi"},
		{"ask", "sess-1", "hi", "--timeout", "0s"},
		{"ask", "--to", "sess-1"},
		{"ask", "--to", "", "hi"},
		{"ask", "--to", "sess-1", "sess-2", "hi"},
		{"wait"},
		{"wait", "   "},
		{"wait", "--to", ""},
		{"wait", "--to", "", "--reply-to", "msg-1"},
		{"wait", "--to", "sess-1", "sess-2"},
		{"wait", "sess-1", "sess-2"},
		{"wait", "sess-1", "--until", "bogus"},
		{"claim"},
		{"harnesses", "extra-pos"},
		{"harnesses", "--harness", "bogus"},
		{"harnesses", "--harness", "pty"},
		{"roles", "extra-pos"},
		{"spawn"},
		{"spawn", "--prompt", "missing role and harness"},
		{"spawn", "--role", ""},
		{"spawn", "--role", "   "},
		{"spawn", "--role", "-bad"},
		{"spawn", "--role", "bad/name"},
		{"spawn", "--role", "bad name"},
		{"spawn", "--role", strings.Repeat("a", protocol.MaxRoleNameLen+1)},
		{"spawn", "--role", "fast", "--harness", ""},
		{"spawn", "--role", "fast", "--harness", "bogus"},
		{"spawn", "--role", "fast", "--ephemeral", "--keep-open"},
		{"spawn", "--harness", "codex", "--ephemeral", "--keep-open"},
		{"spawn", "--harness", "bogus"},
		{"spawn", "--harness", "pty"},
		{"spawn", "--harness", "codex", "--effort", "low", "--reasoning-effort", "high"},
		{"spawn", "--harness", "codex", "--prompt", "first", "second"},
		{"spawn", "--harness", "codex", "first", "second"},
		{"spawn", "--harness", "codex", "--worktree", "--worktree-id", "wt-1"},
		{"spawn", "--harness", "codex", "--worktree-id", "wt-1", "--branch", "feat/x"},
		{"spawn", "--harness", "codex", "--worktree-id", "wt-1", "--base", "main"},
		{"spawn", "--harness", "codex", "--access-mode", "bogus"},
		{"spawn", "--harness", "codex", "--wait", "--until", "bogus"},
		{"spawn", "--harness", "codex", "--timeout", "0s"},
	}
	for _, args := range badInvocations {
		stdout.Reset()
		stderr.Reset()
		code := Run(context.Background(), args, RunOptions{Stdout: &stdout, Stderr: &stderr})
		if code != 2 {
			t.Fatalf("expected exit code 2 for %v, got %d (stderr=%q)", args, code, stderr.String())
		}
	}

	// Verify --json with usage error emits structured JSON error on stderr with exit code 2.
	stdout.Reset()
	stderr.Reset()
	code := Run(context.Background(), []string{"read", "sess-1", "--full", "--delta", "--json"}, RunOptions{Stdout: &stdout, Stderr: &stderr})
	if code != 2 {
		t.Fatalf("expected exit code 2, got %d", code)
	}
	var rpcErr protocol.RPCError
	if err := json.Unmarshal(stderr.Bytes(), &rpcErr); err != nil || rpcErr.ErrorCode != protocol.ErrInvalidParams {
		t.Fatalf("expected JSON ERR_INVALID_PARAMS on usage error, err=%v raw=%q", err, stderr.String())
	}

	// Verify unknown subcommand error lists `roles`.
	stdout.Reset()
	stderr.Reset()
	code = Run(context.Background(), []string{"unknown-cmd"}, RunOptions{Stdout: &stdout, Stderr: &stderr})
	if code != 2 || !strings.Contains(stderr.String(), "roles") {
		t.Fatalf("expected exit 2 mentioning roles, got code=%d stderr=%q", code, stderr.String())
	}

	// Verify --ephemeral + --keep-open with --json emits structured ERR_INVALID_PARAMS.
	stdout.Reset()
	stderr.Reset()
	code = Run(context.Background(), []string{"spawn", "--role", "fast", "--ephemeral", "--keep-open", "--json"}, RunOptions{Stdout: &stdout, Stderr: &stderr})
	if code != 2 {
		t.Fatalf("expected exit code 2 for --ephemeral + --keep-open, got %d", code)
	}
	rpcErr = protocol.RPCError{}
	if err := json.Unmarshal(stderr.Bytes(), &rpcErr); err != nil || rpcErr.ErrorCode != protocol.ErrInvalidParams {
		t.Fatalf("expected JSON ERR_INVALID_PARAMS for --ephemeral + --keep-open, err=%v raw=%q", err, stderr.String())
	}

	// Ensure errors.Is works cleanly with wrapped errors in Client.Dial for bad URL.
	if _, err := Dial(context.Background(), Credentials{Addr: "http://10.0.0.5:18971", Token: "tok"}); err == nil {
		t.Fatal("expected Dial to reject non-loopback address")
	} else {
		var rErr *protocol.RPCError
		if !errors.As(err, &rErr) || rErr.Code != protocol.CodePolicyViolation {
			t.Fatalf("expected CodePolicyViolation from Dial, got %v", err)
		}
	}
}

func TestPeerCLIHarnessesJSONAndText(t *testing.T) {
	srv := newMockPeerServer(t, "skp_harnesses_tok")
	env := envLookup(map[string]string{
		EnvAddr:      srv.httpAddr(),
		EnvToken:     "skp_harnesses_tok",
		EnvSessionID: "sess-caller",
		EnvProjectID: "proj-h1",
	})

	var gotParams []protocol.PeerHarnessesParams
	var mu sync.Mutex
	srv.on(protocol.MethodPeerHarnesses, func(raw json.RawMessage) (any, *protocol.RPCError) {
		var p protocol.PeerHarnessesParams
		_ = json.Unmarshal(raw, &p)
		mu.Lock()
		gotParams = append(gotParams, p)
		mu.Unlock()

		all := []protocol.HarnessInfo{
			{
				Kind:          protocol.HarnessCodex,
				DisplayName:   "Codex",
				Available:     true,
				CatalogStatus: "ready",
				Models: []protocol.ModelInfo{
					{
						ID:              "gpt-5.4",
						DisplayName:     "GPT-5.4",
						ReasoningEffort: "high",
						Efforts:         []string{"low", "medium", "high", "xhigh"},
					},
				},
			},
			{
				Kind:          protocol.HarnessOMP,
				DisplayName:   "OMP",
				Available:     true,
				CatalogStatus: "ready",
				Models: []protocol.ModelInfo{
					{
						ID:              "claude-sonnet-4-6",
						ReasoningEffort: "medium",
						Efforts:         []string{"low", "medium", "high"},
						Default:         true,
					},
					{
						ID:              "claude-opus-4-6",
						ReasoningEffort: "high",
						Efforts:         []string{"medium", "high", "max"},
					},
				},
			},
			{
				Kind:          protocol.HarnessAntigravity,
				DisplayName:   "Antigravity",
				Available:     false,
				CatalogStatus: "auth_required",
				CatalogError:  "login required",
			},
		}
		if p.Harness != "" {
			var filtered []protocol.HarnessInfo
			for _, h := range all {
				if h.Kind == p.Harness {
					filtered = append(filtered, h)
				}
			}
			return protocol.PeerHarnessesResult{Harnesses: filtered}, nil
		}
		return protocol.PeerHarnessesResult{Harnesses: all}, nil
	})

	run := func(args ...string) (int, string, string) {
		var out, errBuf bytes.Buffer
		code := Run(context.Background(), args, RunOptions{
			Stdout:    &out,
			Stderr:    &errBuf,
			LookupEnv: env,
		})
		return code, out.String(), errBuf.String()
	}

	// 1. Default text output
	code, out, errOut := run("harnesses")
	if code != 0 || errOut != "" {
		t.Fatalf("harnesses text failed: code=%d stderr=%q", code, errOut)
	}
	for _, want := range []string{
		"codex (available, ready): gpt-5.4 [efforts: low,medium,high,xhigh default=high]",
		"omp (available, ready):",
		"claude-sonnet-4-6 (default) [efforts: low,medium,high default=medium]",
		"claude-opus-4-6 [efforts: medium,high,max default=high]",
		`agy (unavailable, auth_required): (no models) error="login required"`,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("harnesses text missing %q in:\n%s", want, out)
		}
	}

	// 2. Filtered JSON output with --harness, --refresh, --project
	code, out, errOut = run("harnesses", "--harness", "codex", "--refresh", "--project", "proj-override", "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("harnesses --json failed: code=%d stderr=%q", code, errOut)
	}
	var res protocol.PeerHarnessesResult
	if err := json.Unmarshal([]byte(out), &res); err != nil || len(res.Harnesses) != 1 || res.Harnesses[0].Kind != protocol.HarnessCodex {
		t.Fatalf("unexpected harnesses --json output: err=%v res=%+v", err, res)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(gotParams) != 2 {
		t.Fatalf("expected 2 peer.harnesses calls, got %d", len(gotParams))
	}
	if gotParams[0].ProjectID != "proj-h1" || gotParams[0].Harness != "" || gotParams[0].Refresh {
		t.Fatalf("unexpected first peer.harnesses params: %+v", gotParams[0])
	}
	if gotParams[1].ProjectID != "proj-override" || gotParams[1].Harness != protocol.HarnessCodex || !gotParams[1].Refresh {
		t.Fatalf("unexpected second peer.harnesses params: %+v", gotParams[1])
	}
}

func TestPeerCLISpawnAndWait(t *testing.T) {
	srv := newMockPeerServer(t, "skp_spawn_tok")
	srv.emitNoise = true
	env := envLookup(map[string]string{
		EnvAddr:      srv.httpAddr(),
		EnvToken:     "skp_spawn_tok",
		EnvSessionID: "sess-parent",
		EnvProjectID: "proj-spawn",
	})

	var (
		mu          sync.Mutex
		spawnParams []protocol.PeerSpawnParams
		waitParams  []protocol.PeerWaitParams
		waitMode    string
	)

	srv.on(protocol.MethodPeerSpawn, func(raw json.RawMessage) (any, *protocol.RPCError) {
		var p protocol.PeerSpawnParams
		_ = json.Unmarshal(raw, &p)
		mu.Lock()
		spawnParams = append(spawnParams, p)
		idx := len(spawnParams)
		mu.Unlock()

		wtID := p.WorktreeID
		if wtID == "" && p.CreateWorktree {
			wtID = "wt-new"
		}
		branch := p.WorktreeBranch
		if branch == "" && p.CreateWorktree {
			branch = "skein/auto"
		}
		var msg *protocol.PeerMessage
		if p.Prompt != "" {
			msg = &protocol.PeerMessage{
				ID:            "msg-spawn-1",
				ProjectID:     p.ProjectID,
				FromSessionID: p.FromSessionID,
				ToSessionID:   "sess-child-" + string(rune('0'+idx)),
				Kind:          protocol.PeerMsgSpawn,
				Body:          p.Prompt,
				Artifacts:     p.Artifacts,
				HopDepth:      1,
			}
		}
		sessID := "sess-child-" + string(rune('0'+idx))
		return protocol.PeerSpawnResult{
			Session: protocol.Session{
				ID:              sessID,
				ProjectID:       p.ProjectID,
				WorktreeID:      wtID,
				ParentSessionID: p.FromSessionID,
				Title:           p.Title,
				Harness:         p.Harness,
				Model:           p.Model,
				ReasoningEffort: p.ReasoningEffort,
				AccessMode:      p.AccessMode,
				Status:          protocol.SessionRunning,
				SourceContext:   &protocol.SessionSourceContext{Branch: branch},
			},
			Message:      msg,
			Dispatched:   p.Prompt != "",
			HopDepth:     1,
			DeliveredSeq: 77,
		}, nil
	})

	srv.on(protocol.MethodPeerWait, func(raw json.RawMessage) (any, *protocol.RPCError) {
		var p protocol.PeerWaitParams
		_ = json.Unmarshal(raw, &p)
		mu.Lock()
		waitParams = append(waitParams, p)
		mode := waitMode
		mu.Unlock()

		switch mode {
		case "reply":
			return protocol.PeerWaitResult{
				Matched: true,
				Reason:  "reply",
				Reply: &protocol.PeerMessage{
					ID:            "msg-reply-1",
					FromSessionID: p.TargetSessionID,
					ToSessionID:   p.CallerSessionID,
					Kind:          protocol.PeerMsgAnswer,
					Body:          "All tests pass.",
				},
			}, nil
		case "timeout":
			return protocol.PeerWaitResult{
				Matched:  false,
				TimedOut: true,
				Reason:   "timeout",
				Presence: &protocol.PeerPresence{
					SessionID: p.TargetSessionID,
					Status:    protocol.SessionRunning,
					LastSeq:   91,
				},
			}, nil
		default:
			return protocol.PeerWaitResult{
				Matched: true,
				Reason:  p.Until,
				Presence: &protocol.PeerPresence{
					SessionID: p.TargetSessionID,
					Status:    protocol.SessionIdle,
					LastSeq:   88,
				},
			}, nil
		}
	})

	run := func(args ...string) (int, string, string) {
		var out, errBuf bytes.Buffer
		code := Run(context.Background(), args, RunOptions{
			Stdout:    &out,
			Stderr:    &errBuf,
			LookupEnv: env,
		})
		return code, out.String(), errBuf.String()
	}

	// 1. Full spawn flags with --json
	code, out, errOut := run(
		"spawn",
		"--harness", "codex",
		"--model", "gpt-5.4",
		"--effort", "high",
		"--title", "Write unit tests",
		"--prompt", "add comprehensive tests",
		"--worktree",
		"--branch", "feat/peer-tests",
		"--base", "main",
		"--access-mode", "auto_edit",
		"--artifact", "internal/peercli/cli.go",
		"--artifact", "internal/peercli/client.go",
		"--timeout", "45s",
		"--json",
	)
	if code != 0 || errOut != "" {
		t.Fatalf("spawn --json failed: code=%d stderr=%q", code, errOut)
	}
	var spawnRes protocol.PeerSpawnResult
	if err := json.Unmarshal([]byte(out), &spawnRes); err != nil {
		t.Fatalf("unmarshal spawn --json failed: %v out=%q", err, out)
	}
	if spawnRes.Session.ID != "sess-child-1" || spawnRes.Session.Harness != protocol.HarnessCodex ||
		spawnRes.Session.Model != "gpt-5.4" || spawnRes.Session.ReasoningEffort != "high" ||
		!spawnRes.Dispatched || spawnRes.HopDepth != 1 || spawnRes.DeliveredSeq != 77 {
		t.Fatalf("unexpected spawn result: %+v", spawnRes)
	}

	// 2. Positional prompt + --reasoning-effort alias + --branch implying CreateWorktree + text output
	code, out, errOut = run(
		"spawn",
		"--harness", "omp",
		"--model", "claude-sonnet-4-6",
		"--reasoning-effort", "medium",
		"--branch", "feat/audit",
		"audit API handlers",
	)
	if code != 0 || errOut != "" {
		t.Fatalf("spawn text failed: code=%d stderr=%q", code, errOut)
	}
	if !strings.Contains(out, "spawned sess-child-2 harness=omp model=claude-sonnet-4-6 effort=medium worktree=wt-new dispatched=true hop=1") {
		t.Fatalf("unexpected spawn text output: %q", out)
	}

	// 3. Spawn with --worktree-id
	code, out, errOut = run("spawn", "--harness", "opencode", "--worktree-id", "wt-existing", "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("spawn --worktree-id failed: code=%d stderr=%q", code, errOut)
	}

	// 4. Spawn with --wait (default --until idle) in --json
	mu.Lock()
	waitMode = "idle"
	mu.Unlock()
	code, out, errOut = run("spawn", "--harness", "codex", "--model", "gpt-5.4", "--effort", "high", "build feature", "--wait", "--timeout", "30s", "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("spawn --wait --json failed: code=%d stderr=%q", code, errOut)
	}
	var rawMap map[string]any
	if err := json.Unmarshal([]byte(out), &rawMap); err != nil {
		t.Fatalf("unmarshal spawn --wait raw map failed: %v", err)
	}
	for _, key := range []string{"session", "message", "dispatched", "hop_depth", "delivered_seq", "wait"} {
		if _, ok := rawMap[key]; !ok {
			t.Fatalf("expected key %q in spawn --wait JSON, got %q", key, out)
		}
	}
	var swRes SpawnAndWaitResult
	if err := json.Unmarshal([]byte(out), &swRes); err != nil || swRes.Wait == nil || !swRes.Wait.Matched || swRes.Wait.Reason != "idle" {
		t.Fatalf("unexpected spawn --wait result: err=%v res=%+v", err, swRes)
	}

	// 5. Spawn with --wait --until reply in text output
	mu.Lock()
	waitMode = "reply"
	mu.Unlock()
	code, out, errOut = run("spawn", "--harness", "codex", "--prompt", "check status", "--wait", "--until", "reply")
	if code != 0 || errOut != "" {
		t.Fatalf("spawn --wait --until reply text failed: code=%d stderr=%q", code, errOut)
	}
	if !strings.Contains(out, "spawned sess-child-5") || !strings.Contains(out, "matched reply msg-reply-1 from sess-child-5: All tests pass.") {
		t.Fatalf("unexpected spawn --wait reply text output: %q", out)
	}

	// 6. Spawn with --wait timed out in text output
	mu.Lock()
	waitMode = "timeout"
	mu.Unlock()
	code, out, errOut = run("spawn", "--harness", "codex", "--prompt", "slow task", "--wait", "--timeout", "5s")
	if code != 0 || errOut != "" {
		t.Fatalf("spawn --wait timeout failed: code=%d stderr=%q", code, errOut)
	}
	if !strings.Contains(out, "spawned sess-child-6") || !strings.Contains(out, "timed out (reason=timeout)") {
		t.Fatalf("unexpected spawn --wait timeout text output: %q", out)
	}

	// Inspect recorded RPC params.
	mu.Lock()
	gotSpawns := append([]protocol.PeerSpawnParams(nil), spawnParams...)
	gotWaits := append([]protocol.PeerWaitParams(nil), waitParams...)
	mu.Unlock()

	if len(gotSpawns) != 6 {
		t.Fatalf("expected 6 peer.spawn calls, got %d", len(gotSpawns))
	}
	p0 := gotSpawns[0]
	if p0.ProjectID != "proj-spawn" || p0.FromSessionID != "sess-parent" ||
		p0.Harness != protocol.HarnessCodex || p0.Model != "gpt-5.4" || p0.ReasoningEffort != "high" ||
		p0.Title != "Write unit tests" || p0.Prompt != "add comprehensive tests" ||
		!p0.CreateWorktree || p0.WorktreeBranch != "feat/peer-tests" || p0.BaseBranch != "main" ||
		p0.AccessMode != protocol.AccessAutoEdit || len(p0.Artifacts) != 2 {
		t.Fatalf("unexpected first peer.spawn params: %+v", p0)
	}
	p1 := gotSpawns[1]
	if p1.ReasoningEffort != "medium" || p1.Prompt != "audit API handlers" || !p1.CreateWorktree || p1.WorktreeBranch != "feat/audit" {
		t.Fatalf("unexpected second peer.spawn params: %+v", p1)
	}
	p2 := gotSpawns[2]
	if p2.WorktreeID != "wt-existing" || p2.CreateWorktree {
		t.Fatalf("unexpected third peer.spawn params: %+v", p2)
	}
	if len(gotWaits) != 3 {
		t.Fatalf("expected 3 peer.wait calls, got %d", len(gotWaits))
	}
	if gotWaits[0].TargetSessionID != "sess-child-4" || gotWaits[0].Until != "idle" || gotWaits[0].TimeoutMS != 30000 {
		t.Fatalf("unexpected first wait params: %+v", gotWaits[0])
	}
	if gotWaits[1].TargetSessionID != "sess-child-5" || gotWaits[1].Until != "reply" || gotWaits[1].TimeoutMS != 120000 {
		t.Fatalf("unexpected second wait params: %+v", gotWaits[1])
	}
	if gotWaits[2].TargetSessionID != "sess-child-6" || gotWaits[2].TimeoutMS != 5000 {
		t.Fatalf("unexpected third wait params: %+v", gotWaits[2])
	}

	// 7. When peer.spawn fails with an RPC error, --wait must NOT invoke peer.wait.
	srv.on(protocol.MethodPeerSpawn, func(raw json.RawMessage) (any, *protocol.RPCError) {
		return nil, protocol.NewPeerHopLimitError(4, 5)
	})
	code, out, errOut = run("spawn", "--harness", "codex", "--wait", "--json")
	if code != 1 || out != "" {
		t.Fatalf("expected exit code 1 on spawn error, got code=%d out=%q stderr=%q", code, out, errOut)
	}
	var rpcErr protocol.RPCError
	if err := json.Unmarshal([]byte(errOut), &rpcErr); err != nil || rpcErr.ErrorCode != protocol.ErrPeerHopLimitExceeded {
		t.Fatalf("expected ERR_PEER_HOP_LIMIT_EXCEEDED, err=%v raw=%q", err, errOut)
	}
	mu.Lock()
	afterWaitCount := len(waitParams)
	mu.Unlock()
	if afterWaitCount != 3 {
		t.Fatalf("expected peer.wait not to be called after peer.spawn failure, got %d wait calls", afterWaitCount)
	}
}

func TestPeerClientSpawnTimeoutEnforcement(t *testing.T) {
	srv := newMockPeerServer(t, "skp_timeout_tok")
	srv.on(protocol.MethodPeerSpawn, func(raw json.RawMessage) (any, *protocol.RPCError) {
		time.Sleep(300 * time.Millisecond)
		return protocol.PeerSpawnResult{
			Session: protocol.Session{ID: "sess-late", Harness: protocol.HarnessCodex},
		}, nil
	})

	client, err := Dial(context.Background(), Credentials{
		Addr:      srv.httpAddr(),
		Token:     "skp_timeout_tok",
		SessionID: "sess-parent",
		ProjectID: "proj-1",
	})
	if err != nil {
		t.Fatalf("Dial failed: %v", err)
	}
	defer func() { _ = client.Close() }()

	// Explicit spawn timeout tighter than parent context deadline must enforce spawn timeout.
	parentCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, err = client.Spawn(parentCtx, protocol.PeerSpawnParams{Harness: protocol.HarnessCodex}, 60*time.Millisecond)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded from Spawn timeout, got %v", err)
	}
}

func TestPeerCLISendAndAskToFlagCompatibility(t *testing.T) {
	srv := newMockPeerServer(t, "skp_to_flag_tok")
	env := envLookup(map[string]string{
		EnvAddr:      srv.httpAddr(),
		EnvToken:     "skp_to_flag_tok",
		EnvSessionID: "sess-caller",
		EnvProjectID: "proj-to",
	})

	var (
		mu         sync.Mutex
		sentParams []protocol.PeerSendParams
		waitParams []protocol.PeerWaitParams
	)
	srv.on(protocol.MethodPeerSend, func(raw json.RawMessage) (any, *protocol.RPCError) {
		var p protocol.PeerSendParams
		_ = json.Unmarshal(raw, &p)
		mu.Lock()
		sentParams = append(sentParams, p)
		mu.Unlock()
		return protocol.PeerSendResult{
			Message: protocol.PeerMessage{
				ID:            "msg-to-1",
				ProjectID:     p.ProjectID,
				FromSessionID: p.FromSessionID,
				ToSessionID:   p.ToSessionID,
				Kind:          p.Kind,
				ReplyToID:     p.ReplyToID,
				Body:          p.Body,
				Artifacts:     p.Artifacts,
			},
			Woke:    p.Wake,
			Steered: p.Steer,
		}, nil
	})
	srv.on(protocol.MethodPeerWait, func(raw json.RawMessage) (any, *protocol.RPCError) {
		var p protocol.PeerWaitParams
		_ = json.Unmarshal(raw, &p)
		mu.Lock()
		waitParams = append(waitParams, p)
		mu.Unlock()
		return protocol.PeerWaitResult{
			Matched: true,
			Reason:  "reply",
			Reply: &protocol.PeerMessage{
				ID:            "msg-to-reply",
				FromSessionID: p.TargetSessionID,
				ReplyToID:     p.ReplyToID,
				Kind:          protocol.PeerMsgAnswer,
				Body:          "Confirmed via --to.",
			},
		}, nil
	})
	srv.on(protocol.MethodPeerMessages, func(raw json.RawMessage) (any, *protocol.RPCError) {
		return protocol.PeerMessagesResult{
			Messages: []protocol.PeerMessage{
				{
					ID:            "msg-spawn-0",
					FromSessionID: "sess-parent",
					ToSessionID:   "sess-caller",
					Kind:          protocol.PeerMsgSpawn,
					Body:          "Bootstrap task",
				},
			},
			UnreadCount: 1,
		}, nil
	})

	run := func(args ...string) (int, string, string) {
		var out, errBuf bytes.Buffer
		code := Run(context.Background(), args, RunOptions{
			Stdout:    &out,
			Stderr:    &errBuf,
			LookupEnv: env,
		})
		return code, out.String(), errBuf.String()
	}

	// send --to <id> "<msg>"
	code, out, errOut := run("send", "--to", "sess-b", "hello via flag", "--wake", "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("send --to failed: code=%d stderr=%q", code, errOut)
	}
	var sendRes protocol.PeerSendResult
	if err := json.Unmarshal([]byte(out), &sendRes); err != nil || sendRes.Message.ToSessionID != "sess-b" || sendRes.Message.Body != "hello via flag" || !sendRes.Woke {
		t.Fatalf("unexpected send --to result: err=%v res=%+v", err, sendRes)
	}

	// send "<msg>" --to <id> (interspersed)
	code, _, errOut = run("send", "interspersed msg", "--to", "sess-c", "--kind", "answer", "--reply-to", "msg-0", "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("send interspersed --to failed: code=%d stderr=%q", code, errOut)
	}

	// send --to=<id> -- "-dashed"
	code, _, errOut = run("send", "--to=sess-d", "--", "-dashed msg")
	if code != 0 || errOut != "" {
		t.Fatalf("send --to= with -- failed: code=%d stderr=%q", code, errOut)
	}

	// send <id> "<msg>" (legacy positional syntax)
	code, _, errOut = run("send", "sess-e", "positional msg", "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("send positional failed: code=%d stderr=%q", code, errOut)
	}

	// ask --to <id> "<msg>"
	code, out, errOut = run("ask", "--to", "sess-b", "status?", "--timeout", "10s", "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("ask --to --json failed: code=%d stderr=%q", code, errOut)
	}
	var askRes AskResult
	if err := json.Unmarshal([]byte(out), &askRes); err != nil ||
		askRes.Sent.Message.ToSessionID != "sess-b" ||
		askRes.Wait.Reply == nil ||
		askRes.Wait.Reply.Body != "Confirmed via --to." {
		t.Fatalf("unexpected ask --to result: err=%v res=%+v", err, askRes)
	}

	// ask "<msg>" --to <id> (interspersed, text mode)
	code, out, errOut = run("ask", "status again?", "--to", "sess-c")
	if code != 0 || errOut != "" || !strings.Contains(out, "Confirmed via --to.") {
		t.Fatalf("ask interspersed --to text failed: code=%d out=%q stderr=%q", code, out, errOut)
	}

	// messages text renders PeerMsgSpawn nicely
	code, out, errOut = run("messages")
	if code != 0 || errOut != "" || !strings.Contains(out, "[spawn/unread]") || !strings.Contains(out, "Bootstrap task") {
		t.Fatalf("messages spawn rendering failed: code=%d out=%q stderr=%q", code, out, errOut)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(sentParams) != 6 {
		t.Fatalf("expected 6 peer.send calls, got %d", len(sentParams))
	}
	if sentParams[0].ToSessionID != "sess-b" || sentParams[0].Body != "hello via flag" ||
		sentParams[1].ToSessionID != "sess-c" || sentParams[1].Body != "interspersed msg" ||
		sentParams[2].ToSessionID != "sess-d" || sentParams[2].Body != "-dashed msg" ||
		sentParams[3].ToSessionID != "sess-e" || sentParams[3].Body != "positional msg" ||
		sentParams[4].ToSessionID != "sess-b" || sentParams[4].Kind != protocol.PeerMsgQuestion ||
		sentParams[5].ToSessionID != "sess-c" || sentParams[5].Body != "status again?" {
		t.Fatalf("unexpected sent params sequence: %+v", sentParams)
	}
	if len(waitParams) != 2 || waitParams[0].TargetSessionID != "sess-b" || waitParams[1].TargetSessionID != "sess-c" {
		t.Fatalf("unexpected wait params sequence: %+v", waitParams)
	}
}

func TestPeerCLIToFlagCompatibilityForSendAskAndWait(t *testing.T) {
	srv := newMockPeerServer(t, "skp_to_flag_test")
	env := envLookup(map[string]string{
		EnvAddr:      srv.httpAddr(),
		EnvToken:     "skp_to_flag_test",
		EnvSessionID: "sess-caller",
		EnvProjectID: "proj-1",
	})

	var (
		mu       sync.Mutex
		lastSend protocol.PeerSendParams
		lastWait protocol.PeerWaitParams
	)
	srv.on(protocol.MethodPeerSend, func(raw json.RawMessage) (any, *protocol.RPCError) {
		var p protocol.PeerSendParams
		_ = json.Unmarshal(raw, &p)
		mu.Lock()
		lastSend = p
		mu.Unlock()
		return protocol.PeerSendResult{
			Message: protocol.PeerMessage{
				ID:            "msg-to-1",
				ProjectID:     p.ProjectID,
				FromSessionID: p.FromSessionID,
				ToSessionID:   p.ToSessionID,
				Kind:          p.Kind,
				ReplyToID:     p.ReplyToID,
				Body:          p.Body,
				Artifacts:     p.Artifacts,
			},
			Woke:    p.Wake,
			Steered: p.Steer,
		}, nil
	})
	srv.on(protocol.MethodPeerWait, func(raw json.RawMessage) (any, *protocol.RPCError) {
		var p protocol.PeerWaitParams
		_ = json.Unmarshal(raw, &p)
		mu.Lock()
		lastWait = p
		mu.Unlock()
		if p.Until == "reply" && p.ReplyToID == "msg-to-1" {
			return protocol.PeerWaitResult{
				Matched: true,
				Reason:  "reply",
				Reply: &protocol.PeerMessage{
					ID:            "msg-to-2",
					FromSessionID: p.TargetSessionID,
					Kind:          protocol.PeerMsgAnswer,
					ReplyToID:     p.ReplyToID,
					Body:          "ack via --to",
				},
			}, nil
		}
		return protocol.PeerWaitResult{
			Matched: true,
			Reason:  p.Until,
			Presence: &protocol.PeerPresence{
				SessionID: p.TargetSessionID,
				Status:    protocol.SessionIdle,
			},
		}, nil
	})

	run := func(args ...string) (int, string, string) {
		var out, errBuf bytes.Buffer
		code := Run(context.Background(), args, RunOptions{
			Stdout:    &out,
			Stderr:    &errBuf,
			LookupEnv: env,
		})
		return code, out.String(), errBuf.String()
	}

	// send --to <id> "<msg>" and variations (=, interspersed, -- dashed body)
	for _, tc := range []struct {
		name     string
		args     []string
		wantTo   string
		wantBody string
		wantWake bool
	}{
		{
			name:     "send_to_flag_before_body",
			args:     []string{"send", "--to", "sess-b", "hello via flag", "--wake", "--json"},
			wantTo:   "sess-b",
			wantBody: "hello via flag",
			wantWake: true,
		},
		{
			name:     "send_to_equals_flag",
			args:     []string{"send", "--to=sess-c", "hello equals", "--json"},
			wantTo:   "sess-c",
			wantBody: "hello equals",
			wantWake: false,
		},
		{
			name:     "send_to_flag_after_body",
			args:     []string{"send", "interspersed body", "--to", "sess-d", "--wake", "--json"},
			wantTo:   "sess-d",
			wantBody: "interspersed body",
			wantWake: true,
		},
		{
			name:     "send_to_flag_with_dashed_body",
			args:     []string{"send", "--to", "sess-e", "--wake", "--json", "--", "-starts-with-dash"},
			wantTo:   "sess-e",
			wantBody: "-starts-with-dash",
			wantWake: true,
		},
		{
			name:     "send_positional_form",
			args:     []string{"send", "sess-pos", "positional body", "--json"},
			wantTo:   "sess-pos",
			wantBody: "positional body",
			wantWake: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, out, errOut := run(tc.args...)
			if code != 0 || errOut != "" {
				t.Fatalf("%s failed: code=%d stderr=%q out=%q", tc.name, code, errOut, out)
			}
			mu.Lock()
			got := lastSend
			mu.Unlock()
			if got.ToSessionID != tc.wantTo || got.Body != tc.wantBody || got.Wake != tc.wantWake {
				t.Fatalf("%s send params = %+v, want to=%q body=%q wake=%v", tc.name, got, tc.wantTo, tc.wantBody, tc.wantWake)
			}
		})
	}

	// ask --to <id> "<msg>" and positional form
	for _, tc := range []struct {
		name     string
		args     []string
		wantTo   string
		wantBody string
	}{
		{
			name:     "ask_to_flag",
			args:     []string{"ask", "--to", "sess-b", "which port?", "--timeout", "10s", "--json"},
			wantTo:   "sess-b",
			wantBody: "which port?",
		},
		{
			name:     "ask_to_equals_interspersed",
			args:     []string{"ask", "status?", "--to=sess-c", "--json"},
			wantTo:   "sess-c",
			wantBody: "status?",
		},
		{
			name:     "ask_positional",
			args:     []string{"ask", "sess-pos", "ready?", "--json"},
			wantTo:   "sess-pos",
			wantBody: "ready?",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, out, errOut := run(tc.args...)
			if code != 0 || errOut != "" {
				t.Fatalf("%s failed: code=%d stderr=%q", tc.name, code, errOut)
			}
			var askRes AskResult
			if err := json.Unmarshal([]byte(out), &askRes); err != nil {
				t.Fatalf("%s unmarshal failed: %v (out=%q)", tc.name, err, out)
			}
			if askRes.Sent.Message.ToSessionID != tc.wantTo || askRes.Sent.Message.Body != tc.wantBody ||
				askRes.Wait.Reply == nil || askRes.Wait.Reply.Body != "ack via --to" {
				t.Fatalf("%s unexpected ask result: %+v", tc.name, askRes)
			}
		})
	}

	// wait --to <id>, positional <id>, matching --to + positional, and --reply-to only
	for _, tc := range []struct {
		name        string
		args        []string
		wantTarget  string
		wantUntil   string
		wantReplyTo string
	}{
		{
			name:       "wait_to_flag",
			args:       []string{"wait", "--to", "sess-b", "--until", "idle", "--timeout", "5s", "--json"},
			wantTarget: "sess-b",
			wantUntil:  "idle",
		},
		{
			name:       "wait_matching_to_and_positional",
			args:       []string{"wait", "--to", "sess-b", "sess-b", "--until", "turn_completed", "--json"},
			wantTarget: "sess-b",
			wantUntil:  "turn_completed",
		},
		{
			name:       "wait_positional_only",
			args:       []string{"wait", "sess-pos", "--until", "waiting_approval", "--json"},
			wantTarget: "sess-pos",
			wantUntil:  "waiting_approval",
		},
		{
			name:        "wait_reply_to_without_target",
			args:        []string{"wait", "--reply-to", "msg-to-1", "--json"},
			wantTarget:  "",
			wantUntil:   "reply",
			wantReplyTo: "msg-to-1",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, out, errOut := run(tc.args...)
			if code != 0 || errOut != "" {
				t.Fatalf("%s failed: code=%d stderr=%q out=%q", tc.name, code, errOut, out)
			}
			mu.Lock()
			got := lastWait
			mu.Unlock()
			if got.TargetSessionID != tc.wantTarget || got.Until != tc.wantUntil || got.ReplyToID != tc.wantReplyTo {
				t.Fatalf("%s wait params = %+v, want target=%q until=%q replyTo=%q", tc.name, got, tc.wantTarget, tc.wantUntil, tc.wantReplyTo)
			}
		})
	}
}

func TestPeerCLIRolesJSONAndText(t *testing.T) {
	srv := newMockPeerServer(t, "skp_roles_tok")
	srv.emitNoise = true
	env := envLookup(map[string]string{
		EnvAddr:      srv.httpAddr(),
		EnvToken:     "skp_roles_tok",
		EnvSessionID: "sess-caller",
		EnvProjectID: "proj-roles",
	})

	var (
		mu        sync.Mutex
		gotParams []protocol.PeerRolesParams
		emptyMode bool
	)
	srv.on(protocol.MethodPeerRoles, func(raw json.RawMessage) (any, *protocol.RPCError) {
		var p protocol.PeerRolesParams
		_ = json.Unmarshal(raw, &p)
		mu.Lock()
		gotParams = append(gotParams, p)
		isEmpty := emptyMode
		mu.Unlock()
		if isEmpty {
			return protocol.PeerRolesResult{Roles: nil}, nil
		}
		return protocol.PeerRolesResult{
			Roles: []protocol.ResolvedModelRole{
				{
					Name:       protocol.BuiltinRoleDefault,
					Builtin:    true,
					Configured: false,
					Available:  false,
					Ephemeral:  false,
				},
				{
					Name:            protocol.BuiltinRoleTask,
					Builtin:         true,
					Configured:      true,
					Target:          protocol.ModelRoleTarget{Harness: protocol.HarnessCodex, Model: "gpt-5.4-mini", Effort: "low"},
					EffectiveTarget: protocol.ModelRoleTarget{Harness: protocol.HarnessCodex, Model: "gpt-5.4-mini", Effort: "low"},
					Available:       true,
					Ephemeral:       true,
					When:            "Routine coding, searches, summaries, and small helper edits",
				},
				{
					Name:            protocol.BuiltinRoleReview,
					Builtin:         true,
					Configured:      true,
					Target:          protocol.ModelRoleTarget{Harness: protocol.HarnessOMP, Model: "claude-opus-4-6", Effort: "high"},
					EffectiveTarget: protocol.ModelRoleTarget{Harness: protocol.HarnessCodex, Model: "gpt-5.4", Effort: "high"},
					FallbackUsed:    true,
					Available:       true,
					AccessMode:      protocol.AccessPlan,
					Ephemeral:       true,
					When:            "Independent diff audit and risk review",
				},
				{
					Name:              protocol.BuiltinRolePlan,
					Builtin:           true,
					Configured:        true,
					Target:            protocol.ModelRoleTarget{Harness: protocol.HarnessAntigravity, Model: "gemini-3.1-pro"},
					Available:         false,
					UnavailableReason: "auth_required",
					AccessMode:        protocol.AccessPlan,
					Ephemeral:         false,
					When:              "Architecture design",
				},
			},
		}, nil
	})

	run := func(args ...string) (int, string, string) {
		var out, errBuf bytes.Buffer
		code := Run(context.Background(), args, RunOptions{
			Stdout:    &out,
			Stderr:    &errBuf,
			LookupEnv: env,
		})
		return code, out.String(), errBuf.String()
	}

	// 1. Default text output
	code, out, errOut := run("roles")
	if code != 0 || errOut != "" {
		t.Fatalf("roles text failed: code=%d stderr=%q", code, errOut)
	}
	for _, want := range []string{
		"roles (4)",
		"- default [unconfigured] - ephemeral=false",
		`- task [available] codex/gpt-5.4-mini effort=low ephemeral=true when="Routine coding, searches, summaries, and small helper edits"`,
		`- review [available, fallback] codex/gpt-5.4 effort=high access=plan ephemeral=true when="Independent diff audit and risk review"`,
		`- plan [unavailable] agy/gemini-3.1-pro access=plan ephemeral=false reason="auth_required" when="Architecture design"`,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("roles text missing %q in:\n%s", want, out)
		}
	}

	// 2. JSON output with --project override
	code, out, errOut = run("roles", "--project", "proj-override", "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("roles --json failed: code=%d stderr=%q", code, errOut)
	}
	var res protocol.PeerRolesResult
	if err := json.Unmarshal([]byte(out), &res); err != nil || len(res.Roles) != 4 || !res.Roles[2].FallbackUsed || res.Roles[1].Name != protocol.BuiltinRoleTask {
		t.Fatalf("unexpected roles --json output: err=%v res=%+v", err, res)
	}

	// 3. Empty roles list
	mu.Lock()
	emptyMode = true
	mu.Unlock()
	code, out, errOut = run("roles")
	if code != 0 || errOut != "" || strings.TrimSpace(out) != "roles (0)" {
		t.Fatalf("unexpected empty roles output: code=%d out=%q stderr=%q", code, out, errOut)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(gotParams) != 3 {
		t.Fatalf("expected 3 peer.roles calls, got %d", len(gotParams))
	}
	if gotParams[0].ProjectID != "proj-roles" {
		t.Fatalf("expected default project ID proj-roles, got %+v", gotParams[0])
	}
	if gotParams[1].ProjectID != "proj-override" {
		t.Fatalf("expected override project ID proj-override, got %+v", gotParams[1])
	}
}

func TestPeerCLISpawnWithRoleEphemeralAndDirectResultHandoff(t *testing.T) {
	srv := newMockPeerServer(t, "skp_role_spawn_tok")
	srv.emitNoise = true
	env := envLookup(map[string]string{
		EnvAddr:      srv.httpAddr(),
		EnvToken:     "skp_role_spawn_tok",
		EnvSessionID: "sess-parent",
		EnvProjectID: "proj-roles",
	})

	var (
		mu          sync.Mutex
		spawnParams []protocol.PeerSpawnParams
		waitResult  protocol.PeerWaitResult
	)

	srv.on(protocol.MethodPeerSpawn, func(raw json.RawMessage) (any, *protocol.RPCError) {
		var p protocol.PeerSpawnParams
		_ = json.Unmarshal(raw, &p)
		mu.Lock()
		spawnParams = append(spawnParams, p)
		idx := len(spawnParams)
		mu.Unlock()

		// Emulate daemon role resolution when --harness is omitted.
		harness := p.Harness
		model := p.Model
		effort := p.ReasoningEffort
		ephemeral := false
		if p.Role == "fast" {
			if harness == "" {
				harness = protocol.HarnessCodex
			}
			if model == "" {
				model = "gpt-5.4-mini"
			}
			if effort == "" {
				effort = "low"
			}
			ephemeral = true
		} else if p.Role == "review" {
			if harness == "" {
				harness = protocol.HarnessOMP
			}
			if model == "" {
				model = "claude-sonnet-4-6"
			}
			if effort == "" {
				effort = "high"
			}
			ephemeral = true
		}
		if p.Ephemeral != nil {
			ephemeral = *p.Ephemeral
		}

		sessID := "sess-role-child-" + string(rune('0'+idx))
		return protocol.PeerSpawnResult{
			Session: protocol.Session{
				ID:              sessID,
				ProjectID:       p.ProjectID,
				ParentSessionID: p.FromSessionID,
				Role:            p.Role,
				Ephemeral:       ephemeral,
				Title:           p.Title,
				Harness:         harness,
				Model:           model,
				ReasoningEffort: effort,
				Status:          protocol.SessionRunning,
			},
			Dispatched:   p.Prompt != "",
			HopDepth:     1,
			DeliveredSeq: 90 + uint64(idx),
		}, nil
	})

	srv.on(protocol.MethodPeerWait, func(raw json.RawMessage) (any, *protocol.RPCError) {
		mu.Lock()
		res := waitResult
		mu.Unlock()
		return res, nil
	})

	run := func(args ...string) (int, string, string) {
		var out, errBuf bytes.Buffer
		code := Run(context.Background(), args, RunOptions{
			Stdout:    &out,
			Stderr:    &errBuf,
			LookupEnv: env,
		})
		return code, out.String(), errBuf.String()
	}

	// 1. Spawn with --role fast and NO --harness; Ephemeral must be nil (inherit role default).
	code, out, errOut := run("spawn", "--role", "fast", "--prompt", "summarize auth flow")
	if code != 0 || errOut != "" {
		t.Fatalf("spawn --role fast failed: code=%d stderr=%q", code, errOut)
	}
	for _, want := range []string{
		"spawned sess-role-child-1 role=fast harness=codex model=gpt-5.4-mini effort=low",
		"(ephemeral)",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("spawn --role fast text missing %q in:\n%s", want, out)
		}
	}

	// 2. Spawn with uppercase --role + explicit --ephemeral (normalizes role, sends Ephemeral=&true).
	code, out, errOut = run("spawn", "--role", "FAST", "--ephemeral", "grep handlers")
	if code != 0 || errOut != "" {
		t.Fatalf("spawn --role FAST --ephemeral failed: code=%d stderr=%q", code, errOut)
	}
	if !strings.Contains(out, "role=fast") || !strings.Contains(out, "(ephemeral)") {
		t.Fatalf("unexpected spawn --ephemeral text output:\n%s", out)
	}

	// 3. Spawn with --role review --keep-open (sends Ephemeral=&false, hides (ephemeral) badge).
	code, out, errOut = run("spawn", "--role", "review", "--keep-open", "--prompt", "audit handlers")
	if code != 0 || errOut != "" {
		t.Fatalf("spawn --role review --keep-open failed: code=%d stderr=%q", code, errOut)
	}
	if !strings.Contains(out, "role=review") || strings.Contains(out, "(ephemeral)") {
		t.Fatalf("unexpected spawn --keep-open text output:\n%s", out)
	}

	// 4. Spawn with --role fast --wait returning FinalReply + telemetry (estimated cost, Codex token accounting).
	mu.Lock()
	waitResult = protocol.PeerWaitResult{
		Matched: true,
		Reason:  "idle",
		Presence: &protocol.PeerPresence{
			SessionID: "sess-role-child-4",
			Harness:   protocol.HarnessCodex,
			Status:    protocol.SessionIdle,
			LastSeq:   120,
		},
		FinalReply:   "Auth uses loopback bearer tokens.\nChecked internal/peercli/client.go.",
		ChangedFiles: []string{"internal/peercli/cli.go", "internal/peercli/client.go"},
		DurationMs:   2400,
		TTFTMs:       320,
		TokensPerSec: 84.5,
		Usage: &protocol.TokenUsage{
			InputTokens:     1000, // Codex: includes CachedTokens
			CachedTokens:    400,
			OutputTokens:    250, // Codex: includes ReasoningTokens
			ReasoningTokens: 50,
			CostUSD:         0.0012,
			CostSource:      protocol.UsageCostSourceEstimated,
		},
	}
	mu.Unlock()

	code, out, errOut = run("spawn", "--role", "fast", "--wait", "--prompt", "check auth and update CLI")
	if code != 0 || errOut != "" {
		t.Fatalf("spawn --role fast --wait failed: code=%d stderr=%q", code, errOut)
	}
	for _, want := range []string{
		"spawned sess-role-child-4 role=fast harness=codex model=gpt-5.4-mini effort=low",
		"(ephemeral)",
		"wait matched=true reason=idle session=sess-role-child-4 status=idle seq=120",
		"summary: 2.4s | ttft=320ms | 84.5 tok/s | 1250 tok | ~$0.0012 | files: internal/peercli/cli.go, internal/peercli/client.go",
		"final_reply:\nAuth uses loopback bearer tokens.\nChecked internal/peercli/client.go.",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("spawn --wait text missing %q in:\n%s", want, out)
		}
	}

	// 5. Same --role fast --wait with --json returns full Wait handoff fields cleanly.
	code, out, errOut = run("spawn", "--role", "fast", "--wait", "--prompt", "json check", "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("spawn --role fast --wait --json failed: code=%d stderr=%q", code, errOut)
	}
	var swRes SpawnAndWaitResult
	if err := json.Unmarshal([]byte(out), &swRes); err != nil {
		t.Fatalf("unmarshal spawn --wait --json failed: %v out=%q", err, out)
	}
	if swRes.Session.Role != "fast" || !swRes.Session.Ephemeral || swRes.Wait == nil ||
		!strings.Contains(swRes.Wait.FinalReply, "Auth uses loopback bearer tokens.") ||
		len(swRes.Wait.ChangedFiles) != 2 || swRes.Wait.DurationMs != 2400 ||
		swRes.Wait.TokensPerSec != 84.5 || swRes.Wait.Usage == nil || swRes.Wait.Usage.CostUSD != 0.0012 {
		t.Fatalf("unexpected spawn --wait --json result: %+v", swRes)
	}

	// 6. Standalone `wait` also renders FinalReply and reported cost ($0.0012 without ~) + OMP non-overlapping tokens.
	mu.Lock()
	waitResult = protocol.PeerWaitResult{
		Matched: true,
		Reason:  "turn_completed",
		Presence: &protocol.PeerPresence{
			SessionID: "sess-role-child-4",
			Harness:   protocol.HarnessOMP,
			Status:    protocol.SessionIdle,
			LastSeq:   130,
		},
		FinalReply:   "Review complete: no regressions found.",
		DurationMs:   65000,
		TokensPerSec: 120.4,
		Usage: &protocol.TokenUsage{
			InputTokens:  800,
			CachedTokens: 200,
			OutputTokens: 300,
			CostUSD:      0.0012,
			CostSource:   protocol.UsageCostSourceReported,
		},
	}
	mu.Unlock()

	code, out, errOut = run("wait", "sess-role-child-4", "--until", "turn_completed")
	if code != 0 || errOut != "" {
		t.Fatalf("wait text failed: code=%d stderr=%q", code, errOut)
	}
	for _, want := range []string{
		"wait matched=true reason=turn_completed session=sess-role-child-4 status=idle seq=130",
		"summary: 1m5s | 120 tok/s | 1300 tok | $0.0012",
		"final_reply:\nReview complete: no regressions found.",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("wait text missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "~$0.0012") {
		t.Fatalf("reported cost must not have ~ prefix in:\n%s", out)
	}

	// Inspect recorded PeerSpawnParams across the 5 spawn invocations.
	mu.Lock()
	gotSpawns := append([]protocol.PeerSpawnParams(nil), spawnParams...)
	mu.Unlock()
	if len(gotSpawns) != 5 {
		t.Fatalf("expected 5 peer.spawn calls, got %d", len(gotSpawns))
	}
	// Call 0: --role fast without --harness and without --ephemeral/--keep-open
	if gotSpawns[0].Role != "fast" || gotSpawns[0].Harness != "" || gotSpawns[0].Ephemeral != nil || gotSpawns[0].Prompt != "summarize auth flow" {
		t.Fatalf("unexpected spawn[0] params: %+v", gotSpawns[0])
	}
	// Call 1: --role FAST --ephemeral
	if gotSpawns[1].Role != "fast" || gotSpawns[1].Harness != "" || gotSpawns[1].Ephemeral == nil || !*gotSpawns[1].Ephemeral {
		t.Fatalf("unexpected spawn[1] params: %+v", gotSpawns[1])
	}
	// Call 2: --role review --keep-open
	if gotSpawns[2].Role != "review" || gotSpawns[2].Harness != "" || gotSpawns[2].Ephemeral == nil || *gotSpawns[2].Ephemeral {
		t.Fatalf("unexpected spawn[2] params: %+v", gotSpawns[2])
	}

	// 7. Role RPC errors (ERR_ROLE_NOT_FOUND / ERR_ROLE_UNAVAILABLE) surface cleanly.
	srv.on(protocol.MethodPeerSpawn, func(raw json.RawMessage) (any, *protocol.RPCError) {
		return nil, protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrRoleNotFound, `role "custom" not found`, map[string]any{"role": "custom"})
	})
	code, out, errOut = run("spawn", "--role", "custom", "--prompt", "hi", "--json")
	if code != 1 || out != "" {
		t.Fatalf("expected exit 1 on ERR_ROLE_NOT_FOUND, got code=%d out=%q stderr=%q", code, out, errOut)
	}
	var roleErr protocol.RPCError
	if err := json.Unmarshal([]byte(errOut), &roleErr); err != nil || roleErr.ErrorCode != protocol.ErrRoleNotFound {
		t.Fatalf("expected ERR_ROLE_NOT_FOUND JSON error, err=%v raw=%q", err, errOut)
	}
}

func TestPeerCLIWatchAndSpawnNotifyParentFlags(t *testing.T) {
	srv := newMockPeerServer(t, "skp_watch_cli_tok")

	var (
		mu          sync.Mutex
		watchParams []protocol.PeerWatchParams
		spawnParams []protocol.PeerSpawnParams
	)
	expAt := time.Date(2026, 12, 29, 9, 30, 0, 0, time.UTC)
	srv.on(protocol.MethodPeerWatch, func(raw json.RawMessage) (any, *protocol.RPCError) {
		var p protocol.PeerWatchParams
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, err.Error(), nil)
		}
		mu.Lock()
		watchParams = append(watchParams, p)
		mu.Unlock()
		if p.Cancel {
			return protocol.PeerWatchResult{
				CallerSessionID: p.CallerSessionID,
				TargetSessionID: p.TargetSessionID,
				Cancelled:       true,
				CancelledCount:  1,
			}, nil
		}
		if p.TargetSessionID == "sess-done" {
			return protocol.PeerWatchResult{
				CallerSessionID: p.CallerSessionID,
				TargetSessionID: p.TargetSessionID,
				Until:           p.Until,
				AlreadyMatched:  true,
				Wait:            &protocol.PeerWaitResult{Matched: true, Reason: "idle", FinalReply: "Already finished."},
			}, nil
		}
		return protocol.PeerWatchResult{
			WatchID:         "pwatch_abc",
			CallerSessionID: p.CallerSessionID,
			TargetSessionID: p.TargetSessionID,
			ReplyToID:       p.ReplyToID,
			Until:           p.Until,
			ExpiresAt:       &expAt,
		}, nil
	})
	srv.on(protocol.MethodPeerSpawn, func(raw json.RawMessage) (any, *protocol.RPCError) {
		var p protocol.PeerSpawnParams
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, err.Error(), nil)
		}
		mu.Lock()
		spawnParams = append(spawnParams, p)
		mu.Unlock()
		return protocol.PeerSpawnResult{
			Session:    protocol.Session{ID: "sess-child-notify", Harness: p.Harness, Ephemeral: true},
			Dispatched: true,
			HopDepth:   1,
		}, nil
	})
	srv.on(protocol.MethodPeerWait, func(raw json.RawMessage) (any, *protocol.RPCError) {
		return protocol.PeerWaitResult{Matched: true, Reason: "idle"}, nil
	})

	env := envLookup(map[string]string{
		EnvAddr:      srv.httpAddr(),
		EnvToken:     "skp_watch_cli_tok",
		EnvProjectID: "proj-watch-cli",
		EnvSessionID: "sess-caller-cli",
	})
	run := func(args ...string) (int, string, string) {
		var out, errOut bytes.Buffer
		code := Run(context.Background(), args, RunOptions{
			Stdout:    &out,
			Stderr:    &errOut,
			LookupEnv: env,
		})
		return code, out.String(), errOut.String()
	}

	// 1. Arm watch with positional target, --ttl, --note
	code, out, errOut := run("watch", "sess-target-1", "--until", "idle", "--ttl", "45m", "--note", "continue swipe-back")
	if code != 0 || errOut != "" {
		t.Fatalf("peer watch arm failed: code=%d stderr=%q", code, errOut)
	}
	if !strings.Contains(out, "watching sess-target-1 id=pwatch_abc until=idle") {
		t.Fatalf("unexpected watch output: %q", out)
	}

	// 2. Watch already-matched target
	code, out, errOut = run("watch", "sess-done")
	if code != 0 || !strings.Contains(out, "watch already matched target=sess-done") || !strings.Contains(out, "Already finished.") {
		t.Fatalf("unexpected already-matched watch output: code=%d out=%q err=%q", code, out, errOut)
	}

	// 3. Cancel watch
	code, out, errOut = run("watch", "--to", "sess-target-1", "--cancel")
	if code != 0 || !strings.Contains(out, "watch cancelled (count=1)") {
		t.Fatalf("unexpected cancel watch output: code=%d out=%q err=%q", code, out, errOut)
	}

	// 4. Spawn NotifyParent defaults: async -> true, --wait -> false, --no-notify -> false
	if code, _, errOut = run("spawn", "--harness", "codex", "--prompt", "async job"); code != 0 {
		t.Fatalf("spawn async failed: code=%d err=%q", code, errOut)
	}
	if code, _, errOut = run("spawn", "--harness", "codex", "--prompt", "sync job", "--wait"); code != 0 {
		t.Fatalf("spawn --wait failed: code=%d err=%q", code, errOut)
	}
	if code, _, errOut = run("spawn", "--harness", "codex", "--prompt", "silent job", "--no-notify"); code != 0 {
		t.Fatalf("spawn --no-notify failed: code=%d err=%q", code, errOut)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(watchParams) != 3 {
		t.Fatalf("expected 3 watch RPCs, got %d", len(watchParams))
	}
	if watchParams[0].TargetSessionID != "sess-target-1" || watchParams[0].TimeoutMS != int((45*time.Minute).Milliseconds()) || watchParams[0].Note != "continue swipe-back" {
		t.Fatalf("unexpected watchParams[0]: %+v", watchParams[0])
	}
	if !watchParams[2].Cancel || watchParams[2].TargetSessionID != "sess-target-1" {
		t.Fatalf("unexpected watchParams[2]: %+v", watchParams[2])
	}
	if len(spawnParams) != 3 {
		t.Fatalf("expected 3 spawn RPCs, got %d", len(spawnParams))
	}
	if spawnParams[0].NotifyParent == nil || !*spawnParams[0].NotifyParent {
		t.Fatalf("async spawn must default NotifyParent=true, got %+v", spawnParams[0].NotifyParent)
	}
	if spawnParams[1].NotifyParent == nil || *spawnParams[1].NotifyParent {
		t.Fatalf("spawn --wait must set NotifyParent=false, got %+v", spawnParams[1].NotifyParent)
	}
	if spawnParams[2].NotifyParent == nil || *spawnParams[2].NotifyParent {
		t.Fatalf("spawn --no-notify must set NotifyParent=false, got %+v", spawnParams[2].NotifyParent)
	}
}
