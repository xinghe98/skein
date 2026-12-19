package mobile_test

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/internal/transport/almarelay/relaytest"
	"github.com/xinghe98/skein/pkg/mobile"
	"github.com/xinghe98/skein/pkg/protocol"
)

type phaseRecord struct {
	HostID      string
	Mode        string
	Phase       string
	Connected   bool
	ErrCode     string
	ErrArgsJSON string
}

type syncProgressRecord struct {
	HostID    string
	LocalSeq  int64
	TargetSeq int64
}

type captureListener struct {
	mu           sync.Mutex
	lastHost     string
	lastMode     string
	lastConn     bool
	lastErrCode  string
	events       []string
	phases       []phaseRecord
	tokens       map[string]string
	syncProgress []syncProgressRecord
}

func (l *captureListener) OnEventJSON(_ string, _ int64, eventJSON string) {
	l.mu.Lock()
	l.events = append(l.events, eventJSON)
	l.mu.Unlock()
}

func (l *captureListener) OnConnectionState(hostID, mode string, connected bool, errCode string) {
	l.mu.Lock()
	l.lastHost = hostID
	l.lastMode = mode
	l.lastConn = connected
	l.lastErrCode = errCode
	l.mu.Unlock()
}

func (l *captureListener) OnConnectionPhase(hostID, mode, phase string, connected bool, errCode, errArgsJSON string) {
	l.mu.Lock()
	l.phases = append(l.phases, phaseRecord{
		HostID:      hostID,
		Mode:        mode,
		Phase:       phase,
		Connected:   connected,
		ErrCode:     errCode,
		ErrArgsJSON: errArgsJSON,
	})
	l.mu.Unlock()
}

func (l *captureListener) OnTokenIssued(hostID, accessToken string) {
	l.mu.Lock()
	if l.tokens == nil {
		l.tokens = make(map[string]string)
	}
	l.tokens[hostID] = accessToken
	l.mu.Unlock()
}

func (l *captureListener) OnSyncProgress(hostID string, localSeq, targetSeq int64) {
	l.mu.Lock()
	l.syncProgress = append(l.syncProgress, syncProgressRecord{
		HostID:    hostID,
		LocalSeq:  localSeq,
		TargetSeq: targetSeq,
	})
	l.mu.Unlock()
}

func newMockRelayServer(t *testing.T) (*relaytest.Server, transport.RelayIdentity) {
	t.Helper()
	relaySrv := relaytest.New(relaytest.Options{})
	t.Cleanup(relaySrv.Close)
	relayID, err := transport.GenerateX25519Identity()
	if err != nil {
		t.Fatalf("GenerateX25519Identity: %v", err)
	}
	return relaySrv, relayID
}

func startMockRelayHost(
	t *testing.T,
	relaySrv *relaytest.Server,
	relayID transport.RelayIdentity,
	serveHostStream func(context.Context, transport.Stream),
) context.Context {
	t.Helper()
	hostCtx, cancelHost := context.WithCancel(context.Background())
	done := make(chan struct{})
	t.Cleanup(func() {
		cancelHost()
		<-done
	})
	go func() {
		defer close(done)
		_ = transport.NewRelayHostListener(relaySrv.URL(), relayID, serveHostStream).Serve(hostCtx)
	}()
	if !relaySrv.WaitForAgent(3 * time.Second) {
		t.Fatal("timed out waiting for mock alma-relay host registration")
	}
	return hostCtx
}

func TestMobileStrictlyForbidsVimAndPlugin(t *testing.T) {
	cmd := exec.Command("go", "list", "-deps", "github.com/xinghe98/skein/pkg/mobile")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list -deps failed: %v\n%s", err, string(out))
	}
	forbiddenPrefixes := []string{
		"github.com/xinghe98/skein/internal/vim",
		"github.com/xinghe98/skein/internal/plugin",
		"github.com/xinghe98/skein/plugins",
		"github.com/egoist/mygo",
	}
	for _, rawLine := range strings.Split(string(out), "\n") {
		dep := strings.TrimSpace(rawLine)
		if dep == "" {
			continue
		}
		for _, forbidden := range forbiddenPrefixes {
			if dep == forbidden || strings.HasPrefix(dep, forbidden+"/") {
				t.Fatalf("architecture violation: pkg/mobile must never depend on %s, found %q", forbidden, dep)
			}
		}
	}
}

func TestMobileBridgePairingAndZeroMyGoDependency(t *testing.T) {
	// 1. Verify pkg/mobile never pulls in desktop UI (mygo).
	cmd := exec.Command("go", "list", "-deps", "github.com/xinghe98/skein/pkg/mobile")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list -deps failed: %v\n%s", err, string(out))
	}
	for _, pkg := range strings.Split(string(out), "\n") {
		if strings.Contains(strings.TrimSpace(pkg), "github.com/egoist/mygo") {
			t.Fatalf("pkg/mobile must not depend on mygo, found %q", pkg)
		}
	}

	// 2. Verify QR PairingBundle registration with WSS + Relay fallback metadata.
	raw, err := os.ReadFile(filepath.Join("..", "..", "protocol", "fixtures", "pairing_bundle.json"))
	if err != nil {
		t.Fatalf("read pairing_bundle fixture: %v", err)
	}

	listener := &captureListener{}
	bridge := mobile.NewBridge(listener)
	defer bridge.Close()

	hostJSON, err := bridge.RegisterPairingJSON(string(raw))
	if err != nil {
		t.Fatalf("RegisterPairingJSON: %v", err)
	}

	var host protocol.HostInfo
	if err := json.Unmarshal([]byte(hostJSON), &host); err != nil {
		t.Fatalf("unmarshal HostInfo: %v", err)
	}
	if host.Mode != protocol.TransportWSS || host.RelayRouteID == "" {
		t.Fatalf("expected WSS primary + RelayRouteID populated, got %+v", host)
	}
	if got := bridge.PendingOneTimeCode(host.ID); got != "SKN-9482-7310" {
		t.Fatalf("PendingOneTimeCode(%q) = %q, want %q", host.ID, got, "SKN-9482-7310")
	}
	if exp := bridge.PendingPairingExpiresAtUnixMs(host.ID); exp <= 0 {
		t.Fatalf("expected positive PendingPairingExpiresAtUnixMs, got %d", exp)
	}
	listener.mu.Lock()
	gotHost, gotMode := listener.lastHost, listener.lastMode
	listener.mu.Unlock()
	if gotHost != host.ID || gotMode != string(protocol.TransportWSS) {
		t.Fatalf("unexpected listener callback state: host=%q mode=%q", gotHost, gotMode)
	}
}

func TestMobileBridgeGomobileSignatureAudit(t *testing.T) {
	fset := token.NewFileSet()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}

	var files []*ast.File
	exportedStructs := map[string]bool{}
	exportedIfaces := map[string]bool{}

	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, parseErr := parser.ParseFile(fset, name, nil, 0)
		if parseErr != nil {
			t.Fatalf("ParseFile %s: %v", name, parseErr)
		}
		files = append(files, f)
		for _, decl := range f.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.TYPE {
				continue
			}
			for _, spec := range gd.Specs {
				ts := spec.(*ast.TypeSpec)
				if !ts.Name.IsExported() {
					continue
				}
				switch st := ts.Type.(type) {
				case *ast.StructType:
					exportedStructs[ts.Name.Name] = true
					if st.Fields != nil {
						for _, field := range st.Fields.List {
							for _, fn := range field.Names {
								if fn.IsExported() {
									t.Fatalf("gomobile audit: exported field %s.%s not allowed; use methods", ts.Name.Name, fn.Name)
								}
							}
						}
					}
				case *ast.InterfaceType:
					exportedIfaces[ts.Name.Name] = true
				default:
					t.Fatalf("gomobile audit: unsupported exported type %s (%T)", ts.Name.Name, ts.Type)
				}
			}
		}
	}

	isGomobileType := func(expr ast.Expr) bool {
		switch v := expr.(type) {
		case *ast.Ident:
			switch v.Name {
			case "string", "int", "int64", "float64", "bool", "error":
				return true
			default:
				return exportedIfaces[v.Name]
			}
		case *ast.ArrayType:
			if v.Len != nil {
				return false
			}
			elt, ok := v.Elt.(*ast.Ident)
			return ok && elt.Name == "byte"
		case *ast.StarExpr:
			id, ok := v.X.(*ast.Ident)
			return ok && exportedStructs[id.Name]
		default:
			return false
		}
	}

	checkFuncType := func(label string, ft *ast.FuncType) {
		if ft.TypeParams != nil && len(ft.TypeParams.List) > 0 {
			t.Fatalf("gomobile audit: generics not allowed on %s", label)
		}
		if ft.Params != nil {
			for _, p := range ft.Params.List {
				if !isGomobileType(p.Type) {
					t.Fatalf("gomobile audit: non-gomobile parameter type %T on %s", p.Type, label)
				}
			}
		}
		if ft.Results != nil {
			if len(ft.Results.List) > 2 {
				t.Fatalf("gomobile audit: >2 return values on %s", label)
			}
			for _, r := range ft.Results.List {
				if !isGomobileType(r.Type) {
					t.Fatalf("gomobile audit: non-gomobile return type %T on %s", r.Type, label)
				}
			}
		}
	}

	for _, f := range files {
		for _, decl := range f.Decls {
			switch d := decl.(type) {
			case *ast.GenDecl:
				if d.Tok != token.TYPE {
					continue
				}
				for _, spec := range d.Specs {
					ts := spec.(*ast.TypeSpec)
					if !ts.Name.IsExported() {
						continue
					}
					if iface, ok := ts.Type.(*ast.InterfaceType); ok && iface.Methods != nil {
						for _, m := range iface.Methods.List {
							ft, ok := m.Type.(*ast.FuncType)
							if !ok {
								t.Fatalf("gomobile audit: embedded interface in %s", ts.Name.Name)
							}
							checkFuncType(ts.Name.Name+"."+m.Names[0].Name, ft)
						}
					}
				}
			case *ast.FuncDecl:
				if !d.Name.IsExported() {
					continue
				}
				if d.Recv != nil && len(d.Recv.List) > 0 {
					star, ok := d.Recv.List[0].Type.(*ast.StarExpr)
					if !ok {
						continue
					}
					recvID, ok := star.X.(*ast.Ident)
					if !ok || !recvID.IsExported() {
						continue
					}
					checkFuncType(recvID.Name+"."+d.Name.Name, d.Type)
				} else {
					checkFuncType(d.Name.Name, d.Type)
				}
			}
		}
	}
}

func TestMobileBridgeRelayFallbackRPCAndSecurityGate(t *testing.T) {
	// 1. Set up real E2EE blind-forwarding relay + PairingManager + mock JSON-RPC host.
	relaySrv, relayID := newMockRelayServer(t)
	relayURL := relaySrv.URL()
	_, pinnedCertFP, err := transport.EnsureTLSIdentity(t.TempDir())
	if err != nil {
		t.Fatalf("EnsureTLSIdentity: %v", err)
	}

	closedLn, _ := net.Listen("tcp", "127.0.0.1:0")
	unreachableWSS := fmt.Sprintf("wss://%s/ws", closedLn.Addr().String())
	_ = closedLn.Close()

	pm := transport.NewPairingManager(transport.PairingConfig{
		HostID:                "host-mobile-box",
		HostName:              "mobile-box",
		WSSURL:                unreachableWSS,
		CertFingerprintSHA256: pinnedCertFP,
		Relay: &protocol.RelayEndpoint{
			RelayURL:            relayURL,
			RouteID:             relayID.RouteID,
			HostPublicKeyX25519: relayID.PublicKeyX25519,
		},
		DaemonVersion: "0.1.0",
	}, nil)

	var approvedID atomic.Value
	seedEv, _ := protocol.NewEventEnvelope(1, 1, "sess-m1", "", time.Now().UTC(), protocol.EventSessionCreated, protocol.Session{
		ID:        "sess-m1",
		ProjectID: "proj-m1",
		HostID:    "host-mobile-box",
		Title:     "Mobile Companion Session",
		Harness:   protocol.HarnessAntigravity,
		Status:    protocol.SessionIdle,
	})

	serveHostStream := func(ctx context.Context, stream transport.Stream) {
		for {
			raw, err := stream.ReadFrame(ctx)
			if err != nil {
				return
			}
			var req protocol.Request
			if err := json.Unmarshal(raw, &req); err != nil || req.ID == nil {
				continue
			}
			var resp *protocol.Response
			switch req.Method {
			case protocol.MethodAuthPair:
				var p protocol.PairExchangeRequest
				_ = json.Unmarshal(req.Params, &p)
				res, pErr := pm.Exchange(ctx, p)
				if pErr != nil {
					var rpcErr *protocol.RPCError
					errors.As(pErr, &rpcErr)
					resp = protocol.NewErrorResponse(*req.ID, rpcErr)
				} else {
					resp, _ = protocol.NewResponse(*req.ID, res)
				}
			case protocol.MethodAuthHandshake:
				resp, _ = protocol.NewResponse(*req.ID, protocol.AuthHandshakeResponse{
					HostID:        "host-mobile-box",
					HostName:      "mobile-box",
					DaemonVersion: "0.1.0",
					SchemaVersion: protocol.SchemaVersion,
					CurrentSeq:    1,
					ZeroTelemetry: true,
				})
			case protocol.MethodEventsReplay:
				resp, _ = protocol.NewResponse(*req.ID, protocol.ReplayEventsResult{
					Events:     []protocol.EventEnvelope{*seedEv},
					CurrentSeq: 1,
					HasMore:    false,
				})
			case protocol.MethodEventsSubscribe:
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})
			case protocol.MethodSessionList:
				resp, _ = protocol.NewResponse(*req.ID, []protocol.Session{{
					ID:        "sess-m1",
					ProjectID: "proj-m1",
					Title:     "Mobile Companion Session",
					Status:    protocol.SessionIdle,
				}})
			case protocol.MethodSessionDigest:
				resp, _ = protocol.NewResponse(*req.ID, protocol.SessionDigest{
					SessionID: "sess-m1",
					LastSeq:   1,
					Title:     "Mobile Companion Session",
					Summary:   "All tests green",
					Status:    protocol.SessionIdle,
				})
			case protocol.MethodTurnStart, protocol.MethodTurnSteer, protocol.MethodTurnCancel:
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})
			case protocol.MethodApprovalRespond:
				var p protocol.RespondApprovalParams
				_ = json.Unmarshal(req.Params, &p)
				approvedID.Store(p.ApprovalID)
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})
			default:
				resp = protocol.NewErrorResponse(*req.ID, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, req.Method, nil))
			}
			out, _ := json.Marshal(resp)
			_ = stream.WriteFrame(ctx, out)
		}
	}

	startMockRelayHost(t, relaySrv, relayID, serveHostStream)

	bundle, err := pm.CreateBundle(context.Background())
	if err != nil {
		t.Fatalf("CreateBundle: %v", err)
	}
	bundleBytes, _ := json.Marshal(bundle)

	listener := &captureListener{}
	bridge := mobile.NewBridge(listener)
	bridge.SetPhaseListener(listener)
	bridge.SetTokenListener(listener)
	bridge.SetSyncProgressListener(listener)
	defer bridge.Close()

	hostJSON, err := bridge.RegisterPairingJSON(string(bundleBytes))
	if err != nil {
		t.Fatalf("RegisterPairingJSON: %v", err)
	}
	var host protocol.HostInfo
	_ = json.Unmarshal([]byte(hostJSON), &host)

	if err := bridge.ConnectHost(host.ID); err != nil {
		t.Fatalf("ConnectHost via Relay fallback: %v", err)
	}

	if bridge.IsSyncing(host.ID) {
		t.Fatalf("expected IsSyncing=false once connected")
	}
	listener.mu.Lock()
	issuedTok := listener.tokens[host.ID]
	syncCount := len(listener.syncProgress)
	listener.mu.Unlock()
	if issuedTok == "" {
		t.Fatalf("expected TokenListener.OnTokenIssued callback with persisted token")
	}
	if syncCount == 0 {
		t.Fatalf("expected SyncProgressListener.OnSyncProgress callback")
	}

	if got := bridge.PendingOneTimeCode(host.ID); got != "" {
		t.Fatalf("expected PendingOneTimeCode cleared after ConnectHost, got %q", got)
	}

	sessionsJSON, err := bridge.ListSessionsJSON(host.ID, "proj-m1")
	if err != nil || !strings.Contains(sessionsJSON, "sess-m1") {
		t.Fatalf("ListSessionsJSON: %v, %s", err, sessionsJSON)
	}
	digestJSON, err := bridge.GetSessionDigestJSON(host.ID, "sess-m1")
	if err != nil || !strings.Contains(digestJSON, "All tests green") {
		t.Fatalf("GetSessionDigestJSON: %v, %s", err, digestJSON)
	}
	generatedMsgID, err := bridge.StartTurnWithID(host.ID, "sess-m1", "Run mobile check", "")
	if err != nil || generatedMsgID == "" {
		t.Fatalf("StartTurnWithID: id=%q err=%v", generatedMsgID, err)
	}
	if snapJSON, err := bridge.SnapshotJSON(); err != nil || !strings.Contains(snapJSON, "sess-m1") {
		t.Fatalf("SnapshotJSON: %v, %s", err, snapJSON)
	}
	if apprJSON, err := bridge.AllApprovalsJSON(); err != nil || !strings.HasPrefix(strings.TrimSpace(apprJSON), "[") {
		t.Fatalf("AllApprovalsJSON: %v, %s", err, apprJSON)
	}
	if steerMsgID, err := bridge.SteerTurnWithID(host.ID, "sess-m1", "turn-1", "Keep concise", ""); err != nil || steerMsgID == "" {
		t.Fatalf("SteerTurnWithID: id=%q err=%v", steerMsgID, err)
	}
	if err := bridge.CancelTurn(host.ID, "sess-m1", "turn-1"); err != nil {
		t.Fatalf("CancelTurn: %v", err)
	}
	if err := bridge.RespondApproval(host.ID, "sess-m1", "appr-99", string(protocol.DecisionApproveOnce), "approved on phone"); err != nil {
		t.Fatalf("RespondApproval: %v", err)
	}
	if approvedID.Load() != "appr-99" {
		t.Fatalf("expected appr-99 approved, got %v", approvedID.Load())
	}

	stateJSON, err := bridge.HostStateJSON(host.ID)
	if err != nil || !strings.Contains(stateJSON, `"phase":"live"`) {
		t.Fatalf("HostStateJSON: %v, %s", err, stateJSON)
	}
	if err := bridge.DisconnectHost(host.ID); err != nil {
		t.Fatalf("DisconnectHost: %v", err)
	}

	// Verify RetryOptimistic & DismissOptimistic work cleanly while disconnected.
	offID, offErr := bridge.StartTurnWithID(host.ID, "sess-m1", "Queued offline", "cmsg-mobile-off")
	if offErr == nil || offID != "cmsg-mobile-off" {
		t.Fatalf("expected offline StartTurnWithID error + cmsg-mobile-off, got id=%q err=%v", offID, offErr)
	}
	if err := bridge.RetryOptimistic("cmsg-mobile-off"); err == nil {
		t.Fatalf("expected RetryOptimistic error while disconnected")
	}
	if !bridge.DismissOptimistic("cmsg-mobile-off") {
		t.Fatalf("expected DismissOptimistic to return true for cmsg-mobile-off")
	}

	listener.mu.Lock()
	phases := append([]phaseRecord(nil), listener.phases...)
	evCount := len(listener.events)
	listener.mu.Unlock()

	if evCount == 0 {
		t.Fatalf("expected replayed event delivered to EventListener.OnEventJSON")
	}

	seen := map[string]bool{}
	for _, rec := range phases {
		seen[rec.Phase] = true
	}
	for _, want := range []string{"connecting_wss", "fallback_relay", "syncing_seq", "live", "disconnected"} {
		if !seen[want] {
			t.Fatalf("expected phase %q in PhaseEventListener callbacks, got %+v", want, phases)
		}
	}

	// 2. Security gate verification through pkg/mobile.PhaseEventListener:
	// WSS certificate fingerprint mismatch MUST NOT fall back to Relay and MUST surface
	// structured {"host","expected","actual"} in errArgsJSON!
	actualCert, actualFP, _ := transport.EnsureTLSIdentity(t.TempDir())
	_, wrongExpectedFP, _ := transport.EnsureTLSIdentity(t.TempDir())

	mitmSrv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	mitmSrv.TLS = &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{actualCert},
	}
	mitmSrv.StartTLS()
	t.Cleanup(mitmSrv.Close)
	mitmWSS := "wss://" + strings.TrimPrefix(mitmSrv.URL, "https://") + "/ws"

	mitmHost := protocol.HostInfo{
		ID:                    "host-mitm-mobile",
		Name:                  "mitm-mobile",
		Mode:                  protocol.TransportWSS,
		Address:               mitmWSS,
		CertFingerprintSHA256: wrongExpectedFP,
		RelayURL:              relayURL,
		RelayRouteID:          relayID.RouteID,
		HostPublicKeyX25519:   relayID.PublicKeyX25519,
	}
	mitmHostBytes, _ := json.Marshal(mitmHost)
	if err := bridge.AddLocalOrSSHHostJSON(string(mitmHostBytes), "tok"); err != nil {
		t.Fatalf("AddLocalOrSSHHostJSON: %v", err)
	}

	if err := bridge.ConnectHost("host-mitm-mobile"); err == nil {
		t.Fatalf("expected WSS cert mismatch error on mobile bridge")
	}

	listener.mu.Lock()
	allPhases := append([]phaseRecord(nil), listener.phases...)
	listener.mu.Unlock()

	var mitmFailure *phaseRecord
	for i := range allPhases {
		p := allPhases[i]
		if p.HostID == "host-mitm-mobile" {
			if p.Phase == "fallback_relay" {
				t.Fatalf("CRITICAL: mobile bridge fell back to relay on WSS cert mismatch!")
			}
			if p.Phase == "disconnected" && p.ErrCode == string(protocol.ErrCertFingerprintMismatch) {
				cp := p
				mitmFailure = &cp
			}
		}
	}
	if mitmFailure == nil {
		t.Fatalf("expected disconnected phase with ERR_CERT_FINGERPRINT_MISMATCH, got %+v", allPhases)
	}
	var errArgs map[string]string
	if err := json.Unmarshal([]byte(mitmFailure.ErrArgsJSON), &errArgs); err != nil {
		t.Fatalf("unmarshal errArgsJSON %q: %v", mitmFailure.ErrArgsJSON, err)
	}
	if errArgs["expected"] != wrongExpectedFP || errArgs["actual"] != actualFP || errArgs["host"] == "" {
		t.Fatalf("expected structured {host, expected, actual} in errArgsJSON, got %+v", errArgs)
	}
}

func TestMobileBridgeParsePairingPreviewJSON(t *testing.T) {
	bridge := mobile.NewBridge(&captureListener{})
	defer bridge.Close()

	// 1. Valid dual-channel PairingBundle JSON (unexpired) does NOT mutate Pool.
	futureExp := time.Now().UTC().Add(10 * time.Minute).Truncate(time.Millisecond)
	validBundle := protocol.PairingBundle{
		SchemaVersion:         protocol.SchemaVersion,
		HostName:              "lab-gpu-01",
		WSSURL:                "wss://100.84.12.9:49280/ws",
		CertFingerprintSHA256: "sha256:8f434346648f6b96df89dda901c5176b10a6d83961dd3c1ac88b59b2dc327aa4",
		Relay: &protocol.RelayEndpoint{
			RelayURL:            "https://relay.example.net",
			RouteID:             "rt_9f82b1c4d5e6a708192a3b4c",
			HostPublicKeyX25519: "MC4CAQAwBQYDK2VuBCIEIJ8v4s1n7qZ0x2k9m3p5r7t9v1x3z5a7",
		},
		OneTimeCode: "SKN-9482-7310",
		ExpiresAt:   futureExp,
	}
	validRaw, err := json.Marshal(validBundle)
	if err != nil {
		t.Fatalf("marshal validBundle: %v", err)
	}
	previewJSON, err := bridge.ParsePairingPreviewJSON(string(validRaw))
	if err != nil {
		t.Fatalf("ParsePairingPreviewJSON(valid): %v", err)
	}

	var preview map[string]any
	if err := json.Unmarshal([]byte(previewJSON), &preview); err != nil {
		t.Fatalf("unmarshal previewJSON: %v", err)
	}
	if preview["host_name"] != "lab-gpu-01" ||
		preview["wss_url"] != "wss://100.84.12.9:49280/ws" ||
		preview["cert_fingerprint_sha256"] != validBundle.CertFingerprintSHA256 ||
		preview["has_direct_wss"] != true ||
		preview["has_relay_fallback"] != true ||
		preview["relay_url"] != "https://relay.example.net" ||
		preview["relay_route_id"] != "rt_9f82b1c4d5e6a708192a3b4c" ||
		preview["one_time_code"] != "SKN-9482-7310" ||
		preview["expired"] != false {
		t.Fatalf("unexpected pairing preview payload: %+v", preview)
	}
	if gotExp, ok := preview["expires_at_unix_ms"].(float64); !ok || int64(gotExp) != futureExp.UnixMilli() {
		t.Fatalf("expires_at_unix_ms = %v, want %d", preview["expires_at_unix_ms"], futureExp.UnixMilli())
	}

	hostsJSON, err := bridge.ListHostsJSON()
	if err != nil || hostsJSON != "[]" {
		t.Fatalf("ParsePairingPreviewJSON must not mutate Pool, got hosts=%q err=%v", hostsJSON, err)
	}

	// 2. Expired bundle sets expired == true.
	pastExp := time.Now().UTC().Add(-5 * time.Minute).Truncate(time.Millisecond)
	expiredBundle := validBundle
	expiredBundle.ExpiresAt = pastExp
	expiredRaw, _ := json.Marshal(expiredBundle)
	expiredPreviewJSON, err := bridge.ParsePairingPreviewJSON(string(expiredRaw))
	if err != nil {
		t.Fatalf("ParsePairingPreviewJSON(expired): %v", err)
	}
	var expiredPreview struct {
		Expired         bool  `json:"expired"`
		ExpiresAtUnixMs int64 `json:"expires_at_unix_ms"`
	}
	if err := json.Unmarshal([]byte(expiredPreviewJSON), &expiredPreview); err != nil {
		t.Fatalf("unmarshal expiredPreview: %v", err)
	}
	if !expiredPreview.Expired || expiredPreview.ExpiresAtUnixMs != pastExp.UnixMilli() {
		t.Fatalf("expected expired=true and expires_at_unix_ms=%d, got %+v", pastExp.UnixMilli(), expiredPreview)
	}

	// 3. Bare short code SKN-1234-5678 returns ErrInvalidParams + short_code_only=true.
	for _, codeInput := range []string{"SKN-1234-5678", "  skn-1234-5678  "} {
		out, err := bridge.ParsePairingPreviewJSON(codeInput)
		if out != "" {
			t.Fatalf("expected empty preview on short code %q, got %q", codeInput, out)
		}
		var rpcErr *protocol.RPCError
		if !errors.As(err, &rpcErr) || rpcErr == nil {
			t.Fatalf("expected *protocol.RPCError for %q, got %T (%v)", codeInput, err, err)
		}
		if rpcErr.Code != protocol.CodeInvalidParams || rpcErr.ErrorCode != protocol.ErrInvalidParams {
			t.Fatalf("unexpected RPCError code/error_code for %q: %+v", codeInput, rpcErr)
		}
		if shortOnly, _ := rpcErr.Args["short_code_only"].(bool); !shortOnly {
			t.Fatalf("expected Args[short_code_only]=true for %q, got %+v", codeInput, rpcErr.Args)
		}
	}

	// 4. Unsupported schema_version is rejected.
	badSchema := validBundle
	badSchema.SchemaVersion = "v99"
	badSchemaRaw, _ := json.Marshal(badSchema)
	if out, err := bridge.ParsePairingPreviewJSON(string(badSchemaRaw)); err == nil || out != "" {
		t.Fatalf("expected error for bad schema_version, got out=%q err=%v", out, err)
	}

	// 5. Missing endpoints (neither wss_url nor relay) is rejected.
	missingEndpoints := protocol.PairingBundle{
		SchemaVersion: protocol.SchemaVersion,
		HostName:      "lonely-host",
		OneTimeCode:   "SKN-1111-2222",
	}
	missingRaw, _ := json.Marshal(missingEndpoints)
	if out, err := bridge.ParsePairingPreviewJSON(string(missingRaw)); err == nil || out != "" {
		t.Fatalf("expected error for missing endpoints, got out=%q err=%v", out, err)
	}

	// 6. Empty relay object without wss_url is also rejected as missing endpoints.
	emptyRelayRaw := `{"schema_version":"v1","host_name":"lonely-host","relay":{}}`
	if out, err := bridge.ParsePairingPreviewJSON(emptyRelayRaw); err == nil || out != "" {
		t.Fatalf("expected error for empty relay endpoint, got out=%q err=%v", out, err)
	}

	// 7. Missing host_name is rejected.
	missingHostRaw := `{"schema_version":"v1","host_name":"   ","wss_url":"wss://127.0.0.1:49280/ws"}`
	if out, err := bridge.ParsePairingPreviewJSON(missingHostRaw); err == nil || out != "" {
		t.Fatalf("expected error for missing host_name, got out=%q err=%v", out, err)
	}

	// 8. Single-channel WSS-only with zero expires_at sets has_direct_wss=true, has_relay_fallback=false, expires_at_unix_ms=0, expired=false.
	wssOnlyRaw := `{"schema_version":"v1","host_name":"wss-only","wss_url":"wss://100.84.12.9:49280/ws","one_time_code":"SKN-0001-0002"}`
	wssOnlyOut, err := bridge.ParsePairingPreviewJSON(wssOnlyRaw)
	if err != nil {
		t.Fatalf("ParsePairingPreviewJSON(wss-only): %v", err)
	}
	var wssOnlyPreview map[string]any
	if err := json.Unmarshal([]byte(wssOnlyOut), &wssOnlyPreview); err != nil {
		t.Fatalf("unmarshal wssOnlyOut: %v", err)
	}
	if wssOnlyPreview["has_direct_wss"] != true ||
		wssOnlyPreview["has_relay_fallback"] != false ||
		wssOnlyPreview["expired"] != false ||
		wssOnlyPreview["expires_at_unix_ms"] != float64(0) {
		t.Fatalf("unexpected wss-only preview: %+v", wssOnlyPreview)
	}

	// 9. Single-channel Relay-only sets has_direct_wss=false and has_relay_fallback=true.
	relayOnlyRaw := `{"schema_version":"v1","host_name":"relay-only","relay":{"relay_url":"https://relay.example.net","route_id":"rt_only"}}`
	relayOnlyOut, err := bridge.ParsePairingPreviewJSON(relayOnlyRaw)
	if err != nil {
		t.Fatalf("ParsePairingPreviewJSON(relay-only): %v", err)
	}
	var relayOnlyPreview map[string]any
	if err := json.Unmarshal([]byte(relayOnlyOut), &relayOnlyPreview); err != nil {
		t.Fatalf("unmarshal relayOnlyOut: %v", err)
	}
	if relayOnlyPreview["has_direct_wss"] != false ||
		relayOnlyPreview["has_relay_fallback"] != true ||
		relayOnlyPreview["relay_url"] != "https://relay.example.net" ||
		relayOnlyPreview["relay_route_id"] != "rt_only" {
		t.Fatalf("unexpected relay-only preview: %+v", relayOnlyPreview)
	}

	// 10. Relay-only with only route_id or only relay_url must be rejected by both preview and register.
	for _, partialRelayRaw := range []string{
		`{"schema_version":"v1","host_name":"partial-route","relay":{"route_id":"rt_only"}}`,
		`{"schema_version":"v1","host_name":"partial-url","relay":{"relay_url":"https://relay.example.net"}}`,
	} {
		out, err := bridge.ParsePairingPreviewJSON(partialRelayRaw)
		if out != "" {
			t.Fatalf("expected empty preview for partial relay %s, got %q", partialRelayRaw, out)
		}
		var rpcErr *protocol.RPCError
		if !errors.As(err, &rpcErr) || rpcErr == nil || rpcErr.ErrorCode != protocol.ErrInvalidParams {
			t.Fatalf("expected ErrInvalidParams for partial relay %s, got err=%v", partialRelayRaw, err)
		}
		if hostOut, rErr := bridge.RegisterPairingJSON(partialRelayRaw); rErr == nil || hostOut != "" {
			t.Fatalf("expected RegisterPairingJSON error for partial relay %s, got out=%q err=%v", partialRelayRaw, hostOut, rErr)
		}
	}

	// 11. WSS + partial relay (missing relay_url or route_id) allows WSS preview with has_relay_fallback=false.
	for _, wssPartialRelayRaw := range []string{
		`{"schema_version":"v1","host_name":"wss-partial-route","wss_url":"wss://100.84.12.9:49280/ws","relay":{"route_id":"rt_only"}}`,
		`{"schema_version":"v1","host_name":"wss-partial-url","wss_url":"wss://100.84.12.9:49280/ws","relay":{"relay_url":"https://relay.example.net"}}`,
	} {
		out, err := bridge.ParsePairingPreviewJSON(wssPartialRelayRaw)
		if err != nil {
			t.Fatalf("ParsePairingPreviewJSON(wss + partial relay %s): %v", wssPartialRelayRaw, err)
		}
		var preview map[string]any
		if err := json.Unmarshal([]byte(out), &preview); err != nil {
			t.Fatalf("unmarshal wss+partial relay preview: %v", err)
		}
		if preview["has_direct_wss"] != true || preview["has_relay_fallback"] != false {
			t.Fatalf("expected has_direct_wss=true, has_relay_fallback=false for %s, got %+v", wssPartialRelayRaw, preview)
		}
	}
}

