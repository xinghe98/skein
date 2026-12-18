package mobile

import (
	"context"
	"strings"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

const harnessCheckRPCTimeout = 45 * time.Second

// GetHarnessUpgradeStatusJSON returns the current upgrade/check status for one or all
// structured harnesses on hostID as serialized protocol.HarnessUpgradeResult JSON.
func (b *Bridge) GetHarnessUpgradeStatusJSON(hostID, harness string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.GetHarnessUpgradeStatusJSON")
	ctx, cancel := b.rpcContext()
	defer cancel()
	res, err := b.pool.GetHarnessUpgradeStatus(ctx, hostID, protocol.HarnessKind(strings.TrimSpace(harness)))
	if err != nil {
		return "", err
	}
	if res.States == nil {
		res.States = []protocol.HarnessUpgradeState{}
	}
	return marshalJSONString(res)
}

// CheckHarnessUpdatesJSON checks whether newer versions exist for one or all structured
// harnesses on hostID and returns serialized protocol.HarnessUpgradeResult JSON.
func (b *Bridge) CheckHarnessUpdatesJSON(hostID, harness string, force bool) (_ string, err error) {
	defer recoverErr(&err, "Bridge.CheckHarnessUpdatesJSON")
	ctx, cancel := context.WithTimeout(b.ctx, harnessCheckRPCTimeout)
	defer cancel()
	res, err := b.pool.CheckHarnessUpdates(ctx, hostID, protocol.HarnessKind(strings.TrimSpace(harness)), force)
	if err != nil {
		return "", err
	}
	if res.States == nil {
		res.States = []protocol.HarnessUpgradeState{}
	}
	return marshalJSONString(res)
}

// UpgradeHarnessJSON starts upgrading one harness (or all upgradable harnesses when harness == "")
// on hostID and returns the initial serialized protocol.HarnessUpgradeResult JSON.
func (b *Bridge) UpgradeHarnessJSON(hostID, harness string, force bool) (_ string, err error) {
	defer recoverErr(&err, "Bridge.UpgradeHarnessJSON")
	ctx, cancel := b.rpcContext()
	defer cancel()
	res, err := b.pool.UpgradeHarness(ctx, hostID, protocol.HarnessKind(strings.TrimSpace(harness)), force)
	if err != nil {
		return "", err
	}
	if res.States == nil {
		res.States = []protocol.HarnessUpgradeState{}
	}
	return marshalJSONString(res)
}

// CancelHarnessUpgradeJSON cancels an in-flight harness upgrade (or all active upgrades when harness == "")
// on hostID and returns serialized protocol.HarnessUpgradeResult JSON.
func (b *Bridge) CancelHarnessUpgradeJSON(hostID, harness string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.CancelHarnessUpgradeJSON")
	ctx, cancel := b.rpcContext()
	defer cancel()
	res, err := b.pool.CancelHarnessUpgrade(ctx, hostID, protocol.HarnessKind(strings.TrimSpace(harness)))
	if err != nil {
		return "", err
	}
	if res.States == nil {
		res.States = []protocol.HarnessUpgradeState{}
	}
	return marshalJSONString(res)
}
