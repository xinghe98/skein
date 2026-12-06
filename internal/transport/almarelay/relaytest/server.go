// Package relaytest provides an in-memory yetone/alma-relay Protocol v1/v2/v3
// mock server (wrapping net/http/httptest) strictly for automated tests.
//
// Do NOT import this package from production code.
package relaytest

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/xinghe98/skein/internal/transport/almarelay"
	"github.com/xinghe98/skein/internal/transport/relaybridge"
)

const (
	defaultResumeGrace = 5 * time.Second
	registerTimeout    = 10 * time.Second
	maxOpenQueueBytes  = 4 << 20 // 4 MiB before wopened (matches index.mjs)
	maxParkQueueBytes  = 1 << 20 // 1 MiB during goAway grace (matches index.mjs)
	maxHTTPBodyBytes   = 4 << 20
	mockRelayVersion   = "1.5.2"
)

var clientPathRegexp = regexp.MustCompile(`^/c/([A-Za-z0-9_-]{16,128})(/.*)?$`)

// Options configures the in-memory mock yetone/alma-relay server.
type Options struct {
	MaxProtocol     int
	StreamWindow    int
	RegistrationKey string
	ResumeGrace     time.Duration
	ManualAck       bool
	// PushHandler optionally handles agent "push" requests. Returning
	// unsupported=true causes the server to respond {"t":"pushed","id":...,"unsupported":true}.
	// When nil, all push requests return unsupported=true.
	PushHandler func(notifications []relaybridge.PushNotification) (results []relaybridge.PushResult, unsupported bool)
}

// Server is an in-memory yetone/alma-relay test double backed by httptest.Server.
type Server struct {
	opts    Options
	httpSrv *httptest.Server
	ctx     context.Context
	cancel  context.CancelFunc

	mu          sync.Mutex
	closed      bool
	agents      map[string]*mockAgent
	agentChange chan struct{}
	wg          sync.WaitGroup
}

// New creates and immediately starts a mock yetone/alma-relay server.
func New(opts Options) *Server {
	if opts.MaxProtocol == 0 {
		opts.MaxProtocol = almarelay.MaxProtocolVersion
	} else if opts.MaxProtocol < 1 {
		opts.MaxProtocol = 1
	} else if opts.MaxProtocol > almarelay.MaxProtocolVersion {
		opts.MaxProtocol = almarelay.MaxProtocolVersion
	}
	if opts.StreamWindow <= 0 {
		opts.StreamWindow = almarelay.DefaultStreamWindow
	} else if opts.StreamWindow < almarelay.MinStreamWindow {
		opts.StreamWindow = almarelay.MinStreamWindow
	}
	if opts.ResumeGrace <= 0 {
		opts.ResumeGrace = defaultResumeGrace
	}

	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{
		opts:        opts,
		ctx:         ctx,
		cancel:      cancel,
		agents:      make(map[string]*mockAgent),
		agentChange: make(chan struct{}),
	}
	s.httpSrv = httptest.NewServer(s)
	return s
}

// URL returns the HTTP base URL (e.g. "http://127.0.0.1:12345").
func (s *Server) URL() string {
	return s.httpSrv.URL
}

// WSURL returns the WebSocket base URL (e.g. "ws://127.0.0.1:12345").
func (s *Server) WSURL() string {
	if strings.HasPrefix(s.httpSrv.URL, "https://") {
		return "wss://" + strings.TrimPrefix(s.httpSrv.URL, "https://")
	}
	return "ws://" + strings.TrimPrefix(s.httpSrv.URL, "http://")
}

// Close shuts down all active agent/client sockets, timers, and the httptest server.
func (s *Server) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	agents := make([]*mockAgent, 0, len(s.agents))
	for hash, a := range s.agents {
		if a.awayTimer != nil {
			a.awayTimer.Stop()
			a.awayTimer = nil
		}
		agents = append(agents, a)
		delete(s.agents, hash)
	}
	s.broadcastAgentChangeLocked()
	s.mu.Unlock()

	s.cancel()
	for _, a := range agents {
		s.abortAgent(a)
	}

	s.httpSrv.CloseClientConnections()
	s.httpSrv.Close()
	s.wg.Wait()
}

// ActiveAgents returns the number of currently registered live (non-away) agents.
func (s *Server) ActiveAgents() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, a := range s.agents {
		if !a.away && !a.destroyed {
			n++
		}
	}
	return n
}

// WaitForAgent blocks until at least one live agent is registered or timeout elapses.
func (s *Server) WaitForAgent(timeout time.Duration) bool {
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()

	for {
		s.mu.Lock()
		for _, a := range s.agents {
			if !a.away && !a.destroyed {
				s.mu.Unlock()
				return true
			}
		}
		if s.closed {
			s.mu.Unlock()
			return false
		}
		ch := s.agentChange
		s.mu.Unlock()

		select {
		case <-ch:
		case <-deadline.C:
			return false
		}
	}
}

