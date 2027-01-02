package client

import (
	"context"
	"crypto/subtle"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

// PTYExitNotification represents the payload pushed by NotifyPTYExit ("pty.exit").
type PTYExitNotification struct {
	PTYID    string `json:"pty_id"`
	ExitCode int    `json:"exit_code"`
}

type ptyRPCDataFrame struct {
	PTYID string `json:"pty_id"`
	Data  string `json:"data"`
}

// ptyRPCOverflowBudget is the extra byte budget for RPC-notified PTY output after
// chunkCh (128 slots) is full. Past this, the stream is reset instead of dropping
// bytes silently. The dedicated WebSocket reader never uses this budget: it blocks.
const ptyRPCOverflowBudget = 8 << 20

var errPTYOutputOverflow = errors.New("pty output overflow, stream reset")

// PTYConn adapts a skeind remote or local PTY session to io.ReadWriteCloser +
// Resize(cols, rows uint16) error so it plugs directly into MyGo terminal.Options.Conn
// with zero GUI package imports.
type PTYConn struct {
	ptyID            string
	rpcConn          *RPCConn
	wsConn           *websocket.Conn
	cleanupTransport func()
	onClose          func()

	readMu  sync.Mutex
	readBuf []byte
	chunkCh chan []byte

	overflowMu    sync.Mutex
	overflow      [][]byte
	overflowBytes int
	overflowed    bool
	overflowCh    chan struct{}
	overflowOnce  sync.Once

	writeMu sync.Mutex

	exitMu   sync.RWMutex
	exited   bool
	exitCode int

	closed    chan struct{}
	eofCh     chan struct{}
	eofOnce   sync.Once
	closeOnce sync.Once
	closeErr  error
}

func newPTYConn(
	ptyID string,
	rpcConn *RPCConn,
	wsConn *websocket.Conn,
	cleanupTransport func(),
	onClose func(),
) *PTYConn {
	c := &PTYConn{
		ptyID:            ptyID,
		rpcConn:          rpcConn,
		wsConn:           wsConn,
		cleanupTransport: cleanupTransport,
		onClose:          onClose,
		chunkCh:          make(chan []byte, 128),
		overflowCh:       make(chan struct{}),
		closed:           make(chan struct{}),
		eofCh:            make(chan struct{}),
	}
	if wsConn != nil {
		go c.wsReadLoop()
	}
	return c
}

// PTYID returns the server-assigned PTY stream identifier.
func (c *PTYConn) PTYID() string {
	return c.ptyID
}

// ExitStatus returns the process exit code and true once NotifyPTYExit has arrived.
func (c *PTYConn) ExitStatus() (int, bool) {
	c.exitMu.RLock()
	defer c.exitMu.RUnlock()
	return c.exitCode, c.exited
}

// Read implements io.Reader over incoming terminal output bytes.
func (c *PTYConn) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	c.readMu.Lock()
	defer c.readMu.Unlock()

	if len(c.readBuf) > 0 {
		n := copy(p, c.readBuf)
		c.readBuf = c.readBuf[n:]
		return n, nil
	}
	if chunk, ok := c.popChunk(); ok {
		return c.takeChunkLocked(p, chunk), nil
	}

	select {
	case chunk := <-c.chunkCh:
		return c.takeChunkLocked(p, chunk), nil
	case <-c.overflowCh:
		if chunk, ok := c.popChunk(); ok {
			return c.takeChunkLocked(p, chunk), nil
		}
		return 0, errPTYOutputOverflow
	case <-c.eofCh:
		if chunk, ok := c.popChunk(); ok {
			return c.takeChunkLocked(p, chunk), nil
		}
		return 0, io.EOF
	case <-c.closed:
		if chunk, ok := c.popChunk(); ok {
			return c.takeChunkLocked(p, chunk), nil
		}
		return 0, io.EOF
	}
}

func (c *PTYConn) takeChunkLocked(p, chunk []byte) int {
	n := copy(p, chunk)
	if n < len(chunk) {
		c.readBuf = append(c.readBuf[:0], chunk[n:]...)
	}
	return n
}

// Write implements io.Writer, forwarding raw keystrokes/bytes to the remote PTY.
func (c *PTYConn) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	select {
	case <-c.closed:
		return 0, io.ErrClosedPipe
	default:
	}

	c.writeMu.Lock()
	defer c.writeMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if c.wsConn != nil {
		if err := c.wsConn.Write(ctx, websocket.MessageBinary, p); err != nil {
			return 0, err
		}
		return len(p), nil
	}

	if c.rpcConn == nil {
		return 0, io.ErrClosedPipe
	}
	err := c.rpcConn.Notify(ctx, "pty.input", ptyRPCDataFrame{
		PTYID: c.ptyID,
		Data:  base64.StdEncoding.EncodeToString(p),
	})
	if err != nil {
		return 0, err
	}
	return len(p), nil
}

