package main

import (
	"strings"

	"github.com/xinghe98/skein/internal/adapter"
	// Blank-import built-in driver packages so their init() calls register
	// pluggable DriverFactories with internal/adapter.
	_ "github.com/xinghe98/skein/internal/adapter/acp"
	_ "github.com/xinghe98/skein/internal/adapter/codex"
	_ "github.com/xinghe98/skein/internal/adapter/omp"
	"github.com/xinghe98/skein/internal/config"
	"github.com/xinghe98/skein/pkg/protocol"
)

func builtinDrivers(cfg config.AppConfig) []adapter.Driver {
	return adapter.BuildRegisteredDrivers(func(kind protocol.HarnessKind) adapter.DriverBuildOptions {
		k := string(kind)
		return adapter.DriverBuildOptions{
			BinaryOverride: config.HarnessBinary(cfg, k),
			UpgradeCommand: config.HarnessUpgradeCommand(cfg, k),
		}
	})
}

func binaryOverrides(cfg config.AppConfig) map[string]string {
	if len(cfg.Harnesses) == 0 {
		return nil
	}
	overrides := make(map[string]string, len(cfg.Harnesses))
	for kind, hc := range cfg.Harnesses {
		if trimmed := strings.TrimSpace(hc.Binary); trimmed != "" {
			overrides[strings.ToLower(strings.TrimSpace(kind))] = trimmed
		}
	}
	for _, desc := range protocol.StructuredHarnessDescriptors() {
		k := string(desc.Kind)
		if bin := config.HarnessBinary(cfg, k); bin != "" && overrides[k] == "" {
			overrides[k] = bin
		}
	}
	if len(overrides) == 0 {
		return nil
	}
	return overrides
}

func upgradeCommands(cfg config.AppConfig) map[string][]string {
	if len(cfg.Harnesses) == 0 {
		return nil
	}
	cmds := make(map[string][]string, len(cfg.Harnesses))
	for _, desc := range protocol.StructuredHarnessDescriptors() {
		k := string(desc.Kind)
		if cmd := config.HarnessUpgradeCommand(cfg, k); len(cmd) > 0 {
			cmds[k] = cmd
		}
	}
	if len(cmds) == 0 {
		return nil
	}
	return cmds
}