func TestMobileBridgeRemoveHostAndProjectsApprovalsJSON(t *testing.T) {
	relaySrv, relayID := newMockRelayServer(t)
	relayURL := relaySrv.URL()

	var emptyMode atomic.Bool
	serveHostStream := func(ctx context.Context, stream transport.Stream) {
		for {
			raw, err := stream.ReadFrame(ctx)
			if err != nil {
				return
			}
			var req protocol.Request
			if err := json.Unmarshal(raw, &req); err != nil || req.ID == nil {
				continue
			}
			var resp *protocol.Response
			switch req.Method {
			case protocol.MethodAuthHandshake:
				resp, _ = protocol.NewResponse(*req.ID, protocol.AuthHandshakeResponse{
					HostID:        "host-mobile-rpc",
					HostName:      "mobile-rpc",
					DaemonVersion: "0.1.0",
					SchemaVersion: protocol.SchemaVersion,
					CurrentSeq:    0,
					ZeroTelemetry: true,
				})
			case protocol.MethodEventsSubscribe:
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})
			case protocol.MethodProjectList:
				if emptyMode.Load() {
					resp, _ = protocol.NewResponse(*req.ID, nil)
				} else {
					resp, _ = protocol.NewResponse(*req.ID, []protocol.Project{{
						ID:            "proj-1",
						HostID:        "host-mobile-rpc",
						Name:          "skein",
						RootPath:      "/srv/skein",
						DefaultBranch: "main",
					}})
				}
			case protocol.MethodApprovalList:
				if emptyMode.Load() {
					resp, _ = protocol.NewResponse(*req.ID, nil)
				} else {
					var p struct {
						SessionID string `json:"session_id"`
					}
					_ = json.Unmarshal(req.Params, &p)
					if p.SessionID == "sess-empty" {
						resp, _ = protocol.NewResponse(*req.ID, []protocol.ApprovalRequest{})
					} else {
						resp, _ = protocol.NewResponse(*req.ID, []protocol.ApprovalRequest{{
							ApprovalID: "appr-1",
							SessionID:  "sess-1",
							Kind:       protocol.ApprovalCommand,
							Command:    "go test ./...",
							Options:    []protocol.ApprovalDecision{protocol.DecisionApproveOnce, protocol.DecisionDeny},
						}})
					}
				}
			default:
				resp = protocol.NewErrorResponse(*req.ID, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, req.Method, nil))
			}
			out, _ := json.Marshal(resp)
			_ = stream.WriteFrame(ctx, out)
		}
	}

	startMockRelayHost(t, relaySrv, relayID, serveHostStream)

	bridge := mobile.NewBridge(&captureListener{})
	defer bridge.Close()

	host := protocol.HostInfo{
		ID:                  "host-mobile-rpc",
		Name:                "mobile-rpc",
		Mode:                protocol.TransportRelay,
		Address:             relayURL,
		RelayURL:            relayURL,
		RelayRouteID:        relayID.RouteID,
		HostPublicKeyX25519: relayID.PublicKeyX25519,
	}
	hostBytes, _ := json.Marshal(host)
	if err := bridge.AddLocalOrSSHHostJSON(string(hostBytes), "tok-123"); err != nil {
		t.Fatalf("AddLocalOrSSHHostJSON: %v", err)
	}
	if err := bridge.ConnectHost(host.ID); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	// Non-empty ListProjectsJSON & ListApprovalsJSON
	projectsJSON, err := bridge.ListProjectsJSON(host.ID)
	if err != nil {
		t.Fatalf("ListProjectsJSON(non-empty): %v", err)
	}
	var projects []protocol.Project
	if err := json.Unmarshal([]byte(projectsJSON), &projects); err != nil {
		t.Fatalf("unmarshal projectsJSON: %v", err)
	}
	if len(projects) != 1 || projects[0].ID != "proj-1" || projects[0].Name != "skein" {
		t.Fatalf("unexpected projects: %+v", projects)
	}

	approvalsJSON, err := bridge.ListApprovalsJSON(host.ID, "sess-1")
	if err != nil {
		t.Fatalf("ListApprovalsJSON(non-empty): %v", err)
	}
	var approvals []protocol.ApprovalRequest
	if err := json.Unmarshal([]byte(approvalsJSON), &approvals); err != nil {
		t.Fatalf("unmarshal approvalsJSON: %v", err)
	}
	if len(approvals) != 1 || approvals[0].ApprovalID != "appr-1" || approvals[0].Command != "go test ./..." {
		t.Fatalf("unexpected approvals: %+v", approvals)
	}

	// Empty array serialization (`[]`, never `null`) for both explicit [] and null RPC responses.
	emptySessionApprovals, err := bridge.ListApprovalsJSON(host.ID, "sess-empty")
	if err != nil || emptySessionApprovals != "[]" {
		t.Fatalf("ListApprovalsJSON(sess-empty) = %q, err=%v; want \"[]\"", emptySessionApprovals, err)
	}

	emptyMode.Store(true)
	emptyProjects, err := bridge.ListProjectsJSON(host.ID)
	if err != nil || emptyProjects != "[]" {
		t.Fatalf("ListProjectsJSON(empty/null) = %q, err=%v; want \"[]\"", emptyProjects, err)
	}
	emptyApprovals, err := bridge.ListApprovalsJSON(host.ID, "")
	if err != nil || emptyApprovals != "[]" {
		t.Fatalf("ListApprovalsJSON(empty/null) = %q, err=%v; want \"[]\"", emptyApprovals, err)
	}

	// Verify host is present in ListHostsJSON and SnapshotJSON before RemoveHost.
	hostsBefore, err := bridge.ListHostsJSON()
	if err != nil || !strings.Contains(hostsBefore, host.ID) {
		t.Fatalf("expected %s in ListHostsJSON before removal, got %s (err=%v)", host.ID, hostsBefore, err)
	}
	snapBefore, err := bridge.SnapshotJSON()
	if err != nil || !strings.Contains(snapBefore, host.ID) {
		t.Fatalf("expected %s in SnapshotJSON before removal, got %s (err=%v)", host.ID, snapBefore, err)
	}

	// RemoveHost removes registered host from ListHostsJSON and SnapshotJSON.
	if err := bridge.RemoveHost(host.ID); err != nil {
		t.Fatalf("RemoveHost: %v", err)
	}
	hostsAfter, err := bridge.ListHostsJSON()
	if err != nil || hostsAfter != "[]" {
		t.Fatalf("expected empty ListHostsJSON [] after RemoveHost, got %q (err=%v)", hostsAfter, err)
	}
	snapAfter, err := bridge.SnapshotJSON()
	if err != nil {
		t.Fatalf("SnapshotJSON after RemoveHost: %v", err)
	}
	var snap struct {
		Hosts []json.RawMessage `json:"hosts"`
	}
	if err := json.Unmarshal([]byte(snapAfter), &snap); err != nil {
		t.Fatalf("unmarshal snapAfter: %v", err)
	}
	if len(snap.Hosts) != 0 || strings.Contains(snapAfter, host.ID) {
		t.Fatalf("expected removed host %s absent from SnapshotJSON, got %s", host.ID, snapAfter)
	}
	if _, err := bridge.HostStateJSON(host.ID); err == nil {
		t.Fatalf("expected HostStateJSON error after RemoveHost")
	}
}

func TestMobileBridgeMultiAgentFacadeRoundtrip(t *testing.T) {
	relaySrv, relayID := newMockRelayServer(t)
	relayURL := relaySrv.URL()

	var (
		mu              sync.Mutex
		writeMu         sync.Mutex
		activeStream    transport.Stream
		nextSeq         uint64
		queueSeq        int
		queuedTurns     []protocol.TurnQueuedPayload
		sessions        = make(map[string]protocol.Session)
		archived        = make(map[string]bool)
		worktrees       = make(map[string][]protocol.WorktreeInfo)
		memories        []protocol.MemoryRecord
		lastAnnotations protocol.SubmitAnnotationsParams
		lastRemovedWT   string
		lastRemovedDel  bool
		lastModel       string
		lastAccessMode  protocol.AccessMode
		emptyLists      atomic.Bool
	)

	writeFrame := func(ctx context.Context, stream transport.Stream, raw []byte) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		return stream.WriteFrame(ctx, raw)
	}

	pushEvent := func(ctx context.Context, sessionID string, typ protocol.EventType, payload any) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		mu.Lock()
		stream := activeStream
		mu.Unlock()
		if stream == nil {
			return errors.New("no active host stream")
		}
		nextSeq++
		seq := nextSeq
		env, err := protocol.NewEventEnvelope(seq, seq, sessionID, "", time.Now().UTC(), typ, payload)
		if err != nil {
			return err
		}
		notif, err := protocol.NewNotification(protocol.NotifyEvent, env)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(notif)
		if err != nil {
			return err
		}
		return stream.WriteFrame(ctx, raw)
	}

	serveHostStream := func(ctx context.Context, stream transport.Stream) {
		mu.Lock()
		activeStream = stream
		mu.Unlock()
		defer func() {
			mu.Lock()
			if activeStream == stream {
				activeStream = nil
			}
			mu.Unlock()
		}()
		for {
			raw, err := stream.ReadFrame(ctx)
			if err != nil {
				return
			}
			var req protocol.Request
			if err := json.Unmarshal(raw, &req); err != nil || req.ID == nil {
				continue
			}
			var resp *protocol.Response
			switch req.Method {
			case protocol.MethodAuthHandshake:
				resp, _ = protocol.NewResponse(*req.ID, protocol.AuthHandshakeResponse{
					HostID:        "host-ma-mobile",
					HostName:      "ma-mobile",
					DaemonVersion: "0.1.0",
					SchemaVersion: protocol.SchemaVersion,
					CurrentSeq:    0,
					ZeroTelemetry: true,
				})
			case protocol.MethodEventsSubscribe:
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})

			case protocol.MethodProjectOpen:
				var p struct {
					RootPath string `json:"root_path"`
				}
				_ = json.Unmarshal(req.Params, &p)
				resp, _ = protocol.NewResponse(*req.ID, protocol.Project{
					ID:            "proj-ma",
					HostID:        "host-ma-mobile",
					Name:          "skein",
					RootPath:      p.RootPath,
					DefaultBranch: "main",
				})

			case protocol.MethodWorktreeList:
				if emptyLists.Load() {
					resp, _ = protocol.NewResponse(*req.ID, nil)
				} else {
					var p struct {
						ProjectID string `json:"project_id"`
					}
					_ = json.Unmarshal(req.Params, &p)
					mu.Lock()
					list := append([]protocol.WorktreeInfo(nil), worktrees[p.ProjectID]...)
					mu.Unlock()
					resp, _ = protocol.NewResponse(*req.ID, list)
				}

			case protocol.MethodWorktreeCreate:
				var p struct {
					ProjectID  string `json:"project_id"`
					Branch     string `json:"branch"`
					BaseRef    string `json:"base_ref"`
					BaseBranch string `json:"base_branch"`
				}
				_ = json.Unmarshal(req.Params, &p)
				branch := p.Branch
				if branch == "" {
					branch = "skein/mob01"
				}
				base := p.BaseRef
				if base == "" {
					base = p.BaseBranch
				}
				wt := protocol.WorktreeInfo{
					ID:         "wt-mob-1",
					ProjectID:  p.ProjectID,
					Name:       branch,
					Path:       "/srv/skein-wt-1",
					Branch:     branch,
					BaseBranch: base,
				}
				mu.Lock()
				worktrees[p.ProjectID] = append(worktrees[p.ProjectID], wt)
				mu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, wt)

			case protocol.MethodWorktreeDiff:
				var p struct {
					WorktreeID string `json:"worktree_id"`
				}
				_ = json.Unmarshal(req.Params, &p)
				resp, _ = protocol.NewResponse(*req.ID, protocol.DiffUpdatedPayload{
					WorktreeID:     p.WorktreeID,
					Patch:          "--- a/bridge.go\n+++ b/bridge.go\n@@ -1 +1,2 @@\n+// ok\n",
					TotalAdditions: 1,
				})

			case protocol.MethodWorktreeMerge:
				var p struct {
					SourceBranch string `json:"source_branch"`
					TargetBranch string `json:"target_branch"`
					Strategy     string `json:"strategy"`
				}
				_ = json.Unmarshal(req.Params, &p)
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{
					"merged":        true,
					"source_branch": p.SourceBranch,
					"target_branch": p.TargetBranch,
					"strategy":      p.Strategy,
				})

			case protocol.MethodWorktreeRemove:
				var p struct {
					WorktreeID   string `json:"worktree_id"`
					DeleteBranch bool   `json:"delete_branch"`
				}
				_ = json.Unmarshal(req.Params, &p)
				mu.Lock()
				lastRemovedWT = p.WorktreeID
				lastRemovedDel = p.DeleteBranch
				mu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})

			case protocol.MethodSessionCreate:
				var p protocol.CreateSessionParams
				_ = json.Unmarshal(req.Params, &p)
				wtID := p.WorktreeID
				if wtID == "" && p.CreateWorktree {
					wtID = "wt-sess-auto"
				}
				sess := protocol.Session{
					ID:         "sess-parent",
					ProjectID:  p.ProjectID,
					WorktreeID: wtID,
					HostID:     "host-ma-mobile",
					Title:      p.Title,
					Harness:    p.Harness,
					Model:      p.Model,
					AccessMode: p.AccessMode,
					Status:     protocol.SessionIdle,
					Capabilities: protocol.Capabilities{
						CanSteer:            p.Harness == protocol.HarnessAntigravity,
						SupportsModelSwitch: true,
					},
				}
				mu.Lock()
				sessions[sess.ID] = sess
				mu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, sess)

			case protocol.MethodSessionSetHarness:
				var p protocol.SetSessionHarnessParams
				_ = json.Unmarshal(req.Params, &p)
				mu.Lock()
				sess := sessions[p.SessionID]
				sess.Harness = p.Harness
				sess.Model = p.Model
				sess.Capabilities.CanSteer = p.Harness == protocol.HarnessAntigravity
				sessions[p.SessionID] = sess
				mu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, sess)

			case protocol.MethodSessionMoveWorktree:
				var p protocol.MoveSessionWorktreeParams
				_ = json.Unmarshal(req.Params, &p)
				wtID := p.WorktreeID
				if wtID == "" && p.CreateWorktree {
					wtID = "wt-moved-mob"
				}
				mu.Lock()
				sess := sessions[p.SessionID]
				sess.WorktreeID = wtID
				sessions[p.SessionID] = sess
				mu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, sess)

			case protocol.MethodSessionHandoffPreview:
				var p protocol.HandoffPreviewParams
				_ = json.Unmarshal(req.Params, &p)
				resp, _ = protocol.NewResponse(*req.ID, protocol.ContextHandoffPacket{
					SourceSessionID: p.SessionID,
					TargetHarness:   p.TargetHarness,
					Mode:            "full",
					TokenCap:        4000,
					EstimatedTokens: 512,
					PromptText:      "Preview for " + string(p.TargetHarness),
				})

			case protocol.MethodSessionRename:
				var p struct {
					SessionID string `json:"session_id"`
					Title     string `json:"title"`
				}
				_ = json.Unmarshal(req.Params, &p)
				mu.Lock()
				sess := sessions[p.SessionID]
				sess.Title = p.Title
				sessions[p.SessionID] = sess
				mu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, sess)

			case protocol.MethodSessionArchive:
				var p struct {
					SessionID string `json:"session_id"`
					Archived  bool   `json:"archived"`
				}
				_ = json.Unmarshal(req.Params, &p)
				mu.Lock()
				archived[p.SessionID] = p.Archived
				mu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})

			case protocol.MethodSessionSetModel:
				var p struct {
					Model string `json:"model"`
				}
				_ = json.Unmarshal(req.Params, &p)
				mu.Lock()
				lastModel = p.Model
				mu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})

			case protocol.MethodSessionSetAccessMode:
				var p struct {
					AccessMode protocol.AccessMode `json:"access_mode"`
				}
				_ = json.Unmarshal(req.Params, &p)
				mu.Lock()
				lastAccessMode = p.AccessMode
				mu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})

			case protocol.MethodTurnSubmitAnnotations:
				var p protocol.SubmitAnnotationsParams
				_ = json.Unmarshal(req.Params, &p)
				mu.Lock()
				lastAnnotations = p
				mu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})

			case protocol.MethodTurnQueue:
				var p protocol.QueueTurnParams
				_ = json.Unmarshal(req.Params, &p)
				mu.Lock()
				queueSeq++
				qID := fmt.Sprintf("q-mob-%d", queueSeq)
				queuedTurns = append(queuedTurns, protocol.TurnQueuedPayload{
					QueueID:     qID,
					SessionID:   p.SessionID,
					Prompt:      p.Prompt,
					Attachments: p.Attachments,
					Action:      "queued",
				})
				pos := len(queuedTurns)
				mu.Unlock()
				_ = pushEvent(ctx, p.SessionID, protocol.EventTurnQueued, protocol.TurnQueuedPayload{
					QueueID:     qID,
					SessionID:   p.SessionID,
					Prompt:      p.Prompt,
					Attachments: p.Attachments,
					Action:      "queued",
					Position:    pos,
				})
				resp, _ = protocol.NewResponse(*req.ID, protocol.QueueTurnResult{
					QueueID:   qID,
					SessionID: p.SessionID,
					Position:  pos,
				})

			case protocol.MethodTurnDequeue:
				var p protocol.DequeueTurnParams
				_ = json.Unmarshal(req.Params, &p)
				mu.Lock()
				for i := range queuedTurns {
					if queuedTurns[i].QueueID == p.QueueID {
						queuedTurns = append(queuedTurns[:i], queuedTurns[i+1:]...)
						break
					}
				}
				mu.Unlock()
				_ = pushEvent(ctx, p.SessionID, protocol.EventTurnQueued, protocol.TurnQueuedPayload{
					QueueID:   p.QueueID,
					SessionID: p.SessionID,
					Action:    "dequeued",
					Position:  0,
				})
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})

			case protocol.MethodMemoryUpsert:
				var p protocol.MemoryUpsertParams
				_ = json.Unmarshal(req.Params, &p)
				mu.Lock()
				memories = append(memories, protocol.MemoryRecord{
					ID:        fmt.Sprintf("mem-%d", len(memories)+1),
					ProjectID: p.ProjectID,
					SessionID: p.SessionID,
					Scope:     p.Scope,
					Key:       p.Key,
					Content:   p.Content,
					Tags:      p.Tags,
				})
				mu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})

			case protocol.MethodMemoryList:
				if emptyLists.Load() {
					resp, _ = protocol.NewResponse(*req.ID, nil)
				} else {
					mu.Lock()
					out := append([]protocol.MemoryRecord(nil), memories...)
					mu.Unlock()
					resp, _ = protocol.NewResponse(*req.ID, out)
				}

			default:
				resp = protocol.NewErrorResponse(*req.ID, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, req.Method, nil))
			}
			out, _ := json.Marshal(resp)
			_ = writeFrame(ctx, stream, out)
		}
	}

	hostCtx := startMockRelayHost(t, relaySrv, relayID, serveHostStream)

	bridge := mobile.NewBridge(&captureListener{})
	defer bridge.Close()

	host := protocol.HostInfo{
		ID:                  "host-ma-mobile",
		Name:                "ma-mobile",
		Mode:                protocol.TransportRelay,
		Address:             relayURL,
		RelayURL:            relayURL,
		RelayRouteID:        relayID.RouteID,
		HostPublicKeyX25519: relayID.PublicKeyX25519,
	}
	hostBytes, _ := json.Marshal(host)
	if err := bridge.AddLocalOrSSHHostJSON(string(hostBytes), "tok-ma"); err != nil {
		t.Fatalf("AddLocalOrSSHHostJSON: %v", err)
	}
	if err := bridge.ConnectHost(host.ID); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	// 1. OpenProjectJSON
	projJSON, err := bridge.OpenProjectJSON(host.ID, "/srv/skein")
	if err != nil {
		t.Fatalf("OpenProjectJSON: %v", err)
	}
	var proj protocol.Project
	if err := json.Unmarshal([]byte(projJSON), &proj); err != nil || proj.ID != "proj-ma" || proj.RootPath != "/srv/skein" {
		t.Fatalf("unexpected OpenProjectJSON: %s (err=%v)", projJSON, err)
	}

	// 2. CreateWorktreeJSON (empty branch -> auto skein/<hex>) + ListWorktreesJSON + DiffWorktreeJSON + MergeWorktreeJSON
	wtJSON, err := bridge.CreateWorktreeJSON(host.ID, proj.ID, "", "main")
	if err != nil {
		t.Fatalf("CreateWorktreeJSON: %v", err)
	}
	var wt protocol.WorktreeInfo
	if err := json.Unmarshal([]byte(wtJSON), &wt); err != nil || wt.ID != "wt-mob-1" || wt.Branch != "skein/mob01" {
		t.Fatalf("unexpected CreateWorktreeJSON: %s (err=%v)", wtJSON, err)
	}
	wtsJSON, err := bridge.ListWorktreesJSON(host.ID, proj.ID)
	if err != nil {
		t.Fatalf("ListWorktreesJSON: %v", err)
	}
	var wts []protocol.WorktreeInfo
	if err := json.Unmarshal([]byte(wtsJSON), &wts); err != nil || len(wts) != 1 || wts[0].ID != wt.ID {
		t.Fatalf("unexpected ListWorktreesJSON: %s (err=%v)", wtsJSON, err)
	}
	diffJSON, err := bridge.DiffWorktreeJSON(host.ID, wt.ID)
	if err != nil {
		t.Fatalf("DiffWorktreeJSON: %v", err)
	}
	var diff protocol.DiffUpdatedPayload
	if err := json.Unmarshal([]byte(diffJSON), &diff); err != nil || diff.WorktreeID != wt.ID || diff.TotalAdditions != 1 {
		t.Fatalf("unexpected DiffWorktreeJSON: %s (err=%v)", diffJSON, err)
	}
	mergeJSON, err := bridge.MergeWorktreeJSON(host.ID, proj.ID, wt.ID, wt.Branch, "main", "squash", "feat: mobile merge")
	if err != nil {
		t.Fatalf("MergeWorktreeJSON: %v", err)
	}
	var mergeOut map[string]any
	if err := json.Unmarshal([]byte(mergeJSON), &mergeOut); err != nil || mergeOut["merged"] != true || mergeOut["strategy"] != "squash" {
		t.Fatalf("unexpected MergeWorktreeJSON: %s (err=%v)", mergeJSON, err)
	}

	// 3. CreateSessionJSON + SetSessionHarnessJSON + MoveSessionWorktreeJSON
	sessJSON, err := bridge.CreateSessionJSON(host.ID, proj.ID, "", "Mobile Root", "agy", "gemini-2.5-pro", "auto_edit", true)
	if err != nil {
		t.Fatalf("CreateSessionJSON: %v", err)
	}
	var parent protocol.Session
	if err := json.Unmarshal([]byte(sessJSON), &parent); err != nil || parent.ID != "sess-parent" || parent.WorktreeID != "wt-sess-auto" {
		t.Fatalf("unexpected CreateSessionJSON: %s (err=%v)", sessJSON, err)
	}

	harnessJSON, err := bridge.SetSessionHarnessJSON(host.ID, parent.ID, "opencode", "claude-sonnet-4")
	if err != nil {
		t.Fatalf("SetSessionHarnessJSON: %v", err)
	}
	var switched protocol.Session
	if err := json.Unmarshal([]byte(harnessJSON), &switched); err != nil || switched.Harness != protocol.HarnessOpenCode || switched.Model != "claude-sonnet-4" {
		t.Fatalf("unexpected SetSessionHarnessJSON: %s (err=%v)", harnessJSON, err)
	}

	movedJSON, err := bridge.MoveSessionWorktreeJSON(host.ID, parent.ID, "", "feat/mob-move", "main", true)
	if err != nil {
		t.Fatalf("MoveSessionWorktreeJSON: %v", err)
	}
	var moved protocol.Session
	if err := json.Unmarshal([]byte(movedJSON), &moved); err != nil || moved.WorktreeID != "wt-moved-mob" {
		t.Fatalf("unexpected MoveSessionWorktreeJSON: %s (err=%v)", movedJSON, err)
	}

	// 4. PreviewSessionHandoffJSON
	previewJSON, err := bridge.PreviewSessionHandoffJSON(host.ID, parent.ID, "codex")
	if err != nil {
		t.Fatalf("PreviewSessionHandoffJSON: %v", err)
	}
	var pkt protocol.ContextHandoffPacket
	if err := json.Unmarshal([]byte(previewJSON), &pkt); err != nil || pkt.SourceSessionID != parent.ID || pkt.TargetHarness != protocol.HarnessCodex {
		t.Fatalf("unexpected PreviewSessionHandoffJSON: %s (err=%v)", previewJSON, err)
	}

	// 4.5. QueueTurnJSON + SnapshotJSON queued_turns + DequeueTurn + EventTurnQueued(dispatched)
	type projectedQueuedTurn struct {
		QueueID   string `json:"queue_id"`
		SessionID string `json:"session_id"`
		Prompt    string `json:"prompt"`
	}
	readQueuedTurns := func(sessionID string) (string, []projectedQueuedTurn) {
		snapJSON, sErr := bridge.SnapshotJSON()
		if sErr != nil {
			t.Fatalf("SnapshotJSON: %v", sErr)
		}
		var snap struct {
			Timelines map[string]struct {
				QueuedTurns []projectedQueuedTurn `json:"queued_turns"`
			} `json:"timelines"`
		}
		if err := json.Unmarshal([]byte(snapJSON), &snap); err != nil {
			t.Fatalf("unmarshal SnapshotJSON: %v", err)
		}
		return snapJSON, snap.Timelines[sessionID].QueuedTurns
	}
	waitQueuedTurns := func(sessionID string, cond func([]projectedQueuedTurn) bool, desc string) (string, []projectedQueuedTurn) {
		dl := time.Now().Add(2 * time.Second)
		for {
			snapJSON, list := readQueuedTurns(sessionID)
			if cond(list) {
				return snapJSON, list
			}
			if time.Now().After(dl) {
				t.Fatalf("timed out waiting for %s; last queued_turns=%+v snap=%s", desc, list, snapJSON)
			}
			time.Sleep(15 * time.Millisecond)
		}
	}

	q1Params, _ := json.Marshal(protocol.QueueTurnParams{SessionID: parent.ID, Prompt: "first queued follow-up"})
	q1JSON, err := bridge.QueueTurnJSON(host.ID, string(q1Params))
	if err != nil {
		t.Fatalf("QueueTurnJSON 1: %v", err)
	}
	var q1 protocol.QueueTurnResult
	if err := json.Unmarshal([]byte(q1JSON), &q1); err != nil || q1.QueueID == "" || q1.SessionID != parent.ID || q1.Position != 1 {
		t.Fatalf("unexpected QueueTurnJSON 1: %s (err=%v)", q1JSON, err)
	}

	q2Params, _ := json.Marshal(protocol.QueueTurnParams{SessionID: parent.ID, Prompt: "second queued follow-up"})
	q2JSON, err := bridge.QueueTurnJSON(host.ID, string(q2Params))
	if err != nil {
		t.Fatalf("QueueTurnJSON 2: %v", err)
	}
	var q2 protocol.QueueTurnResult
	if err := json.Unmarshal([]byte(q2JSON), &q2); err != nil || q2.QueueID == "" || q2.SessionID != parent.ID || q2.Position != 2 {
		t.Fatalf("unexpected QueueTurnJSON 2: %s (err=%v)", q2JSON, err)
	}

	snapQueued, qList := waitQueuedTurns(parent.ID, func(list []projectedQueuedTurn) bool {
		return len(list) == 2
	}, "2 queued turns in SnapshotJSON")
	if !strings.Contains(snapQueued, `"queued_turns"`) ||
		qList[0].QueueID != q1.QueueID || qList[0].Prompt != "first queued follow-up" ||
		qList[1].QueueID != q2.QueueID || qList[1].Prompt != "second queued follow-up" {
		t.Fatalf("unexpected projected queued_turns: %+v (snap=%s)", qList, snapQueued)
	}

	if err := bridge.DequeueTurn(host.ID, parent.ID, q1.QueueID); err != nil {
		t.Fatalf("DequeueTurn: %v", err)
	}
	waitQueuedTurns(parent.ID, func(list []projectedQueuedTurn) bool {
		return len(list) == 1 && list[0].QueueID == q2.QueueID
	}, "DequeueTurn removing q1")

	if err := pushEvent(hostCtx, parent.ID, protocol.EventTurnQueued, protocol.TurnQueuedPayload{
		QueueID:   q2.QueueID,
		SessionID: parent.ID,
		Prompt:    "second queued follow-up",
		Action:    "dispatched",
		Position:  0,
	}); err != nil {
		t.Fatalf("pushEvent dispatched: %v", err)
	}
	waitQueuedTurns(parent.ID, func(list []projectedQueuedTurn) bool {
		return len(list) == 0
	}, "EventTurnQueued(dispatched) clearing queued_turns")

	// 5. RenameSessionJSON + SetSessionModel + SetSessionAccessMode + ArchiveSession
	renamedJSON, err := bridge.RenameSessionJSON(host.ID, parent.ID, "Renamed Mobile Thread")
	if err != nil {
		t.Fatalf("RenameSessionJSON: %v", err)
	}
	var renamed protocol.Session
	if err := json.Unmarshal([]byte(renamedJSON), &renamed); err != nil || renamed.Title != "Renamed Mobile Thread" {
		t.Fatalf("unexpected RenameSessionJSON: %s (err=%v)", renamedJSON, err)
	}
	if err := bridge.SetSessionModel(host.ID, parent.ID, "gpt-5"); err != nil {
		t.Fatalf("SetSessionModel: %v", err)
	}
	if err := bridge.SetSessionAccessMode(host.ID, parent.ID, "full_auto"); err != nil {
		t.Fatalf("SetSessionAccessMode: %v", err)
	}
	if err := bridge.ArchiveSession(host.ID, parent.ID, true); err != nil {
		t.Fatalf("ArchiveSession: %v", err)
	}
	mu.Lock()
	gotModel, gotMode, gotArchived := lastModel, lastAccessMode, archived[parent.ID]
	mu.Unlock()
	if gotModel != "gpt-5" || gotMode != protocol.AccessFullAuto || !gotArchived {
		t.Fatalf("unexpected SetSessionModel/AccessMode/Archive server state: model=%q mode=%q archived=%v", gotModel, gotMode, gotArchived)
	}

	// 6. SubmitAnnotationsJSON + UpsertMemoryJSON + ListMemoriesJSON + RemoveWorktree
	annPayload, _ := json.Marshal(protocol.SubmitAnnotationsParams{
		SessionID: parent.ID,
		Prompt:    "Please address review comments",
		Annotations: []protocol.InlineAnnotation{
			{ID: "a1", FilePath: "bridge.go", Side: "new", Line: 42, Comment: "Use marshalJSONString"},
		},
	})
	if err := bridge.SubmitAnnotationsJSON(host.ID, string(annPayload)); err != nil {
		t.Fatalf("SubmitAnnotationsJSON: %v", err)
	}
	if err := bridge.SubmitAnnotationsJSON(host.ID, "{bad-json"); err == nil {
		t.Fatalf("expected error on invalid SubmitAnnotationsJSON payload")
	}
	mu.Lock()
	gotAnn := lastAnnotations
	mu.Unlock()
	if gotAnn.SessionID != parent.ID || len(gotAnn.Annotations) != 1 || gotAnn.Annotations[0].ID != "a1" {
		t.Fatalf("unexpected SubmitAnnotations server payload: %+v", gotAnn)
	}

	memPayload, _ := json.Marshal(protocol.MemoryUpsertParams{
		ProjectID: proj.ID,
		SessionID: parent.ID,
		Scope:     "project",
		Key:       "mobile.rule",
		Content:   "Always return [] not null for JSON arrays",
		Tags:      []string{"mobile"},
	})
	if err := bridge.UpsertMemoryJSON(host.ID, string(memPayload)); err != nil {
		t.Fatalf("UpsertMemoryJSON: %v", err)
	}
	if err := bridge.UpsertMemoryJSON(host.ID, "{bad-json"); err == nil {
		t.Fatalf("expected error on invalid UpsertMemoryJSON payload")
	}
	memsJSON, err := bridge.ListMemoriesJSON(host.ID, proj.ID, "", "project")
	if err != nil {
		t.Fatalf("ListMemoriesJSON: %v", err)
	}
	var mems []protocol.MemoryRecord
	if err := json.Unmarshal([]byte(memsJSON), &mems); err != nil || len(mems) != 1 || mems[0].Key != "mobile.rule" {
		t.Fatalf("unexpected ListMemoriesJSON: %s (err=%v)", memsJSON, err)
	}

	if err := bridge.RemoveWorktree(host.ID, proj.ID, wt.ID, true); err != nil {
		t.Fatalf("RemoveWorktree: %v", err)
	}
	mu.Lock()
	gotRemovedWT, gotRemovedDel := lastRemovedWT, lastRemovedDel
	mu.Unlock()
	if gotRemovedWT != wt.ID || !gotRemovedDel {
		t.Fatalf("unexpected RemoveWorktree params: wt=%q delete=%v", gotRemovedWT, gotRemovedDel)
	}

	// 7. Empty array serialization (`[]`, never `null`) when RPC returns null.
	emptyLists.Store(true)
	if out, err := bridge.ListWorktreesJSON(host.ID, proj.ID); err != nil || out != "[]" {
		t.Fatalf("ListWorktreesJSON(empty) = %q, err=%v; want \"[]\"", out, err)
	}
	if out, err := bridge.ListMemoriesJSON(host.ID, proj.ID, "", ""); err != nil || out != "[]" {
		t.Fatalf("ListMemoriesJSON(empty) = %q, err=%v; want \"[]\"", out, err)
	}
}

