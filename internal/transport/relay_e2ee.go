package transport

import (
	"bytes"
	"context"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/chacha20poly1305"

	"github.com/xinghe98/skein/pkg/protocol"
)

// RelayDirection identifies the sender direction inside skein's E2EE tunnel
// framing, preventing frame reflection attacks by binding direction into both
// the deterministic 12-byte AEAD nonce and authenticated associated data (AAD).
type RelayDirection uint8

const (
	RelayDirClientToHost RelayDirection = 0x01
	RelayDirHostToClient RelayDirection = 0x02
)

func (d RelayDirection) label() string {
	if d == RelayDirHostToClient {
		return "host"
	}
	return "client"
}

const (
	e2eeFrameClientHello    byte = 0x01
	e2eeFrameHostHello      byte = 0x02
	e2eeFrameClientFinished byte = 0x03
	e2eeFrameCiphertext     byte = 0x10

	// [1B frameType][1B direction][8B big-endian seq][AEAD ciphertext + 16B tag]
	e2eeDataHeaderLen = 10

	hkdfInfoHandshake = "skein-v1-hs-proof"
	hkdfInfoC2H       = "skein-v1-c2h"
	hkdfInfoH2C       = "skein-v1-h2c"

	defaultRelayHandshakeTimeout = 15 * time.Second
)

// RelayIdentity holds the persistent X25519 static keypair and default route token
// used by skeind to authenticate outbound E2EE Relay streams without accounts or CAs.
type RelayIdentity struct {
	PrivateKeyX25519 string `json:"private_key_x25519"` // base64url 32-byte scalar
	PublicKeyX25519  string `json:"public_key_x25519"`  // base64url 32-byte point
	RouteID          string `json:"route_id"`           // URL-safe high-entropy route token (e.g. "rt_<32-hex>")
}

// GenerateX25519Identity generates a fresh X25519 static identity and random 128-bit route token.
func GenerateX25519Identity() (RelayIdentity, error) {
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return RelayIdentity{}, fmt.Errorf("transport: generate X25519 key: %w", err)
	}
	var routeBytes [16]byte
	if _, err := rand.Read(routeBytes[:]); err != nil {
		return RelayIdentity{}, fmt.Errorf("transport: generate relay route_id: %w", err)
	}
	return RelayIdentity{
		PrivateKeyX25519: base64.RawURLEncoding.EncodeToString(priv.Bytes()),
		PublicKeyX25519:  base64.RawURLEncoding.EncodeToString(priv.PublicKey().Bytes()),
		RouteID:          "rt_" + hex.EncodeToString(routeBytes[:]),
	}, nil
}

// EnsureRelayIdentity loads an existing 0600 RelayIdentity JSON file at path or
// atomically generates and persists a new one with 0600 permissions.
func EnsureRelayIdentity(path string) (RelayIdentity, error) {
	if strings.TrimSpace(path) == "" {
		return RelayIdentity{}, errors.New("transport: relay identity path must not be empty")
	}
	cleanPath := filepath.Clean(path)
	dir := filepath.Dir(cleanPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return RelayIdentity{}, fmt.Errorf("transport: create relay identity dir %q: %w", dir, err)
	}
	_ = os.Chmod(dir, 0o700)

	if data, err := os.ReadFile(cleanPath); err == nil {
		var id RelayIdentity
		if jsonErr := json.Unmarshal(data, &id); jsonErr == nil {
			priv, pubBytes, validErr := parseAndVerifyRelayIdentity(id)
			if validErr == nil {
				id.PublicKeyX25519 = base64.RawURLEncoding.EncodeToString(pubBytes)
				id.PrivateKeyX25519 = base64.RawURLEncoding.EncodeToString(priv.Bytes())
				if len(id.RouteID) < 16 {
					var routeBytes [16]byte
					if _, rErr := rand.Read(routeBytes[:]); rErr == nil {
						id.RouteID = "rt_" + hex.EncodeToString(routeBytes[:])
						if raw, mErr := json.MarshalIndent(id, "", "  "); mErr == nil {
							_ = writeAtomicSecretFile(dir, cleanPath, append(raw, '\n'))
						}
					}
				}
				return id, nil
			}
		}
	}

	id, err := GenerateX25519Identity()
	if err != nil {
		return RelayIdentity{}, err
	}
	raw, err := json.MarshalIndent(id, "", "  ")
	if err != nil {
		return RelayIdentity{}, fmt.Errorf("transport: marshal relay identity: %w", err)
	}
	raw = append(raw, '\n')
	if err := writeAtomicSecretFile(dir, cleanPath, raw); err != nil {
		return RelayIdentity{}, fmt.Errorf("transport: persist relay identity %q: %w", cleanPath, err)
	}
	return id, nil
}

