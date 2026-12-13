package mobile

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

// CheckAppUpdateJSON queries available hosted client builds on hostID for target
// (e.g. "android" or "" for all targets), updates projected host state, and returns
// the serialized protocol.AppUpdateCheckResult JSON.
func (b *Bridge) CheckAppUpdateJSON(
	hostID, target string,
	currentVersionCode int64,
	currentVersionName string,
) (_ string, err error) {
	defer recoverErr(&err, "Bridge.CheckAppUpdateJSON")
	ctx, cancel := b.rpcContext()
	defer cancel()
	res, err := b.pool.CheckAppUpdate(ctx, hostID, protocol.AppUpdateCheckParams{
		Target:             target,
		CurrentVersionCode: currentVersionCode,
		CurrentVersionName: currentVersionName,
	})
	if err != nil {
		return "", err
	}
	if res.Releases == nil {
		res.Releases = []protocol.AppUpdateRelease{}
	}
	return marshalJSONString(res)
}

// RefreshAppUpdatesJSON forces hostID to rescan its updates manifest directory,
// updates projected host state, and returns the serialized protocol.AppUpdateCheckResult JSON.
func (b *Bridge) RefreshAppUpdatesJSON(hostID string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.RefreshAppUpdatesJSON")
	ctx, cancel := b.rpcContext()
	defer cancel()
	res, err := b.pool.RefreshAppUpdates(ctx, hostID)
	if err != nil {
		return "", err
	}
	if res.Releases == nil {
		res.Releases = []protocol.AppUpdateRelease{}
	}
	return marshalJSONString(res)
}

// StartAppUpdateDownloadJSON cancels any prior in-flight update download cleanly,
// launches a background disk-streaming download via Pool.DownloadAppUpdate, and
// immediately returns the initial protocol.AppUpdateDownloadState JSON (`phase: "downloading"`).
func (b *Bridge) StartAppUpdateDownloadJSON(
	hostID, target, releaseID, destDirOrPath string,
) (_ string, err error) {
	defer recoverErr(&err, "Bridge.StartAppUpdateDownloadJSON")

	trimmedHostID := strings.TrimSpace(hostID)
	normTarget := protocol.NormalizeUpdateTarget(target)
	trimmedReleaseID := strings.TrimSpace(releaseID)
	trimmedDest := strings.TrimSpace(destDirOrPath)
	if trimmedHostID == "" || normTarget == "" || trimmedDest == "" {
		return "", protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"host_id, target, and dest_path must not be empty",
			nil,
		)
	}

	// Cancel and wait for any prior download goroutine to finish cleanly so two
	// downloads never contend on the same `.part` file.
	for {
		b.updateMu.Lock()
		if b.updateClosed || b.ctx.Err() != nil {
			b.updateMu.Unlock()
			return "", io.ErrClosedPipe
		}
		prevCancel := b.updateCancel
		prevDone := b.updateDone
		if prevDone == nil {
			break
		}
		b.updateCancel = nil
		b.updateMu.Unlock()

		if prevCancel != nil {
			prevCancel()
		}
		<-prevDone
	}

	dlCtx, dlCancel := context.WithCancel(b.ctx)
	b.updateGen++
	gen := b.updateGen
	doneCh := make(chan struct{})
	initial := protocol.AppUpdateDownloadState{
		HostID:    trimmedHostID,
		Target:    normTarget,
		ReleaseID: trimmedReleaseID,
		Phase:     protocol.UpdateDownloadPhaseDownloading,
		UpdatedAt: time.Now().UTC(),
	}
	b.updateState = initial
	b.updateCancel = dlCancel
	b.updateDone = doneCh
	b.updateWG.Add(1)
	b.updateMu.Unlock()

	go func() {
		defer b.updateWG.Done()
		defer close(doneCh)
		defer func() {
			b.updateMu.Lock()
			if b.updateGen == gen {
				b.updateCancel = nil
				b.updateDone = nil
			}
			b.updateMu.Unlock()
			dlCancel()
		}()
		defer recoverSilent("Bridge.StartAppUpdateDownloadJSON.worker")

		finalState, dlErr := b.pool.DownloadAppUpdate(
			dlCtx,
			trimmedHostID,
			normTarget,
			trimmedReleaseID,
			trimmedDest,
			func(progress protocol.AppUpdateDownloadState) {
				b.updateMu.Lock()
				if b.updateGen == gen && b.updateCancel != nil {
					b.updateState = progress
				}
				b.updateMu.Unlock()
			},
		)

		b.updateMu.Lock()
		if b.updateGen == gen {
			if finalState.Phase == "" {
				if dlErr != nil {
					if errors.Is(dlErr, context.Canceled) || dlCtx.Err() != nil {
						finalState.Phase = protocol.UpdateDownloadPhaseCancelled
					} else {
						finalState.Phase = protocol.UpdateDownloadPhaseFailed
						finalState.ErrorCode = string(protocol.ErrInternal)
						finalState.ErrorMessage = dlErr.Error()
					}
				} else {
					finalState.Phase = protocol.UpdateDownloadPhaseReady
				}
				finalState.UpdatedAt = time.Now().UTC()
			}
			// Preserve explicit user cancellation if CancelAppUpdateDownload raced with completion.
			if b.updateCancel == nil && b.updateState.Phase == protocol.UpdateDownloadPhaseCancelled {
				finalState.Phase = protocol.UpdateDownloadPhaseCancelled
				finalState.ErrorCode = ""
				finalState.ErrorMessage = ""
			}
			b.updateState = finalState
		}
		b.updateMu.Unlock()
	}()

	return marshalJSONString(initial)
}