// StreamIDs returns the sorted active bridged WebSocket stream IDs for routeToken.
func (s *Server) StreamIDs(routeToken string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.lookupAgentLocked(routeToken, true)
	if a == nil {
		return nil
	}
	ids := make([]string, 0, len(a.sockets))
	for id := range a.sockets {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// DropAgentConn abruptly terminates the agent WebSocket for routeToken to
// simulate a mid-session network drop and exercise resume grace recovery.
func (s *Server) DropAgentConn(routeToken string) {
	s.mu.Lock()
	a := s.lookupAgentLocked(routeToken, false)
	if a == nil {
		s.mu.Unlock()
		return
	}
	var failHTTP []*mockHTTPReq
	if a.resumable && len(a.sockets) > 0 && !s.closed {
		failHTTP = s.enterAwayLocked(a)
	}
	writer := a.writer
	s.mu.Unlock()

	for _, req := range failHTTP {
		req.sendEvent(httpEvent{kind: httpEventFail502})
	}
	writer.abort()
}

// FlushAck sends a Protocol 3 {"t":"ack","id":streamID,"n":n} frame to the live
// agent registered for routeToken. When n <= 0, flushes recorded owed bytes.
func (s *Server) FlushAck(routeToken, streamID string, n int) {
	s.mu.Lock()
	a := s.lookupAgentLocked(routeToken, false)
	if a == nil {
		s.mu.Unlock()
		return
	}
	type ackItem struct {
		id string
		n  int
	}
	var items []ackItem
	if n > 0 && streamID != "" {
		if a.owedAck[streamID] > n {
			a.owedAck[streamID] -= n
		} else {
			delete(a.owedAck, streamID)
		}
		items = append(items, ackItem{id: streamID, n: n})
	} else if streamID != "" {
		if owed := a.owedAck[streamID]; owed > 0 {
			delete(a.owedAck, streamID)
			items = append(items, ackItem{id: streamID, n: owed})
		}
	} else {
		for id, owed := range a.owedAck {
			if owed > 0 {
				items = append(items, ackItem{id: id, n: owed})
			}
			delete(a.owedAck, id)
		}
	}
	s.mu.Unlock()

	for _, item := range items {
		a.writer.enqueueJSON(map[string]any{
			"t":  "ack",
			"id": item.id,
			"n":  item.n,
		})
	}
}

func (s *Server) lookupAgentLocked(routeToken string, allowAway bool) *mockAgent {
	hash := almarelay.TokenHashHex(routeToken)
	a := s.agents[hash]
	if a == nil && almarelay.IsTokenHashHex(routeToken) {
		a = s.agents[routeToken]
	}
	if a == nil || a.destroyed {
		return nil
	}
	if !allowAway && a.away {
		return nil
	}
	return a
}

func (s *Server) broadcastAgentChangeLocked() {
	close(s.agentChange)
	s.agentChange = make(chan struct{})
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/healthz" {
		w.Header().Set("content-type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":       true,
			"edition":  "test",
			"version":  mockRelayVersion,
			"protocol": s.opts.MaxProtocol,
			"agents":   s.ActiveAgents(),
		})
		return
	}

	if r.URL.Path == "/agent" && isWebSocketUpgrade(r) {
		ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		ws.SetReadLimit(almarelay.MaxAgentFrameBytes)
		s.wg.Add(1)
		defer s.wg.Done()
		s.handleAgent(s.ctx, ws)
		return
	}

	reqURI := r.URL.RequestURI()
	if reqURI == "" {
		reqURI = r.URL.Path
		if r.URL.RawQuery != "" {
			reqURI += "?" + r.URL.RawQuery
		}
	}
	code, rest, ok := parseClientPath(reqURI)
	if !ok {
		writeJSONError(w, http.StatusNotFound, "Not found")
		return
	}

	tokenHash := almarelay.TokenHashHex(code)
	s.mu.Lock()
	agent := s.agents[tokenHash]
	if agent == nil || agent.away || agent.destroyed {
		agent = nil
	}
	s.mu.Unlock()

	if agent == nil {
		writeJSONError(w, http.StatusBadGateway, "Desktop is offline or the connect code is invalid")
		return
	}

	if isWebSocketUpgrade(r) {
		ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		ws.SetReadLimit(almarelay.MaxClientMessageBytes)
		s.wg.Add(1)
		defer s.wg.Done()
		s.handleClientWS(s.ctx, ws, agent, rest)
		return
	}

	s.handleClientHTTP(w, r, agent, rest)
}