func TestMobileBridgePeerFacadeSnapshotAndEventsJSON(t *testing.T) {
	relaySrv, relayID := newMockRelayServer(t)
	relayURL := relaySrv.URL()

	now := time.Now().UTC().Truncate(time.Millisecond)
	seedPeerEv1, _ := protocol.NewEventEnvelope(1, 1, "sess-m1", "", now, protocol.EventPeerMessage, protocol.PeerMessagePayload{
		Message: protocol.PeerMessage{
			ID:            "pmsg-mob-1",
			ProjectID:     "proj-mob",
			FromSessionID: "sess-m2",
			ToSessionID:   "sess-m1",
			Kind:          protocol.PeerMsgInfo,
			Body:          "Mobile peer check",
			CreatedAt:     now,
		},
	})
	seedPeerEv2, _ := protocol.NewEventEnvelope(2, 2, "", "", now, protocol.EventPeerPresenceUpdated, protocol.PeerPresenceUpdatedPayload{
		ProjectID: "proj-mob",
		Peers: []protocol.PeerPresence{
			{SessionID: "sess-m1", ProjectID: "proj-mob", Title: "Mobile 1", Status: protocol.SessionRunning, TouchedFiles: []string{"main.go"}},
			{SessionID: "sess-m2", ProjectID: "proj-mob", Title: "Mobile 2", Status: protocol.SessionIdle, TouchedFiles: []string{"main.go"}},
		},
	})
	seedPeerEv3, _ := protocol.NewEventEnvelope(3, 3, "", "", now, protocol.EventPeerOverlapUpdated, protocol.PeerOverlapUpdatedPayload{
		ProjectID: "proj-mob",
		Overlaps: []protocol.FileOverlap{
			{ProjectID: "proj-mob", FilePath: "main.go", SessionIDs: []string{"sess-m1", "sess-m2"}, SameWorktree: true, DetectedAt: now},
		},
	})
	seedPeerEv4, _ := protocol.NewEventEnvelope(4, 4, "", "", now, protocol.EventPeerPolicyUpdated, protocol.PeerPolicyUpdatedPayload{
		ProjectID: "proj-mob",
		Policy:    protocol.DefaultPeerPolicy(),
	})

	var (
		mu         sync.Mutex
		policyByID = map[string]protocol.PeerPolicy{
			"":         protocol.DefaultPeerPolicy(),
			"proj-mob": protocol.DefaultPeerPolicy(),
		}
	)

	serveHostStream := func(ctx context.Context, stream transport.Stream) {
		for {
			raw, err := stream.ReadFrame(ctx)
			if err != nil {
				return
			}
			var req protocol.Request
			if err := json.Unmarshal(raw, &req); err != nil || req.ID == nil {
				continue
			}
			var resp *protocol.Response
			switch req.Method {
			case protocol.MethodAuthHandshake:
				resp, _ = protocol.NewResponse(*req.ID, protocol.AuthHandshakeResponse{
					HostID:        "host-peer-mob",
					HostName:      "peer-mob",
					DaemonVersion: "0.1.0",
					SchemaVersion: protocol.SchemaVersion,
					CurrentSeq:    4,
					ZeroTelemetry: true,
				})
			case protocol.MethodEventsReplay:
				resp, _ = protocol.NewResponse(*req.ID, protocol.ReplayEventsResult{
					Events:     []protocol.EventEnvelope{*seedPeerEv1, *seedPeerEv2, *seedPeerEv3, *seedPeerEv4},
					CurrentSeq: 4,
					HasMore:    false,
				})
			case protocol.MethodEventsSubscribe:
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})
			case protocol.MethodPeerPolicyGet:
				var p protocol.PeerPolicyGetParams
				_ = json.Unmarshal(req.Params, &p)
				mu.Lock()
				pol, ok := policyByID[p.ProjectID]
				if !ok {
					pol = policyByID[""]
				}
				mu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, protocol.PeerPolicyGetResult{
					ProjectID: p.ProjectID,
					Policy:    pol,
					Inherited: !ok,
				})
			case protocol.MethodPeerPolicySet:
				var p protocol.PeerPolicySetParams
				_ = json.Unmarshal(req.Params, &p)
				mu.Lock()
				pol := policyByID[p.ProjectID]
				if pol.Policy == "" {
					pol = protocol.DefaultPeerPolicy()
				}
				if p.Policy != nil {
					pol.Policy = *p.Policy
				}
				if p.SteerOnConflict != nil {
					pol.SteerOnConflict = *p.SteerOnConflict
				}
				if p.TokenCap != nil {
					pol.TokenCap = *p.TokenCap
				}
				policyByID[p.ProjectID] = pol
				mu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, protocol.PeerPolicySetResult{
					ProjectID: p.ProjectID,
					Policy:    pol,
				})
			case protocol.MethodPeerList:
				var p protocol.PeerListParams
				_ = json.Unmarshal(req.Params, &p)
				mu.Lock()
				pol := policyByID[p.ProjectID]
				mu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, protocol.PeerListResult{
					ProjectID: p.ProjectID,
					Peers: []protocol.PeerPresence{
						{SessionID: "sess-m1", ProjectID: p.ProjectID, Title: "Mobile 1", Status: protocol.SessionRunning},
					},
					Overlaps: []protocol.FileOverlap{
						{ProjectID: p.ProjectID, FilePath: "main.go", SessionIDs: []string{"sess-m1", "sess-m2"}, SameWorktree: true, DetectedAt: now},
					},
					Policy: pol,
				})
			case protocol.MethodPeerMessages:
				resp, _ = protocol.NewResponse(*req.ID, protocol.PeerMessagesResult{
					Messages: []protocol.PeerMessage{
						{
							ID:            "pmsg-mob-1",
							ProjectID:     "proj-mob",
							FromSessionID: "sess-m2",
							ToSessionID:   "sess-m1",
							Kind:          protocol.PeerMsgInfo,
							Body:          "Mobile peer check",
							CreatedAt:     now,
						},
					},
					UnreadCount: 1,
				})
			default:
				resp = protocol.NewErrorResponse(*req.ID, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, req.Method, nil))
			}
			out, _ := json.Marshal(resp)
			_ = stream.WriteFrame(ctx, out)
		}
	}

	startMockRelayHost(t, relaySrv, relayID, serveHostStream)

	listener := &captureListener{}
	bridge := mobile.NewBridge(listener)
	defer bridge.Close()

	host := protocol.HostInfo{
		ID:                  "host-peer-mob",
		Name:                "peer-mob",
		Mode:                protocol.TransportRelay,
		Address:             relayURL,
		RelayURL:            relayURL,
		RelayRouteID:        relayID.RouteID,
		HostPublicKeyX25519: relayID.PublicKeyX25519,
	}
	hostBytes, _ := json.Marshal(host)
	if err := bridge.AddLocalOrSSHHostJSON(string(hostBytes), "tok-peer-mob"); err != nil {
		t.Fatalf("AddLocalOrSSHHostJSON: %v", err)
	}
	if err := bridge.ConnectHost(host.ID); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	// 1. Verify EventListener.OnEventJSON surfaced all 4 EventPeer* envelopes.
	listener.mu.Lock()
	events := append([]string(nil), listener.events...)
	listener.mu.Unlock()
	if len(events) != 4 {
		t.Fatalf("expected 4 replayed peer events in OnEventJSON, got %d: %v", len(events), events)
	}
	seenTypes := map[protocol.EventType]bool{}
	for _, rawEv := range events {
		var env protocol.EventEnvelope
		if err := json.Unmarshal([]byte(rawEv), &env); err != nil {
			t.Fatalf("unmarshal OnEventJSON: %v", err)
		}
		seenTypes[env.Type] = true
	}
	for _, want := range []protocol.EventType{
		protocol.EventPeerMessage,
		protocol.EventPeerPresenceUpdated,
		protocol.EventPeerOverlapUpdated,
		protocol.EventPeerPolicyUpdated,
	} {
		if !seenTypes[want] {
			t.Fatalf("missing event type %q in OnEventJSON: %+v", want, seenTypes)
		}
	}

	// 2. Verify SnapshotJSON exposes peer_overlaps, peer_presences, peer_policies, and timelines.peer_messages.
	snapJSON, err := bridge.SnapshotJSON()
	if err != nil {
		t.Fatalf("SnapshotJSON: %v", err)
	}
	var snapObj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(snapJSON), &snapObj); err != nil {
		t.Fatalf("unmarshal SnapshotJSON: %v", err)
	}
	for _, key := range []string{"peer_overlaps", "peer_presences", "peer_policies"} {
		if _, ok := snapObj[key]; !ok {
			t.Fatalf("SnapshotJSON missing %q field: %s", key, snapJSON)
		}
	}
	if !strings.Contains(snapJSON, "pmsg-mob-1") || !strings.Contains(snapJSON, `"file_path":"main.go"`) {
		t.Fatalf("SnapshotJSON missing projected peer data: %s", snapJSON)
	}

	// 3. Verify GetPeerPolicyJSON & SetPeerPolicyJSON roundtrip + invalid JSON error.
	polJSON, err := bridge.GetPeerPolicyJSON(host.ID, "proj-mob")
	if err != nil {
		t.Fatalf("GetPeerPolicyJSON: %v", err)
	}
	var pol protocol.PeerPolicy
	if err := json.Unmarshal([]byte(polJSON), &pol); err != nil || pol.Policy != protocol.PeerPolicyAutoCollaborate || !pol.SteerOnConflict {
		t.Fatalf("unexpected GetPeerPolicyJSON: %s (err=%v)", polJSON, err)
	}

	newMode := protocol.PeerPolicyAskOnWake
	steer := false
	capTokens := 600
	setParams, _ := json.Marshal(protocol.PeerPolicySetParams{
		ProjectID:       "proj-mob",
		Policy:          &newMode,
		SteerOnConflict: &steer,
		TokenCap:        &capTokens,
	})
	if err := bridge.SetPeerPolicyJSON(host.ID, string(setParams)); err != nil {
		t.Fatalf("SetPeerPolicyJSON: %v", err)
	}
	if err := bridge.SetPeerPolicyJSON(host.ID, "{invalid-json"); err == nil {
		t.Fatal("expected error on invalid SetPeerPolicyJSON payload")
	}

	polAfterJSON, err := bridge.GetPeerPolicyJSON(host.ID, "proj-mob")
	if err != nil {
		t.Fatalf("GetPeerPolicyJSON(after set): %v", err)
	}
	var polAfter protocol.PeerPolicy
	if err := json.Unmarshal([]byte(polAfterJSON), &polAfter); err != nil ||
		polAfter.Policy != protocol.PeerPolicyAskOnWake || polAfter.SteerOnConflict || polAfter.TokenCap != 600 {
		t.Fatalf("unexpected updated GetPeerPolicyJSON: %s (err=%v)", polAfterJSON, err)
	}

	// 4. Verify ListPeersJSON & ListPeerMessagesJSON.
	peersJSON, err := bridge.ListPeersJSON(host.ID, "proj-mob")
	if err != nil {
		t.Fatalf("ListPeersJSON: %v", err)
	}
	var peersRes protocol.PeerListResult
	if err := json.Unmarshal([]byte(peersJSON), &peersRes); err != nil || len(peersRes.Peers) != 1 || len(peersRes.Overlaps) != 1 {
		t.Fatalf("unexpected ListPeersJSON: %s (err=%v)", peersJSON, err)
	}

	msgsJSON, err := bridge.ListPeerMessagesJSON(host.ID, "sess-m1", 20)
	if err != nil {
		t.Fatalf("ListPeerMessagesJSON: %v", err)
	}
	var msgsRes protocol.PeerMessagesResult
	if err := json.Unmarshal([]byte(msgsJSON), &msgsRes); err != nil || len(msgsRes.Messages) != 1 || msgsRes.Messages[0].ID != "pmsg-mob-1" {
		t.Fatalf("unexpected ListPeerMessagesJSON: %s (err=%v)", msgsJSON, err)
	}
}

type snapshotUpdateRecord struct {
	Revision  int64
	Immediate bool
	At        time.Time
}

type captureSnapshotListener struct {
	mu      sync.Mutex
	updates []snapshotUpdateRecord
}

func (l *captureSnapshotListener) OnSnapshotUpdated(revision int64, immediate bool) {
	l.mu.Lock()
	l.updates = append(l.updates, snapshotUpdateRecord{
		Revision:  revision,
		Immediate: immediate,
		At:        time.Now(),
	})
	l.mu.Unlock()
}

func (l *captureSnapshotListener) snapshot() []snapshotUpdateRecord {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]snapshotUpdateRecord(nil), l.updates...)
}

func (l *captureSnapshotListener) reset() {
	l.mu.Lock()
	l.updates = nil
	l.mu.Unlock()
}

type capturePTYListener struct {
	mu     sync.Mutex
	output map[string][]byte
	closed map[string]string
	exitCh chan string
}

func newCapturePTYListener() *capturePTYListener {
	return &capturePTYListener{
		output: make(map[string][]byte),
		closed: make(map[string]string),
		exitCh: make(chan string, 16),
	}
}

func (l *capturePTYListener) OnPTYOutput(ptyID string, data []byte) {
	l.mu.Lock()
	l.output[ptyID] = append(l.output[ptyID], data...)
	l.mu.Unlock()
}

func (l *capturePTYListener) OnPTYClosed(ptyID string, errMsg string) {
	l.mu.Lock()
	l.closed[ptyID] = errMsg
	l.mu.Unlock()
	select {
	case l.exitCh <- ptyID:
	default:
	}
}

