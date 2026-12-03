package transport_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"

	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

type directTCPIPReq struct {
	DestAddr string
	DestPort uint32
	OrigAddr string
	OrigPort uint32
}

func startInProcessSSHServer(t *testing.T, authorizedPub ssh.PublicKey, hostSigner ssh.Signer, keepAliveCount *atomic.Int32) string {
	t.Helper()

	cfg := &ssh.ServerConfig{
		PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if bytes.Equal(key.Marshal(), authorizedPub.Marshal()) {
				return &ssh.Permissions{}, nil
			}
			return nil, errors.New("unauthorized client key")
		},
	}
	cfg.AddHostKey(hostSigner)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen test ssh server: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	go func() {
		for {
			tcpConn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			go handleSSHConn(tcpConn, cfg, keepAliveCount)
		}
	}()

	return ln.Addr().String()
}

func handleSSHConn(tcpConn net.Conn, cfg *ssh.ServerConfig, keepAliveCount *atomic.Int32) {
	sConn, chans, reqs, err := ssh.NewServerConn(tcpConn, cfg)
	if err != nil {
		_ = tcpConn.Close()
		return
	}
	defer func() { _ = sConn.Close() }()

	go func() {
		for req := range reqs {
			if req.Type == "keepalive@openssh.com" && keepAliveCount != nil {
				keepAliveCount.Add(1)
			}
			if req.WantReply {
				_ = req.Reply(true, nil)
			}
		}
	}()

	for newChan := range chans {
		if newChan.ChannelType() != "direct-tcpip" {
			_ = newChan.Reject(ssh.UnknownChannelType, "only direct-tcpip supported")
			continue
		}
		var payload directTCPIPReq
		if err := ssh.Unmarshal(newChan.ExtraData(), &payload); err != nil {
			_ = newChan.Reject(ssh.ConnectionFailed, err.Error())
			continue
		}
		targetAddr := net.JoinHostPort(payload.DestAddr, fmt.Sprintf("%d", payload.DestPort))
		dstConn, err := net.DialTimeout("tcp", targetAddr, 3*time.Second)
		if err != nil {
			_ = newChan.Reject(ssh.ConnectionFailed, err.Error())
			continue
		}
		ch, chanReqs, err := newChan.Accept()
		if err != nil {
			_ = dstConn.Close()
			continue
		}
		go ssh.DiscardRequests(chanReqs)
		go func() {
			defer func() {
				_ = ch.Close()
				_ = dstConn.Close()
			}()
			done := make(chan struct{}, 2)
			go func() {
				_, _ = io.Copy(dstConn, ch)
				done <- struct{}{}
			}()
			go func() {
				_, _ = io.Copy(ch, dstConn)
				done <- struct{}{}
			}()
			<-done
		}()
	}
}

func generateTestSSHKey(t *testing.T) ([]byte, ssh.Signer) {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate ed25519 ssh key: %v", err)
	}
	pemBlock, err := ssh.MarshalPrivateKey(priv, "")
	if err != nil {
		t.Fatalf("marshal ssh private key: %v", err)
	}
	pemBytes := pem.EncodeToMemory(pemBlock)
	signer, err := ssh.ParsePrivateKey(pemBytes)
	if err != nil {
		t.Fatalf("parse ssh signer: %v", err)
	}
	return pemBytes, signer
}