// AppUpdateDownloadStateJSON returns the current protocol.AppUpdateDownloadState JSON
// (defaulting to `phase: "idle"` before any download has started).
func (b *Bridge) AppUpdateDownloadStateJSON() (out string) {
	defer recoverSilent("Bridge.AppUpdateDownloadStateJSON")
	b.updateMu.Lock()
	st := b.updateState
	b.updateMu.Unlock()
	if strings.TrimSpace(st.Phase) == "" {
		st.Phase = protocol.UpdateDownloadPhaseIdle
	}
	raw, err := json.Marshal(st)
	if err != nil {
		return `{"phase":"idle","downloaded_bytes":0,"total_bytes":0}`
	}
	return string(raw)
}

// CancelAppUpdateDownload cancels any active app update download cleanly and marks
// its state as `cancelled` when a download is in progress.
func (b *Bridge) CancelAppUpdateDownload() {
	defer recoverSilent("Bridge.CancelAppUpdateDownload")
	b.updateMu.Lock()
	cancel := b.updateCancel
	b.updateCancel = nil
	if cancel != nil ||
		b.updateState.Phase == protocol.UpdateDownloadPhaseDownloading ||
		b.updateState.Phase == protocol.UpdateDownloadPhaseVerifying {
		b.updateState.Phase = protocol.UpdateDownloadPhaseCancelled
		b.updateState.ErrorCode = ""
		b.updateState.ErrorMessage = ""
		b.updateState.UpdatedAt = time.Now().UTC()
	}
	b.updateMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (b *Bridge) closeAppUpdateDownload() {
	b.updateMu.Lock()
	b.updateClosed = true
	cancel := b.updateCancel
	b.updateCancel = nil
	if cancel != nil ||
		b.updateState.Phase == protocol.UpdateDownloadPhaseDownloading ||
		b.updateState.Phase == protocol.UpdateDownloadPhaseVerifying {
		b.updateState.Phase = protocol.UpdateDownloadPhaseCancelled
		b.updateState.ErrorCode = ""
		b.updateState.ErrorMessage = ""
		b.updateState.UpdatedAt = time.Now().UTC()
	}
	b.updateMu.Unlock()
	if cancel != nil {
		cancel()
	}
	b.updateWG.Wait()
}