func TestMobileBridgeExpandedFacadeAndPureRules(t *testing.T) {
	relaySrv, relayID := newMockRelayServer(t)
	relayURL := relaySrv.URL()
	_, pinnedFP, err := transport.EnsureTLSIdentity(t.TempDir())
	if err != nil {
		t.Fatalf("EnsureTLSIdentity: %v", err)
	}
	pm := transport.NewPairingManager(transport.PairingConfig{
		HostID:                "host-exp",
		HostName:              "exp-box",
		WSSURL:                "wss://127.0.0.1:49280/ws",
		CertFingerprintSHA256: pinnedFP,
		Relay: &protocol.RelayEndpoint{
			RelayURL:            relayURL,
			RouteID:             relayID.RouteID,
			HostPublicKeyX25519: relayID.PublicKeyX25519,
		},
		DaemonVersion: "0.2.0",
	}, nil)
	seedBundle, err := pm.CreateBundle(context.Background())
	if err != nil {
		t.Fatalf("CreateBundle: %v", err)
	}
	seedPair, err := pm.Exchange(context.Background(), protocol.PairExchangeRequest{
		ClientName:            "phone-old",
		ClientPlatform:        "android",
		OneTimeCode:           seedBundle.OneTimeCode,
		CertFingerprintSHA256: pinnedFP,
	})
	if err != nil {
		t.Fatalf("Exchange: %v", err)
	}
	seedClients, err := pm.ListPairedClients(context.Background())
	if err != nil || len(seedClients) == 0 {
		t.Fatalf("expected seeded paired client: len=%d err=%v", len(seedClients), err)
	}
	seedClientID := seedClients[0].ID

	now := time.Now().UTC().Truncate(time.Millisecond)
	var (
		mu              sync.Mutex
		appliedHunk     string
		revertedHunk    string
		removedProjID   string
		revokedClientID string
		lastCreateSess  protocol.CreateSessionParams
		lastSetHarness  protocol.SetSessionHarnessParams
		lastSetModel    map[string]any
		lastQueueID     string
		lastDequeuedID  string
		lastPlanSteps   []protocol.PlanStep
		lastStartParams map[string]any
		lastSteerParams map[string]any
		emptyLists      atomic.Bool
	)

	serveHostStream := func(ctx context.Context, stream transport.Stream) {
		for {
			raw, err := stream.ReadFrame(ctx)
			if err != nil {
				return
			}
			var req protocol.Request
			if err := json.Unmarshal(raw, &req); err != nil || req.ID == nil {
				continue
			}
			var resp *protocol.Response
			switch req.Method {
			case protocol.MethodAuthHandshake:
				resp, _ = protocol.NewResponse(*req.ID, protocol.AuthHandshakeResponse{
					HostID:        "host-exp",
					HostName:      "exp-box",
					DaemonVersion: "0.2.0",
					SchemaVersion: protocol.SchemaVersion,
					CurrentSeq:    0,
					ZeroTelemetry: true,
				})
			case protocol.MethodEventsSubscribe:
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})
			case protocol.MethodProjectList:
				resp, _ = protocol.NewResponse(*req.ID, []protocol.Project{{
					ID:            "proj-exp",
					HostID:        "host-exp",
					Name:          "skein-exp",
					RootPath:      "/srv/exp",
					DefaultBranch: "main",
				}})
			case protocol.MethodProjectOpen:
				var p struct {
					RootPath string `json:"root_path"`
					Name     string `json:"name"`
				}
				_ = json.Unmarshal(req.Params, &p)
				resp, _ = protocol.NewResponse(*req.ID, protocol.Project{
					ID:            "proj-opened",
					HostID:        "host-exp",
					Name:          p.Name,
					RootPath:      p.RootPath,
					DefaultBranch: "main",
				})
			case protocol.MethodProjectRemove:
				var p struct {
					ProjectID string `json:"project_id"`
				}
				_ = json.Unmarshal(req.Params, &p)
				mu.Lock()
				removedProjID = p.ProjectID
				mu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})
			case protocol.MethodProjectReorder:
				var p protocol.ProjectReorderParams
				_ = json.Unmarshal(req.Params, &p)
				ordered := make([]protocol.Project, 0, len(p.ProjectIDs))
				for idx, id := range p.ProjectIDs {
					ordered = append(ordered, protocol.Project{
						ID:            id,
						HostID:        "host-exp",
						Name:          id,
						RootPath:      "/srv/" + id,
						DefaultBranch: "main",
						SortOrder:     idx + 1,
					})
				}
				resp, _ = protocol.NewResponse(*req.ID, ordered)
			case protocol.MethodProjectBrowseDirs:
				resp, _ = protocol.NewResponse(*req.ID, protocol.BrowseProjectDirsResult{
					Path:       "/srv",
					ParentPath: "/",
					PathSep:    "/",
					HomePath:   "/home/dev",
					Roots: []protocol.ProjectBrowseRoot{
						{Label: "Home", Path: "/home/dev", Kind: protocol.ProjectBrowseRootHome},
						{Label: "/", Path: "/", Kind: protocol.ProjectBrowseRootSystem},
					},
					Entries: []protocol.ProjectDirEntry{
						{Name: "skein", Path: "/srv/skein", IsGit: true},
						{Name: "docs", Path: "/srv/docs"},
					},
				})
			case protocol.MethodWorktreeList:
				resp, _ = protocol.NewResponse(*req.ID, []protocol.WorktreeInfo{{
					ID:        "wt-exp-1",
					ProjectID: "proj-exp",
					Name:      "main",
					Path:      "/srv/exp",
					Branch:    "main",
					IsMain:    true,
				}})
			case protocol.MethodWorktreeBranches:
				if emptyLists.Load() {
					resp, _ = protocol.NewResponse(*req.ID, nil)
				} else {
					resp, _ = protocol.NewResponse(*req.ID, []protocol.BranchRef{
						{Name: "main", Current: true, IsDefault: true, WorktreeID: "wt-exp-1"},
						{Name: "feat/android", WorktreeID: ""},
					})
				}
			case protocol.MethodWorktreeFiles:
				var p protocol.ListWorktreeFilesParams
				_ = json.Unmarshal(req.Params, &p)
				resp, _ = protocol.NewResponse(*req.ID, protocol.ListWorktreeFilesResult{
					WorktreeID: p.WorktreeID,
					Files:      []string{"pkg/mobile/bridge.go", "pkg/protocol/patch.go"},
				})
			case protocol.MethodWorktreeDiff:
				var p struct {
					WorktreeID string `json:"worktree_id"`
				}
				_ = json.Unmarshal(req.Params, &p)
				resp, _ = protocol.NewResponse(*req.ID, protocol.DiffUpdatedPayload{
					WorktreeID:     p.WorktreeID,
					Patch:          "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1 +1,2 @@\n package a\n+// added\n",
					TotalAdditions: 1,
				})
			case protocol.MethodWorktreeApplyHunk:
				var p struct {
					Patch string `json:"patch"`
				}
				_ = json.Unmarshal(req.Params, &p)
				mu.Lock()
				appliedHunk = p.Patch
				mu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})
			case protocol.MethodWorktreeRevertHunk:
				var p struct {
					Patch string `json:"patch"`
				}
				_ = json.Unmarshal(req.Params, &p)
				mu.Lock()
				revertedHunk = p.Patch
				mu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})
			case protocol.MethodSessionList:
				if emptyLists.Load() {
					resp, _ = protocol.NewResponse(*req.ID, nil)
				} else {
					var p struct {
						IncludeArchived bool `json:"include_archived"`
					}
					_ = json.Unmarshal(req.Params, &p)
					list := []protocol.Session{{
						ID:         "sess-exp-1",
						ProjectID:  "proj-exp",
						WorktreeID: "wt-exp-1",
						HostID:     "host-exp",
						Title:      "Active Exp",
						Harness:    protocol.HarnessAntigravity,
						Status:     protocol.SessionIdle,
					}}
					if p.IncludeArchived {
						list = append(list, protocol.Session{
							ID:        "sess-exp-archived",
							ProjectID: "proj-exp",
							HostID:    "host-exp",
							Title:     "Archived Exp",
							Status:    protocol.SessionStopped,
						})
					}
					resp, _ = protocol.NewResponse(*req.ID, list)
				}
			case protocol.MethodSessionGet:
				var p struct {
					SessionID string `json:"session_id"`
				}
				_ = json.Unmarshal(req.Params, &p)
				resp, _ = protocol.NewResponse(*req.ID, protocol.Session{
					ID:        p.SessionID,
					ProjectID: "proj-exp",
					HostID:    "host-exp",
					Title:     "Fetched Session",
					Status:    protocol.SessionIdle,
				})
			case protocol.MethodSessionCreate:
				var p protocol.CreateSessionParams
				_ = json.Unmarshal(req.Params, &p)
				mu.Lock()
				lastCreateSess = p
				mu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, protocol.Session{
					ID:              "sess-created-params",
					ProjectID:       p.ProjectID,
					WorktreeID:      "wt-created",
					HostID:          "host-exp",
					Title:           p.Title,
					Harness:         p.Harness,
					Model:           p.Model,
					ReasoningEffort: p.ReasoningEffort,
					AccessMode:      p.AccessMode,
					Status:          protocol.SessionIdle,
				})
			case protocol.MethodSessionSetHarness:
				var p protocol.SetSessionHarnessParams
				_ = json.Unmarshal(req.Params, &p)
				mu.Lock()
				lastSetHarness = p
				mu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, protocol.Session{
					ID:              p.SessionID,
					HostID:          "host-exp",
					Harness:         p.Harness,
					Model:           p.Model,
					ReasoningEffort: p.ReasoningEffort,
					Status:          protocol.SessionIdle,
				})
			case protocol.MethodSessionSetModel:
				var p map[string]any
				_ = json.Unmarshal(req.Params, &p)
				mu.Lock()
				lastSetModel = p
				mu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})
			case protocol.MethodSessionCommands:
				if emptyLists.Load() {
					resp, _ = protocol.NewResponse(*req.ID, nil)
				} else {
					resp, _ = protocol.NewResponse(*req.ID, []protocol.SlashCommand{
						{Name: "/plan", Description: "Draft plan", Source: "agent"},
					})
				}
			case protocol.MethodHarnessRefreshModels:
				if emptyLists.Load() {
					resp, _ = protocol.NewResponse(*req.ID, nil)
				} else {
					resp, _ = protocol.NewResponse(*req.ID, []protocol.HarnessInfo{
						{
							Kind:        protocol.HarnessCodex,
							DisplayName: "Codex",
							Available:   true,
							Models:      []protocol.ModelInfo{{ID: "gpt-5", Efforts: []string{"low", "high"}}},
						},
					})
				}
			case protocol.MethodTurnStart:
				var p map[string]any
				_ = json.Unmarshal(req.Params, &p)
				mu.Lock()
				lastStartParams = p
				mu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})
			case protocol.MethodTurnSteer:
				var p map[string]any
				_ = json.Unmarshal(req.Params, &p)
				mu.Lock()
				lastSteerParams = p
				mu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})
			case protocol.MethodTurnQueue:
				var p protocol.QueueTurnParams
				_ = json.Unmarshal(req.Params, &p)
				mu.Lock()
				lastQueueID = "q-exp-1"
				mu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, protocol.QueueTurnResult{
					QueueID:   "q-exp-1",
					SessionID: p.SessionID,
					Position:  1,
				})
			case protocol.MethodTurnDequeue:
				var p protocol.DequeueTurnParams
				_ = json.Unmarshal(req.Params, &p)
				mu.Lock()
				lastDequeuedID = p.QueueID
				mu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})
			case protocol.MethodPlanUpdate:
				var p protocol.UpdatePlanParams
				_ = json.Unmarshal(req.Params, &p)
				mu.Lock()
				lastPlanSteps = append([]protocol.PlanStep(nil), p.Steps...)
				mu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, protocol.PlanUpdatedPayload{Steps: p.Steps})
			case protocol.MethodApprovalList:
				resp, _ = protocol.NewResponse(*req.ID, []protocol.ApprovalRequest{{
					ApprovalID: "appr-exp-1",
					SessionID:  "sess-exp-1",
					Kind:       protocol.ApprovalCommand,
					Command:    "go test ./...",
					Options:    []protocol.ApprovalDecision{protocol.DecisionApproveOnce, protocol.DecisionDeny},
					CreatedAt:  now,
				}})
			case protocol.MethodPeerPolicyGet:
				resp, _ = protocol.NewResponse(*req.ID, protocol.PeerPolicyGetResult{
					Policy: protocol.DefaultPeerPolicy(),
				})
			case protocol.MethodPeerList:
				resp, _ = protocol.NewResponse(*req.ID, protocol.PeerListResult{
					ProjectID: "proj-exp",
					Peers:     []protocol.PeerPresence{{SessionID: "sess-exp-1", ProjectID: "proj-exp", Status: protocol.SessionIdle}},
					Policy:    protocol.DefaultPeerPolicy(),
				})
			case protocol.MethodPeerMessages:
				resp, _ = protocol.NewResponse(*req.ID, protocol.PeerMessagesResult{
					Messages: []protocol.PeerMessage{{
						ID:            "pmsg-exp-1",
						ProjectID:     "proj-exp",
						FromSessionID: "sess-exp-2",
						ToSessionID:   "sess-exp-1",
						Kind:          protocol.PeerMsgInfo,
						Body:          "hello peer",
						CreatedAt:     now,
					}},
					UnreadCount: 1,
				})
			case client.MethodAuthPairInvite:
				b, _ := pm.CreateBundle(ctx)
				resp, _ = protocol.NewResponse(*req.ID, b)
			case client.MethodAuthPairedList:
				if emptyLists.Load() {
					resp, _ = protocol.NewResponse(*req.ID, nil)
				} else {
					clients, _ := pm.ListPairedClients(ctx)
					resp, _ = protocol.NewResponse(*req.ID, clients)
				}
			case client.MethodAuthPairedRevoke:
				var p struct {
					ClientID string `json:"client_id"`
				}
				_ = json.Unmarshal(req.Params, &p)
				mu.Lock()
				revokedClientID = p.ClientID
				mu.Unlock()
				_ = pm.RevokePairedClient(ctx, p.ClientID)
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})
			default:
				resp = protocol.NewErrorResponse(*req.ID, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, req.Method, nil))
			}
			out, _ := json.Marshal(resp)
			_ = stream.WriteFrame(ctx, out)
		}
	}

	startMockRelayHost(t, relaySrv, relayID, serveHostStream)

	bridge := mobile.NewBridge(&captureListener{})
	defer bridge.Close()

	// 1. RegisterHostJSON with stale initial_seq=99 (exercises cursor reset safety valve on ConnectHost!)
	regSpec, _ := json.Marshal(map[string]any{
		"host": protocol.HostInfo{
			ID:                  "host-exp",
			Name:                "exp-box",
			Mode:                protocol.TransportRelay,
			Address:             relayURL,
			RelayURL:            relayURL,
			RelayRouteID:        relayID.RouteID,
			HostPublicKeyX25519: relayID.PublicKeyX25519,
		},
		"token":       seedPair.AccessToken,
		"initial_seq": 99,
	})
	regOut, err := bridge.RegisterHostJSON(string(regSpec))
	if err != nil || !strings.Contains(regOut, `"id":"host-exp"`) {
		t.Fatalf("RegisterHostJSON: out=%s err=%v", regOut, err)
	}
	if err := bridge.ConnectHost("host-exp"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	stJSON, _ := bridge.HostStateJSON("host-exp")
	if !strings.Contains(stJSON, `"sync_local_seq":0`) {
		t.Fatalf("expected safety valve reset sync_local_seq to 0, got %s", stJSON)
	}

	// 2. HydrateHostWorkspaceJSON
	hydratedSnap, err := bridge.HydrateHostWorkspaceJSON("host-exp")
	if err != nil {
		t.Fatalf("HydrateHostWorkspaceJSON: %v", err)
	}
	for _, want := range []string{"proj-exp", "wt-exp-1", "feat/android", "sess-exp-1", "appr-exp-1", "pmsg-exp-1"} {
		if !strings.Contains(hydratedSnap, want) {
			t.Fatalf("HydrateHostWorkspaceJSON missing %q in snapshot: %s", want, hydratedSnap)
		}
	}

	// 3. OpenProjectParamsJSON & RemoveProject
	openedProj, err := bridge.OpenProjectParamsJSON("host-exp", `{"root_path":"/srv/new","name":"new-repo"}`)
	if err != nil || !strings.Contains(openedProj, `"name":"new-repo"`) {
		t.Fatalf("OpenProjectParamsJSON: out=%s err=%v", openedProj, err)
	}
	if err := bridge.RemoveProject("host-exp", "proj-opened"); err != nil {
		t.Fatalf("RemoveProject: %v", err)
	}
	mu.Lock()
	gotRemovedProj := removedProjID
	mu.Unlock()
	if gotRemovedProj != "proj-opened" {
		t.Fatalf("removedProjID = %q, want proj-opened", gotRemovedProj)
	}

	// 3b. BrowseProjectDirsJSON
	browseRes, err := bridge.BrowseProjectDirsJSON("host-exp", `{"path":"/srv","include_hidden":false}`)
	if err != nil {
		t.Fatalf("BrowseProjectDirsJSON: %v", err)
	}
	if !strings.Contains(browseRes, `"path":"/srv"`) || !strings.Contains(browseRes, `"name":"skein"`) {
		t.Fatalf("unexpected BrowseProjectDirsJSON response: %s", browseRes)
	}

	// 3c. ReorderProjectsJSON (both JSON array and object forms)
	reorderedArr, err := bridge.ReorderProjectsJSON("host-exp", `["proj-b","proj-exp"]`)
	if err != nil || !strings.Contains(reorderedArr, `"id":"proj-b"`) || !strings.Contains(reorderedArr, `"sort_order":1`) {
		t.Fatalf("ReorderProjectsJSON(array): out=%s err=%v", reorderedArr, err)
	}
	reorderedObj, err := bridge.ReorderProjectsJSON("host-exp", `{"project_ids":["proj-exp","proj-b"]}`)
	if err != nil || !strings.Contains(reorderedObj, `"id":"proj-exp"`) || !strings.Contains(reorderedObj, `"sort_order":1`) {
		t.Fatalf("ReorderProjectsJSON(object): out=%s err=%v", reorderedObj, err)
	}

	// 4. ListBranchesJSON, ListWorktreeFilesJSON, ApplyHunk, RevertHunk
	branchesJSON, err := bridge.ListBranchesJSON("host-exp", "proj-exp")
	if err != nil || !strings.Contains(branchesJSON, "feat/android") {
		t.Fatalf("ListBranchesJSON: %s err=%v", branchesJSON, err)
	}
	filesJSON, err := bridge.ListWorktreeFilesJSON("host-exp", "wt-exp-1", "bridge", 20)
	if err != nil || !strings.Contains(filesJSON, "pkg/mobile/bridge.go") {
		t.Fatalf("ListWorktreeFilesJSON: %s err=%v", filesJSON, err)
	}
	sampleHunk := "--- a/a.go\n+++ b/a.go\n@@ -1 +1,2 @@\n package a\n+// hi\n"
	if err := bridge.ApplyHunk("host-exp", "wt-exp-1", sampleHunk); err != nil {
		t.Fatalf("ApplyHunk: %v", err)
	}
	if err := bridge.RevertHunk("host-exp", "wt-exp-1", sampleHunk); err != nil {
		t.Fatalf("RevertHunk: %v", err)
	}
	mu.Lock()
	if appliedHunk != sampleHunk || revertedHunk != sampleHunk {
		mu.Unlock()
		t.Fatalf("hunk mismatch: applied=%q reverted=%q", appliedHunk, revertedHunk)
	}
	mu.Unlock()

	// 5. Session params, commands, harness refresh
	sessListJSON, err := bridge.ListSessionsParamsJSON("host-exp", `{"project_id":"proj-exp","include_archived":true}`)
	if err != nil || !strings.Contains(sessListJSON, "sess-exp-archived") {
		t.Fatalf("ListSessionsParamsJSON: %s err=%v", sessListJSON, err)
	}
	gotSessJSON, err := bridge.GetSessionJSON("host-exp", "sess-exp-1")
	if err != nil || !strings.Contains(gotSessJSON, "Fetched Session") {
		t.Fatalf("GetSessionJSON: %s err=%v", gotSessJSON, err)
	}
	createdSessJSON, err := bridge.CreateSessionParamsJSON("host-exp", `{"project_id":"proj-exp","create_worktree":true,"worktree_branch":"feat/s1","base_branch":"main","title":"Effort Thread","harness":"codex","model":"gpt-5","reasoning_effort":"high","access_mode":"auto_edit"}`)
	if err != nil || !strings.Contains(createdSessJSON, `"reasoning_effort":"high"`) {
		t.Fatalf("CreateSessionParamsJSON: %s err=%v", createdSessJSON, err)
	}
	mu.Lock()
	if lastCreateSess.WorktreeBranch != "feat/s1" || lastCreateSess.BaseBranch != "main" || lastCreateSess.ReasoningEffort != "high" {
		mu.Unlock()
		t.Fatalf("unexpected CreateSessionParams: %+v", lastCreateSess)
	}
	mu.Unlock()

	switchedHarnessJSON, err := bridge.SetSessionHarnessParamsJSON("host-exp", `{"session_id":"sess-exp-1","harness":"codex","model":"gpt-5","reasoning_effort":"medium"}`)
	if err != nil || !strings.Contains(switchedHarnessJSON, `"reasoning_effort":"medium"`) {
		t.Fatalf("SetSessionHarnessParamsJSON: %s err=%v", switchedHarnessJSON, err)
	}
	if err := bridge.SetSessionModelParamsJSON("host-exp", `{"session_id":"sess-exp-1","model":"gpt-5-mini","reasoning_effort":"low"}`); err != nil {
		t.Fatalf("SetSessionModelParamsJSON: %v", err)
	}
	mu.Lock()
	if lastSetHarness.ReasoningEffort != "medium" || lastSetModel["reasoning_effort"] != "low" {
		mu.Unlock()
		t.Fatalf("unexpected effort params: harness=%+v model=%+v", lastSetHarness, lastSetModel)
	}
	mu.Unlock()

	cmdsJSON, err := bridge.ListSessionCommandsJSON("host-exp", "sess-exp-1")
	if err != nil || !strings.Contains(cmdsJSON, "/plan") {
		t.Fatalf("ListSessionCommandsJSON: %s err=%v", cmdsJSON, err)
	}
	refreshedJSON, err := bridge.RefreshHarnessModelsJSON("host-exp", "codex", true)
	if err != nil || !strings.Contains(refreshedJSON, "gpt-5") {
		t.Fatalf("RefreshHarnessModelsJSON: %s err=%v", refreshedJSON, err)
	}

	// 6. StartTurnParamsJSON, SteerTurnParamsJSON, QueueTurnJSON, DequeueTurn, UpdatePlanJSON
	startID, err := bridge.StartTurnParamsJSON("host-exp", `{"session_id":"sess-exp-1","prompt":"check @bridge.go","attachments":[{"kind":"file","path":"pkg/mobile/bridge.go"}],"client_msg_id":"cmsg-start-1"}`)
	if err != nil || startID != "cmsg-start-1" {
		t.Fatalf("StartTurnParamsJSON: id=%q err=%v", startID, err)
	}
	steerID, err := bridge.SteerTurnParamsJSON("host-exp", `{"session_id":"sess-exp-1","turn_id":"t-1","instruction":"fix line 10","annotations":[{"id":"a1","file_path":"a.go","side":"new","line":10,"comment":"nil check"}],"client_msg_id":"cmsg-steer-1"}`)
	if err != nil || steerID != "cmsg-steer-1" {
		t.Fatalf("SteerTurnParamsJSON: id=%q err=%v", steerID, err)
	}
	mu.Lock()
	if lastStartParams["client_msg_id"] != "cmsg-start-1" || lastSteerParams["client_msg_id"] != "cmsg-steer-1" {
		mu.Unlock()
		t.Fatalf("unexpected start/steer params: start=%+v steer=%+v", lastStartParams, lastSteerParams)
	}
	mu.Unlock()

	queueJSON, err := bridge.QueueTurnJSON("host-exp", `{"session_id":"sess-exp-1","prompt":"follow up"}`)
	if err != nil || !strings.Contains(queueJSON, `"queue_id":"q-exp-1"`) {
		t.Fatalf("QueueTurnJSON: %s err=%v", queueJSON, err)
	}
	if err := bridge.DequeueTurn("host-exp", "sess-exp-1", "q-exp-1"); err != nil {
		t.Fatalf("DequeueTurn: %v", err)
	}
	if err := bridge.UpdatePlanJSON("host-exp", `{"session_id":"sess-exp-1","steps":[{"id":"s1","title":"Step 1","status":"done"}],"send_to_agent":true}`); err != nil {
		t.Fatalf("UpdatePlanJSON: %v", err)
	}
	mu.Lock()
	if lastQueueID != "q-exp-1" || lastDequeuedID != "q-exp-1" || len(lastPlanSteps) != 1 {
		mu.Unlock()
		t.Fatalf("unexpected queue/plan state: q=%q dq=%q steps=%+v", lastQueueID, lastDequeuedID, lastPlanSteps)
	}
	mu.Unlock()

	// 7. Peer messages params, RefreshHostPeers, Pairing invite/list/revoke
	peerMsgsJSON, err := bridge.ListPeerMessagesParamsJSON("host-exp", `{"project_id":"proj-exp","unread_only":true,"limit":25}`)
	if err != nil || !strings.Contains(peerMsgsJSON, "pmsg-exp-1") {
		t.Fatalf("ListPeerMessagesParamsJSON: %s err=%v", peerMsgsJSON, err)
	}
	if err := bridge.RefreshHostPeers("host-exp"); err != nil {
		t.Fatalf("RefreshHostPeers: %v", err)
	}
	if err := bridge.RefreshHostPeers("host-nonexistent"); err == nil {
		t.Fatal("expected RefreshHostPeers error for unknown host")
	}
	inviteJSON, err := bridge.CreatePairInviteJSON("host-exp")
	if err != nil || !strings.Contains(inviteJSON, `"one_time_code"`) {
		t.Fatalf("CreatePairInviteJSON: %s err=%v", inviteJSON, err)
	}
	pairedJSON, err := bridge.ListPairedClientsJSON("host-exp")
	if err != nil || !strings.Contains(pairedJSON, seedClientID) {
		t.Fatalf("ListPairedClientsJSON: %s err=%v", pairedJSON, err)
	}
	if err := bridge.RevokePairedClient("host-exp", seedClientID); err != nil {
		t.Fatalf("RevokePairedClient: %v", err)
	}
	mu.Lock()
	gotRevoked := revokedClientID
	mu.Unlock()
	if gotRevoked != seedClientID {
		t.Fatalf("revokedClientID = %q, want %q", gotRevoked, seedClientID)
	}

	// 8. Pure rule helpers
	boundaryJSON, err := bridge.ClassifyApprovalBoundaryJSON(`{"kind":"command","command":"git reset --hard HEAD"}`, "/srv/exp")
	if err != nil || boundaryJSON != `{"boundary":"destructive_git"}` {
		t.Fatalf("ClassifyApprovalBoundaryJSON(git reset): %s err=%v", boundaryJSON, err)
	}
	boundaryWS, err := bridge.ClassifyApprovalBoundaryJSON(`{"kind":"file_edit","file_path":"pkg/mobile/bridge.go"}`, "/srv/exp")
	if err != nil || boundaryWS != `{"boundary":"workspace_write"}` {
		t.Fatalf("ClassifyApprovalBoundaryJSON(workspace_write): %s err=%v", boundaryWS, err)
	}

	orderedJSON, err := bridge.OrderDiffFilesJSON(`[{"path":"go.sum","status":"M","additions":500,"deletions":100},{"path":"internal/app.go","status":"M","additions":5,"deletions":1}]`, "smart")
	if err != nil {
		t.Fatalf("OrderDiffFilesJSON: %v", err)
	}
	var ordered []protocol.OrderedDiffFile
	if err := json.Unmarshal([]byte(orderedJSON), &ordered); err != nil || len(ordered) != 2 || ordered[0].Stat.Path != "internal/app.go" {
		t.Fatalf("unexpected OrderDiffFilesJSON: %s err=%v", orderedJSON, err)
	}
	if emptyOrd, err := bridge.OrderDiffFilesJSON(`[]`, "smart"); err != nil || emptyOrd != "[]" {
		t.Fatalf("OrderDiffFilesJSON([]): %q err=%v", emptyOrd, err)
	}

	rawMultiPatch := "diff --git a/foo.go b/foo.go\n--- a/foo.go\n+++ b/foo.go\n@@ -1,2 +1,3 @@\n package foo\n+// h0\n func a() {}\n@@ -10,2 +11,3 @@\n func b() {\n+// h1\n }\n"
	parsedJSON, err := bridge.ParseUnifiedPatchJSON(rawMultiPatch)
	if err != nil {
		t.Fatalf("ParseUnifiedPatchJSON: %v", err)
	}
	var parsedFiles []protocol.ParsedDiffFile
	if err := json.Unmarshal([]byte(parsedJSON), &parsedFiles); err != nil || len(parsedFiles) != 1 || len(parsedFiles[0].Hunks) != 2 {
		t.Fatalf("unexpected ParseUnifiedPatchJSON: %s err=%v", parsedJSON, err)
	}
	file0JSON, _ := json.Marshal(parsedFiles[0])
	hunk1Patch, err := bridge.FormatSingleHunkPatchJSON(string(file0JSON), 1)
	if err != nil || !strings.Contains(hunk1Patch, "+// h1\n") || strings.Contains(hunk1Patch, "+// h0\n") {
		t.Fatalf("FormatSingleHunkPatchJSON(1): %q err=%v", hunk1Patch, err)
	}
	if _, err := bridge.FormatSingleHunkPatchJSON(string(file0JSON), 9); err == nil {
		t.Fatal("expected error for out-of-range hunkIndex")
	}
	if emptyParsed, err := bridge.ParseUnifiedPatchJSON(""); err != nil || emptyParsed != "[]" {
		t.Fatalf("ParseUnifiedPatchJSON(\"\"): %q err=%v", emptyParsed, err)
	}

	// 9. Empty array serialization (`[]`, never `null`)
	emptyLists.Store(true)
	for name, call := range map[string]func() (string, error){
		"ListBranchesJSON":         func() (string, error) { return bridge.ListBranchesJSON("host-exp", "proj-exp") },
		"ListSessionsParamsJSON":   func() (string, error) { return bridge.ListSessionsParamsJSON("host-exp", `{}`) },
		"ListSessionCommandsJSON":  func() (string, error) { return bridge.ListSessionCommandsJSON("host-exp", "sess-exp-1") },
		"RefreshHarnessModelsJSON": func() (string, error) { return bridge.RefreshHarnessModelsJSON("host-exp", "", false) },
		"ListPairedClientsJSON":    func() (string, error) { return bridge.ListPairedClientsJSON("host-exp") },
	} {
		out, err := call()
		if err != nil || out != "[]" {
			t.Fatalf("%s(empty) = %q, err=%v; want \"[]\"", name, out, err)
		}
	}
}

func TestMobileBridgeSnapshotCoalescerDualSpeed(t *testing.T) {
	relaySrv, relayID := newMockRelayServer(t)
	relayURL := relaySrv.URL()

	var (
		streamMu   sync.Mutex
		hostStream transport.Stream
		seqCounter atomic.Uint64
	)

	pushNotif := func(method string, payload any) {
		streamMu.Lock()
		st := hostStream
		streamMu.Unlock()
		if st == nil {
			t.Fatalf("hostStream not connected")
		}
		n, err := protocol.NewNotification(method, payload)
		if err != nil {
			t.Fatalf("NewNotification: %v", err)
		}
		raw, _ := json.Marshal(n)
		if err := st.WriteFrame(context.Background(), raw); err != nil {
			t.Fatalf("WriteFrame(%s): %v", method, err)
		}
	}
	pushEvent := func(typ protocol.EventType, payload any) {
		seq := seqCounter.Add(1)
		env, err := protocol.NewEventEnvelope(seq, seq, "sess-coal", "turn-1", time.Now().UTC(), typ, payload)
		if err != nil {
			t.Fatalf("NewEventEnvelope: %v", err)
		}
		pushNotif(protocol.NotifyEvent, *env)
	}

	serveHostStream := func(ctx context.Context, stream transport.Stream) {
		streamMu.Lock()
		hostStream = stream
		streamMu.Unlock()
		for {
			raw, err := stream.ReadFrame(ctx)
			if err != nil {
				return
			}
			var req protocol.Request
			if err := json.Unmarshal(raw, &req); err != nil || req.ID == nil {
				continue
			}
			var resp *protocol.Response
			switch req.Method {
			case protocol.MethodAuthHandshake:
				resp, _ = protocol.NewResponse(*req.ID, protocol.AuthHandshakeResponse{
					HostID:        "host-coal",
					HostName:      "coal-box",
					DaemonVersion: "0.2.0",
					SchemaVersion: protocol.SchemaVersion,
					CurrentSeq:    0,
					ZeroTelemetry: true,
				})
			case protocol.MethodEventsSubscribe:
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})
			default:
				resp = protocol.NewErrorResponse(*req.ID, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, req.Method, nil))
			}
			out, _ := json.Marshal(resp)
			_ = stream.WriteFrame(ctx, out)
		}
	}

	startMockRelayHost(t, relaySrv, relayID, serveHostStream)

	// Pass nil EventListener to also verify SnapshotListener works independently of EventListener.
	bridge := mobile.NewBridge(nil)
	snapListener := &captureSnapshotListener{}
	bridge.SetSnapshotListener(snapListener)
	defer bridge.Close()

	host := protocol.HostInfo{
		ID:                  "host-coal",
		Name:                "coal-box",
		Mode:                protocol.TransportRelay,
		Address:             relayURL,
		RelayURL:            relayURL,
		RelayRouteID:        relayID.RouteID,
		HostPublicKeyX25519: relayID.PublicKeyX25519,
	}
	hostBytes, _ := json.Marshal(host)
	if err := bridge.AddLocalOrSSHHostJSON(string(hostBytes), "tok-coal"); err != nil {
		t.Fatalf("AddLocalOrSSHHostJSON: %v", err)
	}
	if err := bridge.ConnectHost("host-coal"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	// Wait for connect phase callbacks to settle before testing streaming burst.
	time.Sleep(30 * time.Millisecond)
	snapListener.reset()

	// 1. High-frequency burst of 12 streaming delta events must coalesce into <= 2
	// trailing-edge callbacks with immediate == false.
	for i := 0; i < 12; i++ {
		switch i % 3 {
		case 0:
			pushEvent(protocol.EventMessageDelta, protocol.MessageDeltaPayload{
				MessageID: "m1",
				Role:      protocol.RoleAssistant,
				Delta:     "tok ",
			})
		case 1:
			pushEvent(protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
				ThoughtID: "th1",
				Delta:     "think ",
			})
		case 2:
			pushEvent(protocol.EventToolCallUpdated, protocol.ToolCallUpdatePayload{
				ToolCallID:  "tc1",
				Status:      "running",
				OutputDelta: "line\n",
			})
		}
	}

	waitDeadline := time.Now().Add(500 * time.Millisecond)
	for len(snapListener.snapshot()) == 0 && time.Now().Before(waitDeadline) {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(70 * time.Millisecond) // allow any extra timers to flush if bug exists

	burstUpdates := snapListener.snapshot()
	if len(burstUpdates) == 0 || len(burstUpdates) > 2 {
		t.Fatalf("expected 12 streaming deltas coalesced into 1-2 updates, got %d: %+v", len(burstUpdates), burstUpdates)
	}
	for i, u := range burstUpdates {
		if u.Immediate {
			t.Fatalf("expected coalesced streaming update[%d] immediate=false, got %+v", i, u)
		}
		if i > 0 && u.Revision <= burstUpdates[i-1].Revision {
			t.Fatalf("expected strictly monotonic revisions, got %+v", burstUpdates)
		}
	}

	// 2. Streaming delta followed immediately by critical approval.requested must cancel
	// the pending 50ms timer and deliver immediate == true without a stale trailing false callback.
	snapListener.reset()
	pushEvent(protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "m1",
		Role:      protocol.RoleAssistant,
		Delta:     "before-approval",
	})
	time.Sleep(5 * time.Millisecond)
	pushEvent(protocol.EventApprovalRequested, protocol.ApprovalRequest{
		ApprovalID: "appr-fast",
		SessionID:  "sess-coal",
		Kind:       protocol.ApprovalCommand,
		Command:    "rm -rf /tmp/x",
		Options:    []protocol.ApprovalDecision{protocol.DecisionApproveOnce, protocol.DecisionDeny},
	})

	waitDeadline = time.Now().Add(500 * time.Millisecond)
	for len(snapListener.snapshot()) == 0 && time.Now().Before(waitDeadline) {
		time.Sleep(5 * time.Millisecond)
	}
	// Sleep past the 50ms window to confirm the canceled timer does NOT fire later.
	time.Sleep(80 * time.Millisecond)

	critUpdates := snapListener.snapshot()
	if len(critUpdates) != 1 || !critUpdates[0].Immediate {
		t.Fatalf("expected exactly 1 immediate=true update cancelling pending timer, got %+v", critUpdates)
	}

	// 3. Non-OnEvent projection update (harnesses.updated push notification) must flush immediately.
	snapListener.reset()
	pushNotif(protocol.NotifyHarnessesUpdated, protocol.HarnessesUpdatedPayload{
		Harnesses: []protocol.HarnessInfo{
			{Kind: protocol.HarnessAntigravity, DisplayName: "Antigravity", Available: true},
		},
	})
	waitDeadline = time.Now().Add(500 * time.Millisecond)
	for len(snapListener.snapshot()) == 0 && time.Now().Before(waitDeadline) {
		time.Sleep(5 * time.Millisecond)
	}
	harnessUpdates := snapListener.snapshot()
	if len(harnessUpdates) == 0 || !harnessUpdates[0].Immediate {
		t.Fatalf("expected immediate=true update on harnesses.updated, got %+v", harnessUpdates)
	}

	// Verify Bridge.Close() is idempotent and cleanly stops the coalescer.
	if err := bridge.Close(); err != nil {
		t.Fatalf("bridge.Close(): %v", err)
	}
	if err := bridge.Close(); err != nil {
		t.Fatalf("second bridge.Close(): %v", err)
	}
}

