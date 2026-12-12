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
