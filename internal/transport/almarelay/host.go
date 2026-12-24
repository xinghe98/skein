package almarelay

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/xinghe98/skein/internal/transport/relaybridge"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	forbiddenHTTPBody       = `{"error":"e2ee websocket tunnel required"}`
	maxStreamRecvQueueBytes = 64 << 20
	controlWriteTimeout     = 5 * time.Second
)

// ListenRaw opens an outbound host-side RawListener on a yetone/alma-relay
// server. Static configuration errors (invalid RelayURL or RouteToken) fail
// synchronously; outbound WebSocket registration and reconnection run in a
// supervised background goroutine.
func (p *Provider) ListenRaw(ctx context.Context, cfg relaybridge.HostConfig) (relaybridge.RawListener, error) {
	agentURL, err := AgentWSURL(cfg.RelayURL, cfg.RouteToken)
	if err != nil {
		return nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	listenerCtx, cancel := context.WithCancel(ctx)
	h := &hostListener{
		agentURL:      agentURL,
		tokenHash:     TokenHashHex(cfg.RouteToken),
		cfg:           cfg,
		opts:          p.opts,
		ctx:           listenerCtx,
		cancel:        cancel,
		done:          make(chan struct{}),
		stateCh:       make(chan struct{}),
		acceptNotify:  make(chan struct{}, 1),
		streams:       make(map[string]*bridgedStream),
		pendingPushes: make(map[string]chan pushReply),
	}

	if cfg.OnConnected != nil {
		h.notifyCh = make(chan relaybridge.ConnectionInfo, 8)
		go h.runConnectedNotifier()
	}

	go h.runLoop()
	return h, nil
}

type pushReply struct {
	results     []relaybridge.PushResult
	unsupported bool
	err         error
}

type agentSession struct {
	conn      *websocket.Conn
	proto     int
	window    int
	writeMu   sync.Mutex
	closeOnce sync.Once
}

func newAgentSession(conn *websocket.Conn, proto, window int) *agentSession {
	return &agentSession{
		conn:   conn,
		proto:  proto,
		window: window,
	}
}

func (s *agentSession) writeText(ctx context.Context, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	return s.conn.Write(ctx, websocket.MessageText, raw)
}

func (s *agentSession) writeBinary(ctx context.Context, raw []byte) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	return s.conn.Write(ctx, websocket.MessageBinary, raw)
}

func (s *agentSession) close(code websocket.StatusCode, reason string) {
	s.closeOnce.Do(func() {
		if err := s.conn.Close(code, truncateReason(reason)); err != nil {
			_ = s.conn.CloseNow()
		}
	})
}

func (s *agentSession) closeNow() {
	s.closeOnce.Do(func() {
		_ = s.conn.CloseNow()
	})
}

type hostListener struct {
	agentURL  string
	tokenHash string
	cfg       relaybridge.HostConfig
	opts      Options

	ctx      context.Context
	cancel   context.CancelFunc
	done     chan struct{}
	notifyCh chan relaybridge.ConnectionInfo
	pushSeq  atomic.Uint64

	mu            sync.Mutex
	closed        bool
	closeErr      error
	active        *agentSession
	stateCh       chan struct{}
	streams       map[string]*bridgedStream
	acceptQueue   []*bridgedStream
	acceptNotify  chan struct{}
	pendingPushes map[string]chan pushReply
}

var (
	_ relaybridge.RawListener = (*hostListener)(nil)
	_ relaybridge.PushSender  = (*hostListener)(nil)
)

func (h *hostListener) runConnectedNotifier() {
	for info := range h.notifyCh {
		h.cfg.OnConnected(info)
	}
}

func (h *hostListener) broadcastStateLocked() {
	close(h.stateCh)
	h.stateCh = make(chan struct{})
}

func (h *hostListener) signalAcceptLocked() {
	select {
	case h.acceptNotify <- struct{}{}:
	default:
	}
}

func (h *hostListener) isClosed() bool {
	h.mu.Lock()
	closed := h.closed
	h.mu.Unlock()
	return closed
}

