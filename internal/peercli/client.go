package peercli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	peerClientName      = "skein-peer-cli"
	peerClientVersion   = "0.1.54"
	defaultDialTimeout  = 10 * time.Second
	defaultRPCTimeout   = 30 * time.Second
	defaultWaitTimeout  = 60 * time.Second
	defaultSpawnTimeout = 120 * time.Second
	waitContextHeadroom = 5 * time.Second
)

// Client is a short-lived loopback WebSocket JSON-RPC 2.0 client for `skeind peer`.
type Client struct {
	creds  Credentials
	stream transport.Stream

	mu     sync.Mutex
	nextID atomic.Int64
}

// AskParams configures the two-step `skeind peer ask` flow (send question with wake,
// then wait for a correlated reply).
type AskParams struct {
	TargetSessionID string
	Body            string
	Artifacts       []string
	Timeout         time.Duration
}

// AskResult aggregates the sent question metadata and the subsequent wait result.
type AskResult struct {
	Sent protocol.PeerSendResult `json:"sent"`
	Wait protocol.PeerWaitResult `json:"wait"`
}

// SpawnAndWaitResult combines a `peer.spawn` result with the follow-up `peer.wait` outcome.
type SpawnAndWaitResult struct {
	protocol.PeerSpawnResult
	Wait *protocol.PeerWaitResult `json:"wait,omitempty"`
}

type inboundFrame struct {
	JSONRPC string             `json:"jsonrpc"`
	ID      protocol.ID        `json:"id"`
	Method  string             `json:"method,omitempty"`
	Result  json.RawMessage    `json:"result,omitempty"`
	Error   *protocol.RPCError `json:"error,omitempty"`
}

// Dial connects to skeind over loopback WebSocket with `Authorization: Bearer <token>`
// and completes the standard `auth.handshake` RPC.
func Dial(ctx context.Context, creds Credentials) (*Client, error) {
	rawAddr := strings.TrimSpace(creds.WSURL)
	if rawAddr == "" {
		rawAddr = strings.TrimSpace(creds.Addr)
	}
	wsURL, err := DeriveWSURL(rawAddr)
	if err != nil {
		return nil, err
	}
	creds.WSURL = wsURL
	creds.Token = strings.TrimSpace(creds.Token)
	if creds.Token == "" {
		return nil, protocol.NewRPCError(
			protocol.CodeUnauthorized,
			protocol.ErrUnauthorized,
			"missing peer bearer token",
			nil,
		)
	}

	dialCtx, cancel := withDefaultTimeout(ctx, defaultDialTimeout)
	defer cancel()

	stream, err := transport.NewLocalDialer().Dial(dialCtx, transport.EndpointConfig{
		HostID:      "local",
		PrimaryMode: protocol.TransportLocal,
		Address:     creds.WSURL,
		Token:       creds.Token,
	})
	if err != nil {
		return nil, err
	}

	c := &Client{
		creds:  creds,
		stream: stream,
	}

	var hsResp protocol.AuthHandshakeResponse
	if err := c.Call(dialCtx, protocol.MethodAuthHandshake, protocol.AuthHandshakeRequest{
		Token:         creds.Token,
		ClientName:    peerClientName,
		ClientVersion: peerClientVersion,
		SchemaVersion: protocol.SchemaVersion,
	}, &hsResp); err != nil {
		_ = stream.Close()
		return nil, err
	}
	return c, nil
}

// Credentials returns the resolved peer credentials bound to this client.
func (c *Client) Credentials() Credentials {
	return c.creds
}

// Close closes the underlying loopback WebSocket stream.
func (c *Client) Close() error {
	if c == nil || c.stream == nil {
		return nil
	}
	return c.stream.Close()
}

// Call sends a single JSON-RPC 2.0 request and waits for its matching response frame,
// transparently skipping any server-pushed notifications arriving in between.
func (c *Client) Call(ctx context.Context, method string, params any, out any) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	id := protocol.StringID(fmt.Sprintf("peer-%d", c.nextID.Add(1)))
	req, err := protocol.NewRequest(id, method, params)
	if err != nil {
		return fmt.Errorf("peercli: marshal %s request: %w", method, err)
	}
	rawReq, err := json.Marshal(req)
	if err != nil {
		return fmt.Errorf("peercli: encode %s request: %w", method, err)
	}

	if err := c.stream.WriteFrame(ctx, rawReq); err != nil {
		return fmt.Errorf("peercli: send %s request: %w", method, err)
	}

	wantKey := id.String()
	for {
		rawResp, err := c.stream.ReadFrame(ctx)
		if err != nil {
			return fmt.Errorf("peercli: read %s response: %w", method, err)
		}
		trimmed := bytes.TrimSpace(rawResp)
		if len(trimmed) == 0 {
			continue
		}

		var env inboundFrame
		if err := json.Unmarshal(trimmed, &env); err != nil {
			return protocol.NewRPCError(
				protocol.CodeParseError,
				protocol.ErrParseError,
				fmt.Sprintf("invalid JSON-RPC response for %s: %v", method, err),
				nil,
			)
		}

		// Skip unsolicited server notifications (e.g. daemon.heartbeat, harnesses.updated, events.push).
		if env.Method != "" || env.ID.IsZero() {
			continue
		}
		if env.ID.String() != wantKey {
			continue
		}
		if env.Error != nil {
			return env.Error
		}
		if out != nil && len(env.Result) > 0 {
			resBytes := bytes.TrimSpace(env.Result)
			if len(resBytes) > 0 && !bytes.Equal(resBytes, []byte("null")) {
				if err := json.Unmarshal(resBytes, out); err != nil {
					return fmt.Errorf("peercli: decode %s response: %w", method, err)
				}
			}
		}
		return nil
	}
}

