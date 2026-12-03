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
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/crypto/chacha20poly1305"

	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	maxRelayWSBytes = 24 << 20

	directionTagClientToHost uint32 = 0x01
	directionTagHostToClient uint32 = 0x02

	hkdfInfoHandshake = "skein-v1-hs-proof"
	hkdfInfoC2H       = "skein-v1-c2h"
	hkdfInfoH2C       = "skein-v1-h2c"
)

// RelayIdentity holds the persistent X25519 static keypair and default route ID
// used by skeind to authenticate outbound E2EE Relay streams without accounts or CAs.
type RelayIdentity struct {
	PrivateKeyX25519 string `json:"private_key_x25519"` // base64url 32-byte scalar
	PublicKeyX25519  string `json:"public_key_x25519"`  // base64url 32-byte point
	RouteID          string `json:"route_id"`           // e.g. "rt_<24-hex>"
}

// GenerateX25519Identity generates a fresh X25519 static identity and random 96-bit route ID.
func GenerateX25519Identity() (RelayIdentity, error) {
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return RelayIdentity{}, fmt.Errorf("transport: generate X25519 key: %w", err)
	}
	var routeBytes [12]byte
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
					var routeBytes [12]byte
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
func BuildRelayNonce(senderRole protocol.RelayRole, seq uint64) [chacha20poly1305.NonceSize]byte {
	var nonce [chacha20poly1305.NonceSize]byte
	tag := directionTagClientToHost
	if senderRole == protocol.RelayRoleHost {
		tag = directionTagHostToClient
	}
	binary.BigEndian.PutUint32(nonce[0:4], tag)
	binary.BigEndian.PutUint64(nonce[4:12], seq)
	return nonce
}