// AcceptRaw blocks until an incoming E2EE-tunnel client stream arrives, the
// listener is closed (or hits a terminal relay close code), or ctx is cancelled.
func (h *hostListener) AcceptRaw(ctx context.Context) (relaybridge.RawFrameConn, error) {
	for {
		h.mu.Lock()
		if len(h.acceptQueue) > 0 && !h.closed {
			s := h.acceptQueue[0]
			h.acceptQueue[0] = nil
			h.acceptQueue = h.acceptQueue[1:]
			if len(h.acceptQueue) == 0 {
				h.acceptQueue = nil
			}
			h.mu.Unlock()
			return s, nil
		}
		if h.closed {
			err := h.closeErr
			h.mu.Unlock()
			if err == nil {
				return nil, net.ErrClosed
			}
			return nil, err
		}
		notify := h.acceptNotify
		stateCh := h.stateCh
		h.mu.Unlock()

		select {
		case <-notify:
		case <-stateCh:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// Close shuts down the outbound relay supervisor and closes all bridged streams.
func (h *hostListener) Close() error {
	h.shutdown(net.ErrClosed)
	<-h.done
	return nil
}

func (h *hostListener) shutdown(err error) {
	var (
		active  *agentSession
		streams []*bridgedStream
		pushes  []chan pushReply
	)

	h.mu.Lock()
	if !h.closed {
		h.closed = true
		h.closeErr = err
		active = h.active
		h.active = nil
		for id, s := range h.streams {
			streams = append(streams, s)
			delete(h.streams, id)
		}
		h.acceptQueue = nil
		for id, ch := range h.pendingPushes {
			pushes = append(pushes, ch)
			delete(h.pendingPushes, id)
		}
		h.broadcastStateLocked()
		h.signalAcceptLocked()
	}
	h.mu.Unlock()

	h.cancel()
	if active != nil {
		active.close(websocket.StatusNormalClosure, "host listener closed")
	}
	for _, s := range streams {
		s.closeLocal(io.EOF)
	}
	pushErr := err
	if pushErr == nil {
		pushErr = net.ErrClosed
	}
	for _, ch := range pushes {
		ch <- pushReply{err: pushErr}
	}
}

// SendPush dispatches push notifications through the active alma-relay host
// connection. The bool return value reports whether the relay answered
// {"t":"pushed","unsupported":true} (true = push unsupported on this relay;
// false = supported and results populated).
func (h *hostListener) SendPush(ctx context.Context, notifications []relaybridge.PushNotification) (results []relaybridge.PushResult, unsupported bool, err error) {
	if ctx == nil {
		ctx = context.Background()
	}
	pushCtx := ctx
	var cancel context.CancelFunc
	if h.opts.PushTimeout > 0 {
		pushCtx, cancel = context.WithTimeout(ctx, h.opts.PushTimeout)
		defer cancel()
	}

	reqID := fmt.Sprintf("p%d", h.pushSeq.Add(1))
	replyCh := make(chan pushReply, 1)

	var sess *agentSession
	for {
		h.mu.Lock()
		if h.closed {
			closeErr := h.closeErr
			h.mu.Unlock()
			if closeErr == nil {
				closeErr = net.ErrClosed
			}
			return nil, false, closeErr
		}
		if h.active != nil {
			sess = h.active
			h.pendingPushes[reqID] = replyCh
			h.mu.Unlock()
			break
		}
		stateCh := h.stateCh
		h.mu.Unlock()

		select {
		case <-stateCh:
		case <-pushCtx.Done():
			return nil, false, protocol.NewRPCError(
				protocol.CodeRelayError,
				protocol.ErrRelayUnreachable,
				fmt.Sprintf("relay host is not connected: %v", pushCtx.Err()),
				map[string]any{"relay_url": h.cfg.RelayURL},
			)
		}
	}

	if notifications == nil {
		notifications = []relaybridge.PushNotification{}
	}
	if writeErr := sess.writeText(pushCtx, outboundPushFrame{
		Type:          "push",
		ID:            reqID,
		Notifications: notifications,
	}); writeErr != nil {
		h.mu.Lock()
		delete(h.pendingPushes, reqID)
		h.mu.Unlock()
		return nil, false, protocol.NewRPCError(
			protocol.CodeRelayError,
			protocol.ErrRelayUnreachable,
			fmt.Sprintf("relay push send failed: %v", writeErr),
			map[string]any{"relay_url": h.cfg.RelayURL},
		)
	}

	select {
	case reply := <-replyCh:
		if reply.err != nil {
			return nil, false, reply.err
		}
		return reply.results, reply.unsupported, nil
	case <-pushCtx.Done():
		h.mu.Lock()
		delete(h.pendingPushes, reqID)
		h.mu.Unlock()
		return nil, false, pushCtx.Err()
	}
}

func (h *hostListener) runLoop() {
	defer func() {
		if !h.isClosed() {
			err := h.ctx.Err()
			if err == nil {
				err = net.ErrClosed
			}
			h.shutdown(err)
		}
		if h.notifyCh != nil {
			close(h.notifyCh)
		}
		close(h.done)
	}()

	backoff := h.opts.InitialBackoff
	for {
		if h.isClosed() || h.ctx.Err() != nil {
			return
		}

		connected, terminalErr := h.runOnce()
		if terminalErr != nil {
			h.shutdown(terminalErr)
			return
		}
		if h.isClosed() || h.ctx.Err() != nil {
			return
		}

		if connected {
			backoff = h.opts.InitialBackoff
		}

		timer := time.NewTimer(backoff)
		select {
		case <-timer.C:
		case <-h.ctx.Done():
			timer.Stop()
			return
		}

		backoff *= 2
		if backoff > h.opts.MaxBackoff {
			backoff = h.opts.MaxBackoff
		}
	}
}

func (h *hostListener) runOnce() (connected bool, terminalErr error) {
	dialCtx, dialCancel := context.WithTimeout(h.ctx, h.opts.RegisterTimeout)
	defer dialCancel()

	httpClient := h.cfg.HTTPClient
	if httpClient == nil {
		var closeIdle func()
		httpClient, closeIdle = newIsolatedHTTPClient()
		defer closeIdle()
	}
	dialOpts := &websocket.DialOptions{HTTPClient: httpClient}

	conn, resp, err := websocket.Dial(dialCtx, h.agentURL, dialOpts)
	if err != nil {
		if resp != nil && resp.Body != nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
		}
		return false, nil
	}
	conn.SetReadLimit(MaxAgentFrameBytes)

	reg := h.buildRegisterFrame()
	regBytes, err := json.Marshal(reg)
	if err != nil {
		_ = conn.CloseNow()
		return false, err
	}
	if err := conn.Write(dialCtx, websocket.MessageText, regBytes); err != nil {
		_ = conn.CloseNow()
		if term := h.classifyTerminalClose(err, ""); term != nil {
			return false, term
		}
		return false, nil
	}

	// Wait for {"t":"registered", ...} (or {"t":"error", ...} followed by close).
	var (
		regReply     inboundAgentFrame
		lastErrorMsg string
	)
	for {
		msgType, data, err := conn.Read(dialCtx)
		if err != nil {
			_ = conn.CloseNow()
			if term := h.classifyTerminalClose(err, lastErrorMsg); term != nil {
				return false, term
			}
			return false, nil
		}
		if msgType != websocket.MessageText {
			continue
		}
		var frame inboundAgentFrame
		if json.Unmarshal(data, &frame) != nil {
			continue
		}
		switch frame.Type {
		case "error":
			lastErrorMsg = frame.Message
		case "registered":
			regReply = frame
			goto Registered
		}
	}

Registered:
	dialCancel()

	proto := regReply.Proto
	if proto < 1 {
		proto = 1
	}
	if proto > h.opts.MaxProtocol {
		proto = h.opts.MaxProtocol
	}
	window := 0
	if proto >= 3 {
		window = regReply.Window
		if window <= 0 {
			window = DefaultStreamWindow
		} else if window < MinStreamWindow {
			window = MinStreamWindow
		}
	}

	sess := newAgentSession(conn, proto, window)

	resumedSet := make(map[string]struct{})
	var resumedList []string
	if regReply.Resumed != nil {
		resumedList = make([]string, 0, len(*regReply.Resumed))
		for _, id := range *regReply.Resumed {
			resumedSet[id] = struct{}{}
			resumedList = append(resumedList, id)
		}
	}

	var (
		staleStreams      []*bridgedStream
		closeOnRelayIDs   []string
		listenerWasClosed bool
	)

	h.mu.Lock()
	if h.closed {
		listenerWasClosed = true
	} else {
		for id, s := range h.streams {
			if _, ok := resumedSet[id]; ok {
				s.mu.Lock()
				if s.closed || s.writeTainted || s.writing {
					s.mu.Unlock()
					delete(h.streams, id)
					staleStreams = append(staleStreams, s)
					closeOnRelayIDs = append(closeOnRelayIDs, id)
				} else {
					s.unacked = 0
					s.signalCreditLocked()
					s.mu.Unlock()
				}
			} else {
				delete(h.streams, id)
				staleStreams = append(staleStreams, s)
			}
		}
		// If the relay resumed a stream that closed locally during handshake,
		// notify the relay so it does not keep the client socket dangling.
		for id := range resumedSet {
			if _, exists := h.streams[id]; !exists {
				closeOnRelayIDs = append(closeOnRelayIDs, id)
			}
		}
		h.active = sess
		h.broadcastStateLocked()
	}
	h.mu.Unlock()

	if listenerWasClosed {
		sess.close(websocket.StatusNormalClosure, "host listener closed")
		return false, nil
	}

	for _, s := range staleStreams {
		s.closeLocal(io.EOF)
	}
	for _, id := range closeOnRelayIDs {
		wctx, wcancel := context.WithTimeout(h.ctx, controlWriteTimeout)
		_ = sess.writeText(wctx, outboundWCloseFrame{Type: "wclose", ID: id, Code: 1000})
		wcancel()
	}

	readErrCh := make(chan error, 1)
	go func() {
		readErrCh <- h.readLoop(sess)
	}()

	var (
		pingCancel context.CancelFunc
		pingDone   chan struct{}
	)
	if h.opts.PingInterval > 0 {
		var pingCtx context.Context
		pingCtx, pingCancel = context.WithCancel(h.ctx)
		pingDone = make(chan struct{})
		go func() {
			defer close(pingDone)
			runWSPingLoop(pingCtx, sess.conn, h.opts.PingInterval, h.opts.PingTimeout, h.opts.PingMaxMiss, sess.closeNow)
		}()
	}

	if h.notifyCh != nil {
		info := relaybridge.ConnectionInfo{
			Provider:        ProviderName,
			ProtocolVersion: proto,
			StreamWindow:    window,
			ResumedStreams:  resumedList,
		}
		select {
		case h.notifyCh <- info:
		case <-h.ctx.Done():
		}
	}

	readErr := <-readErrCh
	if pingCancel != nil {
		pingCancel()
	}
	term := h.classifyTerminalClose(readErr, "")
	sess.closeNow()
	if pingDone != nil {
		<-pingDone
	}

	var (
		dropStreams []*bridgedStream
		failPushes  []chan pushReply
	)
	dropAll := term != nil || h.opts.DisableResume || h.ctx.Err() != nil

	h.mu.Lock()
	if h.active == sess {
		h.active = nil
		h.broadcastStateLocked()
	}
	if h.closed {
		dropAll = true
	}
	for id, ch := range h.pendingPushes {
		failPushes = append(failPushes, ch)
		delete(h.pendingPushes, id)
	}
	for id, s := range h.streams {
		if dropAll {
			delete(h.streams, id)
			dropStreams = append(dropStreams, s)
			continue
		}
		s.mu.Lock()
		eligible := !s.closed && !s.writeTainted && !s.writing && s.unacked == 0
		s.mu.Unlock()
		if !eligible {
			delete(h.streams, id)
			dropStreams = append(dropStreams, s)
		}
	}
	h.mu.Unlock()

	streamCloseErr := io.EOF
	if term != nil {
		streamCloseErr = term
	}
	for _, s := range dropStreams {
		s.closeLocal(streamCloseErr)
	}
	pushErr := error(protocol.NewRPCError(
		protocol.CodeRelayError,
		protocol.ErrRelayUnreachable,
		"relay host connection closed before push reply",
		map[string]any{"relay_url": h.cfg.RelayURL},
	))
	if term != nil {
		pushErr = term
	}
	for _, ch := range failPushes {
		ch <- pushReply{err: pushErr}
	}

	return true, term
}

func (h *hostListener) buildRegisterFrame() registerFrame {
	reg := registerFrame{
		Type:      "register",
		TokenHash: h.tokenHash,
		Name:      h.cfg.HostName,
		Ver:       h.cfg.Version,
		Key:       h.cfg.AuthKey,
		Proto:     h.opts.MaxProtocol,
	}
	if !h.opts.DisableResume {
		ids := make([]string, 0)
		h.mu.Lock()
		for id, s := range h.streams {
			s.mu.Lock()
			eligible := !s.closed && !s.writeTainted && !s.writing && s.unacked == 0
			s.mu.Unlock()
			if eligible {
				ids = append(ids, id)
			}
		}
		h.mu.Unlock()
		sort.Strings(ids)
		reg.Resume = &ids
	}
	return reg
}

func (h *hostListener) classifyTerminalClose(err error, serverMsg string) error {
	if err == nil {
		return nil
	}
	code := int(websocket.CloseStatus(err))
	switch code {
	case CloseInvalidRegistrationKey:
		msg := serverMsg
		if msg == "" {
			msg = "invalid relay registration key (close 4003)"
		}
		return protocol.NewRPCError(
			protocol.CodeUnauthorized,
			protocol.ErrUnauthorized,
			msg,
			map[string]any{"relay_url": h.cfg.RelayURL, "close_code": code},
		)
	case CloseInvalidRelayToken:
		msg := serverMsg
		if msg == "" {
			msg = "invalid relay auth token (close 4401)"
		}
		return protocol.NewRPCError(
			protocol.CodeUnauthorized,
			protocol.ErrUnauthorized,
			msg,
			map[string]any{"relay_url": h.cfg.RelayURL, "close_code": code},
		)
	case CloseInvalidTokenHash:
		msg := serverMsg
		if msg == "" {
			msg = "invalid relay token hash (close 4002)"
		}
		return protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			msg,
			map[string]any{"relay_url": h.cfg.RelayURL, "close_code": code},
		)
	case CloseSuperseded:
		msg := serverMsg
		if msg == "" {
			msg = "relay host superseded by newer agent connection (close 4000)"
		}
		return protocol.NewRPCError(
			protocol.CodeRelayError,
			protocol.ErrRelayUnreachable,
			msg,
			map[string]any{"relay_url": h.cfg.RelayURL, "close_code": code},
		)
	default:
		return nil
	}
}

func (h *hostListener) readLoop(sess *agentSession) error {
	for {
		msgType, data, err := sess.conn.Read(h.ctx)
		if err != nil {
			return err
		}
		if msgType == websocket.MessageBinary {
			h.handleBinaryFrame(data)
			continue
		}
		h.handleTextFrame(sess, data)
	}
}

func runWSPingLoop(
	ctx context.Context,
	conn *websocket.Conn,
	interval time.Duration,
	timeout time.Duration,
	maxMiss int,
	onDead func(),
) {
	runWSPingLoopWithFastRetry(ctx, conn, interval, timeout, defaultPingFastRetry, maxMiss, onDead)
}

func runWSPingLoopWithFastRetry(
	ctx context.Context,
	conn *websocket.Conn,
	interval time.Duration,
	timeout time.Duration,
	fastRetry time.Duration,
	maxMiss int,
	onDead func(),
) {
	if interval <= 0 || conn == nil {
		return
	}
	if timeout <= 0 {
		timeout = defaultPingTimeout
	}
	if maxMiss <= 0 {
		maxMiss = defaultPingMaxMiss
	}
	if fastRetry <= 0 {
		fastRetry = defaultPingFastRetry
	}
	if interval < fastRetry {
		fastRetry = interval
	}

	timer := time.NewTimer(interval)
	defer func() {
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
	}()

	misses := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}

		pCtx, pCancel := context.WithTimeout(ctx, timeout)
		err := conn.Ping(pCtx)
		pCancel()

		if ctx.Err() != nil {
			return
		}
		if err == nil {
			misses = 0
		} else {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			misses++
			if misses >= maxMiss {
				if onDead != nil {
					onDead()
				}
				return
			}
		}

		nextWait := interval
		if misses > 0 {
			nextWait = fastRetry
		}
		timer.Reset(nextWait)
	}
}

