package transport

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/xinghe98/skein/internal/transport/pairmodel"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	// Unambiguous uppercase alphanumeric alphabet (excludes 0, O, 1, I, L).
	pairingCodeAlphabet       = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"
	defaultPairingTTL         = 5 * time.Minute
	defaultMaxPairingAttempts = 5
)

// PairedClient aliases pairmodel.PairedClient.
type PairedClient = pairmodel.PairedClient

// PairedTokenStore persists SHA-256 digests of paired device bearer tokens.
// Implemented by *store.Store and *MemoryPairedTokenStore.
type PairedTokenStore = pairmodel.Store

// PairingConfig configures host metadata, certificate pinning, optional E2EE
// relay fallback, and security policies for PairingManager.
type PairingConfig struct {
	HostID                string
	HostName              string
	WSSURL                string
	WSSCandidates         []string
	CertFingerprintSHA256 string
	Relay                 *protocol.RelayEndpoint
	DaemonVersion         string
	TTL                   time.Duration
	MaxFailedAttempts     int
	Now                   func() time.Time
}

type pendingInvite struct {
	code           string
	expiresAt      time.Time
	failedAttempts int
	invalidated    bool
}

// PairingManager issues short-lived one-time pairing codes (`SKN-XXXX-XXXX`),
// enforces 5-minute TTL and 5-strike brute-force lockout, and exchanges valid
// invites for 256-bit persistent bearer tokens stored as SHA-256 digests.
type PairingManager struct {
	mu     sync.Mutex
	cfg    PairingConfig
	store  PairedTokenStore
	invite *pendingInvite
}

// NewPairingManager constructs a PairingManager backed by store (defaulting to
// NewMemoryPairedTokenStore if store is nil).
func NewPairingManager(cfg PairingConfig, store PairedTokenStore) *PairingManager {
	if cfg.TTL <= 0 {
		cfg.TTL = defaultPairingTTL
	}
	if cfg.MaxFailedAttempts <= 0 {
		cfg.MaxFailedAttempts = defaultMaxPairingAttempts
	}
	if cfg.Now == nil {
		cfg.Now = func() time.Time { return time.Now().UTC() }
	}
	if store == nil {
		store = NewMemoryPairedTokenStore()
	}
	return &PairingManager{
		cfg:   cfg,
		store: store,
	}
}

// UpdateEndpoint dynamically updates the advertised WSS URL, candidate LAN/VPN
// URLs, TLS certificate fingerprint, and optional Relay endpoint (e.g. when
// skeind hot-starts WSS on demand for zero-config LAN/WireGuard QR pairing).
func (pm *PairingManager) UpdateEndpoint(wssURL, certFingerprint string, wssCandidates []string, relay *protocol.RelayEndpoint) {
	pm.mu.Lock()
	pm.cfg.WSSURL = strings.TrimSpace(wssURL)
	pm.cfg.CertFingerprintSHA256 = strings.TrimSpace(certFingerprint)
	if len(wssCandidates) > 1 {
		pm.cfg.WSSCandidates = append([]string(nil), wssCandidates...)
	} else {
		pm.cfg.WSSCandidates = nil
	}
	if relay != nil {
		cp := *relay
		pm.cfg.Relay = &cp
	} else {
		pm.cfg.Relay = nil
	}
	pm.mu.Unlock()
}

// CreateBundle generates a fresh `SKN-XXXX-XXXX` one-time pairing code valid for 5 minutes,
// invalidating any previous unredeemed code.
func (pm *PairingManager) CreateBundle(_ context.Context) (protocol.PairingBundle, error) {
	code, err := generateOneTimeCode()
	if err != nil {
		return protocol.PairingBundle{}, err
	}

	pm.mu.Lock()
	now := pm.cfg.Now().UTC()
	exp := now.Add(pm.cfg.TTL)
	pm.invite = &pendingInvite{
		code:      code,
		expiresAt: exp,
	}
	var relayCopy *protocol.RelayEndpoint
	if pm.cfg.Relay != nil {
		cp := *pm.cfg.Relay
		relayCopy = &cp
	}
	var candidatesCopy []string
	if len(pm.cfg.WSSCandidates) > 1 {
		candidatesCopy = append([]string(nil), pm.cfg.WSSCandidates...)
	}
	bundle := protocol.PairingBundle{
		SchemaVersion:         protocol.SchemaVersion,
		HostName:              pm.cfg.HostName,
		WSSURL:                pm.cfg.WSSURL,
		WSSCandidates:         candidatesCopy,
		CertFingerprintSHA256: pm.cfg.CertFingerprintSHA256,
		Relay:                 relayCopy,
		OneTimeCode:           code,
		ExpiresAt:             exp,
	}
	pm.mu.Unlock()

	return bundle, nil
}