// Resize updates the remote PTY window dimensions via MethodPTYResize.
func (c *PTYConn) Resize(cols, rows uint16) error {
	select {
	case <-c.closed:
		return io.ErrClosedPipe
	default:
	}
	if c.rpcConn == nil {
		return io.ErrClosedPipe
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return c.rpcConn.Call(ctx, protocol.MethodPTYResize, protocol.PTYResizeParams{
		PTYID: c.ptyID,
		Cols:  cols,
		Rows:  rows,
	}, nil)
}

// Close terminates the PTY session and closes underlying streams.
func (c *PTYConn) Close() error {
	c.closeOnce.Do(func() {
		close(c.closed)
		c.markEOF()
		if c.onClose != nil {
			c.onClose()
		}
		var errs []error
		if c.wsConn != nil {
			if err := c.wsConn.Close(websocket.StatusNormalClosure, ""); err != nil {
				_ = c.wsConn.CloseNow()
			}
		}
		if c.cleanupTransport != nil {
			c.cleanupTransport()
		}
		if c.rpcConn != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			if err := c.rpcConn.Call(ctx, protocol.MethodPTYClose, map[string]any{"pty_id": c.ptyID}, nil); err != nil {
				errs = append(errs, err)
			}
			cancel()
		}
		c.closeErr = errors.Join(errs...)
	})
	return c.closeErr
}

func (c *PTYConn) wsReadLoop() {
	ctx, cancel := context.WithCancel(context.Background())
	loopDone := make(chan struct{})
	defer cancel()
	defer close(loopDone)
	defer c.markEOF()
	defer recoverBackgroundPanic("PTYConn.wsReadLoop")
	go func() {
		defer recoverBackgroundPanic("PTYConn.wsReadLoop.cancelWatcher")
		select {
		case <-c.closed:
			cancel()
		case <-loopDone:
		}
	}()

	for {
		_, data, err := c.wsConn.Read(ctx)
		if err != nil {
			c.markEOF()
			return
		}
		c.deliverOutputWs(data)
	}
}

func (c *PTYConn) deliverOutput(data []byte) {
	if c == nil || len(data) == 0 {
		return
	}
	select {
	case <-c.closed:
		return
	default:
	}
	copied := append([]byte(nil), data...)
	c.overflowMu.Lock()
	defer c.overflowMu.Unlock()
	if c.overflowed {
		return
	}
	select {
	case <-c.closed:
		return
	default:
	}
	if len(c.overflow) == 0 {
		select {
		case c.chunkCh <- copied:
			return
		default:
		}
	}
	if c.overflowBytes+len(copied) > ptyRPCOverflowBudget {
		c.markOverflowLocked()
		return
	}
	c.overflow = append(c.overflow, copied)
	c.overflowBytes += len(copied)
}

// deliverOutputWs is the dedicated PTY WebSocket path. It blocks on chunkCh so
// TCP windowing slows the peer instead of dropping terminal bytes.
func (c *PTYConn) deliverOutputWs(data []byte) {
	if c == nil || len(data) == 0 {
		return
	}
	copied := append([]byte(nil), data...)
	select {
	case c.chunkCh <- copied:
	case <-c.closed:
	}
}

func (c *PTYConn) markOverflowLocked() {
	c.overflowed = true
	c.overflowOnce.Do(func() { close(c.overflowCh) })
}

func (c *PTYConn) popChunk() ([]byte, bool) {
	c.overflowMu.Lock()
	defer c.overflowMu.Unlock()
	select {
	case chunk := <-c.chunkCh:
		return chunk, true
	default:
	}
	if len(c.overflow) == 0 {
		return nil, false
	}
	chunk := c.overflow[0]
	c.overflow[0] = nil
	c.overflow = c.overflow[1:]
	c.overflowBytes -= len(chunk)
	if c.overflowBytes < 0 {
		c.overflowBytes = 0
	}
	return chunk, true
}

// ConsumeOverflow reports that the RPC output budget was exhausted and every
// byte still queued has been read. Close is idempotent; callers should reset
// the stream once this is true.
func (c *PTYConn) ConsumeOverflow() bool {
	if c == nil {
		return false
	}
	c.overflowMu.Lock()
	defer c.overflowMu.Unlock()
	return c.overflowed && len(c.overflow) == 0 && len(c.chunkCh) == 0
}

func (c *PTYConn) handleExit(exitCode int) {
	c.exitMu.Lock()
	c.exited = true
	c.exitCode = exitCode
	c.exitMu.Unlock()
	if c.wsConn == nil {
		c.markEOF()
	}
}

func (c *PTYConn) markEOF() {
	c.eofOnce.Do(func() {
		close(c.eofCh)
	})
}

