package acp

import (
	"context"
	"fmt"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
)

var _ adapter.HarnessUpgrader = (*Driver)(nil)

const defaultUpdateCheckTimeout = 15 * time.Second

// ResolveUpgradePlan determines how this ACP harness (OpenCode, Antigravity, or Droid)
// checks for updates and runs an in-place upgrade.
func (d *Driver) ResolveUpgradePlan(ctx context.Context, customCommand []string) (adapter.HarnessUpgradePlan, error) {
	if err := ctx.Err(); err != nil {
		return adapter.HarnessUpgradePlan{}, err
	}
	if len(customCommand) > 0 {
		plan, err := adapter.BuildCustomUpgradePlan(d.profile.kind, customCommand)
		if err != nil {
			return plan, err
		}
		// Preserve native check capability when available even with custom upgrade command.
		if d.profile.kind == protocol.HarnessOpenCode || d.profile.kind == protocol.HarnessDroid {
			plan.SupportsCheck = true
		}
		return plan, nil
	}

	binPath, err := adapter.ResolveHarnessBinary(
		d.binaryOverride,
		d.profile.baseName,
		fallbackDirsFor(d.profile.kind),
	)
	if err != nil {
		return adapter.HarnessUpgradePlan{
			SupportsCheck:   false,
			SupportsUpgrade: false,
			Method:          "native",
		}, protocol.NewRPCError(
			protocol.CodeHarnessUnavailable,
			protocol.ErrHarnessUnavailable,
			fmt.Sprintf("%s binary not found: %v", d.profile.displayName, err),
			map[string]any{"harness": string(d.profile.kind)},
		)
	}

	switch d.profile.kind {
	case protocol.HarnessOpenCode:
		args := []string{"upgrade"}
		return adapter.HarnessUpgradePlan{
			SupportsCheck:   true,
			SupportsUpgrade: true,
			Method:          "native",
			CommandPreview:  adapter.FormatCommandPreview("opencode", args),
			UpgradeBinary:   binPath,
			UpgradeArgs:     args,
			StripEnvKeys:    []string{"OPENCODE_DISABLE_AUTOUPDATE"},
		}, nil

	case protocol.HarnessAntigravity:
		args := adapter.AntigravityUpdateArgs()
		if err := adapter.ValidateAntigravityUpdateArgs(args, false); err != nil {
			return adapter.HarnessUpgradePlan{}, err
		}
		return adapter.HarnessUpgradePlan{
			SupportsCheck:   false,
			SupportsUpgrade: true,
			Method:          "native",
			CommandPreview:  adapter.FormatCommandPreview("agy", args),
			UpgradeBinary:   binPath,
			UpgradeArgs:     args,
		}, nil

	case protocol.HarnessDroid:
		args := []string{"update"}
		return adapter.HarnessUpgradePlan{
			SupportsCheck:   true,
			SupportsUpgrade: true,
			Method:          "native",
			CommandPreview:  adapter.FormatCommandPreview("droid", args),
			UpgradeBinary:   binPath,
			UpgradeArgs:     args,
		}, nil

	default:
		return adapter.HarnessUpgradePlan{
			SupportsCheck:   false,
			SupportsUpgrade: false,
		}, protocol.NewRPCError(
			protocol.CodeCapabilityUnsupported,
			protocol.ErrHarnessUpgradeUnsupported,
			fmt.Sprintf("upgrade is not supported for harness %q", d.profile.kind),
			map[string]any{"harness": string(d.profile.kind)},
		)
	}
}

// CheckForUpdate checks whether a newer version of this ACP harness is available.
func (d *Driver) CheckForUpdate(ctx context.Context, currentVersion string, _ []string) (adapter.HarnessUpdateCheckResult, error) {
	if err := ctx.Err(); err != nil {
		return adapter.HarnessUpdateCheckResult{}, err
	}

	switch d.profile.kind {
	case protocol.HarnessOpenCode:
		latest, err := adapter.FetchNPMRegistryLatestVersion(ctx, "opencode-ai")
		if err != nil {
			return adapter.HarnessUpdateCheckResult{
				Status:  protocol.HarnessUpdateCheckError,
				Message: err.Error(),
			}, err
		}
		return adapter.EvaluateRegistryUpdateCheck(currentVersion, latest), nil

	case protocol.HarnessAntigravity:
		return adapter.HarnessUpdateCheckResult{
			Status: protocol.HarnessUpdateCheckUnsupported,
		}, nil

	case protocol.HarnessDroid:
		binPath, err := adapter.ResolveHarnessBinary(
			d.binaryOverride,
			d.profile.baseName,
			fallbackDirsFor(d.profile.kind),
		)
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
			nil,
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

	default:
		return adapter.HarnessUpdateCheckResult{
			Status: protocol.HarnessUpdateCheckUnsupported,
		}, nil
	}
}