// Exchange validates a client's OneTimeCode and CertFingerprintSHA256, issuing
// a 256-bit bearer token and persisting only its SHA-256 hex digest.
func (pm *PairingManager) Exchange(ctx context.Context, req protocol.PairExchangeRequest) (protocol.PairExchangeResponse, error) {
	pm.mu.Lock()
	now := pm.cfg.Now().UTC()

	if pm.invite == nil || pm.invite.invalidated || !now.Before(pm.invite.expiresAt) {
		if pm.invite != nil {
			pm.invite.invalidated = true
		}
		pm.mu.Unlock()
		return protocol.PairExchangeResponse{}, protocol.NewRPCError(
			protocol.CodePairingExpired,
			protocol.ErrPairingExpired,
			"one-time pairing code has expired or been invalidated",
			nil,
		)
	}

	// Verify certificate fingerprint pinning when the host advertises a TLS cert.
	if strings.TrimSpace(pm.cfg.CertFingerprintSHA256) != "" {
		hostNorm, hostOK := normalizeCertPin(pm.cfg.CertFingerprintSHA256)
		reqNorm, reqOK := normalizeCertPin(req.CertFingerprintSHA256)
		if !hostOK || !reqOK || subtle.ConstantTimeCompare([]byte(hostNorm), []byte(reqNorm)) != 1 {
			pm.mu.Unlock()
			return protocol.PairExchangeResponse{}, protocol.NewRPCError(
				protocol.CodeFingerprintInvalid,
				protocol.ErrCertFingerprintMismatch,
				"pairing certificate fingerprint mismatch",
				map[string]any{
					"host":     pm.cfg.HostName,
					"expected": req.CertFingerprintSHA256,
					"actual":   pm.cfg.CertFingerprintSHA256,
				},
			)
		}
	}

	candidateCode := strings.ToUpper(strings.TrimSpace(req.OneTimeCode))
	if subtle.ConstantTimeCompare([]byte(pm.invite.code), []byte(candidateCode)) != 1 {
		pm.invite.failedAttempts++
		remaining := pm.cfg.MaxFailedAttempts - pm.invite.failedAttempts
		if pm.invite.failedAttempts >= pm.cfg.MaxFailedAttempts {
			pm.invite.invalidated = true
			remaining = 0
		}
		pm.mu.Unlock()
		return protocol.PairExchangeResponse{}, protocol.NewRPCError(
			protocol.CodeUnauthorized,
			protocol.ErrPairingInvalidCode,
			"invalid one-time pairing code",
			map[string]any{"remaining_attempts": remaining},
		)
	}

	// Single-use: invalidate immediately before releasing mutex to prevent replay.
	pm.invite.invalidated = true
	pm.mu.Unlock()

	accessToken, err := GenerateBearerToken()
	if err != nil {
		return protocol.PairExchangeResponse{}, err
	}
	sum := sha256.Sum256([]byte(accessToken))
	tokenHashHex := hex.EncodeToString(sum[:])

	clientID, err := generateClientID()
	if err != nil {
		return protocol.PairExchangeResponse{}, err
	}

	clientName := strings.TrimSpace(req.ClientName)
	if clientName == "" {
		clientName = "skein-client"
	}
	clientPlatform := strings.TrimSpace(req.ClientPlatform)
	if clientPlatform == "" {
		clientPlatform = "unknown"
	}

	if err := pm.store.RecordPairedToken(ctx, clientID, clientName, clientPlatform, tokenHashHex); err != nil {
		return protocol.PairExchangeResponse{}, err
	}

	return protocol.PairExchangeResponse{
		HostID:        pm.cfg.HostID,
		HostName:      pm.cfg.HostName,
		AccessToken:   accessToken,
		DaemonVersion: pm.cfg.DaemonVersion,
		IssuedAt:      now,
	}, nil
}

// VerifyToken checks whether rawToken belongs to an active non-revoked paired client.
func (pm *PairingManager) VerifyToken(ctx context.Context, rawToken string) (bool, error) {
	return pm.store.VerifyPairedToken(ctx, rawToken)
}

