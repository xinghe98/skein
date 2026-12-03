package transport

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"

	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	defaultSSHPort           = "22"
	defaultSSHRemoteWS       = "ws://127.0.0.1:18971/ws"
	defaultKeepAliveInterval = 15 * time.Second
	defaultKeepAliveMaxMiss  = 3
)

// SSHOptions configures SSH tunnel authentication, host key verification, and keepalives.
type SSHOptions struct {
	PrivateKeyPEM         []byte
	PrivateKeyPath        string
	KnownHostsPath        string
	PinnedHostFingerprint string
	RemoteWSAddr          string
	KeepAliveInterval     time.Duration
	KeepAliveMaxMiss      int
	DialFn                func(ctx context.Context, network, addr string) (net.Conn, error)
}

// SSHDialer establishes an in-process SSH tunnel with strict host key verification
// (never InsecureIgnoreHostKey) and upgrades a remote loopback WebSocket stream.
type SSHDialer struct {
	opts SSHOptions
}

// NewSSHDialer creates an SSHDialer with the provided SSHOptions.
func NewSSHDialer(opts SSHOptions) *SSHDialer {
	return &SSHDialer{opts: opts}
}

// Mode returns protocol.TransportSSH.
func (d *SSHDialer) Mode() protocol.TransportMode {
	return protocol.TransportSSH
}

// SSHPublicKeyFingerprintSHA256 computes the canonical `"sha256:<64-hex>"` digest
// of an SSH public key's wire marshaling.
func SSHPublicKeyFingerprintSHA256(pub ssh.PublicKey) string {
	if pub == nil {
		return ""
	}
	sum := sha256.Sum256(pub.Marshal())
	return "sha256:" + hex.EncodeToString(sum[:])
}

// Dial connects to the SSH server described by cfg.Address, validates its host key,
// tunnels TCP to the remote loopback WebSocket, and starts background keepalives.
func (d *SSHDialer) Dial(ctx context.Context, cfg EndpointConfig) (Stream, error) {
	parsed, err := parseSSHEndpoint(cfg.Address, d.opts.RemoteWSAddr)
	if err != nil {
		return nil, err
	}

	authMethods, closeAuth, err := d.loadAuthMethods()
	if err != nil {
		if closeAuth != nil {
			closeAuth()
		}
		return nil, err
	}
	if closeAuth != nil {
		defer closeAuth()
	}
	if len(authMethods) == 0 {
		return nil, protocol.NewRPCError(
			protocol.CodeUnauthorized,
			protocol.ErrUnauthorized,
			"no SSH authentication keys or SSH agent available",
			map[string]any{"host": parsed.displayHost},
		)
	}

	var capturedHostKeyErr *protocol.RPCError
	hostKeyCb := d.buildHostKeyCallback(parsed.displayHost, cfg.CertFingerprintSHA256, &capturedHostKeyErr)

	sshCfg := &ssh.ClientConfig{
		User:            parsed.username,
		Auth:            authMethods,
		HostKeyCallback: hostKeyCb,
		Timeout:         15 * time.Second,
	}

	dialFn := d.opts.DialFn
	if dialFn == nil {
		var nd net.Dialer
		dialFn = nd.DialContext
	}

	rawConn, err := dialFn(ctx, "tcp", parsed.sshHostPort)
	if err != nil {
		return nil, fmt.Errorf("transport: ssh tcp dial %s: %w", parsed.sshHostPort, err)
	}

	if deadline, ok := ctx.Deadline(); ok {
		_ = rawConn.SetDeadline(deadline)
	}
	c, chans, reqs, err := ssh.NewClientConn(rawConn, parsed.sshHostPort, sshCfg)
	if closeAuth != nil {
		closeAuth()
	}
	_ = rawConn.SetDeadline(time.Time{})
	if err != nil {
		_ = rawConn.Close()
		if capturedHostKeyErr != nil {
			return nil, capturedHostKeyErr
		}
		var rpcErr *protocol.RPCError
		if errors.As(err, &rpcErr) && rpcErr != nil {
			return nil, rpcErr
		}
		return nil, fmt.Errorf("transport: ssh handshake %s: %w", parsed.sshHostPort, err)
	}

	sshClient := ssh.NewClient(c, chans, reqs)

	tr := &http.Transport{
		DialContext: func(dialCtx context.Context, network, addr string) (net.Conn, error) {
			return sshClient.DialContext(dialCtx, network, addr)
		},
	}

	hdr := make(http.Header)
	if strings.TrimSpace(cfg.Token) != "" {
		hdr.Set("Authorization", "Bearer "+strings.TrimSpace(cfg.Token))
	}

	wsConn, resp, err := websocket.Dial(ctx, parsed.remoteWSURL, &websocket.DialOptions{
		HTTPClient: &http.Client{Transport: tr},
		HTTPHeader: hdr,
	})
	if err != nil {
		tr.CloseIdleConnections()
		_ = sshClient.Close()
		if resp != nil && (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden) {
			return nil, protocol.NewRPCError(protocol.CodeUnauthorized, protocol.ErrUnauthorized, "remote daemon bearer token rejected over SSH tunnel", nil)
		}
		return nil, fmt.Errorf("transport: ssh remote ws dial %s: %w", parsed.remoteWSURL, err)
	}

	kaInterval := d.opts.KeepAliveInterval
	if kaInterval <= 0 {
		kaInterval = defaultKeepAliveInterval
	}
	kaMaxMiss := d.opts.KeepAliveMaxMiss
	if kaMaxMiss <= 0 {
		kaMaxMiss = defaultKeepAliveMaxMiss
	}

	kaCtx, cancelKA := context.WithCancel(context.Background())
	go keepAliveLoop(kaCtx, sshClient, wsConn, kaInterval, kaMaxMiss)

	cleanup := func() error {
		cancelKA()
		tr.CloseIdleConnections()
		return sshClient.Close()
	}
	return NewWSStream(wsConn, protocol.TransportSSH, cleanup), nil
}

