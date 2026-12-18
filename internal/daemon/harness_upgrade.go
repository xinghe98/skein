package daemon

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	defaultHarnessUpgradeTimeout      = 10 * time.Minute
	defaultHarnessCheckCooldown       = 30 * time.Second
	defaultHarnessUpgradeNotifyPeriod = 250 * time.Millisecond
)

type harnessUpgradeRunnerFn func(ctx context.Context, plan adapter.HarnessUpgradePlan, onChunk func(chunk string)) error

type harnessUpgradeEntry struct {
	state      protocol.HarnessUpgradeState
	cancelFunc context.CancelFunc
}

// HarnessUpgradeManager coordinates update checks, safe in-place upgrades, streaming bounded
// output logs, cancellation, and post-upgrade re-probing / model catalog refresh for the
// 5 structured harnesses on a skeind host.
type HarnessUpgradeManager struct {
	hostID          string
	orch            *Orchestrator
	upgradeCommands map[string][]string
	onUpdated       func(protocol.HarnessUpgradeUpdatedPayload)
	nowFn           func() time.Time
	runnerFn        harnessUpgradeRunnerFn

	mu      sync.Mutex
	entries map[protocol.HarnessKind]*harnessUpgradeEntry
	bgCtx   context.Context
	bgCancel context.CancelFunc
	bgWG    sync.WaitGroup
}

// NewHarnessUpgradeManager constructs a HarnessUpgradeManager attached to orch.
func NewHarnessUpgradeManager(
	hostID string,
	orch *Orchestrator,
	upgradeCommands map[string][]string,
	onUpdated func(protocol.HarnessUpgradeUpdatedPayload),
) *HarnessUpgradeManager {
	bgCtx, bgCancel := context.WithCancel(context.Background())
	normCmds := make(map[string][]string, len(upgradeCommands))
	for k, cmd := range upgradeCommands {
		nk := strings.ToLower(strings.TrimSpace(k))
		if nk == "" || len(cmd) == 0 {
			continue
		}
		normCmds[nk] = slices.Clone(cmd)
	}
	mgr := &HarnessUpgradeManager{
		hostID:          strings.TrimSpace(hostID),
		orch:            orch,
		upgradeCommands: normCmds,
		onUpdated:       onUpdated,
		nowFn:           func() time.Time { return time.Now().UTC() },
		entries:         make(map[protocol.HarnessKind]*harnessUpgradeEntry),
		bgCtx:           bgCtx,
		bgCancel:        bgCancel,
	}
	mgr.runnerFn = mgr.runUpgradeProcess
	return mgr
}

// Close cancels all in-flight harness checks and upgrades and waits for goroutines to exit.
func (m *HarnessUpgradeManager) Close() {
	if m == nil {
		return
	}
	m.bgCancel()
	m.mu.Lock()
	for _, e := range m.entries {
		if e != nil && e.cancelFunc != nil {
			e.cancelFunc()
		}
	}
	m.mu.Unlock()
	m.bgWG.Wait()
}

func (m *HarnessUpgradeManager) now() time.Time {
	if m != nil && m.nowFn != nil {
		return m.nowFn()
	}
	return time.Now().UTC()
}

func (m *HarnessUpgradeManager) customCommandFor(kind protocol.HarnessKind) []string {
	if len(m.upgradeCommands) == 0 {
		return nil
	}
	key := strings.ToLower(strings.TrimSpace(string(kind)))
	if cmd := m.upgradeCommands[key]; len(cmd) > 0 {
		return slices.Clone(cmd)
	}
	for _, alias := range protocol.HarnessAliases(kind) {
		if cmd := m.upgradeCommands[alias]; len(cmd) > 0 {
			return slices.Clone(cmd)
		}
	}
	return nil
}

func (m *HarnessUpgradeManager) allManagedKinds() []protocol.HarnessKind {
	if m != nil && m.orch != nil {
		return m.orch.StructuredHarnessKinds()
	}
	return protocol.CanonicalStructuredHarnesses()
}

