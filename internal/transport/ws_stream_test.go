package transport

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/xinghe98/skein/pkg/protocol"
)

func wsURLFromHTTP(httpURL string) string {
	return "ws" + strings.TrimPrefix(httpURL, "http")
}

func TestWSStreamKeepAliveHealthyPeer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer conn.CloseNow()
		for {
			typ, data, err := conn.Read(r.Context())
			if err != nil {
				return
			}
			if err := conn.Write(r.Context(), typ, data); err != nil {
				return
			}
		}
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	conn, _, err := websocket.Dial(ctx, wsURLFromHTTP(srv.URL), nil)
	if err != nil {
		t.Fatalf("websocket.Dial failed: %v", err)
	}

	var onCloseCalled atomic.Bool
	stream := NewWSStreamWithKeepAlive(conn, protocol.TransportWSS, 15*time.Millisecond, 80*time.Millisecond, 2, func() error {
		onCloseCalled.Store(true)
		return nil
	})
	ws := stream.(*wsStream)
	if ws.pingDone == nil {
		t.Fatal("expected ping goroutine to be started when interval > 0")
	}

	// Keep ReadFrame active so coder/websocket processes incoming Pong control frames.
	recvCh := make(chan string, 8)
	readErrCh := make(chan error, 1)
	go func() {
		for {
			frame, rErr := stream.ReadFrame(ctx)
			if rErr != nil {
				readErrCh <- rErr
				return
			}
			recvCh <- string(frame)
		}
	}()

	// Exercise multiple ping intervals while exchanging frames.
	for i := 0; i < 4; i++ {
		time.Sleep(25 * time.Millisecond)
		msg := "ping-healthy"
		if err := stream.WriteFrame(ctx, []byte(msg)); err != nil {
			t.Fatalf("WriteFrame #%d failed: %v", i, err)
		}
		select {
		case got := <-recvCh:
			if got != msg {
				t.Fatalf("echo #%d = %q, want %q", i, got, msg)
			}
		case rErr := <-readErrCh:
			t.Fatalf("ReadFrame exited unexpectedly during healthy keepalive: %v", rErr)
		case <-ctx.Done():
			t.Fatalf("timed out waiting for echo #%d", i)
		}
	}

	if err := stream.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	if !onCloseCalled.Load() {
		t.Fatal("expected onClose callback to run")
	}
	select {
	case <-ws.pingDone:
	case <-time.After(time.Second):
		t.Fatal("ping goroutine leaked after Close")
	}
}