// ListPairedClients returns all issued remote client credentials.
func (pm *PairingManager) ListPairedClients(ctx context.Context) ([]PairedClient, error) {
	return pm.store.ListPairedClients(ctx)
}

// RevokePairedClient revokes a paired device credential by ID.
func (pm *PairingManager) RevokePairedClient(ctx context.Context, id string) error {
	return pm.store.RevokePairedClient(ctx, id)
}

func generateOneTimeCode() (string, error) {
	chars := make([]byte, 8)
	n := len(pairingCodeAlphabet)
	// Rejection sampling on [0, 248) (248 = 31 * 8) eliminates modulo bias.
	maxUnbiased := byte((256 / n) * n)
	var rnd [16]byte
	filled := 0
	for filled < len(chars) {
		if _, err := rand.Read(rnd[:]); err != nil {
			return "", fmt.Errorf("transport: generate pairing code: %w", err)
		}
		for _, b := range rnd {
			if b >= maxUnbiased {
				continue
			}
			chars[filled] = pairingCodeAlphabet[int(b)%n]
			filled++
			if filled == len(chars) {
				break
			}
		}
	}
	return fmt.Sprintf("SKN-%s-%s", string(chars[:4]), string(chars[4:])), nil
}

func generateClientID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("transport: generate paired client id: %w", err)
	}
	return "pc_" + hex.EncodeToString(b[:]), nil
}

type memTokenEntry struct {
	record       PairedClient
	tokenHashHex string
}

// MemoryPairedTokenStore is a concurrency-safe in-memory PairedTokenStore
// for unit tests and ephemeral daemon configurations.
type MemoryPairedTokenStore struct {
	mu      sync.Mutex
	entries map[string]*memTokenEntry
}

// NewMemoryPairedTokenStore creates an empty in-memory PairedTokenStore.
func NewMemoryPairedTokenStore() *MemoryPairedTokenStore {
	return &MemoryPairedTokenStore{
		entries: make(map[string]*memTokenEntry),
	}
}

// RecordPairedToken stores a new paired client record keyed by id.
func (m *MemoryPairedTokenStore) RecordPairedToken(_ context.Context, id, clientName, platform, tokenSHA256Hex string) error {
	now := time.Now().UTC()
	m.mu.Lock()
	m.entries[id] = &memTokenEntry{
		record: PairedClient{
			ID:             id,
			ClientName:     clientName,
			ClientPlatform: platform,
			IssuedAt:       now,
			LastSeenAt:     now,
			Revoked:        false,
		},
		tokenHashHex: strings.ToLower(strings.TrimSpace(tokenSHA256Hex)),
	}
	m.mu.Unlock()
	return nil
}

// VerifyPairedToken verifies rawToken in constant time against non-revoked entries.
func (m *MemoryPairedTokenStore) VerifyPairedToken(_ context.Context, rawToken string) (bool, error) {
	if strings.TrimSpace(rawToken) == "" {
		return false, nil
	}
	sum := sha256.Sum256([]byte(rawToken))
	candidate := hex.EncodeToString(sum[:])

	m.mu.Lock()
	defer m.mu.Unlock()

	matched := false
	now := time.Now().UTC()
	for _, entry := range m.entries {
		eq := subtle.ConstantTimeCompare([]byte(entry.tokenHashHex), []byte(candidate))
		if eq == 1 && !entry.record.Revoked {
			entry.record.LastSeenAt = now
			matched = true
		}
	}
	return matched, nil
}

// ListPairedClients returns all stored paired clients ordered newest first.
func (m *MemoryPairedTokenStore) ListPairedClients(_ context.Context) ([]PairedClient, error) {
	m.mu.Lock()
	out := make([]PairedClient, 0, len(m.entries))
	for _, entry := range m.entries {
		out = append(out, entry.record)
	}
	m.mu.Unlock()

	sort.Slice(out, func(i, j int) bool {
		if out[i].IssuedAt.Equal(out[j].IssuedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].IssuedAt.After(out[j].IssuedAt)
	})
	return out, nil
}

// RevokePairedClient marks client id revoked.
func (m *MemoryPairedTokenStore) RevokePairedClient(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	entry, ok := m.entries[id]
	if !ok {
		return protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrInvalidParams, "paired client not found", map[string]any{"client_id": id})
	}
	entry.record.Revoked = true
	return nil
}
