// Package daemon implements the headless JSON-RPC 2.0 router, monotonic EventHub,
// multi-session harness Orchestrator, Global Approval Queue, binary PTY WebSocket
// bridge, and multi-transport server (loopback WS, pinned TLS 1.3 WSS, and outbound
// E2EE blind-forwarding Relay) for skeind.
//
// Hard Invariants:
//   - Zero dependency on github.com/egoist/mygo or any GUI toolkit.
//   - Zero telemetry, zero cloud accounts, zero third-party plaintext relays.
package daemon

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/internal/adapter/pty"
	"github.com/xinghe98/skein/internal/config"
	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/internal/worktree"
	"github.com/xinghe98/skein/pkg/protocol"
)

// Config configures a skeind Server instance.
type Config struct {
	HomeDir         string
	HostID          string
	HostName        string
	DaemonVersion   string
	LoopbackListen  string
	LocalToken      string
	WSSListen       string
	RelayURL        string
	RelayAutoBind   bool
	WriteEndpoint   bool
	Store           *store.Store
	Drivers         []adapter.Driver
	BinaryOverrides map[string]string
	WorktreeMgr        *worktree.Manager
	PTYMgr             *pty.Manager
	ApprovalPolicy     ApprovalBoundaryPolicy
	PeerPolicy         *protocol.PeerPolicy
	SkipCatalogPrewarm bool
}

// Server hosts skeind's orchestration engine across loopback WS, optional TLS 1.3 WSS,
// and optional outbound E2EE Relay streams.
type Server struct {
	homeDir       string
	hostID        string
	hostName      string
	daemonVersion      string
	localToken         string
	writeEndpoint      bool
	skipCatalogPrewarm bool

	store       *store.Store
	ownsStore   bool
	hub         *EventHub
	approvals   *ApprovalQueue
	worktreeMgr *worktree.Manager
	ptyMgr       *pty.Manager
	orch         *Orchestrator
	pairingMgr   *transport.PairingManager
	peerAuth     *PeerAuthManager
	peerPresence *PeerPresenceTracker
	peerCoord    *PeerCoordinator

	loopbackListenCfg string
	wssListenCfg      string
	relayURLCfg       string
	relayAutoBind     bool

	addrMu      sync.RWMutex
	loopbackLn  net.Listener
	loopbackSrv *http.Server
	wssLn       net.Listener
	wssSrv      *http.Server

	certFingerprint string
	relayIdentity   transport.RelayIdentity
	relayEndpoint   *protocol.RelayEndpoint

	connsMu sync.RWMutex
	conns   map[*rpcConn]struct{}

	shutdownOnce sync.Once
	shutdownCh   chan struct{}
	relayCancel  context.CancelFunc
	bgWG         sync.WaitGroup
}

