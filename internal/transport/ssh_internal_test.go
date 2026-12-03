package transport

import (
	"context"
	"errors"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeKeepAliveSender struct {
	sendCalls      atomic.Int32
	closeCalls     atomic.Int32
	activeInFlight atomic.Int32
	maxInFlight    atomic.Int32

	sendFn    func(call int32) error
	closeOnce sync.Once
	blockCh   chan struct{}
	unblock   bool
	probeDone chan struct{}
}

func (f *fakeKeepAliveSender) SendRequest(name string, wantReply bool, _ []byte) (bool, []byte, error) {
	if name != "keepalive@openssh.com" || !wantReply {
		return false, nil, errors.New("unexpected keepalive request")
	}
	call := f.sendCalls.Add(1)
	cur := f.activeInFlight.Add(1)
	for {
		prev := f.maxInFlight.Load()
		if cur <= prev || f.maxInFlight.CompareAndSwap(prev, cur) {
			break
		}
	}
	defer func() {
		f.activeInFlight.Add(-1)
		if f.probeDone != nil {
			select {
			case f.probeDone <- struct{}{}:
			default:
			}
		}
	}()

	if f.sendFn != nil {
		return false, nil, f.sendFn(call)
	}
	if f.blockCh != nil {
		<-f.blockCh
		return false, nil, net.ErrClosed
	}
	return true, nil, nil
}

func (f *fakeKeepAliveSender) Close() error {
	f.closeCalls.Add(1)
	if f.unblock && f.blockCh != nil {
		f.closeOnce.Do(func() { close(f.blockCh) })
	}
	return nil
}

type fakeCloseNowConn struct {
	closeNowCalls atomic.Int32
}

func (c *fakeCloseNowConn) CloseNow() error {
	c.closeNowCalls.Add(1)
	return nil
}

func TestSSHKeepAliveSingleInFlightProbeNoLeak(t *testing.T) {
	t.Run("BlockingProbeSpawnsOnlyOneGoroutineAndDisconnects", func(t *testing.T) {
		sender := &fakeKeepAliveSender{
			blockCh:   make(chan struct{}),
			unblock:   true,
			probeDone: make(chan struct{}, 4),
		}
		wsConn := &fakeCloseNowConn{}

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		loopDone := make(chan struct{})
		go func() {
			defer close(loopDone)
			keepAliveLoop(ctx, sender, wsConn, 15*time.Millisecond, 3)
		}()

		select {
		case <-loopDone:
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for keepAliveLoop to disconnect after maxMiss")
		}

		// Wait for the single blocked SendRequest goroutine to exit cleanly.
		select {
		case <-sender.probeDone:
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for in-flight SendRequest goroutine to exit (goroutine leak)")
		}

		if got := sender.sendCalls.Load(); got != 1 {
			t.Fatalf("expected exactly 1 in-flight SendRequest goroutine across maxMiss ticks, got %d", got)
		}
		if got := sender.maxInFlight.Load(); got != 1 {
			t.Fatalf("expected peak concurrent SendRequest == 1, got %d", got)
		}
		if got := sender.activeInFlight.Load(); got != 0 {
			t.Fatalf("expected 0 active SendRequest goroutines after exit, got %d", got)
		}
		if got := wsConn.closeNowCalls.Load(); got != 1 {
			t.Fatalf("expected wsConn.CloseNow called once, got %d", got)
		}
		if got := sender.closeCalls.Load(); got != 1 {
			t.Fatalf("expected sshClient.Close called once, got %d", got)
		}
	})

	t.Run("ContextCancelWhileProbeBlockedReturnsImmediatelyWithoutLeak", func(t *testing.T) {
		releaseCh := make(chan struct{})
		probeEntered := make(chan struct{})
		var enterOnce sync.Once

		sender := &fakeKeepAliveSender{
			probeDone: make(chan struct{}, 2),
			sendFn: func(int32) error {
				enterOnce.Do(func() { close(probeEntered) })
				<-releaseCh
				return nil
			},
		}
		wsConn := &fakeCloseNowConn{}

		ctx, cancel := context.WithCancel(context.Background())
		loopDone := make(chan struct{})
		go func() {
			defer close(loopDone)
			keepAliveLoop(ctx, sender, wsConn, 15*time.Millisecond, 3)
		}()

		select {
		case <-probeEntered:
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for initial probe to enter SendRequest")
		}

		cancel()
		select {
		case <-loopDone:
		case <-time.After(500 * time.Millisecond):
			t.Fatal("expected keepAliveLoop to return immediately on ctx.Done()")
		}

		if wsConn.closeNowCalls.Load() != 0 || sender.closeCalls.Load() != 0 {
			t.Fatalf("expected no forced close on ctx cancel, got wsClose=%d sshClose=%d",
				wsConn.closeNowCalls.Load(), sender.closeCalls.Load())
		}

		// Unblocking the single probe later must not block writing to the buffered channel.
		close(releaseCh)
		select {
		case <-sender.probeDone:
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for unblocked probe goroutine to exit")
		}
	})

	t.Run("SlowProbeRecoveryResetsMissed", func(t *testing.T) {
		// Probe 1 takes ~50ms (>35ms interval, <<105ms 3*interval) so 1 tick misses while inFlight != nil,
		// then returns nil and resets missed=0; subsequent fast probes keep connection alive past maxMiss ticks.
		sender := &fakeKeepAliveSender{
			sendFn: func(call int32) error {
				if call == 1 {
					time.Sleep(50 * time.Millisecond)
				}
				return nil
			},
		}
		wsConn := &fakeCloseNowConn{}

		ctx, cancel := context.WithCancel(context.Background())
		loopDone := make(chan struct{})
		go func() {
			defer close(loopDone)
			keepAliveLoop(ctx, sender, wsConn, 35*time.Millisecond, 3)
		}()

		deadline := time.Now().Add(2 * time.Second)
		for sender.sendCalls.Load() < 5 && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if sender.sendCalls.Load() < 5 {
			cancel()
			<-loopDone
			t.Fatalf("expected >=5 healthy probes after slow recovery, got %d", sender.sendCalls.Load())
		}

		cancel()
		<-loopDone

		if wsConn.closeNowCalls.Load() != 0 || sender.closeCalls.Load() != 0 {
			t.Fatalf("expected connection to stay healthy across slow recovery, got wsClose=%d sshClose=%d",
				wsConn.closeNowCalls.Load(), sender.closeCalls.Load())
		}
		if sender.maxInFlight.Load() != 1 {
			t.Fatalf("expected peak concurrent SendRequest == 1, got %d", sender.maxInFlight.Load())
		}
	})
}