func TestMobileBridgeFourChannelPTYLifecycle(t *testing.T) {
	relaySrv, relayID := newMockRelayServer(t)
	relayURL := relaySrv.URL()

	var (
		ptyCounter atomic.Int64
		resizeCols atomic.Uint32
		resizeRows atomic.Uint32
		mu         sync.Mutex
		closedIDs  = map[string]bool{}
	)

	serveHostStream := func(ctx context.Context, stream transport.Stream) {
		for {
			raw, err := stream.ReadFrame(ctx)
			if err != nil {
				return
			}
			var req protocol.Request
			if err := json.Unmarshal(raw, &req); err != nil {
				continue
			}
			// Handle RPC notification pty.input (echo back via pty.output!)
			if req.ID == nil || req.ID.IsZero() {
				if req.Method == "pty.input" {
					var frame struct {
						PTYID string `json:"pty_id"`
						Data  string `json:"data"`
					}
					if json.Unmarshal(req.Params, &frame) == nil {
						decoded, _ := base64.StdEncoding.DecodeString(frame.Data)
						echo := append([]byte("echo:"), decoded...)
						notif, _ := protocol.NewNotification("pty.output", map[string]any{
							"pty_id": frame.PTYID,
							"data":   base64.StdEncoding.EncodeToString(echo),
						})
						out, _ := json.Marshal(notif)
						_ = stream.WriteFrame(ctx, out)
					}
				}
				continue
			}

			var resp *protocol.Response
			switch req.Method {
			case protocol.MethodAuthHandshake:
				resp, _ = protocol.NewResponse(*req.ID, protocol.AuthHandshakeResponse{
					HostID:        "host-pty",
					HostName:      "pty-box",
					DaemonVersion: "0.2.0",
					SchemaVersion: protocol.SchemaVersion,
					CurrentSeq:    0,
					ZeroTelemetry: true,
				})
			case protocol.MethodEventsSubscribe:
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})
			case protocol.MethodPTYOpen:
				id := fmt.Sprintf("pty-mob-%d", ptyCounter.Add(1))
				resp, _ = protocol.NewResponse(*req.ID, protocol.PTYOpenResult{
					PTYID: id,
				})
			case protocol.MethodPTYResize:
				var p protocol.PTYResizeParams
				_ = json.Unmarshal(req.Params, &p)
				resizeCols.Store(uint32(p.Cols))
				resizeRows.Store(uint32(p.Rows))
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})
			case protocol.MethodPTYClose:
				var p struct {
					PTYID string `json:"pty_id"`
				}
				_ = json.Unmarshal(req.Params, &p)
				mu.Lock()
				closedIDs[p.PTYID] = true
				mu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})
			default:
				resp = protocol.NewErrorResponse(*req.ID, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, req.Method, nil))
			}
			out, _ := json.Marshal(resp)
			_ = stream.WriteFrame(ctx, out)
		}
	}

	startMockRelayHost(t, relaySrv, relayID, serveHostStream)

	bridge := mobile.NewBridge(&captureListener{})
	ptyListener := newCapturePTYListener()
	bridge.SetPTYListener(ptyListener)

	host := protocol.HostInfo{
		ID:                  "host-pty",
		Name:                "pty-box",
		Mode:                protocol.TransportRelay,
		Address:             relayURL,
		RelayURL:            relayURL,
		RelayRouteID:        relayID.RouteID,
		HostPublicKeyX25519: relayID.PublicKeyX25519,
	}
	hostBytes, _ := json.Marshal(host)
	if err := bridge.AddLocalOrSSHHostJSON(string(hostBytes), "tok-pty"); err != nil {
		t.Fatalf("AddLocalOrSSHHostJSON: %v", err)
	}
	if err := bridge.ConnectHost("host-pty"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	// 1. Open PTY 1 -> Write -> Receive Output -> Resize -> Close
	open1JSON, err := bridge.OpenPTYJSON("host-pty", `{"cwd":"/srv/exp","cols":80,"rows":24}`)
	if err != nil {
		t.Fatalf("OpenPTYJSON(1): %v", err)
	}
	var open1 struct {
		PTYID string `json:"pty_id"`
	}
	if err := json.Unmarshal([]byte(open1JSON), &open1); err != nil || open1.PTYID != "pty-mob-1" {
		t.Fatalf("unexpected OpenPTYJSON(1): %s err=%v", open1JSON, err)
	}

	if err := bridge.WritePTY(open1.PTYID, []byte("ls -la\n")); err != nil {
		t.Fatalf("WritePTY: %v", err)
	}
	waitDeadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(waitDeadline) {
		ptyListener.mu.Lock()
		got := string(ptyListener.output[open1.PTYID])
		ptyListener.mu.Unlock()
		if got == "echo:ls -la\n" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	ptyListener.mu.Lock()
	gotOut := string(ptyListener.output[open1.PTYID])
	ptyListener.mu.Unlock()
	if gotOut != "echo:ls -la\n" {
		t.Fatalf("PTY output = %q, want %q", gotOut, "echo:ls -la\n")
	}

	if err := bridge.ResizePTY(open1.PTYID, 120, 40); err != nil {
		t.Fatalf("ResizePTY: %v", err)
	}
	if resizeCols.Load() != 120 || resizeRows.Load() != 40 {
		t.Fatalf("unexpected resize dimensions: %dx%d", resizeCols.Load(), resizeRows.Load())
	}
	if err := bridge.ResizePTY(open1.PTYID, 0, 24); err == nil {
		t.Fatal("expected error for invalid ResizePTY cols=0")
	}

	if err := bridge.ClosePTY(open1.PTYID); err != nil {
		t.Fatalf("ClosePTY: %v", err)
	}
	select {
	case closedID := <-ptyListener.exitCh:
		if closedID != open1.PTYID {
			t.Fatalf("OnPTYClosed id = %q, want %q", closedID, open1.PTYID)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for OnPTYClosed after ClosePTY")
	}

	// 2. Open PTY 2 and leave it open; Bridge.Close() must close it cleanly.
	open2JSON, err := bridge.OpenPTYJSON("host-pty", `{"cols":80,"rows":24}`)
	if err != nil {
		t.Fatalf("OpenPTYJSON(2): %v", err)
	}
	var open2 struct {
		PTYID string `json:"pty_id"`
	}
	_ = json.Unmarshal([]byte(open2JSON), &open2)
	if open2.PTYID != "pty-mob-2" {
		t.Fatalf("unexpected OpenPTYJSON(2): %s", open2JSON)
	}

	if err := bridge.Close(); err != nil {
		t.Fatalf("bridge.Close() with active PTY: %v", err)
	}

	mu.Lock()
	closed1, closed2 := closedIDs["pty-mob-1"], closedIDs["pty-mob-2"]
	mu.Unlock()
	if !closed1 || !closed2 {
		t.Fatalf("expected both PTYs closed on server, got pty-mob-1=%v pty-mob-2=%v", closed1, closed2)
	}
}

func TestMobileBridgePresenterStatelessHelpers(t *testing.T) {
	bridge := mobile.NewBridge(nil)
	defer bridge.Close()

	// 1. ValidateLinearMergeJSON
	badEmptyJSON, err := bridge.ValidateLinearMergeJSON("squash", "  ", "skein", "Ship presenter")
	if err != nil {
		t.Fatalf("ValidateLinearMergeJSON(empty): %v", err)
	}
	var resEmpty client.MergeValidationResult
	if err := json.Unmarshal([]byte(badEmptyJSON), &resEmpty); err != nil {
		t.Fatalf("unmarshal MergeValidationResult: %v", err)
	}
	if resEmpty.Valid || resEmpty.ErrorCode != client.MergeErrEmpty || resEmpty.DefaultTitle != "feat(skein): Ship presenter" {
		t.Fatalf("unexpected ValidateLinearMergeJSON(empty): %+v", resEmpty)
	}

	badBareJSON, err := bridge.ValidateLinearMergeJSON("squash", "Merge branch 'feat/kmp'", "skein", "Ship presenter")
	if err != nil {
		t.Fatalf("ValidateLinearMergeJSON(bare): %v", err)
	}
	var resBare client.MergeValidationResult
	if err := json.Unmarshal([]byte(badBareJSON), &resBare); err != nil {
		t.Fatalf("unmarshal bare MergeValidationResult: %v", err)
	}
	if resBare.Valid || resBare.ErrorCode != client.MergeErrBareMergeTitle {
		t.Fatalf("unexpected ValidateLinearMergeJSON(bare): %+v", resBare)
	}

	okRebaseJSON, err := bridge.ValidateLinearMergeJSON("rebase_ff", "", "skein", "Ship presenter")
	if err != nil {
		t.Fatalf("ValidateLinearMergeJSON(rebase_ff): %v", err)
	}
	var resRebase client.MergeValidationResult
	if err := json.Unmarshal([]byte(okRebaseJSON), &resRebase); err != nil {
		t.Fatalf("unmarshal rebase MergeValidationResult: %v", err)
	}
	if !resRebase.Valid || resRebase.ErrorCode != "" {
		t.Fatalf("unexpected ValidateLinearMergeJSON(rebase_ff): %+v", resRebase)
	}

	// 2. RankWorktreeFilesJSON
	rankedJSON, err := bridge.RankWorktreeFilesJSON(
		`["internal/client/presenter.go","docs/presenter/guide.md","pkg/mobile/bridge.go"]`,
		`["pkg/mobile/bridge.go"]`,
		"presenter.go",
		5,
	)
	if err != nil {
		t.Fatalf("RankWorktreeFilesJSON: %v", err)
	}
	var ranked []client.RankedFileCandidate
	if err := json.Unmarshal([]byte(rankedJSON), &ranked); err != nil {
		t.Fatalf("unmarshal ranked files: %v", err)
	}
	if len(ranked) != 1 || ranked[0].Path != "internal/client/presenter.go" || ranked[0].Score != 100 {
		t.Fatalf("unexpected RankWorktreeFilesJSON result: %+v", ranked)
	}

	modFirstJSON, err := bridge.RankWorktreeFilesJSON(
		`["internal/client/bridge.go","pkg/mobile/bridge.go"]`,
		`["pkg/mobile/bridge.go"]`,
		"bridge",
		5,
	)
	if err != nil {
		t.Fatalf("RankWorktreeFilesJSON(modFirst): %v", err)
	}
	var modRanked []client.RankedFileCandidate
	if err := json.Unmarshal([]byte(modFirstJSON), &modRanked); err != nil {
		t.Fatalf("unmarshal modFirst: %v", err)
	}
	if len(modRanked) != 2 || modRanked[0].Path != "pkg/mobile/bridge.go" || !modRanked[0].Modified {
		t.Fatalf("expected modified file ranked first, got %+v", modRanked)
	}
	if _, err := bridge.RankWorktreeFilesJSON("{bad json", "[]", "", 5); err == nil {
		t.Fatal("expected error for invalid filesJSON")
	}

	// 3. WindowPlanStepsJSON
	steps := []protocol.PlanStep{
		{ID: "1", Title: "S1", Status: "done"},
		{ID: "2", Title: "S2", Status: "done"},
		{ID: "3", Title: "S3", Status: "done"},
		{ID: "4", Title: "S4", Status: "in_progress"},
		{ID: "5", Title: "S5", Status: "pending"},
		{ID: "6", Title: "S6", Status: "pending"},
		{ID: "7", Title: "S7", Status: "pending"},
	}
	stepsRaw, _ := json.Marshal(steps)
	winJSON, err := bridge.WindowPlanStepsJSON(string(stepsRaw), 0, 0)
	if err != nil {
		t.Fatalf("WindowPlanStepsJSON: %v", err)
	}
	var windowed []protocol.PlanStep
	if err := json.Unmarshal([]byte(winJSON), &windowed); err != nil {
		t.Fatalf("unmarshal windowed plan steps: %v", err)
	}
	if len(windowed) != 3 || windowed[0].ID != "3" || windowed[1].ID != "4" || windowed[2].ID != "5" {
		t.Fatalf("unexpected WindowPlanStepsJSON result: %+v", windowed)
	}
	emptyWinJSON, err := bridge.WindowPlanStepsJSON("", 6, 3)
	if err != nil || emptyWinJSON != "[]" {
		t.Fatalf("expected [] for empty stepsJSON, got %q err=%v", emptyWinJSON, err)
	}
	if _, err := bridge.WindowPlanStepsJSON("{bad", 6, 3); err == nil {
		t.Fatal("expected error for invalid stepsJSON")
	}
}

func TestMobileBridgePresenterSnapshotProjections(t *testing.T) {
	relaySrv, relayID := newMockRelayServer(t)
	relayURL := relaySrv.URL()

	base := time.Date(2026, 12, 6, 18, 0, 0, 0, time.UTC)
	mustEnv := func(seq uint64, sid, turnID string, ts time.Time, typ protocol.EventType, payload any) protocol.EventEnvelope {
		ev, evErr := protocol.NewEventEnvelope(seq, seq, sid, turnID, ts, typ, payload)
		if evErr != nil {
			t.Fatalf("NewEventEnvelope(%s): %v", typ, evErr)
		}
		return *ev
	}

	replayEvents := []protocol.EventEnvelope{
		mustEnv(1, "sess-p1", "", base, protocol.EventSessionCreated, protocol.Session{
			ID: "sess-p1", ProjectID: "proj-p1", WorktreeID: "wt-p1", HostID: "host-pres",
			Title: "Implement Presenter", Harness: protocol.HarnessCodex, Status: protocol.SessionRunning,
			SourceContext: &protocol.SessionSourceContext{Branch: "feat/presenter", WorktreePath: "/srv/skein"},
			CreatedAt:     base, UpdatedAt: base,
		}),
		mustEnv(2, "sess-p1", "t1", base.Add(1*time.Second), protocol.EventTurnStarted, protocol.TurnStartedPayload{
			TurnID: "t1", Prompt: "Build layer 1", Harness: protocol.HarnessCodex,
		}),
		mustEnv(3, "sess-p1", "t1", base.Add(2*time.Second), protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
			MessageID: "a1", Role: protocol.RoleAssistant, Content: "Layer 1 built",
		}),
		mustEnv(4, "sess-p1", "", base.Add(3*time.Second), protocol.EventPeerMessage, protocol.PeerMessage{
			ID: "pm-1", ProjectID: "proj-p1", FromSessionID: "sess-p2", ToSessionID: "sess-p1",
			Kind: protocol.PeerMsgInfo, Body: "Check bridge signatures", DeliveredSeq: 4, CreatedAt: base.Add(3 * time.Second),
		}),
		mustEnv(5, "sess-p1", "t2", base.Add(4*time.Second), protocol.EventTurnStarted, protocol.TurnStartedPayload{
			TurnID: "t2", Prompt: "Now verify mobile bridge", Harness: protocol.HarnessAntigravity,
		}),
		mustEnv(6, "sess-p1", "t2", base.Add(5*time.Second), protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
			ThoughtID: "th2", Delta: "Checking gomobile signatures", Completed: false,
		}),
		mustEnv(7, "sess-p1", "t2", base.Add(6*time.Second), protocol.EventToolCallStarted, protocol.ToolCallPayload{
			ToolCallID: "tc2", Name: "go_test", Kind: "execute", Status: "running",
		}),
		mustEnv(8, "sess-p1", "t2", base.Add(7*time.Second), protocol.EventWorkLogEntry, protocol.WorkLogPayload{
			EntryID: "wl-sub", Kind: "subagent", Title: "Audit worker", Status: "running",
		}),
		mustEnv(9, "sess-p1", "t2", base.Add(8*time.Second), protocol.EventDiffUpdated, protocol.DiffUpdatedPayload{
			WorktreeID: "wt-p1",
			Files:      []protocol.DiffFileStat{{Path: "internal/client/presenter.go", Status: "A", Additions: 300, Deletions: 0}},
		}),
		mustEnv(10, "sess-p1", "t2", base.Add(9*time.Second), protocol.EventPlanUpdated, protocol.PlanUpdatedPayload{
			Steps: []protocol.PlanStep{
				{ID: "1", Title: "Create presenter.go", Status: "done"},
				{ID: "2", Title: "Run tests", Status: "in_progress"},
			},
		}),
		mustEnv(11, "sess-p1", "t2", base.Add(10*time.Second), protocol.EventApprovalRequested, protocol.ApprovalRequest{
			ApprovalID: "ap-p1", SessionID: "sess-p1", TurnID: "t2", Kind: protocol.ApprovalCommand,
			Command: "git push --force origin feat/presenter", CreatedAt: base.Add(10 * time.Second),
			Options: []protocol.ApprovalDecision{protocol.DecisionApproveOnce, protocol.DecisionDeny},
		}),
		mustEnv(12, "sess-p2", "", base.Add(11*time.Second), protocol.EventSessionCreated, protocol.Session{
			ID: "sess-p2", ProjectID: "proj-p1", WorktreeID: "wt-p1", HostID: "host-pres",
			Title: "Background runner", Harness: protocol.HarnessOMP, Status: protocol.SessionRunning,
			CreatedAt: base.Add(11 * time.Second), UpdatedAt: base.Add(11 * time.Second),
		}),
		mustEnv(13, "sess-p3", "", base.Add(12*time.Second), protocol.EventSessionCreated, protocol.Session{
			ID: "sess-p3", ProjectID: "proj-p1", WorktreeID: "wt-p1", HostID: "host-pres",
			Title: "Errored session", Harness: protocol.HarnessOpenCode, Status: protocol.SessionIdle,
			CreatedAt: base.Add(12 * time.Second), UpdatedAt: base.Add(12 * time.Second),
		}),
		mustEnv(14, "sess-p3", "", base.Add(13*time.Second), protocol.EventSessionError, protocol.SessionErrorPayload{
			Error:       *protocol.NewRPCError(protocol.CodeHarnessUnavailable, protocol.ErrHarnessUnavailable, "binary missing", nil),
			Recoverable: false,
		}),
	}

	serveHostStream := func(ctx context.Context, stream transport.Stream) {
		for {
			raw, rErr := stream.ReadFrame(ctx)
			if rErr != nil {
				return
			}
			var req protocol.Request
			if err := json.Unmarshal(raw, &req); err != nil || req.ID == nil {
				continue
			}
			var resp *protocol.Response
			switch req.Method {
			case protocol.MethodAuthHandshake:
				resp, _ = protocol.NewResponse(*req.ID, protocol.AuthHandshakeResponse{
					HostID:        "host-pres",
					HostName:      "pres-box",
					DaemonVersion: "0.2.0",
					SchemaVersion: protocol.SchemaVersion,
					CurrentSeq:    14,
					ZeroTelemetry: true,
				})
			case protocol.MethodEventsReplay:
				resp, _ = protocol.NewResponse(*req.ID, protocol.ReplayEventsResult{
					Events:     replayEvents,
					CurrentSeq: 14,
					HasMore:    false,
				})
			case protocol.MethodEventsSubscribe:
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})
			case protocol.MethodProjectList:
				resp, _ = protocol.NewResponse(*req.ID, []protocol.Project{
					{ID: "proj-p1", HostID: "host-pres", Name: "skein", RootPath: "/srv/skein", DefaultBranch: "main"},
				})
			default:
				resp = protocol.NewErrorResponse(*req.ID, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, req.Method, nil))
			}
			out, _ := json.Marshal(resp)
			_ = stream.WriteFrame(ctx, out)
		}
	}

	startMockRelayHost(t, relaySrv, relayID, serveHostStream)

	bridge := mobile.NewBridge(nil)
	defer bridge.Close()

	hostBytes, _ := json.Marshal(protocol.HostInfo{
		ID:                  "host-pres",
		Name:                "pres-box",
		Mode:                protocol.TransportRelay,
		Address:             relayURL,
		RelayURL:            relayURL,
		RelayRouteID:        relayID.RouteID,
		HostPublicKeyX25519: relayID.PublicKeyX25519,
	})
	if err := bridge.AddLocalOrSSHHostJSON(string(hostBytes), "tok-pres"); err != nil {
		t.Fatalf("AddLocalOrSSHHostJSON: %v", err)
	}
	if err := bridge.ConnectHost("host-pres"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	if _, err := bridge.ListProjectsJSON("host-pres"); err != nil {
		t.Fatalf("ListProjectsJSON: %v", err)
	}

	// 1. BuildInterleavedTimelineJSON
	tlJSON, err := bridge.BuildInterleavedTimelineJSON("sess-p1")
	if err != nil {
		t.Fatalf("BuildInterleavedTimelineJSON: %v", err)
	}
	var tlItems []client.TimelineRenderItem
	if err := json.Unmarshal([]byte(tlJSON), &tlItems); err != nil {
		t.Fatalf("unmarshal TimelineRenderItem list: %v", err)
	}
	// Expected: [u(t1), asst(t1), peer(pm-1), u(t2), synthetic-asst(t2)]
	if len(tlItems) != 5 {
		t.Fatalf("expected 5 timeline items, got %d: %+v", len(tlItems), tlItems)
	}
	if tlItems[0].Kind != client.TimelineKindUser ||
		tlItems[1].Kind != client.TimelineKindAssistantTurn ||
		tlItems[2].Kind != client.TimelineKindPeer ||
		tlItems[3].Kind != client.TimelineKindUser ||
		tlItems[4].Kind != client.TimelineKindAssistantTurn {
		t.Fatalf("unexpected timeline item kinds: %+v", tlItems)
	}
	synth := tlItems[4]
	if !synth.IsSyntheticPlaceholder || !synth.IsStreaming || synth.Harness != protocol.HarnessAntigravity ||
		len(synth.ActiveToolCalls) != 1 || len(synth.PinnedSubagents) != 1 ||
		!synth.ShowDiffSummary || synth.DiffFilesCount != 1 || synth.DiffAdditions != 300 {
		t.Fatalf("unexpected Turn 2 synthetic placeholder: %+v", synth)
	}
	unknownTL, err := bridge.BuildInterleavedTimelineJSON("non-existent")
	if err != nil || unknownTL != "[]" {
		t.Fatalf("expected [] for unknown session timeline, got %q err=%v", unknownTL, err)
	}

	// 2. BuildAttentionBucketsJSON
	bucketsJSON, err := bridge.BuildAttentionBucketsJSON()
	if err != nil {
		t.Fatalf("BuildAttentionBucketsJSON: %v", err)
	}
	var buckets client.AttentionBuckets
	if err := json.Unmarshal([]byte(bucketsJSON), &buckets); err != nil {
		t.Fatalf("unmarshal AttentionBuckets: %v", err)
	}
	if len(buckets.NeedsYou) != 2 || len(buckets.Working) != 1 || len(buckets.Ready) != 0 || len(buckets.Settled) != 0 {
		t.Fatalf("unexpected bucket sizes: needs=%d working=%d ready=%d settled=%d",
			len(buckets.NeedsYou), len(buckets.Working), len(buckets.Ready), len(buckets.Settled))
	}
	if buckets.NeedsYou[0].SessionID != "sess-p1" ||
		buckets.NeedsYou[0].ReasonKind != client.AttentionReasonApproval ||
		buckets.NeedsYou[0].RiskBoundary != string(protocol.BoundaryDestructiveGit) ||
		buckets.NeedsYou[0].SourceBranch != "feat/presenter" ||
		buckets.NeedsYou[0].ProjectName != "skein" {
		t.Fatalf("unexpected NeedsYou[0]: %+v", buckets.NeedsYou[0])
	}
	if buckets.NeedsYou[1].SessionID != "sess-p3" ||
		buckets.NeedsYou[1].ReasonKind != client.AttentionReasonError ||
		buckets.NeedsYou[1].ReasonSummary != "binary missing" {
		t.Fatalf("unexpected NeedsYou[1]: %+v", buckets.NeedsYou[1])
	}
	if buckets.Working[0].SessionID != "sess-p2" {
		t.Fatalf("unexpected Working[0]: %+v", buckets.Working[0])
	}

	// 3. ComputeLiveActivityStateJSON
	liveJSON, err := bridge.ComputeLiveActivityStateJSON()
	if err != nil {
		t.Fatalf("ComputeLiveActivityStateJSON: %v", err)
	}
	var live client.LiveActivitySnapshot
	if err := json.Unmarshal([]byte(liveJSON), &live); err != nil {
		t.Fatalf("unmarshal LiveActivitySnapshot: %v", err)
	}
	if !live.Active || live.Status != client.LiveStatusWaitingApproval || live.SessionID != "sess-p1" {
		t.Fatalf("unexpected LiveActivitySnapshot primary: %+v", live)
	}
	if live.HostName != "pres-box" || live.ProjectName != "skein" || live.ActiveTool != "go_test" {
		t.Fatalf("unexpected LiveActivitySnapshot metadata: %+v", live)
	}
	if live.PlanDone != 1 || live.PlanTotal != 2 || live.PlanCurrentStep != "Run tests" {
		t.Fatalf("unexpected LiveActivitySnapshot plan: %+v", live)
	}
	if live.PendingApprovalCount != 1 || live.RunningSessionCount != 1 ||
		live.TopApprovalBoundary != string(protocol.BoundaryDestructiveGit) ||
		live.TopApprovalSummary != "git push --force origin feat/presenter" {
		t.Fatalf("unexpected LiveActivitySnapshot approval/running counts: %+v", live)
	}
	if live.PrimaryPhase != client.LivePhaseWaitingApproval ||
		live.AttentionCount != 1 || live.ActiveCount != 2 || live.FailedCount != 0 ||
		len(live.Rows) != 2 {
		t.Fatalf("unexpected LiveActivitySnapshot multi-row summary: %+v", live)
	}
	if live.Rows[0].SessionID != "sess-p1" || live.Rows[0].Phase != client.LivePhaseWaitingApproval ||
		live.Rows[0].HostName != "pres-box" || live.Rows[0].ProjectName != "skein" ||
		live.Rows[0].Title != "Implement Presenter" || live.Rows[0].Harness != protocol.HarnessCodex {
		t.Fatalf("unexpected LiveActivitySnapshot Rows[0]: %+v", live.Rows[0])
	}
	if live.Rows[1].SessionID != "sess-p2" || live.Rows[1].Phase != client.LivePhaseRunning ||
		live.Rows[1].HostName != "pres-box" || live.Rows[1].ProjectName != "skein" ||
		live.Rows[1].Title != "Background runner" || live.Rows[1].Harness != protocol.HarnessOMP {
		t.Fatalf("unexpected LiveActivitySnapshot Rows[1]: %+v", live.Rows[1])
	}
}

