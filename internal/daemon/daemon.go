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
	"crypto/subtle"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/internal/adapter/pty"
	"github.com/xinghe98/skein/internal/config"
	"github.com/xinghe98/skein/internal/office"
	"github.com/xinghe98/skein/internal/pricing"
	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/internal/transport/apns"
	"github.com/xinghe98/skein/internal/worktree"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	// DefaultWSSPort is the stable default TCP port used when skeind hot-starts
	// or auto-restores its zero-config TLS 1.3 WSS listener for LAN / WireGuard pairing.
	DefaultWSSPort       = 49280
	wssPortStateFileName = "wss_port"
)

// Config configures a skeind Server instance.
type Config struct {
	HomeDir            string
	HostID             string
	HostName           string
	DaemonVersion      string
	LoopbackListen     string
	LocalToken         string
	WSSListen          string
	WSSPublicURL       string
	DisableAutoWSS     bool
	RelayURL           string
	RelayKey           string
	RelayAutoBind       bool
	RelayProvider       transport.RelayProvider
	PushSender          transport.RelayPushSender
	DirectAPNSSender    transport.RelayPushSender
	APNSKeyPath         string
	APNSKeyPEM          string
	APNSKeyID           string
	APNSTeamID          string
	APNSTopic           string
	WriteEndpoint       bool
	Store              *store.Store
	Drivers            []adapter.Driver
	BinaryOverrides    map[string]string
	UpgradeCommands    map[string][]string
	WorktreeMgr        *worktree.Manager
	PTYMgr             *pty.Manager
	ApprovalPolicy     ApprovalBoundaryPolicy
	PeerPolicy         *protocol.PeerPolicy
	ModelRoles         map[string]protocol.ModelRoleConfig
	DefaultLocale       string
	SkipCatalogPrewarm  bool
	EnableOnlinePricing bool
	PricingManager      *pricing.Manager
	UpdatesDir          string
	UpdatesURL          string
	UpdatesURLPinned    bool
	UpdateProvider      UpdateProvider
	UpdatePollInterval  time.Duration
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

	store          *store.Store
	ownsStore      bool
	pricingMgr     *pricing.Manager
	ownsPricingMgr bool
	hub            *EventHub
	approvals   *ApprovalQueue
	worktreeMgr *worktree.Manager
	ptyMgr       *pty.Manager
	orch         *Orchestrator
	pairingMgr   *transport.PairingManager
	peerAuth      *PeerAuthManager
	peerPresence  *PeerPresenceTracker
	peerCoord     *PeerCoordinator
	roleMgr       *RoleManager
	projectIcons   *projectIconManager
	pushDispatcher *PushDispatcher
	folderTracker     *office.FolderTracker
	updateMgr         *updateManager
	harnessUpgradeMgr *HarnessUpgradeManager

	folderBaseMu       sync.Mutex
	folderBaselines    map[string]bool
	folderBaseInFlight map[string]chan struct{}

	gitCloneMu       sync.Mutex
	gitCloneInFlight map[string]chan struct{}

	toolchainMu       sync.Mutex
	toolchainCache    protocol.OfficeToolchainReport
	toolchainCachedAt time.Time

	loopbackListenCfg string
	wssListenCfg      string
	wssPublicURLCfg   string
	disableAutoWSS    bool
	relayURLCfg       string
	relayKeyCfg       string
	relayAutoBind      bool
	relayProvider      transport.RelayProvider
	relayMu            sync.RWMutex
	relayListener      *transport.RelayHostListener
	pushSenderOverride transport.RelayPushSender
	directAPNSSender   transport.RelayPushSender
	directAPNSError    string

	wssStartMu   sync.Mutex
	shuttingDown bool

	addrMu           sync.RWMutex
	loopbackLn       net.Listener
	loopbackSrv      *http.Server
	wssLn            net.Listener
	wssSrv           *http.Server
	certFingerprint  string
	wssBoundIP       net.IP
	wssBoundPort     int
	wssAdvertisedURL string
	wssCandidates    []string
	relayIdentity    transport.RelayIdentity
	relayEndpoint    *protocol.RelayEndpoint

	connsMu sync.RWMutex
	conns   map[*rpcConn]struct{}

	shutdownOnce sync.Once
	shutdownCh   chan struct{}
	shutdownDone chan struct{}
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
		version = "0.1.51-wave2"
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

	pricingMgr := cfg.PricingManager
	ownsPricingMgr := false
	if pricingMgr == nil && cfg.EnableOnlinePricing {
		pricingMgr = pricing.NewManager(pricing.Config{HomeDir: homeDir})
		ownsPricingMgr = true
	}
	if pricingMgr != nil {
		st.SetPricingResolver(pricingMgr)
	}

	hub := NewEventHub(defaultSubscriberBuffer)
	approvals := NewApprovalQueue(st, hub)
	effectiveApprovalPolicy := resolveApprovalBoundaryPolicy(homeDir, cfg.ApprovalPolicy)
	approvals.SetBoundaryPolicy(effectiveApprovalPolicy)

	wtMgr := cfg.WorktreeMgr
	if wtMgr == nil {
		wtMgr = worktree.NewManager("")
	}
	ptyMgr := cfg.PTYMgr
	if ptyMgr == nil {
		ptyMgr = pty.NewManager()
	}
	folderTracker := office.NewFolderTracker()
	backupEnabled := effectiveApprovalPolicy.BackupBeforeOfficeOverwrite

	orch := NewOrchestrator(OrchestratorConfig{
		HomeDir:                     homeDir,
		HostID:                      hostID,
		Store:                       st,
		Hub:                         hub,
		Approvals:                   approvals,
		WorktreeMgr:                 wtMgr,
		FolderTracker:               folderTracker,
		BackupBeforeOfficeOverwrite: &backupEnabled,
		PricingResolver:             pricingMgr,
		Drivers:                     cfg.Drivers,
		BinaryOverrides:             cfg.BinaryOverrides,
		DefaultLocale:               cfg.DefaultLocale,
	})
	approvals.SetOnBeforeFileEdit(orch.BackupOfficeFilesBeforeEdit)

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
	defaultModelRoles := resolveDefaultModelRoles(homeDir, cfg.ModelRoles)
	updatesDir := strings.TrimSpace(cfg.UpdatesDir)
	if updatesDir == "" {
		updatesDir = filepath.Join(homeDir, "updates")
	} else {
		updatesDir = filepath.Clean(updatesDir)
	}
	updateProvider := cfg.UpdateProvider
	if updateProvider == nil {
		updatesURL := strings.TrimSpace(cfg.UpdatesURL)
		if updatesURL == "" && !cfg.UpdatesURLPinned {
			updatesURL = resolveConfigUpdatesURL(homeDir)
		}
		updateProvider = newCompositeUpdateProvider(
			updatesDir,
			updatesURL,
			cfg.UpdatesURLPinned,
			homeDir,
			cfg.UpdatePollInterval,
		)
	}
	updateMgr := newUpdateManager(updateProvider, updatesDir, cfg.UpdatePollInterval)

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
		pricingMgr:         pricingMgr,
		ownsPricingMgr:     ownsPricingMgr,
		hub:                hub,
		approvals:          approvals,
		worktreeMgr:        wtMgr,
		ptyMgr:             ptyMgr,
		orch:               orch,
		folderTracker:      folderTracker,
		updateMgr:          updateMgr,
		folderBaselines:    make(map[string]bool),
		loopbackListenCfg:  loopbackListen,
		wssListenCfg:       strings.TrimSpace(cfg.WSSListen),
		wssPublicURLCfg:    strings.TrimSpace(cfg.WSSPublicURL),
		disableAutoWSS:     cfg.DisableAutoWSS,
		relayURLCfg:        strings.TrimSpace(cfg.RelayURL),
		relayKeyCfg:        strings.TrimSpace(cfg.RelayKey),
		relayAutoBind:      cfg.RelayAutoBind,
		relayProvider:      cfg.RelayProvider,
		pushSenderOverride: cfg.PushSender,
		directAPNSSender:   cfg.DirectAPNSSender,
		conns:              make(map[*rpcConn]struct{}),
		shutdownCh:         make(chan struct{}),
		shutdownDone:       make(chan struct{}),
	}

	srv.peerAuth = NewPeerAuthManager(homeDir, func() (string, string) {
		addr := srv.LoopbackAddr()
		if addr == "" {
			return "", ""
		}
		return "http://" + addr, "ws://" + addr + "/ws"
	})
	srv.roleMgr = NewRoleManager(RoleManagerConfig{
		Store:        st,
		Orch:         orch,
		DefaultRoles: defaultModelRoles,
		OnUpdated:    srv.broadcastRolesUpdated,
	})
	srv.harnessUpgradeMgr = NewHarnessUpgradeManager(
		hostID,
		orch,
		cfg.UpgradeCommands,
		srv.broadcastHarnessUpgradeUpdated,
	)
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
		FolderTracker: folderTracker,
		Presence:      srv.peerPresence,
		RoleMgr:       srv.roleMgr,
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
	orch.SetSessionMentionResolver(srv.peerCoord)
	orch.SetRoleMentionResolver(srv.peerCoord)
	orch.SetDirectRoleDispatcher(srv.peerCoord)
	orch.SetOnEphemeralChildTornDown(srv.peerCoord.HandleEphemeralChildTornDown)
	orch.SetOnSessionClosed(func(sessionID string) {
		srv.peerAuth.RevokeSession(sessionID)
		srv.closePeerConnsForSession(sessionID)
		srv.peerCoord.ClearSessionState(sessionID)
	})
	if srv.directAPNSSender == nil {
		apnsCfg := apns.Config{
			KeyPath:      strings.TrimSpace(cfg.APNSKeyPath),
			KeyPEM:       strings.TrimSpace(cfg.APNSKeyPEM),
			KeyID:        strings.TrimSpace(cfg.APNSKeyID),
			TeamID:       strings.TrimSpace(cfg.APNSTeamID),
			DefaultTopic: strings.TrimSpace(cfg.APNSTopic),
		}
		if apnsCfg.HasAnyConfig() {
			apnsClient, apnsErr := apns.NewClient(apnsCfg)
			if apnsErr != nil {
				srv.directAPNSError = apnsErr.Error()
				slog.Warn("skeind direct APNs configuration invalid; falling back to relay push when available", "err", apnsErr)
			} else {
				srv.directAPNSSender = apnsClient
			}
		}
	}

	srv.projectIcons = newProjectIconManager(st, srv.broadcastProjectUpdated, srv.shutdownCh, &srv.bgWG)
	srv.pushDispatcher = NewPushDispatcher(PushDispatcherConfig{
		HostID:             hostID,
		HostName:           hostName,
		Store:              st,
		Hub:                hub,
		Approvals:          approvals,
		SenderProvider:     srv.activePushSender,
		DirectAPNSProvider: srv.activeDirectAPNSSender,
		ShutdownCh:         srv.shutdownCh,
		WG:                 &srv.bgWG,
	})
	orch.SetOnHarnessesUpdated(srv.broadcastHarnessesUpdated)
	orch.SetOnUsageQuotasUpdated(srv.broadcastUsageQuotasUpdated)
	orch.SetOnSessionTurnStarted(srv.projectIcons.ScheduleProbe)
	return srv, nil
}

