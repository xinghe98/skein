package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	defaultRPCWriteTimeout = 5 * time.Second
	maxNotifyBufLen        = 8192
)

type inboundRPCFrame struct {
	JSONRPC string             `json:"jsonrpc"`
	ID      protocol.ID        `json:"id"`
	Method  string             `json:"method"`
	Params  json.RawMessage    `json:"params"`
	Result  json.RawMessage    `json:"result"`
	Error   *protocol.RPCError `json:"error"`
}

type queuedNotification struct {
	method string
	params json.RawMessage
	fence  chan struct{}
}

// RPCConn multiplexes concurrent JSON-RPC 2.0 requests, responses, and server-pushed
// notifications (`events.push`, `pty.exit`, `daemon.heartbeat`) over a transport.Stream.
type RPCConn struct {
	stream transport.Stream

	connCtx    context.Context
	connCancel context.CancelFunc

	writeSem chan struct{}
	nextID   atomic.Int64

	mu       sync.Mutex
	pending  map[string]chan *protocol.Response
	closed   chan struct{}
	closeErr error

	userClosed   atomic.Bool
	closeOnce    sync.Once
	onNotify     func(method string, params json.RawMessage)
	onDisconnect func(err error)

	notifyMu      sync.Mutex
	notifyCond    *sync.Cond
	notifyBuf     []queuedNotification
	notifyHead    int
	notifyStop    bool
	notifyDone    chan struct{}
	droppedEvents atomic.Bool
}

// NewRPCConn wraps stream and starts background reader and FIFO notification workers.
func NewRPCConn(
	stream transport.Stream,
	onNotify func(method string, params json.RawMessage),
	onDisconnect func(err error),
) *RPCConn {
	connCtx, connCancel := context.WithCancel(context.Background())
	c := &RPCConn{
		stream:       stream,
		connCtx:      connCtx,
		connCancel:   connCancel,
		writeSem:     make(chan struct{}, 1),
		pending:      make(map[string]chan *protocol.Response),
		closed:       make(chan struct{}),
		onNotify:     onNotify,
		onDisconnect: onDisconnect,
		notifyDone:   make(chan struct{}),
	}
	c.notifyCond = sync.NewCond(&c.notifyMu)

	go c.notifyWorker()
	go c.readLoop()
	return c
}

// Mode returns the underlying transport.Stream mode.
func (c *RPCConn) Mode() protocol.TransportMode {
	return c.stream.Mode()
}

// Call sends a JSON-RPC 2.0 request and awaits the correlated response.
// Server-returned JSON-RPC errors are returned as *protocol.RPCError.
// Caller context cancellation after a frame write begins never poisons the shared stream.
func (c *RPCConn) Call(ctx context.Context, method string, params any, result any) error {
	return c.call(ctx, method, params, result, false)
}

// ProbeCall sends a liveness probe JSON-RPC 2.0 request whose underlying stream write
// is also bounded by ctx's deadline/cancellation. Use only for connection liveness probes
// (such as daemon.ping in ResumeConnections) where a stalled write proves the socket is dead.
func (c *RPCConn) ProbeCall(ctx context.Context, method string, params any, result any) error {
	return c.call(ctx, method, params, result, true)
}

func (c *RPCConn) call(ctx context.Context, method string, params any, result any, bindWriteCtx bool) error {
	id := protocol.StringID(fmt.Sprintf("req-%d", c.nextID.Add(1)))
	req, err := protocol.NewRequest(id, method, params)
	if err != nil {
		return fmt.Errorf("client: marshal request %s: %w", method, err)
	}
	frame, err := json.Marshal(req)
	if err != nil {
		return fmt.Errorf("client: encode request %s: %w", method, err)
	}

	key := id.String()
	respCh := make(chan *protocol.Response, 1)

	c.mu.Lock()
	select {
	case <-c.closed:
		closeErr := c.closeErr
		c.mu.Unlock()
		if closeErr != nil {
			return closeErr
		}
		return io.ErrClosedPipe
	default:
	}
	c.pending[key] = respCh
	c.mu.Unlock()

	if err := c.writeFrame(ctx, frame, bindWriteCtx); err != nil {
		c.mu.Lock()
		delete(c.pending, key)
		c.mu.Unlock()
		return err
	}

	select {
	case resp := <-respCh:
		if resp == nil {
			return c.connectionClosedError()
		}
		if resp.Error != nil {
			return resp.Error
		}
		if result != nil && len(resp.Result) > 0 {
			trimmed := bytes.TrimSpace(resp.Result)
			if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
				if err := json.Unmarshal(trimmed, result); err != nil {
					return fmt.Errorf("client: decode %s response: %w", method, err)
				}
			}
		}
		return nil

	case <-c.closed:
		return c.connectionClosedError()

	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, key)
		c.mu.Unlock()
		return ctx.Err()
	}
}