func parseClientPath(reqURI string) (code, rest string, ok bool) {
	m := clientPathRegexp.FindStringSubmatch(reqURI)
	if m == nil {
		return "", "", false
	}
	rest = m[2]
	if rest == "" {
		rest = "/"
	}
	return m[1], rest, true
}

func isWebSocketUpgrade(r *http.Request) bool {
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		return false
	}
	for _, v := range r.Header.Values("Connection") {
		for _, tok := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(tok), "upgrade") {
				return true
			}
		}
	}
	return false
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("content-type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

// ---- Non-blocking FIFO WebSocket writer ----

type wsOutboundMsg struct {
	msgType websocket.MessageType
	data    []byte
}

type wsWriter struct {
	conn   *websocket.Conn
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}

	mu          sync.Mutex
	queue       []wsOutboundMsg
	notify      chan struct{}
	closing     bool
	closeCode   websocket.StatusCode
	closeReason string
	aborted     bool
}

func newWSWriter(parent context.Context, conn *websocket.Conn) *wsWriter {
	ctx, cancel := context.WithCancel(parent)
	w := &wsWriter{
		conn:   conn,
		ctx:    ctx,
		cancel: cancel,
		done:   make(chan struct{}),
		notify: make(chan struct{}, 1),
	}
	go w.loop()
	return w
}

func (w *wsWriter) signalLocked() {
	select {
	case w.notify <- struct{}{}:
	default:
	}
}

func (w *wsWriter) enqueue(msgType websocket.MessageType, data []byte) {
	cp := make([]byte, len(data))
	copy(cp, data)
	w.mu.Lock()
	if w.closing || w.aborted {
		w.mu.Unlock()
		return
	}
	w.queue = append(w.queue, wsOutboundMsg{msgType: msgType, data: cp})
	w.signalLocked()
	w.mu.Unlock()
}

func (w *wsWriter) enqueueJSON(v any) {
	raw, err := json.Marshal(v)
	if err != nil {
		return
	}
	w.enqueue(websocket.MessageText, raw)
}

func (w *wsWriter) closeGraceful(code websocket.StatusCode, reason string) {
	w.mu.Lock()
	if !w.closing && !w.aborted {
		w.closing = true
		w.closeCode = code
		w.closeReason = reason
		w.signalLocked()
	}
	w.mu.Unlock()
}

func (w *wsWriter) abort() {
	w.mu.Lock()
	w.aborted = true
	w.closing = true
	w.queue = nil
	w.signalLocked()
	w.mu.Unlock()
	w.cancel()
	_ = w.conn.CloseNow()
}

func (w *wsWriter) loop() {
	defer close(w.done)
	for {
		w.mu.Lock()
		if w.aborted {
			w.mu.Unlock()
			_ = w.conn.CloseNow()
			return
		}
		if len(w.queue) > 0 {
			msg := w.queue[0]
			w.queue[0].data = nil
			w.queue = w.queue[1:]
			if len(w.queue) == 0 {
				w.queue = nil
			}
			w.mu.Unlock()
			if err := w.conn.Write(w.ctx, msg.msgType, msg.data); err != nil {
				_ = w.conn.CloseNow()
				return
			}
			continue
		}
		if w.closing {
			code := w.closeCode
			reason := w.closeReason
			w.mu.Unlock()
			if len(reason) > 120 {
				reason = reason[:120]
			}
			if err := w.conn.Close(code, reason); err != nil {
				_ = w.conn.CloseNow()
			}
			return
		}
		notify := w.notify
		w.mu.Unlock()

		select {
		case <-notify:
		case <-w.ctx.Done():
			_ = w.conn.CloseNow()
			return
		}
	}
}

// ---- Mock agent / bridge / HTTP state ----

type queuedWSMessage struct {
	data     []byte
	isBinary bool
}

type mockAgent struct {
	ws        *websocket.Conn
	writer    *wsWriter
	tokenHash string
	proto     int
	resumable bool
	nextID    int
	away      bool
	awayTimer *time.Timer
	destroyed bool
	sockets   map[string]*mockBridge
	httpReqs  map[string]*mockHTTPReq
	owedAck   map[string]int
}

func newMockAgent(ws *websocket.Conn, writer *wsWriter, tokenHash string, proto int, resumable bool) *mockAgent {
	return &mockAgent{
		ws:        ws,
		writer:    writer,
		tokenHash: tokenHash,
		proto:     proto,
		resumable: resumable,
		nextID:    1,
		sockets:   make(map[string]*mockBridge),
		httpReqs:  make(map[string]*mockHTTPReq),
		owedAck:   make(map[string]int),
	}
}

func (a *mockAgent) nextStreamID(prefix string) string {
	id := fmt.Sprintf("%s%d", prefix, a.nextID)
	a.nextID++
	return id
}