// NewServer initializes a skeind Server and wires Store, EventHub, ApprovalQueue,
// WorktreeManager (with OnBeforeRemove session/PTY cleanup), PTYManager, and Orchestrator.
func NewServer(ctx context.Context, cfg Config) (*Server, error) {
	homeDir := strings.TrimSpace(cfg.HomeDir)
	if homeDir == "" {
		var err error
		homeDir, err = config.ResolveHomeDir()
		if err != nil {
			return nil, err
		}
	} else {
		homeDir = filepath.Clean(homeDir)
		if err := os.MkdirAll(homeDir, 0o700); err != nil {
			return nil, fmt.Errorf("daemon: create home dir %q: %w", homeDir, err)
		}
	}

	hostName := strings.TrimSpace(cfg.HostName)
	if hostName == "" {
		if h, err := os.Hostname(); err == nil && strings.TrimSpace(h) != "" {
			hostName = strings.TrimSpace(h)
		} else {
			hostName = "localhost"
		}
	}
	hostID := strings.TrimSpace(cfg.HostID)
	if hostID == "" {
		hostID = "local"
	}
	version := strings.TrimSpace(cfg.DaemonVersion)
	if version == "" {
		version = "0.1.0-wave2"
	}

	localToken := strings.TrimSpace(cfg.LocalToken)
	if localToken == "" {
		var err error
		localToken, err = transport.GenerateBearerToken()
		if err != nil {
			return nil, err
		}
	}

	st := cfg.Store
	ownsStore := false
	if st == nil {
		var err error
		st, err = store.Open(ctx, filepath.Join(homeDir, "state.db"))
		if err != nil {
			return nil, err
		}
		ownsStore = true
	}

	hub := NewEventHub(defaultSubscriberBuffer)
	approvals := NewApprovalQueue(st, hub)
	approvals.SetBoundaryPolicy(cfg.ApprovalPolicy)

	wtMgr := cfg.WorktreeMgr
	if wtMgr == nil {
		wtMgr = worktree.NewManager("")
	}
	ptyMgr := cfg.PTYMgr
	if ptyMgr == nil {
		ptyMgr = pty.NewManager()
	}

	orch := NewOrchestrator(OrchestratorConfig{
		HomeDir:         homeDir,
		HostID:          hostID,
		Store:           st,
		Hub:             hub,
		Approvals:       approvals,
		WorktreeMgr:     wtMgr,
		Drivers:         cfg.Drivers,
		BinaryOverrides: cfg.BinaryOverrides,
	})

	prevBeforeRemove := wtMgr.OnBeforeRemove
	wtMgr.OnBeforeRemove = func(rmCtx context.Context, worktreePath string) error {
		var errs []error
		if prevBeforeRemove != nil {
			if err := prevBeforeRemove(rmCtx, worktreePath); err != nil {
				errs = append(errs, err)
			}
		}
		if err := orch.CloseSessionsInWorktree(rmCtx, worktreePath); err != nil {
			errs = append(errs, err)
		}
		if err := ptyMgr.CloseByPathPrefix(worktreePath); err != nil {
			errs = append(errs, err)
		}
		return errors.Join(errs...)
	}

	loopbackListen := strings.TrimSpace(cfg.LoopbackListen)
	if loopbackListen == "" {
		loopbackListen = "127.0.0.1:0"
	}

	defaultPeerPolicy := resolveDefaultPeerPolicy(homeDir, cfg.PeerPolicy)

	srv := &Server{
		homeDir:            homeDir,
		hostID:             hostID,
		hostName:           hostName,
		daemonVersion:      version,
		localToken:         localToken,
		writeEndpoint:      cfg.WriteEndpoint,
		skipCatalogPrewarm: cfg.SkipCatalogPrewarm,
		store:              st,
		ownsStore:          ownsStore,
		hub:                hub,
		approvals:          approvals,
		worktreeMgr:        wtMgr,
		ptyMgr:             ptyMgr,
		orch:               orch,
		loopbackListenCfg:  loopbackListen,
		wssListenCfg:       strings.TrimSpace(cfg.WSSListen),
		relayURLCfg:        strings.TrimSpace(cfg.RelayURL),
		relayAutoBind:      cfg.RelayAutoBind,
		conns:              make(map[*rpcConn]struct{}),
		shutdownCh:         make(chan struct{}),
	}

	srv.peerAuth = NewPeerAuthManager(homeDir, func() (string, string) {
		addr := srv.LoopbackAddr()
		if addr == "" {
			return "", ""
		}
		return "http://" + addr, "ws://" + addr + "/ws"
	})
	srv.peerPresence = NewPeerPresenceTracker(ctx, PeerPresenceConfig{
		Store: st,
		Hub:   hub,
	})
	srv.peerCoord = NewPeerCoordinator(PeerCoordinatorConfig{
		Store:         st,
		Hub:           hub,
		Orch:          orch,
		Approvals:     approvals,
		WorktreeMgr:   wtMgr,
		Presence:      srv.peerPresence,
		DefaultPolicy: defaultPeerPolicy,
	})
	srv.peerPresence.SetPolicyResolver(srv.peerCoord.ResolveEffectivePolicy)
	srv.peerPresence.SetOnOverlapUpdated(func(projectID string, overlaps []protocol.FileOverlap) {
		orch.goBg(func() {
			if orch.bgCtx.Err() != nil {
				return
			}
			polCtx, cancel := context.WithTimeout(orch.bgCtx, 3*time.Second)
			pol := srv.peerCoord.ResolveEffectivePolicy(polCtx, projectID)
			orch.HandlePeerOverlapsUpdated(polCtx, projectID, overlaps, pol)
			cancel()
		})
	})

	orch.SetSessionEnvBuilder(srv.peerAuth.BuildSessionEnv)
	orch.SetPeerAwarenessProvider(srv.peerPresence)
	orch.SetOnSessionClosed(func(sessionID string) {
		srv.peerAuth.RevokeSession(sessionID)
		srv.closePeerConnsForSession(sessionID)
		srv.peerCoord.ClearSessionState(sessionID)
	})
	orch.SetOnHarnessesUpdated(srv.broadcastHarnessesUpdated)
	return srv, nil
}