func TestSSHDialerTunnelKeepAliveAndKnownHostsMismatch(t *testing.T) {
	clientPEM, clientSigner := generateTestSSHKey(t)
	_, realHostSigner := generateTestSSHKey(t)
	_, wrongHostSigner := generateTestSSHKey(t)

	var keepAlives atomic.Int32
	sshAddr := startInProcessSSHServer(t, clientSigner.PublicKey(), realHostSigner, &keepAlives)

	daemonToken, _ := transport.GenerateBearerToken()
	wsSrv := httptest.NewServer(transport.NewWSServerHandler(
		protocol.TransportLocal,
		transport.StaticBearerAuth(daemonToken),
		func(ctx context.Context, s transport.Stream) {
			msg, err := s.ReadFrame(ctx)
			if err != nil {
				return
			}
			_ = s.WriteFrame(ctx, append([]byte("ssh-ack:"), msg...))
		},
	))
	defer wsSrv.Close()

	remoteWS := "ws" + strings.TrimPrefix(wsSrv.URL, "http") + "/ws"
	sshEndpoint := fmt.Sprintf("ssh://skein@%s?remote_ws=%s", sshAddr, url.QueryEscape(remoteWS))

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 1. Write WRONG host key into known_hosts -> must fail with ErrCertFingerprintMismatch and exact Args.
	badKHPath := filepath.Join(t.TempDir(), "known_hosts_bad")
	badLine := knownhosts.Line([]string{sshAddr}, wrongHostSigner.PublicKey()) + "\n"
	if err := os.WriteFile(badKHPath, []byte(badLine), 0o600); err != nil {
		t.Fatalf("write bad known_hosts: %v", err)
	}

	badDialer := transport.NewSSHDialer(transport.SSHOptions{
		PrivateKeyPEM:  clientPEM,
		KnownHostsPath: badKHPath,
	})
	_, err := badDialer.Dial(ctx, transport.EndpointConfig{
		HostID:      "devbox",
		PrimaryMode: protocol.TransportSSH,
		Address:     sshEndpoint,
		Token:       daemonToken,
	})
	var rpcErr *protocol.RPCError
	if !errors.As(err, &rpcErr) {
		t.Fatalf("expected *protocol.RPCError on known_hosts mismatch, got %T: %v", err, err)
	}
	if rpcErr.ErrorCode != protocol.ErrCertFingerprintMismatch {
		t.Fatalf("ErrorCode = %q, want %q", rpcErr.ErrorCode, protocol.ErrCertFingerprintMismatch)
	}
	wantExpectedFP := transport.SSHPublicKeyFingerprintSHA256(wrongHostSigner.PublicKey())
	wantActualFP := transport.SSHPublicKeyFingerprintSHA256(realHostSigner.PublicKey())
	if rpcErr.Args["host"] != sshAddr || rpcErr.Args["expected"] != wantExpectedFP || rpcErr.Args["actual"] != wantActualFP {
		t.Fatalf("unexpected mismatch RPCError.Args: got %+v, want host=%q expected=%q actual=%q",
			rpcErr.Args, sshAddr, wantExpectedFP, wantActualFP)
	}

	// 2. Empty known_hosts (unknown host) -> must ALSO reject with ErrCertFingerprintMismatch (never InsecureIgnoreHostKey).
	emptyKHPath := filepath.Join(t.TempDir(), "known_hosts_empty")
	_ = os.WriteFile(emptyKHPath, []byte(""), 0o600)
	unknownDialer := transport.NewSSHDialer(transport.SSHOptions{
		PrivateKeyPEM:  clientPEM,
		KnownHostsPath: emptyKHPath,
	})
	_, err = unknownDialer.Dial(ctx, transport.EndpointConfig{
		HostID:      "devbox",
		PrimaryMode: protocol.TransportSSH,
		Address:     sshEndpoint,
		Token:       daemonToken,
	})
	if !errors.As(err, &rpcErr) || rpcErr.ErrorCode != protocol.ErrCertFingerprintMismatch || rpcErr.Args["actual"] != wantActualFP {
		t.Fatalf("expected ErrCertFingerprintMismatch for unknown host, got %v (args=%+v)", err, rpcErr.Args)
	}

	// 3. Matching known_hosts -> succeeds, tunnels WS frame, and sends SSH keepalives.
	goodKHPath := filepath.Join(t.TempDir(), "known_hosts_good")
	goodLine := knownhosts.Line([]string{sshAddr}, realHostSigner.PublicKey()) + "\n"
	if err := os.WriteFile(goodKHPath, []byte(goodLine), 0o600); err != nil {
		t.Fatalf("write good known_hosts: %v", err)
	}

	goodDialer := transport.NewSSHDialer(transport.SSHOptions{
		PrivateKeyPEM:     clientPEM,
		KnownHostsPath:    goodKHPath,
		KeepAliveInterval: 40 * time.Millisecond,
		KeepAliveMaxMiss:  3,
	})
	stream, err := goodDialer.Dial(ctx, transport.EndpointConfig{
		HostID:      "devbox",
		PrimaryMode: protocol.TransportSSH,
		Address:     sshEndpoint,
		Token:       daemonToken,
	})
	if err != nil {
		t.Fatalf("SSHDialer.Dial valid: %v", err)
	}
	defer func() { _ = stream.Close() }()

	if stream.Mode() != protocol.TransportSSH {
		t.Fatalf("Mode() = %q, want %q", stream.Mode(), protocol.TransportSSH)
	}

	if err := stream.WriteFrame(ctx, []byte("ping-over-ssh")); err != nil {
		t.Fatalf("WriteFrame over SSH: %v", err)
	}
	reply, err := stream.ReadFrame(ctx)
	if err != nil {
		t.Fatalf("ReadFrame over SSH: %v", err)
	}
	if string(reply) != "ssh-ack:ping-over-ssh" {
		t.Fatalf("unexpected SSH tunnel reply %q", string(reply))
	}

	// Wait briefly to verify keepAliveLoop fires at least one keepalive@openssh.com request.
	deadline := time.Now().Add(500 * time.Millisecond)
	for keepAlives.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(15 * time.Millisecond)
	}
	if keepAlives.Load() == 0 {
		t.Fatal("expected keepAliveLoop to emit keepalive@openssh.com probes")
	}
}