func (a *mockAgent) sendWS(id string, data []byte, isBinary bool) {
	if a.proto >= 2 {
		kind := almarelay.BinWText
		if isBinary {
			kind = almarelay.BinWBin
		}
		if bin, err := almarelay.EncodeBinary(kind, id, data); err == nil {
			a.writer.enqueue(websocket.MessageBinary, bin)
		}
		return
	}
	if isBinary {
		a.writer.enqueueJSON(map[string]any{
			"t":  "wmsg",
			"id": id,
			"b":  base64.StdEncoding.EncodeToString(data),
		})
	} else {
		a.writer.enqueueJSON(map[string]any{
			"t":  "wmsg",
			"id": id,
			"s":  string(data),
		})
	}
}

type mockBridge struct {
	id          string
	client      *websocket.Conn
	writer      *wsWriter
	agent       *mockAgent
	opened      bool
	closed      bool
	queue       []queuedWSMessage
	queuedBytes int
	parked      []queuedWSMessage
	parkedBytes int
}

type httpEventKind int

const (
	httpEventHRes httpEventKind = iota + 1
	httpEventHChunk
	httpEventHEnd
	httpEventHErr
	httpEventFail502
)

type httpEvent struct {
	kind    httpEventKind
	status  int
	headers map[string]string
	data    []byte
	errMsg  string
}

type mockHTTPReq struct {
	id     string
	events chan httpEvent
	done   chan struct{}
	once   sync.Once
}

func (r *mockHTTPReq) sendEvent(ev httpEvent) {
	select {
	case r.events <- ev:
	case <-r.done:
	}
}

func (r *mockHTTPReq) finish() {
	r.once.Do(func() {
		close(r.done)
	})
}

// ---- Agent wire frames ----

type agentIncomingFrame struct {
	Type          string                         `json:"t"`
	TokenHash     string                         `json:"tokenHash"`
	Name          string                         `json:"name"`
	Ver           string                         `json:"ver"`
	Key           string                         `json:"key"`
	Proto         int                            `json:"proto"`
	Resume        json.RawMessage                `json:"resume"`
	ID            string                         `json:"id"`
	Status        int                            `json:"status"`
	Headers       map[string]string              `json:"headers"`
	B             *string                        `json:"b"`
	S             *string                        `json:"s"`
	Message       string                         `json:"message"`
	Code          int                            `json:"code"`
	Reason        string                         `json:"reason"`
	Notifications []relaybridge.PushNotification `json:"notifications"`
}

func negotiateProtocol(offered, maxProto int) int {
	if offered < 2 {
		return 1
	}
	if offered > maxProto {
		return maxProto
	}
	return offered
}

