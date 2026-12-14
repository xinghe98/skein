package almarelay

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestKeepAliveDefaultsAndFastRetry(t *testing.T) {
	p := NewProvider(Options{})
	if p.opts.PingInterval != 15*time.Second ||
		p.opts.PingTimeout != 6*time.Second ||
		p.opts.PingMaxMiss != 2 ||
		defaultPingFastRetry != 1*time.Second {
		t.Fatalf("unexpected almarelay default ping opts: interval=%v timeout=%v maxMiss=%d fastRetry=%v",
			p.opts.PingInterval, p.opts.PingTimeout, p.opts.PingMaxMiss, defaultPingFastRetry)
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
					return n != 1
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

		wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
		conn, _, err := websocket.Dial(ctx, wsURL, nil)
		if err != nil {
			t.Fatalf("websocket.Dial failed: %v", err)
		}
		defer conn.CloseNow()

		// Reader goroutine so coder/websocket processes incoming Pong frames.
		go func() {
			for {
				if _, _, err := conn.Read(ctx); err != nil {
					return
				}
			}
		}()

		const (
			interval  = 240 * time.Millisecond
			timeout   = 35 * time.Millisecond
			fastRetry = 25 * time.Millisecond
		)

		var deadCalled atomic.Bool
		loopCtx, loopCancel := context.WithCancel(ctx)
		loopDone := make(chan struct{})
		go func() {
			defer close(loopDone)
			runWSPingLoopWithFastRetry(loopCtx, conn, interval, timeout, fastRetry, 2, func() {
				deadCalled.Store(true)
			})
		}()

		var t1, t2, t3 time.Time
		for i, dst := range []*time.Time{&t1, &t2, &t3} {
			select {
			case ts := <-pingTimes:
				*dst = ts
			case <-time.After(2 * time.Second):
				t.Fatalf("timed out waiting for ping #%d", i+1)
			}
		}

		if deadCalled.Load() {
			t.Fatal("onDead should not be invoked when fast confirmation retry succeeds")
		}
		if retryGap := t2.Sub(t1); retryGap >= interval {
			t.Fatalf("expected fast confirmation retry gap < interval (%v), got %v", interval, retryGap)
		}
		if normalGap := t3.Sub(t2); normalGap < interval-40*time.Millisecond {
			t.Fatalf("expected ping #3 to restore normal interval (~%v), got %v", interval, normalGap)
		}

		loopCancel()
		select {
		case <-loopDone:
		case <-time.After(time.Second):
			t.Fatal("runWSPingLoopWithFastRetry leaked after cancel")
		}
	})

	t.Run("invokes onDead promptly when fast confirmation retry also misses", func(t *testing.T) {
		pingTimes := make(chan time.Time, 4)

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
				InsecureSkipVerify: true,
				OnPingReceived: func(_ context.Context, _ []byte) bool {
					pingTimes <- time.Now()
					return false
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

		wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
		conn, _, err := websocket.Dial(ctx, wsURL, nil)
		if err != nil {
			t.Fatalf("websocket.Dial failed: %v", err)
		}
		defer conn.CloseNow()

		go func() {
			for {
				if _, _, err := conn.Read(ctx); err != nil {
					return
				}
			}
		}()

		const (
			interval  = 260 * time.Millisecond
			timeout   = 35 * time.Millisecond
			fastRetry = 25 * time.Millisecond
		)

		deadCh := make(chan struct{}, 1)
		start := time.Now()
		loopDone := make(chan struct{})
		go func() {
			defer close(loopDone)
			runWSPingLoopWithFastRetry(ctx, conn, interval, timeout, fastRetry, 2, func() {
				deadCh <- struct{}{}
			})
		}()

		select {
		case <-deadCh:
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for onDead after 2 missed pings")
		}
		if elapsed := time.Since(start); elapsed >= 2*interval {
			t.Fatalf("expected fast confirmation close well before 2*interval (%v), took %v", 2*interval, elapsed)
		}

		t1 := <-pingTimes
		t2 := <-pingTimes
		if retryGap := t2.Sub(t1); retryGap >= interval {
			t.Fatalf("expected fast confirmation retry gap < interval (%v), got %v", interval, retryGap)
		}

		select {
		case <-loopDone:
		case <-time.After(time.Second):
			t.Fatal("runWSPingLoopWithFastRetry did not exit after onDead")
		}
	})
}