func parseAndVerifyRelayIdentity(id RelayIdentity) (*ecdh.PrivateKey, []byte, error) {
	privBytes, err := decodeB64URL(id.PrivateKeyX25519)
	if err != nil || len(privBytes) != 32 {
		return nil, nil, errors.New("invalid X25519 private key")
	}
	priv, err := ecdh.X25519().NewPrivateKey(privBytes)
	if err != nil {
		return nil, nil, err
	}
	derivedPub := priv.PublicKey().Bytes()
	if strings.TrimSpace(id.PublicKeyX25519) != "" {
		pubBytes, pErr := decodeB64URL(id.PublicKeyX25519)
		if pErr != nil || subtle.ConstantTimeCompare(derivedPub, pubBytes) != 1 {
			return nil, nil, errors.New("mismatched X25519 public key")
		}
	}
	return priv, derivedPub, nil
}

func decodeB64URL(s string) ([]byte, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(s), "=")
	return base64.RawURLEncoding.DecodeString(trimmed)
}

type relayClientHello struct {
	Version      string `json:"v"`
	Suite        string `json:"suite"`
	ClientEphPub string `json:"client_eph_pub"`
	Challenge    string `json:"challenge"`
}

type relayHostHello struct {
	Version       string `json:"v"`
	Suite         string `json:"suite"`
	HostEphPub    string `json:"host_eph_pub"`
	HostStaticPub string `json:"host_static_pub"`
	ProofTag      string `json:"proof_tag"`
}

type relayClientFinished struct {
	Version  string `json:"v"`
	ProofTag string `json:"proof_tag"`
}

// BuildRelayNonce constructs the deterministic 12-byte directional AEAD nonce:
// `[4B big-endian direction tag (0x01 client->host | 0x02 host->client)][8B big-endian seq]`.
func BuildRelayNonce(dir RelayDirection, seq uint64) [chacha20poly1305.NonceSize]byte {
	var nonce [chacha20poly1305.NonceSize]byte
	binary.BigEndian.PutUint32(nonce[0:4], uint32(dir))
	binary.BigEndian.PutUint64(nonce[4:12], seq)
	return nonce
}

// BuildRelayAAD constructs the canonical AEAD additional authenticated data:
// `route_id || "|" || sender_role || "|" || seq`.
func BuildRelayAAD(routeID string, dir RelayDirection, seq uint64) []byte {
	return []byte(fmt.Sprintf("%s|%s|%d", routeID, dir.label(), seq))
}

func deriveRelayKeys(ikm []byte, routeID string, clientEphPub, hostEphPub, hostStaticPub, challenge []byte) (kHS, kC2H, kH2C []byte, transcript [32]byte, err error) {
	h := sha256.New()
	h.Write([]byte("skein-relay-e2ee-v1|"))
	h.Write([]byte(routeID))
	h.Write([]byte("|"))
	h.Write(clientEphPub)
	h.Write(hostEphPub)
	h.Write(hostStaticPub)
	h.Write(challenge)
	copy(transcript[:], h.Sum(nil))

	prk, err := hkdf.Extract(sha256.New, ikm, transcript[:])
	if err != nil {
		return nil, nil, nil, transcript, err
	}
	kHS, err = hkdf.Expand(sha256.New, prk, hkdfInfoHandshake, chacha20poly1305.KeySize)
	if err != nil {
		return nil, nil, nil, transcript, err
	}
	kC2H, err = hkdf.Expand(sha256.New, prk, hkdfInfoC2H, chacha20poly1305.KeySize)
	if err != nil {
		return nil, nil, nil, transcript, err
	}
	kH2C, err = hkdf.Expand(sha256.New, prk, hkdfInfoH2C, chacha20poly1305.KeySize)
	if err != nil {
		return nil, nil, nil, transcript, err
	}
	return kHS, kC2H, kH2C, transcript, nil
}