func (s *Server) handleAgent(ctx context.Context, ws *websocket.Conn) {
	writer := newWSWriter(ctx, ws)
	defer func() {
		writer.closeGraceful(websocket.StatusNormalClosure, "")
		<-writer.done
	}()

	regCtx, regCancel := context.WithTimeout(ctx, registerTimeout)
	var agent *mockAgent
	for agent == nil {
		msgType, data, err := ws.Read(regCtx)
		if err != nil {
			regCancel()
			return
		}
		if msgType != websocket.MessageText {
			continue
		}
		var frame agentIncomingFrame
		if json.Unmarshal(data, &frame) != nil {
			continue
		}
		if frame.Type != "register" {
			continue
		}

		// Key authorization check (4003).
		if s.opts.RegistrationKey != "" &&
			subtle.ConstantTimeCompare([]byte(frame.Key), []byte(s.opts.RegistrationKey)) != 1 {
			writer.enqueueJSON(map[string]any{"t": "error", "message": "Invalid registration key"})
			writer.closeGraceful(websocket.StatusCode(almarelay.CloseInvalidRegistrationKey), "Invalid registration key")
			regCancel()
			return
		}

		// Token hash validation (4002).
		if !almarelay.IsTokenHashHex(frame.TokenHash) {
			writer.enqueueJSON(map[string]any{"t": "error", "message": "Invalid token hash"})
			writer.closeGraceful(websocket.StatusCode(almarelay.CloseInvalidTokenHash), "Invalid token hash")
			regCancel()
			return
		}

		proto := negotiateProtocol(frame.Proto, s.opts.MaxProtocol)

		// Mirror JavaScript Array.isArray(frame.resume) strictly.
		resumable := false
		var requestedResume []string
		trimmedResume := bytes.TrimSpace(frame.Resume)
		if len(trimmedResume) > 0 && trimmedResume[0] == '[' {
			if json.Unmarshal(trimmedResume, &requestedResume) == nil {
				resumable = true
			}
		}

		agent = newMockAgent(ws, writer, frame.TokenHash, proto, resumable)

		var (
			existing        *mockAgent
			resumedBridges  []*mockBridge
			resumedIDs      []string
			parkedToFlush   []struct {
				id   string
				msgs []queuedWSMessage
			}
			dropBridges     []*mockBridge
			failHTTP        []*mockHTTPReq
			supersededWrite *wsWriter
		)

		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			regCancel()
			return
		}
		existing = s.agents[frame.TokenHash]
		if existing != nil {
			if existing.awayTimer != nil {
				existing.awayTimer.Stop()
				existing.awayTimer = nil
			}
			if resumable {
				want := make(map[string]struct{}, len(requestedResume))
				for _, id := range requestedResume {
					want[id] = struct{}{}
				}
				agent.nextID = existing.nextID
				for id, b := range existing.sockets {
					if _, ok := want[id]; !ok || !b.opened || b.closed {
						continue
					}
					delete(existing.sockets, id)
					b.agent = agent
					agent.sockets[id] = b
					resumedBridges = append(resumedBridges, b)
					resumedIDs = append(resumedIDs, id)
					if len(b.parked) > 0 {
						parkedToFlush = append(parkedToFlush, struct {
							id   string
							msgs []queuedWSMessage
						}{id: id, msgs: b.parked})
					}
					b.parked = nil
					b.parkedBytes = 0
				}
				sort.Strings(resumedIDs)
			}
			existing.destroyed = true
			for id, b := range existing.sockets {
				delete(existing.sockets, id)
				b.closed = true
				dropBridges = append(dropBridges, b)
			}
			for id, req := range existing.httpReqs {
				delete(existing.httpReqs, id)
				failHTTP = append(failHTTP, req)
			}
			if !existing.away {
				supersededWrite = existing.writer
			}
		}
		s.agents[frame.TokenHash] = agent
		s.broadcastAgentChangeLocked()

		// Enqueue "registered" BEFORE any parked messages or subsequent live frames
		// while still holding s.mu so ordering is strictly preserved.
		reply := map[string]any{
			"t":     "registered",
			"proto": proto,
		}
		if proto >= 3 {
			reply["window"] = s.opts.StreamWindow
		}
		if resumable && existing != nil {
			if resumedIDs == nil {
				resumedIDs = []string{}
			}
			reply["resumed"] = resumedIDs
		}
		agent.writer.enqueueJSON(reply)
		for _, item := range parkedToFlush {
			for _, msg := range item.msgs {
				agent.sendWS(item.id, msg.data, msg.isBinary)
			}
		}
		_ = resumedBridges
		s.mu.Unlock()

		for _, req := range failHTTP {
			req.sendEvent(httpEvent{kind: httpEventFail502})
		}
		for _, b := range dropBridges {
			b.writer.closeGraceful(websocket.StatusServiceRestart, "Desktop reconnected")
		}
		if supersededWrite != nil {
			supersededWrite.closeGraceful(websocket.StatusCode(almarelay.CloseSuperseded), "Replaced by a newer connection")
		}
	}
	regCancel()

	// Main agent read loop.
	for {
		msgType, data, err := ws.Read(ctx)
		if err != nil {
			break
		}
		if msgType == websocket.MessageBinary && agent.proto >= 2 {
			s.handleAgentBinary(agent, data)
			continue
		}
		var frame agentIncomingFrame
		if json.Unmarshal(data, &frame) != nil {
			continue
		}
		s.handleAgentFrame(agent, frame)
	}

	// Agent disconnected: either enter away grace or destroy immediately.
	var (
		dropBridges []*mockBridge
		failHTTP    []*mockHTTPReq
	)
	s.mu.Lock()
	if s.agents[agent.tokenHash] == agent && !agent.destroyed {
		if agent.away {
			// Already transitioned to away state by DropAgentConn.
		} else if agent.resumable && len(agent.sockets) > 0 && !s.closed {
			failHTTP = s.enterAwayLocked(agent)
		} else {
			delete(s.agents, agent.tokenHash)
			agent.destroyed = true
			for id, b := range agent.sockets {
				delete(agent.sockets, id)
				b.closed = true
				dropBridges = append(dropBridges, b)
			}
			for id, req := range agent.httpReqs {
				delete(agent.httpReqs, id)
				failHTTP = append(failHTTP, req)
			}
			s.broadcastAgentChangeLocked()
		}
	}
	s.mu.Unlock()

	for _, req := range failHTTP {
		req.sendEvent(httpEvent{kind: httpEventFail502})
	}
	for _, b := range dropBridges {
		b.writer.closeGraceful(websocket.StatusServiceRestart, "Desktop disconnected")
	}
}