// Notify sends a one-way JSON-RPC 2.0 notification without awaiting a response.
func (c *RPCConn) Notify(ctx context.Context, method string, params any) error {
	n, err := protocol.NewNotification(method, params)
	if err != nil {
		return fmt.Errorf("client: marshal notification %s: %w", method, err)
	}
	frame, err := json.Marshal(n)
	if err != nil {
		return fmt.Errorf("client: encode notification %s: %w", method, err)
	}
	return c.writeFrame(ctx, frame, false)
}

// Close shuts down the underlying stream gracefully and unblocks any in-flight RPC calls.
func (c *RPCConn) Close() error {
	c.userClosed.Store(true)
	c.shutdown(io.ErrClosedPipe, false)
	return c.stream.Close()
}

// CloseNow immediately aborts the underlying stream without waiting for a graceful
// WebSocket close handshake, marking the close as user-initiated so onDisconnect does not fire.
func (c *RPCConn) CloseNow() error {
	if c == nil {
		return nil
	}
	c.userClosed.Store(true)
	c.shutdown(io.ErrClosedPipe, true)
	return transport.CloseStreamNow(c.stream)
}

// ForceDisconnect immediately tears down the underlying stream without marking the close as
// user-initiated, so readLoop exits promptly and fires onDisconnect to trigger auto-reconnect.
func (c *RPCConn) ForceDisconnect(reason error) {
	if c == nil {
		return
	}
	if reason == nil {
		reason = io.ErrClosedPipe
	}
	c.shutdown(reason, true)
}

func (c *RPCConn) writeFrame(ctx context.Context, frame []byte, bindWriteCtx bool) error {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	if c.connCtx.Err() != nil {
		return c.connectionClosedError()
	}

	// Acquire single-writer slot while respecting both caller ctx and connCtx
	// so fast liveness probes (e.g. 2s daemon.ping) never stall behind a dead write.
	if ctx != nil {
		select {
		case c.writeSem <- struct{}{}:
		case <-c.connCtx.Done():
			return c.connectionClosedError()
		case <-ctx.Done():
			return ctx.Err()
		}
	} else {
		select {
		case c.writeSem <- struct{}{}:
		case <-c.connCtx.Done():
			return c.connectionClosedError()
		}
	}
	defer func() { <-c.writeSem }()

	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	if err := c.connCtx.Err(); err != nil {
		return c.connectionClosedError()
	}

	writeTimeout := defaultRPCWriteTimeout
	if bindWriteCtx && ctx != nil {
		if deadline, ok := ctx.Deadline(); ok {
			if rem := time.Until(deadline); rem < writeTimeout {
				writeTimeout = rem
			}
		}
		if writeTimeout <= 0 {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return context.DeadlineExceeded
		}
	}

	writeCtx, cancel := context.WithTimeout(c.connCtx, writeTimeout)
	var stopCallerCancel func() bool
	if bindWriteCtx && ctx != nil && ctx != c.connCtx {
		stopCallerCancel = context.AfterFunc(ctx, cancel)
	}
	err := c.stream.WriteFrame(writeCtx, frame)
	if stopCallerCancel != nil {
		stopCallerCancel()
	}
	cancel()
	if err != nil {
		c.shutdown(err, true)
		return err
	}
	return nil
}

func (c *RPCConn) connectionClosedError() error {
	c.mu.Lock()
	err := c.closeErr
	c.mu.Unlock()
	if err != nil {
		return err
	}
	return io.ErrClosedPipe
}