func (m *HarnessUpgradeManager) targetKinds(requested protocol.HarnessKind) ([]protocol.HarnessKind, error) {
	trimmed := protocol.NormalizeHarnessKind(string(requested))
	if trimmed != "" {
		if !protocol.IsStructuredHarness(trimmed) {
			if m == nil || m.orch == nil {
				return nil, protocol.NewRPCError(
					protocol.CodeInvalidParams,
					protocol.ErrInvalidParams,
					fmt.Sprintf("unsupported harness kind %q for upgrade", requested),
					map[string]any{"harness": string(requested)},
				)
			}
			if _, ok := m.orch.DriverForHarness(trimmed); !ok || trimmed == protocol.HarnessPTY {
				return nil, protocol.NewRPCError(
					protocol.CodeInvalidParams,
					protocol.ErrInvalidParams,
					fmt.Sprintf("unsupported harness kind %q for upgrade", requested),
					map[string]any{"harness": string(requested)},
				)
			}
		}
		return []protocol.HarnessKind{trimmed}, nil
	}
	return m.allManagedKinds(), nil
}

func (m *HarnessUpgradeManager) probeInfoByKind(ctx context.Context) map[protocol.HarnessKind]protocol.HarnessInfo {
	infos := m.orch.ProbeAllFast(ctx)
	byKind := make(map[protocol.HarnessKind]protocol.HarnessInfo, len(infos))
	for _, info := range infos {
		byKind[info.Kind] = info
	}
	return byKind
}

func (m *HarnessUpgradeManager) refreshEntryMetadataLocked(ctx context.Context, kind protocol.HarnessKind, probed map[protocol.HarnessKind]protocol.HarnessInfo) *harnessUpgradeEntry {
	e := m.entries[kind]
	if e == nil {
		e = &harnessUpgradeEntry{
			state: protocol.HarnessUpgradeState{
				Kind:        kind,
				Phase:       protocol.HarnessUpgradePhaseIdle,
				CheckStatus: protocol.HarnessUpdateCheckUnknown,
				UpdatedAt:   m.now(),
			},
		}
		m.entries[kind] = e
	}

	info, hasInfo := probed[kind]
	if hasInfo {
		e.state.CurrentVersion = strings.TrimSpace(info.Version)
	}
	e.state.ActiveSessions = m.orch.ActiveSessionCountForHarness(kind)

	drv, ok := m.orch.DriverForHarness(kind)
	if !ok {
		e.state.SupportsCheck = false
		e.state.SupportsUpgrade = false
		if !protocol.IsHarnessUpgradeActive(e.state.Phase) {
			e.state.Phase = protocol.HarnessUpgradePhaseUnsupported
		}
		return e
	}

	upgrader, ok := drv.(adapter.HarnessUpgrader)
	if !ok {
		e.state.SupportsCheck = false
		e.state.SupportsUpgrade = false
		if !protocol.IsHarnessUpgradeActive(e.state.Phase) {
			e.state.Phase = protocol.HarnessUpgradePhaseUnsupported
		}
		return e
	}

	plan, planErr := upgrader.ResolveUpgradePlan(ctx, m.customCommandFor(kind))
	e.state.SupportsCheck = plan.SupportsCheck
	e.state.SupportsUpgrade = plan.SupportsUpgrade && planErr == nil
	e.state.Method = plan.Method
	e.state.CommandPreview = plan.CommandPreview
	if !plan.SupportsCheck && e.state.CheckStatus == protocol.HarnessUpdateCheckUnknown {
		e.state.CheckStatus = protocol.HarnessUpdateCheckUnsupported
	}
	if planErr != nil && !hasInfo {
		e.state.SupportsUpgrade = false
	}
	if hasInfo && !info.Available && len(m.customCommandFor(kind)) == 0 {
		e.state.SupportsUpgrade = false
		e.state.SupportsCheck = false
	}
	return e
}