// List invokes `peer.list`.
func (c *Client) List(ctx context.Context, params protocol.PeerListParams) (protocol.PeerListResult, error) {
	if params.ProjectID == "" {
		params.ProjectID = c.creds.ProjectID
	}
	if params.CallerSessionID == "" {
		params.CallerSessionID = c.creds.SessionID
	}
	callCtx, cancel := withDefaultTimeout(ctx, defaultRPCTimeout)
	defer cancel()
	var res protocol.PeerListResult
	err := c.Call(callCtx, protocol.MethodPeerList, params, &res)
	return res, err
}

// Digest invokes `peer.digest`.
func (c *Client) Digest(ctx context.Context, params protocol.PeerDigestParams) (protocol.PeerDigestResult, error) {
	if params.CallerSessionID == "" {
		params.CallerSessionID = c.creds.SessionID
	}
	callCtx, cancel := withDefaultTimeout(ctx, defaultRPCTimeout)
	defer cancel()
	var res protocol.PeerDigestResult
	err := c.Call(callCtx, protocol.MethodPeerDigest, params, &res)
	return res, err
}

// Diff invokes `peer.diff`.
func (c *Client) Diff(ctx context.Context, params protocol.PeerDiffParams) (protocol.PeerDiffResult, error) {
	if params.CallerSessionID == "" {
		params.CallerSessionID = c.creds.SessionID
	}
	callCtx, cancel := withDefaultTimeout(ctx, defaultRPCTimeout)
	defer cancel()
	var res protocol.PeerDiffResult
	err := c.Call(callCtx, protocol.MethodPeerDiff, params, &res)
	return res, err
}

// Send invokes `peer.send`.
func (c *Client) Send(ctx context.Context, params protocol.PeerSendParams) (protocol.PeerSendResult, error) {
	if params.ProjectID == "" {
		params.ProjectID = c.creds.ProjectID
	}
	if params.FromSessionID == "" {
		params.FromSessionID = c.creds.SessionID
	}
	callCtx, cancel := withDefaultTimeout(ctx, defaultRPCTimeout)
	defer cancel()
	var res protocol.PeerSendResult
	err := c.Call(callCtx, protocol.MethodPeerSend, params, &res)
	return res, err
}

// Messages invokes `peer.messages`.
func (c *Client) Messages(ctx context.Context, params protocol.PeerMessagesParams) (protocol.PeerMessagesResult, error) {
	if params.ProjectID == "" {
		params.ProjectID = c.creds.ProjectID
	}
	if params.SessionID == "" {
		params.SessionID = c.creds.SessionID
	}
	callCtx, cancel := withDefaultTimeout(ctx, defaultRPCTimeout)
	defer cancel()
	var res protocol.PeerMessagesResult
	err := c.Call(callCtx, protocol.MethodPeerMessages, params, &res)
	return res, err
}

// Wait invokes `peer.wait`.
func (c *Client) Wait(ctx context.Context, params protocol.PeerWaitParams) (protocol.PeerWaitResult, error) {
	if params.CallerSessionID == "" {
		params.CallerSessionID = c.creds.SessionID
	}
	waitDur := defaultWaitTimeout
	if params.TimeoutMS > 0 {
		waitDur = time.Duration(params.TimeoutMS) * time.Millisecond
	} else {
		params.TimeoutMS = int(waitDur.Milliseconds())
	}
	callCtx, cancel := withDefaultTimeout(ctx, waitDur+waitContextHeadroom)
	defer cancel()
	var res protocol.PeerWaitResult
	err := c.Call(callCtx, protocol.MethodPeerWait, params, &res)
	return res, err
}

// Watch invokes `peer.watch` to arm or cancel a one-shot async wakeup trigger.
func (c *Client) Watch(ctx context.Context, params protocol.PeerWatchParams) (protocol.PeerWatchResult, error) {
	if params.CallerSessionID == "" {
		params.CallerSessionID = c.creds.SessionID
	}
	callCtx, cancel := withDefaultTimeout(ctx, defaultRPCTimeout)
	defer cancel()
	var res protocol.PeerWatchResult
	err := c.Call(callCtx, protocol.MethodPeerWatch, params, &res)
	return res, err
}