// BuildRelayAAD constructs the canonical AEAD additional authenticated data:
// `route_id || "|" || sender_role || "|" || seq`.
func BuildRelayAAD(routeID string, senderRole protocol.RelayRole, seq uint64) []byte {
	return []byte(fmt.Sprintf("%s|%s|%d", routeID, senderRole, seq))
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

// RelayDialer connects to skein-relay as a client, binds RouteID, and performs
// an authenticated X25519 + HKDF-SHA256 + ChaCha20-Poly1305 E2EE handshake
// pinned to EndpointConfig.RelayFallback.HostPublicKeyX25519.
type RelayDialer struct {
	HTTPClient *http.Client
}

// NewRelayDialer creates a zero-telemetry E2EE RelayDialer.
func NewRelayDialer() *RelayDialer {
	return &RelayDialer{}
}

// Mode returns protocol.TransportRelay.
func (d *RelayDialer) Mode() protocol.TransportMode {
	return protocol.TransportRelay
}

// Dial connects to the blind-forwarding relay, waits for relay.ready, verifies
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
	relayURL, err := normalizeRelayWSURL(cfg.RelayFallback.RelayURL)
	if err != nil {
		return nil, err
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

	conn, _, err := websocket.Dial(ctx, relayURL, &websocket.DialOptions{
		HTTPClient: d.HTTPClient,
	})
	if err != nil {
		return nil, protocol.NewRPCError(
			protocol.CodeRelayError,
			protocol.ErrRelayUnreachable,
			fmt.Sprintf("dial relay %s: %v", relayURL, err),
			map[string]any{"relay_url": relayURL},
		)
	}
	conn.SetReadLimit(maxRelayWSBytes)

	if err := bindAndAwaitReady(ctx, conn, routeID, protocol.RelayRoleClient); err != nil {
		_ = conn.CloseNow()
		return nil, err
	}

	stream, err := clientHandshakeE2EE(ctx, conn, routeID, hostLabel, expectedPubStr)
	if err != nil {
		_ = conn.CloseNow()
		return nil, err
	}
	return stream, nil
}

// AcceptRelayStream connects outbound from skeind to relayURL under RelayRoleHost,
// waits for an attaching client (`relay.ready`), and completes the E2EE handshake.
func AcceptRelayStream(ctx context.Context, relayURL, routeID string, identity RelayIdentity, httpClient *http.Client) (Stream, error) {
	normURL, resolvedRouteID, hostStaticPriv, hostStaticPubBytes, err := validateRelayHostConfig(relayURL, routeID, identity)
	if err != nil {
		return nil, err
	}

	conn, _, err := websocket.Dial(ctx, normURL, &websocket.DialOptions{
		HTTPClient: httpClient,
	})
	if err != nil {
		return nil, protocol.NewRPCError(
			protocol.CodeRelayError,
			protocol.ErrRelayUnreachable,
			fmt.Sprintf("host dial relay %s: %v", normURL, err),
			map[string]any{"relay_url": normURL},
		)
	}
	conn.SetReadLimit(maxRelayWSBytes)

	if err := bindAndAwaitReady(ctx, conn, resolvedRouteID, protocol.RelayRoleHost); err != nil {
		_ = conn.CloseNow()
		return nil, err
	}

	stream, err := hostHandshakeE2EE(ctx, conn, resolvedRouteID, hostStaticPriv, hostStaticPubBytes)
	if err != nil {
		_ = conn.CloseNow()
		return nil, err
	}
	return stream, nil
}

func validateRelayHostConfig(relayURL, routeID string, identity RelayIdentity) (string, string, *ecdh.PrivateKey, []byte, error) {
	normURL, err := normalizeRelayWSURL(relayURL)
	if err != nil {
		return "", "", nil, nil, err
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
	return normURL, resolvedRouteID, hostStaticPriv, hostStaticPubBytes, nil
}

// RelayHostListener continuously maintains an outbound host binding on skein-relay
// so incoming client sessions can attach through dual-NAT without port forwarding.
type RelayHostListener struct {
	RelayURL   string
	RouteID    string
	Identity   RelayIdentity
	HTTPClient *http.Client
	OnStream   func(context.Context, Stream)
}

// NewRelayHostListener constructs an outbound E2EE RelayHostListener.
func NewRelayHostListener(relayURL string, identity RelayIdentity, onStream func(context.Context, Stream)) *RelayHostListener {
	return &RelayHostListener{
		RelayURL: relayURL,
		RouteID:  identity.RouteID,
		Identity: identity,
		OnStream: onStream,
	}
}

const (
	relayHostInitialBackoff = 25 * time.Millisecond
	relayHostMaxBackoff     = time.Second
)

// Serve accepts sequential E2EE relay streams until ctx is cancelled, invoking
// OnStream synchronously before re-binding the single-slot RouteID on skein-relay.
func (l *RelayHostListener) Serve(ctx context.Context) error {
	if l == nil {
		return protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "relay host listener is nil", nil)
	}
	normURL, routeID, _, _, err := validateRelayHostConfig(l.RelayURL, l.RouteID, l.Identity)
	if err != nil {
		return err
	}

	backoff := relayHostInitialBackoff
	for {
		if ctx.Err() != nil {
			return nil
		}
		stream, err := AcceptRelayStream(ctx, normURL, routeID, l.Identity, l.HTTPClient)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			timer := time.NewTimer(backoff)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil
			case <-timer.C:
			}
			if backoff < relayHostMaxBackoff {
				backoff = min(relayHostMaxBackoff, backoff*2)
			}
			continue
		}
		backoff = relayHostInitialBackoff
		if l.OnStream != nil {
			l.OnStream(ctx, stream)
		}
		_ = stream.Close()
	}
}

func bindAndAwaitReady(ctx context.Context, conn *websocket.Conn, routeID string, role protocol.RelayRole) error {
	bindEnv := protocol.RelayEnvelope{
		SchemaVersion: protocol.SchemaVersion,
		Type:          protocol.RelayFrameBind,
		RouteID:       routeID,
		Role:          role,
	}
	if err := writeRelayEnvelope(ctx, conn, bindEnv); err != nil {
		return fmt.Errorf("transport: send relay.bind: %w", err)
	}

	for {
		env, err := readRelayEnvelope(ctx, conn)
		if err != nil {
			return err
		}
		switch env.Type {
		case protocol.RelayFrameReady:
			return nil
		case protocol.RelayFramePing:
			_ = writeRelayEnvelope(ctx, conn, protocol.RelayEnvelope{
				SchemaVersion: protocol.SchemaVersion,
				Type:          protocol.RelayFramePong,
				RouteID:       routeID,
				Seq:           env.Seq,
			})
		case protocol.RelayFramePong:
			continue
		case protocol.RelayFrameError:
			if env.Error != nil {
				return env.Error
			}
			return protocol.NewRPCError(protocol.CodeRelayError, protocol.ErrRelayUnreachable, "relay bind error", nil)
		case protocol.RelayFramePeerGone:
			return io.EOF
		default:
			return protocol.NewRPCError(protocol.CodeRelayError, protocol.ErrInvalidRequest, fmt.Sprintf("unexpected relay frame %q while awaiting ready", env.Type), nil)
		}
	}
}

