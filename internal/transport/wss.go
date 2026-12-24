package transport

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	tlsCertFileName = "server.crt"
	tlsKeyFileName  = "server.key"
)

// CertFingerprintSHA256 computes `"sha256:<64-hex>"` over raw DER certificate bytes.
func CertFingerprintSHA256(certDER []byte) string {
	if len(certDER) == 0 {
		return ""
	}
	sum := sha256.Sum256(certDER)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// EnsureTLSIdentity loads or generates a 10-year self-signed Ed25519 TLS certificate
// and 0600 PKCS#8 private key inside dir, returning the tls.Certificate and its
// `"sha256:<64-hex>"` leaf fingerprint.
func EnsureTLSIdentity(dir string) (tls.Certificate, string, error) {
	var zero tls.Certificate
	if strings.TrimSpace(dir) == "" {
		return zero, "", errors.New("transport: TLS identity directory must not be empty")
	}
	cleanDir := filepath.Clean(dir)
	if err := os.MkdirAll(cleanDir, 0o700); err != nil {
		return zero, "", fmt.Errorf("transport: create TLS dir %q: %w", cleanDir, err)
	}
	_ = os.Chmod(cleanDir, 0o700)

	certPath := filepath.Join(cleanDir, tlsCertFileName)
	keyPath := filepath.Join(cleanDir, tlsKeyFileName)

	if cert, fp, ok := tryLoadValidTLSIdentity(certPath, keyPath); ok {
		return cert, fp, nil
	}

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return zero, "", fmt.Errorf("transport: generate Ed25519 key: %w", err)
	}

	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return zero, "", fmt.Errorf("transport: generate certificate serial: %w", err)
	}

	now := time.Now().UTC()
	tmpl := x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			CommonName:   "skeind-self-signed",
			Organization: []string{"skein"},
		},
		NotBefore:             now.Add(-5 * time.Minute),
		NotAfter:              now.AddDate(10, 0, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              []string{"localhost", "skeind.local"},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
	}

	derBytes, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, pub, priv)
	if err != nil {
		return zero, "", fmt.Errorf("transport: create Ed25519 self-signed certificate: %w", err)
	}

	pkcs8Bytes, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return zero, "", fmt.Errorf("transport: marshal Ed25519 private key: %w", err)
	}

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: derBytes})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8Bytes})

	if err := writeAtomicSecretFile(cleanDir, keyPath, keyPEM); err != nil {
		return zero, "", fmt.Errorf("transport: write %q: %w", keyPath, err)
	}
	if err := writeAtomicSecretFile(cleanDir, certPath, certPEM); err != nil {
		return zero, "", fmt.Errorf("transport: write %q: %w", certPath, err)
	}

	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return zero, "", fmt.Errorf("transport: parse generated X509 keypair: %w", err)
	}
	if leaf, parseErr := x509.ParseCertificate(derBytes); parseErr == nil {
		cert.Leaf = leaf
	}
	return cert, CertFingerprintSHA256(derBytes), nil
}

func tryLoadValidTLSIdentity(certPath, keyPath string) (tls.Certificate, string, bool) {
	cert, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil || len(cert.Certificate) == 0 {
		return tls.Certificate{}, "", false
	}
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		return tls.Certificate{}, "", false
	}
	if !time.Now().UTC().Before(leaf.NotAfter) {
		return tls.Certificate{}, "", false
	}
	cert.Leaf = leaf
	return cert, CertFingerprintSHA256(cert.Certificate[0]), true
}

func writeAtomicSecretFile(dir, dstPath string, content []byte) error {
	tmp, err := os.CreateTemp(dir, ".secret-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	_ = os.Chmod(tmpPath, 0o600)
	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, dstPath); err != nil {
		return err
	}
	cleanup = false
	return os.Chmod(dstPath, 0o600)
}

// WSSDialer connects over TLS 1.3 (`wss://`) with mandatory Ed25519 leaf
// certificate SHA-256 fingerprint pinning, TLS 1.3 session resumption, and
// RFC 7692 permessage-deflate compression.
type WSSDialer struct {
	sessionCache tls.ClientSessionCache
}

// NewWSSDialer constructs a pinned TLS 1.3 WSS Dialer.
func NewWSSDialer() *WSSDialer {
	return &WSSDialer{
		sessionCache: tls.NewLRUClientSessionCache(64),
	}
}

// Mode returns protocol.TransportWSS.
func (d *WSSDialer) Mode() protocol.TransportMode {
	return protocol.TransportWSS
}