// Start binds the loopback listener, optional TLS 1.3 WSS listener (explicit or
// zero-config auto-restored when active paired devices exist), optional outbound
// E2EE Relay host loop, and writes <HomeDir>/daemon.json (0600) when WriteEndpoint is enabled.
func (s *Server) Start(ctx context.Context) error {
	if s.peerAuth != nil {
		s.peerAuth.CleanupStaleCredFiles()
	}
	if s.store != nil {
		if n, recErr := s.store.RecoverInterruptedSessionsOnStartup(ctx); recErr != nil {
			slog.Warn("skeind failed to recover interrupted sessions on startup", "err", recErr)
		} else if n > 0 {
			slog.Info("recovered interrupted sessions on startup", "count", n)
		}
	}

	loopbackLn, err := net.Listen("tcp", s.loopbackListenCfg)
	if err != nil {
		return fmt.Errorf("daemon: listen loopback %q: %w", s.loopbackListenCfg, err)
	}
	s.addrMu.Lock()
	s.loopbackLn = loopbackLn
	s.addrMu.Unlock()

	if s.relayURLCfg != "" {
		relayID, idErr := transport.EnsureRelayIdentity(filepath.Join(s.homeDir, "relay_identity.json"))
		if idErr != nil {
			_ = loopbackLn.Close()
			return fmt.Errorf("daemon: ensure relay identity: %w", idErr)
		}
		s.addrMu.Lock()
		s.relayIdentity = relayID
		s.relayEndpoint = &protocol.RelayEndpoint{
			RelayURL:            s.relayURLCfg,
			RouteID:             relayID.RouteID,
			HostPublicKeyX25519: relayID.PublicKeyX25519,
		}
		s.addrMu.Unlock()
	}

	s.pairingMgr = transport.NewPairingManager(transport.PairingConfig{
		HostID:        s.hostID,
		HostName:      s.hostName,
		Relay:         s.RelayEndpoint(),
		DaemonVersion: s.daemonVersion,
	}, s.store)

	if s.wssListenCfg != "" {
		s.wssStartMu.Lock()
		wssErr := s.startWSSListenerLocked(s.wssListenCfg, false)
		s.wssStartMu.Unlock()
		if wssErr != nil {
			_ = loopbackLn.Close()
			return wssErr
		}
	} else if !s.disableAutoWSS && s.hasActivePairedClients(ctx) {
		if wssErr := s.ensureAutoWSSListener(); wssErr != nil {
			slog.Warn("skeind failed to auto-start WSS listener for paired devices", "err", wssErr)
		}
	}
	s.refreshPairingEndpoint()

	s.loopbackSrv = &http.Server{
		Handler:           s.buildHTTPMux(protocol.TransportLocal),
		ReadHeaderTimeout: 10 * time.Second,
	}
	s.bgWG.Add(1)
	go func(srv *http.Server, ln net.Listener) {
		defer s.bgWG.Done()
		_ = srv.Serve(ln)
	}(s.loopbackSrv, loopbackLn)

	if relayEP := s.RelayEndpoint(); relayEP != nil && s.relayAutoBind {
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
	if s.pricingMgr != nil {
		s.pricingMgr.Prewarm()
	}
	if s.updateMgr != nil {
		s.updateMgr.StartWatcher(s.shutdownCh, &s.bgWG, s.broadcastAppUpdateAvailable)
	}

	return nil
}

// CreatePairInvite ensures the zero-config on-demand TLS 1.3 WSS listener is active
// (unless disabled), refreshes the advertised LAN/WireGuard/DDNS endpoint candidates,
// and generates a fresh short-lived PairingBundle.
func (s *Server) CreatePairInvite(ctx context.Context) (protocol.PairingBundle, error) {
	if !s.disableAutoWSS && s.WSSAddr() == "" {
		if err := s.ensureAutoWSSListener(); err != nil {
			if s.RelayEndpoint() == nil {
				return protocol.PairingBundle{}, err
			}
			slog.Warn("skeind failed to hot-start WSS listener for pairing invite; continuing with relay", "err", err)
		}
	}
	s.refreshPairingEndpoint()
	return s.pairingMgr.CreateBundle(ctx)
}

func (s *Server) startWSSListenerLocked(listenAddr string, persistPort bool) error {
	s.addrMu.RLock()
	alreadyStarted := s.wssLn != nil
	s.addrMu.RUnlock()
	if alreadyStarted {
		return nil
	}
	if s.shuttingDown {
		return errors.New("daemon: server shutting down")
	}
	select {
	case <-s.shutdownCh:
		return errors.New("daemon: server shutting down")
	default:
	}

	cert, fp, tlsErr := transport.EnsureTLSIdentity(filepath.Join(s.homeDir, "tls"))
	if tlsErr != nil {
		return fmt.Errorf("daemon: ensure TLS identity: %w", tlsErr)
	}

	rawWSSLn, listenErr := net.Listen("tcp", listenAddr)
	if listenErr != nil {
		return fmt.Errorf("daemon: listen WSS %q: %w", listenAddr, listenErr)
	}
	tcpAddr, ok := rawWSSLn.Addr().(*net.TCPAddr)
	if !ok || tcpAddr == nil {
		_ = rawWSSLn.Close()
		return fmt.Errorf("daemon: unexpected WSS listener address type %T", rawWSSLn.Addr())
	}
	boundIP := append(net.IP(nil), tcpAddr.IP...)
	boundPort := tcpAddr.Port

	tlsCfg := &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{cert},
	}
	wssLn := tls.NewListener(rawWSSLn, tlsCfg)

	primary, candidates := transport.BuildWSSAdvertiseURLs(
		boundPort,
		s.wssPublicURLCfg,
		boundIP,
		transport.DiscoverReachableHostIPs(),
	)

	wssSrv := &http.Server{
		Handler:           s.buildHTTPMux(protocol.TransportWSS),
		ReadHeaderTimeout: 10 * time.Second,
	}

	select {
	case <-s.shutdownCh:
		_ = wssLn.Close()
		return errors.New("daemon: server shutting down")
	default:
	}

	s.addrMu.Lock()
	s.wssLn = wssLn
	s.wssSrv = wssSrv
	s.certFingerprint = fp
	s.wssBoundIP = boundIP
	s.wssBoundPort = boundPort
	s.wssAdvertisedURL = primary
	s.wssCandidates = append([]string(nil), candidates...)
	s.addrMu.Unlock()

	s.bgWG.Add(1)
	go func() {
		defer s.bgWG.Done()
		_ = wssSrv.Serve(wssLn)
	}()

	if persistPort && boundPort > 0 {
		s.persistWSSPort(boundPort)
	}
	return nil
}