func (m *HarnessUpgradeManager) snapshotStatesLocked(kinds []protocol.HarnessKind) []protocol.HarnessUpgradeState {
	out := make([]protocol.HarnessUpgradeState, 0, len(kinds))
	for _, k := range kinds {
		if e := m.entries[k]; e != nil {
			out = append(out, cloneHarnessUpgradeState(e.state))
		}
	}
	return out
}

func (m *HarnessUpgradeManager) emitBroadcast(states []protocol.HarnessUpgradeState) {
	if m == nil || m.onUpdated == nil {
		return
	}
	m.onUpdated(protocol.HarnessUpgradeUpdatedPayload{
		HostID:    m.hostID,
		States:    states,
		UpdatedAt: m.now(),
	})
}

// Status returns the current upgrade/check states for the requested harness or all 5 structured harnesses.
func (m *HarnessUpgradeManager) Status(ctx context.Context, requested protocol.HarnessKind) (protocol.HarnessUpgradeResult, error) {
	kinds, err := m.targetKinds(requested)
	if err != nil {
		return protocol.HarnessUpgradeResult{}, err
	}
	probed := m.probeInfoByKind(ctx)

	m.mu.Lock()
	for _, k := range m.allManagedKinds() {
		m.refreshEntryMetadataLocked(ctx, k, probed)
	}
	states := m.snapshotStatesLocked(kinds)
	m.mu.Unlock()

	return protocol.HarnessUpgradeResult{
		HostID:    m.hostID,
		States:    states,
		UpdatedAt: m.now(),
	}, nil
}

// CheckUpdates checks for newer versions of the requested harness or all available structured harnesses.
func (m *HarnessUpgradeManager) CheckUpdates(ctx context.Context, requested protocol.HarnessKind, force bool) (protocol.HarnessUpgradeResult, error) {
	kinds, err := m.targetKinds(requested)
	if err != nil {
		return protocol.HarnessUpgradeResult{}, err
	}
	probed := m.probeInfoByKind(ctx)
	now := m.now()

	var toCheck []protocol.HarnessKind
	m.mu.Lock()
	for _, k := range m.allManagedKinds() {
		m.refreshEntryMetadataLocked(ctx, k, probed)
	}
	for _, k := range kinds {
		e := m.entries[k]
		if e == nil || protocol.IsHarnessUpgradeActive(e.state.Phase) {
			continue
		}
		if !e.state.SupportsCheck {
			e.state.CheckStatus = protocol.HarnessUpdateCheckUnsupported
			checkedAt := now
			e.state.CheckedAt = &checkedAt
			e.state.UpdatedAt = now
			continue
		}
		if !force && e.state.CheckedAt != nil && now.Sub(*e.state.CheckedAt) < defaultHarnessCheckCooldown &&
			e.state.CheckStatus != protocol.HarnessUpdateCheckUnknown &&
			e.state.CheckStatus != protocol.HarnessUpdateCheckError {
			continue
		}
		e.state.Phase = protocol.HarnessUpgradePhaseChecking
		e.state.ErrorCode = ""
		e.state.ErrorMessage = ""
		e.state.UpdatedAt = now
		toCheck = append(toCheck, k)
	}
	initialBroadcast := m.snapshotStatesLocked(m.allManagedKinds())
	m.mu.Unlock()

	if len(toCheck) > 0 {
		m.emitBroadcast(initialBroadcast)
	}

	var wg sync.WaitGroup
	for _, kind := range toCheck {
		kind := kind
		drv, ok := m.orch.DriverForHarness(kind)
		if !ok {
			continue
		}
		upgrader, ok := drv.(adapter.HarnessUpgrader)
		if !ok {
			continue
		}
		currentVer := strings.TrimSpace(probed[kind].Version)
		customCmd := m.customCommandFor(kind)

		wg.Add(1)
		go func() {
			defer wg.Done()
			res, checkErr := upgrader.CheckForUpdate(ctx, currentVer, customCmd)
			ts := m.now()

			m.mu.Lock()
			e := m.entries[kind]
			if e != nil && e.state.Phase == protocol.HarnessUpgradePhaseChecking {
				e.state.Phase = protocol.HarnessUpgradePhaseIdle
				e.state.CheckedAt = &ts
				e.state.UpdatedAt = ts
				if res.Status != "" {
					e.state.CheckStatus = res.Status
				} else if checkErr != nil {
					e.state.CheckStatus = protocol.HarnessUpdateCheckError
				} else {
					e.state.CheckStatus = protocol.HarnessUpdateCheckUnknown
				}
				if res.LatestVersion != "" {
					e.state.LatestVersion = res.LatestVersion
				}
				if res.OutputTail != "" {
					e.state.OutputTail = trimTailUTF8(res.OutputTail, protocol.HarnessUpgradeOutputMaxBytes)
				}
				if checkErr != nil && e.state.CheckStatus == protocol.HarnessUpdateCheckError {
					e.state.ErrorMessage = checkErr.Error()
				} else if res.Message != "" && e.state.CheckStatus == protocol.HarnessUpdateCheckUnsupported {
					e.state.ErrorMessage = res.Message
				}
			}
			snap := m.snapshotStatesLocked(m.allManagedKinds())
			m.mu.Unlock()

			m.emitBroadcast(snap)
		}()
	}
	wg.Wait()

	m.mu.Lock()
	finalStates := m.snapshotStatesLocked(kinds)
	m.mu.Unlock()

	return protocol.HarnessUpgradeResult{
		HostID:    m.hostID,
		States:    finalStates,
		UpdatedAt: m.now(),
	}, nil
}