// RelayDialer dials a pluggable RelayProvider (default: yetone/alma-relay) and
// runs an authenticated X25519 + HKDF-SHA256 + ChaCha20-Poly1305 E2EE handshake
// pinned to EndpointConfig.RelayFallback.HostPublicKeyX25519.
type RelayDialer struct {
	Provider         RelayProvider
	HTTPClient       *http.Client
	HandshakeTimeout time.Duration
}

// NewRelayDialer creates a zero-telemetry E2EE RelayDialer backed by DefaultRelayProvider.
func NewRelayDialer() *RelayDialer {
	return &RelayDialer{
		Provider: DefaultRelayProvider(),
	}
}

// NewRelayDialerWithProvider creates a RelayDialer backed by a custom RelayProvider.
func NewRelayDialerWithProvider(provider RelayProvider) *RelayDialer {
	if provider == nil {
		provider = DefaultRelayProvider()
	}
	return &RelayDialer{
		Provider: provider,
	}
}

// Mode returns protocol.TransportRelay.
func (d *RelayDialer) Mode() protocol.TransportMode {
	return protocol.TransportRelay
}

// Dial opens a raw bridged tunnel through the configured RelayProvider, verifies
// the host's pinned X25519 static identity, and returns an AEAD-encrypted Stream.
func (d *RelayDialer) Dial(ctx context.Context, cfg EndpointConfig) (Stream, error) {
	if cfg.RelayFallback == nil {
		return nil, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"relay endpoint configuration is missing",
			map[string]any{"host": cfg.HostID},
		)
	}
	relayURL := strings.TrimSpace(cfg.RelayFallback.RelayURL)
	if relayURL == "" {
		return nil, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"relay_url is empty",
			map[string]any{"host": cfg.HostID},
		)
	}
	routeID := strings.TrimSpace(cfg.RelayFallback.RouteID)
	if len(routeID) < 16 {
		return nil, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"relay route_id must be at least 16 characters",
			map[string]any{"route_id": routeID},
		)
	}

	hostLabel := strings.TrimSpace(cfg.HostID)
	if hostLabel == "" {
		hostLabel = routeID
	}
	expectedPubStr := strings.TrimSpace(cfg.RelayFallback.HostPublicKeyX25519)

	provider := d.Provider
	if provider == nil {
		provider = DefaultRelayProvider()
	}

	raw, err := provider.DialRaw(ctx, RelayClientConfig{
		RelayURL:   relayURL,
		RouteToken: routeID,
		HTTPClient: d.HTTPClient,
	})
	if err != nil {
		return nil, err
	}

	hsTimeout := d.HandshakeTimeout
	if hsTimeout <= 0 {
		hsTimeout = defaultRelayHandshakeTimeout
	}
	hsCtx, hsCancel := context.WithTimeout(ctx, hsTimeout)
	stream, err := UpgradeClientE2EE(hsCtx, raw, routeID, hostLabel, expectedPubStr)
	hsCancel()
	if err != nil {
		_ = closeRawFrameConnNow(raw)
		return nil, err
	}
	return stream, nil
}

// RelayHostListener maintains an outbound host tunnel on a pluggable
// RelayProvider (default: yetone/alma-relay), accepts concurrent multiplexed
// client streams, executes the pinned X25519 E2EE handshake per stream, and
// invokes OnStream concurrently for each authenticated client.
type RelayHostListener struct {
	RelayURL         string
	RouteID          string
	HostName         string
	Version          string
	AuthKey          string
	Identity         RelayIdentity
	HTTPClient       *http.Client
	Provider         RelayProvider
	HandshakeTimeout time.Duration
	OnConnected      func(RelayConnectionInfo)
	OnStream         func(context.Context, Stream)

	rawMu     sync.RWMutex
	activeRaw RelayRawListener
}

var _ RelayPushSender = (*RelayHostListener)(nil)

// HasActiveRaw reports whether Serve currently holds an active bound RelayRawListener.
func (l *RelayHostListener) HasActiveRaw() bool {
	if l == nil {
		return false
	}
	l.rawMu.RLock()
	active := l.activeRaw != nil
	l.rawMu.RUnlock()
	return active
}

