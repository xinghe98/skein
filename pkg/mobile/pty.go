package mobile

import (
	"encoding/json"
	"errors"
	"io"
	"strings"

	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

const ptyReadBufferSize = 8192

// PTYListener receives streamed terminal output chunks and close notifications
// from remote PTY sessions opened over any of the four skein transport channels
// (Local, SSH, Direct WSS, E2EE Relay).
type PTYListener interface {
	OnPTYOutput(ptyID string, data []byte)
	OnPTYClosed(ptyID string, errMsg string)
}

// SetPTYListener installs or clears an optional PTYListener on Bridge.
func (b *Bridge) SetPTYListener(listener PTYListener) {
	defer recoverSilent("Bridge.SetPTYListener")
	b.mu.Lock()
	b.ptyListener = listener
	b.mu.Unlock()
}

// OpenPTYJSON unmarshals a protocol.PTYOpenParams JSON payload, opens a remote PTY
// stream on hostID, starts a background reader forwarding chunks to PTYListener,
// and returns `{"pty_id":"..."}`.
func (b *Bridge) OpenPTYJSON(hostID, paramsJSON string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.OpenPTYJSON")
	var params protocol.PTYOpenParams
	if err := json.Unmarshal([]byte(paramsJSON), &params); err != nil {
		return "", err
	}

	ctx, cancel := b.rpcContext()
	defer cancel()

	ptyConn, err := b.pool.OpenPTY(ctx, hostID, params)
	if err != nil {
		return "", err
	}
	ptyID := strings.TrimSpace(ptyConn.PTYID())
	if ptyID == "" {
		_ = ptyConn.Close()
		return "", errors.New("mobile: opened pty returned empty pty_id")
	}

	b.ptyMu.Lock()
	if b.ptysClosed {
		b.ptyMu.Unlock()
		_ = ptyConn.Close()
		return "", io.ErrClosedPipe
	}
	if prev, exists := b.ptys[ptyID]; exists && prev != nil {
		_ = prev.Close()
	}
	b.ptys[ptyID] = ptyConn
	b.ptyWG.Add(1)
	b.ptyMu.Unlock()

	go b.readPTYLoop(ptyID, ptyConn)

	return marshalJSONString(map[string]string{"pty_id": ptyID})
}

// WritePTY writes raw terminal input bytes to an active PTY session opened by Bridge.
func (b *Bridge) WritePTY(ptyID string, data []byte) (err error) {
	defer recoverErr(&err, "Bridge.WritePTY")
	ptyConn, ok := b.lookupPTY(ptyID)
	if !ok {
		return protocol.NewRPCError(
			protocol.CodeNotFound,
			protocol.ErrInvalidParams,
			"unknown pty_id",
			map[string]any{"pty_id": ptyID},
		)
	}
	if len(data) == 0 {
		return nil
	}
	_, err = ptyConn.Write(data)
	return err
}

// ResizePTY updates the remote PTY terminal dimensions for ptyID.
func (b *Bridge) ResizePTY(ptyID string, cols, rows int) (err error) {
	defer recoverErr(&err, "Bridge.ResizePTY")
	if cols <= 0 || rows <= 0 || cols > 65535 || rows > 65535 {
		return protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"invalid PTY dimensions",
			map[string]any{"cols": cols, "rows": rows},
		)
	}
	ptyConn, ok := b.lookupPTY(ptyID)
	if !ok {
		return protocol.NewRPCError(
			protocol.CodeNotFound,
			protocol.ErrInvalidParams,
			"unknown pty_id",
			map[string]any{"pty_id": ptyID},
		)
	}
	return ptyConn.Resize(uint16(cols), uint16(rows))
}

// ClosePTY closes and unregisters an active PTY session by ptyID.
func (b *Bridge) ClosePTY(ptyID string) (err error) {
	defer recoverErr(&err, "Bridge.ClosePTY")
	trimmed := strings.TrimSpace(ptyID)
	b.ptyMu.Lock()
	ptyConn, ok := b.ptys[trimmed]
	if ok {
		delete(b.ptys, trimmed)
	}
	b.ptyMu.Unlock()

	if !ok || ptyConn == nil {
		return protocol.NewRPCError(
			protocol.CodeNotFound,
			protocol.ErrInvalidParams,
			"unknown pty_id",
			map[string]any{"pty_id": ptyID},
		)
	}
	return ptyConn.Close()
}

func (b *Bridge) lookupPTY(ptyID string) (*client.PTYConn, bool) {
	trimmed := strings.TrimSpace(ptyID)
	b.ptyMu.Lock()
	defer b.ptyMu.Unlock()
	ptyConn, ok := b.ptys[trimmed]
	return ptyConn, ok && ptyConn != nil
}

func (b *Bridge) readPTYLoop(ptyID string, ptyConn *client.PTYConn) {
	defer b.ptyWG.Done()
	defer recoverSilent("Bridge.readPTYLoop")
	defer func() { _ = ptyConn.Close() }()

	buf := make([]byte, ptyReadBufferSize)
	var errMsg string
	for {
		n, err := ptyConn.Read(buf)
		if n > 0 {
			chunk := make([]byte, n)
			copy(chunk, buf[:n])
			b.mu.RLock()
			listener := b.ptyListener
			b.mu.RUnlock()
			if listener != nil {
				callRecoverSilent("PTYListener.OnPTYOutput", func() {
					listener.OnPTYOutput(ptyID, chunk)
				})
			}
		}
		if err != nil {
			if ptyConn.ConsumeOverflow() {
				errMsg = "pty output overflow, stream reset"
			} else if !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrClosedPipe) {
				errMsg = err.Error()
			}
			break
		}
		if ptyConn.ConsumeOverflow() {
			errMsg = "pty output overflow, stream reset"
			break
		}
	}

	b.ptyMu.Lock()
	if cur, ok := b.ptys[ptyID]; ok && cur == ptyConn {
		delete(b.ptys, ptyID)
	}
	b.ptyMu.Unlock()

	_ = ptyConn.Close()

	b.mu.RLock()
	listener := b.ptyListener
	b.mu.RUnlock()
	if listener != nil {
		callRecoverSilent("PTYListener.OnPTYClosed", func() {
			listener.OnPTYClosed(ptyID, errMsg)
		})
	}
}

func (b *Bridge) closeAllPTYs() error {
	b.ptyMu.Lock()
	b.ptysClosed = true
	active := make([]*client.PTYConn, 0, len(b.ptys))
	for _, ptyConn := range b.ptys {
		if ptyConn != nil {
			active = append(active, ptyConn)
		}
	}
	clear(b.ptys)
	b.ptyMu.Unlock()

	var errs []error
	for _, ptyConn := range active {
		if err := ptyConn.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	b.ptyWG.Wait()
	return errors.Join(errs...)
}
