package mobile_test

import (
	"context"
	"crypto/tls"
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

	"github.com/xinghe98/skein/internal/relay"
	"github.com/xinghe98/skein/internal/transport"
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

func TestMobileStrictlyForbidsVimAndPlugin(t *testing.T) {
	cmd := exec.Command("go", "list", "-deps", "github.com/xinghe98/skein/pkg/mobile")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list -deps failed: %v\n%s", err, string(out))
	}
	forbiddenPrefixes := []string{
		"github.com/xinghe98/skein/internal/vim",
		"github.com/xinghe98/skein/internal/plugin",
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
	relayHub := relay.NewHub(16)
	relaySrv := httptest.NewServer(relay.NewWSHandler(relayHub))
	t.Cleanup(relaySrv.Close)
	relayWSURL := "ws://" + strings.TrimPrefix(relaySrv.URL, "http://") + "/v1/route"

	relayID, err := transport.GenerateX25519Identity()
	if err != nil {
		t.Fatalf("GenerateX25519Identity: %v", err)
	}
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
			RelayURL:            relayWSURL,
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

	hostCtx, cancelHost := context.WithCancel(context.Background())
	t.Cleanup(cancelHost)
	go func() {
		for hostCtx.Err() == nil {
			stream, aErr := transport.AcceptRelayStream(hostCtx, relayWSURL, relayID.RouteID, relayID, nil)
			if aErr != nil {
				if hostCtx.Err() != nil {
					return
				}
				time.Sleep(15 * time.Millisecond)
				continue
			}
			serveHostStream(hostCtx, stream)
			_ = stream.Close()
		}
	}()
	deadline := time.Now().Add(2 * time.Second)
	for relayHub.ActiveRoutes() == 0 && time.Now().Before(deadline) {
		time.Sleep(15 * time.Millisecond)
	}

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
		RelayURL:              relayWSURL,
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
			RelayURL:            "wss://relay.skein.example.net/v1/route",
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
		preview["relay_url"] != "wss://relay.skein.example.net/v1/route" ||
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
	relayOnlyRaw := `{"schema_version":"v1","host_name":"relay-only","relay":{"relay_url":"wss://relay.example.net/v1/route","route_id":"rt_only"}}`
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
		relayOnlyPreview["relay_url"] != "wss://relay.example.net/v1/route" ||
		relayOnlyPreview["relay_route_id"] != "rt_only" {
		t.Fatalf("unexpected relay-only preview: %+v", relayOnlyPreview)
	}

	// 10. Relay-only with only route_id or only relay_url must be rejected by both preview and register.
	for _, partialRelayRaw := range []string{
		`{"schema_version":"v1","host_name":"partial-route","relay":{"route_id":"rt_only"}}`,
		`{"schema_version":"v1","host_name":"partial-url","relay":{"relay_url":"wss://relay.example.net/v1/route"}}`,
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
		`{"schema_version":"v1","host_name":"wss-partial-url","wss_url":"wss://100.84.12.9:49280/ws","relay":{"relay_url":"wss://relay.example.net/v1/route"}}`,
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
	relayHub := relay.NewHub(16)
	relaySrv := httptest.NewServer(relay.NewWSHandler(relayHub))
	t.Cleanup(relaySrv.Close)
	relayWSURL := "ws://" + strings.TrimPrefix(relaySrv.URL, "http://") + "/v1/route"

	relayID, err := transport.GenerateX25519Identity()
	if err != nil {
		t.Fatalf("GenerateX25519Identity: %v", err)
	}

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

	hostCtx, cancelHost := context.WithCancel(context.Background())
	t.Cleanup(cancelHost)
	go func() {
		for hostCtx.Err() == nil {
			stream, aErr := transport.AcceptRelayStream(hostCtx, relayWSURL, relayID.RouteID, relayID, nil)
			if aErr != nil {
				if hostCtx.Err() != nil {
					return
				}
				time.Sleep(15 * time.Millisecond)
				continue
			}
			serveHostStream(hostCtx, stream)
			_ = stream.Close()
		}
	}()
	deadline := time.Now().Add(2 * time.Second)
	for relayHub.ActiveRoutes() == 0 && time.Now().Before(deadline) {
		time.Sleep(15 * time.Millisecond)
	}

	bridge := mobile.NewBridge(&captureListener{})
	defer bridge.Close()

	host := protocol.HostInfo{
		ID:                  "host-mobile-rpc",
		Name:                "mobile-rpc",
		Mode:                protocol.TransportRelay,
		Address:             relayWSURL,
		RelayURL:            relayWSURL,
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
	relayHub := relay.NewHub(16)
	relaySrv := httptest.NewServer(relay.NewWSHandler(relayHub))
	t.Cleanup(relaySrv.Close)
	relayWSURL := "ws://" + strings.TrimPrefix(relaySrv.URL, "http://") + "/v1/route"

	relayID, err := transport.GenerateX25519Identity()
	if err != nil {
		t.Fatalf("GenerateX25519Identity: %v", err)
	}

	var (
		mu              sync.Mutex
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
			_ = stream.WriteFrame(ctx, out)
		}
	}

	hostCtx, cancelHost := context.WithCancel(context.Background())
	t.Cleanup(cancelHost)
	go func() {
		for hostCtx.Err() == nil {
			stream, aErr := transport.AcceptRelayStream(hostCtx, relayWSURL, relayID.RouteID, relayID, nil)
			if aErr != nil {
				if hostCtx.Err() != nil {
					return
				}
				time.Sleep(15 * time.Millisecond)
				continue
			}
			serveHostStream(hostCtx, stream)
			_ = stream.Close()
		}
	}()
	deadline := time.Now().Add(2 * time.Second)
	for relayHub.ActiveRoutes() == 0 && time.Now().Before(deadline) {
		time.Sleep(15 * time.Millisecond)
	}

	bridge := mobile.NewBridge(&captureListener{})
	defer bridge.Close()

	host := protocol.HostInfo{
		ID:                  "host-ma-mobile",
		Name:                "ma-mobile",
		Mode:                protocol.TransportRelay,
		Address:             relayWSURL,
		RelayURL:            relayWSURL,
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
	relayHub := relay.NewHub(16)
	relaySrv := httptest.NewServer(relay.NewWSHandler(relayHub))
	t.Cleanup(relaySrv.Close)
	relayWSURL := "ws://" + strings.TrimPrefix(relaySrv.URL, "http://") + "/v1/route"

	relayID, err := transport.GenerateX25519Identity()
	if err != nil {
		t.Fatalf("GenerateX25519Identity: %v", err)
	}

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

	hostCtx, cancelHost := context.WithCancel(context.Background())
	t.Cleanup(cancelHost)
	go func() {
		for hostCtx.Err() == nil {
			stream, aErr := transport.AcceptRelayStream(hostCtx, relayWSURL, relayID.RouteID, relayID, nil)
			if aErr != nil {
				if hostCtx.Err() != nil {
					return
				}
				time.Sleep(15 * time.Millisecond)
				continue
			}
			serveHostStream(hostCtx, stream)
			_ = stream.Close()
		}
	}()
	deadline := time.Now().Add(2 * time.Second)
	for relayHub.ActiveRoutes() == 0 && time.Now().Before(deadline) {
		time.Sleep(15 * time.Millisecond)
	}

	listener := &captureListener{}
	bridge := mobile.NewBridge(listener)
	defer bridge.Close()

	host := protocol.HostInfo{
		ID:                  "host-peer-mob",
		Name:                "peer-mob",
		Mode:                protocol.TransportRelay,
		Address:             relayWSURL,
		RelayURL:            relayWSURL,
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
	if err := json.Unmarshal([]byte(polJSON), &pol); err != nil || pol.Policy != protocol.PeerPolicyAmbientRead {
		t.Fatalf("unexpected GetPeerPolicyJSON: %s (err=%v)", polJSON, err)
	}

	newMode := protocol.PeerPolicyAskOnWake
	steer := true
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
		polAfter.Policy != protocol.PeerPolicyAskOnWake || !polAfter.SteerOnConflict || polAfter.TokenCap != 600 {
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
