package protocol_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

func fixturePath(t *testing.T, name string) string {
	t.Helper()
	return filepath.Join("..", "..", "protocol", "fixtures", name)
}

func TestGoldenHandshakeFixture(t *testing.T) {
	raw, err := os.ReadFile(fixturePath(t, "handshake.json"))
	if err != nil {
		t.Fatalf("read handshake fixture: %v", err)
	}

	var doc struct {
		Request  protocol.Request  `json:"request"`
		Response protocol.Response `json:"response"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal handshake fixture: %v", err)
	}

	if err := doc.Request.Validate(); err != nil {
		t.Fatalf("request validate: %v", err)
	}
	if doc.Request.ID == nil || doc.Request.ID.RawValue() != "req-handshake-1" {
		t.Fatalf("unexpected request ID: %+v", doc.Request.ID)
	}
	if doc.Request.Method != protocol.MethodAuthHandshake {
		t.Fatalf("unexpected method: %q", doc.Request.Method)
	}

	var reqParams protocol.AuthHandshakeRequest
	if err := json.Unmarshal(doc.Request.Params, &reqParams); err != nil {
		t.Fatalf("unmarshal request params: %v", err)
	}
	if reqParams.AfterSeq != 42 || reqParams.SchemaVersion != protocol.SchemaVersion {
		t.Fatalf("unexpected handshake params: %+v", reqParams)
	}

	var respResult protocol.AuthHandshakeResponse
	if err := json.Unmarshal(doc.Response.Result, &respResult); err != nil {
		t.Fatalf("unmarshal response result: %v", err)
	}
	if !respResult.ZeroTelemetry {
		t.Fatal("expected zero_telemetry = true")
	}
	if len(respResult.Harnesses) != 4 {
		t.Fatalf("expected 4 harnesses, got %d", len(respResult.Harnesses))
	}
	for _, h := range respResult.Harnesses {
		if !h.Kind.Valid() {
			t.Fatalf("invalid harness kind %q", h.Kind)
		}
	}
}

func TestGoldenEventsStreamFixture(t *testing.T) {
	raw, err := os.ReadFile(fixturePath(t, "events_stream.json"))
	if err != nil {
		t.Fatalf("read events_stream fixture: %v", err)
	}

	var events []protocol.EventEnvelope
	if err := json.Unmarshal(raw, &events); err != nil {
		t.Fatalf("unmarshal events_stream: %v", err)
	}
	if len(events) != 4 {
		t.Fatalf("expected 4 events, got %d", len(events))
	}

	var prevSeq uint64
	for i, ev := range events {
		if ev.Seq <= prevSeq {
			t.Fatalf("event[%d] seq %d is not strictly monotonic after %d", i, ev.Seq, prevSeq)
		}
		prevSeq = ev.Seq
	}

	var started protocol.TurnStartedPayload
	if err := json.Unmarshal(events[0].Payload, &started); err != nil {
		t.Fatalf("unmarshal turn.started payload: %v", err)
	}
	if len(started.Attachments) != 2 {
		t.Fatalf("expected 2 attachments, got %d", len(started.Attachments))
	}

	var approval protocol.ApprovalRequest
	if err := json.Unmarshal(events[3].Payload, &approval); err != nil {
		t.Fatalf("unmarshal approval.requested payload: %v", err)
	}
	if approval.Kind != protocol.ApprovalCommand || len(approval.Options) != 3 {
		t.Fatalf("unexpected approval payload: %+v", approval)
	}
}

func TestGoldenStructuredErrorFixtureAndIDRoundTrip(t *testing.T) {
	raw, err := os.ReadFile(fixturePath(t, "error_i18n.json"))
	if err != nil {
		t.Fatalf("read error_i18n fixture: %v", err)
	}

	var resp protocol.Response
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatalf("unmarshal error response: %v", err)
	}
	if resp.ID.RawValue() != int64(7) {
		t.Fatalf("expected integer id 7, got %v", resp.ID.RawValue())
	}
	if resp.Error == nil {
		t.Fatal("expected non-nil RPCError")
	}
	if resp.Error.Code != protocol.CodeFingerprintInvalid {
		t.Fatalf("expected code %d, got %d", protocol.CodeFingerprintInvalid, resp.Error.Code)
	}
	if resp.Error.ErrorCode != protocol.ErrCertFingerprintMismatch {
		t.Fatalf("expected error_code %q, got %q", protocol.ErrCertFingerprintMismatch, resp.Error.ErrorCode)
	}
	if resp.Error.Args["host_id"] != "devbox-lab" {
		t.Fatalf("expected args.host_id = devbox-lab, got %v", resp.Error.Args["host_id"])
	}

	encoded, err := json.Marshal(resp)
	if err != nil {
		t.Fatalf("re-marshal error response: %v", err)
	}
	var roundtrip protocol.Response
	if err := json.Unmarshal(encoded, &roundtrip); err != nil {
		t.Fatalf("roundtrip unmarshal: %v", err)
	}
	if roundtrip.ID.String() != resp.ID.String() || roundtrip.Error.ErrorCode != resp.Error.ErrorCode {
		t.Fatalf("roundtrip mismatch: got %+v", roundtrip)
	}
}

func TestGoldenPairingBundleFixture(t *testing.T) {
	raw, err := os.ReadFile(fixturePath(t, "pairing_bundle.json"))
	if err != nil {
		t.Fatalf("read pairing_bundle fixture: %v", err)
	}

	var bundle protocol.PairingBundle
	if err := json.Unmarshal(raw, &bundle); err != nil {
		t.Fatalf("unmarshal pairing_bundle: %v", err)
	}
	if bundle.SchemaVersion != protocol.SchemaVersion {
		t.Fatalf("expected schema_version %q, got %q", protocol.SchemaVersion, bundle.SchemaVersion)
	}
	if bundle.HostName != "lab-gpu-01" || bundle.OneTimeCode != "SKN-9482-7310" {
		t.Fatalf("unexpected pairing bundle fields: %+v", bundle)
	}
	if bundle.Relay == nil || bundle.Relay.RouteID != "rt_9f82b1c4d5e6a708192a3b4c" {
		t.Fatalf("expected relay fallback endpoint in pairing bundle, got %+v", bundle.Relay)
	}
}

func TestGoldenRelayEnvelopeFixtureAndTransportModes(t *testing.T) {
	for _, mode := range []protocol.TransportMode{
		protocol.TransportLocal,
		protocol.TransportSSH,
		protocol.TransportWSS,
		protocol.TransportRelay,
	} {
		if !mode.Valid() {
			t.Fatalf("expected transport mode %q to be valid", mode)
		}
	}
	if protocol.TransportMode("carrier-pigeon").Valid() {
		t.Fatal("expected unknown transport mode to be invalid")
	}

	raw, err := os.ReadFile(fixturePath(t, "relay_envelope.json"))
	if err != nil {
		t.Fatalf("read relay_envelope fixture: %v", err)
	}
	var frames []protocol.RelayEnvelope
	if err := json.Unmarshal(raw, &frames); err != nil {
		t.Fatalf("unmarshal relay_envelope: %v", err)
	}
	if len(frames) != 2 {
		t.Fatalf("expected 2 relay frames, got %d", len(frames))
	}
	if frames[0].Type != protocol.RelayFrameBind || frames[0].Role != protocol.RelayRoleHost {
		t.Fatalf("unexpected bind frame: %+v", frames[0])
	}
	if frames[1].Type != protocol.RelayFrameCiphertext || frames[1].Seq != 1 || frames[1].Ciphertext == "" {
		t.Fatalf("unexpected ciphertext frame: %+v", frames[1])
	}
}

func TestClassifyApprovalBoundaryAllSix(t *testing.T) {
	wsRoot := filepath.Join(t.TempDir(), "repo")

	cases := []struct {
		name string
		req  protocol.ApprovalRequest
		root string
		want protocol.ApprovalBoundary
	}{
		{
			name: "explicit preset boundary preserved",
			req: protocol.ApprovalRequest{
				Kind:     protocol.ApprovalCommand,
				Boundary: protocol.BoundaryNetwork,
				Command:  "echo ok",
			},
			root: wsRoot,
			want: protocol.BoundaryNetwork,
		},
		{
			name: "destructive git push force",
			req: protocol.ApprovalRequest{
				Kind:    protocol.ApprovalCommand,
				Command: "git push origin main --force",
				Cwd:     wsRoot,
			},
			root: wsRoot,
			want: protocol.BoundaryDestructiveGit,
		},
		{
			name: "destructive git push -f",
			req: protocol.ApprovalRequest{
				Kind:    protocol.ApprovalCommand,
				Command: "git push -f origin feat/test",
				Cwd:     wsRoot,
			},
			root: wsRoot,
			want: protocol.BoundaryDestructiveGit,
		},
		{
			name: "destructive git reset hard",
			req: protocol.ApprovalRequest{
				Kind:    protocol.ApprovalCommand,
				Command: "git reset --hard HEAD~2",
				Cwd:     wsRoot,
			},
			root: wsRoot,
			want: protocol.BoundaryDestructiveGit,
		},
		{
			name: "destructive git clean -fd",
			req: protocol.ApprovalRequest{
				Kind:    protocol.ApprovalCommand,
				Command: "git clean -fd",
				Cwd:     wsRoot,
			},
			root: wsRoot,
			want: protocol.BoundaryDestructiveGit,
		},
		{
			name: "destructive git rebase",
			req: protocol.ApprovalRequest{
				Kind:    protocol.ApprovalCommand,
				Command: "git rebase main",
				Cwd:     wsRoot,
			},
			root: wsRoot,
			want: protocol.BoundaryDestructiveGit,
		},
		{
			name: "destructive rm -rf root",
			req: protocol.ApprovalRequest{
				Kind:    protocol.ApprovalCommand,
				Command: "rm -rf /",
				Cwd:     wsRoot,
			},
			root: wsRoot,
			want: protocol.BoundaryDestructiveGit,
		},
		{
			name: "destructive rm -rf outside workspace",
			req: protocol.ApprovalRequest{
				Kind:    protocol.ApprovalCommand,
				Command: "rm -rf ../other-repo",
				Cwd:     wsRoot,
			},
			root: wsRoot,
			want: protocol.BoundaryDestructiveGit,
		},
		{
			name: "secrets .env file edit inside workspace escalates as secrets",
			req: protocol.ApprovalRequest{
				Kind:     protocol.ApprovalFileEdit,
				FilePath: filepath.Join(wsRoot, ".env"),
			},
			root: wsRoot,
			want: protocol.BoundarySecrets,
		},
		{
			name: "secrets .env.local file edit",
			req: protocol.ApprovalRequest{
				Kind:     protocol.ApprovalFileEdit,
				FilePath: filepath.Join(wsRoot, ".env.local"),
			},
			root: wsRoot,
			want: protocol.BoundarySecrets,
		},
		{
			name: "secrets ssh key path",
			req: protocol.ApprovalRequest{
				Kind:     protocol.ApprovalFileEdit,
				FilePath: `C:\Users\alice\.ssh\id_ed25519`,
			},
			root: wsRoot,
			want: protocol.BoundarySecrets,
		},
		{
			name: "secrets aws credentials in command",
			req: protocol.ApprovalRequest{
				Kind:    protocol.ApprovalCommand,
				Command: "cat ~/.aws/credentials",
				Cwd:     wsRoot,
			},
			root: wsRoot,
			want: protocol.BoundarySecrets,
		},
		{
			name: "secrets npmrc and keychain and token",
			req: protocol.ApprovalRequest{
				Kind:    protocol.ApprovalCommand,
				Command: "cat ~/.npmrc",
				Cwd:     wsRoot,
			},
			root: wsRoot,
			want: protocol.BoundarySecrets,
		},
		{
			name: "network approval kind",
			req: protocol.ApprovalRequest{
				Kind:    protocol.ApprovalNetwork,
				Command: "fetch metadata",
				Cwd:     wsRoot,
			},
			root: wsRoot,
			want: protocol.BoundaryNetwork,
		},
		{
			name: "network curl command",
			req: protocol.ApprovalRequest{
				Kind:    protocol.ApprovalCommand,
				Command: "curl -s https://example.com/health",
				Cwd:     wsRoot,
			},
			root: wsRoot,
			want: protocol.BoundaryNetwork,
		},
		{
			name: "network ssh and nc commands",
			req: protocol.ApprovalRequest{
				Kind:    protocol.ApprovalCommand,
				Command: "nc -zv 10.0.0.1 443",
				Cwd:     wsRoot,
			},
			root: wsRoot,
			want: protocol.BoundaryNetwork,
		},
		{
			name: "outside workspace file edit",
			req: protocol.ApprovalRequest{
				Kind:     protocol.ApprovalFileEdit,
				FilePath: filepath.Join(filepath.Dir(wsRoot), "outside.go"),
			},
			root: wsRoot,
			want: protocol.BoundaryOutsideWorkspace,
		},
		{
			name: "outside workspace relative parent path",
			req: protocol.ApprovalRequest{
				Kind:     protocol.ApprovalFileEdit,
				FilePath: filepath.Join("..", "outside.go"),
				Cwd:      wsRoot,
			},
			root: wsRoot,
			want: protocol.BoundaryOutsideWorkspace,
		},
		{
			name: "outside workspace cwd",
			req: protocol.ApprovalRequest{
				Kind:    protocol.ApprovalCommand,
				Command: "ls -la",
				Cwd:     filepath.Dir(wsRoot),
			},
			root: wsRoot,
			want: protocol.BoundaryOutsideWorkspace,
		},
		{
			name: "workspace write absolute inside workspace",
			req: protocol.ApprovalRequest{
				Kind:     protocol.ApprovalFileEdit,
				FilePath: filepath.Join(wsRoot, "internal", "app.go"),
			},
			root: wsRoot,
			want: protocol.BoundaryWorkspaceWrite,
		},
		{
			name: "workspace write relative inside workspace",
			req: protocol.ApprovalRequest{
				Kind:     protocol.ApprovalFileEdit,
				FilePath: filepath.Join("pkg", "main.go"),
				Cwd:      wsRoot,
			},
			root: wsRoot,
			want: protocol.BoundaryWorkspaceWrite,
		},
		{
			name: "default command boundary inside workspace",
			req: protocol.ApprovalRequest{
				Kind:    protocol.ApprovalCommand,
				Command: "go test ./pkg/protocol/...",
				Cwd:     wsRoot,
			},
			root: wsRoot,
			want: protocol.BoundaryCommand,
		},
		{
			name: "word ending in nc does not falsely trigger network",
			req: protocol.ApprovalRequest{
				Kind:    protocol.ApprovalCommand,
				Command: "echo sync func done",
				Cwd:     wsRoot,
			},
			root: wsRoot,
			want: protocol.BoundaryCommand,
		},
		{
			name: "multi-path file edit all inside workspace",
			req: protocol.ApprovalRequest{
				Kind:     protocol.ApprovalFileEdit,
				FilePath: filepath.Join(wsRoot, "pkg", "a.go"),
				FilePaths: []string{
					filepath.Join(wsRoot, "pkg", "a.go"),
					filepath.Join(wsRoot, "pkg", "b.go"),
				},
				Cwd: wsRoot,
			},
			root: wsRoot,
			want: protocol.BoundaryWorkspaceWrite,
		},
		{
			name: "multi-path file edit first inside second outside escalates outside_workspace",
			req: protocol.ApprovalRequest{
				Kind:     protocol.ApprovalFileEdit,
				FilePath: filepath.Join(wsRoot, "pkg", "a.go"),
				FilePaths: []string{
					filepath.Join(wsRoot, "pkg", "a.go"),
					filepath.Join(filepath.Dir(wsRoot), "escape.go"),
				},
				Cwd: wsRoot,
			},
			root: wsRoot,
			want: protocol.BoundaryOutsideWorkspace,
		},
		{
			name: "multi-path file edit first inside second relative escape escalates outside_workspace",
			req: protocol.ApprovalRequest{
				Kind:     protocol.ApprovalFileEdit,
				FilePath: filepath.Join("pkg", "a.go"),
				FilePaths: []string{
					filepath.Join("pkg", "a.go"),
					filepath.Join("..", "escape.go"),
				},
				Cwd: wsRoot,
			},
			root: wsRoot,
			want: protocol.BoundaryOutsideWorkspace,
		},
		{
			name: "multi-path file edit first inside second secret escalates secrets",
			req: protocol.ApprovalRequest{
				Kind:     protocol.ApprovalFileEdit,
				FilePath: filepath.Join(wsRoot, "pkg", "a.go"),
				FilePaths: []string{
					filepath.Join(wsRoot, "pkg", "a.go"),
					filepath.Join(wsRoot, ".env"),
				},
				Cwd: wsRoot,
			},
			root: wsRoot,
			want: protocol.BoundarySecrets,
		},
		{
			name: "file edit with no target paths fails closed to command",
			req: protocol.ApprovalRequest{
				Kind: protocol.ApprovalFileEdit,
				Cwd:  wsRoot,
			},
			root: wsRoot,
			want: protocol.BoundaryCommand,
		},
		{
			name: "multi-path file edit without workspaceRoot escalates when any path is rooted",
			req: protocol.ApprovalRequest{
				Kind:     protocol.ApprovalFileEdit,
				FilePath: filepath.Join("pkg", "a.go"),
				FilePaths: []string{
					filepath.Join("pkg", "a.go"),
					filepath.Join(wsRoot, "abs.go"),
				},
			},
			root: "",
			want: protocol.BoundaryOutsideWorkspace,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := protocol.ClassifyApprovalBoundary(tc.req, tc.root)
			if got != tc.want {
				t.Fatalf("ClassifyApprovalBoundary(%+v, %q) = %q, want %q", tc.req, tc.root, got, tc.want)
			}
		})
	}
}

func TestSessionSourceContextAndAdditiveProtocolRoundTrip(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Millisecond)
	sessWithout := protocol.Session{
		ID:      "sess_plain",
		Title:   "Plain",
		Harness: protocol.HarnessCodex,
	}
	rawPlain, err := json.Marshal(sessWithout)
	if err != nil {
		t.Fatalf("marshal plain session: %v", err)
	}
	if strings.Contains(string(rawPlain), "source_context") {
		t.Fatalf("expected source_context omitempty when nil, got %s", string(rawPlain))
	}

	sessWith := sessWithout
	sessWith.SourceContext = &protocol.SessionSourceContext{
		RepoRoot:     "/workspace/skein",
		WorktreePath: "/workspace/skein",
		Branch:       "feat/design",
		HeadSHA:      "1234567890abcdef",
		CapturedAt:   now,
	}
	rawWith, err := json.Marshal(sessWith)
	if err != nil {
		t.Fatalf("marshal session with source_context: %v", err)
	}
	var decoded protocol.Session
	if err := json.Unmarshal(rawWith, &decoded); err != nil {
		t.Fatalf("unmarshal session: %v", err)
	}
	if decoded.SourceContext == nil ||
		decoded.SourceContext.Branch != "feat/design" ||
		decoded.SourceContext.HeadSHA != "1234567890abcdef" ||
		!decoded.SourceContext.CapturedAt.Equal(now) {
		t.Fatalf("source_context roundtrip mismatch: %+v", decoded.SourceContext)
	}

	queuedEv, err := protocol.NewEventEnvelope(10, 2, "sess_1", "", now, protocol.EventTurnQueued, protocol.TurnQueuedPayload{
		QueueID:   "q_1",
		SessionID: "sess_1",
		Prompt:    "follow up",
		Action:    "queued",
		Position:  1,
	})
	if err != nil {
		t.Fatalf("NewEventEnvelope turn.queued: %v", err)
	}
	var queuedPayload protocol.TurnQueuedPayload
	if err := json.Unmarshal(queuedEv.Payload, &queuedPayload); err != nil {
		t.Fatalf("unmarshal turn.queued payload: %v", err)
	}
	if queuedEv.Type != protocol.EventTurnQueued || queuedPayload.QueueID != "q_1" || queuedPayload.Action != "queued" || queuedPayload.Position != 1 {
		t.Fatalf("unexpected turn.queued envelope/payload: %+v %+v", queuedEv, queuedPayload)
	}
}

func TestModelInfoBranchRefAndReasoningEffortRoundTrip(t *testing.T) {
	if protocol.MethodWorktreeBranches != "worktree.branches" {
		t.Fatalf("unexpected MethodWorktreeBranches: %q", protocol.MethodWorktreeBranches)
	}

	mi := protocol.ModelInfo{
		ID:              "gpt-5.3-codex",
		DisplayName:     "GPT-5.3 Codex",
		Provider:        "OpenAI",
		ReasoningEffort: "high",
		Efforts:         []string{"low", "medium", "high", "xhigh"},
		Default:         true,
	}
	rawMI, err := json.Marshal(mi)
	if err != nil {
		t.Fatalf("marshal ModelInfo: %v", err)
	}
	var decMI protocol.ModelInfo
	if err := json.Unmarshal(rawMI, &decMI); err != nil {
		t.Fatalf("unmarshal ModelInfo: %v", err)
	}
	if decMI.Provider != "OpenAI" || decMI.ReasoningEffort != "high" || len(decMI.Efforts) != 4 || !decMI.Default {
		t.Fatalf("ModelInfo roundtrip mismatch: %+v", decMI)
	}

	br := protocol.BranchRef{
		Name:         "feat/composer",
		Current:      false,
		IsDefault:    false,
		WorktreeID:   "wt_1234",
		WorktreePath: "/repo/.wt/composer",
	}
	rawBR, err := json.Marshal(br)
	if err != nil {
		t.Fatalf("marshal BranchRef: %v", err)
	}
	var decBR protocol.BranchRef
	if err := json.Unmarshal(rawBR, &decBR); err != nil {
		t.Fatalf("unmarshal BranchRef: %v", err)
	}
	if decBR != br {
		t.Fatalf("BranchRef roundtrip mismatch: got %+v, want %+v", decBR, br)
	}

	sess := protocol.Session{
		ID:              "sess_effort",
		Harness:         protocol.HarnessCodex,
		Model:           "gpt-5.3-codex",
		ReasoningEffort: "xhigh",
	}
	rawSess, err := json.Marshal(sess)
	if err != nil {
		t.Fatalf("marshal Session: %v", err)
	}
	var decSess protocol.Session
	if err := json.Unmarshal(rawSess, &decSess); err != nil {
		t.Fatalf("unmarshal Session: %v", err)
	}
	if decSess.ReasoningEffort != "xhigh" {
		t.Fatalf("Session.ReasoningEffort roundtrip mismatch: %+v", decSess)
	}

	createParams := protocol.CreateSessionParams{
		ProjectID:       "proj_1",
		Harness:         protocol.HarnessOMP,
		Model:           "anthropic/claude-opus-4-6",
		ReasoningEffort: "high",
	}
	rawCreate, err := json.Marshal(createParams)
	if err != nil {
		t.Fatalf("marshal CreateSessionParams: %v", err)
	}
	var decCreate protocol.CreateSessionParams
	if err := json.Unmarshal(rawCreate, &decCreate); err != nil || decCreate.ReasoningEffort != "high" {
		t.Fatalf("CreateSessionParams roundtrip mismatch: %+v err=%v", decCreate, err)
	}

	setHarnessParams := protocol.SetSessionHarnessParams{
		SessionID:       "sess_1",
		Harness:         protocol.HarnessCodex,
		Model:           "gpt-5.3-codex",
		ReasoningEffort: "medium",
	}
	rawSetH, err := json.Marshal(setHarnessParams)
	if err != nil {
		t.Fatalf("marshal SetSessionHarnessParams: %v", err)
	}
	var decSetH protocol.SetSessionHarnessParams
	if err := json.Unmarshal(rawSetH, &decSetH); err != nil || decSetH.ReasoningEffort != "medium" {
		t.Fatalf("SetSessionHarnessParams roundtrip mismatch: %+v err=%v", decSetH, err)
	}
}