func TestWSStreamKeepAliveClosesOnStalledPeer(t *testing.T) {
	releasePeer := make(chan struct{})
	defer close(releasePeer)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer conn.CloseNow()
		// Intentionally stall without calling conn.Read so Pong frames are never sent.
		<-releasePeer
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	conn, _, err := websocket.Dial(ctx, wsURLFromHTTP(srv.URL), nil)
	if err != nil {
		t.Fatalf("websocket.Dial failed: %v", err)
	}

	var onCloseCalled atomic.Bool
	stream := NewWSStreamWithKeepAlive(conn, protocol.TransportWSS, 15*time.Millisecond, 25*time.Millisecond, 2, func() error {
		onCloseCalled.Store(true)
		return nil
	})
	ws := stream.(*wsStream)

	readErrCh := make(chan error, 1)
	go func() {
		_, rErr := stream.ReadFrame(ctx)
		readErrCh <- rErr
	}()

	select {
	case rErr := <-readErrCh:
		if rErr == nil {
			t.Fatal("expected ReadFrame to return an error after missed pings")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for stalled WSS stream to close after missed pings")
	}

	select {
	case <-ws.pingDone:
	case <-time.After(time.Second):
		t.Fatal("ping goroutine did not exit after force-closing stalled stream")
	}

	if err := stream.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	if !onCloseCalled.Load() {
		t.Fatal("expected onClose callback to run on Close")
	}
}

func TestNewWSStreamKeepAlivePolicyByMode(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer conn.CloseNow()
		for {
			if _, _, err := conn.Read(r.Context()); err != nil {
				return
			}
		}
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	localConn, _, err := websocket.Dial(ctx, wsURLFromHTTP(srv.URL), nil)
	if err != nil {
		t.Fatalf("dial local failed: %v", err)
	}
	localStream := NewWSStream(localConn, protocol.TransportLocal, nil)
	if localStream.(*wsStream).pingDone != nil {
		t.Fatal("expected TransportLocal stream to disable WS ping keepalive")
	}
	_ = localStream.Close()

	wssConn, _, err := websocket.Dial(ctx, wsURLFromHTTP(srv.URL), nil)
	if err != nil {
		t.Fatalf("dial wss failed: %v", err)
	}
	wssStream := NewWSStream(wssConn, protocol.TransportWSS, nil)
	wssWS := wssStream.(*wsStream)
	if wssWS.pingDone == nil {
		t.Fatal("expected TransportWSS stream to start WS ping keepalive")
	}
	if err := wssStream.Close(); err != nil {
		t.Fatalf("Close wssStream failed: %v", err)
	}
	select {
	case <-wssWS.pingDone:
	case <-time.After(time.Second):
		t.Fatal("TransportWSS ping goroutine leaked after Close")
	}
}

func TestWSStreamKeepAliveFastRetryAndRecovery(t *testing.T) {
	if defaultWSPingInterval != 10*time.Second ||
		defaultWSPingTimeout != 5*time.Second ||
		defaultWSPingMaxMiss != 2 ||
		defaultWSPingFastRetry != 1*time.Second {
		t.Fatalf("unexpected default WS ping constants: interval=%v timeout=%v maxMiss=%d fastRetry=%v",
			defaultWSPingInterval, defaultWSPingTimeout, defaultWSPingMaxMiss, defaultWSPingFastRetry)
	}

	t.Run("recovers after single missed ping via fast retry then restores normal interval", func(t *testing.T) {
		pingTimes := make(chan time.Time, 8)
		var pingSeq atomic.Int32

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
				InsecureSkipVerify: true,
				OnPingReceived: func(_ context.Context, _ []byte) bool {
					n := pingSeq.Add(1)
					pingTimes <- time.Now()
					// Drop Pong ONLY on the 1st ping to simulate transient VPN packet loss.
					return n != 1
				},
			})
			if err != nil {
				return
			}
			defer conn.CloseNow()
			for {
				typ, data, err := conn.Read(r.Context())
				if err != nil {
					return
				}
				if err := conn.Write(r.Context(), typ, data); err != nil {
					return
				}
			}
		}))
		defer srv.Close()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		conn, _, err := websocket.Dial(ctx, wsURLFromHTTP(srv.URL), nil)
		if err != nil {
			t.Fatalf("websocket.Dial failed: %v", err)
		}

		const (
			interval  = 240 * time.Millisecond
			timeout   = 35 * time.Millisecond
			fastRetry = 25 * time.Millisecond
		)
		stream := newWSStreamWithKeepAlive(conn, protocol.TransportWSS, interval, timeout, fastRetry, 2, nil)
		ws := stream.(*wsStream)
		defer func() { _ = stream.Close() }()

		recvCh := make(chan string, 4)
		readErrCh := make(chan error, 1)
		go func() {
			for {
				frame, rErr := stream.ReadFrame(ctx)
				if rErr != nil {
					readErrCh <- rErr
					return
				}
				recvCh <- string(frame)
			}
		}()

		var t1, t2, t3 time.Time
		for i, dst := range []*time.Time{&t1, &t2, &t3} {
			select {
			case ts := <-pingTimes:
				*dst = ts
			case rErr := <-readErrCh:
				t.Fatalf("stream closed unexpectedly before ping #%d: %v", i+1, rErr)
			case <-time.After(2 * time.Second):
				t.Fatalf("timed out waiting for ping #%d", i+1)
			}
		}

		retryGap := t2.Sub(t1)
		if retryGap >= interval {
			t.Fatalf("expected fast confirmation retry gap < interval (%v), got %v", interval, retryGap)
		}
		normalGap := t3.Sub(t2)
		if normalGap < interval-40*time.Millisecond {
			t.Fatalf("expected ping #3 to restore normal interval (~%v), got %v", interval, normalGap)
		}

		// Verify connection remains fully healthy after recovering from the 1st miss.
		if err := stream.WriteFrame(ctx, []byte("recovered-ok")); err != nil {
			t.Fatalf("WriteFrame after recovery failed: %v", err)
		}
		select {
		case got := <-recvCh:
			if got != "recovered-ok" {
				t.Fatalf("echo after recovery = %q, want recovered-ok", got)
			}
		case rErr := <-readErrCh:
			t.Fatalf("ReadFrame failed after recovery: %v", rErr)
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for echo after recovery")
		}

		if err := stream.Close(); err != nil {
			t.Fatalf("Close failed: %v", err)
		}
		select {
		case <-ws.pingDone:
		case <-time.After(time.Second):
			t.Fatal("ping goroutine leaked after Close")
		}
	})

	t.Run("closes promptly when fast confirmation retry also misses", func(t *testing.T) {
		pingTimes := make(chan time.Time, 4)

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
				InsecureSkipVerify: true,
				OnPingReceived: func(_ context.Context, _ []byte) bool {
					pingTimes <- time.Now()
					return false // Never send Pong.
				},
			})
			if err != nil {
				return
			}
			defer conn.CloseNow()
			for {
				if _, _, err := conn.Read(r.Context()); err != nil {
					return
				}
			}
		}))
		defer srv.Close()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		conn, _, err := websocket.Dial(ctx, wsURLFromHTTP(srv.URL), nil)
		if err != nil {
			t.Fatalf("websocket.Dial failed: %v", err)
		}

		const (
			interval  = 260 * time.Millisecond
			timeout   = 35 * time.Millisecond
			fastRetry = 25 * time.Millisecond
		)
		start := time.Now()
		stream := newWSStreamWithKeepAlive(conn, protocol.TransportWSS, interval, timeout, fastRetry, 2, nil)
		ws := stream.(*wsStream)
		defer func() { _ = stream.Close() }()

		readErrCh := make(chan error, 1)
		go func() {
			_, rErr := stream.ReadFrame(ctx)
			readErrCh <- rErr
		}()

		select {
		case rErr := <-readErrCh:
			if rErr == nil {
				t.Fatal("expected ReadFrame error after 2 consecutive missed pings")
			}
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for stream close on missed pings")
		}

		elapsed := time.Since(start)
		// Without fast retry, 2 misses would take >= 2*interval + 2*timeout (~590ms).
		if elapsed >= 2*interval {
			t.Fatalf("expected fast confirmation close well before 2*interval (%v), took %v", 2*interval, elapsed)
		}

		var t1, t2 time.Time
		select {
		case t1 = <-pingTimes:
		default:
			t.Fatal("expected ping #1 to arrive")
		}
		select {
		case t2 = <-pingTimes:
		default:
			t.Fatal("expected ping #2 fast retry to arrive")
		}
		if retryGap := t2.Sub(t1); retryGap >= interval {
			t.Fatalf("expected fast confirmation retry gap < interval (%v), got %v", interval, retryGap)
		}

		select {
		case <-ws.pingDone:
		case <-time.After(time.Second):
			t.Fatal("ping goroutine did not exit after force-closing stream")
		}
	})
}