func (h *hostListener) handleBinaryFrame(data []byte) {
	kind, id, payload, ok := DecodeBinary(data)
	if !ok {
		return
	}
	switch kind {
	case BinWBin, BinWText:
		cloned := make([]byte, len(payload))
		copy(cloned, payload)
		h.deliverToStream(id, cloned)
	case BinHBody:
		// Plaintext HTTP requests are rejected immediately with 403 + hend;
		// discard any trailing streamed request body frames.
	}
}

func (h *hostListener) handleTextFrame(sess *agentSession, data []byte) {
	var frame inboundAgentFrame
	if json.Unmarshal(data, &frame) != nil {
		return
	}

	switch frame.Type {
	case "hreq":
		// Strict E2EE-only policy: never serve plaintext HTTP.
		h.rejectPlaintextHTTP(sess, frame.ID)

	case "hreqend", "hcancel":
		// Plaintext HTTP was already rejected on hreq.

	case "wopen":
		h.handleWOpen(sess, frame.ID, frame.Path)

	case "wmsg":
		if frame.B != nil {
			decoded, err := base64.StdEncoding.DecodeString(*frame.B)
			if err != nil {
				return
			}
			h.deliverToStream(frame.ID, decoded)
		} else if frame.S != nil {
			h.deliverToStream(frame.ID, []byte(*frame.S))
		}

	case "wclose":
		h.mu.Lock()
		s := h.streams[frame.ID]
		delete(h.streams, frame.ID)
		h.mu.Unlock()
		if s != nil {
			s.closeFromRemote(frame.Code, frame.Reason)
		}

	case "ack":
		if frame.N <= 0 {
			return
		}
		h.mu.Lock()
		s := h.streams[frame.ID]
		h.mu.Unlock()
		if s != nil {
			s.applyAck(frame.N)
		}

	case "pushed":
		h.mu.Lock()
		ch := h.pendingPushes[frame.ID]
		delete(h.pendingPushes, frame.ID)
		h.mu.Unlock()
		if ch != nil {
			ch <- pushReply{
				results:     frame.Results,
				unsupported: frame.Unsupported,
			}
		}
	}
}