func (c *RPCConn) shutdown(reason error, fastClose bool) {
	if fastClose {
		// Interrupt any in-flight graceful Close() or stalled socket immediately.
		_ = transport.CloseStreamNow(c.stream)
	}
	c.closeOnce.Do(func() {
		c.mu.Lock()
		if reason != nil {
			c.closeErr = reason
		} else {
			c.closeErr = io.EOF
		}
		close(c.closed)
		for k, ch := range c.pending {
			close(ch)
			delete(c.pending, k)
		}
		c.mu.Unlock()

		if c.connCancel != nil {
			c.connCancel()
		}

		c.notifyMu.Lock()
		c.notifyStop = true
		c.notifyCond.Broadcast()
		c.notifyMu.Unlock()

		if fastClose {
			_ = transport.CloseStreamNow(c.stream)
		} else {
			_ = c.stream.Close()
		}
	})
}

func (c *RPCConn) readLoop() {
	readCtx := c.connCtx

	var terminalErr error
	defer func() {
		if r := recover(); r != nil {
			panicErr := fmt.Errorf("client: panic in rpc readLoop: %v", r)
			_, _ = fmt.Fprintf(os.Stderr, "%v\n%s\n", panicErr, debug.Stack())
			c.shutdown(panicErr, true)
			<-c.notifyDone
			if !c.userClosed.Load() && c.onDisconnect != nil {
				c.dispatchDisconnect(c.connectionClosedError())
			}
		}
	}()
	for {
		raw, err := c.stream.ReadFrame(readCtx)
		if err != nil {
			terminalErr = err
			break
		}

		var env inboundRPCFrame
		if err := json.Unmarshal(raw, &env); err != nil {
			continue
		}

		if env.Method == "" && !env.ID.IsZero() {
			key := env.ID.String()
			c.mu.Lock()
			ch, ok := c.pending[key]
			if ok {
				delete(c.pending, key)
			}
			c.mu.Unlock()
			if ok {
				ch <- &protocol.Response{
					JSONRPC: env.JSONRPC,
					ID:      env.ID,
					Result:  env.Result,
					Error:   env.Error,
				}
			}
			continue
		}

		if env.Method != "" {
			if !env.ID.IsZero() {
				// Reply cleanly if server ever issues a reverse JSON-RPC request.
				errResp := protocol.NewErrorResponse(env.ID, protocol.NewRPCError(
					protocol.CodeMethodNotFound,
					protocol.ErrMethodNotFound,
					fmt.Sprintf("unsupported client method %q", env.Method),
					nil,
				))
				if respBytes, mErr := json.Marshal(errResp); mErr == nil {
					_ = c.writeFrame(readCtx, respBytes, false)
				}
				continue
			}
			c.enqueueNotification(env.Method, bytes.Clone(env.Params))
		}
	}

	c.shutdown(terminalErr, true)
	// Wait for queued notifications received prior to disconnect to drain in order.
	<-c.notifyDone

	if !c.userClosed.Load() && c.onDisconnect != nil {
		c.dispatchDisconnect(c.connectionClosedError())
	}
}

func (c *RPCConn) dispatchDisconnect(err error) {
	defer func() {
		if r := recover(); r != nil {
			_, _ = fmt.Fprintf(os.Stderr, "client: panic in rpc onDisconnect: %v\n%s\n", r, debug.Stack())
		}
	}()
	c.onDisconnect(err)
}

func (c *RPCConn) enqueueNotification(method string, params json.RawMessage) {
	if c.onNotify == nil {
		return
	}
	c.notifyMu.Lock()
	if !c.notifyStop {
		c.dropOldestNotifyLocked()
		c.notifyBuf = append(c.notifyBuf, queuedNotification{
			method: method,
			params: params,
		})
		c.compactNotifyLocked()
		c.notifyCond.Signal()
	}
	c.notifyMu.Unlock()
}

func (c *RPCConn) notifyPendingLocked() int {
	if c.notifyHead >= len(c.notifyBuf) {
		return 0
	}
	return len(c.notifyBuf) - c.notifyHead
}

// dropOldestNotifyLocked discards one non-fence notification when the logical
// queue is at maxNotifyBufLen. The common case (no fence at the head) advances
// notifyHead in O(1). A leading fence falls back to a single shift so
// SyncNotifications fences are never evicted.
func (c *RPCConn) dropOldestNotifyLocked() {
	if c.notifyPendingLocked() < maxNotifyBufLen {
		return
	}
	if c.notifyHead < len(c.notifyBuf) && c.notifyBuf[c.notifyHead].fence == nil {
		if c.notifyBuf[c.notifyHead].method == protocol.NotifyEvent {
			c.droppedEvents.Store(true)
		}
		c.notifyBuf[c.notifyHead] = queuedNotification{}
		c.notifyHead++
		return
	}
	dropIdx := -1
	for i := c.notifyHead; i < len(c.notifyBuf); i++ {
		if c.notifyBuf[i].fence == nil {
			dropIdx = i
			break
		}
	}
	if dropIdx < 0 {
		return
	}
	if c.notifyBuf[dropIdx].method == protocol.NotifyEvent {
		c.droppedEvents.Store(true)
	}
	copy(c.notifyBuf[dropIdx:], c.notifyBuf[dropIdx+1:])
	c.notifyBuf[len(c.notifyBuf)-1] = queuedNotification{}
	c.notifyBuf = c.notifyBuf[:len(c.notifyBuf)-1]
}

