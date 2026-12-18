package client

import (
	"context"
	"strings"

	"github.com/xinghe98/skein/pkg/protocol"
)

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

func cloneHarnessUpgradeStates(in []protocol.HarnessUpgradeState) []protocol.HarnessUpgradeState {
	if len(in) == 0 {
		return nil
	}
	out := make([]protocol.HarnessUpgradeState, len(in))
	for i := range in {
		out[i] = cloneHarnessUpgradeState(in[i])
	}
	return out
}

func mergeHarnessUpgradeStates(existing, incoming []protocol.HarnessUpgradeState, replaceAll bool) []protocol.HarnessUpgradeState {
	if replaceAll {
		return cloneHarnessUpgradeStates(incoming)
	}
	byKind := make(map[protocol.HarnessKind]protocol.HarnessUpgradeState, len(existing)+len(incoming))
	for _, st := range existing {
		byKind[st.Kind] = cloneHarnessUpgradeState(st)
	}
	for _, st := range incoming {
		byKind[st.Kind] = cloneHarnessUpgradeState(st)
	}
	order := protocol.CanonicalStructuredHarnesses()
	out := make([]protocol.HarnessUpgradeState, 0, len(byKind))
	seen := make(map[protocol.HarnessKind]struct{}, len(order))
	for _, k := range order {
		if st, ok := byKind[k]; ok {
			out = append(out, st)
			seen[k] = struct{}{}
		}
	}
	for k, st := range byKind {
		if _, ok := seen[k]; !ok {
			out = append(out, st)
		}
	}
	return out
}

func (p *Pool) applyHostHarnessUpgrades(hostID string, states []protocol.HarnessUpgradeState, replaceAll bool) {
	trimmedHostID := strings.TrimSpace(hostID)
	if trimmedHostID == "" {
		return
	}
	updated := false
	p.mu.Lock()
	if e, ok := p.hosts[trimmedHostID]; ok {
		e.state.HarnessUpgrades = mergeHarnessUpgradeStates(e.state.HarnessUpgrades, states, replaceAll)
		updated = true
	}
	p.mu.Unlock()
	if updated {
		p.notifySubscribers()
	}
}

// GetHarnessUpgradeStatus queries the current upgrade/check status for one or all harnesses on hostID.
func (p *Pool) GetHarnessUpgradeStatus(ctx context.Context, hostID string, harness protocol.HarnessKind) (protocol.HarnessUpgradeResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	trimmedHostID := strings.TrimSpace(hostID)
	conn, err := p.activeConn(trimmedHostID)
	if err != nil {
		return protocol.HarnessUpgradeResult{}, err
	}
	normHarness := protocol.HarnessKind(strings.ToLower(strings.TrimSpace(string(harness))))
	var res protocol.HarnessUpgradeResult
	if err := conn.Call(ctx, protocol.MethodHarnessUpgradeStatus, protocol.HarnessUpgradeStatusParams{
		Harness: normHarness,
	}, &res); err != nil {
		return protocol.HarnessUpgradeResult{}, err
	}
	if strings.TrimSpace(res.HostID) == "" {
		res.HostID = trimmedHostID
	}
	p.applyHostHarnessUpgrades(trimmedHostID, res.States, normHarness == "")
	return res, nil
}

// CheckHarnessUpdates checks whether newer versions exist for one or all structured harnesses on hostID.
func (p *Pool) CheckHarnessUpdates(ctx context.Context, hostID string, harness protocol.HarnessKind, force bool) (protocol.HarnessUpgradeResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	trimmedHostID := strings.TrimSpace(hostID)
	conn, err := p.activeConn(trimmedHostID)
	if err != nil {
		return protocol.HarnessUpgradeResult{}, err
	}
	normHarness := protocol.HarnessKind(strings.ToLower(strings.TrimSpace(string(harness))))
	var res protocol.HarnessUpgradeResult
	if err := conn.Call(ctx, protocol.MethodHarnessCheckUpdates, protocol.HarnessCheckUpdatesParams{
		Harness: normHarness,
		Force:   force,
	}, &res); err != nil {
		return protocol.HarnessUpgradeResult{}, err
	}
	if strings.TrimSpace(res.HostID) == "" {
		res.HostID = trimmedHostID
	}
	p.applyHostHarnessUpgrades(trimmedHostID, res.States, normHarness == "")
	return res, nil
}

// UpgradeHarness triggers an in-place upgrade of one harness (or all upgradable harnesses when harness == "") on hostID.
func (p *Pool) UpgradeHarness(ctx context.Context, hostID string, harness protocol.HarnessKind, force bool) (protocol.HarnessUpgradeResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	trimmedHostID := strings.TrimSpace(hostID)
	conn, err := p.activeConn(trimmedHostID)
	if err != nil {
		return protocol.HarnessUpgradeResult{}, err
	}
	normHarness := protocol.HarnessKind(strings.ToLower(strings.TrimSpace(string(harness))))
	var res protocol.HarnessUpgradeResult
	if err := conn.Call(ctx, protocol.MethodHarnessUpgrade, protocol.HarnessUpgradeParams{
		Harness: normHarness,
		Force:   force,
	}, &res); err != nil {
		return protocol.HarnessUpgradeResult{}, err
	}
	if strings.TrimSpace(res.HostID) == "" {
		res.HostID = trimmedHostID
	}
	p.applyHostHarnessUpgrades(trimmedHostID, res.States, normHarness == "")
	return res, nil
}

// CancelHarnessUpgrade cancels an in-flight harness upgrade (or all active upgrades when harness == "") on hostID.
func (p *Pool) CancelHarnessUpgrade(ctx context.Context, hostID string, harness protocol.HarnessKind) (protocol.HarnessUpgradeResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	trimmedHostID := strings.TrimSpace(hostID)
	conn, err := p.activeConn(trimmedHostID)
	if err != nil {
		return protocol.HarnessUpgradeResult{}, err
	}
	normHarness := protocol.HarnessKind(strings.ToLower(strings.TrimSpace(string(harness))))
	var res protocol.HarnessUpgradeResult
	if err := conn.Call(ctx, protocol.MethodHarnessCancelUpgrade, protocol.HarnessCancelUpgradeParams{
		Harness: normHarness,
	}, &res); err != nil {
		return protocol.HarnessUpgradeResult{}, err
	}
	if strings.TrimSpace(res.HostID) == "" {
		res.HostID = trimmedHostID
	}
	p.applyHostHarnessUpgrades(trimmedHostID, res.States, normHarness == "")
	return res, nil
}