func (h *hostListener) rejectPlaintextHTTP(sess *agentSession, id string) {
	if id == "" {
		return
	}
	wctx, cancel := context.WithTimeout(h.ctx, controlWriteTimeout)
	defer cancel()

	if err := sess.writeText(wctx, outboundHResFrame{
		Type:    "hres",
		ID:      id,
		Status:  403,
		Headers: map[string]string{"content-type": "application/json"},
	}); err != nil {
		return
	}
	body := []byte(forbiddenHTTPBody)
	if sess.proto >= 2 {
		if bin, err := EncodeBinary(BinHChunk, id, body); err == nil {
			_ = sess.writeBinary(wctx, bin)
		}
	} else {
		_ = sess.writeText(wctx, outboundHChunkFrame{
			Type: "hchunk",
			ID:   id,
			B:    base64.StdEncoding.EncodeToString(body),
		})
	}
	_ = sess.writeText(wctx, outboundHEndFrame{
		Type: "hend",
		ID:   id,
	})
}

func (h *hostListener) handleWOpen(sess *agentSession, id, path string) {
	if id == "" || path != h.opts.TunnelPath {
		if id != "" {
			wctx, cancel := context.WithTimeout(h.ctx, controlWriteTimeout)
			_ = sess.writeText(wctx, outboundWErrFrame{
				Type:    "werr",
				ID:      id,
				Message: "e2ee tunnel required",
			})
			cancel()
		}
		return
	}

	h.mu.Lock()
	if h.closed || len(h.streams) >= h.opts.MaxConcurrentStreams {
		h.mu.Unlock()
		wctx, cancel := context.WithTimeout(h.ctx, controlWriteTimeout)
		_ = sess.writeText(wctx, outboundWErrFrame{
			Type:    "werr",
			ID:      id,
			Message: "too many concurrent streams",
		})
		cancel()
		return
	}
	if _, exists := h.streams[id]; exists {
		h.mu.Unlock()
		wctx, cancel := context.WithTimeout(h.ctx, controlWriteTimeout)
		_ = sess.writeText(wctx, outboundWErrFrame{
			Type:    "werr",
			ID:      id,
			Message: "duplicate stream id",
		})
		cancel()
		return
	}
	stream := newBridgedStream(id, h)
	h.streams[id] = stream
	h.mu.Unlock()

	wctx, cancel := context.WithTimeout(h.ctx, controlWriteTimeout)
	err := sess.writeText(wctx, outboundWOpenedFrame{
		Type: "wopened",
		ID:   id,
	})
	cancel()
	if err != nil {
		h.mu.Lock()
		if h.streams[id] == stream {
			delete(h.streams, id)
		}
		h.mu.Unlock()
		stream.closeLocal(err)
		return
	}

	h.mu.Lock()
	if h.closed {
		delete(h.streams, id)
		h.mu.Unlock()
		stream.closeLocal(io.EOF)
		return
	}
	h.acceptQueue = append(h.acceptQueue, stream)
	h.signalAcceptLocked()
	h.mu.Unlock()
}