func dialPTYWebSocket(
	ctx context.Context,
	host protocol.HostInfo,
	activeMode protocol.TransportMode,
	token string,
	wsPath string,
) (*websocket.Conn, func(), error) {
	targetURL, err := resolvePTYWSURL(host.Address, activeMode, wsPath)
	if err != nil {
		return nil, nil, err
	}

	hdr := make(http.Header)
	if strings.TrimSpace(token) != "" {
		hdr.Set("Authorization", "Bearer "+strings.TrimSpace(token))
	}

	if strings.HasPrefix(strings.ToLower(targetURL), "wss://") {
		expectedPin := strings.TrimSpace(host.CertFingerprintSHA256)
		normPin, pinOK := parseSHA256Pin(expectedPin)
		var pinErr *protocol.RPCError

		tlsCfg := &tls.Config{
			MinVersion:         tls.VersionTLS13,
			InsecureSkipVerify: true,
			VerifyConnection: func(cs tls.ConnectionState) error {
				actualFP := ""
				if len(cs.PeerCertificates) > 0 {
					actualFP = transport.CertFingerprintSHA256(cs.PeerCertificates[0].Raw)
				}
				if !pinOK || actualFP == "" || subtle.ConstantTimeCompare([]byte(normPin), []byte(actualFP)) != 1 {
					pinErr = protocol.NewRPCError(
						protocol.CodeFingerprintInvalid,
						protocol.ErrCertFingerprintMismatch,
						"PTY WSS TLS 1.3 leaf certificate fingerprint mismatch",
						map[string]any{
							"host":     host.Address,
							"expected": expectedPin,
							"actual":   actualFP,
						},
					)
					return pinErr
				}
				return nil
			},
		}
		tr := &http.Transport{
			TLSClientConfig:     tlsCfg,
			DisableKeepAlives:   true,
			TLSHandshakeTimeout: 10 * time.Second,
		}
		httpClient := &http.Client{
			Transport: tr,
		}
		conn, _, dialErr := websocket.Dial(ctx, targetURL, &websocket.DialOptions{
			HTTPClient: httpClient,
			HTTPHeader: hdr,
		})
		if dialErr != nil {
			tr.CloseIdleConnections()
			if pinErr != nil {
				return nil, nil, pinErr
			}
			return nil, nil, fmt.Errorf("client: dial pty wss %s: %w", targetURL, dialErr)
		}
		conn.SetReadLimit(16 << 20)
		return conn, tr.CloseIdleConnections, nil
	}

	conn, _, err := websocket.Dial(ctx, targetURL, &websocket.DialOptions{
		HTTPHeader: hdr,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("client: dial pty ws %s: %w", targetURL, err)
	}
	conn.SetReadLimit(16 << 20)
	return conn, nil, nil
}

func resolvePTYWSURL(baseAddr string, activeMode protocol.TransportMode, wsPath string) (string, error) {
	trimmedPath := strings.TrimSpace(wsPath)
	if strings.HasPrefix(trimmedPath, "ws://") || strings.HasPrefix(trimmedPath, "wss://") {
		return trimmedPath, nil
	}

	rawBase := strings.TrimSpace(baseAddr)
	if rawBase == "" {
		return "", errors.New("client: empty host address for PTY WebSocket")
	}
	if !strings.Contains(rawBase, "://") {
		if activeMode == protocol.TransportWSS {
			rawBase = "wss://" + rawBase
		} else {
			rawBase = "ws://" + rawBase
		}
	}
	baseURL, err := url.Parse(rawBase)
	if err != nil || baseURL.Host == "" {
		return "", fmt.Errorf("client: invalid base host URL %q for PTY WebSocket", baseAddr)
	}
	switch strings.ToLower(baseURL.Scheme) {
	case "http", "ws":
		baseURL.Scheme = "ws"
	case "https", "wss":
		baseURL.Scheme = "wss"
	default:
		return "", fmt.Errorf("client: unsupported PTY WebSocket scheme %q", baseURL.Scheme)
	}

	rel, err := url.Parse(trimmedPath)
	if err != nil {
		return "", fmt.Errorf("client: invalid PTY ws_path %q: %w", wsPath, err)
	}
	resolved := baseURL.ResolveReference(rel)
	return resolved.String(), nil
}

func parseSHA256Pin(pin string) (string, bool) {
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

func decodePTYRPCOutput(raw json.RawMessage) (string, []byte, bool) {
	var f ptyRPCDataFrame
	if err := json.Unmarshal(raw, &f); err != nil || f.PTYID == "" {
		return "", nil, false
	}
	if decoded, err := base64.StdEncoding.DecodeString(f.Data); err == nil {
		return f.PTYID, decoded, true
	}
	return f.PTYID, []byte(f.Data), true
}