func (s *Server) enterAwayLocked(agent *mockAgent) []*mockHTTPReq {
	agent.away = true
	var failHTTP []*mockHTTPReq
	for id, req := range agent.httpReqs {
		delete(agent.httpReqs, id)
		failHTTP = append(failHTTP, req)
	}
	for _, b := range agent.sockets {
		b.parked = make([]queuedWSMessage, 0)
		b.parkedBytes = 0
	}
	agent.awayTimer = time.AfterFunc(s.opts.ResumeGrace, func() {
		var expiredBridges []*mockBridge
		s.mu.Lock()
		if s.agents[agent.tokenHash] == agent && !agent.destroyed {
			delete(s.agents, agent.tokenHash)
			agent.destroyed = true
			for id, b := range agent.sockets {
				delete(agent.sockets, id)
				b.closed = true
				expiredBridges = append(expiredBridges, b)
			}
			s.broadcastAgentChangeLocked()
		}
		s.mu.Unlock()
		for _, b := range expiredBridges {
			b.writer.closeGraceful(websocket.StatusServiceRestart, "Desktop disconnected")
		}
	})
	s.broadcastAgentChangeLocked()
	return failHTTP
}

func (s *Server) abortAgent(agent *mockAgent) {
	var (
		dropBridges []*mockBridge
		failHTTP    []*mockHTTPReq
	)
	s.mu.Lock()
	if !agent.destroyed {
		agent.destroyed = true
		if agent.awayTimer != nil {
			agent.awayTimer.Stop()
			agent.awayTimer = nil
		}
		for id, b := range agent.sockets {
			delete(agent.sockets, id)
			b.closed = true
			dropBridges = append(dropBridges, b)
		}
		for id, req := range agent.httpReqs {
			delete(agent.httpReqs, id)
			failHTTP = append(failHTTP, req)
		}
	}
	s.mu.Unlock()

	for _, req := range failHTTP {
		req.sendEvent(httpEvent{kind: httpEventFail502})
	}
	for _, b := range dropBridges {
		b.writer.abort()
	}
	agent.writer.abort()
}

func (s *Server) handleAgentBinary(agent *mockAgent, raw []byte) {
	kind, id, payload, ok := almarelay.DecodeBinary(raw)
	if !ok {
		return
	}
	switch kind {
	case almarelay.BinHChunk:
		s.forwardHTTPChunk(agent, id, payload)
	case almarelay.BinWBin:
		s.forwardToClient(agent, id, payload, true)
	case almarelay.BinWText:
		s.forwardToClient(agent, id, payload, false)
	}
}

func (s *Server) handleAgentFrame(agent *mockAgent, frame agentIncomingFrame) {
	switch frame.Type {
	case "push":
		if s.opts.PushHandler == nil {
			agent.writer.enqueueJSON(map[string]any{
				"t":           "pushed",
				"id":          frame.ID,
				"unsupported": true,
			})
			return
		}
		go func(id string, notes []relaybridge.PushNotification) {
			results, unsupported := s.opts.PushHandler(notes)
			if unsupported {
				agent.writer.enqueueJSON(map[string]any{
					"t":           "pushed",
					"id":          id,
					"unsupported": true,
				})
				return
			}
			if results == nil {
				results = []relaybridge.PushResult{}
			}
			agent.writer.enqueueJSON(map[string]any{
				"t":       "pushed",
				"id":      id,
				"results": results,
			})
		}(frame.ID, frame.Notifications)

	case "hres":
		s.mu.Lock()
		req := agent.httpReqs[frame.ID]
		s.mu.Unlock()
		if req == nil {
			agent.writer.enqueueJSON(map[string]any{"t": "hcancel", "id": frame.ID})
			return
		}
		status := frame.Status
		if status == 0 {
			status = http.StatusOK
		}
		req.sendEvent(httpEvent{kind: httpEventHRes, status: status, headers: frame.Headers})

	case "hchunk":
		var decoded []byte
		if frame.B != nil {
			var err error
			decoded, err = base64.StdEncoding.DecodeString(*frame.B)
			if err != nil {
				return
			}
		}
		s.forwardHTTPChunk(agent, frame.ID, decoded)

	case "hend":
		s.mu.Lock()
		req := agent.httpReqs[frame.ID]
		delete(agent.httpReqs, frame.ID)
		s.mu.Unlock()
		if req != nil {
			req.sendEvent(httpEvent{kind: httpEventHEnd})
		}

	case "herr":
		s.mu.Lock()
		req := agent.httpReqs[frame.ID]
		delete(agent.httpReqs, frame.ID)
		s.mu.Unlock()
		if req != nil {
			req.sendEvent(httpEvent{kind: httpEventHErr, errMsg: frame.Message})
		}

	case "wopened":
		s.mu.Lock()
		b := agent.sockets[frame.ID]
		if b == nil || b.closed {
			s.mu.Unlock()
			agent.writer.enqueueJSON(map[string]any{"t": "wclose", "id": frame.ID, "code": 1000})
			return
		}
		b.opened = true
		queued := b.queue
		b.queue = nil
		b.queuedBytes = 0
		for _, msg := range queued {
			agent.sendWS(frame.ID, msg.data, msg.isBinary)
		}
		s.mu.Unlock()

	case "werr":
		s.mu.Lock()
		b := agent.sockets[frame.ID]
		if b != nil {
			delete(agent.sockets, frame.ID)
			b.closed = true
		}
		s.mu.Unlock()
		if b != nil {
			b.writer.closeGraceful(websocket.StatusInternalError, "Desktop could not open the socket")
		}

	case "wmsg":
		if frame.S != nil {
			s.forwardToClient(agent, frame.ID, []byte(*frame.S), false)
		} else if frame.B != nil {
			decoded, err := base64.StdEncoding.DecodeString(*frame.B)
			if err != nil {
				return
			}
			s.forwardToClient(agent, frame.ID, decoded, true)
		}

	case "wclose":
		s.mu.Lock()
		b := agent.sockets[frame.ID]
		if b != nil {
			delete(agent.sockets, frame.ID)
			b.closed = true
		}
		s.mu.Unlock()
		if b != nil {
			b.writer.closeGraceful(websocket.StatusCode(almarelay.SanitizeCloseCode(frame.Code)), frame.Reason)
		}
	}
}