// Dial dials cfg.Address over TLS 1.3 and enforces cfg.CertFingerprintSHA256
// inside tls.Config.VerifyConnection.
func (d *WSSDialer) Dial(ctx context.Context, cfg EndpointConfig) (Stream, error) {
	wssURL, err := normalizeWSSURL(cfg.Address)
	if err != nil {
		return nil, err
	}

	normalizedExpected, expectedValid := normalizeCertPin(cfg.CertFingerprintSHA256)
	var capturedPinErr *protocol.RPCError

	var sessionCache tls.ClientSessionCache
	if d != nil {
		sessionCache = d.sessionCache
	}

	tlsCfg := &tls.Config{
		MinVersion:         tls.VersionTLS13,
		InsecureSkipVerify: true, // Standard CA chain bypassed strictly in favor of mandatory SHA-256 leaf pinning below.
		ClientSessionCache: sessionCache,
		VerifyConnection: func(cs tls.ConnectionState) error {
			actualFP := ""
			if len(cs.PeerCertificates) > 0 {
				actualFP = CertFingerprintSHA256(cs.PeerCertificates[0].Raw)
			}
			if !expectedValid || actualFP == "" ||
				subtle.ConstantTimeCompare([]byte(normalizedExpected), []byte(actualFP)) != 1 {
				capturedPinErr = protocol.NewRPCError(
					protocol.CodeFingerprintInvalid,
					protocol.ErrCertFingerprintMismatch,
					"TLS 1.3 leaf certificate fingerprint mismatch",
					map[string]any{
						"host":     cfg.Address,
						"expected": cfg.CertFingerprintSHA256,
						"actual":   actualFP,
					},
				)
				return capturedPinErr
			}
			return nil
		},
	}

	tr := &http.Transport{
		Proxy:                 nil, // Never hijack private intranet/VPN IPs via system HTTP proxy
		DisableKeepAlives:     true,
		ForceAttemptHTTP2:     false,
		TLSClientConfig:       tlsCfg,
		TLSHandshakeTimeout:   8 * time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
		DialContext: (&net.Dialer{
			Timeout:   10 * time.Second,
			KeepAlive: 15 * time.Second,
		}).DialContext,
	}

	hdr := make(http.Header)
	if strings.TrimSpace(cfg.Token) != "" {
		hdr.Set("Authorization", "Bearer "+strings.TrimSpace(cfg.Token))
	}

	conn, resp, err := websocket.Dial(ctx, wssURL, &websocket.DialOptions{
		HTTPClient:      &http.Client{Transport: tr},
		HTTPHeader:      hdr,
		CompressionMode: websocket.CompressionContextTakeover,
	})
	if err != nil {
		tr.CloseIdleConnections()
		if capturedPinErr != nil {
			return nil, capturedPinErr
		}
		var rpcErr *protocol.RPCError
		if errors.As(err, &rpcErr) && rpcErr != nil {
			return nil, rpcErr
		}
		if resp != nil && (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden) {
			return nil, protocol.NewRPCError(protocol.CodeUnauthorized, protocol.ErrUnauthorized, "WSS bearer token rejected", nil)
		}
		return nil, fmt.Errorf("transport: wss dial %s: %w", wssURL, err)
	}

	return NewWSStream(conn, protocol.TransportWSS, func() error {
		tr.CloseIdleConnections()
		return nil
	}), nil
}

func normalizeWSSURL(rawAddr string) (string, error) {
	trimmed := strings.TrimSpace(rawAddr)
	if trimmed == "" {
		return "", protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "wss endpoint address is empty", nil)
	}
	if !strings.Contains(trimmed, "://") {
		trimmed = "wss://" + trimmed + "/ws"
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" {
		return "", protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, fmt.Sprintf("invalid wss url %q", rawAddr), nil)
	}
	switch strings.ToLower(u.Scheme) {
	case "wss":
	case "https":
		u.Scheme = "wss"
	default:
		return "", protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, fmt.Sprintf("wss dialer requires wss:// scheme, got %q", u.Scheme), nil)
	}
	if u.Path == "" {
		u.Path = "/ws"
	}
	return u.String(), nil
}

func normalizeCertPin(pin string) (string, bool) {
	trimmed := strings.TrimSpace(pin)
	if len(trimmed) != len("sha256:")+64 || !strings.EqualFold(trimmed[:7], "sha256:") {
		return "", false
	}
	rawHex := strings.ToLower(trimmed[7:])
	if _, err := hex.DecodeString(rawHex); err != nil {
		return "", false
	}
	return "sha256:" + rawHex, true
}
