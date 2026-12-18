package omp

import (
	"context"
	"fmt"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
)

var _ adapter.HarnessUpgrader = (*Driver)(nil)

const defaultUpdateCheckTimeout = 15 * time.Second

// ResolveUpgradePlan constructs the upgrade plan for OMP (`omp update`) or applies
// a configured custom upgrade command.
func (d *Driver) ResolveUpgradePlan(ctx context.Context, customCommand []string) (adapter.HarnessUpgradePlan, error) {
	if err := ctx.Err(); err != nil {
		return adapter.HarnessUpgradePlan{}, err
	}
	if len(customCommand) > 0 {
		plan, err := adapter.BuildCustomUpgradePlan(protocol.HarnessOMP, customCommand)
		if err != nil {
			return plan, err
		}
		plan.SupportsCheck = true
		return plan, nil
	}

	binPath, err := adapter.ResolveHarnessBinary(d.binaryOverride, "omp", ompFallbackDirs())
	if err != nil {
		return adapter.HarnessUpgradePlan{
			SupportsCheck:   false,
			SupportsUpgrade: false,
			Method:          "native",
		}, protocol.NewRPCError(
			protocol.CodeHarnessUnavailable,
			protocol.ErrHarnessUnavailable,
			fmt.Sprintf("omp binary not found: %v", err),
			map[string]any{"harness": string(protocol.HarnessOMP)},
		)
	}

	args := []string{"update"}
	return adapter.HarnessUpgradePlan{
		SupportsCheck:   true,
		SupportsUpgrade: true,
		Method:          "native",
		CommandPreview:  adapter.FormatCommandPreview("omp", args),
		UpgradeBinary:   binPath,
		UpgradeArgs:     args,
		UpgradeEnv:      map[string]string{"PI_NO_TITLE": "1"},
	}, nil
}

// CheckForUpdate runs `omp update --check` and interprets its output, including
// externally-managed installations (such as Tern-managed `omp.exe`).
func (d *Driver) CheckForUpdate(ctx context.Context, currentVersion string, _ []string) (adapter.HarnessUpdateCheckResult, error) {
	if err := ctx.Err(); err != nil {
		return adapter.HarnessUpdateCheckResult{}, err
	}
	binPath, err := adapter.ResolveHarnessBinary(d.binaryOverride, "omp", ompFallbackDirs())
	if err != nil {
		return adapter.HarnessUpdateCheckResult{
			Status:  protocol.HarnessUpdateCheckError,
			Message: err.Error(),
		}, err
	}

	out, runErr := adapter.RunHeadlessCheckCommand(
		ctx,
		binPath,
		[]string{"update", "--check"},
		map[string]string{"PI_NO_TITLE": "1"},
		nil,
		defaultUpdateCheckTimeout,
	)
	parsed := adapter.ParseCLIUpdateCheckOutput(currentVersion, out)
	if runErr != nil && parsed.Status == protocol.HarnessUpdateCheckUnknown {
		return adapter.HarnessUpdateCheckResult{
			Status:     protocol.HarnessUpdateCheckError,
			Message:    runErr.Error(),
			OutputTail: out,
		}, runErr
	}
	return parsed, nil
}