func TestMobileBridgeSessionActivitySummaryJSON(t *testing.T) {
	relaySrv, relayID := newMockRelayServer(t)
	relayURL := relaySrv.URL()

	now := time.Now().UTC().Truncate(time.Millisecond)
	ev1, _ := protocol.NewEventEnvelope(1, 1, "sess-act-mob", "turn-1", now, protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "call-1",
		Name:       "bash",
		Kind:       "execute",
		Input:      json.RawMessage(`{"command":"go test ./..."}`),
		Status:     "running",
	})
	ev2, _ := protocol.NewEventEnvelope(2, 2, "sess-act-mob", "turn-1", now.Add(300*time.Millisecond), protocol.EventToolCallUpdated, protocol.ToolCallUpdatePayload{
		ToolCallID:  "call-1",
		Status:      "done",
		OutputDelta: "PASS",
	})
	ev3, _ := protocol.NewEventEnvelope(3, 3, "sess-act-mob", "turn-1", now.Add(310*time.Millisecond), protocol.EventWorkLogEntry, protocol.WorkLogPayload{
		EntryID: "call-1",
		Kind:    "command",
		Title:   "go test ./...",
		Status:  "done",
	})
	ev4, _ := protocol.NewEventEnvelope(4, 4, "sess-act-mob", "turn-1", now.Add(400*time.Millisecond), protocol.EventWorkLogEntry, protocol.WorkLogPayload{
		EntryID:   "edit-1",
		Kind:      "edit",
		Title:     "Edited bridge.go",
		FilePaths: []string{"pkg/mobile/bridge.go"},
		Additions: 16,
		Status:    "done",
	})
	replayed := []protocol.EventEnvelope{*ev1, *ev2, *ev3, *ev4}

	serveHostStream := func(ctx context.Context, stream transport.Stream) {
		for {
			raw, err := stream.ReadFrame(ctx)
			if err != nil {
				return
			}
			var req protocol.Request
			if err := json.Unmarshal(raw, &req); err != nil || req.ID == nil {
				continue
			}
			var resp *protocol.Response
			switch req.Method {
			case protocol.MethodAuthHandshake:
				resp, _ = protocol.NewResponse(*req.ID, protocol.AuthHandshakeResponse{
					HostID:        "host-act-mob",
					HostName:      "act-mob",
					DaemonVersion: "0.1.0",
					SchemaVersion: protocol.SchemaVersion,
					CurrentSeq:    4,
					ZeroTelemetry: true,
				})
			case protocol.MethodEventsReplay:
				resp, _ = protocol.NewResponse(*req.ID, protocol.ReplayEventsResult{
					Events:     replayed,
					CurrentSeq: 4,
					HasMore:    false,
				})
			case protocol.MethodEventsSubscribe:
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})
			default:
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})
			}
			out, _ := json.Marshal(resp)
			_ = stream.WriteFrame(ctx, out)
		}
	}

	startMockRelayHost(t, relaySrv, relayID, serveHostStream)

	bridge := mobile.NewBridge(&captureListener{})
	defer bridge.Close()

	host := protocol.HostInfo{
		ID:                  "host-act-mob",
		Name:                "act-mob",
		Mode:                protocol.TransportRelay,
		Address:             relayURL,
		RelayURL:            relayURL,
		RelayRouteID:        relayID.RouteID,
		HostPublicKeyX25519: relayID.PublicKeyX25519,
	}
	hostBytes, _ := json.Marshal(host)
	if err := bridge.AddLocalOrSSHHostJSON(string(hostBytes), "tok-act"); err != nil {
		t.Fatalf("AddLocalOrSSHHostJSON: %v", err)
	}
	if err := bridge.ConnectHost(host.ID); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	sumJSON, err := bridge.SessionActivitySummaryJSON("sess-act-mob")
	if err != nil {
		t.Fatalf("SessionActivitySummaryJSON: %v", err)
	}
	var sum client.ActivitySummary
	if err := json.Unmarshal([]byte(sumJSON), &sum); err != nil {
		t.Fatalf("unmarshal SessionActivitySummaryJSON: %v", err)
	}
	if sum.CommandCount != 1 || sum.EditedFileCount != 1 || sum.TotalCount != 2 {
		t.Fatalf("unexpected SessionActivitySummaryJSON: %+v", sum)
	}

	emptyJSON, err := bridge.SessionActivitySummaryJSON("nonexistent-session")
	if err != nil {
		t.Fatalf("SessionActivitySummaryJSON(empty): %v", err)
	}
	var emptySum client.ActivitySummary
	if err := json.Unmarshal([]byte(emptyJSON), &emptySum); err != nil || emptySum.TotalCount != 0 {
		t.Fatalf("expected empty summary for unknown session, got %q (err=%v)", emptyJSON, err)
	}

	groupedJSON, err := bridge.GroupedSessionsJSON("projects", "updated", "")
	if err != nil {
		t.Fatalf("GroupedSessionsJSON: %v", err)
	}
	var groups []client.SidebarGroup
	if err := json.Unmarshal([]byte(groupedJSON), &groups); err != nil {
		t.Fatalf("unmarshal GroupedSessionsJSON: %v (raw=%s)", err, groupedJSON)
	}
}

func TestMobileBridgeSendMessageAndPromoteQueuedTurn(t *testing.T) {
	relaySrv, relayID := newMockRelayServer(t)
	relayURL := relaySrv.URL()

	var mu sync.Mutex
	var lastSend protocol.SendTurnParams
	var lastPromote protocol.PromoteQueuedTurnParams

	serveHostStream := func(ctx context.Context, stream transport.Stream) {
		for {
			raw, err := stream.ReadFrame(ctx)
			if err != nil {
				return
			}
			var req protocol.Request
			if err := json.Unmarshal(raw, &req); err != nil || req.ID == nil {
				continue
			}
			var resp *protocol.Response
			switch req.Method {
			case protocol.MethodAuthHandshake:
				resp, _ = protocol.NewResponse(*req.ID, protocol.AuthHandshakeResponse{
					HostID:        "host-sm-mob",
					HostName:      "mob-box",
					DaemonVersion: "0.1.0",
					SchemaVersion: protocol.SchemaVersion,
					CurrentSeq:    0,
					ZeroTelemetry: true,
				})
			case protocol.MethodEventsReplay:
				resp, _ = protocol.NewResponse(*req.ID, protocol.ReplayEventsResult{CurrentSeq: 0})
			case protocol.MethodEventsSubscribe:
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})
			case protocol.MethodTurnSend:
				var p protocol.SendTurnParams
				_ = json.Unmarshal(req.Params, &p)
				mu.Lock()
				lastSend = p
				mu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, protocol.SendTurnResult{
					SessionID:   p.SessionID,
					Action:      "interrupt_queued",
					QueueID:     "q-mob-int-1",
					Position:    1,
					ClientMsgID: p.ClientMsgID,
				})
			case protocol.MethodTurnPromote:
				var p protocol.PromoteQueuedTurnParams
				_ = json.Unmarshal(req.Params, &p)
				mu.Lock()
				lastPromote = p
				mu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, protocol.SendTurnResult{
					SessionID: p.SessionID,
					Action:    "interrupt_queued",
					QueueID:   p.QueueID,
					Position:  1,
				})
			default:
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})
			}
			out, _ := json.Marshal(resp)
			_ = stream.WriteFrame(ctx, out)
		}
	}

	startMockRelayHost(t, relaySrv, relayID, serveHostStream)

	bridge := mobile.NewBridge(&captureListener{})
	defer bridge.Close()

	host := protocol.HostInfo{
		ID:                  "host-sm-mob",
		Name:                "mob-box",
		Mode:                protocol.TransportRelay,
		Address:             relayURL,
		RelayURL:            relayURL,
		RelayRouteID:        relayID.RouteID,
		HostPublicKeyX25519: relayID.PublicKeyX25519,
	}
	hostBytes, _ := json.Marshal(host)
	if err := bridge.AddLocalOrSSHHostJSON(string(hostBytes), "tok-sm"); err != nil {
		t.Fatalf("AddLocalOrSSHHostJSON: %v", err)
	}
	if err := bridge.ConnectHost(host.ID); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	sendResJSON, err := bridge.SendMessageJSON(host.ID, `{"session_id":"sess-1","prompt":"Stop and fix tests","delivery":"interrupt","client_msg_id":"cmsg-mob-1"}`)
	if err != nil {
		t.Fatalf("SendMessageJSON: %v", err)
	}
	var sendRes protocol.SendTurnResult
	if err := json.Unmarshal([]byte(sendResJSON), &sendRes); err != nil {
		t.Fatalf("unmarshal SendMessageJSON: %v", err)
	}
	mu.Lock()
	gotSend := lastSend
	mu.Unlock()
	if sendRes.Action != "interrupt_queued" || sendRes.QueueID != "q-mob-int-1" || gotSend.Delivery != protocol.SendDeliveryInterrupt {
		t.Fatalf("unexpected SendMessageJSON result=%+v req=%+v", sendRes, gotSend)
	}

	promoResJSON, err := bridge.PromoteQueuedTurnJSON(host.ID, "sess-1", "q-mob-int-1", true)
	if err != nil {
		t.Fatalf("PromoteQueuedTurnJSON: %v", err)
	}
	var promoRes protocol.SendTurnResult
	if err := json.Unmarshal([]byte(promoResJSON), &promoRes); err != nil {
		t.Fatalf("unmarshal PromoteQueuedTurnJSON: %v", err)
	}
	mu.Lock()
	gotPromote := lastPromote
	mu.Unlock()
	if promoRes.Action != "interrupt_queued" || !gotPromote.Interrupt || gotPromote.QueueID != "q-mob-int-1" {
		t.Fatalf("unexpected PromoteQueuedTurnJSON result=%+v req=%+v", promoRes, gotPromote)
	}
}

func TestMobileBridgeGetUsageSummaryJSON(t *testing.T) {
	now := time.Date(2026, 12, 12, 14, 0, 0, 0, time.UTC)
	from1 := now.Add(-7 * 24 * time.Hour)
	from2 := now.Add(-14 * 24 * time.Hour)

	makeHost := func(hostID string, summaryFn func(protocol.UsageSummaryParams) protocol.UsageSummaryResult) (string, transport.RelayIdentity, *protocol.UsageSummaryParams, *sync.Mutex) {
		relaySrv, relayID := newMockRelayServer(t)
		var mu sync.Mutex
		var last protocol.UsageSummaryParams
		serveHostStream := func(ctx context.Context, stream transport.Stream) {
			for {
				raw, err := stream.ReadFrame(ctx)
				if err != nil {
					return
				}
				var req protocol.Request
				if err := json.Unmarshal(raw, &req); err != nil || req.ID == nil {
					continue
				}
				var resp *protocol.Response
				switch req.Method {
				case protocol.MethodAuthHandshake:
					resp, _ = protocol.NewResponse(*req.ID, protocol.AuthHandshakeResponse{
						HostID:        hostID,
						HostName:      hostID,
						DaemonVersion: "0.2.0",
						SchemaVersion: protocol.SchemaVersion,
						CurrentSeq:    0,
						ZeroTelemetry: true,
					})
				case protocol.MethodEventsReplay:
					resp, _ = protocol.NewResponse(*req.ID, protocol.ReplayEventsResult{CurrentSeq: 0})
				case protocol.MethodEventsSubscribe:
					resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})
				case protocol.MethodUsageSummary:
					var p protocol.UsageSummaryParams
					_ = json.Unmarshal(req.Params, &p)
					mu.Lock()
					last = p
					mu.Unlock()
					resp, _ = protocol.NewResponse(*req.ID, summaryFn(p))
				default:
					resp = protocol.NewErrorResponse(*req.ID, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, req.Method, nil))
				}
				out, _ := json.Marshal(resp)
				_ = stream.WriteFrame(ctx, out)
			}
		}
		startMockRelayHost(t, relaySrv, relayID, serveHostStream)
		return relaySrv.URL(), relayID, &last, &mu
	}

	relayURL1, relayID1, lastParams1, mu1 := makeHost("host-usage-1", func(p protocol.UsageSummaryParams) protocol.UsageSummaryResult {
		return protocol.UsageSummaryResult{
			Range: p.Range,
			From:  &from1,
			To:    now,
			Totals: protocol.UsageTotals{
				Turns:           4,
				Sessions:        2,
				InputTokens:     4000,
				OutputTokens:    1000,
				CachedTokens:    2000,
				TotalTokens:     7000,
				CostUSD:         0.25,
				ReportedCostUSD: 0.25,
				CacheHitRate:    0.5,
			},
			ByModel: []protocol.UsageModelBreakdown{{
				Model:       "gpt-5.3-codex",
				Harness:     protocol.HarnessCodex,
				Turns:       4,
				Sessions:    2,
				TotalTokens: 7000,
				CostUSD:     0.25,
				CostSource:  protocol.UsageCostSourceReported,
				LastUsedAt:  now.Add(-5 * time.Minute),
			}},
			ByHarness: []protocol.UsageHarnessBreakdown{{
				Harness:     protocol.HarnessCodex,
				Turns:       4,
				Sessions:    2,
				TotalTokens: 7000,
				CostUSD:     0.25,
			}},
			Daily: []protocol.UsageDailyPoint{{
				Date:        "2026-12-12",
				Turns:       4,
				TotalTokens: 7000,
				CostUSD:     0.25,
			}},
			RecentSessions: []protocol.UsageRecentSession{{
				SessionID:   "sess-u1",
				Title:       "Usage host 1",
				Harness:     protocol.HarnessCodex,
				Model:       "gpt-5.3-codex",
				Turns:       4,
				TotalTokens: 7000,
				CostUSD:     0.25,
				LastUsedAt:  now.Add(-5 * time.Minute),
			}},
			GeneratedAt: now,
		}
	})

	relayURL2, relayID2, lastParams2, mu2 := makeHost("host-usage-2", func(p protocol.UsageSummaryParams) protocol.UsageSummaryResult {
		return protocol.UsageSummaryResult{
			Range: p.Range,
			From:  &from2,
			To:    now,
			Totals: protocol.UsageTotals{
				Turns:            2,
				Sessions:         1,
				InputTokens:      2000,
				OutputTokens:     1000,
				CachedTokens:     0,
				TotalTokens:      3000,
				CostUSD:          0.75,
				EstimatedCostUSD: 0.75,
			},
			ByModel: []protocol.UsageModelBreakdown{{
				Model:       "gpt-5.3-codex",
				Harness:     protocol.HarnessCodex,
				Turns:       2,
				Sessions:    1,
				TotalTokens: 3000,
				CostUSD:     0.75,
				CostSource:  protocol.UsageCostSourceEstimated,
				LastUsedAt:  now,
			}},
			ByHarness: []protocol.UsageHarnessBreakdown{{
				Harness:     protocol.HarnessCodex,
				Turns:       2,
				Sessions:    1,
				TotalTokens: 3000,
				CostUSD:     0.75,
			}},
			Daily: []protocol.UsageDailyPoint{
				{Date: "2026-12-11", Turns: 1, TotalTokens: 1000, CostUSD: 0.25},
				{Date: "2026-12-12", Turns: 1, TotalTokens: 2000, CostUSD: 0.50},
			},
			RecentSessions: []protocol.UsageRecentSession{{
				SessionID:   "sess-u2",
				Title:       "Usage host 2",
				Harness:     protocol.HarnessCodex,
				Model:       "gpt-5.3-codex",
				Turns:       2,
				TotalTokens: 3000,
				CostUSD:     0.75,
				LastUsedAt:  now,
			}},
			GeneratedAt: now,
		}
	})

	bridge := mobile.NewBridge(&captureListener{})
	defer bridge.Close()

	// 1. All-hosts call with 0 connected hosts returns initialized empty JSON.
	emptyJSON, err := bridge.GetUsageSummaryJSON("", "")
	if err != nil {
		t.Fatalf("GetUsageSummaryJSON(0 hosts): %v", err)
	}
	var emptyRes protocol.UsageSummaryResult
	if err := json.Unmarshal([]byte(emptyJSON), &emptyRes); err != nil {
		t.Fatalf("unmarshal empty usage JSON: %v (raw=%s)", err, emptyJSON)
	}
	if emptyRes.Range != protocol.UsageRange30D || emptyRes.ByModel == nil || emptyRes.Daily == nil || emptyRes.RecentSessions == nil {
		t.Fatalf("unexpected 0-host usage JSON result: %+v (raw=%s)", emptyRes, emptyJSON)
	}

	// Register and connect both hosts.
	for _, spec := range []struct {
		id  string
		url string
		rid transport.RelayIdentity
	}{
		{"host-usage-1", relayURL1, relayID1},
		{"host-usage-2", relayURL2, relayID2},
	} {
		hostBytes, _ := json.Marshal(protocol.HostInfo{
			ID:                  spec.id,
			Name:                spec.id,
			Mode:                protocol.TransportRelay,
			Address:             spec.url,
			RelayURL:            spec.url,
			RelayRouteID:        spec.rid.RouteID,
			HostPublicKeyX25519: spec.rid.PublicKeyX25519,
		})
		if err := bridge.AddLocalOrSSHHostJSON(string(hostBytes), "tok-"+spec.id); err != nil {
			t.Fatalf("AddLocalOrSSHHostJSON(%s): %v", spec.id, err)
		}
		if err := bridge.ConnectHost(spec.id); err != nil {
			t.Fatalf("ConnectHost(%s): %v", spec.id, err)
		}
	}

	// 2. Single-host call with explicit paramsJSON.
	singleJSON, err := bridge.GetUsageSummaryJSON("host-usage-1", `{"range":"7d","tz_offset_minutes":480}`)
	if err != nil {
		t.Fatalf("GetUsageSummaryJSON(single): %v", err)
	}
	var singleRes protocol.UsageSummaryResult
	if err := json.Unmarshal([]byte(singleJSON), &singleRes); err != nil {
		t.Fatalf("unmarshal single usage JSON: %v", err)
	}
	mu1.Lock()
	gotP1 := *lastParams1
	mu1.Unlock()
	if gotP1.Range != protocol.UsageRange7D || gotP1.TimezoneOffsetMinutes != 480 {
		t.Fatalf("unexpected single-host RPC params: %+v", gotP1)
	}
	if singleRes.HostID != "host-usage-1" || singleRes.Totals.Turns != 4 || singleRes.Totals.TotalTokens != 7000 {
		t.Fatalf("unexpected single-host usage result: %+v", singleRes)
	}
	if len(singleRes.RecentSessions) != 1 || singleRes.RecentSessions[0].HostID != "host-usage-1" {
		t.Fatalf("expected single-host recent session stamped with host-usage-1, got %+v", singleRes.RecentSessions)
	}

	// 3. Single-host call with "{}" defaults range to 30d.
	defaultJSON, err := bridge.GetUsageSummaryJSON("host-usage-2", "{}")
	if err != nil {
		t.Fatalf("GetUsageSummaryJSON({}): %v", err)
	}
	var defaultRes protocol.UsageSummaryResult
	if err := json.Unmarshal([]byte(defaultJSON), &defaultRes); err != nil {
		t.Fatalf("unmarshal default usage JSON: %v", err)
	}
	mu2.Lock()
	gotP2 := *lastParams2
	mu2.Unlock()
	if gotP2.Range != protocol.UsageRange30D || defaultRes.HostID != "host-usage-2" {
		t.Fatalf("unexpected default-params result: params=%+v res=%+v", gotP2, defaultRes)
	}

	// 4. All-hosts aggregated call (`hostID == ""`).
	allJSON, err := bridge.GetUsageSummaryJSON("", `{"range":"30d"}`)
	if err != nil {
		t.Fatalf("GetUsageSummaryJSON(all): %v", err)
	}
	var allRes protocol.UsageSummaryResult
	if err := json.Unmarshal([]byte(allJSON), &allRes); err != nil {
		t.Fatalf("unmarshal all-hosts usage JSON: %v", err)
	}
	if allRes.HostID != "" || allRes.Totals.Turns != 6 || allRes.Totals.Sessions != 3 || allRes.Totals.TotalTokens != 10000 {
		t.Fatalf("unexpected all-hosts usage totals: %+v", allRes)
	}
	if diff := allRes.Totals.CostUSD - 1.00; diff < -1e-6 || diff > 1e-6 {
		t.Fatalf("all-hosts CostUSD = %.6f, want 1.00", allRes.Totals.CostUSD)
	}
	if len(allRes.ByModel) != 1 || allRes.ByModel[0].CostSource != protocol.UsageCostSourceMixed {
		t.Fatalf("expected merged mixed model entry, got %+v", allRes.ByModel)
	}
	if len(allRes.Daily) != 2 || allRes.Daily[0].Date != "2026-12-11" || allRes.Daily[1].Date != "2026-12-12" || allRes.Daily[1].Turns != 5 {
		t.Fatalf("unexpected merged daily points: %+v", allRes.Daily)
	}
	if len(allRes.RecentSessions) != 2 || allRes.RecentSessions[0].SessionID != "sess-u2" || allRes.RecentSessions[1].SessionID != "sess-u1" {
		t.Fatalf("unexpected merged recent sessions: %+v", allRes.RecentSessions)
	}

	// 5. Invalid paramsJSON returns error.
	if out, err := bridge.GetUsageSummaryJSON("host-usage-1", "{invalid-json"); err == nil || out != "" {
		t.Fatalf("expected error on invalid paramsJSON, got out=%q err=%v", out, err)
	}

	// 6. Invalid usage range returns CodeInvalidParams RPCError.
	if out, err := bridge.GetUsageSummaryJSON("", `{"range":"bogus"}`); err == nil || out != "" {
		t.Fatalf("expected error on invalid range, got out=%q err=%v", out, err)
	} else {
		var rpcErr *protocol.RPCError
		if !errors.As(err, &rpcErr) || rpcErr.Code != protocol.CodeInvalidParams {
			t.Fatalf("expected CodeInvalidParams RPCError, got %T (%v)", err, err)
		}
	}
}