// StartUpgrade begins upgrading a single harness (or all upgradable harnesses when requested == "").
// If any targeted harness has active sessions and force == false, it returns ErrHarnessUpgradeBusySessions
// without modifying state so clients can present a confirmation dialog.
func (m *HarnessUpgradeManager) StartUpgrade(ctx context.Context, requested protocol.HarnessKind, force bool) (protocol.HarnessUpgradeResult, error) {
	kinds, err := m.targetKinds(requested)
	if err != nil {
		return protocol.HarnessUpgradeResult{}, err
	}
	singleTarget := strings.TrimSpace(string(requested)) != ""
	probed := m.probeInfoByKind(ctx)
	now := m.now()

	type launchItem struct {
		kind    protocol.HarnessKind
		plan    adapter.HarnessUpgradePlan
		prevVer string
		runCtx  context.Context
	}
	var launches []launchItem

	m.mu.Lock()
	for _, k := range m.allManagedKinds() {
		m.refreshEntryMetadataLocked(ctx, k, probed)
	}

	// Pre-validate all target kinds before mutating any state so Upgrade All is atomic against busy checks.
	for _, k := range kinds {
		e := m.entries[k]
		if e == nil {
			continue
		}
		if e.state.Phase == protocol.HarnessUpgradePhaseUpgrading {
			if singleTarget {
				m.mu.Unlock()
				return protocol.HarnessUpgradeResult{}, protocol.NewRPCError(
					protocol.CodeConflict,
					protocol.ErrHarnessUpgradeInProgress,
					fmt.Sprintf("upgrade already in progress for harness %q", k),
					map[string]any{"harness": string(k)},
				)
			}
			continue
		}
		if !e.state.SupportsUpgrade {
			if singleTarget {
				m.mu.Unlock()
				return protocol.HarnessUpgradeResult{}, protocol.NewRPCError(
					protocol.CodeCapabilityUnsupported,
					protocol.ErrHarnessUpgradeUnsupported,
					fmt.Sprintf("harness %q is unavailable or does not support automated upgrade", k),
					map[string]any{"harness": string(k)},
				)
			}
			continue
		}
		if e.state.ActiveSessions > 0 && !force {
			activeCount := e.state.ActiveSessions
			m.mu.Unlock()
			return protocol.HarnessUpgradeResult{}, protocol.NewRPCError(
				protocol.CodeConflict,
				protocol.ErrHarnessUpgradeBusySessions,
				fmt.Sprintf("harness %q has %d active session(s); confirm force upgrade to continue", k, activeCount),
				map[string]any{
					"harness":         string(k),
					"active_sessions": activeCount,
				},
			)
		}

		drv, ok := m.orch.DriverForHarness(k)
		if !ok {
			continue
		}
		upgrader, ok := drv.(adapter.HarnessUpgrader)
		if !ok {
			continue
		}
		plan, planErr := upgrader.ResolveUpgradePlan(ctx, m.customCommandFor(k))
		if planErr != nil || !plan.SupportsUpgrade {
			if singleTarget {
				m.mu.Unlock()
				if planErr != nil {
					return protocol.HarnessUpgradeResult{}, planErr
				}
				return protocol.HarnessUpgradeResult{}, protocol.NewRPCError(
					protocol.CodeCapabilityUnsupported,
					protocol.ErrHarnessUpgradeUnsupported,
					fmt.Sprintf("harness %q cannot be upgraded", k),
					map[string]any{"harness": string(k)},
				)
			}
			continue
		}

		runCtx, cancel := context.WithTimeout(m.bgCtx, defaultHarnessUpgradeTimeout)
		e.cancelFunc = cancel
		prevVer := strings.TrimSpace(probed[k].Version)
		startedAt := now
		e.state.Phase = protocol.HarnessUpgradePhaseUpgrading
		e.state.Method = plan.Method
		e.state.CommandPreview = plan.CommandPreview
		e.state.PreviousVersion = prevVer
		e.state.CurrentVersion = prevVer
		e.state.OutputTail = ""
		e.state.ErrorCode = ""
		e.state.ErrorMessage = ""
		e.state.StartedAt = &startedAt
		e.state.FinishedAt = nil
		e.state.UpdatedAt = now

		launches = append(launches, launchItem{
			kind:    k,
			plan:    plan,
			prevVer: prevVer,
			runCtx:  runCtx,
		})
	}

	if len(launches) == 0 && !singleTarget {
		snap := m.snapshotStatesLocked(kinds)
		m.mu.Unlock()
		return protocol.HarnessUpgradeResult{
			HostID:    m.hostID,
			States:    snap,
			UpdatedAt: now,
		}, nil
	}

	broadcastSnap := m.snapshotStatesLocked(m.allManagedKinds())
	resultSnap := m.snapshotStatesLocked(kinds)
	m.mu.Unlock()

	m.emitBroadcast(broadcastSnap)

	for _, item := range launches {
		item := item
		m.bgWG.Add(1)
		go func() {
			defer m.bgWG.Done()
			m.executeUpgrade(item.runCtx, item.kind, item.plan, item.prevVer)
		}()
	}

	return protocol.HarnessUpgradeResult{
		HostID:    m.hostID,
		States:    resultSnap,
		UpdatedAt: now,
	}, nil
}