// Start binds the loopback listener, optional TLS 1.3 WSS listener, optional outbound
// E2EE Relay host loop, and writes <HomeDir>/daemon.json (0600) when WriteEndpoint is enabled.
func (s *Server) Start(ctx context.Context) error {
	loopbackLn, err := net.Listen("tcp", s.loopbackListenCfg)
	if err != nil {
		return fmt.Errorf("daemon: listen loopback %q: %w", s.loopbackListenCfg, err)
	}
	s.addrMu.Lock()
	s.loopbackLn = loopbackLn
	s.addrMu.Unlock()

	var wssURL string
	if s.wssListenCfg != "" {
		cert, fp, tlsErr := transport.EnsureTLSIdentity(filepath.Join(s.homeDir, "tls"))
		if tlsErr != nil {
			_ = loopbackLn.Close()
			return fmt.Errorf("daemon: ensure TLS identity: %w", tlsErr)
		}
		s.certFingerprint = fp

		rawWSSLn, listenErr := net.Listen("tcp", s.wssListenCfg)
		if listenErr != nil {
			_ = loopbackLn.Close()
			return fmt.Errorf("daemon: listen WSS %q: %w", s.wssListenCfg, listenErr)
		}
		tlsCfg := &tls.Config{
			MinVersion:   tls.VersionTLS13,
			Certificates: []tls.Certificate{cert},
		}
		s.wssLn = tls.NewListener(rawWSSLn, tlsCfg)
		wssURL = "wss://" + rawWSSLn.Addr().String() + "/ws"
	}

	if s.relayURLCfg != "" {
		relayID, idErr := transport.EnsureRelayIdentity(filepath.Join(s.homeDir, "relay_identity.json"))
		if idErr != nil {
			_ = loopbackLn.Close()
			if s.wssLn != nil {
				_ = s.wssLn.Close()
			}
			return fmt.Errorf("daemon: ensure relay identity: %w", idErr)
		}
		s.relayIdentity = relayID
		s.relayEndpoint = &protocol.RelayEndpoint{
			RelayURL:            s.relayURLCfg,
			RouteID:             relayID.RouteID,
			HostPublicKeyX25519: relayID.PublicKeyX25519,
		}
	}

	s.pairingMgr = transport.NewPairingManager(transport.PairingConfig{
		HostID:                s.hostID,
		HostName:              s.hostName,
		WSSURL:                wssURL,
		CertFingerprintSHA256: s.certFingerprint,
		Relay:                 s.relayEndpoint,
		DaemonVersion:         s.daemonVersion,
	}, s.store)

	s.loopbackSrv = &http.Server{
		Handler:           s.buildHTTPMux(protocol.TransportLocal),
		ReadHeaderTimeout: 10 * time.Second,
	}
	s.bgWG.Add(1)
	go func() {
		defer s.bgWG.Done()
		_ = s.loopbackSrv.Serve(s.loopbackLn)
	}()

	if s.wssLn != nil {
		s.wssSrv = &http.Server{
			Handler:           s.buildHTTPMux(protocol.TransportWSS),
			ReadHeaderTimeout: 10 * time.Second,
		}
		s.bgWG.Add(1)
		go func() {
			defer s.bgWG.Done()
			_ = s.wssSrv.Serve(s.wssLn)
		}()
	}

	if s.relayEndpoint != nil && s.relayAutoBind {
		relayCtx, cancelRelay := context.WithCancel(ctx)
		s.relayCancel = cancelRelay
		s.bgWG.Add(1)
		go func() {
			defer s.bgWG.Done()
			s.serveOutboundRelayLoop(relayCtx)
		}()
	}

	if s.writeEndpoint {
		ep := protocol.DaemonEndpointFile{
			PID:           os.Getpid(),
			ListenAddr:    s.LoopbackAddr(),
			WSURL:         s.LoopbackWSURL(),
			Token:         s.localToken,
			DaemonVersion: s.daemonVersion,
			SchemaVersion: protocol.SchemaVersion,
			StartedAt:     time.Now().UTC(),
		}
		if err := config.WriteDaemonEndpoint(s.homeDir, ep); err != nil {
			_ = s.Shutdown(context.Background())
			return err
		}
	}

	if !s.skipCatalogPrewarm {
		s.orch.PrewarmModelCatalogs()
	}

	return nil
}

