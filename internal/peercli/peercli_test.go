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
}

func TestPeerCLIUsageValidationAndHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer

	// Root help
	if code := Run(context.Background(), []string{}, RunOptions{Stdout: &stdout, Stderr: &stderr}); code != 0 || !strings.Contains(stdout.String(), "Usage: skeind peer") {
		t.Fatalf("expected help exit 0, got code=%d out=%q", code, stdout.String())
	}

	// Subcommand help
	stdout.Reset()
	if code := Run(context.Background(), []string{"send", "--help"}, RunOptions{Stdout: &stdout, Stderr: &stderr}); code != 0 || !strings.Contains(stdout.String(), "skeind peer send") {
		t.Fatalf("expected send help exit 0, got code=%d out=%q", code, stdout.String())
	}

	badInvocations := [][]string{
		{"unknown-cmd"},
		{"read"},
		{"read", "sess-1", "--full", "--delta"},
		{"diff"},
		{"send", "sess-1"},
		{"send", "sess-1", "hi", "--kind", "bogus"},
		{"ask", "sess-1", "hi", "--timeout", "0s"},
		{"wait"},
		{"wait", "sess-1", "--until", "bogus"},
		{"claim"},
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