func (s *Server) ensureAutoWSSListener() error {
	s.wssStartMu.Lock()
	defer s.wssStartMu.Unlock()

	s.addrMu.RLock()
	alreadyStarted := s.wssLn != nil
	s.addrMu.RUnlock()
	if alreadyStarted {
		return nil
	}

	preferredAddr := fmt.Sprintf("0.0.0.0:%d", DefaultWSSPort)
	if savedPort, ok := s.readPersistedWSSPort(); ok {
		preferredAddr = fmt.Sprintf("0.0.0.0:%d", savedPort)
	}
	err := s.startWSSListenerLocked(preferredAddr, true)
	if err == nil {
		return nil
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) && opErr.Op == "listen" {
		return s.startWSSListenerLocked("0.0.0.0:0", true)
	}
	return err
}

func (s *Server) refreshPairingEndpoint() {
	s.addrMu.RLock()
	boundIP := append(net.IP(nil), s.wssBoundIP...)
	boundPort := s.wssBoundPort
	certFP := s.certFingerprint
	var relayEP *protocol.RelayEndpoint
	if s.relayEndpoint != nil {
		cp := *s.relayEndpoint
		relayEP = &cp
	}
	s.addrMu.RUnlock()

	var primary string
	var candidates []string
	if boundPort > 0 {
		primary, candidates = transport.BuildWSSAdvertiseURLs(
			boundPort,
			s.wssPublicURLCfg,
			boundIP,
			transport.DiscoverReachableHostIPs(),
		)
		s.addrMu.Lock()
		s.wssAdvertisedURL = primary
		s.wssCandidates = append([]string(nil), candidates...)
		s.addrMu.Unlock()
	}
	if s.pairingMgr != nil {
		s.pairingMgr.UpdateEndpoint(primary, certFP, candidates, relayEP)
	}
}