func (s *Server) forwardHTTPChunk(agent *mockAgent, id string, payload []byte) {
	cp := make([]byte, len(payload))
	copy(cp, payload)

	s.mu.Lock()
	req := agent.httpReqs[id]
	if req != nil && agent.proto >= 3 && len(cp) > 0 {
		if s.opts.ManualAck {
			agent.owedAck[id] += len(cp)
		} else {
			agent.writer.enqueueJSON(map[string]any{"t": "ack", "id": id, "n": len(cp)})
		}
	}
	s.mu.Unlock()

	if req != nil {
		req.sendEvent(httpEvent{kind: httpEventHChunk, data: cp})
	}
}

func (s *Server) forwardToClient(agent *mockAgent, id string, payload []byte, isBinary bool) {
	s.mu.Lock()
	b := agent.sockets[id]
	if b == nil || b.closed {
		s.mu.Unlock()
		return
	}
	msgType := websocket.MessageText
	if isBinary {
		msgType = websocket.MessageBinary
	}
	b.writer.enqueue(msgType, payload)
	if agent.proto >= 3 && len(payload) > 0 {
		if s.opts.ManualAck {
			agent.owedAck[id] += len(payload)
		} else {
			agent.writer.enqueueJSON(map[string]any{"t": "ack", "id": id, "n": len(payload)})
		}
	}
	s.mu.Unlock()
}

func (s *Server) handleClientWS(ctx context.Context, clientWS *websocket.Conn, firstAgent *mockAgent, rest string) {
	writer := newWSWriter(ctx, clientWS)
	defer func() {
		writer.closeGraceful(websocket.StatusNormalClosure, "")
		<-writer.done
	}()

	s.mu.Lock()
	if firstAgent.away || firstAgent.destroyed || s.closed {
		s.mu.Unlock()
		writer.closeGraceful(websocket.StatusServiceRestart, "Desktop disconnected")
		return
	}
	id := firstAgent.nextStreamID("w")
	bridge := &mockBridge{
		id:     id,
		client: clientWS,
		writer: writer,
		agent:  firstAgent,
	}
	firstAgent.sockets[id] = bridge
	firstAgent.writer.enqueueJSON(map[string]any{
		"t":    "wopen",
		"id":   id,
		"path": rest,
	})
	s.mu.Unlock()

	for {
		msgType, data, err := clientWS.Read(ctx)
		if err != nil {
			closeCode := int(websocket.CloseStatus(err))
			if closeCode <= 0 {
				closeCode = 1000
			}
			s.mu.Lock()
			a := bridge.agent
			bridge.closed = true
			if a != nil && a.sockets[id] == bridge {
				delete(a.sockets, id)
				if !a.away && !a.destroyed {
					a.writer.enqueueJSON(map[string]any{
						"t":    "wclose",
						"id":   id,
						"code": almarelay.SanitizeCloseCode(closeCode),
					})
				}
			}
			s.mu.Unlock()
			return
		}

		isBinary := msgType == websocket.MessageBinary
		cp := make([]byte, len(data))
		copy(cp, data)

		s.mu.Lock()
		a := bridge.agent
		if bridge.closed || a == nil || a.destroyed {
			s.mu.Unlock()
			return
		}
		if a.away {
			bridge.parkedBytes += len(cp)
			if bridge.parkedBytes > maxParkQueueBytes {
				bridge.parked = nil
				bridge.closed = true
				delete(a.sockets, id)
				s.mu.Unlock()
				writer.closeGraceful(websocket.StatusServiceRestart, "Desktop disconnected")
				return
			}
			bridge.parked = append(bridge.parked, queuedWSMessage{data: cp, isBinary: isBinary})
			s.mu.Unlock()
			continue
		}
		if bridge.opened {
			a.sendWS(id, cp, isBinary)
			s.mu.Unlock()
			continue
		}
		bridge.queuedBytes += len(cp)
		if bridge.queuedBytes > maxOpenQueueBytes {
			bridge.queue = nil
			bridge.closed = true
			delete(a.sockets, id)
			s.mu.Unlock()
			writer.closeGraceful(websocket.StatusMessageTooBig, "Too much data before the desktop answered")
			return
		}
		bridge.queue = append(bridge.queue, queuedWSMessage{data: cp, isBinary: isBinary})
		s.mu.Unlock()
	}
}