func TestMobileBridgeGetUsageQuotasJSON(t *testing.T) {
	now := time.Date(2026, 12, 16, 14, 0, 0, 0, time.UTC)
	resetAt := now.Add(3 * time.Hour)

	makeHost := func(
		hostID string,
		hostName string,
		quotaFn func(protocol.UsageQuotasParams) protocol.UsageQuotasResult,
	) (string, transport.RelayIdentity, *protocol.UsageQuotasParams, *sync.Mutex, chan protocol.UsageQuotasUpdatedPayload) {
		relaySrv, relayID := newMockRelayServer(t)
		var mu sync.Mutex
		var last protocol.UsageQuotasParams
		pushCh := make(chan protocol.UsageQuotasUpdatedPayload, 4)

		serveHostStream := func(ctx context.Context, stream transport.Stream) {
			var writeMu sync.Mutex
			writeFrame := func(raw []byte) error {
				writeMu.Lock()
				defer writeMu.Unlock()
				return stream.WriteFrame(ctx, raw)
			}

			done := make(chan struct{})
			defer close(done)
			go func() {
				for {
					select {
					case <-ctx.Done():
						return
					case <-done:
						return
					case payload := <-pushCh:
						notif, err := protocol.NewNotification(protocol.NotifyUsageQuotasUpdated, payload)
						if err != nil {
							continue
						}
						raw, err := json.Marshal(notif)
						if err != nil {
							continue
						}
						_ = writeFrame(raw)
					}
				}
			}()

			for {
				raw, err := stream.ReadFrame(ctx)
				if err != nil {
					return
				}
				var req protocol.Request
				if err := json.Unmarshal(raw, &req); err != nil || req.ID == nil {
					continue
				}
				var resp *protocol.Response
				switch req.Method {
				case protocol.MethodAuthHandshake:
					resp, _ = protocol.NewResponse(*req.ID, protocol.AuthHandshakeResponse{
						HostID:        hostID,
						HostName:      hostName,
						DaemonVersion: "0.2.0",
						SchemaVersion: protocol.SchemaVersion,
						CurrentSeq:    0,
						ZeroTelemetry: true,
					})
				case protocol.MethodEventsReplay:
					resp, _ = protocol.NewResponse(*req.ID, protocol.ReplayEventsResult{CurrentSeq: 0})
				case protocol.MethodEventsSubscribe:
					resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})
				case protocol.MethodUsageQuotas:
					var p protocol.UsageQuotasParams
					_ = json.Unmarshal(req.Params, &p)
					mu.Lock()
					last = p
					mu.Unlock()
					resp, _ = protocol.NewResponse(*req.ID, quotaFn(p))
				default:
					resp = protocol.NewErrorResponse(*req.ID, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, req.Method, nil))
				}
				out, _ := json.Marshal(resp)
				_ = writeFrame(out)
			}
		}
		startMockRelayHost(t, relaySrv, relayID, serveHostStream)
		return relaySrv.URL(), relayID, &last, &mu, pushCh
	}

	relayURL1, relayID1, lastParams1, mu1, pushCh1 := makeHost("host-quota-1", "Alpha Host", func(p protocol.UsageQuotasParams) protocol.UsageQuotasResult {
		return protocol.UsageQuotasResult{
			Entries: []protocol.UsageQuotaEntry{{
				ID:           "codex-1",
				Harness:      protocol.HarnessCodex,
				DisplayName:  "Codex CLI",
				AccountLabel: "alice@example.com",
				Plan:         "Plus",
				Status:       protocol.QuotaStatusReady,
				Source:       protocol.QuotaSourceCodexRPC,
				Windows: []protocol.UsageQuotaWindow{{
					ID:               "5h",
					Label:            "5h",
					UsedPercent:      25,
					RemainingPercent: 75,
					HasPercent:       true,
					ResetsAt:         &resetAt,
					Status:           protocol.QuotaWindowOK,
				}},
				FetchedAt: &now,
			}},
			GeneratedAt: now,
		}
	})

	relayURL2, relayID2, _, _, _ := makeHost("host-quota-2", "Beta Host", func(p protocol.UsageQuotasParams) protocol.UsageQuotasResult {
		return protocol.UsageQuotasResult{
			Refreshing: true,
			Entries: []protocol.UsageQuotaEntry{{
				ID:          "agy-2",
				Harness:     protocol.HarnessAntigravity,
				DisplayName: "Antigravity",
				Status:      protocol.QuotaStatusLoading,
				Refreshing:  true,
				Windows:     []protocol.UsageQuotaWindow{},
			}},
			GeneratedAt: now,
		}
	})

	bridge := mobile.NewBridge(&captureListener{})
	defer bridge.Close()

	// 1. 0 connected hosts returns initialized empty JSON.
	emptyJSON, err := bridge.GetUsageQuotasJSON("", "")
	if err != nil {
		t.Fatalf("GetUsageQuotasJSON(0 hosts): %v", err)
	}
	var emptyRes protocol.UsageQuotasResult
	if err := json.Unmarshal([]byte(emptyJSON), &emptyRes); err != nil {
		t.Fatalf("unmarshal empty quota JSON: %v (raw=%s)", err, emptyJSON)
	}
	if emptyRes.Entries == nil || len(emptyRes.Entries) != 0 {
		t.Fatalf("unexpected 0-host quota result: %+v", emptyRes)
	}

	// Register and connect both hosts.
	for _, spec := range []struct {
		id   string
		name string
		url  string
		rid  transport.RelayIdentity
	}{
		{"host-quota-1", "Alpha Host", relayURL1, relayID1},
		{"host-quota-2", "Beta Host", relayURL2, relayID2},
	} {
		hostBytes, _ := json.Marshal(protocol.HostInfo{
			ID:                  spec.id,
			Name:                spec.name,
			Mode:                protocol.TransportRelay,
			Address:             spec.url,
			RelayURL:            spec.url,
			RelayRouteID:        spec.rid.RouteID,
			HostPublicKeyX25519: spec.rid.PublicKeyX25519,
		})
		if err := bridge.AddLocalOrSSHHostJSON(string(hostBytes), "tok-"+spec.id); err != nil {
			t.Fatalf("AddLocalOrSSHHostJSON(%s): %v", spec.id, err)
		}
		if err := bridge.ConnectHost(spec.id); err != nil {
			t.Fatalf("ConnectHost(%s): %v", spec.id, err)
		}
	}

	// 2. Single-host query with explicit paramsJSON.
	singleJSON, err := bridge.GetUsageQuotasJSON("host-quota-1", `{"harness":"codex","force_refresh":true}`)
	if err != nil {
		t.Fatalf("GetUsageQuotasJSON(single): %v", err)
	}
	var singleRes protocol.UsageQuotasResult
	if err := json.Unmarshal([]byte(singleJSON), &singleRes); err != nil {
		t.Fatalf("unmarshal single quota JSON: %v", err)
	}
	mu1.Lock()
	gotP1 := *lastParams1
	mu1.Unlock()
	if gotP1.Harness != protocol.HarnessCodex || !gotP1.ForceRefresh {
		t.Fatalf("unexpected RPC params forwarded: %+v", gotP1)
	}
	if singleRes.HostID != "host-quota-1" || len(singleRes.Entries) != 1 || singleRes.Entries[0].HostName != "Alpha Host" || singleRes.Entries[0].AccountLabel != "a***@example.com" {
		t.Fatalf("unexpected single-host quota result: %+v", singleRes)
	}

	// 3. All-hosts aggregated query merges deterministically across both hosts and ORs Refreshing.
	allJSON, err := bridge.GetUsageQuotasJSON("", "{}")
	if err != nil {
		t.Fatalf("GetUsageQuotasJSON(all): %v", err)
	}
	var allRes protocol.UsageQuotasResult
	if err := json.Unmarshal([]byte(allJSON), &allRes); err != nil {
		t.Fatalf("unmarshal all quota JSON: %v", err)
	}
	if allRes.HostID != "" || !allRes.Refreshing || len(allRes.Entries) != 2 {
		t.Fatalf("unexpected all-hosts quota result: %+v", allRes)
	}
	if allRes.Entries[0].Harness != protocol.HarnessCodex || allRes.Entries[1].Harness != protocol.HarnessAntigravity {
		t.Fatalf("unexpected merged harness order: [%s, %s]", allRes.Entries[0].Harness, allRes.Entries[1].Harness)
	}

	// 4. Invalid paramsJSON returns error; invalid harness returns CodeInvalidParams RPCError.
	if out, err := bridge.GetUsageQuotasJSON("host-quota-1", "{bad-json"); err == nil || out != "" {
		t.Fatalf("expected error on invalid paramsJSON, got out=%q err=%v", out, err)
	}
	if out, err := bridge.GetUsageQuotasJSON("", `{"harness":"bogus"}`); err == nil || out != "" {
		t.Fatalf("expected error on invalid harness, got out=%q err=%v", out, err)
	} else {
		var rpcErr *protocol.RPCError
		if !errors.As(err, &rpcErr) || rpcErr.Code != protocol.CodeInvalidParams {
			t.Fatalf("expected CodeInvalidParams RPCError, got %T (%v)", err, err)
		}
	}

	// 5. NotifyUsageQuotasUpdated pushed by host flows into bridge.SnapshotJSON() under HostState.UsageQuotas.
	pushCh1 <- protocol.UsageQuotasUpdatedPayload{
		HostID: "host-quota-1",
		Entries: []protocol.UsageQuotaEntry{{
			ID:           "codex-1",
			Harness:      protocol.HarnessCodex,
			DisplayName:  "Codex CLI",
			AccountLabel: "live@example.com",
			Status:       protocol.QuotaStatusReady,
			Source:       protocol.QuotaSourceCodexLive,
			Windows: []protocol.UsageQuotaWindow{{
				ID:               "5h",
				Label:            "5h",
				UsedPercent:      88,
				RemainingPercent: 12,
				HasPercent:       true,
				Status:           protocol.QuotaWindowWarning,
			}},
			FetchedAt: &now,
		}},
		GeneratedAt: now.Add(time.Minute),
	}

	deadline := time.Now().Add(5 * time.Second)
	foundLiveInSnapshot := false
	for time.Now().Before(deadline) {
		snapJSON, err := bridge.SnapshotJSON()
		if err != nil {
			t.Fatalf("SnapshotJSON: %v", err)
		}
		var snap client.StateSnapshot
		if err := json.Unmarshal([]byte(snapJSON), &snap); err != nil {
			t.Fatalf("unmarshal SnapshotJSON: %v", err)
		}
		for _, h := range snap.Hosts {
			if h.Host.ID == "host-quota-1" && h.UsageQuotas != nil && len(h.UsageQuotas.Entries) == 1 &&
				h.UsageQuotas.Entries[0].Source == protocol.QuotaSourceCodexLive &&
				h.UsageQuotas.Entries[0].Windows[0].RemainingPercent == 12 {
				foundLiveInSnapshot = true
				break
			}
		}
		if foundLiveInSnapshot {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !foundLiveInSnapshot {
		t.Fatalf("timed out waiting for NotifyUsageQuotasUpdated to flow into bridge.SnapshotJSON()")
	}
}

func TestMobileBridgeOfficeRPCsAndPresenterHelpers(t *testing.T) {
	relaySrv, relayID := newMockRelayServer(t)

	var (
		mu          sync.Mutex
		deletedMems []protocol.MemoryDeleteParams
	)
	now := time.Date(2026, 12, 12, 16, 0, 0, 0, time.UTC)

	serveHostStream := func(ctx context.Context, stream transport.Stream) {
		for {
			raw, err := stream.ReadFrame(ctx)
			if err != nil {
				return
			}
			var req protocol.Request
			if err := json.Unmarshal(raw, &req); err != nil || req.ID == nil {
				continue
			}
			var resp *protocol.Response
			switch req.Method {
			case protocol.MethodAuthHandshake:
				resp, _ = protocol.NewResponse(*req.ID, protocol.AuthHandshakeResponse{
					HostID:        "host-office-mob",
					HostName:      "office-mob",
					DaemonVersion: "0.2.0",
					SchemaVersion: protocol.SchemaVersion,
					CurrentSeq:    0,
					ZeroTelemetry: true,
				})
			case protocol.MethodEventsReplay:
				resp, _ = protocol.NewResponse(*req.ID, protocol.ReplayEventsResult{CurrentSeq: 0})
			case protocol.MethodEventsSubscribe:
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})
			case protocol.MethodWorkspaceArtifacts:
				var p protocol.WorkspaceArtifactsParams
				_ = json.Unmarshal(req.Params, &p)
				resp, _ = protocol.NewResponse(*req.ID, protocol.WorkspaceArtifactsResult{
					ProjectID: p.ProjectID,
					RootPath:  "/docs/q4",
					Artifacts: []protocol.ArtifactInfo{
						{
							Path:        "metrics.xlsx",
							Name:        "metrics.xlsx",
							Category:    protocol.ArtifactCategorySpreadsheet,
							SizeBytes:   2048,
							Binary:      true,
							ModifiedAt:  now,
							Previewable: true,
						},
					},
				})
			case protocol.MethodWorkspaceReadFile:
				var p protocol.WorkspaceReadFileParams
				_ = json.Unmarshal(req.Params, &p)
				data := []byte("hello-office")
				resp, _ = protocol.NewResponse(*req.ID, protocol.WorkspaceReadFileResult{
					Path:       p.Path,
					Name:       p.Path,
					MimeType:   "text/plain; charset=utf-8",
					SizeBytes:  int64(len(data)),
					Offset:     p.Offset,
					BytesRead:  len(data),
					DataBase64: base64.StdEncoding.EncodeToString(data),
					EOF:        true,
					SHA256:     "abc123",
				})
			case protocol.MethodWorkspacePreviewTable:
				var p protocol.WorkspacePreviewTableParams
				_ = json.Unmarshal(req.Params, &p)
				resp, _ = protocol.NewResponse(*req.ID, protocol.WorkspaceTablePreview{
					Path:        p.Path,
					Format:      "xlsx",
					Sheets:      []string{"Sheet1", "Sheet2"},
					ActiveSheet: "Sheet1",
					TotalRows:   1,
					TotalCols:   2,
					Headers:     []string{"Item", "Amount"},
					Rows:        [][]string{{"Licenses", "4200"}},
				})
			case protocol.MethodWorkspaceStageAttachment:
				var p protocol.WorkspaceStageAttachmentParams
				_ = json.Unmarshal(req.Params, &p)
				resp, _ = protocol.NewResponse(*req.ID, protocol.WorkspaceStageAttachmentResult{
					Path:         "/docs/q4/.skein/inbox/" + p.FileName,
					RelativePath: ".skein/inbox/" + p.FileName,
					SizeBytes:    12,
					MimeType:     p.MimeType,
					Category:     protocol.ClassifyArtifactCategory(p.FileName),
					Summary:      "Staged OK",
				})
			case protocol.MethodWorkspaceBackups:
				resp, _ = protocol.NewResponse(*req.ID, protocol.WorkspaceBackupsResult{
					Backups: []protocol.WorkspaceBackupEntry{
						{
							ID:           "bkp-99",
							OriginalPath: "metrics.xlsx",
							BackupPath:   ".skein/backups/bkp-99.xlsx",
							SizeBytes:    2000,
							CreatedAt:    now,
							Reason:       "auto",
						},
					},
				})
			case protocol.MethodWorkspaceRestoreBackup:
				var p protocol.WorkspaceRestoreBackupParams
				_ = json.Unmarshal(req.Params, &p)
				resp, _ = protocol.NewResponse(*req.ID, protocol.WorkspaceRestoreBackupResult{
					RestoredPath: "metrics.xlsx",
					BackupID:     p.BackupID,
				})
			case protocol.MethodMemoryDelete:
				var p protocol.MemoryDeleteParams
				_ = json.Unmarshal(req.Params, &p)
				mu.Lock()
				deletedMems = append(deletedMems, p)
				mu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"deleted": true})
			case protocol.MethodDaemonOfficeToolchain:
				resp, _ = protocol.NewResponse(*req.ID, protocol.OfficeToolchainReport{
					CheckedAt:       now,
					PythonAvailable: true,
					PythonVersion:   "3.12.2",
					Tools: []protocol.OfficeToolStatus{
						{Name: "openpyxl", Kind: "python_pkg", Available: true, Version: "3.1.5"},
					},
				})
			default:
				resp = protocol.NewErrorResponse(*req.ID, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, req.Method, nil))
			}
			out, _ := json.Marshal(resp)
			_ = stream.WriteFrame(ctx, out)
		}
	}
	startMockRelayHost(t, relaySrv, relayID, serveHostStream)

	bridge := mobile.NewBridge(&captureListener{})
	defer bridge.Close()

	hostBytes, _ := json.Marshal(protocol.HostInfo{
		ID:                  "host-office-mob",
		Name:                "office-mob",
		Mode:                protocol.TransportRelay,
		Address:             relaySrv.URL(),
		RelayURL:            relaySrv.URL(),
		RelayRouteID:        relayID.RouteID,
		HostPublicKeyX25519: relayID.PublicKeyX25519,
	})
	if err := bridge.AddLocalOrSSHHostJSON(string(hostBytes), "tok-office"); err != nil {
		t.Fatalf("AddLocalOrSSHHostJSON: %v", err)
	}
	if err := bridge.ConnectHost("host-office-mob"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	artJSON, err := bridge.ListWorkspaceArtifactsJSON("host-office-mob", "proj-q4", "", "", "spreadsheet", 50)
	if err != nil {
		t.Fatalf("ListWorkspaceArtifactsJSON: %v", err)
	}
	var artRes protocol.WorkspaceArtifactsResult
	if err := json.Unmarshal([]byte(artJSON), &artRes); err != nil || len(artRes.Artifacts) != 1 || artRes.Artifacts[0].Name != "metrics.xlsx" {
		t.Fatalf("unexpected ListWorkspaceArtifactsJSON: %s (%v)", artJSON, err)
	}

	chunkJSON, err := bridge.ReadWorkspaceFileChunkJSON("host-office-mob", "proj-q4", "", "notes.txt", 0, 1024)
	if err != nil {
		t.Fatalf("ReadWorkspaceFileChunkJSON: %v", err)
	}
	var chunkRes protocol.WorkspaceReadFileResult
	if err := json.Unmarshal([]byte(chunkJSON), &chunkRes); err != nil || !chunkRes.EOF || chunkRes.BytesRead != 12 {
		t.Fatalf("unexpected ReadWorkspaceFileChunkJSON: %s (%v)", chunkJSON, err)
	}

	tblJSON, err := bridge.PreviewWorkspaceTableJSON("host-office-mob", "proj-q4", "", "metrics.xlsx", "Sheet1", 0, 100, 20)
	if err != nil {
		t.Fatalf("PreviewWorkspaceTableJSON: %v", err)
	}
	var tblRes protocol.WorkspaceTablePreview
	if err := json.Unmarshal([]byte(tblJSON), &tblRes); err != nil || tblRes.ActiveSheet != "Sheet1" || len(tblRes.Rows) != 1 {
		t.Fatalf("unexpected PreviewWorkspaceTableJSON: %s (%v)", tblJSON, err)
	}

	stageJSON, err := bridge.StageWorkspaceAttachmentJSON("host-office-mob", "proj-q4", "", "draft.docx", protocol.DetectMimeTypeByPath("draft.docx"), base64.StdEncoding.EncodeToString([]byte("docx-content")))
	if err != nil {
		t.Fatalf("StageWorkspaceAttachmentJSON: %v", err)
	}
	var stageRes protocol.WorkspaceStageAttachmentResult
	if err := json.Unmarshal([]byte(stageJSON), &stageRes); err != nil || stageRes.Category != protocol.ArtifactCategoryDocument {
		t.Fatalf("unexpected StageWorkspaceAttachmentJSON: %s (%v)", stageJSON, err)
	}

	bkpJSON, err := bridge.ListWorkspaceBackupsJSON("host-office-mob", "proj-q4", "", "metrics.xlsx")
	if err != nil {
		t.Fatalf("ListWorkspaceBackupsJSON: %v", err)
	}
	var bkpRes protocol.WorkspaceBackupsResult
	if err := json.Unmarshal([]byte(bkpJSON), &bkpRes); err != nil || len(bkpRes.Backups) != 1 || bkpRes.Backups[0].ID != "bkp-99" {
		t.Fatalf("unexpected ListWorkspaceBackupsJSON: %s (%v)", bkpJSON, err)
	}

	restJSON, err := bridge.RestoreWorkspaceBackupJSON("host-office-mob", "proj-q4", "", "bkp-99")
	if err != nil {
		t.Fatalf("RestoreWorkspaceBackupJSON: %v", err)
	}
	var restRes protocol.WorkspaceRestoreBackupResult
	if err := json.Unmarshal([]byte(restJSON), &restRes); err != nil || restRes.BackupID != "bkp-99" {
		t.Fatalf("unexpected RestoreWorkspaceBackupJSON: %s (%v)", restJSON, err)
	}

	if err := bridge.DeleteMemory("host-office-mob", "proj-q4", "project", "tone"); err != nil {
		t.Fatalf("DeleteMemory: %v", err)
	}
	mu.Lock()
	gotDel := append([]protocol.MemoryDeleteParams(nil), deletedMems...)
	mu.Unlock()
	if len(gotDel) != 1 || gotDel[0].Key != "tone" {
		t.Fatalf("unexpected DeleteMemory records: %+v", gotDel)
	}

	tcJSON, err := bridge.ProbeOfficeToolchainJSON("host-office-mob", true)
	if err != nil {
		t.Fatalf("ProbeOfficeToolchainJSON: %v", err)
	}
	var tcRes protocol.OfficeToolchainReport
	if err := json.Unmarshal([]byte(tcJSON), &tcRes); err != nil || !tcRes.PythonAvailable || len(tcRes.Tools) != 1 {
		t.Fatalf("unexpected ProbeOfficeToolchainJSON: %s (%v)", tcJSON, err)
	}

	// Stateless Layer 1 Presenter helpers.
	filesJSON, _ := json.Marshal([]protocol.DiffFileStat{
		{Path: "~$lock.xlsx", Status: "M"},
		{Path: "q4.xlsx", Status: "M", Binary: true},
	})
	orderedJSON, err := bridge.OrderDiffFilesForWorkspaceJSON(string(filesJSON), "smart", "folder")
	if err != nil {
		t.Fatalf("OrderDiffFilesForWorkspaceJSON: %v", err)
	}
	var ordered []protocol.OrderedDiffFile
	if err := json.Unmarshal([]byte(orderedJSON), &ordered); err != nil || len(ordered) != 2 || ordered[0].Stat.Path != "q4.xlsx" {
		t.Fatalf("unexpected OrderDiffFilesForWorkspaceJSON: %s (%v)", orderedJSON, err)
	}

	md := "# Title\n\n| A | B |\n|---|---|\n| 1 | 2 |\n"
	tablesJSON, err := bridge.ExtractMarkdownTablesJSON(md)
	if err != nil {
		t.Fatalf("ExtractMarkdownTablesJSON: %v", err)
	}
	var tables []protocol.MarkdownTable
	if err := json.Unmarshal([]byte(tablesJSON), &tables); err != nil || len(tables) != 1 {
		t.Fatalf("unexpected ExtractMarkdownTablesJSON: %s (%v)", tablesJSON, err)
	}
	oneTblJSON, _ := json.Marshal(tables[0])
	tsv, err := bridge.FormatMarkdownTableTSV(string(oneTblJSON))
	if err != nil || !strings.Contains(tsv, "A\tB\n1\t2") {
		t.Fatalf("unexpected FormatMarkdownTableTSV: %q err=%v", tsv, err)
	}
	csvStr, err := bridge.FormatMarkdownTableCSV(string(oneTblJSON), true)
	if err != nil || !strings.HasPrefix(csvStr, "\xEF\xBB\xBF") || !strings.Contains(csvStr, "1,2") {
		t.Fatalf("unexpected FormatMarkdownTableCSV: %q err=%v", csvStr, err)
	}
	plain := bridge.StripMarkdownToPlainText(md)
	if !strings.Contains(plain, "Title") || strings.Contains(plain, "# Title") {
		t.Fatalf("unexpected StripMarkdownToPlainText: %q", plain)
	}
	outlineJSON, err := bridge.ExtractMarkdownOutlineJSON(md)
	if err != nil {
		t.Fatalf("ExtractMarkdownOutlineJSON: %v", err)
	}
	var outline []protocol.OutlineHeading
	if err := json.Unmarshal([]byte(outlineJSON), &outline); err != nil || len(outline) != 1 || outline[0].Title != "Title" {
		t.Fatalf("unexpected ExtractMarkdownOutlineJSON: %s (%v)", outlineJSON, err)
	}
}

type panickingMobileListener struct {
	snapshotCalls atomic.Int32
	deliveredCh   chan int64
}

func (p *panickingMobileListener) OnEventJSON(string, int64, string) {
	panic("simulated JNI listener panic in OnEventJSON")
}

func (p *panickingMobileListener) OnConnectionState(string, string, bool, string) {
	panic("simulated JNI listener panic in OnConnectionState")
}

func (p *panickingMobileListener) OnConnectionPhase(string, string, string, bool, string, string) {
	panic("simulated JNI listener panic in OnConnectionPhase")
}

func (p *panickingMobileListener) OnSnapshotUpdated(revision int64, _ bool) {
	n := p.snapshotCalls.Add(1)
	if n == 1 {
		panic("simulated JNI listener panic in OnSnapshotUpdated")
	}
	select {
	case p.deliveredCh <- revision:
	default:
	}
}

func TestMobileBridgeUTF8CaseFoldingAndPanicRecoveryBoundaries(t *testing.T) {
	bridge := mobile.NewBridge(&captureListener{})
	defer bridge.Close()

	// 1. UTF-8 byte-length hazard string through Bridge office helpers.
	hazard := "10 kΩ <br> 300 K İstanbul GROẞ"
	tblBytes, err := json.Marshal(protocol.MarkdownTable{
		Headers: []string{"Sensor", "Reading<BR>Notes"},
		Rows: [][]string{
			{"R1", hazard},
			{"R2", "Ⱥ Ⱦ <BR/> " + hazard},
		},
	})
	if err != nil {
		t.Fatalf("marshal MarkdownTable: %v", err)
	}

	tsv, err := bridge.FormatMarkdownTableTSV(string(tblBytes))
	if err != nil {
		t.Fatalf("FormatMarkdownTableTSV: %v", err)
	}
	if !strings.Contains(tsv, "10 kΩ \n 300 K İstanbul GROẞ") && !strings.Contains(tsv, "300 K İstanbul GROẞ") {
		t.Fatalf("unexpected FormatMarkdownTableTSV output:\n%s", tsv)
	}

	csvOut, err := bridge.FormatMarkdownTableCSV(string(tblBytes), true)
	if err != nil || !strings.Contains(csvOut, "300 K İstanbul GROẞ") {
		t.Fatalf("unexpected FormatMarkdownTableCSV output: err=%v out=%q", err, csvOut)
	}

	md := "# " + hazard + "\n\n| Col1 | Col2 |\n| --- | --- |\n| A | " + hazard + " |\n"
	plain := bridge.StripMarkdownToPlainText(md)
	if !strings.Contains(plain, "300 K İstanbul GROẞ") {
		t.Fatalf("StripMarkdownToPlainText missing UTF-8 runes:\n%s", plain)
	}

	// 2. Verify recoverErr converts runtime panics (e.g. nil *Bridge receiver dereference)
	// into structured ERR_INTERNAL errors instead of crashing the process via SIGABRT.
	var nilBridge *mobile.Bridge
	panicChecks := []struct {
		name string
		call func() (string, error)
	}{
		{"SnapshotJSON", func() (string, error) { return nilBridge.SnapshotJSON() }},
		{"GroupedSessionsJSON", func() (string, error) { return nilBridge.GroupedSessionsJSON("projects", "updated", "") }},
		{"ReorderProjectsJSON", func() (string, error) { return nilBridge.ReorderProjectsJSON("host-1", `["proj-1"]`) }},
		{"BuildInterleavedTimelineJSON", func() (string, error) { return nilBridge.BuildInterleavedTimelineJSON("sess-1") }},
		{"ComputeLiveActivityStateJSON", func() (string, error) { return nilBridge.ComputeLiveActivityStateJSON() }},
	}
	for _, tc := range panicChecks {
		out, pErr := tc.call()
		if pErr == nil || out != "" {
			t.Fatalf("%s on nil *Bridge expected recovered error, got out=%q err=%v", tc.name, out, pErr)
		}
		var rpcErr *protocol.RPCError
		if !errors.As(pErr, &rpcErr) || rpcErr.ErrorCode != protocol.ErrInternal {
			t.Fatalf("%s expected ERR_INTERNAL RPCError from recoverErr, got %T (%v)", tc.name, pErr, pErr)
		}
	}

	// Void/string methods with recoverSilent must also survive panics without SIGABRT.
	nilBridge.ResumeConnections()

	// 3. Verify recoverSilent protects callback & background snapshotCoalescer goroutine
	// so a panicking listener neither kills the process nor kills future coalescer deliveries.
	panicker := &panickingMobileListener{
		deliveredCh: make(chan int64, 4),
	}
	resilientBridge := mobile.NewBridge(panicker)
	defer resilientBridge.Close()
	resilientBridge.SetPhaseListener(panicker)
	resilientBridge.SetSnapshotListener(panicker)

	host1Bytes, _ := json.Marshal(protocol.HostInfo{
		ID:      "host-panic-1",
		Name:    "panic-box-1",
		Mode:    protocol.TransportLocal,
		Address: "http://127.0.0.1:1",
	})
	if err := resilientBridge.AddLocalOrSSHHostJSON(string(host1Bytes), "tok-1"); err != nil {
		t.Fatalf("AddLocalOrSSHHostJSON(host-panic-1): %v", err)
	}
	// Wait briefly for the first OnSnapshotUpdated call (which panics and is recovered).
	deadline := time.Now().Add(2 * time.Second)
	for panicker.snapshotCalls.Load() < 1 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if panicker.snapshotCalls.Load() < 1 {
		t.Fatal("expected first OnSnapshotUpdated callback to fire")
	}

	// Trigger a second pool update and confirm snapshotCoalescer.run() survived the panic!
	host2Bytes, _ := json.Marshal(protocol.HostInfo{
		ID:      "host-panic-2",
		Name:    "panic-box-2",
		Mode:    protocol.TransportLocal,
		Address: "http://127.0.0.1:2",
	})
	if err := resilientBridge.AddLocalOrSSHHostJSON(string(host2Bytes), "tok-2"); err != nil {
		t.Fatalf("AddLocalOrSSHHostJSON(host-panic-2): %v", err)
	}
	select {
	case rev := <-panicker.deliveredCh:
		if rev < 2 {
			t.Fatalf("expected revision >= 2 after recovered panic, got %d", rev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("snapshotCoalescer.run() died after first listener panic instead of recovering")
	}
}

func TestMobileBridgePushDeviceRegistrationStatusAndUnregister(t *testing.T) {
	relaySrv, relayID := newMockRelayServer(t)
	relayURL := relaySrv.URL()

	var (
		mu             sync.Mutex
		devices        = make(map[string]protocol.PushDeviceRecord)
		lastLocaleSeen string
	)

	serveHostStream := func(ctx context.Context, stream transport.Stream) {
		for {
			raw, err := stream.ReadFrame(ctx)
			if err != nil {
				return
			}
			var req protocol.Request
			if err := json.Unmarshal(raw, &req); err != nil || req.ID == nil {
				continue
			}
			var resp *protocol.Response
			switch req.Method {
			case protocol.MethodAuthHandshake:
				resp, _ = protocol.NewResponse(*req.ID, protocol.AuthHandshakeResponse{
					HostID:        "host-push-mob",
					HostName:      "push-mob",
					DaemonVersion: "0.1.0",
					SchemaVersion: protocol.SchemaVersion,
					CurrentSeq:    0,
					ZeroTelemetry: true,
				})
			case protocol.MethodEventsSubscribe:
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})

			case protocol.MethodPushRegister:
				var p protocol.RegisterPushDeviceParams
				if err := json.Unmarshal(req.Params, &p); err != nil {
					resp = protocol.NewErrorResponse(*req.ID, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, err.Error(), nil))
				} else {
					prefs := protocol.DefaultPushPreferences()
					if p.Prefs != nil {
						prefs = *p.Prefs
					}
					rec := protocol.PushDeviceRecord{
						DeviceID:                  p.DeviceID,
						Platform:                  p.Platform,
						Environment:               p.Environment,
						Topic:                     p.Topic,
						Locale:                    p.Locale,
						Prefs:                     prefs,
						HasAlertToken:             strings.TrimSpace(p.Token) != "",
						HasLiveActivityToken:      strings.TrimSpace(p.LiveActivityToken) != "",
						HasLiveActivityStartToken: strings.TrimSpace(p.LiveActivityStartToken) != "",
						UpdatedAt:                 time.Now().UTC().Truncate(time.Millisecond),
					}
					mu.Lock()
					devices[p.DeviceID] = rec
					lastLocaleSeen = p.Locale
					mu.Unlock()
					resp, _ = protocol.NewResponse(*req.ID, rec)
				}

			case protocol.MethodPushUnregister:
				var p protocol.UnregisterPushDeviceParams
				_ = json.Unmarshal(req.Params, &p)
				mu.Lock()
				delete(devices, p.DeviceID)
				mu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, map[string]bool{"ok": true})

			case protocol.MethodPushStatus:
				mu.Lock()
				list := make([]protocol.PushDeviceRecord, 0, len(devices))
				for _, rec := range devices {
					list = append(list, rec)
				}
				mu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, protocol.PushStatusResult{
					RelayConnected:    true,
					PushSupported:     true,
					RegisteredDevices: len(list),
					Devices:           list,
				})

			default:
				resp = protocol.NewErrorResponse(*req.ID, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, req.Method, nil))
			}
			out, _ := json.Marshal(resp)
			_ = stream.WriteFrame(ctx, out)
		}
	}

	startMockRelayHost(t, relaySrv, relayID, serveHostStream)

	bridge := mobile.NewBridge(&captureListener{})
	defer bridge.Close()
	bridge.SetLocale("zh-CN")

	host := protocol.HostInfo{
		ID:                  "host-push-mob",
		Name:                "push-mob",
		Mode:                protocol.TransportRelay,
		Address:             relayURL,
		RelayURL:            relayURL,
		RelayRouteID:        relayID.RouteID,
		HostPublicKeyX25519: relayID.PublicKeyX25519,
	}
	hostBytes, _ := json.Marshal(host)
	if err := bridge.AddLocalOrSSHHostJSON(string(hostBytes), "tok-push"); err != nil {
		t.Fatalf("AddLocalOrSSHHostJSON: %v", err)
	}
	if err := bridge.ConnectHost(host.ID); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	// 1. RegisterPushDeviceJSON (omitting locale defaults to bridge.Locale() == "zh-CN").
	prefs := protocol.DefaultPushPreferences()
	prefs.OnDone = false
	paramsJSON, _ := json.Marshal(protocol.RegisterPushDeviceParams{
		DeviceID:               "dev-mob-ios-1",
		Platform:               protocol.PushPlatformAPNs,
		Token:                  "apns-secret-1",
		LiveActivityStartToken: "apns-start-1",
		Environment:            protocol.PushEnvSandbox,
		Topic:                  "dev.skein.mobile",
		Prefs:                  &prefs,
	})
	recJSON, err := bridge.RegisterPushDeviceJSON(host.ID, string(paramsJSON))
	if err != nil {
		t.Fatalf("RegisterPushDeviceJSON: %v", err)
	}
	var rec protocol.PushDeviceRecord
	if err := json.Unmarshal([]byte(recJSON), &rec); err != nil {
		t.Fatalf("unmarshal RegisterPushDeviceJSON: %v", err)
	}
	if rec.DeviceID != "dev-mob-ios-1" || !rec.HasAlertToken || !rec.HasLiveActivityStartToken ||
		rec.Locale != "zh-CN" || rec.Prefs.OnDone {
		t.Fatalf("unexpected PushDeviceRecord: %+v", rec)
	}
	mu.Lock()
	gotLocale := lastLocaleSeen
	mu.Unlock()
	if gotLocale != "zh-CN" {
		t.Fatalf("expected bridge locale zh-CN propagated, got %q", gotLocale)
	}

	// Invalid JSON returns error cleanly.
	if _, err := bridge.RegisterPushDeviceJSON(host.ID, "{bad-json"); err == nil {
		t.Fatal("expected error for malformed RegisterPushDeviceJSON payload")
	}

	// 2. PushStatusJSON returns relay status & sanitized device list.
	statusJSON, err := bridge.PushStatusJSON(host.ID)
	if err != nil {
		t.Fatalf("PushStatusJSON: %v", err)
	}
	if strings.Contains(statusJSON, "apns-secret-1") {
		t.Fatalf("PushStatusJSON must not contain raw tokens: %s", statusJSON)
	}
	var status protocol.PushStatusResult
	if err := json.Unmarshal([]byte(statusJSON), &status); err != nil {
		t.Fatalf("unmarshal PushStatusJSON: %v", err)
	}
	if !status.RelayConnected || !status.PushSupported || status.RegisteredDevices != 1 || len(status.Devices) != 1 {
		t.Fatalf("unexpected PushStatusResult: %+v", status)
	}

	// 3. UnregisterPushDevice removes device cleanly.
	if err := bridge.UnregisterPushDevice(host.ID, "dev-mob-ios-1"); err != nil {
		t.Fatalf("UnregisterPushDevice: %v", err)
	}
	statusAfterJSON, err := bridge.PushStatusJSON(host.ID)
	if err != nil {
		t.Fatalf("PushStatusJSON after unregister: %v", err)
	}
	var statusAfter protocol.PushStatusResult
	if err := json.Unmarshal([]byte(statusAfterJSON), &statusAfter); err != nil {
		t.Fatalf("unmarshal PushStatusJSON after unregister: %v", err)
	}
	if statusAfter.RegisteredDevices != 0 || len(statusAfter.Devices) != 0 {
		t.Fatalf("expected 0 devices after UnregisterPushDevice, got %+v", statusAfter)
	}
}