// SendPush forwards push notifications through the active underlying RelayRawListener
// when it implements RelayPushSender. Returns ERR_RELAY_UNREACHABLE if disconnected,
// or (nil, true, nil) when the active relay provider does not support push delivery.
func (l *RelayHostListener) SendPush(ctx context.Context, notifications []RelayPushNotification) ([]RelayPushResult, bool, error) {
	if l == nil {
		return nil, false, protocol.NewRPCError(
			protocol.CodeRelayError,
			protocol.ErrRelayUnreachable,
			"relay host listener is nil",
			nil,
		)
	}
	l.rawMu.RLock()
	rawLn := l.activeRaw
	l.rawMu.RUnlock()
	if rawLn == nil {
		return nil, false, protocol.NewRPCError(
			protocol.CodeRelayError,
			protocol.ErrRelayUnreachable,
			"relay host is not connected",
			map[string]any{"relay_url": l.RelayURL},
		)
	}
	sender, ok := rawLn.(RelayPushSender)
	if !ok {
		return nil, true, nil
	}
	return sender.SendPush(ctx, notifications)
}

// NewRelayHostListener constructs an outbound E2EE RelayHostListener backed by
// DefaultRelayProvider (yetone/alma-relay).
func NewRelayHostListener(relayURL string, identity RelayIdentity, onStream func(context.Context, Stream)) *RelayHostListener {
	return &RelayHostListener{
		RelayURL: relayURL,
		RouteID:  identity.RouteID,
		Identity: identity,
		Provider: DefaultRelayProvider(),
		OnStream: onStream,
	}
}

func validateRelayHostConfig(relayURL, routeID string, identity RelayIdentity) (string, string, *ecdh.PrivateKey, []byte, error) {
	trimmedURL := strings.TrimSpace(relayURL)
	if trimmedURL == "" {
		return "", "", nil, nil, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "relay_url is empty", nil)
	}
	resolvedRouteID := strings.TrimSpace(routeID)
	if resolvedRouteID == "" {
		resolvedRouteID = strings.TrimSpace(identity.RouteID)
	}
	if len(resolvedRouteID) < 16 {
		return "", "", nil, nil, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "relay route_id must be at least 16 characters", nil)
	}

	hostStaticPriv, hostStaticPubBytes, err := parseAndVerifyRelayIdentity(identity)
	if err != nil {
		return "", "", nil, nil, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, fmt.Sprintf("invalid host relay identity: %v", err), nil)
	}
	return trimmedURL, resolvedRouteID, hostStaticPriv, hostStaticPubBytes, nil
}

// Serve binds the outbound host listener on the configured RelayProvider and
// concurrently serves authenticated E2EE client streams until ctx is cancelled
// or the underlying relay listener terminates with a non-retryable error.
func (l *RelayHostListener) Serve(ctx context.Context) error {
	if l == nil {
		return protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "relay host listener is nil", nil)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	relayURL, routeID, hostStaticPriv, hostStaticPubBytes, err := validateRelayHostConfig(l.RelayURL, l.RouteID, l.Identity)
	if err != nil {
		return err
	}

	provider := l.Provider
	if provider == nil {
		provider = DefaultRelayProvider()
	}
	hsTimeout := l.HandshakeTimeout
	if hsTimeout <= 0 {
		hsTimeout = defaultRelayHandshakeTimeout
	}

	rawLn, err := provider.ListenRaw(ctx, RelayHostConfig{
		RelayURL:    relayURL,
		RouteToken:  routeID,
		HostName:    l.HostName,
		Version:     l.Version,
		AuthKey:     l.AuthKey,
		HTTPClient:  l.HTTPClient,
		OnConnected: l.OnConnected,
	})
	if err != nil {
		return err
	}

	l.rawMu.Lock()
	l.activeRaw = rawLn
	l.rawMu.Unlock()

	streamCtx, cancelStreams := context.WithCancel(ctx)
	var wg sync.WaitGroup
	defer func() {
		l.rawMu.Lock()
		if l.activeRaw == rawLn {
			l.activeRaw = nil
		}
		l.rawMu.Unlock()
		cancelStreams()
		_ = rawLn.Close()
		wg.Wait()
	}()

	for {
		rawConn, acceptErr := rawLn.AcceptRaw(streamCtx)
		if acceptErr != nil {
			if ctx.Err() != nil {
				return nil
			}
			return acceptErr
		}

		wg.Add(1)
		go func(raw RawFrameConn) {
			defer wg.Done()

			hsCtx, cancelHS := context.WithTimeout(streamCtx, hsTimeout)
			stream, hsErr := hostHandshakeE2EE(hsCtx, raw, routeID, hostStaticPriv, hostStaticPubBytes)
			cancelHS()
			if hsErr != nil {
				_ = raw.Close()
				return
			}
			defer func() { _ = stream.Close() }()

			if l.OnStream != nil {
				l.OnStream(streamCtx, stream)
			}
		}(rawConn)
	}
}