func (s *Server) handleClientHTTP(w http.ResponseWriter, r *http.Request, agent *mockAgent, rest string) {
	var body []byte
	if r.Body != nil {
		var err error
		body, err = io.ReadAll(io.LimitReader(r.Body, maxHTTPBodyBytes))
		_ = r.Body.Close()
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, "failed to read request body")
			return
		}
	}

	headers := make(map[string]string, len(r.Header))
	for k, vals := range r.Header {
		lk := strings.ToLower(k)
		if lk == "host" || lk == "connection" || lk == "content-length" || lk == "accept-encoding" {
			continue
		}
		headers[lk] = strings.Join(vals, ", ")
	}

	s.mu.Lock()
	if agent.away || agent.destroyed || s.closed {
		s.mu.Unlock()
		writeJSONError(w, http.StatusBadGateway, "Desktop disconnected from relay")
		return
	}
	id := agent.nextStreamID("h")
	entry := &mockHTTPReq{
		id:     id,
		events: make(chan httpEvent, 32),
		done:   make(chan struct{}),
	}
	agent.httpReqs[id] = entry

	hreq := map[string]any{
		"t":       "hreq",
		"id":      id,
		"method":  r.Method,
		"path":    rest,
		"headers": headers,
	}
	if len(body) > 0 {
		if agent.proto >= 2 {
			hreq["stream"] = true
			agent.writer.enqueueJSON(hreq)
			if bin, err := almarelay.EncodeBinary(almarelay.BinHBody, id, body); err == nil {
				agent.writer.enqueue(websocket.MessageBinary, bin)
			}
			agent.writer.enqueueJSON(map[string]any{"t": "hreqend", "id": id})
		} else {
			hreq["b"] = base64.StdEncoding.EncodeToString(body)
			agent.writer.enqueueJSON(hreq)
		}
	} else {
		agent.writer.enqueueJSON(hreq)
	}
	s.mu.Unlock()

	defer func() {
		entry.finish()
		s.mu.Lock()
		if agent.httpReqs[id] == entry {
			delete(agent.httpReqs, id)
		}
		s.mu.Unlock()
	}()

	headSent := false
	timeout := time.NewTimer(15 * time.Second)
	defer timeout.Stop()

	for {
		select {
		case ev := <-entry.events:
			switch ev.kind {
			case httpEventHRes:
				for k, v := range ev.headers {
					lk := strings.ToLower(k)
					if lk == "connection" || lk == "keep-alive" || lk == "transfer-encoding" {
						continue
					}
					w.Header().Set(k, v)
				}
				w.WriteHeader(ev.status)
				headSent = true
			case httpEventHChunk:
				if !headSent {
					w.WriteHeader(http.StatusOK)
					headSent = true
				}
				_, _ = w.Write(ev.data)
				if f, ok := w.(http.Flusher); ok {
					f.Flush()
				}
			case httpEventHEnd:
				return
			case httpEventHErr:
				if !headSent {
					msg := ev.errMsg
					if msg == "" {
						msg = "Upstream error"
					}
					writeJSONError(w, http.StatusBadGateway, msg)
				}
				return
			case httpEventFail502:
				if !headSent {
					writeJSONError(w, http.StatusBadGateway, "Desktop disconnected from relay")
				}
				return
			}
		case <-r.Context().Done():
			agent.writer.enqueueJSON(map[string]any{"t": "hcancel", "id": id})
			return
		case <-timeout.C:
			if !headSent {
				writeJSONError(w, http.StatusGatewayTimeout, "Desktop did not respond in time")
			}
			agent.writer.enqueueJSON(map[string]any{"t": "hcancel", "id": id})
			return
		}
	}
}