func TestMobileBridgeHydrateWorkspaceAndSessionTimeline(t *testing.T) {
	relaySrv, relayID := newMockRelayServer(t)
	now := time.Date(2026, 12, 13, 20, 0, 0, 0, time.UTC)

	const (
		hostID         = "host-mobile-hyd"
		sid            = "sess-mobile-hyd"
		page1MaxSeq    = uint64(500)
		sessionLastSeq = uint64(600)
	)

	var (
		failPage2 atomic.Bool
		reqMu     sync.Mutex
		replays   []protocol.ReplayEventsParams
	)
	failPage2.Store(true)

	mkEnv := func(seq uint64, turnID string, typ protocol.EventType, payload any) protocol.EventEnvelope {
		env, err := protocol.NewEventEnvelope(seq, seq, sid, turnID, now, typ, payload)
		if err != nil {
			t.Fatalf("NewEventEnvelope: %v", err)
		}
		return *env
	}
	sessRecord := protocol.Session{
		ID:        sid,
		ProjectID: "proj-mob-hyd",
		HostID:    hostID,
		Title:     "Mobile Hydration Session",
		Harness:   protocol.HarnessAntigravity,
		Status:    protocol.SessionIdle,
		LastSeq:   sessionLastSeq,
		CreatedAt: now,
		UpdatedAt: now,
	}

	serveHostStream := func(ctx context.Context, stream transport.Stream) {
		for {
			raw, err := stream.ReadFrame(ctx)
			if err != nil {
				return
			}
			var req protocol.Request
			if err := json.Unmarshal(raw, &req); err != nil || req.ID == nil {
				continue
			}
			var resp *protocol.Response
			switch req.Method {
			case protocol.MethodAuthHandshake:
				resp, _ = protocol.NewResponse(*req.ID, protocol.AuthHandshakeResponse{
					HostID:        hostID,
					HostName:      "mobile-hyd-box",
					DaemonVersion: "0.1.0",
					SchemaVersion: protocol.SchemaVersion,
					CurrentSeq:    sessionLastSeq,
					ZeroTelemetry: true,
				})
			case protocol.MethodEventsSubscribe:
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"subscribed": true})
			case protocol.MethodProjectList:
				resp, _ = protocol.NewResponse(*req.ID, []protocol.Project{{
					ID:        "proj-mob-hyd",
					HostID:    hostID,
					Name:      "skein-mobile",
					RootPath:  "/repo/skein",
					CreatedAt: now,
					UpdatedAt: now,
				}})
			case protocol.MethodWorktreeList:
				resp, _ = protocol.NewResponse(*req.ID, []protocol.WorktreeInfo{})
			case protocol.MethodSessionList:
				resp, _ = protocol.NewResponse(*req.ID, []protocol.Session{sessRecord})
			case protocol.MethodApprovalList:
				resp, _ = protocol.NewResponse(*req.ID, []protocol.ApprovalRequest{})
			case protocol.MethodEventsReplay:
				var p protocol.ReplayEventsParams
				_ = json.Unmarshal(req.Params, &p)
				if p.SessionID == "" {
					resp, _ = protocol.NewResponse(*req.ID, protocol.ReplayEventsResult{
						CurrentSeq: sessionLastSeq,
						Events:     []protocol.EventEnvelope{},
						HasMore:    false,
					})
				} else {
					reqMu.Lock()
					replays = append(replays, p)
					reqMu.Unlock()
					if p.AfterSeq == 0 {
						resp, _ = protocol.NewResponse(*req.ID, protocol.ReplayEventsResult{
							CurrentSeq: sessionLastSeq,
							HasMore:    true,
							Events: []protocol.EventEnvelope{
								mkEnv(10, "", protocol.EventSessionCreated, sessRecord),
								mkEnv(11, "turn-1", protocol.EventTurnStarted, protocol.TurnStartedPayload{
									TurnID:  "turn-1",
									Prompt:  "Hydrate over relay",
									Harness: protocol.HarnessAntigravity,
								}),
								mkEnv(page1MaxSeq, "turn-1", protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
									ThoughtID: "th-mob-1",
									Delta:     "Partial thought on page 1...",
									Completed: false,
								}),
							},
						})
					} else if failPage2.Load() {
						resp = protocol.NewErrorResponse(*req.ID, protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, "page 2 relay timeout", nil))
					} else {
						resp, _ = protocol.NewResponse(*req.ID, protocol.ReplayEventsResult{
							CurrentSeq: sessionLastSeq,
							HasMore:    false,
							Events: []protocol.EventEnvelope{
								mkEnv(page1MaxSeq+1, "turn-1", protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
									ThoughtID: "th-mob-1",
									Delta:     " finished.",
									Completed: true,
								}),
								mkEnv(page1MaxSeq+2, "turn-1", protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
									MessageID: "msg-mob-1",
									Role:      protocol.RoleAssistant,
									Content:   "Mobile timeline complete",
								}),
								mkEnv(page1MaxSeq+3, "turn-1", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
									TurnID:     "turn-1",
									StopReason: "end_turn",
								}),
							},
						})
					}
				}
			default:
				resp = protocol.NewErrorResponse(*req.ID, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, req.Method, nil))
			}
			out, _ := json.Marshal(resp)
			_ = stream.WriteFrame(ctx, out)
		}
	}

	startMockRelayHost(t, relaySrv, relayID, serveHostStream)

	bridge := mobile.NewBridge(&captureListener{})
	defer bridge.Close()

	specBytes, _ := json.Marshal(map[string]any{
		"host": protocol.HostInfo{
			ID:                  hostID,
			Name:                "mobile-hyd-box",
			Mode:                protocol.TransportRelay,
			Address:             relaySrv.URL(),
			RelayURL:            relaySrv.URL(),
			RelayRouteID:        relayID.RouteID,
			HostPublicKeyX25519: relayID.PublicKeyX25519,
		},
		"token":       "tok-hyd",
		"initial_seq": sessionLastSeq,
	})
	if _, err := bridge.RegisterHostJSON(string(specBytes)); err != nil {
		t.Fatalf("RegisterHostJSON: %v", err)
	}
	if err := bridge.ConnectHost(hostID); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	// 1. HydrateHostWorkspace (no SnapshotJSON marshaling) hydrates projects/sessions + Page 1 (Page 2 fails).
	if err := bridge.HydrateHostWorkspace(hostID); err != nil {
		t.Fatalf("HydrateHostWorkspace: %v", err)
	}
	snap1JSON, err := bridge.SnapshotJSON()
	if err != nil {
		t.Fatalf("SnapshotJSON(after partial hydrate): %v", err)
	}
	var snap1 client.StateSnapshot
	if err := json.Unmarshal([]byte(snap1JSON), &snap1); err != nil {
		t.Fatalf("unmarshal snap1: %v", err)
	}
	tl1 := snap1.Timelines[sid]
	if tl1 == nil || !tl1.TimelineIncomplete {
		t.Fatalf("expected mobile SnapshotJSON TimelineIncomplete=true after Page 2 failure, got %+v", tl1)
	}
	if len(tl1.Thoughts) != 1 || !tl1.Thoughts[0].Completed {
		t.Fatalf("expected mobile SnapshotJSON thought normalized to Completed=true, got %+v", tl1.Thoughts)
	}

	// 2. HydrateSessionTimeline returns error cleanly while Page 2 is still failing.
	if err := bridge.HydrateSessionTimeline(hostID, sid); err == nil {
		t.Fatal("expected error from HydrateSessionTimeline while Page 2 fails")
	}

	// 3. Unblock Page 2 and call HydrateSessionTimelineJSON: resumes from page1MaxSeq with ExcludeDiffs=true
	// and returns updated compacted Snapshot JSON with TimelineIncomplete=false.
	failPage2.Store(false)
	snap2JSON, err := bridge.HydrateSessionTimelineJSON(hostID, sid)
	if err != nil {
		t.Fatalf("HydrateSessionTimelineJSON: %v", err)
	}
	var snap2 client.StateSnapshot
	if err := json.Unmarshal([]byte(snap2JSON), &snap2); err != nil {
		t.Fatalf("unmarshal snap2: %v", err)
	}
	tl2 := snap2.Timelines[sid]
	if tl2 == nil || tl2.TimelineIncomplete {
		t.Fatalf("expected TimelineIncomplete=false after HydrateSessionTimelineJSON, got %+v", tl2)
	}
	if len(tl2.Messages) != 2 || tl2.Messages[1].Content != "Mobile timeline complete" {
		t.Fatalf("expected completed reply in HydrateSessionTimelineJSON, got %+v", tl2.Messages)
	}

	// 4. Subsequent HydrateSessionTimeline (no-JSON variant) succeeds cleanly as a no-op incremental check.
	if err := bridge.HydrateSessionTimeline(hostID, sid); err != nil {
		t.Fatalf("HydrateSessionTimeline(completed): %v", err)
	}

	reqMu.Lock()
	gotReplays := append([]protocol.ReplayEventsParams(nil), replays...)
	reqMu.Unlock()
	if len(gotReplays) < 4 {
		t.Fatalf("expected at least 4 session replay calls, got %d: %+v", len(gotReplays), gotReplays)
	}
	for i, r := range gotReplays {
		if !r.ExcludeDiffs {
			t.Fatalf("mobile replay[%d] missing ExcludeDiffs=true: %+v", i, r)
		}
	}
	if gotReplays[0].AfterSeq != 0 || gotReplays[1].AfterSeq != page1MaxSeq || gotReplays[2].AfterSeq != page1MaxSeq || gotReplays[3].AfterSeq != page1MaxSeq {
		t.Fatalf("unexpected mobile replay after_seq progression: %+v", gotReplays)
	}
}

func TestMobileBridgeRolesEphemeralFilteringAndSubagentTelemetry(t *testing.T) {
	relaySrv, relayID := newMockRelayServer(t)

	const hostID = "host-mob-roles"
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

	var (
		mu              sync.Mutex
		currentRoles    = []protocol.ResolvedModelRole{
			{
				Name:       protocol.BuiltinRoleDefault,
				Builtin:    true,
				Configured: true,
				Target: protocol.ModelRoleTarget{
					Harness: protocol.HarnessCodex,
					Model:   "gpt-5.3-codex",
					Effort:  "high",
				},
				EffectiveTarget: protocol.ModelRoleTarget{
					Harness: protocol.HarnessCodex,
					Model:   "gpt-5.3-codex",
					Effort:  "high",
				},
				Available: true,
				Ephemeral: false,
			},
			{
				Name:       protocol.BuiltinRoleReview,
				Builtin:    true,
				Configured: true,
				Target: protocol.ModelRoleTarget{
					Harness: protocol.HarnessOMP,
					Model:   "claude-sonnet-4-6",
					Effort:  "medium",
				},
				EffectiveTarget: protocol.ModelRoleTarget{
					Harness: protocol.HarnessOMP,
					Model:   "claude-sonnet-4-6",
					Effort:  "medium",
				},
				Available:  true,
				AccessMode: protocol.AccessPlan,
				Ephemeral:  true,
			},
		}
		lastListRefresh bool
		setHistory      []map[string]protocol.ModelRoleConfig
	)

	mkEnv := func(seq uint64, sid, turnID string, typ protocol.EventType, payload any) protocol.EventEnvelope {
		ev, err := protocol.NewEventEnvelope(seq, seq, sid, turnID, now.Add(time.Duration(seq)*time.Second), typ, payload)
		if err != nil {
			t.Fatalf("NewEventEnvelope: %v", err)
		}
		return *ev
	}

	mainSess := protocol.Session{
		ID:              "sess-main",
		ProjectID:       "proj-mob-roles",
		HostID:          hostID,
		Title:           "Main thread",
		Harness:         protocol.HarnessCodex,
		LastTurnHarness: protocol.HarnessCodex,
		Model:           "gpt-5.3-codex",
		ReasoningEffort: "high",
		Status:          protocol.SessionIdle,
		LastSeq:         4,
		CreatedAt:       now,
		UpdatedAt:       now.Add(10 * time.Second),
	}
	ephemSess := protocol.Session{
		ID:              "sess-ephem-child",
		ProjectID:       "proj-mob-roles",
		HostID:          hostID,
		ParentSessionID: "sess-main",
		Role:            protocol.BuiltinRoleReview,
		Ephemeral:       true,
		Title:           "Ephemeral code review",
		Harness:         protocol.HarnessOMP,
		LastTurnHarness: protocol.HarnessOMP,
		Model:           "claude-sonnet-4-6",
		Status:          protocol.SessionStopped,
		LastSeq:         4,
		CreatedAt:       now.Add(time.Second),
		UpdatedAt:       now.Add(12 * time.Second),
	}

	serveHostStream := func(ctx context.Context, stream transport.Stream) {
		defer stream.Close()
		for {
			frame, err := stream.ReadFrame(ctx)
			if err != nil {
				return
			}
			var req protocol.Request
			if err := json.Unmarshal(frame, &req); err != nil || req.ID == nil {
				continue
			}
			var resp *protocol.Response
			switch req.Method {
			case protocol.MethodAuthHandshake:
				resp, _ = protocol.NewResponse(*req.ID, protocol.AuthHandshakeResponse{
					HostID:        hostID,
					HostName:      "mob-roles-host",
					DaemonVersion: "0.3.0",
					SchemaVersion: protocol.SchemaVersion,
					CurrentSeq:    4,
					ZeroTelemetry: true,
				})
			case protocol.MethodEventsSubscribe:
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})
			case protocol.MethodProjectList:
				resp, _ = protocol.NewResponse(*req.ID, []protocol.Project{{
					ID:        "proj-mob-roles",
					HostID:    hostID,
					Name:      "skein",
					RootPath:  "/repo/skein",
					CreatedAt: now,
					UpdatedAt: now,
				}})
			case protocol.MethodWorktreeList:
				resp, _ = protocol.NewResponse(*req.ID, []protocol.WorktreeInfo{})
			case protocol.MethodSessionList:
				resp, _ = protocol.NewResponse(*req.ID, []protocol.Session{mainSess, ephemSess})
			case protocol.MethodApprovalList:
				resp, _ = protocol.NewResponse(*req.ID, []protocol.ApprovalRequest{})
			case protocol.MethodEventsReplay:
				var p protocol.ReplayEventsParams
				_ = json.Unmarshal(req.Params, &p)
				if p.SessionID == "" && p.AfterSeq == 0 {
					resp, _ = protocol.NewResponse(*req.ID, protocol.ReplayEventsResult{
						CurrentSeq: 4,
						HasMore:    false,
						Events: []protocol.EventEnvelope{
							mkEnv(1, "sess-main", "", protocol.EventSessionCreated, mainSess),
							mkEnv(2, "sess-main", "turn-1", protocol.EventTurnStarted, protocol.TurnStartedPayload{
								TurnID:  "turn-1",
								Prompt:  "Review mobile bridge",
								Harness: protocol.HarnessCodex,
							}),
							mkEnv(3, "sess-main", "turn-1", protocol.EventWorkLogEntry, protocol.WorkLogPayload{
								EntryID: "sub-mob-1",
								Kind:    "subagent",
								Title:   "Bridge Reviewer",
								Status:  "running",
								Subagent: &protocol.SubagentRunMeta{
									ChildSessionID:  "sess-ephem-child",
									Role:            protocol.BuiltinRoleReview,
									Harness:         protocol.HarnessOMP,
									Model:           "claude-sonnet-4-6",
									ReasoningEffort: "medium",
									Ephemeral:       true,
									Prompt:          "Audit pkg/mobile/bridge.go exports.",
								},
							}),
							mkEnv(4, "sess-main", "turn-1", protocol.EventWorkLogEntry, protocol.WorkLogPayload{
								EntryID:   "sub-mob-1",
								Kind:      "subagent",
								Title:     "Bridge Reviewer",
								FilePaths: []string{"pkg/mobile/bridge.go"},
								Additions: 32,
								Deletions: 0,
								Status:    "done",
								Subagent: &protocol.SubagentRunMeta{
									ChildSessionID: "sess-ephem-child",
									FinalReply:     "All gomobile signatures valid.",
									DurationMs:     5000,
									ActiveStreamMs: 2500,
									TTFTMs:         210,
									TokensPerSec:   91.2,
									Usage: &protocol.TokenUsage{
										InputTokens:  1200,
										CachedTokens: 800,
										OutputTokens: 250,
										CostUSD:      0.0091,
										CostSource:   protocol.UsageCostSourceEstimated,
									},
								},
							}),
						},
					})
				} else {
					resp, _ = protocol.NewResponse(*req.ID, protocol.ReplayEventsResult{
						CurrentSeq: 4,
						HasMore:    false,
						Events:     []protocol.EventEnvelope{},
					})
				}
			case protocol.MethodRolesList:
				var p protocol.RolesListParams
				_ = json.Unmarshal(req.Params, &p)
				mu.Lock()
				lastListRefresh = p.Refresh
				rolesCopy := append([]protocol.ResolvedModelRole(nil), currentRoles...)
				mu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, protocol.RolesListResult{Roles: rolesCopy})
			case protocol.MethodRolesSet:
				var p protocol.RolesSetParams
				_ = json.Unmarshal(req.Params, &p)
				mu.Lock()
				setHistory = append(setHistory, p.Roles)
				next := make([]protocol.ResolvedModelRole, 0, len(p.Roles))
				for name, cfg := range p.Roles {
					next = append(next, protocol.ResolvedModelRole{
						Name:            name,
						Builtin:         protocol.IsBuiltinRole(name),
						Configured:      cfg.HasTarget(),
						Target:          cfg.PrimaryTarget(),
						EffectiveTarget: cfg.PrimaryTarget(),
						Available:       cfg.HasTarget(),
						AccessMode:      cfg.EffectiveAccessMode(name),
						When:            cfg.When,
						Ephemeral:       cfg.EffectiveEphemeral(name),
					})
				}
				currentRoles = next
				rolesCopy := append([]protocol.ResolvedModelRole(nil), currentRoles...)
				mu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, protocol.RolesSetResult{Roles: rolesCopy})
			default:
				resp = protocol.NewErrorResponse(*req.ID, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, req.Method, nil))
			}
			out, _ := json.Marshal(resp)
			_ = stream.WriteFrame(ctx, out)
		}
	}

	startMockRelayHost(t, relaySrv, relayID, serveHostStream)

	bridge := mobile.NewBridge(&captureListener{})
	defer bridge.Close()

	specBytes, _ := json.Marshal(map[string]any{
		"host": protocol.HostInfo{
			ID:                  hostID,
			Name:                "mob-roles-host",
			Mode:                protocol.TransportRelay,
			Address:             relaySrv.URL(),
			RelayURL:            relaySrv.URL(),
			RelayRouteID:        relayID.RouteID,
			HostPublicKeyX25519: relayID.PublicKeyX25519,
		},
		"token": "tok-mob-roles",
	})
	if _, err := bridge.RegisterHostJSON(string(specBytes)); err != nil {
		t.Fatalf("RegisterHostJSON: %v", err)
	}
	if err := bridge.ConnectHost(hostID); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	if err := bridge.HydrateHostWorkspace(hostID); err != nil {
		t.Fatalf("HydrateHostWorkspace: %v", err)
	}

	// 1. SnapshotJSON exposes hydrated HostState.Roles, ephemeral child session (for inspection),
	// and merged SubagentCollab + SubagentTelemetry on main session timeline.
	snapJSON, err := bridge.SnapshotJSON()
	if err != nil {
		t.Fatalf("SnapshotJSON: %v", err)
	}
	var snap client.StateSnapshot
	if err := json.Unmarshal([]byte(snapJSON), &snap); err != nil {
		t.Fatalf("unmarshal SnapshotJSON: %v", err)
	}
	hs, ok := snap.HostByID(hostID)
	if !ok || len(hs.Roles) != 2 {
		t.Fatalf("expected 2 roles in mobile SnapshotJSON HostState, got ok=%v roles=%+v", ok, hs.Roles)
	}
	if _, ok := snap.Sessions["sess-ephem-child"]; !ok {
		t.Fatal("expected ephemeral child session retained in SnapshotJSON.Sessions for inspection")
	}
	mainTL := snap.Timelines["sess-main"]
	if mainTL == nil || mainTL.ActivitySummary == nil || len(mainTL.ActivitySummary.Items) != 1 {
		t.Fatalf("expected 1 merged subagent item in SnapshotJSON, got %+v", mainTL)
	}
	subItem := mainTL.ActivitySummary.Items[0]
	if subItem.DurationMs != 5000 || subItem.Additions != 32 || len(subItem.FilePaths) != 1 {
		t.Fatalf("unexpected subagent item in mobile snapshot: %+v", subItem)
	}
	if subItem.Collab == nil || subItem.Collab.Metrics == nil {
		t.Fatalf("expected Collab + Metrics in mobile snapshot, got %+v", subItem.Collab)
	}
	if subItem.Collab.Harness != protocol.HarnessOMP ||
		subItem.Collab.ModelDisplay != "claude-sonnet-4-6" ||
		subItem.Collab.Role != protocol.BuiltinRoleReview ||
		subItem.Collab.Handoff != "All gomobile signatures valid." ||
		subItem.Collab.Metrics.TokensPerSec != 91.2 ||
		subItem.Collab.Metrics.ThroughputTier != client.ThroughputTierFast ||
		subItem.Collab.Metrics.TotalTokens != 2250 ||
		subItem.Collab.Metrics.CostUSD != 0.0091 ||
		subItem.Collab.Metrics.TTFTMs != 210 {
		t.Fatalf("unexpected mobile SubagentCollab/Metrics: collab=%+v metrics=%+v", subItem.Collab, subItem.Collab.Metrics)
	}

	// 2. GroupedSessionsJSON excludes ephemeral child sessions across all 6 modes.
	for _, mode := range []string{"projects", "attention", "status", "host", "harness", "recent"} {
		gJSON, err := bridge.GroupedSessionsJSON(mode, "updated", "")
		if err != nil {
			t.Fatalf("GroupedSessionsJSON(%s): %v", mode, err)
		}
		var groups []client.SidebarGroup
		if err := json.Unmarshal([]byte(gJSON), &groups); err != nil {
			t.Fatalf("unmarshal groups(%s): %v", mode, err)
		}
		for _, g := range groups {
			for _, sid := range g.SessionIDs {
				if sid == "sess-ephem-child" {
					t.Fatalf("GroupedSessionsJSON(%s) leaked ephemeral session: %+v", mode, groups)
				}
			}
		}
	}

	// 3. Bridge.ListRoles(hostID, true) returns RolesListResult JSON and forwards refresh=true.
	listJSON, err := bridge.ListRoles(hostID, true)
	if err != nil {
		t.Fatalf("ListRoles: %v", err)
	}
	var listRes protocol.RolesListResult
	if err := json.Unmarshal([]byte(listJSON), &listRes); err != nil {
		t.Fatalf("unmarshal RolesListResult: %v", err)
	}
	mu.Lock()
	gotRefresh := lastListRefresh
	mu.Unlock()
	if !gotRefresh || len(listRes.Roles) != 2 {
		t.Fatalf("expected refresh=true and 2 roles, got refresh=%v roles=%+v", gotRefresh, listRes.Roles)
	}

	// 4. Bridge.SetRoles accepts bare map[string]protocol.ModelRoleConfig JSON.
	barePayload, _ := json.Marshal(map[string]protocol.ModelRoleConfig{
		protocol.BuiltinRoleTask: {
			Harness: protocol.HarnessAntigravity,
			Model:   "gemini-2.5-flash",
			Effort:  "low",
		},
	})
	set1JSON, err := bridge.SetRoles(hostID, string(barePayload))
	if err != nil {
		t.Fatalf("SetRoles(bare map): %v", err)
	}
	var set1Res protocol.RolesSetResult
	if err := json.Unmarshal([]byte(set1JSON), &set1Res); err != nil {
		t.Fatalf("unmarshal SetRoles(bare) result: %v", err)
	}
	if len(set1Res.Roles) != 1 || set1Res.Roles[0].Name != protocol.BuiltinRoleTask || set1Res.Roles[0].Target.Model != "gemini-2.5-flash" {
		t.Fatalf("unexpected SetRoles(bare) result: %+v", set1Res)
	}

	// 5. Bridge.SetRoles accepts wrapped protocol.RolesSetParams JSON.
	wrappedPayload, _ := json.Marshal(protocol.RolesSetParams{
		Roles: map[string]protocol.ModelRoleConfig{
			protocol.BuiltinRolePlan: {
				Harness:    protocol.HarnessCodex,
				Model:      "o3",
				Effort:     "high",
				AccessMode: protocol.AccessPlan,
			},
		},
	})
	set2JSON, err := bridge.SetRoles(hostID, string(wrappedPayload))
	if err != nil {
		t.Fatalf("SetRoles(wrapped RolesSetParams): %v", err)
	}
	var set2Res protocol.RolesSetResult
	if err := json.Unmarshal([]byte(set2JSON), &set2Res); err != nil {
		t.Fatalf("unmarshal SetRoles(wrapped) result: %v", err)
	}
	if len(set2Res.Roles) != 1 || set2Res.Roles[0].Name != protocol.BuiltinRolePlan || set2Res.Roles[0].Target.Model != "o3" {
		t.Fatalf("unexpected SetRoles(wrapped) result: %+v", set2Res)
	}

	// 6. Bridge.SetRoles disambiguates a custom role literally named "roles" in a bare map.
	customNamedRolesPayload := `{"roles":{"harness":"omp","model":"claude-sonnet-4-6"}}`
	set3JSON, err := bridge.SetRoles(hostID, customNamedRolesPayload)
	if err != nil {
		t.Fatalf("SetRoles(custom role named 'roles'): %v", err)
	}
	var set3Res protocol.RolesSetResult
	if err := json.Unmarshal([]byte(set3JSON), &set3Res); err != nil {
		t.Fatalf("unmarshal SetRoles(custom 'roles') result: %v", err)
	}
	if len(set3Res.Roles) != 1 || set3Res.Roles[0].Name != "roles" || set3Res.Roles[0].Target.Harness != protocol.HarnessOMP {
		t.Fatalf("unexpected SetRoles(custom 'roles') result: %+v", set3Res)
	}

	// 7. Invalid JSON returns error cleanly.
	if _, err := bridge.SetRoles(hostID, "{not-json"); err == nil {
		t.Fatal("expected error for malformed rolesJSON")
	}
	if _, err := bridge.SetRoles(hostID, "   "); err == nil {
		t.Fatal("expected error for empty rolesJSON")
	}
	mu.Lock()
	setCalls := len(setHistory)
	mu.Unlock()
	if setCalls != 3 {
		t.Fatalf("expected 3 server roles.set calls, got %d", setCalls)
	}
}