// LoopbackAddr returns the bound TCP address of the loopback listener (`host:port`).
func (s *Server) LoopbackAddr() string {
	s.addrMu.RLock()
	ln := s.loopbackLn
	s.addrMu.RUnlock()
	if ln == nil {
		return ""
	}
	return ln.Addr().String()
}

// LoopbackWSURL returns the full `ws://<host>:<port>/ws` URL of the loopback listener.
func (s *Server) LoopbackWSURL() string {
	addr := s.LoopbackAddr()
	if addr == "" {
		return ""
	}
	return "ws://" + addr + "/ws"
}

// LocalToken returns the 256-bit local bearer secret.
func (s *Server) LocalToken() string { return s.localToken }

// WSSAddr returns the bound TCP address of the optional TLS 1.3 WSS listener.
func (s *Server) WSSAddr() string {
	if s.wssLn == nil {
		return ""
	}
	return s.wssLn.Addr().String()
}

// WSSURL returns the `wss://<host>:<port>/ws` URL when Direct WSS is active.
func (s *Server) WSSURL() string {
	addr := s.WSSAddr()
	if addr == "" {
		return ""
	}
	return "wss://" + addr + "/ws"
}

// CertFingerprintSHA256 returns the `"sha256:<64-hex>"` fingerprint of the WSS certificate.
func (s *Server) CertFingerprintSHA256() string { return s.certFingerprint }

// RelayEndpoint returns a copy of the configured E2EE Relay endpoint metadata, or nil.
func (s *Server) RelayEndpoint() *protocol.RelayEndpoint {
	if s.relayEndpoint == nil {
		return nil
	}
	cp := *s.relayEndpoint
	return &cp
}

// PairingManager returns the active PairingManager.
func (s *Server) PairingManager() *transport.PairingManager { return s.pairingMgr }

// Store returns the backing SQLite event-sourced Store.
func (s *Server) Store() *store.Store { return s.store }

// Orchestrator returns the Session Orchestrator.
func (s *Server) Orchestrator() *Orchestrator { return s.orch }

// EventHub returns the daemon EventHub.
func (s *Server) EventHub() *EventHub { return s.hub }

// PeerAuth returns the session-scoped peer credential manager.
func (s *Server) PeerAuth() *PeerAuthManager { return s.peerAuth }

// PeerPresence returns the real-time peer presence and overlap tracker.
func (s *Server) PeerPresence() *PeerPresenceTracker { return s.peerPresence }

// PeerCoordinator returns the peer collaboration business-logic coordinator.
func (s *Server) PeerCoordinator() *PeerCoordinator { return s.peerCoord }

// Shutdown gracefully stops all listeners, active RPC streams, harness subprocesses,
// PTY sessions, and removes <HomeDir>/daemon.json if written by this Server.
func (s *Server) Shutdown(ctx context.Context) error {
	var shutdownErr error
	s.shutdownOnce.Do(func() {
		close(s.shutdownCh)

		if s.writeEndpoint {
			_ = os.Remove(filepath.Join(s.homeDir, config.DaemonEndpointFileName))
		}
		if s.relayCancel != nil {
			s.relayCancel()
		}

		var errs []error
		if s.loopbackSrv != nil {
			if err := s.loopbackSrv.Shutdown(ctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errs = append(errs, err)
			}
		}
		if s.wssSrv != nil {
			if err := s.wssSrv.Shutdown(ctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errs = append(errs, err)
			}
		}

		s.closeAllConns()
		s.approvals.Close()

		if err := s.orch.Close(); err != nil {
			errs = append(errs, err)
		}
		if err := s.ptyMgr.CloseAll(); err != nil {
			errs = append(errs, err)
		}

		if s.peerPresence != nil {
			s.peerPresence.Close()
		}
		if s.peerAuth != nil {
			s.peerAuth.RevokeAll()
		}

		s.bgWG.Wait()

		if s.ownsStore && s.store != nil {
			if err := s.store.Close(); err != nil {
				errs = append(errs, err)
			}
		}
		shutdownErr = errors.Join(errs...)
	})
	return shutdownErr
}