func clientHandshakeE2EE(ctx context.Context, conn *websocket.Conn, routeID, hostLabel, expectedPubStr string) (*relayStream, error) {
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

	if err := writeRelayEnvelope(ctx, conn, protocol.RelayEnvelope{
		SchemaVersion:      protocol.SchemaVersion,
		Type:               protocol.RelayFrameCiphertext,
		RouteID:            routeID,
		Role:               protocol.RelayRoleClient,
		CipherSuite:        protocol.RelayCipherSuiteX25519ChaCha20Poly1305,
		EphemeralPubX25519: base64.RawURLEncoding.EncodeToString(clientEphPubBytes),
		Ciphertext:         base64.RawURLEncoding.EncodeToString(helloBytes),
	}); err != nil {
		return nil, fmt.Errorf("transport: send relay ClientHello: %w", err)
	}

	hostEnv, err := awaitHandshakeEnvelope(ctx, conn, routeID, protocol.RelayRoleHost)
	if err != nil {
		return nil, err
	}

	hostPayloadRaw, err := decodeB64URL(hostEnv.Ciphertext)
	if err != nil {
		return nil, newE2EEAuthFailedError(hostLabel, expectedPubStr, "")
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
	hostHSNonce := BuildRelayNonce(protocol.RelayRoleHost, 0)
	proofPlain, err := hsAEAD.Open(nil, hostHSNonce[:], proofBytes, transcript[:])
	if err != nil || string(proofPlain) != "skein-host-proof:"+routeID {
		return nil, newE2EEAuthFailedError(hostLabel, expectedPubStr, actualPubStr)
	}

	// Send mutual ClientFinished proof so Host confirms key agreement before returning.
	clientHSNonce := BuildRelayNonce(protocol.RelayRoleClient, 0)
	clientProof := hsAEAD.Seal(nil, clientHSNonce[:], []byte("skein-client-proof:"+routeID), transcript[:])
	finBytes, err := json.Marshal(relayClientFinished{
		Version:  protocol.SchemaVersion,
		ProofTag: base64.RawURLEncoding.EncodeToString(clientProof),
	})
	if err != nil {
		return nil, err
	}
	if err := writeRelayEnvelope(ctx, conn, protocol.RelayEnvelope{
		SchemaVersion: protocol.SchemaVersion,
		Type:          protocol.RelayFrameCiphertext,
		RouteID:       routeID,
		Role:          protocol.RelayRoleClient,
		CipherSuite:   protocol.RelayCipherSuiteX25519ChaCha20Poly1305,
		Ciphertext:    base64.RawURLEncoding.EncodeToString(finBytes),
	}); err != nil {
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
		conn:      conn,
		routeID:   routeID,
		hostLabel: hostLabel,
		localRole: protocol.RelayRoleClient,
		peerRole:  protocol.RelayRoleHost,
		sendAEAD:  sendAEAD,
		recvAEAD:  recvAEAD,
	}, nil
}

func hostHandshakeE2EE(ctx context.Context, conn *websocket.Conn, routeID string, hostStaticPriv *ecdh.PrivateKey, hostStaticPubBytes []byte) (*relayStream, error) {
	clientEnv, err := awaitHandshakeEnvelope(ctx, conn, routeID, protocol.RelayRoleClient)
	if err != nil {
		return nil, err
	}

	rawClientHello, err := decodeB64URL(clientEnv.Ciphertext)
	if err != nil {
		return nil, newE2EEAuthFailedError(routeID, "", "")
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
	hostHSNonce := BuildRelayNonce(protocol.RelayRoleHost, 0)
	hostProof := hsAEAD.Seal(nil, hostHSNonce[:], []byte("skein-host-proof:"+routeID), transcript[:])

	hostStaticPubB64 := base64.RawURLEncoding.EncodeToString(hostStaticPubBytes)
	hostEphPubB64 := base64.RawURLEncoding.EncodeToString(hostEphPubBytes)

	hostHelloBytes, err := json.Marshal(relayHostHello{
		Version:       protocol.SchemaVersion,
		Suite:         protocol.RelayCipherSuiteX25519ChaCha20Poly1305,
		HostEphPub:    hostEphPubB64,
		HostStaticPub: hostStaticPubB64,
		ProofTag:      base64.RawURLEncoding.EncodeToString(hostProof),
	})
	if err != nil {
		return nil, err
	}

	if err := writeRelayEnvelope(ctx, conn, protocol.RelayEnvelope{
		SchemaVersion:      protocol.SchemaVersion,
		Type:               protocol.RelayFrameCiphertext,
		RouteID:            routeID,
		Role:               protocol.RelayRoleHost,
		CipherSuite:        protocol.RelayCipherSuiteX25519ChaCha20Poly1305,
		EphemeralPubX25519: hostEphPubB64,
		Ciphertext:         base64.RawURLEncoding.EncodeToString(hostHelloBytes),
	}); err != nil {
		return nil, fmt.Errorf("transport: send relay HostHello: %w", err)
	}

	finEnv, err := awaitHandshakeEnvelope(ctx, conn, routeID, protocol.RelayRoleClient)
	if err != nil {
		return nil, err
	}
	rawFin, err := decodeB64URL(finEnv.Ciphertext)
	if err != nil {
		return nil, newE2EEAuthFailedError(routeID, "", "")
	}
	var fin relayClientFinished
	if err := json.Unmarshal(rawFin, &fin); err != nil {
		return nil, newE2EEAuthFailedError(routeID, "", "")
	}
	finProofBytes, err := decodeB64URL(fin.ProofTag)
	if err != nil {
		return nil, newE2EEAuthFailedError(routeID, "", "")
	}
	clientHSNonce := BuildRelayNonce(protocol.RelayRoleClient, 0)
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
		conn:      conn,
		routeID:   routeID,
		hostLabel: routeID,
		localRole: protocol.RelayRoleHost,
		peerRole:  protocol.RelayRoleClient,
		sendAEAD:  sendAEAD,
		recvAEAD:  recvAEAD,
	}, nil
}

func awaitHandshakeEnvelope(ctx context.Context, conn *websocket.Conn, routeID string, expectedPeerRole protocol.RelayRole) (protocol.RelayEnvelope, error) {
	for {
		env, err := readRelayEnvelope(ctx, conn)
		if err != nil {
			return protocol.RelayEnvelope{}, err
		}
		switch env.Type {
		case protocol.RelayFrameCiphertext:
			if env.Role != "" && env.Role != expectedPeerRole {
				return protocol.RelayEnvelope{}, newE2EEAuthFailedError(routeID, "", "")
			}
			return env, nil
		case protocol.RelayFramePing:
			_ = writeRelayEnvelope(ctx, conn, protocol.RelayEnvelope{
				SchemaVersion: protocol.SchemaVersion,
				Type:          protocol.RelayFramePong,
				RouteID:       routeID,
				Seq:           env.Seq,
			})
		case protocol.RelayFramePong:
			continue
		case protocol.RelayFramePeerGone:
			return protocol.RelayEnvelope{}, io.EOF
		case protocol.RelayFrameError:
			if env.Error != nil {
				return protocol.RelayEnvelope{}, env.Error
			}
			return protocol.RelayEnvelope{}, protocol.NewRPCError(protocol.CodeRelayError, protocol.ErrRelayUnreachable, "relay error during E2EE handshake", nil)
		default:
			return protocol.RelayEnvelope{}, newE2EEAuthFailedError(routeID, "", "")
		}
	}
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
	conn      *websocket.Conn
	routeID   string
	hostLabel string
	localRole protocol.RelayRole
	peerRole  protocol.RelayRole

	writeMu sync.Mutex
	sendSeq uint64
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
	nonce := BuildRelayNonce(s.localRole, seq)
	aad := BuildRelayAAD(s.routeID, s.localRole, seq)
	ciphertext := s.sendAEAD.Seal(nil, nonce[:], frame, aad)

	env := protocol.RelayEnvelope{
		SchemaVersion: protocol.SchemaVersion,
		Type:          protocol.RelayFrameCiphertext,
		RouteID:       s.routeID,
		Role:          s.localRole,
		CipherSuite:   protocol.RelayCipherSuiteX25519ChaCha20Poly1305,
		Seq:           seq,
		Nonce:         base64.RawURLEncoding.EncodeToString(nonce[:]),
		Ciphertext:    base64.RawURLEncoding.EncodeToString(ciphertext),
	}
	return writeRelayEnvelope(ctx, s.conn, env)
}

func (s *relayStream) ReadFrame(ctx context.Context) ([]byte, error) {
	s.readMu.Lock()
	defer s.readMu.Unlock()

	for {
		env, err := readRelayEnvelope(ctx, s.conn)
		if err != nil {
			return nil, err
		}

		switch env.Type {
		case protocol.RelayFramePing:
			s.writeMu.Lock()
			_ = writeRelayEnvelope(ctx, s.conn, protocol.RelayEnvelope{
				SchemaVersion: protocol.SchemaVersion,
				Type:          protocol.RelayFramePong,
				RouteID:       s.routeID,
				Seq:           env.Seq,
			})
			s.writeMu.Unlock()
			continue

		case protocol.RelayFramePong:
			continue

		case protocol.RelayFramePeerGone:
			return nil, io.EOF

		case protocol.RelayFrameError:
			if env.Error != nil {
				return nil, env.Error
			}
			return nil, protocol.NewRPCError(protocol.CodeRelayError, protocol.ErrRelayUnreachable, "relay reported frame error", nil)

		case protocol.RelayFrameCiphertext:
			if env.Role != "" && env.Role != s.peerRole {
				return nil, newE2EEAuthFailedError(s.hostLabel, string(s.peerRole), string(env.Role))
			}
			if env.Seq == 0 || env.Seq <= s.lastRecvSeq {
				return nil, protocol.NewRPCError(
					protocol.CodeFingerprintInvalid,
					protocol.ErrRelayE2EEAuthFailed,
					fmt.Sprintf("relay E2EE replay or non-monotonic seq (%d <= %d)", env.Seq, s.lastRecvSeq),
					map[string]any{
						"host":     s.hostLabel,
						"expected": fmt.Sprintf(">%d", s.lastRecvSeq),
						"actual":   fmt.Sprintf("%d", env.Seq),
					},
				)
			}

			nonceBytes, err := decodeB64URL(env.Nonce)
			if err != nil || len(nonceBytes) != chacha20poly1305.NonceSize {
				return nil, newE2EEAuthFailedError(s.hostLabel, "", "")
			}
			expectedNonce := BuildRelayNonce(s.peerRole, env.Seq)
			if subtle.ConstantTimeCompare(nonceBytes, expectedNonce[:]) != 1 {
				return nil, newE2EEAuthFailedError(s.hostLabel, "", "")
			}

			ctBytes, err := decodeB64URL(env.Ciphertext)
			if err != nil {
				return nil, newE2EEAuthFailedError(s.hostLabel, "", "")
			}

			aad := BuildRelayAAD(s.routeID, s.peerRole, env.Seq)
			plaintext, err := s.recvAEAD.Open(nil, nonceBytes, ctBytes, aad)
			if err != nil {
				return nil, newE2EEAuthFailedError(s.hostLabel, "", "")
			}

			s.lastRecvSeq = env.Seq
			if len(plaintext) == 0 {
				return []byte{}, nil
			}
			return bytes.Clone(plaintext), nil

		default:
			return nil, newE2EEAuthFailedError(s.hostLabel, "", "")
		}
	}
}

func (s *relayStream) Close() error {
	s.closeOnce.Do(func() {
		if err := s.conn.Close(websocket.StatusNormalClosure, ""); err != nil {
			_ = s.conn.CloseNow()
		}
	})
	return s.closeErr
}

func writeRelayEnvelope(ctx context.Context, conn *websocket.Conn, env protocol.RelayEnvelope) error {
	data, err := json.Marshal(env)
	if err != nil {
		return err
	}
	return conn.Write(ctx, websocket.MessageText, data)
}

func readRelayEnvelope(ctx context.Context, conn *websocket.Conn) (protocol.RelayEnvelope, error) {
	_, raw, err := conn.Read(ctx)
	if err != nil {
		switch websocket.CloseStatus(err) {
		case websocket.StatusNormalClosure, websocket.StatusGoingAway:
			return protocol.RelayEnvelope{}, io.EOF
		}
		return protocol.RelayEnvelope{}, err
	}
	var env protocol.RelayEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return protocol.RelayEnvelope{}, protocol.NewRPCError(protocol.CodeParseError, protocol.ErrParseError, "invalid relay envelope JSON", nil)
	}
	return env, nil
}

func normalizeRelayWSURL(rawURL string) (string, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return "", protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "relay_url is empty", nil)
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" {
		return "", protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, fmt.Sprintf("invalid relay_url %q", rawURL), nil)
	}
	switch strings.ToLower(u.Scheme) {
	case "ws", "wss":
	case "http":
		u.Scheme = "ws"
	case "https":
		u.Scheme = "wss"
	default:
		return "", protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, fmt.Sprintf("unsupported relay_url scheme %q", u.Scheme), nil)
	}
	return u.String(), nil
}