func (h *hostListener) deliverToStream(id string, payload []byte) {
	h.mu.Lock()
	s := h.streams[id]
	h.mu.Unlock()
	if s == nil {
		return
	}
	if !s.deliver(payload) {
		// Overflowed per-stream receive buffer: close cleanly to prevent unbounded growth.
		_ = s.Close()
	}
}

// bridgedStream implements relaybridge.RawFrameConn for a single multiplexed
// client tunnel riding over the host's /agent WebSocket.
type bridgedStream struct {
	id       string
	host     *hostListener
	writeSem chan struct{}
	closedCh chan struct{}

	mu           sync.Mutex
	closed       bool
	closeErr     error
	writing      bool
	writeTainted bool
	unacked      int
	creditCh     chan struct{}
	recvQueue    [][]byte
	recvBytes    int
	recvNotify   chan struct{}
}

var _ relaybridge.RawFrameConn = (*bridgedStream)(nil)

func newBridgedStream(id string, host *hostListener) *bridgedStream {
	return &bridgedStream{
		id:         id,
		host:       host,
		writeSem:   make(chan struct{}, 1),
		closedCh:   make(chan struct{}),
		creditCh:   make(chan struct{}, 1),
		recvNotify: make(chan struct{}, 1),
	}
}

func (s *bridgedStream) signalCreditLocked() {
	select {
	case s.creditCh <- struct{}{}:
	default:
	}
}