func (s *Server) currentWSSCandidates() []string {
	s.addrMu.RLock()
	boundIP := append(net.IP(nil), s.wssBoundIP...)
	boundPort := s.wssBoundPort
	s.addrMu.RUnlock()
	if boundPort <= 0 {
		return nil
	}
	primary, candidates := transport.BuildWSSAdvertiseURLs(
		boundPort,
		s.wssPublicURLCfg,
		boundIP,
		transport.DiscoverReachableHostIPs(),
	)
	s.addrMu.Lock()
	s.wssAdvertisedURL = primary
	s.wssCandidates = append([]string(nil), candidates...)
	s.addrMu.Unlock()

	if len(candidates) > 0 {
		return append([]string(nil), candidates...)
	}
	if boundIP != nil && boundIP.IsUnspecified() && primary != "" {
		return []string{primary}
	}
	return nil
}

func (s *Server) hasActivePairedClients(ctx context.Context) bool {
	if s.store == nil {
		return false
	}
	clients, err := s.store.ListPairedClients(ctx)
	if err != nil {
		return false
	}
	for _, c := range clients {
		if !c.Revoked {
			return true
		}
	}
	return false
}

func (s *Server) readPersistedWSSPort() (int, bool) {
	if strings.TrimSpace(s.homeDir) == "" {
		return 0, false
	}
	raw, err := os.ReadFile(filepath.Join(s.homeDir, wssPortStateFileName))
	if err != nil {
		return 0, false
	}
	p, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || p < 1 || p > 65535 {
		return 0, false
	}
	return p, true
}