// UpgradeClientE2EE runs the client side of skein's authenticated X25519 +
// HKDF-SHA256 + ChaCha20-Poly1305 handshake over any raw message-framed tunnel.
func UpgradeClientE2EE(ctx context.Context, raw RawFrameConn, routeID, hostLabel, expectedPubStr string) (Stream, error) {
	if raw == nil {
		return nil, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "raw relay connection is nil", nil)
	}
	if strings.TrimSpace(hostLabel) == "" {
		hostLabel = routeID
	}

	clientEphPriv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("transport: generate client ephemeral X25519 key: %w", err)
	}
	clientEphPubBytes := clientEphPriv.PublicKey().Bytes()

	var challenge [32]byte
	if _, err := rand.Read(challenge[:]); err != nil {
		return nil, fmt.Errorf("transport: generate E2EE challenge: %w", err)
	}

	helloBytes, err := json.Marshal(relayClientHello{
		Version:      protocol.SchemaVersion,
		Suite:        protocol.RelayCipherSuiteX25519ChaCha20Poly1305,
		ClientEphPub: base64.RawURLEncoding.EncodeToString(clientEphPubBytes),
		Challenge:    base64.RawURLEncoding.EncodeToString(challenge[:]),
	})
	if err != nil {
		return nil, err
	}
	if err := writeTypedRaw(ctx, raw, e2eeFrameClientHello, helloBytes); err != nil {
		return nil, fmt.Errorf("transport: send relay ClientHello: %w", err)
	}

	hostPayloadRaw, err := readTypedRaw(ctx, raw, e2eeFrameHostHello, hostLabel, expectedPubStr)
	if err != nil {
		return nil, err
	}

	var hostHello relayHostHello
	if err := json.Unmarshal(hostPayloadRaw, &hostHello); err != nil {
		return nil, newE2EEAuthFailedError(hostLabel, expectedPubStr, "")
	}

	actualPubStr := strings.TrimSpace(hostHello.HostStaticPub)
	expectedPubBytes, expErr := decodeB64URL(expectedPubStr)
	actualPubBytes, actErr := decodeB64URL(actualPubStr)
	if expErr != nil || actErr != nil || len(expectedPubBytes) != 32 || len(actualPubBytes) != 32 ||
		subtle.ConstantTimeCompare(expectedPubBytes, actualPubBytes) != 1 {
		return nil, newE2EEAuthFailedError(hostLabel, expectedPubStr, actualPubStr)
	}

	pinnedHostStaticPub, err := ecdh.X25519().NewPublicKey(expectedPubBytes)
	if err != nil {
		return nil, newE2EEAuthFailedError(hostLabel, expectedPubStr, actualPubStr)
	}

	hostEphBytes, err := decodeB64URL(hostHello.HostEphPub)
	if err != nil || len(hostEphBytes) != 32 {
		return nil, newE2EEAuthFailedError(hostLabel, expectedPubStr, actualPubStr)
	}
	hostEphPub, err := ecdh.X25519().NewPublicKey(hostEphBytes)
	if err != nil {
		return nil, newE2EEAuthFailedError(hostLabel, expectedPubStr, actualPubStr)
	}

	dhEE, err := clientEphPriv.ECDH(hostEphPub)
	if err != nil {
		return nil, newE2EEAuthFailedError(hostLabel, expectedPubStr, actualPubStr)
	}
	dhES, err := clientEphPriv.ECDH(pinnedHostStaticPub)
	if err != nil {
		return nil, newE2EEAuthFailedError(hostLabel, expectedPubStr, actualPubStr)
	}
	ikm := append(append(make([]byte, 0, 64), dhEE...), dhES...)

	kHS, kC2H, kH2C, transcript, err := deriveRelayKeys(ikm, routeID, clientEphPubBytes, hostEphBytes, expectedPubBytes, challenge[:])
	if err != nil {
		return nil, err
	}

	hsAEAD, err := chacha20poly1305.New(kHS)
	if err != nil {
		return nil, err
	}
	proofBytes, err := decodeB64URL(hostHello.ProofTag)
	if err != nil {
		return nil, newE2EEAuthFailedError(hostLabel, expectedPubStr, actualPubStr)
	}
	hostHSNonce := BuildRelayNonce(RelayDirHostToClient, 0)
	proofPlain, err := hsAEAD.Open(nil, hostHSNonce[:], proofBytes, transcript[:])
	if err != nil || string(proofPlain) != "skein-host-proof:"+routeID {
		return nil, newE2EEAuthFailedError(hostLabel, expectedPubStr, actualPubStr)
	}

	// Send mutual ClientFinished proof so Host confirms key agreement before returning.
	clientHSNonce := BuildRelayNonce(RelayDirClientToHost, 0)
	clientProof := hsAEAD.Seal(nil, clientHSNonce[:], []byte("skein-client-proof:"+routeID), transcript[:])
	finBytes, err := json.Marshal(relayClientFinished{
		Version:  protocol.SchemaVersion,
		ProofTag: base64.RawURLEncoding.EncodeToString(clientProof),
	})
	if err != nil {
		return nil, err
	}
	if err := writeTypedRaw(ctx, raw, e2eeFrameClientFinished, finBytes); err != nil {
		return nil, fmt.Errorf("transport: send relay ClientFinished: %w", err)
	}

	sendAEAD, err := chacha20poly1305.New(kC2H)
	if err != nil {
		return nil, err
	}
	recvAEAD, err := chacha20poly1305.New(kH2C)
	if err != nil {
		return nil, err
	}

	return &relayStream{
		raw:       raw,
		routeID:   routeID,
		hostLabel: hostLabel,
		localDir:  RelayDirClientToHost,
		peerDir:   RelayDirHostToClient,
		sendAEAD:  sendAEAD,
		recvAEAD:  recvAEAD,
	}, nil
}