func TestSSHDialerAuthWithSSHAgentOnly(t *testing.T) {
	clientPEM, clientSigner := generateTestSSHKey(t)
	_, hostSigner := generateTestSSHKey(t)

	rawPriv, err := ssh.ParseRawPrivateKey(clientPEM)
	if err != nil {
		t.Fatalf("ParseRawPrivateKey: %v", err)
	}
	keyring := agent.NewKeyring()
	if err := keyring.Add(agent.AddedKey{PrivateKey: rawPriv}); err != nil {
		t.Fatalf("keyring.Add: %v", err)
	}

	// Keep socket path well below Windows 108-byte AF_UNIX sun_path limit.
	sockDir, err := os.MkdirTemp("", "skag")
	if err != nil {
		t.Fatalf("os.MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
	sockPath := filepath.Join(sockDir, "a.sock")
	if len(sockPath) >= 104 {
		t.Fatalf("unix socket path %q too long (%d bytes) for AF_UNIX", sockPath, len(sockPath))
	}

	agentLn, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatalf("listen unix ssh-agent socket %q: %v", sockPath, err)
	}
	t.Cleanup(func() { _ = agentLn.Close() })

	var agentWG sync.WaitGroup
	var agentConnCount atomic.Int32
	go func() {
		for {
			conn, aErr := agentLn.Accept()
			if aErr != nil {
				return
			}
			agentConnCount.Add(1)
			agentWG.Add(1)
			go func(c net.Conn) {
				defer agentWG.Done()
				defer func() { _ = c.Close() }()
				_ = agent.ServeAgent(keyring, c)
			}(conn)
		}
	}()

	t.Setenv("SSH_AUTH_SOCK", sockPath)

	sshAddr := startInProcessSSHServer(t, clientSigner.PublicKey(), hostSigner, nil)

	daemonToken, _ := transport.GenerateBearerToken()
	wsSrv := httptest.NewServer(transport.NewWSServerHandler(
		protocol.TransportLocal,
		transport.StaticBearerAuth(daemonToken),
		func(ctx context.Context, s transport.Stream) {
			msg, rErr := s.ReadFrame(ctx)
			if rErr != nil {
				return
			}
			_ = s.WriteFrame(ctx, append([]byte("agent-ack:"), msg...))
		},
	))
	defer wsSrv.Close()

	remoteWS := "ws" + strings.TrimPrefix(wsSrv.URL, "http") + "/ws"
	sshEndpoint := fmt.Sprintf("ssh://skein@%s?remote_ws=%s", sshAddr, url.QueryEscape(remoteWS))

	// Configure SSHDialer with NO PrivateKeyPEM and NO PrivateKeyPath — relies exclusively on SSH_AUTH_SOCK.
	dialer := transport.NewSSHDialer(transport.SSHOptions{
		PinnedHostFingerprint: transport.SSHPublicKeyFingerprintSHA256(hostSigner.PublicKey()),
		KeepAliveInterval:     5 * time.Second,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	stream, err := dialer.Dial(ctx, transport.EndpointConfig{
		HostID:      "agent-devbox",
		PrimaryMode: protocol.TransportSSH,
		Address:     sshEndpoint,
		Token:       daemonToken,
	})
	if err != nil {
		t.Fatalf("SSHDialer.Dial via SSH_AUTH_SOCK only failed: %v", err)
	}
	defer func() { _ = stream.Close() }()

	if agentConnCount.Load() == 0 {
		t.Fatal("expected SSHDialer to connect to SSH_AUTH_SOCK agent")
	}

	// Verify the agent socket connection was cleanly closed after handshake completed.
	agentClosed := make(chan struct{})
	go func() {
		agentWG.Wait()
		close(agentClosed)
	}()
	select {
	case <-agentClosed:
	case <-time.After(2 * time.Second):
		t.Fatal("expected SSH agent socket connection to close after ssh.NewClientConn handshake")
	}

	if err := stream.WriteFrame(ctx, []byte("hello-agent")); err != nil {
		t.Fatalf("WriteFrame: %v", err)
	}
	reply, err := stream.ReadFrame(ctx)
	if err != nil {
		t.Fatalf("ReadFrame: %v", err)
	}
	if string(reply) != "agent-ack:hello-agent" {
		t.Fatalf("unexpected SSH agent tunnel reply %q", string(reply))
	}
}