func (s *Server) persistWSSPort(port int) {
	if port < 1 || port > 65535 || strings.TrimSpace(s.homeDir) == "" {
		return
	}
	dstPath := filepath.Join(s.homeDir, wssPortStateFileName)
	data := []byte(strconv.Itoa(port) + "\n")

	tmpFile, err := os.CreateTemp(s.homeDir, "."+wssPortStateFileName+".tmp-*")
	if err != nil {
		_ = os.WriteFile(dstPath, data, 0o600)
		return
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()
	_ = os.Chmod(tmpPath, 0o600)
	if _, err := tmpFile.Write(data); err != nil {
		_ = tmpFile.Close()
		_ = os.WriteFile(dstPath, data, 0o600)
		return
	}
	_ = tmpFile.Sync()
	if err := tmpFile.Close(); err != nil {
		_ = os.WriteFile(dstPath, data, 0o600)
		return
	}
	if err := os.Rename(tmpPath, dstPath); err != nil {
		_ = os.WriteFile(dstPath, data, 0o600)
		return
	}
	cleanupTmp = false
	_ = os.Chmod(dstPath, 0o600)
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
	s.addrMu.RLock()
	ln := s.wssLn
	s.addrMu.RUnlock()
	if ln == nil {
		return ""
	}
	return ln.Addr().String()
}

// WSSURL returns the advertised `wss://<host>:<port>/ws` URL when Direct WSS is active.
func (s *Server) WSSURL() string {
	s.addrMu.RLock()
	advertised := s.wssAdvertisedURL
	ln := s.wssLn
	s.addrMu.RUnlock()
	if advertised != "" {
		return advertised
	}
	if ln == nil {
		return ""
	}
	return "wss://" + ln.Addr().String() + "/ws"
}

// CertFingerprintSHA256 returns the `"sha256:<64-hex>"` fingerprint of the WSS certificate.
func (s *Server) CertFingerprintSHA256() string {
	s.addrMu.RLock()
	fp := s.certFingerprint
	s.addrMu.RUnlock()
	return fp
}

// RelayEndpoint returns a copy of the configured E2EE Relay endpoint metadata, or nil.
func (s *Server) RelayEndpoint() *protocol.RelayEndpoint {
	s.addrMu.RLock()
	ep := s.relayEndpoint
	s.addrMu.RUnlock()
	if ep == nil {
		return nil
	}
	cp := *ep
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

// RoleManager returns the host model role resolver and persistence manager.
func (s *Server) RoleManager() *RoleManager { return s.roleMgr }

// FolderTracker returns the non-Git folder snapshot & artifact tracker.
func (s *Server) FolderTracker() *office.FolderTracker { return s.folderTracker }

// UpdatesDir returns the active self-hosted application updates directory.
func (s *Server) UpdatesDir() string {
	if s.updateMgr == nil {
		return ""
	}
	return s.updateMgr.UpdatesDir()
}

// UpdatesURL returns the active self-hosted LAN/HTTPS OTA update manifest URL, if configured.
func (s *Server) UpdatesURL() string {
	if s.updateMgr == nil {
		return ""
	}
	return s.updateMgr.UpdatesURL()
}

// PushDispatcher returns the daemon remote push dispatcher.
func (s *Server) PushDispatcher() *PushDispatcher { return s.pushDispatcher }

// SetPushSender configures an optional RelayPushSender override (primarily for tests).
func (s *Server) SetPushSender(sender transport.RelayPushSender) {
	s.relayMu.Lock()
	s.pushSenderOverride = sender
	s.relayMu.Unlock()
	if s.pushDispatcher != nil {
		s.pushDispatcher.OnRelayConnected()
	}
}

// SetDirectAPNSSender configures an optional direct APNs sender override (primarily for tests).
func (s *Server) SetDirectAPNSSender(sender transport.RelayPushSender, errMsg string) {
	s.relayMu.Lock()
	s.directAPNSSender = sender
	s.directAPNSError = strings.TrimSpace(errMsg)
	s.relayMu.Unlock()
}

// DirectAPNSConfigured reports whether direct Apple APNs push delivery is ready.
func (s *Server) DirectAPNSConfigured() bool {
	s.relayMu.RLock()
	ok := s.directAPNSSender != nil
	s.relayMu.RUnlock()
	return ok
}

func (s *Server) activeDirectAPNSSender() (transport.RelayPushSender, bool, string) {
	s.relayMu.RLock()
	sender := s.directAPNSSender
	errMsg := s.directAPNSError
	s.relayMu.RUnlock()
	return sender, sender != nil, errMsg
}

func (s *Server) activePushSender() (transport.RelayPushSender, bool) {
	s.relayMu.RLock()
	override := s.pushSenderOverride
	ln := s.relayListener
	s.relayMu.RUnlock()
	if override != nil {
		return override, true
	}
	if ln != nil && ln.HasActiveRaw() {
		return ln, true
	}
	return nil, false
}

// Done returns a channel closed as soon as graceful shutdown begins.
func (s *Server) Done() <-chan struct{} {
	return s.shutdownCh
}

// ShutdownDone returns a channel closed once graceful shutdown finishes completely.
func (s *Server) ShutdownDone() <-chan struct{} {
	return s.shutdownDone
}

// Shutdown gracefully stops all listeners, active RPC streams, harness subprocesses,
// PTY sessions, and removes <HomeDir>/daemon.json if written by this Server.
func (s *Server) Shutdown(ctx context.Context) error {
	var shutdownErr error
	s.shutdownOnce.Do(func() {
		defer close(s.shutdownDone)
		close(s.shutdownCh)

		s.wssStartMu.Lock()
		s.shuttingDown = true
		s.addrMu.RLock()
		wssSrv := s.wssSrv
		s.addrMu.RUnlock()
		s.wssStartMu.Unlock()

		if s.writeEndpoint {
			s.removeOwnedEndpointFile()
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
		if wssSrv != nil {
			if err := wssSrv.Shutdown(ctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errs = append(errs, err)
			}
		}

		s.closeAllConns()
		s.approvals.Close()

		if s.peerCoord != nil {
			s.peerCoord.Close()
		}
		if s.harnessUpgradeMgr != nil {
			s.harnessUpgradeMgr.Close()
		}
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
		if s.projectIcons != nil {
			s.projectIcons.Close()
		}
		if s.ownsPricingMgr && s.pricingMgr != nil {
			s.pricingMgr.Close()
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

// removeOwnedEndpointFile deletes <homeDir>/daemon.json only when it still points
// to this daemon instance, preventing a shutting-down instance from deleting a
// newer daemon's endpoint file.
func (s *Server) removeOwnedEndpointFile() {
	path := filepath.Join(s.homeDir, config.DaemonEndpointFileName)
	// Windows refuses to delete a file that another process or goroutine is
	// momentarily reading (e.g. ShutdownLocalDaemon's healthz probe loop).
	// Retry briefly, re-checking ownership each time so a newer instance's
	// endpoint file is never removed.
	for range 20 {
		if !s.ownsEndpointFile() {
			return
		}
		err := os.Remove(path)
		if err == nil || os.IsNotExist(err) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// ownsEndpointFile reports whether <homeDir>/daemon.json currently describes
// this daemon instance (same PID and loopback address).
func (s *Server) ownsEndpointFile() bool {
	ep, err := config.ReadDaemonEndpoint(s.homeDir)
	if err != nil {
		return false
	}
	if ep.PID != os.Getpid() {
		return false
	}
	if ownAddr := s.LoopbackAddr(); ownAddr != "" && strings.TrimSpace(ep.ListenAddr) != "" && strings.TrimSpace(ep.ListenAddr) != ownAddr {
		return false
	}
	return true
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
	if mode == protocol.TransportLocal {
		mux.HandleFunc("/internal/shutdown", s.handleInternalShutdown)
	}
	return mux
}

// handleInternalShutdown handles authenticated loopback-only graceful shutdown requests
// (used by the desktop self-updater before relaunching with a replaced companion skeind).
func (s *Server) handleInternalShutdown(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	token := strings.TrimSpace(transport.ExtractBearerToken(r))
	if token == "" || s.localToken == "" || subtle.ConstantTimeCompare([]byte(token), []byte(s.localToken)) != 1 {
		writeHTTPJSONError(w, http.StatusUnauthorized, protocol.NewRPCError(
			protocol.CodeUnauthorized,
			protocol.ErrUnauthorized,
			"invalid bearer token",
			nil,
		))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"ok":true}` + "\n"))
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}
	go func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.Shutdown(shutdownCtx)
	}()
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

	acceptOpts := &websocket.AcceptOptions{
		InsecureSkipVerify: true,
	}
	if mode == protocol.TransportWSS {
		acceptOpts.CompressionMode = websocket.CompressionContextTakeover
	}
	conn, err := websocket.Accept(w, r, acceptOpts)
	if err != nil {
		return
	}
	stream := transport.NewWSStream(conn, mode, nil)
	defer func() { _ = stream.Close() }()

	s.serveRPCStream(r.Context(), stream, prePrincipal)
}

func (s *Server) serveOutboundRelayLoop(ctx context.Context) {
	listener := &transport.RelayHostListener{
		RelayURL: s.relayURLCfg,
		RouteID:  s.relayIdentity.RouteID,
		HostName: s.hostName,
		Version:  s.daemonVersion,
		AuthKey:  s.relayKeyCfg,
		Identity: s.relayIdentity,
		Provider: s.relayProvider,
		OnConnected: func(_ transport.RelayConnectionInfo) {
			if s.pushDispatcher != nil {
				s.pushDispatcher.OnRelayConnected()
			}
		},
		OnStream: func(streamCtx context.Context, stream transport.Stream) {
			s.serveRPCStream(streamCtx, stream, authPrincipal{})
		},
	}
	s.relayMu.Lock()
	s.relayListener = listener
	s.relayMu.Unlock()
	defer func() {
		s.relayMu.Lock()
		if s.relayListener == listener {
			s.relayListener = nil
		}
		s.relayMu.Unlock()
	}()
	_ = listener.Serve(ctx)
}

func (s *Server) verifyConnectionToken(ctx context.Context, mode protocol.TransportMode, candidate string) (authPrincipal, error) {
	trimmed := strings.TrimSpace(candidate)
	if trimmed == "" {
		return authPrincipal{}, protocol.NewRPCError(protocol.CodeUnauthorized, protocol.ErrUnauthorized, "missing bearer token", nil)
	}
	if pairedClientID, ok := s.verifyAdminToken(ctx, trimmed); ok {
		return authPrincipal{role: authRoleAdmin, pairedClientID: pairedClientID}, nil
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

func (s *Server) verifyAdminToken(ctx context.Context, trimmed string) (pairedClientID string, ok bool) {
	if trimmed == "" {
		return "", false
	}
	if transport.VerifyBearerToken(s.localToken, trimmed) {
		return "", true
	}
	if s.store != nil {
		if cid, err := s.store.LookupPairedClientID(ctx, trimmed); err == nil && cid != "" {
			return cid, true
		}
	} else if s.pairingMgr != nil {
		if valid, err := s.pairingMgr.VerifyToken(ctx, trimmed); err == nil && valid {
			return "", true
		}
	}
	return "", false
}

func (s *Server) verifyBearerOrPairedToken(ctx context.Context, candidate string) error {
	trimmed := strings.TrimSpace(candidate)
	if trimmed == "" {
		return protocol.NewRPCError(protocol.CodeUnauthorized, protocol.ErrUnauthorized, "missing bearer token", nil)
	}
	if _, ok := s.verifyAdminToken(ctx, trimmed); ok {
		return nil
	}
	return protocol.NewRPCError(protocol.CodeUnauthorized, protocol.ErrUnauthorized, "invalid or revoked bearer token", nil)
}

func (s *Server) hostInfoSnapshot(mode protocol.TransportMode) protocol.HostInfo {
	var addrCandidates []string
	if mode == protocol.TransportWSS || mode == protocol.TransportRelay {
		addrCandidates = s.currentWSSCandidates()
	}
	addr := s.LoopbackWSURL()
	if mode == protocol.TransportWSS {
		if wssURL := s.WSSURL(); wssURL != "" {
			addr = wssURL
		}
	}
	var relayURL, routeID, pubKey string
	if relayEP := s.RelayEndpoint(); relayEP != nil {
		relayURL = relayEP.RelayURL
		routeID = relayEP.RouteID
		pubKey = relayEP.HostPublicKeyX25519
	}
	return protocol.HostInfo{
		ID:                    s.hostID,
		Name:                  s.hostName,
		Mode:                  mode,
		Address:               addr,
		AddressCandidates:     addrCandidates,
		RelayURL:              relayURL,
		RelayRouteID:          routeID,
		CertFingerprintSHA256: s.CertFingerprintSHA256(),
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

func resolveApprovalBoundaryPolicy(homeDir string, explicit ApprovalBoundaryPolicy) ApprovalBoundaryPolicy {
	out := explicit
	loadedFromFile := false
	if trimmed := strings.TrimSpace(homeDir); trimmed != "" {
		cfgPath := filepath.Join(trimmed, config.ConfigFileName)
		if _, err := os.Stat(cfgPath); err == nil {
			if mgr, _, loadErr := config.NewManager(trimmed); mgr != nil && loadErr == nil {
				ac := mgr.Current().Config.Approval
				loadedFromFile = true
				if !out.AutoApproveSafeOfficeCommands && ac.Mode == "boundary" && ac.AutoApproveSafeOfficeCommands {
					out.AutoApproveSafeOfficeCommands = true
				}
				if !out.BackupBeforeOfficeOverwrite {
					out.BackupBeforeOfficeOverwrite = ac.BackupBeforeOfficeOverwrite
				}
			}
		}
	}
	if !loadedFromFile && !out.BackupBeforeOfficeOverwrite {
		out.BackupBeforeOfficeOverwrite = config.DefaultConfig().Approval.BackupBeforeOfficeOverwrite
	}
	return out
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

func resolveDefaultModelRoles(homeDir string, explicit map[string]protocol.ModelRoleConfig) map[string]protocol.ModelRoleConfig {
	if explicit != nil {
		out := make(map[string]protocol.ModelRoleConfig, len(explicit))
		for rawName, rc := range explicit {
			if name := protocol.NormalizeRoleName(rawName); name != "" {
				out[name] = rc.Normalized()
			}
		}
		return out
	}
	if trimmed := strings.TrimSpace(homeDir); trimmed != "" {
		cfgPath := filepath.Join(trimmed, config.ConfigFileName)
		if _, err := os.Stat(cfgPath); err == nil {
			if mgr, _, loadErr := config.NewManager(trimmed); mgr != nil && loadErr == nil {
				return mgr.Current().Config.ToProtocolRoles()
			}
		}
	}
	return map[string]protocol.ModelRoleConfig{}
}

func (s *Server) broadcastRolesUpdated(roles []protocol.ResolvedModelRole) {
	select {
	case <-s.shutdownCh:
		return
	default:
	}
	notif, err := protocol.NewNotification(
		protocol.NotifyRolesUpdated,
		protocol.RolesUpdatedPayload{Roles: cloneResolvedModelRoles(roles)},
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

func (s *Server) broadcastUsageQuotasUpdated(payload protocol.UsageQuotasUpdatedPayload) {
	select {
	case <-s.shutdownCh:
		return
	default:
	}
	if strings.TrimSpace(payload.HostID) == "" {
		payload.HostID = s.hostID
	}
	if payload.Entries == nil {
		payload.Entries = []protocol.UsageQuotaEntry{}
	} else {
		payload.Entries = protocol.CloneUsageQuotaEntries(payload.Entries)
	}
	for i := range payload.Entries {
		if strings.TrimSpace(payload.Entries[i].HostID) == "" {
			payload.Entries[i].HostID = s.hostID
		}
		if strings.TrimSpace(payload.Entries[i].HostName) == "" {
			payload.Entries[i].HostName = s.hostName
		}
	}
	notif, err := protocol.NewNotification(protocol.NotifyUsageQuotasUpdated, payload)
	if err != nil {
		return
	}
	raw, err := json.Marshal(notif)
	if err != nil {
		return
	}
	s.broadcastNotification(raw)
}

func (s *Server) broadcastProjectUpdated(proj protocol.Project) {
	select {
	case <-s.shutdownCh:
		return
	default:
	}
	notif, err := protocol.NewNotification(
		protocol.NotifyProjectUpdated,
		protocol.ProjectUpdatedPayload{Project: proj},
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

func (s *Server) broadcastProjectsReordered(projects []protocol.Project) {
	select {
	case <-s.shutdownCh:
		return
	default:
	}
	if projects == nil {
		projects = []protocol.Project{}
	}
	notif, err := protocol.NewNotification(
		protocol.NotifyProjectsReordered,
		protocol.ProjectsReorderedPayload{
			HostID:   s.hostID,
			Projects: projects,
		},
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

func resolveConfigUpdatesURL(homeDir string) string {
	if trimmed := strings.TrimSpace(homeDir); trimmed != "" {
		cfgPath := filepath.Join(trimmed, config.ConfigFileName)
		if _, err := os.Stat(cfgPath); err == nil {
			if mgr, _, loadErr := config.NewManager(trimmed); mgr != nil && loadErr == nil {
				return strings.TrimSpace(mgr.Current().Config.Daemon.UpdatesURL)
			}
		}
	}
	return ""
}

func (s *Server) broadcastAppUpdateAvailable(releases []protocol.AppUpdateRelease, updatesDir string) {
	select {
	case <-s.shutdownCh:
		return
	default:
	}
	source := protocol.UpdateSourceDaemon
	updatesURL := ""
	if s.updateMgr != nil {
		source = s.updateMgr.Kind()
		if updatesDir == "" {
			updatesDir = s.updateMgr.UpdatesDir()
		}
		updatesURL = s.updateMgr.UpdatesURL()
	}
	list := make([]protocol.AppUpdateRelease, len(releases))
	copy(list, releases)
	notif, err := protocol.NewNotification(
		protocol.NotifyAppUpdateAvailable,
		protocol.AppUpdateAvailablePayload{
			HostID:     s.hostID,
			HostName:   s.hostName,
			Source:     source,
			Releases:   list,
			UpdatesDir: updatesDir,
			UpdatesURL: updatesURL,
			UpdatedAt:  time.Now().UTC(),
		},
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

func (s *Server) broadcastHarnessUpgradeUpdated(payload protocol.HarnessUpgradeUpdatedPayload) {
	select {
	case <-s.shutdownCh:
		return
	default:
	}
	if payload.HostID == "" {
		payload.HostID = s.hostID
	}
	if payload.UpdatedAt.IsZero() {
		payload.UpdatedAt = time.Now().UTC()
	}
	notif, err := protocol.NewNotification(
		protocol.NotifyHarnessUpgradeUpdated,
		payload,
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
	if len(list) == 0 {
		return
	}

	frame := append([]byte(nil), raw...)
	go func() {
		baseCtx, baseCancel := context.WithCancel(context.Background())
		defer baseCancel()

		done := make(chan struct{})
		go func() {
			select {
			case <-s.shutdownCh:
				baseCancel()
			case <-done:
			}
		}()
		defer close(done)

		var wg sync.WaitGroup
		for _, c := range list {
			wg.Add(1)
			go func(conn *rpcConn) {
				defer wg.Done()
				writeCtx, cancel := context.WithTimeout(baseCtx, 15*time.Second)
				defer cancel()
				_ = conn.writeRaw(writeCtx, frame)
			}(c)
		}
		wg.Wait()
	}()
}