type parsedSSHTarget struct {
	username    string
	sshHostPort string
	displayHost string
	remoteWSURL string
}

func parseSSHEndpoint(rawAddr, fallbackRemoteWS string) (parsedSSHTarget, error) {
	var out parsedSSHTarget
	trimmed := strings.TrimSpace(rawAddr)
	if trimmed == "" {
		return out, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "ssh endpoint address is empty", nil)
	}
	if !strings.Contains(trimmed, "://") {
		trimmed = "ssh://" + trimmed
	}
	u, err := url.Parse(trimmed)
	if err != nil || !strings.EqualFold(u.Scheme, "ssh") || u.Hostname() == "" {
		return out, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, fmt.Sprintf("invalid ssh endpoint %q", rawAddr), nil)
	}

	username := ""
	if u.User != nil {
		username = u.User.Username()
	}
	if username == "" {
		if curUser, uErr := user.Current(); uErr == nil && curUser.Username != "" {
			// On Windows user.Current().Username may be "DOMAIN\\user"; take basename.
			parts := strings.Split(curUser.Username, `\`)
			username = parts[len(parts)-1]
		}
	}
	if username == "" {
		username = "root"
	}

	port := u.Port()
	if port == "" {
		port = defaultSSHPort
	}
	sshHostPort := net.JoinHostPort(u.Hostname(), port)
	displayHost := u.Host
	if displayHost == "" {
		displayHost = sshHostPort
	}

	remoteWS := strings.TrimSpace(u.Query().Get("remote_ws"))
	if remoteWS == "" {
		remoteWS = strings.TrimSpace(fallbackRemoteWS)
	}
	if remoteWS == "" {
		remoteWS = defaultSSHRemoteWS
	}
	if !strings.Contains(remoteWS, "://") {
		remoteWS = "ws://" + remoteWS + "/ws"
	}
	wsParsed, err := url.Parse(remoteWS)
	if err != nil || (wsParsed.Scheme != "ws" && wsParsed.Scheme != "http") || wsParsed.Host == "" {
		return out, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, fmt.Sprintf("invalid ssh remote_ws url %q", remoteWS), nil)
	}
	wsParsed.Scheme = "ws"
	if wsParsed.Path == "" {
		wsParsed.Path = "/ws"
	}

	return parsedSSHTarget{
		username:    username,
		sshHostPort: sshHostPort,
		displayHost: displayHost,
		remoteWSURL: wsParsed.String(),
	}, nil
}

func (d *SSHDialer) loadAuthMethods() ([]ssh.AuthMethod, func(), error) {
	var methods []ssh.AuthMethod
	var signers []ssh.Signer

	if len(d.opts.PrivateKeyPEM) > 0 {
		signer, err := ssh.ParsePrivateKey(d.opts.PrivateKeyPEM)
		if err != nil {
			return nil, nil, protocol.NewRPCError(protocol.CodeUnauthorized, protocol.ErrUnauthorized, fmt.Sprintf("parse SSH private key PEM: %v", err), nil)
		}
		signers = append(signers, signer)
	}

	if strings.TrimSpace(d.opts.PrivateKeyPath) != "" {
		pemBytes, err := os.ReadFile(filepath.Clean(d.opts.PrivateKeyPath))
		if err != nil {
			return nil, nil, protocol.NewRPCError(protocol.CodeUnauthorized, protocol.ErrUnauthorized, fmt.Sprintf("read SSH private key %q: %v", d.opts.PrivateKeyPath, err), nil)
		}
		signer, err := ssh.ParsePrivateKey(pemBytes)
		if err != nil {
			return nil, nil, protocol.NewRPCError(protocol.CodeUnauthorized, protocol.ErrUnauthorized, fmt.Sprintf("parse SSH private key %q: %v", d.opts.PrivateKeyPath, err), nil)
		}
		signers = append(signers, signer)
	}

	if len(signers) > 0 {
		methods = append(methods, ssh.PublicKeys(signers...))
	}

	// Best-effort SSH_AUTH_SOCK support when present. Keep the agent socket open
	// until ssh.NewClientConn completes signing during handshake.
	var agentConn net.Conn
	if sock := strings.TrimSpace(os.Getenv("SSH_AUTH_SOCK")); sock != "" {
		if conn, err := net.DialTimeout("unix", sock, 2*time.Second); err == nil {
			ag := agent.NewClient(conn)
			if agentSigners, sErr := ag.Signers(); sErr == nil && len(agentSigners) > 0 {
				methods = append(methods, ssh.PublicKeys(agentSigners...))
				agentConn = conn
			} else {
				_ = conn.Close()
			}
		}
	}

	// Fallback to ~/.ssh/id_ed25519 if no explicit key or agent was supplied.
	if len(methods) == 0 {
		if home, err := os.UserHomeDir(); err == nil {
			defaultKey := filepath.Join(home, ".ssh", "id_ed25519")
			if pemBytes, rErr := os.ReadFile(defaultKey); rErr == nil {
				if signer, pErr := ssh.ParsePrivateKey(pemBytes); pErr == nil {
					methods = append(methods, ssh.PublicKeys(signer))
				}
			}
		}
	}

	var closeOnce sync.Once
	closeAuth := func() {
		closeOnce.Do(func() {
			if agentConn != nil {
				_ = agentConn.Close()
			}
		})
	}

	return methods, closeAuth, nil
}

func (d *SSHDialer) buildHostKeyCallback(displayHost, cfgPin string, outErr **protocol.RPCError) ssh.HostKeyCallback {
	pinnedRaw := strings.TrimSpace(d.opts.PinnedHostFingerprint)
	if pinnedRaw == "" {
		pinnedRaw = strings.TrimSpace(cfgPin)
	}

	return func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		actualFP := SSHPublicKeyFingerprintSHA256(key)

		// 1. Explicit pinned host key fingerprint check if configured.
		if pinnedRaw != "" {
			normExpected, ok := normalizeSSHKeyFingerprint(pinnedRaw)
			if !ok || subtle.ConstantTimeCompare([]byte(normExpected), []byte(actualFP)) != 1 {
				rpcErr := protocol.NewRPCError(
					protocol.CodeFingerprintInvalid,
					protocol.ErrCertFingerprintMismatch,
					"SSH host key fingerprint mismatch",
					map[string]any{
						"host":     displayHost,
						"expected": pinnedRaw,
						"actual":   actualFP,
					},
				)
				*outErr = rpcErr
				return rpcErr
			}
			return nil
		}

		// 2. Strict known_hosts verification (never InsecureIgnoreHostKey).
		khPath := strings.TrimSpace(d.opts.KnownHostsPath)
		if khPath == "" {
			if home, err := os.UserHomeDir(); err == nil {
				khPath = filepath.Join(home, ".ssh", "known_hosts")
			}
		}
		if khPath == "" {
			rpcErr := protocol.NewRPCError(
				protocol.CodeFingerprintInvalid,
				protocol.ErrCertFingerprintMismatch,
				"no known_hosts file or pinned SSH fingerprint configured",
				map[string]any{
					"host":     displayHost,
					"expected": "",
					"actual":   actualFP,
				},
			)
			*outErr = rpcErr
			return rpcErr
		}

		cb, err := knownhosts.New(filepath.Clean(khPath))
		if err != nil {
			rpcErr := protocol.NewRPCError(
				protocol.CodeFingerprintInvalid,
				protocol.ErrCertFingerprintMismatch,
				fmt.Sprintf("load known_hosts %q: %v", khPath, err),
				map[string]any{
					"host":     displayHost,
					"expected": "",
					"actual":   actualFP,
				},
			)
			*outErr = rpcErr
			return rpcErr
		}

		if verifyErr := cb(hostname, remote, key); verifyErr != nil {
			expectedFP := ""
			var keyErr *knownhosts.KeyError
			if errors.As(verifyErr, &keyErr) && len(keyErr.Want) > 0 && keyErr.Want[0].Key != nil {
				expectedFP = SSHPublicKeyFingerprintSHA256(keyErr.Want[0].Key)
			}
			rpcErr := protocol.NewRPCError(
				protocol.CodeFingerprintInvalid,
				protocol.ErrCertFingerprintMismatch,
				"SSH host key rejected by known_hosts",
				map[string]any{
					"host":     displayHost,
					"expected": expectedFP,
					"actual":   actualFP,
				},
			)
			*outErr = rpcErr
			return rpcErr
		}
		return nil
	}
}

func normalizeSSHKeyFingerprint(fp string) (string, bool) {
	trimmed := strings.TrimSpace(fp)
	if len(trimmed) == len("sha256:")+64 && strings.EqualFold(trimmed[:7], "sha256:") {
		rawHex := strings.ToLower(trimmed[7:])
		if _, err := hex.DecodeString(rawHex); err == nil {
			return "sha256:" + rawHex, true
		}
	}
	if strings.HasPrefix(trimmed, "SHA256:") {
		b64 := strings.TrimRight(trimmed[7:], "=")
		if decoded, err := base64.RawStdEncoding.DecodeString(b64); err == nil && len(decoded) == sha256.Size {
			return "sha256:" + hex.EncodeToString(decoded), true
		}
	}
	return "", false
}

type sshKeepAliveSender interface {
	SendRequest(name string, wantReply bool, payload []byte) (bool, []byte, error)
	Close() error
}

type closeNowConn interface {
	CloseNow() error
}

func keepAliveLoop(ctx context.Context, sshClient sshKeepAliveSender, wsConn closeNowConn, interval time.Duration, maxMiss int) {
	if sshClient == nil {
		return
	}
	if interval <= 0 {
		interval = defaultKeepAliveInterval
	}
	if maxMiss <= 0 {
		maxMiss = defaultKeepAliveMaxMiss
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	var inFlight chan error
	missed := 0

	closeAll := func() {
		if wsConn != nil {
			_ = wsConn.CloseNow()
		}
		_ = sshClient.Close()
	}

	for {
		if ctx.Err() != nil {
			return
		}
		select {
		case <-ctx.Done():
			return

		case err := <-inFlight:
			inFlight = nil
			if err == nil {
				missed = 0
				continue
			}
			missed++
			if missed >= maxMiss {
				closeAll()
				return
			}

		case <-ticker.C:
			if ctx.Err() != nil {
				return
			}
			if inFlight != nil {
				missed++
				if missed >= maxMiss {
					closeAll()
					return
				}
				continue
			}

			ch := make(chan error, 1)
			inFlight = ch
			go func() {
				_, _, reqErr := sshClient.SendRequest("keepalive@openssh.com", true, nil)
				ch <- reqErr
			}()
		}
	}
}