func (c *RPCConn) compactNotifyLocked() {
	if c.notifyHead <= 0 {
		return
	}
	if c.notifyHead >= len(c.notifyBuf) {
		c.notifyBuf = c.notifyBuf[:0]
		c.notifyHead = 0
		return
	}
	if c.notifyHead > 1024 && c.notifyHead*2 >= len(c.notifyBuf) {
		n := copy(c.notifyBuf, c.notifyBuf[c.notifyHead:])
		for i := n; i < len(c.notifyBuf); i++ {
			c.notifyBuf[i] = queuedNotification{}
		}
		c.notifyBuf = c.notifyBuf[:n]
		c.notifyHead = 0
	}
}

// ConsumeDroppedEvents reports whether a non-fence events.push notification was
// discarded because the notify queue was full, and clears the flag.
func (c *RPCConn) ConsumeDroppedEvents() bool {
	if c == nil {
		return false
	}
	return c.droppedEvents.Swap(false)
}

// SyncNotifications waits until all notifications queued before this call have
// been dispatched by the FIFO notification worker.
func (c *RPCConn) SyncNotifications(ctx context.Context) error {
	if c == nil || c.onNotify == nil {
		return nil
	}
	done := make(chan struct{})
	c.notifyMu.Lock()
	if c.notifyStop {
		c.notifyMu.Unlock()
		select {
		case <-c.notifyDone:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	c.notifyBuf = append(c.notifyBuf, queuedNotification{fence: done})
	c.compactNotifyLocked()
	c.notifyCond.Signal()
	c.notifyMu.Unlock()

	select {
	case <-done:
		return nil
	case <-c.notifyDone:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *RPCConn) notifyWorker() {
	defer close(c.notifyDone)
	for {
		c.notifyMu.Lock()
		for c.notifyHead >= len(c.notifyBuf) && !c.notifyStop {
			c.notifyCond.Wait()
		}
		if c.notifyHead >= len(c.notifyBuf) && c.notifyStop {
			c.notifyMu.Unlock()
			return
		}
		batch := c.notifyBuf[c.notifyHead:]
		c.notifyBuf = nil
		c.notifyHead = 0
		c.notifyMu.Unlock()

		for _, item := range batch {
			if item.fence != nil {
				close(item.fence)
				continue
			}
			if c.onNotify != nil {
				c.dispatchNotification(item.method, item.params)
			}
		}
	}
}

func (c *RPCConn) dispatchNotification(method string, params json.RawMessage) {
	defer func() {
		if r := recover(); r != nil {
			_, _ = fmt.Fprintf(os.Stderr, "client: panic in rpc onNotify(%s): %v\n%s\n", method, r, debug.Stack())
		}
	}()
	c.onNotify(method, params)
}

func decodePushedEvents(raw json.RawMessage) ([]protocol.EventEnvelope, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	if trimmed[0] == '[' {
		var list []protocol.EventEnvelope
		if err := json.Unmarshal(trimmed, &list); err != nil {
			return nil, err
		}
		return list, nil
	}

	var probe struct {
		protocol.EventEnvelope
		Event  *protocol.EventEnvelope  `json:"event"`
		Events []protocol.EventEnvelope `json:"events"`
	}
	if err := json.Unmarshal(trimmed, &probe); err != nil {
		return nil, err
	}
	if probe.EventEnvelope.Type != "" {
		return []protocol.EventEnvelope{probe.EventEnvelope}, nil
	}
	if probe.Event != nil && probe.Event.Type != "" {
		return []protocol.EventEnvelope{*probe.Event}, nil
	}
	if len(probe.Events) > 0 {
		return probe.Events, nil
	}
	return nil, errors.New("client: unrecognized events.push payload")
}