// Claim invokes `peer.claim`.
func (c *Client) Claim(ctx context.Context, params protocol.PeerClaimParams) (protocol.PeerClaimResult, error) {
	if params.ProjectID == "" {
		params.ProjectID = c.creds.ProjectID
	}
	if params.SessionID == "" {
		params.SessionID = c.creds.SessionID
	}
	callCtx, cancel := withDefaultTimeout(ctx, defaultRPCTimeout)
	defer cancel()
	var res protocol.PeerClaimResult
	err := c.Call(callCtx, protocol.MethodPeerClaim, params, &res)
	return res, err
}

// Harnesses invokes `peer.harnesses`.
func (c *Client) Harnesses(ctx context.Context, params protocol.PeerHarnessesParams) (protocol.PeerHarnessesResult, error) {
	if params.ProjectID == "" {
		params.ProjectID = c.creds.ProjectID
	}
	callCtx, cancel := withDefaultTimeout(ctx, defaultRPCTimeout)
	defer cancel()
	var res protocol.PeerHarnessesResult
	err := c.Call(callCtx, protocol.MethodPeerHarnesses, params, &res)
	return res, err
}

// Roles invokes `peer.roles`.
func (c *Client) Roles(ctx context.Context, params protocol.PeerRolesParams) (protocol.PeerRolesResult, error) {
	if params.ProjectID == "" {
		params.ProjectID = c.creds.ProjectID
	}
	callCtx, cancel := withDefaultTimeout(ctx, defaultRPCTimeout)
	defer cancel()
	var res protocol.PeerRolesResult
	err := c.Call(callCtx, protocol.MethodPeerRoles, params, &res)
	return res, err
}

// Spawn invokes `peer.spawn` using timeout (defaulting to defaultSpawnTimeout when <= 0)
// and preserving any earlier deadline already set on ctx.
func (c *Client) Spawn(ctx context.Context, params protocol.PeerSpawnParams, timeout time.Duration) (protocol.PeerSpawnResult, error) {
	if params.ProjectID == "" {
		params.ProjectID = c.creds.ProjectID
	}
	if params.FromSessionID == "" {
		params.FromSessionID = c.creds.SessionID
	}
	if timeout <= 0 {
		timeout = defaultSpawnTimeout
	}
	callCtx, cancel := withMaxTimeout(ctx, timeout)
	defer cancel()
	var res protocol.PeerSpawnResult
	err := c.Call(callCtx, protocol.MethodPeerSpawn, params, &res)
	return res, err
}

// SpawnAndWait spawns a managed child session and then blocks on `peer.wait` for the
// spawned session until the requested condition (defaulting to "idle") completes.
func (c *Client) SpawnAndWait(
	ctx context.Context,
	params protocol.PeerSpawnParams,
	spawnTimeout time.Duration,
	waitTimeout time.Duration,
	until string,
) (SpawnAndWaitResult, error) {
	spawnRes, err := c.Spawn(ctx, params, spawnTimeout)
	if err != nil {
		return SpawnAndWaitResult{}, err
	}

	if waitTimeout <= 0 {
		waitTimeout = defaultWaitTimeout
	}
	until = strings.TrimSpace(until)
	if until == "" {
		until = "idle"
	}
	callerID := strings.TrimSpace(params.FromSessionID)
	if callerID == "" {
		callerID = c.creds.SessionID
	}

	waitRes, err := c.Wait(ctx, protocol.PeerWaitParams{
		CallerSessionID: callerID,
		TargetSessionID: spawnRes.Session.ID,
		Until:           until,
		TimeoutMS:       int(waitTimeout.Milliseconds()),
	})
	if err != nil {
		return SpawnAndWaitResult{PeerSpawnResult: spawnRes}, err
	}
	return SpawnAndWaitResult{
		PeerSpawnResult: spawnRes,
		Wait:            &waitRes,
	}, nil
}

// Ask sends a PeerMsgQuestion with Wake=true and then blocks on `peer.wait`
// for a correlated reply (`ReplyToID: sendRes.Message.ID`, `Until: "reply"`).
func (c *Client) Ask(ctx context.Context, params AskParams) (AskResult, error) {
	timeout := params.Timeout
	if timeout <= 0 {
		timeout = defaultWaitTimeout
	}
	sendRes, err := c.Send(ctx, protocol.PeerSendParams{
		ProjectID:     c.creds.ProjectID,
		FromSessionID: c.creds.SessionID,
		ToSessionID:   strings.TrimSpace(params.TargetSessionID),
		Kind:          protocol.PeerMsgQuestion,
		Body:          params.Body,
		Artifacts:     params.Artifacts,
		Wake:          true,
	})
	if err != nil {
		return AskResult{}, err
	}

	waitRes, err := c.Wait(ctx, protocol.PeerWaitParams{
		CallerSessionID: c.creds.SessionID,
		TargetSessionID: strings.TrimSpace(params.TargetSessionID),
		ReplyToID:       sendRes.Message.ID,
		Until:           "reply",
		TimeoutMS:       int(timeout.Milliseconds()),
	})
	if err != nil {
		return AskResult{Sent: sendRes}, err
	}
	return AskResult{
		Sent: sendRes,
		Wait: waitRes,
	}, nil
}

func withDefaultTimeout(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, hasDeadline := ctx.Deadline(); hasDeadline {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, d)
}

func withMaxTimeout(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithTimeout(ctx, d)
}
