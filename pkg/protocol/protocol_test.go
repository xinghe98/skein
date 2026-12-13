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
	if len(respResult.Harnesses) != 5 {
		t.Fatalf("expected 5 harnesses, got %d", len(respResult.Harnesses))
	}
	hasDroid := false
	for _, h := range respResult.Harnesses {
		if !h.Kind.Valid() {
			t.Fatalf("invalid harness kind %q", h.Kind)
		}
		if h.Kind == protocol.HarnessDroid {
			hasDroid = true
			if !h.Capabilities.CanSteer {
				t.Fatalf("expected droid harness can_steer=true, got %+v", h.Capabilities)
			}
		}
	}
	if !hasDroid {
		t.Fatal("expected droid harness in handshake fixture")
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

func TestTransportModesAndRelayCipherSuite(t *testing.T) {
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
	if protocol.RelayCipherSuiteX25519ChaCha20Poly1305 != "X25519-ChaCha20Poly1305" {
		t.Fatalf("unexpected relay cipher suite %q", protocol.RelayCipherSuiteX25519ChaCha20Poly1305)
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

func TestHarnessCatalogStatusAndRefreshNotificationRoundTrip(t *testing.T) {
	if protocol.MethodHarnessRefreshModels != "harness.refresh_models" {
		t.Fatalf("unexpected MethodHarnessRefreshModels: %q", protocol.MethodHarnessRefreshModels)
	}
	if protocol.NotifyHarnessesUpdated != "harnesses.updated" {
		t.Fatalf("unexpected NotifyHarnessesUpdated: %q", protocol.NotifyHarnessesUpdated)
	}

	plain := protocol.HarnessInfo{
		Kind:        protocol.HarnessCodex,
		DisplayName: "Codex CLI",
		Available:   true,
	}
	rawPlain, err := json.Marshal(plain)
	if err != nil {
		t.Fatalf("marshal plain HarnessInfo: %v", err)
	}
	if strings.Contains(string(rawPlain), "catalog_status") ||
		strings.Contains(string(rawPlain), "catalog_error") ||
		strings.Contains(string(rawPlain), "models_fetched_at") {
		t.Fatalf("expected catalog status fields omitted when empty/nil, got %s", string(rawPlain))
	}

	fetchedAt := time.Date(2026, 12, 5, 11, 30, 0, 0, time.UTC)
	withCatalog := protocol.HarnessInfo{
		Kind:            protocol.HarnessCodex,
		DisplayName:     "Codex CLI",
		Available:       true,
		CatalogStatus:   "stale",
		CatalogError:    "rate limited",
		ModelsFetchedAt: &fetchedAt,
		Models: []protocol.ModelInfo{{
			ID:          "gpt-5.3-codex",
			DisplayName: "GPT-5.3 Codex",
			Efforts:     []string{"low", "medium", "high", "ultra"},
			Default:     true,
		}},
	}
	rawCatalog, err := json.Marshal(withCatalog)
	if err != nil {
		t.Fatalf("marshal HarnessInfo with catalog status: %v", err)
	}
	var decCatalog protocol.HarnessInfo
	if err := json.Unmarshal(rawCatalog, &decCatalog); err != nil {
		t.Fatalf("unmarshal HarnessInfo with catalog status: %v", err)
	}
	if decCatalog.CatalogStatus != "stale" ||
		decCatalog.CatalogError != "rate limited" ||
		decCatalog.ModelsFetchedAt == nil ||
		!decCatalog.ModelsFetchedAt.Equal(fetchedAt) ||
		len(decCatalog.Models) != 1 {
		t.Fatalf("HarnessInfo catalog roundtrip mismatch: %+v", decCatalog)
	}

	refreshParams := protocol.RefreshHarnessModelsParams{
		Harness: protocol.HarnessCodex,
		Force:   true,
	}
	rawRefresh, err := json.Marshal(refreshParams)
	if err != nil {
		t.Fatalf("marshal RefreshHarnessModelsParams: %v", err)
	}
	var decRefresh protocol.RefreshHarnessModelsParams
	if err := json.Unmarshal(rawRefresh, &decRefresh); err != nil {
		t.Fatalf("unmarshal RefreshHarnessModelsParams: %v", err)
	}
	if decRefresh != refreshParams {
		t.Fatalf("RefreshHarnessModelsParams roundtrip mismatch: got %+v, want %+v", decRefresh, refreshParams)
	}

	updatedPayload := protocol.HarnessesUpdatedPayload{
		Harnesses: []protocol.HarnessInfo{withCatalog},
	}
	rawUpdated, err := json.Marshal(updatedPayload)
	if err != nil {
		t.Fatalf("marshal HarnessesUpdatedPayload: %v", err)
	}
	var decUpdated protocol.HarnessesUpdatedPayload
	if err := json.Unmarshal(rawUpdated, &decUpdated); err != nil {
		t.Fatalf("unmarshal HarnessesUpdatedPayload: %v", err)
	}
	if len(decUpdated.Harnesses) != 1 ||
		decUpdated.Harnesses[0].Kind != protocol.HarnessCodex ||
		decUpdated.Harnesses[0].CatalogStatus != "stale" ||
		decUpdated.Harnesses[0].ModelsFetchedAt == nil ||
		!decUpdated.Harnesses[0].ModelsFetchedAt.Equal(fetchedAt) {
		t.Fatalf("HarnessesUpdatedPayload roundtrip mismatch: %+v", decUpdated)
	}
}

func TestAutocompleteProtocolContractsRoundTripAndSchema(t *testing.T) {
	if protocol.MethodWorktreeFiles != "worktree.files" {
		t.Fatalf("unexpected MethodWorktreeFiles: %q", protocol.MethodWorktreeFiles)
	}
	if protocol.MethodSessionCommands != "session.commands" {
		t.Fatalf("unexpected MethodSessionCommands: %q", protocol.MethodSessionCommands)
	}
	if protocol.EventCommandsUpdated != "commands.updated" {
		t.Fatalf("unexpected EventCommandsUpdated: %q", protocol.EventCommandsUpdated)
	}

	// SlashCommand omitempty & full round-trip.
	minimalCmd := protocol.SlashCommand{Name: "compact"}
	rawMinCmd, err := json.Marshal(minimalCmd)
	if err != nil {
		t.Fatalf("marshal minimal SlashCommand: %v", err)
	}
	if strings.Contains(string(rawMinCmd), "description") ||
		strings.Contains(string(rawMinCmd), "input_hint") ||
		strings.Contains(string(rawMinCmd), "source") {
		t.Fatalf("expected optional SlashCommand fields omitted, got %s", string(rawMinCmd))
	}

	fullCmd := protocol.SlashCommand{
		Name:        "review",
		Description: "Review staged changes",
		InputHint:   "[branch]",
		Source:      "agent",
	}
	rawFullCmd, err := json.Marshal(fullCmd)
	if err != nil {
		t.Fatalf("marshal full SlashCommand: %v", err)
	}
	var decCmd protocol.SlashCommand
	if err := json.Unmarshal(rawFullCmd, &decCmd); err != nil {
		t.Fatalf("unmarshal SlashCommand: %v", err)
	}
	if decCmd != fullCmd {
		t.Fatalf("SlashCommand roundtrip mismatch: got %+v, want %+v", decCmd, fullCmd)
	}

	// EventCommandsUpdated + CommandsUpdatedPayload via EventEnvelope.
	now := time.Date(2026, 12, 5, 11, 45, 0, 0, time.UTC)
	ev, err := protocol.NewEventEnvelope(42, 7, "sess_cmd", "", now, protocol.EventCommandsUpdated, protocol.CommandsUpdatedPayload{
		Commands: []protocol.SlashCommand{
			fullCmd,
			{Name: "plan", Description: "Create a step-by-step plan", Source: "skill"},
		},
	})
	if err != nil {
		t.Fatalf("NewEventEnvelope commands.updated: %v", err)
	}
	rawEv, err := json.Marshal(ev)
	if err != nil {
		t.Fatalf("marshal commands.updated envelope: %v", err)
	}
	var decEv protocol.EventEnvelope
	if err := json.Unmarshal(rawEv, &decEv); err != nil {
		t.Fatalf("unmarshal commands.updated envelope: %v", err)
	}
	if decEv.Type != protocol.EventCommandsUpdated || decEv.Seq != 42 || decEv.SessionID != "sess_cmd" {
		t.Fatalf("commands.updated envelope mismatch: %+v", decEv)
	}
	var decPayload protocol.CommandsUpdatedPayload
	if err := json.Unmarshal(decEv.Payload, &decPayload); err != nil {
		t.Fatalf("unmarshal CommandsUpdatedPayload: %v", err)
	}
	if len(decPayload.Commands) != 2 || decPayload.Commands[0] != fullCmd || decPayload.Commands[1].Source != "skill" {
		t.Fatalf("CommandsUpdatedPayload roundtrip mismatch: %+v", decPayload)
	}

	// ListWorktreeFilesParams & ListWorktreeFilesResult round-trip.
	filesParams := protocol.ListWorktreeFilesParams{
		ProjectID:  "proj_1",
		WorktreeID: "wt_abc",
		Query:      "vim/buf",
		Limit:      50,
	}
	rawFilesParams, err := json.Marshal(filesParams)
	if err != nil {
		t.Fatalf("marshal ListWorktreeFilesParams: %v", err)
	}
	var decFilesParams protocol.ListWorktreeFilesParams
	if err := json.Unmarshal(rawFilesParams, &decFilesParams); err != nil {
		t.Fatalf("unmarshal ListWorktreeFilesParams: %v", err)
	}
	if decFilesParams != filesParams {
		t.Fatalf("ListWorktreeFilesParams roundtrip mismatch: got %+v, want %+v", decFilesParams, filesParams)
	}

	filesRes := protocol.ListWorktreeFilesResult{
		WorktreeID: "wt_abc",
		Files:      []string{"internal/vim/buffer.go", "internal/vim/buffer_test.go"},
		Truncated:  true,
	}
	rawFilesRes, err := json.Marshal(filesRes)
	if err != nil {
		t.Fatalf("marshal ListWorktreeFilesResult: %v", err)
	}
	var decFilesRes protocol.ListWorktreeFilesResult
	if err := json.Unmarshal(rawFilesRes, &decFilesRes); err != nil {
		t.Fatalf("unmarshal ListWorktreeFilesResult: %v", err)
	}
	if decFilesRes.WorktreeID != "wt_abc" || !decFilesRes.Truncated || len(decFilesRes.Files) != 2 || decFilesRes.Files[0] != "internal/vim/buffer.go" {
		t.Fatalf("ListWorktreeFilesResult roundtrip mismatch: %+v", decFilesRes)
	}

	// ListSessionCommandsParams round-trip.
	cmdParams := protocol.ListSessionCommandsParams{SessionID: "sess_cmd"}
	rawCmdParams, err := json.Marshal(cmdParams)
	if err != nil {
		t.Fatalf("marshal ListSessionCommandsParams: %v", err)
	}
	var decCmdParams protocol.ListSessionCommandsParams
	if err := json.Unmarshal(rawCmdParams, &decCmdParams); err != nil {
		t.Fatalf("unmarshal ListSessionCommandsParams: %v", err)
	}
	if decCmdParams != cmdParams {
		t.Fatalf("ListSessionCommandsParams roundtrip mismatch: got %+v, want %+v", decCmdParams, cmdParams)
	}

	// Validate events.schema.json is valid JSON and includes "commands.updated".
	schemaPath := filepath.Join("..", "..", "protocol", "schema", "v1", "events.schema.json")
	schemaRaw, err := os.ReadFile(schemaPath)
	if err != nil {
		t.Fatalf("read events.schema.json: %v", err)
	}
	var schemaDoc struct {
		Properties struct {
			Type struct {
				Enum []string `json:"enum"`
			} `json:"type"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(schemaRaw, &schemaDoc); err != nil {
		t.Fatalf("parse events.schema.json: %v", err)
	}
	foundCommandsUpdated := false
	for _, item := range schemaDoc.Properties.Type.Enum {
		if item == string(protocol.EventCommandsUpdated) {
			foundCommandsUpdated = true
			break
		}
	}
	if !foundCommandsUpdated {
		t.Fatalf("events.schema.json missing %q in type.enum: %v", protocol.EventCommandsUpdated, schemaDoc.Properties.Type.Enum)
	}
}

func TestTurnStartedPayloadHarnessBackwardCompatibility(t *testing.T) {
	// 1. Empty Harness must be omitted in JSON (backward compatible with older consumers/fixtures).
	legacy := protocol.TurnStartedPayload{
		TurnID: "turn-legacy",
		Prompt: "hello",
	}
	rawLegacy, err := json.Marshal(legacy)
	if err != nil {
		t.Fatalf("marshal legacy TurnStartedPayload: %v", err)
	}
	if strings.Contains(string(rawLegacy), `"harness"`) {
		t.Fatalf("expected empty Harness to be omitted from JSON, got %s", rawLegacy)
	}

	// 2. Old JSON without "harness" unmarshals cleanly with empty Harness.
	var decodedLegacy protocol.TurnStartedPayload
	if err := json.Unmarshal([]byte(`{"turn_id":"turn-old","prompt":"old prompt"}`), &decodedLegacy); err != nil {
		t.Fatalf("unmarshal legacy JSON: %v", err)
	}
	if decodedLegacy.Harness != "" || decodedLegacy.TurnID != "turn-old" || decodedLegacy.Prompt != "old prompt" {
		t.Fatalf("unexpected legacy decode: %+v", decodedLegacy)
	}

	// 3. Populated Harness round-trips cleanly.
	withHarness := protocol.TurnStartedPayload{
		TurnID:  "turn-2",
		Prompt:  "switch check",
		Harness: protocol.HarnessAntigravity,
	}
	rawWith, err := json.Marshal(withHarness)
	if err != nil {
		t.Fatalf("marshal TurnStartedPayload with harness: %v", err)
	}
	if !strings.Contains(string(rawWith), `"harness":"`+string(protocol.HarnessAntigravity)+`"`) {
		t.Fatalf("expected harness field in JSON, got %s", rawWith)
	}
	var decodedWith protocol.TurnStartedPayload
	if err := json.Unmarshal(rawWith, &decodedWith); err != nil {
		t.Fatalf("unmarshal TurnStartedPayload with harness: %v", err)
	}
	if decodedWith.Harness != protocol.HarnessAntigravity || decodedWith.TurnID != "turn-2" {
		t.Fatalf("round-trip mismatch: %+v", decodedWith)
	}
}

func TestPushProtocolContractsAndPreferencesRoundTrip(t *testing.T) {
	if protocol.MethodPushRegister != "push.register" ||
		protocol.MethodPushUnregister != "push.unregister" ||
		protocol.MethodPushStatus != "push.status" {
		t.Fatalf("unexpected push method names: %q %q %q",
			protocol.MethodPushRegister, protocol.MethodPushUnregister, protocol.MethodPushStatus)
	}

	if !protocol.PushPlatformAPNs.Valid() || !protocol.PushPlatformFCM.Valid() || protocol.PushPlatform("web").Valid() {
		t.Fatal("unexpected PushPlatform.Valid() results")
	}
	if !protocol.PushEnvProduction.Valid() || !protocol.PushEnvSandbox.Valid() || protocol.PushEnvironment("staging").Valid() {
		t.Fatal("unexpected PushEnvironment.Valid() results")
	}
	for _, kind := range []protocol.PushEventKind{
		protocol.PushEventApproval,
		protocol.PushEventInput,
		protocol.PushEventDone,
		protocol.PushEventError,
		protocol.PushEventPeerAlert,
	} {
		if !kind.Valid() {
			t.Fatalf("expected PushEventKind %q to be valid", kind)
		}
		if !protocol.DefaultPushPreferences().AllowsEvent(kind) {
			t.Fatalf("expected DefaultPushPreferences to allow %q", kind)
		}
	}
	if protocol.PushEventKind("unknown").Valid() {
		t.Fatal("expected unknown PushEventKind to be invalid")
	}

	disabled := protocol.DefaultPushPreferences()
	disabled.Enabled = false
	if disabled.AllowsEvent(protocol.PushEventApproval) {
		t.Fatal("expected Enabled=false to suppress all push events")
	}

	now := time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)
	prefs := protocol.DefaultPushPreferences()
	prefs.OnDone = false
	reg := protocol.RegisterPushDeviceParams{
		DeviceID:               "dev-ios-1",
		Platform:               protocol.PushPlatformAPNs,
		Token:                  "apns-alert-secret",
		LiveActivityToken:      "apns-la-secret",
		LiveActivityStartToken: "apns-la-start-secret",
		Environment:            protocol.PushEnvSandbox,
		Topic:                  "dev.skein.mobile",
		Locale:                 "zh-CN",
		Prefs:                  &prefs,
	}
	rawReg, err := json.Marshal(reg)
	if err != nil {
		t.Fatalf("marshal RegisterPushDeviceParams: %v", err)
	}
	var decReg protocol.RegisterPushDeviceParams
	if err := json.Unmarshal(rawReg, &decReg); err != nil {
		t.Fatalf("unmarshal RegisterPushDeviceParams: %v", err)
	}
	if decReg.DeviceID != reg.DeviceID || decReg.Platform != protocol.PushPlatformAPNs ||
		decReg.LiveActivityStartToken != reg.LiveActivityStartToken || decReg.Prefs == nil || decReg.Prefs.OnDone {
		t.Fatalf("RegisterPushDeviceParams roundtrip mismatch: %+v", decReg)
	}

	status := protocol.PushStatusResult{
		RelayConnected:    true,
		PushSupported:     true,
		RegisteredDevices: 1,
		Devices: []protocol.PushDeviceRecord{{
			DeviceID:                  "dev-ios-1",
			PairedClientID:            "pc_1234",
			Platform:                  protocol.PushPlatformAPNs,
			Environment:               protocol.PushEnvSandbox,
			Topic:                     "dev.skein.mobile",
			Locale:                    "zh-CN",
			Prefs:                     prefs,
			HasAlertToken:             true,
			HasLiveActivityToken:      true,
			HasLiveActivityStartToken: true,
			UpdatedAt:                 now,
			LastPushAt:                &now,
		}},
	}
	rawStatus, err := json.Marshal(status)
	if err != nil {
		t.Fatalf("marshal PushStatusResult: %v", err)
	}
	if strings.Contains(string(rawStatus), "apns-alert-secret") || strings.Contains(string(rawStatus), `"token"`) {
		t.Fatalf("PushStatusResult must never serialize raw tokens: %s", string(rawStatus))
	}
	var decStatus protocol.PushStatusResult
	if err := json.Unmarshal(rawStatus, &decStatus); err != nil {
		t.Fatalf("unmarshal PushStatusResult: %v", err)
	}
	if !decStatus.RelayConnected || !decStatus.PushSupported || decStatus.RegisteredDevices != 1 ||
		len(decStatus.Devices) != 1 || !decStatus.Devices[0].HasLiveActivityStartToken ||
		decStatus.Devices[0].LastPushAt == nil || !decStatus.Devices[0].LastPushAt.Equal(now) {
		t.Fatalf("PushStatusResult roundtrip mismatch: %+v", decStatus)
	}
}