// UpgradeHostE2EE runs the host side of skein's authenticated X25519 +
// HKDF-SHA256 + ChaCha20-Poly1305 handshake over any raw message-framed tunnel.
func UpgradeHostE2EE(ctx context.Context, raw RawFrameConn, routeID string, identity RelayIdentity) (Stream, error) {
	if raw == nil {
		return nil, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "raw relay connection is nil", nil)
	}
	resolvedRouteID := strings.TrimSpace(routeID)
	if resolvedRouteID == "" {
		resolvedRouteID = strings.TrimSpace(identity.RouteID)
	}
	if len(resolvedRouteID) < 16 {
		return nil, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "relay route_id must be at least 16 characters", nil)
	}
	hostStaticPriv, hostStaticPubBytes, err := parseAndVerifyRelayIdentity(identity)
	if err != nil {
		return nil, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, fmt.Sprintf("invalid host relay identity: %v", err), nil)
	}
	return hostHandshakeE2EE(ctx, raw, resolvedRouteID, hostStaticPriv, hostStaticPubBytes)
}

func hostHandshakeE2EE(ctx context.Context, raw RawFrameConn, routeID string, hostStaticPriv *ecdh.PrivateKey, hostStaticPubBytes []byte) (*relayStream, error) {
	rawClientHello, err := readTypedRaw(ctx, raw, e2eeFrameClientHello, routeID, "")
	if err != nil {
		return nil, err
	}

	var clientHello relayClientHello
	if err := json.Unmarshal(rawClientHello, &clientHello); err != nil {
		return nil, newE2EEAuthFailedError(routeID, "", "")
	}

	clientEphBytes, err := decodeB64URL(clientHello.ClientEphPub)
	if err != nil || len(clientEphBytes) != 32 {
		return nil, newE2EEAuthFailedError(routeID, "", "")
	}
	challengeBytes, err := decodeB64URL(clientHello.Challenge)
	if err != nil || len(challengeBytes) != 32 {
		return nil, newE2EEAuthFailedError(routeID, "", "")
	}
	clientEphPub, err := ecdh.X25519().NewPublicKey(clientEphBytes)
	if err != nil {
		return nil, newE2EEAuthFailedError(routeID, "", "")
	}

	hostEphPriv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("transport: generate host ephemeral X25519 key: %w", err)
	}
	hostEphPubBytes := hostEphPriv.PublicKey().Bytes()

	dhEE, err := hostEphPriv.ECDH(clientEphPub)
	if err != nil {
		return nil, newE2EEAuthFailedError(routeID, "", "")
	}
	dhSE, err := hostStaticPriv.ECDH(clientEphPub)
	if err != nil {
		return nil, newE2EEAuthFailedError(routeID, "", "")
	}
	ikm := append(append(make([]byte, 0, 64), dhEE...), dhSE...)

	kHS, kC2H, kH2C, transcript, err := deriveRelayKeys(ikm, routeID, clientEphBytes, hostEphPubBytes, hostStaticPubBytes, challengeBytes)
	if err != nil {
		return nil, err
	}

	hsAEAD, err := chacha20poly1305.New(kHS)
	if err != nil {
		return nil, err
	}
	hostHSNonce := BuildRelayNonce(RelayDirHostToClient, 0)
	hostProof := hsAEAD.Seal(nil, hostHSNonce[:], []byte("skein-host-proof:"+routeID), transcript[:])

	hostHelloBytes, err := json.Marshal(relayHostHello{
		Version:       protocol.SchemaVersion,
		Suite:         protocol.RelayCipherSuiteX25519ChaCha20Poly1305,
		HostEphPub:    base64.RawURLEncoding.EncodeToString(hostEphPubBytes),
		HostStaticPub: base64.RawURLEncoding.EncodeToString(hostStaticPubBytes),
		ProofTag:      base64.RawURLEncoding.EncodeToString(hostProof),
	})
	if err != nil {
		return nil, err
	}
	if err := writeTypedRaw(ctx, raw, e2eeFrameHostHello, hostHelloBytes); err != nil {
		return nil, fmt.Errorf("transport: send relay HostHello: %w", err)
	}

	rawFin, err := readTypedRaw(ctx, raw, e2eeFrameClientFinished, routeID, "")
	if err != nil {
		return nil, err
	}
	var fin relayClientFinished
	if err := json.Unmarshal(rawFin, &fin); err != nil {
		return nil, newE2EEAuthFailedError(routeID, "", "")
	}
	finProofBytes, err := decodeB64URL(fin.ProofTag)
	if err != nil {
		return nil, newE2EEAuthFailedError(routeID, "", "")
	}
	clientHSNonce := BuildRelayNonce(RelayDirClientToHost, 0)
	finPlain, err := hsAEAD.Open(nil, clientHSNonce[:], finProofBytes, transcript[:])
	if err != nil || string(finPlain) != "skein-client-proof:"+routeID {
		return nil, newE2EEAuthFailedError(routeID, "", "")
	}

	sendAEAD, err := chacha20poly1305.New(kH2C)
	if err != nil {
		return nil, err
	}
	recvAEAD, err := chacha20poly1305.New(kC2H)
	if err != nil {
		return nil, err
	}

	return &relayStream{
		raw:       raw,
		routeID:   routeID,
		hostLabel: routeID,
		localDir:  RelayDirHostToClient,
		peerDir:   RelayDirClientToHost,
		sendAEAD:  sendAEAD,
		recvAEAD:  recvAEAD,
	}, nil
}