func (s *Server) buildHTTPMux(mode protocol.TransportMode) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(protocol.AuthHandshakeResponse{
			HostID:        s.hostID,
			HostName:      s.hostName,
			DaemonVersion: s.daemonVersion,
			SchemaVersion: protocol.SchemaVersion,
			CurrentSeq:    s.store.CurrentSeq(),
			ZeroTelemetry: true,
		})
	})
	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		s.handleRPCWebSocket(w, r, mode)
	})
	mux.HandleFunc("/ws/pty/", s.handlePTYWebSocket)
	return mux
}

func (s *Server) handleRPCWebSocket(w http.ResponseWriter, r *http.Request, mode protocol.TransportMode) {
	var prePrincipal authPrincipal
	if hdrToken := transport.ExtractBearerToken(r); hdrToken != "" {
		p, err := s.verifyConnectionToken(r.Context(), mode, hdrToken)
		if err != nil {
			writeHTTPJSONError(w, http.StatusUnauthorized, err)
			return
		}
		prePrincipal = p
	}

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true,
	})
	if err != nil {
		return
	}
	stream := transport.NewWSStream(conn, mode, nil)
	defer func() { _ = stream.Close() }()

	s.serveRPCStream(r.Context(), stream, prePrincipal)
}

func (s *Server) serveOutboundRelayLoop(ctx context.Context) {
	backoff := 50 * time.Millisecond
	for {
		if ctx.Err() != nil {
			return
		}
		stream, err := transport.AcceptRelayStream(
			ctx,
			s.relayURLCfg,
			s.relayIdentity.RouteID,
			s.relayIdentity,
			nil,
		)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
			if backoff < time.Second {
				backoff = min(time.Second, backoff*2)
			}
			continue
		}
		backoff = 50 * time.Millisecond

		// Serve the active E2EE Relay stream until closed, then immediately re-bind
		// the host route on skein-relay for subsequent client connections.
		s.serveRPCStream(ctx, stream, authPrincipal{})
		_ = stream.Close()
	}
}

func (s *Server) verifyConnectionToken(ctx context.Context, mode protocol.TransportMode, candidate string) (authPrincipal, error) {
	trimmed := strings.TrimSpace(candidate)
	if trimmed == "" {
		return authPrincipal{}, protocol.NewRPCError(protocol.CodeUnauthorized, protocol.ErrUnauthorized, "missing bearer token", nil)
	}
	if err := s.verifyBearerOrPairedToken(ctx, trimmed); err == nil {
		return authPrincipal{role: authRoleAdmin}, nil
	}
	// Security invariant: SKEIN_PEER_TOKEN is strictly restricted to TransportLocal loopback.
	// TransportWSS and TransportRelay MUST always reject peer tokens.
	if mode == protocol.TransportLocal && s.peerAuth != nil {
		if pp, ok := s.peerAuth.VerifyPeerToken(trimmed); ok {
			return authPrincipal{
				role:      authRolePeer,
				sessionID: pp.SessionID,
				projectID: pp.ProjectID,
				token:     trimmed,
			}, nil
		}
	}
	return authPrincipal{}, protocol.NewRPCError(protocol.CodeUnauthorized, protocol.ErrUnauthorized, "invalid or revoked bearer token", nil)
}