// CancelUpgrade cancels an in-flight upgrade for one harness or all active upgrades.
func (m *HarnessUpgradeManager) CancelUpgrade(ctx context.Context, requested protocol.HarnessKind) (protocol.HarnessUpgradeResult, error) {
	kinds, err := m.targetKinds(requested)
	if err != nil {
		return protocol.HarnessUpgradeResult{}, err
	}
	now := m.now()
	cancelledAny := false

	m.mu.Lock()
	for _, k := range kinds {
		e := m.entries[k]
		if e == nil || !protocol.IsHarnessUpgradeActive(e.state.Phase) {
			continue
		}
		if e.cancelFunc != nil {
			e.cancelFunc()
			e.cancelFunc = nil
		}
		finishedAt := now
		e.state.Phase = protocol.HarnessUpgradePhaseCancelled
		e.state.FinishedAt = &finishedAt
		e.state.UpdatedAt = now
		cancelledAny = true
	}
	broadcastSnap := m.snapshotStatesLocked(m.allManagedKinds())
	resultSnap := m.snapshotStatesLocked(kinds)
	m.mu.Unlock()

	if cancelledAny {
		m.emitBroadcast(broadcastSnap)
	}

	return protocol.HarnessUpgradeResult{
		HostID:    m.hostID,
		States:    resultSnap,
		UpdatedAt: now,
	}, nil
}