func writeTypedRaw(ctx context.Context, raw RawFrameConn, frameType byte, payload []byte) error {
	buf := make([]byte, 1+len(payload))
	buf[0] = frameType
	copy(buf[1:], payload)
	return raw.WriteRaw(ctx, buf)
}

func readTypedRaw(ctx context.Context, raw RawFrameConn, expectedType byte, hostLabel, expectedPub string) ([]byte, error) {
	frame, err := raw.ReadRaw(ctx)
	if err != nil {
		return nil, err
	}
	if len(frame) < 2 || frame[0] != expectedType {
		return nil, newE2EEAuthFailedError(hostLabel, expectedPub, "")
	}
	return frame[1:], nil
}

func newE2EEAuthFailedError(host, expected, actual string) *protocol.RPCError {
	return protocol.NewRPCError(
		protocol.CodeFingerprintInvalid,
		protocol.ErrRelayE2EEAuthFailed,
		"E2EE relay authentication or integrity check failed",
		map[string]any{
			"host":     host,
			"expected": expected,
			"actual":   actual,
		},
	)
}

type relayStream struct {
	raw       RawFrameConn
	routeID   string
	hostLabel string
	localDir  RelayDirection
	peerDir   RelayDirection

	writeMu  sync.Mutex
	sendSeq  uint64
	sendAEAD cipher.AEAD

	readMu      sync.Mutex
	lastRecvSeq uint64
	recvAEAD    cipher.AEAD

	closeOnce sync.Once
	closeErr  error
}

