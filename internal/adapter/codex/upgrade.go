package codex

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
)

var _ adapter.HarnessUpgrader = (*Driver)(nil)

// ResolveUpgradePlan detects how Codex CLI was installed (npm, pnpm, bun, brew, scoop)
// or applies a configured custom upgrade command.
func (d *Driver) ResolveUpgradePlan(ctx context.Context, customCommand []string) (adapter.HarnessUpgradePlan, error) {
	if err := ctx.Err(); err != nil {
		return adapter.HarnessUpgradePlan{}, err
	}
	if len(customCommand) > 0 {
		plan, err := adapter.BuildCustomUpgradePlan(protocol.HarnessCodex, customCommand)
		if err != nil {
			return plan, err
		}
		plan.SupportsCheck = true
		return plan, nil
	}

	binPath, err := adapter.ResolveHarnessBinary(d.binaryOverride, "codex", codexFallbackDirs())
	if err != nil {
		return adapter.HarnessUpgradePlan{
			SupportsCheck:   true,
			SupportsUpgrade: false,
			Method:          "npm",
		}, protocol.NewRPCError(
			protocol.CodeHarnessUnavailable,
			protocol.ErrHarnessUnavailable,
			fmt.Sprintf("codex binary not found: %v", err),
			map[string]any{"harness": string(protocol.HarnessCodex)},
		)
	}

	method, mgrName, args := adapter.DetectCodexPackageManager(runtime.GOOS, binPath)
	mgrBin, mgrErr := adapter.ResolveHarnessBinary("", mgrName, codexFallbackDirs())
	if mgrErr != nil {
		if lp, lpErr := exec.LookPath(mgrName); lpErr == nil {
			mgrBin = lp
			mgrErr = nil
		}
	}
	if mgrErr != nil {
		return adapter.HarnessUpgradePlan{
			SupportsCheck:   true,
			SupportsUpgrade: false,
			Method:          method,
			CommandPreview:  adapter.FormatCommandPreview(mgrName, args),
		}, protocol.NewRPCError(
			protocol.CodeHarnessUnavailable,
			protocol.ErrHarnessUpgradeUnsupported,
			fmt.Sprintf("package manager %q not found to upgrade Codex CLI", mgrName),
			map[string]any{"harness": string(protocol.HarnessCodex), "manager": mgrName},
		)
	}

	return adapter.HarnessUpgradePlan{
		SupportsCheck:   true,
		SupportsUpgrade: true,
		Method:          method,
		CommandPreview:  adapter.FormatCommandPreview(mgrName, args),
		UpgradeBinary:   mgrBin,
		UpgradeArgs:     args,
	}, nil
}

// CheckForUpdate queries the npm registry for the latest `@openai/codex` version.
func (d *Driver) CheckForUpdate(ctx context.Context, currentVersion string, _ []string) (adapter.HarnessUpdateCheckResult, error) {
	if err := ctx.Err(); err != nil {
		return adapter.HarnessUpdateCheckResult{}, err
	}
	latest, err := adapter.FetchNPMRegistryLatestVersion(ctx, "@openai/codex")
	if err != nil {
		return adapter.HarnessUpdateCheckResult{
			Status:  protocol.HarnessUpdateCheckError,
			Message: err.Error(),
		}, err
	}
	return adapter.EvaluateRegistryUpdateCheck(currentVersion, latest), nil
}