func (m *HarnessUpgradeManager) executeUpgrade(runCtx context.Context, kind protocol.HarnessKind, plan adapter.HarnessUpgradePlan, prevVer string) {
	var outMu sync.Mutex
	var outBuf strings.Builder
	lastEmit := time.Time{}

	appendOutput := func(chunk string) {
		if chunk == "" {
			return
		}
		outMu.Lock()
		outBuf.WriteString(chunk)
		cleaned := trimTailUTF8(protocol.StripANSIEscapes(outBuf.String()), protocol.HarnessUpgradeOutputMaxBytes)
		now := m.now()
		shouldEmit := lastEmit.IsZero() || now.Sub(lastEmit) >= defaultHarnessUpgradeNotifyPeriod
		if shouldEmit {
			lastEmit = now
		}
		outMu.Unlock()

		m.mu.Lock()
		if e := m.entries[kind]; e != nil && e.state.Phase == protocol.HarnessUpgradePhaseUpgrading {
			e.state.OutputTail = cleaned
			e.state.UpdatedAt = now
		}
		var snap []protocol.HarnessUpgradeState
		if shouldEmit {
			snap = m.snapshotStatesLocked(m.allManagedKinds())
		}
		m.mu.Unlock()

		if shouldEmit {
			m.emitBroadcast(snap)
		}
	}

	runErr := m.runnerFn(runCtx, plan, appendOutput)

	outMu.Lock()
	finalTail := trimTailUTF8(protocol.StripANSIEscapes(outBuf.String()), protocol.HarnessUpgradeOutputMaxBytes)
	outMu.Unlock()

	if runErr != nil {
		ts := m.now()
		m.mu.Lock()
		if e := m.entries[kind]; e != nil {
			if e.cancelFunc != nil {
				e.cancelFunc()
				e.cancelFunc = nil
			}
			e.state.OutputTail = finalTail
			finishedAt := ts
			e.state.FinishedAt = &finishedAt
			e.state.UpdatedAt = ts
			if errors.Is(runCtx.Err(), context.Canceled) || e.state.Phase == protocol.HarnessUpgradePhaseCancelled {
				e.state.Phase = protocol.HarnessUpgradePhaseCancelled
			} else {
				e.state.Phase = protocol.HarnessUpgradePhaseFailed
				e.state.ErrorCode = string(protocol.ErrHarnessUpgradeFailed)
				e.state.ErrorMessage = runErr.Error()
			}
		}
		snap := m.snapshotStatesLocked(m.allManagedKinds())
		m.mu.Unlock()
		m.emitBroadcast(snap)
		return
	}

	// Upgrade process exited cleanly: re-probe version & refresh model catalog automatically!
	refreshCtx, refreshCancel := context.WithTimeout(m.bgCtx, 45*time.Second)
	defer refreshCancel()

	newVer := prevVer
	if probedInfo, ok := m.orch.ProbeSingleHarness(refreshCtx, kind); ok {
		newVer = strings.TrimSpace(probedInfo.Version)
	}
	// Trigger forced model catalog refresh (also broadcasts harnesses.updated to all clients).
	_, _ = m.orch.RefreshHarnessModels(refreshCtx, kind, true)

	// Detect if output indicated externally-managed no-op (e.g. Tern-managed omp.exe).
	lowerTail := strings.ToLower(finalTail)
	externallyManaged := strings.Contains(lowerTail, "kept up to date by") ||
		strings.Contains(lowerTail, "managed by ") ||
		strings.Contains(lowerTail, "update it from ")

	ts := m.now()
	m.mu.Lock()
	if e := m.entries[kind]; e != nil {
		if e.cancelFunc != nil {
			e.cancelFunc()
			e.cancelFunc = nil
		}
		e.state.OutputTail = finalTail
		e.state.CurrentVersion = newVer
		e.state.PreviousVersion = prevVer
		finishedAt := ts
		e.state.FinishedAt = &finishedAt
		e.state.CheckedAt = &ts
		e.state.UpdatedAt = ts

		if e.state.Phase == protocol.HarnessUpgradePhaseCancelled {
			// Preserve cancellation if cancelled right at finish boundary.
		} else if externallyManaged {
			e.state.Phase = protocol.HarnessUpgradePhaseUnsupported
			e.state.CheckStatus = protocol.HarnessUpdateCheckUnsupported
			e.state.ErrorMessage = firstLine(finalTail)
		} else if prevVer != "" && newVer != "" && protocol.CompareHarnessVersions(newVer, prevVer) <= 0 {
			e.state.Phase = protocol.HarnessUpgradePhaseUpToDate
			e.state.CheckStatus = protocol.HarnessUpdateCheckUpToDate
			e.state.LatestVersion = protocol.NormalizeHarnessVersion(newVer)
		} else {
			e.state.Phase = protocol.HarnessUpgradePhaseSucceeded
			e.state.CheckStatus = protocol.HarnessUpdateCheckUpToDate
			if newVer != "" {
				e.state.LatestVersion = protocol.NormalizeHarnessVersion(newVer)
			}
		}
	}
	snap := m.snapshotStatesLocked(m.allManagedKinds())
	m.mu.Unlock()

	m.emitBroadcast(snap)
}