func (s *relayStream) Mode() protocol.TransportMode {
	return protocol.TransportRelay
}

func (s *relayStream) WriteFrame(ctx context.Context, frame []byte) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	s.sendSeq++
	seq := s.sendSeq
	nonce := BuildRelayNonce(s.localDir, seq)
	aad := BuildRelayAAD(s.routeID, s.localDir, seq)

	wire := make([]byte, e2eeDataHeaderLen, e2eeDataHeaderLen+len(frame)+s.sendAEAD.Overhead())
	wire[0] = e2eeFrameCiphertext
	wire[1] = byte(s.localDir)
	binary.BigEndian.PutUint64(wire[2:10], seq)
	wire = s.sendAEAD.Seal(wire, nonce[:], frame, aad)

	return s.raw.WriteRaw(ctx, wire)
}

func (s *relayStream) ReadFrame(ctx context.Context) ([]byte, error) {
	s.readMu.Lock()
	defer s.readMu.Unlock()

	rawFrame, err := s.raw.ReadRaw(ctx)
	if err != nil {
		return nil, err
	}

	minLen := e2eeDataHeaderLen + s.recvAEAD.Overhead()
	if len(rawFrame) < minLen || rawFrame[0] != e2eeFrameCiphertext {
		return nil, newE2EEAuthFailedError(s.hostLabel, "", "")
	}

	frameDir := RelayDirection(rawFrame[1])
	if frameDir != s.peerDir {
		return nil, newE2EEAuthFailedError(s.hostLabel, s.peerDir.label(), frameDir.label())
	}

	seq := binary.BigEndian.Uint64(rawFrame[2:10])
	if seq == 0 || seq <= s.lastRecvSeq {
		return nil, protocol.NewRPCError(
			protocol.CodeFingerprintInvalid,
			protocol.ErrRelayE2EEAuthFailed,
			fmt.Sprintf("relay E2EE replay or non-monotonic seq (%d <= %d)", seq, s.lastRecvSeq),
			map[string]any{
				"host":     s.hostLabel,
				"expected": fmt.Sprintf(">%d", s.lastRecvSeq),
				"actual":   fmt.Sprintf("%d", seq),
			},
		)
	}

	nonce := BuildRelayNonce(s.peerDir, seq)
	aad := BuildRelayAAD(s.routeID, s.peerDir, seq)
	plaintext, err := s.recvAEAD.Open(nil, nonce[:], rawFrame[e2eeDataHeaderLen:], aad)
	if err != nil {
		return nil, newE2EEAuthFailedError(s.hostLabel, "", "")
	}

	s.lastRecvSeq = seq
	if len(plaintext) == 0 {
		return []byte{}, nil
	}
	return bytes.Clone(plaintext), nil
}

func closeRawFrameConnNow(raw RawFrameConn) error {
	if raw == nil {
		return nil
	}
	if fc, ok := raw.(FastCloser); ok {
		return fc.CloseNow()
	}
	return raw.Close()
}

func (s *relayStream) Close() error {
	s.closeOnce.Do(func() {
		if err := s.raw.Close(); err != nil && !errors.Is(err, io.EOF) {
			s.closeErr = err
		}
	})
	return s.closeErr
}

// CloseNow immediately aborts the underlying relay raw connection without waiting
// for a graceful WebSocket close handshake on half-open sockets.
func (s *relayStream) CloseNow() error {
	if fc, ok := s.raw.(FastCloser); ok {
		_ = fc.CloseNow()
	}
	s.closeOnce.Do(func() {
		if err := closeRawFrameConnNow(s.raw); err != nil && !errors.Is(err, io.EOF) {
			s.closeErr = err
		}
	})
	return s.closeErr
}