func (s *bridgedStream) signalRecvLocked() {
	select {
	case s.recvNotify <- struct{}{}:
	default:
	}
}

func (s *bridgedStream) deliver(payload []byte) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return true
	}
	if len(s.recvQueue) > 0 && s.recvBytes+len(payload) > maxStreamRecvQueueBytes {
		return false
	}
	s.recvQueue = append(s.recvQueue, payload)
	s.recvBytes += len(payload)
	s.signalRecvLocked()
	return true
}

func (s *bridgedStream) applyAck(n int) {
	s.mu.Lock()
	s.unacked -= n
	if s.unacked < 0 {
		s.unacked = 0
	}
	s.signalCreditLocked()
	s.mu.Unlock()
}

func (s *bridgedStream) closeLocal(err error) {
	s.mu.Lock()
	if !s.closed {
		s.closed = true
		if err == nil {
			err = io.EOF
		}
		s.closeErr = err
		close(s.closedCh)
		s.signalRecvLocked()
		s.signalCreditLocked()
	}
	s.mu.Unlock()
}

func (s *bridgedStream) closeFromRemote(code int, reason string) {
	var err error
	if code == 0 || code == int(websocket.StatusNormalClosure) || code == int(websocket.StatusGoingAway) {
		err = io.EOF
	} else {
		err = websocket.CloseError{
			Code:   websocket.StatusCode(code),
			Reason: reason,
		}
	}
	s.closeLocal(err)
}