func (m *HarnessUpgradeManager) runUpgradeProcess(ctx context.Context, plan adapter.HarnessUpgradePlan, onChunk func(chunk string)) error {
	env := adapter.BuildHeadlessEnv(plan.UpgradeEnv, nil)
	if len(plan.StripEnvKeys) > 0 {
		env = adapter.FilterEnvKeys(env, plan.StripEnvKeys)
	}
	proc, err := adapter.StartProcess(adapter.ProcessSpec{
		Binary: plan.UpgradeBinary,
		Args:   plan.UpgradeArgs,
		Env:    env,
	})
	if err != nil {
		return err
	}
	_ = proc.Stdin().Close()

	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		buf := make([]byte, 4096)
		for {
			n, rErr := proc.Stdout().Read(buf)
			if n > 0 && onChunk != nil {
				onChunk(string(buf[:n]))
			}
			if rErr != nil {
				if rErr != io.EOF {
					// Ignore pipe close errors during cancellation.
				}
				return
			}
		}
	}()

	waitCh := make(chan error, 1)
	go func() {
		waitCh <- proc.WaitErr()
	}()

	var exitErr error
	select {
	case <-ctx.Done():
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = proc.Close(closeCtx)
		closeCancel()
		<-readDone
		exitErr = ctx.Err()
	case exitErr = <-waitCh:
		<-readDone
	}

	if stderrTail := proc.StderrTail(8192); stderrTail != "" && onChunk != nil {
		onChunk("\n" + stderrTail)
	}
	return exitErr
}

func cloneHarnessUpgradeState(in protocol.HarnessUpgradeState) protocol.HarnessUpgradeState {
	out := in
	if in.CheckedAt != nil {
		t := *in.CheckedAt
		out.CheckedAt = &t
	}
	if in.StartedAt != nil {
		t := *in.StartedAt
		out.StartedAt = &t
	}
	if in.FinishedAt != nil {
		t := *in.FinishedAt
		out.FinishedAt = &t
	}
	return out
}

func trimTailUTF8(s string, maxBytes int) string {
	trimmed := strings.TrimSpace(s)
	if maxBytes <= 0 || len(trimmed) <= maxBytes {
		return trimmed
	}
	cut := trimmed[len(trimmed)-maxBytes:]
	for len(cut) > 0 && (cut[0]&0xC0) == 0x80 {
		cut = cut[1:]
	}
	return cut
}

func firstLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		if t := strings.TrimSpace(line); t != "" {
			return t
		}
	}
	return ""
}