func (s *Server) verifyBearerOrPairedToken(ctx context.Context, candidate string) error {
	trimmed := strings.TrimSpace(candidate)
	if trimmed == "" {
		return protocol.NewRPCError(protocol.CodeUnauthorized, protocol.ErrUnauthorized, "missing bearer token", nil)
	}
	if transport.VerifyBearerToken(s.localToken, trimmed) {
		return nil
	}
	if s.pairingMgr != nil {
		if ok, err := s.pairingMgr.VerifyToken(ctx, trimmed); err == nil && ok {
			return nil
		}
	} else if s.store != nil {
		if ok, err := s.store.VerifyPairedToken(ctx, trimmed); err == nil && ok {
			return nil
		}
	}
	return protocol.NewRPCError(protocol.CodeUnauthorized, protocol.ErrUnauthorized, "invalid or revoked bearer token", nil)
}

func (s *Server) hostInfoSnapshot(mode protocol.TransportMode) protocol.HostInfo {
	addr := s.LoopbackWSURL()
	if mode == protocol.TransportWSS && s.WSSURL() != "" {
		addr = s.WSSURL()
	}
	var relayURL, routeID, pubKey string
	if s.relayEndpoint != nil {
		relayURL = s.relayEndpoint.RelayURL
		routeID = s.relayEndpoint.RouteID
		pubKey = s.relayEndpoint.HostPublicKeyX25519
	}
	return protocol.HostInfo{
		ID:                    s.hostID,
		Name:                  s.hostName,
		Mode:                  mode,
		Address:               addr,
		RelayURL:              relayURL,
		RelayRouteID:          routeID,
		CertFingerprintSHA256: s.certFingerprint,
		HostPublicKeyX25519:   pubKey,
		Connected:             true,
		DaemonVersion:         s.daemonVersion,
		ZeroTelemetry:         true,
	}
}

func (s *Server) registerConn(c *rpcConn) {
	s.connsMu.Lock()
	s.conns[c] = struct{}{}
	s.connsMu.Unlock()
}

func (s *Server) unregisterConn(c *rpcConn) {
	s.connsMu.Lock()
	delete(s.conns, c)
	s.connsMu.Unlock()
}

func (s *Server) closeAllConns() {
	s.connsMu.Lock()
	list := make([]*rpcConn, 0, len(s.conns))
	for c := range s.conns {
		list = append(list, c)
	}
	s.connsMu.Unlock()

	for _, c := range list {
		_ = c.stream.Close()
	}
}

func (s *Server) closePeerConnsForSession(sessionID string) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return
	}
	s.connsMu.RLock()
	var matched []*rpcConn
	for c := range s.conns {
		p := c.getPrincipal()
		if p.isPeer() && p.sessionID == sessionID {
			matched = append(matched, c)
		}
	}
	s.connsMu.RUnlock()

	for _, c := range matched {
		_ = c.stream.Close()
	}
}

func resolveDefaultPeerPolicy(homeDir string, explicit *protocol.PeerPolicy) protocol.PeerPolicy {
	if explicit != nil && explicit.Validate() == nil {
		return *explicit
	}
	if trimmed := strings.TrimSpace(homeDir); trimmed != "" {
		cfgPath := filepath.Join(trimmed, config.ConfigFileName)
		if _, err := os.Stat(cfgPath); err == nil {
			if mgr, _, loadErr := config.NewManager(trimmed); mgr != nil && loadErr == nil {
				pol := mgr.Current().Config.Peer.ToProtocol()
				if pol.Validate() == nil {
					return pol
				}
			}
		}
	}
	return config.DefaultConfig().Peer.ToProtocol()
}

func (s *Server) broadcastHarnessesUpdated(harnesses []protocol.HarnessInfo) {
	select {
	case <-s.shutdownCh:
		return
	default:
	}
	notif, err := protocol.NewNotification(
		protocol.NotifyHarnessesUpdated,
		protocol.HarnessesUpdatedPayload{Harnesses: harnesses},
	)
	if err != nil {
		return
	}
	raw, err := json.Marshal(notif)
	if err != nil {
		return
	}
	s.broadcastNotification(raw)
}

func (s *Server) broadcastNotification(raw []byte) {
	select {
	case <-s.shutdownCh:
		return
	default:
	}
	s.connsMu.RLock()
	list := make([]*rpcConn, 0, len(s.conns))
	for c := range s.conns {
		if c.isAdmin() {
			list = append(list, c)
		}
	}
	s.connsMu.RUnlock()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, c := range list {
		_ = c.writeRaw(ctx, raw)
	}
}