func (s *bridgedStream) getCloseErr() error {
	s.mu.Lock()
	err := s.closeErr
	s.mu.Unlock()
	if err == nil {
		return io.EOF
	}
	return err
}

func (s *bridgedStream) ReadRaw(ctx context.Context) ([]byte, error) {
	for {
		s.mu.Lock()
		if len(s.recvQueue) > 0 {
			msg := s.recvQueue[0]
			s.recvQueue[0] = nil
			s.recvQueue = s.recvQueue[1:]
			s.recvBytes -= len(msg)
			if len(s.recvQueue) == 0 {
				s.recvQueue = nil
			}
			s.mu.Unlock()
			return msg, nil
		}
		if s.closed {
			err := s.closeErr
			s.mu.Unlock()
			if err == nil {
				return nil, io.EOF
			}
			return nil, err
		}
		notify := s.recvNotify
		s.mu.Unlock()

		select {
		case <-notify:
		case <-s.closedCh:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

func (s *bridgedStream) WriteRaw(ctx context.Context, payload []byte) error {
	select {
	case s.writeSem <- struct{}{}:
	case <-s.closedCh:
		return s.getCloseErr()
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-s.writeSem }()

	h := s.host
	for {
		h.mu.Lock()
		if h.closed {
			err := h.closeErr
			h.mu.Unlock()
			if err == nil {
				err = io.EOF
			}
			return err
		}
		sess := h.active
		stateCh := h.stateCh

		s.mu.Lock()
		if s.closed {
			err := s.closeErr
			s.mu.Unlock()
			h.mu.Unlock()
			if err == nil {
				err = io.EOF
			}
			return err
		}
		if sess == nil {
			s.mu.Unlock()
			h.mu.Unlock()
			select {
			case <-stateCh:
				continue
			case <-s.closedCh:
				return s.getCloseErr()
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		if sess.proto >= 3 && s.unacked >= sess.window {
			creditCh := s.creditCh
			s.mu.Unlock()
			h.mu.Unlock()
			select {
			case <-creditCh:
				continue
			case <-stateCh:
				continue
			case <-s.closedCh:
				return s.getCloseErr()
			case <-ctx.Done():
				return ctx.Err()
			}
		}

		// Reserve Protocol 3 credit atomically BEFORE writing so an immediate
		// ack from the relay cannot race ahead of the unacked increment.
		s.writing = true
		if sess.proto >= 3 {
			s.unacked += len(payload)
		}
		s.mu.Unlock()
		h.mu.Unlock()

		var writeErr error
		if sess.proto >= 2 {
			bin, encErr := EncodeBinary(BinWBin, s.id, payload)
			if encErr != nil {
				s.mu.Lock()
				s.writing = false
				if sess.proto >= 3 {
					s.unacked -= len(payload)
					if s.unacked < 0 {
						s.unacked = 0
					}
					s.signalCreditLocked()
				}
				s.mu.Unlock()
				return encErr
			}
			writeErr = sess.writeBinary(ctx, bin)
		} else {
			writeErr = sess.writeText(ctx, outboundWMsgBinFrame{
				Type: "wmsg",
				ID:   s.id,
				B:    base64.StdEncoding.EncodeToString(payload),
			})
		}

		s.mu.Lock()
		s.writing = false
		if writeErr != nil {
			s.writeTainted = true
		}
		s.mu.Unlock()

		if writeErr != nil {
			h.mu.Lock()
			if h.streams[s.id] == s {
				delete(h.streams, s.id)
			}
			h.mu.Unlock()
			s.closeLocal(writeErr)
			return writeErr
		}
		return nil
	}
}

func (s *bridgedStream) Close() error {
	s.mu.Lock()
	alreadyClosed := s.closed
	if !s.closed {
		s.closed = true
		s.closeErr = io.EOF
		close(s.closedCh)
		s.signalRecvLocked()
		s.signalCreditLocked()
	}
	s.mu.Unlock()

	if alreadyClosed {
		return nil
	}

	h := s.host
	h.mu.Lock()
	if h.streams[s.id] == s {
		delete(h.streams, s.id)
	}
	sess := h.active
	h.mu.Unlock()

	if sess != nil {
		wctx, cancel := context.WithTimeout(h.ctx, controlWriteTimeout)
		_ = sess.writeText(wctx, outboundWCloseFrame{
			Type: "wclose",
			ID:   s.id,
			Code: 1000,
		})
		cancel()
	}
	return nil
}
